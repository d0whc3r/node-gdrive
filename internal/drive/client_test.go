package drive

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/d0whc3r/node-gdrive/internal/crypto"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func jsonResponse(status int, v any) *http.Response {
	b, _ := json.Marshal(v)
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(bytes.NewReader(b)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
}

func TestParseTimeSpaceAndEscape(t *testing.T) {
	if got := EscapeDriveQuery(`a'b\c`); got != `a\'b\\c` {
		t.Fatalf("unexpected escaped query: %q", got)
	}

	amt, unit, err := ParseTimeSpace("7d", "[test]")
	if err != nil || amt != 7 || unit != "day" {
		t.Fatalf("ParseTimeSpace(7d) = (%d, %q, %v)", amt, unit, err)
	}

	amt, unit, err = ParseTimeSpace("2M", "[test]")
	if err != nil || amt != 2 || unit != "month" {
		t.Fatalf("ParseTimeSpace(2M) = (%d, %q, %v)", amt, unit, err)
	}

	for _, bad := range []string{"", "0d", "-1d", "7x", "abc"} {
		if _, _, err := ParseTimeSpace(bad, "[test]"); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestExpandFileInputsAndCompress(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "a.txt")
	f2 := filepath.Join(dir, "b.log")
	sub := filepath.Join(dir, "sub")
	f3 := filepath.Join(sub, "c.txt")

	_ = os.MkdirAll(sub, 0o755)
	_ = os.WriteFile(f1, []byte("alpha"), 0o600)
	_ = os.WriteFile(f2, []byte("ignored"), 0o600)
	_ = os.WriteFile(f3, []byte("gamma"), 0o600)

	files, err := ExpandFileInputs([]string{dir}, []string{"*.log"}, false, nil, "[test]")
	if err != nil {
		t.Fatalf("ExpandFileInputs: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %v", files)
	}

	zipPath, tempDir, err := CompressFiles(files, "backup.zip", 6, false, nil, "[test]")
	if err != nil {
		t.Fatalf("CompressFiles: %v", err)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer func() { _ = zr.Close() }()
	if len(zr.File) != 2 {
		t.Fatalf("expected 2 zip entries, got %d", len(zr.File))
	}
}

func TestClientListUploadDownloadDeleteCleanOlder(t *testing.T) {
	var mu sync.Mutex
	deletedIDs := make([]string, 0)
	uploadedContent := make(map[string][]byte)
	filesStore := []map[string]any{
		{
			"id":          "old-1",
			"name":        "old.txt",
			"mimeType":    "text/plain",
			"createdTime": time.Now().UTC().AddDate(0, 0, -30).Format(time.RFC3339),
			"trashed":     false,
		},
		{
			"id":          "new-1",
			"name":        "new.txt",
			"mimeType":    "text/plain",
			"createdTime": time.Now().UTC().Format(time.RFC3339),
			"trashed":     false,
		},
	}

	httpClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()

			path := r.URL.Path
			switch {
			case r.Method == http.MethodGet && strings.HasSuffix(path, "/files"):
				return jsonResponse(http.StatusOK, map[string]any{
					"kind":  "drive#fileList",
					"files": filesStore,
				}), nil

			case r.Method == http.MethodGet && strings.Contains(path, "/files/"):
				id := path[strings.LastIndex(path, "/")+1:]
				if r.URL.Query().Get("alt") == "media" {
					data := uploadedContent[id]
					if data == nil {
						data = []byte("plain-download-body")
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(bytes.NewReader(data)),
						Header:     make(http.Header),
					}, nil
				}
				return jsonResponse(http.StatusOK, map[string]any{
					"id":       id,
					"name":     "resolved.txt",
					"mimeType": "text/plain",
				}), nil

			case r.Method == http.MethodPost && strings.Contains(path, "/files"):
				body, _ := io.ReadAll(r.Body)
				id := "up-1"
				uploadedContent[id] = body
				return jsonResponse(http.StatusOK, map[string]any{
					"id":          id,
					"name":        "sample.txt",
					"mimeType":    "text/plain",
					"createdTime": time.Now().UTC().Format(time.RFC3339),
				}), nil

			case r.Method == http.MethodDelete && strings.Contains(path, "/files/"):
				id := path[strings.LastIndex(path, "/")+1:]
				deletedIDs = append(deletedIDs, id)
				return &http.Response{
					StatusCode: http.StatusNoContent,
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Header:     make(http.Header),
				}, nil

			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Header:     make(http.Header),
				}, nil
			}
		}),
	}

	client := New(Config{
		HTTPClient: httpClient,
		Endpoint:   "https://drive.example.invalid",
	})

	ctx := context.Background()

	// ListFiles
	list, err := client.ListFiles(ctx, ListOptions{})
	if err != nil {
		t.Fatalf("ListFiles: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 files, got %d", len(list))
	}

	// Reject invalid field
	if _, err := client.ListFiles(ctx, ListOptions{Fields: []string{"notAValidField"}}); err == nil {
		t.Fatal("expected error for invalid Drive field")
	}

	// CleanOlder keeping newest 1 should only delete old-1
	removed, err := client.CleanOlder(ctx, "7d", CleanOlderOptions{KeepLast: 1})
	if err != nil {
		t.Fatalf("CleanOlder: %v", err)
	}
	if len(removed) != 1 || removed[0].ID != "old-1" {
		t.Fatalf("expected old-1 deleted, got %+v", removed)
	}
	if len(deletedIDs) != 1 || deletedIDs[0] != "old-1" {
		t.Fatalf("unexpected deletedIDs: %v", deletedIDs)
	}

	// UploadStream + DryRun
	dry := true
	dryMeta, err := client.UploadStream(ctx, bytes.NewBufferString("hello"), "stream.txt", UploadOptions{DryRun: &dry})
	if err != nil {
		t.Fatalf("UploadStream dry-run: %v", err)
	}
	if dryMeta.Name != "stream.txt" {
		t.Fatalf("unexpected dry-run name: %q", dryMeta.Name)
	}

	// DownloadFile with decryption
	encBytes, err := crypto.EncryptBytes([]byte("secret-backup-content"), "my-key")
	if err != nil {
		t.Fatalf("EncryptBytes: %v", err)
	}
	mu.Lock()
	uploadedContent["enc-id"] = encBytes
	mu.Unlock()

	outPath := filepath.Join(t.TempDir(), "restored.txt")
	if _, err := client.DownloadFile(ctx, "enc-id", outPath, DownloadOptions{DecryptKey: "my-key"}); err != nil {
		t.Fatalf("DownloadFile encrypted: %v", err)
	}
	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read restored: %v", err)
	}
	if string(got) != "secret-backup-content" {
		t.Fatalf("restored mismatch: got %q", got)
	}
}
