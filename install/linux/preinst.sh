#!/bin/sh
# ptscry-gui - Guido Cauli <guido.cauli@gmail.com>: before installing or upgrading.
# The package contains the server and takes the place of the "ptscry" package;
# the removal script of ptscry 0.7.0/0.7.1 stops the monitor. Remember whether
# it was running (and enabled) so that the end of the installation restarts it.
# pacman removes the conflicting "ptscry" package before this script: its
# pre_remove has already written the state, which must not be lost here
if command -v pacman >/dev/null 2>&1 && [ -d /var/lib/pacman/local ]; then
  # a state older than ten minutes is from a real removal, not from this transaction
  find /run/ptscry-pkg -mindepth 1 -mmin +10 -delete 2>/dev/null || true
else
  rm -rf /run/ptscry-pkg 2>/dev/null || true # what an interrupted installation may have left
fi
mkdir -p /run/ptscry-pkg 2>/dev/null || true
if command -v systemctl >/dev/null 2>&1; then
  systemctl is-active --quiet ptscry-monitor 2>/dev/null && : > /run/ptscry-pkg/was-active
  systemctl is-enabled --quiet ptscry-monitor 2>/dev/null && : > /run/ptscry-pkg/was-enabled
fi
exit 0
