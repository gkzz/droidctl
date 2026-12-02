package executor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestRunStreams(t *testing.T) {
	var streamed bytes.Buffer
	result, err := Run(t.Context(), Request{
		Path:  "/bin/sh",
		Args:  []string{"-c", `printf '%s' "$1"; printf '\000\377' >&2`, "helper", "a b; *"},
		Limit: 6, Stderr: &streamed,
	})
	if err != nil || result.ExitCode != 0 || string(result.Stdout) != "a b; *" ||
		len(result.Stderr) != 0 || !bytes.Equal(streamed.Bytes(), []byte{0, 255}) {
		t.Fatalf("Run = %+v, %v, streamed %v", result, err, streamed.Bytes())
	}
}

func TestRunClosedStdin(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	result, err := Run(ctx, Request{
		Path:  "/bin/sh",
		Args:  []string{"-c", "cat && printf eof"},
		Limit: 16,
	})
	if err != nil || result.ExitCode != 0 ||
		string(result.Stdout) != "eof" || len(result.Stderr) != 0 {
		t.Fatalf("Run = %+v, %v, want EOF on stdin", result, err)
	}
}

func TestRunOutputLimitWithImmediateExit(t *testing.T) {
	// Either the child exits on its own or termination wins the race.
	for range 30 {
		result, err := Run(t.Context(), Request{
			Path: "/bin/sh", Args: []string{"-c", "printf abcdef"}, Limit: 4,
		})
		if !errors.Is(err, ErrOutputLimit) || errors.Is(err, context.Canceled) ||
			string(result.Stdout) != "abcd" || (result.ExitCode != 0 && result.ExitCode != -1) {
			t.Fatalf("Run = %+v, %v", result, err)
		}
	}
}

func TestRunDeadlineAfterOutputLimit(t *testing.T) {
	releasePath := filepath.Join(t.TempDir(), "release")
	if err := syscall.Mkfifo(releasePath, 0600); err != nil {
		t.Fatal(err)
	}
	release, err := os.OpenFile(releasePath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	releaseDescendant := sync.OnceValue(func() error {
		_, writeErr := io.WriteString(release, "\n")
		return errors.Join(writeErr, release.Close())
	})
	t.Cleanup(func() {
		if err := releaseDescendant(); err != nil {
			t.Error(err)
		}
	})

	watchdog, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	stopRelease := context.AfterFunc(watchdog, func() { _ = releaseDescendant() })
	defer stopRelease()
	ctx, expire := context.WithCancelCause(watchdog)
	defer expire(nil)

	caller := deadlineAfterChildCancel{
		Context: ctx,
		expire:  func() { expire(context.DeadlineExceeded) },
	}
	result, err := Run(caller, Request{
		Path:  "/bin/sh",
		Args:  []string{"-c", `exec 3< "$1" || exit; (read -r line <&3) >&2 & printf abcdef; read -r line <&3`, "helper", releasePath},
		Limit: 4,
	})
	if watchdog.Err() != nil {
		t.Fatal("watchdog expired while waiting for Run to close inherited pipes")
	}
	if !errors.Is(err, ErrOutputLimit) || !errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) || string(result.Stdout) != "abcd" {
		t.Fatalf("Run = %+v, %v", result, err)
	}
}

type deadlineAfterChildCancel struct {
	context.Context
	expire func()
}

func (ctx deadlineAfterChildCancel) Err() error { return context.Cause(ctx.Context) }

// Hide the embedded cancel context so Go registers propagation via AfterFunc.
func (ctx deadlineAfterChildCancel) Value(key any) any {
	return context.WithoutCancel(ctx.Context).Value(key)
}

func (ctx deadlineAfterChildCancel) AfterFunc(f func()) func() bool {
	stop := context.AfterFunc(ctx.Context, f)
	return func() bool {
		stopped := stop()
		if stopped {
			// Go unregisters propagation when Run cancels its child context.
			ctx.expire()
		}
		return stopped
	}
}

func TestRunStreamLimits(t *testing.T) {
	for _, tc := range []struct {
		name, script        string
		streamStdout        bool
		wantOut, wantErrOut string
		wantErr             error
	}{
		{name: "both at limit", script: "printf abcd; printf 1234 >&2", wantOut: "abcd", wantErrOut: "1234"},
		{name: "stderr over limit", script: "printf 123456 >&2", wantErrOut: "1234", wantErr: ErrOutputLimit},
		{name: "streaming over limit", script: "printf abcdef", streamStdout: true, wantOut: "abcd", wantErr: ErrOutputLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var streamed bytes.Buffer
			req := Request{Path: "/bin/sh", Args: []string{"-c", tc.script}, Limit: 4}
			if tc.streamStdout {
				req.Stdout = &streamed
			}
			result, err := Run(t.Context(), req)
			stdout := string(result.Stdout)
			if tc.streamStdout {
				if len(result.Stdout) != 0 {
					t.Fatalf("captured streamed stdout: %q", result.Stdout)
				}
				stdout = streamed.String()
			}
			if !errors.Is(err, tc.wantErr) || stdout != tc.wantOut || string(result.Stderr) != tc.wantErrOut {
				t.Fatalf("Run = %+v, %v, streamed %q", result, err, streamed.String())
			}
		})
	}
}

func TestRunSharedWriter(t *testing.T) {
	var shared bytes.Buffer
	result, err := Run(t.Context(), Request{
		Path: "/bin/sh", Args: []string{"-c", "printf abcd; printf 1234 >&2"},
		Limit: 4, Stdout: &shared, Stderr: &shared,
	})
	got := shared.String()
	if err != nil || result.ExitCode != 0 || len(result.Stdout) != 0 || len(result.Stderr) != 0 ||
		(got != "abcd1234" && got != "1234abcd") {
		t.Fatalf("Run = %+v, %v, shared writer %q", result, err, got)
	}
}

func TestRunPartialWriterFailure(t *testing.T) {
	writerErr := errors.New("fixture writer failure")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var streamed bytes.Buffer
	result, err := Run(ctx, Request{
		Path: "/bin/sh", Args: []string{"-c", "printf abcd; exec sleep 30"}, Limit: 4,
		Stdout: writerFunc(func(p []byte) (int, error) {
			n, _ := streamed.Write(p[:1])
			return n, writerErr
		}),
	})
	if !errors.Is(err, writerErr) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		result.ExitCode != -1 || len(result.Stdout) != 0 || streamed.String() != "a" {
		t.Fatalf("Run = %+v, %v, streamed %q", result, err, streamed.String())
	}
}

func TestRunFailures(t *testing.T) {
	writerErr := errors.New("fixture writer failure")
	for _, tc := range []struct {
		name, script string
		writer       io.Writer
		wantErr      error
		wantCode     int
		wantOutput   string
	}{
		{name: "limit", script: "printf abcdef; exec sleep 30", wantErr: ErrOutputLimit, wantCode: -1, wantOutput: "abcd"},
		{name: "writer", script: "printf abcd; exec sleep 30", writer: failingWriter{writerErr}, wantErr: writerErr, wantCode: -1},
		{name: "short write", script: "printf abcd; exec sleep 30", writer: failingWriter{}, wantErr: io.ErrShortWrite, wantCode: -1},
		{name: "exit", script: "printf abcd; exit 7", wantCode: 7, wantOutput: "abcd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			result, err := Run(ctx, Request{Path: "/bin/sh", Args: []string{"-c", tc.script}, Limit: 4, Stdout: tc.writer})
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != tc.wantCode {
				t.Fatalf("Run error = %v, want process exit error with code %d", err, tc.wantCode)
			}
			if (tc.wantErr != nil && !errors.Is(err, tc.wantErr)) || errors.Is(err, context.DeadlineExceeded) ||
				result.ExitCode != tc.wantCode || string(result.Stdout) != tc.wantOutput {
				t.Fatalf("Run = %+v, %v", result, err)
			}
		})
	}
}

func TestRunBeforeStart(t *testing.T) {
	t.Run("missing executable", func(t *testing.T) {
		result, err := Run(t.Context(), Request{Path: filepath.Join(t.TempDir(), "missing"), Limit: 4})
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("Run = %+v, %v", result, err)
		}
		if result.ExitCode != -1 {
			t.Fatalf("exit code = %d", result.ExitCode)
		}
	})
	t.Run("invalid limit", func(t *testing.T) {
		result, err := Run(t.Context(), Request{Path: "/bin/true"})
		if err == nil || result.ExitCode != -1 {
			t.Fatalf("Run = %+v, %v", result, err)
		}
	})
	for _, tc := range []struct {
		name  string
		start func(context.Context) (context.Context, context.CancelFunc)
		want  error
	}{
		{"cancel", context.WithCancel, context.Canceled},
		{"deadline", func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithTimeout(ctx, -time.Second)
		}, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := tc.start(t.Context())
			cancel()
			result, err := Run(ctx, Request{Path: "/bin/true", Limit: 4})
			if !errors.Is(err, tc.want) || result.ExitCode != -1 {
				t.Fatalf("Run = %+v, %v", result, err)
			}
		})
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestRunCancelsStartedProcess(t *testing.T) {
	deadline, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(deadline)
	defer cancel()
	var stdout bytes.Buffer
	result, err := Run(ctx, Request{
		Path: "/bin/sh", Args: []string{"-c", "printf ready; exec sleep 30"},
		Limit: 5, Stdout: cancelingWriter{dst: &stdout, cancel: cancel},
	})
	if !errors.Is(err, context.Canceled) || result.ExitCode != -1 || stdout.String() != "ready" {
		t.Fatalf("Run = %+v, %v, streamed %q", result, err, stdout.String())
	}
}

func TestRunDeadlineDuringExecution(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	result, err := Run(ctx, Request{
		Path: "/bin/sh", Args: []string{"-c", "printf ready; exec sleep 30"},
		Limit: 8,
	})
	var exitErr *exec.ExitError
	if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &exitErr) ||
		result.ExitCode != -1 || string(result.Stdout) != "ready" {
		t.Fatalf("Run = %+v, %v, want deadline and process exit errors with partial output", result, err)
	}
}

func TestRunBoundsInheritedPipes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result, err := Run(ctx, Request{
		Path: "/bin/sh", Args: []string{"-c", "sleep 2 & printf ready"},
		Limit: 5,
	})
	if !errors.Is(err, exec.ErrWaitDelay) || result.ExitCode != 0 || string(result.Stdout) != "ready" {
		t.Fatalf("Run = %+v, %v", result, err)
	}
}

type cancelingWriter struct {
	dst    io.Writer
	cancel context.CancelFunc
}

func (w cancelingWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	w.cancel()
	return n, err
}

func TestRunEnvironment(t *testing.T) {
	t.Setenv("DROIDCTL_EXECUTOR_PARENT", "parent")
	t.Setenv("DROIDCTL_EXECUTOR_CHILD", "")
	for _, tc := range []struct {
		name string
		env  []string
		want string
	}{
		{"inherit", nil, "parent:"},
		{"replace", []string{"DROIDCTL_EXECUTOR_CHILD=child"}, ":child"},
		{"empty", []string{}, ":"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Run(t.Context(), Request{
				Path: "/bin/sh", Args: []string{"-c", `printf '%s:%s' "$DROIDCTL_EXECUTOR_PARENT" "$DROIDCTL_EXECUTOR_CHILD"`},
				Env: tc.env, Limit: 32,
			})
			if err != nil || string(result.Stdout) != tc.want {
				t.Fatalf("Run stdout = %q, error = %v, want %q", result.Stdout, err, tc.want)
			}
		})
	}
}
