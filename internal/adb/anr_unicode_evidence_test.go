package adb

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var anrBinderMarkers = []struct {
	label string
	match *regexp.Regexp
}{
	{"activity_binder_error", regexp.MustCompile(`(?i)cmd: Failure calling service activity:.*Broken pipe`)},
	{"window_binder_error", regexp.MustCompile(`(?i)cmd: Failure calling service window:.*Broken pipe`)},
	{"binder_dead_object_reported", regexp.MustCompile(`(?i)DEAD_OBJECT|DeadObjectException`)},
}

var anrMetadataProperty = regexp.MustCompile(`^[a-zA-Z0-9_./:+-]{1,200}$`)
var anrTrialDisplaySize = regexp.MustCompile(`^(Physical|Override) size: [1-9][0-9]*x[1-9][0-9]*$`)
var anrDisplayDensity = regexp.MustCompile(`^(Physical|Override) density: [1-9][0-9]*$`)
var anrResourceConfig = regexp.MustCompile(`^config: [a-zA-Z0-9_+.-]{1,400}$`)
var anrPMPath = regexp.MustCompile(`(?m)^package:/[^[:space:]]+`)
var anrServerCrash = regexp.MustCompile(`FATAL EXCEPTION IN SYSTEM PROCESS|Process: system_server([,[:space:]]|$)`)

type anrMetadataResult struct {
	status     string
	saveFailed bool
}

func (trial *anrUnicodeTrial) metadata(ctx context.Context) {
	deadline := time.Now().Add(20 * time.Second)
	successes, failures := 0, 0
	first, binder := "none", "none"
	save := func(name, data string) {
		if trial.write(name, data) != nil {
			trial.metadataResult.saveFailed = true
			trial.report("metadata_evidence_save=failed file=%s\n", name)
		}
	}
	collect := func(name string, pattern *regexp.Regexp, fallback string, args ...string) string {
		probeCtx, cancel := context.WithDeadline(ctx, deadline)
		out, stderr, status := trial.device(probeCtx, 3*time.Second, 1024*1024, append([]string{"shell"}, args...)...)
		cancel()
		save("metadata-"+name+".stdout.log", out)
		save("metadata-"+name+".stderr.log", stderr)
		state := "unavailable"
		if status == 0 {
			value := strings.TrimSpace(out)
			if name == "getprop_persist.sys.locale" && value == "" {
				trial.report("metadata_probe=%s state=unset exit=0 binder_error=none\n", name)
				return "unset"
			}
			if strings.HasPrefix(name, "getprop_") {
				if !pattern.MatchString(value) {
					value = ""
				}
			} else {
				value = anrMetadataLines(value, pattern, "")
			}
			if value != "" && value != "unavailable" {
				successes++
				trial.report("metadata_probe=%s state=ok exit=0 binder_error=none\n", name)
				return value
			}
			state = "invalid_output"
		}
		failures++
		label := "unclassified"
		for _, marker := range anrBinderMarkers {
			if marker.match.MatchString(out) || marker.match.MatchString(stderr) {
				label = marker.label
				break
			}
		}
		if binder == "none" || binder == "unclassified" {
			binder = label
		}
		trial.report("Android metadata probe failed (probe=%s, exit=%d).\n", name, status)
		trial.report("metadata_probe=%s state=%s exit=%d binder_error=%s\n", name, state, status, label)
		if failures == 1 {
			first = name
			start := time.Now()
			trial.frameworkState(ctx, "metadata_failure")
			deadline = deadline.Add(time.Since(start))
		}
		return fallback
	}
	configuration := collect("am_get_config", anrResourceConfig, "unavailable", "am", "get-config")
	var environment strings.Builder
	_, _ = fmt.Fprintln(&environment, time.Now().UTC().Format(time.RFC3339))
	for _, property := range []string{"ro.build.fingerprint", "ro.build.id", "ro.product.locale", "persist.sys.locale"} {
		value := collect("getprop_"+property, anrMetadataProperty, "unavailable", "getprop", property)
		_, _ = fmt.Fprintf(&environment, "%s=%s\n", property, value)
	}
	_, _ = fmt.Fprintf(&environment, "Effective Android resource configuration: %s\n", configuration)
	_, _ = fmt.Fprintln(&environment, collect("wm_size", anrTrialDisplaySize, "Display size: unavailable", "wm", "size"))
	_, _ = fmt.Fprintln(&environment, collect("wm_density", anrDisplayDensity, "Display density: unavailable", "wm", "density"))
	save("environment.txt", environment.String())
	trial.report("%s", environment.String())
	status := "complete"
	if successes == 0 {
		status = "unavailable"
	} else if failures != 0 {
		status = "partial"
	}
	trial.metadataResult.status = status
	save("metadata-status", status+"\n")
	trial.report("metadata_status=%s metadata_failure_count=%d metadata_first_failure=%s metadata_binder_error=%s\n", status, failures, first, binder)
}

func anrMetadataLines(raw string, pattern *regexp.Regexp, fallback string) string {
	var lines []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if pattern.MatchString(line) {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return fallback
	}
	return strings.Join(lines, "\n")
}

func (trial *anrUnicodeTrial) frameworkState(parent context.Context, phase string) {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	if !trial.target(ctx) {
		trial.report("Framework after %s: transport=unavailable\n", phase)
		trial.report("System server: phase=%s pid=unavailable pid_state=unavailable previous_pid_state=unavailable\n", phase)
		trial.guestStorage(ctx, phase, false)
		return
	}
	server := "unavailable"
	if trial.recordPID(ctx, phase) != "unavailable" {
		server = "observed"
	}
	trial.guestStorage(ctx, phase, true)
	probe := func(name string, args ...string) (string, int) {
		return trial.probe(ctx, phase+"-"+name, args...)
	}
	boot := "unavailable"
	if out, status := probe("boot", "shell", "getprop", "sys.boot_completed"); status == 0 && out == "1" {
		boot = "yes"
	}
	services := map[string]string{}
	for _, service := range []string{"activity", "package", "window"} {
		state := "unavailable"
		if out, status := probe(service, "shell", "service", "check", service); status == 0 {
			switch out {
			case "Service " + service + ": found":
				state = "found"
			case "Service " + service + ": not found":
				state = "not_found"
			}
		}
		services[service] = state
	}
	pm, am, wm, memory, crash := "unavailable", "unavailable", "unavailable", "unavailable", "unavailable"
	if out, status := probe("pm", "shell", "pm", "path", "android"); status == 0 && anrPMPath.MatchString(out) {
		pm = "responded"
	}
	if out, status := probe("am-recheck", "shell", "am", "get-config"); status == 0 && strings.HasPrefix(out, "config: ") {
		am = "responded"
	}
	if out, status := probe("wm-recheck", "shell", "wm", "size"); status == 0 {
		if anrMetadataLines(out, anrTrialDisplaySize, "") != "" {
			wm = "responded"
		}
	} else if status == 124 {
		wm = "timeout"
	} else {
		wm = "exit_" + strconv.Itoa(status)
	}
	if out, status := probe("memory", "shell", "cat", "/proc/meminfo"); status == 0 && strings.HasPrefix(out, "MemTotal:") {
		memory = "captured"
	}
	if out, status := probe("crash", "logcat", "-b", "crash", "-d", "-t", "200"); status == 0 {
		crash = "no_marker"
		if anrServerCrash.MatchString(out) {
			crash = "system_server_marker"
		}
	}
	trial.report("Framework after %s: boot_completed=%s system_server=%s activity=%s package=%s pm_path=%s am_recheck=%s memory=%s crash=%s window=%s wm_recheck=%s\n",
		phase, boot, server, services["activity"], services["package"], pm, am, memory, crash, services["window"], wm)
	out, status := probe("system", "logcat", "-b", "system", "-d", "-t", "300", "-v", "brief")
	trial.report("System log after %s:", phase)
	for _, marker := range anrSystemLogMarkers {
		state := "unavailable"
		if status == 0 {
			state = "unobserved"
			if marker.match.MatchString(out) {
				state = "present"
			}
		}
		trial.report(" %s=%s", marker.name, state)
	}
	trial.report("\n")
}

var anrSystemLogMarkers = []struct {
	name  string
	match *regexp.Regexp
}{
	{"system_server", regexp.MustCompile(`(?m)^[WEF]/.*(?:system_server|FATAL EXCEPTION IN SYSTEM PROCESS)`)},
	{"package_installer", regexp.MustCompile(`(?m)^[WEF]/PackageInstaller(?:Session)?[ (]`)},
	{"installd", regexp.MustCompile(`(?m)^[WEF]/installd[ (]`)},
	{"storage", regexp.MustCompile(`(?im)^[WEF]/.*(?:no space left on device|not enough (?:free )?space|insufficient storage|enospc)`)},
	{"oom", regexp.MustCompile(`(?im)^[WEF]/.*(?:outofmemoryerror|out of memory|oom.kill)`)},
	{"lmkd", regexp.MustCompile(`(?im)^[IWEF]/(?:lmkd|lowmemorykiller)[ (].*(?:kill|pressure|oom)`)},
	{"watchdog", regexp.MustCompile(`(?im)^[WEF]/(?:watchdog[ (]|.*watchdog.*(?:blocked|kill|timeout))`)},
	{"binder", regexp.MustCompile(`(?im)^[WEF]/.*(?:deadobjectexception|dead_object|binder.*(?:broken pipe|has died|failed))`)},
}

var anrRecoveryPID = regexp.MustCompile(`system_server_pid=([1-9][0-9]{0,9})(?: |$)`)

func (trial *anrUnicodeTrial) frameworkRecovery(parent context.Context) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	attempts, changes, failures := 0, 0, 0
	previous, result, window := trial.lastPID, "not_observed", "complete"
	for attempts < 6 && ctx.Err() == nil {
		if !trial.target(ctx) {
			window, result = "transport_unavailable", "unavailable"
			break
		}
		attempts++
		phase := fmt.Sprintf("recovery-%02d", attempts)
		type pmResult struct {
			out  string
			exit int
		}
		pmDone := make(chan pmResult, 1)
		go func() {
			out, _, status := trial.captureProbe(ctx, "framework-"+phase+"-pm.stdout.log", "framework-"+phase+"-pm.stderr.log", "shell", "pm", "path", "android")
			pmDone <- pmResult{out, status}
		}()
		summary := trial.framework(ctx, phase, "sample")
		_ = trial.write("framework-"+phase+"-summary.stdout.log", summary+"\n")
		_ = trial.write("framework-"+phase+"-summary.stderr.log", "")
		pm := <-pmDone
		responded := pm.exit == 0 && anrPMPath.MatchString(pm.out)
		state := "unavailable"
		if responded {
			state = "responded"
		} else {
			failures++
		}
		match := anrRecoveryPID.FindStringSubmatch(summary)
		if match != nil {
			if previous != "" && previous != match[1] {
				changes++
			}
			previous = match[1]
		}
		trial.report("Framework %s PM: status=%s\n", phase, state)
		if match != nil && responded {
			result = "observed"
			break
		}
		if attempts < 6 {
			timer := time.NewTimer(5 * time.Second)
			select {
			case <-ctx.Done():
			case <-timer.C:
			}
			timer.Stop()
		}
	}
	trial.report("Framework recovery: attempts=%d pid_changes=%d pm_failures=%d result=%s observation=single_sample window=%s elapsed_seconds=%d\n",
		attempts, changes, failures, result, window, int(time.Since(start).Seconds()))
}

const anrUnavailable = "unavailable"

func (trial *anrUnicodeTrial) hostStorage(ctx context.Context, phase string) {
	avdHome, avd := os.Getenv("ANDROID_AVD_HOME"), os.Getenv("DROIDCTL_ANR_AVD")
	available := anrUnavailable
	if avdHome != "" {
		out, _, status := trial.command(ctx, 3*time.Second, 4096, "df", "-k", "--output=avail", "--", avdHome)
		if fields := strings.Fields(out); status == 0 && len(fields) == 2 {
			if n, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
				available = strconv.FormatUint(n, 10)
			}
		}
	}
	trial.report("Host storage %s: avd_available_kib=%s\n", phase, available)
	if avdHome == "" || avd == "" {
		return
	}
	qemu, err := exec.LookPath("qemu-img")
	if err != nil && os.Getenv("ANDROID_HOME") != "" {
		qemu = filepath.Join(os.Getenv("ANDROID_HOME"), "emulator", "qemu-img")
	}
	for _, image := range []string{"userdata-qemu.img", "userdata-qemu.img.qcow2"} {
		path := filepath.Join(avdHome, avd+".avd", image)
		size, virtual := anrUnavailable, anrUnavailable
		if info, err := os.Stat(path); err == nil {
			size = strconv.FormatInt(info.Size(), 10)
			if qemu != "" {
				out, _, status := trial.command(ctx, 3*time.Second, 65536, qemu, "info", "-U", "--output=json", path)
				var data struct {
					Virtual *uint64 `json:"virtual-size"`
				}
				if status == 0 && json.Unmarshal([]byte(out), &data) == nil && data.Virtual != nil {
					virtual = strconv.FormatUint(*data.Virtual, 10)
				}
			}
		}
		trial.report("AVD image %s: image=%s file_bytes=%s virtual_bytes=%s\n", phase, image, size, virtual)
	}
}

func (trial *anrUnicodeTrial) guestStorage(parent context.Context, phase string, transport bool) {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	const unavailable = anrUnavailable
	prefix, label := phase, phase
	if phase == "install_failure" {
		prefix, label = "install", "install failure"
	} else if phase == "metadata_failure" {
		prefix, label = "metadata", "metadata failure"
	}
	values := [7]string{unavailable, unavailable, unavailable, unavailable, unavailable, unavailable, unavailable}
	statExit, dfExit, available, dfTotal, source, page := unavailable, unavailable, unavailable, unavailable, unavailable, unavailable
	statState, dfState := "transport_unavailable", "transport_unavailable"
	if transport {
		stat, _, status := trial.captureProbe(ctx, prefix+"-data-stat.stdout.log", prefix+"-data-stat.stderr.log", "shell", "stat -f -c '%a %S %s %b %f %c %d' /data")
		statExit, statState = strconv.Itoa(status), anrProbeStatus(status)
		if status == 0 {
			statState = "parse_failed"
			if parsed, ok := parseANRStat(stat); ok {
				values = parsed
				statState = "parsed"
				available, source = parsed[1], "stat"
			}
		}
		df, _, status := trial.captureProbe(ctx, prefix+"-data-df.stdout.log", prefix+"-data-df.stderr.log", "shell", "df", "-k", "/data")
		dfExit, dfState = strconv.Itoa(status), anrProbeStatus(status)
		if status == 0 {
			dfState = "parse_failed"
			if total, free, ok := parseANRDF(df); ok {
				dfTotal, available, source, dfState = total, free, "df", "parsed"
			}
		}
		if strings.HasSuffix(phase, "_failure") {
			if out, status := trial.probe(ctx, phase+"-page-size", "shell", "getconf", "PAGE_SIZE"); status == 0 && anrUnsigned(out) {
				page = out
			}
		}
	}
	trial.report("Storage %s: stat_exit=%s stat_state=%s total_kib=%s available_kib=%s free_kib=%s free_inodes=%s block_bytes=%s transfer_bytes=%s total_inodes=%s df_total_kib=%s\n", phase, statExit, statState, values[0], values[1], values[2], values[3], values[4], values[5], values[6], dfTotal)
	trial.report("Guest after %s: data_df_exit=%s data_df_state=%s data_available_kib=%s data_source=%s page_size=%s\n", label, dfExit, dfState, available, source, page)
}

func parseANRStat(raw string) ([7]string, bool) {
	var result [7]string
	line := strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")
	fields := strings.Fields(line)
	if strings.ContainsAny(line, "\r\n") || len(fields) != 7 {
		return result, false
	}
	const max = 9007199254740991
	var n [7]uint64
	for i, field := range fields {
		value, err := strconv.ParseUint(field, 10, 64)
		if !anrUnsigned(field) || err != nil || value > max {
			return result, false
		}
		n[i] = value
	}
	available, units, block, total, free, inodes, freeInodes := n[0], n[1], n[2], n[3], n[4], n[5], n[6]
	if units == 0 || block == 0 || total == 0 || available > free || free > total || freeInodes > inodes || total > max/units {
		return result, false
	}
	for i, v := range []uint64{total * units / 1024, available * units / 1024, free * units / 1024, freeInodes, units, block, inodes} {
		result[i] = strconv.FormatUint(v, 10)
	}
	return result, true
}

func parseANRDF(raw string) (string, string, bool) {
	header, rows, ok := strings.Cut(raw, "\n")
	if !ok || !strings.Contains(header, "Available") {
		return "", "", false
	}
	var total, available string
	for _, row := range strings.Split(rows, "\n") {
		f := strings.Fields(row)
		n := len(f)
		if n < 5 || f[n-1] != "/data" || !anrUnsigned(f[n-5]) || !anrUnsigned(f[n-3]) || !strings.HasSuffix(f[n-2], "%") || !anrUnsigned(strings.TrimSuffix(f[n-2], "%")) {
			continue
		}
		if total != "" {
			return "", "", false
		}
		total, available = f[n-5], f[n-3]
	}
	return total, available, total != ""
}

func anrUnsigned(val string) bool {
	return val != "" && strings.IndexFunc(val, func(r rune) bool { return r < '0' || r > '9' }) == -1
}
