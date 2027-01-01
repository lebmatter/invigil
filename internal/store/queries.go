package store

import (
	"reflect"

	"github.com/jmoiron/sqlx"
)

// Queries holds one prepared statement per named query in queries.sql.
type Queries struct {
	// Users.
	InsertUser           *sqlx.Stmt `query:"insert-user"`
	GetUser              *sqlx.Stmt `query:"get-user"`
	GetUserByEmail       *sqlx.Stmt `query:"get-user-by-email"`
	GetUserByOIDCSubject *sqlx.Stmt `query:"get-user-by-oidc-subject"`
	QueryUsers           *sqlx.Stmt `query:"query-users"`
	UpdateUserProfile    *sqlx.Stmt `query:"update-user-profile"`
	SetUserEnabled       *sqlx.Stmt `query:"set-user-enabled"`
	SetUserPassword      *sqlx.Stmt `query:"set-user-password"`
	SetUserOIDCSubject   *sqlx.Stmt `query:"set-user-oidc-subject"`
	TouchUserLogin       *sqlx.Stmt `query:"touch-user-login"`
	AddUserRole          *sqlx.Stmt `query:"add-user-role"`
	RemoveUserRole       *sqlx.Stmt `query:"remove-user-role"`
	DeleteUserRoles      *sqlx.Stmt `query:"delete-user-roles"`
	CountUsersWithRole   *sqlx.Stmt `query:"count-users-with-role"`

	// Password tokens.
	InsertPasswordToken      *sqlx.Stmt `query:"insert-password-token"`
	ConsumePasswordToken     *sqlx.Stmt `query:"consume-password-token"`
	PeekPasswordToken        *sqlx.Stmt `query:"peek-password-token"`
	DeleteUserPasswordTokens *sqlx.Stmt `query:"delete-user-password-tokens"`

	// Settings.
	GetSetting *sqlx.Stmt `query:"get-setting"`
	SetSetting *sqlx.Stmt `query:"set-setting"`

	// Email.
	GetEmailTemplate            *sqlx.Stmt `query:"get-email-template"`
	QueryEmailTemplates         *sqlx.Stmt `query:"query-email-templates"`
	UpsertEmailTemplate         *sqlx.Stmt `query:"upsert-email-template"`
	InsertEmailTemplateDefault  *sqlx.Stmt `query:"insert-email-template-default"`
	UpgradeEmailTemplateDefault *sqlx.Stmt `query:"upgrade-email-template-default"`
	InsertOutbox                *sqlx.Stmt `query:"insert-outbox"`
	ClaimOutbox                 *sqlx.Stmt `query:"claim-outbox"`
	MarkOutboxSent              *sqlx.Stmt `query:"mark-outbox-sent"`
	MarkOutboxFailed            *sqlx.Stmt `query:"mark-outbox-failed"`
	GetOutbox                   *sqlx.Stmt `query:"get-outbox"`
	DeferOutbox                 *sqlx.Stmt `query:"defer-outbox"`
	QueryOutbox                 *sqlx.Stmt `query:"query-outbox"`
	GetOutboxBody               *sqlx.Stmt `query:"get-outbox-body"`
	PurgeOutbox                 *sqlx.Stmt `query:"purge-outbox"`
	ClaimExamReminders          *sqlx.Stmt `query:"claim-exam-reminders"`
	SkipExamReminder            *sqlx.Stmt `query:"skip-exam-reminder"`
	ResetExamReminders          *sqlx.Stmt `query:"reset-exam-reminders"`

	InsertUserImport     *sqlx.Stmt `query:"insert-user-import"`
	InsertFinishedImport *sqlx.Stmt `query:"insert-finished-import"`
	QueryBulkImports     *sqlx.Stmt `query:"query-bulk-imports"`
	GetBulkImport        *sqlx.Stmt `query:"get-bulk-import"`
	GetUserImport        *sqlx.Stmt `query:"get-user-import"`
	GetLatestUserImport  *sqlx.Stmt `query:"get-latest-user-import"`
	GetBatchUserImport   *sqlx.Stmt `query:"get-batch-user-import"`
	ClaimUserImport      *sqlx.Stmt `query:"claim-user-import"`
	AdvanceUserImport    *sqlx.Stmt `query:"advance-user-import"`
	ReleaseUserImport    *sqlx.Stmt `query:"release-user-import"`
	FinishUserImport     *sqlx.Stmt `query:"finish-user-import"`

	// Partners.
	InsertPartner     *sqlx.Stmt `query:"insert-partner"`
	UpdatePartner     *sqlx.Stmt `query:"update-partner"`
	GetPartner        *sqlx.Stmt `query:"get-partner"`
	QueryPartners     *sqlx.Stmt `query:"query-partners"`
	DeletePartner     *sqlx.Stmt `query:"delete-partner"`
	GetPartnerUserIDs *sqlx.Stmt `query:"get-partner-user-ids"`
	AddPartnerUser    *sqlx.Stmt `query:"add-partner-user"`
	RemovePartnerUser *sqlx.Stmt `query:"remove-partner-user"`

	// Exam teams.
	InsertTeam        *sqlx.Stmt `query:"insert-team"`
	UpdateTeam        *sqlx.Stmt `query:"update-team"`
	GetTeam           *sqlx.Stmt `query:"get-team"`
	QueryTeams        *sqlx.Stmt `query:"query-teams"`
	DeleteTeam        *sqlx.Stmt `query:"delete-team"`
	DeleteTeamShares  *sqlx.Stmt `query:"delete-team-shares"`
	InsertTeamShare   *sqlx.Stmt `query:"insert-team-share"`
	GetTeamManagers   *sqlx.Stmt `query:"get-team-managers"`
	AddTeamManager    *sqlx.Stmt `query:"add-team-manager"`
	RemoveTeamManager *sqlx.Stmt `query:"remove-team-manager"`

	// Question categories.
	InsertCategory       *sqlx.Stmt `query:"insert-category"`
	GetCategory          *sqlx.Stmt `query:"get-category"`
	QueryCategories      *sqlx.Stmt `query:"query-categories"`
	QueryAdminCategories *sqlx.Stmt `query:"query-admin-categories"`
	UpdateCategory       *sqlx.Stmt `query:"update-category"`
	SetCategoryTeam      *sqlx.Stmt `query:"set-category-team"`
	RenameCategory       *sqlx.Stmt `query:"rename-category"`
	DeleteCategory       *sqlx.Stmt `query:"delete-category"`

	// Questions.
	InsertQuestion         *sqlx.NamedStmt `query:"insert-question"`
	UpdateQuestion         *sqlx.NamedStmt `query:"update-question"`
	GetQuestion            *sqlx.Stmt      `query:"get-question"`
	QueryCategoryQuestions *sqlx.Stmt      `query:"query-category-questions"`
	QueryAdminQuestions    *sqlx.Stmt      `query:"query-admin-questions"`
	DeleteQuestion         *sqlx.Stmt      `query:"delete-question"`
	MoveQuestion           *sqlx.Stmt      `query:"move-question"`
	GetQuestionsByIDs      *sqlx.Stmt      `query:"get-questions-by-ids"`
	GetHelpQuiz            *sqlx.Stmt      `query:"get-help-quiz"`
	DeleteHelpQuiz         *sqlx.Stmt      `query:"delete-help-quiz"`
	InsertHelpQuiz         *sqlx.Stmt      `query:"insert-help-quiz"`
	PickQuestionIDs        *sqlx.Stmt      `query:"pick-question-ids"`
	QueryCategoryBreakdown *sqlx.Stmt      `query:"query-category-breakdown"`

	// Exams.
	InsertExam                 *sqlx.NamedStmt `query:"insert-exam"`
	UpdateExam                 *sqlx.NamedStmt `query:"update-exam"`
	GetExam                    *sqlx.Stmt      `query:"get-exam"`
	QueryDemoExams             *sqlx.Stmt      `query:"query-demo-exams"`
	ExamIDExists               *sqlx.Stmt      `query:"exam-id-exists"`
	QueryExams                 *sqlx.Stmt      `query:"query-exams"`
	QueryAdminExams            *sqlx.Stmt      `query:"query-admin-exams"`
	DeleteExam                 *sqlx.Stmt      `query:"delete-exam"`
	GetExamCategorySettings    *sqlx.Stmt      `query:"get-exam-category-settings"`
	DeleteExamCategorySettings *sqlx.Stmt      `query:"delete-exam-category-settings"`
	InsertExamCategorySetting  *sqlx.Stmt      `query:"insert-exam-category-setting"`
	GetExamQuestions           *sqlx.Stmt      `query:"get-exam-questions"`
	DeleteExamQuestions        *sqlx.Stmt      `query:"delete-exam-questions"`
	InsertExamQuestion         *sqlx.Stmt      `query:"insert-exam-question"`
	DeleteExamQuestion         *sqlx.Stmt      `query:"delete-exam-question"`
	AddExamQuestion            *sqlx.Stmt      `query:"add-exam-question"`
	QueryExamQuestionOptions   *sqlx.Stmt      `query:"query-exam-question-candidates"`
	SetExamTotals              *sqlx.Stmt      `query:"set-exam-totals"`
	CountExamQuestions         *sqlx.Stmt      `query:"count-exam-questions"`
	ExamHasOpenPapers          *sqlx.Stmt      `query:"exam-has-open-papers"`

	// Schedules.
	InsertSchedule                   *sqlx.Stmt `query:"insert-schedule"`
	UpdateSchedule                   *sqlx.Stmt `query:"update-schedule"`
	GetSchedule                      *sqlx.Stmt `query:"get-schedule"`
	ReserveMediaBytes                *sqlx.Stmt `query:"reserve-media-bytes"`
	ListRecordingsDue                *sqlx.Stmt `query:"list-recordings-due"`
	StoredRecordingBytes             *sqlx.Stmt `query:"stored-recording-bytes"`
	EnsureAppSecret                  *sqlx.Stmt `query:"ensure-app-secret"`
	GetAppSecret                     *sqlx.Stmt `query:"get-app-secret"`
	ClaimUpload                      *sqlx.Stmt `query:"claim-upload"`
	ReleaseUpload                    *sqlx.Stmt `query:"release-upload"`
	DeleteExpiredUploadClaims        *sqlx.Stmt `query:"delete-expired-upload-claims"`
	MarkRecordingsPurged             *sqlx.Stmt `query:"mark-recordings-purged"`
	UpcomingRecordingMinutes         *sqlx.Stmt `query:"upcoming-recording-minutes"`
	GetScheduleByUUID                *sqlx.Stmt `query:"get-schedule-by-uuid"`
	QuerySchedules                   *sqlx.Stmt `query:"query-schedules"`
	DeleteSchedule                   *sqlx.Stmt `query:"delete-schedule"`
	GetScheduleExaminers             *sqlx.Stmt `query:"get-schedule-examiners"`
	DeleteScheduleExaminers          *sqlx.Stmt `query:"delete-schedule-examiners"`
	InsertScheduleExaminer           *sqlx.Stmt `query:"insert-schedule-examiner"`
	GetScheduleBatches               *sqlx.Stmt `query:"get-schedule-batches"`
	DeleteScheduleBatches            *sqlx.Stmt `query:"delete-schedule-batches"`
	InsertScheduleBatch              *sqlx.Stmt `query:"insert-schedule-batch"`
	QueryAutoAssignSchedulesForBatch *sqlx.Stmt `query:"query-auto-assign-schedules-for-batch"`

	// Batches.
	InsertBatch     *sqlx.Stmt `query:"insert-batch"`
	UpdateBatch     *sqlx.Stmt `query:"update-batch"`
	GetBatch        *sqlx.Stmt `query:"get-batch"`
	QueryBatches    *sqlx.Stmt `query:"query-batches"`
	DeleteBatch     *sqlx.Stmt `query:"delete-batch"`
	GetBatchUsers   *sqlx.Stmt `query:"get-batch-users"`
	AddBatchUser    *sqlx.Stmt `query:"add-batch-user"`
	RemoveBatchUser *sqlx.Stmt `query:"remove-batch-user"`

	// Submissions: registration.
	InsertSubmission          *sqlx.Stmt `query:"insert-submission"`
	QueryPublicSchedules      *sqlx.Stmt `query:"query-public-schedules"`
	QueryProctorSubmissions   *sqlx.Stmt `query:"query-proctor-submissions"`
	QueryProctorUpcoming      *sqlx.Stmt `query:"query-proctor-upcoming"`
	QueryArchiveSubmissions   *sqlx.Stmt `query:"query-archive-submissions"`
	QueryEvaluatorPending     *sqlx.Stmt `query:"query-evaluator-pending"`
	QueryEvaluationAnswers    *sqlx.Stmt `query:"query-evaluation-answers"`
	QueryReviewAnswers        *sqlx.Stmt `query:"query-review-answers"`
	SetAnswerMark             *sqlx.Stmt `query:"set-answer-mark"`
	SetSubmissionScore        *sqlx.Stmt `query:"set-submission-score"`
	QueryAdminSubmissions     *sqlx.Stmt `query:"query-admin-submissions"`
	GetOverviewCounts         *sqlx.Stmt `query:"get-overview-counts"`
	GetAdminCounts            *sqlx.Stmt `query:"get-admin-counts"`
	QueryLiveCounts           *sqlx.Stmt `query:"query-live-counts"`
	QueryMonitorCandidates    *sqlx.Stmt `query:"query-monitor-candidates"`
	QueryMonitorWarnings      *sqlx.Stmt `query:"query-monitor-warnings"`
	InsertPayment             *sqlx.Stmt `query:"insert-payment"`
	GetPaymentByOrder         *sqlx.Stmt `query:"get-payment-by-order"`
	MarkPaymentPaid           *sqlx.Stmt `query:"mark-payment-paid"`
	MarkPaymentFailed         *sqlx.Stmt `query:"mark-payment-failed"`
	QueryPayments             *sqlx.Stmt `query:"query-payments"`
	GetAnalyticsSummary       *sqlx.Stmt `query:"get-analytics-summary"`
	QueryAnalyticsScores      *sqlx.Stmt `query:"query-analytics-scores"`
	QueryAnalyticsAnswers     *sqlx.Stmt `query:"query-analytics-answers"`
	QueryScheduleAnswers      *sqlx.Stmt `query:"query-schedule-answers"`
	QueryAnalyticsIncidents   *sqlx.Stmt `query:"query-analytics-incidents"`
	QueryAnalyticsSchedules   *sqlx.Stmt `query:"query-analytics-schedule-comparison"`
	QueryLeaderboard          *sqlx.Stmt `query:"query-leaderboard"`
	GetLeaderboardStats       *sqlx.Stmt `query:"get-leaderboard-stats"`
	GetLeaderboardRank        *sqlx.Stmt `query:"get-leaderboard-rank"`
	SetSubmissionExtraTime    *sqlx.Stmt `query:"set-submission-extra-time"`
	QueryOpenSubmissionIDs    *sqlx.Stmt `query:"query-open-submission-ids"`
	QuerySubmittedSubIDs      *sqlx.Stmt `query:"query-submitted-submission-ids"`
	CountScheduleStatuses     *sqlx.Stmt `query:"count-schedule-statuses"`
	SetSubmissionProctor      *sqlx.Stmt `query:"set-submission-proctor"`
	SetSubmissionEvaluator    *sqlx.Stmt `query:"set-submission-evaluator"`
	GetCandidateRegistrations *sqlx.Stmt `query:"get-candidate-registrations"`
	ReactivateSubmission      *sqlx.Stmt `query:"reactivate-submission"`
	QueryScheduleCandidates   *sqlx.Stmt `query:"query-schedule-candidates"`
	CountProctorAssignments   *sqlx.Stmt `query:"count-proctor-assignments"`
	CountEvaluatorAssignments *sqlx.Stmt `query:"count-evaluator-assignments"`
	GetScheduleSubmissionIDs  *sqlx.Stmt `query:"get-schedule-submission-ids"`
	SetSubmissionExaminers    *sqlx.Stmt `query:"set-submission-examiners"`
	SearchCandidates          *sqlx.Stmt `query:"search-candidates"`

	// Submissions: taking the exam.
	GetSubmission             *sqlx.Stmt `query:"get-submission"`
	GetVideoTiles             *sqlx.Stmt `query:"get-video-tiles"`
	GetSubmissionTeam         *sqlx.Stmt `query:"get-submission-team"`
	QueryCandidateSubmissions *sqlx.Stmt `query:"query-candidate-submissions"`
	QueryDueSubmissionIDs     *sqlx.Stmt `query:"query-due-submission-ids"`
	StartSubmission           *sqlx.Stmt `query:"start-submission"`
	LockSubmission            *sqlx.Stmt `query:"lock-submission"`
	CloseSubmission           *sqlx.Stmt `query:"close-submission"`
	InsertAnswers             *sqlx.Stmt `query:"insert-answers"`
	CountAnswers              *sqlx.Stmt `query:"count-answers"`
	GetAnswer                 *sqlx.Stmt `query:"get-answer"`
	GetAnswerByQuestion       *sqlx.Stmt `query:"get-answer-by-question"`
	QueryAnswers              *sqlx.Stmt `query:"query-answers"`
	SaveAnswer                *sqlx.Stmt `query:"save-answer"`
	LastAttemptedSeq          *sqlx.Stmt `query:"last-attempted-seq"`
	InsertMessage             *sqlx.Stmt `query:"insert-message"`
	QueryMessages             *sqlx.Stmt `query:"query-messages"`
	GetTerminationNotice      *sqlx.Stmt `query:"get-termination-notice"`
	CountWarningsOfType       *sqlx.Stmt `query:"count-warnings-of-type"`
	BumpWarningCount          *sqlx.Stmt `query:"bump-warning-count"`
	AddTracking               *sqlx.Stmt `query:"add-tracking"`
	SetAttentionScore         *sqlx.Stmt `query:"set-attention-score"`
	InsertGazeSamples         *sqlx.Stmt `query:"insert-gaze-samples"`
	QueryGazeSamples          *sqlx.Stmt `query:"query-gaze-samples"`

	// Trainings.
	TrainingIDExists            *sqlx.Stmt      `query:"training-id-exists"`
	InsertTraining              *sqlx.NamedStmt `query:"insert-training"`
	UpdateTraining              *sqlx.NamedStmt `query:"update-training"`
	GetTraining                 *sqlx.Stmt      `query:"get-training"`
	GetTrainingByUUID           *sqlx.Stmt      `query:"get-training-by-uuid"`
	QueryTrainings              *sqlx.Stmt      `query:"query-trainings"`
	QueryDemoTrainings          *sqlx.Stmt      `query:"query-demo-trainings"`
	SetTrainingDemoKey          *sqlx.Stmt      `query:"set-training-demo-key"`
	DeleteTraining              *sqlx.Stmt      `query:"delete-training"`
	GetTrainingSlides           *sqlx.Stmt      `query:"get-training-slides"`
	UpsertTrainingSlide         *sqlx.NamedStmt `query:"upsert-training-slide"`
	DeleteTrainingSlidesExcept  *sqlx.Stmt      `query:"delete-training-slides-except"`
	GetTrainingQuiz             *sqlx.Stmt      `query:"get-training-quiz"`
	UpsertTrainingQuiz          *sqlx.NamedStmt `query:"upsert-training-quiz"`
	DeleteTrainingQuizExcept    *sqlx.Stmt      `query:"delete-training-quiz-except"`
	QueryTrainingAssignments    *sqlx.Stmt      `query:"query-training-assignments"`
	AssignTrainingBatch         *sqlx.Stmt      `query:"assign-training-batch"`
	AssignTrainingUser          *sqlx.Stmt      `query:"assign-training-user"`
	DeleteTrainingAssignment    *sqlx.Stmt      `query:"delete-training-assignment"`
	TrainingAssignedTo          *sqlx.Stmt      `query:"training-assigned-to"`
	TrainingEnrolled            *sqlx.Stmt      `query:"training-enrolled"`
	QueryMyTrainings            *sqlx.Stmt      `query:"query-my-trainings"`
	LatestTrainingEnrolment     *sqlx.Stmt      `query:"latest-training-enrolment"`
	InsertTrainingEnrolment     *sqlx.Stmt      `query:"insert-training-enrolment"`
	LockTrainingEnrolment       *sqlx.Stmt      `query:"lock-training-enrolment"`
	UpdateTrainingEnrolment     *sqlx.Stmt      `query:"update-training-enrolment"`
	GetTrainingSlideProgress    *sqlx.Stmt      `query:"get-training-slide-progress"`
	GetTrainingQuizAnswers      *sqlx.Stmt      `query:"get-training-quiz-answers"`
	UpsertTrainingSlideProgress *sqlx.NamedStmt `query:"upsert-training-slide-progress"`
	UpsertTrainingQuizAnswer    *sqlx.NamedStmt `query:"upsert-training-quiz-answer"`
	ClaimTrainingNotices        *sqlx.Stmt      `query:"claim-training-notices"`
	QueryTrainingProgress       *sqlx.Stmt      `query:"query-training-progress"`
	TrainingAcknowledgements    *sqlx.Stmt      `query:"training-acknowledgements"`
	InsertTrainingCertificate   *sqlx.Stmt      `query:"insert-training-certificate"`
	GetEnrolmentCertificateID   *sqlx.Stmt      `query:"get-enrolment-certificate-id"`
	CountDoneSlides             *sqlx.Stmt      `query:"count-done-slides"`

	// Uploads and studio drafts.
	InsertUpload *sqlx.Stmt `query:"insert-upload"`
	GetUpload    *sqlx.Stmt `query:"get-upload"`
	DeleteUpload *sqlx.Stmt `query:"delete-upload"`
	GetDraft     *sqlx.Stmt `query:"get-draft"`
	SetDraft     *sqlx.Stmt `query:"set-draft"`
	DeleteDraft  *sqlx.Stmt `query:"delete-draft"`

	// Certificate templates.
	QueryCertificateTemplateIDs   *sqlx.Stmt `query:"query-certificate-template-ids"`
	QueryCertificateTemplates     *sqlx.Stmt `query:"query-certificate-templates"`
	GetCertificateTemplate        *sqlx.Stmt `query:"get-certificate-template"`
	QueryHTMLCertificateTemplates *sqlx.Stmt `query:"query-html-certificate-templates"`
	UpsertCertificateTemplate     *sqlx.Stmt `query:"upsert-certificate-template"`
	InsertCertTemplateIfMissing   *sqlx.Stmt `query:"insert-certificate-template-if-missing"`
	DeleteCertificateTemplate     *sqlx.Stmt `query:"delete-certificate-template"`

	// Certificates.
	QueryCertifiableSubmissions   *sqlx.Stmt `query:"query-certifiable-submissions"`
	InsertCertificate             *sqlx.Stmt `query:"insert-certificate"`
	GetCertificate                *sqlx.Stmt `query:"get-certificate"`
	QueryCertificates             *sqlx.Stmt `query:"query-certificates"`
	GetSubmissionCertificateID    *sqlx.Stmt `query:"get-submission-certificate-id"`
	QueryCandidateCertificates    *sqlx.Stmt `query:"query-candidate-certificates"`
	SetCertificateEmailed         *sqlx.Stmt `query:"set-certificate-emailed"`
	InsertCertificateVerification *sqlx.Stmt `query:"insert-certificate-verification"`
	QueryCertificateVerifications *sqlx.Stmt `query:"query-certificate-verifications"`

	QuizIDExists             *sqlx.Stmt `query:"quiz-id-exists"`
	InsertQuiz               *sqlx.Stmt `query:"insert-quiz"`
	QueryDemoQuizzes         *sqlx.Stmt `query:"query-demo-quizzes"`
	UpdateQuiz               *sqlx.Stmt `query:"update-quiz"`
	SetQuizStatus            *sqlx.Stmt `query:"set-quiz-status"`
	SetQuizLive              *sqlx.Stmt `query:"set-quiz-live"`
	GetQuiz                  *sqlx.Stmt `query:"get-quiz"`
	GetQuizByUUID            *sqlx.Stmt `query:"get-quiz-by-uuid"`
	QueryQuizzes             *sqlx.Stmt `query:"query-quizzes"`
	DeleteQuiz               *sqlx.Stmt `query:"delete-quiz"`
	GetQuizQuestions         *sqlx.Stmt `query:"get-quiz-questions"`
	DeleteQuizQuestions      *sqlx.Stmt `query:"delete-quiz-questions"`
	InsertQuizQuestion       *sqlx.Stmt `query:"insert-quiz-question"`
	PickQuizImport           *sqlx.Stmt `query:"pick-quiz-import"`
	InsertQuizSubmission     *sqlx.Stmt `query:"insert-quiz-submission"`
	GetQuizSubmissionByToken *sqlx.Stmt `query:"get-quiz-submission-by-token"`
	QuizUserAttempted        *sqlx.Stmt `query:"quiz-user-attempted"`
	CountQuizParticipants    *sqlx.Stmt `query:"count-quiz-participants"`
	InsertQuizAnswer         *sqlx.Stmt `query:"insert-quiz-answer"`
	GetQuizAnswer            *sqlx.Stmt `query:"get-quiz-answer"`
	AddQuizScore             *sqlx.Stmt `query:"add-quiz-score"`
	StartQuizSubmission      *sqlx.Stmt `query:"start-quiz-submission"`
	StartQuizSubmissions     *sqlx.Stmt `query:"start-quiz-submissions"`
	CompleteQuizSubmission   *sqlx.Stmt `query:"complete-quiz-submission"`
	CompleteQuizSubmissions  *sqlx.Stmt `query:"complete-quiz-submissions"`
	ArchiveQuizSubmissions   *sqlx.Stmt `query:"archive-quiz-submissions"`
	QueryQuizStandings       *sqlx.Stmt `query:"query-quiz-standings"`
	QueryQuizParticipants    *sqlx.Stmt `query:"query-quiz-participants"`
	CountQuizAnswers         *sqlx.Stmt `query:"count-quiz-answers"`
	CountQuizCompleted       *sqlx.Stmt `query:"count-quiz-completed"`
	QueryQuizAnswerStats     *sqlx.Stmt `query:"query-quiz-answer-stats"`

	// Safe Exam Browser.
	InsertSEBLaunch       *sqlx.Stmt `query:"insert-seb-launch"`
	GetSEBLaunch          *sqlx.Stmt `query:"get-seb-launch"`
	UseSEBLaunch          *sqlx.Stmt `query:"use-seb-launch"`
	PruneSEBLaunches      *sqlx.Stmt `query:"prune-seb-launches"`
	SubmissionRequiresSEB *sqlx.Stmt `query:"submission-requires-seb"`

	// MCP access.
	GetTeamGrant          *sqlx.Stmt `query:"get-team-grant"`
	QueryTeamGrants       *sqlx.Stmt `query:"query-team-grants"`
	UpsertTeamGrant       *sqlx.Stmt `query:"upsert-team-grant"`
	InsertAPIToken        *sqlx.Stmt `query:"insert-api-token"`
	CountActiveAPITokens  *sqlx.Stmt `query:"count-active-api-tokens"`
	CountActiveTeamTokens *sqlx.Stmt `query:"count-active-team-tokens"`
	GetIdempotent         *sqlx.Stmt `query:"get-idempotent"`
	PutIdempotent         *sqlx.Stmt `query:"put-idempotent"`
	PruneIdempotent       *sqlx.Stmt `query:"prune-idempotent"`
	QueryTeamResults      *sqlx.Stmt `query:"query-team-results"`
	QueryTeamCertificates *sqlx.Stmt `query:"query-team-certificates"`
	GetAPITokenByHash     *sqlx.Stmt `query:"get-api-token-by-hash"`
	GetAPIToken           *sqlx.Stmt `query:"get-api-token"`
	QueryAPITokens        *sqlx.Stmt `query:"query-api-tokens"`
	RevokeAPIToken        *sqlx.Stmt `query:"revoke-api-token"`
	RevokeUserAPITokens   *sqlx.Stmt `query:"revoke-user-api-tokens"`
	TouchAPIToken         *sqlx.Stmt `query:"touch-api-token"`
	InsertAudit           *sqlx.Stmt `query:"insert-audit"`
	QueryAudit            *sqlx.Stmt `query:"query-audit"`
	QueryAuditLog         *sqlx.Stmt `query:"query-audit-log"`
	GetAuditLogRow        *sqlx.Stmt `query:"get-audit-log-row"`
	PruneAuditLog         *sqlx.Stmt `query:"prune-audit-log"`

	// names of every query found in queries.sql.
	names map[string]struct{}
}

// Unbound returns the names of queries present in queries.sql that have no
// field in Queries. A non-empty result means dead SQL or a missing field.
func (q *Queries) Unbound() []string {
	bound := map[string]struct{}{}
	t := reflect.TypeOf(*q)
	for i := 0; i < t.NumField(); i++ {
		if tag := t.Field(i).Tag.Get("query"); tag != "" {
			bound[tag] = struct{}{}
		}
	}
	var out []string
	for name := range q.names {
		if _, ok := bound[name]; !ok {
			out = append(out, name)
		}
	}
	return out
}
