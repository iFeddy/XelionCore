#!/usr/bin/env python3
"""
audit_dept_fast.py
Pre-flight determinístico de bajo consumo de tokens para auditorías por departamento en XelionCore.

En <1 segundo y 1 sola llamada de terminal extrae:
  1. Esquema binario real de cada .shn del departamento (filas, rowSize, columnas, tipos y tamaños),
     cruzando qué columnas se referencian en los archivos Go objetivo y detectando llamadas Get*("Col")
     a columnas inexistentes.
  2. Cobertura de OpCodes PROTO_NC_<DEPT>_* en pkg/protocol/opcodes.go vs referencias reales en
     pkg/server/zone y pkg/server/world (destacando *_REQ / *_CMD sin referencia).
  3. Mapa de símbolos y Virtual Addresses (0x00......) en re/pdo/Zone.pdb y re/pdo/WorldManager.pdb
     para desensamblar quirúrgicamente con scripts/disasm_pdb_handler.py sin búsquedas a ciegas.

Uso:
  python3 scripts/audit_dept_fast.py \
    --depts NC_WT,NC_CT,NC_COLLECT \
    --shns data/WeaponTitleData.shn,data/CharacterTitleData.shn \
    --go pkg/server/zone/titles_collect.go,pkg/server/zone/minihouse_pet_wt.go
"""

import argparse
import glob
import os
import re
import struct
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

SHN_TYPES = {
    1: "BYTE(1)",
    2: "WORD(2)",
    3: "DWORD(3)",
    4: "QWORD(4)",
    5: "FLOAT(5)",
    6: "FILENAME(6)",
    7: "FILEAUTO(7)",
    8: "REMARK(8)",
    9: "STR(9)",
    10: "STRAUTO(10)",
    11: "INX(11)",
    12: "INXBYTE(12)",
    13: "INXWORD(13)",
    14: "INXDWORD(14)",
    15: "INXQWORD(15)",
    26: "VARSTR(26)",
    29: "PAIR8(29)",
}


def decrypt_shn(buf: bytearray, start_offset: int = 36):
    n = len(buf) - start_offset
    if n <= 0:
        return
    ecx = n - 1
    key = n & 0xFF
    al = key
    while ecx >= 0:
        buf[start_offset + ecx] ^= al
        al = ((ecx & 0xFF) * 11) & 0xFF
        dl = (ecx & 0x0F) + 0x55
        al = al ^ dl ^ key ^ 0xAA
        key = al
        ecx -= 1


def parse_shn_schema(path: Path):
    raw = path.read_bytes()
    if len(raw) < 4:
        return None
    if struct.unpack_from("<H", raw, 0)[0] == 6 and len(raw) >= 684:
        count = struct.unpack_from("<H", raw, 2)[0]
        cols = [
            ("RecordSize", 2, 2),
            ("QuestID", 3, 4),
            ("TotalSize", 3, 4),
            ("HeaderData", 8, 680),
            ("ScriptStart", 10, 0),
            ("ScriptDoing", 10, 0),
            ("ScriptEnd", 10, 0),
        ]
        return {"rows": count, "row_size": 680, "cols": cols, "special": "CQuestData v6"}
    if len(raw) < 52:
        return None
    data_mode = struct.unpack_from("<I", raw, 28)[0]
    buf = bytearray(raw)
    if data_mode == 1:
        decrypt_shn(buf, 36)
    rec_count, row_size, col_count = struct.unpack_from("<III", buf, 40)
    if col_count > 500:
        return None
    cols = []
    off = 52
    for i in range(col_count):
        if off + 56 > len(buf):
            break
        cname = bytes(buf[off : off + 48]).split(b"\x00", 1)[0].decode("latin1", errors="replace").strip()
        ctype, csize = struct.unpack_from("<II", buf, off + 48)
        cols.append((cname or f"<unnamed_{i}>", ctype, csize))
        off += 56
    return {"rows": rec_count, "row_size": row_size, "cols": cols, "special": ""}


def expand_go_paths(spec: str):
    files = []
    for item in [s.strip() for s in spec.split(",") if s.strip()]:
        p = ROOT / item
        if p.is_dir():
            files.extend(sorted(x for x in p.rglob("*.go") if not x.name.endswith("_test.go")))
        elif p.is_file():
            files.append(p)
        else:
            for g in sorted(glob.glob(str(p))):
                gp = Path(g)
                if gp.is_file() and gp.suffix == ".go":
                    files.append(gp)
    seen = set()
    out = []
    for f in files:
        if f not in seen:
            seen.add(f)
            out.append(f)
    return out


def load_all_server_go_text():
    chunks = []
    for sub in ("pkg/server/zone", "pkg/server/world", "pkg/data", "pkg/database", "pkg/script/lua"):
        d = ROOT / sub
        if d.exists():
            for f in d.rglob("*.go"):
                if not f.name.endswith("_test.go"):
                    chunks.append(f.read_text(encoding="utf-8", errors="ignore"))
    return "\n".join(chunks)


def load_pdb_dept_symbols(pdb_path: Path, depts: list[str]):
    if not pdb_path.exists():
        return []
    data = pdb_path.read_bytes()
    low_depts = [d.lower() for d in depts]
    hits = []
    pos = 0
    while True:
        idx = data.find(b"\x0e\x11", pos)
        if idx == -1:
            break
        if idx >= 2:
            reclen = struct.unpack_from("<H", data, idx - 2)[0]
            if reclen >= 10:
                _flags, off, seg = struct.unpack_from("<IIH", data, idx + 2)
                name_end = data.find(b"\x00", idx + 12)
                if name_end != -1 and name_end <= idx + reclen and seg == 1:
                    raw_name = data[idx + 12 : name_end].decode("latin1", errors="ignore")
                    clean = raw_name.split("@")[0].lstrip("?_")
                    low = clean.lower()
                    if any(d in low for d in low_depts):
                        va = 0x00401000 + off
                        hits.append((va, clean))
        pos = idx + 2
    seen = set()
    uniq = []
    for va, clean in sorted(hits):
        if (va, clean) not in seen:
            seen.add((va, clean))
            uniq.append((va, clean))
    return uniq


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--depts", default="", help="Prefijos NC_ separados por coma (ej. NC_QUEST,NC_MENU)")
    ap.add_argument("--shns", default="", help="Rutas data/*.shn separadas por coma")
    ap.add_argument("--go", default="", help="Archivos o carpetas Go objetivo separados por coma")
    ap.add_argument("--max-pdb", type=int, default=80, help="Máximo de símbolos PDB a imprimir por archivo")
    args = ap.parse_args()

    depts = [d.strip() for d in args.depts.split(",") if d.strip()]
    shn_paths = [s.strip() for s in args.shns.split(",") if s.strip()]
    go_files = expand_go_paths(args.go)

    target_go_text = "\n".join(f.read_text(encoding="utf-8", errors="ignore") for f in go_files)
    all_go_text = load_all_server_go_text()

    audited_txt = (ROOT / "docs" / "shn_auditados.txt").read_text(encoding="utf-8", errors="ignore") if (ROOT / "docs" / "shn_auditados.txt").exists() else ""

    print("=== 1. ARCHIVOS GO OBJETIVO (Líneas) ===")
    for f in go_files:
        lc = f.read_text(encoding="utf-8", errors="ignore").count("\n") + 1
        print(f"  {f.relative_to(ROOT)} ({lc} líneas)")

    if shn_paths:
        print("\n=== 2. COBERTURA BINARIA DE TABLAS .SHN ===")
        all_known_cols = set()
        for sp in shn_paths:
            p = ROOT / sp
            if not p.exists():
                print(f"  [FALTA EN DISCO] {sp}")
                continue
            info = parse_shn_schema(p)
            if not info:
                print(f"  [ERROR PARSEO] {sp}")
                continue
            base = p.name
            loaded = base.lower() in all_go_text.lower()
            in_audit = sp in audited_txt
            cols = info["cols"]
            for cname, _, _ in cols:
                all_known_cols.add(cname)

            used_target = []
            used_elsewhere = []
            unused = []
            for idx, (cname, ctype, csize) in enumerate(cols):
                tlabel = f"{cname}:{SHN_TYPES.get(ctype, str(ctype))}[{csize}B]"
                pat = f'"{cname}"'
                if pat in target_go_text or re.search(rf"\b{re.escape(cname)}\b", target_go_text):
                    used_target.append(tlabel)
                elif pat in all_go_text:
                    used_elsewhere.append(tlabel)
                else:
                    unused.append(f"#{idx}:{tlabel}")

            pos_calls = len(re.findall(r"Get(?:String|Int|Uint\d*|Float|Bytes)At\(", target_go_text))
            status = "AUDITADO" if in_audit else "PENDIENTE"
            print(
                f"  * {sp}: {info['rows']} filas | {info['row_size']}B | {len(cols)} cols | "
                f"cargadoGo={loaded} | {status}"
            )
            if unused:
                pos_note = f" (ojo: hay {pos_calls} llamadas Get*At posicionales en Go objetivo)" if pos_calls else ""
                print(f"    - Cols sin match literal en Go ({len(unused)}/{len(cols)}){pos_note}: {', '.join(unused)}")
            else:
                print(f"    - {len(cols)}/{len(cols)} columnas referenciadas en Go.")

        # Listar columnas leídas vía Get*("...") en los Go objetivo que no están en los --shns pasados
        # (útil para detectar typos o identificar qué otra tabla compartida lee ese archivo Go)
        get_calls = sorted(
            set(
                re.findall(
                    r'\.(?:GetString|GetInt|GetUint\d*|GetFloat|GetBytes|ColumnIndex)\("([^"]+)"\)',
                    target_go_text,
                )
            )
        )
        external_or_typo = [c for c in get_calls if c not in all_known_cols]
        if external_or_typo:
            print(
                f"\n  [INFO] Get*(\"...\") en Go objetivo fuera de estos --shns ({len(external_or_typo)} — verificar si son de otra tabla en ese archivo o typo): "
                f"{external_or_typo[:30]}"
            )
        elif get_calls:
            print(f"\n  [OK] Las {len(get_calls)} columnas leídas vía Get*(\"...\") pertenecen 100% a los --shns listados.")

    if depts:
        print("\n=== 3. COBERTURA DE OPCODES POR DEPARTAMENTO ===")
        opcodes_file = (ROOT / "pkg" / "protocol" / "opcodes.go").read_text(encoding="utf-8", errors="ignore")
        op_pat = re.compile(r"^\s*(PROTO_(?:[A-Z0-9_]+))\s+uint16\s*=.*?//\s*(0x[0-9A-Fa-f]+)", re.M)
        all_ops = op_pat.findall(opcodes_file)
        dept_aliases = {
            "NC_DICE_TAISAI": ["NC_DICE_TAISAI", "NC_DICE"],
            "NC_SCENARIO": ["NC_SCENARIO", "NC_SCRIPT"],
        }
        sub_depts = {
            "NC_CHAR": ("PROTO_NC_CHAR_OPTION_", "PROTO_NC_CHARSAVE_", "PROTO_NC_CHARGED_"),
            "NC_GUILD": ("PROTO_NC_GUILD_ACADEMY_",),
            "NC_CHAT": ("PROTO_NC_CHAT_RESTRICT_",),
            "NC_USER": ("PROTO_NC_USER_CONNECTION_",),
        }
        for d in depts:
            aliases = dept_aliases.get(d, [d])
            excl = sub_depts.get(d, ())
            d_ops = [
                (name, hx)
                for name, hx in all_ops
                if any(name.startswith(f"PROTO_{a}_") for a in aliases)
                and not any(name.startswith(ex) for ex in excl)
            ]
            unreferenced_c2s = []
            referenced = 0
            for name, hx in d_ops:
                if name in all_go_text:
                    referenced += 1
                elif name.endswith(("_REQ", "_CMD")) and "_DB_" not in name and "_WMS_" not in name:
                    unreferenced_c2s.append(f"{name}({hx})")
            print(f"  * {d}: {len(d_ops)} opcodes definidos | {referenced} referenciados en server Go")
            if unreferenced_c2s:
                print(f"    - C2S (_REQ/_CMD) sin referencia directa ({len(unreferenced_c2s)}): {', '.join(unreferenced_c2s[:25])}")

        print("\n=== 4. SÍMBOLOS HANDLER EN PDB (Para disasm_pdb_handler.py) ===")
        pdb_terms = []
        for d in depts:
            pdb_terms.extend(dept_aliases.get(d, [d]))
        for label, pdb_rel in (("zone", "re/pdo/Zone.pdb"), ("world", "re/pdo/WorldManager.pdb")):
            syms = load_pdb_dept_symbols(ROOT / pdb_rel, pdb_terms)
            if not syms:
                continue
            print(f"  * {pdb_rel} ({len(syms)} símbolos para {','.join(depts)}; mostrando hasta {args.max_pdb}):")
            for va, clean in syms[: args.max_pdb]:
                print(f"    0x{va:08X}  {clean}")


if __name__ == "__main__":
    main()
