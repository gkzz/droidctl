#!/usr/bin/env bash
set -euo pipefail
umask 077

endpoint=${1:?owned ADB endpoint required}
serial=${2:?emulator serial required}
transport=${DROIDCTL_ANR_TRANSPORT_ID:?transport ID required}
evidence=${DROIDCTL_ANR_EVIDENCE:?evidence directory required}
checkout=${DROIDCTL_MAESTRO_CHECKOUT:?pinned incident checkout required}
android_version=${DROIDCTL_ANR_ANDROID_VERSION:-17}
case "$android_version" in
  16|17) ;;
  *) printf 'Unsupported Android version for the incident flow.\n' >&2; exit 2 ;;
esac
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
framework_evidence_script="$script_dir/anr-framework-evidence.sh"
[[ "$ADB_SERVER_SOCKET" == "tcp:$endpoint" && "$ANDROID_SERIAL" == "$serial" ]]
[[ "$(timeout --foreground 5s git -C "$checkout" rev-parse HEAD)" == 2798268c9468b14be320d7a1126c7cee7eaf3bc3 ]]

target() {
  local timeout_seconds=${1:-5} rows
  rows=$(timeout --foreground -k 1s "${timeout_seconds}s" adb devices -l) || return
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

capture_probe() {
  local deadline=$1 stdout=$2 stderr=$3 remaining
  shift 3
  remaining=$((deadline - SECONDS - 1))
  (( remaining > 0 )) || return 124
  if (( remaining > 3 )); then
    remaining=3
  fi
  { (ulimit -f 1024 && timeout --foreground -k 1s "${remaining}s" "${device[@]}" "$@") \
    >"$stdout" 2>"$stderr"; } 2>/dev/null
}

capture_framework_probe() {
  local deadline=$1 probe=$2
  shift 2
  capture_probe "$deadline" "$evidence/framework-$probe.log" "$evidence/framework-$probe.stderr.log" "$@"
}

initial_server_pid=
last_server_pid=${DROIDCTL_ANR_LAST_SERVER_PID:-}
[[ "$last_server_pid" =~ ^[1-9][0-9]{0,9}$ ]] || last_server_pid=
record_server_pid() {
  local phase=$1 deadline=$2 pid=unavailable state=unavailable previous_state=unavailable
  if capture_framework_probe "$deadline" "$phase-system-server" shell pidof system_server &&
    pid=$(tr -d '\r' <"$evidence/framework-$phase-system-server.log") && [[ "$pid" =~ ^[1-9][0-9]{0,9}$ ]]; then
    if [[ "$phase" == boot_ready ]]; then
      initial_server_pid=$pid
    fi
    if [[ -n "$initial_server_pid" ]]; then
      state=unchanged
      [[ "$pid" == "$initial_server_pid" ]] || state=changed
    fi
    if [[ -n "$last_server_pid" ]]; then
      previous_state=unchanged
      [[ "$pid" == "$last_server_pid" ]] || previous_state=changed
    fi
    last_server_pid=$pid
    printf 'System server: phase=%s pid=%s pid_state=%s previous_pid_state=%s\n' "$phase" "$pid" "$state" "$previous_state" >&2
    return 0
  fi
  pid=unavailable
  printf 'System server: phase=%s pid=%s pid_state=%s previous_pid_state=%s\n' "$phase" "$pid" "$state" "$previous_state" >&2
  return 1
}

run_framework_evidence() {
  local phase=$1 mode=$2
  if target 2>/dev/null; then
    bash "$framework_evidence_script" "$evidence" "$transport" "$phase" "$mode"
  else
    printf 'Memory %s: MemTotal_kib=unavailable MemAvailable_kib=unavailable MemFree_kib=unavailable SwapTotal_kib=unavailable SwapFree_kib=unavailable psi_some_avg10=unavailable psi_some_avg60=unavailable psi_some_avg300=unavailable psi_some_total_us=unavailable psi_full_avg10=unavailable psi_full_avg60=unavailable psi_full_avg300=unavailable psi_full_total_us=unavailable\n' "$phase"
    printf 'Framework %s: system_server_pid=unavailable zygote=unavailable servicemanager=unavailable\n' "$phase"
  fi
}

record_framework_recovery() {
  local started=$SECONDS deadline=$((SECONDS + 30)) attempts=0 pid_changes=0 pm_failures=0
  local previous_pid=$last_server_pid result=not_observed window=complete phase output line pid pm pm_log sample_log sample_err sample_pid pm_pid remaining probe_limit
  while (( attempts < 6 && SECONDS <= deadline )); do
    remaining=$((deadline - SECONDS))
    (( remaining > 0 )) || break
    probe_limit=3
    (( remaining < probe_limit )) && probe_limit=$remaining
    if ! target "$probe_limit" 2>/dev/null; then
      window=transport_unavailable
      result=unavailable
      break
    fi
    remaining=$((deadline - SECONDS))
    (( remaining > 0 )) || break
    probe_limit=$(( remaining < 3 ? remaining : 3 ))
    attempts=$((attempts + 1))
    phase=$(printf 'recovery-%02d' "$attempts")
    sample_log="$evidence/framework-$phase-summary.stdout.log"
    sample_err="$evidence/framework-$phase-summary.stderr.log"
    pm_log="$evidence/framework-$phase-pm.stdout.log"
    DROIDCTL_ANR_PROBE_TIMEOUT_SECONDS=$probe_limit \
      bash "$framework_evidence_script" "$evidence" "$transport" "$phase" sample >"$sample_log" 2>"$sample_err" &
    sample_pid=$!
    (ulimit -f 1024 && timeout --foreground -k 1s "${probe_limit}s" "${device[@]}" shell pm path android) \
      >"$pm_log" 2>"$evidence/framework-$phase-pm.stderr.log" &
    pm_pid=$!
    wait "$sample_pid" || true
    if wait "$pm_pid" && grep -Eq '^package:/[^[:space:]]+' "$pm_log"; then
      pm=responded
    else
      pm_failures=$((pm_failures + 1))
      pm=unavailable
    fi
    output=$(cat -- "$sample_log" 2>/dev/null || true)
    printf '%s\n' "$output"
    line=$(awk -v prefix="Framework $phase:" 'index($0, prefix) == 1 { print; exit }' <<< "$output")
    pid=$(sed -n 's/.* system_server_pid=\([0-9][0-9]*\).*/\1/p' <<< "$line")
    [[ "$pid" =~ ^[1-9][0-9]{0,9}$ ]] || pid=unavailable
    if [[ "$pid" != unavailable ]]; then
      if [[ -n "$previous_pid" && "$pid" != "$previous_pid" ]]; then
        pid_changes=$((pid_changes + 1))
      fi
      previous_pid=$pid
    fi
    printf 'Framework %s PM: status=%s\n' "$phase" "$pm"
    if [[ "$pid" != unavailable && "$pm" == responded ]]; then
      result=observed
      break
    fi
    remaining=$((deadline - SECONDS))
    (( remaining > 0 )) || break
    if (( remaining > 5 )); then
      remaining=5
    fi
    sleep "$remaining" || true
  done
  printf 'Framework recovery: attempts=%s pid_changes=%s pm_failures=%s result=%s observation=single_sample window=%s elapsed_seconds=%s\n' \
    "$attempts" "$pid_changes" "$pm_failures" "$result" "$window" "$((SECONDS - started))"
}

record_framework_state() {
  local phase=$1 deadline=$((SECONDS + 25))
  if ! target 2>/dev/null; then
    printf 'Framework after %s: transport=unavailable\n' "$phase" >&2
    printf 'System server: phase=%s pid=unavailable pid_state=unavailable previous_pid_state=unavailable\n' "$phase" >&2
    record_guest_state "$phase" "$deadline" false
    return
  fi

  local base="framework-$phase"
  local boot=unavailable server=unavailable pm=unavailable recheck=unavailable
  local memory=unavailable crash=unavailable window_recheck=unavailable service wm_exit
  local -A services=([activity]=unavailable [package]=unavailable [window]=unavailable)
  if record_server_pid "$phase" "$deadline"; then
    server=observed
  fi
  record_guest_state "$phase" "$deadline" true
  if capture_framework_probe "$deadline" "$phase-boot" shell getprop sys.boot_completed &&
    grep -Fxq 1 "$evidence/$base-boot.log"; then
    boot=yes
  fi
  for service in activity package window; do
    if capture_framework_probe "$deadline" "$phase-$service" shell service check "$service"; then
      if grep -Fxq "Service $service: found" "$evidence/$base-$service.log"; then
        services[$service]=found
      elif grep -Fxq "Service $service: not found" "$evidence/$base-$service.log"; then
        services[$service]=not_found
      fi
    fi
  done
  if capture_framework_probe "$deadline" "$phase-pm" shell pm path android && grep -q '^package:/' "$evidence/$base-pm.log"; then
    pm=responded
  fi
  if capture_framework_probe "$deadline" "$phase-am-recheck" shell am get-config && grep -q '^config: ' "$evidence/$base-am-recheck.log"; then
    recheck=responded
  fi
  if capture_framework_probe "$deadline" "$phase-wm-recheck" shell wm size; then
    if grep -Eq '^(Physical|Override) size: [0-9]+x[0-9]+' "$evidence/$base-wm-recheck.log"; then
      window_recheck=responded
    fi
  else
    wm_exit=$?
    case "$wm_exit" in
      124) window_recheck=timeout ;;
      *) window_recheck="exit_$wm_exit" ;;
    esac
  fi
  if capture_framework_probe "$deadline" "$phase-memory" shell cat /proc/meminfo && grep -q '^MemTotal:' "$evidence/$base-memory.log"; then
    memory=captured
  fi
  if capture_framework_probe "$deadline" "$phase-crash" logcat -b crash -d -t 200; then
    crash=no_marker
    if grep -Eq 'FATAL EXCEPTION IN SYSTEM PROCESS|Process: system_server([,[:space:]]|$)' "$evidence/$base-crash.log"; then
      crash=system_server_marker
    fi
  fi
  printf 'Framework after %s: boot_completed=%s system_server=%s activity=%s package=%s pm_path=%s am_recheck=%s memory=%s crash=%s window=%s wm_recheck=%s\n' \
    "$phase" "$boot" "$server" "${services[activity]}" "${services[package]}" "$pm" "$recheck" "$memory" "$crash" "${services[window]}" "$window_recheck" >&2

  local system_markers='unavailable unavailable unavailable unavailable unavailable unavailable unavailable unavailable'
  if capture_framework_probe "$deadline" "$phase-system" logcat -b system -d -t 300 -v brief; then
    system_markers=$(LC_ALL=C awk '
      /^[WEF]\// {
        if (/system_server|FATAL EXCEPTION IN SYSTEM PROCESS/) server = 1
        if (/^[WEF]\/PackageInstaller(Session)?[ (]/) installer = 1
        if (/^[WEF]\/installd[ (]/) installd = 1
        line = tolower($0)
        if (line ~ /no space left on device|not enough (free )?space|insufficient storage|enospc/) storage = 1
        if (line ~ /outofmemoryerror|out of memory|oom.kill/) oom = 1
        if (line ~ /^[wef]\/(lmkd|lowmemorykiller)[ (]/ && line ~ /kill|pressure|oom/) lmkd = 1
        if (line ~ /^[wef]\/watchdog[ (]|watchdog.*(blocked|kill|timeout)/) watchdog = 1
        if (line ~ /deadobjectexception|dead_object|binder.*(broken pipe|has died|failed)/) binder = 1
      }
      /^[IWEF]\/(lmkd|lowmemorykiller)[ (]/ && tolower($0) ~ /kill|pressure|oom/ { lmkd = 1 }
      function observed(marker) { return marker ? "present" : "unobserved" }
      END { print observed(server), observed(installer), observed(installd), observed(storage),
                  observed(oom), observed(lmkd), observed(watchdog), observed(binder) }
    ' "$evidence/$base-system.log" 2>/dev/null) ||
      system_markers='unavailable unavailable unavailable unavailable unavailable unavailable unavailable unavailable'
  fi
  local system_server package_installer installd storage oom lmkd watchdog binder
  read -r system_server package_installer installd storage oom lmkd watchdog binder <<< "$system_markers"
  printf 'System log after %s: system_server=%s package_installer=%s installd=%s storage=%s oom=%s lmkd=%s watchdog=%s binder=%s\n' \
    "$phase" "$system_server" "$package_installer" "$installd" "$storage" "$oom" "$lmkd" "$watchdog" "$binder" >&2
}

record_host_storage() {
  local phase=$1 avd_home=${ANDROID_AVD_HOME:-} avd=${DROIDCTL_ANR_AVD:-}
  local available=unavailable image image_path bytes virtual_bytes qemu_img
  if [[ -d "$avd_home" ]]; then
    if ! available=$(LC_ALL=C timeout --foreground -k 1s 3s df -k --output=avail -- "$avd_home" 2>/dev/null |
      awk 'NR == 2 { print $1 }') || [[ ! "$available" =~ ^[0-9]+$ ]]; then
      available=unavailable
    fi
  fi
  printf 'Host storage %s: avd_available_kib=%s\n' "$phase" "$available" >&2
  if [[ -n "$avd_home" && -n "$avd" ]]; then
    qemu_img=$(command -v qemu-img || true)
    if [[ -z "$qemu_img" && -x "${ANDROID_HOME:-}/emulator/qemu-img" ]]; then
      qemu_img="$ANDROID_HOME/emulator/qemu-img"
    fi
    for image in userdata-qemu.img userdata-qemu.img.qcow2; do
      image_path="$avd_home/$avd.avd/$image"
      if ! bytes=$(timeout --foreground -k 1s 3s stat -c %s -- "$image_path" 2>/dev/null) ||
        [[ ! "$bytes" =~ ^[0-9]+$ ]]; then
        bytes=unavailable
      fi
      virtual_bytes=unavailable
      if [[ "$bytes" != unavailable && -n "$qemu_img" ]] && command -v jq >/dev/null; then
        if ! virtual_bytes=$(timeout --foreground -k 1s 3s "$qemu_img" info -U --output=json "$image_path" 2>/dev/null |
          jq -r '."virtual-size"' 2>/dev/null) || [[ ! "$virtual_bytes" =~ ^[0-9]+$ ]]; then
          virtual_bytes=unavailable
        fi
      fi
      printf 'AVD image %s: image=%s file_bytes=%s virtual_bytes=%s\n' "$phase" "$image" "$bytes" "$virtual_bytes" >&2
    done
  fi
}

record_guest_state() {
  local phase=$1 deadline=$2 have_transport=$3 prefix=$1 label=$1
  local df_exit=unavailable df_state=transport_unavailable available=unavailable df_total=unavailable
  local source=unavailable page_size=unavailable
  local stat_exit=unavailable stat_state=transport_unavailable parsed
  local total=unavailable stat_available=unavailable free=unavailable free_inodes=unavailable
  local block_size=unavailable transfer_size=unavailable total_inodes=unavailable
  case "$phase" in
    install_failure) prefix=install; label='install failure' ;;
    metadata_failure) prefix=metadata; label='metadata failure' ;;
  esac
  local df_out="$evidence/$prefix-data-df.stdout.log"
  local stat_out="$evidence/$prefix-data-stat.stdout.log"
  if [[ "$have_transport" == true ]]; then
    if capture_probe "$deadline" "$stat_out" "$evidence/$prefix-data-stat.stderr.log" \
      shell "stat -f -c '%a %S %s %b %f %c %d' /data"; then
      stat_exit=0
      stat_state=parse_failed
      # Toybox %S supplies the unit of the block counts. Keep %s for comparison.
      if parsed=$(LC_ALL=C awk '
        { sub(/\r$/, "") }
        NR == 1 && NF == 7 {
          for (i = 1; i <= NF; i++) if ($i !~ /^[0-9]+$/ || $i > 9007199254740991) exit 1
          if ($2 == 0 || $3 == 0 || $4 == 0 || $1 > $5 || $5 > $4 || $7 > $6 ||
              $4 > 9007199254740991 / $2) exit 1
          values = sprintf("%.0f %.0f %.0f %s %s %s %s",
              int($4 * $2 / 1024), int($1 * $2 / 1024), int($5 * $2 / 1024), $7, $2, $3, $6)
        }
        END { if (NR != 1 || values == "") exit 1; print values }
      ' "$stat_out" 2>/dev/null); then
        read -r total stat_available free free_inodes block_size transfer_size total_inodes <<< "$parsed"
        stat_state=parsed
      fi
    else
      stat_exit=$?
      stat_state=command_failed
      if (( stat_exit == 124 )); then
        stat_state=timeout
      fi
    fi

    if capture_probe "$deadline" "$df_out" "$evidence/$prefix-data-df.stderr.log" shell df -k /data; then
      df_exit=0
      df_state=parse_failed
      if parsed=$(LC_ALL=C awk '
        { sub(/\r$/, "") }
        NR == 1 { header = /Available/; next }
        header && NF >= 5 && $(NF-4) ~ /^[0-9]+$/ && $(NF-2) ~ /^[0-9]+$/ &&
          $(NF-1) ~ /^[0-9]+%$/ && $NF == "/data" { print $(NF-4), $(NF-2) }
      ' "$df_out" 2>/dev/null) && [[ "$parsed" =~ ^[0-9]+[[:space:]][0-9]+$ ]]; then
        read -r df_total available <<< "$parsed"
        source=df
        df_state=parsed
      fi
    else
      df_exit=$?
      df_state=command_failed
      if (( df_exit == 124 )); then
        df_state=timeout
      fi
    fi

    if [[ "$df_state" != parsed && "$stat_state" == parsed ]]; then
      available=$stat_available
      source=stat
    fi
    if [[ "$phase" == *_failure ]]; then
      if ! capture_framework_probe "$deadline" "$phase-page-size" shell getconf PAGE_SIZE ||
        ! page_size=$(tr -d '\r' <"$evidence/framework-$phase-page-size.log") ||
        [[ ! "$page_size" =~ ^[0-9]+$ ]]; then
        page_size=unavailable
      fi
    fi
  fi
  printf 'Storage %s: stat_exit=%s stat_state=%s total_kib=%s available_kib=%s free_kib=%s free_inodes=%s block_bytes=%s transfer_bytes=%s total_inodes=%s df_total_kib=%s\n' \
    "$phase" "$stat_exit" "$stat_state" "$total" "$stat_available" "$free" "$free_inodes" "$block_size" "$transfer_size" "$total_inodes" "$df_total" >&2
  printf 'Guest after %s: data_df_exit=%s data_df_state=%s data_available_kib=%s data_source=%s page_size=%s\n' \
    "$label" "$df_exit" "$df_state" "$available" "$source" "$page_size" >&2
}

metadata_successes=0
metadata_failures=0
metadata_first_failure=none
metadata_binder_error=none
collect_metadata() {
  local probe=$1 exit_code label=unclassified started
  shift
  local stdout="$evidence/metadata-$probe.stdout.log" stderr="$evidence/metadata-$probe.stderr.log"
  if capture_probe "$metadata_deadline" "$stdout" "$stderr" shell "$@"; then
    metadata_successes=$((metadata_successes + 1))
    metadata_result=$(<"$stdout")
    printf 'metadata_probe=%s state=ok exit=0 binder_error=none\n' "$probe" >&2
    return
  else
    exit_code=$?
  fi
  metadata_result=unavailable
  metadata_failures=$((metadata_failures + 1))
  if grep -Eiq 'cmd: Failure calling service activity:.*Broken pipe' "$stdout" "$stderr" 2>/dev/null; then
    label=activity_binder_error
  elif grep -Eiq 'cmd: Failure calling service window:.*Broken pipe' "$stdout" "$stderr" 2>/dev/null; then
    label=window_binder_error
  elif grep -Eiq 'DEAD_OBJECT|DeadObjectException' "$stdout" "$stderr" 2>/dev/null; then
    label=binder_dead_object_reported
  fi
  if [[ "$metadata_binder_error" == none || "$metadata_binder_error" == unclassified ]]; then
    metadata_binder_error=$label
  fi
  printf 'Android metadata probe failed (probe=%s, exit=%s).\n' "$probe" "$exit_code" >&2
  printf 'metadata_probe=%s state=unavailable exit=%s binder_error=%s\n' "$probe" "$exit_code" "$label" >&2
  if (( metadata_failures == 1 )); then
    metadata_first_failure=$probe
    started=$SECONDS
    record_framework_state metadata_failure || true
    metadata_deadline=$((metadata_deadline + SECONDS - started))
  fi
}

record_server_pid boot_ready "$((SECONDS + 4))" || true
metadata_deadline=$((SECONDS + 20))
collect_metadata am_get_config am get-config
configuration=$metadata_result
if [[ "$configuration" != unavailable ]]; then
  configuration=$(sed -n '/^config: /p' <<< "$configuration")
fi
{
  date -u +%FT%TZ
  for property in ro.build.fingerprint ro.build.id ro.product.locale persist.sys.locale; do
    collect_metadata "getprop_$property" getprop "$property"
    printf '%s=%s\n' "$property" "$metadata_result"
  done
  printf 'Effective Android resource configuration: %s\n' "${configuration:-unknown}"
  collect_metadata wm_size wm size
  if [[ "$metadata_result" == unavailable ]]; then
    printf 'Display size: unavailable\n'
  else
    printf '%s\n' "$metadata_result"
  fi
  collect_metadata wm_density wm density
  if [[ "$metadata_result" == unavailable ]]; then
    printf 'Display density: unavailable\n'
  else
    printf '%s\n' "$metadata_result"
  fi
} > "$evidence/environment.txt"
# Keep the fixed set of Android comparison metadata in the job log.
cat -- "$evidence/environment.txt"
metadata_status=complete
if (( metadata_successes == 0 )); then
  metadata_status=unavailable
elif (( metadata_failures > 0 )); then
  metadata_status=partial
fi
printf '%s\n' "$metadata_status" > "$evidence/metadata-status"
printf 'metadata_status=%s metadata_failure_count=%s metadata_first_failure=%s metadata_binder_error=%s\n' \
  "$metadata_status" "$metadata_failures" "$metadata_first_failure" "$metadata_binder_error"

cd "$checkout"
export MISE_CONFIG_FILE="$checkout/.config/mise/config.toml"
export ANDROID_VERSION="$android_version" E2E_LOCALE=en E2E_FLOW=unicode E2E_REQUIRE_SCREENSHOT_BASELINE=true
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
record_server_pid before_install "$((SECONDS + 4))" || true
run_framework_evidence before_install sample || true
apk_bytes=unavailable
if ! apk_bytes=$(stat -c %s -- "$apk" 2>/dev/null) || [[ ! "$apk_bytes" =~ ^[0-9]+$ ]]; then
  apk_bytes=unavailable
fi
printf 'APK size: apk_bytes=%s\n' "$apk_bytes"
record_host_storage before_install
target 2>/dev/null || { echo 'Dedicated AVD transport verification failed before installation.' >&2; exit 1; }
record_guest_state before_install "$((SECONDS + 8))" true
target 2>/dev/null || { echo 'Dedicated AVD transport verification failed before installation.' >&2; exit 1; }
install_log="$evidence/install.log"
install_started=${EPOCHREALTIME/./}
boot_ready_ms=${DROIDCTL_ANR_BOOT_READY_MS:-}
boot_to_install_ms=unavailable
if [[ "$boot_ready_ms" =~ ^[1-9][0-9]{0,15}$ ]] && (( install_started / 1000 >= boot_ready_ms )); then
  boot_to_install_ms=$((install_started / 1000 - boot_ready_ms))
fi
printf 'APK install timing: boot_to_install_ms=%s\n' "$boot_to_install_ms"
if (ulimit -f 32768 && timeout --foreground -k 5s 3m "${device[@]}" install -r "$apk") > "$install_log" 2>&1; then
  printf 'succeeded\n' > "$evidence/apk-install-status"
  echo 'APK installation completed.'
  run_framework_evidence install_success sample || true
  if target 2>/dev/null; then
    record_guest_state install_success "$((SECONDS + 8))" true
  else
    record_guest_state install_success "$((SECONDS + 8))" false
  fi
  record_host_storage install_success
else
  status=$?
  printf 'failed\n' > "$evidence/apk-install-status" || true
  elapsed_ms=$(( (${EPOCHREALTIME/./} - install_started) / 1000 ))
  if (( elapsed_ms < 0 )); then
    elapsed_ms=unavailable
  fi
  record_framework_state install_failure &
  legacy_framework_capture_pid=$!
  run_framework_evidence install_failure restart || true
  wait "$legacy_framework_capture_pid" || true
  record_framework_recovery || true
  record_host_storage install_failure

  log_state=unavailable
  fields='unknown unobserved unknown unclassified unknown unknown unknown unknown unknown unknown'
  if [[ -f "$install_log" && -r "$install_log" ]]; then
    if [[ -s "$install_log" ]]; then
      # Emit fixed labels. The original messages can contain paths and package data.
      if classified=$(LC_ALL=C awk '
        BEGIN {
          mode = "unknown"; pm = "unobserved"; code = "unknown"; first = "unclassified"
          exception = cause = operation = stage = detail = "unknown"
          operations["install"] = "install"
          operations["install-create"] = "install_create"
          operations["install-write"] = "install_write"
          operations["install-commit"] = "install_commit"
          classes["java.io.IOException"] = "io"
          classes["java.lang.IllegalArgumentException"] = "illegal_argument"
          classes["java.lang.IllegalStateException"] = "illegal_state"
          classes["java.lang.SecurityException"] = "security"
          classes["java.lang.NullPointerException"] = "null_pointer"
          classes["java.lang.UnsupportedOperationException"] = "unsupported_operation"
          classes["android.os.DeadObjectException"] = "dead_object"
          classes["android.os.ParcelableException"] = "parcelable"
          classes["android.os.RemoteException"] = "remote"
          classes["android.os.ServiceSpecificException"] = "service_specific"
        }
        function remember(label) { if (first == "unclassified") first = label }
        function read_exception(payload, name, label, from_cause) {
          from_cause = payload ~ /^[[:space:]]*Caused by: /
          sub(/^[[:space:]]*(Caused by: )?/, "", payload)
          while (match(payload, /^([a-zA-Z0-9_$]+\.)+[a-zA-Z0-9_$]*(Exception|Error)(:|$)/)) {
            name = substr(payload, 1, RLENGTH)
            payload = substr(payload, RLENGTH + 1)
            sub(/:$/, "", name)
            sub(/^[[:space:]]+/, "", payload)
            label = name in classes ? classes[name] : "unknown"
            if (from_cause || exception_seen) {
              if (label != "unknown") cause = label
            } else {
              exception = label
              exception_seen = 1
            }
          }
        }
        { sub(/\r$/, ""); line = tolower($0) }
        /^Performing Streamed Install$/ { mode = "streamed" }
        /^Performing Push Install$/ { mode = "push" }
        /^Performing Incremental Install$/ { mode = "incremental" }
        /^Success$/ { pm = "success"; code = "unknown" }
        line ~ /broken pipe/ { remember("broken_pipe") }
        line ~ /connection reset by peer/ { remember("connection_reset") }
        line ~ /no space left on device|(^|[^[:alnum:]_])enospc([^[:alnum:]_]|$)/ {
          enospc = 1
          remember("no_space")
        }
        line ~ /connect error for (write|create)|failed to connect/ { remember("adb_connect_error") }
        line ~ /copy_to_file|failed to (copy|write)/ { remember("adb_copy_failed") }
        line ~ /failed to (read|open|stat)/ { remember("adb_read_failed") }
        line ~ /device offline/ { remember("device_offline") }
        line ~ /^adb: .*device.*not found/ { remember("device_not_found") }
        line ~ /can.t find service: package/ { remember("pm_service_unavailable") }
        /Exception occurred while executing/ {
          pm = "exception"
          code = "unknown"
          remember("pm_exception")
          if (match($0, /Exception occurred while executing \047[a-z-]+\047:/)) {
            name = substr($0, RSTART + length("Exception occurred while executing \047"), RLENGTH - length("Exception occurred while executing \047") - 2)
            operation = name in operations ? operations[name] : "unknown"
          }
        }
        pm == "exception" {
          read_exception($0)
          if (stage == "unknown" && /^[[:space:]]*at com\.android\.server\.pm\./) {
            if (/\.(runInstallCreate|doCreateSession|createSessionInternal)\(|PackageInstallerService\.createSession\(/) stage = "create_session"
            else if (/\.(runInstallWrite|doWriteSplit)\(/) stage = "write_split"
            else if (/\.(runInstallCommit|doCommitSession)\(/) stage = "commit_session"
          }
          if (line ~ /requested internal only, but not enough space|no special requests, but no room (on allowed volumes|anywhere)|not enough space on existing volume/) {
            allocation = 1
          }
          if (detail == "unknown") {
            if (allocation || line ~ /not enough (free )?space|insufficient storage|no space left on device|enospc/) detail = "no_space"
            else if (line ~ /permission denied|does not have permission|neither user .* nor current process/) detail = "permission_denied"
            else if (line ~ /deadobjectexception|dead_object|binder has died/) detail = "binder_dead_object"
            else if (line ~ /broken pipe/) detail = "broken_pipe"
            else if (line ~ /can.t find service: package/) detail = "package_service_unavailable"
          }
        }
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
        END {
          signal = "unknown"
          if (enospc && allocation) signal = "both"
          else if (enospc) signal = "enospc"
          else if (allocation) signal = "allocation"
          print mode, pm, code, first, exception, cause, operation, stage, detail, signal
        }
      ' "$install_log" 2>/dev/null); then
        fields=$classified
        log_state=nonempty
      fi
    else
      log_state=empty
    fi
  fi
  read -r mode pm_response pm_code first_error exception cause operation stage detail storage_signal <<< "$fields"
  reason=$first_error
  if (( status == 124 )); then
    reason=timeout
  fi
  printf 'APK installation failed (adb install, exit=%s, reason=%s).\n' "$status" "$reason" >&2
  printf 'APK install evidence: elapsed_ms=%s mode=%s pm_response=%s pm_code=%s log_state=%s first_error=%s storage_signal=%s\n' \
    "$elapsed_ms" "$mode" "$pm_response" "$pm_code" "$log_state" "$first_error" "$storage_signal" >&2
  if [[ "$pm_response" == exception ]]; then
    printf 'Package Manager exception: pm_operation=%s pm_exception_class=%s pm_install_stage=%s pm_cause=%s pm_cause_class=%s\n' \
      "$operation" "$exception" "$stage" "$detail" "$cause" >&2
  fi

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
baseline="e2e/baselines/android-$android_version-unicode-field-en.png"
cp -- "$checkout/$baseline" "$flow_workspace/$baseline"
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
