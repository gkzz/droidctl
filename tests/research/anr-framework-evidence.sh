#!/usr/bin/env bash
set -euo pipefail
umask 077

anr_framework_capture() {
  local evidence=$1 transport=$2 phase=$3 mode=$4
  local base="$evidence/framework-$phase" raw status=unavailable raw_value parsed key value service
  local mem_total=unavailable mem_available=unavailable mem_free=unavailable
  local swap_total=unavailable swap_free=unavailable
  local psi_some_avg10=unavailable psi_some_avg60=unavailable psi_some_avg300=unavailable psi_some_total=unavailable
  local psi_full_avg10=unavailable psi_full_avg60=unavailable psi_full_avg300=unavailable psi_full_total=unavailable
  local pid=unavailable zygote=unavailable servicemanager=unavailable
  local activity=unavailable package=unavailable window=unavailable
  local kernel_source=unavailable kernel_oom=unavailable system_server_oom_kill=unavailable lmkd=unavailable watchdog=unavailable
  local zygote_death=unavailable system_server_death=unavailable
  local remote_command

  case "$mode" in
    sample|restart) ;;
    *) printf 'invalid framework evidence mode\n' >&2; return 2 ;;
  esac
  [[ -d "$evidence" && "$transport" =~ ^[1-9][0-9]*$ && "$phase" =~ ^[a-zA-Z0-9_-]+$ ]] || {
    printf 'invalid framework evidence arguments\n' >&2
    return 2
  }

  raw="$base-guest.stdout.log"
  remote_command='printf "PID="; pidof system_server 2>/dev/null || true; printf "\nMEMINFO_BEGIN\n"; cat /proc/meminfo || true; printf "MEMINFO_END\nPSI_BEGIN\n"; cat /proc/pressure/memory || true; printf "PSI_END\nZYGOTE="; getprop init.svc.zygote || true; printf "\nSERVICEMANAGER="; getprop init.svc.servicemanager || true; printf "\n"'
  if anr_framework_probe "$transport" "$remote_command" "$raw" "$base-guest.stderr.log"; then
    if raw_value=$(awk -F= '{ sub(/\r$/, "") } NF == 2 && $1 == "PID" { print $2; exit }' "$raw") &&
      [[ "$raw_value" =~ ^[1-9][0-9]{0,9}$ ]]; then
      pid=$raw_value
    fi
    if parsed=$(awk '
      { sub(/\r$/, "") }
      /^MEMINFO_BEGIN$/ { in_mem = 1; next }
      /^MEMINFO_END$/ { in_mem = 0; next }
      in_mem && NF == 3 && $1 ~ /^(MemTotal|MemAvailable|MemFree|SwapTotal|SwapFree):$/ &&
        $2 ~ /^[0-9]{1,16}$/ && $3 == "kB" {
        key = $1
        sub(/:$/, "", key)
        value[key] = $2
      }
      /^PSI_BEGIN$/ { in_psi = 1; next }
      /^PSI_END$/ { in_psi = 0; next }
      in_psi && ($1 == "some" || $1 == "full") {
        prefix = $1
        for (i = 2; i <= NF; i++) {
          if (split($i, pair, "=") != 2) continue
          if (pair[1] ~ /^avg(10|60|300)$/ && pair[2] ~ /^[0-9]{1,6}([.][0-9]{1,6})?$/) value[prefix "_" pair[1]] = pair[2]
          if (pair[1] == "total" && pair[2] ~ /^[0-9]{1,20}$/) value[prefix "_total"] = pair[2]
        }
      }
      /^ZYGOTE=/ { sub(/^ZYGOTE=/, ""); zygote = $0 }
      /^SERVICEMANAGER=/ { sub(/^SERVICEMANAGER=/, ""); servicemanager = $0 }
      END {
        print "mem_total", value["MemTotal"]
        print "mem_available", value["MemAvailable"]
        print "mem_free", value["MemFree"]
        print "swap_total", value["SwapTotal"]
        print "swap_free", value["SwapFree"]
        print "psi_some_avg10", value["some_avg10"]
        print "psi_some_avg60", value["some_avg60"]
        print "psi_some_avg300", value["some_avg300"]
        print "psi_some_total", value["some_total"]
        print "psi_full_avg10", value["full_avg10"]
        print "psi_full_avg60", value["full_avg60"]
        print "psi_full_avg300", value["full_avg300"]
        print "psi_full_total", value["full_total"]
        print "zygote", zygote
        print "servicemanager", servicemanager
      }
    ' "$raw"); then
      while read -r key value; do
        [[ "$value" =~ ^[a-zA-Z0-9_.-]+$ ]] || value=unavailable
        case "$key" in
          mem_total) mem_total=$value ;;
          mem_available) mem_available=$value ;;
          mem_free) mem_free=$value ;;
          swap_total) swap_total=$value ;;
          swap_free) swap_free=$value ;;
          psi_some_avg10) psi_some_avg10=$value ;;
          psi_some_avg60) psi_some_avg60=$value ;;
          psi_some_avg300) psi_some_avg300=$value ;;
          psi_some_total) psi_some_total=$value ;;
          psi_full_avg10) psi_full_avg10=$value ;;
          psi_full_avg60) psi_full_avg60=$value ;;
          psi_full_avg300) psi_full_avg300=$value ;;
          psi_full_total) psi_full_total=$value ;;
          zygote) zygote=$(anr_service_state "$value") ;;
          servicemanager) servicemanager=$(anr_service_state "$value") ;;
        esac
      done <<< "$parsed"
    fi
  fi

  printf 'Memory %s: MemTotal_kib=%s MemAvailable_kib=%s MemFree_kib=%s SwapTotal_kib=%s SwapFree_kib=%s psi_some_avg10=%s psi_some_avg60=%s psi_some_avg300=%s psi_some_total_us=%s psi_full_avg10=%s psi_full_avg60=%s psi_full_avg300=%s psi_full_total_us=%s\n' \
    "$phase" "$mem_total" "$mem_available" "$mem_free" "$swap_total" "$swap_free" \
    "$psi_some_avg10" "$psi_some_avg60" "$psi_some_avg300" "$psi_some_total" \
    "$psi_full_avg10" "$psi_full_avg60" "$psi_full_avg300" "$psi_full_total"
  printf 'Framework %s: system_server_pid=%s zygote=%s servicemanager=%s\n' \
    "$phase" "$pid" "$zygote" "$servicemanager"

  [[ "$mode" == restart ]] || return 0

  raw="$base-kernel-dmesg.stdout.log"
  if anr_framework_probe "$transport" 'dmesg | tail -n 500' "$raw" "$base-kernel-dmesg.stderr.log" && [[ -s "$raw" ]] &&
    ! grep -Eiq 'read kernel buffer failed|permission denied|operation not permitted' "$raw" "$base-kernel-dmesg.stderr.log"; then
    kernel_source=dmesg
  else
    raw="$base-kernel-logcat.stdout.log"
    if anr_framework_probe "$transport" 'logcat -b kernel -d -t 500 -v brief' "$raw" "$base-kernel-logcat.stderr.log"; then
      kernel_source=kernel_logcat
    fi
  fi
  if [[ "$kernel_source" != unavailable ]]; then
    kernel_oom=unobserved
    system_server_oom_kill=unobserved
    if grep -Eiq 'invoked oom[-_]killer|oom[-_]kill:|out of memory: kill(ed)? process' "$raw"; then
      kernel_oom=present
    fi
    if grep -Eiq 'oom[-_]kill:.*[[:space:],]task=system_server([[:space:],]|$)|out of memory: kill(ed)? process [0-9]+ \(system_server\)' "$raw"; then
      system_server_oom_kill=present
    fi
  fi

  for service in activity package window; do
    raw="$base-service-$service.stdout.log"
    if anr_framework_probe "$transport" "service check $service" "$raw" "$base-service-$service.stderr.log"; then
      if grep -Fxq "Service $service: found" "$raw"; then
        status=found
      elif grep -Fxq "Service $service: not found" "$raw"; then
        status=not_found
      else
        status=unavailable
      fi
    else
      status=unavailable
    fi
    case "$service" in
      activity) activity=$status ;;
      package) package=$status ;;
      window) window=$status ;;
    esac
  done

  local -a log_buffers=(system crash events main)
  local combined_logs="$base-logcat-markers.all.log" all_logs_available=true
  : > "$combined_logs"
  for buffer in "${log_buffers[@]}"; do
    raw="$base-$buffer-markers.stdout.log"
    if anr_framework_probe "$transport" "logcat -b $buffer -d -t 500 -v brief" "$raw" "$base-$buffer-markers.stderr.log"; then
      cat -- "$raw" >> "$combined_logs"
    else
      all_logs_available=false
    fi
  done
  if [[ "$all_logs_available" == true || -s "$combined_logs" ]]; then
    local markers
    markers=$(LC_ALL=C awk '
      {
        line = tolower($0)
        if ((line ~ /(^|[^a-z])lmkd([^a-z]|$)|lowmemorykiller/) && line ~ /kill|pressure|oom/) lmkd = 1
        if (line ~ /watchdog/ && line ~ /kill|blocked|timeout|fatal/) watchdog = 1
        if (/FATAL EXCEPTION IN SYSTEM PROCESS/) server = 1
        if ((line ~ /zygote/ || line ~ /system_server/) && line ~ /died|death|killed|crash|restart|fatal/) {
          if (line ~ /zygote/) zygote = 1
          if (line ~ /system_server/) server = 1
        }
      }
      END { printf "%s %s %s %s", lmkd ? "present" : "unobserved", watchdog ? "present" : "unobserved", zygote ? "present" : "unobserved", server ? "present" : "unobserved" }
    ' "$combined_logs")
    read -r lmkd watchdog zygote_death system_server_death <<< "$markers"
  fi
  if [[ "$all_logs_available" != true ]]; then
    [[ "$lmkd" == present ]] || lmkd=unavailable
    [[ "$watchdog" == present ]] || watchdog=unavailable
    [[ "$zygote_death" == present ]] || zygote_death=unavailable
    [[ "$system_server_death" == present ]] || system_server_death=unavailable
  fi
  printf 'Framework restart %s: activity=%s package=%s window=%s kernel_log_source=%s kernel_oom=%s system_server_oom_kill=%s lmkd=%s watchdog=%s zygote_death=%s system_server_death=%s\n' \
    "$phase" "$activity" "$package" "$window" "$kernel_source" "$kernel_oom" "$system_server_oom_kill" "$lmkd" "$watchdog" "$zygote_death" "$system_server_death"
}

anr_framework_probe() {
  local transport=$1 command=$2 stdout=$3 stderr=$4 limit=${DROIDCTL_ANR_PROBE_TIMEOUT_SECONDS:-3}
  [[ "$limit" =~ ^[1-3]$ ]] || limit=3
  { (ulimit -f 1024 && timeout --foreground -k 1s "${limit}s" adb -t "$transport" shell "$command") \
    >"$stdout" 2>"$stderr"; } 2>/dev/null
}

anr_service_state() {
  case "$1" in
    running|stopped|restarting|restarting2|disabled) printf '%s' "$1" ;;
    *) printf unavailable ;;
  esac
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  [[ $# == 4 ]] || { printf 'usage: %s <evidence> <transport-id> <phase> <sample|restart>\n' "$0" >&2; exit 2; }
  anr_framework_capture "$1" "$2" "$3" "$4"
fi
