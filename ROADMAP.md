# Djinn — Roadmap

The goal: a **highly automated** conquest that ends with a clean, owned, documented foundation. Every
phase below should be agent-drivable and self-validating. The only human-gated step is the physical flash.

## Phase 0 — Recon ✅ DONE (zero risk)
- [x] Confirm original Prime Go firmware is unsigned — verified through **latest 5.0.3** (SHA1 only).
- [x] Decode the `AZ01` (Engine OS 5) container format end to end.
- [x] Locate the screen seam (`engine.service` → Qt/`/dev/fb0`) and UART shell (`ttyS2`).
- [x] Install firmware + recovery tooling (`rkdeveloptool` et al.).

## Phase 1 — The AZ01 toolchain ✅ DONE (zero risk)
- [x] `tools/az01.py` — unpack an AZ01 image into its partitions (header, splash, recoverysplash, rootfs).
- [x] Repack partitions → AZ01 image with correct sha1s + size fields.
- [x] **Round-trip test:** unpack→repack stock 5.0.3 → byte-for-byte identical (sha256 match). Confirmed.
- [x] Hermetic test suite (`tests/test_az01.py`, 7 tests, ~0.3s) + real-image smoke.
- [ ] Also support the old FIT format (3.4.0) via mkimage/dumpimage for fallback (deferred; not needed for 5.0.3 path).

## Phase 2 — The modded rootfs (zero risk)
- [ ] ext2 edit pipeline (debugfs write, or a Linux container with loop-mount) — reproducible + scripted.
- [ ] Inject operator SSH `authorized_keys`; enable sshd (or dropbear) as a boot service.
- [ ] Set a known root credential; add a minimal `djinn` payload dir for our binaries/scripts.
- [ ] Produce `firmware/PRIMEGO-5.0.3-djinn.img`; re-verify it unpacks cleanly and hashes check.

## Phase 3 — The recovery kit (zero risk, MANDATORY before any flash)
- [ ] Stage stock `PRIMEGO-5.0.3.img` as the known-good restore.
- [ ] Rehearse/verify the `rkdeveloptool` maskrom path + inMusic fastboot unbrick; document pin/button entry.
- [ ] Written `RUNBOOK.md`: flash steps, expected screens, failure signatures, exact rollback.

## Phase 4 — First flash 🔒 HUMAN-GATED
- [ ] Operator confirms deck is on stock 5.0.3 (update via official path first if below).
- [ ] Operator picks a maintenance window (not before a gig).
- [ ] Flash modded image via the official updater path → confirm **SSH root**.
- [ ] Read `/proc/device-tree/compatible` → record the real board rev (jp07/08/11).

## Phase 5 — Own the screen + controls (the handoff surface)
- [ ] Coexist-or-replace strategy for `engine.service`; prove we can draw arbitrary pixels to `/dev/fb0`.
- [ ] Tap the internal MIDI bus → read every physical control.
- [ ] Package a clean, documented API/base layer → **hand off to Tower 1 and Tower 2.**

---
### Open decisions
- Screen strategy: fully replace Engine, or coexist as an alt "Djinn mode"?
- Persistence: bake changes into firmware (survives updates? no — stock update overwrites) vs an overlay
  in `/media/az01-internal/` that re-applies. Decide before Phase 2 finalizes.
