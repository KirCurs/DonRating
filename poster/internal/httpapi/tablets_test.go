package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/donposter/internal/tablets"
)

type tabletManagerStub struct {
	assignedID, assignedSlug string
	err                      error
	calls                    int
}

func (s *tabletManagerStub) List(context.Context) (tablets.State, error) {
	return tablets.State{Devices: []tablets.Device{{ID: "one", Name: "Left", SlideshowSlug: "video"}}, SelectionAvailable: true}, s.err
}
func (s *tabletManagerStub) Assign(_ context.Context, id, slug string) error {
	s.calls++
	s.assignedID, s.assignedSlug = id, slug
	return s.err
}
func TestTabletAdministrationUsesPosterSessionAndCSRF(t *testing.T) {
	manager := &tabletManagerStub{}
	application, err := NewApplication(nil, AdminConfig{Password: "poster-password", UploadDir: t.TempDir(), Tablets: manager})
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, cookie *http.Cookie, csrf, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		application.ServeHTTP(res, req)
		return res
	}
	if res := call("GET", "/api/admin/tablets", "", nil, "", ""); res.Code != 401 {
		t.Fatal("tablets exposed without session")
	}
	login := call("POST", "/admin/login", `{"password":"poster-password"}`, nil, "", "")
	if login.Code != 200 {
		t.Fatal(login.Body.String())
	}
	cookie := login.Result().Cookies()[0]
	var session struct {
		CSRF string `json:"csrf_token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	if res := call("GET", "/api/admin/tablets", "", cookie, "", ""); res.Code != 200 || !strings.Contains(res.Body.String(), `"slideshow_slug":"video"`) {
		t.Fatal(res.Code, res.Body.String())
	}
	for _, check := range []struct {
		body, csrf, origin string
		want               int
	}{
		{`{"slug":"video"}`, "", "", 403},
		{`{"slug":"video"}`, session.CSRF, "http://other-site", 403},
		{`{"slug":"../private"}`, session.CSRF, "", 400},
		{`{"slug":"video","url":"http://other"}`, session.CSRF, "", 400},
		{`{"slug":"video"} {}`, session.CSRF, "", 400},
	} {
		res := call("PUT", "/api/admin/tablets/one/slideshow", check.body, cookie, check.csrf, check.origin)
		if res.Code != check.want {
			t.Fatal(res.Code, res.Body.String())
		}
	}
	if manager.calls != 0 {
		t.Fatal("invalid request reached RatingDon")
	}
	res := call("PUT", "/api/admin/tablets/one/slideshow", `{"slug":" reception "}`, cookie, session.CSRF, "")
	if res.Code != 200 || manager.assignedID != "one" || manager.assignedSlug != "reception" {
		t.Fatal(res.Code, res.Body.String())
	}
	manager.err = &tablets.Error{Status: 404, Message: "Планшет не найден"}
	if res := call("PUT", "/api/admin/tablets/one/slideshow", `{"slug":""}`, cookie, session.CSRF, ""); res.Code != 404 {
		t.Fatal("missing device status lost")
	}
	manager.err = errors.New("private upstream failure")
	if res := call("GET", "/api/admin/tablets", "", cookie, "", ""); res.Code != 502 || strings.Contains(res.Body.String(), "private") {
		t.Fatal("upstream failure leaked")
	}
}
