package feedback

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

// An absent assignment uses the server's default slideshow. Device IDs can
// belong to the persistent registry or the explicitly configured device list.
func (s *Store) GetDeviceSlideshow(ctx context.Context, id string) (string, error) {
	var slug string
	err := s.db.QueryRow(ctx, "SELECT slideshow_slug FROM device_slideshows WHERE device_id=$1", id).Scan(&slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return slug, err
}
func (s *Store) ListDeviceSlideshows(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.Query(ctx, "SELECT device_id, slideshow_slug FROM device_slideshows")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]string)
	for rows.Next() {
		var id, slug string
		if err := rows.Scan(&id, &slug); err != nil {
			return nil, err
		}
		result[id] = slug
	}
	return result, rows.Err()
}
func (s *Store) SetDeviceSlideshow(ctx context.Context, id, slug string) error {
	if slug == "" {
		_, err := s.db.Exec(ctx, "DELETE FROM device_slideshows WHERE device_id=$1", id)
		return err
	}
	_, err := s.db.Exec(ctx, `INSERT INTO device_slideshows(device_id, slideshow_slug) VALUES ($1,$2)
 ON CONFLICT(device_id) DO UPDATE SET slideshow_slug=EXCLUDED.slideshow_slug, updated_at=NOW()`, id, slug)
	return err
}
