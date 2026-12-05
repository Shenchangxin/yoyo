# running.nsh: running-instance handling for the installer. Keep this file ASCII only.
#
# Replacing Yoyo.exe fails while it is running, so the installer frees the install directory first:
#   - Interactive installs: the directory page offers to terminate it (taskkill /T also ends its child processes).
#   - Silent installs (/S, the in-app updater): .onInit terminates it by itself, because no page runs. The installer
#     is the one place that always comes from the NEW version, so an old client whose updater helper does not clean up
#     (or does not wait long enough) still gets a working upgrade. If the process cannot be ended, the installer exits
#     with YOYO_EXIT_STILL_RUNNING instead of failing half way through the file copy.
# Only processes whose image path is exactly $INSTDIR\${PRODUCT_EXECUTABLE} are touched, never other programs with the same name.
# CIM is used instead of Get-Process because a 32-bit PowerShell cannot read the path of a 64-bit process.
# No quote characters are used inside the PowerShell command, so the command line needs no escaping.

# Exit code of a silent install that could not stop a running Yoyo (32 = ERROR_SHARING_VIOLATION).
!define YOYO_EXIT_STILL_RUNNING 32

# Shared PowerShell prologue: $found holds the running ${PRODUCT_EXECUTABLE} processes from $INSTDIR.
# YOYO_SELF is the installer's own process id in silent mode and 0 otherwise. In silent mode the installer's parent
# is spared: the updater helper that started it may be an older Yoyo.exe from $INSTDIR (elevated, --yoyo-nsis-apply),
# and it must live on to see the installer finish and start the new version.
!define YOYO_PS_FIND "$$t = Join-Path $$env:YOYO_DIR $$env:YOYO_EXE; $$me = [int]$$env:YOYO_SELF; $$par = 0; if ($$me -gt 0) { $$par = [int](Get-CimInstance Win32_Process | Where-Object { $$_.ProcessId -eq $$me }).ParentProcessId }; $$found = Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -eq $$t -and $$_.ProcessId -ne $$par };"

# yoyoSetEnv passes the install directory, the executable name and (silent mode only) the installer's process id
# to the PowerShell commands below through environment variables, which avoids any quoting in the command line.
Function yoyoSetEnv
    System::Call 'Kernel32::SetEnvironmentVariable(t "YOYO_DIR", t "$INSTDIR")i.r0'
    System::Call 'Kernel32::SetEnvironmentVariable(t "YOYO_EXE", t "${PRODUCT_EXECUTABLE}")i.r0'
    StrCpy $1 0
    IfSilent 0 +2
        System::Call 'Kernel32::GetCurrentProcessId()i.r1'
    System::Call 'Kernel32::SetEnvironmentVariable(t "YOYO_SELF", t "$1")i.r0'
FunctionEnd

# yoyoCountRunning leaves the number of running ${PRODUCT_EXECUTABLE} processes from $INSTDIR in $0.
# A failed PowerShell call counts as zero, so the installer falls back to its normal retry dialog.
Function yoyoCountRunning
    Call yoyoSetEnv
    nsExec::ExecToStack '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "${YOYO_PS_FIND} @($$found).Count"'
    Pop $1 # exit code
    Pop $0 # output
    StrCmp $1 "0" +2
        StrCpy $0 "0"
    IntOp $0 $0 + 0
FunctionEnd

# yoyoKillRunning terminates those processes together with their child processes (interactive installs).
Function yoyoKillRunning
    Call yoyoSetEnv
    nsExec::ExecToStack '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "${YOYO_PS_FIND} $$found | ForEach-Object { & taskkill.exe /F /T /PID $$_.ProcessId | Out-Null }"'
    Pop $1
    Pop $2
FunctionEnd

# yoyoStopRunning terminates those processes without their process tree (silent installs). The tree is left alone on
# purpose: the installer's parent is spared above, but taskkill /T could still reach it through a stale parent id.
Function yoyoStopRunning
    Call yoyoSetEnv
    nsExec::ExecToStack '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "${YOYO_PS_FIND} $$found | ForEach-Object { Stop-Process -Id $$_.ProcessId -Force -ErrorAction SilentlyContinue }"'
    Pop $1
    Pop $2
FunctionEnd

# yoyoReleaseSilent is called from .onInit and frees the install directory during silent installs (/S, the in-app
# updater). /D= is applied before .onInit runs, so $INSTDIR already points at the directory being upgraded.
# It waits up to 10 seconds for the processes to disappear; if any survive, the installer exits with
# YOYO_EXIT_STILL_RUNNING so the caller sees a clear failure instead of a half-replaced installation.
Function yoyoReleaseSilent
    IfSilent 0 done
    Call yoyoCountRunning
    IntCmp $0 0 done done
    Call yoyoStopRunning
    StrCpy $3 0
  waitExit:
    Call yoyoCountRunning
    IntCmp $0 0 done
    IntOp $3 $3 + 1
    IntCmp $3 20 stuck
    Sleep 500
    Goto waitExit
  stuck:
    SetErrorLevel ${YOYO_EXIT_STILL_RUNNING}
    Abort
  done:
FunctionEnd

# yoyoMoveAside renames an installed ${PRODUCT_EXECUTABLE} to ${PRODUCT_EXECUTABLE}.old before the new file is written.
# Windows refuses to overwrite or delete a running image but allows renaming it, so this works even when the process
# check above missed the instance (for example a process the installer is not allowed to inspect) or when the updater
# helper that spawned the installer is itself an older ${PRODUCT_EXECUTABLE} from $INSTDIR.
# A failed rename is ignored: the file copy that follows then reports the real error as before.
Function yoyoMoveAside
    IfFileExists "$INSTDIR\${PRODUCT_EXECUTABLE}" 0 done
    ClearErrors
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}.old"
    ClearErrors
    Rename "$INSTDIR\${PRODUCT_EXECUTABLE}" "$INSTDIR\${PRODUCT_EXECUTABLE}.old"
    ClearErrors
  done:
FunctionEnd

# yoyoConfirmClose is the leave callback of the directory page. Abort keeps the user on that page.
Function yoyoConfirmClose
    IfSilent done
    Call yoyoCountRunning
    IntCmp $0 0 done done
    MessageBox MB_YESNO|MB_ICONEXCLAMATION "$(RUNNING_PROMPT)" IDYES terminate
    Abort
  terminate:
    Call yoyoKillRunning
    StrCpy $3 0
  waitExit:
    Call yoyoCountRunning
    IntCmp $0 0 done
    IntOp $3 $3 + 1
    IntCmp $3 10 stuck
    Sleep 1000
    Goto waitExit
  stuck:
    MessageBox MB_OK|MB_ICONSTOP "$(RUNNING_STUCK)"
    Abort
  done:
FunctionEnd
