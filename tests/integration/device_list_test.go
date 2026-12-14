package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDeviceListCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake adb script requires a Unix shell")
	}
	root := repositoryRoot(t)
	work := t.TempDir()
	binary := filepath.Join(work, "droidctl")
	build := exec.Command("go", "build", "-o", binary, "./cmd/droidctl")
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build droidctl: %v\n%s", err, output)
	}

	adb := filepath.Join(work, "fake-adb")
	script := `#!/bin/sh
printf '%s\n' "$@" > "$DROIDCTL_TEST_ARGS"
if [ -n "$DROIDCTL_TEST_ERROR" ]; then
  printf '%s\n' "$DROIDCTL_TEST_ERROR" >&2
  exit 1
fi
printf '%s\n' 'List of devices attached' 'emulator-5554 device product:sdk_gphone64_x86_64 transport_id:3'
`
	if err := os.WriteFile(adb, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Run("JSON output and effective server", func(t *testing.T) {
		argsFile := filepath.Join(work, "args-success")
		t.Setenv("ANDROID_ADB_SERVER_ADDRESS", "127.0.0.1")
		t.Setenv("ANDROID_ADB_SERVER_PORT", "15037")
		t.Setenv("DROIDCTL_TEST_ARGS", argsFile)
		t.Setenv("DROIDCTL_TEST_ERROR", "")
		cmd := exec.Command(binary, "device", "list", "--output", "json", "--adb-path", adb)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("droidctl: %v, stderr %q", err, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("stderr = %q, want empty", stderr.String())
		}
		var got struct {
			SchemaVersion int    `json:"schema_version"`
			Status        string `json:"status"`
			Devices       []struct {
				Serial string `json:"serial"`
				State  string `json:"state"`
			} `json:"devices"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatalf("stdout is not JSON: %q: %v", stdout.String(), err)
		}
		if got.SchemaVersion != 1 || got.Status != "success" || len(got.Devices) != 1 || got.Devices[0].Serial != "emulator-5554" || got.Devices[0].State != "device" {
			t.Errorf("JSON response = %+v", got)
		}
		adbArgs, err := os.ReadFile(argsFile)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"-H\n127.0.0.1\n", "-P\n15037\n", "devices\n-l\n"} {
			if !strings.Contains(string(adbArgs), want) {
				t.Errorf("adb arguments %q do not contain %q", adbArgs, want)
			}
		}
	})

	t.Run("explicit server flags take precedence over environment", func(t *testing.T) {
		argsFile := filepath.Join(work, "args-explicit-server")
		t.Setenv("ANDROID_ADB_SERVER_ADDRESS", "127.0.0.1")
		t.Setenv("ANDROID_ADB_SERVER_PORT", "15037")
		t.Setenv("DROIDCTL_TEST_ARGS", argsFile)
		t.Setenv("DROIDCTL_TEST_ERROR", "")
		cmd := exec.Command(binary, "device", "list", "--output", "json", "--adb-path", adb,
			"--adb-host", "127.0.0.2", "--adb-port", "15038")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("droidctl: %v, output %q", err, output)
		}
		adbArgs, err := os.ReadFile(argsFile)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"-H\n127.0.0.2\n", "-P\n15038\n"} {
			if !strings.Contains(string(adbArgs), want) {
				t.Errorf("adb arguments %q do not contain %q", adbArgs, want)
			}
		}
	})

	t.Run("JSON stdout write failure returns execution error", func(t *testing.T) {
		t.Setenv("DROIDCTL_TEST_ARGS", filepath.Join(work, "args-broken-stdout"))
		t.Setenv("DROIDCTL_TEST_ERROR", "")
		cmd := exec.Command(binary, "device", "list", "--output", "json", "--adb-path", adb)
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
		cmd.Stdout = writer
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			_ = writer.Close()
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		err = cmd.Wait()
		exitError, ok := err.(*exec.ExitError)
		if !ok || exitError.ExitCode() != 3 {
			t.Fatalf("exit error = %v, want exit code 3; stderr %q", err, stderr.String())
		}
		if !strings.Contains(stderr.String(), "write response") {
			t.Errorf("stderr = %q, want write diagnostic", stderr.String())
		}
	})

	t.Run("ADB failure retains diagnostic in JSON", func(t *testing.T) {
		argsFile := filepath.Join(work, "args-failure")
		t.Setenv("DROIDCTL_TEST_ARGS", argsFile)
		t.Setenv("DROIDCTL_TEST_ERROR", "synthetic adb failure")
		cmd := exec.Command(binary, "device", "list", "--output", "json", "--adb-path", adb)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if err == nil {
			t.Fatalf("droidctl succeeded, stdout %q", stdout.String())
		}
		var got struct {
			SchemaVersion int    `json:"schema_version"`
			Status        string `json:"status"`
			Error         struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatalf("stdout is not JSON: %q: %v", stdout.String(), err)
		}
		if got.SchemaVersion != 1 || got.Status != "error" || got.Error.Code != "adb_failed" || !strings.Contains(got.Error.Message, "synthetic adb failure") {
			t.Errorf("JSON response = %+v", got)
		}
		if stderr.Len() != 0 {
			t.Errorf("stderr = %q, want empty in JSON mode", stderr.String())
		}
	})
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve integration test path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
}
