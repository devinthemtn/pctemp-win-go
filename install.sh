#!/usr/bin/env bash
# Build PC Temp (Go/Wails) and install it for the current Windows user, from WSL.
#
#   ./install.sh            build, copy to %LOCALAPPDATA%\Programs\PcTempGo, start it
#   ./install.sh --startup  also add a shortcut so it starts with Windows
#
# Also works for updating: a running copy from that folder is closed before it is
# replaced. A copy of the Rust version running from elsewhere is left alone.
set -euo pipefail
cd "$(dirname "$0")"

startup=0
[[ "${1:-}" == "--startup" ]] && startup=1

# 1. Build the Windows program (needs Go, Node/npm and the wails3 CLI).
wails3 build GOOS=windows
exe=bin/pctemp.exe

localappdata="$(cmd.exe /c 'echo %LOCALAPPDATA%' 2>/dev/null | tr -d '\r')"
win_dir="$localappdata\\Programs\\PcTempGo"
win_exe="$win_dir\\pctemp.exe"

# 2. Close a running copy from the install folder so it can be overwritten.
powershell.exe -NoProfile -Command "
    Get-Process pctemp -ErrorAction SilentlyContinue |
        Where-Object { \$_.Path -eq '$win_exe' } |
        ForEach-Object { Write-Host 'Closing the running widget...'; \$_.CloseMainWindow() | Out-Null; if (-not \$_.WaitForExit(3000)) { \$_.Kill() } }"

# 3. Copy it to %LOCALAPPDATA%\Programs\PcTempGo.
dest="$(wslpath "$localappdata")/Programs/PcTempGo"
mkdir -p "$dest"
cp "$exe" "$dest/"
echo "Installed $win_exe"

# 4. Optional: start with Windows (shortcut in the Startup folder).
if (( startup )); then
    powershell.exe -NoProfile -Command "
        \$s = (New-Object -ComObject WScript.Shell).CreateShortcut(
            [Environment]::GetFolderPath('Startup') + '\\PC Temp (Go).lnk');
        \$s.TargetPath = '$win_exe';
        \$s.WorkingDirectory = '$win_dir';
        \$s.Save()"
    echo "Added a startup shortcut."
fi

# 5. Start it.
powershell.exe -NoProfile -Command "Start-Process '$win_exe'" </dev/null >/dev/null 2>&1
echo "Started PC Temp. It needs LibreHardwareMonitor's web server (Options > Remote Web Server > Run) for readings."
