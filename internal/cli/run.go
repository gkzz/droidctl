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

	"github.com/gkzz/droidctl/internal/adb"
)

const usage = `Usage: droidctl device list [options]

List devices in ADB order, including offline devices.
  --adb-path PATH    ADB executable (default adb)
  --adb-host HOST    ADB server address
  --adb-port PORT    ADB server port
  --timeout DURATION Command deadline (default 30s)
  --output FORMAT    text (default) or json
  --verbose          Print progress to stderr
`

// Run executes one command. A nil runner uses the installed ADB executable.
func Run(ctx context.Context, args []string, runner adb.Runner, stdout, stderr io.Writer) (code int) {
	var config adb.Config
	flags := flag.NewFlagSet("droidctl", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Func("adb-path", "", func(value string) error { config.Path = &value; return nil })
	flags.Func("adb-host", "", func(value string) error { config.Host = &value; return nil })
	flags.Func("adb-port", "", func(value string) error { config.Port = &value; return nil })
	timeout := flags.Duration("timeout", 30*time.Second, "")
	verbose := flags.Bool("verbose", false, "")
	format := flags.String("output", "text", "")
	err := flags.Parse(args)
	if err == nil {
		rest := flags.Args()
		if len(rest) < 2 || rest[0] != "device" || rest[1] != "list" {
			err = errors.New("expected device list. Run droidctl --help for usage")
		} else {
			err = flags.Parse(rest[2:])
			if err == nil && flags.NArg() != 0 {
				err = errors.New("device list takes no positional arguments")
			}
		}
	}
	if len(args) == 0 || errors.Is(err, flag.ErrHelp) {
		_, err := io.WriteString(stdout, usage)
		return writeStatus(err, stderr)
	}
	if err != nil {
		// Parsing may have stopped before the requested error format.
		*format = requestedFormat(flags, args)
	}
	if *format != "text" && *format != "json" {
		_, _ = fmt.Fprintln(stderr, "invalid --output. Use text or json")
		return exitArguments
	}
	invalid := func(err error) int {
		return (&failure{exit: exitArguments, Code: "invalid_arguments", Message: err.Error()}).write(*format, stdout, stderr)
	}
	if err != nil {
		return invalid(err)
	}
	if *timeout <= 0 {
		return invalid(errors.New("--timeout must be positive"))
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	// Check after response I/O and before cleanup cancels the command.
	// A response may already be on stdout, so only adjust the exit code.
	defer func() {
		if problem := interruption(ctx); problem != nil {
			code = problem.exit
		}
	}()
	client, err := adb.New(runner, config)
	if err != nil {
		return invalid(err)
	}
	if *verbose {
		_, _ = fmt.Fprintln(stderr, "Listing devices with ADB")
	}
	rows, problem := discover(ctx, client)
	if problem != nil {
		return problem.write(*format, stdout, stderr)
	}
	return writeStatus(writeDevices(stdout, *format, rows), stderr)
}

func requestedFormat(flags *flag.FlagSet, args []string) string {
	format := "text"
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		option, ok := strings.CutPrefix(arg, "-")
		if !ok {
			continue
		}
		name, value, inline := strings.Cut(strings.TrimPrefix(option, "-"), "=")
		f := flags.Lookup(name)
		if f == nil {
			continue
		}
		if !inline {
			// Match flag.Parse: boolean flags never consume the next argument.
			if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
				continue
			}
			i++
			if i < len(args) {
				value = args[i]
			}
		}
		if name == "output" {
			format = value
		}
	}
	return format
}

func writeStatus(err error, stderr io.Writer) int {
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "write response: %v\n", err)
		return exitExecution
	}
	return 0
}

func writeDevices(w io.Writer, format string, rows []adb.Device) error {
	if format == "text" {
		for _, row := range rows {
			if _, err := fmt.Fprintf(w, "%s\t%s\n", row.Serial, row.State); err != nil {
				return err
			}
		}
		return nil
	}
	type deviceRow struct {
		Serial string    `json:"serial"`
		State  adb.State `json:"state"`
	}
	devices := make([]deviceRow, len(rows))
	for i, row := range rows {
		devices[i] = deviceRow{row.Serial, row.State}
	}
	return json.NewEncoder(w).Encode(struct {
		SchemaVersion int         `json:"schema_version"`
		Status        string      `json:"status"`
		Devices       []deviceRow `json:"devices"`
	}{1, "success", devices})
}
