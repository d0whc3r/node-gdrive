package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestLoadTokenV3NodeFormat(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "token.json")

	expMs := int64(1893456000000) // 2030-01-01T00:00:00Z
	nodeToken := `{"access_token":"ya29.v3","refresh_token":"1//ref","token_type":"Bearer","expiry_date":1893456000000}`
	if err := os.WriteFile(tokenPath, []byte(nodeToken), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}

	tok, err := LoadToken(tokenPath)
	if err != nil {
		t.Fatalf("LoadToken: %v", err)
	}
	if tok.AccessToken != "ya29.v3" || tok.RefreshToken != "1//ref" {
		t.Fatalf("unexpected token fields: %+v", tok)
	}
	if tok.Expiry.UnixMilli() != expMs {
		t.Fatalf("expected expiry %d, got %d", expMs, tok.Expiry.UnixMilli())
	}
}

func TestSaveTokenPreservesRefreshToken(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "nested", "token.json")

	first := &oauth2.Token{
		AccessToken:  "access-1",
		RefreshToken: "refresh-orig",
		TokenType:    "Bearer",
		Expiry:       time.Now().Add(time.Hour).UTC(),
	}
	if err := SaveToken(tokenPath, first); err != nil {
		t.Fatalf("SaveToken first: %v", err)
	}

	// Refreshed token without refresh_token should keep refresh-orig.
	second := &oauth2.Token{
		AccessToken: "access-2",
		TokenType:   "Bearer",
		Expiry:      time.Now().Add(2 * time.Hour).UTC(),
	}
	if err := SaveToken(tokenPath, second); err != nil {
		t.Fatalf("SaveToken second: %v", err)
	}

	loaded, err := LoadToken(tokenPath)
	if err != nil {
		t.Fatalf("LoadToken: %v", err)
	}
	if loaded.AccessToken != "access-2" {
		t.Fatalf("expected access-2, got %q", loaded.AccessToken)
	}
	if loaded.RefreshToken != "refresh-orig" {
		t.Fatalf("expected preserved refresh-orig, got %q", loaded.RefreshToken)
	}

	info, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatalf("stat token: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", perm)
	}
}

func TestLoopbackOAuthFlow(t *testing.T) {
	// Mock OAuth2 token endpoint.
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.Form.Get("code") != "test-code-123" {
			t.Errorf("unexpected code: %q", r.Form.Get("code"))
		}
		if r.Form.Get("code_verifier") == "" {
			t.Errorf("expected PKCE code_verifier")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "mock-access",
			"refresh_token": "mock-refresh",
			"token_type":    "Bearer",
			"expires_in":    3600,
		})
	}))
	defer tokenSrv.Close()

	dir := t.TempDir()
	credsPath := filepath.Join(dir, "credentials.json")
	tokenPath := filepath.Join(dir, "token.json")

	creds := map[string]any{
		"installed": map[string]any{
			"client_id":     "cid",
			"client_secret": "csec",
			"auth_uri":      "https://accounts.google.com/o/oauth2/auth",
			"token_uri":     tokenSrv.URL,
			"redirect_uris": []string{"http://127.0.0.1"},
		},
	}
	rawCreds, _ := json.Marshal(creds)
	if err := os.WriteFile(credsPath, rawCreds, 0o600); err != nil {
		t.Fatalf("write creds: %v", err)
	}

	authenticator := New(Options{
		CredentialsFile: credsPath,
		TokenFile:       tokenPath,
		OnAuthURL: func(authURL string) {
			go func() {
				u, err := url.Parse(authURL)
				if err != nil {
					return
				}
				q := u.Query()
				redirectURI := q.Get("redirect_uri")
				state := q.Get("state")
				if !strings.HasPrefix(redirectURI, "http://127.0.0.1:") {
					return
				}
				cbURL := redirectURI + "?code=test-code-123&state=" + url.QueryEscape(state)
				resp, err := http.Get(cbURL)
				if err == nil {
					_ = resp.Body.Close()
				}
			}()
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := authenticator.HTTPClient(ctx)
	if err != nil {
		t.Fatalf("HTTPClient failed: %v", err)
	}
	if client == nil {
		t.Fatal("expected non-nil http client")
	}

	tok, err := LoadToken(tokenPath)
	if err != nil {
		t.Fatalf("LoadToken after OAuth: %v", err)
	}
	if tok.AccessToken != "mock-access" || tok.RefreshToken != "mock-refresh" {
		t.Fatalf("unexpected persisted token: %+v", tok)
	}
}

func TestMissingCredentialsReturnsError(t *testing.T) {
	dir := t.TempDir()
	authenticator := New(Options{
		CredentialsFile: filepath.Join(dir, "missing.json"),
		TokenFile:       filepath.Join(dir, "token.json"),
	})
	if _, err := authenticator.HTTPClient(context.Background()); err == nil {
		t.Fatal("expected error when credentials file is missing")
	}
}
