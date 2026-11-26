#!/usr/bin/env python
"""Render the PWA icons.

Deterministic, dependency-light (Pillow is in the Pixi env): one deep-green
rounded square, white serif monogram, and a maskable variant with the safe-zone
padding Android requires. Run through `pixi run web:icons`.
"""
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "web" / "icons"
GREEN = (31, 95, 77, 255)
WHITE = (255, 255, 255, 255)
SERIF = "/usr/share/fonts/truetype/dejavu/DejaVuSerif-Bold.ttf"


def rounded(size: int, radius_ratio: float, pad_ratio: float) -> Image.Image:
    image = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    draw = ImageDraw.Draw(image)
    pad = int(size * pad_ratio)
    draw.rounded_rectangle(
        (pad, pad, size - pad, size - pad),
        radius=int((size - 2 * pad) * radius_ratio),
        fill=GREEN,
    )
    return image


def monogram(image: Image.Image, scale: float) -> Image.Image:
    size = image.size[0]
    draw = ImageDraw.Draw(image)
    font = ImageFont.truetype(SERIF, int(size * scale))
    text = "PL"
    box = draw.textbbox((0, 0), text, font=font)
    x = (size - (box[2] - box[0])) / 2 - box[0]
    y = (size - (box[3] - box[1])) / 2 - box[1]
    draw.text((x, y), text, font=font, fill=WHITE)
    return image


def save(image: Image.Image, name: str) -> None:
    OUT.mkdir(parents=True, exist_ok=True)
    image.save(OUT / name, optimize=True)
    print(f"{name}: {image.size[0]}x{image.size[1]} {(OUT / name).stat().st_size} bytes")


def main() -> None:
    for size in (192, 512):
        icon = monogram(rounded(size, 0.22, 0.035), 0.46)
        save(icon, f"icon-{size}.png")
    # Maskable: full-bleed square, monogram inside the 80% safe zone.
    maskable = monogram(rounded(512, 0.5, 0.0), 0.36)
    save(maskable, "maskable-512.png")
    apple = monogram(rounded(180, 0.0, 0.0), 0.46)
    save(apple, "apple-touch-icon.png")


if __name__ == "__main__":
    main()
