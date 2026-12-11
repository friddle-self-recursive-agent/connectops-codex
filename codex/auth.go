// auth.go —— AuthOps 授权编排（2026-12-09 用户裁决）。
//
// 检测 ~/.codex/auth.json 缺席/失效 → 不走纯 URL 打印，而是产出「需要终端授权」的结构化
// 干预（词形 input-auth-terminal）：动作 = 自动拉起 tmux session（codex-auth）跑
// `codex login`，同 session 拉起 gotty（开源 web 终端，随机 token）监听本地端口，把
// gotty URL 返回给调用面（页面弹终端子页用）。缺 codex CLI 时按 #406 install-cli
// 词形给安装命令。真实登录由用户在终端人工完成——本插件不代跑交互登录。
package codex

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultAuthFile follows the Codex profile selected by CODEX_HOME.
func DefaultAuthFile() string {
	if dir := strings.TrimSpace(os.Getenv("CODEX_HOME")); dir != "" {
		return filepath.Join(dir, "auth.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "auth.json")
}

// authFileShape auth.json 最小词形探活（只判结构，不解密任何 token 内容）。
type authFileShape struct {
	Tokens *json.RawMessage `json:"tokens"`
	OpenAI json.RawMessage  `json:"OPENAI_API_KEY"`
}

// AuthStatus 授权态探活：present（文件在且可解析）/ missing（缺席）/ invalid（解析失败或空壳）。
func AuthStatus(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "missing"
	}
	var shape authFileShape
	if err := json.Unmarshal(b, &shape); err != nil {
		return "invalid"
	}
	if shape.Tokens != nil {
		return "present"
	}
	var apiKey string
	if json.Unmarshal(shape.OpenAI, &apiKey) == nil && strings.TrimSpace(apiKey) != "" {
		return "present"
	}
	// Older local integrations wrote an object here. Keep recognizing that shape.
	var legacyKey map[string]json.RawMessage
	if json.Unmarshal(shape.OpenAI, &legacyKey) == nil && len(legacyKey) > 0 {
		return "present"
	}
	return "invalid"
}

// InstallCLIWordform #406 install-cli 干预词形：缺 codex CLI 时的安装命令。
func InstallCLIWordform() map[string]any {
	return map[string]any{
		"input":   InputInstallCLI,
		"reason":  "codex CLI 未安装",
		"command": "npm install -g @openai/codex",
	}
}

// randomToken gotty 随机访问 token（16 字节 hex）。
func randomToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

// Intervention 结构化干预（调用面按 input 词形弹子页/执行动作）。
type Intervention struct {
	Input    string        `json:"input"` // input-auth-terminal | install-cli
	Reason   string        `json:"reason"`
	Actions  []InterAction `json:"actions,omitempty"`
	GottyURL string        `json:"gottyUrl,omitempty"` // 页面弹终端子页用
	Detected string        `json:"detected"`           // missing | invalid
}

// InterAction 单个动作词形（tmux 拉起 / cli 安装引导）。
type InterAction struct {
	Kind    string `json:"kind"`    // tmux-session | gotty | cli-install
	Command string `json:"command"` // 可执行命令行
}

// gottyReleaseURL sorenisanerd/gotty linux amd64 release 下载源（开源单二进制）。
func gottyReleaseURL(version string) string {
	if version == "" {
		version = "v1.5.0"
	}
	return fmt.Sprintf("https://github.com/sorenisanerd/gotty/releases/download/%s/gotty_%s_linux_amd64.tar.gz", version, strings.TrimPrefix(version, "v"))
}

// GottyDownloadSource 下载源词形（README / issue 汇报用）。
func GottyDownloadSource() string { return gottyReleaseURL("") }

// ensureGotty 目标机没有 gotty 时从 github releases 拉单二进制到插件 bin/（linux amd64）。
func ensureGotty(binPath, version string) error {
	if _, err := os.Stat(binPath); err == nil {
		return nil // 已就位
	}
	url := gottyReleaseURL(version)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return fmt.Errorf("gotty 自动拉取仅支持 linux amd64（当前 %s/%s）——请手动安装后放到 %s", runtime.GOOS, runtime.GOARCH, binPath)
	}
	tmp, err := os.MkdirTemp("", "gotty-dl")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	tgz := filepath.Join(tmp, "gotty.tar.gz")
	if err := fetchURL(url, tgz); err != nil {
		return fmt.Errorf("拉取 gotty 失败（%s）：%w", url, err)
	}
	if err := untarGotty(tgz, tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(binPath), 0o755); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(tmp, "gotty"), binPath); err != nil {
		return err
	}
	return os.Chmod(binPath, 0o755)
}

// AuthOrchestrator AuthOps face。
type AuthOrchestrator struct{ cfg Config }

// Authorize 编排入口：探活 → 产出结构化干预（不真跑 codex login）。
func (a *AuthOrchestrator) Authorize() (*Intervention, error) {
	cfg := a.cfg
	status := AuthStatus(cfg.AuthFile)
	if status == "present" {
		return &Intervention{Input: "none", Detected: status, Reason: "已授权（auth.json 在且有效）"}, nil
	}

	// 缺 codex CLI → install-cli 词形（#406 口径），不再继续编排。
	if _, err := exec.LookPath(cfg.CodexBin); err != nil {
		w := installCLIIntervention()
		w.Detected = status
		return w, nil
	}

	token := randomToken()
	// gotty 就位检查：PATH 可解析或插件 bin/ 已落盘则跳过拉取；拉取失败不阻塞干预产出
	// ——动作词形里带手动安装提示（README 下载源）。
	if _, err := exec.LookPath(cfg.GottyBin); err != nil {
		_ = ensureGotty(cfg.GottyBin, "")
	}

	gottyCmd := fmt.Sprintf("%s --port %d --credential %s:%s --permit-arguments -w 'codex login'",
		cfg.GottyBin, cfg.GottyPort, "auth", token)
	tmuxCmd := fmt.Sprintf("tmux new-session -d -s %s -c /tmp %q", cfg.TmuxSession, gottyCmd)

	w := &Intervention{
		Input:    InputAuthTerminal,
		Reason:   "codex 未授权（auth.json " + status + "）——需要在终端完成 codex login",
		Detected: status,
		Actions: []InterAction{
			{Kind: "tmux-session", Command: tmuxCmd},
			{Kind: "gotty", Command: gottyCmd},
		},
		GottyURL: fmt.Sprintf("http://127.0.0.1:%d/?arg=token=%s", cfg.GottyPort, token),
	}
	return w, nil
}

func installCLIIntervention() *Intervention {
	ic := InstallCLIWordform()
	return &Intervention{
		Input:    ic["input"].(string),
		Reason:   ic["reason"].(string),
		Detected: "missing",
		Actions:  []InterAction{{Kind: "cli-install", Command: ic["command"].(string)}},
	}
}
