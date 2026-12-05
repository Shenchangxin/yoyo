# running.nsh: running-instance check for the interactive installer. Keep this file ASCII only.
#
# Replacing Yoyo.exe fails while it is running, so the directory page offers to terminate it
# (taskkill /T also ends its child processes). Only processes whose image path is exactly
# $INSTDIR\${PRODUCT_EXECUTABLE} are touched, never other programs with the same name.
# Silent installs (/S, the in-app updater) skip this: the updater's helper cleans up leftover
# processes itself (internal/update, stopRunningInstances).
# CIM is used instead of Get-Process because a 32-bit PowerShell cannot read the path of a 64-bit process.
# No quote characters are used inside the PowerShell command, so the command line needs no escaping.

# yoyoCountRunning leaves the number of running ${PRODUCT_EXECUTABLE} processes from $INSTDIR in $0.
# A failed PowerShell call counts as zero, so the installer falls back to its normal retry dialog.
Function yoyoCountRunning
    System::Call 'Kernel32::SetEnvironmentVariable(t "YOYO_DIR", t "$INSTDIR")i.r0'
    System::Call 'Kernel32::SetEnvironmentVariable(t "YOYO_EXE", t "${PRODUCT_EXECUTABLE}")i.r0'
    nsExec::ExecToStack '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "$$t = Join-Path $$env:YOYO_DIR $$env:YOYO_EXE; @(Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -eq $$t }).Count"'
    Pop $1 # exit code
    Pop $0 # output
    StrCmp $1 "0" +2
        StrCpy $0 "0"
    IntOp $0 $0 + 0
FunctionEnd

# yoyoKillRunning terminates those processes together with their child processes.
Function yoyoKillRunning
    System::Call 'Kernel32::SetEnvironmentVariable(t "YOYO_DIR", t "$INSTDIR")i.r0'
    System::Call 'Kernel32::SetEnvironmentVariable(t "YOYO_EXE", t "${PRODUCT_EXECUTABLE}")i.r0'
    nsExec::ExecToStack '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "$$t = Join-Path $$env:YOYO_DIR $$env:YOYO_EXE; Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -eq $$t } | ForEach-Object { & taskkill.exe /F /T /PID $$_.ProcessId | Out-Null }"'
    Pop $1
    Pop $2
FunctionEnd

# yoyoReleaseSilent frees the install directory during silent installs (/S, the in-app updater), where no page runs.
# Stop-Process is used without a process tree on purpose: the updater helper that started this installer may be an
# older Yoyo.exe from $INSTDIR and is this installer's parent, so killing the tree would kill the installer too.
Function yoyoReleaseSilent
    IfSilent 0 done
    System::Call 'Kernel32::SetEnvironmentVariable(t "YOYO_DIR", t "$INSTDIR")i.r0'
    System::Call 'Kernel32::SetEnvironmentVariable(t "YOYO_EXE", t "${PRODUCT_EXECUTABLE}")i.r0'
    nsExec::ExecToStack '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "$$t = Join-Path $$env:YOYO_DIR $$env:YOYO_EXE; Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -eq $$t } | ForEach-Object { Stop-Process -Id $$_.ProcessId -Force -ErrorAction SilentlyContinue }"'
    Pop $1
    Pop $2
    Sleep 1500
  done:
FunctionEnd

# yoyoMoveAside renames an installed ${PRODUCT_EXECUTABLE} to ${PRODUCT_EXECUTABLE}.old before the new file is written.
# Windows refuses to overwrite or delete a running image but allows renaming it, so this works even when the process
# check above missed the instance (for example a process the installer is not allowed to inspect).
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
