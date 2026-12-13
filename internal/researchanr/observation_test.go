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

func TestCoverageCountsDistinctSlotsAndInterruptedProbes(t *testing.T) {
	boot := time.Unix(100, 0)
	var coverage ObservationCoverage
	coverage.Record(boot, 0, boot, false)
	coverage.Record(boot, 1, boot.Add(12*time.Second), false)
	coverage.Record(boot, 2, boot.Add(13*time.Second), false)
	coverage.Record(boot, 3, boot.Add(15*time.Second), true)
	coverage.Record(boot, 4, boot.Add(ObservationWindow), false)
	if got := coverage.String(); got != "scheduled_samples=24 completed_samples=2 missed_samples=22 sample_lag_ms=7000" {
		t.Fatal(got)
	}
}
