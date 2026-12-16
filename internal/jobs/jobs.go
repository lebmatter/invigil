// Package jobs runs Invigil's periodic background work inside the server
// process.
package jobs

import (
	"context"
	"log"
	"time"
)

// Sweeper closes exam submissions whose time is up. core.Core implements it.
type Sweeper interface {
	Sweep(limit int) (int, error)
}

// sweepBatch is how many submissions one pass closes at most. A pass that
// fills its batch is followed by another at once.
const sweepBatch = 200

// SweepOnce closes everything that is due and returns how many submissions
// it closed.
func SweepOnce(s Sweeper, lo *log.Logger) int {
	total := 0
	for {
		n, err := s.Sweep(sweepBatch)
		total += n
		if err != nil {
			lo.Printf("jobs: sweeping submissions: %v", err)
			return total
		}
		if n < sweepBatch {
			return total
		}
	}
}

// RunSweeper sweeps every interval until ctx is cancelled. It is what makes
// an exam end on time for a candidate who closed the browser, and marks the
// ones who never came as Not Attempted.
func RunSweeper(ctx context.Context, s Sweeper, interval time.Duration, lo *log.Logger) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if n := SweepOnce(s, lo); n > 0 {
			lo.Printf("jobs: closed %d submission(s) whose time was up", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
