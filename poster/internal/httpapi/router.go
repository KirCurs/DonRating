package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"example.com/donposter/internal/poster"
)

type Store interface {
	Slideshows(context.Context) ([]poster.Record, error)
	SlideshowBySlug(context.Context, string) (poster.Record, error)
	SlideshowByID(context.Context, int64) (poster.Record, error)
	Page(context.Context, int64) (poster.Record, error)
	PagesForSlideshow(context.Context, poster.Record) ([]poster.Record, error)
}

type Handler struct {
	store Store
}

func NewRouter(store Store) http.Handler {
	handler := &Handler{store: store}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/time", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]int64{"timestamp": time.Now().UnixMilli()})
	})
	mux.HandleFunc("GET /api/slideshows", handler.slideshows)
	mux.HandleFunc("GET /api/slideshow/{id}", handler.slideshowByID)
	mux.HandleFunc("GET /api/slideshow/slug/{slug}", handler.slideshowBySlug)
	mux.HandleFunc("GET /api/slideshow/slug/{slug}/status", handler.status)
	mux.HandleFunc("GET /api/slideshow/slug/{slug}/content", handler.content)
	mux.HandleFunc("GET /api/page/{id}", handler.page)
	return mux
}

func (handler *Handler) slideshows(w http.ResponseWriter, r *http.Request) {
	slideshows, err := handler.store.Slideshows(r.Context())
	respond(w, slideshows, err)
}

func (handler *Handler) slideshowBySlug(w http.ResponseWriter, r *http.Request) {
	slideshow, err := handler.store.SlideshowBySlug(r.Context(), r.PathValue("slug"))
	respond(w, slideshow, err)
}

func (handler *Handler) slideshowByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		respond(w, nil, poster.ErrNotFound)
		return
	}
	slideshow, err := handler.store.SlideshowByID(r.Context(), id)
	respond(w, slideshow, err)
}

func (handler *Handler) page(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		respond(w, nil, poster.ErrNotFound)
		return
	}
	page, err := handler.store.Page(r.Context(), id)
	respond(w, page, err)
}

func (handler *Handler) status(w http.ResponseWriter, r *http.Request) {
	slideshow, err := handler.store.SlideshowBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		respond(w, nil, err)
		return
	}
	pages, err := handler.store.PagesForSlideshow(r.Context(), slideshow)
	if err != nil {
		respond(w, nil, err)
		return
	}
	revision, err := contentRevision(slideshow, pages)
	if err != nil {
		respond(w, nil, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": slideshow["id"], "name": slideshow["name"], "slug": slideshow["slug"],
		"is_playing": slideshow["is_playing"] == int64(1),
		"is_active":  slideshow["is_active"] == int64(1),
		"page_count": len(slideshow["page_ids"].([]any)), "content_revision": revision,
		"server_now": time.Now().UnixMilli(),
	})
}

func (handler *Handler) content(w http.ResponseWriter, r *http.Request) {
	slideshow, err := handler.store.SlideshowBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		respond(w, nil, err)
		return
	}
	pages, err := handler.store.PagesForSlideshow(r.Context(), slideshow)
	if err != nil {
		respond(w, nil, err)
		return
	}
	revision, err := contentRevision(slideshow, pages)
	if err != nil {
		respond(w, nil, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"slideshow": slideshow, "pages": pages, "content_revision": revision,
		"server_now": time.Now().UnixMilli(),
	})
}

func contentRevision(slideshow poster.Record, pages []poster.Record) (string, error) {
	content := map[string]any{
		"pages":               pages,
		"transition_type":     slideshow["transition_type"],
		"transition_duration": slideshow["transition_duration"],
		"display_duration":    slideshow["display_duration"],
	}
	encoded, err := json.Marshal(content)
	if err != nil {
		return "", err
	}
	revision := sha256.Sum256(encoded)
	return hex.EncodeToString(revision[:]), nil
}

func respond(w http.ResponseWriter, value any, err error) {
	if errors.Is(err, poster.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
		return
	}
	if err != nil {
		slog.Error("Read slideshow data", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Internal server error"})
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	encoded, err := json.Marshal(value)
	if err != nil {
		slog.Error("Encode response", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if _, err := w.Write(append(encoded, '\n')); err != nil {
		slog.Error("Write response", "error", err)
	}
}
