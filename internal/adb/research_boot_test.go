package adb

import (
	"slices"
	"testing"
)

func TestANRBootOptions(t *testing.T) {
	for _, tc := range []struct {
		trial string
		want  []string
	}{
		{"", []string{"-gpu", "swiftshader_indirect", "-cores", "4", "-memory", "2048"}},
		{"A", []string{"-gpu", "swiftshader_indirect", "-cores", "4", "-memory", "2048"}},
		{"B", []string{"-gpu", "swiftshader", "-cores", "4", "-memory", "2048"}},
		{"C", []string{"-gpu", "swiftshader", "-cores", "4", "-memory", "2048", "-wipe-data"}},
		{"D", []string{"-gpu", "swiftshader", "-wipe-data"}},
		{"E", []string{"-gpu", "swiftshader", "-wipe-data", "-no-metrics", "-camera-back", "emulated"}},
	} {
		got, ok := anrBootOptions(tc.trial)
		if !ok || !slices.Equal(got, tc.want) {
			t.Errorf("trial %q options = %q, valid = %t, want %q", tc.trial, got, ok, tc.want)
		}
	}
	if _, ok := anrBootOptions("invalid"); ok {
		t.Error("unsupported trial was accepted")
	}
}

func TestResearchErrorLabels(t *testing.T) {
	output := "INFO | GPU uses Vulkan\n" +
		"ERROR | Permission denied: /private/example\n" +
		"FATAL: KVM unavailable\n" +
		"WARNING | GPU warning\n" +
		"ERROR | permission denied again\n"
	want := []string{"error", "fatal", "kvm", "permission denied"}
	if got := researchErrorLabels(output); !slices.Equal(got, want) {
		t.Errorf("labels = %q, want %q", got, want)
	}
}
