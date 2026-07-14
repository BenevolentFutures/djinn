#!/usr/bin/env python3
"""az01 — unpack / repack Denon "AZ01" firmware update images (Engine OS 5.x).

The AZ01 container (magic ``AZ01``) is the update-image format used by inMusic's
"Planck" platform (Denon Prime Go and siblings, Engine OS 5). It replaced the old
U-Boot FIT format at the 5.0 boundary but keeps the same trust model: each
partition is protected by a plain SHA-1 hash, with **no signature and no secure
boot**. Modify a partition, recompute its SHA-1, fix its size field, repack.

Layout (little-endian throughout)::

    "AZ01"                     magic (4B)
    u32  version               (1)
    u32  part_table_offset     (0xA0 observed) -> offset of first partition entry
    ... opaque header metadata (snapshot tag, compatible-board list, title) ...

    partition entry (repeats), each starting with an 8-byte tag "PARTx\0\0\0":
        char[8]  tag           "PARTP" / "PARTX" / "PARTL"  (first / next / last)
        u64      size          payload length in bytes
        str      name          "splash" / "recoverysplash" / "rootfs"
        str      compression   "none" / "xz"
        u32      hash_count     (1)
        hash_count x {
            str  algo          "sha1"
            blob digest        (20 bytes for sha1)
        }
        u8[size] payload

    terminator (20B): u32(0) + "EOF\0" + u32(0x10) + u64(0)

Field encodings:
    str  = u32 length (excl. NUL) + bytes + NUL, then padded to a 4-byte boundary.
    blob = u32 length + bytes,                    then padded to a 4-byte boundary.

The header before ``part_table_offset`` and the trailer are treated as opaque and
preserved verbatim, so an unpack -> repack of an unchanged image is byte-for-byte
identical. Only the rootfs payload, its SHA-1 field, and its size field are ever
rewritten.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import struct
import sys
from dataclasses import dataclass, field
from pathlib import Path

MAGIC = b"AZ01"


def _align4(n: int) -> int:
    return (n + 3) & ~3


def _u32(data: bytes, off: int) -> int:
    return struct.unpack_from("<I", data, off)[0]


def _u64(data: bytes, off: int) -> int:
    return struct.unpack_from("<Q", data, off)[0]


def _read_str(data: bytes, off: int) -> tuple[str, int]:
    """Read a length-prefixed, NUL-terminated, 4-byte-padded string."""
    n = _u32(data, off)
    s = data[off + 4 : off + 4 + n]
    return s.decode("ascii"), off + 4 + _align4(n + 1)


def _read_blob(data: bytes, off: int) -> tuple[bytes, int, int]:
    """Read a length-prefixed, 4-byte-padded binary blob.

    Returns (value, next_offset, value_offset) where value_offset is where the
    raw bytes live in the image (needed for in-place patching).
    """
    n = _u32(data, off)
    val_off = off + 4
    val = data[val_off : val_off + n]
    return val, off + 4 + _align4(n), val_off


@dataclass
class Partition:
    tag: str
    name: str
    compression: str
    size: int
    algo: str
    digest: bytes
    entry_off: int      # start of the "PARTx" tag
    size_field_off: int  # offset of the u64 size field
    digest_off: int      # offset of the raw digest bytes
    payload_off: int     # offset of the payload
    payload_end: int     # payload_off + size

    @property
    def payload_slice(self) -> tuple[int, int]:
        return self.payload_off, self.payload_end


@dataclass
class AZ01Image:
    data: bytes
    version: int
    part_table_offset: int
    partitions: list[Partition] = field(default_factory=list)
    trailer_off: int = 0

    @classmethod
    def parse(cls, data: bytes) -> "AZ01Image":
        if data[:4] != MAGIC:
            raise ValueError(f"not an AZ01 image (magic={data[:4]!r})")
        version = _u32(data, 4)
        part_table_offset = _u32(data, 8)
        img = cls(data=data, version=version, part_table_offset=part_table_offset)

        off = part_table_offset
        while True:
            tag_raw = data[off : off + 8]
            if tag_raw[:4] != b"PART":  # terminator / EOF record
                img.trailer_off = off
                break
            tag = tag_raw.rstrip(b"\x00").decode("ascii")
            size = _u64(data, off + 8)
            p = off + 16
            name, p = _read_str(data, p)
            comp, p = _read_str(data, p)
            hash_count = _u32(data, p)
            p += 4
            algo = ""
            digest = b""
            digest_off = 0
            for _ in range(hash_count):
                algo, p = _read_str(data, p)
                digest, p, digest_off = _read_blob(data, p)
            payload_off = p
            payload_end = payload_off + size
            img.partitions.append(
                Partition(
                    tag=tag, name=name, compression=comp, size=size,
                    algo=algo, digest=digest, entry_off=off,
                    size_field_off=off + 8, digest_off=digest_off,
                    payload_off=payload_off, payload_end=payload_end,
                )
            )
            off = payload_end
        return img

    def partition(self, name: str) -> Partition:
        for p in self.partitions:
            if p.name == name:
                return p
        raise KeyError(name)

    def check_digests(self) -> list[tuple[str, bool]]:
        """Verify each partition's stored digest against its payload."""
        out = []
        for p in self.partitions:
            if p.algo != "sha1":
                out.append((p.name, False))
                continue
            actual = hashlib.sha1(self.data[p.payload_off : p.payload_end]).digest()
            out.append((p.name, actual == p.digest))
        return out

    def replace_payload(self, name: str, new_payload: bytes) -> bytes:
        """Return a new image with `name`'s payload swapped, size + sha1 fixed.

        Only the target partition's size field, digest field, and payload region
        are rewritten; the target must be the LAST partition (its payload runs to
        the trailer), which holds for the rootfs. Everything else is verbatim.
        """
        part = self.partition(name)
        if part.payload_end != self.trailer_off:
            raise ValueError(
                f"partition {name!r} is not last; resizing it would shift "
                f"downstream partitions (unsupported)"
            )
        if part.algo != "sha1":
            raise ValueError(f"unexpected hash algo {part.algo!r} for {name!r}")
        buf = bytearray(self.data[: part.payload_off])
        struct.pack_into("<Q", buf, part.size_field_off, len(new_payload))
        buf[part.digest_off : part.digest_off + 20] = hashlib.sha1(new_payload).digest()
        buf += new_payload
        buf += self.data[self.trailer_off :]  # verbatim EOF terminator
        return bytes(buf)

    def manifest(self) -> dict:
        return {
            "magic": "AZ01",
            "version": self.version,
            "part_table_offset": self.part_table_offset,
            "file_size": len(self.data),
            "trailer_off": self.trailer_off,
            "partitions": [
                {
                    "tag": p.tag, "name": p.name, "compression": p.compression,
                    "size": p.size, "algo": p.algo, "sha1": p.digest.hex(),
                    "payload_off": p.payload_off,
                }
                for p in self.partitions
            ],
        }


# ---- CLI ----------------------------------------------------------------

def cmd_info(args) -> int:
    img = AZ01Image.parse(Path(args.image).read_bytes())
    print(json.dumps(img.manifest(), indent=2))
    print("\ndigest check:")
    for name, ok in img.check_digests():
        print(f"  {name:16} {'OK' if ok else 'MISMATCH'}")
    return 0


def cmd_unpack(args) -> int:
    data = Path(args.image).read_bytes()
    img = AZ01Image.parse(data)
    outdir = Path(args.outdir)
    outdir.mkdir(parents=True, exist_ok=True)
    (outdir / "header.bin").write_bytes(data[: img.part_table_offset])
    (outdir / "trailer.bin").write_bytes(data[img.trailer_off :])
    ext = {"xz": "xz", "none": "bin"}
    for i, p in enumerate(img.partitions):
        fn = outdir / f"{i:02d}_{p.name}.{ext.get(p.compression, 'bin')}"
        fn.write_bytes(data[p.payload_off : p.payload_end])
    (outdir / "manifest.json").write_text(json.dumps(img.manifest(), indent=2))
    print(f"unpacked {len(img.partitions)} partitions -> {outdir}")
    for name, ok in img.check_digests():
        print(f"  {name:16} sha1 {'OK' if ok else 'MISMATCH'}")
    return 0


def cmd_pack(args) -> int:
    """Rebuild an image, swapping in a new rootfs payload (already xz-compressed)."""
    img = AZ01Image.parse(Path(args.image).read_bytes())
    new_payload = Path(args.rootfs).read_bytes()
    out = img.replace_payload(args.name, new_payload)
    Path(args.out).write_bytes(out)
    check = AZ01Image.parse(out)
    ok = all(v for _, v in check.check_digests())
    print(f"wrote {args.out} ({len(out)} bytes); digests {'OK' if ok else 'MISMATCH'}")
    return 0 if ok else 1


def cmd_verify(args) -> int:
    """Round-trip: reparse and repack unchanged, assert byte-for-byte identity."""
    data = Path(args.image).read_bytes()
    img = AZ01Image.parse(data)
    digests = img.check_digests()
    all_ok = all(v for _, v in digests)
    print("digest check:")
    for name, ok in digests:
        print(f"  {name:16} {'OK' if ok else 'MISMATCH'}")

    rootfs = img.partition("rootfs")
    same = img.replace_payload("rootfs", data[rootfs.payload_off : rootfs.payload_end])
    identical = same == data
    print(f"\nround-trip (rootfs re-inserted unchanged): "
          f"{'IDENTICAL' if identical else 'DIFFERS'}")
    if not identical:
        for i in range(min(len(same), len(data))):
            if same[i] != data[i]:
                print(f"  first diff at byte {i} (0x{i:x})")
                break
        print(f"  lengths: rebuilt={len(same)} original={len(data)}")
    return 0 if (all_ok and identical) else 1


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description="Denon AZ01 firmware (un)packer")
    sub = ap.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("info", help="print structure + digest check")
    p.add_argument("image")
    p.set_defaults(func=cmd_info)

    p = sub.add_parser("unpack", help="extract partitions to a directory")
    p.add_argument("image")
    p.add_argument("outdir")
    p.set_defaults(func=cmd_unpack)

    p = sub.add_parser("pack", help="swap in a new (xz) payload and repack")
    p.add_argument("image", help="stock base image")
    p.add_argument("rootfs", help="replacement payload (xz-compressed)")
    p.add_argument("out", help="output image path")
    p.add_argument("--name", default="rootfs", help="partition to replace")
    p.set_defaults(func=cmd_pack)

    p = sub.add_parser("verify", help="round-trip + digest self-test")
    p.add_argument("image")
    p.set_defaults(func=cmd_verify)

    args = ap.parse_args(argv)
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())
