package integration

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCLI(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "droidctl")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	buildCtx, cancelBuild := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancelBuild()
	build := exec.CommandContext(buildCtx, "go", "build", "-o", binary, "./cmd/droidctl")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, output)
	}

	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	version := info.Main.Version
	if version == "" || version == "(devel)" {
		version = "devel"
	}

	for _, tc := range []struct {
		name   string
		args   []string
		exit   int
		stdout string
		stderr string
	}{
		{name: "help", args: []string{"--help"}, stdout: "Usage:"},
		{name: "version", args: []string{"version"}, stdout: "droidctl version " + version + "\n"},
		{name: "JSON version", args: []string{"version", "--output", "json"}, stdout: "{\"schema_version\":1,\"status\":\"success\",\"version\":" + strconv.Quote(version) + "}\n"},
		{name: "text usage error", args: []string{"device", "list"}, exit: 2, stderr: "unexpected command"},
		{name: "JSON usage error", args: []string{"--output=json", "device", "list"}, exit: 2, stdout: "\"code\":\"invalid_arguments\""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, tc.args...)
			cmd.Env = append(cmd.Environ(), "PATH="+filepath.Dir(binary))
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			exit := 0
			if err := cmd.Run(); err != nil {
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) {
					t.Fatal(err)
				}
				exit = exitErr.ExitCode()
			}
			if exit != tc.exit {
				t.Errorf("exit = %d, want %d", exit, tc.exit)
			}
			checkStream(t, "stdout", stdout.String(), tc.stdout)
			checkStream(t, "stderr", stderr.String(), tc.stderr)
		})
	}

	t.Run("closed stdout pipe", func(t *testing.T) {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = writer.Close() })
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, "version")
		cmd.Stdout = writer
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		var exitErr *exec.ExitError
		if err := cmd.Run(); !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
			t.Fatalf("expected exit 3, got %v (stderr: %s)", err, &stderr)
		}
		checkStream(t, "stderr", stderr.String(), "write stdout")
	})
}

func checkStream(t *testing.T, name, got, want string) {
	t.Helper()
	if (want == "" && got != "") || !strings.Contains(got, want) {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}
