package ops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Tool arguments are Go structs. One struct gives both the JSON Schema a
// client is shown and the checks a call is held to, so the two cannot
// drift apart. Field tags:
//
//	json:"name"       the argument's name
//	desc:"..."        what it is, for the agent
//	req:"1"           must be given (a string must not be blank)
//	max:"N" min:"N"   length of a string (in characters) or a list, or
//	                  the range of a number
//	itemmax:"N"       length of each string of a list of strings
//	enum:"a|b"        the values a string may take
//	pattern:"re"      a regular expression a string must match
//
// Every string has a length cap: defaultMaxLen unless max says otherwise.
// Unknown arguments are refused, at every depth.

const defaultMaxLen = 200

// idPattern is the shape of the identifiers tools take: no control
// characters, at most 140 characters.
const idPattern = `^[^\x00-\x1f\x7f]{1,140}$`

type rule struct {
	name    string
	desc    string
	req     bool
	min     *float64
	max     *float64
	itemMax int
	enum    []string
	pattern *regexp.Regexp
}

func fieldRule(f reflect.StructField) rule {
	r := rule{name: strings.Split(f.Tag.Get("json"), ",")[0], desc: f.Tag.Get("desc"), req: f.Tag.Get("req") == "1"}
	num := func(tag string) *float64 {
		v := f.Tag.Get(tag)
		if v == "" {
			return nil
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			panic(fmt.Sprintf("ops: field %s: bad %s %q", f.Name, tag, v))
		}
		return &n
	}
	r.min, r.max = num("min"), num("max")
	if v := f.Tag.Get("itemmax"); v != "" {
		r.itemMax, _ = strconv.Atoi(v)
	}
	if v := f.Tag.Get("enum"); v != "" {
		r.enum = strings.Split(v, "|")
	}
	if v := f.Tag.Get("pattern"); v != "" {
		r.pattern = regexp.MustCompile(v)
	}
	return r
}

// schemaOf returns the JSON Schema of an argument struct. It panics on a
// field type it does not know: tools are fixed at start-up, and the tests
// build every one.
func schemaOf(t reflect.Type) map[string]any {
	if t.Kind() != reflect.Struct {
		panic("ops: arguments must be a struct, not " + t.String())
	}
	props := map[string]any{}
	required := []string{}
	for _, f := range fields(t) {
		r := fieldRule(f)
		if r.name == "" || r.name == "-" {
			panic("ops: field " + f.Name + " of " + t.String() + " has no json name")
		}
		p := typeSchema(f.Type, r)
		if r.desc != "" {
			p["description"] = r.desc
		}
		props[r.name] = p
		if r.req {
			required = append(required, r.name)
		}
	}
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// fields lists a struct's argument fields, those of embedded structs
// included in their place, as encoding/json reads them.
func fields(t reflect.Type) []reflect.StructField {
	var out []reflect.StructField
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && f.Type.Kind() == reflect.Struct {
			for _, g := range fields(f.Type) {
				g.Index = append([]int{i}, g.Index...)
				out = append(out, g)
			}
			continue
		}
		out = append(out, f)
	}
	return out
}

func typeSchema(t reflect.Type, r rule) map[string]any {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		s := map[string]any{"type": "string", "maxLength": maxLen(r)}
		if r.min != nil {
			s["minLength"] = int(*r.min)
		}
		if len(r.enum) > 0 {
			s["enum"] = r.enum
		}
		if r.pattern != nil {
			s["pattern"] = r.pattern.String()
		}
		return s
	case reflect.Int, reflect.Int64:
		return bounds(map[string]any{"type": "integer"}, r)
	case reflect.Float64:
		return bounds(map[string]any{"type": "number"}, r)
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Slice:
		s := map[string]any{"type": "array"}
		if r.max == nil {
			panic("ops: list " + r.name + " has no max")
		}
		s["maxItems"] = int(*r.max)
		if r.min != nil {
			s["minItems"] = int(*r.min)
		}
		el := t.Elem()
		if el.Kind() == reflect.String {
			item := rule{max: nil}
			if r.itemMax > 0 {
				n := float64(r.itemMax)
				item.max = &n
			}
			s["items"] = typeSchema(el, item)
		} else {
			s["items"] = schemaOf(el)
		}
		return s
	case reflect.Struct:
		return schemaOf(t)
	}
	panic("ops: unsupported argument type " + t.String())
}

func bounds(s map[string]any, r rule) map[string]any {
	if r.min != nil {
		s["minimum"] = *r.min
	}
	if r.max != nil {
		s["maximum"] = *r.max
	}
	return s
}

func maxLen(r rule) int {
	if r.max != nil {
		return int(*r.max)
	}
	return defaultMaxLen
}

// decodeArgs reads a call's arguments into v (a pointer to an argument
// struct) and checks them against its rules.
func decodeArgs(raw json.RawMessage, v any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		raw = []byte("{}")
	}
	if raw[0] != '{' {
		return fmt.Errorf("arguments must be an object")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid arguments: %s", cleanJSONError(err))
	}
	if dec.More() {
		return fmt.Errorf("invalid arguments: trailing data")
	}
	return check(reflect.ValueOf(v).Elem(), "")
}

// cleanJSONError words a decoding error for the agent.
func cleanJSONError(err error) string {
	msg := err.Error()
	msg = strings.TrimPrefix(msg, "json: ")
	return msg
}

func check(v reflect.Value, path string) error {
	for _, f := range fields(v.Type()) {
		r := fieldRule(f)
		if err := checkValue(v.FieldByIndex(f.Index), r, path+r.name); err != nil {
			return err
		}
	}
	return nil
}

func checkValue(fv reflect.Value, r rule, name string) error {
	if fv.Kind() == reflect.Pointer {
		if fv.IsNil() {
			if r.req {
				return fmt.Errorf("%s is required", name)
			}
			return nil
		}
		fv = fv.Elem()
	}
	switch fv.Kind() {
	case reflect.String:
		s := fv.String()
		if r.req && strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s is required", name)
		}
		n := utf8.RuneCountInString(s)
		if n > maxLen(r) {
			return fmt.Errorf("%s is longer than %d characters", name, maxLen(r))
		}
		if r.min != nil && n < int(*r.min) {
			return fmt.Errorf("%s is shorter than %d characters", name, int(*r.min))
		}
		if !utf8.ValidString(s) {
			return fmt.Errorf("%s is not valid text", name)
		}
		if len(r.enum) > 0 && s != "" {
			ok := false
			for _, e := range r.enum {
				ok = ok || e == s
			}
			if !ok {
				return fmt.Errorf("%s must be one of: %s", name, strings.Join(r.enum, ", "))
			}
		}
		if r.pattern != nil && s != "" && !r.pattern.MatchString(s) {
			return fmt.Errorf("%s is not in the expected form", name)
		}
	case reflect.Int, reflect.Int64:
		return checkRange(float64(fv.Int()), r, name)
	case reflect.Float64:
		return checkRange(fv.Float(), r, name)
	case reflect.Slice:
		n := fv.Len()
		if r.max != nil && n > int(*r.max) {
			return fmt.Errorf("%s has more than %d items", name, int(*r.max))
		}
		if (r.min != nil && n < int(*r.min)) || (r.req && n == 0) {
			return fmt.Errorf("%s needs at least %d item(s)", name, max(1, intOr(r.min)))
		}
		for i := 0; i < n; i++ {
			el := fv.Index(i)
			item := fmt.Sprintf("%s[%d]", name, i)
			if el.Kind() == reflect.String {
				ir := rule{}
				if r.itemMax > 0 {
					m := float64(r.itemMax)
					ir.max = &m
				}
				if err := checkValue(el, ir, item); err != nil {
					return err
				}
				continue
			}
			if err := check(el, item+"."); err != nil {
				return err
			}
		}
	case reflect.Struct:
		return check(fv, name+".")
	}
	return nil
}

func intOr(f *float64) int {
	if f == nil {
		return 0
	}
	return int(*f)
}

func checkRange(n float64, r rule, name string) error {
	if r.min != nil && n < *r.min {
		return fmt.Errorf("%s must be at least %v", name, *r.min)
	}
	if r.max != nil && n > *r.max {
		return fmt.Errorf("%s must be at most %v", name, *r.max)
	}
	return nil
}
