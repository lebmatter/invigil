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
		}
		// A full batch means more may be due. Papers that failed to close
		// do not count toward it, so this always ends.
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

// Purger deletes recordings and outbox messages older than their retention
// settings. core.Core implements it.
type Purger interface {
	PurgeRecordings(ctx context.Context, limit int) (int, error)
	PurgeOutbox(limit int) (int, error)
}

// purgeBatch is how many attempts' recordings one call deletes at most.
const purgeBatch = 100

// PurgeOnce deletes every attempt's recordings that are due and returns
// how many attempts it cleared.
func PurgeOnce(ctx context.Context, p Purger, lo *log.Logger) int {
	total := 0
	for ctx.Err() == nil {
		n, err := p.PurgeRecordings(ctx, purgeBatch)
		total += n
		if err != nil {
			lo.Printf("jobs: deleting expired recordings: %v", err)
			return total
		}
		if n < purgeBatch {
			break
		}
	}
	return total
}

// outboxBatch is how many outbox messages one call deletes at most, so no
// one statement holds the table long.
const outboxBatch = 1000

// PurgeOutboxOnce deletes every outbox message that is due and returns how
// many it deleted.
func PurgeOutboxOnce(ctx context.Context, p Purger, lo *log.Logger) int {
	total := 0
	for ctx.Err() == nil {
		n, err := p.PurgeOutbox(outboxBatch)
		total += n
		if err != nil {
			lo.Printf("jobs: deleting old outbox messages: %v", err)
			return total
		}
		if n < outboxBatch {
			break
		}
	}
	return total
}

// RunRetention deletes expired recordings and outbox messages every
// interval until ctx is cancelled.
func RunRetention(ctx context.Context, p Purger, interval time.Duration, lo *log.Logger) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if n := PurgeOnce(ctx, p, lo); n > 0 {
			lo.Printf("jobs: deleted the recordings of %d attempt(s) past the retention period", n)
		}
		if n := PurgeOutboxOnce(ctx, p, lo); n > 0 {
			lo.Printf("jobs: deleted %d outbox message(s) past the retention period", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Reminder queues the emails that remind candidates of an exam an hour
// before it starts. core.Core implements it.
type Reminder interface {
	SendExamReminders(limit int) (int, error)
}

// reminderBatch is how many reminders one call queues at most.
const reminderBatch = 500

// RemindOnce queues every reminder that is due and returns how many.
func RemindOnce(ctx context.Context, r Reminder, lo *log.Logger) int {
	total := 0
	for ctx.Err() == nil {
		n, err := r.SendExamReminders(reminderBatch)
		total += n
		if err != nil {
			lo.Printf("jobs: sending exam reminders: %v", err)
			return total
		}
		if n < reminderBatch {
			break
		}
	}
	return total
}

// RunReminders queues due exam reminders every interval until ctx is
// cancelled. The interval is how late a reminder may be: a minute keeps it
// close to an hour before the start.
func RunReminders(ctx context.Context, r Reminder, interval time.Duration, lo *log.Logger) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if n := RemindOnce(ctx, r, lo); n > 0 {
			lo.Printf("jobs: queued %d exam reminder(s)", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Notifier queues the emails about trainings: assigned, due soon and
// overdue. core.Core implements it.
type Notifier interface {
	SendTrainingNotices(limit int) (int, error)
}

// noticeBatch is how many training emails one call claims at most.
const noticeBatch = 500

// NotifyOnce queues every training email that is due and returns how many.
func NotifyOnce(ctx context.Context, n Notifier, lo *log.Logger) int {
	total := 0
	for ctx.Err() == nil {
		k, err := n.SendTrainingNotices(noticeBatch)
		total += k
		if err != nil {
			lo.Printf("jobs: sending training emails: %v", err)
			return total
		}
		if k < noticeBatch {
			break
		}
	}
	return total
}

// RunTrainingNotices queues due training emails every interval until ctx
// is cancelled.
func RunTrainingNotices(ctx context.Context, n Notifier, interval time.Duration, lo *log.Logger) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if k := NotifyOnce(ctx, n, lo); k > 0 {
			lo.Printf("jobs: queued %d training email(s)", k)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
