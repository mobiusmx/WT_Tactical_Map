"""Read-only extractor for War Thunder localized map names and minimap dhashes."""

from __future__ import annotations

import csv
import io
import struct
import sys
import zlib
from pathlib import Path
from typing import Any

import numpy as np
import ooz
import zstandard
from PIL import Image

_MISSILE_SIM_DIR = Path(__file__).resolve().parent.parent / "missile_sim"
if str(_MISSILE_SIM_DIR) not in sys.path:
    sys.path.insert(0, str(_MISSILE_SIM_DIR))

from vromfs_loader import ReadOnlyVromfsArchive  # noqa: E402


def _clean_text(s: str) -> str:
    return s.replace("\u200b", "").replace("\ufeff", "").strip()


def load_location_names(wt_dir: Path) -> dict[str, tuple[str, str]]:
    """Return {level_id_lower: (name_zh, name_en)} from lang.vromfs.bin (read-only)."""
    lang_path = wt_dir / "lang.vromfs.bin"
    if not lang_path.is_file():
        return {}

    arch = ReadOnlyVromfsArchive(lang_path)
    out: dict[str, tuple[str, str]] = {}

    def _parse_csv(rel_name: str, prefix: str) -> None:
        blob = arch.get_bytes(rel_name)
        if not blob:
            return
        text = blob.decode("utf-8", errors="replace")
        reader = csv.reader(io.StringIO(text), delimiter=";", quotechar='"')
        header = next(reader, None)
        if not header:
            return
        try:
            idx_id = header.index("<ID|readonly|noverify>")
            idx_en = header.index("<English>")
            idx_zh = header.index("<Chinese>")
        except ValueError:
            return

        for row in reader:
            if len(row) <= max(idx_id, idx_en, idx_zh):
                continue
            rid = row[idx_id].strip()
            if not rid.startswith(prefix):
                continue
            key = rid[len(prefix) :].lower()
            en = _clean_text(row[idx_en])
            zh = _clean_text(row[idx_zh])
            if key not in out or (not out[key][0] and zh):
                out[key] = (zh or en or key, en or zh or key)

    _parse_csv("lang/missions_locations.csv", "location/")
    _parse_csv("lang/missions_chapters.csv", "chapters/")
    return out


def compute_dhash(img: Image.Image) -> str:
    """Compute 64-bit difference hash (16-char lowercase hex)."""
    gray = img.convert("L").resize((9, 8), Image.Resampling.LANCZOS)
    arr = np.asarray(gray, dtype=np.int16)
    bits = (arr[:, 1:] > arr[:, :-1]).flatten()
    val = 0
    for b in bits:
        val = (val << 1) | int(b)
    return f"{val:016x}"


def _dds_header_dxt(w: int, h: int, fourcc: bytes, linear_size: int) -> bytes:
    hdr = bytearray(128)
    hdr[0:4] = b"DDS "
    struct.pack_into("<7I", hdr, 4, 124, 0x81007, h, w, linear_size, 0, 1)
    struct.pack_into("<II4s5I", hdr, 76, 32, 0x4, fourcc, 0, 0, 0, 0, 0)
    struct.pack_into("<I", hdr, 108, 0x1000)
    return bytes(hdr)


def _decode_dxp_dhashes(dxp_path: Path) -> dict[str, str]:
    """Decode all non-thumbnail DDSx textures in a DxP2 v2 archive to 64-bit dhashes."""
    if not dxp_path.is_file():
        return {}
    data = dxp_path.read_bytes()
    if data[:4] != b"DxP2":
        return {}

    _magic, _ver, tex_cnt, _hdr_sz = struct.unpack_from("<4sIII", data, 0)
    p_names, _, _, _, p_hdrs, _, _, _, p_offs, _, _, _ = struct.unpack_from("<12I", data, 0x10)
    base = 0x10

    hashes: dict[str, str] = {}
    for i in range(tex_cnt):
        nptr = struct.unpack_from("<Q", data, base + p_names + i * 8)[0]
        nend = data.index(b"\x00", base + nptr)
        name = data[base + nptr : nend].decode("ascii", errors="replace")
        key = name.split("*")[0].lower()
        if "thumb" in key:
            continue

        ddsx = data[base + p_hdrs + i * 32 : base + p_hdrs + (i + 1) * 32]
        _tag, d3dfmt, _flags, w, h, _lv, _hq, _dp, _m1, _m2, mem_sz, pack_sz = struct.unpack_from(
            "<4s4sIHHBBHHHII", ddsx, 0
        )
        if d3dfmt not in (b"DXT1", b"DXT5"):
            continue
        rec = struct.unpack_from("<6I", data, base + p_offs + i * 24)
        blob = data[rec[3] : rec[3] + rec[4]]

        dec: bytes | None = None
        if pack_sz == 0 or len(blob) == mem_sz:
            dec = blob
        elif blob[:1] == b"\x8c":
            nz = len(blob) - len(blob.rstrip(b"\x00"))
            for trim in range(min(nz + 1, 17)):
                try:
                    dec = ooz.decompress(blob[:-trim] if trim else blob, mem_sz)
                    break
                except Exception:
                    continue
        elif blob[:4] == b"\x28\xb5\x2f\xfd":
            dec = zstandard.ZstdDecompressor().decompress(blob, max_output_size=mem_sz + 4096)
        else:
            try:
                dec = zlib.decompress(blob)
            except Exception:
                dec = None

        if not dec:
            continue

        blk_bytes = 8 if d3dfmt == b"DXT1" else 16
        mip0_sz = max(1, (w // 4)) * max(1, (h // 4)) * blk_bytes
        if len(dec) < mip0_sz:
            continue
        try:
            dds = _dds_header_dxt(w, h, d3dfmt, mip0_sz) + dec[:mip0_sz]
            img = Image.open(io.BytesIO(dds))
            hashes[key] = compute_dhash(img)
        except Exception:
            continue

    return hashes


def load_minimap_dhashes(wt_dir: Path, blk_catalog: dict[str, dict[str, Any]]) -> dict[str, dict[str, str | None]]:
    """Build {level_id: {minimap_dhash, tank_minimap_dhash, air_minimap_dhash}}."""
    tex_hashes: dict[str, str] = {}
    for rel in (
        r"content\base\res\locations_maps.dxp.bin",
        r"content\pkg_infantry\res\pkg_infantry_level_maps.dxp.bin",
    ):
        tex_hashes.update(_decode_dxp_dhashes(wt_dir / rel))

    out: dict[str, dict[str, str | None]] = {}
    for level_id, entry in blk_catalog.items():
        tank_key = (entry.get("customLevelTankMap") or f"{level_id}_tankmap").rstrip("*").lower()
        air_key = (entry.get("customLevelMap") or f"{level_id}_map").rstrip("*").lower()

        tank_dh = tex_hashes.get(tank_key) or tex_hashes.get(f"{level_id}_tankmap")
        air_dh = tex_hashes.get(air_key) or tex_hashes.get(f"{level_id}_map")
        primary_dh = tank_dh or air_dh
        out[level_id] = {
            "minimap_dhash": primary_dh,
            "tank_minimap_dhash": tank_dh,
            "air_minimap_dhash": air_dh,
        }
    return out
