package adb

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gkzz/droidctl/internal/executor"
)

type fakeRunner func(context.Context, executor.Request) (executor.Result, error)

func (f fakeRunner) Run(ctx context.Context, req executor.Request) (executor.Result, error) {
	return f(ctx, req)
}

func ptr[T any](v T) *T { return &v }

func clearADBEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"ADB_SERVER_SOCKET", "ANDROID_ADB_SERVER_ADDRESS", "ANDROID_ADB_SERVER_PORT", "ANDROID_SERIAL"} {
		t.Setenv(key, "")
	}
}

func newClient(t *testing.T, runner Runner, config Config) *Client {
	t.Helper()
	client, err := New(runner, config)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestListDevices(t *testing.T) {
	clearADBEnv(t)
	for _, tc := range []struct {
		name   string
		stdout string
		want   []Device
	}{
		{"header without newline", "List of devices attached", []Device{}},
		{"header with LF", "List of devices attached\n", []Device{}},
		{"header with CRLF", "List of devices attached\r\n", []Device{}},
		{"empty", "List of devices attached\n\n", []Device{}},
		{"UTF-8 serial and unknown state", "List of devices attached\n端末\tfuture-state\n \t\n", []Device{{"端末", "future-state", nil}}},
		{"single", "List of devices attached\r\nserial-a\tdevice product:demo transport_id:42\r\n", []Device{{"serial-a", "device", ptr(uint64(42))}}},
		{"same serial", "List of devices attached\nserial-a device transport_id:1\nserial-a offline transport_id:18446744073709551615\n", []Device{
			{"serial-a", "device", ptr(uint64(1))}, {"serial-a", "offline", ptr(uint64(18446744073709551615))},
		}},
		{"mixed", "List of devices attached\nz offline transport_id:1\n\na unauthorized\nb recovery\nc no permissions (test detail); transport_id:2\n(no serial number) offline\ntransport_id:99 device\n", []Device{
			{"z", "offline", ptr(uint64(1))}, {"a", "unauthorized", nil}, {"b", "recovery", nil}, {"c", "no permissions", ptr(uint64(2))}, {"(no serial number)", "offline", nil}, {"transport_id:99", "device", nil},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newClient(t, fakeRunner(func(_ context.Context, req executor.Request) (executor.Result, error) {
				if req.Path != "adb" || !slices.Equal(req.Args, []string{"-H", "localhost", "-P", "5037", "devices", "-l"}) ||
					req.Limit != 1<<20 || req.Stdout != nil || req.Stderr != nil {
					t.Fatalf("unexpected request: path %q, args %q, limit %d, stdout writer set %t, stderr writer set %t",
						req.Path, req.Args, req.Limit, req.Stdout != nil, req.Stderr != nil)
				}
				return executor.Result{Stdout: []byte(tc.stdout), Stderr: []byte("stderr warning")}, nil
			}), Config{})
			got, err := client.ListDevices(t.Context())
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ListDevices = %#v, %v, want %#v", got, err, tc.want)
			}
		})
	}
}

func TestListDevicesMalformed(t *testing.T) {
	clearADBEnv(t)
	for _, stdout := range []string{
		"", "serial-a device\n",
		"List of devices attached\r",
		"List of devices attached\r\r\n",
		"List of devices attached\nserial-a device\nserial-b\n",
		"List of devices attached\nserial-a transport_id:1\n",
		"List of devices attached\nserial-a device transport_id:\n",
		"List of devices attached\nserial-a device transport_id:0\n",
		"List of devices attached\nserial-a device transport_id:+1\n",
		"List of devices attached\nserial-a device transport_id:18446744073709551616\n",
		"List of devices attached\nserial-a device transport_id:1 transport_id:2\n",
		"List of devices attached\nserial-a device transport_id:1\nserial-b offline transport_id:01\n",
		"List of devices attached\nserial\x00-a device\n",
		"List of devices attached\nserial-a\vdevice\n",
		"List of devices attached\nserial-a device product:demo\x1b\n",
		"List of devices attached\nserial-a device product:demo\u0085\n",
		"List of devices attached\nserial-a device\r",
		"List of devices attached\nserial-a device\nserial\u00a0device offline transport_id:7\n",
		"List of devices attached\n\u2003\n",
		"List of devices attached\nserial\xff device\n",
		"List of devices attached\nserial-a device product:\xff\n",
	} {
		t.Run(stdout, func(t *testing.T) {
			client := newClient(t, fakeRunner(func(context.Context, executor.Request) (executor.Result, error) {
				return executor.Result{Stdout: []byte(stdout)}, nil
			}), Config{})
			if list, err := client.ListDevices(t.Context()); err == nil || list != nil {
				t.Fatalf("ListDevices = %#v, %v, want parse error without a partial list", list, err)
			}
		})
	}
}

func TestListDevicesRunnerErrors(t *testing.T) {
	clearADBEnv(t)
	for _, want := range []error{errors.New("adb failed"), executor.ErrOutputLimit, context.Canceled, context.DeadlineExceeded} {
		t.Run(want.Error(), func(t *testing.T) {
			ctx := t.Context()
			switch want {
			case context.Canceled:
				child, cancel := context.WithCancel(ctx)
				cancel()
				ctx = child
			case context.DeadlineExceeded:
				child, cancel := context.WithTimeout(ctx, -time.Second)
				defer cancel()
				ctx = child
			}
			client := newClient(t, fakeRunner(func(got context.Context, _ executor.Request) (executor.Result, error) {
				if got != ctx {
					t.Fatal("runner did not receive the caller context")
				}
				return executor.Result{Stdout: []byte("List of devices attached\nserial-a device\n")}, want
			}), Config{})
			if list, err := client.ListDevices(ctx); !errors.Is(err, want) || list != nil {
				t.Fatalf("ListDevices = %#v, %v, want %v", list, err, want)
			}
		})
	}
}

func TestADBConfiguration(t *testing.T) {
	t.Setenv("ADB_SERVER_SOCKET", "tcp:unused:1")
	t.Setenv("ANDROID_SERIAL", "unused")
	t.Setenv("ANDROID_ADB_SERVER_ADDRESS", "adb.example")
	t.Setenv("ANDROID_ADB_SERVER_PORT", "15037")
	t.Setenv("DROIDCTL_TEST_ENV", "preserved")

	for _, tc := range []struct {
		name             string
		config           Config
		path, host, port string
	}{
		{"inherited", Config{}, "adb", "adb.example", "15037"},
		{"explicit host", Config{Path: ptr("/test path/adb"), Host: ptr("::1")}, "/test path/adb", "[::1]", "15037"},
		{"explicit port", Config{Port: ptr("65535")}, "adb", "adb.example", "65535"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newClient(t, fakeRunner(func(_ context.Context, req executor.Request) (executor.Result, error) {
				if req.Path != tc.path || !slices.Equal(req.Args, []string{"-H", tc.host, "-P", tc.port, "devices", "-l"}) {
					t.Fatalf("unexpected ADB command: %q %q", req.Path, req.Args)
				}
				if !slices.Contains(req.Env, "DROIDCTL_TEST_ENV=preserved") {
					t.Fatal("unrelated environment entry was lost")
				}
				for _, entry := range req.Env {
					key, _, _ := strings.Cut(entry, "=")
					switch key {
					case "ADB_SERVER_SOCKET", "ANDROID_SERIAL", "ANDROID_ADB_SERVER_ADDRESS", "ANDROID_ADB_SERVER_PORT":
						t.Fatalf("ADB passed inherited key %s", key)
					}
				}
				return executor.Result{Stdout: []byte("List of devices attached\n")}, nil
			}), tc.config)
			if _, err := client.ListDevices(t.Context()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestADBInvalidConfiguration(t *testing.T) {
	clearADBEnv(t)
	runner := fakeRunner(func(context.Context, executor.Request) (executor.Result, error) {
		t.Fatal("runner called with invalid configuration")
		return executor.Result{}, nil
	})
	for _, config := range []Config{
		{Path: ptr("")}, {Path: ptr("adb\x00")},
		{Host: ptr("")}, {Host: ptr("server:5037")}, {Host: ptr("bad host")}, {Host: ptr("tcp://server")},
		{Port: ptr("")}, {Port: ptr("0")}, {Port: ptr("-1")}, {Port: ptr("65536")}, {Port: ptr("0x13ad")},
	} {
		if _, err := New(runner, config); err == nil {
			t.Error("New accepted invalid configuration")
		}
	}
	t.Setenv("ANDROID_ADB_SERVER_PORT", "bad")
	if _, err := New(runner, Config{}); err == nil {
		t.Error("New accepted invalid inherited port")
	}
	newClient(t, runner, Config{Port: ptr("5037")})
}

func TestListDevicesRetainsStderr(t *testing.T) {
	clearADBEnv(t)
	const stderr = "error: cannot connect to daemon\n"
	cause := errors.New("exit status 1")
	client := newClient(t, fakeRunner(func(context.Context, executor.Request) (executor.Result, error) {
		return executor.Result{Stderr: []byte(stderr)}, cause
	}), Config{})
	_, err := client.ListDevices(t.Context())
	var listErr *ListError
	if !errors.Is(err, cause) || !errors.As(err, &listErr) {
		t.Fatalf("ListDevices error = %v, want ListError wrapping %v", err, cause)
	}
	if listErr.Stderr != stderr || strings.Contains(err.Error(), strings.TrimSpace(stderr)) {
		t.Fatal("ListDevices must preserve stderr separately from the error message")
	}
}
