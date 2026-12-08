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

func TestManagedCheckTransportAcceptsSameIDAfterOfflineSnapshot(t *testing.T) {
	path := adbTestSocketPath(t)
	listener := listenADBTestSocket(t, path)
	identity, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	online, err := os.ReadFile("testdata/transport-reconnect/online.txt")
	if err != nil {
		t.Fatal(err)
	}
	offline, err := os.ReadFile("testdata/transport-reconnect/offline.txt")
	if err != nil {
		t.Fatal(err)
	}
	server := &ManagedServer{socket: path, identity: identity, ctx: t.Context()}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	requests := make(chan string, 4)
	for _, step := range []struct {
		state State
		rows  []byte
	}{
		{"device", online},
		{"offline", offline},
		{"device", online},
	} {
		go serveADBTestRequest(listener, fmt.Sprintf("OKAY%04x%s", len(step.rows), step.rows), requests)
		devices, err := server.ListDevices(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := <-requests; got != "host:devices-l" {
			t.Fatalf("discovery request = %q", got)
		}
		if len(devices) != 1 || devices[0].State != step.state ||
			devices[0].TransportID == nil || *devices[0].TransportID != 1 {
			t.Fatalf("discovery = %v, want one %s transport with ID 1", devices, step.state)
		}
	}

	// Selection checks the current transport. A successful reply leaves
	// continuity across the offline snapshot to the caller.
	go serveADBTestRequest(listener, "OKAY", requests)
	originalID := uint64(1)
	if err := server.CheckTransport(ctx, &originalID); err != nil {
		t.Fatal(err)
	}
	if got := <-requests; got != "host:transport-id:1" {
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
	path := writeADBScript(t, "printf 'discarded%17000sacceptfd unavailable\\n' '' >&2\nexit 17\n")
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

func TestManagedStderr(t *testing.T) {
	full := strings.Repeat("a", managedStderrLimit)
	for _, tc := range []struct {
		name      string
		chunks    []string
		want      string
		truncated bool
	}{
		{name: "empty"},
		{name: "multiple writes", chunks: []string{"first", "", "second"}, want: "firstsecond"},
		{name: "exact limit", chunks: []string{full}, want: full},
		{name: "oversized write", chunks: []string{"old", "discard" + full[:len(full)-3] + "end"}, want: full[:len(full)-3] + "end", truncated: true},
		{name: "wrap across writes", chunks: []string{full[:len(full)-2], "bcde", "fg"}, want: full[:len(full)-6] + "bcdefg", truncated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr managedStderr
			for _, chunk := range tc.chunks {
				if n, err := stderr.Write([]byte(chunk)); n != len(chunk) || err != nil {
					t.Fatalf("Write returned %d, %v, want %d, nil", n, err, len(chunk))
				}
			}
			cause := errors.New("process failed")
			got := stderr.withDiagnostic(cause)
			if !errors.Is(got, cause) {
				t.Fatal("diagnostic lost the process error")
			}
			want := cause.Error()
			if tc.want != "" {
				label := "ADB stderr"
				if tc.truncated {
					label += " (truncated)"
				}
				want += fmt.Sprintf("\n%s: %q", label, tc.want)
			}
			if got.Error() != want {
				t.Fatalf("diagnostic differs from expected stderr (%d retained bytes, truncated = %t)", len(tc.want), tc.truncated)
			}
		})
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
			path := managedADBTestExecutable(t)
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

func TestManagedServerReadinessFailure(t *testing.T) {
	for _, tc := range []struct {
		name        string
		deadline    time.Duration
		cancelProbe bool
		response    string
		want        error
	}{
		{name: "probe timeout", deadline: 15 * time.Second, want: context.DeadlineExceeded},
		{name: "caller deadline", deadline: 2 * time.Second, want: context.DeadlineExceeded},
		{name: "caller cancellation", deadline: 15 * time.Second, cancelProbe: true, want: context.Canceled},
		{name: "invalid version", deadline: 15 * time.Second, response: "OKAY0004oops"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			notifyPath := adbTestSocketPath(t)
			notify := listenADBTestSocket(t, notifyPath)
			if err := notify.SetDeadline(time.Now().Add(tc.deadline)); err != nil {
				t.Fatal(err)
			}
			t.Setenv("DROIDCTL_ADB_TEST_NOTIFY", notifyPath)
			t.Setenv("DROIDCTL_ADB_TEST_VERSION", tc.response)
			path := managedADBTestExecutable(t)

			ctx, cancel := context.WithTimeout(t.Context(), tc.deadline)
			defer cancel()
			done := make(chan struct{})
			var startErr error
			go func() {
				defer close(done)
				server, err := StartManagedServer(ctx, Config{Path: &path})
				if server != nil {
					t.Error("startup returned a server")
					err = errors.Join(err, server.Close())
				}
				startErr = err
			}()
			// Always join startup, including when helper synchronization fails.
			t.Cleanup(func() {
				cancel()
				<-done
			})

			conn, err := notify.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			var pid int
			var socket string
			if _, err := fmt.Fscan(conn, &pid, &socket); err != nil {
				t.Fatal(err)
			}
			// Leave a connection queued on the inherited listener. It can only
			// close after both the helper and the parent's listener release it.
			pending, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = pending.Close() }()
			if tc.cancelProbe {
				cancel()
			}
			if tc.response != "" {
				// Send the response only after the second connection is queued.
				if _, err := conn.Write([]byte{1}); err != nil {
					t.Fatal(err)
				}
			}

			<-done
			err = startErr
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ProcessState.Pid() != pid ||
				!exitErr.Sys().(syscall.WaitStatus).Signaled() {
				t.Fatalf("startup error = %v, want reaped helper %d", err, pid)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("startup error = %v, want %v", err, tc.want)
			}
			if tc.response != "" && !strings.Contains(err.Error(), "invalid ADB server version") {
				t.Fatalf("startup error = %v, want invalid version", err)
			}
			if tc.name == "probe timeout" && ctx.Err() != nil {
				t.Fatalf("caller context ended before readiness failed: %v", ctx.Err())
			}
			if tc.name == "caller deadline" && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				t.Fatalf("caller context = %v, want deadline exceeded", ctx.Err())
			}
			for _, path := range []string{socket, filepath.Dir(socket)} {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("after startup failure, Lstat(%q) = %v, want removal", path, err)
				}
			}
			if err := pending.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			var b [1]byte
			if _, err := pending.Read(b[:]); !errors.Is(err, io.EOF) && !errors.Is(err, syscall.ECONNRESET) {
				t.Fatalf("queued connection read = %v, want closed listener", err)
			}
		})
	}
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
			rows := "serial-z\tdevice transport_id:9\n"
			_, err = fmt.Fprintf(conn, "OKAY%04x%s", len(rows), rows)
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
		_, err := io.WriteString(conn, "OKAY00040029")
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
