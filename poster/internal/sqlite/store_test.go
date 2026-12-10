package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"example.com/donposter/internal/poster"
)

func TestSnapshotReadOnlyAndLegacyOrdering(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "poster.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
		CREATE TABLE slideshows (id INTEGER PRIMARY KEY, slug TEXT, page_ids TEXT, order_index INTEGER);
		CREATE TABLE pages (id INTEGER PRIMARY KEY, title TEXT, elements TEXT, order_index INTEGER);
		INSERT INTO slideshows VALUES (1, 'later', '[]', 2), (2, 'reception', '["2",1,999,2]', 1);
		INSERT INTO pages VALUES (1, NULL, '[]', 1), (2, 'Дон', '[{"text":"Привет"}]', 2);
		ALTER TABLE slideshows ADD COLUMN created_at TIMESTAMP DEFAULT '2026-06-16 13:25:27';
		ALTER TABLE pages ADD COLUMN created_at TIMESTAMP DEFAULT '2026-06-16 13:25:27';
		ALTER TABLE pages ADD COLUMN updated_at TIMESTAMP;
	`)
	if err != nil {
		t.Fatal(err)
	}
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	list, err := store.Slideshows(ctx)
	if err != nil || len(list) != 2 || list[0]["slug"] != "reception" {
		t.Fatalf("Unexpected slideshow order: %v, %v", list, err)
	}
	pages, err := store.PagesForSlideshow(ctx, list[0])
	if err != nil || len(pages) != 3 {
		t.Fatalf("Unexpected ordered pages: %v, %v", pages, err)
	}
	if pages[0]["id"] != int64(2) || pages[1]["id"] != int64(1) || pages[2]["id"] != int64(2) {
		t.Fatalf("Page IDs must retain slideshow ordering and duplicates: %v", pages)
	}
	if pages[1]["title"] != nil {
		t.Fatalf("NULL title was changed: %v", pages[1])
	}
	if list[0]["created_at"] != "2026-06-16 13:25:27" || pages[0]["updated_at"] != nil {
		t.Fatalf("Legacy timestamps were changed: %v, %v", list[0], pages[0])
	}
	if _, err := store.SlideshowBySlug(ctx, "' OR 1=1 --"); !errors.Is(err, poster.ErrNotFound) {
		t.Fatalf("Unknown slug should return no rows, got %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "DELETE FROM pages"); err == nil {
		t.Fatal("Snapshot connection allowed a write")
	}
	if _, err := Open(ctx, filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatal("Missing snapshot must fail instead of creating an empty database")
	}
}
