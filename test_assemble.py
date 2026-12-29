import unittest
from stat import S_IFDIR, S_IFREG

from assemble import assemble, merge_ramdisks, read_cpio


def entry(name, data=b"", mode=S_IFREG):
    fields = [0, mode, 0, 0, 1, 0, len(data), 0, 0, 0, 0, len(name) + 1, 0]
    header = "070701" + "".join(f"{n:08x}" for n in fields)
    record = (header + name).encode() + b"\0"
    return record + bytes(-len(record) % 4) + data + bytes(-len(data) % 4)


class ImageTests(unittest.TestCase):
    def test_only_rename_the_init_entry(self):
        marker = b"0000000500000000init\0"
        stock = (
            entry("marker", marker)
            + entry("./init", b"sony init")
            + entry("sbin/ueventd", b"../init")
            + entry("TRAILER!!!")
        )
        extra = entry("init", b"\x7fELF") + entry("dual/alpine", mode=S_IFDIR)
        files, _ = read_cpio(merge_ramdisks(stock, extra))
        self.assertEqual(files["marker"][1], marker)
        self.assertEqual(files["sony"][1], b"sony init")
        self.assertEqual(files["init"][1], b"\x7fELF")

    def test_reject_bad_archives(self):
        for archive in [
            entry("/init"),
            entry("../init"),
            entry("init") * 2,
            entry("init", b"test")[:-1],
            b"070701",
        ]:
            with self.subTest(archive=archive), self.assertRaises(ValueError):
                read_cpio(archive)

    def test_reject_unknown_kernel(self):
        with self.assertRaisesRegex(ValueError, "checksum"):
            assemble(b"unknown", b"")
