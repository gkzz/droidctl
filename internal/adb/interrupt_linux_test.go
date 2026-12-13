package adb

import (
	"context"
	"errors"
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
	enableResearchSubreaper(t)
	path := adbTestSocketPath(t)
	notify := listenADBTestSocket(t, path)
	if err := notify.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DROIDCTL_ADB_TEST_NOTIFY", path)
	t.Setenv("DROIDCTL_ADB_TEST_VERSION", "")
	t.Setenv("DROIDCTL_ADB_LOOPBACK", "tcp")
	t.Setenv("DROIDCTL_TEST_SERVER", managedADBTestExecutable(t))
	adb := writeADBScript(t, `if [ "$1" = version ]; then exit 0; fi
exec "$DROIDCTL_TEST_SERVER" "$@"`)
	t.Setenv("PATH", filepath.Dir(adb))
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Getenv("DROIDCTL_ADB_TEST_BINARY"), "-test.run=^TestADBLoopback$")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	conn, err := notify.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	setResearchDeadline(t, conn)
	var pid int
	var socket string
	if _, err := fmt.Fscan(conn, &pid, &socket); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	// Fail before the normal eight-second socket deadline if cancellation
	// does not unblock the read.
	timer := time.AfterFunc(5*time.Second, cancel)
	defer timer.Stop()
	err = cmd.Wait()
	if err == nil || cmd.ProcessState.ExitCode() != 1 {
		t.Errorf("interrupt exit = %v, want failed test", err)
	}
	if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		t.Errorf("private ADB %d was not reaped", pid)
		stopADBServerLifetimeOrphan(t, pid)
	}
	if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("private listener left behind: %v", err)
	}
}
