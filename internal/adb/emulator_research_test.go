package adb

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gkzz/droidctl/internal/researchemulator"
)

const (
	researchEndpoint = "127.0.0.1:15037"
	researchSerial   = "emulator-5554"
)

// TestEmulatorTransportContinuity uses a disposable Linux runner and an AVD
// created for this run. It records observations without assuming ID behavior.
func TestEmulatorTransportContinuity(t *testing.T) {
	avd := os.Getenv("DROIDCTL_RESEARCH_AVD")
	if avd == "" {
		t.Skip("requires a dedicated AVD and disposable Linux host")
	}
	boot := bootResearchAVD(t, avd)
	firstID := boot.id
	t.Logf("get-devpath = %q", researchQuery(t, fmt.Sprintf("host-transport-id:%d:get-devpath", firstID)))
	localSocket := openResearchSocket(t)
	t.Logf("local transport selection = %v", sendADBRequest(localSocket, "host:transport-local"))
	_ = localSocket.Close()

	firstSocket := selectResearchTransport(t, firstID)
	avdRestartStart := time.Now()
	boot.stopEmulator()
	waitForResearchDisconnect(t)

	startResearchEmulator(t, avd)
	secondID := waitForResearchDevice(t, t.Context(), "AVD restart", 5*time.Minute, true)
	avdRestartDuration := time.Since(avdRestartStart)
	reportResearchContinuity(t, "AVD restart", firstSocket, firstID, secondID)
	checkResearchIdleControl(t, "AVD restart", secondID, avdRestartDuration)

	secondSocket := selectResearchTransport(t, secondID)
	serverRestartStart := time.Now()
	boot.stopServer()
	startResearchServer(t, boot.socket)
	replacementID := waitForResearchDevice(t, t.Context(), "ADB server restart", 90*time.Second, false)
	serverRestartDuration := time.Since(serverRestartStart)
	reportResearchContinuity(t, "ADB server restart", secondSocket, secondID, replacementID)
	checkResearchIdleControl(t, "ADB server restart", replacementID, serverRestartDuration)
}

func waitForResearchDisconnect(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if device, present := researchDevice(t); !present {
			t.Log("after AVD shutdown: no transports")
			break
		} else {
			t.Logf("waiting for AVD disconnect: state=%s", device.State)
		}
		if time.Now().After(deadline) {
			t.Fatal("transport remained after stopping the AVD")
		}
		time.Sleep(time.Second)
	}
}

type researchBoot struct {
	socket                   *os.File
	stopServer, stopEmulator func()
	id                       uint64
}

func bootResearchAVD(t *testing.T, avd string) researchBoot {
	t.Helper()
	return bootWithEmulator(t, func() func() { return startResearchEmulator(t, avd) })
}

func bootWithEmulator(t *testing.T, start func() func()) researchBoot {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Fatal("the research AVD requires Linux")
	}
	if _, err := os.Stat("/dev/kvm"); err != nil {
		t.Fatalf("the research AVD requires KVM: %v", err)
	}
	t.Setenv("ADB_SERVER_SOCKET", "tcp:"+researchEndpoint)
	t.Setenv("ANDROID_ADB_SERVER_PORT", "15037")
	t.Setenv("ADB_MDNS_AUTO_CONNECT", "")

	listener, err := researchemulator.ListenADB(15037)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	socket, err := listener.File()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = socket.Close() })

	stopServer := startResearchServer(t, socket)
	if _, present := researchDevice(t); present {
		t.Fatal("expected the research server to start without a device")
	}
	stopEmulator := start()
	firstID := waitForResearchDevice(t, t.Context(), "first boot", 5*time.Minute, true)
	for _, name := range []string{
		"ro.build.version.sdk", "ro.build.id", "ro.build.fingerprint",
		"ro.product.cpu.abi", "ro.product.locale", "persist.sys.locale",
	} {
		t.Logf("%s=%q", name, researchProperty(t, firstID, name))
	}
	return researchBoot{socket: socket, stopServer: stopServer, stopEmulator: stopEmulator, id: firstID}
}

func startResearchServer(t *testing.T, socket *os.File) func() {
	t.Helper()
	cmd := researchemulator.ADBCommand("adb", socket)
	stop := startResearchProcess(t, cmd)
	t.Logf("ADB server PID %d, protocol %q", cmd.Process.Pid, researchQuery(t, "host:version"))
	return stop
}

func startResearchEmulator(t *testing.T, avd string) func() {
	t.Helper()
	cmd := researchemulator.EmulatorCommand("emulator", avd, transportBaselineOptions()...)
	t.Logf("emulator arguments = %q", cmd.Args[1:])
	return startResearchProcess(t, cmd)
}

func transportBaselineOptions() []string {
	return []string{"-gpu", "swiftshader_indirect", "-cores", "4", "-memory", "2048"}
}

func startResearchProcess(t *testing.T, cmd *exec.Cmd) func() {
	t.Helper()
	var output managedStderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if cmd.Stdout == nil && cmd.Stderr == nil {
		cmd.Stdout, cmd.Stderr = &output, &output
	}
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	stopped := false
	signalGroup := func(signal syscall.Signal) {
		if err := syscall.Kill(-cmd.Process.Pid, signal); err != nil && !errors.Is(err, syscall.ESRCH) {
			t.Errorf("signal owned %s process group with %v: %v", cmd.Args[0], signal, err)
		}
	}
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		select {
		case err := <-done:
			t.Errorf("owned %s process exited before shutdown: %v", cmd.Args[0], err)
			signalGroup(syscall.SIGKILL)
			return
		default:
		}
		signalGroup(syscall.SIGTERM)
		select {
		case <-done:
			// The leader can exit while other members of its group are still alive.
			signalGroup(syscall.SIGKILL)
		case <-time.After(10 * time.Second):
			t.Errorf("forcing shutdown of owned %s process group", cmd.Args[0])
			signalGroup(syscall.SIGKILL)
			<-done
		}
	}
	t.Cleanup(func() {
		stop()
		if t.Failed() {
			t.Logf("%s PID %d after cleanup: %v, child output tail bytes=%d truncated=%t error labels=%q",
				cmd.Args[0], cmd.Process.Pid, cmd.ProcessState, output.size, output.truncated,
				researchErrorLabels(output.tail()))
		}
	})
	return stop
}

// Emit fixed labels only. Child output can contain private paths or data.
func researchErrorLabels(output string) []string {
	labels := []string{"error", "fatal", "kvm", "permission denied", "gpu", "vulkan",
		"swiftshader", "address already in use", "segmentation fault", "panic"}
	found := make(map[string]bool)
	for line := range strings.Lines(output) {
		line = strings.ToLower(strings.TrimSpace(line))
		severity, _, _ := strings.Cut(line, " ")
		severity = strings.TrimSuffix(severity, ":")
		if severity != "error" && severity != "fatal" {
			continue
		}
		found[severity] = true
		for _, label := range labels[2:] {
			if strings.Contains(line, label) {
				found[label] = true
			}
		}
	}
	return slices.DeleteFunc(labels, func(label string) bool { return !found[label] })
}

func openResearchSocket(t *testing.T) net.Conn {
	t.Helper()
	conn, err := dialResearchSocket(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func dialResearchSocket(ctx context.Context) (net.Conn, error) {
	var dialer net.Dialer
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	endpoint := strings.TrimPrefix(os.Getenv("ADB_SERVER_SOCKET"), "tcp:")
	conn, err := dialer.DialContext(ctx, "tcp4", endpoint)
	if err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func setResearchDeadline(t *testing.T, conn net.Conn) {
	t.Helper()
	if err := conn.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		t.Fatal(err)
	}
}

func researchQuery(t *testing.T, service string) string {
	t.Helper()
	response, err := queryResearchServer(t.Context(), service)
	if err != nil {
		t.Fatalf("%s: %v", service, err)
	}
	return response
}

func queryResearchServer(ctx context.Context, service string) (string, error) {
	conn, err := dialResearchSocket(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	if err := sendADBRequest(conn, service); err != nil {
		return "", err
	}
	return readADBString(conn)
}

func researchDevice(t *testing.T) (Device, bool) {
	t.Helper()
	rows := researchQuery(t, "host:devices-l")
	return parseResearchDevice(t, rows)
}

func parseResearchDevice(t *testing.T, rows string) (Device, bool) {
	t.Helper()
	device, present, err := decodeResearchDevice(rows)
	if err != nil {
		t.Fatal(err)
	}
	return device, present
}

func decodeResearchDevice(rows string) (Device, bool, error) {
	return decodeSingleResearchDevice(rows, researchSerial)
}

func decodeSingleResearchDevice(rows, serial string) (Device, bool, error) {
	devices, err := parseDevices("List of devices attached\n" + rows)
	if err != nil {
		return Device{}, false, err
	}
	if len(devices) == 0 {
		return Device{}, false, nil
	}
	if len(devices) != 1 || devices[0].Serial != serial {
		return Device{}, false, errors.New("unexpected device list on the research server")
	}
	return devices[0], true, nil
}

func waitForResearchDevice(t *testing.T, parent context.Context, phase string, timeout time.Duration, boot bool) uint64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	previous := "unobserved"
	bootProperty := "unobserved"
	var lastError error
	for ctx.Err() == nil {
		rows, err := queryResearchServer(ctx, "host:devices-l")
		if err != nil {
			lastError = err
			t.Logf("%s: device list unavailable: %v", phase, err)
			time.Sleep(time.Second)
			continue
		}
		device, present := parseResearchDevice(t, rows)
		state := "no transports"
		if present {
			state = fmt.Sprintf("%s %s", device.Serial, device.State)
			if device.TransportID != nil {
				state += fmt.Sprintf(" transport_id:%d", *device.TransportID)
			}
		}
		if state != previous {
			t.Logf("%s: %s", phase, state)
			previous = state
		}
		if present && device.State == "device" {
			if device.TransportID == nil {
				t.Fatalf("%s: missing transport ID", phase)
			}
			id := *device.TransportID
			if !boot {
				return id
			}
			value, err := readResearchProperty(ctx, id, "sys.boot_completed")
			if err != nil {
				lastError = err
				t.Logf("%s: boot property unavailable: %v", phase, err)
			} else {
				switch value {
				case "1":
					t.Logf("%s: sys.boot_completed=1 on transport_id:%d", phase, id)
					return id
				case "", "0":
					bootProperty = strconv.Quote(value)
				default:
					bootProperty = "unexpected value"
				}
			}
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("%s: waiting for the emulator: %v (last transport: %s, last sys.boot_completed: %s, last polling error: %v)",
		phase, ctx.Err(), previous, bootProperty, lastError)
	return 0
}

func selectResearchTransport(t *testing.T, id uint64) net.Conn {
	t.Helper()
	conn, err := dialResearchTransport(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func dialResearchTransport(ctx context.Context, id uint64) (net.Conn, error) {
	conn, err := dialResearchSocket(ctx)
	if err != nil {
		return nil, fmt.Errorf("open socket for transport %d: %w", id, err)
	}
	if err := sendADBRequest(conn, fmt.Sprintf("host:transport-id:%d", id)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("select transport %d: %w", id, err)
	}
	return conn, nil
}

func researchShell(conn net.Conn, service string) (string, error) {
	if err := sendADBRequest(conn, service); err != nil {
		return "", fmt.Errorf("request or status: %w", err)
	}
	const limit = 4096
	result, err := io.ReadAll(io.LimitReader(conn, limit+1))
	if len(result) > limit {
		return "", errors.New("research shell response exceeded 4096 bytes")
	}
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}
	return strings.TrimSpace(string(result)), nil
}

func researchProperty(t *testing.T, id uint64, name string) string {
	t.Helper()
	value, err := readResearchProperty(t.Context(), id, name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return value
}

func readResearchProperty(ctx context.Context, id uint64, name string) (string, error) {
	conn, err := dialResearchTransport(ctx, id)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	return researchShell(conn, "shell:getprop "+name)
}

func checkResearchIdleControl(t *testing.T, phase string, id uint64, hold time.Duration) {
	t.Helper()
	control := selectResearchTransport(t, id)
	defer func() { _ = control.Close() }()
	t.Logf("%s: holding control socket for %s without a restart", phase, hold)
	time.Sleep(hold)
	setResearchDeadline(t, control)
	if !reportResearchMarker(t, phase+" on idle control socket", control) {
		t.Fatalf("%s: idle control failed", phase)
	}
}

func reportResearchContinuity(t *testing.T, phase string, pinned net.Conn, originalID, currentID uint64) {
	t.Helper()
	t.Logf("%s: transport ID %d -> %d", phase, originalID, currentID)
	setResearchDeadline(t, pinned)
	reportResearchMarker(t, phase+" on previously selected socket", pinned)
	_ = pinned.Close()

	fresh := openResearchSocket(t)
	defer func() { _ = fresh.Close() }()
	if err := sendADBRequest(fresh, fmt.Sprintf("host:transport-id:%d", originalID)); err != nil {
		t.Logf("%s, fresh selection of original ID: %v", phase, err)
	} else {
		reportResearchMarker(t, phase+" on fresh selection of original ID", fresh)
	}

	current := selectResearchTransport(t, currentID)
	defer func() { _ = current.Close() }()
	if !reportResearchMarker(t, phase+" on fresh selection of current ID", current) {
		t.Fatalf("%s: current transport failed the control probe", phase)
	}
}

func reportResearchMarker(t *testing.T, label string, conn net.Conn) bool {
	t.Helper()
	marker := "droidctl-probe-" + rand.Text()
	result, err := researchShell(conn, "shell:echo "+marker)
	if err != nil {
		t.Logf("%s, service: %v", label, err)
		return false
	}
	matched := result == marker
	t.Logf("%s: expected marker received=%t", label, matched)
	return matched
}
