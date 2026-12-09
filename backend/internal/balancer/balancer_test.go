package balancer

import (
	"testing"
	"time"

	"pulsegate/internal/store"
)

func mk(t *testing.T, id, weight int) *Backend {
	t.Helper()
	b, err := NewBackend(id, "b", "http://backend:9000", weight, true)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func setState(b *Backend, state string, score float64) {
	b.SetHealth(store.Health{BackendID: b.ID, State: state, Score: score})
}

func count(p Picker, bs []*Backend, n int) map[int]int {
	now := time.Now()
	got := map[int]int{}
	for i := 0; i < n; i++ {
		if b := p.Pick(bs, nil, now); b != nil {
			got[b.ID]++
		}
	}
	return got
}

func TestRoundRobinEven(t *testing.T) {
	bs := []*Backend{mk(t, 1, 1), mk(t, 2, 1), mk(t, 3, 5)}
	got := count(&RoundRobin{}, bs, 300)
	for id := 1; id <= 3; id++ {
		if got[id] != 100 {
			t.Fatalf("round robin uneven: %v", got)
		}
	}
}

func TestRoundRobinSkipsDownAndEjected(t *testing.T) {
	bs := []*Backend{mk(t, 1, 1), mk(t, 2, 1), mk(t, 3, 1)}
	setState(bs[1], store.StateDown, 0)
	now := time.Now()
	for i := 0; i < 3; i++ {
		bs[2].ReportResult(false, 3, time.Minute, now)
	}
	got := count(&RoundRobin{}, bs, 50)
	if got[2] != 0 || got[3] != 0 || got[1] != 50 {
		t.Fatalf("down/ejected backend got traffic: %v", got)
	}
}

func TestEjectionNeedsConsecutiveFailures(t *testing.T) {
	b := mk(t, 1, 1)
	now := time.Now()
	b.ReportResult(false, 3, time.Minute, now)
	b.ReportResult(false, 3, time.Minute, now)
	b.ReportResult(true, 3, time.Minute, now) // success resets the streak
	b.ReportResult(false, 3, time.Minute, now)
	if b.Ejected(now) {
		t.Fatal("ejected without 3 consecutive failures")
	}
	b.ReportResult(false, 3, time.Minute, now)
	if !b.ReportResult(false, 3, time.Minute, now) || !b.Ejected(now) {
		t.Fatal("not ejected after 3 consecutive failures")
	}
	if b.Ejected(now.Add(2 * time.Minute)) {
		t.Fatal("ejection did not expire")
	}
}

func TestWeightedRatio(t *testing.T) {
	bs := []*Backend{mk(t, 1, 1), mk(t, 2, 3)}
	got := count(New(store.AlgoWeighted, 0), bs, 400)
	if got[1] != 100 || got[2] != 300 {
		t.Fatalf("weighted ratio wrong: %v", got)
	}
}

func TestWeightedSmooth(t *testing.T) {
	// nginx smooth WRR with weights 5,1,1 never sends 5 in a row to the heavy one
	bs := []*Backend{mk(t, 1, 5), mk(t, 2, 1), mk(t, 3, 1)}
	p := New(store.AlgoWeighted, 0)
	run, maxRun := 0, 0
	now := time.Now()
	for i := 0; i < 70; i++ {
		if p.Pick(bs, nil, now).ID == 1 {
			run++
			if run > maxRun {
				maxRun = run
			}
		} else {
			run = 0
		}
	}
	if maxRun > 4 {
		t.Fatalf("not smooth: run of %d", maxRun)
	}
}

func TestLeastConn(t *testing.T) {
	bs := []*Backend{mk(t, 1, 1), mk(t, 2, 1), mk(t, 3, 1)}
	r1 := bs[0].Acquire()
	bs[0].Acquire()
	bs[2].Acquire()
	if got := (&LeastConn{}).Pick(bs, nil, time.Now()); got.ID != 2 {
		t.Fatalf("want 2 (idle), got %d", got.ID)
	}
	r1()
	if bs[0].Active() != 1 {
		t.Fatalf("release did not decrement: %d", bs[0].Active())
	}
}

func TestAdaptiveFavoursHealthy(t *testing.T) {
	bs := []*Backend{mk(t, 1, 1), mk(t, 2, 1), mk(t, 3, 1)}
	setState(bs[0], store.StateHealthy, 100)
	setState(bs[1], store.StateHealthy, 100)
	setState(bs[2], store.StateDegraded, 25)
	got := count(New(store.AlgoAdaptive, time.Minute), bs, 30000)
	share := float64(got[3]) / 30000
	if share > 0.13 || share < 0.09 {
		t.Fatalf("degraded backend share %.3f, want small but non-zero (%v)", share, got)
	}
}

func TestAdaptiveRespectsLoad(t *testing.T) {
	bs := []*Backend{mk(t, 1, 1), mk(t, 2, 1)}
	for i := 0; i < 50; i++ {
		bs[0].Acquire()
	}
	got := count(New(store.AlgoAdaptive, time.Minute), bs, 1000)
	if got[2] < 700 {
		t.Fatalf("busy backend still favoured: %v", got)
	}
}

func TestAdaptiveSlowStart(t *testing.T) {
	bs := []*Backend{mk(t, 1, 1), mk(t, 2, 1)}
	setState(bs[0], store.StateHealthy, 100)
	bs[1].SetHealth(store.Health{BackendID: 2, State: store.StateRecovering, Score: 100, StateSince: time.Now()})
	got := count(New(store.AlgoAdaptive, time.Minute), bs, 20000)
	share := float64(got[2]) / 20000
	if share > 0.15 {
		t.Fatalf("recovering backend got %.3f right after recovery", share)
	}
}

func TestAllDown(t *testing.T) {
	bs := []*Backend{mk(t, 1, 1), mk(t, 2, 1)}
	setState(bs[0], store.StateDown, 0)
	setState(bs[1], store.StateDown, 0)
	for _, algo := range []string{store.AlgoRoundRobin, store.AlgoLeastConn, store.AlgoWeighted, store.AlgoAdaptive} {
		if b := New(algo, time.Minute).Pick(bs, nil, time.Now()); b != nil {
			t.Fatalf("%s picked a down backend", algo)
		}
	}
	if b := Panic(bs, nil, time.Now(), 0); b == nil {
		t.Fatal("panic mode found nothing")
	}
}

func TestSkip(t *testing.T) {
	bs := []*Backend{mk(t, 1, 1), mk(t, 2, 1)}
	for _, algo := range []string{store.AlgoRoundRobin, store.AlgoLeastConn, store.AlgoWeighted, store.AlgoAdaptive} {
		p := New(algo, time.Minute)
		for i := 0; i < 20; i++ {
			if b := p.Pick(bs, map[int]bool{1: true}, time.Now()); b == nil || b.ID != 2 {
				t.Fatalf("%s ignored skip", algo)
			}
		}
	}
}

func TestDisabledBackend(t *testing.T) {
	bs := []*Backend{mk(t, 1, 1), mk(t, 2, 1)}
	bs[0].Enabled = false
	got := count(New(store.AlgoAdaptive, time.Minute), bs, 100)
	if got[1] != 0 {
		t.Fatalf("disabled backend got traffic: %v", got)
	}
}
