package adb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

type frameworkReadiness struct {
	attempts, failures int
	pidChanged         bool
}

func (r frameworkReadiness) logLine(status string, elapsed time.Duration) string {
	return fmt.Sprintf("framework_ready=%s framework_wait_ms=%d framework_probe_attempts=%d framework_probe_failures=%d system_server_pid_changed=%t",
		status, elapsed.Milliseconds(), r.attempts, r.failures, r.pidChanged)
}

func waitForFrameworkReady(ctx context.Context, interval time.Duration, sample func(context.Context, int) (string, bool, error)) (frameworkReadiness, error) {
	var result frameworkReadiness
	var lastPID string
	consecutive := 0
	for ctx.Err() == nil {
		result.attempts++
		pid, ready, err := sample(ctx, result.attempts)
		if pid != "" {
			if lastPID != "" && pid != lastPID {
				result.pidChanged = true
				consecutive = 0
			}
			lastPID = pid
		}
		if !ready || err != nil || ctx.Err() != nil {
			result.failures++
			consecutive = 0
		} else {
			consecutive++
			if consecutive == 3 {
				return result, nil
			}
		}
		if err != nil {
			return result, err
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
	}
	return result, ctx.Err()
}

var frameworkPID = regexp.MustCompile(`^[1-9][0-9]*$`)

func verifyFrameworkTransport(parent context.Context, id uint64) error {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	rows, err := queryResearchServer(ctx, "host:devices-l")
	if err != nil {
		if parent.Err() != nil {
			return parent.Err()
		}
		return errors.New("dedicated AVD transport could not be queried")
	}
	device, present, err := decodeResearchDevice(rows)
	if err != nil || !present || device.State != "device" || device.TransportID == nil || *device.TransportID != id {
		return errors.New("dedicated AVD transport could not be verified")
	}
	return nil
}

type frameworkProbeEvidence struct {
	Attempt   int    `json:"attempt"`
	Probe     string `json:"probe"`
	Status    string `json:"status"`
	Exit      int    `json:"exit"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Truncated bool   `json:"truncated"`
	Error     string `json:"error,omitempty"`
}

func sampleFramework(ctx context.Context, id uint64, attempt int, evidence *json.Encoder) (string, bool, error) {
	pid := ""
	healthy := true
	for _, probe := range []struct {
		name  string
		args  []string
		valid func(string) bool
	}{
		{"boot_completed", []string{"getprop", "sys.boot_completed"}, func(s string) bool { return s == "1" }},
		{"pidof", []string{"pidof", "system_server"}, frameworkPID.MatchString},
		{"pm", []string{"pm", "path", "android"}, func(s string) bool {
			return strings.HasPrefix(s, "package:/") && len(s) > len("package:/")
		}},
	} {
		if ctx.Err() != nil {
			return pid, false, ctx.Err()
		}
		observation := runFrameworkProbe(ctx, id, probe.args)
		observation.Attempt, observation.Probe = attempt, probe.name
		if observation.Status == "ok" && !probe.valid(strings.TrimSpace(observation.Stdout)) {
			observation.Status = "invalid_output"
		}
		if err := evidence.Encode(observation); err != nil {
			return pid, false, fmt.Errorf("record framework probe: %w", err)
		}
		if observation.Status != "ok" {
			healthy = false
		} else if probe.name == "pidof" {
			pid = strings.TrimSpace(observation.Stdout)
		}
	}
	return pid, healthy, nil
}

func runFrameworkProbe(parent context.Context, id uint64, args []string) frameworkProbeEvidence {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	var stdout, stderr managedStderr
	command := exec.CommandContext(ctx, "adb", append([]string{"-t", strconv.FormatUint(id, 10), "shell"}, args...)...)
	command.Stdout, command.Stderr = &stdout, &stderr
	// The context bounds command execution. WaitDelay also bounds inherited output pipes.
	command.WaitDelay = 100 * time.Millisecond
	err := command.Run()
	observation := frameworkProbeEvidence{
		Status: "ok", Exit: command.ProcessState.ExitCode(), Stdout: stdout.tail(), Stderr: stderr.tail(),
		Truncated: stdout.truncated || stderr.truncated,
	}
	if err != nil {
		observation.Error = err.Error()
	}
	switch {
	case ctx.Err() != nil:
		observation.Status = "interrupted"
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			observation.Status = "timeout"
		}
	case err != nil:
		observation.Status = "command_failed"
	case observation.Truncated:
		observation.Status = "truncated"
	}
	return observation
}

func TestWaitForFrameworkReady(t *testing.T) {
	type sample struct {
		pid   string
		ready bool
	}
	good := sample{"42", true}
	restarted := sample{"43", true}
	for _, tc := range []struct {
		name    string
		samples []sample
		want    frameworkReadiness
	}{
		{"three healthy samples", []sample{good, good, good}, frameworkReadiness{attempts: 3}},
		{"failed round resets streak", []sample{good, good, {"42", false}, good, good, good}, frameworkReadiness{attempts: 6, failures: 1}},
		{"PID change resets streak", []sample{good, good, restarted, restarted, restarted}, frameworkReadiness{attempts: 5, pidChanged: true}},
		{"PID change after failed round", []sample{good, {"", false}, restarted, restarted, restarted}, frameworkReadiness{attempts: 5, failures: 1, pidChanged: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := waitForFrameworkReady(t.Context(), 0, func(_ context.Context, attempt int) (string, bool, error) {
				if attempt > len(tc.samples) {
					t.Fatal("sampled after the third consecutive success")
				}
				s := tc.samples[attempt-1]
				return s.pid, s.ready, nil
			})
			if err != nil || got != tc.want {
				t.Fatalf("readiness = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestWaitForFrameworkReadyStops(t *testing.T) {
	t.Run("unsafe transport", func(t *testing.T) {
		lost := errors.New("transport lost")
		stats, err := waitForFrameworkReady(t.Context(), time.Hour, func(context.Context, int) (string, bool, error) {
			return "", false, lost
		})
		if !errors.Is(err, lost) || stats.attempts != 1 || stats.failures != 1 {
			t.Fatalf("readiness = %+v, %v; want transport failure on first attempt", stats, err)
		}
	})
	t.Run("deadline during a probe", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		stats, err := waitForFrameworkReady(ctx, time.Hour, func(ctx context.Context, _ int) (string, bool, error) {
			<-ctx.Done()
			return "", false, nil
		})
		if !errors.Is(err, context.DeadlineExceeded) || stats.attempts != 1 || stats.failures != 1 {
			t.Fatalf("readiness = %+v, %v; want timeout after the first attempt", stats, err)
		}
	})
}

func TestSampleFrameworkRecordsProbeResults(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research trial requires Linux")
	}
	bin := t.TempDir()
	adb := `#!/bin/sh
[ "$1" = -t ] && [ "$2" = 8 ] && [ "$3" = shell ] || exit 99
case "$*" in
  "-t 8 shell getprop sys.boot_completed")
    if [ "$CASE" = boot_pending ]; then printf '0\r\n'; else printf '1\r\n'; fi
    ;;
  "-t 8 shell pidof system_server") printf '42\r\n' ;;
  "-t 8 shell pm path android")
    printf 'package:/system/framework/framework-res.apk\r\n'
    if [ "$CASE" = failure ]; then printf 'private failure\n' >&2; exit 224; fi
    ;;
  *) exit 99 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(adb), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, tc := range []struct {
		name, bootStatus, pmStatus string
		ready                      bool
		pmExit                     int
	}{
		{"healthy", "ok", "ok", true, 0},
		{"failure", "ok", "command_failed", false, 224},
		{"boot_pending", "invalid_output", "ok", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CASE", tc.name)
			var output bytes.Buffer
			pid, ready, err := sampleFramework(t.Context(), 8, 3, json.NewEncoder(&output))
			if err != nil || pid != "42" || ready != tc.ready {
				t.Fatalf("sample = %q, %t, %v; want pid 42 and ready %t", pid, ready, err, tc.ready)
			}
			decoder := json.NewDecoder(&output)
			for _, want := range []struct {
				probe, status string
				exit          int
			}{
				{"boot_completed", tc.bootStatus, 0}, {"pidof", "ok", 0}, {"pm", tc.pmStatus, tc.pmExit},
			} {
				var observation frameworkProbeEvidence
				if err := decoder.Decode(&observation); err != nil {
					t.Fatal(err)
				}
				if observation.Attempt != 3 || observation.Probe != want.probe ||
					observation.Status != want.status || observation.Exit != want.exit {
					t.Fatalf("observation = %+v; want attempt 3, probe %+v", observation, want)
				}
				if want.exit == 224 && observation.Stderr != "private failure\n" {
					t.Fatalf("probe lost stderr: %q", observation.Stderr)
				}
			}
			var extra frameworkProbeEvidence
			if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
				t.Fatalf("unexpected extra probe: %+v, %v", extra, err)
			}
		})
	}
}
