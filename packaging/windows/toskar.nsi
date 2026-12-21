; The Windows installer for Toskar Core (#1361). makensis runs on Linux, so
; scripts/build/package-core-release.sh builds it with the other packages.
;
;   makensis -DVERSION=1.18.0 -DFILEVERSION=1.18.0.0 -DSTAGE=<folder> -DOUT=<file.exe> toskar.nsi
;
; It installs for the person who runs it, in the folder scripts/install.ps1
; uses, and asks for no admin rights. setup.ps1 does the rest.
; Silent: toskar-…-setup.exe /S, and uninstall.exe /S, which keeps the data
; unless it's given /DELETEDATA.
Unicode true
!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "x64.nsh"
!include "WinVer.nsh"

!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Toskar"

Name "Toskar"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\Toskar"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "Toskar ${VERSION}"

VIProductVersion "${FILEVERSION}"
VIAddVersionKey "ProductName" "Toskar"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Toskar installer"
VIAddVersionKey "CompanyName" "YEIXIO LLC"
VIAddVersionKey "LegalCopyright" "YEIXIO LLC"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TEXT "This installs Toskar, your own AI, on this computer. It starts now and each time you sign in.$\r$\n$\r$\nIt doesn't need administrator rights."
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Open Toskar"
!define MUI_FINISHPAGE_RUN_FUNCTION OpenToskar
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

!macro Setup ACTION
  nsExec::ExecToLog '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$PLUGINSDIR\setup.ps1" ${ACTION} "$INSTDIR"'
  Pop $0
!macroend

Function .onInit
  ${IfNot} ${RunningX64}
  ${OrIfNot} ${AtLeastWin10}
    MessageBox MB_ICONSTOP "Toskar needs 64-bit Windows 10 or newer." /SD IDOK
    SetErrorLevel 2
    Abort
  ${EndIf}
  ${DisableX64FSRedirection}
FunctionEnd

Function OpenToskar
  ExecShell "open" "http://127.0.0.1:7331"
FunctionEnd

Section "Toskar"
  InitPluginsDir
  File "/oname=$PLUGINSDIR\setup.ps1" "setup.ps1"

  DetailPrint "Getting ready..."
  !insertmacro Setup prepare
  ${If} $0 == 3
    MessageBox MB_ICONSTOP "Another copy of Toskar, such as Toskar Pro, is already running on this computer. Quit it, then run this again." /SD IDOK
    SetErrorLevel 3
    Abort "Another copy of Toskar is running."
  ${ElseIf} $0 != 0
    SetErrorLevel 1
    Abort "Couldn't stop the Toskar that is running."
  ${EndIf}

  ; An older version's files go first, so none are left behind.
  RMDir /r "$INSTDIR\web"
  SetOutPath "$INSTDIR"
  File /r "${STAGE}/*"
  WriteUninstaller "$INSTDIR\uninstall.exe"

  CreateShortcut "$SMPROGRAMS\Toskar.lnk" "http://127.0.0.1:7331" "" "$INSTDIR\toskar.ico"

  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "Toskar"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "YEIXIO LLC"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "URLInfoAbout" "https://toskar.ai"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\toskar.ico"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $1 $2 $3
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" $1

  DetailPrint "Starting Toskar..."
  !insertmacro Setup install
  ${If} $0 == 4
    MessageBox MB_ICONEXCLAMATION "Toskar is installed, but it didn't start within a minute. Its logs are in $LOCALAPPDATA\Toskar\logs." /SD IDOK
    SetErrorLevel 4
  ${ElseIf} $0 != 0
    SetErrorLevel 1
    Abort "Couldn't set Toskar to start when you sign in."
  ${EndIf}
SectionEnd

Function un.onInit
  ${DisableX64FSRedirection}
FunctionEnd

Section "Uninstall"
  InitPluginsDir
  File "/oname=$PLUGINSDIR\setup.ps1" "setup.ps1"
  !insertmacro Setup uninstall
  ${If} $0 != 0
    SetErrorLevel 1
    Abort "Couldn't stop Toskar."
  ${EndIf}

  ; By name, so nothing else someone keeps in this folder goes with it.
  RMDir /r "$INSTDIR\web"
  Delete "$INSTDIR\toskar.exe"
  Delete "$INSTDIR\toskarctl.exe"
  Delete "$INSTDIR\yggdrasil-daemon.exe"
  Delete "$INSTDIR\yggctl.exe"
  Delete "$INSTDIR\toskar.ico"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Toskar.lnk"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"

  ; Chats, memories and models stay unless the person says otherwise.
  ${GetParameters} $1
  ClearErrors
  ${GetOptions} $1 "/DELETEDATA" $2
  ${IfNot} ${Errors}
    RMDir /r "$LOCALAPPDATA\Toskar"
  ${Else}
    IfFileExists "$LOCALAPPDATA\Toskar\*.*" 0 kept
    MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Also delete your chats, memories, settings and downloaded models? This can't be undone." /SD IDNO IDNO kept
    RMDir /r "$LOCALAPPDATA\Toskar"
    kept:
  ${EndIf}
SectionEnd
