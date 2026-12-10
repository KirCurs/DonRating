package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const sessionCookie = "donposter_session"

type session struct {
	csrf    string
	expires time.Time
}

type attempt struct {
	count   int
	expires time.Time
}

type authentication struct {
	mu       sync.Mutex
	password [32]byte
	sessions map[string]session
	attempts map[string]attempt
	secure   bool
}

func LoadAdminPassword(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err == nil {
		password := strings.TrimSpace(string(content))
		if password == "" {
			return "", fmt.Errorf("admin password file is empty")
		}
		return password, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	password, err := randomToken()
	if err != nil {
		return "", err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return LoadAdminPassword(path)
	}
	if err != nil {
		return "", err
	}
	if _, err := file.WriteString(password + "\n"); err != nil {
		file.Close()
		os.Remove(path)
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	return password, nil
}

func randomToken() (string, error) {
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes[:]), nil
}

func sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host == r.Host
}

func (auth *authentication) lookup(r *http.Request) (session, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return session{}, false
	}
	auth.mu.Lock()
	defer auth.mu.Unlock()
	value, exists := auth.sessions[cookie.Value]
	if !exists || time.Now().After(value.expires) {
		delete(auth.sessions, cookie.Value)
		return session{}, false
	}
	return value, true
}

func (auth *authentication) protect(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		current, ok := auth.lookup(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Войдите в админку"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !sameOrigin(r) || subtle.ConstantTimeCompare([]byte(current.csrf), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "Обновите страницу и повторите действие"})
				return
			}
		}
		next(w, r)
	}
}

func (auth *authentication) login(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Недопустимый источник запроса"})
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	auth.mu.Lock()
	now := time.Now()
	for address, value := range auth.attempts {
		if now.After(value.expires) {
			delete(auth.attempts, address)
		}
	}
	for id, value := range auth.sessions {
		if now.After(value.expires) {
			delete(auth.sessions, id)
		}
	}
	value := auth.attempts[ip]
	if value.count >= 10 || len(auth.attempts) >= 2048 || len(auth.sessions) >= 256 {
		auth.mu.Unlock()
		w.Header().Set("Retry-After", "600")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Слишком много попыток. Попробуйте позже"})
		return
	}
	if value.count == 0 {
		value.expires = now.Add(10 * time.Minute)
	}
	value.count++
	auth.attempts[ip] = value
	auth.mu.Unlock()
	var input struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	hash := sha256.Sum256([]byte(input.Password))
	if subtle.ConstantTimeCompare(hash[:], auth.password[:]) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Неверный пароль"})
		return
	}
	token, err := randomToken()
	if err != nil {
		adminError(w, err)
		return
	}
	csrf, err := randomToken()
	if err != nil {
		adminError(w, err)
		return
	}
	current := session{csrf: csrf, expires: now.Add(12 * time.Hour)}
	auth.mu.Lock()
	auth.sessions[token] = current
	delete(auth.attempts, ip)
	auth.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: auth.secure || r.TLS != nil,
		Expires: current.expires, MaxAge: 12 * 60 * 60})
	writeJSON(w, http.StatusOK, map[string]string{"csrf_token": csrf})
}

func (auth *authentication) logout(w http.ResponseWriter, r *http.Request) {
	cookie, _ := r.Cookie(sessionCookie)
	auth.mu.Lock()
	delete(auth.sessions, cookie.Value)
	auth.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: auth.secure || r.TLS != nil})
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}
