package device

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/gkzz/droidctl/internal/adb"
)

func TestSelect(t *testing.T) {
	idA := uint64(1)
	idB := ^uint64(0)
	online := adb.Device{Serial: "serial-a", State: "device", TransportID: &idA}
	duplicate := adb.Device{Serial: online.Serial, State: "offline", TransportID: &idB}
	unicodeDevice := adb.Device{Serial: "端末-é", State: "device", TransportID: &idB}
	offline := adb.Device{Serial: "serial-z", State: "offline"}
	noID := adb.Device{Serial: "serial-b", State: "device"}
	missing := adb.Device{Serial: "(no serial number)", State: "device", TransportID: &idB}
	emptySerial := adb.Device{State: "device"}
	explicit := func(serial string) SelectionOptions {
		return SelectionOptions{Serial: &serial}
	}

	for _, tc := range []struct {
		name    string
		devices []adb.Device
		opts    SelectionOptions
		want    *adb.Device
		wantErr *SelectionError
	}{
		{name: "implicit", devices: []adb.Device{online}, want: &online},
		{name: "explicit", devices: []adb.Device{online}, opts: explicit(online.Serial), want: &online},
		{name: "explicit UTF-8 among multiple", devices: []adb.Device{offline, unicodeDevice, missing}, opts: explicit(unicodeDevice.Serial), want: &unicodeDevice},
		{name: "no transport ID", devices: []adb.Device{noID}, want: &noID},
		{name: "no devices", wantErr: &SelectionError{Kind: NoDevices}},
		{name: "explicit serial on empty list", opts: explicit(online.Serial), wantErr: &SelectionError{Kind: UnknownSerial, Serial: online.Serial}},
		{name: "absent serial", devices: []adb.Device{online}, opts: explicit("absent"), wantErr: &SelectionError{Kind: UnknownSerial, Serial: "absent"}},
		{name: "prefix", devices: []adb.Device{online}, opts: explicit("serial"), wantErr: &SelectionError{Kind: UnknownSerial, Serial: "serial"}},
		{name: "case", devices: []adb.Device{online}, opts: explicit("Serial-a"), wantErr: &SelectionError{Kind: UnknownSerial, Serial: "Serial-a"}},
		{name: "whitespace", devices: []adb.Device{online}, opts: explicit("serial-a "), wantErr: &SelectionError{Kind: UnknownSerial, Serial: "serial-a "}},
		{name: "normalization", devices: []adb.Device{unicodeDevice}, opts: explicit("端末-e\u0301"), wantErr: &SelectionError{Kind: UnknownSerial, Serial: "端末-e\u0301"}},
		{name: "implicit mixed states", devices: []adb.Device{offline, online}, wantErr: &SelectionError{Kind: AmbiguousDevice, Serials: []string{online.Serial, offline.Serial}}},
		{name: "implicit duplicate and missing serial", devices: []adb.Device{duplicate, online, missing}, wantErr: &SelectionError{Kind: AmbiguousDevice, Serials: []string{missing.Serial, online.Serial, online.Serial}}},
		{name: "explicit duplicate in mixed states", devices: []adb.Device{duplicate, offline, online}, opts: explicit(online.Serial), wantErr: &SelectionError{Kind: AmbiguousDevice, Serial: online.Serial, Serials: []string{online.Serial, online.Serial}}},
		{name: "implicit missing serial", devices: []adb.Device{missing}, wantErr: &SelectionError{Kind: UnusableDevice, Serial: missing.Serial, State: missing.State, MissingSerial: true}},
		{name: "implicit empty serial", devices: []adb.Device{emptySerial}, wantErr: &SelectionError{Kind: UnusableDevice, State: emptySerial.State, MissingSerial: true}},
		{name: "explicit placeholder", devices: []adb.Device{missing}, opts: explicit(missing.Serial), wantErr: &SelectionError{Kind: InvalidArguments, Serial: missing.Serial, MissingSerial: true}},
		{name: "explicit empty serial", devices: []adb.Device{online}, opts: explicit(""), wantErr: &SelectionError{Kind: InvalidArguments}},
		{name: "required serial on empty list", opts: SelectionOptions{RequireSerial: true}, wantErr: &SelectionError{Kind: InvalidArguments}},
		{name: "required serial with candidate", devices: []adb.Device{online}, opts: SelectionOptions{RequireSerial: true}, wantErr: &SelectionError{Kind: InvalidArguments}},
		{name: "required serial provided", devices: []adb.Device{online}, opts: SelectionOptions{Serial: &online.Serial, RequireSerial: true}, want: &online},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.devices)
			got, err := Select(tc.devices, tc.opts)
			if tc.wantErr == nil {
				if err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("Select = %#v, %v, want %#v, nil", got, err, tc.want)
				}
			} else {
				checkSelectionError(t, got, err, tc.wantErr)
				if tc.wantErr.Kind == AmbiguousDevice {
					reversed := slices.Clone(tc.devices)
					slices.Reverse(reversed)
					got, err := Select(reversed, tc.opts)
					checkSelectionError(t, got, err, tc.wantErr)
				}
			}
			if !reflect.DeepEqual(tc.devices, before) || idA != 1 || idB != ^uint64(0) {
				t.Fatalf("Select changed the input: %#v", tc.devices)
			}
		})
	}
}

func TestSelectUnusableStates(t *testing.T) {
	for _, state := range []adb.State{"offline", "unauthorized", "recovery", "no permissions", "future-state"} {
		t.Run(string(state), func(t *testing.T) {
			row := adb.Device{Serial: "serial-a", State: state}
			want := &SelectionError{Kind: UnusableDevice, Serial: row.Serial, State: state}
			for _, opts := range []SelectionOptions{{}, {Serial: &row.Serial}} {
				got, err := Select([]adb.Device{row}, opts)
				checkSelectionError(t, got, err, want)
			}
		})
	}
}

func TestSelectCopiesTransportID(t *testing.T) {
	id := uint64(42)
	devices := []adb.Device{{Serial: "serial-a", State: "device", TransportID: &id}}
	selected, err := Select(devices, SelectionOptions{})
	if err != nil || selected == nil || selected.TransportID == nil {
		t.Fatalf("Select = %#v, %v, want device with transport ID", selected, err)
	}
	*selected.TransportID = 7
	if id != 42 {
		t.Fatalf("input transport ID = %d after changing selection, want 42", id)
	}
}

func checkSelectionError(t *testing.T, selected *adb.Device, err error, want *SelectionError) {
	t.Helper()
	var got *SelectionError
	if selected != nil || !errors.As(err, &got) || !reflect.DeepEqual(got, want) {
		t.Fatalf("Select = %#v, error %#v, want nil, %#v", selected, err, want)
	}
}

func TestSelectionErrorMessage(t *testing.T) {
	for _, tt := range []struct {
		name string
		rows []adb.Device
		opts SelectionOptions
		want string
	}{
		{name: "empty serial", opts: SelectionOptions{Serial: new("")}, want: "a non-empty device serial is required"},
		{name: "required serial", opts: SelectionOptions{RequireSerial: true}, want: "a non-empty device serial is required"},
		{name: "placeholder", opts: SelectionOptions{Serial: new(adb.MissingSerial)}, want: `"(no serial number)" is a display placeholder and cannot select a device`},
		{name: "no devices", want: "no devices found"},
		{name: "unknown serial", opts: SelectionOptions{Serial: new("one")}, want: `no device matches serial "one"`},
		{
			name: "explicit ambiguity",
			rows: []adb.Device{{Serial: "one", State: "device"}, {Serial: "one", State: "offline"}},
			opts: SelectionOptions{Serial: new("one")},
			want: `serial "one" matches multiple devices`,
		},
		{
			name: "implicit ambiguity",
			rows: []adb.Device{{Serial: "one", State: "device"}, {Serial: "two", State: "device"}},
			want: "multiple devices found. Specify --serial",
		},
		{name: "offline", rows: []adb.Device{{Serial: "one", State: "offline"}}, want: `device "one" is in unusable state "offline"`},
		{name: "unauthorized", rows: []adb.Device{{Serial: "one", State: "unauthorized"}}, want: `device "one" is in unusable state "unauthorized"`},
		{name: "missing serial", rows: []adb.Device{{State: "unauthorized"}}, want: `device in state "unauthorized" has no serial`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Select(tt.rows, tt.opts)
			var selectionErr *SelectionError
			if !errors.As(err, &selectionErr) || selectionErr.Error() != tt.want {
				t.Errorf("Select error = %v, want SelectionError with message %q", err, tt.want)
			}
		})
	}
}
