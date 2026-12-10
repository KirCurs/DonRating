package slideshow

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGoPlayerContentEndpointAndAdminIsolation(t *testing.T) {
	requests := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/api/slideshow/slug/reception/content" || r.Header.Get("Authorization") != "" {
			t.Errorf("Unexpected upstream request: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"pages":[{"background_value":"/uploads/photo.jpg"}]}`))
	}))
	defer upstream.Close()
	proxy, err := New(upstream.URL + "/slideshow/reception")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "/slideshow/api/slideshow/slug/reception/content", nil)
	request.Header.Set("Authorization", "Bearer private-tablet-key")
	recorder := httptest.NewRecorder()
	proxy.ServeHTTP(recorder, request)
	if recorder.Code != 200 || !strings.Contains(recorder.Body.String(), `"/uploads/photo.jpg"`) {
		t.Fatalf("Go playback content failed: %d %s", recorder.Code, recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	proxy.ServeHTTP(recorder, httptest.NewRequest("GET", "/slideshow/api/admin/pages", nil))
	if recorder.Code != 404 || requests != 1 {
		t.Fatal("Proxy exposed the administration API")
	}
}
