package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"example.com/donposter/internal/poster"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		slog.Error("Media import failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	source := flag.String("source", "", "Directory containing an independent copy of legacy media")
	destination := flag.String("destination", "data/uploads", "DonPoster media directory")
	originText := flag.String("origin", "", "Original transmitter origin, including scheme and port")
	flag.Parse()
	origin, err := url.Parse(*originText)
	if err != nil || origin.Host == "" || origin.User != nil || (origin.Scheme != "http" && origin.Scheme != "https") || (origin.Path != "" && origin.Path != "/") || *source == "" {
		return fmt.Errorf("source directory and valid transmitter origin are required")
	}
	config, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil || os.Getenv("DATABASE_URL") == "" {
		return fmt.Errorf("a valid DATABASE_URL is required")
	}
	if err := os.MkdirAll(*destination, 0700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return err
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(782314592)"); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, "SELECT id, background_value, elements::text FROM pages ORDER BY id FOR UPDATE")
	if err != nil {
		return err
	}
	type page struct {
		id         int64
		background *string
		elements   []map[string]any
	}
	var pages []page
	for rows.Next() {
		var current page
		var elements string
		if err := rows.Scan(&current.id, &current.background, &elements); err != nil {
			rows.Close()
			return err
		}
		decoder := json.NewDecoder(strings.NewReader(elements))
		decoder.UseNumber()
		if err := decoder.Decode(&current.elements); err != nil {
			rows.Close()
			return err
		}
		pages = append(pages, current)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	copied := make(map[string]bool)
	localize := func(value string) (string, bool, error) {
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme != origin.Scheme || !strings.EqualFold(parsed.Host, origin.Host) || !strings.HasPrefix(parsed.Path, "/uploads/") {
			return value, false, nil
		}
		name := strings.TrimPrefix(parsed.Path, "/uploads/")
		if !poster.ValidMediaFilename(name) {
			return "", false, fmt.Errorf("unsafe or unsupported media filename %q", name)
		}
		if !copied[name] {
			if err := copyMedia(*source, *destination, name); err != nil {
				return "", false, fmt.Errorf("copy %s: %w", name, err)
			}
			copied[name] = true
		}
		return "/uploads/" + name, true, nil
	}
	changed := 0
	for _, current := range pages {
		modified := false
		if current.background != nil {
			value, updated, err := localize(*current.background)
			if err != nil {
				return err
			}
			current.background = &value
			modified = updated
		}
		for _, element := range current.elements {
			value, ok := element["src"].(string)
			if !ok {
				continue
			}
			replacement, updated, err := localize(value)
			if err != nil {
				return err
			}
			if updated {
				element["src"] = replacement
				modified = true
			}
		}
		if modified {
			if _, err := tx.Exec(ctx, "UPDATE pages SET background_value=$1,elements=$2,version=version+1,updated_at=CURRENT_TIMESTAMP WHERE id=$3", current.background, current.elements, current.id); err != nil {
				return err
			}
			changed++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	slog.Info("Media imported", "files", len(copied), "pages_updated", changed)
	return nil
}

func copyMedia(source, destination, name string) error {
	input, err := os.OpenInRoot(source, name)
	if err != nil {
		return err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("source is not a regular file")
	}
	temporary, err := os.CreateTemp(destination, ".import-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(temporary, hash), input)
	closeErr := temporary.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	target := filepath.Join(destination, name)
	existing, err := os.OpenInRoot(destination, name)
	if err == nil {
		defer existing.Close()
		existingHash := sha256.New()
		if _, err := io.Copy(existingHash, existing); err != nil {
			return err
		}
		if string(existingHash.Sum(nil)) != string(hash.Sum(nil)) {
			return fmt.Errorf("destination already contains different content")
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(temporary.Name(), target)
}
