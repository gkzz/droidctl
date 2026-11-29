package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	const version = "v1.2.3"
	for _, tc := range []struct {
		name       string
		args       []string
		exit       int
		stdout     string
		json       map[string]any
		wantStderr bool
	}{
		{name: "no arguments", stdout: rootHelp},
		{name: "explicit root help", args: []string{"--output", "json", "--help"}, stdout: rootHelp},
		{name: "help command", args: []string{"help", "version"}, stdout: versionHelp},
		{name: "short help", args: []string{"version", "-h"}, stdout: versionHelp},
		{name: "text version", args: []string{"version"}, stdout: "droidctl version v1.2.3\n"},
		{name: "JSON before command", args: []string{"--output", "json", "version"}, json: versionJSON(version)},
		{name: "JSON after command", args: []string{"version", "--output=json"}, json: versionJSON(version)},
		{name: "last valid output wins", args: []string{"--output=json", "version", "--output=text"}, stdout: "droidctl version v1.2.3\n"},
		{name: "unknown command", args: []string{"device", "list"}, exit: 2, wantStderr: true},
		{name: "extra argument", args: []string{"version", "extra"}, exit: 2, wantStderr: true},
		{name: "option terminator", args: []string{"version", "--", "--output=json"}, exit: 2, wantStderr: true},
		{name: "invalid format", args: []string{"--output=json", "version", "--output=yaml"}, exit: 2, wantStderr: true},
		{name: "missing format", args: []string{"version", "--output"}, exit: 2, wantStderr: true},
		{name: "invalid help topic", args: []string{"help", "device"}, exit: 2, wantStderr: true},
		{
			name: "JSON usage error", args: []string{"version", "--bad", "--output", "json"}, exit: 2,
			json: map[string]any{
				"schema_version": float64(1), "status": "error",
				"error": map[string]any{"code": "invalid_arguments", "message": "unknown option \"--bad\""},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := Run(tc.args, &stdout, &stderr, version); got != tc.exit {
				t.Fatalf("exit = %d, want %d (stderr: %s)", got, tc.exit, &stderr)
			}
			if tc.wantStderr != (stderr.Len() > 0) {
				t.Errorf("unexpected stderr: %q", stderr.String())
			}
			if tc.json == nil {
				if stdout.String() != tc.stdout {
					t.Errorf("stdout = %q, want %q", stdout.String(), tc.stdout)
				}
				return
			}
			if strings.Count(stdout.String(), "\n") != 1 || !strings.HasSuffix(stdout.String(), "\n") {
				t.Errorf("expected exactly one newline-terminated JSON object, got %q", stdout.String())
			}
			var got map[string]any
			if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.json) {
				t.Errorf("JSON = %#v, want %#v", got, tc.json)
			}
		})
	}
}

func versionJSON(version string) map[string]any {
	return map[string]any{"schema_version": float64(1), "status": "success", "version": version}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("test write failure")
}

func TestStdoutFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "help", args: []string{"--help"}},
		{name: "text version", args: []string{"version"}},
		{name: "JSON version", args: []string{"version", "--output=json"}},
		{name: "JSON usage error", args: []string{"unknown", "--output=json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			if got := Run(tc.args, failingWriter{}, &stderr, "devel"); got != 3 {
				t.Errorf("exit = %d, want 3", got)
			}
			if !strings.Contains(stderr.String(), "test write failure") {
				t.Errorf("stderr = %q, want write failure", stderr.String())
			}
		})
	}
}
