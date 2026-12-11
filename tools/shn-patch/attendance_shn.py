"""Reescribe AttendSchedule.shn y AttendReward.shn con el formato CDataReader oficial.

Layout (verificado contra pkg/data/shn/shn.go):
  [0:36]   cabecera en claro (4 bytes + version[24] + dataMode u32 + 4 bytes)
  [36:]    cuerpo cifrado con CDataReader::Encription si dataMode == 1
           [36:40] ? , [40:44] recordCount, [44:48] rowSize, [48:52] colCount
           colCount * 56 bytes de descriptores (name[48], type u32, size u32)
           recordCount filas de rowSize bytes: u16 rowLen + campos
"""
import struct
import sys


def crypt(buf: bytearray) -> None:
    length = len(buf)
    if length == 0:
        return
    key = length & 0xFF
    al = key
    ecx = length - 1
    while ecx >= 0:
        buf[ecx] ^= al
        al = ecx & 0xFF
        al = (al * 11) & 0xFF
        dl = ((ecx & 0x0F) + 0x55) & 0xFF
        al ^= dl
        al ^= key
        al ^= 0xAA
        key = al
        ecx -= 1


def load(path):
    data = bytearray(open(path, 'rb').read())
    mode = struct.unpack_from('<I', data, 28)[0]
    body = data[36:]
    if mode == 1:
        crypt(body)
    full = data[:36] + body
    rec_count, row_size, col_count = struct.unpack_from('<III', full, 40)
    cols = []
    off = 52
    for _ in range(col_count):
        name = bytes(full[off:off + 48]).rstrip(b'\0').decode()
        ctype, csize = struct.unpack_from('<II', full, off + 48)
        cols.append((name, ctype, csize))
        off += 56
    return full, mode, rec_count, row_size, cols, off


def pack_field(ctype, csize, value):
    if ctype in (9, 26):
        raw = value.encode('ascii')
        if len(raw) >= csize:
            raise ValueError(f'string too long: {value}')
        return raw + b'\0' * (csize - len(raw))
    fmt = {1: '<B', 2: '<H', 3: '<I', 11: '<I', 12: '<B', 13: '<H', 14: '<I'}.get(ctype)
    if fmt is None or struct.calcsize(fmt) != csize:
        raise ValueError(f'unsupported column type {ctype}/{csize}')
    return struct.pack(fmt, value)


def save(path, full, mode, row_size, cols, header_end, rows):
    out = bytearray(full[:header_end])
    struct.pack_into('<I', out, 40, len(rows))
    for row in rows:
        rec = bytearray(struct.pack('<H', row_size))
        for (name, ctype, csize), value in zip(cols, row):
            rec += pack_field(ctype, csize, value)
        if len(rec) != row_size:
            raise ValueError(f'row size mismatch {len(rec)} != {row_size}')
        out += rec
    if mode == 1:
        body = out[36:]
        crypt(body)
        out = out[:36] + body
    open(path, 'wb').write(bytes(out))


SCHEDULE_ROWS = [
    # AS_StartYear, AS_StartMonth, AS_StartDay, AS_StartHour, AS_StartMinute, AS_JoinKeepTime, AS_CheckTerm
    (2015, 11, 9, 0, 0, 30, 1440),
]

REWARD_ROWS = [
    # AR_ID, AR_Type (0 = semana completa N, 1 = acumulado de dias), AR_Count, AR_ItemInx
    (101, 0, 1, 'Attend_Week_1'),
    (102, 0, 2, 'Attend_Week_2'),
    (103, 0, 3, 'Attend_Week_3'),
    (128, 1, 28, 'Attend_Day_28'),
]

if __name__ == '__main__':
    for path in sys.argv[1:]:
        full, mode, _, row_size, cols, hend = load(path)
        names = [c[0] for c in cols]
        if names[0] == 'AS_StartYear':
            save(path, full, mode, row_size, cols, hend, SCHEDULE_ROWS)
        elif names[0] == 'AR_ID':
            save(path, full, mode, row_size, cols, hend, REWARD_ROWS)
        else:
            raise SystemExit(f'unknown table {path}: {names}')
        print('rewritten', path)
