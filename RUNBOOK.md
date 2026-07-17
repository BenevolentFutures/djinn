# Djinn — Flash & Recovery RUNBOOK

**Device:** original Denon Prime Go (Engine OS, RK3288, AZ01 unsigned firmware).
**Scope:** how to flash the modded image, what to expect, how to read failure, and the exact
rollback for each failure mode. This is the **Phase 3 recovery kit** — it must exist and be read
before the human-gated **Phase 4** first flash.

> **Honesty markers used below**
> - ✅ **Verified offline** — proven this session by static analysis / tooling, no hardware.
> - 🔒 **Boot-gated (Phase 4)** — cannot be confirmed without the physical deck; confirm at flash time.
> - ⚠️ **Unverified / at-risk** — a specific reason to doubt it; do not rely on it.

---

## 0. Before you touch anything (pre-flight)

- [ ] Recovery blobs staged and hashed (see §1). ✅ staged offline.
- [ ] This RUNBOOK read end-to-end.
- [ ] Maintenance window chosen that is **not before a gig** (operator's hard rule).
- [ ] A FAT32/exFAT USB stick on hand (for the official updater path).
- [ ] A Mac with `rkdeveloptool` + `fastboot` (both ✅ installed, see §3/§4) and a USB cable.
- [ ] Credentials open off-device: `firmware/DJINN-CREDENTIALS.md` (gitignored) — SSH key path,
      root password, image sha256.

**Golden rule (why this flash is low-risk):** the Engine OS update writes an **AZ01 image with only
three partitions — `splash`, `recoverysplash`, `rootfs`** (✅ verified: `python3 tools/az01.py info`).
It does **not** contain a bootloader/U-Boot/trust partition, so the official-updater flash **cannot
corrupt U-Boot**. That means the two independent recovery nets below (official re-flash, and fastboot)
stay available even if our rootfs is bad. Maskrom (§4) is the deep net and should essentially never
be needed for a rootfs-only mod.

---

## 1a. Phase 4 execution plan (agreed with operator, 2026-07-16)

Decisions that shape how we drive this specific flash:

- **No user data at risk.** The Prime Go exposes no user-accessible internal storage; music rides on
  SD/USB. Our flash writes only the rootfs and leaves `/data` (Engine DB/settings) untouched. → **No
  backup step required.**
- **No UART adapter; deck will not be opened.** → The `ttyS2` serial console (§5) is **not available**
  this run. **Re-flashing over USB is therefore the SOLE recovery *and* diagnosis lever.** Every fallback
  rung in §3 collapses to "re-flash via USB." Consequence: we must be able to drive the flash reliably
  before committing the mod — hence the dry run below. If the mod boots but SSH never comes up and a
  re-flash of a corrected image still fails, we are out of in-place options and fall back to bone-stock.
- **Dry-run the mechanism first (stock-over-stock).** Before flashing the mod, flash **stock
  `PRIMEGO-5.0.3.img` over the deck's existing stock 5.0.3** (zero net change to the deck). This proves
  the USB-updater path works on *this* deck and, critically, reveals whether the on-screen updater
  **refuses a same-version flash** → whether the forced combo (`‹ Load` + `Load ›` + power) is the real
  entry we'll use for the mod. Cost: one extra ~10-min flash cycle. Benefit: isolates "does the flash
  work" from "does the mod work" — essential given re-flash is our only lever.
- **Keep a stock-rollback stick in hand** throughout (the same stick re-copied, or a second stick).
- **SSH validation over Ethernet.** Deck on the same router via the **Ethernet Link port** → IP from the
  router's client list or the deck's **Settings → Network** screen. ✅ Verified offline: stock
  `iptables`/`ip6tables` rules are 0-byte (empty ruleset → default ACCEPT, **nothing blocks port 22**);
  sshd binds all interfaces. So once it boots, `ssh -i … root@<ip>` should land directly.

**Execution order:** stage stock stick → dry-run flash (learn same-version behavior) → stage mod →
flash mod → validate SSH over Ethernet → read board rev. Rollback at any point = re-flash stock.

---

## 1. What is staged (the known-good restore)

| Artifact | sha256 | Role |
|---|---|---|
| `firmware/PRIMEGO-5.0.3.img` (stock) | `c1e58d669e130443e2ceb5c38f1d8bd4c8879f4db15c433f63babfd9fc99a5a1` | ✅ **Rollback image** — flash this to return to bone-stock 5.0.3. |
| `firmware/PRIMEGO-5.0.3-djinn.img` (modded) | `13cba275cefce3af112accf35ed47e062020aaecaf373522415cca38bd7a0276` | The image we flash in Phase 4. |
| `firmware/PRIMEGO-3.4.0.img` (fallback) | `a14c6a80f5bd1c9c653bbca9f7f0a08266f7042f89b4b0aed531e6ecf7417813` | Older FIT-format stock, community-proven; deeper fallback only. |

Re-verify any of these before use:
```bash
shasum -a 256 firmware/PRIMEGO-5.0.3.img          # must equal the row above
python3 tools/az01.py info firmware/PRIMEGO-5.0.3.img   # digests must all say OK
```
Provenance + re-fetch URLs: `firmware/MANIFEST.md`. Blobs are **gitignored**, never committed.

---

## 2. The flash procedure (official USB-updater path — the ONLY path we use in Phase 4)

This is the same mechanism Denon ships for normal firmware updates. It applies the AZ01 `.img`
in-place and reboots. ✅ The path and combo below are documented by Denon and the RE community; the
on-screen specifics are 🔒 to confirm on the deck.

1. Format a USB stick **FAT32 or exFAT**. Copy the target `.img` to the **root** of the drive.
   - To flash the mod: copy `PRIMEGO-5.0.3-djinn.img`.
   - To roll back: copy stock `PRIMEGO-5.0.3.img`.
   - **Only one** update `.img` on the drive. Remove any others (the updater picks whatever it finds).
2. Safely eject; insert the stick into the deck.
3. **Normal entry:** power on to Engine OS → swipe **down** from the top for the Control Panel →
   **ABOUT / UPDATE** tab → **UPDATE FIRMWARE** section → **REBOOT**. Confirm the version, let it run.
   Screen shows *"Updating… Player will reboot after update. Do not power off."*
4. **Recovery entry (if it won't boot far enough for step 3):** power off, then
   **hold `‹ Load` and `Load ›` together and press the power button** — the Prime Go's firmware-update-mode
   combo. It boots straight into the updater and reads the `.img` from the USB stick.
5. When it reboots, **power-cycle once manually** before use.
6. Unplug all accessories (Control One, LC6000, Micro DMX, etc.) before updating.

### Expected on-screen behavior (🔒 confirm at flash)
- Update progress bar → auto-reboot → normal Engine OS home screen (Prime Go boots to Engine, unchanged).
- Our mod is **invisible on-screen** — it only adds sshd + keys + a root password. No UI change.

### Confirm success (the flash worked)
```bash
# find the deck's IP (same LAN / USB-ethernet); then:
ssh -i ~/.gregorovich/djinn/id_djinn root@<deck-ip>      # key auth, no password prompt
# on the deck, sanity checks:
cat /proc/device-tree/compatible                          # record real board rev: jp07 / jp08 / jp11
systemctl is-active sshd                                  # active
ls -la /data/system/djinn/                                # reapply kit seeded on first boot
```
Record the board rev in `ROADMAP.md` Phase 4 and `research/PHASE1-FINDINGS.md`.

---

## 3. Failure signatures → what to do

| Signature | Most likely cause | First action (net 0) | Deeper net |
|---|---|---|---|
| Boots to normal Engine OS, but **SSH refused / times out** | sshd not enabled, key/`AuthorizedKeysFile` issue, or wrong IP | UART console (§5) to inspect `journalctl -u sshd`, `sshd -T`; fix or re-flash mod | Re-flash stock (§2), rebuild, re-flash mod |
| Boots to Engine OS, **SSH works but no root** | `PermitRootLogin`/key mismatch | UART console, check `/etc/ssh/sshd_config.d/`, `/root/.ssh/authorized_keys` | — |
| **Boots to black / hangs on splash / no Engine** | bad rootfs write, incompatible change | **Recovery-entry re-flash stock** (§2 step 4: hold `‹ Load`+`Load ›`+power) | fastboot (§4a) |
| **Update refuses / “invalid image”** | wrong file, corrupt copy, signed check (there is none on 5.0.3) | re-copy `.img`, re-verify sha256, retry | 3.4.0 fallback image |
| **Dead — no display, no update mode** | bootloader problem (should be impossible from a rootfs-only official flash) | fastboot (§4a) | maskrom (§4b) |

**After an official Engine OS update wiped our access** (⚠️ see §6): re-flash `PRIMEGO-5.0.3-djinn.img`
via §2. Do **not** count on the `/data` self-heal firing.

---

## 4. Deeper recovery nets (only if the official updater path is unavailable)

### 4a. fastboot (inMusic DFU) — ✅ tool installed, 🔒 entry unconfirmed for Prime Go
inMusic Engine OS devices expose an Android-`fastboot` recovery. Documented sequence
(RedHate *Unbricking-inMusic-Products*):
```bash
fastboot devices                                          # confirm the deck enumerates
fastboot oem inmusic-unlock-magic-7de5fbc22b8c524e        # unlock partition flashing
fastboot flash rootfs  <rootfs_extracted.img>             # write a rootfs partition image
fastboot reboot
```
- `fastboot` ✅ installed (`fastboot version 36.0.0`).
- ⚠️ **Gaps to resolve at flash time:** (1) how the Prime Go enters fastboot/DFU specifically — the
  documented `‹ Load`+`Load ›`+power enters the *firmware-update* mode; whether that same mode, or a
  different combo, exposes `fastboot` is 🔒 unconfirmed. (2) `fastboot flash rootfs` expects a **raw
  ext partition image**, not the AZ01 container — carve it first:
  `python3 - <<'PY'` … extract the rootfs XZ from the AZ01 and `xz -d` it … `PY` (the builder's
  `carve_rootfs()` in `tools/build_djinn_image.py` does exactly this; reuse it).

### 4b. maskrom (RK3288 bootrom) — ✅ tool installed, ⚠️ blocked without the Denon loader
Last-resort net for a corrupted bootloader. The RK3288 bootrom exposes a USB recovery mode.
```bash
rkdeveloptool ld                                          # list devices (✅ runs; "not found any devices!" with no deck)
rkdeveloptool rci                                         # read chip info (confirms maskrom contact)
rkdeveloptool db  <Denon-RK3288-loader.bin>               # download the DDR-init + miniloader
rkdeveloptool wl  <sector> <image>                        # write raw image at an LBA offset
#   or: rkdeveloptool wlx rootfs <rootfs.img>             # write by partition name (needs GPT)
rkdeveloptool rd                                          # reset / reboot the device
```
- `rkdeveloptool` ✅ installed (**ver 1.32**); verified it runs and reports no device when none attached.
- **Maskrom entry (RK3288):** short two flash data pins (or a test pad) to GND **before** applying power,
  so the bootrom can't load the eMMC bootloader and drops to maskrom. ⚠️ The **exact pad/pin location on
  the original Prime Go PCB is undocumented** — it must be identified on the opened unit at flash time
  (RK3288 boards typically expose CLK/D0 pads near the eMMC; the RE community has not published the Prime
  Go’s). The board is nearly unbrickable *given the right loader*, but —
- ⚠️ **Blocker:** `db` needs the **Denon RK3288 loader blob** (DDR init + miniloader). It is proprietary
  and **not in our possession** (confirmed: none staged). Generic RK3288 loaders are **not** safe here
  (wrong DDR timings). So maskrom `wl`/`wlx` is **not actionable today**. If a bootloader-level brick ever
  happens (it should not, from a rootfs-only official flash), the loader must be sourced first (extract
  from a full eMMC dump of a working unit, or from inMusic) before this net is usable.

**Bottom line:** for our rootfs-only mod, recovery lives at **§2 (official re-flash)** and possibly
**§4a (fastboot)**. §4b is a documented-but-not-yet-armed backstop.

---

## 5. UART / ttyS2 serial console (the lifeline for diagnosis)

- **Where:** solder pads on `ttyS2` (Phase 1 finding). Requires opening the deck + a 3.3V USB-UART adapter
  (RX/TX/GND). ⚠️ pad location to be pinned on the opened unit.
- **Login:** `root` / password in `firmware/DJINN-CREDENTIALS.md`. (Password login is **UART-only** — SSH
  is key-only; root was `*`/locked in stock, so our baked hash restores a serial lifeline.) ✅ hash baked
  and verified in the image.
- **Use it to:** watch boot, read `journalctl`, inspect `sshd -T`, confirm `/data` state, edit files to
  recover without a full re-flash.

---

## 6. ⚠️ The persistence caveat you must know before flashing

Two persistence layers were built (Phase 2). Their status differs — do not conflate them:

- ✅ **Baked layer (reliable):** `djinn-reapply.service` is enabled by a symlink baked into the **lower
  rootfs**, so the device's systemd coldplugs it on **every boot of our image** and re-applies root/SSH
  after the per-boot `/etc` overlay wipe. This is what gives us persistent access across normal reboots.
  Sandbox-verified idempotent + never-fail-boot (3× → exit 0, single `/etc/shadow` root line).
- ⚠️ **Post-update self-heal (unverified, likely ineffective):** the kit also drops a copy of the unit
  into the `/etc` overlay's non-wiped `systemd/` subtree on `/data`, *intending* to restore access after
  an official Engine OS update replaces our rootfs. **Static evidence says this will probably not fire:**
  the deck has **no initramfs** (`bootz … - …`), the `/etc` overlay is mounted by **main systemd**
  (`etc.mount After=overlayfs-setup.service`) so PID 1 coldplugs `multi-user.target.wants` from the
  **stock lower `/etc`** *before* the overlay mounts, and **nothing runs `systemctl daemon-reload`** after
  the mount. A unit that exists only in the overlay upperdir survives the wipe on disk but is **never
  scheduled**. 🔒 Phase 4 will confirm/refute on-device.

**Operational consequence:** treat an official Engine OS update as something that **removes our access**.
The **canonical recovery is to re-flash `PRIMEGO-5.0.3-djinn.img`** (§2). Since the target is a *modded*
5.0.3 that the operator controls, avoid running official updates unless you intend to re-flash after.

---

## 7. Verified-offline vs. boot-gated — the honest ledger

| Item | Status |
|---|---|
| Stock + modded image integrity, digests, round-trip | ✅ Verified offline (`az01.py info`, `validate_djinn_image.py`) |
| AZ01 = splash/recoverysplash/rootfs only (no bootloader) → flash can't brick U-Boot | ✅ Verified offline |
| reapply.sh idempotent, never-fails-boot, no sandbox escape | ✅ Verified offline (3× sandbox run) |
| Baked reapply enabled from lower rootfs → runs every boot | ✅ Verified offline (unit + symlink present in image) |
| sshd `AuthorizedKeysFile` precedence (our drop-in wins) | ✅ Verified offline (Include before line-43, first-value-wins) |
| Official USB-updater flow + Prime Go update-mode combo | ✅ Documented (Denon + RE community); 🔒 on-screen confirm at flash |
| `rkdeveloptool` + `fastboot` present and runnable | ✅ Verified offline |
| First-boot SSH actually reachable | 🔒 Boot-gated (Phase 4) |
| Board rev (jp07/08/11) | 🔒 Boot-gated — read `/proc/device-tree/compatible` at flash |
| fastboot DFU entry combo for Prime Go | 🔒 / ⚠️ Unconfirmed — resolve at flash |
| maskrom pad location + Denon RK3288 loader | ⚠️ Undocumented / not in hand — arm before relying on §4b |
| Post-update `/data` self-heal fires | ⚠️ Unverified, likely no — re-flash to recover |

---

## Sources
- Denon DJ — How To Update Engine DJ OS (official USB-updater flow).
- Denon Reverse Engineering (deathcamel58) — *Updating*: Prime Go firmware-update-mode combo
  (*"Hold ‹ Load and Load ›, then press power button"*).
- RedHate — *Unbricking-inMusic-Products*: `fastboot oem inmusic-unlock-magic-…` + `fastboot flash rootfs`.
- Rockchip Rockusb / rk3288-guide — maskrom entry (short two pads before power-on) + `rkdeveloptool` usage.
