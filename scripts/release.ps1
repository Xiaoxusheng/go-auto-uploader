<#
.SYNOPSIS
    Go Auto Uploader 标准化 SemVer 发版脚本（Windows PowerShell 5.1 / 7+）
.DESCRIPTION
    统一管理版本号递增、CHANGELOG 校验、质量门禁（gofmt/vet/test/交叉编译）、
    隐私红线扫描、附注 Tag 创建与远端推送（自动触发 GitHub Actions Release）。
.EXAMPLE
    # 演练模式：自动升 MINOR 并预览即将执行的全部动作（不改 Tag、不推送）
    .\scripts\release.ps1 -Bump minor -DryRun

    # 自动升 PATCH 发版（如 v2.6.0 -> v2.6.1）
    .\scripts\release.ps1 -Bump patch

    # 显式指定版本号发版，并从上次 Tag 自动生成 CHANGELOG 草稿
    .\scripts\release.ps1 -Version v2.6.0

    # 自动追加 CHANGELOG 分类草稿（需先提交或审阅后再正式发版）
    .\scripts\release.ps1 -Bump minor -AutoChangelog -DryRun
#>

[CmdletBinding()]
param(
    [ValidateSet('major', 'minor', 'patch')]
    [string]$Bump,

    [string]$Version,

    [string]$PreRelease = '',

    [string]$Remote = 'origin',

    [string]$Branch = 'main',

    [switch]$AllowBranch,

    [switch]$AutoChangelog,

    [switch]$SkipChecks,

    [switch]$NoPush,

    [switch]$DryRun,

    [switch]$UseHTTPS
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Write-Step([string]$msg) {
    Write-Host "`n==> $msg" -ForegroundColor Cyan
}

function Write-Ok([string]$msg) {
    Write-Host "  [OK] $msg" -ForegroundColor Green
}

function Write-WarnMsg([string]$msg) {
    Write-Host "  [WARN] $msg" -ForegroundColor Yellow
}

function Fail([string]$msg) {
    Write-Host "`n[ERROR] $msg" -ForegroundColor Red
    exit 1
}

function Parse-SemVer([string]$tag) {
    if ([string]::IsNullOrWhiteSpace($tag)) {
        return $null
    }
    $m = [regex]::Match($tag.Trim(), '^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z.-]+))?$')
    if (-not $m.Success) {
        return $null
    }
    return [pscustomobject]@{
        Tag   = $m.Value
        Major = [int]$m.Groups[1].Value
        Minor = [int]$m.Groups[2].Value
        Patch = [int]$m.Groups[3].Value
        Pre   = if ($m.Groups[4].Success) { $m.Groups[4].Value } else { '' }
    }
}

function Compare-SemVer($a, $b) {
    if ($a.Major -ne $b.Major) { if ($a.Major -gt $b.Major) { return 1 } else { return -1 } }
    if ($a.Minor -ne $b.Minor) { if ($a.Minor -gt $b.Minor) { return 1 } else { return -1 } }
    if ($a.Patch -ne $b.Patch) { if ($a.Patch -gt $b.Patch) { return 1 } else { return -1 } }
    if ($a.Pre -eq '' -and $b.Pre -ne '') { return 1 }
    if ($a.Pre -ne '' -and $b.Pre -eq '') { return -1 }
    return [string]::CompareOrdinal([string]$a.Pre, [string]$b.Pre)
}

function Get-GitRemoteTarget([string]$remoteName, [bool]$useHttps) {
    $url = "$(git remote get-url $remoteName 2>$null)".Trim()
    if (-not $url) {
        Fail "未找到远端仓库 '$remoteName'"
    }
    if (-not $useHttps -and $url -match '^https://github\.com/([^/]+/[^/]+?)(?:\.git)?$') {
        return "git@github.com:$($Matches[1]).git"
    }
    return $url
}

function Invoke-GitNet([string[]]$gitArgs) {
    if (-not $UseHTTPS -and (Test-Path 'C:\Windows\System32\OpenSSH\ssh.exe')) {
        & git -c 'core.sshCommand=C:/Windows/System32/OpenSSH/ssh.exe' @gitArgs
    } else {
        & git @gitArgs
    }
    if ($LASTEXITCODE -ne 0) {
        Fail "git 命令失败: git $($gitArgs -join ' ')"
    }
}

# 定位仓库根目录
$repoRoot = "$(git rev-parse --show-toplevel 2>$null)".Trim()
if (-not $repoRoot) {
    Fail '当前目录不是 Git 仓库'
}
Set-Location $repoRoot

if (-not $Bump -and -not $Version) {
    Fail '请指定 -Bump <major|minor|patch> 或 -Version <vX.Y.Z>'
}
if ($Bump -and $Version) {
    Fail '-Bump 与 -Version 不可同时指定，请二选一'
}

Write-Step '1. 检查分支与工作区状态'
$curBranch = "$(git rev-parse --abbrev-ref HEAD)".Trim()
if ($curBranch -eq 'HEAD') {
    Fail '当前处于分离头指针（detached HEAD），请先切换到目标分支'
}
if (-not $AllowBranch -and $curBranch -ne $Branch) {
    Fail "当前分支为 '$curBranch'，规范默认仅在 '$Branch' 分支发版（如确需在其他分支发版请加 -AllowBranch）"
}
Write-Ok "当前分支: $curBranch"

& git diff --quiet
if ($LASTEXITCODE -ne 0) {
    Fail '工作区存在未提交的已跟踪文件改动，请先按规范提交后再发版'
}
& git diff --cached --quiet
if ($LASTEXITCODE -ne 0) {
    Fail '暂存区存在未提交改动，请先完成提交后再发版'
}
Write-Ok '已跟踪工作区与暂存区干净'

Write-Step '2. 同步远端标签并计算目标版本号'
$remoteTarget = Get-GitRemoteTarget -remoteName $Remote -useHttps ([bool]$UseHTTPS)
if (-not $NoPush) {
    Invoke-GitNet @('fetch', '--tags', $remoteTarget, "${curBranch}:refs/remotes/${Remote}/${curBranch}")
    $behind = [int](git rev-list --count "HEAD..refs/remotes/${Remote}/${curBranch}" 2>$null)
    if ($behind -gt 0) {
        Fail "本地分支落后 ${Remote}/${curBranch} 共 $behind 个提交，请先同步后再发版"
    }
    Write-Ok "已同步远端标签与 ${Remote}/${curBranch}（本地未落后）"
}

$allTags = @(git tag -l 'v*' --sort=-v:refname | Where-Object { $_ -and (Parse-SemVer $_) })
$latestTag = if ($allTags.Count -gt 0) { $allTags[0] } else { '' }
$latestSemVer = if ($latestTag) { Parse-SemVer $latestTag } else { $null }

if ($Version) {
    if (-not $Version.StartsWith('v')) {
        $Version = "v$Version"
    }
    $targetSemVer = Parse-SemVer $Version
    if (-not $targetSemVer) {
        Fail "版本号 '$Version' 不符合 SemVer 2.0 规范（示例: v2.6.0 或 v2.6.0-rc.1）"
    }
} else {
    if (-not $latestSemVer) {
        $maj = 0; $min = 1; $pat = 0
    } else {
        $maj = $latestSemVer.Major
        $min = $latestSemVer.Minor
        $pat = $latestSemVer.Patch
        switch ($Bump) {
            'major' { $maj++; $min = 0; $pat = 0 }
            'minor' { $min++; $pat = 0 }
            'patch' { $pat++ }
        }
    }
    $verStr = "v${maj}.${min}.${pat}"
    if ($PreRelease) {
        $verStr = "${verStr}-${PreRelease}"
    }
    $targetSemVer = Parse-SemVer $verStr
    if (-not $targetSemVer) {
        Fail "生成的版本号 '$verStr' 非法，请检查 -PreRelease 参数"
    }
}

$targetTag = $targetSemVer.Tag
if ($latestSemVer) {
    if ((Compare-SemVer $targetSemVer $latestSemVer) -le 0) {
        Fail "目标版本 $targetTag 必须严格高于当前最新标签 $latestTag"
    }
}
$existingTag = "$(git tag -l $targetTag)".Trim()
if ($existingTag -eq $targetTag) {
    Fail "标签 $targetTag 已存在，禁止覆盖历史发版标签"
}
Write-Ok "版本递增: $(if ($latestTag) { $latestTag } else { '(无)' }) -> $targetTag"

Write-Step '3. 校验 CHANGELOG.md 与提交范围'
$range = if ($latestTag) { "${latestTag}..HEAD" } else { 'HEAD' }
$commits = @(git log $range --no-merges --pretty=format:'%s (%h)')
if ($commits.Count -eq 0) {
    Fail "自 $latestTag 以来没有任何新提交，无需重复发版"
}
Write-Ok "本版本包含 $($commits.Count) 个非合并提交（范围: $range）"

$changelogPath = Join-Path $repoRoot 'CHANGELOG.md'
$hasChangelogEntry = $false
if (Test-Path $changelogPath) {
    $clRaw = [System.IO.File]::ReadAllText($changelogPath, [System.Text.Encoding]::UTF8)
    $escapedTag = [regex]::Escape($targetTag)
    if ($clRaw -match "(?m)^##+\s+\[$escapedTag\]") {
        $hasChangelogEntry = $true
    }
}

if (-not $hasChangelogEntry) {
    if ($AutoChangelog) {
        $today = Get-Date -Format 'yyyy-MM-dd'
        $feats = @($commits | Where-Object { $_ -match '^feat(\([^)]+\))?:' })
        $fixes = @($commits | Where-Object { $_ -match '^fix(\([^)]+\))?:' })
        $others = @($commits | Where-Object { $_ -notmatch '^(feat|fix)(\([^)]+\))?:' })

        $sb = New-Object System.Text.StringBuilder
        [void]$sb.AppendLine("### [$targetTag] - $today")
        [void]$sb.AppendLine('')
        if ($feats.Count -gt 0) {
            [void]$sb.AppendLine('#### ✨ 新增功能')
            foreach ($c in $feats) { [void]$sb.AppendLine("* $c") }
            [void]$sb.AppendLine('')
        }
        if ($fixes.Count -gt 0) {
            [void]$sb.AppendLine('#### 🐛 问题修复')
            foreach ($c in $fixes) { [void]$sb.AppendLine("* $c") }
            [void]$sb.AppendLine('')
        }
        if ($others.Count -gt 0) {
            [void]$sb.AppendLine('#### ⚙️ 优化与杂项')
            foreach ($c in $others) { [void]$sb.AppendLine("* $c") }
            [void]$sb.AppendLine('')
        }
        $draft = $sb.ToString()
        Write-WarnMsg "CHANGELOG.md 缺少 [$targetTag] 章节，已生成规范草稿："
        Write-Host $draft -ForegroundColor Gray
        if (-not $DryRun) {
            if (Test-Path $changelogPath) {
                $lines = [System.IO.File]::ReadAllLines($changelogPath, [System.Text.Encoding]::UTF8)
                $insertIdx = 0
                for ($i = 0; $i -lt $lines.Count; $i++) {
                    if ($lines[$i] -match '^###\s+\[v') {
                        $insertIdx = $i
                        break
                    }
                }
                $before = if ($insertIdx -gt 0) { ($lines[0..($insertIdx - 1)] -join "`n") + "`n" } else { '' }
                $after = ($lines[$insertIdx..($lines.Count - 1)] -join "`n")
                $newContent = $before + $draft + $after
            } else {
                $newContent = "# Changelog`n`n" + $draft
            }
            $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
            [System.IO.File]::WriteAllText($changelogPath, $newContent, $utf8NoBom)
            Fail "已自动写入 CHANGELOG.md 草稿，请审阅润色并提交后重新运行发版脚本"
        }
    } else {
        Fail "CHANGELOG.md 缺少 '### [$targetTag] - YYYY-MM-DD' 章节；请先补全日志并提交（或传 -AutoChangelog 自动生成草稿）"
    }
} else {
    Write-Ok "CHANGELOG.md 已包含 [$targetTag] 章节"
}

if (-not $SkipChecks) {
    Write-Step '4. 隐私红线扫描 + 质量门禁（vet / test / 跨平台构建）'
    $forbiddenFiles = @(git ls-files | Where-Object {
        $_ -match '^(\.agent/|_diag/|deploy_server/|AGENTS\.md$|\.zcodeignore$|docs/HANDOFF|docs/POSE_GATE_SERVER_RUNBOOK|(continuous|manual)_training\.ps1$|training_relay\.ps1$)'
    })
    if ($forbiddenFiles.Count -gt 0) {
        Fail "检测到不应公开的内部/私有文件被纳入 Git 跟踪，已中止发版：$($forbiddenFiles -join ', ')"
    }
    $secretPattern = 'ghp_[0-9A-Za-z]{20,}|github_pat_[0-9A-Za-z_]{20,}|BEGIN (RSA|OPENSSH|EC) PRIVATE KEY|AKIA[0-9A-Z]{16}'
    $diffLines = @(git diff $range -- cmd/ api/ internal/ web/ scripts/ docs/ | Select-String -Pattern '^\+[^+]' | Select-String -Pattern $secretPattern)
    if ($diffLines.Count -gt 0) {
        Fail "隐私红线扫描命中高危凭据特征，已中止发版：$($diffLines[0])"
    }
    Write-Ok '内部文件隔离与隐私红线扫描通过'

    & go vet ./...
    if ($LASTEXITCODE -ne 0) { Fail 'go vet ./... 未通过' }
    Write-Ok 'go vet ./... 通过'

    & go test -count=1 ./...
    if ($LASTEXITCODE -ne 0) { Fail 'go test -count=1 ./... 未通过' }
    Write-Ok '全量单元测试通过'

    $buildTime = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    $ldFlags = "-w -s -X main.Version=$targetTag -X main.BuildTime=$buildTime"
    $tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) "uploader-release-check-$PID"
    New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
    try {
        $winBin = Join-Path $tmpDir 'uploader.exe'
        $env:CGO_ENABLED = '0'
        & go build -trimpath -ldflags $ldFlags -o $winBin ./cmd/uploader
        if ($LASTEXITCODE -ne 0) { Fail 'Windows 静态构建失败' }
        $verOut = "$(& $winBin -version)".Trim()
        if ($verOut -notlike "*$targetTag*") {
            Fail "版本注入校验失败: 期望包含 $targetTag，实际输出 '$verOut'"
        }
        Write-Ok "本机构建与版本注入校验通过: $verOut"

        $linuxBin = Join-Path $tmpDir 'uploader-linux'
        $env:GOOS = 'linux'
        $env:GOARCH = 'amd64'
        & go build -trimpath -ldflags $ldFlags -o $linuxBin ./cmd/uploader
        if ($LASTEXITCODE -ne 0) { Fail 'Linux amd64 交叉编译失败' }
        Write-Ok 'Linux amd64 (CGO_ENABLED=0) 交叉编译通过'
    } finally {
        Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
        Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
    }
} else {
    Write-WarnMsg '已启用 -SkipChecks，跳过质量门禁（不建议用于正式发版）'
}

# 生成规范附注 Tag 说明
$tagBodyLines = New-Object System.Collections.Generic.List[string]
$tagBodyLines.Add("Release $targetTag")
$tagBodyLines.Add('')
$tagBodyLines.Add("变更范围: $range")
foreach ($c in ($commits | Select-Object -First 25)) {
    $tagBodyLines.Add("- $c")
}
if ($commits.Count -gt 25) {
    $tagBodyLines.Add("- ... 等共 $($commits.Count) 个提交，详见 CHANGELOG.md")
}
$tagMsg = $tagBodyLines -join "`n"

Write-Step "5. 创建附注标签 $targetTag 并推送"
if ($DryRun) {
    Write-Host "`n[DRY-RUN] 以下操作未实际执行：" -ForegroundColor Yellow
    Write-Host "  1) git tag -a $targetTag -m <Release Notes>"
    if (-not $NoPush) {
        Write-Host "  2) git push $remoteTarget $curBranch"
        Write-Host "  3) git push $remoteTarget $targetTag"
    }
    Write-Host "`n--- 附注标签内容预览 ---" -ForegroundColor Gray
    Write-Host $tagMsg
    exit 0
}

$tmpMsgFile = Join-Path ([System.IO.Path]::GetTempPath()) "uploader-tag-msg-$PID.txt"
try {
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($tmpMsgFile, $tagMsg, $utf8NoBom)
    & git tag -a $targetTag -F $tmpMsgFile
    if ($LASTEXITCODE -ne 0) { Fail "创建标签 $targetTag 失败" }
    Write-Ok "已创建附注标签: $targetTag"
} finally {
    Remove-Item -Force $tmpMsgFile -ErrorAction SilentlyContinue
}

if (-not $NoPush) {
    Invoke-GitNet @('push', $remoteTarget, $curBranch)
    Invoke-GitNet @('push', $remoteTarget, $targetTag)
    Invoke-GitNet @('fetch', $remoteTarget, "${curBranch}:refs/remotes/${Remote}/${curBranch}")
    Write-Ok "已推送 $curBranch 与标签 $targetTag 至 $Remote"
} else {
    Write-WarnMsg "已指定 -NoPush，仅创建了本地标签 $targetTag"
}

Write-Host "`n============================================================" -ForegroundColor Green
Write-Host "发版完成: $targetTag (HEAD=$(git rev-parse --short HEAD))" -ForegroundColor Green
if (-not $NoPush -and $remoteTarget -match 'github\.com[:/]([^/]+/[^/.]+)') {
    $repoSlug = $Matches[1]
    Write-Host "Actions 进度: https://github.com/$repoSlug/actions" -ForegroundColor Cyan
    Write-Host "Release 页面: https://github.com/$repoSlug/releases/tag/$targetTag" -ForegroundColor Cyan
}
Write-Host "============================================================" -ForegroundColor Green
