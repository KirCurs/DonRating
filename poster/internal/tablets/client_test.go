package tablets

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientListsAndAssignsThroughFixedAPI(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer server-only-key" || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" {
			t.Error("unexpected credentials")
		}
		switch r.URL.Path {
		case "/api/admin/state":
			if r.Method != "GET" {
				t.Error("incorrect list method")
			}
			io.WriteString(w, `{"devices":[{"id":"tablet-one","name":"Left","online":true,"slideshow_slug":"video","request":{"id":"private-rating"}}],"slideshow_selection_available":true,"other":"ignored"}`)
		case "/api/admin/devices/tablet-one/slideshow":
			body, _ := io.ReadAll(r.Body)
			if r.Method != "PUT" || string(body) != `{"slug":"reception"}` {
				t.Errorf("unexpected assignment: %s %s", r.Method, body)
			}
			io.WriteString(w, `{"device_id":"tablet-one","slideshow_slug":"reception"}`)
		default:
			t.Fatalf("unexpected upstream route: %s", r.URL)
		}
	}))
	defer upstream.Close()
	client, err := New(upstream.URL, "server-only-key")
	if err != nil {
		t.Fatal(err)
	}
	state, err := client.List(context.Background())
	if err != nil || len(state.Devices) != 1 || state.Devices[0].SlideshowSlug != "video" || !state.SelectionAvailable {
		t.Fatal(state, err)
	}
	if err := client.Assign(context.Background(), "tablet-one", "reception"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"../admin", "x/y", "%2Fadmin", ".", "..", ""} {
		if err := client.Assign(context.Background(), id, "reception"); err == nil {
			t.Fatalf("unsafe id accepted: %s", id)
		}
	}
	if calls != 2 {
		t.Fatal("invalid IDs reached upstream")
	}
}
func TestClientRefusesRedirectsAndInvalidResponses(t *testing.T) {
	mode := 302
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Location", "/secret")
		w.WriteHeader(mode)
		io.WriteString(w, `{"message":"Планшет не найден"}`)
	}))
	defer upstream.Close()
	client, _ := New(upstream.URL, "server-only-key")
	if _, err := client.List(context.Background()); err == nil || calls != 1 {
		t.Fatal("redirect was followed")
	}
	mode = 404
	err := client.Assign(context.Background(), "one", "video")
	var rejected *Error
	if !errors.As(err, &rejected) || rejected.Status != 404 {
		t.Fatal("upstream rejection lost", err)
	}
	mode = 200
	if _, err := client.List(context.Background()); err == nil {
		t.Fatal("malformed device list accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.List(ctx); err == nil || strings.Contains(err.Error(), "server-only-key") {
		t.Fatal("cancelled call failed unsafely")
	}
}
func TestClientConfiguration(t *testing.T) {
	if client, err := New("", ""); client != nil || err != nil {
		t.Fatal("optional configuration failed")
	}
	for _, address := range []string{"", "file:///tmp/private", "http://user:password@localhost", "http://localhost/api", "http://localhost?key=private", "http://localhost/#fragment"} {
		if _, err := New(address, "key"); err == nil {
			t.Fatalf("invalid origin accepted: %s", address)
		}
	}
	if _, err := New("http://localhost", ""); err == nil {
		t.Fatal("missing token accepted")
	}
}
