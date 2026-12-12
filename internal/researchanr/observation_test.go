package researchanr

import (
	"testing"
	"time"
)

func TestBootObservationSchedule(t *testing.T) {
	boot := time.Unix(100, 0)
	for i := range 24 {
		if got := SampleTime(boot, i); !got.Equal(boot.Add(time.Duration(i) * 5 * time.Second)) {
			t.Fatalf("sample %d starts at %v", i, got)
		}
	}
	if SampleTime(boot, 24).Sub(boot) != ObservationWindow || ObservationWindow != 120*time.Second || ProbeTimeout != 3*time.Second {
		t.Fatal("expected a two-minute window with three-second probe deadlines")
	}
}
