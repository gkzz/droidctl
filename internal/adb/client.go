package adb

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/gkzz/droidctl/internal/device"
	"github.com/gkzz/droidctl/internal/executor"
)

type Runner func(context.Context, executor.Request) (executor.Result, error)

type Client struct {
	Run              Runner
	Path, Host, Port string
}

func (c Client) List(ctx context.Context) ([]device.Device, string, error) {
	host := endpointValue(c.Host, "ANDROID_ADB_SERVER_ADDRESS", "localhost")
	port := endpointValue(c.Port, "ANDROID_ADB_SERVER_PORT", "5037")
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return nil, "", fmt.Errorf("invalid ADB port %q", port)
	}
	if strings.ContainsFunc(host, invalidHostRune) || strings.HasPrefix(host, "-") {
		return nil, "", fmt.Errorf("invalid ADB host %q (use a DNS name or IPv4 address)", host)
	}
	path := c.Path
	if path == "" {
		path = "adb"
	}
	path, err = exec.LookPath(path)
	if err != nil {
		return nil, "", err
	}
	env := []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "ANDROID_SERIAL", "ANDROID_ADB_SERVER_ADDRESS", "ANDROID_ADB_SERVER_PORT", "ADB_SERVER_SOCKET":
		default:
			env = append(env, entry)
		}
	}
	result, err := c.Run(ctx, executor.Request{
		Path: path, Env: env, Limit: 1 << 20,
		Args: []string{"-H", host, "-P", strconv.FormatUint(number, 10), "devices", "-l"},
	})
	if err != nil {
		return nil, string(result.Stderr), fmt.Errorf("adb devices (exit %d): %w", result.ExitCode, err)
	}
	devices, err := parseDevices(result.Stdout)
	return devices, string(result.Stderr), err
}

func invalidHostRune(r rune) bool {
	return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-')
}

func endpointValue(option, env, fallback string) string {
	if option != "" {
		return option
	}
	if value := os.Getenv(env); value != "" {
		return value
	}
	return fallback
}
