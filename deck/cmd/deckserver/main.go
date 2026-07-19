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
//	Mac → deck:  {"t":"ping"}                        (heartbeat, every ~5s)
//
// Liveness: the Mac pings every ~5s; if NOTHING arrives for pingIdleTimeout the
// link is declared dead and we redial. This catches the half-open case (brain
// killed without a FIN reaching us) that an EOF-only reader waits on forever.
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

// screenCmd is the Mac→deck layout push (legacy button-grid protocol).
type screenCmd struct {
	T       string   `json:"t"`
	Title   string   `json:"title"`
	Buttons []Button `json:"buttons"`
}

// sceneCmd is the generic draw-list push: ordered primitives + tap hit-regions
// decoupled from the visuals. The deck stays semantics-free — it renders items
// and reports taps on hits; the Mac owns every meaning.
//
//	{"t":"scene","bg":[11,11,22],
//	 "items":[{"k":"rect","x":0,"y":0,"w":10,"h":10,"c":[255,0,0]},
//	          {"k":"rrect","x":..,"r":18,"th":3,"c":[..],"f":[..]},   // th=0 → pure fill
//	          {"k":"circle","x":cx,"y":cy,"r":9,"c":[..]},
//	          {"k":"text","s":"SEKHEM","x":..,"y":..,"sc":3,"c":[..]},
//	          {"k":"stamp","spr":"ankh","x":..,"y":..,"sc":3,"c":[..]}],
//	 "hits":[{"id":"workspace:2","x":40,"y":100,"w":386,"h":160,"c":[..]}]}
//
// Sprites are uploaded once per connection via {"t":"defs","sprites":{name:
// ["..X..", ...]}} — rows of '.'/'X', drawn scaled by sc in the stamp's color.
type sceneItem struct {
	K   string  `json:"k"`
	X   int     `json:"x"`
	Y   int     `json:"y"`
	W   int     `json:"w"`
	H   int     `json:"h"`
	R   int     `json:"r"`
	TH  int     `json:"th"`
	SC  int     `json:"sc"`
	S   string  `json:"s"`
	Spr string  `json:"spr"`
	C   []uint8 `json:"c"`
	F   []uint8 `json:"f"`
}
type sceneHit struct {
	ID         string  `json:"id"`
	X, Y, W, H int
	C          []uint8 `json:"c"` // optional press-flash color
}
type sceneCmd struct {
	T     string      `json:"t"`
	BG    []uint8     `json:"bg"`
	Items []sceneItem `json:"items"`
	Hits  []sceneHit  `json:"hits"`
}
type defsCmd struct {
	T       string              `json:"t"`
	Sprites map[string][]string `json:"sprites"`
}

func rgbOf(c []uint8, def uint32) uint32 {
	if len(c) == 3 {
		return fb.RGB(c[0], c[1], c[2])
	}
	return def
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
	scene   *sceneCmd           // non-nil → scene mode wins over the legacy grid
	sprites map[string][]string // uploaded via {"t":"defs"}
}

func (d *display) setScreen(c screenCmd) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.scene = nil
	d.title = c.Title
	d.buttons = c.Buttons
	d.renderAll()
}

func (d *display) setScene(c sceneCmd) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.scene = &c
	d.renderAll()
}

func (d *display) setDefs(c defsCmd) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sprites == nil {
		d.sprites = map[string][]string{}
	}
	for k, v := range c.Sprites {
		d.sprites[k] = v
	}
}

// renderAll assumes the lock is held.
func (d *display) renderAll() {
	if d.scene != nil {
		d.renderScene()
		return
	}
	b := d.b
	b.Clear(colBG)
	if d.title != "" {
		b.Text(d.title, b.W/2-fb.TextWidth(d.title, 4)/2, 34, 4, colTitle)
	}
	for _, btn := range d.buttons {
		d.drawButton(btn, false)
	}
	b.Present() // blit the finished frame in one shot (no visible clear-then-draw)
}

// renderScene draws the current scene's items in order. Assumes the lock is held.
func (d *display) renderScene() {
	b := d.b
	s := d.scene
	bg := rgbOf(s.BG, colBG)
	b.Clear(bg)
	for _, it := range s.Items {
		col := rgbOf(it.C, colLabel)
		switch it.K {
		case "rect":
			b.FillRect(it.X, it.Y, it.W, it.H, col)
		case "rrect":
			b.RRectFill(it.X, it.Y, it.W, it.H, it.R, col)
			if it.TH > 0 {
				r2 := it.R - it.TH
				if r2 < 0 {
					r2 = 0
				}
				b.RRectFill(it.X+it.TH, it.Y+it.TH, it.W-2*it.TH, it.H-2*it.TH, r2, rgbOf(it.F, bg))
			}
		case "circle":
			b.FillCircle(it.X, it.Y, it.R, col)
		case "text":
			sc := it.SC
			if sc < 1 {
				sc = 1
			}
			b.Text(it.S, it.X, it.Y, sc, col)
		case "stamp":
			rows, ok := d.sprites[it.Spr]
			if !ok {
				continue
			}
			sc := it.SC
			if sc < 1 {
				sc = 1
			}
			for r, row := range rows {
				for ci, ch := range row {
					if ch == 'X' {
						b.FillRect(it.X+ci*sc, it.Y+r*sc, sc, sc, col)
					}
				}
			}
		}
	}
	b.Present()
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
	if d.scene != nil {
		for _, h := range d.scene.Hits {
			if px >= h.X && px < h.X+h.W && py >= h.Y && py < h.Y+h.H {
				// press flash: a bright frame around the hit region
				fc := rgbOf(h.C, colPressed)
				for t := 0; t < 3; t++ {
					d.b.FillRect(h.X+t, h.Y+t, h.W-2*t, 1, fc)
					d.b.FillRect(h.X+t, h.Y+h.H-1-t, h.W-2*t, 1, fc)
					d.b.FillRect(h.X+t, h.Y+t, 1, h.H-2*t, fc)
					d.b.FillRect(h.X+h.W-1-t, h.Y+t, 1, h.H-2*t, fc)
				}
				d.b.Present()
				return h.ID, true
			}
		}
		return "", false
	}
	for _, btn := range d.buttons {
		if btn.hit(px, py) {
			d.drawButton(btn, true)
			d.b.Present() // show the press highlight immediately
			return btn.ID, true
		}
	}
	return "", false
}

func (d *display) releaseAll() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.scene != nil {
		d.renderAll() // re-render the scene (clears the press flash)
		return
	}
	for _, btn := range d.buttons {
		d.drawButton(btn, false)
	}
	d.b.Present()
}

func (d *display) splash(msg string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.b.Clear(colBG)
	d.b.Text("DJINN DECK", d.b.W/2-fb.TextWidth("DJINN DECK", 4)/2, d.b.H/2-60, 4, colTitle)
	d.b.Text(msg, d.b.W/2-fb.TextWidth(msg, 2)/2, d.b.H/2+10, 2, colDim)
	d.b.Present()
}

// link holds the current live connection to the Mac and serializes writes to it.
// The MIDI and touch goroutines run for the whole session and send through here;
// across a reconnect, main swaps the connection with set(). Sends while
// disconnected (conn == nil) are dropped — the Mac re-pushes the full layout on
// every (re)connect, so nothing needs to be buffered.
type link struct {
	mu   sync.Mutex
	conn net.Conn
}

func (l *link) set(c net.Conn) {
	l.mu.Lock()
	l.conn = c
	l.mu.Unlock()
}

// send marshals v and writes it to the live connection, or drops it if we're
// mid-reconnect. A short write deadline keeps a half-open socket from wedging the
// caller; the reader goroutine remains the authority on when a link has dropped.
func (l *link) send(v any) {
	line, _ := json.Marshal(v)
	line = append(line, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn == nil {
		return
	}
	l.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	l.conn.Write(line) // an error just means the link is going down; reader catches it
}

func main() {
	hold := flag.Int("hold", 300, "seconds to run before restoring the deck")
	dev := flag.String("dev", "/dev/input/event0", "touch input device")
	midiDev := flag.String("midi", "/dev/snd/midiC0D0", "raw MIDI control-surface device; empty to disable")
	mac := flag.String("mac", "", "Mac brain address host:port (e.g. 169.254.86.224:8790)")
	flag.Parse()

	if *mac == "" {
		fmt.Fprintln(os.Stderr, "fatal: -mac required (host:port of the Mac brain)")
		os.Exit(2)
	}

	b, err := fb.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fb open:", err)
		os.Exit(1)
	}
	defer b.Close() // final exit only — the fb takeover persists across reconnects
	d := &display{b: b}
	d.splash("connecting to mac ...")

	deadline := time.Now().Add(time.Duration(*hold) * time.Second)
	lk := &link{}

	// Stream the physical control surface (jogs/pads/faders/buttons) up to the Mac
	// for the whole session. Engine stays stopped the entire time (we're the sole
	// MIDI consumer), so we keep the device across reconnects; sends drop harmlessly
	// while the link is down.
	if *midiDev != "" {
		go streamMIDI(*midiDev, lk.send)
	}

	// Touch runs for the whole session too, writing taps through the live link.
	go touchLoop(d, b, *dev, lk.send, deadline)

	// Reconnect loop: dial (retrying through link flaps), serve until the
	// connection drops, redial — until the -hold cap. The fb + engine takeover
	// persist throughout; only the TCP connection churns. This replaces the old
	// external SSH `for` loop and the manual `kill $(pidof …)` redial step.
	for time.Now().Before(deadline) {
		conn := dialWithRetry(*mac, deadline, d)
		if conn == nil {
			break // deadline reached while dialing
		}
		fmt.Fprintf(os.Stderr, "connected to mac %s\n", *mac)
		// Kernel keepalive is the backstop for a half-open link; the primary
		// liveness check is the rolling idle deadline in runConnection.
		if tc, ok := conn.(*net.TCPConn); ok {
			tc.SetKeepAlive(true)
			tc.SetKeepAlivePeriod(5 * time.Second)
		}
		lk.set(conn)
		lk.send(outEvent{T: "hello"})
		d.splash("connected — waiting for layout ...")

		runConnection(conn, d, deadline) // returns on EOF / read error / idle timeout

		lk.set(nil)
		conn.Close()
		if time.Now().Before(deadline) {
			fmt.Fprintln(os.Stderr, "mac connection dropped — reconnecting")
			d.splash("reconnecting to mac ...")
		}
	}
	fmt.Println("done")
}

// dialWithRetry dials the Mac, retrying with backoff (immediate first attempt,
// then 500ms doubling to a 3s cap) until it connects or the hold deadline passes.
// This is what rides out the 15-30s link-local flap after an engine restart
// ("network is unreachable"). Returns nil if the deadline is reached first.
func dialWithRetry(mac string, deadline time.Time, d *display) net.Conn {
	backoff := 500 * time.Millisecond
	logged := false
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", mac, 5*time.Second)
		if err == nil {
			return conn
		}
		if !logged {
			fmt.Fprintf(os.Stderr, "dial %s: %v (retrying)\n", mac, err)
			logged = true
		}
		d.splash("reconnecting to mac ...")
		if !sleepUntil(backoff, deadline) {
			return nil
		}
		if backoff < 3*time.Second {
			if backoff *= 2; backoff > 3*time.Second {
				backoff = 3 * time.Second
			}
		}
	}
	return nil
}

// sleepUntil sleeps for d, but never past deadline. Returns false if there is no
// time left (deadline already reached).
func sleepUntil(d time.Duration, deadline time.Time) bool {
	if rem := time.Until(deadline); rem < d {
		d = rem
	}
	if d <= 0 {
		return false
	}
	time.Sleep(d)
	return true
}

// pingIdleTimeout declares the link dead when nothing (pings included) arrives
// for this long. The Mac pings every ~5s, so this tolerates a few lost beats
// while still recovering a half-open link in well under half a minute.
const pingIdleTimeout = 20 * time.Second

// runConnection serves one live connection: it applies screen pushes and handles
// out-of-band control messages (e.g. poweroff), multiplexed on the one socket,
// until the connection drops (reader EOF / error) or goes silent past
// pingIdleTimeout (or the hold cap) — then returns so main can redial or exit.
// The Mac re-pushes the full layout on every (re)connect, so a resumed
// connection re-renders on its own.
func runConnection(conn net.Conn, d *display, deadline time.Time) {
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for {
		// rolling idle deadline: every received line (the ~5s pings count)
		// buys another pingIdleTimeout, capped at the session hold deadline.
		idle := time.Now().Add(pingIdleTimeout)
		if idle.After(deadline) {
			idle = deadline
		}
		conn.SetReadDeadline(idle)
		if !sc.Scan() {
			if err := sc.Err(); err != nil {
				fmt.Fprintf(os.Stderr, "read: %v\n", err)
			}
			return
		}
		// peek the type first — the Mac multiplexes screen pushes and out-of-band
		// control messages (e.g. poweroff) on one socket.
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
		case "scene":
			var c sceneCmd
			if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
				fmt.Fprintf(os.Stderr, "bad scene: %v\n", err)
				continue
			}
			d.setScene(c)
			fmt.Fprintf(os.Stderr, "rendered scene: %d items, %d hits\n", len(c.Items), len(c.Hits))
		case "defs":
			var c defsCmd
			if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
				fmt.Fprintf(os.Stderr, "bad defs: %v\n", err)
				continue
			}
			d.setDefs(c)
			fmt.Fprintf(os.Stderr, "defs: %d sprites\n", len(c.Sprites))
		case "ping":
			// heartbeat — its arrival already refreshed the idle deadline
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
}

// touchLoop reads the touchscreen for the whole session, giving instant local
// press feedback and streaming taps up through the live link. It runs until the
// hold deadline (a timer closes the input fd) — the same -hold cap that ends main
// — so it survives across reconnects without ever re-opening the input device.
func touchLoop(d *display, b *fb.FB, dev string, send func(any), deadline time.Time) {
	f, err := os.OpenFile(dev, os.O_RDONLY, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open input:", err)
		return
	}
	defer f.Close()
	go func() { time.Sleep(time.Until(deadline)); f.Close() }()

	var mtX, mtY int = -1, -1
	down := false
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
