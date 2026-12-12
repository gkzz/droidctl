#!/usr/bin/env bash
set -euo pipefail
umask 077

evidence=$DROIDCTL_ANR_EVIDENCE
avd=$DROIDCTL_ANR_AVD
image=$IMAGE
expected_page_size=$DROIDCTL_ANR_EXPECTED_PAGE_SIZE
serial=emulator-5554
[[ $evidence == /* && ! -e $evidence && ! -L $evidence && $avd =~ ^[a-zA-Z0-9_.-]+$ ]]
[[ $image =~ ^system-images\;android-[0-9.]+\;[a-zA-Z0-9_-]+\;x86_64$ ]]
[[ $expected_page_size == 4096 || $expected_page_size == 16384 ]]
mkdir -m 700 -- "$evidence"

adb_bin=$ANDROID_HOME/platform-tools/adb
emulator_bin=$ANDROID_HOME/emulator/emulator
sdkmanager_bin=${DROIDCTL_ANR_SDKMANAGER:-$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager}
image_dir=$(tr ';' '/' <<< "$image" | tr -d '\n')
image_properties=$ANDROID_HOME/$image_dir/source.properties
avd_config=$ANDROID_AVD_HOME/$avd.avd/config.ini
[[ -x $adb_bin && -x $emulator_bin && -f $image_properties && -f $avd_config ]]
partition=$(awk -F= '$1=="disk.dataPartition.size" {v=$2} END {print v}' "$avd_config")
[[ $partition == 8192M ]] || { printf 'AVD data partition must be configured to 8192M.\n' >&2; exit 1; }
configured_image_dir=$(awk -F= '$1=="image.sysdir.1" {v=$2} END {print v}' "$avd_config")
if [[ $configured_image_dir == /* ]]; then
  configured_image_path=$(readlink -f -- "$configured_image_dir")
else
  configured_image_path=$(readlink -f -- "$ANDROID_HOME/$configured_image_dir")
fi
expected_image_path=$(readlink -f -- "$ANDROID_HOME/$image_dir")
[[ -n $configured_image_path && $configured_image_path == "$expected_image_path" ]] || {
  printf 'AVD system image does not match the requested SDK image.\n' >&2
  exit 1
}
for userdata in userdata-qemu.img userdata-qemu.img.qcow2; do
  [[ ! -e $ANDROID_AVD_HOME/$avd.avd/$userdata && ! -L $ANDROID_AVD_HOME/$avd.avd/$userdata ]] || {
    printf 'Standalone control requires a fresh AVD without a runtime userdata image.\n' >&2
    exit 1
  }
done

started=$SECONDS
deadline=$((started + 900))
adb_server_pid=
emulator_pid=
logcat_pid=
transport=
last_pid=
samples=0
pid_changes=0
pid_unavailable=0
pm_failures=0
trial_status=125
observation_status=0
page_size=unavailable
image_revision=unavailable
sdk_revision=unavailable
emulator_version=unavailable
adb_version=unavailable
avd_profile=unknown
avd_display=unknown
guest_build_id=unavailable
guest_fingerprint=unavailable
guest_abi=unavailable
guest_locale=unavailable
guest_qemu=unavailable
guest_display=unavailable
guest_density=unavailable
logcat_status=unobserved
logcat_bytes=0
classification_file="$evidence/framework-control-watchdog-classifications.log"
trial_started_utc=$(date -u +%FT%TZ)
script_dir=$(cd -- "$(dirname -- "$0")" && pwd)
page_match=unavailable

write_summary() {
  result=failed
  (( trial_status == 0 )) && result=completed
  {
    printf '# Standalone framework control trial\n\n'
    printf -- '- Result: `%s` (status `%s`)\n' "$result" "$trial_status"
    printf -- '- Started (UTC): `%s`\n' "$trial_started_utc"
    printf -- '- Image: `%s` (revision `%s`)\n' "$image" "$image_revision"
    printf -- '- Emulator: `%s`; Platform Tools: `%s`; SDK revision: `%s`\n' "$emulator_version" "$adb_version" "$sdk_revision"
    printf -- '- AVD profile: `%s`; configured display: `%s`\n' "$avd_profile" "$avd_display"
    printf -- '- Guest build: `%s`; fingerprint: `%s`; ABI: `%s`; locale: `%s`; qemu: `%s`\n' "$guest_build_id" "$guest_fingerprint" "$guest_abi" "$guest_locale" "$guest_qemu"
    printf -- '- Guest display: `%s`; density: `%s`\n' "$guest_display" "$guest_density"
    printf -- '- Guest page size: `%s`; expected: `%s`; match: `%s`\n' "$page_size" "$expected_page_size" "$page_match"
    printf -- '- RAM: 4096 MB; data partition: 8192 MB; CPU: 4; GPU: swiftshader\n'
    printf -- '- Boot only: yes; APK installed: no; reboot: no; root: no\n'
    printf -- '- Samples: `%s`; PID changes: `%s`; PID unavailable: `%s`; PM probe failures: `%s`\n' "$samples" "$pid_changes" "$pid_unavailable" "$pm_failures"
    printf -- '- Observation duration: `%s` seconds; logcat capture: `%s` (`%s` bytes)\n\n' "$observation_seconds" "$logcat_status" "$logcat_bytes"
    printf '## Sanitized framework event classifications\n\n'
    if [[ -s $classification_file ]]; then cat -- "$classification_file"; else printf 'No classifier output was available.\n'; fi
  } >"$evidence/trial-summary.md"
}

stop_group() {
  pid=$1
  [[ -n $pid ]] || return 0
  kill -TERM -- "-$pid" 2>/dev/null || true
  stop_deadline=$((SECONDS + 5))
  while kill -0 -- "-$pid" 2>/dev/null && (( SECONDS < stop_deadline )); do sleep 0.1 || true; done
  kill -KILL -- "-$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
}
cleanup() {
  exit_status=$?
  trap - EXIT TERM INT HUP
  stop_group "$logcat_pid"
  stop_group "$emulator_pid"
  stop_group "$adb_server_pid"
  if (( trial_status == 125 )); then trial_status=$exit_status; fi
  : "${observation_seconds:=0}"
  write_summary || true
  printf 'framework_control_status=%s samples=%s system_server_pid_changes=%s system_server_pid_unavailable=%s pm_probe_failures=%s elapsed_seconds=%s\n' \
    "$trial_status" "$samples" "$pid_changes" "$pid_unavailable" "$pm_failures" "$((SECONDS - started))" >&2
  exit "$trial_status"
}
trap cleanup EXIT
trap 'exit 143' TERM
trap 'exit 130' INT
trap 'exit 129' HUP

if timeout --foreground -k 1s 2s bash -c ':</dev/tcp/127.0.0.1/15037' 2>/dev/null; then
  printf 'Standalone ADB port is occupied.\n' >&2
  exit 1
fi
command -v ss >/dev/null || { printf 'ss is required to verify private ADB listener ownership.\n' >&2; exit 1; }

# Start and own a dedicated ADB server before making client requests.
export ANDROID_ADB_SERVER_PORT=15037 ANDROID_ADB_SERVER_ADDRESS=127.0.0.1
export ADB_SERVER_SOCKET=tcp:127.0.0.1:15037 ADB_MDNS_AUTO_CONNECT=''
setsid "$adb_bin" -L tcp:15037 server nodaemon \
  >"$evidence/framework-control-adb-server.stdout.log" \
  2>"$evidence/framework-control-adb-server.stderr.log" &
adb_server_pid=$!
adb() {
  kill -0 "$adb_server_pid" 2>/dev/null || {
    printf 'Owned ADB server exited.\n' >&2
    return 1
  }
  timeout --foreground -k 1s 5s "$adb_bin" -H 127.0.0.1 -P 15037 "$@"
}
listener_verified=false
listener_deadline=$((SECONDS + 10))
while (( SECONDS < listener_deadline )); do
  kill -0 "$adb_server_pid" 2>/dev/null || exit 1
  ss -H -ltnp 'sport = :15037' >"$evidence/framework-control-listener.log" 2>"$evidence/framework-control-listener.stderr.log" || true
  if awk -v pid="$adb_server_pid" '$4=="127.0.0.1:15037" && index($NF,"pid=" pid ",") {found=1} END {exit !found}' \
    "$evidence/framework-control-listener.log"; then
    listener_verified=true
    break
  fi
  sleep 0.2
done
[[ $listener_verified == true ]] || { printf 'Could not verify the owned loopback ADB listener.\n' >&2; exit 1; }
ready=false
server_deadline=$((SECONDS + 10))
while (( SECONDS < server_deadline )); do
  kill -0 "$adb_server_pid" 2>/dev/null || exit 1
  if adb devices -l >"$evidence/framework-control-devices.log" 2>"$evidence/framework-control-adb.stderr.log"; then ready=true; break; fi
  sleep 0.2
done
[[ $ready == true ]] || { printf 'Owned ADB server did not start.\n' >&2; exit 1; }
awk 'NR>1 && NF {n++} END {exit n!=0}' "$evidence/framework-control-devices.log" || {
  printf 'Owned ADB server already has a device.\n' >&2
  exit 1
}

capture_host() {
  name=$1
  shift
  timeout --foreground -k 1s 10s "$@" >"$evidence/framework-control-$name.log" 2>"$evidence/framework-control-$name.stderr.log" || true
}
capture_host emulator-version "$emulator_bin" -version
capture_host adb-version "$adb_bin" -H 127.0.0.1 -P 15037 version
capture_host sdk-installed "$sdkmanager_bin" --list_installed
image_revision=$(awk -F= '$1=="Pkg.Revision" && $2~/^[0-9]+([.][0-9]+)*$/ {print $2;exit}' "$image_properties")
emulator_version=$(awk '/^Android emulator version / {print $4;exit}' "$evidence/framework-control-emulator-version.log")
adb_version=$(awk '/^Version / {print $2;exit}' "$evidence/framework-control-adb-version.log")
sdk_revision=$(awk -F '|' -v image="$image" '
  {
    path=$1; revision=$2
    gsub(/^[[:space:]]+|[[:space:]]+$/, "", path)
    gsub(/^[[:space:]]+|[[:space:]]+$/, "", revision)
    if (path == image && revision ~ /^[0-9]+([.][0-9]+)*$/) {print revision; exit}
  }
' "$evidence/framework-control-sdk-installed.log")
avd_profile=$(awk -F= '$1=="hw.device.name" {v=$2} END {if(v~/^[a-zA-Z0-9_.-]+$/)print v;else print "unknown"}' "$avd_config")
avd_display=$(awk -F= '
  $1=="hw.lcd.width" && $2~/^[0-9]+$/ {w=$2}
  $1=="hw.lcd.height" && $2~/^[0-9]+$/ {h=$2}
  $1=="hw.lcd.density" && $2~/^[0-9]+$/ {d=$2}
  END {if(w&&h&&d)print w "x" h "@" d;else print "unknown"}
' "$avd_config")
for item in image_revision emulator_version adb_version sdk_revision; do
  case "$item" in
    image_revision) version=$image_revision ;;
    emulator_version) version=$emulator_version ;;
    adb_version) version=$adb_version ;;
    sdk_revision) version=$sdk_revision ;;
  esac
  [[ $version =~ ^[0-9]+([.][0-9]+)*(-[0-9]+)?$ ]] || version=unavailable
  case "$item" in
    image_revision) image_revision=$version ;;
    emulator_version) emulator_version=$version ;;
    adb_version) adb_version=$version ;;
    sdk_revision) sdk_revision=$version ;;
  esac
done
printf 'Framework control host: backend=adb_cli image=%s image_revision=%s sdk_revision=%s emulator_version=%s adb_version=%s avd_profile=%s avd_display_config=%s expected_page_size=%s\n' \
  "$image" "$image_revision" "$sdk_revision" "$emulator_version" "$adb_version" "$avd_profile" "$avd_display" "$expected_page_size"

startup_flags=()
if [[ ${DROIDCTL_ANR_BOOT_ANIMATION:-false} != true ]]; then
  startup_flags+=(-no-boot-anim)
fi
if [[ ${DROIDCTL_ANR_DELAY_ADB:-false} == true ]]; then
  startup_flags+=(-delay-adb)
fi
setsid "$emulator_bin" -avd "$avd" -port 5554 \
  -no-window -no-audio -no-snapshot "${startup_flags[@]}" -accel on -gpu swiftshader -cores 4 -memory 4096 \
  >"$evidence/framework-control-emulator.stdout.log" \
  2>"$evidence/framework-control-emulator.stderr.log" &
emulator_pid=$!
device_deadline=$((SECONDS + 600))
while (( SECONDS < device_deadline )); do
  kill -0 "$emulator_pid" 2>/dev/null || { printf 'Owned Emulator exited before boot.\n' >&2; exit 1; }
  if adb devices -l >"$evidence/framework-control-devices.log" 2>"$evidence/framework-control-adb.stderr.log"; then
    transport=$(awk -v serial="$serial" '
      NR > 1 && NF {
        devices++
        if ($1 != serial || $2 != "device") next
        for (i = 3; i <= NF; i++) {
          if ($i ~ /^transport_id:[1-9][0-9]*$/) {
            ids++
            id = substr($i, 14)
          }
        }
      }
      END { if (devices == 1 && ids == 1) print id }
    ' "$evidence/framework-control-devices.log")
    [[ -n $transport ]] && break
  fi
  sleep 1
done
[[ -n $transport ]] || { printf 'Expected Emulator did not connect.\n' >&2; exit 1; }

verify_target() {
  adb devices -l >"$evidence/framework-control-devices.log" 2>"$evidence/framework-control-adb.stderr.log" || return 1
  awk -v s="$serial" -v id="$transport" '
    NR>1 && NF {if($1==s && $2=="device" && $0~("transport_id:" id "([[:space:]]|$)"))m++;else o++}
    END {exit !(m==1 && o==0)}
  ' "$evidence/framework-control-devices.log"
}
capture_guest() {
  phase=$1
  command=$2
  { (ulimit -f 1024 && timeout --foreground -k 1s 5s "$adb_bin" -H 127.0.0.1 -P 15037 -t "$transport" shell "$command") \
    >"$evidence/framework-control-$phase.stdout.log" 2>"$evidence/framework-control-$phase.stderr.log"; } 2>/dev/null
}
verify_target || { printf 'Dedicated serial and transport verification failed.\n' >&2; exit 1; }

: >"$classification_file"
setsid bash -c 'ulimit -f 8192; exec timeout --foreground -k 2s 700s "$@"' bash \
  "$adb_bin" -H 127.0.0.1 -P 15037 -t "$transport" \
  logcat -b main -b system -b crash -b events -v threadtime -v year -v UTC \
  >"$evidence/framework-control-logcat.log" \
  2>"$evidence/framework-control-logcat.stderr.log" &
logcat_pid=$!

boot_deadline=$device_deadline
boot_ready=false
while (( SECONDS < boot_deadline )); do
  kill -0 "$emulator_pid" 2>/dev/null || { printf 'Owned Emulator exited during boot.\n' >&2; exit 1; }
  if verify_target && capture_guest boot-completed 'getprop sys.boot_completed' &&
    grep -Fxq 1 "$evidence/framework-control-boot-completed.stdout.log"; then
    boot_ready=true
    break
  fi
  sleep 1
done
[[ $boot_ready == true ]] || {
  printf 'Android boot completion was not observed.\n' >&2
  exit 1
}
boot_ready=$SECONDS
printf 'Framework control boot: serial=%s transport_id=%s boot_completed=1\n' "$serial" "$transport"
observation_end=$((boot_ready + 120))
next_sample=$boot_ready
while (( SECONDS < observation_end && SECONDS < deadline )); do
  if (( SECONDS < next_sample )); then sleep "$((next_sample - SECONDS))"; fi
  (( SECONDS < observation_end && SECONDS < deadline )) || break
  samples=$((samples + 1))
  phase=$(printf 'sample-%03d' "$samples")
  if ! kill -0 "$emulator_pid" 2>/dev/null; then
    printf 'Owned Emulator exited during observation: phase=%s\n' "$phase"
    observation_status=1
    break
  fi
  if ! verify_target; then
    printf 'Framework control transport unavailable: phase=%s\n' "$phase"
    observation_status=1
    break
  fi
  capture_guest "$phase-health" \
    'printf "PID_BEGIN\n"; pidof system_server 2>/dev/null || true; printf "\nMEMINFO_BEGIN\n"; cat /proc/meminfo || true; printf "MEMINFO_END\n"' &
  health_job=$!
  capture_guest "$phase-pm" 'pm path android' &
  pm_job=$!
  wait "$health_job" || true
  if wait "$pm_job"; then pm_command_ok=true; else pm_command_ok=false; fi
  pid=$(awk '/^PID_BEGIN$/ {reading=1;next} /^MEMINFO_BEGIN$/ {reading=0} reading && /^[1-9][0-9]{0,9}$/ {print;exit}' \
    "$evidence/framework-control-$phase-health.stdout.log")
  [[ $pid =~ ^[1-9][0-9]{0,9}$ ]] || pid=unavailable
  sample_utc=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  pm_status=unresponsive
  if [[ $pm_command_ok == true ]] && grep -Eq '^package:/[^[:space:]]+' "$evidence/framework-control-$phase-pm.stdout.log"; then
    pm_status=responded
  else
    pm_failures=$((pm_failures + 1))
  fi
  memory=$(awk '
    $1~/^(MemTotal|MemAvailable|MemFree|SwapTotal|SwapFree):$/ && $2~/^[0-9]{1,16}$/ && $3=="kB" {
      key=$1; sub(/:$/,"",key); values[key]=$2
    }
    END {
      for (i=1;i<=5;i++) {
        split("MemTotal MemAvailable MemFree SwapTotal SwapFree", keys, " ")
        if (values[keys[i]]=="") values[keys[i]]="unavailable"
        if (i>1) printf " "
        printf "%s", values[keys[i]]
      }
    }
  ' "$evidence/framework-control-$phase-health.stdout.log")
  read -r mem_total mem_available mem_free swap_total swap_free <<< "$memory"
  if [[ $pid == unavailable ]]; then
    pid_unavailable=$((pid_unavailable + 1))
    printf 'Framework control sample: phase=%s time_utc=%s after_boot_seconds=%s pid=unavailable pm=%s mem_total_kib=%s mem_available_kib=%s mem_free_kib=%s swap_total_kib=%s swap_free_kib=%s\n' \
      "$phase" "$sample_utc" "$((SECONDS - boot_ready))" "$pm_status" "$mem_total" "$mem_available" "$mem_free" "$swap_total" "$swap_free"
  else
    printf 'Framework control sample: phase=%s time_utc=%s after_boot_seconds=%s pid=%s pm=%s mem_total_kib=%s mem_available_kib=%s mem_free_kib=%s swap_total_kib=%s swap_free_kib=%s\n' \
      "$phase" "$sample_utc" "$((SECONDS - boot_ready))" "$pid" "$pm_status" "$mem_total" "$mem_available" "$mem_free" "$swap_total" "$swap_free"
    if [[ -n $last_pid && $pid != "$last_pid" ]]; then
      pid_changes=$((pid_changes + 1))
      printf 'Framework system_server PID transition: phase=%s time_utc=%s previous_pid=%s current_pid=%s\n' "$phase" "$sample_utc" "$last_pid" "$pid"
      snapshot="$evidence/framework-control-$phase-pid-change.log"
      { (ulimit -f 1024 && timeout --foreground -k 1s 5s "$adb_bin" -H 127.0.0.1 -P 15037 -t "$transport" logcat -b main -b system -b crash -b events -d -t 500 -v threadtime -v year -v UTC) \
        >"$snapshot" 2>"$evidence/framework-control-$phase-pid-change.stderr.log"; } 2>/dev/null || true
      classification=$(timeout --foreground -k 1s 5s bash "$script_dir/anr-watchdog-evidence.sh" "$phase" "$snapshot" 2>/dev/null || true)
      [[ $classification == *"Watchdog evidence:"* ]] || classification="Watchdog evidence: phase=$phase source=unavailable causation=unconfirmed"
      printf '%s\n' "$classification" >>"$classification_file"
      printf '%s\n' "$classification"
    fi
    last_pid=$pid
  fi
  next_sample=$((next_sample + 5))
done

observation_seconds=$((SECONDS - boot_ready))
snapshot="$evidence/framework-control-final-logcat.log"
if verify_target; then
  { (ulimit -f 1024 && timeout --foreground -k 1s 5s "$adb_bin" -H 127.0.0.1 -P 15037 -t "$transport" logcat -b main -b system -b crash -b events -d -t 500 -v threadtime -v year -v UTC) \
    >"$snapshot" 2>"$evidence/framework-control-final-logcat.stderr.log"; } 2>/dev/null || true
fi
classification=$(timeout --foreground -k 1s 5s bash "$script_dir/anr-watchdog-evidence.sh" final \
  "$evidence/framework-control-logcat.log" "$snapshot" 2>/dev/null || true)
[[ $classification == *"Watchdog evidence:"* ]] || classification='Watchdog evidence: phase=final source=unavailable causation=unconfirmed'
printf '%s\n' "$classification" >>"$classification_file"
printf '%s\n' "$classification"

# Collect descriptive guest metadata after the timed framework observation.
if verify_target && capture_guest guest-metadata \
  'printf "BUILD_ID_BEGIN\n"; getprop ro.build.id || true; printf "BUILD_ID_END\nFINGERPRINT_BEGIN\n"; getprop ro.build.fingerprint || true; printf "FINGERPRINT_END\nABI_BEGIN\n"; getprop ro.product.cpu.abi || true; printf "ABI_END\nLOCALE_BEGIN\n"; getprop persist.sys.locale || true; printf "LOCALE_END\nQEMU_BEGIN\n"; getprop ro.kernel.qemu || true; printf "QEMU_END\nDISPLAY_BEGIN\n"; wm size || true; printf "DISPLAY_END\nDENSITY_BEGIN\n"; wm density || true; printf "DENSITY_END\nPAGE_BEGIN\n"; getconf PAGE_SIZE || true; printf "PAGE_END\nBOOT_ID_BEGIN\n"; cat /proc/sys/kernel/random/boot_id || true; printf "BOOT_ID_END\n"'; then
  page_size=$(awk '/^PAGE_BEGIN$/ {reading=1;next} /^PAGE_END$/ {reading=0} reading && /^[0-9]+$/ {print;exit}' "$evidence/framework-control-guest-metadata.stdout.log")
  [[ $page_size == 4096 || $page_size == 16384 ]] || page_size=unavailable
  guest_build_id=$(awk '/^BUILD_ID_BEGIN$/ {reading=1;next} /^BUILD_ID_END$/ {reading=0} reading {print;exit}' "$evidence/framework-control-guest-metadata.stdout.log")
  guest_fingerprint=$(awk '/^FINGERPRINT_BEGIN$/ {reading=1;next} /^FINGERPRINT_END$/ {reading=0} reading {print;exit}' "$evidence/framework-control-guest-metadata.stdout.log")
  guest_abi=$(awk '/^ABI_BEGIN$/ {reading=1;next} /^ABI_END$/ {reading=0} reading {print;exit}' "$evidence/framework-control-guest-metadata.stdout.log")
  guest_locale=$(awk '/^LOCALE_BEGIN$/ {reading=1;next} /^LOCALE_END$/ {reading=0} reading {print;exit}' "$evidence/framework-control-guest-metadata.stdout.log")
  guest_qemu=$(awk '/^QEMU_BEGIN$/ {reading=1;next} /^QEMU_END$/ {reading=0} reading {print;exit}' "$evidence/framework-control-guest-metadata.stdout.log")
  guest_display=$(awk '/^DISPLAY_BEGIN$/ {reading=1;next} /^DISPLAY_END$/ {reading=0} reading && /^Physical size: [0-9]+x[0-9]+$/ {physical=$3} reading && /^Override size: [0-9]+x[0-9]+$/ {override=$3} END {if(override)print override;else if(physical)print physical}' "$evidence/framework-control-guest-metadata.stdout.log")
  guest_density=$(awk '/^DENSITY_BEGIN$/ {reading=1;next} /^DENSITY_END$/ {reading=0} reading && /^Physical density: [0-9]+$/ {physical=$3} reading && /^Override density: [0-9]+$/ {override=$3} END {if(override)print override;else if(physical)print physical}' "$evidence/framework-control-guest-metadata.stdout.log")
  [[ $guest_build_id =~ ^[A-Za-z0-9._-]{1,64}$ ]] || guest_build_id=unavailable
  [[ $guest_fingerprint =~ ^[A-Za-z0-9._:/-]{1,200}$ ]] || guest_fingerprint=unavailable
  [[ $guest_abi =~ ^[A-Za-z0-9._-]{1,64}$ ]] || guest_abi=unavailable
  [[ $guest_locale =~ ^[A-Za-z0-9_.@-]{1,64}$ ]] || guest_locale=unavailable
  [[ $guest_qemu =~ ^[0-9]{1,3}$ ]] || guest_qemu=unavailable
  [[ $guest_display =~ ^[0-9]+x[0-9]+$ ]] || guest_display=unavailable
  [[ $guest_density =~ ^[0-9]+$ ]] || guest_density=unavailable
  if [[ $page_size == "$expected_page_size" ]]; then page_match=true; elif [[ $page_size == unavailable ]]; then page_match=unavailable; else page_match=false; fi
else
  page_size=unavailable
fi
logcat_bytes=$(wc -c <"$evidence/framework-control-logcat.log")
if (( logcat_bytes >= 8388608 )); then
  logcat_status=capped
elif kill -0 "$logcat_pid" 2>/dev/null; then
  logcat_status=running
else
  logcat_status=stopped
fi
printf 'Framework control result: backend=adb_cli expected_page_size=%s actual_page_size=%s boot_only=true samples=%s system_server_pid_changes=%s system_server_pid_unavailable=%s pm_probe_failures=%s observation_seconds=%s\n' \
  "$expected_page_size" "$page_size" "$samples" "$pid_changes" "$pid_unavailable" "$pm_failures" "$observation_seconds"
if [[ $page_match == false ]]; then trial_status=2; else trial_status=$observation_status; fi
