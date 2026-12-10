package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"

	"example.com/donposter/internal/poster"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const adminPageSelect = `SELECT id, name, title, background_type, background_value,
	elements::text, transition_type, transition_duration, display_duration,
	order_index, created_at::text, updated_at::text, version FROM pages`

const adminSlideshowSelect = `SELECT id, name, slug, page_ids::text, transition_type,
	transition_duration, display_duration, is_active, is_playing, order_index,
	created_at::text, version FROM slideshows`

func (store *Store) AdminPages(ctx context.Context) ([]poster.Record, error) {
	return store.query(ctx, adminPageSelect+" ORDER BY order_index, id")
}

func (store *Store) AdminSlideshows(ctx context.Context) ([]poster.Record, error) {
	return store.query(ctx, adminSlideshowSelect+" ORDER BY order_index, id")
}

func (store *Store) AdminPage(ctx context.Context, id int64) (poster.Record, error) {
	rows, err := store.query(ctx, adminPageSelect+" WHERE id = $1", id)
	return first(rows, err)
}

// Serializing the small number of editorial writes keeps ordering, deletion
// and selection changes consistent across simultaneous administrator sessions.
func (store *Store) write(ctx context.Context, operation func(pgx.Tx) error) error {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(782314592)"); err != nil {
		return err
	}
	if err := operation(tx); err != nil {
		var postgresError *pgconn.PgError
		if errors.As(err, &postgresError) && postgresError.Code == "23505" && postgresError.ConstraintName == "slideshows_slug_key" {
			return poster.ErrSlugTaken
		}
		return err
	}
	return tx.Commit(ctx)
}

func (store *Store) CreatePage(ctx context.Context, input poster.PageInput) (int64, error) {
	var id int64
	err := store.write(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO pages
			(name, title, background_type, background_value, elements, transition_type,
			transition_duration, display_duration, order_index)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,(SELECT COALESCE(MAX(order_index),0)+1 FROM pages)) RETURNING id`,
			input.Name, input.Title, input.BackgroundType, input.BackgroundValue, input.Elements,
			input.TransitionType, input.TransitionDuration, input.DisplayDuration).Scan(&id)
	})
	return id, err
}

func (store *Store) UpdatePage(ctx context.Context, id int64, input poster.PageInput) error {
	return store.write(ctx, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `UPDATE pages SET name=$1, title=$2, background_type=$3,
			background_value=$4, elements=$5, transition_type=$6, transition_duration=$7,
			display_duration=$8, updated_at=CURRENT_TIMESTAMP, version=version+1
			WHERE id=$9 AND version=$10`, input.Name, input.Title, input.BackgroundType,
			input.BackgroundValue, input.Elements, input.TransitionType,
			input.TransitionDuration, input.DisplayDuration, id, input.Version)
		return changed(result, err)
	})
}

func (store *Store) DuplicatePage(ctx context.Context, id, version int64) (int64, error) {
	var copyID int64
	err := store.write(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO pages
			(name,title,background_type,background_value,elements,transition_type,transition_duration,display_duration,order_index)
			SELECT LEFT(name,180)||' — копия',title,background_type,background_value,elements,
			transition_type,transition_duration,display_duration,(SELECT COALESCE(MAX(order_index),0)+1 FROM pages)
			FROM pages WHERE id=$1 AND version=$2 RETURNING id`, id, version).Scan(&copyID)
		if errors.Is(err, pgx.ErrNoRows) {
			return poster.ErrConflict
		}
		return err
	})
	return copyID, err
}

func (store *Store) DeletePage(ctx context.Context, id, version int64) error {
	return store.write(ctx, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, "DELETE FROM pages WHERE id=$1 AND version=$2", id, version)
		if err := changed(result, err); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE slideshows SET page_ids=COALESCE((
			SELECT jsonb_agg(item ORDER BY position) FROM jsonb_array_elements(page_ids)
			WITH ORDINALITY AS entries(item,position) WHERE item #>> '{}' <> $1
		), '[]'::jsonb), version=version+1 WHERE EXISTS (
			SELECT 1 FROM jsonb_array_elements(page_ids) AS entry WHERE entry #>> '{}' = $1
		)`, fmt.Sprint(id))
		return err
	})
}

func (store *Store) CreateSlideshow(ctx context.Context, input poster.SlideshowInput) (int64, error) {
	if input.Slug == "" {
		var token [8]byte
		if _, err := rand.Read(token[:]); err != nil {
			return 0, err
		}
		input.Slug = "slideshow-" + hex.EncodeToString(token[:])
	}
	var id int64
	err := store.write(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO slideshows
			(name,slug,page_ids,transition_type,transition_duration,display_duration,order_index)
			VALUES ($1,$2,$3,$4,$5,$6,(SELECT COALESCE(MAX(order_index),0)+1 FROM slideshows)) RETURNING id`,
			input.Name, input.Slug, input.PageIDs, input.TransitionType,
			input.TransitionDuration, input.DisplayDuration).Scan(&id)
	})
	return id, err
}

func (store *Store) UpdateSlideshow(ctx context.Context, id int64, input poster.SlideshowInput) error {
	return store.write(ctx, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `UPDATE slideshows SET name=$1,slug=$2,page_ids=$3,
			transition_type=$4,transition_duration=$5,display_duration=$6,version=version+1
			WHERE id=$7 AND version=$8`, input.Name, input.Slug, input.PageIDs,
			input.TransitionType, input.TransitionDuration, input.DisplayDuration, id, input.Version)
		return changed(result, err)
	})
}

func (store *Store) DeleteSlideshow(ctx context.Context, id, version int64) error {
	return store.write(ctx, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, "DELETE FROM slideshows WHERE id=$1 AND version=$2", id, version)
		return changed(result, err)
	})
}

func (store *Store) SetPlayback(ctx context.Context, id, version int64, playing bool) error {
	flag := int64(0)
	if playing {
		flag = 1
	}
	return store.write(ctx, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `UPDATE slideshows SET is_playing=$1::bigint,
			is_active=CASE WHEN $1::bigint=1 THEN 1 ELSE is_active END,version=version+1 WHERE id=$2 AND version=$3`, flag, id, version)
		return changed(result, err)
	})
}

func (store *Store) ReorderSlideshows(ctx context.Context, items []poster.VersionedID) error {
	return store.write(ctx, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM slideshows").Scan(&count); err != nil {
			return err
		}
		if count != len(items) {
			return poster.ErrConflict
		}
		seen := make(map[int64]bool, len(items))
		for index, item := range items {
			if seen[item.ID] {
				return poster.ErrConflict
			}
			seen[item.ID] = true
			result, err := tx.Exec(ctx, `UPDATE slideshows SET order_index=$1,version=version+1 WHERE id=$2 AND version=$3`, index, item.ID, item.Version)
			if err := changed(result, err); err != nil {
				return err
			}
		}
		return nil
	})
}

func changed(result pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return poster.ErrConflict
	}
	return nil
}
