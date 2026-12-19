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
	bootLogRow   = regexp.MustCompile(`^([0-9-]{10} [0-9:.]{12})\s+\d+\s+\d+\s+[VDIWEF]\s+(\w+)\s*:\s*(.*)$`)
	shaderTiming = regexp.MustCompile(`^Shader cache generated [0-9]+ shaders in ([0-9]{1,9}) ms\b`)
	bootTiming   = regexp.MustCompile(`^Boot is finished \(([0-9]{1,9}) ms\)`)
	uiEvent      = regexp.MustCompile(`^\[\d+,\d+,com\.android\.systemui,-?\d+,(.*)\]$`)
	uiANR        = regexp.MustCompile(`^ANR in com\.android\.systemui(\s|$)`)
)

// Each capture describes one transport interval. A retained marker does not
// establish continuous coverage or explain a later test failure.
func renderEvidence(phase string, partial bool, path string) string {
	source := "unavailable"
	shader, boot, anr := "unknown", "unknown", "unknown"
	shaderTime, bootTime, reason := "unknown", "unknown", "unknown"
	activityANR := "unknown"
	file, err := os.Open(path)
	if err == nil {
		defer func() { _ = file.Close() }()
		scanner := bufio.NewScanner(io.LimitReader(file, anrEventCaptureLimit))
		for scanner.Scan() {
			source = "observed"
			row := bootLogRow.FindStringSubmatch(scanner.Text())
			if row == nil {
				continue
			}
			ts, err := time.Parse("2006-01-02 15:04:05.000", row[1])
			if err != nil {
				continue
			}
			stamp := ts.Format("2006-01-02T15:04:05.000Z")
			switch row[2] {
			case "RenderEngine":
				if m := shaderTiming.FindStringSubmatch(row[3]); m != nil && shader == "unknown" {
					shader, shaderTime = m[1], stamp
				}
			case "SurfaceFlinger":
				if m := bootTiming.FindStringSubmatch(row[3]); m != nil && boot == "unknown" {
					boot, bootTime = m[1], stamp
				}
			case "am_anr":
				if m := uiEvent.FindStringSubmatch(row[3]); m != nil && anr == "unknown" {
					anr = stamp
					switch {
					case strings.Contains(m[1], "failed to complete startup"):
						reason = "startup_timeout"
					case strings.Contains(m[1], "Input dispatching timed out"):
						reason = "input_timeout"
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
	if anr == "unknown" {
		anr = activityANR
	}
	return fmt.Sprintf("Boot graphics: phase=%s source=%s shader_ms=%s shader_utc=%s sf_boot_ms=%s sf_boot_utc=%s system_ui_anr_utc=%s reason=%s", phase, source, shader, shaderTime, boot, bootTime, anr, reason)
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
