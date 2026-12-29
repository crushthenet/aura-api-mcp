package auraapimcp_test

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	auraapimcp "github.com/crushthenet/aura-api-mcp"
	"github.com/crushthenet/aura-api-mcp/apitest"
	"github.com/crushthenet/aura-api-mcp/cli"
)

type createNoteIn struct {
	Title string `json:"title" jsonschema:"Note title"`
	Body  string `json:"body,omitempty" jsonschema:"Optional note body"`
}

type noteOut struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

type getNoteIn struct {
	ID string `json:"id" jsonschema:"Note ID"`
}

type webhookIn struct {
	Event string `json:"event"`
}

func newTestAPI(t *testing.T, auth func(http.Handler) http.Handler) *auraapimcp.API {
	t.Helper()
	api := auraapimcp.New(auraapimcp.Config{
		Name:           "notes-test",
		Version:        "0.1.0",
		AuthMiddleware: auth,
	})

	notes := map[string]noteOut{}

	if err := auraapimcp.Register(api, auraapimcp.Action[createNoteIn, noteOut]{
		Name:        "create_note",
		Description: "Create a note",
		Method:      http.MethodPost,
		Path:        "/api/v1/notes",
		Handler: func(_ context.Context, in createNoteIn) (noteOut, error) {
			if strings.TrimSpace(in.Title) == "" {
				return noteOut{}, auraapimcp.BadRequest("EMPTY_TITLE", "title cannot be empty")
			}
			n := noteOut{ID: "n1", Title: in.Title, Body: in.Body}
			notes[n.ID] = n
			return n, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := auraapimcp.Register(api, auraapimcp.Action[getNoteIn, noteOut]{
		Name:        "get_note",
		Description: "Get a note by ID",
		Method:      http.MethodGet,
		Path:        "/api/v1/notes/{id}",
		ReadOnly:    true,
		Idempotent:  true,
		Handler: func(_ context.Context, in getNoteIn) (noteOut, error) {
			n, ok := notes[in.ID]
			if !ok {
				return noteOut{}, auraapimcp.NotFound("note not found")
			}
			return n, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := auraapimcp.Register(api, auraapimcp.Action[webhookIn, map[string]bool]{
		Name:        "stripe_webhook",
		Description: "REST-only webhook",
		Method:      http.MethodPost,
		Path:        "/api/v1/webhooks/stripe",
		ExposeMCP:   auraapimcp.BoolPtr(false),
		Handler: func(_ context.Context, _ webhookIn) (map[string]bool, error) {
			return map[string]bool{"ok": true}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	return api
}

func TestDualRESTAndMCPDispatch(t *testing.T) {
	ctx := context.Background()
	api := newTestAPI(t, nil)
	h := apitest.New(t, api)

	// 1. Create via REST
	var created noteOut
	status := h.RESTJSON(http.MethodPost, "/api/v1/notes", map[string]string{"title": "Hello", "body": "World"}, &created)
	if status != http.StatusOK || created.ID != "n1" || created.Title != "Hello" {
		t.Fatalf("REST create failed: status=%d out=%+v", status, created)
	}

	// 2. Read same note via REST path param AND via in-memory MCP
	var restGot noteOut
	if s := h.RESTJSON(http.MethodGet, "/api/v1/notes/n1", nil, &restGot); s != http.StatusOK || restGot.Title != "Hello" {
		t.Fatalf("REST get failed: status=%d out=%+v", s, restGot)
	}
	var mcpGot noteOut
	if err := h.CallToolJSON(ctx, "get_note", map[string]any{"id": "n1"}, &mcpGot); err != nil {
		t.Fatalf("MCP get_note failed: %v", err)
	}
	if mcpGot.Title != "Hello" {
		t.Fatalf("unexpected MCP result: %+v", mcpGot)
	}

	// 3. Invalid JSON -> 400; missing required field -> 422
	if s, _ := h.REST(http.MethodPost, "/api/v1/notes", "{bad json"); s != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad JSON, got %d", s)
	}
	if s, _ := h.REST(http.MethodPost, "/api/v1/notes", map[string]string{"body": "no title"}); s != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for missing required field, got %d", s)
	}

	// 4. NotFound maps to 404 over REST and tool error over MCP
	if s, _ := h.REST(http.MethodGet, "/api/v1/notes/missing", nil); s != http.StatusNotFound {
		t.Fatalf("expected 404 for missing note, got %d", s)
	}
	if err := h.CallToolJSON(ctx, "get_note", map[string]any{"id": "missing"}, &mcpGot); err == nil {
		t.Fatal("expected MCP error for missing note")
	}

	// 5. Verify REST-only action is hidden from MCP ListTools and annotations are populated
	tools := h.ListTools(ctx)
	if len(tools) != 2 {
		t.Fatalf("expected 2 MCP tools (webhook excluded), got %d", len(tools))
	}
	foundGet := false
	for _, tl := range tools {
		if tl.Name == "stripe_webhook" {
			t.Fatal("REST-only action should not be exposed to MCP")
		}
		if tl.Name == "get_note" {
			foundGet = true
			if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint || !tl.Annotations.IdempotentHint {
				t.Fatalf("expected ReadOnlyHint & IdempotentHint on get_note, got %+v", tl.Annotations)
			}
		}
	}
	if !foundGet {
		t.Fatal("get_note missing from MCP tools")
	}
}

func TestSharedAuthMiddlewareProtectsRESTAndMCP(t *testing.T) {
	auth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer secret123" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	api := newTestAPI(t, auth)
	h := apitest.New(t, api)

	// Unauthenticated REST -> 401
	if s, _ := h.REST(http.MethodPost, "/api/v1/notes", map[string]string{"title": "hi"}); s != http.StatusUnauthorized {
		t.Fatalf("expected 401 on REST without auth, got %d", s)
	}
	// Unauthenticated /mcp -> 401
	if s, _ := h.REST(http.MethodPost, "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}); s != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /mcp without auth, got %d", s)
	}
	// Authenticated REST -> 200
	if s, _ := h.REST(http.MethodPost, "/api/v1/notes", map[string]string{"title": "hi"}, map[string]string{"Authorization": "Bearer secret123"}); s != http.StatusOK {
		t.Fatalf("expected 200 on REST with auth, got %d", s)
	}
}

func TestCLISubcommands(t *testing.T) {
	api := newTestAPI(t, nil)
	var out, errBuf bytes.Buffer

	handled, err := cli.RunWithIO(context.Background(), api, []string{"api", "list", "--json"}, &out, &errBuf)
	if !handled || err != nil {
		t.Fatalf("api list: handled=%v err=%v", handled, err)
	}
	if !strings.Contains(out.String(), `"create_note"`) {
		t.Fatalf("expected create_note in api list output: %s", out.String())
	}

	out.Reset()
	handled, err = cli.RunWithIO(context.Background(), api, []string{"api", "call", "create_note", `{"title":"CLI Note"}`, "--json"}, &out, &errBuf)
	if !handled || err != nil {
		t.Fatalf("api call: handled=%v err=%v", handled, err)
	}
	if !strings.Contains(out.String(), `"CLI Note"`) {
		t.Fatalf("expected CLI Note in api call output: %s", out.String())
	}
}
