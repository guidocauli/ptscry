#!/usr/bin/env bash
# ptscry-gui installer (Linux and macOS) - Guido Cauli <guido.cauli@gmail.com>
#
#   ./install.sh                      guided installation (wizard), when run in a terminal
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
#   --uninstall-server  Linux, as root: stop the monitor (every session ends) and
#                remove the server: its program, service, man pages; the
#                configuration and the groups stay, unless --purge
#   --purge      with --uninstall-server: also /etc/ptscry, /var/lib/ptscry, the groups ptscry and
#                ptscry-admins, the front-end account, the PAM, sysctl and
#                logrotate files. The audit logs and recordings in /var/log/ptscry
#                are never removed (they are evidence): the installer says how
#   --wizard     the guided installation even with other options or no terminal
#   --no-wizard  no questions: what the options say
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
WIZARD=auto
UNSRV=0
PURGE=0
NARGS=$#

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
    --uninstall-server) UNSRV=1 ;;
    --purge) PURGE=1 ;;
    --wizard) WIZARD=yes ;;
    --no-wizard) WIZARD=no ;;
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
  if [ "$MODE" = system ] && sp=$(server_path) && [ -e "$sp" ]; then say "note: the ptscry server ($sp) stays: to remove it too: ./install.sh --uninstall-server [--purge]"; fi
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
  # PAM (pam_service = ptscry: without it the monitor refuses to start), as the
  # packages and "make install" do; logrotate; ptrace_scope >= 1 (never lowered)
  # written for this distribution (account stack, installed modules); an
  # existing one is kept unless it includes a PAM service missing here
  if f=$(find_file ptscry-pam.sh); then
    sh "$f" --fix /etc/pam.d/ptscry
    say "server: /etc/pam.d/ptscry ready ($(sed -n 's/^account *include *//p' /etc/pam.d/ptscry | head -n1))"
  elif [ ! -e /etc/pam.d/ptscry ]; then
    say "server: WARNING: /etc/pam.d/ptscry is missing and this package has no ptscry-pam.sh: the monitor will not start"
  fi
  if [ ! -e /etc/logrotate.d/ptscry ] && [ -d /etc/logrotate.d ] && f=$(find_file ptscry.logrotate); then
    install -o root -g root -m 0644 "$f" /etc/logrotate.d/ptscry
  fi
  local cur
  cur=$(cat /proc/sys/kernel/yama/ptrace_scope 2>/dev/null || true)
  if [ -n "$cur" ] && [ "$cur" -lt 1 ] && [ ! -e /etc/sysctl.d/60-ptscry.conf ]; then
    printf '# ptscry - Guido Cauli <guido.cauli@gmail.com>\nkernel.yama.ptrace_scope = 1\n' > /etc/sysctl.d/60-ptscry.conf
    sysctl -q -p /etc/sysctl.d/60-ptscry.conf >/dev/null 2>&1 || true
    say "server: kernel.yama.ptrace_scope = 1 (/etc/sysctl.d/60-ptscry.conf)"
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
    is_ptscry "$p" host || continue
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

# is_ptscry /proc/PID SUB: the process is "ptscry SUB ..." (its program is
# called ptscry and its first argument is SUB), not a shell or an editor whose
# command line merely mentions it
is_ptscry() {
  local a0 a1
  { IFS= read -r -d '' a0 && IFS= read -r -d '' a1; } < "$1/cmdline" 2>/dev/null || return 1
  [ "${a0##*/}" = ptscry ] && [ "$a1" = "$2" ]
}

# server_sessions: how many sessions the running monitor has ("" = unknown)
server_sessions() {
  local p=$1 out
  [ -n "$p" ] && [ -x "$p" ] || return 0
  out=$("$p" admin list 2>/dev/null) || return 0
  case "$out" in "no sessions"*) echo 0 ;; *) printf '%s\n' "$out" | sed 1d | grep -c . || true ;; esac
}

# server_uninstall: as root. Stops the monitor (the sessions end: fail closed)
# and removes what the installer or "make install" put in place. A packaged
# server (deb/rpm) is removed with its package manager instead.
server_uninstall() {
  [ "$(id -u)" = 0 ] || fail "removing the server needs root"
  local path n u fe f q g pkg=""
  path=$SERVER_PATH
  case "$path" in /*) ;; *) path=$(server_path || true) ;; esac
  if [ -n "$path" ] && [ -e "$path" ]; then
    if command -v dpkg >/dev/null 2>&1 && dpkg -S "$path" >/dev/null 2>&1; then pkg=$(dpkg -S "$path" 2>/dev/null | cut -d: -f1 | head -n1)
    elif command -v rpm >/dev/null 2>&1 && rpm -qf "$path" >/dev/null 2>&1; then pkg=$(rpm -qf --qf '%{NAME}' "$path" 2>/dev/null); fi
  fi
  if [ -n "$pkg" ]; then
    say "the server comes from the package $pkg: remove it with the package manager"
    if command -v apt-get >/dev/null 2>&1; then say "  sudo apt remove $pkg   (apt purge $pkg: also the configuration)"; else say "  sudo dnf remove $pkg"; fi
    return 1
  fi
  n=$(server_sessions "${path:-}")
  case "$n" in ""|0) ;; *) say "server: the monitor has $n open session(s): they end now" ;; esac
  if command -v systemctl >/dev/null 2>&1 && systemctl cat ptscry-monitor >/dev/null 2>&1; then
    systemctl disable --now ptscry-monitor >/dev/null 2>&1 || true
    say "server: service ptscry-monitor stopped and disabled"
  fi
  # without systemd (or started by hand): the monitor processes of root
  for q in /proc/[0-9]*; do
    [ "$(stat -c %u "$q" 2>/dev/null)" = 0 ] || continue
    if is_ptscry "$q" monitor; then kill -TERM "${q#/proc/}" 2>/dev/null || true; fi
  done
  u=/etc/systemd/system/ptscry-monitor.service
  if [ -f "$u" ] && grep -q "ptscry monitor" "$u"; then rm -f "$u"; say "server: removed $u"; fi
  command -v systemctl >/dev/null 2>&1 && systemctl daemon-reload >/dev/null 2>&1 || true
  if [ -n "$path" ] && { [ -e "$path" ] || [ -L "$path" ]; }; then rm -f "$path"; say "server: removed $path"; fi
  if [ -L /usr/bin/ptscry ] && { [ ! -e /usr/bin/ptscry ] || [ "$(readlink /usr/bin/ptscry)" = "${path:-/usr/local/bin/ptscry}" ]; }; then rm -f /usr/bin/ptscry; fi
  rm -f /usr/local/share/man/man1/ptscry.1 /usr/local/share/man/man1/ptscry-tui.1 /usr/local/share/man/man5/ptscry.conf.5
  if [ -f /etc/tmpfiles.d/ptscry.conf ] && grep -q ptscry /etc/tmpfiles.d/ptscry.conf; then rm -f /etc/tmpfiles.d/ptscry.conf; fi
  rm -f /run/ptscry/monitor.sock 2>/dev/null || true
  if [ "$PURGE" = 1 ]; then
    fe=$(sed -n 's/^[[:space:]]*frontend_user[[:space:]]*=[[:space:]]*\([^[:space:]#]*\).*/\1/p' /etc/ptscry/ptscry.conf 2>/dev/null | head -n1)
    fe=${fe:-ptscry-fe}
    if getent passwd "$fe" 2>/dev/null | grep -q "ptscry ssh front-end"; then userdel "$fe" 2>/dev/null && say "server: removed the front-end account $fe"; fi
    if [ -d /etc/ptscry ]; then rm -rf /etc/ptscry; say "server: removed /etc/ptscry (configuration, front-end keys, TOTP secrets)"; fi
    if [ -d /var/lib/ptscry ]; then rm -rf /var/lib/ptscry; say "server: removed /var/lib/ptscry (audit seal state; the sealed log stays verifiable with its verification key)"; fi
    for g in ptscry-admins ptscry; do
      if getent group "$g" >/dev/null 2>&1 && groupdel "$g" 2>/dev/null; then say "server: removed the group $g"; fi
    done
    for f in /etc/pam.d/ptscry /etc/pam.d/ptscry.bak /etc/logrotate.d/ptscry /etc/sysctl.d/60-ptscry.conf; do
      if [ -f "$f" ] && grep -q -i ptscry "$f"; then rm -f "$f"; say "server: removed $f"; fi
    done
  else
    say "server: kept /etc/ptscry and the groups ptscry, ptscry-admins (--purge removes them too)"
  fi
  if [ -d /var/log/ptscry ]; then
    say "server: the audit log and the recordings stay in /var/log/ptscry (evidence: keep them as your retention policy says; then: rm -rf /var/log/ptscry)"
  fi
  rmdir /run/ptscry 2>/dev/null || true
  say "server removed"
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

# ---------------------------------------------------------------- wizard ----
# The guided installation: what is on this computer, what to do, the next steps.
ask_yn() { # ask_yn "question" Y|N -> 0 = yes
  local a="" def=$2
  printf '%s [%s] ' "$1" "$([ "$def" = Y ] && echo S/n || echo s/N)" > /dev/tty
  read -r a < /dev/tty || true
  case "$a" in
    s|S|si|SI|sì|y|Y|yes) return 0 ;;
    n|N|no|NO) return 1 ;;
    *) [ "$def" = Y ] ;;
  esac
}

as_root() { # as_root cmd...: directly when root, else with sudo
  if [ "$(id -u)" = 0 ]; then "$@"; return; fi
  command -v sudo >/dev/null 2>&1 || { echo "  serve root, ma sudo non c'e': esegui da root: $*"; return 1; }
  sudo "$@"
}

wizard_state() { # the state of this computer, in words
  local p v me
  linux_dirs
  me=""; [ -x "$BIN/ptscry" ] && me=$(version_of "$BIN/ptscry")
  WZ_ME=${me:-}
  WZ_SRV=$(server_path || true)
  WZ_SRVV=""
  [ -n "$WZ_SRV" ] && [ -e "$WZ_SRV" ] && [ "$(stat -c %u "$WZ_SRV" 2>/dev/null)" = 0 ] && WZ_SRVV=$(version_of "$WZ_SRV")
  WZ_ACTIVE=no; WZ_ENABLED=no
  if command -v systemctl >/dev/null 2>&1; then
    systemctl is-active --quiet ptscry-monitor 2>/dev/null && WZ_ACTIVE=yes
    systemctl is-enabled --quiet ptscry-monitor 2>/dev/null && WZ_ENABLED=yes
  fi
  # started by hand or without systemd: its socket answers
  # (a refusal also proves that it is running)
  if [ "$WZ_ACTIVE" = no ] && [ -S /run/ptscry/monitor.sock ] && [ -n "$WZ_SRVV" ]; then
    case "$("$WZ_SRV" admin list 2>&1)" in *"not running"*|*"cannot reach"*) ;; *) WZ_ACTIVE=yes ;; esac
  fi
  return 0
}

wizard() {
  local cli new choice self
  cli=$(find_file ptscry) || fail "ptscry not found next to this script"
  new=$(version_of "$cli")
  self="$HERE/$(basename "$0")"
  MODE=user; wizard_state
  cat > /dev/tty <<TXT

  ptscry $new (ptscry-gui $(g=$(find_file ptscry-gui) && "$g" -version 2>/dev/null | awk 'NR==1{print $2}')) - Guido Cauli <guido.cauli@gmail.com>
  Installazione guidata

  ptscry si usa in due modi:
    - per te: la GUI, il client e le sessioni personali (persistenti, solo tue),
      senza root, tutto in $BIN
    - server di sistema: il monitor di root, per tutti gli utenti di questo
      computer, con audit a prova di manomissione e accesso via SSH (serve sudo)

  Su questo computer:
    - per te:              $( [ -n "$WZ_ME" ] && echo "ptscry $WZ_ME in $BIN" || echo "non installato" )
    - server di sistema:   $( if [ -n "$WZ_SRVV" ]; then echo "ptscry $WZ_SRVV in $WZ_SRV, servizio $( [ "$WZ_ACTIVE" = yes ] && echo attivo || echo fermo )"; elif [ -n "$WZ_SRV" ]; then echo "il servizio indica $WZ_SRV, che manca"; else echo "non installato"; fi )
    - questo pacchetto:    $new

  Cosa vuoi fare?
    1) installare o aggiornare per me (GUI, client, sessioni personali)
    2) installare o aggiornare per tutti gli utenti, con il server di sistema (sudo)
    3) solo il server di sistema: installarlo o aggiornarlo (sudo)
    4) disinstallare quello che ho installato per me
    5) rimuovere il server di sistema e il monitor (sudo; le sessioni aperte finiscono)
    6) rimuovere tutto: per me, per tutti e il server (sudo)
    7) uscire
TXT
  printf '  Scelta [1]: ' > /dev/tty
  read -r choice < /dev/tty || choice=7
  echo > /dev/tty
  case "${choice:-1}" in
    1)
      MODE=user; linux_install; user_server_note; path_note
      wizard_state
      if [ -n "$WZ_SRV" ] && [ "$WZ_SRVV" != "$new" ]; then
        echo > /dev/tty
        if ask_yn "  Il server di sistema e' ${WZ_SRVV:-assente o illeggibile}: aggiornarlo a $new adesso (sudo)?" N; then
          as_root "$self" --server-only ${WZ_SRV:+--server-path "$WZ_SRV"} || true
        fi
      fi ;;
    2) as_root "$self" --system --server --no-wizard || return 1 ;;
    3) as_root "$self" --server-only ${WZ_SRV:+--server-path "$WZ_SRV"} || return 1 ;;
    4) MODE=user; linux_uninstall; return 0 ;;
    5|6)
      local pg=""
      [ "$WZ_ACTIVE" = yes ] && echo "  Il monitor e' attivo: rimuoverlo chiude TUTTE le sessioni aperte, di tutti gli utenti." > /dev/tty
      if ! ask_yn "  Rimuovere il server di sistema?" N; then echo "  Nessuna modifica." > /dev/tty; return 0; fi
      if ask_yn "  Anche configurazione, chiavi del front-end, segreti TOTP e gruppi (purge)? Audit e registrazioni restano comunque." N; then pg=--purge; fi
      as_root "$self" --uninstall-server $pg ${WZ_SRV:+--server-path "$WZ_SRV"} --no-wizard || true
      if [ "$choice" = 6 ]; then
        as_root "$self" --system --uninstall --no-wizard || true
        MODE=user; linux_uninstall
      fi
      return 0 ;;
    *) echo "  Nessuna modifica." > /dev/tty; return 0 ;;
  esac
  # the server: first start and configuration
  wizard_state
  if [ "${choice:-1}" != 1 ] && [ -n "$WZ_SRVV" ] && [ "$WZ_ACTIVE" = no ]; then
    echo > /dev/tty
    if ask_yn "  Configurare adesso il server (utenti, chiavi, front-end SSH: sudo ptscry setup)?" Y; then
      as_root "$WZ_SRV" setup || true
    fi
    if ask_yn "  Abilitare e avviare il servizio ptscry-monitor adesso?" Y; then
      as_root systemctl enable --now ptscry-monitor && wizard_state
    fi
  fi
  cat > /dev/tty <<TXT

  Prossimi passi:
TXT
  [ -n "$WZ_ME" ] || wizard_state
  {
    if [ "${choice:-1}" = 1 ]; then
      echo "    - apri ptscry-gui dal menu delle applicazioni (o: $BIN/ptscry-gui)"
      echo "    - le Sessioni personali funzionano subito; per un server: + nella barra dei server"
    fi
    if [ -n "$WZ_SRVV" ]; then
      [ "$WZ_ACTIVE" = yes ] || echo "    - avvia il server: sudo systemctl enable --now ptscry-monitor"
      echo "    - utenti e chiavi: sudo ptscry setup (o, da amministratore, Gestione ptscry nella GUI)"
      echo "    - controllo completo: sudo ptscry check"
      echo "    - manuale: man ptscry, MANUALE.md (cap. 1.1: server di sistema e uso personale)"
    fi
  } > /dev/tty
}

if [ "$UNSRV" = 1 ]; then
  [ "$OS" = Linux ] || fail "the server exists only on Linux"
  server_uninstall
  exit $?
fi
if [ "$SERVER" = only ]; then
  [ "$OS" = Linux ] || fail "the server exists only on Linux"
  server_install
  exit $?
fi
if [ "$OS" = Linux ] && { [ "$WIZARD" = yes ] || { [ "$WIZARD" = auto ] && [ "$NARGS" = 0 ] && [ -t 0 ] && [ -t 1 ]; }; }; then
  wizard
  exit $?
fi
case "$OS" in
  Linux)  if [ $UNINST = 1 ]; then linux_uninstall; else linux_install; server_step; path_note; fi ;;
  Darwin) if [ $UNINST = 1 ]; then mac_uninstall; else mac_install; fi ;;
  *) fail "unsupported system: $OS (on Windows use install.bat)" ;;
esac
