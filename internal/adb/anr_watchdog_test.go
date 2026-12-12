package adb

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestANRWatchdogEvidenceClassification(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "private-logcat.log")
	content := strings.Join([]string{
		"I/Watchdog: WAITED_UNTIL_PRE_WATCHDOG",
		"W/Watchdog: Blocked in handler on main thread (main) for 61s",
		"W/Watchdog: Blocked in monitor com.android.server.am.ActivityManagerService (monitor thread) for 61s",
		"W/Watchdog: *** WATCHDOG KILLING SYSTEM PROCESS: private service name",
		"I/ActivityManager: System server process 2050 has died",
		"W/Zygote: system_server died, restarting",
		"E/AndroidRuntime: FATAL EXCEPTION IN SYSTEM PROCESS: private detail",
		"F/libc: Fatal signal 6 (SIGABRT) in tid 2050 (system_server), pid 2050",
		"W/Other: private identifying payload",
	}, "\n")
	if err := os.WriteFile(log, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("bash", "../../tests/research/anr-watchdog-evidence.sh", "pid-change", log)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("classifier failed: %v\n%s", err, output)
	}
	got := string(output)
	for _, want := range []string{
		"Watchdog evidence: phase=pid-change source=observed watchdog=present",
		"pre_timeout=present full_timeout=present killing_system_process=present",
		"blocked_handler=present blocked_monitor=present handler_category=main_thread monitor_category=monitor_thread",
		"system_server_death=present zygote_restart=present fatal_java=present fatal_native=present causation=unconfirmed",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("classification missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "private") || strings.Contains(got, "2050") {
		t.Errorf("private log content escaped into classification: %q", got)
	}
}

func TestANRWatchdogEvidenceDistinguishesMissingFromUnobserved(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.log")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path, want string
	}{
		{"readable without markers", empty, "source=observed watchdog=unobserved"},
		{"unreadable", filepath.Join(dir, "missing.log"), "source=unavailable watchdog=unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("bash", "../../tests/research/anr-watchdog-evidence.sh", "snapshot", tc.path)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("classifier failed: %v\n%s", err, output)
			}
			if !strings.Contains(string(output), tc.want) {
				t.Errorf("classification = %q, want %q", output, tc.want)
			}
		})
	}
}

func TestANRWatchdogEvidenceDoesNotPromotePreTimeoutToFullTimeout(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "private-dropbox.log")
	if err := os.WriteFile(log, []byte(strings.Join([]string{
		"Watchdog-Type: pre_watchdog",
		"WAITED_UNTIL_PRE_WATCHDOG",
		"Blocked in handler on unknown private thread (private-thread-name)",
	}, "\n")), 0600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("bash", "../../tests/research/anr-watchdog-evidence.sh", "pre-timeout", log)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("classifier failed: %v\n%s", err, output)
	}
	got := string(output)
	for _, want := range []string{
		"watchdog=present pre_timeout=present full_timeout=unobserved killing_system_process=unobserved",
		"blocked_handler=present blocked_monitor=unobserved handler_category=unknown monitor_category=unobserved",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("classification missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "private") || strings.Contains(got, "unknown private thread") {
		t.Errorf("unallowlisted diagnostic details escaped into classification: %q", got)
	}
}

func TestANRWatchdogEvidenceSeparatesEventAndMonitorCategories(t *testing.T) {
	log := filepath.Join(t.TempDir(), "events.log")
	content := `12-12 02:21:12.175 2050 3991 I watchdog: Blocked in monitor com.android.server.display.DisplayManagerService (android.fg) for 61s
12-12 02:21:12.176 3923 3923 F DEBUG   : pid: 2050, tid: 3913, name: android.fg  >>> system_server <<<
12-12 02:21:12.176 3923 3923 F DEBUG   : signal 11 (SIGSEGV), code 1 (SEGV_MAPERR), fault addr 0xdead
`
	if err := os.WriteFile(log, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("bash", "../../tests/research/anr-watchdog-evidence.sh", "events", log).CombinedOutput()
	if err != nil {
		t.Fatalf("classifier failed: %v\n%s", err, output)
	}
	for _, want := range []string{
		"full_timeout=present killing_system_process=unobserved",
		"monitor_category=foreground_thread monitor_service=display_manager",
		"fatal_native=present",
	} {
		if !strings.Contains(string(output), want) {
			t.Errorf("classification missing %q in %q", want, output)
		}
	}
}
