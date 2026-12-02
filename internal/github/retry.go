package github

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"
)

// RequestError describes a sanitized GitHub request failure.
// Raw headers, response bodies, and diagnostics never enter error messages.
type RequestError struct {
	Code      string
	message   string
	Retryable bool
	Wait      time.Duration
}

func (e *RequestError) Error() string {
	if e.message != "" {
		return e.message
	}
	return "GitHub request failed: " + e.Code
}

// Classify returns a stable error code, retry eligibility, and server wait.
func Classify(err error) (string, bool, time.Duration) {
	var request *RequestError
	if errors.As(err, &request) {
		return request.Code, request.Retryable, request.Wait
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", true, 0
	}
	var timeout interface{ Timeout() bool }
	if errors.As(err, &timeout) && timeout.Timeout() {
		return "timeout", true, 0
	}
	return "fetch_failed", false, 0
}

// RetryPolicy controls waiting and backoff between GitHub request attempts.
type RetryPolicy struct {
	Wait  func(context.Context, time.Duration) error
	Delay func(int) time.Duration
}

// DefaultRetryPolicy uses cancellable waits and jittered backoff.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{Wait: waitForRetry, Delay: func(attempt int) time.Duration {
		ceiling := time.Second * time.Duration(1<<(attempt-1))
		return ceiling/2 + time.Duration(rand.Int64N(int64(ceiling/2)+1))
	}}
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

// Do calls fetch up to three times and returns the number of attempts made.
func (policy RetryPolicy) Do(ctx context.Context, fetch func(context.Context) ([]byte, error)) ([]byte, int, error) {
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, attempt - 1, err
		}
		data, err := fetch(ctx)
		if ctx.Err() != nil {
			return nil, attempt, ctx.Err()
		}
		if err == nil {
			return data, attempt, nil
		}
		_, retryable, minimumWait := Classify(err)
		if !retryable || attempt == 3 {
			return nil, attempt, err
		}
		delay := max(policy.Delay(attempt), minimumWait)
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
			return nil, attempt, err
		}
		if err := policy.Wait(ctx, delay); err != nil {
			return nil, attempt, err
		}
	}
}
