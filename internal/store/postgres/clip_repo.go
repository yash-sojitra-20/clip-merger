package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yash-sojitra-20/clip-merger/internal/domain"
	"github.com/yash-sojitra-20/clip-merger/internal/store"
)

// ClipRepo implements store.ClipRepository on PostgreSQL.
type ClipRepo struct {
	pool *pgxpool.Pool
}

const clipColumns = `
	id, user_id, source_type, external_file_id, original_filename,
	storage_provider, storage_path, mime_type, file_size_bytes, checksum_sha256,
	duration_ms, width, height, fps, video_codec, audio_codec, has_audio,
	bitrate_bps, probe_raw_json, status, created_at, updated_at`

func scanClip(row pgx.Row) (*domain.Clip, error) {
	var c domain.Clip
	err := row.Scan(
		&c.ID,
		&c.UserID,
		&c.SourceType,
		&c.ExternalFileID,
		&c.OriginalFilename,
		&c.StorageProvider,
		&c.StoragePath,
		&c.MimeType,
		&c.FileSizeBytes,
		&c.ChecksumSHA256,
		&c.DurationMS,
		&c.Width,
		&c.Height,
		&c.FPS,
		&c.VideoCodec,
		&c.AudioCodec,
		&c.HasAudio,
		&c.BitrateBPS,
		&c.ProbeRawJSON,
		&c.Status,
		&c.CreatedAt,
		&c.UpdatedAt,
	)
	if err != nil {
		return nil, mapPgError(err)
	}
	return &c, nil
}

// Create inserts a clip record, defaulting storage_provider to 'local' and status to 'uploaded'.
func (r *ClipRepo) Create(ctx context.Context, clip *domain.Clip) error {
	if clip.SourceType == "" {
		clip.SourceType = domain.ClipSourceUpload
	}
	if clip.StorageProvider == "" {
		clip.StorageProvider = domain.StorageProviderLocal
	}
	if clip.Status == "" {
		clip.Status = domain.ClipStatusUploaded
	}

	const q = `
		INSERT INTO clips (
			user_id, source_type, external_file_id, original_filename,
			storage_provider, storage_path, mime_type, file_size_bytes, checksum_sha256, status
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, created_at, updated_at`

	err := r.pool.QueryRow(ctx, q,
		clip.UserID,
		string(clip.SourceType),
		clip.ExternalFileID,
		clip.OriginalFilename,
		string(clip.StorageProvider),
		clip.StoragePath,
		clip.MimeType,
		clip.FileSizeBytes,
		clip.ChecksumSHA256,
		string(clip.Status),
	).Scan(&clip.ID, &clip.CreatedAt, &clip.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create clip: %w", mapPgError(err))
	}
	return nil
}

// GetByID fetches a single clip scoped to userID.
func (r *ClipRepo) GetByID(ctx context.Context, userID, clipID string) (*domain.Clip, error) {
	q := `SELECT ` + clipColumns + ` FROM clips WHERE id = $1 AND user_id = $2`
	return scanClip(r.pool.QueryRow(ctx, q, clipID, userID))
}

// ListByUser returns clips owned by userID ordered newest first.
func (r *ClipRepo) ListByUser(ctx context.Context, userID string, filter store.ListFilter) ([]domain.Clip, error) {
	limit, offset := normalizePagination(filter)
	q := `SELECT ` + clipColumns + ` FROM clips WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3`
	rows, err := r.pool.Query(ctx, q, userID, limit, offset)
	if err != nil {
		return nil, mapPgError(err)
	}
	defer rows.Close()

	var clips []domain.Clip
	for rows.Next() {
		c, err := scanClip(rows)
		if err != nil {
			return nil, err
		}
		clips = append(clips, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPgError(err)
	}
	return clips, nil
}

// UpdateProbeMetadata persists ffprobe stream metadata and marks the clip as probed.
func (r *ClipRepo) UpdateProbeMetadata(ctx context.Context, userID, clipID string, meta domain.ClipProbeMetadata) (*domain.Clip, error) {
	q := `
		UPDATE clips
		SET duration_ms    = $3,
		    width          = $4,
		    height         = $5,
		    fps            = $6,
		    video_codec    = $7,
		    audio_codec    = $8,
		    has_audio      = $9,
		    bitrate_bps    = $10,
		    probe_raw_json = $11,
		    status         = 'probed'
		WHERE id = $1 AND user_id = $2
		RETURNING ` + clipColumns

	return scanClip(r.pool.QueryRow(ctx, q,
		clipID,
		userID,
		meta.DurationMS,
		meta.Width,
		meta.Height,
		meta.FPS,
		meta.VideoCodec,
		meta.AudioCodec,
		meta.HasAudio,
		meta.BitrateBPS,
		meta.ProbeRawJSON,
	))
}

// UpdateStatus updates the clip lifecycle status for the owning user.
func (r *ClipRepo) UpdateStatus(ctx context.Context, userID, clipID string, status domain.ClipStatus) error {
	tag, err := r.pool.Exec(ctx, `UPDATE clips SET status = $3 WHERE id = $1 AND user_id = $2`, clipID, userID, string(status))
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}
