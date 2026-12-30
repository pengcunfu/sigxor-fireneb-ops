; SigxorOperations NSIS 安装脚本（NSIS 3.x，Unicode）
;
; 按用户安装（无需管理员）：默认装入 %LOCALAPPDATA%\Programs\SigxorOperations。
; 由 scripts/build-installer.ps1 调用，通过 /D 传入：
;   VERSION / VERSION4 / SRC_EXE / SRC_NOTICE / ICON_FILE / OUTFILE
; 本文件必须保存为 UTF-8 with BOM，否则 makensis 按 ANSI 解析中文会乱码。

Unicode true
ManifestDPIAware true

!ifndef VERSION
  !define VERSION "0.2.0"
!endif
!ifndef VERSION4
  !define VERSION4 "${VERSION}.0"
!endif
!ifndef SRC_EXE
  !ifdef ARG_WAILS_AMD64_BINARY
    !define SRC_EXE "${ARG_WAILS_AMD64_BINARY}"
  !else
    !define SRC_EXE "..\..\bin\SigxorOperations.exe"
  !endif
!endif
!ifndef SRC_NOTICE
  !define SRC_NOTICE "..\..\..\NOTICE"
!endif
!ifndef ICON_FILE
  !define ICON_FILE "..\icon.ico"
!endif
!ifndef OUTFILE
  !define OUTFILE "..\..\..\dist\installer\SigxorOperations-Setup-${VERSION}-win-x64.exe"
!endif

!include "MUI2.nsh"

!define APP_NAME "SigxorOperations"
!define APP_DISPLAY_NAME "燧岚运维"
!define APP_EXE "SigxorOperations.exe"
!define UNINST_EXE "uninstall.exe"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}"
!define RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
!define SHORTCUT_DESC "SigxorOperations 燧岚运维：数据备份 · 服务器监控 · 软件授权验证 一体化运维平台"

; 旧英文别名（BRAND-05 / BRAND-08：只清理，不再创建）
!define LEGACY_ALIAS_1 "Sigxor Ops"
!define LEGACY_ALIAS_2 "SigXor Ops"

; 清理旧标识留下的开始菜单目录与快捷方式、桌面快捷方式、Run 值、卸载键与旧安装目录
!macro CleanLegacyId LEGACY_ID
  Delete "$SMPROGRAMS\${LEGACY_ID}\*.lnk"
  RMDir "$SMPROGRAMS\${LEGACY_ID}"
  Delete "$SMPROGRAMS\${LEGACY_ID}.lnk"
  Delete "$DESKTOP\${LEGACY_ID}.lnk"
  DeleteRegValue HKCU "${RUN_KEY}" "${LEGACY_ID}"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\${LEGACY_ID}"
  ; 旧安装目录：先删文件再 RMDir
  Delete "$LOCALAPPDATA\Programs\${LEGACY_ID}\${LEGACY_ID}.exe"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_ID}\${LEGACY_ID}.exe.bak"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_ID}\${LEGACY_ID}.exe.rollback"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_ID}\${UNINST_EXE}"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_ID}\NOTICE"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_ID}\*.*"
  RMDir /r "$LOCALAPPDATA\Programs\${LEGACY_ID}"
!macroend

; 清理旧显示名留下的开始菜单目录与快捷方式、桌面快捷方式
!macro CleanLegacyDisplayName LEGACY_NAME
  Delete "$SMPROGRAMS\${LEGACY_NAME}\*.lnk"
  RMDir "$SMPROGRAMS\${LEGACY_NAME}"
  Delete "$SMPROGRAMS\${LEGACY_NAME}.lnk"
  Delete "$DESKTOP\${LEGACY_NAME}.lnk"
!macroend

; 清理所有旧标识、旧显示名与旧别名入口（安装与卸载共用）
!macro CleanAllLegacy
  !insertmacro CleanLegacyId SigxorOps
  !insertmacro CleanLegacyId SigXorOps
  !insertmacro CleanLegacyId fireneb-ops
  !insertmacro CleanLegacyId FirenebOps
  !insertmacro CleanLegacyDisplayName 燧岚运维台
  Delete "$SMPROGRAMS\${LEGACY_ALIAS_1}.lnk"
  Delete "$SMPROGRAMS\${LEGACY_ALIAS_2}.lnk"
  Delete "$DESKTOP\${LEGACY_ALIAS_1}.lnk"
  Delete "$DESKTOP\${LEGACY_ALIAS_2}.lnk"
  DeleteRegValue HKCU "${RUN_KEY}" "${LEGACY_ALIAS_1}"
  DeleteRegValue HKCU "${RUN_KEY}" "${LEGACY_ALIAS_2}"
!macroend

!macro KillLegacyExe LEGACY_EXE
  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${LEGACY_EXE} /F'
  Pop $0
!macroend

!macro KillAllLegacy
  !insertmacro KillLegacyExe SigxorOps.exe
  !insertmacro KillLegacyExe SigXorOps.exe
  !insertmacro KillLegacyExe fireneb-ops.exe
  !insertmacro KillLegacyExe FirenebOps.exe
!macroend

Name "${APP_DISPLAY_NAME}"
OutFile "${OUTFILE}"
BrandingText "${APP_DISPLAY_NAME} ${VERSION}"
InstallDir "$LOCALAPPDATA\Programs\${APP_NAME}"
InstallDirRegKey HKCU "${UNINST_KEY}" "InstallLocation"
RequestExecutionLevel user
ShowInstDetails nevershow
ShowUninstDetails nevershow

VIProductVersion "${VERSION4}"
VIAddVersionKey "ProductName" "${APP_NAME}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "${APP_DISPLAY_NAME} 安装程序"
VIAddVersionKey "CompanyName" "燧岚 (FNSoftware)"
VIAddVersionKey "LegalCopyright" "Copyright (c) 2026 pengcunfu"

; ---------- 界面 ----------
!define MUI_ICON "${ICON_FILE}"
!define MUI_UNICON "${ICON_FILE}"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "安装 ${APP_DISPLAY_NAME} ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "${APP_DISPLAY_NAME}（SigxorOperations）是数据备份、服务器监控与软件授权验证一体化的桌面运维平台。$\r$\n$\r$\n安装到当前用户目录，无需管理员权限；数据目录为 %APPDATA%\SigxorOperations\data，首次启动会只读导入旧目录 %APPDATA%\SigxorOps\data（以及 SigXorOps / FirenebOps 旧目录）。$\r$\n$\r$\n点击「下一步」继续。"
!define MUI_FINISHPAGE_TITLE "${APP_DISPLAY_NAME} 安装完成"
!define MUI_FINISHPAGE_TEXT "${APP_DISPLAY_NAME} ${VERSION} 已安装到你的电脑。$\r$\n$\r$\n启动后自动进入控制台；开始菜单「SigxorOperations」目录下提供「燧岚运维.lnk」一个入口。"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "立即运行 ${APP_DISPLAY_NAME}"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"

; ---------- 组件说明 ----------
LangString DESC_SecMain ${LANG_SIMPCHINESE} "主程序、开始菜单快捷方式与卸载程序。"
LangString DESC_SecDesktop ${LANG_SIMPCHINESE} "在桌面创建 ${APP_DISPLAY_NAME} 快捷方式。"

; ---------- 安装段 ----------
Section "主程序" SecMain
  SectionIn RO
  SetShellVarContext current

  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${APP_EXE} /F'
  Pop $0
  ; 旧标识进程
  !insertmacro KillAllLegacy
  Sleep 300

  ; 清理当前与旧标识（SigxorOps / SigXorOps / fireneb-ops）遗留的开始菜单、桌面快捷方式
  Delete "$SMPROGRAMS\${APP_NAME}\*.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"
  Delete "$SMPROGRAMS\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_DISPLAY_NAME}.lnk"
  Delete "$DESKTOP\${APP_NAME}.lnk"
  Delete "$DESKTOP\${APP_DISPLAY_NAME}.lnk"

  ; 清理旧标识、旧显示名与旧英文别名（安装与卸载共用，BRAND-05 / BRAND-08）
  !insertmacro CleanAllLegacy

  SetOutPath "$INSTDIR"
  File "/oname=${APP_EXE}" "${SRC_EXE}"
  File "/oname=NOTICE" "${SRC_NOTICE}"
  WriteUninstaller "$INSTDIR\${UNINST_EXE}"

  ; 开始菜单目录统一为 SigxorOperations（无空格）；目录内只放「燧岚运维.lnk」一个
  ; 启动快捷方式（BRAND-05）。不创建英文别名与卸载快捷方式，卸载走
  ; Windows「设置 > 应用」中的卸载项。
  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortcut "$SMPROGRAMS\${APP_NAME}\${APP_DISPLAY_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0 SW_SHOWNORMAL "" "${SHORTCUT_DESC}"

  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${APP_DISPLAY_NAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "燧岚 (FNSoftware)"
  WriteRegStr HKCU "${UNINST_KEY}" "Comments" "SigxorOperations 一体化运维平台"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE}"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\${UNINST_EXE}"'
  WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\${UNINST_EXE}" /S'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
SectionEnd

; /o：桌面快捷方式为可选组件，默认不勾选，安装器不得默认在桌面创建快捷方式
Section /o "桌面快捷方式" SecDesktop
  SetShellVarContext current
  CreateShortcut "$DESKTOP\${APP_DISPLAY_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0 SW_SHOWNORMAL "" "${SHORTCUT_DESC}"
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMain} $(DESC_SecMain)
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} $(DESC_SecDesktop)
!insertmacro MUI_FUNCTION_DESCRIPTION_END

; ---------- 卸载段 ----------
Section "Uninstall"
  SetShellVarContext current

  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${APP_EXE} /F'
  Pop $0
  !insertmacro KillAllLegacy
  Sleep 300

  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\${APP_EXE}.bak"
  Delete "$INSTDIR\${APP_EXE}.rollback"
  Delete "$INSTDIR\NOTICE"

  Delete "$SMPROGRAMS\${APP_NAME}\*.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"
  Delete "$SMPROGRAMS\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_DISPLAY_NAME}.lnk"
  Delete "$DESKTOP\${APP_NAME}.lnk"
  Delete "$DESKTOP\${APP_DISPLAY_NAME}.lnk"

  ; 清理旧标识、旧显示名与旧英文别名入口、Run 值、卸载键与旧安装目录
  !insertmacro CleanAllLegacy

  DeleteRegValue HKCU "${RUN_KEY}" "${APP_NAME}"
  DeleteRegKey HKCU "${UNINST_KEY}"

  Delete "$INSTDIR\${UNINST_EXE}"
  RMDir "$INSTDIR"

  ; 用户数据默认保留；仅确认后删除新数据目录，旧标识数据目录保留不动。
  MessageBox MB_YESNO|MB_ICONQUESTION "是否同时删除用户数据（数据库、配置与日志）？$\r$\n$\r$\n位置：$APPDATA\SigxorOperations\data$\r$\n旧目录 $APPDATA\SigxorOps\data、$APPDATA\SigXorOps\data、$APPDATA\FirenebOps\data 不会被删除。$\r$\n选择「否」将保留数据，以后重新安装可继续使用。" /SD IDNO IDNO KeepData
  RMDir /r "$APPDATA\SigxorOperations\data"
  RMDir "$APPDATA\SigxorOperations"
  KeepData:
SectionEnd
