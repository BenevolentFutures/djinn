// Command caprec captures from the JP11 codec's capture PCM (pcmC1D0c) to a
// raw S32_LE file, to test whether the capture path is an internal master
// loopback (would let us validate the play path digitally, no speakers).
//
//	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o caprec ./cmd/caprec
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"

	"github.com/yobert/alsa"
)

func main() {
	secs := flag.Float64("secs", 2.0, "capture seconds")
	out := flag.String("out", "/tmp/cap.raw", "output raw file")
	flag.Parse()

	dev, err := openJP11Cap()
	if err != nil {
		die(err)
	}
	defer dev.Close()

	ch, err := dev.NegotiateChannels(2)
	if err != nil {
		die(fmt.Errorf("channels: %w", err))
	}
	rate, err := dev.NegotiateRate(44100)
	if err != nil {
		die(fmt.Errorf("rate: %w", err))
	}
	format, err := dev.NegotiateFormat(alsa.S32_LE, alsa.S16_LE)
	if err != nil {
		die(fmt.Errorf("format: %w", err))
	}
	if _, err := dev.NegotiatePeriodSize(512); err != nil {
		die(fmt.Errorf("period: %w", err))
	}
	if _, err := dev.NegotiateBufferSize(1024); err != nil {
		die(fmt.Errorf("buffer: %w", err))
	}
	if err := dev.Prepare(); err != nil {
		die(fmt.Errorf("prepare: %w", err))
	}
	bytesPer := 4
	if format == alsa.S16_LE {
		bytesPer = 2
	}
	fmt.Fprintf(os.Stderr, "caprec: %dch %dHz %v -> %s (%.1fs)\n", ch, rate, format, *out, *secs)

	f, err := os.Create(*out)
	if err != nil {
		die(err)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	defer w.Flush()

	period := 512
	frameBytes := ch * bytesPer
	buf := make([]byte, period*frameBytes)
	total := int(float64(rate) * *secs)
	for got := 0; got < total; got += period {
		if err := dev.Read(buf); err != nil {
			die(fmt.Errorf("read: %w", err))
		}
		w.Write(buf)
	}
}

func openJP11Cap() (*alsa.Device, error) {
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
			if d.Record && d.Number == 0 && (c.Title == "JP11" || c.Number == 1) {
				if err := d.Open(); err != nil {
					return nil, err
				}
				return d, nil
			}
		}
	}
	return nil, fmt.Errorf("JP11 capture device not found")
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "caprec:", err)
	os.Exit(1)
}
