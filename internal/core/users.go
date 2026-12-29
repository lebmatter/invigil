package core

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

const (
	minPasswordLen = 8
	// bcrypt ignores input past 72 bytes; reject longer passwords instead of
	// silently truncating them.
	maxPasswordLen = 72

	settingsKey = "app"
)

// NewUser is the input for CreateUser.
type NewUser struct {
	Email     string
	FirstName string
	LastName  string
	Roles     []string
}

// MaxEmailLen is the longest email address there can be.
const MaxEmailLen = 254

// NormalizeEmail lowercases and validates an address.
func NormalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	a, err := mail.ParseAddress(email)
	if err != nil || a.Address != email || !strings.Contains(email, ".") || len(email) > MaxEmailLen {
		return "", Invalid("Invalid email address: %s", email)
	}
	return email, nil
}

// CreateUser inserts an account with no password. The email domain must be
// allowed by the settings.
func (c *Core) CreateUser(in NewUser) (*models.User, error) {
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	for _, r := range in.Roles {
		if !models.ValidRole(r) {
			return nil, Invalid("Unknown role: %s", r)
		}
	}
	if err := c.checkEmailDomain(email); err != nil {
		return nil, err
	}

	first, last := strings.TrimSpace(in.FirstName), strings.TrimSpace(in.LastName)
	full := strings.TrimSpace(first + " " + last)
	if full == "" {
		full = email
	}

	tx, err := c.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var id int64
	if err := tx.Stmtx(c.q.InsertUser).Get(&id, email, first, last, full); err != nil {
		if isUniqueViolation(err) {
			return nil, Conflict("A user with email %s already exists", email)
		}
		return nil, err
	}
	for _, r := range in.Roles {
		if _, err := tx.Stmtx(c.q.AddUserRole).Exec(id, r); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	t := c.track("user", "create_user", "")
	t.setID(strconv.FormatInt(id, 10))
	t.done(nil)
	return c.GetUser(id)
}

// GetOrCreateUser returns the account for email, creating it when missing.
// The boolean reports whether it was created.
func (c *Core) GetOrCreateUser(in NewUser) (*models.User, bool, error) {
	u, err := c.GetUserByEmail(in.Email)
	if err == nil {
		return u, false, nil
	}
	if ErrCode(err) != 404 {
		return nil, false, err
	}
	u, err = c.CreateUser(in)
	return u, err == nil, err
}

// CheckEmailDomain refuses an email outside the allowed email domains, if
// any are set.
func (c *Core) CheckEmailDomain(email string) error { return c.checkEmailDomain(email) }

func (c *Core) checkEmailDomain(email string) error {
	s, err := c.GetSettings()
	if err != nil {
		return err
	}
	if len(s.AllowedEmailDomains) == 0 {
		return nil
	}
	domain := email[strings.LastIndex(email, "@")+1:]
	for _, d := range s.AllowedEmailDomains {
		if strings.EqualFold(strings.TrimSpace(d), domain) {
			return nil
		}
	}
	return Invalid("Accounts with the email domain %s are not allowed", domain)
}

// GetUser returns a user by id.
func (c *Core) GetUser(id int64) (*models.User, error) {
	var u models.User
	if err := c.q.GetUser.Get(&u, id); err != nil {
		return nil, notFoundOr(err, "User")
	}
	return &u, nil
}

// GetUserByEmail returns a user by email, case-insensitively.
func (c *Core) GetUserByEmail(email string) (*models.User, error) {
	email = strings.TrimSpace(email)
	if len(email) > MaxEmailLen {
		// No account has one (RFC 5321); do not send it to the database.
		return nil, NotFound("User")
	}
	var u models.User
	if err := c.q.GetUserByEmail.Get(&u, email); err != nil {
		return nil, notFoundOr(err, "User")
	}
	return &u, nil
}

// GetUserByOIDCSubject returns the user linked to an identity provider subject.
func (c *Core) GetUserByOIDCSubject(sub string) (*models.User, error) {
	var u models.User
	if err := c.q.GetUserByOIDCSubject.Get(&u, sub); err != nil {
		return nil, notFoundOr(err, "User")
	}
	return &u, nil
}

// Sort is how a paged list is ordered: by one of the columns its query
// knows, ascending unless Desc. The zero value is the list's own order.
type Sort struct {
	By   string
	Desc bool
}

// args are the query's two sort arguments. A column the list does not
// sort by leaves the list in its own order.
func (s Sort) args(known ...string) (string, string) {
	if !oneOf(s.By, known...) {
		return "", "asc"
	}
	if s.Desc {
		return s.By, "desc"
	}
	return s.By, "asc"
}

// UserFilter narrows and orders the list of users. Status is "active" or
// "disabled".
type UserFilter struct {
	Search string
	Role   string
	Status string
	Sort   Sort
}

// QueryUsers searches users by email or name, optionally filtered by role.
func (c *Core) QueryUsers(search, role string, offset, limit int) ([]models.User, int, error) {
	return c.FilterUsers(UserFilter{Search: search, Role: role}, offset, limit)
}

// FilterUsers is QueryUsers with every filter of the admin page's list.
func (c *Core) FilterUsers(f UserFilter, offset, limit int) ([]models.User, int, error) {
	if !oneOf(f.Status, "", "active", "disabled") {
		return nil, 0, Invalid("Unknown status: %s", f.Status)
	}
	by, dir := f.Sort.args("name", "email", "last_login", "enabled")
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	out := []models.User{}
	if err := c.q.QueryUsers.Select(&out, strings.TrimSpace(f.Search), f.Role, offset, limit, by, dir, f.Status); err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}

// UpdateUserProfile changes a user's names.
func (c *Core) UpdateUserProfile(id int64, first, last string) (err error) {
	t := c.track("user", "update_user", strconv.FormatInt(id, 10))
	defer func() { t.done(err) }()
	first, last = strings.TrimSpace(first), strings.TrimSpace(last)
	if first == "" {
		return Invalid("First name is required")
	}
	return execOne(c.q.UpdateUserProfile, "User", id, first, last, strings.TrimSpace(first+" "+last))
}

// SetUserEnabled enables or disables an account. The last enabled admin
// cannot be disabled.
func (c *Core) SetUserEnabled(id int64, enabled bool) (err error) {
	t := c.track("user", "set_user_enabled", strconv.FormatInt(id, 10))
	defer func() { t.done(err) }()
	if !enabled {
		if err := c.guardLastAdmin(id); err != nil {
			return err
		}
	}
	return execOne(c.q.SetUserEnabled, "User", id, enabled)
}

// AddUserRoles grants roles to a user. Existing roles are left alone.
func (c *Core) AddUserRoles(id int64, roles ...string) error {
	for _, r := range roles {
		if !models.ValidRole(r) {
			return Invalid("Unknown role: %s", r)
		}
		if _, err := c.q.AddUserRole.Exec(id, r); err != nil {
			if isForeignKeyViolation(err) {
				return NotFound("User")
			}
			return err
		}
	}
	return nil
}

// RemoveUserRole revokes a role. The last enabled admin keeps the admin role.
func (c *Core) RemoveUserRole(id int64, role string) error {
	if role == models.RoleAdmin {
		if err := c.guardLastAdmin(id); err != nil {
			return err
		}
	}
	_, err := c.q.RemoveUserRole.Exec(id, role)
	return err
}

// SetUserRoles replaces a user's roles.
func (c *Core) SetUserRoles(id int64, roles []string) (err error) {
	t := c.track("user", "set_user_roles", strconv.FormatInt(id, 10))
	defer func() { t.done(err) }()
	keepsAdmin := false
	for _, r := range roles {
		if !models.ValidRole(r) {
			return Invalid("Unknown role: %s", r)
		}
		keepsAdmin = keepsAdmin || r == models.RoleAdmin
	}
	if !keepsAdmin {
		if err := c.guardLastAdmin(id); err != nil {
			return err
		}
	}
	tx, err := c.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Stmtx(c.q.DeleteUserRoles).Exec(id); err != nil {
		return err
	}
	for _, r := range roles {
		if _, err := tx.Stmtx(c.q.AddUserRole).Exec(id, r); err != nil {
			if isForeignKeyViolation(err) {
				return NotFound("User")
			}
			return err
		}
	}
	return tx.Commit()
}

// guardLastAdmin refuses a change that would leave no enabled admin.
func (c *Core) guardLastAdmin(id int64) error {
	u, err := c.GetUser(id)
	if err != nil {
		return err
	}
	if !u.HasRole(models.RoleAdmin) || !u.Enabled {
		return nil
	}
	var n int
	if err := c.q.CountUsersWithRole.Get(&n, models.RoleAdmin); err != nil {
		return err
	}
	if n <= 1 {
		return Conflict("This is the only admin. Make another user an admin first")
	}
	return nil
}

// SetPassword validates and stores a new password for the user.
func (c *Core) SetPassword(id int64, password string) error {
	if len(password) < minPasswordLen {
		return Invalid("Password must be at least %d characters", minPasswordLen)
	}
	if len(password) > maxPasswordLen {
		return Invalid("Password must be at most %d characters", maxPasswordLen)
	}
	hash, err := c.hashPassword(password)
	if err != nil {
		return err
	}
	if err := execOne(c.q.SetUserPassword, "User", id, string(hash)); err != nil {
		return err
	}
	// A new password ends every API token, as it ends every session.
	return c.RevokeUserTokens(id, 0)
}

// errBadLogin is deliberately the same for an unknown email, a wrong
// password and a disabled account.
var errBadLogin = Errorf(401, "Invalid email or password")

// Authenticate checks an email and password and records the login. Every
// attempt runs exactly one bcrypt compare at the site's cost, against the
// dummy hash when there is no usable hash, so the response time does not
// tell which emails have accounts.
func (c *Core) Authenticate(email, password string) (*models.User, error) {
	u, err := c.GetUserByEmail(email)
	if err != nil && ErrCode(err) != 404 {
		return nil, err
	}
	usable := err == nil && u.PasswordHash != "" && len(password) <= maxPasswordLen
	hash := c.dummyHash()
	if usable {
		hash = []byte(u.PasswordHash)
	}
	ok, err := c.passwordMatches(hash, password)
	if err != nil {
		return nil, err
	}
	if !usable || !ok || !u.Enabled {
		return nil, errBadLogin
	}
	if err := c.RecordLogin(u.ID); err != nil {
		return nil, err
	}
	return u, nil
}

// ChangePassword sets a new password after verifying the current one. A user
// who has no password yet (created by an admin or through SSO) may set one
// without supplying a current password.
func (c *Core) ChangePassword(id int64, current, next string) (err error) {
	t := c.track("user", "change_password", strconv.FormatInt(id, 10))
	t.always()
	defer func() { t.done(err) }()
	u, err := c.GetUser(id)
	if err != nil {
		return err
	}
	if u.PasswordHash != "" {
		if len(current) > maxPasswordLen {
			return Invalid("Current password is incorrect")
		}
		if ok, err := c.passwordMatches([]byte(u.PasswordHash), current); err != nil {
			return err
		} else if !ok {
			return Invalid("Current password is incorrect")
		}
	}
	return c.SetPassword(id, next)
}

// RecordLogin stamps the user's last login time.
func (c *Core) RecordLogin(id int64) error {
	_, err := c.q.TouchUserLogin.Exec(id)
	return err
}

// LinkOIDCSubject ties an identity provider subject to a user.
func (c *Core) LinkOIDCSubject(id int64, sub string) error {
	return execOne(c.q.SetUserOIDCSubject, "User", id, sub)
}

// NewToken returns a URL-safe random secret with 256 bits of entropy.
func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("core: reading random bytes: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken returns the hex SHA-256 of a token. Tokens are high-entropy
// random values, so a fast hash is sufficient for storing them.
func HashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// CreatePasswordToken issues a single-use token that lets the user set a
// password within ttl. Only its hash is stored.
func (c *Core) CreatePasswordToken(userID int64, ttl time.Duration) (string, error) {
	token := NewToken()
	if _, err := c.q.InsertPasswordToken.Exec(HashToken(token), userID, c.now().Add(ttl)); err != nil {
		if isForeignKeyViolation(err) {
			return "", NotFound("User")
		}
		return "", err
	}
	return token, nil
}

// PasswordTokenUser returns the user a valid token belongs to without using it up.
func (c *Core) PasswordTokenUser(token string) (*models.User, error) {
	var id int64
	if err := c.q.PeekPasswordToken.Get(&id, HashToken(token), c.now()); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, Invalid("This link is invalid or has expired")
		}
		return nil, err
	}
	return c.GetUser(id)
}

// ResetPasswordWithToken consumes a token and sets the user's password. All
// other outstanding tokens for the user are revoked.
func (c *Core) ResetPasswordWithToken(token, password string) (*models.User, error) {
	if len(password) < minPasswordLen {
		return nil, Invalid("Password must be at least %d characters", minPasswordLen)
	}
	if len(password) > maxPasswordLen {
		return nil, Invalid("Password must be at most %d characters", maxPasswordLen)
	}
	var id int64
	if err := c.q.ConsumePasswordToken.Get(&id, HashToken(token), c.now()); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, Invalid("This link is invalid or has expired")
		}
		return nil, err
	}
	if err := c.SetPassword(id, password); err != nil {
		return nil, err
	}
	if _, err := c.q.DeleteUserPasswordTokens.Exec(id); err != nil {
		return nil, err
	}
	// Whoever holds the link is acting as its user.
	a := c.actor
	a.UserID = id
	c.As(a).event("user", "reset_password", strconv.FormatInt(id, 10), nil)
	return c.GetUser(id)
}

// GetSettings returns the application settings, or defaults when unset.
func (c *Core) GetSettings() (models.Settings, error) {
	s := models.Settings{AllowedEmailDomains: []string{}}
	var raw []byte
	if err := c.q.GetSetting.Get(&raw, settingsKey); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return s, nil
		}
		return s, err
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, err
	}
	if s.AllowedEmailDomains == nil {
		s.AllowedEmailDomains = []string{}
	}
	return s, nil
}

// SaveSettings validates and stores the application settings.
func (c *Core) SaveSettings(s models.Settings) (err error) {
	t := c.track("settings", "save_settings", settingsKey)
	defer func() { t.done(err) }()
	clean := []string{}
	for _, d := range s.AllowedEmailDomains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		if strings.ContainsAny(d, "@ /") || !strings.Contains(d, ".") {
			return Invalid("Invalid email domain: %s", d)
		}
		clean = append(clean, d)
	}
	s.AllowedEmailDomains = clean
	site, err := cleanSite(s.Site)
	if err != nil {
		return err
	}
	s.Site = site
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if _, err = c.q.SetSetting.Exec(settingsKey, raw); err != nil {
		return err
	}
	c.cache.Set(siteCacheKey, c.siteFrom(site), siteCacheTTL)
	return nil
}

// --- helpers ---------------------------------------------------------------

type execer interface {
	Exec(args ...any) (sql.Result, error)
}

// execOne runs a statement expected to touch exactly one row and returns
// NotFound when it touched none.
func execOne(stmt execer, what string, args ...any) error {
	res, err := stmt.Exec(args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return NotFound(what)
	}
	return nil
}

func notFoundOr(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return NotFound(what)
	}
	return err
}

func pqCode(err error) string {
	var pe *pq.Error
	if errors.As(err, &pe) {
		return string(pe.Code)
	}
	return ""
}

func isUniqueViolation(err error) bool     { return pqCode(err) == "23505" }
func isForeignKeyViolation(err error) bool { return pqCode(err) == "23503" }
func isCheckViolation(err error) bool      { return pqCode(err) == "23514" }
