"""Export the Cafe Contigo cat icons with Python's standard library.

Run from any directory: python3 scripts/generate-brand-icons.py
Edit PIXELS to change the shared design, then commit all three exported icons.
"""

from pathlib import Path
import struct
import zlib


PIXELS = (
    "................",
    "................",
    "..##........##..",
    "..###......###..",
    "..#.##....##.#..",
    "..#..######..#..",
    "..#..........#..",
    "..#..........#..",
    "..#..##..##..#..",
    "..#..........#..",
    "..#....##....#..",
    "...#..#..#..#...",
    "...###....###...",
    ".....######.....",
    "................",
    "................",
)
BACKGROUND = bytes.fromhex("030803")
FOREGROUND = bytes.fromhex("65e52c")
OUTPUT = Path(__file__).resolve().parents[1] / "frontend" / "public"


def chunk(kind, data):
    return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))


def png(size):
    rows = bytearray()
    for y in range(size):
        rows.append(0)  # PNG filter: none.
        for x in range(size):
            rows.extend(FOREGROUND if PIXELS[y * 16 // size][x * 16 // size] == "#" else BACKGROUND)
    header = struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(rows, 9)) + chunk(b"IEND", b"")


def main():
    # One SVG path with integer coordinates preserves the same 16-pixel master.
    path = " ".join(
        f"M{x} {y}h1v1h-1z"
        for y, row in enumerate(PIXELS)
        for x, pixel in enumerate(row)
        if pixel == "#"
    )
    svg = (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="32" height="32" shape-rendering="crispEdges">\n'
        '  <title>Cafe Contigo cat</title>\n'
        f'  <path fill="#{BACKGROUND.hex()}" d="M0 0h16v16H0z"/>\n'
        f'  <path fill="#{FOREGROUND.hex()}" d="{path}"/>\n'
        '</svg>\n'
    )
    (OUTPUT / "favicon.svg").write_text(svg)
    (OUTPUT / "apple-touch-icon.png").write_bytes(png(180))

    images = [(size, png(size)) for size in (16, 32)]
    offset = 6 + 16 * len(images)
    entries = bytearray()
    for size, data in images:
        entries.extend(struct.pack("<BBBBHHII", size, size, 0, 0, 1, 24, len(data), offset))
        offset += len(data)
    (OUTPUT / "favicon.ico").write_bytes(
        struct.pack("<HHH", 0, 1, len(images)) + entries + b"".join(data for _, data in images)
    )


if __name__ == "__main__":
    main()
