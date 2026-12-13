package adb

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Interrupt a separate test process while its private server withholds host:version.
// Adopt the fake server on regression so this test can still reap it.
func TestLoopbackInterrupt(t *testing.T) {
	if args := flag.Args(); len(args) == 2 && args[0] == "interrupt-child" {
		startLoopbackProbe(t, "tcp", args[1])
		t.Fatal("expected an interrupted startup")
	}
	enableResearchSubreaper(t)
	t.Run("interrupt", func(t *testing.T) {
		runLoopbackInterrupt(t, adbTestSocketPath(t), os.Interrupt)
	})
	t.Run("forced exit", func(t *testing.T) {
		var socket string
		var pid int
		// Registered first so the supervisor has finished its own cleanup.
		t.Cleanup(func() {
			if pid > 0 && !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
				t.Errorf("supervisor left fake server %d behind", pid)
				stopADBServerLifetimeOrphan(t, pid)
			}
			if socket != "" {
				if _, err := os.Stat(filepath.Dir(socket)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("supervisor left socket directory behind: %v", err)
				}
			}
		})
		socket = adbTestSocketPath(t)
		pid = runLoopbackInterrupt(t, socket, os.Kill)
	})
}

func runLoopbackInterrupt(t *testing.T, serverSocket string, signal os.Signal) int {
	t.Helper()
	path := adbTestSocketPath(t)
	notify := listenADBTestSocket(t, path)
	if err := notify.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DROIDCTL_ADB_TEST_NOTIFY", path)
	t.Setenv("DROIDCTL_ADB_TEST_VERSION", "")
	t.Setenv("DROIDCTL_TEST_SERVER", managedADBTestExecutable(t))
	adb := writeADBScript(t, `if [ "$1" = version ]; then exit 0; fi
exec "$DROIDCTL_TEST_SERVER" "$@"`)
	t.Setenv("PATH", filepath.Dir(adb))
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Getenv("DROIDCTL_ADB_TEST_BINARY"),
		"-test.run=^TestLoopbackInterrupt$", "--", "interrupt-child", serverSocket)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Join the child test before checking for adoption, including on t.Fatal.
	var pid int
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
		if pid > 0 && !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			if signal != os.Kill {
				t.Errorf("private ADB %d was not reaped", pid)
			}
			stopADBServerLifetimeOrphan(t, pid)
		}
	}()
	conn, err := notify.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	setResearchDeadline(t, conn)
	var socket string
	if _, err := fmt.Fscan(conn, &pid, &socket); err != nil {
		t.Fatal(err)
	}
	if pid < 1 {
		t.Fatalf("invalid ADB PID %d", pid)
	}
	if socket != serverSocket {
		t.Fatalf("unexpected test socket %q", socket)
	}
	if err := cmd.Process.Signal(signal); err != nil {
		t.Fatal(err)
	}
	if signal == os.Kill {
		// Leave Wait and orphan recovery to the failure-path cleanup.
		return pid
	}
	// Fail before the normal eight-second socket deadline if cancellation
	// does not unblock the read.
	timer := time.AfterFunc(5*time.Second, cancel)
	defer timer.Stop()
	err = cmd.Wait()
	if err == nil || cmd.ProcessState.ExitCode() != 1 {
		t.Errorf("interrupt exit = %v, want failed test", err)
	}
	if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("private listener left behind: %v", err)
	}
	return pid
}
