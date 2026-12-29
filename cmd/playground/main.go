package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"

	auraapimcp "github.com/crushthenet/aura-api-mcp"
	"github.com/crushthenet/aura-api-mcp/cli"
	"github.com/crushthenet/aura-api-mcp/explorer"
	"github.com/crushthenet/aura-core/platform/config"
	"github.com/crushthenet/aura-core/platform/logger"
	"github.com/crushthenet/aura-core/webkit"
)

type Note struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

type ListNotesIn struct {
	Query string `json:"q,omitempty" jsonschema:"Optional substring filter"`
}

type ListNotesOut struct {
	Notes []Note `json:"notes"`
}

type CreateNoteIn struct {
	Title string `json:"title" jsonschema:"Note title"`
	Body  string `json:"body,omitempty" jsonschema:"Optional note body"`
}

type WebhookIn struct {
	Event string `json:"event" jsonschema:"Webhook event type"`
}

type WebhookOut struct {
	Accepted bool `json:"accepted"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log := logger.NewFromEnv(config.String("APP_ENV", "dev"), config.String("LOG_LEVEL", "info"))

	var (
		mu    sync.RWMutex
		notes = []Note{{ID: "note_1", Title: "Welcome", Body: "Defined once, exposed over REST & MCP."}}
	)

	api := auraapimcp.New(auraapimcp.Config{
		Name:        "aura-notes-playground",
		Version:     "0.1.0",
		Description: "Demo Notes API + MCP server powered by aura-api-mcp",
		Logger:      log,
	})

	must(auraapimcp.Register(api, auraapimcp.Action[ListNotesIn, ListNotesOut]{
		Name:        "list_notes",
		Description: "List all notes",
		Method:      http.MethodGet,
		Path:        "/api/v1/notes",
		ReadOnly:    true,
		Idempotent:  true,
		Handler: func(_ context.Context, _ ListNotesIn) (ListNotesOut, error) {
			mu.RLock()
			defer mu.RUnlock()
			out := make([]Note, len(notes))
			copy(out, notes)
			return ListNotesOut{Notes: out}, nil
		},
	}))

	must(auraapimcp.Register(api, auraapimcp.Action[CreateNoteIn, Note]{
		Name:        "create_note",
		Description: "Create a new note",
		Method:      http.MethodPost,
		Path:        "/api/v1/notes",
		Handler: func(_ context.Context, in CreateNoteIn) (Note, error) {
			mu.Lock()
			defer mu.Unlock()
			n := Note{ID: fmt.Sprintf("note_%d", len(notes)+1), Title: in.Title, Body: in.Body}
			notes = append(notes, n)
			return n, nil
		},
	}))

	must(auraapimcp.Register(api, auraapimcp.Action[WebhookIn, WebhookOut]{
		Name:        "ingest_webhook",
		Description: "REST-only webhook ingestion endpoint",
		Method:      http.MethodPost,
		Path:        "/api/v1/webhooks/ingest",
		ExposeMCP:   auraapimcp.BoolPtr(false),
		Handler: func(_ context.Context, _ WebhookIn) (WebhookOut, error) {
			return WebhookOut{Accepted: true}, nil
		},
	}))

	// Support `playground mcp stdio`, `playground api list`, and `playground api call ...`
	if handled, err := cli.Run(ctx, api, os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	port := config.String("PORT", "8080")
	srv := webkit.New(webkit.Config{Logger: log})
	api.Mount(srv.Mux())
	explorer.Mount(srv.Mux(), api, explorer.Options{Enabled: true})

	log.Info("playground ready",
		"explorer", "http://127.0.0.1:"+port+"/api/explorer",
		"openapi", "http://127.0.0.1:"+port+"/api/openapi.json",
		"mcp", "http://127.0.0.1:"+port+"/mcp",
	)
	if err := srv.Run(ctx); err != nil {
		log.Error("server exited", "err", err)
		os.Exit(1)
	}
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
