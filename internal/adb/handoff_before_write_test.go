package adb

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// Pause after the session check, before forwarding any bytes to the socket.
type pausedMarkerConn struct {
	net.Conn
	ready  chan struct{}
	resume chan struct{}
	ctx    context.Context
}

func (c *pausedMarkerConn) Write(p []byte) (int, error) {
	close(c.ready)
	select {
	case <-c.resume:
		return c.Conn.Write(p)
	case <-c.ctx.Done():
		return 0, c.ctx.Err()
	}
}

func TestHandoffLossBeforeSocketWrite(t *testing.T) {
	for _, tc := range []struct {
		name       string
		delayClose bool
	}{
		{"session cancellation closes socket", false},
		{"delayed close control", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, listener := newManagedTestServer(t)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			session, tracker := startTestSession(t, ctx, server, listener)
			defer session.Close()
			ready, resume := make(chan struct{}), make(chan struct{})
			exchange := func(dispatch context.Context, selector string, selected func(net.Conn) error) error {
				if tc.delayClose {
					// Negative control: model a delayed cancellation callback by
					// retaining the caller deadline but keeping the socket open.
					dispatch = ctx
				}
				return server.exchange(dispatch, selector, func(conn net.Conn) error {
					return selected(&pausedMarkerConn{conn, ready, resume, ctx})
				})
			}
			probe, result := pendingTransportCheck(t, ctx, func(ctx context.Context) error {
				return session.sendMarkerVia(ctx, "paused", exchange)
			}, listener)
			if _, err := io.WriteString(probe, "OKAY"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-ready:
			case <-ctx.Done():
				t.Fatal("marker did not reach the write boundary")
			}
			if _, err := io.WriteString(tracker, "0000"); err != nil {
				t.Fatal(err)
			}
			waitForSessionLoss(t, ctx, session, ErrTransportLost)
			if !tc.delayClose {
				var first [1]byte
				if n, err := io.ReadFull(probe, first[:]); n != 0 || !errors.Is(err, io.EOF) {
					t.Fatalf("before resume: got %d bytes and %v, want no bytes and EOF", n, err)
				}
			}
			close(resume)
			if tc.delayClose {
				if got, err := readADBString(probe); err != nil || got != "shell:echo droidctl-paused" {
					t.Fatalf("control marker = %q, %v", got, err)
				}
			}
			select {
			case err := <-result:
				if !errors.Is(err, ErrTransportLost) || ctx.Err() != nil {
					t.Fatalf("dispatch = %v, want transport loss", err)
				}
				wantClosed := !tc.delayClose
				if errors.Is(err, net.ErrClosed) != wantClosed {
					t.Fatalf("dispatch = %v, want net.ErrClosed = %t", err, wantClosed)
				}
			case <-ctx.Done():
				t.Fatal("dispatch did not finish")
			}
		})
	}
}
