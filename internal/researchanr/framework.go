package researchanr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ProbeResult contains bounded output from one ADB probe.
type ProbeResult struct {
	Status string
	Stdout string
	Stderr string
}

// Probe runs one shell command on the selected ADB transport.
type Probe func(context.Context, uint64, []string) ProbeResult

var frameworkPhasePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// CaptureFramework records bounded guest state and returns a privacy-safe summary.
func CaptureFramework(ctx context.Context, evidence string, transport uint64, phase, mode string, probe Probe) (string, error) {
	if mode != "sample" && mode != "restart" {
		return "", fmt.Errorf("invalid framework evidence mode")
	}
	if evidence == "" || transport == 0 || !frameworkPhasePattern.MatchString(phase) || probe == nil {
		return "", fmt.Errorf("invalid framework evidence arguments")
	}
	info, err := os.Stat(evidence)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("invalid framework evidence directory")
	}
	var output strings.Builder
	base := filepath.Join(evidence, "framework-"+phase)
	guest, saveErr := probeAndSave(ctx, probe, transport, base+"-guest", "printf \"PID=\"; pidof system_server 2>/dev/null || true; printf \"\\nMEMINFO_BEGIN\\n\"; cat /proc/meminfo || true; printf \"\\nMEMINFO_END\\nPSI_BEGIN\\n\"; cat /proc/pressure/memory || true; printf \"\\nPSI_END\\nZYGOTE=\"; getprop init.svc.zygote || true; printf \"\\nSERVICEMANAGER=\"; getprop init.svc.servicemanager || true; printf \"\\n\"")
	values := parseGuest(guest.Stdout)
	if guest.Status != "ok" {
		values = guestValues{}
	}
	if _, err := fmt.Fprintf(&output, "Memory %s: MemTotal_kib=%s MemAvailable_kib=%s MemFree_kib=%s SwapTotal_kib=%s SwapFree_kib=%s psi_some_avg10=%s psi_some_avg60=%s psi_some_avg300=%s psi_some_total_us=%s psi_full_avg10=%s psi_full_avg60=%s psi_full_avg300=%s psi_full_total_us=%s\n",
		phase, valueOrUnavailable(values.memory["MemTotal"]), valueOrUnavailable(values.memory["MemAvailable"]),
		valueOrUnavailable(values.memory["MemFree"]), valueOrUnavailable(values.memory["SwapTotal"]),
		valueOrUnavailable(values.memory["SwapFree"]), valueOrUnavailable(values.psi["some_avg10"]),
		valueOrUnavailable(values.psi["some_avg60"]), valueOrUnavailable(values.psi["some_avg300"]),
		valueOrUnavailable(values.psi["some_total"]), valueOrUnavailable(values.psi["full_avg10"]),
		valueOrUnavailable(values.psi["full_avg60"]), valueOrUnavailable(values.psi["full_avg300"]),
		valueOrUnavailable(values.psi["full_total"])); err != nil {
		return output.String(), err
	}
	if _, err := fmt.Fprintf(&output, "Framework %s: system_server_pid=%s zygote=%s servicemanager=%s\n",
		phase, valueOrUnavailable(values.pid), valueOrUnavailable(serviceState(values.zygote)),
		valueOrUnavailable(serviceState(values.servicemanager))); err != nil {
		return output.String(), err
	}
	if mode == "restart" {
		saveErr = errors.Join(saveErr, captureRestart(ctx, &output, probe, transport, base))
	}
	return output.String(), saveErr
}

type guestValues struct {
	memory         map[string]string
	psi            map[string]string
	pid            string
	zygote         string
	servicemanager string
}

func parseGuest(raw string) guestValues {
	parsed := guestValues{memory: make(map[string]string), psi: make(map[string]string)}
	section := ""
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch line {
		case "MEMINFO_BEGIN":
			section = "memory"
			continue
		case "MEMINFO_END":
			section = ""
			continue
		case "PSI_BEGIN":
			section = "psi"
			continue
		case "PSI_END":
			section = ""
			continue
		}
		if strings.HasPrefix(line, "PID=") {
			candidate := strings.TrimPrefix(line, "PID=")
			if regexp.MustCompile(`^[1-9][0-9]{0,9}$`).MatchString(candidate) {
				parsed.pid = candidate
			}
			continue
		}
		if strings.HasPrefix(line, "ZYGOTE=") {
			parsed.zygote = strings.TrimPrefix(line, "ZYGOTE=")
			continue
		}
		if strings.HasPrefix(line, "SERVICEMANAGER=") {
			parsed.servicemanager = strings.TrimPrefix(line, "SERVICEMANAGER=")
			continue
		}
		fields := strings.Fields(line)
		if section == "memory" && len(fields) == 3 && fields[2] == "kB" && memoryKey(fields[0]) && decimalLimit(fields[1], 16) {
			parsed.memory[strings.TrimSuffix(fields[0], ":")] = fields[1]
		}
		if section == "psi" && len(fields) > 1 && (fields[0] == "some" || fields[0] == "full") {
			for _, field := range fields[1:] {
				key, value, ok := strings.Cut(field, "=")
				if !ok || strings.Contains(value, "=") {
					continue
				}
				if key == "total" && decimalLimit(value, 20) {
					parsed.psi[fields[0]+"_total"] = value
				}
				if (key == "avg10" || key == "avg60" || key == "avg300") && psiDecimal(value) {
					parsed.psi[fields[0]+"_"+key] = value
				}
			}
		}
	}
	return parsed
}

func captureRestart(ctx context.Context, output *strings.Builder, probe Probe, transport uint64, base string) error {
	kernel, saveErr := probeAndSave(ctx, probe, transport, base+"-kernel-dmesg", "dmesg | tail -n 500")
	kernelSource := "unavailable"
	if kernel.Status == "ok" && kernel.Stdout != "" && !permissionDenied(kernel.Stdout+kernel.Stderr) {
		kernelSource = "dmesg"
	} else {
		var fallbackErr error
		kernel, fallbackErr = probeAndSave(ctx, probe, transport, base+"-kernel-logcat", "logcat -b kernel -d -t 500 -v brief")
		saveErr = errors.Join(saveErr, fallbackErr)
		if kernel.Status == "ok" {
			kernelSource = "kernel_logcat"
		}
	}
	kernelOOM, systemServerOOMKill := "unavailable", "unavailable"
	if kernelSource != "unavailable" {
		kernelOOM, systemServerOOMKill = "unobserved", "unobserved"
		if frameworkMatched(`(?i)invoked oom[-_]killer|oom[-_]kill:|out of memory: kill(ed)? process`, kernel.Stdout) {
			kernelOOM = "present"
		}
		if frameworkMatched(`(?i)oom[-_]kill:.*[[:space:],]task=system_server([[:space:],]|$)|out of memory: kill(ed)? process [0-9]+ \(system_server\)`, kernel.Stdout) {
			systemServerOOMKill = "present"
		}
	}
	services := make(map[string]string)
	for _, name := range []string{"activity", "package", "window"} {
		result, err := probeAndSave(ctx, probe, transport, base+"-service-"+name, "service check "+name)
		saveErr = errors.Join(saveErr, err)
		status := "unavailable"
		if result.Status == "ok" {
			switch strings.TrimSuffix(result.Stdout, "\n") {
			case "Service " + name + ": found":
				status = "found"
			case "Service " + name + ": not found":
				status = "not_found"
			}
		}
		services[name] = status
	}
	combined := strings.Builder{}
	allLogsAvailable := true
	for _, buffer := range []string{"system", "crash", "events", "main"} {
		result, err := probeAndSave(ctx, probe, transport, base+"-"+buffer+"-markers", "logcat -b "+buffer+" -d -t 500 -v brief")
		saveErr = errors.Join(saveErr, err)
		if result.Status == "ok" {
			combined.WriteString(result.Stdout)
		} else {
			allLogsAvailable = false
		}
	}
	saveErr = errors.Join(saveErr, writeEvidence(base+"-logcat-markers.all", combined.String()))
	markers := parseLogMarkers(combined.String())
	if !allLogsAvailable {
		markers.lmkd = markUnavailableUnlessPresent(markers.lmkd)
		markers.watchdog = markUnavailableUnlessPresent(markers.watchdog)
		markers.zygoteDeath = markUnavailableUnlessPresent(markers.zygoteDeath)
		markers.systemServerDeath = markUnavailableUnlessPresent(markers.systemServerDeath)
	}
	_, err := fmt.Fprintf(output, "Framework restart %s: activity=%s package=%s window=%s kernel_log_source=%s kernel_oom=%s system_server_oom_kill=%s lmkd=%s watchdog=%s zygote_death=%s system_server_death=%s\n",
		strings.TrimPrefix(filepath.Base(base), "framework-"), services["activity"], services["package"], services["window"], kernelSource,
		kernelOOM, systemServerOOMKill, markers.lmkd, markers.watchdog, markers.zygoteDeath, markers.systemServerDeath)
	return errors.Join(saveErr, err)
}

type logMarkers struct{ lmkd, watchdog, zygoteDeath, systemServerDeath string }

func parseLogMarkers(raw string) logMarkers {
	markers := logMarkers{lmkd: "unobserved", watchdog: "unobserved", zygoteDeath: "unobserved", systemServerDeath: "unobserved"}
	for _, line := range strings.Split(raw, "\n") {
		lower := strings.ToLower(line)
		if frameworkMatched(`(^|[^a-z])lmkd([^a-z]|$)|lowmemorykiller`, lower) && frameworkMatched(`kill|pressure|oom`, lower) {
			markers.lmkd = "present"
		}
		if frameworkMatched(`watchdog`, lower) && frameworkMatched(`kill|blocked|timeout|fatal`, lower) {
			markers.watchdog = "present"
		}
		if strings.Contains(line, "FATAL EXCEPTION IN SYSTEM PROCESS") {
			markers.systemServerDeath = "present"
		}
		if (frameworkMatched(`zygote`, lower) || frameworkMatched(`system_server`, lower)) && frameworkMatched(`died|death|killed|crash|restart|fatal`, lower) {
			if frameworkMatched(`zygote`, lower) {
				markers.zygoteDeath = "present"
			}
			if frameworkMatched(`system_server`, lower) {
				markers.systemServerDeath = "present"
			}
		}
	}
	return markers
}

func probeAndSave(ctx context.Context, probe Probe, transport uint64, base, command string) (ProbeResult, error) {
	if ctx.Err() != nil {
		return ProbeResult{Status: "interrupted"}, nil
	}
	result := probe(ctx, transport, []string{"shell", command})
	if result.Status == "unavailable" && result.Stdout == "" && result.Stderr == "" {
		return result, nil
	}
	return result, errors.Join(writeEvidence(base+".stdout", result.Stdout), writeEvidence(base+".stderr", result.Stderr))
}

func writeEvidence(base, contents string) error {
	if err := os.WriteFile(base+".log", []byte(contents), 0600); err != nil {
		return fmt.Errorf("write framework evidence: %w", err)
	}
	return nil
}

func valueOrUnavailable(value string) string {
	if value == "" || !regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`).MatchString(value) {
		return "unavailable"
	}
	return value
}

func serviceState(value string) string {
	switch value {
	case "running", "stopped", "restarting", "restarting2", "disabled":
		return value
	default:
		return "unavailable"
	}
}

func memoryKey(value string) bool {
	switch value {
	case "MemTotal:", "MemAvailable:", "MemFree:", "SwapTotal:", "SwapFree:":
		return true
	default:
		return false
	}
}

func decimalLimit(value string, digits int) bool {
	if value == "" || len(value) > digits {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func psiDecimal(value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) > 2 || !decimalLimit(parts[0], 6) {
		return false
	}
	return len(parts) == 1 || decimalLimit(parts[1], 6)
}

func permissionDenied(value string) bool {
	return frameworkMatched(`(?i)read kernel buffer failed|permission denied|operation not permitted`, value)
}

func frameworkMatched(pattern, value string) bool {
	return regexp.MustCompile(pattern).MatchString(value)
}

func markUnavailableUnlessPresent(value string) string {
	if value == "present" {
		return value
	}
	return "unavailable"
}
