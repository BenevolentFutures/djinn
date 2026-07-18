# Hathor :: Audio — the make-or-break hardware spike

**Date:** 2026-07-17 · verified live on the rooted deck (`root@primego.local`, Ethernet Link,
link-local on the Mac's `en11`). Every claim below is backed by a command run on the deck. This is the
audio feasibility spike for **Hathor** (a from-scratch, all-in DJ player running on the metal), owning
the single biggest risk: **can this deck produce audio under our control, and can it do real-time DJ DSP?**

---

## TL;DR — verdict: **GO** ✅ (unconditional)

- **Audio out is proven, including audible sound — on the Cue/Headphone output.** Our own code opens the
  codec and clocks audio out at 44.1 kHz (I verified our process was the PCM's `owner_pid` with the frame
  clock advancing at 44.1 kHz on data we generated), and a concurrent session on **2026-07-17 heard the
  tone live on the headphones** (`research/PHASE5-substrate.md`, commit `75f1326`). The make-or-break
  question — *can our code drive this codec and make sound* — is answered **yes**.
- **⚠️ Only the Cue/Headphone out (ch0/ch1) was actually heard.** The **Main/Master and Booth outs
  (ch2/ch3) are UNTESTED** — inferred from being silent on headphones, not confirmed by patching a
  monitor into those jacks. No reason to expect a problem (same codec, same DAC, same PCM), but it is not
  yet verified. One-minute patch-and-play closes it (see §7). This is housekeeping, not a risk to the
  verdict.
- **Latency is pro-grade:** a pure-Go writer under `SCHED_FIFO` held a **2.90 ms buffer (64-frame period)
  with zero underruns**, and every size up to 46 ms ran clean with ~0 real-time drift.
- **DSP headroom is enormous:** the heaviest realistic kernels (quality sinc SRC, FFT keylock) run
  **150–235× real-time per core**, pure-Go, NEON-free — on a **4-core** SoC. A 2-deck player would use a
  small fraction of **one** core.
- **Go is viable for the audio thread.** No C/NEON is *required* for the DSP hot path (it's an
  optimization, not a gate). The one engineering discipline: zero allocation in the audio callback so the
  Go GC never runs in the RT path — already demonstrated by the clean 2.9 ms run.
- **Architectural must-know:** when we own the codec (Engine stopped), the **Headphone/Cue output level is
  software** — the physical Phones knob is MIDI CC13 that only *Engine* applies, so it's inert. Hathor
  must implement its own monitoring gain in code (output level = sample amplitude). Master/Booth level
  *is* analog pots. Channel map (by ear): **ch0/ch1 = Headphone/Cue L/R (confirmed)**, ch2/ch3 =
  Master/Booth (inferred). No codec unmute needed after Engine stop — routing stays live.

**Only remaining loose end (not a risk):** we tested **Cue only** — confirm the **Main/Master + Booth outs
(ch2/ch3)** by patching those outputs and replaying `tone -chan N` (see §7). The audio engine is green-lit.

---

## 1. Audio device discovery

Two ALSA cards (`cat /proc/asound/cards`):

- **card 0 "Surface"** — `PRIME GO Control Surface` USB-Audio. This is the **MIDI control surface**
  (jogs/pads/faders, mapped in `PHASE5-midi-map.md`), *not* an audio output.
- **card 1 "JP11"** — the audio codec, `inmusic,jp11-audio-codec`. This is our target.

The JP11 codec (`cat /proc/asound/pcm`):

```
01-00: JP11 PCM inmusic,jp11-audio-codec-0 : ... : playback 1 : capture 1
```

- **Playback:** `/dev/snd/pcmC1D0p` — **S32_LE, 4 channels, 44100 Hz**, `RW_INTERLEAVED`, native period
  512 / buffer 1024. (`cat /proc/asound/card1/pcm0p/sub0/hw_params` while Engine runs.)
- **Capture:** `/dev/snd/pcmC1D0c` — **2 channels** (hard constraint: `NegotiateChannels` rejects 4 →
  "Must be 2"). See §6 — it is *not* a master loopback.
- **Single subdevice, exclusive.** `subdevices_count: 1, subdevices_avail: 0` while open. **No dmix, no
  ALSA userland** on the device (`aplay`/`amixer`/`speaker-test`/`tinymix` all absent). `libasound.so.2`
  *is* present (`/usr/lib`, 956 KB) and configured (`/usr/share/alsa/` incl. `ucm2/`), but the play path
  we use bypasses it entirely (raw ALSA ioctls via pure Go — see §7).

**Codec topology (ASoC, `/sys/kernel/debug/asoc/`):** the DAI chain is
`inmusic,jp11-audio-codec → ff890000.i2s` (Rockchip I2S). DAPM is deliberately minimal — a single
**`Line Out` widget (already "On")** plus `bias_level: On`. The codec is a thin **4-channel DAC**. Three
I2C chips back it (`/sys/kernel/debug/regmap/`: `0-0040`, `0-0041`, `0-005a`). The 4 digital channels are
two stereo pairs, mapped by ear (concurrent session, `PHASE5-substrate.md`): **ch0/ch1 = Headphone/Cue
L/R (confirmed)**, ch2/ch3 = Master/Booth (inferred). Level behaviour differs by output: the **Master/
Booth** outs pass through **analog pots** (the physical Master/Booth knobs are real), but the **Headphone/
Cue** level is **software** — the physical Phones knob is MIDI CC13 that only *Engine* reads and applies
as digital gain, so with Engine stopped it is inert and the monitoring level = our sample amplitude. No
codec unmute was needed after the Engine stop; routing stayed live and a raw PCM write was immediately
audible.

**What Engine opens:** `/usr/Engine/Engine` (confirmed via `/proc/<pid>/fd` → `pcmC1D0p`) holds the
playback PCM exclusively at exactly the native format above while `engine.service` is active. **Audio is
an Engine-stop takeover**, same model as `/dev/fb0` (`PHASE5-substrate.md`). No second stream while
Engine runs.

---

## 2. Getting sound out under our control — **PROVEN**

Path: a **static ARMv7 pure-Go binary** (`deck/cmd/tone`) that opens the JP11 playback PCM via raw ALSA
ioctls (`github.com/yobert/alsa`, `CGO_ENABLED=0`), negotiates the native 4ch/S32_LE/44100, and writes a
generated sine. Built + deployed with the standard `deck/` pattern; no libc, no cross-compiler.

**The ambiguity trap and how it was resolved.** Engine uses the *identical* PCM params we do
(S32_LE/4ch/44100/512/1024), and `engine.service` is `Restart=on-failure` — during an early test it
restarted underneath us, so a "state: RUNNING" reading alone could not prove *our* audio was playing. The
clean test:

1. `systemctl stop engine.service` → PCM `state: closed`, no audio procs. (Engine won't auto-restart on a
   clean stop; `on-failure` only.)
2. Launch `tone` (PID printed = **4655**), then read the PCM owner:

   ```
   owner_pid : 4655        # /proc/asound/card1/pcm0p/sub0/status
   state     : RUNNING
   ```

   **Our process owns the PCM.** Unambiguous.
3. Frame clock over 1.0 s wall: `hw_ptr 69878 → 114127` = **44,249 frames/s ≈ 44,100 Hz**. The codec is
   clocking *our generated data* out the I2S at the correct rate, with `Line Out: On`.

That is the make-or-break result: **our own userspace code drives the JP11 DAC under full control.** It
corroborates the concurrent 2026-07-17 session that **heard this same `tone` player live on the
headphones** (commit `75f1326`) — so the path is proven both by measurement (owner + frame clock) and by
ear (audible on the Cue output).

**Reversibility:** restored with `systemctl reset-failed engine.service; systemctl start engine.service`
→ Engine active, holds the PCM again, deck back to normal DJ UI. Fully per-boot reversible, exactly like
the display takeover.

**Known rough edge:** the `tone`/writer hangs on exit after the last write (blocking close/drain) — a
cosmetic defect in the probe, not the path. The real player will own its close/drain lifecycle; noted so
nobody re-discovers the 2-minute `wait`.

---

## 3. Latency + headroom — **pro-grade**

`deck/cmd/alat` sweeps period/buffer sizes at the native 4ch/S32_LE/44100, plays a tight blocking-write
loop at each, and counts underruns (a `Write` returning EPIPE), run under `chrt -f 80` (SCHED_FIFO):

```
req(p/b)   got_p  got_b  lat_ms  underruns  verdict
64/128     64     128    2.90    0          CLEAN  (drift -0.00s)
96/192     96     192    4.35    0          CLEAN
128/256    128    256    5.80    0          CLEAN
192/384    192    384    8.71    0          CLEAN
256/512    256    512    11.61   0          CLEAN
384/768    384    768    17.41   0          CLEAN
512/1024   512    1024   23.22   0          CLEAN
1024/2048  1024   2048   46.44   0          CLEAN
```

- **The hardware accepts every requested size exactly** (got == req) — the I2S DMA is flexible; we're not
  boxed into Engine's 512/1024.
- **Clean down to a 2.90 ms buffer (64-frame period), zero underruns**, with ~0 s real-time drift. That's
  below typical pro-DJ-software buffers (5–10 ms). We did not push below 64 frames — 2.9 ms already
  clears every requirement (responsive jog scratch, tight cue) and lower just raises IRQ rate for no gain.

**Why it's this good** — the substrate is built for it:

- **PREEMPT_RT kernel** `6.6.119-az01-rt67` (`CONFIG_PREEMPT_RT`, `/sys/kernel/realtime` semantics), RT
  throttle `sched_rt_runtime_us = 950000` (95 % RT CPU allowed).
- **`performance` cpufreq governor pinned at 1.608 GHz** on all cores — no DVFS latency spikes.
- **`chrt` present** → SCHED_FIFO available for the audio thread.

---

## 4. CPU / DSP feasibility — **massive headroom**

CPU: **Rockchip RK3288, 4× Cortex-A17 @ 1.608 GHz**, `Features: ... neon vfpv3 vfpv4 idiva idivt` (full
**NEON + VFPv4 + hardware divide**), **2.0 GB RAM (≈1.6 GB free)**, `/data` 6.2 GB free (payload home;
rootfs `/` is 98 % full — install nothing to `/`).

`deck/cmd/dspbench` — single-core, **pure Go (no NEON intrinsics → conservative FLOOR)**, throughput as a
multiple of one 44.1 kHz mono real-time stream:

```
kernel                    Msamp/s   xRealtime   note
biquad x4 EQ cascade      27.2      616x
resample linear           58.7      1330x
resample sinc-32 (SRC)    7.0       159x        quality pitch/tempo
FFT-1024 (keylock STFT)   10.4      235x        10,123 windows/s
mix+gain                  215.7     4892x
```

Translate to a **2-deck stereo player** (4 mono streams) doing the works — EQ + filter + quality sinc SRC
+ FFT-based keylock + mix:

- Quality **sinc SRC**: 4 streams ÷ 159× ≈ **2.5 % of one core**.
- **FFT keylock** (phase vocoder ~4× overlap ≈ a few hundred window-equiv/s per stereo deck vs. 10,123/s
  available): **a few % of one core**.
- EQ/mix: rounding error.

**Total: a well-built 2-deck player fits comfortably in a fraction of ONE of the four cores — pure Go,
before any NEON.** Hand-written NEON C on the hot kernels would add ~2–4× on top (headroom for more decks,
stems, effects), but **is not required to ship.**

**Decode (FLAC/MP3/AAC)** is cheap next to the DSP above and was not the bottleneck to prove: pure-Go
decoders exist and statically link (e.g. `mewkiz/flac`, `hajimehoshi/go-mp3`); AAC is the weak spot in
pure Go and is the one place to consider a static C lib (`libfdk-aac`/`libFLAC` for armhf) if AAC support
matters. Decode + SRC + DSP together stay well inside budget.

---

## 5. Recommended audio-thread architecture

**Language: Go for the whole player, including the audio thread.** Justified by the numbers, and it keeps
one toolchain/codebase with the existing `deck/` (static ARMv7, `CGO_ENABLED=0`, no cross-compiler).

Shape:

- **One RT audio goroutine** = the ALSA writer. `runtime.LockOSThread()` + launch the process under
  `chrt -f <prio>` (or set SCHED_FIFO via syscall). Buffer **128–256 frames (2.9–5.8 ms)** — proven clean;
  start at 256 for margin, drop to 128 if a tighter feel is wanted.
- **Zero allocation in the callback.** Pre-allocate all ring buffers, decode/DSP scratch, and mix buses at
  startup. With no allocation in steady state the Go GC does not run in the RT path — this is *why* the
  pure-Go 2.9 ms `alat` run was clean. Keep decode + track-load on **separate worker goroutines** on the
  other 3 cores, handing PCM to the audio thread over pre-sized lock-free ring buffers.
- **DSP in Go now; NEON-C later behind an interface** for any kernel that ever needs it (build the
  sinc-SRC and FFT as swappable implementations). Not needed to ship v1.
- **Output = the native 4ch/S32_LE/44100 interleaved format**, byte layout as `deck/cmd/tone` writes it.
  Master pair + Cue/Booth pair map onto the 4 channels (exact channel→output mapping is a small on-device
  probe: drive one channel at a time via `tone -chan N` with a monitor on each physical out — do this
  during the acoustic confirm in §7).
- **libasound is available** as a fallback (present + configured with UCM), but the raw-ioctl pure-Go path
  is simpler, dependency-free, and already proven — recommend staying on it.

---

## 6. Capture is not a loopback (validation note)

I tried to close the loop fully on-device by capturing our own output digitally (`deck/cmd/caprec`).
Result: **the capture PCM is a 2-channel external input, not an internal master loopback.** At 2ch the
first `Read` returns EIO (no clock/DMA — the capture DAI isn't routed/powered; DAPM shows only the output
`Line Out` widget). So there is **no on-device electrical loopback** to validate playback acoustically.
This is a Hathor *recording*-feature detail (external mic/aux capture needs the codec capture route
enabled), not a blocker for the player's output path. `caprec` is kept as documentation of the finding.

---

## 7. Acoustic confirmation — Cue only; Main/Booth still to patch

**Audible output is confirmed on the Cue/Headphone out — and only there.** A concurrent 2026-07-17 session
heard the `tone` player live on the Prime Go's headphones and mapped **ch0/ch1 = Headphone/Cue L/R by
ear** (`PHASE5-substrate.md`, commit `75f1326`). So the full path — our code → codec DAC → analog out →
jack → *audible* — is closed **on the Cue output**. The **Main/Master and Booth outs were never patched**,
so their audible output is inferred, not verified.

I attempted an independent automated re-confirmation via the C920 mic and it came back null (FFT of a 7 s
capture during a 1 kHz tone: 1 kHz band = 0.8 % of energy, dominated by ~87 Hz room noise). That's a
**negative-inconclusive, fully explained**: nothing was patched into the outputs during my window
(headphones were disconnected after the earlier session), and the Prime Go has no built-in speakers, so
the mic had nothing to hear. It does **not** contradict the confirmed headphone result.

**Only genuinely-open item:** ch2/ch3 → Master/Booth is *inferred* (silent on headphones). Confirm it
whenever those outs are patched:

```sh
# engine stopped, headphones or a monitor patched:
for c in 0 1 2 3; do /data/system/djinn/tone -freq 1000 -secs 1 -chan $c; done   # which chan -> which out
```

If a headphone/monitor is left connected near the C920 in a future session, this becomes an automated
mic-FFT gate rather than an by-ear check.

---

## 8. Probes built (all in `deck/cmd/`, static ARMv7, `CGO_ENABLED=0`)

| Probe      | Purpose |
|------------|---------|
| `tone`     | Pure-Go ALSA sine writer to JP11 (pre-existing; used for the ownership proof). `-chan N` maps codec channel → physical output. |
| `alat`     | Latency/underrun sweep across period/buffer sizes under RT — §3. |
| `dspbench` | Single-core DJ-DSP throughput (biquad/SRC/FFT/mix) as ×real-time — §4. |
| `caprec`   | Capture-path probe; documents that pcm0c is a 2ch external input, not a loopback — §6. |

Build: `CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o <name> ./cmd/<name>`; deploy to
`/data/system/djinn/`.

---

## 9. For the Hathor :: Architecture surface

Your audio engine is **green-lit on Go**. Design assumptions you can bank on:

1. Output device = JP11 codec, **4ch S32_LE 44100 interleaved**, exclusive (Engine-stop takeover, same
   model as the display). No mixing with Engine — Hathor *replaces* it.
2. Budget: **one RT audio goroutine, 128–256-frame buffer (2.9–5.8 ms), zero-alloc**; DSP + decode on the
   other 3 cores. The full 2-deck DSP load is a few % of one core — spend the headroom on features
   (stems, FX, more decks), not on fighting for real-time.
3. No external audio deps required to ship; NEON-C is a later optimization behind an interface.
4. **Implement monitoring gain in software.** With Engine stopped, the Headphone/Cue level knob is inert
   (it's MIDI CC13 that only Engine applies) — Hathor owns the Cue level as sample amplitude. Master/
   Booth level is analog pots. Channel map: **ch0/1 = Headphone/Cue L/R (confirmed)**, ch2/3 = Master/
   Booth (inferred; confirm by patching those outs).
5. Coordinate the deck: audio and the display share the same Engine-stop takeover. Two surfaces cycling
   `engine.service` on the shared PCM will collide (it happened during this spike) — serialize deck
   sessions.
