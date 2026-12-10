package resilience

import (
	"sync"
	"time"
)

type State string

const (
	StateClosed   State = "closed"
	StateOpen     State = "open"
	StateHalfOpen State = "half_open"

	defaultFailureThreshold = 3
	defaultCooldown         = 30 * time.Second
)

type Snapshot struct {
	Name                string     `json:"name"`
	State               State      `json:"state"`
	ConsecutiveFailures int        `json:"consecutiveFailures"`
	LastFailure         *time.Time `json:"lastFailure,omitempty"`
	LastError           string     `json:"lastError,omitempty"`
}

type Breaker struct {
	mu                  sync.Mutex
	name                string
	failureThreshold    int
	cooldown            time.Duration
	now                 func() time.Time
	state               State
	consecutiveFailures int
	openedAt            time.Time
	lastFailure         time.Time
	lastError           string
	probeInFlight       bool
}

func NewBreaker(name string, failureThreshold int, cooldown time.Duration) *Breaker {
	if failureThreshold <= 0 {
		failureThreshold = defaultFailureThreshold
	}
	if cooldown <= 0 {
		cooldown = defaultCooldown
	}
	return &Breaker{
		name:             name,
		failureThreshold: failureThreshold,
		cooldown:         cooldown,
		now:              time.Now,
		state:            StateClosed,
	}
}

func (b *Breaker) Allow() bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	switch b.state {
	case StateClosed:
		return true
	case StateOpen:
		if b.now().Sub(b.openedAt) >= b.cooldown {
			b.state = StateHalfOpen
			b.probeInFlight = true
			return true
		}
		return false
	case StateHalfOpen:
		if b.probeInFlight {
			return false
		}
		b.probeInFlight = true
		return true
	default:
		return true
	}
}

func (b *Breaker) RecordSuccess() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	b.state = StateClosed
	b.consecutiveFailures = 0
	b.probeInFlight = false
	b.lastError = ""
}

func (b *Breaker) RecordFailure(err error) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	now := b.now()
	b.lastFailure = now
	if err != nil {
		b.lastError = err.Error()
	}
	b.consecutiveFailures++

	if b.state == StateHalfOpen || b.consecutiveFailures >= b.failureThreshold {
		b.state = StateOpen
		b.openedAt = now
		b.probeInFlight = false
	}
}

func (b *Breaker) State() State {
	if b == nil {
		return StateClosed
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.state == StateOpen && b.now().Sub(b.openedAt) >= b.cooldown {
		return StateHalfOpen
	}
	return b.state
}

func (b *Breaker) Snapshot() Snapshot {
	if b == nil {
		return Snapshot{State: StateClosed}
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	st := b.state
	if st == StateOpen && b.now().Sub(b.openedAt) >= b.cooldown {
		st = StateHalfOpen
	}
	snap := Snapshot{
		Name:                b.name,
		State:               st,
		ConsecutiveFailures: b.consecutiveFailures,
		LastError:           b.lastError,
	}
	if !b.lastFailure.IsZero() {
		t := b.lastFailure.UTC()
		snap.LastFailure = &t
	}
	return snap
}
