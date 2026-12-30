#!/usr/bin/env python3
"""Render the ready-made template art from its drawings.

Every internal/templates/art/*/*.svg becomes two square pictures beside it:
<name>.png, as drawn, and <name>.neon.png, the same drawing as glowing tubes
on dark glass. (The other styles are made from the .png by internal/restyle;
its neon keeps an ink outline dark, which suits a photo but not art that is
all outline.) A picture has as many pixels as the largest screen shows of it,
and the drawing fills it but for a small margin, so it looks as large in a
game as the size it is given (internal/rules). Run it after changing a
drawing, with names to draw only those:

    python3 -m pip install pillow
    python3 tools/template-art/render.py [name ...]

It draws what the art uses of SVG: paths, circles, ellipses, rounded
rectangles, transforms and opacity, with round line ends and joins.
"""
import colorsys
import math
import pathlib
import re
import sys
import xml.etree.ElementTree as ET
from concurrent.futures import ProcessPoolExecutor

from PIL import Image, ImageDraw, ImageFilter

ART = pathlib.Path(__file__).resolve().parents[2] / "internal" / "templates" / "art"
INK = "#2b2140"
# 384 is sharp up to 135 of a game's own pixels on the largest iPad. The ship's
# wheel is steered by, and shown larger than anything else.
SIZE, LARGE = 384, {"wheel": 512}
MARGIN = 0.035  # of the picture, on the drawing's long side
VIEW, ROOM = 240, 20  # the drawings' own square, and what may lie outside it
FINE = 3  # drawn this much larger, for smooth edges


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


def matmul(m, n):
    a, b, c, d, e, f = m
    g, h, i, j, k, l = n
    return (a * g + c * h, b * g + d * h, a * i + c * j, b * i + d * j, a * k + c * l + e, b * k + d * l + f)


def transform(text):
    m = (1, 0, 0, 1, 0, 0)
    for name, args in re.findall(r"(\w+)\(([^)]*)\)", text or ""):
        v = [float(x) for x in re.split(r"[ ,]+", args.strip())]
        if name == "translate":
            m = matmul(m, (1, 0, 0, 1, v[0], v[1] if len(v) > 1 else 0))
        elif name == "scale":
            m = matmul(m, (v[0], 0, 0, v[-1], 0, 0))
        elif name == "rotate":
            t = math.radians(v[0])
            x, y = v[1:] if len(v) > 1 else (0, 0)
            m = matmul(m, (1, 0, 0, 1, x, y))
            m = matmul(m, (math.cos(t), math.sin(t), -math.sin(t), math.cos(t), 0, 0))
            m = matmul(m, (1, 0, 0, 1, -x, -y))
        else:
            raise ValueError(name)
    return m


def arc(p, rx, ry, turn, large, sweep, q):
    """Points of an SVG arc from p to q (its own appendix F.6)."""
    t = math.radians(turn)
    dx, dy = (p[0] - q[0]) / 2, (p[1] - q[1]) / 2
    x, y = math.cos(t) * dx + math.sin(t) * dy, -math.sin(t) * dx + math.cos(t) * dy
    grow = math.sqrt(max(1, (x / rx) ** 2 + (y / ry) ** 2))
    rx, ry = rx * grow, ry * grow
    k = math.sqrt(max(0, (rx * ry) ** 2 - (rx * y) ** 2 - (ry * x) ** 2) / ((rx * y) ** 2 + (ry * x) ** 2))
    k = k if large != sweep else -k
    cx, cy = k * rx * y / ry, -k * ry * x / rx
    a = math.atan2((y - cy) / ry, (x - cx) / rx)
    b = math.atan2((-y - cy) / ry, (-x - cx) / rx)
    if sweep and b < a:
        b += 2 * math.pi
    if not sweep and b > a:
        b -= 2 * math.pi
    mx, my = (p[0] + q[0]) / 2, (p[1] + q[1]) / 2
    out = []
    for i in range(1, 41):
        u = a + (b - a) * i / 40
        ex, ey = rx * math.cos(u) + cx, ry * math.sin(u) + cy
        out.append((math.cos(t) * ex - math.sin(t) * ey + mx, math.sin(t) * ex + math.cos(t) * ey + my))
    return out


def curve(points):
    """Points of a Bezier curve of any order, without its first."""
    out = []
    for i in range(1, 33):
        t, ps = i / 32, points
        while len(ps) > 1:
            ps = [(a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t) for a, b in zip(ps, ps[1:])]
        out.append(ps[0])
    return out


def path(d):
    """A path as lines: a list of (points, closed)."""
    tokens = re.findall(r"[A-Za-z]|-?(?:\d+\.?\d*|\.\d+)(?:e-?\d+)?", d)
    lines, at, i, cmd = [], (0, 0), 0, ""
    start, back = (0, 0), None

    def take(n):
        nonlocal i
        v = [float(x) for x in tokens[i:i + n]]
        i += n
        return v

    while i < len(tokens):
        if tokens[i].isalpha():
            cmd = tokens[i]
            i += 1
        rel, up = cmd.islower(), cmd.upper()
        here = lambda x, y: (x + at[0], y + at[1]) if rel else (x, y)
        if up == "Z":
            lines[-1] = (lines[-1][0], True)
            at, back = start, None
            continue
        if up == "M":
            at = start = here(*take(2))
            lines.append(([at], False))
            cmd, back = "l" if rel else "L", None
            continue
        if lines[-1][1]:
            lines.append(([at], False))
        pts = lines[-1][0]
        if up in "LHV":
            if up == "L":
                at = here(*take(2))
            elif up == "H":
                at = (take(1)[0] + (at[0] if rel else 0), at[1])
            else:
                at = (at[0], take(1)[0] + (at[1] if rel else 0))
            pts.append(at)
            back = None
        elif up == "A":
            rx, ry, turn, large, sweep, x, y = take(7)
            to = here(x, y)
            pts += arc(at, rx, ry, turn, bool(large), bool(sweep), to)
            at, back = to, None
        else:
            n = {"C": 3, "S": 2, "Q": 2, "T": 1}[up]
            v = take(2 * n)
            ps = [here(v[2 * j], v[2 * j + 1]) for j in range(n)]
            if up in "ST":  # goes on from the curve before it
                kept = back if back and back[0] == ("C" if up == "S" else "Q") else None
                ps.insert(0, (2 * at[0] - kept[1][0], 2 * at[1] - kept[1][1]) if kept else at)
            pts += curve([at] + ps)
            back = ("C" if up in "CS" else "Q", ps[-2])
            at = ps[-1]
    return lines


def oval(cx, cy, rx, ry):
    return [([(cx + rx * math.cos(a * math.pi / 90), cy + ry * math.sin(a * math.pi / 90)) for a in range(180)], True)]


def shape(e):
    n = lambda k, d=0: float(e.get(k, d))
    tag = e.tag.split("}")[1]
    if tag == "path":
        return path(e.get("d"))
    if tag == "circle":
        return oval(n("cx"), n("cy"), n("r"), n("r"))
    if tag == "ellipse":
        return oval(n("cx"), n("cy"), n("rx"), n("ry"))
    x, y, w, h, r = n("x"), n("y"), n("width"), n("height"), n("rx")
    return path(f"M{x + r} {y}H{x + w - r}A{r} {r} 0 0 1 {x + w} {y + r}V{y + h - r}A{r} {r} 0 0 1 {x + w - r} {y + h}"
                f"H{x + r}A{r} {r} 0 0 1 {x} {y + h - r}V{y + r}A{r} {r} 0 0 1 {x + r} {y}Z")


def render(svg, scale):
    """The drawing with ROOM around it, at scale pixels for one of its own."""
    big = scale * FINE
    side = round((VIEW + 2 * ROOM) * big)
    out = Image.new("RGBA", (side, side))

    def paint(mask, color, opacity):
        h = color.lstrip("#")
        h = "".join(c * 2 for c in h) if len(h) == 3 else h
        layer = Image.new("RGBA", out.size, tuple(int(h[i:i + 2], 16) for i in (0, 2, 4)) + (0,))
        layer.putalpha(mask.point(lambda a: round(a * opacity)))
        out.alpha_composite(layer)

    def walk(e, m, style):
        style = {**style, **{k: e.get(k) for k in ("fill", "stroke", "stroke-width") if e.get(k)}}
        opacity = float(e.get("opacity", 1))
        m = matmul(m, transform(e.get("transform")))
        tag = e.tag.split("}")[1]
        if tag in ("svg", "g"):
            for child in e:
                walk(child, m, style)
            return
        a, b, c, d, x, y = m
        to = lambda p: ((a * p[0] + c * p[1] + x + ROOM) * big, (b * p[0] + d * p[1] + y + ROOM) * big)
        lines = [([to(p) for p in pts], closed) for pts, closed in shape(e)]
        if style.get("fill", "#000") != "none":
            mask = Image.new("L", out.size)
            for pts, _ in lines:
                if len(pts) > 2:
                    ImageDraw.Draw(mask).polygon(pts, fill=255)
            paint(mask, style.get("fill", "#000"), opacity)
        if style.get("stroke", "none") != "none":
            mask = Image.new("L", out.size)
            draw = ImageDraw.Draw(mask)
            r = float(style.get("stroke-width", 1)) * math.sqrt(abs(a * d - b * c)) * big / 2
            for pts, closed in lines:
                pts = pts + pts[:1] if closed else pts
                for p, q in zip(pts, pts[1:]):
                    l = math.hypot(q[0] - p[0], q[1] - p[1])
                    if l > 0:
                        nx, ny = (p[1] - q[1]) / l * r, (q[0] - p[0]) / l * r
                        draw.polygon([(p[0] + nx, p[1] + ny), (q[0] + nx, q[1] + ny), (q[0] - nx, q[1] - ny), (p[0] - nx, p[1] - ny)], fill=255)
                for p in pts:
                    draw.ellipse((p[0] - r, p[1] - r, p[0] + r, p[1] + r), fill=255)
            paint(mask, style["stroke"], opacity)

    walk(ET.fromstring(svg), (1, 0, 0, 1, 0, 0), {})
    return smaller(out, FINE)


def smaller(im, k):
    """im at a k-th of its size, without see-through pixels darkening it."""
    size = (round(im.width / k), round(im.height / k))
    return im.convert("RGBa").resize(size, Image.BOX).convert("RGBA")


def draw(file):
    svg = file.read_text()
    size = LARGE.get(file.stem, SIZE)
    # Where the drawing is, from a small copy, and then how large to draw it.
    box = render(svg, 2).getchannel("A").point(lambda a: 255 * (a >= 128)).getbbox()
    wide = max(box[2] - box[0], box[3] - box[1]) / 2
    scale = size * (1 - 2 * MARGIN) / wide
    cx, cy = (box[0] + box[2]) / 4 * scale, (box[1] + box[3]) / 4 * scale
    left, top = round(cx - size / 2), round(cy - size / 2)

    def framed(text):
        out = Image.new("RGBA", (size, size))
        out.paste(render(text, scale), (-left, -top))
        return out

    framed(svg).save(file.with_suffix(".png"), optimize=True)
    crisp = framed(neon_svg(svg))
    glow = crisp.filter(ImageFilter.GaussianBlur(6 * scale))
    glow.putalpha(glow.getchannel("A").point(lambda a: a * 6 // 10))
    Image.alpha_composite(glow, crisp).save(file.with_suffix(".neon.png"), optimize=True)
    return str(file.relative_to(ART).with_suffix(""))


def main():
    files = [f for f in sorted(ART.glob("*/*.svg")) if len(sys.argv) < 2 or f.stem in sys.argv[1:]]
    with ProcessPoolExecutor() as pool:
        for name in pool.map(draw, files):
            print(name)


if __name__ == "__main__":
    main()
