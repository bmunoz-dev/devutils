package docker

import (
	"testing"
	"time"
)

const mib = 1024 * 1024

func TestSampleFromRaw_CPU(t *testing.T) {
	s := SampleFromRaw(RawStats{
		CPUTotal: 2_000_000, PreCPUTotal: 1_000_000,
		SystemCPU: 20_000_000, PreSystemCPU: 10_000_000,
		OnlineCPUs: 4,
	})
	if s.CPUPercent != 40.0 || !s.CPUAvailable {
		t.Fatalf("CPUPercent=%v available=%v, want 40 true", s.CPUPercent, s.CPUAvailable)
	}
}

func TestSampleFromRaw_CPUNoDeltaIsZero(t *testing.T) {
	// Counters that did not advance give 0 %, but the metric is available.
	s := SampleFromRaw(RawStats{CPUTotal: 5, PreCPUTotal: 5, SystemCPU: 9, PreSystemCPU: 9, OnlineCPUs: 2})
	if s.CPUPercent != 0 || !s.CPUAvailable {
		t.Fatalf("got %v %v", s.CPUPercent, s.CPUAvailable)
	}
}

func TestSampleFromRaw_MemSubtractsCache(t *testing.T) {
	s := SampleFromRaw(RawStats{MemUsage: 500 * mib, MemCache: 100 * mib, MemLimit: 1024 * mib})
	if s.MemUsage != 400*mib || !s.MemAvailable || s.MemLimit != 1024*mib {
		t.Fatalf("got %+v", s)
	}
}

func TestSampleFromRaw_CacheLargerThanUsageDoesNotUnderflow(t *testing.T) {
	s := SampleFromRaw(RawStats{MemUsage: 10 * mib, MemCache: 20 * mib, MemLimit: mib})
	if s.MemUsage != 10*mib {
		t.Fatalf("MemUsage=%d, want %d", s.MemUsage, 10*mib)
	}
}

func TestSampleFromRaw_CopiesCountersAndTime(t *testing.T) {
	now := time.Now()
	s := SampleFromRaw(RawStats{Read: now, NetRx: 1, NetTx: 2, BlkRead: 3, BlkWrite: 4})
	if !s.At.Equal(now) || s.NetRxBytes != 1 || s.NetTxBytes != 2 || s.BlkReadBytes != 3 || s.BlkWriteBytes != 4 || !s.BlkAvailable {
		t.Fatalf("got %+v", s)
	}
}

func TestSampleFromRaw_WindowsMarksUnavailable(t *testing.T) {
	s := SampleFromRaw(RawStats{Windows: true, MemUsage: mib})
	if s.CPUAvailable || s.BlkAvailable || s.MemAvailable {
		t.Fatalf("got %+v", s)
	}
	s = SampleFromRaw(RawStats{Windows: true, MemUsage: mib, MemLimit: 4 * mib})
	if !s.MemAvailable {
		t.Fatal("MemAvailable should be true with a limit")
	}
}

func TestRatesBetween(t *testing.T) {
	t0 := time.Now()
	prev := StatsSample{At: t0, NetRxBytes: 1000, NetTxBytes: 0, BlkReadBytes: 10, BlkWriteBytes: 20}
	cur := StatsSample{At: t0.Add(2 * time.Second), NetRxBytes: 3000, NetTxBytes: 500, BlkReadBytes: 10, BlkWriteBytes: 220}
	r := RatesBetween(prev, cur)
	if r.NetRx != 1000 || r.NetTx != 250 || r.BlkRead != 0 || r.BlkWrite != 100 {
		t.Fatalf("got %+v", r)
	}
}

func TestRatesBetween_CounterReset(t *testing.T) {
	t0 := time.Now()
	r := RatesBetween(StatsSample{At: t0, NetRxBytes: 3000}, StatsSample{At: t0.Add(time.Second), NetRxBytes: 100})
	if r.NetRx != 0 {
		t.Fatalf("got %v", r.NetRx)
	}
}

func TestRatesBetween_NonPositiveInterval(t *testing.T) {
	t0 := time.Now()
	r := RatesBetween(StatsSample{At: t0, NetRxBytes: 1}, StatsSample{At: t0, NetRxBytes: 99})
	if r != (Rates{}) {
		t.Fatalf("got %+v", r)
	}
}

func TestRing(t *testing.T) {
	r := NewRing[int](3)
	for i := 1; i <= 5; i++ {
		r.Push(i)
	}
	got := r.Values()
	want := []int{3, 4, 5}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("got %v", got)
	}
	got[0] = 99 // Values must be a copy
	if r.Values()[0] != 3 {
		t.Fatal("Values aliases internal storage")
	}
	if last, ok := r.Last(); !ok || last != 5 || r.Len() != 3 {
		t.Fatalf("Last=%v,%v Len=%d", last, ok, r.Len())
	}
}

func TestRing_PartialAndEmpty(t *testing.T) {
	r := NewRing[string](4)
	if _, ok := r.Last(); ok || len(r.Values()) != 0 {
		t.Fatal("empty ring should have no values")
	}
	r.Push("a")
	r.Push("b")
	if v := r.Values(); len(v) != 2 || v[0] != "a" || v[1] != "b" {
		t.Fatalf("got %v", v)
	}
}

func TestRing_NonPositiveCapacityIsOne(t *testing.T) {
	r := NewRing[int](0)
	r.Push(1)
	r.Push(2)
	if v := r.Values(); len(v) != 1 || v[0] != 2 {
		t.Fatalf("got %v", v)
	}
}
