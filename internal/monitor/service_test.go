package monitor

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestRunOnTicksDropsTheTicksABusyRunCovers covers the schedule: a tick that
// comes up while the run before still goes is not made up for. The next run
// waits for the next tick.
func TestRunOnTicksDropsTheTicksABusyRunCovers(t *testing.T) {
	// A ticker's channel holds one tick; the ones after that it drops.
	ticks := make(chan time.Time, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{}, 4)
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		runOnTicks(ctx, ticks, func() {
			started <- struct{}{}
			<-release
		})
	}()

	send := func() {
		select {
		case ticks <- time.Now():
		default:
			t.Error("the tick did not fit the buffer")
		}
	}
	// drop sends a tick the buffer has no room for, as the runtime does.
	drop := func() {
		select {
		case ticks <- time.Now():
			t.Error("expected the buffer to be full")
		default:
		}
	}

	send()
	<-started
	// The run covers two ticks: one fits the buffer, one is dropped.
	send()
	drop()
	close(release)

	// The buffered tick is not owed a run: the next one waits for a tick.
	select {
	case <-started:
		t.Fatal("a run made up for a tick the run before covered")
	case <-time.After(50 * time.Millisecond):
	}

	send()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("the next tick did not run")
	}
}

// TestRunOnTicksStopsWithTheContext covers the end of the schedule: once the
// context is done it returns, tick waiting or not.
func TestRunOnTicksStopsWithTheContext(t *testing.T) {
	ticks := make(chan time.Time, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runOnTicks(ctx, ticks, func() {})
	}()

	ticks <- time.Now()
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the schedule did not stop with the context")
	}
}

// TestRunEveryTicksOnTheInterval covers the ticker itself: a run at every
// interval, none before the first, and an end with the context.
func TestRunEveryTicksOnTheInterval(t *testing.T) {
	const (
		interval = 20 * time.Millisecond
		window   = 5 * interval
	)
	ctx, cancel := context.WithCancel(context.Background())
	var (
		mu     sync.Mutex
		starts []time.Duration
	)
	begin := time.Now()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runEvery(ctx, interval, func() {
			mu.Lock()
			starts = append(starts, time.Since(begin))
			mu.Unlock()
		})
	}()
	time.Sleep(window)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the schedule did not stop with the context")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(starts) < 3 {
		t.Fatalf("%d runs in %v, want one every %v", len(starts), window, interval)
	}
	if starts[0] < interval {
		t.Errorf("the first run came at %v, before the first tick", starts[0])
	}
}
