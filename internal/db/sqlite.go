package db

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	// Register pure-Go MIT-licensed SQLite driver (cgo-free) for online WAL-safe backups via database/sql.
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

type sqliteProvider struct{}

func (sqliteProvider) Engine() Engine    { return EngineSQLite }
func (sqliteProvider) Aliases() []string { return []string{"sqlite3"} }

func isSQLiteURL(v string) bool {
	lower := strings.ToLower(strings.TrimSpace(v))
	return strings.HasPrefix(lower, "sqlite:") || strings.HasPrefix(lower, "sqlite3:") || strings.HasPrefix(lower, "file:")
}

func resolveSQLitePath(opts DumpOptions, tag string) (string, error) {
	raw := opts.Database
	if raw == "" {
		raw = opts.URL
	}
	if raw == "" {
		raw = os.Getenv("SQLITE_PATH")
	}
	if raw == "" && isSQLiteURL(os.Getenv("DATABASE_URL")) {
		raw = os.Getenv("DATABASE_URL")
	}
	if raw == "" {
		return "", fmt.Errorf("%s missing SQLite database path: set $SQLITE_PATH (or --db-url sqlite:///path/to/db.sqlite)", tag)
	}

	filePath := raw
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "sqlite3://"):
		filePath = raw[len("sqlite3://"):]
	case strings.HasPrefix(lower, "sqlite://"):
		filePath = raw[len("sqlite://"):]
	case strings.HasPrefix(lower, "sqlite3:"):
		filePath = raw[len("sqlite3:"):]
	case strings.HasPrefix(lower, "sqlite:"):
		filePath = raw[len("sqlite:"):]
	case strings.HasPrefix(lower, "file://"):
		filePath = raw[len("file://"):]
	case strings.HasPrefix(lower, "file:"):
		filePath = raw[len("file:"):]
	}
	if unescaped, err := url.PathUnescape(filePath); err == nil {
		filePath = unescaped
	}

	resolved, err := filepath.Abs(filePath)
	if err != nil {
		return "", err
	}
	stat, err := os.Stat(resolved)
	if err != nil || stat.IsDir() {
		return "", fmt.Errorf("%s SQLite database file not found: %q", tag, resolved)
	}
	return resolved, nil
}

func (sqliteProvider) Dump(ctx context.Context, opts DumpOptions) (*DumpResult, error) {
	tag := opts.Tag
	if tag == "" {
		tag = "[db]"
	}
	sourcePath, err := resolveSQLitePath(opts, tag)
	if err != nil {
		return nil, err
	}

	ext := filepath.Ext(sourcePath)
	baseName := strings.TrimSuffix(filepath.Base(sourcePath), ext)
	filename := opts.Filename
	if filename == "" {
		filename = fmt.Sprintf("sqlite-%s-%s.sqlite", SanitizeFilenamePart(baseName), time.Now().Format("2006-01-02.150405"))
	}

	tempDir, err := os.MkdirTemp("", "db-sqlite-")
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(tempDir, 0o700); err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, err
	}
	destPath := filepath.Join(tempDir, filepath.Base(filename))

	dsn := fmt.Sprintf("file:%s?mode=ro", filepath.ToSlash(sourcePath))
	conn, err := sql.Open("sqlite3", dsn)
	if err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, fmt.Errorf("%s open sqlite database: %w", tag, err)
	}
	defer func() { _ = conn.Close() }()

	escapedDest := strings.ReplaceAll(destPath, "'", "''")
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", escapedDest)); err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, fmt.Errorf("%s sqlite online backup failed: %w", tag, err)
	}
	if err := os.Chmod(destPath, 0o600); err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, err
	}

	return &DumpResult{
		Kind:     "file",
		Engine:   EngineSQLite,
		Filename: filename,
		MimeType: "application/vnd.sqlite3",
		FilePath: destPath,
		TempDir:  tempDir,
		Cleanup: func() error {
			return os.RemoveAll(tempDir)
		},
	}, nil
}
