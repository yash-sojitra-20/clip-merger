package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/yash-sojitra-20/clip-merger/internal/config"
	"github.com/yash-sojitra-20/clip-merger/internal/db"
	"github.com/yash-sojitra-20/clip-merger/migrations"
)

func main() {
	flag.Parse()
	args := flag.Args()
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: migrate <up|down [steps]|reset|status>")
		os.Exit(2)
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration error: %v\n", err)
		os.Exit(1)
	}
	if cfg.DatabaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		os.Exit(1)
	}

	ctx := context.Background()
	pool, err := db.NewPool(ctx, db.PoolConfig{
		DatabaseURL:    cfg.DatabaseURL,
		MaxConns:       cfg.DBMaxConns,
		MinConns:       cfg.DBMinConns,
		ConnectTimeout: cfg.DBConnectTimeout,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "database connection error: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	switch args[0] {
	case "up":
		applied, err := db.MigrateUp(ctx, pool, migrations.FS)
		if err != nil {
			fmt.Fprintf(os.Stderr, "migrate up failed: %v\n", err)
			os.Exit(1)
		}
		if len(applied) == 0 {
			fmt.Println("No pending migrations.")
			return
		}
		for _, m := range applied {
			fmt.Printf("Applied %06d_%s\n", m.Version, m.Name)
		}

	case "down":
		steps := 1
		if len(args) > 1 {
			n, err := strconv.Atoi(args[1])
			if err != nil {
				fmt.Fprintf(os.Stderr, "invalid down steps %q: %v\n", args[1], err)
				os.Exit(2)
			}
			steps = n
		}
		rolledBack, err := db.MigrateDown(ctx, pool, migrations.FS, steps)
		if err != nil {
			fmt.Fprintf(os.Stderr, "migrate down failed: %v\n", err)
			os.Exit(1)
		}
		if len(rolledBack) == 0 {
			fmt.Println("No applied migrations to roll back.")
			return
		}
		for _, m := range rolledBack {
			fmt.Printf("Rolled back %06d_%s\n", m.Version, m.Name)
		}

	case "reset":
		if _, err := db.MigrateDown(ctx, pool, migrations.FS, 0); err != nil {
			fmt.Fprintf(os.Stderr, "migrate reset (down) failed: %v\n", err)
			os.Exit(1)
		}
		applied, err := db.MigrateUp(ctx, pool, migrations.FS)
		if err != nil {
			fmt.Fprintf(os.Stderr, "migrate reset (up) failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Database reset complete (%d migrations applied).\n", len(applied))

	case "status":
		statuses, err := db.MigrationStatus(ctx, pool, migrations.FS)
		if err != nil {
			fmt.Fprintf(os.Stderr, "migrate status failed: %v\n", err)
			os.Exit(1)
		}
		for _, s := range statuses {
			state := "pending"
			if s.Applied && s.AppliedAt != nil {
				state = fmt.Sprintf("applied (%s)", s.AppliedAt.UTC().Format("2006-01-02T15:04:05Z"))
			}
			fmt.Printf("%06d_%s: %s\n", s.Version, s.Name, state)
		}

	default:
		fmt.Fprintf(os.Stderr, "unknown migrate command %q (expected up, down, reset, status)\n", args[0])
		os.Exit(2)
	}
}
