package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"example.com/donposter/internal/sqlite"
)

func TestStatusTracksContentAndRoutesRejectWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "poster.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
		CREATE TABLE slideshows (id INTEGER PRIMARY KEY, name TEXT, slug TEXT, page_ids TEXT,
		transition_type TEXT, transition_duration INTEGER, display_duration INTEGER,
		is_playing INTEGER, is_active INTEGER, order_index INTEGER);
		CREATE TABLE pages (id INTEGER PRIMARY KEY, elements TEXT, order_index INTEGER);
		INSERT INTO slideshows VALUES (1, 'Ресепшен', 'reception', '[1,999]', 'fade', 1000, 5000, 1, 0, 0);
		INSERT INTO pages VALUES (1, '[{"text":"Дон"}]', 0);
		ALTER TABLE slideshows ADD COLUMN created_at TIMESTAMP;
		ALTER TABLE pages ADD COLUMN created_at TIMESTAMP;
		ALTER TABLE pages ADD COLUMN updated_at TIMESTAMP;
	`)
	if err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	router := NewRouter(store)
	readStatus := func() map[string]any {
		t.Helper()
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/slideshow/slug/reception/status", nil))
		if recorder.Code != http.StatusOK || recorder.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Unexpected response: %d %v", recorder.Code, recorder.Header())
		}
		var result map[string]any
		if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	initial := readStatus()
	if initial["is_playing"] != true || initial["is_active"] != false || initial["page_count"] != float64(2) {
		t.Fatalf("Unexpected legacy status: %v", initial)
	}
	if _, err := db.Exec("UPDATE slideshows SET is_playing = 0"); err != nil {
		t.Fatal(err)
	}
	paused := readStatus()
	if paused["content_revision"] != initial["content_revision"] || paused["is_playing"] != false {
		t.Fatalf("Playback flag incorrectly changed content revision: %v", paused)
	}
	if _, err := db.Exec(`UPDATE pages SET elements = '[{"text":"Обновлено"}]'`); err != nil {
		t.Fatal(err)
	}
	if updated := readStatus(); updated["content_revision"] == initial["content_revision"] {
		t.Fatal("Page change did not change content revision")
	}
	for _, test := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/api/slideshow/slug/missing", http.StatusNotFound},
		{http.MethodGet, "/api/page/not-a-number", http.StatusNotFound},
		{http.MethodGet, "/api/page/999", http.StatusNotFound},
		{http.MethodPost, "/api/slideshows", http.StatusMethodNotAllowed},
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(test.method, test.path, nil))
		if recorder.Code != test.want {
			t.Errorf("%s %s: got %d, want %d", test.method, test.path, recorder.Code, test.want)
		}
	}
}
