package retry

import (
	"context"
	"errors"
	"syscall"
	"testing"
	"time"

	"google.golang.org/api/googleapi"
)

type customStatusErr int

func (c customStatusErr) Error() string       { return "http status error" }
func (c customStatusErr) HTTPStatusCode() int { return int(c) }

func TestIsRetryable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"generic", errors.New("boom"), false},
		{"canceled", context.Canceled, false},
		{"googleapi 429", &googleapi.Error{Code: 429}, true},
		{"googleapi 503", &googleapi.Error{Code: 503}, true},
		{"googleapi 404", &googleapi.Error{Code: 404}, false},
		{"custom 502", customStatusErr(502), true},
		{"custom 400", customStatusErr(400), false},
		{"econnreset", syscall.ECONNRESET, true},
		{"epipe", syscall.EPIPE, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsRetryable(tc.err); got != tc.want {
				t.Fatalf("IsRetryable(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestDoRetriesAndSucceeds(t *testing.T) {
	var attempts int
	var delays []time.Duration

	val, err := Do(context.Background(), Options{
		MaxRetries: 3,
		BaseDelay:  100 * time.Millisecond,
		MaxDelay:   500 * time.Millisecond,
		NoJitter:   true,
		Sleep: func(_ context.Context, d time.Duration) error {
			delays = append(delays, d)
			return nil
		},
	}, func(_ context.Context) (string, error) {
		attempts++
		if attempts < 3 {
			return "", &googleapi.Error{Code: 503}
		}
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != "ok" {
		t.Fatalf("expected ok, got %q", val)
	}
	if attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}
	if len(delays) != 2 || delays[0] != 100*time.Millisecond || delays[1] != 200*time.Millisecond {
		t.Fatalf("unexpected delays: %v", delays)
	}
}

func TestDoStopsOnNonRetryable(t *testing.T) {
	var attempts int
	_, err := Do(context.Background(), Options{
		MaxRetries: 3,
		Sleep:      func(_ context.Context, _ time.Duration) error { return nil },
	}, func(_ context.Context) (int, error) {
		attempts++
		return 0, &googleapi.Error{Code: 404}
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if attempts != 1 {
		t.Fatalf("expected 1 attempt, got %d", attempts)
	}
}

func TestDoRespectsContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := Do(ctx, Options{
		MaxRetries: 3,
		BaseDelay:  time.Second,
	}, func(_ context.Context) (int, error) {
		return 0, &googleapi.Error{Code: 503}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
