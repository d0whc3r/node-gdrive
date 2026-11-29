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

type mysqlProvider struct{}

func (mysqlProvider) Engine() Engine    { return EngineMySQL }
func (mysqlProvider) Aliases() []string { return []string{"mariadb"} }

type mysqlConnection struct {
	host     string
	port     int
	user     string
	password string
	database string
}

func isMySQLURL(v string) bool {
	lower := strings.ToLower(strings.TrimSpace(v))
	return strings.HasPrefix(lower, "mysql://") || strings.HasPrefix(lower, "mariadb://")
}

func resolveMySQLConnection(opts DumpOptions, tag string) (mysqlConnection, error) {
	candidateURL := opts.URL
	if candidateURL == "" && isMySQLURL(os.Getenv("DATABASE_URL")) {
		candidateURL = os.Getenv("DATABASE_URL")
	}

	if candidateURL != "" {
		parsed, err := url.Parse(candidateURL)
		if err != nil {
			return mysqlConnection{}, fmt.Errorf("%s invalid MySQL/MariaDB URL: %w", tag, err)
		}
		host := opts.Host
		if host == "" {
			host = parsed.Hostname()
		}
		if host == "" {
			host = "localhost"
		}
		port := opts.Port
		if port == 0 {
			if p, err := strconv.Atoi(parsed.Port()); err == nil && p > 0 {
				port = p
			} else {
				port = 3306
			}
		}
		user := opts.User
		pw := opts.Password
		if parsed.User != nil {
			if user == "" {
				user = parsed.User.Username()
			}
			if pw == "" {
				pw, _ = parsed.User.Password()
			}
		}
		database := opts.Database
		if database == "" {
			database = strings.TrimLeft(parsed.Path, "/")
		}
		if user == "" || database == "" {
			return mysqlConnection{}, fmt.Errorf("%s Invalid MySQL/MariaDB URL: username and database name are required.", tag)
		}
		return mysqlConnection{host: host, port: port, user: user, password: pw, database: database}, nil
	}

	host := opts.Host
	if host == "" {
		host = os.Getenv("MYSQL_HOST")
	}
	if host == "" {
		host = "localhost"
	}
	port := opts.Port
	if port == 0 {
		if p, err := strconv.Atoi(os.Getenv("MYSQL_PORT")); err == nil && p > 0 {
			port = p
		} else {
			port = 3306
		}
	}
	user := opts.User
	if user == "" {
		user = os.Getenv("MYSQL_USER")
	}
	pw := opts.Password
	if pw == "" {
		pw = os.Getenv("MYSQL_PASSWORD")
	}
	database := opts.Database
	if database == "" {
		database = os.Getenv("MYSQL_DATABASE")
	}

	if user == "" || pw == "" || database == "" {
		return mysqlConnection{}, fmt.Errorf("%s Missing required MySQL environment variables ($MYSQL_USER, $MYSQL_PASSWORD, $MYSQL_DATABASE, $MYSQL_HOST, $MYSQL_PORT) or --db-url.", tag)
	}

	return mysqlConnection{host: host, port: port, user: user, password: pw, database: database}, nil
}

func (mysqlProvider) Dump(ctx context.Context, opts DumpOptions) (*DumpResult, error) {
	tag := opts.Tag
	if tag == "" {
		tag = "[db]"
	}
	conn, err := resolveMySQLConnection(opts, tag)
	if err != nil {
		return nil, err
	}

	binary := FindBinary("mysqldump", "mariadb-dump")
	if binary == "" {
		return nil, fmt.Errorf("%s \"mysqldump\" / \"mariadb-dump\" not found in PATH. Install mariadb-client / mysql-client or use the :db Docker image.", tag)
	}

	args := []string{
		"--single-transaction",
		"--quick",
		"--routines",
		"--triggers",
		"-h", conn.host,
		"-P", strconv.Itoa(conn.port),
		"-u", conn.user,
	}
	args = append(args, opts.ExtraArgs...)
	args = append(args, conn.database)

	env := make(map[string]string)
	if conn.password != "" {
		// MYSQL_PWD keeps the password out of argv / process listings.
		env["MYSQL_PWD"] = conn.password
	}

	filename := opts.Filename
	if filename == "" {
		filename = fmt.Sprintf("mysqldump-%s-%s.sql", SanitizeFilenamePart(conn.database), time.Now().Format("2006-01-02.150405"))
	}

	return spawnDumpStream(ctx, spawnDumpOptions{
		engine:      EngineMySQL,
		binary:      binary,
		args:        args,
		env:         env,
		filename:    filename,
		mimeType:    "application/sql",
		tag:         tag,
		installHint: "Install mariadb-client / mysql-client or use the :db Docker image.",
	})
}
