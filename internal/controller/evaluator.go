package controller

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/kenanatasoy/rollout-guard/internal/prometheus"
)

// Verdict is what the guard should do after one health check.
type Verdict int

const (
	// KeepObserving: still inside the window, nothing to do yet.
	KeepObserving Verdict = iota
	// MarkHealthy: the window passed without enough breaches.
	MarkHealthy
	// RollBack: the failure threshold was reached.
	RollBack
)

func (v Verdict) String() string {
	switch v {
	case MarkHealthy:
		return "MarkHealthy"
	case RollBack:
		return "RollBack"
	default:
		return "KeepObserving"
	}
}

// Check is the input of one evaluation step.
type Check struct {
	Value               float64
	QueryErr            error
	Threshold           float64
	ConsecutiveFailures int32
	FailureThreshold    int32
	ObservedFor         time.Duration
	Window              time.Duration
}

// Result is the output of one evaluation step.
type Result struct {
	Verdict             Verdict
	ConsecutiveFailures int32
	Message             string
}

// Evaluate is a pure function so the decision logic can be unit-tested
// without a cluster or a Prometheus server.
//
// Rules:
//   - a breach (value > threshold) increments the failure counter, a good
//     sample resets it: only consecutive breaches count;
//   - "no data" (e.g. no traffic yet) is neither good nor bad: the counter is kept;
//   - any other query error is reported but never triggers a rollback on its
//     own - the guard must not roll back because Prometheus is down;
//   - reaching FailureThreshold rolls back, even at the very end of the window;
//   - surviving the whole window marks the revision healthy.
func Evaluate(c Check) Result {
	failures := c.ConsecutiveFailures
	var msg string

	switch {
	case errors.Is(c.QueryErr, prometheus.ErrNoData):
		msg = "query returned no data; waiting for traffic"
	case c.QueryErr != nil:
		msg = fmt.Sprintf("query failed, not counted: %v", c.QueryErr)
	case c.Value > c.Threshold:
		failures++
		msg = fmt.Sprintf("value %s above threshold %s (%d/%d)",
			fmtFloat(c.Value), fmtFloat(c.Threshold), failures, c.FailureThreshold)
	default:
		failures = 0
		msg = fmt.Sprintf("value %s within threshold %s", fmtFloat(c.Value), fmtFloat(c.Threshold))
	}

	if failures >= c.FailureThreshold {
		return Result{Verdict: RollBack, ConsecutiveFailures: failures, Message: msg}
	}
	if c.ObservedFor >= c.Window {
		return Result{Verdict: MarkHealthy, ConsecutiveFailures: 0,
			Message: fmt.Sprintf("survived %s observation window", c.Window)}
	}
	return Result{Verdict: KeepObserving, ConsecutiveFailures: failures, Message: msg}
}

func fmtFloat(f float64) string { return strconv.FormatFloat(f, 'g', 6, 64) }
