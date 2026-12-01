package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/gkzz/droidctl/internal/device"
)

const usage = `Usage: droidctl [--adb-path PATH] [--adb-host HOST] [--adb-port PORT] <command>

Commands:
  version
  device list [--output text|json] [--timeout DURATION]
`

type ADBConfig struct {
	Path, Host, Port string
}

type ListFunc func(context.Context, ADBConfig) ([]device.Device, string, error)

type response struct {
	SchemaVersion int              `json:"schema_version"`
	Status        string           `json:"status"`
	Devices       *[]device.Device `json:"devices,omitempty"`
	Error         *commandError    `json:"error,omitempty"`
}

type commandError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func Run(ctx context.Context, args []string, stdout, stderr io.Writer, list ListFunc) int {
	root := flag.NewFlagSet("droidctl", flag.ContinueOnError)
	root.SetOutput(io.Discard)
	var config ADBConfig
	root.StringVar(&config.Path, "adb-path", "", "")
	root.StringVar(&config.Host, "adb-host", "", "")
	root.StringVar(&config.Port, "adb-port", "", "")
	if err := root.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return writeText(stdout, stderr, usage)
		}
		return fail(stdout, stderr, false, 2, "invalid_arguments", err)
	}
	emptyOption := ""
	root.Visit(func(f *flag.Flag) {
		if f.Value.String() == "" {
			emptyOption = f.Name
		}
	})
	if emptyOption != "" {
		return fail(stdout, stderr, false, 2, "invalid_arguments", fmt.Errorf("--%s requires a value", emptyOption))
	}
	args = root.Args()
	switch {
	case len(args) == 0:
		return writeText(stdout, stderr, usage)
	case len(args) == 1 && args[0] == "version":
		return writeText(stdout, stderr, "droidctl dev (ADB discovery spike)\n")
	case len(args) >= 2 && args[0] == "device" && args[1] == "list":
		return runList(ctx, args[2:], stdout, stderr, list, config)
	default:
		return fail(stdout, stderr, false, 2, "invalid_arguments", errors.New("unknown command"))
	}
}

func runList(ctx context.Context, args []string, stdout, stderr io.Writer, list ListFunc, config ADBConfig) int {
	flags := flag.NewFlagSet("device list", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	format := flags.String("output", "text", "")
	timeout := flags.Duration("timeout", 30*time.Second, "")
	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		return writeText(stdout, stderr, "Usage: droidctl device list [--output text|json] [--timeout DURATION]\n")
	}
	if *format != "text" && *format != "json" {
		return fail(stdout, stderr, false, 2, "invalid_arguments", fmt.Errorf("invalid output format %q", *format))
	}
	asJSON := *format == "json"
	if err == nil && (flags.NArg() != 0 || *timeout <= 0) {
		err = errors.New("device list requires a positive timeout and accepts no positional arguments")
	}
	if err != nil {
		return fail(stdout, stderr, asJSON, 2, "invalid_arguments", err)
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	devices, warning, err := list(ctx, config)
	if warning != "" {
		_, _ = fmt.Fprintln(stderr, strings.TrimSuffix(warning, "\n"))
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return fail(stdout, stderr, asJSON, 124, "timeout", context.DeadlineExceeded)
	case errors.Is(ctx.Err(), context.Canceled), errors.Is(err, context.Canceled):
		return fail(stdout, stderr, asJSON, 130, "cancelled", context.Canceled)
	case err != nil:
		return fail(stdout, stderr, asJSON, 3, "adb_failed", err)
	}
	if asJSON {
		if devices == nil {
			devices = []device.Device{}
		}
		return writeJSON(stdout, stderr, response{SchemaVersion: 1, Status: "success", Devices: &devices}, 0)
	}
	if code := writeText(stdout, stderr, "SERIAL\tSTATE\n"); code != 0 {
		return code
	}
	for _, d := range devices {
		if code := writeText(stdout, stderr, fmt.Sprintf("%s\t%s\n", d.Serial, d.State)); code != 0 {
			return code
		}
	}
	return 0
}

func fail(stdout, stderr io.Writer, asJSON bool, status int, code string, err error) int {
	if asJSON {
		return writeJSON(stdout, stderr, response{
			SchemaVersion: 1, Status: "error", Error: &commandError{code, err.Error()},
		}, status)
	}
	_, _ = fmt.Fprintln(stderr, err)
	return status
}

func writeJSON(stdout, stderr io.Writer, value response, status int) int {
	if err := json.NewEncoder(stdout).Encode(value); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		if status == 124 || status == 130 {
			return status
		}
		return 3
	}
	return status
}

func writeText(stdout, stderr io.Writer, value string) int {
	if _, err := io.WriteString(stdout, value); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 3
	}
	return 0
}
