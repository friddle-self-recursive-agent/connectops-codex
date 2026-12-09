// watch.go —— 授权文件反向回存 secretstore（内置 watcher，轮询 2s）。
//
// 监控 ~/.codex/auth.json：文件出现/变更 → 读全文 → POST 到 cored
// `POST /v1/secrets`（JSON {"name":"codex:auth","value":"<auth.json 全文>"}）→
// 成功后在 auth.json 同目录留 .synced-secrets 标记（含 last hash）防重放。
// 环境变量可配置：CODEX_AUTH_SECRET_NAME / CORED_SECRETS_URL / CORED_TOKEN。
package codex

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// env 覆盖口径（声明值优先，env 兜底可覆盖——与 provider.md 引用式取值同纪律）。
func (c Config) effective() Config {
	if v := os.Getenv("CODEX_AUTH_SECRET_NAME"); v != "" {
		c.SecretName = v
	}
	if v := os.Getenv("CORED_SECRETS_URL"); v != "" {
		c.CoreURL = v
	}
	if v := os.Getenv("CORED_TOKEN"); v != "" {
		c.CoreToken = v
	}
	return c
}

// markerName 防重放标记文件名（与 auth.json 同目录）。
const markerName = ".synced-secrets"

// hashOf 内容 sha256 hex。
func hashOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// markerShape .synced-secrets 标记内容。
type markerShape struct {
	SecretName string `json:"secretName"`
	LastHash   string `json:"lastHash"`
	SyncedAt   string `json:"syncedAt"`
}

// Watcher 授权文件回存 watcher。
type Watcher struct {
	cfg     Config
	LastErr error // 最近一次失败（Loop 内更新，外部只读参考）
}

// NewWatcher 构造（env 覆盖在此生效）。
func NewWatcher(cfg Config) *Watcher {
	cfg.fillDefaults()
	return &Watcher{cfg: cfg.effective()}
}

// syncPayload cored POST /v1/secrets 请求体。
type syncPayload struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// SyncOnce 单拍：auth.json 存在、内容 hash ≠ 标记 last hash → 回存 → 落标记。
// 返回 synced=true 表示本次真的回存了；文件缺席=静默跳过（synced=false, err=nil）。
func (w *Watcher) SyncOnce() (bool, error) {
	cfg := w.cfg
	raw, err := os.ReadFile(cfg.AuthFile)
	if err != nil {
		return false, nil // 缺席=静默（授权干预是 AuthOps face 的事）
	}
	if len(raw) == 0 {
		return false, nil
	}
	sum := hashOf(raw)

	markerPath := filepath.Join(filepath.Dir(cfg.AuthFile), markerName)
	if m, err := readMarker(markerPath); err == nil && m.LastHash == sum && m.SecretName == cfg.SecretName {
		return false, nil // 未变更，防重放
	}

	body, err := json.Marshal(syncPayload{Name: cfg.SecretName, Value: string(raw)})
	if err != nil {
		return false, err
	}
	if cfg.CoreURL == "" {
		return false, fmt.Errorf("CORED_SECRETS_URL 未配置——无法回存 secretstore")
	}
	code, _, err := postJSON(cfg.CoreURL, cfg.CoreToken, body)
	if err != nil {
		return false, err
	}
	if code < 200 || code >= 300 {
		return false, fmt.Errorf("cored POST /v1/secrets http %d", code)
	}

	m := markerShape{SecretName: cfg.SecretName, LastHash: sum, SyncedAt: time.Now().UTC().Format(time.RFC3339)}
	mb, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(markerPath, mb, 0o600); err != nil {
		return true, fmt.Errorf("回存成功但写标记失败：%w", err)
	}
	return true, nil
}

// Loop 常驻轮询（interval 秒，缺省 2）；forever=false 时单轮即返（测试用）。
func (w *Watcher) Loop(forever bool) {
	interval := time.Duration(w.cfg.PollInterval) * time.Second
	for {
		if _, err := w.SyncOnce(); err != nil {
			w.LastErr = err
		} else {
			w.LastErr = nil
		}
		if !forever {
			return
		}
		time.Sleep(interval)
	}
}

func readMarker(path string) (markerShape, error) {
	var m markerShape
	b, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(b, &m)
	return m, err
}
