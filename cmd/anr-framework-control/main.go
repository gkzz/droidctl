package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gkzz/droidctl/internal/researchanr"
)

const (
	adbPort         = "15037"
	serial          = "emulator-5554"
	maxCaptureBytes = 1 << 20
	maxLogcatBytes  = 8 << 20
)

var (
	avdNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)
	imagePattern   = regexp.MustCompile(`^system-images;android-[0-9.]+;[a-zA-Z0-9_-]+;x86_64$`)
	versionPattern = regexp.MustCompile(`^[0-9]+([.][0-9]+)*(-[0-9]+)?$`)
	profilePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)
)

type config struct {
	evidence         string
	avd              string
	image            string
	expectedPageSize string
	androidHome      string
	avdHome          string
	sdkmanager       string
	bootAnimation    bool
	delayADB         bool
}

func readConfig() (config, error) {
	cfg := config{
		evidence:         os.Getenv("DROIDCTL_ANR_EVIDENCE"),
		avd:              os.Getenv("DROIDCTL_ANR_AVD"),
		image:            os.Getenv("IMAGE"),
		expectedPageSize: os.Getenv("DROIDCTL_ANR_EXPECTED_PAGE_SIZE"),
		androidHome:      os.Getenv("ANDROID_HOME"),
		avdHome:          os.Getenv("ANDROID_AVD_HOME"),
		sdkmanager:       os.Getenv("DROIDCTL_ANR_SDKMANAGER"),
		bootAnimation:    os.Getenv("DROIDCTL_ANR_BOOT_ANIMATION") == "true",
		delayADB:         os.Getenv("DROIDCTL_ANR_DELAY_ADB") == "true",
	}
	if cfg.sdkmanager == "" {
		cfg.sdkmanager = filepath.Join(cfg.androidHome, "cmdline-tools", "latest", "bin", "sdkmanager")
	}
	switch {
	case !filepath.IsAbs(cfg.evidence):
		return config{}, errors.New("evidence path must be absolute")
	case !avdNamePattern.MatchString(cfg.avd):
		return config{}, errors.New("invalid AVD name")
	case !imagePattern.MatchString(cfg.image):
		return config{}, errors.New("invalid Android system image")
	case cfg.expectedPageSize != "4096" && cfg.expectedPageSize != "16384":
		return config{}, errors.New("invalid expected page size")
	case cfg.androidHome == "" || cfg.avdHome == "":
		return config{}, errors.New("ANDROID_HOME and ANDROID_AVD_HOME are required")
	}
	if _, err := os.Lstat(cfg.evidence); err == nil {
		return config{}, errors.New("evidence path already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return config{}, fmt.Errorf("inspect evidence path: %w", err)
	}
	return cfg, nil
}

type guestMetadata struct {
	BuildID, Fingerprint, ABI, Locale, QEMU string
	Display, Density, PageSize              string
}

func main() {
	os.Exit(run())
}

func run() int {
	cfg, err := readConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := os.Mkdir(cfg.evidence, 0700); err != nil {
		fmt.Fprintf(os.Stderr, "create evidence directory: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	deadline := time.Now().Add(15 * time.Minute)
	trial := newTrial(ctx, cfg, deadline)
	defer trial.cleanup()
	if err := trial.execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if ctx.Err() != nil {
			return 130
		}
		return 1
	}
	return trial.trialStatus
}

type trial struct {
	coverage                                                researchanr.ObservationCoverage
	pmUnobserved                                            int
	lastPID                                                 string
	ctx                                                     context.Context
	cfg                                                     config
	started                                                 time.Time
	deadline                                                time.Time
	adbPath                                                 string
	emulatorPath                                            string
	imageDir                                                string
	imageRevision, sdkRevision, emulatorVersion, adbVersion string
	profile, avdDisplay                                     string
	transport                                               string
	samples, pidChanges, pidUnavailable, pmFailures         int
	trialStatus                                             int
	observationStatus                                       int
	observationResult                                       string
	pageSize                                                string
	pageMatch                                               string
	metadata                                                guestMetadata
	logcat                                                  *ownedProcess
	emulator                                                *ownedProcess
	adbServer                                               *ownedProcess
	classifications                                         []string
	bootReady                                               time.Time
	observationSeconds                                      int
}

type ownedProcess struct {
	cmd       *exec.Cmd
	stdout    *os.File
	stderr    *os.File
	truncated *atomic.Bool
	done      chan struct{}
}

func newTrial(ctx context.Context, cfg config, deadline time.Time) *trial {
	imageDir := strings.ReplaceAll(cfg.image, ";", string(filepath.Separator))
	return &trial{
		ctx: ctx, cfg: cfg, started: time.Now(), deadline: deadline,
		adbPath:           filepath.Join(cfg.androidHome, "platform-tools", "adb"),
		emulatorPath:      filepath.Join(cfg.androidHome, "emulator", "emulator"),
		imageDir:          filepath.Join(cfg.androidHome, imageDir),
		observationResult: "not_started", trialStatus: 125, pageSize: "unavailable", pageMatch: "unavailable",
	}
}

func (t *trial) execute() error {
	if err := t.verifyConfiguration(); err != nil {
		return err
	}
	if err := t.startADBServer(); err != nil {
		return err
	}
	if err := t.recordHostMetadata(); err != nil {
		return err
	}
	if err := t.startEmulator(); err != nil {
		return err
	}
	if err := t.waitForDevice(); err != nil {
		return err
	}
	if err := t.startLogcat(); err != nil {
		return err
	}
	if err := t.waitForBoot(); err != nil {
		return err
	}
	t.observeFramework()
	partial := t.captureFinalLogcat()
	stopOwned(t.logcat)
	t.classify("final", partial, "framework-control-logcat.log", "framework-control-final-logcat.log")
	t.collectGuestMetadata()
	t.finishObservation()
	fmt.Printf("Framework control result: backend=adb_cli expected_page_size=%s actual_page_size=%s boot_only=true samples=%d system_server_pid_changes=%d system_server_pid_unavailable=%d pm_probe_failures=%d observation_status=%s observation_seconds=%d pm_probe_unobserved=%d %s\n",
		t.cfg.expectedPageSize, t.pageSize, t.samples, t.pidChanges, t.pidUnavailable, t.pmFailures, t.observationResult, t.observationSeconds, t.pmUnobserved, t.coverage)
	return nil
}

func (t *trial) verifyConfiguration() error {
	for _, path := range []string{t.adbPath, t.emulatorPath, filepath.Join(t.imageDir, "source.properties"), filepath.Join(t.cfg.avdHome, t.cfg.avd+".avd", "config.ini")} {
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("required emulator file unavailable: %s", filepath.Base(path))
		}
	}
	avdDir := filepath.Join(t.cfg.avdHome, t.cfg.avd+".avd")
	configValues, err := readINI(filepath.Join(avdDir, "config.ini"))
	if err != nil {
		return fmt.Errorf("read AVD config: %w", err)
	}
	if configValues["disk.dataPartition.size"] != "8192M" {
		return errors.New("AVD data partition must be configured to 8192M")
	}
	imagePath, err := filepath.EvalSymlinks(t.imageDir)
	if err != nil {
		return fmt.Errorf("resolve requested system image: %w", err)
	}
	configuredImage := configValues["image.sysdir.1"]
	if !filepath.IsAbs(configuredImage) {
		configuredImage = filepath.Join(t.cfg.androidHome, configuredImage)
	}
	configuredImage, err = filepath.EvalSymlinks(configuredImage)
	if err != nil || configuredImage != imagePath {
		return errors.New("AVD system image does not match the requested SDK image")
	}
	for _, name := range []string{"userdata-qemu.img", "userdata-qemu.img.qcow2"} {
		if _, err := os.Lstat(filepath.Join(avdDir, name)); err == nil {
			return errors.New("standalone control requires a fresh AVD without a runtime userdata image")
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect AVD userdata image: %w", err)
		}
	}
	properties, err := readINI(filepath.Join(t.imageDir, "source.properties"))
	if err != nil {
		return fmt.Errorf("read image revision: %w", err)
	}
	t.imageRevision = safeVersion(properties["Pkg.Revision"])
	t.profile = configValues["hw.device.name"]
	if !profilePattern.MatchString(t.profile) {
		t.profile = "unknown"
	}
	width, height, density := configValues["hw.lcd.width"], configValues["hw.lcd.height"], configValues["hw.lcd.density"]
	if digits(width) && digits(height) && digits(density) {
		t.avdDisplay = width + "x" + height + "@" + density
	} else {
		t.avdDisplay = "unknown"
	}
	return nil
}

func readINI(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	values := make(map[string]string)
	scanner := bufio.NewScanner(io.LimitReader(file, 1<<20))
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), "=")
		if ok {
			values[key] = value
		}
	}
	return values, errors.Join(scanner.Err(), file.Close())
}

func (t *trial) startADBServer() error {
	if connection, err := net.DialTimeout("tcp", "127.0.0.1:"+adbPort, 2*time.Second); err == nil {
		if err := connection.Close(); err != nil {
			return fmt.Errorf("close occupied ADB port probe: %w", err)
		}
		return errors.New("standalone ADB port is occupied")
	}
	if _, err := exec.LookPath("ss"); err != nil {
		return errors.New("ss is required to verify private ADB listener ownership")
	}
	env := append(os.Environ(), "ANDROID_ADB_SERVER_PORT="+adbPort, "ANDROID_ADB_SERVER_ADDRESS=127.0.0.1", "ADB_SERVER_SOCKET=tcp:127.0.0.1:"+adbPort, "ADB_MDNS_AUTO_CONNECT=")
	process, err := t.startOwned("framework-control-adb-server", t.adbPath, []string{"-L", "tcp:" + adbPort, "server", "nodaemon"}, env, maxCaptureBytes)
	if err != nil {
		return err
	}
	t.adbServer = process
	listenerDeadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(listenerDeadline) {
		if err := t.ctx.Err(); err != nil {
			return err
		}
		if !process.alive() {
			return errors.New("owned ADB server exited")
		}
		output, _ := t.command(t.ctx, 3*time.Second, "framework-control-listener", "ss", "-H", "-ltnp", "sport = :"+adbPort)
		if listenerBelongsTo(output, process.cmd.Process.Pid) {
			break
		}
		if err := waitForRetry(t.ctx, 200*time.Millisecond); err != nil {
			return err
		}
	}
	if output, _ := t.command(t.ctx, 3*time.Second, "framework-control-listener-final", "ss", "-H", "-ltnp", "sport = :"+adbPort); !listenerBelongsTo(output, process.cmd.Process.Pid) {
		return errors.New("could not verify the owned loopback ADB listener")
	}
	serverDeadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(serverDeadline) {
		if err := t.ctx.Err(); err != nil {
			return err
		}
		if !process.alive() {
			return errors.New("owned ADB server exited")
		}
		devices, err := t.adb(t.ctx, 5*time.Second, "framework-control-devices", "devices", "-l")
		if err == nil {
			if deviceCount(devices) != 0 {
				return errors.New("owned ADB server already has a device")
			}
			return nil
		}
		if err := waitForRetry(t.ctx, 200*time.Millisecond); err != nil {
			return err
		}
	}
	return errors.New("owned ADB server did not start")
}

func listenerBelongsTo(output string, pid int) bool {
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "127.0.0.1:"+adbPort) && strings.Contains(line, fmt.Sprintf("pid=%d,", pid)) {
			return true
		}
	}
	return false
}

func (t *trial) recordHostMetadata() error {
	version, _ := t.command(t.ctx, 10*time.Second, "framework-control-emulator-version", t.emulatorPath, "-version")
	t.emulatorVersion = safeVersion(parseVersionLine(version, "Android emulator version "))
	adbVersion, _ := t.adb(t.ctx, 10*time.Second, "framework-control-adb-version", "version")
	t.adbVersion = safeVersion(parseVersionLine(adbVersion, "Version "))
	sdk, _ := t.command(t.ctx, 10*time.Second, "framework-control-sdk-installed", t.cfg.sdkmanager, "--list_installed")
	t.sdkRevision = safeVersion(parseSDKRevision(sdk, t.cfg.image))
	fmt.Printf("Framework control host: backend=adb_cli image=%s image_revision=%s sdk_revision=%s emulator_version=%s adb_version=%s avd_profile=%s avd_display_config=%s expected_page_size=%s\n", t.cfg.image, t.imageRevision, t.sdkRevision, t.emulatorVersion, t.adbVersion, t.profile, t.avdDisplay, t.cfg.expectedPageSize)
	return nil
}

func (t *trial) startEmulator() error {
	args := []string{"-avd", t.cfg.avd, "-port", "5554", "-no-window", "-no-audio", "-no-snapshot"}
	if !t.cfg.bootAnimation {
		args = append(args, "-no-boot-anim")
	}
	if t.cfg.delayADB {
		args = append(args, "-delay-adb")
	}
	args = append(args, "-accel", "on", "-gpu", "swiftshader", "-cores", "4", "-memory", "4096")
	process, err := t.startOwned("framework-control-emulator", t.emulatorPath, args, isolatedADBEnv(os.Environ()), maxCaptureBytes)
	if err != nil {
		return err
	}
	t.emulator = process
	return nil
}

func waitForRetry(ctx context.Context, interval time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(interval):
		return nil
	}
}

func (t *trial) waitForDevice() error {
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) && time.Now().Before(t.deadline) {
		if err := t.ctx.Err(); err != nil {
			return err
		}
		if !t.emulator.alive() {
			return errors.New("owned Emulator exited before boot")
		}
		output, err := t.adb(t.ctx, 5*time.Second, "framework-control-devices", "devices", "-l")
		if err == nil {
			id := readDeviceTransport(strings.NewReader(output), serial)
			if id != "" {
				t.transport = id
				return nil
			}
		}
		if err := waitForRetry(t.ctx, time.Second); err != nil {
			return err
		}
	}
	return errors.New("expected Emulator did not connect")
}

func readDeviceTransport(reader io.Reader, expected string) string {
	scanner := bufio.NewScanner(reader)
	devices := 0
	transport := ""
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 || fields[0] == "List" {
			continue
		}
		devices++
		if fields[0] != expected || fields[1] != "device" {
			continue
		}
		for _, field := range fields[2:] {
			key, value, ok := strings.Cut(field, ":")
			if ok && key == "transport_id" && digits(value) && value != "0" {
				if transport != "" {
					return ""
				}
				transport = value
			}
		}
	}
	if devices != 1 {
		return ""
	}
	return transport
}

func (t *trial) verifyTarget() error {
	output, err := t.adb(t.ctx, 5*time.Second, "framework-control-devices", "devices", "-l")
	if err != nil {
		return err
	}
	if readDeviceTransport(strings.NewReader(output), serial) != t.transport {
		return errors.New("dedicated serial and transport verification failed")
	}
	return nil
}

func (t *trial) adb(parent context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	if t.adbServer == nil || !t.adbServer.alive() {
		return "", errors.New("owned ADB server exited")
	}
	adbArgs := []string{"-H", "127.0.0.1", "-P", adbPort}
	if t.transport != "" && name != "framework-control-devices" {
		adbArgs = append(adbArgs, "-t", t.transport)
	}
	return t.command(parent, timeout, name, t.adbPath, append(adbArgs, args...)...)
}

func (t *trial) command(parent context.Context, timeout time.Duration, name, binary string, args ...string) (output string, commandErr error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	stdout, err := t.createEvidence(name + ".log")
	if err != nil {
		return "", err
	}
	stderr, err := t.createEvidence(name + ".stderr.log")
	if err != nil {
		return "", errors.Join(err, stdout.Close())
	}
	defer func() { commandErr = errors.Join(commandErr, stdout.Close(), stderr.Close()) }()
	var outCapture, errCapture cappedWriter
	outTruncated, stderrTruncated := &atomic.Bool{}, &atomic.Bool{}
	outCapture.writer, outCapture.limit = stdout, maxCaptureBytes
	outCapture.truncated = outTruncated
	errCapture.writer, errCapture.limit = stderr, maxCaptureBytes
	errCapture.truncated = stderrTruncated
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdout, cmd.Stderr = &outCapture, &errCapture
	cmd.WaitDelay = 100 * time.Millisecond
	cmd.Env = os.Environ()
	if binary == t.adbPath {
		cmd.Env = isolatedADBEnv(cmd.Env)
	}
	if err := cmd.Run(); err != nil {
		output, readErr := readCapture(stdout)
		return output, errors.Join(err, readErr)
	}
	output, err = readCapture(stdout)
	if err != nil {
		return output, err
	}
	if outTruncated.Load() {
		return output, errors.New("ADB probe output truncated")
	}
	return output, nil
}

func isolatedADBEnv(environment []string) []string {
	filtered := make([]string, 0, len(environment)+4)
	for _, entry := range environment {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "ANDROID_ADB_SERVER_PORT", "ANDROID_ADB_SERVER_ADDRESS", "ADB_SERVER_SOCKET", "ADB_MDNS_AUTO_CONNECT":
			continue
		default:
			filtered = append(filtered, entry)
		}
	}
	return append(filtered,
		"ANDROID_ADB_SERVER_PORT="+adbPort,
		"ANDROID_ADB_SERVER_ADDRESS=127.0.0.1",
		"ADB_SERVER_SOCKET=tcp:127.0.0.1:"+adbPort,
		"ADB_MDNS_AUTO_CONNECT=",
	)
}

func (t *trial) startOwned(name, binary string, args, env []string, limit int64) (*ownedProcess, error) {
	stdout, err := t.createEvidence(name + ".stdout.log")
	if err != nil {
		return nil, err
	}
	stderr, err := t.createEvidence(name + ".stderr.log")
	if err != nil {
		return nil, errors.Join(err, stdout.Close())
	}
	stdoutTruncated, stderrTruncated := &atomic.Bool{}, &atomic.Bool{}
	cmd := exec.Command(binary, args...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, newCappedWriter(stdout, limit, stdoutTruncated), newCappedWriter(stderr, limit, stderrTruncated)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(fmt.Errorf("start %s: %w", name, err), stdout.Close(), stderr.Close())
	}
	process := &ownedProcess{cmd: cmd, stdout: stdout, stderr: stderr, truncated: stdoutTruncated, done: make(chan struct{})}
	go func() { defer close(process.done); _ = cmd.Wait() }()
	return process, nil
}

func (p *ownedProcess) alive() bool {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
	}
	err := p.cmd.Process.Signal(syscall.Signal(0))
	return err == nil
}

func (t *trial) startLogcat() error {
	if t.adbServer == nil || !t.adbServer.alive() {
		return errors.New("owned ADB server exited")
	}
	if err := t.verifyTarget(); err != nil {
		return err
	}
	stdout, err := t.createEvidence("framework-control-logcat.log")
	if err != nil {
		return err
	}
	stderr, err := t.createEvidence("framework-control-logcat.stderr.log")
	if err != nil {
		return errors.Join(err, stdout.Close())
	}
	truncated, stderrTruncated := &atomic.Bool{}, &atomic.Bool{}
	args := []string{"-H", "127.0.0.1", "-P", adbPort, "-t", t.transport, "logcat", "-b", "main", "-b", "system", "-b", "crash", "-b", "events", "-v", "threadtime", "-v", "year", "-v", "UTC"}
	cmd := exec.Command(t.adbPath, args...)
	cmd.Env = isolatedADBEnv(os.Environ())
	cmd.Stdout, cmd.Stderr = newCappedWriter(stdout, maxLogcatBytes, truncated), newCappedWriter(stderr, maxCaptureBytes, stderrTruncated)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return errors.Join(fmt.Errorf("start logcat: %w", err), stdout.Close(), stderr.Close())
	}
	process := &ownedProcess{cmd: cmd, stdout: stdout, stderr: stderr, truncated: truncated, done: make(chan struct{})}
	t.logcat = process
	go func() { defer close(process.done); _ = cmd.Wait() }()
	return nil
}

func (t *trial) waitForBoot() error {
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) && time.Now().Before(t.deadline) {
		if err := t.ctx.Err(); err != nil {
			return err
		}
		if !t.emulator.alive() {
			return errors.New("owned Emulator exited during boot")
		}
		if err := t.verifyTarget(); err == nil {
			output, probeErr := t.captureGuest("boot-completed", "getprop sys.boot_completed", 5*time.Second)
			if probeErr == nil && strings.TrimSpace(output) == "1" {
				t.bootReady = time.Now()
				fmt.Printf("Framework control boot: serial=%s transport_id=%s boot_completed=1\n", serial, t.transport)
				return nil
			}
		}
		if err := waitForRetry(t.ctx, time.Second); err != nil {
			return err
		}
	}
	return errors.New("Android boot completion was not observed")
}

func (t *trial) captureGuest(name, command string, timeout time.Duration) (string, error) {
	return t.adb(t.ctx, timeout, "framework-control-"+name, "shell", command)
}

func (t *trial) observeFramework() {
	started := t.bootReady
	end := t.bootReady.Add(researchanr.ObservationWindow)
	next := researchanr.SampleTime(t.bootReady, 0)
	parent := t.ctx
	if t.deadline.Before(end) {
		end = t.deadline
	}
	window, cancel := context.WithDeadline(parent, end)
	t.ctx = window
	defer func() {
		t.ctx = parent
		cancel()
	}()
	transportLost := false
	for time.Now().Before(end) && time.Now().Before(t.deadline) && t.ctx.Err() == nil {
		if delay := time.Until(next); delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-t.ctx.Done():
				timer.Stop()
				break
			}
		}
		if !time.Now().Before(end) || !time.Now().Before(t.deadline) || t.ctx.Err() != nil {
			break
		}
		phase := fmt.Sprintf("sample-%03d", t.samples+1)
		if !t.emulator.alive() || t.verifyTarget() != nil {
			fmt.Printf("Framework control transport unavailable: phase=%s\n", phase)
			transportLost = window.Err() == nil
			break
		}
		started := time.Now()
		t.samples++
		type probe struct {
			output      string
			err         error
			interrupted bool
		}
		health := make(chan probe, 1)
		pm := make(chan probe, 1)
		go func() {
			output, err := t.captureGuest(phase+"-health", "printf 'PID_BEGIN\\n'; pidof system_server 2>/dev/null || true; printf '\\nMEMINFO_BEGIN\\n'; cat /proc/meminfo || true; printf 'MEMINFO_END\\n'", researchanr.ProbeTimeout)
			health <- probe{output, err, err != nil && window.Err() != nil}
		}()
		go func() {
			output, err := t.captureGuest(phase+"-pm", "pm path android", researchanr.ProbeTimeout)
			pm <- probe{output, err, err != nil && window.Err() != nil}
		}()
		healthResult, pmResult := <-health, <-pm
		t.coverage.Record(t.bootReady, t.samples-1, started, healthResult.interrupted || pmResult.interrupted)
		pid, memory := parseHealth(healthResult.output)
		pmStatus := t.recordPM(pmResult.output, pmResult.err, pmResult.interrupted)
		if healthResult.err != nil {
			pid = "unavailable"
			memory = [5]string{"unavailable", "unavailable", "unavailable", "unavailable", "unavailable"}
		}
		timeUTC := time.Now().UTC().Format("2006-01-02T15:04:05Z")
		previousPID := t.lastPID
		fmt.Printf("Framework control sample: phase=%s time_utc=%s after_boot_seconds=%d pid=%s pm=%s mem_total_kib=%s mem_available_kib=%s mem_free_kib=%s swap_total_kib=%s swap_free_kib=%s\n", phase, timeUTC, int(time.Since(t.bootReady).Seconds()), pid, pmStatus, memory[0], memory[1], memory[2], memory[3], memory[4])
		if t.recordPID(pid) {
			fmt.Printf("Framework system_server PID transition: phase=%s time_utc=%s previous_pid=%s current_pid=%s\n", phase, timeUTC, previousPID, pid)
			snapshot := "framework-control-" + phase + "-pid-change"
			partial := t.captureLogcatSnapshot(snapshot)
			t.classify(phase, partial, snapshot+".log")
		}
		next = researchanr.SampleTime(t.bootReady, t.samples)
	}
	elapsed := observationElapsed(started, time.Now(), t.deadline)
	t.observationSeconds = int(elapsed.Seconds())
	t.observationResult, t.observationStatus = observationOutcome(elapsed, parent.Err() != nil, transportLost)
}

func (t *trial) recordPM(output string, err error, interrupted bool) string {
	if interrupted {
		t.pmUnobserved++
		return "interrupted"
	}
	path := strings.TrimSpace(output)
	if err == nil && strings.HasPrefix(path, "package:/") && len(path) > len("package:/") {
		return "responded"
	}
	t.pmFailures++
	if err != nil {
		return "unavailable"
	}
	return "unresponsive"
}

func (t *trial) recordPID(pid string) bool {
	if pid == "unavailable" {
		t.pidUnavailable++
		return false
	}
	changed := t.lastPID != "" && t.lastPID != pid
	if changed {
		t.pidChanges++
	}
	t.lastPID = pid
	return changed
}

func observationElapsed(started, ended, deadline time.Time) time.Duration {
	if deadline.Before(ended) {
		ended = deadline
	}
	elapsed := ended.Sub(started)
	if elapsed < 0 {
		return 0
	}
	return min(elapsed, researchanr.ObservationWindow)
}

func observationOutcome(elapsed time.Duration, interrupted, transportLost bool) (string, int) {
	switch {
	case interrupted:
		return "interrupted", 130
	case transportLost:
		return "transport_lost", 1
	case elapsed >= researchanr.ObservationWindow:
		return "completed", 0
	default:
		return "incomplete", 1
	}
}

func parseHealth(output string) (string, [5]string) {
	values := [5]string{"unavailable", "unavailable", "unavailable", "unavailable", "unavailable"}
	readingPID, readingMem := false, false
	pid := "unavailable"
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch line {
		case "PID_BEGIN":
			readingPID = true
			continue
		case "MEMINFO_BEGIN":
			readingPID = false
			readingMem = true
			continue
		case "MEMINFO_END":
			readingMem = false
			continue
		}
		if readingPID && pid == "unavailable" && digits(line) && line != "0" {
			pid = line
		}
		if readingMem {
			fields := strings.Fields(line)
			if len(fields) != 3 || strings.TrimSuffix(fields[2], "\r") != "kB" || !digits(strings.TrimSuffix(fields[1], "\r")) {
				continue
			}
			index, ok := map[string]int{"MemTotal:": 0, "MemAvailable:": 1, "MemFree:": 2, "SwapTotal:": 3, "SwapFree:": 4}[fields[0]]
			if !ok {
				continue
			}
			values[index] = fields[1]
		}
	}
	return pid, values
}

func (t *trial) captureLogcatSnapshot(name string) (partial bool) {
	if _, err := t.adb(t.ctx, 5*time.Second, name, "logcat", "-b", "main", "-b", "system", "-b", "crash", "-b", "events", "-d", "-t", "500", "-v", "threadtime", "-v", "year", "-v", "UTC"); err != nil {
		fmt.Fprintf(os.Stderr, "logcat snapshot unavailable: %s\n", name)
		return true
	}
	return false
}

func (t *trial) captureFinalLogcat() (partial bool) {
	if t.verifyTarget() == nil {
		return t.captureLogcatSnapshot("framework-control-final-logcat")
	}
	return true
}

func (t *trial) classify(phase string, partial bool, paths ...string) {
	full := make([]string, len(paths))
	for i, path := range paths {
		if !filepath.IsAbs(path) {
			full[i] = filepath.Join(t.cfg.evidence, path)
		} else {
			full[i] = path
		}
	}
	if phase == "final" && t.logcatStatus() == "capped" {
		partial = true
	}
	classification := researchanr.ClassifyWatchdogCapture(phase, partial, full...)
	if !strings.Contains(classification, "Watchdog evidence:") {
		classification = "Watchdog evidence: phase=" + phase + " source=unavailable causation=unconfirmed"
	}
	t.classifications = append(t.classifications, classification)
	if file, err := os.OpenFile(filepath.Join(t.cfg.evidence, "framework-control-watchdog-classifications.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600); err == nil {
		if _, err := fmt.Fprintln(file, classification); err != nil {
			fmt.Fprintln(os.Stderr, "could not write watchdog classification evidence")
		}
		if err := file.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "could not close watchdog classification evidence")
		}
	} else {
		fmt.Fprintln(os.Stderr, "could not open watchdog classification evidence")
	}
	fmt.Println(classification)
}

func (t *trial) collectGuestMetadata() {
	command := `printf "BUILD_ID_BEGIN\n"; getprop ro.build.id || true; printf "BUILD_ID_END\nFINGERPRINT_BEGIN\n"; getprop ro.build.fingerprint || true; printf "FINGERPRINT_END\nABI_BEGIN\n"; getprop ro.product.cpu.abi || true; printf "ABI_END\nLOCALE_BEGIN\n"; getprop persist.sys.locale || true; printf "LOCALE_END\nQEMU_BEGIN\n"; getprop ro.kernel.qemu || true; printf "QEMU_END\nDISPLAY_BEGIN\n"; wm size || true; printf "DISPLAY_END\nDENSITY_BEGIN\n"; wm density || true; printf "DENSITY_END\nPAGE_BEGIN\n"; getconf PAGE_SIZE || true; printf "PAGE_END\nBOOT_ID_BEGIN\n"; cat /proc/sys/kernel/random/boot_id || true; printf "BOOT_ID_END\n"`
	output, err := t.captureGuest("guest-metadata", command, 5*time.Second)
	if err != nil {
		return
	}
	t.metadata = parseGuestMetadata(strings.NewReader(output))
	t.pageSize = t.metadata.PageSize
	switch {
	case t.pageSize == t.cfg.expectedPageSize:
		t.pageMatch = "true"
	case t.pageSize == "unavailable":
		t.pageMatch = "unavailable"
	default:
		t.pageMatch = "false"
	}
}

func parseGuestMetadata(reader io.Reader) guestMetadata {
	values := make(map[string]string)
	var section string
	display, density := "", ""
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasSuffix(line, "_BEGIN") {
			section = strings.TrimSuffix(line, "_BEGIN")
			continue
		}
		if strings.HasSuffix(line, "_END") {
			section = ""
			continue
		}
		if section != "" {
			values[section] = line
		}
		if section == "DISPLAY" {
			if strings.HasPrefix(line, "Override size: ") {
				display = strings.TrimPrefix(line, "Override size: ")
			}
			if display == "" && strings.HasPrefix(line, "Physical size: ") {
				display = strings.TrimPrefix(line, "Physical size: ")
			}
		}
		if section == "DENSITY" {
			if strings.HasPrefix(line, "Override density: ") {
				density = strings.TrimPrefix(line, "Override density: ")
			}
			if density == "" && strings.HasPrefix(line, "Physical density: ") {
				density = strings.TrimPrefix(line, "Physical density: ")
			}
		}
	}
	metadata := guestMetadata{
		BuildID:     safeText(values["BUILD_ID"], 64, `^[A-Za-z0-9._-]+$`),
		Fingerprint: safeText(values["FINGERPRINT"], 200, `^[A-Za-z0-9._:/-]+$`),
		ABI:         safeText(values["ABI"], 64, `^[A-Za-z0-9._-]+$`),
		Locale:      safeText(values["LOCALE"], 64, `^[A-Za-z0-9_.@-]+$`),
		QEMU:        safeText(values["QEMU"], 3, `^[0-9]+$`),
		Display:     safeText(display, 20, `^[0-9]+x[0-9]+$`), Density: safeText(strings.TrimPrefix(density, "Physical density: "), 10, `^[0-9]+$`), PageSize: "unavailable",
	}
	if values["PAGE"] == "4096" || values["PAGE"] == "16384" {
		metadata.PageSize = values["PAGE"]
	}
	return metadata
}

func safeText(value string, max int, pattern string) string {
	if len(value) > max || !regexp.MustCompile(pattern).MatchString(value) {
		return "unavailable"
	}
	return value
}

func (t *trial) cleanup() {
	if t.trialStatus == 125 {
		if t.ctx.Err() != nil {
			t.trialStatus = 130
		} else {
			t.trialStatus = 1
		}
	}
	stopOwned(t.logcat)
	stopOwned(t.emulator)
	stopOwned(t.adbServer)
	t.writeSummary()
	fmt.Fprintf(os.Stderr, "framework_control_status=%d samples=%d system_server_pid_changes=%d system_server_pid_unavailable=%d pm_probe_failures=%d elapsed_seconds=%d\n", t.trialStatus, t.samples, t.pidChanges, t.pidUnavailable, t.pmFailures, int(time.Since(t.started).Seconds()))
}

func stopOwned(process *ownedProcess) {
	if process == nil || process.cmd == nil || process.cmd.Process == nil {
		return
	}
	defer func() { process.cmd = nil }() // Cleanup can revisit a stopped logcat process.
	pid := process.cmd.Process.Pid
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		fmt.Fprintf(os.Stderr, "could not stop owned process group: %v\n", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && process.alive() {
		time.Sleep(100 * time.Millisecond)
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		fmt.Fprintf(os.Stderr, "could not force stop owned process group: %v\n", err)
	}
	if process.done != nil {
		<-process.done
	}
	if err := process.stdout.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "could not close owned process output: %v\n", err)
	}
	if err := process.stderr.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "could not close owned process error output: %v\n", err)
	}
}

func (t *trial) writeSummary() {
	result := "failed"
	if t.trialStatus == 0 {
		result = "completed"
	}
	text := fmt.Sprintf("# Standalone framework control trial\n\n- Result: `%s` (status `%d`)\n- Started (UTC): `%s`\n- Image: `%s` (revision `%s`)\n- Emulator: `%s`; Platform Tools: `%s`; SDK revision: `%s`\n- AVD profile: `%s`; configured display: `%s`\n- Guest build: `%s`; fingerprint: `%s`; ABI: `%s`; locale: `%s`; qemu: `%s`\n- Guest display: `%s`; density: `%s`\n- Guest page size: `%s`; expected: `%s`; match: `%s`\n- RAM: 4096 MB; data partition: 8192 MB; CPU: 4; GPU: swiftshader\n- Boot only: yes; APK installed: no; reboot: no; root: no\n- Samples: `%d`; PID changes: `%d`; PID unavailable: `%d`; PM probe failures: `%d`\n- Coverage: `%s pm_probe_unobserved=%d`\n- Observation status: %s\n- Observation duration: `%d` seconds; logcat capture: `%s` (`%d` bytes)\n\n## Sanitized framework event classifications\n\n",
		result, t.trialStatus, t.started.UTC().Format("2006-01-02T15:04:05Z"), t.cfg.image, t.imageRevision, t.emulatorVersion, t.adbVersion, t.sdkRevision, t.profile, t.avdDisplay, t.metadata.BuildID, t.metadata.Fingerprint, t.metadata.ABI, t.metadata.Locale, t.metadata.QEMU, t.metadata.Display, t.metadata.Density, t.pageSize, t.cfg.expectedPageSize, t.pageMatch, t.samples, t.pidChanges, t.pidUnavailable, t.pmFailures, t.coverage, t.pmUnobserved, t.observationResult, t.observationSeconds, t.logcatStatus(), t.logcatBytes())
	if len(t.classifications) == 0 {
		text += "No classifier output was available.\n"
	} else {
		text += strings.Join(t.classifications, "\n") + "\n"
	}
	if err := os.WriteFile(filepath.Join(t.cfg.evidence, "trial-summary.md"), []byte(text), 0600); err != nil {
		fmt.Fprintf(os.Stderr, "could not write trial summary: %v\n", err)
	}
}

func (t *trial) logcatBytes() int64 {
	info, err := os.Stat(filepath.Join(t.cfg.evidence, "framework-control-logcat.log"))
	if err != nil {
		return 0
	}
	return info.Size()
}
func (t *trial) logcatStatus() string {
	if t.logcat == nil {
		return "unobserved"
	}
	if t.logcat.truncated != nil && t.logcat.truncated.Load() {
		return "capped"
	}
	if t.logcat.alive() {
		return "running"
	}
	return "stopped"
}

type cappedWriter struct {
	writer    io.Writer
	limit     int64
	written   int64
	truncated *atomic.Bool
}

func newCappedWriter(file *os.File, limit int64, truncated *atomic.Bool) *cappedWriter {
	return &cappedWriter{writer: file, limit: limit, truncated: truncated}
}
func (w *cappedWriter) Write(data []byte) (int, error) {
	original := len(data)
	remaining := w.limit - w.written
	if remaining > 0 {
		chunk := data
		if int64(len(chunk)) > remaining {
			chunk = chunk[:remaining]
		}
		n, err := w.writer.Write(chunk)
		w.written += int64(n)
		if err != nil {
			return n, err
		}
	}
	if int64(original) > remaining && w.truncated != nil {
		w.truncated.Store(true)
	}
	return original, nil
}
func (t *trial) createEvidence(name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(t.cfg.evidence, name), os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0600)
}
func readCapture(file *os.File) (string, error) {
	if err := file.Sync(); err != nil {
		return "", err
	}
	if _, err := file.Seek(0, 0); err != nil {
		return "", err
	}
	data, err := io.ReadAll(file)
	return string(data), err
}
func safeVersion(value string) string {
	if !versionPattern.MatchString(value) {
		return "unavailable"
	}
	return value
}
func digits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func parseVersionLine(output, prefix string) string {
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}
func parseSDKRevision(output, image string) string {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(line, "|")
		if len(fields) < 2 {
			continue
		}
		path, revision := strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1])
		if path == image && versionPattern.MatchString(revision) {
			return revision
		}
	}
	return ""
}
func deviceCount(output string) int {
	count := 0
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 && fields[0] != "List" {
			count++
		}
	}
	return count
}

func (t *trial) finishObservation() {
	t.trialStatus = t.observationStatus
	if t.trialStatus == 0 && t.pageMatch != "true" {
		t.trialStatus = 2
	}
}
