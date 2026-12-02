package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/yash-sojitra-20/clip-merger/internal/db"
	"github.com/yash-sojitra-20/clip-merger/internal/domain"
	"github.com/yash-sojitra-20/clip-merger/internal/store"
	"github.com/yash-sojitra-20/clip-merger/migrations"
)

func setupTestStore(t *testing.T) (*Store, func()) {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping live PostgreSQL store tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := db.NewPool(ctx, db.PoolConfig{
		DatabaseURL:    dbURL,
		MaxConns:       4,
		MinConns:       1,
		ConnectTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}

	if _, err := db.MigrateDown(ctx, pool, migrations.FS, 0); err != nil {
		pool.Close()
		t.Fatalf("reset down migrations: %v", err)
	}
	if _, err := db.MigrateUp(ctx, pool, migrations.FS); err != nil {
		pool.Close()
		t.Fatalf("apply up migrations: %v", err)
	}

	return NewStore(pool), func() {
		pool.Close()
	}
}

func TestPostgresStoreEndToEnd(t *testing.T) {
	s, cleanup := setupTestStore(t)
	defer cleanup()

	ctx := context.Background()

	// 1. Multi-user creation & email uniqueness conflict
	userA := &domain.User{Email: "alice@example.com", Name: "Alice", IsActive: true}
	if err := s.Users.Create(ctx, userA); err != nil {
		t.Fatalf("create userA: %v", err)
	}
	userB := &domain.User{Email: "bob@example.com", Name: "Bob", IsActive: true}
	if err := s.Users.Create(ctx, userB); err != nil {
		t.Fatalf("create userB: %v", err)
	}
	dupUser := &domain.User{Email: "alice@example.com", Name: "Alice Dup", IsActive: true}
	if err := s.Users.Create(ctx, dupUser); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate email, got %v", err)
	}

	fetchedUser, err := s.Users.GetByEmail(ctx, "alice@example.com")
	if err != nil || fetchedUser.ID != userA.ID {
		t.Fatalf("GetByEmail failed: %v", err)
	}

	// 2. Clip creation defaults to local storage_provider & probe metadata update
	clip1 := &domain.Clip{
		UserID:           userA.ID,
		OriginalFilename: "clip1.mp4",
		StoragePath:      "data/uploads/alice/clip1.mp4",
		MimeType:         "video/mp4",
		FileSizeBytes:    102400,
	}
	if err := s.Clips.Create(ctx, clip1); err != nil {
		t.Fatalf("create clip1: %v", err)
	}
	if clip1.StorageProvider != domain.StorageProviderLocal {
		t.Errorf("expected default storage_provider 'local', got %q", clip1.StorageProvider)
	}

	clip2 := &domain.Clip{
		UserID:           userA.ID,
		OriginalFilename: "clip2.mp4",
		StoragePath:      "data/uploads/alice/clip2.mp4",
		MimeType:         "video/mp4",
		FileSizeBytes:    204800,
	}
	if err := s.Clips.Create(ctx, clip2); err != nil {
		t.Fatalf("create clip2: %v", err)
	}

	// Multi-user isolation: userB must not see userA's clip
	if _, err := s.Clips.GetByID(ctx, userB.ID, clip1.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user clip access, got %v", err)
	}

	audioCodec := "aac"
	bitrate := int64(1500000)
	probed, err := s.Clips.UpdateProbeMetadata(ctx, userA.ID, clip1.ID, domain.ClipProbeMetadata{
		DurationMS:   5200,
		Width:        1080,
		Height:       1920,
		FPS:          30.0,
		VideoCodec:   "h264",
		AudioCodec:   &audioCodec,
		HasAudio:     true,
		BitrateBPS:   &bitrate,
		ProbeRawJSON: json.RawMessage(`{"streams":[]}`),
	})
	if err != nil {
		t.Fatalf("UpdateProbeMetadata: %v", err)
	}
	if probed.Status != domain.ClipStatusProbed || probed.Width == nil || *probed.Width != 1080 {
		t.Fatalf("unexpected probed clip: %+v", probed)
	}

	// 3. Atomic MergeJob creation with ranked clips & cross-user clip protection
	crossUserJob := &domain.MergeJob{UserID: userB.ID, Title: "Invalid Cross User Job"}
	if err := s.Jobs.CreateWithClips(ctx, crossUserJob, []domain.JobClip{{ClipID: clip1.ID, RankPosition: 1}}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when attaching another user's clip, got %v", err)
	}

	score1, score2 := 0.95, 0.80
	job := &domain.MergeJob{
		UserID: userA.ID,
		Title:  "Daily Highlights #1",
	}
	jobClips := []domain.JobClip{
		{ClipID: clip1.ID, RankPosition: 1, RankScore: &score1, TrimStartMS: 0},
		{ClipID: clip2.ID, RankPosition: 2, RankScore: &score2, TrimStartMS: 500},
	}
	if err := s.Jobs.CreateWithClips(ctx, job, jobClips); err != nil {
		t.Fatalf("CreateWithClips: %v", err)
	}
	if job.OutputStorageProvider != domain.StorageProviderLocal {
		t.Errorf("expected default output_storage_provider 'local', got %q", job.OutputStorageProvider)
	}

	// Re-rank clips (swap positions)
	err = s.Jobs.ReplaceClipRanks(ctx, userA.ID, job.ID, []domain.JobClip{
		{ClipID: clip2.ID, RankPosition: 1, RankScore: &score2},
		{ClipID: clip1.ID, RankPosition: 2, RankScore: &score1},
	})
	if err != nil {
		t.Fatalf("ReplaceClipRanks: %v", err)
	}
	ranked, err := s.Jobs.ListJobClips(ctx, userA.ID, job.ID)
	if err != nil || len(ranked) != 2 || ranked[0].ClipID != clip2.ID {
		t.Fatalf("unexpected ranked clips after replace: %+v (err=%v)", ranked, err)
	}

	// 4. Text Overlays (job-wide + clip-specific)
	overlay := &domain.TextOverlay{
		JobID:       job.ID,
		JobClipID:   &ranked[0].ID,
		TextContent: "#1 Clip",
		BoxEnabled:  true,
		BoxBorderW:  12,
	}
	if err := s.Overlays.Create(ctx, overlay); err != nil {
		t.Fatalf("create overlay: %v", err)
	}
	overlays, err := s.Overlays.ListByJob(ctx, userA.ID, job.ID)
	if err != nil || len(overlays) != 1 || overlays[0].FontFamily != "DejaVu Sans" {
		t.Fatalf("unexpected overlays: %+v (err=%v)", overlays, err)
	}

	// 5. Job status & output update + audit events
	if err := s.Jobs.UpdateStatus(ctx, userA.ID, job.ID, domain.JobStatusProcessing, nil); err != nil {
		t.Fatalf("UpdateStatus processing: %v", err)
	}
	if err := s.Jobs.UpdateOutput(ctx, userA.ID, job.ID, domain.StorageProviderLocal, "data/outputs/final.mp4", 10400, 5242880); err != nil {
		t.Fatalf("UpdateOutput: %v", err)
	}
	events, err := s.Jobs.ListEvents(ctx, userA.ID, job.ID)
	if err != nil || len(events) == 0 {
		t.Fatalf("expected job_created event, got %+v (err=%v)", events, err)
	}

	// 6. Publish record lifecycle
	pub := &domain.PublishRecord{
		JobID:       job.ID,
		UserID:      userA.ID,
		Title:       "Daily Highlights Short",
		Description: "Auto-merged clip",
		Tags:        []string{"shorts", "clips"},
	}
	if err := s.Publish.Create(ctx, pub); err != nil {
		t.Fatalf("create publish record: %v", err)
	}
	ytID := "dQw4w9WgXcQ"
	ytURL := "https://youtube.com/shorts/dQw4w9WgXcQ"
	if err := s.Publish.UpdateStatus(ctx, userA.ID, pub.ID, domain.PublishStatusPublished, &ytID, &ytURL, nil); err != nil {
		t.Fatalf("update publish status: %v", err)
	}
	fetchedPub, err := s.Publish.GetByID(ctx, userA.ID, pub.ID)
	if err != nil || fetchedPub.Status != domain.PublishStatusPublished || fetchedPub.PlatformVideoID == nil {
		t.Fatalf("unexpected publish record: %+v (err=%v)", fetchedPub, err)
	}
}
