# PRD: `aura-api-mcp` — Unified REST + MCP Framework for the Aura Suite

## 1. Overview & Problem Statement
Every Aura web app, desktop app, or internal tool eventually needs both a **REST API** (for frontends, webhooks, and external integrations) and an **MCP server** (for AI agents, Antigravity, and Ops Capn automation). Maintaining separate HTTP handlers, JSON schemas, auth checks, and MCP tool registrations leads to drift and boilerplate.

**`aura-api-mcp`** solves this with a **"Define Once, Expose Twice"** Go package built on `aura-core` and the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk` v1.9.1+). Developers register a typed Go action once, and the package automatically exposes:
1. A validated **REST endpoint** on `net/http`.
2. A schema-validated **MCP tool** over Streamable HTTP (`/mcp`) and/or `stdio`.
3. An **OpenAPI 3.1** spec (`/api/openapi.json`).
4. A zero-build embedded **API & MCP Explorer UI** (`/api/explorer`).
5. An in-memory **dual test harness** (`apitest`) and **plug-in CLI** (`cli`).

---

## 2. Ecosystem Fit & Dependencies
- **Go Version:** `1.26+`
- **Core Dependencies:**
  - `aura-core` (routing/mux conventions, `slog` logging, config, structured errors)
  - `github.com/modelcontextprotocol/go-sdk` (`v1.9.1+` — official Go SDK supporting MCP spec `2026-07-28` and backwards compatibility)
- **Optional Integration:**
  - `aura-saas` (plug-in API key / session auth middleware shared across REST and `/mcp`)
  - `aura-desktop` / `aura-agent` (local `stdio` transport or loopback HTTP for desktop/agent tooling)

---

## 3. Core Functional Requirements

### 3.1 Unified Typed Registration (`Register[In, Out]`)
Apps define actions using Go generics. Input and output structs use standard `json` and `jsonschema` tags to drive both HTTP decoding and MCP schema generation.

```go
type Action[In, Out any] struct {
    Name        string // Unique snake_case tool & operation ID (e.g., "create_note")
    Description string // Shared between OpenAPI summary and MCP tool description
    Method      string // HTTP method ("GET", "POST", "PUT", "PATCH", "DELETE")
    Path        string // HTTP route (e.g., "/api/v1/notes")

    // Exposure Controls (both default to true)
    ExposeREST *bool
    ExposeMCP  *bool

    // MCP Tool Annotations
    ReadOnly    bool // Maps to ReadOnlyHint
    Destructive bool // Maps to DestructiveHint
    Idempotent  bool // Maps to IdempotentHint
    OpenWorld   bool // Maps to OpenWorldHint

    // Optional per-action middleware / auth scopes
    Scopes  []string
    Handler func(ctx context.Context, in In) (Out, error)
}
```

**Behavior:**
- **REST Layer:**
  - Mounts on standard `net/http.ServeMux`.
  - Decodes JSON body (for `POST`/`PUT`/`PATCH`) or query/path params (for `GET`/`DELETE`) into `In`.
  - Validates input against the derived JSON schema before invoking `Handler`.
  - Returns consistent JSON envelopes and maps `aura-core` / typed errors to standard HTTP status codes (`400`, `401`, `403`, `404`, `422`, `500`).
- **MCP Layer:**
  - Registers each enabled action via `mcp.AddTool` with automatic schema derivation and validation.
  - Populates `ReadOnlyHint`, `DestructiveHint`, `IdempotentHint`, and `OpenWorldHint`.
  - Returns structured JSON content (`StructuredContent` + text fallback) and maps handler errors cleanly to MCP tool errors / `jsonrpc.Error`.

### 3.2 Transports & Mounting
- **HTTP Mounting (`api.Mount(mux)`):**
  - Mounts all REST routes under their configured paths.
  - Mounts the MCP endpoint at `/mcp` using `mcp.NewStreamableHTTPHandler`.
  - Supports configurable `mcp.StreamableHTTPOptions` (defaulting to stateful sessions, with an option for `Stateless: true` for simple Dokku deployments).
- **Stdio Transport (`api.ServeStdio(ctx)`):**
  - Serves the exact same registered MCP tools over `mcp.StdioTransport` for local CLI/agent integration (e.g., Antigravity or Claude Desktop).
- **Shared Auth Middleware:**
  - Accepts a single `AuthMiddleware func(http.Handler) http.Handler` (e.g., from `aura-saas`) applied uniformly to both REST routes and `/mcp`, injecting the authenticated principal/user into `ctx`.

### 3.3 Auto-Generated OpenAPI 3.1 (`openapi`)
- Generates an OpenAPI 3.1 JSON document at `/api/openapi.json` directly from registered `ExposeREST` actions and their Go struct schemas.
- Includes Bearer/API-Key security scheme definitions when auth middleware is enabled.

### 3.4 Zero-Build Embedded Explorer UI (`explorer`)
- Single `//go:embed` HTML page served at `/api/explorer` (strictly gated behind `DevMode` or an admin auth guard—disabled by default in production unless explicitly enabled).
- Zero npm/node build steps (uses Tailwind CSS + Alpine.js via CDN, matching `aura-saas` Admin Portal conventions).
- **Two Tabs:**
  1. **REST Docs:** Embedded Scalar UI pointed at `/api/openapi.json` for interactive HTTP testing.
  2. **MCP Inspector:** Lists registered MCP tools, displays annotations (`ReadOnly`, `Destructive`), auto-generates sample JSON payloads from input schemas, accepts an API key/header, executes live tool calls against `/mcp`, and displays raw JSON-RPC responses + latency.

### 3.5 In-Memory Dual Test Harness (`apitest`)
- Provides a lightweight helper wrapping `httptest` (for REST) and `mcp.NewInMemoryTransports()` (for MCP).
- Enables 5-line Go tests that execute the same `Action` through both the HTTP router and a real in-memory MCP client session without opening network ports.

### 3.6 Plug-In CLI Helper (`cli`)
- Reusable subcommand handler apps can wire into `main.go` to support:
  - `<app> mcp stdio` — runs the MCP server over `stdin`/`stdout`.
  - `<app> api list [--json]` — lists all registered actions, methods, paths, and MCP exposure flags.
  - `<app> api call <action_name> '<json_payload>' [--json]` — invokes an action directly for smoke-testing or SSH automation (e.g., Ops Capn calling Dokku app binaries via `dokku enter`).

---

## 4. Non-Goals & Guardrails
- **No custom router lock-in:** Stick to Go's standard `net/http` (`http.ServeMux`).
- **No ORM or DB coupling:** `aura-api-mcp` is strictly transport, schema, and dispatch plumbing; domain handlers own DB access.
- **No frontend build pipeline:** The Explorer UI must remain a single embedded HTML template.
- **No premature MCP Resources/Prompts bloat:** Focus v1 on **Tools** (the 90% use case). Expose an escape hatch `api.MCPServer() *mcp.Server` so individual apps can register custom MCP Resources or Prompts directly if needed.

---

## 5. Proposed Package Structure
```text
aura-api-mcp/
├── go.mod
├── api.go              # Registry, Config, Mount(), ServeStdio(), MCPServer()
├── action.go           # Generic Register[In, Out], Action struct, validation
├── errors.go           # HTTP <-> JSON-RPC / MCP error mapping
├── openapi/
│   └── spec.go         # OpenAPI 3.1 generator from registered actions
├── explorer/
│   ├── handler.go      # Admin/dev-gated HTTP handler
│   └── explorer.html   # //go:embed zero-build Scalar + MCP Inspector UI
├── apitest/
│   └── harness.go      # httptest + mcp.NewInMemoryTransports() dual tester
├── cli/
│   └── cli.go          # Plug-in `mcp stdio`, `api list`, `api call` commands
└── cmd/
    └── playground/     # Throwaway demo app (notes CRUD) for live verification
```

---

## 6. Phased Implementation Plan (for Antigravity)
- **Phase 1 — Core Registry & Dual Dispatch:** Implement `API`, `Register[In, Out]`, `net/http` REST mounting, `mcp.AddTool` registration, `mcp.NewStreamableHTTPHandler`, and shared error/auth middleware.
- **Phase 2 — Testing & Stdio CLI:** Build `apitest` (`httptest` + `mcp.NewInMemoryTransports()`) with unit tests verifying both transports, plus `cli` (`mcp stdio`, `api list`, `api call --json`).
- **Phase 3 — OpenAPI & Explorer UI:** Implement `/api/openapi.json` generation and the embedded `/api/explorer` UI (Scalar + MCP Inspector).
- **Phase 4 — Playground & Consumer Doc:** Build `cmd/playground` with 3 sample actions (read-only list, mutating create, REST-only webhook) to verify end-to-end, then generate the `aura-platform` skill reference doc.

---

## 7. Acceptance Criteria
- [ ] Registering a single `Action[In, Out]` exposes both a working REST endpoint and a working MCP tool with zero duplicate handler code.
- [ ] Invalid JSON inputs are rejected with structured `400`/`422` errors over REST and standard schema validation errors over MCP.
- [ ] Auth middleware protects both `/api/v1/*` and `/mcp` identically.
- [ ] `apitest` passes tests invoking the same action via HTTP and in-memory MCP.
- [ ] `/api/explorer` renders both Scalar REST docs and a working MCP tool runner with zero npm/build steps.
- [ ] `<app> mcp stdio` connects cleanly to an MCP client over `stdin`/`stdout`.
