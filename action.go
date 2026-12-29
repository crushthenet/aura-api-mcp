package auraapimcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/crushthenet/aura-core/webkit"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// BoolPtr returns a pointer to v (convenience helper for Action.ExposeREST / ExposeMCP).
func BoolPtr(v bool) *bool { return &v }

// Action defines a single typed operation exposed over REST and/or MCP.
type Action[In, Out any] struct {
	Name        string // Unique snake_case tool & operation ID (e.g., "create_note")
	Description string // Shared between OpenAPI summary and MCP tool description
	Method      string // HTTP method ("GET", "POST", "PUT", "PATCH", "DELETE")
	Path        string // HTTP route (e.g., "/api/v1/notes" or "/api/v1/notes/{id}")

	// Exposure Controls (both default to true when nil)
	ExposeREST *bool
	ExposeMCP  *bool

	// MCP Tool Annotations
	ReadOnly    bool // Maps to ReadOnlyHint
	Destructive bool // Maps to DestructiveHint
	Idempotent  bool // Maps to IdempotentHint
	OpenWorld   bool // Maps to OpenWorldHint

	// Optional per-action auth scopes (documented in OpenAPI)
	Scopes []string

	Handler func(ctx context.Context, in In) (Out, error)
}

var pathParamRe = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)

// Register validates and registers a typed Action[In, Out] on api, deriving JSON Schemas
// once and wiring both the net/http REST handler and the MCP tool handler.
func Register[In, Out any](a *API, act Action[In, Out]) error {
	if a == nil {
		return errors.New("auraapimcp: api is nil")
	}
	name := strings.TrimSpace(act.Name)
	if name == "" {
		return errors.New("auraapimcp: Action.Name is required")
	}
	if act.Handler == nil {
		return fmt.Errorf("auraapimcp: Action %q requires a Handler", name)
	}

	exposeREST := act.ExposeREST == nil || *act.ExposeREST
	exposeMCP := act.ExposeMCP == nil || *act.ExposeMCP
	method := strings.ToUpper(strings.TrimSpace(act.Method))
	path := strings.TrimSpace(act.Path)

	if exposeREST {
		if method == "" || path == "" {
			return fmt.Errorf("auraapimcp: Action %q has ExposeREST enabled and requires Method and Path", name)
		}
		if !strings.HasPrefix(path, "/") {
			return fmt.Errorf("auraapimcp: Action %q Path must start with '/'", name)
		}
	}

	inSchema, err := jsonschema.For[In](nil)
	if err != nil {
		return fmt.Errorf("auraapimcp: infer input schema for %q: %w", name, err)
	}
	resolvedIn, err := inSchema.Resolve(nil)
	if err != nil {
		return fmt.Errorf("auraapimcp: resolve input schema for %q: %w", name, err)
	}

	outSchema, err := jsonschema.For[Out](nil)
	if err != nil {
		return fmt.Errorf("auraapimcp: infer output schema for %q: %w", name, err)
	}

	pathParams := extractPathParams(path)

	validateAndDecode := func(rawObj map[string]any) (In, error) {
		var zero In
		if err := resolvedIn.Validate(rawObj); err != nil {
			return zero, Unprocessable("input validation failed", err.Error())
		}
		b, err := json.Marshal(rawObj)
		if err != nil {
			return zero, BadRequest("INVALID_JSON", err.Error())
		}
		var typed In
		if err := json.Unmarshal(b, &typed); err != nil {
			return zero, BadRequest("INVALID_JSON", err.Error())
		}
		return typed, nil
	}

	var restHandler http.HandlerFunc
	if exposeREST {
		restHandler = func(w http.ResponseWriter, r *http.Request) {
			rawObj, err := decodeHTTPInput(w, r, method, pathParams, inSchema, a.cfg.MaxBodyBytes)
			if err != nil {
				status, env := mapError(err)
				_ = webkit.WriteJSON(w, status, env)
				return
			}
			in, err := validateAndDecode(rawObj)
			if err != nil {
				status, env := mapError(err)
				_ = webkit.WriteJSON(w, status, env)
				return
			}
			out, err := act.Handler(r.Context(), in)
			if err != nil {
				status, env := mapError(err)
				_ = webkit.WriteJSON(w, status, env)
				return
			}
			_ = webkit.WriteJSON(w, http.StatusOK, out)
		}
	}

	if exposeMCP {
		destructive := act.Destructive
		openWorld := act.OpenWorld
		tool := &mcp.Tool{
			Name:        name,
			Description: act.Description,
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint:    act.ReadOnly,
				DestructiveHint: &destructive,
				IdempotentHint:  act.Idempotent,
				OpenWorldHint:   &openWorld,
			},
		}
		mcp.AddTool[In, Out](a.mcpServer, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			out, err := act.Handler(ctx, in)
			if err != nil {
				var zero Out
				return nil, zero, err
			}
			return nil, out, nil
		})
	}

	directCall := func(ctx context.Context, rawJSON []byte) (any, error) {
		var rawObj map[string]any
		if err := json.Unmarshal(rawJSON, &rawObj); err != nil {
			return nil, BadRequest("INVALID_JSON", "input must be a JSON object")
		}
		if rawObj == nil {
			rawObj = map[string]any{}
		}
		in, err := validateAndDecode(rawObj)
		if err != nil {
			return nil, err
		}
		return act.Handler(ctx, in)
	}

	meta := &ActionMeta{
		Name:         name,
		Description:  act.Description,
		Method:       method,
		Path:         path,
		ExposeREST:   exposeREST,
		ExposeMCP:    exposeMCP,
		ReadOnly:     act.ReadOnly,
		Destructive:  act.Destructive,
		Idempotent:   act.Idempotent,
		OpenWorld:    act.OpenWorld,
		Scopes:       append([]string(nil), act.Scopes...),
		InputSchema:  inSchema,
		OutputSchema: outSchema,
		restHandler:  restHandler,
		directCall:   directCall,
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.byName[name]; exists {
		return fmt.Errorf("auraapimcp: duplicate action %q", name)
	}
	a.actions = append(a.actions, meta)
	a.byName[name] = meta
	return nil
}

func extractPathParams(path string) []string {
	matches := pathParamRe.FindAllStringSubmatch(path, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) == 2 {
			out = append(out, m[1])
		}
	}
	return out
}

func decodeHTTPInput(w http.ResponseWriter, r *http.Request, method string, pathParams []string, schema *jsonschema.Schema, maxBytes int64) (map[string]any, error) {
	rawObj := map[string]any{}

	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		if r.Body != nil {
			limited := http.MaxBytesReader(w, r.Body, maxBytes)
			bodyBytes, err := io.ReadAll(limited)
			if err != nil {
				return nil, BadRequest("INVALID_BODY", "failed to read request body: "+err.Error())
			}
			trimmed := strings.TrimSpace(string(bodyBytes))
			if trimmed != "" {
				if err := json.Unmarshal([]byte(trimmed), &rawObj); err != nil {
					return nil, BadRequest("INVALID_JSON", "malformed JSON request body")
				}
				if rawObj == nil {
					rawObj = map[string]any{}
				}
			}
		}
	default:
		// GET / DELETE: decode query parameters with schema-aware type coercion.
		q := r.URL.Query()
		for k, vals := range q {
			if len(vals) == 0 {
				continue
			}
			rawObj[k] = coerceQueryValue(k, vals, schema)
		}
	}

	// Always overlay URL path parameters (e.g. /api/v1/notes/{id}) with schema-aware coercion.
	for _, p := range pathParams {
		if v := r.PathValue(p); v != "" {
			rawObj[p] = coerceQueryValue(p, []string{v}, schema)
		}
	}

	return rawObj, nil
}

func coerceQueryValue(key string, vals []string, schema *jsonschema.Schema) any {
	var prop *jsonschema.Schema
	if schema != nil && schema.Properties != nil {
		prop = schema.Properties[key]
	}
	if prop == nil {
		if len(vals) == 1 {
			return vals[0]
		}
		return vals
	}

	typ := prop.Type
	if typ == "" && len(prop.Types) > 0 {
		for _, t := range prop.Types {
			if t != "null" {
				typ = t
				break
			}
		}
	}

	v := vals[0]
	switch typ {
	case "integer":
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return float64(n) // JSON numbers decode as float64 for jsonschema validation
		}
	case "number":
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	case "boolean":
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	case "array":
		out := make([]any, len(vals))
		for i, item := range vals {
			out[i] = item
		}
		return out
	}
	return v
}
