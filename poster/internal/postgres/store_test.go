package postgres_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"example.com/donposter/internal/httpapi"
	"example.com/donposter/internal/importer"
	"example.com/donposter/internal/poster"
	"example.com/donposter/internal/postgres"
	"example.com/donposter/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testDatabase(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	connectionString := os.Getenv("TEST_DATABASE_URL")
	if connectionString == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, connectionString)
	if err != nil {
		t.Fatal(err)
	}
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	schema := "donposter_test_" + hex.EncodeToString(random[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("Remove test schema: %v", err)
		}
		admin.Close()
	})
	config, err := pgxpool.ParseConfig(connectionString)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := migrations.Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, pool); err != nil {
		t.Fatalf("Migration retry failed: %v", err)
	}
	// ConnString returns the original DSN, without RuntimeParams changes.
	testDSN := connectionString + " search_path=" + schema
	parsed, err := url.Parse(connectionString)
	if err == nil && (parsed.Scheme == "postgres" || parsed.Scheme == "postgresql") {
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		testDSN = parsed.String()
	}
	return pool, testDSN
}

func TestPostgresPlaylistPageSelection(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `
		INSERT INTO pages (id, name) VALUES (1, 'A'), (2, 'B'), (3, 'Other'), (9007199254740993, 'Large ID');
		INSERT INTO slideshows (name, slug, page_ids) VALUES
			('Selected', 'selected', '[2, "1", "2", 9007199254740993, 404, "01", "+1", null, 1.5, {}, "9223372036854775808"]'),
			('Empty', 'empty', '[]'),
			('Missing', 'missing', '[404, "bad"]')`)
	if err != nil {
		t.Fatal(err)
	}
	store, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, test := range []struct {
		slug string
		want []int64
	}{
		{"selected", []int64{2, 1, 2, 9007199254740993}},
		{"empty", []int64{}},
		{"missing", []int64{}},
	} {
		show, err := store.SlideshowBySlug(ctx, test.slug)
		if err != nil {
			t.Fatal(err)
		}
		pages, err := store.PagesForSlideshow(ctx, show)
		if err != nil {
			t.Fatal(err)
		}
		if pages == nil {
			t.Fatalf("%s: expected an array, got nil", test.slug)
		}
		got := make([]int64, len(pages))
		for i, page := range pages {
			got[i] = page["id"].(int64)
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: got page IDs %v, want %v", test.slug, got, test.want)
		}
	}
	if _, err := store.PagesForSlideshow(ctx, poster.Record{"page_ids": "invalid"}); err == nil {
		t.Error("expected an error for a malformed playlist")
	}
}

func TestPostgresImportAndHTTP(t *testing.T) {
	pool, connectionString := testDatabase(t)
	ctx := context.Background()
	pages := []poster.Record{{
		"id": int64(11), "name": "Ресепшен", "title": nil,
		"elements":    []any{map[string]any{"text": "Дон", "x": json.Number("1.5")}},
		"order_index": int64(2), "created_at": "2026-06-16 13:25:27",
	}}
	slideshows := []poster.Record{{
		"id": int64(4), "name": "Подборка", "slug": "reception",
		"page_ids":   []any{"11", json.Number("999"), json.Number("11")},
		"is_playing": int64(1), "is_active": int64(0), "order_index": int64(1),
		"created_at": "2026-06-16 13:25:27",
	}}
	invalid := []poster.Record{{"id": int64(1), "page_ids": []any{}}}
	if err := importer.Import(ctx, pool, pages, invalid); err == nil {
		t.Fatal("Invalid slideshow should fail the entire import")
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM pages").Scan(&count); err != nil || count != 0 {
		t.Fatalf("Failed import left partial data: count=%d, error=%v", count, err)
	}
	if err := importer.Import(ctx, pool, pages, slideshows); err != nil {
		t.Fatal(err)
	}
	if err := importer.Import(ctx, pool, pages, slideshows); !errors.Is(err, importer.ErrDestinationNotEmpty) {
		t.Fatalf("Repeated import must refuse to overwrite data: %v", err)
	}
	store, err := postgres.Open(ctx, connectionString)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	list, err := store.Slideshows(ctx)
	if err != nil || len(list) != 1 || list[0]["id"] != int64(4) {
		t.Fatalf("Unexpected slideshows: %v, %v", list, err)
	}
	ordered, err := store.PagesForSlideshow(ctx, list[0])
	if err != nil || len(ordered) != 2 || ordered[0]["id"] != int64(11) || ordered[1]["id"] != int64(11) {
		t.Fatalf("Lost legacy string IDs, duplicates or missing-page handling: %v, %v", ordered, err)
	}
	if ordered[0]["title"] != nil || ordered[0]["created_at"] != "2026-06-16 13:25:27" {
		t.Fatalf("Nullable fields or dates changed: %v", ordered[0])
	}
	if _, err := store.SlideshowBySlug(ctx, "' OR 1=1 --"); !errors.Is(err, poster.ErrNotFound) {
		t.Fatalf("Unknown slug should return not found: %v", err)
	}
	router := httpapi.NewRouter(store)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/slideshow/slug/reception/status", nil))
	var status map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusOK || status["page_count"] != float64(3) || status["is_playing"] != true {
		t.Fatalf("Unexpected PostgreSQL-backed response: %d %v", recorder.Code, status)
	}
	contentResponse := httptest.NewRecorder()
	router.ServeHTTP(contentResponse, httptest.NewRequest(http.MethodGet, "/api/slideshow/slug/reception/content", nil))
	var playback struct {
		Pages    []poster.Record `json:"pages"`
		Revision string          `json:"content_revision"`
	}
	if err := json.Unmarshal(contentResponse.Body.Bytes(), &playback); err != nil {
		t.Fatal(err)
	}
	if contentResponse.Code != http.StatusOK || len(playback.Pages) != 2 || playback.Revision != status["content_revision"] {
		t.Fatalf("Playback endpoint lost ordered pages or has an inconsistent revision: %s", contentResponse.Body.String())
	}
	var nextID int64
	if err := pool.QueryRow(ctx, "INSERT INTO pages (name) VALUES ('Next') RETURNING id").Scan(&nextID); err != nil || nextID != 12 {
		t.Fatalf("Imported IDs did not advance identity sequence: %d, %v", nextID, err)
	}
}

func TestPostgresRejectsIncompatibleMigrationHistory(t *testing.T) {
	for name, query := range map[string]string{
		"gap":            "DELETE FROM schema_migrations WHERE version=1",
		"newer database": "INSERT INTO schema_migrations (version) VALUES (999999)",
	} {
		t.Run(name, func(t *testing.T) {
			pool, _ := testDatabase(t)
			if _, err := pool.Exec(t.Context(), query); err != nil {
				t.Fatal(err)
			}
			if err := migrations.Apply(t.Context(), pool); err == nil {
				t.Fatal("expected incompatible migration history to be rejected")
			}
		})
	}
}
