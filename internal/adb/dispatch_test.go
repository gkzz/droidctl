package adb

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

// A timeout between packets ends one observation window. No wall-clock waits.
type dispatchSocket struct {
	net.Conn
	reply       io.Reader
	onFirstRead func()
	writes      bytes.Buffer
}

func (c *dispatchSocket) Read(b []byte) (int, error) {
	if c.onFirstRead != nil {
		c.onFirstRead()
		c.onFirstRead = nil
	}
	if c.reply == nil {
		return 0, os.ErrDeadlineExceeded
	}
	return c.reply.Read(b)
}

func (c *dispatchSocket) Write(b []byte) (int, error)   { return c.writes.Write(b) }
func (*dispatchSocket) SetDeadline(time.Time) error     { return nil }
func (*dispatchSocket) SetReadDeadline(time.Time) error { return nil }

func TestDispatchRetiredID(t *testing.T) {
	peer := new(dispatchSocket)
	pending := &dispatchSocket{reply: strings.NewReader("")}
	pinned := &dispatchSocket{reply: strings.NewReader("")}
	var controls []string
	err := verifyReplacement(t, peer, pending, pinned, false, func(marker string) { controls = append(controls, marker) })
	if err != nil || !slices.Equal(controls, []string{"shell:echo droidctl-fresh"}) {
		t.Fatalf("controls %v, error %v", controls, err)
	}
}

func TestDispatchReplacement(t *testing.T) {
	const pending = "shell:echo droidctl-pending"
	const stale = "shell:echo droidctl-stale"
	const rejected = "FAIL0004lost"
	for _, tc := range []struct {
		name, reply string
		replayAt    string
		replay      string
		wantErr     string
		wantStale   bool
	}{
		{"early replay", rejected, "initial", pending, pending, false},
		{"pending timeout", "", "", "", "timeout", false},
		{"replay during timeout", "", "pending", pending, pending, false},
		{"replay during rejection", rejected, "pending", pending, pending, false},
		{"replay during EOF", "EOF", "pending", pending, pending, false},
		{"unexpected acceptance", "OKAY", "", "", "OKAY", false},
		{"stale delivery", rejected, "stale", stale, stale, true},
		{"stale timeout", rejected, "", "", "timeout", true},
		{"replacement controls", rejected, "", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, client, pinned := new(dispatchSocket), new(dispatchSocket), new(dispatchSocket)
			if tc.reply == "EOF" {
				client.reply = strings.NewReader("")
			} else if tc.reply != "" {
				client.reply = strings.NewReader(tc.reply)
			}
			if tc.replay != "" {
				var packet bytes.Buffer
				if err := writePeerPacket(&packet, "OPEN", 1, 0, tc.replay+"\x00"); err != nil {
					t.Fatal(err)
				}
				// Queue the replay only when the corresponding client starts
				// reading. A second peer check before that read must not see it.
				deliver := func() { peer.reply = &packet }
				switch tc.replayAt {
				case "initial":
					deliver()
				case "pending":
					client.onFirstRead = deliver
				case "stale":
					pinned.onFirstRead = deliver
				default:
					t.Fatalf("unknown replay point %q", tc.replayAt)
				}
			}
			if tc.wantErr == "" {
				pinned.reply = strings.NewReader("")
			}
			var controls []string
			err := verifyReplacement(t, peer, client, pinned, true, func(marker string) { controls = append(controls, marker) })
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v, want error containing %q", err, tc.wantErr)
				}
				if tc.wantErr == "timeout" && !errors.Is(err, os.ErrDeadlineExceeded) {
					t.Fatalf("lost timeout: %v", err)
				}
				if len(controls) != 0 {
					t.Fatalf("unexpected controls %v", controls)
				}
			} else if err != nil || !slices.Equal(controls, []string{"shell:echo droidctl-delayed-selection", "shell:echo droidctl-fresh"}) {
				t.Fatalf("controls %v, error %v", controls, err)
			}
			want := ""
			if tc.wantStale {
				want = adbTestFrame("", stale)
			}
			if got := pinned.writes.String(); got != want {
				t.Fatalf("stale request %q, want %q", got, want)
			}
		})
	}
}

// A truncated packet cannot count as a quiet observation window.
func TestDispatchIncompletePacket(t *testing.T) {
	var packet bytes.Buffer
	if err := writePeerPacket(&packet, "OPEN", 1, 0, "marker"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		end  error
	}{
		{"EOF", io.EOF}, {"timeout", os.ErrDeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, n := range []int{1, 24, 25} {
				peer := &dispatchSocket{reply: io.MultiReader(bytes.NewReader(packet.Bytes()[:n]), iotest.ErrReader(tc.end))}
				err := checkNoOpen(peer)
				if err == nil {
					t.Fatalf("accepted incomplete packet of %d bytes", n)
				}
				if tc.end == os.ErrDeadlineExceeded && !errors.Is(err, tc.end) {
					t.Fatalf("%d bytes: lost timeout: %v", n, err)
				}
			}
		})
	}
}
