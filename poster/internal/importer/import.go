package importer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"example.com/donposter/internal/poster"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrDestinationNotEmpty = errors.New("destination contains pages or slideshows; import requires an empty database")

var pageColumns = []string{
	"id", "name", "title", "background_type", "background_value", "elements",
	"transition_type", "transition_duration", "display_duration", "order_index",
	"created_at", "updated_at",
}

var slideshowColumns = []string{
	"id", "name", "slug", "page_ids", "transition_type", "transition_duration",
	"display_duration", "is_active", "is_playing", "order_index", "created_at",
}

// Import copies both collections atomically and refuses to replace existing data.
func Import(ctx context.Context, pool *pgxpool.Pool, pages, slideshows []poster.Record) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, "LOCK TABLE pages, slideshows IN EXCLUSIVE MODE"); err != nil {
		return err
	}
	var occupied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pages)
		OR EXISTS (SELECT 1 FROM slideshows)`).Scan(&occupied); err != nil {
		return err
	}
	if occupied {
		return ErrDestinationNotEmpty
	}
	if err := copyRecords(ctx, tx, "pages", pageColumns, pages); err != nil {
		return err
	}
	if err := copyRecords(ctx, tx, "slideshows", slideshowColumns, slideshows); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		SELECT setval(pg_get_serial_sequence('pages', 'id'), GREATEST(COALESCE(MAX(id), 1), 1), COUNT(*) > 0) FROM pages;
		SELECT setval(pg_get_serial_sequence('slideshows', 'id'), GREATEST(COALESCE(MAX(id), 1), 1), COUNT(*) > 0) FROM slideshows;
	`, pgx.QueryExecModeSimpleProtocol); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func copyRecords(ctx context.Context, tx pgx.Tx, table string, columns []string, records []poster.Record) error {
	rows := make([][]any, 0, len(records))
	for _, record := range records {
		row := make([]any, len(columns))
		for i, column := range columns {
			value := record[column]
			if (column == "created_at" || column == "updated_at") && value != nil {
				text, ok := value.(string)
				if !ok {
					return fmt.Errorf("%s id %v: %s must be a timestamp string", table, record["id"], column)
				}
				parsed, err := time.Parse("2006-01-02 15:04:05.999999999", text)
				if err != nil {
					return fmt.Errorf("%s id %v: invalid %s: %w", table, record["id"], column, err)
				}
				value = parsed
			}
			row[i] = value
		}
		rows = append(rows, row)
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{table}, columns, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("import %s: %w", table, err)
	}
	return nil
}
