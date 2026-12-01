package adb

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/gkzz/droidctl/internal/executor"
)

func TestClientEndpoint(t *testing.T) {
	t.Setenv("ANDROID_SERIAL", "wrong")
	t.Setenv("ADB_SERVER_SOCKET", "tcp:wrong:9999")
	t.Setenv("ANDROID_ADB_SERVER_ADDRESS", "env.example")
	t.Setenv("ANDROID_ADB_SERVER_PORT", "1234")
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, host, port, wantHost, wantPort string
	}{
		{"env", "", "", "env.example", "1234"},
		{"host override", "localhost", "", "localhost", "1234"},
		{"port override", "", "5037", "env.example", "5037"},
		{"both override", "localhost", "5037", "localhost", "5037"},
		{"invalid port", "", "65536", "", ""},
		{"invalid host", "wrong\x00.example", "5037", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			fake := func(_ context.Context, req executor.Request) (executor.Result, error) {
				called = true
				want := []string{"-H", tc.wantHost, "-P", tc.wantPort, "devices", "-l"}
				if req.Path != path || !reflect.DeepEqual(req.Args, want) {
					t.Fatalf("request = %q %q, want %q %q", req.Path, req.Args, path, want)
				}
				for _, entry := range req.Env {
					key, _, _ := strings.Cut(entry, "=")
					switch key {
					case "ANDROID_SERIAL", "ANDROID_ADB_SERVER_ADDRESS", "ANDROID_ADB_SERVER_PORT", "ADB_SERVER_SOCKET":
						t.Fatalf("inherited %s", key)
					}
				}
				return executor.Result{Stdout: []byte("List of devices attached\n"), Stderr: []byte("warning")}, nil
			}
			client := Client{Run: fake, Path: path, Host: tc.host, Port: tc.port}
			devices, warning, err := client.List(t.Context())
			if tc.wantHost == "" {
				if err == nil || called {
					t.Fatalf("invalid configuration reached the runner")
				}
				return
			}
			if err != nil || !called || devices == nil || len(devices) != 0 || warning != "warning" {
				t.Fatalf("List = %+v, %q, %v", devices, warning, err)
			}
		})
	}
}

func TestClientKeepsProcessFailure(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	client := Client{Path: path, Host: "localhost", Port: "5037", Run: func(context.Context, executor.Request) (executor.Result, error) {
		return executor.Result{Stdout: []byte("invalid"), Stderr: []byte("detail"), ExitCode: 4}, context.Canceled
	}}
	devices, warning, err := client.List(t.Context())
	if devices != nil || warning != "detail" || !errors.Is(err, context.Canceled) {
		t.Fatalf("List = %+v, %q, %v", devices, warning, err)
	}
}
