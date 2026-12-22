package ops

import (
	"time"

	"github.com/lebmatter/invigil/internal/core"
)

type auditLogArgs struct {
	Kind    string `json:"kind" desc:"change (who changed what), access (exports and recordings watched) or call (token calls); empty for all" enum:"change|access|call"`
	Entity  string `json:"entity" desc:"Only entries about this kind of record, such as exam, schedule, submission, question, batch or token" max:"40" pattern:"^[a-z_]*$"`
	ID      string `json:"id" desc:"Only entries about this record (with entity)" max:"140"`
	Channel string `json:"channel" desc:"Where the action came from" enum:"web|api|mcp|system"`
	Outcome string `json:"outcome" desc:"ok, denied or error" enum:"ok|denied|error"`
	From    string `json:"from" desc:"From this day (YYYY-MM-DD, UTC)" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$"`
	To      string `json:"to" desc:"Up to and including this day (YYYY-MM-DD, UTC)" pattern:"^(\\d{4}-\\d{2}-\\d{2})?$"`
	Search  string `json:"search" desc:"Text to look for in the action, the record and its label; with pii:read, people's emails too" max:"100"`
	Cursor  string `json:"cursor" desc:"The next value of the previous page, for the page after it" max:"200"`
	Limit   int    `json:"limit" desc:"Most entries to return (default 50)" min:"0" max:"200"`
}

func day(s string, end bool) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil, ArgError{"Dates are YYYY-MM-DD"}
	}
	if end {
		t = t.AddDate(0, 0, 1)
	}
	return &t, nil
}

func auditTools() []*Op {
	return []*Op{
		tool("get_audit_log", "Read the audit log", core.PermAuditRead, read,
			"The team's audit log, newest first: who changed what (only the fields that changed; personal details "+
				"show as \"changed\"), who exported results or watched recordings, and token calls. One bulk action is one entry. "+
				"Without pii:read, people are shown by pseudonym. Pass next as cursor for older entries.",
			func(x *Ctx, in *auditLogArgs) (any, error) {
				from, err := day(in.From, false)
				if err != nil {
					return nil, err
				}
				to, err := day(in.To, true)
				if err != nil {
					return nil, err
				}
				// A search would match emails; without pii:read it could
				// find out who acted.
				if in.Search != "" && x.masked() {
					return nil, core.Forbidden("Searching the audit log needs %s", core.PermPIIRead)
				}
				page, err := x.core.QueryAuditLog(x.scope, core.AuditLogFilter{
					Kind: in.Kind, Entity: in.Entity, EntityID: in.ID, Channel: in.Channel, Outcome: in.Outcome,
					From: from, To: to, Search: in.Search, Cursor: in.Cursor, Limit: limit(in.Limit, 50, 200),
				})
				if err != nil {
					return nil, err
				}
				for i := range page.Rows {
					r := &page.Rows[i]
					r.ActorEmail, r.ActorName = x.person(r.ActorEmail, r.ActorName)
					r.SubjectEmail, r.SubjectName = x.person(r.SubjectEmail, r.SubjectName)
					r.IP = ""
					if x.masked() && r.Entity == "user" {
						r.Target = ""
					}
				}
				return page, nil
			}),
	}
}
