package ops

import (
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// Schedules, their candidates, submissions, results and evaluations.

type scheduleArgs struct {
	Schedule string `json:"schedule" desc:"The schedule's id (its name)" req:"1" max:"140" pattern:"^[^\\x00-\\x1f\\x7f]+$"`
}

func (a scheduleArgs) target() string { return a.Schedule }

type listSchedulesArgs struct {
	Exam string `json:"exam" desc:"Only this exam's schedules; leave out for all of the team's" max:"140"`
}

func (a listSchedulesArgs) target() string { return a.Exam }

type saveScheduleArgs struct {
	Schedule             string  `json:"schedule" desc:"The schedule's id to edit; leave out to create one" max:"140"`
	Name                 string  `json:"name" desc:"For a new schedule: its name, which becomes its id" max:"140"`
	Exam                 string  `json:"exam" desc:"For a new schedule: the exam's id" max:"140"`
	StartDateTime        *string `json:"start_date_time" desc:"When it opens, RFC 3339 (2026-03-01T10:00:00+05:30)" max:"40" pattern:"^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}(:\\d{2})?(\\.\\d+)?(Z|[+-]\\d{2}:\\d{2})$"`
	ScheduleType         *string `json:"schedule_type" desc:"Fixed: everyone starts at the start time. Flexible: each candidate starts when they like within the window" enum:"Fixed|Flexible"`
	ScheduleExpireInDays *int    `json:"schedule_expire_in_days" desc:"For Flexible: how many days the window stays open" min:"1" max:"365"`
	Badge                *string `json:"badge" desc:"A short label shown on the schedule" max:"40"`
	AnswerReview         *string `json:"answer_review" desc:"Whether candidates may review their answers once their score is shown: as the exam says, or always or never for this schedule" enum:"Exam Setting|Allow|Do Not Allow"`
}

func (a saveScheduleArgs) target() string {
	if a.Schedule != "" {
		return a.Schedule
	}
	return a.Name
}

func scheduleTools() []*Op {
	return []*Op{
		tool("list_schedules", "List schedules", core.PermSchedulesRead, read,
			"The team's schedules (sittings of its exams), with status and candidate count.",
			func(x *Ctx, in *listSchedulesArgs) (any, error) {
				return x.core.QuerySchedules(x.scope, in.Exam)
			}),
		tool("get_schedule", "Get a schedule", core.PermSchedulesRead, read,
			"One schedule.",
			func(x *Ctx, in *scheduleArgs) (any, error) {
				return x.core.ViewSchedule(x.scope, in.Schedule)
			}),
		tool("ongoing_schedules", "List ongoing schedules", core.PermSchedulesRead, read,
			"The team's schedules that are open right now.",
			func(x *Ctx, _ *none) (any, error) {
				return x.core.OngoingSchedules(x.scope)
			}),
		tool("schedule_examiners", "List a schedule's examiners", core.PermSchedulesRead, read,
			"The proctors and evaluators of a schedule.",
			func(x *Ctx, in *scheduleArgs) (any, error) {
				return x.core.ScheduleExaminers(x.scope, in.Schedule)
			}),

		tool("save_schedule", "Create or edit a schedule", core.PermSchedulesWrite, write,
			"Creates a schedule of one of the team's exams (give name, exam and start_date_time) or changes "+
				"the fields given of one. Examiners and batches are set in the studio.",
			func(x *Ctx, in *saveScheduleArgs) (any, error) {
				if in.Schedule == "" && (in.Name == "" || in.Exam == "" || in.StartDateTime == nil) {
					return nil, ArgError{"A new schedule needs name, exam and start_date_time"}
				}
				si := core.ScheduleInput{Name: in.Schedule, ScheduleName: in.Name, Exam: in.Exam,
					StartDateTime: in.StartDateTime, ScheduleType: in.ScheduleType, Badge: in.Badge, AnswerReview: in.AnswerReview}
				if in.ScheduleExpireInDays != nil {
					v := core.FlexInt(*in.ScheduleExpireInDays)
					si.ScheduleExpireInDays = &v
				}
				return x.core.SaveSchedule(x.scope, si)
			}),
	}
}

type addCandidatesArgs struct {
	Schedule string   `json:"schedule" desc:"The schedule's id" req:"1" max:"140"`
	Emails   []string `json:"emails" desc:"Emails of people who already have an account" req:"1" max:"200" itemmax:"254"`
}

func (a addCandidatesArgs) target() string { return a.Schedule }

// candidateRow is a schedule's candidate as the users tools show it.
type candidateRow struct {
	Submission string  `json:"submission"`
	Candidate  string  `json:"candidate"`
	Name       string  `json:"name,omitempty"`
	Status     string  `json:"status"`
	Batch      *string `json:"batch"`
}

func candidateTools() []*Op {
	return []*Op{
		tool("schedule_candidates", "List a schedule's candidates", core.PermUsersRead, read,
			"Who is registered for a schedule, and how far each has got.",
			func(x *Ctx, in *scheduleArgs) (any, error) {
				list, err := x.core.ScheduleCandidates(x.scope, in.Schedule)
				if err != nil {
					return nil, err
				}
				out := make([]candidateRow, len(list))
				for i, c := range list {
					email, name := x.person(c.Candidate, c.CandidateName)
					out[i] = candidateRow{Submission: c.ID, Candidate: email, Name: name, Status: c.Status, Batch: c.Batch}
				}
				return out, nil
			}),
		tool("add_candidates", "Register candidates", core.PermUsersWrite, write,
			"Registers people for a schedule by email. They must already have an account and be candidates "+
				"only: staff accounts and unknown emails are reported back, not registered.",
			func(x *Ctx, in *addCandidatesArgs) (any, error) {
				ok, refused := []string{}, []string{}
				for _, e := range in.Emails {
					u, err := x.core.GetUserByEmail(e)
					if err != nil || !u.Enabled || !u.OnlyCandidate() {
						if err != nil && core.ErrCode(err) >= 500 {
							return nil, err
						}
						refused = append(refused, e)
						continue
					}
					ok = append(ok, u.Email)
				}
				res := core.RegisterResult{InvalidUsers: []string{}}
				if len(ok) > 0 {
					var err error
					if res, err = x.core.AddCandidates(x.scope, in.Schedule, ok, ""); err != nil {
						return nil, err
					}
				} else if _, err := x.core.GetSchedule(x.scope, in.Schedule); err != nil {
					return nil, err
				}
				res.InvalidUsers = append(res.InvalidUsers, refused...)
				return res, nil
			}),
	}
}

type submissionArgs struct {
	Submission string `json:"submission" desc:"The submission's id" req:"1" max:"64" pattern:"^[A-Za-z0-9_-]+$"`
}

func (a submissionArgs) target() string { return a.Submission }

type extraTimeArgs struct {
	Submission string `json:"submission" desc:"The submission's id" req:"1" max:"64" pattern:"^[A-Za-z0-9_-]+$"`
	Minutes    int    `json:"minutes" desc:"Extra minutes in all (replaces what was given before)" min:"0" max:"60"`
}

func (a extraTimeArgs) target() string { return a.Submission }

type reassignArgs struct {
	Submission string `json:"submission" desc:"The submission's id" req:"1" max:"64" pattern:"^[A-Za-z0-9_-]+$"`
	Proctor    string `json:"proctor" desc:"Email of one of the schedule's proctors; leave out to keep" max:"254"`
	Evaluator  string `json:"evaluator" desc:"Email of one of the schedule's evaluators; leave out to keep" max:"254"`
}

func (a reassignArgs) target() string { return a.Submission }

// submissionView is one attempt as the submissions tools show it.
type submissionView struct {
	ID                  string  `json:"id"`
	Schedule            string  `json:"schedule"`
	Exam                string  `json:"exam"`
	ExamTitle           string  `json:"exam_title,omitempty"`
	Candidate           string  `json:"candidate"`
	Name                string  `json:"name,omitempty"`
	Status              string  `json:"status"`
	StartedAt           any     `json:"started_at"`
	SubmittedAt         any     `json:"submitted_at"`
	AdditionalTimeGiven int     `json:"additional_time_given"`
	TotalMarks          float64 `json:"total_marks"`
	OutOf               int     `json:"out_of,omitempty"`
	ResultStatus        string  `json:"result_status"`
	EvaluationStatus    string  `json:"evaluation_status"`
	WarningCount        int     `json:"warning_count"`
	AttentionScore      int     `json:"attention_score"`
	AssignedProctor     *string `json:"assigned_proctor"`
	AssignedEvaluator   *string `json:"assigned_evaluator"`
}

func (x *Ctx) submissionView(s *models.Submission) submissionView {
	email, name := x.person(s.Candidate, s.CandidateName)
	return submissionView{
		ID: s.ID, Schedule: s.ScheduleID, Exam: s.ExamID, Candidate: email, Name: name, Status: s.Status,
		StartedAt: s.ExamStartedTime, SubmittedAt: s.ExamSubmittedTime, AdditionalTimeGiven: s.AdditionalTimeGiven,
		TotalMarks: s.TotalMarks, ResultStatus: s.ResultStatus, EvaluationStatus: s.EvaluationStatus,
		WarningCount: s.WarningCount, AttentionScore: s.AttentionScore,
		AssignedProctor: s.AssignedProctor, AssignedEvaluator: s.AssignedEvaluator,
	}
}

// ownSubmission checks that a submission is of the token's team before a
// tool that works by user, not by scope, touches it.
func (x *Ctx) ownSubmission(id string) error {
	return x.core.SubmissionInTeam(id, x.team())
}

func submissionTools() []*Op {
	return []*Op{
		tool("list_submissions", "List a schedule's attempts", core.PermSubmissionsRead, read,
			"Every attempt at a schedule: status, marks, result and who proctors and evaluates it.",
			func(x *Ctx, in *scheduleArgs) (any, error) {
				list, err := x.core.ScheduleCandidates(x.scope, in.Schedule)
				if err != nil {
					return nil, err
				}
				out := make([]submissionView, len(list))
				for i, c := range list {
					email, name := x.person(c.Candidate, c.CandidateName)
					out[i] = submissionView{ID: c.ID, Schedule: in.Schedule, Candidate: email, Name: name, Status: c.Status,
						TotalMarks: c.TotalMarks, OutOf: c.ExamTotalMarks, ResultStatus: c.ResultStatus,
						AssignedProctor: c.AssignedProctor, AssignedEvaluator: c.AssignedEvaluator}
				}
				return out, nil
			}),
		tool("get_submission", "Get an attempt", core.PermSubmissionsRead, read,
			"One attempt: times, marks, result, warnings and attention score. Recordings and photos are not available here.",
			func(x *Ctx, in *submissionArgs) (any, error) {
				d, err := x.core.SubmissionDetailIn(x.scope, in.Submission)
				if err != nil {
					return nil, err
				}
				v := x.submissionView(d.Submission)
				v.ExamTitle, v.OutOf = d.ExamTitle, d.ExamTotalMarks
				return v, nil
			}),

		tool("grant_extra_time", "Grant extra time", core.PermSubmissionsWrite, idempotent,
			"Sets the extra minutes (up to 60) of an attempt that is registered or under way.",
			func(x *Ctx, in *extraTimeArgs) (any, error) {
				s, err := x.core.GrantExtraTimeIn(x.scope, in.Submission, in.Minutes)
				if err != nil {
					return nil, err
				}
				return x.submissionView(s), nil
			}),
		tool("reassign_submission", "Reassign an attempt", core.PermSubmissionsWrite, idempotent,
			"Gives an attempt to another of its schedule's proctors and/or evaluators.",
			func(x *Ctx, in *reassignArgs) (any, error) {
				if in.Proctor == "" && in.Evaluator == "" {
					return nil, ArgError{"Give proctor, evaluator or both"}
				}
				if err := x.ownSubmission(in.Submission); err != nil {
					return nil, err
				}
				s, err := x.core.Reassign(x.scope, in.Submission, in.Proctor, in.Evaluator)
				if err != nil {
					return nil, err
				}
				return x.submissionView(s), nil
			}),
	}
}

type analyticsArgs struct {
	Exam     string `json:"exam" desc:"The exam's id" req:"1" max:"140"`
	Schedule string `json:"schedule" desc:"Only this schedule; leave out for every schedule of the exam" max:"140"`
}

func (a analyticsArgs) target() string { return a.Exam }

// resultRow is one candidate's result.
type resultRow struct {
	Submission  string  `json:"submission"`
	Candidate   string  `json:"candidate"`
	Name        string  `json:"name,omitempty"`
	Status      string  `json:"status"`
	Result      string  `json:"result"`
	Marks       float64 `json:"marks"`
	OutOf       int     `json:"out_of"`
	Certificate *string `json:"certificate"`
}

func resultTools() []*Op {
	return []*Op{
		tool("schedule_results", "List a schedule's results", core.PermResultsRead, read,
			"Each candidate's status, result and marks in a schedule.",
			func(x *Ctx, in *scheduleArgs) (any, error) {
				list, err := x.core.ScheduleCandidates(x.scope, in.Schedule)
				if err != nil {
					return nil, err
				}
				out := make([]resultRow, len(list))
				for i, c := range list {
					email, name := x.person(c.Candidate, c.CandidateName)
					out[i] = resultRow{Submission: c.ID, Candidate: email, Name: name, Status: c.Status, Result: c.ResultStatus,
						Marks: c.TotalMarks, OutOf: c.ExamTotalMarks, Certificate: c.IssuedCertificate}
				}
				return out, nil
			}),
		tool("analytics_summary", "Summarise an exam's results", core.PermResultsRead, read,
			"Submissions, passes, fails, pass rate, scores and their spread, for an exam or one schedule.",
			func(x *Ctx, in *analyticsArgs) (any, error) {
				return x.core.AnalyticsSummary(x.scope, in.Exam, in.Schedule)
			}),
		tool("analytics_questions", "Question statistics", core.PermResultsRead, read,
			"Per question: attempts, how many got it right, and how well it tells strong candidates from weak ones.",
			func(x *Ctx, in *analyticsArgs) (any, error) {
				return x.core.AnalyticsQuestions(x.scope, in.Exam, in.Schedule)
			}),
		tool("analytics_incidents", "Proctoring incidents", core.PermResultsRead, read,
			"How many warnings of each kind were raised, and per candidate.",
			func(x *Ctx, in *analyticsArgs) (any, error) {
				st, err := x.core.AnalyticsIncidents(x.scope, in.Exam, in.Schedule)
				if err != nil {
					return nil, err
				}
				for i := range st.Candidates {
					c := &st.Candidates[i]
					c.Candidate, c.CandidateName = x.person(c.Candidate, c.CandidateName)
				}
				return st, nil
			}),
	}
}

type marksArgs struct {
	Submission string  `json:"submission" desc:"The submission's id" req:"1" max:"64" pattern:"^[A-Za-z0-9_-]+$"`
	Question   string  `json:"question" desc:"The question's id (exam_question in evaluation_answers)" req:"1" max:"140"`
	Marks      float64 `json:"marks" desc:"Marks for the answer, up to the question's" min:"0" max:"100"`
	Feedback   string  `json:"feedback" desc:"What the candidate is told about the answer" max:"5000"`
}

func (a marksArgs) target() string { return a.Submission }

func scoreView(s core.Score) map[string]any {
	return map[string]any{"total_marks": s.TotalMarks, "evaluation_status": s.EvaluationStatus, "result_status": s.ResultStatus}
}

func evaluationTools() []*Op {
	return []*Op{
		tool("pending_evaluations", "List papers to evaluate", core.PermEvaluationsRead, read,
			"The team's submitted papers assigned to you that still need marking.",
			func(x *Ctx, _ *none) (any, error) {
				items, err := x.core.EvaluatorPending(x.caller.User)
				if err != nil {
					return nil, err
				}
				out := []core.EvalItem{}
				ours := map[string]bool{}
				for _, it := range items {
					ok, seen := ours[it.ExamID]
					if !seen {
						_, err := x.core.ViewExam(x.scope, it.ExamID)
						ok = err == nil
						ours[it.ExamID] = ok
					}
					if ok {
						out = append(out, it)
					}
				}
				return out, nil
			}),
		tool("evaluation_answers", "Read a paper's answers", core.PermEvaluationsRead, read,
			"The questions and answers of a submitted paper, with the marks given so far.",
			func(x *Ctx, in *submissionArgs) (any, error) {
				if err := x.ownSubmission(in.Submission); err != nil {
					return nil, err
				}
				return x.core.EvaluationAnswers(x.caller.User, in.Submission)
			}),

		tool("save_marks", "Mark an answer", core.PermEvaluationsWrite, idempotent,
			"Gives marks and feedback for one answer of a paper you evaluate.",
			func(x *Ctx, in *marksArgs) (any, error) {
				if err := x.ownSubmission(in.Submission); err != nil {
					return nil, err
				}
				s, err := x.core.SaveMarks(x.caller.User, in.Submission, in.Question, in.Marks, in.Feedback)
				if err != nil {
					return nil, err
				}
				return scoreView(s), nil
			}),
		tool("finish_evaluation", "Finish evaluating a paper", core.PermEvaluationsWrite, write,
			"Marks a paper as evaluated once every answer that needs marks has them; the result is then final.",
			func(x *Ctx, in *submissionArgs) (any, error) {
				if err := x.ownSubmission(in.Submission); err != nil {
					return nil, err
				}
				s, err := x.core.FinishEvaluation(x.caller.User, in.Submission)
				if err != nil {
					return nil, err
				}
				return scoreView(s), nil
			}),
	}
}
