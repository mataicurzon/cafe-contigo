package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/assetstorage"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "asset audit:", err)
		os.Exit(1)
	}
}

func run() error {
	deleteOrphans := flag.Bool("delete-old-orphans", false, "remove old unreferenced local objects after reporting them")
	minimumAge := flag.Duration("min-age", 24*time.Hour, "minimum unreferenced object age before cleanup")
	flag.Parse()
	if *minimumAge < time.Hour {
		return errors.New("min-age must be at least 1h")
	}
	if flag.NArg() != 0 {
		return errors.New("unexpected arguments")
	}
	databaseURL := os.Getenv("DATABASE_URL")
	directory := os.Getenv("ASSET_LOCAL_DIR")
	if databaseURL == "" || directory == "" {
		return errors.New("DATABASE_URL and ASSET_LOCAL_DIR are required")
	}
	if backend := os.Getenv("ASSET_BACKEND"); backend != "" && backend != "local" {
		return errors.New("only ASSET_BACKEND=local is supported")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()
	rows, err := pool.Query(ctx, `SELECT original_storage_key, preview_storage_key FROM assets WHERE deleted_at IS NULL`)
	if err != nil {
		return fmt.Errorf("read asset keys: %w", err)
	}
	keys := make([]string, 0)
	for rows.Next() {
		var original, preview string
		if err := rows.Scan(&original, &preview); err != nil {
			rows.Close()
			return fmt.Errorf("read asset keys: %w", err)
		}
		keys = append(keys, original, preview)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("read asset keys: %w", err)
	}
	rows.Close()
	storage, err := assetstorage.NewLocal(directory)
	if err != nil {
		return err
	}
	defer storage.Close()
	report, err := storage.Audit(ctx, keys, assetstorage.AuditOptions{MinimumAge: *minimumAge, DeleteOldOrphans: *deleteOrphans})
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}
