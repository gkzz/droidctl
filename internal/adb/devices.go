package adb

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gkzz/droidctl/internal/device"
)

func parseDevices(output []byte) ([]device.Device, error) {
	if !utf8.Valid(output) {
		return nil, fmt.Errorf("invalid UTF-8 in adb device list")
	}
	header, body, _ := strings.Cut(string(output), "\n")
	if strings.TrimRight(header, "\r") != "List of devices attached" {
		return nil, fmt.Errorf("missing adb device list header")
	}
	devices := make([]device.Device, 0)
	for i, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		d, err := parseRow(line)
		if err != nil {
			return nil, fmt.Errorf("adb device list line %d: %w", i+2, err)
		}
		devices = append(devices, d)
	}
	return devices, nil
}

func parseRow(line string) (device.Device, error) {
	fields := strings.Fields(line)
	if len(fields) < 2 || strings.ContainsFunc(fields[0], unicode.IsControl) || strings.ContainsFunc(fields[1], unicode.IsControl) {
		return device.Device{}, fmt.Errorf("invalid device row")
	}
	d := device.Device{Serial: fields[0], State: fields[1]}
	tail := fields[2:]
	if len(tail) > 0 && d.State == "no" && tail[0] == "permissions" {
		// ADB appends a free-form permissions explanation. Read a trailing transport ID.
		d.State = "no permissions"
		tail = tail[len(tail)-1:]
	}
	for _, field := range tail {
		key, value, found := strings.Cut(field, ":")
		if key == "transport_id" {
			id, err := strconv.ParseUint(value, 10, 64)
			if err != nil || id == 0 || d.TransportID != 0 {
				return device.Device{}, fmt.Errorf("invalid transport ID")
			}
			d.TransportID = id
		} else if d.State != "no permissions" && (!found || key == "") {
			return device.Device{}, fmt.Errorf("invalid device attribute")
		}
	}
	return d, nil
}
