#!/usr/bin/env bash
# ptscry-gui installer (Linux and macOS) - Guido Cauli <guido.cauli@gmail.com>
#
#   ./install.sh [options]            install (run it from the unpacked package)
#   ./install.sh --uninstall [opts]   remove what a previous install put there
#
#   --user       for the current user only: no root needed (the default when not root)
#                  Linux: ptscry-gui, ptscry and ptscry-tui in ~/.local/bin,
#                         menu entry and icons in ~/.local/share; nothing
#                         outside your home (the "senza server" sessions use
#                         that ptscry, run by you)
#                  macOS: ~/Applications/ptscry-gui.app
#   --system     for every user of the computer (the default when root; or use sudo)
#                  Linux: /usr/local/lib/ptscry-gui, launcher in /usr/local/bin,
#                         menu entry and icons in /usr/local/share
#                  macOS: /Applications/ptscry-gui.app
#   --prefix D   Linux: install under D instead of /usr/local or ~/.local
#   --server     Linux, --system: also install the ptscry server of this computer
#                where there is none. Without it a --system install updates a
#                server that is already there, asking first.
#   --no-server  leave the server of this computer alone
#   --server-only  only the server part (as root)
#   --uninstall  remove: --user removes every ptscry program from ~/.local/bin;
#                --system leaves the server (the settings in ~/.config/ptscry
#                are never touched)
#   -h           this help
#
# "ptscry" (the command used by the "senza server" profile) goes next to
# ptscry-gui. The server of this computer (the root monitor) is touched only by
# a --system install: it replaces it with this version (same path, keeping the
# sessions with "ptscry admin reexec"), so that the GUI, the client and the
# server stay the same version. A --user install never goes outside the home.

set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
MODE=""
PREFIX=""
UNINST=0
SERVER=ask
SERVER_PATH=""

usage() { sed -n '2,/^set -e/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; }
say()  { printf '==> %s\n' "$*"; }
fail() { printf 'install: %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case $1 in
    --user) MODE=user ;;
    --system) MODE=system ;;
    --prefix) shift; [ $# -gt 0 ] || fail "--prefix needs a directory"; PREFIX=$1 ;;
    --uninstall) UNINST=1 ;;
    --server) SERVER=yes ;;
    --no-server) SERVER=no ;;
    --server-only) SERVER=only ;;
    --server-path) shift; [ $# -gt 0 ] || fail "--server-path needs a file"; SERVER_PATH=$1 ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
  esac
  shift
done
if [ "$SERVER" = only ]; then
  [ "$(id -u)" = 0 ] || { printf 'install: --server-only needs root\n' >&2; exit 1; }
  MODE=system
fi
if [ -z "$MODE" ]; then
  if [ "$(id -u)" = 0 ]; then MODE=system; else MODE=user; fi
fi
if [ "$MODE" = system ] && [ "$(id -u)" != 0 ]; then
  fail "--system needs root: run it with sudo (or use --user)"
fi
OS=$(uname -s)

# where the files are in the package: next to this script, or in its parent (source tree)
find_file() { # find_file name...
  local n d
  for n in "$@"; do
    for d in "$HERE" "$HERE/.." "$HERE/../gui/assets" "$HERE/assets" "$HERE/../man" "$HERE/../docs"; do
      [ -f "$d/$n" ] && { printf '%s\n' "$d/$n"; return 0; }
    done
  done
  return 1
}

# ---------------------------------------------------------------- Linux ----
linux_dirs() {
  if [ -n "$PREFIX" ]; then
    BASE=$PREFIX
  elif [ "$MODE" = system ]; then
    BASE=/usr/local
  else
    BASE=${HOME}/.local
  fi
  LIB=$BASE/lib/ptscry-gui
  BIN=$BASE/bin
  OLDLIB=""
  if [ "$MODE" = user ]; then
    OLDLIB=$LIB # where versions up to 0.7.5-test put them
    LIB=$BIN    # the programs themselves in ~/.local/bin
  fi
  if [ "$MODE" = user ] && [ -z "$PREFIX" ]; then
    SHARE=${XDG_DATA_HOME:-$HOME/.local/share}
  else
    SHARE=$BASE/share
  fi
}

refresh_caches() {
  command -v update-desktop-database >/dev/null && update-desktop-database "$SHARE/applications" 2>/dev/null || true
  command -v gtk-update-icon-cache >/dev/null && gtk-update-icon-cache -q -t -f "$SHARE/icons/hicolor" 2>/dev/null || true
}

linux_install() {
  linux_dirs
  local gui cli svg f
  gui=$(find_file ptscry-gui) || fail "ptscry-gui not found next to this script (unpack the whole package)"
  cli=$(find_file ptscry) || fail "ptscry not found next to this script"
  say "installing ($MODE) in $LIB"
  mkdir -p "$LIB" "$BIN" "$SHARE/applications" "$SHARE/icons/hicolor/scalable/apps"
  # a link left by an earlier install would make "install" write through it
  local x
  for x in ptscry-gui ptscry ptscry-tui; do [ -L "$LIB/$x" ] && rm -f "$LIB/$x"; done
  install -m 0755 "$gui" "$LIB/ptscry-gui"
  install -m 0755 "$cli" "$LIB/ptscry"
  local tui=""
  if tui=$(find_file ptscry-tui); then install -m 0755 "$tui" "$LIB/ptscry-tui"; fi
  if [ "$LIB" != "$BIN" ]; then
    ln -sf "$LIB/ptscry-gui" "$BIN/ptscry-gui"
    # not over the ptscry-tui of the server package
    if [ -n "$tui" ] && { [ ! -e "$BIN/ptscry-tui" ] || [ -L "$BIN/ptscry-tui" ]; }; then ln -sf "$LIB/ptscry-tui" "$BIN/ptscry-tui"; fi
  fi
  # the private directory of the earlier versions: no longer used
  if [ -n "$OLDLIB" ] && [ -d "$OLDLIB" ]; then
    rm -f "$OLDLIB/ptscry-gui" "$OLDLIB/ptscry" "$OLDLIB/ptscry-tui"
    rmdir "$OLDLIB" 2>/dev/null || true
  fi
  local s f
  for s in 16 24 32 48 64 128 256 512; do
    if f=$(find_file "ptscry-gui-$s.png"); then
      mkdir -p "$SHARE/icons/hicolor/${s}x${s}/apps"
      install -m 0644 "$f" "$SHARE/icons/hicolor/${s}x${s}/apps/ptscry-gui.png"
    fi
  done
  if svg=$(find_file ptscry-gui.svg); then
    install -m 0644 "$svg" "$SHARE/icons/hicolor/scalable/apps/ptscry-gui.svg"
  fi
  local m d
  if m=$(find_file ptscry-gui.1); then
    mkdir -p "$SHARE/man/man1"
    install -m 0644 "$m" "$SHARE/man/man1/ptscry-gui.1"
  fi
  if [ -n "$tui" ] && m=$(find_file ptscry-tui.1); then
    mkdir -p "$SHARE/man/man1"
    install -m 0644 "$m" "$SHARE/man/man1/ptscry-tui.1"
  fi
  mkdir -p "$SHARE/doc/ptscry-gui"
  for d in GUIDA-GUI.md GUI.md LICENSE NOTICE.md; do
    if f=$(find_file "$d"); then install -m 0644 "$f" "$SHARE/doc/ptscry-gui/$d"; fi
  done
  cat > "$SHARE/applications/ptscry-gui.desktop" <<DESK
[Desktop Entry]
Type=Application
Version=1.0
Name=ptscry-gui
GenericName=Terminal multiplexer
GenericName[it]=Multiplexer di terminale
Comment=Persistent terminal sessions, local and remote - Guido Cauli <guido.cauli@gmail.com>
Comment[it]=Sessioni di terminale persistenti, locali e remote - Guido Cauli <guido.cauli@gmail.com>
TryExec=$LIB/ptscry-gui
Exec=$LIB/ptscry-gui
Icon=ptscry-gui
Terminal=false
Categories=System;TerminalEmulator;
Keywords=terminal;terminale;ssh;session;sessione;multiplexer;
StartupWMClass=ptscry-gui
DESK
  chmod 0644 "$SHARE/applications/ptscry-gui.desktop"
  if [ -n "$tui" ]; then
    cat > "$SHARE/applications/ptscry-tui.desktop" <<DESK
[Desktop Entry]
Type=Application
Version=1.0
Name=ptscry-tui
GenericName=Terminal multiplexer (text)
GenericName[it]=Multiplexer di terminale (testo)
Comment=ptscry sessions in panes on a text terminal - Guido Cauli <guido.cauli@gmail.com>
Comment[it]=Sessioni ptscry in pannelli su un terminale di testo - Guido Cauli <guido.cauli@gmail.com>
TryExec=$LIB/ptscry-tui
Exec=$LIB/ptscry-tui
Icon=ptscry-gui
Terminal=true
Categories=System;TerminalEmulator;
Keywords=terminal;terminale;tmux;panes;pannelli;session;sessione;multiplexer;
DESK
    chmod 0644 "$SHARE/applications/ptscry-tui.desktop"
  fi
  refresh_caches
  say "done: run ptscry-gui, or find it in the applications menu"
  case ":$PATH:" in *":$BIN:"*) ;; *) say "note: $BIN is not in your PATH (the menu entry works anyway)" ;; esac
}

linux_uninstall() {
  linux_dirs
  say "removing ($MODE) from $BASE"
  local x
  if [ "$MODE" = user ]; then
    # every ptscry program in ~/.local/bin, files or links, and the old directory
    for x in ptscry-gui ptscry ptscry-tui; do rm -f "$BIN/$x" "$OLDLIB/$x"; done
    rmdir "$OLDLIB" 2>/dev/null || true
  else
    rm -f "$BIN/ptscry-gui"
    [ -L "$BIN/ptscry-tui" ] && rm -f "$BIN/ptscry-tui"
  fi
  rm -f "$SHARE/applications/ptscry-gui.desktop" "$SHARE/applications/ptscry-tui.desktop" "$SHARE/icons/hicolor/scalable/apps/ptscry-gui.svg"
  local s
  for s in 16 24 32 48 64 128 256 512; do rm -f "$SHARE/icons/hicolor/${s}x${s}/apps/ptscry-gui.png"; done
  rm -f "$SHARE/man/man1/ptscry-gui.1" "$SHARE/man/man1/ptscry-tui.1" "$SHARE/doc/ptscry-gui/GUIDA-GUI.md" "$SHARE/doc/ptscry-gui/GUI.md" \
    "$SHARE/doc/ptscry-gui/LICENSE" "$SHARE/doc/ptscry-gui/NOTICE.md"
  rmdir "$SHARE/doc/ptscry-gui" 2>/dev/null || true
  if [ "$LIB" != "$BIN" ]; then
    rm -f "$LIB/ptscry-gui" "$LIB/ptscry" "$LIB/ptscry-tui"
    rmdir "$LIB" 2>/dev/null || true
  fi
  refresh_caches
  say "done (the settings in ~/.config/ptscry were left alone)"
}

# --------------------------------------------------------- Linux server ----
# The program the monitor runs: the ExecStart of its unit, else the ptscry in
# the PATH (root-owned), else nothing (no server here).
server_path() {
  local u l p
  for u in /etc/systemd/system/ptscry-monitor.service /usr/lib/systemd/system/ptscry-monitor.service /lib/systemd/system/ptscry-monitor.service; do
    [ -f "$u" ] || continue
    l=$(sed -n 's/^ExecStart=[-@:+!]*\([^ ]*\).*/\1/p' "$u" | head -n1)
    [ -n "$l" ] && { printf '%s\n' "$l"; return 0; }
  done
  p=$(command -v ptscry 2>/dev/null || true)
  if [ -n "$p" ] && [ "$(stat -c %u "$p" 2>/dev/null)" = 0 ]; then printf '%s\n' "$p"; return 0; fi
  return 1
}

version_of() { { "$1" version 2>&1 || true; } | sed -n 's/.* v\([0-9][0-9.]*[^ ]*\) .*/\1/p' | sed -n 1p; }

# server_install: as root. Replaces the server's program (or installs it in
# /usr/local/bin with its unit, never enabled nor started), then moves the
# running monitor to it keeping the sessions.
server_install() {
  local cli path old new running f
  cli=$(find_file ptscry) || fail "ptscry not found next to this script"
  new=$(version_of "$cli")
  path=$SERVER_PATH
  case "$path" in /*) ;; *) path=$(server_path || true) ;; esac
  running=0
  command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet ptscry-monitor 2>/dev/null && running=1
  # without systemd: a monitor that answers (asked with the new program: the
  # old one may be gone from the disk while the monitor still runs)
  if [ "$running" = 0 ] && "$cli" admin list >/dev/null 2>&1; then running=1; fi
  old=""
  if [ -n "$path" ] && [ -e "$path" ]; then
    old=$(version_of "$path")
    say "server: $path ${old:-(version unknown)} -> $new"
    if command -v dpkg >/dev/null 2>&1 && dpkg -S "$path" >/dev/null 2>&1; then
      say "note: $path belongs to a package; the next upgrade of that package will replace it again"
    elif command -v rpm >/dev/null 2>&1 && rpm -qf "$path" >/dev/null 2>&1; then
      say "note: $path belongs to a package; the next upgrade of that package will replace it again (rpm -V will list it)"
    fi
  elif [ -n "$path" ]; then
    # the service names it but the file is gone (the monitor may still run it)
    say "server: $path is missing: installing $new there"
  else
    path=/usr/local/bin/ptscry
    say "server: new installation in $path"
  fi
  # replace it in one step: a running monitor keeps the old program until the re-exec
  install -o root -g root -m 0755 "$cli" "$path.new.$$" && mv -f "$path.new.$$" "$path"
  if [ "$path" = /usr/local/bin/ptscry ] && [ ! -e /usr/bin/ptscry ]; then
    ln -s /usr/local/bin/ptscry /usr/bin/ptscry  # RHEL: /usr/local/bin is not in sudo's PATH
  fi
  # what a first installation needs (never over existing files)
  if [ ! -e /etc/systemd/system/ptscry-monitor.service ] && [ ! -e /usr/lib/systemd/system/ptscry-monitor.service ] && [ ! -e /lib/systemd/system/ptscry-monitor.service ]; then
    if f=$(find_file ptscry-monitor.service); then
      sed "s|/usr/local/bin/ptscry|$path|g" "$f" > /etc/systemd/system/ptscry-monitor.service
      chmod 0644 /etc/systemd/system/ptscry-monitor.service
      command -v systemctl >/dev/null 2>&1 && systemctl daemon-reload >/dev/null 2>&1 || true
    fi
  fi
  install -d -m 0755 /etc/ptscry
  if [ ! -e /etc/ptscry/ptscry.conf ] && f=$(find_file ptscry.conf.example); then install -m 0644 "$f" /etc/ptscry/ptscry.conf; fi
  if [ ! -e /etc/tmpfiles.d/ptscry.conf ] && [ ! -e /usr/lib/tmpfiles.d/ptscry.conf ] && f=$(find_file ptscry.tmpfiles); then
    install -m 0644 "$f" /etc/tmpfiles.d/ptscry.conf
    command -v systemd-tmpfiles >/dev/null 2>&1 && systemd-tmpfiles --create /etc/tmpfiles.d/ptscry.conf >/dev/null 2>&1 || true
  fi
  local g
  for g in ptscry ptscry-admins; do getent group "$g" >/dev/null 2>&1 || groupadd -r "$g" || true; done
  for f in ptscry.1 ptscry-tui.1; do
    if m=$(find_file "$f"); then install -d -m 0755 /usr/local/share/man/man1; install -m 0644 "$m" "/usr/local/share/man/man1/$f"; fi
  done
  if m=$(find_file ptscry.conf.5); then install -d -m 0755 /usr/local/share/man/man5; install -m 0644 "$m" /usr/local/share/man/man5/ptscry.conf.5; fi
  if [ "$running" = 1 ]; then
    say "server: moving the running monitor to $new, keeping the sessions (ptscry admin reexec)"
    if "$path" admin reexec; then
      say "server: updated"
    else
      say "server: the monitor did not switch and keeps running ${old:-the old version} (see the message above); the sessions are untouched"
      return 1
    fi
  elif [ -z "${old:-}" ]; then
    say "server installed (not enabled): ptscry setup, then systemctl enable --now ptscry-monitor && ptscry check (man ptscry)"
  else
    say "server updated (the monitor is not running: systemctl start ptscry-monitor)"
  fi
}

# user_server_note (--user): nothing outside the home is changed. It says
# whether the "senza server" host still runs the old program, and whether the
# root server of the computer is of another version (to update it: sudo).
user_server_note() {
  local cli new p e path old
  cli=$(find_file ptscry) || return 0
  new=$(version_of "$cli")
  [ "$SERVER" = yes ] && say "note: --server is for --system installs (the server of the computer needs root); in your home \"ptscry\" is already $BIN/ptscry"
  for p in /proc/[0-9]*; do
    [ "$(stat -c %u "$p" 2>/dev/null)" = "$(id -u)" ] || continue
    case "$(tr '\0' ' ' < "$p/cmdline" 2>/dev/null)" in *"ptscry host"*) ;; *) continue ;; esac
    e=$(readlink "$p/exe" 2>/dev/null || true)
    case "$e" in *" (deleted)"|"$OLDLIB"/*)
      say "note: your ptscry host (sessions without server, pid ${p#/proc/}) still runs the old program: it switches when it ends; \"ptscry stop\" ends it now, with its sessions"
      break ;;
    esac
  done
  path=$(server_path || true)
  if [ -n "$path" ] && [ -e "$path" ] && [ "$(stat -c %u "$path" 2>/dev/null)" = 0 ]; then
    old=$(version_of "$path")
    if [ "$old" != "$new" ]; then
      say "note: the ptscry server of this computer ($path) is ${old:-of an unknown version}: to update it to $new, as root: sudo ./install.sh --server-only"
    fi
  fi
}

# path_note: the ptscry found first in the PATH, if it is not this version.
path_note() {
  local p v cli
  cli=$(find_file ptscry) || return 0
  p=$(command -v ptscry 2>/dev/null || true)
  [ -n "$p" ] || return 0
  v=$(version_of "$p")
  if [ "$v" != "$(version_of "$cli")" ]; then
    say "note: \"ptscry\" in your PATH is $p (${v:-?}), not this version: remove that copy, or put the right one first"
  fi
}

# server_step: after the GUI, the server of this computer (Linux).
server_step() {
  [ "$OS" = Linux ] || return 0
  [ "$SERVER" = no ] && return 0
  if [ "$MODE" = user ]; then
    user_server_note
    return 0
  fi
  local path cli old new
  cli=$(find_file ptscry) || return 0
  new=$(version_of "$cli")
  path=$(server_path || true)
  old=""
  [ -n "$path" ] && [ -e "$path" ] && old=$(version_of "$path")
  if [ "$SERVER" = ask ]; then
    if [ -z "$path" ]; then
      say "note: no ptscry server on this computer (the GUI works without it); to install it too: ./install.sh --server"
      return 0
    fi
    if [ "$old" = "$new" ]; then
      say "server: $path is already $new"
      return 0
    fi
    if [ ! -t 0 ]; then
      say "note: the ptscry server here is ${old:-?}, this package is $new: to update it too: ./install.sh --server"
      return 0
    fi
    printf '==> the ptscry server of this computer (%s) is %s; update it to %s too? [Y/n] ' "$path" "${old:-of an unknown version}" "$new"
    local a=""; read -r a || true
    case "$a" in n|N|no|NO) say "server left at ${old:-?}"; return 0 ;; esac
  fi
  if [ "$(id -u)" = 0 ]; then
    server_install
  elif command -v sudo >/dev/null 2>&1; then
    say "server: root is needed (sudo)"
    sudo "$HERE/$(basename "$0")" --server-only ${path:+--server-path "$path"}
  else
    fail "updating the server needs root: run \"$HERE/$(basename "$0") --server-only\" as root"
  fi
}

# ---------------------------------------------------------------- macOS ----
mac_app() {
  if [ -n "$PREFIX" ]; then APPDIR=$PREFIX
  elif [ "$MODE" = system ]; then APPDIR=/Applications
  else APPDIR=$HOME/Applications; fi
  APP=$APPDIR/ptscry-gui.app
}

mac_install() {
  mac_app
  local gui cli icns ver
  gui=$(find_file ptscry-gui) || fail "ptscry-gui not found next to this script"
  cli=$(find_file ptscry) || fail "ptscry not found next to this script"
  icns=$(find_file ptscry-gui.icns) || fail "ptscry-gui.icns not found"
  ver=$("$gui" -version 2>/dev/null | awk "{print \$2}") || true
  say "installing ($MODE) $APP"
  rm -rf "$APP"
  mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
  install -m 0755 "$gui" "$APP/Contents/MacOS/ptscry-gui"
  install -m 0755 "$cli" "$APP/Contents/MacOS/ptscry"
  local tui
  if tui=$(find_file ptscry-tui); then install -m 0755 "$tui" "$APP/Contents/MacOS/ptscry-tui"; fi
  install -m 0644 "$icns" "$APP/Contents/Resources/ptscry-gui.icns"
  cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleName</key><string>ptscry-gui</string>
  <key>CFBundleDisplayName</key><string>ptscry-gui</string>
  <key>CFBundleIdentifier</key><string>org.ptscry.gui</string>
  <key>CFBundleExecutable</key><string>ptscry-gui</string>
  <key>CFBundleIconFile</key><string>ptscry-gui</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${ver:-0.9.3-gui}</string>
  <key>CFBundleVersion</key><string>${ver:-0.9.3-gui}</string>
  <key>NSHumanReadableCopyright</key><string>Guido Cauli &lt;guido.cauli@gmail.com&gt;</string>
  <key>LSMinimumSystemVersion</key><string>10.13</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>LSApplicationCategoryType</key><string>public.app-category.developer-tools</string>
</dict></plist>
PLIST
  # unsigned binaries copied from elsewhere may carry the quarantine flag
  xattr -dr com.apple.quarantine "$APP" 2>/dev/null || true
  say "done: open it from $APPDIR (Launchpad / Finder)"
}

mac_uninstall() {
  mac_app
  say "removing $APP"
  rm -rf "$APP"
  say "done (the settings in ~/.config/ptscry were left alone)"
}

if [ "$SERVER" = only ]; then
  [ "$OS" = Linux ] || fail "the server exists only on Linux"
  server_install
  exit $?
fi
case "$OS" in
  Linux)  if [ $UNINST = 1 ]; then linux_uninstall; else linux_install; server_step; path_note; fi ;;
  Darwin) if [ $UNINST = 1 ]; then mac_uninstall; else mac_install; fi ;;
  *) fail "unsupported system: $OS (on Windows use install.bat)" ;;
esac
