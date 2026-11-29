"""Draws the Freeward support-account avatar (and a light variant).

Square, flat colours, supersampled then scaled down, PNG - the same rules as
every other Freeward picture (see art.py). Telegram crops an
avatar to a circle, so the mark sits centred with room around it.

Run from anywhere: python brand/source/make_avatar.py
Writes brand/support-avatar.png (dark) and brand/support-avatar-light.png.
"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import art  # noqa: E402
from art import Image, INK, PAPER, W, H, BRAND, down, place_cross  # noqa: E402

K = 2                 # final pixels per design unit
art.SS = SS = 3 * K
SIDE = 512            # design units -> 1024 px final
MARK_H = 300          # mark height in design units; fits inside the circle crop


def avatar(path, bg, fg):
    img = Image.new("RGB", (SIDE * SS, SIDE * SS), bg)
    width = round(W * MARK_H / H)
    x = round((SIDE - width) / 2) * SS
    y = round((SIDE - MARK_H) / 2) * SS
    place_cross(img, x, y, MARK_H * SS, fg)
    down(img, (SIDE * K, SIDE * K)).save(path, optimize=True)
    print("wrote", path)


avatar(f"{BRAND}/support-avatar.png", INK, PAPER)
avatar(f"{BRAND}/support-avatar-light.png", PAPER, INK)
