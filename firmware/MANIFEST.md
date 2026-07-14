# Firmware Manifest

Stock images are **not committed** (large, proprietary). Re-fetch from the URLs below. Verify sha256.

| File | Version | Format | sha256 | Source URL |
|------|---------|--------|--------|------------|
| `PRIMEGO-5.0.3.img` | 5.0.3 (latest) | AZ01, **unsigned** | `c1e58d669e130443e2ceb5c38f1d8bd4c8879f4db15c433f63babfd9fc99a5a1` | https://public.inmusiccdn.com/Engine/5.0.3/RELEASE/9f45b416663af8a4/PRIMEGO-5.0.3-Update.img |
| `PRIMEGO-3.4.0.img` | 3.4.0 (last FIT) | U-Boot FIT, **unsigned** | `a14c6a80f5bd1c9c653bbca9f7f0a08266f7042f89b4b0aed531e6ecf7417813` | https://imb-cicd-public.s3.amazonaws.com/Engine/3.4.0/Release/5fabc561fbec2611/PRIMEGO-3.4.0-Update.img |
| `PRIMEGO-2.0.2-Update.img` | 2.0.2 (ref, "JP11") | U-Boot FIT | *(re-fetch)* | https://cdn.inmusicbrands.com/engine/m6dy5/EOS%20USB%20IMG/PRIMEGO-2.0.2-Update.zip |

**Do not use `PRIMEGOPLUS-*` images** — those target the Prime Go+ (different SoC, signed firmware).

Target for the modded build: **`PRIMEGO-5.0.3.img`** (latest, unsigned → modded `PRIMEGO-5.0.3-djinn.img`).

Re-fetch example:
```bash
curl -L -o PRIMEGO-5.0.3.img \
  "https://public.inmusiccdn.com/Engine/5.0.3/RELEASE/9f45b416663af8a4/PRIMEGO-5.0.3-Update.img"
shasum -a 256 PRIMEGO-5.0.3.img   # must match table above
```
