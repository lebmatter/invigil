// Package analysis computes the numbers behind the studio's charts and
// lists: activity over periods, the busiest exams, outcomes, drop-off,
// scores, load, the evaluation backlog, and each proctor's and
// evaluator's own work.
//
// It reads the database only and knows nothing of users or permissions:
// the caller decides what someone may see and passes it as a Filter.
// Its queries are in queries.sql, next to this file.
package analysis

import (
	_ "embed"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/goyesql/v2"
	"github.com/lib/pq"
)

//go:embed queries.sql
var queryFile []byte

// queries are the named queries of queries.sql, parsed once.
var queries = func() map[string]string {
	qm, err := goyesql.ParseBytes(queryFile)
	if err != nil {
		panic("analysis: parsing queries.sql: " + err.Error())
	}
	out := make(map[string]string, len(qm))
	for name, q := range qm {
		out[string(name)] = q.Query
	}
	return out
}()

// Analysis runs the queries against a database.
type Analysis struct {
	db *sqlx.DB
}

// New returns an Analysis reading db.
func New(db *sqlx.DB) *Analysis { return &Analysis{db: db} }

// Check prepares every query, so one that does not compile fails at once.
func (a *Analysis) Check() error {
	for name, q := range queries {
		st, err := a.db.Preparex(q)
		if err != nil {
			return fmt.Errorf("analysis query %s: %w", name, err)
		}
		st.Close()
	}
	return nil
}

func (a *Analysis) sel(dest any, name string, args ...any) error {
	q, ok := queries[name]
	if !ok {
		return fmt.Errorf("analysis: no query %q", name)
	}
	return a.db.Select(dest, q, args...)
}

func (a *Analysis) get(dest any, name string, args ...any) error {
	q, ok := queries[name]
	if !ok {
		return fmt.Errorf("analysis: no query %q", name)
	}
	return a.db.Get(dest, q, args...)
}

// Filter is what the numbers are cut to.
type Filter struct {
	// Partner: only that partner's exams ("" = any).
	Partner string
	// Narrow: only exams of Teams (an exam of no team is "").
	Narrow bool
	Teams  []string
	// Assigned: only submissions this user proctors or evaluates (0 =
	// anyone's).
	Assigned int64
}

func (f Filter) args(more ...any) []any {
	teams := f.Teams
	if teams == nil {
		teams = []string{}
	}
	return append([]any{f.Partner, f.Narrow, pq.StringArray(teams), f.Assigned}, more...)
}

// Count is a labelled number.
type Count struct {
	Label string `db:"label" json:"label"`
	N     int    `db:"n" json:"n"`
}

// utcDay is the UTC midnight starting t's UTC day.
func utcDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// slot is t's start as a key; DATE_TRUNC of a UTC timestamp comes back
// without a zone, so only the wall clock is compared.
func slot(t time.Time) string {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, time.UTC).Format(time.RFC3339)
}
