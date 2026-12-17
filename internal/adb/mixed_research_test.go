package adb_test

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/gkzz/droidctl/internal/adb"
	"github.com/gkzz/droidctl/internal/device"
)

func TestManagedMixedTransports(t *testing.T) {
	if os.Getenv("DROIDCTL_ADB_LOOPBACK") != "mixed" {
		t.Skip("requires an isolated host and mixed loopback mode")
	}
	for _, tc := range []struct {
		name           string
		secondEmulator bool
	}{
		{"emulator-tcp", false}, {"two-emulators", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshots := 0
			adb.ObserveManagedPair(t, tc.secondEmulator, func(rows []adb.Device) {
				snapshots++
				if len(rows) != 2 {
					t.Fatalf("got %d rows, want two", len(rows))
				}
				if snapshots > 3 || rows[0].State != []adb.State{"device", "offline", "device"}[snapshots-1] || rows[1].State != "device" {
					t.Fatalf("unexpected states at snapshot %d", snapshots)
				}
				checkPairSelection(t, rows)
			})
			if snapshots != 3 {
				t.Fatalf("observed %d snapshots, want online, mixed and restored", snapshots)
			}
		})
	}
}

func checkPairSelection(t *testing.T, rows []adb.Device) {
	t.Helper()
	serials := []string{rows[0].Serial, rows[1].Serial}
	slices.Sort(serials)
	selected, err := device.Select(rows, device.SelectionOptions{})
	var ambiguous *device.SelectionError
	if selected != nil || !errors.As(err, &ambiguous) || ambiguous.Kind != device.AmbiguousDevice || !slices.Equal(ambiguous.Serials, serials) {
		t.Fatal("implicit selection must report both candidates")
	}
	for _, row := range rows {
		got, err := device.Select(rows, device.SelectionOptions{Serial: &row.Serial})
		if row.State == "offline" {
			var unusable *device.SelectionError
			if got != nil || !errors.As(err, &unusable) || unusable.Kind != device.UnusableDevice || unusable.Serial != row.Serial || unusable.State != "offline" {
				t.Fatal("offline selection must report the unusable serial and state")
			}
			continue
		}
		if err != nil || got == nil || got.Serial != row.Serial || got.State != "device" || got.TransportID == nil || *got.TransportID != *row.TransportID {
			t.Fatal("explicit selection disagrees with managed discovery")
		}
	}
}
