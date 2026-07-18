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
- [x] Produce `firmware/PRIMEGO-5.0.3-djinn.img` (sha256 `6bd82972…4837d`); digests OK; **round-trip proven**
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

## Phase 4 — First flash ✅ DONE (2026-07-17) — ROOT ACHIEVED
- [x] Deck was on **5.0.1**; dry-run flash of stock 5.0.3 (via on-screen About/Update → **SD**) upgraded it
      to 5.0.3 and proved the USB-updater path on this deck.
- [x] Operator picked a safe maintenance window (no gig imminent).
- [x] **Flashed the modded image → confirmed SSH root** (`root@primego`, uid 0, key auth via the Djinn
      ed25519 key). sshd `active`; `djinn-reapply.service` active+enabled; `/opt/djinn` + `/data/system/djinn`
      kit + overlay self-heal unit all present; root `$6$` hash in `/etc/shadow`; `engine.service` active
      (deck fully functional as a DJ deck). sshd -T confirms our drop-in won:
      `AuthorizedKeysFile /data/system/djinn/authorized_keys .ssh/authorized_keys`.
- [x] **Board rev CONFIRMED on-device: jp11** — `/proc/device-tree/compatible` = `inmusic,jp11 inmusic,az01
      rockchip,rk3288`. Kernel `6.6.119-az01-2025-12-17-rt67` (armv7l, PREEMPT_RT).
- **Flash-path learning (important):** the on-screen **SD** updater **skips a same-version image**
      (5.0.3-djinn vs the deck's 5.0.3), so the first mod flash was a silent no-op. The **reliable
      force-flash is fastboot**: the `‹ Load` + `Load ›` + power combo enters **"Computer update" =
      fastboot mode**; then `fastboot oem inmusic-unlock-magic-7de5fbc22b8c524e` (unlocks; instant, no data
      wipe) → `fastboot flash rootfs <raw ext4 rootfs>` → `fastboot reboot`. This writes the rootfs partition
      directly, ignoring the version check. (Raw rootfs = the decompressed `work/rootfs.ext`, not the AZ01
      container.) Also fixed a real boot bug found here: djinn-reapply was ordered `Before=sshd` while its
      script did a blocking `systemctl start sshd` → deadlock stalling sshd ~90s/boot; v2 decouples them.
- **Wi-Fi regression — CAUSED BY OUR MOD, root-caused + fixed in v3 (2026-07-17):** the deck's Wi-Fi toggle
      went dead after our flash. Root cause (boot journal): **`djinn-reapply.service` ran `systemctl
      daemon-reload` (and `systemctl enable sshd`, which reloads again) early in boot; a daemon-reload
      mid-boot DROPS queued start jobs that haven't run yet, and `connman` (ordered late: After dbus /
      network-pre / sysusers) was still pending → its job was deleted → no network manager → dead Wi-Fi.**
      Every other service started; connman alone was the casualty (sshd survived only because reapply
      explicitly re-started it). Confirmed: connman is enabled+coldplugged but `inactive (dead)` with zero
      journal entries; `systemctl start connman` brings it up and Wi-Fi scans (45 networks). The earlier
      "stock firmware gap" call was WRONG — the missing brcmfmac board-NVRAM/clm_blob are non-fatal (driver
      falls back to the generic `.txt`; chip firmware loads fine). **v3 fix:** reapply no longer does any
      `daemon-reload`/`enable` — just non-blocking `start` of sshd + connman (no reload → no dropped jobs).
      sha256 `6bd82972…4837d`.

## Phase 5 — Own the screen + controls (the handoff surface) — IN PROGRESS
Full substrate + methodology: `research/PHASE5-substrate.md`. Deck-side code: `deck/` (static Go, armhf).
- [x] **Own the screen (2026-07-17).** Prove we can draw arbitrary pixels to `/dev/fb0` (800×1280 BGRX,
      displayed 90° CW → landscape 1280×800). Takeover = stop `engine.service` (DRM master) → draw →
      restart. Reversible per boot. Strategy chosen: **replace via mode switch, not coexist** (no compositor).
      Rotation validated **autonomously via the C920 webcam** ("DJINN" read upright). `deck/fb` + `cmd/{fbtest,orient}`.
- [x] **Read the touchscreen (2026-07-17).** `/dev/input/event0` (ILI2117), raw 0–2048, mapped to landscape
      coords (`fb.MapTouch`); finger-paint demo tracked the finger, webcam-confirmed. `cmd/{touchcal,touchpaint}`.
- [x] **Tap the internal MIDI bus (2026-07-17).** Snooped seq 16:0 as a parallel ALSA subscriber (Engine
      undisturbed) → **complete control map**: every jog/pad/fader/knob/button → channel + note/CC + value
      behavior. Cross-verified against Engine's own `JP11_Controller_Assignments.qml` pulled off the deck.
      All 5 "special" controls (FX On, FX Assign 1/2, Mic 1/2) confirmed emitting. Full map:
      `research/PHASE5-midi-map.md`; source QML mirror: `research/engine-jp11-assignments/`.
- [x] **Transport: deck daemon → Mac over the Ethernet Link — PROVEN on hardware (2026-07-17).** Generic
      deck device server (`deck/cmd/deckserver`, "rich dumb terminal": renders a Mac-pushed button layout,
      streams taps back) → a Mac brain over newline-JSON/TCP. First artifact is **Sekhem Prime** (`Sekhem_Prime`)
      (own repo): the deck touchscreen **switches the c11 workspace** — live grid rendered on the deck,
      physical taps fire `c11 select-workspace` (webcam-confirmed). Composite USB HID+CDC gadget later
      (kernel support confirmed). Runtime note: the Mac daemon must live in a **c11 pane** (c11 CLI is
      session-scoped; LaunchAgent/orphan lose access).
- [x] **Flicker-free deck rendering — double-buffered fb (2026-07-17).** The panel scanned out `/dev/fb0`
      while `renderAll` cleared+redrew it, so every screen push flashed blank-then-fill. `fb.FB` now draws
      into an off-screen `back` buffer; `Present()` blits `back→mem` in one copy at frame completion (called
      by deckserver's `renderAll`/`press`/`releaseAll`/`splash` and the other fb tools). Compiles native +
      ARMv7, on master. **TODO: validate on the deck** (deferred — deck was in DJ mode at build time).
      **Upgrade (1b):** a single memcpy can leave a brief sub-frame tear seam; a true page-flip (allocate
      `yres_virtual = 2*yres`, draw to the hidden half, `FBIOPAN_DISPLAY` in `Present()` — pan ioctl already
      wired in `fb.Open`) would make the swap atomic/vsync'd with zero seam. Documented on `fb.Present`.
- [x] **Own the audio out (2026-07-17).** `deck/cmd/tone` — a **pure-Go ALSA player** (no cgo, raw
      `SNDRV_PCM` ioctls via `yobert/alsa`) played a tone out the JP11 codec (`pcmC1D0p`), **heard live on
      the headphones**. Same Engine-stop takeover as the screen. Codec = 4ch S32_LE @ 44100; **ch0/ch1 =
      Headphone/Cue L/R** (confirmed), ch2/ch3 = Master/Booth (inferred). Output level is software (set by
      sample amplitude; the Phones knob is an inert MIDI CC when Engine's stopped). Details in the substrate doc.
- [ ] Package a clean, documented API/base layer → **hand off to Sekhem and Hathor.**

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
