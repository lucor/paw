#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# See LICENSE-EXCEPTION for the App Store Exception under Section 7.
set -Eeuo pipefail

mkdir -p /artifacts
export XDG_RUNTIME_DIR=/tmp/paw-runtime
mkdir -p "$XDG_RUNTIME_DIR"
chmod 0700 "$XDG_RUNTIME_DIR"

cleanup() {
  status=$?
  if [ -n "${paw_pid:-}" ] && kill -0 "$paw_pid" 2>/dev/null; then
    kill -TERM "$paw_pid" 2>/dev/null || true
    wait "$paw_pid" 2>/dev/null || true
  fi
  if [ -n "${xvfb_pid:-}" ] && kill -0 "$xvfb_pid" 2>/dev/null; then
    kill -TERM "$xvfb_pid" 2>/dev/null || true
    wait "$xvfb_pid" 2>/dev/null || true
  fi
  if [ "$status" -ne 0 ]; then
    for log in /artifacts/seed.log /artifacts/xvfb.log /artifacts/paw.log; do
      if [ -s "$log" ]; then
        cat "$log"
      fi
    done
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

Xvfb "$DISPLAY" -screen 0 1280x900x24 -nolisten tcp -noreset > /artifacts/xvfb.log 2>&1 &
xvfb_pid=$!

deadline=$((SECONDS + 20))
until xdotool getdisplaygeometry >/dev/null 2>&1; do
  if [ "$SECONDS" -ge "$deadline" ]; then
    echo "Xvfb did not become ready" >&2
    exit 1
  fi
  sleep 0.1
done

"/usr/local/bin/paw-seed" > /artifacts/seed.log 2>&1
/usr/local/bin/paw > /artifacts/paw.log 2>&1 &
paw_pid=$!

deadline=$((SECONDS + 45))
while :; do
  paw_window="$(xdotool search --onlyvisible --name '^Paw$' 2>/dev/null | head -n 1 || true)"
  if [ -n "$paw_window" ] && [ -S "$PAW_HOME/.paw/paw.sock" ]; then
    break
  fi
  if ! kill -0 "$paw_pid" 2>/dev/null; then
    echo "Paw exited before its GUI and agent became ready" >&2
    exit 1
  fi
  if [ "$SECONDS" -ge "$deadline" ]; then
    echo "Paw GUI and agent did not become ready" >&2
    exit 1
  fi
  sleep 0.1
done

export PAW_WINDOW_ID="$paw_window"
printf 'Paw GUI and agent ready; running Playwright browser tests.\n'
cd /workspace/browser-extension
DEBUG=pw:browser node node_modules/@playwright/test/cli.js test
