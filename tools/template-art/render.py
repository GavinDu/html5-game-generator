#!/usr/bin/env python3
"""Render the ready-made template art from its drawings.

Every internal/templates/art/*/*.svg becomes two 240x240 pictures beside
it: <name>.png, as drawn, and <name>.neon.png, the same drawing as glowing
tubes on dark glass. (The other styles are made from the .png by
internal/restyle; its neon keeps an ink outline dark, which suits a photo
but not art that is all outline.) Run it after changing a drawing:

    python3 -m pip install cairosvg pillow
    python3 tools/template-art/render.py
"""
import colorsys
import io
import pathlib
import re

import cairosvg
from PIL import Image, ImageFilter

ART = pathlib.Path(__file__).resolve().parents[2] / "internal" / "templates" / "art"
INK = "#2b2140"
SIZE = 240


def hsv(hex_color):
    h = hex_color.lstrip("#")
    if len(h) == 3:
        h = "".join(c * 2 for c in h)
    return colorsys.rgb_to_hsv(*(int(h[i:i + 2], 16) / 255 for i in (0, 2, 4)))


def rgb_hex(h, s, v):
    return "#" + "".join(f"{round(c * 255):02x}" for c in colorsys.hsv_to_rgb(h, s, v))


def tube_color(svg):
    """The glow is the drawing's first strong color, or cyan for pale art."""
    for fill in re.findall(r'fill="(#[0-9a-f]{3,6})"', svg):
        h, s, v = hsv(fill)
        if fill != INK and s > 0.35:
            return rgb_hex(h, 0.62, 1)
    return "#6fe9ff"


def neon_svg(svg):
    tube = tube_color(svg)

    def fill(m):
        if m.group(1) == INK:
            return f'fill="{tube}"'
        h, s, v = hsv(m.group(1))
        if s < 0.12:  # white glass takes the tube's tint
            h = hsv(tube)[0]
        return f'fill="{rgb_hex(h, min(1, s + 0.25), 0.12 + v * 0.2)}"'

    svg = re.sub(r'(?<![\w-])fill="(#[0-9a-f]{3,6})"', fill, svg)
    return svg.replace(f'stroke="{INK}"', f'stroke="{tube}"')


def render(svg):
    return Image.open(io.BytesIO(cairosvg.svg2png(
        bytestring=svg.encode(), output_width=SIZE, output_height=SIZE))).convert("RGBA")


def main():
    for path in sorted(ART.glob("*/*.svg")):
        svg = path.read_text()
        render(svg).save(path.with_suffix(".png"), optimize=True)
        crisp = render(neon_svg(svg))
        glow = crisp.filter(ImageFilter.GaussianBlur(6))
        glow.putalpha(glow.getchannel("A").point(lambda a: a * 6 // 10))
        Image.alpha_composite(glow, crisp).save(path.with_suffix(".neon.png"), optimize=True)
        print(path.relative_to(ART).with_suffix(""))


if __name__ == "__main__":
    main()
