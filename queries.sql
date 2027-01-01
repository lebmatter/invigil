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
       COALESCE((SELECT partner_id FROM partner_users pu WHERE pu.user_id = u.id), '') AS partner_id,
       COALESCE(ARRAY(SELECT team_id FROM exam_team_managers m WHERE m.user_id = u.id ORDER BY team_id), '{}') AS teams,
       visible_teams(u.id, 'questions') AS question_teams, visible_teams(u.id, 'results') AS result_teams
FROM users u WHERE u.id = $1;

-- name: get-user-by-email
SELECT u.*, COALESCE(ARRAY(SELECT role FROM user_roles r WHERE r.user_id = u.id ORDER BY role), '{}') AS roles,
       COALESCE((SELECT partner_id FROM partner_users pu WHERE pu.user_id = u.id), '') AS partner_id,
       COALESCE(ARRAY(SELECT team_id FROM exam_team_managers m WHERE m.user_id = u.id ORDER BY team_id), '{}') AS teams,
       visible_teams(u.id, 'questions') AS question_teams, visible_teams(u.id, 'results') AS result_teams
FROM users u WHERE LOWER(u.email) = LOWER($1);

-- name: get-user-by-oidc-subject
SELECT u.*, COALESCE(ARRAY(SELECT role FROM user_roles r WHERE r.user_id = u.id ORDER BY role), '{}') AS roles,
       COALESCE((SELECT partner_id FROM partner_users pu WHERE pu.user_id = u.id), '') AS partner_id,
       COALESCE(ARRAY(SELECT team_id FROM exam_team_managers m WHERE m.user_id = u.id ORDER BY team_id), '{}') AS teams,
       visible_teams(u.id, 'questions') AS question_teams, visible_teams(u.id, 'results') AS result_teams
FROM users u WHERE u.oidc_subject = $1 AND $1 != '';

-- name: query-users
-- $1 search text, $2 role filter ('' = any), $3 offset, $4 limit,
-- $5 sort column ('' = newest first), $6 'asc' or 'desc',
-- $7 'active' or 'disabled' ('' = both)
SELECT u.*, COALESCE(ARRAY(SELECT role FROM user_roles r WHERE r.user_id = u.id ORDER BY role), '{}') AS roles,
       COALESCE((SELECT partner_id FROM partner_users pu WHERE pu.user_id = u.id), '') AS partner_id,
       COALESCE(ARRAY(SELECT team_id FROM exam_team_managers m WHERE m.user_id = u.id ORDER BY team_id), '{}') AS teams,
       visible_teams(u.id, 'questions') AS question_teams, visible_teams(u.id, 'results') AS result_teams,
       COUNT(*) OVER () AS total
FROM users u
WHERE ($1 = '' OR u.email ILIKE '%' || $1 || '%' OR u.full_name ILIKE '%' || $1 || '%')
  AND ($2 = '' OR EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = u.id AND r.role = $2))
  AND ($7 = '' OR u.enabled = ($7 = 'active'))
ORDER BY
  CASE WHEN $6 = 'asc' THEN CASE $5 WHEN 'name' THEN LOWER(u.full_name) WHEN 'email' THEN LOWER(u.email) END END ASC,
  CASE WHEN $6 = 'desc' THEN CASE $5 WHEN 'name' THEN LOWER(u.full_name) WHEN 'email' THEN LOWER(u.email) END END DESC,
  CASE WHEN $6 = 'asc' THEN CASE $5 WHEN 'last_login' THEN EXTRACT(EPOCH FROM u.last_login) WHEN 'enabled' THEN u.enabled::INT END END ASC NULLS FIRST,
  CASE WHEN $6 = 'desc' THEN CASE $5 WHEN 'last_login' THEN EXTRACT(EPOCH FROM u.last_login) WHEN 'enabled' THEN u.enabled::INT END END DESC NULLS LAST,
  u.id DESC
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

-- name: upgrade-email-template-default
-- $3 is a body an earlier release installed: a template still on it was never edited.
UPDATE email_templates SET body = $2 WHERE id = $1 AND body = $3;

-- name: insert-outbox
-- $4 is now: when the message is queued, and due; $5 the certificate the
-- mail is about, or NULL; $6 its type ('email'); $7 its priority.
INSERT INTO outbox (recipient, subject, body, created_at, next_attempt_at, certificate_id, type, priority)
VALUES ($1, $2, $3, $4, $4, $5, $6, $7) RETURNING id;

-- name: claim-outbox
-- Leases a batch of due messages of one type to the caller, most urgent
-- first, then oldest: $1 is now, $2 when the lease runs out, $3 the batch
-- size, $4 the type its worker sends.
-- A leased message is hidden from every worker until then, so nothing is
-- held locked while it is being sent, and one claimed by a process that
-- died is picked up again once the lease is over.
UPDATE outbox SET next_attempt_at = $2
WHERE id IN (
    SELECT id FROM outbox
    WHERE status = 'Pending' AND type = $4 AND next_attempt_at <= $1
    ORDER BY priority, id LIMIT $3 FOR UPDATE SKIP LOCKED
)
RETURNING id, recipient, subject, body, attempts, certificate_id, priority, created_at;

-- name: mark-outbox-sent
-- $2 is now.
UPDATE outbox SET status = 'Sent', sent_at = $2, attempts = attempts + 1, last_error = '' WHERE id = $1;

-- name: mark-outbox-failed
-- $3 is the maximum number of attempts before the mail is given up on, $4
-- when to try again.
UPDATE outbox SET attempts = attempts + 1, last_error = $2, next_attempt_at = $4,
       status = CASE WHEN attempts + 1 >= $3 THEN 'Failed' ELSE 'Pending' END
WHERE id = $1;

-- name: defer-outbox
-- The provider asked to slow down: the message waits until $2 without the
-- try counting; $3 is what it said.
UPDATE outbox SET next_attempt_at = $2, last_error = $3 WHERE id = $1;

-- name: get-outbox
SELECT id, recipient, subject, body, status, attempts, last_error, certificate_id FROM outbox WHERE id = $1;

-- name: query-outbox
-- The admin page's outbox, without the bodies. $1 search (recipient or
-- subject), $2 status ('' = any), $3 offset, $4 limit, $5 sort column
-- ('' = newest first), $6 'asc' or 'desc', $7 one message's id (0 = any),
-- $8 one recipient, exactly ('' = any), $9 type ('' = any). The recipient's
-- account, when there is one, is joined by email.
SELECT o.id, o.type, o.priority, o.recipient, o.subject, o.status, o.attempts, o.last_error, o.created_at, o.sent_at,
       o.next_attempt_at, o.certificate_id, u.id AS user_id, COALESCE(u.full_name, '') AS user_name,
       COUNT(*) OVER () AS total
FROM outbox o
LEFT JOIN users u ON o.type = 'email' AND LOWER(u.email) = LOWER(o.recipient)
WHERE ($1 = '' OR o.recipient ILIKE '%' || $1 || '%' OR o.subject ILIKE '%' || $1 || '%')
  AND ($2 = '' OR o.status = $2)
  AND ($7::bigint = 0 OR o.id = $7)
  AND ($8 = '' OR LOWER(o.recipient) = LOWER($8))
  AND ($9 = '' OR o.type = $9)
ORDER BY
  CASE WHEN $6 = 'asc' THEN CASE $5 WHEN 'recipient' THEN LOWER(o.recipient) WHEN 'subject' THEN LOWER(o.subject) WHEN 'status' THEN o.status WHEN 'type' THEN o.type END END ASC,
  CASE WHEN $6 = 'desc' THEN CASE $5 WHEN 'recipient' THEN LOWER(o.recipient) WHEN 'subject' THEN LOWER(o.subject) WHEN 'status' THEN o.status WHEN 'type' THEN o.type END END DESC,
  CASE WHEN $6 = 'asc' THEN CASE $5 WHEN 'queued' THEN EXTRACT(EPOCH FROM o.created_at) WHEN 'sent' THEN EXTRACT(EPOCH FROM o.sent_at) WHEN 'attempts' THEN o.attempts WHEN 'priority' THEN o.priority END END ASC NULLS FIRST,
  CASE WHEN $6 = 'desc' THEN CASE $5 WHEN 'queued' THEN EXTRACT(EPOCH FROM o.created_at) WHEN 'sent' THEN EXTRACT(EPOCH FROM o.sent_at) WHEN 'attempts' THEN o.attempts WHEN 'priority' THEN o.priority END END DESC NULLS LAST,
  o.id DESC
OFFSET $3 LIMIT $4;

-- name: get-outbox-body
SELECT body FROM outbox WHERE id = $1;

-- name: purge-outbox
-- Deletes up to $2 messages queued before $1 that were sent or given up
-- on, oldest first. A pending message is kept, however old: it is still to
-- be delivered.
DELETE FROM outbox WHERE id IN (
    SELECT id FROM outbox WHERE status <> 'Pending' AND created_at < $1
    ORDER BY created_at LIMIT $2
);

-- ---------------------------------------------------------------------------
-- bulk imports
-- ---------------------------------------------------------------------------
-- name: insert-user-import
-- A user list for the worker. $6 is the batch the users join, or NULL for an
-- import of the admin page; $7 the kind, $8 the file's name.
INSERT INTO bulk_imports (created_by, send_invite, csv, total, created_at, updated_at, batch_id, kind, target, filename)
VALUES ($1, $2, $3, $4, $5, $5, $6, $7, COALESCE($6, ''), $8) RETURNING id;

-- name: insert-finished-import
-- A question or exam file, checked and saved (or refused) in the request:
-- recorded as it ended. $1 kind, $2 by, $3 Done or Failed, $4 target, $5 file
-- name, $6 rows, $7 created, $8 failed, $9 failures, $10 error, $11 now.
INSERT INTO bulk_imports (kind, created_by, status, target, filename, csv, total, processed, created, failed, failures, error,
                          created_at, updated_at, finished_at)
VALUES ($1, $2, $3, $4, $5, '', $6, $6, $7, $8, $9, $10, $11, $11, $11) RETURNING id;

-- name: get-user-import
SELECT id, kind, status, send_invite, target, filename, total, processed, created, existing, failed, failures, error, created_at, finished_at
FROM bulk_imports WHERE id = $1;

-- name: get-latest-user-import
-- The latest import of the admin page; those into a batch belong to the
-- studio.
SELECT id, kind, status, send_invite, target, filename, total, processed, created, existing, failed, failures, error, created_at, finished_at
FROM bulk_imports WHERE kind = 'users' ORDER BY id DESC LIMIT 1;

-- name: get-batch-user-import
-- An import into batch $1: the one with id $2, or the latest when $2 is 0.
SELECT id, kind, status, send_invite, target, filename, total, processed, created, existing, failed, failures, error, created_at, finished_at
FROM bulk_imports WHERE batch_id = $1 AND ($2 = 0 OR id = $2) ORDER BY id DESC LIMIT 1;

-- name: query-bulk-imports
-- The import history, newest first: those of user $1 (0 = everyone's), of
-- kind $2 ('' = any), older than id $3 (0 = from the newest), $4 at most.
-- The failures are left out: get-bulk-import has them.
SELECT i.id, i.kind, i.status, i.send_invite, i.target, i.filename, i.total, i.processed, i.created, i.existing,
       i.failed, i.error, i.created_at, i.finished_at,
       i.created_by, COALESCE(u.email, '') AS created_by_email, COALESCE(u.full_name, '') AS created_by_name
FROM bulk_imports i LEFT JOIN users u ON u.id = i.created_by
WHERE ($1 = 0 OR i.created_by = $1) AND ($2 = '' OR i.kind = $2) AND ($3 = 0 OR i.id < $3)
ORDER BY i.id DESC LIMIT $4;

-- name: get-bulk-import
-- One import of the history, with its failures and who ran it.
SELECT i.id, i.kind, i.status, i.send_invite, i.target, i.filename, i.total, i.processed, i.created, i.existing,
       i.failed, i.failures, i.error, i.created_at, i.finished_at,
       i.created_by, COALESCE(u.email, '') AS created_by_email, COALESCE(u.full_name, '') AS created_by_name
FROM bulk_imports i LEFT JOIN users u ON u.id = i.created_by
WHERE i.id = $1;

-- name: claim-user-import
-- Takes the oldest import that is waiting, or that is Running but has not
-- been touched since $2 (its worker died). $1 is now. SKIP LOCKED keeps two
-- workers from taking the same one. Only user lists ever wait.
UPDATE bulk_imports SET status = 'Running', updated_at = $1
WHERE id = (
    SELECT id FROM bulk_imports
    WHERE status = 'Pending' OR (status = 'Running' AND updated_at < $2)
    ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED
)
RETURNING id, send_invite, csv, processed, batch_id;

-- name: advance-user-import
-- Records one row: $2, $3 and $4 are 0 or 1 (created, existing, failed), $5
-- is a JSON array holding the failure, or an empty one. Only the first $6
-- failures are kept.
UPDATE bulk_imports SET processed = processed + 1, created = created + $2, existing = existing + $3,
       failed = failed + $4, updated_at = $7,
       failures = CASE WHEN jsonb_array_length(failures) < $6 THEN failures || $5::JSONB ELSE failures END
WHERE id = $1 AND status = 'Running';

-- name: release-user-import
-- Hands a Running import back, for the next worker to carry on with.
UPDATE bulk_imports SET status = 'Pending' WHERE id = $1 AND status = 'Running';

-- name: finish-user-import
-- $2 is Done or Failed, $3 the reason it failed, $4 now. The uploaded file
-- is dropped: it holds names and addresses and is of no further use.
UPDATE bulk_imports SET status = $2, error = $3, csv = '', updated_at = $4, finished_at = $4
WHERE id = $1 AND status = 'Running';

-- ---------------------------------------------------------------------------
-- partners
-- ---------------------------------------------------------------------------
-- name: insert-partner
INSERT INTO partners (id, logo, is_active, description) VALUES ($1, $2, $3, $4);

-- name: update-partner
UPDATE partners SET logo = $2, is_active = $3, description = $4, updated_at = NOW() WHERE id = $1;

-- name: get-partner
SELECT p.*, p.archived_at IS NOT NULL AS archived, p.archived_at AS archived_on, (SELECT COUNT(*) FROM partner_users pu WHERE pu.partner_id = p.id) AS user_count
FROM partners p WHERE p.id = $1;

-- name: query-partners
-- $1 only active partners (and not archived) when true
SELECT p.*, p.archived_at IS NOT NULL AS archived, p.archived_at AS archived_on, (SELECT COUNT(*) FROM partner_users pu WHERE pu.partner_id = p.id) AS user_count
FROM partners p WHERE (NOT $1 OR (p.is_active AND p.archived_at IS NULL)) ORDER BY p.id;

-- name: delete-partner
DELETE FROM partners WHERE id = $1;

-- name: get-partner-user-ids
SELECT user_id FROM partner_users WHERE partner_id = $1 ORDER BY user_id;

-- name: add-partner-user
INSERT INTO partner_users (partner_id, user_id) VALUES ($1, $2);

-- name: remove-partner-user
DELETE FROM partner_users WHERE partner_id = $1 AND user_id = $2;

-- ---------------------------------------------------------------------------
-- exam teams
-- ---------------------------------------------------------------------------
-- name: insert-team
INSERT INTO exam_teams (id, description, questions_visibility, results_visibility) VALUES ($1, $2, $3, $4);

-- name: update-team
UPDATE exam_teams SET description = $2, questions_visibility = $3, results_visibility = $4, updated_at = NOW()
WHERE id = $1;

-- name: get-team
SELECT t.*, t.archived_at IS NOT NULL AS archived, t.archived_at AS archived_on,
       (SELECT COUNT(*) FROM exam_team_managers m WHERE m.team_id = t.id) AS manager_count,
       (SELECT COUNT(*) FROM exams e WHERE e.team_id = t.id) AS exam_count,
       (SELECT COUNT(*) FROM question_categories c WHERE c.team_id = t.id) AS category_count,
       COALESCE(ARRAY(SELECT viewer_team_id FROM exam_team_shares s WHERE s.team_id = t.id AND s.kind = 'questions' ORDER BY 1), '{}') AS questions_teams,
       COALESCE(ARRAY(SELECT viewer_team_id FROM exam_team_shares s WHERE s.team_id = t.id AND s.kind = 'results' ORDER BY 1), '{}') AS results_teams
FROM exam_teams t WHERE t.id = $1;

-- name: query-teams
SELECT t.*, t.archived_at IS NOT NULL AS archived, t.archived_at AS archived_on,
       (SELECT COUNT(*) FROM exam_team_managers m WHERE m.team_id = t.id) AS manager_count,
       (SELECT COUNT(*) FROM exams e WHERE e.team_id = t.id) AS exam_count,
       (SELECT COUNT(*) FROM question_categories c WHERE c.team_id = t.id) AS category_count,
       COALESCE(ARRAY(SELECT viewer_team_id FROM exam_team_shares s WHERE s.team_id = t.id AND s.kind = 'questions' ORDER BY 1), '{}') AS questions_teams,
       COALESCE(ARRAY(SELECT viewer_team_id FROM exam_team_shares s WHERE s.team_id = t.id AND s.kind = 'results' ORDER BY 1), '{}') AS results_teams
FROM exam_teams t ORDER BY t.id;

-- name: delete-team
DELETE FROM exam_teams WHERE id = $1;

-- name: delete-team-shares
DELETE FROM exam_team_shares WHERE team_id = $1;

-- name: insert-team-share
INSERT INTO exam_team_shares (team_id, kind, viewer_team_id) VALUES ($1, $2, $3);

-- name: get-team-managers
SELECT u.id, u.email, u.full_name FROM exam_team_managers m JOIN users u ON u.id = m.user_id
WHERE m.team_id = $1 ORDER BY u.email;

-- name: add-team-manager
INSERT INTO exam_team_managers (team_id, user_id) VALUES ($1, $2);

-- name: remove-team-manager
DELETE FROM exam_team_managers WHERE team_id = $1 AND user_id = $2;

-- ---------------------------------------------------------------------------
-- question categories
-- ---------------------------------------------------------------------------
-- name: insert-category
INSERT INTO question_categories (id, partner_id, help_minimum_reading_time, team_id) VALUES ($1, $2, $3, $4);

-- name: get-category
SELECT c.*, c.archived_at IS NOT NULL AS archived, c.archived_at AS archived_on,
       (SELECT COUNT(*) FROM questions q WHERE q.category_id = c.id) AS question_count
FROM question_categories c WHERE c.id = $1;

-- name: query-categories
-- $1 partner scope ('' = all), $2 search text ('' = all), $3 limit,
-- $4 limit to teams $5 and to categories of no team (managers), $6 'live',
-- 'archived' or 'all'. question_count counts the live questions.
SELECT c.*, c.archived_at IS NOT NULL AS archived, c.archived_at AS archived_on,
       (SELECT COUNT(*) FROM questions q WHERE q.category_id = c.id AND q.archived_at IS NULL) AS question_count
FROM question_categories c
WHERE ($1 = '' OR c.partner_id = $1)
  AND (NOT $4::BOOLEAN OR COALESCE(c.team_id, '') = ANY($5::TEXT[]))
  AND ($2 = '' OR c.id ILIKE '%' || $2 || '%')
  AND CASE $6 WHEN 'all' THEN TRUE WHEN 'archived' THEN c.archived_at IS NOT NULL ELSE NOT (c.archived_at IS NOT NULL) END
ORDER BY c.created_at DESC, c.id
LIMIT $3;

-- name: query-admin-categories
-- The admin page's category list: every category, a page at a time.
-- $1 search (name), $2 team ('' = any, '-' = of no team), $3 partner
-- ('' = any, '-' = of no partner), $4 'live', 'archived' or 'all',
-- $5 offset, $6 limit, $7 sort column ('' = newest first), $8 'asc' or 'desc'.
SELECT c.*, c.archived_at IS NOT NULL AS archived, c.archived_at AS archived_on,
       (SELECT COUNT(*) FROM questions q WHERE q.category_id = c.id) AS question_count,
       (SELECT COUNT(DISTINCT s.exam_id) FROM exam_category_settings s WHERE s.category_id = c.id) AS exam_count,
       COUNT(*) OVER () AS total
FROM question_categories c
WHERE ($1 = '' OR c.id ILIKE '%' || $1 || '%')
  AND ($2 = '' OR ($2 = '-' AND c.team_id IS NULL) OR c.team_id = $2)
  AND ($3 = '' OR ($3 = '-' AND c.partner_id IS NULL) OR c.partner_id = $3)
  AND CASE $4 WHEN 'all' THEN TRUE WHEN 'archived' THEN c.archived_at IS NOT NULL ELSE c.archived_at IS NULL END
ORDER BY
  CASE WHEN $8 = 'asc' THEN CASE $7 WHEN 'name' THEN LOWER(c.id) WHEN 'team' THEN LOWER(COALESCE(c.team_id, '')) WHEN 'partner' THEN LOWER(COALESCE(c.partner_id, '')) END END ASC,
  CASE WHEN $8 = 'desc' THEN CASE $7 WHEN 'name' THEN LOWER(c.id) WHEN 'team' THEN LOWER(COALESCE(c.team_id, '')) WHEN 'partner' THEN LOWER(COALESCE(c.partner_id, '')) END END DESC,
  CASE WHEN $8 = 'asc' THEN CASE $7 WHEN 'questions' THEN (SELECT COUNT(*) FROM questions q WHERE q.category_id = c.id) WHEN 'exams' THEN (SELECT COUNT(DISTINCT s.exam_id) FROM exam_category_settings s WHERE s.category_id = c.id) WHEN 'reading' THEN c.help_minimum_reading_time WHEN 'created' THEN EXTRACT(EPOCH FROM c.created_at) END END ASC NULLS FIRST,
  CASE WHEN $8 = 'desc' THEN CASE $7 WHEN 'questions' THEN (SELECT COUNT(*) FROM questions q WHERE q.category_id = c.id) WHEN 'exams' THEN (SELECT COUNT(DISTINCT s.exam_id) FROM exam_category_settings s WHERE s.category_id = c.id) WHEN 'reading' THEN c.help_minimum_reading_time WHEN 'created' THEN EXTRACT(EPOCH FROM c.created_at) END END DESC NULLS LAST,
  c.created_at DESC, c.id
OFFSET $5 LIMIT $6;

-- name: update-category
UPDATE question_categories SET help_minimum_reading_time = $2 WHERE id = $1;

-- name: rename-category
-- A category's name is its id: questions and exams follow it (ON UPDATE CASCADE).
UPDATE question_categories SET id = $2 WHERE id = $1;

-- name: set-category-team
UPDATE question_categories SET team_id = $2 WHERE id = $1;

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

-- name: move-question
UPDATE questions SET category_id = $2, updated_at = NOW() WHERE id = $1;

-- name: get-question
SELECT q.*, (q.archived_at IS NOT NULL OR c.archived_at IS NOT NULL) AS archived,
       CASE WHEN q.archived_at IS NULL AND c.archived_at IS NOT NULL THEN 'category' ELSE '' END AS archived_via,
       COALESCE(q.archived_at, c.archived_at) AS archived_on
FROM questions q JOIN question_categories c ON c.id = q.category_id WHERE q.id = $1;

-- name: query-category-questions
SELECT q.*, (q.archived_at IS NOT NULL OR c.archived_at IS NOT NULL) AS archived,
       CASE WHEN q.archived_at IS NULL AND c.archived_at IS NOT NULL THEN 'category' ELSE '' END AS archived_via,
       COALESCE(q.archived_at, c.archived_at) AS archived_on
FROM questions q JOIN question_categories c ON c.id = q.category_id WHERE q.category_id = $1 ORDER BY q.updated_at DESC, q.id;

-- name: query-admin-questions
-- The admin page's question list: every question, a page at a time, with
-- its text without markup. A question is archived when it or its category is.
-- $1 search (text or id), $2 category ('' = any), $3 type ('' = any),
-- $4 difficulty ('' = any, '-' = none set), $5 team of its category
-- ('' = any, '-' = of no team), $6 'live', 'archived' or 'all', $7 offset,
-- $8 limit, $9 sort column ('' = most recently edited first), $10 'asc' or 'desc',
-- $11 partner of its category ('' = any, '-' = of no partner), $12 an exam
-- that holds it ('' = any).
SELECT q.id, LEFT(regexp_replace(q.question, '<[^>]*>', ' ', 'g'), 400) AS text, q.type, q.mark, q.difficulty,
       q.category_id, c.team_id, c.partner_id, q.updated_at,
       (q.archived_at IS NOT NULL OR c.archived_at IS NOT NULL) AS archived,
       CASE WHEN q.archived_at IS NULL AND c.archived_at IS NOT NULL THEN 'category' ELSE '' END AS archived_via,
       COALESCE(q.archived_at, c.archived_at) AS archived_on,
       (SELECT COUNT(*) FROM exam_questions eq WHERE eq.question_id = q.id) AS exam_count,
       COUNT(*) OVER () AS total
FROM questions q JOIN question_categories c ON c.id = q.category_id
WHERE ($1 = '' OR q.id ILIKE '%' || $1 || '%' OR regexp_replace(q.question, '<[^>]*>', ' ', 'g') ILIKE '%' || $1 || '%')
  AND ($2 = '' OR q.category_id = $2)
  AND ($3 = '' OR q.type = $3)
  AND ($4 = '' OR ($4 = '-' AND q.difficulty = '') OR q.difficulty = $4)
  AND ($5 = '' OR ($5 = '-' AND c.team_id IS NULL) OR c.team_id = $5)
  AND ($11 = '' OR ($11 = '-' AND c.partner_id IS NULL) OR c.partner_id = $11)
  AND ($12 = '' OR EXISTS (SELECT 1 FROM exam_questions eq WHERE eq.exam_id = $12 AND eq.question_id = q.id))
  AND CASE $6 WHEN 'all' THEN TRUE
              WHEN 'archived' THEN q.archived_at IS NOT NULL OR c.archived_at IS NOT NULL
              ELSE q.archived_at IS NULL AND c.archived_at IS NULL END
ORDER BY
  CASE WHEN $10 = 'asc' THEN CASE $9 WHEN 'question' THEN LOWER(regexp_replace(q.question, '<[^>]*>', ' ', 'g')) WHEN 'category' THEN LOWER(q.category_id) WHEN 'type' THEN q.type WHEN 'difficulty' THEN q.difficulty WHEN 'team' THEN LOWER(COALESCE(c.team_id, '')) END END ASC,
  CASE WHEN $10 = 'desc' THEN CASE $9 WHEN 'question' THEN LOWER(regexp_replace(q.question, '<[^>]*>', ' ', 'g')) WHEN 'category' THEN LOWER(q.category_id) WHEN 'type' THEN q.type WHEN 'difficulty' THEN q.difficulty WHEN 'team' THEN LOWER(COALESCE(c.team_id, '')) END END DESC,
  CASE WHEN $10 = 'asc' THEN CASE $9 WHEN 'mark' THEN q.mark WHEN 'exams' THEN (SELECT COUNT(*) FROM exam_questions eq WHERE eq.question_id = q.id) WHEN 'updated' THEN EXTRACT(EPOCH FROM q.updated_at) END END ASC NULLS FIRST,
  CASE WHEN $10 = 'desc' THEN CASE $9 WHEN 'mark' THEN q.mark WHEN 'exams' THEN (SELECT COUNT(*) FROM exam_questions eq WHERE eq.question_id = q.id) WHEN 'updated' THEN EXTRACT(EPOCH FROM q.updated_at) END END DESC NULLS LAST,
  q.updated_at DESC, q.id
OFFSET $7 LIMIT $8;

-- name: get-questions-by-ids
SELECT q.* FROM questions q WHERE q.id = ANY($1);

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
-- Archived questions, and those of an archived category, are never picked.
SELECT id FROM questions
WHERE category_id = $1 AND mark = $2 AND ($3 = '' OR type = $3) AND NOT (id = ANY($4))
  AND archived_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM question_categories c WHERE c.id = $1 AND c.archived_at IS NOT NULL)
ORDER BY id;

-- name: query-category-breakdown
-- How many questions exist per (category, type, mark), for the exam editor.
SELECT category_id, type, mark, COUNT(*) AS count
FROM questions
WHERE archived_at IS NULL
  AND category_id IN (SELECT id FROM question_categories WHERE archived_at IS NULL)
  AND ($1 = '' OR category_id IN (SELECT id FROM question_categories WHERE partner_id = $1))
  AND (NOT $2::BOOLEAN OR category_id IN (
        SELECT id FROM question_categories WHERE COALESCE(team_id, '') = ANY($3::TEXT[])))
GROUP BY category_id, type, mark
ORDER BY category_id, type, mark;

-- ---------------------------------------------------------------------------
-- exams
-- ---------------------------------------------------------------------------
-- name: insert-exam
INSERT INTO exams (
    id, title, short_uuid, image, description, instructions,
    enable_certification, expiry, is_public, enable_payment, price,
    evaluation_required, evaluation_ends_in_days, question_type,
    total_questions, total_marks, randomize_questions, question_subset, pass_percentage,
    show_result, show_result_after_date, allow_answer_review, duration,
    enable_calculator, enable_video_proctoring, enable_screen_recording, require_seb,
    max_warning_count, certificate_template_id, partner_id, partner_manages_questions,
    enable_chat, leaderboard, leaderboard_rows, created_by, team_id, demo_key,
    monitor_change_terminate, max_monitor_changes, fullscreen_exit_terminate, max_fullscreen_exits,
    no_webcam_terminate, no_webcam_seconds, no_face_terminate, no_face_seconds
) VALUES (
    :id, :title, :short_uuid, :image, :description, :instructions,
    :enable_certification, :expiry, :is_public, :enable_payment, :price,
    :evaluation_required, :evaluation_ends_in_days, :question_type,
    :total_questions, :total_marks, :randomize_questions, :question_subset, :pass_percentage,
    :show_result, :show_result_after_date, :allow_answer_review, :duration,
    :enable_calculator, :enable_video_proctoring, :enable_screen_recording, :require_seb,
    :max_warning_count, :certificate_template_id, :partner_id, :partner_manages_questions,
    :enable_chat, :leaderboard, :leaderboard_rows, :created_by, :team_id, :demo_key,
    :monitor_change_terminate, :max_monitor_changes, :fullscreen_exit_terminate, :max_fullscreen_exits,
    :no_webcam_terminate, :no_webcam_seconds, :no_face_terminate, :no_face_seconds
);

-- name: update-exam
UPDATE exams SET
    title = :title, image = :image, description = :description,
    instructions = :instructions, enable_certification = :enable_certification, expiry = :expiry,
    is_public = :is_public, enable_payment = :enable_payment, price = :price,
    evaluation_required = :evaluation_required, evaluation_ends_in_days = :evaluation_ends_in_days,
    question_type = :question_type, total_questions = :total_questions, total_marks = :total_marks,
    randomize_questions = :randomize_questions, question_subset = :question_subset, pass_percentage = :pass_percentage,
    show_result = :show_result, show_result_after_date = :show_result_after_date,
    allow_answer_review = :allow_answer_review, duration = :duration,
    enable_calculator = :enable_calculator,
    enable_video_proctoring = :enable_video_proctoring, enable_screen_recording = :enable_screen_recording, require_seb = :require_seb,
    max_warning_count = :max_warning_count, certificate_template_id = :certificate_template_id,
    partner_id = :partner_id, partner_manages_questions = :partner_manages_questions, team_id = :team_id,
    enable_chat = :enable_chat, leaderboard = :leaderboard, leaderboard_rows = :leaderboard_rows,
    monitor_change_terminate = :monitor_change_terminate, max_monitor_changes = :max_monitor_changes,
    fullscreen_exit_terminate = :fullscreen_exit_terminate, max_fullscreen_exits = :max_fullscreen_exits,
    no_webcam_terminate = :no_webcam_terminate, no_webcam_seconds = :no_webcam_seconds,
    no_face_terminate = :no_face_terminate, no_face_seconds = :no_face_seconds,
    updated_at = NOW()
WHERE id = :id;

-- name: get-exam
SELECT *, archived_at IS NOT NULL AS archived, archived_at AS archived_on FROM exams WHERE id = $1;

-- name: query-demo-exams
-- The exams imported from the built-in demo exams.
SELECT id, title, demo_key FROM exams WHERE demo_key IS NOT NULL;

-- name: exam-id-exists
SELECT EXISTS (SELECT 1 FROM exams WHERE id = $1);

-- name: query-exams
-- $1 partner scope ('' = all), $2 search text ('' = all), $3 limit,
-- $4 limit to teams $5 and to exams of no team (managers), $6 'live',
-- 'archived' or 'all'. Most recently scheduled (or edited) first.
SELECT e.*, e.archived_at IS NOT NULL AS archived, e.archived_at AS archived_on FROM exams e
WHERE ($1 = '' OR e.partner_id = $1)
  AND CASE $6 WHEN 'all' THEN TRUE WHEN 'archived' THEN e.archived_at IS NOT NULL ELSE NOT (e.archived_at IS NOT NULL) END
  AND (NOT $4::BOOLEAN OR COALESCE(e.team_id, '') = ANY($5::TEXT[]))
  AND ($2 = '' OR e.title ILIKE '%' || $2 || '%')
ORDER BY GREATEST(e.updated_at, COALESCE((SELECT MAX(s.start_date_time) FROM schedules s WHERE s.exam_id = e.id), e.updated_at)) DESC, e.id
LIMIT $3;

-- name: query-admin-exams
-- The admin page's exam list: every exam, a page at a time.
-- $1 search (title or id), $2 question type ('' = any), $3 team ('' = any,
-- '-' = exams of no team), $4 partner ('' = any, '-' = exams of no partner),
-- $5 'public' or 'private' ('' = both), $6 offset, $7 limit,
-- $8 sort column ('' = most recently edited first), $9 'asc' or 'desc',
-- $10 'seb' or 'any' (browser; '' = both), $11 certificate template ('' = any),
-- $12 'live', 'archived' or 'all'.
SELECT e.id, e.title, e.archived_at IS NOT NULL AS archived, e.archived_at AS archived_on, e.question_type, e.total_questions, e.total_marks, e.duration,
       e.pass_percentage, e.is_public, e.require_seb, e.team_id, e.partner_id, e.updated_at,
       (SELECT COUNT(*) FROM schedules s WHERE s.exam_id = e.id) AS schedule_count,
       COUNT(*) OVER () AS total
FROM exams e
WHERE ($1 = '' OR e.title ILIKE '%' || $1 || '%' OR e.id ILIKE '%' || $1 || '%')
  AND ($2 = '' OR e.question_type = $2)
  AND ($3 = '' OR ($3 = '-' AND e.team_id IS NULL) OR e.team_id = $3)
  AND ($4 = '' OR ($4 = '-' AND e.partner_id IS NULL) OR e.partner_id = $4)
  AND ($5 = '' OR e.is_public = ($5 = 'public'))
  AND ($10 = '' OR e.require_seb = ($10 = 'seb'))
  AND ($11 = '' OR e.certificate_template_id = $11)
  AND CASE $12 WHEN 'all' THEN TRUE WHEN 'archived' THEN e.archived_at IS NOT NULL ELSE NOT (e.archived_at IS NOT NULL) END
ORDER BY
  CASE WHEN $9 = 'asc' THEN CASE $8 WHEN 'title' THEN LOWER(e.title) WHEN 'type' THEN e.question_type WHEN 'team' THEN LOWER(COALESCE(e.team_id, '')) WHEN 'partner' THEN LOWER(COALESCE(e.partner_id, '')) END END ASC,
  CASE WHEN $9 = 'desc' THEN CASE $8 WHEN 'title' THEN LOWER(e.title) WHEN 'type' THEN e.question_type WHEN 'team' THEN LOWER(COALESCE(e.team_id, '')) WHEN 'partner' THEN LOWER(COALESCE(e.partner_id, '')) END END DESC,
  CASE WHEN $9 = 'asc' THEN CASE $8 WHEN 'questions' THEN e.total_questions WHEN 'marks' THEN e.total_marks WHEN 'duration' THEN e.duration WHEN 'schedules' THEN (SELECT COUNT(*) FROM schedules s WHERE s.exam_id = e.id) WHEN 'public' THEN e.is_public::INT WHEN 'updated' THEN EXTRACT(EPOCH FROM e.updated_at) END END ASC NULLS FIRST,
  CASE WHEN $9 = 'desc' THEN CASE $8 WHEN 'questions' THEN e.total_questions WHEN 'marks' THEN e.total_marks WHEN 'duration' THEN e.duration WHEN 'schedules' THEN (SELECT COUNT(*) FROM schedules s WHERE s.exam_id = e.id) WHEN 'public' THEN e.is_public::INT WHEN 'updated' THEN EXTRACT(EPOCH FROM e.updated_at) END END DESC NULLS LAST,
  e.updated_at DESC, e.id
OFFSET $6 LIMIT $7;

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

-- name: add-exam-question
-- Appends a question to an exam's set; adding one already there does nothing.
INSERT INTO exam_questions (exam_id, question_id, idx)
VALUES ($1, $2, COALESCE((SELECT MAX(idx) + 1 FROM exam_questions WHERE exam_id = $1), 0))
ON CONFLICT (exam_id, question_id) DO NOTHING;

-- name: query-exam-question-candidates
-- Questions of a category that are not in the exam yet: $1 exam, $2 category, $3 type ('' = any).
SELECT q.id AS question_id, q.question, q.mark, q.type, q.category_id, 0 AS idx
FROM questions q
WHERE q.category_id = $2 AND ($3 = '' OR q.type = $3) AND q.archived_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM exam_questions eq WHERE eq.exam_id = $1 AND eq.question_id = q.id)
ORDER BY q.updated_at DESC, q.id
LIMIT 500;

-- name: set-exam-totals
-- What one candidate's paper holds (see Core.paperTotals).
UPDATE exams SET total_questions = $2, total_marks = $3, question_subset = $4, updated_at = $5 WHERE id = $1;

-- name: count-exam-questions
SELECT COUNT(*) FROM exam_questions WHERE exam_id = $1;

-- name: exam-has-open-papers
SELECT EXISTS (SELECT 1 FROM submissions WHERE exam_id = $1 AND status = 'Started');

-- ---------------------------------------------------------------------------
-- schedules
-- ---------------------------------------------------------------------------
-- name: insert-schedule
INSERT INTO schedules (id, exam_id, short_uuid, badge, start_date_time, schedule_type,
                       schedule_expire_in_days, auto_assign_batch_users, created_by, answer_review)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: update-schedule
UPDATE schedules SET badge = $2, start_date_time = $3, schedule_type = $4,
    schedule_expire_in_days = $5, auto_assign_batch_users = $6, answer_review = $7, updated_at = NOW()
WHERE id = $1;

-- name: reserve-media-bytes
-- Counts an upload against the attempt's recording budget ($3 bytes in
-- all). No row comes back when it would go over.
UPDATE submissions SET media_bytes = media_bytes + $2
WHERE id = $1 AND media_bytes + $2 <= $3
RETURNING media_bytes;

-- name: ensure-app-secret
-- Stores a new secret under a name unless one is there already.
INSERT INTO app_secrets (name, value) VALUES ($1, $2) ON CONFLICT (name) DO NOTHING;

-- name: get-app-secret
SELECT value FROM app_secrets WHERE name = $1;

-- name: claim-upload
-- Marks an upload ticket used. No row comes back when it was already.
INSERT INTO upload_claims (object_key, expires_at) VALUES ($1, $2)
ON CONFLICT (object_key) DO NOTHING
RETURNING object_key;

-- name: release-upload
-- Lets a ticket be used again after its upload failed in transit.
DELETE FROM upload_claims WHERE object_key = $1;

-- name: delete-expired-upload-claims
DELETE FROM upload_claims WHERE expires_at < $1;

-- name: list-recordings-due
-- Attempts over, started before $1, whose recordings are still kept.
SELECT id FROM submissions
WHERE recordings_purged_at IS NULL AND exam_started_time IS NOT NULL AND status <> 'Started'
  AND COALESCE(exam_submitted_time, exam_started_time) < $1
ORDER BY COALESCE(exam_submitted_time, exam_started_time)
LIMIT $2;

-- name: stored-recording-bytes
-- What attempts whose recordings are kept have uploaded (counted as each
-- upload ticket is made), for the size limit Invigil enforces.
SELECT COALESCE(SUM(media_bytes), 0)::BIGINT FROM submissions
WHERE media_bytes > 0 AND recordings_purged_at IS NULL;

-- name: mark-recordings-purged
UPDATE submissions SET recordings_purged_at = NOW() WHERE id = $1;

-- name: upcoming-recording-minutes
-- Minutes of webcam video and of screen capture that the attempts of
-- schedules starting before $1, and not over at $2 (now), may record.
SELECT COALESCE(SUM(e.duration + sub.additional_time_given) FILTER (WHERE e.enable_video_proctoring), 0) AS video_minutes,
       COALESCE(SUM(e.duration + sub.additional_time_given) FILTER (WHERE e.enable_screen_recording), 0) AS screen_minutes,
       COUNT(DISTINCT s.id) AS schedules,
       COUNT(*) AS attempts
FROM submissions sub
JOIN schedules s ON s.id = sub.schedule_id
JOIN exams e ON e.id = sub.exam_id
WHERE sub.status IN ('Registered', 'Started')
  AND (e.enable_video_proctoring OR e.enable_screen_recording)
  AND s.start_date_time < $1
  AND s.start_date_time + make_interval(mins => e.duration)
      + CASE WHEN s.schedule_type = 'Flexible' THEN make_interval(days => s.schedule_expire_in_days) ELSE INTERVAL '0' END > $2;

-- name: get-schedule
SELECT s.*, e.title AS exam_title, e.duration, e.partner_id, e.team_id, e.certificate_template_id, e.evaluation_required,
       (s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL) AS archived,
       CASE WHEN s.archived_at IS NULL AND e.archived_at IS NOT NULL THEN 'exam' ELSE '' END AS archived_via,
       COALESCE(s.archived_at, e.archived_at) AS archived_on,
       (SELECT COUNT(*) FROM submissions sub WHERE sub.schedule_id = s.id) AS candidate_count
FROM schedules s JOIN exams e ON e.id = s.exam_id
WHERE s.id = $1;

-- name: get-schedule-by-uuid
SELECT s.*, e.title AS exam_title, e.duration, e.partner_id, e.team_id, e.certificate_template_id, e.evaluation_required,
       (s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL) AS archived,
       CASE WHEN s.archived_at IS NULL AND e.archived_at IS NOT NULL THEN 'exam' ELSE '' END AS archived_via,
       COALESCE(s.archived_at, e.archived_at) AS archived_on,
       (SELECT COUNT(*) FROM submissions sub WHERE sub.schedule_id = s.id) AS candidate_count
FROM schedules s JOIN exams e ON e.id = s.exam_id
WHERE s.short_uuid = $1;

-- name: query-schedules
-- $1 partner scope ('' = all), $2 exam ('' = all), $3 limit to teams $4
-- and to exams of no team (managers), $5 'live', 'archived' or 'all'.
-- Earliest first.
SELECT s.*, e.title AS exam_title, e.duration, e.partner_id, e.team_id, e.certificate_template_id, e.evaluation_required,
       (s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL) AS archived,
       CASE WHEN s.archived_at IS NULL AND e.archived_at IS NOT NULL THEN 'exam' ELSE '' END AS archived_via,
       COALESCE(s.archived_at, e.archived_at) AS archived_on,
       (SELECT COUNT(*) FROM submissions sub WHERE sub.schedule_id = s.id) AS candidate_count
FROM schedules s JOIN exams e ON e.id = s.exam_id
WHERE ($1 = '' OR e.partner_id = $1) AND ($2 = '' OR s.exam_id = $2)
  AND (NOT $3::BOOLEAN OR COALESCE(e.team_id, '') = ANY($4::TEXT[]))
  AND CASE $5 WHEN 'all' THEN TRUE WHEN 'archived' THEN (s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL) ELSE NOT ((s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL)) END
ORDER BY s.start_date_time, s.id;

-- name: delete-schedule
DELETE FROM schedules WHERE id = $1;

-- name: get-schedule-examiners
SELECT se.user_id, u.email, u.full_name, se.can_proctor, se.can_evaluate
FROM schedule_examiners se JOIN users u ON u.id = se.user_id
WHERE se.schedule_id = $1 ORDER BY se.user_id;

-- name: delete-schedule-examiners
DELETE FROM schedule_examiners WHERE schedule_id = $1;

-- name: insert-schedule-examiner
INSERT INTO schedule_examiners (schedule_id, user_id, can_proctor, can_evaluate) VALUES ($1, $2, $3, $4);

-- name: get-schedule-batches
SELECT batch_id FROM schedule_batches WHERE schedule_id = $1 ORDER BY batch_id;

-- name: delete-schedule-batches
DELETE FROM schedule_batches WHERE schedule_id = $1;

-- name: insert-schedule-batch
INSERT INTO schedule_batches (schedule_id, batch_id) VALUES ($1, $2);

-- name: query-auto-assign-schedules-for-batch
-- Schedules that enrol a batch's new members automatically.
SELECT sb.schedule_id FROM schedule_batches sb JOIN schedules s ON s.id = sb.schedule_id
JOIN exams e ON e.id = s.exam_id
WHERE sb.batch_id = $1 AND s.auto_assign_batch_users AND s.archived_at IS NULL AND e.archived_at IS NULL
ORDER BY sb.schedule_id;

-- ---------------------------------------------------------------------------
-- batches
-- ---------------------------------------------------------------------------
-- name: insert-batch
INSERT INTO batches (id, description, partner_id) VALUES ($1, $2, $3);

-- name: update-batch
UPDATE batches SET description = $2 WHERE id = $1;

-- name: get-batch
SELECT b.*, (SELECT COUNT(*) FROM batch_users bu WHERE bu.batch_id = b.id) AS user_count
FROM batches b WHERE b.id = $1;

-- name: query-batches
SELECT b.*, (SELECT COUNT(*) FROM batch_users bu WHERE bu.batch_id = b.id) AS user_count
FROM batches b WHERE ($1 = '' OR b.partner_id = $1) ORDER BY b.id;

-- name: delete-batch
DELETE FROM batches WHERE id = $1;

-- name: get-batch-users
SELECT bu.user_id, u.email, u.full_name, u.enabled
FROM batch_users bu JOIN users u ON u.id = bu.user_id
WHERE bu.batch_id = $1 ORDER BY u.full_name, u.email;

-- name: add-batch-user
INSERT INTO batch_users (batch_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: remove-batch-user
DELETE FROM batch_users WHERE batch_id = $1 AND user_id = $2;

-- ---------------------------------------------------------------------------
-- submissions: registration
-- ---------------------------------------------------------------------------
-- name: insert-submission
INSERT INTO submissions (id, schedule_id, exam_id, candidate_id, short_uuid, status, batch_id,
                         assigned_proctor_id, assigned_evaluator_id)
VALUES ($1, $2, $3, $4, $5, 'Registered', $6, $7, $8);

-- name: query-public-schedules
-- Schedules of public exams that have not closed at $1, earliest first.
SELECT s.*, e.title AS exam_title, e.duration, e.partner_id, e.team_id, e.certificate_template_id, e.evaluation_required,
       (s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL) AS archived,
       CASE WHEN s.archived_at IS NULL AND e.archived_at IS NOT NULL THEN 'exam' ELSE '' END AS archived_via,
       COALESCE(s.archived_at, e.archived_at) AS archived_on,
       0 AS candidate_count
FROM schedules s JOIN exams e ON e.id = s.exam_id
WHERE e.is_public AND e.archived_at IS NULL AND s.archived_at IS NULL
  AND s.start_date_time + make_interval(
        days => CASE WHEN s.schedule_type = 'Flexible' THEN s.schedule_expire_in_days ELSE 0 END,
        mins => e.duration) >= $1
ORDER BY s.start_date_time, s.id;

-- name: get-candidate-registrations
-- A candidate's submissions for a schedule, newest first.
SELECT id, status FROM submissions WHERE schedule_id = $1 AND candidate_id = $2 ORDER BY created_at DESC, id;

-- name: claim-exam-reminders
-- Marks up to $3 registered candidates as reminded whose exam starts after
-- $1 (now) and by $2 (an hour on), soonest first, and returns them. A
-- schedule or exam that is archived sends none. Rows are claimed with
-- SKIP LOCKED, so two servers never remind the same candidate.
UPDATE submissions sub SET reminder_sent_at = $1
FROM (
    SELECT s.id FROM submissions s
    JOIN schedules sc ON sc.id = s.schedule_id
    JOIN exams e ON e.id = s.exam_id
    WHERE s.status = 'Registered' AND s.reminder_sent_at IS NULL AND s.archived_at IS NULL
      AND sc.archived_at IS NULL AND e.archived_at IS NULL
      AND sc.start_date_time > $1 AND sc.start_date_time <= $2
    ORDER BY sc.start_date_time, s.id
    LIMIT $3
    FOR UPDATE OF s SKIP LOCKED
) due
WHERE sub.id = due.id
RETURNING sub.id, sub.schedule_id, sub.candidate_id;

-- name: skip-exam-reminder
-- A candidate registered within the hour before their exam: the
-- registration email stands in for the reminder. $1 schedule, $2
-- candidate, $3 now.
UPDATE submissions SET reminder_sent_at = $3
WHERE schedule_id = $1 AND candidate_id = $2 AND status = 'Registered' AND reminder_sent_at IS NULL;

-- name: reset-exam-reminders
-- The schedule's start moved: its registered candidates are reminded again
-- an hour before the new start.
UPDATE submissions SET reminder_sent_at = NULL WHERE schedule_id = $1 AND status = 'Registered';

-- name: reactivate-submission
UPDATE submissions SET status = 'Registered', updated_at = NOW()
WHERE id = $1 AND status = 'Registration Cancelled';

-- name: query-schedule-candidates
SELECT sub.id, u.email AS candidate, u.full_name AS candidate_name, sub.status, sub.total_marks,
       sub.result_status, e.total_marks AS exam_total_marks, sub.batch_id,
       (SELECT c.id FROM certificates c WHERE c.submission_id = sub.id) AS issued_certificate,
       (SELECT p.email FROM users p WHERE p.id = sub.assigned_proctor_id) AS assigned_proctor,
       (SELECT v.email FROM users v WHERE v.id = sub.assigned_evaluator_id) AS assigned_evaluator
FROM submissions sub
JOIN users u ON u.id = sub.candidate_id
JOIN exams e ON e.id = sub.exam_id
WHERE sub.schedule_id = $1
ORDER BY u.full_name, u.email, sub.created_at;

-- name: count-proctor-assignments
SELECT assigned_proctor_id AS user_id, COUNT(*) AS count FROM submissions
WHERE schedule_id = $1 AND assigned_proctor_id IS NOT NULL GROUP BY assigned_proctor_id;

-- name: count-evaluator-assignments
SELECT assigned_evaluator_id AS user_id, COUNT(*) AS count FROM submissions
WHERE schedule_id = $1 AND assigned_evaluator_id IS NOT NULL GROUP BY assigned_evaluator_id;

-- name: get-schedule-submission-ids
SELECT id FROM submissions WHERE schedule_id = $1 ORDER BY created_at, id;

-- name: set-submission-examiners
UPDATE submissions SET assigned_proctor_id = $2, assigned_evaluator_id = $3, updated_at = NOW() WHERE id = $1;

-- name: search-candidates
-- $1 search text, $2 partner scope ('' = all), $3 limit. A partner finds only
-- people in its own batches or registered for its own exams.
SELECT u.id, u.email, u.full_name FROM users u
WHERE u.enabled
  AND EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = u.id AND r.role = 'candidate')
  AND (u.email ILIKE '%' || $1 || '%' OR u.full_name ILIKE '%' || $1 || '%')
  AND ($2 = ''
       OR EXISTS (SELECT 1 FROM batch_users bu JOIN batches b ON b.id = bu.batch_id
                  WHERE bu.user_id = u.id AND b.partner_id = $2)
       OR EXISTS (SELECT 1 FROM submissions sub JOIN exams e ON e.id = sub.exam_id
                  WHERE sub.candidate_id = u.id AND e.partner_id = $2))
ORDER BY u.full_name, u.email
LIMIT $3;

-- ---------------------------------------------------------------------------
-- submissions: taking the exam
-- ---------------------------------------------------------------------------
-- name: get-submission
SELECT sub.*, u.email AS candidate, u.full_name AS candidate_name,
       (SELECT p.email FROM users p WHERE p.id = sub.assigned_proctor_id) AS assigned_proctor,
       (SELECT v.email FROM users v WHERE v.id = sub.assigned_evaluator_id) AS assigned_evaluator,
       (sub.archived_at IS NOT NULL OR s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL) AS archived,
       CASE WHEN sub.archived_at IS NOT NULL THEN '' WHEN s.archived_at IS NOT NULL THEN 'schedule'
            WHEN e.archived_at IS NOT NULL THEN 'exam' ELSE '' END AS archived_via,
       COALESCE(sub.archived_at, s.archived_at, e.archived_at) AS archived_on
FROM submissions sub JOIN users u ON u.id = sub.candidate_id
JOIN schedules s ON s.id = sub.schedule_id JOIN exams e ON e.id = sub.exam_id
WHERE sub.id = $1;

-- name: get-video-tiles
-- The proctor board's tiles in one go: each submission with whether its
-- exam records webcam video.
SELECT sub.*, e.enable_video_proctoring AS video_on
FROM submissions sub JOIN exams e ON e.id = sub.exam_id
WHERE sub.id = ANY($1::text[]);

-- name: get-submission-team
-- The team that owns a submission's exam (NULL = none).
SELECT e.team_id FROM submissions sub JOIN exams e ON e.id = sub.exam_id WHERE sub.id = $1;

-- name: query-candidate-submissions
-- $2: statuses to include.
SELECT sub.*, u.email AS candidate, u.full_name AS candidate_name,
       (SELECT p.email FROM users p WHERE p.id = sub.assigned_proctor_id) AS assigned_proctor,
       (SELECT v.email FROM users v WHERE v.id = sub.assigned_evaluator_id) AS assigned_evaluator
FROM submissions sub JOIN users u ON u.id = sub.candidate_id
WHERE sub.candidate_id = $1 AND sub.status = ANY($2::text[])
ORDER BY sub.created_at, sub.id;

-- name: query-due-submission-ids
-- Open submissions whose time is up at $1. This is only a prefilter for the
-- sweeper: the rule itself lives in core (submissionEnd), which re-checks
-- every row before closing it. $3 is the last id already seen: the sweeper
-- pages by id, past papers that failed to close.
SELECT sub.id FROM submissions sub
JOIN schedules s ON s.id = sub.schedule_id
JOIN exams e ON e.id = sub.exam_id
WHERE sub.status IN ('Registered', 'Started')
  AND (CASE WHEN s.schedule_type = 'Flexible' AND sub.status = 'Started' THEN sub.exam_started_time
            WHEN s.schedule_type = 'Flexible' THEN s.start_date_time + make_interval(days => s.schedule_expire_in_days)
            ELSE s.start_date_time END)
      + make_interval(mins => e.duration + sub.additional_time_given) <= $1
  AND sub.id > $3
ORDER BY sub.id
LIMIT $2;

-- name: start-submission
UPDATE submissions SET status = 'Started', exam_started_time = $2, updated_at = $2
WHERE id = $1 AND status = 'Registered';

-- name: lock-submission
-- Inside close's transaction: holds the row while the paper is scored.
SELECT status FROM submissions WHERE id = $1 FOR UPDATE;

-- name: close-submission
-- $2 new status, $7 the statuses it may be closed from. Guarded so a
-- submission is closed once, whoever gets there first.
UPDATE submissions
SET status = $2, exam_submitted_time = $3, total_marks = $4, evaluation_status = $5, result_status = $6,
    updated_at = $3
WHERE id = $1 AND status = ANY($7::text[]);

-- name: insert-answers
-- $2: question ids in the order this candidate gets them.
INSERT INTO answers (submission_id, question_id, seq_no)
SELECT $1, t.q, t.ord FROM unnest($2::text[]) WITH ORDINALITY AS t(q, ord)
ON CONFLICT (submission_id, seq_no) DO NOTHING;

-- name: count-answers
SELECT COUNT(*) FROM answers WHERE submission_id = $1;

-- name: get-answer
SELECT * FROM answers WHERE submission_id = $1 AND seq_no = $2;

-- name: get-answer-by-question
SELECT * FROM answers WHERE submission_id = $1 AND question_id = $2;

-- name: query-answers
SELECT * FROM answers WHERE submission_id = $1 ORDER BY seq_no;

-- name: query-schedule-answers
-- Every answer of a schedule's attempts, with its question, for the export.
SELECT sub.id AS submission, u.email AS candidate, u.full_name AS candidate_name, sub.status,
       a.seq_no, a.question_id, q.question, q.type AS question_type, q.mark AS max_mark,
       a.answer, a.is_correct, a.evaluation_status, a.mark, a.evaluator_response
FROM answers a
JOIN submissions sub ON sub.id = a.submission_id
JOIN users u ON u.id = sub.candidate_id
JOIN questions q ON q.id = a.question_id
WHERE sub.schedule_id = $1
ORDER BY u.email, sub.id, a.seq_no
LIMIT $2 OFFSET $3;

-- name: save-answer
-- Only while the paper is open. The share lock waits for a close under way
-- (lock-submission), so an answer is either in the scored total or refused.
UPDATE answers
SET answer = $2, marked_for_later = $3, is_correct = $4, evaluation_status = $5, mark = $6, updated_at = NOW()
WHERE id = $1 AND EXISTS (
    SELECT 1 FROM submissions s WHERE s.id = answers.submission_id AND s.status = 'Started' FOR SHARE
);

-- name: last-attempted-seq
SELECT COALESCE(MAX(seq_no), 0) FROM answers WHERE submission_id = $1 AND evaluation_status <> 'Not Attempted';

-- name: insert-message
INSERT INTO messages (submission_id, sender, from_user_id, message, type_of_message, warning_type, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: query-messages
SELECT id, sender, message, type_of_message, warning_type, created_at
FROM messages WHERE submission_id = $1 ORDER BY created_at, id;

-- name: get-termination-notice
-- The system's last critical message: why the exam was terminated.
SELECT message FROM messages
WHERE submission_id = $1 AND sender = 'System' AND type_of_message = 'Critical'
ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: count-warnings-of-type
-- Warnings raised by the candidate's own browser, by kind.
SELECT COUNT(*) FROM messages WHERE submission_id = $1 AND warning_type = $2 AND sender = 'Candidate';

-- name: bump-warning-count
UPDATE submissions SET warning_count = warning_count + 1 WHERE id = $1;

-- name: add-tracking
-- Counters accumulate in the row itself; concurrent posts cannot lose updates.
UPDATE submissions
SET face_count_changes = face_count_changes + $2,
    total_away_time = total_away_time + $3,
    total_distracted_time = total_distracted_time + $4,
    attention_score = $5
WHERE id = $1 AND status = 'Started';

-- name: set-attention-score
UPDATE submissions SET attention_score = $2 WHERE id = $1;

-- name: insert-gaze-samples
INSERT INTO gaze_samples (submission_id, samples) VALUES ($1, $2);

-- name: query-gaze-samples
SELECT samples FROM gaze_samples WHERE submission_id = $1 ORDER BY id;

-- ---------------------------------------------------------------------------
-- proctoring
-- ---------------------------------------------------------------------------
-- name: query-proctor-submissions
-- A proctor's candidates in the given statuses, with what the live board
-- shows for each.
SELECT sub.id, u.full_name AS candidate_name, sub.status, sub.additional_time_given, sub.attention_score,
       sub.schedule_id, s.start_date_time, s.schedule_type, s.schedule_expire_in_days, s.badge,
       e.duration, e.title AS exam_title, e.enable_video_proctoring, e.enable_chat,
       (SELECT COUNT(*) FROM messages m
         WHERE m.submission_id = sub.id AND m.type_of_message IN ('Warning', 'Critical')) AS warning_message_count,
       COALESCE((SELECT m.message FROM messages m WHERE m.submission_id = sub.id
                  ORDER BY m.created_at DESC, m.id DESC LIMIT 1), '') AS latest_message
FROM submissions sub
JOIN users u ON u.id = sub.candidate_id
JOIN schedules s ON s.id = sub.schedule_id
JOIN exams e ON e.id = sub.exam_id
WHERE sub.assigned_proctor_id = $1 AND sub.status = ANY($2::text[])
ORDER BY u.full_name, sub.id;

-- name: query-proctor-upcoming
-- Schedules starting in ($2, $3] where the proctor has candidates.
SELECT s.id AS schedule_id, e.title AS exam_title, s.badge, s.start_date_time, e.duration, COUNT(*) AS candidate_count
FROM submissions sub
JOIN schedules s ON s.id = sub.schedule_id
JOIN exams e ON e.id = s.exam_id
WHERE sub.assigned_proctor_id = $1 AND sub.status <> 'Registration Cancelled'
  AND s.start_date_time > $2 AND s.start_date_time <= $3
GROUP BY s.id, e.title, s.badge, s.start_date_time, e.duration
ORDER BY s.start_date_time, s.id;

-- name: query-archive-submissions
-- The finished submissions of a schedule, for the proctor archive.
-- $2: a proctor's user id, or 0 for every proctor's candidates.
SELECT sub.id, u.full_name AS candidate_name, sub.status, sub.attention_score,
       sub.exam_started_time, sub.exam_submitted_time,
       COALESCE((SELECT p.email FROM users p WHERE p.id = sub.assigned_proctor_id), '') AS assigned_proctor,
       e.enable_video_proctoring, e.enable_chat,
       (SELECT COUNT(*) FROM messages m
         WHERE m.submission_id = sub.id AND m.type_of_message IN ('Warning', 'Critical')) AS warning_message_count,
       COALESCE((SELECT m.message FROM messages m WHERE m.submission_id = sub.id
                  ORDER BY m.created_at DESC, m.id DESC LIMIT 1), '') AS latest_message
FROM submissions sub
JOIN users u ON u.id = sub.candidate_id
JOIN exams e ON e.id = sub.exam_id
WHERE sub.schedule_id = $1
  AND sub.status IN ('Submitted', 'Terminated', 'Not Attempted')
  AND ($2 = 0 OR sub.assigned_proctor_id = $2)
ORDER BY u.full_name, sub.id;

-- name: set-submission-proctor
UPDATE submissions SET assigned_proctor_id = $2, updated_at = NOW() WHERE id = $1;

-- name: set-submission-evaluator
UPDATE submissions SET assigned_evaluator_id = $2, updated_at = NOW() WHERE id = $1;

-- ---------------------------------------------------------------------------
-- evaluation
-- ---------------------------------------------------------------------------
-- name: query-evaluator-pending
-- Submitted papers waiting for this evaluator, while the exam's evaluation
-- window (3 days unless set) is open at $2. Oldest first.
SELECT sub.id AS submission_id, sub.exam_id, e.title, sub.status, sub.evaluation_status,
       sub.schedule_id, s.badge, sub.exam_submitted_time
FROM submissions sub
JOIN exams e ON e.id = sub.exam_id
JOIN schedules s ON s.id = sub.schedule_id
WHERE sub.assigned_evaluator_id = $1 AND sub.candidate_id <> $1
  AND sub.status = 'Submitted' AND sub.evaluation_status = 'Pending'
  AND sub.exam_submitted_time + make_interval(
        days => CASE WHEN e.evaluation_ends_in_days > 0 THEN e.evaluation_ends_in_days ELSE 3 END) >= $2
ORDER BY sub.exam_submitted_time, sub.id;

-- name: query-evaluation-answers
SELECT a.id, a.seq_no, a.question_id, q.question, q.type AS question_type, q.mark AS max_marks,
       a.answer, a.is_correct, a.evaluation_status, a.evaluator_response, a.mark
FROM answers a JOIN questions q ON q.id = a.question_id
WHERE a.submission_id = $1
ORDER BY a.seq_no;

-- name: set-answer-mark
-- Only answers that need an evaluator: never an auto-graded or blank one.
UPDATE answers
SET mark = $2, evaluator_response = $3, evaluator_id = $4, evaluation_status = 'Done', updated_at = NOW()
WHERE id = $1 AND evaluation_status IN ('Pending', 'Done');

-- name: set-submission-score
-- $5 now: the paper's evaluated_at when this finishes a pending evaluation.
UPDATE submissions
SET total_marks = $2, evaluation_status = $3, result_status = $4, updated_at = NOW(),
    evaluated_at = CASE WHEN evaluation_status = 'Pending' AND $3 = 'Finished' THEN $5::TIMESTAMPTZ ELSE evaluated_at END
WHERE id = $1 AND status = 'Submitted';

-- ---------------------------------------------------------------------------
-- admin: submission review and schedule operations
-- ---------------------------------------------------------------------------
-- name: query-admin-submissions
-- $1 search (candidate email or name, or a submission id), $2 status
-- ('' = any), $3 schedule ('' = any), $4 offset, $5 limit,
-- $6 sort column ('' = newest first), $7 'asc' or 'desc', $8 candidate's
-- user id (0 = any), $9 'live', 'archived' or 'all'.
SELECT sub.id, sub.status, sub.result_status, sub.evaluation_status, sub.total_marks, sub.warning_count,
       sub.attention_score, sub.additional_time_given, sub.exam_started_time, sub.exam_submitted_time,
       u.email AS candidate, u.full_name AS candidate_name,
       sub.schedule_id, e.title AS exam_title, e.total_marks AS exam_total_marks,
       (SELECT p.email FROM users p WHERE p.id = sub.assigned_proctor_id) AS assigned_proctor,
       (SELECT v.email FROM users v WHERE v.id = sub.assigned_evaluator_id) AS assigned_evaluator,
       (sub.archived_at IS NOT NULL OR s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL) AS archived,
       CASE WHEN sub.archived_at IS NOT NULL THEN '' WHEN s.archived_at IS NOT NULL THEN 'schedule'
            WHEN e.archived_at IS NOT NULL THEN 'exam' ELSE '' END AS archived_via,
       COALESCE(sub.archived_at, s.archived_at, e.archived_at) AS archived_on,
       COUNT(*) OVER () AS total
FROM submissions sub
JOIN users u ON u.id = sub.candidate_id
JOIN schedules s ON s.id = sub.schedule_id
JOIN exams e ON e.id = sub.exam_id
WHERE ($1 = '' OR sub.id = $1 OR u.email ILIKE '%' || $1 || '%' OR u.full_name ILIKE '%' || $1 || '%')
  AND ($2 = '' OR sub.status = $2)
  AND ($3 = '' OR sub.schedule_id = $3)
  AND ($8::bigint = 0 OR sub.candidate_id = $8)
  AND CASE $9 WHEN 'all' THEN TRUE WHEN 'archived' THEN (sub.archived_at IS NOT NULL OR s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL) ELSE NOT ((sub.archived_at IS NOT NULL OR s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL)) END
ORDER BY
  CASE WHEN $7 = 'asc' THEN CASE $6 WHEN 'candidate' THEN LOWER(u.full_name) WHEN 'exam' THEN LOWER(e.title) WHEN 'schedule' THEN LOWER(sub.schedule_id) WHEN 'status' THEN sub.status WHEN 'result' THEN sub.result_status END END ASC,
  CASE WHEN $7 = 'desc' THEN CASE $6 WHEN 'candidate' THEN LOWER(u.full_name) WHEN 'exam' THEN LOWER(e.title) WHEN 'schedule' THEN LOWER(sub.schedule_id) WHEN 'status' THEN sub.status WHEN 'result' THEN sub.result_status END END DESC,
  CASE WHEN $7 = 'asc' THEN CASE $6 WHEN 'marks' THEN sub.total_marks WHEN 'started' THEN EXTRACT(EPOCH FROM sub.exam_started_time) END END ASC NULLS FIRST,
  CASE WHEN $7 = 'desc' THEN CASE $6 WHEN 'marks' THEN sub.total_marks WHEN 'started' THEN EXTRACT(EPOCH FROM sub.exam_started_time) END END DESC NULLS LAST,
  sub.created_at DESC, sub.id
OFFSET $4 LIMIT $5;

-- name: query-leaderboard
-- $1 exam, $2 schedule ('' = the whole exam), $3 rows. Passed papers, best first;
-- the earlier submission wins a tie.
SELECT sub.candidate_id, u.full_name AS candidate_name, sub.total_marks,
       sub.exam_started_time, sub.exam_submitted_time
FROM submissions sub JOIN users u ON u.id = sub.candidate_id
WHERE sub.exam_id = $1 AND ($2 = '' OR sub.schedule_id = $2)
  AND sub.status = 'Submitted' AND sub.result_status = 'Passed'
ORDER BY sub.total_marks DESC, sub.exam_submitted_time ASC, sub.id
LIMIT $3;

-- name: get-leaderboard-rank
-- $1 exam, $2 schedule ('' = the whole exam), $3 submission. Its place among
-- the passed papers, ordered as query-leaderboard orders them; 0 when it is
-- not among them.
SELECT CASE WHEN me.status = 'Submitted' AND me.result_status = 'Passed' THEN 1 + (
         SELECT COUNT(*) FROM submissions o
         WHERE o.exam_id = $1 AND ($2 = '' OR o.schedule_id = $2)
           AND o.status = 'Submitted' AND o.result_status = 'Passed' AND o.id <> me.id
           AND (o.total_marks > me.total_marks
             OR (o.total_marks = me.total_marks AND (o.exam_submitted_time < me.exam_submitted_time
               OR (o.exam_submitted_time = me.exam_submitted_time AND o.id < me.id)))))
       ELSE 0 END
FROM submissions me WHERE me.id = $3;

-- name: get-leaderboard-stats
-- Over every submitted paper in the same scope, passed or not.
SELECT COUNT(*) AS participants, COALESCE(AVG(total_marks), 0) AS average,
       COALESCE(MAX(total_marks), 0) AS highest,
       COUNT(*) FILTER (WHERE result_status = 'Passed') AS passed
FROM submissions
WHERE exam_id = $1 AND ($2 = '' OR schedule_id = $2) AND status = 'Submitted';

-- ---------------------------------------------------------------------------
-- payments
-- ---------------------------------------------------------------------------
-- name: insert-payment
INSERT INTO payments (id, candidate_id, schedule_id, exam_id, razorpay_order_id, amount, currency, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8);

-- name: get-payment-by-order
SELECT p.id, p.candidate_id, p.schedule_id, p.exam_id, p.submission_id, p.razorpay_order_id, p.razorpay_payment_id,
       p.amount, p.currency, p.status, p.created_at, p.updated_at,
       u.email AS candidate, u.full_name AS candidate_name, e.title AS exam_title, 0 AS total
FROM payments p
JOIN users u ON u.id = p.candidate_id
JOIN exams e ON e.id = p.exam_id
WHERE p.razorpay_order_id = $1;

-- name: mark-payment-paid
-- Only an order still waiting can become paid.
UPDATE payments
SET status = 'Paid', razorpay_payment_id = $2, razorpay_signature = $3, submission_id = $4, updated_at = $5
WHERE id = $1 AND status = 'Created';

-- name: mark-payment-failed
UPDATE payments SET status = 'Failed', updated_at = $2 WHERE id = $1 AND status = 'Created';

-- name: query-payments
-- $1 search (candidate, exam, order or payment id), $2 status ('' = any), $3 offset, $4 limit,
-- $5 sort column ('' = newest first), $6 'asc' or 'desc', $7 one payment's id ('' = any),
-- $8 schedule ('' = any), $9 candidate's user id (0 = any).
SELECT p.id, p.candidate_id, p.schedule_id, p.exam_id, p.submission_id, p.razorpay_order_id, p.razorpay_payment_id,
       p.amount, p.currency, p.status, p.created_at, p.updated_at,
       u.email AS candidate, u.full_name AS candidate_name, e.title AS exam_title, COUNT(*) OVER () AS total
FROM payments p
JOIN users u ON u.id = p.candidate_id
JOIN exams e ON e.id = p.exam_id
WHERE ($1 = '' OR u.email ILIKE '%' || $1 || '%' OR u.full_name ILIKE '%' || $1 || '%' OR e.title ILIKE '%' || $1 || '%'
       OR p.razorpay_order_id = $1 OR p.razorpay_payment_id = $1)
  AND ($2 = '' OR p.status = $2)
  AND ($7 = '' OR p.id = $7)
  AND ($8 = '' OR p.schedule_id = $8)
  AND ($9::bigint = 0 OR p.candidate_id = $9)
ORDER BY
  CASE WHEN $6 = 'asc' THEN CASE $5 WHEN 'candidate' THEN LOWER(u.full_name) WHEN 'exam' THEN LOWER(e.title) WHEN 'status' THEN p.status WHEN 'order' THEN p.razorpay_order_id END END ASC,
  CASE WHEN $6 = 'desc' THEN CASE $5 WHEN 'candidate' THEN LOWER(u.full_name) WHEN 'exam' THEN LOWER(e.title) WHEN 'status' THEN p.status WHEN 'order' THEN p.razorpay_order_id END END DESC,
  CASE WHEN $6 = 'asc' THEN CASE $5 WHEN 'date' THEN EXTRACT(EPOCH FROM p.created_at) WHEN 'amount' THEN p.amount END END ASC NULLS FIRST,
  CASE WHEN $6 = 'desc' THEN CASE $5 WHEN 'date' THEN EXTRACT(EPOCH FROM p.created_at) WHEN 'amount' THEN p.amount END END DESC NULLS LAST,
  p.created_at DESC, p.id
OFFSET $3 LIMIT $4;

-- ---------------------------------------------------------------------------
-- analytics: $1 exam, $2 schedule ('' = every schedule of the exam)
-- ---------------------------------------------------------------------------
-- name: get-analytics-summary
SELECT COUNT(*) AS total_submissions,
       COUNT(*) FILTER (WHERE result_status = 'Passed') AS passed,
       COUNT(*) FILTER (WHERE result_status = 'Failed') AS failed,
       COUNT(*) FILTER (WHERE evaluation_status = 'Pending') AS pending_eval,
       COALESCE(AVG(total_marks), 0) AS avg_score,
       COALESCE(MAX(total_marks), 0) AS max_score,
       COALESCE(MIN(total_marks), 0) AS min_score,
       COALESCE(AVG(EXTRACT(EPOCH FROM (exam_submitted_time - exam_started_time))), 0) AS avg_completion_seconds
FROM submissions
WHERE exam_id = $1 AND ($2 = '' OR schedule_id = $2) AND status = 'Submitted';

-- name: query-analytics-scores
SELECT total_marks FROM submissions
WHERE exam_id = $1 AND ($2 = '' OR schedule_id = $2) AND status = 'Submitted';

-- name: query-analytics-answers
-- One row per answer of every finished paper, with its question.
SELECT a.question_id, a.is_correct, a.evaluation_status, a.mark,
       sub.id AS submission, sub.total_marks AS submission_score,
       q.question, q.mark AS max_mark, q.category_id, q.difficulty, q.type AS question_type
FROM answers a
JOIN submissions sub ON sub.id = a.submission_id
JOIN questions q ON q.id = a.question_id
WHERE sub.exam_id = $1 AND ($2 = '' OR sub.schedule_id = $2) AND sub.status IN ('Submitted', 'Terminated')
ORDER BY a.question_id, sub.id;

-- name: query-analytics-incidents
SELECT sub.id AS submission, u.email AS candidate, u.full_name AS candidate_name, sub.schedule_id, s.badge,
       sub.attention_score, sub.warning_count, m.warning_type, COUNT(*) AS cnt
FROM messages m
JOIN submissions sub ON sub.id = m.submission_id
JOIN users u ON u.id = sub.candidate_id
JOIN schedules s ON s.id = sub.schedule_id
WHERE sub.exam_id = $1 AND ($2 = '' OR sub.schedule_id = $2) AND m.type_of_message IN ('Warning', 'Critical')
GROUP BY sub.id, u.email, u.full_name, sub.schedule_id, s.badge, sub.attention_score, sub.warning_count, m.warning_type
ORDER BY u.full_name, sub.id, m.warning_type;

-- name: query-analytics-schedule-comparison
-- $1 exam. One row per schedule that has submitted papers, oldest first.
SELECT sub.schedule_id, s.start_date_time, s.badge, COUNT(*) AS candidate_count,
       COUNT(*) FILTER (WHERE sub.result_status = 'Passed') AS passed,
       COALESCE(AVG(sub.total_marks), 0) AS avg_score,
       COALESCE(AVG(EXTRACT(EPOCH FROM (sub.exam_submitted_time - sub.exam_started_time))), 0) AS avg_completion_seconds
FROM submissions sub JOIN schedules s ON s.id = sub.schedule_id
WHERE sub.exam_id = $1 AND sub.status = 'Submitted'
GROUP BY sub.schedule_id, s.start_date_time, s.badge
ORDER BY s.start_date_time, sub.schedule_id;

-- name: set-submission-extra-time
-- Only an attempt that can still change takes extra time.
UPDATE submissions SET additional_time_given = $2, updated_at = NOW()
WHERE id = $1 AND status IN ('Registered', 'Started');

-- name: query-open-submission-ids
SELECT id FROM submissions WHERE schedule_id = $1 AND status IN ('Registered', 'Started') ORDER BY id;

-- name: count-schedule-statuses
SELECT status, COUNT(*) AS count FROM submissions WHERE schedule_id = $1 GROUP BY status;

-- name: query-submitted-submission-ids
SELECT id FROM submissions WHERE schedule_id = $1 AND status = 'Submitted' ORDER BY id;

-- ---------------------------------------------------------------------------
-- uploads
-- ---------------------------------------------------------------------------
-- name: insert-upload
INSERT INTO uploads (filename, content_type, size_bytes, provider, created_by) VALUES ($1, $2, $3, $4, $5);

-- name: get-upload
SELECT filename, content_type, size_bytes FROM uploads WHERE filename = $1;

-- name: delete-upload
DELETE FROM uploads WHERE filename = $1;

-- ---------------------------------------------------------------------------
-- studio drafts
-- ---------------------------------------------------------------------------
-- name: get-draft
SELECT state FROM studio_drafts WHERE user_id = $1 AND kind = $2;

-- name: set-draft
INSERT INTO studio_drafts (user_id, kind, state) VALUES ($1, $2, $3)
ON CONFLICT (user_id, kind) DO UPDATE SET state = EXCLUDED.state, updated_at = NOW();

-- name: delete-draft
DELETE FROM studio_drafts WHERE user_id = $1 AND kind = $2;

-- ---------------------------------------------------------------------------
-- certificate templates
-- ---------------------------------------------------------------------------
-- name: query-certificate-template-ids
-- The templates an exam can pick: archived ones are left out.
SELECT id FROM certificate_templates WHERE archived_at IS NULL ORDER BY id;

-- name: query-certificate-templates
SELECT t.id, t.source, t.updated_at, t.archived_at IS NOT NULL AS archived, t.archived_at AS archived_on,
       (SELECT COUNT(*) FROM exams e WHERE e.certificate_template_id = t.id) AS exam_count
FROM certificate_templates t ORDER BY t.id;

-- name: get-certificate-template
SELECT t.id, t.source, t.updated_at, t.archived_at IS NOT NULL AS archived, t.archived_at AS archived_on,
       0 AS exam_count FROM certificate_templates t WHERE t.id = $1;

-- name: query-html-certificate-templates
-- Templates that are still HTML, from before certificates were drawn with
-- Typst. A Typst template does not start with a tag.
SELECT t.id, t.source, t.updated_at, 0 AS exam_count FROM certificate_templates t WHERE t.source ~ '^\s*<';

-- name: upsert-certificate-template
INSERT INTO certificate_templates (id, source) VALUES ($1, $2)
ON CONFLICT (id) DO UPDATE SET source = EXCLUDED.source, updated_at = NOW();

-- name: insert-certificate-template-if-missing
-- Also replaces a stored copy that is still an earlier stock version ($3:
-- SHA-256 hex digests of those), so that an unedited default gets fixes.
INSERT INTO certificate_templates (id, source) VALUES ($1, $2)
ON CONFLICT (id) DO UPDATE SET source = EXCLUDED.source, updated_at = NOW()
WHERE encode(sha256(convert_to(certificate_templates.source, 'UTF8')), 'hex') = ANY($3::TEXT[]);

-- name: delete-certificate-template
-- A template an exam or a training still uses stays.
DELETE FROM certificate_templates t
WHERE t.id = $1 AND NOT EXISTS (SELECT 1 FROM exams e WHERE e.certificate_template_id = t.id)
  AND NOT EXISTS (SELECT 1 FROM trainings tr WHERE tr.certificate_template_id = t.id);

-- ---------------------------------------------------------------------------
-- certificates
-- ---------------------------------------------------------------------------
-- name: query-certifiable-submissions
-- Passed papers of a schedule that have no certificate yet.
SELECT sub.id, sub.candidate_id, sub.total_marks, sub.exam_submitted_time,
       u.email AS candidate, u.full_name AS candidate_name
FROM submissions sub JOIN users u ON u.id = sub.candidate_id
WHERE sub.schedule_id = $1 AND sub.status = 'Submitted' AND sub.result_status = 'Passed'
  AND NOT EXISTS (SELECT 1 FROM certificates c WHERE c.submission_id = sub.id)
ORDER BY sub.id;

-- name: insert-certificate
-- $11 now.
INSERT INTO certificates (id, exam_id, schedule_id, submission_id, candidate_id, candidate_name, issue_date,
                          expiry_date, certificate_template_id, saved_params, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (submission_id) DO NOTHING;

-- name: get-certificate
-- exam_title is the training's title for a training's certificate.
SELECT c.id, COALESCE(c.exam_id, '') AS exam_id, COALESCE(c.schedule_id, '') AS schedule_id,
       COALESCE(c.submission_id, '') AS submission_id, COALESCE(c.training_id, '') AS training_id,
       c.candidate_id, c.candidate_name, c.issue_date,
       c.expiry_date, c.certificate_template_id, c.saved_params, c.email_sent_at, c.created_at,
       COALESCE(e.title, t.title, '') AS exam_title, e.partner_id, COALESCE(e.team_id, t.team_id) AS team_id,
       u.email AS candidate, 0 AS total
FROM certificates c
LEFT JOIN exams e ON e.id = c.exam_id
LEFT JOIN trainings t ON t.id = c.training_id
JOIN users u ON u.id = c.candidate_id
WHERE c.id = $1;

-- name: query-certificates
-- $1 search (certificate id, candidate name or email, exam title), $2 offset, $3 limit,
-- $4 sort column ('' = newest first), $5 'asc' or 'desc'.
SELECT c.id, COALESCE(c.exam_id, '') AS exam_id, COALESCE(c.schedule_id, '') AS schedule_id,
       COALESCE(c.submission_id, '') AS submission_id, COALESCE(c.training_id, '') AS training_id,
       c.candidate_id, c.candidate_name, c.issue_date,
       c.expiry_date, c.certificate_template_id, c.saved_params, c.email_sent_at, c.created_at,
       COALESCE(e.title, t.title, '') AS exam_title, e.partner_id, COALESCE(e.team_id, t.team_id) AS team_id,
       u.email AS candidate, COUNT(*) OVER () AS total
FROM certificates c
LEFT JOIN exams e ON e.id = c.exam_id
LEFT JOIN trainings t ON t.id = c.training_id
JOIN users u ON u.id = c.candidate_id
WHERE ($1 = '' OR c.id ILIKE '%' || $1 || '%' OR c.candidate_name ILIKE '%' || $1 || '%'
       OR u.email ILIKE '%' || $1 || '%' OR COALESCE(e.title, t.title) ILIKE '%' || $1 || '%')
ORDER BY
  CASE WHEN $5 = 'asc' THEN CASE $4 WHEN 'name' THEN c.id WHEN 'candidate' THEN LOWER(c.candidate_name) WHEN 'exam' THEN LOWER(COALESCE(e.title, t.title)) END END ASC,
  CASE WHEN $5 = 'desc' THEN CASE $4 WHEN 'name' THEN c.id WHEN 'candidate' THEN LOWER(c.candidate_name) WHEN 'exam' THEN LOWER(COALESCE(e.title, t.title)) END END DESC,
  CASE WHEN $5 = 'asc' THEN CASE $4 WHEN 'issued' THEN c.issue_date - DATE '2000-01-01' WHEN 'expires' THEN c.expiry_date - DATE '2000-01-01' WHEN 'emailed' THEN EXTRACT(EPOCH FROM c.email_sent_at) END END ASC NULLS FIRST,
  CASE WHEN $5 = 'desc' THEN CASE $4 WHEN 'issued' THEN c.issue_date - DATE '2000-01-01' WHEN 'expires' THEN c.expiry_date - DATE '2000-01-01' WHEN 'emailed' THEN EXTRACT(EPOCH FROM c.email_sent_at) END END DESC NULLS LAST,
  c.created_at DESC, c.id
OFFSET $2 LIMIT $3;

-- name: get-submission-certificate-id
SELECT id FROM certificates WHERE submission_id = $1;

-- name: query-candidate-certificates
SELECT submission_id, id FROM certificates WHERE candidate_id = $1 AND submission_id IS NOT NULL;

-- name: set-certificate-emailed
UPDATE certificates SET email_sent_at = $2 WHERE id = $1;

-- name: insert-certificate-verification
INSERT INTO certificate_verifications (certificate_id, verified_by_id, result, ip_address, candidate_name,
                                       exam_title, issue_date, expiry_date, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: query-certificate-verifications
-- $1 offset, $2 limit, $3 search (certificate id, candidate, exam or who
-- checked), $4 result ('' = any), $5 sort column ('' = newest first),
-- $6 'asc' or 'desc', $7 one certificate's id, exactly ('' = any).
SELECT v.id, v.certificate_id, v.result, v.ip_address, v.candidate_name, v.exam_title, v.created_at,
       COALESCE(u.email, '') AS verified_by,
       COUNT(*) OVER () AS total
FROM certificate_verifications v
LEFT JOIN users u ON u.id = v.verified_by_id
WHERE ($3 = '' OR v.certificate_id ILIKE '%' || $3 || '%' OR v.candidate_name ILIKE '%' || $3 || '%'
       OR v.exam_title ILIKE '%' || $3 || '%' OR u.email ILIKE '%' || $3 || '%')
  AND ($4 = '' OR v.result = $4)
  AND ($7 = '' OR v.certificate_id = $7)
ORDER BY
  CASE WHEN $6 = 'asc' THEN CASE $5 WHEN 'certificate' THEN v.certificate_id WHEN 'result' THEN v.result WHEN 'candidate' THEN LOWER(v.candidate_name) WHEN 'exam' THEN LOWER(v.exam_title) WHEN 'verified_by' THEN LOWER(COALESCE(u.email, '')) END END ASC,
  CASE WHEN $6 = 'desc' THEN CASE $5 WHEN 'certificate' THEN v.certificate_id WHEN 'result' THEN v.result WHEN 'candidate' THEN LOWER(v.candidate_name) WHEN 'exam' THEN LOWER(v.exam_title) WHEN 'verified_by' THEN LOWER(COALESCE(u.email, '')) END END DESC,
  CASE WHEN $6 = 'asc' THEN CASE $5 WHEN 'when' THEN EXTRACT(EPOCH FROM v.created_at) END END ASC NULLS FIRST,
  CASE WHEN $6 = 'desc' THEN CASE $5 WHEN 'when' THEN EXTRACT(EPOCH FROM v.created_at) END END DESC NULLS LAST,
  v.created_at DESC, v.id DESC
OFFSET $1 LIMIT $2;

-- ---------------------------------------------------------------------------
-- quick quiz
-- ---------------------------------------------------------------------------
-- name: quiz-id-exists
SELECT EXISTS (SELECT 1 FROM quizzes WHERE id = $1);

-- name: insert-quiz
INSERT INTO quizzes (id, title, partner_id, short_uuid, quiz_mode, status, access_type, pin_code, image,
                     timer_enabled, timer_seconds, theme, marks_per_question, randomize_questions,
                     show_correct_after_answer, allow_multiple_attempts, show_leaderboard, description,
                     total_questions, created_by, created_at, updated_at, demo_key)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $21, $22);

-- name: query-demo-quizzes
-- The quizzes imported from the built-in demo quizzes.
SELECT id, title, demo_key FROM quizzes WHERE demo_key IS NOT NULL;

-- name: update-quiz
UPDATE quizzes
SET title = $2, quiz_mode = $3, status = $4, access_type = $5, pin_code = $6, image = $7, timer_enabled = $8,
    timer_seconds = $9, theme = $10, marks_per_question = $11, randomize_questions = $12,
    show_correct_after_answer = $13, allow_multiple_attempts = $14, show_leaderboard = $15, description = $16,
    total_questions = $17, updated_at = $18
WHERE id = $1;

-- name: set-quiz-status
UPDATE quizzes SET status = $2, updated_at = $3 WHERE id = $1;

-- name: set-quiz-live
-- $2 the question on screen (-1 = none), $3 when it was put up.
UPDATE quizzes SET live_question_idx = $2, live_question_at = $3 WHERE id = $1;

-- name: get-quiz
SELECT * FROM quizzes WHERE id = $1;

-- name: get-quiz-by-uuid
SELECT * FROM quizzes WHERE short_uuid = $1;

-- name: query-quizzes
-- $1 partner ('' = all), $2 'live', 'archived' or 'all'. Recently changed
-- first.
SELECT q.id, q.title, q.quiz_mode, q.status, q.access_type, q.total_questions, q.short_uuid, q.theme, q.updated_at,
       q.status = 'Archived' AS archived, q.partner_id,
       (SELECT COUNT(*) FROM quiz_submissions s WHERE s.quiz_id = q.id AND NOT s.archived) AS submission_count
FROM quizzes q
WHERE ($1 = '' OR q.partner_id = $1)
  AND CASE $2 WHEN 'all' THEN TRUE WHEN 'archived' THEN q.status = 'Archived' ELSE q.status <> 'Archived' END
ORDER BY q.updated_at DESC, q.id;

-- name: delete-quiz
DELETE FROM quizzes WHERE id = $1;

-- name: get-quiz-questions
SELECT idx, question, question_image, option_1, option_2, option_3, option_4,
       is_correct_1, is_correct_2, is_correct_3, is_correct_4
FROM quiz_questions WHERE quiz_id = $1 ORDER BY idx;

-- name: delete-quiz-questions
DELETE FROM quiz_questions WHERE quiz_id = $1;

-- name: insert-quiz-question
INSERT INTO quiz_questions (quiz_id, idx, question, question_image, option_1, option_2, option_3, option_4,
                            is_correct_1, is_correct_2, is_correct_3, is_correct_4)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: pick-quiz-import
-- Random single-answer choice questions of a category, for copying into a quiz.
SELECT question, option_1, option_2, option_3, option_4, is_correct_1, is_correct_2, is_correct_3, is_correct_4
FROM questions
WHERE category_id = $1 AND type = 'Choices' AND option_1 <> '' AND option_2 <> ''
  AND (is_correct_1::int + is_correct_2::int + is_correct_3::int + is_correct_4::int) = 1
ORDER BY random()
LIMIT $2;

-- name: insert-quiz-submission
INSERT INTO quiz_submissions (quiz_id, short_uuid, token_hash, quiz_mode, status, participant_name,
                              participant_email, user_id, total_questions, started_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id;

-- name: get-quiz-submission-by-token
-- A place given up by a restart is gone for its holder too.
SELECT * FROM quiz_submissions WHERE token_hash = $1 AND NOT archived;

-- name: quiz-user-attempted
SELECT EXISTS (SELECT 1 FROM quiz_submissions WHERE quiz_id = $1 AND user_id = $2 AND NOT archived);

-- name: count-quiz-participants
SELECT COUNT(*) FROM quiz_submissions WHERE quiz_id = $1 AND NOT archived;

-- name: insert-quiz-answer
-- The first answer to a question stands.
INSERT INTO quiz_answers (submission_id, question_idx, selected_option, is_correct, points_earned, time_taken_ms, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (submission_id, question_idx) DO NOTHING;

-- name: get-quiz-answer
SELECT selected_option, is_correct, points_earned FROM quiz_answers WHERE submission_id = $1 AND question_idx = $2;

-- name: add-quiz-score
-- $2 points, $3 correct answers (0 or 1).
UPDATE quiz_submissions SET score = score + $2, correct_count = correct_count + $3 WHERE id = $1;

-- name: start-quiz-submission
UPDATE quiz_submissions SET status = 'In Progress', started_at = $2 WHERE id = $1 AND status = 'Waiting';

-- name: start-quiz-submissions
UPDATE quiz_submissions SET status = 'In Progress', started_at = $2
WHERE quiz_id = $1 AND NOT archived AND status = 'Waiting';

-- name: complete-quiz-submission
-- $2 now, $3 questions in the quiz, $4 points on offer.
UPDATE quiz_submissions
SET status = 'Completed', completed_at = $2::timestamptz,
    time_taken_seconds = COALESCE(EXTRACT(EPOCH FROM ($2::timestamptz - started_at)), 0),
    total_questions = $3, total_points = $4
WHERE id = $1 AND status IN ('Waiting', 'In Progress');

-- name: complete-quiz-submissions
-- Everyone still playing, when the host ends the quiz.
UPDATE quiz_submissions
SET status = 'Completed', completed_at = $2::timestamptz,
    time_taken_seconds = COALESCE(EXTRACT(EPOCH FROM ($2::timestamptz - started_at)), 0),
    total_questions = $3, total_points = $4
WHERE quiz_id = $1 AND NOT archived AND status IN ('Waiting', 'In Progress');

-- name: archive-quiz-submissions
-- A restart keeps the old round's papers but takes them out of play.
UPDATE quiz_submissions
SET archived = TRUE, status = CASE WHEN status IN ('Waiting', 'In Progress') THEN 'Abandoned' ELSE status END
WHERE quiz_id = $1 AND NOT archived;

-- name: query-quiz-standings
-- $2 the statuses to include. The latest attempt of each signed-in user;
-- every guest entry counts on its own. Best score first, then quickest.
SELECT * FROM (
    SELECT DISTINCT ON (COALESCE(user_id::text, 's' || id::text))
           id, participant_name, participant_email, score, total_points, correct_count, total_questions,
           time_taken_seconds, status, started_at, completed_at
    FROM quiz_submissions
    WHERE quiz_id = $1 AND NOT archived AND status = ANY($2)
    ORDER BY COALESCE(user_id::text, 's' || id::text), created_at DESC, id DESC
) t
ORDER BY score DESC, time_taken_seconds, id;

-- name: query-quiz-participants
SELECT participant_name, status, score
FROM quiz_submissions
WHERE quiz_id = $1 AND NOT archived AND status IN ('Waiting', 'In Progress', 'Completed')
ORDER BY created_at, id
LIMIT 1000;

-- name: count-quiz-answers
-- Answers per question from those still playing.
SELECT a.question_idx, COUNT(*) AS cnt
FROM quiz_answers a
JOIN quiz_submissions s ON s.id = a.submission_id
WHERE s.quiz_id = $1 AND NOT s.archived AND s.status IN ('Waiting', 'In Progress')
GROUP BY a.question_idx;

-- name: count-quiz-completed
SELECT COUNT(*) FROM quiz_submissions WHERE quiz_id = $1 AND NOT archived AND status = 'Completed';

-- name: query-quiz-answer-stats
SELECT a.question_idx, a.selected_option, COUNT(*) AS cnt
FROM quiz_answers a
JOIN quiz_submissions s ON s.id = a.submission_id
WHERE s.quiz_id = $1 AND NOT s.archived AND s.status = 'Completed' AND a.selected_option > 0
GROUP BY a.question_idx, a.selected_option
ORDER BY a.question_idx, a.selected_option;

-- ---------------------------------------------------------------------------
-- Studio overview. Every query takes the caller's scope the same way:
-- partner ('' = all), whether to narrow to teams (managers) and the teams
-- (exams of no team are kept), and an assigned user (0 = anyone): a proctor
-- or evaluator without a content scope sees only the submissions assigned
-- to them.

-- name: get-overview-counts
-- $1 now, $2 partner, $3 narrow, $4 teams (own), $5 narrow questions, $6
-- question teams, $7 narrow exams, $8 exam teams (with shared results).
SELECT
  (SELECT COUNT(*) FROM submissions sub JOIN exams e ON e.id = sub.exam_id
    WHERE sub.status = 'Submitted' AND sub.evaluation_status = 'Pending' AND ($2 = '' OR e.partner_id = $2)
      AND (NOT $3::BOOLEAN OR COALESCE(e.team_id, '') = ANY($4::TEXT[]))) AS pending_evaluation,
  (SELECT COUNT(*) FROM schedules s JOIN exams e ON e.id = s.exam_id
    WHERE s.start_date_time > $1 AND ($2 = '' OR e.partner_id = $2)
      AND (NOT $3::BOOLEAN OR COALESCE(e.team_id, '') = ANY($4::TEXT[]))) AS upcoming_schedules,
  (SELECT COUNT(*) FROM exams e WHERE ($2 = '' OR e.partner_id = $2)
      AND (NOT $7::BOOLEAN OR COALESCE(e.team_id, '') = ANY($8::TEXT[]))) AS exams,
  (SELECT COUNT(*) FROM questions q JOIN question_categories qc ON qc.id = q.category_id
    WHERE ($2 = '' OR qc.partner_id = $2)
      AND (NOT $5::BOOLEAN OR COALESCE(qc.team_id, '') = ANY($6::TEXT[]))) AS questions;

-- name: query-live-counts
-- $1 schedule, $2 assigned proctor (0 = everyone's). Submissions by status
-- with their warnings.
SELECT status, COUNT(*) AS count, COALESCE(SUM(warning_count), 0) AS warnings
FROM submissions
WHERE schedule_id = $1 AND status <> 'Registration Cancelled'
  AND ($2::BIGINT = 0 OR assigned_proctor_id = $2)
GROUP BY status;

-- name: query-monitor-candidates
-- $1 schedule. Every attempt of a schedule with what the live monitor shows:
-- progress through the paper, proctoring figures and the result.
SELECT sub.id, u.email AS candidate, u.full_name AS candidate_name, sub.status,
       sub.exam_started_time, sub.exam_submitted_time, sub.additional_time_given,
       sub.total_marks, sub.result_status, sub.evaluation_status,
       sub.warning_count, sub.attention_score, sub.total_away_time, sub.total_distracted_time,
       (SELECT COUNT(*) FROM answers a WHERE a.submission_id = sub.id) AS questions,
       (SELECT COUNT(*) FROM answers a WHERE a.submission_id = sub.id AND a.answer <> '') AS answered
FROM submissions sub
JOIN users u ON u.id = sub.candidate_id
WHERE sub.schedule_id = $1 AND sub.status <> 'Registration Cancelled'
ORDER BY u.full_name, u.email, sub.created_at;

-- name: query-monitor-warnings
-- $1 schedule. The warnings raised in a schedule, by kind.
SELECT m.warning_type, COUNT(*) AS count
FROM messages m
JOIN submissions sub ON sub.id = m.submission_id
WHERE sub.schedule_id = $1 AND m.type_of_message IN ('Warning', 'Critical')
GROUP BY m.warning_type;

-- name: get-admin-counts
-- $1 now. The counters beside the admin links of the sidebar.
SELECT
  (SELECT COUNT(*) FROM exams) AS exams,
  (SELECT COUNT(*) FROM schedules WHERE start_date_time > $1) AS upcoming_schedules,
  (SELECT COUNT(*) FROM submissions WHERE status = 'Submitted' AND evaluation_status = 'Pending') AS pending_evaluation,
  (SELECT COUNT(*) FROM partners) AS partners,
  (SELECT COUNT(*) FROM exam_teams) AS teams,
  (SELECT COUNT(*) FROM users WHERE enabled) AS users,
  (SELECT COUNT(*) FROM outbox WHERE status = 'Failed') AS failed_outbox;


-- ---------------------------------------------------------------------------
-- Safe Exam Browser launches
-- ---------------------------------------------------------------------------
-- name: insert-seb-launch
INSERT INTO seb_launches (token_hash, user_id, submission_id, video, config_key, expires_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: get-seb-launch
SELECT token_hash, user_id, submission_id, video, config_key, expires_at, used_at
FROM seb_launches WHERE token_hash = $1;

-- name: use-seb-launch
-- $2 now. Returns the row once: an unused, unexpired launch.
UPDATE seb_launches SET used_at = $2
WHERE token_hash = $1 AND used_at IS NULL AND expires_at > $2
RETURNING token_hash, user_id, submission_id, video, config_key, expires_at, used_at;

-- name: prune-seb-launches
-- Launches a day past their expiry; a used one stays as long, as its session
-- checks its Config Key against it.
DELETE FROM seb_launches WHERE expires_at < $1::TIMESTAMPTZ - INTERVAL '1 day';

-- name: submission-requires-seb
-- Whether the candidate $2 must sit submission $1 in Safe Exam Browser.
SELECT e.require_seb FROM submissions s JOIN exams e ON e.id = s.exam_id
WHERE s.id = $1 AND s.candidate_id = $2;

-- ---------------------------------------------------------------------------
-- MCP access
-- ---------------------------------------------------------------------------

-- name: get-team-grant
-- $1 team, $2 channel.
SELECT team_id, channel, permissions, enabled, max_ttl_days, updated_at FROM team_grants WHERE team_id = $1 AND channel = $2;

-- name: query-team-grants
-- $1 channel ('' = both).
SELECT team_id, channel, permissions, enabled, max_ttl_days, updated_at FROM team_grants
WHERE $1::TEXT = '' OR channel = $1 ORDER BY team_id, channel;

-- name: upsert-team-grant
-- $1 team, $2 channel, $3 permissions, $4 enabled, $5 max ttl days, $6 by, $7 now.
INSERT INTO team_grants (team_id, channel, permissions, enabled, max_ttl_days, updated_by, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (team_id, channel) DO UPDATE SET permissions = $3, enabled = $4, max_ttl_days = $5, updated_by = $6, updated_at = $7
RETURNING team_id, channel, permissions, enabled, max_ttl_days, updated_at;

-- name: insert-api-token
-- $1 id, $2 kind, $3 channel, $4 user (NULL for a team token), $5 made by, $6 team, $7 label, $8 hash,
-- $9 hint, $10 permissions, $11 expires, $12 now.
INSERT INTO api_tokens (id, kind, channel, user_id, created_by, team_id, label, token_hash, hint, permissions, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: count-active-api-tokens
-- $1 user, $2 now.
SELECT COUNT(*) FROM api_tokens WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > $2;

-- name: count-active-team-tokens
-- $1 team, $2 now.
SELECT COUNT(*) FROM api_tokens WHERE team_id = $1 AND kind = 'team' AND revoked_at IS NULL AND expires_at > $2;

-- name: get-api-token-by-hash
SELECT t.id, t.kind, t.channel, t.user_id, t.team_id, t.label, t.hint, t.permissions, t.expires_at, t.created_at,
       t.last_used_at, t.last_used_ip, t.revoked_at, COALESCE(u.email, '') AS user_email, COALESCE(m.email, '') AS created_by_email
FROM api_tokens t LEFT JOIN users u ON u.id = t.user_id LEFT JOIN users m ON m.id = t.created_by
WHERE t.token_hash = $1;

-- name: get-api-token
SELECT t.id, t.kind, t.channel, t.user_id, t.team_id, t.label, t.hint, t.permissions, t.expires_at, t.created_at,
       t.last_used_at, t.last_used_ip, t.revoked_at, COALESCE(u.email, '') AS user_email, COALESCE(m.email, '') AS created_by_email
FROM api_tokens t LEFT JOIN users u ON u.id = t.user_id LEFT JOIN users m ON m.id = t.created_by
WHERE t.id = $1;

-- name: query-api-tokens
-- $1 user (0 = everyone), $2 include revoked and expired, $3 now, $4 offset, $5 limit,
-- $6 search text (label, user email or team), $7 kind ('' = both), $8 team ('' = every team).
SELECT t.id, t.kind, t.channel, t.user_id, t.team_id, t.label, t.hint, t.permissions, t.expires_at, t.created_at,
       t.last_used_at, t.last_used_ip, t.revoked_at, COALESCE(u.email, '') AS user_email, COALESCE(m.email, '') AS created_by_email,
       COUNT(*) OVER () AS total
FROM api_tokens t LEFT JOIN users u ON u.id = t.user_id LEFT JOIN users m ON m.id = t.created_by
WHERE ($1::BIGINT = 0 OR t.user_id = $1)
  AND ($2::BOOLEAN OR (t.revoked_at IS NULL AND t.expires_at > $3))
  AND ($6::TEXT = '' OR t.label ILIKE '%' || $6 || '%' OR u.email ILIKE '%' || $6 || '%' OR t.team_id ILIKE '%' || $6 || '%')
  AND ($7::TEXT = '' OR t.kind = $7)
  AND ($8::TEXT = '' OR t.team_id = $8)
ORDER BY t.created_at DESC, t.id
OFFSET $4 LIMIT $5;

-- name: revoke-api-token
-- $1 id, $2 by, $3 now. Only an active token.
UPDATE api_tokens SET revoked_at = $3, revoked_by = $2 WHERE id = $1 AND revoked_at IS NULL;

-- name: revoke-user-api-tokens
-- $1 user, $2 by (NULL = the system), $3 now.
UPDATE api_tokens SET revoked_at = $3, revoked_by = $2 WHERE user_id = $1 AND revoked_at IS NULL;

-- name: touch-api-token
-- $1 id, $2 ip, $3 now. At most once a minute.
UPDATE api_tokens SET last_used_at = $3, last_used_ip = $2
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < $3::TIMESTAMPTZ - INTERVAL '1 minute');

-- name: insert-audit
-- A token call. The token's team owns the row, so the team's managers see it.
INSERT INTO audit_log (at, user_id, token_id, team_id, channel, action, target, outcome, ip, kind, owner_team, request_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'call', NULLIF($4, ''), $10);

-- The audit log as a viewer may see it (core.QueryAuditLog). $1 to $7 are
-- the viewer's scope: $1 admin, $2 manager, $3 the teams they manage (with
-- '' for no team unless strict), $4 and $5 those plus the teams sharing
-- questions or results with them, $6 partner ('' = none), $7 the viewer.

-- name: query-audit-log
-- $8 kind, $9 entity, $10 entity id, $11 actor user (0 = any), $12 token, $13 channel, $14 outcome,
-- $15 team, $16 from, $17 to, $18 search, $19 and $20 the last (at, id) seen, $21 limit. '' = any.
SELECT a.id, a.at, a.kind, a.channel, a.action, a.outcome, a.entity, a.entity_id, a.target, a.request_id,
       a.user_id AS actor_id, COALESCE(u.email, '') AS actor_email, COALESCE(u.full_name, '') AS actor_name,
       COALESCE(a.token_id, '') AS token_id, COALESCE(t.label, '') AS token_label,
       su.id AS subject_id, COALESCE(su.email, '') AS subject_email, COALESCE(su.full_name, '') AS subject_name,
       COALESCE(a.owner_team, '') AS owner_team, COALESCE(a.owner_partner, '') AS owner_partner, a.ip,
       COALESCE(a.changes, 'null'::JSONB) AS changes, COALESCE(a.meta, 'null'::JSONB) AS meta
FROM audit_log a
LEFT JOIN users u ON u.id = a.user_id
LEFT JOIN api_tokens t ON t.id = a.token_id
LEFT JOIN submissions sub ON a.entity = 'submission' AND sub.id = a.entity_id
LEFT JOIN users su ON su.id = CASE
    WHEN a.entity = 'user' AND a.entity_id ~ '^[0-9]{1,18}$' THEN a.entity_id::BIGINT
    WHEN a.entity = 'submission' THEN sub.candidate_id END
WHERE (  $1::BOOLEAN
    OR (a.user_id IS NOT NULL AND a.user_id = $7::BIGINT)
    OR (NOT a.admin_only AND (
           ($2::BOOLEAN AND (COALESCE(a.owner_team, '') = ANY($3::TEXT[])
                             OR a.meta ->> 'from_team' = ANY($3::TEXT[])
                             OR (a.share_kind = 'questions' AND a.owner_team = ANY($4::TEXT[]))
                             OR (a.share_kind = 'results' AND a.owner_team = ANY($5::TEXT[]))))
        OR ($6::TEXT <> '' AND a.owner_partner = $6::TEXT))))
  AND ($8::TEXT = '' OR a.kind = $8)
  AND ($9::TEXT = '' OR a.entity = $9)
  AND ($10::TEXT = '' OR a.entity_id = $10)
  AND ($11::BIGINT = 0 OR a.user_id = $11)
  AND ($12::TEXT = '' OR a.token_id = $12)
  AND ($13::TEXT = '' OR a.channel = $13)
  AND ($14::TEXT = '' OR a.outcome = $14)
  AND ($15::TEXT = '' OR a.owner_team = $15 OR a.meta ->> 'from_team' = $15)
  AND ($16::TIMESTAMPTZ IS NULL OR a.at >= $16)
  AND ($17::TIMESTAMPTZ IS NULL OR a.at < $17)
  AND ($18::TEXT = '' OR u.email ILIKE '%' || $18 || '%' OR su.email ILIKE '%' || $18 || '%'
       OR t.label ILIKE '%' || $18 || '%' OR a.action ILIKE '%' || $18 || '%'
       OR a.target ILIKE '%' || $18 || '%' OR a.entity_id ILIKE '%' || $18 || '%')
  AND ($19::TIMESTAMPTZ IS NULL OR (a.at, a.id) < ($19, $20::BIGINT))
ORDER BY a.at DESC, a.id DESC
LIMIT $21;

-- name: get-audit-log-row
-- $8 the row.
SELECT a.id, a.at, a.kind, a.channel, a.action, a.outcome, a.entity, a.entity_id, a.target, a.request_id,
       a.user_id AS actor_id, COALESCE(u.email, '') AS actor_email, COALESCE(u.full_name, '') AS actor_name,
       COALESCE(a.token_id, '') AS token_id, COALESCE(t.label, '') AS token_label,
       su.id AS subject_id, COALESCE(su.email, '') AS subject_email, COALESCE(su.full_name, '') AS subject_name,
       COALESCE(a.owner_team, '') AS owner_team, COALESCE(a.owner_partner, '') AS owner_partner, a.ip,
       COALESCE(a.changes, 'null'::JSONB) AS changes, COALESCE(a.meta, 'null'::JSONB) AS meta
FROM audit_log a
LEFT JOIN users u ON u.id = a.user_id
LEFT JOIN api_tokens t ON t.id = a.token_id
LEFT JOIN submissions sub ON a.entity = 'submission' AND sub.id = a.entity_id
LEFT JOIN users su ON su.id = CASE
    WHEN a.entity = 'user' AND a.entity_id ~ '^[0-9]{1,18}$' THEN a.entity_id::BIGINT
    WHEN a.entity = 'submission' THEN sub.candidate_id END
WHERE a.id = $8 AND (  $1::BOOLEAN
    OR (a.user_id IS NOT NULL AND a.user_id = $7::BIGINT)
    OR (NOT a.admin_only AND (
           ($2::BOOLEAN AND (COALESCE(a.owner_team, '') = ANY($3::TEXT[])
                             OR a.meta ->> 'from_team' = ANY($3::TEXT[])
                             OR (a.share_kind = 'questions' AND a.owner_team = ANY($4::TEXT[]))
                             OR (a.share_kind = 'results' AND a.owner_team = ANY($5::TEXT[]))))
        OR ($6::TEXT <> '' AND a.owner_partner = $6::TEXT))));

-- name: prune-audit-log
-- $1 changes older than this go; $2 access rows and token calls older than this.
DELETE FROM audit_log WHERE (kind = 'change' AND at < $1) OR (kind <> 'change' AND at < $2);

-- name: query-audit
-- $1 user (0 = everyone), $2 token ('' = any), $3 outcome ('' = any), $4 offset, $5 limit,
-- $6 search text (user email, token label, action or target), $7 channel ('' = any).
SELECT a.id, a.at, a.user_id, COALESCE(u.email, '') AS user_email, COALESCE(a.token_id, '') AS token_id,
       COALESCE(t.label, '') AS token_label, a.team_id, a.channel, a.action, a.target, a.outcome, a.ip,
       COUNT(*) OVER () AS total
FROM audit_log a
LEFT JOIN users u ON u.id = a.user_id
LEFT JOIN api_tokens t ON t.id = a.token_id
WHERE a.kind = 'call' AND ($1::BIGINT = 0 OR a.user_id = $1) AND ($2::TEXT = '' OR a.token_id = $2) AND ($3::TEXT = '' OR a.outcome = $3)
  AND ($6::TEXT = '' OR u.email ILIKE '%' || $6 || '%' OR t.label ILIKE '%' || $6 || '%'
       OR a.action ILIKE '%' || $6 || '%' OR a.target ILIKE '%' || $6 || '%')
  AND ($7::TEXT = '' OR a.channel = $7)
ORDER BY a.at DESC, a.id DESC
OFFSET $4 LIMIT $5;

-- name: get-idempotent
-- $1 token, $2 key, $3 since (older answers are gone).
SELECT request, status, body FROM api_idempotency WHERE token_id = $1 AND key = $2 AND created_at > $3;

-- name: put-idempotent
-- $1 token, $2 key, $3 request, $4 status, $5 body, $6 now. The first answer stays.
INSERT INTO api_idempotency (token_id, key, request, status, body, created_at) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (token_id, key) DO NOTHING;

-- name: prune-idempotent
DELETE FROM api_idempotency WHERE created_at < $1;

-- ---------------------------------------------------------------------------
-- REST API feeds: a team's results and certificates, oldest change first,
-- paged by (time, id).

-- name: query-team-results
-- $1 team, $2 exam ('' = any), $3 schedule ('' = any), $4 and $5 the last (updated_at, id) seen,
-- $6 settled (rows changed after it wait for a later call), $7 limit.
SELECT sub.id, sub.schedule_id, sub.exam_id, e.title AS exam_title, u.email AS candidate_email,
       u.full_name AS candidate_name, sub.status, sub.result_status, sub.evaluation_status, sub.total_marks,
       e.total_marks AS out_of, sub.exam_started_time, sub.exam_submitted_time, cert.id AS certificate, sub.updated_at
FROM submissions sub
JOIN exams e ON e.id = sub.exam_id
JOIN users u ON u.id = sub.candidate_id
LEFT JOIN certificates cert ON cert.submission_id = sub.id
WHERE e.team_id = $1
  AND sub.status IN ('Submitted', 'Terminated', 'Not Attempted')
  AND ($2::TEXT = '' OR sub.exam_id = $2)
  AND ($3::TEXT = '' OR sub.schedule_id = $3)
  AND (sub.updated_at, sub.id) > ($4::TIMESTAMPTZ, $5::TEXT)
  AND sub.updated_at <= $6
ORDER BY sub.updated_at, sub.id
LIMIT $7;

-- name: query-team-certificates
-- $1 team, $2 exam ('' = any), $3 and $4 the last (created_at, id) seen, $5 settled, $6 limit.
SELECT cert.id, cert.exam_id, e.title AS exam_title, cert.schedule_id, cert.submission_id, u.email AS candidate_email,
       cert.candidate_name, cert.issue_date::TEXT AS issue_date, cert.expiry_date::TEXT AS expiry_date, cert.created_at
FROM certificates cert
JOIN exams e ON e.id = cert.exam_id
JOIN users u ON u.id = cert.candidate_id
WHERE e.team_id = $1
  AND ($2::TEXT = '' OR cert.exam_id = $2)
  AND (cert.created_at, cert.id) > ($3::TIMESTAMPTZ, $4::TEXT)
  AND cert.created_at <= $5
ORDER BY cert.created_at, cert.id
LIMIT $6;

-- name: query-review-answers
-- A candidate's paper in their order, each answer with its question, for
-- the answer review.
SELECT a.seq_no, a.answer, a.is_correct, a.mark AS got_mark, a.evaluation_status, a.evaluator_response,
       q.question, q.type, q.multiple, q.mark AS max_mark, q.description_image,
       q.option_1, q.option_2, q.option_3, q.option_4,
       q.option_1_image, q.option_2_image, q.option_3_image, q.option_4_image,
       q.is_correct_1, q.is_correct_2, q.is_correct_3, q.is_correct_4,
       q.explanation_1, q.explanation_2, q.explanation_3, q.explanation_4
FROM answers a JOIN questions q ON q.id = a.question_id
WHERE a.submission_id = $1
ORDER BY a.seq_no;

-- ---------------------------------------------------------------------------
-- Trainings
-- ---------------------------------------------------------------------------

-- name: training-id-exists
SELECT EXISTS (SELECT 1 FROM trainings WHERE id = $1);

-- name: insert-training
INSERT INTO trainings (id, title, short_uuid, status, description, image, sequential, quiz_gate,
    estimated_minutes, valid_for_days, enable_certificate, certificate_template_id, self_enroll, total_slides,
    team_id, created_by, created_at, updated_at)
VALUES (:id, :title, :short_uuid, :status, :description, :image, :sequential, :quiz_gate,
    :estimated_minutes, :valid_for_days, :enable_certificate, :certificate_template_id, :self_enroll, :total_slides,
    :team_id, :created_by, :updated_at, :updated_at);

-- name: update-training
UPDATE trainings SET title = :title, status = :status, description = :description, image = :image,
    sequential = :sequential, quiz_gate = :quiz_gate, estimated_minutes = :estimated_minutes,
    valid_for_days = :valid_for_days, enable_certificate = :enable_certificate,
    certificate_template_id = :certificate_template_id, self_enroll = :self_enroll, total_slides = :total_slides,
    team_id = :team_id, updated_at = :updated_at
WHERE id = :id;

-- name: get-training
SELECT t.*, t.archived_at IS NOT NULL AS archived, t.archived_at AS archived_on
FROM trainings t WHERE t.id = $1;

-- name: get-training-by-uuid
SELECT t.*, t.archived_at IS NOT NULL AS archived, t.archived_at AS archived_on
FROM trainings t WHERE t.short_uuid = $1;

-- name: query-trainings
-- $1 limit to teams $2 and to trainings of no team (managers), $3 'live',
-- 'archived' or 'all'. Recently changed first.
SELECT t.id, t.title, t.short_uuid, t.status, t.total_slides, t.estimated_minutes, t.team_id,
       t.updated_at, t.archived_at IS NOT NULL AS archived, t.archived_at AS archived_on
FROM trainings t
WHERE (NOT $1::BOOLEAN OR COALESCE(t.team_id, '') = ANY($2::TEXT[]))
  AND CASE $3 WHEN 'all' THEN TRUE WHEN 'archived' THEN t.archived_at IS NOT NULL ELSE t.archived_at IS NULL END
ORDER BY t.updated_at DESC, t.id;

-- name: query-demo-trainings
-- The trainings imported from the built-in demo trainings.
SELECT id, title, demo_key FROM trainings WHERE demo_key IS NOT NULL;

-- name: set-training-demo-key
-- Marks a training as imported from a demo training; the unique index
-- refuses a second one.
UPDATE trainings SET demo_key = $2 WHERE id = $1;

-- name: delete-training
DELETE FROM trainings WHERE id = $1;

-- name: get-training-slides
SELECT id, training_id, idx, title, kind, body, youtube_id, pdf_file, pdf_pages, min_seconds
FROM training_slides WHERE training_id = $1 ORDER BY idx;

-- name: upsert-training-slide
INSERT INTO training_slides (id, training_id, idx, title, kind, body, youtube_id, pdf_file, pdf_pages,
    min_seconds, created_at, updated_at)
VALUES (:id, :training_id, :idx, :title, :kind, :body, :youtube_id, :pdf_file, :pdf_pages,
    :min_seconds, :updated_at, :updated_at)
ON CONFLICT (id) DO UPDATE SET idx = EXCLUDED.idx, title = EXCLUDED.title, kind = EXCLUDED.kind,
    body = EXCLUDED.body, youtube_id = EXCLUDED.youtube_id, pdf_file = EXCLUDED.pdf_file,
    pdf_pages = EXCLUDED.pdf_pages, min_seconds = EXCLUDED.min_seconds, updated_at = EXCLUDED.updated_at
WHERE training_slides.training_id = EXCLUDED.training_id;

-- name: delete-training-slides-except
-- The slides of training $1 other than $2.
DELETE FROM training_slides WHERE training_id = $1 AND NOT (id = ANY($2::TEXT[]));

-- name: get-training-quiz
-- The quiz questions of every slide of training $1.
SELECT q.id, q.slide_id, q.idx, q.question, q.option_1, q.option_2, q.option_3, q.option_4,
       q.is_correct_1, q.is_correct_2, q.is_correct_3, q.is_correct_4, q.multiple, q.explanation
FROM training_slide_quiz q JOIN training_slides s ON s.id = q.slide_id
WHERE s.training_id = $1 ORDER BY s.idx, q.idx;

-- name: upsert-training-quiz
INSERT INTO training_slide_quiz (id, slide_id, idx, question, option_1, option_2, option_3, option_4,
    is_correct_1, is_correct_2, is_correct_3, is_correct_4, multiple, explanation)
VALUES (:id, :slide_id, :idx, :question, :option_1, :option_2, :option_3, :option_4,
    :is_correct_1, :is_correct_2, :is_correct_3, :is_correct_4, :multiple, :explanation)
ON CONFLICT (id) DO UPDATE SET idx = EXCLUDED.idx, question = EXCLUDED.question,
    option_1 = EXCLUDED.option_1, option_2 = EXCLUDED.option_2, option_3 = EXCLUDED.option_3, option_4 = EXCLUDED.option_4,
    is_correct_1 = EXCLUDED.is_correct_1, is_correct_2 = EXCLUDED.is_correct_2,
    is_correct_3 = EXCLUDED.is_correct_3, is_correct_4 = EXCLUDED.is_correct_4,
    multiple = EXCLUDED.multiple, explanation = EXCLUDED.explanation
WHERE training_slide_quiz.slide_id = EXCLUDED.slide_id;

-- name: delete-training-quiz-except
-- The quiz questions of slide $1 other than $2.
DELETE FROM training_slide_quiz WHERE slide_id = $1 AND NOT (id = ANY($2::TEXT[]));

-- name: query-training-assignments
-- Who training $1 is assigned to: batches first, then people.
SELECT a.id, a.batch_id, a.user_id, COALESCE(u.full_name, '') AS user_name, COALESCE(u.email, '') AS user_email,
       CASE WHEN a.batch_id IS NULL THEN 1 ELSE (SELECT COUNT(*) FROM batch_users b WHERE b.batch_id = a.batch_id) END AS members,
       a.due_at, a.created_at
FROM training_assignments a LEFT JOIN users u ON u.id = a.user_id
WHERE a.training_id = $1
ORDER BY a.batch_id IS NULL, a.batch_id, u.full_name, a.id;

-- name: assign-training-batch
INSERT INTO training_assignments (training_id, batch_id, due_at, assigned_by, created_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (training_id, batch_id) WHERE batch_id IS NOT NULL DO UPDATE SET due_at = EXCLUDED.due_at;

-- name: assign-training-user
INSERT INTO training_assignments (training_id, user_id, due_at, assigned_by, created_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (training_id, user_id) WHERE user_id IS NOT NULL DO UPDATE SET due_at = EXCLUDED.due_at;

-- name: delete-training-assignment
DELETE FROM training_assignments WHERE id = $1 AND training_id = $2;

-- name: training-assigned-to
-- Whether training $1 is assigned to user $2, and the earliest due date.
SELECT COUNT(*) AS n, MIN(a.due_at) AS due_at
FROM training_assignments a
WHERE a.training_id = $1
  AND (a.user_id = $2 OR a.batch_id IN (SELECT batch_id FROM batch_users WHERE user_id = $2));

-- name: training-enrolled
-- Whether user $2 has ever started training $1.
SELECT EXISTS (SELECT 1 FROM training_enrolments WHERE training_id = $1 AND user_id = $2);

-- name: query-my-trainings
-- The published trainings user $1 is assigned (directly or by a batch) or
-- has started, with their latest attempt.
WITH a AS (
    SELECT ta.training_id, MIN(ta.due_at) AS due_at
    FROM training_assignments ta
    WHERE ta.user_id = $1 OR ta.batch_id IN (SELECT batch_id FROM batch_users WHERE user_id = $1)
    GROUP BY ta.training_id
), e AS (
    SELECT DISTINCT ON (training_id) * FROM training_enrolments WHERE user_id = $1
    ORDER BY training_id, attempt DESC
)
SELECT t.id, t.title, t.short_uuid, t.description, t.estimated_minutes, t.total_slides,
       a.training_id IS NOT NULL AS assigned, a.due_at,
       COALESCE(e.status, '') AS status, COALESCE(e.attempt, 0) AS attempt, e.started_at, e.completed_at, e.expires_at,
       (SELECT COUNT(*) FROM training_slide_progress p WHERE p.enrolment_id = e.id AND p.completed_at IS NOT NULL) AS slides_done,
       (SELECT x.id FROM certificates x WHERE x.training_enrolment_id = e.id) AS certificate
FROM trainings t
LEFT JOIN a ON a.training_id = t.id
LEFT JOIN e ON e.training_id = t.id
WHERE (a.training_id IS NOT NULL OR e.id IS NOT NULL)
  AND t.status = 'Published' AND t.archived_at IS NULL
ORDER BY t.title, t.id;

-- name: latest-training-enrolment
-- User $2's latest attempt at training $1.
SELECT * FROM training_enrolments WHERE training_id = $1 AND user_id = $2 ORDER BY attempt DESC LIMIT 1;

-- name: insert-training-enrolment
-- Starts attempt $3 of user $2 at training $1; a second start of the same
-- attempt returns the one there is.
INSERT INTO training_enrolments (training_id, user_id, attempt, status, started_at, updated_at)
VALUES ($1, $2, $3, 'In progress', $4, $4)
ON CONFLICT (training_id, user_id, attempt) DO UPDATE SET updated_at = training_enrolments.updated_at
RETURNING *;

-- name: lock-training-enrolment
SELECT * FROM training_enrolments WHERE id = $1 FOR UPDATE;

-- name: update-training-enrolment
UPDATE training_enrolments SET last_slide_id = $2, status = $3, completed_at = $4, expires_at = $5, updated_at = $6
WHERE id = $1;

-- name: get-training-slide-progress
SELECT * FROM training_slide_progress WHERE enrolment_id = $1;

-- name: get-training-quiz-answers
SELECT * FROM training_quiz_answers WHERE enrolment_id = $1;

-- name: upsert-training-slide-progress
INSERT INTO training_slide_progress (enrolment_id, slide_id, first_seen_at, last_beat_at, seconds_spent, pages_seen,
    video_done, video_self_said, acknowledged_at, acknowledged_ip, completed_at)
VALUES (:enrolment_id, :slide_id, :first_seen_at, :last_beat_at, :seconds_spent, :pages_seen, :video_done,
    :video_self_said, :acknowledged_at, :acknowledged_ip, :completed_at)
ON CONFLICT (enrolment_id, slide_id) DO UPDATE SET last_beat_at = EXCLUDED.last_beat_at,
    seconds_spent = EXCLUDED.seconds_spent, pages_seen = EXCLUDED.pages_seen, video_done = EXCLUDED.video_done,
    video_self_said = EXCLUDED.video_self_said, acknowledged_at = EXCLUDED.acknowledged_at,
    acknowledged_ip = EXCLUDED.acknowledged_ip, completed_at = EXCLUDED.completed_at;

-- name: upsert-training-quiz-answer
INSERT INTO training_quiz_answers (enrolment_id, quiz_id, answer, is_correct, ever_correct, tries, answered_at)
VALUES (:enrolment_id, :quiz_id, :answer, :is_correct, :ever_correct, :tries, :answered_at)
ON CONFLICT (enrolment_id, quiz_id) DO UPDATE SET answer = EXCLUDED.answer, is_correct = EXCLUDED.is_correct,
    ever_correct = EXCLUDED.ever_correct, tries = EXCLUDED.tries, answered_at = EXCLUDED.answered_at;

-- name: claim-training-notices
-- Records up to $3 emails due about trainings ($1 now, $2 the end of the
-- reminder window) and returns them: Assigned for every learner a published
-- training is assigned to (directly or by a batch, newcomers included),
-- Reminder once the due date is within the window and Overdue once it has
-- passed (to those who never completed it: the date was met otherwise), Due
-- again once a completion has run out; none to a learner whose completion
-- stands or whose account is off. Recorded first, so two servers never send
-- the same one.
WITH a AS (
    SELECT ta.training_id, u.user_id, MIN(ta.due_at) AS due_at
    FROM training_assignments ta
    CROSS JOIN LATERAL (
        SELECT ta.user_id WHERE ta.user_id IS NOT NULL
        UNION SELECT bu.user_id FROM batch_users bu WHERE bu.batch_id = ta.batch_id
    ) u
    GROUP BY ta.training_id, u.user_id
), due AS (
    SELECT a.training_id, a.user_id, k.kind, k.key
    FROM a
    JOIN trainings t ON t.id = a.training_id AND t.status = 'Published' AND t.archived_at IS NULL
    JOIN users us ON us.id = a.user_id AND us.enabled
    LEFT JOIN LATERAL (
        SELECT e.status, e.expires_at, e.attempt FROM training_enrolments e
        WHERE e.training_id = a.training_id AND e.user_id = a.user_id ORDER BY e.attempt DESC LIMIT 1
    ) e ON TRUE
    CROSS JOIN LATERAL (SELECT COALESCE(e.attempt, 0) > 1 OR COALESCE(e.status, '') = 'Completed' AS ever) done
    CROSS JOIN LATERAL (VALUES
        ('Assigned', 'epoch'::TIMESTAMPTZ, TRUE),
        ('Reminder', COALESCE(a.due_at, 'epoch'), NOT done.ever AND a.due_at > $1 AND a.due_at <= $2),
        ('Overdue', COALESCE(a.due_at, 'epoch'), NOT done.ever AND a.due_at <= $1),
        ('Due again', COALESCE(e.expires_at, 'epoch'), COALESCE(e.status, '') = 'Completed' AND e.expires_at <= $1)
    ) k(kind, key, on_time)
    WHERE k.on_time
      AND NOT (COALESCE(e.status, '') = 'Completed' AND (e.expires_at IS NULL OR e.expires_at > $1))
      AND NOT EXISTS (SELECT 1 FROM training_notices n WHERE n.training_id = a.training_id
          AND n.user_id = a.user_id AND n.kind = k.kind AND n.due_at = k.key)
    ORDER BY a.training_id, a.user_id
    LIMIT $3
)
INSERT INTO training_notices (training_id, user_id, kind, due_at, sent_at)
SELECT training_id, user_id, kind, key, $1 FROM due
ON CONFLICT DO NOTHING
RETURNING training_id, user_id, kind, due_at;

-- name: query-training-progress
-- Every learner of training $1: those it is assigned to and those who have
-- started it, with their latest attempt.
WITH a AS (
    SELECT u.user_id, MIN(ta.due_at) AS due_at, bool_or(ta.user_id IS NOT NULL) AS direct,
           COALESCE(array_agg(DISTINCT ta.batch_id ORDER BY ta.batch_id) FILTER (WHERE ta.batch_id IS NOT NULL), '{}') AS batches
    FROM training_assignments ta
    CROSS JOIN LATERAL (
        SELECT ta.user_id WHERE ta.user_id IS NOT NULL
        UNION SELECT bu.user_id FROM batch_users bu WHERE bu.batch_id = ta.batch_id
    ) u
    WHERE ta.training_id = $1
    GROUP BY u.user_id
), e AS (
    SELECT DISTINCT ON (user_id) * FROM training_enrolments WHERE training_id = $1 ORDER BY user_id, attempt DESC
)
SELECT us.id AS user_id, us.full_name, us.email, a.user_id IS NOT NULL AS assigned, COALESCE(a.direct, FALSE) AS direct,
       COALESCE(a.batches, '{}') AS batches, a.due_at,
       COALESCE(e.status, '') AS status, COALESCE(e.attempt, 0) AS attempt, e.started_at, e.completed_at, e.expires_at,
       e.updated_at AS last_active,
       COALESCE(p.done, 0) AS slides_done, COALESCE(p.seconds, 0) AS seconds
FROM users us
LEFT JOIN a ON a.user_id = us.id
LEFT JOIN e ON e.user_id = us.id
LEFT JOIN LATERAL (
    SELECT COUNT(*) FILTER (WHERE completed_at IS NOT NULL) AS done, SUM(seconds_spent) AS seconds
    FROM training_slide_progress WHERE enrolment_id = e.id
) p ON TRUE
WHERE a.user_id IS NOT NULL OR e.id IS NOT NULL
ORDER BY us.full_name, us.email;

-- name: training-acknowledgements
-- The statements of training $1 learners acknowledged in their latest
-- attempt: when, and from where.
SELECT e.user_id, p.slide_id, p.acknowledged_at, COALESCE(p.acknowledged_ip, '') AS acknowledged_ip
FROM training_slide_progress p
JOIN training_enrolments e ON e.id = p.enrolment_id
WHERE e.training_id = $1 AND p.acknowledged_at IS NOT NULL
  AND e.attempt = (SELECT MAX(x.attempt) FROM training_enrolments x WHERE x.training_id = e.training_id AND x.user_id = e.user_id);

-- name: count-done-slides
SELECT COUNT(*) FROM training_slide_progress WHERE enrolment_id = $1 AND completed_at IS NOT NULL;

-- name: insert-training-certificate
-- $1 id, $2 training, $3 attempt, $4 learner, $5 name, $6 issued, $7 expires,
-- $8 template, $9 values, $10 now. An attempt has one certificate.
INSERT INTO certificates (id, training_id, training_enrolment_id, candidate_id, candidate_name, issue_date, expiry_date,
    certificate_template_id, saved_params, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (training_enrolment_id) DO NOTHING;

-- name: get-enrolment-certificate-id
SELECT id FROM certificates WHERE training_enrolment_id = $1;
