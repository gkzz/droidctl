#!/usr/bin/env bash
set -euo pipefail

: "${EXPECTED_SERIAL:?Set the serial input}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
work="$(mktemp -d "$RUNNER_TEMP/droidctl.XXXXXXXX")"
trap 'rm -rf "$work"' EXIT

GOWORK=off GOTOOLCHAIN=auto go -C "$root" build -o "$work/droidctl" ./cmd/droidctl
if ! "$work/droidctl" device list --adb-host 127.0.0.1 --adb-port 5037 --output json |
  jq -e --arg serial "$EXPECTED_SERIAL" '
    .schema_version == 1 and .status == "success" and
    .devices == [{serial: $serial, state: "device"}]' >/dev/null; then
  echo "Expected exactly one online ADB device with the requested serial." >&2
  exit 1
fi
