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

// Importer runs queued bulk imports. core.Core implements it.
type Importer interface {
	// RunNextUserImport runs the oldest waiting import to its end and
	// reports whether there was one.
	RunNextUserImport(ctx context.Context, logf func(format string, args ...any)) (bool, error)
}

// RunImports runs bulk user imports one at a time until ctx is cancelled. It
// looks for work whenever wake fires, and every interval regardless: that is
// how an import queued by another process, or left unfinished by one that
// died, is found.
func RunImports(ctx context.Context, im Importer, wake <-chan struct{}, interval time.Duration, lo *log.Logger) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		for ctx.Err() == nil {
			ran, err := im.RunNextUserImport(ctx, lo.Printf)
			if err != nil {
				lo.Printf("jobs: running a user import: %v", err)
				break
			}
			if !ran {
				break
			}
			lo.Printf("jobs: a user import was run")
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-wake:
		}
	}
}
