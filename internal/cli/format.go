package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/d0whc3r/node-gdrive/internal/drive"
	"github.com/fatih/color"
)

var (
	folderStyle = color.New(color.Bold, color.FgCyan)
	errorStyle  = color.New(color.Bold, color.FgRed)
)

// FormatError formats a CLI error line matching v3 style while respecting NO_COLOR and TTY detection.
func FormatError(msg string) string {
	return errorStyle.Sprintf("[-] Error: %s", msg)
}

func formatFolder(name string) string {
	if name == "" {
		return ""
	}
	return folderStyle.Sprint(name)
}

func printBeautifulFiles(w io.Writer, files []drive.FileMeta) {
	idToName := make(map[string]string, len(files))
	for _, f := range files {
		if f.ID != "" && f.Name != "" {
			idToName[f.ID] = f.Name
		}
	}

	parsed := make([]drive.FileMeta, len(files))
	for i, f := range files {
		if len(f.Parents) > 0 {
			f.ParentFolder = idToName[f.Parents[0]]
		}
		parsed[i] = f
	}

	sort.Slice(parsed, func(i, j int) bool {
		a, b := parsed[i], parsed[j]
		if a.IsFolder != b.IsFolder {
			return a.IsFolder
		}
		aHasParent := a.ParentFolder != ""
		bHasParent := b.ParentFolder != ""
		if aHasParent != bHasParent {
			return aHasParent
		}
		if a.ParentFolder != "" && b.ParentFolder != "" && a.ParentFolder != b.ParentFolder {
			return strings.Compare(a.ParentFolder, b.ParentFolder) < 0
		}
		return strings.Compare(a.Name, b.Name) < 0
	})

	for _, f := range parsed {
		name := f.Name
		if f.IsFolder {
			name = formatFolder(name)
		}
		parent := ""
		if f.ParentFolder != "" {
			parent = formatFolder(f.ParentFolder + "/")
		}
		_, _ = fmt.Fprintf(w, "%s%s\n", parent, name)
	}
}

// UsageGuide returns the formatted CLI help text.
func UsageGuide(version string) string {
	const ex = "node-gdrive"
	return fmt.Sprintf(`Help for %s v%s

  Usage of %s in command line.

Options

  -l, --list                       List all files and folders
  -b, --backup file*               Backup files, directories, or globs
      --download fileId|name       Download/restore a file from Google Drive
  -o, --output path                Local destination path for --download
  -z, --zip [zipname.zip]          Zip backup files before uploading
  -r, --replace                    Replace files if already exists when uploading
  -c, --create                     Create destination upload folder if missing
  -f, --folder foldername          Destination or target folder path (supports nested paths like a/b/c)
  -d, --delete folder=duration     Clean files older than duration (e.g. 7d, 1M, 30m)
      --keep-last N                Always keep the newest N files when cleaning older files
      --db engine                  Database backup engine: postgres, mysql (or mariadb), mongodb, sqlite
      --db-url uri                 Database connection URI (auto-detects engine from scheme; overrides $DATABASE_URL)
      --db-format format           PostgreSQL dump format: plain (.sql), custom (.dump), or tar (.tar)
  -m, --mysql                      Alias for --db mysql (uses $MYSQL_* or $DATABASE_URL)
      --stdin                      Read upload content from stdin (requires --name)
      --name filename              Target filename when uploading from --stdin or --db
      --encrypt                    Encrypt uploads / decrypt downloads with AES-256-GCM using $BACKUP_ENCRYPTION_KEY
      --exclude glob               Exclude glob pattern(s) when backing up files
      --dry-run                    Preview uploads or deletions without modifying Google Drive
      --drive-id id                Google Shared Drive ID
      --service-account path       Path to Google Service Account JSON key file
      --json                       Output command results as JSON
  -q, --quiet                      Suppress non-essential log output
  -u, --update                     Update standalone binary to the latest GitHub release (supports --dry-run)
  -v, --version                    Print version number
  -h, --help                       Print this usage guide

Examples

  1. List files (or JSON output).
     $ %s -l --json

  2. Backup multiple files to nested folder.
     $ %s -b file1.txt -b images/logo.png -f backups/app -c

  3. Backup files as encrypted zip excluding logs.
     $ BACKUP_ENCRYPTION_KEY=secret %s -b "./data/*" --exclude "*.log" -z backup.zip -f backups -c -r --encrypt

  4. Stream stdin directly to Google Drive.
     $ pg_dump mydb | %s --stdin --name mydb.sql -f backups/pg -c

  5. Download and decrypt a backup.
     $ BACKUP_ENCRYPTION_KEY=secret %s --download backup.zip.enc -f backups -o ./backup.zip --encrypt

  6. Clean files older than 7 days while keeping the 5 newest (dry run).
     $ %s -f backups -d 7d --keep-last 5 --dry-run

  7. Backup PostgreSQL, MySQL, MongoDB, or SQLite natively.
     $ %s --db postgres -f backups/pg -c --encrypt
     $ %s --db-url "mongodb+srv://user:pass@host/mydb" -f backups/mongo -c
     $ %s --db sqlite -f backups/sqlite -z -c
`, ex, version, ex, ex, ex, ex, ex, ex, ex, ex, ex, ex)
}
