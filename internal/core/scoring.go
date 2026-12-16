package core

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// GradeChoice auto-grades an answer to a Choices question. The answer is a
// comma-separated list of option numbers ("2" or "1,3"). It is correct only
// when it names exactly the correct options.
func GradeChoice(q *models.Question, answer string) (correct bool, mark float64) {
	if answer == "" {
		return false, 0
	}
	given := strings.Split(answer, ",")
	sort.Strings(given)

	var want []string
	for i, ok := range q.Correct() {
		if ok {
			want = append(want, string(rune('1'+i)))
		}
	}
	if strings.Join(given, ",") != strings.Join(want, ",") {
		return false, 0
	}
	return true, float64(q.Mark)
}

// NormalizeChoiceAnswer validates a Choices answer and returns it sorted
// and de-duplicated. Each part must be the number of an option that exists;
// a single-answer question takes at most one.
func NormalizeChoiceAnswer(q *models.Question, answer string) (string, error) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return "", nil
	}
	opts := q.Options()
	seen := map[string]bool{}
	var out []string
	for _, p := range strings.Split(answer, ",") {
		p = strings.TrimSpace(p)
		if len(p) != 1 || p[0] < '1' || p[0] > '4' || opts[p[0]-'1'] == "" && q.OptionImages()[p[0]-'1'] == "" {
			return "", Invalid("Invalid answer")
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) > 1 && !q.Multiple {
		return "", Invalid("This question takes a single answer")
	}
	sort.Strings(out)
	return strings.Join(out, ","), nil
}

// Score is the outcome of a submission computed from its answers.
type Score struct {
	TotalMarks       float64
	EvaluationStatus string
	ResultStatus     string
}

// ScoreAnswers totals a paper. Auto-graded marks count when correct,
// evaluator marks count once given. The candidate has passed as soon as the
// marks reach the pass mark, and has failed only when nothing is left to
// evaluate; until then the result is open (NA).
func ScoreAnswers(exam *models.Exam, answers []models.Answer) Score {
	var total float64
	pending := 0
	for _, a := range answers {
		switch a.EvaluationStatus {
		case models.AnswerAuto:
			if a.IsCorrect {
				total += a.Mark
			}
		case models.AnswerDone:
			total += a.Mark
		case models.AnswerPending:
			pending++
		}
	}

	s := Score{TotalMarks: total, EvaluationStatus: models.EvalNA, ResultStatus: models.ResultNA}
	passMark := float64(exam.TotalMarks) * exam.PassPercentage / 100
	switch {
	case total >= passMark:
		s.ResultStatus = models.ResultPassed
	case pending == 0:
		s.ResultStatus = models.ResultFailed
	}
	if pending > 0 {
		s.EvaluationStatus = models.EvalPending
	}
	return s
}

// Attention score weights and tolerances.
const (
	awayWeight       = 0.45
	changesWeight    = 0.30
	distractedWeight = 0.25

	maxAwayPercent       = 5.0  // of the time with no face in view
	maxChangesPerHour    = 3.0  // face count changes
	maxDistractedPercent = 20.0 // of the time looking away
)

// AttentionScore rates 0–100 how attentive a candidate was, from the
// proctoring counters accumulated over the time they have been in the exam.
// Each measure is free up to a tolerance and penalised beyond it.
func AttentionScore(elapsed time.Duration, awaySeconds, distractedSeconds float64, faceChanges int) int {
	secs := elapsed.Seconds()
	if secs <= 0 {
		return 0
	}
	awayPct := awaySeconds / secs * 100
	distractedPct := distractedSeconds / secs * 100
	changesPerHour := float64(faceChanges) / (secs / 3600)

	away := math.Max(0, 100-math.Max(0, awayPct-maxAwayPercent)*5)
	changes := math.Max(0, 100-math.Max(0, changesPerHour-maxChangesPerHour)*15)
	distracted := math.Max(0, 100-math.Max(0, distractedPct-maxDistractedPercent)*2)

	return int(math.Round(away*awayWeight + changes*changesWeight + distracted*distractedWeight))
}
