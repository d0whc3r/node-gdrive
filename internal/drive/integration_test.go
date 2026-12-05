//go:build integration

package drive_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/d0whc3r/node-gdrive/internal/config"
	"github.com/d0whc3r/node-gdrive/internal/drive"
)

func setupLiveClient(t *testing.T) *drive.Client {
	t.Helper()
	env := config.FromEnv()

	if credsJSON := os.Getenv("CREDENTIALS_JSON"); credsJSON != "" {
		if err := os.MkdirAll(filepath.Dir(env.CredentialsFile), 0o700); err != nil {
			t.Fatalf("mkdir credentials: %v", err)
		}
		if err := os.WriteFile(env.CredentialsFile, []byte(credsJSON), 0o600); err != nil {
			t.Fatalf("write credentials: %v", err)
		}
	}
	if tokenJSON := os.Getenv("TOKEN_JSON"); tokenJSON != "" {
		if err := os.MkdirAll(filepath.Dir(env.TokenFile), 0o700); err != nil {
			t.Fatalf("mkdir token: %v", err)
		}
		if err := os.WriteFile(env.TokenFile, []byte(tokenJSON), 0o600); err != nil {
			t.Fatalf("write token: %v", err)
		}
	}

	if _, err := os.Stat(env.CredentialsFile); err != nil {
		t.Skip("live credentials not available")
	}
	if _, err := os.Stat(env.TokenFile); err != nil {
		t.Skip("live token not available")
	}

	return drive.New(drive.Config{
		CredentialsFile: env.CredentialsFile,
		TokenFile:       env.TokenFile,
	})
}

func deleteAll(t *testing.T, ctx context.Context, client *drive.Client) {
	t.Helper()
	files, err := client.ListFiles(ctx, drive.ListOptions{})
	if err != nil {
		t.Fatalf("list for cleanup: %v", err)
	}
	for _, f := range files {
		if err := client.DeleteFile(ctx, f); err != nil {
			t.Fatalf("delete %s: %v", f.ID, err)
		}
	}
}

func TestLiveGDriveIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// The test deletes every file in the Drive account and empties the trash, so it runs only on opt-in.
	if os.Getenv("CI") != "true" && !strings.EqualFold(os.Getenv("DELETE_ALL_FILES"), "true") {
		t.Skip("set DELETE_ALL_FILES=true to run: this test deletes every file in the Drive account")
	}
	client := setupLiveClient(t)
	deleteAll(t, ctx, client)
	t.Cleanup(func() {
		deleteAll(t, context.Background(), client)
	})

	if err := client.EmptyTrash(ctx); err != nil {
		t.Fatalf("EmptyTrash: %v", err)
	}

	tmpDir := t.TempDir()
	sample1 := filepath.Join(tmpDir, "sample.txt")
	if err := os.WriteFile(sample1, []byte("integration sample"), 0o600); err != nil {
		t.Fatalf("write sample: %v", err)
	}

	uploaded, err := client.UploadFile(ctx, sample1, drive.UploadOptions{
		FolderName: "go-integration-folder",
		Create:     true,
	})
	if err != nil {
		t.Fatalf("UploadFile: %v", err)
	}
	if uploaded.Name != "sample.txt" || uploaded.ID == "" {
		t.Fatalf("unexpected uploaded meta: %+v", uploaded)
	}

	got, err := client.GetFile(ctx, uploaded.ID)
	if err != nil {
		t.Fatalf("GetFile: %v", err)
	}
	if got.ID != uploaded.ID {
		t.Fatalf("expected ID %q, got %q", uploaded.ID, got.ID)
	}

	restored := filepath.Join(tmpDir, "restored.txt")
	if _, err := client.DownloadFile(ctx, uploaded.ID, restored, drive.DownloadOptions{}); err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}
	data, err := os.ReadFile(restored)
	if err != nil || string(data) != "integration sample" {
		t.Fatalf("unexpected downloaded data: %q (%v)", data, err)
	}
}
