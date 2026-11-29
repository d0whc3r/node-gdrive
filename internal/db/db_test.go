package db

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

func installFakeBin(t *testing.T, dir, name, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell fake binary test runs on unix")
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
	return p
}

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
	if _, err := DetectEngineFromURL("http://example.com", "[t]"); err == nil {
		t.Fatal("expected error for unknown scheme")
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

func TestPostgresProviderStreamAndMaterialize(t *testing.T) {
	binDir := t.TempDir()
	installFakeBin(t, binDir, "pg_dump", `
echo "ARGS:$*"
echo "PGPASSWORD:$PGPASSWORD"
`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// URL mode: password must be stripped from argv and passed via PGPASSWORD
	res, err := Dump(context.Background(), DumpOptions{
		URL:    "postgresql://alice:s3cr3t@db.local:5432/appdb",
		Format: PostgresFormatCustom,
		Tag:    "[test]",
	})
	if err != nil {
		t.Fatalf("Dump postgres: %v", err)
	}
	defer func() { _ = res.Cleanup() }()

	if res.Kind != "stream" || res.Engine != EnginePostgres || !strings.HasSuffix(res.Filename, ".dump") {
		t.Fatalf("unexpected postgres result: %+v", res)
	}
	out, _ := io.ReadAll(res.Stream)
	if err := res.Wait(); err != nil {
		t.Fatalf("Wait postgres: %v", err)
	}
	text := string(out)
	if strings.Contains(text, "alice:s3cr3t") {
		t.Fatalf("password leaked in argv: %q", text)
	}
	if !strings.Contains(text, "PGPASSWORD:s3cr3t") || !strings.Contains(text, "--format=custom") {
		t.Fatalf("unexpected pg_dump invocation: %q", text)
	}

	// PreferFile materialization
	fileRes, err := Dump(context.Background(), DumpOptions{
		Engine:     "postgres",
		Host:       "127.0.0.1",
		Port:       5432,
		User:       "bob",
		Password:   "pw123",
		Database:   "mydb",
		PreferFile: true,
		Tag:        "[test]",
	})
	if err != nil {
		t.Fatalf("Dump postgres preferFile: %v", err)
	}
	defer func() { _ = fileRes.Cleanup() }()

	if fileRes.Kind != "file" {
		t.Fatalf("expected kind=file, got %q", fileRes.Kind)
	}
	b, err := os.ReadFile(fileRes.FilePath)
	if err != nil || !strings.Contains(string(b), "PGPASSWORD:pw123") {
		t.Fatalf("unexpected materialized file: %q (%v)", b, err)
	}
}

func TestPostgresProviderErrorSanitizesURL(t *testing.T) {
	binDir := t.TempDir()
	installFakeBin(t, binDir, "pg_dump", `
echo "fatal: could not connect to postgresql://user:topsecret@db:5432/app" >&2
exit 2
`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	res, err := Dump(context.Background(), DumpOptions{
		URL: "postgresql://user:topsecret@db:5432/app",
		Tag: "[test]",
	})
	if err != nil {
		t.Fatalf("start pg_dump: %v", err)
	}
	defer func() { _ = res.Cleanup() }()
	_, _ = io.ReadAll(res.Stream)
	waitErr := res.Wait()
	if waitErr == nil {
		t.Fatal("expected non-zero exit error")
	}
	if strings.Contains(waitErr.Error(), "topsecret") || !strings.Contains(waitErr.Error(), "user:***@db") {
		t.Fatalf("expected sanitized password in error, got: %v", waitErr)
	}
}

func TestMySQLProviderUsesEnvPassword(t *testing.T) {
	binDir := t.TempDir()
	installFakeBin(t, binDir, "mysqldump", `
echo "ARGS:$*"
echo "MYSQL_PWD:$MYSQL_PWD"
`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	res, err := Dump(context.Background(), DumpOptions{
		URL: "mysql://root:mysecret@127.0.0.1:3306/shop",
		Tag: "[test]",
	})
	if err != nil {
		t.Fatalf("Dump mysql: %v", err)
	}
	defer func() { _ = res.Cleanup() }()

	out, _ := io.ReadAll(res.Stream)
	if err := res.Wait(); err != nil {
		t.Fatalf("Wait mysql: %v", err)
	}
	text := string(out)
	if strings.Contains(text, "ARGS:") && strings.Contains(strings.Split(text, "\n")[0], "mysecret") {
		t.Fatalf("mysql password leaked in argv: %q", text)
	}
	if !strings.Contains(text, "MYSQL_PWD:mysecret") || !strings.Contains(text, "--single-transaction") {
		t.Fatalf("unexpected mysqldump output: %q", text)
	}
}

func TestMongoDBProviderTempConfigAndCleanup(t *testing.T) {
	binDir := t.TempDir()
	installFakeBin(t, binDir, "mongodump", `
for a in "$@"; do
  case "$a" in
    --config=*)
      cfg="${a#--config=}"
      echo "CFG_PATH:$cfg"
      cat "$cfg"
      ;;
  esac
done
`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	res, err := Dump(context.Background(), DumpOptions{
		URL: "mongodb://admin:mongopw@mongo.local:27017/analytics",
		Tag: "[test]",
	})
	if err != nil {
		t.Fatalf("Dump mongodb: %v", err)
	}
	out, _ := io.ReadAll(res.Stream)
	if err := res.Wait(); err != nil {
		t.Fatalf("Wait mongodb: %v", err)
	}
	_ = res.Cleanup()

	text := string(out)
	if !strings.Contains(text, "uri: \"mongodb://admin:mongopw@mongo.local:27017/analytics\"") {
		t.Fatalf("expected URI inside temp config file, got: %q", text)
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "CFG_PATH:") {
			cfgPath := strings.TrimPrefix(line, "CFG_PATH:")
			if _, statErr := os.Stat(cfgPath); !os.IsNotExist(statErr) {
				t.Fatalf("expected temp mongodump config %q to be deleted after Wait", cfgPath)
			}
		}
	}
}

func TestSQLiteOnlineBackup(t *testing.T) {
	dir := t.TempDir()
	srcDB := filepath.Join(dir, "app.sqlite")

	conn, err := sql.Open("sqlite3", srcDB)
	if err != nil {
		t.Fatalf("open src sqlite: %v", err)
	}
	if _, err := conn.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items (name) VALUES ('backup-ok');`); err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}
	_ = conn.Close()

	res, err := Dump(context.Background(), DumpOptions{
		URL: "sqlite://" + srcDB,
		Tag: "[test]",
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

	bconn, err := sql.Open("sqlite3", res.FilePath)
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

	// Missing file returns error
	if _, err := Dump(context.Background(), DumpOptions{
		Engine:   "sqlite",
		Database: filepath.Join(dir, "does-not-exist.sqlite"),
		Tag:      "[test]",
	}); err == nil {
		t.Fatal("expected error for missing sqlite file")
	}
}
