// XelionCore — Live Game Asset Provider (SHN + DDS -> JSON / PNG) for Ultralight Host

#define WIN32_LEAN_AND_MEAN
#include <windows.h>

#include <ctype.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "game_assets.h"

// ---------------------------------------------------------------------------
// State
// ---------------------------------------------------------------------------
typedef struct GameItemEntry {
    uint16_t id;
    uint16_t demandLv;
    uint16_t grade;
    uint16_t itemClass;
    uint32_t iconIndex;
    char     inxName[36];
    char     name[72];       // raw CP1252 from ItemInfo.shn
    char     iconFile[36];   // from ItemViewInfo.shn
    char     descript[264];  // raw CP1252 from ItemViewInfo.shn
} GameItemEntry;

typedef struct GameMobEntry {
    uint16_t id;
    uint32_t level;
    uint32_t maxHp;
    uint32_t walkSpeed;
    uint32_t runSpeed;
    uint32_t size;
    uint32_t gradeType;
    uint32_t mobType;
    char     inxName[36];
    char     name[48];       // raw CP1252 from MobInfo.shn
    char     portrait[40];   // MobPortrait from MobViewInfo.shn
} GameMobEntry;

typedef struct DdsAtlasCacheEntry {
    char     name[64];
    uint32_t width;
    uint32_t height;
    uint8_t* rgba; // width * height * 4
    uint64_t lastUse;
} DdsAtlasCacheEntry;

#define DDS_CACHE_SLOTS 16
#define ICON_TILE_SIZE  32

static CRITICAL_SECTION     g_assetLock;
static bool                 g_assetInited = false;
static bool                 g_shnLoaded   = false;
static bool                 g_useDataUrls = false;
static char                 g_gameRoot[MAX_PATH];

static GameItemEntry*       g_items          = NULL;
static size_t               g_itemCount      = 0;
static int32_t              g_idToIdx[65536];

static GameMobEntry*        g_mobs           = NULL;
static size_t               g_mobCount       = 0;
static int32_t              g_mobIdToIdx[65536];

static DdsAtlasCacheEntry   g_ddsCache[DDS_CACHE_SLOTS];
static uint64_t             g_ddsUseSeq      = 1;

// ---------------------------------------------------------------------------
// File reading helper
// ---------------------------------------------------------------------------
static uint8_t* ReadWholeFile(const char* path, size_t* outSize) {
    *outSize = 0;
    HANDLE h = CreateFileA(path, GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    if (h == INVALID_HANDLE_VALUE) return NULL;

    LARGE_INTEGER sz;
    if (!GetFileSizeEx(h, &sz) || sz.QuadPart <= 0 || sz.QuadPart > (128LL * 1024 * 1024)) {
        CloseHandle(h);
        return NULL;
    }

    size_t n = (size_t)sz.QuadPart;
    uint8_t* buf = (uint8_t*)malloc(n);
    if (!buf) {
        CloseHandle(h);
        return NULL;
    }

    size_t gotTotal = 0;
    while (gotTotal < n) {
        DWORD chunk = (DWORD)((n - gotTotal) > (16 * 1024 * 1024) ? (16 * 1024 * 1024) : (n - gotTotal));
        DWORD got = 0;
        if (!ReadFile(h, buf + gotTotal, chunk, &got, NULL) || got == 0) {
            free(buf);
            CloseHandle(h);
            return NULL;
        }
        gotTotal += got;
    }
    CloseHandle(h);
    *outSize = n;
    return buf;
}

static bool StrEqualsI(const char* a, const char* b) {
    while (*a && *b) {
        if (tolower((unsigned char)*a) != tolower((unsigned char)*b)) return false;
        a++;
        b++;
    }
    return *a == '\0' && *b == '\0';
}

static uint16_t RdU16(const uint8_t* p) {
    return (uint16_t)p[0] | ((uint16_t)p[1] << 8);
}

static uint32_t RdU32(const uint8_t* p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}

// ---------------------------------------------------------------------------
// SHN Decryption & Parsing (matches pkg/data/shn/shn.go byte-for-byte)
// ---------------------------------------------------------------------------
static void DecryptShnInPlace(uint8_t* buf, size_t len) {
    if (len == 0) return;
    uint8_t key = (uint8_t)(len & 0xFF);
    uint8_t al  = key;
    for (size_t i = len; i > 0; i--) {
        size_t ecx = i - 1;
        buf[ecx] ^= al;
        al = (uint8_t)((((uint32_t)(ecx & 0xFF)) * 11u) & 0xFFu);
        uint8_t dl = (uint8_t)((ecx & 0x0Fu) + 0x55u);
        al ^= dl;
        al ^= key;
        al ^= 0xAAu;
        key = al;
    }
}

typedef struct ShnColInfo {
    uint32_t offset; // offset from start of row (after 2-byte rowLen)
    uint32_t type;
    uint32_t size;
    bool     found;
} ShnColInfo;

typedef struct ShnTable {
    uint8_t* raw;
    uint8_t* dec;
    size_t   decLen;
    uint32_t numRows;
    uint32_t numCols;
    size_t   rowsOffset;
} ShnTable;

static bool ShnOpen(const char* path, ShnTable* out) {
    memset(out, 0, sizeof(*out));
    size_t fileSz = 0;
    uint8_t* raw = ReadWholeFile(path, &fileSz);
    if (!raw || fileSz < 52) {
        free(raw);
        return false;
    }
    size_t dataLen = fileSz - 36u;
    uint8_t* dec = raw + 36;
    DecryptShnInPlace(dec, dataLen);

    uint32_t numRows = RdU32(dec + 4);
    uint32_t numCols = RdU32(dec + 12);
    size_t rowsOff = 16u + (size_t)numCols * 56u;
    if (rowsOff > dataLen) {
        free(raw);
        return false;
    }
    out->raw        = raw;
    out->dec        = dec;
    out->decLen     = dataLen;
    out->numRows    = numRows;
    out->numCols    = numCols;
    out->rowsOffset = rowsOff;
    return true;
}

static void ShnClose(ShnTable* t) {
    free(t->raw);
    memset(t, 0, sizeof(*t));
}

static ShnColInfo ShnFindCol(const ShnTable* t, const char* colName) {
    ShnColInfo info = { 0, 0, 0, false };
    uint32_t curOff = 2; // 2-byte rowLen prefix
    for (uint32_t i = 0; i < t->numCols; i++) {
        const uint8_t* cd = t->dec + 16u + (size_t)i * 56u;
        char name[49];
        memcpy(name, cd, 48);
        name[48] = '\0';
        uint32_t ctype = RdU32(cd + 48);
        uint32_t csize = RdU32(cd + 52);
        if (StrEqualsI(name, colName)) {
            info.offset = curOff;
            info.type   = ctype;
            info.size   = csize;
            info.found  = true;
        }
        curOff += csize;
    }
    return info;
}

static void CopyFixedStr(char* dst, size_t dstCap, const uint8_t* src, size_t srcLen) {
    size_t n = 0;
    while (n < srcLen && n + 1 < dstCap && src[n] != 0) {
        dst[n] = (char)src[n];
        n++;
    }
    dst[n] = '\0';
}

static void EnsureShnLoadedLocked(void) {
    if (g_shnLoaded) return;

    for (size_t i = 0; i < 65536; i++) {
        g_idToIdx[i] = -1;
        g_mobIdToIdx[i] = -1;
    }

    // 1. Load ItemInfo.shn
    char path[MAX_PATH * 2];
    snprintf(path, sizeof(path), "%s\\ressystem\\ItemInfo.shn", g_gameRoot);
    ShnTable tInfo;
    if (ShnOpen(path, &tInfo)) {
        ShnColInfo cId       = ShnFindCol(&tInfo, "ID");
        ShnColInfo cInx      = ShnFindCol(&tInfo, "InxName");
        ShnColInfo cName     = ShnFindCol(&tInfo, "Name");
        ShnColInfo cDemandLv = ShnFindCol(&tInfo, "DemandLv");
        ShnColInfo cGrade    = ShnFindCol(&tInfo, "Grade");
        ShnColInfo cClass    = ShnFindCol(&tInfo, "Class");

        g_items = (GameItemEntry*)calloc(tInfo.numRows > 0 ? tInfo.numRows : 1, sizeof(GameItemEntry));
        if (g_items && cId.found && cInx.found) {
            size_t off = tInfo.rowsOffset;
            for (uint32_t r = 0; r < tInfo.numRows && off + 2 <= tInfo.decLen; r++) {
                uint16_t rlen = RdU16(tInfo.dec + off);
                if (rlen < 2 || off + rlen > tInfo.decLen) break;
                const uint8_t* row = tInfo.dec + off;
                GameItemEntry* e = &g_items[g_itemCount];
                if (cId.offset + 2 <= rlen) e->id = RdU16(row + cId.offset);
                if (cInx.offset + cInx.size <= rlen) CopyFixedStr(e->inxName, sizeof(e->inxName), row + cInx.offset, cInx.size);
                if (cName.found && cName.offset + cName.size <= rlen) CopyFixedStr(e->name, sizeof(e->name), row + cName.offset, cName.size);
                if (cDemandLv.found && cDemandLv.offset + 4 <= rlen) e->demandLv = (uint16_t)RdU32(row + cDemandLv.offset);
                if (cGrade.found && cGrade.offset + 4 <= rlen) e->grade = (uint16_t)RdU32(row + cGrade.offset);
                if (cClass.found && cClass.offset + 4 <= rlen) e->itemClass = (uint16_t)RdU32(row + cClass.offset);
                g_idToIdx[e->id] = (int32_t)g_itemCount;
                g_itemCount++;
                off += rlen;
            }
        }
        ShnClose(&tInfo);
    }

    // 2. Enrich from ItemViewInfo.shn (IconFile, IconIndex, Descript)
    snprintf(path, sizeof(path), "%s\\ressystem\\ItemViewInfo.shn", g_gameRoot);
    ShnTable tView;
    if (g_items && ShnOpen(path, &tView)) {
        ShnColInfo cId       = ShnFindCol(&tView, "ID");
        ShnColInfo cIconIdx  = ShnFindCol(&tView, "IconIndex");
        ShnColInfo cIconFile = ShnFindCol(&tView, "IconFile");
        ShnColInfo cDesc     = ShnFindCol(&tView, "Descript");

        if (cId.found) {
            size_t off = tView.rowsOffset;
            for (uint32_t r = 0; r < tView.numRows && off + 2 <= tView.decLen; r++) {
                uint16_t rlen = RdU16(tView.dec + off);
                if (rlen < 2 || off + rlen > tView.decLen) break;
                const uint8_t* row = tView.dec + off;
                if (cId.offset + 2 <= rlen) {
                    uint16_t id = RdU16(row + cId.offset);
                    int32_t idx = g_idToIdx[id];
                    if (idx >= 0 && (size_t)idx < g_itemCount) {
                        GameItemEntry* e = &g_items[idx];
                        if (cIconIdx.found && cIconIdx.offset + 4 <= rlen) e->iconIndex = RdU32(row + cIconIdx.offset);
                        if (cIconFile.found && cIconFile.offset + cIconFile.size <= rlen) CopyFixedStr(e->iconFile, sizeof(e->iconFile), row + cIconFile.offset, cIconFile.size);
                        if (cDesc.found && cDesc.offset + cDesc.size <= rlen) CopyFixedStr(e->descript, sizeof(e->descript), row + cDesc.offset, cDesc.size);
                    }
                }
                off += rlen;
            }
        }
        ShnClose(&tView);
    }

    // 3. Load MobInfo.shn
    snprintf(path, sizeof(path), "%s\\ressystem\\MobInfo.shn", g_gameRoot);
    ShnTable tMob;
    if (ShnOpen(path, &tMob)) {
        ShnColInfo cId       = ShnFindCol(&tMob, "ID");
        ShnColInfo cInx      = ShnFindCol(&tMob, "InxName");
        ShnColInfo cName     = ShnFindCol(&tMob, "Name");
        ShnColInfo cLevel    = ShnFindCol(&tMob, "Level");
        ShnColInfo cMaxHp    = ShnFindCol(&tMob, "MaxHP");
        ShnColInfo cWalk     = ShnFindCol(&tMob, "WalkSpeed");
        ShnColInfo cRun      = ShnFindCol(&tMob, "RunSpeed");
        ShnColInfo cSize     = ShnFindCol(&tMob, "Size");
        ShnColInfo cGrade    = ShnFindCol(&tMob, "GradeType");
        ShnColInfo cType     = ShnFindCol(&tMob, "Type");

        g_mobs = (GameMobEntry*)calloc(tMob.numRows > 0 ? tMob.numRows : 1, sizeof(GameMobEntry));
        if (g_mobs && cId.found && cInx.found) {
            size_t off = tMob.rowsOffset;
            for (uint32_t r = 0; r < tMob.numRows && off + 2 <= tMob.decLen; r++) {
                uint16_t rlen = RdU16(tMob.dec + off);
                if (rlen < 2 || off + rlen > tMob.decLen) break;
                const uint8_t* row = tMob.dec + off;
                GameMobEntry* e = &g_mobs[g_mobCount];
                if (cId.offset + 2 <= rlen) e->id = RdU16(row + cId.offset);
                if (cInx.offset + cInx.size <= rlen) CopyFixedStr(e->inxName, sizeof(e->inxName), row + cInx.offset, cInx.size);
                if (cName.found && cName.offset + cName.size <= rlen) CopyFixedStr(e->name, sizeof(e->name), row + cName.offset, cName.size);
                if (cLevel.found && cLevel.offset + 4 <= rlen) e->level = RdU32(row + cLevel.offset);
                if (cMaxHp.found && cMaxHp.offset + 4 <= rlen) e->maxHp = RdU32(row + cMaxHp.offset);
                if (cWalk.found && cWalk.offset + 4 <= rlen) e->walkSpeed = RdU32(row + cWalk.offset);
                if (cRun.found && cRun.offset + 4 <= rlen) e->runSpeed = RdU32(row + cRun.offset);
                if (cSize.found && cSize.offset + 4 <= rlen) e->size = RdU32(row + cSize.offset);
                if (cGrade.found && cGrade.offset + 4 <= rlen) e->gradeType = RdU32(row + cGrade.offset);
                if (cType.found && cType.offset + 4 <= rlen) e->mobType = RdU32(row + cType.offset);
                g_mobIdToIdx[e->id] = (int32_t)g_mobCount;
                g_mobCount++;
                off += rlen;
            }
        }
        ShnClose(&tMob);
    }

    // 4. Enrich from MobViewInfo.shn (MobPortrait)
    snprintf(path, sizeof(path), "%s\\ressystem\\MobViewInfo.shn", g_gameRoot);
    ShnTable tMobView;
    if (g_mobs && ShnOpen(path, &tMobView)) {
        ShnColInfo cId       = ShnFindCol(&tMobView, "ID");
        ShnColInfo cPortrait = ShnFindCol(&tMobView, "MobPortrait");
        if (cId.found && cPortrait.found) {
            size_t off = tMobView.rowsOffset;
            for (uint32_t r = 0; r < tMobView.numRows && off + 2 <= tMobView.decLen; r++) {
                uint16_t rlen = RdU16(tMobView.dec + off);
                if (rlen < 2 || off + rlen > tMobView.decLen) break;
                const uint8_t* row = tMobView.dec + off;
                if (cId.offset + 2 <= rlen) {
                    uint16_t id = RdU16(row + cId.offset);
                    int32_t idx = g_mobIdToIdx[id];
                    if (idx >= 0 && (size_t)idx < g_mobCount) {
                        GameMobEntry* e = &g_mobs[idx];
                        if (cPortrait.offset + cPortrait.size <= rlen) {
                            CopyFixedStr(e->portrait, sizeof(e->portrait), row + cPortrait.offset, cPortrait.size);
                        }
                    }
                }
                off += rlen;
            }
        }
        ShnClose(&tMobView);
    }

    if (g_itemCount > 0 || g_mobCount > 0) {
        g_shnLoaded = true;
    }
}

static const GameItemEntry* FindItemByInxLocked(const char* inx) {
    EnsureShnLoadedLocked();
    if (!g_items || !inx || !inx[0]) return NULL;
    for (size_t i = 0; i < g_itemCount; i++) {
        if (StrEqualsI(g_items[i].inxName, inx)) return &g_items[i];
    }
    return NULL;
}

static const GameItemEntry* FindItemByIdLocked(uint16_t id) {
    EnsureShnLoadedLocked();
    if (!g_items) return NULL;
    int32_t idx = g_idToIdx[id];
    if (idx < 0 || (size_t)idx >= g_itemCount) return NULL;
    return &g_items[idx];
}

static const GameMobEntry* FindMobByInxLocked(const char* inx) {
    EnsureShnLoadedLocked();
    if (!g_mobs || !inx || !inx[0]) return NULL;
    for (size_t i = 0; i < g_mobCount; i++) {
        if (StrEqualsI(g_mobs[i].inxName, inx)) return &g_mobs[i];
    }
    return NULL;
}

static const GameMobEntry* FindMobByIdLocked(uint16_t id) {
    EnsureShnLoadedLocked();
    if (!g_mobs) return NULL;
    int32_t idx = g_mobIdToIdx[id];
    if (idx < 0 || (size_t)idx >= g_mobCount) return NULL;
    return &g_mobs[idx];
}

static uint8_t* ReadMobPortraitPngLocked(const char* portrait, size_t* outSize) {
    *outSize = 0;
    if (!portrait || !portrait[0]) return NULL;
    for (const char* p = portrait; *p; p++) {
        if (*p == '/' || *p == '\\' || *p == ':' || *p == '.') return NULL;
    }
    char path[MAX_PATH * 2];
    snprintf(path, sizeof(path), "%s\\resmenu\\game\\MobPortrait\\%s.png", g_gameRoot, portrait);
    return ReadWholeFile(path, outSize);
}

// ---------------------------------------------------------------------------
// CP1252 -> UTF-8 JSON Escaping
// ---------------------------------------------------------------------------
static const uint16_t kCp1252High[32] = {
    0x20AC, 0x0081, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
    0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008D, 0x017D, 0x008F,
    0x0090, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
    0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x009D, 0x017E, 0x0178
};

typedef struct StrBuf {
    char*  data;
    size_t len;
    size_t cap;
} StrBuf;

static void SbAppend(StrBuf* sb, const char* s, size_t n) {
    if (sb->len + n + 1 > sb->cap) {
        size_t newCap = sb->cap ? sb->cap * 2 : 512;
        while (newCap < sb->len + n + 1) newCap *= 2;
        char* p = (char*)realloc(sb->data, newCap);
        if (!p) return;
        sb->data = p;
        sb->cap  = newCap;
    }
    memcpy(sb->data + sb->len, s, n);
    sb->len += n;
    sb->data[sb->len] = '\0';
}

static void SbAppendCStr(StrBuf* sb, const char* s) {
    SbAppend(sb, s, strlen(s));
}

static void SbAppendJsonCp1252(StrBuf* sb, const char* s) {
    SbAppend(sb, "\"", 1);
    for (const unsigned char* p = (const unsigned char*)s; *p; p++) {
        unsigned char c = *p;
        if (c == '"' || c == '\\') {
            char esc[2] = { '\\', (char)c };
            SbAppend(sb, esc, 2);
        } else if (c == '\n') {
            SbAppend(sb, "\\n", 2);
        } else if (c == '\r') {
            // skip CR
        } else if (c == '\t') {
            SbAppend(sb, "\\t", 2);
        } else if (c < 0x20) {
            char u[8];
            int n = snprintf(u, sizeof(u), "\\u%04x", c);
            SbAppend(sb, u, (size_t)n);
        } else if (c < 0x80) {
            char ch = (char)c;
            SbAppend(sb, &ch, 1);
        } else {
            uint32_t cp = (c < 0xA0) ? kCp1252High[c - 0x80] : (uint32_t)c;
            char utf8[4];
            if (cp < 0x800) {
                utf8[0] = (char)(0xC0 | (cp >> 6));
                utf8[1] = (char)(0x80 | (cp & 0x3F));
                SbAppend(sb, utf8, 2);
            } else {
                utf8[0] = (char)(0xE0 | (cp >> 12));
                utf8[1] = (char)(0x80 | ((cp >> 6) & 0x3F));
                utf8[2] = (char)(0x80 | (cp & 0x3F));
                SbAppend(sb, utf8, 3);
            }
        }
    }
    SbAppend(sb, "\"", 1);
}

static uint8_t* EncodeIconPngLocked(const char* iconFile, uint32_t iconIdx, size_t* outSize);

static void SbAppendBase64(StrBuf* sb, const uint8_t* data, size_t len) {
    static const char kB64[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    char out[4];
    size_t i = 0;
    while (i + 3 <= len) {
        uint32_t v = ((uint32_t)data[i] << 16) | ((uint32_t)data[i + 1] << 8) | (uint32_t)data[i + 2];
        out[0] = kB64[(v >> 18) & 0x3Fu];
        out[1] = kB64[(v >> 12) & 0x3Fu];
        out[2] = kB64[(v >> 6) & 0x3Fu];
        out[3] = kB64[v & 0x3Fu];
        SbAppend(sb, out, 4);
        i += 3;
    }
    size_t rem = len - i;
    if (rem == 1) {
        uint32_t v = (uint32_t)data[i] << 16;
        out[0] = kB64[(v >> 18) & 0x3Fu];
        out[1] = kB64[(v >> 12) & 0x3Fu];
        out[2] = '=';
        out[3] = '=';
        SbAppend(sb, out, 4);
    } else if (rem == 2) {
        uint32_t v = ((uint32_t)data[i] << 16) | ((uint32_t)data[i + 1] << 8);
        out[0] = kB64[(v >> 18) & 0x3Fu];
        out[1] = kB64[(v >> 12) & 0x3Fu];
        out[2] = kB64[(v >> 6) & 0x3Fu];
        out[3] = '=';
        SbAppend(sb, out, 4);
    }
}

static void SbAppendItemJson(StrBuf* sb, const GameItemEntry* e) {
    char num[256];
    SbAppendCStr(sb, "{");
    int n = snprintf(num, sizeof(num), "\"id\":%u,\"demandLv\":%u,\"grade\":%u,\"itemClass\":%u,\"iconIndex\":%u,",
                     (unsigned)e->id, (unsigned)e->demandLv, (unsigned)e->grade, (unsigned)e->itemClass, (unsigned)e->iconIndex);
    if (n > 0) {
        size_t len = (size_t)n;
        if (len >= sizeof(num)) len = sizeof(num) - 1;
        SbAppend(sb, num, len);
    }
    SbAppendCStr(sb, "\"inxName\":");     SbAppendJsonCp1252(sb, e->inxName);
    SbAppendCStr(sb, ",\"name\":");       SbAppendJsonCp1252(sb, e->name);
    SbAppendCStr(sb, ",\"description\":");SbAppendJsonCp1252(sb, e->descript);
    SbAppendCStr(sb, ",\"iconFile\":");   SbAppendJsonCp1252(sb, e->iconFile);
    if (e->iconFile[0]) {
        if (g_useDataUrls) {
            size_t pngSz = 0;
            uint8_t* png = EncodeIconPngLocked(e->iconFile, e->iconIndex, &pngSz);
            if (png && pngSz > 0) {
                SbAppendCStr(sb, ",\"iconUrl\":\"data:image/png;base64,");
                SbAppendBase64(sb, png, pngSz);
                SbAppendCStr(sb, "\"");
                free(png);
            } else {
                free(png);
                SbAppendCStr(sb, ",\"iconUrl\":\"\"");
            }
        } else {
            char url[128];
            snprintf(url, sizeof(url), "file:///game-asset/icon/%s/%u.png", e->iconFile, (unsigned)e->iconIndex);
            SbAppendCStr(sb, ",\"iconUrl\":");
            SbAppendJsonCp1252(sb, url);
        }
    } else {
        SbAppendCStr(sb, ",\"iconUrl\":\"\"");
    }
    SbAppendCStr(sb, "}");
}

static void SbAppendMobJson(StrBuf* sb, const GameMobEntry* e) {
    char num[192];
    SbAppendCStr(sb, "{");
    int n = snprintf(num, sizeof(num),
                     "\"id\":%u,\"level\":%u,\"maxHp\":%u,\"maxSp\":0,\"walkSpeed\":%u,\"runSpeed\":%u,\"size\":%u,\"gradeType\":%u,\"mobType\":%u,",
                     (unsigned)e->id, (unsigned)e->level, (unsigned)e->maxHp,
                     (unsigned)e->walkSpeed, (unsigned)e->runSpeed, (unsigned)e->size,
                     (unsigned)e->gradeType, (unsigned)e->mobType);
    SbAppend(sb, num, (size_t)n);
    SbAppendCStr(sb, "\"inxName\":");  SbAppendJsonCp1252(sb, e->inxName);
    SbAppendCStr(sb, ",\"name\":");    SbAppendJsonCp1252(sb, e->name);
    SbAppendCStr(sb, ",\"portrait\":");SbAppendJsonCp1252(sb, e->portrait);
    if (e->portrait[0]) {
        if (g_useDataUrls) {
            size_t pngSz = 0;
            uint8_t* png = ReadMobPortraitPngLocked(e->portrait, &pngSz);
            if (png && pngSz > 0) {
                SbAppendCStr(sb, ",\"iconUrl\":\"data:image/png;base64,");
                SbAppendBase64(sb, png, pngSz);
                SbAppendCStr(sb, "\"");
                free(png);
            } else {
                free(png);
                SbAppendCStr(sb, ",\"iconUrl\":\"\"");
            }
        } else {
            char url[128];
            snprintf(url, sizeof(url), "file:///game-asset/mob-portrait/%s.png", e->portrait);
            SbAppendCStr(sb, ",\"iconUrl\":");
            SbAppendJsonCp1252(sb, url);
        }
    } else {
        SbAppendCStr(sb, ",\"iconUrl\":\"\"");
    }
    SbAppendCStr(sb, "}");
}

// ---------------------------------------------------------------------------
// DDS Decoder (DXT1, DXT3, DXT5, 32-bit BGRA) -> RGBA32
// ---------------------------------------------------------------------------
static void UnpackRgb565(uint16_t c, uint8_t* r, uint8_t* g, uint8_t* b) {
    uint8_t r5 = (uint8_t)((c >> 11) & 0x1F);
    uint8_t g6 = (uint8_t)((c >> 5) & 0x3F);
    uint8_t b5 = (uint8_t)(c & 0x1F);
    *r = (uint8_t)((r5 << 3) | (r5 >> 2));
    *g = (uint8_t)((g6 << 2) | (g6 >> 4));
    *b = (uint8_t)((b5 << 3) | (b5 >> 2));
}

static void DecodeDxtColorBlock(const uint8_t* blk, bool isDxt1, uint8_t outRgba[16][4]) {
    uint16_t c0 = RdU16(blk);
    uint16_t c1 = RdU16(blk + 2);
    uint32_t bits = RdU32(blk + 4);

    uint8_t pal[4][4];
    UnpackRgb565(c0, &pal[0][0], &pal[0][1], &pal[0][2]); pal[0][3] = 255;
    UnpackRgb565(c1, &pal[1][0], &pal[1][1], &pal[1][2]); pal[1][3] = 255;

    if (!isDxt1 || c0 > c1) {
        pal[2][0] = (uint8_t)((2 * pal[0][0] + pal[1][0]) / 3);
        pal[2][1] = (uint8_t)((2 * pal[0][1] + pal[1][1]) / 3);
        pal[2][2] = (uint8_t)((2 * pal[0][2] + pal[1][2]) / 3);
        pal[2][3] = 255;
        pal[3][0] = (uint8_t)((pal[0][0] + 2 * pal[1][0]) / 3);
        pal[3][1] = (uint8_t)((pal[0][1] + 2 * pal[1][1]) / 3);
        pal[3][2] = (uint8_t)((pal[0][2] + 2 * pal[1][2]) / 3);
        pal[3][3] = 255;
    } else {
        pal[2][0] = (uint8_t)((pal[0][0] + pal[1][0]) / 2);
        pal[2][1] = (uint8_t)((pal[0][1] + pal[1][1]) / 2);
        pal[2][2] = (uint8_t)((pal[0][2] + pal[1][2]) / 2);
        pal[2][3] = 255;
        pal[3][0] = pal[3][1] = pal[3][2] = pal[3][3] = 0;
    }

    for (int i = 0; i < 16; i++) {
        uint32_t idx = (bits >> (i * 2)) & 3u;
        outRgba[i][0] = pal[idx][0];
        outRgba[i][1] = pal[idx][1];
        outRgba[i][2] = pal[idx][2];
        outRgba[i][3] = pal[idx][3];
    }
}

static uint8_t* DecodeDdsToRgba(const uint8_t* raw, size_t rawSz, uint32_t* outW, uint32_t* outH) {
    if (rawSz < 128 || memcmp(raw, "DDS ", 4) != 0) return NULL;

    uint32_t h = RdU32(raw + 12);
    uint32_t w = RdU32(raw + 16);
    if (w == 0 || h == 0 || w > 2048 || h > 2048) return NULL;

    uint32_t pfFlags = RdU32(raw + 80);
    uint32_t fourcc  = RdU32(raw + 84);
    uint32_t bpp     = RdU32(raw + 88);
    const uint8_t* src = raw + 128;
    size_t srcSz = rawSz - 128;

    uint8_t* rgba = (uint8_t*)calloc((size_t)w * (size_t)h, 4);
    if (!rgba) return NULL;

    if ((pfFlags & 0x4u) != 0) {
        // FourCC compressed: DXT1 / DXT3 / DXT5
        bool isDxt1 = (memcmp(&fourcc, "DXT1", 4) == 0);
        bool isDxt3 = (memcmp(&fourcc, "DXT3", 4) == 0);
        bool isDxt5 = (memcmp(&fourcc, "DXT5", 4) == 0);
        if (!isDxt1 && !isDxt3 && !isDxt5) {
            free(rgba);
            return NULL;
        }

        uint32_t bw = (w + 3u) / 4u;
        uint32_t bh = (h + 3u) / 4u;
        size_t blockBytes = isDxt1 ? 8u : 16u;
        if ((size_t)bw * (size_t)bh * blockBytes > srcSz) {
            free(rgba);
            return NULL;
        }

        for (uint32_t by = 0; by < bh; by++) {
            for (uint32_t bx = 0; bx < bw; bx++) {
                const uint8_t* blk = src + ((size_t)by * bw + bx) * blockBytes;
                uint8_t px[16][4];
                if (isDxt1) {
                    DecodeDxtColorBlock(blk, true, px);
                } else if (isDxt3) {
                    DecodeDxtColorBlock(blk + 8, false, px);
                    for (int i = 0; i < 16; i++) {
                        uint8_t a4 = (i & 1) ? (blk[i >> 1] >> 4) : (blk[i >> 1] & 0x0Fu);
                        px[i][3] = (uint8_t)(a4 | (a4 << 4));
                    }
                } else {
                    // DXT5
                    DecodeDxtColorBlock(blk + 8, false, px);
                    uint8_t a0 = blk[0], a1 = blk[1];
                    uint8_t ap[8];
                    ap[0] = a0;
                    ap[1] = a1;
                    if (a0 > a1) {
                        for (int k = 1; k <= 6; k++) ap[k + 1] = (uint8_t)(((7 - k) * a0 + k * a1) / 7);
                    } else {
                        for (int k = 1; k <= 4; k++) ap[k + 1] = (uint8_t)(((5 - k) * a0 + k * a1) / 5);
                        ap[6] = 0;
                        ap[7] = 255;
                    }
                    uint64_t abits = 0;
                    for (int k = 0; k < 6; k++) abits |= ((uint64_t)blk[2 + k]) << (k * 8);
                    for (int i = 0; i < 16; i++) {
                        px[i][3] = ap[(abits >> (i * 3)) & 7u];
                    }
                }

                for (uint32_t py = 0; py < 4; py++) {
                    uint32_t dy = by * 4 + py;
                    if (dy >= h) continue;
                    for (uint32_t pxIdx = 0; pxIdx < 4; pxIdx++) {
                        uint32_t dx = bx * 4 + pxIdx;
                        if (dx >= w) continue;
                        uint8_t* dst = rgba + ((size_t)dy * w + dx) * 4u;
                        memcpy(dst, px[py * 4 + pxIdx], 4);
                    }
                }
            }
        }
    } else if (bpp == 32 && (size_t)w * (size_t)h * 4u <= srcSz) {
        // Uncompressed 32-bit BGRA -> RGBA
        for (size_t i = 0; i < (size_t)w * (size_t)h; i++) {
            rgba[i * 4 + 0] = src[i * 4 + 2];
            rgba[i * 4 + 1] = src[i * 4 + 1];
            rgba[i * 4 + 2] = src[i * 4 + 0];
            rgba[i * 4 + 3] = src[i * 4 + 3];
        }
    } else {
        free(rgba);
        return NULL;
    }

    *outW = w;
    *outH = h;
    return rgba;
}

static const DdsAtlasCacheEntry* GetOrLoadAtlasLocked(const char* iconFile) {
    for (int i = 0; i < DDS_CACHE_SLOTS; i++) {
        if (g_ddsCache[i].rgba && StrEqualsI(g_ddsCache[i].name, iconFile)) {
            g_ddsCache[i].lastUse = ++g_ddsUseSeq;
            return &g_ddsCache[i];
        }
    }

    char path[MAX_PATH * 2];
    snprintf(path, sizeof(path), "%s\\resmenu\\Icon\\%s.dds", g_gameRoot, iconFile);
    size_t rawSz = 0;
    uint8_t* raw = ReadWholeFile(path, &rawSz);
    if (!raw) return NULL;

    uint32_t w = 0, h = 0;
    uint8_t* rgba = DecodeDdsToRgba(raw, rawSz, &w, &h);
    free(raw);
    if (!rgba) return NULL;

    // Pick LRU slot
    int victim = 0;
    for (int i = 1; i < DDS_CACHE_SLOTS; i++) {
        if (!g_ddsCache[i].rgba) {
            victim = i;
            break;
        }
        if (g_ddsCache[i].lastUse < g_ddsCache[victim].lastUse) victim = i;
    }
    free(g_ddsCache[victim].rgba);
    snprintf(g_ddsCache[victim].name, sizeof(g_ddsCache[victim].name), "%s", iconFile);
    g_ddsCache[victim].width   = w;
    g_ddsCache[victim].height  = h;
    g_ddsCache[victim].rgba    = rgba;
    g_ddsCache[victim].lastUse = ++g_ddsUseSeq;
    return &g_ddsCache[victim];
}

// ---------------------------------------------------------------------------
// Pure-C Uncompressed RGBA PNG Encoder (IHDR + stored-zlib IDAT + IEND)
// ---------------------------------------------------------------------------
static uint32_t g_crcTable[256];
static bool     g_crcReady = false;

static void InitCrcTable(void) {
    if (g_crcReady) return;
    for (uint32_t n = 0; n < 256; n++) {
        uint32_t c = n;
        for (int k = 0; k < 8; k++) c = (c & 1u) ? (0xEDB88320u ^ (c >> 1)) : (c >> 1);
        g_crcTable[n] = c;
    }
    g_crcReady = true;
}

static uint32_t CalcCrc32(const uint8_t* buf, size_t len) {
    InitCrcTable();
    uint32_t c = 0xFFFFFFFFu;
    for (size_t i = 0; i < len; i++) c = g_crcTable[(c ^ buf[i]) & 0xFFu] ^ (c >> 8);
    return c ^ 0xFFFFFFFFu;
}

static uint32_t CalcAdler32(const uint8_t* buf, size_t len) {
    uint32_t s1 = 1, s2 = 0;
    for (size_t i = 0; i < len; i++) {
        s1 = (s1 + buf[i]) % 65521u;
        s2 = (s2 + s1) % 65521u;
    }
    return (s2 << 16) | s1;
}

static void WrBe32(uint8_t* p, uint32_t v) {
    p[0] = (uint8_t)(v >> 24);
    p[1] = (uint8_t)(v >> 16);
    p[2] = (uint8_t)(v >> 8);
    p[3] = (uint8_t)(v & 0xFFu);
}

static uint8_t* WritePngChunk(uint8_t* dst, const char type[4], const uint8_t* payload, uint32_t len) {
    WrBe32(dst, len);
    memcpy(dst + 4, type, 4);
    if (len > 0) memcpy(dst + 8, payload, len);
    uint32_t crc = CalcCrc32(dst + 4, 4u + len);
    WrBe32(dst + 8 + len, crc);
    return dst + 12 + len;
}

static uint8_t* EncodePngRgba32(const uint8_t* rgba, uint32_t w, uint32_t h, size_t* outSize) {
    // Raw scanlines: h * (1 filter byte + w * 4 bytes)
    size_t rowBytes = 1u + (size_t)w * 4u;
    size_t rawLen   = (size_t)h * rowBytes;
    if (rawLen > 65535u) return NULL; // 32x32 is 4128 bytes, fits in 1 stored zlib block

    uint8_t* raw = (uint8_t*)malloc(rawLen);
    if (!raw) return NULL;
    for (uint32_t y = 0; y < h; y++) {
        raw[y * rowBytes] = 0; // Filter: None
        memcpy(raw + y * rowBytes + 1u, rgba + (size_t)y * w * 4u, (size_t)w * 4u);
    }

    // Zlib stream: 2B header + 5B stored block header + rawLen + 4B adler32
    size_t zlibLen = 2u + 5u + rawLen + 4u;
    uint8_t* zbuf = (uint8_t*)malloc(zlibLen);
    if (!zbuf) {
        free(raw);
        return NULL;
    }
    zbuf[0] = 0x78;
    zbuf[1] = 0x01;
    zbuf[2] = 0x01; // BFINAL=1, BTYPE=00 (stored)
    uint16_t len16 = (uint16_t)rawLen;
    uint16_t nlen16 = (uint16_t)~len16;
    zbuf[3] = (uint8_t)(len16 & 0xFFu);
    zbuf[4] = (uint8_t)(len16 >> 8);
    zbuf[5] = (uint8_t)(nlen16 & 0xFFu);
    zbuf[6] = (uint8_t)(nlen16 >> 8);
    memcpy(zbuf + 7, raw, rawLen);
    WrBe32(zbuf + 7 + rawLen, CalcAdler32(raw, rawLen));
    free(raw);

    // PNG file: 8B sig + 25B IHDR + (12 + zlibLen) IDAT + 12B IEND
    size_t pngLen = 8u + 25u + (12u + zlibLen) + 12u;
    uint8_t* png = (uint8_t*)malloc(pngLen);
    if (!png) {
        free(zbuf);
        return NULL;
    }

    static const uint8_t kSig[8] = { 137, 80, 78, 71, 13, 10, 26, 10 };
    memcpy(png, kSig, 8);
    uint8_t ihdr[13];
    WrBe32(ihdr + 0, w);
    WrBe32(ihdr + 4, h);
    ihdr[8]  = 8; // bit depth
    ihdr[9]  = 6; // RGBA
    ihdr[10] = 0; // deflate
    ihdr[11] = 0; // filter
    ihdr[12] = 0; // non-interlaced

    uint8_t* cur = png + 8;
    cur = WritePngChunk(cur, "IHDR", ihdr, 13);
    cur = WritePngChunk(cur, "IDAT", zbuf, (uint32_t)zlibLen);
    cur = WritePngChunk(cur, "IEND", NULL, 0);
    free(zbuf);

    *outSize = (size_t)(cur - png);
    return png;
}

static uint8_t* EncodeIconPngLocked(const char* iconFile, uint32_t iconIdx, size_t* outSize) {
    *outSize = 0;
    const DdsAtlasCacheEntry* atlas = GetOrLoadAtlasLocked(iconFile);
    if (!atlas || atlas->width < ICON_TILE_SIZE || atlas->height < ICON_TILE_SIZE) {
        return NULL;
    }
    uint32_t cols = atlas->width / ICON_TILE_SIZE;
    uint32_t rows = atlas->height / ICON_TILE_SIZE;
    if (cols == 0 || iconIdx >= cols * rows) {
        return NULL;
    }
    uint32_t tx = (iconIdx % cols) * ICON_TILE_SIZE;
    uint32_t ty = (iconIdx / cols) * ICON_TILE_SIZE;

    uint8_t tile[ICON_TILE_SIZE * ICON_TILE_SIZE * 4];
    for (uint32_t y = 0; y < ICON_TILE_SIZE; y++) {
        memcpy(tile + (size_t)y * ICON_TILE_SIZE * 4u,
               atlas->rgba + ((size_t)(ty + y) * atlas->width + tx) * 4u,
               ICON_TILE_SIZE * 4u);
    }
    return EncodePngRgba32(tile, ICON_TILE_SIZE, ICON_TILE_SIZE, outSize);
}

static DWORD WINAPI PreloadShnThread(LPVOID param) {
    (void)param;
    EnterCriticalSection(&g_assetLock);
    EnsureShnLoadedLocked();
    LeaveCriticalSection(&g_assetLock);
    return 0;
}

// ---------------------------------------------------------------------------
// Public API
// ---------------------------------------------------------------------------
void GameAssets_Init(const char* rescoreDir) {
    if (!g_assetInited) {
        InitializeCriticalSection(&g_assetLock);
        g_assetInited = true;
    }
    snprintf(g_gameRoot, sizeof(g_gameRoot), "%s", rescoreDir ? rescoreDir : ".");
    char* slash = strrchr(g_gameRoot, '\\');
    char* fslash = strrchr(g_gameRoot, '/');
    if (fslash > slash) slash = fslash;
    if (slash) *slash = '\0';

    HANDLE hThread = CreateThread(NULL, 0, PreloadShnThread, NULL, 0, NULL);
    if (hThread) {
        CloseHandle(hThread);
    }
}

void GameAssets_SetUseDataUrls(bool useDataUrls) {
    g_useDataUrls = useDataUrls;
}

bool GameAssets_IsVirtualPath(const char* relPath, size_t relLen) {
    if (!relPath) return false;
    while (relLen > 0 && (*relPath == '/' || *relPath == '\\')) {
        relPath++;
        relLen--;
    }
    return relLen >= 11 && strncmp(relPath, "game-asset/", 11) == 0;
}

static const char* StripVirtualPrefix(const char* relPath, size_t relLen, size_t* outLen) {
    while (relLen > 0 && (*relPath == '/' || *relPath == '\\')) {
        relPath++;
        relLen--;
    }
    if (relLen >= 11 && strncmp(relPath, "game-asset/", 11) == 0) {
        *outLen = relLen - 11;
        return relPath + 11;
    }
    *outLen = 0;
    return NULL;
}

bool GameAssets_Exists(const char* relPath, size_t relLen) {
    size_t subLen = 0;
    const char* sub = StripVirtualPrefix(relPath, relLen, &subLen);
    if (!sub || subLen == 0) return false;
    return (subLen >= 5 && strncmp(sub, "icon/", 5) == 0) ||
           (subLen >= 13 && strncmp(sub, "mob-portrait/", 13) == 0) ||
           (subLen >= 9 && strncmp(sub, "item/inx/", 9) == 0) ||
           (subLen >= 8 && strncmp(sub, "item/id/", 8) == 0) ||
           (subLen >= 8 && strncmp(sub, "mob/inx/", 8) == 0) ||
           (subLen >= 7 && strncmp(sub, "mob/id/", 7) == 0);
}

const char* GameAssets_GetMimeType(const char* relPath, size_t relLen) {
    size_t subLen = 0;
    const char* sub = StripVirtualPrefix(relPath, relLen, &subLen);
    if (sub && ((subLen >= 5 && strncmp(sub, "icon/", 5) == 0) ||
                (subLen >= 13 && strncmp(sub, "mob-portrait/", 13) == 0))) {
        return "image/png";
    }
    return "application/json";
}

uint8_t* GameAssets_Open(const char* relPath, size_t relLen, size_t* outSize) {
    *outSize = 0;
    size_t subLen = 0;
    const char* sub = StripVirtualPrefix(relPath, relLen, &subLen);
    if (!sub || subLen == 0) return NULL;

    // 1. game-asset/icon/<IconFile>/<IconIndex>.png
    if (subLen > 5 && strncmp(sub, "icon/", 5) == 0) {
        char buf[160];
        size_t n = subLen - 5;
        if (n >= sizeof(buf)) return NULL;
        memcpy(buf, sub + 5, n);
        buf[n] = '\0';

        char* slash = strchr(buf, '/');
        if (!slash || slash == buf) return NULL;
        *slash = '\0';
        const char* iconFile = buf;
        uint32_t iconIdx = (uint32_t)strtoul(slash + 1, NULL, 10);

        EnterCriticalSection(&g_assetLock);
        uint8_t* png = EncodeIconPngLocked(iconFile, iconIdx, outSize);
        LeaveCriticalSection(&g_assetLock);
        return png;
    }

    // 2. game-asset/item/inx/<InxName>.json
    if (subLen > 9 && strncmp(sub, "item/inx/", 9) == 0) {
        char key[64];
        size_t n = subLen - 9;
        if (n > 5 && strncmp(sub + subLen - 5, ".json", 5) == 0) n -= 5;
        if (n == 0 || n >= sizeof(key)) return NULL;
        memcpy(key, sub + 9, n);
        key[n] = '\0';

        EnterCriticalSection(&g_assetLock);
        const GameItemEntry* e = FindItemByInxLocked(key);
        if (!e) {
            LeaveCriticalSection(&g_assetLock);
            return NULL;
        }
        StrBuf sb = { 0 };
        SbAppendItemJson(&sb, e);
        LeaveCriticalSection(&g_assetLock);
        *outSize = sb.len;
        return (uint8_t*)sb.data;
    }

    // 3. game-asset/item/id/<ID>.json
    if (subLen > 8 && strncmp(sub, "item/id/", 8) == 0) {
        char key[32];
        size_t n = subLen - 8;
        if (n > 5 && strncmp(sub + subLen - 5, ".json", 5) == 0) n -= 5;
        if (n == 0 || n >= sizeof(key)) return NULL;
        memcpy(key, sub + 8, n);
        key[n] = '\0';
        uint16_t id = (uint16_t)strtoul(key, NULL, 10);

        EnterCriticalSection(&g_assetLock);
        const GameItemEntry* e = FindItemByIdLocked(id);
        if (!e) {
            LeaveCriticalSection(&g_assetLock);
            return NULL;
        }
        StrBuf sb = { 0 };
        SbAppendItemJson(&sb, e);
        LeaveCriticalSection(&g_assetLock);
        *outSize = sb.len;
        return (uint8_t*)sb.data;
    }

    // 4. game-asset/mob-portrait/<Portrait>.png
    if (subLen > 13 && strncmp(sub, "mob-portrait/", 13) == 0) {
        char name[64];
        size_t n = subLen - 13;
        if (n > 4 && strncmp(sub + subLen - 4, ".png", 4) == 0) n -= 4;
        if (n == 0 || n >= sizeof(name)) return NULL;
        memcpy(name, sub + 13, n);
        name[n] = '\0';

        EnterCriticalSection(&g_assetLock);
        uint8_t* png = ReadMobPortraitPngLocked(name, outSize);
        LeaveCriticalSection(&g_assetLock);
        return png;
    }

    // 5. game-asset/mob/inx/<InxName>.json
    if (subLen > 8 && strncmp(sub, "mob/inx/", 8) == 0) {
        char key[64];
        size_t n = subLen - 8;
        if (n > 5 && strncmp(sub + subLen - 5, ".json", 5) == 0) n -= 5;
        if (n == 0 || n >= sizeof(key)) return NULL;
        memcpy(key, sub + 8, n);
        key[n] = '\0';

        EnterCriticalSection(&g_assetLock);
        const GameMobEntry* e = FindMobByInxLocked(key);
        if (!e) {
            LeaveCriticalSection(&g_assetLock);
            return NULL;
        }
        StrBuf sb = { 0 };
        SbAppendMobJson(&sb, e);
        LeaveCriticalSection(&g_assetLock);
        *outSize = sb.len;
        return (uint8_t*)sb.data;
    }

    // 6. game-asset/mob/id/<ID>.json
    if (subLen > 7 && strncmp(sub, "mob/id/", 7) == 0) {
        char key[32];
        size_t n = subLen - 7;
        if (n > 5 && strncmp(sub + subLen - 5, ".json", 5) == 0) n -= 5;
        if (n == 0 || n >= sizeof(key)) return NULL;
        memcpy(key, sub + 7, n);
        key[n] = '\0';
        uint16_t id = (uint16_t)strtoul(key, NULL, 10);

        EnterCriticalSection(&g_assetLock);
        const GameMobEntry* e = FindMobByIdLocked(id);
        if (!e) {
            LeaveCriticalSection(&g_assetLock);
            return NULL;
        }
        StrBuf sb = { 0 };
        SbAppendMobJson(&sb, e);
        LeaveCriticalSection(&g_assetLock);
        *outSize = sb.len;
        return (uint8_t*)sb.data;
    }

    return NULL;
}
