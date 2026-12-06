//go:build linux || darwin

package diagnostics

import (
	"context"
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

const directoryFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

type store struct {
	dir *os.File
}

func openParent(path string) (*os.File, string, error) {
	// Walk the input components without cleaning away a symlink before "..".
	if strings.ContainsRune(path, 0) {
		return nil, "", unix.EINVAL
	}
	parent, leaf := splitDestination(path)
	if leaf == "" || leaf == "." || leaf == ".." {
		return nil, "", unix.EINVAL
	}
	base := "."
	if strings.HasPrefix(path, "/") {
		base = "/"
	}
	fd, err := unix.Open(base, directoryFlags, 0)
	if err != nil {
		return nil, "", err
	}
	for component := range strings.SplitSeq(parent, "/") {
		if component == "" || component == "." {
			continue
		}
		next, err := unix.Openat(fd, component, directoryFlags, 0)
		_ = unix.Close(fd)
		if err != nil {
			return nil, "", err
		}
		fd = next
	}
	return os.NewFile(uintptr(fd), parent), leaf, nil
}

func splitDestination(path string) (string, string) {
	path = strings.TrimRight(path, "/")
	index := strings.LastIndexByte(path, '/')
	return path[:index+1], path[index+1:]
}

func reserve(path string) (*store, error) {
	parent, leaf, err := openParent(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = parent.Close() }()
	fd := int(parent.Fd())

	// mkdirat does not return a descriptor. Require a parent whose ownership
	// and permissions protect the new name until openat pins it.
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return nil, err
	}
	if (stat.Uid != uint32(os.Geteuid()) && stat.Uid != 0) ||
		(stat.Mode&0o022 != 0 && stat.Mode&unix.S_ISVTX == 0) {
		return nil, unix.EACCES
	}
	if err := unix.Mkdirat(fd, leaf, 0o700); err != nil {
		return nil, err
	}
	child, err := unix.Openat(fd, leaf, directoryFlags, 0)
	if err != nil {
		return nil, err
	}
	return &store{dir: os.NewFile(uintptr(child), path)}, nil
}

func (s *store) stillAt(path string) bool {
	parent, leaf, err := openParent(path)
	if err != nil {
		return false
	}
	defer func() { _ = parent.Close() }()
	var name, pinned unix.Stat_t
	return unix.Fstatat(int(parent.Fd()), leaf, &name, unix.AT_SYMLINK_NOFOLLOW) == nil &&
		unix.Fstat(int(s.dir.Fd()), &pinned) == nil &&
		name.Dev == pinned.Dev && name.Ino == pinned.Ino
}

func (s *store) publish(ctx context.Context, name string, fill func(*os.File) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fd := int(s.dir.Fd())
	temp := name + ".partial"
	tempFD, err := unix.Openat(fd, temp, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Unlinkat(fd, temp, 0) }()
	file := os.NewFile(uintptr(tempFD), temp)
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
	return unix.Linkat(fd, temp, fd, name, 0)
}

func directoryProblem(err error) *Problem {
	if errors.Is(err, unix.EEXIST) {
		return &Problem{Code: "directory_exists", Message: "diagnostics output directory already exists"}
	}
	return &Problem{Code: "io_failed", Message: "could not reserve a private diagnostics directory"}
}
