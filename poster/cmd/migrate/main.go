package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"example.com/donposter/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	connectionString := os.Getenv("DATABASE_URL")
	config, err := pgxpool.ParseConfig(connectionString)
	if connectionString == "" || err != nil {
		slog.Error("A valid DATABASE_URL is required")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		slog.Error("Create migration connection", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := migrations.Apply(ctx, pool); err != nil {
		slog.Error("Apply migrations", "error", err)
		os.Exit(1)
	}
	slog.Info("Migrations applied")
}
