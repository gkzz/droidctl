//go:build linux || darwin

package diagnostics

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

func TestReserveRejectsExistingEntries(t *testing.T) {
	for name, prepare := range map[string]func(string) error{
		"directory": func(path string) error { return os.Mkdir(path, 0o700) },
		"file":      func(path string) error { return os.WriteFile(path, []byte("original"), 0o600) },
		"dangling":  func(path string) error { return os.Symlink("missing", path) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := outputPath(t)
			if err := prepare(dir); err != nil {
				t.Fatal(err)
			}
			result := Collect(context.Background(), dir, "synthetic", sourceFunc(func(context.Context, Artifact, io.Writer) error {
				t.Fatal("capture started without a reserved directory")
				return nil
			}))
			if result.Error == nil || result.Error.Code != "directory_exists" || result.ManifestPath != "" {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}

func TestReserveRejectsUnsafeParents(t *testing.T) {
	dir := outputPath(t)
	parent := filepath.Dir(dir)
	actual := filepath.Join(parent, "actual")
	if err := os.Mkdir(actual, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "link")
	if err := os.Symlink(actual, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link + "/capture", link + "/../capture"} {
		t.Run(path, func(t *testing.T) {
			if s, err := reserve(path); err == nil {
				_ = s.dir.Close()
				t.Fatal("accepted a symlinked parent")
			}
		})
	}
	t.Run("unprotected", func(t *testing.T) {
		if err := os.Chmod(actual, 0o777); err != nil {
			t.Fatal(err)
		}
		if s, err := reserve(filepath.Join(actual, "unsafe")); !errors.Is(err, unix.EACCES) {
			if s != nil {
				_ = s.dir.Close()
			}
			t.Fatalf("unprotected parent: %v", err)
		}
	})
	t.Run("unwritable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can write to a read-only destination")
		}
		if err := os.Chmod(actual, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(actual, 0o700); err != nil {
				t.Error(err)
			}
		})
		if s, err := reserve(filepath.Join(actual, "unwritable")); !errors.Is(err, unix.EACCES) {
			if s != nil {
				_ = s.dir.Close()
			}
			t.Fatalf("unwritable destination: %v", err)
		}
	})
}

func TestReserveConcurrent(t *testing.T) {
	const attempts = 8
	dir := outputPath(t)
	start := make(chan struct{})
	results := make(chan error, attempts)
	var group sync.WaitGroup
	for range attempts {
		group.Go(func() {
			<-start
			s, err := reserve(dir)
			if err == nil {
				_ = s.dir.Close()
			}
			results <- err
		})
	}
	close(start)
	group.Wait()
	close(results)
	successes := 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, os.ErrExist):
		default:
			t.Fatalf("reserve: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful reservations = %d", successes)
	}
	assertPrivateMode(t, dir, 0o700)
}

func TestCollectDirectoryReplacement(t *testing.T) {
	dir := outputPath(t)
	moved := dir + "-moved"
	result := Collect(context.Background(), dir, "synthetic", sourceFunc(func(_ context.Context, a Artifact, dst io.Writer) error {
		if a == Logcat {
			if err := os.Rename(dir, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			_, err := io.WriteString(dst, "original directory")
			return err
		}
		return errors.New("synthetic failure")
	}))
	if result.ManifestPath != "" || result.Error == nil || result.Error.Code != "io_failed" {
		t.Fatalf("moved result = %+v", result)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("replacement directory was modified: %v, %v", entries, err)
	}
	for _, name := range []string{"logcat.txt", "manifest.json"} {
		assertPrivateMode(t, filepath.Join(moved, name), 0o600)
	}
	data, err := os.ReadFile(filepath.Join(moved, "logcat.txt"))
	if err != nil || string(data) != "original directory" {
		t.Fatalf("pinned artifact = %q, %v", data, err)
	}
}

func assertPrivateMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != want {
		t.Fatalf("%s mode = %o, want %o", path, info.Mode().Perm(), want)
	}
}

func TestStorePublication(t *testing.T) {
	dir := outputPath(t)
	s, err := reserve(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.dir.Close() })
	ctx := context.Background()
	final := filepath.Join(dir, "evidence")
	temporary := final + ".partial"
	fill := func(f *os.File) error {
		if _, err := io.WriteString(f, "complete evidence"); err != nil {
			return err
		}
		if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("final file visible before publication: %v", err)
		}
		return nil
	}
	t.Run("temporary collision", func(t *testing.T) {
		if err := os.WriteFile(temporary, []byte("existing"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := s.publish(ctx, "evidence", fill); !errors.Is(err, os.ErrExist) {
			t.Fatalf("publish error = %v", err)
		}
		data, err := os.ReadFile(temporary)
		if err != nil || string(data) != "existing" {
			t.Fatalf("existing temporary file = %q, %v", data, err)
		}
		if err := os.Remove(temporary); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("complete", func(t *testing.T) {
		if err := s.publish(ctx, "evidence", fill); err != nil {
			t.Fatal(err)
		}
		assertPrivateMode(t, final, 0o600)
	})
	t.Run("no overwrite", func(t *testing.T) {
		if err := s.publish(ctx, "evidence", func(f *os.File) error {
			_, err := io.WriteString(f, "replacement")
			return err
		}); !errors.Is(err, os.ErrExist) {
			t.Fatalf("publish error = %v", err)
		}
		data, err := os.ReadFile(final)
		if err != nil || !bytes.Equal(data, []byte("complete evidence")) {
			t.Fatalf("final file = %q, %v", data, err)
		}
		if _, err := os.Lstat(temporary); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("temporary file left after failure: %v", err)
		}
	})
	t.Run("write failure", func(t *testing.T) {
		err := s.publish(ctx, "broken", func(f *os.File) error {
			// Use a read-only descriptor to force a write error without
			// changing permissions or exhausting the test host's disk.
			reader, err := os.Open(filepath.Join(dir, "broken.partial"))
			if err != nil {
				return err
			}
			defer func() { _ = reader.Close() }()
			_, writeErr := reader.Write([]byte("incomplete"))
			if writeErr == nil {
				t.Fatal("write to a read-only descriptor succeeded")
			}
			_, err = io.WriteString(f, "synthetic prefix")
			return errors.Join(writeErr, err)
		})
		if err == nil {
			t.Fatal("expected write failure")
		}
		for _, name := range []string{"broken", "broken.partial"} {
			if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s remained: %v", name, err)
			}
		}
	})
	t.Run("close failure", func(t *testing.T) {
		err := s.publish(ctx, "closed", func(f *os.File) error {
			_, err := io.WriteString(f, "complete payload")
			if err != nil {
				return err
			}
			return f.Close()
		})
		if !errors.Is(err, os.ErrClosed) {
			t.Fatalf("publish error = %v", err)
		}
		for _, name := range []string{"closed", "closed.partial"} {
			if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s remained: %v", name, err)
			}
		}
	})
}
