package adb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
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
	if runtime.GOOS != "linux" {
		t.Fatal("the research AVD requires Linux")
	}
	if _, err := os.Stat("/dev/kvm"); err != nil {
		t.Fatalf("the research AVD requires KVM: %v", err)
	}
	t.Setenv("ADB_SERVER_SOCKET", "tcp:"+researchEndpoint)
	t.Setenv("ANDROID_ADB_SERVER_PORT", "15037")
	t.Setenv("ADB_MDNS_AUTO_CONNECT", "")

	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 15037})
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
	stopEmulator := startResearchEmulator(t, avd)
	firstID := waitForResearchDevice(t, "first boot", 5*time.Minute, true)
	firstSocket := selectResearchTransport(t, firstID)
	for _, name := range []string{
		"ro.build.version.sdk", "ro.build.id", "ro.build.fingerprint",
		"ro.product.cpu.abi", "ro.product.locale", "persist.sys.locale",
	} {
		t.Logf("%s=%q", name, researchProperty(t, firstID, name))
	}
	t.Logf("get-devpath = %q", researchQuery(t, fmt.Sprintf("host-transport-id:%d:get-devpath", firstID)))
	localSocket := openResearchSocket(t)
	t.Logf("local transport selection = %v", sendADBRequest(localSocket, "host:transport-local"))
	_ = localSocket.Close()

	stopEmulator()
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

	startResearchEmulator(t, avd)
	secondID := waitForResearchDevice(t, "AVD restart", 5*time.Minute, true)
	reportResearchContinuity(t, "AVD restart", firstSocket, firstID, secondID)
	secondSocket := selectResearchTransport(t, secondID)

	stopServer()
	startResearchServer(t, socket)
	replacementID := waitForResearchDevice(t, "ADB server restart", 90*time.Second, false)
	reportResearchContinuity(t, "ADB server restart", secondSocket, secondID, replacementID)
}

func startResearchServer(t *testing.T, socket *os.File) func() {
	t.Helper()
	cmd := exec.Command("adb", "-L", "acceptfd:3", "server", "nodaemon")
	cmd.ExtraFiles = []*os.File{socket}
	stop := startResearchProcess(t, cmd)
	t.Logf("ADB server PID %d, protocol %q", cmd.Process.Pid, researchQuery(t, "host:version"))
	return stop
}

func startResearchEmulator(t *testing.T, avd string) func() {
	t.Helper()
	args := []string{"-avd", avd, "-port", "5554", "-no-window", "-no-audio",
		"-no-snapshot", "-no-boot-anim", "-gpu", "swiftshader_indirect",
		"-accel", "on", "-cores", "4", "-memory", "2048"}
	t.Logf("emulator arguments = %q", args)
	return startResearchProcess(t, exec.Command("emulator", args...))
}

func startResearchProcess(t *testing.T, cmd *exec.Cmd) func() {
	t.Helper()
	// Child output can contain raw diagnostics. Record process status only.
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		select {
		case err := <-done:
			t.Errorf("owned %s process exited before shutdown: %v", cmd.Args[0], err)
			return
		default:
		}
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("stop %s: %v", cmd.Args[0], err)
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Logf("forcing shutdown of owned %s process", cmd.Args[0])
			_ = cmd.Process.Kill()
			<-done
		}
	}
	t.Cleanup(stop)
	return stop
}

func openResearchSocket(t *testing.T) net.Conn {
	t.Helper()
	var dialer net.Dialer
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	conn, err := dialer.DialContext(ctx, "tcp4", researchEndpoint)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	setResearchDeadline(t, conn)
	return conn
}

func setResearchDeadline(t *testing.T, conn net.Conn) {
	t.Helper()
	if err := conn.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		t.Fatal(err)
	}
}

func researchQuery(t *testing.T, service string) string {
	t.Helper()
	conn := openResearchSocket(t)
	defer func() { _ = conn.Close() }()
	if err := sendADBRequest(conn, service); err != nil {
		t.Fatalf("%s: %v", service, err)
	}
	response, err := readADBString(conn)
	if err != nil {
		t.Fatalf("%s: %v", service, err)
	}
	return response
}

func researchDevice(t *testing.T) (Device, bool) {
	t.Helper()
	rows := researchQuery(t, "host:devices-l")
	devices, err := parseDevices("List of devices attached\n" + rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) == 0 {
		return Device{}, false
	}
	if len(devices) != 1 || devices[0].Serial != researchSerial {
		t.Fatal("unexpected device list on the research server")
	}
	return devices[0], true
}

func waitForResearchDevice(t *testing.T, phase string, timeout time.Duration, boot bool) uint64 {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var previous string
	for time.Now().Before(deadline) {
		device, present := researchDevice(t)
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
			if !boot || researchProperty(t, id, "sys.boot_completed") == "1" {
				return id
			}
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("%s: timed out waiting for the emulator", phase)
	return 0
}

func selectResearchTransport(t *testing.T, id uint64) net.Conn {
	t.Helper()
	conn := openResearchSocket(t)
	if err := sendADBRequest(conn, fmt.Sprintf("host:transport-id:%d", id)); err != nil {
		t.Fatalf("select transport %d: %v", id, err)
	}
	return conn
}

func researchShell(conn net.Conn, service string) (string, error) {
	if err := sendADBRequest(conn, service); err != nil {
		return "", err
	}
	const limit = 4096
	result, err := io.ReadAll(io.LimitReader(conn, limit+1))
	if len(result) > limit {
		return "", errors.New("research shell response exceeded 4096 bytes")
	}
	return strings.TrimSpace(string(result)), err
}

func researchProperty(t *testing.T, id uint64, name string) string {
	t.Helper()
	conn := selectResearchTransport(t, id)
	defer func() { _ = conn.Close() }()
	value, err := researchShell(conn, "shell:getprop "+name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return value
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
	result, err := researchShell(conn, "shell:echo droidctl-probe")
	if err != nil {
		t.Logf("%s, service: %v", label, err)
		return false
	}
	matched := result == "droidctl-probe"
	t.Logf("%s: expected marker received=%t", label, matched)
	return matched
}
