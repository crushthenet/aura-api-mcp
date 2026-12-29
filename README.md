# `aura-api-mcp` — Unified REST + MCP Framework for the Aura Suite

**"Define Once, Expose Twice"** Go package built on `aura-core` and the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk` v1.9.1+).

Register a typed Go `Action[In, Out]` once to automatically expose:
1. A schema-validated **REST endpoint** on `net/http.ServeMux`
2. A schema-validated **MCP tool** over Streamable HTTP (`/mcp`) and/or `stdio`
3. An **OpenAPI 3.1** spec (`/api/openapi.json`)
4. A zero-build embedded **API & MCP Explorer UI** (`/api/explorer`)
5. An in-memory **dual test harness** (`apitest`) and **plug-in CLI** (`cli`)

## Quickstart

Run the included playground:

```sh
go run ./cmd/playground
# Explorer UI: http://127.0.0.1:8080/api/explorer
# OpenAPI 3.1: http://127.0.0.1:8080/api/openapi.json
# MCP HTTP:    http://127.0.0.1:8080/mcp

# Or use the plug-in CLI subcommands:
go run ./cmd/playground api list
go run ./cmd/playground api call create_note '{"title":"Hello"}' --json
go run ./cmd/playground mcp stdio
```

See [CONSUMER.md](CONSUMER.md) for integration examples.
