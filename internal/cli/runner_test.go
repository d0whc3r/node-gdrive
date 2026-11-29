package cli

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d0whc3r/node-gdrive/internal/config"
	"github.com/d0whc3r/node-gdrive/internal/drive"
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

type mockDrive struct {
	files        []drive.FileMeta
	lastUploaded []string
	lastZip      bool
	lastZipName  string
	lastDeleted  []string
	lastDownload string
	lastStream   string
	returnEmpty  bool
}

func (m *mockDrive) ListFiles(_ context.Context, _ drive.ListOptions) ([]drive.FileMeta, error) {
	if m.returnEmpty {
		return nil, nil
	}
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
	m.lastStream = fileName
	return drive.FileMeta{ID: "stream-1", Name: fileName}, nil
}

func (m *mockDrive) DownloadFile(_ context.Context, _, destPath string, _ drive.DownloadOptions) (string, error) {
	m.lastDownload = destPath
	return destPath, nil
}

func (m *mockDrive) CleanOlder(_ context.Context, timeSpace string, opts drive.CleanOlderOptions) ([]drive.FileMeta, error) {
	m.lastDeleted = append(m.lastDeleted, opts.FolderName+"="+timeSpace)
	if m.returnEmpty {
		return nil, nil
	}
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

	// -z with explicit value + positional file + combined short flags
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
			{ID: "f3", Name: "root.txt"},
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

	// --help & empty args
	stdout.Reset()
	if err := runner.Run(context.Background(), Options{}); err != nil {
		t.Fatalf("empty args help: %v", err)
	}
	if !strings.Contains(stdout.String(), "Help for node-gdrive v4.0.0") {
		t.Fatalf("expected usage guide, got: %q", stdout.String())
	}

	// -l human-readable output
	stdout.Reset()
	if err := runner.Run(context.Background(), Options{List: true, HasAny: true}); err != nil {
		t.Fatalf("list human: %v", err)
	}
	if !strings.Contains(stdout.String(), "File list: 3") || !strings.Contains(stdout.String(), "app.zip") {
		t.Fatalf("unexpected list output: %q", stdout.String())
	}

	// -l --json
	stdout.Reset()
	if err := runner.Run(context.Background(), Options{List: true, JSON: true, HasAny: true}); err != nil {
		t.Fatalf("list json: %v", err)
	}
	var listed []drive.FileMeta
	if err := json.Unmarshal(stdout.Bytes(), &listed); err != nil || len(listed) != 3 {
		t.Fatalf("unexpected list json: %q (%v)", stdout.String(), err)
	}

	// -b with -z and --json
	stdout.Reset()
	if err := runner.Run(context.Background(), Options{Backup: []string{"a.txt"}, ZipSet: true, ZipName: "out.zip", JSON: true, HasAny: true}); err != nil {
		t.Fatalf("backup: %v", err)
	}
	if !mock.lastZip || mock.lastZipName != "out.zip" {
		t.Fatalf("expected zip=true name=out.zip, got %v %q", mock.lastZip, mock.lastZipName)
	}

	// --stdin --name --encrypt --json
	stdout.Reset()
	if err := runner.Run(context.Background(), Options{Stdin: true, Name: "dump.sql", Encrypt: true, JSON: true, HasAny: true}); err != nil {
		t.Fatalf("stdin: %v", err)
	}
	if mock.lastStream != "dump.sql" {
		t.Fatalf("expected stream dump.sql, got %q", mock.lastStream)
	}

	// --download with --encrypt strips .enc for default output
	stdout.Reset()
	if err := runner.Run(context.Background(), Options{Download: "backup.zip.enc", Encrypt: true, JSON: true, HasAny: true}); err != nil {
		t.Fatalf("download: %v", err)
	}
	if mock.lastDownload != "backup.zip" {
		t.Fatalf("expected default download path backup.zip, got %q", mock.lastDownload)
	}

	// -d folder=7d
	stdout.Reset()
	if err := runner.Run(context.Background(), Options{Delete: []string{"backups=7d"}, HasAny: true}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(mock.lastDeleted) != 1 || mock.lastDeleted[0] != "backups=7d" {
		t.Fatalf("unexpected delete calls: %v", mock.lastDeleted)
	}

	// -d --json when 0 files deleted must return [] (not null)
	stdout.Reset()
	mock.returnEmpty = true
	if err := runner.Run(context.Background(), Options{Delete: []string{"7d"}, Folder: "empty", JSON: true, HasAny: true}); err != nil {
		t.Fatalf("delete empty json: %v", err)
	}
	if strings.TrimSpace(stdout.String()) != "[]" {
		t.Fatalf("expected empty JSON array [], got %q", stdout.String())
	}
	mock.returnEmpty = false

	// --db sqlite end-to-end with mock Drive
	dbPath := filepath.Join(t.TempDir(), "cli.sqlite")
	conn, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	_, _ = conn.Exec(`CREATE TABLE t (id INTEGER); INSERT INTO t VALUES (1);`)
	_ = conn.Close()

	stdout.Reset()
	if err := runner.Run(context.Background(), Options{DB: "sqlite", DBURL: "sqlite://" + dbPath, JSON: true, HasAny: true}); err != nil {
		t.Fatalf("db sqlite: %v", err)
	}
	if len(mock.lastUploaded) != 1 || !strings.HasSuffix(mock.lastUploaded[0], ".sqlite") {
		t.Fatalf("expected sqlite backup upload, got %v", mock.lastUploaded)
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

	if got := FormatError("boom"); !strings.Contains(got, "[-] Error: boom") {
		t.Fatalf("unexpected FormatError: %q", got)
	}
}
