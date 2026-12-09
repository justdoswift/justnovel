package main

import (
	"context"
	"sync"
	"time"
)

// The pace a run keeps between chapter requests: one spacing shared by its
// workers, stretched when a site says it is being read too fast and eased
// back as requests keep succeeding.
//
// Parallel workers still start requests one at a time, a gap apart, so the
// site sees the same rhythm it would from a single reader; the workers only
// overlap the waiting with reading the answers.
type Pacer struct {
	mu      sync.Mutex
	next    time.Time
	gap     time.Duration
	floor   time.Duration
	ceiling time.Duration
	settled int
}

// settledRun is how many successes ease the gap back down once.
const settledRun = 5

// NewPacer spaces request starts between floor and ceiling, beginning at the
// floor plus a little: the site's own entry asks for that much.
func NewPacer(floor, ceiling time.Duration) *Pacer {
	if ceiling <= 0 {
		return &Pacer{}
	}
	if floor <= 0 {
		floor = ceiling / 2
	}
	if floor > ceiling {
		floor = ceiling
	}
	gap := floor + (ceiling-floor)/2
	return &Pacer{next: time.Now(), gap: gap, floor: floor, ceiling: ceiling}
}

// Wait holds until this request may start, then books the next slot.
func (p *Pacer) Wait(ctx context.Context) error {
	if p == nil || p.ceiling <= 0 {
		return ctx.Err()
	}
	p.mu.Lock()
	start := p.next
	now := time.Now()
	if start.Before(now) {
		start = now
	}
	p.next = start.Add(p.gap)
	p.mu.Unlock()

	delay := time.Until(start)
	if delay <= 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
		return nil
	}
}

// Throttled widens the gap: the site refused a request, and the wait it costs
// is cheaper than the refusal.
func (p *Pacer) Throttled() {
	if p == nil || p.ceiling <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gap *= 2
	if p.gap > p.ceiling {
		p.gap = p.ceiling
	}
	p.settled = 0
}

// Settled counts a good answer, and eases the gap back once a run of them has
// come in.
func (p *Pacer) Settled() {
	if p == nil || p.ceiling <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.settled++
	if p.settled < settledRun {
		return
	}
	p.settled = 0
	p.gap -= p.gap / 4
	if p.gap < p.floor {
		p.gap = p.floor
	}
}

// Gap is the spacing between request starts right now.
func (p *Pacer) Gap() time.Duration {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gap
}
