package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Migration represents a versioned up/down SQL migration pair.
type Migration struct {
	Version int
	Name    string
	UpSQL   string
	DownSQL string
}

// AppliedMigration records the state of a migration in the database.
type AppliedMigration struct {
	Version   int
	Name      string
	Applied   bool
	AppliedAt *time.Time
}

const createSchemaMigrationsTableSQL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version    INT PRIMARY KEY,
	name       TEXT NOT NULL,
	applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);`

// LoadMigrations reads and pairs <version>_<name>.up.sql and .down.sql files from fsys.
func LoadMigrations(fsys fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations directory: %w", err)
	}

	byVersion := make(map[int]*Migration)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		filename := entry.Name()
		var direction string
		var stem string
		switch {
		case strings.HasSuffix(filename, ".up.sql"):
			direction = "up"
			stem = strings.TrimSuffix(filename, ".up.sql")
		case strings.HasSuffix(filename, ".down.sql"):
			direction = "down"
			stem = strings.TrimSuffix(filename, ".down.sql")
		default:
			continue
		}

		parts := strings.SplitN(stem, "_", 2)
		if len(parts) != 2 || parts[1] == "" {
			return nil, fmt.Errorf("invalid migration filename %q: expected <version>_<name>.(up|down).sql", filename)
		}
		version, err := strconv.Atoi(parts[0])
		if err != nil || version <= 0 {
			return nil, fmt.Errorf("invalid migration version in %q", filename)
		}

		contentBytes, err := fs.ReadFile(fsys, filename)
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", filename, err)
		}

		m, ok := byVersion[version]
		if !ok {
			m = &Migration{Version: version, Name: parts[1]}
			byVersion[version] = m
		} else if m.Name != parts[1] {
			return nil, fmt.Errorf("migration version %d has mismatched names %q and %q", version, m.Name, parts[1])
		}

		if direction == "up" {
			m.UpSQL = string(contentBytes)
		} else {
			m.DownSQL = string(contentBytes)
		}
	}

	migrations := make([]Migration, 0, len(byVersion))
	for _, m := range byVersion {
		if strings.TrimSpace(m.UpSQL) == "" {
			return nil, fmt.Errorf("migration %d (%s) is missing .up.sql", m.Version, m.Name)
		}
		if strings.TrimSpace(m.DownSQL) == "" {
			return nil, fmt.Errorf("migration %d (%s) is missing .down.sql", m.Version, m.Name)
		}
		migrations = append(migrations, *m)
	}

	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].Version < migrations[j].Version
	})
	return migrations, nil
}

// MigrateUp applies all pending up migrations in ascending version order.
func MigrateUp(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) ([]Migration, error) {
	if pool == nil {
		return nil, errors.New("database pool is nil")
	}
	migrations, err := LoadMigrations(fsys)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(ctx, createSchemaMigrationsTableSQL); err != nil {
		return nil, fmt.Errorf("ensure schema_migrations table: %w", err)
	}

	applied, err := fetchAppliedVersions(ctx, pool)
	if err != nil {
		return nil, err
	}

	var executed []Migration
	for _, m := range migrations {
		if _, ok := applied[m.Version]; ok {
			continue
		}
		if err := applyMigrationStep(ctx, pool, m.UpSQL, func(tx pgx.Tx) error {
			_, execErr := tx.Exec(ctx, `INSERT INTO schema_migrations (version, name) VALUES ($1, $2)`, m.Version, m.Name)
			return execErr
		}); err != nil {
			return executed, fmt.Errorf("apply up migration %06d_%s: %w", m.Version, m.Name, err)
		}
		executed = append(executed, m)
	}
	return executed, nil
}

// MigrateDown rolls back up to `steps` applied migrations in descending order.
// When steps <= 0, all applied migrations are rolled back.
func MigrateDown(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, steps int) ([]Migration, error) {
	if pool == nil {
		return nil, errors.New("database pool is nil")
	}
	migrations, err := LoadMigrations(fsys)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(ctx, createSchemaMigrationsTableSQL); err != nil {
		return nil, fmt.Errorf("ensure schema_migrations table: %w", err)
	}

	applied, err := fetchAppliedVersions(ctx, pool)
	if err != nil {
		return nil, err
	}

	var rolledBack []Migration
	for i := len(migrations) - 1; i >= 0; i-- {
		if steps > 0 && len(rolledBack) >= steps {
			break
		}
		m := migrations[i]
		if _, ok := applied[m.Version]; !ok {
			continue
		}
		if err := applyMigrationStep(ctx, pool, m.DownSQL, func(tx pgx.Tx) error {
			_, execErr := tx.Exec(ctx, `DELETE FROM schema_migrations WHERE version = $1`, m.Version)
			return execErr
		}); err != nil {
			return rolledBack, fmt.Errorf("apply down migration %06d_%s: %w", m.Version, m.Name, err)
		}
		rolledBack = append(rolledBack, m)
	}
	return rolledBack, nil
}

// MigrationStatus returns the applied/pending status for every known migration.
func MigrationStatus(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) ([]AppliedMigration, error) {
	if pool == nil {
		return nil, errors.New("database pool is nil")
	}
	migrations, err := LoadMigrations(fsys)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(ctx, createSchemaMigrationsTableSQL); err != nil {
		return nil, fmt.Errorf("ensure schema_migrations table: %w", err)
	}

	applied, err := fetchAppliedVersions(ctx, pool)
	if err != nil {
		return nil, err
	}

	status := make([]AppliedMigration, 0, len(migrations))
	for _, m := range migrations {
		ts, ok := applied[m.Version]
		var appliedAt *time.Time
		if ok {
			t := ts
			appliedAt = &t
		}
		status = append(status, AppliedMigration{
			Version:   m.Version,
			Name:      m.Name,
			Applied:   ok,
			AppliedAt: appliedAt,
		})
	}
	return status, nil
}

func fetchAppliedVersions(ctx context.Context, pool *pgxpool.Pool) (map[int]time.Time, error) {
	rows, err := pool.Query(ctx, `SELECT version, applied_at FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("query schema_migrations: %w", err)
	}
	defer rows.Close()

	applied := make(map[int]time.Time)
	for rows.Next() {
		var version int
		var appliedAt time.Time
		if err := rows.Scan(&version, &appliedAt); err != nil {
			return nil, fmt.Errorf("scan schema_migrations row: %w", err)
		}
		applied[version] = appliedAt
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate schema_migrations: %w", err)
	}
	return applied, nil
}

func applyMigrationStep(ctx context.Context, pool *pgxpool.Pool, sqlBody string, recordFn func(pgx.Tx) error) error {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin migration tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, sqlBody); err != nil {
		return fmt.Errorf("execute SQL: %w", err)
	}
	if err := recordFn(tx); err != nil {
		return fmt.Errorf("update schema_migrations: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migration tx: %w", err)
	}
	return nil
}
