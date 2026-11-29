// Package retry provides exponential backoff retry helpers for transient HTTP and network errors.
package retry

import (
	"context"
	"errors"
	"net"
	"syscall"
	"time"

	"github.com/cenkalti/backoff/v7"
	"google.golang.org/api/googleapi"
)

// Options configures exponential backoff retry behavior.
type Options struct {
	MaxRetries int
	BaseDelay  time.Duration
	MaxDelay   time.Duration
	NoJitter   bool
}

// HTTPStatusError allows non-googleapi errors to expose an HTTP status code.
type HTTPStatusError interface {
	HTTPStatusCode() int
}

func isRetryableStatus(code int) bool {
	switch code {
	case 429, 500, 502, 503, 504:
		return true
	default:
		return false
	}
}

// IsRetryable reports whether err is a transient HTTP or network error.
func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}

	var apiErr *googleapi.Error
	if errors.As(err, &apiErr) {
		return isRetryableStatus(apiErr.Code)
	}

	var statusErr HTTPStatusError
	if errors.As(err, &statusErr) {
		return isRetryableStatus(statusErr.HTTPStatusCode())
	}

	if errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ETIMEDOUT) ||
		errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return dnsErr.Temporary() || dnsErr.IsTimeout
	}

	return false
}

// Do executes fn with exponential backoff retries for transient errors using cenkalti/backoff/v7.
func Do[T any](ctx context.Context, opts Options, fn func(context.Context) (T, error)) (T, error) {
	maxRetries := opts.MaxRetries
	if maxRetries == 0 {
		maxRetries = 4
	} else if maxRetries < 0 {
		maxRetries = 0
	}

	baseDelay := opts.BaseDelay
	if baseDelay <= 0 {
		baseDelay = 500 * time.Millisecond
	}

	maxDelay := opts.MaxDelay
	if maxDelay <= 0 {
		maxDelay = 16 * time.Second
	}

	bo := backoff.NewExponentialBackOff()
	bo.InitialInterval = baseDelay
	bo.MaxInterval = maxDelay
	if opts.NoJitter {
		bo.RandomizationFactor = 0
	} else {
		bo.RandomizationFactor = 0.5
	}

	return backoff.Retry(ctx, func() (T, error) {
		res, err := fn(ctx)
		if err != nil && !IsRetryable(err) {
			return res, backoff.Permanent(err)
		}
		return res, err
	},
		backoff.WithBackOff(bo),
		backoff.WithMaxTries(uint(maxRetries+1)),
	)
}
