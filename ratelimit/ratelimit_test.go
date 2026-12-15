package ratelimit

import (
	"math"
	"testing"
	"time"
)

func TestResetDuration(t *testing.T) {
	if got := resetDuration(3, 250*time.Millisecond); got != 750*time.Millisecond {
		t.Fatalf("resetDuration = %v, want 750ms", got)
	}
	if got := resetDuration(math.MaxInt64, time.Hour); got != time.Duration(math.MaxInt64) {
		t.Fatalf("saturated resetDuration = %v, want MaxInt64", got)
	}
}
