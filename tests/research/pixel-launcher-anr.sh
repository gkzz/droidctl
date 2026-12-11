#!/usr/bin/env bash
set -euo pipefail
umask 077

endpoint=${1:?owned ADB endpoint required}
serial=${2:?emulator serial required}
transport=${DROIDCTL_ANR_TRANSPORT_ID:?transport ID required}
evidence=${DROIDCTL_ANR_EVIDENCE:?evidence directory required}
checkout=${DROIDCTL_MAESTRO_CHECKOUT:?pinned incident checkout required}
[[ "$ADB_SERVER_SOCKET" == "tcp:$endpoint" && "$ANDROID_SERIAL" == "$serial" ]]
[[ "$(timeout --foreground 5s git -C "$checkout" rev-parse HEAD)" == 2798268c9468b14be320d7a1126c7cee7eaf3bc3 ]]

target() {
  local rows
  rows=$(timeout --foreground 5s adb devices -l) || return
  rows=$(awk 'NR > 1 && NF' <<< "$rows")
  [[ "$rows" != *$'\n'* ]] &&
    [[ "$rows" =~ ^${serial}[[:space:]]+device[[:space:]] ]] &&
    [[ " $rows " == *" transport_id:$transport "* ]]
}

flow_pid=
flow_workspace=
keep_workspace=1
flow_status=125
flow_group_file="$evidence/maestro-process-group"

publish_maestro_artifacts() {
  [[ -n "$flow_workspace" ]] || return 1
  local source="$flow_workspace/artifacts/maestro/android/unicode"
  if [[ -d "$source" && ! -e "$evidence/maestro-artifacts" ]]; then
    if mv -T -- "$source" "$evidence/maestro-artifacts"; then
      keep_workspace=0
      return 0
    fi
  fi
  return 1
}

stop_flow_group() {
  [[ -n "$flow_pid" ]] || return 0
  kill -TERM -- "-$flow_pid" 2>/dev/null || true
  local deadline=$((SECONDS + 10))
  while kill -0 -- "-$flow_pid" 2>/dev/null && (( SECONDS < deadline )); do
    sleep 0.2 || true
  done
  kill -KILL -- "-$flow_pid" 2>/dev/null || true
  if wait "$flow_pid"; then
    flow_status=0
  else
    flow_status=$?
  fi
  flow_pid=
  rm -f -- "$flow_group_file"
  printf '%s\n' "$flow_status" > "$evidence/maestro-exit-code"
}

handle_signal() {
  local exit_status=$1
  trap - TERM INT HUP
  stop_flow_group
  publish_maestro_artifacts || true
  exit "$exit_status"
}
trap 'handle_signal 143' TERM
trap 'handle_signal 130' INT
trap 'handle_signal 129' HUP
trap 'if [[ -n "$flow_workspace" && "$keep_workspace" == 0 ]]; then rm -rf -- "$flow_workspace"; fi' EXIT

target || { echo 'Dedicated AVD transport verification failed before setup.' >&2; exit 1; }
device=(adb -t "$transport")
configuration=$(timeout --foreground 15s "${device[@]}" shell am get-config | sed -n '/^config: /p')
{
  date -u +%FT%TZ
  for property in ro.build.fingerprint ro.build.id ro.product.locale persist.sys.locale; do
    printf '%s=' "$property"
    timeout --foreground 15s "${device[@]}" shell getprop "$property"
  done
  printf 'Effective Android resource configuration: %s\n' "${configuration:-unknown}"
  timeout --foreground 15s "${device[@]}" shell wm size
  timeout --foreground 15s "${device[@]}" shell wm density
} > "$evidence/environment.txt"
# Keep the fixed set of Android comparison metadata in the job log.
cat -- "$evidence/environment.txt"

cd "$checkout"
export MISE_CONFIG_FILE="$checkout/.config/mise/config.toml"
export ANDROID_VERSION=17 E2E_LOCALE=en E2E_FLOW=unicode E2E_REQUIRE_SCREENSHOT_BASELINE=true
export MAESTRO_HOST=127.0.0.1
unset E2E_SCREENSHOT_BASELINE
if [[ -e local/android.env || -L local/android.env ]]; then
  echo 'APK installation blocked by local/android.env.' >&2
  exit 1
fi
apk=e2e/apps/demo_app.apk
if [[ ! -f "$apk" || ! -s "$apk" || ! -r "$apk" ]]; then
  echo 'APK installation blocked: demo_app.apk is missing, empty, or unreadable.' >&2
  exit 1
fi
install_log="$evidence/install.log"
if (ulimit -f 32768 && timeout --foreground -k 5s 3m "${device[@]}" install -r "$apk") > "$install_log" 2>&1; then
  echo 'APK installation completed.'
else
  status=$?
  reason=unclassified
  if (( status == 124 )); then
    reason=timeout
  elif [[ -r "$install_log" ]]; then
    # Emit fixed labels. Package manager messages can contain paths and package data.
    reason=$(LC_ALL=C awk '
      /^adb: / && match($0, /Failure \[(INSTALL_FAILED_INSUFFICIENT_STORAGE|INSTALL_FAILED_INVALID_APK|INSTALL_FAILED_NO_MATCHING_ABIS|INSTALL_FAILED_OLDER_SDK|INSTALL_FAILED_UPDATE_INCOMPATIBLE|INSTALL_FAILED_USER_RESTRICTED|INSTALL_FAILED_VERSION_DOWNGRADE|INSTALL_PARSE_FAILED_NO_CERTIFICATES)[:\]]/) {
        label = substr($0, RSTART + length("Failure ["), RLENGTH - length("Failure [") - 1)
        exit
      }
      /^adb: (error: )?device offline$/ { label = "device_offline"; exit }
      END { print label ? label : "unclassified" }
    ' "$install_log" 2>/dev/null) || reason=unclassified
  fi
  printf 'APK installation failed (adb install, exit=%s, reason=%s).\n' "$status" "$reason" >&2
  exit "$status"
fi
version=$(timeout --foreground -k 2s 30s mise exec --locked maestro -- maestro --version 2>"$evidence/maestro-version.log") &&
  [[ "$version" =~ (^|[[:space:]])2\.12\.1($|[[:space:]]) ]] || {
    status=$?
    echo 'Maestro version verification failed.' >&2
    exit "$status"
  }
printf 'Maestro 2.12.1\n'
target || { echo 'Dedicated AVD transport verification failed before the flow.' >&2; exit 1; }

flow_workspace=$(mktemp -d "$evidence/maestro-work.XXXXXX")
mkdir -p "$flow_workspace/.maestro/unicode" "$flow_workspace/e2e/baselines"
cp -- "$checkout/.maestro/unicode/android.yml" "$flow_workspace/.maestro/unicode/android.yml"
cp -- "$checkout/e2e/baselines/android-17-unicode-field-en.png" "$flow_workspace/e2e/baselines/android-17-unicode-field-en.png"
export GITHUB_WORKSPACE="$flow_workspace"

flow_status=0
# Register timeout's group before launching Maestro. If the wrapper has
# already exited, Go may have checked for the record, so do not start Maestro.
(
  ulimit -f 32768
  exec timeout -k 10s 10m bash -c '
    set -e
    printf "%s\n" "$PPID" > "$1.partial"
    mv -- "$1.partial" "$1"
    kill -0 "$2"
    exec mise run maestro:test-android
  ' flow "$flow_group_file" "$$"
) > "$evidence/maestro.log" 2>&1 &
flow_pid=$!
wait "$flow_pid" || flow_status=$?
kill -KILL -- "-$flow_pid" 2>/dev/null || true
flow_pid=
rm -f -- "$flow_group_file"
printf '%s\n' "$flow_status" > "$evidence/maestro-exit-code"
printf 'Original flow exit code %s\n' "$flow_status"

artifact_status=0
if publish_maestro_artifacts; then
  printf 'Saved Maestro output directory\n'
else
  printf 'Maestro artifacts unavailable\n' >&2
  artifact_status=1
fi

capture() {
  local name=$1 limit=$2
  shift 2
  if target && (
    ulimit -f "$limit" &&
    timeout --foreground -k 2s 15s "$@" > "$evidence/$name.partial"
  ) 2>> "$evidence/capture-errors.log" &&
    python3 - "$evidence/$name.partial" "$name" 2>> "$evidence/capture-errors.log" <<'PY' &&
import pathlib
import sys
import xml.etree.ElementTree as ET

path = pathlib.Path(sys.argv[1])
name = sys.argv[2]
if name == "hierarchy.xml":
    valid = ET.parse(path).getroot().tag == "hierarchy"
else:
    valid = path.stat().st_size > 0
sys.exit(0 if valid else 1)
PY
    mv -- "$evidence/$name.partial" "$evidence/$name" 2>> "$evidence/capture-errors.log"
  then
    printf 'Saved %s\n' "$name"
  else
    printf 'Capture unavailable for %s\n' "$name"
    return 1
  fi
}

capture_status=0
capture screenshot.png.unvalidated 32768 "${device[@]}" exec-out screencap -p || capture_status=1
remote="/data/local/tmp/droidctl-anr-$(cat /proc/sys/kernel/random/uuid).xml"
if target && timeout --foreground -k 2s 15s "${device[@]}" shell uiautomator dump "$remote" > "$evidence/hierarchy-dump.log" 2>&1; then
  capture hierarchy.xml 4096 "${device[@]}" exec-out cat "$remote" || capture_status=1
else
  echo 'Hierarchy dump unavailable'
  capture_status=1
fi
if target; then
  timeout --foreground -k 2s 15s "${device[@]}" shell rm -f "$remote" >> "$evidence/hierarchy-dump.log" 2>&1 || capture_status=1
fi
capture logcat.txt 8192 "${device[@]}" logcat -d -t 2000 || capture_status=1

if (( flow_status != 0 )); then
  exit "$flow_status"
fi
if (( artifact_status != 0 )); then
  exit 1
fi
exit "$capture_status"
