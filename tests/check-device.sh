#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work_dir="$(mktemp -d)"
trap 'rm -rf "$work_dir"' EXIT

mkdir -p "$work_dir/bin" "$work_dir/runner"
cat > "$work_dir/bin/adb" <<'ADB'
#!/usr/bin/env bash
set -euo pipefail
[[ "$*" == "-H 127.0.0.1 -P 5037 devices -l" ]] || exit 2
if [[ "${ADB_FIXTURE_FAIL:-}" == true ]]; then
  echo "synthetic adb failure: private-device-serial" >&2
  exit 1
fi
cat "$ADB_FIXTURE"
ADB
chmod +x "$work_dir/bin/adb"

cd "$work_dir"
export PATH="$work_dir/bin:$PATH"
export RUNNER_TEMP="$work_dir/runner"
export EXPECTED_SERIAL="emulator-5558"
export ADB_FIXTURE="$work_dir/adb-output"

reject_device() {
  local name="$1" fixture="$2" fail="${3:-false}" output
  printf '%b\n' "$fixture" > "$ADB_FIXTURE"
  export ADB_FIXTURE_FAIL="$fail"
  if output="$(bash "$repo_root/.github/actions/check-device/check.sh" 2>&1)"; then
    printf 'FAIL %s unexpectedly succeeded\n' "$name" >&2
    return 1
  fi
  if [[ "$output" == *"private-device-serial"* ]]; then
    printf 'FAIL %s exposed raw device output\n' "$name" >&2
    return 1
  fi
  printf 'PASS %s rejected without exposing device data\n' "$name"
}

printf 'List of devices attached\nemulator-5558 device transport_id:1\n' > "$ADB_FIXTURE"
export ADB_FIXTURE_FAIL=false
bash "$repo_root/.github/actions/check-device/check.sh"
printf 'PASS expected device\n'

reject_device "empty list" "List of devices attached"
reject_device "offline device" "List of devices attached\nemulator-5558 offline"
reject_device "unexpected serial" "List of devices attached\nprivate-device-serial device"
reject_device "multiple devices" "List of devices attached\nemulator-5558 device\nprivate-device-serial device"
reject_device "ADB failure" "unused" true
