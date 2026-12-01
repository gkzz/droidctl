package device

import "testing"

func TestSelect(t *testing.T) {
	ready := Device{Serial: "a", State: "device", TransportID: 1}
	reconnected := Device{Serial: "a", State: "device", TransportID: 8}
	offline := Device{Serial: "b", State: "offline", TransportID: 2}
	unauthorized := Device{Serial: "c", State: "unauthorized"}
	for _, tc := range []struct {
		name          string
		devices       []Device
		serial        string
		requireSerial bool
		want          Device
	}{
		{"none", nil, "", false, Device{}},
		{"ready", []Device{ready}, "", false, ready},
		{"no serial", []Device{{State: "device", TransportID: 9}}, "", false, Device{}},
		{"offline", []Device{offline}, "", false, Device{}},
		{"unauthorized", []Device{unauthorized}, "c", false, Device{}},
		{"mixed", []Device{ready, offline}, "", false, Device{}},
		{"explicit", []Device{ready, offline}, "a", true, ready},
		{"unknown", []Device{ready, offline}, "A", false, Device{}},
		{"required", []Device{ready}, "", true, Device{}},
		{"duplicate serial", []Device{ready, reconnected}, "a", true, Device{}},
		{"fresh snapshot", []Device{reconnected}, "a", true, reconnected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Select(tc.devices, tc.serial, tc.requireSerial)
			if got != tc.want || (err == nil) != (tc.want != (Device{})) {
				t.Fatalf("Select = %+v, %v, want %+v", got, err, tc.want)
			}
		})
	}
}
