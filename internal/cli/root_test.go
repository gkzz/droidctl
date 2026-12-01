package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/gkzz/droidctl/internal/device"
)

type failedWriter struct{}

func (failedWriter) Write([]byte) (int, error) { return 0, errors.New("broken output") }

func TestCancelledJSONWithFailedStdout(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stderr bytes.Buffer
	code := Run(ctx, []string{"device", "list", "--output", "json"}, failedWriter{}, &stderr,
		func(ctx context.Context, _ ADBConfig) ([]device.Device, string, error) {
			return nil, "", ctx.Err()
		})
	if code != 130 || stderr.String() != "broken output\n" {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
}
