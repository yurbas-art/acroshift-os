#!/usr/bin/env python3
"""Read-only report for 32-bit ARM Sony mkelf images. No flashing or unpacking."""

import argparse
import hashlib
import struct
from pathlib import Path


def inspect(data):
    hdr = struct.Struct("<16sHHIIIIIHHHHHH")
    ph = struct.Struct("<IIIIIIII")
    if len(data) < hdr.size:
        raise ValueError("truncated header")
    ident, kind, machine, ver, entry, offset, _, _, hsize, stride, count, *_ = (
        hdr.unpack_from(data)
    )
    if ident[:7] != b"\x7fELF\x01\x01\x01" or (kind, machine, ver) != (2, 40, 1):
        raise ValueError(
            "expected ARM ELF32 little endian executable, not SIN or Android boot.img"
        )
    end = offset + stride * count
    if not (
        hsize == 52
        and offset >= 52
        and stride == 32
        and 1 <= count <= 128
        and end <= len(data)
    ):
        raise ValueError("invalid program header table")
    names = {
        0x80000000: "ramdisk",
        0x01000000: "RPM",
        0x40000000: "IPL",
        0x20000000: "cmdline",
    }
    lines = [
        f"ELF32 ARM LE | OSABI 0x{ident[7]:02x} | entry 0x{entry:08x} | {count} segments"
    ]
    regions = []
    for i in range(count):
        ty, pos, va, pa, sz, mem, flags, align = ph.unpack_from(
            data, offset + i * stride
        )
        if pos + sz > len(data) or (sz and pos < end) or (ty == 1 and sz > mem):
            raise ValueError(f"bad segment {i}")
        if sz and any(pos < e and pos + sz > s for s, e in regions):
            raise ValueError(f"file overlap at {i}")
        if sz:
            regions.append((pos, pos + sz))
        blob = data[pos : pos + sz]
        label = names.get(flags & 0xE1000000, "unknown")
        if ty == 1 and blob[36:40] == bytes.fromhex("18286f01"):
            label = "ARM zImage"
        digest = hashlib.sha256(blob).hexdigest()
        lines.append(
            f"{i} {label}: type={ty} flags=0x{flags:08x} offset={pos} size={sz} mem={mem} vaddr=0x{va:08x} paddr=0x{pa:08x} align={align} sha256={digest}"
        )
    return "\n".join(lines)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("file", type=Path)
    path = p.parse_args().file
    if not path.is_file() or path.stat().st_size > 128 * 1024**2:
        p.error("supply a regular ELF file up to 128 MiB")
    try:
        print(inspect(path.read_bytes()))
    except ValueError as e:
        p.error(str(e))
