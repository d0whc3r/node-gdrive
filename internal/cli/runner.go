package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/d0whc3r/node-gdrive/internal/config"
	"github.com/d0whc3r/node-gdrive/internal/db"
	"github.com/d0whc3r/node-gdrive/internal/drive"
	"github.com/d0whc3r/node-gdrive/internal/updater"
)

// DriveAPI abstracts drive.Client for clean CLI unit testing.
type DriveAPI interface {
	ListFiles(ctx context.Context, opts drive.ListOptions) ([]drive.FileMeta, error)
	UploadFiles(ctx context.Context, inputs []string, opts drive.UploadFilesOptions) (map[string]drive.FileMeta, error)
	UploadStream(ctx context.Context, r io.Reader, fileName string, opts drive.UploadOptions) (drive.FileMeta, error)
	DownloadFile(ctx context.Context, fileIDOrName, destPath string, opts drive.DownloadOptions) (string, error)
	CleanOlder(ctx context.Context, timeSpace string, opts drive.CleanOlderOptions) ([]drive.FileMeta, error)
}

type stdLogger struct {
	out   io.Writer
	err   io.Writer
	quiet bool
}

func (l *stdLogger) Info(format string, args ...any) {
	if !l.quiet {
		_, _ = fmt.Fprintf(l.out, format+"\n", args...)
	}
}

func (l *stdLogger) Warn(format string, args ...any) {
	if !l.quiet {
		_, _ = fmt.Fprintf(l.err, format+"\n", args...)
	}
}

func (l *stdLogger) Error(format string, args ...any) {
	_, _ = fmt.Fprintf(l.err, format+"\n", args...)
}

// Runner executes CLI commands.
type Runner struct {
	Version string
	Stdout  io.Writer
	Stderr  io.Writer
	Stdin   io.Reader
	Drive   DriveAPI
	Env     config.Config
}

// Run executes parsed CLI options.
func (r *Runner) Run(ctx context.Context, opts Options) error {
	if opts.Version {
		_, _ = fmt.Fprintln(r.Stdout, r.Version)
		return nil
	}

	if opts.Update {
		quiet := opts.Quiet || opts.JSON
		var logFn func(string, ...any)
		if !quiet {
			logFn = func(format string, args ...any) {
				_, _ = fmt.Fprintf(r.Stdout, format+"\n", args...)
			}
		}
		res, err := updater.SelfUpdate(ctx, updater.Options{
			Repo:           "d0whc3r/node-gdrive",
			BinName:        "node-gdrive",
			CurrentVersion: r.Version,
			Tag:            r.Env.Tag,
			DryRun:         opts.DryRun,
			LogInfo:        logFn,
		})
		if err != nil {
			return err
		}
		if opts.JSON {
			return r.printJSON(res)
		}
		return nil
	}

	if opts.Help || !opts.HasAny {
		_, _ = fmt.Fprint(r.Stdout, UsageGuide(r.Version))
		return nil
	}

	silentLogs := opts.Quiet || opts.JSON
	logger := &stdLogger{out: r.Stdout, err: r.Stderr, quiet: silentLogs}

	client := r.Drive
	if client == nil {
		client = drive.New(drive.Config{
			CredentialsFile:    r.Env.CredentialsFile,
			TokenFile:          r.Env.TokenFile,
			ServiceAccountFile: opts.ServiceAccount,
			SharedDriveID:      opts.DriveID,
			DryRun:             opts.DryRun,
			Logger:             logger,
			Tag:                r.Env.Tag,
		})
	}

	if opts.List {
		if err := r.runList(ctx, client, logger, opts); err != nil {
			return err
		}
	}
	if len(opts.Backup) > 0 {
		if err := r.runBackup(ctx, client, opts); err != nil {
			return err
		}
	}
	if opts.Stdin {
		if err := r.runStdin(ctx, client, opts); err != nil {
			return err
		}
	}
	if opts.Download != "" {
		if err := r.runDownload(ctx, client, logger, opts); err != nil {
			return err
		}
	}
	if len(opts.Delete) > 0 {
		if err := r.runDelete(ctx, client, opts); err != nil {
			return err
		}
	}
	if opts.DB != "" || opts.DBURL != "" || opts.MySQL {
		if err := r.runDatabaseBackup(ctx, client, opts); err != nil {
			return err
		}
	}

	return nil
}

func (r *Runner) encryptionKey(opts Options) (string, error) {
	if !opts.Encrypt {
		return "", nil
	}
	if r.Env.BackupEncryptionKey == "" {
		return "", fmt.Errorf("%s --encrypt requires BACKUP_ENCRYPTION_KEY environment variable to be set", r.Env.Tag)
	}
	return r.Env.BackupEncryptionKey, nil
}

func (r *Runner) printJSON(v any) error {
	enc := json.NewEncoder(r.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (r *Runner) runList(ctx context.Context, client DriveAPI, logger *stdLogger, opts Options) error {
	all, err := client.ListFiles(ctx, drive.ListOptions{})
	if err != nil {
		return err
	}
	files := make([]drive.FileMeta, 0, len(all))
	for _, f := range all {
		if !f.IsDeleted {
			files = append(files, f)
		}
	}
	if opts.JSON {
		return r.printJSON(files)
	}
	if len(files) > 0 {
		logger.Info("%s File list: %d", r.Env.Tag, len(files))
		if !logger.quiet {
			printBeautifulFiles(r.Stdout, files)
		}
	} else {
		logger.Info("%s No files found.", r.Env.Tag)
	}
	return nil
}

func (r *Runner) runBackup(ctx context.Context, client DriveAPI, opts Options) error {
	key, err := r.encryptionKey(opts)
	if err != nil {
		return err
	}
	dryRun := opts.DryRun
	uploaded, err := client.UploadFiles(ctx, opts.Backup, drive.UploadFilesOptions{
		FolderName:   opts.Folder,
		Create:       opts.Create,
		Replace:      opts.Replace,
		DryRun:       &dryRun,
		EncryptKey:   key,
		Compress:     opts.ZipSet,
		CompressName: opts.ZipName,
		Exclude:      opts.Exclude,
	})
	if err != nil {
		return err
	}
	if opts.JSON {
		return r.printJSON(uploaded)
	}
	return nil
}

func (r *Runner) runStdin(ctx context.Context, client DriveAPI, opts Options) error {
	key, err := r.encryptionKey(opts)
	if err != nil {
		return err
	}
	dryRun := opts.DryRun
	uploaded, err := client.UploadStream(ctx, r.Stdin, opts.Name, drive.UploadOptions{
		FolderName: opts.Folder,
		Create:     opts.Create,
		Replace:    opts.Replace,
		DryRun:     &dryRun,
		EncryptKey: key,
	})
	if err != nil {
		return err
	}
	if opts.JSON {
		return r.printJSON(uploaded)
	}
	return nil
}

func (r *Runner) runDownload(ctx context.Context, client DriveAPI, logger *stdLogger, opts Options) error {
	key, err := r.encryptionKey(opts)
	if err != nil {
		return err
	}
	dest := opts.Output
	if dest == "" {
		if key != "" && strings.HasSuffix(opts.Download, ".enc") {
			dest = strings.TrimSuffix(opts.Download, ".enc")
		} else {
			dest = filepath.Base(opts.Download)
		}
	}
	saved, err := client.DownloadFile(ctx, opts.Download, dest, drive.DownloadOptions{
		DecryptKey: key,
		FolderName: opts.Folder,
	})
	if err != nil {
		return err
	}
	if opts.JSON {
		return r.printJSON(map[string]string{"downloaded": saved})
	}
	logger.Info("%s Downloaded to %s", r.Env.Tag, saved)
	return nil
}

func parseDeleteArg(arg string) (folder, timeSpace string) {
	if idx := strings.LastIndex(arg, "="); idx > 0 {
		return arg[:idx], arg[idx+1:]
	}
	return "", arg
}

func (r *Runner) runDelete(ctx context.Context, client DriveAPI, opts Options) error {
	dryRun := opts.DryRun
	deleted := make([]drive.FileMeta, 0)
	for _, raw := range opts.Delete {
		folder, timeSpace := parseDeleteArg(raw)
		if folder == "" {
			folder = opts.Folder
		}
		batch, err := client.CleanOlder(ctx, timeSpace, drive.CleanOlderOptions{
			FolderName: folder,
			DryRun:     &dryRun,
			KeepLast:   opts.KeepLast,
		})
		if err != nil {
			return err
		}
		deleted = append(deleted, batch...)
	}
	if opts.JSON {
		return r.printJSON(deleted)
	}
	return nil
}

func (r *Runner) runDatabaseBackup(ctx context.Context, client DriveAPI, opts Options) error {
	engine := opts.DB
	if engine == "" && opts.MySQL {
		engine = string(db.EngineMySQL)
	}
	key, err := r.encryptionKey(opts)
	if err != nil {
		return err
	}

	dump, err := db.Dump(ctx, db.DumpOptions{
		Engine:     engine,
		URL:        opts.DBURL,
		Format:     db.PostgresFormat(opts.DBFormat),
		PreferFile: opts.ZipSet,
		Filename:   opts.Name,
		Tag:        r.Env.Tag,
	})
	if err != nil {
		return err
	}
	defer func() { _ = dump.Cleanup() }()

	dryRun := opts.DryRun
	if dump.Kind == "stream" {
		uploaded, upErr := client.UploadStream(ctx, dump.Stream, dump.Filename, drive.UploadOptions{
			FolderName: opts.Folder,
			Create:     opts.Create,
			Replace:    opts.Replace,
			DryRun:     &dryRun,
			EncryptKey: key,
			MimeType:   dump.MimeType,
		})
		waitErr := dump.Wait()
		if upErr != nil {
			return upErr
		}
		if waitErr != nil {
			return waitErr
		}
		if opts.JSON {
			return r.printJSON(uploaded)
		}
		return nil
	}

	uploaded, err := client.UploadFiles(ctx, []string{dump.FilePath}, drive.UploadFilesOptions{
		FolderName:   opts.Folder,
		Create:       opts.Create,
		Replace:      opts.Replace,
		DryRun:       &dryRun,
		EncryptKey:   key,
		Compress:     opts.ZipSet,
		CompressName: opts.ZipName,
	})
	if err != nil {
		return err
	}
	if opts.JSON {
		return r.printJSON(uploaded)
	}
	return nil
}
