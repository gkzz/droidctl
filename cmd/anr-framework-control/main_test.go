package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReadDeviceTransportRequiresOnlyExpectedOnlineDevice(t *testing.T) {
	for _, test := range []struct {
		name string
		data string
		want string
	}{
		{"single device", "List of devices attached\nemulator-5554 device product:sdk transport_id:42\n", "42"},
		{"more than one device", "List of devices attached\nemulator-5554 device transport_id:42\nemulator-5556 device transport_id:43\n", ""},
		{"offline device", "List of devices attached\nemulator-5554 offline transport_id:42\n", ""},
		{"missing transport", "List of devices attached\nemulator-5554 device product:sdk\n", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := readDeviceTransport(strings.NewReader(test.data), "emulator-5554"); got != test.want {
				t.Fatalf("readDeviceTransport() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestParseHealthUsesFirstPIDAndValidMemory(t *testing.T) {
	output := "PID_BEGIN\r\n42\r\n43\r\nMEMINFO_BEGIN\r\nMemTotal: 4096000 kB\r\nMemAvailable: 2000000 kB\r\nMemFree: 1000000 kB\r\nSwapTotal: 750000 kB\r\nSwapFree: 700000 kB\r\nMEMINFO_END\r\n"
	pid, memory := parseHealth(output)
	if pid != "42" {
		t.Fatalf("PID = %q, want first PID 42", pid)
	}
	want := [5]string{"4096000", "2000000", "1000000", "750000", "700000"}
	if memory != want {
		t.Fatalf("memory = %#v, want %#v", memory, want)
	}
}

func TestCappedWriterMarksAndBoundsEvidence(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "capture.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Errorf("close capture: %v", err)
		}
	})
	truncated := &atomic.Bool{}
	writer := newCappedWriter(file, 4, truncated)
	if n, err := writer.Write([]byte("abcdef")); err != nil || n != 6 {
		t.Fatalf("Write() = (%d, %v), want (6, nil)", n, err)
	}
	if !truncated.Load() {
		t.Fatal("truncated output was not recorded")
	}
	if err := file.Sync(); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "abcd" {
		t.Fatalf("captured output = %q, want bounded prefix", got)
	}
}

func TestIsolatedADBEnvOverridesInheritedServer(t *testing.T) {
	environment := []string{"PATH=/usr/bin", "ADB_SERVER_SOCKET=tcp:other:5037", "ANDROID_ADB_SERVER_PORT=5037", "ADB_MDNS_AUTO_CONNECT=local"}
	got := isolatedADBEnv(environment)
	for _, want := range []string{"PATH=/usr/bin", "ADB_SERVER_SOCKET=tcp:127.0.0.1:15037", "ANDROID_ADB_SERVER_PORT=15037", "ANDROID_ADB_SERVER_ADDRESS=127.0.0.1", "ADB_MDNS_AUTO_CONNECT="} {
		found := false
		for _, value := range got {
			if value == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("environment does not contain %q", want)
		}
	}
}

func TestParseGuestMetadataUsesValidatedValues(t *testing.T) {
	data := `BUILD_ID_BEGIN
CE2A.260420.051.A3
BUILD_ID_END
FINGERPRINT_BEGIN
google/sdk_gphone_x86_64/emulator:17/test-keys
FINGERPRINT_END
ABI_BEGIN
x86_64
ABI_END
LOCALE_BEGIN
en-US
LOCALE_END
QEMU_BEGIN
1
QEMU_END
DISPLAY_BEGIN
Physical size: 1080x2424
Override size: 1000x2200
DISPLAY_END
DENSITY_BEGIN
Physical density: 420
Override density: 440
DENSITY_END
PAGE_BEGIN
16384
PAGE_END
`
	got := parseGuestMetadata(strings.NewReader(data))
	if got.BuildID != "CE2A.260420.051.A3" || got.ABI != "x86_64" || got.Locale != "en-US" {
		t.Fatalf("unexpected guest identity: %+v", got)
	}
	if got.Display != "1000x2200" || got.Density != "440" || got.PageSize != "16384" {
		t.Fatalf("unexpected display or page metadata: %+v", got)
	}
}

func TestParseGuestMetadataDoesNotPublishInvalidValues(t *testing.T) {
	got := parseGuestMetadata(strings.NewReader("BUILD_ID_BEGIN\nprivate value\nBUILD_ID_END\nPAGE_BEGIN\n12\nPAGE_END\n"))
	if got.BuildID != "unavailable" || got.PageSize != "unavailable" {
		t.Fatalf("invalid metadata was accepted: %+v", got)
	}
}
