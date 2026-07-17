// Command alat probes the JP11 codec's achievable low-latency window.
//
// For each candidate (period, buffer) frame size it opens the playback PCM at
// the codec's native 4ch S32_LE @ 44100, plays a short tone in a tight
// blocking-write loop, and counts underruns (a Write returning EPIPE). It
// reports the smallest buffer that runs clean — the round-trip latency floor
// for a real-time audio thread on this deck.
//
// Engine owns the PCM exclusively, so stop engine.service first. Run under RT
// scheduling for the true floor:  chrt -f 80 ./alat
//
//	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o alat ./cmd/alat
package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"time"

	"github.com/yobert/alsa"
)

func main() {
	secs := flag.Float64("secs", 2.0, "seconds to play per candidate")
	amp := flag.Float64("amp", 0.05, "amplitude 0..1 (low: this is a stress test, not a listen test)")
	flag.Parse()

	// (period, buffer) candidates, smallest first. buffer = 2*period (double buffer).
	cands := [][2]int{
		{64, 128}, {96, 192}, {128, 256}, {192, 384},
		{256, 512}, {384, 768}, {512, 1024}, {1024, 2048},
	}

	fmt.Printf("%-14s %-10s %-10s %-8s %-10s %s\n", "req(p/b)", "got_p", "got_b", "lat_ms", "underruns", "verdict")
	for _, c := range cands {
		probe(c[0], c[1], *secs, *amp)
	}
}

func probe(reqPeriod, reqBuffer int, secs, amp float64) {
	dev, err := openJP11()
	if err != nil {
		fmt.Printf("%-14s open: %v\n", fmt.Sprintf("%d/%d", reqPeriod, reqBuffer), err)
		return
	}
	defer dev.Close()

	channels, _ := dev.NegotiateChannels(4)
	rate, _ := dev.NegotiateRate(44100)
	format, err := dev.NegotiateFormat(alsa.S32_LE)
	if err != nil {
		fmt.Printf("%-14s format: %v\n", fmt.Sprintf("%d/%d", reqPeriod, reqBuffer), err)
		return
	}
	gotPeriod, err := dev.NegotiatePeriodSize(reqPeriod)
	if err != nil {
		fmt.Printf("%-14s period: %v\n", fmt.Sprintf("%d/%d", reqPeriod, reqBuffer), err)
		return
	}
	gotBuffer, err := dev.NegotiateBufferSize(reqBuffer)
	if err != nil {
		fmt.Printf("%-14s buffer: %v\n", fmt.Sprintf("%d/%d", reqPeriod, reqBuffer), err)
		return
	}
	if err := dev.Prepare(); err != nil {
		fmt.Printf("%-14s prepare: %v\n", fmt.Sprintf("%d/%d", reqPeriod, reqBuffer), err)
		return
	}
	_ = format
	_ = rate

	const bps = 4
	frameBytes := channels * bps
	buf := make([]byte, gotPeriod*frameBytes)
	step := 2 * math.Pi * 440.0 / float64(rate)
	phase := 0.0
	total := int(float64(rate) * secs)
	underruns := 0
	start := time.Now()
	for written := 0; written < total; {
		n := gotPeriod
		if r := total - written; r < n {
			n = r
		}
		for i := 0; i < n; i++ {
			v := int32(math.Sin(phase) * amp * 2147483647.0)
			phase += step
			if phase > 2*math.Pi {
				phase -= 2 * math.Pi
			}
			for c := 0; c < channels; c++ {
				off := (i*channels + c) * bps
				buf[off] = byte(v)
				buf[off+1] = byte(v >> 8)
				buf[off+2] = byte(v >> 16)
				buf[off+3] = byte(v >> 24)
			}
		}
		if err := dev.Write(buf[:n*frameBytes], n); err != nil {
			underruns++
			// re-prepare after XRUN and continue
			_ = dev.Prepare()
		}
		written += n
	}
	elapsed := time.Since(start)
	latMs := float64(gotBuffer) / float64(rate) * 1000.0
	verdict := "CLEAN"
	if underruns > 0 {
		verdict = fmt.Sprintf("XRUN(%d)", underruns)
	}
	// sanity: elapsed should be ~secs; large drift means the clock isn't real-time
	drift := elapsed.Seconds() - secs
	fmt.Printf("%-14s %-10d %-10d %-8.2f %-10d %s  (drift %+.2fs)\n",
		fmt.Sprintf("%d/%d", reqPeriod, reqBuffer), gotPeriod, gotBuffer, latMs, underruns, verdict, drift)
}

func openJP11() (*alsa.Device, error) {
	cards, err := alsa.OpenCards()
	if err != nil {
		return nil, err
	}
	for _, c := range cards {
		devs, err := c.Devices()
		if err != nil {
			continue
		}
		for _, d := range devs {
			if d.Play && d.Number == 0 && (c.Title == "JP11" || c.Number == 1) {
				if err := d.Open(); err != nil {
					return nil, err
				}
				return d, nil
			}
		}
	}
	return nil, fmt.Errorf("JP11 playback device not found")
}

var _ = os.Exit
