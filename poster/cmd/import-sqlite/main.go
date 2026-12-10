package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"example.com/donposter/internal/importer"
	"example.com/donposter/internal/sqlite"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		slog.Error("Import failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	path := flag.String("source", "data/poster.db", "Path to an independent SQLite backup")
	flag.Parse()
	connectionString := os.Getenv("DATABASE_URL")
	config, err := pgxpool.ParseConfig(connectionString)
	if connectionString == "" || err != nil {
		return fmt.Errorf("a valid DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	source, err := sqlite.Open(ctx, *path)
	if err != nil {
		return err
	}
	defer source.Close()
	pages, err := source.Pages(ctx)
	if err != nil {
		return err
	}
	slideshows, err := source.Slideshows(ctx)
	if err != nil {
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := importer.Import(ctx, pool, pages, slideshows); err != nil {
		return err
	}
	slog.Info("Snapshot imported", "pages", len(pages), "slideshows", len(slideshows))
	return nil
}
