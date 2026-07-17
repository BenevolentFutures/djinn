// Command tone plays a sine tone out the deck's audio codec (card "JP11",
// pcmC1D0p) using a pure-Go ALSA path — no aplay/libasound on the device.
//
// The codec is 4-channel S32_LE @ 44100. Drive one channel at a time (-chan)
// to map which codec channel feeds which physical output (Master L/R, Cue/
// headphones, Booth). Engine owns the PCM exclusively, so stop engine.service
// first (takeover model, same as /dev/fb0).
//
//	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o tone ./cmd/tone
package main

import (
	"flag"
	"fmt"
	"math"
	"os"

	"github.com/yobert/alsa"
)

func main() {
	ch := flag.Int("chan", -1, "codec channel to drive: 0-3, or -1 for all")
	freq := flag.Float64("freq", 440, "tone frequency (Hz)")
	secs := flag.Float64("secs", 2.0, "duration (seconds)")
	amp := flag.Float64("amp", 0.30, "amplitude 0.0-1.0")
	flag.Parse()

	dev, err := openJP11()
	if err != nil {
		die(err)
	}
	defer dev.Close()

	channels, err := dev.NegotiateChannels(4)
	if err != nil {
		die(fmt.Errorf("channels: %w", err))
	}
	rate, err := dev.NegotiateRate(44100)
	if err != nil {
		die(fmt.Errorf("rate: %w", err))
	}
	format, err := dev.NegotiateFormat(alsa.S32_LE)
	if err != nil {
		die(fmt.Errorf("format: %w", err))
	}
	period, err := dev.NegotiatePeriodSize(512)
	if err != nil {
		die(fmt.Errorf("period: %w", err))
	}
	if _, err := dev.NegotiateBufferSize(1024); err != nil {
		die(fmt.Errorf("buffer: %w", err))
	}
	if err := dev.Prepare(); err != nil {
		die(fmt.Errorf("prepare: %w", err))
	}

	fmt.Fprintf(os.Stderr, "tone: JP11 %dch %dHz %v  chan=%d %.1fs %.0fHz amp=%.2f\n",
		channels, rate, format, *ch, *secs, *freq, *amp)

	const bytesPerSample = 4 // S32_LE
	frameBytes := channels * bytesPerSample
	total := int(float64(rate) * *secs)
	buf := make([]byte, period*frameBytes)
	step := 2 * math.Pi * *freq / float64(rate)
	phase := 0.0

	for written := 0; written < total; {
		n := period
		if r := total - written; r < n {
			n = r
		}
		for i := 0; i < n; i++ {
			v := int32(math.Sin(phase) * *amp * 2147483647.0)
			phase += step
			if phase > 2*math.Pi {
				phase -= 2 * math.Pi
			}
			for c := 0; c < channels; c++ {
				var s int32
				if *ch < 0 || c == *ch {
					s = v
				}
				off := (i*channels + c) * bytesPerSample
				buf[off] = byte(s)
				buf[off+1] = byte(s >> 8)
				buf[off+2] = byte(s >> 16)
				buf[off+3] = byte(s >> 24)
			}
		}
		if err := dev.Write(buf[:n*frameBytes], n); err != nil {
			die(fmt.Errorf("write: %w", err))
		}
		written += n
	}
}

// openJP11 finds and opens the JP11 codec's playback device (card 1, pcm 0).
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
	return nil, fmt.Errorf("JP11 playback device (card1 pcm0p) not found")
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "tone:", err)
	os.Exit(1)
}
