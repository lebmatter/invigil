package core

import (
	"context"
	"time"
)

// Unexported rules made visible to the package's tests.
var (
	SubmissionEnd = submissionEnd
	HelpEmbedURL  = helpEmbedURL
)

// DeleteRecordings exposes deleteRecordings.
func (c *Core) DeleteRecordings(ctx context.Context, submission string) error {
	return c.deleteRecordings(ctx, submission)
}

// SetAfterScore sets a function that close runs between reading a paper's
// answers and closing it.
func (c *Core) SetAfterScore(f func(submission string)) { c.afterScore = f }

// HoldPasswordSlots takes every password slot until release is called.
func (c *Core) HoldPasswordSlots() (release func()) {
	n := cap(c.passwordSlots)
	for range n {
		c.passwordSlots <- struct{}{}
	}
	return func() {
		for range n {
			<-c.passwordSlots
		}
	}
}

// PasswordSlotsInUse reports how many password slots are taken now.
func (c *Core) PasswordSlotsInUse() int { return len(c.passwordSlots) }

// SetHashWait changes how long a password check waits for a slot.
func SetHashWait(d time.Duration) (restore func()) {
	old := hashWait
	hashWait = d
	return func() { hashWait = old }
}

// OnPasswordCompare sets a function told the bcrypt cost of every
// password compare.
func (c *Core) OnPasswordCompare(f func(cost int)) { c.onPasswordCompare = f }

// VideoSinceOverlap exposes videoSinceOverlap.
func VideoSinceOverlap() time.Duration { return videoSinceOverlap }

// SetVideoListers changes how many bucket listings a batch runs at once.
func SetVideoListers(n int) (restore func()) {
	old := videoListers
	videoListers = n
	return func() { videoListers = old }
}

// SetCloseFault sets a function that can make closing a submission fail.
func (c *Core) SetCloseFault(f func(submission string) error) { c.closeFault = f }

// SetOldDefaultCertificates replaces the digests of earlier stock
// certificate templates until the returned function restores them.
func SetOldDefaultCertificates(digests []string) (restore func()) {
	old := oldDefaultCertificates
	oldDefaultCertificates = digests
	return func() { oldDefaultCertificates = old }
}

// DefaultCertificateSource is the stock certificate template.
func DefaultCertificateSource() string { return defaultCertificateSource }

// StockCertificates are the templates that come with Invigil: name to
// source, and the names in order.
func StockCertificates() (map[string]string, []string) {
	m, names := map[string]string{}, []string{}
	for _, s := range stockCertificates {
		m[s.ID] = s.Source
		names = append(names, s.ID)
	}
	return m, names
}
