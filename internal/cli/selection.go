// Package cli holds droidctl's command-line contracts.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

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

// SelectDevice validates flags and selects a row from discovery. Device-scoped
// commands must supply managed discovery. A successful result grants no
// transport guarantees and leaves output to the command's result renderer.
func SelectDevice(ctx context.Context, discovery deviceDiscovery, opts SelectionOptions, stdout, stderr io.Writer) (*adb.Device, int) {
	format := "text"
	if opts.Output != nil {
		format = *opts.Output
	}
	if format != "text" && format != "json" {
		_, _ = fmt.Fprintf(stderr, "invalid --output %q. Use text or json\n", format)
		return nil, exitArguments
	}

	selected, failure := discoverSelection(ctx, discovery, opts)
	if failure != nil {
		return nil, failure.write(format, stdout, stderr)
	}
	return selected, 0
}

func discoverSelection(ctx context.Context, discovery deviceDiscovery, opts SelectionOptions) (*adb.Device, *failure) {
	if opts.ADBHost != nil || opts.ADBPort != nil {
		return nil, &failure{
			exit:    exitArguments,
			Code:    string(device.InvalidArguments),
			Message: "--adb-host and --adb-port are only supported by device list",
		}
	}
	if err := opts.Target.Validate(); err != nil {
		return nil, selectionFailure(err)
	}
	if failure := interruption(ctx); failure != nil {
		return nil, failure
	}

	rows, err := discovery.ListDevices(ctx)
	if failure := interruption(ctx); failure != nil {
		return nil, failure
	}
	if err != nil {
		return nil, &failure{exit: exitExecution, Code: "adb_failed", Message: err.Error()}
	}
	selected, err := device.Select(rows, opts.Target)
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
