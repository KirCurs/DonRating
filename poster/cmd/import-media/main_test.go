package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyMediaRetryAndConflict(t *testing.T) {
	source := t.TempDir()
	destination := t.TempDir()
	name := "legacy_image.jpg"
	if err := os.WriteFile(filepath.Join(source, name), []byte("original media"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyMedia(source, destination, name); err != nil {
		t.Fatal(err)
	}
	if err := copyMedia(source, destination, name); err != nil {
		t.Fatalf("Retry failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(source, name), []byte("different content"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyMedia(source, destination, name); err == nil {
		t.Fatal("Existing media was overwritten")
	}
	content, err := os.ReadFile(filepath.Join(destination, name))
	if err != nil || string(content) != "original media" {
		t.Fatalf("Destination changed: %q, %v", content, err)
	}
	files, err := os.ReadDir(destination)
	if err != nil || len(files) != 1 {
		t.Fatal("Temporary files remained after import")
	}
	outside := filepath.Join(t.TempDir(), "private.jpg")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(source, "link.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := copyMedia(source, destination, "link.jpg"); err == nil {
		t.Fatal("Followed a source symlink outside its root")
	}
}
