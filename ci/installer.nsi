; hppet 桌面安装包（cpui 版）。
; CI 用法：makensis /DVERSION=0.2.0 ci/installer.nsi
; 自更新会用 "setup.exe /P /UPDATE /R" 覆盖安装，参数与旧 Tauri NSIS 保持一致。

Unicode true
!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"

!ifndef VERSION
  !define VERSION "0.0.0"
!endif

!define APP_EXE "hppet.exe"
; 0.2 早期版本的主程序名，安装时清理掉，不再保留副本。
!define LEGACY_EXE "hppet-desktop.exe"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\hppet"

Name "hppet"
OutFile "hppet-${VERSION}-setup.exe"
InstallDir "$LOCALAPPDATA\hppet"
RequestExecutionLevel user
SetCompressor /SOLID lzma

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "hppet"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "hppet 安装程序"
VIAddVersionKey "LegalCopyright" "ylk"

!define MUI_ICON "..\assets\icon.ico"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"

Var IsUpdate
Var ShouldRun

Function .onInit
  ${GetParameters} $R0

  ClearErrors
  ${GetOptions} $R0 "/UPDATE" $R1
  ${IfNot} ${Errors}
    StrCpy $IsUpdate 1
  ${EndIf}

  ClearErrors
  ${GetOptions} $R0 "/P" $R1
  ${IfNot} ${Errors}
    StrCpy $IsUpdate 1
  ${EndIf}

  ClearErrors
  ${GetOptions} $R0 "/R" $R1
  ${IfNot} ${Errors}
    StrCpy $ShouldRun 1
  ${EndIf}

  ; 已有安装目录优先复用，但旧版可能写入缺少盘符冒号的相对路径，
  ; 必须确认目录里真的有程序，否则回落到默认安装目录。
  ReadRegStr $0 HKCU "${UNINST_KEY}" "InstallLocation"
  ${If} $0 == ""
    ; 0.1（Tauri）的卸载项没有 InstallLocation，安装目录记在 DisplayIcon
    ;（"<目录>\hppet.exe"）里。不读回来就会回落到默认目录，旧版留在
    ; 自定义路径并保留开机自启，表现为更新后开机又跑回旧版本。
    ReadRegStr $0 HKCU "${UNINST_KEY}" "DisplayIcon"
    ${If} $0 != ""
      ; 兼容带引号以及 "路径\hppet.exe",0 两种写法
      StrCpy $1 $0 1
      ${If} $1 == '"'
        StrCpy $0 $0 -1 1
      ${EndIf}
      StrCpy $1 $0 -1 -1
      ${If} $1 == '"'
        StrCpy $0 $0 -1
      ${EndIf}
      ${GetParent} "$0" $0
    ${EndIf}
  ${EndIf}
  ${If} $0 != ""
    ${If} ${FileExists} "$0\${APP_EXE}"
      StrCpy $INSTDIR $0
    ${ElseIf} ${FileExists} "$0\${LEGACY_EXE}"
      StrCpy $INSTDIR $0
    ${EndIf}
  ${EndIf}

  ${If} $IsUpdate == 1
    SetSilent silent
    nsExec::ExecToLog 'taskkill /IM "${APP_EXE}" /F'
    nsExec::ExecToLog 'taskkill /IM "${LEGACY_EXE}" /F'
  ${EndIf}
FunctionEnd

Section "hppet" SecInstall
  SetOutPath "$INSTDIR"
  File "..\target\release\${APP_EXE}"

  ; 0.2 早期版本装的是 hppet-desktop.exe，删掉避免两个版本并存。
  Delete "$INSTDIR\${LEGACY_EXE}"

  CreateDirectory "$SMPROGRAMS"
  CreateShortcut "$SMPROGRAMS\hppet.lnk" "$INSTDIR\${APP_EXE}"
  CreateShortcut "$DESKTOP\hppet.lnk" "$INSTDIR\${APP_EXE}"

  WriteUninstaller "$INSTDIR\uninstall.exe"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "hppet"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE}"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "ylk"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  nsExec::ExecToLog 'taskkill /IM "${APP_EXE}" /F'
  nsExec::ExecToLog 'taskkill /IM "${LEGACY_EXE}" /F'
  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\${LEGACY_EXE}"
  Delete "$INSTDIR\uninstall.exe"
  Delete "$SMPROGRAMS\hppet.lnk"
  Delete "$DESKTOP\hppet.lnk"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${UNINST_KEY}"
SectionEnd

Function .onInstSuccess
  ${If} $ShouldRun == 1
    Exec '"$INSTDIR\${APP_EXE}"'
  ${EndIf}
FunctionEnd