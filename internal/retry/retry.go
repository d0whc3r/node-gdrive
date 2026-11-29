package retry

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"net"
	"syscall"
	"time"

	"google.golang.org/api/googleapi"
)

// Options configures exponential backoff retry behavior.
type Options struct {
	MaxRetries int
	BaseDelay  time.Duration
	MaxDelay   time.Duration
	NoJitter   bool
	Sleep      func(ctx context.Context, d time.Duration) error
}

// HTTPStatusError allows non-googleapi errors to expose an HTTP status code.
type HTTPStatusError interface {
	HTTPStatusCode() int
}

func defaultSleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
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

// Do executes fn with exponential backoff retries for transient errors.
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

	sleepFn := opts.Sleep
	if sleepFn == nil {
		sleepFn = defaultSleep
	}

	var zero T
	for attempt := 0; ; attempt++ {
		res, err := fn(ctx)
		if err == nil {
			return res, nil
		}
		if attempt >= maxRetries || !IsRetryable(err) {
			return zero, err
		}

		factor := math.Pow(2, float64(attempt))
		expDelay := time.Duration(float64(baseDelay) * factor)
		if expDelay > maxDelay {
			expDelay = maxDelay
		}
		delay := expDelay
		if !opts.NoJitter {
			delay = time.Duration(float64(expDelay) * (0.5 + rand.Float64()*0.5))
		}

		if sleepErr := sleepFn(ctx, delay); sleepErr != nil {
			return zero, sleepErr
		}
	}
}
