#!/usr/bin/env python3
"""Regenerate the synthetic Q-DAS host fixtures. No customer or vendor data."""
from pathlib import Path

HEAD = """K0100 2
K1001 4711
K1002 Wellenlager Größe Ø 20
K2001/1 1
K2002/1 Diameter
K2101/1 20.05
K2110/1 19.95
K2111/1 20.15
K2142/1 mm
K2001/2 2
K2002/2 Visual check
K2004/2 1
K5111/1 1
"""
# ¤ and ¶ are the manual's printed forms of 0x0F and 0x14.
LINES = """20.01¶0¶12.03.2026/14:12:35¶0¶#B1¶0¶7¤25000¶2¶0
20.07¶0¶12.03.2026/14:21:59¶3¤25000¶0¶0
0¶255¶12.03.2026/14:30:00¶0¶#¤25000¶1¶0
"""
FIELDS = """K0001/1 20.01
K0020/2 25000
K0021/2 2
K0002/0 0
K0004/0 12.03.2026/14:12:35
K0006/1 B1
K0001/1 20.07
K0009/1 re-measured
"""


# ソ and 表 contain the byte 0x5C in Shift_JIS. The second line leaves the date
# and batch positions empty, which the manual does not define.
SHIFT_JIS = """K0100 1
K1001 4711
K1002 軸受 ソケット
K2001/1 1
K2002/1 表面の直径
20.01¶0¶03/04/2026/14:12:35¶0¶#B1¶0¶7
20.07¶0¶¶0¶¶0¶8
"""


def encode(text, charset="cp1252"):
    text = text.replace("¤", "\x0f").replace("¶", "\x14").replace("\n", "\r\n")
    return text.encode(charset)


FIXTURES = {
    "lines.dfq": HEAD + LINES,
    "fields.dfq": HEAD + FIELDS,
    "split.dfd": HEAD,
    "split.dfx": LINES,
    "shift_jis.dfq": SHIFT_JIS,
    "malformed.dfq": HEAD + "20.01¤25000¶2¤1\n",
}

CHARSETS = {"shift_jis.dfq": "cp932"}

if __name__ == "__main__":
    for name, text in FIXTURES.items():
        (Path(__file__).parent / "host/Resources" / name).write_bytes(
            encode(text, CHARSETS.get(name, "cp1252")))
