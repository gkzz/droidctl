//go:build linux || darwin

package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/gkzz/droidctl/internal/pngcheck"
)

type Artifact string

const (
	Logcat     Artifact = "logcat"
	Hierarchy  Artifact = "hierarchy"
	Screenshot Artifact = "screenshot"

	stepLimit     = 15 * time.Second
	manifestLimit = 2 * time.Second
)

var (
	ErrTransportLost      = errors.New("original transport lost")
	ErrTransportUncertain = errors.New("original transport identity uncertain")
)

// Source captures from one already selected session. Capture must stop and
// release its resources on context cancellation or a write error, and must
// finish all writes before returning. A nil error means complete output.
// A device-backed source must confirm continuity before capture and after any
// failure, and return a transport sentinel if further calls are unsafe.
type Source interface {
	Capture(ctx context.Context, artifact Artifact, dst io.Writer) error
}

type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Outcome struct {
	Name   Artifact `json:"name"`
	Status string   `json:"status"`
	Path   string   `json:"path,omitempty"`
	Error  *Problem `json:"error,omitempty"`
}

type Manifest struct {
	SchemaVersion int       `json:"schema_version"`
	Serial        string    `json:"serial"`
	Status        string    `json:"status"`
	Artifacts     []Outcome `json:"artifacts"`
}

// Result carries command-level errors separately from artifact outcomes.
// Collection succeeds only when Status is "success" and Error is nil.
// Ordinary partial or failed collection may leave Error nil.
type Result struct {
	Manifest
	ManifestPath  string
	Error         *Problem
	ManifestError *Problem
}

type artifactSpec struct {
	name     Artifact
	filename string
	maxBytes int
	validate func(io.ReadSeeker) bool
}

var artifacts = [...]artifactSpec{
	{name: Logcat, filename: "logcat.txt", maxBytes: 8 << 20},
	{name: Hierarchy, filename: "hierarchy.xml", maxBytes: 4 << 20, validate: validHierarchy},
	{name: Screenshot, filename: "screenshot.png", maxBytes: 32 << 20, validate: pngcheck.Valid},
}

// Collect publishes evidence into a new directory. The serial labels the
// manifest. The caller supplies the source bound to the selected session.
func Collect(ctx context.Context, dir, serial string, source Source) Result {
	result := Result{Manifest: Manifest{SchemaVersion: 1, Serial: serial, Status: "failed"}}
	if interrupted := interruption(ctx); interrupted != nil {
		result.Error = interrupted
		return result
	}
	s, err := reserve(dir)
	if err != nil {
		result.Error = directoryProblem(err)
		if interrupted := interruption(ctx); interrupted != nil {
			result.Error = interrupted
		}
		return result
	}
	defer func() { _ = s.dir.Close() }()

	var stopped *Problem
	published := 0
	for _, spec := range artifacts {
		if interrupted := interruption(ctx); interrupted != nil {
			stopped = interrupted
		}
		outcome := Outcome{Name: spec.name, Status: "skipped", Error: stopped}
		if stopped == nil {
			outcome, stopped = collectArtifact(ctx, s, spec, source)
			if outcome.Path != "" {
				published++
			}
		}
		result.Artifacts = append(result.Artifacts, outcome)
	}

	result.Error = stopped
	switch {
	case published == len(artifacts):
		result.Status = "success"
	case published > 0:
		result.Status = "partial"
	}

	// Give the final report its own budget even if the command ends while publishing.
	manifestCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), manifestLimit)
	defer cancel()
	err = s.publish(manifestCtx, "manifest.json", func(file *os.File) error {
		return json.NewEncoder(file).Encode(result.Manifest)
	})
	if err != nil {
		result.ManifestError = publicationProblem("could not publish diagnostics manifest", err)
	} else if matches, err := s.stillAt(dir); err != nil {
		result.ManifestError = publicationProblem("could not verify diagnostics output directory", err)
	} else if !matches {
		result.ManifestError = &Problem{Code: "io_failed", Message: "diagnostics output directory moved"}
	} else {
		result.ManifestPath = strings.TrimRight(dir, "/") + "/manifest.json"
	}
	if result.ManifestError != nil {
		if published > 0 {
			result.Status = "partial"
		}
		if result.Error == nil {
			result.Error = result.ManifestError
		}
	}
	if interrupted := interruption(ctx); interrupted != nil {
		result.Error = interrupted
	}
	return result
}

func interruption(ctx context.Context) *Problem {
	switch ctx.Err() {
	case context.DeadlineExceeded:
		return &Problem{Code: "timeout", Message: "diagnostics deadline exceeded"}
	case context.Canceled:
		return &Problem{Code: "cancelled", Message: "diagnostics collection cancelled"}
	default:
		return nil
	}
}

func collectArtifact(ctx context.Context, s *store, spec artifactSpec, source Source) (Outcome, *Problem) {
	step, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()

	out := Outcome{Name: spec.name, Status: "failed"}
	var problem, stopped *Problem
	err := s.publish(step, spec.filename, func(file *os.File) error {
		writer := boundedWriter{ctx: step, dst: file, remaining: spec.maxBytes}
		sourceErr := source.Capture(step, spec.name, &writer)
		switch {
		case errors.Is(sourceErr, ErrTransportLost):
			stopped = &Problem{Code: "adb_failed", Message: "original transport lost"}
		case errors.Is(sourceErr, ErrTransportUncertain):
			stopped = &Problem{Code: "adb_failed", Message: "original transport identity uncertain"}
		}
		switch {
		case stopped != nil:
			problem = stopped
		case errors.Is(writer.err, errSizeLimit):
			problem = &Problem{Code: "size_limit", Message: "artifact exceeded its byte limit"}
		case writer.err != nil:
			return writer.err
		case sourceErr != nil:
			problem = &Problem{Code: "adb_failed", Message: "artifact source failed"}
		}
		if problem != nil {
			return errCapture
		}
		if err := step.Err(); err != nil {
			return err
		}
		if spec.validate == nil {
			return nil
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		reader := &validationReader{ctx: step, src: file}
		if !spec.validate(reader) {
			if reader.err != nil {
				return reader.err
			}
			problem = &Problem{Code: "invalid_artifact", Message: "artifact is incomplete or invalid"}
			return errCapture
		}
		return nil
	})
	if err == nil {
		out.Status, out.Path = "success", spec.filename
		return out, nil
	}
	switch interrupted := interruption(ctx); {
	case interrupted != nil:
		out.Error = interrupted
		stopped = out.Error
	case step.Err() != nil:
		out.Error = &Problem{Code: "timeout", Message: "artifact deadline exceeded"}
	case problem != nil:
		out.Error = problem
	default:
		out.Error = publicationProblem("could not save artifact", err)
	}
	return out, stopped
}

var (
	errCapture   = errors.New("artifact capture failed")
	errSizeLimit = errors.New("artifact size limit exceeded")
)

type boundedWriter struct {
	ctx       context.Context
	dst       io.Writer
	remaining int
	err       error
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if err := w.ctx.Err(); err != nil {
		w.err = err
		return 0, err
	}
	if len(p) > w.remaining {
		w.err = errSizeLimit
		return 0, w.err
	}
	n, err := w.dst.Write(p)
	w.remaining -= n
	if n != len(p) && err == nil {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}

type validationReader struct {
	ctx context.Context
	src io.ReadSeeker
	err error
}

func (r *validationReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		r.err = err
		return 0, err
	}
	n, err := r.src.Read(p)
	if err != nil && err != io.EOF {
		r.err = err
	}
	return n, err
}

func (r *validationReader) Seek(offset int64, whence int) (int64, error) {
	pos, err := r.src.Seek(offset, whence)
	if err != nil {
		r.err = err
	}
	return pos, err
}
