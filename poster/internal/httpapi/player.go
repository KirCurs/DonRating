package httpapi

import (
	"html/template"
	"net/http"
	"strconv"
)

var playerTemplate = template.Must(template.ParseFS(webFiles, "web/player.html"))

func registerPlayer(mux *http.ServeMux, store Store) {
	mux.HandleFunc("GET /assets/{filename}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("filename")
		contentType := "text/javascript; charset=utf-8"
		switch name {
		case "player.js":
		case "player.css":
			contentType = "text/css; charset=utf-8"
		default:
			http.NotFound(w, r)
			return
		}
		data, err := webFiles.ReadFile("web/" + name)
		if err != nil {
			http.Error(w, "Player unavailable", 500)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(data)
	})
	mux.HandleFunc("GET /slideshow/{slug}", func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if _, err := store.SlideshowBySlug(r.Context(), slug); err != nil {
			respond(w, nil, err)
			return
		}
		servePlayer(w, playerData{Slug: slug})
	})
	mux.HandleFunc("GET /page/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			http.NotFound(w, r)
			return
		}
		if _, err := store.Page(r.Context(), id); err != nil {
			respond(w, nil, err)
			return
		}
		servePlayer(w, playerData{PageID: id})
	})
}

type playerData struct {
	Slug   string
	PageID int64
}

func servePlayer(w http.ResponseWriter, data playerData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	playerTemplate.Execute(w, data)
}
