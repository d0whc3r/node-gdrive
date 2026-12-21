package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"4.0.0", "3.7.0", 1},
		{"v3.7.0", "3.7.0", 0},
		{"3.6.9", "3.7.0", -1},
		{"4.0.0-beta.1", "4.0.0", -1},
		{"4.0.0", "4.0.0-beta.1", 1},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Fatalf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestResolveReleaseAssetName(t *testing.T) {
	got, err := ResolveReleaseAssetName("node-gdrive", "linux", "amd64")
	if err != nil || got != "node-gdrive-linux-x64" {
		t.Fatalf("linux/amd64: got %q (%v)", got, err)
	}
	got, err = ResolveReleaseAssetName("node-gdrive", "darwin", "arm64")
	if err != nil || got != "node-gdrive-macos-arm64" {
		t.Fatalf("darwin/arm64: got %q (%v)", got, err)
	}
	got, err = ResolveReleaseAssetName("node-gdrive", "windows", "amd64")
	if err != nil || got != "node-gdrive-win-x64.exe" {
		t.Fatalf("windows/amd64: got %q (%v)", got, err)
	}
	if _, err := ResolveReleaseAssetName("node-gdrive", "plan9", "amd64"); err == nil {
		t.Fatal("expected error for unsupported target")
	}
}

func TestSelfUpdateFlow(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "node-gdrive")
	if err := os.WriteFile(binPath, []byte("old-binary"), 0o755); err != nil {
		t.Fatalf("write bin: %v", err)
	}

	newBin := []byte("new-go-binary")
	sum := sha256.Sum256(newBin)
	validHash := hex.EncodeToString(sum[:])

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/releases/latest"):
				body, _ := json.Marshal(githubRelease{
					TagName: "v4.1.0",
					Assets: []githubAsset{
						{
							Name:               "node-gdrive-linux-x64",
							BrowserDownloadURL: "https://example.invalid/download/node-gdrive-linux-x64",
						},
						{
							Name:               "checksums.txt",
							BrowserDownloadURL: "https://example.invalid/download/checksums.txt",
						},
					},
				})
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(body)),
					Header:     make(http.Header),
				}, nil
			case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(fmt.Sprintf("%s  node-gdrive-linux-x64\n", validHash))),
					Header:     make(http.Header),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(newBin)),
					Header:     make(http.Header),
				}, nil
			}
		}),
	}

	// Dry-run
	dryRes, err := SelfUpdate(context.Background(), Options{
		Repo:           "d0whc3r/node-gdrive",
		BinName:        "node-gdrive",
		CurrentVersion: "4.0.0",
		Tag:            "[node-gdrive]",
		DryRun:         true,
		GOOS:           "linux",
		GOARCH:         "amd64",
		ExecPath:       binPath,
		HTTPClient:     client,
		APIBaseURL:     "https://api.example.invalid",
	})
	if err != nil {
		t.Fatalf("dry-run SelfUpdate: %v", err)
	}
	if dryRes.Updated || !dryRes.DryRun || dryRes.LatestVersion != "4.1.0" {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}

	// Real update
	res, err := SelfUpdate(context.Background(), Options{
		Repo:           "d0whc3r/node-gdrive",
		BinName:        "node-gdrive",
		CurrentVersion: "4.0.0",
		Tag:            "[node-gdrive]",
		GOOS:           "linux",
		GOARCH:         "amd64",
		ExecPath:       binPath,
		HTTPClient:     client,
		APIBaseURL:     "https://api.example.invalid",
	})
	if err != nil {
		t.Fatalf("SelfUpdate: %v", err)
	}
	if !res.Updated || res.LatestVersion != "4.1.0" {
		t.Fatalf("unexpected update result: %+v", res)
	}
	got, _ := os.ReadFile(binPath)
	if string(got) != "new-go-binary" {
		t.Fatalf("expected replaced binary content, got %q", got)
	}
}

func TestSelfUpdateRejectsBadChecksum(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "node-gdrive")
	if err := os.WriteFile(binPath, []byte("original-binary"), 0o755); err != nil {
		t.Fatalf("write bin: %v", err)
	}

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/releases/latest"):
				body, _ := json.Marshal(githubRelease{
					TagName: "v4.1.0",
					Assets: []githubAsset{
						{
							Name:               "node-gdrive-linux-x64",
							BrowserDownloadURL: "https://example.invalid/download/node-gdrive-linux-x64",
						},
						{
							Name:               "checksums.txt",
							BrowserDownloadURL: "https://example.invalid/download/checksums.txt",
						},
					},
				})
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(body)),
					Header:     make(http.Header),
				}, nil
			case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("0000000000000000000000000000000000000000000000000000000000000000  node-gdrive-linux-x64\n")),
					Header:     make(http.Header),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("tampered-binary")),
					Header:     make(http.Header),
				}, nil
			}
		}),
	}

	if _, err := SelfUpdate(context.Background(), Options{
		Repo:           "d0whc3r/node-gdrive",
		BinName:        "node-gdrive",
		CurrentVersion: "4.0.0",
		Tag:            "[node-gdrive]",
		GOOS:           "linux",
		GOARCH:         "amd64",
		ExecPath:       binPath,
		HTTPClient:     client,
		APIBaseURL:     "https://api.example.invalid",
	}); err == nil {
		t.Fatal("expected checksum mismatch error")
	}

	got, _ := os.ReadFile(binPath)
	if string(got) != "original-binary" {
		t.Fatalf("expected original binary untouched, got %q", got)
	}
}

func TestSelfUpdateFailsWhenChecksumsMissing(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "node-gdrive")
	if err := os.WriteFile(binPath, []byte("original-binary"), 0o755); err != nil {
		t.Fatalf("write bin: %v", err)
	}

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/releases/latest") {
				body, _ := json.Marshal(githubRelease{
					TagName: "v4.1.0",
					Assets: []githubAsset{
						{
							Name:               "node-gdrive-linux-x64",
							BrowserDownloadURL: "https://example.invalid/download/node-gdrive-linux-x64",
						},
					},
				})
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(body)),
					Header:     make(http.Header),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Status:     "404 Not Found",
				Body:       io.NopCloser(bytes.NewReader(nil)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	if _, err := SelfUpdate(context.Background(), Options{
		Repo:           "d0whc3r/node-gdrive",
		BinName:        "node-gdrive",
		CurrentVersion: "4.0.0",
		Tag:            "[node-gdrive]",
		GOOS:           "linux",
		GOARCH:         "amd64",
		ExecPath:       binPath,
		HTTPClient:     client,
		APIBaseURL:     "https://api.example.invalid",
	}); err == nil {
		t.Fatal("expected error when checksums.txt is missing")
	}

	got, _ := os.ReadFile(binPath)
	if string(got) != "original-binary" {
		t.Fatalf("expected original binary untouched, got %q", got)
	}
}
