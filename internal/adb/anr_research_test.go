package adb

import (
	"context"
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
	"github.com/gkzz/droidctl/internal/researchanr"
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
	installDelay, ok := anrInstallDelay(os.Getenv("DROIDCTL_ANR_INSTALL_DELAY_SECONDS"))
	if !ok || (bootOnly && installDelay != 0) {
		t.Fatal("expected install delay 0, 5, 10, 15 or 30 seconds, and 0 for boot-only trials")
	}
	rebootAfterBoot := os.Getenv("DROIDCTL_ANR_REBOOT_AFTER_BOOT") == "true"
	observeFramework := os.Getenv("DROIDCTL_ANR_OBSERVE_FRAMEWORK") == "true"
	if observeFramework && !bootOnly {
		t.Fatal("DROIDCTL_ANR_OBSERVE_FRAMEWORK requires a boot-only trial")
	}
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
	memory := os.Getenv("DROIDCTL_ANR_MEMORY_MB")
	options, ok = anrMemoryOptions(options, memory)
	if !ok {
		t.Fatal("DROIDCTL_ANR_MEMORY_MB must be default, 2048, or 4096")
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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	t.Cleanup(stop)
	trialBudget := 25 * time.Minute
	if rebootAfterBoot {
		trialBudget += 4 * time.Minute
	}
	deadline := time.Now().Add(trialBudget)
	if testDeadline, ok := t.Deadline(); ok && testDeadline.Add(-40*time.Second).Before(deadline) {
		deadline = testDeadline.Add(-40 * time.Second)
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	t.Cleanup(cancel)
	var monitor anrFrameworkMonitor
	trial := anrUnicodeTrial{evidence: evidence}
	observationStatus := "not_reached"
	rebootStatus := "disabled"
	if rebootAfterBoot {
		rebootStatus = "not_reached"
	}
	var watchdogSummaries []string
	var guestConfiguration string
	var observedFor time.Duration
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
		details := []string{"Emulator RAM argument: " + anrMemoryArgument(options), "Android reboot: " + rebootStatus}
		if guestConfiguration != "" {
			details = append(details, "`"+guestConfiguration+"`")
		}
		if observeFramework {
			details = append(details, fmt.Sprintf("Boot-only framework observation: `framework_observation_status=%s framework_observed_ms=%d %s`",
				observationStatus, observedFor.Milliseconds(), monitor.counts.logLine()))
		}
		details = append(details, watchdogSummaries...)
		if err := trial.writeSummary(result, frameworkStats.logLine(frameworkStatus, frameworkWait), details...); err != nil {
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
	startup := researchemulator.Startup{
		DelayADB:      os.Getenv("DROIDCTL_ANR_DELAY_ADB") == "true",
		BootAnimation: os.Getenv("DROIDCTL_ANR_BOOT_ANIMATION") == "true",
	}
	emulator := startup.Command("emulator", avd, options...)
	t.Logf("emulator arguments = %q", emulator.Args[1:])
	launched := time.Now()
	startResearchProcess(t, emulator)
	logs := anrTrialLogs{t: t, ctx: ctx, emulator: emulator.Process, evidence: evidence}
	defer func() { watchdogSummaries = logs.finish() }()
	coldBootDeadline := time.Now().Add(10 * time.Minute)
	firstTransport := waitForResearchDevice(t, ctx, "ANR trial connect", time.Until(coldBootDeadline), false)
	t.Logf("Cold boot: adb_device_ms=%d", time.Since(launched).Milliseconds())
	logs.start(firstTransport, "cold-boot")
	id := waitForResearchDevice(t, ctx, "ANR trial boot", time.Until(coldBootDeadline), true)
	defer func() {
		guestConfiguration = readANRGuestConfiguration(ctx, id, evidence, os.Getenv("DROIDCTL_ANR_EXPECTED_PAGE_SIZE"))
		t.Log(guestConfiguration)
	}()
	bootReady := time.Now()
	t.Logf("Cold boot: boot_completed_ms=%d", bootReady.Sub(launched).Milliseconds())
	if id != firstTransport {
		logs.start(id, "cold-boot-reconnected")
	}
	if rebootAfterBoot {
		rebootStatus = "failed"
		before, err := readANRGuestBoot(ctx, emulator.Process)
		if err != nil || before.transport != id || before.bootID == "" || !before.ready {
			t.Fatal("Could not verify the original Android boot for the reboot trial.")
		}
		if err := recordANRBoot(t, evidence, "before", before); err != nil {
			t.Fatal("record Android boot before reboot:", err)
		}
		rebootCtx, cancelReboot := context.WithTimeout(ctx, 3*time.Minute)
		after, err := rebootANRGuest(rebootCtx, time.Second, before,
			func(ctx context.Context, _ uint64) error { return sendANRGuestReboot(ctx, emulator.Process, before) },
			func(ctx context.Context) (anrGuestBoot, error) { return readANRGuestBoot(ctx, emulator.Process) },
			func(guest anrGuestBoot) { logs.start(guest.transport, "reboot") },
		)
		cancelReboot()
		if err != nil {
			t.Fatal("Android reboot trial:", err)
		}
		id, bootReady = after.transport, after.readyAt
		if err := verifyFrameworkTransport(ctx, id); err != nil {
			t.Fatal("Verify dedicated AVD after Android reboot:", err)
		}
		if readANRBootID(ctx, id) != after.bootID {
			t.Fatal("Android boot identity changed after reboot verification.")
		}
		if err := recordANRBoot(t, evidence, "after", after); err != nil {
			t.Fatal("record Android boot after reboot:", err)
		}
		rebootStatus = "verified (boot ID changed)"
	}
	monitor = anrFrameworkMonitor{observing: observeFramework, emulator: emulator.Process, transport: id, evidence: evidence, bootReady: bootReady, snapshotRecent: logs.snapshotRecent}
	var readinessErr error
	if waitForFramework {
		started := time.Now()
		frameworkStats, readinessErr = monitor.wait(ctx)
		frameworkWait = time.Since(started)
		frameworkStatus = strconv.FormatBool(readinessErr == nil)
	}
	t.Log(frameworkStats.logLine(frameworkStatus, frameworkWait))
	if observeFramework && (readinessErr == nil || errors.Is(readinessErr, context.DeadlineExceeded)) && ctx.Err() == nil {
		const observationWindow = researchanr.ObservationWindow
		err := monitor.observe(ctx, bootReady.Add(observationWindow))
		observationStatus = "complete"
		observedFor = min(time.Since(bootReady), observationWindow)
		t.Log(monitor.counts.logLine())
		if err != nil {
			observationStatus = "failed"
			t.Errorf("Boot-only framework observation: %v", err)
		}
	}
	if readinessErr != nil {
		if errors.Is(readinessErr, context.DeadlineExceeded) {
			t.Fatal("Framework readiness timed out.")
		}
		t.Fatalf("Framework readiness failed: %v", readinessErr)
	}
	if bootOnly {
		t.Log("Boot-only trial reached Android boot readiness")
		return
	}

	trial = anrUnicodeTrial{
		endpoint: endpoint, checkout: os.Getenv("DROIDCTL_MAESTRO_CHECKOUT"), evidence: evidence,
		transport: id, bootReady: bootReady, installDelay: installDelay, lastPID: monitor.counts.lastPID, output: os.Stdout,
	}
	var trialErr error
	if status := trial.run(ctx); status != 0 {
		trialErr = fmt.Errorf("exit status %d", status)
	}
	if trialErr != nil {
		t.Errorf("ANR trial: %v", trialErr)
	}
	if state, _ := os.ReadFile(filepath.Join(evidence, "apk-install-status")); strings.TrimSpace(string(state)) == "failed" {
		files := anrWatchdogSnapshot(evidence, "install_failure")
		recent := filepath.Join(evidence, "framework-install_failure-recovery-context.log")
		if logs.snapshotRecent(recent) == nil {
			files = append(files, recent)
		}
		line := classifyANRWatchdog(ctx, "install_failure", files...)
		t.Log(line)
		logs.snapshotSummary = line
	}
	err = publishANRScreenshot(evidence)
	if err == nil {
		t.Log("Captured screenshot.png")
	} else if trialErr == nil || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("capture screenshot: %v", err)
	}
}

type anrTrialLogs struct {
	t               *testing.T
	ctx             context.Context
	emulator        *os.Process
	evidence        string
	transport       uint64
	captures        []anrTrialLog
	snapshotSummary string
}

type anrTrialLog struct {
	phase string
	*anrLogCapture
}

func (l *anrTrialLogs) snapshotRecent(filename string) error {
	if len(l.captures) == 0 || l.captures[len(l.captures)-1].anrLogCapture == nil {
		return errors.New("private log capture is unavailable")
	}
	return l.captures[len(l.captures)-1].snapshotRecent(filename)
}

func (l *anrTrialLogs) start(id uint64, phase string) {
	if len(l.captures) > 0 {
		capture := l.captures[len(l.captures)-1]
		if capture.anrLogCapture != nil {
			_ = capture.stop()
		}
	}
	l.transport = 0
	if l.emulator.Signal(syscall.Signal(0)) != nil || verifyFrameworkTransport(l.ctx, id) != nil {
		l.t.Logf("Watchdog log capture %s: transport=unavailable", phase)
		l.captures = append(l.captures, anrTrialLog{phase: phase})
		return
	}
	l.transport = id
	capture, err := startANRLogCapture(l.ctx, id, l.evidence, phase)
	if err != nil {
		l.t.Logf("Watchdog log capture %s: start=unavailable", phase)
	}
	l.captures = append(l.captures, anrTrialLog{phase: phase, anrLogCapture: capture})
}

func (l *anrTrialLogs) transportReady() bool {
	return l.transport != 0 && l.emulator.Signal(syscall.Signal(0)) == nil && verifyFrameworkTransport(l.ctx, l.transport) == nil
}

func (l *anrTrialLogs) finish() []string {
	dropbox := anrDropBoxResult{status: "unavailable"}
	if l.transportReady() {
		dropbox = recordANRWatchdogDropBoxResult(l.ctx, l.transport, l.evidence, "final")
	}
	var summaries []string
	for _, capture := range l.captures {
		var files []string
		partial := false
		if capture.anrLogCapture != nil {
			stopErr := capture.stop()
			partial = stopErr != nil || capture.writer.wasTruncated() || capture.events == nil || capture.events.writer.destination.wasTruncated()
			status := capture.statusLine()
			l.t.Log(status)
			summaries = append(summaries, "`"+status+"`")
			for _, file := range []string{capture.filename, capture.eventFilename} {
				if info, err := os.Stat(file); err == nil && info.Size() > 0 {
					files = append(files, file)
				}
			}
		}
		events := ""
		if capture.anrLogCapture != nil {
			events = capture.eventFilename
		}
		graphics := renderEvidence(capture.phase, partial, events)
		l.t.Log(graphics)
		summaries = append(summaries, "`"+graphics+"`")
		line := researchanr.ClassifyWatchdogCapture(capture.phase, partial, files...)
		l.t.Log(line)
		summaries = append(summaries, "`"+line+"`")
	}
	if os.Getenv("DROIDCTL_ANR_FLOW") == "wikipedia" && os.Getenv("DROIDCTL_ANR_BOOT_ONLY") != "true" && l.transportReady() {
		stack := systemUIStack(l.ctx, l.transport, l.evidence)
		l.t.Log(stack)
		summaries = append(summaries, "`"+stack+"`")
	}
	if l.snapshotSummary != "" {
		summaries = append(summaries, "`"+l.snapshotSummary+"`")
	}
	status := "Watchdog DropBox: status=" + dropbox.status
	l.t.Log(status)
	summaries = append(summaries, "`"+status+"`")
	line := classifyANRWatchdog(context.WithoutCancel(l.ctx), "dropbox", dropbox.filename)
	l.t.Log(line)
	return append(summaries, "`"+line+"`")
}

func classifyANRWatchdog(parent context.Context, phase string, files ...string) string {
	if parent.Err() != nil {
		return "Watchdog evidence: phase=" + phase + " source=unavailable"
	}
	return researchanr.ClassifyWatchdog(phase, files...)
}

func anrWatchdogSnapshot(evidence, phase string) []string {
	files := make([]string, 0, 4)
	for _, buffer := range []string{"main", "system", "crash", "events"} {
		files = append(files, filepath.Join(evidence, "framework-"+phase+"-"+buffer+"-markers.stdout.log"))
	}
	return files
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

func anrMemoryOptions(options []string, memory string) ([]string, bool) {
	switch memory {
	case "", "default":
		return options, true
	case "2048", "4096":
		for i, option := range options {
			if option == "-memory" {
				options[i+1] = memory
				return options, true
			}
		}
		return append(options, "-memory", memory), true
	default:
		return nil, false
	}
}

func anrMemoryArgument(options []string) string {
	for i, option := range options {
		if option == "-memory" {
			return options[i+1] + " MB"
		}
	}
	return "AVD default"
}

func runANRProcess(cmd *exec.Cmd, grace time.Duration) error {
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
	return errors.Join(waitErr, killANRProcessGroup(cmd.Process.Pid))
}

func killANRProcessGroup(group int) error {
	err := syscall.Kill(-group, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

func (trial *anrUnicodeTrial) writeSummary(result, framework string, details ...string) error {
	if trial.installTiming != "" {
		details = append(details, "`"+trial.installTiming+"`")
	}
	if trial.cpuPressure.status != "" {
		details = append(details, "`"+trial.cpuPressure.logLine()+"`")
	}
	if trial.firstAttemptTiming != "" {
		label := "Unicode"
		if flow, _ := selectedANRFlow(); flow.name == "wikipedia" {
			label = "Wikipedia"
		}
		details = append(details, label+" first attempt: `"+trial.firstAttemptTiming+"`")
	}
	return writeANRTrialSummary(trial.evidence, result, trial.metadataResult, framework, details...)
}

func writeANRTrialSummary(evidence, result string, metadata anrMetadataResult, framework string, details ...string) error {
	exitStatus := "unavailable"
	if raw, err := os.ReadFile(filepath.Join(evidence, "maestro-exit-code")); err == nil {
		if code, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 8); err == nil {
			exitStatus = strconv.FormatUint(code, 10)
		}
	}
	metadataStatus := "not reached"
	switch metadata.status {
	case "complete", "partial", "unavailable":
		metadataStatus = metadata.status
	}
	installStatus := "not reached"
	if raw, err := os.ReadFile(filepath.Join(evidence, "apk-install-status")); err == nil {
		switch strings.TrimSpace(string(raw)) {
		case "succeeded", "failed":
			installStatus = strings.TrimSpace(string(raw))
		}
	}
	summary := fmt.Sprintf("### Android ANR trial\n\n- Trial: %s\n- Metadata completeness: %s\n- APK install: %s\n- Maestro flow exit code: %s\n", result, metadataStatus, installStatus, exitStatus)
	if metadata.saveFailed {
		summary += "- Metadata evidence save: failed\n"
	}
	if exitStatus != "unavailable" && exitStatus != "0" {
		post := postFlowANR(evidence)
		markers := fmt.Sprintf("maestro_failure=%s pixel_launcher_anr=%s system_ui_anr=%s", maestroFailure(evidence), post.marker("Pixel Launcher"), post.marker("System UI"))
		fmt.Println(markers)
		shot, marker := failedStepEvidence(evidence)
		step := fmt.Sprintf("step_screenshot=%s step_pixel_launcher_anr=%s step_system_ui_anr=%s", shot, marker.marker("Pixel Launcher"), marker.marker("System UI"))
		fmt.Println(step)
		summary += "- Maestro failed step: `" + step + "`\n"
		summary += "- Post-flow evidence: `" + markers + "`\n"
	}
	summary += fmt.Sprintf("- Framework readiness: `%s`\n", framework)
	for _, detail := range details {
		summary += "- " + detail + "\n"
	}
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
	artifacts := filepath.Join(evidence, "maestro-artifacts")
	if info, err := os.Lstat(filepath.Join(artifacts, "android/commands.json")); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		maestroStatus = "collected"
	}
	entries, _ := os.ReadDir(artifacts)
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
