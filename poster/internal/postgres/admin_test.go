package postgres_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"example.com/donposter/internal/httpapi"
	"example.com/donposter/internal/poster"
	"example.com/donposter/internal/postgres"
)

func TestAdminAuthenticationEditingAndMedia(t *testing.T) {
	_, connectionString := testDatabase(t)
	store, err := postgres.Open(context.Background(), connectionString)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	uploadDir := t.TempDir()
	app, err := httpapi.NewApplication(store, httpapi.AdminConfig{Password: "test-password-for-this-test", UploadDir: uploadDir})
	if err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	request := func(method, path string, input any, csrf string) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, req)
		return recorder
	}
	assertCode := func(response *httptest.ResponseRecorder, expected int) {
		t.Helper()
		if response.Code != expected {
			t.Fatalf("Expected %d, got %d: %s", expected, response.Code, response.Body.String())
		}
	}
	assertCode(request("GET", "/api/admin/pages", nil, ""), 401)
	assertCode(request("POST", "/admin/login", map[string]string{"password": "wrong"}, ""), 401)
	login := request("POST", "/admin/login", map[string]string{"password": "test-password-for-this-test"}, "")
	assertCode(login, 200)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("Missing protected session cookie")
	}
	cookie = cookies[0]
	var session struct {
		CSRF string `json:"csrf_token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &session); err != nil || session.CSRF == "" {
		t.Fatal("Missing CSRF token")
	}
	page := poster.PageInput{Name: "Тестовая страница", BackgroundType: "color", BackgroundValue: "#e7e8df", Elements: []map[string]any{}, TransitionType: "fade", TransitionDuration: 1000, DisplayDuration: 10000}
	assertCode(request("POST", "/api/admin/pages", page, ""), 403)
	assertCode(request("POST", "/api/admin/pages", page, "incorrect"), 403)
	created := request("POST", "/api/admin/pages", page, session.CSRF)
	assertCode(created, 201)
	var result struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	pageID := result.ID
	pageURL := fmt.Sprintf("/api/admin/pages/%d", pageID)
	page.Name = "Сохранённое название"
	page.Version = 1
	assertCode(request("PUT", pageURL, page, session.CSRF), 200)
	page.Name = "Устаревшее изменение"
	assertCode(request("PUT", pageURL, page, session.CSRF), 409)
	saved, err := store.AdminPage(context.Background(), pageID)
	if err != nil || saved["name"] != "Сохранённое название" || saved["version"] != int64(2) {
		t.Fatalf("Lost-update guard failed: %v, %v", saved, err)
	}
	assertCode(request("POST", pageURL+"/duplicate", map[string]int64{"version": 2}, session.CSRF), 201)
	show := poster.SlideshowInput{Name: "Тестовая подборка", Slug: "reception", PageIDs: []int64{pageID, pageID}, TransitionType: "fade", TransitionDuration: 1000, DisplayDuration: 10000}
	created = request("POST", "/api/admin/slideshows", show, session.CSRF)
	assertCode(created, 201)
	if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	showURL := fmt.Sprintf("/api/admin/slideshows/%d", result.ID)
	assertCode(request("POST", "/api/admin/slideshows", show, session.CSRF), 409)
	assertCode(request("POST", showURL+"/play", map[string]int64{"version": 1}, session.CSRF), 200)
	assertCode(request("DELETE", pageURL, map[string]int64{"version": 2}, session.CSRF), 200)
	list, err := store.AdminSlideshows(context.Background())
	if err != nil || len(list) != 1 || len(list[0]["page_ids"].([]any)) != 0 || list[0]["version"] != int64(3) {
		t.Fatalf("Page deletion left references or versions unchanged: %v, %v", list, err)
	}
	assertCode(request("GET", pageURL, nil, session.CSRF), 404)
	secondID, err := store.CreateSlideshow(context.Background(), poster.SlideshowInput{Name: "Second", Slug: "second", PageIDs: []int64{}, TransitionType: "fade", TransitionDuration: 1000, DisplayDuration: 10000})
	if err != nil {
		t.Fatal(err)
	}
	reorder := struct {
		Items []poster.VersionedID `json:"items"`
	}{Items: []poster.VersionedID{{ID: secondID, Version: 1}, {ID: result.ID, Version: 1}}}
	assertCode(request("POST", "/api/admin/slideshows/reorder", reorder, session.CSRF), 409)
	list, err = store.AdminSlideshows(context.Background())
	if err != nil || list[0]["id"] != result.ID || list[1]["version"] != int64(1) {
		t.Fatalf("Failed reorder was not rolled back: %v, %v", list, err)
	}
	image, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l1sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	upload := func(content []byte) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		part, err := writer.CreateFormFile("file", "test.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
		writer.Close()
		req := httptest.NewRequest("POST", "/api/admin/upload", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("X-CSRF-Token", session.CSRF)
		req.AddCookie(cookie)
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, req)
		return recorder
	}
	assertCode(upload([]byte("<html><script>alert(1)</script></html>")), 415)
	uploaded := upload(image)
	assertCode(uploaded, 201)
	var media struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(uploaded.Body.Bytes(), &media); err != nil {
		t.Fatal(err)
	}
	rangeRequest := httptest.NewRequest("GET", media.URL, nil)
	rangeRequest.Header.Set("Range", "bytes=0-7")
	rangeResponse := httptest.NewRecorder()
	app.ServeHTTP(rangeResponse, rangeRequest)
	assertCode(rangeResponse, 206)
	if !bytes.Equal(rangeResponse.Body.Bytes(), image[:8]) {
		t.Fatal("Media range response differs")
	}
	files, err := os.ReadDir(uploadDir)
	if err != nil || len(files) != 1 || strings.HasPrefix(files[0].Name(), ".upload-") {
		t.Fatal("Upload left temporary files")
	}
	assertCode(request("POST", "/admin/logout", map[string]any{}, session.CSRF), 200)
	assertCode(request("GET", "/api/admin/pages", nil, session.CSRF), 401)
}
