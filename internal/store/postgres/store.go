package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yash-sojitra-20/clip-merger/internal/store"
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
)

// Store aggregates all PostgreSQL repository implementations backed by a shared pool.
type Store struct {
	pool     *pgxpool.Pool
	Users    *UserRepo
	Clips    *ClipRepo
	Jobs     *JobRepo
	Overlays *OverlayRepo
	Publish  *PublishRepo
}

// NewStore creates a Store and its sub-repositories using the provided pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		pool:     pool,
		Users:    &UserRepo{pool: pool},
		Clips:    &ClipRepo{pool: pool},
		Jobs:     &JobRepo{pool: pool},
		Overlays: &OverlayRepo{pool: pool},
		Publish:  &PublishRepo{pool: pool},
	}
}

func normalizePagination(filter store.ListFilter) (limit, offset int) {
	limit = filter.Limit
	if limit <= 0 {
		limit = defaultListLimit
	} else if limit > maxListLimit {
		limit = maxListLimit
	}
	offset = filter.Offset
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func mapPgError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // unique_violation
			return fmt.Errorf("%w: %s", store.ErrConflict, pgErr.ConstraintName)
		case "23503", "23514", "22P02": // foreign_key_violation, check_violation, invalid_text_representation
			return fmt.Errorf("%w: %s", store.ErrInvalidInput, pgErr.Message)
		}
	}
	return err
}

func withTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}
