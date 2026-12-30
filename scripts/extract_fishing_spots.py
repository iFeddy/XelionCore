#!/usr/bin/env python3
"""
Extractor de zonas de agua y orillas pescables para XelionCore.
Lee <Map>.shmd + Water .nif (Gamebryo 20.0.0.4) + <Map>.HTD/.ini + data/BlockInfo/<Map>.shbd.
Genera:
  - Resumen de clusters de agua visible y orillas pescables (con filtro de altura ΔZ).
  - Preview PNG cenital (bloqueado / caminable / agua real / orilla pescable).
  - Borrador de JSON para data/World/Fishing/Spots/<Map>.json.
"""

import argparse
import json
import math
import os
import struct
import zlib
from collections import deque


class NifReader:
    def __init__(self, data: bytes, pos: int = 0):
        self.data = data
        self.pos = pos

    def read(self, fmt: str):
        sz = struct.calcsize(fmt)
        vals = struct.unpack_from(fmt, self.data, self.pos)
        self.pos += sz
        return vals

    def u8(self): return self.read('<B')[0]
    def u16(self): return self.read('<H')[0]
    def u32(self): return self.read('<I')[0]
    def i32(self): return self.read('<i')[0]
    def f32(self): return self.read('<f')[0]

    def sized_str(self) -> str:
        n = self.u32()
        s = self.data[self.pos:self.pos + n].decode('ascii', errors='replace')
        self.pos += n
        return s

    def skip(self, n: int):
        self.pos += n


def extract_water_z_from_nif(nif_path: str):
    """Extrae la altura Z y bounding boxes de las mallas de agua en un NIF Gamebryo 20.0.0.4."""
    with open(nif_path, "rb") as f:
        data = f.read()
    pos = data.index(b'\n') + 1
    r = NifReader(data, pos)
    _ver = r.u32()
    _endian = r.u8()
    _user_ver = r.u32()
    nb = r.u32()
    nt = r.u16()
    types = [r.sized_str() for _ in range(nt)]
    idxs = [r.u16() for _ in range(nb)]
    ng = r.u32()
    for _ in range(ng):
        r.u32()
    bts = [types[i] for i in idxs]

    # Walk nodes; if a NIF has animated NiTransformData (like RouN_Sea.nif), the NiNode translation
    # already gives the exact world Z of the sea plane!
    node_zs = []
    meshes = []
    blocks = []

    for bi, bt in enumerate(bts):
        b = {'id': bi, 'type': bt}
        try:
            if bt in ('NiNode', 'NiTriStrips', 'NiTriShape'):
                b['name'] = r.sized_str()
                r.skip(4 * r.u32())
                r.i32()
                b['flags'] = r.u16()
                b['trans'] = r.read('<3f')
                b['rot'] = r.read('<9f')
                b['scale'] = r.f32()
                r.skip(4 * r.u32())
                r.i32()
                if bt == 'NiNode':
                    b['children'] = [r.i32() for _ in range(r.u32())]
                    r.skip(4 * r.u32())
                    if b['trans'][2] != 0.0:
                        node_zs.append((b['name'], b['trans'][2]))
                else:
                    b['data'] = r.i32()
                    r.i32()
                    if r.u8():
                        r.sized_str()
                        r.i32()
            elif bt == 'NiZBufferProperty':
                r.sized_str(); r.skip(4 * r.u32()); r.i32(); r.u16(); r.u32()
            elif bt == 'NiVertexColorProperty':
                r.sized_str(); r.skip(4 * r.u32()); r.i32(); r.u16(); r.u32(); r.u32()
            elif bt == 'NiMaterialProperty':
                r.sized_str(); r.skip(4 * r.u32()); r.i32(); r.skip(48); r.f32(); r.f32()
            elif bt == 'NiAlphaProperty':
                r.sized_str(); r.skip(4 * r.u32()); r.i32(); r.u16(); r.u8()
            elif bt == 'NiStringExtraData':
                r.sized_str(); r.sized_str()
            elif bt == 'NiTexturingProperty':
                r.sized_str(); r.skip(4 * r.u32()); r.i32(); r.u32()
                for ti in range(r.u32()):
                    if r.u8():
                        r.i32(); r.u32(); r.u32(); r.u32()
                        if r.u8(): r.skip(32)
                        if ti == 5: r.skip(24)
                for _ in range(r.u32()):
                    if r.u8():
                        r.i32(); r.u32(); r.u32(); r.u32()
                        if r.u8(): r.skip(32)
                        r.u32()
            elif bt == 'NiTextureTransformController':
                r.i32(); r.u16(); r.skip(16); r.i32(); r.i32(); r.u8(); r.u32(); r.u32()
            elif bt == 'NiFloatInterpolator':
                r.f32(); r.i32()
            elif bt == 'NiFloatData':
                nk = r.u32()
                if nk > 0:
                    it = r.u32()
                    for _ in range(nk):
                        r.f32(); r.f32()
                        if it == 2: r.skip(8)
                        elif it == 3: r.skip(12)
            elif bt == 'NiSourceTexture':
                r.sized_str(); r.skip(4 * r.u32()); r.i32(); r.u8(); r.sized_str(); r.i32(); r.skip(12); r.u8(); r.u8()
            elif bt == 'NiPixelData':
                r.u32(); r.u8(); r.i32(); r.u32(); r.u8(); r.u32(); r.skip(40)
                r.i32(); nm = r.u32(); r.u32(); r.skip(nm * 12)
                npx = r.u32(); nf = r.u32(); r.skip(npx * nf)
            elif bt in ('NiTriStripsData', 'NiTriShapeData'):
                r.i32(); nv = r.u16(); r.u8(); r.u8()
                b['verts'] = [r.read('<3f') for _ in range(nv)] if r.u8() else []
                tsf = r.u16()
                if r.u8():
                    r.skip(nv * 12)
                    if tsf & 0xF000: r.skip(nv * 24)
                r.skip(16)
                if r.u8(): r.skip(nv * 16)
                nuv = tsf & 0x3F
                if nuv > 0: r.skip(nuv * nv * 8)
                r.u16(); r.i32(); ntris = r.u16()
                if bt == 'NiTriStripsData':
                    nstrips = r.u16(); lens = [r.u16() for _ in range(nstrips)]
                    if r.u8(): r.skip(sum(lens) * 2)
                else:
                    r.u32()
                    if r.u8(): r.skip(ntris * 6)
                    for _ in range(r.u16()): r.skip(r.u16() * 2)
            else:
                break
        except Exception:
            break
        blocks.append(b)

    if len(blocks) == len(bts):
        def mmv(m, v):
            return (m[0]*v[0]+m[1]*v[1]+m[2]*v[2],
                    m[3]*v[0]+m[4]*v[1]+m[5]*v[2],
                    m[6]*v[0]+m[7]*v[1]+m[8]*v[2])
        def mm(a, b):
            return tuple(a[i*3+0]*b[j]+a[i*3+1]*b[3+j]+a[i*3+2]*b[6+j] for i in range(3) for j in range(3))
        def walk(bid, pt=(0,0,0), pr=(1,0,0,0,1,0,0,0,1), ps=1.0):
            b = blocks[bid]
            if b['type'] in ('NiNode', 'NiTriStrips', 'NiTriShape'):
                t, rot, s = b['trans'], b['rot'], b['scale']
                rt = mmv(pr, (t[0]*ps, t[1]*ps, t[2]*ps))
                wt = (pt[0]+rt[0], pt[1]+rt[1], pt[2]+rt[2])
                wr = mm(pr, rot); ws = ps * s
                if b['type'] == 'NiNode':
                    for ch in b['children']:
                        if ch >= 0: walk(ch, wt, wr, ws)
                elif b['data'] >= 0:
                    wv = [(wt[0]+mmv(wr,(v[0]*ws,v[1]*ws,v[2]*ws))[0],
                           wt[1]+mmv(wr,(v[0]*ws,v[1]*ws,v[2]*ws))[1],
                           wt[2]+mmv(wr,(v[0]*ws,v[1]*ws,v[2]*ws))[2]) for v in blocks[b['data']]['verts']]
                    if wv:
                        xs = [v[0] for v in wv]; ys = [v[1] for v in wv]; zs = [v[2] for v in wv]
                        meshes.append({
                            'name': b['name'],
                            'minX': min(xs), 'maxX': max(xs),
                            'minY': min(ys), 'maxY': max(ys),
                            'minZ': min(zs), 'maxZ': max(zs),
                        })
        walk(0)

    return node_zs, meshes


def write_png(path: str, width: int, height: int, rgb_bytes: bytes):
    """Escritor PNG mínimo sin dependencias externas."""
    def chunk(ctype: bytes, cdata: bytes) -> bytes:
        c = ctype + cdata
        return struct.pack('>I', len(cdata)) + c + struct.pack('>I', zlib.crc32(c) & 0xFFFFFFFF)

    raw = bytearray()
    stride = width * 3
    for y in range(height):
        raw.append(0)
        raw.extend(rgb_bytes[y * stride:(y + 1) * stride])

    ihdr = struct.pack('>IIBBBBB', width, height, 8, 2, 0, 0, 0)
    png = b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', ihdr) + chunk(b'IDAT', zlib.compress(bytes(raw), 6)) + chunk(b'IEND', b'')
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, 'wb') as f:
        f.write(png)


def analyze_map(client_dir: str, repo_dir: str, map_name: str, cast_range: float, max_delta_z: float, out_png: str):
    map_dir = os.path.join(client_dir, "resmap", "field", map_name)
    shmd_path = os.path.join(map_dir, f"{map_name}.shmd")
    ini_path = os.path.join(map_dir, f"{map_name}.ini")
    shbd_path = os.path.join(repo_dir, "data", "BlockInfo", f"{map_name}.shbd")

    # 1. Read Water NIFs from .shmd
    water_nifs = []
    with open(shmd_path, "r", errors="replace") as f:
        lines = [l.strip() for l in f]
    for i, l in enumerate(lines):
        if l.startswith("Water "):
            cnt = int(l.split()[1])
            water_nifs = lines[i + 1:i + 1 + cnt]
            break
    print(f"[{map_name}] Water NIFs in .shmd: {water_nifs}")

    water_z = None
    for wn in water_nifs:
        full = os.path.join(client_dir, wn)
        if not os.path.exists(full):
            continue
        node_zs, meshes = extract_water_z_from_nif(full)
        print(f"  {wn}: node_zs={node_zs}, meshes={len(meshes)}")
        if meshes and water_z is None:
            water_z = sum((m['minZ'] + m['maxZ']) / 2 for m in meshes) / len(meshes)
        elif node_zs and water_z is None:
            water_z = node_zs[0][1]

    if water_z is None:
        raise RuntimeError(f"Could not determine water Z for {map_name}")
    print(f"[{map_name}] Resolved Water Z = {water_z:.2f}")

    # 2. Read HTD + INI
    htd_rel = None
    w = h = 0
    ob = 50.0
    with open(ini_path, "r", errors="replace") as f:
        for l in f:
            if "#HeightFileName" in l: htd_rel = l.split('"')[1]
            elif "#HEIGHTMAP_WIDTH" in l: w = int(l.split(":")[1].split()[0])
            elif "#HEIGHTMAP_HEIGHT" in l: h = int(l.split(":")[1].split()[0])
            elif "#OneBlockWidth" in l: ob = float(l.split(":")[1].split()[0].rstrip('f'))
    htd_path = os.path.join(client_dir, htd_rel.lstrip('.\\'))
    with open(htd_path, "rb") as f:
        raw = f.read()
    cnt = struct.unpack_from('<I', raw, 0)[0]
    heights = struct.unpack_from(f'<{cnt}f', raw, 4)

    # 3. Read SHBD
    with open(shbd_path, "rb") as f:
        sraw = f.read()
    sw, sh = struct.unpack_from('<II', sraw, 0)

    def is_blocked(wx: float, wy: float) -> bool:
        cx, cy = int(wx / 6.25), int(wy / 6.25)
        if cx < 0 or cy < 0 or cx >= sw * 8 or cy >= sh:
            return True
        return (sraw[8 + cy * sw + (cx // 8)] & (1 << (cx & 7))) != 0

    # 4. Classify every HTD grid cell (step = 50 world units)
    # 0=blocked_land, 1=walkable_land, 2=visible_water, 3=fishable_shoreline
    grid = [[0] * w for _ in range(h)]
    water_cells = 0
    walk_cells = 0
    for gy in range(h):
        for gx in range(w):
            z = heights[gy * w + gx]
            wx, wy = gx * ob, gy * ob
            blk = is_blocked(wx, wy)
            if z <= water_z + 2.0:
                grid[gy][gx] = 2  # visible water (even shallow)
                water_cells += 1
            elif not blk:
                grid[gy][gx] = 1
                walk_cells += 1
            else:
                grid[gy][gx] = 0

    # 5. Mark fishable shoreline: walkable cells within cast_range of visible water AND |z - water_z| <= max_delta_z
    rad = max(1, int(math.ceil(cast_range / ob)))
    shore_cells = []
    for gy in range(h):
        for gx in range(w):
            if grid[gy][gx] != 1:
                continue
            z = heights[gy * w + gx]
            if (z - water_z) > max_delta_z:
                continue
            near_water = False
            for dy in range(-rad, rad + 1):
                ny = gy + dy
                if ny < 0 or ny >= h:
                    continue
                for dx in range(-rad, rad + 1):
                    if dx * dx + dy * dy > rad * rad:
                        continue
                    nx = gx + dx
                    if 0 <= nx < w and grid[ny][nx] == 2:
                        near_water = True
                        break
                if near_water:
                    break
            if near_water:
                grid[gy][gx] = 3
                shore_cells.append((gx, gy, gx * ob, gy * ob, z))

    print(f"[{map_name}] Grid {w}x{h} (step={ob}): walkable={walk_cells}, visible_water={water_cells}, fishable_shore={len(shore_cells)}")

    # 6. Connected components on fishable_shore (8-connected, merge within 2 cells)
    visited = set()
    shore_set = {(gx, gy) for gx, gy, _, _, _ in shore_cells}
    clusters = []
    for gx, gy in sorted(shore_set):
        if (gx, gy) in visited:
            continue
        q = deque([(gx, gy)])
        visited.add((gx, gy))
        comp = []
        while q:
            cx, cy = q.popleft()
            comp.append((cx, cy))
            for dy in range(-2, 3):
                for dx in range(-2, 3):
                    nb = (cx + dx, cy + dy)
                    if nb in shore_set and nb not in visited:
                        visited.add(nb)
                        q.append(nb)
        if len(comp) >= 4:
            xs = [c[0] * ob for c in comp]
            ys = [c[1] * ob for c in comp]
            zs = [heights[c[1] * w + c[0]] for c in comp]
            clusters.append({
                'cells': len(comp),
                'minX': int(min(xs)), 'maxX': int(max(xs)),
                'minY': int(min(ys)), 'maxY': int(max(ys)),
                'minZ': round(min(zs), 1), 'maxZ': round(max(zs), 1),
            })

    clusters.sort(key=lambda c: -c['cells'])
    print(f"[{map_name}] Fishable shoreline clusters ({len(clusters)}):")
    for idx, c in enumerate(clusters[:15], 1):
        print(f"  #{idx}: cells={c['cells']:4d} | X=[{c['minX']}..{c['maxX']}] Y=[{c['minY']}..{c['maxY']}] Z=[{c['minZ']}..{c['maxZ']}]")

    # 7. Write PNG preview (flip Y so north is up)
    if out_png:
        rgb = bytearray(w * h * 3)
        colors = {
            0: (40, 44, 52),     # blocked land
            1: (165, 170, 178),  # walkable land
            2: (35, 115, 220),   # visible water
            3: (40, 235, 120),   # fishable shoreline
        }
        for gy in range(h):
            py = (h - 1 - gy)
            for gx in range(w):
                r, g, b = colors[grid[gy][gx]]
                idx = (py * w + gx) * 3
                rgb[idx] = r; rgb[idx + 1] = g; rgb[idx + 2] = b
        write_png(out_png, w, h, bytes(rgb))
        print(f"[{map_name}] Preview PNG saved -> {out_png}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--map", required=True)
    ap.add_argument("--client", default=r"C:\Users\fperez\Desktop\Xelion\AstraClient")
    ap.add_argument("--repo", default=r"C:\Users\fperez\Desktop\Xelion\XelionCore")
    ap.add_argument("--cast-range", type=float, default=250.0)
    ap.add_argument("--max-delta-z", type=float, default=160.0)
    ap.add_argument("--out-png", default="")
    args = ap.parse_args()
    analyze_map(args.client, args.repo, args.map, args.cast_range, args.max_delta_z, args.out_png)


if __name__ == "__main__":
    main()
