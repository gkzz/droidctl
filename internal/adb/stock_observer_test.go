package adb

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gkzz/droidctl/internal/researchemulator"
)

func TestStockMarkerVisibility(t *testing.T) {
	for _, tc := range []struct {
		name, console, capture string
		want                   stockVisibility
	}{
		{"empty", "", "", stockVisibility{}},
		{"command text only", "shell:log -t DroidctlProbe guest123", "route123", stockVisibility{route: true}},
		{"no matching tag", "I/Other: guest123\nI/DroidctlProbe: guest1234", "lan123", stockVisibility{lan: true}},
		{"tag on previous line", "I/DroidctlProbe: other\nguest123\n", "", stockVisibility{}},
		{"all tokens", "I/DroidctlProbe( 456): guest123\r\n", "\x00lan123\x00route123", stockVisibility{guest: true, lan: true, route: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := (stockMarkers{guest: "guest123", lan: "lan123", route: "route123"}).visibility(tc.console, tc.capture)
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

type stockMarkers struct{ guest, lan, route string }
type stockVisibility struct{ guest, lan, route bool }

func (m stockMarkers) visibility(console, capture string) stockVisibility {
	v := stockVisibility{lan: strings.Contains(capture, m.lan), route: strings.Contains(capture, m.route)}
	for line := range strings.Lines(console) {
		if tag, body, ok := strings.Cut(line, "DroidctlProbe"); ok && !strings.Contains(tag, "shell:") {
			_, message, found := strings.Cut(body, ":")
			if found && strings.TrimSpace(message) == m.guest {
				v.guest = true
				break
			}
		}
	}
	return v
}

// This opt-in capability probe cannot establish routing or execution identity.
func TestStockAVDObservers(t *testing.T) {
	avd := os.Getenv("DROIDCTL_STOCK_RESEARCH_AVD")
	if avd == "" {
		t.Skip("requires an isolated Linux runner and disposable AVD")
	}
	dir := t.TempDir()
	capture := filepath.Join(dir, "lan.pcap")
	console, err := os.CreateTemp(dir, "console-")
	if err != nil {
		t.Fatal("cannot create private emulator output")
	}
	t.Cleanup(func() { _ = console.Close() })
	boot := bootWithEmulator(t, func() func() {
		opts := append(transportBaselineOptions(), "-logcat", "*:s DroidctlProbe:i", "-tcpdump", capture)
		cmd := researchemulator.EmulatorCommand("emulator", avd, opts...)
		cmd.Stdout, cmd.Stderr = console, console
		t.Logf("AVD %s port 5554 options %q; filtered logcat and LAN capture enabled", avd, transportBaselineOptions())
		return startResearchProcess(t, cmd)
	})
	first := stockControl(t, func(service string) (string, error) {
		conn := selectResearchTransport(t, boot.id)
		defer func() { _ = conn.Close() }()
		return researchShell(conn, service)
	})
	boot.stopServer()
	if t.Failed() {
		t.FailNow()
	}
	second := managedStockControl(t)
	boot.stopEmulator()
	if t.Failed() {
		t.FailNow()
	}
	output := stockOutput(t, console.Name())
	packets := stockOutput(t, capture)
	for i, m := range []stockMarkers{first, second} {
		seen := m.visibility(output, packets)
		t.Logf("control %d: tagged log=%t LAN token in capture=%t ADB request token in capture=%t", i+1, seen.guest, seen.lan, seen.route)
	}
	t.Log("Identity inconclusive: token visibility does not identify the originating connection or guest execution start")
}

func stockOutput(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal("missing private observer output")
	}
	defer func() { _ = f.Close() }()
	const limit = 32 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		t.Fatal("unreadable or oversized observer output")
	}
	return string(data)
}

func managedStockControl(t *testing.T) stockMarkers {
	t.Helper()
	server, err := StartManagedServer(t.Context(), Config{})
	if err != nil {
		t.Fatal("private server startup failed")
	}
	defer func() {
		if server.Close() != nil {
			t.Error("private server cleanup failed")
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	device, err := waitForManagedAVD(ctx, server, true)
	if err != nil {
		t.Fatal("managed AVD unavailable")
	}
	return stockControl(t, func(service string) (string, error) {
		var out string
		err := server.exchange(ctx, fmt.Sprintf("host:transport-id:%d", *device.TransportID), func(conn net.Conn) error {
			setResearchDeadline(t, conn)
			var e error
			out, e = researchShell(conn, service)
			return e
		})
		return out, err
	})
}

// Generate the LAN and log tokens inside the guest from separate fragments.
// Only the route token appears intact in the ADB request.
func stockControl(t *testing.T, shell func(string) (string, error)) stockMarkers {
	t.Helper()
	m := stockMarkers{guest: rand.Text(), lan: rand.Text(), route: rand.Text()}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal("cannot reserve LAN control listener")
	}
	defer func() { _ = listener.Close() }()
	deadline := time.Now().Add(8 * time.Second)
	if err := listener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	received := make(chan bool, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			received <- false
			return
		}
		defer func() { _ = conn.Close() }()
		if conn.SetDeadline(deadline) != nil {
			received <- false
			return
		}
		buf := make([]byte, len(m.lan))
		_, err = io.ReadFull(conn, buf)
		received <- err == nil && string(buf) == m.lan
	}()
	service := fmt.Sprintf("shell:: %s; log -p i -t DroidctlProbe %s''%s && echo ok; printf %s''%s | toybox nc -w 3 10.0.2.2 %d", m.route, m.guest[:8], m.guest[8:], m.lan[:8], m.lan[8:], listener.Addr().(*net.TCPAddr).Port)
	out, err := shell(service)
	if err != nil || out != "ok" {
		t.Fatal("guest marker control did not complete")
	}
	if !<-received {
		t.Fatal("LAN control did not reach the host listener")
	}
	return m
}
