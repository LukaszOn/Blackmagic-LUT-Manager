Unicode true
RequestExecutionLevel user
ManifestDPIAware true
SetCompressor /SOLID zlib
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"
!include "WinVer.nsh"

!ifndef APP_VERSION
  !error "APP_VERSION is required"
!endif
!ifndef PROJECT_ROOT
  !error "PROJECT_ROOT is required"
!endif
!ifndef OUTPUT_FILE
  !error "OUTPUT_FILE is required"
!endif
!ifdef SMOKE_TEST
  !define APP_KEY "Software\LUTManagerInstallerTest"
  !define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\LUTManagerInstallerTest"
  !define SHORTCUT_NAME "LUT Manager - installer test"
  !define RUN_KEY "Software\LUTManagerInstallerTestRun"
!else
  !define APP_KEY "Software\LUTManager"
  !define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\LUTManager"
  !define SHORTCUT_NAME "LUT Manager"
  !define RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
!endif

Name "Blackmagic LUT Manager ${APP_VERSION}"
OutFile "${OUTPUT_FILE}"
InstallDir "$LOCALAPPDATA\Programs\LUTManager"
InstallDirRegKey HKCU "${APP_KEY}" "InstallDir"
BrandingText "Blackmagic LUT Manager"
VIProductVersion "${APP_VERSION}.0"
VIAddVersionKey /LANG=1033 "ProductName" "Blackmagic LUT Manager"
VIAddVersionKey /LANG=1045 "ProductName" "LUT Manager"
VIAddVersionKey /LANG=1033 "FileDescription" "Blackmagic LUT Manager Setup"
VIAddVersionKey /LANG=1045 "FileDescription" "Instalator LUT Manager"
VIAddVersionKey /LANG=1033 "FileVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=1045 "FileVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=1033 "ProductVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=1045 "ProductVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=1033 "LegalCopyright" "Blackmagic LUT Manager"
VIAddVersionKey /LANG=1045 "LegalCopyright" "LUT Manager"

!define MUI_ICON "${PROJECT_ROOT}\installer\LUTManager.ico"
!define MUI_UNICON "${PROJECT_ROOT}\installer\LUTManager.ico"
!define MUI_COMPONENTSPAGE_SMALLDESC
!define MUI_DIRECTORYPAGE_TEXT_TOP "$(DirectoryIntro)"
!define MUI_FINISHPAGE_RUN "$INSTDIR\LUTManager.exe"
!define MUI_FINISHPAGE_RUN_TEXT "$(LaunchText)"
!define MUI_FINISHPAGE_RUN_NOTCHECKED
!define MUI_UNCONFIRMPAGE_TEXT_TOP "$(UninstallIntro)"
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_UNPAGE_FINISH
!define MUI_LANGDLL_ALLLANGUAGES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Polish"

LangString DirectoryIntro ${LANG_ENGLISH} "Choose the app folder. Profiles and the LUT library are stored separately and remain available after an update."
LangString DirectoryIntro ${LANG_POLISH} "Wybierz folder programu. Profile i biblioteka LUT-ów są przechowywane osobno i pozostaną dostępne po aktualizacji."
LangString LaunchText ${LANG_ENGLISH} "Run Blackmagic LUT Manager"
LangString LaunchText ${LANG_POLISH} "Uruchom LUT Manager"
LangString UninstallIntro ${LANG_ENGLISH} "Uninstall Blackmagic LUT Manager? Your profiles, LUT library and settings will stay on this computer."
LangString UninstallIntro ${LANG_POLISH} "Odinstalować LUT Manager? Profile, biblioteka LUT-ów i ustawienia pozostaną na tym komputerze."
LangString AppRunning ${LANG_ENGLISH} "Close Blackmagic LUT Manager, including the system tray icon, then run Setup again. If the app is closed, check the folder permissions."
LangString AppRunning ${LANG_POLISH} "Zamknij LUT Manager, również w zasobniku systemowym, i uruchom instalator ponownie. Jeśli program jest zamknięty, sprawdź uprawnienia do folderu."
LangString RequiresX64 ${LANG_ENGLISH} "This version of Blackmagic LUT Manager requires Windows x64 (Intel or AMD)."
LangString RequiresX64 ${LANG_POLISH} "Ta wersja LUT Managera wymaga Windows x64 (Intel lub AMD)."
LangString RequiresWin10 ${LANG_ENGLISH} "Blackmagic LUT Manager requires Windows 10 or later."
LangString RequiresWin10 ${LANG_POLISH} "LUT Manager wymaga Windows 10 lub nowszego."
LangString MissingInstall ${LANG_ENGLISH} "No valid Blackmagic LUT Manager installation was found."
LangString MissingInstall ${LANG_POLISH} "Nie znaleziono poprawnej instalacji LUT Managera."
LangString DesktopShortcutText ${LANG_ENGLISH} "Desktop shortcut"
LangString DesktopShortcutText ${LANG_POLISH} "Skrót na pulpicie"
LangString CoreDescription ${LANG_ENGLISH} "Installs the app, Start menu shortcut and uninstaller."
LangString CoreDescription ${LANG_POLISH} "Program, skrót w menu Start i odinstalowanie."
LangString DesktopDescription ${LANG_ENGLISH} "Adds a shortcut to the app on the desktop."
LangString DesktopDescription ${LANG_POLISH} "Dodaje skrót do programu na pulpicie."
LangString UninstallShortcut ${LANG_ENGLISH} "Uninstall"
LangString UninstallShortcut ${LANG_POLISH} "Odinstaluj"

; Opening with write access detects a running executable. It does not write
; bytes, terminate the app, or interrupt an active USB operation.
!macro ApplicationLockCheck PREFIX
Function ${PREFIX}CheckApplicationClosed
  IfFileExists "$INSTDIR\LUTManager.exe" 0 done
  System::Call 'kernel32::CreateFileW(w "$INSTDIR\LUTManager.exe", i 0xC0000000, i 0, p 0, i 3, i 0, p 0) p.r0'
  ${If} $0 == -1
    MessageBox MB_OK|MB_ICONSTOP "$(AppRunning)" /SD IDOK
    SetErrorLevel 10
    Abort
  ${EndIf}
  System::Call 'kernel32::CloseHandle(p r0)'
done:
FunctionEnd
!macroend
!insertmacro ApplicationLockCheck ""
!insertmacro ApplicationLockCheck "un."

Function .onInit
  StrCpy $LANGUAGE ${LANG_ENGLISH}
  SetShellVarContext current
  SetRegView 64
  !insertmacro MUI_LANGDLL_DISPLAY
  ${IfNot} ${IsNativeAMD64}
    MessageBox MB_OK|MB_ICONSTOP "$(RequiresX64)" /SD IDOK
    SetErrorLevel 2
    Abort
  ${EndIf}
  ${IfNot} ${AtLeastWin10}
    MessageBox MB_OK|MB_ICONSTOP "$(RequiresWin10)" /SD IDOK
    SetErrorLevel 2
    Abort
  ${EndIf}
  Call CheckApplicationClosed
FunctionEnd

Function un.onInit
  StrCpy $LANGUAGE ${LANG_ENGLISH}
  SetShellVarContext current
  SetRegView 64
  ReadINIStr $0 "$INSTDIR\LUTManager.install.ini" "Install" "Product"
  ${If} $0 != "LUTManager"
    MessageBox MB_OK|MB_ICONSTOP "$(MissingInstall)" /SD IDOK
    SetErrorLevel 2
    Abort
  ${EndIf}
  ReadINIStr $0 "$INSTDIR\LUTManager.install.ini" "Install" "Language"
  ${If} $0 == "${LANG_POLISH}"
    StrCpy $LANGUAGE ${LANG_POLISH}
  ${EndIf}
  Call un.CheckApplicationClosed
FunctionEnd

Section "LUT Manager" CoreFiles
  SectionIn RO
  Call CheckApplicationClosed
  SetOutPath "$INSTDIR"
  File "${PROJECT_ROOT}\bin\LUTManager.exe"
  File "${PROJECT_ROOT}\installer\LUTManager.ico"
  File "${PROJECT_ROOT}\THIRD_PARTY_NOTICES.txt"
  File "${PROJECT_ROOT}\CHANGELOG.md"
  File /oname=README.md "${PROJECT_ROOT}\docs\release.md"
  File "${PROJECT_ROOT}\installer\INSTALL.txt"
  File /oname=release.pl.md "${PROJECT_ROOT}\docs\release.pl.md"
  File /oname=INSTALACJA.txt "${PROJECT_ROOT}\installer\INSTALACJA.txt"
  File /oname=LICENSE-INSTALLER.txt "${NSISDIR}\COPYING"
  WriteINIStr "$INSTDIR\LUTManager.install.ini" "Install" "Product" "LUTManager"
  WriteINIStr "$INSTDIR\LUTManager.install.ini" "Install" "Version" "${APP_VERSION}"
  WriteINIStr "$INSTDIR\LUTManager.install.ini" "Install" "Language" "$LANGUAGE"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateDirectory "$SMPROGRAMS\${SHORTCUT_NAME}"
  CreateShortcut "$SMPROGRAMS\${SHORTCUT_NAME}\LUT Manager.lnk" "$INSTDIR\LUTManager.exe" "" "$INSTDIR\LUTManager.ico"
  Delete "$SMPROGRAMS\${SHORTCUT_NAME}\Odinstaluj.lnk"
  Delete "$SMPROGRAMS\${SHORTCUT_NAME}\Uninstall.lnk"
  CreateShortcut "$SMPROGRAMS\${SHORTCUT_NAME}\$(UninstallShortcut).lnk" "$INSTDIR\Uninstall.exe" "" "$INSTDIR\LUTManager.ico"
  WriteRegStr HKCU "${APP_KEY}" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "LUT Manager"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\LUTManager.ico"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '$\"$INSTDIR\Uninstall.exe$\"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '$\"$INSTDIR\Uninstall.exe$\" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" 18000
SectionEnd

Section /o "$(DesktopShortcutText)" DesktopShortcut
  CreateShortcut "$DESKTOP\${SHORTCUT_NAME}.lnk" "$INSTDIR\LUTManager.exe" "" "$INSTDIR\LUTManager.ico"
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${CoreFiles} "$(CoreDescription)"
  !insertmacro MUI_DESCRIPTION_TEXT ${DesktopShortcut} "$(DesktopDescription)"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  Call un.CheckApplicationClosed
  ; Only remove an autostart command that names this exact installation.
  ReadRegStr $0 HKCU "${RUN_KEY}" "LUTManager"
  ${If} $0 == '$\"$INSTDIR\LUTManager.exe$\" gui --background'
    DeleteRegValue HKCU "${RUN_KEY}" "LUTManager"
  ${EndIf}
  Delete "$SMPROGRAMS\${SHORTCUT_NAME}\LUT Manager.lnk"
  Delete "$SMPROGRAMS\${SHORTCUT_NAME}\Odinstaluj.lnk"
  Delete "$SMPROGRAMS\${SHORTCUT_NAME}\Uninstall.lnk"
  RMDir "$SMPROGRAMS\${SHORTCUT_NAME}"
  Delete "$DESKTOP\${SHORTCUT_NAME}.lnk"
  Delete "$INSTDIR\LUTManager.exe"
  Delete "$INSTDIR\LUTManager.ico"
  Delete "$INSTDIR\THIRD_PARTY_NOTICES.txt"
  Delete "$INSTDIR\CHANGELOG.md"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\INSTALL.txt"
  Delete "$INSTDIR\release.pl.md"
  Delete "$INSTDIR\INSTALACJA.txt"
  Delete "$INSTDIR\LICENSE-INSTALLER.txt"
  Delete "$INSTDIR\LUTManager.install.ini"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  ReadRegStr $0 HKCU "${APP_KEY}" "InstallDir"
  ${If} $0 == $INSTDIR
    DeleteRegKey HKCU "${APP_KEY}"
  ${EndIf}
  ReadRegStr $0 HKCU "${UNINSTALL_KEY}" "InstallLocation"
  ${If} $0 == $INSTDIR
    DeleteRegKey HKCU "${UNINSTALL_KEY}"
  ${EndIf}
SectionEnd
