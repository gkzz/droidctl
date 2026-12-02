package executor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"sync"
	"time"
)

var ErrOutputLimit = errors.New("process output limit exceeded")

const pipeWaitDelay = 250 * time.Millisecond

type Request struct {
	Path           string
	Args           []string
	Env            []string // Nil inherits the parent environment.
	Limit          int      // Byte budget for each stream.
	Stdout, Stderr io.Writer
}

type Result struct {
	Stdout, Stderr []byte
	ExitCode       int // -1 if no numeric exit code is available.
}

// Run supervises the direct child. Supplied writers must return promptly.
func Run(ctx context.Context, req Request) (Result, error) {
	result := Result{ExitCode: -1}
	if req.Limit <= 0 {
		return result, errors.New("positive output limit required")
	}
	processCtx, stop := context.WithCancel(ctx)
	defer stop()

	var stdout, stderr bytes.Buffer
	if req.Stdout == nil {
		req.Stdout = &stdout
	}
	if req.Stderr == nil {
		req.Stderr = &stderr
	}

	var mu sync.Mutex
	var outputErr error
	bounded := func(dst io.Writer) io.Writer {
		remaining := req.Limit
		return writerFunc(func(p []byte) (int, error) {
			mu.Lock()
			defer mu.Unlock()
			if outputErr != nil {
				return 0, outputErr
			}
			allowed := min(len(p), remaining)
			var n int
			var err error
			if allowed > 0 {
				n, err = dst.Write(p[:allowed])
				remaining -= n
				if err == nil && n != allowed {
					err = io.ErrShortWrite
				}
			}
			if err == nil && allowed < len(p) {
				err = ErrOutputLimit
			}
			if err != nil {
				outputErr = err
				stop()
			}
			return n, err
		})
	}

	cmd := exec.CommandContext(processCtx, req.Path, req.Args...)
	cmd.Env = req.Env
	cmd.WaitDelay = pipeWaitDelay
	cmd.Stdout = bounded(req.Stdout)
	cmd.Stderr = bounded(req.Stderr)
	runErr := cmd.Run()
	result.Stdout = stdout.Bytes()
	result.Stderr = stderr.Bytes()
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	callerErr := ctx.Err()
	if outputErr != nil && runErr == context.Canceled {
		// The caller and writer errors are already kept separately.
		runErr = nil
	}
	// Run can return an exit error instead of the error from copying output.
	return result, errors.Join(outputErr, callerErr, runErr)
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
