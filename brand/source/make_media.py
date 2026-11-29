"""Draws every picture the bot sends, at the size Telegram keeps sharp.

Run from anywhere: python brand/source/make_media.py
Design numbers below are in the old 1x units; K doubles them to the final
size, and SS draws three times larger again before scaling down.
"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import art  # noqa: E402
from art import Image, ImageDraw, INK, PAPER, GREY, W, H, BOT, font, spaced, down, place_cross, cross_mask  # noqa: E402

K = 2          # final pixels per design unit
art.SS = SS = 3 * K

BANNER = (1280, 450)   # design units; the file is 2560 x 900
CARD = 1080            # design units; the file is 2160 x 2160


def banner(title, chip=None):
    w, h = BANNER
    img = Image.new("RGB", (w * SS, h * SS), PAPER)
    d = ImageDraw.Draw(img)
    place_cross(img, 96 * SS, 45 * SS, 360 * SS, INK)
    x = 462 * SS
    size = 92 * SS
    while d.textlength(title, font=font(size, 700)) > 760 * SS:
        size -= 2 * SS
    top = 150 * SS
    d.text((x, top - 52 * SS), "Freeward VPN", font=font(32 * SS, 600), fill=INK)
    d.text((x - 3 * SS, top - size * 0.14), title, font=font(size, 700), fill=INK)
    return img, d, x, top, size


SCREENS = {
    "main": ("Главное меню", "Main menu", None, None),
    "duration": ("Срок", "Duration", "Шаг 1 из 3", "Step 1 of 3"),
    "devices": ("Устройства", "Devices", None, None),
    "servers": ("Серверы", "Servers", "Шаг 3 из 3", "Step 3 of 3"),
    "checkout": ("Оплата", "Payment", None, None),
    "subscription": ("Подписка", "Subscription", None, None),
    "connect": ("Подключение", "Connect", "3 простых шага", "3 easy steps"),
    "invite": ("Друзья", "Friends", "Зовите друзей", "Invite friends"),
    "help": ("Помощь", "Help", "Отвечают люди", "Real people reply"),
    "status": ("Статус", "Status", None, None),
    "about": ("О сервисе", "About", None, None),
}
MOTTO = {"ru": "ПРИВАТНОСТЬ · СТАБИЛЬНОСТЬ · ЧЕСТНОСТЬ", "en": "PRIVACY · STABILITY · INTEGRITY"}

for name, (ru, en, chip_ru, chip_en) in SCREENS.items():
    for lang, title, chip in (("ru", ru, chip_ru), ("en", en, chip_en)):
        img, d, x, top, size = banner(title)
        spaced(d, (x, top + size + 16 * SS), MOTTO[lang], font(17 * SS, 500), GREY, 1.6 * SS)
        if chip:
            f = font(20 * SS, 600)
            tw = d.textlength(chip, font=f)
            py = top + size + 56 * SS
            d.rounded_rectangle([x, py, x + tw + 40 * SS, py + 46 * SS], 23 * SS, fill=INK)
            d.text((x + 20 * SS, py + 9 * SS), chip, font=f, fill=PAPER)
        down(img, (BANNER[0] * K, BANNER[1] * K)).save(f"{BOT}/{lang}/{name}.png", optimize=True)


def card(top_text, hint, line):
    side = CARD
    img = Image.new("RGB", (side * SS, side * SS), PAPER)
    d = ImageDraw.Draw(img)
    logo_h = 104 * SS
    width = round(W * logo_h / H)
    f = font(78 * SS, 700)
    tw = d.textlength(top_text, font=f)
    left = (side * SS - (width + 26 * SS + tw)) / 2
    place_cross(img, int(left), 58 * SS, logo_h, INK)
    box = d.textbbox((0, 0), top_text, font=f)
    d.text((left + width + 26 * SS, (58 * SS + logo_h / 2) - (box[1] + box[3]) / 2), top_text, font=f, fill=INK)
    f = font(44 * SS, 600)
    d.text(((side * SS - d.textlength(hint, font=f)) / 2, 884 * SS), hint, font=f, fill=INK)
    f = font(24 * SS, 500)
    total = sum(d.textlength(ch, font=f) + 3 * SS for ch in line)
    spaced(d, ((side * SS - total) / 2, 962 * SS), line, f, GREY, 3 * SS)
    return down(img, (side * K, side * K))


for lang, hint in (("ru", "Наведите камеру телефона"), ("en", "Point your phone camera")):
    card("Freeward VPN", hint, MOTTO[lang]).save(f"{BOT}/{lang}/qr-card.png", optimize=True)
for lang, top_text, hint, line in (("ru", "Вам подарок", "Наведите камеру телефона", "ПОДПИСКА НА FREEWARD VPN"),
                                   ("en", "A gift for you", "Point your phone camera", "A FREEWARD VPN SUBSCRIPTION")):
    card(top_text, hint, line).save(f"{BOT}/{lang}/gift-card.png", optimize=True)

# The logo in the clearing of each code, drawn eight times larger then scaled.
for name, logo_h in (("qr-logo.png", 124 * K), ("qr-logo-a4.png", 220)):
    mask = down(cross_mask(logo_h * 8), (round(W * logo_h / H), logo_h))
    logo = Image.new("RGBA", mask.size, INK + (0,))
    logo.putalpha(mask)
    logo.save(f"{BOT}/{name}", optimize=True)
print("media done")
