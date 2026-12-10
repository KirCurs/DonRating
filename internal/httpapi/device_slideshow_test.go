package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"example.com/ratingdon/internal/slideshow"
)

type playbackStub struct {
	*pilotStore
	assignments map[string]string
	err         error
}

func (s *playbackStub) GetDeviceSlideshow(_ context.Context, id string) (string, error) {
	return s.assignments[id], s.err
}
func (s *playbackStub) ListDeviceSlideshows(context.Context) (map[string]string, error) {
	return s.assignments, s.err
}
func (s *playbackStub) SetDeviceSlideshow(_ context.Context, id, slug string) error {
	if s.err != nil {
		return s.err
	}
	if slug == "" {
		delete(s.assignments, id)
	} else {
		s.assignments[id] = slug
	}
	return nil
}

type catalogStub struct{ err error }

func (*catalogStub) ServeHTTP(http.ResponseWriter, *http.Request) {}
func (c *catalogStub) ListSlideshows(context.Context) ([]slideshow.Choice, error) {
	return []slideshow.Choice{{Name: "Reception", Slug: "reception"}, {Name: "Video", Slug: "video"}}, c.err
}

func TestDeviceSlideshowSelection(t *testing.T) {
	store := &playbackStub{pilotStore: &pilotStore{ratingStoreStub: &ratingStoreStub{}}, assignments: map[string]string{}}
	catalog := &catalogStub{}
	options := Options{Devices: []Device{{ID: "one", Name: "Left"}, {ID: "two", Name: "Right"}}, AdminToken: "admin", DeviceTokens: map[string]string{"one": "one-key", "two": "two-key"}, Slideshow: catalog}
	router := NewRouterWithOptions(store, options)
	for _, test := range []struct {
		name, method, path, body, token string
		want                            int
	}{
		{"catalog requires admin", "GET", "/api/admin/slideshows", "", "", 401},
		{"assignment requires admin", "PUT", "/api/admin/devices/one/slideshow", `{"slug":"video"}`, "one-key", 401},
		{"unknown device", "PUT", "/api/admin/devices/absent/slideshow", `{"slug":"video"}`, "admin", 404},
		{"invalid path", "PUT", "/api/admin/devices/one/slideshow", `{"slug":"../admin"}`, "admin", 400},
		{"arbitrary URL", "PUT", "/api/admin/devices/one/slideshow", `{"slug":"http://other/"}`, "admin", 400},
		{"unknown show", "PUT", "/api/admin/devices/one/slideshow", `{"slug":"missing"}`, "admin", 400},
		{"unknown field", "PUT", "/api/admin/devices/one/slideshow", `{"slug":"video","url":"http://other"}`, "admin", 400},
		{"catalog", "GET", "/api/admin/slideshows", "", "admin", 200},
		{"first device", "PUT", "/api/admin/devices/one/slideshow", `{"slug":"video"}`, "admin", 200},
		{"second device", "PUT", "/api/admin/devices/two/slideshow", `{"slug":"reception"}`, "admin", 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			res := call(router, test.method, test.path, test.body, test.token)
			if res.Code != test.want {
				t.Fatalf("status %d: %s", res.Code, res.Body.String())
			}
		})
	}
	// Rebuilding the router must read persisted assignments rather than runtime state.
	router = NewRouterWithOptions(store, options)
	for _, device := range []struct{ id, key, slug string }{{"one", "one-key", "video"}, {"two", "two-key", "reception"}} {
		res := call(router, "GET", "/api/tablets/"+device.id+"/state", "", device.key)
		var state struct {
			URL string `json:"slideshow_url"`
		}
		json.Unmarshal(res.Body.Bytes(), &state)
		if res.Code != 200 || state.URL != "/slideshow/?show="+device.slug {
			t.Fatalf("wrong assignment: %d %s", res.Code, res.Body.String())
		}
	}
	state := call(router, "GET", "/api/admin/state", "", "admin")
	var admin struct {
		Devices []struct {
			ID   string `json:"id"`
			Slug string `json:"slideshow_slug"`
		}
		Available bool `json:"slideshow_selection_available"`
	}
	if err := json.Unmarshal(state.Body.Bytes(), &admin); err != nil || !admin.Available || len(admin.Devices) != 2 || admin.Devices[0].Slug != "video" || admin.Devices[1].Slug != "reception" {
		t.Fatalf("admin assignments: %s", state.Body.String())
	}
	catalog.err = errors.New("offline")
	if res := call(router, "PUT", "/api/admin/devices/one/slideshow", `{"slug":"reception"}`, "admin"); res.Code != 502 || store.assignments["one"] != "video" {
		t.Fatal("source failure changed saved assignment")
	}
	if res := call(router, "PUT", "/api/admin/devices/one/slideshow", `{"slug":""}`, "admin"); res.Code != 200 {
		t.Fatal(res.Body.String())
	}
	res := call(router, "GET", "/api/tablets/one/state", "", "one-key")
	var stateBody map[string]any
	json.Unmarshal(res.Body.Bytes(), &stateBody)
	if stateBody["slideshow_url"] != "/slideshow/" || store.assignments["two"] != "reception" {
		t.Fatal("default reset affected another device")
	}
	store.err = errors.New("db unavailable")
	if res := call(router, "GET", "/api/tablets/one/state", "", "one-key"); res.Code != 500 {
		t.Fatal("storage failure was hidden")
	}
}
