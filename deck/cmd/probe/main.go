// probe — Djinn Phase 5 read-only substrate check, meant to run ON the deck.
// Confirms the framebuffer geometry and identifies the touch input device.
// Writes NOTHING to the framebuffer and does not touch engine.service.
//
// Build (on the Mac):
//   CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o djinn-probe ./cmd/probe
//
// Run (on the deck):
//   ./djinn-probe            # one-shot: fb geometry + input identity
//   ./djinn-probe -watch     # also stream touch events (tap the screen to see them)
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// ioctl request numbers.
const fbiogetVScreeninfo = 0x4600

// eviocgname(len) = _IOC(_IOC_READ, 'E', 0x06, len)
func eviocgname(length uintptr) uintptr {
	const iocRead = 2
	return (iocRead << 30) | (length << 16) | ('E' << 8) | 0x06
}

func ioctl(fd, req, arg uintptr) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	if errno != 0 {
		return errno
	}
	return nil
}

func probeFramebuffer(path string) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		fmt.Printf("  %s: open failed: %v\n", path, err)
		return
	}
	defer f.Close()
	// fb_var_screeninfo: first fields are u32 xres, yres, xres_virtual,
	// yres_virtual, xoffset, yoffset, bits_per_pixel, grayscale, then the
	// red/green/blue/transp bitfields (3 u32 each).
	var buf [160]byte
	if err := ioctl(f.Fd(), fbiogetVScreeninfo, uintptr(unsafe.Pointer(&buf[0]))); err != nil {
		fmt.Printf("  %s: FBIOGET_VSCREENINFO failed: %v\n", path, err)
		return
	}
	u := func(i int) uint32 { return binary.LittleEndian.Uint32(buf[i*4:]) }
	xres, yres := u(0), u(1)
	bpp := u(6)
	rOff, rLen := u(8), u(9)
	gOff, gLen := u(11), u(12)
	bOff, bLen := u(14), u(15)
	tOff, tLen := u(17), u(18)
	fmt.Printf("  %s: %dx%d @ %dbpp\n", path, xres, yres, bpp)
	fmt.Printf("    R off=%d len=%d  G off=%d len=%d  B off=%d len=%d  A off=%d len=%d\n",
		rOff, rLen, gOff, gLen, bOff, bLen, tOff, tLen)
	fmt.Printf("    -> %d bytes/frame, stride %d\n", xres*yres*bpp/8, xres*bpp/8)
}

func inputName(path string) string {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return fmt.Sprintf("(open failed: %v)", err)
	}
	defer f.Close()
	var name [256]byte
	if err := ioctl(f.Fd(), eviocgname(256), uintptr(unsafe.Pointer(&name[0]))); err != nil {
		return fmt.Sprintf("(EVIOCGNAME failed: %v)", err)
	}
	n := 0
	for n < len(name) && name[n] != 0 {
		n++
	}
	return string(name[:n])
}

func watchTouch(path string) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		fmt.Printf("watch: open %s failed: %v\n", path, err)
		return
	}
	defer f.Close()
	fmt.Printf("watching %s (%s) — tap the screen, Ctrl-C to stop\n", path, inputName(path))
	// input_event on 32-bit ARM: sec(4) usec(4) type(2) code(2) value(4) = 16 bytes.
	var ev [16]byte
	for {
		if _, err := f.Read(ev[:]); err != nil {
			fmt.Printf("read error: %v\n", err)
			return
		}
		typ := binary.LittleEndian.Uint16(ev[8:])
		code := binary.LittleEndian.Uint16(ev[10:])
		val := int32(binary.LittleEndian.Uint32(ev[12:]))
		switch typ {
		case 0: // EV_SYN
			// frame boundary; keep output terse
		case 1: // EV_KEY
			fmt.Printf("KEY  code=0x%x val=%d\n", code, val)
		case 3: // EV_ABS
			label := map[uint16]string{0x35: "MT_X", 0x36: "MT_Y", 0x00: "X", 0x01: "Y", 0x39: "MT_TRACKING_ID"}[code]
			if label == "" {
				label = fmt.Sprintf("code0x%x", code)
			}
			fmt.Printf("ABS  %-14s val=%d\n", label, val)
		}
	}
}

func main() {
	watch := flag.Bool("watch", false, "stream touch events from event0")
	dev := flag.String("dev", "/dev/input/event0", "input device to identify/watch")
	flag.Parse()

	host, _ := os.Hostname()
	fmt.Printf("djinn-probe on %s (%s/%s)\n", host, os.Getenv("GOARCH_INFO"), "linux-arm")

	if *watch {
		watchTouch(*dev)
		return
	}

	fmt.Println("framebuffer:")
	probeFramebuffer("/dev/fb0")

	fmt.Println("input devices:")
	for _, p := range []string{"/dev/input/event0", "/dev/input/event1"} {
		fmt.Printf("  %s: %q\n", p, inputName(p))
	}
	fmt.Println("(read-only; engine untouched)")
}
