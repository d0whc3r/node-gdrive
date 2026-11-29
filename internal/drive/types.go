package drive

import (
	"net/http"

	"github.com/d0whc3r/node-gdrive/internal/auth"
	"github.com/d0whc3r/node-gdrive/internal/retry"
	drivev3 "google.golang.org/api/drive/v3"
)

// MIMEFolder is the Google Drive MIME type for folders.
const MIMEFolder = "application/vnd.google-apps.folder"

// DefaultFields matches node-gdrive v3 default Drive file fields.
var DefaultFields = []string{
	"createdTime",
	"id",
	"md5Checksum",
	"mimeType",
	"name",
	"parents",
	"trashed",
}

// AllFileTypes lists all valid Google Drive v3 file fields supported by ListFiles.
var AllFileTypes = []string{
	"appProperties",
	"capabilities",
	"contentHints",
	"createdTime",
	"description",
	"explicitlyTrashed",
	"fileExtension",
	"folderColorRgb",
	"fullFileExtension",
	"hasAugmentedPermissions",
	"hasThumbnail",
	"headRevisionId",
	"iconLink",
	"id",
	"imageMediaMetadata",
	"isAppAuthorized",
	"lastModifyingUser",
	"md5Checksum",
	"mimeType",
	"modifiedByMe",
	"modifiedByMeTime",
	"modifiedTime",
	"name",
	"originalFilename",
	"ownedByMe",
	"owners",
	"parents",
	"properties",
	"quotaBytesUsed",
	"shared",
	"sharedWithMeTime",
	"sharingUser",
	"size",
	"spaces",
	"starred",
	"teamDriveId",
	"thumbnailLink",
	"thumbnailVersion",
	"trashed",
	"trashedTime",
	"trashingUser",
	"version",
	"videoMediaMetadata",
	"viewedByMe",
	"viewedByMeTime",
	"viewersCanCopyContent",
	"webContentLink",
	"webViewLink",
	"writersCanShare",
}

var validFields = func() map[string]struct{} {
	m := make(map[string]struct{}, len(AllFileTypes))
	for _, f := range AllFileTypes {
		m[f] = struct{}{}
	}
	return m
}()

// FileMeta represents a Google Drive file enriched with convenience booleans matching v3 JSON output.
type FileMeta struct {
	ID            string   `json:"id,omitempty"`
	Name          string   `json:"name,omitempty"`
	MimeType      string   `json:"mimeType,omitempty"`
	CreatedTime   string   `json:"createdTime,omitempty"`
	ModifiedTime  string   `json:"modifiedTime,omitempty"`
	MD5Checksum   string   `json:"md5Checksum,omitempty"`
	Parents       []string `json:"parents,omitempty"`
	Size          int64    `json:"size,omitempty"`
	Trashed       bool     `json:"trashed,omitempty"`
	FileExtension string   `json:"fileExtension,omitempty"`
	IconLink      string   `json:"iconLink,omitempty"`
	WebViewLink   string   `json:"webViewLink,omitempty"`
	IsDeleted     bool     `json:"isDeleted"`
	IsFolder      bool     `json:"isFolder"`
	ParentFolder  string   `json:"parentFolder,omitempty"`
}

func toFileMeta(f *drivev3.File) FileMeta {
	if f == nil {
		return FileMeta{}
	}
	return FileMeta{
		ID:            f.Id,
		Name:          f.Name,
		MimeType:      f.MimeType,
		CreatedTime:   f.CreatedTime,
		ModifiedTime:  f.ModifiedTime,
		MD5Checksum:   f.Md5Checksum,
		Parents:       f.Parents,
		Size:          f.Size,
		Trashed:       f.Trashed,
		FileExtension: f.FileExtension,
		IconLink:      f.IconLink,
		WebViewLink:   f.WebViewLink,
		IsDeleted:     f.Trashed,
		IsFolder:      f.MimeType == MIMEFolder,
	}
}

// UploadProgressEvent reports upload progress for a single file.
type UploadProgressEvent struct {
	FileName   string
	BytesRead  int64
	TotalBytes int64
	Percentage float64
}

// Config configures a Google Drive Client.
type Config struct {
	CredentialsFile    string
	TokenFile          string
	ServiceAccountFile string
	UseADC             bool
	Scopes             []string
	SharedDriveID      string
	DryRun             bool
	Concurrency        int
	CompressionLevel   int
	OnProgress         func(UploadProgressEvent)
	Retry              retry.Options
	Logger             auth.Logger
	Tag                string

	// Optional overrides for testing.
	HTTPClient *http.Client
	Endpoint   string
	Service    *drivev3.Service
}

// ListOptions configures ListFiles.
type ListOptions struct {
	AllFields bool
	Fields    []string
	PageSize  int64
	Query     string
}

// UploadOptions configures single-file uploads.
type UploadOptions struct {
	FolderName string
	Create     bool
	Replace    bool
	DryRun     *bool
	EncryptKey string
	MimeType   string
	OnProgress func(UploadProgressEvent)
}

// UploadFilesOptions configures multi-file/directory/glob uploads.
type UploadFilesOptions struct {
	FolderName       string
	Create           bool
	Replace          bool
	DryRun           *bool
	EncryptKey       string
	Compress         bool
	CompressName     string
	CompressionLevel int
	Exclude          []string
	FollowSymlinks   bool
	Concurrency      int
	OnProgress       func(UploadProgressEvent)
}

// CleanOlderOptions configures CleanOlder.
type CleanOlderOptions struct {
	FolderName  string
	DryRun      *bool
	KeepLast    int
	Concurrency int
}

// DownloadOptions configures DownloadFile.
type DownloadOptions struct {
	DecryptKey string
	FolderName string
}
