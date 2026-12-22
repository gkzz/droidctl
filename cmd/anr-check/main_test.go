package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

func TestRun(t *testing.T) {
	panel, err := os.ReadFile("../../internal/adb/testdata/anr/pixel-launcher/pr85.json")
	if err != nil {
		t.Fatal(err)
	}
	const detected = `{"status":"detected","title":"Pixel Launcher isn't responding","resource_ids":["android:id/alertTitle","android:id/aerr_close","android:id/aerr_wait"]}`
	const unknown = `{"status":"indeterminate"}`
	const ordinary = `{"attributes":{"text":"private"}}`
	for _, tc := range []struct {
		name   string
		input  io.Reader
		code   int
		result string
	}{
		{"panel", bytes.NewReader(panel), 1, detected},
		{"ordinary", strings.NewReader(ordinary), 0, `{"status":"not_detected"}`},
		{"invalid", strings.NewReader("private"), 3, unknown},
		{"read failure", iotest.ErrReader(io.ErrUnexpectedEOF), 3, unknown},
		{"at limit", strings.NewReader(string(panel) + strings.Repeat(" ", (4<<20)-len(panel))), 1, detected},
		{"over limit", strings.NewReader(string(panel) + strings.Repeat(" ", (4<<20)-len(panel)+1)), 3, unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diag bytes.Buffer
			code := run(nil, tc.input, &out, &diag)
			if code != tc.code || out.String() != tc.result+"\n" || diag.Len() != 0 {
				t.Errorf("exit %d, stdout %q, stderr %q", code, out.String(), diag.String())
			}
		})
	}
}

func TestUsage(t *testing.T) {
	var out, diag bytes.Buffer
	if run([]string{"private"}, nil, &out, &diag) != 2 || out.Len() != 0 || diag.String() != "Usage: anr-check < hierarchy.json\n" {
		t.Fatal("expected usage on stderr only")
	}
}

func TestWriteFailure(t *testing.T) {
	if run(nil, strings.NewReader(`{"attributes":{"text":"ok"}}`), failedWriter{}, io.Discard) != 3 {
		t.Fatal("expected output failure")
	}
}

type failedWriter struct{}

func (failedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
