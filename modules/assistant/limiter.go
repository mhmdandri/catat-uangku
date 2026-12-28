package assistant

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

type RateLimiter struct {
	mu       sync.Mutex
	maxPerMin int
	buckets  map[uuid.UUID][]time.Time
}

func NewRateLimiter(maxPerMin int) *RateLimiter {
	if maxPerMin <= 0 {
		maxPerMin = 20
	}
	return &RateLimiter{
		maxPerMin: maxPerMin,
		buckets:   make(map[uuid.UUID][]time.Time),
	}
}

func (l *RateLimiter) Allow(userID uuid.UUID) bool {
	return l.allowAt(userID, time.Now())
}

func (l *RateLimiter) allowAt(userID uuid.UUID, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-time.Minute)
	entries := l.buckets[userID]
	kept := entries[:0]
	for _, ts := range entries {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= l.maxPerMin {
		l.buckets[userID] = kept
		return false
	}
	l.buckets[userID] = append(kept, now)
	return true
}
