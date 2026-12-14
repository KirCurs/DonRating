package slideshow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCatalogMetadataIsOptional(t *testing.T) {
	choices, err := decodeCatalog(strings.NewReader(`[
		{"name":"Legacy","slug":"legacy"},
		{"name":"Default","slug":"lobby","page_ids":[],"is_playing":0},
		{"name":"Video","slug":"video","page_ids":["3",5,5],"is_playing":1},
		{"name":"Other","slug":"other","page_ids":null,"is_playing":false},
		{"name":"Unknown","slug":"unknown","page_ids":"?","is_playing":"?"}
	]`), "lobby")
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(choices)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"name":"Legacy","slug":"legacy"},` +
		`{"name":"Default","slug":"lobby","is_default":true,"is_playing":false,"page_count":0},` +
		`{"name":"Video","slug":"video","is_playing":true,"page_count":3},` +
		`{"name":"Other","slug":"other","is_playing":false},` +
		`{"name":"Unknown","slug":"unknown"}]`
	if string(got) != want {
		t.Fatalf("unexpected catalog: %s", got)
	}
}

func TestCatalogAndSelectedPlayerStayOnConfiguredSource(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("credentials forwarded")
		}
		switch r.URL.Path {
		case "/api/slideshows":
			if r.URL.RawQuery != "" {
				t.Error("catalog inherited source query")
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`[{"name":"Video","slug":"video"},{"name":"Unsafe","slug":"../admin"}]`))
		case "/slideshow/video":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<html><head></head><body data-slug="video"></body></html>`))
		default:
			t.Errorf("unexpected path: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	handler, err := New(upstream.URL + "/slideshow/default?configured=1")
	if err != nil {
		t.Fatal(err)
	}
	choices, err := handler.(*proxy).ListSlideshows(context.Background())
	if err != nil || len(choices) != 1 || choices[0].Slug != "video" {
		t.Fatalf("catalog: %v %v", choices, err)
	}
	req := httptest.NewRequest("GET", "/slideshow/?show=video", nil)
	req.Header.Set("Authorization", "Bearer tablet-secret")
	req.Header.Set("Cookie", "admin=secret")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != 200 || !strings.Contains(res.Body.String(), `data-slug="video"`) {
		t.Fatalf("selection failed: %s", res.Body.String())
	}
	for _, slug := range []string{"..%2Fadmin", "https%3A%2F%2Fother", "video%3Fx=1", "%2Fvideo"} {
		res = httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest("GET", "/slideshow/?show="+slug, nil))
		if res.Code != 400 {
			t.Fatalf("unsafe slug accepted: %s", slug)
		}
	}
	if calls != 2 {
		t.Fatalf("unexpected upstream calls: %d", calls)
	}
}
