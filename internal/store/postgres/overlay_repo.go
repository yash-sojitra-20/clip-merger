package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yash-sojitra-20/clip-merger/internal/domain"
	"github.com/yash-sojitra-20/clip-merger/internal/store"
)

// OverlayRepo implements store.OverlayRepository on PostgreSQL.
type OverlayRepo struct {
	pool *pgxpool.Pool
}

// Create inserts a styled FFmpeg drawtext overlay record for a merge job or job_clip.
func (r *OverlayRepo) Create(ctx context.Context, overlay *domain.TextOverlay) error {
	if overlay.FontFamily == "" {
		overlay.FontFamily = "DejaVu Sans"
	}
	if overlay.FontSize == 0 {
		overlay.FontSize = 36
	}
	if overlay.FontColor == "" {
		overlay.FontColor = "#FFFFFF"
	}
	if overlay.BoxColor == "" {
		overlay.BoxColor = "#000000@0.6"
	}
	if overlay.PositionX == "" {
		overlay.PositionX = "(w-text_w)/2"
	}
	if overlay.PositionY == "" {
		overlay.PositionY = "h-th-40"
	}

	const q = `
		INSERT INTO text_overlays (
			job_id, job_clip_id, text_content, font_family, font_size, font_color,
			box_enabled, box_color, box_border_w, position_x, position_y,
			start_offset_ms, end_offset_ms, layer_order
		)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14
		WHERE $2::uuid IS NULL
		   OR EXISTS (SELECT 1 FROM job_clips jc WHERE jc.id = $2 AND jc.job_id = $1)
		RETURNING id, created_at`

	err := r.pool.QueryRow(ctx, q,
		overlay.JobID,
		overlay.JobClipID,
		overlay.TextContent,
		overlay.FontFamily,
		overlay.FontSize,
		overlay.FontColor,
		overlay.BoxEnabled,
		overlay.BoxColor,
		overlay.BoxBorderW,
		overlay.PositionX,
		overlay.PositionY,
		overlay.StartOffsetMS,
		overlay.EndOffsetMS,
		overlay.LayerOrder,
	).Scan(&overlay.ID, &overlay.CreatedAt)
	if err != nil {
		mapped := mapPgError(err)
		if mapped == store.ErrNotFound {
			return fmt.Errorf("%w: job_clip does not belong to job", store.ErrInvalidInput)
		}
		return fmt.Errorf("create text_overlay: %w", mapped)
	}
	return nil
}

// ListByJob returns overlays for a user's merge job ordered by layer_order.
func (r *OverlayRepo) ListByJob(ctx context.Context, userID, jobID string) ([]domain.TextOverlay, error) {
	const q = `
		SELECT o.id, o.job_id, o.job_clip_id, o.text_content, o.font_family, o.font_size, o.font_color,
		       o.box_enabled, o.box_color, o.box_border_w, o.position_x, o.position_y,
		       o.start_offset_ms, o.end_offset_ms, o.layer_order, o.created_at
		FROM text_overlays o
		INNER JOIN merge_jobs mj ON mj.id = o.job_id
		WHERE o.job_id = $1 AND mj.user_id = $2
		ORDER BY o.layer_order ASC, o.created_at ASC`

	rows, err := r.pool.Query(ctx, q, jobID, userID)
	if err != nil {
		return nil, mapPgError(err)
	}
	defer rows.Close()

	var overlays []domain.TextOverlay
	for rows.Next() {
		var o domain.TextOverlay
		if err := rows.Scan(
			&o.ID,
			&o.JobID,
			&o.JobClipID,
			&o.TextContent,
			&o.FontFamily,
			&o.FontSize,
			&o.FontColor,
			&o.BoxEnabled,
			&o.BoxColor,
			&o.BoxBorderW,
			&o.PositionX,
			&o.PositionY,
			&o.StartOffsetMS,
			&o.EndOffsetMS,
			&o.LayerOrder,
			&o.CreatedAt,
		); err != nil {
			return nil, mapPgError(err)
		}
		overlays = append(overlays, o)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPgError(err)
	}
	return overlays, nil
}

// Delete removes an overlay belonging to a job owned by userID.
func (r *OverlayRepo) Delete(ctx context.Context, userID, overlayID string) error {
	const q = `
		DELETE FROM text_overlays o
		USING merge_jobs mj
		WHERE o.id = $1 AND o.job_id = mj.id AND mj.user_id = $2`

	tag, err := r.pool.Exec(ctx, q, overlayID, userID)
	if err != nil {
		return mapPgError(err)
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}
