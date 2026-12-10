package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type uploadZeros struct{}

func (uploadZeros) Read(buffer []byte) (int, error) {
	clear(buffer)
	return len(buffer), nil
}

func TestUploadSizeBoundary(t *testing.T) {
	image, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l1sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		size int64
		want int
	}{
		{"exactly_200_MiB", 200 << 20, http.StatusCreated},
		{"one_byte_over_200_MiB", (200 << 20) + 1, http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			reader, writer := io.Pipe()
			form := multipart.NewWriter(writer)
			contentType := form.FormDataContentType()
			written := make(chan error, 1)
			go func() {
				part, err := form.CreateFormFile("file", "size-check.png")
				if err == nil {
					_, err = part.Write(image)
				}
				if err == nil {
					_, err = io.CopyN(part, uploadZeros{}, test.size-int64(len(image)))
				}
				if err == nil {
					err = form.Close()
				}
				writer.CloseWithError(err)
				written <- err
			}()
			req := httptest.NewRequest(http.MethodPost, "/api/admin/upload", reader)
			req.Header.Set("Content-Type", contentType)
			recorder := httptest.NewRecorder()
			handler := adminHandler{uploadDir: directory}
			handler.upload(recorder, req)
			req.Body.Close()
			if err := <-written; err != nil {
				t.Fatal(err)
			}
			if recorder.Code != test.want {
				t.Fatalf("Expected %d, got %d: %s", test.want, recorder.Code, recorder.Body.String())
			}
			files, err := os.ReadDir(directory)
			if err != nil {
				t.Fatal(err)
			}
			if test.want != http.StatusCreated {
				if len(files) != 0 {
					t.Fatal("Rejected upload left a stored file")
				}
				return
			}
			if len(files) != 1 {
				t.Fatal("Expected one stored file")
			}
			info, err := os.Stat(filepath.Join(directory, files[0].Name()))
			if err != nil || info.Size() != test.size {
				t.Fatalf("Stored file size differs: %v, %v", info, err)
			}
			var response struct {
				URL string `json:"url"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || response.URL == "" {
				t.Fatalf("Missing media URL: %v", err)
			}
		})
	}
}
