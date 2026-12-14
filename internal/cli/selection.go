// Package cli holds droidctl's command-line contracts.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/gkzz/droidctl/internal/adb"
	"github.com/gkzz/droidctl/internal/device"
)

type deviceDiscovery interface {
	ListDevices(context.Context) ([]adb.Device, error)
}

// SelectionOptions holds parsed flags for a device-scoped command.
// A nil flag value means that the caller omitted the flag.
type SelectionOptions struct {
	Target           device.SelectionOptions
	ADBHost, ADBPort *string
	Output           *string
}

func (opts SelectionOptions) outputFormat() string {
	if opts.Output == nil {
		return "text"
	}
	return *opts.Output
}

// ValidateSelectionOptions checks parsed flags before the caller starts ADB.
// It renders argument errors and returns their exit status, or zero on success.
func ValidateSelectionOptions(opts SelectionOptions, stdout, stderr io.Writer) int {
	format := opts.outputFormat()
	if format != "text" && format != "json" {
		_, _ = fmt.Fprintf(stderr, "invalid --output %q. Use text or json\n", format)
		return exitArguments
	}
	if opts.ADBHost != nil || opts.ADBPort != nil {
		invalid := failure{
			exit:    exitArguments,
			Code:    string(device.InvalidArguments),
			Message: "--adb-host and --adb-port are only supported by device list",
		}
		return invalid.write(format, stdout, stderr)
	}
	if err := opts.Target.Validate(); err != nil {
		return selectionFailure(err).write(format, stdout, stderr)
	}
	return 0
}

// SelectDevice validates flags and selects a row from discovery. Device-scoped
// commands must validate options before starting the managed server and use its
// discovery results. A selected row identifies a candidate for transport checks
// and leaves output to the command's result renderer.
func SelectDevice(ctx context.Context, discovery deviceDiscovery, opts SelectionOptions, stdout, stderr io.Writer) (*adb.Device, int) {
	if code := ValidateSelectionOptions(opts, stdout, stderr); code != 0 {
		return nil, code
	}
	selected, failure := discoverSelection(ctx, discovery, opts.Target)
	if failure != nil {
		return nil, failure.write(opts.outputFormat(), stdout, stderr)
	}
	return selected, 0
}

func discoverSelection(ctx context.Context, discovery deviceDiscovery, target device.SelectionOptions) (*adb.Device, *failure) {
	rows, problem := discover(ctx, discovery)
	if problem != nil {
		return nil, problem
	}
	selected, err := device.Select(rows, target)
	if failure := interruption(ctx); failure != nil {
		return nil, failure
	}
	if err != nil {
		return nil, selectionFailure(err)
	}
	return selected, nil
}

func selectionFailure(err error) *failure {
	var selectionErr *device.SelectionError
	if errors.As(err, &selectionErr) {
		return &failure{
			exit:    exitArguments,
			Code:    string(selectionErr.Kind),
			Message: selectionErr.Error(),
			Serials: selectionErr.Serials,
		}
	}
	return &failure{exit: exitExecution, Code: "io_failed", Message: err.Error()}
}

func interruption(ctx context.Context) *failure {
	switch ctx.Err() {
	case context.DeadlineExceeded:
		return &failure{exit: exitTimeout, Code: "timeout", Message: "command deadline exceeded"}
	case context.Canceled:
		return &failure{exit: exitCancelled, Code: "cancelled", Message: "command cancelled"}
	default:
		return nil
	}
}

func discover(ctx context.Context, discovery deviceDiscovery) ([]adb.Device, *failure) {
	if failure := interruption(ctx); failure != nil {
		return nil, failure
	}

	rows, err := discovery.ListDevices(ctx)
	if failure := interruption(ctx); failure != nil {
		return nil, failure
	}
	if err != nil {
		message := err.Error()
		var listErr *adb.ListError
		if errors.As(err, &listErr) {
			if diagnostic := strings.TrimSpace(listErr.Stderr); diagnostic != "" {
				message += fmt.Sprintf("; ADB stderr: %q", diagnostic)
			}
		}
		return nil, &failure{exit: exitExecution, Code: "adb_failed", Message: message}
	}
	return rows, nil
}
