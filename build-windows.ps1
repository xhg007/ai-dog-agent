# 构建 Windows 版（MyGo 原生 UI + DuckDB 动态库模式）。
#
# 为什么用动态库：静态预构建库（windows_amd64_mingw）下 INSTALL vss 会原生崩溃；
# 动态链接 duckdb.dll（DuckDB 2.0.1）后 vss 的 INSTALL/LOAD/HNSW 均已验证可用。
#
# 前置：libs/duckdb-shared-libs-windows-amd64 内有 duckdb.dll / duckdb.lib / duckdb.h。
# 该目录不入仓（.gitignore），需要从发布包或 go-duckdb-demo 复制。

chcp 65001 > $null
$OutputEncoding = [System.Text.Encoding]::UTF8
[Console]::InputEncoding  = [System.Text.Encoding]::UTF8
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)

# 允许从任意目录调用：后续相对路径都相对于项目根
Set-Location $PSScriptRoot

$libDir = (Resolve-Path ".\libs\duckdb-shared-libs-windows-amd64" -ErrorAction Stop).Path
$env:CGO_ENABLED = "1"
$env:CGO_CFLAGS = "-I$libDir"
$env:CGO_LDFLAGS = "-L$libDir -lduckdb"
$env:PATH = "$libDir;$env:PATH"
$env:GOFLAGS = "-tags=duckdb_use_lib"

# 平台资源：随应用分发到 exe 同目录
$resDir = Join-Path $PSScriptRoot "resources\windows-amd64"
New-Item -ItemType Directory -Force $resDir | Out-Null
Copy-Item (Join-Path $libDir "duckdb.dll") (Join-Path $resDir "duckdb.dll") -Force

# -skip-installer 只生成可执行文件；需要 NSIS 安装包时去掉该参数
go tool mygo build -skip-installer @args
if ($LASTEXITCODE -ne 0) {
    Write-Error "构建失败（exit $LASTEXITCODE）"
    exit $LASTEXITCODE
}
Write-Output "已构建 build\windows-amd64\ai-dog-agent.exe（duckdb.dll 已随平台资源放入应用目录）"
