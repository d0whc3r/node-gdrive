package db

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestNormalizeAndDetectEngine(t *testing.T) {
	if got, err := NormalizeEngine("pg", "[t]"); err != nil || got != EnginePostgres {
		t.Fatalf("NormalizeEngine(pg) = (%q, %v)", got, err)
	}
	if got, err := NormalizeEngine("mariadb", "[t]"); err != nil || got != EngineMySQL {
		t.Fatalf("NormalizeEngine(mariadb) = (%q, %v)", got, err)
	}
	if got, err := NormalizeEngine("mongo", "[t]"); err != nil || got != EngineMongoDB {
		t.Fatalf("NormalizeEngine(mongo) = (%q, %v)", got, err)
	}
	if got, err := NormalizeEngine("sqlite3", "[t]"); err != nil || got != EngineSQLite {
		t.Fatalf("NormalizeEngine(sqlite3) = (%q, %v)", got, err)
	}
	if _, err := NormalizeEngine("oracle", "[t]"); err == nil {
		t.Fatal("expected error for unsupported engine")
	}

	urlCases := []struct {
		url  string
		want Engine
	}{
		{"postgresql://u:p@host:5432/db", EnginePostgres},
		{"mysql://u:p@host:3306/db", EngineMySQL},
		{"mariadb://u:p@host:3306/db", EngineMySQL},
		{"mongodb+srv://u:p@host/db", EngineMongoDB},
		{"sqlite:///tmp/app.db", EngineSQLite},
	}
	for _, tc := range urlCases {
		got, err := DetectEngineFromURL(tc.url, "[t]")
		if err != nil || got != tc.want {
			t.Fatalf("DetectEngineFromURL(%q) = (%q, %v), want %q", tc.url, got, err, tc.want)
		}
	}
}

func TestSanitizeHelpers(t *testing.T) {
	redacted := SanitizeURL("error connecting to postgresql://admin:supersecret@db.internal:5432/prod")
	if redacted != "error connecting to postgresql://admin:***@db.internal:5432/prod" {
		t.Fatalf("unexpected sanitized URL: %q", redacted)
	}
	if got := SanitizeFilenamePart("my/db name!"); got != "my_db_name" {
		t.Fatalf("unexpected sanitized filename part: %q", got)
	}
	if got := SanitizeFilenamePart("!!!"); got != "db" {
		t.Fatalf("expected fallback 'db', got %q", got)
	}
}

func TestSQLiteOnlineBackup(t *testing.T) {
	dir := t.TempDir()
	srcDB := filepath.Join(dir, "app.sqlite")

	conn, err := sql.Open("sqlite", srcDB)
	if err != nil {
		t.Fatalf("open src sqlite: %v", err)
	}
	if _, err := conn.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items (name) VALUES ('backup-ok');`); err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}
	_ = conn.Close()

	res, err := Dump(context.Background(), DumpOptions{
		Engine:   "sqlite",
		Database: srcDB,
		Tag:      "[test]",
	})
	if err != nil {
		t.Fatalf("Dump sqlite: %v", err)
	}
	defer func() { _ = res.Cleanup() }()

	if res.Kind != "file" || res.Engine != EngineSQLite {
		t.Fatalf("unexpected dump result: %+v", res)
	}
	info, err := os.Stat(res.FilePath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty backup file: %v", err)
	}

	// Verify backup integrity by querying the backed-up DB.
	bconn, err := sql.Open("sqlite", res.FilePath)
	if err != nil {
		t.Fatalf("open backup sqlite: %v", err)
	}
	defer func() { _ = bconn.Close() }()

	var name string
	if err := bconn.QueryRow(`SELECT name FROM items WHERE id = 1`).Scan(&name); err != nil {
		t.Fatalf("query backup sqlite: %v", err)
	}
	if name != "backup-ok" {
		t.Fatalf("expected 'backup-ok', got %q", name)
	}
}
