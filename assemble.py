"""Build the LT26w boot image from the verified MEA kernel and selector ramdisk."""

import gzip
import hashlib
import stat
import struct
from pathlib import Path

from inspect_sony_elf import inspect

BUILD = Path(__file__).resolve().parent / "build"
MEA_SHA256 = "154577d01e3ba876c9c12e1a8aed0a1de2533bbb923525e8886356b54ce5c98f"
ELF_HEADER_SIZE = 52
PROGRAM = struct.Struct("<8I")
KERNEL, RAMDISK, RPM = range(3)


def align4(offset):
    return (offset + 3) & ~3


def read_cpio(archive):
    """Read concatenated newc archives and remember where each filename starts."""
    files = {}
    names = {}
    offset = 0
    while offset < len(archive):
        if not any(archive[offset : offset + 4]):
            offset += 4
            continue

        header = archive[offset : offset + 110]
        if len(header) != 110 or header[:6] not in (b"070701", b"070702"):
            raise ValueError(f"Bad newc header at {offset}")
        fields = [int(header[i : i + 8], 16) for i in range(6, 110, 8)]
        mode, size, name_size = fields[1], fields[6], fields[11]
        offset += 110
        raw = archive[offset : offset + name_size]
        if len(raw) != name_size or not raw.endswith(b"\0") or b"\0" in raw[:-1]:
            raise ValueError(f"Bad filename at {offset}")
        name = raw[:-1].decode().removeprefix("./")
        name_offset = offset + len(raw) - len(name.encode()) - 1
        start = align4(offset + name_size)
        offset = align4(start + size)
        if start + size > len(archive):
            raise ValueError(f"Truncated file {name}")
        if name == "TRAILER!!!":
            continue
        if not name or name in files or name.startswith("/") or ".." in name.split("/"):
            raise ValueError(f"Unsafe or duplicate path {name!r}")
        names[name] = name_offset
        files[name] = mode, archive[start : start + size]
    return files, names


def merge_ramdisks(original, extra):
    stock, names = read_cpio(original)
    additions, _ = read_cpio(extra)
    for path in additions:
        if path != "init" and path.split("/")[0] != "dual":
            raise ValueError(f"Unexpected selector file {path}")
    if not additions["init"][1].startswith(b"\x7fELF"):
        raise ValueError("Missing ELF selector")

    # The names have equal length. Keep all Sony headers and padding intact.
    pos = names["init"]
    combined = original[:pos] + b"sony" + original[pos + 4 :] + extra
    files, _ = read_cpio(combined)
    stock["sony"] = stock.pop("init")
    if any(files.get(name) != entry for name, entry in stock.items()):
        raise ValueError("Stock ramdisk changed")
    if files["sbin/ueventd"][1] != b"../init":
        raise ValueError("Unexpected ueventd link")
    if not stat.S_ISDIR(files["dual/alpine"][0]) or any(
        name.startswith("dual/alpine/") for name in files
    ):
        raise ValueError("Alpine mount point must be an empty directory")
    return combined


def segment(image, index):
    offset = ELF_HEADER_SIZE + index * PROGRAM.size
    kind, start, va, pa, size, mem_size, flags, alignment = PROGRAM.unpack_from(
        image, offset
    )
    if kind != 1 or va != pa or size != mem_size or start + size > len(image):
        raise ValueError(f"Unexpected Sony segment {index}")
    return image[start : start + size], pa, flags, alignment


def assemble(stock, extra):
    if hashlib.sha256(stock).hexdigest() != MEA_SHA256:
        raise ValueError("Unexpected kernel-MEA.elf checksum")
    original = gzip.decompress(segment(stock, RAMDISK)[0])
    combined = merge_ramdisks(original, extra)

    image = bytearray(4096)
    image[:ELF_HEADER_SIZE] = stock[:ELF_HEADER_SIZE]
    struct.pack_into("<H", image, 44, 3)  # ELF32 e_phnum
    for index in (KERNEL, RAMDISK, RPM):
        payload, address, flags, alignment = segment(stock, index)
        if index == RAMDISK:
            payload = gzip.compress(combined, mtime=0)
            if address != 0x41300000 or address + len(payload) >= 0x42E00000:
                raise ValueError("Ramdisk outside the Sony load region")
        size = len(payload)
        PROGRAM.pack_into(
            image,
            ELF_HEADER_SIZE + index * PROGRAM.size,
            1,
            len(image),
            address,
            address,
            size,
            size,
            flags,
            alignment,
        )
        image.extend(payload)

    for index in (KERNEL, RPM):
        if segment(image, index) != segment(stock, index):
            raise ValueError(f"Changed segment {index}")
    if gzip.decompress(segment(image, RAMDISK)[0]) != combined:
        raise ValueError("Ramdisk verification failed")
    if len(image) >= 15 * 1024**2:
        raise ValueError("Image exceeds LT26w size limit")
    return image


def main():
    stock = (BUILD / "kernel-MEA.elf").read_bytes()
    extra = gzip.decompress((BUILD / "sd-extra.gz").read_bytes())
    image = assemble(stock, extra)
    print(inspect(image))
    (BUILD / "Alpine-SD.elf").write_bytes(image)


if __name__ == "__main__":
    main()
