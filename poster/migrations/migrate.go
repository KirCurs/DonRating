package migrations

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed *.up.sql
var files embed.FS

type migration struct {
	version int64
	name    string
	sql     string
}

func loadMigrations(source fs.FS) ([]migration, error) {
	names, err := fs.Glob(source, "*.up.sql")
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no DonPoster migrations found")
	}
	scripts := make([]migration, 0, len(names))
	// Glob sorts names lexically. Fixed-width prefixes make that the version order.
	for i, name := range names {
		version := int64(i + 1)
		prefix := fmt.Sprintf("%06d_", version)
		description, ok := strings.CutPrefix(strings.TrimSuffix(name, ".up.sql"), prefix)
		if !ok || strings.TrimSpace(description) == "" {
			return nil, fmt.Errorf("expected migration %s<name>.up.sql, found %q", prefix, name)
		}
		body, err := fs.ReadFile(source, name)
		if err != nil {
			return nil, err
		}
		sql := strings.TrimSpace(string(body))
		if sql == "" {
			return nil, fmt.Errorf("empty migration %q", name)
		}
		scripts = append(scripts, migration{version: version, name: name, sql: sql})
	}
	return scripts, nil
}

func Apply(ctx context.Context, pool *pgxpool.Pool) error {
	scripts, err := loadMigrations(files)
	if err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(782314591)"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version BIGINT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil {
		return err
	}
	applied, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	// The journal must be an exact prefix of this binary's migration set.
	for i, version := range applied {
		if version > int64(len(scripts)) {
			return fmt.Errorf("database version %d is newer than supported version %d", version, len(scripts))
		}
		if version != int64(i+1) {
			return fmt.Errorf("invalid migration history: expected version %d, found %d", i+1, version)
		}
	}
	for _, script := range scripts[len(applied):] {
		if _, err := tx.Exec(ctx, script.sql, pgx.QueryExecModeSimpleProtocol); err != nil {
			return fmt.Errorf("apply %s: %w", script.name, err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", script.version); err != nil {
			return fmt.Errorf("record %s: %w", script.name, err)
		}
	}
	return tx.Commit(ctx)
}
