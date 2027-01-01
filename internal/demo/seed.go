package demo

import (
	"fmt"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The schedules of the demo site.
const (
	// OpenSchedule is the exam every guest is registered for.
	OpenSchedule = "World Capitals, open now"
	// CameraSchedule is open too, for guests who register for it.
	CameraSchedule   = "Earth and Space with camera, open now"
	finishedSchedule = "Earth and Space, last week"
	markingSchedule  = "World Capitals, yesterday"
	upcomingSchedule = "World Capitals, next round"

	team  = "Geography"
	batch = "Spring intake"
	// demoTraining is the demo training's key: the seed imports it.
	demoTraining = "training_infosec"
	partner      = "Horizon Learning"
)

var all = core.Scope{All: true}

// people are the sample candidates, with how many of the five questions
// each gets right (last week, yesterday). -1 means they did not turn up.
var people = []struct {
	first, last string
	earth       int
	world       int
}{
	{"Asha", "Verma", 5, 5},
	{"Liam", "Carter", 4, 4},
	{"Mei", "Tanaka", 5, 3},
	{"Omar", "Haddad", 3, 4},
	{"Sofia", "Rossi", 4, 2},
	{"Noah", "Jensen", 2, 5},
	{"Priya", "Nair", 1, -1},
	{"Lucas", "Moreau", -1, 3},
}

func ptr[T any](v T) *T { return &v }

// seeder makes the sample content through the same calls the site makes,
// on a clock it moves from a week ago to now, so what it leaves behind is
// what a site that had been in use would hold.
type seeder struct {
	co    *core.Core
	clock *Clock
	now   time.Time
	users []*models.User
	examiner,
	manager *models.User
}

// Seed fills an empty site. co must run on clock, which is left at now.
func Seed(co *core.Core, clock *Clock, now time.Time) error {
	s := &seeder{co: co, clock: clock, now: now}
	clock.set(now.AddDate(0, 0, -8))
	if err := co.InstallDefaultEmailTemplates(); err != nil {
		return wrap("email templates", err)
	}
	if err := co.InstallDefaultCertificateTemplate(); err != nil {
		return wrap("certificate templates", err)
	}
	if err := s.accounts(); err != nil {
		return wrap("accounts", err)
	}
	earth, world, err := s.exams()
	if err != nil {
		return wrap("exams", err)
	}
	if err := s.quizzes(); err != nil {
		return wrap("quizzes", err)
	}

	hour := now.Truncate(time.Hour)
	if err := s.sitting(finishedSchedule, earth, hour.AddDate(0, 0, -7), func(i int) int { return people[i].earth }); err != nil {
		return wrap(finishedSchedule, err)
	}
	if _, err := co.IssueCertificates(all, finishedSchedule); err != nil {
		return wrap("certificates", err)
	}
	if err := s.sitting(markingSchedule, world, hour.AddDate(0, 0, -1), func(i int) int { return people[i].world }); err != nil {
		return wrap(markingSchedule, err)
	}
	if err := s.mark(markingSchedule, 2); err != nil {
		return wrap("marking", err)
	}
	if _, err := co.IssueCertificates(all, markingSchedule); err != nil {
		return wrap("certificates", err)
	}

	clock.set(now)
	// The exam page shows the schedule that opened last, so a guest who
	// registers for the camera exam too is given that one.
	for _, x := range []struct {
		name, exam string
		start      time.Time
	}{{OpenSchedule, world, hour.Add(-time.Hour)}, {CameraSchedule, earth, hour}} {
		if err := s.schedule(x.name, x.exam, x.start, models.ScheduleFlexible); err != nil {
			return wrap(x.name, err)
		}
	}
	if err := s.schedule(upcomingSchedule, world, hour.AddDate(0, 0, 3), models.ScheduleFixed); err != nil {
		return wrap(upcomingSchedule, err)
	}
	if _, err := co.AddCandidates(all, upcomingSchedule, nil, batch); err != nil {
		return wrap(upcomingSchedule, err)
	}
	if err := s.training(); err != nil {
		return wrap("training", err)
	}
	return nil
}

// training imports the demo training, publishes it with a certificate and
// open to anyone signed in, and assigns it to the batch, due in two weeks.
// Each guest is assigned it too (newGuest).
func (s *seeder) training() error {
	id, _, _, err := s.co.ImportDemoTraining(all, demoTraining)
	if err != nil {
		return err
	}
	if _, err := s.co.SaveTraining(all, core.TrainingInput{Name: id, Status: ptr(core.TrainingPublished),
		SelfEnroll: ptr(core.FlexBool(true)), EnableCertificate: ptr(core.FlexBool(true)),
		CertificateTemplate: ptr(core.DefaultCertificateTemplate)}); err != nil {
		return err
	}
	_, err = s.co.AssignTraining(all, core.AssignInput{Training: id, Batches: []string{batch}, Due: trainingDue(s.co)})
	return err
}

func (s *seeder) accounts() error {
	mk := func(email, first, last string, roles ...string) (*models.User, error) {
		return s.co.CreateUser(core.NewUser{Email: email, FirstName: first, LastName: last, Roles: roles})
	}
	if _, err := mk("admin@example.com", "Demo", "Admin", models.RoleAdmin); err != nil {
		return err
	}
	var err error
	if s.manager, err = mk("manager@example.com", "Demo", "Manager", models.RoleManager); err != nil {
		return err
	}
	if s.examiner, err = mk("examiner@example.com", "Demo", "Examiner", models.RoleProctor, models.RoleEvaluator); err != nil {
		return err
	}
	if _, err := s.co.CreateTeam(core.TeamInput{Name: team, Description: "Runs the geography and science exams"}); err != nil {
		return err
	}
	if err := s.co.AddTeamManager(team, s.manager.ID); err != nil {
		return err
	}
	// A partner, with one member, is given the Earth and Space exam.
	if _, err := s.co.CreatePartner(core.PartnerInput{Name: partner, Description: "An outside school that runs its exams on this site"}); err != nil {
		return err
	}
	p, err := mk("partner@example.com", "Demo", "Partner")
	if err != nil {
		return err
	}
	if err := s.co.AddPartnerUser(partner, p.ID); err != nil {
		return err
	}
	if _, err := s.co.CreateBatch(all, batch, "Candidates who joined this spring"); err != nil {
		return err
	}
	emails := make([]string, len(people))
	for i, p := range people {
		u, err := mk(fmt.Sprintf("candidate%d@example.com", i+1), p.first, p.last, models.RoleCandidate)
		if err != nil {
			return err
		}
		s.users = append(s.users, u)
		emails[i] = u.Email
	}
	_, err = s.co.AddBatchUsers(all, batch, emails)
	return err
}

// exams imports the two built-in demo exams and sets them up to be sat.
func (s *seeder) exams() (earth, world string, err error) {
	set := func(key string, in core.ExamInput) (string, error) {
		e, _, err := s.co.ImportDemoExam(all, key)
		if err != nil {
			return "", err
		}
		in.Team, in.IsPublic, in.EnableChat = ptr(team), ptr(core.FlexBool(true)), ptr(core.FlexBool(true))
		in.PassPercentage, in.MaxWarningCount = ptr(core.FlexFloat(60)), ptr(core.FlexInt(10))
		in.ShowResult = ptr(models.ShowAfterSubmission)
		_, err = s.co.SaveExam(all, e.ID, in)
		return e.ID, err
	}
	if earth, err = set("earth_and_space_quiz", core.ExamInput{
		Partner:               ptr(partner),
		EnableVideoProctoring: ptr(core.FlexBool(true)),
		EnableCertification:   ptr(core.FlexBool(true)),
		CertificateTemplate:   ptr(core.DefaultCertificateTemplate),
		Leaderboard:           ptr("Schedule Level"),
		LeaderboardRows:       ptr(core.FlexInt(10)),
	}); err != nil {
		return
	}
	// World Capitals is the site's own exam, and certifies too.
	world, err = set("world_capitals_quiz", core.ExamInput{
		EnableCalculator:    ptr(core.FlexBool(true)),
		EnableCertification: ptr(core.FlexBool(true)),
		CertificateTemplate: ptr(core.DefaultCertificateTemplate),
	})
	return
}

func (s *seeder) quizzes() error {
	list, err := s.co.DemoQuizzes(all)
	if err != nil {
		return err
	}
	for _, d := range list {
		id, _, _, err := s.co.ImportDemoQuiz(all, d.Key)
		if err != nil {
			return err
		}
		if _, err := s.co.SaveQuiz(all, core.QuizInput{Name: id, Status: ptr(core.QuizPublished)}); err != nil {
			return err
		}
	}
	return nil
}

// schedule makes a schedule with the demo examiner on it. A flexible one
// stays open for a month, longer than any demo runs before it is reset.
func (s *seeder) schedule(name, exam string, start time.Time, kind string) error {
	if _, err := s.co.SaveSchedule(all, core.ScheduleInput{
		ScheduleName: name, Exam: exam, StartDateTime: ptr(start.UTC().Format(time.RFC3339)),
		ScheduleType: &kind, ScheduleExpireInDays: ptr(core.FlexInt(30)),
	}); err != nil {
		return err
	}
	_, err := s.co.SetScheduleExaminers(all, name, []core.ExaminerInput{{UserID: s.examiner.ID, CanProctor: true, CanEvaluate: true}})
	return err
}

// sitting makes a schedule of the past and sits it: right says how many
// questions each of people answers correctly.
func (s *seeder) sitting(name, exam string, start time.Time, right func(i int) int) error {
	s.clock.set(start.Add(-12 * time.Hour))
	if err := s.schedule(name, exam, start, models.ScheduleFixed); err != nil {
		return err
	}
	if _, err := s.co.AddCandidates(all, name, nil, batch); err != nil {
		return err
	}
	subs, err := s.submissions(name)
	if err != nil {
		return err
	}
	qs, err := s.co.ExamQuestions(all, exam)
	if err != nil {
		return err
	}

	s.clock.set(start.Add(time.Minute))
	for i, u := range s.users {
		if right(i) < 0 {
			continue
		}
		if _, err := s.co.StartExam(u, subs[u.Email]); err != nil {
			return err
		}
	}
	s.clock.set(start.Add(4 * time.Minute))
	if err := s.chat(subs[s.users[1].Email], s.users[1]); err != nil {
		return err
	}
	for i, u := range s.users {
		if right(i) < 0 {
			continue
		}
		for n, x := range qs {
			// Not the same questions wrong for everyone.
			ok := (n+i)%len(qs) < right(i)
			q, err := s.co.GetQuestion(all, x.QuestionID)
			if err != nil {
				return err
			}
			if _, err := s.co.SubmitAnswer(u, subs[u.Email], q.ID, 0, answer(q, ok), false); err != nil {
				return err
			}
		}
	}
	for i, u := range s.users {
		if right(i) < 0 {
			continue
		}
		s.clock.set(start.Add(time.Duration(6+i) * time.Minute))
		if _, err := s.co.EndExam(u, subs[u.Email]); err != nil {
			return err
		}
	}
	// Whoever did not turn up is closed once the time is over.
	s.clock.set(start.Add(time.Hour))
	_, err = s.co.Sweep(100)
	return err
}

// answer gives a right or a wrong answer to a question.
func answer(q *models.Question, right bool) string {
	if q.Type != models.TypeChoices {
		if right {
			return q.Possibility1
		}
		return "I am not sure"
	}
	for i, ok := range q.Correct() {
		if ok == right {
			return fmt.Sprint(i + 1)
		}
	}
	return "1"
}

// chat leaves a warning and a few messages on an attempt.
func (s *seeder) chat(id string, u *models.User) error {
	for _, m := range []struct {
		from             *models.User
		text, kind, warn string
	}{
		{u, "Tab changed", models.MsgWarning, models.WarnTabChange},
		{s.examiner, "Please stay on the exam page.", models.MsgGeneral, ""},
		{u, "Sorry, a notification popped up. It will not happen again.", models.MsgGeneral, ""},
	} {
		if err := s.co.PostMessage(m.from, id, m.text, m.kind, m.warn); err != nil {
			return err
		}
	}
	return nil
}

// mark evaluates the first n papers of a schedule and leaves the others
// for visitors.
func (s *seeder) mark(schedule string, n int) error {
	subs, err := s.submissions(schedule)
	if err != nil {
		return err
	}
	for _, u := range s.users[:n] {
		if err := markPaper(s.co, s.examiner, subs[u.Email]); err != nil {
			return err
		}
	}
	return nil
}

// markPaper evaluates the typed answers of an attempt as examiner would:
// full marks for the expected answer, none for anything else.
func markPaper(co *core.Core, examiner *models.User, id string) error {
	answers, err := co.EvaluationAnswers(examiner, id)
	if err != nil {
		return err
	}
	for _, a := range answers {
		if a.EvaluationStatus != models.AnswerPending {
			continue
		}
		q, err := co.GetQuestion(all, a.QuestionID)
		if err != nil {
			return err
		}
		marks, note := 0.0, "Not the answer we were looking for."
		if a.Answer == q.Possibility1 {
			marks, note = float64(a.MaxMarks), "Correct."
		}
		if _, err := co.SaveMarks(examiner, id, a.QuestionID, marks, note); err != nil {
			return err
		}
	}
	_, err = co.FinishEvaluation(examiner, id)
	return err
}

// submissions maps the candidates of a schedule to their attempts.
func (s *seeder) submissions(schedule string) (map[string]string, error) {
	list, err := s.co.ScheduleCandidates(all, schedule)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, c := range list {
		out[c.Candidate] = c.ID
	}
	return out, nil
}
