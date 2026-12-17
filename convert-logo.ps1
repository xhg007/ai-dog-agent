# 更换应用图标：把 SVG 渲染为 resources/icon.png（1024×1024，MyGo 构建时自动生成各平台图标）。
# 依赖：ImageMagick（magick）。
param(
    [string]$Svg = "logo.svg",
    [int]$Size = 1024
)

chcp 65001 > $null
$OutputEncoding = [System.Text.Encoding]::UTF8
[Console]::InputEncoding  = [System.Text.Encoding]::UTF8
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)

Set-Location $PSScriptRoot

if (-not (Get-Command magick -ErrorAction SilentlyContinue)) {
    Write-Error "未找到 ImageMagick（magick）。请先安装 ImageMagick 后重试。"
    exit 1
}
if (-not (Test-Path $Svg)) {
    Write-Error "找不到 SVG 文件：$Svg"
    exit 1
}

$svgPath = (Resolve-Path $Svg).Path
New-Item -ItemType Directory -Force resources | Out-Null
magick -background none -density 384 "$svgPath" -resize "${Size}x${Size}" "resources\icon.png"
if ($LASTEXITCODE -ne 0) {
    Write-Error "图标转换失败（exit $LASTEXITCODE）"
    exit $LASTEXITCODE
}
Write-Output "已生成 resources\icon.png（${Size}x${Size}）"
