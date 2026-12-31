package core

import (
	"regexp"
	"strings"

	"github.com/lebmatter/invigil/models"
)

var emailSplitRe = regexp.MustCompile(`[,;\s]+`)

// SplitEmails splits a pasted list on commas, semicolons and whitespace.
func SplitEmails(s string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, e := range emailSplitRe.Split(s, -1) {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	return out
}

// --- batches ---------------------------------------------------------------

// CreateBatch adds a batch owned by the caller's partner.
func (c *Core) CreateBatch(sc Scope, name, description string) (*models.Batch, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, Invalid("Batch name is required")
	}
	if len(name) > 140 {
		return nil, Invalid("Batch name is too long")
	}
	t := c.track("batch", "create_batch", "")
	if _, err := c.q.InsertBatch.Exec(name, strings.TrimSpace(description), sc.stamp()); err != nil {
		if isUniqueViolation(err) {
			return nil, Conflict("A batch named %s already exists", name)
		}
		return nil, err
	}
	t.setID(name)
	t.done(nil)
	return c.getBatch(name)
}

func (c *Core) getBatch(id string) (*models.Batch, error) {
	var b models.Batch
	if err := c.q.GetBatch.Get(&b, id); err != nil {
		return nil, notFoundOr(err, "Batch")
	}
	return &b, nil
}

// GetBatch returns a batch the caller may access.
func (c *Core) GetBatch(sc Scope, id string) (*models.Batch, error) {
	b, err := c.getBatch(id)
	if err != nil {
		return nil, err
	}
	if !sc.owns(b.PartnerID, nil) {
		return nil, Forbidden("You do not have permission to access this batch")
	}
	return b, nil
}

// QueryBatches lists the caller's batches with member counts.
func (c *Core) QueryBatches(sc Scope) ([]models.Batch, error) {
	out := []models.Batch{}
	err := c.q.QueryBatches.Select(&out, sc.filter())
	return out, err
}

// UpdateBatch changes a batch's description.
func (c *Core) UpdateBatch(sc Scope, id, description string) error {
	if _, err := c.GetBatch(sc, id); err != nil {
		return err
	}
	t := c.track("batch", "update_batch", id)
	err := execOne(c.q.UpdateBatch, "Batch", id, strings.TrimSpace(description))
	t.done(err)
	return err
}

// DeleteBatch removes a batch. Its members and their registrations stay.
func (c *Core) DeleteBatch(sc Scope, id string) error {
	if _, err := c.GetBatch(sc, id); err != nil {
		return err
	}
	t := c.track("batch", "delete_batch", id)
	err := execOne(c.q.DeleteBatch, "Batch", id)
	t.done(err)
	return err
}

// BatchUsers lists a batch's members.
func (c *Core) BatchUsers(sc Scope, id string) ([]models.BatchUser, error) {
	if _, err := c.GetBatch(sc, id); err != nil {
		return nil, err
	}
	out := []models.BatchUser{}
	err := c.q.GetBatchUsers.Select(&out, id)
	return out, err
}

// addToBatch adds a user to a batch and registers them for the schedules
// that auto-enrol the batch. It reports whether the user was newly added.
func (c *Core) addToBatch(batch string, userID int64) (bool, error) {
	res, err := c.q.AddBatchUser.Exec(batch, userID)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	var schedules []string
	if err := c.q.QueryAutoAssignSchedulesForBatch.Select(&schedules, batch); err != nil {
		return true, err
	}
	for _, id := range schedules {
		s, err := c.getSchedule(id)
		if err != nil {
			return true, err
		}
		// A closed schedule no longer takes new candidates.
		if s.Status == models.StatusCompleted {
			continue
		}
		if _, err := c.register(s, userID, &batch); err != nil {
			return true, err
		}
	}
	return true, nil
}

// AddBatchUsersResult reports a bulk add of existing users. NotFound also
// holds accounts that cannot be added (see enrollable), so the answer does
// not tell a partner which emails belong to staff or disabled accounts.
type AddBatchUsersResult struct {
	Added    int      `json:"added"`
	Skipped  int      `json:"skipped"`
	NotFound []string `json:"not_found"`
}

// errNotEnrollable turns down an account that enrollable refuses.
var errNotEnrollable = Invalid("This account cannot be added")

// enrollable reports whether someone else may put u in a group or register
// them for a schedule: an enabled account that only sits exams. Nobody,
// admin or partner, pulls staff or partner users in this way, as the
// integration sync and the API's add_candidates do not either: a partner
// would learn their names from the member list, and registering gives them
// the candidate role. Staff who want to sit an exam join it themselves,
// with its invite link.
func enrollable(u *models.User) bool {
	return u != nil && u.Enabled && u.OnlyCandidate()
}

// AddBatchUsers adds existing users to a batch by email.
func (c *Core) AddBatchUsers(sc Scope, batch string, emails []string) (AddBatchUsersResult, error) {
	res := AddBatchUsersResult{NotFound: []string{}}
	if _, err := c.GetBatch(sc, batch); err != nil {
		return res, err
	}
	added := []int64{}
	defer func() {
		if res.Added > 0 || len(res.NotFound) > 0 {
			c.event("batch", "add_users_to_batch", batch, map[string]any{"added": res.Added,
				"skipped": res.Skipped, "not_found": len(res.NotFound), "users": idList(added)})
		}
	}()
	for _, email := range emails {
		u, err := c.GetUserByEmail(email)
		if err != nil || !enrollable(u) {
			if code := ErrCode(err); err == nil || code == 404 || code == 400 {
				res.NotFound = append(res.NotFound, email)
				continue
			}
			return res, err
		}
		ok, err := c.quiet().addToBatch(batch, u.ID)
		if err != nil {
			return res, err
		}
		if ok {
			res.Added++
			added = append(added, u.ID)
		} else {
			res.Skipped++
		}
	}
	return res, nil
}

// NewBatchUser is a row of the "create users" form or CSV.
type NewBatchUser struct {
	Email     string `json:"email"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

// CreateBatchUsersResult reports a bulk create.
type CreateBatchUsersResult struct {
	Created int               `json:"created"`
	Skipped int               `json:"skipped"`
	Errors  []BatchUserFailed `json:"errors"`
}

// BatchUserFailed describes a row that could not be created.
type BatchUserFailed struct {
	Email string `json:"email"`
	Error string `json:"error"`
}

// MaxBatchUsersAtOnce bounds CreateBatchUsers, which works inside the
// request. A longer list goes through StartBatchImport.
const MaxBatchUsersAtOnce = 50

// CreateBatchUsers creates candidate accounts, emails each a set-password
// link and adds them to the batch. People who already have an account are
// added to the batch and counted as skipped. It is for the few users typed
// into the form; a file is imported in the background (StartBatchImport).
func (c *Core) CreateBatchUsers(sc Scope, batch string, rows []NewBatchUser) (CreateBatchUsersResult, error) {
	res := CreateBatchUsersResult{Errors: []BatchUserFailed{}}
	if _, err := c.GetBatch(sc, batch); err != nil {
		return res, err
	}
	if len(rows) > MaxBatchUsersAtOnce {
		return res, Invalid("At most %d users can be created at once; import a CSV file for more", MaxBatchUsersAtOnce)
	}
	fail := func(email, msg string) {
		res.Errors = append(res.Errors, BatchUserFailed{Email: email, Error: msg})
	}
	// One row for the lot; each account made is not a row of its own.
	q := c.quiet()
	created, added := []int64{}, []int64{}
	defer func() {
		c.event("batch", "create_users_and_add_to_batch", batch, map[string]any{"created": res.Created,
			"skipped": res.Skipped, "failed": len(res.Errors), "new_users": idList(created), "users": idList(added)})
	}()
	for _, r := range rows {
		email, err := NormalizeEmail(r.Email)
		if err != nil {
			fail(strings.TrimSpace(r.Email), "Invalid email format")
			continue
		}
		if strings.TrimSpace(r.FirstName) == "" {
			fail(email, "First name is required")
			continue
		}
		u, isNew, err := q.GetOrCreateUser(NewUser{
			Email: email, FirstName: r.FirstName, LastName: r.LastName, Roles: []string{models.RoleCandidate},
		})
		if err != nil {
			if ErrCode(err) < 500 {
				fail(email, err.Error())
				continue
			}
			return res, err
		}
		if !isNew && !enrollable(u) {
			fail(email, errNotEnrollable.Error())
			continue
		}
		if isNew {
			res.Created++
			created = append(created, u.ID)
			if err := q.SendPasswordLink(u, true); err != nil {
				return res, err
			}
		} else {
			res.Skipped++
		}
		if ok, err := q.addToBatch(batch, u.ID); err != nil {
			return res, err
		} else if ok {
			added = append(added, u.ID)
		}
	}
	return res, nil
}

// RemoveBatchUser removes a member, by email. Existing registrations stay.
func (c *Core) RemoveBatchUser(sc Scope, batch, email string) error {
	if _, err := c.GetBatch(sc, batch); err != nil {
		return err
	}
	u, err := c.GetUserByEmail(email)
	if err != nil {
		if ErrCode(err) == 400 {
			return NotFound("User")
		}
		return err
	}
	err = execOne(c.q.RemoveBatchUser, "Batch member", batch, u.ID)
	if err == nil {
		c.event("batch", "remove_user_from_batch", batch, map[string]any{"user": u.ID})
	}
	return err
}

// --- registration ----------------------------------------------------------

// RegisterResult reports a bulk registration.
type RegisterResult struct {
	Added        int      `json:"added"`
	Duplicates   int      `json:"duplicates"`
	InvalidUsers []string `json:"invalid_users"`
}

// register enrols a user in a schedule. It reports false when the user
// already holds a registration that is still in play.
//
// A candidate whose attempt was terminated may be registered again; a
// cancelled registration is revived instead of duplicated; any other
// existing submission (registered, started, submitted, not attempted)
// counts as a duplicate.
func (c *Core) register(s *models.Schedule, userID int64, batch *string) (bool, error) {
	var existing []struct {
		ID     string `db:"id"`
		Status string `db:"status"`
	}
	if err := c.q.GetCandidateRegistrations.Select(&existing, s.ID, userID); err != nil {
		return false, err
	}
	cancelled := ""
	for _, e := range existing {
		switch e.Status {
		case models.SubTerminated:
		case models.SubCancelled:
			cancelled = e.ID
		default:
			return false, nil
		}
	}
	if cancelled != "" {
		if _, err := c.q.ReactivateSubmission.Exec(cancelled); err != nil {
			return false, err
		}
		c.tellRegistered(s, userID)
		return true, nil
	}

	proctor, evaluator, err := c.nextExaminers(s)
	if err != nil {
		return false, err
	}
	_, err = c.q.InsertSubmission.Exec(NewID(10), s.ID, s.ExamID, userID, NewShortUUID(), batch, proctor, evaluator)
	if err != nil {
		// Lost a race with a concurrent registration of the same candidate.
		if isUniqueViolation(err) {
			return false, nil
		}
		return false, err
	}
	// Staff reach the exam pages through their own roles; everyone who
	// sits an exam needs the candidate role.
	if _, err := c.q.AddUserRole.Exec(userID, models.RoleCandidate); err != nil {
		return true, err
	}
	c.tellRegistered(s, userID)
	return true, nil
}

// tellRegistered emails a candidate who was just registered, however they
// came to be. An email that cannot be queued is logged: the registration
// stands, and a caller (a payment, an import) must not take it for failed.
func (c *Core) tellRegistered(s *models.Schedule, userID int64) {
	if err := c.sendExamAssignment(s, userID); err != nil {
		c.logf("core: registration email for user %d on %s: %v", userID, s.ID, err)
	}
}

func (c *Core) registerBatch(s *models.Schedule, batch string) (RegisterResult, error) {
	res := RegisterResult{InvalidUsers: []string{}}
	var members []models.BatchUser
	if err := c.q.GetBatchUsers.Select(&members, batch); err != nil {
		return res, err
	}
	for _, m := range members {
		added, err := c.register(s, m.UserID, &batch)
		if err != nil {
			return res, err
		}
		if added {
			res.Added++
		} else {
			res.Duplicates++
		}
	}
	return res, nil
}

// AddCandidates registers users (by email) and/or all members of a batch
// for a schedule. Partners may add candidates to schedules of their own
// exams, from their own batches.
func (c *Core) AddCandidates(sc Scope, schedule string, emails []string, batch string) (RegisterResult, error) {
	res := RegisterResult{InvalidUsers: []string{}}
	s, err := c.GetSchedule(sc, schedule)
	if err != nil {
		return res, err
	}
	if s.Status == models.StatusCompleted {
		return res, Invalid("This schedule is over; candidates can no longer be added")
	}
	if s.Archived {
		return res, Conflict("This schedule is archived. Unarchive it to add candidates")
	}
	if batch != "" {
		if _, err := c.GetBatch(sc, batch); err != nil {
			return res, err
		}
	}
	added := []int64{}
	defer func() {
		if res.Added > 0 || len(res.InvalidUsers) > 0 {
			m := map[string]any{"added": res.Added, "duplicates": res.Duplicates,
				"invalid": len(res.InvalidUsers), "users": idList(added)}
			if batch != "" {
				m["batch"] = batch
			}
			c.event("schedule", "add_candidates", s.ID, m)
		}
	}()

	for _, email := range emails {
		u, err := c.GetUserByEmail(email)
		if err != nil || !enrollable(u) {
			if code := ErrCode(err); err == nil || code == 404 || code == 400 {
				res.InvalidUsers = append(res.InvalidUsers, email)
				continue
			}
			return res, err
		}
		ok, err := c.register(s, u.ID, nil)
		if err != nil {
			return res, err
		}
		if ok {
			res.Added++
			added = append(added, u.ID)
		} else {
			res.Duplicates++
		}
	}
	if batch != "" {
		r, err := c.registerBatch(s, batch)
		if err != nil {
			return res, err
		}
		res.Added += r.Added
		res.Duplicates += r.Duplicates
	}
	return res, nil
}

// ScheduleCandidates lists everyone registered for a schedule.
func (c *Core) ScheduleCandidates(sc Scope, schedule string) ([]models.ScheduleCandidate, error) {
	if _, err := c.ViewSchedule(sc, schedule); err != nil {
		return nil, err
	}
	out := []models.ScheduleCandidate{}
	err := c.q.QueryScheduleCandidates.Select(&out, schedule)
	return out, err
}

// SearchCandidates finds candidate users by name or email. A partner only
// finds people already in its batches or exams, so the search cannot be
// used to enumerate other tenants' users.
func (c *Core) SearchCandidates(sc Scope, query string, limit int) ([]models.UserRef, error) {
	out := []models.UserRef{}
	query = strings.TrimSpace(query)
	if len(query) < 2 {
		return out, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	err := c.q.SearchCandidates.Select(&out, query, sc.filter(), limit)
	return out, err
}
