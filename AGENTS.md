# AGENTS.md — `github.com/crushthenet/aura-api-mcp`

Unified REST + MCP Go framework for the Aura Stack.

## Core Rules

1. **Standard `net/http` Only:** Mount directly on `*http.ServeMux` (Go 1.22+ pattern routing); never add third-party HTTP routers.
2. **Official MCP SDK + `aura-core`:** Use `github.com/modelcontextprotocol/go-sdk/mcp`, `github.com/google/jsonschema-go/jsonschema`, and `github.com/crushthenet/aura-core/webkit`.
3. **Zero Frontend Build Pipeline:** `explorer/explorer.html` must remain a single `//go:embed` HTML file (no npm/Vite/webpack).
4. **Explorer Disabled by Default:** `explorer.Options.Enabled` defaults to `false` (returns `404`) so production apps must explicitly opt in or wrap with an admin guard.
5. **Verification Gate:** Run `go vet ./...`, `go build ./...`, and `go test -race -count=1 ./...` after changes.
