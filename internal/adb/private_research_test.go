package adb

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/gkzz/droidctl/internal/researchemulator"
)

// Keep signal handling active through cleanup, including while reaping an
// adopted server. A normal test exit must not look like an interrupt.
func researchInterruptContext(t *testing.T) context.Context {
	t.Helper()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	t.Cleanup(func() {
		defer stop()
		if ctx.Err() != nil {
			t.Error("ADB research interrupted")
		}
	})
	return ctx
}

func closeOnResearchInterrupt(t *testing.T, ctx context.Context, resource io.Closer) {
	t.Helper()
	stop := context.AfterFunc(ctx, func() { _ = resource.Close() })
	t.Cleanup(func() {
		stop()
		_ = resource.Close()
	})
}

// The test owns the Unix listener until cleanup, including after a server exit.
func privateResearchADB(t *testing.T, path string) *exec.Cmd {
	t.Helper()
	file, err := listenADBTestSocket(t, path).File()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	cmd := researchemulator.ADBCommand("adb", file)
	home := filepath.Dir(path)
	cmd.Env = append(os.Environ(), "HOME="+home, "ANDROID_USER_HOME="+home,
		"ADB_MDNS_AUTO_CONNECT=", "ADB_LOCAL_TRANSPORT_MAX_PORT=0")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

func privateResearchSocket(t *testing.T, ctx context.Context, path string) *net.UnixConn {
	t.Helper()
	dialer := net.Dialer{Timeout: 8 * time.Second}
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	closeOnResearchInterrupt(t, ctx, conn)
	setResearchDeadline(t, conn)
	return conn.(*net.UnixConn)
}

func privateResearchQuery(t *testing.T, ctx context.Context, path, service string) string {
	t.Helper()
	conn := privateResearchSocket(t, ctx, path)
	defer func() { _ = conn.Close() }()
	if err := sendADBRequest(conn, service); err != nil {
		t.Fatal(err)
	}
	return researchFrame(t, conn)
}

func researchFrame(t *testing.T, conn net.Conn) string {
	t.Helper()
	frame, err := readADBString(conn)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}
