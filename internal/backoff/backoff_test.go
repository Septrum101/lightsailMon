package backoff

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRetryStopsOnSuccess(t *testing.T) {
	calls := 0
	err := Retry(context.Background(), 3, time.Millisecond, time.Millisecond, func(attempt int) error {
		calls++
		if attempt == 1 {
			return errors.New("flaky")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("expected 2 calls, got %d", calls)
	}
}

func TestRetryReturnsLastErrorWithoutTrailingWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	calls := 0
	want := errors.New("still failing")
	err := Retry(ctx, 3, time.Millisecond, time.Millisecond, func(attempt int) error {
		calls++
		if attempt == 3 {
			// A wait after the last attempt would be cut short by this
			// cancellation and report it instead of the attempt's error.
			cancel()
		}
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("expected the last error, got %v", err)
	}
	if calls != 3 {
		t.Fatalf("expected 3 calls, got %d", calls)
	}
}

func TestRetrySkipsFnWhenAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	calls := 0
	err := Retry(ctx, 3, time.Millisecond, time.Millisecond, func(attempt int) error {
		calls++
		return errors.New("unreachable")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if calls != 0 {
		t.Fatalf("expected fn to be skipped, got %d calls", calls)
	}
}

func TestRetryStopsWaitingWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	start := time.Now()
	calls := 0
	err := Retry(ctx, 5, time.Hour, time.Hour, func(attempt int) error {
		calls++
		cancel()
		return errors.New("flaky")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 call, got %d", calls)
	}
	if waited := time.Since(start); waited > time.Second {
		t.Fatalf("cancellation was not honoured, waited %v", waited)
	}
}

func TestRetryToleratesNilContextAndBadAttempts(t *testing.T) {
	want := errors.New("always")
	calls := 0
	if err := Retry(nil, 0, 0, 0, func(attempt int) error {
		calls++
		return want
	}); !errors.Is(err, want) || calls != 1 {
		t.Fatalf("expected 1 call returning %v, got %d calls and %v", want, calls, err)
	}
}

func TestDelay(t *testing.T) {
	cases := []struct {
		attempt int
		base    time.Duration
		max     time.Duration
		want    time.Duration
	}{
		{1, 2 * time.Second, 8 * time.Second, 2 * time.Second},
		{2, 2 * time.Second, 8 * time.Second, 4 * time.Second},
		{3, 2 * time.Second, 8 * time.Second, 8 * time.Second},
		{4, 2 * time.Second, 8 * time.Second, 8 * time.Second},
		{10, 2 * time.Second, 8 * time.Second, 8 * time.Second},
		// base above max is capped right away
		{1, 5 * time.Second, 2 * time.Second, 2 * time.Second},
		{0, 0, 0, 0},
	}
	for _, c := range cases {
		if got := delay(c.attempt, c.base, c.max); got != c.want {
			t.Errorf("delay(%d, %v, %v) = %v, want %v", c.attempt, c.base, c.max, got, c.want)
		}
	}
}

func TestJitterStaysWithinHalfAndFull(t *testing.T) {
	d := 10 * time.Millisecond
	for range 200 {
		if got := jitter(d); got < d/2 || got >= d {
			t.Fatalf("jitter(%v) = %v, outside [%v, %v)", d, got, d/2, d)
		}
	}
	if got := jitter(0); got != 0 {
		t.Fatalf("jitter(0) = %v, want 0", got)
	}
}
