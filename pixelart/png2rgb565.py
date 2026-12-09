#!/usr/bin/env python3
"""Convert an image to 128x128 RGB565 raw bytes for the RC400L framebuffer.
Usage: png2rgb565.py <input.png> <output.rgb565>"""
import sys
from PIL import Image

def main():
    if len(sys.argv) != 3: sys.exit("usage: png2rgb565.py <in> <out.rgb565>")
    img = Image.open(sys.argv[1]).convert("RGB").resize((128, 128), Image.LANCZOS)
    with open(sys.argv[2], "wb") as f:
        for y in range(128):
            for x in range(128):
                r, g, b = img.getpixel((x, y))
                v = ((r >> 3) << 11) | ((g >> 2) << 5) | (b >> 3)
                f.write(bytes([v & 0xff, (v >> 8) & 0xff]))  # little-endian
    print(f"wrote {sys.argv[2]}: 32768 bytes (128x128 RGB565)")

if __name__ == "__main__":
    main()
