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
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gkzz/droidctl/internal/researchanr"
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

var frameworkPID = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)

func verifyFrameworkTransport(parent context.Context, id uint64) error {
	ctx, cancel := context.WithTimeout(parent, researchanr.ProbeTimeout)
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
	Attempt    int       `json:"attempt"`
	Probe      string    `json:"probe"`
	Status     string    `json:"status"`
	Exit       int       `json:"exit"`
	Stdout     string    `json:"stdout"`
	Stderr     string    `json:"stderr"`
	Truncated  bool      `json:"truncated"`
	Error      string    `json:"error,omitempty"`
	ObservedAt time.Time `json:"observed_at_utc"`
}

type frameworkSample struct {
	pid           string
	healthy       bool
	pmStatus      string
	pidObservedAt time.Time
}

func sampleFramework(ctx context.Context, id uint64, attempt int, evidence *json.Encoder) (frameworkSample, error) {
	sample := frameworkSample{healthy: true, pmStatus: "not_attempted"}
	probes := []struct {
		name  string
		args  []string
		valid func(string) bool
	}{
		{"boot_completed", []string{"getprop", "sys.boot_completed"}, func(s string) bool { return s == "1" }},
		{"pidof", []string{"pidof", "system_server"}, frameworkPID.MatchString},
		{"pm", []string{"pm", "path", "android"}, func(s string) bool {
			return strings.HasPrefix(s, "package:/") && len(s) > len("package:/")
		}},
	}
	// Collect concurrently, then write evidence in a deterministic order.
	results := make([]frameworkProbeEvidence, len(probes))
	var workers sync.WaitGroup
	for i, probe := range probes {
		workers.Go(func() {
			results[i] = runFrameworkProbe(ctx, id, probe.args)
			results[i].ObservedAt = time.Now().UTC()
		})
	}
	workers.Wait()
	for i, probe := range probes {
		observation := results[i]
		observation.Attempt, observation.Probe = attempt, probe.name
		if observation.Status == "ok" && !probe.valid(strings.TrimSpace(observation.Stdout)) {
			observation.Status = "invalid_output"
		}
		if err := evidence.Encode(observation); err != nil {
			sample.healthy = false
			return sample, fmt.Errorf("record framework probe: %w", err)
		}
		if probe.name == "pm" {
			sample.pmStatus = observation.Status
			if observation.Status == "timeout" && ctx.Err() != nil {
				sample.pmStatus = "interrupted"
			}
		}
		if observation.Status != "ok" {
			sample.healthy = false
		} else if probe.name == "pidof" {
			sample.pid = strings.TrimSpace(observation.Stdout)
			sample.pidObservedAt = observation.ObservedAt
		}
	}
	return sample, ctx.Err()
}

type frameworkObservationCounts struct {
	coverage                                                      researchanr.ObservationCoverage
	samples, pidChanges, pidUnavailable, pmFailures, pmUnobserved int
	lastPID                                                       string
}

func (c *frameworkObservationCounts) record(sample frameworkSample) bool {
	c.samples++
	changed := false
	if sample.pid == "" {
		c.pidUnavailable++
	} else {
		changed = c.lastPID != "" && c.lastPID != sample.pid
		if changed {
			c.pidChanges++
		}
		c.lastPID = sample.pid
	}
	switch sample.pmStatus {
	case "ok":
	case "not_attempted", "interrupted":
		c.pmUnobserved++
	default:
		c.pmFailures++
	}
	return changed
}

func (c frameworkObservationCounts) logLine() string {
	return fmt.Sprintf("framework_samples=%d system_server_pid_changes=%d system_server_pid_unavailable=%d pm_probe_failures=%d pm_probe_unobserved=%d",
		c.samples, c.pidChanges, c.pidUnavailable, c.pmFailures, c.pmUnobserved) + " " + c.coverage.String()
}

type anrFrameworkMonitor struct {
	observing      bool
	emulator       *os.Process
	transport      uint64
	evidence       string
	bootReady      time.Time
	counts         frameworkObservationCounts
	snapshotRecent func(string) error
}

func (m *anrFrameworkMonitor) wait(parent context.Context) (frameworkReadiness, error) {
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	log, err := m.openEvidence("framework-readiness.jsonl")
	if err != nil {
		return frameworkReadiness{}, err
	}
	encoder := json.NewEncoder(log)
	interval := researchanr.SampleInterval
	if m.observing {
		interval = 0
	}
	result, err := waitForFrameworkReady(ctx, interval, func(ctx context.Context, attempt int) (string, bool, error) {
		sample, err := m.sample(ctx, "readiness", attempt, encoder)
		return sample.pid, sample.healthy, err
	})
	return result, errors.Join(err, log.Close())
}

func (m *anrFrameworkMonitor) observe(parent context.Context, deadline time.Time) error {
	ctx, cancel := context.WithDeadline(parent, deadline)
	defer cancel()
	log, err := m.openEvidence("framework-boot-observe.jsonl")
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(log)
	err = observeFramework(ctx, 0, func(ctx context.Context, attempt int) error {
		_, err := m.sample(ctx, "boot-observe", attempt, encoder)
		return err
	})
	if errors.Is(err, context.DeadlineExceeded) && parent.Err() == nil {
		err = nil
	}
	return errors.Join(err, log.Close())
}

func observeFramework(ctx context.Context, interval time.Duration, sample func(context.Context, int) error) error {
	for attempt := 1; ctx.Err() == nil; attempt++ {
		if err := sample(ctx, attempt); err != nil {
			return err
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
	}
	return ctx.Err()
}

func (m *anrFrameworkMonitor) openEvidence(name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(m.evidence, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
}

func (m *anrFrameworkMonitor) sample(ctx context.Context, kind string, attempt int, encoder *json.Encoder) (frameworkSample, error) {
	if m.observing {
		next := researchanr.SampleTime(m.bootReady, m.counts.samples)
		timer := time.NewTimer(time.Until(next))
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return frameworkSample{}, ctx.Err()
		case <-timer.C:
		}
		if !time.Now().Before(m.bootReady.Add(researchanr.ObservationWindow)) {
			return frameworkSample{}, context.DeadlineExceeded
		}
	}
	if err := m.emulator.Signal(syscall.Signal(0)); err != nil {
		return frameworkSample{}, errors.New("owned Emulator process could not be verified")
	}
	if err := verifyFrameworkTransport(ctx, m.transport); err != nil {
		return frameworkSample{}, err
	}
	phase := fmt.Sprintf("%s-%d", kind, attempt)
	started := time.Now()
	memoryDone := make(chan struct{})
	go func() {
		defer close(memoryDone)
		m.capture(ctx, phase, "sample", os.Stdout)
	}()
	sample, err := sampleFramework(ctx, m.transport, attempt, encoder)
	pidObservedAt := "unavailable"
	if !sample.pidObservedAt.IsZero() {
		pidObservedAt = sample.pidObservedAt.Format(time.RFC3339Nano)
	}
	previousPID := m.counts.lastPID
	if m.observing {
		m.counts.coverage.Record(m.bootReady, m.counts.samples, started, err != nil)
	}
	changed := m.counts.record(sample)
	if err == nil && (sample.healthy || changed) {
		err = verifyFrameworkTransport(ctx, m.transport)
	}
	fmt.Printf("Framework sample: phase=%s after_boot_ms=%d system_server_pid=%s pm=%s pid_observed_at_utc=%s\n",
		phase, started.Sub(m.bootReady).Milliseconds(), availablePID(sample.pid), sample.pmStatus, pidObservedAt)
	if changed {
		fmt.Printf("Framework PID change: phase=%s previous_pid=%s pid=%s observed_at_utc=%s\n", phase, previousPID, sample.pid, pidObservedAt)
		restartPhase := phase + "-pid-change"
		files := anrWatchdogSnapshot(m.evidence, restartPhase)
		if path := m.capturePIDContext(restartPhase, "at-detection"); path != "" {
			files = append(files, path)
		}
		if err == nil {
			m.capture(ctx, restartPhase, "restart", os.Stdout)
		}
		if path := m.capturePIDContext(restartPhase, "after-diagnostics"); path != "" {
			files = append(files, path)
		}
		fmt.Println(classifyANRWatchdog(ctx, restartPhase, files...))
	}
	<-memoryDone
	return sample, err
}

func (m *anrFrameworkMonitor) capturePIDContext(phase, timing string) string {
	path := filepath.Join(m.evidence, "framework-"+phase+"-"+timing+".log")
	status := "captured"
	if m.snapshotRecent == nil || m.snapshotRecent(path) != nil {
		status, path = "unavailable", ""
	}
	fmt.Printf("Framework PID context: phase=%s timing=%s status=%s\n", phase, timing, status)
	return path
}

func availablePID(pid string) string {
	if pid == "" {
		return "unavailable"
	}
	return pid
}

func (m *anrFrameworkMonitor) capture(ctx context.Context, phase, mode string, output io.Writer) {
	if ctx.Err() != nil {
		return
	}
	summary, err := researchanr.CaptureFramework(ctx, m.evidence, m.transport, phase, mode,
		func(ctx context.Context, transport uint64, args []string) researchanr.ProbeResult {
			result := runFrameworkProbe(ctx, transport, args[1:])
			return researchanr.ProbeResult{Status: result.Status, Stdout: result.Stdout, Stderr: result.Stderr}
		})
	_, _ = fmt.Fprint(output, frameworkReport(phase, mode, summary, err))
}

func frameworkReport(phase, mode, summary string, err error) string {
	if err == nil {
		return summary
	}
	if summary == "" {
		return fmt.Sprintf("Framework diagnostics: phase=%s mode=%s status=unavailable\n", phase, mode)
	}
	return summary + fmt.Sprintf("Framework diagnostics: phase=%s mode=%s evidence_save=failed\n", phase, mode)
}

func runFrameworkProbe(parent context.Context, id uint64, args []string) frameworkProbeEvidence {
	ctx, cancel := context.WithTimeout(parent, researchanr.ProbeTimeout)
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

func TestObserveFrameworkCountsSamplesAfterReadiness(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var counts frameworkObservationCounts
	ready := frameworkSample{pid: "42", healthy: true, pmStatus: "ok"}
	counts.record(ready) // The boot-only comparison includes the readiness window.
	samples := []frameworkSample{
		ready, ready, ready,
		{pmStatus: "command_failed"}, {pid: "43", healthy: true, pmStatus: "ok"},
		{pmStatus: "not_attempted"}, {pid: "43", healthy: true, pmStatus: "ok"},
	}
	err := observeFramework(ctx, 0, func(_ context.Context, attempt int) error {
		if attempt > len(samples) {
			t.Fatal("sampled after observation cancellation")
		}
		changed := counts.record(samples[attempt-1])
		if changed != (attempt == 5) {
			t.Errorf("attempt %d: changed = %t", attempt, changed)
		}
		if attempt == len(samples) {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("observe framework returned %v", err)
	}
	want := frameworkObservationCounts{samples: 8, pidChanges: 1, pidUnavailable: 2, pmFailures: 1, pmUnobserved: 1, lastPID: "43"}
	if counts != want {
		t.Errorf("observations = %+v, want %+v", counts, want)
	}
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
			sample, err := sampleFramework(t.Context(), 8, 3, json.NewEncoder(&output))
			if err != nil || sample.pid != "42" || sample.healthy != tc.ready || sample.pmStatus != tc.pmStatus {
				t.Fatalf("sample = %+v, %v; want pid 42, ready %t, pm %s", sample, err, tc.ready, tc.pmStatus)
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

func TestFrameworkMonitorReportsSummaryAndSaveFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte("#!/bin/sh\necho PID=42\necho private >&2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "framework-boot-guest.stderr.log"), 0700); err != nil {
		t.Fatal(err)
	}
	m := anrFrameworkMonitor{evidence: dir, transport: 1}
	var output bytes.Buffer
	m.capture(t.Context(), "boot", "sample", &output)
	got := output.String()
	if !strings.Contains(got, "Framework boot: system_server_pid=42") || !strings.Contains(got, "evidence_save=failed") || strings.Contains(got, dir) || strings.Contains(got, "private") {
		t.Fatalf("unexpected public summary %q", got)
	}
}
