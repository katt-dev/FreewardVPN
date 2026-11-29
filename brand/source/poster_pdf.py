"""The A4 poster as a vector PDF: real text and curves, sharp at any zoom.

Run from anywhere: python brand/source/poster_pdf.py
Writes brand/poster-a4-black.pdf and brand/poster-a4-white.pdf. Layout
numbers are poster pixels at 300 dpi, the same as the PNG posters, and PIL
measures the text so both come out in the same places.
"""
import json
import os
import sys
import tempfile

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import art  # noqa: E402
from art import Image, ImageDraw, INK, PAPER, GREY, W, H, OUTLINE, SLIT, BRAND, HERE, font  # noqa: E402
from fontTools.ttLib import TTFont as FontFile  # noqa: E402
from fontTools.varLib import instancer  # noqa: E402
from reportlab.pdfbase import pdfmetrics  # noqa: E402
from reportlab.pdfbase.ttfonts import TTFont  # noqa: E402
from reportlab.pdfgen import canvas  # noqa: E402
from reportlab.pdfgen.canvas import FILL_EVEN_ODD, FILL_NON_ZERO  # noqa: E402

PW, PH = 2480, 3508
K = 72 / 300  # points per poster pixel
M = 170
CARD = (M, 2050, PW - M, 3330)
QR = (250, 2130, 1100)
KAPPA = 0.5523  # a quarter circle as one Bezier curve

WORDS = {
    "hook": ("Интернет, который", "не следит за тобой."),
    "tagline": "Приватность. Стабильность. Честность.",
    "price": "59 ₽", "per": "за месяц", "coffee": "Дешевле чашки кофе",
    "facts": ("3 дня бесплатно", "Без рекламы", "Не продаём данные", "Трафик без лимита"),
    "aim": "Наведи камеру", "aim_note": "и подключи VPN за минуту",
}

# Static cuts of the variable font, because PDF fonts have no weight axis.
fonts_dir = tempfile.mkdtemp()
for weight in (500, 600, 700, 800):
    cut = instancer.instantiateVariableFont(FontFile(os.path.join(HERE, "fonts", "Inter.ttf")), {"wght": weight, "opsz": 32})
    # Each cut needs its own name inside, or a PDF viewer shows them all as one weight.
    for name_id, value in ((1, f"Inter W{weight}"), (4, f"Inter W{weight}"), (6, f"Inter-W{weight}")):
        cut["name"].setName(value, name_id, 3, 1, 0x409)
        cut["name"].setName(value, name_id, 1, 0, 0)
    path = os.path.join(fonts_dir, f"Inter-{weight}.ttf")
    cut.save(path)
    pdfmetrics.registerFont(TTFont(f"Inter-{weight}", path))

measure = ImageDraw.Draw(Image.new("RGB", (8, 8)))


def rgb(c):
    return tuple(v / 255 for v in c)


def pt(x, y):
    return x * K, (PH - y) * K


class Poster:
    def __init__(self, c):
        self.c = c

    def fill(self, colour):
        self.c.setFillColorRGB(*rgb(colour))

    def text(self, xy, words, size, weight, colour):
        """Places text where PIL's d.text(xy) would: xy is the top of the font's ascent."""
        ascent = font(size, weight).getmetrics()[0]
        self.fill(colour)
        self.c.setFont(f"Inter-{weight}", size * K)
        self.c.drawString(*pt(xy[0], xy[1] + ascent), words)

    def path(self, points, closed=True):
        p = self.c.beginPath()
        p.moveTo(*pt(*points[0]))
        for x, y in points[1:]:
            p.lineTo(*pt(x, y))
        if closed:
            p.close()
        return p

    def smooth(self, points):
        """A closed curve through the points (Catmull-Rom as Bezier), so the shape has no facets."""
        p = self.c.beginPath()
        n = len(points)
        p.moveTo(*pt(*points[0]))
        for i in range(n):
            p0, p1, p2, p3 = points[i - 1], points[i], points[(i + 1) % n], points[(i + 2) % n]
            c1 = (p1[0] + (p2[0] - p0[0]) / 6, p1[1] + (p2[1] - p0[1]) / 6)
            c2 = (p2[0] - (p3[0] - p1[0]) / 6, p2[1] - (p3[1] - p1[1]) / 6)
            p.curveTo(*pt(*c1), *pt(*c2), *pt(*p2))
        p.close()
        return p

    def cross(self, x, y, height, colour, under):
        scale = height / H
        width = round(W * scale)
        self.fill(colour)
        self.c.drawPath(self.path([(x + px * scale, y + py * scale) for px, py in OUTLINE]), fill=1, stroke=0)
        centre = x + width / 2
        self.fill(under)  # the slit shows whatever lies underneath
        lx, ty = pt(centre - SLIT * scale, y)
        self.c.rect(lx, ty - height * K, 2 * SLIT * scale * K, height * K, fill=1, stroke=0)
        return width

    def rounded(self, box, radius, colour):
        x0, y0, x1, y1 = box
        self.fill(colour)
        lx, by = pt(x0, y1)
        self.c.roundRect(lx, by, (x1 - x0) * K, (y1 - y0) * K, radius * K, fill=1, stroke=0)


def qr(poster, data, under):
    """The same shapes as renderQR in internal/bot/qr.go, as curves."""
    n, bits = data["n"], data["bits"]
    side = n // 4
    if side % 2 != n % 2:
        side += 1
    clear = (n - side) // 2
    left, top, size = QR
    m = size / n
    eps = 0.02  # neighbouring pieces overlap a hair, so no seams show

    def in_eye(x, y):
        return (x < 7 or x >= n - 7) and y < 7 or x < 7 and y >= n - 7

    def dark(x, y):
        if x < 0 or y < 0 or x >= n or y >= n or in_eye(x, y) or clear <= x < n - clear and clear <= y < n - clear:
            return False
        return bits[y][x] == 1

    def at(x, y):
        return left + x * m, top + y * m

    c = poster.c
    p = c.beginPath()

    def arc(path, p0, p3, centre):
        c1 = (p0[0] + KAPPA * (p3[0] - centre[0]), p0[1] + KAPPA * (p3[1] - centre[1]))
        c2 = (p3[0] + KAPPA * (p0[0] - centre[0]), p3[1] + KAPPA * (p0[1] - centre[1]))
        path.curveTo(*pt(*at(*c1)), *pt(*at(*c2)), *pt(*at(*p3)))

    for y in range(n):
        for x in range(n):
            cx, cy = x + 0.5, y + 0.5
            if dark(x, y):
                lo = x - (eps if dark(x - 1, y) else 0)
                hi = x + 1 + (eps if dark(x + 1, y) else 0)
                up = y - (eps if dark(x, y - 1) else 0)
                dn = y + 1 + (eps if dark(x, y + 1) else 0)
                mids = [(cx, up), (hi, cy), (cx, dn), (lo, cy)]
                corners = [(hi, up, 1, -1), (hi, dn, 1, 1), (lo, dn, -1, 1), (lo, up, -1, -1)]
                p.moveTo(*pt(*at(*mids[0])))
                for i, (kx, ky, dx, dy) in enumerate(corners):
                    nxt = mids[(i + 1) % 4]
                    if dark(x + dx, y) or dark(x, y + dy):
                        p.lineTo(*pt(*at(kx, ky)))
                        p.lineTo(*pt(*at(*nxt)))
                    else:
                        arc(p, mids[i], nxt, (cx, cy))
                p.close()
            elif not in_eye(x, y):
                for dx in (-1, 1):
                    for dy in (-1, 1):
                        if dark(x + dx, y) and dark(x, y + dy) and dark(x + dx, y + dy):
                            corner = (cx + 0.5 * dx + eps * dx, cy + 0.5 * dy + eps * dy)
                            ex, ey = (cx + 0.5 * dx, cy), (cx, cy + 0.5 * dy)
                            out_x, out_y = (ex[0] + eps * dx, ex[1]), (ey[0], ey[1] + eps * dy)
                            # Every piece turns the same way as the modules, so
                            # where pieces overlap they add up instead of cancelling.
                            first, last, a0, a1 = (out_x, out_y, ex, ey) if dx * dy < 0 else (out_y, out_x, ey, ex)
                            p.moveTo(*pt(*at(*corner)))
                            p.lineTo(*pt(*at(*first)))
                            p.lineTo(*pt(*at(*a0)))
                            arc(p, a0, a1, (cx, cy))
                            p.lineTo(*pt(*at(*last)))
                            p.close()
    poster.fill(INK)
    c.drawPath(p, fill=1, stroke=0, fillMode=FILL_NON_ZERO)

    def box(path, x0, y0, x1, y1, r):
        bx, by = at(x0, y1)
        path.roundRect(*pt(bx, by), (x1 - x0) * m * K, (y1 - y0) * m * K, r * m * K)

    for ex, ey in ((0, 0), (n - 7, 0), (0, n - 7)):
        ring = c.beginPath()
        box(ring, ex, ey, ex + 7, ey + 7, 2.2)
        box(ring, ex + 1, ey + 1, ex + 6, ey + 6, 1.4)
        c.drawPath(ring, fill=1, stroke=0, fillMode=FILL_EVEN_ODD)  # the inner box is a hole
        core = c.beginPath()
        box(core, ex + 2, ey + 2, ex + 5, ey + 5, 0.9)
        c.drawPath(core, fill=1, stroke=0)
    # the logo in the clearing, as large as media/qr-logo-a4.png
    logo_h = 220
    logo_w = round(W * logo_h / H)
    poster.cross(left + (size - logo_w) // 2, top + (size - logo_h) // 2, logo_h, INK, under)


def draw(path, back, ink, card_fill, quiet):
    c = canvas.Canvas(path, pagesize=(PW * K, PH * K))
    c.setTitle("Freeward VPN")
    c.setAuthor("Freeward VPN")
    poster = Poster(c)
    poster.fill(back)
    c.rect(0, 0, PW * K, PH * K, fill=1, stroke=0)

    shape = json.load(open(os.path.join(HERE, "poster_shape.json")))
    poster.fill(ink)
    for drop in shape["drops"]:
        c.drawPath(poster.smooth(drop), fill=1, stroke=0)

    width = poster.cross(M, M + 6, 400, ink, back)
    left = M + width + 52
    poster.text((left, M - 34), "Freeward", 188, 800, ink)
    poster.text((left, M + 164), "VPN", 188, 800, ink)

    # Two lines, each sized to run the full width of the page, centred in the
    # gap between the shape and the card.
    hook, tagline = WORDS["hook"], WORDS["tagline"]
    size = min(int((PW - 2 * M) * 100 / measure.textlength(line, font=font(100, 800))) for line in hook)
    big, small = font(size, 800), font(96, 600)
    step, gap = round(size * 1.04), 70
    boxes = [measure.textbbox((0, i * step), line, font=big) for i, line in enumerate(hook)]
    tag_top = boxes[-1][3] + gap
    tag_box = measure.textbbox((0, tag_top), tagline, font=small)
    zone = (1000, 2050)
    shift = zone[0] + (zone[1] - zone[0] - (tag_box[3] - boxes[0][1])) // 2 - boxes[0][1]
    for i, line in enumerate(hook):
        poster.text((M - measure.textbbox((0, 0), line, font=big)[0], i * step + shift), line, size, 800, ink)
    poster.text((M - measure.textbbox((0, 0), tagline, font=small)[0], tag_top + shift), tagline, 96, 600, quiet)

    poster.rounded(CARD, 90, card_fill)
    x = QR[0] + QR[2] + 90
    poster.text((x - 6, 2098), WORDS["price"], 330, 800, INK)
    poster.text((x, 2466), WORDS["per"], 104, 700, INK)
    poster.text((x, 2592), WORDS["coffee"], 54, 500, GREY)
    y = 2690
    for i, line in enumerate(WORDS["facts"]):
        poster.text((x, y), line, 60, 700 if i == 0 else 500, INK)
        y += 76
    poster.text((x, 3020), WORDS["aim"], 70, 700, INK)
    poster.text((x, 3110), WORDS["aim_note"], 46, 500, GREY)
    qr(poster, json.load(open(os.path.join(HERE, "poster_qr.json"))), card_fill)
    c.showPage()
    c.save()


draw(f"{BRAND}/poster-a4-black.pdf", INK, PAPER, PAPER, (150, 150, 158))
draw(f"{BRAND}/poster-a4-white.pdf", PAPER, INK, (244, 244, 246), (112, 112, 120))
print("pdf done")
