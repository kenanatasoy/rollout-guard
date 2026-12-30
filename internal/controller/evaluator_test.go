package controller

import (
	"errors"
	"testing"
	"time"

	"github.com/kenanatasoy/rollout-guard/internal/prometheus"
)

func TestEvaluate(t *testing.T) {
	base := Check{Threshold: 0.05, FailureThreshold: 3, ObservedFor: time.Minute, Window: 10 * time.Minute}

	tests := []struct {
		name         string
		mutate       func(c *Check)
		wantVerdict  Verdict
		wantFailures int32
	}{
		{"healthy sample resets counter", func(c *Check) { c.Value = 0.01; c.ConsecutiveFailures = 2 }, KeepObserving, 0},
		{"breach increments counter", func(c *Check) { c.Value = 0.2; c.ConsecutiveFailures = 1 }, KeepObserving, 2},
		{"third breach rolls back", func(c *Check) { c.Value = 0.2; c.ConsecutiveFailures = 2 }, RollBack, 3},
		{"breach at end of window still rolls back", func(c *Check) {
			c.Value = 0.2
			c.ConsecutiveFailures = 2
			c.ObservedFor = 11 * time.Minute
		}, RollBack, 3},
		{"window passed marks healthy", func(c *Check) { c.Value = 0.01; c.ObservedFor = 10 * time.Minute }, MarkHealthy, 0},
		{"value equal to threshold is fine", func(c *Check) { c.Value = 0.05; c.ConsecutiveFailures = 2 }, KeepObserving, 0},
		{"no data keeps counter", func(c *Check) { c.QueryErr = prometheus.ErrNoData; c.ConsecutiveFailures = 2 }, KeepObserving, 2},
		{"prometheus down never rolls back", func(c *Check) {
			c.QueryErr = errors.New("connection refused")
			c.ConsecutiveFailures = 2
		}, KeepObserving, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := base
			tt.mutate(&c)
			got := Evaluate(c)
			if got.Verdict != tt.wantVerdict {
				t.Errorf("verdict = %s, want %s (%s)", got.Verdict, tt.wantVerdict, got.Message)
			}
			if got.ConsecutiveFailures != tt.wantFailures {
				t.Errorf("failures = %d, want %d", got.ConsecutiveFailures, tt.wantFailures)
			}
		})
	}
}
