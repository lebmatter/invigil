package core

import (
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/lebmatter/invigil/models"
)

// TeamInput is the editable part of an exam team. The *Teams lists are the
// teams named when the matching visibility is "selected".
type TeamInput struct {
	Name                string   `json:"team_name"`
	Description         string   `json:"description"`
	QuestionsVisibility string   `json:"questions_visibility"`
	QuestionsTeams      []string `json:"questions_teams"`
	ResultsVisibility   string   `json:"results_visibility"`
	ResultsTeams        []string `json:"results_teams"`
}

func validVisibility(v string) bool {
	return v == models.VisibleTeam || v == models.VisibleAll || v == models.VisibleSelected
}

// clean fills the defaults in and drops what does not apply.
func (in *TeamInput) clean(id string) error {
	in.Description = strings.TrimSpace(in.Description)
	for _, f := range []struct {
		vis   *string
		teams *[]string
	}{{&in.QuestionsVisibility, &in.QuestionsTeams}, {&in.ResultsVisibility, &in.ResultsTeams}} {
		if *f.vis == "" {
			*f.vis = models.VisibleTeam
		}
		if !validVisibility(*f.vis) {
			return Invalid("Visibility must be team, all or selected")
		}
		keep, seen := []string{}, map[string]bool{id: true}
		if *f.vis == models.VisibleSelected {
			for _, t := range *f.teams {
				if t = strings.TrimSpace(t); t != "" && !seen[t] {
					seen[t] = true
					keep = append(keep, t)
				}
			}
			if len(keep) == 0 {
				return Invalid("Choose the teams to share with, or pick another visibility")
			}
		}
		*f.teams = keep
	}
	return nil
}

// CreateTeam adds an exam team.
func (c *Core) CreateTeam(in TeamInput) (*models.Team, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, Invalid("Team name is required")
	}
	if len(name) > 140 {
		return nil, Invalid("Team name is too long")
	}
	if err := in.clean(name); err != nil {
		return nil, err
	}
	t := c.track("team", "create_team", "")
	err := c.inTx(func(tx *sqlx.Tx) error {
		if _, err := tx.Stmtx(c.q.InsertTeam).Exec(name, in.Description, in.QuestionsVisibility, in.ResultsVisibility); err != nil {
			if isUniqueViolation(err) {
				return Conflict("A team named %s already exists", name)
			}
			return err
		}
		return c.writeTeamShares(tx, name, in)
	})
	if err != nil {
		return nil, err
	}
	t.setID(name)
	t.done(nil)
	return c.GetTeam(name)
}

// UpdateTeam changes a team's description and what it shares.
func (c *Core) UpdateTeam(id string, in TeamInput) (r0 *models.Team, err error) {
	t := c.track("team", "save_team", id)
	defer func() { t.done(err) }()
	if err := in.clean(id); err != nil {
		return nil, err
	}
	err = c.inTx(func(tx *sqlx.Tx) error {
		res, err := tx.Stmtx(c.q.UpdateTeam).Exec(id, in.Description, in.QuestionsVisibility, in.ResultsVisibility)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return NotFound("Team")
		}
		if _, err := tx.Stmtx(c.q.DeleteTeamShares).Exec(id); err != nil {
			return err
		}
		return c.writeTeamShares(tx, id, in)
	})
	if err != nil {
		return nil, err
	}
	return c.GetTeam(id)
}

func (c *Core) writeTeamShares(tx *sqlx.Tx, id string, in TeamInput) error {
	for kind, teams := range map[string][]string{kindQuestions: in.QuestionsTeams, kindResults: in.ResultsTeams} {
		for _, t := range teams {
			if _, err := tx.Stmtx(c.q.InsertTeamShare).Exec(id, kind, t); err != nil {
				if isForeignKeyViolation(err) {
					return Invalid("Team %s does not exist", t)
				}
				return err
			}
		}
	}
	return nil
}

// inTx runs fn in a transaction, committing when it returns nil.
func (c *Core) inTx(fn func(tx *sqlx.Tx) error) error {
	tx, err := c.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// GetTeam returns a team by id.
func (c *Core) GetTeam(id string) (*models.Team, error) {
	var t models.Team
	if err := c.q.GetTeam.Get(&t, id); err != nil {
		return nil, notFoundOr(err, "Team")
	}
	return &t, nil
}

// QueryTeams lists every team.
func (c *Core) QueryTeams() ([]models.Team, error) {
	out := []models.Team{}
	err := c.q.QueryTeams.Select(&out)
	return out, err
}

// DeleteTeam removes a team. A team that still owns exams or question
// categories is kept: without an owner they would open up to every manager.
func (c *Core) DeleteTeam(id string) (err error) {
	t := c.track("team", "delete_team", id)
	defer func() { t.done(err) }()
	if err := execOne(c.q.DeleteTeam, "Team", id); err != nil {
		if isForeignKeyViolation(err) {
			return Conflict("This team still owns exams or question categories. Move or delete them first")
		}
		return err
	}
	return nil
}

// TeamManagers lists a team's managers.
func (c *Core) TeamManagers(id string) ([]models.UserRef, error) {
	if _, err := c.GetTeam(id); err != nil {
		return nil, err
	}
	out := []models.UserRef{}
	err := c.q.GetTeamManagers.Select(&out, id)
	return out, err
}

// AddTeamManager makes a user a manager of a team and grants the manager
// role. A user can manage several teams.
func (c *Core) AddTeamManager(teamID string, userID int64) (err error) {
	t := c.track("team", "add_team_manager", teamID)
	t.open()
	t.set("user", userID)
	defer func() { t.done(err) }()
	if _, err := c.GetTeam(teamID); err != nil {
		return err
	}
	if _, err := c.q.AddTeamManager.Exec(teamID, userID); err != nil {
		switch {
		case isUniqueViolation(err):
			return Conflict("This user already manages the team")
		case isForeignKeyViolation(err):
			return NotFound("User")
		}
		return err
	}
	return c.AddUserRoles(userID, models.RoleManager)
}

// RemoveTeamManager takes a manager off a team. They keep the manager
// role, and with it the content that belongs to no team.
func (c *Core) RemoveTeamManager(teamID string, userID int64) (err error) {
	t := c.track("team", "remove_team_manager", teamID)
	t.open()
	t.set("user", userID)
	defer func() { t.done(err) }()
	return execOne(c.q.RemoveTeamManager, "Team manager", teamID, userID)
}
