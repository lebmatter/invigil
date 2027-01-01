-- Invigil schema (PostgreSQL).
-- Text primary keys mirror the identifiers the frontend already uses
-- (exam slug, schedule name, category title, batch name, random ids).

-- ---------------------------------------------------------------------------
-- Users and auth
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS users (
    id            BIGSERIAL PRIMARY KEY,
    email         TEXT NOT NULL,
    first_name    TEXT NOT NULL DEFAULT '',
    last_name     TEXT NOT NULL DEFAULT '',
    full_name     TEXT NOT NULL DEFAULT '',
    password_hash TEXT NOT NULL DEFAULT '',
    oidc_subject  TEXT NOT NULL DEFAULT '',
    enabled       BOOLEAN NOT NULL DEFAULT TRUE,
    last_login    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email ON users (LOWER(email));
-- Finds the account at a single sign-on login; a subject belongs to one account.
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_oidc_subject ON users (oidc_subject) WHERE oidc_subject <> '';

CREATE TABLE IF NOT EXISTS user_roles (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role    TEXT NOT NULL CHECK (role IN ('admin', 'manager', 'partner', 'proctor', 'evaluator', 'candidate')),
    PRIMARY KEY (user_id, role)
);

-- Server-side sessions (shape required by the simplesessions Postgres store).
CREATE TABLE IF NOT EXISTS sessions (
    id         TEXT NOT NULL PRIMARY KEY,
    data       JSONB NOT NULL DEFAULT '{}'::JSONB,
    created_at TIMESTAMP WITHOUT TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_sessions ON sessions (id, created_at);
-- Finds a user's sessions, to end them all when their password changes.
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions ((data->>'user_id'));

-- Set-password / reset-password tokens. Only the SHA-256 of the token is stored.
CREATE TABLE IF NOT EXISTS password_tokens (
    token_hash TEXT PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ
);

-- ---------------------------------------------------------------------------
-- Partners (tenants)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS partners (
    id          TEXT PRIMARY KEY,
    logo        TEXT NOT NULL DEFAULT '',
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    description TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- A user belongs to at most one partner.
CREATE TABLE IF NOT EXISTS partner_users (
    partner_id TEXT NOT NULL REFERENCES partners(id) ON DELETE CASCADE ON UPDATE CASCADE,
    user_id    BIGINT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (partner_id, user_id)
);

-- ---------------------------------------------------------------------------
-- Exam teams
-- ---------------------------------------------------------------------------
-- A team owns question categories and exams. A manager works inside the
-- teams they manage; an admin sees everything. Each team says who else may
-- see its questions and its results: nobody ('team'), every team ('all')
-- or the teams listed in exam_team_shares ('selected').
CREATE TABLE IF NOT EXISTS exam_teams (
    id                   TEXT PRIMARY KEY,
    description          TEXT NOT NULL DEFAULT '',
    questions_visibility TEXT NOT NULL DEFAULT 'team' CHECK (questions_visibility IN ('team', 'all', 'selected')),
    results_visibility   TEXT NOT NULL DEFAULT 'team' CHECK (results_visibility IN ('team', 'all', 'selected')),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS exam_team_managers (
    team_id TEXT NOT NULL REFERENCES exam_teams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (team_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_exam_team_managers_user ON exam_team_managers (user_id);

-- The teams that may see team_id's questions or results when that
-- visibility is 'selected'.
CREATE TABLE IF NOT EXISTS exam_team_shares (
    team_id        TEXT NOT NULL REFERENCES exam_teams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    kind           TEXT NOT NULL CHECK (kind IN ('questions', 'results')),
    viewer_team_id TEXT NOT NULL REFERENCES exam_teams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    PRIMARY KEY (team_id, kind, viewer_team_id)
);

-- The teams whose questions or results (k) a manager may see: the teams
-- they manage, and the teams that share that kind with one of those.
CREATE OR REPLACE FUNCTION visible_teams(uid BIGINT, k TEXT) RETURNS TEXT[] LANGUAGE sql STABLE AS $fn$
    SELECT COALESCE(ARRAY(
        SELECT t.id FROM exam_teams t
        WHERE EXISTS (SELECT 1 FROM exam_team_managers m WHERE m.user_id = uid AND m.team_id = t.id)
           OR (EXISTS (SELECT 1 FROM exam_team_managers m WHERE m.user_id = uid)
               AND CASE CASE k WHEN 'questions' THEN t.questions_visibility ELSE t.results_visibility END
                   WHEN 'all' THEN TRUE
                   WHEN 'selected' THEN EXISTS (
                       SELECT 1 FROM exam_team_shares s
                       JOIN exam_team_managers m ON m.team_id = s.viewer_team_id
                       WHERE s.team_id = t.id AND s.kind = k AND m.user_id = uid)
                   ELSE FALSE END)
        ORDER BY t.id), '{}');
$fn$;

-- ---------------------------------------------------------------------------
-- Question bank
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS question_categories (
    id                        TEXT PRIMARY KEY,
    help_minimum_reading_time INT NOT NULL DEFAULT 15,
    partner_id                TEXT REFERENCES partners(id) ON DELETE SET NULL ON UPDATE CASCADE,
    -- The owning team; NULL is open to every manager. A team that still owns
    -- content cannot be deleted, or its content would open up to everyone.
    team_id                   TEXT REFERENCES exam_teams(id) ON DELETE RESTRICT ON UPDATE CASCADE,
    created_at                TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- Databases created before exam teams.
ALTER TABLE question_categories ADD COLUMN IF NOT EXISTS team_id TEXT REFERENCES exam_teams(id) ON DELETE RESTRICT ON UPDATE CASCADE;
CREATE INDEX IF NOT EXISTS idx_categories_team ON question_categories (team_id);

CREATE TABLE IF NOT EXISTS questions (
    id                 TEXT PRIMARY KEY,
    question           TEXT NOT NULL,
    type               TEXT NOT NULL DEFAULT 'Choices' CHECK (type IN ('Choices', 'User Input')),
    option_1           TEXT NOT NULL DEFAULT '',
    option_2           TEXT NOT NULL DEFAULT '',
    option_3           TEXT NOT NULL DEFAULT '',
    option_4           TEXT NOT NULL DEFAULT '',
    is_correct_1       BOOLEAN NOT NULL DEFAULT FALSE,
    is_correct_2       BOOLEAN NOT NULL DEFAULT FALSE,
    is_correct_3       BOOLEAN NOT NULL DEFAULT FALSE,
    is_correct_4       BOOLEAN NOT NULL DEFAULT FALSE,
    explanation_1      TEXT NOT NULL DEFAULT '',
    explanation_2      TEXT NOT NULL DEFAULT '',
    explanation_3      TEXT NOT NULL DEFAULT '',
    explanation_4      TEXT NOT NULL DEFAULT '',
    possibility_1      TEXT NOT NULL DEFAULT '',
    possibility_2      TEXT NOT NULL DEFAULT '',
    possibility_3      TEXT NOT NULL DEFAULT '',
    possibility_4      TEXT NOT NULL DEFAULT '',
    multiple           BOOLEAN NOT NULL DEFAULT FALSE,
    description_image  TEXT NOT NULL DEFAULT '',
    option_1_image     TEXT NOT NULL DEFAULT '',
    option_2_image     TEXT NOT NULL DEFAULT '',
    option_3_image     TEXT NOT NULL DEFAULT '',
    option_4_image     TEXT NOT NULL DEFAULT '',
    category_id        TEXT NOT NULL REFERENCES question_categories(id) ON DELETE CASCADE ON UPDATE CASCADE,
    difficulty         TEXT NOT NULL DEFAULT '' CHECK (difficulty IN ('', 'Simple', 'Medium', 'Hard')),
    mark               INT NOT NULL DEFAULT 1,
    help_show          TEXT NOT NULL DEFAULT 'Do not show'
                       CHECK (help_show IN ('Do not show', 'Before question', 'After wrong answer', 'After any answer')),
    help_type          TEXT NOT NULL DEFAULT 'Text' CHECK (help_type IN ('Text', 'YouTube Video', 'Google Slides')),
    help_link          TEXT NOT NULL DEFAULT '',
    help_text          TEXT NOT NULL DEFAULT '',
    helper_text_image  TEXT NOT NULL DEFAULT '',
    created_by         BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_questions_category ON questions (category_id, type, mark);

CREATE TABLE IF NOT EXISTS question_help_quiz (
    id             BIGSERIAL PRIMARY KEY,
    question_id    TEXT NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
    idx            INT NOT NULL DEFAULT 0,
    quiz_question  TEXT NOT NULL,
    choice_1       TEXT NOT NULL,
    choice_2       TEXT NOT NULL,
    choice_3       TEXT NOT NULL DEFAULT '',
    correct_choice INT NOT NULL CHECK (correct_choice IN (1, 2, 3))
);
CREATE INDEX IF NOT EXISTS idx_help_quiz_question ON question_help_quiz (question_id, idx);

-- ---------------------------------------------------------------------------
-- Certificate templates (referenced by exams)
-- ---------------------------------------------------------------------------
-- source is a Typst document (certificate_render.go).
CREATE TABLE IF NOT EXISTS certificate_templates (
    id         TEXT PRIMARY KEY,
    source     TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ---------------------------------------------------------------------------
-- Exams
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS exams (
    id                        TEXT PRIMARY KEY,
    title                     TEXT NOT NULL,
    short_uuid                TEXT NOT NULL UNIQUE,
    image                     TEXT NOT NULL DEFAULT '',
    description               TEXT NOT NULL DEFAULT '',
    instructions              TEXT NOT NULL DEFAULT '',
    enable_certification      BOOLEAN NOT NULL DEFAULT FALSE,
    expiry                    INT NOT NULL DEFAULT 0,
    is_public                 BOOLEAN NOT NULL DEFAULT FALSE,
    enable_payment            BOOLEAN NOT NULL DEFAULT FALSE,
    price                     NUMERIC(12, 2) NOT NULL DEFAULT 0 CHECK (price >= 0),
    evaluation_required       BOOLEAN NOT NULL DEFAULT FALSE,
    evaluation_ends_in_days   INT NOT NULL DEFAULT 3,
    question_type             TEXT NOT NULL DEFAULT 'Choices' CHECK (question_type IN ('Choices', 'User Input', 'Mixed')),
    total_questions           INT NOT NULL DEFAULT 0,
    total_marks               INT NOT NULL DEFAULT 0,
    randomize_questions       BOOLEAN NOT NULL DEFAULT FALSE,
    pass_percentage           DOUBLE PRECISION NOT NULL DEFAULT 50 CHECK (pass_percentage >= 0 AND pass_percentage <= 100),
    show_result               TEXT NOT NULL DEFAULT 'After Schedule Completion'
                              CHECK (show_result IN ('After Schedule Completion', 'After Exam Submission', 'After Specific Date', 'Do Not Show Score')),
    show_result_after_date    TIMESTAMPTZ,
    duration                  INT NOT NULL CHECK (duration > 0),
    enable_calculator         BOOLEAN NOT NULL DEFAULT TRUE,
    enable_video_proctoring   BOOLEAN NOT NULL DEFAULT FALSE,
    enable_screen_recording   BOOLEAN NOT NULL DEFAULT FALSE,
    -- Candidates must take the exam in Safe Exam Browser.
    require_seb               BOOLEAN NOT NULL DEFAULT FALSE,
    max_warning_count         INT NOT NULL DEFAULT 3,
    -- Which other warnings end the exam on their own (models.ProctorRules):
    -- monitor changes and fullscreen exits by count, a lost webcam or face
    -- after that many seconds without a break.
    monitor_change_terminate  BOOLEAN NOT NULL DEFAULT FALSE,
    max_monitor_changes       INT NOT NULL DEFAULT 3 CHECK (max_monitor_changes BETWEEN 1 AND 100),
    fullscreen_exit_terminate BOOLEAN NOT NULL DEFAULT FALSE,
    max_fullscreen_exits      INT NOT NULL DEFAULT 5 CHECK (max_fullscreen_exits BETWEEN 1 AND 100),
    no_webcam_terminate       BOOLEAN NOT NULL DEFAULT TRUE,
    no_webcam_seconds         INT NOT NULL DEFAULT 60 CHECK (no_webcam_seconds BETWEEN 10 AND 600),
    no_face_terminate         BOOLEAN NOT NULL DEFAULT TRUE,
    no_face_seconds           INT NOT NULL DEFAULT 60 CHECK (no_face_seconds BETWEEN 10 AND 600),
    certificate_template_id   TEXT REFERENCES certificate_templates(id) ON DELETE SET NULL ON UPDATE CASCADE,
    partner_id                TEXT REFERENCES partners(id) ON DELETE SET NULL ON UPDATE CASCADE,
    partner_manages_questions BOOLEAN NOT NULL DEFAULT FALSE,
    team_id                   TEXT REFERENCES exam_teams(id) ON DELETE RESTRICT ON UPDATE CASCADE,
    enable_chat               BOOLEAN NOT NULL DEFAULT FALSE,
    leaderboard               TEXT NOT NULL DEFAULT 'No Leaderboard'
                              CHECK (leaderboard IN ('No Leaderboard', 'Exam Level', 'Schedule Level')),
    leaderboard_rows          INT NOT NULL DEFAULT 10,
    created_by                BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- Set on an exam imported from a built-in demo exam (Admin > Settings >
    -- Demo); unique, so a demo exam is imported once.
    demo_key                  TEXT,
    created_at                TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at                TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_exams_partner ON exams (partner_id);
ALTER TABLE exams ADD COLUMN IF NOT EXISTS demo_key TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS idx_exams_demo_key ON exams (demo_key) WHERE demo_key IS NOT NULL;
ALTER TABLE exams ADD COLUMN IF NOT EXISTS team_id TEXT REFERENCES exam_teams(id) ON DELETE RESTRICT ON UPDATE CASCADE;
CREATE INDEX IF NOT EXISTS idx_exams_team ON exams (team_id);
ALTER TABLE exams ADD COLUMN IF NOT EXISTS require_seb BOOLEAN NOT NULL DEFAULT FALSE;
-- With randomize_questions on, each candidate gets this many of the exam's
-- questions, the same number from each category (0 = all of them). Then
-- total_questions and total_marks are those of one candidate's paper.
ALTER TABLE exams ADD COLUMN IF NOT EXISTS question_subset INT NOT NULL DEFAULT 0 CHECK (question_subset >= 0);
-- Once their score is shown, candidates may open their paper and see each
-- question with their answer, the correct one and the mark. A schedule can
-- override it (schedules.answer_review).
ALTER TABLE exams ADD COLUMN IF NOT EXISTS allow_answer_review BOOLEAN NOT NULL DEFAULT FALSE;

-- "select_questions": how many questions of which mark to draw from a category.
CREATE TABLE IF NOT EXISTS exam_category_settings (
    id                BIGSERIAL PRIMARY KEY,
    exam_id           TEXT NOT NULL REFERENCES exams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    idx               INT NOT NULL DEFAULT 0,
    category_id       TEXT NOT NULL REFERENCES question_categories(id) ON DELETE CASCADE ON UPDATE CASCADE,
    no_of_questions   INT NOT NULL CHECK (no_of_questions > 0),
    mark_per_question INT NOT NULL CHECK (mark_per_question > 0),
    UNIQUE (exam_id, category_id, mark_per_question)
);

-- "added_questions": the concrete questions picked for the exam.
CREATE TABLE IF NOT EXISTS exam_questions (
    exam_id     TEXT NOT NULL REFERENCES exams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    question_id TEXT NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
    idx         INT NOT NULL DEFAULT 0,
    PRIMARY KEY (exam_id, question_id)
);

-- ---------------------------------------------------------------------------
-- Batches
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS batches (
    id          TEXT PRIMARY KEY,
    description TEXT NOT NULL DEFAULT '',
    partner_id  TEXT REFERENCES partners(id) ON DELETE SET NULL ON UPDATE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS batch_users (
    batch_id   TEXT NOT NULL REFERENCES batches(id) ON DELETE CASCADE ON UPDATE CASCADE,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (batch_id, user_id)
);

-- ---------------------------------------------------------------------------
-- Schedules
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS schedules (
    id                      TEXT PRIMARY KEY,
    exam_id                 TEXT NOT NULL REFERENCES exams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    short_uuid              TEXT NOT NULL UNIQUE,
    badge                   TEXT NOT NULL DEFAULT 'Exam',
    start_date_time         TIMESTAMPTZ NOT NULL,
    schedule_type           TEXT NOT NULL DEFAULT 'Fixed' CHECK (schedule_type IN ('Fixed', 'Flexible')),
    schedule_expire_in_days INT NOT NULL DEFAULT 7,
    auto_assign_batch_users BOOLEAN NOT NULL DEFAULT FALSE,
    created_by              BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_schedules_exam ON schedules (exam_id);
CREATE INDEX IF NOT EXISTS idx_schedules_start ON schedules (start_date_time);

CREATE TABLE IF NOT EXISTS schedule_examiners (
    schedule_id  TEXT NOT NULL REFERENCES schedules(id) ON DELETE CASCADE ON UPDATE CASCADE,
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    can_proctor  BOOLEAN NOT NULL DEFAULT TRUE,
    can_evaluate BOOLEAN NOT NULL DEFAULT TRUE,
    PRIMARY KEY (schedule_id, user_id)
);

CREATE TABLE IF NOT EXISTS schedule_batches (
    schedule_id TEXT NOT NULL REFERENCES schedules(id) ON DELETE CASCADE ON UPDATE CASCADE,
    batch_id    TEXT NOT NULL REFERENCES batches(id) ON DELETE CASCADE ON UPDATE CASCADE,
    PRIMARY KEY (schedule_id, batch_id)
);

-- ---------------------------------------------------------------------------
-- Submissions
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS submissions (
    id                     TEXT PRIMARY KEY,
    schedule_id            TEXT NOT NULL REFERENCES schedules(id) ON DELETE CASCADE ON UPDATE CASCADE,
    exam_id                TEXT NOT NULL REFERENCES exams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    candidate_id           BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    short_uuid             TEXT NOT NULL UNIQUE,
    status                 TEXT NOT NULL DEFAULT 'Registered'
                           CHECK (status IN ('Registered', 'Registration Cancelled', 'Started', 'Submitted', 'Terminated', 'Not Attempted')),
    exam_started_time      TIMESTAMPTZ,
    exam_submitted_time    TIMESTAMPTZ,
    additional_time_given  INT NOT NULL DEFAULT 0,
    total_marks            DOUBLE PRECISION NOT NULL DEFAULT 0,
    result_status          TEXT NOT NULL DEFAULT 'NA' CHECK (result_status IN ('NA', 'Passed', 'Failed')),
    evaluation_status      TEXT NOT NULL DEFAULT 'NA' CHECK (evaluation_status IN ('NA', 'Pending', 'Finished')),
    assigned_proctor_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    assigned_evaluator_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    batch_id               TEXT REFERENCES batches(id) ON DELETE SET NULL ON UPDATE CASCADE,
    warning_count          INT NOT NULL DEFAULT 0,
    face_count_changes     INT NOT NULL DEFAULT 0,
    total_away_time        DOUBLE PRECISION NOT NULL DEFAULT 0,
    total_distracted_time  DOUBLE PRECISION NOT NULL DEFAULT 0,
    attention_score        INT NOT NULL DEFAULT 0,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- When an evaluator finished marking the paper (for the overview's
-- turnaround and backlog); NULL for papers that needed no evaluator.
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS evaluated_at TIMESTAMPTZ;
-- Bytes of webcam video and screenshots the candidate has been allowed to
-- upload for this attempt, counted as each upload URL is signed. It caps
-- what one attempt can put in the recordings bucket.
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS media_bytes BIGINT NOT NULL DEFAULT 0;
-- When the attempt's recordings were deleted under the retention setting.
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS recordings_purged_at TIMESTAMPTZ;
-- The retention job's work list: attempts with recordings still kept, by age.
CREATE INDEX IF NOT EXISTS idx_submissions_recordings_due
    ON submissions ((COALESCE(exam_submitted_time, exam_started_time)))
    WHERE recordings_purged_at IS NULL AND exam_started_time IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_submissions_schedule ON submissions (schedule_id, status);
CREATE INDEX IF NOT EXISTS idx_submissions_candidate ON submissions (candidate_id, status);
CREATE INDEX IF NOT EXISTS idx_submissions_exam ON submissions (exam_id);
CREATE INDEX IF NOT EXISTS idx_submissions_proctor ON submissions (assigned_proctor_id);
CREATE INDEX IF NOT EXISTS idx_submissions_evaluator ON submissions (assigned_evaluator_id);
-- The REST API's results feed pages by (updated_at, id).
CREATE INDEX IF NOT EXISTS idx_submissions_updated ON submissions (updated_at, id);
-- One active submission per candidate per schedule. A terminated or submitted
-- attempt does not block a new registration.
CREATE UNIQUE INDEX IF NOT EXISTS idx_submissions_active ON submissions (candidate_id, schedule_id)
    WHERE status NOT IN ('Terminated', 'Submitted');

-- One-time links that open a submission in Safe Exam Browser. SEB loads its
-- settings from /seb/<token>/config.seb and starts at /seb/<token>/start,
-- which uses the token up and signs the candidate in. config_key is the SEB
-- Config Key of those settings, checked against what SEB reports later.
-- Only the SHA-256 of the token is stored.
CREATE TABLE IF NOT EXISTS seb_launches (
    token_hash    TEXT PRIMARY KEY,
    user_id       BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    submission_id TEXT NOT NULL REFERENCES submissions(id) ON DELETE CASCADE ON UPDATE CASCADE,
    video         BOOLEAN NOT NULL DEFAULT FALSE,
    config_key    TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at    TIMESTAMPTZ NOT NULL,
    used_at       TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS answers (
    id                 BIGSERIAL PRIMARY KEY,
    submission_id      TEXT NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    question_id        TEXT NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
    seq_no             INT NOT NULL,
    marked_for_later   BOOLEAN NOT NULL DEFAULT FALSE,
    answer             TEXT NOT NULL DEFAULT '',
    is_correct         BOOLEAN NOT NULL DEFAULT FALSE,
    evaluation_status  TEXT NOT NULL DEFAULT 'Not Attempted'
                       CHECK (evaluation_status IN ('Not Attempted', 'Pending', 'Auto', 'Done')),
    evaluator_id       BIGINT REFERENCES users(id) ON DELETE SET NULL,
    evaluator_response TEXT NOT NULL DEFAULT '',
    mark               DOUBLE PRECISION NOT NULL DEFAULT 0,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (submission_id, seq_no)
);
-- A paper never holds a question twice (migration 8).
CREATE UNIQUE INDEX IF NOT EXISTS idx_answers_submission_question ON answers (submission_id, question_id);

CREATE TABLE IF NOT EXISTS messages (
    id              BIGSERIAL PRIMARY KEY,
    submission_id   TEXT NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    sender          TEXT NOT NULL CHECK (sender IN ('Candidate', 'Proctor', 'System')),
    from_user_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    message         TEXT NOT NULL,
    type_of_message TEXT NOT NULL DEFAULT 'General' CHECK (type_of_message IN ('General', 'Warning', 'Critical')),
    warning_type    TEXT NOT NULL DEFAULT 'other'
                    CHECK (warning_type IN ('tabchange', 'monitorchange', 'nowebcam', 'noface', 'nofacetimeout',
                                            'nowebcamtimeout', 'fullscreenexit', 'screencapturelost',
                                            'noscreencapturetimeout', 'recordingquality', 'other')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_messages_submission ON messages (submission_id, warning_type);
CREATE INDEX IF NOT EXISTS idx_messages_created ON messages (submission_id, created_at);

-- Gaze samples posted by the exam page (replaces the retina_location_log JSON blob).
CREATE TABLE IF NOT EXISTS gaze_samples (
    id            BIGSERIAL PRIMARY KEY,
    submission_id TEXT NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    samples       JSONB NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_gaze_submission ON gaze_samples (submission_id, id);

-- ---------------------------------------------------------------------------
-- Certificates
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS certificates (
    id                      TEXT PRIMARY KEY,
    -- An exam's certificate has these three; a training's has the training
    -- columns added after the trainings tables below.
    exam_id                 TEXT REFERENCES exams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    schedule_id             TEXT REFERENCES schedules(id) ON DELETE CASCADE ON UPDATE CASCADE,
    submission_id           TEXT UNIQUE REFERENCES submissions(id) ON DELETE CASCADE,
    candidate_id            BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    candidate_name          TEXT NOT NULL DEFAULT '',
    issue_date              DATE NOT NULL,
    expiry_date             DATE,
    certificate_template_id TEXT REFERENCES certificate_templates(id) ON DELETE SET NULL ON UPDATE CASCADE,
    saved_params            JSONB NOT NULL DEFAULT '{}',
    email_sent_at           TIMESTAMPTZ,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_certificates_candidate ON certificates (candidate_id);
CREATE INDEX IF NOT EXISTS idx_certificates_created ON certificates (created_at, id);

CREATE TABLE IF NOT EXISTS certificate_verifications (
    id                BIGSERIAL PRIMARY KEY,
    certificate_id    TEXT NOT NULL,
    verified_by_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    result            TEXT NOT NULL CHECK (result IN ('Valid', 'Expired', 'Not Found')),
    ip_address        TEXT NOT NULL DEFAULT '',
    candidate_name    TEXT NOT NULL DEFAULT '',
    exam_title        TEXT NOT NULL DEFAULT '',
    issue_date        DATE,
    expiry_date       DATE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ---------------------------------------------------------------------------
-- Payments (Razorpay)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS payments (
    id                  TEXT PRIMARY KEY,
    candidate_id        BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    schedule_id         TEXT NOT NULL REFERENCES schedules(id) ON DELETE CASCADE ON UPDATE CASCADE,
    exam_id             TEXT NOT NULL REFERENCES exams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    submission_id       TEXT REFERENCES submissions(id) ON DELETE SET NULL,
    razorpay_order_id   TEXT NOT NULL UNIQUE,
    razorpay_payment_id TEXT NOT NULL DEFAULT '',
    razorpay_signature  TEXT NOT NULL DEFAULT '',
    amount              NUMERIC(12, 2) NOT NULL,
    currency            TEXT NOT NULL DEFAULT 'INR',
    status              TEXT NOT NULL DEFAULT 'Created' CHECK (status IN ('Created', 'Paid', 'Failed')),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ---------------------------------------------------------------------------
-- Quick quiz
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS quizzes (
    id                        TEXT PRIMARY KEY,
    title                     TEXT NOT NULL,
    partner_id                TEXT REFERENCES partners(id) ON DELETE SET NULL ON UPDATE CASCADE,
    short_uuid                TEXT NOT NULL UNIQUE,
    quiz_mode                 TEXT NOT NULL DEFAULT 'Simple' CHECK (quiz_mode IN ('Kahoot', 'Simple')),
    status                    TEXT NOT NULL DEFAULT 'Draft' CHECK (status IN ('Draft', 'Published', 'Archived')),
    access_type               TEXT NOT NULL DEFAULT 'PIN' CHECK (access_type IN ('Auth', 'PIN')),
    pin_code                  TEXT NOT NULL DEFAULT '',
    image                     TEXT NOT NULL DEFAULT '',
    timer_enabled             BOOLEAN NOT NULL DEFAULT FALSE,
    timer_seconds             INT NOT NULL DEFAULT 30,
    theme                     TEXT NOT NULL DEFAULT 'Default' CHECK (theme IN ('Default', 'Fun Neon', 'Dark Mode', 'Pastel')),
    marks_per_question        INT NOT NULL DEFAULT 1,
    randomize_questions       BOOLEAN NOT NULL DEFAULT FALSE,
    show_correct_after_answer BOOLEAN NOT NULL DEFAULT TRUE,
    allow_multiple_attempts   BOOLEAN NOT NULL DEFAULT FALSE,
    show_leaderboard          BOOLEAN NOT NULL DEFAULT FALSE,
    description               TEXT NOT NULL DEFAULT '',
    total_questions           INT NOT NULL DEFAULT 0,
    -- A hosted (Kahoot) quiz in play: the question on screen (-1 = none)
    -- and when it was put up. Answer times are measured from here.
    live_question_idx         INT NOT NULL DEFAULT -1,
    live_question_at          TIMESTAMPTZ,
    created_by                BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- Set on a quiz imported from a built-in demo quiz; unique, as on exams.
    demo_key                  TEXT,
    created_at                TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at                TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE quizzes ADD COLUMN IF NOT EXISTS demo_key TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS idx_quizzes_demo_key ON quizzes (demo_key) WHERE demo_key IS NOT NULL;

CREATE TABLE IF NOT EXISTS quiz_questions (
    id             BIGSERIAL PRIMARY KEY,
    quiz_id        TEXT NOT NULL REFERENCES quizzes(id) ON DELETE CASCADE ON UPDATE CASCADE,
    idx            INT NOT NULL,
    question       TEXT NOT NULL,
    question_image TEXT NOT NULL DEFAULT '',
    option_1       TEXT NOT NULL,
    option_2       TEXT NOT NULL,
    option_3       TEXT NOT NULL DEFAULT '',
    option_4       TEXT NOT NULL DEFAULT '',
    is_correct_1   BOOLEAN NOT NULL DEFAULT FALSE,
    is_correct_2   BOOLEAN NOT NULL DEFAULT FALSE,
    is_correct_3   BOOLEAN NOT NULL DEFAULT FALSE,
    is_correct_4   BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (quiz_id, idx)
);

CREATE TABLE IF NOT EXISTS quiz_submissions (
    id                 BIGSERIAL PRIMARY KEY,
    quiz_id            TEXT NOT NULL REFERENCES quizzes(id) ON DELETE CASCADE ON UPDATE CASCADE,
    short_uuid         TEXT NOT NULL UNIQUE,
    -- SHA-256 of the participant token handed out at join time.
    token_hash         TEXT NOT NULL DEFAULT '',
    quiz_mode          TEXT NOT NULL DEFAULT 'Simple',
    status             TEXT NOT NULL DEFAULT 'Waiting'
                       CHECK (status IN ('Waiting', 'In Progress', 'Completed', 'Abandoned')),
    archived           BOOLEAN NOT NULL DEFAULT FALSE,
    participant_name   TEXT NOT NULL DEFAULT '',
    participant_email  TEXT NOT NULL DEFAULT '',
    user_id            BIGINT REFERENCES users(id) ON DELETE SET NULL,
    score              INT NOT NULL DEFAULT 0,
    total_points       INT NOT NULL DEFAULT 0,
    correct_count      INT NOT NULL DEFAULT 0,
    total_questions    INT NOT NULL DEFAULT 0,
    started_at         TIMESTAMPTZ,
    completed_at       TIMESTAMPTZ,
    time_taken_seconds DOUBLE PRECISION NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_quiz_submissions_quiz ON quiz_submissions (quiz_id, archived, status);
-- Finds a participant's paper on every call they make during a quiz.
CREATE UNIQUE INDEX IF NOT EXISTS idx_quiz_submissions_token ON quiz_submissions (token_hash) WHERE token_hash <> '';

CREATE TABLE IF NOT EXISTS quiz_answers (
    submission_id   BIGINT NOT NULL REFERENCES quiz_submissions(id) ON DELETE CASCADE,
    question_idx    INT NOT NULL,
    selected_option INT NOT NULL DEFAULT 0,
    is_correct      BOOLEAN NOT NULL DEFAULT FALSE,
    points_earned   INT NOT NULL DEFAULT 0,
    time_taken_ms   INT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (submission_id, question_idx)
);

-- ---------------------------------------------------------------------------
-- Settings, email, uploads, drafts
-- ---------------------------------------------------------------------------
-- Application settings, including integration settings saved from Admin >
-- Settings. Secrets are never returned by the settings API.
CREATE TABLE IF NOT EXISTS settings (
    key        TEXT PRIMARY KEY,
    value      JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS email_templates (
    id         TEXT PRIMARY KEY,
    subject    TEXT NOT NULL,
    body       TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Every message the site sends, queued here and delivered by a worker of
-- its type. Only email is sent today; another channel (WhatsApp, SMS) adds
-- its type to the check and a worker that claims only its own rows.
-- recipient is the address the type needs (an email address); subject is
-- empty where the channel has none. Migration 6 renamed it from email_outbox.
-- priority orders what is due: 0 urgent (password links, exam reminders),
-- 1 normal, 2 bulk (registration notices); lower goes first.
CREATE TABLE IF NOT EXISTS outbox (
    id         BIGSERIAL PRIMARY KEY,
    type       TEXT NOT NULL DEFAULT 'email' CHECK (type IN ('email')),
    priority   SMALLINT NOT NULL DEFAULT 1 CHECK (priority BETWEEN 0 AND 2),
    recipient  TEXT NOT NULL,
    subject    TEXT NOT NULL,
    body       TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'Pending' CHECK (status IN ('Pending', 'Sent', 'Failed')),
    attempts   INT NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    sent_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_outbox_due ON outbox (priority, id) WHERE status = 'Pending';
-- When a pending message may next be picked up. A worker that claims one
-- moves this ahead (a lease), and a failed send moves it ahead by the retry
-- delay.
ALTER TABLE outbox ADD COLUMN IF NOT EXISTS next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
-- Set on the mail that carries a certificate's link. When Typst is
-- available, the mailer attaches the certificate as a PDF, made when the
-- mail is sent.
ALTER TABLE outbox ADD COLUMN IF NOT EXISTS certificate_id TEXT REFERENCES certificates(id) ON DELETE SET NULL;
-- The failed messages counted beside the admin menu's Outbox link.
CREATE INDEX IF NOT EXISTS idx_outbox_failed ON outbox (id) WHERE status = 'Failed';
-- The retention job deletes the oldest finished messages first.
CREATE INDEX IF NOT EXISTS idx_outbox_finished ON outbox (created_at) WHERE status <> 'Pending';

-- Bulk imports: every file imported, whatever it held, for the history on
-- /imports. User lists (kind users and batch_users) are stored here and a
-- background worker creates the accounts row by row, so an import of any
-- size survives a restart and never holds a request open. Question and exam
-- files are checked and saved inside the request and only recorded here.
CREATE TABLE IF NOT EXISTS bulk_imports (
    id          BIGSERIAL PRIMARY KEY,
    kind        TEXT NOT NULL DEFAULT 'users' CHECK (kind IN ('users', 'batch_users', 'questions', 'exam')),
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    status      TEXT NOT NULL DEFAULT 'Pending' CHECK (status IN ('Pending', 'Running', 'Done', 'Failed')),
    send_invite BOOLEAN NOT NULL DEFAULT TRUE,
    -- Set on an import from the studio's Batches section: every user of the
    -- file is made a candidate and joins this batch.
    batch_id    TEXT REFERENCES batches(id) ON DELETE CASCADE ON UPDATE CASCADE,
    -- What the file went into, for the history: the batch, the category, or
    -- the exam an exam file made. A name, so it outlives what it names.
    target      TEXT NOT NULL DEFAULT '',
    -- The name of the uploaded file, as the browser gave it.
    filename    TEXT NOT NULL DEFAULT '',
    -- The uploaded CSV of a user list. Emptied when the import ends.
    csv         TEXT NOT NULL,
    total       INT NOT NULL,
    -- Rows dealt with so far: where a restarted import carries on from.
    processed   INT NOT NULL DEFAULT 0,
    created     INT NOT NULL DEFAULT 0,
    existing    INT NOT NULL DEFAULT 0,
    failed      INT NOT NULL DEFAULT 0,
    -- The first rows that failed, as [{"line", "email" or "question", "error"}].
    failures    JSONB NOT NULL DEFAULT '[]',
    error       TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- Touched on every row, so a Running import that has gone quiet is
    -- known to have lost its worker.
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_bulk_imports_open ON bulk_imports (id) WHERE status IN ('Pending', 'Running');
CREATE INDEX IF NOT EXISTS idx_bulk_imports_batch ON bulk_imports (batch_id, id) WHERE batch_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_bulk_imports_by ON bulk_imports (created_by, id);

CREATE TABLE IF NOT EXISTS uploads (
    id           BIGSERIAL PRIMARY KEY,
    filename     TEXT NOT NULL UNIQUE,
    content_type TEXT NOT NULL,
    size_bytes   BIGINT NOT NULL,
    provider     TEXT NOT NULL,
    created_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Per-user studio draft state (replaces the Redis exam_studio_state key).
CREATE TABLE IF NOT EXISTS studio_drafts (
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,
    state      JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, kind)
);

-- ---------------------------------------------------------------------------
-- MCP access: team grants, personal API tokens, audit log
-- ---------------------------------------------------------------------------
-- What a team's API tokens may do, per channel: 'mcp' for the personal
-- tokens of its managers, used by AI agents; 'api' for the team's own
-- integration tokens, used by the REST API. permissions are names from
-- core.Permissions; a token never holds more than its team's grant for its
-- channel, checked again on every call.
CREATE TABLE IF NOT EXISTS team_grants (
    team_id      TEXT NOT NULL REFERENCES exam_teams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    channel      TEXT NOT NULL CHECK (channel IN ('mcp', 'api')),
    permissions  TEXT[] NOT NULL DEFAULT '{}',
    enabled      BOOLEAN NOT NULL DEFAULT TRUE,
    max_ttl_days INT NOT NULL DEFAULT 30 CHECK (max_ttl_days IN (7, 30, 90, 180, 365)),
    updated_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (team_id, channel)
);

-- API tokens, each bound to one team. A personal token (channel 'mcp')
-- belongs to a user; a team token (channel 'api') belongs to the team and
-- has no user. Only the SHA-256 of the token is stored; a revoked token
-- stays, so the audit log keeps its label.
CREATE TABLE IF NOT EXISTS api_tokens (
    id           TEXT PRIMARY KEY,
    kind         TEXT NOT NULL DEFAULT 'personal' CHECK (kind IN ('personal', 'team')),
    channel      TEXT NOT NULL DEFAULT 'mcp' CHECK (channel IN ('mcp', 'api')),
    user_id      BIGINT REFERENCES users(id) ON DELETE CASCADE,
    created_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    team_id      TEXT NOT NULL REFERENCES exam_teams(id) ON DELETE CASCADE ON UPDATE CASCADE,
    label        TEXT NOT NULL CHECK (LENGTH(label) BETWEEN 1 AND 100),
    token_hash   TEXT NOT NULL UNIQUE,
    hint         TEXT NOT NULL DEFAULT '',
    permissions  TEXT[] NOT NULL DEFAULT '{}',
    expires_at   TIMESTAMPTZ NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ,
    last_used_ip TEXT NOT NULL DEFAULT '',
    revoked_at   TIMESTAMPTZ,
    revoked_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT api_tokens_kind CHECK ((kind = 'personal' AND user_id IS NOT NULL AND channel = 'mcp')
                                   OR (kind = 'team' AND user_id IS NULL AND channel = 'api'))
);
CREATE INDEX IF NOT EXISTS idx_api_tokens_user ON api_tokens (user_id);

-- Who did what through a token. Arguments are not kept, so no candidate data
-- lands here.
CREATE TABLE IF NOT EXISTS audit_log (
    id       BIGSERIAL PRIMARY KEY,
    at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    user_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    token_id TEXT REFERENCES api_tokens(id) ON DELETE SET NULL,
    team_id  TEXT NOT NULL DEFAULT '',
    channel  TEXT NOT NULL,
    action   TEXT NOT NULL,
    target   TEXT NOT NULL DEFAULT '',
    outcome  TEXT NOT NULL CHECK (outcome IN ('ok', 'denied', 'error')),
    ip       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_audit_log_channel ON audit_log (channel, at DESC);

-- The answers of REST calls sent with an Idempotency-Key, kept a day, so a
-- retried call is answered as the first one was and not done twice.
CREATE TABLE IF NOT EXISTS api_idempotency (
    token_id   TEXT NOT NULL REFERENCES api_tokens(id) ON DELETE CASCADE,
    key        TEXT NOT NULL,
    request    TEXT NOT NULL,
    status     INT NOT NULL,
    body       BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (token_id, key)
);
CREATE INDEX IF NOT EXISTS idx_audit_log_at ON audit_log (at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_token ON audit_log (token_id, at DESC);

-- The audit log also records what people change and the sensitive things
-- they read, whatever they use (the web, a token, or the system itself):
-- one row per action, never one per touched row, so adding 100 users to a
-- batch is one row. kind is 'call' for a token call (kept for reads and for
-- denied or failed calls), 'change' for a change, 'access' for a sensitive
-- read (an export, a recording watched). entity and entity_id name what it
-- was about; changes holds only the fields that changed, as
-- {"field": [before, after]}, worked out by audit_diff. No personal data is
-- copied in: people are user ids, a personal field is recorded as
-- "changed", secrets are never read. owner_team and owner_partner are where
-- the entity belonged when it changed, and with share_kind and admin_only
-- decide who may see the row, by the same rules as the rest of the app
-- (core.Scope). meta holds what a bulk action did (counts, ids) and, for a
-- move between teams, from_team.
ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'call';
ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS entity TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS entity_id TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS changes JSONB;
ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS meta JSONB;
ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS request_id TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS owner_team TEXT;
ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS owner_partner TEXT;
ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS share_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_log ADD COLUMN IF NOT EXISTS admin_only BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_kind;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_kind CHECK (kind IN ('call', 'change', 'access'));
ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_share_kind;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_share_kind CHECK (share_kind IN ('', 'questions', 'results'));
CREATE INDEX IF NOT EXISTS idx_audit_log_entity ON audit_log (entity, entity_id, at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_user ON audit_log (user_id, at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_owner_team ON audit_log (owner_team, at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_owner_partner ON audit_log (owner_partner, at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_request ON audit_log (request_id) WHERE request_id <> '';

-- A value as kept in the audit log: one longer than 4 KB (a question's
-- text, a certificate's HTML) becomes its SHA-256 and length.
CREATE OR REPLACE FUNCTION audit_value(v JSONB) RETURNS JSONB LANGUAGE sql IMMUTABLE AS $fn$
    SELECT CASE WHEN v IS NULL OR octet_length(v::TEXT) <= 4096 THEN v
           ELSE jsonb_build_object('sha256', encode(sha256(convert_to(v::TEXT, 'UTF8')), 'hex'),
                                   'len', octet_length(v::TEXT)) END;
$fn$;

-- The fields that differ between two snapshots of an entity, as
-- {"field": [before, after]}; NULL when nothing did. A NULL snapshot is one
-- that does not exist (before a create, after a delete). Keys starting with
-- '_' (the owner, worked out alongside) and the row's timestamps are left
-- out; a personal field is recorded as "changed", without its values.
CREATE OR REPLACE FUNCTION audit_diff(o JSONB, n JSONB, personal TEXT[] DEFAULT '{}') RETURNS JSONB
LANGUAGE sql IMMUTABLE AS $fn$
    SELECT jsonb_object_agg(k, CASE WHEN k = ANY(personal) THEN to_jsonb('changed'::TEXT)
                                    ELSE jsonb_build_array(audit_value(o -> k), audit_value(n -> k)) END)
    FROM (SELECT jsonb_object_keys(COALESCE(o, '{}') || COALESCE(n, '{}')) AS k) keys
    WHERE k NOT LIKE '\_%' AND k NOT IN ('created_at', 'updated_at')
      AND (o -> k) IS DISTINCT FROM (n -> k);
$fn$;

-- An object of objects as one flat object with dotted keys, so a change
-- deep inside the settings is recorded as that one field.
CREATE OR REPLACE FUNCTION audit_flatten(j JSONB) RETURNS JSONB LANGUAGE sql IMMUTABLE AS $fn$
    WITH RECURSIVE t(k, v) AS (
        SELECT key, value FROM jsonb_each(COALESCE(j, '{}'))
        UNION ALL
        SELECT t.k || '.' || e.key, e.value FROM t, jsonb_each(t.v) e WHERE jsonb_typeof(t.v) = 'object'
    )
    SELECT COALESCE(jsonb_object_agg(k, v), '{}') FROM t WHERE jsonb_typeof(v) <> 'object';
$fn$;

-- ---------------------------------------------------------------------------
-- Recording uploads
-- ---------------------------------------------------------------------------
-- Secrets the application makes for itself on first use and shares between
-- its servers, such as the key upload tickets are signed with. Never
-- returned by any API.
CREATE TABLE IF NOT EXISTS app_secrets (
    name       TEXT PRIMARY KEY,
    value      BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Upload tickets that have been used, so a ticket works once whichever
-- server receives it. A row outlives its ticket a little, then the
-- retention job deletes it.
CREATE TABLE IF NOT EXISTS upload_claims (
    object_key TEXT PRIMARY KEY,
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_upload_claims_expires ON upload_claims (expires_at);

-- ---------------------------------------------------------------------------
-- Archive
-- ---------------------------------------------------------------------------
-- A record is archived when archived_at is set: it leaves the lists and
-- takes no new activity, and comes back unchanged when un-archived. The
-- flag is the record's own. A schedule or submission of an archived exam,
-- a submission of an archived schedule and a question of an archived
-- category count as archived through their parent (worked out when read),
-- so un-archiving a parent never revives a child archived on its own.
-- Quizzes archive by their status.
ALTER TABLE exams ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;
ALTER TABLE exams ADD COLUMN IF NOT EXISTS archived_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE schedules ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;
ALTER TABLE schedules ADD COLUMN IF NOT EXISTS archived_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
-- Whether this schedule's candidates may review their answers: as the
-- exam says (exams.allow_answer_review), or always or never for this one.
ALTER TABLE schedules ADD COLUMN IF NOT EXISTS answer_review TEXT NOT NULL DEFAULT 'Exam Setting'
    CHECK (answer_review IN ('Exam Setting', 'Allow', 'Do Not Allow'));
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS archived_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE partners ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;
ALTER TABLE partners ADD COLUMN IF NOT EXISTS archived_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE exam_teams ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;
ALTER TABLE exam_teams ADD COLUMN IF NOT EXISTS archived_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE certificate_templates ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;
ALTER TABLE certificate_templates ADD COLUMN IF NOT EXISTS archived_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE question_categories ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;
ALTER TABLE question_categories ADD COLUMN IF NOT EXISTS archived_by BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE questions ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;
ALTER TABLE questions ADD COLUMN IF NOT EXISTS archived_by BIGINT REFERENCES users(id) ON DELETE SET NULL;

-- Recordings still to delete, of attempts whose rows were deleted. The row
-- is written in the transaction that deletes the attempt, so a failed
-- bucket call is retried by the retention job and no file is left behind.
CREATE TABLE IF NOT EXISTS recording_deletions (
    submission_id TEXT PRIMARY KEY,
    queued_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Exam reminders: when the email reminding a registered candidate of their
-- exam, an hour before it starts, was queued. Also set when they register
-- within that hour (the registration email is reminder enough), and cleared
-- when the schedule's start moves.
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS reminder_sent_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_submissions_reminder_due ON submissions (schedule_id)
    WHERE status = 'Registered' AND reminder_sent_at IS NULL;

-- ---------------------------------------------------------------------------
-- Trainings
-- ---------------------------------------------------------------------------
-- A training is unscored: a deck of slides (rich text, a YouTube video, the
-- pages of a PDF, or a statement to acknowledge), each of which may carry a
-- short quiz that must be answered before the learner moves on.
CREATE TABLE IF NOT EXISTS trainings (
    id                      TEXT PRIMARY KEY,
    title                   TEXT NOT NULL,
    short_uuid              TEXT NOT NULL UNIQUE,
    status                  TEXT NOT NULL DEFAULT 'Draft' CHECK (status IN ('Draft', 'Published')),
    description             TEXT NOT NULL DEFAULT '',
    image                   TEXT NOT NULL DEFAULT '',
    -- Slides must be completed in order.
    sequential              BOOLEAN NOT NULL DEFAULT TRUE,
    -- What a slide's quiz asks before the learner moves on: an answer, or
    -- the right answer.
    quiz_gate               TEXT NOT NULL DEFAULT 'Correct' CHECK (quiz_gate IN ('Answer', 'Correct')),
    estimated_minutes       INT NOT NULL DEFAULT 0 CHECK (estimated_minutes BETWEEN 0 AND 10000),
    -- How long a completion counts; 0 is for good. When it runs out the
    -- learner is asked to take the training again.
    valid_for_days          INT NOT NULL DEFAULT 0 CHECK (valid_for_days BETWEEN 0 AND 3650),
    enable_certificate      BOOLEAN NOT NULL DEFAULT FALSE,
    certificate_template_id TEXT REFERENCES certificate_templates(id) ON DELETE SET NULL ON UPDATE CASCADE,
    -- Anyone signed in may take it from its link, not only those assigned.
    self_enroll             BOOLEAN NOT NULL DEFAULT FALSE,
    total_slides            INT NOT NULL DEFAULT 0,
    team_id                 TEXT REFERENCES exam_teams(id) ON DELETE RESTRICT ON UPDATE CASCADE,
    created_by              BIGINT REFERENCES users(id) ON DELETE SET NULL,
    archived_at             TIMESTAMPTZ,
    archived_by             BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_trainings_team ON trainings (team_id);
-- The built-in demo training a training was imported from (Admin >
-- Settings > Demo), each imported once.
ALTER TABLE trainings ADD COLUMN IF NOT EXISTS demo_key TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS idx_trainings_demo_key ON trainings (demo_key) WHERE demo_key IS NOT NULL;

-- A slide keeps its id across edits, so a learner's progress stays with it.
CREATE TABLE IF NOT EXISTS training_slides (
    id          TEXT PRIMARY KEY,
    training_id TEXT NOT NULL REFERENCES trainings(id) ON DELETE CASCADE ON UPDATE CASCADE,
    idx         INT NOT NULL,
    title       TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL CHECK (kind IN ('Text', 'YouTube', 'PDF', 'Acknowledge')),
    -- Rich text (sanitised): the slide for Text, the statement for
    -- Acknowledge, a caption for the others.
    body        TEXT NOT NULL DEFAULT '',
    youtube_id  TEXT NOT NULL DEFAULT '',
    -- The uploaded PDF and the images of its pages, in order. Neither is
    -- served from /uploads: the pages go only to those who may see the
    -- training.
    pdf_file    TEXT NOT NULL DEFAULT '',
    pdf_pages   TEXT[] NOT NULL DEFAULT '{}',
    -- Least time on the slide before the learner may move on.
    min_seconds INT NOT NULL DEFAULT 0 CHECK (min_seconds BETWEEN 0 AND 3600),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (training_id, idx) DEFERRABLE INITIALLY DEFERRED
);

-- A slide's quiz. Questions keep their ids across edits, as slides do.
CREATE TABLE IF NOT EXISTS training_slide_quiz (
    id           TEXT PRIMARY KEY,
    slide_id     TEXT NOT NULL REFERENCES training_slides(id) ON DELETE CASCADE,
    idx          INT NOT NULL,
    question     TEXT NOT NULL,
    option_1     TEXT NOT NULL DEFAULT '',
    option_2     TEXT NOT NULL DEFAULT '',
    option_3     TEXT NOT NULL DEFAULT '',
    option_4     TEXT NOT NULL DEFAULT '',
    is_correct_1 BOOLEAN NOT NULL DEFAULT FALSE,
    is_correct_2 BOOLEAN NOT NULL DEFAULT FALSE,
    is_correct_3 BOOLEAN NOT NULL DEFAULT FALSE,
    is_correct_4 BOOLEAN NOT NULL DEFAULT FALSE,
    -- More than one option is right, and every right one must be picked.
    multiple     BOOLEAN NOT NULL DEFAULT FALSE,
    -- Shown once the question is answered.
    explanation  TEXT NOT NULL DEFAULT '',
    UNIQUE (slide_id, idx) DEFERRABLE INITIALLY DEFERRED
);

-- Who is to take a training: a batch (its members now and later) or one
-- person, by a date or not.
CREATE TABLE IF NOT EXISTS training_assignments (
    id          BIGSERIAL PRIMARY KEY,
    training_id TEXT NOT NULL REFERENCES trainings(id) ON DELETE CASCADE ON UPDATE CASCADE,
    batch_id    TEXT REFERENCES batches(id) ON DELETE CASCADE ON UPDATE CASCADE,
    user_id     BIGINT REFERENCES users(id) ON DELETE CASCADE,
    due_at      TIMESTAMPTZ,
    assigned_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((batch_id IS NULL) <> (user_id IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_training_assignments_batch ON training_assignments (training_id, batch_id) WHERE batch_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_training_assignments_user ON training_assignments (training_id, user_id) WHERE user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_training_assignments_user_id ON training_assignments (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_training_assignments_batch_id ON training_assignments (batch_id) WHERE batch_id IS NOT NULL;

-- A learner's attempt at a training. A completion that runs out
-- (trainings.valid_for_days) is followed by a new attempt, so the earlier
-- ones are the learner's history.
CREATE TABLE IF NOT EXISTS training_enrolments (
    id            BIGSERIAL PRIMARY KEY,
    training_id   TEXT NOT NULL REFERENCES trainings(id) ON DELETE CASCADE ON UPDATE CASCADE,
    user_id       BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    attempt       INT NOT NULL DEFAULT 1,
    status        TEXT NOT NULL DEFAULT 'In progress' CHECK (status IN ('In progress', 'Completed')),
    started_at    TIMESTAMPTZ NOT NULL,
    completed_at  TIMESTAMPTZ,
    expires_at    TIMESTAMPTZ,
    -- The slide the learner was last on, to take them back to it.
    last_slide_id TEXT,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (training_id, user_id, attempt)
);
CREATE INDEX IF NOT EXISTS idx_training_enrolments_user ON training_enrolments (user_id);

-- What a learner has done on a slide in an attempt. Time is measured by the
-- server between the page's beats, a few seconds at most each.
CREATE TABLE IF NOT EXISTS training_slide_progress (
    enrolment_id    BIGINT NOT NULL REFERENCES training_enrolments(id) ON DELETE CASCADE,
    slide_id        TEXT NOT NULL REFERENCES training_slides(id) ON DELETE CASCADE,
    first_seen_at   TIMESTAMPTZ NOT NULL,
    last_beat_at    TIMESTAMPTZ NOT NULL,
    seconds_spent   INT NOT NULL DEFAULT 0,
    -- The PDF pages seen, numbered from 0.
    pages_seen      INT[] NOT NULL DEFAULT '{}',
    video_done      BOOLEAN NOT NULL DEFAULT FALSE,
    -- The video's end was said by the learner, the player having sent
    -- nothing (a blocked player).
    video_self_said BOOLEAN NOT NULL DEFAULT FALSE,
    acknowledged_at TIMESTAMPTZ,
    acknowledged_ip TEXT,
    completed_at    TIMESTAMPTZ,
    PRIMARY KEY (enrolment_id, slide_id)
);

-- A learner's answer to a slide's quiz question in an attempt: the options
-- picked (1 to 4), whether they were right, and how many tries it took.
CREATE TABLE IF NOT EXISTS training_quiz_answers (
    enrolment_id BIGINT NOT NULL REFERENCES training_enrolments(id) ON DELETE CASCADE,
    quiz_id      TEXT NOT NULL REFERENCES training_slide_quiz(id) ON DELETE CASCADE,
    answer       INT[] NOT NULL,
    is_correct   BOOLEAN NOT NULL,
    -- Right at some try: later tries do not take it back.
    ever_correct BOOLEAN NOT NULL,
    tries        INT NOT NULL DEFAULT 1,
    answered_at  TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (enrolment_id, quiz_id)
);

-- The emails sent about a training to a learner: when it was assigned to
-- them, a reminder before it is due, once it is overdue, and when their
-- completion runs out (Due again). A reminder or an overdue notice is kept
-- with the due date it was about, so a new date brings new ones, and Due
-- again with the date the completion ran out; the assigned notice has the
-- epoch.
CREATE TABLE IF NOT EXISTS training_notices (
    training_id TEXT NOT NULL REFERENCES trainings(id) ON DELETE CASCADE ON UPDATE CASCADE,
    user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('Assigned', 'Reminder', 'Overdue', 'Due again')),
    due_at      TIMESTAMPTZ NOT NULL DEFAULT 'epoch',
    sent_at     TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (training_id, user_id, kind, due_at)
);

-- A training's certificate: the attempt it was earned in. A certificate is
-- an exam's (submission_id) or a training's, never both.
ALTER TABLE certificates ADD COLUMN IF NOT EXISTS training_id TEXT REFERENCES trainings(id) ON DELETE CASCADE ON UPDATE CASCADE;
ALTER TABLE certificates ADD COLUMN IF NOT EXISTS training_enrolment_id BIGINT UNIQUE REFERENCES training_enrolments(id) ON DELETE CASCADE
    CHECK ((submission_id IS NULL) <> (training_enrolment_id IS NULL));
