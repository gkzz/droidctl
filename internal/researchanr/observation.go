package researchanr

import "time"

const (
	ObservationWindow = 120 * time.Second
	SampleInterval    = 5 * time.Second
	ProbeTimeout      = 3 * time.Second
)

// SampleTime anchors both observers to boot completion. The first sample has index zero.
func SampleTime(bootReady time.Time, index int) time.Time {
	return bootReady.Add(time.Duration(index) * SampleInterval)
}
