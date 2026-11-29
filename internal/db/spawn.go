package db

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
)

const maxStderrBytes = 16 * 1024

var (
	sanitizeURLRe      = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^:@/\s]+):([^@/\s]+)@`)
	sanitizeFilenameRe = regexp.MustCompile(`[^a-zA-Z0-9._-]`)
)

// FindBinary searches PATH for the first available executable among candidates.
func FindBinary(candidates ...string) string {
	for _, c := range candidates {
		if path, err := exec.LookPath(c); err == nil {
			return path
		}
	}
	return ""
}

// SanitizeURL redacts passwords from connection URIs in logs and error messages.
func SanitizeURL(raw string) string {
	return sanitizeURLRe.ReplaceAllString(raw, "$1:***@")
}

// SanitizeFilenamePart cleans a database identifier for safe use in dump filenames.
func SanitizeFilenamePart(value string) string {
	cleaned := sanitizeFilenameRe.ReplaceAllString(value, "_")
	cleaned = strings.Trim(cleaned, "_")
	if cleaned == "" {
		return "db"
	}
	return cleaned
}

type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rem := l.max - l.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			l.buf.Write(p[:rem])
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

type spawnDumpOptions struct {
	engine      Engine
	binary      string
	args        []string
	env         map[string]string
	filename    string
	mimeType    string
	tag         string
	installHint string
	onCleanup   func() error
}

func spawnDumpStream(ctx context.Context, opts spawnDumpOptions) (*DumpResult, error) {
	cmdCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(cmdCtx, opts.binary, opts.args...)

	env := os.Environ()
	for k, v := range opts.env {
		env = append(env, k+"="+v)
	}
	cmd.Env = env

	stderr := &limitedBuffer{max: maxStderrBytes}
	cmd.Stderr = stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		if opts.onCleanup != nil {
			_ = opts.onCleanup()
		}
		return nil, fmt.Errorf("%s failed to open stdout pipe for %q: %w", opts.tag, opts.binary, err)
	}

	if err := cmd.Start(); err != nil {
		cancel()
		if opts.onCleanup != nil {
			_ = opts.onCleanup()
		}
		if errors.Is(err, exec.ErrNotFound) || os.IsNotExist(err) {
			return nil, fmt.Errorf("%s %q not found in PATH. %s", opts.tag, opts.binary, opts.installHint)
		}
		return nil, fmt.Errorf("%s failed to start %q: %w", opts.tag, opts.binary, err)
	}

	var waitOnce sync.Once
	var waitErr error
	var cleanupOnce sync.Once

	runCleanup := func() error {
		var cerr error
		cleanupOnce.Do(func() {
			cancel()
			if opts.onCleanup != nil {
				cerr = opts.onCleanup()
			}
		})
		return cerr
	}

	waitFn := func() error {
		waitOnce.Do(func() {
			err := cmd.Wait()
			_ = runCleanup()
			if err != nil {
				detail := strings.TrimSpace(stderr.String())
				if detail != "" {
					waitErr = fmt.Errorf("%s %s failed (%w): %s", opts.tag, opts.binary, err, SanitizeURL(detail))
				} else {
					waitErr = fmt.Errorf("%s %s failed: %w", opts.tag, opts.binary, err)
				}
			}
		})
		return waitErr
	}

	return &DumpResult{
		Kind:     "stream",
		Engine:   opts.engine,
		Filename: opts.filename,
		MimeType: opts.mimeType,
		Stream:   io.NopCloser(stdout),
		Wait:     waitFn,
		Cleanup: func() error {
			cancel()
			_ = waitFn()
			return runCleanup()
		},
	}, nil
}
