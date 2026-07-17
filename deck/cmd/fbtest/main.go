// fbtest — Djinn Phase 5 first-pixels proof. Paints a test pattern to /dev/fb0
// and holds it, so we can confirm we own the screen once engine.service is stopped.
//
// Draws four colored quadrants (TL red, TR green, BL blue, BR white) inside a
// yellow border. That single frame verifies three things at once:
//   - we can write arbitrary pixels to the panel,
//   - the pixel format (expected BGRX8888 -> red really looks red),
//   - the portrait(800x1280 buffer) -> landscape(display) rotation mapping.
//
// This program does NOT stop engine.service; the caller stops it first (engine
// is the DRM master and must release the display) and restarts it after.
//
// Build:  CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o djinn-fbtest ./cmd/fbtest
// Run:    ./djinn-fbtest -hold 20
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"
)

const (
	fbiogetVScreeninfo = 0x4600
	fbioputVScreeninfo = 0x4601
	fbiogetFScreeninfo = 0x4602
	fbiopanDisplay     = 0x4606
)

func ioctl(fd, req, arg uintptr) syscall.Errno {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	return errno
}

// bgrx packs an RGB triple into the panel's B off0 / G off8 / R off16 layout.
func bgrx(r, g, b uint8) uint32 {
	return uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

func main() {
	hold := flag.Int("hold", 20, "seconds to keep the pattern on screen")
	flag.Parse()

	f, err := os.OpenFile("/dev/fb0", os.O_RDWR, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open fb0:", err)
		os.Exit(1)
	}
	defer f.Close()
	fd := f.Fd()

	// var screeninfo: xres[0], yres[1], ... bits_per_pixel[6].
	var v [160]byte
	if e := ioctl(fd, fbiogetVScreeninfo, uintptr(unsafe.Pointer(&v[0]))); e != 0 {
		fmt.Fprintln(os.Stderr, "GET_VSCREENINFO:", e)
		os.Exit(1)
	}
	u := func(i int) uint32 { return binary.LittleEndian.Uint32(v[i*4:]) }
	xres, yres, bpp := u(0), u(1), u(6)

	// fix screeninfo: smem_len @20, line_length @44 (32-bit ARM, unsigned long = 4B).
	var fx [80]byte
	if e := ioctl(fd, fbiogetFScreeninfo, uintptr(unsafe.Pointer(&fx[0]))); e != 0 {
		fmt.Fprintln(os.Stderr, "GET_FSCREENINFO:", e)
		os.Exit(1)
	}
	smemLen := binary.LittleEndian.Uint32(fx[20:])
	stride := binary.LittleEndian.Uint32(fx[44:])
	if stride == 0 {
		stride = xres * bpp / 8
	}
	fmt.Printf("fb0 %dx%d @ %dbpp, stride=%d, smem_len=%d\n", xres, yres, bpp, stride, smemLen)

	// Make the visible frame the start of the buffer (engine may have left a pan offset).
	binary.LittleEndian.PutUint32(v[4*4:], 0) // xoffset
	binary.LittleEndian.PutUint32(v[5*4:], 0) // yoffset
	ioctl(fd, fbiopanDisplay, uintptr(unsafe.Pointer(&v[0])))
	ioctl(fd, fbioputVScreeninfo, uintptr(unsafe.Pointer(&v[0])))

	mapLen := int(smemLen)
	if mapLen < int(stride*yres) {
		mapLen = int(stride * yres)
	}
	mem, err := syscall.Mmap(int(fd), 0, mapLen, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mmap:", err)
		os.Exit(1)
	}
	defer syscall.Munmap(mem)

	const border = 6
	red := bgrx(220, 30, 30)
	green := bgrx(30, 200, 60)
	blue := bgrx(40, 90, 230)
	white := bgrx(240, 240, 240)
	yellow := bgrx(240, 210, 20)

	hx, hy := xres/2, yres/2
	for y := uint32(0); y < yres; y++ {
		row := y * stride
		for x := uint32(0); x < xres; x++ {
			var c uint32
			switch {
			case x < border || y < border || x >= xres-border || y >= yres-border:
				c = yellow
			case x < hx && y < hy:
				c = red
			case x >= hx && y < hy:
				c = green
			case x < hx && y >= hy:
				c = blue
			default:
				c = white
			}
			binary.LittleEndian.PutUint32(mem[row+x*4:], c)
		}
	}

	fmt.Printf("pattern painted (TL=red TR=green BL=blue BR=white, yellow border); holding %ds\n", *hold)
	time.Sleep(time.Duration(*hold) * time.Second)
	fmt.Println("done")
}
