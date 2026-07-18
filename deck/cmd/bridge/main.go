// djinn-bridge — deck side of the Djinn keystroke bridge (Phase 5).
//
// Draws a grid of labeled buttons on the Prime Go panel with deck/fb, reads
// touches from the ILI2117 via fb.MapTouch, figures out which button was tapped,
// gives visual tap feedback, and sends a JSON key-intent to the Mac injector over
// the Ethernet Link. See ../../BRIDGE.md for the protocol and topology.
//
// Requires engine.service stopped (fb is the DRM master). Launch it with the
// reversible trap pattern from BRIDGE.md so the deck always recovers.
//
// Build: CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o djinn-bridge ./cmd/bridge
package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"sync"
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

// Intent is one line of the deck→Mac protocol.
type Intent struct {
	T    string   `json:"t"`
	Code string   `json:"code,omitempty"`
	S    string   `json:"s,omitempty"`
	Key  string   `json:"key,omitempty"`
	Mods []string `json:"mods,omitempty"`
}

// Button is a touch target with a label and the intent it fires.
type Button struct {
	X, Y, W, H int
	Label      string // drawn centered
	Glyph      rune   // if non-zero, drawn instead of Label (for arrows)
	Accent     uint32 // idle fill
	Intent     Intent
}

func (b Button) hit(px, py int) bool {
	return px >= b.X && px < b.X+b.W && py >= b.Y && py < b.Y+b.H
}

var (
	colBG      = fb.RGB(10, 12, 18)
	colTitle   = fb.RGB(120, 200, 220)
	colLabel   = fb.RGB(235, 240, 245)
	colBorder  = fb.RGB(60, 70, 90)
	colPressed = fb.RGB(60, 220, 255)
)

// The v1 grid: arrow cross on the left, action cluster on the right.
func layout() []Button {
	navFill := fb.RGB(30, 40, 60)
	actFill := fb.RGB(40, 34, 60)
	enterFill := fb.RGB(24, 60, 40)
	saveFill := fb.RGB(58, 44, 24)
	return []Button{
		// arrow cross
		{X: 230, Y: 300, W: 170, H: 150, Glyph: '↑', Accent: navFill, Intent: Intent{T: "key", Code: "Up"}},
		{X: 40, Y: 470, W: 170, H: 150, Glyph: '←', Accent: navFill, Intent: Intent{T: "key", Code: "Left"}},
		{X: 230, Y: 470, W: 170, H: 150, Glyph: '↓', Accent: navFill, Intent: Intent{T: "key", Code: "Down"}},
		{X: 420, Y: 470, W: 170, H: 150, Glyph: '→', Accent: navFill, Intent: Intent{T: "key", Code: "Right"}},
		// action cluster
		{X: 660, Y: 300, W: 580, H: 150, Label: "ENTER", Accent: enterFill, Intent: Intent{T: "key", Code: "Return"}},
		{X: 660, Y: 470, W: 180, H: 150, Label: "ESC", Accent: actFill, Intent: Intent{T: "key", Code: "Escape"}},
		{X: 860, Y: 470, W: 180, H: 150, Label: "TAB", Accent: actFill, Intent: Intent{T: "key", Code: "Tab"}},
		{X: 1060, Y: 470, W: 180, H: 150, Label: "BACK", Accent: actFill, Intent: Intent{T: "key", Code: "Delete"}},
		{X: 660, Y: 640, W: 180, H: 120, Label: "SAVE", Accent: saveFill, Intent: Intent{T: "combo", Mods: []string{"cmd"}, Key: "s"}},
	}
}

// sender owns the Mac connection and serializes writes; it reconnects on failure.
type sender struct {
	addr string
	mu   sync.Mutex
	conn net.Conn
}

func newSender(addr string) *sender {
	s := &sender{addr: addr}
	s.dial()
	return s
}

func (s *sender) dial() {
	c, err := net.DialTimeout("tcp", s.addr, 3*time.Second)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mac dial %s: %v (will retry on next tap)\n", s.addr, err)
		s.conn = nil
		return
	}
	fmt.Fprintf(os.Stderr, "connected to mac %s\n", s.addr)
	s.conn = c
}

func (s *sender) send(in Intent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	line, _ := json.Marshal(in)
	line = append(line, '\n')
	if s.conn == nil {
		s.dial()
	}
	if s.conn == nil {
		return
	}
	if _, err := s.conn.Write(line); err != nil {
		fmt.Fprintf(os.Stderr, "write failed (%v); reconnecting\n", err)
		s.conn.Close()
		s.conn = nil
		s.dial()
		if s.conn != nil {
			s.conn.Write(line)
		}
	}
	fmt.Printf("SENT %s\n", line[:len(line)-1])
}

func drawButton(b *fb.FB, btn Button, pressed bool) {
	fill := btn.Accent
	if pressed {
		fill = colPressed
	}
	b.FillRect(btn.X, btn.Y, btn.W, btn.H, fill)
	// border
	for t := 0; t < 3; t++ {
		b.FillRect(btn.X+t, btn.Y+t, btn.W-2*t, 1, colBorder)
		b.FillRect(btn.X+t, btn.Y+btn.H-1-t, btn.W-2*t, 1, colBorder)
		b.FillRect(btn.X+t, btn.Y+t, 1, btn.H-2*t, colBorder)
		b.FillRect(btn.X+btn.W-1-t, btn.Y+t, 1, btn.H-2*t, colBorder)
	}
	txt := colLabel
	if pressed {
		txt = colBG
	}
	if btn.Glyph != 0 {
		// draw a single glyph, large and centered
		const scale = 9
		gw, gh := 5*scale, 7*scale
		b.Char(btn.Glyph, btn.X+(btn.W-gw)/2, btn.Y+(btn.H-gh)/2, scale, txt)
		return
	}
	scale := 5
	for fb.TextWidth(btn.Label, scale) > btn.W-40 && scale > 2 {
		scale--
	}
	tw := fb.TextWidth(btn.Label, scale)
	th := 7 * scale
	b.Text(btn.Label, btn.X+(btn.W-tw)/2, btn.Y+(btn.H-th)/2, scale, txt)
}

func main() {
	hold := flag.Int("hold", 120, "seconds to run before restoring the deck")
	dev := flag.String("dev", "/dev/input/event0", "touch input device")
	mac := flag.String("mac", "", "Mac injector address host:port (e.g. 169.254.86.224:8790)")
	flag.Parse()

	if *mac == "" {
		fmt.Fprintln(os.Stderr, "warn: no -mac given; taps will only print locally")
	}

	b, err := fb.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fb open:", err)
		os.Exit(1)
	}
	defer b.Close()

	buttons := layout()
	b.Clear(colBG)
	title := "DJINN BRIDGE"
	b.Text(title, b.W/2-fb.TextWidth(title, 4)/2, 40, 4, colTitle)
	sub := "TAP TO SEND KEYS TO MAC"
	b.Text(sub, b.W/2-fb.TextWidth(sub, 2)/2, 120, 2, fb.RGB(90, 110, 130))
	for _, btn := range buttons {
		drawButton(b, btn, false)
	}
	b.Present() // fb is double-buffered — blit the finished frame

	var snd *sender
	if *mac != "" {
		snd = newSender(*mac)
	}

	f, err := os.OpenFile(*dev, os.O_RDONLY, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open input:", err)
		os.Exit(1)
	}
	defer f.Close()
	go func() { time.Sleep(time.Duration(*hold) * time.Second); f.Close() }()

	var mtX, mtY int = -1, -1
	down := false
	activeIdx := -1 // index of currently-pressed button, -1 = none
	deadline := time.Now().Add(time.Duration(*hold) * time.Second)
	var ev [16]byte

	release := func() {
		if activeIdx >= 0 {
			drawButton(b, buttons[activeIdx], false)
			b.Present()
			activeIdx = -1
		}
	}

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
				if val < 0 { // finger up
					down = false
					release()
				}
			}
		case evKey:
			if code == btnTouch {
				newDown := val == 1
				if newDown && !down && mtX >= 0 {
					down = true
					px, py := b.MapTouch(mtX, mtY)
					for i := range buttons {
						if buttons[i].hit(px, py) {
							activeIdx = i
							drawButton(b, buttons[i], true)
							b.Present() // show the press highlight immediately
							fmt.Printf("TAP (%d,%d) -> %q\n", px, py, buttons[i].Label+string(buttons[i].Glyph))
							if snd != nil {
								snd.send(buttons[i].Intent)
							}
							break
						}
					}
				} else if !newDown {
					down = false
					release()
				}
			}
		}
	}
	fmt.Println("done")
}
