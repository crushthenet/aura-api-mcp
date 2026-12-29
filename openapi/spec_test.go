package openapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	auraapimcp "github.com/crushthenet/aura-api-mcp"
	"github.com/crushthenet/aura-api-mcp/openapi"
)

func TestOpenAPI31Generation(t *testing.T) {
	api := auraapimcp.New(auraapimcp.Config{
		Name:        "demo-api",
		Version:     "1.2.0",
		Description: "Demo OpenAPI spec",
		AuthMiddleware: func(next http.Handler) http.Handler {
			return next
		},
	})

	type itemIn struct {
		ID    string `json:"id" jsonschema:"Item ID"`
		Limit int    `json:"limit,omitempty" jsonschema:"Max results"`
	}
	type itemOut struct {
		OK bool `json:"ok"`
	}

	if err := auraapimcp.Register(api, auraapimcp.Action[itemIn, itemOut]{
		Name:        "get_item",
		Description: "Fetch an item",
		Method:      http.MethodGet,
		Path:        "/api/v1/items/{id}",
		ReadOnly:    true,
		Handler:     func(_ context.Context, _ itemIn) (itemOut, error) { return itemOut{OK: true}, nil },
	}); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	openapi.Mount(mux, api)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/openapi.json", nil)
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("expected openapi 3.1.0, got %v", doc["openapi"])
	}
	paths := doc["paths"].(map[string]any)
	itemPath := paths["/api/v1/items/{id}"].(map[string]any)
	getOp := itemPath["get"].(map[string]any)
	if getOp["operationId"] != "get_item" {
		t.Fatalf("unexpected operationId: %v", getOp["operationId"])
	}
	if _, hasSec := doc["components"]; !hasSec {
		t.Fatal("expected bearerAuth security scheme when AuthMiddleware is configured")
	}
}
