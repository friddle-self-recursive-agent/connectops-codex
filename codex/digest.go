// digest.go —— fio_market 上架 digest 口径：对 README + default-scheme 计算 sha256。
package codex

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
)

// DigestFiles 对多段提交物按序计算 sha256（fio_market market-submit digest 字段口径：
// 对 README.md + examples/default-scheme.yaml 连续计算，与 scripts/selfcheck.sh 同式）。
func DigestFiles(parts ...[]byte) string {
	var h hash.Hash = sha256.New()
	for _, p := range parts {
		h.Write(p)
	}
	return hex.EncodeToString(h.Sum(nil))
}
