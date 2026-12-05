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

func TestSelectDeviceWithFakeRunner(t *testing.T) {
	t.Setenv("ANDROID_SERIAL", "emulator-5554")
	const header = "List of devices attached\n"
	rows := []string{
		"emulator-5556 offline transport_id:3\n",
		"emulator-5554 device transport_id:1\n",
		"(no serial number) unauthorized transport_id:4\n",
		"emulator-5554 offline transport_id:2\n",
	}
	reversed := slices.Clone(rows)
	slices.Reverse(reversed)
	for _, order := range [][]string{rows, reversed} {
		for _, format := range []*string{nil, new("json")} {
			client, err := adb.New(runFunc(func(_ context.Context, req executor.Request) (executor.Result, error) {
				if want := []string{"-H", "localhost", "-P", "5037", "devices", "-l"}; !slices.Equal(req.Args, want) {
					t.Fatalf("ADB args = %v, want %v", req.Args, want)
				}
				for _, env := range req.Env {
					if strings.HasPrefix(env, "ANDROID_SERIAL=") {
						t.Fatal("ANDROID_SERIAL reached discovery")
					}
				}
				return executor.Result{Stdout: []byte(header + strings.Join(order, ""))}, nil
			}), adb.Config{Host: new("localhost"), Port: new("5037")})
			if err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			selected, code := SelectDevice(t.Context(), client, SelectionOptions{Output: format}, &stdout, &stderr)
			if selected != nil || code != 2 {
				t.Fatalf("selected = %v, exit = %d, want nil and 2", selected, code)
			}
			want := []string{"(no serial number)", "emulator-5554", "emulator-5554", "emulator-5556"}
			if format != nil {
				checkJSONError(t, stdout.String(), "ambiguous_device", want)
				if stderr.Len() != 0 {
					t.Errorf("stderr = %q", stderr.String())
				}
			} else if stdout.Len() != 0 || stderr.String() != "multiple devices found. Specify --serial\nCandidates: "+strings.Join(want, ", ")+"\n" {
				t.Errorf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
			}
		}
	}
}

func TestSelectDeviceValidation(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts SelectionOptions
	}{
		{"empty serial", SelectionOptions{Target: device.SelectionOptions{Serial: new("")}}},
		{"display placeholder", SelectionOptions{Target: device.SelectionOptions{Serial: new(adb.MissingSerial)}}},
		{"dismiss without serial", SelectionOptions{Target: device.SelectionOptions{RequireSerial: true}}},
		{"explicit empty host", SelectionOptions{ADBHost: new("")}},
		{"explicit port", SelectionOptions{ADBPort: new("5037")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.opts.Output = new("json")
			var stdout, stderr bytes.Buffer
			discovery := discoverFunc(func(context.Context) ([]adb.Device, error) {
				t.Fatal("invalid arguments started discovery")
				return nil, nil
			})
			selected, code := SelectDevice(t.Context(), discovery, tt.opts, &stdout, &stderr)
			if selected != nil || code != 2 || stderr.Len() != 0 {
				t.Fatalf("selected = %v, exit = %d, stderr = %q", selected, code, stderr.String())
			}
			checkJSONError(t, stdout.String(), "invalid_arguments", nil)
		})
	}
}

func TestSelectDeviceOutcome(t *testing.T) {
	t.Setenv("ANDROID_SERIAL", "another-device")
	for _, tt := range []struct {
		name   string
		target device.SelectionOptions
		rows   []adb.Device
		err    error
		end    error
		code   int
		kind   string
	}{
		{name: "implicit selection", rows: []adb.Device{{Serial: "one", State: "device"}}},
		{name: "explicit dismissal target", target: device.SelectionOptions{Serial: new("one"), RequireSerial: true}, rows: []adb.Device{{Serial: "one", State: "device"}, {Serial: "other", State: "device"}}},
		{name: "no devices", code: 2, kind: "no_devices"},
		{name: "unknown serial", target: device.SelectionOptions{Serial: new("one")}, code: 2, kind: "unknown_serial"},
		{name: "offline", rows: []adb.Device{{Serial: "one", State: "offline"}}, code: 2, kind: "unusable_device"},
		{name: "missing serial", rows: []adb.Device{{Serial: adb.MissingSerial, State: "device"}}, code: 2, kind: "unusable_device"},
		{name: "discovery failed", err: errors.New("discovery failed"), code: 3, kind: "adb_failed"},
		{name: "step deadline", err: context.DeadlineExceeded, code: 3, kind: "adb_failed"},
		{name: "cancelled during discovery", end: context.Canceled, err: errors.New("ADB stopped"), code: 130, kind: "cancelled"},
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
			checkJSONError(t, stdout.String(), tt.kind, nil)
		})
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestSelectionOutputFailure(t *testing.T) {
	for _, tt := range []struct {
		name, output string
		cancel       bool
		want         int
	}{
		{"invalid format", "yaml", false, 2},
		{"explicit empty format", "", false, 2},
		{"broken stdout", "json", false, 3},
		{"broken stdout after cancellation", "json", true, 130},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			discovery := discoverFunc(func(context.Context) ([]adb.Device, error) {
				if tt.want == 2 {
					t.Fatal("invalid output started discovery")
				}
				if tt.cancel {
					cancel()
				}
				return nil, nil
			})
			var stderr bytes.Buffer
			selected, code := SelectDevice(ctx, discovery, SelectionOptions{Output: new(tt.output)}, brokenWriter{}, &stderr)
			if selected != nil || code != tt.want || stderr.Len() == 0 {
				t.Errorf("selected = %v, exit = %d, stderr = %q", selected, code, stderr.String())
			}
		})
	}
}

func checkJSONError(t *testing.T, output, code string, serials []string) {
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
