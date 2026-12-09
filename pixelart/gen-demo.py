#!/usr/bin/env python3
"""Generate 5 demo 128x128 RGB565 pixel-art pieces into assets/."""
import math, colorsys, os, struct, sys, pathlib

W = H = 128
def rgb565(r, g, b):
    return ((r & 0xf8) << 8) | ((g & 0xfc) << 3) | (b >> 3)

def write_rgb565(path, pix):
    buf = bytearray()
    for y in range(H):
        for x in range(W):
            r, g, b = pix(x, y)
            buf += struct.pack("<H", rgb565(r, g, b))
    pathlib.Path(path).write_bytes(buf)
    print(f"wrote {path}: {len(buf)} bytes")

def wheel(x, y):
    dx, dy = x - 63.5, y - 63.5
    r = math.hypot(dx, dy)
    if r > 62: return (0, 0, 0)
    h = (math.atan2(dy, dx) / (2*math.pi)) + 0.5
    s = r / 62
    rr, gg, bb = colorsys.hsv_to_rgb(h, s, 1.0)
    return (int(rr*255), int(gg*255), int(bb*255))

def mondrian(x, y):
    blocks = [
        (0,0,45,45,(220,30,30)),
        (46,0,127,45,(240,240,240)),
        (0,46,45,127,(30,30,220)),
        (46,46,80,90,(240,200,30)),
        (82,46,127,90,(240,240,240)),
        (46,92,127,127,(30,30,30)),
    ]
    for x0,y0,x1,y1,c in blocks:
        if x0 <= x <= x1 and y0 <= y <= y1:
            if x == x0 or x == x1 or y == y0 or y == y1: return (0,0,0)
            return c
    return (255,255,255)

def checker(x, y):
    sx, sy = x // 16, y // 16
    base = ((sx + sy) & 1)
    px = x % 16; py = y % 16
    if base:
        return (20 + px*14, 20 + py*14, 60)
    return (60, 30 + py*14, 30 + px*14)

def rings(x, y):
    dx, dy = x - 63.5, y - 63.5
    r = math.hypot(dx, dy)
    band = int(r // 6) % 6
    palette = [(255,99,71),(255,165,0),(255,255,0),(50,205,50),(30,144,255),(138,43,226)]
    return palette[band]

def stripes(x, y):
    v = (x + y) // 8
    pal = [(10,10,30),(30,160,200),(10,10,30),(240,240,240)]
    return pal[v % len(pal)]

def main():
    out = sys.argv[1] if len(sys.argv) > 1 else "assets"
    os.makedirs(out, exist_ok=True)
    for name, fn in [("1-wheel", wheel), ("2-mondrian", mondrian), ("3-checker", checker),
                     ("4-rings", rings), ("5-stripes", stripes)]:
        write_rgb565(f"{out}/{name}.rgb565", fn)

if __name__ == "__main__":
    main()
