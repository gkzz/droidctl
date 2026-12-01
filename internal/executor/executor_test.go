package executor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestProcessHelper(t *testing.T) {
	if os.Getenv("DROIDCTL_TEST_HELPER") != "1" {
		return
	}
	args := os.Args[3:]
	switch args[0] {
	case "streams":
		_, _ = os.Stdout.Write(append([]byte{0, 255}, args[1]...))
		_, _ = io.WriteString(os.Stderr, "warning")
		os.Exit(7)
	case "wait":
		time.Sleep(10 * time.Second)
	case "write-wait":
		_, _ = io.WriteString(os.Stdout, "overflow")
		time.Sleep(10 * time.Second)
	case "inherited-pipes":
		child := exec.Command(os.Args[0], "-test.run=^TestProcessHelper$", "--", "linger")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			os.Exit(9)
		}
	case "linger":
		time.Sleep(time.Second)
	}
	os.Exit(0)
}

func TestRun(t *testing.T) {
	writerErr := errors.New("injected writer failure")
	for _, tc := range []struct {
		name, mode    string
		limit         int
		changeContext func(context.Context) (context.Context, context.CancelFunc)
		writer        io.Writer
		want          error
		exit          int
	}{
		{name: "streams", mode: "streams", limit: 64, exit: 7},
		{name: "limit", mode: "write-wait", limit: 4, want: ErrLimit, exit: -1},
		{name: "writer", mode: "write-wait", limit: 64, writer: writeFunc(func([]byte) (int, error) { return 0, writerErr }), want: writerErr, exit: -1},
		{name: "short write", mode: "write-wait", limit: 64, writer: writeFunc(func([]byte) (int, error) { return 0, nil }), want: io.ErrShortWrite, exit: -1},
		{name: "timeout", mode: "wait", limit: 64, changeContext: func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithTimeout(ctx, 100*time.Millisecond)
		}, want: context.DeadlineExceeded, exit: -1},
		{name: "cancel", mode: "wait", limit: 64, changeContext: func(ctx context.Context) (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			return ctx, cancel
		}, want: context.Canceled, exit: -1},
		{name: "inherited pipes", mode: "inherited-pipes", limit: 64, want: exec.ErrWaitDelay, exit: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if tc.changeContext != nil {
				var stop context.CancelFunc
				ctx, stop = tc.changeContext(ctx)
				defer stop()
			}
			result, err := Run(ctx, Request{
				Path: os.Args[0], Args: []string{"-test.run=^TestProcessHelper$", "--", tc.mode, "a b; *"},
				Env: append(os.Environ(), "DROIDCTL_TEST_HELPER=1", "GORACE=atexit_sleep_ms=0"), Limit: tc.limit, Stdout: tc.writer,
			})
			if result.ExitCode != tc.exit || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("result = %+v, err = %v, want exit %d and error %v", result, err, tc.exit, tc.want)
			}
			if errors.Is(err, context.DeadlineExceeded) && tc.want != context.DeadlineExceeded {
				t.Fatalf("run reached deadline: %v", err)
			}
			switch tc.mode {
			case "streams":
				var exit *exec.ExitError
				if !errors.As(err, &exit) || !bytes.Equal(result.Stdout, []byte("\x00\xffa b; *")) || string(result.Stderr) != "warning" {
					t.Fatalf("result = %+v, err = %v", result, err)
				}
			case "write-wait":
				if tc.want == ErrLimit && string(result.Stdout) != "over" {
					t.Fatalf("captured = %q", result.Stdout)
				}
			}
		})
	}
}

func TestLaunchFailure(t *testing.T) {
	result, err := Run(t.Context(), Request{Path: t.TempDir() + "/missing", Limit: 64})
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) || result.ExitCode != -1 {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
}

func TestStreamBytes(t *testing.T) {
	var stdout, stderr bytes.Buffer
	result, err := Run(t.Context(), Request{
		Path: os.Args[0], Args: []string{"-test.run=^TestProcessHelper$", "--", "streams", "payload"},
		Env: append(os.Environ(), "DROIDCTL_TEST_HELPER=1"), Limit: 64,
		Stdout: &stdout, Stderr: &stderr,
	})
	var exit *exec.ExitError
	if !errors.As(err, &exit) || result.ExitCode != 7 ||
		len(result.Stdout) != 0 || len(result.Stderr) != 0 ||
		!bytes.Equal(stdout.Bytes(), []byte("\x00\xffpayload")) || stderr.String() != "warning" {
		t.Fatalf("result = %+v, err = %v, streamed stdout = %q, stderr = %q", result, err, &stdout, &stderr)
	}
}

func TestCancellationWhileWriterIsBlocked(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	defer func() {
		close(release)
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("Run error = %v, want cancellation", err)
		}
	}()
	go func() {
		_, err := Run(ctx, Request{
			Path: os.Args[0], Args: []string{"-test.run=^TestProcessHelper$", "--", "write-wait"},
			Env: append(os.Environ(), "DROIDCTL_TEST_HELPER=1"), Limit: 64,
			Stdout: writeFunc(func(p []byte) (int, error) {
				close(entered)
				<-release
				return len(p), nil
			}),
		})
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("child never reached the writer")
	}
	cancel()
	select {
	case err := <-done:
		done <- err
		t.Fatalf("Run returned with a blocked writer: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
}
