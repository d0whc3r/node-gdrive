package db

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type postgresProvider struct{}

func (postgresProvider) Engine() Engine    { return EnginePostgres }
func (postgresProvider) Aliases() []string { return []string{"pg", "postgresql"} }

var postgresFormats = map[PostgresFormat]struct {
	ext      string
	mimeType string
}{
	PostgresFormatPlain:  {ext: "sql", mimeType: "application/sql"},
	PostgresFormatCustom: {ext: "dump", mimeType: "application/octet-stream"},
	PostgresFormatTar:    {ext: "tar", mimeType: "application/x-tar"},
}

func isPostgresURL(v string) bool {
	lower := strings.ToLower(strings.TrimSpace(v))
	return strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://")
}

func parsePostgresURL(raw string) (sanitizedURI, password, database string, err error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", "", "", err
	}
	if parsed.User != nil {
		if pw, ok := parsed.User.Password(); ok {
			password = pw
			parsed.User = url.User(parsed.User.Username())
		}
	}
	database = strings.TrimLeft(parsed.Path, "/")
	if database == "" {
		database = "postgres"
	}
	return parsed.String(), password, database, nil
}

func (postgresProvider) Dump(ctx context.Context, opts DumpOptions) (*DumpResult, error) {
	tag := opts.Tag
	if tag == "" {
		tag = "[db]"
	}
	format := opts.Format
	if format == "" {
		format = PostgresFormatPlain
	}
	fmtInfo, ok := postgresFormats[format]
	if !ok {
		return nil, fmt.Errorf("%s Unsupported PostgreSQL dump format %q. Expected one of: plain, custom, tar.", tag, format)
	}

	binary := FindBinary("pg_dump")
	if binary == "" {
		return nil, fmt.Errorf("%s \"pg_dump\" not found in PATH. Install postgresql-client (e.g. apt install postgresql-client / brew install libpq) or use the :db Docker image.", tag)
	}

	candidateURL := opts.URL
	if candidateURL == "" && isPostgresURL(os.Getenv("DATABASE_URL")) {
		candidateURL = os.Getenv("DATABASE_URL")
	}

	args := []string{"--no-password", fmt.Sprintf("--format=%s", format)}
	env := make(map[string]string)
	var dbName string

	if candidateURL != "" {
		sanitizedURI, parsedPw, parsedDB, err := parsePostgresURL(candidateURL)
		if err != nil {
			return nil, fmt.Errorf("%s invalid PostgreSQL URL: %w", tag, err)
		}
		dbName = opts.Database
		if dbName == "" {
			dbName = parsedDB
		}
		pw := opts.Password
		if pw == "" {
			pw = parsedPw
		}
		if pw != "" {
			env["PGPASSWORD"] = pw
		}
		args = append(args, "--dbname="+sanitizedURI)
	} else {
		host := opts.Host
		if host == "" {
			host = os.Getenv("PGHOST")
		}
		if host == "" {
			host = "localhost"
		}
		port := opts.Port
		if port == 0 {
			if p, err := strconv.Atoi(os.Getenv("PGPORT")); err == nil && p > 0 {
				port = p
			} else {
				port = 5432
			}
		}
		user := opts.User
		if user == "" {
			user = os.Getenv("PGUSER")
		}
		pw := opts.Password
		if pw == "" {
			pw = os.Getenv("PGPASSWORD")
		}
		database := opts.Database
		if database == "" {
			database = os.Getenv("PGDATABASE")
		}
		if database == "" {
			return nil, fmt.Errorf("%s Missing PostgreSQL database configuration. Set $PGDATABASE (or $DATABASE_URL / --db-url).", tag)
		}

		dbName = database
		env["PGHOST"] = host
		env["PGPORT"] = strconv.Itoa(port)
		if user != "" {
			env["PGUSER"] = user
		}
		if pw != "" {
			env["PGPASSWORD"] = pw
		}
		env["PGDATABASE"] = database
	}

	args = append(args, opts.ExtraArgs...)

	filename := opts.Filename
	if filename == "" {
		filename = fmt.Sprintf("pgdump-%s-%s.%s", SanitizeFilenamePart(dbName), time.Now().Format("2006-01-02.150405"), fmtInfo.ext)
	}

	return spawnDumpStream(ctx, spawnDumpOptions{
		engine:      EnginePostgres,
		binary:      binary,
		args:        args,
		env:         env,
		filename:    filename,
		mimeType:    fmtInfo.mimeType,
		tag:         tag,
		installHint: "Install postgresql-client or use the :db Docker image.",
	})
}
