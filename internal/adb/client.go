package adb

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/gkzz/droidctl/internal/executor"
)

const listOutputLimit = 1 << 20

type Runner interface {
	Run(context.Context, executor.Request) (executor.Result, error)
}

type processRunner struct{}

func (processRunner) Run(ctx context.Context, req executor.Request) (executor.Result, error) {
	return executor.Run(ctx, req)
}

// Config holds explicit options. A nil field lets New use its fallback.
type Config struct {
	Path, Host, Port *string
}

type Client struct {
	runner           Runner
	path, host, port string
	env              []string
}

type State string

type Device struct {
	Serial      string
	State       State
	TransportID *uint64
}

// New resolves configuration from explicit options and the current environment.
// A nil runner uses the process executor.
func New(runner Runner, config Config) (*Client, error) {
	path, err := executablePath(config.Path)
	if err != nil {
		return nil, err
	}
	host, ok := serverHost(option(config.Host, os.Getenv("ANDROID_ADB_SERVER_ADDRESS"), "localhost"))
	if !ok {
		return nil, fmt.Errorf("invalid ADB server host")
	}
	port := option(config.Port, os.Getenv("ANDROID_ADB_SERVER_PORT"), "5037")
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return nil, fmt.Errorf("ADB server port must be a decimal integer from 1 through 65535")
	}
	if runner == nil {
		runner = processRunner{}
	}
	return &Client{runner: runner, path: path, host: host, port: strconv.FormatUint(number, 10), env: adbEnvironment()}, nil
}

func executablePath(explicit *string) (string, error) {
	path := option(explicit, "", "adb")
	if strings.TrimSpace(path) == "" || strings.ContainsRune(path, 0) {
		return "", fmt.Errorf("invalid ADB executable path")
	}
	return path, nil
}

func adbEnvironment() []string {
	env := os.Environ()
	filtered := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "ADB_SERVER_SOCKET", "ANDROID_ADB_SERVER_ADDRESS", "ANDROID_ADB_SERVER_PORT", "ANDROID_SERIAL":
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func option(explicit *string, inherited, fallback string) string {
	if explicit != nil {
		return *explicit
	}
	if inherited != "" {
		return inherited
	}
	return fallback
}

func serverHost(host string) (string, bool) {
	if addr, err := netip.ParseAddr(host); err == nil && addr.Zone() == "" {
		if addr.Is6() {
			return "[" + host + "]", true
		}
		return host, true
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		addr, err := netip.ParseAddr(host[1 : len(host)-1])
		return host, err == nil && addr.Is6() && addr.Zone() == ""
	}

	name := strings.TrimSuffix(host, ".")
	if len(name) > 253 {
		return "", false
	}
	for label := range strings.SplitSeq(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}
		for _, r := range label {
			if r != '-' && (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
				return "", false
			}
		}
	}
	return host, true
}

func (c *Client) ListDevices(ctx context.Context) ([]Device, error) {
	result, err := c.runner.Run(ctx, executor.Request{
		Path: c.path, Args: []string{"-H", c.host, "-P", c.port, "devices", "-l"},
		Env: c.env, Limit: listOutputLimit,
	})
	if err != nil {
		return nil, &ListError{Stderr: string(result.Stderr), cause: err}
	}
	return parseDevices(string(result.Stdout))
}

// ListError reports a failed ADB device list command.
type ListError struct {
	Stderr string
	cause  error
}

func (e *ListError) Error() string { return "adb devices -l: " + e.cause.Error() }

func (e *ListError) Unwrap() error { return e.cause }
