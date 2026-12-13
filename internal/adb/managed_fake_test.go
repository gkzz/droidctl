package adb

import (
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const managedDeviceRow = "serial-z\tdevice transport_id:9\n"

func reconnectSnapshot(t *testing.T, name string) string {
	t.Helper()
	rows, err := os.ReadFile(filepath.Join("testdata", "transport-reconnect", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(rows)
}

func newManagedTestServer(t *testing.T) (*ManagedServer, *net.UnixListener) {
	t.Helper()
	path := adbTestSocketPath(t)
	listener := listenADBTestSocket(t, path)
	identity, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return &ManagedServer{socket: path, identity: identity, ctx: t.Context()}, listener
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

func adbTestFrame(status, payload string) string {
	return fmt.Sprintf("%s%04x%s", status, len(payload), payload)
}

// Each exchange opens a new smart socket. Check the wire request before replying.
func expectADBRequest(t *testing.T, listener *net.UnixListener, want, response string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	if err := listener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- serveADBTestRequest(listener, deadline, want, response)
	}()
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Errorf("serving %q: %v", want, err)
		}
	})
}

func serveADBTestRequest(listener *net.UnixListener, deadline time.Time, want, response string) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	got, err := readADBString(conn)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("unexpected request %q", got)
	}
	_, err = io.WriteString(conn, response)
	return err
}

func writeADBScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "adb")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func managedADBTestExecutable(t *testing.T) string {
	t.Helper()
	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DROIDCTL_ADB_TEST_BINARY", testBin)
	return writeADBScript(t, `exec "$DROIDCTL_ADB_TEST_BINARY" -test.run '^TestManagedADBChild$' -- droidctl-adb-helper "$@" 1>&2`)
}

func TestManagedADBChild(t *testing.T) {
	args := flag.Args()
	if len(args) == 0 || args[0] != "droidctl-adb-helper" {
		return
	}
	if got := strings.Join(args[1:], " "); got != "-L acceptfd:3 server nodaemon" {
		t.Fatalf("unexpected ADB arguments: %s", got)
	}
	if got := syscall.Getpgrp(); got != os.Getpid() {
		t.Fatalf("ADB process group = %d, want own group %d", got, os.Getpid())
	}
	fd := os.NewFile(3, "inherited ADB listener")
	listener, err := net.FileListener(fd)
	_ = fd.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	for {
		conn, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		request, err := readADBString(conn)
		if err != nil {
			t.Fatal(err)
		}
		switch request {
		case "host:version":
			err = serveADBTestVersion(conn, listener.Addr().String())
		case "host:devices-l":
			_, err = io.WriteString(conn, adbTestFrame("OKAY", managedDeviceRow))
		case "host:test-block":
			if _, err = io.WriteString(conn, "OKAY"); err == nil {
				_, err = io.Copy(io.Discard, conn)
			}
		case "host:test-exit":
			_, _ = fmt.Fprintf(os.Stderr, "%17000s\ntest server exited\n", "")
			os.Exit(17)
		default:
			t.Fatalf("unexpected ADB request: %q", request)
		}
		_ = conn.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func serveADBTestVersion(conn net.Conn, socket string) error {
	notifyPath := os.Getenv("DROIDCTL_ADB_TEST_NOTIFY")
	if notifyPath == "" {
		_, err := io.WriteString(conn, adbTestFrame("OKAY", "0029"))
		return err
	}
	notify, err := net.Dial("unix", notifyPath)
	if err != nil {
		return err
	}
	defer func() { _ = notify.Close() }()
	if _, err := fmt.Fprintln(notify, os.Getpid(), socket); err != nil {
		return err
	}
	if response := os.Getenv("DROIDCTL_ADB_TEST_VERSION"); response != "" {
		var proceed [1]byte
		if _, err := io.ReadFull(notify, proceed[:]); err != nil {
			return err
		}
		if _, err := io.WriteString(conn, response); err != nil {
			return err
		}
	}
	// Keep the helper alive even after the parent closes the probe.
	_, err = io.Copy(io.Discard, notify)
	return err
}
