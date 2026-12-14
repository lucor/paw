#!/usr/bin/env bash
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
  if [ "$status" -eq 0 ]; then
    rm -rf "$artifact_dir"
  else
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
exit "$start_status"
