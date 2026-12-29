package openapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"

	auraapimcp "github.com/crushthenet/aura-api-mcp"
	"github.com/crushthenet/aura-core/webkit"
	"github.com/google/jsonschema-go/jsonschema"
)

var pathParamRe = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)

// Generate builds an OpenAPI 3.1.0 document from all ExposeREST actions registered on api.
func Generate(api *auraapimcp.API) map[string]any {
	cfg := api.Config()
	paths := map[string]map[string]any{}

	for _, act := range api.Actions() {
		if !act.ExposeREST || act.Method == "" || act.Path == "" {
			continue
		}
		if paths[act.Path] == nil {
			paths[act.Path] = map[string]any{}
		}

		op := map[string]any{
			"operationId": act.Name,
			"summary":     act.Description,
			"responses":   buildResponses(act.OutputSchema, api.HasAuth()),
		}

		pathParamSet := map[string]bool{}
		var params []map[string]any
		for _, m := range pathParamRe.FindAllStringSubmatch(act.Path, -1) {
			if len(m) == 2 {
				pname := m[1]
				pathParamSet[pname] = true
				params = append(params, map[string]any{
					"name":     pname,
					"in":       "path",
					"required": true,
					"schema":   propertySchemaOrString(act.InputSchema, pname),
				})
			}
		}

		methodUpper := strings.ToUpper(act.Method)
		switch methodUpper {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
			if act.InputSchema != nil {
				op["requestBody"] = map[string]any{
					"required": true,
					"content": map[string]any{
						"application/json": map[string]any{
							"schema": schemaToMap(act.InputSchema),
						},
					},
				}
			}
		default:
			// GET / DELETE: expose non-path properties as query parameters.
			if act.InputSchema != nil && len(act.InputSchema.Properties) > 0 {
				reqSet := map[string]bool{}
				for _, r := range act.InputSchema.Required {
					reqSet[r] = true
				}
				keys := make([]string, 0, len(act.InputSchema.Properties))
				for k := range act.InputSchema.Properties {
					if !pathParamSet[k] {
						keys = append(keys, k)
					}
				}
				sort.Strings(keys)
				for _, k := range keys {
					prop := act.InputSchema.Properties[k]
					p := map[string]any{
						"name":     k,
						"in":       "query",
						"required": reqSet[k],
						"schema":   schemaToMap(prop),
					}
					if prop != nil && prop.Description != "" {
						p["description"] = prop.Description
					}
					params = append(params, p)
				}
			}
		}

		if len(params) > 0 {
			op["parameters"] = params
		}
		if len(act.Scopes) > 0 {
			op["x-scopes"] = act.Scopes
		}

		paths[act.Path][strings.ToLower(methodUpper)] = op
	}

	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       cfg.Name,
			"version":     cfg.Version,
			"description": cfg.Description,
		},
		"paths": paths,
	}

	if api.HasAuth() {
		doc["components"] = map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]any{
					"type":   "http",
					"scheme": "bearer",
				},
			},
		}
		doc["security"] = []map[string]any{
			{"bearerAuth": []string{}},
		}
	}

	return doc
}

// Handler returns an http.HandlerFunc serving the generated OpenAPI 3.1 JSON spec.
func Handler(api *auraapimcp.API) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_ = webkit.WriteJSON(w, http.StatusOK, Generate(api))
	}
}

// Mount attaches GET /api/openapi.json onto mux.
func Mount(mux *http.ServeMux, api *auraapimcp.API) {
	mux.HandleFunc("GET /api/openapi.json", Handler(api))
}

func buildResponses(out *jsonschema.Schema, hasAuth bool) map[string]any {
	okResp := map[string]any{"description": "Success"}
	if out != nil {
		okResp["content"] = map[string]any{
			"application/json": map[string]any{
				"schema": schemaToMap(out),
			},
		}
	}
	resps := map[string]any{
		"200": okResp,
		"400": map[string]any{"description": "Bad Request"},
		"422": map[string]any{"description": "Validation Error"},
		"500": map[string]any{"description": "Internal Server Error"},
	}
	if hasAuth {
		resps["401"] = map[string]any{"description": "Unauthorized"}
	}
	return resps
}

func propertySchemaOrString(s *jsonschema.Schema, name string) map[string]any {
	if s != nil && s.Properties != nil {
		if prop, ok := s.Properties[name]; ok && prop != nil {
			return schemaToMap(prop)
		}
	}
	return map[string]any{"type": "string"}
}

func schemaToMap(s *jsonschema.Schema) map[string]any {
	if s == nil {
		return map[string]any{"type": "object"}
	}
	b, err := json.Marshal(s)
	if err != nil {
		return map[string]any{"type": "object"}
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return map[string]any{"type": "object"}
	}
	return out
}
