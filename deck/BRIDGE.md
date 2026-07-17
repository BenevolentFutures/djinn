# Djinn Keystroke Bridge — Phase 5 transport

Turns the rooted Prime Go into a **touch control surface that sends keystrokes to the Mac** —
the first concrete artifact of Phase 5 (a vibe-coding input surface).

## Topology & direction

```
  Prime Go (deck)                          Mac
  ┌────────────────────┐   TCP/JSON        ┌──────────────────────────┐
  │ djinn-bridge (Go)  │ ───────────────▶  │ djinn-injector (Swift)   │
  │  fb button grid    │  newline-delim    │  NWListener :8790         │
  │  touch → intent    │  JSON lines       │  CGEvent keystroke post   │
  └────────────────────┘                   └──────────────────────────┘
        eth0 (link-local)                    en11 (link-local peer)
```

**Direction: the Mac listens, the deck connects out** (per the brief's recommendation).

- The Mac injector is the persistent process — it holds the macOS **Accessibility** grant and stays up.
- The deck daemon is launched per-session over SSH (we always take the screen deliberately, since drawing
  stops `engine.service`), so it is trivial to hand it the Mac's current address at launch time.
- Why not the reverse (Mac dials `primego.local`): the deck is the ephemeral side (reboots, engine
  restarts); pointing the transient dialer at the stable listener is the robust shape. The Mac's
  link-local address on `en11` **does drift between sessions** (`169.254.123.51` → `169.254.86.224`
  observed), so the deck daemon takes `-mac <addr:port>` as a flag rather than hardcoding it. Get the
  current value with `ifconfig en11 | awk '/inet /{print $2}'`.

## Protocol

Newline-delimited JSON, one intent object per line, deck → Mac. Bidirectional-ready (the socket is
duplex; v1 only uses deck→Mac). Schema:

| Type     | Example                                        | Meaning                                  |
|----------|------------------------------------------------|------------------------------------------|
| `key`    | `{"t":"key","code":"Return"}`                  | Tap one named key (down+up).             |
| `text`   | `{"t":"text","s":"hello"}`                     | Type a literal string (unicode).         |
| `combo`  | `{"t":"combo","mods":["cmd"],"key":"s"}`       | Modified keypress (⌘S etc).              |
| `ping`   | `{"t":"ping"}`                                 | Keepalive / liveness (no-op inject).     |

**Key names** (`code` / `combo.key`): `Return`, `Escape`, `Tab`, `Space`, `Delete` (backspace),
`ForwardDelete`, `Left`, `Right`, `Up`, `Down`, `Home`, `End`, `PageUp`, `PageDown`, and single
printable characters (`a`..`z`, `0`..`9`, punctuation) which map to their US-QWERTY virtual keycode.

**Mods:** `cmd`, `shift`, `alt` (a.k.a. `option`), `ctrl`, `fn`. Unknown mods are ignored.

## Build & run

Mac injector (persistent, needs Accessibility — see below):

```sh
cd deck/mac
swiftc -O injector.swift -o djinn-injector
./djinn-injector --port 8790          # listens on all interfaces
```

Deck daemon (static ARMv7, deployed to /data/system/djinn):

```sh
cd deck
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o djinn-bridge ./cmd/bridge
scp -i ~/.gregorovich/djinn/id_djinn djinn-bridge root@primego.local:/data/system/djinn/

MAC=$(ifconfig en11 | awk '/inet /{print $2}')
ssh -i ~/.gregorovich/djinn/id_djinn root@primego.local 'sh -s' <<EOF
trap "systemctl reset-failed engine.service 2>/dev/null; systemctl start engine.service" EXIT HUP INT TERM
systemctl stop engine.service; sleep 1
/data/system/djinn/djinn-bridge -mac ${MAC}:8790 -hold 120
EOF
```

The `trap` guarantees the deck returns to its normal DJ UI even if the SSH session drops.

## macOS Accessibility (required, one-time)

Synthetic `CGEvent` keystrokes are silently dropped unless the posting process is trusted for
Accessibility. On first run the injector calls `AXIsProcessTrustedWithOptions(prompt:true)` — approve
**the terminal/host that launched it** (or the `djinn-injector` binary itself) in
**System Settings → Privacy & Security → Accessibility**, then relaunch. Verify with a focused TextEdit
window before wiring the deck: `./djinn-injector --selftest` types a line into the frontmost app.

## Buttons v1

Arrow cross (Up/Down/Left/Right), a big **ENTER** (accept), **ESC**, **TAB**, **BACK** (backspace),
and a **SAVE** combo (⌘S). Grow the grid by editing the `buttons` slice in `cmd/bridge/main.go`.
