package adb

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestHandoffRoutingMarker(t *testing.T) {
	for _, tc := range []struct{ command, service, want string }{
		{"OPEN", "shell:echo droidctl-run1-probe", "fail"},
		{"OPEN", "shell:echo droidctl-run1-control", "inconclusive"},
		{"OPEN", "shell:echo droidctl-run2-probe", "inconclusive"},
		{"WRTE", "shell:echo droidctl-run1-probe", "inconclusive"},
	} {
		t.Run(tc.command+" "+tc.service, func(t *testing.T) {
			got := replacementRoutingVerdict(t, "run1", "probe", tc.command, tc.service)
			if got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

// Only the replacement connection is observed. Leave process, boot, Maestro
// exit and guest execution unknown, and explicitly mark the coverage gap.
func replacementRoutingVerdict(t *testing.T, run, probe, command, service string) string {
	t.Helper()
	dir := t.TempDir()
	target := handoffTarget{Connection: "second-tcp"}
	host := handoffHost{Run: run, Probe: probe, Replacement: &target}
	data, err := json.Marshal(host)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "host.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	var events []handoffEvent
	if nonce, ok := strings.CutPrefix(service, "shell:echo droidctl-"+run+"-"); command == "OPEN" && ok {
		events = append(events, handoffEvent{Run: run, Nonce: nonce, Target: target})
	}
	lines := observerLines(t, "routing", run, events, true)
	if err := os.WriteFile(filepath.Join(dir, "routing.jsonl"), []byte(strings.Join(lines, "\n")), 0600); err != nil {
		t.Fatal(err)
	}
	if err := exportHandoff(dir); err != nil {
		t.Fatal(err)
	}
	return readHandoff(t, filepath.Join(dir, "evidence.json")).verdict("")
}

// Deliberately reselect a stale ID on a fresh socket to exercise the detector.
// The synthetic peer never executes a command on Android.
func TestHandoffRoutingLoopback(t *testing.T) {
	if os.Getenv("DROIDCTL_ADB_LOOPBACK") != "handoff" {
		t.Skip("requires an isolated host and handoff loopback mode")
	}
	ctx, server := startManagedLoopback(t)
	p := newLoopbackPeer(t, ctx, server.socket)
	first := p.connect(t, false)
	id := p.waitDevice(t, true)
	devices, err := server.ListDevices(ctx)
	if err != nil || len(devices) != 1 || devices[0].Serial != p.serial ||
		devices[0].TransportID == nil || *devices[0].TransportID != id {
		t.Fatal("managed discovery did not identify the original peer")
	}
	session, err := server.TrackTransport(ctx, devices[0])
	if err != nil {
		t.Fatalf("tracker startup: %s", sessionFailureLabel(err))
	}
	t.Cleanup(session.Close)
	control := rand.Text()
	if err := session.sendHandoffMarker(ctx, control); err != nil {
		t.Fatalf("original dispatch: %s", sessionFailureLabel(err))
	}
	expectPeerOpen(t, first, "original", "shell:echo droidctl-"+control)
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second := p.accept(t)
	after := p.waitDevice(t, true)
	waitForSessionLoss(t, ctx, session, ErrTransportLost)
	if err := session.sendHandoffMarker(ctx, rand.Text()); !errors.Is(err, ErrTransportLost) {
		t.Fatalf("dispatch after loss: %s", sessionFailureLabel(err))
	}
	if err := checkNoOpen(second); err != nil {
		t.Fatal(err)
	}
	t.Log("Original session rejected dispatch after observed loss")

	if after != id {
		t.Skipf("cannot exercise stale routing: reconnect changed transport ID from %d to %d", id, after)
	}
	// Only the negative control below bypasses the invalidated session.
	run, probe := rand.Text(), rand.Text()
	conn := p.selectID(t, id)
	defer func() { _ = conn.Close() }()
	if err := writeADBRequest(conn, "shell:echo droidctl-"+run+"-"+probe); err != nil {
		t.Fatal(err)
	}
	setResearchDeadline(t, second)
	command, _, service, err := readPeerPacket(second)
	if err != nil {
		t.Fatal(err)
	}
	if got := replacementRoutingVerdict(t, run, probe, command, service); got != "fail" {
		t.Fatalf("expected stale routing violation, got %s", got)
	}
	t.Logf("Reused ID %d. Replacement OPEN detected as a routing violation without guest evidence.", id)
}

// Synthetic peers only. The observer verifies OPEN independently of the write.
// Loss can still precede the tracker notification.
func (s *TransportSession) sendHandoffMarker(ctx context.Context, nonce string) error {
	return s.sendMarkerVia(ctx, nonce, s.server.exchange)
}

func (s *TransportSession) sendMarkerVia(ctx context.Context, nonce string,
	exchange func(context.Context, string, func(net.Conn) error) error,
) error {
	if err := s.err(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	interrupt := context.AfterFunc(s.ctx, cancel)
	defer interrupt()
	selector := "host:transport-id:" + strconv.FormatUint(s.id, 10)
	err := exchange(ctx, selector, func(conn net.Conn) error {
		return s.writeSelectedMarker(ctx, conn, nonce)
	})
	if err != nil {
		s.stop(err)
	}
	return markerDispatchError(s.err(), err)
}

// The tracker, write and exchange can report the same cause. Keep distinct
// errors from each layer, including a socket error after tracker cancellation.
func markerDispatchError(sessionErr, exchangeErr error) error {
	if exchangeErr == nil || errors.Is(sessionErr, exchangeErr) {
		return sessionErr
	}
	if group, ok := exchangeErr.(interface{ Unwrap() []error }); ok {
		for _, cause := range group.Unwrap() {
			sessionErr = markerDispatchError(sessionErr, cause)
		}
		return sessionErr
	}
	return errors.Join(sessionErr, exchangeErr)
}

func (s *TransportSession) writeSelectedMarker(ctx context.Context, conn net.Conn, nonce string) error {
	if err := errors.Join(s.err(), ctx.Err(), context.Cause(s.server.ctx)); err != nil {
		return err
	}
	err := writeADBRequest(conn, "shell:echo droidctl-"+nonce)
	return errors.Join(err, s.err(), ctx.Err(), context.Cause(s.server.ctx))
}
