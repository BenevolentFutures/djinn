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

## Phase 2 — The modded rootfs (zero risk) ✅ DONE (2026-07-14, offline portion)
- [x] ext2 edit pipeline via **`debugfs` write-mode** (native macOS) — reproducible + scripted; `e2fsck` clean.
- [x] Inject the **Djinn ed25519 key** (`~/.gregorovich/djinn/id_djinn`) into `/root/.ssh/authorized_keys`
      (stock CA line kept); **enable sshd** via a `multi-user.target.wants` symlink (OpenSSH already shipped).
- [x] Set a known **root password** (SHA-512 in `/etc/shadow`, UART lifeline); add `/opt/djinn/` payload dir.
- [x] **Persistence (baked layer — reliable):** `djinn-reapply.service` enabled by a symlink baked into the
      LOWER rootfs, so it runs on **every boot of our image** and re-applies access after the per-boot overlay
      wipe. Idempotency + never-fail-boot re-verified in a path-rewritten sandbox (3× → exit 0, single root
      shadow line).
- [x] Produce `firmware/PRIMEGO-5.0.3-djinn.img` (sha256 `b0ced685…e206d`); digests OK; **round-trip proven**
      (re-carve from the modded image → every change survives). One-command build: `tools/build_djinn_image.py`;
      independent check: `tools/validate_djinn_image.py`.
- [ ] ⚠️ **Post-update self-heal — UNVERIFIED, likely ineffective** (P2 review 2026-07-14): the `/data` kit
      writes an enablement unit into the `/etc` overlay's non-wiped `systemd/` subtree, but this deck has **no
      initramfs** (`bootz … -`) and **nothing runs `systemctl daemon-reload`** after `etc.mount`, so a fresh
      systemd coldplugs `multi-user.target.wants` from the STOCK lower `/etc` and **may never schedule an
      overlay-only unit**. Files survive the wipe on disk; being *scheduled* is the gap. **Reliable post-update
      recovery = re-flash the modded image** (see `RUNBOOK.md`). Boot-gated to Phase 4 to confirm/refute.
- [x] Fold Phase 1 recon corrections back into `PHASE1-FINDINGS.md`.

## Phase 3 — The recovery kit (zero risk, MANDATORY before any flash) ✅ DONE (2026-07-14)
- [x] Stage stock `PRIMEGO-5.0.3.img` as the known-good restore — sha256 re-verified
      (`c1e58d66…a5a1`), digests OK; the AZ01 restore + official-updater rollback path documented.
- [x] Verify recovery tooling: `rkdeveloptool` **ver 1.32** ✅ runs (device-absent = "not found any
      devices!"); `fastboot` **36.0.0** ✅ present. inMusic fastboot unbrick sequence
      (`oem inmusic-unlock-magic-…` → `flash rootfs`) documented. Prime Go **firmware-update-mode combo
      resolved**: *hold `‹ Load` + `Load ›`, then power*.
  - [ ] ⚠️ **Boot-gated / not-armed:** maskrom needs the **proprietary Denon RK3288 loader** (not in hand)
        and the Prime Go's **maskrom pad location** (undocumented) — flagged in `RUNBOOK.md` §4b. Not a
        blocker for the rootfs-only flash (AZ01 has no bootloader partition → can't brick U-Boot).
- [x] Written `RUNBOOK.md`: flash steps, expected screens, failure-signature table, exact rollback per
      mode (official re-flash → fastboot → maskrom), UART lifeline, and the verified-offline vs. boot-gated
      ledger.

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
- ~~Persistence~~ **DECIDED (2026-07-14, revised by P2 review):** bake into the image **AND** attempt a `/data`
  re-apply via `djinn-reapply.service`. The **baked layer is the one we rely on** — enabled from the lower
  rootfs, it runs every boot of our image and survives the per-boot overlay wipe. The `/data` self-heal kit
  (which the AZ01 update never touches) is **best-effort insurance whose scheduling after an official update is
  unproven** (no initramfs + no post-mount `daemon-reload` → overlay-only unit may not coldplug); **re-flashing
  the modded image is the canonical post-update recovery.** (`az01-script-runner` was evaluated as a hook and
  rejected — it is a UDP `127.0.0.1:8080` → `system()` listener, not a directory scanner.)
