package adb

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

func parseDevices(stdout string) ([]Device, error) {
	header, rows, _ := strings.Cut(stdout, "\n")
	if strings.TrimSuffix(header, "\r") != "List of devices attached" {
		return nil, errors.New("adb devices -l: missing device list header")
	}
	devices := []Device{}
	lineNumber := 1
	for row := range strings.SplitSeq(rows, "\n") {
		lineNumber++
		row = strings.TrimSpace(row)
		if row == "" {
			continue
		}
		device, err := parseDevice(row)
		if err != nil {
			return nil, fmt.Errorf("adb devices -l: line %d: %w", lineNumber, err)
		}
		devices = append(devices, device)
	}
	return devices, nil
}

func parseDevice(row string) (Device, error) {
	const missingSerial = "(no serial number)"
	fields := strings.Fields(row)
	var device Device
	if len(fields) >= 3 && fields[0] == "(no" && fields[1] == "serial" && fields[2] == "number)" {
		device.Serial = missingSerial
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
