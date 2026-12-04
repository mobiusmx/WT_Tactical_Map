param(
    [switch]$RebuildResource,
    [switch]$NoBrowser,
    [switch]$SkipStart
)

$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$buildDir = Join-Path $root 'build'
$sysoPath = Join-Path $root 'resource_windows_amd64.syso'
$manifestPath = Join-Path $root 'app.manifest'
$versionInfoPath = Join-Path $buildDir 'versioninfo.json'
$icoPath = Join-Path $buildDir 'app.ico'
$targetExe = Join-Path $root 'WT_Tactical_Map.exe'
$tempExe = Join-Path $root 'WT_Tactical_Map.next.exe'

$goExe = 'D:\go\bin\go.exe'
if (-not (Test-Path $goExe)) {
    $goCmd = Get-Command go -ErrorAction SilentlyContinue
    if (-not $goCmd) {
        throw '未找到 go.exe（期望 D:\go\bin\go.exe 或 PATH 中的 go）。'
    }
    $goExe = $goCmd.Source
}

$needSyso = $RebuildResource -or (-not (Test-Path $sysoPath))
if (-not $needSyso) {
    $sysoTime = (Get-Item $sysoPath).LastWriteTimeUtc
    foreach ($dep in @($manifestPath, $versionInfoPath, $icoPath)) {
        if ((Test-Path $dep) -and ((Get-Item $dep).LastWriteTimeUtc -gt $sysoTime)) {
            $needSyso = $true
            break
        }
    }
}

if ($needSyso) {
    $goversioninfo = $null
    $cmd = Get-Command goversioninfo -ErrorAction SilentlyContinue
    if ($cmd) {
        $goversioninfo = $cmd.Source
    } elseif (Test-Path 'C:\Users\rong5\go\bin\goversioninfo.exe') {
        $goversioninfo = 'C:\Users\rong5\go\bin\goversioninfo.exe'
    } else {
        $gopath = & $goExe env GOPATH
        $candidate = Join-Path $gopath 'bin\goversioninfo.exe'
        if (Test-Path $candidate) {
            $goversioninfo = $candidate
        }
    }
    if (-not $goversioninfo) {
        throw '未找到 goversioninfo.exe，请先执行: go install github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.4.1'
    }
    Write-Host '[1/3] 正在生成包含图标、版本信息与 UAC 管理员清单的 resource_windows_amd64.syso...'
    Push-Location $buildDir
    try {
        & $goversioninfo -64 -o ..\resource_windows_amd64.syso versioninfo.json
        if ($LASTEXITCODE -ne 0) {
            throw "goversioninfo 生成失败，退出码 $LASTEXITCODE"
        }
    } finally {
        Pop-Location
    }
}

# 尝试停止正在运行的旧进程
$procRunning = Get-Process -Name 'WT_Tactical_Map' -ErrorAction SilentlyContinue
if ($procRunning) {
    Write-Host '[2/3] 检测到 WT_Tactical_Map.exe 正在运行，尝试停止旧进程...'
    Stop-Process -Name 'WT_Tactical_Map' -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 350
    $procRunning = Get-Process -Name 'WT_Tactical_Map' -ErrorAction SilentlyContinue
}

$startArgs = @()
if ($NoBrowser) {
    $startArgs += '-no-browser'
}

if (-not $procRunning) {
    Write-Host '[2/3] 正在覆盖编译 WT_Tactical_Map.exe...'
    Push-Location $root
    try {
        & $goExe build -trimpath -buildvcs=false -o $targetExe .
        if ($LASTEXITCODE -ne 0) {
            throw "go build 失败，退出码 $LASTEXITCODE"
        }
    } finally {
        Pop-Location
    }

    if (-not $SkipStart) {
        Write-Host '[3/3] 正在以管理员权限拉起 WT_Tactical_Map.exe（将弹出 UAC 确认）...'
        if ($startArgs.Count -gt 0) {
            Start-Process -FilePath $targetExe -ArgumentList $startArgs -WorkingDirectory $root -Verb RunAs
        } else {
            Start-Process -FilePath $targetExe -WorkingDirectory $root -Verb RunAs
        }
    }
} else {
    Write-Host '[2/3] 旧进程处于高权限状态，先编译临时文件 WT_Tactical_Map.next.exe...'
    Push-Location $root
    try {
        & $goExe build -trimpath -buildvcs=false -o $tempExe .
        if ($LASTEXITCODE -ne 0) {
            throw "go build 失败，退出码 $LASTEXITCODE"
        }
    } finally {
        Pop-Location
    }

    Write-Host '[3/3] 请求单次 UAC 提权以停止旧进程、替换主程序并启动...'
    $escRoot = $root.Replace("'", "''")
    $escTemp = $tempExe.Replace("'", "''")
    $escTarget = $targetExe.Replace("'", "''")
    $elevatedScript = @"
Stop-Process -Name 'WT_Tactical_Map' -Force -ErrorAction SilentlyContinue
Start-Sleep -Milliseconds 400
Move-Item -Force '$escTemp' '$escTarget'
"@
    if (-not $SkipStart) {
        if ($startArgs.Count -gt 0) {
            $argListStr = ($startArgs | ForEach-Object { "'" + $_.Replace("'", "''") + "'" }) -join ', '
            $elevatedScript += "`r`nStart-Process -FilePath '$escTarget' -ArgumentList @($argListStr) -WorkingDirectory '$escRoot'"
        } else {
            $elevatedScript += "`r`nStart-Process -FilePath '$escTarget' -WorkingDirectory '$escRoot'"
        }
    }
    $bytes = [System.Text.Encoding]::Unicode.GetBytes($elevatedScript)
    $encoded = [Convert]::ToBase64String($bytes)
    Start-Process -FilePath 'powershell.exe' -ArgumentList @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-EncodedCommand', $encoded) -Verb RunAs -Wait
}

Write-Host '[完成] WT_Tactical_Map.exe 构建与重启流程执行完毕。'