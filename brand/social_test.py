"""Test of social.py: the GitHub social preview is 1280×640, under 1 MB, carries no metadata and rebuilds the same.
Usage: python3 -I brand/social_test.py  (the rebuild needs frontend/node_modules for the fonts: without it, the committed image is
checked and the rebuild comparison is skipped, and it says so; all.sh installs them before release.sh runs this)"""
import os, pathlib, struct, subprocess, sys, tempfile
from PIL import Image, ImageChops

HERE = pathlib.Path(__file__).resolve().parent
COMMITTED = HERE / "social-preview.png"
failed = 0


def check(cond, text):
    global failed
    print(("  ✓ " if cond else "  ✗ ") + text); failed += 0 if cond else 1


def chunks(data):
    i, out = 8, []
    while i < len(data):
        n, kind = struct.unpack(">I4s", data[i:i + 8]); out.append(kind.decode()); i += 12 + n
    return out


FONTS = HERE.parent / "frontend/node_modules/@fontsource-variable"
with tempfile.TemporaryDirectory() as d:
    out = pathlib.Path(d) / "social-preview.png"
    rebuild = FONTS.is_dir()
    if rebuild:
        subprocess.run([sys.executable, "-I", str(HERE / "social.py"), str(out)], check=True)
    else:
        print("  - no frontend/node_modules (npm ci in frontend): the committed image is checked, the rebuild comparison skipped")
        out = COMMITTED
    check(out.exists(), f"{out.name} is there")
    data = out.read_bytes()
    img = Image.open(out)
    check(img.size == (1280, 640), f"1280×640 ({img.size})")
    check(len(data) < 1_000_000, f"under 1 MB ({len(data)} bytes)")
    # the guardian's rule for screenshots: only the image's own chunks
    check(set(chunks(data)) <= {"IHDR", "PLTE", "tRNS", "IDAT", "IEND", "gAMA", "cHRM", "sRGB", "pHYs"}, f"no metadata ({chunks(data)})")
    check(COMMITTED.exists(), "brand/social-preview.png is committed")
    if rebuild and COMMITTED.exists():
        same = data == COMMITTED.read_bytes()
        # another FreeType or librsvg may move an edge by a step: near-identical is enough
        diff = ImageChops.difference(img.convert("RGB"), Image.open(COMMITTED).convert("RGB"))
        worst = max(hi for _, hi in diff.getextrema())
        check(same or worst <= 8, f"rebuilds the committed image ({'byte-identical' if same else f'max difference {worst}'})")
sys.exit(1 if failed else 0)
