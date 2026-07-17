# Djinn — Phase 1 Recon Findings (Denon Prime Go)

**Date:** 2026-07-13 / 14
**Device:** Original Denon Prime Go (NOT Prime Go+). Board rev **CONFIRMED on-device: `jp11`**
(Phase 4, 2026-07-17) — `/proc/device-tree/compatible` = `inmusic,jp11 inmusic,az01 rockchip,rk3288`,
kernel `6.6.119-az01-2025-12-17-rt67` (armv7l, PREEMPT_RT). The jp11 inference from the 2.0.2
"JP11 upgrade image" is now verified. (The az0x hostname map corroborates: jp11→primego,
jp07→sc5000, jp08→sc5000m.)
**Method:** Static analysis of official firmware images. Hardware never touched. Zero risk.

> **⚠ Phase 2 audit corrections (2026-07-14, Fable independent audit — verified against the real 515 MB
> rootfs):** several facts below were drifted or wrong and are corrected in place:
> - **Kernel is `6.6.119-az01-rt67`** (PREEMPT_RT), *not* 5.10.x — the 5.10 figure was read from an older image.
> - **SoC is specifically Rockchip `RK3288`** (confirmed from the DTB names) → validates the
>   `rkdeveloptool`/maskrom recovery path.
> - **root is `root:*` — locked, no password** (not a SHA-512 hash). The UART console cannot log in on stock;
>   Phase 2 *sets* a password to restore the ttyS2 serial lifeline.
> - **OpenSSH `sshd` already ships** in the rootfs but is **disabled** (no `multi-user.target.wants` symlink;
>   only `engine.service` et al. enabled). No dropbear. Phase 2 **enables** it, doesn't install it.
> - **"Unsigned" is a property of the v2 image path, not the platform:** the on-device updater *does* carry
>   full RSA/OpenSSL verify machinery (`EVP_DigestVerify`, `az01_verify_signature`) and a live `denon-1.pub`,
>   but that code is wired only to the **v3** signed format. 5.0.3 is **v2 → hash-only**, so no signature path
>   is reachable. A future v3-signed release could close the door (strategic, not immediate).
> - `/etc` and `/var` are **overlayfs** with the upper layer on the separate **`/data` partition**; a per-boot
>   `systemd-tmpfiles` wipe strips `shadow`/`passwd`/`group`/`gshadow` and the `ssh/` dir from the overlay
>   (the `systemd/` subtree survives). See the checkpoint for how Phase 2 persistence is designed around this.

## The substrate (all confirmed on real firmware)

- **SoC:** Rockchip **RK3288** (ARMv7l), kernel **`6.6.119-az01-rt67`** PREEMPT_RT.
  → Rockchip = **maskrom mode + `rkdeveloptool`** low-level USB recovery. Very hard to permanently brick.
- **rootfs:** ~500 MB **ext2**, XZ-compressed inside the update image. Readable with `debugfs` (no mount).
- **root user:** `root:x:0:0:root:/root:/bin/sh` — a REAL shell, not /bin/false.
- **root password:** `root:*` — **locked, no password** on stock. Phase 2 sets a SHA-512 hash in /etc/shadow
  (UART lifeline) and drops our SSH key in the repacked image — no cracking needed.
- **SSH:** OpenSSH `sshd` ships **installed-but-disabled**; stock `/root/.ssh/authorized_keys` is inMusic's
  **cert-authority CA** line; drop-in `10-az0x.conf` sets `PermitRootLogin prohibit-password` +
  `PasswordAuthentication no` (our injected **key** works; password-over-SSH does not).
- **Screen owner:** `engine.service` → `ExecStart=/usr/Engine/Scripts/runengine`, `Type=forking`,
  `Restart=on-failure`, `WantedBy=multi-user.target`. The Engine app is **Qt 6.7.2 on eglfs (DRM/KMS +
  GBM), not Qt5/linuxfb** (corrected 2026-07-17 on-device — see `PHASE5-substrate.md`); `/dev/fb0` is
  legacy fbdev emulation, writable once Engine is stopped. Physical controls reach it as **internal
  MIDI**. This unit is the screen-takeover seam (Tower 1).
- **Hardware shell:** `serial-getty@ttyS2.service` present → **UART console on ttyS2** via solder pads
  (login prompt; no autologin drop-in). Recovery lifeline.
- **On-device update cache:** `/media/az01-internal/az01-update.img` (+ /etc, /var overlays redirect
  writes there) — a possible on-device modding vector.

## Firmware format across versions (verified)

- **2.x / 3.x (through 3.4.0): old U-Boot FIT** (magic `d00d feed`), sha1 hashes, **NO signature**.
  Moddable via `dumpimage`/`mkimage` (proven by ghuntley/icedream on Prime 4). 3.4.0 = last FIT release.
- **5.0.x (Engine OS 5): new `AZ01` container** (magic `AZ01`). Fully decoded — the **5.0.3 image is v2,
  sha1-only, unsigned** (no signature bytes in *this image*). Note: the updater binary *does* contain RSA
  verify machinery + `denon-1.pub`, but it is reachable only for the **v3** signed format; the v2 path we
  ride has a null signature iterator. The rewrap is packaging, not security — **for v2**.

### AZ01 container layout (decoded 2026-07-14)

```
Header:
  "AZ01"                     magic (4B)
  01 00 00 00                version
  a0 00 00 00                offset to first partition entry (0xA0)
  TLV: len(4) + "SNAPSHOT-<build>"
  03 00 00 00                (compatible count = 3)
  3× [ len(4)=0x0c + "inmusic,jpNN" ]     # jp07, jp08, jp11  (jp11 = original Prime Go)
  TLV: len(4)=0x20 + "Planck AZ01 Player upgrade Image"       # "Planck" = internal project name

Partition entry (repeats):  PARTP -> PARTX -> PARTL   (first / next / last)
  tag (8B: "PARTx" + pad)
  size (8B)                  # bytes of this partition's payload / offset to next
  TLV: name       (splash / recoverysplash / rootfs)
  TLV: compression (none / none / xz)
  01 00 00 00               # hash count = 1
  TLV: "sha1"
  14 00 00 00 + 20-byte sha1 hash
  <payload>
```

- splash + recoverysplash each occupy a fixed **4 MB slot** (pad byte pattern `0a0a0aff`); that accounts
  for the ~8 MB before the rootfs XZ, which starts at file offset **0x7D0194**.
- `PARTL` size field == the rootfs XZ stream size (174,015,672 for 5.0.3) — verified.

### Repack recipe (AZ01)

1. Carve rootfs XZ (offset 0x7D0194) → `unxz` → ext2.
2. Modify ext2 (inject SSH authorized_keys, enable sshd at boot, set root password, add our binaries).
3. `xz` recompress the ext2.
4. Recompute the `PARTL` sha1 over the new XZ; write it into the sha1 field.
5. Fix the `PARTL` size field (and any downstream offsets) to the new payload length.
6. Concatenate: header + splash + recoverysplash + updated PARTL entry + new payload → new AZ01 .img.

A small custom Python packer/unpacker. Validate by round-tripping the **stock** image byte-for-byte
before adding any change. **Target = modded 5.0.3 (latest) — no downgrade needed.**

## Firmware sources (CDN)

- Latest original (5.0.3):
  `https://public.inmusiccdn.com/Engine/5.0.3/RELEASE/9f45b416663af8a4/PRIMEGO-5.0.3-Update.img`
- Last FIT-format (3.4.0, fallback):
  `https://imb-cicd-public.s3.amazonaws.com/Engine/3.4.0/Release/5fabc561fbec2611/PRIMEGO-3.4.0-Update.img`
- 2.0.2 reference (FIT / codename "JP11"):
  `https://cdn.inmusicbrands.com/engine/m6dy5/EOS%20USB%20IMG/PRIMEGO-2.0.2-Update.zip`
- Prime Go PLUS images are a SEPARATE file (`PRIMEGOPLUS-*`) — do not use.

## Local tooling (installed)

`u-boot-tools` (mkimage/dumpimage — FIT), `dtc`, `binwalk`, `e2fsprogs` (debugfs), `xz`, `fastboot`,
`rkdeveloptool` 1.32 (Rockchip maskrom recovery).

## Key external references

- deathcamel58.github.io/denon-reverse-engineering — Prime-Go-focused RE bible
- github.com/ghuntley/denon-prime4 + github.com/icedream/denon-prime4 — FIT repack workflow
- github.com/RedHate/Unbricking-inMusic-Products — fastboot unbrick
- chrisle/StageLinq, icedream/go-stagelinq — StagelinQ network telemetry (read-only; complements MIDI)

## Reproduce the recon

```bash
# unpack an AZ01 (5.x) image
binwalk PRIMEGO-5.0.3.img                       # finds the rootfs XZ offset
head -c 8192404 PRIMEGO-5.0.3.img > az01_header.bin
strings -n4 az01_header.bin | head             # AZ01, SNAPSHOT, jp07/08/11, PART* table
# unpack a FIT (2.x/3.x) image
mkimage -l PRIMEGO-3.4.0.img                    # lists splash/recoverysplash/rootfs + sha1
dumpimage -T flat_dt -p 2 -o rootfs.bin PRIMEGO-3.4.0.img
unxz -c rootfs.bin > rootfs.ext
DBG=/opt/homebrew/opt/e2fsprogs/sbin/debugfs
"$DBG" -R "cat /etc/shadow" rootfs.ext
"$DBG" -R "cat /etc/systemd/system/engine.service" rootfs.ext
```
