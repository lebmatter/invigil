package ops

import (
	"bytes"
	"encoding/json"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// RequestArgs builds an operation's arguments from a REST request: the
// path's parameters, the query string and the JSON body (an object, or
// nothing). A name may come from one of them only. Query values are read
// as the type of their argument; an argument that is a list or an object
// comes in the body only. Unknown query parameters are refused here, and
// unknown body fields by the argument struct, so a mistyped name is never
// ignored.
func (o *Op) RequestArgs(path map[string]string, query url.Values, body []byte) (json.RawMessage, error) {
	args := map[string]json.RawMessage{}
	if b := bytes.TrimSpace(body); len(b) > 0 {
		if b[0] != '{' {
			return nil, ArgError{"The body must be a JSON object"}
		}
		if err := json.Unmarshal(b, &args); err != nil {
			return nil, ArgError{"The body is not valid JSON"}
		}
	}
	kinds := map[string]reflect.Type{}
	for _, f := range fields(o.args) {
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name != "" && name != "-" {
			kinds[name] = f.Type
		}
	}
	set := func(name, value, where string) error {
		if _, dup := args[name]; dup {
			return ArgError{name + " is given more than once"}
		}
		t, ok := kinds[name]
		if !ok {
			return ArgError{"Unknown " + where + " parameter " + strconv.Quote(truncate(name, 64))}
		}
		raw, err := queryValue(t, value)
		if err != nil {
			return ArgError{name + ": " + err.Error()}
		}
		args[name] = raw
		return nil
	}
	names := make([]string, 0, len(path))
	for n := range path {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := set(n, path[n], "path"); err != nil {
			return nil, err
		}
	}
	keys := make([]string, 0, len(query))
	for k := range query {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if len(query[k]) != 1 {
			return nil, ArgError{k + " is given more than once"}
		}
		if err := set(k, query[k][0], "query"); err != nil {
			return nil, err
		}
	}
	return json.Marshal(args)
}

// queryValue reads a path or query value as JSON of type t.
func queryValue(t reflect.Type, v string) (json.RawMessage, error) {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return json.Marshal(v)
	case reflect.Int, reflect.Int64:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, ArgError{"must be a whole number"}
		}
		return json.Marshal(n)
	case reflect.Float64:
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, ArgError{"must be a number"}
		}
		return json.Marshal(n)
	case reflect.Bool:
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, ArgError{"must be true or false"}
		}
		return json.Marshal(b)
	}
	return nil, ArgError{"goes in the body"}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
