// Package drive provides the Google Drive v3 client, file expansion, ZIP compression, and retention pruning.
package drive

import (
	"context"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/d0whc3r/node-gdrive/internal/auth"
	"github.com/d0whc3r/node-gdrive/internal/config"
	"github.com/d0whc3r/node-gdrive/internal/crypto"
	"github.com/d0whc3r/node-gdrive/internal/retry"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
	drivev3 "google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
)

// Client wraps Google Drive v3 operations with retry, encryption, compression, and Shared Drive support.
type Client struct {
	cfg     Config
	tag     string
	auth    *auth.Authenticator
	initMu  sync.Mutex
	service *drivev3.Service
	sf      singleflight.Group
}

// New creates a new Google Drive client.
func New(cfg Config) *Client {
	env := config.FromEnv()
	if cfg.Tag == "" {
		cfg.Tag = env.Tag
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 4
	}
	if cfg.CompressionLevel == 0 {
		cfg.CompressionLevel = 6
	}

	c := &Client{
		cfg:     cfg,
		tag:     cfg.Tag,
		service: cfg.Service,
	}
	if cfg.Service == nil && cfg.HTTPClient == nil {
		c.auth = auth.New(auth.Options{
			CredentialsFile:    cfg.CredentialsFile,
			TokenFile:          cfg.TokenFile,
			ServiceAccountFile: cfg.ServiceAccountFile,
			UseADC:             cfg.UseADC,
			Scopes:             cfg.Scopes,
			Tag:                cfg.Tag,
			Logger:             cfg.Logger,
		})
	}
	return c
}

func (c *Client) logInfo(format string, args ...any) {
	if c.cfg.Logger != nil {
		c.cfg.Logger.Info(format, args...)
	}
}

func (c *Client) logWarn(format string, args ...any) {
	if c.cfg.Logger != nil {
		c.cfg.Logger.Warn(format, args...)
	}
}

func (c *Client) logError(format string, args ...any) {
	if c.cfg.Logger != nil {
		c.cfg.Logger.Error(format, args...)
	}
}

func (c *Client) ensureService(ctx context.Context) (*drivev3.Service, error) {
	c.initMu.Lock()
	defer c.initMu.Unlock()

	if c.service != nil {
		return c.service, nil
	}

	httpClient := c.cfg.HTTPClient
	if httpClient == nil {
		var err error
		httpClient, err = c.auth.HTTPClient(ctx)
		if err != nil {
			return nil, err
		}
	}

	opts := []option.ClientOption{option.WithHTTPClient(httpClient)}
	if c.cfg.Endpoint != "" {
		opts = append(opts, option.WithEndpoint(c.cfg.Endpoint))
	}

	svc, err := drivev3.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("%s failed to initialize Drive service: %w", c.tag, err)
	}
	c.service = svc
	return c.service, nil
}

func (c *Client) rootParentID() string {
	if c.cfg.SharedDriveID != "" {
		return c.cfg.SharedDriveID
	}
	return "root"
}

func (c *Client) resolveDryRun(override *bool) bool {
	if override != nil {
		return *override
	}
	return c.cfg.DryRun
}

// ListFiles lists all matching files across all pages.
func (c *Client) ListFiles(ctx context.Context, opts ListOptions) ([]FileMeta, error) {
	svc, err := c.ensureService(ctx)
	if err != nil {
		return nil, err
	}

	var selectedFields []string
	switch {
	case opts.AllFields:
		selectedFields = AllFileTypes
	case len(opts.Fields) > 0:
		for _, f := range opts.Fields {
			if _, ok := validFields[f]; !ok {
				return nil, fmt.Errorf("%s Invalid Drive file field: %q", c.tag, f)
			}
		}
		selectedFields = opts.Fields
	default:
		selectedFields = DefaultFields
	}

	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = 1000
	}

	fieldsParam := googleapi.Field(fmt.Sprintf("kind, nextPageToken, incompleteSearch, files(%s)", strings.Join(selectedFields, ", ")))

	var all []FileMeta
	pageToken := ""
	for {
		token := pageToken
		res, err := retry.Do(ctx, c.cfg.Retry, func(ctx context.Context) (*drivev3.FileList, error) {
			call := svc.Files.List().
				Context(ctx).
				PageSize(pageSize).
				Fields(fieldsParam)
			if opts.Query != "" {
				call = call.Q(opts.Query)
			}
			if token != "" {
				call = call.PageToken(token)
			}
			if c.cfg.SharedDriveID != "" {
				call = call.
					SupportsAllDrives(true).
					IncludeItemsFromAllDrives(true).
					Corpora("drive").
					DriveId(c.cfg.SharedDriveID)
			}
			return call.Do()
		})
		if err != nil {
			c.logError("%s The API returned an error: %v", c.tag, err)
			return nil, err
		}
		for _, f := range res.Files {
			all = append(all, toFileMeta(f))
		}
		if res.NextPageToken == "" {
			break
		}
		pageToken = res.NextPageToken
	}

	return all, nil
}

// GetFile fetches metadata for a single file by ID.
func (c *Client) GetFile(ctx context.Context, fileID string) (FileMeta, error) {
	svc, err := c.ensureService(ctx)
	if err != nil {
		return FileMeta{}, err
	}
	if fileID == "" {
		return FileMeta{}, fmt.Errorf("%s File id not found", c.tag)
	}

	f, err := retry.Do(ctx, c.cfg.Retry, func(ctx context.Context) (*drivev3.File, error) {
		call := svc.Files.Get(fileID).Context(ctx)
		if c.cfg.SharedDriveID != "" {
			call = call.SupportsAllDrives(true)
		}
		return call.Do()
	})
	if err != nil {
		c.logError("%s The API returned an error: %v", c.tag, err)
		return FileMeta{}, err
	}
	return toFileMeta(f), nil
}

// EmptyTrash permanently deletes all trashed files.
func (c *Client) EmptyTrash(ctx context.Context) error {
	svc, err := c.ensureService(ctx)
	if err != nil {
		return err
	}
	_, err = retry.Do(ctx, c.cfg.Retry, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, svc.Files.EmptyTrash().Context(ctx).Do()
	})
	return err
}

// DeleteFile permanently deletes a file or folder by metadata.
func (c *Client) DeleteFile(ctx context.Context, file FileMeta) error {
	svc, err := c.ensureService(ctx)
	if err != nil {
		return err
	}
	if file.ID == "" {
		return nil
	}

	_, err = retry.Do(ctx, c.cfg.Retry, func(ctx context.Context) (struct{}, error) {
		call := svc.Files.Delete(file.ID).Context(ctx)
		if c.cfg.SharedDriveID != "" {
			call = call.SupportsAllDrives(true)
		}
		return struct{}{}, call.Do()
	})
	if err != nil {
		c.logError("%s The API returned an error: %v", c.tag, err)
		return err
	}
	if file.Name != "" {
		kind := "file"
		if file.IsFolder {
			kind = "folder"
		}
		c.logWarn("%s Deleted %s: %s", c.tag, kind, file.Name)
	}
	return nil
}

// DownloadFile downloads a file by ID or name and optionally decrypts it.
func (c *Client) DownloadFile(ctx context.Context, fileIDOrName, destPath string, opts DownloadOptions) (string, error) {
	svc, err := c.ensureService(ctx)
	if err != nil {
		return "", err
	}
	if fileIDOrName == "" {
		return "", fmt.Errorf("%s File id or name is required for download", c.tag)
	}

	resolvedID, err := c.resolveDownloadFileID(ctx, svc, fileIDOrName, opts.FolderName)
	if err != nil {
		return "", err
	}

	absDest, err := filepath.Abs(destPath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(absDest), 0o755); err != nil {
		return "", err
	}

	var tempDir string
	downloadTarget := destPath
	fileMode := os.FileMode(0o644)
	if opts.DecryptKey != "" {
		tempDir, err = CreatePrivateTempDir("node-gdrive-")
		if err != nil {
			return "", err
		}
		defer func() { _ = os.RemoveAll(tempDir) }()
		downloadTarget = filepath.Join(tempDir, "download.enc")
		fileMode = 0o600
	}

	_, err = retry.Do(ctx, c.cfg.Retry, func(ctx context.Context) (struct{}, error) {
		call := svc.Files.Get(resolvedID).Context(ctx)
		if c.cfg.SharedDriveID != "" {
			call = call.SupportsAllDrives(true)
		}
		resp, err := call.Download()
		if err != nil {
			return struct{}{}, err
		}
		defer func() { _ = resp.Body.Close() }()

		out, err := os.OpenFile(downloadTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fileMode)
		if err != nil {
			return struct{}{}, err
		}
		if _, copyErr := io.Copy(out, resp.Body); copyErr != nil {
			_ = out.Close()
			return struct{}{}, copyErr
		}
		return struct{}{}, out.Close()
	})
	if err != nil {
		if opts.DecryptKey == "" {
			_ = os.Remove(destPath)
		}
		c.logError("%s The API returned an error: %v", c.tag, err)
		return "", err
	}

	if opts.DecryptKey != "" {
		if _, err := crypto.DecryptFile(downloadTarget, destPath, opts.DecryptKey); err != nil {
			return "", err
		}
	}

	return destPath, nil
}

func (c *Client) resolveDownloadFileID(ctx context.Context, svc *drivev3.Service, fileIDOrName, folderName string) (string, error) {
	if folderName != "" {
		folderID, err := c.findFolderID(ctx, folderName, false)
		if err != nil {
			return "", err
		}
		found, err := c.findFile(ctx, fileIDOrName, folderID)
		if err != nil {
			return "", err
		}
		if found == nil || found.ID == "" {
			return "", fmt.Errorf("%s File %q not found in folder %q", c.tag, fileIDOrName, folderName)
		}
		return found.ID, nil
	}

	meta, err := retry.Do(ctx, c.cfg.Retry, func(ctx context.Context) (*drivev3.File, error) {
		call := svc.Files.Get(fileIDOrName).Context(ctx).Fields("id, name, mimeType")
		if c.cfg.SharedDriveID != "" {
			call = call.SupportsAllDrives(true)
		}
		return call.Do()
	})
	if err == nil && meta != nil && meta.Id != "" {
		return meta.Id, nil
	}

	found, findErr := c.findFile(ctx, fileIDOrName, "")
	if findErr != nil {
		return "", findErr
	}
	if found == nil || found.ID == "" {
		return "", fmt.Errorf("%s File %q not found", c.tag, fileIDOrName)
	}
	return found.ID, nil
}

// UploadFile uploads a single local file to Google Drive.
func (c *Client) UploadFile(ctx context.Context, filePath string, opts UploadOptions) (FileMeta, error) {
	svc, err := c.ensureService(ctx)
	if err != nil {
		return FileMeta{}, err
	}

	dryRun := c.resolveDryRun(opts.DryRun)
	onProgress := opts.OnProgress
	if onProgress == nil {
		onProgress = c.cfg.OnProgress
	}

	originalName := filepath.Base(filePath)
	uploadName := originalName
	if opts.EncryptKey != "" && !strings.HasSuffix(uploadName, ".enc") {
		uploadName += ".enc"
	}

	mimeType := opts.MimeType
	if opts.EncryptKey != "" {
		mimeType = "application/octet-stream"
	} else if mimeType == "" {
		if ext := filepath.Ext(originalName); ext != "" {
			mimeType = mime.TypeByExtension(ext)
		}
	}

	reqBody := &drivev3.File{
		Name:     uploadName,
		MimeType: mimeType,
	}

	folderID, err := c.getUploadFolderID(ctx, opts.FolderName, opts.Create, reqBody, dryRun)
	if err != nil {
		return FileMeta{}, err
	}

	if dryRun {
		destDesc := ""
		if opts.FolderName != "" {
			destDesc = fmt.Sprintf(" to %q", opts.FolderName)
		}
		c.logInfo("%s [dry-run] Would upload %q%s", c.tag, uploadName, destDesc)
		return toFileMeta(reqBody), nil
	}

	if err := c.replaceExistingFile(ctx, opts.Replace, uploadName, folderID); err != nil {
		return FileMeta{}, err
	}

	fileToUpload := filePath
	if opts.EncryptKey != "" {
		tempDir, err := CreatePrivateTempDir("node-gdrive-")
		if err != nil {
			return FileMeta{}, err
		}
		defer func() { _ = os.RemoveAll(tempDir) }()
		fileToUpload = filepath.Join(tempDir, uploadName)
		if _, err := crypto.EncryptFile(filePath, fileToUpload, opts.EncryptKey); err != nil {
			return FileMeta{}, err
		}
	}

	stat, err := os.Stat(fileToUpload)
	if err != nil {
		return FileMeta{}, err
	}
	fileSize := stat.Size()

	fieldsParam := googleapi.Field("kind, " + strings.Join(DefaultFields, ", "))

	created, err := retry.Do(ctx, c.cfg.Retry, func(ctx context.Context) (*drivev3.File, error) {
		f, openErr := os.Open(fileToUpload)
		if openErr != nil {
			return nil, openErr
		}
		defer func() { _ = f.Close() }()

		call := svc.Files.Create(reqBody).
			Context(ctx).
			Media(f).
			Fields(fieldsParam).
			ProgressUpdater(func(current, total int64) {
				tot := total
				if tot <= 0 {
					tot = fileSize
				}
				pct := 100.0
				if tot > 0 {
					pct = float64(current) / float64(tot) * 100
					if pct > 100 {
						pct = 100
					}
				}
				if onProgress != nil {
					onProgress(UploadProgressEvent{
						FileName:   uploadName,
						BytesRead:  current,
						TotalBytes: tot,
						Percentage: pct,
					})
				}
				if pct >= 100 {
					c.logWarn("%s Upload %s: 100%% complete", c.tag, uploadName)
				}
			})
		if c.cfg.SharedDriveID != "" {
			call = call.SupportsAllDrives(true)
		}
		return call.Do()
	})
	if err != nil {
		c.logError("%s The API returned an error: %v", c.tag, err)
		return FileMeta{}, err
	}

	return toFileMeta(created), nil
}

// UploadStream reads from r into a private temporary file (supporting retries and encryption) and uploads it.
func (c *Client) UploadStream(ctx context.Context, r io.Reader, fileName string, opts UploadOptions) (FileMeta, error) {
	safeName, err := SanitizeFilename(fileName, c.tag)
	if err != nil {
		return FileMeta{}, err
	}

	if c.resolveDryRun(opts.DryRun) {
		uploadName := safeName
		if opts.EncryptKey != "" && !strings.HasSuffix(uploadName, ".enc") {
			uploadName += ".enc"
		}
		destDesc := ""
		if opts.FolderName != "" {
			destDesc = fmt.Sprintf(" to %q", opts.FolderName)
		}
		c.logInfo("%s [dry-run] Would upload %q%s", c.tag, uploadName, destDesc)
		return FileMeta{Name: uploadName, MimeType: opts.MimeType}, nil
	}

	tempDir, err := CreatePrivateTempDir("node-gdrive-")
	if err != nil {
		return FileMeta{}, err
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	tempFile := filepath.Join(tempDir, safeName)
	f, err := os.OpenFile(tempFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return FileMeta{}, err
	}
	if _, copyErr := io.Copy(f, r); copyErr != nil {
		_ = f.Close()
		return FileMeta{}, copyErr
	}
	if err := f.Close(); err != nil {
		return FileMeta{}, err
	}

	return c.UploadFile(ctx, tempFile, opts)
}

// UploadFiles expands files/directories/globs, optionally zips them, and uploads with bounded concurrency.
func (c *Client) UploadFiles(ctx context.Context, inputs []string, opts UploadFilesOptions) (map[string]FileMeta, error) {
	if _, err := c.ensureService(ctx); err != nil {
		return nil, err
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = c.cfg.Concurrency
	}
	compLevel := opts.CompressionLevel
	if compLevel == 0 {
		compLevel = c.cfg.CompressionLevel
	}

	resolvedFiles, err := ExpandFileInputs(inputs, opts.Exclude, opts.FollowSymlinks, c.logWarn, c.tag)
	if err != nil {
		return nil, err
	}
	if len(resolvedFiles) == 0 {
		return map[string]FileMeta{}, nil
	}

	filesToUpload := resolvedFiles
	if opts.Compress {
		zipName := opts.CompressName
		if zipName == "" {
			zipName = fmt.Sprintf("zipped_%s.zip", time.Now().Format("2006-01-02.150405"))
		}
		zipPath, tempDir, err := CompressFiles(resolvedFiles, zipName, compLevel, opts.FollowSymlinks, c.logWarn, c.tag)
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(tempDir) }()
		filesToUpload = []string{zipPath}
	}

	dryRun := c.resolveDryRun(opts.DryRun)
	if opts.FolderName != "" && len(filesToUpload) > 0 && !dryRun {
		if _, err := c.findFolderID(ctx, opts.FolderName, opts.Create); err != nil {
			return nil, err
		}
	}

	result := make(map[string]FileMeta, len(filesToUpload))
	var mu sync.Mutex

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)

	for _, file := range filesToUpload {
		file := file
		g.Go(func() error {
			uploaded, err := c.UploadFile(gctx, file, UploadOptions{
				FolderName: opts.FolderName,
				Create:     opts.Create,
				Replace:    opts.Replace,
				DryRun:     opts.DryRun,
				EncryptKey: opts.EncryptKey,
				OnProgress: opts.OnProgress,
			})
			if err != nil {
				return err
			}
			key := uploaded.Name
			if key == "" {
				key = filepath.Base(file)
			}
			mu.Lock()
			result[key] = uploaded
			mu.Unlock()
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}
	return result, nil
}

// CleanOlder deletes files older than timeSpace, optionally scoped to a folder and preserving KeepLast newest files.
func (c *Client) CleanOlder(ctx context.Context, timeSpace string, opts CleanOlderOptions) ([]FileMeta, error) {
	amount, unit, err := ParseTimeSpace(timeSpace, c.tag)
	if err != nil {
		return nil, err
	}
	if _, err := c.ensureService(ctx); err != nil {
		return nil, err
	}

	var folderID string
	if opts.FolderName != "" {
		folderID, err = c.findFolderID(ctx, opts.FolderName, false)
		if err != nil {
			return nil, err
		}
	}

	dryRun := c.resolveDryRun(opts.DryRun)
	keepLast := opts.KeepLast
	if keepLast < 0 {
		keepLast = 0
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = c.cfg.Concurrency
	}

	cutoff := SubtractTimeSpace(time.Now().UTC(), amount, unit)

	queryParts := []string{
		fmt.Sprintf("mimeType != '%s'", MIMEFolder),
		"trashed = false",
	}
	if folderID != "" {
		queryParts = append(queryParts, fmt.Sprintf("'%s' in parents", EscapeDriveQuery(folderID)))
	}
	if keepLast == 0 {
		queryParts = append(queryParts, fmt.Sprintf("createdTime <= '%s'", cutoff.Format(time.RFC3339)))
	}

	files, err := c.ListFiles(ctx, ListOptions{
		PageSize: 1000,
		Query:    strings.Join(queryParts, " and "),
	})
	if err != nil {
		return nil, err
	}

	var candidates []FileMeta
	for _, f := range files {
		if f.IsDeleted || f.IsFolder {
			continue
		}
		if folderID != "" && !containsString(f.Parents, folderID) {
			continue
		}
		candidates = append(candidates, f)
	}

	sort.Slice(candidates, func(i, j int) bool {
		ti, _ := time.Parse(time.RFC3339Nano, candidates[i].CreatedTime)
		tj, _ := time.Parse(time.RFC3339Nano, candidates[j].CreatedTime)
		return ti.After(tj)
	})

	eligible := candidates
	if keepLast > 0 {
		if keepLast >= len(candidates) {
			eligible = nil
		} else {
			eligible = candidates[keepLast:]
		}
	}

	var toDelete []FileMeta
	for _, f := range eligible {
		if f.CreatedTime == "" {
			continue
		}
		ct, parseErr := time.Parse(time.RFC3339Nano, f.CreatedTime)
		if parseErr != nil {
			continue
		}
		if !ct.After(cutoff) {
			toDelete = append(toDelete, f)
		}
	}

	if dryRun {
		for _, f := range toDelete {
			name := f.Name
			if name == "" {
				name = f.ID
			}
			if name == "" {
				name = "unknown"
			}
			c.logInfo("%s [dry-run] Would delete file: %s", c.tag, name)
		}
		return toDelete, nil
	}

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	for _, f := range toDelete {
		f := f
		g.Go(func() error {
			return c.DeleteFile(gctx, f)
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}

	return toDelete, nil
}

func (c *Client) getUploadFolderID(ctx context.Context, folderName string, create bool, reqBody *drivev3.File, dryRun bool) (string, error) {
	if folderName != "" {
		folderID, err := c.findFolderID(ctx, folderName, create && !dryRun)
		if err != nil {
			return "", err
		}
		reqBody.Parents = []string{folderID}
		return folderID, nil
	}
	if c.cfg.SharedDriveID != "" {
		reqBody.Parents = []string{c.cfg.SharedDriveID}
	}
	return "", nil
}

func (c *Client) replaceExistingFile(ctx context.Context, replace bool, name, folderID string) error {
	existing, err := c.findFile(ctx, name, folderID)
	if err != nil {
		return err
	}
	if existing == nil {
		return nil
	}
	if !replace {
		return fmt.Errorf("%s File %q already exists and will not be replaced", c.tag, name)
	}
	c.logWarn("%s File %q already exists and will be deleted before upload", c.tag, name)
	return c.DeleteFile(ctx, *existing)
}

func (c *Client) findFolderID(ctx context.Context, folderPath string, create bool) (string, error) {
	key := fmt.Sprintf("%s::%t", folderPath, create)
	v, err, _ := c.sf.Do(key, func() (any, error) {
		return c.resolveFolderID(ctx, folderPath, create)
	})
	if err != nil {
		return "", err
	}
	return v.(string), nil
}

func (c *Client) resolveFolderID(ctx context.Context, folderPath string, create bool) (string, error) {
	rawSegments := strings.Split(folderPath, "/")
	var segments []string
	for _, s := range rawSegments {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			segments = append(segments, trimmed)
		}
	}
	if len(segments) == 0 {
		return "", fmt.Errorf("%s Invalid folder path %q", c.tag, folderPath)
	}

	parentID := c.rootParentID()
	for _, seg := range segments {
		q := strings.Join([]string{
			fmt.Sprintf("name = '%s'", EscapeDriveQuery(seg)),
			fmt.Sprintf("mimeType = '%s'", MIMEFolder),
			"trashed = false",
			fmt.Sprintf("'%s' in parents", EscapeDriveQuery(parentID)),
		}, " and ")

		matches, err := c.ListFiles(ctx, ListOptions{PageSize: 100, Query: q})
		if err != nil {
			return "", err
		}

		var existingID string
		for _, f := range matches {
			if f.IsFolder && !f.IsDeleted && f.Name == seg && f.ID != "" {
				existingID = f.ID
				break
			}
		}

		if existingID != "" {
			parentID = existingID
			continue
		}
		if !create {
			return "", fmt.Errorf("%s Folder %q does not exist and will not be created", c.tag, folderPath)
		}

		created, err := c.createFolder(ctx, seg, parentID)
		if err != nil {
			return "", err
		}
		if created.Id == "" {
			return "", fmt.Errorf("%s Failed to create folder %q", c.tag, seg)
		}
		parentID = created.Id
	}

	return parentID, nil
}

func (c *Client) createFolder(ctx context.Context, name, parentID string) (*drivev3.File, error) {
	svc, err := c.ensureService(ctx)
	if err != nil {
		return nil, err
	}
	reqBody := &drivev3.File{
		Name:     name,
		MimeType: MIMEFolder,
	}
	if parentID != "" && parentID != "root" {
		reqBody.Parents = []string{parentID}
	}
	created, err := retry.Do(ctx, c.cfg.Retry, func(ctx context.Context) (*drivev3.File, error) {
		call := svc.Files.Create(reqBody).Context(ctx).Fields("id")
		if c.cfg.SharedDriveID != "" {
			call = call.SupportsAllDrives(true)
		}
		return call.Do()
	})
	if err != nil {
		c.logError("%s The API returned an error: %v", c.tag, err)
		return nil, err
	}
	if created.Id != "" {
		c.logWarn("%s Created folder %q with id: %q", c.tag, name, created.Id)
	}
	return created, nil
}

func (c *Client) findFile(ctx context.Context, fileName, folderID string) (*FileMeta, error) {
	parentID := folderID
	if parentID == "" {
		parentID = c.rootParentID()
	}
	q := strings.Join([]string{
		fmt.Sprintf("name = '%s'", EscapeDriveQuery(fileName)),
		fmt.Sprintf("mimeType != '%s'", MIMEFolder),
		"trashed = false",
		fmt.Sprintf("'%s' in parents", EscapeDriveQuery(parentID)),
	}, " and ")

	matches, err := c.ListFiles(ctx, ListOptions{PageSize: 100, Query: q})
	if err != nil {
		return nil, err
	}
	for i := range matches {
		f := &matches[i]
		if !f.IsFolder && !f.IsDeleted && f.Name == fileName && (folderID == "" || containsString(f.Parents, folderID)) {
			return f, nil
		}
	}
	return nil, nil
}

func containsString(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}
