package auth

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

// storedToken supports both Go oauth2.Token JSON (expiry RFC3339) and
// Node.js google-auth-library token.json (expiry_date Unix milliseconds).
type storedToken struct {
	AccessToken  string     `json:"access_token,omitempty"`
	TokenType    string     `json:"token_type,omitempty"`
	RefreshToken string     `json:"refresh_token,omitempty"`
	Scope        string     `json:"scope,omitempty"`
	Expiry       *time.Time `json:"expiry,omitempty"`
	ExpiryDate   *int64     `json:"expiry_date,omitempty"`
}

// LoadToken reads an OAuth2 token from disk, supporting both v3 Node and v4 Go formats.
func LoadToken(path string) (*oauth2.Token, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read token file %q: %w", path, err)
	}
	var st storedToken
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("parse token file %q: %w", path, err)
	}

	tok := &oauth2.Token{
		AccessToken:  st.AccessToken,
		TokenType:    st.TokenType,
		RefreshToken: st.RefreshToken,
	}
	if st.Expiry != nil && !st.Expiry.IsZero() {
		tok.Expiry = *st.Expiry
	} else if st.ExpiryDate != nil && *st.ExpiryDate > 0 {
		tok.Expiry = time.UnixMilli(*st.ExpiryDate).UTC()
	}
	return tok, nil
}

// SaveToken persists an OAuth2 token with 0600 permissions while preserving any existing refresh_token.
func SaveToken(path string, tok *oauth2.Token) error {
	if tok == nil {
		return fmt.Errorf("token is nil")
	}

	refreshToken := tok.RefreshToken
	if refreshToken == "" {
		if existing, err := LoadToken(path); err == nil && existing.RefreshToken != "" {
			refreshToken = existing.RefreshToken
		}
	}

	st := storedToken{
		AccessToken:  tok.AccessToken,
		TokenType:    tok.TokenType,
		RefreshToken: refreshToken,
	}
	if !tok.Expiry.IsZero() {
		exp := tok.Expiry.UTC()
		ms := exp.UnixMilli()
		st.Expiry = &exp
		st.ExpiryDate = &ms
	}

	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal token: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create token directory: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write token file %q: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("chmod token file %q: %w", path, err)
	}
	return nil
}

type persistingTokenSource struct {
	mu        sync.Mutex
	src       oauth2.TokenSource
	tokenFile string
	lastToken *oauth2.Token
	onWarn    func(string)
}

func (p *persistingTokenSource) Token() (*oauth2.Token, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	tok, err := p.src.Token()
	if err != nil {
		return nil, err
	}

	changed := p.lastToken == nil ||
		p.lastToken.AccessToken != tok.AccessToken ||
		!p.lastToken.Expiry.Equal(tok.Expiry)

	if changed {
		if err := SaveToken(p.tokenFile, tok); err != nil && p.onWarn != nil {
			p.onWarn(fmt.Sprintf("Failed to persist refreshed token: %v", err))
		}
		cp := *tok
		p.lastToken = &cp
	}
	return tok, nil
}
