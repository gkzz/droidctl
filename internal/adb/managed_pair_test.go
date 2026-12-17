package adb

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"
)

// ObserveManagedPair exposes only discovery rows to the external test package.
// Both peers are synthetic, including those registered as emulators.
func ObserveManagedPair(t *testing.T, secondEmulator bool, observe func([]Device)) {
	t.Helper()
	ctx, server := startManagedLoopback(t)
	var peers [2]loopbackProbe
	var connections [2]net.Conn
	for i, emulator := range []bool{true, secondEmulator} {
		p := newLoopbackPeer(t, ctx, server.socket)
		if emulator {
			p.serial = fmt.Sprintf("emulator-%d", p.port()-1)
		}
		peers[i] = p
		connections[i] = p.connect(t, emulator)
	}
	snapshot := func(offline int) [2]Device {
		t.Helper()
		rows := waitForManagedPair(t, ctx, server, peers, offline)
		observe(rows[:])
		for i, row := range rows {
			if i != offline {
				if err := server.CheckTransport(ctx, row.TransportID); err != nil {
					t.Fatalf("peer %d selection: %s", i, sessionFailureLabel(err))
				}
			}
		}
		t.Logf("peer states and IDs: %s/%d, %s/%d", rows[0].State, *rows[0].TransportID, rows[1].State, *rows[1].TransportID)
		return rows
	}
	verifyNoOpen := func() {
		t.Helper()
		for i, conn := range connections {
			if err := checkNoOpen(conn); err != nil {
				t.Fatalf("peer %d failed the no-OPEN check", i)
			}
		}
	}
	before := snapshot(-1)
	var sessions [2]*TransportSession
	for i, row := range before {
		session, err := server.TrackTransport(ctx, row)
		if err != nil {
			t.Fatalf("peer %d tracker startup: %s", i, sessionFailureLabel(err))
		}
		t.Cleanup(session.Close)
		sessions[i] = session
		if err := session.CheckTransport(ctx); err != nil {
			t.Fatalf("peer %d initial session: %s", i, sessionFailureLabel(err))
		}
	}
	verifyNoOpen()
	if err := connections[0].Close(); err != nil {
		t.Fatal(err)
	}
	connections[0] = peers[0].acceptOffline(t)
	during := snapshot(0)
	if *before[1].TransportID != *during[1].TransportID {
		t.Fatal("untouched peer changed ID during outage")
	}
	waitForSessionLoss(t, ctx, sessions[0], ErrTransportLost)
	if err := sessions[1].CheckTransport(ctx); err != nil {
		t.Fatalf("unrelated session during outage: %s", sessionFailureLabel(err))
	}
	verifyNoOpen()
	setResearchDeadline(t, connections[0])
	completeHandshake(t, connections[0])
	after := snapshot(-1)
	if *before[1].TransportID != *after[1].TransportID {
		t.Fatal("untouched peer changed ID")
	}
	waitForSessionLoss(t, ctx, sessions[0], ErrTransportLost)
	if err := sessions[1].CheckTransport(ctx); err != nil {
		t.Fatalf("unrelated session after reconnect: %s", sessionFailureLabel(err))
	}
	verifyNoOpen()
}

func waitForManagedPair(t *testing.T, parent context.Context, server *ManagedServer, peers [2]loopbackProbe, offline int) [2]Device {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	for {
		devices, err := server.ListDevices(ctx)
		if err != nil {
			t.Fatalf("managed discovery: %s", sessionFailureLabel(err))
		}
		var rows [2]Device
		for _, d := range devices {
			i := 0
			if d.Serial == peers[1].serial {
				i = 1
			}
			if d.Serial != peers[i].serial || rows[i].Serial != "" {
				t.Fatal("unexpected or duplicate managed peer")
			}
			rows[i] = d
		}
		ready := true
		for i, d := range rows {
			want := State("device")
			if i == offline {
				want = "offline"
			}
			if d.State != want || d.TransportID == nil || *d.TransportID == 0 {
				ready = false
			}
		}
		if ready {
			if *rows[0].TransportID == *rows[1].TransportID {
				t.Fatal("managed peers share a transport ID")
			}
			return rows
		}
		select {
		case <-ctx.Done():
			t.Fatalf("missing peer snapshot (offline index %d)", offline)
		case <-time.After(50 * time.Millisecond):
		}
	}
}
