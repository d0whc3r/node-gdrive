// Package cli implements command-line flag parsing, output formatting, and command execution.
package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/pflag"
)

// Options holds all parsed CLI arguments matching node-gdrive v3 flags 1:1.
type Options struct {
	List           bool
	Backup         []string
	Download       string
	Output         string
	ZipSet         bool
	ZipName        string
	Replace        bool
	Create         bool
	Folder         string
	Delete         []string
	KeepLast       int
	KeepLastSet    bool
	DB             string
	DBURL          string
	DBFormat       string
	MySQL          bool
	Stdin          bool
	Name           string
	Encrypt        bool
	Exclude        []string
	DryRun         bool
	DriveID        string
	ServiceAccount string
	JSON           bool
	Quiet          bool
	Update         bool
	Version        bool
	Help           bool
	HasAny         bool
}

const zipAutoSentinel = "__auto_zip__"

// normalizeZipArgs converts space-separated "-z backup.zip" into "--zip=backup.zip"
// so pflag's NoOptDefVal supports both "-z -f backups" and "-z backup.zip -f backups".
func normalizeZipArgs(argv []string) []string {
	out := make([]string, 0, len(argv))
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			out = append(out, argv[i:]...)
			break
		}
		if (arg == "-z" || arg == "--zip") && i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
			out = append(out, "--zip="+argv[i+1])
			i++
			continue
		}
		out = append(out, arg)
	}
	return out
}

// ParseArgs parses CLI arguments using spf13/pflag with 100% compatibility with v3 flags.
func ParseArgs(argv []string) (Options, error) {
	var opts Options
	if len(argv) == 0 {
		return opts, nil
	}
	opts.HasAny = true

	fs := pflag.NewFlagSet("node-gdrive", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)

	fs.BoolVarP(&opts.List, "list", "l", false, "List all files and folders")
	fs.StringArrayVarP(&opts.Backup, "backup", "b", nil, "Backup files, directories, or globs")
	fs.StringVar(&opts.Download, "download", "", "Download/restore a file from Google Drive")
	fs.StringVarP(&opts.Output, "output", "o", "", "Local destination path for --download")
	fs.StringVarP(&opts.ZipName, "zip", "z", "", "Zip backup files before uploading")
	fs.Lookup("zip").NoOptDefVal = zipAutoSentinel
	fs.BoolVarP(&opts.Replace, "replace", "r", false, "Replace files if already exists when uploading")
	fs.BoolVarP(&opts.Create, "create", "c", false, "Create destination upload folder if missing")
	fs.StringVarP(&opts.Folder, "folder", "f", "", "Destination or target folder path (supports nested paths like a/b/c)")
	fs.StringArrayVarP(&opts.Delete, "delete", "d", nil, "Clean files older than duration (e.g. 7d, 1M, 30m)")
	fs.IntVar(&opts.KeepLast, "keep-last", 0, "Always keep the newest N files when cleaning older files")
	fs.StringVar(&opts.DB, "db", "", "Database backup engine: postgres, mysql (or mariadb), mongodb, sqlite")
	fs.StringVar(&opts.DBURL, "db-url", "", "Database connection URI")
	fs.StringVar(&opts.DBFormat, "db-format", "", "PostgreSQL dump format: plain (.sql), custom (.dump), or tar (.tar)")
	fs.BoolVarP(&opts.MySQL, "mysql", "m", false, "Alias for --db mysql")
	fs.BoolVar(&opts.Stdin, "stdin", false, "Read upload content from stdin (requires --name)")
	fs.StringVar(&opts.Name, "name", "", "Target filename when uploading from --stdin or --db")
	fs.BoolVar(&opts.Encrypt, "encrypt", false, "Encrypt uploads / decrypt downloads with AES-256-GCM")
	fs.StringArrayVar(&opts.Exclude, "exclude", nil, "Exclude glob pattern(s) when backing up files")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "Preview uploads or deletions without modifying Google Drive")
	fs.StringVar(&opts.DriveID, "drive-id", "", "Google Shared Drive ID")
	fs.StringVar(&opts.ServiceAccount, "service-account", "", "Path to Google Service Account JSON key file")
	fs.BoolVar(&opts.JSON, "json", false, "Output command results as JSON")
	fs.BoolVarP(&opts.Quiet, "quiet", "q", false, "Suppress non-essential log output")
	fs.BoolVarP(&opts.Update, "update", "u", false, "Update standalone binary to the latest GitHub release")
	fs.BoolVarP(&opts.Version, "version", "v", false, "Print version number")
	fs.BoolVarP(&opts.Help, "help", "h", false, "Print this usage guide")

	if err := fs.Parse(normalizeZipArgs(argv)); err != nil {
		return opts, err
	}

	if fs.Changed("zip") {
		opts.ZipSet = true
		if opts.ZipName == zipAutoSentinel {
			opts.ZipName = ""
		}
	}

	if fs.Changed("keep-last") {
		if opts.KeepLast < 0 {
			return opts, fmt.Errorf("invalid --keep-last value %d: expected a non-negative integer", opts.KeepLast)
		}
		opts.KeepLastSet = true
	}

	// Positional arguments map to --backup (matching v3 defaultOption).
	opts.Backup = append(opts.Backup, fs.Args()...)

	if opts.Stdin && opts.Name == "" {
		return opts, fmt.Errorf("option --stdin requires --name <filename>")
	}

	return opts, nil
}
