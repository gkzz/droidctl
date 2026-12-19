package adb

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gkzz/droidctl/internal/researchanr"
)

const anrIncidentRevision = "2798268c9468b14be320d7a1126c7cee7eaf3bc3"

type anrFlow struct {
	name, revision, apk, maestro string
}

func selectedANRFlow() (anrFlow, bool) {
	switch os.Getenv("DROIDCTL_ANR_FLOW") {
	case "", "unicode":
		return anrFlow{"unicode", anrIncidentRevision, "demo_app.apk", "2.12.1"}, true
	case "wikipedia":
		return anrFlow{"wikipedia", "8ec7a86df33604d76b356e55182bd778aa93ff1b", "wikipedia.apk", "2.13.0"}, true
	default:
		return anrFlow{}, false
	}
}

func anrInstallDelay(input string) (time.Duration, bool) {
	switch input {
	case "", "0":
		return 0, true
	case "5":
		return 5 * time.Second, true
	case "10":
		return 10 * time.Second, true
	case "15":
		return 15 * time.Second, true
	case "30":
		return 30 * time.Second, true
	default:
		return 0, false
	}
}

func waitBeforeInstall(ctx context.Context, delay time.Duration) error {
	if delay == 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
		return ctx.Err()
	}
}

type anrUnicodeTrial struct {
	installDelay                 time.Duration
	installTiming                string
	endpoint, checkout, evidence string
	transport                    uint64
	bootReady                    time.Time
	initialPID, lastPID          string
	metadataResult               anrMetadataResult
	firstAttemptTiming           string
	cpuPressure                  anrCPUPressureResult
	output                       io.Writer
}

func (trial *anrUnicodeTrial) report(format string, args ...any) {
	_, _ = fmt.Fprintf(trial.output, format, args...)
}

func (trial *anrUnicodeTrial) run(ctx context.Context) int {
	flow, ok := selectedANRFlow()
	if !ok {
		return 2
	}
	trial.report("Playground flow=%s revision=%s\n", flow.name, flow.revision)
	version := os.Getenv("DROIDCTL_ANR_ANDROID_VERSION")
	if version == "" {
		version = "17"
	}
	if version != "16" && version != "17" {
		trial.report("Unsupported Android version for the incident flow.\n")
		return 2
	}
	if os.Getenv("ADB_SERVER_SOCKET") != "tcp:"+trial.endpoint || os.Getenv("ANDROID_SERIAL") != researchSerial {
		return 1
	}
	revision, _, status := trial.command(ctx, 5*time.Second, 1024, "git", "-C", trial.checkout, "rev-parse", "HEAD")
	if status != 0 || strings.TrimSpace(revision) != flow.revision {
		trial.report("Could not verify the pinned incident checkout.\n")
		return 1
	}
	if !trial.target(ctx) {
		trial.report("Dedicated AVD transport verification failed before setup.\n")
		return 1
	}
	if !frameworkPID.MatchString(trial.lastPID) {
		trial.lastPID = ""
	}
	trial.recordPID(ctx, "boot_ready")
	trial.metadata(ctx)
	if _, err := os.Lstat(filepath.Join(trial.checkout, "local/android.env")); !errors.Is(err, os.ErrNotExist) {
		trial.report("APK installation blocked by local/android.env.\n")
		return 1
	}
	apk := "e2e/apps/" + flow.apk
	file, err := os.Open(filepath.Join(trial.checkout, apk))
	if err != nil {
		trial.report("APK installation blocked: %s is missing, empty, or unreadable.\n", flow.apk)
		return 1
	}
	info, err := file.Stat()
	_ = file.Close()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		trial.report("APK installation blocked: %s is missing, empty, or unreadable.\n", flow.apk)
		return 1
	}
	if err := waitBeforeInstall(ctx, trial.installDelay); err != nil {
		trial.report("Trial interrupted before APK installation.\n")
		return anrExitCode(ctx, err)
	}
	if !trial.target(ctx) {
		trial.report("Dedicated AVD transport verification failed before installation.\n")
		return 1
	}
	trial.recordPID(ctx, "before_install")
	trial.framework(ctx, "before_install", "sample")
	if flow.name == "wikipedia" {
		if !trial.target(ctx) {
			trial.report("Dedicated AVD transport verification failed before CPU sampling.\n")
			return 1
		}
		trial.cpuPressure = trial.collectCPUPressure(ctx)
	}
	trial.report("APK size: apk_bytes=%d\n", info.Size())
	trial.hostStorage(ctx, "before_install")
	if !trial.target(ctx) {
		trial.report("Dedicated AVD transport verification failed before installation.\n")
		return 1
	}
	trial.guestStorage(ctx, "before_install", true)
	if !trial.target(ctx) {
		trial.report("Dedicated AVD transport verification failed before installation.\n")
		return 1
	}
	if status := trial.install(ctx, apk); status != 0 {
		return status
	}
	return trial.runFlow(ctx, version, time.Now)
}

func (trial *anrUnicodeTrial) collectCPUPressure(ctx context.Context) anrCPUPressureResult {
	raw, stderr, status := trial.device(ctx, 3*time.Second, 4096, "shell", "cat", "/proc/pressure/cpu")
	result := classifyANRCPUPressure(status, stderr, raw)
	trial.report("%s\n", result.logLine())
	return result
}

func (trial *anrUnicodeTrial) target(ctx context.Context) bool {
	rows, _, status := trial.command(ctx, 5*time.Second, 65536, "adb", "devices", "-l")
	header, devices, ok := strings.Cut(strings.ReplaceAll(rows, "\r\n", "\n"), "\n")
	if !ok || header != "List of devices attached" || status != 0 {
		return false
	}
	entry, present, err := decodeResearchDevice(strings.TrimSpace(devices))
	return err == nil && present && entry.State == "device" && entry.TransportID != nil && *entry.TransportID == trial.transport
}

type anrBoundedOutput struct {
	data bytes.Buffer
	left int
}

func (out *anrBoundedOutput) Write(p []byte) (int, error) {
	count := min(len(p), out.left)
	_, _ = out.data.Write(p[:count])
	out.left -= count
	if count != len(p) {
		return count, errors.New("research output limit exceeded")
	}
	return count, nil
}

func (trial *anrUnicodeTrial) command(parent context.Context, timeout time.Duration, size int, program string, args ...string) (string, string, int) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = trial.checkout
	out, stderr := &anrBoundedOutput{left: size}, &anrBoundedOutput{left: size}
	cmd.Stdout, cmd.Stderr = out, stderr
	err := runANRProcess(cmd, time.Second)
	return out.data.String(), stderr.data.String(), anrExitCode(ctx, err)
}

func anrExitCode(ctx context.Context, err error) int {
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return 124
		}
		return 130
	}
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() > 0 {
		return exit.ExitCode()
	}
	return 1
}

func (trial *anrUnicodeTrial) device(ctx context.Context, timeout time.Duration, limit int, args ...string) (string, string, int) {
	return trial.command(ctx, timeout, limit, "adb", append([]string{"-t", strconv.FormatUint(trial.transport, 10)}, args...)...)
}

func (trial *anrUnicodeTrial) write(name, text string) error {
	file, err := os.OpenFile(filepath.Join(trial.evidence, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.WriteString(file, text)
	return errors.Join(err, file.Close())
}

func (trial *anrUnicodeTrial) captureProbe(ctx context.Context, stdout, stderr string, args ...string) (string, string, int) {
	out, errOut, status := trial.device(ctx, 3*time.Second, 1024*1024, args...)
	if trial.write(stdout, out) != nil || trial.write(stderr, errOut) != nil {
		return out, errOut, 1
	}
	return out, errOut, status
}

func (trial *anrUnicodeTrial) probe(ctx context.Context, name string, args ...string) (string, int) {
	out, _, status := trial.captureProbe(ctx, "framework-"+name+".log", "framework-"+name+".stderr.log", args...)
	return strings.TrimSpace(out), status
}

func (trial *anrUnicodeTrial) recordPID(ctx context.Context, phase string) string {
	pid, status := trial.probe(ctx, phase+"-system-server", "shell", "pidof", "system_server")
	state, previous := "unavailable", "unavailable"
	if status != 0 || !frameworkPID.MatchString(pid) {
		pid = "unavailable"
	} else {
		if phase == "boot_ready" {
			trial.initialPID = pid
		}
		state, previous = anrPIDState(trial.initialPID, pid), anrPIDState(trial.lastPID, pid)
		trial.lastPID = pid
	}
	trial.report("System server: phase=%s pid=%s pid_state=%s previous_pid_state=%s\n", phase, pid, state, previous)
	return pid
}

func anrPIDState(old, new string) string {
	if old == "" {
		return "unavailable"
	}
	if old == new {
		return "unchanged"
	}
	return "changed"
}

func (trial *anrUnicodeTrial) framework(ctx context.Context, phase, mode string) string {
	available := trial.target(ctx)
	summary, err := researchanr.CaptureFramework(ctx, trial.evidence, trial.transport, phase, mode, func(ctx context.Context, _ uint64, args []string) researchanr.ProbeResult {
		if !available {
			return researchanr.ProbeResult{Status: "unavailable"}
		}
		out, stderr, status := trial.device(ctx, 3*time.Second, 1024*1024, args...)
		return researchanr.ProbeResult{Status: anrProbeStatus(status), Stdout: out, Stderr: stderr}
	})
	trial.report("%s", frameworkReport(phase, mode, summary, err))
	return summary
}

func anrProbeStatus(status int) string {
	switch status {
	case 0:
		return "ok"
	case 124:
		return "timeout"
	default:
		return "command_failed"
	}
}

func (trial *anrUnicodeTrial) install(ctx context.Context, apk string) int {
	start := time.Now()
	timing := "unavailable"
	if !trial.bootReady.IsZero() && !start.Before(trial.bootReady) {
		timing = strconv.FormatInt(start.Sub(trial.bootReady).Milliseconds(), 10)
	}
	trial.installTiming = fmt.Sprintf("boot_to_install_ms=%s install_delay_seconds=%d", timing, trial.installDelay/time.Second)
	trial.report("APK install timing: %s\n", trial.installTiming)
	// Create the log before invoking install, then retain its original output.
	installLog, err := os.OpenFile(filepath.Join(trial.evidence, "install.log"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 1
	}
	child, cancel := context.WithTimeout(ctx, 3*time.Minute)
	cmd := exec.CommandContext(child, "adb", "-t", strconv.FormatUint(trial.transport, 10), "install", "-r", apk)
	cmd.Dir = trial.checkout
	cmd.Stdout = &anrBoundedFile{file: installLog, remaining: 32 * 1024 * 1024}
	cmd.Stderr = cmd.Stdout
	status := anrExitCode(child, runANRProcess(cmd, 5*time.Second))
	cancel()
	closeErr := installLog.Close()
	elapsed := time.Since(start).Milliseconds()
	if status == 0 {
		if closeErr != nil || trial.write("apk-install-status", "succeeded\n") != nil {
			return 1
		}
		trial.report("APK installation completed.\n")
		trial.framework(ctx, "install_success", "sample")
		trial.guestStorage(ctx, "install_success", trial.target(ctx))
		trial.hostStorage(ctx, "install_success")
		return 0
	}
	_ = trial.write("apk-install-status", "failed\n")
	// Capture the two views together so slow legacy probes do not delay restart evidence.
	legacy := *trial
	var legacyOutput bytes.Buffer
	legacy.output = &legacyOutput
	done := make(chan struct{})
	go func() {
		defer close(done)
		legacy.frameworkState(ctx, "install_failure")
	}()
	trial.framework(ctx, "install_failure", "restart")
	<-done
	trial.lastPID = legacy.lastPID
	trial.report("%s", legacyOutput.String())
	trial.frameworkRecovery(ctx)
	trial.hostStorage(ctx, "install_failure")
	raw, readErr := os.ReadFile(installLog.Name())
	evidence := classifyANRInstall(string(raw))
	if readErr != nil {
		evidence.state = "unavailable"
	}
	reason := evidence.first
	if status == 124 {
		reason = "timeout"
	}
	trial.report("APK installation failed (adb install, exit=%d, reason=%s).\n", status, reason)
	trial.report("APK install evidence: elapsed_ms=%d mode=%s pm_response=%s pm_code=%s log_state=%s first_error=%s storage_signal=%s\n", elapsed, evidence.mode, evidence.response, evidence.code, evidence.state, evidence.first, evidence.storage)
	if evidence.response == "exception" {
		trial.report("Package Manager exception: pm_operation=%s pm_exception_class=%s pm_install_stage=%s pm_cause=%s pm_cause_class=%s\n", evidence.operation, evidence.exception, evidence.stage, evidence.detail, evidence.cause)
	}
	return status
}

func (trial *anrUnicodeTrial) runFlow(ctx context.Context, version string, now func() time.Time) int {
	flow, ok := selectedANRFlow()
	if !ok {
		return 2
	}
	env := append(os.Environ(),
		"MISE_CONFIG_FILE="+filepath.Join(trial.checkout, ".config/mise/config.toml"),
		"ANDROID_VERSION="+version, "E2E_LOCALE=en", "E2E_FLOW="+flow.name,
		"E2E_REQUIRE_SCREENSHOT_BASELINE="+strconv.FormatBool(flow.name == "unicode"), "MAESTRO_HOST=127.0.0.1",
	)
	filtered := env[:0]
	for _, entry := range env {
		if !strings.HasPrefix(entry, "E2E_SCREENSHOT_BASELINE=") {
			filtered = append(filtered, entry)
		}
	}
	versionCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	cmd := exec.CommandContext(versionCtx, "mise", "exec", "--locked", "maestro", "--", "maestro", "--version")
	cmd.Dir, cmd.Env = trial.checkout, filtered
	out, stderr := &anrBoundedOutput{left: 65536}, &anrBoundedOutput{left: 65536}
	cmd.Stdout, cmd.Stderr = out, stderr
	status := anrExitCode(versionCtx, runANRProcess(cmd, 2*time.Second))
	cancel()
	if trial.write("maestro-version.log", stderr.data.String()) != nil && status == 0 {
		status = 1
	}
	if status != 0 || !slices.Contains(strings.Fields(out.data.String()), flow.maestro) {
		trial.report("Maestro version verification failed.\n")
		return max(status, 1)
	}
	trial.report("Maestro %s\n", flow.maestro)
	if !trial.target(ctx) {
		trial.report("Dedicated AVD transport verification failed before the flow.\n")
		return 1
	}
	workspace, err := os.MkdirTemp(trial.evidence, "maestro-work.")
	if err != nil {
		return 1
	}
	files := []string{".maestro/" + flow.name + "/android.yml"}
	if flow.name == "unicode" {
		files = append(files, "e2e/baselines/android-"+version+"-unicode-field-en.png")
	} else {
		// The pinned Wikipedia task sources this helper from GITHUB_WORKSPACE.
		files = append(files, "e2e/android_env.sh")
	}
	for _, name := range files {
		dest := filepath.Join(workspace, name)
		raw, err := os.ReadFile(filepath.Join(trial.checkout, name))
		if err != nil || os.MkdirAll(filepath.Dir(dest), 0700) != nil || os.WriteFile(dest, raw, 0600) != nil {
			return 1
		}
	}
	log, err := os.OpenFile(filepath.Join(trial.evidence, "maestro.log"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 1
	}
	flowCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	cmd = exec.CommandContext(flowCtx, "mise", "run", "maestro:test-android")
	cmd.Dir, cmd.Env = trial.checkout, append(filtered, "GITHUB_WORKSPACE="+workspace)
	logWriter := &anrBoundedFile{file: log, remaining: 32 * 1024 * 1024}
	cmd.Stdout, cmd.Stderr = logWriter, logWriter
	started := now()
	status = anrExitCode(flowCtx, runANRProcess(cmd, 10*time.Second))
	elapsed := now().Sub(started)
	cancel()
	if cmd.Process != nil {
		trial.firstAttemptTiming = fmt.Sprintf("maestro_first_attempt_ms=%d", elapsed.Milliseconds())
		trial.report("%s\n", trial.firstAttemptTiming)
	}
	logErr := log.Close()
	exitErr := trial.write("maestro-exit-code", strconv.Itoa(status)+"\n")
	trial.report("Original flow exit code %d\n", status)
	source := filepath.Join(workspace, "artifacts/maestro/android", flow.name)
	moved := false
	if info, err := os.Lstat(source); err == nil && info.IsDir() {
		moved = os.Rename(source, filepath.Join(trial.evidence, "maestro-artifacts")) == nil
	}
	if moved {
		trial.report("Saved Maestro output directory\n")
		_ = os.RemoveAll(workspace)
	} else {
		trial.report("Maestro artifacts unavailable\n")
	}
	captured := trial.postFlowCapture(ctx)
	if status != 0 {
		return status
	}
	if !moved || !captured || logErr != nil || exitErr != nil {
		return 1
	}
	return 0
}

type anrBoundedFile struct {
	file      *os.File
	remaining int
}

func (out *anrBoundedFile) Write(p []byte) (int, error) {
	limit := min(len(p), out.remaining)
	written, err := out.file.Write(p[:limit])
	out.remaining -= written
	if err == nil && limit != len(p) {
		err = errors.New("research output limit exceeded")
	}
	return written, err
}

func (trial *anrUnicodeTrial) postFlowCapture(ctx context.Context) bool {
	var captureErrors strings.Builder
	capture := func(name string, maxBytes int, args ...string) bool {
		if trial.target(ctx) {
			raw, stderr, status := trial.device(ctx, 15*time.Second, maxBytes, args...)
			captureErrors.WriteString(stderr)
			valid := len(raw) != 0 && (name != "hierarchy.xml" || validANRHierarchy(raw))
			if partialErr := trial.write(name+".partial", raw); partialErr == nil && status == 0 && valid {
				if os.Rename(filepath.Join(trial.evidence, name+".partial"), filepath.Join(trial.evidence, name)) == nil {
					trial.report("Saved %s\n", name)
					return true
				}
			}
		}
		trial.report("Capture unavailable for %s\n", name)
		return false
	}
	screenshot := capture("screenshot.png.unvalidated", 32*1024*1024, "exec-out", "screencap", "-p")
	var token [16]byte
	_, err := rand.Read(token[:])
	hierarchy := false
	if err == nil && trial.target(ctx) {
		remote := fmt.Sprintf("/data/local/tmp/droidctl-anr-%x.xml", token)
		dump, stderr, status := trial.device(ctx, 15*time.Second, 1024*1024, "shell", "uiautomator", "dump", remote)
		if status == 0 {
			hierarchy = capture("hierarchy.xml", 4*1024*1024, "exec-out", "cat", remote)
		} else {
			trial.report("Hierarchy dump unavailable\n")
		}
		if trial.target(ctx) {
			cleanup, cleanupErr, code := trial.device(ctx, 15*time.Second, 1024*1024, "shell", "rm", "-f", remote)
			dump += cleanup
			stderr += cleanupErr
			hierarchy = hierarchy && code == 0
		}
		hierarchy = trial.write("hierarchy-dump.log", dump+stderr) == nil && hierarchy
	}
	logcat := capture("logcat.txt", 8*1024*1024, "logcat", "-d", "-t", "2000")
	err = trial.write("capture-errors.log", captureErrors.String())
	return screenshot && hierarchy && logcat && err == nil
}

func validANRHierarchy(raw string) bool {
	decoder := xml.NewDecoder(strings.NewReader(raw))
	depth := 0
	root := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return root && depth == 0
		}
		if err != nil {
			return false
		}
		switch token := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				if root || token.Name != (xml.Name{Local: "hierarchy"}) {
					return false
				}
				root = true
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(token)) != 0 {
				return false
			}
		}
	}
}
