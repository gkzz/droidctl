package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "droidctl")
	build := exec.Command("go", "build", "-o", binary, "../../cmd/droidctl")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	fake := filepath.Join(dir, "fake adb")
	script := `#!/bin/sh
[ "$#" = 6 ] && [ "$1" = -H ] && [ "$2" = localhost ] &&
[ "$3" = -P ] && [ "$4" = 5037 ] && [ "$5" = devices ] && [ "$6" = -l ] || exit 66
[ -z "${ANDROID_SERIAL+x}${ANDROID_ADB_SERVER_ADDRESS+x}${ANDROID_ADB_SERVER_PORT+x}${ADB_SERVER_SOCKET+x}" ] || exit 67
case "$DROIDCTL_TEST_MODE" in
  fail) echo 'test failure detail' >&2; exit 9 ;;
  timeout) exec sleep 10 ;;
  empty) printf 'List of devices attached\n\n'; exit ;;
esac
echo 'test warning' >&2
printf 'List of devices attached\nsynthetic-1\tdevice transport_id:7\nsynthetic-2\toffline\n'
`
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	base := []string{"--adb-path", fake, "--adb-host", "localhost", "--adb-port", "5037", "device", "list"}
	for _, tc := range []struct {
		name, mode, stdout, stderr string
		args                       []string
		exit                       int
		asJSON                     bool
	}{
		{name: "help", args: []string{"--help"}, stdout: "Usage: droidctl"},
		{name: "version", args: []string{"version"}, stdout: "droidctl dev"},
		{name: "text", args: base, stdout: "synthetic-2\toffline", stderr: "test warning"},
		{name: "json", args: appendCopy(base, "--output=json"), stdout: `"transport_id":7`, stderr: "test warning", asJSON: true},
		{name: "empty JSON", mode: "empty", args: appendCopy(base, "--output=json"), stdout: `"devices":[]`, asJSON: true},
		{name: "process failure", mode: "fail", args: appendCopy(base, "--output=json"), stdout: `"code":"adb_failed"`, stderr: "test failure detail", exit: 3, asJSON: true},
		{name: "timeout", mode: "timeout", args: appendCopy(base, "--output=json", "--timeout=100ms"), stdout: `"code":"timeout"`, exit: 124, asJSON: true},
		{name: "invalid timeout", args: appendCopy(base, "--output=json", "--timeout=0s"), stdout: `"code":"invalid_arguments"`, exit: 2, asJSON: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(binary, tc.args...)
			cmd.Env = append(os.Environ(), "ANDROID_SERIAL=wrong", "ANDROID_ADB_SERVER_ADDRESS=wrong", "ANDROID_ADB_SERVER_PORT=1", "ADB_SERVER_SOCKET=tcp:wrong:1", "DROIDCTL_TEST_MODE="+tc.mode)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.Output()
			code := 0
			if err != nil {
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatal(err)
				}
				code = exit.ExitCode()
			}
			if code != tc.exit || !strings.Contains(string(stdout), tc.stdout) || !strings.Contains(stderr.String(), tc.stderr) || (tc.asJSON && !json.Valid(stdout)) {
				t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr.String())
			}
		})
	}
}

func appendCopy(args []string, extra ...string) []string {
	return append(append([]string(nil), args...), extra...)
}
