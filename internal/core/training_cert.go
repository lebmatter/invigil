package core

import "github.com/lebmatter/invigil/models"

// trainingCertificate is the id of the certificate of an attempt, or "".
func (c *Core) trainingCertificate(enrolmentID int64) (string, error) { return "", nil }

// completeTraining does what follows a learner completing a training, and
// returns the id of their certificate, if one is issued.
func (c *Core) completeTraining(t *Training, u *models.User, enrolmentID int64) (string, error) {
	return "", nil
}
