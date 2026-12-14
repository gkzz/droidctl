package cli

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/gkzz/droidctl/internal/executor"
)

func TestListCommand(t *testing.T) {
	t.Setenv("ANDROID_ADB_SERVER_ADDRESS", "localhost")
	t.Setenv("ANDROID_ADB_SERVER_PORT", "5037")
	for _, tc := range []struct {
		name, args, rows string
		code             int
		out, diagnostic  string
		calls            int
	}{
		{"text", "device list", "a offline\nb device transport_id:7\n", 0, "a\toffline\nb\tdevice\n", "", 1},
		{"empty", "device list --output=json --verbose", "", 0, "{\"schema_version\":1,\"status\":\"success\",\"devices\":[]}\n", "ADB", 1},
		{"invalid", "device list --timeout 0 --output json", "", 2, "invalid_arguments", "", 0},
		{"unknown", "device list --serial a --output json", "", 2, "invalid_arguments", "", 0},
		{"single dash before error", "-output=json device list --unknown", "", 2, `"code":"invalid_arguments"`, "", 0},
		{"single dash after error", "device list --unknown -output json", "", 2, `"code":"invalid_arguments"`, "", 0},
		{"flag value", "device list -adb-path -output=json --unknown", "", 2, "", "unknown", 0},
		{"terminator", "device list -- --output=json", "", 2, "", "positional", 0},
		{"port", "device list --adb-port= --output json", "", 2, "invalid_arguments", "", 0},
		{"output", "device list --output xml", "", 2, "", "output", 0},
		{"help", "device list --output json --help", "", 0, "Usage:", "", 0},
		{"malformed", "device list --output json", "bad", 3, "adb_failed", "", 1},
		{"cancel", "device list --output json", "", 130, "cancelled", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.name == "cancel" {
				cancel()
			}
			calls := 0
			runner := runFunc(func(ctx context.Context, _ executor.Request) (executor.Result, error) {
				calls++
				return executor.Result{Stdout: []byte("List of devices attached\n" + tc.rows)}, nil
			})
			var out, diag bytes.Buffer
			code := Run(ctx, strings.Fields(tc.args), runner, &out, &diag)
			matches := func(got, want string) bool {
				if want == "" || strings.HasSuffix(want, "\n") {
					return got == want
				}
				return strings.Contains(got, want)
			}
			if code != tc.code || calls != tc.calls || !matches(out.String(), tc.out) || !matches(diag.String(), tc.diagnostic) {
				t.Fatalf("exit %d, calls %d, stdout %q, stderr %q", code, calls, out.String(), diag.String())
			}
		})
	}
}

func TestListDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		runner := runFunc(func(ctx context.Context, _ executor.Request) (executor.Result, error) {
			<-ctx.Done()
			return executor.Result{}, ctx.Err()
		})
		var out, diag bytes.Buffer
		args := []string{"--output", "json", "device", "list", "--timeout", "1s", "--adb-host", "localhost", "--adb-port", "5037"}
		code := Run(t.Context(), args, runner, &out, &diag)
		if code != 124 || !strings.Contains(out.String(), `"code":"timeout"`) || diag.Len() != 0 {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), diag.String())
		}
	})
}

func TestListJSONRows(t *testing.T) {
	const rows = "z offline transport_id:2\na device transport_id:1\nb unauthorized\nc no permissions\nd future\na device transport_id:3\n"
	const want = `{"schema_version":1,"status":"success","devices":[{"serial":"z","state":"offline"},{"serial":"a","state":"device"},{"serial":"b","state":"unauthorized"},{"serial":"c","state":"no permissions"},{"serial":"d","state":"future"},{"serial":"a","state":"device"}]}`
	runner := runFunc(func(context.Context, executor.Request) (executor.Result, error) {
		return executor.Result{Stdout: []byte("List of devices attached\n" + rows)}, nil
	})
	args := strings.Fields("device list -output=json --adb-host localhost --adb-port 5037")
	var out, diag bytes.Buffer
	code := Run(t.Context(), args, runner, &out, &diag)
	if code != 0 || out.String() != want+"\n" || diag.Len() != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), diag.String())
	}
}

type responseWriterFunc func([]byte) (int, error)

func (f responseWriterFunc) Write(p []byte) (int, error) { return f(p) }

func TestListInterruptedDuringResponse(t *testing.T) {
	for _, tc := range []struct {
		name, format       string
		failWrite, failADB bool
		want               int
	}{
		{"deadline during JSON", "json", false, false, 124},
		{"deadline during failed write", "text", true, false, 124},
		{"cancel during text", "text", false, false, 130},
		{"cancel during failed write", "json", true, false, 130},
		{"cancel during error response", "json", false, true, 130},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var command context.Context
				runner := runFunc(func(ctx context.Context, _ executor.Request) (executor.Result, error) {
					command = ctx
					if tc.failADB {
						return executor.Result{}, io.ErrUnexpectedEOF
					}
					return executor.Result{Stdout: []byte("List of devices attached\na device\n")}, nil
				})
				writes := 0
				stdout := responseWriterFunc(func(p []byte) (int, error) {
					writes++
					if tc.want == 130 {
						cancel()
					}
					<-command.Done()
					if tc.failWrite {
						return 0, io.ErrClosedPipe
					}
					return len(p), nil
				})
				var diag bytes.Buffer
				args := []string{"device", "list", "--output", tc.format, "--adb-host", "localhost", "--adb-port", "5037", "--timeout", "1s"}
				code := Run(ctx, args, runner, stdout, &diag)
				if code != tc.want || writes != 1 || (diag.Len() > 0) != tc.failWrite {
					t.Fatalf("exit %d, writes %d, stderr %q", code, writes, diag.String())
				}
			})
		})
	}
}
