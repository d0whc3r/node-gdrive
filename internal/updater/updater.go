// Package updater implements atomic self-updating from GitHub Releases.
package updater

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/minio/selfupdate"
	"golang.org/x/mod/semver"
)

const maxBinarySize = 200 << 20 // 200 MiB safety cap

// Options configures self-updating against GitHub Releases.
type Options struct {
	Repo           string
	BinName        string
	CurrentVersion string
	Tag            string
	DryRun         bool

	// Overrides for testing.
	GOOS       string
	GOARCH     string
	ExecPath   string
	HTTPClient *http.Client
	APIBaseURL string
	LogInfo    func(format string, args ...any)
}

// Result matches node-gdrive v3 --update --json output schema.
type Result struct {
	Updated        bool   `json:"updated"`
	UpToDate       bool   `json:"upToDate"`
	Standalone     bool   `json:"standalone"`
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	TargetPath     string `json:"targetPath,omitempty"`
	DryRun         bool   `json:"dryRun,omitempty"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubRelease struct {
	TagName string        `json:"tag_name"`
	Assets  []githubAsset `json:"assets"`
}

// NormalizeVersion strips any leading "v" prefix and surrounding whitespace.
func NormalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	return strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
}

// CompareSemver compares two semantic versions (1 if a > b, -1 if a < b, 0 if equal)
// using golang.org/x/mod/semver.
func CompareSemver(a, b string) int {
	va := "v" + NormalizeVersion(a)
	vb := "v" + NormalizeVersion(b)
	return semver.Compare(va, vb)
}

// ResolveReleaseAssetName maps GOOS/GOARCH to the GitHub Release asset name,
// keeping exact v3 compatibility for linux-x64, macos-arm64, and win-x64.exe
// while adding linux-arm64, macos-x64, and win-arm64.exe.
func ResolveReleaseAssetName(binName, goos, goarch string) (string, error) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return binName + "-linux-x64", nil
	case "linux/arm64":
		return binName + "-linux-arm64", nil
	case "darwin/amd64":
		return binName + "-macos-x64", nil
	case "darwin/arm64":
		return binName + "-macos-arm64", nil
	case "windows/amd64":
		return binName + "-win-x64.exe", nil
	case "windows/arm64":
		return binName + "-win-arm64.exe", nil
	default:
		return "", fmt.Errorf("no prebuilt standalone binary for %s/%s", goos, goarch)
	}
}

// SelfUpdate checks GitHub Releases and atomically replaces the running binary if newer.
func SelfUpdate(ctx context.Context, opts Options) (Result, error) {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	apiBase := opts.APIBaseURL
	if apiBase == "" {
		apiBase = "https://api.github.com"
	}
	currentVersion := NormalizeVersion(opts.CurrentVersion)
	userAgent := fmt.Sprintf("%s/%s", opts.BinName, currentVersion)

	logInfo := func(format string, args ...any) {
		if opts.LogInfo != nil {
			opts.LogInfo(format, args...)
		}
	}

	release, err := fetchLatestRelease(ctx, httpClient, apiBase, opts.Repo, userAgent)
	if err != nil {
		return Result{}, err
	}
	latestVersion := NormalizeVersion(release.TagName)

	if CompareSemver(latestVersion, currentVersion) <= 0 {
		logInfo("%s Already up to date (v%s).", opts.Tag, currentVersion)
		return Result{
			Updated:        false,
			UpToDate:       true,
			Standalone:     true,
			CurrentVersion: currentVersion,
			LatestVersion:  latestVersion,
		}, nil
	}

	execPath := opts.ExecPath
	if execPath == "" {
		execPath, err = os.Executable()
		if err != nil {
			return Result{}, fmt.Errorf("resolve executable path: %w", err)
		}
	}
	if resolved, err := filepath.EvalSymlinks(execPath); err == nil {
		execPath = resolved
	}

	assetName, err := ResolveReleaseAssetName(opts.BinName, goos, goarch)
	if err != nil {
		return Result{}, err
	}

	downloadURL := fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", opts.Repo, release.TagName, assetName)
	checksumsURL := fmt.Sprintf("https://github.com/%s/releases/download/%s/checksums.txt", opts.Repo, release.TagName)
	for _, a := range release.Assets {
		if a.Name == assetName && a.BrowserDownloadURL != "" {
			downloadURL = a.BrowserDownloadURL
		}
		if a.Name == "checksums.txt" && a.BrowserDownloadURL != "" {
			checksumsURL = a.BrowserDownloadURL
		}
	}

	if opts.DryRun {
		logInfo("%s [dry-run] Would update %s from v%s to v%s (%s).", opts.Tag, execPath, currentVersion, latestVersion, assetName)
		return Result{
			Updated:        false,
			UpToDate:       false,
			Standalone:     true,
			CurrentVersion: currentVersion,
			LatestVersion:  latestVersion,
			TargetPath:     execPath,
			DryRun:         true,
		}, nil
	}

	logInfo("%s Updating %s from v%s to v%s...", opts.Tag, opts.BinName, currentVersion, latestVersion)
	expectedHash, err := fetchExpectedChecksum(ctx, httpClient, checksumsURL, assetName, userAgent)
	if err != nil {
		return Result{}, err
	}
	if err := applyBinaryUpdate(ctx, httpClient, downloadURL, assetName, expectedHash, execPath, userAgent); err != nil {
		return Result{}, err
	}
	logInfo("%s Updated successfully to v%s (%s).", opts.Tag, latestVersion, execPath)

	return Result{
		Updated:        true,
		UpToDate:       false,
		Standalone:     true,
		CurrentVersion: currentVersion,
		LatestVersion:  latestVersion,
		TargetPath:     execPath,
	}, nil
}

func fetchLatestRelease(ctx context.Context, client *http.Client, apiBase, repo, userAgent string) (githubRelease, error) {
	reqURL := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(apiBase, "/"), repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return githubRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return githubRelease{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return githubRelease{}, fmt.Errorf("failed to check latest release (%d %s)", resp.StatusCode, resp.Status)
	}

	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return githubRelease{}, fmt.Errorf("decode GitHub release response: %w", err)
	}
	if rel.TagName == "" {
		return githubRelease{}, errors.New("invalid GitHub release response: missing tag_name")
	}
	return rel, nil
}

func fetchExpectedChecksum(ctx context.Context, client *http.Client, checksumsURL, assetName, userAgent string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumsURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download checksums.txt: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("failed to download checksums.txt from %s (%d %s)", checksumsURL, resp.StatusCode, resp.Status)
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 {
			name := strings.TrimPrefix(fields[1], "*")
			if name == assetName {
				return fields[0], nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read checksums.txt: %w", err)
	}
	return "", fmt.Errorf("checksum for %q not found in checksums.txt", assetName)
}

func applyBinaryUpdate(ctx context.Context, client *http.Client, downloadURL, assetName, expectedHash, targetPath, userAgent string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("failed to download update from %s (%d %s)", downloadURL, resp.StatusCode, resp.Status)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBinarySize+1))
	if err != nil {
		return fmt.Errorf("read update binary: %w", err)
	}
	if len(data) > maxBinarySize {
		return fmt.Errorf("update binary %s exceeds maximum allowed size", assetName)
	}

	sum := sha256.Sum256(data)
	actualHash := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualHash, expectedHash) {
		return fmt.Errorf("checksum mismatch for %s: expected %s, got %s", assetName, expectedHash, actualHash)
	}

	if err := selfupdate.Apply(bytes.NewReader(data), selfupdate.Options{
		TargetPath: targetPath,
		TargetMode: 0o755,
	}); err != nil {
		if rerr := selfupdate.RollbackError(err); rerr != nil {
			return fmt.Errorf("failed to apply update and rollback failed: %w", rerr)
		}
		if os.IsPermission(err) {
			return fmt.Errorf("permission denied writing to %q: re-run with elevated permissions or reinstall into ~/.local/bin", filepath.Dir(targetPath))
		}
		return err
	}
	return nil
}
