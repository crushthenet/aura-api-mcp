package explorer_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	auraapimcp "github.com/crushthenet/aura-api-mcp"
	"github.com/crushthenet/aura-api-mcp/explorer"
)

func TestExplorerGatingAndToolsMetadata(t *testing.T) {
	api := auraapimcp.New(auraapimcp.Config{Name: "exp-test", Version: "0.1.0"})
	type in struct{ Q string `json:"q,omitempty"` }
	type out struct{ OK bool `json:"ok"` }

	_ = auraapimcp.Register(api, auraapimcp.Action[in, out]{
		Name: "search", Method: "GET", Path: "/api/v1/search", ReadOnly: true,
		Handler: func(context.Context, in) (out, error) { return out{OK: true}, nil },
	})
	_ = auraapimcp.Register(api, auraapimcp.Action[in, out]{
		Name: "hook", Method: "POST", Path: "/api/v1/hook", ExposeMCP: auraapimcp.BoolPtr(false),
		Handler: func(context.Context, in) (out, error) { return out{OK: true}, nil },
	})

	// Disabled by default -> 404
	muxOff := http.NewServeMux()
	explorer.Mount(muxOff, api, explorer.Options{Enabled: false})
	rec := httptest.NewRecorder()
	muxOff.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/explorer", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when explorer disabled, got %d", rec.Code)
	}

	// Enabled -> 200 HTML + tools.json excludes REST-only hook
	muxOn := http.NewServeMux()
	explorer.Mount(muxOn, api, explorer.Options{Enabled: true})

	recHTML := httptest.NewRecorder()
	muxOn.ServeHTTP(recHTML, httptest.NewRequest(http.MethodGet, "/api/explorer", nil))
	if recHTML.Code != http.StatusOK || !strings.Contains(recHTML.Body.String(), "MCP Inspector") {
		t.Fatalf("unexpected explorer HTML response: status=%d", recHTML.Code)
	}

	recTools := httptest.NewRecorder()
	muxOn.ServeHTTP(recTools, httptest.NewRequest(http.MethodGet, "/api/explorer/tools.json", nil))
	if recTools.Code != http.StatusOK {
		t.Fatalf("expected 200 for tools.json, got %d", recTools.Code)
	}
	var meta struct {
		Tools []auraapimcp.ActionMeta `json:"tools"`
	}
	if err := json.Unmarshal(recTools.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	if len(meta.Tools) != 1 || meta.Tools[0].Name != "search" {
		t.Fatalf("expected only MCP-exposed 'search' tool, got %+v", meta.Tools)
	}
}
