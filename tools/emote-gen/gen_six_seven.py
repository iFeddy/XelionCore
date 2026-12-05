#!/usr/bin/env python3
"""
Generador de la animación procedural Gamebryo 20.0.0.4 'Six Seven (6-7)' (Dance 6)
para Fiesta Online (Fighter-m), y registrador en fighter-m.kfm + ActionViewInfo.shn.
"""

import math
import os
import shutil
import struct

EVENT_CODE = 803500
SEQ_NAME = "Emotion_ActDance6"

REPO_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
ASTRA_ROOT = os.path.abspath(os.path.join(REPO_ROOT, "..", "AstraClient"))
RESCHAR_ROOT = os.path.join(ASTRA_ROOT, "reschar")

# Todas las clases/géneros jugables: (carpeta, kfm, prefijo_kf)
PLAYER_CLASSES = [
    ("Fighter-m",  "fighter-m.kfm",  "Fig-m"),
    ("Fighter-f",  "fighter-f.kfm",  "Fig-f"),
    ("Cleric-m",   "Cleric-m.kfm",   "Cle-m"),
    ("Cleric-f",   "Cleric-f.kfm",   "Cle-f"),
    ("Archer-m",   "Archer-m.kfm",   "Arc-m"),
    ("Archer-f",   "Archer-f.kfm",   "Arc-f"),
    ("Mage-m",     "Mage-m.kfm",     "Mag-m"),
    ("Mage-f",     "Mage-f.kfm",     "Mag-f"),
    ("Joker-m",    "Joker-m.kfm",    "Joker-m"),
    ("Joker-f",    "Joker-f.kfm",    "Joker-f"),
    ("Sentinel-m", "Sentinel-m.kfm", "Sentinel-m"),
    ("Sentinel-f", "Sentinel-f.kfm", "Sentinel-f"),
]

SHN_PATHS = [
    os.path.join(REPO_ROOT, "bin", "Client", "ressystem", "ActionViewInfo.shn"),
    os.path.join(ASTRA_ROOT, "ressystem", "ActionViewInfo.shn"),
    os.path.join(REPO_ROOT, "data", "View", "ActionViewInfo.shn"),
    os.path.join(REPO_ROOT, "data", "ActionViewInfo.shn"),
]


# ---------------------------------------------------------------------------
# Matemática de Quaternions (w, x, y, z)
# ---------------------------------------------------------------------------
def q_norm(q):
    w, x, y, z = q
    l = math.sqrt(w*w + x*x + y*y + z*z)
    if l < 1e-8:
        return (1.0, 0.0, 0.0, 0.0)
    return (w/l, x/l, y/l, z/l)


def q_mul(a, b):
    aw, ax, ay, az = a
    bw, bx, by, bz = b
    return q_norm((
        aw*bw - ax*bx - ay*by - az*bz,
        aw*bx + ax*bw + ay*bz - az*by,
        aw*by - ax*bz + ay*bw + az*bx,
        aw*bz + ax*by - ay*bx + az*bw,
    ))


def q_axis_angle(ax, ay, az, deg):
    rad = math.radians(deg) * 0.5
    s = math.sin(rad)
    l = math.sqrt(ax*ax + ay*ay + az*az)
    return (math.cos(rad), ax/l*s, ay/l*s, az/l*s)


def q_euler_xyz(rx_deg, ry_deg, rz_deg):
    qx = q_axis_angle(1, 0, 0, rx_deg)
    qy = q_axis_angle(0, 1, 0, ry_deg)
    qz = q_axis_angle(0, 0, 1, rz_deg)
    return q_mul(q_mul(qz, qy), qx)


# ---------------------------------------------------------------------------
# 1. Leer pose base de los 64 huesos desde Fig-m_Bip01_Emotion_ActStand.kf
# ---------------------------------------------------------------------------
def parse_stand_kf(path):
    with open(path, "rb") as f:
        kf = f.read()
    nl = kf.index(b"\n")
    ver, endian, user_ver, num_blocks = struct.unpack("<IBII", kf[nl+1:nl+14])
    off = nl + 14
    num_types = struct.unpack("<H", kf[off:off+2])[0]; off += 2
    types = []
    for _ in range(num_types):
        sl = struct.unpack("<I", kf[off:off+4])[0]; off += 4
        types.append(kf[off:off+sl].decode("latin1")); off += sl
    btype_idx = [struct.unpack("<H", kf[off+i*2:off+i*2+2])[0] for i in range(num_blocks)]
    off += num_blocks * 2
    btypes = [types[i] for i in btype_idx]
    off += 4  # num_groups

    blocks = []
    for bt in btypes:
        if bt == "NiControllerSequence":
            sl = struct.unpack("<I", kf[off:off+4])[0]; off += 4
            name = kf[off:off+sl].decode("latin1"); off += sl
            nc, ag = struct.unpack("<II", kf[off:off+8]); off += 8
            ctrls = [struct.unpack("<iiiiiiii", kf[off+i*32:off+(i+1)*32]) for i in range(nc)]
            off += nc * 32
            w, tk, cyc, freq, st, et, mgr = struct.unpack("<fiIfffi", kf[off:off+28]); off += 28
            sl = struct.unpack("<I", kf[off:off+4])[0]; off += 4
            accum = kf[off:off+sl].decode("latin1"); off += sl
            off += 4  # notes
            blocks.append((bt, {"ctrls": ctrls, "accum": accum}))
        elif bt == "NiStringPalette":
            sl = struct.unpack("<I", kf[off:off+4])[0]; off += 4
            pal = kf[off:off+sl]; off += sl + 4
            blocks.append((bt, pal))
        elif bt == "NiTextKeyExtraData":
            sl = struct.unpack("<I", kf[off:off+4])[0]; off += 4 + sl
            nk = struct.unpack("<I", kf[off:off+4])[0]; off += 4
            for _ in range(nk):
                off += 4; sl = struct.unpack("<I", kf[off:off+4])[0]; off += 4 + sl
            blocks.append((bt, None))
        elif bt == "NiTransformInterpolator":
            tx, ty, tz, rw, rx, ry, rz, sc, data_ref = struct.unpack("<ffffffffi", kf[off:off+36]); off += 36
            blocks.append((bt, {"t": (tx, ty, tz), "r": (rw, rx, ry, rz), "s": sc, "data": data_ref}))
        elif bt == "NiBSplineCompTransformInterpolator":
            st, et, sdata, bdata = struct.unpack("<ffii", kf[off:off+16]); off += 16
            tx, ty, tz, rw, rx, ry, rz, sc = struct.unpack("<ffffffff", kf[off:off+32]); off += 32
            toff, roff, soff = struct.unpack("<iii", kf[off:off+12]); off += 12
            tb, th, rb, rh, sb, sh = struct.unpack("<ffffff", kf[off:off+24]); off += 24
            blocks.append((bt, {
                "t": (tx, ty, tz), "r": (rw, rx, ry, rz), "s": sc,
                "toff": toff, "roff": roff, "soff": soff,
                "tb": tb, "th": th, "rb": rb, "rh": rh, "sb": sb, "sh": sh,
                "sdata": sdata, "bdata": bdata,
            }))
        elif bt == "NiBSplineData":
            nf = struct.unpack("<I", kf[off:off+4])[0]; off += 4 + nf*4
            nc = struct.unpack("<I", kf[off:off+4])[0]; off += 4
            cc = struct.unpack(f"<{nc}h", kf[off:off+nc*2]); off += nc * 2
            blocks.append((bt, cc))
        elif bt == "NiBSplineBasisData":
            ncp = struct.unpack("<I", kf[off:off+4])[0]; off += 4
            blocks.append((bt, ncp))
        elif bt == "NiTransformData":
            nr = struct.unpack("<I", kf[off:off+4])[0]; off += 4
            r_last = None
            if nr > 0:
                rt = struct.unpack("<I", kf[off:off+4])[0]; off += 4
                if rt == 4:  # XYZ_ROTATION_KEY
                    for _ in range(3):
                        nk = struct.unpack("<I", kf[off:off+4])[0]; off += 4
                        if nk > 0:
                            kt = struct.unpack("<I", kf[off:off+4])[0]; off += 4
                            ksize = 8 if kt == 1 else (16 if kt == 2 else 20)
                            off += nk * ksize
                else:
                    ksize = 20 if rt in (1, 2) else 32
                    if rt == 1:
                        r_last = struct.unpack("<fffff", kf[off+(nr-1)*20:off+nr*20])[1:]
                    off += nr * ksize
            nt = struct.unpack("<I", kf[off:off+4])[0]; off += 4
            t_last = None
            if nt > 0:
                tt = struct.unpack("<I", kf[off:off+4])[0]; off += 4
                ksize = 16 if tt == 1 else (40 if tt == 2 else 28)
                if tt == 1:
                    t_last = struct.unpack("<ffff", kf[off+(nt-1)*16:off+nt*16])[1:]
                off += nt * ksize
            ns = struct.unpack("<I", kf[off:off+4])[0]; off += 4
            if ns > 0:
                st_ = struct.unpack("<I", kf[off:off+4])[0]; off += 4
                ksize = 8 if st_ == 1 else (16 if st_ == 2 else 20)
                off += ns * ksize
            blocks.append((bt, {"r_last": r_last, "t_last": t_last}))

    pal = blocks[2][1]
    def pstr(o):
        return pal[o:pal.index(b"\x00", o)].decode("latin1")

    bones = []
    for ctrl in blocks[0][1]["ctrls"]:
        iref, _, _, noff, _, _, _, _ = ctrl
        bname = pstr(noff)
        bt, bd = blocks[iref]
        t = bd["t"]
        r = bd["r"]
        s = bd["s"]
        if bt == "NiBSplineCompTransformInterpolator":
            cc = blocks[bd["sdata"]][1]
            ncp = blocks[bd["bdata"]][1]
            # Último control point = pose final de pie (ActStand termina parado!)
            if 0 <= bd["roff"] and bd["roff"] + ncp * 4 <= len(cc):
                ro = bd["roff"] + (ncp - 1) * 4
                r = q_norm(tuple(bd["rb"] + (cc[ro+i] / 32767.0) * bd["rh"] for i in range(4)))
            if 0 <= bd["toff"] and bd["toff"] + ncp * 3 <= len(cc):
                to = bd["toff"] + (ncp - 1) * 3
                t = tuple(bd["tb"] + (cc[to+i] / 32767.0) * bd["th"] for i in range(3))
        elif bt == "NiTransformInterpolator" and bd["data"] != -1:
            td = blocks[bd["data"]][1]
            if td["r_last"] is not None:
                r = q_norm(td["r_last"])
            if td["t_last"] is not None:
                t = td["t_last"]
        # Reemplazar sentinelas invalidos de Gamebryo (-3.4028235e+38) por valores seguros
        if abs(t[0]) > 1e20:
            t = (0.0, 0.0, 0.0)
        if abs(r[0]) > 1e20:
            r = (1.0, 0.0, 0.0, 0.0)
        if abs(s) > 1e20 or s <= 0.0:
            s = 1.0
        bones.append({"name": bname, "t": t, "r": r, "s": s})

    return bones, blocks[0][1]["accum"]


# ---------------------------------------------------------------------------
# 2. Coreografía procedural "Six Seven (6-7)" en loop suave
# ---------------------------------------------------------------------------
def six_seven_delta(bone_name, phase):
    """
    Devuelve delta de rotación local (rx, ry, rz) en grados para cada hueso
    en fase [0, 2*pi). phase=0 y phase=2*pi son idénticos (loop perfecto).
    Verificado in-game:
      - UpperArm/ForeArm Y = horizontal (0 para mantener brazos al frente)
      - UpperArm/ForeArm Z = vertical (arriba/abajo), contrafase +s1 (L) vs -s1 (R)
    """
    s1 = math.sin(phase)        # oscilación principal alternada ("6 ... 7 ...")
    c2 = math.cos(2.0 * phase)  # doble frecuencia para el leve rebote en cada pulso

    # Brazos (UpperArm): fijos al frente (Y sin oscilar), subiendo/bajando alternadamente en Z
    if bone_name == "Bip01 L UpperArm":
        return (10.0, 0.0, -25.0 + 22.0 * s1)
    if bone_name == "Bip01 R UpperArm":
        return (-10.0, 0.0, -25.0 - 22.0 * s1)

    # Antebrazos (ForeArm): codos flexionados ~75° hacia adelante + bombeo vertical alternado en Z
    # Signo de X invertido (-95 en L, +95 en R) para girar las palmas hacia ARRIBA
    if bone_name == "Bip01 L ForeArm":
        return (-95.0, 0.0, -75.0 + 24.0 * s1)
    if bone_name == "Bip01 R ForeArm":
        return (95.0, 0.0, -75.0 - 24.0 * s1)

    # Manos (Hand): palmas mirando hacia arriba con leve vaivén vertical alternado en Z
    if bone_name == "Bip01 L Hand":
        return (-30.0, 0.0, 14.0 * s1)
    if bone_name == "Bip01 R Hand":
        return (30.0, 0.0, -14.0 * s1)

    # Piernas (Thigh/Calf): postura un poco abierta con leve flexión relajada
    if bone_name == "Bip01 L Thigh":
        return (0.0, 12.0, -8.0 + 2.0 * c2)
    if bone_name == "Bip01 R Thigh":
        return (0.0, -12.0, -8.0 + 2.0 * c2)
    if bone_name == "Bip01 L Calf":
        return (0.0, 0.0, 14.0 - 3.0 * c2)
    if bone_name == "Bip01 R Calf":
        return (0.0, 0.0, 14.0 - 3.0 * c2)

    # Torso: leve balanceo lateral y pulso rítmico
    if bone_name == "Bip01 Spine1":
        return (0.0, 4.0 * s1, 2.5 * c2)
    if bone_name == "Bip01 Spine2":
        return (0.0, 3.0 * s1, 2.0 * c2)

    # Cabeza: inclinación simpática siguiendo las manos + asentimiento suave
    if bone_name == "Bip01 Head":
        return (0.0, 6.0 * s1, 4.0 * c2)

    return None


def write_six_seven_kf(out_path, bones, accum_root):
    duration = 0.75  # 1 ciclo completo de 6-7 más ágil y rítmico (~160 BPM)
    num_frames = 25  # frame 0 == frame 24 (loop perfecto)
    times = [duration * i / (num_frames - 1) for i in range(num_frames)]

    # Construir NiStringPalette
    pal_buf = bytearray()
    pal_offsets = {}
    def add_pal(s):
        if s not in pal_offsets:
            pal_offsets[s] = len(pal_buf)
            pal_buf.extend(s.encode("latin1") + b"\x00")
        return pal_offsets[s]

    ctrl_type_off = add_pal("NiTransformController")
    bone_name_offs = [add_pal(b["name"]) for b in bones]

    # Bloques:
    # 0: NiControllerSequence
    # 1: NiStringPalette
    # 2: NiTextKeyExtraData
    # Luego para cada hueso: NiTransformInterpolator (+ NiTransformData si está animado)
    block_types_list = [
        "NiControllerSequence",
        "NiStringPalette",
        "NiTextKeyExtraData",
        "NiTransformInterpolator",
        "NiTransformData",
    ]
    type_to_idx = {t: i for i, t in enumerate(block_types_list)}

    block_type_indices = [
        type_to_idx["NiControllerSequence"],
        type_to_idx["NiStringPalette"],
        type_to_idx["NiTextKeyExtraData"],
    ]
    block_payloads = [None, None, None]  # se rellenan abajo

    ctrl_blocks = []
    for i, b in enumerate(bones):
        interp_idx = len(block_payloads)
        animated = six_seven_delta(b["name"], 0.0) is not None
        data_idx = -1

        if animated:
            data_idx = interp_idx + 1
            # Generar keyframes de rotación (LINEAR_KEY = 1)
            rot_keys = bytearray()
            prev_q = None
            for t in times:
                phase = 2.0 * math.pi * (t / duration)
                dx, dy, dz = six_seven_delta(b["name"], phase)
                dq = q_euler_xyz(dx, dy, dz)
                q = q_mul(b["r"], dq)
                # Asegurar continuidad del hemisferio del quaternion (evita flip de 360°)
                if prev_q is not None:
                    dot = sum(a*c for a, c in zip(prev_q, q))
                    if dot < 0.0:
                        q = (-q[0], -q[1], -q[2], -q[3])
                prev_q = q
                rot_keys.extend(struct.pack("<fffff", t, q[0], q[1], q[2], q[3]))

            # NiTransformData: nr, rot_type=1, keys, nt=0, ns=0
            td_buf = bytearray()
            td_buf.extend(struct.pack("<II", len(times), 1))
            td_buf.extend(rot_keys)
            td_buf.extend(struct.pack("<II", 0, 0))

            # NiTransformInterpolator
            ti_buf = struct.pack(
                "<ffffffffi",
                b["t"][0], b["t"][1], b["t"][2],
                b["r"][0], b["r"][1], b["r"][2], b["r"][3],
                b["s"], data_idx,
            )
            block_type_indices.append(type_to_idx["NiTransformInterpolator"])
            block_payloads.append(ti_buf)
            block_type_indices.append(type_to_idx["NiTransformData"])
            block_payloads.append(bytes(td_buf))
        else:
            ti_buf = struct.pack(
                "<ffffffffi",
                b["t"][0], b["t"][1], b["t"][2],
                b["r"][0], b["r"][1], b["r"][2], b["r"][3],
                b["s"], -1,
            )
            block_type_indices.append(type_to_idx["NiTransformInterpolator"])
            block_payloads.append(ti_buf)

        # ControlledBlock (32 bytes en v20.0.0.4)
        ctrl_blocks.append(struct.pack(
            "<iiiiiiii",
            interp_idx, -1, 1, bone_name_offs[i], -1, ctrl_type_off, -1, -1,
        ))

    # Block 0: NiControllerSequence
    seq_buf = bytearray()
    seq_b = SEQ_NAME.encode("latin1")
    seq_buf.extend(struct.pack("<I", len(seq_b)) + seq_b)
    seq_buf.extend(struct.pack("<II", len(ctrl_blocks), 1))
    for cb in ctrl_blocks:
        seq_buf.extend(cb)
    # weight=1.0, text_keys=2, cycle_type=0 (CYCLE_LOOP), freq=1.0, start=0.0, stop=duration, mgr=-1
    seq_buf.extend(struct.pack("<fiIfffi", 1.0, 2, 0, 1.0, 0.0, duration, -1))
    acc_b = accum_root.encode("latin1")
    seq_buf.extend(struct.pack("<I", len(acc_b)) + acc_b)
    seq_buf.extend(struct.pack("<i", -1))  # anim_notes
    block_payloads[0] = bytes(seq_buf)

    # Block 1: NiStringPalette
    pal_payload = struct.pack("<I", len(pal_buf)) + bytes(pal_buf) + struct.pack("<I", len(pal_buf))
    block_payloads[1] = pal_payload

    # Block 2: NiTextKeyExtraData (start / end)
    tk_buf = bytearray()
    tk_buf.extend(struct.pack("<I", 0))  # name = ""
    tk_buf.extend(struct.pack("<I", 2))  # 2 keys
    tk_buf.extend(struct.pack("<fI", 0.0, 5) + b"start")
    tk_buf.extend(struct.pack("<fI", duration, 3) + b"end")
    block_payloads[2] = bytes(tk_buf)

    # Ensamblar archivo Gamebryo 20.0.0.4 completo
    out = bytearray()
    out.extend(b"Gamebryo File Format, Version 20.0.0.4\n")
    out.extend(struct.pack("<IBII", 0x14000004, 1, 0, len(block_payloads)))
    out.extend(struct.pack("<H", len(block_types_list)))
    for tname in block_types_list:
        tb = tname.encode("latin1")
        out.extend(struct.pack("<I", len(tb)) + tb)
    for ti in block_type_indices:
        out.extend(struct.pack("<H", ti))
    out.extend(struct.pack("<I", 0))  # num_groups = 0
    for payload in block_payloads:
        out.extend(payload)
    out.extend(struct.pack("<II", 1, 0))  # 1 root -> block 0

    with open(out_path, "wb") as f:
        f.write(out)
    print(f"[KF] Generado {out_path} ({len(out)} bytes, {len(bones)} huesos, {num_frames} frames, {duration}s loop)")


# ---------------------------------------------------------------------------
# 3. Registrar EventCode 803500 -> ActDance6.kf en fighter-m.kfm
# ---------------------------------------------------------------------------
def patch_kfm(kfm_path, kf_filename):
    bak = kfm_path + ".bak"
    if not os.path.exists(bak):
        shutil.copy2(kfm_path, bak)
        print(f"[KFM] Backup creado: {bak}")

    # Siempre partir del backup original para mantener 100% de integridad al regenerar
    with open(bak, "rb") as f:
        kfm = f.read()

    nl = kfm.index(b"\n")
    off = nl + 1
    _little = kfm[off]; off += 1

    def rstr():
        nonlocal off
        l = struct.unpack("<I", kfm[off:off+4])[0]; off += 4
        s = kfm[off:off+l]; off += l
        return s

    _nif_path = rstr()
    _master_node = rstr()
    off += 16  # unk1, unk2, def_sync, def_nonsync
    num_anims_off = off
    num_anims = struct.unpack("<I", kfm[off:off+4])[0]; off += 4

    # Parsear todas las animaciones y agregar a CADA UNA la transición -> EVENT_CODE (ttype=5)
    anims_patched = []
    event_ids = []
    for _ in range(num_anims):
        a_start = off
        ev_id = struct.unpack("<I", kfm[off:off+4])[0]; off += 4
        _ = rstr()
        _ = struct.unpack("<I", kfm[off:off+4])[0]; off += 4
        num_trans_off = off
        num_trans = struct.unpack("<I", kfm[off:off+4])[0]; off += 4
        trans_start = off
        for _ in range(num_trans):
            des_id, ttype = struct.unpack("<II", kfm[off:off+8]); off += 8
            if ttype != 5:
                off += 4
                num_bp = struct.unpack("<I", kfm[off:off+4])[0]; off += 4
                for _ in range(num_bp):
                    _ = rstr(); _ = rstr()
                num_ch = struct.unpack("<I", kfm[off:off+4])[0]; off += 4
                off += num_ch * 8
        trans_end = off
        # Reconstruir esta animación con num_trans + 1 y transición default (type=5) hacia EVENT_CODE
        patched = bytearray(kfm[a_start:num_trans_off])
        patched.extend(struct.pack("<I", num_trans + 1))
        patched.extend(kfm[trans_start:trans_end])
        patched.extend(struct.pack("<II", EVENT_CODE, 5))
        anims_patched.append(bytes(patched))
        event_ids.append(ev_id)

    footer = kfm[off:]  # num_groups (4 bytes = 0)

    # Construir nueva entrada para ActDance6 con transición default (type=5) a todas las existentes
    new_anim = bytearray()
    new_anim.extend(struct.pack("<I", EVENT_CODE))
    kf_b = kf_filename.encode("latin1")
    new_anim.extend(struct.pack("<I", len(kf_b)) + kf_b)
    new_anim.extend(struct.pack("<I", 0))  # anim_idx = 0
    new_anim.extend(struct.pack("<I", len(event_ids)))
    for eid in event_ids:
        new_anim.extend(struct.pack("<II", eid, 5))  # type 5 = default blend

    # Reensamblar KFM con num_anims + 1
    out = bytearray(kfm[:num_anims_off])
    out.extend(struct.pack("<I", num_anims + 1))
    for ar in anims_patched:
        out.extend(ar)
    out.extend(new_anim)
    out.extend(footer)

    with open(kfm_path, "wb") as f:
        f.write(out)
    print(f"[KFM] Registrado EventCode={EVENT_CODE} -> {kf_filename} + {len(event_ids)} transiciones en {os.path.basename(kfm_path)}")


# ---------------------------------------------------------------------------
# 4. Agregar Dance 6 (Six Seven) en ActionViewInfo.shn
# ---------------------------------------------------------------------------
def shn_xor(data_bytes):
    buf = bytearray(data_bytes)
    n = len(buf)
    for i in range(n - 1, -1, -1):
        buf[i] ^= n & 0xFF
        t = (((i & 0x0F) + 0x55) & 0xFF) ^ ((i * 11) & 0xFF) ^ 0xAA
        n = (n ^ t) & 0xFF
    return bytes(buf)


def patch_action_view_shn(shn_path):
    if not os.path.exists(shn_path):
        return
    bak = shn_path + ".bak"
    if not os.path.exists(bak):
        shutil.copy2(shn_path, bak)

    with open(shn_path, "rb") as f:
        raw = f.read()

    hdr32 = raw[:32]
    plain = bytearray(shn_xor(raw[36:]))
    if b"ActDance6" in plain:
        print(f"[SHN] ActDance6 ya existe en {shn_path} (sin cambios).")
        return

    unk0, row_cnt, def_rec, col_cnt = struct.unpack("<IIII", plain[:16])
    # Fila nueva (115 bytes de datos + 2 bytes de rec_len = 117 bytes):
    # nIndex(1B)=106, InxName(32B)="ActDance6", ActionName(32B)="Dance 6 (6-7)",
    # LinkActionIndex(2B)=65535, IconFileName(32B)="action000", nIconNum(2B)=30,
    # eActionType(4B)=1, nEventCode(4B)=803500, nAfterCode(4B)=803500, IsDance(1B)=1
    def pad(s, size):
        b = s.encode("latin1")[:size-1]
        return b + b"\x00" * (size - len(b))

    row_data = (
        struct.pack("<B", 106)
        + pad("ActDance6", 32)
        + pad("Dance 6 (6-7)", 32)
        + struct.pack("<H", 65535)
        + pad("action000", 32)
        + struct.pack("<H", 30)
        + struct.pack("<III", 1, EVENT_CODE, EVENT_CODE)
        + struct.pack("<B", 1)
    )
    row_rec = struct.pack("<H", len(row_data) + 2) + row_data

    struct.pack_into("<I", plain, 4, row_cnt + 1)
    plain.extend(row_rec)

    enc = shn_xor(plain)
    out = hdr32 + struct.pack("<I", len(enc)) + enc
    with open(shn_path, "wb") as f:
        f.write(out)
    print(f"[SHN] Agregado ActDance6 (nIndex=106, EventCode={EVENT_CODE}) en {shn_path} (rows={row_cnt+1})")


def main():
    for folder, kfm_name, prefix in PLAYER_CLASSES:
        cdir = os.path.join(RESCHAR_ROOT, folder)
        stand_kf = os.path.join(cdir, f"{prefix}_Bip01_Emotion_ActStand.kf")
        kf_filename = f"{prefix}_Bip01_Emotion_ActDance6.kf"
        out_kf = os.path.join(cdir, kf_filename)
        kfm_path = os.path.join(cdir, kfm_name)
        if not os.path.exists(stand_kf) or not os.path.exists(kfm_path):
            print(f"[SKIP] {folder}: faltan archivos base")
            continue
        bones, accum = parse_stand_kf(stand_kf)
        write_six_seven_kf(out_kf, bones, accum)
        patch_kfm(kfm_path, kf_filename)
    for sp in SHN_PATHS:
        patch_action_view_shn(sp)


if __name__ == "__main__":
    main()
