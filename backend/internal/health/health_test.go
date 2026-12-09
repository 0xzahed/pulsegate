package health

import (
	"testing"
	"time"

	"pulsegate/internal/store"
)

func params() Params {
	return Params{FailThreshold: 3, PassThreshold: 3, TargetLatency: 200 * time.Millisecond, SlowStart: 60 * time.Second, Alpha: 0.3}
}

func ok(lat float64) Sample { return Sample{ActiveOK: true, ActiveLatency: lat} }

var fail = Sample{ActiveOK: false, Reason: "connection refused"}

func TestRawScore(t *testing.T) {
	target := 200 * time.Millisecond
	cases := []struct {
		name string
		s    Sample
		want float64
	}{
		{"fast and clean", ok(50), 100},
		{"failed check", fail, 0},
		{"slow active check", ok(800), 25},
		{"passive errors", Sample{ActiveOK: true, ActiveLatency: 20, HasPassive: true, ErrorRate: 0.3, P95Ms: 100}, 70},
		{"passive p95 dominates", Sample{ActiveOK: true, ActiveLatency: 20, HasPassive: true, P95Ms: 400}, 50},
		{"error rate clamped", Sample{ActiveOK: true, HasPassive: true, ErrorRate: 3}, 0},
	}
	for _, c := range cases {
		if got := RawScore(c.s, target); abs(got-c.want) > 0.001 {
			t.Errorf("%s: got %.2f want %.2f", c.name, got, c.want)
		}
	}
}

func TestTrackerHealthyThenDownThenRecover(t *testing.T) {
	now := time.Unix(0, 0)
	tr := NewTracker(params(), now)
	if !tr.Observe(ok(20), now) || tr.State != store.StateHealthy {
		t.Fatalf("first good check should be healthy, got %s", tr.State)
	}
	// two failures are not enough
	tr.Observe(fail, now.Add(5*time.Second))
	tr.Observe(fail, now.Add(10*time.Second))
	if tr.State == store.StateDown {
		t.Fatal("down after only 2 failures")
	}
	tr.Observe(fail, now.Add(15*time.Second))
	if tr.State != store.StateDown {
		t.Fatalf("want down after 3 failures, got %s", tr.State)
	}
	// recovery needs 3 passes
	tr.Observe(ok(20), now.Add(20*time.Second))
	tr.Observe(ok(20), now.Add(25*time.Second))
	if tr.State != store.StateDown {
		t.Fatalf("left down too early: %s", tr.State)
	}
	tr.Observe(ok(20), now.Add(30*time.Second))
	if tr.State != store.StateRecovering {
		t.Fatalf("want recovering, got %s", tr.State)
	}
	// stays recovering during slow start, then healthy once the score has climbed
	at := now.Add(30 * time.Second)
	for i := 1; i <= 20; i++ {
		at = at.Add(5 * time.Second)
		tr.Observe(ok(20), at)
		if at.Sub(now.Add(30*time.Second)) < 60*time.Second && tr.State != store.StateRecovering {
			t.Fatalf("left slow start early at +%v: %s", at.Sub(now), tr.State)
		}
	}
	if tr.State != store.StateHealthy {
		t.Fatalf("want healthy after slow start, got %s (score %.1f)", tr.State, tr.Score)
	}
}

func TestTrackerSlowBackendIsDegradedNotDown(t *testing.T) {
	now := time.Unix(0, 0)
	tr := NewTracker(params(), now)
	tr.Observe(ok(20), now)
	for i := 1; i <= 15; i++ {
		tr.Observe(ok(800), now.Add(time.Duration(i)*5*time.Second))
	}
	if tr.State != store.StateDegraded {
		t.Fatalf("want degraded, got %s", tr.State)
	}
	if tr.Score > 30 {
		t.Fatalf("score should converge near 25, got %.1f", tr.Score)
	}
}

func TestTrackerHysteresis(t *testing.T) {
	now := time.Unix(0, 0)
	tr := NewTracker(params(), now)
	tr.Observe(ok(20), now)
	for i := 1; i <= 10; i++ {
		tr.Observe(ok(300), now.Add(time.Duration(i)*time.Second)) // raw 66.7
	}
	if tr.State != store.StateDegraded {
		t.Fatalf("want degraded, got %s", tr.State)
	}
	for i := 11; i <= 40; i++ {
		tr.Observe(ok(280), now.Add(time.Duration(i)*time.Second)) // raw 71.4: above 70, below 75
	}
	if tr.State != store.StateDegraded {
		t.Fatalf("hysteresis: should stay degraded at score %.1f", tr.Score)
	}
}

func TestSlowStartFactor(t *testing.T) {
	start := time.Unix(100, 0)
	h := store.Health{State: store.StateRecovering, StateSince: start}
	if f := SlowStartFactor(h, time.Minute, start); abs(f-0.1) > 1e-9 {
		t.Errorf("start: %v", f)
	}
	if f := SlowStartFactor(h, time.Minute, start.Add(30*time.Second)); abs(f-0.55) > 1e-9 {
		t.Errorf("half: %v", f)
	}
	if f := SlowStartFactor(h, time.Minute, start.Add(2*time.Minute)); f != 1 {
		t.Errorf("end: %v", f)
	}
	if f := SlowStartFactor(store.Health{State: store.StateDown}, time.Minute, start); f != 0 {
		t.Errorf("down: %v", f)
	}
	if f := SlowStartFactor(store.Health{State: store.StateHealthy}, time.Minute, start); f != 1 {
		t.Errorf("healthy: %v", f)
	}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func TestFailuresBelowThresholdHoldState(t *testing.T) {
	now := time.Unix(0, 0)
	tr := NewTracker(params(), now)
	tr.Observe(ok(20), now)
	tr.Observe(fail, now.Add(5*time.Second))
	tr.Observe(fail, now.Add(10*time.Second))
	if tr.State != store.StateHealthy {
		t.Fatalf("2 failures should hold healthy, got %s", tr.State)
	}
	if tr.Score >= 70 {
		t.Fatalf("score should still fall on failures, got %.1f", tr.Score)
	}
	if !tr.Observe(fail, now.Add(15*time.Second)) || tr.State != store.StateDown {
		t.Fatalf("third failure should go straight to down, got %s", tr.State)
	}
}
