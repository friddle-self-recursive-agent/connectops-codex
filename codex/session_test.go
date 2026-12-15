package codex

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	result, err := readSession(strings.NewReader(events))
	if err != nil || result.SessionID != "fixture-thread" || result.Decision != "verified" || result.Status != "completed" || result.SuccessfulCommands != 1 || len(result.Steps) != 3 ||
		result.Steps[1].ExitCode == nil || *result.Steps[1].ExitCode != 1 {
		t.Fatalf("invalid receipt: %+v, %v", result, err)
	}
	if failed, err := readSession(strings.NewReader(`{"type":"thread.started","thread_id":"fixture-thread"}`)); err == nil || failed.SessionID != "fixture-thread" {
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
