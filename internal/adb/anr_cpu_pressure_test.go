package adb

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type anrCPUPressureResult struct {
	status string
	value  string
}

func classifyANRCPUPressure(exit int, stderr, stdout string) anrCPUPressureResult {
	if exit == 124 {
		return anrCPUPressureResult{status: "timeout"}
	}
	if exit != 0 {
		stderr = strings.ToLower(stderr)
		switch {
		case strings.Contains(stderr, "permission denied"):
			return anrCPUPressureResult{status: "permission_denied"}
		case strings.Contains(stderr, "no such file or directory"):
			return anrCPUPressureResult{status: "missing"}
		default:
			return anrCPUPressureResult{status: "command_failed"}
		}
	}
	value, ok := anrCPUPressureAvg10(stdout)
	if !ok {
		return anrCPUPressureResult{status: "invalid_format"}
	}
	return anrCPUPressureResult{status: "success", value: value}
}

func (result anrCPUPressureResult) logLine() string {
	line := "CPU pressure before_install: status=" + result.status
	if result.status == "success" {
		line += " some_avg10=" + result.value
	}
	return line
}

var cpuAverage = regexp.MustCompile(`^[0-9]{1,3}([.][0-9]{1,2})?$`)

func anrCPUPressureAvg10(raw string) (string, bool) {
	var value string
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "some" {
			continue
		}
		if value != "" {
			return "", false
		}
		for _, field := range fields[1:] {
			key, candidate, ok := strings.Cut(field, "=")
			if !ok || key != "avg10" {
				continue
			}
			if value != "" || !cpuAverage.MatchString(candidate) {
				return "", false
			}
			parsed, err := strconv.ParseFloat(candidate, 64)
			if err != nil || parsed > 100 {
				return "", false
			}
			value = strconv.FormatFloat(parsed, 'f', 2, 64)
		}
	}
	return value, value != ""
}

func TestANRCPUPressureAvg10(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
		ok                bool
	}{
		{"valid", "some avg10=12.34 avg60=3.21 avg300=0.00 total=42\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n", "12.34", true},
		{"zero", "some avg10=0.00 avg60=0.00 avg300=0.00 total=0\n", "0.00", true},
		{"hundred", "some avg10=100.00 avg60=100.00 avg300=100.00 total=1\n", "100.00", true},
		{"above range", "some avg10=100.01 avg60=0 avg300=0 total=1", "", false},
		{"negative", "some avg10=-0.01 avg60=0 avg300=0 total=1", "", false},
		{"exponent", "some avg10=1e1", "", false},
		{"nan", "some avg10=NaN avg60=0 avg300=0 total=1", "", false},
		{"missing some", "full avg10=1.00 avg60=0 avg300=0 total=1", "", false},
		{"duplicate some", "some avg10=1 avg60=0 avg300=0 total=1\nsome avg10=2 avg60=0 avg300=0 total=2", "", false},
		{"malformed", "some avg10=bad avg60=0 avg300=0 total=1", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := anrCPUPressureAvg10(tc.input)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("anrCPUPressureAvg10() = %q, %v, want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestANRCPUPressureResult(t *testing.T) {
	for _, tc := range []struct {
		name, stderr, stdout  string
		exit                  int
		wantStatus, wantValue string
	}{
		{"success", "", "some avg10=12.34 avg60=0.00 avg300=0.00 total=0", 0, "success", "12.34"},
		{"permission denied", "cat: /proc/pressure/cpu: Permission denied", "", 1, "permission_denied", ""},
		{"missing", "cat: /proc/pressure/cpu: No such file or directory", "", 1, "missing", ""},
		{"timeout", "", "", 124, "timeout", ""},
		{"command failed", "cat: failed", "", 1, "command_failed", ""},
		{"invalid format", "", "some avg10=nope", 0, "invalid_format", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyANRCPUPressure(tc.exit, tc.stderr, tc.stdout)
			if got.status != tc.wantStatus || got.value != tc.wantValue {
				t.Fatalf("got status=%q value=%q, want %q %q", got.status, got.value, tc.wantStatus, tc.wantValue)
			}
			line := got.logLine()
			if !strings.Contains(line, "status="+tc.wantStatus) || strings.Contains(line, "some_avg10=") != (tc.wantValue != "") {
				t.Errorf("unexpected CPU pressure log: %q", line)
			}
			if tc.stderr != "" && strings.Contains(line, tc.stderr) {
				t.Fatal("leaked stderr")
			}
			trial := anrUnicodeTrial{evidence: t.TempDir(), cpuPressure: got}
			if err := trial.writeSummary("completed", ""); err != nil {
				t.Fatal(err)
			}
			body, err := os.ReadFile(filepath.Join(trial.evidence, "trial-summary.md"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), line) {
				t.Fatal("missing CPU pressure result in job summary")
			}
			if strings.Contains(string(body), "nope") || strings.Contains(string(body), "avg60=") {
				t.Fatal("leaked raw PSI")
			}
		})
	}
}
