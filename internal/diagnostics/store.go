//go:build linux || darwin

package diagnostics

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type store struct {
	dir *os.Root
}

func reserve(path string) (*store, error) {
	parentPath, leaf := filepath.Split(strings.TrimRight(path, "/"))
	if leaf == "" || leaf == "." || leaf == ".." {
		return nil, &os.PathError{Op: "select output directory", Path: path, Err: os.ErrInvalid}
	}
	if parentPath == "" {
		parentPath = "."
	}
	parent, err := os.OpenRoot(parentPath)
	if err != nil {
		return nil, reservationError("open output parent", path, err)
	}
	defer func() { _ = parent.Close() }()

	if err := parent.Mkdir(leaf, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, os.ErrExist
		}
		return nil, reservationError("create output directory", path, err)
	}
	dir, err := parent.OpenRoot(leaf)
	if err != nil {
		return nil, reservationError("open reserved output directory", path, err)
	}
	return &store{dir: dir}, nil
}

func reservationError(op, path string, err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return &os.PathError{Op: op, Path: path, Err: err}
}

func (s *store) stillAt(path string) (bool, error) {
	name, err := os.Lstat(strings.TrimRight(path, "/"))
	if err != nil {
		return false, err
	}
	pinned, err := s.dir.Stat(".")
	if err != nil {
		return false, err
	}
	return os.SameFile(name, pinned), nil
}

func (s *store) publish(ctx context.Context, name string, fill func(*os.File) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	temp := name + ".partial"
	file, err := s.dir.OpenFile(temp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = s.dir.Remove(temp) }()
	if err := fill(file); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.dir.Link(temp, name)
}

func directoryProblem(err error) *Problem {
	if errors.Is(err, os.ErrExist) {
		return &Problem{Code: "directory_exists", Message: "diagnostics output directory already exists"}
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return &Problem{Code: "io_failed", Message: "could not " + pathErr.Op + ": " + pathErr.Err.Error()}
	}
	return &Problem{Code: "io_failed", Message: "could not reserve diagnostics output directory"}
}

// Include the host operation and reason without exposing filesystem paths.
func publicationProblem(message string, err error) *Problem {
	var pathErr *os.PathError
	var linkErr *os.LinkError
	switch {
	case errors.As(err, &pathErr):
		message += ": " + pathErr.Op + ": " + pathErr.Err.Error()
	case errors.As(err, &linkErr):
		message += ": " + linkErr.Op + ": " + linkErr.Err.Error()
	}
	return &Problem{Code: "io_failed", Message: message}
}
