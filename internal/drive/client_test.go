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

type failReader struct{}

func (failReader) Read([]byte) (int, error) {
	return 0, io.ErrUnexpectedEOF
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

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	if !SubtractTimeSpace(now, 1, "year").Equal(time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("SubtractTimeSpace year mismatch")
	}
	if !SubtractTimeSpace(now, 2, "week").Equal(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("SubtractTimeSpace week mismatch")
	}
	if !SubtractTimeSpace(now, 30, "minute").Equal(now.Add(-30 * time.Minute)) {
		t.Fatal("SubtractTimeSpace minute mismatch")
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

func TestClientFullOperations(t *testing.T) {
	var mu sync.Mutex
	deletedIDs := make([]string, 0)
	uploadedContent := make(map[string][]byte)
	trashEmptied := false
	createdFolders := 0
	var filesStore []map[string]any
	filesStore = []map[string]any{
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
			case r.Method == http.MethodDelete && strings.HasSuffix(path, "/files/trash"):
				trashEmptied = true
				return &http.Response{
					StatusCode: http.StatusNoContent,
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Header:     make(http.Header),
				}, nil

			case r.Method == http.MethodGet && strings.HasSuffix(path, "/files"):
				q := r.URL.Query().Get("q")
				if strings.Contains(q, "mimeType = '"+MIMEFolder+"'") {
					return jsonResponse(http.StatusOK, map[string]any{
						"kind":  "drive#fileList",
						"files": []map[string]any{},
					}), nil
				}
				if strings.Contains(q, "name = 'existing.txt'") {
					return jsonResponse(http.StatusOK, map[string]any{
						"kind": "drive#fileList",
						"files": []map[string]any{
							{"id": "exist-1", "name": "existing.txt", "mimeType": "text/plain"},
						},
					}), nil
				}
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
				if strings.Contains(string(body), MIMEFolder) {
					createdFolders++
					return jsonResponse(http.StatusOK, map[string]any{
						"id":       "folder-id",
						"name":     "nested",
						"mimeType": MIMEFolder,
					}), nil
				}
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
		HTTPClient:    httpClient,
		Endpoint:      "https://drive.example.invalid",
		SharedDriveID: "shared-123",
	})

	ctx := context.Background()

	// EmptyTrash + GetFile
	if err := client.EmptyTrash(ctx); err != nil || !trashEmptied {
		t.Fatalf("EmptyTrash failed: %v (emptied=%v)", err, trashEmptied)
	}
	gotMeta, err := client.GetFile(ctx, "file-42")
	if err != nil || gotMeta.ID != "file-42" {
		t.Fatalf("GetFile failed: %+v (%v)", gotMeta, err)
	}
	if _, err := client.GetFile(ctx, ""); err == nil {
		t.Fatal("expected error for empty fileID")
	}

	// ListFiles + invalid field rejection
	list, err := client.ListFiles(ctx, ListOptions{AllFields: true})
	if err != nil || len(list) != 2 {
		t.Fatalf("ListFiles: len=%d err=%v", len(list), err)
	}
	if _, err := client.ListFiles(ctx, ListOptions{Fields: []string{"notAValidField"}}); err == nil {
		t.Fatal("expected error for invalid Drive field")
	}

	// UploadFile to nested folder with create=true and encryption
	tmpDir := t.TempDir()
	samplePath := filepath.Join(tmpDir, "existing.txt")
	_ = os.WriteFile(samplePath, []byte("hello drive"), 0o600)

	// Reject replace=false when existing.txt already exists
	if _, err := client.UploadFile(ctx, samplePath, UploadOptions{Replace: false}); err == nil {
		t.Fatal("expected error when file already exists and replace=false")
	}

	// Succeed with replace=true + nested folder creation
	if _, err := client.UploadFile(ctx, samplePath, UploadOptions{
		FolderName: "backups/daily",
		Create:     true,
		Replace:    true,
		EncryptKey: "secret-pass",
	}); err != nil {
		t.Fatalf("UploadFile replace+nested+encrypt: %v", err)
	}
	if createdFolders < 2 {
		t.Fatalf("expected 2 nested folders created, got %d", createdFolders)
	}

	// UploadFiles with ZIP compression
	resMap, err := client.UploadFiles(ctx, []string{samplePath}, UploadFilesOptions{
		Compress:     true,
		CompressName: "bundle.zip",
		Replace:      true,
	})
	if err != nil || len(resMap) != 1 {
		t.Fatalf("UploadFiles zip: %+v (%v)", resMap, err)
	}

	// UploadFiles with empty resolved list returns empty map
	emptyRes, err := client.UploadFiles(ctx, []string{tmpDir}, UploadFilesOptions{
		Exclude:  []string{"*.txt"},
		Compress: true,
	})
	if err != nil || len(emptyRes) != 0 {
		t.Fatalf("expected empty map for fully excluded dir, got %+v (%v)", emptyRes, err)
	}

	// UploadStream dry-run must NOT read from reader
	dry := true
	dryMeta, err := client.UploadStream(ctx, failReader{}, "stream.txt", UploadOptions{DryRun: &dry, EncryptKey: "k"})
	if err != nil || dryMeta.Name != "stream.txt.enc" {
		t.Fatalf("UploadStream dry-run: %+v (%v)", dryMeta, err)
	}

	// CleanOlder keeping newest 1 should only delete old-1
	removed, err := client.CleanOlder(ctx, "7d", CleanOlderOptions{KeepLast: 1})
	if err != nil {
		t.Fatalf("CleanOlder: %v", err)
	}
	if len(removed) != 1 || removed[0].ID != "old-1" {
		t.Fatalf("expected old-1 deleted, got %+v", removed)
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
	if err != nil || string(got) != "secret-backup-content" {
		t.Fatalf("restored mismatch: got %q (%v)", got, err)
	}
}
