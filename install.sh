#!/usr/bin/env bash
# Build PC Temp (Go/Wails) and install it for the current user.
#
# From WSL it builds and installs the Windows program (WSL itself has no real
# hardware sensors, so no Linux build is made there):
#   ./install.sh            build, copy to %LOCALAPPDATA%\Programs\PcTempGo, add Start Menu
#                           and Desktop shortcuts ("PC Temp (Go)"), start it
#   ./install.sh --startup  also add a shortcut so it starts with Windows
#
# On Linux (not WSL) it builds the Linux program:
#   ./install.sh            build, copy to ~/.local/bin/pctemp, add a "PC Temp" menu entry, start it
#   ./install.sh --startup  also start it when you log in (~/.config/autostart)
#
# Also works for updating: a running copy from the install folder is closed before it is
# replaced. A copy of the Rust version running from elsewhere is left alone.
set -euo pipefail
cd "$(dirname "$0")"

startup=0
[[ "${1:-}" == "--startup" ]] && startup=1

is_wsl() {
    [[ -n "${WSL_DISTRO_NAME:-}" || -e /proc/sys/fs/binfmt_misc/WSLInterop ]] ||
        grep -qi microsoft /proc/version 2>/dev/null
}

install_linux() {
    # 1. Build (needs Go, Node/npm, the wails3 CLI, a C compiler and GTK 3 + WebKitGTK 4.1).
    if ! wails3 build; then
        echo >&2 "Build failed. Linux builds need a C compiler and the GTK/WebKit development files:"
        echo >&2 "  Debian/Ubuntu: sudo apt install build-essential libgtk-3-dev libwebkit2gtk-4.1-dev"
        echo >&2 "  Fedora:        sudo dnf install gcc gtk3-devel webkit2gtk4.1-devel"
        echo >&2 "  Arch:          sudo pacman -S base-devel gtk3 webkit2gtk-4.1"
        exit 1
    fi

    local bin_dir="$HOME/.local/bin" apps="$HOME/.local/share/applications"
    local icon_dir="$HOME/.local/share/icons/hicolor/256x256/apps"
    local exe="$bin_dir/pctemp"

    # 2. Close a running copy from the install folder so it can be replaced.
    if pkill -x -f "$exe( .*)?" 2>/dev/null; then
        echo "Closing the running widget..."
        for _ in 1 2 3 4 5 6; do pgrep -x -f "$exe( .*)?" >/dev/null || break; sleep 0.5; done
        pkill -9 -x -f "$exe( .*)?" 2>/dev/null || true
    fi

    # 3. Copy it, with its icon.
    mkdir -p "$bin_dir" "$apps" "$icon_dir"
    install -m 755 bin/pctemp "$exe"
    install -m 644 build/appicon.png "$icon_dir/pctemp.png"
    # An icon cache older than the new icon hides it. Touching the theme folder marks the
    # cache as out of date; then rebuild it if there is one.
    local theme_dir="$HOME/.local/share/icons/hicolor"
    touch "$theme_dir"
    if [[ -e "$theme_dir/icon-theme.cache" ]] && command -v gtk-update-icon-cache >/dev/null; then
        gtk-update-icon-cache -q -f -t "$theme_dir" || true
    fi
    echo "Installed $exe"

    # 4. Menu entry, and a login entry if asked.
    cat >"$apps/pctemp.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=PC Temp
Comment=CPU, GPU and disk temperatures, load, network and processes
Exec=$exe
Icon=pctemp
Terminal=false
Categories=System;Monitor;
DESKTOP
    echo "Added a menu entry."
    command -v update-desktop-database >/dev/null && update-desktop-database -q "$apps" || true
    if (( startup )); then
        mkdir -p "$HOME/.config/autostart"
        cp "$apps/pctemp.desktop" "$HOME/.config/autostart/pctemp.desktop"
        echo "It will start when you log in."
    fi

    # 5. Start it, detached from this terminal.
    setsid -f "$exe" </dev/null >/dev/null 2>&1
    echo "Started PC Temp. Readings come from the kernel's sensors (and nvidia-smi for NVIDIA cards)."
}

install_windows() {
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
            ForEach-Object { Write-Host 'Closing the running widget...'; \$_.CloseMainWindow() | Out-Null; if (-not \$_.WaitForExit(3000)) { \$_.Kill() } }
        exit 0"

    # 3. Copy it to %LOCALAPPDATA%\Programs\PcTempGo.
    dest="$(wslpath "$localappdata")/Programs/PcTempGo"
    mkdir -p "$dest"
    cp "$exe" "$dest/"
    echo "Installed $win_exe"

    # 4. Shortcuts: Start Menu (so Windows search finds it) and Desktop, plus Startup if asked.
    #    The icon comes from the program itself (embedded from build/windows/icon.ico).
    shortcut() {  # shortcut <special folder> <description>
        powershell.exe -NoProfile -Command "
            \$s = (New-Object -ComObject WScript.Shell).CreateShortcut(
                [Environment]::GetFolderPath('$1') + '\\PC Temp (Go).lnk');
            \$s.TargetPath = '$win_exe';
            \$s.WorkingDirectory = '$win_dir';
            \$s.IconLocation = '$win_exe,0';
            \$s.Description = 'CPU and GPU temperature widget';
            \$s.Save()"
        echo "Added a $2 shortcut."
    }
    shortcut Programs 'Start Menu'
    shortcut Desktop Desktop
    if (( startup )); then shortcut Startup startup; fi

    # 5. Start it.
    powershell.exe -NoProfile -Command "Start-Process '$win_exe'" </dev/null >/dev/null 2>&1
    echo "Started PC Temp. It needs LibreHardwareMonitor's web server (Options > Remote Web Server > Run) for readings."
}

case "$(uname -s)" in
    Linux)
        if is_wsl; then install_windows; else install_linux; fi ;;
    *)
        echo >&2 "install.sh supports WSL (for Windows) and Linux."
        exit 1 ;;
esac
