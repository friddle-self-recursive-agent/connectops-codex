# connectops-codex

OpenAI Codex CLI 工具调用域 ConnectorOps 小概念仓——**定义与实现代码同仓**（connector.md 规则 12），与 [connectops-gh](https://github.com/friddle-self-recursive-agent/connectops-gh) 同形。零第三方契约依赖（go.mod 仅 yaml.v3），可独立 clone/编译。

## 功能

- **双 face**：`ConnectOps`（codex-exec / codex-prompt 运行面）+ `AuthOps`（授权编排面）。
- **AuthOps 登录编排**：检测 `~/.codex/auth.json` 缺席/失效 → 产出「需要终端授权」的结构化干预（词形 `input-auth-terminal`）→ **auth_hook 自动弹出授权**（自动拉起 tmux session `codex-auth` 跑 `codex login`，同 session 拉起 gotty 监听本地端口，终端子页 URL 作为 payload 推给页面/对话面，前端弹终端弹窗）。
- **授权文件反向回存**：内置 watcher（轮询 2s）监控 auth.json，出现/变更即 POST 到 cored `POST /v1/secrets`（`{"name":"codex:auth","value":"<auth.json 全文>"}`），成功后在同目录留 `.synced-secrets` 标记（含 last hash）防重放。
- **缺 CLI 引导**（#406 install-cli 词形）：`npm install -g @openai/codex`；gotty 由插件自动从 [sorenisanerd/gotty](https://github.com/sorenisanerd/gotty/releases) 拉 linux amd64 单二进制。

## 安装

```bash
# codex CLI（#406 引导词形；没装时插件干预里也带这条）
npm install -g @openai/codex
# tmux（gotty 会话宿主，依赖树 optional）
apt-get install -y tmux   # 或 brew install tmux
# gotty：可自装，或交给插件自动拉取（linux amd64）
#   下载源：https://github.com/sorenisanerd/gotty/releases/download/v1.5.0/gotty_1.5.0_linux_amd64.tar.gz
```

依赖树安装（安装器按 requires 树一次性安装，回执逐项列出）：

```
codex（cli, must）
├── gotty（cli, optional——codex 的传递依赖：终端授权子页用）
│     └── tmux（cli, optional——gotty 会话宿主）
auth: codex-auth（secretRef, must——SSO：一次授权全部 codex 系 ops 共享）
connectOps: connectops-codex（must——codex 运行的授权面）
```

## 授权流程

```
 ┌────────┐   探活 secret:codex/auth / ~/.codex/auth.json   ┌─────────────┐
 │ codex  │ ──────────────────────────────────────────────▶ │   AuthOps   │
 │  ops   │                                                │ (auth_hook) │
 └────────┘                                                └──────┬──────┘
   ▲  ▲              失效/缺席                                      │ 自动拉起
   │  │                  │                                        ▼
   │  │                  ▼                              tmux(codex-auth)
   │  │        input-auth-terminal 干预                  ├─ codex login   ← 用户人工在终端完成
   │  └────── payload=gottyUrl ── 页面弹终端弹窗 ◀───────└─ gotty :8765?token=…
   │                                                            │
   │                    授权成功，auth.json 出现/变更             │ watcher（轮询 2s）
   │                                                            ▼
   └───────────── 同一凭据面（SSO）◀── secret:codex/auth ◀── cored POST /v1/secrets
                                                                 + .synced-secrets 标记（防重放）
```

1. **检测**：`codex-auth-status`（missing / invalid / present）。
2. **自动弹出授权（auth_hook）**：触发条件 = `secretRef`（`secret:codex/auth`）探活失败；动作 = `terminal-auth`（自动拉 tmux + gotty）；payload = `gottyUrl` → 页面/对话面据此弹终端弹窗。缺 codex CLI 时降级为 `install-cli` 词形（`npm install -g @openai/codex`）。
3. **人工登录**：用户在 gotty 终端子页里完成 `codex login`——插件不代跑交互登录。
4. **回存**：watcher 检测到 auth.json 出现/变更 → 全文 POST 到 cored secretstore（name=`codex:auth`）→ 落 `.synced-secrets` 标记（last hash）。
5. **SSO 授权一次语义**：`secret:codex/auth` 探活通过后，auth Hook 向**全部依赖本 connectOps 的 ops**（codex-exec / codex-prompt / …）提供同一凭据面——授权一次，所有 codex 系 ops 共享，不再逐 op 重复授权。scheme 里所有 op 的 requires 复用同一 `secretRef` 表达。

watcher 环境变量（声明值可被 env 覆盖）：

```bash
CODEX_AUTH_SECRET_NAME=codex:auth
CORED_SECRETS_URL=http://<cored-host>:<port>/v1/secrets
CORED_TOKEN=<bearer>          # 引用式取值，零明文入库
```

## 远程会话和报告

`codex-exec` 和 `codex-prompt` 默认只向标准输出写一份 JSON 回执。调用方在输入信封顶层传入 `sessionEvents: true` 时，连接器收到 `thread.started` 即发送一条以 RS 字节开头、以换行结束的 `{"sessionId":"…"}`。只接受同一会话，最终状态以回执为准。`runtime.sessionTimeout` 使用 Go 时长格式，缺省为 15 分钟。

`payload.includeMessages: true` 会返回最近八条助手消息，每条最多 16000 个字符。`messagesOmitted` 记录截断或移除的次数。成功时 `report` 保存最后一条助手消息，`summary` 仍限制为 1024 个字符。工具参数、命令输出与推理事件不进入消息列表。失败时保留已建立的会话标识，清除成功判定与报告。

## 快速自检

```bash
scripts/selfcheck.sh   # go vet + go test（含 scheme 可解析 / watcher 单测）+ digest
```

```bash
go build ./cmd/codex-ops ./cmd/codex-auth-watch
./codex-ops auth-status
./codex-ops auth-login     # 打印 input-auth-terminal 干预 JSON（含 gottyUrl payload）
```

## 宿主适配

本仓零契约依赖；与 core_system_workservice `connectors.OpsConnector` 五方法契约的对接由宿主适配层完成（faces 声明见 `objects/connectops-codex.yaml`，requires/auth_hook 词形与 `internal/scheme/requires.go` 准入规则同型）。

## secret 口径

通过 `connector-install` 安装 `service.yaml` 中的 CLI 和对象声明。先构建 `Dockerfile` 中固定版本的 Codex chroot 镜像，再由 ConnectorOps 的 `config.chrootImage` 指定镜像。执行节点的 Agent 引用模型 Provider，并可通过 `spec.proxyProvider` 引用全局 `type: proxy` Provider。

运行时把 Provider 解析出的授权文件随标准 CLI 信封的私有 `runtime` 字段传入进程。Connector 在每次会话中使用非 root 用户和只读容器根文件系统，以文件方式恢复 Codex、Git 和 Kubernetes 授权。问答操作的工作目录以只读方式挂载。代理出口通过会话专有 Unix socket 接入。Docker 执行宿主提供镜像和容器隔离。

授权文件与 token 一律引用式取值（env / secretstore），声明面零明文；watcher 回存 value 只在内存/请求体中出现，单测在 hash 层断言、不回显。

### API Key 账号

Provider 也可以是一个 API Key 账号：`runtime.auth` 传 `{"apiKey": "...", "baseUrl": "https://<模型服务>/v1"}`（与 bearer Provider 的运行时信封同形），而不是登录文件。此时连接器：

- 不写 `auth.json`，只为本次会话写一条 `model_providers` 配置（`wire_api = "responses"`、`requires_openai_auth = false`、`env_key` 指向子进程环境变量），密钥经 `docker run --env <变量名>` 由 CLI 自身环境透传，不进参数列表，也不落任何文件；
- 只把模型请求发往声明的 `baseUrl`。声明了代理出口（`runtime.proxy`）时会话代理照旧经 Unix socket 接入，但上游是声明的模型源而不是 OpenAI 登录来源；未声明代理时容器直接连 `baseUrl`；
- `baseUrl` 只接受不含用户信息、查询串和片段的 HTTPS 地址，密钥不得含换行，否则会话拒绝启动。

一个连接器同一时间只用一种授权方式，由宿主的 `agentAuthScheme` 与 Provider 的 `auth.scheme` 共同决定。

## 已知限制

- gotty 自动拉取仅支持 linux amd64；其他平台需手动安装。
- watcher 为轮询（2s 缺省），非 inotify。
- 干预里的 gotty 默认绑本机端口 8765（token 随机）；跨机访问需自行加反代/TLS。
- 真实 `codex login` 由用户人工完成，本插件不代跑。

## 目录

```
codex/                      实现（双 face、AuthOps 编排、watcher、digest、scheme 自检测试）
cmd/codex-auth-watch/       回存 watcher 常驻入口（--once 单拍验收）
cmd/codex-ops/              auth-status / auth-login 命令行入口
objects/                    WorkService/ConnectorOps 声明 YAML（含 authHook 声明）
examples/default-scheme.yaml 安装后的声明形态示例（requires 依赖树 + auth_hook + SSO）
scripts/selfcheck.sh        轻量自检（vet + test + digest）
```

## License

Apache-2.0

### 工作流 Agent 的配置与上下文

`ConnectorOps/global/connectops-codex` 声明执行通道与组件配置，`ConnectorScheme/global/connectops-codex` 声明调用协议。Agent 的 `spec.defaultProvider` 选择 Provider，模型优先使用 Workflow 节点的 `model`，再使用 Provider 的 `spec.config.defaultModel`。

工作流根据节点的 `contextPassing.fields` 组装调用上下文。运行详情保留送给 Codex 的 prompt、上下文、已选 Provider、模型与会话回执。连接器鉴权文件和工具凭据由运行时解析。
