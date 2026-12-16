package soak

import (
	"runtime"
	"testing"
)

func TestHistogram(t *testing.T) {
	h := Histogram{Width: 10}
	if h.Quantile(990) != 0 {
		t.Error("an empty histogram has a quantile")
	}
	for v := range int64(100) {
		h.Add(v * 10)
	}
	h.Add(1 << 40)
	if a, b, c := h.Quantile(500), h.Quantile(990), h.Quantile(1000); a != 510 || b != 1000 || c != 500010 {
		t.Error(a, b, c)
	}
}

func TestPauses(t *testing.T) {
	edges := []float64{0, 1, 2, 3, 4}
	start := []uint64{5, 0, 0, 0}
	if n, v := bucketQuantile(edges, []uint64{103, 1, 1, 0}, start, .99); n != 100 || v != 2 {
		t.Errorf("%d pauses, p99 %v", n, v)
	}
	if n, v := bucketQuantile(edges, start, start, .99); n != 0 || v != 0 {
		t.Errorf("no pauses gave %d, %v", n, v)
	}
	p := StartPauses()
	runtime.GC()
	if n, v := p.Since(); n == 0 || v <= 0 {
		t.Errorf("a collection gave %d pauses, p99 %v", n, v)
	}
}
