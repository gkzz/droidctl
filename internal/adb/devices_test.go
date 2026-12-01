package adb

import (
	"reflect"
	"testing"

	"github.com/gkzz/droidctl/internal/device"
)

func TestParseDevices(t *testing.T) {
	const header = "List of devices attached"
	for _, tc := range []struct {
		name, input string
		want        []device.Device
	}{
		{"empty", header + "\n\n", []device.Device{}},
		{"no serial", header + "\n(no serial number)     offline usb:1-2 transport_id:9\n",
			[]device.Device{{State: "offline", TransportID: 9}}},
		{"mixed", header + "\r\na\tdevice product:test model:test transport_id:12\r\nb offline\r\nc unauthorized transport_id:2\r\nd no permissions (missing udev rules) transport_id:9\r\ne recovery\r\n",
			[]device.Device{{Serial: "a", State: "device", TransportID: 12}, {Serial: "b", State: "offline"}, {Serial: "c", State: "unauthorized", TransportID: 2}, {Serial: "d", State: "no permissions", TransportID: 9}, {Serial: "e", State: "recovery"}}},
		{"bad header", "noise\na device", nil},
		{"bad row", header + "\na device\nb", nil},
		{"bad ID", header + "\na device transport_id:-1", nil},
		{"duplicate ID attribute", header + "\na device transport_id:1 transport_id:2", nil},
		{"overflow ID", header + "\na device transport_id:18446744073709551616", nil},
		{"invalid encoding", header + "\na dev\xffice", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseDevices([]byte(tc.input))
			if !reflect.DeepEqual(got, tc.want) || (err == nil) != (tc.want != nil) {
				t.Fatalf("parseDevices = %+v, %v", got, err)
			}
		})
	}
}
