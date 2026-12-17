# 强制控制台使用 UTF-8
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

# go-tree-sitter 需要 cgo（C 编译器）；不再依赖 DuckDB，无需 -tags 或共享库。
$env:CGO_ENABLED = "1"

go tool mygo dev @args
