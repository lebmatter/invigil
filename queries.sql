-- Named queries. Every query here is prepared at startup (see internal/store).

-- ---------------------------------------------------------------------------
-- users
-- ---------------------------------------------------------------------------
-- name: insert-user
INSERT INTO users (email, first_name, last_name, full_name)
VALUES (LOWER($1), $2, $3, $4)
RETURNING id;

-- name: get-user
SELECT u.*, COALESCE(ARRAY(SELECT role FROM user_roles r WHERE r.user_id = u.id ORDER BY role), '{}') AS roles,
       COALESCE((SELECT partner_id FROM partner_users pu WHERE pu.user_id = u.id), '') AS partner_id
FROM users u WHERE u.id = $1;

-- name: get-user-by-email
SELECT u.*, COALESCE(ARRAY(SELECT role FROM user_roles r WHERE r.user_id = u.id ORDER BY role), '{}') AS roles,
       COALESCE((SELECT partner_id FROM partner_users pu WHERE pu.user_id = u.id), '') AS partner_id
FROM users u WHERE LOWER(u.email) = LOWER($1);

-- name: get-user-by-oidc-subject
SELECT u.*, COALESCE(ARRAY(SELECT role FROM user_roles r WHERE r.user_id = u.id ORDER BY role), '{}') AS roles,
       COALESCE((SELECT partner_id FROM partner_users pu WHERE pu.user_id = u.id), '') AS partner_id
FROM users u WHERE u.oidc_subject = $1 AND $1 != '';

-- name: query-users
-- $1 search text, $2 role filter ('' = any), $3 offset, $4 limit
SELECT u.*, COALESCE(ARRAY(SELECT role FROM user_roles r WHERE r.user_id = u.id ORDER BY role), '{}') AS roles,
       COALESCE((SELECT partner_id FROM partner_users pu WHERE pu.user_id = u.id), '') AS partner_id,
       COUNT(*) OVER () AS total
FROM users u
WHERE ($1 = '' OR u.email ILIKE '%' || $1 || '%' OR u.full_name ILIKE '%' || $1 || '%')
  AND ($2 = '' OR EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = u.id AND r.role = $2))
ORDER BY u.id DESC
OFFSET $3 LIMIT $4;

-- name: update-user-profile
UPDATE users SET first_name = $2, last_name = $3, full_name = $4, updated_at = NOW() WHERE id = $1;

-- name: set-user-enabled
UPDATE users SET enabled = $2, updated_at = NOW() WHERE id = $1;

-- name: set-user-password
UPDATE users SET password_hash = $2, updated_at = NOW() WHERE id = $1;

-- name: set-user-oidc-subject
UPDATE users SET oidc_subject = $2, updated_at = NOW() WHERE id = $1;

-- name: touch-user-login
UPDATE users SET last_login = NOW() WHERE id = $1;

-- name: add-user-role
INSERT INTO user_roles (user_id, role) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: remove-user-role
DELETE FROM user_roles WHERE user_id = $1 AND role = $2;

-- name: delete-user-roles
DELETE FROM user_roles WHERE user_id = $1;

-- name: count-users-with-role
SELECT COUNT(*) FROM user_roles r JOIN users u ON u.id = r.user_id WHERE r.role = $1 AND u.enabled;

-- ---------------------------------------------------------------------------
-- password tokens
-- ---------------------------------------------------------------------------
-- name: insert-password-token
INSERT INTO password_tokens (token_hash, user_id, expires_at) VALUES ($1, $2, $3);

-- name: consume-password-token
-- Marks the token used and returns its user, only if it is unused and unexpired.
UPDATE password_tokens SET used_at = NOW()
WHERE token_hash = $1 AND used_at IS NULL AND expires_at > $2
RETURNING user_id;

-- name: peek-password-token
SELECT user_id FROM password_tokens WHERE token_hash = $1 AND used_at IS NULL AND expires_at > $2;

-- name: delete-user-password-tokens
DELETE FROM password_tokens WHERE user_id = $1;

-- ---------------------------------------------------------------------------
-- settings
-- ---------------------------------------------------------------------------
-- name: get-setting
SELECT value FROM settings WHERE key = $1;

-- name: set-setting
INSERT INTO settings (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();

-- ---------------------------------------------------------------------------
-- email
-- ---------------------------------------------------------------------------
-- name: get-email-template
SELECT id, subject, body FROM email_templates WHERE id = $1;

-- name: query-email-templates
SELECT id, subject, body FROM email_templates ORDER BY id;

-- name: upsert-email-template
INSERT INTO email_templates (id, subject, body) VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET subject = EXCLUDED.subject, body = EXCLUDED.body, updated_at = NOW();

-- name: insert-email-template-default
INSERT INTO email_templates (id, subject, body) VALUES ($1, $2, $3) ON CONFLICT (id) DO NOTHING;

-- name: insert-outbox
INSERT INTO email_outbox (recipient, subject, body) VALUES ($1, $2, $3) RETURNING id;

-- name: next-outbox
-- Claims a batch of pending mails. SKIP LOCKED keeps concurrent workers apart.
SELECT id, recipient, subject, body, attempts FROM email_outbox
WHERE status = 'Pending' ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED;

-- name: mark-outbox-sent
UPDATE email_outbox SET status = 'Sent', sent_at = NOW(), attempts = attempts + 1, last_error = '' WHERE id = $1;

-- name: mark-outbox-failed
-- $3 is the maximum number of attempts before the mail is given up on.
UPDATE email_outbox SET attempts = attempts + 1, last_error = $2,
       status = CASE WHEN attempts + 1 >= $3 THEN 'Failed' ELSE 'Pending' END
WHERE id = $1;

-- name: get-outbox
SELECT id, recipient, subject, body, status, attempts, last_error FROM email_outbox WHERE id = $1;

-- ---------------------------------------------------------------------------
-- partners
-- ---------------------------------------------------------------------------
-- name: insert-partner
INSERT INTO partners (id, logo, is_active, description) VALUES ($1, $2, $3, $4);

-- name: update-partner
UPDATE partners SET logo = $2, is_active = $3, description = $4, updated_at = NOW() WHERE id = $1;

-- name: get-partner
SELECT p.*, (SELECT COUNT(*) FROM partner_users pu WHERE pu.partner_id = p.id) AS user_count
FROM partners p WHERE p.id = $1;

-- name: query-partners
-- $1 only active partners when true
SELECT p.*, (SELECT COUNT(*) FROM partner_users pu WHERE pu.partner_id = p.id) AS user_count
FROM partners p WHERE (NOT $1 OR p.is_active) ORDER BY p.id;

-- name: delete-partner
DELETE FROM partners WHERE id = $1;

-- name: get-partner-user-ids
SELECT user_id FROM partner_users WHERE partner_id = $1 ORDER BY user_id;

-- name: add-partner-user
INSERT INTO partner_users (partner_id, user_id) VALUES ($1, $2);

-- name: remove-partner-user
DELETE FROM partner_users WHERE partner_id = $1 AND user_id = $2;

-- ---------------------------------------------------------------------------
-- question categories
-- ---------------------------------------------------------------------------
-- name: insert-category
INSERT INTO question_categories (id, partner_id, help_minimum_reading_time) VALUES ($1, $2, $3);

-- name: get-category
SELECT c.*, (SELECT COUNT(*) FROM questions q WHERE q.category_id = c.id) AS question_count
FROM question_categories c WHERE c.id = $1;

-- name: query-categories
-- $1 partner scope ('' = all), $2 search text ('' = all), $3 limit
SELECT c.*, (SELECT COUNT(*) FROM questions q WHERE q.category_id = c.id) AS question_count
FROM question_categories c
WHERE ($1 = '' OR c.partner_id = $1)
  AND ($2 = '' OR c.id ILIKE '%' || $2 || '%')
ORDER BY c.created_at DESC, c.id
LIMIT $3;

-- name: update-category
UPDATE question_categories SET help_minimum_reading_time = $2 WHERE id = $1;

-- name: delete-category
DELETE FROM question_categories WHERE id = $1;

-- ---------------------------------------------------------------------------
-- questions
-- ---------------------------------------------------------------------------
-- name: insert-question
INSERT INTO questions (
    id, question, type,
    option_1, option_2, option_3, option_4,
    is_correct_1, is_correct_2, is_correct_3, is_correct_4,
    explanation_1, explanation_2, explanation_3, explanation_4,
    possibility_1, possibility_2, possibility_3, possibility_4,
    multiple, description_image,
    option_1_image, option_2_image, option_3_image, option_4_image,
    category_id, difficulty, mark,
    help_show, help_type, help_link, help_text, helper_text_image, created_by
) VALUES (
    :id, :question, :type,
    :option_1, :option_2, :option_3, :option_4,
    :is_correct_1, :is_correct_2, :is_correct_3, :is_correct_4,
    :explanation_1, :explanation_2, :explanation_3, :explanation_4,
    :possibility_1, :possibility_2, :possibility_3, :possibility_4,
    :multiple, :description_image,
    :option_1_image, :option_2_image, :option_3_image, :option_4_image,
    :category_id, :difficulty, :mark,
    :help_show, :help_type, :help_link, :help_text, :helper_text_image, :created_by
);

-- name: update-question
UPDATE questions SET
    question = :question,
    option_1 = :option_1, option_2 = :option_2, option_3 = :option_3, option_4 = :option_4,
    is_correct_1 = :is_correct_1, is_correct_2 = :is_correct_2,
    is_correct_3 = :is_correct_3, is_correct_4 = :is_correct_4,
    explanation_1 = :explanation_1, explanation_2 = :explanation_2,
    explanation_3 = :explanation_3, explanation_4 = :explanation_4,
    possibility_1 = :possibility_1, possibility_2 = :possibility_2,
    possibility_3 = :possibility_3, possibility_4 = :possibility_4,
    multiple = :multiple, description_image = :description_image,
    option_1_image = :option_1_image, option_2_image = :option_2_image,
    option_3_image = :option_3_image, option_4_image = :option_4_image,
    difficulty = :difficulty, mark = :mark,
    help_show = :help_show, help_type = :help_type, help_link = :help_link,
    help_text = :help_text, helper_text_image = :helper_text_image,
    updated_at = NOW()
WHERE id = :id;

-- name: get-question
SELECT * FROM questions WHERE id = $1;

-- name: query-category-questions
SELECT * FROM questions WHERE category_id = $1 ORDER BY updated_at DESC, id;

-- name: delete-question
DELETE FROM questions WHERE id = $1;

-- name: get-help-quiz
SELECT * FROM question_help_quiz WHERE question_id = ANY($1) ORDER BY question_id, idx;

-- name: delete-help-quiz
DELETE FROM question_help_quiz WHERE question_id = $1;

-- name: insert-help-quiz
INSERT INTO question_help_quiz (question_id, idx, quiz_question, choice_1, choice_2, choice_3, correct_choice)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: pick-question-ids
-- Candidate questions for an exam row: $1 category, $2 mark, $3 type ('' = any),
-- $4 ids to leave out.
SELECT id FROM questions
WHERE category_id = $1 AND mark = $2 AND ($3 = '' OR type = $3) AND NOT (id = ANY($4))
ORDER BY id;

-- name: query-category-breakdown
-- How many questions exist per (category, type, mark), for the exam editor.
SELECT category_id, type, mark, COUNT(*) AS count
FROM questions
WHERE ($1 = '' OR category_id IN (SELECT id FROM question_categories WHERE partner_id = $1))
GROUP BY category_id, type, mark
ORDER BY category_id, type, mark;

-- ---------------------------------------------------------------------------
-- exams
-- ---------------------------------------------------------------------------
-- name: insert-exam
INSERT INTO exams (
    id, title, short_uuid, exam_mode, image, description, instructions,
    enable_certification, expiry, is_public, enable_payment, price,
    evaluation_required, evaluation_ends_in_days, question_type,
    total_questions, total_marks, randomize_questions, pass_percentage,
    show_result, show_result_after_date, duration,
    enable_calculator, disable_copy_paste, enable_video_proctoring, enable_screen_recording,
    max_warning_count, certificate_template_id, partner_id, partner_manages_questions,
    enable_chat, leaderboard, leaderboard_rows, created_by
) VALUES (
    :id, :title, :short_uuid, :exam_mode, :image, :description, :instructions,
    :enable_certification, :expiry, :is_public, :enable_payment, :price,
    :evaluation_required, :evaluation_ends_in_days, :question_type,
    :total_questions, :total_marks, :randomize_questions, :pass_percentage,
    :show_result, :show_result_after_date, :duration,
    :enable_calculator, :disable_copy_paste, :enable_video_proctoring, :enable_screen_recording,
    :max_warning_count, :certificate_template_id, :partner_id, :partner_manages_questions,
    :enable_chat, :leaderboard, :leaderboard_rows, :created_by
);

-- name: update-exam
UPDATE exams SET
    title = :title, exam_mode = :exam_mode, image = :image, description = :description,
    instructions = :instructions, enable_certification = :enable_certification, expiry = :expiry,
    is_public = :is_public, enable_payment = :enable_payment, price = :price,
    evaluation_required = :evaluation_required, evaluation_ends_in_days = :evaluation_ends_in_days,
    question_type = :question_type, total_questions = :total_questions, total_marks = :total_marks,
    randomize_questions = :randomize_questions, pass_percentage = :pass_percentage,
    show_result = :show_result, show_result_after_date = :show_result_after_date, duration = :duration,
    enable_calculator = :enable_calculator, disable_copy_paste = :disable_copy_paste,
    enable_video_proctoring = :enable_video_proctoring, enable_screen_recording = :enable_screen_recording,
    max_warning_count = :max_warning_count, certificate_template_id = :certificate_template_id,
    partner_id = :partner_id, partner_manages_questions = :partner_manages_questions,
    enable_chat = :enable_chat, leaderboard = :leaderboard, leaderboard_rows = :leaderboard_rows,
    updated_at = NOW()
WHERE id = :id;

-- name: get-exam
SELECT * FROM exams WHERE id = $1;

-- name: exam-id-exists
SELECT EXISTS (SELECT 1 FROM exams WHERE id = $1);

-- name: query-exams
-- $1 partner scope ('' = all), $2 search text ('' = all), $3 limit.
-- Most recently scheduled (or edited) first.
SELECT e.* FROM exams e
WHERE ($1 = '' OR e.partner_id = $1)
  AND ($2 = '' OR e.title ILIKE '%' || $2 || '%')
ORDER BY GREATEST(e.updated_at, COALESCE((SELECT MAX(s.start_date_time) FROM schedules s WHERE s.exam_id = e.id), e.updated_at)) DESC, e.id
LIMIT $3;

-- name: delete-exam
DELETE FROM exams WHERE id = $1;

-- name: get-exam-category-settings
SELECT category_id, no_of_questions, mark_per_question FROM exam_category_settings
WHERE exam_id = $1 ORDER BY idx, id;

-- name: delete-exam-category-settings
DELETE FROM exam_category_settings WHERE exam_id = $1;

-- name: insert-exam-category-setting
INSERT INTO exam_category_settings (exam_id, idx, category_id, no_of_questions, mark_per_question)
VALUES ($1, $2, $3, $4, $5);

-- name: get-exam-questions
SELECT eq.question_id, eq.idx, q.question, q.mark, q.type, q.category_id
FROM exam_questions eq JOIN questions q ON q.id = eq.question_id
WHERE eq.exam_id = $1 ORDER BY eq.idx, eq.question_id;

-- name: delete-exam-questions
DELETE FROM exam_questions WHERE exam_id = $1;

-- name: insert-exam-question
INSERT INTO exam_questions (exam_id, question_id, idx) VALUES ($1, $2, $3);

-- name: delete-exam-question
DELETE FROM exam_questions WHERE exam_id = $1 AND question_id = $2;
