package adb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const anrLogCaptureLimit = 4 << 20
const anrLogCaptureStderrLimit = 256 << 10
const anrEventCaptureLimit = 1 << 20
const anrDropBoxCaptureLimit = 1 << 20

var anrLogCaptureCommand = func(ctx context.Context, transport uint64) *exec.Cmd {
	return exec.CommandContext(ctx, "adb",
		"-t", strconv.FormatUint(transport, 10),
		"logcat", "-b", "main", "-b", "system", "-b", "crash", "-b", "events", "-v", "threadtime", "-v", "year", "-v", "UTC")
}

var anrWatchdogDropBoxCommand = func(ctx context.Context, transport uint64) *exec.Cmd {
	return exec.CommandContext(ctx, "adb",
		"-t", strconv.FormatUint(transport, 10),
		"shell", "dumpsys", "dropbox", "--print", "system_server_watchdog")
}

var anrEventCaptureCommand = func(ctx context.Context, transport uint64) *exec.Cmd {
	return exec.CommandContext(ctx, "adb",
		"-t", strconv.FormatUint(transport, 10),
		"logcat", "-b", "events", "-b", "crash", "-b", "system", "-b", "main", "-v", "threadtime", "-v", "year", "-v", "UTC",
		"am_proc_start:V", "am_proc_died:V", "am_crash:V", "am_anr:V", "watchdog:V", "Watchdog:V",
		"Zygote:V", "AndroidRuntime:E", "libc:F", "DEBUG:F", "*:S")
}

type anrLogCapture struct {
	filename            string
	stderrFilename      string
	eventFilename       string
	eventStderrFilename string
	phase               string
	cancel              context.CancelFunc
	doneCh              chan struct{}
	stopOnce            sync.Once
	stopErr             error
	resultMu            sync.Mutex
	result              error
	processLabel        string
	stopRequested       atomic.Bool
	writer              *splitEvidenceWriter
	events              *anrEventCapture
	eventStartStatus    string
}

type anrEventCapture struct {
	filename       string
	stderrFilename string
	cancel         context.CancelFunc
	doneCh         chan struct{}
	stopRequested  atomic.Bool
	resultMu       sync.Mutex
	result         error
	processLabel   string
	writer         *anrEventEvidenceWriter
}

func startANRLogCapture(parent context.Context, transport uint64, evidence, phase string) (*anrLogCapture, error) {
	if transport == 0 || !filepath.IsAbs(evidence) || !anrLogPhase.MatchString(phase) {
		return nil, errors.New("invalid ANR log capture arguments")
	}
	ctx, cancel := context.WithCancel(parent)
	filename := filepath.Join(evidence, "framework-logcat-"+phase+".log")
	file, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("create private ANR log capture: %w", err)
	}
	stderrFilename := filepath.Join(evidence, "framework-logcat-"+phase+".stderr.log")
	stderrFile, err := os.OpenFile(stderrFilename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		_ = file.Close()
		cancel()
		return nil, fmt.Errorf("create private ANR log capture stderr: %w", err)
	}
	eventCapture, eventErr := startANREventCapture(ctx, transport, evidence, phase)
	if eventErr != nil {
		eventCapture = nil
	}
	writer := &splitEvidenceWriter{destination: file, limit: anrLogCaptureLimit}
	cmd := anrLogCaptureCommand(ctx, transport)
	cmd.Stdout = writer
	stderrWriter := &splitEvidenceWriter{destination: stderrFile, limit: anrLogCaptureStderrLimit}
	cmd.Stderr = stderrWriter
	cmd.WaitDelay = time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		err := killANRProcessGroup(cmd.Process.Pid)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		_ = file.Close()
		_ = stderrFile.Close()
		cancel()
		if eventCapture != nil {
			_ = eventCapture.stop()
		}
		return nil, fmt.Errorf("start private ANR log capture: %w", err)
	}
	capture := &anrLogCapture{
		filename: filename, stderrFilename: stderrFilename, phase: phase, cancel: cancel,
		doneCh: make(chan struct{}), writer: writer, events: eventCapture, eventStartStatus: "started",
	}
	if eventCapture != nil {
		capture.eventFilename = eventCapture.filename
		capture.eventStderrFilename = eventCapture.stderrFilename
	} else {
		capture.eventStartStatus = "unavailable"
	}
	go func() {
		err := cmd.Wait()
		stdoutErr := writer.finish()
		stderrErr := stderrWriter.finish()
		fileErr := errors.Join(file.Close(), stderrFile.Close())
		label := "exited"
		if capture.stopRequested.Load() {
			label = "intentional_stop"
		} else if ctx.Err() != nil {
			label = "context_cancelled"
		} else if err != nil {
			label = "failed"
		}
		if label == "intentional_stop" || label == "context_cancelled" {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				err = nil
			}
		}
		capture.resultMu.Lock()
		capture.result = errors.Join(err, stdoutErr, stderrErr, fileErr)
		capture.processLabel = label
		capture.resultMu.Unlock()
		close(capture.doneCh)
	}()
	return capture, nil
}

func (c *anrLogCapture) done() <-chan struct{} {
	return c.doneCh
}

func (c *anrLogCapture) stop() error {
	c.stopOnce.Do(func() {
		select {
		case <-c.doneCh:
		default:
			c.stopRequested.Store(true)
			c.cancel()
		}
		<-c.doneCh
		c.resultMu.Lock()
		c.stopErr = c.result
		c.resultMu.Unlock()
		if errors.Is(c.stopErr, context.Canceled) {
			c.stopErr = nil
		}
	})
	if c.events != nil {
		return errors.Join(c.stopErr, c.events.stop())
	}
	return c.stopErr
}

func (c *anrLogCapture) statusLine() string {
	status := "running"
	select {
	case <-c.doneCh:
		status = "stopped"
	default:
	}
	c.writer.mu.Lock()
	bytes, truncated := c.writer.retainedBytes(), c.writer.truncated
	c.writer.mu.Unlock()
	c.resultMu.Lock()
	process := c.processLabel
	c.resultMu.Unlock()
	if status == "running" {
		process = "running"
	}
	eventStatus := "status=" + c.eventStartStatus
	if c.events != nil {
		eventStatus = c.events.statusLine()
	}
	return fmt.Sprintf("anr_logcat_capture phase=%s status=%s process=%s bytes=%d truncated=%t events={%s}",
		c.phase, status, process, bytes, truncated, eventStatus)
}

func startANREventCapture(parent context.Context, transport uint64, evidence, phase string) (*anrEventCapture, error) {
	ctx, cancel := context.WithCancel(parent)
	filename := filepath.Join(evidence, "framework-events-"+phase+".log")
	file, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("create private ANR event capture: %w", err)
	}
	stderrFilename := filename + ".stderr.log"
	stderrFile, err := os.OpenFile(stderrFilename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		_ = file.Close()
		cancel()
		return nil, fmt.Errorf("create private ANR event capture stderr: %w", err)
	}
	destination := &splitEvidenceWriter{destination: file, limit: anrEventCaptureLimit}
	writer := &anrEventEvidenceWriter{destination: destination}
	stderrWriter := &splitEvidenceWriter{destination: stderrFile, limit: anrLogCaptureStderrLimit}
	cmd := anrEventCaptureCommand(ctx, transport)
	cmd.Stdout, cmd.Stderr = writer, stderrWriter
	cmd.WaitDelay = time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		err := killANRProcessGroup(cmd.Process.Pid)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = file.Close()
		_ = stderrFile.Close()
		cancel()
		return nil, fmt.Errorf("start private ANR event capture: %w", err)
	}
	capture := &anrEventCapture{
		filename: filename, stderrFilename: stderrFilename, cancel: cancel,
		doneCh: make(chan struct{}), writer: writer,
	}
	go func() {
		err := cmd.Wait()
		writerErr := writer.finish()
		stderrErr := stderrWriter.finish()
		fileErr := errors.Join(file.Close(), stderrFile.Close())
		label := "exited"
		if capture.stopRequested.Load() {
			label = "intentional_stop"
		} else if ctx.Err() != nil {
			label = "context_cancelled"
		} else if err != nil {
			label = "failed"
		}
		if label == "intentional_stop" || label == "context_cancelled" {
			var exitErr *exec.ExitError
			if errors.Is(err, context.Canceled) || errors.As(err, &exitErr) {
				err = nil
			}
		}
		capture.resultMu.Lock()
		capture.result = errors.Join(err, writerErr, stderrErr, fileErr)
		capture.processLabel = label
		capture.resultMu.Unlock()
		close(capture.doneCh)
	}()
	return capture, nil
}

func (c *anrEventCapture) stop() error {
	select {
	case <-c.doneCh:
	default:
		c.stopRequested.Store(true)
		c.cancel()
	}
	<-c.doneCh
	c.resultMu.Lock()
	defer c.resultMu.Unlock()
	return c.result
}

func (c *anrEventCapture) statusLine() string {
	c.writer.destination.mu.Lock()
	bytes, truncated := c.writer.destination.retainedBytes(), c.writer.destination.truncated
	c.writer.destination.mu.Unlock()
	c.resultMu.Lock()
	process := c.processLabel
	c.resultMu.Unlock()
	if process == "" {
		process = "running"
	}
	return fmt.Sprintf("status=%s bytes=%d truncated=%t", process, bytes, truncated)
}

type splitEvidenceWriter struct {
	destination      io.Writer
	limit            int64
	prefix           int64
	total            int64
	prefixBytes      int64
	tailBytesWritten int64
	tail             []byte
	tailCursor       int
	truncated        bool
	mu               sync.Mutex
}

type anrDropBoxResult struct {
	filename string
	status   string
}

func recordANRWatchdogDropBoxResult(parent context.Context, transport uint64, evidence, phase string) anrDropBoxResult {
	if transport == 0 || !filepath.IsAbs(evidence) || !anrLogPhase.MatchString(phase) {
		return anrDropBoxResult{status: "unavailable"}
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	cmd := anrWatchdogDropBoxCommand(ctx, transport)
	var stderr managedStderr
	var buffer bytes.Buffer
	output := &boundedEvidenceWriter{destination: &buffer, limit: anrDropBoxCaptureLimit}
	cmd.Stdout, cmd.Stderr = output, &stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	content := buffer.Bytes()
	if hasANRDropBoxPermissionDenial(string(content)) || hasANRDropBoxPermissionDenial(stderr.tail()) {
		return anrDropBoxResult{status: "permission_denied"}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return anrDropBoxResult{status: "timeout"}
	}
	if err != nil {
		return anrDropBoxResult{status: "command_failed"}
	}
	if output.truncated {
		return anrDropBoxResult{status: "too_large"}
	}
	if output.written == 0 || hasANRDropBoxNoReport(content) {
		return anrDropBoxResult{status: "empty"}
	}
	if err := os.MkdirAll(evidence, 0700); err != nil {
		return anrDropBoxResult{status: "unavailable"}
	}
	filename := filepath.Join(evidence, "framework-dropbox-"+phase+".log")
	file, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return anrDropBoxResult{status: "unavailable"}
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		_ = os.Remove(filename)
		return anrDropBoxResult{status: "unavailable"}
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(filename)
		return anrDropBoxResult{status: "unavailable"}
	}
	return anrDropBoxResult{filename: filename, status: "captured"}
}

type anrEventEvidenceWriter struct {
	destination *splitEvidenceWriter
	pending     []byte
}

func (w *anrEventEvidenceWriter) Write(input []byte) (int, error) {
	w.pending = append(w.pending, input...)
	for {
		index := bytes.IndexByte(w.pending, '\n')
		if index < 0 {
			break
		}
		line := w.pending[:index+1]
		if anrHighValueEvent.Match(line) {
			if _, err := w.destination.Write(line); err != nil {
				return 0, err
			}
		}
		w.pending = w.pending[index+1:]
	}
	if len(w.pending) > 64<<10 {
		w.pending = nil
	}
	return len(input), nil
}

func (w *anrEventEvidenceWriter) finish() error {
	if len(w.pending) > 0 && anrHighValueEvent.Match(w.pending) {
		if _, err := w.destination.Write(w.pending); err != nil {
			return err
		}
	}
	w.pending = nil
	return w.destination.finish()
}

var anrHighValueEvent = regexp.MustCompile(`(?i)(am_proc_start|am_proc_died|am_crash|am_anr|watchdog|system_server|zygote|fatal exception in system process|fatal signal|debug[[:space:]]*:[[:space:]]*signal [0-9]+)`)

func TestANREventCaptureSelectsTimestampedProcessEvents(t *testing.T) {
	var output bytes.Buffer
	writer := &anrEventEvidenceWriter{destination: &splitEvidenceWriter{destination: &output, limit: 1024}}
	input := "06-02 12:00:00.000  123  456 I am_proc_died: [0,2050,system_server]\n" +
		"06-02 12:00:00.001  123  456 I am_crash: [0,2050,system_server]\n" +
		"06-02 12:00:00.002  123  456 I am_anr: [0,2050,com.android.systemui]\n" +
		"06-02 12:00:00.003  123  456 I random_event: [private,event,payload]\n" +
		"06-02 12:00:00.004  123  456 I watchdog: [2050]\n"
	if _, err := writer.Write([]byte(input)); err != nil {
		t.Fatal(err)
	}
	if err := writer.destination.finish(); err != nil {
		t.Fatal(err)
	}
	got := output.String()
	for _, want := range []string{"am_proc_died", "am_crash", "am_anr", "watchdog", "2050"} {
		if !strings.Contains(got, want) {
			t.Errorf("event capture missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "random_event") {
		t.Fatalf("unrelated event was retained: %q", got)
	}
}

func TestRecentANRTailsIncludeUnflushedOutput(t *testing.T) {
	t.Run("main log before truncation", func(t *testing.T) {
		filename := filepath.Join(t.TempDir(), "main.log")
		file, err := os.Create(filename)
		if err != nil {
			t.Fatal(err)
		}
		writer := &splitEvidenceWriter{destination: file, limit: 20}
		input := []byte("prefix-tail")
		if _, err := writer.Write(input); err != nil {
			t.Fatal(err)
		}

		got, err := recentANRLogTail(filename, writer, len(input))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, input) {
			t.Fatalf("recent main log tail = %q, want %q", got, input)
		}
		if err := writer.finish(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("high-value events before truncation", func(t *testing.T) {
		filename := filepath.Join(t.TempDir(), "events.log")
		file, err := os.Create(filename)
		if err != nil {
			t.Fatal(err)
		}
		destination := &splitEvidenceWriter{destination: file, limit: 80}
		writer := &anrEventEvidenceWriter{destination: destination}
		input := []byte("06-02 12:00:00.000  123  456 I am_proc_died: [0,2050,system_server]\n")
		if _, err := writer.Write(input); err != nil {
			t.Fatal(err)
		}

		got, err := recentANREventTail(filename, writer, len(input))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, input) {
			t.Fatalf("recent event tail = %q, want %q", got, input)
		}
		if err := writer.finish(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRecentANRLogTailUsesRollingBytesAndFinishedFile(t *testing.T) {
	t.Run("truncated rolling tail", func(t *testing.T) {
		filename := filepath.Join(t.TempDir(), "main.log")
		file, err := os.Create(filename)
		if err != nil {
			t.Fatal(err)
		}
		writer := &splitEvidenceWriter{destination: file, limit: 20}
		if _, err := writer.Write([]byte("0123456789ABCDEFGHIJKLMNO")); err != nil {
			t.Fatal(err)
		}

		got, err := recentANRLogTail(filename, writer, 6)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "JKLMNO" {
			t.Fatalf("recent truncated tail = %q, want %q", got, "JKLMNO")
		}
		if err := writer.finish(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("finished nontruncated capture", func(t *testing.T) {
		filename := filepath.Join(t.TempDir(), "main.log")
		file, err := os.Create(filename)
		if err != nil {
			t.Fatal(err)
		}
		writer := &splitEvidenceWriter{destination: file, limit: 20}
		input := []byte("prefix-tail")
		if _, err := writer.Write(input); err != nil {
			t.Fatal(err)
		}
		if err := writer.finish(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}

		got, err := recentANRLogTail(filename, writer, len(input))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, input) {
			t.Fatalf("recent finished tail = %q, want %q", got, input)
		}
	})
}

func TestANRWatchdogDropBoxResultDistinguishesStatuses(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research DropBox status requires Linux")
	}
	for _, tc := range []struct {
		name, stdout, stderr string
		exit                 int
		want                 string
	}{
		{name: "captured", stdout: "watchdog private payload", want: "captured"},
		{name: "empty", stdout: "Drop box contents: (No entries found.)", want: "empty"},
		{name: "permission denied", stderr: "Permission Denial: PEEK_DROPBOX_DATA", exit: 1, want: "permission_denied"},
		{name: "command failed", stderr: "transport failed", exit: 1, want: "command_failed"},
		{name: "too large", stdout: strings.Repeat("x", (1<<20)+1), want: "too_large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin, evidence := t.TempDir(), t.TempDir()
			script := fmt.Sprintf("#!/bin/sh\nprintf '%%s' %q\nprintf '%%s' %q >&2\nexit %d\n", tc.stdout, tc.stderr, tc.exit)
			if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			got := recordANRWatchdogDropBoxResult(t.Context(), 17, evidence, "result")
			if got.status != tc.want {
				t.Errorf("DropBox result = %+v, want status=%s", got, tc.want)
			}
			if got.status == "captured" {
				data, err := os.ReadFile(got.filename)
				if err != nil || string(data) != tc.stdout {
					t.Errorf("private DropBox evidence = %q, %v", data, err)
				}
			}
		})
	}
}

func TestANRWatchdogDropBoxResultReportsTimeout(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research DropBox status requires Linux")
	}
	bin, evidence := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "adb"), []byte("#!/bin/sh\nexec sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	result := recordANRWatchdogDropBoxResult(ctx, 17, evidence, "timeout")
	if result.status != "timeout" {
		t.Fatalf("DropBox result = %+v, want timeout", result)
	}
}

func (w *splitEvidenceWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	inputLen := len(p)
	w.total += int64(inputLen)
	if w.prefix == 0 {
		w.prefix = w.limit / 2
	}
	prefixRemaining := w.prefix - w.prefixBytes
	if prefixRemaining > 0 {
		prefixLen := min(len(p), int(prefixRemaining))
		written, err := w.destination.Write(p[:prefixLen])
		w.prefixBytes += int64(written)
		if err != nil {
			return written, err
		}
		if written != prefixLen {
			return written, io.ErrShortWrite
		}
		p = p[prefixLen:]
	}
	tailLimit := int(w.limit - w.prefix - 1) // Reserve a separator if the middle is dropped.
	if len(p) > 0 {
		w.appendTail(p, tailLimit)
	}
	return inputLen, nil
}

func (w *splitEvidenceWriter) appendTail(p []byte, limit int) {
	if len(w.tail) < limit {
		needed := limit - len(w.tail)
		count := min(len(p), needed)
		w.tail = append(w.tail, p[:count]...)
		p = p[count:]
	}
	if len(p) == 0 {
		return
	}
	w.truncated = true
	if len(p) >= limit {
		copy(w.tail, p[len(p)-limit:])
		w.tailCursor = 0
		return
	}
	first := min(len(p), limit-w.tailCursor)
	copy(w.tail[w.tailCursor:], p[:first])
	copy(w.tail, p[first:])
	w.tailCursor = (w.tailCursor + len(p)) % limit
}

func (w *splitEvidenceWriter) finish() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.tail) == 0 {
		return nil
	}
	if w.truncated {
		n, err := w.destination.Write([]byte{'\n'})
		w.tailBytesWritten += int64(n)
		if err != nil {
			return err
		}
		if n != 1 {
			return io.ErrShortWrite
		}
	}
	for _, part := range [][]byte{w.tail[w.tailCursor:], w.tail[:w.tailCursor]} {
		if len(part) == 0 {
			continue
		}
		n, err := w.destination.Write(part)
		w.tailBytesWritten += int64(n)
		if err != nil {
			return err
		}
		if n != len(part) {
			return io.ErrShortWrite
		}
	}
	w.tail = nil
	w.tailCursor = 0
	return nil
}

func (w *splitEvidenceWriter) retainedBytes() int64 {
	return w.prefixBytes + w.tailBytesWritten + int64(len(w.tail))
}

func (c *anrLogCapture) snapshotRecent(filename string) error {
	if !filepath.IsAbs(filename) || filename == c.filename || filename == c.eventFilename ||
		filename == c.stderrFilename || filename == c.eventStderrFilename {
		return errors.New("invalid recent ANR evidence snapshot path")
	}
	mainTail, err := recentANRLogTail(c.filename, c.writer, 120<<10)
	if err != nil {
		return err
	}
	var eventTail []byte
	if c.events != nil {
		eventTail, err = recentANREventTail(c.events.filename, c.events.writer, 120<<10)
		if err != nil {
			return err
		}
	}
	if len(mainTail) == 0 && len(eventTail) == 0 {
		return errors.New("no recent ANR log output")
	}
	file, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	write := func(label string, content []byte) error {
		if len(content) == 0 {
			return nil
		}
		if _, err := io.WriteString(file, label+"\n"); err != nil {
			return err
		}
		_, err := file.Write(content)
		return err
	}
	err = errors.Join(write("main-logcat-recent", mainTail), write("high-value-events-recent", eventTail))
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(filename)
		return errors.Join(err, closeErr)
	}
	return nil
}

func recentANRLogTail(filename string, writer *splitEvidenceWriter, limit int) ([]byte, error) {
	return recentANREvidenceTail(filename, writer, limit)
}

func recentANREventTail(filename string, writer *anrEventEvidenceWriter, limit int) ([]byte, error) {
	return recentANREvidenceTail(filename, writer.destination, limit)
}

func recentANREvidenceTail(filename string, writer *splitEvidenceWriter, limit int) ([]byte, error) {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	tail := append([]byte(nil), writer.tail...)
	if writer.tailCursor > 0 && len(tail) > 0 {
		tail = append(tail[writer.tailCursor:], tail[:writer.tailCursor]...)
	}
	if writer.truncated && len(tail) > 0 {
		if len(tail) > limit {
			tail = tail[len(tail)-limit:]
		}
		return tail, nil
	}
	if len(tail) > limit {
		tail = tail[len(tail)-limit:]
	}
	fileTail, err := readANRFileTail(filename, limit-len(tail))
	if err != nil {
		return nil, err
	}
	return append(fileTail, tail...), nil
}

func readANRFileTail(filename string, limit int) ([]byte, error) {
	file, err := os.Open(filename)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	count := min(info.Size(), int64(limit))
	result := make([]byte, count)
	if count == 0 {
		return result, nil
	}
	_, err = file.ReadAt(result, info.Size()-count)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return result, err
}

type boundedEvidenceWriter struct {
	destination io.Writer
	limit       int64
	written     int64
	truncated   bool
	mu          sync.Mutex
}

func (w *boundedEvidenceWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	inputLen := len(p)
	if w.written >= w.limit {
		w.truncated = true
		return inputLen, nil
	}
	remaining := w.limit - w.written
	if int64(len(p)) > remaining {
		p = p[:remaining]
		w.truncated = true
	}
	n, err := w.destination.Write(p)
	w.written += int64(n)
	if err != nil {
		return n, err
	}
	return inputLen, nil
}

var anrLogPhase = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func recordANRWatchdogDropBox(parent context.Context, transport uint64, evidence, phase string) string {
	return recordANRWatchdogDropBoxResult(parent, transport, evidence, phase).filename
}

func hasANRDropBoxNoReport(output []byte) bool {
	return bytes.Contains(bytes.ToLower(output), []byte("(no entries found.)"))
}

func hasANRDropBoxPermissionDenial(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "permission denial") ||
		strings.Contains(lower, "can't dump dropboxmanagerservice")
}

func TestANRLogCaptureStreamsPrivateBoundedLogcat(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research log capture requires Linux")
	}
	bin, evidence := t.TempDir(), t.TempDir()
	calls := filepath.Join(t.TempDir(), "adb-calls")
	adb := `#!/bin/sh
printf '%s\n' "$*" >> "$ADB_CALLS"
case "$*" in
  "-t 17 logcat -b main -b system -b crash -b events -v threadtime -v year -v UTC")
    printf '06-02 12:00:00.000  123  456 I Watchdog: diagnostic marker\n'
    printf 'private logcat startup warning\n' >&2
    exec sleep 30
    ;;
  "-t 17 logcat -b events -b crash -b system -b main -v threadtime -v year -v UTC am_proc_start:V am_proc_died:V am_crash:V am_anr:V watchdog:V Watchdog:V Zygote:V AndroidRuntime:E libc:F DEBUG:F *:S")
    printf '2026-06-02 12:00:00.000  123  456 I am_proc_died: [0,2050,system_server]\n'
    exec sleep 30
    ;;
  *) exit 91 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(adb), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("ADB_CALLS", calls)

	capture, err := startANRLogCapture(t.Context(), 17, evidence, "boot")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	var logPath string
	for time.Now().Before(deadline) {
		matches, globErr := filepath.Glob(filepath.Join(evidence, "framework-logcat-boot.log"))
		if globErr == nil && len(matches) == 1 {
			logPath = matches[0]
			data, readErr := os.ReadFile(logPath)
			if readErr == nil && strings.Contains(string(data), "Watchdog: diagnostic marker") {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if logPath == "" {
		t.Fatalf("expected one private log capture in evidence directory, found %q", logPath)
	}
	if info, err := os.Stat(logPath); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("log capture permissions are not private: info=%v err=%v", info, err)
	}
	snapshot := filepath.Join(evidence, "recent-pid-change.log")
	if err := capture.snapshotRecent(snapshot); err != nil {
		t.Fatalf("snapshot recent PID-change evidence: %v", err)
	}
	recent, err := os.ReadFile(snapshot)
	if err != nil || !strings.Contains(string(recent), "Watchdog: diagnostic marker") ||
		!strings.Contains(string(recent), "am_proc_died") {
		t.Fatalf("recent snapshot lost general or high-value event evidence: %v", err)
	}
	if info, err := os.Stat(snapshot); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("recent snapshot permissions are not private: info=%v err=%v", info, err)
	}
	if err := capture.stop(); err != nil {
		t.Fatalf("stop log capture: %v", err)
	}
	if err := capture.stop(); err != nil {
		t.Fatalf("second stop should be idempotent: %v", err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil || !strings.Contains(string(data), "Watchdog: diagnostic marker") {
		t.Fatalf("private log capture lost streamed output: %v", err)
	}
	stderrData, err := os.ReadFile(capture.stderrFilename)
	if err != nil || !strings.Contains(string(stderrData), "private logcat startup warning") {
		t.Fatalf("private logcat stderr was not retained: %v", err)
	}
	if !strings.Contains(capture.statusLine(), "process=intentional_stop") {
		t.Fatalf("intentional stop was not distinguished in status: %q", capture.statusLine())
	}
	if info, err := os.Stat(capture.stderrFilename); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("logcat stderr permissions are not private: info=%v err=%v", info, err)
	}
	callData, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(callData); !strings.Contains(got, "-t 17 logcat -b main -b system -b crash -b events -v threadtime -v year -v UTC") {
		t.Fatalf("ADB capture command = %q", got)
	}
	if capture.eventFilename == "" {
		t.Fatal("high-value event capture did not start")
	}
	events, err := os.ReadFile(capture.eventFilename)
	if err != nil || !strings.Contains(string(events), "am_proc_died") {
		t.Fatalf("high-value event capture missing from private evidence: %v", err)
	}
}

func TestANRLogCaptureBoundsOutput(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research log capture requires Linux")
	}
	bin, evidence := t.TempDir(), t.TempDir()
	adb := `#!/bin/sh
case "$*" in
  "-t 17 logcat -b main -b system -b crash -b events -v threadtime -v year -v UTC")
    printf 'startup-marker\n'
    head -c 8388608 /dev/zero
    printf 'recent-marker\n'
    ;;
  "-t 17 logcat -b events -b crash -b system -b main -v threadtime -v year -v UTC am_proc_start:V am_proc_died:V am_crash:V am_anr:V watchdog:V Watchdog:V Zygote:V AndroidRuntime:E libc:F DEBUG:F *:S")
    exit 0
    ;;
  *) exit 91 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(adb), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	capture, err := startANRLogCapture(t.Context(), 17, evidence, "bounded")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-capture.done():
	case <-time.After(3 * time.Second):
		t.Fatal("large log stream did not finish")
	}
	if err := capture.stop(); err != nil {
		t.Fatal(err)
	}
	matches, err := filepath.Glob(filepath.Join(evidence, "framework-logcat-bounded.log"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("capture files = %q, err=%v", matches, err)
	}
	info, err := os.Stat(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 4<<20 {
		t.Fatalf("log capture grew beyond its fixed size bound: %d", info.Size())
	}
	data, err := os.ReadFile(matches[0])
	if err != nil || !strings.Contains(string(data), "startup-marker") || !strings.Contains(string(data), "recent-marker") {
		t.Fatalf("capture should retain its startup prefix and recent tail: %v", err)
	}
	status := capture.statusLine()
	if !strings.Contains(status, "status=stopped") || !strings.Contains(status, "bytes=4194304") ||
		!strings.Contains(status, "truncated=true") {
		t.Fatalf("bounded capture status = %q", status)
	}
}

func TestANRWatchdogDropBoxCaptureKeepsRawOutputPrivate(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research DropBox capture requires Linux")
	}
	bin, evidence := t.TempDir(), t.TempDir()
	calls := filepath.Join(t.TempDir(), "adb-calls")
	adb := `#!/bin/sh
printf '%s\n' "$*" >> "$ADB_CALLS"
case "$*" in
  "-t 17 shell dumpsys dropbox --print system_server_watchdog")
    printf 'system_server_watchdog private thread stack\n'
    ;;
  *) exit 91 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(adb), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("ADB_CALLS", calls)

	path := recordANRWatchdogDropBox(t.Context(), 17, evidence, "boot")
	if path == "" {
		t.Fatal("expected successful DropBox evidence filename")
	}
	if filepath.Dir(path) != evidence {
		t.Fatalf("DropBox evidence path escaped its private directory: %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "private thread stack") {
		t.Fatalf("DropBox output was not saved privately: %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("DropBox permissions are not private: info=%v err=%v", info, err)
	}
	callData, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(callData); got != "-t 17 shell dumpsys dropbox --print system_server_watchdog\n" {
		t.Fatalf("DropBox command = %q", got)
	}
}

func TestANRWatchdogDropBoxRejectsNoReportAndPermissionDenial(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research DropBox capture requires Linux")
	}
	for _, tc := range []struct {
		name, stdout, stderr string
		wantFile             bool
	}{
		{name: "no entries", stdout: "Drop box contents: (No entries found.)\n"},
		{name: "permission denied", stdout: "Permission Denial: Can't dump DropBoxManagerService\n"},
		{name: "header only report", stdout: "DropBoxManagerService: system_server_watchdog\n", wantFile: true},
		{name: "permission denied on stderr", stdout: "DropBoxManagerService\n", stderr: "Permission Denial: PEEK_DROPBOX_DATA\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin, evidence := t.TempDir(), t.TempDir()
			adb := fmt.Sprintf("#!/bin/sh\nprintf '%%s' %q\nprintf '%%s' %q >&2\n", tc.stdout, tc.stderr)
			if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(adb), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			path := recordANRWatchdogDropBox(t.Context(), 17, evidence, "report")
			if (path != "") != tc.wantFile {
				t.Fatalf("DropBox filename = %q, want evidence=%t", path, tc.wantFile)
			}
		})
	}
}

func TestANRLogCaptureReportsNaturalExit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research log capture requires Linux")
	}
	for _, tc := range []struct {
		name, script, processLabel string
		wantError                  bool
	}{
		{name: "clean", script: "printf 'capture complete\\n'\n", processLabel: "exited"},
		{name: "failed", script: "printf 'capture failed\\n' >&2; exit 19\n", processLabel: "failed", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin, evidence := t.TempDir(), t.TempDir()
			adb := "#!/bin/sh\n" + tc.script
			if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(adb), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			capture, err := startANRLogCapture(t.Context(), 17, evidence, "natural-"+tc.name)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-capture.done():
			case <-time.After(3 * time.Second):
				t.Fatal("natural logcat exit was not observed")
			}
			stopErr := capture.stop()
			if (stopErr != nil) != tc.wantError {
				t.Fatalf("stop error = %v, want error=%t", stopErr, tc.wantError)
			}
			if !strings.Contains(capture.statusLine(), "process="+tc.processLabel) {
				t.Fatalf("natural exit label is missing: %q", capture.statusLine())
			}
		})
	}
}

func TestANRWatchdogDropBoxCaptureReturnsUnavailable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research DropBox capture requires Linux")
	}
	bin, evidence := t.TempDir(), t.TempDir()
	adb := `#!/bin/sh
exit 19
`
	if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(adb), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	if path := recordANRWatchdogDropBox(t.Context(), 17, evidence, "boot"); path != "" {
		t.Fatalf("failed DropBox request should be unavailable, got %q", path)
	}
	entries, err := os.ReadDir(evidence)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed DropBox request should not leave misleading evidence: %v", entries)
	}
}

func TestANRLogCaptureStopDeadline(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ANR research log capture requires Linux")
	}
	bin, evidence := t.TempDir(), t.TempDir()
	adb := `#!/bin/sh
case "$*" in
  "-t 17 logcat -b main -b system -b crash -b events -v threadtime -v year -v UTC")
    exec sleep 30
    ;;
  "-t 17 logcat -b events -b crash -b system -b main -v threadtime -v year -v UTC am_proc_start:V am_proc_died:V am_crash:V am_anr:V watchdog:V Watchdog:V Zygote:V AndroidRuntime:E libc:F DEBUG:F *:S")
    exec sleep 30
    ;;
  *) exit 91 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(adb), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(t.Context())
	capture, err := startANRLogCapture(ctx, 17, evidence, "cancelled")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case <-capture.done():
	case <-time.After(3 * time.Second):
		t.Fatal("logcat process did not stop when its context was cancelled")
	}
	if err := capture.stop(); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("stop after context cancellation: %v", err)
	}
}

func (w *splitEvidenceWriter) wasTruncated() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.truncated
}
