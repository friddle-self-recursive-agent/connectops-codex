package codex

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoopbackProxyCertificate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proxy")
	if err := writeProxyTLS(dir); err != nil {
		t.Fatal(err)
	}
	bundle, err := os.ReadFile(filepath.Join(dir, "trust.pem"))
	if err != nil {
		t.Fatal(err)
	}
	server, err := os.ReadFile(filepath.Join(dir, "server.pem"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(server)
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(bundle)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if err := leaf.VerifyHostname("example.test"); err == nil {
		t.Fatal("loopback certificate unexpectedly covers a non-loopback name")
	}
}

func TestSessionReceiptRequiresThreadAndCompletedTurn(t *testing.T) {
	events := `{"type":"thread.started","thread_id":"fixture-thread"}
{"type":"item.completed","item":{"type":"command_execution","exit_code":0}}
{"type":"item.completed","item":{"type":"command_execution","exit_code":1}}
{"type":"item.completed","item":{"type":"agent_message","text":"done\n[decision:verified]"}}
{"type":"turn.completed"}`
	result, err := readSession(strings.NewReader(events), false, nil)
	if err != nil || result.SessionID != "fixture-thread" || result.Decision != "verified" || result.Status != "completed" || result.SuccessfulCommands != 1 || len(result.Steps) != 3 ||
		result.Steps[1].ExitCode == nil || *result.Steps[1].ExitCode != 1 {
		t.Fatalf("invalid receipt: %+v, %v", result, err)
	}
	if failed, err := readSession(strings.NewReader(`{"type":"thread.started","thread_id":"fixture-thread"}`), false, nil); err == nil || failed.SessionID != "fixture-thread" {
		t.Fatal("incomplete turn produced a success receipt")
	}
}

func TestToolCredentialsUsePrivateDefaultLocations(t *testing.T) {
	dir := t.TempDir()
	if err := restoreToolFiles(dir, ToolFiles{Kubeconfig: "kube-fixture", GitCredentials: "git-fixture"}); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{".kube/config", ".git-credentials", ".gitconfig"} {
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("incorrect permissions for %s: %o", file, info.Mode().Perm())
		}
	}
}

func TestSessionNoticePrecedesResult(t *testing.T) {
	in, feed := io.Pipe()
	defer feed.Close()
	notified := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		_, err := readSession(in, true, func(id string) error { notified <- id; return nil })
		done <- err
	}()
	_, _ = io.WriteString(feed, `{"type":"thread.started","thread_id":"abc-123"}`+"\n")
	select {
	case id := <-notified:
		if id != "abc-123" {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("notice was buffered")
	}
	_ = feed.Close()
	if err := <-done; err == nil {
		t.Fatal("a notice cannot complete a session")
	}
}

func TestBoundedMessageReceipt(t *testing.T) {
	var events strings.Builder
	events.WriteString(`{"type":"thread.started","thread_id":"thread_123"}
{"type":"thread.started","thread_id":"thread_123"}
{"type":"item.completed","item":{"type":"reasoning","text":"private-reasoning"}}
{"type":"item.completed","item":{"type":"command_execution","text":"private-stdout"}}
`)
	for i := 0; i < 10; i++ {
		// Worst case escaping plus an oversized final message.
		text := strings.Repeat("<", maxMessageRunes)
		if i == 9 {
			text += "\n[decision:verified]"
		}
		raw, _ := json.Marshal(text)
		events.WriteString(`{"type":"item.completed","item":{"type":"agent_message","text":` + string(raw) + "}}\n")
	}
	events.WriteString(`{"type":"turn.completed"}`)
	notices := 0
	result, err := readSession(strings.NewReader(events.String()), true, func(id string) error { notices++; return nil })
	if err != nil || notices != 1 || len(result.Messages) != 8 || result.MessagesOmitted != 3 || len(result.Summary) != 1024 || result.Report != strings.Repeat("<", maxMessageRunes) || result.Decision != "verified" {
		t.Fatalf("receipt bounds or notice: %v", err)
	}
	b, _ := json.Marshal(result)
	if len(b) > 1<<20 || strings.Contains(string(b), "private-") {
		t.Fatal("oversized or leaked raw events")
	}
	result, err = readSession(strings.NewReader(events.String()), false, nil)
	if err != nil || result.Report != "" || len(result.Messages) != 0 {
		t.Fatal("legacy client received transcripts")
	}
}

func TestRejectSessionSwitchOrBrokenCallback(t *testing.T) {
	const start = `{"type":"thread.started","thread_id":"one"}` + "\n"
	for _, id := range []string{"two", "one/invalid", ""} {
		res, err := readSession(strings.NewReader(start+`{"type":"thread.started","thread_id":"`+id+`"}`), true, nil)
		if err == nil || res.SessionID != "one" {
			t.Fatal("lost session identity")
		}
	}
	if _, err := readSession(strings.NewReader(start), true, func(id string) error { return errors.New("private-info") }); err == nil || strings.Contains(err.Error(), "private-info") {
		t.Fatal("notice failure was not isolated")
	}
}
