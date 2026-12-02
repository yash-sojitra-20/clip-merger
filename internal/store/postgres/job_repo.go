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

// JobRepo implements store.JobRepository on PostgreSQL.
type JobRepo struct {
	pool *pgxpool.Pool
}

const jobColumns = `
	id, user_id, title, description, source_type, source_folder_id, batch_date,
	idempotency_key, status, output_format, target_width, target_height, target_fps,
	output_storage_provider, output_storage_path, output_duration_ms, output_size_bytes,
	error_message, retry_count, started_at, completed_at, created_at, updated_at`

func scanJob(row pgx.Row) (*domain.MergeJob, error) {
	var j domain.MergeJob
	err := row.Scan(
		&j.ID,
		&j.UserID,
		&j.Title,
		&j.Description,
		&j.SourceType,
		&j.SourceFolderID,
		&j.BatchDate,
		&j.IdempotencyKey,
		&j.Status,
		&j.OutputFormat,
		&j.TargetWidth,
		&j.TargetHeight,
		&j.TargetFPS,
		&j.OutputStorageProvider,
		&j.OutputStoragePath,
		&j.OutputDurationMS,
		&j.OutputSizeBytes,
		&j.ErrorMessage,
		&j.RetryCount,
		&j.StartedAt,
		&j.CompletedAt,
		&j.CreatedAt,
		&j.UpdatedAt,
	)
	if err != nil {
		return nil, mapPgError(err)
	}
	return &j, nil
}

func applyJobDefaults(job *domain.MergeJob) {
	if job.SourceType == "" {
		job.SourceType = domain.JobSourceAPIUpload
	}
	if job.Status == "" {
		job.Status = domain.JobStatusPending
	}
	if job.OutputFormat == "" {
		job.OutputFormat = "mp4"
	}
	if job.TargetWidth == 0 {
		job.TargetWidth = 1080
	}
	if job.TargetHeight == 0 {
		job.TargetHeight = 1920
	}
	if job.TargetFPS == 0 {
		job.TargetFPS = 30
	}
	if job.OutputStorageProvider == "" {
		job.OutputStorageProvider = domain.StorageProviderLocal
	}
}

// CreateWithClips atomically creates a merge job, assigns its ranked clips (verifying clip ownership),
// and records an initial job_created audit event.
func (r *JobRepo) CreateWithClips(ctx context.Context, job *domain.MergeJob, clips []domain.JobClip) error {
	applyJobDefaults(job)

	return withTx(ctx, r.pool, func(tx pgx.Tx) error {
		const insertJobSQL = `
			INSERT INTO merge_jobs (
				user_id, title, description, source_type, source_folder_id, batch_date,
				idempotency_key, status, output_format, target_width, target_height,
				target_fps, output_storage_provider
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			RETURNING id, created_at, updated_at`

		err := tx.QueryRow(ctx, insertJobSQL,
			job.UserID,
			job.Title,
			job.Description,
			string(job.SourceType),
			job.SourceFolderID,
			job.BatchDate,
			job.IdempotencyKey,
			string(job.Status),
			job.OutputFormat,
			job.TargetWidth,
			job.TargetHeight,
			job.TargetFPS,
			string(job.OutputStorageProvider),
		).Scan(&job.ID, &job.CreatedAt, &job.UpdatedAt)
		if err != nil {
			return fmt.Errorf("insert merge_job: %w", mapPgError(err))
		}

		if err := insertRankedClipsTx(ctx, tx, job.UserID, job.ID, clips); err != nil {
			return err
		}

		meta, _ := json.Marshal(map[string]any{"clip_count": len(clips)})
		if _, err := tx.Exec(ctx,
			`INSERT INTO job_events (job_id, event_type, message, metadata) VALUES ($1, $2, $3, $4)`,
			job.ID, "job_created", "Merge job created", meta,
		); err != nil {
			return fmt.Errorf("insert job_created event: %w", mapPgError(err))
		}

		return nil
	})
}

func insertRankedClipsTx(ctx context.Context, tx pgx.Tx, userID, jobID string, clips []domain.JobClip) error {
	if len(clips) == 0 {
		return nil
	}

	// Ensure every referenced clip belongs to the same user before linking.
	clipIDs := make([]string, len(clips))
	for i, c := range clips {
		clipIDs[i] = c.ClipID
	}
	var ownedCount int
	if err := tx.QueryRow(ctx,
		`SELECT COUNT(DISTINCT id) FROM clips WHERE user_id = $1 AND id = ANY($2::uuid[])`,
		userID, clipIDs,
	).Scan(&ownedCount); err != nil {
		return fmt.Errorf("verify clip ownership: %w", mapPgError(err))
	}

	uniqueRequested := make(map[string]struct{}, len(clipIDs))
	for _, id := range clipIDs {
		uniqueRequested[id] = struct{}{}
	}
	if ownedCount != len(uniqueRequested) {
		return fmt.Errorf("%w: one or more clips do not exist for user", store.ErrInvalidInput)
	}

	const insertClipSQL = `
		INSERT INTO job_clips (job_id, clip_id, rank_position, rank_score, trim_start_ms, trim_end_ms)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at`

	for i := range clips {
		clips[i].JobID = jobID
		if err := tx.QueryRow(ctx, insertClipSQL,
			jobID,
			clips[i].ClipID,
			clips[i].RankPosition,
			clips[i].RankScore,
			clips[i].TrimStartMS,
			clips[i].TrimEndMS,
		).Scan(&clips[i].ID, &clips[i].CreatedAt); err != nil {
			return fmt.Errorf("insert job_clip: %w", mapPgError(err))
		}
	}
	return nil
}

// GetByID fetches a merge job scoped to userID.
func (r *JobRepo) GetByID(ctx context.Context, userID, jobID string) (*domain.MergeJob, error) {
	q := `SELECT ` + jobColumns + ` FROM merge_jobs WHERE id = $1 AND user_id = $2`
	return scanJob(r.pool.QueryRow(ctx, q, jobID, userID))
}

// ListByUser returns merge jobs for userID, optionally filtered by status.
func (r *JobRepo) ListByUser(ctx context.Context, userID string, status *domain.JobStatus, filter store.ListFilter) ([]domain.MergeJob, error) {
	limit, offset := normalizePagination(filter)
	var rows pgx.Rows
	var err error
	if status != nil {
		q := `SELECT ` + jobColumns + ` FROM merge_jobs WHERE user_id = $1 AND status = $2 ORDER BY created_at DESC LIMIT $3 OFFSET $4`
		rows, err = r.pool.Query(ctx, q, userID, string(*status), limit, offset)
	} else {
		q := `SELECT ` + jobColumns + ` FROM merge_jobs WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3`
		rows, err = r.pool.Query(ctx, q, userID, limit, offset)
	}
	if err != nil {
		return nil, mapPgError(err)
	}
	defer rows.Close()

	var jobs []domain.MergeJob
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, *j)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPgError(err)
	}
	return jobs, nil
}

// UpdateStatus updates job status, error details, and lifecycle timestamps.
func (r *JobRepo) UpdateStatus(ctx context.Context, userID, jobID string, status domain.JobStatus, errMsg *string) error {
	const q = `
		UPDATE merge_jobs
		SET status       = $3,
		    error_message = $4,
		    started_at   = CASE WHEN $3 IN ('ingesting', 'processing') AND started_at IS NULL THEN NOW() ELSE started_at END,
		    completed_at = CASE WHEN $3 IN ('completed', 'failed', 'cancelled') THEN NOW() ELSE completed_at END,
		    retry_count  = CASE WHEN $3 = 'failed' THEN retry_count + 1 ELSE retry_count END
		WHERE id = $1 AND user_id = $2`

	tag, err := r.pool.Exec(ctx, q, jobID, userID, string(status), errMsg)
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

// UpdateOutput stores rendered video output location and metrics, marking the job completed.
func (r *JobRepo) UpdateOutput(ctx context.Context, userID, jobID string, provider domain.StorageProvider, path string, durationMS, sizeBytes int64) error {
	if provider == "" {
		provider = domain.StorageProviderLocal
	}
	const q = `
		UPDATE merge_jobs
		SET output_storage_provider = $3,
		    output_storage_path     = $4,
		    output_duration_ms      = $5,
		    output_size_bytes       = $6,
		    status                  = 'completed',
		    completed_at            = COALESCE(completed_at, NOW())
		WHERE id = $1 AND user_id = $2`

	tag, err := r.pool.Exec(ctx, q, jobID, userID, string(provider), path, durationMS, sizeBytes)
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

// ReplaceClipRanks atomically replaces the ranked clip list for a user's merge job.
func (r *JobRepo) ReplaceClipRanks(ctx context.Context, userID, jobID string, clips []domain.JobClip) error {
	return withTx(ctx, r.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM merge_jobs WHERE id = $1 AND user_id = $2)`, jobID, userID).Scan(&exists); err != nil {
			return mapPgError(err)
		}
		if !exists {
			return store.ErrNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM job_clips WHERE job_id = $1`, jobID); err != nil {
			return mapPgError(err)
		}
		return insertRankedClipsTx(ctx, tx, userID, jobID, clips)
	})
}

// ListJobClips returns ordered clips assigned to a user's merge job.
func (r *JobRepo) ListJobClips(ctx context.Context, userID, jobID string) ([]domain.JobClip, error) {
	const q = `
		SELECT jc.id, jc.job_id, jc.clip_id, jc.rank_position, jc.rank_score, jc.trim_start_ms, jc.trim_end_ms, jc.created_at
		FROM job_clips jc
		INNER JOIN merge_jobs mj ON mj.id = jc.job_id
		WHERE jc.job_id = $1 AND mj.user_id = $2
		ORDER BY jc.rank_position ASC`

	rows, err := r.pool.Query(ctx, q, jobID, userID)
	if err != nil {
		return nil, mapPgError(err)
	}
	defer rows.Close()

	var items []domain.JobClip
	for rows.Next() {
		var jc domain.JobClip
		if err := rows.Scan(
			&jc.ID,
			&jc.JobID,
			&jc.ClipID,
			&jc.RankPosition,
			&jc.RankScore,
			&jc.TrimStartMS,
			&jc.TrimEndMS,
			&jc.CreatedAt,
		); err != nil {
			return nil, mapPgError(err)
		}
		items = append(items, jc)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPgError(err)
	}
	return items, nil
}

// AddEvent appends an audit event to job_events.
func (r *JobRepo) AddEvent(ctx context.Context, event *domain.JobEvent) error {
	meta := event.Metadata
	if len(meta) == 0 {
		meta = json.RawMessage(`{}`)
	}
	const q = `
		INSERT INTO job_events (job_id, event_type, message, metadata)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`

	if err := r.pool.QueryRow(ctx, q, event.JobID, event.EventType, event.Message, meta).Scan(&event.ID, &event.CreatedAt); err != nil {
		return mapPgError(err)
	}
	return nil
}

// ListEvents returns job audit events for a user's merge job, newest first.
func (r *JobRepo) ListEvents(ctx context.Context, userID, jobID string) ([]domain.JobEvent, error) {
	const q = `
		SELECT je.id, je.job_id, je.event_type, je.message, je.metadata, je.created_at
		FROM job_events je
		INNER JOIN merge_jobs mj ON mj.id = je.job_id
		WHERE je.job_id = $1 AND mj.user_id = $2
		ORDER BY je.created_at DESC, je.id DESC`

	rows, err := r.pool.Query(ctx, q, jobID, userID)
	if err != nil {
		return nil, mapPgError(err)
	}
	defer rows.Close()

	var events []domain.JobEvent
	for rows.Next() {
		var ev domain.JobEvent
		if err := rows.Scan(&ev.ID, &ev.JobID, &ev.EventType, &ev.Message, &ev.Metadata, &ev.CreatedAt); err != nil {
			return nil, mapPgError(err)
		}
		events = append(events, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPgError(err)
	}
	return events, nil
}
