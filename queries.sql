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
