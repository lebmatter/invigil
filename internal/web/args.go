package web

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/core"
)

// args are the arguments of an API call, by name.
//
// The page scripts send them loosely typed: a JSON body whose values may be
// numbers-as-strings, 0/1 for booleans, and objects either inline or as a
// JSON string; or a plain form. args reads all of those the same way.
type args map[string]json.RawMessage

// readArgs collects the call's arguments from the query string, a form body
// or a JSON object body.
func readArgs(c echo.Context) (args, error) {
	out := args{}
	put := func(k, v string) {
		b, _ := json.Marshal(v)
		out[k] = b
	}
	for k, v := range c.QueryParams() {
		if len(v) > 0 {
			put(k, v[0])
		}
	}

	req := c.Request()
	ct := req.Header.Get(echo.HeaderContentType)
	switch {
	case strings.HasPrefix(ct, echo.MIMEApplicationJSON):
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, core.Invalid("Could not read the request")
		}
		if len(bytes.TrimSpace(body)) == 0 {
			return out, nil
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(body, &m); err != nil {
			return nil, core.Invalid("Invalid request")
		}
		for k, v := range m {
			out[k] = v
		}
	case strings.HasPrefix(ct, echo.MIMEApplicationForm), strings.HasPrefix(ct, echo.MIMEMultipartForm):
		form, err := c.FormParams()
		if err != nil {
			return nil, core.Invalid("Invalid request")
		}
		for k, v := range form {
			if len(v) > 0 {
				put(k, v[0])
			}
		}
	}
	return out, nil
}

// has reports whether the argument was sent with a non-null value.
func (a args) has(key string) bool {
	v := bytes.TrimSpace(a[key])
	return len(v) > 0 && !bytes.Equal(v, []byte("null"))
}

// str returns a scalar argument as text ("" when absent).
func (a args) str(key string) string {
	v := bytes.TrimSpace(a[key])
	if !a.has(key) {
		return ""
	}
	if v[0] == '"' {
		var s string
		if json.Unmarshal(v, &s) == nil {
			return strings.TrimSpace(s)
		}
		return ""
	}
	if v[0] == '{' || v[0] == '[' {
		return ""
	}
	return string(v)
}

// int returns a numeric argument, or def when it is absent.
func (a args) int(key string, def int) (int, error) {
	if !a.has(key) || a.str(key) == "" {
		return def, nil
	}
	var n core.FlexInt
	if err := json.Unmarshal(a[key], &n); err != nil {
		return 0, core.Invalid("%s must be a number", key)
	}
	return int(n), nil
}

// flag returns a boolean argument sent as true/false, 1/0 or "1"/"0".
// Absent or unreadable is false.
func (a args) flag(key string) bool {
	if !a.has(key) {
		return false
	}
	var b core.FlexBool
	if err := json.Unmarshal(a[key], &b); err != nil {
		return false
	}
	return bool(b)
}

// decode reads a structured argument into v.
func (a args) decode(key string, v any) error {
	if !a.has(key) {
		return core.Invalid("Missing %s", key)
	}
	return core.DecodeArg(a[key], v)
}

// list reads an argument that is a list of strings, or one string holding
// a list separated by commas, semicolons or whitespace (pasted emails).
func (a args) list(key string) []string {
	if !a.has(key) {
		return nil
	}
	v := bytes.TrimSpace(a[key])
	if v[0] == '[' {
		var l []string
		if json.Unmarshal(v, &l) == nil {
			return core.SplitEmails(strings.Join(l, "\n"))
		}
		return nil
	}
	s := a.str(key)
	if strings.HasPrefix(s, "[") {
		var l []string
		if json.Unmarshal([]byte(s), &l) == nil {
			return core.SplitEmails(strings.Join(l, "\n"))
		}
	}
	return core.SplitEmails(s)
}
