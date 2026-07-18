// touchpaint — Djinn Phase 5 touch validation. Paints a bright disc wherever the
// finger touches, using fb.MapTouch to convert raw ILI2117 samples to landscape
// coordinates. If the mapping is right, the strokes track the finger exactly.
//
// It also draws three fixed reference rings (TL, center, BR); tapping on a ring
// and landing the disc on it is a visible correctness check for the webcam, and
// each press prints raw + mapped + nearest-ref error for a software check.
//
// Build: CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o djinn-touchpaint ./cmd/touchpaint
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"time"

	"djinn/deck/fb"
)

const (
	evKey         = 0x01
	evAbs         = 0x03
	absX          = 0x00
	absY          = 0x01
	absMTPosX     = 0x35
	absMTPosY     = 0x36
	absMTTracking = 0x39
	btnTouch      = 0x14a
)

func main() {
	hold := flag.Int("hold", 30, "seconds to run")
	dev := flag.String("dev", "/dev/input/event0", "touch input device")
	flag.Parse()

	b, err := fb.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fb open:", err)
		os.Exit(1)
	}
	defer b.Close()
	b.Clear(fb.RGB(12, 14, 20))
	b.Text("DRAW WITH FINGER", b.W/2-fb.TextWidth("DRAW WITH FINGER", 4)/2, 24, 4, fb.RGB(120, 130, 150))

	// fixed reference rings at known landscape points
	type ref struct{ x, y int }
	refs := []ref{{80, 80}, {b.W / 2, b.H / 2}, {b.W - 80, b.H - 80}}
	for _, r := range refs {
		b.FillCircle(r.x, r.y, 26, fb.RGB(60, 66, 84))
		b.FillCircle(r.x, r.y, 18, fb.RGB(12, 14, 20))
	}
	b.Present() // fb is double-buffered — blit the finished frame

	f, err := os.OpenFile(*dev, os.O_RDONLY, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open input:", err)
		os.Exit(1)
	}
	defer f.Close()
	go func() { time.Sleep(time.Duration(*hold) * time.Second); f.Close() }()

	var mtX, mtY int = -1, -1
	down := false
	deadline := time.Now().Add(time.Duration(*hold) * time.Second)
	var ev [16]byte
	for time.Now().Before(deadline) {
		if _, err := f.Read(ev[:]); err != nil {
			break
		}
		typ := binary.LittleEndian.Uint16(ev[8:])
		code := binary.LittleEndian.Uint16(ev[10:])
		val := int32(binary.LittleEndian.Uint32(ev[12:]))
		switch typ {
		case evAbs:
			switch code {
			case absMTPosX, absX:
				mtX = int(val)
			case absMTPosY, absY:
				mtY = int(val)
			case absMTTracking:
				down = val >= 0
			}
		case evKey:
			if code == btnTouch {
				down = val == 1
				if down && mtX >= 0 {
					px, py := b.MapTouch(mtX, mtY)
					// nearest reference + error
					best, bd := -1, 1<<30
					for i, r := range refs {
						d := (r.x-px)*(r.x-px) + (r.y-py)*(r.y-py)
						if d < bd {
							bd, best = d, i
						}
					}
					fmt.Printf("TAP raw=(%d,%d) -> screen=(%d,%d)  nearest ref#%d err=%dpx\n",
						mtX, mtY, px, py, best, isqrt(bd))
				}
			}
		}
		if down && mtX >= 0 && mtY >= 0 {
			px, py := b.MapTouch(mtX, mtY)
			b.FillCircle(px, py, 9, fb.RGB(60, 220, 255))
			b.Present() // show each dab live
		}
	}
	fmt.Println("done")
}

func isqrt(n int) int {
	if n <= 0 {
		return 0
	}
	x := n
	y := (x + 1) / 2
	for y < x {
		x = y
		y = (x + n/x) / 2
	}
	return x
}
