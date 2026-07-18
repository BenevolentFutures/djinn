// touchcal — Djinn Phase 5 touch calibration. Draws four numbered corner targets
// (plus center) and logs raw ILI2117 coordinates as they are tapped, so we can
// derive the touch->landscape mapping (scale, offset, axis swap/flip).
//
// The caller stops engine.service first. Reports EVIOCGABS ranges up front (no
// tap needed), then streams one line per press/release with raw MT and ABS
// coordinates.
//
// Build: CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o djinn-touchcal ./cmd/touchcal
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"

	"djinn/deck/fb"
)

const (
	evSyn = 0x00
	evKey = 0x01
	evAbs = 0x03

	absX          = 0x00
	absY          = 0x01
	absMTPosX     = 0x35
	absMTPosY     = 0x36
	absMTTracking = 0x39
	btnTouch      = 0x14a
)

func eviocgabs(abs uint32) uintptr {
	const iocRead = 2
	const size = 24 // struct input_absinfo = 6x s32
	return (iocRead << 30) | (size << 16) | ('E' << 8) | uintptr(0x40+abs)
}

func absinfo(fd uintptr, abs uint32) (min, max int32, ok bool) {
	var buf [24]byte
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, eviocgabs(abs), uintptr(unsafe.Pointer(&buf[0])))
	if e != 0 {
		return 0, 0, false
	}
	min = int32(binary.LittleEndian.Uint32(buf[4:]))
	max = int32(binary.LittleEndian.Uint32(buf[8:]))
	return min, max, true
}

func drawTarget(b *fb.FB, cx, cy int, label string, col uint32) {
	const r = 46
	b.FillRect(cx-r, cy-4, 2*r, 8, col) // horizontal bar
	b.FillRect(cx-4, cy-r, 8, 2*r, col) // vertical bar
	lx := min(max(cx-15, 4), b.W-40)
	ly := min(max(cy-r-55, 4), b.H-50)
	b.Text(label, lx, ly, 6, col)
}

func main() {
	hold := flag.Int("hold", 45, "seconds to run")
	dev := flag.String("dev", "/dev/input/event0", "touch input device")
	raw := flag.Bool("raw", false, "dump every raw event (protocol discovery)")
	flag.Parse()

	b, err := fb.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fb open:", err)
		os.Exit(1)
	}
	defer b.Close()

	b.Clear(fb.RGB(15, 16, 22))
	m := 70
	white := fb.RGB(235, 235, 235)
	drawTarget(b, m, m, "1", fb.RGB(230, 60, 60))            // TL
	drawTarget(b, b.W-m, m, "2", fb.RGB(60, 210, 90))        // TR
	drawTarget(b, m, b.H-m, "3", fb.RGB(70, 120, 240))       // BL
	drawTarget(b, b.W-m, b.H-m, "4", white)                  // BR
	drawTarget(b, b.W/2, b.H/2, "5", fb.RGB(240, 210, 30))   // center
	b.Text("TAP 1 2 3 4 5 IN ORDER", b.W/2-fb.TextWidth("TAP 1 2 3 4 5 IN ORDER", 4)/2, m+40, 4, white)
	b.Present() // fb is double-buffered — blit the finished frame

	f, err := os.OpenFile(*dev, os.O_RDONLY, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open input:", err)
		os.Exit(1)
	}
	defer f.Close()

	fmt.Printf("landscape %dx%d\n", b.W, b.H)
	for _, a := range []struct {
		name string
		code uint32
	}{{"ABS_X", absX}, {"ABS_Y", absY}, {"MT_X", absMTPosX}, {"MT_Y", absMTPosY}} {
		if lo, hi, ok := absinfo(f.Fd(), a.code); ok {
			fmt.Printf("range %-6s min=%d max=%d\n", a.name, lo, hi)
		}
	}
	fmt.Println("--- taps ---")

	deadline := time.Now().Add(time.Duration(*hold) * time.Second)
	// os.File has no read deadline on a char device; close it after the hold to
	// unblock the final Read.
	go func() { time.Sleep(time.Duration(*hold) * time.Second); f.Close() }()

	var mtX, mtY, aX, aY int32 = -1, -1, -1, -1
	down := false
	nEvents := 0
	var ev [16]byte
	for time.Now().Before(deadline) {
		if _, err := f.Read(ev[:]); err != nil {
			break
		}
		typ := binary.LittleEndian.Uint16(ev[8:])
		code := binary.LittleEndian.Uint16(ev[10:])
		val := int32(binary.LittleEndian.Uint32(ev[12:]))
		if *raw {
			nEvents++
			// skip SYN_REPORT (type0 code0) to cut noise, show everything else
			if !(typ == evSyn && code == 0) {
				fmt.Printf("EV type=%d code=0x%02x val=%d\n", typ, code, val)
			}
			continue
		}
		switch typ {
		case evAbs:
			switch code {
			case absMTPosX:
				mtX = val
			case absMTPosY:
				mtY = val
			case absX:
				aX = val
			case absY:
				aY = val
			case absMTTracking:
				if val >= 0 && !down {
					down = true
					fmt.Printf("DOWN mt=(%d,%d) abs=(%d,%d)\n", mtX, mtY, aX, aY)
				} else if val < 0 && down {
					down = false
					fmt.Printf("UP   mt=(%d,%d) abs=(%d,%d)\n", mtX, mtY, aX, aY)
				}
			}
		case evKey:
			if code == btnTouch {
				if val == 1 {
					down = true
					fmt.Printf("DOWN mt=(%d,%d) abs=(%d,%d)\n", mtX, mtY, aX, aY)
				} else {
					down = false
					fmt.Printf("UP   mt=(%d,%d) abs=(%d,%d)\n", mtX, mtY, aX, aY)
				}
			}
		case evSyn:
			// frame boundary; coordinates already latched
		}
	}
	fmt.Printf("done (%d events)\n", nEvents)
}
