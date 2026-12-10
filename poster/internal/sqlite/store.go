package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"example.com/donposter/internal/poster"

	_ "github.com/mattn/go-sqlite3"
)

// Record preserves the existing Python API fields, including nullable columns.
type Record = poster.Record

type Store struct {
	db *sql.DB
}

// Cast timestamps back to text so the driver preserves Python's date format.
const slideshowSelect = "SELECT *, CAST(created_at AS TEXT) AS created_at FROM slideshows"
const pageSelect = "SELECT *, CAST(created_at AS TEXT) AS created_at, CAST(updated_at AS TEXT) AS updated_at FROM pages"

func Open(ctx context.Context, path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: absolute}
	query := uri.Query()
	query.Set("mode", "ro")
	query.Set("_query_only", "true")
	query.Set("_busy_timeout", "3000")
	uri.RawQuery = query.Encode()
	db, err := sql.Open("sqlite3", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open snapshot: %w", err)
	}
	return &Store{db: db}, nil
}

func (store *Store) Close() error {
	return store.db.Close()
}

func (store *Store) Slideshows(ctx context.Context) ([]Record, error) {
	return store.query(ctx, slideshowSelect+" ORDER BY order_index, id")
}

func (store *Store) Pages(ctx context.Context) ([]Record, error) {
	return store.query(ctx, pageSelect+" ORDER BY order_index, id")
}

func (store *Store) SlideshowBySlug(ctx context.Context, slug string) (Record, error) {
	rows, err := store.query(ctx, slideshowSelect+" WHERE slug = ?", slug)
	return first(rows, err)
}

func (store *Store) SlideshowByID(ctx context.Context, id int64) (Record, error) {
	rows, err := store.query(ctx, slideshowSelect+" WHERE id = ?", id)
	return first(rows, err)
}

func (store *Store) Page(ctx context.Context, id int64) (Record, error) {
	rows, err := store.query(ctx, pageSelect+" WHERE id = ?", id)
	return first(rows, err)
}

func first(rows []Record, err error) (Record, error) {
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, poster.ErrNotFound
	}
	return rows[0], nil
}

func (store *Store) PagesForSlideshow(ctx context.Context, slideshow Record) ([]Record, error) {
	rows, err := store.query(ctx, pageSelect+" ORDER BY order_index, id")
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Record, len(rows))
	for _, page := range rows {
		byID[fmt.Sprint(page["id"])] = page
	}
	ids, ok := slideshow["page_ids"].([]any)
	if !ok {
		return nil, fmt.Errorf("slideshow page_ids must be an array")
	}
	pages := make([]Record, 0, len(ids))
	for _, id := range ids {
		if page, exists := byID[fmt.Sprint(id)]; exists {
			pages = append(pages, page)
		}
	}
	return pages, nil
}

func (store *Store) query(ctx context.Context, query string, args ...any) ([]Record, error) {
	rows, err := store.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := make([]Record, 0)
	for rows.Next() {
		values := make([]any, len(columns))
		targets := make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, err
		}
		record := make(Record, len(columns))
		for i, column := range columns {
			value := values[i]
			if column == "elements" || column == "page_ids" {
				encoded, ok := value.(string)
				if !ok {
					return nil, fmt.Errorf("%s must contain JSON text", column)
				}
				decoder := json.NewDecoder(strings.NewReader(encoded))
				decoder.UseNumber()
				if err := decoder.Decode(&value); err != nil {
					return nil, fmt.Errorf("decode %s: %w", column, err)
				}
			}
			record[column] = value
		}
		result = append(result, record)
	}
	return result, rows.Err()
}
