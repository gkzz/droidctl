package researchanr

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureFrameworkSample(t *testing.T) {
	evidence := t.TempDir()
	probe := func(_ context.Context, id uint64, args []string) ProbeResult {
		if id != 8 || len(args) != 2 || args[0] != "shell" || !strings.Contains(args[1], "MEMINFO_BEGIN") {
			t.Fatalf("probe = transport %d, args %q", id, args)
		}
		return ProbeResult{Status: "ok", Stdout: "PID=42\nMEMINFO_BEGIN\nMemTotal: 4000 kB\nMemAvailable: 3000 kB\nMemFree: 2000 kB\nSwapTotal: 1000 kB\nSwapFree: 900 kB\nMEMINFO_END\nPSI_BEGIN\nsome avg10=1.5 avg60=2 avg300=3 total=500\nfull avg10=0 avg60=0 avg300=0 total=0\nPSI_END\nZYGOTE=running\nSERVICEMANAGER=running\n"}
	}
	output, err := CaptureFramework(context.Background(), evidence, 8, "boot-ready", "sample", probe)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Memory boot-ready: MemTotal_kib=4000 MemAvailable_kib=3000 MemFree_kib=2000 SwapTotal_kib=1000 SwapFree_kib=900 psi_some_avg10=1.5 psi_some_avg60=2 psi_some_avg300=3 psi_some_total_us=500 psi_full_avg10=0 psi_full_avg60=0 psi_full_avg300=0 psi_full_total_us=0",
		"Framework boot-ready: system_server_pid=42 zygote=running servicemanager=running",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output does not contain %q\n%s", want, output)
		}
	}
	if _, err := os.Stat(filepath.Join(evidence, "framework-boot-ready-guest.stdout.log")); err != nil {
		t.Fatalf("raw guest output was not retained: %v", err)
	}
}

func TestCaptureFrameworkRestartEvidence(t *testing.T) {
	evidence := t.TempDir()
	probe := func(_ context.Context, _ uint64, args []string) ProbeResult {
		command := strings.Join(args[1:], " ")
		switch {
		case strings.Contains(command, "MEMINFO_BEGIN"):
			return ProbeResult{Status: "ok", Stdout: "PID=42\nMEMINFO_BEGIN\nMEMINFO_END\nPSI_BEGIN\nPSI_END\nZYGOTE=running\nSERVICEMANAGER=running\n"}
		case strings.HasPrefix(command, "dmesg"):
			return ProbeResult{Status: "ok", Stdout: "oom_kill: task=system_server,pid=42\n"}
		case strings.HasPrefix(command, "service check activity"):
			return ProbeResult{Status: "ok", Stdout: "Service activity: found\n"}
		case strings.HasPrefix(command, "service check package"):
			return ProbeResult{Status: "ok", Stdout: "Service package: not found\n"}
		case strings.HasPrefix(command, "service check window"):
			return ProbeResult{Status: "command_failed"}
		case strings.HasPrefix(command, "logcat -b "):
			if strings.Contains(command, " -t 500 ") {
				return ProbeResult{Status: "ok", Stdout: "W Watchdog: blocked\n"}
			}
		}
		t.Fatalf("unexpected probe command %q", command)
		return ProbeResult{}
	}
	output, err := CaptureFramework(context.Background(), evidence, 9, "pid-change", "restart", probe)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"kernel_log_source=dmesg kernel_oom=present system_server_oom_kill=present",
		"activity=found package=not_found window=unavailable",
		"watchdog=present",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output does not contain %q\n%s", want, output)
		}
	}
}

func TestCaptureFrameworkRejectsInvalidArguments(t *testing.T) {
	probe := func(context.Context, uint64, []string) ProbeResult { return ProbeResult{} }
	for _, tc := range []struct {
		evidence, phase, mode string
		transport             uint64
	}{
		{"missing", "phase", "sample", 1},
		{t.TempDir(), "../phase", "sample", 1},
		{t.TempDir(), "phase", "other", 1},
		{t.TempDir(), "phase", "sample", 0},
	} {
		if _, err := CaptureFramework(context.Background(), tc.evidence, tc.transport, tc.phase, tc.mode, probe); err == nil {
			t.Errorf("accepted evidence=%q phase=%q mode=%q transport=%d", tc.evidence, tc.phase, tc.mode, tc.transport)
		}
	}
}

func TestCaptureFrameworkReportsWriteFailureAndKeepsSummary(t *testing.T) {
	for _, suffix := range []string{"guest.stdout", "guest.stderr", "service-package.stdout", "logcat-markers.all"} {
		t.Run(suffix, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "framework-test-"+suffix+".log"), 0700); err != nil {
				t.Fatal(err)
			}
			out, err := CaptureFramework(t.Context(), dir, 1, "test", "restart", func(context.Context, uint64, []string) ProbeResult {
				return ProbeResult{Status: "ok", Stdout: "PID=42\n", Stderr: "private"}
			})
			if err == nil || !strings.Contains(out, "system_server_pid=42") || !strings.Contains(out, "Framework restart test:") || strings.Contains(out, "private") || strings.Contains(out, dir) {
				t.Fatalf("capture error = %v, summary = %q", err, out)
			}
		})
	}
}
