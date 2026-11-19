package middleware

import (
	"testing"
	"time"
)

func TestRateLimiterReclaimsIdleBucketsAtCap(t *testing.T) {
	now := time.Now()
	l := &ipLimiter{
		clients: map[string]*bucket{
			"idle": {tokens: 1, last: now.Add(-2 * time.Minute)},
		},
		rps:        1,
		burst:      1,
		maxClients: 1,
	}

	if wait := l.take("new"); wait != 0 {
		t.Fatalf("take(new) = %v, want 0", wait)
	}
	if _, ok := l.clients["new"]; !ok {
		t.Fatal("new client should reuse the slot freed by the sweep")
	}
	if _, ok := l.clients["idle"]; ok {
		t.Fatal("idle bucket should be swept")
	}
}

func TestRateLimiterSweepIsThrottled(t *testing.T) {
	now := time.Now()
	l := &ipLimiter{
		clients: map[string]*bucket{
			"active": {tokens: 1, last: now},
			"idle":   {tokens: 1, last: now.Add(-2 * time.Minute)},
		},
		rps:        1,
		burst:      1,
		maxClients: 2,
		lastSweep:  now,
	}

	if wait := l.take("new"); wait != 0 {
		t.Fatalf("take(new) = %v, want fail-open 0", wait)
	}
	if _, ok := l.clients["new"]; ok {
		t.Fatal("client past the cap must pass untracked within the sweep interval")
	}
	if _, ok := l.clients["idle"]; !ok {
		t.Fatal("sweep must not run again within a minute")
	}
}

func TestRateLimiterKeepsActiveBucketsAtCap(t *testing.T) {
	now := time.Now()
	l := &ipLimiter{
		clients: map[string]*bucket{
			"active": {tokens: 1, last: now},
		},
		rps:        1,
		burst:      1,
		maxClients: 1,
	}

	if wait := l.take("new"); wait != 0 {
		t.Fatalf("take(new) = %v, want fail-open 0", wait)
	}
	if _, ok := l.clients["new"]; ok {
		t.Fatal("new client must not displace an active bucket")
	}
	if _, ok := l.clients["active"]; !ok {
		t.Fatal("active bucket must survive the sweep")
	}
}
