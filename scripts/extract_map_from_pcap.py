#!/usr/bin/env python3
"""
Extrae NPCs, portales (Gates) y spawns de Mobs desde capturas de red (.pcap / .pcapng)
de Fiesta Online (NA2026 y clásico) hacia los formatos JSON oficiales de XelionCore:
  - data/World/NPC/Maps/<Map>.json
  - data/MobRegen/<Map>.json

Decodifica los paquetes S2C sin cifrar del ZoneServer:
  - PROTO_NC_MAP_LOGIN_ACK          (0x1802): coordenada de spawn del personaje
  - PROTO_NC_BRIEFINFO_REGENMOB_CMD (0x1C08): spawn individual de NPC/Gate/Mob
  - PROTO_NC_BRIEFINFO_MOB_CMD      (0x1C09): lote de NPCs/Gates/Mobs en rango visual

Sin dependencias externas (solo biblioteca estándar de Python 3).

Ejemplo de uso:
  python3 scripts/extract_map_from_pcap.py \\
    --map Rou \\
    --mobinfo /Volumes/Barrucada/Juegos/FiestaOnline/fiesta-10.7.2/ressystem/MobInfo.shn \\
    --out-npc data/World/NPC/Maps/Rou.json \\
    --out-mobregen data/MobRegen/Rou.json \\
    captura1.pcap [captura2.pcap ...]
"""

import argparse
import glob
import json
import math
import os
import struct
import sys
from collections import defaultdict
from typing import Dict, List, Optional, Tuple


OP_MAP_LOGIN_ACK = 0x1802
OP_BRIEFINFO_REGENMOB_CMD = 0x1C08
OP_BRIEFINFO_MOB_CMD = 0x1C09


def read_mobinfo_shn(path: str) -> Dict[int, Dict[str, object]]:
    """Lee un MobInfo.shn cifrado de Fiesta y devuelve {mobid: {inx, is_npc, level}}."""
    if not path or not os.path.exists(path):
        return {}
    with open(path, "rb") as f:
        raw = f.read()
    if len(raw) <= 36:
        return {}

    buf = bytearray(raw[36:])
    data_len = len(buf)
    num = data_len & 0xFF
    for i in range(data_len - 1, -1, -1):
        buf[i] ^= num
        b = (i & 0xF) + 0x55
        b ^= (i * 11) & 0xFF
        b ^= num
        b ^= 0xAA
        num = b & 0xFF

    _, row_count, _, col_count = struct.unpack("<IIII", buf[:16])
    off = 16
    cols: List[Tuple[str, int, int]] = []
    for _ in range(col_count):
        name = buf[off : off + 48].split(b"\x00", 1)[0].decode("latin1", errors="ignore")
        ctype, clen = struct.unpack("<II", buf[off + 48 : off + 56])
        cols.append((name, ctype, clen))
        off += 56

    mobs: Dict[int, Dict[str, object]] = {}
    for _ in range(row_count):
        if off + 2 > len(buf):
            break
        rec_len = struct.unpack("<H", buf[off : off + 2])[0]
        rec = buf[off + 2 : off + rec_len]
        off += rec_len
        coff = 0
        row: Dict[str, object] = {}
        for cname, ctype, clen in cols:
            if ctype in (24, 26):
                z = rec.find(b"\x00", coff)
                val = rec[coff:z] if z != -1 else rec[coff:]
                coff = (z + 1) if z != -1 else len(rec)
            else:
                val = rec[coff : coff + clen]
                coff += clen

            if cname in ("ID", "InxName", "IsNPC", "Level"):
                if ctype in (1, 12, 16) and len(val) >= 1:
                    row[cname] = val[0]
                elif ctype in (2, 13) and len(val) >= 2:
                    row[cname] = struct.unpack("<H", val[:2])[0]
                elif ctype in (3, 11, 18, 27) and len(val) >= 4:
                    row[cname] = struct.unpack("<I", val[:4])[0]
                else:
                    row[cname] = val.split(b"\x00", 1)[0].decode("latin1", errors="ignore")

        if "ID" in row:
            mobs[int(row["ID"])] = {
                "inx": str(row.get("InxName", "")),
                "is_npc": bool(row.get("IsNPC", 0)),
                "level": int(row.get("Level", 0)),
            }
    return mobs


def load_npc_role_hints(npc_dir: str) -> Dict[str, Dict[str, object]]:
    """Carga roles/menu conocidos desde data/World/NPC/Maps/*.json para heredar metadatos."""
    hints: Dict[str, Dict[str, object]] = {}
    if not npc_dir or not os.path.isdir(npc_dir):
        return hints
    for path in sorted(glob.glob(os.path.join(npc_dir, "*.json"))):
        try:
            with open(path, "r", encoding="utf-8") as f:
                entries = json.load(f)
        except Exception:
            continue
        if not isinstance(entries, list):
            continue
        for entry in entries:
            name = entry.get("mobName")
            if not name:
                continue
            # Preferir entradas habilitadas y con role definido
            prev = hints.get(name)
            has_role = entry.get("role", "-") != "-"
            if prev is None or (entry.get("enabled") and has_role and not prev.get("_has_role")):
                hints[name] = {
                    "menu": entry.get("menu", 1),
                    "role": entry.get("role", "-"),
                    "roleArg": entry.get("roleArg", "-"),
                    "_has_role": has_role,
                }
    return hints


def _extract_tcp_payload(pkt: bytes, linktype: int) -> Optional[Tuple[str, int, str, int, int, bytes]]:
    """Extrae (src_ip, sport, dst_ip, dport, seq, payload) de un paquete IPv4/TCP."""
    ip_off = None
    if linktype == 1:  # Ethernet
        if len(pkt) >= 14 and struct.unpack("!H", pkt[12:14])[0] == 0x0800:
            ip_off = 14
    elif linktype == 113:  # Linux SLL
        if len(pkt) >= 16 and struct.unpack("!H", pkt[14:16])[0] == 0x0800:
            ip_off = 16
    elif linktype == 276:  # Linux SLL2
        if len(pkt) >= 20 and struct.unpack("!H", pkt[0:2])[0] == 0x0800:
            ip_off = 20
    elif linktype in (0, 108):  # BSD/macOS loopback
        if len(pkt) >= 4 and pkt[4:5] and (pkt[4] >> 4) == 4:
            ip_off = 4
    elif linktype in (12, 101):  # Raw IP
        if len(pkt) >= 20 and (pkt[0] >> 4) == 4:
            ip_off = 0
    else:
        # Fallback heurístico
        if len(pkt) >= 14 and struct.unpack("!H", pkt[12:14])[0] == 0x0800:
            ip_off = 14
        elif len(pkt) >= 20 and (pkt[0] >> 4) == 4:
            ip_off = 0

    if ip_off is None or len(pkt) < ip_off + 20:
        return None
    ihl = (pkt[ip_off] & 0x0F) * 4
    if pkt[ip_off + 9] != 6:  # TCP
        return None
    tot_len = struct.unpack("!H", pkt[ip_off + 2 : ip_off + 4])[0]
    src_ip = ".".join(str(b) for b in pkt[ip_off + 12 : ip_off + 16])
    dst_ip = ".".join(str(b) for b in pkt[ip_off + 16 : ip_off + 20])
    tcp_off = ip_off + ihl
    if len(pkt) < tcp_off + 20:
        return None
    sport, dport, seq = struct.unpack("!HHI", pkt[tcp_off : tcp_off + 8])
    data_off = (pkt[tcp_off + 12] >> 4) * 4
    end_off = min(len(pkt), ip_off + tot_len) if tot_len > 0 else len(pkt)
    payload = pkt[tcp_off + data_off : end_off]
    if not payload:
        return None
    return (src_ip, sport, dst_ip, dport, seq, payload)


def parse_pcap_streams(path: str) -> Dict[Tuple[str, int, str, int], bytes]:
    """Lee un archivo .pcap o .pcapng y reensambla cada flujo TCP ordenado por seq."""
    with open(path, "rb") as f:
        data = f.read()
    if len(data) < 24:
        return {}

    magic_le = struct.unpack("<I", data[:4])[0]
    raw_streams: Dict[Tuple[str, int, str, int], List[Tuple[int, bytes]]] = defaultdict(list)

    if magic_le in (0xA1B2C3D4, 0xD4C3B2A1, 0xA1B23C4D, 0x4D3CB2A1):
        endian = "<" if magic_le in (0xA1B2C3D4, 0xA1B23C4D) else ">"
        linktype = struct.unpack(endian + "I", data[20:24])[0]
        off = 24
        while off + 16 <= len(data):
            _, _, incl_len, _ = struct.unpack(endian + "IIII", data[off : off + 16])
            off += 16
            pkt = data[off : off + incl_len]
            off += incl_len
            res = _extract_tcp_payload(pkt, linktype)
            if res:
                s_ip, sp, d_ip, dp, seq, pl = res
                raw_streams[(s_ip, sp, d_ip, dp)].append((seq, pl))
    elif magic_le == 0x0A0D0D0A:
        # PCAPNG
        iface_linktypes: List[int] = []
        off = 0
        while off + 8 <= len(data):
            btype, blen = struct.unpack("<II", data[off : off + 8])
            if blen < 12 or off + blen > len(data):
                break
            if btype == 1 and blen >= 16:  # IDB
                lt = struct.unpack("<H", data[off + 8 : off + 10])[0]
                iface_linktypes.append(lt)
            elif btype == 6 and blen >= 32:  # EPB
                iface_id = struct.unpack("<I", data[off + 8 : off + 12])[0]
                cap_len = struct.unpack("<I", data[off + 20 : off + 24])[0]
                pkt = data[off + 28 : off + 28 + cap_len]
                lt = iface_linktypes[iface_id] if iface_id < len(iface_linktypes) else 1
                res = _extract_tcp_payload(pkt, lt)
                if res:
                    s_ip, sp, d_ip, dp, seq, pl = res
                    raw_streams[(s_ip, sp, d_ip, dp)].append((seq, pl))
            off += blen
    else:
        raise ValueError(f"Formato no soportado en {path} (magic=0x{magic_le:08X})")

    reassembled: Dict[Tuple[str, int, str, int], bytes] = {}
    for key, segs in raw_streams.items():
        segs.sort(key=lambda x: x[0])
        seen_seq = set()
        buf = bytearray()
        for seq, pl in segs:
            if seq in seen_seq:
                continue
            seen_seq.add(seq)
            buf.extend(pl)
        reassembled[key] = bytes(buf)
    return reassembled


def decode_s2c_frames(buf: bytes) -> List[bytes]:
    """Decodifica el framing S2C de Fiesta (1B len o 0x00 + 2B uint16 len)."""
    frames: List[bytes] = []
    pos = 0
    n = len(buf)
    while pos < n:
        length = buf[pos]
        pos += 1
        if length == 0:
            if pos + 2 > n:
                break
            length = struct.unpack("<H", buf[pos : pos + 2])[0]
            pos += 2
        if length < 2 or pos + length > n:
            break
        frames.append(buf[pos : pos + length])
        pos += length
    return frames


def parse_regenmob_entry(entry: bytes) -> Optional[Dict[str, object]]:
    """Decodifica una entrada PROTO_NC_BRIEFINFO_REGENMOB_CMD (149B clásico / 187B NA2026)."""
    if len(entry) < 27:
        return None
    handle, mode, mobid, x, y, direction = struct.unpack("<HBHIIB", entry[:14])
    flagstate = entry[14]
    gate = ""
    if flagstate == 1:
        gate = entry[15:27].split(b"\x00", 1)[0].decode("latin1", errors="ignore").strip()
    return {
        "handle": handle,
        "mode": mode,
        "mobid": mobid,
        "x": x,
        "y": y,
        "dir": direction,
        "direct": direction * 2,
        "flagstate": flagstate,
        "gate": gate,
    }


def extract_from_pcaps(
    pcap_paths: List[str],
    zone_ports: Optional[List[int]] = None,
) -> Tuple[Dict[int, Dict[str, object]], List[Tuple[int, int]]]:
    """Extrae todas las entidades (deduplicadas por handle) y spawns del jugador (0x1802)."""
    entities: Dict[int, Dict[str, object]] = {}
    player_spawns: List[Tuple[int, int]] = []

    for ppath in pcap_paths:
        streams = parse_pcap_streams(ppath)
        for (_, sport, _, _), buf in streams.items():
            if zone_ports and sport not in zone_ports:
                continue
            frames = decode_s2c_frames(buf)
            for frame in frames:
                op = struct.unpack("<H", frame[:2])[0]
                if op == OP_MAP_LOGIN_ACK and len(frame) >= 244:
                    # En NA2026 (244B), coord (x, y) está en los últimos 8 bytes (0xEC..0xF4)
                    px, py = struct.unpack("<II", frame[-8:])
                    if 0 < px < 100000 and 0 < py < 100000:
                        player_spawns.append((px, py))
                elif op == OP_BRIEFINFO_MOB_CMD and len(frame) >= 3:
                    count = frame[2]
                    rem = len(frame) - 3
                    if count > 0 and rem % count == 0:
                        entry_sz = rem // count
                        if entry_sz >= 27:
                            for i in range(count):
                                raw_e = frame[3 + i * entry_sz : 3 + (i + 1) * entry_sz]
                                parsed = parse_regenmob_entry(raw_e)
                                if parsed and parsed["handle"] not in entities:
                                    entities[int(parsed["handle"])] = parsed
                elif op == OP_BRIEFINFO_REGENMOB_CMD and len(frame) >= 29:
                    parsed = parse_regenmob_entry(frame[2:])
                    if parsed and parsed["handle"] not in entities:
                        entities[int(parsed["handle"])] = parsed

    return entities, player_spawns


def build_npc_json(
    map_name: str,
    npc_entities: List[Dict[str, object]],
    mobinfo: Dict[int, Dict[str, object]],
    role_hints: Dict[str, Dict[str, object]],
) -> List[Dict[str, object]]:
    """Genera el array compatible con data/World/NPC/Maps/<Map>.json."""
    result: List[Dict[str, object]] = []
    for e in sorted(npc_entities, key=lambda item: (int(item["mobid"]), int(item["x"]), int(item["y"]))):
        mid = int(e["mobid"])
        info = mobinfo.get(mid)
        mob_name = str(info["inx"]) if info and info.get("inx") else f"UNKNOWN_MOB_{mid}"
        gate = str(e.get("gate", ""))

        if gate:
            menu = 0
            role = "IDGate" if "IDGate" in gate or "SD_" in gate else "Gate"
            role_arg = gate
        elif mob_name in role_hints:
            hint = role_hints[mob_name]
            menu = int(hint["menu"])
            role = str(hint["role"])
            role_arg = str(hint["roleArg"])
        else:
            menu = 1
            role = "-"
            role_arg = "-"

        result.append(
            {
                "mobName": mob_name,
                "map": map_name,
                "x": int(e["x"]),
                "y": int(e["y"]),
                "direct": int(e["direct"]),
                "menu": menu,
                "role": role,
                "roleArg": role_arg,
                "enabled": True,
            }
        )
    return result


def build_mobregen_json(
    map_name: str,
    mob_entities: List[Dict[str, object]],
    mobinfo: Dict[int, Dict[str, object]],
    cluster_radius: int = 600,
) -> Dict[str, object]:
    """Agrupa mobs por especie y proximidad espacial en el formato de data/MobRegen/<Map>.json."""
    by_mob: Dict[str, List[Tuple[int, int]]] = defaultdict(list)
    for e in mob_entities:
        mid = int(e["mobid"])
        info = mobinfo.get(mid)
        mob_name = str(info["inx"]) if info and info.get("inx") else f"UNKNOWN_MOB_{mid}"
        by_mob[mob_name].append((int(e["x"]), int(e["y"])))

    regen: Dict[str, object] = {}
    group_idx = 1
    for mob_name, coords in sorted(by_mob.items()):
        # Clustering simple por distancia euclídea (connected components)
        visited = [False] * len(coords)
        for i in range(len(coords)):
            if visited[i]:
                continue
            cluster: List[Tuple[int, int]] = []
            stack = [i]
            visited[i] = True
            while stack:
                cur = stack.pop()
                cx, cy = coords[cur]
                cluster.append((cx, cy))
                for j in range(len(coords)):
                    if not visited[j]:
                        nx, ny = coords[j]
                        if math.hypot(nx - cx, ny - cy) <= cluster_radius:
                            visited[j] = True
                            stack.append(j)

            xs = [p[0] for p in cluster]
            ys = [p[1] for p in cluster]
            min_x, max_x = min(xs), max(xs)
            min_y, max_y = min(ys), max(ys)
            center_x = (min_x + max_x) // 2
            center_y = (min_y + max_y) // 2
            width = max(100, (max_x - min_x) + 100)
            height = max(100, (max_y - min_y) + 100)

            key = f"{map_name}_{mob_name}_{group_idx:02d}"
            group_idx += 1
            regen[key] = {
                "enabled": True,
                "is_family": False,
                "center_x": center_x,
                "center_y": center_y,
                "width": width,
                "height": height,
                "range_degree": 0,
                "mobs": [
                    {
                        "mob": mob_name,
                        "count": len(cluster),
                        "kill_num": 0,
                        "reg_standard": 20,
                        "reg_min": 15,
                        "reg_max": 25,
                        "deltas": [-2, -1, 0, 1, 2],
                        "delta_secs": [5, 8, 10, 13],
                        "enabled": True,
                    }
                ],
            }
    return regen


def main() -> int:
    parser = argparse.ArgumentParser(
        description="Extrae NPCs, Gates y MobRegen de capturas .pcap/.pcapng de Fiesta Online."
    )
    parser.add_argument("pcaps", nargs="+", help="Uno o más archivos .pcap o .pcapng")
    parser.add_argument("--map", required=True, help="Nombre del mapa en XelionCore (ej: Rou, Eld, Adl)")
    parser.add_argument(
        "--mobinfo",
        default="data/MobInfo.shn",
        help="Ruta a MobInfo.shn (default: data/MobInfo.shn; pasar el de 10.7.2 para NA2026)",
    )
    parser.add_argument(
        "--npc-ref-dir",
        default="data/World/NPC/Maps",
        help="Directorio de JSONs existentes para heredar role/roleArg/menu (default: data/World/NPC/Maps)",
    )
    parser.add_argument(
        "--ports",
        default="",
        help="Puertos TCP de Zone separados por coma (ej: 9320,9020). Vacío = autodetectar todos.",
    )
    parser.add_argument(
        "--cluster-radius",
        type=int,
        default=600,
        help="Radio de agrupación para generar áreas de MobRegen (default: 600)",
    )
    parser.add_argument("--out-npc", default="", help="Ruta de salida para el JSON de NPCs/Gates")
    parser.add_argument("--out-mobregen", default="", help="Ruta de salida para el JSON de MobRegen")
    args = parser.parse_args()

    zone_ports = [int(p.strip()) for p in args.ports.split(",") if p.strip()] if args.ports else None

    mobinfo = read_mobinfo_shn(args.mobinfo)
    if not mobinfo:
        print(f"[WARN] No se pudo cargar MobInfo.shn desde '{args.mobinfo}'. Se usarán IDs numéricos.", file=sys.stderr)
    else:
        print(f"[INFO] MobInfo.shn cargado: {len(mobinfo)} filas ({args.mobinfo})")

    role_hints = load_npc_role_hints(args.npc_ref_dir)
    entities, player_spawns = extract_from_pcaps(args.pcaps, zone_ports=zone_ports)

    npcs: List[Dict[str, object]] = []
    mobs: List[Dict[str, object]] = []
    unknown_ids: List[int] = []

    for e in entities.values():
        mid = int(e["mobid"])
        info = mobinfo.get(mid)
        if info is None:
            unknown_ids.append(mid)
            # Sin MobInfo, si tiene gate o mode==2 lo tratamos como NPC
            if e["gate"] or e["mode"] == 2:
                npcs.append(e)
            else:
                mobs.append(e)
        elif e["gate"] or info["is_npc"]:
            npcs.append(e)
        else:
            mobs.append(e)

    npc_json = build_npc_json(args.map, npcs, mobinfo, role_hints)
    mobregen_json = build_mobregen_json(args.map, mobs, mobinfo, cluster_radius=args.cluster_radius)

    print(f"\n=== Resumen extracción mapa '{args.map}' ===")
    if player_spawns:
        print(f"Spawn jugador (0x1802): {player_spawns}")
    print(f"Entidades únicas totales : {len(entities)}")
    print(f"  NPCs / Portales        : {len(npc_json)}")
    print(f"  Mobs                   : {len(mobs)} (agrupados en {len(mobregen_json)} zonas de MobRegen)")
    if unknown_ids:
        print(f"  [WARN] IDs ausentes en MobInfo.shn ({len(set(unknown_ids))}): {sorted(set(unknown_ids))}")

    print("\n--- NPCs / Portales ---")
    for n in npc_json:
        print(
            f"  {n['mobName']:28s} pos=({n['x']:5d},{n['y']:5d}) dir={n['direct']:3d} "
            f"role={n['role']:12s} arg={n['roleArg']}"
        )

    if mobregen_json:
        print("\n--- Zonas MobRegen ---")
        for k, z in mobregen_json.items():
            m0 = z["mobs"][0]
            print(
                f"  {k:32s} mob={m0['mob']:24s} count={m0['count']:2d} "
                f"center=({z['center_x']:5d},{z['center_y']:5d}) size=({z['width']}x{z['height']})"
            )

    if args.out_npc:
        os.makedirs(os.path.dirname(os.path.abspath(args.out_npc)), exist_ok=True)
        with open(args.out_npc, "w", encoding="utf-8") as f:
            json.dump(npc_json, f, indent=2, ensure_ascii=False)
            f.write("\n")
        print(f"\n[OK] Escrito NPC JSON: {args.out_npc}")

    if args.out_mobregen:
        os.makedirs(os.path.dirname(os.path.abspath(args.out_mobregen)), exist_ok=True)
        with open(args.out_mobregen, "w", encoding="utf-8") as f:
            json.dump(mobregen_json, f, indent=2, ensure_ascii=False)
            f.write("\n")
        print(f"[OK] Escrito MobRegen JSON: {args.out_mobregen}")

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
