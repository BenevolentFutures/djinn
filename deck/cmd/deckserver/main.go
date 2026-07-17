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
	"io"
	"net"
	"os"
	"os/exec"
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

// midiEvent is a decoded control-surface message (jog/pad/fader/button), deck→Mac.
// The Mac brain (Sekhem Prime) decides what each (ch, kind, d1) tuple means; the
// deck just reports. Channel/note/CC numbers per djinn/research/PHASE5-midi-map.md.
type midiEvent struct {
	T    string `json:"t"`    // always "midi"
	Ch   int    `json:"ch"`   // raw MIDI channel 0-15
	Kind string `json:"kind"` // note_on | note_off | cc | pitch
	D1   int    `json:"d1"`   // note number / CC number / pitch LSB
	D2   int    `json:"d2"`   // velocity / CC value / pitch MSB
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
	midiDev := flag.String("midi", "/dev/snd/midiC0D0", "raw MIDI control-surface device; empty to disable")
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
	sendJSON := func(v any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		line, _ := json.Marshal(v)
		conn.Write(append(line, '\n'))
	}
	send := func(e outEvent) { sendJSON(e) }
	send(outEvent{T: "hello"})

	// Stream the physical control surface (jogs/pads/faders/buttons) up to the
	// Mac. Requires engine.service stopped (we're the sole MIDI consumer, so the
	// controls become pure input with no DJ side effects).
	if *midiDev != "" {
		go streamMIDI(*midiDev, sendJSON)
	}

	// reader: apply commands from the Mac (screen pushes + control messages)
	go func() {
		sc := bufio.NewScanner(conn)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for sc.Scan() {
			// peek the type first — the Mac multiplexes screen pushes and
			// out-of-band control messages (e.g. poweroff) on one socket.
			var probe struct {
				T string `json:"t"`
			}
			if err := json.Unmarshal(sc.Bytes(), &probe); err != nil {
				fmt.Fprintf(os.Stderr, "bad cmd: %v\n", err)
				continue
			}
			switch probe.T {
			case "screen":
				var c screenCmd
				if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
					fmt.Fprintf(os.Stderr, "bad screen: %v\n", err)
					continue
				}
				d.setScreen(c)
				fmt.Fprintf(os.Stderr, "rendered %d buttons\n", len(c.Buttons))
			case "poweroff":
				// Shift+Eject on the surface, confirmed by the Mac brain's 2s
				// long-hold, asks the whole unit to shut down. Sync first so the
				// filesystem is consistent, then poweroff. This ends the session.
				fmt.Fprintln(os.Stderr, "POWEROFF requested by mac — syncing + shutting down")
				d.splash("POWERING OFF")
				exec.Command("sync").Run()
				if err := exec.Command("/sbin/poweroff").Run(); err != nil {
					fmt.Fprintf(os.Stderr, "/sbin/poweroff failed: %v — trying poweroff\n", err)
					exec.Command("poweroff").Run()
				}
			default:
				// unknown command type: ignore (forward-compatible)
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

// streamMIDI reads the raw MIDI control surface and forwards each decoded channel
// message to the Mac. It parses a raw byte stream (running status, real-time and
// SysEx handled) rather than using ALSA seq, so it needs no seq library.
func streamMIDI(dev string, send func(any)) {
	f, err := os.Open(dev)
	if err != nil {
		fmt.Fprintf(os.Stderr, "midi open %s: %v\n", dev, err)
		return
	}
	defer f.Close()
	r := bufio.NewReader(f)
	fmt.Fprintf(os.Stderr, "midi: streaming %s\n", dev)

	var running byte // last channel-status byte (running status)
	var data [2]byte
	var have, need int
	one := make([]byte, 1)

	for {
		if _, err := io.ReadFull(r, one); err != nil {
			fmt.Fprintf(os.Stderr, "midi read: %v\n", err)
			return
		}
		b := one[0]
		switch {
		case b >= 0xF8: // system real-time — ignore, does not affect running status
			continue
		case b == 0xF0: // SysEx — skip to end-of-exclusive
			for {
				if _, err := io.ReadFull(r, one); err != nil {
					return
				}
				if one[0] == 0xF7 {
					break
				}
			}
			running, have = 0, 0
			continue
		case b >= 0xF1 && b <= 0xF7: // system common — clears running status
			running, have = 0, 0
			continue
		case b >= 0x80: // channel status byte
			running = b
			have = 0
			if hi := b & 0xF0; hi == 0xC0 || hi == 0xD0 {
				need = 1
			} else {
				need = 2
			}
			continue
		default: // data byte (uses running status)
			if running == 0 {
				continue
			}
			data[have] = b
			have++
			if have < need {
				continue
			}
			have = 0
			ch := int(running & 0x0F)
			switch running & 0xF0 {
			case 0x90:
				kind := "note_on"
				if data[1] == 0 { // note-on velocity 0 == note-off
					kind = "note_off"
				}
				send(midiEvent{T: "midi", Ch: ch, Kind: kind, D1: int(data[0]), D2: int(data[1])})
			case 0x80:
				send(midiEvent{T: "midi", Ch: ch, Kind: "note_off", D1: int(data[0]), D2: int(data[1])})
			case 0xB0:
				send(midiEvent{T: "midi", Ch: ch, Kind: "cc", D1: int(data[0]), D2: int(data[1])})
			case 0xE0:
				send(midiEvent{T: "midi", Ch: ch, Kind: "pitch", D1: int(data[0]), D2: int(data[1])})
				// 0xA0 poly-aftertouch, 0xC0/0xD0 program/chan-pressure: ignored
			}
		}
	}
}
