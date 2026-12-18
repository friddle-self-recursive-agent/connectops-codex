package codex

import (
	"encoding/json"
	"testing"
)

func TestMessageCannotSelectWorkspace(t *testing.T) {
	var r SessionRuntime
	if err := json.Unmarshal([]byte(`{"exportDir":"/tmp/untrusted","ExportDir":"/tmp/untrusted"}`), &r); err != nil || r.ExportDir != "" {
		t.Fatal("runtime payload selected host directory")
	}
}
