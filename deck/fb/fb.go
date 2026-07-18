// Package fb is Djinn's framebuffer drawing layer for the Prime Go panel.
//
// The panel's scanout buffer is portrait 800x1280 @ 32bpp BGRX, but it is
// mounted so the display reads as landscape rotated 90° clockwise from the
// buffer. Verified 2026-07-17: buffer top-left appeared at physical top-right.
//
// This package exposes an UPRIGHT LANDSCAPE canvas (W x H, here 1280x800) and
// maps every draw into the portrait buffer with:
//
//	bx = py
//	by = (bufH-1) - px
//
// so callers think purely in landscape coordinates (0,0 = physical top-left).
package fb

import (
	"encoding/binary"
	"math"
	"os"
	"syscall"
	"unsafe"
)

const (
	fbiogetVScreeninfo = 0x4600
	fbioputVScreeninfo = 0x4601
	fbiogetFScreeninfo = 0x4602
	fbiopanDisplay     = 0x4606
)

// FB is an open, mmap'd framebuffer presenting a landscape canvas.
//
// Double-buffered: every draw lands in the off-screen `back` slice; Present()
// blits `back` → the scanned-out `mem` in one shot. Callers draw a whole frame
// then Present() once, so the panel only ever jumps from complete-old-frame to
// complete-new-frame — the display never scans out a half-cleared buffer, which
// is what caused the visible flicker when drawing straight to `mem`.
type FB struct {
	f      *os.File
	mem    []byte // scanned-out framebuffer (mmap of /dev/fb0) — write only via Present
	back   []byte // off-screen draw target, same layout/length as mem
	bufW   uint32 // portrait buffer width  (xres, 800)
	bufH   uint32 // portrait buffer height (yres, 1280)
	stride uint32 // bytes per buffer row
	W, H   int    // landscape canvas size (1280, 800)
}

func ioctl(fd, req, arg uintptr) syscall.Errno {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	return e
}

// Open maps /dev/fb0 and returns a landscape canvas. The caller must have
// stopped engine.service first (it is the DRM master).
func Open() (*FB, error) {
	f, err := os.OpenFile("/dev/fb0", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	var v [160]byte
	if e := ioctl(f.Fd(), fbiogetVScreeninfo, uintptr(unsafe.Pointer(&v[0]))); e != 0 {
		f.Close()
		return nil, e
	}
	bufW := binary.LittleEndian.Uint32(v[0:])
	bufH := binary.LittleEndian.Uint32(v[4:])

	var fx [80]byte
	if e := ioctl(f.Fd(), fbiogetFScreeninfo, uintptr(unsafe.Pointer(&fx[0]))); e != 0 {
		f.Close()
		return nil, e
	}
	smemLen := binary.LittleEndian.Uint32(fx[20:])
	stride := binary.LittleEndian.Uint32(fx[44:])
	if stride == 0 {
		stride = bufW * 4
	}

	// Make the visible frame the buffer start (engine may leave a pan offset).
	binary.LittleEndian.PutUint32(v[16:], 0) // xoffset
	binary.LittleEndian.PutUint32(v[20:], 0) // yoffset
	ioctl(f.Fd(), fbiopanDisplay, uintptr(unsafe.Pointer(&v[0])))
	ioctl(f.Fd(), fbioputVScreeninfo, uintptr(unsafe.Pointer(&v[0])))

	mapLen := int(smemLen)
	if min := int(stride * bufH); mapLen < min {
		mapLen = min
	}
	mem, err := syscall.Mmap(int(f.Fd()), 0, mapLen, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		f.Close()
		return nil, err
	}
	// Seed the back buffer with whatever's currently on screen so the first
	// Present() after a partial draw never shows uninitialized garbage.
	back := make([]byte, len(mem))
	copy(back, mem)
	return &FB{
		f: f, mem: mem, back: back, bufW: bufW, bufH: bufH, stride: stride,
		W: int(bufH), H: int(bufW), // landscape = swapped
	}, nil
}

// Present blits the off-screen back buffer to the scanned-out framebuffer in one
// pass. Call once per complete frame. A single linear copy is fast (~a few ms for
// the whole panel) and, unlike clear-then-draw straight to mem, never leaves a
// blank/partial frame visible.
//
// This copy can leave a brief sub-frame tear seam (scanout reading mem mid-copy).
// FUTURE (page-flip / true double-buffer): if the driver allows yres_virtual =
// 2*yres, allocate a second frame in the mmap, draw to the hidden half, and
// FBIOPAN_DISPLAY here instead of copying — an atomic, vsync'd swap with zero
// seam. The pan ioctl is already wired in Open(). Blit is the portable fallback.
func (b *FB) Present() { copy(b.mem, b.back) }

func (b *FB) Close() {
	syscall.Munmap(b.mem)
	b.f.Close()
}

// RGB packs to the panel's BGRX layout (B off0, G off8, R off16).
func RGB(r, g, b uint8) uint32 { return uint32(r)<<16 | uint32(g)<<8 | uint32(b) }

// Set writes one pixel in landscape coordinates (0,0 = physical top-left).
// Draws into the off-screen back buffer; call Present() to make it visible.
func (b *FB) Set(px, py int, c uint32) {
	if px < 0 || py < 0 || px >= b.W || py >= b.H {
		return
	}
	bx := uint32(py)
	by := b.bufH - 1 - uint32(px)
	off := by*b.stride + bx*4
	binary.LittleEndian.PutUint32(b.back[off:], c)
}

// Clear fills the whole canvas.
func (b *FB) Clear(c uint32) { b.FillRect(0, 0, b.W, b.H, c) }

// FillRect fills a landscape rectangle.
func (b *FB) FillRect(x, y, w, h int, c uint32) {
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			b.Set(xx, yy, c)
		}
	}
}

// glyphs: 5x7 bitmaps, 7 rows, low 5 bits = columns (bit4 leftmost).
var glyphs = map[rune][7]byte{
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1E},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G': {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0F},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x1F},
	'J': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x14, 0x08},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x19, 0x15, 0x13, 0x13, 0x11},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'Q': {0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F},
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1F},
	'3': {0x1F, 0x02, 0x04, 0x02, 0x01, 0x11, 0x0E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C},
	' ': {0, 0, 0, 0, 0, 0, 0},
	'-': {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	'+': {0x00, 0x04, 0x04, 0x1F, 0x04, 0x04, 0x00},
	'/': {0x01, 0x02, 0x02, 0x04, 0x08, 0x08, 0x10},
	'.': {0x00, 0x00, 0x00, 0x00, 0x00, 0x0C, 0x0C},
	// directional arrows (used for the nav cross)
	'←': {0x00, 0x04, 0x08, 0x1F, 0x08, 0x04, 0x00}, // ←
	'↑': {0x04, 0x0E, 0x15, 0x04, 0x04, 0x04, 0x04}, // ↑
	'→': {0x00, 0x04, 0x02, 0x1F, 0x02, 0x04, 0x00}, // →
	'↓': {0x04, 0x04, 0x04, 0x04, 0x15, 0x0E, 0x04}, // ↓
}

// TouchRawMax is the ILI2117 reported ABS range maximum (min=0, max=2048) on
// both axes, for /dev/input/event0. Verified 2026-07-17.
const TouchRawMax = 2048

// MapTouch converts a raw ILI2117 (rawX,rawY) sample into landscape screen
// coordinates. The touch axes are bonded to the panel's native portrait glass,
// rotated/flipped from the display; this mapping was fit from corner taps:
//
//	px = W * (RawMax - rawY) / RawMax
//	py = H * rawX / RawMax
func (b *FB) MapTouch(rawX, rawY int) (px, py int) {
	px = b.W * (TouchRawMax - rawY) / TouchRawMax
	py = b.H * rawX / TouchRawMax
	if px < 0 {
		px = 0
	} else if px >= b.W {
		px = b.W - 1
	}
	if py < 0 {
		py = 0
	} else if py >= b.H {
		py = b.H - 1
	}
	return px, py
}

// RRectFill fills a rectangle with circular corners of radius r (clamped to
// min(w,h)/2), drawn as per-row inset spans — the primitive behind capsule /
// cartouche shapes. r = 0 degenerates to FillRect.
func (b *FB) RRectFill(x, y, w, h, r int, c uint32) {
	if w <= 0 || h <= 0 {
		return
	}
	if m := w / 2; r > m {
		r = m
	}
	if m := h / 2; r > m {
		r = m
	}
	for yy := 0; yy < h; yy++ {
		ins := 0
		d := -1
		if yy < r {
			d = r - 1 - yy
		} else if yy >= h-r {
			d = yy - (h - r)
		}
		if d >= 0 {
			f := float64(d) + 0.5
			ins = r - int(math.Round(math.Sqrt(float64(r*r)-f*f)))
		}
		b.FillRect(x+ins, y+yy, w-2*ins, 1, c)
	}
}

// FillCircle fills a disc of radius r centered at landscape (cx,cy).
func (b *FB) FillCircle(cx, cy, r int, c uint32) {
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r*r {
				b.Set(cx+dx, cy+dy, c)
			}
		}
	}
}

// SetBuffer writes one pixel directly in the portrait BUFFER coordinate space
// (bx 0..bufW-1, by 0..bufH-1), bypassing the landscape rotation. Used for
// touch calibration, where the touch controller may report in buffer space.
func (b *FB) SetBuffer(bx, by int, c uint32) {
	if bx < 0 || by < 0 || bx >= int(b.bufW) || by >= int(b.bufH) {
		return
	}
	off := uint32(by)*b.stride + uint32(bx)*4
	binary.LittleEndian.PutUint32(b.back[off:], c)
}

// Char draws one glyph at landscape (x,y), each font pixel scaled to scale x scale.
func (b *FB) Char(r rune, x, y, scale int, c uint32) {
	g, ok := glyphs[r]
	if !ok {
		return
	}
	for row := 0; row < 7; row++ {
		for col := 0; col < 5; col++ {
			if g[row]&(1<<uint(4-col)) != 0 {
				b.FillRect(x+col*scale, y+row*scale, scale, scale, c)
			}
		}
	}
}

// Text draws a string; returns the x just past the last glyph.
func (b *FB) Text(s string, x, y, scale int, c uint32) int {
	cx := x
	for _, r := range s {
		b.Char(r, cx, y, scale, c)
		cx += 6 * scale // 5 wide + 1 space
	}
	return cx
}

// TextWidth returns the pixel width Text would occupy.
func TextWidth(s string, scale int) int { return len(s) * 6 * scale }
