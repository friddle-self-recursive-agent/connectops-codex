#!/usr/bin/env bash
# selfcheck.sh —— 轻量自检：scheme 可解析（go test 内含 yaml parse + requires 词形）
# + watcher 单测 + vet + digest（README+scheme sha256，fio_market 上架口径）。
set -euo pipefail
cd "$(dirname "$0")/.."

echo "== go vet =="
go vet ./...

echo "== go test =="
go test ./...

echo "== entrypoint build and smoke =="
smoke_dir=$(mktemp -d)
trap 'rm -rf "$smoke_dir"' EXIT
go build -o "$smoke_dir/" ./cmd/codex-ops ./cmd/codex-auth-watch
for bin in codex gotty; do
  printf '#!/bin/sh\nexit 0\n' > "$smoke_dir/$bin"
  chmod +x "$smoke_dir/$bin"
done
auth_file="$smoke_dir/nonexistent-auth.json"
status=$("$smoke_dir/codex-ops" auth-status --auth-file "$auth_file")
[[ "$status" == '{"status":"missing"}' ]]
intervention=$(PATH="$smoke_dir" "$smoke_dir/codex-ops" auth-login --auth-file "$auth_file")
[[ "$intervention" == *'"input":"input-auth-terminal"'* ]]
[[ "$intervention" == *'"gottyUrl":"http://127.0.0.1:'* ]]
synced=$("$smoke_dir/codex-auth-watch" --once --auth-file "$auth_file")
[[ "$synced" == '{"synced":false}' ]]

echo "== digest (README.md + examples/default-scheme.yaml, sha256) =="
cat README.md examples/default-scheme.yaml | sha256sum | awk '{print $1}'

echo "selfcheck OK"
