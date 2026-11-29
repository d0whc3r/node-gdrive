// Package db provides native database backup providers for PostgreSQL, MySQL/MariaDB, MongoDB, and SQLite.
package db

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Engine identifies a supported database backup engine.
type Engine string

// Supported database engines.
const (
	EnginePostgres Engine = "postgres"
	EngineMySQL    Engine = "mysql"
	EngineMongoDB  Engine = "mongodb"
	EngineSQLite   Engine = "sqlite"
)

// PostgresFormat selects pg_dump output format.
type PostgresFormat string

// Supported PostgreSQL dump output formats.
const (
	PostgresFormatPlain  PostgresFormat = "plain"
	PostgresFormatCustom PostgresFormat = "custom"
	PostgresFormatTar    PostgresFormat = "tar"
)

// SupportedEngines lists all canonical engine names.
var SupportedEngines = []Engine{EnginePostgres, EngineMySQL, EngineMongoDB, EngineSQLite}

// DumpOptions configures a database backup.
type DumpOptions struct {
	Engine     string
	URL        string
	Host       string
	Port       int
	User       string
	Password   string
	Database   string
	Format     PostgresFormat
	PreferFile bool
	Filename   string
	ExtraArgs  []string
	Tag        string
}

// DumpResult holds either a live stdout stream or a materialized temporary file.
type DumpResult struct {
	Kind     string // "stream" or "file"
	Engine   Engine
	Filename string
	MimeType string

	// Stream fields (when Kind == "stream")
	Stream io.ReadCloser
	Wait   func() error

	// File fields (when Kind == "file")
	FilePath string
	TempDir  string

	// Cleanup terminates any active process and removes temporary directories.
	Cleanup func() error
}

// Provider implements backup dumping for a specific database engine.
type Provider interface {
	Engine() Engine
	Aliases() []string
	Dump(ctx context.Context, opts DumpOptions) (*DumpResult, error)
}

var (
	providers   = []Provider{postgresProvider{}, mysqlProvider{}, mongodbProvider{}, sqliteProvider{}}
	providerMap = func() map[string]Provider {
		m := make(map[string]Provider)
		for _, p := range providers {
			m[string(p.Engine())] = p
			for _, a := range p.Aliases() {
				m[a] = p
			}
		}
		return m
	}()
)

// NormalizeEngine resolves an engine name or alias to its canonical Engine.
func NormalizeEngine(value, tag string) (Engine, error) {
	if tag == "" {
		tag = "[db]"
	}
	norm := strings.ToLower(strings.TrimSpace(value))
	p, ok := providerMap[norm]
	if !ok {
		return "", fmt.Errorf("%s unsupported database engine %q: supported engines are postgres, mysql, mongodb, sqlite", tag, value)
	}
	return p.Engine(), nil
}

// DetectEngineFromURL infers the database engine from a connection URI scheme.
func DetectEngineFromURL(rawURL, tag string) (Engine, error) {
	if tag == "" {
		tag = "[db]"
	}
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	switch {
	case strings.HasPrefix(lower, "postgres://"), strings.HasPrefix(lower, "postgresql://"):
		return EnginePostgres, nil
	case strings.HasPrefix(lower, "mysql://"), strings.HasPrefix(lower, "mariadb://"):
		return EngineMySQL, nil
	case strings.HasPrefix(lower, "mongodb://"), strings.HasPrefix(lower, "mongodb+srv://"):
		return EngineMongoDB, nil
	case strings.HasPrefix(lower, "sqlite://"), strings.HasPrefix(lower, "sqlite3://"),
		strings.HasPrefix(lower, "sqlite:"), strings.HasPrefix(lower, "sqlite3:"),
		strings.HasPrefix(lower, "file:"):
		return EngineSQLite, nil
	default:
		return "", fmt.Errorf("%s could not detect database engine from URL: supported schemes are postgresql://, mysql://, mariadb://, mongodb://, sqlite://", tag)
	}
}

// Dump creates a database dump using the appropriate provider.
func Dump(ctx context.Context, opts DumpOptions) (*DumpResult, error) {
	if opts.Tag == "" {
		opts.Tag = "[db]"
	}

	var engine Engine
	var err error
	switch {
	case opts.Engine != "":
		engine, err = NormalizeEngine(opts.Engine, opts.Tag)
	case opts.URL != "":
		engine, err = DetectEngineFromURL(opts.URL, opts.Tag)
	case os.Getenv("DATABASE_URL") != "":
		engine, err = DetectEngineFromURL(os.Getenv("DATABASE_URL"), opts.Tag)
	default:
		return nil, fmt.Errorf("%s database engine not specified: pass --db <postgres|mysql|mongodb|sqlite> or --db-url <uri>", opts.Tag)
	}
	if err != nil {
		return nil, err
	}

	opts.Engine = string(engine)
	res, err := providerMap[string(engine)].Dump(ctx, opts)
	if err != nil {
		return nil, err
	}

	if opts.PreferFile && res.Kind == "stream" {
		return materializeStreamToFile(res)
	}
	return res, nil
}

func materializeStreamToFile(res *DumpResult) (*DumpResult, error) {
	tempDir, err := os.MkdirTemp("", fmt.Sprintf("db-%s-", res.Engine))
	if err != nil {
		_ = res.Cleanup()
		return nil, err
	}
	if err := os.Chmod(tempDir, 0o700); err != nil {
		_ = res.Cleanup()
		_ = os.RemoveAll(tempDir)
		return nil, err
	}

	filePath := filepath.Join(tempDir, filepath.Base(res.Filename))
	out, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = res.Cleanup()
		_ = os.RemoveAll(tempDir)
		return nil, err
	}

	_, copyErr := io.Copy(out, res.Stream)
	closeErr := out.Close()
	waitErr := res.Wait()
	_ = res.Cleanup()

	if copyErr != nil {
		_ = os.RemoveAll(tempDir)
		return nil, copyErr
	}
	if closeErr != nil {
		_ = os.RemoveAll(tempDir)
		return nil, closeErr
	}
	if waitErr != nil {
		_ = os.RemoveAll(tempDir)
		return nil, waitErr
	}

	return &DumpResult{
		Kind:     "file",
		Engine:   res.Engine,
		Filename: res.Filename,
		MimeType: res.MimeType,
		FilePath: filePath,
		TempDir:  tempDir,
		Cleanup: func() error {
			return os.RemoveAll(tempDir)
		},
	}, nil
}
