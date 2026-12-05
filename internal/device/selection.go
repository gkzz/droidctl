package device

import (
	"fmt"
	"slices"

	"github.com/gkzz/droidctl/internal/adb"
)

// SelectionOptions controls matching against a successful discovery result.
type SelectionOptions struct {
	Serial        *string // Nil allows implicit selection unless RequireSerial is set.
	RequireSerial bool
}

type ErrorKind string

const (
	InvalidArguments ErrorKind = "invalid_arguments"
	NoDevices        ErrorKind = "no_devices"
	UnknownSerial    ErrorKind = "unknown_serial"
	AmbiguousDevice  ErrorKind = "ambiguous_device"
	UnusableDevice   ErrorKind = "unusable_device"
)

// SelectionError describes a failure to select a usable device.
type SelectionError struct {
	Kind          ErrorKind
	Serial        string
	State         adb.State
	MissingSerial bool
	Serials       []string
}

func (e *SelectionError) Error() string {
	switch e.Kind {
	case InvalidArguments:
		if e.MissingSerial {
			return fmt.Sprintf("%q is a display placeholder and cannot select a device", e.Serial)
		}
		return "a non-empty device serial is required"
	case NoDevices:
		return "no devices found"
	case UnknownSerial:
		return fmt.Sprintf("no device matches serial %q", e.Serial)
	case AmbiguousDevice:
		if e.Serial != "" {
			return fmt.Sprintf("serial %q matches multiple devices", e.Serial)
		}
		return "multiple devices found. Specify --serial"
	case UnusableDevice:
		if e.MissingSerial {
			return fmt.Sprintf("device in state %q has no serial", e.State)
		}
		return fmt.Sprintf("device %q is in unusable state %q", e.Serial, e.State)
	default:
		return string(e.Kind)
	}
}

// Validate checks the serial option before discovery starts.
func (opts SelectionOptions) Validate() error {
	if opts.Serial == nil {
		if opts.RequireSerial {
			return &SelectionError{Kind: InvalidArguments}
		}
		return nil
	}
	serial := *opts.Serial
	if serial == "" || serial == adb.MissingSerial {
		return &SelectionError{Kind: InvalidArguments, Serial: serial, MissingSerial: serial == adb.MissingSerial}
	}
	return nil
}

// Select identifies one usable row. The result contains no proof of server or transport identity.
func Select(devices []adb.Device, opts SelectionOptions) (*adb.Device, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}

	var serial string
	candidates := devices
	if opts.Serial != nil {
		serial = *opts.Serial
		candidates = nil
		for _, device := range devices {
			if device.Serial == serial {
				candidates = append(candidates, device)
			}
		}
		if len(candidates) == 0 {
			return nil, &SelectionError{Kind: UnknownSerial, Serial: serial}
		}
	}

	switch len(candidates) {
	case 0:
		return nil, &SelectionError{Kind: NoDevices}
	case 1:
		selected := candidates[0]
		missingSerial := selected.Serial == "" || selected.Serial == adb.MissingSerial
		if missingSerial || selected.State != "device" {
			return nil, &SelectionError{Kind: UnusableDevice, Serial: selected.Serial, State: selected.State, MissingSerial: missingSerial}
		}
		if selected.TransportID != nil {
			id := *selected.TransportID
			selected.TransportID = &id
		}
		return &selected, nil
	default:
		serials := make([]string, len(candidates))
		for i, device := range candidates {
			serials[i] = device.Serial
		}
		slices.Sort(serials)
		return nil, &SelectionError{Kind: AmbiguousDevice, Serial: serial, Serials: serials}
	}
}
