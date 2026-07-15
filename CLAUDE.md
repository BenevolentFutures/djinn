# CLAUDE.md — Djinn

## What this is

Djinn takes **total root ownership of a Denon Prime Go** and turns it into a documented, agent-drivable
foundation for two downstream projects: **Tower 1** (an esoteric, personality-full physical programming
interface) and **Tower 2** (a from-scratch all-in DJ player running on the metal). This repo is the
**break-in and the base only** — it does not build the towers. Read `README.md` and
`research/PHASE1-FINDINGS.md` first.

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
- **Tower-1 seam:** `engine.service` runs `/usr/Engine/Scripts/runengine`, a Qt5 app drawing to
  `/dev/fb0`; controls arrive as internal MIDI. Mask/replace it to own the screen + read the controls.
- **Recovery shell:** UART serial console on `ttyS2` (solder pads).
- Get a shell via: repack rootfs with our SSH authorized_keys + sshd-at-boot, flash official updater path.

## Tooling (installed on this Mac)

`u-boot-tools`, `dtc`, `binwalk`, `e2fsprogs` (debugfs at `/opt/homebrew/opt/e2fsprogs/sbin/debugfs`),
`xz`, `fastboot`, `rkdeveloptool`.

## The living status map

`STATUS.html` (repo root) is the **canonical at-a-glance mission console** — a Denon-Prime-deck-styled map
of every phase (done / active / gated / queued), the substrate facts, the toolchain, the risk levels, and
the downstream towers. **Keep it current: update it at every phase boundary** — whenever a pad flips state,
the jog-wheel percentage moves, the image sha256 changes, or a risk level shifts. It *summarizes* the source
docs (`ROADMAP.md`, `research/CHECKPOINT-*.html`, `firmware/MANIFEST.md`); don't let it drift from them.
Open it with `open STATUS.html`.

## Conventions

- Clean Python for the packer/tools; type hints where they clarify; tests for the pack/unpack round-trip.
- Large/proprietary binaries (`*.img`, extracted `*.ext`/`*.bin`) stay gitignored; document provenance +
  sha256 in `firmware/MANIFEST.md`, never commit the blobs.
- This is a Gregorovich project with its own repo (not the monorepo). Personality lives in conversation,
  not in code/commits.
