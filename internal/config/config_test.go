package config

import "testing"

func TestFromEnvDefaults(t *testing.T) {
	t.Setenv("TOKEN_FILE", "")
	t.Setenv("CREDENTIALS_FILE", "")
	t.Setenv("SERVICE_ACCOUNT_FILE", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("BACKUP_ENCRYPTION_KEY", "")

	cfg := FromEnv()
	if cfg.TokenFile != DefaultTokenFile {
		t.Fatalf("expected TokenFile %q, got %q", DefaultTokenFile, cfg.TokenFile)
	}
	if cfg.CredentialsFile != DefaultCredentialsFile {
		t.Fatalf("expected CredentialsFile %q, got %q", DefaultCredentialsFile, cfg.CredentialsFile)
	}
	if cfg.ServiceAccountFile != "" {
		t.Fatalf("expected empty ServiceAccountFile, got %q", cfg.ServiceAccountFile)
	}
	if cfg.BackupEncryptionKey != "" {
		t.Fatalf("expected empty BackupEncryptionKey, got %q", cfg.BackupEncryptionKey)
	}
	if cfg.Tag != DefaultTag {
		t.Fatalf("expected Tag %q, got %q", DefaultTag, cfg.Tag)
	}
}

func TestFromEnvOverrides(t *testing.T) {
	t.Setenv("TOKEN_FILE", "/custom/token.json")
	t.Setenv("CREDENTIALS_FILE", "/custom/creds.json")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/gac/sa.json")
	t.Setenv("SERVICE_ACCOUNT_FILE", "")
	t.Setenv("BACKUP_ENCRYPTION_KEY", "s3cr3t")

	cfg := FromEnv()
	if cfg.TokenFile != "/custom/token.json" {
		t.Fatalf("unexpected TokenFile: %q", cfg.TokenFile)
	}
	if cfg.CredentialsFile != "/custom/creds.json" {
		t.Fatalf("unexpected CredentialsFile: %q", cfg.CredentialsFile)
	}
	if cfg.ServiceAccountFile != "/gac/sa.json" {
		t.Fatalf("unexpected ServiceAccountFile: %q", cfg.ServiceAccountFile)
	}
	if cfg.BackupEncryptionKey != "s3cr3t" {
		t.Fatalf("unexpected BackupEncryptionKey: %q", cfg.BackupEncryptionKey)
	}

	t.Setenv("SERVICE_ACCOUNT_FILE", "/explicit/sa.json")
	cfg = FromEnv()
	if cfg.ServiceAccountFile != "/explicit/sa.json" {
		t.Fatalf("expected SERVICE_ACCOUNT_FILE to take precedence, got %q", cfg.ServiceAccountFile)
	}
}
