# `aura-api-mcp` — Consumer Guide

Import path: `github.com/crushthenet/aura-api-mcp`

## 1. Register Typed Actions

```go
api := auraapimcp.New(auraapimcp.Config{
    Name:           "my-app",
    Version:        "1.0.0",
    AuthMiddleware: saas.Auth.RequireAuth, // optional: protects REST + /mcp uniformly
})

_ = auraapimcp.Register(api, auraapimcp.Action[CreateNoteIn, NoteOut]{
    Name:        "create_note",
    Description: "Create a note",
    Method:      http.MethodPost,
    Path:        "/api/v1/notes",
    Handler: func(ctx context.Context, in CreateNoteIn) (NoteOut, error) {
        return createNote(ctx, in)
    },
})
```

- Set `ExposeMCP: auraapimcp.BoolPtr(false)` for REST-only endpoints (e.g. webhooks).
- Set `ExposeREST: auraapimcp.BoolPtr(false)` for MCP-only tools.
- Return typed errors via `auraapimcp.BadRequest`, `NotFound`, `Unauthorized`, `Forbidden`, `Conflict`, `Unprocessable`, or `Internal`.

## 2. Mount HTTP, OpenAPI & Explorer

```go
srv := webkit.New(webkit.Config{Logger: log})
api.Mount(srv.Mux()) // REST routes + /mcp Streamable HTTP
explorer.Mount(srv.Mux(), api, explorer.Options{
    Enabled: isDev, // disabled (404) by default in prod
})
```

## 3. Plug-In CLI (`mcp stdio`, `api list`, `api call`)

```go
if handled, err := cli.Run(ctx, api, os.Args[1:]); handled {
    if err != nil { os.Exit(1) }
    return
}
```

## 4. Dual Testing (`apitest`)

```go
h := apitest.New(t, api)
var out NoteOut
status := h.RESTJSON(http.MethodPost, "/api/v1/notes", map[string]string{"title": "Hi"}, &out)
err := h.CallToolJSON(ctx, "create_note", map[string]any{"title": "Hi"}, &out)
```
