// deckserver — Djinn's generic deck device server (Phase 5).
//
// This is the deck half of the "rich dumb terminal" model: it has NO app
// semantics. It connects out to a Mac brain (e.g. PrimeSekhem), renders whatever
// button layout the Mac pushes down, gives instant local press feedback, and
// streams raw taps back up. The Mac decides what any button means.
//
// Protocol (newline-delimited JSON, bidirectional over one TCP connection):
//
//	Mac → deck:  {"t":"screen","title":"PRIMESEKHEM","buttons":[
//	                {"id":"workspace:2","label":"GREGOROVICH","x":40,"y":120,
//	                 "w":380,"h":150,"r":30,"g":40,"b":60}, ...]}
//	deck → Mac:  {"t":"tap","id":"workspace:2"}      (on press)
//	deck → Mac:  {"t":"hello"}                       (once, on connect)
//
// Requires engine.service stopped (fb is the DRM master); launch with the
// reversible trap pattern from ../../BRIDGE.md so the deck always recovers.
//
// Build: CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o djinn-deckserver ./cmd/deckserver
package main

import (
	"bufio"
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

// Button is a rendered touch target pushed down by the Mac.
type Button struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	X, Y, W, H  int
	R, G, B     uint8
}

func (b Button) hit(px, py int) bool {
	return px >= b.X && px < b.X+b.W && py >= b.Y && py < b.Y+b.H
}

func (b Button) fill() uint32 { return fb.RGB(b.R, b.G, b.B) }

// screenCmd is the Mac→deck layout push.
type screenCmd struct {
	T       string   `json:"t"`
	Title   string   `json:"title"`
	Buttons []Button `json:"buttons"`
}

// tapEvent / helloEvent are deck→Mac.
type outEvent struct {
	T  string `json:"t"`
	ID string `json:"id,omitempty"`
}

var (
	colBG      = fb.RGB(10, 12, 18)
	colTitle   = fb.RGB(120, 200, 220)
	colLabel   = fb.RGB(235, 240, 245)
	colBorder  = fb.RGB(60, 70, 90)
	colPressed = fb.RGB(60, 220, 255)
	colDim     = fb.RGB(90, 110, 130)
)

// display holds the current layout; guarded so the network reader and the touch
// loop can both touch the framebuffer safely.
type display struct {
	mu      sync.Mutex
	b       *fb.FB
	title   string
	buttons []Button
}

func (d *display) setScreen(c screenCmd) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.title = c.Title
	d.buttons = c.Buttons
	d.renderAll()
}

// renderAll assumes the lock is held.
func (d *display) renderAll() {
	b := d.b
	b.Clear(colBG)
	if d.title != "" {
		b.Text(d.title, b.W/2-fb.TextWidth(d.title, 4)/2, 34, 4, colTitle)
	}
	for _, btn := range d.buttons {
		d.drawButton(btn, false)
	}
}

// drawButton assumes the lock is held.
func (d *display) drawButton(btn Button, pressed bool) {
	b := d.b
	fill := btn.fill()
	txt := colLabel
	if pressed {
		fill = colPressed
		txt = colBG
	}
	b.FillRect(btn.X, btn.Y, btn.W, btn.H, fill)
	for t := 0; t < 3; t++ {
		b.FillRect(btn.X+t, btn.Y+t, btn.W-2*t, 1, colBorder)
		b.FillRect(btn.X+t, btn.Y+btn.H-1-t, btn.W-2*t, 1, colBorder)
		b.FillRect(btn.X+t, btn.Y+t, 1, btn.H-2*t, colBorder)
		b.FillRect(btn.X+btn.W-1-t, btn.Y+t, 1, btn.H-2*t, colBorder)
	}
	scale := 4
	for fb.TextWidth(btn.Label, scale) > btn.W-32 && scale > 2 {
		scale--
	}
	tw := fb.TextWidth(btn.Label, scale)
	th := 7 * scale
	b.Text(btn.Label, btn.X+(btn.W-tw)/2, btn.Y+(btn.H-th)/2, scale, txt)
}

// press/release give local feedback and return the tapped id (press only).
func (d *display) press(px, py int) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, btn := range d.buttons {
		if btn.hit(px, py) {
			d.drawButton(btn, true)
			return btn.ID, true
		}
	}
	return "", false
}

func (d *display) releaseAll() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, btn := range d.buttons {
		d.drawButton(btn, false)
	}
}

func (d *display) splash(msg string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.b.Clear(colBG)
	d.b.Text("DJINN DECK", d.b.W/2-fb.TextWidth("DJINN DECK", 4)/2, d.b.H/2-60, 4, colTitle)
	d.b.Text(msg, d.b.W/2-fb.TextWidth(msg, 2)/2, d.b.H/2+10, 2, colDim)
}

func main() {
	hold := flag.Int("hold", 300, "seconds to run before restoring the deck")
	dev := flag.String("dev", "/dev/input/event0", "touch input device")
	mac := flag.String("mac", "", "Mac brain address host:port (e.g. 169.254.86.224:8790)")
	flag.Parse()

	b, err := fb.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fb open:", err)
		os.Exit(1)
	}
	defer b.Close()
	d := &display{b: b}
	d.splash("connecting to mac ...")

	if *mac == "" {
		fmt.Fprintln(os.Stderr, "fatal: -mac required (host:port of the Mac brain)")
		os.Exit(2)
	}

	conn, err := net.DialTimeout("tcp", *mac, 5*time.Second)
	if err != nil {
		d.splash("no mac: " + err.Error())
		fmt.Fprintf(os.Stderr, "dial %s: %v\n", *mac, err)
		time.Sleep(3 * time.Second)
		os.Exit(1)
	}
	defer conn.Close()
	fmt.Fprintf(os.Stderr, "connected to mac %s\n", *mac)
	d.splash("connected — waiting for layout ...")

	var writeMu sync.Mutex
	send := func(e outEvent) {
		writeMu.Lock()
		defer writeMu.Unlock()
		line, _ := json.Marshal(e)
		conn.Write(append(line, '\n'))
	}
	send(outEvent{T: "hello"})

	// reader: apply screen pushes from the Mac
	go func() {
		sc := bufio.NewScanner(conn)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for sc.Scan() {
			var c screenCmd
			if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
				fmt.Fprintf(os.Stderr, "bad cmd: %v\n", err)
				continue
			}
			if c.T == "screen" {
				d.setScreen(c)
				fmt.Fprintf(os.Stderr, "rendered %d buttons\n", len(c.Buttons))
			}
		}
	}()

	// touch loop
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
				if val < 0 {
					down = false
					d.releaseAll()
				}
			}
		case evKey:
			if code == btnTouch {
				newDown := val == 1
				if newDown && !down && mtX >= 0 {
					down = true
					px, py := b.MapTouch(mtX, mtY)
					if id, ok := d.press(px, py); ok {
						fmt.Printf("TAP %s\n", id)
						send(outEvent{T: "tap", ID: id})
					}
				} else if !newDown {
					down = false
					d.releaseAll()
				}
			}
		}
	}
	fmt.Println("done")
}
