#requires -Version 7.0
<#
.SYNOPSIS
    为 Windows Dev 包显式安装或移除 Credential Provider。

.DESCRIPTION
    开发版不会在启动时自动提权。请从包含 hppdesk.exe 和
    hppet-unlock.dll 的目录运行本脚本；脚本只在明确执行时弹出一次 UAC。
    这不会绕过 Windows 安全桌面，也不会让普通远程进程执行系统认证。
#>
[CmdletBinding()]
param(
    [string]$AppDir = $PSScriptRoot,
    [switch]$Remove
)

$ErrorActionPreference = 'Stop'
$app = (Resolve-Path -LiteralPath $AppDir).Path
$exe = Join-Path $app 'hppdesk.exe'
$dll = Join-Path $app 'hppet-unlock.dll'
$providerId = '{6C7F2D9E-4A2B-4C91-8D66-1F33F1A7B5E0}'
$target = Join-Path $env:WINDIR 'System32\hppet-unlock.dll'

if (!(Test-Path -LiteralPath $exe -PathType Leaf)) {
    throw "找不到开发版主程序：$exe"
}
if (!$Remove -and !(Test-Path -LiteralPath $dll -PathType Leaf)) {
    throw "找不到 Credential Provider：$dll。请先从 GitHub Actions 下载 Windows Dev 包。"
}

$argument = if ($Remove) { '--remove-windows-unlock' } else { '--install-windows-unlock' }
$process = Start-Process -FilePath $exe -ArgumentList $argument -Verb RunAs -Wait -PassThru
if ($process.ExitCode -ne 0) {
    throw "Windows 解锁组件维护失败，退出码 $($process.ExitCode)"
}

$registryPath = "HKLM\SOFTWARE\Classes\CLSID\$providerId\InprocServer32"
if ($Remove) {
    if (Test-Path -LiteralPath $target) {
        Write-Warning "Provider 文件仍存在，可能正在被 LogonUI 使用；重启 Windows 后再次检查：$target"
    } else {
        Write-Host 'Windows Credential Provider 已移除。'
    }
    exit 0
}

if (!(Test-Path -LiteralPath $target -PathType Leaf)) {
    throw "安装命令成功返回，但 System32 中没有 Provider：$target"
}
$reg = (& "$env:WINDIR\System32\reg.exe" query $registryPath /ve /reg:64 2>$null) -join "`n"
if ($LASTEXITCODE -ne 0 -or ($reg -notmatch [regex]::Escape($target))) {
    throw "Provider 文件已复制，但 64 位 CLSID 注册项未指向：$target"
}
Write-Host "Windows Credential Provider 已安装并注册：$target"
Write-Host '请重启 hppdesk；随后在远程访问设置中检查系统密码解锁能力。'
