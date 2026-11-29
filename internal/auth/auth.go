// Package auth manages Google Drive authentication via Service Account, ADC, and OAuth2 loopback flows.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/d0whc3r/node-gdrive/internal/config"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	drivev3 "google.golang.org/api/drive/v3"
)

// DefaultScopes matches v3's full Google Drive scope.
var DefaultScopes = []string{drivev3.DriveScope}

// Logger is a minimal logging interface.
type Logger interface {
	Info(format string, args ...any)
	Warn(format string, args ...any)
	Error(format string, args ...any)
}

// Options configures Google authentication.
type Options struct {
	CredentialsFile    string
	TokenFile          string
	ServiceAccountFile string
	UseADC             bool
	Scopes             []string
	Tag                string
	Logger             Logger
	// OnAuthURL is an optional hook invoked with the OAuth2 authorization URL (useful in tests).
	OnAuthURL func(authURL string)
}

// Authenticator creates authenticated HTTP clients for Google Drive API calls.
type Authenticator struct {
	opts Options
}

// New creates an Authenticator with environment fallbacks applied.
func New(opts Options) *Authenticator {
	env := config.FromEnv()
	if opts.TokenFile == "" {
		opts.TokenFile = env.TokenFile
	}
	if opts.CredentialsFile == "" {
		opts.CredentialsFile = env.CredentialsFile
	}
	if opts.ServiceAccountFile == "" {
		opts.ServiceAccountFile = env.ServiceAccountFile
	}
	if len(opts.Scopes) == 0 {
		opts.Scopes = DefaultScopes
	}
	if opts.Tag == "" {
		opts.Tag = env.Tag
	}
	return &Authenticator{opts: opts}
}

// IsServiceAccountOrADC reports whether non-interactive credentials are configured.
func (a *Authenticator) IsServiceAccountOrADC() bool {
	return a.opts.ServiceAccountFile != "" || a.opts.UseADC
}

func (a *Authenticator) logInfo(format string, args ...any) {
	if a.opts.Logger != nil {
		a.opts.Logger.Info(format, args...)
	}
}

func (a *Authenticator) logWarn(format string, args ...any) {
	if a.opts.Logger != nil {
		a.opts.Logger.Warn(format, args...)
	}
}

// HTTPClient returns an authenticated *http.Client, running the interactive OAuth2 loopback flow if needed.
func (a *Authenticator) HTTPClient(ctx context.Context) (*http.Client, error) {
	if a.opts.ServiceAccountFile != "" {
		data, err := os.ReadFile(a.opts.ServiceAccountFile)
		if err != nil {
			return nil, fmt.Errorf("%s service account file not found in %s: %w", a.opts.Tag, a.opts.ServiceAccountFile, err)
		}
		creds, err := google.CredentialsFromJSONWithType(ctx, data, google.ServiceAccount, a.opts.Scopes...)
		if err != nil {
			return nil, fmt.Errorf("%s invalid service account file %s: %w", a.opts.Tag, a.opts.ServiceAccountFile, err)
		}
		return oauth2.NewClient(ctx, creds.TokenSource), nil
	}

	if a.opts.UseADC {
		client, err := google.DefaultClient(ctx, a.opts.Scopes...)
		if err != nil {
			return nil, fmt.Errorf("%s failed to initialize application default credentials: %w", a.opts.Tag, err)
		}
		return client, nil
	}

	credBytes, err := os.ReadFile(a.opts.CredentialsFile)
	if err != nil {
		return nil, fmt.Errorf("%s credentials file not found in %s: %w", a.opts.Tag, a.opts.CredentialsFile, err)
	}
	oauthCfg, err := google.ConfigFromJSON(credBytes, a.opts.Scopes...)
	if err != nil {
		return nil, fmt.Errorf("%s invalid credentials file format in %s: %w", a.opts.Tag, a.opts.CredentialsFile, err)
	}

	var tok *oauth2.Token
	if _, statErr := os.Stat(a.opts.TokenFile); statErr == nil {
		tok, err = LoadToken(a.opts.TokenFile)
		if err != nil {
			return nil, fmt.Errorf("%s %w", a.opts.Tag, err)
		}
	} else {
		tok, err = a.runLoopbackOAuth(ctx, oauthCfg)
		if err != nil {
			return nil, err
		}
	}

	baseTS := oauthCfg.TokenSource(ctx, tok)
	pts := &persistingTokenSource{
		src:       baseTS,
		tokenFile: a.opts.TokenFile,
		lastToken: tok,
		onWarn: func(msg string) {
			a.logWarn("%s %s", a.opts.Tag, msg)
		},
	}
	return oauth2.NewClient(ctx, pts), nil
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (a *Authenticator) runLoopbackOAuth(ctx context.Context, cfg *oauth2.Config) (*oauth2.Token, error) {
	state, err := randomHex(16)
	if err != nil {
		return nil, fmt.Errorf("%s generate oauth state: %w", a.opts.Tag, err)
	}
	verifier := oauth2.GenerateVerifier()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("%s oauth loopback server failed: %w", a.opts.Tag, err)
	}
	defer func() { _ = ln.Close() }()

	redirectURI := fmt.Sprintf("http://%s/oauth2callback", ln.Addr().String())
	flowCfg := *cfg
	flowCfg.RedirectURL = redirectURI

	type callbackResult struct {
		code string
		err  error
	}
	resultCh := make(chan callbackResult, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/oauth2callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if oauthErr := q.Get("error"); oauthErr != "" {
			http.Error(w, "Authorization failed: "+oauthErr, http.StatusBadRequest)
			select {
			case resultCh <- callbackResult{err: fmt.Errorf("%s OAuth authorization error: %s", a.opts.Tag, oauthErr)}:
			default:
			}
			return
		}
		if q.Get("state") != state {
			http.Error(w, "Invalid OAuth state parameter", http.StatusBadRequest)
			select {
			case resultCh <- callbackResult{err: fmt.Errorf("%s OAuth state mismatch", a.opts.Tag)}:
			default:
			}
			return
		}
		code := q.Get("code")
		if code == "" {
			http.Error(w, "Missing authorization code", http.StatusBadRequest)
			select {
			case resultCh <- callbackResult{err: fmt.Errorf("%s Missing OAuth authorization code", a.opts.Tag)}:
			default:
			}
			return
		}

		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Authentication successful! You can close this window."))
		select {
		case resultCh <- callbackResult{code: code}:
		default:
		}
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			select {
			case resultCh <- callbackResult{err: fmt.Errorf("%s OAuth loopback server failed: %w", a.opts.Tag, serveErr)}:
			default:
			}
		}
	}()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	authURL := flowCfg.AuthCodeURL(
		state,
		oauth2.AccessTypeOffline,
		oauth2.ApprovalForce,
		oauth2.S256ChallengeOption(verifier),
	)
	a.logInfo("%s Authorize this app by visiting this url: %s", a.opts.Tag, authURL)
	if a.opts.OnAuthURL != nil {
		a.opts.OnAuthURL(authURL)
	}

	var code string
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("%s OAuth authorization canceled: %w", a.opts.Tag, ctx.Err())
	case res := <-resultCh:
		if res.err != nil {
			return nil, res.err
		}
		code = res.code
	}

	tok, err := flowCfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("%s failed to exchange OAuth code: %w", a.opts.Tag, err)
	}
	if err := SaveToken(a.opts.TokenFile, tok); err != nil {
		return nil, fmt.Errorf("%s %w", a.opts.Tag, err)
	}
	a.logInfo("%s Token stored to %s", a.opts.Tag, a.opts.TokenFile)
	return tok, nil
}
