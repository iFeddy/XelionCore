#!/usr/bin/env python3
"""
Extrae NPCs, portales (Gates) y Mobs desde capturas .pcap / .pcapng de Fiesta Online
(tanto NA2026 como cliente clasico) y genera los JSON compatibles con XelionCore:
  - data/World/NPC/Maps/<Map>.json
  - data/MobRegen/<Map>.json

Decodifica paquetes S2C sin cifrar (sin dependencias externas, solo stdlib):
  - PROTO_NC_MAP_LOGIN_ACK (0x1802): coordenadas de spawn del personaje
  - PROTO_NC_BRIEFINFO_REGENMOB_CMD (0x1C08): spawn individual de NPC/Mob/Gate
  - PROTO_NC_BRIEFINFO_MOB_CMD (0x1C09): lote de NPCs/Mobs/Gates en rango visual

Ejemplo de uso:
  python3 scripts/extract_pcap_map_entities.py \
    --map Rou \
    --mobinfo /Volumes/Barrucada/Juegos/FiestaOnline/fiesta-10.7.2/ressystem/MobInfo.shn \
    --out-npc /tmp/Rou.json \
    --out-mobregen /tmp/Rou_mobregen.json \
    captura1.pcap captura2.pcap
"""

import argparse
import glob
import json
import math
import os
import struct
import sys
from collections import defaultdict

# Opcodes oficiales (NETCOMMAND = (department << 10) | command)
PROTO_NC_MAP_LOGIN_ACK = 0x1802           # Dept=6, Cmd=2
PROTO_NC_BRIEFINFO_REGENMOB_CMD = 0x1C08  # Dept=7, Cmd=8
PROTO_NC_BRIEFINFO_MOB_CMD = 0x1C09       # Dept=7, Cmd=9


def read_shn_mobinfo(path):
    """Lee ID, InxName e IsNPC desde un archivo MobInfo.shn."""
    if not path or not os.path.exists(path):
        return {}
    with open(path, "rb") as f:
        raw = f.read()
    if len(raw) < 52:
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
    cols = []
    for _ in range(col_count):
        name = buf[off : off + 48].split(b"\x00", 1)[0].decode("latin1", errors="ignore")
        ctype, clen = struct.unpack("<II", buf[off + 48 : off + 56])
        cols.append((name, ctype, clen))
        off += 56

    mobs = {}
    for _ in range(row_count):
        if off + 2 > data_len:
            break
        rec_len = struct.unpack("<H", buf[off : off + 2])[0]
        rec = buf[off + 2 : off + rec_len]
        off += rec_len
        coff = 0
        row = {}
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
            mobs[row["ID"]] = {
                "id": row["ID"],
                "inxName": row.get("InxName", f"Mob_{row['ID']}"),
                "isNPC": bool(row.get("IsNPC", 0)),
                "level": row.get("Level", 0),
            }
    return mobs


def load_known_npc_roles(npc_maps_dir):
    """Carga roles/menu/roleArg existentes en data/World/NPC/Maps/*.json para reutilizarlos."""
    roles = {}
    if not npc_maps_dir or not os.path.isdir(npc_maps_dir):
        return roles
    for path in sorted(glob.glob(os.path.join(npc_maps_dir, "*.json"))):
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
            role = entry.get("role", "-")
            # Preferir entradas habilitadas y con rol real sobre "-"
            prev = roles.get(name)
            if prev is None or (prev["role"] == "-" and role != "-") or (not prev["_enabled"] and entry.get("enabled")):
                roles[name] = {
                    "menu": entry.get("menu", 1),
                    "role": role,
                    "roleArg": entry.get("roleArg", "-"),
                    "_enabled": bool(entry.get("enabled", False)),
                }
    return roles


def extract_ip_tcp(pkt, linktype):
    """Extrae (src_ip, sport, dst_ip, dport, seq, payload) de un paquete L2/L3."""
    ip_off = None
    if linktype == 1:  # Ethernet
        if len(pkt) < 14:
            return None
        eth_type = struct.unpack("!H", pkt[12:14])[0]
        if eth_type == 0x0800:
            ip_off = 14
        elif eth_type == 0x8100 and len(pkt) >= 18 and struct.unpack("!H", pkt[16:18])[0] == 0x0800:
            ip_off = 18
    elif linktype == 113:  # Linux SLL
        if len(pkt) >= 16 and struct.unpack("!H", pkt[14:16])[0] == 0x0800:
            ip_off = 16
    elif linktype == 0:  # BSD loopback
        if len(pkt) >= 4 and struct.unpack("<I", pkt[0:4])[0] == 2:
            ip_off = 4
    elif linktype in (12, 101):  # Raw IP
        ip_off = 0
    else:
        # Fallback heuristico
        if len(pkt) >= 14 and struct.unpack("!H", pkt[12:14])[0] == 0x0800:
            ip_off = 14
        elif len(pkt) >= 20 and (pkt[0] >> 4) == 4:
            ip_off = 0

    if ip_off is None or len(pkt) < ip_off + 20:
        return None
    if (pkt[ip_off] >> 4) != 4:
        return None
    ihl = (pkt[ip_off] & 0x0F) * 4
    if pkt[ip_off + 9] != 6:  # TCP
        return None
    tot_len = struct.unpack("!H", pkt[ip_off + 2 : ip_off + 4])[0]
    if tot_len == 0:
        tot_len = len(pkt) - ip_off
    src = ".".join(str(b) for b in pkt[ip_off + 12 : ip_off + 16])
    dst = ".".join(str(b) for b in pkt[ip_off + 16 : ip_off + 20])
    tcp_off = ip_off + ihl
    if len(pkt) < tcp_off + 20:
        return None
    sport, dport, seq = struct.unpack("!HHI", pkt[tcp_off : tcp_off + 8])
    data_off = (pkt[tcp_off + 12] >> 4) * 4
    payload = pkt[tcp_off + data_off : ip_off + tot_len]
    if not payload:
        return None
    return (src, sport, dst, dport, seq, payload)


def read_pcap_streams(pcap_path):
    """Lee un archivo .pcap o .pcapng y reensambla streams TCP."""
    with open(pcap_path, "rb") as f:
        data = f.read()
    if len(data) < 24:
        return {}

    magic_le = struct.unpack("<I", data[:4])[0]
    streams = defaultdict(list)

    if magic_le in (0xA1B2C3D4, 0xD4C3B2A1, 0xA1B23C4D, 0x4D3CB2A1):
        endian = "<" if magic_le in (0xA1B2C3D4, 0xA1B23C4D) else ">"
        linktype = struct.unpack(endian + "I", data[20:24])[0]
        off = 24
        while off + 16 <= len(data):
            _, _, incl_len, _ = struct.unpack(endian + "IIII", data[off : off + 16])
            off += 16
            pkt = data[off : off + incl_len]
            off += incl_len
            res = extract_ip_tcp(pkt, linktype)
            if res:
                src, sport, dst, dport, seq, payload = res
                streams[(src, sport, dst, dport)].append((seq, payload))
    elif magic_le == 0x0A0D0D0A:
        # PCAPNG
        off = 0
        if_linktypes = []
        while off + 8 <= len(data):
            btype, blen = struct.unpack("<II", data[off : off + 8])
            if blen < 12 or off + blen > len(data):
                break
            if btype == 1 and blen >= 16:  # IDB
                lt = struct.unpack("<H", data[off + 8 : off + 10])[0]
                if_linktypes.append(lt)
            elif btype == 6 and blen >= 32:  # EPB
                iface_id = struct.unpack("<I", data[off + 8 : off + 12])[0]
                cap_len = struct.unpack("<I", data[off + 20 : off + 24])[0]
                lt = if_linktypes[iface_id] if iface_id < len(if_linktypes) else 1
                pkt = data[off + 28 : off + 28 + cap_len]
                res = extract_ip_tcp(pkt, lt)
                if res:
                    src, sport, dst, dport, seq, payload = res
                    streams[(src, sport, dst, dport)].append((seq, payload))
            off += blen
    else:
        raise ValueError(f"Formato no soportado en {pcap_path} (magic=0x{magic_le:08X})")

    reassembled = {}
    for key, segs in streams.items():
        segs.sort(key=lambda x: x[0])
        buf = bytearray()
        next_seq = None
        for seq, payload in segs:
            if next_seq is None:
                buf.extend(payload)
                next_seq = (seq + len(payload)) & 0xFFFFFFFF
                continue
            # Manejo basico de retransmisiones / solapamientos
            diff = (seq - next_seq) & 0xFFFFFFFF
            if diff == 0:
                buf.extend(payload)
                next_seq = (next_seq + len(payload)) & 0xFFFFFFFF
            elif diff > 0x80000000:
                overlap = 0x100000000 - diff
                if overlap < len(payload):
                    buf.extend(payload[overlap:])
                    next_seq = (seq + len(payload)) & 0xFFFFFFFF
            else:
                # Hueco en captura
                buf.extend(payload)
                next_seq = (seq + len(payload)) & 0xFFFFFFFF
        reassembled[key] = bytes(buf)
    return reassembled


def decode_s2c_frames(buf):
    """Decodifica framing S2C de Fiesta: 1B len (o 0x00 + 2B LE len) + payload."""
    frames = []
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
        if length == 0 or pos + length > n:
            break
        frames.append(buf[pos : pos + length])
        pos += length
    return frames


def wire_dir_to_direct(wire_dir):
    """Convierte coord.dir del wire (0..179 = direct/2) a grados (-180..180)."""
    deg = int(wire_dir) * 2
    if deg > 180:
        deg -= 360
    return deg


def parse_regenmob_entry(entry):
    """Parsea una entrada de PROTO_NC_BRIEFINFO_REGENMOB_CMD / MOB_CMD (149B clasico o 187B NA2026)."""
    if len(entry) < 27:
        return None
    handle, mode, mobid, x, y, wire_dir, flagstate = struct.unpack("<HBHIIBB", entry[:15])
    gate = ""
    if flagstate == 1:
        gate = entry[15:27].split(b"\x00", 1)[0].decode("latin1", errors="ignore").strip()
    return {
        "handle": handle,
        "mode": mode,
        "mobid": mobid,
        "x": x,
        "y": y,
        "wire_dir": wire_dir,
        "direct": wire_dir_to_direct(wire_dir),
        "flagstate": flagstate,
        "gate": gate,
        "entry_size": len(entry),
    }


def cluster_mobs(mob_entries, map_name, cluster_radius=600):
    """Agrupa mobs por mobName + cercania espacial para generar MobRegen/<Map>.json."""
    by_name = defaultdict(list)
    for m in mob_entries:
        by_name[m["mobName"]].append(m)

    regen = {}
    group_idx = 1
    for mob_name in sorted(by_name.keys()):
        pts = list(by_name[mob_name])
        clusters = []
        while pts:
            seed = pts.pop(0)
            cluster = [seed]
            changed = True
            while changed:
                changed = False
                rem = []
                for p in pts:
                    if any(math.hypot(p["x"] - c["x"], p["y"] - c["y"]) <= cluster_radius for c in cluster):
                        cluster.append(p)
                        changed = True
                    else:
                        rem.append(p)
                pts = rem
            clusters.append(cluster)

        for cl in clusters:
            xs = [c["x"] for c in cl]
            ys = [c["y"] for c in cl]
            min_x, max_x = min(xs), max(xs)
            min_y, max_y = min(ys), max(ys)
            center_x = (min_x + max_x) // 2
            center_y = (min_y + max_y) // 2
            width = max(100, max_x - min_x + 100)
            height = max(100, max_y - min_y + 100)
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
                        "count": len(cl),
                        "kill_num": 0,
                        "reg_standard": 20,
                        "reg_min": 18,
                        "reg_max": 22,
                        "deltas": [-2, -1, 0, 1, 2],
                        "delta_secs": [5, 8, 10, 13],
                        "enabled": True,
                    }
                ],
            }
    return regen


def main():
    parser = argparse.ArgumentParser(
        description="Extrae NPCs, portales y Mobs de capturas .pcap/.pcapng de Fiesta Online hacia JSON de XelionCore."
    )
    parser.add_argument("pcaps", nargs="+", help="Uno o mas archivos .pcap / .pcapng del mismo mapa")
    parser.add_argument("--map", required=True, help="Codigo del mapa (ej: Rou, Eld, Ade, etc.)")
    parser.add_argument(
        "--mobinfo",
        default="data/MobInfo.shn",
        help="Ruta a MobInfo.shn principal (ej: fiesta-10.7.2/ressystem/MobInfo.shn)",
    )
    parser.add_argument(
        "--fallback-mobinfo",
        default="data/MobInfo.shn",
        help="Ruta a MobInfo.shn de respaldo si algun ID no aparece en --mobinfo",
    )
    parser.add_argument(
        "--npc-maps-dir",
        default="data/World/NPC/Maps",
        help="Directorio existente de NPC/Maps para heredar role/roleArg/menu conocidos",
    )
    parser.add_argument("--server-ip", default="", help="Filtrar por IP de servidor (opcional)")
    parser.add_argument("--zone-port", type=int, default=0, help="Filtrar por puerto TCP del Zone (opcional, ej: 9320)")
    parser.add_argument("--cluster-radius", type=int, default=600, help="Radio de agrupamiento de MobRegen (default: 600)")
    parser.add_argument("--out-npc", default="", help="Escribir JSON de NPCs en esta ruta (ej: data/World/NPC/Maps/<Map>.json)")
    parser.add_argument("--out-mobregen", default="", help="Escribir JSON de MobRegen en esta ruta (ej: data/MobRegen/<Map>.json)")
    parser.add_argument("--out-raw", default="", help="Escribir dump JSON crudo de todas las entidades extraidas")
    args = parser.parse_args()

    mobinfo = {}
    if args.fallback_mobinfo and os.path.exists(args.fallback_mobinfo):
        mobinfo.update(read_shn_mobinfo(args.fallback_mobinfo))
    if args.mobinfo and os.path.exists(args.mobinfo):
        mobinfo.update(read_shn_mobinfo(args.mobinfo))
    if not mobinfo:
        print("[WARN] No se cargo ningun MobInfo.shn; los nombres quedaran como Mob_<ID>.", file=sys.stderr)

    known_roles = load_known_npc_roles(args.npc_maps_dir)

    # Deduplicacion por (sesion_pcap, handle) y luego por (mobid, x, y, gate) para NPCs/Gates
    all_entities = []
    seen_session_handles = set()
    spawns = []

    for pcap_idx, pcap_path in enumerate(args.pcaps):
        streams = read_pcap_streams(pcap_path)
        for (src, sport, dst, dport), buf in streams.items():
            if args.server_ip and src != args.server_ip:
                continue
            if args.zone_port and sport != args.zone_port:
                continue
            frames = decode_s2c_frames(buf)
            for frame in frames:
                if len(frame) < 2:
                    continue
                op = struct.unpack("<H", frame[:2])[0]
                if op == PROTO_NC_MAP_LOGIN_ACK and len(frame) >= 12:
                    # En NA2026 (244B) las coords de spawn estan en los ultimos 8 bytes
                    sx, sy = struct.unpack("<II", frame[-8:])
                    if 0 < sx < 100000 and 0 < sy < 100000:
                        spawns.append({"pcap": os.path.basename(pcap_path), "src": f"{src}:{sport}", "x": sx, "y": sy})
                elif op == PROTO_NC_BRIEFINFO_MOB_CMD and len(frame) >= 3:
                    cnt = frame[2]
                    rem = len(frame) - 3
                    if cnt > 0 and rem % cnt == 0:
                        esz = rem // cnt
                        if esz >= 27:
                            for i in range(cnt):
                                parsed = parse_regenmob_entry(frame[3 + i * esz : 3 + (i + 1) * esz])
                                if parsed:
                                    k = (pcap_idx, src, sport, parsed["handle"])
                                    if k not in seen_session_handles:
                                        seen_session_handles.add(k)
                                        all_entities.append(parsed)
                elif op == PROTO_NC_BRIEFINFO_REGENMOB_CMD and len(frame) >= 29:
                    parsed = parse_regenmob_entry(frame[2:])
                    if parsed:
                        k = (pcap_idx, src, sport, parsed["handle"])
                        if k not in seen_session_handles:
                            seen_session_handles.add(k)
                            all_entities.append(parsed)

    # Clasificar en NPCs/Gates vs Mobs
    npcs = []
    mobs = []
    seen_npcs = set()
    gates = []

    for e in all_entities:
        info = mobinfo.get(e["mobid"], {})
        mob_name = info.get("inxName", f"Mob_{e['mobid']}")
        is_npc = info.get("isNPC", False) or bool(e["gate"])
        e["mobName"] = mob_name
        e["isNPC"] = is_npc

        if is_npc:
            dedup_key = (mob_name, e["x"], e["y"], e["gate"])
            if dedup_key in seen_npcs:
                continue
            seen_npcs.add(dedup_key)

            if e["gate"]:
                role = "Gate"
                role_arg = e["gate"]
                menu = 0
                gates.append(e)
            elif mob_name in known_roles:
                role = known_roles[mob_name]["role"]
                role_arg = known_roles[mob_name]["roleArg"]
                menu = known_roles[mob_name]["menu"]
            else:
                role = "-"
                role_arg = "-"
                menu = 1

            npcs.append(
                {
                    "mobName": mob_name,
                    "map": args.map,
                    "x": e["x"],
                    "y": e["y"],
                    "direct": e["direct"],
                    "menu": menu,
                    "role": role,
                    "roleArg": role_arg,
                    "enabled": True,
                }
            )
        else:
            mobs.append(e)

    npcs.sort(key=lambda n: (n["role"] == "Gate", n["mobName"], n["x"], n["y"]))
    mobregen = cluster_mobs(mobs, args.map, cluster_radius=args.cluster_radius)

    print(f"=== Extraccion mapa '{args.map}' ===")
    print(f"PCAPs analizados : {len(args.pcaps)}")
    print(f"MobInfo cargado  : {len(mobinfo)} filas")
    if spawns:
        for sp in spawns:
            print(f"Spawn 0x1802     : ({sp['x']}, {sp['y']}) [{sp['pcap']} {sp['src']}]")
    print(f"NPCs + Gates     : {len(npcs)} ({len(gates)} portales)")
    print(f"Mobs detectados  : {len(mobs)} (agrupados en {len(mobregen)} zonas de MobRegen)")

    if npcs:
        print("\n--- NPCs / Gates ---")
        for n in npcs:
            print(
                f"  {n['mobName']:28s} pos=({n['x']:5d},{n['y']:5d}) dir={n['direct']:4d} "
                f"role={n['role']:12s} arg={n['roleArg']}"
            )

    if mobregen:
        print("\n--- MobRegen (resumen) ---")
        for gname, g in mobregen.items():
            m0 = g["mobs"][0]
            print(
                f"  {gname:32s} count={m0['count']:3d} center=({g['center_x']:5d},{g['center_y']:5d}) "
                f"box={g['width']}x{g['height']}"
            )

    if args.out_npc:
        os.makedirs(os.path.dirname(os.path.abspath(args.out_npc)), exist_ok=True)
        with open(args.out_npc, "w", encoding="utf-8") as f:
            json.dump(npcs, f, indent=2, ensure_ascii=False)
            f.write("\n")
        print(f"\n[OK] NPCs guardados en: {args.out_npc}")

    if args.out_mobregen:
        os.makedirs(os.path.dirname(os.path.abspath(args.out_mobregen)), exist_ok=True)
        with open(args.out_mobregen, "w", encoding="utf-8") as f:
            json.dump(mobregen, f, indent=2, ensure_ascii=False)
            f.write("\n")
        print(f"[OK] MobRegen guardado en: {args.out_mobregen}")

    if args.out_raw:
        os.makedirs(os.path.dirname(os.path.abspath(args.out_raw)), exist_ok=True)
        with open(args.out_raw, "w", encoding="utf-8") as f:
            json.dump({"map": args.map, "spawns": spawns, "entities": all_entities}, f, indent=2, ensure_ascii=False)
            f.write("\n")
        print(f"[OK] Raw dump guardado en: {args.out_raw}")


if __name__ == "__main__":
    main()
