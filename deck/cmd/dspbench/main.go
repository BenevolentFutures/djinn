// Command dspbench measures single-core DSP throughput on the deck's RK3288
// (Cortex-A17 @ 1.608 GHz) for the operations a 2-deck player needs, and
// expresses each as a multiple of the real-time budget (how many simultaneous
// 44.1 kHz stereo streams one core can sustain doing only that op).
//
// It is PURE GO (no CGO/NEON intrinsics), so the numbers are a conservative
// FLOOR — hand-written NEON C would beat these by ~2-4x on the vectorizable
// kernels (biquad, resample, FFT butterflies).
//
//	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o dspbench ./cmd/dspbench
package main

import (
	"fmt"
	"math"
	"time"
)

const (
	sr        = 44100.0
	rtBudget  = 2 * 44100 // 2 decks, stereo == 4 mono streams... use per-stereo-deck below
	benchSecs = 1.5
)

func main() {
	fmt.Printf("dspbench :: RK3288 Cortex-A17, pure-Go (NEON-free floor)\n")
	fmt.Printf("real-time unit = one 44.1kHz mono stream = 44100 samples/s\n\n")
	fmt.Printf("%-28s %-16s %-12s %s\n", "kernel", "Msamp/s", "xRealtime", "note")

	benchBiquadCascade()
	benchResampleLinear()
	benchResampleSinc()
	benchFFT()
	benchMixGain()
}

// report prints throughput as mega-samples/sec and as a multiple of one
// mono real-time stream (44100 samp/s).
func report(name string, samples int, dur time.Duration, note string) {
	mps := float64(samples) / dur.Seconds() / 1e6
	xrt := (float64(samples) / dur.Seconds()) / 44100.0
	fmt.Printf("%-28s %-16.1f %-12.0f %s\n", name, mps, xrt, note)
}

// A biquad EQ cascade: 4 sections (typical 3-band EQ + filter) applied per sample.
func benchBiquadCascade() {
	const nSec = 4
	type bq struct{ b0, b1, b2, a1, a2, z1, z2 float32 }
	secs := make([]bq, nSec)
	for i := range secs {
		secs[i] = bq{b0: 1.0009, b1: -1.9, b2: 0.99, a1: -1.9, a2: 0.91}
	}
	n := 0
	deadline := time.Now().Add(time.Duration(benchSecs * float64(time.Second)))
	var acc float32
	x := float32(0.001)
	start := time.Now()
	for time.Now().Before(deadline) {
		for j := 0; j < 4096; j++ {
			s := x
			for k := range secs {
				b := &secs[k]
				y := b.b0*s + b.z1
				b.z1 = b.b1*s - b.a1*y + b.z2
				b.z2 = b.b2*s - b.a2*y
				s = y
			}
			acc += s
			x = -x
			n++
		}
	}
	report("biquad x4 cascade", n, time.Since(start), fmt.Sprintf("(sink %.3f)", acc))
}

func benchMixGain() {
	buf := make([]float32, 4096)
	for i := range buf {
		buf[i] = float32(math.Sin(float64(i) * 0.01))
	}
	n := 0
	var acc float32
	g0, g1 := float32(0.7), float32(0.5)
	start := time.Now()
	deadline := start.Add(time.Duration(benchSecs * float64(time.Second)))
	for time.Now().Before(deadline) {
		for i := 0; i < len(buf); i++ {
			acc += buf[i]*g0 + buf[i]*g1
			n++
		}
	}
	report("mix+gain (2->1)", n, time.Since(start), fmt.Sprintf("(sink %.2f)", acc))
}

// Linear-interpolation resampler (cheap pitch/tempo without keylock).
func benchResampleLinear() {
	in := make([]float32, 8192)
	for i := range in {
		in[i] = float32(math.Sin(float64(i) * 0.02))
	}
	ratio := 1.0293 // ~ +5% pitch
	n := 0
	var acc float32
	start := time.Now()
	deadline := start.Add(time.Duration(benchSecs * float64(time.Second)))
	for time.Now().Before(deadline) {
		pos := 0.0
		for pos < float64(len(in)-1) {
			i := int(pos)
			frac := float32(pos - float64(i))
			acc += in[i]*(1-frac) + in[i+1]*frac
			pos += ratio
			n++
		}
	}
	report("resample linear", n, time.Since(start), fmt.Sprintf("(sink %.2f)", acc))
}

// Windowed-sinc resampler (quality pitch; 32-tap). This is the realistic cost
// of good SRC.
func benchResampleSinc() {
	const taps = 32
	in := make([]float32, 8192)
	for i := range in {
		in[i] = float32(math.Sin(float64(i) * 0.02))
	}
	// precompute a sinc kernel
	kern := make([]float32, taps)
	for i := range kern {
		x := float64(i-taps/2) + 0.3
		if x == 0 {
			kern[i] = 1
		} else {
			kern[i] = float32(math.Sin(math.Pi*x) / (math.Pi * x) * (0.5 + 0.5*math.Cos(math.Pi*float64(i-taps/2)/(taps/2))))
		}
	}
	n := 0
	var acc float32
	start := time.Now()
	deadline := start.Add(time.Duration(benchSecs * float64(time.Second)))
	for time.Now().Before(deadline) {
		for pos := taps; pos < len(in)-taps; pos++ {
			var s float32
			for k := 0; k < taps; k++ {
				s += in[pos-taps/2+k] * kern[k]
			}
			acc += s
			n++
		}
	}
	report("resample sinc-32", n, time.Since(start), fmt.Sprintf("(sink %.2f)", acc))
}

// Radix-2 iterative FFT, size 1024 (STFT window for phase-vocoder keylock).
// Reports throughput in samples/s (windows*1024) so xRealtime is directly the
// number of stereo keylock streams a core could feed for the FFT stage alone.
func benchFFT() {
	const N = 1024
	re := make([]float32, N)
	im := make([]float32, N)
	for i := range re {
		re[i] = float32(math.Sin(float64(i) * 0.05))
	}
	// bit-reversal + twiddle tables
	rev := make([]int, N)
	for i := 0; i < N; i++ {
		r, x := 0, i
		for b := 0; b < 10; b++ {
			r = (r << 1) | (x & 1)
			x >>= 1
		}
		rev[i] = r
	}
	windows := 0
	start := time.Now()
	deadline := start.Add(time.Duration(benchSecs * float64(time.Second)))
	for time.Now().Before(deadline) {
		var wr, wi [N]float32
		for i := 0; i < N; i++ {
			wr[i] = re[rev[i]]
			wi[i] = im[rev[i]]
		}
		for size := 2; size <= N; size <<= 1 {
			ang := -2 * math.Pi / float64(size)
			wstepR := float32(math.Cos(ang))
			wstepI := float32(math.Sin(ang))
			for start2 := 0; start2 < N; start2 += size {
				var curR, curI float32 = 1, 0
				for k := 0; k < size/2; k++ {
					i0 := start2 + k
					i1 := i0 + size/2
					tr := curR*wr[i1] - curI*wi[i1]
					ti := curR*wi[i1] + curI*wr[i1]
					wr[i1] = wr[i0] - tr
					wi[i1] = wi[i0] - ti
					wr[i0] += tr
					wi[i0] += ti
					curR, curI = curR*wstepR-curI*wstepI, curR*wstepI+curI*wstepR
				}
			}
		}
		windows++
	}
	report("FFT-1024 (keylock STFT)", windows*N, time.Since(start), fmt.Sprintf("%d win/s", int(float64(windows)/time.Since(start).Seconds())))
}
