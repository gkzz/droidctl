package adb

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"testing"
	"time"
)

func TestADBLoopbackClassification(t *testing.T) {
	if os.Getenv("DROIDCTL_ADB_CLASSIFICATION") != "1" {
		t.Skip("requires an isolated loopback host")
	}
	for _, tc := range []struct {
		name          string
		registrations []bool
	}{
		{"emulator", []bool{true}},
		{"tcp", []bool{false}},
		{"mixed", []bool{true, false}},
		{"two-emulators", []bool{true, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := startLoopbackProbe(t, tc.name, adbTestSocketPath(t))
			var peers []loopbackProbe
			var connections []net.Conn
			for i, emulator := range tc.registrations {
				p := server
				if i > 0 {
					p = newLoopbackPeer(t, server.ctx, server.socket)
				}
				if emulator {
					p.serial = fmt.Sprintf("emulator-%d", p.port()-1)
				}
				peers = append(peers, p)
				connections = append(connections, p.connect(t, emulator))
			}
			observeRegistration(t, peers, connections, -1)
			for i, p := range peers {
				if err := connections[i].Close(); err != nil {
					t.Fatal(err)
				}
				connections[i] = p.acceptOffline(t)
				if len(peers) > 1 && tc.registrations[i] {
					observeRegistration(t, peers, connections, i)
				}
				completeHandshake(t, connections[i])
				t.Logf("reconnected peer %d", i)
				observeRegistration(t, peers, connections, -1)
			}
		})
	}
}

// Only the fixture knows the registration route. Use serials as opaque lookup keys.
func observeRegistration(t *testing.T, peers []loopbackProbe, connections []net.Conn, offline int) {
	t.Helper()
	server := peers[0]
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		rows := privateResearchQuery(t, server.ctx, server.socket, "host:devices-l")
		devices, err := parseDevices("List of devices attached\n" + rows)
		if err != nil {
			t.Fatal(err)
		}
		ids := map[string]uint64{}
		for i, p := range peers {
			state := State("device")
			if i == offline {
				state = "offline"
			}
			for _, d := range devices {
				if d.Serial == p.serial && d.State == state && d.TransportID != nil {
					ids[p.serial] = *d.TransportID
				}
			}
		}
		if len(devices) != len(peers) || len(ids) != len(peers) {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		t.Logf("devices-l: %q", rows)
		for i, p := range peers {
			if i == offline {
				continue
			}
			id := p.tport(t, "serial:"+p.serial)
			if id == 0 || id != ids[p.serial] {
				t.Fatal("serial selection disagrees with discovery")
			}
			path := privateResearchQuery(t, p.ctx, p.socket, fmt.Sprintf("host-transport-id:%d:get-devpath", id))
			local := p.tport(t, "local")
			t.Logf("peer=%d selected=%d devpath=%q local=%d localMatch=%t", i, id, path, local, id == local)
			if path != "unknown" {
				t.Errorf("transport %d: get-devpath returned %q, want unknown", id, path)
			}
			if len(peers) == 1 && local != id {
				t.Errorf("local selector returned %d, want selected ID %d", local, id)
			}
			if len(peers) > 1 && local != 0 {
				t.Errorf("local selector accepted ID %d with %d rows, want rejection", local, len(peers))
			}
			for _, conn := range connections {
				if err := checkNoOpen(conn); err != nil {
					t.Fatal(err)
				}
			}
		}
		return
	}
	t.Fatalf("missing expected discovery rows (offline index %d)", offline)
}

func (p loopbackProbe) tport(t *testing.T, selector string) uint64 {
	t.Helper()
	c := privateResearchSocket(t, p.ctx, p.socket)
	defer func() { _ = c.Close() }()
	err := sendADBRequest(c, "host:tport:"+selector)
	if errors.Is(err, errADBRejected) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	var id uint64
	if err := binary.Read(c, binary.NativeEndian, &id); err != nil {
		t.Fatal(err)
	}
	if id == 0 {
		t.Fatal("selector succeeded with invalid transport ID zero")
	}
	return id
}
