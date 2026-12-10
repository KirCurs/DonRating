package httpapi

import (
	"context"
	"example.com/ratingdon/internal/slideshow"
	"net/http"
	"strings"
)

type devicePlaybackStore interface {
	GetDeviceSlideshow(context.Context, string) (string, error)
	ListDeviceSlideshows(context.Context) (map[string]string, error)
	SetDeviceSlideshow(context.Context, string, string) error
}
type slideshowCatalog interface {
	ListSlideshows(context.Context) ([]slideshow.Choice, error)
}

func (h *Handler) deviceSlideshow(ctx context.Context, id string) (string, error) {
	if h.playback == nil {
		return "", nil
	}
	return h.playback.GetDeviceSlideshow(ctx, id)
}
func (h *Handler) SlideshowCatalog(w http.ResponseWriter, r *http.Request) {
	catalog, ok := h.runtime.options.Slideshow.(slideshowCatalog)
	if !ok || h.playback == nil {
		fail(w, 503, "selection_unavailable", "Выбор подборки недоступен")
		return
	}
	choices, err := catalog.ListSlideshows(r.Context())
	if err != nil {
		fail(w, 502, "catalog_unavailable", "Не удалось загрузить подборки из DonPoster")
		return
	}
	writeJSON(w, 200, choices)
}
func (h *Handler) SetDeviceSlideshow(w http.ResponseWriter, r *http.Request) {
	if h.playback == nil {
		fail(w, 503, "selection_unavailable", "Выбор подборки недоступен")
		return
	}
	id := r.PathValue("device_id")
	exists, err := h.deviceExists(r.Context(), id)
	if err != nil {
		storageError(w, err)
		return
	}
	if !exists {
		fail(w, 404, "unknown_device", "Планшет не найден")
		return
	}
	var input struct {
		Slug string `json:"slug"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Slug = strings.TrimSpace(input.Slug)
	if input.Slug != "" {
		if !slideshow.ValidSlug(input.Slug) {
			fail(w, 400, "invalid_slideshow", "Некорректная подборка")
			return
		}
		catalog, ok := h.runtime.options.Slideshow.(slideshowCatalog)
		if !ok {
			fail(w, 503, "selection_unavailable", "Выбор подборки недоступен")
			return
		}
		choices, err := catalog.ListSlideshows(r.Context())
		if err != nil {
			fail(w, 502, "catalog_unavailable", "Не удалось загрузить подборки из DonPoster")
			return
		}
		found := false
		for _, choice := range choices {
			if choice.Slug == input.Slug {
				found = true
				break
			}
		}
		if !found {
			fail(w, 400, "unknown_slideshow", "Подборка не найдена. Обновите список")
			return
		}
	}
	if err := h.playback.SetDeviceSlideshow(r.Context(), id, input.Slug); err != nil {
		storageError(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"device_id": id, "slideshow_slug": input.Slug})
}
