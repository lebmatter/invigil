package core

import "context"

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
