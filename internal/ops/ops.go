// Package ops holds the operations API tokens may call, shared by the MCP
// server (internal/mcp), where an operation is a tool, and the REST API
// (internal/rest), where it is a route. An operation has one argument
// struct, which is both its schema and its checks (see schema.go), one
// permission, and runs in the token's strict team scope.
package ops

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"

	"github.com/lebmatter/invigil/internal/core"
)

// Op is one operation.
type Op struct {
	// Name is the MCP tool's name, and the action in the audit log.
	Name        string
	Title       string
	Description string
	// Perm is the permission a call needs.
	Perm string
	// ReadOnly operations change nothing; Idempotent ones may be repeated.
	// None is destructive: nothing is deleted through a token.
	ReadOnly   bool
	Idempotent bool
	// MCP reports whether the operation is an MCP tool.
	MCP bool
	// Method and Path are the operation's REST route under /api/v1, such
	// as GET /schedules/{schedule}; empty when it has none. A {name} in the
	// path is the argument of that json name.
	Method, Path string
	args         reflect.Type
	schema       map[string]any
	run          func(x *Ctx, args json.RawMessage) (out any, target string, err error)
}

// Schema is the operation's input schema.
func (o *Op) Schema() map[string]any { return o.schema }

// Run decodes and checks the arguments and runs the operation. target is
// what the call was about, for the audit log. Wrong arguments are an
// ArgError.
func (o *Op) Run(x *Ctx, args json.RawMessage) (out any, target string, err error) {
	return o.run(x, args)
}

// rest gives the operation a REST route.
func (o *Op) rest(method, path string) *Op {
	o.Method, o.Path = method, path
	return o
}

// apiOnly takes the operation off MCP.
func (o *Op) apiOnly() *Op {
	o.MCP = false
	return o
}

// ArgError is a call whose arguments are wrong.
type ArgError struct{ Msg string }

func (e ArgError) Error() string { return e.Msg }

// Targeter is an argument struct that names what a call is about.
type Targeter interface{ target() string }

type kind int

const (
	read kind = iota
	write
	idempotent
)

// tool builds an MCP operation from its argument struct In.
func tool[In any](name, title, perm string, k kind, desc string, run func(x *Ctx, in *In) (any, error)) *Op {
	at := reflect.TypeOf((*In)(nil)).Elem()
	t := &Op{
		Name: name, Title: title, Perm: perm, Description: desc,
		ReadOnly: k == read, Idempotent: k == idempotent, MCP: true,
		args: at, schema: schemaOf(at),
	}
	t.run = func(x *Ctx, raw json.RawMessage) (any, string, error) {
		in := new(In)
		if err := decodeArgs(raw, in); err != nil {
			return nil, "", ArgError{err.Error()}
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

// All lists every operation, in the order they are listed to clients. It
// panics on an operation that needs an unknown permission or repeats a
// name or a route: operations are fixed at start-up, and the tests build
// every one.
func All() []*Op {
	var out []*Op
	out = append(out, questionTools()...)
	out = append(out, examTools()...)
	out = append(out, scheduleTools()...)
	out = append(out, candidateTools()...)
	out = append(out, submissionTools()...)
	out = append(out, resultTools()...)
	out = append(out, evaluationTools()...)
	out = append(out, apiOps()...)
	out = append(out, auditTools()...)
	names, routes := map[string]bool{}, map[string]bool{}
	for _, o := range out {
		if r, ok := restRoutes[o.Name]; ok {
			o.rest(r[0], r[1])
		}
		if !core.ValidPermission(o.Perm) {
			panic("ops: " + o.Name + " needs unknown permission " + o.Perm)
		}
		if names[o.Name] {
			panic("ops: " + o.Name + " is defined twice")
		}
		names[o.Name] = true
		if o.Path != "" {
			r := o.Method + " " + o.Path
			if routes[r] {
				panic("ops: route " + r + " is defined twice")
			}
			routes[r] = true
		}
	}
	for name := range restRoutes {
		if !names[name] {
			panic("ops: route for unknown operation " + name)
		}
	}
	return out
}

// NewCtx is what an operation called by cl runs with.
func NewCtx(co *core.Core, cl *core.Caller) *Ctx {
	return &Ctx{core: co, caller: cl, scope: cl.Scope()}
}

// Ctx is what an operation runs with.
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
