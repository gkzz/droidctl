package main

import (
	"bytes"
	"testing"
)

func TestPrintUsage(t *testing.T) {
	var output bytes.Buffer
	if err := printUsage(&output); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "Usage: droidctl\n"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}
