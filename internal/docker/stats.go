package docker

import "time"

// RawStats holds the counters exactly as the engine reports them, decoupled
// from the SDK structs so the math below can be tested without Docker.
type RawStats struct {
	Read time.Time

	// CPU counters: the current reading and the previous one that the engine
	// embeds in every stats frame.
	CPUTotal, PreCPUTotal, SystemCPU, PreSystemCPU uint64
	OnlineCPUs                                     uint32

	// MemCache is the reclaimable page cache (inactive_file on cgroup v2).
	MemUsage, MemCache, MemLimit uint64

	NetRx, NetTx, BlkRead, BlkWrite uint64

	// Windows is true for Windows containers, which lack some metrics.
	Windows bool
}

// SampleFromRaw converts raw engine counters into a StatsSample using the
// same formulas as the docker CLI.
//
// Metrics that do not exist for the container (Windows containers) are marked
// with the *Available flags set to false. Renderers must show "n/d" for them,
// never a fake 0. The Windows CPU formula needs fields RawStats does not
// carry, so CPU is reported as unavailable there.
func SampleFromRaw(r RawStats) StatsSample {
	s := StatsSample{
		At:            r.Read,
		MemUsage:      r.MemUsage,
		MemLimit:      r.MemLimit,
		NetRxBytes:    r.NetRx,
		NetTxBytes:    r.NetTx,
		BlkReadBytes:  r.BlkRead,
		BlkWriteBytes: r.BlkWrite,
	}

	if r.Windows {
		s.MemAvailable = r.MemLimit > 0
		return s // CPUAvailable and BlkAvailable stay false
	}

	s.CPUAvailable, s.MemAvailable, s.BlkAvailable = true, true, true

	// Only subtract the cache when it is smaller than the usage; otherwise
	// the uint64 subtraction would wrap around to a huge number.
	if r.MemCache < r.MemUsage {
		s.MemUsage = r.MemUsage - r.MemCache
	}

	// docker CLI formula: share of the host CPU time used by the container,
	// scaled by the number of CPUs. Counters that did not advance (or went
	// backwards) give 0 %.
	if r.CPUTotal > r.PreCPUTotal && r.SystemCPU > r.PreSystemCPU {
		cpuDelta := float64(r.CPUTotal - r.PreCPUTotal)
		sysDelta := float64(r.SystemCPU - r.PreSystemCPU)
		s.CPUPercent = cpuDelta / sysDelta * float64(r.OnlineCPUs) * 100
	}
	return s
}

// Rates are throughput values in bytes per second.
type Rates struct {
	NetRx, NetTx, BlkRead, BlkWrite float64
}

// RatesBetween computes per-second rates from two consecutive samples.
// A counter that went backwards (the container restarted) yields 0 for that
// counter, and a non-positive time interval yields all zeros.
func RatesBetween(prev, cur StatsSample) Rates {
	dt := cur.At.Sub(prev.At).Seconds()
	if dt <= 0 {
		return Rates{}
	}
	rate := func(p, c uint64) float64 {
		if c < p {
			return 0
		}
		return float64(c-p) / dt
	}
	return Rates{
		NetRx:    rate(prev.NetRxBytes, cur.NetRxBytes),
		NetTx:    rate(prev.NetTxBytes, cur.NetTxBytes),
		BlkRead:  rate(prev.BlkReadBytes, cur.BlkReadBytes),
		BlkWrite: rate(prev.BlkWriteBytes, cur.BlkWriteBytes),
	}
}

// Ring is a fixed-capacity buffer that keeps the most recent values; the
// panel uses it as the sliding window behind each sparkline.
type Ring[T any] struct {
	buf   []T
	start int // index of the oldest value
	n     int // number of stored values
}

// NewRing creates a ring holding at most capacity values. A capacity below 1
// is treated as 1.
func NewRing[T any](capacity int) *Ring[T] {
	if capacity < 1 {
		capacity = 1
	}
	return &Ring[T]{buf: make([]T, capacity)}
}

// Push appends v, dropping the oldest value when the ring is full.
func (r *Ring[T]) Push(v T) {
	if r.n < len(r.buf) {
		r.buf[(r.start+r.n)%len(r.buf)] = v
		r.n++
		return
	}
	r.buf[r.start] = v
	r.start = (r.start + 1) % len(r.buf)
}

// Len returns the number of stored values.
func (r *Ring[T]) Len() int { return r.n }

// Last returns the newest value, or false when the ring is empty.
func (r *Ring[T]) Last() (T, bool) {
	var zero T
	if r.n == 0 {
		return zero, false
	}
	return r.buf[(r.start+r.n-1)%len(r.buf)], true
}

// Values returns a fresh copy of the stored values, oldest first.
func (r *Ring[T]) Values() []T {
	out := make([]T, r.n)
	for i := range out {
		out[i] = r.buf[(r.start+i)%len(r.buf)]
	}
	return out
}
