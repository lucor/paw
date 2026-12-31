#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# See LICENSE-EXCEPTION for the App Store Exception under Section 7.
set -Eeuo pipefail

repo_dir="$(cd -- "$(dirname -- "$0")/../.." && pwd)"
artifact_dir="$(mktemp -d "${TMPDIR:-/tmp}/paw-e2e.XXXXXX")"
container_name="paw-e2e-$$"
container_created=false

cleanup() {
  status=$?
  if [ "$container_created" = true ]; then
    docker stop "$container_name" >/dev/null 2>&1 || true
    if [ "$status" -ne 0 ]; then
      docker cp "$container_name:/artifacts/." "$artifact_dir" >/dev/null 2>&1 || true
    fi
    docker rm -f "$container_name" >/dev/null 2>&1 || true
  fi
  if [ "$status" -ne 0 ]; then
    printf 'E2E diagnostics are in %s\n' "$artifact_dir" >&2
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

cd "$repo_dir"
docker create --init \
  --name "$container_name" \
  --network none \
  --cap-drop ALL \
  --security-opt no-new-privileges \
  --pids-limit 512 \
  paw-e2e:local >/dev/null
container_created=true
set +e
docker start --attach "$container_name"
start_status=$?
set -e
container_status="$(docker wait "$container_name")"
if [ "$container_status" -ne 0 ]; then
  exit "$container_status"
fi
if [ "$start_status" -eq 0 ]; then
  docker cp "$container_name:/artifacts/popup-disconnected.png" "$artifact_dir"
  docker cp "$container_name:/artifacts/popup-authorizing.png" "$artifact_dir"
  for view in popup popup-multi popup-selected popup-long popup-long-selected popup-menu; do
    for theme in light dark; do
      docker cp "$container_name:/artifacts/$view-$theme.png" "$artifact_dir"
    done
  done
  printf 'Popup screenshots are in %s\n' "$artifact_dir"
fi
exit "$start_status"
