package rest

import (
	"net/http"
	"sort"
	"strings"

	"github.com/lebmatter/invigil/internal/core"
)

// OpenAPI describes the API as an OpenAPI 3.1 document, built from the
// same argument structs that check the calls.
func (s *Server) OpenAPI() map[string]any {
	errRef := map[string]any{"$ref": "#/components/responses/Error"}
	paths := map[string]any{}
	for _, rt := range s.routes {
		o := rt.op
		schema := o.Schema()
		props, _ := schema["properties"].(map[string]any)
		required := map[string]bool{}
		if req, ok := schema["required"].([]string); ok {
			for _, r := range req {
				required[r] = true
			}
		}
		inPath := map[string]bool{}
		params := []any{}
		for _, seg := range rt.segs {
			if isParam(seg) {
				name := seg[1 : len(seg)-1]
				inPath[name] = true
				params = append(params, map[string]any{"name": name, "in": "path", "required": true, "schema": props[name]})
			}
		}
		op := map[string]any{
			"operationId": o.Name,
			"summary":     o.Title,
			"description": o.Description + "\n\nNeeds `" + o.Perm + "`.",
			"tags":        []string{tagOf(o.Perm)},
			"responses": map[string]any{
				statusOf(o.Method, o.Idempotent): map[string]any{
					"description": "Done",
					"content":     map[string]any{"application/json": map[string]any{"schema": map[string]any{"type": "object"}}},
				},
				"400": errRef, "401": errRef, "403": errRef, "404": errRef, "429": errRef,
			},
		}
		rest := map[string]any{}
		var restReq []string
		names := make([]string, 0, len(props))
		for n := range props {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if inPath[n] {
				continue
			}
			if o.Method == http.MethodGet {
				params = append(params, map[string]any{"name": n, "in": "query", "required": required[n], "schema": props[n]})
				continue
			}
			rest[n] = props[n]
			if required[n] {
				restReq = append(restReq, n)
			}
		}
		if o.Method != http.MethodGet && len(rest) > 0 {
			body := map[string]any{"type": "object", "properties": rest, "additionalProperties": false}
			if len(restReq) > 0 {
				body["required"] = restReq
			}
			op["requestBody"] = map[string]any{
				"required": len(restReq) > 0,
				"content":  map[string]any{"application/json": map[string]any{"schema": body}},
			}
			op["parameters"] = append(params, map[string]any{
				"name": "Idempotency-Key", "in": "header", "required": false,
				"description": "Send the same key again to get the first answer instead of doing it twice (kept a day)",
				"schema":      map[string]any{"type": "string", "maxLength": 100, "pattern": idempotencyKey.String()},
			})
		} else if len(params) > 0 {
			op["parameters"] = params
		}
		item, _ := paths[o.Path].(map[string]any)
		if item == nil {
			item = map[string]any{}
			paths[o.Path] = item
		}
		item[strings.ToLower(o.Method)] = op
	}
	paths["/me"] = map[string]any{"get": map[string]any{
		"operationId": "me", "summary": "This token", "tags": []string{"token"},
		"description": "The token's team, the permissions it holds now and when it expires.",
		"responses":   map[string]any{"200": map[string]any{"description": "Done"}, "401": errRef},
	}}
	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "Invigil API",
			"version": s.opt.Version,
			"description": "For integrations such as an ERP or an LMS. Every call works inside the team its token was " +
				"made for, with the permissions it holds. Nothing can be deleted through the API.",
		},
		"servers":  []any{map[string]any{"url": s.opt.RootURL + Prefix}},
		"security": []any{map[string]any{"teamToken": []string{}}},
		"paths":    paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{"teamToken": map[string]any{"type": "http", "scheme": "bearer", "description": "A team token, inv_tok_..."}},
			"responses": map[string]any{"Error": map[string]any{
				"description": "An error",
				"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{
					"type": "object",
					"properties": map[string]any{"error": map[string]any{
						"type":       "object",
						"properties": map[string]any{"code": map[string]any{"type": "string"}, "message": map[string]any{"type": "string"}},
					}},
				}}},
			}},
		},
	}
}

func tagOf(perm string) string {
	if perm == core.PermCandidatesCreate {
		return "users"
	}
	return strings.Split(perm, ":")[0]
}

func statusOf(method string, idempotent bool) string {
	if method == http.MethodPost && !idempotent {
		return "201"
	}
	return "200"
}
