#!/usr/bin/env bash
set -euo pipefail

phase=${1:?phase label required}
shift
[[ "$phase" =~ ^[a-zA-Z0-9_-]+$ ]] || {
  printf 'invalid Watchdog evidence phase\n' >&2
  exit 2
}

readable_files=()
for file in "$@"; do
  if [[ -f "$file" && -r "$file" ]]; then
    readable_files+=("$file")
    (("${#readable_files[@]}" < 16)) || break
  fi
done

if (("${#readable_files[@]}" == 0)); then
  printf 'Watchdog evidence: phase=%s source=unavailable watchdog=unavailable pre_timeout=unavailable full_timeout=unavailable killing_system_process=unavailable blocked_handler=unavailable blocked_monitor=unavailable handler_category=unavailable monitor_category=unavailable monitor_service=unavailable am_proc_died=unavailable am_crash=unavailable am_anr=unavailable event_system_server_death=unavailable event_system_server_pid=unavailable event_system_server_time_utc=unavailable log_system_server_pid=unavailable log_system_server_time_utc=unavailable system_server_death=unavailable zygote_restart=unavailable fatal_java=unavailable fatal_native=unavailable causation=unconfirmed\n' "$phase"
  exit 0
fi

for file in "${readable_files[@]}"; do
  [[ -f "$file" && -r "$file" ]] || continue
  head -c 8388608 -- "$file" || true
  printf '\n'
done | LC_ALL=C awk -v phase="$phase" '
  {
    line = tolower($0)
    if (line ~ /watchdog/) watchdog = 1
    if (line ~ /waited_until_pre_watchdog|watchdog-type:[[:space:]]*pre_watchdog|^[0-9-]+ [0-9:]+ system_server_pre_watchdog([[:space:]]|$)/) pre = 1
    if (line ~ /watchdog killing system process|watchdog-type:[[:space:]]*watchdog([[:space:]]|$)|^[0-9-]+ [0-9:]+ system_server_watchdog([[:space:]]|$)/ ||
        $0 ~ /^[0-9-]+ [0-9:.]+[[:space:]]+[0-9]+[[:space:]]+[0-9]+[[:space:]]+[A-Z][[:space:]]+watchdog[[:space:]]*:/) {
      full = 1
    }
    if (line ~ /watchdog killing system process/) killing = 1
    if (line ~ /blocked in handler/) {
      handler = 1
      if (line ~ /on main thread[[:space:]]*\(main\)/) handler_main = 1
      else if (line ~ /on foreground thread/) handler_foreground = 1
      else if (line ~ /on ui thread/) handler_ui = 1
      else if (line ~ /on i\/o thread/) handler_io = 1
      else if (line ~ /on display thread/) handler_display = 1
      else if (line ~ /on animation thread/) handler_animation = 1
      else if (line ~ /on surface animation thread/) handler_surface_animation = 1
      else if (line ~ /on monitor thread/) handler_monitor_thread = 1
    }
    if (line ~ /blocked in monitor/) {
      monitor = 1
      if (line ~ /\(monitor thread\)/) monitor_thread = 1
      else if (line ~ /\((foreground thread|android[.]fg)\)/) monitor_foreground = 1
      else if (line ~ /\(main\)/) monitor_main = 1
      else if (line ~ /\(ui thread\)/) monitor_ui = 1
      else if (line ~ /\(i\/o thread\)/) monitor_io = 1
      else if (line ~ /\((display thread|android[.]display)\)/) monitor_display_thread = 1
      else if (line ~ /\(animation thread\)/) monitor_animation = 1
      else if (line ~ /\(surface animation thread\)/) monitor_surface_animation = 1
      if (line ~ /activitymanagerservice/) monitor_activity = 1
      else if (line ~ /packagemanagerservice/) monitor_package = 1
      else if (line ~ /powermanagerservice/) monitor_power = 1
      else if (line ~ /windowmanagerservice/) monitor_window = 1
      else if (line ~ /inputmanagerservice/) monitor_input = 1
      else if (line ~ /batterystatsservice/) monitor_battery = 1
      else if (line ~ /displaymanagerservice/) monitor_display_service = 1
      else if (line ~ /storagemanagerservice/) monitor_storage = 1
      else if (line ~ /binderthreadmonitor/) monitor_binder = 1
    }
    if (line ~ /system server process [0-9]+ has died|system_server[^[:alnum:]]*.{0,60}(died|has died|death)/) server_death = 1
    if (line ~ /am_proc_died/) proc_died = 1
    if (line ~ /am_crash/) app_crash = 1
    if (line ~ /am_anr/) app_anr = 1
    if (match(line, /am_proc_died[[:space:]]*:[[:space:]]*\[[0-9]+,[1-9][0-9]{0,9},system_server([,\]])/)) {
      event_server_death = 1
      event_fields = substr(line, RSTART, RLENGTH)
      sub(/^.*\[/, "", event_fields)
      split(event_fields, fields, ",")
      captured_at = timestamp()
      if (event_server_pid == "" || (captured_at != "" && captured_at >= event_server_time)) {
        event_server_pid = fields[2]
        event_server_time = captured_at
      }
    }
    if (match(line, /system server process [1-9][0-9]{0,9} has died/)) {
      split(substr(line, RSTART, RLENGTH), fields, " ")
      captured_at = timestamp()
      if (log_server_pid == "" || (captured_at != "" && captured_at >= log_server_time)) {
        log_server_pid = fields[4]
        log_server_time = captured_at
      }
    }
    if (line ~ /restart(ing|ed)?[[:space:]]+(service[[:space:]]+)?["\047]?zygote|zygote[^[:alnum:]]*.{0,60}restart(ing|ed)?/) zygote_restart = 1
    if (line ~ /system_server_crash|fatal exception in system process|fatal exception[^[:alnum:]]*.{0,60}system_server/) fatal_java = 1
    if (line ~ /system_server_native_crash|fatal signal [0-9]+.*system_server|system_server.*fatal signal [0-9]+/) fatal_native = 1
    if (!NF) native_header = 0
    if ($5 == "F" && $6 == "DEBUG") {
      if (line ~ />>> .* <<</) {
        native_header = line ~ />>> system_server <<</ ? NR : 0
        native_pid = $3
      }
      if (native_header && NR - native_header <= 8 && $3 == native_pid && line ~ /:[[:space:]]+signal [0-9]+ \(sig/) fatal_native = 1
    }
  }
  function timestamp() {
    if ($1 ~ /^[0-9]{4}-[0-9]{2}-[0-9]{2}$/ && $2 ~ /^[0-9]{2}:[0-9]{2}:[0-9]{2}[.][0-9]{3,9}$/) return $1 "T" $2 "Z"
    return ""
  }
  function available(text) { return text == "" ? "unavailable" : text }
  function present(value) { return value ? "present" : "unobserved" }
  function category(value, names) {
    names = ""
    if (value == "handler") {
      if (handler_main) names = "main_thread"
      else if (handler_foreground) names = "foreground_thread"
      else if (handler_ui) names = "ui_thread"
      else if (handler_io) names = "io_thread"
      else if (handler_display) names = "display_thread"
      else if (handler_animation) names = "animation_thread"
      else if (handler_surface_animation) names = "surface_animation_thread"
      else if (handler_monitor_thread) names = "monitor_thread"
      else if (handler) names = "unknown"
      else names = "unobserved"
    } else {
      if (monitor_thread) names = "monitor_thread"
      else if (monitor_foreground) names = "foreground_thread"
      else if (monitor_main) names = "main_thread"
      else if (monitor_ui) names = "ui_thread"
      else if (monitor_io) names = "io_thread"
      else if (monitor_display_thread) names = "display_thread"
      else if (monitor_animation) names = "animation_thread"
      else if (monitor_surface_animation) names = "surface_animation_thread"
      else if (monitor) names = "unknown"
      else names = "unobserved"
    }
    return names
  }
  function component(value, names) {
    names = ""
    if (value == "monitor") {
      if (monitor_activity) names = "activity_manager"
      else if (monitor_package) names = "package_manager"
      else if (monitor_power) names = "power_manager"
      else if (monitor_window) names = "window_manager"
      else if (monitor_input) names = "input_manager"
      else if (monitor_battery) names = "battery_stats"
      else if (monitor_display_service) names = "display_manager"
      else if (monitor_storage) names = "storage_manager"
      else if (monitor_binder) names = "binder_thread_monitor"
      else if (monitor) names = "unknown"
      else names = "unobserved"
    }
    return names
  }
  END {
    printf "Watchdog evidence: phase=%s source=observed watchdog=%s pre_timeout=%s full_timeout=%s killing_system_process=%s blocked_handler=%s blocked_monitor=%s handler_category=%s monitor_category=%s monitor_service=%s am_proc_died=%s am_crash=%s am_anr=%s event_system_server_death=%s event_system_server_pid=%s event_system_server_time_utc=%s log_system_server_pid=%s log_system_server_time_utc=%s system_server_death=%s zygote_restart=%s fatal_java=%s fatal_native=%s causation=unconfirmed\n",
      phase, present(watchdog), present(pre), present(full), present(killing),
      present(handler), present(monitor), category("handler"), category("monitor"),
      component("monitor"), present(proc_died), present(app_crash), present(app_anr),
      present(event_server_death), available(event_server_pid), available(event_server_time),
      available(log_server_pid), available(log_server_time),
      present(server_death), present(zygote_restart), present(fatal_java), present(fatal_native)
  }
'
