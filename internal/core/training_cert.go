package core

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/lebmatter/invigil/models"
)

// A training with certificates on gives a learner one each time they
// complete it, drawn from the training's template (or the default) like an
// exam's, and mailed to them. It has no score, marks or duration: its kind
// is "training", which the stock templates print differently. It expires
// with the completion when the training's completion runs out.

// trainingCertificate is the id of the certificate of an attempt, or "".
func (c *Core) trainingCertificate(enrolmentID int64) (string, error) {
	var id string
	if err := c.q.GetEnrolmentCertificateID.Get(&id, enrolmentID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	return id, nil
}

// completeTraining does what follows a learner completing a training: the
// certificate, when the training gives one. It returns the certificate's
// id, or "".
func (c *Core) completeTraining(t *Training, u *models.User, enrolmentID int64) (string, error) {
	if !t.EnableCertificate {
		return "", nil
	}
	template := DefaultCertificateTemplate
	if t.CertificateTemplateID != nil && *t.CertificateTemplateID != "" {
		template = *t.CertificateTemplateID
	}
	now := c.now().In(c.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	var expiry *time.Time
	if t.ValidForDays > 0 {
		e := today.AddDate(0, 0, t.ValidForDays)
		expiry = &e
	}
	id := newCertificateID()
	name := u.FullName
	if name == "" {
		name = u.Email
	}
	data := CertificateData{
		SiteName: c.siteName(), StudentName: name, ExamTitle: t.Title, CompletionDate: now.Format(certDateLayout),
		CertificateID: id, IssueDate: today.Format(certDateLayout), Kind: "training",
	}
	if t.EstimatedMinutes > 0 {
		data.ExamDuration = strconv.Itoa(t.EstimatedMinutes) + " minutes"
	}
	if expiry != nil {
		data.ExpiryDate = expiry.Format(certDateLayout)
	}
	params, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	res, err := c.q.InsertTrainingCertificate.Exec(id, t.ID, enrolmentID, u.ID, name, today, expiry, template, params, c.now())
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return c.trainingCertificate(enrolmentID) // issued meanwhile
	}
	c.As(Actor{UserID: u.ID}).event("certificate", "issue_training_certificate", id, map[string]any{"training": t.ID})
	if err := c.mailCertificate(id, u.Email, name, t.Title, true); err != nil {
		return id, err
	}
	return id, nil
}
