package resilience

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBreakerTransitions(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	b := NewBreaker("memory", 2, 10*time.Second)
	b.now = func() time.Time { return now }

	if !b.Allow() || b.State() != StateClosed {
		t.Fatalf("expected closed breaker to allow")
	}

	b.RecordFailure(errors.New("timeout 1"))
	if b.State() != StateClosed || !b.Allow() {
		t.Fatalf("expected breaker to remain closed after 1 failure")
	}

	b.RecordFailure(errors.New("timeout 2"))
	if b.State() != StateOpen {
		t.Fatalf("expected breaker to open after 2 failures, got %s", b.State())
	}
	if b.Allow() {
		t.Fatalf("expected open breaker to reject calls during cooldown")
	}

	now = now.Add(10 * time.Second)
	if b.State() != StateHalfOpen {
		t.Fatalf("expected half_open state after cooldown, got %s", b.State())
	}
	if !b.Allow() {
		t.Fatalf("expected first probe to be allowed in half_open")
	}
	if b.Allow() {
		t.Fatalf("expected second concurrent probe to be blocked in half_open")
	}

	b.RecordFailure(errors.New("probe failed"))
	if b.State() != StateOpen || b.Allow() {
		t.Fatalf("expected failed probe to re-open breaker")
	}

	now = now.Add(10 * time.Second)
	if !b.Allow() {
		t.Fatalf("expected probe allowed after second cooldown")
	}
	b.RecordSuccess()
	if b.State() != StateClosed || !b.Allow() {
		t.Fatalf("expected successful probe to close breaker")
	}
	snap := b.Snapshot()
	if snap.ConsecutiveFailures != 0 || snap.LastError != "" || snap.State != StateClosed {
		t.Fatalf("unexpected snapshot after recovery: %+v", snap)
	}
}

func TestBreaker_ConcurrentHalfOpenSingleProbe(t *testing.T) {
	var currentUnix atomic.Int64
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	currentUnix.Store(base.UnixNano())

	b := NewBreaker("cache", 1, 5*time.Second)
	b.now = func() time.Time { return time.Unix(0, currentUnix.Load()).UTC() }

	b.RecordFailure(errors.New("down"))
	if b.State() != StateOpen {
		t.Fatalf("expected open state, got %s", b.State())
	}

	currentUnix.Store(base.Add(5 * time.Second).UnixNano())

	const workers = 50
	start := make(chan struct{})
	var allowed atomic.Int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			<-start
			if b.Allow() {
				allowed.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if allowed.Load() != 1 {
		t.Fatalf("expected exactly 1 half-open probe allowed, got %d", allowed.Load())
	}
}

func TestBreaker_NilReceiverSafety(t *testing.T) {
	var b *Breaker
	if !b.Allow() {
		t.Fatalf("expected nil breaker to allow")
	}
	b.RecordFailure(errors.New("ignored"))
	b.RecordSuccess()
	if b.State() != StateClosed {
		t.Fatalf("expected nil breaker state closed, got %s", b.State())
	}
	if snap := b.Snapshot(); snap.State != StateClosed {
		t.Fatalf("expected nil breaker snapshot closed, got %+v", snap)
	}
}
