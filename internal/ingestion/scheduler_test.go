package ingestion

import (
	"testing"
	"time"
)

func TestRetryDelay(t *testing.T) {
	week := 7 * 24 * time.Hour
	for _, c := range []struct {
		every    time.Duration
		failures int
		want     time.Duration
	}{
		{week, 1, 6 * time.Hour},
		{week, 2, 12 * time.Hour},
		{week, 3, 24 * time.Hour},
		{week, 10, week},                  // never beyond the period
		{2 * time.Hour, 1, 2 * time.Hour}, // short periods retry at their own pace
		{2 * time.Hour, 5, 2 * time.Hour},
	} {
		if got := retryDelay(c.every, c.failures); got != c.want {
			t.Errorf("retryDelay(%v, %d) = %v, want %v", c.every, c.failures, got, c.want)
		}
	}
}
