# Djinn — Phase 5 Substrate Findings (screen + touch, on-device)

**Date:** 2026-07-17 · verified live on the rooted deck (`root@primego.local`, Ethernet Link,
link-local `169.254.123.51` on the Mac's `en11`). All facts below are confirmed on hardware, not inferred.

## The autonomous loop (methodology)

The deck is now agent-drivable *and* agent-observable end to end:

1. **Build** on the Mac: `CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build` → static ARMv7 binary,
   no libc dependency, no cross-compiler needed.
2. **Deploy**: `scp` to `/data/system/djinn/` (the rootfs `/` is 98% full — see constraint below).
3. **Run** over SSH, stopping `engine.service` first (it is the DRM master) and restarting it after.
4. **See** the result: a **Logitech C920** is aimed at the panel; `ffmpeg -f avfoundation -i "0"` grabs a
   frame the agent reads back. Rotation and touch mapping were both validated this way with no human eyes.

Proven with `deck/cmd/{probe,fbtest,orient,touchcal,touchpaint}` + the `deck/fb` drawing layer.

## Display

- **Panel:** DSI, `card0-DSI-1` connected. Controller `rockchip-drm` (`card0`); GPU `panfrost` (`card1`,
  Mali) + `renderD128`. Engine renders via **Qt 6.7.2 on eglfs (DRM/KMS + GBM)** — *not* Qt5, *not*
  linuxfb. (Corrects the Phase 1 doc.) Qt runtime at `/usr/qt/lib` (`LD_LIBRARY_PATH` in `runengine`).
- **Framebuffer:** `/dev/fb0` (`rockchipdrmfb`) is legacy fbdev emulation over the DRM driver, and is
  **writable once Engine is stopped**. Geometry: **800×1280 @ 32bpp**, stride 3200, `smem_len` 12.29 MB
  (triple-buffered; `yres_virtual` 3840). Pixel format **BGRX8888** (B off0, G off8, R off16, no alpha).
- **Orientation:** the buffer is portrait 800×1280, displayed **rotated 90° clockwise** → landscape
  1280×800. To draw upright landscape `(px,py)`, write buffer `(bx,by)` with:

  ```
  bx = py
  by = (bufH-1) - px      # bufH = 1280
  ```

  Verified: buffer top-left appeared at physical top-right; a rendered "DJINN" read upright on the webcam.

- **Takeover model:** `systemctl stop engine.service` (releases the display) → draw → `systemctl start
  engine.service` (deck returns to normal DJ UI). Fully reversible per boot. Note: `stop` can leave the
  unit in `failed` state (Type=forking); a `systemctl reset-failed engine.service` before `start` is
  belt-and-suspenders. **Recommended strategy: replace via a mode switch, not coexist** (no compositor).

## Touch

- **Device:** `/dev/input/event0`, **"ILI2117 Touchscreen"** (evdev; `event1` is `gpio-keys`, ignore).
- **Protocol:** MT type B — `ABS_MT_TRACKING_ID` (0x39), `ABS_MT_POSITION_X/Y` (0x35/0x36), and
  `BTN_TOUCH` (0x14a) on press/release; also mirrors single-touch `ABS_X/Y` (0x00/0x01).
- **Range:** both axes **0–2048** (`EVIOCGABS`), bonded to the panel's native portrait glass (so touch
  axes are rotated/flipped vs. the landscape display — hence calibration was required).
- **Touch → landscape mapping** (fit from corner taps, all five targets matched within finger accuracy):

  ```
  px = 1280 * (2048 - rawY) / 2048
  py =  800 *  rawX        / 2048
  ```

  Implemented as `fb.MapTouch`. Live-validated with the finger-paint demo (strokes tracked the finger).

## Controls (MIDI) — located, not yet mapped

- ALSA seq client **16:0 "PRIME GO Control Surface"** (`hw:0,0,0`, `midiC0D0`). Engine subscribes as user
  clients 129 (In) / 130 (Out). ALSA seq allows a **parallel subscriber**, so the full control map can be
  snooped without stopping Engine. (Next task: press each jog/pad/fader → log CC/note map.)

## Audio (located, not critical path — recon 2026-07-17)

- **Codec:** card **1 "JP11"** (`inmusic,jp11-audio-codec`). Playback = `/dev/snd/pcmC1D0p`, capture =
  `pcmC1D0c`. (Card 0 is the USB control-surface / MIDI, not audio.)
- **Engine owns it exclusively.** `pcm0p` is `state: RUNNING`, `owner_pid` = Engine (1764) → audio is an
  **Engine-stop takeover**, same model as `/dev/fb0`. No sharing while Engine runs.
- **Native format Engine streams:** `S32_LE`, **4 channels**, **44100 Hz**, period 512 / buffer 1024,
  `RW_INTERLEAVED`. Match this to write.
- **No ALSA userland on device** (`aplay`/`amixer`/`speaker-test`/`sox`/tinyalsa all absent; `libasound.so.2`
  *is* present at `/usr/lib`). → play path = a **static Go PCM writer**.

### PROVEN — audio out from our own code (2026-07-17)

`deck/cmd/tone` — a **pure-Go ALSA player** (vendors `github.com/yobert/alsa`, no cgo; raw `SNDRV_PCM`
ioctls) — played a sine tone out the codec, **heard live on the headphones**. So we own the audio path
end to end, the same takeover model as the screen: `systemctl stop engine.service` → open `pcmC1D0p` →
write frames → restart Engine. Build: `CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build ./cmd/tone`.

- **Channel map** (4-ch codec, driven one channel at a time and identified by ear):
  - **ch0 → Headphone/Cue LEFT**, **ch1 → Headphone/Cue RIGHT** (confirmed).
  - **ch2 / ch3 → Master/Booth L/R** (inferred — silent on headphones; confirm when those outs are patched).
  - (Headphone 1/4" and 1/8" jacks are the same output wired in parallel.)
- **Level is software, not analog.** With Engine stopped the physical Phones/level knob is inert (it's
  MIDI CC13 that *Engine* reads and applies as digital gain). When we own the codec, **output level =
  our sample amplitude** — set it in code. (Master/Booth/Mic/Aux knobs are the true analog pots.)
- No codec unmute was needed after the Engine stop — the routing stayed live; a raw PCM write was
  immediately audible.

## Transport (both confirmed available)

- **Ethernet Link port** — `eth0`, link-local, direct to the Mac. Working now; a TCP/WebSocket bridge to a
  Mac-side keystroke injector needs zero USB work.
- **USB gadget** — kernel config confirms **`CONFIG_USB_CONFIGFS_F_HID=y`** (real USB keyboard) and
  **`ECM`/`RNDIS=y`** (USB networking) on a **dual-role DWC2** controller with a live UDC
  (`ff580000.usb`). Nothing is configured yet (`UDC: not attached`). Endgame: a composite HID + CDC
  gadget over one USB cable (raw keystrokes *and* a rich bidirectional channel, no Mac helper).

## Toolchain & constraints

- **Target:** glibc **armhf** (`/lib/ld-linux-armhf.so.3`). No interpreter ships (no python/node/qml). → a
  **static Go binary** is the build model; QML (already on device) is the later path for a rich UI.
- **Disk:** rootfs `/` is **98% full (≈7 MB free)** — install nothing to `/`. `/data` has **6.2 GB free**
  (also where the Djinn access kit lives) → all payload goes to `/data/system/djinn/`.
