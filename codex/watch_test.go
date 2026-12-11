package codex

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWatcherSyncsAuthFile watcher 单测：假 auth.json → mock cored POST 断言 name/value。
// value 断言后不回显（只在 hash 层比较，零明文落测试日志）。
func TestWatcherSyncsAuthFile(t *testing.T) {
	fakeAuth := `{"tokens":{"access_token":"AT-SECRET","account_id":"acc1"},"OPENAI_API_KEY":null}`

	var gotName string
	var gotValueHash string
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/secrets" {
			t.Errorf("path = %s, want /v1/secrets", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing bearer")
		}
		var p syncPayload
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatalf("bad json: %v", err)
		}
		gotName = p.Name
		gotValueHash = hashOf([]byte(p.Value)) // 只留 hash，不回显 value
		w.WriteHeader(200)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	home := t.TempDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, []byte(fakeAuth), 0o600); err != nil {
		t.Fatal(err)
	}

	w := NewWatcher(Config{AuthFile: authPath, CoreURL: srv.URL + "/v1/secrets", CoreToken: "test-token"})

	// 单拍 → 应回存一次
	synced, err := w.SyncOnce()
	if err != nil || !synced {
		t.Fatalf("first sync: synced=%v err=%v", synced, err)
	}
	if gotName != "codex:auth" {
		t.Errorf("secret name = %q, want codex:auth", gotName)
	}
	if want := hashOf([]byte(fakeAuth)); gotValueHash != want {
		t.Errorf("value hash mismatch: got %s want %s", gotValueHash, want)
	}
	if gotValueHash == "" || !strings.HasPrefix(gotValueHash, "a") && len(gotValueHash) != 64 {
		t.Errorf("value hash shape wrong")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}

	// 标记存在且含 last hash
	mb, err := os.ReadFile(filepath.Join(home, ".codex", ".synced-secrets"))
	if err != nil {
		t.Fatalf("marker missing: %v", err)
	}
	var m markerShape
	if err := json.Unmarshal(mb, &m); err != nil {
		t.Fatalf("marker json: %v", err)
	}
	if m.LastHash != hashOf([]byte(fakeAuth)) || m.SecretName != "codex:auth" {
		t.Errorf("marker fields wrong: %+v", m)
	}

	// 再拍：未变更 → 防重放，不再 POST
	synced, err = w.SyncOnce()
	if err != nil || synced {
		t.Fatalf("replay should be skipped: synced=%v err=%v", synced, err)
	}
	if calls != 1 {
		t.Errorf("replay caused extra POST (calls=%d)", calls)
	}

	// 变更文件 → 再次回存
	if err := os.WriteFile(authPath, []byte(fakeAuth+` `), 0o600); err != nil {
		t.Fatal(err)
	}
	if synced, err := w.SyncOnce(); err != nil || !synced {
		t.Fatalf("resync after change: synced=%v err=%v", synced, err)
	}
	if calls != 2 {
		t.Errorf("calls after change = %d, want 2", calls)
	}
}

// TestWatcherSilentOnMissing auth.json 缺席 = 静默跳过（不报错不 POST）。
func TestWatcherSilentOnMissing(t *testing.T) {
	w := NewWatcher(Config{AuthFile: filepath.Join(t.TempDir(), ".codex", "auth.json"),
		CoreURL: "http://127.0.0.1:1/v1/secrets", CoreToken: "x"})
	synced, err := w.SyncOnce()
	if synced || err != nil {
		t.Fatalf("missing file should be silent: synced=%v err=%v", synced, err)
	}
}

// TestAuthStatus 授权态探活。
func TestAuthStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	if got := AuthStatus(path); got != "missing" {
		t.Fatalf("missing file status = %q", got)
	}
	for _, test := range []struct{ name, content, want string }{
		{"malformed", "not json", "invalid"},
		{"oauth", `{"tokens":{"access_token":"fixture"},"OPENAI_API_KEY":null}`, "present"},
		{"api-key", `{"auth_mode":"apikey","OPENAI_API_KEY":"fixture-key","tokens":null}`, "present"},
		{"empty", `{"OPENAI_API_KEY":"","tokens":null}`, "invalid"},
		{"legacy", `{"OPENAI_API_KEY":{"configured":true}}`, "present"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := AuthStatus(path); got != test.want {
				t.Fatalf("status = %q, want %q", got, test.want)
			}
		})
	}
}

func TestDefaultAuthFileUsesCodexHome(t *testing.T) {
	profile := t.TempDir()
	t.Setenv("CODEX_HOME", profile)
	if got := DefaultAuthFile(); got != filepath.Join(profile, "auth.json") {
		t.Fatalf("auth path = %q, want profile auth.json", got)
	}
}

// TestAuthorizeIntervention 未授权 → input-auth-terminal 结构化干预（含 gotty URL、tmux 动作）。
func TestAuthorizeIntervention(t *testing.T) {
	c := New(Config{AuthFile: filepath.Join(t.TempDir(), ".codex", "auth.json"),
		CodexBin: "true", GottyBin: "true", GottyPort: 8765})
	w, err := c.AuthOps().Authorize()
	if err != nil {
		t.Fatal(err)
	}
	if w.Input != InputAuthTerminal {
		t.Errorf("input = %q, want %s", w.Input, InputAuthTerminal)
	}
	if w.GottyURL == "" || !strings.Contains(w.GottyURL, "8765") {
		t.Errorf("gotty url = %q", w.GottyURL)
	}
	var hasTmux bool
	for _, a := range w.Actions {
		if a.Kind == "tmux-session" && strings.Contains(a.Command, "codex-auth") && strings.Contains(a.Command, "codex login") {
			hasTmux = true
		}
	}
	if !hasTmux {
		t.Errorf("no tmux action running codex login: %+v", w.Actions)
	}
}

// TestAuthorizeInstallCLI 缺 codex CLI → install-cli 词形（#406）。
func TestAuthorizeInstallCLI(t *testing.T) {
	c := New(Config{AuthFile: filepath.Join(t.TempDir(), ".codex", "auth.json"),
		CodexBin: "definitely-not-a-real-bin-xyz"})
	w, err := c.AuthOps().Authorize()
	if err != nil {
		t.Fatal(err)
	}
	if w.Input != InputInstallCLI {
		t.Errorf("input = %q, want %s", w.Input, InputInstallCLI)
	}
	if len(w.Actions) != 1 || w.Actions[0].Command != "npm install -g @openai/codex" {
		t.Errorf("install action = %+v", w.Actions)
	}
}
