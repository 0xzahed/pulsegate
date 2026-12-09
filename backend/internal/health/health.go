// Package health turns active and passive signals into a health score and a state.
//
// Score formula (see docs):
//
//	H = 100 * A * (1 - E) * min(1, Ltarget / Lp95)
//
// smoothed with an exponential moving average so one slow request does not
// swing traffic around.
package health

import (
	"math"
	"time"

	"pulsegate/internal/store"
)

// Thresholds for the states.
const (
	HealthyMin  = 70.0
	DegradedMin = 30.0
)

// Params configure the tracker.
type Params struct {
	FailThreshold int
	PassThreshold int
	TargetLatency time.Duration
	SlowStart     time.Duration
	Alpha         float64
}

// Sample is one round of signals for a backend.
type Sample struct {
	ActiveOK      bool
	ActiveLatency float64 // ms, from the health check
	Reason        string  // why the active check failed, if it did
	// Passive data from the gateway. HasPassive is false when the backend got no
	// traffic in the window; then only the active latency is used.
	HasPassive bool
	ErrorRate  float64
	P95Ms      float64
}

// RawScore applies the formula to one sample, without smoothing.
func RawScore(s Sample, target time.Duration) float64 {
	if !s.ActiveOK {
		return 0
	}
	e := 0.0
	lat := s.ActiveLatency
	if s.HasPassive {
		e = clamp(s.ErrorRate, 0, 1)
		lat = math.Max(lat, s.P95Ms)
	}
	latFactor := 1.0
	if lat > 0 {
		latFactor = math.Min(1, float64(target.Milliseconds())/lat)
	}
	return 100 * (1 - e) * latFactor
}

// Tracker holds the state machine for one backend or monitor.
type Tracker struct {
	p          Params
	Score      float64
	State      string
	StateSince time.Time
	fails      int
	passes     int
	seeded     bool
}

// NewTracker starts in the unknown state.
func NewTracker(p Params, now time.Time) *Tracker {
	return &Tracker{p: p, State: store.StateUnknown, StateSince: now}
}

// Observe feeds one sample and returns whether the state changed.
func (t *Tracker) Observe(s Sample, now time.Time) (changed bool) {
	raw := RawScore(s, t.p.TargetLatency)
	if s.ActiveOK {
		t.passes++
		t.fails = 0
	} else {
		t.fails++
		t.passes = 0
	}

	switch {
	case !t.seeded:
		t.Score = raw
		t.seeded = true
	case !s.ActiveOK:
		// a failed check is a hard signal: do not let the average hide it
		t.Score = t.Score * (1 - t.p.Alpha)
	default:
		t.Score = t.p.Alpha*raw + (1-t.p.Alpha)*t.Score
	}

	next := t.nextState(raw, now)
	if next != t.State {
		t.State = next
		t.StateSince = now
		return true
	}
	return false
}

func (t *Tracker) nextState(raw float64, now time.Time) string {
	down := t.fails >= t.p.FailThreshold
	switch t.State {
	case store.StateDown:
		if t.passes >= t.p.PassThreshold {
			return store.StateRecovering
		}
		return store.StateDown
	case store.StateRecovering:
		if down {
			return store.StateDown
		}
		if now.Sub(t.StateSince) >= t.p.SlowStart {
			return t.byScore()
		}
		return store.StateRecovering
	case store.StateUnknown:
		if down {
			return store.StateDown
		}
		if t.passes == 0 {
			return store.StateUnknown
		}
		return t.byScore()
	default:
		if down {
			return store.StateDown
		}
		if t.fails > 0 {
			// a failed check below the threshold is not a verdict yet: hold the
			// state (the falling score already moves traffic away)
			return t.State
		}
		return t.byScore()
	}
}

// byScore picks healthy or degraded for a backend whose checks pass. Down is
// reserved for failing checks, so a slow-but-working backend keeps some
// traffic (the adaptive algorithm shrinks it by score instead of cutting it).
// A small hysteresis band stops the state flapping around the threshold.
func (t *Tracker) byScore() string {
	if t.State == store.StateDegraded {
		if t.Score >= HealthyMin+Hysteresis {
			return store.StateHealthy
		}
		return store.StateDegraded
	}
	if t.Score >= HealthyMin {
		return store.StateHealthy
	}
	return store.StateDegraded
}

// Hysteresis is how far above HealthyMin a degraded backend must climb to count as healthy again.
const Hysteresis = 5.0

// SlowStartFactor is the share of weight a backend gets right now (0..1).
// Recovering backends ramp linearly from 10% to 100% over the slow-start window.
func SlowStartFactor(h store.Health, slowStart time.Duration, now time.Time) float64 {
	switch h.State {
	case store.StateDown:
		return 0
	case store.StateRecovering:
		if slowStart <= 0 {
			return 1
		}
		f := 0.1 + 0.9*float64(now.Sub(h.StateSince))/float64(slowStart)
		return clamp(f, 0.1, 1)
	}
	return 1
}

func clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}
