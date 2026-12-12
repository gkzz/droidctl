package adb

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type anrGuestBoot struct {
	transport uint64
	bootID    string
	pid       string
	ready     bool
	readyAt   time.Time
}

func rebootANRGuest(ctx context.Context, interval time.Duration, before anrGuestBoot,
	send func(context.Context, uint64) error, sample func(context.Context) (anrGuestBoot, error),
	reconnected func(anrGuestBoot)) (anrGuestBoot, error) {
	if before.bootID == "" || before.transport == 0 || !before.ready {
		return anrGuestBoot{}, errors.New("original Android boot could not be verified")
	}
	if err := ctx.Err(); err != nil {
		return anrGuestBoot{}, err
	}
	if err := send(ctx, before.transport); err != nil {
		return anrGuestBoot{}, fmt.Errorf("send one Android reboot request: %w", err)
	}
	var newBoot anrGuestBoot
	for ctx.Err() == nil {
		guest, err := sample(ctx)
		if err != nil {
			return anrGuestBoot{}, err
		}
		if guest.transport != 0 && guest.bootID != "" && guest.bootID != before.bootID {
			if newBoot.bootID == "" {
				newBoot = guest
				reconnected(guest)
			}
			if guest.bootID != newBoot.bootID || guest.transport != newBoot.transport {
				return anrGuestBoot{}, errors.New("Android boot identity changed again during verification")
			}
			if guest.ready {
				return guest, nil
			}
		}
		timer := time.NewTimer(interval)
		select {
		case <-timer.C:
		case <-ctx.Done():
		}
		timer.Stop()
	}
	return anrGuestBoot{}, fmt.Errorf("verify Android boot after reboot: %w", ctx.Err())
}

var anrBootID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func readANRBootID(ctx context.Context, id uint64) string {
	probe := runFrameworkProbe(ctx, id, []string{"cat", "/proc/sys/kernel/random/boot_id"})
	value := strings.TrimSpace(probe.Stdout)
	if probe.Status == "ok" && anrBootID.MatchString(value) {
		return value
	}
	return ""
}

func readANRGuestBoot(parent context.Context, emulator *os.Process) (anrGuestBoot, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	if err := emulator.Signal(syscall.Signal(0)); err != nil {
		return anrGuestBoot{}, errors.New("owned Emulator process could not be verified")
	}
	rows, err := queryResearchServer(ctx, "host:devices-l")
	if err != nil {
		return anrGuestBoot{}, parent.Err()
	}
	device, present, err := decodeResearchDevice(rows)
	if err != nil {
		return anrGuestBoot{}, errors.New("owned ADB server reported an unexpected device list")
	}
	if !present || device.State != "device" || device.TransportID == nil || *device.TransportID == 0 {
		return anrGuestBoot{}, nil
	}
	id := *device.TransportID
	guest := anrGuestBoot{transport: id, bootID: readANRBootID(ctx, id)}
	if guest.bootID == "" {
		return guest, nil
	}
	value, err := readResearchProperty(ctx, id, "sys.boot_completed")
	if err == nil && value == "1" {
		guest.ready = true
		guest.readyAt = time.Now()
		pid := runFrameworkProbe(ctx, id, []string{"pidof", "system_server"})
		if value := strings.TrimSpace(pid.Stdout); pid.Status == "ok" && frameworkPID.MatchString(value) {
			guest.pid = value
		}
	}
	return guest, nil
}

func TestANRRebootRejectsUnverifiedBoots(t *testing.T) {
	t.Run("no original identity", func(t *testing.T) {
		_, err := rebootANRGuest(t.Context(), 0, anrGuestBoot{transport: 8, ready: true},
			func(context.Context, uint64) error {
				t.Fatal("reboot sent without an original boot ID")
				return nil
			}, nil, nil)
		if err == nil {
			t.Fatal("reboot accepted without an original identity")
		}
	})
	t.Run("second change during verification", func(t *testing.T) {
		before := anrGuestBoot{transport: 8, bootID: "a", ready: true}
		samples := []anrGuestBoot{{transport: 9, bootID: "b"}, {transport: 10, bootID: "c", ready: true}}
		requests, reconnects := 0, 0
		_, err := rebootANRGuest(t.Context(), 0, before,
			func(context.Context, uint64) error { requests++; return nil },
			func(context.Context) (anrGuestBoot, error) {
				if len(samples) == 0 {
					t.Fatal("continued polling after second boot identity change")
				}
				sample := samples[0]
				samples = samples[1:]
				return sample, nil
			}, func(anrGuestBoot) { reconnects++ })
		if err == nil || requests != 1 || reconnects != 1 {
			t.Fatalf("err=%v requests=%d reconnects=%d", err, requests, reconnects)
		}
	})
}

func sendANRGuestReboot(parent context.Context, emulator *os.Process, before anrGuestBoot) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if err := emulator.Signal(syscall.Signal(0)); err != nil {
		return errors.New("owned Emulator process could not be verified")
	}
	if err := verifyFrameworkTransport(ctx, before.transport); err != nil {
		return err
	}
	if readANRBootID(ctx, before.transport) != before.bootID {
		return errors.New("original Android boot identity changed before reboot")
	}
	id := strconv.FormatUint(before.transport, 10)
	return exec.CommandContext(ctx, "adb", "-t", id, "reboot").Run()
}

func recordANRBoot(t *testing.T, evidence, phase string, guest anrGuestBoot) error {
	t.Helper()
	t.Logf("Android reboot %s: transport_id=%d system_server_pid=%s", phase, guest.transport, availablePID(guest.pid))
	line := fmt.Sprintf("boot_id=%s transport_id=%d system_server_pid=%s\n", guest.bootID, guest.transport, availablePID(guest.pid))
	return os.WriteFile(filepath.Join(evidence, "android-reboot-"+phase+".txt"), []byte(line), 0600)
}

func TestANRRebootRequiresNewBootIdentity(t *testing.T) {
	before := anrGuestBoot{transport: 8, bootID: "a", pid: "42", ready: true}
	for _, id := range []uint64{8, 9} {
		early := anrGuestBoot{transport: id, bootID: "b"}
		ready := anrGuestBoot{transport: id, bootID: "b", pid: "58", ready: true}
		samples := []anrGuestBoot{
			{}, before, {transport: 9, ready: true}, {transport: 9, bootID: "a", ready: true}, early, ready,
		}
		sends, polled, reconnected := 0, 0, 0
		got, err := rebootANRGuest(t.Context(), 0, before, func(_ context.Context, requested uint64) error {
			sends++
			if requested != before.transport {
				t.Errorf("reboot targeted %d, want %d", requested, before.transport)
			}
			return nil
		}, func(context.Context) (anrGuestBoot, error) {
			if polled == len(samples) {
				t.Fatal("polled after the new boot was ready")
			}
			polled++
			return samples[polled-1], nil
		}, func(found anrGuestBoot) {
			reconnected++
			if found != early {
				t.Errorf("reconnected at %+v, want %+v", found, early)
			}
		})
		if err != nil || got != ready || sends != 1 || polled != len(samples) || reconnected != 1 {
			t.Errorf("reboot = %+v, %v, requests=%d polls=%d reconnects=%d", got, err, sends, polled, reconnected)
		}
	}
}

func TestANRRebootPreservesUncertainRequestFailure(t *testing.T) {
	before := anrGuestBoot{transport: 8, bootID: "a", ready: true}
	sendErr := errors.New("delivery is unknown")
	sends := 0
	_, err := rebootANRGuest(t.Context(), 0, before, func(context.Context, uint64) error {
		sends++
		return sendErr
	}, func(context.Context) (anrGuestBoot, error) {
		t.Fatal("polled after failed reboot request")
		return anrGuestBoot{}, nil
	}, func(anrGuestBoot) { t.Fatal("unexpected reconnection") })
	if sends != 1 || !errors.Is(err, sendErr) {
		t.Errorf("requests = %d, error = %v", sends, err)
	}
}
