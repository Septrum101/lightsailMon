// Package backoff provides a cancellable retry loop with exponential backoff.
package backoff

import (
	"context"
	"math/rand/v2"
	"time"
)

// Retry calls fn until it returns nil or attempts is exhausted, waiting in
// between. The wait starts at base and doubles after every failed attempt, up
// to max, and is jittered to [d/2, d) so concurrent retries don't stay in
// lockstep. Nothing is waited once the last attempt failed. It returns the
// error of the last attempt, or ctx.Err() as soon as ctx is done.
func Retry(ctx context.Context, attempts int, base, max time.Duration, fn func(attempt int) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if attempts < 1 {
		attempts = 1
	}

	var err error
	for attempt := 1; attempt <= attempts; attempt++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = fn(attempt); err == nil {
			return nil
		}
		if attempt < attempts && !sleep(ctx, jitter(delay(attempt, base, max))) {
			return ctx.Err()
		}
	}

	return err
}

// delay is the wait after the given failed attempt: base doubled per attempt,
// capped at max.
func delay(attempt int, base, max time.Duration) time.Duration {
	d := base
	for i := 1; i < attempt && d < max; i++ {
		d *= 2
	}
	return min(d, max)
}

// jitter spreads d over [d/2, d).
func jitter(d time.Duration) time.Duration {
	half := d / 2
	if half <= 0 {
		return d
	}
	return half + time.Duration(rand.Int64N(int64(half)))
}

// Sleep waits for d unless ctx is done first; it reports whether d elapsed.
// A nil ctx is waited on regardless.
func Sleep(ctx context.Context, d time.Duration) bool {
	if ctx == nil {
		time.Sleep(d)
		return true
	}
	return sleep(ctx, d)
}

// sleep waits for d unless ctx is done first; it reports whether d elapsed.
func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}

	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
