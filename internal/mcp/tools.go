package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"

	"github.com/lebmatter/invigil/internal/core"
)

// Tool is one MCP tool.
type Tool struct {
	Name        string
	Title       string
	Description string
	// Perm is the permission a call needs.
	Perm string
	// ReadOnly tools change nothing; Idempotent ones may be repeated.
	// None is destructive: nothing is deleted over MCP.
	ReadOnly   bool
	Idempotent bool
	schema     map[string]any
	// run decodes and checks the arguments and runs the tool. target is
	// what the call was about, for the audit log.
	run func(x *Ctx, args json.RawMessage) (out any, target string, err error)
}

// Schema is the tool's input schema.
func (t *Tool) Schema() map[string]any { return t.schema }

func (t *Tool) describe() map[string]any {
	return map[string]any{
		"name":        t.Name,
		"title":       t.Title,
		"description": t.Description,
		"inputSchema": t.schema,
		"annotations": map[string]any{
			"title":           t.Title,
			"readOnlyHint":    t.ReadOnly,
			"destructiveHint": false,
			"idempotentHint":  t.ReadOnly || t.Idempotent,
			"openWorldHint":   false,
		},
	}
}

// argError is a call whose arguments are wrong.
type argError struct{ msg string }

func (e argError) Error() string { return e.msg }

// Targeter is an argument struct that names what a call is about.
type Targeter interface{ target() string }

type kind int

const (
	read kind = iota
	write
	idempotent
)

// tool builds a Tool from its argument struct In.
func tool[In any](name, title, perm string, k kind, desc string, run func(x *Ctx, in *In) (any, error)) *Tool {
	t := &Tool{
		Name: name, Title: title, Perm: perm, Description: desc,
		ReadOnly: k == read, Idempotent: k == idempotent,
		schema: schemaOf(reflect.TypeOf((*In)(nil)).Elem()),
	}
	t.run = func(x *Ctx, raw json.RawMessage) (any, string, error) {
		in := new(In)
		if err := decodeArgs(raw, in); err != nil {
			return nil, "", argError{err.Error()}
		}
		target := ""
		if tg, ok := any(in).(Targeter); ok {
			target = tg.target()
		}
		out, err := run(x, in)
		return out, target, err
	}
	return t
}

// none is the arguments of a tool that takes none.
type none struct{}

// allTools lists every tool, in the order they are listed to clients.
func allTools() []*Tool {
	var out []*Tool
	out = append(out, questionTools()...)
	out = append(out, examTools()...)
	out = append(out, scheduleTools()...)
	out = append(out, candidateTools()...)
	out = append(out, submissionTools()...)
	out = append(out, resultTools()...)
	out = append(out, evaluationTools()...)
	return out
}

// Ctx is what a tool runs with.
type Ctx struct {
	core   *core.Core
	caller *core.Caller
	// scope is the token's strict team scope.
	scope core.Scope
}

// team is the token's team.
func (x *Ctx) team() string { return x.caller.Team() }

// inTeam reports whether a row of team t is the token's.
func (x *Ctx) inTeam(t *string) bool { return t != nil && *t == x.team() }

// person returns how a candidate is shown: their email and name, or
// without pii:read a pseudonym that is the same for the same candidate
// throughout this token's life, and no name.
func (x *Ctx) person(email, name string) (string, string) {
	if x.caller.Can(core.PermPIIRead) {
		return email, name
	}
	if email == "" {
		return "", ""
	}
	h := sha256.Sum256([]byte(x.caller.Token.ID + "\x00" + strings.ToLower(email)))
	return "cand-" + hex.EncodeToString(h[:5]), ""
}

// masked reports whether candidates are shown by pseudonym.
func (x *Ctx) masked() bool { return !x.caller.Can(core.PermPIIRead) }

// limit returns n within [1, max], or def when n is 0.
func limit(n, def, max int) int {
	if n <= 0 {
		return def
	}
	return min(n, max)
}
