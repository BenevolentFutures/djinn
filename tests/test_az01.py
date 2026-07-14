#!/usr/bin/env python3
"""Fast, hermetic tests for the AZ01 (un)packer.

The bulk of the suite builds tiny synthetic AZ01 images in-memory, so it runs in
milliseconds with no firmware blobs. If a real stock image is present at
``firmware/PRIMEGO-5.0.3.img`` an extra end-to-end smoke runs against it.

Run standalone (no pytest needed):   python3 tests/test_az01.py
Or under pytest:                     pytest tests/test_az01.py
"""
from __future__ import annotations

import hashlib
import struct
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "tools"))
import az01  # noqa: E402


# ---- synthetic AZ01 builder (mirrors the on-disk grammar) ---------------

def _enc_str_fixed(s: str) -> bytes:
    """length(excl NUL) + bytes + NUL, padded to 4-byte boundary (payload only)."""
    b = s.encode("ascii")
    body = b + b"\x00"
    body += b"\x00" * (az01._align4(len(body)) - len(body))
    return struct.pack("<I", len(b)) + body

def _enc_blob(data: bytes) -> bytes:
    body = data + b"\x00" * (az01._align4(len(data)) - len(data))
    return struct.pack("<I", len(data)) + body

def _partition(tag: str, name: str, comp: str, payload: bytes) -> bytes:
    tag_b = tag.encode("ascii")
    tag_b += b"\x00" * (8 - len(tag_b))
    digest = hashlib.sha1(payload).digest()
    return (
        tag_b
        + struct.pack("<Q", len(payload))
        + _enc_str_fixed(name)
        + _enc_str_fixed(comp)
        + struct.pack("<I", 1)          # hash_count
        + _enc_str_fixed("sha1")
        + _enc_blob(digest)
        + payload
    )

def build_synth(rootfs: bytes = b"hello-rootfs-payload") -> bytes:
    header = b"AZ01" + struct.pack("<I", 1) + struct.pack("<I", 0)  # part_table_offset fixed below
    # opaque metadata region, then partitions start right after the 12-byte prefix
    part_table_offset = 12
    header = b"AZ01" + struct.pack("<I", 1) + struct.pack("<I", part_table_offset)
    parts = (
        _partition("PARTP", "splash", "none", b"\xaa" * 32)
        + _partition("PARTX", "recoverysplash", "none", b"\xbb" * 16)
        + _partition("PARTL", "rootfs", "xz", rootfs)
    )
    trailer = struct.pack("<I", 0) + b"EOF\x00" + struct.pack("<I", 0x10) + struct.pack("<Q", 0)
    return header + parts + trailer


# ---- tests --------------------------------------------------------------

def test_parse_finds_all_partitions():
    img = az01.AZ01Image.parse(build_synth())
    names = [p.name for p in img.partitions]
    assert names == ["splash", "recoverysplash", "rootfs"], names

def test_stored_digests_match_payloads():
    img = az01.AZ01Image.parse(build_synth())
    assert all(ok for _, ok in img.check_digests())

def test_roundtrip_unchanged_is_identical():
    data = build_synth()
    img = az01.AZ01Image.parse(data)
    r = img.partition("rootfs")
    rebuilt = img.replace_payload("rootfs", data[r.payload_off : r.payload_end])
    assert rebuilt == data

def test_replace_payload_updates_size_and_sha1():
    data = build_synth()
    img = az01.AZ01Image.parse(data)
    new_rootfs = b"a-different-and-longer-rootfs-payload-xxxxxxxxxx"
    out = img.replace_payload("rootfs", new_rootfs)
    re = az01.AZ01Image.parse(out)
    rp = re.partition("rootfs")
    assert rp.size == len(new_rootfs)
    assert rp.digest == hashlib.sha1(new_rootfs).digest()
    assert all(ok for _, ok in re.check_digests())
    # everything before the rootfs entry (header, splash, recoverysplash) is byte-identical
    assert out[: img.partition("rootfs").entry_off] == data[: img.partition("rootfs").entry_off]
    assert re.partition("splash").digest == img.partition("splash").digest
    assert re.partition("recoverysplash").digest == img.partition("recoverysplash").digest

def test_shorter_payload_also_works():
    data = build_synth(rootfs=b"X" * 100)
    img = az01.AZ01Image.parse(data)
    out = img.replace_payload("rootfs", b"tiny")
    re = az01.AZ01Image.parse(out)
    assert re.partition("rootfs").size == 4
    assert all(ok for _, ok in re.check_digests())

def test_rejects_non_az01():
    try:
        az01.AZ01Image.parse(b"NOPE" + b"\x00" * 32)
    except ValueError:
        return
    raise AssertionError("expected ValueError on bad magic")


def test_real_firmware_smoke():
    """End-to-end against the real stock image, if present (else skipped)."""
    img_path = Path(__file__).resolve().parent.parent / "firmware" / "PRIMEGO-5.0.3.img"
    if not img_path.exists():
        print("  (skip: real firmware not present)")
        return
    data = img_path.read_bytes()
    img = az01.AZ01Image.parse(data)
    assert all(ok for _, ok in img.check_digests()), "stock digests must verify"
    r = img.partition("rootfs")
    rebuilt = img.replace_payload("rootfs", data[r.payload_off : r.payload_end])
    assert rebuilt == data, "real-image round-trip must be byte-identical"


def _main() -> int:
    tests = [v for k, v in sorted(globals().items()) if k.startswith("test_")]
    failed = 0
    for t in tests:
        try:
            t()
            print(f"PASS  {t.__name__}")
        except AssertionError as e:
            failed += 1
            print(f"FAIL  {t.__name__}: {e}")
        except Exception as e:  # noqa: BLE001
            failed += 1
            print(f"ERROR {t.__name__}: {type(e).__name__}: {e}")
    print(f"\n{len(tests) - failed}/{len(tests)} passed")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(_main())
