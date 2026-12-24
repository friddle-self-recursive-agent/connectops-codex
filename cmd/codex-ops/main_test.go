package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/friddle-self-recursive-agent/connectops-codex/codex"
)

func TestCodexSessionEnvelope(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("connector rejects root")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
[ "$1" = run ] || exit 0
cat >/dev/null
printf '%s\n' '{"type":"thread.started","thread_id":"safe-42"}'
printf '%s\n' '{"type":"item.completed","item":{"type":"agent_message","text":"first"}}'
printf '%s\n' '{"type":"item.completed","item":{"type":"agent_message","text":"final report\n[decision:advance]"}}'
printf '%s\n' '{"type":"turn.completed"}'
exit "$TEST_EXIT"
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	for _, tc := range []struct{ events, failed bool }{{false, false}, {true, false}, {true, true}} {
		t.Setenv("TEST_EXIT", "0")
		if tc.failed {
			t.Setenv("TEST_EXIT", "1")
		}
		input, _ := json.Marshal(map[string]any{"op": "codex-exec", "sessionEvents": tc.events, "runtime": map[string]any{"image": "test-image", "auth": map[string]any{"OPENAI_API_KEY": "fixture-key"}, "sessionTimeout": "10s"}, "payload": map[string]any{"prompt": "test", "includeMessages": tc.events}})
		var out bytes.Buffer
		response, err := invoke(context.Background(), "codex-exec", bytes.NewReader(input), &out)
		if err != nil {
			t.Fatal(err)
		}
		result := response.(codex.SessionResult)
		if result.SessionID != "safe-42" {
			t.Fatal("missing session")
		}
		if tc.events {
			if out.String() != "\x1e{\"sessionId\":\"safe-42\"}\n" || len(result.Messages) != 2 {
				t.Fatal("missing notice or messages")
			}
		} else if out.Len() != 0 || result.Report != "" || len(result.Messages) != 0 {
			t.Fatal("old request enabled new fields")
		}
		if tc.failed {
			if result.Status != "failed" || result.Decision != "" || result.Report != "" {
				t.Fatal("failed child returned success")
			}
		} else if result.Status != "completed" || result.Decision != "advance" || (tc.events && !strings.HasPrefix(result.Report, "final report")) {
			t.Fatalf("missing result: %+v", result)
		}
	}
}
