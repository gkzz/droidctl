package adb

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gkzz/droidctl/internal/researchemulator"
)

type loopbackProbe struct {
	ctx            context.Context
	socket, serial string
	listener       *net.TCPListener
}

func TestADBLoopback(t *testing.T) {
	mode := os.Getenv("DROIDCTL_ADB_LOOPBACK")
	switch mode {
	case "session", "mixed", "handoff":
		t.Skip("managed modes have separate loopback tests")
	case "":
		t.Skip("requires an isolated host and an explicit loopback mode")
	case "tcp", "dispatch", "emulator-registration", "emulator-reconnect", "emulator-dispatch":
	default:
		t.Fatalf("unknown loopback mode %q", mode)
	}
	useEmulatorRegistration := strings.HasPrefix(mode, "emulator-")
	explicitReregistration := mode == "emulator-registration"
	disconnectDuringDispatch := mode == "dispatch" || mode == "emulator-dispatch"
	p := startLoopbackProbe(t, mode, adbTestSocketPath(t))
	if useEmulatorRegistration {
		p.serial = fmt.Sprintf("emulator-%d", p.port()-1)
	}
	first := p.connect(t, useEmulatorRegistration)
	before := p.waitDevice(t, true)
	p.metadata(t, before)
	var tracker net.Conn
	if !useEmulatorRegistration {
		tracker = privateResearchSocket(t, p.ctx, p.socket)
		if err := sendADBRequest(tracker, "host:track-devices-l"); err != nil {
			t.Fatal(err)
		}
		device, present := p.device(t, researchFrame(t, tracker))
		if !present || device.State != "device" || device.TransportID == nil || *device.TransportID != before {
			t.Fatal("unexpected initial tracker state")
		}
	}
	pinned := p.selectID(t, before)
	var pending net.Conn
	if disconnectDuringDispatch {
		p.control(t, first, before, "Original", "shell:echo droidctl-control")
		if err := checkNoOpen(first); err != nil {
			t.Fatal(err)
		}
		pending = p.selectID(t, before)
		const marker = "shell:echo droidctl-pending"
		if err := writeADBRequest(pending, marker); err != nil {
			t.Fatal(err)
		}
		// Disconnect only after observing OPEN. Never acknowledge the pending stream.
		expectPeerOpen(t, first, "Original", marker)
		if err := checkNoOpen(first); err != nil {
			t.Fatal(err)
		}
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	var second net.Conn
	if explicitReregistration {
		p.waitDevice(t, false)
		second = p.connect(t, true)
	} else {
		// Let ADB reconnect without polling for removal or sending another host request.
		second = p.accept(t)
	}
	after := p.waitDevice(t, true)
	t.Logf("Transport IDs before and after reconnect: %d, %d", before, after)
	if useEmulatorRegistration {
		p.checkRetiredIDs(t, after, before)
	} else if before != after {
		t.Fatal("TCP reconnect changed the transport ID")
	}

	err := verifyReplacement(t, second, pending, pinned, before == after, func(marker string) {
		id := after
		if marker == delayedSelection {
			id = before
		} else if pending != nil && p.waitDevice(t, true) != after {
			t.Fatal("transport changed before fresh control")
		}
		p.control(t, second, id, "Replacement", marker)
	})
	if err != nil {
		t.Fatal(err)
	}
	if tracker != nil {
		p.checkTracker(t, tracker)
	}
}

// TestADBLoopbackSeries keeps one server alive across four automatic reconnects.
func TestADBLoopbackSeries(t *testing.T) {
	if os.Getenv("DROIDCTL_ADB_LOOPBACK") != "emulator-reconnect" {
		t.Skip("requires an isolated host and emulator-reconnect mode")
	}
	p := startLoopbackProbe(t, "emulator-reconnect", adbTestSocketPath(t))
	p.serial = fmt.Sprintf("emulator-%d", p.port()-1)
	peer := p.connect(t, true)
	current := p.waitDevice(t, true)
	var retired []uint64
	for round := 1; round <= 4; round++ {
		pinned := p.selectID(t, current)
		retired = append(retired, current)
		if err := peer.Close(); err != nil {
			t.Fatal(err)
		}
		peer = p.accept(t)
		current = p.waitDevice(t, true)
		t.Logf("Reconnect %d: retired IDs %v, current ID %d", round, retired, current)
		p.checkRetiredIDs(t, current, retired...)
		if err := verifyReplacement(t, peer, nil, pinned, false, func(marker string) {
			p.control(t, peer, current, "Replacement", fmt.Sprintf("%s-%d", marker, round))
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func (p loopbackProbe) checkRetiredIDs(t *testing.T, current uint64, retired ...uint64) {
	t.Helper()
	for _, id := range retired {
		if id == current {
			t.Fatalf("emulator reused retired ID %d", id)
		}
		conn := privateResearchSocket(t, p.ctx, p.socket)
		err := sendADBRequest(conn, fmt.Sprintf("host:transport-id:%d", id))
		_ = conn.Close()
		if !errors.Is(err, errADBRejected) {
			t.Fatalf("expected rejection of ID %d, got %v", id, err)
		}
		t.Logf("Fresh smart socket rejected transport ID %d", id)
	}
}

func startLoopbackProbe(t *testing.T, mode, path string) loopbackProbe {
	t.Helper()
	interrupt := researchInterruptContext(t)
	cmd := privateResearchADB(t, path)
	ctx, cancel := context.WithTimeout(interrupt, 8*time.Second)
	defer cancel()
	// exec.Command resolves adb on PATH when constructing the server command.
	if cmd.Err != nil {
		t.Fatal(cmd.Err)
	}
	binary, err := os.ReadFile(cmd.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("adb SHA-256=%x", sha256.Sum256(binary))
	version, err := exec.CommandContext(ctx, cmd.Path, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("mode=%s host=%s/%s adb=%s", mode, runtime.GOOS, runtime.GOARCH, cmd.Path)
	for line := range strings.Lines(string(version)) {
		if strings.HasPrefix(line, "Version ") {
			t.Log(strings.TrimSpace(line))
		}
	}
	p := newLoopbackPeer(t, interrupt, path)
	startResearchProcess(t, cmd)
	t.Logf("ADB server protocol: %s", privateResearchQuery(t, p.ctx, path, "host:version"))
	if privateResearchQuery(t, p.ctx, path, "host:devices-l") != "" {
		t.Fatal("expected empty private server")
	}
	return p
}

func newLoopbackPeer(t *testing.T, interrupt context.Context, path string) loopbackProbe {
	listener, err := researchemulator.ListenADB(0)
	if err != nil {
		t.Fatal(err)
	}
	closeOnResearchInterrupt(t, interrupt, listener)
	return loopbackProbe{ctx: interrupt, socket: path, serial: listener.Addr().String(), listener: listener}
}

func (p loopbackProbe) port() int { return p.listener.Addr().(*net.TCPAddr).Port }

func (p loopbackProbe) connect(t *testing.T, registration bool) net.Conn {
	t.Helper()
	conn := privateResearchSocket(t, p.ctx, p.socket)
	defer func() { _ = conn.Close() }()
	if registration {
		if err := writeADBRequest(conn, fmt.Sprintf("host:emulator:%d", p.port())); err != nil {
			t.Fatal(err)
		}
		if err := conn.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		if n, err := conn.Read(make([]byte, 1)); n != 0 || err != io.EOF {
			t.Fatalf("unexpected registration response: n=%d err=%v", n, err)
		}
		return p.accept(t)
	}
	if err := sendADBRequest(conn, "host:connect:"+p.serial); err != nil {
		t.Fatal(err)
	}
	peer := p.accept(t)
	if !strings.HasPrefix(researchFrame(t, conn), "connected") {
		t.Fatal("ADB did not connect")
	}
	return peer
}

func (p loopbackProbe) accept(t *testing.T) net.Conn {
	t.Helper()
	conn := p.acceptOffline(t)
	completeHandshake(t, conn)
	return conn
}

func (p loopbackProbe) acceptOffline(t *testing.T) net.Conn {
	if err := p.listener.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := p.listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	closeOnResearchInterrupt(t, p.ctx, conn)
	setResearchDeadline(t, conn)
	command, _, _, err := readPeerPacket(conn)
	if err != nil || command != "CNXN" {
		t.Fatalf("expected CNXN, got %q, %v", command, err)
	}
	return conn
}

func completeHandshake(t *testing.T, conn net.Conn) {
	const banner = "device::ro.product.name=synthetic;ro.product.device=synthetic;"
	if err := writePeerPacket(conn, "CNXN", 0x01000001, 4096, banner); err != nil {
		t.Fatal(err)
	}
}

func (p loopbackProbe) device(t *testing.T, rows string) (Device, bool) {
	t.Helper()
	device, present, err := decodeSingleResearchDevice(rows, p.serial)
	if err != nil {
		t.Fatal(err)
	}
	return device, present
}

func (p loopbackProbe) waitDevice(t *testing.T, online bool) uint64 {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		device, present := p.device(t, privateResearchQuery(t, p.ctx, p.socket, "host:devices-l"))
		if !online && !present {
			return 0
		}
		if online && present && device.State == "device" && device.TransportID != nil {
			return *device.TransportID
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for online=%t", online)
	return 0
}

func (p loopbackProbe) metadata(t *testing.T, id uint64) {
	t.Helper()
	for _, service := range []string{fmt.Sprintf("host-transport-id:%d:get-devpath", id), "host:transport-local"} {
		conn := privateResearchSocket(t, p.ctx, p.socket)
		err := sendADBRequest(conn, service)
		switch {
		case errors.Is(err, errADBRejected):
			t.Logf("%s rejected", service)
		case err != nil:
			t.Fatal(err)
		case service == "host:transport-local":
			t.Log("Local transport selector accepted the sole transport")
		default:
			t.Logf("Transport devpath: %q", researchFrame(t, conn))
		}
		_ = conn.Close()
	}
}

func (p loopbackProbe) selectID(t *testing.T, id uint64) net.Conn {
	t.Helper()
	conn := privateResearchSocket(t, p.ctx, p.socket)
	if err := sendADBRequest(conn, fmt.Sprintf("host:transport-id:%d", id)); err != nil {
		t.Fatal(err)
	}
	return conn
}

func (p loopbackProbe) control(t *testing.T, peer net.Conn, id uint64, label, marker string) {
	t.Helper()
	conn := p.selectID(t, id)
	defer func() { _ = conn.Close() }()
	if err := writeADBRequest(conn, marker); err != nil {
		t.Fatal(err)
	}
	remote := expectPeerOpen(t, peer, label, marker)
	if err := writePeerPacket(peer, "OKAY", 1, remote, ""); err != nil {
		t.Fatal(err)
	}
	if err := readADBStatus(conn); err != nil {
		t.Fatal(err)
	}
	t.Logf("Client received OKAY for %s", marker)
}

func (p loopbackProbe) checkTracker(t *testing.T, tracker net.Conn) {
	t.Helper()
	setResearchDeadline(t, tracker)
	var states []string
	for range 10 {
		device, present := p.device(t, researchFrame(t, tracker))
		if present && device.State == "device" {
			if len(states) == 0 {
				t.Fatal("missing disconnect snapshot")
			}
			t.Logf("Tracker snapshots read after the service request: %s, online", strings.Join(states, ", "))
			return
		}
		state := "empty"
		if present {
			state = "non-online"
		}
		states = append(states, state)
	}
	t.Fatalf("no reconnect snapshot after %v", states)
}
