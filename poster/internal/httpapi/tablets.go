package httpapi

import (
	"context"
	"errors"
	"example.com/donposter/internal/tablets"
	"net/http"
	"strings"
)

type TabletManager interface {
	List(context.Context) (tablets.State, error)
	Assign(context.Context, string, string) error
}

func (h *adminHandler) tabletError(w http.ResponseWriter, err error) {
	var rejected *tablets.Error
	if errors.As(err, &rejected) {
		writeJSON(w, rejected.Status, map[string]string{"error": rejected.Message})
		return
	}
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Нет связи с RatingDon. Проверьте подключение и повторите"})
}
func (h *adminHandler) listTablets(w http.ResponseWriter, r *http.Request) {
	if h.tablets == nil {
		writeJSON(w, 503, map[string]string{"error": "Подключение планшетов не настроено. Укажите RATINGDON_URL и RATINGDON_ADMIN_TOKEN на сервере"})
		return
	}
	state, err := h.tablets.List(r.Context())
	if err != nil {
		h.tabletError(w, err)
		return
	}
	writeJSON(w, 200, state)
}
func (h *adminHandler) assignTablet(w http.ResponseWriter, r *http.Request) {
	if h.tablets == nil {
		writeJSON(w, 503, map[string]string{"error": "Подключение планшетов не настроено"})
		return
	}
	var input struct {
		Slug string `json:"slug"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Slug = strings.TrimSpace(input.Slug)
	if !tablets.ValidSlug(input.Slug) {
		writeJSON(w, 400, map[string]string{"error": "Некорректная подборка"})
		return
	}
	id := r.PathValue("device_id")
	if err := h.tablets.Assign(r.Context(), id, input.Slug); err != nil {
		h.tabletError(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"device_id": id, "slideshow_slug": input.Slug})
}
