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

var errUnexpectedAVD = errors.New("unexpected transport on the managed server")

func managedAVDObserved(rows []Device, online bool) (bool, error) {
	if len(rows) == 0 {
		return !online, nil
	}
	if len(rows) != 1 || rows[0].Serial != researchSerial {
		return false, errUnexpectedAVD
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

func waitForManagedAVD(ctx context.Context, server *ManagedServer, online bool) (Device, error) {
	for {
		rows, err := server.ListDevices(ctx)
		if err != nil {
			return Device{}, err
		}
		observed, err := managedAVDObserved(rows, online)
		if err != nil {
			return Device{}, err
		}
		if observed {
			if online {
				return rows[0], nil
			}
			return Device{}, nil
		}
		select {
		case <-ctx.Done():
			return Device{}, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// TestManagedAVDSessionShutdown runs only on an explicitly selected disposable AVD.
func TestManagedAVDSessionShutdown(t *testing.T) {
	runManagedAVDTrial(t, os.Getenv("DROIDCTL_MANAGED_RESEARCH_AVD"), false)
}

func TestManagedAVDReplacement(t *testing.T) {
	runManagedAVDTrial(t, os.Getenv("DROIDCTL_REPLACE_RESEARCH_AVD"), true)
}

func runManagedAVDTrial(t *testing.T, avd string, replace bool) {
	t.Helper()
	if avd == "" {
		t.Skip("requires a dedicated AVD and disposable Linux host")
	}
	boot := bootResearchAVD(t, avd)
	var restart func()
	if replace {
		// Keep the dedicated TCP server alive across both emulator processes.
		restart = func() {
			waitForResearchDisconnect(t)
			startResearchEmulator(t, avd)
			waitForResearchDevice(t, t.Context(), "AVD replacement", 5*time.Minute, true)
		}
	} else {
		// Transfer discovery to the private Unix listener. IDs belong to one server.
		boot.stopServer()
	}
	if t.Failed() {
		t.FailNow()
	}
	server, err := StartManagedServer(t.Context(), Config{})
	if err != nil {
		t.Fatalf("managed server startup failed (%s)", sessionFailureLabel(err))
	}
	defer func() {
		if err := server.Close(); err != nil {
			t.Errorf("managed server shutdown failed (%s)", sessionFailureLabel(err))
		}
	}()
	if err := verifyManagedAVDShutdown(t, t.Context(), server, boot.stopEmulator, restart); err != nil {
		t.Fatalf("managed AVD experiment failed (%s)", sessionFailureLabel(err))
	}
	if replace {
		t.Log("original session rejected selection after replacement; fresh selection succeeded")
		return
	}
	t.Log("AVD stopped, session invalidated and managed discovery returned no transports")
}

func verifyManagedAVDShutdown(t *testing.T, parent context.Context, server *ManagedServer, stopEmulator, restart func()) error {
	t.Helper()
	discovery, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	selected, err := waitForManagedAVD(discovery, server, true)
	if err != nil {
		return err
	}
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
	if err := sessionLossError(ctx, session, ErrTransportLost); err != nil {
		return err
	}
	if _, err = waitForManagedAVD(ctx, server, false); err != nil || restart == nil {
		return err
	}
	// The old session must remain invalid even if the server reuses its ID.
	restart()
	fresh, cancelFresh := context.WithTimeout(parent, 90*time.Second)
	defer cancelFresh()
	replacement, err := waitForManagedAVD(fresh, server, true)
	if err != nil {
		return err
	}
	if err := sessionLossError(fresh, session, ErrTransportLost); err != nil {
		return err
	}
	t.Logf("replacement managed transport_id:%d", *replacement.TransportID)
	// A lost session returns its cached error without contacting the server.
	if *selected.TransportID != *replacement.TransportID {
		err := server.CheckTransport(fresh, selected.TransportID)
		if err == nil {
			return errUnexpectedAVD
		}
		if !errors.Is(err, errADBRejected) {
			return err
		}
		t.Logf("managed server rejected original transport_id:%d", *selected.TransportID)
	}
	return server.CheckTransport(fresh, replacement.TransportID)
}

// Exercise the managed phase with a simulated server and no AVD.
func TestManagedAVDShutdownProtocol(t *testing.T) {
	const online = researchSerial + "\tdevice transport_id:42\n"
	const offline = researchSerial + "\toffline transport_id:42\n"
	const other = "emulator-5556\tdevice transport_id:43\n"
	for _, tc := range []struct {
		name                 string
		initial              []string
		trackerEOF           bool
		after                []string
		replacement, freshID string
		want                 error
	}{
		{"empty", []string{online}, false, []string{""}, "", "", nil},
		{"replacement", []string{online}, false, []string{""}, researchSerial + "\tdevice transport_id:43\n", "43", nil},
		{"stale ID accepted", []string{online}, false, []string{""}, researchSerial + "\tdevice transport_id:43\n", "43", errUnexpectedAVD},
		{"reused ID", []string{online}, false, []string{""}, online, "42", nil},
		{"ambiguous replacement", []string{online}, false, []string{""}, online + other, "", errUnexpectedAVD},
		{"tracker EOF", []string{online}, true, nil, "", "", io.EOF},
		{"offline persists", []string{online}, false, []string{offline}, "", "", context.DeadlineExceeded},
		{"offline then empty", []string{online}, false, []string{offline, ""}, "", "", nil},
		{"extra device during discovery", []string{offline, online + other}, false, nil, "", "", errUnexpectedAVD},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, listener := newManagedTestServer(t)
			timeout := 4 * time.Second
			if tc.want == context.DeadlineExceeded {
				// Expire while waiting for the next one-second discovery poll.
				timeout = 750 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			stopped := make(chan struct{})
			done := make(chan struct{})
			deadline, _ := ctx.Deadline()
			if err := listener.SetDeadline(deadline); err != nil {
				cancel()
				t.Fatal(err)
			}
			var restart func()
			restarted := make(chan struct{})
			if tc.replacement != "" {
				restart = func() {
					// An early restart blocks the client before it can request the empty list.
					select {
					case restarted <- struct{}{}:
					case <-ctx.Done():
						t.Fatal("restart did not follow the empty device list")
					}
				}
			}
			go func() {
				defer close(done)
				for _, rows := range tc.initial {
					if err := serveADBTestRequest(listener, deadline, "host:devices-l", adbTestFrame("OKAY", rows)); err != nil {
						t.Error(err)
						return
					}
				}
				if tc.want == errUnexpectedAVD && tc.replacement == "" {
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
				if _, err := io.WriteString(tracker, adbTestFrame("OKAY", online)); err != nil {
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
					t.Error("timed out before simulated shutdown")
					return
				}
				if tc.trackerEOF {
					return
				}
				if _, err := io.WriteString(tracker, "0000"); err != nil {
					t.Error(err)
					return
				}
				for _, rows := range tc.after {
					if err := serveADBTestRequest(listener, deadline, "host:devices-l", adbTestFrame("OKAY", rows)); err != nil {
						t.Error(err)
						return
					}
				}
				if tc.replacement != "" {
					select {
					case <-restarted:
					case <-ctx.Done():
						t.Error("replacement was never started")
						return
					}
					if err := serveADBTestRequest(listener, deadline, "host:devices-l", adbTestFrame("OKAY", tc.replacement)); err != nil {
						t.Error(err)
						return
					}
				}
				if tc.freshID != "" && tc.freshID != "42" {
					reply := adbTestFrame("FAIL", "transport not found")
					if tc.want == errUnexpectedAVD {
						reply = "OKAY"
					}
					if err := serveADBTestRequest(listener, deadline, "host:transport-id:42", reply); err != nil {
						t.Error(err)
						return
					}
					if reply == "OKAY" {
						return
					}
				}
				if tc.freshID != "" {
					if err := serveADBTestRequest(listener, deadline, "host:transport-id:"+tc.freshID, "OKAY"); err != nil {
						t.Error(err)
					}
				}
			}()
			defer func() {
				cancel()
				<-done
			}()
			err := verifyManagedAVDShutdown(t, ctx, server, func() {
				if tc.want == errUnexpectedAVD && tc.replacement == "" {
					t.Error("stopped emulator despite ambiguous discovery")
				}
				close(stopped)
			}, restart)
			if !errors.Is(err, tc.want) {
				t.Fatalf("shutdown error = %s, want %s", sessionFailureLabel(err), sessionFailureLabel(tc.want))
			}
		})
	}
}
