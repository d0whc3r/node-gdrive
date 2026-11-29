package config

import "os"

const (
	DefaultTokenFile       = "./secrets/token.json"
	DefaultCredentialsFile = "./secrets/credentials.json"
	DefaultTag             = "[node-gdrive]"
)

// Config holds runtime paths and environment-derived defaults.
type Config struct {
	TokenFile           string
	CredentialsFile     string
	ServiceAccountFile  string
	BackupEncryptionKey string
	Tag                 string
}

// FromEnv loads configuration from environment variables with standard defaults.
func FromEnv() Config {
	tokenFile := os.Getenv("TOKEN_FILE")
	if tokenFile == "" {
		tokenFile = DefaultTokenFile
	}

	credentialsFile := os.Getenv("CREDENTIALS_FILE")
	if credentialsFile == "" {
		credentialsFile = DefaultCredentialsFile
	}

	serviceAccountFile := os.Getenv("SERVICE_ACCOUNT_FILE")
	if serviceAccountFile == "" {
		serviceAccountFile = os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")
	}

	return Config{
		TokenFile:           tokenFile,
		CredentialsFile:     credentialsFile,
		ServiceAccountFile:  serviceAccountFile,
		BackupEncryptionKey: os.Getenv("BACKUP_ENCRYPTION_KEY"),
		Tag:                 DefaultTag,
	}
}
