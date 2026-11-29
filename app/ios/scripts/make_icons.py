"""Draws the app icons (iPhone and Windows): the black Freeward cross on white.

Drawn from the logo's shapes (brand/source/art.py), SS times larger, then
scaled down, so every size has smooth edges. iOS rounds the corners itself
and wants no transparency. Run: python app/ios/scripts/make_icons.py
"""
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(os.path.dirname(HERE)))
sys.path.insert(0, os.path.join(ROOT, "brand", "source"))
from art import INK, PAPER, SS, cross_mask, down  # noqa: E402
from PIL import Image  # noqa: E402

SET = os.path.join(ROOT, "app", "ios", "Runner", "Assets.xcassets", "AppIcon.appiconset")
LOGO_SHARE = 0.56  # the cross's height as a share of the icon


def icon(px):
    big = px * SS
    img = Image.new("RGB", (big, big), PAPER)
    mask = cross_mask(round(big * LOGO_SHARE))
    img.paste(INK, ((big - mask.width) // 2, (big - mask.height) // 2), mask)
    return down(img, (px, px))


def main():
    contents = json.load(open(os.path.join(SET, "Contents.json")))
    for entry in contents["images"]:
        name = entry.get("filename")
        if not name:
            continue
        points = float(entry["size"].split("x")[0])
        scale = int(entry["scale"].rstrip("x"))
        px = round(points * scale)
        icon(px).save(os.path.join(SET, name), "PNG", optimize=True)
        print(name, px)
    # Windows keeps every size in one .ico file.
    sizes = [16, 24, 32, 48, 64, 128, 256]
    images = [icon(px) for px in sizes]
    ico = os.path.join(ROOT, "app", "windows", "runner", "resources", "app_icon.ico")
    images[-1].save(ico, sizes=[(px, px) for px in sizes], append_images=images[:-1])
    print("app_icon.ico")


if __name__ == "__main__":
    main()
