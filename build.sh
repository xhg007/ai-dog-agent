#!/usr/bin/env bash
# 生产构建（Linux/macOS）：设置 DuckDB 动态库环境后运行 go tool mygo build。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

case "$(uname -s)" in
  Linux*)  LIB_PLAT=linux; RES_PLAT=linux; LIB_NAME=libduckdb.so ;;
  Darwin*) LIB_PLAT=osx;   RES_PLAT=darwin; LIB_NAME=libduckdb.dylib ;;
  *) echo "不支持的平台: $(uname -s)" >&2; exit 1 ;;
esac

ARCH="$(go env GOARCH)"
LIB_DIR="$ROOT/libs/duckdb-shared-libs-${LIB_PLAT}-${ARCH}"
if [ ! -d "$LIB_DIR" ]; then
  echo "缺少 $LIB_DIR（需要 duckdb 动态库与头文件）" >&2
  exit 1
fi

export CGO_ENABLED=1
export CGO_CFLAGS="-I$LIB_DIR"
export CGO_LDFLAGS="-L$LIB_DIR -lduckdb"
export GOFLAGS="-tags=duckdb_use_lib"

# 平台资源：共享库随应用放到可执行文件同目录
RES_DIR="$ROOT/resources/${RES_PLAT}-${ARCH}"
mkdir -p "$RES_DIR"
cp "$LIB_DIR/$LIB_NAME" "$RES_DIR/$LIB_NAME"

if [ "$LIB_PLAT" = "linux" ]; then
  export LD_LIBRARY_PATH="$LIB_DIR:${LD_LIBRARY_PATH:-}"
else
  export DYLD_LIBRARY_PATH="$LIB_DIR:${DYLD_LIBRARY_PATH:-}"
fi

cd "$ROOT"
exec go tool mygo build "$@"
