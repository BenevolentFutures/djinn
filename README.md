# Djinn

*A spirit bound into a vessel to serve the one who holds it.* Also: the **DJ** in the machine.

Djinn is the **break-in**. We take total, root-level ownership of a Denon Prime Go — an ARM/Linux DJ
console — and turn it into ground we fully own. The conquest itself is the deliverable of *this*
project. On top of the owned vessel, two projects get built:

- **[Sekhem](https://github.com/BenevolentFutures/Sekhem_Prime) — the esoteric instrument.** *Sekhem*
  is the family: physical control over the machine. Its
  first instance, **Sekhem Prime**, runs on the Prime Go — the deck stops being a DJ console and becomes
  a strange, deeply personality-full physical programming interface: jog wheels, pads, and the 7"
  touchscreen as a bespoke ritual control surface (the grown-up form of "use its controls to drive
  Claude Code").
- **Hathor — the all-in DJ player.** Our own DJ application, from scratch, running natively on hardware
  we own top to bottom (kin to Acetate / Ra — but on the metal).

Djinn does not build these. Djinn takes the ground, hands up a clean, documented, **agent-drivable**
foundation — root, a custom-firmware pipeline, screen control, control-surface I/O — and gets out of the
way.

## Why it's possible (Phase 1, done)

The original Prime Go's firmware — **including the latest, 5.0.3** — is **unsigned** (SHA1-integrity
only, no cryptographic signature, no secure boot). Modify the root filesystem, recompute the hash,
repack, flash. The container format changed at Engine OS 5 (the new `AZ01` wrapper) but the door stayed
unlocked; the format is fully reverse-engineered. The SoC is Rockchip, so `rkdeveloptool` maskrom mode
makes the device very hard to permanently brick. Full detail: [`research/PHASE1-FINDINGS.md`](research/PHASE1-FINDINGS.md).

## Status

- **Phase 1 — Recon: DONE** (static analysis, zero hardware touched). Unsigned latest firmware confirmed,
  AZ01 format decoded, screen seam + UART shell located, recovery tooling installed.
- **Next:** build the AZ01 unpack/repack tool, then the modded rootfs. See [`ROADMAP.md`](ROADMAP.md).

## Layout

```
research/   findings, protocol notes, decoded formats
tools/      the AZ01 packer/unpacker, rootfs-mod pipeline, recovery scripts (agent-drivable)
firmware/   stock + modded images (gitignored — large/proprietary); see firmware/MANIFEST.md
work/       scratch extraction artifacts (gitignored, regenerable)
```

## Scope, and what is not here

This is research on **hardware I own**, published for people who own the same hardware and want to
understand it. Two deliberate absences:

- **No firmware images.** Stock and modified images are gitignored and never distributed —
  `firmware/MANIFEST.md` records provenance and hashes only. Bring your own dump.
- **No credentials.** The root password and keys for the modified image live outside the repo.

Nothing here defeats an access control on copyrighted work: the original Prime Go's firmware ships
**unsigned**, which is the entire finding. There is no lock to pick. What's documented is a format,
a boot seam, and a recovery path — for a discontinued console, by its owner.

Flashing a deck can brick it. The Rockchip maskrom path makes that very hard to do permanently, but
"very hard" is not "impossible," and this is the deck I gig on. Read [`RUNBOOK.md`](RUNBOOK.md)
before you touch a device.

## Prime directive

Highly automated. Every step an agent can drive and validate on its own — unpack, mod, repack, verify,
recover. The one irreducibly-physical gate (flashing hardware) stays behind a proven recovery kit and a
deliberate maintenance window. See [`CLAUDE.md`](CLAUDE.md) for the operating rules.

## License

MIT — see [LICENSE](LICENSE).
