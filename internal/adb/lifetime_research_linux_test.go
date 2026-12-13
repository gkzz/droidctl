//go:build linux

package adb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

const (
	adbLifetimeTestEnv = "DROIDCTL_ADB_LIFETIME_CHILD"
	childSubreaper     = 36 // PR_SET_CHILD_SUBREAPER
	adbLifetimeTimeout = 5 * time.Second
)

func TestADBServerLifetime(t *testing.T) {
	if os.Getenv("DROIDCTL_ADB_LIFETIME") != "1" {
		t.Skip("set DROIDCTL_ADB_LIFETIME=1 to run the Linux ADB process lifetime probe")
	}
	ctx := researchInterruptContext(t)
	enableResearchSubreaper(t)

	first := startADBServerLifetimeParent(t, ctx, "first")
	second := startADBServerLifetimeParent(t, ctx, "second")
	checkADBServerLifetimeVersion(t, ctx, first.socket)
	checkADBServerLifetimeVersion(t, ctx, second.socket)
	t.Log("two private servers answered host:version")

	second.stop(t, true)
	checkADBServerLifetimeVersion(t, ctx, second.socket)
	t.Log("second server still answered after its parent received SIGKILL")
	stopADBServerLifetimeOrphan(t, second.adbPID)
	second.adbPID = 0
	checkADBServerLifetimeVersion(t, ctx, first.socket)
	t.Log("first server still answered after stopping the second server")

	first.stop(t, false)
	t.Log("owned ADB servers stopped and reaped")
}

func TestADBServerLifetimeChild(t *testing.T) {
	if os.Getenv(adbLifetimeTestEnv) != "1" {
		t.Skip("helper process")
	}
	socket := os.Getenv("DROIDCTL_ADB_LIFETIME_SOCKET")
	if socket == "" {
		t.Fatal("missing private socket path")
	}
	cmd := privateResearchADB(t, socket)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start private ADB server: %v", err)
	}
	// The supervisor closes stdin for a normal exit. SIGKILL bypasses cleanup.
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	if _, err := fmt.Fprintln(os.Stdout, cmd.Process.Pid); err != nil {
		t.Fatalf("report ADB child PID: %v", err)
	}
	var release [1]byte
	_, _ = os.Stdin.Read(release[:])
}

type adbLifetimeParent struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	socket string
	adbPID int
	closed bool
}

func startADBServerLifetimeParent(t *testing.T, ctx context.Context, name string) *adbLifetimeParent {
	t.Helper()
	if err := ctx.Err(); err != nil {
		t.Fatal(err)
	}
	socket := adbTestSocketPath(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "-test.run=^TestADBServerLifetimeChild$")
	cmd.Env = append(os.Environ(),
		adbLifetimeTestEnv+"=1",
		"DROIDCTL_ADB_LIFETIME_SOCKET="+socket,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	parent := &adbLifetimeParent{cmd: cmd, stdin: stdin, socket: socket}
	t.Cleanup(func() {
		parent.stop(t, false)
		if parent.adbPID > 0 {
			stopADBServerLifetimeOrphan(t, parent.adbPID)
		}
	})

	reported := make(chan int, 1)
	go func() {
		var pid int
		if _, err := fmt.Fscanln(stdout, &pid); err != nil {
			pid = 0
		}
		reported <- pid
	}()
	parent.adbPID, err = waitForADBServerPID(ctx, reported)
	if err != nil {
		t.Fatalf("%s test parent: %v", name, err)
	}
	return parent
}

func waitForADBServerPID(ctx context.Context, reported <-chan int) (int, error) {
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case pid := <-reported:
		if pid < 1 {
			return 0, errors.New("invalid ADB child PID")
		}
		return pid, nil
	case <-time.After(adbLifetimeTimeout):
		return 0, errors.New("timed out waiting for ADB child PID")
	}
}

func TestLifetimePIDCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := waitForADBServerPID(ctx, make(chan int)); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting for PID: %v, want cancellation", err)
	}
}

func (p *adbLifetimeParent) stop(t *testing.T, abrupt bool) {
	t.Helper()
	if p.closed {
		return
	}
	p.closed = true
	if abrupt {
		if err := p.cmd.Process.Kill(); err != nil {
			t.Errorf("kill test parent: %v", err)
		}
	}
	_ = p.stdin.Close()
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	select {
	case err := <-done:
		if abrupt {
			if p.cmd.ProcessState == nil || p.cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Errorf("test parent exit = %v, want SIGKILL", err)
			}
		} else if err != nil {
			t.Errorf("wait for test parent: %v", err)
		} else {
			p.adbPID = 0 // Normal cleanup reaped the child.
		}
	case <-time.After(adbLifetimeTimeout):
		_ = p.cmd.Process.Kill()
		<-done
		t.Error("test parent did not exit in time")
	}
}

// Only signal a process that Wait4 confirms is still our unreaped child.
func stopADBServerLifetimeOrphan(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(adbLifetimeTimeout)
	sentTerm := false
	for {
		var status syscall.WaitStatus
		got, err := syscall.Wait4(pid, &status, syscall.WNOHANG, nil)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			t.Errorf("check adopted ADB server %d: %v", pid, err)
			return
		}
		if got == pid {
			return
		}
		if !sentTerm {
			if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
				t.Errorf("stop orphan: %v", err)
				return
			}
			sentTerm = true
		} else if time.Now().After(deadline) {
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				t.Errorf("kill orphan: %v", err)
				return
			}
			if _, err := syscall.Wait4(pid, &status, 0, nil); err != nil {
				t.Errorf("reap orphan: %v", err)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func checkADBServerLifetimeVersion(t *testing.T, ctx context.Context, socket string) {
	t.Helper()
	version := privateResearchQuery(t, ctx, socket, "host:version")
	if len(version) != 4 {
		t.Fatalf("ADB protocol version = %q, want four hexadecimal digits", version)
	}
	if _, err := strconv.ParseUint(version, 16, 16); err != nil {
		t.Fatalf("ADB protocol version = %q: %v", version, err)
	}
}

func setChildSubreaper(enabled bool) (bool, error) {
	const getChildSubreaper = 37 // PR_GET_CHILD_SUBREAPER
	var current int32
	_, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, getChildSubreaper, uintptr(unsafe.Pointer(&current)), 0, 0, 0, 0)
	if errno != 0 {
		return false, errno
	}
	value := uintptr(0)
	if enabled {
		value = 1
	}
	_, _, errno = syscall.Syscall6(syscall.SYS_PRCTL, childSubreaper, value, 0, 0, 0, 0)
	if errno != 0 {
		return current != 0, errno
	}
	return current != 0, nil
}

func enableResearchSubreaper(t *testing.T) {
	t.Helper()
	previous, err := setChildSubreaper(true)
	if err != nil {
		t.Fatalf("enable child subreaper: %v", err)
	}
	t.Cleanup(func() {
		if _, err := setChildSubreaper(previous); err != nil {
			t.Errorf("restore child subreaper setting: %v", err)
		}
	})
}
