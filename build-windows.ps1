# 构建 Windows 版（MyGo 原生 UI）。
#
# 统计与追踪数据使用本地 SQLite（modernc.org/sqlite 纯 Go 驱动），不再依赖 DuckDB 动态库。
# go-tree-sitter 仍需要 cgo（C 编译器）。
#
# -skip-installer 只生成可执行文件；需要 NSIS 安装包时去掉该参数。

chcp 65001 > $null
$OutputEncoding = [System.Text.Encoding]::UTF8
[Console]::InputEncoding  = [System.Text.Encoding]::UTF8
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)

# 允许从任意目录调用：后续相对路径都相对于项目根
Set-Location $PSScriptRoot

# 清理旧版 DuckDB 构建遗留的环境变量（旧脚本会设置 CGO_CFLAGS / CGO_LDFLAGS 与
# libs\duckdb-shared-libs-* 的 PATH 项，go env 里也可能留着 duckdb_use_lib 标签；
# DuckDB 已移除，这些参数会让链接器去找不存在的 -lduckdb）。
Remove-Item Env:CGO_CFLAGS -ErrorAction SilentlyContinue
Remove-Item Env:CGO_LDFLAGS -ErrorAction SilentlyContinue
if ($env:GOFLAGS) {
    $flags = @($env:GOFLAGS -split '\s+' | Where-Object { $_ -and $_ -notmatch 'duckdb_use_lib' })
    if ($flags.Count -gt 0) { $env:GOFLAGS = $flags -join ' ' } else { Remove-Item Env:GOFLAGS -ErrorAction SilentlyContinue }
}
if ($env:PATH -match 'duckdb-shared-libs') {
    $env:PATH = (@($env:PATH -split ';') | Where-Object { $_ -and $_ -notmatch 'duckdb-shared-libs' }) -join ';'
}
if ((go env GOFLAGS) -match 'duckdb_use_lib') { go env -u GOFLAGS | Out-Null }

$env:CGO_ENABLED = "1"

go tool mygo build -skip-installer @args
if ($LASTEXITCODE -ne 0) {
    Write-Error "构建失败（exit $LASTEXITCODE）"
    exit $LASTEXITCODE
}
Write-Output "已构建 build\windows-amd64\ai-dog-agent.exe"
