package adb

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

func TestManagedAVDObservation(t *testing.T) {
	online := Device{researchSerial, "device", ptr(uint64(7))}
	offline := Device{researchSerial, "offline", ptr(uint64(7))}
	other := Device{"emulator-5556", "device", ptr(uint64(8))}
	for _, tc := range []struct {
		name                           string
		rows                           []Device
		wantOnline, wantEmpty, invalid bool
	}{
		{"empty", nil, false, true, false},
		{"ready", []Device{online}, true, false, false},
		{"offline is still present", []Device{offline}, false, false, false},
		{"wrong serial", []Device{other}, false, false, true},
		{"extra offline transport", []Device{online, offline}, false, false, true},
		{"missing ID", []Device{{researchSerial, "device", nil}}, false, false, true},
		{"zero ID", []Device{{researchSerial, "device", ptr(uint64(0))}}, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, online := range []bool{true, false} {
				want := tc.wantOnline
				if !online {
					want = tc.wantEmpty
				}
				got, err := managedAVDObserved(tc.rows, online)
				if got != want || (err != nil) != tc.invalid {
					t.Fatalf("online=%t: observed=%t, error=%v, want observed=%t, invalid=%t", online, got, err, want, tc.invalid)
				}
			}
		})
	}
}

func managedAVDObserved(rows []Device, online bool) (bool, error) {
	if len(rows) == 0 {
		return !online, nil
	}
	if len(rows) != 1 || rows[0].Serial != researchSerial {
		return false, errors.New("unexpected transport on the managed server")
	}
	d := rows[0]
	if d.State != "device" {
		return false, nil
	}
	if d.TransportID == nil || *d.TransportID == 0 {
		return false, errors.New("missing or invalid emulator transport ID")
	}
	return online, nil
}

func waitForManagedAVD(t *testing.T, ctx context.Context, server *ManagedServer, online bool) Device {
	t.Helper()
	for {
		rows, err := server.ListDevices(ctx)
		if err != nil {
			t.Fatalf("managed discovery failed (online=%t): %s", online, sessionFailureLabel(err))
		}
		observed, err := managedAVDObserved(rows, online)
		if err != nil {
			t.Fatal(err)
		}
		if observed {
			if online {
				return rows[0]
			}
			return Device{}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for managed AVD (online=%t): %v", online, ctx.Err())
		case <-time.After(time.Second):
		}
	}
}

// TestManagedAVDSessionShutdown runs only on an explicitly selected disposable AVD.
func TestManagedAVDSessionShutdown(t *testing.T) {
	avd := os.Getenv("DROIDCTL_MANAGED_RESEARCH_AVD")
	if avd == "" {
		t.Skip("requires a dedicated AVD and disposable Linux host")
	}
	boot := bootResearchAVD(t, avd)
	// Transfer discovery to the private Unix listener. IDs belong to one server.
	boot.stopServer()
	if t.Failed() {
		t.FailNow()
	}
	server, err := StartManagedServer(t.Context(), Config{})
	if err != nil {
		t.Fatalf("managed server startup failed (%s)", sessionFailureLabel(err))
	}
	defer func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
	}()
	verifyManagedAVDShutdown(t, t.Context(), server, boot.stopEmulator)
}

func verifyManagedAVDShutdown(t *testing.T, parent context.Context, server *ManagedServer, stopEmulator func()) {
	t.Helper()
	discovery, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	selected := waitForManagedAVD(t, discovery, server, true)
	t.Logf("managed discovery: %s transport_id:%d", selected.Serial, *selected.TransportID)
	ctx, stop := context.WithTimeout(parent, 60*time.Second)
	defer stop()
	session, err := server.TrackTransport(ctx, selected)
	if err != nil {
		t.Fatalf("managed tracker startup failed (%s)", sessionFailureLabel(err))
	}
	defer session.Close()
	if err := session.CheckTransport(ctx); err != nil {
		t.Fatalf("managed selection failed (%s)", sessionFailureLabel(err))
	}
	stopEmulator()
	if t.Failed() {
		t.FailNow()
	}
	waitForSessionLoss(t, ctx, session, ErrTransportLost)
	waitForManagedAVD(t, ctx, server, false)
	t.Log("AVD stopped, session invalidated and managed discovery returned no transports")
}

// Exercise the entire managed phase with a simulated server and no AVD.
func TestManagedAVDShutdownProtocol(t *testing.T) {
	server, listener := newManagedTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	const rows = researchSerial + "\tdevice transport_id:42\n"
	stopped := make(chan struct{})
	done := make(chan struct{})
	deadline, _ := ctx.Deadline()
	if err := listener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(done)
		if err := serveADBTestRequest(listener, deadline, "host:devices-l", adbTestFrame("OKAY", rows)); err != nil {
			t.Error(err)
			return
		}
		tracker, err := listener.Accept()
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = tracker.Close() }()
		if err := tracker.SetDeadline(deadline); err != nil {
			t.Error(err)
			return
		}
		if got, err := readADBString(tracker); err != nil || got != "host:track-devices-l" {
			t.Errorf("tracker request = %q, %v", got, err)
			return
		}
		if _, err := io.WriteString(tracker, adbTestFrame("OKAY", rows)); err != nil {
			t.Error(err)
			return
		}
		if err := serveADBTestRequest(listener, deadline, "host:transport-id:42", "OKAY"); err != nil {
			t.Error(err)
			return
		}
		select {
		case <-stopped:
		case <-ctx.Done():
			return
		}
		if _, err := io.WriteString(tracker, "0000"); err != nil {
			t.Error(err)
			return
		}
		if err := serveADBTestRequest(listener, deadline, "host:devices-l", "OKAY0000"); err != nil {
			t.Error(err)
		}
	}()
	defer func() {
		cancel()
		<-done
	}()
	verifyManagedAVDShutdown(t, ctx, server, func() { close(stopped) })
}
