package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yash-sojitra-20/clip-merger/internal/domain"
	"github.com/yash-sojitra-20/clip-merger/internal/store"
)

// PublishRepo implements store.PublishRepository on PostgreSQL.
type PublishRepo struct {
	pool *pgxpool.Pool
}

const publishColumns = `
	id, job_id, user_id, platform, platform_video_id, platform_url,
	title, description, tags, privacy_status, status, error_message,
	scheduled_for, published_at, created_at, updated_at`

func scanPublish(row pgx.Row) (*domain.PublishRecord, error) {
	var rec domain.PublishRecord
	var tagsJSON []byte
	err := row.Scan(
		&rec.ID,
		&rec.JobID,
		&rec.UserID,
		&rec.Platform,
		&rec.PlatformVideoID,
		&rec.PlatformURL,
		&rec.Title,
		&rec.Description,
		&tagsJSON,
		&rec.PrivacyStatus,
		&rec.Status,
		&rec.ErrorMessage,
		&rec.ScheduledFor,
		&rec.PublishedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	)
	if err != nil {
		return nil, mapPgError(err)
	}
	if len(tagsJSON) > 0 {
		if err := json.Unmarshal(tagsJSON, &rec.Tags); err != nil {
			return nil, fmt.Errorf("unmarshal publish tags: %w", err)
		}
	}
	return &rec, nil
}

// Create inserts a publishing record for a job owned by rec.UserID.
func (r *PublishRepo) Create(ctx context.Context, rec *domain.PublishRecord) error {
	if rec.Platform == "" {
		rec.Platform = domain.PublishPlatformYouTubeShorts
	}
	if rec.PrivacyStatus == "" {
		rec.PrivacyStatus = domain.PrivacyPrivate
	}
	if rec.Status == "" {
		rec.Status = domain.PublishStatusPending
	}
	tags := rec.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsJSON, err := json.Marshal(tags)
	if err != nil {
		return fmt.Errorf("marshal publish tags: %w", err)
	}

	const q = `
		INSERT INTO publish_records (
			job_id, user_id, platform, title, description, tags,
			privacy_status, status, scheduled_for
		)
		SELECT mj.id, mj.user_id, $3, $4, $5, $6, $7, $8, $9
		FROM merge_jobs mj
		WHERE mj.id = $1 AND mj.user_id = $2
		RETURNING id, created_at, updated_at`

	err = r.pool.QueryRow(ctx, q,
		rec.JobID,
		rec.UserID,
		string(rec.Platform),
		rec.Title,
		rec.Description,
		tagsJSON,
		string(rec.PrivacyStatus),
		string(rec.Status),
		rec.ScheduledFor,
	).Scan(&rec.ID, &rec.CreatedAt, &rec.UpdatedAt)
	if err != nil {
		mapped := mapPgError(err)
		if mapped == store.ErrNotFound {
			return fmt.Errorf("%w: merge job not found for user", store.ErrInvalidInput)
		}
		return fmt.Errorf("create publish_record: %w", mapped)
	}
	return nil
}

// GetByID fetches a publish record scoped to userID.
func (r *PublishRepo) GetByID(ctx context.Context, userID, publishID string) (*domain.PublishRecord, error) {
	q := `SELECT ` + publishColumns + ` FROM publish_records WHERE id = $1 AND user_id = $2`
	return scanPublish(r.pool.QueryRow(ctx, q, publishID, userID))
}

// ListByJob lists publish records for a job owned by userID.
func (r *PublishRepo) ListByJob(ctx context.Context, userID, jobID string) ([]domain.PublishRecord, error) {
	q := `SELECT ` + publishColumns + ` FROM publish_records WHERE job_id = $1 AND user_id = $2 ORDER BY created_at DESC`
	rows, err := r.pool.Query(ctx, q, jobID, userID)
	if err != nil {
		return nil, mapPgError(err)
	}
	defer rows.Close()

	var records []domain.PublishRecord
	for rows.Next() {
		rec, err := scanPublish(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPgError(err)
	}
	return records, nil
}

// UpdateStatus updates publishing outcome fields for a record owned by userID.
func (r *PublishRepo) UpdateStatus(ctx context.Context, userID, publishID string, status domain.PublishStatus, videoID, videoURL, errMsg *string) error {
	const q = `
		UPDATE publish_records
		SET status            = $3,
		    platform_video_id = COALESCE($4, platform_video_id),
		    platform_url      = COALESCE($5, platform_url),
		    error_message     = $6,
		    published_at      = CASE WHEN $3 = 'published' THEN COALESCE(published_at, NOW()) ELSE published_at END
		WHERE id = $1 AND user_id = $2`

	tag, err := r.pool.Exec(ctx, q, publishID, userID, string(status), videoID, videoURL, errMsg)
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}
