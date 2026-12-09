#!/usr/bin/env bash
# selfcheck.sh —— 轻量自检：scheme 可解析（go test 内含 yaml parse + requires 词形）
# + watcher 单测 + vet + digest（README+scheme sha256，fio_market 上架口径）。
set -euo pipefail
cd "$(dirname "$0")/.."

echo "== go vet =="
go vet ./...

echo "== go test =="
go test ./...

echo "== digest (README.md + examples/default-scheme.yaml, sha256) =="
cat README.md examples/default-scheme.yaml | sha256sum | awk '{print $1}'

echo "selfcheck OK"
