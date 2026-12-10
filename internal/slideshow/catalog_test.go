package slideshow

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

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
