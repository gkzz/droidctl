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

read_android_metadata() {
  local probe=$1 status
  shift
  if { timeout --foreground 15s "${device[@]}" shell "$@" 2>>"$evidence/environment-errors.log"; } 2>/dev/null; then
    return 0
  else
    status=$?
    printf 'Android metadata probe failed (probe=%s, exit=%s).\n' "$probe" "$status" >&2
    return "$status"
  fi
}

capture_framework_probe() {
  local probe=$1
  shift
  (ulimit -f 1024 && timeout --foreground -k 1s 3s "${device[@]}" "$@") \
    >"$evidence/framework-$probe.log" 2>&1
}

record_framework_state() {
  if ! target 2>/dev/null; then
    echo 'Framework after metadata failure: transport=unavailable' >&2
    return
  fi

  local boot=unavailable server=unavailable pm=unavailable recheck=unavailable
  local memory=unavailable crash=unavailable service
  local -A services=([activity]=unavailable [package]=unavailable)
  if capture_framework_probe boot shell getprop sys.boot_completed &&
    grep -Fxq 1 "$evidence/framework-boot.log"; then
    boot=yes
  fi
  if capture_framework_probe system-server shell pidof system_server &&
    grep -Eq '^[0-9]+( [0-9]+)*$' "$evidence/framework-system-server.log"; then
    server=observed
  fi
  for service in activity package; do
    if capture_framework_probe "$service" shell service check "$service"; then
      if grep -Fxq "Service $service: found" "$evidence/framework-$service.log"; then
        services[$service]=found
      elif grep -Fxq "Service $service: not found" "$evidence/framework-$service.log"; then
        services[$service]=not_found
      fi
    fi
  done
  if capture_framework_probe pm shell pm path android && grep -q '^package:/' "$evidence/framework-pm.log"; then
    pm=ready
  fi
  if capture_framework_probe am-recheck shell am get-config && grep -q '^config: ' "$evidence/framework-am-recheck.log"; then
    recheck=responded
  fi
  if capture_framework_probe memory shell cat /proc/meminfo && grep -q '^MemTotal:' "$evidence/framework-memory.log"; then
    memory=captured
  fi
  if capture_framework_probe crash logcat -b crash -d -t 200; then
    crash=no_marker
    if grep -Eq 'FATAL EXCEPTION IN SYSTEM PROCESS|Process: system_server([,[:space:]]|$)' "$evidence/framework-crash.log"; then
      crash=system_server_marker
    fi
  fi
  printf 'Framework after metadata failure: boot_completed=%s system_server=%s activity=%s package=%s pm=%s am_recheck=%s memory=%s crash=%s\n' \
    "$boot" "$server" "${services[activity]}" "${services[package]}" "$pm" "$recheck" "$memory" "$crash" >&2
}

if read_android_metadata am_get_config am get-config >"$evidence/environment-config.log"; then
  configuration=$(sed -n '/^config: /p' "$evidence/environment-config.log")
else
  configuration=unavailable
  reason=unclassified
  if grep -Eiq 'cmd: Failure calling service activity:.*Broken pipe' \
    "$evidence/environment-config.log" "$evidence/environment-errors.log" 2>/dev/null; then
    reason=activity_binder_error
  elif grep -Eiq 'DEAD_OBJECT|DeadObjectException' \
    "$evidence/environment-config.log" "$evidence/environment-errors.log" 2>/dev/null; then
    reason=binder_dead_object_reported
  fi
  printf 'Android resource configuration error: %s\n' "$reason" >&2
  record_framework_state
fi
{
  date -u +%FT%TZ
  for property in ro.build.fingerprint ro.build.id ro.product.locale persist.sys.locale; do
    printf '%s=' "$property"
    read_android_metadata "getprop_$property" getprop "$property"
  done
  printf 'Effective Android resource configuration: %s\n' "${configuration:-unknown}"
  read_android_metadata wm_size wm size
  read_android_metadata wm_density wm density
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
target 2>/dev/null || { echo 'Dedicated AVD transport verification failed before installation.' >&2; exit 1; }
install_log="$evidence/install.log"
install_started=${EPOCHREALTIME/./}
if (ulimit -f 32768 && timeout --foreground -k 5s 3m "${device[@]}" install -r "$apk") > "$install_log" 2>&1; then
  echo 'APK installation completed.'
else
  status=$?
  elapsed_ms=$(( (${EPOCHREALTIME/./} - install_started) / 1000 ))
  if (( elapsed_ms < 0 )); then
    elapsed_ms=unavailable
  fi

  log_state=unavailable
  fields='unknown unobserved unknown unclassified'
  if [[ -f "$install_log" && -r "$install_log" ]]; then
    if [[ -s "$install_log" ]]; then
      # Emit fixed labels. The original messages can contain paths and package data.
      if classified=$(LC_ALL=C awk '
        BEGIN { mode = "unknown"; pm = "unobserved"; code = "unknown"; first = "unclassified" }
        function remember(label) { if (first == "unclassified") first = label }
        { sub(/\r$/, ""); line = tolower($0) }
        /^Performing Streamed Install$/ { mode = "streamed" }
        /^Performing Push Install$/ { mode = "push" }
        /^Performing Incremental Install$/ { mode = "incremental" }
        /^Success$/ { pm = "success"; code = "unknown" }
        line ~ /broken pipe/ { remember("broken_pipe") }
        line ~ /connection reset by peer/ { remember("connection_reset") }
        line ~ /no space left on device|enospc/ { remember("no_space") }
        line ~ /connect error for (write|create)|failed to connect/ { remember("adb_connect_error") }
        line ~ /copy_to_file|failed to (copy|write)/ { remember("adb_copy_failed") }
        line ~ /failed to (read|open|stat)/ { remember("adb_read_failed") }
        line ~ /device offline/ { remember("device_offline") }
        line ~ /^adb: .*device.*not found/ { remember("device_not_found") }
        line ~ /can.t find service: package/ { remember("pm_service_unavailable") }
        /Exception occurred while executing/ { pm = "exception"; code = "unknown"; remember("pm_exception") }
        /^(adb: .*: )?Failure \[/ {
          pm = "failure"
          code = "unknown"
          if (match($0, /Failure \[(INSTALL_FAILED_(INSUFFICIENT_STORAGE|INVALID_APK|NO_MATCHING_ABIS|OLDER_SDK|UPDATE_INCOMPATIBLE|USER_RESTRICTED|VERSION_DOWNGRADE|INTERNAL_ERROR|DEXOPT|TEST_ONLY|CPU_ABI_INCOMPATIBLE)|INSTALL_PARSE_FAILED_NO_CERTIFICATES)[:\]]/)) {
            code = substr($0, RSTART + length("Failure ["), RLENGTH - length("Failure [") - 1)
            remember(code)
          } else {
            remember("pm_failure_other")
          }
        }
        END { print mode, pm, code, first }
      ' "$install_log" 2>/dev/null); then
        fields=$classified
        log_state=nonempty
      fi
    else
      log_state=empty
    fi
  fi
  read -r mode pm_response pm_code first_error <<< "$fields"
  reason=$first_error
  if (( status == 124 )); then
    reason=timeout
  fi
  printf 'APK installation failed (adb install, exit=%s, reason=%s).\n' "$status" "$reason" >&2
  printf 'APK install evidence: elapsed_ms=%s mode=%s pm_response=%s pm_code=%s log_state=%s first_error=%s\n' \
    "$elapsed_ms" "$mode" "$pm_response" "$pm_code" "$log_state" "$first_error" >&2

  # Observe the guest after failure to keep diagnostic probes out of the install path.
  if ! available=$(timeout --foreground 5s "${device[@]}" shell df -k /data 2>/dev/null |
    awk 'NR == 2 && $4 ~ /^[0-9]+$/ { print $4 }') || [[ ! "$available" =~ ^[0-9]+$ ]]; then
    available=unavailable
  fi
  pm=unavailable
  if response=$(timeout --foreground 5s "${device[@]}" shell pm path android 2>/dev/null) &&
    [[ "$response" == package:/* ]]; then
    pm=ready
  fi
  if ! page_size=$(timeout --foreground 5s "${device[@]}" shell getconf PAGE_SIZE 2>/dev/null) ||
    [[ ! "${page_size%$'\r'}" =~ ^[0-9]+$ ]]; then
    page_size=unavailable
  fi
  printf 'Guest after install failure: data_available_kib=%s pm=%s page_size=%s\n' "$available" "$pm" "${page_size%$'\r'}" >&2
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
