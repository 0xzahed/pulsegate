package proxy

import (
	"math"
	"sync"
	"time"
)

// latency histogram bucket upper bounds in ms; the last bucket is open-ended
var bounds = [nBounds]float64{1, 2, 3, 5, 7, 10, 15, 20, 30, 50, 75, 100, 150, 200, 300, 500, 750, 1000, 1500, 2000, 3000, 5000, 10000, 30000}

const nBounds = 24

const windowSecs = 30

type bucket struct {
	sec    int64
	count  int64
	errors int64
	hist   [nBounds + 1]int64
}

// Window is a rolling 30-second record of requests, errors and latency.
type Window struct {
	mu      sync.Mutex
	buckets [windowSecs]bucket
}

// Record adds one finished request.
func (w *Window) Record(now time.Time, latency time.Duration, isErr bool) {
	sec := now.Unix()
	ms := float64(latency.Microseconds()) / 1000
	i := len(bounds)
	for j, b := range bounds {
		if ms <= b {
			i = j
			break
		}
	}
	w.mu.Lock()
	b := &w.buckets[sec%windowSecs]
	if b.sec != sec {
		*b = bucket{sec: sec}
	}
	b.count++
	if isErr {
		b.errors++
	}
	b.hist[i]++
	w.mu.Unlock()
}

// Stats summarises a span of the window.
type Stats struct {
	Requests  int64
	Errors    int64
	RPS       float64
	ErrorRate float64
	P50Ms     float64
	P95Ms     float64
}

// Snapshot summarises the last `secs` complete seconds before now.
func (w *Window) Snapshot(now time.Time, secs int) Stats {
	if secs > windowSecs-1 {
		secs = windowSecs - 1
	}
	cur := now.Unix()
	var hist [nBounds + 1]int64
	var s Stats
	w.mu.Lock()
	for k := int64(1); k <= int64(secs); k++ {
		sec := cur - k
		b := &w.buckets[sec%windowSecs]
		if b.sec != sec {
			continue
		}
		s.Requests += b.count
		s.Errors += b.errors
		for i, v := range b.hist {
			hist[i] += v
		}
	}
	w.mu.Unlock()
	s.RPS = float64(s.Requests) / float64(secs)
	if s.Requests > 0 {
		s.ErrorRate = float64(s.Errors) / float64(s.Requests)
		s.P50Ms = quantile(hist[:], s.Requests, 0.50)
		s.P95Ms = quantile(hist[:], s.Requests, 0.95)
	}
	return s
}

// quantile interpolates linearly inside the histogram bucket holding q.
func quantile(hist []int64, total int64, q float64) float64 {
	rank := q * float64(total)
	var seen float64
	for i, n := range hist {
		if n == 0 {
			continue
		}
		if seen+float64(n) >= rank {
			lo := 0.0
			if i > 0 {
				lo = bounds[i-1]
			}
			hi := lo * 2
			if i < len(bounds) {
				hi = bounds[i]
			}
			frac := (rank - seen) / float64(n)
			return math.Round((lo+frac*(hi-lo))*10) / 10
		}
		seen += float64(n)
	}
	return bounds[len(bounds)-1]
}
