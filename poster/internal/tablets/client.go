// Package tablets integrates the two administration interfaces through RatingDon's
// HTTP API. Device credentials and database ownership remain in RatingDon.
package tablets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Device struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Online        bool       `json:"online"`
	LastSeen      *time.Time `json:"last_seen"`
	SlideshowSlug string     `json:"slideshow_slug"`
}
type State struct {
	Devices            []Device `json:"devices"`
	SelectionAvailable bool     `json:"slideshow_selection_available"`
}
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

type Client struct {
	base  *url.URL
	token string
	http  *http.Client
}

var slugPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)

func New(address, token string) (*Client, error) {
	if address == "" && token == "" {
		return nil, nil
	}
	base, err := url.Parse(address)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") || strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("RATINGDON_URL must be an HTTP(S) origin and RATINGDON_ADMIN_TOKEN must be set")
	}
	return &Client{base: base, token: token, http: &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func ValidSlug(slug string) bool { return slug == "" || slugPattern.MatchString(slug) }
func (c *Client) List(ctx context.Context) (State, error) {
	var state State
	err := c.call(ctx, http.MethodGet, "/api/admin/state", nil, &state)
	if state.Devices == nil {
		if err == nil {
			err = errors.New("invalid RatingDon device list")
		}
		state.Devices = []Device{}
	}
	return state, err
}
func (c *Client) Assign(ctx context.Context, id, slug string) error {
	if id == "" || len(id) > 200 || strings.ContainsAny(id, "/\\%\x00\r\n") || id == "." || id == ".." || !ValidSlug(slug) {
		return &Error{400, "Некорректный планшет или подборка"}
	}
	body, _ := json.Marshal(map[string]string{"slug": slug})
	var result struct {
		DeviceID string `json:"device_id"`
		Slug     string `json:"slideshow_slug"`
	}
	if err := c.call(ctx, http.MethodPut, "/api/admin/devices/"+id+"/slideshow", body, &result); err != nil {
		return err
	}
	if result.DeviceID != id || result.Slug != slug {
		return errors.New("invalid RatingDon assignment response")
	}
	return nil
}
func (c *Client) call(ctx context.Context, method, path string, body []byte, result any) error {
	target := *c.base
	target.Path = path
	target.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return errors.New("cannot build tablet request")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return errors.New("RatingDon unavailable")
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if err != nil || len(data) > 2<<20 {
		return errors.New("invalid RatingDon response")
	}
	if res.StatusCode != http.StatusOK {
		if res.StatusCode == 400 || res.StatusCode == 404 || res.StatusCode == 409 {
			var message struct {
				Message string `json:"message"`
			}
			_ = json.Unmarshal(data, &message)
			if message.Message == "" {
				message.Message = "Не удалось назначить подборку"
			}
			return &Error{res.StatusCode, message.Message}
		}
		return fmt.Errorf("RatingDon status %d", res.StatusCode)
	}
	if result != nil {
		if err := json.Unmarshal(data, result); err != nil {
			return errors.New("invalid RatingDon response")
		}
	}
	return nil
}
