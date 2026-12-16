package core

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// The page scripts were written against an API that accepted loosely typed
// values: numbers as strings, booleans as 0/1, objects as JSON strings.
// These types accept those shapes so the scripts work unchanged.

// FlexInt decodes a JSON number, a numeric string, a boolean or null.
type FlexInt int

// UnmarshalJSON implements json.Unmarshaler.
func (f *FlexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	switch s {
	case "", "null", "false":
		*f = 0
		return nil
	case "true":
		*f = 1
		return nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return Invalid("Expected a number, got %s", string(b))
	}
	*f = FlexInt(int(n))
	return nil
}

// FlexFloat decodes a JSON number, a numeric string or null.
type FlexFloat float64

// UnmarshalJSON implements json.Unmarshaler.
func (f *FlexFloat) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return Invalid("Expected a number, got %s", string(b))
	}
	*f = FlexFloat(n)
	return nil
}

// FlexBool decodes true/false, 0/1, "0"/"1", "true"/"false" or null.
type FlexBool bool

// UnmarshalJSON implements json.Unmarshaler.
func (f *FlexBool) UnmarshalJSON(b []byte) error {
	s := strings.ToLower(strings.Trim(strings.TrimSpace(string(b)), `"`))
	switch s {
	case "", "null", "false", "0", "no", "off":
		*f = false
	case "true", "1", "yes", "on":
		*f = true
	default:
		return Invalid("Expected true or false, got %s", string(b))
	}
	return nil
}

// DecodeArg decodes an API argument into v. The argument may be the JSON
// value itself or a JSON string that contains the encoded value (the page
// scripts send both, e.g. `data: {...}` and `data: JSON.stringify({...})`).
func DecodeArg(raw json.RawMessage, v any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return Invalid("Missing request data")
	}
	if raw[0] == '"' {
		var inner string
		if err := json.Unmarshal(raw, &inner); err != nil {
			return Invalid("Invalid request data")
		}
		raw = []byte(inner)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		var ce *Error
		if asCoreError(err, &ce) {
			return ce
		}
		return Invalid("Invalid request data")
	}
	return nil
}

func asCoreError(err error, target **Error) bool {
	for err != nil {
		if e, ok := err.(*Error); ok {
			*target = e
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}
