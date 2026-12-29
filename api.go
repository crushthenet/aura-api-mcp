package auraapimcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Config configures an API instance.
type Config struct {
	// Name and Version identify the service in OpenAPI and MCP server metadata.
	Name        string
	Version     string
	Description string

	// MCPPath is the HTTP route for the Streamable HTTP MCP handler (default "/mcp").
	MCPPath string
	// MCPOptions optionally overrides StreamableHTTPOptions (e.g. Stateless: true).
	MCPOptions *mcp.StreamableHTTPOptions

	// AuthMiddleware is applied uniformly to all registered REST routes and the /mcp endpoint.
	AuthMiddleware func(http.Handler) http.Handler

	// MaxBodyBytes caps JSON request bodies on REST endpoints (default 1 MiB).
	MaxBodyBytes int64

	// Logger is used for structured request/tool logging (defaults to slog.Default()).
	Logger *slog.Logger
}

// ActionMeta holds type-erased metadata and direct dispatch for a registered action,
// used by OpenAPI generation, the Explorer UI, and the plug-in CLI.
type ActionMeta struct {
	Name         string             `json:"name"`
	Description  string             `json:"description"`
	Method       string             `json:"method,omitempty"`
	Path         string             `json:"path,omitempty"`
	ExposeREST   bool               `json:"expose_rest"`
	ExposeMCP    bool               `json:"expose_mcp"`
	ReadOnly     bool               `json:"read_only"`
	Destructive  bool               `json:"destructive"`
	Idempotent   bool               `json:"idempotent"`
	OpenWorld    bool               `json:"open_world"`
	Scopes       []string           `json:"scopes,omitempty"`
	InputSchema  *jsonschema.Schema `json:"input_schema,omitempty"`
	OutputSchema *jsonschema.Schema `json:"output_schema,omitempty"`

	restHandler http.HandlerFunc
	directCall  func(ctx context.Context, rawJSON []byte) (any, error)
}

// API is the unified REST + MCP registry ("Define Once, Expose Twice").
type API struct {
	cfg       Config
	mcpServer *mcp.Server
	log       *slog.Logger

	mu      sync.RWMutex
	actions []*ActionMeta
	byName  map[string]*ActionMeta
}

// New creates a new unified REST + MCP API registry.
func New(cfg Config) *API {
	if strings.TrimSpace(cfg.Name) == "" {
		cfg.Name = "aura-api"
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = "0.1.0"
	}
	if strings.TrimSpace(cfg.MCPPath) == "" {
		cfg.MCPPath = "/mcp"
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = 1 << 20
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	srv := mcp.NewServer(&mcp.Implementation{
		Name:    cfg.Name,
		Version: cfg.Version,
	}, nil)

	return &API{
		cfg:       cfg,
		mcpServer: srv,
		log:       cfg.Logger,
		byName:    make(map[string]*ActionMeta),
	}
}

// Config returns a copy of the API configuration.
func (a *API) Config() Config {
	return a.cfg
}

// HasAuth reports whether shared auth middleware is configured.
func (a *API) HasAuth() bool {
	return a.cfg.AuthMiddleware != nil
}

// MCPServer exposes the underlying *mcp.Server escape hatch for custom Resources or Prompts.
func (a *API) MCPServer() *mcp.Server {
	return a.mcpServer
}

// Actions returns a snapshot of all registered action metadata in registration order.
func (a *API) Actions() []ActionMeta {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]ActionMeta, len(a.actions))
	for i, act := range a.actions {
		out[i] = *act
	}
	return out
}

// Mount attaches all ExposeREST routes and the Streamable HTTP MCP handler onto mux,
// wrapping both with Config.AuthMiddleware when configured.
func (a *API) Mount(mux *http.ServeMux) {
	wrap := func(h http.Handler) http.Handler {
		if a.cfg.AuthMiddleware != nil {
			return a.cfg.AuthMiddleware(h)
		}
		return h
	}

	a.mu.RLock()
	acts := append([]*ActionMeta(nil), a.actions...)
	a.mu.RUnlock()

	for _, act := range acts {
		if !act.ExposeREST || act.restHandler == nil {
			continue
		}
		pattern := act.Method + " " + act.Path
		mux.Handle(pattern, wrap(act.restHandler))
	}

	mcpHandler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return a.mcpServer
	}, a.cfg.MCPOptions)
	mux.Handle(a.cfg.MCPPath, wrap(mcpHandler))
}

// ServeStdio serves all registered MCP tools over stdin/stdout using mcp.StdioTransport.
func (a *API) ServeStdio(ctx context.Context) error {
	return a.mcpServer.Run(ctx, &mcp.StdioTransport{})
}

// Call invokes a registered action directly by name with a raw JSON payload (used by cli and tests).
func (a *API) Call(ctx context.Context, name string, rawJSON []byte) (any, error) {
	a.mu.RLock()
	act, ok := a.byName[name]
	a.mu.RUnlock()
	if !ok {
		return nil, NotFound(fmt.Sprintf("action %q not found", name))
	}
	if len(strings.TrimSpace(string(rawJSON))) == 0 {
		rawJSON = []byte("{}")
	}
	if !json.Valid(rawJSON) {
		return nil, BadRequest("INVALID_JSON", "payload must be valid JSON")
	}
	return act.directCall(ctx, rawJSON)
}
