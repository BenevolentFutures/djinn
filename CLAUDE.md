# CLAUDE.md — Djinn

## What this is

Djinn takes **total root ownership of a Denon Prime Go** and turns it into a documented, agent-drivable
foundation for two downstream projects: **Sekhem** (an esoteric, personality-full physical programming
interface — physical control over the machine; its Prime-Go instance is **Sekhem Prime**) and **Hathor**
(a from-scratch all-in DJ player running on the metal). This repo is the **break-in and the base only** —
it does not build either. Read `README.md` and `research/PHASE1-FINDINGS.md` first.

## Operating principles

- **Highly automated.** Build every step so an agent can drive AND validate it end to end: unpack → mod →
  repack → verify → recover. Prefer scripts in `tools/` over one-off commands. Round-trip the stock image
  byte-for-byte in tests before trusting any repack.
- **Zero-risk until the gate.** All firmware analysis and image-building touches no hardware and is
  always safe. The ONLY irreducibly-physical, irreversible-ish step is flashing the deck.
- **The flash gate (hard rule).** Do NOT flash the physical Prime Go until: (1) a proven recovery kit is
  in hand (stock image staged + `rkdeveloptool` maskrom path rehearsed + written rollback runbook), and
  (2) the operator has picked a maintenance window that is not before a gig. This is Atin's gigging deck
  (his call, made 2026-07-14); recovery-first is the trade for skipping the UART safety net.
- **Never debug on the live device speculatively.** No blind flashes, no "just try it." Everything is
  reasoned out and validated against extracted images first.

## Hard-won technical facts (from Phase 1)

- Device: **original** Prime Go (not Go+). Board rev ∈ {jp07, jp08, jp11}; **confirm at root time** via
  `cat /proc/device-tree/compatible` — do not assert jp11 as fact (it's an inference from the 2.0.2 FIT).
- Firmware is **unsigned at every version incl. latest 5.0.3** — SHA1 integrity only. Repack-and-flash works.
- **Target = modded 5.0.3** (latest; no downgrade). `AZ01` container format fully decoded in the findings
  doc. Fallback = 3.4.0 (last old-FIT format, community-proven).
- SoC = Rockchip → `rkdeveloptool` maskrom recovery (installed). Nearly unbrickable.
- **Sekhem seam:** `engine.service` runs `/usr/Engine/Scripts/runengine`, a **Qt 6.7.2 app on eglfs
  (DRM/KMS)** — `/dev/fb0` is legacy fbdev, writable once Engine is stopped; controls arrive as internal
  MIDI. Screen ownership + touch input PROVEN on-device 2026-07-17 (`research/PHASE5-substrate.md`,
  `deck/`). Mask/replace it to own the screen + read the controls.
- **Recovery shell:** UART serial console on `ttyS2` (solder pads).
- Get a shell via: repack rootfs with our SSH authorized_keys + sshd-at-boot, flash official updater path.

## Tooling (installed on this Mac)

`u-boot-tools`, `dtc`, `binwalk`, `e2fsprogs` (debugfs at `/opt/homebrew/opt/e2fsprogs/sbin/debugfs`),
`xz`, `fastboot`, `rkdeveloptool`.

## Webcam validation (eyes on the deck)

A **Logitech HD Pro Webcam C920** is aimed at the Prime Go's screen so an agent can *see* the physical
UI and validate work loopily. Check it's present, then grab a frame:

```bash
# Confirm the C920 is attached and find its avfoundation index (expect "[1] HD Pro Webcam C920")
ffmpeg -f avfoundation -list_devices true -i "" 2>&1 | grep -i webcam

# Capture one frame; read the JPG to see the deck screen + controls
ffmpeg -y -f avfoundation -video_size 1920x1080 -i "1" -frames:v 1 /tmp/deck.jpg
```

Index is usually `1` but is **not fixed** — re-run the list if the capture fails. Ambient light can blow
out the right side; drop exposure via UVC controls if the screen text washes out.

It's **highly likely the rig is still set up like this**, but there's some chance the desk got rearranged
or the camera nudged — if the frame isn't looking at the deck screen, say so rather than guessing.

**Expectation:** as soon as you get going in any real programming session on this project, use the webcam
setup to *validate the work you've done* — close your own loop, eyes on the physical result, maximize
autonomous capability.

## Autonomy posture

This is Atin's **personal** project — **be highly autonomous.** Push ahead as far as you can, make the best
call you can with the information you have, auto-merge, keep moving. Don't stall for permission on things
you can reason through and validate yourself. The one hard stop remains the **flash gate** (see the operating
principles above) — everything short of physically flashing the deck, you own end to end.

## The living status map

`STATUS.html` (repo root) is the **canonical at-a-glance mission console** — a Denon-Prime-deck-styled map
of every phase (done / active / gated / queued), the substrate facts, the toolchain, the risk levels, and
the downstream projects. **Keep it current: update it at every phase boundary** — whenever a pad flips state,
the jog-wheel percentage moves, the image sha256 changes, or a risk level shifts. It *summarizes* the source
docs (`ROADMAP.md`, `research/CHECKPOINT-*.html`, `firmware/MANIFEST.md`); don't let it drift from them.
Open it with `open STATUS.html`.

## Conventions

- Clean Python for the packer/tools; type hints where they clarify; tests for the pack/unpack round-trip.
- Large/proprietary binaries (`*.img`, extracted `*.ext`/`*.bin`) stay gitignored; document provenance +
  sha256 in `firmware/MANIFEST.md`, never commit the blobs.
- This is a Gregorovich project with its own repo (not the monorepo). Personality lives in conversation,
  not in code/commits.
