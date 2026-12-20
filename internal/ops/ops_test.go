package ops_test

import (
	"regexp"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/ops"
)

var pathParam = regexp.MustCompile(`\{([a-z_]+)\}`)

// Every operation is on MCP, on the REST API, or both; a route's path
// parameters are arguments of its struct; and the API reaches only what
// its channel offers.
func TestOperations(t *testing.T) {
	for _, o := range ops.All() {
		if !o.MCP && o.Path == "" {
			t.Errorf("%s is on neither MCP nor the API", o.Name)
		}
		if o.Path == "" {
			continue
		}
		switch o.Method {
		case "GET":
			if !o.ReadOnly {
				t.Errorf("%s: GET but it writes", o.Name)
			}
		case "POST", "PATCH", "PUT":
			if o.ReadOnly {
				t.Errorf("%s: %s but read-only", o.Name, o.Method)
			}
		default:
			t.Errorf("%s: method %s", o.Name, o.Method)
		}
		props, _ := o.Schema()["properties"].(map[string]any)
		for _, m := range pathParam.FindAllStringSubmatch(o.Path, -1) {
			if props[m[1]] == nil {
				t.Errorf("%s: path parameter %s is not an argument", o.Name, m[1])
			}
		}
		ok := false
		for _, p := range core.ChannelPermissions(core.ChannelAPI) {
			ok = ok || p.Name == o.Perm
		}
		if !ok {
			t.Errorf("%s: on the API but %s is not offered there", o.Name, o.Perm)
		}
	}
}
