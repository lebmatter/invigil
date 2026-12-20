package core

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Safe Exam Browser (SEB, safeexambrowser.org) locks the candidate's
// computer to the exam. An exam with require_seb is sat only in SEB:
//
//   - The exam page outside SEB offers a one-time launch link,
//     sebs://<host>/seb/<token>/config.seb.
//   - SEB fetches that settings file, generated here, and opens its startURL,
//     /seb/<token>/start, which uses the token up and signs the candidate in.
//   - SEB proves it runs those settings with their Config Key: the SHA-256 of
//     the page's URL followed by the Config Key, sent in the
//     X-SafeExamBrowser-ConfigKeyHash header (SEB for Windows) or read by the
//     page from SafeExamBrowser.security.configKey (macOS, iPad). The web
//     layer checks it against the launch's config_key.
//
// The startURL holds the token, so every launch has its own Config Key.

// SEBLaunchTTL is how long a launch link can be opened.
const SEBLaunchTTL = 5 * time.Minute

// SEBLaunch is a link that opens one submission in Safe Exam Browser.
type SEBLaunch struct {
	TokenHash    string     `db:"token_hash"`
	UserID       int64      `db:"user_id"`
	SubmissionID string     `db:"submission_id"`
	Video        bool       `db:"video"`
	ConfigKey    string     `db:"config_key"`
	ExpiresAt    time.Time  `db:"expires_at"`
	UsedAt       *time.Time `db:"used_at"`
}

// sebSettings is an SEB configuration: string keys with values of type
// bool, int, string, []any or sebSettings.
type sebSettings map[string]any

// SEBStartPath, SEBConfigPath and SEBQuitPath are the site paths SEB is
// sent to.
func SEBStartPath(token string) string  { return "/seb/" + token + "/start" }
func SEBConfigPath(token string) string { return "/seb/" + token + "/config.seb" }

const SEBQuitPath = "/seb/quit"

// newSEBSettings is the configuration of one launch. root is the site's
// public URL. Every key is one SEB knows; settings left out keep SEB's
// defaults (no URL filter, no quit password).
func newSEBSettings(root, token string, video bool) sebSettings {
	return sebSettings{
		// 0: the file starts an exam; it does not reconfigure SEB.
		"configPurpose": 0,
		"startURL":      root + SEBStartPath(token),
		// SEB quits, after asking, when a page links to quitURL.
		"quitURL":        root + SEBQuitPath,
		"quitURLConfirm": true,
		"allowQuit":      true,
		// Send the Config Key with requests and to the page.
		"sendBrowserExamKey":       true,
		"browserWindowAllowReload": true,
		// The camera, for video proctoring.
		"allowVideoCapture": video,
		"allowAudioCapture": video,
		// Start clean, so only the launch's session is in SEB, and leave
		// nothing behind.
		"examSessionClearCookiesOnStart": true,
		"examSessionClearCookiesOnEnd":   true,
		"allowPreferencesWindow":         false,
		"allowSpellCheck":                false,
		"allowDictionaryLookup":          false,
	}
}

// sortedKeys orders a dictionary's keys as SEB does for the Config Key:
// case-insensitively, then ordinally to break ties.
func sortedKeys(m sebSettings) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := strings.ToLower(keys[i]), strings.ToLower(keys[j])
		if a != b {
			return a < b
		}
		return keys[i] < keys[j]
	})
	return keys
}

// sebJSON writes v as SEB-JSON, the form the Config Key is a hash of: no
// whitespace, dictionary keys sorted, nothing escaped, empty dictionaries
// left out, originatorVersion dropped.
func sebJSON(b *strings.Builder, v any) {
	switch x := v.(type) {
	case sebSettings:
		b.WriteByte('{')
		n := 0
		for _, k := range sortedKeys(x) {
			if k == "originatorVersion" {
				continue
			}
			if d, ok := x[k].(sebSettings); ok && len(d) == 0 {
				continue
			}
			if n > 0 {
				b.WriteByte(',')
			}
			n++
			b.WriteString(`"` + k + `":`)
			sebJSON(b, x[k])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			sebJSON(b, e)
		}
		b.WriteByte(']')
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case int:
		b.WriteString(strconv.Itoa(x))
	case string:
		b.WriteString(`"` + x + `"`)
	default:
		panic(fmt.Sprintf("core: SEB setting of type %T", v))
	}
}

// ConfigKey is the SEB Config Key of the settings: the lowercase hex
// SHA-256 of their SEB-JSON.
func (s sebSettings) ConfigKey() string {
	var b strings.Builder
	sebJSON(&b, s)
	h := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(h[:])
}

// Plist renders the settings as an unencrypted SEB config file: an XML
// property list.
func (s sebSettings) Plist() []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	plistValue(&b, s, "")
	b.WriteString("</plist>\n")
	return []byte(b.String())
}

func plistValue(b *strings.Builder, v any, indent string) {
	switch x := v.(type) {
	case sebSettings:
		b.WriteString(indent + "<dict>\n")
		for _, k := range sortedKeys(x) {
			b.WriteString(indent + "\t<key>" + xmlText(k) + "</key>\n")
			plistValue(b, x[k], indent+"\t")
		}
		b.WriteString(indent + "</dict>\n")
	case []any:
		b.WriteString(indent + "<array>\n")
		for _, e := range x {
			plistValue(b, e, indent+"\t")
		}
		b.WriteString(indent + "</array>\n")
	case bool:
		b.WriteString(indent + "<" + strconv.FormatBool(x) + "/>\n")
	case int:
		b.WriteString(indent + "<integer>" + strconv.Itoa(x) + "</integer>\n")
	case string:
		b.WriteString(indent + "<string>" + xmlText(x) + "</string>\n")
	default:
		panic(fmt.Sprintf("core: SEB setting of type %T", v))
	}
}

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func xmlText(s string) string { return xmlEscaper.Replace(s) }

// SEBHash is what SEB reports for a page: the lowercase hex SHA-256 of the
// page's absolute URL, without its fragment, followed by the Config Key.
func SEBHash(url, configKey string) string {
	if i := strings.IndexByte(url, '#'); i >= 0 {
		url = url[:i]
	}
	h := sha256.Sum256([]byte(url + configKey))
	return hex.EncodeToString(h[:])
}

// SEBHashOK reports whether hash is what SEB, running the launch's
// settings, reports for url.
func (l *SEBLaunch) SEBHashOK(url, hash string) bool {
	want := SEBHash(url, l.ConfigKey)
	return subtle.ConstantTimeCompare([]byte(want), []byte(strings.ToLower(strings.TrimSpace(hash)))) == 1
}

// NewSEBLaunch issues a one-time link that opens the candidate's own
// submission in Safe Exam Browser. It returns the token.
func (c *Core) NewSEBLaunch(u *models.User, submissionID string) (string, error) {
	sub, s, err := c.ownSubmission(u, submissionID)
	if err != nil {
		return "", err
	}
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return "", err
	}
	if !exam.RequireSEB {
		return "", Invalid("This exam does not use Safe Exam Browser")
	}
	switch sub.Status {
	case models.SubRegistered, models.SubStarted:
	default:
		return "", Invalid("This exam is not open to you.")
	}
	if done, err := c.expire(sub, s); err != nil {
		return "", err
	} else if done {
		return "", Invalid("This exam has ended.")
	}
	if !c.limit.Allow("seb:"+u.Email, 20, time.Hour) {
		return "", Errorf(429, "Too many attempts to open Safe Exam Browser. Try again later.")
	}
	token := NewToken()
	video := exam.EnableVideoProctoring
	key := newSEBSettings(c.RootURL(), token, video).ConfigKey()
	_, err = c.q.InsertSEBLaunch.Exec(HashToken(token), u.ID, sub.ID, video, key, c.now().Add(SEBLaunchTTL))
	if err != nil {
		return "", err
	}
	return token, nil
}

var errSEBLink = Errorf(410, "This Safe Exam Browser link has expired or was already used. Open the exam again from your browser.")

// SEBConfig returns the SEB config file of an unused, unexpired launch.
func (c *Core) SEBConfig(token string) ([]byte, error) {
	var l SEBLaunch
	if err := c.q.GetSEBLaunch.Get(&l, HashToken(token)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errSEBLink
		}
		return nil, err
	}
	if l.UsedAt != nil || !c.now().Before(l.ExpiresAt) {
		return nil, errSEBLink
	}
	return newSEBSettings(c.RootURL(), token, l.Video).Plist(), nil
}

// UseSEBLaunch uses a launch up, once, and returns it: the caller signs its
// user in.
func (c *Core) UseSEBLaunch(token string) (*SEBLaunch, error) {
	var l SEBLaunch
	if err := c.q.UseSEBLaunch.Get(&l, HashToken(token), c.now()); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errSEBLink
		}
		return nil, err
	}
	return &l, nil
}

// SEBLaunchByHash returns a used launch by its token hash, as a session
// keeps it, for checking what SEB reports. It must belong to u.
func (c *Core) SEBLaunchByHash(u *models.User, tokenHash string) (*SEBLaunch, error) {
	var l SEBLaunch
	if err := c.q.GetSEBLaunch.Get(&l, tokenHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, NotFound("Safe Exam Browser launch")
		}
		return nil, err
	}
	if u == nil || l.UserID != u.ID || l.UsedAt == nil {
		return nil, NotFound("Safe Exam Browser launch")
	}
	return &l, nil
}

// SubmissionRequiresSEB reports whether u, as the candidate, must sit the
// submission in Safe Exam Browser. It is false for anyone else (proctors,
// staff) and for an unknown submission, which the call itself turns down.
// The answer is cached for a short while: the submission calls ask it on
// every request.
func (c *Core) SubmissionRequiresSEB(u *models.User, submissionID string) (bool, error) {
	if u == nil {
		return false, nil
	}
	key := "seb:" + submissionID + ":" + strconv.FormatInt(u.ID, 10)
	if v, ok := c.cache.Get(key); ok {
		return v.(bool), nil
	}
	var req bool
	if err := c.q.SubmissionRequiresSEB.Get(&req, submissionID, u.ID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	c.cache.Set(key, req, 30*time.Second)
	return req, nil
}

// PruneSEBLaunches deletes launches a day past their expiry.
func (c *Core) PruneSEBLaunches() error {
	_, err := c.q.PruneSEBLaunches.Exec(c.now())
	return err
}
