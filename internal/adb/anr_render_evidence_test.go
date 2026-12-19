package adb

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

var (
	bootLogRow   = regexp.MustCompile(`^([0-9-]{10} [0-9:.]{12})(?:\s+\+0000)?\s+\d+\s+\d+\s+[VDIWEF]\s+(\w+)\s*:\s*(.*)$`)
	shaderTiming = regexp.MustCompile(`^Shader cache generated [0-9]+ shaders in ([0-9]{1,9}) ms\b`)
	bootTiming   = regexp.MustCompile(`^Boot is finished \(([0-9]{1,9}) ms\)`)
	uiEvent      = regexp.MustCompile(`^\[\d+,\d+,com\.android\.systemui,-?\d+,(.*)\]$`)
	uiANR        = regexp.MustCompile(`^ANR in com\.android\.systemui(\s|$)`)
)

type bootTimingStats struct {
	candidates, matches int
	ms, utc             string
}

func (s *bootTimingStats) record(pattern *regexp.Regexp, message, stamp string) {
	match := pattern.FindStringSubmatch(message)
	if match == nil {
		return
	}
	s.matches++
	if s.matches == 1 {
		s.ms, s.utc = match[1], stamp
	}
}

func (s bootTimingStats) summary(name string) string {
	return fmt.Sprintf("%s_ms=%s %s_utc=%s %s_candidates=%d %s_matches=%d", name, s.ms, name, s.utc, name, s.candidates, name, s.matches)
}

// Each capture describes one transport interval. A retained marker does not
// establish continuous coverage or explain a later test failure.
func renderEvidence(phase string, partial bool, path string) string {
	anrSource, reasonStatus := "unknown", "no_event"
	source := "unavailable"
	var rows, parsed int
	shader := bootTimingStats{ms: "unknown", utc: "unknown"}
	boot := shader
	anr, reason := "unknown", "unknown"
	activityANR := "unknown"
	file, err := os.Open(path)
	if err == nil {
		defer func() { _ = file.Close() }()
		scanner := bufio.NewScanner(io.LimitReader(file, anrEventCaptureLimit))
		for scanner.Scan() {
			source = "observed"
			rows++
			line := scanner.Text()
			// Count retained marker text before checking the timestamp, tag or duration.
			lower := strings.ToLower(line)
			if strings.Contains(lower, "shader cache generated") {
				shader.candidates++
			}
			if strings.Contains(lower, "boot is finished") {
				boot.candidates++
			}
			row := bootLogRow.FindStringSubmatch(line)
			if row == nil {
				continue
			}
			ts, err := time.Parse("2006-01-02 15:04:05.000", row[1])
			if err != nil {
				continue
			}
			parsed++
			stamp := ts.Format("2006-01-02T15:04:05.000Z")
			switch row[2] {
			case "RenderEngine":
				shader.record(shaderTiming, row[3], stamp)
			case "SurfaceFlinger":
				boot.record(bootTiming, row[3], stamp)
			case "am_anr":
				if m := uiEvent.FindStringSubmatch(row[3]); m != nil && anr == "unknown" {
					anr = stamp
					anrSource, reasonStatus = "am_anr", "classified"
					switch {
					case strings.Contains(m[1], "failed to complete startup"):
						reason = "startup_timeout"
					case strings.Contains(m[1], "Input dispatching timed out"):
						reason = "input_timeout"
					case strings.HasPrefix(m[1], "Broadcast of Intent"):
						reason = "broadcast"
					case strings.TrimSpace(m[1]) == "":
						reasonStatus = "empty"
					default:
						reasonStatus = "unrecognized"
					}
				}
			case "ActivityManager":
				if uiANR.MatchString(row[3]) && activityANR == "unknown" {
					activityANR = stamp
				}
			}
		}
		if source == "observed" && (partial || scanner.Err() != nil) {
			source = "partial"
		}
	}
	if anr == "unknown" && activityANR != "unknown" {
		anrSource = "activity_manager"
		anr = activityANR
	}
	return fmt.Sprintf("Boot graphics: phase=%s source=%s rows=%d parsed=%d %s %s system_ui_anr_utc=%s reason=%s anr_source=%s reason_status=%s",
		phase, source, rows, parsed, shader.summary("shader"), boot.summary("sf_boot"), anr, reason, anrSource, reasonStatus)
}

func systemUIStack(ctx context.Context, id uint64, dir string) string {
	result := recordTrialDropBox(ctx, id, dir, "system-ui", "system_app_anr")
	marker := "unknown"
	if result.status == "captured" {
		if data, err := os.ReadFile(result.filename); err == nil && hasGPUStartupStack(string(data)) {
			marker = "present"
		}
	}
	return "System app ANR DropBox: status=" + result.status + " gpu_priority_on_create=" + marker + " boot=unknown"
}

// DropBox may include older boots and several unrelated process dumps.
func hasGPUStartupStack(report string) bool {
	systemUI, mainThread, gpu := false, false, false
	for line := range strings.SplitSeq(report, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "===="), strings.HasPrefix(line, "-----"):
			systemUI, mainThread, gpu = false, false, false
		case strings.HasPrefix(line, "Process:"), strings.HasPrefix(line, "Cmd line:"):
			systemUI = line == "Process: com.android.systemui" || line == "Cmd line: com.android.systemui"
			mainThread, gpu = false, false
		case strings.HasPrefix(line, `"`):
			mainThread = systemUI && strings.HasPrefix(line, `"main" `)
			gpu = false
		case mainThread && strings.HasPrefix(line, "at android.view.SurfaceControl.getGPUContextPriority("):
			gpu = true
		case mainThread && gpu && strings.HasPrefix(line, "at com.android.systemui.SystemUIApplication.onCreate("):
			return true
		}
	}
	return false
}
