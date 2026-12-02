package github

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRequestRetries(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failure   error
		wantCalls int
	}{
		{"timeout", context.DeadlineExceeded, 3},
		{"server", &RequestError{Code: "http_5xx", Retryable: true}, 3},
		{"rate limit", &RequestError{Code: "rate_limit", Retryable: true, Wait: 3 * time.Second}, 3},
		{"authentication", &RequestError{Code: "authentication"}, 1},
		{"permission", &RequestError{Code: "permission_denied"}, 1},
		{"unknown", errors.New("HTTP 503 diagnostic is not structured evidence"), 1},
		{"cancellation", context.Canceled, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, waits := 0, 0
			fetch := func(context.Context) ([]byte, error) {
				calls++
				return nil, tc.failure
			}
			policy := RetryPolicy{Delay: func(attempt int) time.Duration { return time.Duration(attempt) * time.Second }, Wait: func(_ context.Context, d time.Duration) error {
				waits++
				if tc.name == "rate limit" && d != 3*time.Second {
					t.Fatalf("wait=%s", d)
				}
				return nil
			}}
			_, attempts, err := policy.Do(context.Background(), fetch)
			if !errors.Is(err, tc.failure) || calls != tc.wantCalls || attempts != calls || waits != calls-1 {
				t.Fatalf("calls=%d attempts=%d waits=%d err=%v", calls, attempts, waits, err)
			}
		})
	}
}

func TestRetryBudgetAndCancellation(t *testing.T) {
	for _, where := range []string{"budget", "request", "backoff", "retry-after", "expired"} {
		t.Run(where, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if where == "expired" {
				cancel()
			}
			calls, waits := 0, 0
			fetch := func(context.Context) ([]byte, error) {
				calls++
				if where == "request" {
					cancel()
					return []byte("late success"), nil
				}
				if where == "retry-after" {
					return nil, &RequestError{Code: "rate_limit", Retryable: true, Wait: 500 * time.Millisecond}
				}
				return nil, context.DeadlineExceeded
			}
			policy := RetryPolicy{Delay: func(int) time.Duration {
				if where == "budget" {
					return time.Hour
				}
				return 0
			}, Wait: func(ctx context.Context, d time.Duration) error {
				waits++
				if where == "retry-after" && d != 500*time.Millisecond {
					t.Fatalf("wait=%s", d)
				}
				cancel()
				return DefaultRetryPolicy().Wait(ctx, d)
			}}
			data, _, err := policy.Do(ctx, fetch)
			if data != nil || err == nil || calls > 1 {
				t.Fatalf("data=%s calls=%d err=%v", data, calls, err)
			}
			if where == "budget" {
				if waits != 0 || !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal(err)
				}
			} else if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !errors.Is(DefaultRetryPolicy().Wait(ctx, time.Hour), context.Canceled) {
		t.Fatal("wait ignored cancellation")
	}
}
func TestBackoffJitterBounds(t *testing.T) {
	p := DefaultRetryPolicy()
	for i := 0; i < 100; i++ {
		for attempt := 1; attempt <= 2; attempt++ {
			d := p.Delay(attempt)
			ceiling := time.Second * time.Duration(1<<(attempt-1))
			if d < ceiling/2 || d > ceiling {
				t.Fatalf("attempt=%d delay=%s", attempt, d)
			}
		}
	}
}
