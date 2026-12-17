"""Builds the GitHub social preview, brand/social-preview.png (1280×640), from the gold horizontal logo, the home screenshot
(docs/img/home.png, demo data) and the fonts the app ships.  Usage: python3 brand/social.py [out.png]

Needs Pillow and ImageMagick (librsvg) and frontend/node_modules (npm ci) for Oxanium and Inter. Everything that matters stays
inside a 40 px margin: GitHub and link previews crop the edges. Only the screenshot runs to the edge, and it is decoration.
"""
import io, pathlib, subprocess, sys
from PIL import Image, ImageChops, ImageDraw, ImageFont

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parent
sys.path.insert(0, str(HERE))
from generate import BLACK, GOLD, IVORY  # noqa: E402

W, H, MARGIN = 1280, 640, 40
FONTS = ROOT / "frontend/node_modules/@fontsource-variable"
MUTED = "#B9A77A"   # gold toned down towards ivory for the small line: still the luxury palette, nothing bright


def font(name, size, weight):
    f = ImageFont.truetype(str(FONTS / f"{name}/files/{name}-latin-wght-normal.woff2"), size)
    f.set_variation_by_axes([weight])
    return f


def logo(width):
    svg = HERE / "tonatiuh-horizontal-gold.svg"
    png = subprocess.run(["magick", "-background", "none", "-density", "144", f"RSVG:{svg}", "png32:-"], check=True, capture_output=True).stdout
    im = Image.open(io.BytesIO(png)).convert("RGBA")
    return im.resize((width, round(im.height * width / im.width)), Image.LANCZOS)


def screenshot():
    """The two floors of the demo plan, fading into the black on the left, top and bottom."""
    shot = Image.open(ROOT / "docs/img/home.png").convert("RGB").crop((300, 80, 1090, 880))
    shot = shot.resize((round(shot.width * H / shot.height), H), Image.LANCZOS)
    # left: a long, steep fade, so the text keeps a calm black behind it and the cut sensor label is gone; top and bottom: short ones, no hard edge where the crop is
    across = Image.linear_gradient("L").rotate(90).resize((300, H))
    down = Image.linear_gradient("L").resize((shot.width, 90))
    side, ends = Image.new("L", shot.size, 255), Image.new("L", shot.size, 255)
    side.paste(across.point(lambda v: round(255 * (v / 255) ** 2.4)), (0, 0))
    ends.paste(down.point(lambda v: round(255 * (v / 255) ** 1.4)), (0, 0))
    ends.paste(down.transpose(Image.FLIP_TOP_BOTTOM).point(lambda v: round(255 * (v / 255) ** 1.4)), (0, H - 90))
    return shot, ImageChops.multiply(side, ends)


def build():
    img = Image.new("RGB", (W, H), BLACK)
    shot, fade = screenshot()
    # the floor labels (source x ≥ 930) fall past the right edge: a word cut in half reads as a mistake
    img.paste(shot, (W - round((930 - 300) * H / 800), 0), fade)
    # left column: logo, the line, a short gold rule and the small line
    x = MARGIN + 32
    mark = logo(540)
    img.paste(mark, (x - 6, 118), mark)
    d = ImageDraw.Draw(img)
    big = font("oxanium", 47, 400)
    for n, line in enumerate(("A network dashboard", "for your home and homelab")):
        d.text((x, 304 + n * 58), line, font=big, fill=IVORY)
    d.line([(x, 452), (x + 56, 452)], fill=GOLD, width=2)
    d.text((x, 474), "Self-hosted · Signed one-command install · Apache-2.0", font=font("inter", 21, 450), fill=MUTED)
    return img


if __name__ == "__main__":
    out = pathlib.Path(sys.argv[1]) if len(sys.argv) > 1 else HERE / "social-preview.png"
    build().save(out, optimize=True)   # Pillow writes no tIME or text chunks: only the image
