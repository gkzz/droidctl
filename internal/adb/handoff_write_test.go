package adb

import (
	"context"
	"errors"
	"io"
	"net"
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
				t.Errorf("write error = %v, want transport loss", err)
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
