package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/friddle-self-recursive-agent/connectops-codex/codex"
	"github.com/friddle-self-recursive-agent/connectops-codex/schemelib"
)

type opsEnvelope struct {
	SessionEvents bool            `json:"sessionEvents,omitempty"`
	Op            string          `json:"op"`
	Payload       json.RawMessage `json:"payload"`
	Runtime       json.RawMessage `json:"runtime,omitempty"`
}

type opsResult struct {
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

func invoke(ctx context.Context, op string, input io.Reader, notices io.Writer) (any, error) {
	const maxInput = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(input, maxInput+1))
	var envelope opsEnvelope
	if err != nil || len(raw) > maxInput || json.Unmarshal(raw, &envelope) != nil || envelope.Op != op {
		return nil, errors.New("invalid ConnectOps request")
	}
	switch op {
	case "codex-auth-status":
		return map[string]string{"status": codex.AuthStatus(codex.DefaultAuthFile())}, nil
	case "codex-auth-login":
		return codex.New(codex.Config{}).AuthOps().Authorize()
	case "codex-exec", "codex-prompt":
		var req codex.SessionRequest
		if err := json.Unmarshal(envelope.Payload, &req); err != nil {
			return nil, errors.New("invalid Codex session input")
		}
		var wire schemelib.SessionConfig
		if json.Unmarshal(envelope.Runtime, &wire) != nil {
			return nil, errors.New("Codex session requires ConnectorOps runtime configuration")
		}
		// Docker and callbacks are injected locally, never accepted from the envelope.
		runtime := codex.SessionRuntime{Image: wire.Image, Auth: wire.Auth, CredentialFiles: wire.CredentialFiles, Proxy: wire.Proxy, SessionTimeout: wire.SessionTimeout}
		if envelope.SessionEvents {
			runtime.OnSession = func(id string) error {
				// The receipt remains a single JSON object for callers that did not opt in.
				_, err := fmt.Fprintf(notices, "\x1e{\"sessionId\":%q}\n", id)
				return err
			}
		}
		return runtime.Run(ctx, req, op == "codex-prompt")
	default:
		return nil, errors.New("unknown Codex ConnectOps operation")
	}
}

func run(args []string, out, stderr io.Writer) error {
	const usage = "用法: codex-ops <auth-status|auth-login> [--auth-file PATH]"
	if len(args) == 0 || (args[0] != "auth-status" && args[0] != "auth-login") {
		return errors.New(usage)
	}

	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	authFile := flags.String("auth-file", codex.DefaultAuthFile(), "Codex 授权文件路径")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New(usage)
	}

	var result any
	switch args[0] {
	case "auth-status":
		result = map[string]string{"status": codex.AuthStatus(*authFile)}
	case "auth-login":
		connector := codex.New(codex.Config{AuthFile: *authFile})
		intervention, err := connector.AuthOps().Authorize()
		if err != nil {
			return err
		}
		result = intervention
	}
	return json.NewEncoder(out).Encode(result)
}

func main() {
	if len(os.Args) == 4 && os.Args[2] == "--payload-file" && os.Args[3] == "-" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		result, err := invoke(ctx, os.Args[1], os.Stdin, os.Stdout)
		response := opsResult{OK: err == nil, Result: result}
		if err != nil {
			response.Error = err.Error()
		}
		if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
			os.Exit(1)
		}
		return
	}
	err := run(os.Args[1:], os.Stdout, os.Stderr)
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
