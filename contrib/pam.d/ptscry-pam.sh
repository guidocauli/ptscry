#!/bin/sh
# ptscry-pam.sh - Guido Cauli <guido.cauli@gmail.com>
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Writes the PAM service file of ptscry (/etc/pam.d/ptscry) for THIS system:
# the "account" stack of the distribution (Debian/Ubuntu/openSUSE: common-account;
# Fedora/RHEL/Alma/Rocky/Arch/Gentoo/Void: system-auth; Alpine: base-account)
# and only the modules that are installed (pam_nologin, pam_loginuid,
# pam_limits, pam_keyinit). Authentication is not here: sshd (or the
# front-end) does it; ptscry runs only "account" and "session" for every new
# session.
#
#   ptscry-pam.sh               print the file
#   ptscry-pam.sh --fix FILE    write FILE if it is missing, or if it includes a
#                               PAM service that does not exist on this system
#                               (the old one is kept as FILE.bak); else nothing
#   ptscry-pam.sh --check FILE  exit 1 (and say why) if FILE includes a missing
#                               service or loads a missing module
set -eu

R=${PTSCRY_PAM_ROOT:-} # tests: another root
pamdirs="$R/etc/pam.d $R/usr/lib/pam.d $R/usr/etc/pam.d"
moddirs="$R/usr/lib/security $R/lib/security $R/usr/lib64/security $R/lib64/security"
for d in "$R"/usr/lib/*/security "$R"/lib/*/security; do [ -d "$d" ] && moddirs="$moddirs $d"; done

have_service() { for d in $pamdirs; do [ -e "$d/$1" ] && return 0; done; return 1; }
any_moddir() { for d in $moddirs; do [ -d "$d" ] && return 0; done; return 1; }
# have_module: when no module directory is known at all, assume it is there
have_module() {
  any_moddir || return 0
  for d in $moddirs; do [ -e "$d/$1" ] && return 0; done
  return 1
}

generate() {
  acct=""
  for s in common-account system-auth base-account system-account; do
    if have_service "$s"; then acct=$s; break; fi
  done
  echo "#%PAM-1.0"
  echo "# ptscry - Guido Cauli <guido.cauli@gmail.com>"
  echo "# /etc/pam.d/ptscry, written by ptscry-pam.sh for this system (pam_service = ptscry)."
  echo "# Authentication is done by sshd (or the ptscry front-end): only the account and session"
  echo "# stacks run, for every new session. The file must belong to root and be writable only by it."
  echo "# FreeIPA: the HBAC rules must allow the service \"ptscry\" (ipa hbacsvc-add ptscry)."
  echo
  echo "# auth: never used to authenticate (pam_env alone cannot authenticate anybody: every"
  echo "# pam_authenticate fails), it is here for pam_setcred, which ptscry calls: without any"
  echo "# auth line PAM takes the \"other\" service, that on Arch, Fedora, RHEL is pam_deny."
  if have_module pam_env.so; then
    echo "auth       required     pam_env.so"
  else
    echo "auth       required     pam_unix.so"
  fi
  echo
  echo "# account: may this user open a session now?"
  have_module pam_nologin.so && echo "account    required     pam_nologin.so"
  if [ -n "$acct" ]; then
    echo "account    include      $acct"
  else
    echo "account    required     pam_unix.so"
  fi
  echo "#account   required     pam_access.so"
  echo "#account   required     pam_time.so"
  echo
  echo "# session: login uid (auditd), limits (limits.conf: nproc, nofile...)"
  have_module pam_loginuid.so && echo "session    required     pam_loginuid.so"
  have_module pam_limits.so && echo "session    required     pam_limits.so"
  have_module pam_keyinit.so && echo "session    optional     pam_keyinit.so force revoke"
  echo "#session   optional     pam_systemd.so"
  echo "#session   optional     pam_mkhomedir.so umask=0077"
}

# other_denies: the "other" service refuses (pam_deny in its auth stack, or no
# "other" at all): a service without auth lines falls back to it for pam_setcred
other_denies() {
  for d in $pamdirs; do
    if [ -e "$d/other" ]; then
      sed -e 's/#.*//' "$d/other" | grep -Eq '^[[:space:]]*-?auth[[:space:]].*pam_deny\.so' && return 0
      return 1
    fi
  done
  return 0
}

# problems FILE: what in FILE cannot work here (one line each)
problems() {
  if ! sed -e 's/#.*//' "$1" | grep -Eq '^[[:space:]]*(-?auth[[:space:]]|@include[[:space:]]+(common-auth|system-auth))' && other_denies; then
    echo "has no auth lines: pam_setcred falls back to the \"other\" service, which denies (\"Failure setting user credentials\")"
  fi
  sed -e 's/#.*//' "$1" | while read -r typ rest; do
    [ -n "$typ" ] || continue
    case "$typ" in
      @include) svc=${rest%% *}; have_service "$svc" || echo "includes \"$svc\", missing on this system"; continue ;;
      account | auth | password | session) opt=0 ;;
      -account | -auth | -password | -session) opt=1 ;; # "-": a missing module is ignored
      *) continue ;;
    esac
    case "$rest" in
      \[*) ctl=include-no; rest=${rest#*]} ;;
      *) ctl=${rest%%[[:space:]]*}; rest=${rest#"$ctl"} ;;
    esac
    set -- $rest
    [ $# -gt 0 ] || continue
    case "$ctl" in
      include | substack) have_service "$1" || echo "includes \"$1\", missing on this system" ;;
      optional | include-no) ;; # a module that does not load only fails a required one
      *) [ "$opt" = 1 ] && continue
         case "$1" in /*) [ -e "$1" ] || echo "module $1 missing" ;; *) have_module "$1" || echo "module $1 missing" ;; esac ;;
    esac
  done
}

case "${1:-}" in
  "") generate ;;
  --check)
    [ -e "${2:?file}" ] || { echo "$2: missing"; exit 1; }
    p=$(problems "$2")
    [ -z "$p" ] || { echo "$p" | sed "s|^|$2: |"; exit 1; } ;;
  --fix)
    f=${2:?file}
    if [ -e "$f" ]; then
      p=$(problems "$f")
      [ -n "$p" ] || exit 0
      echo "$p" | sed "s|^|$f: |" >&2
      cp -p "$f" "$f.bak"
      echo "$f: rewritten for this system (the old one is $f.bak)" >&2
    fi
    t=$(mktemp "${f}.XXXXXX")
    generate > "$t"
    chown root:root "$t" 2>/dev/null || true
    chmod 0644 "$t"
    mv -f "$t" "$f" ;;
  *) sed -n '2,/^set -eu/p' "$0" | sed '$d; s/^# \{0,1\}//' >&2; exit 2 ;;
esac
