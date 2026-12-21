// Package mcp serves Invigil to AI agents over the Model Context Protocol.
//
// It is a stateless server on the Streamable HTTP transport: every request
// is one JSON-RPC message POSTed to /mcp and answered with one JSON body,
// with no sessions and no event streams. That is all a tools-only server
// needs, so it is written here on the standard library.
//
// Every request carries a personal API token (Authorization: Bearer
// inv_pat_...). core.AuthenticateToken checks it afresh each time and says
// what its caller may do; a tool runs in core.TeamScope, the token's one
// team. Every tool call is recorded in the audit log.
package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/ops"
	"github.com/lebmatter/invigil/models"
)

// ProtocolVersions are the MCP revisions served, newest first.
var ProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

const (
	// maxResult caps a tool's answer; a larger one asks the agent to
	// narrow its question.
	maxResult = 256 << 10
	// auditChannel marks the audit entries of MCP calls.
	auditChannel = "mcp"
)

// Options configure a Server.
type Options struct {
	// RootURL is the site's public address; a request that names another
	// Origin is refused (a browser page elsewhere cannot use the token).
	RootURL string
	// MaxBodySize caps a request, in bytes.
	MaxBodySize int64
	// RatePerMinute caps the requests of one token.
	RatePerMinute int
	// Version is reported to clients.
	Version string
	Log     *log.Logger
}

// Server answers MCP requests.
type Server struct {
	core   *core.Core
	opt    Options
	origin string
	tools  []*ops.Op
	byName map[string]*ops.Op
}

// New returns a Server with every tool.
func New(co *core.Core, opt Options) *Server {
	if opt.MaxBodySize <= 0 {
		opt.MaxBodySize = 1 << 20
	}
	if opt.RatePerMinute <= 0 {
		opt.RatePerMinute = 120
	}
	if opt.Version == "" {
		opt.Version = "dev"
	}
	if opt.Log == nil {
		opt.Log = log.New(io.Discard, "", 0)
	}
	s := &Server{core: co, opt: opt, byName: map[string]*ops.Op{}}
	if u, err := url.Parse(opt.RootURL); err == nil && u.Host != "" {
		s.origin = u.Scheme + "://" + u.Host
	}
	for _, t := range ops.All() {
		if !t.MCP {
			continue
		}
		s.byName[t.Name] = t
		s.tools = append(s.tools, t)
	}
	return s
}

// Tools returns every tool, for documentation and tests.
func (s *Server) Tools() []*ops.Op { return s.tools }

// JSON-RPC.

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeNoMethod       = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
)

// Serve answers one HTTP request to /mcp. ip is the client's address as
// the web layer worked it out (behind trusted proxies).
func (s *Server) Serve(w http.ResponseWriter, r *http.Request, ip string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		// No server-to-client stream and no sessions to end.
		w.Header().Set("Allow", http.MethodPost)
		httpError(w, http.StatusMethodNotAllowed, "Only POST is supported")
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != s.origin {
		httpError(w, http.StatusForbidden, "Requests from other sites are refused")
		return
	}

	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(raw) == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="invigil"`)
		httpError(w, http.StatusUnauthorized, "An API token is required (Authorization: Bearer inv_pat_...)")
		return
	}
	caller, err := s.core.AuthenticateToken(strings.TrimSpace(raw), core.ChannelMCP, ip)
	if err != nil {
		code := core.ErrCode(err)
		if code >= 500 {
			s.opt.Log.Printf("error: mcp: authenticating: %v", err)
			httpError(w, http.StatusInternalServerError, "Something went wrong")
			return
		}
		if code == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Bearer realm="invigil", error="invalid_token"`)
		}
		httpError(w, code, err.Error())
		return
	}
	if !s.core.Limiter().Allow("mcp:"+caller.Token.ID, s.opt.RatePerMinute, time.Minute) {
		w.Header().Set("Retry-After", "60")
		httpError(w, http.StatusTooManyRequests, "Too many requests. Wait a minute and try again")
		return
	}

	if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !supported(v) {
		httpError(w, http.StatusBadRequest, "Unsupported MCP protocol version "+v)
		return
	}
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		httpError(w, http.StatusUnsupportedMediaType, "Send application/json")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.opt.MaxBodySize))
	if err != nil {
		httpError(w, http.StatusRequestEntityTooLarge, "The request is too large")
		return
	}
	body = bytes.TrimSpace(body)
	if len(body) > 0 && body[0] == '[' {
		writeJSON(w, http.StatusOK, response{JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &rpcError{codeInvalidRequest, "Batches are not supported; send one message at a time"}})
		return
	}
	var req request
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusOK, response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{codeParse, "Invalid JSON"}})
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		writeJSON(w, http.StatusOK, response{JSONRPC: "2.0", ID: idOrNull(req.ID), Error: &rpcError{codeInvalidRequest, "Not a JSON-RPC 2.0 request"}})
		return
	}
	// A notification (no id) or a reply from the client: nothing to answer.
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	res := response{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		res.Result = s.initialize(req.Params)
	case "ping":
		res.Result = map[string]any{}
	case "tools/list":
		res.Result = map[string]any{"tools": s.listTools(caller)}
	case "tools/call":
		result, rerr := s.callTool(caller, ip, req.Params)
		res.Result, res.Error = result, rerr
	default:
		res.Error = &rpcError{codeNoMethod, "Unknown method " + req.Method}
	}
	if res.Error == nil && res.Result == nil {
		res.Result = map[string]any{}
	}
	writeJSON(w, http.StatusOK, res)
}

func supported(v string) bool {
	for _, p := range ProtocolVersions {
		if p == v {
			return true
		}
	}
	return false
}

func idOrNull(id json.RawMessage) json.RawMessage {
	if len(id) == 0 {
		return json.RawMessage("null")
	}
	return id
}

func (s *Server) initialize(params json.RawMessage) any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	v := ProtocolVersions[0]
	if supported(p.ProtocolVersion) {
		v = p.ProtocolVersion
	}
	return map[string]any{
		"protocolVersion": v,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": "invigil", "title": "Invigil", "version": s.opt.Version},
		"instructions": "Invigil runs online exams. This token works inside one exam team only: its question " +
			"categories and questions, its exams, their schedules, candidates and results. Nothing can be " +
			"deleted through it. Identifiers are names: a category's id is its title, an exam's id is its slug " +
			"(see list_exams), a schedule's id is its name. Candidates' names and emails may be masked.",
	}
}

// listTools lists the tools the caller may call now.
func (s *Server) listTools(cl *core.Caller) []map[string]any {
	out := []map[string]any{}
	for _, t := range s.tools {
		if cl.Can(t.Perm) {
			out = append(out, describe(t))
		}
	}
	return out
}

// callTool runs a tool. Errors the agent can act on (bad arguments, not
// allowed, not found) are tool results with isError, as MCP asks; only an
// unknown tool is a protocol error.
func (s *Server) callTool(cl *core.Caller, ip string, params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
		return nil, &rpcError{codeInvalidParams, "tools/call needs a tool name"}
	}
	t := s.byName[p.Name]
	// What the call changes is recorded by core as the token's, with the
	// same request id as this call's own row.
	rid := core.NewRequestID()
	co := s.core.As(core.Actor{UserID: cl.UserID(), TokenID: cl.Token.ID, Team: cl.Team(), Channel: auditChannel,
		IP: ip, RequestID: rid})
	audit := func(outcome, target string) {
		// A change that went through is its own row, with what changed.
		if outcome == models.AuditOK && t != nil && !t.ReadOnly {
			return
		}
		err := s.core.Audit(core.AuditInput{
			UserID: cl.UserID(), TokenID: cl.Token.ID, Team: cl.Team(), Channel: auditChannel,
			Action: p.Name, Target: target, Outcome: outcome, IP: ip, RequestID: rid,
		})
		if err != nil {
			s.opt.Log.Printf("error: mcp: audit %s: %v", p.Name, err)
		}
	}
	if t == nil || len(p.Name) > 64 {
		audit(models.AuditDenied, "")
		return nil, &rpcError{codeInvalidParams, "Unknown tool " + truncate(p.Name, 64)}
	}
	if !cl.Can(t.Perm) {
		audit(models.AuditDenied, "")
		return toolError(fmt.Sprintf("This token does not hold %s, which %s needs", t.Perm, t.Name)), nil
	}
	out, target, err := t.Run(ops.NewCtx(co, cl), p.Arguments)
	if err != nil {
		var ae ops.ArgError
		switch {
		case errors.As(err, &ae):
			audit(models.AuditDenied, target)
			return toolError(ae.Error()), nil
		case core.ErrCode(err) < 500:
			outcome := models.AuditError
			if c := core.ErrCode(err); c == http.StatusForbidden || c == http.StatusUnauthorized {
				outcome = models.AuditDenied
			}
			audit(outcome, target)
			return toolError(err.Error()), nil
		}
		s.opt.Log.Printf("error: mcp: %s: %v", t.Name, err)
		audit(models.AuditError, target)
		return toolError("Something went wrong. Please try again"), nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		s.opt.Log.Printf("error: mcp: %s: encoding: %v", t.Name, err)
		audit(models.AuditError, target)
		return nil, &rpcError{codeInternal, "Something went wrong"}
	}
	if len(b) > maxResult {
		audit(models.AuditError, target)
		return toolError("The answer is too large. Narrow the request (a search, one category or one schedule)"), nil
	}
	audit(models.AuditOK, target)
	return map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}, "isError": false}, nil
}

// describe is a tool as tools/list shows it.
func describe(t *ops.Op) map[string]any {
	return map[string]any{
		"name":        t.Name,
		"title":       t.Title,
		"description": t.Description,
		"inputSchema": t.Schema(),
		"annotations": map[string]any{
			"title":           t.Title,
			"readOnlyHint":    t.ReadOnly,
			"destructiveHint": false,
			"idempotentHint":  t.ReadOnly || t.Idempotent,
			"openWorldHint":   false,
		},
	}
}

func toolError(msg string) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": msg}}, "isError": true}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func httpError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		code, b = http.StatusInternalServerError, []byte(`{"error":"Something went wrong"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(code)
	w.Write(b)
}
