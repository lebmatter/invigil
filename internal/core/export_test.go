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
