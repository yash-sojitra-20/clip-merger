package db

import (
	"context"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/yash-sojitra-20/clip-merger/migrations"
)

func TestLoadMigrationsFromEmbeddedFS(t *testing.T) {
	migs, err := LoadMigrations(migrations.FS)
	if err != nil {
		t.Fatalf("expected embedded migrations to load cleanly, got: %v", err)
	}
	if len(migs) == 0 {
		t.Fatal("expected at least one embedded migration")
	}
	if migs[0].Version != 1 || migs[0].Name != "init_schema" {
		t.Errorf("unexpected first migration: %+v", migs[0])
	}
}

func TestLoadMigrationsValidation(t *testing.T) {
	tests := []struct {
		name string
		fs   fstest.MapFS
	}{
		{
			name: "missing down file",
			fs: fstest.MapFS{
				"000001_init.up.sql": {Data: []byte("CREATE TABLE t(id int);")},
			},
		},
		{
			name: "missing up file",
			fs: fstest.MapFS{
				"000001_init.down.sql": {Data: []byte("DROP TABLE t;")},
			},
		},
		{
			name: "mismatched names",
			fs: fstest.MapFS{
				"000001_alpha.up.sql":  {Data: []byte("SELECT 1;")},
				"000001_beta.down.sql": {Data: []byte("SELECT 1;")},
			},
		},
		{
			name: "invalid version",
			fs: fstest.MapFS{
				"abc_init.up.sql":   {Data: []byte("SELECT 1;")},
				"abc_init.down.sql": {Data: []byte("SELECT 1;")},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadMigrations(tc.fs); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestNewPoolValidation(t *testing.T) {
	ctx := context.Background()
	if _, err := NewPool(ctx, PoolConfig{}); err == nil {
		t.Fatal("expected error for empty database URL")
	}
	if _, err := NewPool(ctx, PoolConfig{DatabaseURL: "://bad-url"}); err == nil {
		t.Fatal("expected error for invalid database URL")
	}
	if err := HealthCheck(nil)(ctx); err == nil {
		t.Fatal("expected error when HealthCheck receives nil pool")
	}
}

func TestMigrationsRoundTripIntegration(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping live PostgreSQL migration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := NewPool(ctx, PoolConfig{
		DatabaseURL:    dbURL,
		MaxConns:       4,
		MinConns:       1,
		ConnectTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("failed to connect to test database: %v", err)
	}
	defer pool.Close()

	if err := HealthCheck(pool)(ctx); err != nil {
		t.Fatalf("health check failed: %v", err)
	}

	// Clean slate, migrate up, verify idempotency, migrate down, migrate up again.
	if _, err := MigrateDown(ctx, pool, migrations.FS, 0); err != nil {
		t.Fatalf("initial migrate down failed: %v", err)
	}

	applied, err := MigrateUp(ctx, pool, migrations.FS)
	if err != nil {
		t.Fatalf("migrate up failed: %v", err)
	}
	if len(applied) == 0 {
		t.Fatal("expected migrations to be applied")
	}

	reapplied, err := MigrateUp(ctx, pool, migrations.FS)
	if err != nil {
		t.Fatalf("second migrate up failed: %v", err)
	}
	if len(reapplied) != 0 {
		t.Errorf("expected 0 pending migrations on re-run, got %d", len(reapplied))
	}

	statuses, err := MigrationStatus(ctx, pool, migrations.FS)
	if err != nil {
		t.Fatalf("migration status failed: %v", err)
	}
	for _, st := range statuses {
		if !st.Applied {
			t.Errorf("expected migration %d to be applied", st.Version)
		}
	}

	rolledBack, err := MigrateDown(ctx, pool, migrations.FS, 1)
	if err != nil {
		t.Fatalf("migrate down failed: %v", err)
	}
	if len(rolledBack) != 1 {
		t.Errorf("expected 1 rolled back migration, got %d", len(rolledBack))
	}

	if _, err := MigrateUp(ctx, pool, migrations.FS); err != nil {
		t.Fatalf("final migrate up failed: %v", err)
	}
}
