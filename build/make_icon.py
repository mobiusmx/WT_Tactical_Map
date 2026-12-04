"""Generate build/app.ico for WT Tactical Map (v2.1).

Tactical HUD reticle on a dark map tile: readable from 16px up, no text.
Run: python build/make_icon.py
"""
import os
from PIL import Image, ImageDraw, ImageFilter

S = 1024
OUT_DIR = os.path.dirname(os.path.abspath(__file__))
os.makedirs(OUT_DIR, exist_ok=True)

# ---- background: vertical gradient on a rounded square -------------------
img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
grad = Image.new("RGBA", (S, S))
gd = ImageDraw.Draw(grad)
top = (26, 38, 52)
bottom = (12, 18, 26)
for y in range(S):
    t = y / (S - 1)
    c = tuple(int(top[i] + (bottom[i] - top[i]) * t) for i in range(3))
    gd.line([(0, y), (S, y)], fill=c + (255,))

mask = Image.new("L", (S, S), 0)
ImageDraw.Draw(mask).rounded_rectangle([0, 0, S - 1, S - 1], radius=int(S * 0.21), fill=255)
img.paste(grad, (0, 0), mask)

d = ImageDraw.Draw(img, "RGBA")

# ---- map grid ------------------------------------------------------------
step = S // 8
grid = (79, 209, 224, 34)
for i in range(1, 8):
    d.line([(i * step, 0), (i * step, S)], fill=grid, width=max(1, S // 380))
    d.line([(0, i * step), (S, i * step)], fill=grid, width=max(1, S // 380))

# soft vignette so the reticle pops
vg = Image.new("RGBA", (S, S), (0, 0, 0, 0))
ImageDraw.Draw(vg).rounded_rectangle(
    [int(S * 0.04), int(S * 0.04), int(S * 0.96), int(S * 0.96)],
    radius=int(S * 0.18), outline=(0, 0, 0, 120), width=int(S * 0.03),
)
vg = vg.filter(ImageFilter.GaussianBlur(S // 40))
img = Image.alpha_composite(img, vg)
d = ImageDraw.Draw(img, "RGBA")

# ---- reticle -------------------------------------------------------------
cx = cy = S / 2
orange = (255, 138, 61, 255)
cyan = (79, 209, 224, 235)

# outer thin ring
r_ring = int(S * 0.34)
w_ring = max(2, S // 110)
d.ellipse([cx - r_ring, cy - r_ring, cx + r_ring, cy + r_ring], outline=(79, 209, 224, 110), width=w_ring)

# four corner brackets
r_out = int(S * 0.30)
arm = int(S * 0.13)
w = int(S * 0.045)
gap = int(S * 0.02)
for sx, sy in ((-1, -1), (1, -1), (-1, 1), (1, 1)):
    x0, y0 = cx + sx * r_out, cy + sy * r_out
    # horizontal arm pointing inward
    d.line([(x0, y0), (x0 - sx * arm, y0)], fill=orange, width=w)
    # vertical arm pointing inward
    d.line([(x0, y0), (x0, y0 - sy * arm)], fill=orange, width=w)

# crosshair ticks (cross gap in the middle keeps it readable at 16px)
tick = int(S * 0.10)
w_tick = max(3, S // 90)
d.line([(cx, cy - r_ring - gap), (cx, cy - r_ring - gap - tick)], fill=cyan, width=w_tick)
d.line([(cx, cy + r_ring + gap), (cx, cy + r_ring + gap + tick)], fill=cyan, width=w_tick)
d.line([(cx - r_ring - gap, cy), (cx - r_ring - gap - tick, cy)], fill=cyan, width=w_tick)
d.line([(cx + r_ring + gap, cy), (cx + r_ring + gap + tick, cy)], fill=cyan, width=w_tick)

# center marker: small orange diamond + dot
dm = int(S * 0.045)
d.polygon([(cx, cy - dm), (cx + dm, cy), (cx, cy + dm), (cx - dm, cy)], fill=orange)
d.ellipse([cx - dm * 0.42, cy - dm * 0.42, cx + dm * 0.42, cy + dm * 0.42], fill=(255, 240, 230, 255))

ico_path = os.path.join(OUT_DIR, "app.ico")
sizes = [(256, 256), (128, 128), (64, 64), (48, 48), (32, 32), (24, 24), (16, 16)]
img.save(ico_path, format="ICO", sizes=sizes)
img.resize((256, 256), Image.LANCZOS).save(os.path.join(OUT_DIR, "icon_preview_256.png"))
print("wrote", ico_path, os.path.getsize(ico_path), "bytes")
