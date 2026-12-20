package core

import (
	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// Scope says whose data a caller may see and change. Every list query and
// every ownership check in the content API goes through a Scope, so tenant
// and team isolation are enforced in one place.
//
//   - An admin sees and changes everything.
//   - A manager works inside the exam teams they manage. Content that
//     belongs to no team is open to every manager. Another team's
//     questions or results are readable, never writable, when that team
//     shares them.
//   - A partner user sees only their partner's rows.
//   - An API token works in a strict scope (TeamScope): its one team only,
//     not even content of no team, and no other team's shared content.
type Scope struct {
	UserID int64
	// All is true for admins.
	All bool
	// Manager is true for managers who are not admins.
	Manager bool
	// Partner is the caller's partner id, for a partner user.
	Partner string
	// Teams are the teams a manager manages. QuestionTeams and ResultTeams
	// are those plus the teams sharing that kind of content with them.
	Teams         []string
	QuestionTeams []string
	ResultTeams   []string
	// Strict keeps a manager scope to its teams' rows: content of no team
	// is out of it too.
	Strict bool
}

// What a team can share with other teams.
const (
	kindQuestions = "questions"
	kindResults   = "results"
)

// ScopeFor derives the scope of a user for the content (studio) API.
// Anyone who is neither staff nor a linked partner user is refused.
func ScopeFor(u *models.User) (Scope, error) {
	if u == nil {
		return Scope{}, Forbidden("")
	}
	if u.HasRole(models.RoleAdmin) {
		return Scope{UserID: u.ID, All: true}, nil
	}
	if u.HasRole(models.RoleManager) {
		return Scope{
			UserID: u.ID, Manager: true,
			Teams: u.Teams, QuestionTeams: u.QuestionTeams, ResultTeams: u.ResultTeams,
		}, nil
	}
	if u.HasRole(models.RolePartner) {
		if u.PartnerID == "" {
			return Scope{}, Forbidden("Your account is not linked to any exam partner")
		}
		return Scope{UserID: u.ID, Partner: u.PartnerID}, nil
	}
	return Scope{}, Forbidden("")
}

// TeamScope is the scope of an API token bound to team: a strict manager
// scope of that team alone, whatever its user's own roles. userID is the
// owner of a personal token (0 for a team token), recorded as the creator
// of what it makes. The token must already be checked
// (Core.AuthenticateToken).
func TeamScope(team string, userID int64) Scope {
	t := []string{team}
	return Scope{UserID: userID, Manager: true, Strict: true, Teams: t, QuestionTeams: t, ResultTeams: t}
}

// Staff reports whether the caller is an admin or a manager.
func (s Scope) Staff() bool { return s.All || s.Manager }

// filter returns the partner id to filter list queries by ("" for staff).
func (s Scope) filter() string {
	if s.Staff() {
		return ""
	}
	return s.Partner
}

// teamFilter returns the team arguments of a list query: whether to
// narrow the rows at all, and the teams to keep, where "" stands for no
// team (the queries match team_id with NULL read as ""). kind "" keeps the teams
// the caller manages; kindQuestions or kindResults adds the teams that
// share that with them. A strict scope leaves "no team" out.
func (s Scope) teamFilter(kind string) (bool, pq.StringArray) {
	if !s.Manager {
		return false, pq.StringArray{}
	}
	teams := append([]string{}, s.teams(kind)...)
	if !s.Strict {
		teams = append(teams, "")
	}
	return true, pq.StringArray(teams)
}

func (s Scope) teams(kind string) []string {
	switch kind {
	case kindQuestions:
		return s.QuestionTeams
	case kindResults:
		return s.ResultTeams
	}
	return s.Teams
}

func in(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// owns reports whether the caller may change a row that belongs to
// partner and team (nil = none).
func (s Scope) owns(partner, team *string) bool {
	switch {
	case s.All:
		return true
	case s.Manager:
		if team == nil {
			return !s.Strict
		}
		return in(s.Teams, *team)
	}
	return partner != nil && s.Partner != "" && *partner == s.Partner
}

// sees reports whether the caller may read a row: they own it, or its
// team shares that kind of content with one of theirs.
func (s Scope) sees(kind string, partner, team *string) bool {
	if s.owns(partner, team) {
		return true
	}
	return s.Manager && team != nil && in(s.teams(kind), *team)
}

// access labels a row the caller can see.
func (s Scope) access(partner, team *string) string {
	if s.owns(partner, team) {
		return models.AccessManage
	}
	return models.AccessView
}

// stamp returns the partner a new row created in this scope belongs to.
func (s Scope) stamp() *string {
	if s.Staff() || s.Partner == "" {
		return nil
	}
	p := s.Partner
	return &p
}

// team works out the team of a row the caller is saving. want is the team
// asked for (nil = not said, "" = none); current is the row's team now
// (nil for a new row or one of no team).
//
// An admin may put a row in any team or none. A manager may only keep it
// where it is or put it in a team they manage; what they create goes to
// their first team unless they name another. A strict scope never leaves
// a row without a team.
func (s Scope) team(want, current *string, isNew bool) (*string, error) {
	t, err := s.pickTeam(want, current, isNew)
	if err == nil && s.Strict && t == nil {
		return nil, Forbidden("An API token works only inside its team")
	}
	return t, err
}

func (s Scope) pickTeam(want, current *string, isNew bool) (*string, error) {
	if want != nil && *want == "" && isNew && s.Manager && len(s.Teams) > 0 {
		want = nil
	}
	if want == nil {
		if isNew && s.Manager && len(s.Teams) > 0 {
			t := s.Teams[0]
			return &t, nil
		}
		return current, nil
	}
	if *want == "" {
		if current == nil {
			return nil, nil
		}
		if !s.All {
			return nil, Forbidden("Only an admin can take this out of its team")
		}
		return nil, nil
	}
	if current != nil && *current == *want {
		return current, nil
	}
	if !s.All && !(s.Manager && in(s.Teams, *want)) {
		return nil, Forbidden("You do not manage the team %s", *want)
	}
	t := *want
	return &t, nil
}

// requireStaff refuses partner callers.
func (s Scope) requireStaff() error {
	if !s.Staff() {
		return Forbidden("")
	}
	return nil
}

// staffOf reports whether u is staff with charge of a team's content: an
// admin, or a manager of that team (or any manager, for content of no team).
func staffOf(u *models.User, team *string) bool {
	sc, err := ScopeFor(u)
	return err == nil && sc.Staff() && sc.owns(nil, team)
}

// seesResultsOf reports whether u is staff who may read a team's results.
func seesResultsOf(u *models.User, team *string) bool {
	sc, err := ScopeFor(u)
	return err == nil && sc.Staff() && sc.sees(kindResults, nil, team)
}

// submissionTeam returns the team that owns a submission's exam.
func (c *Core) submissionTeam(id string) (*string, error) {
	var team *string
	if err := c.q.GetSubmissionTeam.Get(&team, id); err != nil {
		return nil, notFoundOr(err, "Exam submission")
	}
	return team, nil
}
