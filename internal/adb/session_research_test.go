package adb

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

// TestManagedTransportSessionLoopback uses the installed ADB server and a
// synthetic TCP peer. It never opens a device service or starts an emulator.
func TestManagedTransportSessionLoopback(t *testing.T) {
	if os.Getenv("DROIDCTL_ADB_LOOPBACK") != "session" {
		t.Skip("requires an isolated host and session loopback mode")
	}
	// Keep generated keys and automatic discovery away from the user's devices.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ANDROID_USER_HOME", home)
	t.Setenv("ADB_MDNS_AUTO_CONNECT", "")
	t.Setenv("ADB_LOCAL_TRANSPORT_MAX_PORT", "0")

	ctx, cancel := context.WithTimeout(researchInterruptContext(t), 45*time.Second)
	defer cancel()
	server, err := StartManagedServer(ctx, Config{})
	if err != nil {
		t.Fatalf("managed server startup: %s", sessionFailureLabel(err))
	}
	defer func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
	}()
	devices, err := server.ListDevices(ctx)
	if err != nil {
		t.Fatalf("managed discovery: %s", sessionFailureLabel(err))
	}
	if len(devices) != 0 {
		t.Fatal("expected an empty managed server")
	}

	p := newLoopbackPeer(t, ctx, server.socket)
	first := p.connect(t, false)
	id := p.waitDevice(t, true)
	devices, err = server.ListDevices(ctx)
	if err != nil {
		t.Fatalf("managed discovery: %s", sessionFailureLabel(err))
	}
	if len(devices) != 1 || devices[0].Serial != p.serial || devices[0].TransportID == nil || *devices[0].TransportID != id {
		t.Fatal("managed discovery did not identify the synthetic peer")
	}
	selected := devices[0]
	start := func(parent context.Context) *TransportSession {
		t.Helper()
		session, err := server.TrackTransport(parent, selected)
		if err != nil {
			t.Fatalf("tracker startup: %s", sessionFailureLabel(err))
		}
		t.Cleanup(session.Close)
		if err := session.CheckTransport(ctx); err != nil {
			t.Fatalf("transport selection: %s", sessionFailureLabel(err))
		}
		return session
	}

	// End two trackers while the peer stays online. A new tracker must still work.
	child, stop := context.WithCancel(ctx)
	defer stop()
	canceled := start(child)
	stop()
	waitForSessionLoss(t, ctx, canceled, context.Canceled)
	closed := start(ctx)
	closeSessionConcurrently(t, ctx, closed, 4)
	waitForSessionLoss(t, ctx, closed, context.Canceled)
	t.Log("Caller cancellation and four concurrent Close calls completed")

	original := start(ctx)
	if err := checkNoOpen(first); err != nil {
		t.Fatal(err)
	}
	// Invalidation can precede Done while the tracker cleans up.
	if err := original.err(); err != nil {
		t.Fatalf("session ended before TCP disconnect: %s", sessionFailureLabel(err))
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	replacement := p.accept(t)
	if after := p.waitDevice(t, true); after != id {
		t.Fatalf("TCP reconnect changed transport ID from %d to %d", id, after)
	}
	waitForSessionLoss(t, ctx, original, ErrTransportLost)
	// A fresh selection is a control for ID retention, never a session retry.
	if err := server.CheckTransport(ctx, &id); err != nil {
		t.Fatalf("fresh selection: %s", sessionFailureLabel(err))
	}
	if err := checkNoOpen(replacement); err != nil {
		t.Fatal(err)
	}
	t.Logf("TCP reconnect retained ID %d. The original session rejected it and fresh selection succeeded.", id)
}

func waitForSessionLoss(t *testing.T, ctx context.Context, session *TransportSession, cause error) {
	t.Helper()
	select {
	case <-session.Done():
	case <-ctx.Done():
		t.Fatal("tracker did not stop:", ctx.Err())
	}
	if ctx.Err() != nil {
		t.Fatal(ctx.Err())
	}
	if err := context.Cause(session.ctx); !errors.Is(err, cause) {
		t.Fatalf("tracker stopped with %s, want %s", sessionFailureLabel(err), sessionFailureLabel(cause))
	}
	if err := session.CheckTransport(ctx); !errors.Is(err, ErrTransportLost) || !errors.Is(err, cause) {
		t.Fatalf("check after shutdown = %s, want transport loss with %s", sessionFailureLabel(err), sessionFailureLabel(cause))
	}
}

// Managed server errors can carry raw ADB stderr. Only log fixed labels.
func sessionFailureLabel(err error) string {
	switch {
	case err == nil:
		return "no error"
	case errors.Is(err, ErrManagedServerLost):
		return "server lost"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline exceeded"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, io.EOF):
		return "unexpected EOF"
	case errors.Is(err, ErrTransportLost):
		return "transport lost"
	default:
		return "unknown error"
	}
}

func TestSessionFailureLabel(t *testing.T) {
	var stderr managedStderr
	if _, err := stderr.Write([]byte("synthetic-private-value")); err != nil {
		t.Fatal(err)
	}
	serverExit := stderr.withDiagnostic(ErrManagedServerLost)
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"tracker", serverExit, "server lost"},
		{"probe", errors.Join(ErrTransportLost, serverExit), "server lost"},
		{"canceled", errors.Join(ErrTransportLost, context.Canceled), "canceled"},
		{"EOF", io.EOF, "unexpected EOF"},
		{"timeout", context.DeadlineExceeded, "deadline exceeded"},
		{"transport", ErrTransportLost, "transport lost"},
		{"unknown", stderr.withDiagnostic(nil), "unknown error"},
		{"success", nil, "no error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sessionFailureLabel(tc.err); got != tc.want {
				t.Errorf("unexpected diagnostic label, want %q", tc.want)
			}
		})
	}
}
