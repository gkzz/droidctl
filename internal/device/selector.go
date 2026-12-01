package device

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

type Device struct {
	Serial      string `json:"serial"`
	State       string `json:"state"`
	TransportID uint64 `json:"transport_id,omitempty"`
}

// Select operates on one discovery snapshot. TransportID is scoped to its server.
func Select(devices []Device, serial string, requireSerial bool) (Device, error) {
	if requireSerial && serial == "" {
		return Device{}, errors.New("explicit serial required")
	}
	var matches []Device
	for _, d := range devices {
		if serial == "" || d.Serial == serial {
			matches = append(matches, d)
		}
	}
	switch len(matches) {
	case 0:
		if serial != "" {
			return Device{}, fmt.Errorf("unknown serial %q", serial)
		}
		return Device{}, errors.New("no devices")
	case 1:
		d := matches[0]
		if d.Serial == "" {
			return Device{}, errors.New("device has no serial")
		}
		if d.State != "device" {
			return Device{}, fmt.Errorf("device %q is %q", d.Serial, d.State)
		}
		return d, nil
	default:
		serials := make([]string, 0, len(matches))
		for _, d := range matches {
			serials = append(serials, d.Serial)
		}
		sort.Strings(serials)
		return Device{}, fmt.Errorf("ambiguous devices: %s", strings.Join(serials, ", "))
	}
}
