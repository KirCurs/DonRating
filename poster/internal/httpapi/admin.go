package httpapi

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"example.com/donposter/internal/poster"
)

//go:embed web/*
var webFiles embed.FS

type AdminStore interface {
	Store
	AdminPages(context.Context) ([]poster.Record, error)
	AdminSlideshows(context.Context) ([]poster.Record, error)
	AdminPage(context.Context, int64) (poster.Record, error)
	CreatePage(context.Context, poster.PageInput) (int64, error)
	UpdatePage(context.Context, int64, poster.PageInput) error
	DuplicatePage(context.Context, int64, int64) (int64, error)
	DeletePage(context.Context, int64, int64) error
	CreateSlideshow(context.Context, poster.SlideshowInput) (int64, error)
	UpdateSlideshow(context.Context, int64, poster.SlideshowInput) error
	DeleteSlideshow(context.Context, int64, int64) error
	SetPlayback(context.Context, int64, int64, bool) error
	ReorderSlideshows(context.Context, []poster.VersionedID) error
}

type AdminConfig struct {
	Password      string
	UploadDir     string
	SecureCookies bool
	Ready         func(context.Context) error
	Tablets       TabletManager
}

type adminHandler struct {
	store     AdminStore
	uploadDir string
	uploadMu  sync.Mutex
	tablets   TabletManager
}

func NewApplication(store AdminStore, config AdminConfig) (http.Handler, error) {
	if config.Password == "" || config.UploadDir == "" {
		return nil, fmt.Errorf("admin password and upload directory are required")
	}
	if err := os.MkdirAll(config.UploadDir, 0700); err != nil {
		return nil, err
	}
	auth := &authentication{password: sha256.Sum256([]byte(config.Password)),
		sessions: make(map[string]session), attempts: make(map[string]attempt), secure: config.SecureCookies}
	handler := &adminHandler{store: store, uploadDir: config.UploadDir, tablets: config.Tablets}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		if config.Ready != nil {
			if err := config.Ready(r.Context()); err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]bool{"ready": false})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ready": true})
	})
	registerPlayer(mux, store)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin", http.StatusTemporaryRedirect)
	})
	assets, err := fs.Sub(webFiles, "web")
	if err != nil {
		return nil, err
	}
	mux.Handle("GET /admin/assets/", http.StripPrefix("/admin/assets/", http.FileServerFS(assets)))
	serveAdmin := func(w http.ResponseWriter, r *http.Request) {
		content, _ := webFiles.ReadFile("web/admin.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(content)
	}
	mux.HandleFunc("GET /admin", serveAdmin)
	mux.HandleFunc("GET /admin/{$}", serveAdmin)
	mux.HandleFunc("POST /admin/login", auth.login)
	mux.HandleFunc("POST /admin/logout", auth.protect(auth.logout))
	mux.HandleFunc("GET /api/admin/session", auth.protect(func(w http.ResponseWriter, r *http.Request) {
		current, _ := auth.lookup(r)
		writeJSON(w, http.StatusOK, map[string]string{"csrf_token": current.csrf})
	}))
	mux.HandleFunc("GET /api/admin/pages", auth.protect(handler.pages))
	mux.HandleFunc("GET /api/admin/tablets", auth.protect(handler.listTablets))
	mux.HandleFunc("PUT /api/admin/tablets/{device_id}/slideshow", auth.protect(handler.assignTablet))
	mux.HandleFunc("GET /api/admin/pages/{id}", auth.protect(handler.page))
	mux.HandleFunc("POST /api/admin/pages", auth.protect(handler.createPage))
	mux.HandleFunc("PUT /api/admin/pages/{id}", auth.protect(handler.updatePage))
	mux.HandleFunc("DELETE /api/admin/pages/{id}", auth.protect(handler.deletePage))
	mux.HandleFunc("POST /api/admin/pages/{id}/duplicate", auth.protect(handler.duplicatePage))
	mux.HandleFunc("GET /api/admin/slideshows", auth.protect(handler.slideshows))
	mux.HandleFunc("POST /api/admin/slideshows", auth.protect(handler.createSlideshow))
	mux.HandleFunc("PUT /api/admin/slideshows/{id}", auth.protect(handler.updateSlideshow))
	mux.HandleFunc("DELETE /api/admin/slideshows/{id}", auth.protect(handler.deleteSlideshow))
	mux.HandleFunc("POST /api/admin/slideshows/{id}/play", auth.protect(handler.play))
	mux.HandleFunc("POST /api/admin/slideshows/{id}/stop", auth.protect(handler.stop))
	mux.HandleFunc("POST /api/admin/slideshows/reorder", auth.protect(handler.reorder))
	mux.HandleFunc("POST /api/admin/upload", auth.protect(handler.upload))
	mux.HandleFunc("GET /uploads/{filename}", handler.media)
	mux.Handle("/", NewRouter(store))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' http: https: data: blob:; media-src 'self' http: https: blob:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		mux.ServeHTTP(w, r)
	}), nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, input any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Ожидался JSON"})
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректные данные запроса"})
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Ожидался один JSON-объект"})
		return false
	}
	return true
}

func adminError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, poster.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Запись не найдена"})
	case errors.Is(err, poster.ErrConflict):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Данные изменились в другой сессии. Обновите список перед повторным редактированием"})
	case errors.Is(err, poster.ErrSlugTaken):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Этот адрес уже занят другой подборкой"})
	default:
		slog.Error("Administration request", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось выполнить действие. Попробуйте ещё раз"})
	}
}

func adminResult(w http.ResponseWriter, err error) {
	if err != nil {
		adminError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func recordID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		adminError(w, poster.ErrNotFound)
		return 0, false
	}
	return id, true
}

func versionInput(w http.ResponseWriter, r *http.Request) (int64, bool) {
	var input struct {
		Version int64 `json:"version"`
	}
	if !decodeJSON(w, r, &input) {
		return 0, false
	}
	if input.Version < 1 {
		adminError(w, poster.ErrConflict)
		return 0, false
	}
	return input.Version, true
}

func (handler *adminHandler) pages(w http.ResponseWriter, r *http.Request) {
	pages, err := handler.store.AdminPages(r.Context())
	if err != nil {
		adminError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pages)
}

func (handler *adminHandler) page(w http.ResponseWriter, r *http.Request) {
	id, ok := recordID(w, r)
	if !ok {
		return
	}
	page, err := handler.store.AdminPage(r.Context(), id)
	if err != nil {
		adminError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (handler *adminHandler) slideshows(w http.ResponseWriter, r *http.Request) {
	list, err := handler.store.AdminSlideshows(r.Context())
	if err != nil {
		adminError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (handler *adminHandler) createPage(w http.ResponseWriter, r *http.Request) {
	var input poster.PageInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := input.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	id, err := handler.store.CreatePage(r.Context(), input)
	if err != nil {
		adminError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (handler *adminHandler) updatePage(w http.ResponseWriter, r *http.Request) {
	id, ok := recordID(w, r)
	if !ok {
		return
	}
	var input poster.PageInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := input.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	adminResult(w, handler.store.UpdatePage(r.Context(), id, input))
}

func (handler *adminHandler) deletePage(w http.ResponseWriter, r *http.Request) {
	id, ok := recordID(w, r)
	if !ok {
		return
	}
	version, ok := versionInput(w, r)
	if !ok {
		return
	}
	adminResult(w, handler.store.DeletePage(r.Context(), id, version))
}

func (handler *adminHandler) duplicatePage(w http.ResponseWriter, r *http.Request) {
	id, ok := recordID(w, r)
	if !ok {
		return
	}
	version, ok := versionInput(w, r)
	if !ok {
		return
	}
	copyID, err := handler.store.DuplicatePage(r.Context(), id, version)
	if err != nil {
		adminError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": copyID})
}

func (handler *adminHandler) createSlideshow(w http.ResponseWriter, r *http.Request) {
	var input poster.SlideshowInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := input.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	id, err := handler.store.CreateSlideshow(r.Context(), input)
	if err != nil {
		adminError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (handler *adminHandler) updateSlideshow(w http.ResponseWriter, r *http.Request) {
	id, ok := recordID(w, r)
	if !ok {
		return
	}
	var input poster.SlideshowInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := input.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if input.Slug == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Укажите адрес подборки"})
		return
	}
	adminResult(w, handler.store.UpdateSlideshow(r.Context(), id, input))
}

func (handler *adminHandler) deleteSlideshow(w http.ResponseWriter, r *http.Request) {
	id, ok := recordID(w, r)
	if !ok {
		return
	}
	version, ok := versionInput(w, r)
	if !ok {
		return
	}
	adminResult(w, handler.store.DeleteSlideshow(r.Context(), id, version))
}

func (handler *adminHandler) play(w http.ResponseWriter, r *http.Request) {
	handler.playback(w, r, true)
}
func (handler *adminHandler) stop(w http.ResponseWriter, r *http.Request) {
	handler.playback(w, r, false)
}

func (handler *adminHandler) playback(w http.ResponseWriter, r *http.Request, playing bool) {
	id, ok := recordID(w, r)
	if !ok {
		return
	}
	version, ok := versionInput(w, r)
	if !ok {
		return
	}
	adminResult(w, handler.store.SetPlayback(r.Context(), id, version, playing))
}

func (handler *adminHandler) reorder(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Items []poster.VersionedID `json:"items"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if len(input.Items) > 1000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Слишком много подборок"})
		return
	}
	adminResult(w, handler.store.ReorderSlideshows(r.Context(), input.Items))
}

const maxUploadSize = 200 << 20

var mediaTypes = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif",
	"image/webp": ".webp", "video/mp4": ".mp4", "video/webm": ".webm",
}

func (handler *adminHandler) upload(w http.ResponseWriter, r *http.Request) {
	if !handler.uploadMu.TryLock() {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Уже загружается файл. Дождитесь завершения и повторите"})
		return
	}
	defer handler.uploadMu.Unlock()
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Не удалось прочитать файл. Максимальный размер — 200 МБ"})
		return
	}
	file, err := reader.NextPart()
	if err != nil || file.FormName() != "file" || file.FileName() == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Выберите файл размером до 200 МБ"})
		return
	}
	defer file.Close()
	// Stream into the media volume and serialize uploads to bound memory and
	// filesystem cache pressure within the container's resource allowance.
	temporary, err := os.CreateTemp(handler.uploadDir, ".upload-*")
	if err != nil {
		adminError(w, err)
		return
	}
	defer os.Remove(temporary.Name())
	countBytes, copyErr := io.Copy(temporary, io.LimitReader(file, maxUploadSize+1))
	if copyErr != nil || countBytes > maxUploadSize {
		temporary.Close()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Не удалось прочитать файл. Максимальный размер — 200 МБ"})
		return
	}
	if _, err := reader.NextPart(); err != io.EOF {
		temporary.Close()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Ожидается один файл"})
		return
	}
	if _, err := temporary.Seek(0, io.SeekStart); err != nil {
		temporary.Close()
		adminError(w, err)
		return
	}
	var prefix [512]byte
	count, err := temporary.Read(prefix[:])
	if err != nil && err != io.EOF {
		temporary.Close()
		adminError(w, err)
		return
	}
	mediaType := http.DetectContentType(prefix[:count])
	extension, supported := mediaTypes[mediaType]
	if !supported {
		temporary.Close()
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Поддерживаются JPG, PNG, GIF, WebP, MP4 и WebM"})
		return
	}
	token, err := randomToken()
	if err != nil {
		temporary.Close()
		adminError(w, err)
		return
	}
	name := token + extension
	closeErr := temporary.Close()
	if closeErr != nil {
		adminError(w, closeErr)
		return
	}
	if err := os.Rename(temporary.Name(), filepath.Join(handler.uploadDir, name)); err != nil {
		adminError(w, err)
		return
	}
	kind := "image"
	if strings.HasPrefix(mediaType, "video/") {
		kind = "video"
	}
	writeJSON(w, http.StatusCreated, map[string]string{"url": "/uploads/" + name, "type": kind})
}

func (handler *adminHandler) media(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("filename")
	if !poster.ValidMediaFilename(name) {
		http.NotFound(w, r)
		return
	}
	file, err := os.OpenInRoot(handler.uploadDir, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	// Imported legacy names can be replaced by a later snapshot refresh.
	w.Header().Set("Cache-Control", "public, max-age=300")
	http.ServeContent(w, r, name, info.ModTime(), file)
}
