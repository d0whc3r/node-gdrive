package db

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type mongodbProvider struct{}

func (mongodbProvider) Engine() Engine    { return EngineMongoDB }
func (mongodbProvider) Aliases() []string { return []string{"mongo"} }

func isMongoURL(v string) bool {
	lower := strings.ToLower(strings.TrimSpace(v))
	return strings.HasPrefix(lower, "mongodb://") || strings.HasPrefix(lower, "mongodb+srv://")
}

func yamlQuote(v string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (mongodbProvider) Dump(ctx context.Context, opts DumpOptions) (*DumpResult, error) {
	tag := opts.Tag
	if tag == "" {
		tag = "[db]"
	}
	binary := FindBinary("mongodump")
	if binary == "" {
		return nil, fmt.Errorf("%s \"mongodump\" not found in PATH. Install mongodb-database-tools or use the :db Docker image.", tag)
	}

	candidateURL := opts.URL
	if candidateURL == "" {
		candidateURL = os.Getenv("MONGODB_URI")
	}
	if candidateURL == "" && isMongoURL(os.Getenv("DATABASE_URL")) {
		candidateURL = os.Getenv("DATABASE_URL")
	}

	args := []string{"--archive"}
	dbLabel := "mongodb"
	var configYAML string

	if candidateURL != "" {
		var parsedDB string
		if parsed, err := url.Parse(candidateURL); err == nil {
			parsedDB = strings.TrimLeft(parsed.Path, "/")
		}
		if opts.Database != "" {
			dbLabel = opts.Database
			args = append(args, "--db", opts.Database)
		} else if parsedDB != "" {
			dbLabel = parsedDB
		}
		configYAML = fmt.Sprintf("uri: %s\n", yamlQuote(candidateURL))
	} else {
		host := opts.Host
		if host == "" {
			host = os.Getenv("MONGO_HOST")
		}
		if host == "" {
			host = "localhost"
		}
		port := opts.Port
		if port == 0 {
			if p, err := strconv.Atoi(os.Getenv("MONGO_PORT")); err == nil && p > 0 {
				port = p
			} else {
				port = 27017
			}
		}
		user := opts.User
		if user == "" {
			user = os.Getenv("MONGO_USER")
		}
		pw := opts.Password
		if pw == "" {
			pw = os.Getenv("MONGO_PASSWORD")
		}
		database := opts.Database
		if database == "" {
			database = os.Getenv("MONGO_DATABASE")
		}
		authDB := os.Getenv("MONGO_AUTH_DB")

		if database == "" && opts.Host == "" && os.Getenv("MONGO_HOST") == "" {
			return nil, fmt.Errorf("%s Missing MongoDB configuration. Set $MONGODB_URI (or $MONGO_DATABASE / $MONGO_HOST / --db-url).", tag)
		}

		if database != "" {
			dbLabel = database
		} else {
			dbLabel = "all"
		}
		args = append(args, "--host", host, "--port", strconv.Itoa(port))
		if database != "" {
			args = append(args, "--db", database)
		}
		if user != "" {
			args = append(args, "--username", user)
		}
		if authDB != "" {
			args = append(args, "--authenticationDatabase", authDB)
		}
		if pw != "" {
			configYAML = fmt.Sprintf("password: %s\n", yamlQuote(pw))
		}
	}

	var tempConfigDir string
	if configYAML != "" {
		var err error
		tempConfigDir, err = os.MkdirTemp("", "db-mongo-cfg-")
		if err != nil {
			return nil, err
		}
		if err := os.Chmod(tempConfigDir, 0o700); err != nil {
			_ = os.RemoveAll(tempConfigDir)
			return nil, err
		}
		cfgPath := filepath.Join(tempConfigDir, "mongodump.conf")
		if err := os.WriteFile(cfgPath, []byte(configYAML), 0o600); err != nil {
			_ = os.RemoveAll(tempConfigDir)
			return nil, err
		}
		args = append(args, "--config="+cfgPath)
	}

	args = append(args, opts.ExtraArgs...)

	filename := opts.Filename
	if filename == "" {
		filename = fmt.Sprintf("mongodump-%s-%s.archive", SanitizeFilenamePart(dbLabel), time.Now().Format("2006-01-02.150405"))
	}

	return spawnDumpStream(ctx, spawnDumpOptions{
		engine:      EngineMongoDB,
		binary:      binary,
		args:        args,
		filename:    filename,
		mimeType:    "application/octet-stream",
		tag:         tag,
		installHint: "Install mongodb-database-tools or use the :db Docker image.",
		onCleanup: func() error {
			if tempConfigDir != "" {
				return os.RemoveAll(tempConfigDir)
			}
			return nil
		},
	})
}
