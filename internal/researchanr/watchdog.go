package researchanr

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

const (
	maxWatchdogFiles = 16
	maxWatchdogBytes = 8 << 20
)

var (
	watchdogPhasePattern     = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	preWatchdogPattern       = regexp.MustCompile(`waited_until_pre_watchdog|watchdog-type:\s*pre_watchdog|^[0-9-]+ [0-9:]+ system_server_pre_watchdog(?:\s|$)`)
	fullWatchdogPattern      = regexp.MustCompile(`watchdog killing system process|watchdog-type:\s*watchdog(?:\s|$)|^[0-9-]+ [0-9:]+ system_server_watchdog(?:\s|$)`)
	killingWatchdogPattern   = regexp.MustCompile(`watchdog killing system process`)
	serverDeathPattern       = regexp.MustCompile(`system server process [0-9]+ has died|system_server[^[:alnum:]].{0,60}(died|has died|death)`)
	procDiedPattern          = regexp.MustCompile(`am_proc_died\s*:\s*\[[0-9]+,([1-9][0-9]{0,9}),system_server([,\]])`)
	logServerDeathPattern    = regexp.MustCompile(`system server process ([1-9][0-9]{0,9}) has died`)
	zygoteRestartPattern     = regexp.MustCompile(`restart(ing|ed)?\s+(service\s+)?["']?zygote|zygote[^[:alnum:]].{0,60}restart(ing|ed)?`)
	fatalJavaPattern         = regexp.MustCompile(`system_server_crash|fatal exception in system process|fatal exception[^[:alnum:]].{0,60}system_server`)
	fatalNativePattern       = regexp.MustCompile(`system_server_native_crash|fatal signal [0-9]+.*system_server|system_server.*fatal signal [0-9]+`)
	datePattern              = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	timePattern              = regexp.MustCompile(`^[0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{3,9}$`)
	nativeSystemServerHeader = regexp.MustCompile(`>>> system_server <<<$`)
	nativeSignalPattern      = regexp.MustCompile(`:\s+signal [0-9]+ \(sig`)
)

type watchdogEvidence struct {
	watchdog, pre, full, killing bool
	hasContent                   bool
	handler, monitor             bool
	handlerCategories            map[string]bool
	monitorCategories            map[string]bool
	monitorServices              map[string]bool
	procDied, appCrash, appANR   bool
	eventServerDeath             bool
	eventServerPID, eventTime    string
	logServerPID, logTime        string
	serverDeath, zygoteRestart   bool
	fatalJava, fatalNative       bool
	nativeHeaderLine             int
	nativePID                    string
}

// ClassifyWatchdog returns a privacy-safe summary of Watchdog and system_server
// evidence. It reads no more than 16 files and 8 MiB from each readable file.
func ClassifyWatchdog(phase string, paths ...string) string {
	return ClassifyWatchdogCapture(phase, false, paths...)
}

// ClassifyWatchdogCapture also accounts for data lost before reading the files.
func ClassifyWatchdogCapture(phase string, partial bool, paths ...string) string {
	if !watchdogPhasePattern.MatchString(phase) {
		return ""
	}
	var evidence watchdogEvidence
	files := 0
	for _, path := range paths {
		if files >= maxWatchdogFiles {
			partial = true
			break
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			partial = true
			continue
		}
		file, err := os.Open(path)
		if err != nil {
			partial = true
			continue
		}
		info, err = file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			partial = true
			_ = file.Close()
			continue
		}
		files++
		complete := readWatchdogEvidence(file, &evidence)
		if !complete || info.Size() > maxWatchdogBytes {
			partial = true
		}
		if err := file.Close(); err != nil {
			partial = true
		}
	}
	if files == 0 || !evidence.hasContent {
		return unavailableWatchdogSummary(phase)
	}
	source := "observed"
	if partial {
		source = "partial"
	}
	return evidence.summary(phase, source)
}

func readWatchdogEvidence(input io.Reader, evidence *watchdogEvidence) bool {
	reader := bufio.NewReader(io.LimitReader(input, maxWatchdogBytes))
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), maxWatchdogBytes+1)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := scanner.Text()
		lower := strings.ToLower(line)
		fields := strings.Fields(line)
		if len(fields) > 0 {
			evidence.hasContent = true
		} else {
			evidence.nativeHeaderLine = 0
		}
		if strings.Contains(lower, "watchdog") {
			evidence.watchdog = true
		}
		if preWatchdogPattern.MatchString(lower) {
			evidence.pre = true
		}
		if fullWatchdogPattern.MatchString(lower) {
			evidence.full = true
		}
		if killingWatchdogPattern.MatchString(lower) {
			evidence.killing = true
		}
		classifyBlockedThreads(lower, evidence)
		if serverDeathPattern.MatchString(lower) {
			evidence.serverDeath = true
		}
		if strings.Contains(lower, "am_proc_died") {
			evidence.procDied = true
		}
		if strings.Contains(lower, "am_crash") {
			evidence.appCrash = true
		}
		if strings.Contains(lower, "am_anr") {
			evidence.appANR = true
		}
		updateEventEvidence(line, lower, fields, lineNumber, evidence)
		if zygoteRestartPattern.MatchString(lower) {
			evidence.zygoteRestart = true
		}
		if fatalJavaPattern.MatchString(lower) {
			evidence.fatalJava = true
		}
		if fatalNativePattern.MatchString(lower) {
			evidence.fatalNative = true
		}
		updateNativeCrash(line, fields, lineNumber, evidence)
	}
	return scanner.Err() == nil
}

func classifyBlockedThreads(line string, evidence *watchdogEvidence) {
	if strings.Contains(line, "blocked in handler") {
		evidence.handler = true
		for _, category := range []struct{ expression, name string }{
			{`on main thread\s*\(main\)`, "main_thread"},
			{`on foreground thread`, "foreground_thread"},
			{`on ui thread`, "ui_thread"},
			{`on i/o thread`, "io_thread"},
			{`on display thread`, "display_thread"},
			{`on animation thread`, "animation_thread"},
			{`on surface animation thread`, "surface_animation_thread"},
			{`on monitor thread`, "monitor_thread"},
		} {
			if watchdogMatched(category.expression, line) {
				add(evidence.handlerCategories, category.name, &evidence.handlerCategories)
			}
		}
	}
	if !strings.Contains(line, "blocked in monitor") {
		return
	}
	evidence.monitor = true
	for _, category := range []struct{ expression, name string }{
		{`\(monitor thread\)`, "monitor_thread"},
		{`\((foreground thread|android[.]fg)\)`, "foreground_thread"},
		{`\(main\)`, "main_thread"},
		{`\(ui thread\)`, "ui_thread"},
		{`\(i/o thread\)`, "io_thread"},
		{`\((display thread|android[.]display)\)`, "display_thread"},
		{`\(animation thread\)`, "animation_thread"},
		{`\(surface animation thread\)`, "surface_animation_thread"},
	} {
		if watchdogMatched(category.expression, line) {
			add(evidence.monitorCategories, category.name, &evidence.monitorCategories)
		}
	}
	for _, service := range []struct{ expression, name string }{
		{`activitymanagerservice`, "activity_manager"},
		{`packagemanagerservice`, "package_manager"},
		{`powermanagerservice`, "power_manager"},
		{`windowmanagerservice`, "window_manager"},
		{`inputmanagerservice`, "input_manager"},
		{`batterystatsservice`, "battery_stats"},
		{`displaymanagerservice`, "display_manager"},
		{`storagemanagerservice`, "storage_manager"},
		{`binderthreadmonitor`, "binder_thread_monitor"},
	} {
		if watchdogMatched(service.expression, line) {
			add(evidence.monitorServices, service.name, &evidence.monitorServices)
		}
	}
}

func updateEventEvidence(_ string, lower string, fields []string, _ int, evidence *watchdogEvidence) {
	if match := procDiedPattern.FindStringSubmatch(lower); match != nil {
		evidence.eventServerDeath = true
		if len(fields) > 1 && datePattern.MatchString(fields[0]) && timePattern.MatchString(fields[1]) {
			timestamp := fields[0] + "T" + fields[1] + "Z"
			if evidence.eventServerPID == "" || timestamp >= evidence.eventTime {
				evidence.eventServerPID, evidence.eventTime = match[1], timestamp
			}
		}
	}
	if match := logServerDeathPattern.FindStringSubmatch(lower); match != nil {
		if evidence.logServerPID == "" {
			evidence.logServerPID = match[1]
		}
		if len(fields) > 1 && datePattern.MatchString(fields[0]) && timePattern.MatchString(fields[1]) {
			timestamp := fields[0] + "T" + fields[1] + "Z"
			if evidence.logServerPID == "" || timestamp >= evidence.logTime {
				evidence.logServerPID, evidence.logTime = match[1], timestamp
			}
		}
	}
}

func updateNativeCrash(line string, fields []string, lineNumber int, evidence *watchdogEvidence) {
	if len(fields) >= 6 && fields[4] == "F" && fields[5] == "DEBUG" {
		if nativeSystemServerHeader.MatchString(strings.ToLower(line)) {
			evidence.nativeHeaderLine = lineNumber
			if len(fields) >= 4 {
				evidence.nativePID = fields[2]
			}
		}
		if evidence.nativeHeaderLine != 0 && lineNumber-evidence.nativeHeaderLine <= 8 && len(fields) >= 3 && fields[2] == evidence.nativePID && nativeSignalPattern.MatchString(strings.ToLower(line)) {
			evidence.fatalNative = true
		}
	}
}

func (e watchdogEvidence) summary(phase, source string) string {
	return fmt.Sprintf("Watchdog evidence: phase=%s source=%s watchdog=%s pre_timeout=%s full_timeout=%s killing_system_process=%s blocked_handler=%s blocked_monitor=%s handler_category=%s monitor_category=%s monitor_service=%s am_proc_died=%s am_crash=%s am_anr=%s event_system_server_death=%s event_system_server_pid=%s event_system_server_time_utc=%s log_system_server_pid=%s log_system_server_time_utc=%s system_server_death=%s zygote_restart=%s fatal_java=%s fatal_native=%s causation=unconfirmed",
		phase, source, present(e.watchdog), present(e.pre), present(e.full), present(e.killing),
		present(e.handler), present(e.monitor), category(e.handler, e.handlerCategories),
		category(e.monitor, e.monitorCategories), component(e.monitor, e.monitorServices),
		present(e.procDied), present(e.appCrash), present(e.appANR), present(e.eventServerDeath),
		available(e.eventServerPID), available(e.eventTime), available(e.logServerPID), available(e.logTime),
		present(e.serverDeath), present(e.zygoteRestart), present(e.fatalJava), present(e.fatalNative))
}

func unavailableWatchdogSummary(phase string) string {
	return "Watchdog evidence: phase=" + phase + " source=unavailable watchdog=unavailable pre_timeout=unavailable full_timeout=unavailable killing_system_process=unavailable blocked_handler=unavailable blocked_monitor=unavailable handler_category=unavailable monitor_category=unavailable monitor_service=unavailable am_proc_died=unavailable am_crash=unavailable am_anr=unavailable event_system_server_death=unavailable event_system_server_pid=unavailable event_system_server_time_utc=unavailable log_system_server_pid=unavailable log_system_server_time_utc=unavailable system_server_death=unavailable zygote_restart=unavailable fatal_java=unavailable fatal_native=unavailable causation=unconfirmed"
}

func category(observed bool, categories map[string]bool) string {
	if !observed {
		return "unobserved"
	}
	for _, candidate := range []string{"main_thread", "foreground_thread", "ui_thread", "io_thread", "display_thread", "animation_thread", "surface_animation_thread", "monitor_thread"} {
		if categories[candidate] {
			return candidate
		}
	}
	if len(categories) > 0 {
		return "unknown"
	}
	return "unknown"
}

func component(observed bool, services map[string]bool) string {
	if !observed {
		return "unobserved"
	}
	for _, candidate := range []string{"activity_manager", "package_manager", "power_manager", "window_manager", "input_manager", "battery_stats", "display_manager", "storage_manager", "binder_thread_monitor"} {
		if services[candidate] {
			return candidate
		}
	}
	return "unknown"
}

func present(value bool) string {
	if value {
		return "present"
	}
	return "unobserved"
}

func available(value string) string {
	if value == "" {
		return "unavailable"
	}
	return value
}

func add(values map[string]bool, value string, target *map[string]bool) {
	if values == nil {
		*target = make(map[string]bool)
		values = *target
	}
	values[value] = true
}

func watchdogMatched(pattern, value string) bool {
	return regexp.MustCompile(pattern).MatchString(value)
}
