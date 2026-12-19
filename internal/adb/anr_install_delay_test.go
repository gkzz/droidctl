package adb

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestANRInstallDelay(t *testing.T) {
	for _, tc := range []struct {
		input   string
		seconds int
	}{{"", 0}, {"0", 0}, {"5", 5}, {"10", 10}, {"15", 15}, {"30", 30}} {
		t.Run("seconds="+tc.input, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				delay, ok := anrInstallDelay(tc.input)
				if !ok {
					t.Fatal("valid delay rejected")
				}
				start := time.Now()
				if err := waitBeforeInstall(t.Context(), delay); err != nil {
					t.Fatal(err)
				}
				if got := time.Since(start); got != time.Duration(tc.seconds)*time.Second {
					t.Fatalf("waited %s", got)
				}
			})
		})
	}
	for _, v := range []string{"-1", "1", "15s", "30 ", "60"} {
		if _, ok := anrInstallDelay(v); ok {
			t.Errorf("accepted %q", v)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		if err := waitBeforeInstall(ctx, 15*time.Second); err != context.DeadlineExceeded || time.Since(start) != time.Second {
			t.Fatalf("failed to stop at deadline: %v", err)
		}
	})
}
