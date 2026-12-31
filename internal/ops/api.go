package ops

import (
	"time"

	"github.com/lebmatter/invigil/internal/core"
)

// The REST API (/api/v1): the routes of the operations it shares with
// MCP, and the operations only integrations need.

// restRoutes are the REST routes of operations, by name. A {name} in a
// path is the argument of that json name; other arguments come from the
// query string (GET) or the JSON body.
var restRoutes = map[string][2]string{
	"list_categories":    {"GET", "/categories"},
	"list_questions":     {"GET", "/categories/{category}/questions"},
	"set_reading_time":   {"PUT", "/categories/{category}/reading-time"},
	"get_question":       {"GET", "/questions/{id}"},
	"question_breakdown": {"GET", "/question-breakdown"},
	"create_category":    {"POST", "/categories"},
	"create_questions":   {"POST", "/questions"},
	"update_question":    {"PATCH", "/questions/{id}"},

	"get_audit_log": {"GET", "/audit-log"},

	"list_exams":         {"GET", "/exams"},
	"get_exam":           {"GET", "/exams/{exam}"},
	"get_exam_questions": {"GET", "/exams/{exam}/questions"},
	"create_exam":        {"POST", "/exams"},
	"update_exam":        {"PATCH", "/exams/{exam}"},
	"duplicate_exam":     {"POST", "/exams/{exam}/duplicate"},

	"list_schedules":     {"GET", "/schedules"},
	"ongoing_schedules":  {"GET", "/ongoing-schedules"},
	"get_schedule":       {"GET", "/schedules/{schedule}"},
	"schedule_examiners": {"GET", "/schedules/{schedule}/examiners"},
	"create_schedule":    {"POST", "/schedules"},
	"update_schedule":    {"PATCH", "/schedules/{schedule}"},

	"schedule_candidates": {"GET", "/schedules/{schedule}/candidates"},
	"sync_candidates":     {"POST", "/schedules/{schedule}/candidates"},

	"list_submissions":    {"GET", "/schedules/{schedule}/submissions"},
	"get_submission":      {"GET", "/submissions/{submission}"},
	"grant_extra_time":    {"PUT", "/submissions/{submission}/extra-time"},
	"reassign_submission": {"PUT", "/submissions/{submission}/examiners"},

	"schedule_results":    {"GET", "/schedules/{schedule}/results"},
	"results_feed":        {"GET", "/results"},
	"certificates_feed":   {"GET", "/certificates"},
	"analytics_summary":   {"GET", "/exams/{exam}/analytics"},
	"analytics_questions": {"GET", "/exams/{exam}/analytics/questions"},
	"analytics_incidents": {"GET", "/exams/{exam}/analytics/incidents"},
}

// Page is a page of a feed: its rows, and the cursor of the next page,
// null on the last.
type Page struct {
	Data       any     `json:"data"`
	NextCursor *string `json:"next_cursor"`
}

func page(data any, next string) Page {
	if next == "" {
		return Page{Data: data}
	}
	return Page{Data: data, NextCursor: &next}
}

type feedArgs struct {
	Exam         string `json:"exam" desc:"Only this exam" max:"140"`
	Schedule     string `json:"schedule" desc:"Only this schedule" max:"140"`
	UpdatedSince string `json:"updated_since" desc:"Only rows changed at or after this time, RFC 3339" max:"40" pattern:"^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}(:\\d{2})?(\\.\\d+)?(Z|[+-]\\d{2}:\\d{2})$"`
	Cursor       string `json:"cursor" desc:"next_cursor of the page before" max:"400" pattern:"^[A-Za-z0-9_-]+$"`
	Limit        int    `json:"limit" desc:"Rows a page (default 100)" min:"0" max:"200"`
}

func (a feedArgs) filter() (core.FeedFilter, error) {
	f := core.FeedFilter{Exam: a.Exam, Schedule: a.Schedule, Cursor: a.Cursor, Limit: a.Limit}
	if a.UpdatedSince != "" {
		t, err := time.Parse(time.RFC3339Nano, a.UpdatedSince)
		if err != nil {
			return f, ArgError{"updated_since must be an RFC 3339 time"}
		}
		f.Since = &t
	}
	return f, nil
}

type certFeedArgs struct {
	Exam        string `json:"exam" desc:"Only this exam" max:"140"`
	IssuedSince string `json:"issued_since" desc:"Only certificates issued at or after this time, RFC 3339" max:"40" pattern:"^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}(:\\d{2})?(\\.\\d+)?(Z|[+-]\\d{2}:\\d{2})$"`
	Cursor      string `json:"cursor" desc:"next_cursor of the page before" max:"400" pattern:"^[A-Za-z0-9_-]+$"`
	Limit       int    `json:"limit" desc:"Rows a page (default 100)" min:"0" max:"200"`
}

type createExamArgs struct {
	examFields
}

type updateExamArgs struct {
	Exam string `json:"exam" desc:"The exam's id" req:"1" max:"140" pattern:"^[^\\x00-\\x1f\\x7f]+$"`
	examFields
}

func (a updateExamArgs) target() string { return a.Exam }

type scheduleFields struct {
	StartDateTime        *string `json:"start_date_time" desc:"When it opens, RFC 3339 (2026-03-01T10:00:00+05:30)" max:"40" pattern:"^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}(:\\d{2})?(\\.\\d+)?(Z|[+-]\\d{2}:\\d{2})$"`
	ScheduleType         *string `json:"schedule_type" desc:"Fixed: everyone starts at the start time. Flexible: each candidate starts when they like within the window" enum:"Fixed|Flexible"`
	ScheduleExpireInDays *int    `json:"schedule_expire_in_days" desc:"For Flexible: how many days the window stays open" min:"1" max:"365"`
	Badge                *string `json:"badge" desc:"A short label shown on the schedule" max:"40"`
	AnswerReview         *string `json:"answer_review" desc:"Whether candidates may review their answers once their score is shown: as the exam says, or always or never for this schedule" enum:"Exam Setting|Allow|Do Not Allow"`
}

func (f scheduleFields) input() core.ScheduleInput {
	si := core.ScheduleInput{StartDateTime: f.StartDateTime, ScheduleType: f.ScheduleType, Badge: f.Badge, AnswerReview: f.AnswerReview}
	if f.ScheduleExpireInDays != nil {
		v := core.FlexInt(*f.ScheduleExpireInDays)
		si.ScheduleExpireInDays = &v
	}
	return si
}

type createScheduleArgs struct {
	Name string `json:"name" desc:"The schedule's name, which becomes its id" req:"1" max:"140" pattern:"^[^\\x00-\\x1f\\x7f/]+$"`
	Exam string `json:"exam" desc:"The exam's id" req:"1" max:"140"`
	scheduleFields
}

func (a createScheduleArgs) target() string { return a.Name }

type updateScheduleArgs struct {
	Schedule string `json:"schedule" desc:"The schedule's id" req:"1" max:"140" pattern:"^[^\\x00-\\x1f\\x7f]+$"`
	scheduleFields
}

func (a updateScheduleArgs) target() string { return a.Schedule }

type rosterRowArgs struct {
	Email     string `json:"email" req:"1" max:"254"`
	FirstName string `json:"first_name" desc:"For a new account" max:"100"`
	LastName  string `json:"last_name" desc:"For a new account" max:"100"`
}

type syncCandidatesArgs struct {
	Schedule       string          `json:"schedule" desc:"The schedule's id" req:"1" max:"140"`
	Candidates     []rosterRowArgs `json:"candidates" desc:"The people to register" req:"1" max:"500"`
	CreateAccounts bool            `json:"create_accounts" desc:"Make candidate accounts for unknown emails (needs candidates:create)"`
}

func (a syncCandidatesArgs) target() string { return a.Schedule }

func apiOps() []*Op {
	return []*Op{
		tool("create_exam", "Create an exam", core.PermExamsWrite, write,
			"Creates an exam in the team. title, duration and question_type are needed. Publishing, payment, "+
				"certificates and proctoring stay in the studio.",
			func(x *Ctx, in *createExamArgs) (any, error) {
				if in.Title == nil || in.Duration == nil || in.QuestionType == nil {
					return nil, ArgError{"A new exam needs title, duration and question_type"}
				}
				return x.core.SaveExam(x.scope, "", in.input())
			}).apiOnly(),
		tool("update_exam", "Edit an exam", core.PermExamsWrite, idempotent,
			"Changes the fields given of one of the team's exams; the others stay.",
			func(x *Ctx, in *updateExamArgs) (any, error) {
				return x.core.SaveExam(x.scope, in.Exam, in.input())
			}).apiOnly(),

		tool("create_schedule", "Create a schedule", core.PermSchedulesWrite, write,
			"Creates a schedule (a sitting) of one of the team's exams. Examiners are set in the studio.",
			func(x *Ctx, in *createScheduleArgs) (any, error) {
				if in.StartDateTime == nil {
					return nil, ArgError{"A new schedule needs start_date_time"}
				}
				si := in.input()
				si.ScheduleName, si.Exam = in.Name, in.Exam
				return x.core.SaveSchedule(x.scope, si)
			}).apiOnly(),
		tool("update_schedule", "Edit a schedule", core.PermSchedulesWrite, idempotent,
			"Changes the fields given of one of the team's schedules; the others stay.",
			func(x *Ctx, in *updateScheduleArgs) (any, error) {
				si := in.input()
				si.Name = in.Schedule
				return x.core.SaveSchedule(x.scope, si)
			}).apiOnly(),

		tool("sync_candidates", "Register a roster", core.PermUsersWrite, idempotent,
			"Registers up to 500 people for a schedule by email. An existing account is registered if it is "+
				"an enabled candidate-only account, and never changed. With create_accounts (and candidates:create), "+
				"an unknown email gets a candidate account and is emailed a link to set its password. Each row says registered, created, already or refused. "+
				"Sending the same roster again changes nothing.",
			func(x *Ctx, in *syncCandidatesArgs) (any, error) {
				if in.CreateAccounts && !x.caller.Can(core.PermCandidatesCreate) {
					return nil, core.Forbidden("This token does not hold %s, which create_accounts needs", core.PermCandidatesCreate)
				}
				rows := make([]core.RosterRow, len(in.Candidates))
				for i, r := range in.Candidates {
					rows[i] = core.RosterRow{Email: r.Email, FirstName: r.FirstName, LastName: r.LastName}
				}
				out, err := x.core.SyncCandidates(x.scope, in.Schedule, rows, in.CreateAccounts)
				if err != nil {
					return nil, err
				}
				counts := map[string]int{core.RosterRegistered: 0, core.RosterCreated: 0, core.RosterAlready: 0, core.RosterRefused: 0}
				for _, o := range out {
					counts[o.Outcome]++
				}
				return map[string]any{"counts": counts, "rows": out}, nil
			}).apiOnly(),

		tool("results_feed", "Results feed", core.PermResultsRead, read,
			"Every finished attempt (submitted, ended or not attempted) of the team's exams, oldest change first, "+
				"for a gradebook. An attempt comes again when it changes, as when its marking is finished. "+
				"Keep next_cursor and pass it as cursor next time; changes show once a few seconds old.",
			func(x *Ctx, in *feedArgs) (any, error) {
				f, err := in.filter()
				if err != nil {
					return nil, err
				}
				rows, next, err := x.core.TeamResults(x.scope, f)
				if err != nil {
					return nil, err
				}
				for i := range rows {
					rows[i].Candidate, rows[i].CandidateName = x.person(rows[i].Candidate, rows[i].CandidateName)
				}
				return page(rows, next), nil
			}).apiOnly(),
		tool("certificates_feed", "Certificates feed", core.PermResultsRead, read,
			"The certificates issued for the team's exams, oldest first, each with the link that verifies it.",
			func(x *Ctx, in *certFeedArgs) (any, error) {
				f, err := feedArgs{Exam: in.Exam, UpdatedSince: in.IssuedSince, Cursor: in.Cursor, Limit: in.Limit}.filter()
				if err != nil {
					return nil, err
				}
				rows, next, err := x.core.TeamCertificates(x.scope, f)
				if err != nil {
					return nil, err
				}
				for i := range rows {
					rows[i].Candidate, rows[i].CandidateName = x.person(rows[i].Candidate, rows[i].CandidateName)
				}
				return page(rows, next), nil
			}).apiOnly(),
	}
}
