// Package config loads runtime configuration and defaults from environment variables.
package config

import (
	"github.com/caarlos0/env/v11"
)

// Default configuration paths and log prefix tag.
const (
	DefaultTokenFile       = "./secrets/token.json"
	DefaultCredentialsFile = "./secrets/credentials.json"
	DefaultTag             = "[node-gdrive]"
)

// Config holds runtime paths and environment-derived defaults.
type Config struct {
	TokenFile           string `env:"TOKEN_FILE" envDefault:"./secrets/token.json"`
	CredentialsFile     string `env:"CREDENTIALS_FILE" envDefault:"./secrets/credentials.json"`
	ServiceAccountFile  string `env:"SERVICE_ACCOUNT_FILE"`
	GoogleAppCreds      string `env:"GOOGLE_APPLICATION_CREDENTIALS"`
	BackupEncryptionKey string `env:"BACKUP_ENCRYPTION_KEY"`
	Tag                 string
}

// FromEnv loads configuration from environment variables with standard defaults.
func FromEnv() Config {
	var cfg Config
	_ = env.Parse(&cfg)
	if cfg.TokenFile == "" {
		cfg.TokenFile = DefaultTokenFile
	}
	if cfg.CredentialsFile == "" {
		cfg.CredentialsFile = DefaultCredentialsFile
	}
	if cfg.ServiceAccountFile == "" {
		cfg.ServiceAccountFile = cfg.GoogleAppCreds
	}
	cfg.Tag = DefaultTag
	return cfg
}
