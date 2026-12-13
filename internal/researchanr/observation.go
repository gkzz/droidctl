package researchanr

import (
	"fmt"
	"time"
)

const (
	ObservationWindow = 120 * time.Second
	SampleInterval    = 5 * time.Second
	ProbeTimeout      = 3 * time.Second
)

// SampleTime anchors both observers to boot completion. The first sample has index zero.
func SampleTime(bootReady time.Time, index int) time.Time {
	return bootReady.Add(time.Duration(index) * SampleInterval)
}

const scheduledSamples = int(ObservationWindow / SampleInterval)

// ObservationCoverage counts each five-second slot once, even after a delayed burst.
type ObservationCoverage struct {
	covered [scheduledSamples]bool
	maxLag  time.Duration
}

func (c *ObservationCoverage) Record(boot time.Time, index int, started time.Time, interrupted bool) {
	elapsed := started.Sub(boot)
	if elapsed < 0 || elapsed >= ObservationWindow {
		return
	}
	c.maxLag = max(c.maxLag, started.Sub(SampleTime(boot, index)))
	if !interrupted {
		c.covered[elapsed/SampleInterval] = true
	}
}

func (c ObservationCoverage) String() string {
	completed := 0
	for _, ok := range c.covered {
		if ok {
			completed++
		}
	}
	return fmt.Sprintf("scheduled_samples=%d completed_samples=%d missed_samples=%d sample_lag_ms=%d", scheduledSamples, completed, scheduledSamples-completed, c.maxLag.Milliseconds())
}
