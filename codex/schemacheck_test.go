// schemacheck_test.go —— 轻量自检：objects/ 与 examples/ 的 scheme YAML 可解析，
// requires 词形符合 #406 口径（type=cli 带 install；type=auth 带 secretRef；
// type=connectOps 的 name 必须带 github. 前缀——与 core_system_workservice
// internal/scheme/requires.go 准入规则同型）。
package codex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func repoFile(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return b
}

func TestSchemeYAMLParses(t *testing.T) {
	files := []string{
		"objects/connectops-codex.yaml",
		"examples/default-scheme.yaml",
	}
	for _, rel := range files {
		// 多文档 YAML：逐段 parse
		for i, doc := range strings.Split(string(repoFile(t, rel)), "\n---") {
			var m map[string]any
			if err := yaml.Unmarshal([]byte(doc), &m); err != nil {
				t.Fatalf("%s doc#%d: %v", rel, i, err)
			}
			if m == nil || m["apiVersion"] == nil || m["kind"] == nil {
				t.Fatalf("%s doc#%d missing apiVersion/kind", rel, i)
			}
		}
	}
}

func TestRequiresWordforms(t *testing.T) {
	// 从 default-scheme 提取 requires（词形检查与准入规则同型，不引宿主仓）
	var doc map[string]any
	if err := yaml.Unmarshal(repoFile(t, "examples/default-scheme.yaml"), &doc); err != nil {
		t.Fatal(err)
	}
	spec := doc["spec"].(map[string]any)
	reqs, ok := spec["requires"].([]any)
	if !ok || len(reqs) != 3 {
		t.Fatalf("requires missing/incomplete: %v", spec["requires"])
	}
	// 依赖树成文：codex → gotty → tmux（安装器按树一次性安装）
	var codexReq map[string]any
	for _, r := range reqs {
		m := r.(map[string]any)
		if m["type"] == "cli" && m["name"] == "codex" {
			codexReq = m
		}
	}
	if codexReq == nil {
		t.Fatal("codex cli require missing")
	}
	kids, ok := codexReq["dependsOn"].([]any)
	if !ok || len(kids) != 1 || kids[0].(map[string]any)["name"] != "gotty" {
		t.Fatalf("codex dependsOn should list gotty: %v", codexReq["dependsOn"])
	}
	gotty := kids[0].(map[string]any)
	gkids, ok := gotty["dependsOn"].([]any)
	if !ok || len(gkids) != 1 || gkids[0].(map[string]any)["name"] != "tmux" {
		t.Fatalf("gotty dependsOn should list tmux: %v", gotty["dependsOn"])
	}
	// auth_hook：secretRef 探活失败 → terminal-auth，payload=gottyUrl，SSO
	hook, ok := spec["authHook"].(map[string]any)
	if !ok {
		t.Fatal("authHook missing")
	}
	if hook["action"] != "terminal-auth" || hook["payload"] != "gottyUrl" || hook["sso"] != true {
		t.Errorf("authHook fields wrong: %v", hook)
	}
	kinds := map[string]bool{}
	for _, r := range reqs {
		m := r.(map[string]any)
		typ := m["type"].(string)
		kinds[typ] = true
		switch typ {
		case "cli":
			if m["name"] == "" || m["install"] == "" {
				t.Errorf("cli require missing name/install: %v", m)
			}
		case "auth":
			if !strings.HasPrefix(m["secretRef"].(string), "secret:") {
				t.Errorf("auth require secretRef must be secret: wordform: %v", m)
			}
		case "connectOps":
			n := m["name"].(string)
			if !strings.HasPrefix(n, "github.") {
				t.Errorf("connectOps require name must carry github. prefix: %q", n)
			}
		default:
			t.Errorf("unknown require type %q", typ)
		}
	}
	for _, want := range []string{"cli", "auth", "connectOps"} {
		if !kinds[want] {
			t.Errorf("requires missing type %s", want)
		}
	}
}

// TestDigestStable README+scheme digest 可复现（fio_market 上架 digest 口径）。
func TestDigestStable(t *testing.T) {
	h1 := DigestFiles(repoFile(t, "README.md"), repoFile(t, "examples/default-scheme.yaml"))
	h2 := DigestFiles(repoFile(t, "README.md"), repoFile(t, "examples/default-scheme.yaml"))
	if h1 == "" || h1 != h2 {
		t.Fatalf("digest unstable: %s vs %s", h1, h2)
	}
}
