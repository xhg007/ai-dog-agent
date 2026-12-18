# 写完代码后的语言静态分析脚本。
#
# 默认快速模式：只检查 Git 中修改/新增的 Go 文件（也可显式传入文件或目录），
# 只输出建议、不改写文件：
#   gofmt -s -l            格式
#   gopls codeaction       对每个文件输出 quickfix 建议 diff
#   go fix -diff           现代化改写建议（仅受影响包）
#   go vet / staticcheck   诊断（仅受影响包）
#
# 用法：
#   .\optimize-go.ps1                         检查 Git 修改/新增的 Go 文件
#   .\optimize-go.ps1 internal\tools\x.go     检查指定文件（或目录）
#   .\optimize-go.ps1 -All                    全量：自动格式化/改写并运行测试
param(
    [switch]$All,
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$Files
)

# 强制控制台使用 UTF-8
chcp 65001 > $null
$OutputEncoding = [System.Text.Encoding]::UTF8
[Console]::InputEncoding  = [System.Text.Encoding]::UTF8
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)

# 允许从任意目录调用：后续相对路径都相对于项目根
Set-Location $PSScriptRoot
$env:CGO_ENABLED = "1"
$ErrorActionPreference = "Continue"

# 运行外部命令并统一捕获 stdout+stderr 与退出码（gopls 无建议时会写 stderr 并退出非零）
function Invoke-Capture {
    param(
        [Parameter(Mandatory = $true)][string]$Exe,
        [string[]]$ArgList = @()
    )
    $raw = & $Exe @ArgList 2>&1
    $code = $LASTEXITCODE
    $text = ($raw | Out-String).Trim()
    [pscustomobject]@{ Output = $text; ExitCode = $code }
}

if ($All) {
    Write-Host "===== 1. Format =====" -ForegroundColor Cyan
    gofmt -s -w .

    Write-Host "===== 2. Modernize =====" -ForegroundColor Cyan
    go fix ./...

    Write-Host "===== 3. Staticcheck =====" -ForegroundColor Cyan
    staticcheck ./...

    Write-Host "===== 4. Vet =====" -ForegroundColor Cyan
    go vet ./...

    Write-Host "===== 5. Test =====" -ForegroundColor Cyan
    go test ./...

    Write-Host "===== Optimization Complete =====" -ForegroundColor Green
    return
}

# ---- 收集目标 Go 文件 ----
$targets = @()
if ($Files -and $Files.Count -gt 0) {
    foreach ($p in $Files) {
        if (Test-Path -LiteralPath $p -PathType Container) {
            $targets += @(Get-ChildItem -LiteralPath $p -Recurse -File -Filter *.go | ForEach-Object { $_.FullName })
        } elseif (Test-Path -LiteralPath $p -PathType Leaf) {
            if ($p -match '\.go$') {
                $targets += (Resolve-Path -LiteralPath $p).Path
            } else {
                Write-Warning "不是 Go 文件：$p"
            }
        } else {
            Write-Warning "路径不存在：$p"
        }
    }
} else {
    $changed = @()
    $diff = Invoke-Capture git @("-c", "core.quotepath=false", "diff", "--name-only", "--diff-filter=ACMRT", "HEAD")
    if ($diff.ExitCode -eq 0) {
        $changed += @($diff.Output -split "`r?`n" | Where-Object { $_ })
    } else {
        # 仓库尚无提交：退回列出已跟踪文件
        $cached = Invoke-Capture git @("-c", "core.quotepath=false", "ls-files", "--cached", "--exclude-standard")
        if ($cached.ExitCode -eq 0) {
            $changed += @($cached.Output -split "`r?`n" | Where-Object { $_ })
        }
    }
    $untracked = Invoke-Capture git @("-c", "core.quotepath=false", "ls-files", "--others", "--exclude-standard")
    if ($untracked.ExitCode -eq 0) {
        $changed += @($untracked.Output -split "`r?`n" | Where-Object { $_ })
    }
    $targets += @($changed | Where-Object { $_ -match '\.go$' -and (Test-Path -LiteralPath $_) } |
        ForEach-Object { (Resolve-Path -LiteralPath $_).Path })
}

$root = (Get-Location).Path
$goFiles = @($targets | Sort-Object -Unique | ForEach-Object {
    [IO.Path]::GetRelativePath($root, $_).Replace('\', '/')
})
if ($goFiles.Count -eq 0) {
    Write-Host "没有需要检查的 Go 文件（可传入文件路径，或用 -All 检查全仓库）。" -ForegroundColor Yellow
    return
}
# 去重后的包目录（go vet / staticcheck / go fix 按包生效）
$pkgs = @($goFiles | ForEach-Object {
    if ($_ -match '/') { "./" + ($_ -replace '/[^/]*$', '') } else { "." }
} | Sort-Object -Unique)

Write-Host "检查 $($goFiles.Count) 个文件：" -ForegroundColor Cyan
$goFiles | ForEach-Object { Write-Host "  $_" }
$issues = @()

# ---- 1. gofmt ----
Write-Host "`n===== 1. gofmt =====" -ForegroundColor Cyan
$fmt = Invoke-Capture gofmt (@("-s", "-l") + $goFiles)
if ($fmt.Output) {
    $issues += "格式"
    foreach ($line in ($fmt.Output -split "`r?`n")) {
        Write-Host "未格式化：$line" -ForegroundColor Yellow
    }
    Write-Host "提示：gofmt -s -w $($goFiles -join ' ')" -ForegroundColor Yellow
} else {
    Write-Host "格式 OK" -ForegroundColor Green
}

# ---- 2. gopls quickfix ----
Write-Host "`n===== 2. gopls quickfix =====" -ForegroundColor Cyan
if (-not (Get-Command gopls -ErrorAction SilentlyContinue)) {
    Write-Host "未找到 gopls，跳过（go install golang.org/x/tools/gopls@latest）" -ForegroundColor Yellow
} else {
    $hasQuickfix = $false
    foreach ($f in $goFiles) {
        $r = Invoke-Capture gopls @("codeaction", "-exec", "-kind", "quickfix", "-diff", $f)
        if ($r.ExitCode -eq 0 -and $r.Output) {
            $hasQuickfix = $true
            Write-Host "--- $f" -ForegroundColor Yellow
            Write-Host $r.Output
        } elseif ($r.Output -and $r.Output -notmatch 'no matching code action') {
            Write-Warning "gopls 检查 $f 失败：$($r.Output)"
        }
    }
    if ($hasQuickfix) {
        $issues += "quickfix"
    } else {
        Write-Host "无 quickfix 建议" -ForegroundColor Green
    }
}

# ---- 3. go fix -diff ----
Write-Host "`n===== 3. go fix -diff =====" -ForegroundColor Cyan
$fix = Invoke-Capture go (@("fix", "-diff") + $pkgs)
if ($fix.Output) {
    $issues += "modernize"
    Write-Host $fix.Output -ForegroundColor Yellow
    Write-Host "提示：go fix $($pkgs -join ' ')" -ForegroundColor Yellow
} else {
    Write-Host "无需现代化改写" -ForegroundColor Green
}

# ---- 4. go vet ----
Write-Host "`n===== 4. go vet =====" -ForegroundColor Cyan
$vet = Invoke-Capture go (@("vet") + $pkgs)
if ($vet.Output) {
    $issues += "vet"
    Write-Host $vet.Output -ForegroundColor Yellow
} else {
    Write-Host "go vet OK" -ForegroundColor Green
}

# ---- 5. staticcheck ----
Write-Host "`n===== 5. staticcheck =====" -ForegroundColor Cyan
$sc = Invoke-Capture staticcheck $pkgs
if ($sc.Output) {
    $issues += "staticcheck"
    Write-Host $sc.Output -ForegroundColor Yellow
} else {
    Write-Host "staticcheck OK" -ForegroundColor Green
}

Write-Host ""
if ($issues.Count -gt 0) {
    Write-Host "检查完成，有待处理项：$($issues -join '、')" -ForegroundColor Yellow
} else {
    Write-Host "检查通过，无建议" -ForegroundColor Green
}
