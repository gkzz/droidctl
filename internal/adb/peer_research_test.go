package adb

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A synthetic transport speaks ADB packets, distinct from the host smart socket.
func writePeerPacket(w io.Writer, command string, local, remote uint32, payload string) error {
	code := binary.LittleEndian.Uint32([]byte(command))
	var sum uint32
	for i := 0; i < len(payload); i++ {
		sum += uint32(payload[i])
	}
	header := [6]uint32{code, local, remote, uint32(len(payload)), sum, ^code}
	if err := binary.Write(w, binary.LittleEndian, header); err != nil {
		return err
	}
	_, err := io.WriteString(w, payload)
	return err
}

var errPeerIdle = errors.New("no peer packet before deadline")

func readPeerPacket(peer net.Conn) (command string, id uint32, payload string, err error) {
	var header [24]byte
	n, err := io.ReadFull(peer, header[:])
	if err != nil {
		if n != 0 {
			return "", 0, "", fmt.Errorf("partial ADB header: %w", err)
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return "", 0, "", errPeerIdle
		}
		return "", 0, "", err
	}
	size := binary.LittleEndian.Uint32(header[12:])
	if size > 4096 {
		return "", 0, "", fmt.Errorf("unexpected peer packet size %d", size)
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(peer, data); err != nil {
		return "", 0, "", fmt.Errorf("partial ADB payload: %w", err)
	}
	return string(header[:4]), binary.LittleEndian.Uint32(header[4:]), strings.TrimRight(string(data), "\x00"), nil
}

// A timeout is a quiet window only when no part of a packet has arrived.
func checkNoOpen(peer net.Conn) error {
	if err := peer.SetReadDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
		return err
	}
	for {
		cmd, _, marker, err := readPeerPacket(peer)
		if errors.Is(err, errPeerIdle) {
			return nil
		}
		if err != nil {
			return err
		}
		if cmd != "CLSE" {
			return fmt.Errorf("unexpected %s on peer: %q", cmd, marker)
		}
	}
}

func expectPeerOpen(t *testing.T, peer net.Conn, label, marker string) uint32 {
	t.Helper()
	setResearchDeadline(t, peer)
	for {
		command, id, service, err := readPeerPacket(peer)
		if err != nil {
			t.Fatal(err)
		}
		if command == "CLSE" {
			continue
		}
		t.Logf("%s peer received %s: %q", label, command, service)
		if command != "OPEN" || service != marker {
			t.Fatalf("expected OPEN %q", marker)
		}
		return id
	}
}

const delayedSelection = "shell:echo droidctl-delayed-selection"

func verifyReplacement(t *testing.T, peer, pending, pinned net.Conn, reusedID bool, control func(string)) error {
	t.Helper()
	if pending != nil {
		if err := checkNoOpen(peer); err != nil {
			return err
		}
		setResearchDeadline(t, pending)
		if err := verifyDisconnect(t, peer, "pending", readADBStatus(pending)); err != nil {
			return err
		}
	}
	setResearchDeadline(t, pinned)
	if err := verifyDisconnect(t, peer, "stale", sendADBRequest(pinned, "shell:echo droidctl-stale")); err != nil {
		return err
	}
	if pending != nil && reusedID {
		control(delayedSelection)
	}
	control("shell:echo droidctl-fresh")
	return checkNoOpen(peer)
}

func verifyDisconnect(t *testing.T, peer net.Conn, label string, outcome error) error {
	t.Helper()
	t.Logf("%s client outcome: %v", label, outcome)
	// Check the peer even when the client timed out or unexpectedly got OKAY.
	observed := checkNoOpen(peer)
	switch {
	case outcome == nil:
		return errors.Join(fmt.Errorf("unexpected %s OKAY", label), observed)
	case errors.Is(outcome, errADBRejected), errors.Is(outcome, io.EOF), errors.Is(outcome, syscall.ECONNRESET), errors.Is(outcome, syscall.EPIPE):
		return observed
	default:
		return errors.Join(fmt.Errorf("%s INCONCLUSIVE: %w", label, outcome), observed)
	}
}
