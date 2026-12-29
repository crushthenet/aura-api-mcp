package explorer

import (
	_ "embed"
	"net/http"

	auraapimcp "github.com/crushthenet/aura-api-mcp"
	"github.com/crushthenet/aura-api-mcp/openapi"
	"github.com/crushthenet/aura-core/webkit"
)

//go:embed explorer.html
var explorerHTML []byte

// Options configures the embedded API & MCP Explorer UI.
type Options struct {
	// Enabled must be explicitly set to true (e.g. in DevMode or behind an admin Guard).
	// When false, /api/explorer returns 404 Not Found.
	Enabled bool

	// Guard optionally wraps the explorer routes (e.g. admin session middleware).
	Guard func(http.Handler) http.Handler

	// OpenAPIPath defaults to "/api/openapi.json".
	OpenAPIPath string
	// MCPPath defaults to api.Config().MCPPath (typically "/mcp").
	MCPPath string
}

// Mount attaches /api/openapi.json, /api/explorer, and /api/explorer/tools.json onto mux.
func Mount(mux *http.ServeMux, api *auraapimcp.API, opts Options) {
	openapi.Mount(mux, api)

	if !opts.Enabled {
		mux.HandleFunc("GET /api/explorer", http.NotFound)
		return
	}

	wrap := func(h http.Handler) http.Handler {
		if opts.Guard != nil {
			return opts.Guard(h)
		}
		return h
	}

	mcpPath := opts.MCPPath
	if mcpPath == "" {
		mcpPath = api.Config().MCPPath
	}

	mux.Handle("GET /api/explorer", wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(explorerHTML)
	})))

	mux.Handle("GET /api/explorer/tools.json", wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		cfg := api.Config()
		all := api.Actions()
		mcpTools := make([]auraapimcp.ActionMeta, 0, len(all))
		for _, a := range all {
			if a.ExposeMCP {
				mcpTools = append(mcpTools, a)
			}
		}
		_ = webkit.WriteJSON(w, http.StatusOK, map[string]any{
			"name":     cfg.Name,
			"version":  cfg.Version,
			"mcp_path": mcpPath,
			"has_auth": api.HasAuth(),
			"tools":    mcpTools,
		})
	})))
}
