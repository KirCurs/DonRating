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
	Name string `json:"name"`
	Slug string `json:"slug"`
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
	decoder := json.NewDecoder(io.LimitReader(res.Body, (2<<20)+1))
	var choices []Choice
	if err := decoder.Decode(&choices); err != nil {
		return nil, err
	}
	if len(choices) > 1000 || decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("invalid slideshow catalog")
	}
	result := make([]Choice, 0, len(choices))
	for _, choice := range choices {
		if ValidSlug(choice.Slug) {
			result = append(result, choice)
		}
	}
	return result, nil
}
