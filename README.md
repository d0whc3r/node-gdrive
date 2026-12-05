# node-gdrive

Fast, single-binary **Go** CLI to back up, restore, encrypt, and prune **files and databases (PostgreSQL, MySQL/MariaDB, MongoDB, SQLite)** on **Google Drive**—works via **Docker**, **prebuilt standalone binaries** (Linux, macOS, Windows — `x64` & `arm64`), or `go install`.

Website: <https://d0whc3r.github.io/node-gdrive/>

[![CI](https://img.shields.io/github/actions/workflow/status/d0whc3r/node-gdrive/ci.yml?branch=master&style=flat-square&logo=githubactions&logoColor=white&label=CI)](https://github.com/d0whc3r/node-gdrive/actions/workflows/ci.yml)
[![Docker Hub](https://img.shields.io/docker/v/d0whc3r/gdrive?style=flat-square&logo=docker&logoColor=white&label=docker)](https://hub.docker.com/r/d0whc3r/gdrive)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue?style=flat-square)](./LICENSE)

> **Upgrading from v3 (Node.js) to v4 (Go):** CLI flags, environment variables, `token.json` files, Docker images (`d0whc3r/gdrive`), and `NGDE` v1 AES-256-GCM encrypted backups are **100% compatible**. Existing v3 standalone binaries can upgrade directly with `node-gdrive --update`.

---

## Ways to Run

### 1. Standalone Binary (Recommended)

Install the prebuilt static binary on **Linux (`x64`, `arm64`)** or **macOS (`x64`, `arm64`)**:

```bash
curl -fsSL https://raw.githubusercontent.com/d0whc3r/node-gdrive/master/install.sh | sh
```

Optional installer overrides:

```bash
VERSION=v4.0.0 INSTALL_DIR="$HOME/.local/bin" \
  curl -fsSL https://raw.githubusercontent.com/d0whc3r/node-gdrive/master/install.sh | sh
```

Update in place at any time (no Google Drive credentials required):

```bash
node-gdrive --update            # Download latest GitHub release and replace binary atomically
node-gdrive --update --dry-run  # Check if a newer release is available without modifying the binary
node-gdrive --update --json     # Output machine-readable update status
```

Windows binaries (`node-gdrive-win-x64.exe`, `node-gdrive-win-arm64.exe`) are available on [GitHub Releases](https://github.com/d0whc3r/node-gdrive/releases) and also support `--update`.

### 2. Docker

```bash
docker run --rm d0whc3r/gdrive --help

# Mount your secrets folder read-only and list files
docker run --rm -v "$PWD/secrets:/app/secrets:ro" d0whc3r/gdrive -l

# Back up a local directory into Google Drive
docker run --rm \
  -v "$PWD/secrets:/app/secrets:ro" \
  -v "$PWD/data:/data:ro" \
  d0whc3r/gdrive -b /data -z backup.zip -f backups/daily -c -r

# Back up PostgreSQL / MySQL / MariaDB / MongoDB using the :db image variant
# (includes pg_dump, mariadb-dump, and mongodump; SQLite works in both images)
docker run --rm \
  -v "$PWD/secrets:/app/secrets:ro" \
  -e DATABASE_URL="postgresql://user:pass@host:5432/mydb" \
  d0whc3r/gdrive:db --db postgres -f backups/pg -c --encrypt
```

### 3. `go install`

```bash
go install github.com/d0whc3r/node-gdrive/cmd/node-gdrive@latest
```

---

## Authentication Setup

### Option A: Service Account (Recommended for Servers, Cron & Docker)

1. In [Google Cloud Console](https://console.cloud.google.com/), enable the **Google Drive API**, create a **Service Account**, and download its JSON key to `./secrets/service-account.json`.
2. Share your target Google Drive folder or **Shared Drive** with the Service Account email address.
3. Run with `GOOGLE_APPLICATION_CREDENTIALS` or `--service-account`:

```bash
GOOGLE_APPLICATION_CREDENTIALS=./secrets/service-account.json \
  node-gdrive -l --drive-id <SHARED_DRIVE_ID>
```

### Option B: OAuth2 Desktop App (Personal Google Drive)

1. In [Google Cloud Console](https://console.cloud.google.com/), enable the **Google Drive API**, create an **OAuth 2.0 Desktop App** client, and save the JSON as `./secrets/credentials.json`.
2. Run any command (e.g., `node-gdrive -l`).
3. Open the printed authorization URL in your browser and approve access. `node-gdrive` captures the callback via a local loopback server (`http://127.0.0.1:<port>/oauth2callback`, PKCE `S256` + `state`) and saves `./secrets/token.json` with `0600` permissions.

---

## Database Backups

| Engine | CLI Flag / Aliases | Underlying Method | Docker Image |
| :--- | :--- | :--- | :--- |
| **PostgreSQL** | `--db postgres` (`pg`, `postgresql`) | `pg_dump` (`plain`, `custom`, `tar`) | `d0whc3r/gdrive:db` |
| **MySQL / MariaDB** | `--db mysql` (`mariadb`, `-m`) | `mysqldump` / `mariadb-dump` | `d0whc3r/gdrive:db` |
| **MongoDB** | `--db mongodb` (`mongo`) | `mongodump --archive` | `d0whc3r/gdrive:db` |
| **SQLite** | `--db sqlite` (`sqlite3`) | Pure-Go `VACUUM INTO` online backup (WAL-safe, zero external deps) | `d0whc3r/gdrive:latest` & `:db` |

> **Credential Safety:** Passwords are never passed in CLI arguments (`ps`-safe). They are injected via `PGPASSWORD`, `MYSQL_PWD`, or a temporary `0600` `mongodump --config` file that is deleted immediately after the dump completes.

```bash
# PostgreSQL via connection URI (auto-detects engine)
node-gdrive --db-url "postgresql://postgres:secret@db.internal:5432/app?sslmode=require" \
  --db-format custom -f backups/pg -c --encrypt

# MySQL / MariaDB
MYSQL_HOST=db.internal MYSQL_USER=root MYSQL_PASSWORD=secret MYSQL_DATABASE=app \
  node-gdrive --db mysql -f backups/mysql -c

# MongoDB
node-gdrive --db-url "mongodb+srv://user:secret@cluster.example.net/app" \
  -f backups/mongo -c

# SQLite (WAL-safe online backup, works in both :latest and :db images)
SQLITE_PATH=./data/app.sqlite node-gdrive --db sqlite -f backups/sqlite -z -c
```

---

## Client-Side Encryption (`--encrypt`)

Set `BACKUP_ENCRYPTION_KEY` and pass `--encrypt` on upload and download. Files are encrypted with **AES-256-GCM** using a per-file random 16-byte salt (`scrypt`, `N=16384, r=8, p=1`), random 12-byte nonce, and `NGDE` v1 header (100% compatible with v3 backups).

```bash
export BACKUP_ENCRYPTION_KEY="change-me-to-a-strong-passphrase"

# Encrypt and upload
node-gdrive -b ./data -z backup.zip -f backups -c -r --encrypt

# Download and decrypt
node-gdrive --download backup.zip.enc -f backups -o ./backup.zip --encrypt
```

---

## CLI Reference

Run `node-gdrive --help` for the full list of options, or see `example.env` for all supported environment variables. The [website](https://d0whc3r.github.io/node-gdrive/) lists every flag and environment variable.

## Development

```bash
# Run unit tests with race detector
go test -race ./...

# Build local binary
go build -o node-gdrive ./cmd/node-gdrive

# Run live Google Drive integration tests (requires CREDENTIALS_JSON & TOKEN_JSON or ./secrets/*)
# WARNING: deletes every file in the Drive account. Use a dedicated test account.
DELETE_ALL_FILES=true go test -tags=integration -v ./internal/drive
```

## License

[MIT](./LICENSE)
