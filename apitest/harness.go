package apitest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	auraapimcp "github.com/crushthenet/aura-api-mcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Harness runs an *auraapimcp.API over both httptest (REST + /mcp Streamable HTTP)
// and mcp.NewInMemoryTransports() (in-memory MCP client session) without opening ports.
type Harness struct {
	T          *testing.T
	API        *auraapimcp.API
	Mux        *http.ServeMux
	HTTPServer *httptest.Server
	MCPSession *mcp.ClientSession
}

// New starts the dual REST + in-memory MCP test harness and registers cleanup on t.
func New(t *testing.T, api *auraapimcp.API) *Harness {
	t.Helper()

	mux := http.NewServeMux()
	api.Mount(mux)
	ts := httptest.NewServer(mux)

	ctx, cancel := context.WithCancel(context.Background())
	serverTransport, clientTransport := mcp.NewInMemoryTransports()

	serverSession, err := api.MCPServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		ts.Close()
		cancel()
		t.Fatalf("apitest: connect mcp server: %v", err)
	}

	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "apitest-client", Version: "0.1.0"}, nil)
	clientSession, err := mcpClient.Connect(ctx, clientTransport, nil)
	if err != nil {
		_ = serverSession.Close()
		ts.Close()
		cancel()
		t.Fatalf("apitest: connect mcp client: %v", err)
	}

	t.Cleanup(func() {
		_ = clientSession.Close()
		_ = serverSession.Close()
		ts.Close()
		cancel()
	})

	return &Harness{
		T:          t,
		API:        api,
		Mux:        mux,
		HTTPServer: ts,
		MCPSession: clientSession,
	}
}

// REST sends an HTTP request to the mounted httptest server and returns status + raw body.
func (h *Harness) REST(method, path string, body any, headers ...map[string]string) (int, []byte) {
	h.T.Helper()

	var reader io.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			reader = bytes.NewBufferString(v)
		case []byte:
			reader = bytes.NewReader(v)
		default:
			b, err := json.Marshal(v)
			if err != nil {
				h.T.Fatalf("apitest: marshal REST body: %v", err)
			}
			reader = bytes.NewReader(b)
		}
	}

	req, err := http.NewRequest(method, h.HTTPServer.URL+path, reader)
	if err != nil {
		h.T.Fatalf("apitest: new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, hdr := range headers {
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
	}

	resp, err := h.HTTPServer.Client().Do(req)
	if err != nil {
		h.T.Fatalf("apitest: do request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		h.T.Fatalf("apitest: read body: %v", err)
	}
	return resp.StatusCode, raw
}

// RESTJSON sends a REST request and unmarshals the response JSON into dst.
func (h *Harness) RESTJSON(method, path string, body any, dst any, headers ...map[string]string) int {
	h.T.Helper()
	status, raw := h.REST(method, path, body, headers...)
	if dst != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, dst); err != nil {
			h.T.Fatalf("apitest: unmarshal REST response (status %d, body %q): %v", status, string(raw), err)
		}
	}
	return status
}

// ListTools lists all MCP tools exposed on the in-memory session.
func (h *Harness) ListTools(ctx context.Context) []*mcp.Tool {
	h.T.Helper()
	res, err := h.MCPSession.ListTools(ctx, nil)
	if err != nil {
		h.T.Fatalf("apitest: ListTools: %v", err)
	}
	return res.Tools
}

// CallTool invokes an MCP tool over the in-memory session.
func (h *Harness) CallTool(ctx context.Context, name string, args any) (*mcp.CallToolResult, error) {
	return h.MCPSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
}

// CallToolJSON invokes an MCP tool and decodes its structured JSON result into dst.
func (h *Harness) CallToolJSON(ctx context.Context, name string, args any, dst any) error {
	res, err := h.CallTool(ctx, name, args)
	if err != nil {
		return err
	}
	if res.IsError {
		if len(res.Content) > 0 {
			if tc, ok := res.Content[0].(*mcp.TextContent); ok {
				return fmt.Errorf("mcp tool error: %s", tc.Text)
			}
		}
		return fmt.Errorf("mcp tool %q returned IsError=true", name)
	}
	if dst == nil {
		return nil
	}
	if res.StructuredContent != nil {
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, dst)
	}
	if len(res.Content) > 0 {
		if tc, ok := res.Content[0].(*mcp.TextContent); ok {
			return json.Unmarshal([]byte(tc.Text), dst)
		}
	}
	return nil
}
