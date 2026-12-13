package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gkzz/droidctl/internal/researchanr"
)

func TestObservationOutcomeRequiresCompleteWindow(t *testing.T) {
	for _, test := range []struct {
		name          string
		elapsed       time.Duration
		interrupted   bool
		transportLost bool
		want          string
		wantStatus    int
	}{
		{"completed", researchanr.ObservationWindow, false, false, "completed", 0},
		{"incomplete", researchanr.ObservationWindow - time.Second, false, false, "incomplete", 1},
		{"interrupted", 12 * time.Second, true, false, "interrupted", 130},
		{"transport lost", 12 * time.Second, false, true, "transport_lost", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, status := observationOutcome(test.elapsed, test.interrupted, test.transportLost)
			if got != test.want || status != test.wantStatus {
				t.Fatalf("observationOutcome() = (%q, %d), want (%q, %d)", got, status, test.want, test.wantStatus)
			}
		})
	}
}

func TestObservationElapsedStopsAtDeadlineAndWindow(t *testing.T) {
	started := time.Unix(100, 0)
	for _, test := range []struct {
		name     string
		ended    time.Time
		deadline time.Time
		want     time.Duration
	}{
		{"deadline before window", started.Add(119 * time.Second), started.Add(118 * time.Second), 118 * time.Second},
		{"window cap", started.Add(125 * time.Second), started.Add(130 * time.Second), researchanr.ObservationWindow},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := observationElapsed(started, test.ended, test.deadline); got != test.want {
				t.Fatalf("observationElapsed() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestReadDeviceTransportRequiresOnlyExpectedOnlineDevice(t *testing.T) {
	for _, test := range []struct {
		name string
		data string
		want string
	}{
		{"single device", "List of devices attached\nemulator-5554 device product:sdk transport_id:42\n", "42"},
		{"more than one device", "List of devices attached\nemulator-5554 device transport_id:42\nemulator-5556 device transport_id:43\n", ""},
		{"offline device", "List of devices attached\nemulator-5554 offline transport_id:42\n", ""},
		{"missing transport", "List of devices attached\nemulator-5554 device product:sdk\n", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := readDeviceTransport(strings.NewReader(test.data), "emulator-5554"); got != test.want {
				t.Fatalf("readDeviceTransport() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestParseHealthUsesFirstPIDAndValidMemory(t *testing.T) {
	output := "PID_BEGIN\r\n42\r\n43\r\nMEMINFO_BEGIN\r\nMemTotal: 4096000 kB\r\nMemAvailable: 2000000 kB\r\nMemFree: 1000000 kB\r\nSwapTotal: 750000 kB\r\nSwapFree: 700000 kB\r\nMEMINFO_END\r\n"
	pid, memory := parseHealth(output)
	if pid != "42" {
		t.Fatalf("PID = %q, want first PID 42", pid)
	}
	want := [5]string{"4096000", "2000000", "1000000", "750000", "700000"}
	if memory != want {
		t.Fatalf("memory = %#v, want %#v", memory, want)
	}
}

func TestCappedWriterMarksAndBoundsEvidence(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "capture.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Errorf("close capture: %v", err)
		}
	})
	truncated := &atomic.Bool{}
	writer := newCappedWriter(file, 4, truncated)
	if n, err := writer.Write([]byte("abcdef")); err != nil || n != 6 {
		t.Fatalf("Write() = (%d, %v), want (6, nil)", n, err)
	}
	if !truncated.Load() {
		t.Fatal("truncated output was not recorded")
	}
	if err := file.Sync(); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "abcd" {
		t.Fatalf("captured output = %q, want bounded prefix", got)
	}
}

func TestIsolatedADBEnvOverridesInheritedServer(t *testing.T) {
	environment := []string{"PATH=/usr/bin", "ADB_SERVER_SOCKET=tcp:other:5037", "ANDROID_ADB_SERVER_PORT=5037", "ADB_MDNS_AUTO_CONNECT=local"}
	got := isolatedADBEnv(environment)
	for _, want := range []string{"PATH=/usr/bin", "ADB_SERVER_SOCKET=tcp:127.0.0.1:15037", "ANDROID_ADB_SERVER_PORT=15037", "ANDROID_ADB_SERVER_ADDRESS=127.0.0.1", "ADB_MDNS_AUTO_CONNECT="} {
		found := false
		for _, value := range got {
			if value == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("environment does not contain %q", want)
		}
	}
}

func TestParseGuestMetadataUsesValidatedValues(t *testing.T) {
	data := `BUILD_ID_BEGIN
CE2A.260420.051.A3
BUILD_ID_END
FINGERPRINT_BEGIN
google/sdk_gphone_x86_64/emulator:17/test-keys
FINGERPRINT_END
ABI_BEGIN
x86_64
ABI_END
LOCALE_BEGIN
en-US
LOCALE_END
QEMU_BEGIN
1
QEMU_END
DISPLAY_BEGIN
Physical size: 1080x2424
Override size: 1000x2200
DISPLAY_END
DENSITY_BEGIN
Physical density: 420
Override density: 440
DENSITY_END
PAGE_BEGIN
16384
PAGE_END
`
	got := parseGuestMetadata(strings.NewReader(data))
	if got.BuildID != "CE2A.260420.051.A3" || got.ABI != "x86_64" || got.Locale != "en-US" {
		t.Fatalf("unexpected guest identity: %+v", got)
	}
	if got.Display != "1000x2200" || got.Density != "440" || got.PageSize != "16384" {
		t.Fatalf("unexpected display or page metadata: %+v", got)
	}
}

func TestParseGuestMetadataDoesNotPublishInvalidValues(t *testing.T) {
	got := parseGuestMetadata(strings.NewReader("BUILD_ID_BEGIN\nprivate value\nBUILD_ID_END\nPAGE_BEGIN\n12\nPAGE_END\n"))
	if got.BuildID != "unavailable" || got.PageSize != "unavailable" {
		t.Fatalf("invalid metadata was accepted: %+v", got)
	}
}

func TestObservationRetainsPIDAcrossMissingSample(t *testing.T) {
	var control trial
	for _, pid := range []string{"42", "unavailable", "43"} {
		control.recordPID(pid)
	}
	if control.pidChanges != 1 || control.pidUnavailable != 1 || control.lastPID != "43" {
		t.Fatalf("changes=%d unavailable=%d last=%s", control.pidChanges, control.pidUnavailable, control.lastPID)
	}
}

func TestObservationDeadlineBeforeStart(t *testing.T) {
	control := trial{ctx: t.Context(), bootReady: time.Now(), deadline: time.Now()}
	control.observeFramework()
	if control.observationResult != "incomplete" || control.observationStatus == 0 {
		t.Fatalf("unexpected observation: %s (%d)", control.observationResult, control.observationStatus)
	}
}

func TestStartEmulatorUsesIsolatedADBServer(t *testing.T) {
	t.Setenv("ADB_SERVER_SOCKET", "tcp:localhost:5037")
	t.Setenv("ANDROID_ADB_SERVER_PORT", "5037")
	dir := t.TempDir()
	fake := filepath.Join(dir, "emulator")
	if err := os.WriteFile(fake, []byte(`#!/bin/sh
printf '%s %s' "$ADB_SERVER_SOCKET" "$ANDROID_ADB_SERVER_PORT"
`), 0700); err != nil {
		t.Fatal(err)
	}
	run := trial{cfg: config{evidence: dir}, emulatorPath: fake}
	if err := run.startEmulator(); err != nil {
		t.Fatal(err)
	}
	<-run.emulator.done
	for _, file := range []*os.File{run.emulator.stdout, run.emulator.stderr} {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}
	got, err := os.ReadFile(run.emulator.stdout.Name())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "tcp:127.0.0.1:"+adbPort+" "+adbPort {
		t.Fatalf("emulator received ADB socket and port %q", got)
	}
}

func TestFinishObservationRequiresVerifiedPageSize(t *testing.T) {
	for _, tc := range []struct {
		match        string
		status, want int
	}{
		{"true", 0, 0}, {"false", 0, 2}, {"unavailable", 0, 2},
		{"false", 1, 1}, {"false", 130, 130}, {"unavailable", 130, 130},
	} {
		run := trial{pageMatch: tc.match, observationStatus: tc.status}
		run.finishObservation()
		if run.trialStatus != tc.want {
			t.Errorf("pageMatch=%s observation=%d: got %d, want %d", tc.match, tc.status, run.trialStatus, tc.want)
		}
	}
}

func TestBootWaitsHonorCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	run := trial{ctx: ctx, deadline: time.Now().Add(time.Minute)}
	for _, wait := range []func() error{run.waitForDevice, run.waitForBoot} {
		if err := wait(); !errors.Is(err, context.Canceled) {
			t.Errorf("wait returned %v, want cancellation", err)
		}
	}
}

func TestCancellationInterruptsRetryDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Millisecond, cancel)
		start := time.Now()
		if err := waitForRetry(ctx, time.Second); !errors.Is(err, context.Canceled) || time.Since(start) != time.Millisecond {
			t.Fatalf("retry returned %v after %v", err, time.Since(start))
		}
	})
}

func TestWatchdogEvidenceFromCappedWriter(t *testing.T) {
	for _, truncated := range []bool{false, true} {
		dir := t.TempDir()
		flag := &atomic.Bool{}
		run := trial{cfg: config{evidence: dir}, logcat: &ownedProcess{truncated: flag}}
		name := "framework-control-logcat.log"
		file, err := run.createEvidence(name)
		if err != nil {
			t.Fatal(err)
		}
		line := "I watchdog: routine check\n"
		data := line
		want := "source=observed"
		if truncated {
			data += "WATCHDOG KILLING SYSTEM PROCESS\n"
			want = "source=partial"
		}
		if _, err := io.WriteString(newCappedWriter(file, int64(len(line)), flag), data); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		run.classify("final", false, name)
		if got := run.classifications[0]; !strings.Contains(got, want) || !strings.Contains(got, "full_timeout=unobserved") {
			t.Fatalf("want %s, got %s", want, got)
		}
	}
}

func TestInterruptedPMProbeIsUnobserved(t *testing.T) {
	var run trial
	run.recordPM("", context.DeadlineExceeded, true)
	run.recordPM("", context.DeadlineExceeded, false)
	run.recordPM("package:/system/framework/framework-res.apk", nil, false)
	if run.pmUnobserved != 1 || run.pmFailures != 1 {
		t.Fatalf("unobserved=%d failures=%d", run.pmUnobserved, run.pmFailures)
	}
}
