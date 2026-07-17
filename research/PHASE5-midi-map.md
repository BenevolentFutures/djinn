# Djinn — Phase 5 MIDI Control Map

**Date:** 2026-07-17 · verified live on the rooted deck (`root@primego.local`, Ethernet Link-local).
**Device:** original Denon Prime Go, board **jp11** (confirmed: `/usr/Engine/Firmware/JP11 Controller/…`).

Every physical control on the Prime Go rides an internal ALSA MIDI bus — seq client
**16:0 "PRIME GO Control Surface"** (`hw:0,0,0`, `/dev/snd/midiC0D0`). `engine.service` subscribes to it
(user clients 129/130). ALSA-seq allows a **parallel subscriber**, so this whole map was captured by
snooping the bus with `aseqdump -p 16:0` **without stopping Engine** (the DJ app kept running the whole time).

This map has **two authorities that agree**:

1. **Engine's own assignment file**, pulled off the deck:
   `/usr/Engine/AssignmentFiles/PresetAssignmentFiles/JP11/JP11_Controller_Assignments.qml`
   (mirrored to `research/engine-jp11-assignments/`). This is what Engine itself uses to interpret the
   surface — the authoritative source for every note/CC number and channel.
2. **Empirical snoop** — the operator actuated each control while `aseqdump` logged the bus. This
   confirmed the numbers, resolved value-behavior the static file can't express (relative vs absolute,
   momentary vs latching, encoder direction, 14-bit pairing), and filled a gap the QML left blank
   (the **Bank** button).

Where the two ever diverge, it's called out inline. "✓ snoop" = confirmed on hardware this session.

---

## Channel map (the key to everything)

Channels below are **raw MIDI channels 0–15** exactly as `aseqdump` prints them and as the QML
`midiChannel:` fields declare them (both 0-indexed; on the wire the status-byte low nibble = this value).

| Channel | Domain | QML source |
|:---:|---|---|
| **0** | Mixer **Channel 1** (LEFT strip: trim, EQ, fader, PFL, sweep-FX) | `mixerChannelMidiChannel: 0` |
| **1** | Mixer **Channel 2** (RIGHT strip) | `mixerChannelMidiChannel: 1` |
| **2** | **LEFT deck** (transport, jog, pads, pitch, autoloop, vinyl…) | `deckMidiChannel: 2` |
| **3** | **RIGHT deck** | `deckMidiChannel: 3` |
| **4** | **FX section** (shared assignable/BPM FX) | `FxAssignmentConfig midiChannel: 4` |
| **15** | **Global / utility** (browse, back/fwd/view/shift/eject, load, mic, crossfader, cue, VU) | `GlobalAssignmentConfig midiChannel: 15` |

Message conventions observed on the bus:
- **Buttons** → Note On (velocity **127**) on press, Note Off (velocity 0) on release. All buttons are
  **momentary at the MIDI layer** — any on/off/toggle "state" is Engine-side, not in the hardware message.
- **Absolute knobs/faders** → 7-bit CC, value **0–127**.
- **14-bit controls** (jog, pitch fader) → a **pair** of CCs per update: MSB CC then LSB CC.
- **Detented/relative encoders** (browse, auto-loop, FX select, FX time) → CC where **value 1 = one step
  clockwise, value 127 = one step counter-clockwise** (7-bit signed: +1 / −1).

---

## Complete control map

### Transport & deck controls — per deck (LEFT = ch 2, RIGHT = ch 3)

| Control | Ch | Type | Message | Behavior | Verified |
|---|:---:|---|---|---|---|
| **Play/Pause** | 2 / 3 | Button | Note **10** | momentary (127/0) | ✓ snoop (both decks) |
| **Cue** | 2 / 3 | Button | Note **9** | momentary | official |
| **Sync** | 2 / 3 | Button | Note **8** | momentary; hold = Key Sync | ✓ snoop (both decks) |
| **Jog — touch** | 2 / 3 | Touch button | Note **33** | momentary (palm on top platter) | ✓ snoop (both decks) |
| **Jog — turn** | 2 / 3 | 14-bit rel. encoder | CC **55** (0x37) MSB + CC **77** (0x4D) LSB | **signed relative**: CW → MSB low (0x00…), CCW → MSB **0x7F**; LSB 0–127; scaled by Engine `jogSensitivity` | ✓ snoop (both decks) |
| **Vinyl** | 2 / 3 | Button | Note **35** | momentary; hold = Grid-Cue edit, shift = Slip | ✓ snoop (left) |
| **Pitch Bend −** | 2 / 3 | Button | Note **29** | momentary | ✓ snoop (left) |
| **Pitch Bend +** | 2 / 3 | Button | Note **30** | momentary | ✓ snoop (left) |
| **Auto Loop — push** | 2 / 3 | Button | Note **39** | momentary | ✓ snoop (left) |
| **Auto Loop — turn** | 2 / 3 | Rel. encoder | CC **32** | relative (1 = CW, 127 = CCW) | ✓ snoop (left) |
| **Pitch/Tempo fader** | 2 / 3 | 14-bit absolute fader | CC **31** (0x1F) MSB + CC **75** (0x4B) LSB | absolute 0–127, **inverted** (`invert: true` — top of throw = low value) | ✓ snoop (left) |

### Performance pads & pad-mode — per deck (LEFT = ch 2, RIGHT = ch 3)

| Control | Ch | Type | Message | Behavior | Verified |
|---|:---:|---|---|---|---|
| **Performance pads** | 2 / 3 | RGB pad buttons | Notes **15–22** | momentary, **fixed velocity 127** (not pressure/velocity-sensitive). Bank A = pads 1–4 → notes **15,16,17,18**; Bank B = pads 5–8 → notes **19,20,21,22**. RGB LED set via SysEx (see below). | ✓ snoop (left, all 8) |

> **Pad note = f(bank, pad-position) ONLY — pad mode does not change it.** Verified: pad 1 emits note 15
> identically in Hot Cue, Loop, and Roll modes; the mode is purely Engine-side interpretation. **Bank** is a
> simple 2-state toggle (each press = note 14, flips A↔B; no third bank, so a double-press just toggles
> twice). To interpret a pad press, the Mac brain must track the current **bank** but can ignore the pad **mode**.
| **Hot Cue** (pad mode) | 2 / 3 | Button | Note **11** | momentary | ✓ snoop (left) |
| **Loop** (pad mode) | 2 / 3 | Button | Note **12** | momentary | ✓ snoop (left) |
| **Roll** (pad mode) | 2 / 3 | Button | Note **13** | momentary | ✓ snoop (left) |
| **Bank** | 2 / 3 | Button | Note **14** | momentary — **not in the QML** (`Bank{}` is empty there); discovered by snoop | ✓ snoop (left) — **new fact** |

### Mixer — per channel (Channel 1 / LEFT strip = ch 0, Channel 2 / RIGHT strip = ch 1)

| Control | Ch | Type | Message | Behavior | Verified |
|---|:---:|---|---|---|---|
| **Trim / Channel Level** | 0 / 1 | Absolute pot | CC **3** | 0–127 | ✓ snoop (ch0) |
| **EQ High / Treble** | 0 / 1 | Absolute pot | CC **4** | 0–127 | ✓ snoop (ch0) |
| **EQ Mid** | 0 / 1 | Absolute pot | CC **6** | 0–127 | ✓ snoop (ch0) |
| **EQ Low / Bass** | 0 / 1 | Absolute pot | CC **8** | 0–127 | ✓ snoop (ch0) |
| **Channel fader** | 0 / 1 | Absolute fader | CC **14** | 0–127 | ✓ snoop (ch0) |
| **Channel Cue / PFL** | 0 / 1 | Button | Note **13** | momentary (headphone-cue this channel) | ✓ snoop (ch0) |
| **Sweep FX knob** | 0 / 1 | Absolute pot | CC **11** | 0–127 (center = off; Filter or Wash) | ✓ snoop (ch0) |
| **Sweep FX A** (Filter) | 0 / 1 | Button | Note **14** | momentary | ✓ snoop (ch0) |
| **Sweep FX B** (Wash Out) | 0 / 1 | Button | Note **15** | momentary | ✓ snoop (ch0) |

> Note: on the mixer channel, Note 14 (Sweep FX A) and CC 14 (channel fader) coexist — different message
> types (Note vs CC), so no conflict.

### Global / utility & navigation (ch 15)

| Control | Ch | Type | Message | Behavior | Verified |
|---|:---:|---|---|---|---|
| **Browse encoder — push** | 15 | Button | Note **6** | momentary | ✓ snoop |
| **Browse encoder — turn** | 15 | Rel. encoder | CC **5** | relative (1 = CW, 127 = CCW) | ✓ snoop |
| **Back** | 15 | Button | Note **3** | momentary | ✓ snoop |
| **Forward (FWD)** | 15 | Button | Note **4** | momentary; shift = Quantize | ✓ snoop |
| **View** | 15 | Button | Note **7** | momentary; hold = Control Center | ✓ snoop |
| **Shift** | 15 | Button | Note **8** | momentary (modifier) — same note# as deck Sync but on ch 15 | ✓ snoop |
| **Eject** | 15 | Button | Note **20** | momentary; shift = Source | ✓ snoop |
| **Load — Deck 1** | 15 | Button | Note **1** | momentary | ✓ snoop |
| **Load — Deck 2** | 15 | Button | Note **2** | momentary | official (pending confirm) |
| **Crossfader** | 15 | Absolute fader | CC **14** | 0–127 | ✓ snoop |
| **Cue Mix** (front) | 15 | Absolute pot | CC **12** | 0–127 | ✓ snoop |
| **Phones / Cue Gain** (front) | 15 | Absolute pot | CC **13** | 0–127 | ✓ snoop |
| **Mic 1 On/Off** | 15 | Button | Note **36** | momentary; shift = Talkover (`canToggleTalkover`) | ✓ snoop |
| **Mic 2 On/Off** | 15 | Button | Note **37** | momentary | ✓ snoop |

> **Load channel note:** the QML nests `loadNote` inside the deck block (ch 2/3), but the button was
> observed on **ch 15, note 1** (Deck 1). Documented as observed; Deck 2 (note 2) pending confirm.

### FX section — shared assignable / BPM FX (ch 4)

| Control | Ch | Type | Message | Behavior | Verified |
|---|:---:|---|---|---|---|
| **FX On** ("FX Select On") | 4 | Button | Note **6** | momentary | ✓ snoop |
| **FX Select — push** | 4 | Button | Note **7** | momentary | ✓ snoop |
| **FX Select — touch** | 4 | Touch button | Note **9** | momentary (encoder is touch-capacitive) | ✓ snoop |
| **FX Select — turn** | 4 | Rel. encoder | CC **33** | relative (1 = CW, 127 = CCW) | ✓ snoop |
| **FX Time — push** | 4 | Button | Note **8** | momentary | ✓ snoop |
| **FX Time — touch** | 4 | Touch button | Note **10** | momentary (touch-capacitive) — **not in the QML** | ✓ snoop — **new fact** |
| **FX Time — turn** | 4 | Rel. encoder | CC **34** | relative (1 = CW, 127 = CCW) | ✓ snoop |
| **FX Wet/Dry** | 4 | Absolute pot | CC **4** | 0–127 | ✓ snoop |
| **FX Assign 1** | 4 | Button | Note **11** | momentary (route FX → Deck 1) | ✓ snoop |
| **FX Assign 2** | 4 | Button | Note **12** | momentary (route FX → Deck 2) | ✓ snoop |

### Analog — **no MIDI** (confirmed silent on the bus)

These sit in the analog audio path and emit **nothing** on the control surface (verified by actuating
them while snooping): **Master Level**, **Booth Level**, **Mic 1 Level**, **Mic 2 Level**, **Aux Level**.
(Contrast Cue Mix / Phones, which *are* MIDI — see ch 15 above.)

---

## The five "special" controls — the crux (all confirmed emitting)

The operator's intel flagged five controls that a djay-Pro-style map treats as odd (FX Select On, FX
Assign 1, FX Assign 2 appear unmappable; Mic 1/2 map but don't auto-select). **On the internal bus,
all five send clean momentary MIDI** — nothing is silent at the hardware layer. Their "unmappable"
status is an Engine/USB-MIDI-export-layer filter, not the hardware. **All five are fully usable by our
own downstream projects.**

| Control | Message | Notes |
|---|---|---|
| **FX On** ("FX Select On") | ch 4, note **6** | momentary ✓ |
| **FX Assign 1** | ch 4, note **11** | momentary ✓ |
| **FX Assign 2** | ch 4, note **12** | momentary ✓ |
| **Mic 1 On/Off** | ch 15, note **36** | momentary; no auto-select (Engine-side); shift = Talkover |
| **Mic 2 On/Off** | ch 15, note **37** | momentary; no auto-select |

---

## Bonus: LED / feedback output protocol (from `JP11_Controller_Device.qml`)

The surface is **bidirectional** — the Mac brain can drive the button/pad LEDs by sending messages *to*
client 16:0. From Engine's device file:

- **Simple (single-color) LEDs** — Note On `(channel, index, value)` to light, Note Off to clear.
- **RGB pads/buttons** — SysEx: `F0 00 02 0B 7F 0C 03 00 05 <ch> <index> <R> <G> <B> F7`, where each color
  byte is `floor(pow(c, gamma) * 127)` (gamma ≈ 3.5; pad indices 15–23 use `padGamma`).
- **Init / handshake** (Engine sends at startup): identity request `F0 7E 00 06 01 F7`; power-on button
  state `F0 00 02 0B 7F 0C 42 00 00 F7`; init `F0 00 02 0B 7F 0C 60 00 04 04 01 01 04 F7`; query absolute
  control positions `F0 00 02 0B 7F 0C 04 00 00 F7`.
- On teardown Engine sends Note Off `(0, 118)`.

Full source: `research/engine-jp11-assignments/JP11_Controller_Device.qml`.

---

## Method & reproduction

```bash
# On the deck (survives the flaky link-local as a systemd unit; line-flushed via a pty):
systemd-run --unit=djinn-midi-snoop --collect \
  script -qfc "aseqdump -p 16:0" /data/system/djinn/midi-snoop.log
# 16:0 gains a parallel subscriber (client 131); Engine (129/130) is undisturbed.
# Then actuate each control and read /data/system/djinn/midi-snoop.log.
```

- **Snoop tool:** `aseqdump` (present on device); `amidi -p hw:0,0,0 -d` is the raw-byte fallback.
- **Transport note:** the deck's Ethernet link-local address flaps (connman); a persistent SSH
  `ControlMaster` + a `systemd-run` snoop (not a plain background job) were needed so captures survive
  session drops. See `deck/` for the build/deploy pattern.
- Raw capture log retained on the deck at `/data/system/djinn/midi-snoop.log`.

---

## Machine-readable map

```json
{
  "device": "Denon Prime Go (original, jp11)",
  "bus": {"alsa_seq_client": "16:0", "name": "PRIME GO Control Surface", "raw": "hw:0,0,0", "dev": "/dev/snd/midiC0D0"},
  "channels": {"0": "mixer_ch1_left", "1": "mixer_ch2_right", "2": "deck_left", "3": "deck_right", "4": "fx", "15": "global"},
  "conventions": {
    "button": "NoteOn vel127 press / NoteOff vel0 release (momentary)",
    "abs_cc": "CC value 0-127",
    "rel_encoder": "CC value 1=CW step, 127=CCW step",
    "14bit": "MSB CC then LSB CC pair per update"
  },
  "controls": [
    {"name": "Play/Pause", "section": "transport", "ch": [2,3], "type": "button", "note": 10, "behavior": "momentary", "verified": true},
    {"name": "Cue", "section": "transport", "ch": [2,3], "type": "button", "note": 9, "behavior": "momentary", "verified": false},
    {"name": "Sync", "section": "transport", "ch": [2,3], "type": "button", "note": 8, "behavior": "momentary", "verified": true},
    {"name": "Jog Touch", "section": "jog", "ch": [2,3], "type": "touch_button", "note": 33, "behavior": "momentary", "verified": true},
    {"name": "Jog Turn", "section": "jog", "ch": [2,3], "type": "encoder_14bit_rel_signed", "cc_msb": 55, "cc_lsb": 77, "behavior": "CW=MSB low, CCW=MSB 0x7F; scaled by jogSensitivity", "verified": true},
    {"name": "Vinyl", "section": "deck", "ch": [2,3], "type": "button", "note": 35, "behavior": "momentary", "verified": true},
    {"name": "Pitch Bend -", "section": "deck", "ch": [2,3], "type": "button", "note": 29, "behavior": "momentary", "verified": true},
    {"name": "Pitch Bend +", "section": "deck", "ch": [2,3], "type": "button", "note": 30, "behavior": "momentary", "verified": true},
    {"name": "Auto Loop Push", "section": "deck", "ch": [2,3], "type": "button", "note": 39, "behavior": "momentary", "verified": true},
    {"name": "Auto Loop Turn", "section": "deck", "ch": [2,3], "type": "encoder_rel", "cc": 32, "behavior": "1=CW,127=CCW", "verified": true},
    {"name": "Pitch/Tempo Fader", "section": "deck", "ch": [2,3], "type": "fader_14bit_abs", "cc_msb": 31, "cc_lsb": 75, "behavior": "0-127 inverted", "verified": true},
    {"name": "Performance Pads", "section": "pads", "ch": [2,3], "type": "pad_button", "notes": [15,16,17,18,19,20,21,22], "behavior": "momentary vel127; bankA 15-18, bankB 19-22", "verified": true},
    {"name": "Hot Cue Mode", "section": "pad_mode", "ch": [2,3], "type": "button", "note": 11, "behavior": "momentary", "verified": true},
    {"name": "Loop Mode", "section": "pad_mode", "ch": [2,3], "type": "button", "note": 12, "behavior": "momentary", "verified": true},
    {"name": "Roll Mode", "section": "pad_mode", "ch": [2,3], "type": "button", "note": 13, "behavior": "momentary", "verified": true},
    {"name": "Bank", "section": "pad_mode", "ch": [2,3], "type": "button", "note": 14, "behavior": "momentary (not in QML)", "verified": true},
    {"name": "Trim", "section": "mixer", "ch": [0,1], "type": "pot_abs", "cc": 3, "behavior": "0-127", "verified": true},
    {"name": "EQ High", "section": "mixer", "ch": [0,1], "type": "pot_abs", "cc": 4, "behavior": "0-127", "verified": true},
    {"name": "EQ Mid", "section": "mixer", "ch": [0,1], "type": "pot_abs", "cc": 6, "behavior": "0-127", "verified": true},
    {"name": "EQ Low", "section": "mixer", "ch": [0,1], "type": "pot_abs", "cc": 8, "behavior": "0-127", "verified": true},
    {"name": "Channel Fader", "section": "mixer", "ch": [0,1], "type": "fader_abs", "cc": 14, "behavior": "0-127", "verified": true},
    {"name": "Channel Cue/PFL", "section": "mixer", "ch": [0,1], "type": "button", "note": 13, "behavior": "momentary", "verified": true},
    {"name": "Sweep FX Knob", "section": "mixer", "ch": [0,1], "type": "pot_abs", "cc": 11, "behavior": "0-127", "verified": true},
    {"name": "Sweep FX A (Filter)", "section": "mixer", "ch": [0,1], "type": "button", "note": 14, "behavior": "momentary", "verified": true},
    {"name": "Sweep FX B (Wash)", "section": "mixer", "ch": [0,1], "type": "button", "note": 15, "behavior": "momentary", "verified": true},
    {"name": "Browse Push", "section": "global", "ch": [15], "type": "button", "note": 6, "behavior": "momentary", "verified": true},
    {"name": "Browse Turn", "section": "global", "ch": [15], "type": "encoder_rel", "cc": 5, "behavior": "1=CW,127=CCW", "verified": true},
    {"name": "Back", "section": "global", "ch": [15], "type": "button", "note": 3, "behavior": "momentary", "verified": true},
    {"name": "Forward", "section": "global", "ch": [15], "type": "button", "note": 4, "behavior": "momentary", "verified": true},
    {"name": "View", "section": "global", "ch": [15], "type": "button", "note": 7, "behavior": "momentary", "verified": true},
    {"name": "Shift", "section": "global", "ch": [15], "type": "button", "note": 8, "behavior": "momentary", "verified": true},
    {"name": "Eject", "section": "global", "ch": [15], "type": "button", "note": 20, "behavior": "momentary", "verified": true},
    {"name": "Load Deck 1", "section": "global", "ch": [15], "type": "button", "note": 1, "behavior": "momentary", "verified": true},
    {"name": "Load Deck 2", "section": "global", "ch": [15], "type": "button", "note": 2, "behavior": "momentary", "verified": false},
    {"name": "Crossfader", "section": "global", "ch": [15], "type": "fader_abs", "cc": 14, "behavior": "0-127", "verified": true},
    {"name": "Cue Mix", "section": "global", "ch": [15], "type": "pot_abs", "cc": 12, "behavior": "0-127", "verified": true},
    {"name": "Phones/Cue Gain", "section": "global", "ch": [15], "type": "pot_abs", "cc": 13, "behavior": "0-127", "verified": true},
    {"name": "Mic 1 On/Off", "section": "global", "ch": [15], "type": "button", "note": 36, "behavior": "momentary; shift=Talkover", "verified": true},
    {"name": "Mic 2 On/Off", "section": "global", "ch": [15], "type": "button", "note": 37, "behavior": "momentary", "verified": true},
    {"name": "FX On", "section": "fx", "ch": [4], "type": "button", "note": 6, "behavior": "momentary", "verified": true},
    {"name": "FX Select Push", "section": "fx", "ch": [4], "type": "button", "note": 7, "behavior": "momentary", "verified": true},
    {"name": "FX Select Touch", "section": "fx", "ch": [4], "type": "touch_button", "note": 9, "behavior": "momentary", "verified": true},
    {"name": "FX Select Turn", "section": "fx", "ch": [4], "type": "encoder_rel", "cc": 33, "behavior": "1=CW,127=CCW", "verified": true},
    {"name": "FX Time Push", "section": "fx", "ch": [4], "type": "button", "note": 8, "behavior": "momentary", "verified": true},
    {"name": "FX Time Touch", "section": "fx", "ch": [4], "type": "touch_button", "note": 10, "behavior": "momentary (not in QML)", "verified": true},
    {"name": "FX Time Turn", "section": "fx", "ch": [4], "type": "encoder_rel", "cc": 34, "behavior": "1=CW,127=CCW", "verified": true},
    {"name": "FX Wet/Dry", "section": "fx", "ch": [4], "type": "pot_abs", "cc": 4, "behavior": "0-127", "verified": true},
    {"name": "FX Assign 1", "section": "fx", "ch": [4], "type": "button", "note": 11, "behavior": "momentary", "verified": true},
    {"name": "FX Assign 2", "section": "fx", "ch": [4], "type": "button", "note": 12, "behavior": "momentary", "verified": true}
  ],
  "analog_no_midi": ["Master Level", "Booth Level", "Mic 1 Level", "Mic 2 Level", "Aux Level"]
}
```
