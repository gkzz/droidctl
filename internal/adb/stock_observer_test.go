package adb

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gkzz/droidctl/internal/researchemulator"
)

func TestStockMarkerVisibility(t *testing.T) {
	for _, tc := range []struct {
		name, console, capture string
		want                   stockVisibility
	}{
		{"empty", "", "", stockVisibility{}},
		{"tag with prefix", "I/OtherDroidctlProbe: guest123", "", stockVisibility{}},
		{"tag with suffix", "I/DroidctlProbeExtra: guest123", "", stockVisibility{}},
		{"threadtime", "12-20 09:10:21.123  456  456 I DroidctlProbe: guest123", "", stockVisibility{guest: true}},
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

var stockLogTag = regexp.MustCompile(`(?:^|\s)I(?:/|\s+)DroidctlProbe(?:\(\s*\d+\))?\s*:`)

func (m stockMarkers) visibility(console, capture string) stockVisibility {
	v := stockVisibility{lan: strings.Contains(capture, m.lan), route: strings.Contains(capture, m.route)}
	for line := range strings.Lines(console) {
		match := stockLogTag.FindStringIndex(line)
		if match != nil && !strings.Contains(line[:match[0]], "shell:") && strings.TrimSpace(line[match[1]:]) == m.guest {
			v.guest = true
			break
		}
	}
	return v
}

func TestWaitStockLogs(t *testing.T) {
	const first = "I/DroidctlProbe: first\n"
	const second = "I/DroidctlProbe: second\n"
	for _, tc := range []struct {
		name, initial, later   string
		wantInitial, wantFinal [2]bool
		elapsed                time.Duration
	}{
		{"ready", first + second, "", [2]bool{true, true}, [2]bool{true, true}, 0},
		{"delayed", first, second, [2]bool{true, false}, [2]bool{true, true}, 100 * time.Millisecond},
		{"missing first", second, "", [2]bool{false, true}, [2]bool{false, true}, 5 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				initial, final := waitStockLogs(t.Context(), stockMarkers{guest: "first"}, stockMarkers{guest: "second"}, func() string {
					if time.Since(start) == 0 {
						return tc.initial
					}
					return tc.initial + tc.later
				})
				if initial != tc.wantInitial || final != tc.wantFinal || time.Since(start) != tc.elapsed {
					t.Fatalf("visibility %v -> %v after %v, want %v -> %v after %v", initial, final, time.Since(start), tc.wantInitial, tc.wantFinal, tc.elapsed)
				}
			})
		})
	}
}

func TestWaitStockLogsBeforeDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		initial, final := waitStockLogs(t.Context(), stockMarkers{guest: "first"}, stockMarkers{guest: "second"}, func() string {
			// Offset the polls so the last timer fires after the deadline.
			if time.Since(start) == 0 {
				time.Sleep(time.Millisecond)
			}
			if time.Since(start) < 4950*time.Millisecond {
				return "I/DroidctlProbe: first\n"
			}
			return "I/DroidctlProbe: first\nI/DroidctlProbe: second\n"
		})
		if initial != [2]bool{true, false} || final != [2]bool{true, true} || time.Since(start) != 5*time.Second {
			t.Fatalf("visibility %v -> %v after %v", initial, final, time.Since(start))
		}
	})
}

func waitStockLogs(ctx context.Context, first, second stockMarkers, read func() string) ([2]bool, [2]bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	snapshot := func() [2]bool {
		output := read()
		return [2]bool{first.visibility(output, "").guest, second.visibility(output, "").guest}
	}
	initial := snapshot()
	seen := initial
	for !seen[0] || !seen[1] {
		select {
		case <-ctx.Done():
			return initial, snapshot()
		case <-time.After(100 * time.Millisecond):
			seen = snapshot()
		}
	}
	return initial, seen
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
	for _, path := range []string{"/system/bin/adbd", stockApexAdbd, "/apex/com.google.android.adbd/bin/adbd", "/system_ext/bin/adbd", "/vendor/bin/adbd", "/sbin/adbd"} {
		digest := readStockAdbdDigest(t, boot.id, path)
		t.Logf("guest %s SHA-256=%s", path, digest)
		if digest != "unknown" {
			break
		}
	}
	if os.Getenv("DROIDCTL_STOCK_HASH_AS_ROOT") == "true" {
		digest := readStockHash(t, boot.id, stockApexAdbd, stockRootHashService)
		t.Logf("guest root check %s SHA-256=%s", stockApexAdbd, digest)
	}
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
	started := time.Now()
	initial, beforeStop := waitStockLogs(t.Context(), first, second, func() string {
		return stockOutput(t, console.Name())
	})
	t.Logf("tagged logs for controls 1 and 2: initial=%v before stop=%v elapsed=%v", initial, beforeStop, time.Since(started))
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
	service := m.service(listener.Addr().(*net.TCPAddr).Port)
	out, err := shell(service)
	if err != nil {
		t.Fatal("ADB shell exchange failed during marker control")
	}
	switch out {
	case "log_failed":
		t.Fatal("guest log command failed")
	case "lan_failed":
		t.Fatal("guest LAN command failed")
	case "ok":
	default:
		t.Fatal("unexpected marker control response")
	}
	if !<-received {
		t.Fatal("LAN control did not reach the host listener")
	}
	return m
}

func (m stockMarkers) service(port int) string {
	return fmt.Sprintf(`shell:route=%s
if ! log -p i -t DroidctlProbe %s''%s >/dev/null 2>&1; then
  echo log_failed
elif ! printf %s''%s | toybox nc -w 3 10.0.2.2 %d >/dev/null 2>&1; then
  echo lan_failed
else
  echo ok
fi`, m.route, m.guest[:8], m.guest[8:], m.lan[:8], m.lan[8:], port)
}

func TestStockControlService(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("requires a POSIX shell")
	}
	m := stockMarkers{guest: "guest123456", lan: "lan123456", route: "route123456"}
	service := m.service(1234)
	if !strings.HasPrefix(service, "shell:") || !strings.Contains(service, m.route) || strings.Contains(service, m.guest) || strings.Contains(service, m.lan) {
		t.Fatal("only the route marker should appear intact in the shell request")
	}
	for _, tc := range []struct{ name, log, lan, want string }{
		{"warnings", "0", "0", "ok"},
		{"log failure", "1", "0", "log_failed"},
		{"LAN failure", "0", "1", "lan_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := `log() { echo warning >&2; return ` + tc.log + `; }
toybox() { echo warning >&2; return ` + tc.lan + `; }
`
			cmd := exec.CommandContext(t.Context(), sh, "-c", stub+strings.TrimPrefix(service, "shell:"))
			cmd.Env = []string{"PATH=/nonexistent"}
			out, err := cmd.CombinedOutput()
			if err != nil || strings.TrimSpace(string(out)) != tc.want {
				t.Fatalf("expected only %q from simulated control", tc.want)
			}
		})
	}
}

func TestStockAdbdDigest(t *testing.T) {
	const stockAdbdPath = "/system/bin/adbd"
	digest := strings.Repeat("01abcdef", 8)
	for _, tc := range []struct{ name, output, want string }{
		{"named file", digest + "  " + stockAdbdPath, digest},
		{"tab", digest + "\t" + stockAdbdPath, digest},
		{"long", digest + "a  " + stockAdbdPath, "unknown"},
		{"uppercase", strings.ToUpper(digest) + "  " + stockAdbdPath, "unknown"},
		{"missing filename", digest, "unknown"},
		{"unavailable", "", "unknown"},
		{"short", digest[1:] + "  " + stockAdbdPath, "unknown"},
		{"invalid", "z" + digest[1:] + "  " + stockAdbdPath, "unknown"},
		{"extra output", digest + "  " + stockAdbdPath + "\nprivate", "unknown"},
		{"different input", digest + "  other", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := stockAdbdDigest(tc.output, stockAdbdPath); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

const stockApexAdbd = "/apex/com.android.adbd/bin/adbd"
const stockRootHashService = `shell:if [ "$(getprop ro.build.type)" = userdebug ] && { [ "$(getprop ro.kernel.qemu)" = 1 ] || [ "$(getprop ro.boot.qemu)" = 1 ]; }; then
  /system/bin/su 0 /system/bin/toybox sha256sum ` + stockApexAdbd + ` 2>/dev/null || echo failed
else echo skipped
fi`

func readStockAdbdDigest(t *testing.T, id uint64, path string) string {
	t.Helper()
	return readStockHash(t, id, path, `shell:file=`+path+`
if [ ! -f "$file" ]; then echo unavailable
elif [ ! -r "$file" ]; then echo unreadable
else toybox sha256sum "$file" 2>/dev/null || echo failed
fi`)
}

func readStockHash(t *testing.T, id uint64, path, service string) string {
	t.Helper()
	conn, err := dialResearchTransport(t.Context(), id)
	if err != nil {
		t.Log("guest adbd hash check: transport unavailable")
		return "unknown"
	}
	defer func() { _ = conn.Close() }()
	out, err := researchShell(conn, service)
	if err != nil {
		t.Log("guest adbd hash check: shell exchange failed")
		return "unknown"
	}
	digest := stockAdbdDigest(out, path)
	if digest == "unknown" {
		switch out {
		case "unavailable", "unreadable", "failed", "skipped":
			t.Logf("guest adbd hash check: %s", out)
		default:
			t.Log("unexpected guest adbd hash response")
		}
	}
	return digest
}

var stockDigestLine = regexp.MustCompile(`^([0-9a-f]{64})[ \t]+(.+)$`)

func stockAdbdDigest(output, path string) string {
	if match := stockDigestLine.FindStringSubmatch(output); match != nil && match[2] == path {
		return match[1]
	}
	return "unknown"
}

func TestStockRootHashService(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("requires a POSIX shell")
	}
	const command = "/system/bin/su 0 /system/bin/toybox sha256sum /apex/com.android.adbd/bin/adbd"
	if strings.Count(stockRootHashService, "/system/bin/su") != 1 || !strings.Contains(stockRootHashService, command) {
		t.Fatal("expected one fixed adbd hash command")
	}
	// Replace the full privilege request before evaluating the guest guards.
	script := strings.Replace(strings.TrimPrefix(stockRootHashService, "shell:"), command, "echo requested", 1)
	for _, tc := range []struct{ build, kernel, boot, want string }{
		{"userdebug", "1", "", "requested"},
		{"userdebug", "", "1", "requested"},
		{"userdebug", "", "", "skipped"},
		{"user", "1", "1", "skipped"},
		{"", "", "", "skipped"},
	} {
		stub := `getprop() {
  case "$1" in
    ro.build.type) echo "$BUILD" ;;
    ro.kernel.qemu) echo "$KERNEL" ;;
    ro.boot.qemu) echo "$BOOT" ;;
  esac
}
`
		cmd := exec.CommandContext(t.Context(), sh, "-c", stub+script)
		cmd.Env = []string{"PATH=/nonexistent", "BUILD=" + tc.build, "KERNEL=" + tc.kernel, "BOOT=" + tc.boot}
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Fatalf("build=%q kernel=%q boot=%q: expected %s, got %q (%v)", tc.build, tc.kernel, tc.boot, tc.want, out, err)
		}
	}
}

func TestStockHashTransportUnavailable(t *testing.T) {
	t.Setenv("ADB_SERVER_SOCKET", "tcp:invalid")
	if got := readStockHash(t, 1, stockApexAdbd, stockRootHashService); got != "unknown" {
		t.Fatalf("got %q on transport failure", got)
	}
}
