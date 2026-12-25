; MyGo 通过 windows.installerInclude 引入。升级入口同时兼容 0.2 的 /P /UPDATE /R。
!include "LogicLib.nsh"
!include "TextFunc.nsh"
!define HP_ROOT "Software\Microsoft\Windows\CurrentVersion\Uninstall"
!define HP_LEGACY "${HP_ROOT}\hppet"
!define HP_CURRENT "${HP_ROOT}\com.ylk.hppet"
!define HP_UNLOCK_CLSID "{6C7F2D9E-4A2B-4C91-8D66-1F33F1A7B5E0}"

Var HpOld
Var HpCurrent
Var HpTarget
Var HpStage
Var HpVersion
Var HpRestart
Var HpUpdate
Var HpNotify
Var HpBackupExe
Var HpBackupOldExe
Var HpBackupLegacy
Var HpBackupUninstall
Var HpDuplicateExe
Var HpDuplicateOldExe
Var HpDuplicateUninstall
Var HpNewExe
Var HpNewUninstall
Var HpUnDir
Var HpHadRemote
Var HpHasRemote
Var HpBackupRemote
Var HpNewRemote
Var HpBackupMedia
Var HpNewMedia
Var HpBackupSource
Var HpNewSource
Var HpHasUnlock
Var HpBackupUnlock
Var HpNewUnlock
Var HpMain

; 旧版自更新启动安装器后会自行退出，无处再显示退出码。
; 交互式更新只在失败时提示，明确指定 /S 的无人值守安装不弹窗。
!macro HpStop Code Message
  ${If} $HpNotify == 1
    MessageBox MB_ICONSTOP|MB_OK "${Message}"
  ${Else}
    MessageBox MB_ICONSTOP|MB_OK "${Message}" /SD IDOK
  ${EndIf}
  SetErrorLevel ${Code}
  Quit
!macroend

; $0 为候选目录。仅接受绝对的非根目录，并核实程序存在。
Function HpCheckDir
  StrCpy $1 $0 1
  ${If} $1 == '"'
    StrCpy $0 $0 "" 1
  ${EndIf}
  StrCpy $1 $0 1 -1
  ${If} $1 == '"'
    StrCpy $0 $0 -1
  ${EndIf}
  StrCpy $1 $0 2 1
  StrCpy $2 $0 2
  ${If} $1 != ":\"
  ${AndIf} $2 != "\\"
    Goto invalid
  ${EndIf}
  ClearErrors
  GetFullPathName $0 "$0"
  IfErrors invalid
  System::Call 'shlwapi::PathIsRootW(w r0) i.r1'
  StrCmp $1 0 0 invalid
  StrCmp $0 "" invalid
  IfFileExists "$0\hppdesk.exe\*.*" invalid
  IfFileExists "$0\hppet.exe\*.*" invalid
  IfFileExists "$0\hppet-desktop.exe\*.*" invalid
  IfFileExists "$0\hppdesk.exe" valid
  IfFileExists "$0\hppet.exe" valid
  IfFileExists "$0\hppet-desktop.exe" valid
  invalid:
    StrCpy $0 ""
  valid:
FunctionEnd

; 兼容带引号、图标索引和卸载参数的值，以及有误的 InstallLocation。
!macro HpFindInstall Key Result
  ReadRegStr $0 HKCU "${Key}" "InstallLocation"
  Call HpCheckDir
  ${If} $0 == ""
    ReadRegStr $0 HKCU "${Key}" "DisplayIcon"
    ${GetParent} "$0" $0
    Call HpCheckDir
  ${EndIf}
  ${If} $0 == ""
    ReadRegStr $0 HKCU "${Key}" "UninstallString"
    ${GetParent} "$0" $0
    Call HpCheckDir
  ${EndIf}
  StrCpy ${Result} $0
!macroend

!macro customInit
  ${GetParameters} $R0
  ClearErrors
  ${GetOptions} $R0 "/R" $R1
  ${IfNot} ${Errors}
    StrCpy $HpRestart 1
  ${EndIf}
  ClearErrors
  ${GetOptions} $R0 "/UPDATE" $R1
  ${IfNot} ${Errors}
    StrCpy $HpUpdate 1
  ${EndIf}
  ClearErrors
  ${GetOptions} $R0 "/P" $R1
  ${IfNot} ${Errors}
    StrCpy $HpUpdate 1
  ${EndIf}
  !insertmacro HpFindInstall "${HP_LEGACY}" $HpOld
  !insertmacro HpFindInstall "${HP_CURRENT}" $HpCurrent
  ${If} $HpCurrent != ""
    ${IfNot} ${FileExists} "$HpCurrent\hppdesk.exe"
    ${AndIfNot} ${FileExists} "$HpCurrent\hppet.exe"
      StrCpy $HpCurrent ""
    ${EndIf}
  ${EndIf}
  ReadRegStr $HpVersion HKCU "${HP_CURRENT}" "DisplayVersion"
  ReadRegDWORD $HpHadRemote HKCU "${HP_CURRENT}" "RemoteFiles"
  ; 有过两套安装时回到 0.2 用户选定的位置，后续仅保留新卸载项。
  StrCpy $HpTarget $HpOld
  ${If} $HpTarget == ""
    StrCpy $HpTarget $HpCurrent
  ${EndIf}
  ${If} $HpUpdate == 1
    ${IfNot} ${Silent}
    ${AndIf} $HpRestart == 1
      StrCpy $HpNotify 1
    ${EndIf}
    SetSilent silent
    ${If} $HpTarget == ""
      ; 便携或损坏的卸载项不能让自动升级悄悄另装一份。
      !insertmacro HpStop 2 "找不到原安装目录。请退出 hppdesk，手动运行安装程序并选择原目录。"
    ${EndIf}
  ${EndIf}
  ${If} $HpTarget != ""
    StrCpy $INSTDIR "$HpTarget"
  ${EndIf}
  ClearErrors
!macroend

; 文件仍被占用时等旧更新器退出。只检查 hppet，不能按进程名或整棵目录杀进程。
!macro HpWaitFileFunction Prefix
Function ${Prefix}HpWaitFile
  Exch $0
  Push $1
  Push $2
  IfFileExists "$0" 0 available
  StrCpy $2 50
  retry:
    System::Call 'kernel32::CreateFileW(w r0, i 0x40000000, i 1, p 0, i 3, i 0, p 0) p.r1'
    ${If} $1 != -1
      System::Call 'kernel32::CloseHandle(p r1)'
      Goto available
    ${EndIf}
    IntOp $2 $2 - 1
    IntCmp $2 0 locked
    Sleep 200
    Goto retry
  locked:
    !insertmacro HpStop 3 "无法替换 $0，请退出托盘中的 hppdesk 并检查目录写入权限。"
  available:
    Pop $2
    Pop $1
    Pop $0
FunctionEnd
!macroend
!insertmacro HpWaitFileFunction ""
!insertmacro HpWaitFileFunction "un."

!macro HpWaitRemote Prefix Dir
  Push "${Dir}\hppet-remote.exe"
  Call ${Prefix}HpWaitFile
  Push "${Dir}\hppet-media.dll"
  Call ${Prefix}HpWaitFile
  Push "${Dir}\hppet-remote-source.zip"
  Call ${Prefix}HpWaitFile
!macroend

!macro HpDeleteRemote Dir
  Delete "${Dir}\hppet-remote.exe"
  Delete "${Dir}\hppet-media.dll"
  Delete "${Dir}\hppet-remote-source.zip"
!macroend

; 该节在 MyGo 默认安装节之前。将新版文件解包到同卷空目录，
; 避免 OwnFolder 添加一层 hppet 或 CloseApp 关闭用户目录中的其他程序。
Section "-HppetPrepare"
  ; 手工修复丢失卸载项的安装时，也按所选的程序原目录处理。
  ${If} $HpTarget == ""
    StrCpy $0 "$INSTDIR"
    Call HpCheckDir
    StrCpy $HpTarget $0
  ${EndIf}
  ${If} $HpTarget != ""
    GetFullPathName $INSTDIR "$INSTDIR"
    ${If} $INSTDIR != $HpTarget
      !insertmacro HpStop 2 "检测到已有安装，请使用原目录 $HpTarget 进行升级。"
    ${EndIf}
    Push "$HpTarget\hppdesk.exe"
    Call HpWaitFile
    Push "$HpTarget\hppet.exe"
    Call HpWaitFile
    Push "$HpTarget\hppet-desktop.exe"
    Call HpWaitFile
    Push "$HpTarget\Uninstall.exe"
    Call HpWaitFile
    ${If} $HpCurrent != ""
    ${AndIf} $HpCurrent != $HpTarget
      Push "$HpCurrent\hppdesk.exe"
      Call HpWaitFile
      Push "$HpCurrent\hppet.exe"
      Call HpWaitFile
      Push "$HpCurrent\Uninstall.exe"
      Call HpWaitFile
    ${EndIf}
  ${Else}
    ; 全新安装沿用 MyGo 的目录选择规则，但不覆盖其他软件的卸载器。
    Call OwnFolder
    ${If} ${FileExists} "$INSTDIR\Uninstall.exe"
    ${OrIf} ${FileExists} "$INSTDIR\hppdesk.exe"
    ${OrIf} ${FileExists} "$INSTDIR\hppet.exe"
    ${OrIf} ${FileExists} "$INSTDIR\hppet-desktop.exe"
      !insertmacro HpStop 2 "此目录已有其他安装，请选择空目录或 hppdesk 的原安装目录。"
    ${EndIf}
    StrCpy $HpTarget "$INSTDIR"
    ClearErrors
    CreateDirectory "$HpTarget"
    IfErrors prepare_failed
  ${EndIf}
  ; 旧版目录可能包含用户文件。只替换已登记的远程组件。
  ${If} $HpHadRemote == 1
  ${AndIf} $HpCurrent != ""
    !insertmacro HpWaitRemote "" "$HpCurrent"
  ${EndIf}
  ${If} $HpHadRemote != 1
  ${OrIf} $HpCurrent != $HpTarget
    ${If} ${FileExists} "$HpTarget\hppet-remote.exe"
    ${OrIf} ${FileExists} "$HpTarget\hppet-media.dll"
    ${OrIf} ${FileExists} "$HpTarget\hppet-remote-source.zip"
      !insertmacro HpStop 2 "安装目录中存在同名远程文件，请先移走原文件再安装。"
    ${EndIf}
  ${EndIf}
  ClearErrors
  GetTempFileName $HpStage "$HpTarget"
  IfErrors prepare_failed
  Delete "$HpStage"
  CreateDirectory "$HpStage"
  IfErrors prepare_failed
  StrCpy $INSTDIR "$HpStage"
  Goto prepared
  prepare_failed:
    !insertmacro HpStop 3 "无法在 $HpTarget 中准备安装，请检查目录权限。"
  prepared:
SectionEnd

!macro HpBackup Dir Name Backup
  ${If} ${FileExists} "${Dir}\${Name}"
    ClearErrors
    GetTempFileName $R7 "${Dir}"
    IfErrors hp_failed
    Delete "$R7"
    Rename "${Dir}\${Name}" "$R7"
    IfErrors hp_failed
    StrCpy ${Backup} "$R7"
  ${EndIf}
!macroend

!macro HpRestore Dir Name Backup
  ${If} ${Backup} != ""
    Rename "${Backup}" "${Dir}\${Name}"
  ${EndIf}
!macroend

!macro HpDiscard Backup
  ${If} ${Backup} != ""
    Delete "${Backup}"
  ${EndIf}
!macroend

; MyGo 已写入新版本号及发布信息。目录移动后重写所有与路径相关的值。
!macro HpPointTo Dir
  StrCpy $HpMain "${Dir}\hppdesk.exe"
  IfFileExists "${Dir}\hppdesk.exe" +2
    StrCpy $HpMain "${Dir}\hppet.exe"
  IfFileExists "$HpMain" +2
    StrCpy $HpMain "${Dir}\hppet-desktop.exe"
  WriteRegStr HKCU "${HP_CURRENT}" "InstallLocation" "${Dir}"
  WriteRegStr HKCU "${HP_CURRENT}" "DisplayIcon" "$HpMain"
  WriteRegStr HKCU "${HP_CURRENT}" "UninstallString" '"${Dir}\Uninstall.exe"'
  WriteRegStr HKCU "${HP_CURRENT}" "QuietUninstallString" '"${Dir}\Uninstall.exe" /S'
  SetOutPath "${Dir}"
  Delete "$SMPROGRAMS\hppet.lnk"
  CreateShortcut "$SMPROGRAMS\hppdesk.lnk" "$HpMain"
  ${If} ${FileExists} "$DESKTOP\hppdesk.lnk"
  ${OrIf} ${FileExists} "$DESKTOP\hppet.lnk"
    CreateShortcut "$DESKTOP\hppdesk.lnk" "$HpMain"
  ${EndIf}
  Delete "$DESKTOP\hppet.lnk"
!macroend

; MyGo 的卸载器默认会递归删除目录。只清理明确属于应用的文件。
!macro HpCleanResources Dir
  Delete "${Dir}\icon-32.png"
  Delete "${Dir}\icon.png"
  Delete "${Dir}\.mygo-files"
!macroend

; 只有 hppdesk 的 MyGo 文件清单才表示外置图标属于本程序。
!macro HpCleanInstalledResources Dir
  ClearErrors
  FileOpen $R5 "${Dir}\.mygo-files" r
  ${IfNot} ${Errors}
    ; MyGo 按文件名排序，新增的 hppet-media.dll 会排在主程序之前。
    ${Do}
      ClearErrors
      FileRead $R5 $R6
      ${If} ${Errors}
        ${ExitDo}
      ${EndIf}
      ${TrimNewLines} "$R6" $R6
      ${If} $R6 == "hppdesk.exe"
      ${OrIf} $R6 == "hppet.exe"
        ${ExitDo}
      ${EndIf}
    ${Loop}
    ${If} $R6 == "hppdesk.exe"
    ${OrIf} $R6 == "hppet.exe"
      FileSeek $R5 0 SET
      ${Do}
        ClearErrors
        FileRead $R5 $R6
        ${If} ${Errors}
          ${ExitDo}
        ${EndIf}
        ${TrimNewLines} "$R6" $R6
        ${If} $R6 == "icon.png"
        ${OrIf} $R6 == "icon-32.png"
          Delete "${Dir}\$R6"
        ${EndIf}
      ${Loop}
      FileClose $R5
      Delete "${Dir}\.mygo-files"
    ${Else}
      FileClose $R5
    ${EndIf}
  ${EndIf}
  ClearErrors
!macroend

Function HpCleanStage
  ${If} $HpStage != ""
    SetOutPath "$HpTarget"
    Delete "$HpStage\hppdesk.exe"
    Delete "$HpStage\hppet.exe"
    Delete "$HpStage\Uninstall.exe"
    !insertmacro HpDeleteRemote "$HpStage"
    Delete "$HpStage\hppet-unlock.dll"
    !insertmacro HpCleanResources "$HpStage"
    RMDir "$HpStage"
    StrCpy $HpStage ""
  ${EndIf}
FunctionEnd

Function .onInstFailed
  Call HpCleanStage
FunctionEnd

Function HpCommit
  SetOutPath "$HpTarget"
  IfFileExists "$HpStage\hppdesk.exe" 0 hp_failed
  IfFileExists "$HpStage\Uninstall.exe" 0 hp_failed
  ; 远程进程、媒体库及对应源代码必须成套替换。
  StrCpy $HpHasRemote 0
  StrCpy $HpHasUnlock 0
  ${If} ${FileExists} "$HpStage\hppet-unlock.dll"
    StrCpy $HpHasUnlock 1
  ${EndIf}
  ${If} ${FileExists} "$HpStage\hppet-remote.exe"
  ${OrIf} ${FileExists} "$HpStage\hppet-media.dll"
  ${OrIf} ${FileExists} "$HpStage\hppet-remote-source.zip"
    IfFileExists "$HpStage\hppet-remote.exe" 0 hp_failed
    IfFileExists "$HpStage\hppet-media.dll" 0 hp_failed
    IfFileExists "$HpStage\hppet-remote-source.zip" 0 hp_failed
    StrCpy $HpHasRemote 1
  ${EndIf}
  !insertmacro HpBackup "$HpTarget" "hppdesk.exe" $HpBackupExe
  !insertmacro HpBackup "$HpTarget" "hppet.exe" $HpBackupOldExe
  !insertmacro HpBackup "$HpTarget" "hppet-desktop.exe" $HpBackupLegacy
  !insertmacro HpBackup "$HpTarget" "Uninstall.exe" $HpBackupUninstall
  ${If} $HpHasUnlock == 1
    !insertmacro HpBackup "$HpTarget" "hppet-unlock.dll" $HpBackupUnlock
  ${EndIf}
  ${If} $HpCurrent != ""
  ${AndIf} $HpCurrent != $HpTarget
    !insertmacro HpBackup "$HpCurrent" "hppdesk.exe" $HpDuplicateExe
    !insertmacro HpBackup "$HpCurrent" "hppet.exe" $HpDuplicateOldExe
    !insertmacro HpBackup "$HpCurrent" "Uninstall.exe" $HpDuplicateUninstall
  ${EndIf}
  ${If} $HpHadRemote == 1
  ${AndIf} $HpCurrent != ""
    !insertmacro HpBackup "$HpCurrent" "hppet-remote.exe" $HpBackupRemote
    !insertmacro HpBackup "$HpCurrent" "hppet-media.dll" $HpBackupMedia
    !insertmacro HpBackup "$HpCurrent" "hppet-remote-source.zip" $HpBackupSource
  ${EndIf}
  ClearErrors
  Rename "$HpStage\hppdesk.exe" "$HpTarget\hppdesk.exe"
  IfErrors hp_failed
  StrCpy $HpNewExe 1
  Rename "$HpStage\Uninstall.exe" "$HpTarget\Uninstall.exe"
  IfErrors hp_failed
  StrCpy $HpNewUninstall 1
  ${If} $HpHasUnlock == 1
    Rename "$HpStage\hppet-unlock.dll" "$HpTarget\hppet-unlock.dll"
    IfErrors hp_failed
    StrCpy $HpNewUnlock 1
  ${EndIf}
  ${If} $HpHasRemote == 1
    Rename "$HpStage\hppet-remote.exe" "$HpTarget\hppet-remote.exe"
    IfErrors hp_failed
    StrCpy $HpNewRemote 1
    Rename "$HpStage\hppet-media.dll" "$HpTarget\hppet-media.dll"
    IfErrors hp_failed
    StrCpy $HpNewMedia 1
    Rename "$HpStage\hppet-remote-source.zip" "$HpTarget\hppet-remote-source.zip"
    IfErrors hp_failed
    StrCpy $HpNewSource 1
  ${EndIf}
  WriteRegDWORD HKCU "${HP_CURRENT}" "RemoteFiles" $HpHasRemote
  IfErrors hp_failed
  !insertmacro HpPointTo "$HpTarget"
  IfErrors hp_failed
  ReadRegStr $0 HKCU "${HP_LEGACY}" "DisplayName"
  ${If} $HpOld != ""
  ${OrIf} $0 == "hppet"
    ClearErrors
    DeleteRegKey HKCU "${HP_LEGACY}"
    IfErrors hp_failed
  ${EndIf}
  ; 0.2 目录可能包含用户自己保存的同名图标。程序所需的图标已内嵌。
  !insertmacro HpCleanInstalledResources "$HpTarget"
  ${IfNot} ${FileExists} "$HpTarget\icon.png"
  ${AndIfNot} ${FileExists} "$HpTarget\icon-32.png"
  ${AndIfNot} ${FileExists} "$HpTarget\.mygo-files"
    Rename "$HpStage\icon.png" "$HpTarget\icon.png"
    Rename "$HpStage\icon-32.png" "$HpTarget\icon-32.png"
    Rename "$HpStage\.mygo-files" "$HpTarget\.mygo-files"
  ${EndIf}
  Call HpCleanStage
  !insertmacro HpDiscard $HpBackupRemote
  !insertmacro HpDiscard $HpBackupMedia
  !insertmacro HpDiscard $HpBackupSource
  !insertmacro HpDiscard $HpBackupExe
  !insertmacro HpDiscard $HpBackupOldExe
  !insertmacro HpDiscard $HpBackupLegacy
  !insertmacro HpDiscard $HpBackupUninstall
  !insertmacro HpDiscard $HpBackupUnlock
  !insertmacro HpDiscard $HpDuplicateExe
  !insertmacro HpDiscard $HpDuplicateOldExe
  !insertmacro HpDiscard $HpDuplicateUninstall
  ${If} $HpCurrent != ""
  ${AndIf} $HpCurrent != $HpTarget
    !insertmacro HpCleanInstalledResources "$HpCurrent"
    RMDir "$HpCurrent"
  ${EndIf}
  StrCpy $INSTDIR "$HpTarget"
  ClearErrors
  Return
  hp_failed:
    ${If} $HpNewRemote == 1
      Delete "$HpTarget\hppet-remote.exe"
    ${EndIf}
    !insertmacro HpRestore "$HpCurrent" "hppet-remote.exe" $HpBackupRemote
    ${If} $HpNewMedia == 1
      Delete "$HpTarget\hppet-media.dll"
    ${EndIf}
    !insertmacro HpRestore "$HpCurrent" "hppet-media.dll" $HpBackupMedia
    ${If} $HpNewSource == 1
      Delete "$HpTarget\hppet-remote-source.zip"
    ${EndIf}
    !insertmacro HpRestore "$HpCurrent" "hppet-remote-source.zip" $HpBackupSource
    ${If} $HpNewExe == 1
      Delete "$HpTarget\hppdesk.exe"
    ${EndIf}
    ${If} $HpNewUninstall == 1
      Delete "$HpTarget\Uninstall.exe"
    ${EndIf}
    ${If} $HpNewUnlock == 1
      Delete "$HpTarget\hppet-unlock.dll"
    ${EndIf}
    !insertmacro HpRestore "$HpTarget" "hppdesk.exe" $HpBackupExe
    !insertmacro HpRestore "$HpTarget" "hppet.exe" $HpBackupOldExe
    !insertmacro HpRestore "$HpTarget" "hppet-unlock.dll" $HpBackupUnlock
    !insertmacro HpRestore "$HpTarget" "hppet-desktop.exe" $HpBackupLegacy
    !insertmacro HpRestore "$HpTarget" "Uninstall.exe" $HpBackupUninstall
    !insertmacro HpRestore "$HpCurrent" "hppdesk.exe" $HpDuplicateExe
    !insertmacro HpRestore "$HpCurrent" "hppet.exe" $HpDuplicateOldExe
    !insertmacro HpRestore "$HpCurrent" "Uninstall.exe" $HpDuplicateUninstall
    ${If} $HpCurrent != ""
      WriteRegDWORD HKCU "${HP_CURRENT}" "RemoteFiles" $HpHadRemote
      !insertmacro HpPointTo "$HpCurrent"
      WriteRegStr HKCU "${HP_CURRENT}" "DisplayVersion" "$HpVersion"
    ${Else}
      DeleteRegKey HKCU "${HP_CURRENT}"
      StrCpy $0 "$HpTarget\hppdesk.exe"
      IfFileExists "$0" +2
        StrCpy $0 "$HpTarget\hppet-desktop.exe"
      ${If} ${FileExists} "$0"
        CreateShortcut "$SMPROGRAMS\hppdesk.lnk" "$0"
        ${If} ${FileExists} "$DESKTOP\hppdesk.lnk"
          CreateShortcut "$DESKTOP\hppdesk.lnk" "$0"
        ${EndIf}
      ${Else}
        Delete "$SMPROGRAMS\hppdesk.lnk"
      ${EndIf}
    ${EndIf}
    Call HpCleanStage
    !insertmacro HpStop 4 "原目录安装失败，请检查 $HpTarget 中的程序是否已退出以及目录权限。"
FunctionEnd

!macro customInstall
  Call HpCommit
  ; The provider is copied to System32 by an elevated maintenance command.
  ; The application itself remains a per-user install, but LogonUI never loads
  ; a DLL from that user-writable directory.
  ${If} ${FileExists} "$INSTDIR\hppet-unlock.dll"
    ClearErrors
    ExecWait '"$INSTDIR\hppdesk.exe" --install-windows-unlock' $0
    ${If} ${Errors}
    ${OrIf} $0 != 0
      DetailPrint "Windows 系统解锁组件未安装，稍后可由管理员启动 hppdesk 重试。"
    ${EndIf}
  ${EndIf}
  ${If} $HpRestart == 1
    ; 正常启动在提权并取得单实例锁后完成迁移，避免重复弹出 UAC。
    ClearErrors
    Exec '"$INSTDIR\hppdesk.exe"'
    ${If} ${Errors}
      !insertmacro HpStop 5 "安装完成，请手动启动 hppdesk。"
    ${EndIf}
  ${Else}
    ClearErrors
    ExecWait '"$INSTDIR\hppdesk.exe" --sync-autostart' $0
    ${If} ${Errors}
    ${OrIf} $0 != 0
      MessageBox MB_ICONEXCLAMATION|MB_OK "开机自启未迁移，请用管理员身份启动 hppdesk 完成修复。" /SD IDOK
      SetErrorLevel 5
    ${EndIf}
  ${EndIf}
!macroend

; 卸载确认前先核对路径，不能由旧的卸载器清掉另一个版本的注册信息。
Function un.onInit
  ReadRegStr $0 HKCU "${HP_CURRENT}" "InstallLocation"
  StrCmp $0 $INSTDIR 0 wrong_install
  Return
  wrong_install:
    SetErrorLevel 2
    Quit
FunctionEnd

; 不让框架按目录关闭无关进程，卸载确认页仍展示真实路径。
Section "un.-HppetPrepare"
  Push "$INSTDIR\hppdesk.exe"
  Call un.HpWaitFile
  Push "$INSTDIR\hppet.exe"
  Call un.HpWaitFile
  ReadRegDWORD $HpHadRemote HKCU "${HP_CURRENT}" "RemoteFiles"
  ${If} $HpHadRemote == 1
    !insertmacro HpWaitRemote "un." "$INSTDIR"
  ${EndIf}
  InitPluginsDir
  StrCpy $HpUnDir "$INSTDIR"
  StrCpy $INSTDIR "$PLUGINSDIR\empty"
SectionEnd

!macro customUnInstallBefore
  StrCpy $INSTDIR "$HpUnDir"
  StrCpy $HpMain "$INSTDIR\hppdesk.exe"
  IfFileExists "$INSTDIR\hppdesk.exe" +2
    StrCpy $HpMain "$INSTDIR\hppet.exe"
  ${If} ${FileExists} "$HpMain"
    ClearErrors
    ExecWait '"$HpMain" --remove-autostart' $0
    ${If} ${Errors}
    ${OrIf} $0 != 0
      !insertmacro HpStop 5 "无法清理开机自启，请确认权限后重试卸载。"
    ${EndIf}
  ${EndIf}
  ; Check the 64-bit view directly instead of relying on the payload still
  ; existing in the per-user install directory. A deleted DLL must not leave
  ; a Credential Provider registered in System32.
  StrCpy $R8 ""
  SetRegView 64
  ReadRegStr $R8 HKLM "Software\Classes\CLSID\${HP_UNLOCK_CLSID}\InprocServer32" ""
  SetRegView lastused
  ${If} $R8 != ""
    ${IfNot} ${FileExists} "$HpMain"
      !insertmacro HpStop 5 "无法移除 Windows 系统解锁组件：主程序不存在，请先恢复安装后重试。"
    ${EndIf}
    ClearErrors
    ExecWait '"$HpMain" --remove-windows-unlock' $0
    ${If} ${Errors}
    ${OrIf} $0 != 0
      !insertmacro HpStop 5 "无法移除 Windows 系统解锁组件，请确认管理员权限后重试卸载。"
    ${EndIf}
  ${EndIf}
!macroend

!macro customUnInstall
  ${If} $HpHadRemote == 1
    !insertmacro HpDeleteRemote "$INSTDIR"
  ${EndIf}
  Delete "$INSTDIR\hppdesk.exe"
  Delete "$INSTDIR\hppet.exe"
  Delete "$INSTDIR\hppet-desktop.exe"
  Delete "$INSTDIR\hppet-unlock.dll"
  Delete "$SMPROGRAMS\hppet.lnk"
  Delete "$DESKTOP\hppet.lnk"
  Delete "$INSTDIR\Uninstall.exe"
  !insertmacro HpCleanInstalledResources "$INSTDIR"
  RMDir "$INSTDIR"
  ; 结束此节，跳过 MyGo 生成的 RMDir /r。
  Return
!macroend
