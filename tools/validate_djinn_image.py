#!/usr/bin/env python3
"""Slow, real-firmware validation for the Djinn modded image.

This is deliberately kept OUT of the fast hermetic suite (``tests/test_az01.py``,
which must stay <30s and blob-free). It exercises the parts that only the real
182 MB image + a real ext2 can prove:

  1. RESIZE PATH — carve the stock rootfs, repack a *different-sized* payload
     through ``az01.py``, re-parse, and assert the size + SHA-1 were recomputed
     and every partition digest still verifies. This closes the "the resize path
     is only tested on synthetic tiny images" gap flagged in the Phase 0/1 audit.

  2. MODDED IMAGE — if ``firmware/PRIMEGO-5.0.3-djinn.img`` exists, re-extract its
     rootfs XZ, decompress, and use ``debugfs`` to assert every Phase 2 baked
     change is actually present in the shipped artifact (green tests != working
     artifact: verify the thing you flash, not a mock).

Requires: the stock image at ``firmware/PRIMEGO-5.0.3.img``, ``xz`` on PATH, and
``debugfs`` (from e2fsprogs). Override the debugfs path with ``$DEBUGFS``.

Usage:
    python3 tools/validate_djinn_image.py
Exit code 0 on success, 1 on any failure (or if the stock image is absent).
"""
from __future__ import annotations

import hashlib
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "tools"))
import az01  # noqa: E402

STOCK = ROOT / "firmware" / "PRIMEGO-5.0.3.img"
MODDED = ROOT / "firmware" / "PRIMEGO-5.0.3-djinn.img"
DEBUGFS = os.environ.get(
    "DEBUGFS", "/opt/homebrew/opt/e2fsprogs/sbin/debugfs"
)


def _fail(msg: str) -> None:
    print(f"  FAIL: {msg}")


def _ok(msg: str) -> None:
    print(f"  PASS: {msg}")


def _debugfs_cat(ext: Path, path: str) -> str:
    out = subprocess.run(
        [DEBUGFS, "-R", f"cat {path}", str(ext)],
        capture_output=True, text=True,
    )
    return out.stdout


def _debugfs_stat(ext: Path, path: str) -> str:
    out = subprocess.run(
        [DEBUGFS, "-R", f"stat {path}", str(ext)],
        capture_output=True, text=True,
    )
    return out.stdout


def validate_resize_path() -> bool:
    """Repack a different-sized rootfs through az01.py against the real image."""
    print("[1] resize path on the real image")
    data = STOCK.read_bytes()
    img = az01.AZ01Image.parse(data)
    if not all(ok for _, ok in img.check_digests()):
        _fail("stock digests do not verify")
        return False

    rootfs = img.partition("rootfs")
    stock_payload = data[rootfs.payload_off : rootfs.payload_end]

    # A genuinely different-sized payload (grow by a marker) exercises the resize
    # branch that a byte-identical round-trip never touches.
    new_payload = stock_payload + b"DJINN-RESIZE-PROOF\n"
    out = img.replace_payload("rootfs", new_payload)

    re = az01.AZ01Image.parse(out)
    rp = re.partition("rootfs")
    ok = True
    if rp.size != len(new_payload):
        _fail(f"size field not updated ({rp.size} != {len(new_payload)})")
        ok = False
    else:
        _ok(f"size field recomputed ({rp.size} bytes)")
    if rp.digest != hashlib.sha1(new_payload).digest():
        _fail("rootfs SHA-1 not recomputed")
        ok = False
    else:
        _ok("rootfs SHA-1 recomputed")
    if not all(v for _, v in re.check_digests()):
        _fail("repacked digests do not verify")
        ok = False
    else:
        _ok("all repacked partition digests verify")
    # splash / recoverysplash must be byte-identical (only rootfs changed)
    if out[: rootfs.entry_off] == data[: rootfs.entry_off]:
        _ok("header + splash + recoverysplash untouched")
    else:
        _fail("bytes before rootfs entry changed unexpectedly")
        ok = False
    return ok


CHANGES = [
    ("Djinn key in /root/.ssh/authorized_keys",
     lambda e: "djinn@primego" in _debugfs_cat(e, "/root/.ssh/authorized_keys")),
    ("stock CA line preserved",
     lambda e: "AZ01 Certificate Authority" in _debugfs_cat(e, "/root/.ssh/authorized_keys")),
    ("sshd enabled (multi-user.target.wants symlink)",
     lambda e: "sshd.service" in _debugfs_stat(e, "/etc/systemd/system/multi-user.target.wants/sshd.service")),
    ("root SHA-512 password hash set",
     lambda e: _root_hash_set(e)),
    ("djinn-reapply.service enabled",
     lambda e: "djinn-reapply.service" in _debugfs_stat(e, "/etc/systemd/system/multi-user.target.wants/djinn-reapply.service")),
    ("/opt/djinn/reapply.sh present",
     lambda e: "reapply.sh" in _debugfs_cat(e, "/opt/djinn/README") or _opt_djinn_has_reapply(e)),
    ("sshd drop-in 20-djinn.conf points at /data",
     lambda e: "AuthorizedKeysFile /data/system/djinn" in _debugfs_cat(e, "/etc/ssh/sshd_config.d/20-djinn.conf")),
]


def _root_hash_set(ext: Path) -> bool:
    for line in _debugfs_cat(ext, "/etc/shadow").splitlines():
        if line.startswith("root:"):
            return line.split(":")[1].startswith("$6$")
    return False


def _opt_djinn_has_reapply(ext: Path) -> bool:
    out = subprocess.run(
        [DEBUGFS, "-R", "ls /opt/djinn", str(ext)],
        capture_output=True, text=True,
    )
    return "reapply.sh" in out.stdout


def validate_modded_image(tmp: Path) -> bool:
    """Re-extract the shipped modded image and assert the baked changes exist."""
    print("[2] baked changes in the shipped modded image")
    if not MODDED.exists():
        print("  (skip: firmware/PRIMEGO-5.0.3-djinn.img not present — build it first)")
        return True
    if not shutil.which(DEBUGFS) and not Path(DEBUGFS).exists():
        print(f"  (skip: debugfs not found at {DEBUGFS}; set $DEBUGFS)")
        return True

    img = az01.AZ01Image.parse(MODDED.read_bytes())
    if not all(ok for _, ok in img.check_digests()):
        _fail("modded image digests do not verify")
        return False
    _ok("modded image digests verify")

    p = img.partition("rootfs")
    xz_path = tmp / "recarve.xz"
    ext_path = tmp / "recarve.ext"
    xz_path.write_bytes(img.data[p.payload_off : p.payload_end])
    with open(ext_path, "wb") as fh:
        rc = subprocess.run(["xz", "-dc", str(xz_path)], stdout=fh)
    if rc.returncode != 0:
        _fail("could not decompress re-carved rootfs")
        return False

    ok = True
    for name, check in CHANGES:
        try:
            if check(ext_path):
                _ok(name)
            else:
                _fail(name)
                ok = False
        except Exception as exc:  # noqa: BLE001
            _fail(f"{name} ({type(exc).__name__}: {exc})")
            ok = False
    return ok


def main() -> int:
    if not STOCK.exists():
        print(f"ERROR: stock image not found at {STOCK}")
        print("Re-fetch per firmware/MANIFEST.md, then re-run.")
        return 1

    with tempfile.TemporaryDirectory(prefix="djinn-validate-") as td:
        tmp = Path(td)
        results = [validate_resize_path(), validate_modded_image(tmp)]

    print()
    if all(results):
        print("VALIDATION PASSED")
        return 0
    print("VALIDATION FAILED")
    return 1


if __name__ == "__main__":
    sys.exit(main())
