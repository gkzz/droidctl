package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gkzz/droidctl/internal/cli"
)

func TestUsage(t *testing.T) {
	var output, diag bytes.Buffer
	if code := cli.Run(t.Context(), nil, nil, &output, &diag); code != 0 || !strings.Contains(output.String(), "Usage: droidctl device list") || diag.Len() != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, output.String(), diag.String())
	}
}
