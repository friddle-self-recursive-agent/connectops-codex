// Package codex —— connectops-codex：OpenAI Codex CLI 工具调用域 ConnectorOps 小概念仓。
//
// 定义与实现代码同仓（connector.md 规则 12）：objects/ 目录 = WorkService/ConnectorOps
// 声明 YAML；本包 = 实现代码。与 connectops-gh 同形，但本仓**零第三方契约依赖**（go.mod 仅
// yaml.v3 用于 scheme 自检），可独立 clone/编译——与 core_system_workservice connectors
// 五方法契约的对接由宿主适配层完成（见 README「宿主适配」）。
//
// 双 face：
//   - ConnectOps：codex exec/prompt 运行面（依赖本插件提供的授权面，见 requires 声明）；
//   - AuthOps：授权编排面——检测 ~/.codex/auth.json 缺席/失效 → 产出结构化干预
//     （词形 input-auth-terminal）→ 自动拉起 tmux session（codex-auth）跑 `codex login`
//     并同 session 拉起 gotty（web 终端）→ 把 gotty URL 返回调用面（页面弹终端子页）。
//
// secret 口径（provider.md 规则 2/6 同形）：授权文件从不落明文到声明面；watcher 把
// auth.json 全文回存 cored secretstore（name=codex:auth，POST /v1/secrets），成功后留
// .synced-secrets 标记（含 last hash）防重放。
package codex

import "fmt"

// TypeName 注册名（=ConnectorOps 对象名 connectops-codex）。
const TypeName = "connectops-codex"

// Version 实现版本。
const Version = "0.1.0"

// Face 词形。
const (
	FaceConnectOps = "ConnectOps"
	FaceAuthOps    = "AuthOps"
)

// 干预词形（#406 / AuthOps 口径）。
const (
	InputAuthTerminal = "input-auth-terminal" // 需要终端授权：页面弹终端子页
	InputInstallCLI   = "install-cli"          // 缺 CLI：给安装命令
)

// Ops 集。
var Ops = []string{"codex-exec", "codex-prompt", "codex-auth-status", "codex-auth-login"}

// Connector 连接器句柄（faces 工厂）。
type Connector struct {
	cfg Config
}

// New 由声明 config 构造。
func New(cfg Config) *Connector {
	cfg.fillDefaults()
	return &Connector{cfg: cfg}
}

// Faces 声明双 face。
func (c *Connector) Faces() []string { return []string{FaceConnectOps, FaceAuthOps} }

// AuthOps 授权编排面。
func (c *Connector) AuthOps() *AuthOrchestrator { return &AuthOrchestrator{cfg: c.cfg} }

// Watcher 授权文件反向回存 watcher。
func (c *Connector) Watcher() *Watcher { return NewWatcher(c.cfg) }

// Config 连接配置（全部声明值，零明文）。
type Config struct {
	AuthFile     string // 缺省 ~/.codex/auth.json
	CodexBin     string // 缺省 codex（PATH 解析）
	GottyBin     string // 缺省 gotty
	GottyPort    int    // 缺省 8765
	TmuxSession  string // 缺省 codex-auth
	SecretName   string // 缺省 codex:auth（env CODEX_AUTH_SECRET_NAME 可覆盖）
	CoreURL      string // cored secrets 入口（env CORED_SECRETS_URL）
	CoreToken    string // bearer（env CORED_TOKEN；引用式，零明文入库）
	PollInterval int    // watcher 轮询秒数，缺省 2
}

func (c *Config) fillDefaults() {
	if c.AuthFile == "" {
		c.AuthFile = DefaultAuthFile()
	}
	if c.CodexBin == "" {
		c.CodexBin = "codex"
	}
	if c.GottyBin == "" {
		c.GottyBin = "gotty"
	}
	if c.GottyPort == 0 {
		c.GottyPort = 8765
	}
	if c.TmuxSession == "" {
		c.TmuxSession = "codex-auth"
	}
	if c.SecretName == "" {
		c.SecretName = "codex:auth"
	}
	if c.PollInterval <= 0 {
		c.PollInterval = 2
	}
}

// Describe 人话一句（market entry 用）。
func Describe() string {
	return fmt.Sprintf("connectops-codex %s：Codex CLI 运行面 + 终端授权编排（input-auth-terminal）+ auth.json 反向回存 secretstore", Version)
}
