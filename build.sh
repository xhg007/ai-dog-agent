#!/usr/bin/env bash
# 生产构建（Linux/macOS）：运行 go tool mygo build。
# go-tree-sitter 需要 cgo（C 编译器）；数据存储为本地 SQLite，无需 DuckDB 动态库。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

export CGO_ENABLED=1

cd "$ROOT"
exec go tool mygo build "$@"
