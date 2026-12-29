package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	auraapimcp "github.com/crushthenet/aura-api-mcp"
)

// Run dispatches reusable `mcp stdio`, `api list [--json]`, and `api call <action> '<json>' [--json]`
// subcommands against api. Returns (handled=true, err) when args match a known subcommand.
func Run(ctx context.Context, api *auraapimcp.API, args []string) (bool, error) {
	return RunWithIO(ctx, api, args, os.Stdout, os.Stderr)
}

// RunWithIO is identical to Run but writes output to stdout/stderr writers (useful for testing).
func RunWithIO(ctx context.Context, api *auraapimcp.API, args []string, stdout, stderr io.Writer) (bool, error) {
	if len(args) < 2 {
		return false, nil
	}

	switch args[0] {
	case "mcp":
		if args[1] == "stdio" {
			return true, api.ServeStdio(ctx)
		}
		return true, fmt.Errorf("unknown mcp subcommand %q (expected: stdio)", args[1])

	case "api":
		switch args[1] {
		case "list":
			fs := flag.NewFlagSet("api list", flag.ContinueOnError)
			fs.SetOutput(stderr)
			asJSON := fs.Bool("json", false, "Output actions as JSON")
			if err := fs.Parse(args[2:]); err != nil {
				return true, err
			}
			actions := api.Actions()
			if *asJSON {
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				return true, enc.Encode(map[string]any{"actions": actions})
			}
			tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tMETHOD\tPATH\tREST\tMCP\tANNOTATIONS")
			for _, a := range actions {
				flags := ""
				if a.ReadOnly {
					flags += "readonly "
				}
				if a.Destructive {
					flags += "destructive "
				}
				if a.Idempotent {
					flags += "idempotent "
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%t\t%s\n", a.Name, a.Method, a.Path, a.ExposeREST, a.ExposeMCP, flags)
			}
			return true, tw.Flush()

		case "call":
			fs := flag.NewFlagSet("api call", flag.ContinueOnError)
			fs.SetOutput(stderr)
			asJSON := fs.Bool("json", false, "Output response as JSON")
			if err := fs.Parse(args[2:]); err != nil {
				return true, err
			}
			pos := fs.Args()
			if len(pos) < 1 {
				return true, errors.New("usage: api call <action_name> ['<json_payload>'] [--json]")
			}
			name := pos[0]
			payload := "{}"
			if len(pos) >= 2 {
				payload = pos[1]
			}
			out, err := api.Call(ctx, name, []byte(payload))
			if err != nil {
				return true, err
			}
			enc := json.NewEncoder(stdout)
			if *asJSON {
				enc.SetIndent("", "  ")
				return true, enc.Encode(map[string]any{"ok": true, "action": name, "result": out})
			}
			enc.SetIndent("", "  ")
			return true, enc.Encode(out)

		default:
			return true, fmt.Errorf("unknown api subcommand %q (expected: list, call)", args[1])
		}
	}

	return false, nil
}
