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

$env:CGO_ENABLED = "1"

go tool mygo build -skip-installer @args
if ($LASTEXITCODE -ne 0) {
    Write-Error "构建失败（exit $LASTEXITCODE）"
    exit $LASTEXITCODE
}
Write-Output "已构建 build\windows-amd64\ai-dog-agent.exe"
