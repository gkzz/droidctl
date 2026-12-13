package adb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestManagedServerRejectsReplacement(t *testing.T) {
	server, _ := newManagedTestServer(t)
	path := server.socket
	if err := os.Rename(path, path+".original"); err != nil {
		t.Fatal(err)
	}
	replacement := listenADBTestSocket(t, path)
	if _, err := server.ListDevices(t.Context()); !errors.Is(err, ErrManagedServerLost) {
		t.Fatalf("ListDevices error = %v, want loss of original server", err)
	}
	// An expired deadline can hide a connection already queued by ListDevices.
	if err := replacement.SetDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	conn, err := replacement.Accept()
	if err == nil {
		_ = conn.Close()
		t.Fatal("connected to replacement listener")
	}
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("replacement Accept error = %v, want deadline exceeded", err)
	}
}

func TestManagedServerChecksOnlySelectedTransport(t *testing.T) {
	server, listener := newManagedTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	expectADBRequest(t, listener, "host:devices-l", adbTestFrame("OKAY", managedDeviceRow))
	devices, err := server.ListDevices(ctx)
	if err != nil || len(devices) != 1 {
		t.Fatalf("ListDevices = %v, %v", devices, err)
	}

	// The device disappeared after discovery. There is no fallback by serial.
	expectADBRequest(t, listener, "host:transport-id:9", adbTestFrame("FAIL", "transport not found"))
	if err := server.CheckTransport(ctx, devices[0].TransportID); err == nil || !strings.Contains(err.Error(), "transport not found") {
		t.Fatalf("CheckTransport = %v, want transport failure", err)
	}
}

func TestManagedCheckTransportAcceptsSameIDAfterOfflineSnapshot(t *testing.T) {
	server, listener := newManagedTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	var originalID uint64
	for i, step := range []struct {
		fixture string
		state   State
	}{
		{"online.txt", "device"},
		{"offline.txt", "offline"},
		{"online.txt", "device"},
	} {
		rows := reconnectSnapshot(t, step.fixture)
		expectADBRequest(t, listener, "host:devices-l", adbTestFrame("OKAY", rows))
		devices, err := server.ListDevices(ctx)
		if err != nil {
			t.Fatalf("snapshot %d: %v", i+1, err)
		}
		if len(devices) != 1 || devices[0].State != step.state || devices[0].TransportID == nil || *devices[0].TransportID != 1 {
			t.Fatalf("snapshot %d = %v, want one %s transport with ID 1", i+1, devices, step.state)
		}
		if i == 0 {
			originalID = *devices[0].TransportID
		}
	}

	// The original ID can still be selected. That does not prove continuity.
	expectADBRequest(t, listener, "host:transport-id:1", "OKAY")
	if err := server.CheckTransport(ctx, &originalID); err != nil {
		t.Fatal(err)
	}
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
		{name: "invalid version", deadline: 15 * time.Second, response: adbTestFrame("OKAY", "oops")},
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
