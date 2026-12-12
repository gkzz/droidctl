package adb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gkzz/droidctl/internal/pngcheck"
	"github.com/gkzz/droidctl/internal/researchemulator"
)

func TestPixelLauncherANRTrial(t *testing.T) {
	// Maestro's Java client discovers devices on the standard ADB server port.
	const endpoint = "127.0.0.1:5037"
	avd := os.Getenv("DROIDCTL_ANR_AVD")
	if avd == "" {
		t.Skip("requires a dedicated AVD and disposable Linux host")
	}
	if runtime.GOOS != "linux" {
		t.Fatal("the research AVD requires Linux")
	}
	bootOnly := os.Getenv("DROIDCTL_ANR_BOOT_ONLY") == "true"
	waitForFramework := os.Getenv("DROIDCTL_ANR_FRAMEWORK_READINESS") == "true"
	frameworkStatus := "disabled"
	if waitForFramework {
		frameworkStatus = "not_reached"
	}
	var frameworkStats frameworkReadiness
	var frameworkWait time.Duration
	options, ok := anrBootOptions(os.Getenv("DROIDCTL_ANR_BOOT_TRIAL"))
	if !ok {
		t.Fatal("DROIDCTL_ANR_BOOT_TRIAL must be A, B, C, D, or E")
	}
	evidence := os.Getenv("DROIDCTL_ANR_EVIDENCE")
	if !filepath.IsAbs(evidence) {
		t.Fatal("DROIDCTL_ANR_EVIDENCE must be an absolute path")
	}
	if !bootOnly && !filepath.IsAbs(os.Getenv("DROIDCTL_MAESTRO_CHECKOUT")) {
		t.Fatal("DROIDCTL_MAESTRO_CHECKOUT must be an absolute path")
	}
	if err := os.Mkdir(evidence, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	t.Cleanup(stop)
	deadline := time.Now().Add(25 * time.Minute)
	if testDeadline, ok := t.Deadline(); ok && testDeadline.Add(-40*time.Second).Before(deadline) {
		deadline = testDeadline.Add(-40 * time.Second)
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	t.Cleanup(cancel)
	t.Cleanup(func() {
		result := "completed"
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			result = "deadline exceeded"
		case errors.Is(ctx.Err(), context.Canceled):
			result = "interrupted"
		case t.Failed():
			result = "failed"
		}
		if err := writeANRTrialSummary(evidence, result, frameworkStats.logLine(frameworkStatus, frameworkWait)); err != nil {
			t.Error("write trial summary:", err)
		}
	})
	if _, err := os.Stat("/dev/kvm"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADB_SERVER_SOCKET", "tcp:"+endpoint)
	t.Setenv("ANDROID_ADB_SERVER_PORT", "5037")
	t.Setenv("ADB_MDNS_AUTO_CONNECT", "")
	t.Setenv("ANDROID_SERIAL", researchSerial)

	listener, err := researchemulator.ListenADB(5037)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	socket, err := listener.File()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = socket.Close() })
	startResearchServer(t, socket)
	if _, present := researchDevice(t); present {
		t.Fatal("expected an empty research ADB server")
	}
	emulator := researchemulator.EmulatorCommand("emulator", avd, options...)
	t.Logf("emulator arguments = %q", emulator.Args[1:])
	startResearchProcess(t, emulator)
	id := waitForResearchDevice(t, ctx, "ANR trial boot", 10*time.Minute, true)
	bootReadyMS := time.Now().UnixMilli()
	if waitForFramework {
		started := time.Now()
		var err error
		frameworkStats, err = runANRFrameworkWait(ctx, emulator.Process, id, evidence)
		frameworkWait = time.Since(started)
		frameworkStatus = strconv.FormatBool(err == nil)
		if err != nil {
			t.Log(frameworkStats.logLine(frameworkStatus, frameworkWait))
			if errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("Framework readiness timed out before APK installation.")
			}
			t.Fatalf("Framework readiness failed before APK installation: %v", err)
		}
	}
	t.Log(frameworkStats.logLine(frameworkStatus, frameworkWait))
	if bootOnly {
		t.Log("Boot-only trial reached Android boot readiness")
		return
	}

	cmd := exec.CommandContext(ctx, "bash", "../../tests/research/pixel-launcher-anr.sh", endpoint, researchSerial)
	cmd.Env = append(os.Environ(),
		"DROIDCTL_ANR_TRANSPORT_ID="+strconv.FormatUint(id, 10),
		"DROIDCTL_ANR_BOOT_READY_MS="+strconv.FormatInt(bootReadyMS, 10),
	)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	trialErr := runANRProcess(cmd, evidence, 15*time.Second)
	if trialErr != nil {
		t.Errorf("ANR trial: %v", trialErr)
	}
	err = publishANRScreenshot(evidence)
	if err == nil {
		t.Log("Captured screenshot.png")
	} else if trialErr == nil || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("capture screenshot: %v", err)
	}
}

func runANRFrameworkWait(parent context.Context, emulator *os.Process, id uint64, evidence string) (frameworkReadiness, error) {
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	log, err := os.OpenFile(filepath.Join(evidence, "framework-readiness.jsonl"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return frameworkReadiness{}, err
	}
	encoder := json.NewEncoder(log)
	result, err := waitForFrameworkReady(ctx, 5*time.Second, func(ctx context.Context, attempt int) (string, bool, error) {
		if err := emulator.Signal(syscall.Signal(0)); err != nil {
			return "", false, errors.New("owned Emulator process could not be verified")
		}
		if err := verifyFrameworkTransport(ctx, id); err != nil {
			return "", false, err
		}
		pid, ready, err := sampleFramework(ctx, id, attempt, encoder)
		if err == nil && ready {
			err = verifyFrameworkTransport(ctx, id)
		}
		return pid, ready, err
	})
	return result, errors.Join(err, log.Close())
}

func anrBootOptions(trial string) ([]string, bool) {
	switch trial {
	case "", "A":
		return transportBaselineOptions(), true
	case "B":
		return []string{"-gpu", "swiftshader", "-cores", "4", "-memory", "2048"}, true
	case "C":
		return []string{"-gpu", "swiftshader", "-cores", "4", "-memory", "2048", "-wipe-data"}, true
	case "D":
		return []string{"-gpu", "swiftshader", "-wipe-data"}, true
	case "E":
		return []string{"-gpu", "swiftshader", "-wipe-data", "-no-metrics", "-camera-back", "emulated"}, true
	default:
		return nil, false
	}
}

func runANRProcess(cmd *exec.Cmd, evidence string, grace time.Duration) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = grace
	if err := cmd.Start(); err != nil {
		return err
	}
	waitErr := cmd.Wait()
	wrapperErr := killANRProcessGroup(cmd.Process.Pid)
	// The flow runs in timeout's separate group. The wrapper may have died
	// before its signal handler could stop that group.
	record := filepath.Join(evidence, "maestro-process-group")
	raw, err := os.ReadFile(record)
	if errors.Is(err, os.ErrNotExist) {
		return errors.Join(waitErr, wrapperErr)
	}
	if err != nil {
		return errors.Join(waitErr, wrapperErr, err)
	}
	group, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 32)
	if err != nil || group <= 1 {
		return errors.Join(waitErr, wrapperErr, errors.New("invalid Maestro process group"))
	}
	if err := killANRProcessGroup(int(group)); err != nil {
		return errors.Join(waitErr, wrapperErr, err)
	}
	return errors.Join(waitErr, wrapperErr, os.Remove(record))
}

func killANRProcessGroup(group int) error {
	err := syscall.Kill(-group, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

func writeANRTrialSummary(evidence, result, framework string) error {
	exitStatus := "unavailable"
	if raw, err := os.ReadFile(filepath.Join(evidence, "maestro-exit-code")); err == nil {
		if code, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 8); err == nil {
			exitStatus = strconv.FormatUint(code, 10)
		}
	}
	metadataStatus := "not reached"
	if raw, err := os.ReadFile(filepath.Join(evidence, "metadata-status")); err == nil {
		switch strings.TrimSpace(string(raw)) {
		case "complete", "partial", "unavailable":
			metadataStatus = strings.TrimSpace(string(raw))
		}
	}
	installStatus := "not reached"
	if raw, err := os.ReadFile(filepath.Join(evidence, "apk-install-status")); err == nil {
		switch strings.TrimSpace(string(raw)) {
		case "succeeded", "failed":
			installStatus = strings.TrimSpace(string(raw))
		}
	}
	summary := fmt.Sprintf("### Pixel Launcher ANR trial\n\n- Trial: %s\n- Metadata completeness: %s\n- APK install: %s\n- Maestro flow exit code: %s\n- ANR assessment: not assessed\n", result, metadataStatus, installStatus, exitStatus)
	summary += fmt.Sprintf("- Framework readiness: `%s`\n", framework)
	for _, artifact := range []struct{ label, filename string }{
		{"Screenshot", "screenshot.png"},
		{"UI hierarchy", "hierarchy.xml"},
		{"Logcat", "logcat.txt"},
	} {
		status := "unavailable"
		if _, err := os.Stat(filepath.Join(evidence, artifact.filename)); err == nil {
			status = "collected"
		}
		summary += fmt.Sprintf("- %s: %s\n", artifact.label, status)
	}
	maestroStatus := "unavailable"
	entries, _ := os.ReadDir(filepath.Join(evidence, "maestro-artifacts"))
	for _, entry := range entries {
		switch entry.Name() {
		case "android-unicode-field-en-baseline.png", "android-unicode-field-en-baseline-state.txt":
			continue
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			maestroStatus = "collected"
			break
		}
	}
	summary += fmt.Sprintf("- Maestro-generated artifacts: %s\n", maestroStatus)
	return os.WriteFile(filepath.Join(evidence, "trial-summary.md"), []byte(summary), 0600)
}

func publishANRScreenshot(evidence string) error {
	dest := filepath.Join(evidence, "screenshot.png")
	staged := dest + ".unvalidated"
	input, err := os.Open(staged)
	if err != nil {
		return err
	}
	valid := pngcheck.Valid(input)
	if err := input.Close(); err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("invalid PNG in %s", staged)
	}
	return os.Rename(staged, dest)
}
