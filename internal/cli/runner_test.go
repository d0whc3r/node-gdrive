package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/d0whc3r/node-gdrive/internal/config"
	"github.com/d0whc3r/node-gdrive/internal/drive"
)

type mockDrive struct {
	files        []drive.FileMeta
	lastUploaded []string
	lastZip      bool
	lastZipName  string
	lastDeleted  []string
}

func (m *mockDrive) ListFiles(_ context.Context, _ drive.ListOptions) ([]drive.FileMeta, error) {
	return m.files, nil
}

func (m *mockDrive) UploadFiles(_ context.Context, inputs []string, opts drive.UploadFilesOptions) (map[string]drive.FileMeta, error) {
	m.lastUploaded = inputs
	m.lastZip = opts.Compress
	m.lastZipName = opts.CompressName
	res := make(map[string]drive.FileMeta)
	for _, in := range inputs {
		res[in] = drive.FileMeta{ID: "id-" + in, Name: in}
	}
	return res, nil
}

func (m *mockDrive) UploadStream(_ context.Context, _ io.Reader, fileName string, _ drive.UploadOptions) (drive.FileMeta, error) {
	return drive.FileMeta{ID: "stream-1", Name: fileName}, nil
}

func (m *mockDrive) DownloadFile(_ context.Context, _, destPath string, _ drive.DownloadOptions) (string, error) {
	return destPath, nil
}

func (m *mockDrive) CleanOlder(_ context.Context, timeSpace string, opts drive.CleanOlderOptions) ([]drive.FileMeta, error) {
	m.lastDeleted = append(m.lastDeleted, opts.FolderName+"="+timeSpace)
	return []drive.FileMeta{{ID: "del-1", Name: "old.zip"}}, nil
}

func TestParseArgsCompat(t *testing.T) {
	// -z without value followed by -f
	opts, err := ParseArgs([]string{"-b", "a.txt", "-b", "b.txt", "-z", "-f", "backups/app", "-c", "-r"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if !opts.ZipSet || opts.ZipName != "" {
		t.Fatalf("expected ZipSet=true ZipName='', got %+v", opts)
	}
	if len(opts.Backup) != 2 || opts.Folder != "backups/app" || !opts.Create || !opts.Replace {
		t.Fatalf("unexpected opts: %+v", opts)
	}

	// -z with explicit value
	opts2, err := ParseArgs([]string{"file1.txt", "-z", "custom.zip", "--exclude", "*.log", "--keep-last", "5"})
	if err != nil {
		t.Fatalf("ParseArgs 2: %v", err)
	}
	if !opts2.ZipSet || opts2.ZipName != "custom.zip" || opts2.KeepLast != 5 || len(opts2.Backup) != 1 {
		t.Fatalf("unexpected opts2: %+v", opts2)
	}

	// --stdin without --name must fail
	if _, err := ParseArgs([]string{"--stdin"}); err == nil {
		t.Fatal("expected error for --stdin without --name")
	}

	// negative --keep-last must fail
	if _, err := ParseArgs([]string{"--keep-last", "-1"}); err == nil {
		t.Fatal("expected error for negative --keep-last")
	}
}

func TestRunnerCommands(t *testing.T) {
	var stdout, stderr bytes.Buffer
	mock := &mockDrive{
		files: []drive.FileMeta{
			{ID: "f1", Name: "backups", IsFolder: true},
			{ID: "f2", Name: "app.zip", Parents: []string{"f1"}},
		},
	}

	runner := &Runner{
		Version: "4.0.0",
		Stdout:  &stdout,
		Stderr:  &stderr,
		Stdin:   strings.NewReader("stream-data"),
		Drive:   mock,
		Env:     config.Config{Tag: "[node-gdrive]", BackupEncryptionKey: "secret"},
	}

	// --version
	if err := runner.Run(context.Background(), Options{Version: true, HasAny: true}); err != nil {
		t.Fatalf("version: %v", err)
	}
	if strings.TrimSpace(stdout.String()) != "4.0.0" {
		t.Fatalf("unexpected version output: %q", stdout.String())
	}

	// -l --json
	stdout.Reset()
	if err := runner.Run(context.Background(), Options{List: true, JSON: true, HasAny: true}); err != nil {
		t.Fatalf("list json: %v", err)
	}
	var listed []drive.FileMeta
	if err := json.Unmarshal(stdout.Bytes(), &listed); err != nil || len(listed) != 2 {
		t.Fatalf("unexpected list json: %q (%v)", stdout.String(), err)
	}

	// -d folder=7d
	stdout.Reset()
	if err := runner.Run(context.Background(), Options{Delete: []string{"backups=7d"}, HasAny: true}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(mock.lastDeleted) != 1 || mock.lastDeleted[0] != "backups=7d" {
		t.Fatalf("unexpected delete calls: %v", mock.lastDeleted)
	}

	// --encrypt without key fails
	runnerNoKey := &Runner{
		Version: "4.0.0",
		Stdout:  &stdout,
		Stderr:  &stderr,
		Drive:   mock,
		Env:     config.Config{Tag: "[node-gdrive]"},
	}
	if err := runnerNoKey.Run(context.Background(), Options{Backup: []string{"a.txt"}, Encrypt: true, HasAny: true}); err == nil {
		t.Fatal("expected error when --encrypt is used without BACKUP_ENCRYPTION_KEY")
	}
}
