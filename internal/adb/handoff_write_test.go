package adb

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
)

// Model a socket that reports loss before returning from Write. Accepted
// bytes describe the local write only, not delivery to an ADB peer.
type markerWriteSocket struct {
	net.Conn
	accepted   int
	reportLoss func()
	writes     int
	prefix     string
}

func (c *markerWriteSocket) Write(p []byte) (int, error) {
	c.writes++
	n := min(c.accepted, len(p))
	c.prefix += string(p[:n])
	if c.writes == 1 {
		c.reportLoss()
	}
	if n < len(p) {
		return n, io.ErrClosedPipe
	}
	return n, nil
}

func TestHandoffMarkerLossDuringWrite(t *testing.T) {
	frame := adbTestFrame("", "shell:echo droidctl-test")
	for _, tc := range []struct {
		name     string
		accepted int
	}{
		{"before first byte", 0},
		{"after length prefix", 4},
		{"after full frame", len(frame)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := &ManagedServer{ctx: t.Context()}
			session, tracker, _ := pipeTracker(t, server)
			socket := &markerWriteSocket{accepted: tc.accepted, reportLoss: func() {
				if _, err := io.WriteString(tracker, "0000"); err != nil {
					t.Fatal(err)
				}
				<-session.ctx.Done()
				if !errors.Is(context.Cause(session.ctx), ErrTransportLost) {
					t.Fatal(context.Cause(session.ctx))
				}
			}}
			selections := 0
			exchange := func(ctx context.Context, selector string, selected func(net.Conn) error) error {
				selections++
				if selector != "host:transport-id:9" {
					t.Fatalf("unexpected selector %q", selector)
				}
				return errors.Join(selected(socket), ctx.Err())
			}
			err := session.sendMarkerVia(t.Context(), "test", exchange)
			if !errors.Is(err, ErrTransportLost) {
				t.Fatalf("write error = %v, want transport loss", err)
			}
			for _, cause := range []error{ErrTransportLost, context.Canceled} {
				if strings.Count(err.Error(), cause.Error()) > 1 {
					t.Errorf("duplicate %v in %v", cause, err)
				}
			}
			if errors.Is(err, io.ErrClosedPipe) != (tc.accepted < len(frame)) {
				t.Errorf("write error = %v, accepted %d bytes", err, tc.accepted)
			}
			if err := session.sendMarkerVia(t.Context(), "again", exchange); !errors.Is(err, ErrTransportLost) {
				t.Errorf("second dispatch = %v", err)
			}
			if socket.prefix != frame[:tc.accepted] {
				t.Errorf("accepted bytes = %q, want %q", socket.prefix, frame[:tc.accepted])
			}
			if selections != 1 || socket.writes != 1 {
				t.Errorf("selections = %d, writes = %d, want one of each", selections, socket.writes)
			}
		})
	}
}

// Exercise the final check without the exchange or session wrapper, which
// also check for cancellation and could mask a missing check here.
func TestWriteSelectedMarkerAfterWrite(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"caller canceled", context.Canceled},
		{"server stopped", ErrManagedServerLost},
		{"transport lost", ErrTransportLost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			serverCtx, stopServer := context.WithCancelCause(t.Context())
			defer stopServer(nil)
			sessionCtx, stopSession := context.WithCancelCause(t.Context())
			defer stopSession(nil)
			session := &TransportSession{ctx: sessionCtx, server: &ManagedServer{ctx: serverCtx}}
			frame := adbTestFrame("", "shell:echo droidctl-test")
			socket := &markerWriteSocket{accepted: len(frame)}
			switch tc.want {
			case context.Canceled:
				socket.reportLoss = cancel
			case ErrManagedServerLost:
				socket.reportLoss = func() { stopServer(ErrManagedServerLost) }
			case ErrTransportLost:
				socket.reportLoss = func() { stopSession(ErrTransportLost) }
			}
			err := session.writeSelectedMarker(ctx, socket, "test")
			if socket.writes != 1 || socket.prefix != frame {
				t.Fatalf("writes = %d, accepted %q, want one complete frame", socket.writes, socket.prefix)
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("after successful write: %v, want %v", err, tc.want)
			}
		})
	}
}
