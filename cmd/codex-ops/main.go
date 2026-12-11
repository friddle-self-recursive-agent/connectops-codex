package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/friddle-self-recursive-agent/connectops-codex/codex"
)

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
	err := run(os.Args[1:], os.Stdout, os.Stderr)
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
