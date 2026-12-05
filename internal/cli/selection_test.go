package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gkzz/droidctl/internal/adb"
	"github.com/gkzz/droidctl/internal/device"
	"github.com/gkzz/droidctl/internal/executor"
)

type discoverFunc func(context.Context) ([]adb.Device, error)

func (f discoverFunc) ListDevices(ctx context.Context) ([]adb.Device, error) { return f(ctx) }

type runFunc func(context.Context, executor.Request) (executor.Result, error)

func (f runFunc) Run(ctx context.Context, req executor.Request) (executor.Result, error) {
	return f(ctx, req)
}

func newListClient(t *testing.T, rows string) *adb.Client {
	t.Helper()
	client, err := adb.New(runFunc(func(_ context.Context, req executor.Request) (executor.Result, error) {
		if want := []string{"-H", "localhost", "-P", "5037", "devices", "-l"}; !slices.Equal(req.Args, want) {
			t.Fatalf("ADB args = %v, want %v", req.Args, want)
		}
		for _, env := range req.Env {
			if strings.HasPrefix(env, "ANDROID_SERIAL=") {
				t.Fatal("ANDROID_SERIAL reached discovery")
			}
		}
		return executor.Result{Stdout: []byte("List of devices attached\n" + rows)}, nil
	}), adb.Config{Host: new("localhost"), Port: new("5037")})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestSelectDevicePreservesDiscoveryRow(t *testing.T) {
	client := newListClient(t, "emulator-5554 device transport_id:42\n")
	var stdout, stderr bytes.Buffer
	selected, code := SelectDevice(t.Context(), client, SelectionOptions{Output: new("json")}, &stdout, &stderr)
	want := &adb.Device{Serial: "emulator-5554", State: "device", TransportID: new(uint64(42))}
	if code != 0 || !reflect.DeepEqual(selected, want) || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("selected = %#v, exit = %d, stdout = %q, stderr = %q, want %#v, exit 0 and empty streams",
			selected, code, stdout.String(), stderr.String(), want)
	}
}

func TestSelectDeviceAmbiguity(t *testing.T) {
	t.Setenv("ANDROID_SERIAL", "emulator-5554")
	rows := []string{
		"emulator-5556 device transport_id:3\n",
		"emulator-5554 device transport_id:1\n",
		"(no serial number) unauthorized transport_id:4\n",
		"emulator-5554 offline transport_id:2\n",
	}
	reversed := slices.Clone(rows)
	slices.Reverse(reversed)
	for _, tc := range []struct {
		name       string
		serial     *string
		candidates []string
		message    string
	}{
		{"implicit", nil, []string{"(no serial number)", "emulator-5554", "emulator-5554", "emulator-5556"}, "Specify --serial"},
		{"explicit", new("emulator-5554"), []string{"emulator-5554", "emulator-5554"}, `serial "emulator-5554" matches multiple devices`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, order := range [][]string{rows, reversed} {
				for _, format := range []*string{nil, new("json")} {
					client := newListClient(t, strings.Join(order, ""))
					var stdout, stderr bytes.Buffer
					opts := SelectionOptions{Target: device.SelectionOptions{Serial: tc.serial}, Output: format}
					selected, code := SelectDevice(t.Context(), client, opts, &stdout, &stderr)
					if selected != nil || code != 2 {
						t.Fatalf("selected = %v, exit = %d, want nil and 2", selected, code)
					}
					if format != nil {
						checkJSONError(t, stdout.String(), "ambiguous_device", tc.candidates, tc.message)
						if stderr.Len() != 0 {
							t.Errorf("stderr = %q", stderr.String())
						}
						continue
					}
					message, candidates, _ := strings.Cut(stderr.String(), "\n")
					if stdout.Len() != 0 || !strings.Contains(message, tc.message) ||
						candidates != "Candidates: "+strings.Join(tc.candidates, ", ")+"\n" {
						t.Errorf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
					}
				}
			}
		})
	}
}

func TestSelectDeviceDiscoveryFailure(t *testing.T) {
	for _, tt := range []struct {
		name       string
		result     executor.Result
		err        error
		message    string
		diagnostic string
	}{
		{
			name: "subprocess failure",
			result: executor.Result{
				Stdout: []byte("List of devices attached\nemulator-5554 device transport_id:1\n"),
				Stderr: []byte("error: cannot connect to daemon\x1b\n"),
			},
			err:        errors.New("exit status 1"),
			message:    "adb devices -l: exit status 1",
			diagnostic: `ADB stderr: "error: cannot connect to daemon\x1b"`,
		},
		{
			name:    "parse failure",
			result:  executor.Result{Stdout: []byte("List of devices attached\nemulator-5554 device transport_id:1\nmalformed-row\n")},
			message: "line 3: missing device state",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, format := range []string{"text", "json"} {
				t.Run(format, func(t *testing.T) {
					client, err := adb.New(runFunc(func(context.Context, executor.Request) (executor.Result, error) {
						return tt.result, tt.err
					}), adb.Config{Host: new("localhost"), Port: new("5037")})
					if err != nil {
						t.Fatal(err)
					}
					var stdout, stderr bytes.Buffer
					opts := SelectionOptions{Target: device.SelectionOptions{Serial: new("emulator-5554")}, Output: &format}
					selected, code := SelectDevice(t.Context(), client, opts, &stdout, &stderr)
					if selected != nil || code != 3 {
						t.Fatalf("selected = %v, exit = %d, want nil and 3", selected, code)
					}
					message := tt.message
					if tt.diagnostic != "" {
						message += "; " + tt.diagnostic
					}
					if format == "json" {
						checkJSONError(t, stdout.String(), "adb_failed", nil, message)
						if stderr.Len() != 0 {
							t.Errorf("stderr = %q", stderr.String())
						}
						return
					}
					if stdout.Len() != 0 || !strings.Contains(stderr.String(), message) {
						t.Errorf("stdout = %q, stderr = %q, want empty stdout and stderr containing %q", stdout.String(), stderr.String(), message)
					}
				})
			}
		})
	}
}

func TestSelectionValidation(t *testing.T) {
	for _, tt := range []struct {
		name    string
		opts    SelectionOptions
		message string
	}{
		{"empty serial", SelectionOptions{Target: device.SelectionOptions{Serial: new("")}}, "non-empty device serial"},
		{"display placeholder", SelectionOptions{Target: device.SelectionOptions{Serial: new(adb.MissingSerial)}}, adb.MissingSerial},
		{"dismiss without serial", SelectionOptions{Target: device.SelectionOptions{RequireSerial: true}}, "device serial is required"},
		{"explicit empty host", SelectionOptions{ADBHost: new("")}, "--adb-host and --adb-port are only supported by device list"},
		{"explicit port", SelectionOptions{ADBPort: new("5037")}, "--adb-host and --adb-port are only supported by device list"},
		{"non-empty host", SelectionOptions{ADBHost: new("localhost")}, "--adb-host and --adb-port are only supported by device list"},
		{"empty port", SelectionOptions{ADBPort: new("")}, "--adb-host and --adb-port are only supported by device list"},
		{"text validation", SelectionOptions{Output: new("text"), Target: device.SelectionOptions{Serial: new("")}}, "a non-empty device serial is required"},
		{"invalid output", SelectionOptions{Output: new("yaml")}, `invalid --output "yaml". Use text or json`},
		{"empty output", SelectionOptions{Output: new("")}, `invalid --output "". Use text or json`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			textError := tt.opts.Output != nil
			if !textError {
				tt.opts.Output = new("json")
			}
			check := func(stdout, stderr string, code int) {
				t.Helper()
				if code != 2 {
					t.Fatalf("exit = %d, want 2", code)
				}
				if textError {
					if stdout != "" || stderr != tt.message+"\n" {
						t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
					}
					return
				}
				if stderr != "" {
					t.Errorf("stderr = %q", stderr)
				}
				checkJSONError(t, stdout, "invalid_arguments", nil, tt.message)
			}
			var stdout, stderr bytes.Buffer
			code := ValidateSelectionOptions(tt.opts, &stdout, &stderr)
			check(stdout.String(), stderr.String(), code)

			stdout.Reset()
			stderr.Reset()
			discovery := discoverFunc(func(context.Context) ([]adb.Device, error) {
				t.Fatal("invalid arguments started discovery")
				return nil, nil
			})
			selected, code := SelectDevice(t.Context(), discovery, tt.opts, &stdout, &stderr)
			if selected != nil {
				t.Fatalf("selected = %v on validation failure", selected)
			}
			check(stdout.String(), stderr.String(), code)
		})
	}
	var output bytes.Buffer
	if code := ValidateSelectionOptions(SelectionOptions{}, &output, &output); code != 0 || output.Len() != 0 {
		t.Errorf("valid options gave exit %d and output %q", code, output.String())
	}
}

func TestSelectDeviceOutcome(t *testing.T) {
	t.Setenv("ANDROID_SERIAL", "another-device")
	for _, tt := range []struct {
		name    string
		target  device.SelectionOptions
		rows    []adb.Device
		err     error
		end     error
		code    int
		kind    string
		message string
	}{
		{name: "implicit selection", rows: []adb.Device{{Serial: "one", State: "device"}}},
		{name: "explicit dismissal target", target: device.SelectionOptions{Serial: new("one"), RequireSerial: true}, rows: []adb.Device{{Serial: "one", State: "device"}, {Serial: "other", State: "device"}}},
		{name: "no devices", code: 2, kind: "no_devices"},
		{name: "unknown serial", target: device.SelectionOptions{Serial: new("one")}, code: 2, kind: "unknown_serial", message: `"one"`},
		{name: "offline", rows: []adb.Device{{Serial: "one", State: "offline"}}, code: 2, kind: "unusable_device", message: "offline"},
		{name: "missing serial", rows: []adb.Device{{Serial: adb.MissingSerial, State: "device"}}, code: 2, kind: "unusable_device", message: "has no serial"},
		{name: "discovery failed", err: errors.New("ADB response was malformed"), code: 3, kind: "adb_failed", message: "ADB response was malformed"},
		{name: "step deadline", err: context.DeadlineExceeded, code: 3, kind: "adb_failed"},
		{name: "cancelled during discovery", end: context.Canceled, err: errors.New("ADB stopped"), code: 130, kind: "cancelled"},
		{name: "cancelled with usable rows", end: context.Canceled, rows: []adb.Device{{Serial: "one", State: "device"}}, code: 130, kind: "cancelled"},
		{name: "deadline before discovery", end: context.DeadlineExceeded, code: 124, kind: "timeout"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tt.end == context.DeadlineExceeded {
				var stop context.CancelFunc
				ctx, stop = context.WithDeadline(ctx, time.Unix(0, 0))
				defer stop()
			}
			discovery := discoverFunc(func(got context.Context) ([]adb.Device, error) {
				if got != ctx || tt.end == context.DeadlineExceeded {
					t.Fatal("unexpected discovery context")
				}
				if tt.end == context.Canceled {
					cancel()
				}
				return tt.rows, tt.err
			})
			var stdout, stderr bytes.Buffer
			selected, code := SelectDevice(ctx, discovery, SelectionOptions{Target: tt.target, Output: new("json")}, &stdout, &stderr)
			if code != tt.code || stderr.Len() != 0 {
				t.Fatalf("exit = %d, want %d, stderr = %q", code, tt.code, stderr.String())
			}
			if code == 0 {
				if selected == nil || selected.Serial != "one" || stdout.Len() != 0 {
					t.Fatalf("selected = %v, stdout = %q", selected, stdout.String())
				}
				return
			}
			if selected != nil {
				t.Fatalf("selected = %v on failure", selected)
			}
			checkJSONError(t, stdout.String(), tt.kind, nil, tt.message)
		})
	}
}

func TestSelectDeviceAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	discovery := discoverFunc(func(context.Context) ([]adb.Device, error) {
		t.Fatal("cancelled command started discovery")
		return nil, nil
	})
	var stdout, stderr bytes.Buffer
	selected, code := SelectDevice(ctx, discovery, SelectionOptions{Output: new("json")}, &stdout, &stderr)
	if selected != nil || code != 130 || stderr.Len() != 0 {
		t.Fatalf("selected = %v, exit = %d, stderr = %q", selected, code, stderr.String())
	}
	checkJSONError(t, stdout.String(), "cancelled", nil, "")
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestSelectDeviceDeadlineDuringDiscovery(t *testing.T) {
	for _, broken := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			discovery := discoverFunc(func(ctx context.Context) ([]adb.Device, error) {
				if err := ctx.Err(); err != nil {
					t.Fatalf("discovery started after command ended: %v", err)
				}
				<-ctx.Done()
				return nil, errors.New("ADB stopped")
			})
			var stdout, stderr bytes.Buffer
			var writer io.Writer = &stdout
			if broken {
				writer = brokenWriter{}
			}
			selected, code := SelectDevice(ctx, discovery, SelectionOptions{Output: new("json")}, writer, &stderr)
			if selected != nil || code != 124 {
				t.Fatalf("selected = %v, exit = %d, want nil and 124", selected, code)
			}
			if broken {
				if !strings.Contains(stderr.String(), "write JSON response") {
					t.Errorf("stderr = %q", stderr.String())
				}
				return
			}
			if stderr.Len() != 0 {
				t.Errorf("stderr = %q", stderr.String())
			}
			checkJSONError(t, stdout.String(), "timeout", nil, "")
		})
	}
}

func TestSelectionOutputFailure(t *testing.T) {
	for _, tt := range []struct {
		name   string
		cancel bool
		want   int
	}{
		{"broken stdout", false, 3},
		{"broken stdout after cancellation", true, 130},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			discovery := discoverFunc(func(context.Context) ([]adb.Device, error) {
				if tt.cancel {
					cancel()
				}
				return nil, nil
			})
			var stderr bytes.Buffer
			selected, code := SelectDevice(ctx, discovery, SelectionOptions{Output: new("json")}, brokenWriter{}, &stderr)
			if selected != nil || code != tt.want || !strings.Contains(stderr.String(), "write JSON response") {
				t.Errorf("selected = %v, exit = %d, stderr = %q", selected, code, stderr.String())
			}
		})
	}
}

func checkJSONError(t *testing.T, output, code string, serials []string, messageFragment string) {
	t.Helper()
	var got map[string]any
	if !strings.HasSuffix(output, "\n") || json.Unmarshal([]byte(output), &got) != nil {
		t.Fatalf("invalid JSON response %q", output)
	}
	payload, ok := got["error"].(map[string]any)
	if !ok {
		t.Fatalf("missing error object in %q", output)
	}
	message, ok := payload["message"].(string)
	if !ok || message == "" {
		t.Fatalf("missing error message in %q", output)
	}
	if !strings.Contains(message, messageFragment) {
		t.Errorf("message = %q, want it to contain %q", message, messageFragment)
	}
	wantError := map[string]any{"code": code, "message": message}
	if serials != nil {
		values := make([]any, len(serials))
		for i, serial := range serials {
			values[i] = serial
		}
		wantError["serials"] = values
	}
	want := map[string]any{"schema_version": float64(1), "status": "error", "error": wantError}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("response = %v, want %v", got, want)
	}
}
