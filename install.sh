#!/usr/bin/env bash
# Build PC Temp (Go/Wails) and install it for the current user. `task install` runs this.
#
# From WSL it builds and installs the Windows program (WSL itself has no real
# hardware sensors, so no Linux build is made there):
#   ./install.sh            build, copy to %LOCALAPPDATA%\Programs\PcTempGo, add Start Menu
#                           and Desktop shortcuts ("PC Temp (Go)") and ~/.local/bin/pctemp-win, start it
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
    # 1. Build (needs Go, Node/npm, the wails3 CLI, a C compiler and GTK 4 + WebKitGTK 6.0).
    if ! wails3 build; then
        echo >&2 "Build failed. Linux builds need a C compiler and the GTK/WebKit development files:"
        echo >&2 "  Debian/Ubuntu: sudo apt install build-essential libgtk-4-dev libwebkitgtk-6.0-dev libx11-dev"
        echo >&2 "  Fedora:        sudo dnf install gcc gtk4-devel webkitgtk6.0-devel libX11-devel"
        echo >&2 "  Arch:          sudo pacman -S base-devel gtk4 webkitgtk-6.0 libx11"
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

    # 5. pctemp-win, to start it from the WSL shell without holding the shell.
    mkdir -p "$HOME/.local/bin"
    cat >"$HOME/.local/bin/pctemp-win" <<WRAPPER
#!/usr/bin/env bash
# Starts the Windows PC Temp from WSL. Written by pctemp-win-go's install.sh.
nohup "$dest/pctemp.exe" "\$@" >/dev/null 2>&1 &
disown
WRAPPER
    chmod 755 "$HOME/.local/bin/pctemp-win"
    echo "Installed ~/.local/bin/pctemp-win, which starts it from WSL."

    # 6. Start it.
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
