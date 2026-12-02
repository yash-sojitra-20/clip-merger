package store

import (
	"context"
	"errors"

	"github.com/yash-sojitra-20/clip-merger/internal/domain"
)

var (
	// ErrNotFound indicates the requested entity does not exist.
	ErrNotFound = errors.New("record not found")
	// ErrConflict indicates a unique constraint violation (e.g., duplicate email or rank).
	ErrConflict = errors.New("record conflict")
	// ErrInvalidInput indicates a foreign key, check constraint, or validation failure.
	ErrInvalidInput = errors.New("invalid input")
)

// ListFilter provides pagination parameters for user-scoped queries.
type ListFilter struct {
	Limit  int
	Offset int
}

// UserRepository manages user persistence.
type UserRepository interface {
	Create(ctx context.Context, user *domain.User) error
	GetByID(ctx context.Context, id string) (*domain.User, error)
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
}

// ClipRepository manages clip persistence and ffprobe metadata updates.
type ClipRepository interface {
	Create(ctx context.Context, clip *domain.Clip) error
	GetByID(ctx context.Context, userID, clipID string) (*domain.Clip, error)
	ListByUser(ctx context.Context, userID string, filter ListFilter) ([]domain.Clip, error)
	UpdateProbeMetadata(ctx context.Context, userID, clipID string, meta domain.ClipProbeMetadata) (*domain.Clip, error)
	UpdateStatus(ctx context.Context, userID, clipID string, status domain.ClipStatus) error
}

// JobRepository manages merge jobs, clip rankings, and audit events.
type JobRepository interface {
	CreateWithClips(ctx context.Context, job *domain.MergeJob, clips []domain.JobClip) error
	GetByID(ctx context.Context, userID, jobID string) (*domain.MergeJob, error)
	ListByUser(ctx context.Context, userID string, status *domain.JobStatus, filter ListFilter) ([]domain.MergeJob, error)
	UpdateStatus(ctx context.Context, userID, jobID string, status domain.JobStatus, errMsg *string) error
	UpdateOutput(ctx context.Context, userID, jobID string, provider domain.StorageProvider, path string, durationMS, sizeBytes int64) error
	ReplaceClipRanks(ctx context.Context, userID, jobID string, clips []domain.JobClip) error
	ListJobClips(ctx context.Context, userID, jobID string) ([]domain.JobClip, error)
	AddEvent(ctx context.Context, event *domain.JobEvent) error
	ListEvents(ctx context.Context, userID, jobID string) ([]domain.JobEvent, error)
}

// OverlayRepository manages FFmpeg drawtext overlay records.
type OverlayRepository interface {
	Create(ctx context.Context, overlay *domain.TextOverlay) error
	ListByJob(ctx context.Context, userID, jobID string) ([]domain.TextOverlay, error)
	Delete(ctx context.Context, userID, overlayID string) error
}

// PublishRepository manages social media publishing records.
type PublishRepository interface {
	Create(ctx context.Context, rec *domain.PublishRecord) error
	GetByID(ctx context.Context, userID, publishID string) (*domain.PublishRecord, error)
	ListByJob(ctx context.Context, userID, jobID string) ([]domain.PublishRecord, error)
	UpdateStatus(ctx context.Context, userID, publishID string, status domain.PublishStatus, videoID, videoURL, errMsg *string) error
}
