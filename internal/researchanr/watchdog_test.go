package researchanr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassifyWatchdogLimitsFilesAndSummarizesLatestEvent(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.log")
	second := filepath.Join(dir, "second.log")
	writeWatchdogFixture(t, first, "2026-06-02 12:00:00.000 123 456 I am_proc_died: [0,42,system_server,18,0]\n")
	writeWatchdogFixture(t, second, "2026-06-02 12:01:00.000 123 456 I am_proc_died: [0,43,system_server,18,0]\n")

	got := ClassifyWatchdog("snapshot", first, second)
	for _, want := range []string{
		"event_system_server_death=present",
		"event_system_server_pid=43",
		"event_system_server_time_utc=2026-06-02T12:01:00.000Z",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("summary missing %q: %s", want, got)
		}
	}
}

func TestClassifyWatchdogIgnoresOrdinaryWatchdogTagForFullTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "routine.log")
	writeWatchdogFixture(t, path, "12-12 02:21:12.175 2050 3991 I watchdog: routine service check\n")
	got := ClassifyWatchdog("routine", path)
	for _, want := range []string{"watchdog=present", "full_timeout=unobserved"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary missing %q: %s", want, got)
		}
	}
}

func TestClassifyWatchdogDoesNotExposeInvalidPhaseOrLogPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.log")
	writeWatchdogFixture(t, path, "W/Watchdog: Blocked in handler on unknown private thread\n")
	if got := ClassifyWatchdog("bad phase", path); got != "" {
		t.Fatalf("invalid phase summary = %q, want empty", got)
	}
	got := ClassifyWatchdog("snapshot", path)
	if strings.Contains(got, "private") {
		t.Fatalf("private payload escaped into summary: %s", got)
	}
}

func TestClassifyWatchdogUsesUnavailableWhenNoRegularFileCanBeRead(t *testing.T) {
	dir := t.TempDir()
	got := ClassifyWatchdog("snapshot", dir, filepath.Join(dir, "missing.log"))
	if !strings.Contains(got, "source=unavailable watchdog=unavailable") {
		t.Fatalf("summary = %q", got)
	}
}

func writeWatchdogFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
