#!/usr/bin/env bash
# 生产构建（Linux/macOS）：运行 go tool mygo build。
# go-tree-sitter 需要 cgo（C 编译器）；数据存储为本地 SQLite，无需 DuckDB 动态库。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# 清理旧版 DuckDB 构建遗留的环境变量（CGO_* 与 duckdb_use_lib 标签），DuckDB 已移除。
unset CGO_CFLAGS CGO_LDFLAGS
if [ -n "${GOFLAGS:-}" ]; then
  GOFLAGS="$(printf '%s' "$GOFLAGS" | sed -e 's/duckdb_use_lib//g' -e 's/-tags=[[:space:]]*//g' -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')"
  if [ -n "$GOFLAGS" ]; then export GOFLAGS; else unset GOFLAGS; fi
fi
if go env GOFLAGS 2>/dev/null | grep -q duckdb_use_lib; then go env -u GOFLAGS; fi
export CGO_ENABLED=1

cd "$ROOT"
exec go tool mygo build "$@"
