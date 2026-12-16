package soak

import (
	"runtime/metrics"
	"slices"
	"time"
)

// Histogram counts values in fixed buckets of Width, so a long run needs no
// more memory than a short one. The last bucket holds everything above.
type Histogram struct {
	Width  int64
	N      int
	bucket [50001]uint32
}

// Add counts one value.
func (h *Histogram) Add(v int64) {
	h.bucket[min(max(v/h.Width, 0), int64(len(h.bucket)-1))]++
	h.N++
}

// Quantile returns the upper edge of the bucket that holds it.
func (h *Histogram) Quantile(perMille int) int64 {
	left := (h.N*perMille + 999) / 1000
	for i, c := range h.bucket {
		if left -= int(c); left <= 0 && h.N > 0 {
			return int64(i+1) * h.Width
		}
	}
	return 0
}

// Pauses counts the collector's stop-the-world pauses from one moment on.
type Pauses struct{ start []uint64 }

// StartPauses begins now.
func StartPauses() Pauses { return Pauses{slices.Clone(pauses().Counts)} }

// Since returns how many pauses there were, and the upper edge of the
// runtime's bucket that holds the 99th percentile.
func (p Pauses) Since() (uint64, time.Duration) {
	h := pauses()
	n, v := bucketQuantile(h.Buckets, h.Counts, p.start, .99)
	return n, time.Duration(v * 1e9)
}

func pauses() *metrics.Float64Histogram {
	m := []metrics.Sample{{Name: "/sched/pauses/total/gc:seconds"}}
	metrics.Read(m)
	return m[0].Value.Float64Histogram()
}

func bucketQuantile(buckets []float64, counts, start []uint64, q float64) (uint64, float64) {
	var total, seen uint64
	for i, c := range counts {
		total += c - start[i]
	}
	for i, c := range counts {
		if seen += c - start[i]; total > 0 && float64(seen) >= q*float64(total) {
			return total, buckets[i+1]
		}
	}
	return total, 0
}
