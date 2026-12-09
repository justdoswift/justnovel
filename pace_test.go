package main

import (
	"context"
	"testing"
	"time"
)

func TestThePacerSpacesStartsAndBacksOff(t *testing.T) {
	pacer := NewPacer(10*time.Millisecond, 40*time.Millisecond)
	start := time.Now()
	for i := 0; i < 3; i++ {
		if err := pacer.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	// Three starts, each a gap apart: at least two gaps have elapsed.
	if elapsed := time.Since(start); elapsed < 20*time.Millisecond {
		t.Errorf("three starts took %v, want at least two gaps", elapsed)
	}

	before := pacer.Gap()
	pacer.Throttled()
	if after := pacer.Gap(); after <= before {
		t.Errorf("gap after a refusal = %v, want more than %v", after, before)
	}
	// Easing takes a run of successes, and never goes below the floor.
	for i := 0; i < settledRun; i++ {
		pacer.Settled()
	}
	if got := pacer.Gap(); got < 10*time.Millisecond {
		t.Errorf("gap = %v, want it no lower than the floor", got)
	}

	// A cancelled run stops waiting at once.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := pacer.Wait(ctx); err == nil {
		t.Error("a cancelled run still waited")
	}
}
