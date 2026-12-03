package adb

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MissingSerial is the display value ADB uses for a device without a serial.
const MissingSerial = "(no serial number)"

func parseDevices(stdout string) ([]Device, error) {
	header, rows, hasNewline := strings.Cut(stdout, "\n")
	if hasNewline {
		header = strings.TrimSuffix(header, "\r")
	}
	if header != "List of devices attached" {
		return nil, errors.New("adb devices -l: missing device list header")
	}
	devices := []Device{}
	transportIDs := make(map[uint64]struct{})
	lineNumber := 1
	for row := range strings.Lines(rows) {
		lineNumber++
		if content, hasNewline := strings.CutSuffix(row, "\n"); hasNewline {
			row = strings.TrimSuffix(content, "\r")
		}
		if !utf8.ValidString(row) {
			return nil, fmt.Errorf("adb devices -l: line %d: invalid UTF-8", lineNumber)
		}
		for _, ch := range row {
			if ch != '\t' && unicode.IsControl(ch) {
				return nil, fmt.Errorf("adb devices -l: line %d: invalid control character", lineNumber)
			}
			if ch > unicode.MaxASCII && unicode.IsSpace(ch) {
				return nil, fmt.Errorf("adb devices -l: line %d: invalid whitespace", lineNumber)
			}
		}
		row = strings.Trim(row, " \t")
		if row == "" {
			continue
		}
		device, err := parseDevice(row)
		if err != nil {
			return nil, fmt.Errorf("adb devices -l: line %d: %w", lineNumber, err)
		}
		if device.TransportID != nil {
			id := *device.TransportID
			if _, exists := transportIDs[id]; exists {
				return nil, fmt.Errorf("adb devices -l: line %d: duplicate transport ID %d", lineNumber, id)
			}
			transportIDs[id] = struct{}{}
		}
		devices = append(devices, device)
	}
	return devices, nil
}

func parseDevice(row string) (Device, error) {
	fields := strings.FieldsFunc(row, func(ch rune) bool {
		return ch == ' ' || ch == '\t'
	})
	var device Device
	if len(fields) >= 3 && fields[0] == "(no" && fields[1] == "serial" && fields[2] == "number)" {
		device.Serial = MissingSerial
		fields = fields[3:]
	} else {
		device.Serial = fields[0]
		fields = fields[1:]
	}
	if len(fields) == 0 || strings.Contains(fields[0], ":") {
		return Device{}, errors.New("missing device state")
	}
	device.State = State(fields[0])
	fields = fields[1:]
	if device.State == "no" && len(fields) > 0 && fields[0] == "permissions" {
		device.State = "no permissions"
		fields = fields[1:]
	}
	for _, field := range fields {
		value, ok := strings.CutPrefix(field, "transport_id:")
		if !ok {
			continue
		}
		if device.TransportID != nil {
			return Device{}, errors.New("duplicate transport ID")
		}
		id, err := strconv.ParseUint(value, 10, 64)
		if err != nil || id == 0 {
			return Device{}, errors.New("invalid transport ID")
		}
		device.TransportID = &id
	}
	return device, nil
}
