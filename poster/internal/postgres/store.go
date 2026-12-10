package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"example.com/donposter/internal/poster"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
}

const slideshowSelect = `SELECT id, name, slug, page_ids::text, transition_type,
	transition_duration, display_duration, is_active, is_playing, order_index,
	created_at::text FROM slideshows`

const pageSelect = `SELECT id, name, title, background_type, background_value,
	elements::text, transition_type, transition_duration, display_duration,
	order_index, created_at::text, updated_at::text FROM pages`

func Open(ctx context.Context, connectionString string) (*Store, error) {
	config, err := pgxpool.ParseConfig(connectionString)
	if err != nil {
		// A connection string can contain credentials. Keep it out of errors.
		return nil, fmt.Errorf("invalid DATABASE_URL")
	}
	config.MaxConns = 5
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	return &Store{pool: pool}, nil
}

func (store *Store) Close() {
	store.pool.Close()
}

func (store *Store) Ping(ctx context.Context) error { return store.pool.Ping(ctx) }

func (store *Store) Slideshows(ctx context.Context) ([]poster.Record, error) {
	return store.query(ctx, slideshowSelect+" ORDER BY order_index, id")
}

func (store *Store) SlideshowBySlug(ctx context.Context, slug string) (poster.Record, error) {
	rows, err := store.query(ctx, slideshowSelect+" WHERE slug = $1", slug)
	return first(rows, err)
}

func (store *Store) SlideshowByID(ctx context.Context, id int64) (poster.Record, error) {
	rows, err := store.query(ctx, slideshowSelect+" WHERE id = $1", id)
	return first(rows, err)
}

func (store *Store) Page(ctx context.Context, id int64) (poster.Record, error) {
	rows, err := store.query(ctx, pageSelect+" WHERE id = $1", id)
	return first(rows, err)
}

func first(rows []poster.Record, err error) (poster.Record, error) {
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, poster.ErrNotFound
	}
	return rows[0], nil
}

func (store *Store) PagesForSlideshow(ctx context.Context, slideshow poster.Record) ([]poster.Record, error) {
	rows, err := store.query(ctx, pageSelect+" ORDER BY order_index, id")
	if err != nil {
		return nil, err
	}
	byID := make(map[string]poster.Record, len(rows))
	for _, page := range rows {
		byID[fmt.Sprint(page["id"])] = page
	}
	ids, ok := slideshow["page_ids"].([]any)
	if !ok {
		return nil, fmt.Errorf("slideshow page_ids must be an array")
	}
	pages := make([]poster.Record, 0, len(ids))
	for _, id := range ids {
		if page, exists := byID[fmt.Sprint(id)]; exists {
			pages = append(pages, page)
		}
	}
	return pages, nil
}

func (store *Store) query(ctx context.Context, query string, args ...any) ([]poster.Record, error) {
	rows, err := store.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := rows.FieldDescriptions()
	result := make([]poster.Record, 0)
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		record := make(poster.Record, len(columns))
		for i, column := range columns {
			value := values[i]
			if column.Name == "elements" || column.Name == "page_ids" {
				encoded, ok := value.(string)
				if !ok {
					return nil, fmt.Errorf("%s must contain JSON text", column.Name)
				}
				decoder := json.NewDecoder(strings.NewReader(encoded))
				decoder.UseNumber()
				if err := decoder.Decode(&value); err != nil {
					return nil, fmt.Errorf("decode %s: %w", column.Name, err)
				}
			}
			record[column.Name] = value
		}
		result = append(result, record)
	}
	return result, rows.Err()
}
