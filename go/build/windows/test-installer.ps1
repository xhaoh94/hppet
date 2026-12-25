#requires -Version 7.0
# 在 Windows 上验证当前 go.mod 所用的 MyGo 安装模板，无需正式构建或管理员权限。
# 使用临时假程序，并替换模板和 include 中全部真实安装路径、注册表项和快捷方式。
$ErrorActionPreference = 'Stop'
$project = (Resolve-Path "$PSScriptRoot\..\..").Path
$nsis = (Get-Command makensis.exe -ErrorAction SilentlyContinue).Source
if (!$nsis) { $nsis = Join-Path ([Environment]::GetFolderPath('ProgramFilesX86')) 'NSIS\makensis.exe' }
if (!(Test-Path -LiteralPath $nsis)) { throw '请安装 NSIS 3.13' }

$id = 'HppetUpgradeTest' + [guid]::NewGuid().ToString('N')
$temp = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$base = Join-Path $temp $id
$reg = "Software\$id"
$regPath = "HKCU:\$reg\Uninstall"
$current = "$regPath\com.ylk.hppet"
$old = "$regPath\hppet"
$chosen = "$base\我选的 应用目录 & friends"
$dup = "$base\local\Programs\hppet"
if ((Test-Path -LiteralPath $base) -or (Test-Path -LiteralPath "HKCU:\$reg")) { throw '临时路径已存在' }

function Clear-ProbeEntries {
    if ($id -notmatch '^HppetUpgradeTest[0-9a-f]{32}$' -or $reg -ne "Software\$id") { throw '测试注册表路径异常' }
    $root = [Microsoft.Win32.Registry]::CurrentUser
    foreach ($entry in @("$reg\Uninstall\hppet", "$reg\Uninstall\com.ylk.hppet", "$reg\Uninstall", $reg)) {
        $root.DeleteSubKey($entry, $false) # 仅限指定的空子项
    }
}

function New-ProbeInstaller {
    $mygo = go list -m -f '{{.Dir}}' github.com/egoist/mygo
    if ($LASTEXITCODE -or !$mygo) { throw '找不到当前 MyGo 模块' }
    $tool = "$base\tool"
    New-Item -ItemType Directory -Path $tool,"$base\desktop","$base\start" | Out-Null
    Get-ChildItem -LiteralPath "$mygo\cmd\mygo" -File |
        Where-Object { $_.Name -notlike '*_test.go' } | Copy-Item -Destination $tool
    Copy-Item -LiteralPath "$mygo\cmd\mygo\template","$mygo\cmd\mygo\skills" -Destination $tool -Recurse
    Copy-Item -LiteralPath "$project\go.mod","$project\go.sum" -Destination $tool
    @'
package main
import ("os"; "path/filepath"; "strings")
func main() {
    exe, _ := os.Executable()
    dir := filepath.Dir(exe)
    cmd := strings.Join(os.Args[1:], " ")
    if cmd == "" { cmd = "restart" }
    if err := os.WriteFile(filepath.Join(dir,"called.log"), []byte(cmd), 0600); err != nil { os.Exit(1) }
    if _, err := os.Stat(filepath.Join(dir, "fail-maintenance")); err == nil { os.Exit(1) }
}
'@ | Set-Content -LiteralPath "$base\mock.go" -Encoding utf8
    go build -ldflags '-H=windowsgui' -o "$base\hppdesk.exe" "$base\mock.go"
    if ($LASTEXITCODE) { throw '无法编译假程序' }
    foreach ($name in 'icon.png','icon-32.png','hppet-remote.exe','hppet-media.dll','hppet-remote-source.zip') { Set-Content -LiteralPath "$base\$name" -Value 'test' }
    @('hppet-media.dll','hppet-remote-source.zip','hppet-remote.exe','hppdesk.exe','icon-32.png','icon.png') | Set-Content -LiteralPath "$base\.mygo-files" -Encoding ascii
    @'
package main
import ("os"; "testing"; "path/filepath")
func TestHppetInstallerTemplate(t *testing.T) {
    dir := filepath.Dir(mustWD(t))
    project, err := os.ReadFile("project.txt")
    if err != nil { t.Fatal(err) }
    c, err := loadConfig(string(project))
    if err != nil { t.Fatal(err) }
    files := ""
    for _, file := range []string{"hppdesk.exe", "icon-32.png", "icon.png", "hppet-remote.exe", "hppet-media.dll", "hppet-remote-source.zip", ".mygo-files"} {
        files += "  File " + nsisString(filepath.Join(dir, file)) + "\n"
    }
    s, err := installerScript(c, filepath.Join(dir,"hppet-setup-probe.exe"), "hppdesk.exe", files, "", "")
    if err != nil { t.Fatal(err) }
    if err = writeNSIS(filepath.Join(dir,"original.nsi"),s); err != nil { t.Fatal(err) }
}
func mustWD(t *testing.T) string {
    wd, err := os.Getwd()
    if err != nil { t.Fatal(err) }
    return wd
}
'@ | Set-Content -LiteralPath "$tool\hpp_test.go" -Encoding utf8
    Set-Content -LiteralPath "$tool\project.txt" -Value $project -Encoding utf8 -NoNewline
    Push-Location $tool
    try {
        go mod edit -module github.com/egoist/mygo/checkinstaller
        if ($LASTEXITCODE) { throw '创建临时模块失败' }
        go test . -run '^TestHppetInstallerTemplate$' -count=1
        if ($LASTEXITCODE) { throw '生成 MyGo 安装模板失败' }
    } finally { Pop-Location }

    $include = "$project\build\windows\installer.nsh"
    $script = Get-Content -LiteralPath "$base\original.nsi" -Raw
    if (!$script.Contains('!include "' + $include + '"')) { throw 'mygo.json 没有引入安装扩展' }
    $script = $script.Replace($include, "$base\test.nsh")
    foreach ($file in 'test.nsi','test.nsh') {
        $s = if ($file -eq 'test.nsi') { $script } else { Get-Content -LiteralPath $include -Raw }
        $s = $s.Replace('Software\Microsoft\Windows\CurrentVersion',$reg).Replace('$LOCALAPPDATA',"$base\local").Replace('$SMPROGRAMS',"$base\start").Replace('$DESKTOP',"$base\desktop")
        $s = $s.Replace('HKLM "Software\Classes\CLSID\${HP_UNLOCK_CLSID}\InprocServer32"', "HKCU `"$reg\UnlockProbe`"")
        # 仅允许读取 64 位解锁组件注册项；其余路径必须全部隔离到临时目录。
        $isolated = $s -replace 'ReadRegStr \$R8 HKLM[^\r\n]*', ''
        if ($isolated -match 'Software\\Microsoft|HKLM|\$(APPDATA|LOCALAPPDATA|SMPROGRAMS|DESKTOP)|build\\windows\\installer.nsh' -or !$isolated.Contains($reg)) {
            throw "安装器未完成隔离 $file"
        }
        Set-Content -LiteralPath "$base\$file" -Value $s -Encoding utf8BOM
    }
    & $nsis /V2 /WX "$base\test.nsi"
    if ($LASTEXITCODE) { throw '隔离版 NSIS 安装器编译失败' }
}

function Invoke-UpgradeProbe([string[]]$flags = @('/P','/UPDATE','/R'), [int]$expected = 0) {
    $proc = Start-Process -FilePath "$base\hppet-setup-probe.exe" -ArgumentList $flags -WindowStyle Hidden -PassThru
    if (!$proc.WaitForExit(40000)) { throw '测试安装器超时' }
    if ($proc.ExitCode -ne $expected) { throw "安装器退出 $($proc.ExitCode)，应为 $expected" }
}

function Add-ProbeEntry($key, $path, $version) {
    New-Item -ItemType Directory -Path $path -Force | Out-Null
    New-Item -Path $key -Force | Out-Null
    Set-ItemProperty -LiteralPath $key -Name InstallLocation -Value $path
    Set-ItemProperty -LiteralPath $key -Name DisplayVersion -Value $version
    Set-ItemProperty -LiteralPath $key -Name DisplayName -Value 'hppet'
    Set-Content -LiteralPath "$path\hppdesk.exe" -Value 'prior'
    Set-Content -LiteralPath "$path\Uninstall.exe" -Value 'prior'
    Set-Content -LiteralPath "$path\keep.txt" -Value 'preserve'
}

function Assert-Probe([bool]$ok, [string]$note) {
    if (!$ok) { throw "验证失败 $note" }
    Write-Output "通过 $note"
}

function Wait-Probe([scriptblock]$condition) {
    for ($i = 0; $i -lt 150; $i++) {
        if (& $condition) { return }
        Start-Sleep -Milliseconds 100
    }
    throw "测试超时 $condition"
}

function Uninstall-Probe($path) {
    $proc = Start-Process -FilePath "$path\Uninstall.exe" -ArgumentList '/S' -WindowStyle Hidden -PassThru
    if (!$proc.WaitForExit(30000)) { throw '卸载器超时' }
    Wait-Probe { !(Test-Path -LiteralPath $current) -and !(Test-Path -LiteralPath "$path\hppdesk.exe") }
    foreach ($name in 'hppet-remote.exe','hppet-media.dll','hppet-remote-source.zip') {
        Assert-Probe (!(Test-Path -LiteralPath "$path\$name")) "卸载清除 $name"
    }
    Assert-Probe ((Get-Content -LiteralPath "$path\called.log") -eq '--remove-autostart') '卸载时清理本安装的自启'
}

Push-Location $project
try {
    New-Item -ItemType Directory -Path $base | Out-Null
    New-ProbeInstaller
    $silentUpdate = @('/S','/P','/UPDATE','/R')
    Invoke-UpgradeProbe -flags $silentUpdate -expected 2
    Assert-Probe (!(Test-Path $current) -and !(Test-Path $dup)) '找不到原安装时拒绝静默另装'

    Add-ProbeEntry $old $chosen '0.2.2'
    Set-Content -LiteralPath "$chosen\hppet-desktop.exe" -Value 'older'
    Set-Content -LiteralPath "$chosen\icon.png" -Value '用户图标'
    Set-Content -LiteralPath "$base\desktop\hppdesk.lnk" -Value 'old'
    $lock = [IO.File]::Open("$chosen\hppdesk.exe", 'Open', 'Read', 'None')
    try { Invoke-UpgradeProbe -flags $silentUpdate -expected 3 } finally { $lock.Dispose() }
    Assert-Probe ((Get-Content "$chosen\hppdesk.exe") -eq 'prior' -and (Test-Path $old) -and !(Test-Path $current)) '程序被占用时保留原安装'
    # 可读写但不允许重命名，模拟备份前两个 exe 后第三个文件替换失败。
    $lock = [IO.File]::Open("$chosen\Uninstall.exe", 'Open', 'Read', 'ReadWrite')
    try { Invoke-UpgradeProbe -flags $silentUpdate -expected 4 } finally { $lock.Dispose() }
    Assert-Probe ((Get-Content "$chosen\hppdesk.exe") -eq 'prior' -and (Get-Content "$chosen\hppet-desktop.exe") -eq 'older' -and
        (Test-Path $old) -and !(Test-Path $current) -and !(Get-ChildItem -LiteralPath $chosen -Filter '*.tmp')) '替换中途失败时回滚并清理暂存文件'
    Invoke-UpgradeProbe
    Wait-Probe { Test-Path -LiteralPath "$chosen\called.log" }
    $entry = Get-ItemProperty -LiteralPath $current
    Assert-Probe ($entry.InstallLocation -eq $chosen -and $entry.UninstallString -eq ('"' + $chosen + '\Uninstall.exe"')) '0.2 自定义路径原地升级'
    Assert-Probe (!(Test-Path $old) -and !(Test-Path "$chosen\hppet-desktop.exe") -and !(Test-Path "$chosen\hppet")) '无旧卸载项、旧入口或嵌套目录'
    Assert-Probe (!(Test-Path "$dup\hppdesk.exe") -and (Test-Path "$chosen\keep.txt")) '不新增默认副本且保留用户文件'
    Assert-Probe ((Get-FileHash "$chosen\hppdesk.exe").Hash -eq (Get-FileHash "$base\hppdesk.exe").Hash) '主程序已替换'
    Assert-Probe ((Get-Content "$chosen\called.log") -eq 'restart') '/R 启动新版'
    $wsh = New-Object -ComObject WScript.Shell
    foreach ($folder in 'desktop','start') {
        $link = $wsh.CreateShortcut("$base\$folder\hppdesk.lnk")
        Assert-Probe ($link.TargetPath -eq "$chosen\hppdesk.exe") "$folder 快捷方式指向原目录"
    }
    foreach ($name in 'hppet-remote.exe','hppet-media.dll','hppet-remote-source.zip') {
        Assert-Probe ((Get-Content -LiteralPath "$chosen\$name") -eq 'test') "安装 $name"
        Set-Content -LiteralPath "$chosen\$name" -Value 'old'
    }
    $lock = [IO.File]::Open("$chosen\hppet-media.dll", 'Open', 'Read', 'ReadWrite')
    try { Invoke-UpgradeProbe -flags $silentUpdate -expected 4 } finally { $lock.Dispose() }
    Assert-Probe ((Get-Content "$chosen\hppet-remote.exe") -eq 'old' -and (Get-Content "$chosen\hppet-media.dll") -eq 'old' -and
        (Test-Path "$chosen\hppdesk.exe") -and !(Get-ChildItem -LiteralPath $chosen -Filter '*.tmp')) '远程 DLL 占用时回滚主程序和远程组件'
    Invoke-UpgradeProbe -flags @('/P','/UPDATE')
    foreach ($name in 'hppet-remote.exe','hppet-media.dll','hppet-remote-source.zip') {
        Assert-Probe ((Get-Content -LiteralPath "$chosen\$name") -eq 'test') "升级 $name"
    }
    Assert-Probe ((Get-Content "$chosen\called.log") -eq '--sync-autostart' -and (Get-ItemProperty $current).InstallLocation -eq $chosen) '0.3 重复升级时同步自启'
    Set-Content -LiteralPath "$chosen\fail-maintenance" -Value '1'
    $un = Start-Process -FilePath "$chosen\Uninstall.exe" -ArgumentList @('/S',"_?=$chosen") -WindowStyle Hidden -PassThru
    Assert-Probe ($un.WaitForExit(30000) -and $un.ExitCode -eq 5 -and (Test-Path $current) -and (Test-Path "$chosen\hppdesk.exe")) '清理自启失败时保留程序及卸载项'
    Remove-Item -LiteralPath "$chosen\fail-maintenance"
    Uninstall-Probe $chosen
    Assert-Probe ((Get-Content "$chosen\icon.png") -eq '用户图标' -and (Get-Content "$chosen\keep.txt") -eq 'preserve') '卸载保留用户的同名图标及其他文件'
    Assert-Probe (!(Test-Path "$base\desktop\hppdesk.lnk") -and !(Test-Path "$base\start\hppdesk.lnk")) '清除快捷方式'

    $both = "$base\旧版 自定义"
    Add-ProbeEntry $old $both '0.2.0'
    Move-Item -LiteralPath "$both\hppdesk.exe" -Destination "$both\hppet-desktop.exe"
    Set-ItemProperty -LiteralPath $old -Name InstallLocation -Value 'C\错误相对目录'
    Set-ItemProperty -LiteralPath $old -Name DisplayIcon -Value ('"' + $both + '\hppet-desktop.exe",0')
    Add-ProbeEntry $current $dup '0.3.0'
    Copy-Item -LiteralPath "$base\.mygo-files","$base\icon.png","$base\icon-32.png" -Destination $dup
    Invoke-UpgradeProbe -flags @('/UPDATE')
    Assert-Probe ((Get-ItemProperty $current).InstallLocation -eq $both -and !(Test-Path $old) -and !(Test-Path "$both\hppet-desktop.exe")) '双版本优先 0.2 路径，兼容带图标索引的 DisplayIcon'
    Assert-Probe ((Get-ChildItem -LiteralPath $dup -Force).Count -eq 1 -and (Get-Content "$dup\keep.txt") -eq 'preserve') '移除默认目录的重复程序，保留其他资料'
    Uninstall-Probe $both
    Assert-Probe (!(Test-Path "$both\.mygo-files") -and !(Test-Path "$both\icon.png")) '清理应用自己的资源文件'

    $fallback = "$base\备用路径"
    Add-ProbeEntry $old $fallback '0.2.1'
    Set-ItemProperty -LiteralPath $old -Name InstallLocation -Value ''
    Set-ItemProperty -LiteralPath $old -Name UninstallString -Value ('"' + $fallback + '\uninstall.exe" /S')
    Invoke-UpgradeProbe -flags @('/P')
    Assert-Probe ((Get-ItemProperty $current).InstallLocation -eq $fallback) '兼容带引号和参数的卸载命令'
    Uninstall-Probe $fallback

    $manual = "$base\手动修复"
    Add-ProbeEntry $old $manual '0.2.2'
    Clear-ProbeEntries
    Invoke-UpgradeProbe -flags @('/S',"/D=$manual")
    Assert-Probe ((Get-ItemProperty $current).InstallLocation -eq $manual -and !(Test-Path "$manual\hppet")) '丢失卸载项后手动选择旧目录'
    Uninstall-Probe $manual

    Set-Content -LiteralPath "$dup\icon.png" -Value '用户图标'
    Invoke-UpgradeProbe -flags @('/S')
    Assert-Probe ((Get-ItemProperty $current).InstallLocation -eq $dup -and (Get-Content "$dup\called.log") -eq '--sync-autostart') '全新安装保留默认目录'
    Uninstall-Probe $dup
    Assert-Probe ((Get-Content "$dup\icon.png") -eq '用户图标') '全新安装也保留非应用文件'
} finally {
    Pop-Location
    Clear-ProbeEntries
    if ((Test-Path -LiteralPath $base) -and (Resolve-Path -LiteralPath $base).Path -eq (Join-Path $temp $id) -and
        $id -match '^HppetUpgradeTest[0-9a-f]{32}$' -and !((Get-Item -LiteralPath $base).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        Remove-Item -LiteralPath $base -Recurse -Force
    }
}
