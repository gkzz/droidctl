package adb

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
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

func TestManagedServerStartupFailure(t *testing.T) {
	path := writeADBScript(t, "printf 'acceptfd unavailable\\n%17000sdiscarded' '' >&2\nexit 17\n")
	server, err := StartManagedServer(t.Context(), Config{Path: &path})
	if server != nil {
		t.Cleanup(func() { _ = server.Close() })
		t.Fatal("StartManagedServer returned a server that cannot answer requests")
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 17 ||
		!strings.Contains(err.Error(), "acceptfd unavailable") ||
		!strings.Contains(err.Error(), "(truncated)") || strings.Contains(err.Error(), "discarded") {
		t.Fatalf("StartManagedServer error = %v, want exit 17 and stderr", err)
	}
}

func writeADBScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "adb")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestManagedServerLifecycle(t *testing.T) {
	for _, mode := range []string{"close", "exit"} {
		t.Run(mode, func(t *testing.T) {
			testBin, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("DROIDCTL_ADB_TEST_BINARY", testBin)
			path := writeADBScript(t, `exec "$DROIDCTL_ADB_TEST_BINARY" -test.run '^TestManagedADBChild$' -- droidctl-adb-helper "$@" 1>&2`)
			longDir := filepath.Join(t.TempDir(), strings.Repeat("x", 110))
			if err := os.Mkdir(longDir, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMPDIR", longDir)

			ctx, timeout := context.WithTimeout(t.Context(), 10*time.Second)
			defer timeout()
			startCtx, cancelStart := context.WithCancel(ctx)
			defer cancelStart()
			server, err := StartManagedServer(startCtx, Config{Path: &path})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := server.Close(); err != nil {
					t.Error(err)
				}
			})
			cancelStart()
			devices, err := server.ListDevices(ctx)
			if err != nil || len(devices) != 1 || devices[0].TransportID == nil || *devices[0].TransportID != 9 {
				t.Fatalf("ListDevices after startup context cancellation = %v, %v", devices, err)
			}

			readCtx, cancelRead := context.WithCancel(ctx)
			defer cancelRead()
			err = server.exchange(readCtx, "host:test-block", func(conn net.Conn) error {
				cancelRead()
				_, err := readADBString(conn)
				return err
			})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("blocked exchange error = %v, want cancellation", err)
			}

			if mode == "exit" {
				err = server.exchange(ctx, "host:test-exit", func(conn net.Conn) error {
					_, err := readADBString(conn)
					return err
				})
				if err == nil {
					t.Fatal("in-flight request succeeded after the child exited")
				}
				select {
				case <-server.ctx.Done():
				case <-ctx.Done():
					t.Fatal("server exit was not reported")
				}
				_, err = server.ListDevices(ctx)
				if !errors.Is(err, ErrManagedServerLost) || !strings.Contains(err.Error(), "test server exited") {
					t.Fatalf("ListDevices after exit = %v, want server loss and stderr", err)
				}
			}

			var closing sync.WaitGroup
			for range 4 {
				closing.Go(func() {
					if err := server.Close(); err != nil {
						t.Error(err)
					}
				})
			}
			closing.Wait()
			if _, err := os.Stat(filepath.Dir(server.socket)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("socket directory after Close: %v, want it removed", err)
			}
		})
	}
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
			_, err = io.WriteString(conn, "OKAY00040029")
		case "host:devices-l":
			rows := "serial-z\tdevice transport_id:9\n"
			_, err = fmt.Fprintf(conn, "OKAY%04x%s", len(rows), rows)
		case "host:test-block":
			if _, err = io.WriteString(conn, "OKAY"); err == nil {
				_, err = io.Copy(io.Discard, conn)
			}
		case "host:test-exit":
			_, _ = fmt.Fprintln(os.Stderr, "test server exited")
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
