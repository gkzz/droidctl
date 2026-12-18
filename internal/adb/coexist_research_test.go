package adb

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestCoexistSample(t *testing.T) {
	boot := Device{researchSerial, "device", ptr(uint64(7))}
	managed := Device{researchSerial, "device", ptr(uint64(1))}
	for _, tc := range []struct {
		name           string
		before, after  Device
		rows           []Device
		ready, invalid bool
	}{
		{"independent IDs", boot, boot, []Device{managed}, true, false},
		{"equal IDs", boot, boot, []Device{boot}, true, false},
		{"waiting", boot, boot, nil, false, false},
		{"offline", boot, boot, []Device{{researchSerial, "offline", nil}}, false, false},
		{"unauthorized", boot, boot, []Device{{researchSerial, "unauthorized", nil}}, false, false},
		{"no permissions", boot, boot, []Device{{researchSerial, "no permissions", nil}}, false, false},
		{"ambiguous", boot, boot, []Device{managed, boot}, false, true},
		{"boot missing", Device{}, boot, nil, false, true},
		{"boot changed during query", boot, managed, []Device{managed}, false, true},
		{"boot disappeared while waiting", boot, Device{}, nil, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var order string
			ready, err := coexistSample(t.Context(), 7, func() (Device, bool) {
				order += "B"
				if order == "B" {
					return tc.before, tc.before.Serial != ""
				}
				return tc.after, tc.after.Serial != ""
			}, func(context.Context) ([]Device, error) {
				order += "M"
				return tc.rows, nil
			})
			want := "BMB"
			if tc.before.Serial == "" {
				want = "B"
			}
			if ready != tc.ready || (err != nil) != tc.invalid || order != want {
				t.Fatalf("ready=%t err=%v order=%s", ready, err, order)
			}
		})
	}
}

func TestCoexistSampleManagedListError(t *testing.T) {
	wantErr := errors.New("managed discovery failed")
	var order string
	ready, err := coexistSample(t.Context(), 7, func() (Device, bool) {
		order += "B"
		return Device{researchSerial, "device", ptr(uint64(7))}, true
	}, func(context.Context) ([]Device, error) {
		order += "M"
		return nil, wantErr
	})
	if ready || !errors.Is(err, wantErr) || order != "BM" {
		t.Fatalf("ready=%t err=%v order=%q, want false, %v, BM", ready, err, order, wantErr)
	}
}

var errBootChanged = errors.New("boot transport missing, offline or changed during discovery")

// Bracket each managed snapshot with observations on the original TCP server.
// Transport IDs are meaningful only within the server that issued them.
func coexistSample(ctx context.Context, id uint64, boot func() (Device, bool), list func(context.Context) ([]Device, error)) (bool, error) {
	check := func() bool {
		d, ok := boot()
		return ok && d.Serial == researchSerial && d.State == "device" && d.TransportID != nil && *d.TransportID == id && id != 0
	}
	if !check() {
		return false, errBootChanged
	}
	rows, err := list(ctx)
	if err != nil {
		return false, err
	}
	if !check() {
		return false, errBootChanged
	}
	return managedAVDObserved(rows, true)
}

func TestManagedAVDCoexistence(t *testing.T) {
	avd := os.Getenv("DROIDCTL_COEXIST_RESEARCH_AVD")
	if avd == "" {
		t.Skip("requires a dedicated AVD and disposable Linux host")
	}
	boot := bootResearchAVD(t, avd)
	server, err := StartManagedServer(t.Context(), Config{})
	if err != nil {
		t.Fatalf("managed startup failed (%s)", sessionFailureLabel(err))
	}
	defer func() {
		if err := server.Close(); err != nil {
			t.Errorf("managed shutdown failed (%s)", sessionFailureLabel(err))
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	readBoot := func() (Device, bool) {
		rows, err := queryResearchServer(ctx, "host:devices-l")
		if err != nil {
			t.Fatalf("boot discovery failed (%s)", sessionFailureLabel(err))
		}
		device, present, err := decodeResearchDevice(rows)
		if err != nil {
			t.Fatal("invalid or unexpected boot discovery response")
		}
		return device, present
	}
	var counts coexistCounts
	defer func() { t.Log(counts.String()) }()
	readManaged := func(ctx context.Context) ([]Device, error) {
		rows, err := server.ListDevices(ctx)
		if err == nil {
			counts.observe(rows)
		}
		return rows, err
	}
	for {
		ready, err := coexistSample(ctx, boot.id, readBoot, readManaged)
		if err != nil {
			if errors.Is(err, errBootChanged) {
				t.Fatal(err)
			}
			t.Fatalf("concurrent discovery failed (%s)", sessionFailureLabel(err))
		}
		if ready && ctx.Err() == nil {
			t.Log("both servers reported one online emulator; identity and continuity remain unverified")
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("no matching online observations within 90 seconds")
		case <-time.After(time.Second):
		}
	}
}

type coexistCounts struct {
	empty, offline, online, other int
}

func (c *coexistCounts) observe(rows []Device) {
	switch {
	case len(rows) == 0:
		c.empty++
	case len(rows) != 1 || rows[0].Serial != researchSerial:
		c.other++
	case rows[0].State == "offline":
		c.offline++
	case rows[0].State == "device":
		c.online++
	default:
		c.other++
	}
}

func (c coexistCounts) String() string {
	return fmt.Sprintf("managed discovery: empty=%d offline=%d online=%d other=%d", c.empty, c.offline, c.online, c.other)
}

func TestCoexistCounts(t *testing.T) {
	var counts coexistCounts
	for _, rows := range [][]Device{
		nil, nil,
		{{researchSerial, "offline", nil}},
		{{researchSerial, "unauthorized", nil}},
		{{researchSerial, "no permissions", nil}},
		{{researchSerial, "device", ptr(uint64(1))}},
	} {
		counts.observe(rows)
	}
	const want = "managed discovery: empty=2 offline=1 online=1 other=2"
	if got := counts.String(); got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}
