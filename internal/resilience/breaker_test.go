package resilience

import (
	"errors"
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
