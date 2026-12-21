// Package rest serves the REST API at /api/v1, for integrations such as an
// ERP or an LMS.
//
// A caller sends a team token (Authorization: Bearer inv_tok_...), made by
// an admin for one team. core.AuthenticateToken checks it afresh on every
// call and says what it may do now; an operation (internal/ops) then runs
// in the token's strict team scope. Session cookies are never read, so
// there is no CSRF to guard against, and no CORS headers are sent: the API
// is for servers, not for browser pages.
//
// Answers are JSON: {"data": ...}, or for a feed {"data": [...],
// "next_cursor": ...}. Errors are {"error": {"code", "message"}} with the
// matching status. Every call is recorded in the audit log.
package rest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/ops"
	"github.com/lebmatter/invigil/models"
)

// Prefix is where the API is served.
const Prefix = "/api/v1"

// auditChannel marks the API's entries in the audit log.
const auditChannel = core.ChannelAPI

// maxAnswer caps an answer; feeds page well below it.
const maxAnswer = 8 << 20

// Options configure the server.
type Options struct {
	RootURL       string
	MaxBodySize   int64
	RatePerMinute int
	Version       string
	Log           *log.Logger
}

// Server answers REST requests.
type Server struct {
	core   *core.Core
	opt    Options
	routes []route
}

// route is an operation's path, split into segments; a segment "{name}"
// is a parameter.
type route struct {
	op   *ops.Op
	segs []string
}

// New returns a Server with every operation that has a route.
func New(co *core.Core, opt Options) *Server {
	if opt.MaxBodySize <= 0 {
		opt.MaxBodySize = 4 << 20
	}
	if opt.RatePerMinute <= 0 {
		opt.RatePerMinute = 300
	}
	if opt.Version == "" {
		opt.Version = "dev"
	}
	if opt.Log == nil {
		opt.Log = log.New(io.Discard, "", 0)
	}
	s := &Server{core: co, opt: opt}
	for _, o := range ops.All() {
		if o.Path != "" {
			s.routes = append(s.routes, route{op: o, segs: strings.Split(strings.Trim(o.Path, "/"), "/")})
		}
	}
	// Routes with more fixed segments win: /exams/{exam}/analytics/questions
	// over a parameter in its place.
	sort.SliceStable(s.routes, func(i, j int) bool { return fixed(s.routes[i].segs) > fixed(s.routes[j].segs) })
	return s
}

func fixed(segs []string) int {
	n := 0
	for _, s := range segs {
		if !isParam(s) {
			n++
		}
	}
	return n
}

func isParam(seg string) bool { return strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") }

// Ops returns the operations the API serves, for documentation and tests.
func (s *Server) Ops() []*ops.Op {
	out := make([]*ops.Op, len(s.routes))
	for i, r := range s.routes {
		out[i] = r.op
	}
	return out
}

// apiError is an error answer.
type apiError struct {
	status  int
	code    string
	message string
}

func errorf(status int, code, msg string) *apiError { return &apiError{status, code, msg} }

// codeOf names a status for the error envelope.
func codeOf(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid_request"
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusMethodNotAllowed:
		return "method_not_allowed"
	case http.StatusConflict:
		return "conflict"
	case http.StatusRequestEntityTooLarge:
		return "too_large"
	case http.StatusUnsupportedMediaType:
		return "unsupported_media_type"
	case http.StatusUnprocessableEntity:
		return "unprocessable"
	case http.StatusTooManyRequests:
		return "rate_limited"
	}
	return "internal"
}

// fromErr turns an error of an operation into an answer.
func fromErr(err error) *apiError {
	var ae ops.ArgError
	if errors.As(err, &ae) {
		return errorf(http.StatusBadRequest, "invalid_argument", ae.Error())
	}
	code := core.ErrCode(err)
	if code >= 500 || code < 400 {
		return errorf(http.StatusInternalServerError, "internal", "Something went wrong. Please try again")
	}
	msg := err.Error()
	if msg == "" {
		msg = http.StatusText(code)
	}
	if code == http.StatusBadRequest {
		return errorf(code, "invalid_argument", msg)
	}
	return errorf(code, codeOf(code), msg)
}

var idempotencyKey = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,100}$`)

// Serve answers one request. ip is the caller's address, for the audit
// log and the token's last use.
func (s *Server) Serve(w http.ResponseWriter, r *http.Request, ip string) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")

	segs, ok := splitPath(r.URL.EscapedPath())
	if !ok {
		s.fail(w, errorf(http.StatusNotFound, "not_found", "No such path"))
		return
	}

	// Find the route before the token: an unknown path is a 404 whoever asks.
	var rt *route
	var params map[string]string
	special := ""
	switch strings.Join(segs, "/") {
	case "me", "openapi.json":
		special = strings.Join(segs, "/")
		if r.Method != http.MethodGet {
			h.Set("Allow", "GET")
			s.fail(w, errorf(http.StatusMethodNotAllowed, "method_not_allowed", "Use GET"))
			return
		}
	default:
		var allow []string
		rt, params, allow = s.match(r.Method, segs)
		if rt == nil {
			if len(allow) > 0 {
				h.Set("Allow", strings.Join(allow, ", "))
				s.fail(w, errorf(http.StatusMethodNotAllowed, "method_not_allowed", "Use "+strings.Join(allow, " or ")))
				return
			}
			s.fail(w, errorf(http.StatusNotFound, "not_found", "No such path"))
			return
		}
	}

	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(raw) == "" {
		h.Set("WWW-Authenticate", `Bearer realm="invigil"`)
		s.fail(w, errorf(http.StatusUnauthorized, "unauthorized", "A team token is required (Authorization: Bearer inv_tok_...)"))
		return
	}
	cl, err := s.core.AuthenticateToken(strings.TrimSpace(raw), core.ChannelAPI, ip)
	if err != nil {
		e := fromErr(err)
		if e.status == http.StatusInternalServerError {
			s.opt.Log.Printf("error: rest: authenticating: %v", err)
		}
		if e.status == http.StatusUnauthorized {
			h.Set("WWW-Authenticate", `Bearer realm="invigil", error="invalid_token"`)
		}
		s.fail(w, e)
		return
	}

	allowed, left, reset := s.core.Limiter().Take("api:"+cl.Token.ID, s.opt.RatePerMinute, time.Minute)
	h.Set("X-RateLimit-Limit", strconv.Itoa(s.opt.RatePerMinute))
	h.Set("X-RateLimit-Remaining", strconv.Itoa(left))
	h.Set("X-RateLimit-Reset", strconv.Itoa(int((reset+time.Second-1)/time.Second)))
	if !allowed {
		h.Set("Retry-After", strconv.Itoa(int((reset+time.Second-1)/time.Second)))
		s.fail(w, errorf(http.StatusTooManyRequests, "rate_limited", "Too many requests. Please wait a moment"))
		return
	}

	switch special {
	case "me":
		s.ok(w, http.StatusOK, map[string]any{"data": me(cl)})
		return
	case "openapi.json":
		s.ok(w, http.StatusOK, s.OpenAPI())
		return
	}
	s.call(w, r, cl, ip, rt, params)
}

// call runs a route's operation for an authenticated caller.
func (s *Server) call(w http.ResponseWriter, r *http.Request, cl *core.Caller, ip string, rt *route, params map[string]string) {
	o := rt.op
	// What the call changes is recorded by core as the token's, with the
	// same request id as this call's own row.
	rid := core.NewRequestID()
	co := s.core.As(core.Actor{TokenID: cl.Token.ID, Team: cl.Team(), Channel: auditChannel, IP: ip, RequestID: rid})
	audit := func(outcome, target string) {
		// A change that went through is its own row, with what changed.
		if outcome == models.AuditOK && !o.ReadOnly {
			return
		}
		err := s.core.Audit(core.AuditInput{
			TokenID: cl.Token.ID, Team: cl.Team(), Channel: auditChannel,
			Action: o.Name, Target: target, Outcome: outcome, IP: ip, RequestID: rid,
		})
		if err != nil {
			s.opt.Log.Printf("error: rest: audit %s: %v", o.Name, err)
		}
	}
	if !cl.Can(o.Perm) {
		audit(models.AuditDenied, "")
		s.fail(w, errorf(http.StatusForbidden, "forbidden", "This token does not hold "+o.Perm+", which this needs"))
		return
	}

	var body []byte
	if r.Method != http.MethodGet {
		if ct := r.Header.Get("Content-Type"); r.ContentLength != 0 && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
			s.fail(w, errorf(http.StatusUnsupportedMediaType, "unsupported_media_type", "Send JSON (Content-Type: application/json)"))
			return
		}
		var err error
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, s.opt.MaxBodySize))
		if err != nil {
			s.fail(w, errorf(http.StatusRequestEntityTooLarge, "too_large", "The request is too large"))
			return
		}
	} else if r.ContentLength > 0 {
		s.fail(w, errorf(http.StatusBadRequest, "invalid_request", "A GET request takes no body"))
		return
	}

	// A retried call with the same Idempotency-Key gets the first answer.
	key := r.Header.Get("Idempotency-Key")
	fingerprint := ""
	if key != "" {
		if r.Method == http.MethodGet {
			s.fail(w, errorf(http.StatusBadRequest, "invalid_request", "Idempotency-Key is for POST, PUT and PATCH"))
			return
		}
		if !idempotencyKey.MatchString(key) {
			s.fail(w, errorf(http.StatusBadRequest, "invalid_request", "Idempotency-Key must be 1 to 100 letters, digits, _ . : or -"))
			return
		}
		sum := sha256.Sum256(body)
		fingerprint = r.Method + " " + r.URL.EscapedPath() + "?" + r.URL.RawQuery + " " + hex.EncodeToString(sum[:])
		prev, err := s.core.GetIdempotent(cl.Token.ID, key)
		if err != nil {
			s.opt.Log.Printf("error: rest: idempotency: %v", err)
			s.fail(w, fromErr(err))
			return
		}
		if prev != nil {
			if prev.Request != fingerprint {
				s.fail(w, errorf(http.StatusUnprocessableEntity, "idempotency_key_reused", "This Idempotency-Key was used for another request"))
				return
			}
			w.Header().Set("Idempotent-Replayed", "true")
			s.write(w, prev.Status, prev.Body)
			return
		}
	}

	args, err := o.RequestArgs(params, r.URL.Query(), body)
	if err != nil {
		audit(models.AuditDenied, "")
		s.fail(w, fromErr(err))
		return
	}
	out, target, err := o.Run(ops.NewCtx(co, cl), args)
	if err != nil {
		e := fromErr(err)
		outcome := models.AuditError
		switch {
		case e.status == http.StatusInternalServerError:
			s.opt.Log.Printf("error: rest: %s: %v", o.Name, err)
		case e.code == "invalid_argument", e.status == http.StatusForbidden:
			outcome = models.AuditDenied
		}
		audit(outcome, target)
		b := s.encode(e.envelope())
		if key != "" && e.status < 500 {
			s.keep(cl, key, fingerprint, e.status, b)
		}
		s.write(w, e.status, b)
		return
	}

	var answer any = map[string]any{"data": out}
	if p, ok := out.(ops.Page); ok {
		answer = p
	}
	b, err := json.Marshal(answer)
	if err != nil {
		s.opt.Log.Printf("error: rest: %s: encoding: %v", o.Name, err)
		audit(models.AuditError, target)
		s.fail(w, errorf(http.StatusInternalServerError, "internal", "Something went wrong"))
		return
	}
	if len(b) > maxAnswer {
		audit(models.AuditError, target)
		s.fail(w, errorf(http.StatusBadRequest, "too_large", "The answer is too large. Narrow the request or use a smaller limit"))
		return
	}
	status := http.StatusOK
	if r.Method == http.MethodPost && !o.Idempotent {
		status = http.StatusCreated
	}
	audit(models.AuditOK, target)
	if key != "" {
		s.keep(cl, key, fingerprint, status, b)
	}
	s.write(w, status, b)
}

// keep stores an answer for its Idempotency-Key. A failure to keep it is
// logged: the call itself is done.
func (s *Server) keep(cl *core.Caller, key, fingerprint string, status int, body []byte) {
	err := s.core.PutIdempotent(cl.Token.ID, key, core.IdempotentAnswer{Request: fingerprint, Status: status, Body: body})
	if err != nil {
		s.opt.Log.Printf("error: rest: keeping an idempotent answer: %v", err)
	}
}

// match finds the route of a method and path. With no route for the
// method, allow lists the methods the path has.
func (s *Server) match(method string, segs []string) (*route, map[string]string, []string) {
	var allow []string
	for i := range s.routes {
		rt := &s.routes[i]
		params, ok := matchSegs(rt.segs, segs)
		if !ok {
			continue
		}
		if rt.op.Method == method {
			return rt, params, nil
		}
		allow = append(allow, rt.op.Method)
	}
	sort.Strings(allow)
	return nil, nil, allow
}

func matchSegs(pattern, segs []string) (map[string]string, bool) {
	if len(pattern) != len(segs) {
		return nil, false
	}
	params := map[string]string{}
	for i, p := range pattern {
		if isParam(p) {
			if segs[i] == "" {
				return nil, false
			}
			params[p[1:len(p)-1]] = segs[i]
		} else if p != segs[i] {
			return nil, false
		}
	}
	return params, true
}

// splitPath splits the escaped path under Prefix into its unescaped
// segments, so an id with a "/" in it can be sent as %2F.
func splitPath(escaped string) ([]string, bool) {
	rest, ok := strings.CutPrefix(escaped, Prefix+"/")
	if !ok {
		return nil, false
	}
	rest = strings.TrimSuffix(rest, "/")
	if rest == "" {
		return nil, false
	}
	parts := strings.Split(rest, "/")
	for i, p := range parts {
		u, err := url.PathUnescape(p)
		if err != nil || u == "" || strings.ContainsAny(u, "\x00") {
			return nil, false
		}
		parts[i] = u
	}
	return parts, true
}

// me describes the caller's token.
func me(cl *core.Caller) map[string]any {
	perms := make([]string, 0, len(cl.Perms))
	for p := range cl.Perms {
		perms = append(perms, p)
	}
	sort.Strings(perms)
	return map[string]any{
		"token":       map[string]any{"id": cl.Token.ID, "label": cl.Token.Label, "expires_at": cl.Token.ExpiresAt},
		"team":        cl.Team(),
		"permissions": perms,
	}
}

func (e *apiError) envelope() map[string]any {
	return map[string]any{"error": map[string]any{"code": e.code, "message": e.message}}
}

func (s *Server) fail(w http.ResponseWriter, e *apiError) {
	s.write(w, e.status, s.encode(e.envelope()))
}

func (s *Server) ok(w http.ResponseWriter, status int, v any) {
	s.write(w, status, s.encode(v))
}

func (s *Server) encode(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		s.opt.Log.Printf("error: rest: encoding: %v", err)
		return []byte(`{"error":{"code":"internal","message":"Something went wrong"}}`)
	}
	return b
}

func (s *Server) write(w http.ResponseWriter, status int, b []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	w.Write(b)
}
