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

var ErrLimit = errors.New("process output limit exceeded")

type Request struct {
	Path           string
	Args, Env      []string
	Limit          int // Per stream, including streamed output.
	Stdout, Stderr io.Writer
}

type Result struct {
	Stdout, Stderr []byte
	ExitCode       int // -1 when unavailable or terminated by a signal.
}

// Run supervises the direct child. Writers must return promptly and must not panic.
func Run(ctx context.Context, req Request) (Result, error) {
	result := Result{ExitCode: -1}
	if req.Limit <= 0 {
		return result, errors.New("positive output limit required")
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(runCtx, req.Path, req.Args...)
	cmd.Env = req.Env
	cmd.WaitDelay = 250 * time.Millisecond
	var stdout, stderr bytes.Buffer
	if req.Stdout == nil {
		req.Stdout = &stdout
	}
	if req.Stderr == nil {
		req.Stderr = &stderr
	}

	var mu sync.Mutex
	var outputErr error
	wrap := func(dst io.Writer) io.Writer {
		remaining := req.Limit
		return writeFunc(func(p []byte) (int, error) {
			mu.Lock()
			defer mu.Unlock()
			if outputErr != nil {
				return 0, outputErr
			}
			chunk := p[:min(len(p), remaining)]
			n, err := dst.Write(chunk)
			remaining -= n
			if err == nil && n != len(chunk) {
				err = io.ErrShortWrite
			}
			if err == nil && len(chunk) < len(p) {
				err = ErrLimit
			}
			if err != nil {
				outputErr = err
				cancel()
			}
			return n, err
		})
	}
	cmd.Stdout, cmd.Stderr = wrap(req.Stdout), wrap(req.Stderr)
	err := cmd.Run()
	result.Stdout, result.Stderr = stdout.Bytes(), stderr.Bytes()
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	if err != nil {
		err = errors.Join(ctx.Err(), outputErr, err)
	}
	return result, err
}

type writeFunc func([]byte) (int, error)

func (f writeFunc) Write(p []byte) (int, error) { return f(p) }
