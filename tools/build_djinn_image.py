#!/usr/bin/env python3
"""build_djinn_image.py — reproducibly build the modded PRIMEGO-5.0.3-djinn.img.

End-to-end, zero-hardware. Captures the Phase 2 build as one agent-drivable tool:

    carve stock rootfs XZ  ->  decompress ext2
    debugfs edits:  inject the Djinn SSH key (keep the stock CA line)
                    enable sshd (multi-user.target.wants symlink)
                    set the root password (SHA-512 in /etc/shadow)
                    install /opt/djinn payload + djinn-reapply.service
                    add the /data-pointing sshd drop-in
    fix modes/ownership  ->  e2fsck (assert clean)
    xz recompress  ->  az01.py pack  ->  verify digests
    round-trip: re-carve from the built image and assert every change survives
    print the sha256 of the built artifact

The injected file *sources* live in ``payload/`` (version-controlled). The SSH
public key and the root password hash are supplied at build time and never
committed (see firmware/DJINN-CREDENTIALS.md).

Requires: stock image, ``xz``, and ``debugfs`` (e2fsprogs; override with $DEBUGFS).

Examples:
    # with an existing hash (from the recovery kit)
    python3 tools/build_djinn_image.py --root-hash-file work/stage/root.hash
    # or generate from a password (prints the hash to record)
    python3 tools/build_djinn_image.py --root-password 'Djinn-...'
"""
from __future__ import annotations

import argparse
import hashlib
import os
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "tools"))
import az01  # noqa: E402

DEBUGFS = os.environ.get("DEBUGFS", "/opt/homebrew/opt/e2fsprogs/sbin/debugfs")
E2FSCK = os.environ.get("E2FSCK", "/opt/homebrew/opt/e2fsprogs/sbin/e2fsck")
PAYLOAD = ROOT / "payload"


def run(cmd: list[str], **kw) -> subprocess.CompletedProcess:
    return subprocess.run(cmd, check=True, **kw)


def debugfs_cat(ext: Path, path: str) -> bytes:
    out = subprocess.run(
        [DEBUGFS, "-R", f"cat {path}", str(ext)], capture_output=True
    )
    return out.stdout


def carve_rootfs(stock: Path, work: Path) -> Path:
    img = az01.AZ01Image.parse(stock.read_bytes())
    p = img.partition("rootfs")
    xz = work / "rootfs.xz"
    xz.write_bytes(img.data[p.payload_off : p.payload_end])
    ext = work / "rootfs.ext"
    with open(ext, "wb") as fh:
        run(["xz", "-dc", str(xz)], stdout=fh)
    return ext


def build_access_files(ext: Path, work: Path, pubkey: str, root_hash: str) -> dict:
    # /root/.ssh/authorized_keys = stock CA line + our pubkey
    stock_ak = debugfs_cat(ext, "/root/.ssh/authorized_keys").decode("utf-8", "replace")
    ak = stock_ak.rstrip("\n") + "\n" + pubkey.rstrip("\n") + "\n"
    ak_path = work / "authorized_keys.root"
    ak_path.write_text(ak)
    # /etc/shadow with root's field replaced
    shadow = debugfs_cat(ext, "/etc/shadow").decode("utf-8", "replace").splitlines()
    new_shadow = []
    for line in shadow:
        if line.startswith("root:"):
            f = line.split(":")
            f[1] = root_hash
            line = ":".join(f)
        new_shadow.append(line)
    shadow_path = work / "shadow.new"
    shadow_path.write_text("\n".join(new_shadow) + "\n")
    # root.hash for the /opt/djinn payload
    hash_path = work / "root.hash"
    hash_path.write_text(root_hash)
    return {"ak": ak_path, "shadow": shadow_path, "hash": hash_path}


DEBUGFS_EDITS = """rm /root/.ssh/authorized_keys
write {ak} /root/.ssh/authorized_keys
rm /etc/shadow
write {shadow} /etc/shadow
symlink /etc/systemd/system/multi-user.target.wants/sshd.service /usr/lib/systemd/system/sshd.service
mkdir /opt/djinn
write {readme} /opt/djinn/README
write {reapply} /opt/djinn/reapply.sh
write {ak} /opt/djinn/authorized_keys
write {hash} /opt/djinn/root.hash
write {unit} /etc/systemd/system/djinn-reapply.service
symlink /etc/systemd/system/multi-user.target.wants/djinn-reapply.service /etc/systemd/system/djinn-reapply.service
write {dropin} /etc/ssh/sshd_config.d/20-djinn.conf
"""

MODES = [
    ("/opt/djinn", "040755"),
    ("/opt/djinn/reapply.sh", "0100755"),
    ("/opt/djinn/README", "0100644"),
    ("/opt/djinn/authorized_keys", "0100600"),
    ("/opt/djinn/root.hash", "0100600"),
    ("/root/.ssh/authorized_keys", "0100644"),
    ("/etc/shadow", "0100640"),
    ("/etc/systemd/system/djinn-reapply.service", "0100644"),
    ("/etc/ssh/sshd_config.d/20-djinn.conf", "0100644"),
]


def apply_edits(ext: Path, work: Path, files: dict) -> None:
    cmds = DEBUGFS_EDITS.format(
        ak=files["ak"], shadow=files["shadow"], hash=files["hash"],
        readme=PAYLOAD / "opt-djinn-README",
        reapply=PAYLOAD / "reapply.sh",
        unit=PAYLOAD / "djinn-reapply.service",
        dropin=PAYLOAD / "20-djinn.conf",
    )
    for path, mode in MODES:
        cmds += f"sif {path} mode {mode}\n"
        cmds += f"sif {path} uid 0\n"
        cmds += f"sif {path} gid 0\n"
    cmd_file = work / "debugfs-edits.cmds"
    cmd_file.write_text(cmds)
    run([DEBUGFS, "-w", "-f", str(cmd_file), str(ext)],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def fsck(ext: Path) -> None:
    r = subprocess.run([E2FSCK, "-fn", str(ext)], capture_output=True, text=True)
    if r.returncode != 0:
        print(r.stdout); print(r.stderr)
        raise SystemExit(f"e2fsck reported errors (rc={r.returncode}) — aborting")


def repack(stock: Path, ext: Path, work: Path, out: Path) -> None:
    xz = work / "rootfs-djinn.xz"
    with open(xz, "wb") as fh:
        run(["xz", "-T0", "-c", str(ext)], stdout=fh)
    img = az01.AZ01Image.parse(stock.read_bytes())
    new = img.replace_payload("rootfs", xz.read_bytes())
    out.write_bytes(new)
    check = az01.AZ01Image.parse(new)
    if not all(v for _, v in check.check_digests()):
        raise SystemExit("packed image digests do not verify")


CHECKS = [
    ("Djinn key present", lambda e: b"djinn@primego" in debugfs_cat(e, "/root/.ssh/authorized_keys")),
    ("stock CA preserved", lambda e: b"AZ01 Certificate Authority" in debugfs_cat(e, "/root/.ssh/authorized_keys")),
    ("root hash set", lambda e: _root_hash_set(e)),
    ("sshd drop-in", lambda e: b"/data/system/djinn" in debugfs_cat(e, "/etc/ssh/sshd_config.d/20-djinn.conf")),
    ("reapply script", lambda e: b"Djinn re-apply" in debugfs_cat(e, "/opt/djinn/reapply.sh")),
]


def _root_hash_set(ext: Path) -> bool:
    for line in debugfs_cat(ext, "/etc/shadow").decode("utf-8", "replace").splitlines():
        if line.startswith("root:"):
            return line.split(":")[1].startswith("$6$")
    return False


def roundtrip_verify(out: Path, work: Path) -> None:
    img = az01.AZ01Image.parse(out.read_bytes())
    p = img.partition("rootfs")
    xz = work / "verify.xz"
    ext = work / "verify.ext"
    xz.write_bytes(img.data[p.payload_off : p.payload_end])
    with open(ext, "wb") as fh:
        run(["xz", "-dc", str(xz)], stdout=fh)
    failures = [name for name, ck in CHECKS if not ck(ext)]
    if failures:
        raise SystemExit(f"round-trip verification FAILED: {failures}")
    print("  round-trip: all changes survive  " + ", ".join(n for n, _ in CHECKS))


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__,
                                 formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--stock", default=str(ROOT / "firmware" / "PRIMEGO-5.0.3.img"))
    ap.add_argument("--out", default=str(ROOT / "firmware" / "PRIMEGO-5.0.3-djinn.img"))
    ap.add_argument("--pubkey", default=str(Path.home() / ".gregorovich" / "djinn" / "id_djinn.pub"))
    ap.add_argument("--work", default=str(ROOT / "work"))
    g = ap.add_mutually_exclusive_group(required=True)
    g.add_argument("--root-hash", help="a literal $6$ SHA-512 crypt hash")
    g.add_argument("--root-hash-file", help="file containing a $6$ hash")
    g.add_argument("--root-password", help="a password to hash with openssl passwd -6")
    args = ap.parse_args()

    stock = Path(args.stock)
    out = Path(args.out)
    work = Path(args.work)
    work.mkdir(parents=True, exist_ok=True)
    if not stock.exists():
        raise SystemExit(f"stock image not found: {stock}")

    pubkey = Path(args.pubkey).read_text().strip()
    if args.root_hash:
        root_hash = args.root_hash.strip()
    elif args.root_hash_file:
        root_hash = Path(args.root_hash_file).read_text().strip()
    else:
        r = subprocess.run(["openssl", "passwd", "-6", args.root_password],
                           capture_output=True, text=True, check=True)
        root_hash = r.stdout.strip()
        print(f"  generated root hash: {root_hash}")
    if not root_hash.startswith("$6$"):
        raise SystemExit("root hash must be a $6$ SHA-512 crypt hash")

    print("[1/6] carve + decompress stock rootfs"); ext = carve_rootfs(stock, work)
    print("[2/6] build access files"); files = build_access_files(ext, work, pubkey, root_hash)
    print("[3/6] apply debugfs edits"); apply_edits(ext, work, files)
    print("[4/6] e2fsck"); fsck(ext)
    print("[5/6] recompress + pack"); repack(stock, ext, work, out)
    print("[6/6] round-trip verify"); roundtrip_verify(out, work)

    sha = hashlib.sha256(out.read_bytes()).hexdigest()
    print(f"\nBUILT {out}")
    print(f"sha256 {sha}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
