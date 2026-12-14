package slideshow

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"time"
)

type Choice struct {
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	IsDefault bool   `json:"is_default,omitempty"`
	IsPlaying *bool  `json:"is_playing,omitempty"`
	PageCount *int   `json:"page_count,omitempty"`
}

var slugPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)

func ValidSlug(slug string) bool { return slugPattern.MatchString(slug) }

// The catalog uses only the configured upstream; no browser URL, credentials
// or cookies are forwarded to the content service.
func (p *proxy) ListSlideshows(ctx context.Context) ([]Choice, error) {
	if path.Base(path.Dir(p.player.Path)) != "slideshow" {
		return nil, fmt.Errorf("source does not support slideshow selection")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	target := *p.player
	target.Path, target.RawPath, target.RawQuery = "/api/slideshows", "", ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("catalog status %d", res.StatusCode)
	}
	return decodeCatalog(res.Body, path.Base(p.player.Path))
}

func decodeCatalog(body io.Reader, defaultSlug string) ([]Choice, error) {
	decoder := json.NewDecoder(io.LimitReader(body, (2<<20)+1))
	// Older players only provide the name and slug. Treat unsupported
	// metadata as unknown, never as an empty or paused playlist.
	var choices []struct {
		Name      string          `json:"name"`
		Slug      string          `json:"slug"`
		IsPlaying json.RawMessage `json:"is_playing"`
		PageIDs   json.RawMessage `json:"page_ids"`
	}
	if err := decoder.Decode(&choices); err != nil {
		return nil, err
	}
	if len(choices) > 1000 || decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("invalid slideshow catalog")
	}
	result := make([]Choice, 0, len(choices))
	for _, item := range choices {
		if !ValidSlug(item.Slug) {
			continue
		}
		choice := Choice{Name: item.Name, Slug: item.Slug, IsDefault: item.Slug == defaultSlug}
		switch string(item.IsPlaying) {
		case "0", "false", "1", "true":
			playing := string(item.IsPlaying) == "1" || string(item.IsPlaying) == "true"
			choice.IsPlaying = &playing
		}
		var pages []json.RawMessage
		if len(item.PageIDs) > 0 && json.Unmarshal(item.PageIDs, &pages) == nil && pages != nil {
			count := len(pages)
			choice.PageCount = &count
		}
		result = append(result, choice)
	}
	return result, nil
}
