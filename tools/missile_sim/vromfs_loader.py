"""Read-only War Thunder installation locator and VROMFS/BLK unpacker."""

from __future__ import annotations

import json
import os
import re
import struct
import winreg
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path
from typing import Any

import wt_blk_pybindings as wb
import zstandard as zstd

# Obfuscation XOR keys for modern VRFx Zstd-compressed streams.
_HEAD_KEYS = (0xAA55AA55, 0xF00FF00F, 0xAA55AA55, 0x12481248)
_TAIL_KEY_CANDIDATES = (
    (0x12481248, 0xAA55AA55, 0xF00FF00F, 0xAA55AA55),
    (0xF00FF00F, 0xAA55AA55, 0xF00FF00F, 0xAA55AA55),
    (0xAA55AA55, 0xF00FF00F, 0xAA55AA55, 0xF00FF00F),
)


def _is_valid_wt_dir(p: Path) -> bool:
    return p.is_dir() and (p / "aces.vromfs.bin").is_file()


def _steam_library_dirs() -> list[Path]:
    dirs: list[Path] = []
    steam_roots = [
        Path(r"C:\Program Files (x86)\Steam"),
        Path(r"C:\Program Files\Steam"),
        Path(r"D:\steam"),
        Path(r"D:\Steam"),
        Path(r"E:\Steam"),
    ]
    try:
        with winreg.OpenKey(winreg.HKEY_CURRENT_USER, r"Software\Valve\Steam") as k:
            val, _ = winreg.QueryValueEx(k, "SteamPath")
            if val:
                steam_roots.insert(0, Path(val))
    except OSError:
        pass

    seen: set[Path] = set()
    for root in steam_roots:
        if not root.is_dir():
            continue
        vdf = root / "steamapps" / "libraryfolders.vdf"
        if root not in seen:
            seen.add(root)
            dirs.append(root / "steamapps" / "common" / "War Thunder")
        if vdf.is_file():
            try:
                text = vdf.read_text(encoding="utf-8", errors="ignore")
                for m in re.finditer(r'"path"\s+"([^"]+)"', text):
                    lib = Path(m.group(1).replace("\\\\", "\\"))
                    cand = lib / "steamapps" / "common" / "War Thunder"
                    if cand not in seen:
                        seen.add(cand)
                        dirs.append(cand)
            except OSError:
                pass
    return dirs


def _registry_wt_dirs() -> list[Path]:
    candidates: list[Path] = []
    reg_paths = [
        (winreg.HKEY_CURRENT_USER, r"Software\Gaijin\WarThunder"),
        (winreg.HKEY_LOCAL_MACHINE, r"SOFTWARE\Gaijin\WarThunder"),
        (winreg.HKEY_LOCAL_MACHINE, r"SOFTWARE\WOW6432Node\Gaijin\WarThunder"),
    ]
    for hive, subkey in reg_paths:
        try:
            with winreg.OpenKey(hive, subkey) as k:
                for val_name in ("InstallLocation", "Path", "InstallPath"):
                    try:
                        val, _ = winreg.QueryValueEx(k, val_name)
                        if val:
                            candidates.append(Path(val))
                    except OSError:
                        pass
        except OSError:
            pass
    return candidates


def locate_wt_dir(cli_wt_dir: str | None = None) -> Path:
    """Locate War Thunder directory without modifying anything inside it."""
    if cli_wt_dir:
        p = Path(cli_wt_dir)
        if _is_valid_wt_dir(p):
            return p
        raise FileNotFoundError(f"指定的战争雷霆目录无效或缺少 aces.vromfs.bin: {p}")

    env_dir = os.environ.get("WT_DIR", "").strip()
    if env_dir:
        p = Path(env_dir)
        if _is_valid_wt_dir(p):
            return p

    candidates: list[Path] = [
        Path(r"D:\steam\steamapps\common\War Thunder"),
        Path(r"C:\Program Files (x86)\Steam\steamapps\common\War Thunder"),
        Path(r"D:\SteamLibrary\steamapps\common\War Thunder"),
        Path(r"E:\SteamLibrary\steamapps\common\War Thunder"),
        Path(r"C:\WarThunder"),
        Path(r"D:\WarThunder"),
        Path(r"D:\Games\War Thunder"),
    ]
    candidates.extend(_steam_library_dirs())
    candidates.extend(_registry_wt_dirs())

    for cand in candidates:
        if _is_valid_wt_dir(cand):
            return cand

    raise FileNotFoundError(
        "未能自动定位到《战争雷霆》安装目录，请使用 --wt-dir 参数手动指定。"
    )


def _deobfuscate_and_decompress_vrfx(data: bytes, magic: bytes) -> bytes:
    orig_size, packed_flags = struct.unpack_from("<II", data, 8)
    off = 16
    if magic == b"VRFx":
        ext_size = struct.unpack_from("<I", data, 16)[0]
        off = 16 + ext_size

    packed_size = packed_flags & 0x03FFFFFF
    flags = packed_flags >> 26

    # Uncompressed raw payload case
    if flags == 0 or packed_size == 0:
        return data[off : off + orig_size]

    payload = bytearray(data[off : off + packed_size])
    if len(payload) >= 16:
        for i, key in enumerate(_HEAD_KEYS):
            w = struct.unpack_from("<I", payload, i * 4)[0] ^ key
            struct.pack_into("<I", payload, i * 4, w)

    if len(payload) < 32:
        return zstd.ZstdDecompressor().decompress(
            bytes(payload), max_output_size=orig_size + 4096
        )

    tail_off = (len(payload) // 4 - 4) * 4
    last_err: Exception | None = None
    for tail_keys in _TAIL_KEY_CANDIDATES:
        buf = bytearray(payload)
        for i, key in enumerate(tail_keys):
            w = struct.unpack_from("<I", buf, tail_off + i * 4)[0] ^ key
            struct.pack_into("<I", buf, tail_off + i * 4, w)
        try:
            return zstd.ZstdDecompressor().decompress(
                bytes(buf), max_output_size=orig_size + 4096
            )
        except Exception as exc:
            last_err = exc
            continue

    raise RuntimeError(f"VROMFS Zstd 解压失败: {last_err}")


class ReadOnlyVromfsArchive:
    """In-memory read-only reader for a single .vromfs.bin archive."""

    def __init__(self, path: Path) -> None:
        self.path = path
        with open(path, "rb") as fp:
            raw_archive = fp.read()

        magic = raw_archive[:4]
        if magic not in (b"VRFx", b"VRFs"):
            raise ValueError(f"不支持的 VROMFS 文件头: {magic!r} ({path})")

        self.version = self._extract_header_version(raw_archive, magic)
        raw = _deobfuscate_and_decompress_vrfx(raw_archive, magic)

        names_off, names_cnt, _, _, files_off, files_cnt, _, _ = struct.unpack_from(
            "<IIIIIIII", raw, 0
        )
        if names_cnt != files_cnt:
            raise ValueError(
                f"VROMFS 目录表数量不一致: names={names_cnt}, files={files_cnt}"
            )

        self.files: dict[str, bytes] = {}
        self.files_lower: dict[str, bytes] = {}
        self.dict_bytes: bytes | None = None
        self.nm_bytes: bytes | None = None

        for i in range(names_cnt):
            n_ptr = struct.unpack_from("<Q", raw, names_off + i * 8)[0]
            n_end = raw.index(b"\x00", n_ptr)
            name = raw[n_ptr:n_end].decode("utf-8", errors="replace")
            d_ptr, d_sz, _, _ = struct.unpack_from("<IIII", raw, files_off + i * 16)
            blob = raw[d_ptr : d_ptr + d_sz]
            self.files[name] = blob
            self.files_lower[name.lower()] = blob
            if "/" not in name:
                if name.endswith(".dict"):
                    self.dict_bytes = blob
                elif name.endswith("nm"):
                    self.nm_bytes = blob

    @staticmethod
    def _extract_header_version(data: bytes, magic: bytes) -> str:
        if magic == b"VRFx" and len(data) >= 24:
            ext_sz = struct.unpack_from("<I", data, 16)[0]
            if ext_sz >= 8:
                v0, v1 = struct.unpack_from("<HH", data, 20)
                return f"{v1 >> 8}.{v1 & 0xFF}.0.{v0}"
        return "unknown"

    def get_bytes(self, rel_path: str) -> bytes | None:
        norm = rel_path.replace("\\", "/").lstrip("/").lower()
        return self.files_lower.get(norm)

    def parse_blk(self, rel_path: str) -> Any:
        blob = self.get_bytes(rel_path)
        if blob is None:
            raise KeyError(f"VROMFS 中找不到文件: {rel_path}")
        return self.parse_blk_bytes(blob)

    def parse_blk_bytes(self, blob: bytes) -> Any:
        if not blob:
            return {}
        # Plaintext BLK fallback if needed
        if blob[:1] in (b"{", b"["):
            return json.loads(blob.decode("utf-8", errors="replace"))
        js = wb.binary_blk_to_json(blob, self.dict_bytes, self.nm_bytes)
        return json.loads(js)

    def iter_prefix(self, prefix: str, suffix: str = ".blk") -> list[tuple[str, bytes]]:
        p_low = prefix.lower()
        s_low = suffix.lower()
        return [
            (k, v)
            for k, v in self.files.items()
            if k.lower().startswith(p_low) and k.lower().endswith(s_low)
        ]


_WORKER_ARCHIVE: ReadOnlyVromfsArchive | None = None


def _init_blk_worker(vromfs_path_str: str) -> None:
    global _WORKER_ARCHIVE
    _WORKER_ARCHIVE = ReadOnlyVromfsArchive(Path(vromfs_path_str))


def _parse_blk_chunk(rel_paths: list[str]) -> list[tuple[str, Any]]:
    assert _WORKER_ARCHIVE is not None
    out: list[tuple[str, Any]] = []
    for p in rel_paths:
        blob = _WORKER_ARCHIVE.get_bytes(p)
        if blob is None:
            continue
        try:
            out.append((p, _WORKER_ARCHIVE.parse_blk_bytes(blob)))
        except Exception:
            continue
    return out


def parallel_parse_blks(
    vromfs_path: Path,
    rel_paths: list[str],
    max_workers: int | None = None,
    archive: ReadOnlyVromfsArchive | None = None,
) -> dict[str, Any]:
    """Parse many .blk files from a VROMFS archive in parallel (with sequential fallback)."""
    unique_paths = list(dict.fromkeys(rel_paths))
    if not unique_paths:
        return {}

    workers = max_workers or min(8, max(2, (os.cpu_count() or 4) // 2))
    if len(unique_paths) < 24 or workers <= 1:
        arch = archive or ReadOnlyVromfsArchive(vromfs_path)
        res: dict[str, Any] = {}
        for p in unique_paths:
            blob = arch.get_bytes(p)
            if blob is not None:
                try:
                    res[p.lower()] = arch.parse_blk_bytes(blob)
                except Exception:
                    pass
        return res

    chunk_size = max(1, (len(unique_paths) + workers * 2 - 1) // (workers * 2))
    chunks = [unique_paths[i : i + chunk_size] for i in range(0, len(unique_paths), chunk_size)]
    res = {}
    try:
        with ProcessPoolExecutor(
            max_workers=workers,
            initializer=_init_blk_worker,
            initargs=(str(vromfs_path),),
        ) as pool:
            for chunk_res in pool.map(_parse_blk_chunk, chunks):
                for p, obj in chunk_res:
                    res[p.lower()] = obj
        return res
    except Exception:
        arch = archive or ReadOnlyVromfsArchive(vromfs_path)
        for p in unique_paths:
            blob = arch.get_bytes(p)
            if blob is not None:
                try:
                    res[p.lower()] = arch.parse_blk_bytes(blob)
                except Exception:
                    pass
        return res
