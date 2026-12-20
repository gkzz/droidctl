package adb

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

func TestTransportSessionLoss(t *testing.T) {
	for _, tc := range []struct{ name, update string }{
		{"offline then same ID", adbTestFrame("", "serial-z offline transport_id:9\n") + adbTestFrame("", managedDeviceRow)},
		{"missing", "0000"},
		{"changed ID", adbTestFrame("", "serial-z device transport_id:10\n")},
		{"changed serial", adbTestFrame("", "other device transport_id:9\n")},
		{"ambiguous", adbTestFrame("", managedDeviceRow+"serial-z device transport_id:10\n")},
		{"invalid frame", "xxxx"},
		{"tracker EOF", ""},
		{"server exit", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, listener := newManagedTestServer(t)
			var exit context.CancelCauseFunc
			server.ctx, exit = context.WithCancelCause(server.ctx)
			defer exit(nil)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			session, conn := startTestSession(t, ctx, server, listener)
			defer session.Close()
			expectADBRequest(t, listener, "host:transport-id:9", "OKAY")
			if err := session.CheckTransport(ctx); err != nil {
				t.Fatal(err)
			}
			switch tc.name {
			case "tracker EOF":
				_ = conn.Close()
			case "server exit":
				exit(ErrManagedServerLost)
			default:
				if _, err := io.WriteString(conn, tc.update); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-session.Done():
			case <-ctx.Done():
				t.Fatal("session remained active after loss")
			}
			for range 2 {
				err := session.CheckTransport(ctx)
				if !errors.Is(err, ErrTransportLost) {
					t.Fatalf("check after loss = %v", err)
				}
				if tc.name == "server exit" && !errors.Is(err, ErrManagedServerLost) {
					t.Fatalf("server cause lost: %v", err)
				}
			}
			if err := listener.SetDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			if extra, err := listener.Accept(); err == nil {
				_ = extra.Close()
				t.Fatal("unexpected connection after loss")
			} else if !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatal(err)
			}
		})
	}
}

func startTestSession(t *testing.T, ctx context.Context, server *ManagedServer, listener *net.UnixListener) (*TransportSession, net.Conn) {
	t.Helper()
	session, conn, err := startTracker(t, ctx, server, listener, managedDeviceRow)
	if err != nil {
		t.Fatal(err)
	}
	return session, conn
}

// Keep the tracker open so EOF cannot mask the result of the first snapshot.
func startTracker(t *testing.T, ctx context.Context, server *ManagedServer, listener *net.UnixListener, rows string) (*TransportSession, net.Conn, error) {
	t.Helper()
	deadline, _ := ctx.Deadline()
	if err := listener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	var session *TransportSession
	var startErr error
	id := uint64(9)
	go func() {
		session, startErr = server.TrackTransport(ctx, Device{"serial-z", "device", &id})
		close(ready)
	}()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal("missing tracker request:", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	if req, err := readADBString(conn); err != nil || req != "host:track-devices-l" {
		t.Fatalf("tracker request = %q, %v", req, err)
	}
	if _, err := io.WriteString(conn, adbTestFrame("OKAY", rows)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("tracker startup timed out")
	}
	if ctx.Err() != nil {
		t.Fatal(ctx.Err())
	}
	id = 10
	return session, conn, startErr
}

func TestTransportSessionRejectsInitialMismatch(t *testing.T) {
	server, listener := newManagedTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	session, _, err := startTracker(t, ctx, server, listener, "serial-z\tdevice transport_id:8\n")
	if session != nil || !errors.Is(err, ErrTransportLost) {
		t.Fatalf("mismatched first snapshot: session %v, error %v", session, err)
	}
}

func TestTransportSessionStops(t *testing.T) {
	for _, mode := range []string{"cancel", "close", "selection failure"} {
		t.Run(mode, func(t *testing.T) {
			server, listener := newManagedTestServer(t)
			timeout, stop := context.WithTimeout(t.Context(), 3*time.Second)
			defer stop()
			ctx, cancel := context.WithCancel(timeout)
			defer cancel()
			session, conn := startTestSession(t, ctx, server, listener)
			defer session.Close()
			switch mode {
			case "cancel":
				cancel()
			case "close":
				session.Close()
			case "selection failure":
				expectADBRequest(t, listener, "host:transport-id:9", adbTestFrame("FAIL", "transport gone"))
				if err := session.CheckTransport(ctx); !errors.Is(err, errADBRejected) {
					t.Fatalf("selection error = %v", err)
				}
			}
			select {
			case <-session.Done():
			case <-timeout.Done():
				t.Fatal("tracker still active")
			}
			if _, err := readADBString(conn); !errors.Is(err, io.EOF) {
				t.Fatalf("tracker read = %v, want EOF", err)
			}
			if err := session.CheckTransport(timeout); !errors.Is(err, ErrTransportLost) {
				t.Fatalf("check after stop = %v", err)
			}
		})
	}
}

func TestTransportSessionConcurrentClose(t *testing.T) {
	server, listener := newManagedTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	session, tracker := startTestSession(t, ctx, server, listener)

	closeSessionConcurrently(t, ctx, session, 4)
	if _, err := readADBString(tracker); !errors.Is(err, io.EOF) {
		t.Fatalf("tracker read = %v, want EOF", err)
	}
	if err := session.CheckTransport(ctx); !errors.Is(err, ErrTransportLost) || !errors.Is(err, context.Canceled) {
		t.Fatalf("check after concurrent Close = %v", err)
	}
}

func closeSessionConcurrently(t *testing.T, ctx context.Context, session *TransportSession, callers int) {
	t.Helper()
	start := make(chan struct{})
	ready := make(chan struct{}, callers)
	completed := make(chan bool, callers)
	for range callers {
		go func() {
			ready <- struct{}{}
			<-start
			session.Close()
			select {
			case <-session.Done():
				completed <- true
			default:
				completed <- false
			}
		}()
	}
	for range callers {
		<-ready
	}
	close(start)
	for range callers {
		select {
		case stopped := <-completed:
			if !stopped {
				t.Error("Close returned before tracker shutdown")
			}
		case <-ctx.Done():
			t.Fatal("concurrent Close calls did not finish")
		}
	}
}

func TestTransportSessionInterruptsPendingCheck(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		marker, closeSession bool
	}{
		{name: "transport loss"},
		{name: "close", closeSession: true},
		{name: "loss during marker selection", marker: true},
		{name: "close during marker selection", marker: true, closeSession: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, listener := newManagedTestServer(t)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			session, tracker := startTestSession(t, ctx, server, listener)
			check := session.CheckTransport
			if tc.marker {
				check = func(ctx context.Context) error { return session.sendHandoffMarker(ctx, "pending") }
			}
			probe, result := pendingTransportCheck(t, ctx, check, listener)
			// Leave the probe unanswered so only session shutdown can interrupt it.
			if tc.closeSession {
				closeSessionConcurrently(t, ctx, session, 1)
			} else {
				defer session.Close()
				if _, err := io.WriteString(tracker, "0000"); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err := <-result:
				if !errors.Is(err, ErrTransportLost) || errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("pending check = %v", err)
				}
				if tc.closeSession && !errors.Is(err, context.Canceled) {
					t.Fatalf("pending check lost cancellation cause: %v", err)
				}
			case <-ctx.Done():
				t.Fatal("pending check did not stop")
			}
			if _, err := readADBString(probe); !errors.Is(err, io.EOF) {
				t.Fatalf("probe read = %v, want EOF", err)
			}
		})
	}
}

func TestHandoffMarkerLossAfterSelection(t *testing.T) {
	server, listener := newManagedTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	session, tracker := startTestSession(t, ctx, server, listener)
	defer session.Close()

	probe, result := pendingTransportCheck(t, ctx, func(ctx context.Context) error {
		return server.exchange(ctx, "host:transport-id:9", func(conn net.Conn) error {
			// Only report loss once the client has read OKAY. Keep the selected
			// socket open so cancellation cannot mask an attempted marker write.
			if _, err := io.WriteString(tracker, "0000"); err != nil {
				return err
			}
			select {
			case <-session.Done():
			case <-ctx.Done():
				return ctx.Err()
			}
			return session.writeSelectedMarker(ctx, conn, "after-selection")
		})
	}, listener)
	if _, err := io.WriteString(probe, "OKAY"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, ErrTransportLost) || !errors.Is(context.Cause(session.ctx), ErrTransportLost) || ctx.Err() != nil {
			t.Fatalf("dispatch after selection = %v, want transport loss", err)
		}
	case <-ctx.Done():
		t.Fatal("dispatch did not stop")
	}
	if _, err := readADBString(probe); !errors.Is(err, io.EOF) {
		t.Fatalf("selected socket read = %v, want EOF", err)
	}
}

func pendingTransportCheck(t *testing.T, ctx context.Context, check func(context.Context) error, listener *net.UnixListener) (net.Conn, <-chan error) {
	t.Helper()
	result := make(chan error, 1)
	go func() { result <- check(ctx) }()
	probe, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = probe.Close() })
	deadline, _ := ctx.Deadline()
	if err := probe.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	if request, err := readADBString(probe); err != nil || request != "host:transport-id:9" {
		t.Fatalf("probe = %q, %v", request, err)
	}
	return probe, result
}

func TestTransportSessionRejectsInvalidSelection(t *testing.T) {
	server, _ := newManagedTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for _, d := range []Device{
		{"serial-z", "device", nil},
		{"serial-z", "device", ptr(uint64(0))},
		{"serial-z", "offline", ptr(uint64(9))},
		{MissingSerial, "device", ptr(uint64(9))},
		{"", "device", ptr(uint64(9))},
	} {
		if session, err := server.TrackTransport(ctx, d); session != nil || err != ErrTransportLost {
			t.Fatalf("invalid selection %+v: session %v, error %v", d, session, err)
		}
	}
}

// A synchronous pipe lets tests control when the tracker reads each snapshot.
func pipeTracker(t *testing.T, server *ManagedServer) (*TransportSession, net.Conn, <-chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	ctx, cancel := context.WithDeadline(t.Context(), deadline)
	t.Cleanup(cancel)
	ctx, stop := context.WithCancelCause(ctx)
	session := &TransportSession{server: server, id: 9, ctx: ctx, stop: stop, done: make(chan struct{})}
	reader, writer := net.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	if err := writer.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	context.AfterFunc(ctx, func() { _ = reader.Close() })
	ready := make(chan struct{})
	go func() {
		defer close(session.done)
		_ = session.track(reader, "serial-z", ready)
	}()
	t.Cleanup(session.Close)
	if _, err := io.WriteString(writer, adbTestFrame("", managedDeviceRow)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal(context.Cause(ctx))
	}
	return session, writer, ready
}

func TestTransportSessionServerExitBeforeReadyReturn(t *testing.T) {
	server, _ := newManagedTestServer(t)
	var exit context.CancelCauseFunc
	server.ctx, exit = context.WithCancelCause(server.ctx)
	session, _, ready := pipeTracker(t, server)
	// The first snapshot matched, but exchange has not propagated server exit yet.
	exit(ErrManagedServerLost)
	got, err := session.awaitReady(ready)
	if got != nil || !errors.Is(err, ErrManagedServerLost) || !errors.Is(err, ErrTransportLost) {
		t.Fatalf("startup after server exit = %v, %v", got, err)
	}
	select {
	case <-session.Done():
	default:
		t.Fatal("startup returned before tracker cleanup")
	}
}

func TestTransportSessionValidUpdates(t *testing.T) {
	server, listener := newManagedTestServer(t)
	session, writer, ready := pipeTracker(t, server)
	if _, err := session.awaitReady(ready); err != nil {
		t.Fatal(err)
	}
	for _, rows := range []string{managedDeviceRow, managedDeviceRow + "other device transport_id:10\n", managedDeviceRow} {
		if _, err := io.WriteString(writer, adbTestFrame("", rows)); err != nil {
			t.Fatal(err)
		}
	}
	// This write can finish only after the tracker validates the last update
	// and starts reading the next frame.
	if _, err := io.WriteString(writer, "0"); err != nil {
		t.Fatal(err)
	}
	expectADBRequest(t, listener, "host:transport-id:9", "OKAY")
	if err := session.CheckTransport(session.ctx); err != nil {
		t.Fatal(err)
	}
}
