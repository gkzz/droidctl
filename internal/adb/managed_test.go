package adb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestManagedServerRejectsReplacement(t *testing.T) {
	path := adbTestSocketPath(t)
	listenADBTestSocket(t, path)
	identity, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	server := &ManagedServer{socket: path, identity: identity, ctx: t.Context()}
	if err := os.Rename(path, path+".original"); err != nil {
		t.Fatal(err)
	}
	replacement := listenADBTestSocket(t, path)
	if _, err := server.ListDevices(t.Context()); !errors.Is(err, ErrManagedServerLost) {
		t.Fatalf("ListDevices error = %v, want loss of original server", err)
	}
	if err := replacement.SetDeadline(time.Now()); err != nil {
		t.Fatal(err)
	}
	if conn, err := replacement.Accept(); err == nil {
		_ = conn.Close()
		t.Fatal("connected to replacement listener")
	}
}

func TestManagedServerChecksOnlySelectedTransport(t *testing.T) {
	path := adbTestSocketPath(t)
	listener := listenADBTestSocket(t, path)
	identity, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	server := &ManagedServer{socket: path, identity: identity, ctx: t.Context()}
	requests := make(chan string, 2)
	rows := "serial-z\tdevice transport_id:9\n"
	go serveADBTestRequest(listener, fmt.Sprintf("OKAY%04x%s", len(rows), rows), requests)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	// The device disappeared after discovery. There is no fallback by serial.
	devices, err := server.ListDevices(ctx)
	if err != nil || len(devices) != 1 {
		t.Fatalf("ListDevices = %v, %v", devices, err)
	}
	if got := <-requests; got != "host:devices-l" {
		t.Fatalf("discovery request = %q", got)
	}
	go serveADBTestRequest(listener, "FAIL0013transport not found", requests)
	if err := server.CheckTransport(ctx, devices[0].TransportID); err == nil || !strings.Contains(err.Error(), "transport not found") {
		t.Fatalf("CheckTransport = %v, want transport failure", err)
	}
	if got := <-requests; got != "host:transport-id:9" {
		t.Fatalf("transport request = %q", got)
	}
}

func adbTestSocketPath(t *testing.T) string {
	t.Helper()
	// macOS limits Unix socket paths to 103 bytes.
	dir, err := os.MkdirTemp("/tmp", "droidctl-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return filepath.Join(dir, "adb.sock")
}

func listenADBTestSocket(t *testing.T, path string) *net.UnixListener {
	t.Helper()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

func serveADBTestRequest(listener *net.UnixListener, response string, requests chan<- string) {
	conn, err := listener.Accept()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	var length [4]byte
	if _, err := io.ReadFull(conn, length[:]); err != nil {
		return
	}
	size, err := strconv.ParseUint(string(length[:]), 16, 16)
	if err != nil {
		return
	}
	request := make([]byte, size)
	if _, err := io.ReadFull(conn, request); err != nil {
		return
	}
	requests <- string(request)
	_, _ = io.WriteString(conn, response)
}
