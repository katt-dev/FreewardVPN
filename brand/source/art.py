"""All Freeward graphics, drawn from vector shapes and supersampled.

Flat colours only: Telegram recompresses photos to JPEG, and gradients, shadows
and faint lines are exactly what turns into blocks and halos. Telegram keeps a
photo up to 2560 px on its long side, so every picture the bot sends is made
that large (see make_media.py).

Shapes are drawn SS times larger than the design numbers, then scaled down,
which gives every edge smooth anti-aliasing.
"""
import json
import math
import os
from PIL import Image, ImageDraw, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))

ROOT = os.path.dirname(os.path.dirname(HERE))
BOT = ROOT + "/internal/bot/media"
BRAND = ROOT + "/brand"

INK = (14, 14, 16)
PAPER = (255, 255, 255)
GREY = (118, 118, 124)
SS = 4
L = json.load(open(os.path.join(HERE, "logo.json")))

# Symmetric, tidy numbers fitted to the designer's logo (98.8% overlap).
W, H = 800.0, 1022.0
STEM = (L["sr"] - L["sl"]) / 2
SL, SR = W / 2 - STEM, W / 2 + STEM
AT, AB = float(L["at"]), float(L["ab"])
SLIT = (L["slit_r"] - L["slit_l"]) / 2
R_END, R_ARM, R_IN = float(L["r_end"]), float(L["r_arm"]), float(L["r_in"])


def arc(cx, cy, r, a0, a1, n=360):
    return [(cx + r * math.cos(math.radians(a0 + (a1 - a0) * i / n)),
             cy + r * math.sin(math.radians(a0 + (a1 - a0) * i / n))) for i in range(n + 1)]


def outline():
    p = []
    p += arc(SL + R_END, R_END, R_END, 180, 270)
    p += arc(SR - R_END, R_END, R_END, 270, 360)
    p += arc(SR + R_IN, AT - R_IN, R_IN, 180, 90)
    p += arc(W - R_ARM, AT + R_ARM, R_ARM, 270, 360)
    p += arc(W - R_ARM, AB - R_ARM, R_ARM, 0, 90)
    p += arc(SR + R_IN, AB + R_IN, R_IN, 270, 180)
    p += arc(SR - R_END, H - R_END, R_END, 0, 90)
    p += arc(SL + R_END, H - R_END, R_END, 90, 180)
    p += arc(SL - R_IN, AB + R_IN, R_IN, 360, 270)
    p += arc(R_ARM, AB - R_ARM, R_ARM, 90, 180)
    p += arc(R_ARM, AT + R_ARM, R_ARM, 180, 270)
    p += arc(SL - R_IN, AT - R_IN, R_IN, 90, 0)
    return p


OUTLINE = outline()


def cross_mask(height):
    """The cross at this pixel height, one bit crisp: the caller downsamples."""
    scale = height / H
    width = round(W * scale)
    mask = Image.new("L", (width, height), 0)
    d = ImageDraw.Draw(mask)
    d.polygon([(x * scale, y * scale) for x, y in OUTLINE], fill=255)
    centre = width / 2
    d.rectangle([centre - SLIT * scale, 0, centre + SLIT * scale, height], fill=0)
    return mask


def place_cross(img, x, y, height, color):
    mask = cross_mask(height)
    img.paste(color, (x, y), mask)
    return mask.width


def font(size, weight=600):
    f = ImageFont.truetype(os.path.join(HERE, "fonts", "Inter.ttf"), size)
    f.set_variation_by_axes([min(32, max(14, size)), weight])
    return f


def spaced(d, xy, text, f, fill, tracking):
    x, y = xy
    for ch in text:
        d.text((x, y), ch, font=f, fill=fill)
        x += d.textlength(ch, font=f) + tracking


def down(img, size):
    return img.resize(size, Image.LANCZOS, reducing_gap=None)


