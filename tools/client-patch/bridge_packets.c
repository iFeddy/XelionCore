// XelionCore — Main-Thread JS <-> Game Packet Bridge (Win32 x86, pure C)

#include "patch_common.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define FIESTA_ADDR_NET_CLIENT     0x00A6CE1Cu
#define FIESTA_ADDR_SEND_ZONE      0x006D35D0u
#define FIESTA_ADDR_PGNET_HDR      0x008C79D0u
#define FIESTA_ADDR_PGNET_BODY     0x008C7A40u
#define FIESTA_ADDR_PGNET_FLUSH    0x008C7AE0u
#define FIESTA_ADDR_NET_CALL_V6        0x008C7C29u
#define FIESTA_ADDR_LOAD_ATTEND_REWARD 0x0045F66Cu
#define FIESTA_ADDR_ATTEND_ICON_ALERT  0x004D3A70u
#define FIESTA_ADDR_ATTEND_ICON_INIT   0x004D3B10u
#define FIESTA_ADDR_ATTEND_ICON_CLICK  0x004D3E70u
#define FIESTA_ADDR_ATTEND_ICON_DTOR   0x004D40F0u
#define FIESTA_ADDR_CHARSELECT_INIT      0x0040E6E0u
#define FIESTA_ADDR_CHARSELECT_UPDATE    0x00411FF0u
#define FIESTA_ADDR_CHARSELECT_EXIT      0x0040E640u /* called by CharSelectFrameWork::vfunc_10 on any exit */
#define FIESTA_ADDR_CHARSELECT_SLOT_BYTE 0x00A8C4A4u /* *(uint8_t*)(0x00A8C040 + 0x464) */

typedef void     (__thiscall *PFN_AttendIconSetAlert)(void* iconWin, uint8_t active);
typedef uint32_t (__thiscall *PFN_AttendIconInit)(void* iconWin, int a1);
typedef void     (__thiscall *PFN_AttendIconClick)(void* iconWin, int a1, int a2);
typedef void*    (__thiscall *PFN_AttendIconDtor)(void* iconWin, uint8_t flags);
typedef uint32_t (__thiscall *PFN_CharSelectInit)(void* self, void* arg);
typedef void     (__thiscall *PFN_CharSelectUpdate)(void* self, uint32_t dt);
typedef void     (__thiscall *PFN_CharSelectExit)(void* self);

static void*                  g_AttendIconWin         = NULL;
static PFN_AttendIconInit     g_OrigAttendIconInit    = NULL;
static PFN_AttendIconClick    g_OrigAttendIconClick   = NULL;
static PFN_AttendIconDtor     g_OrigAttendIconDtor    = NULL;
static PFN_CharSelectInit     g_OrigCharSelectInit    = NULL;
static PFN_CharSelectUpdate   g_OrigCharSelectUpdate  = NULL;
static PFN_CharSelectExit     g_OrigCharSelectExit    = NULL;

static BOOL    g_InCharSelect       = FALSE;
static uint8_t g_LastCharSelectSlot = 0xFFu;
static char    g_CharSelectJson[8192];
static BOOL    g_CharSelectHasData  = FALSE;
static char    g_MonsterpediaJson[16384];
static BOOL    g_MonsterpediaHasData = FALSE;
static char    g_PetSyncJson[16384];
static BOOL    g_PetSyncHasData      = FALSE;

typedef int (__thiscall *PFN_FiestaSendPacket)(
    void* netClient, uint32_t dept, uint32_t cmd, const void* body, uint32_t bodyLen);
typedef void (__thiscall *PFN_PgNetWrite)(void* pgNet, const void* data, uint32_t len);
typedef uint8_t (__thiscall *PFN_PgNetFlush)(void* pgNet);

typedef uint8_t (__thiscall *PFN_NetVfunc6)(
    void* netObj, uint32_t dept, uint32_t cmd, uint32_t bodyLen, const uint8_t* body);

// Caché del estado de asistencia de la sesión activa
static BOOL     g_AttendHasCache = FALSE;
static uint8_t  g_AttendCurIndex = 0;
static uint8_t  g_AttendEarned[28];
static uint8_t  g_AttendClaimed[255];
static uint8_t  g_AttendClaimedCount = 0;
static DWORD    g_AttendStartTick = 0;

// Ensamblador de chunks para PROTO_NC_XELION_SHOP_CATALOG_ACK (0x1385)
static char*    g_ShopCatBuf = NULL;
static size_t   g_ShopCatLen = 0;
static size_t   g_ShopCatCap = 0;
static uint16_t g_ShopCatExpectIdx = 0;

static int ExtractJsonInt(const char* json, const char* key, int defaultVal) {
    if (json == NULL || key == NULL) return defaultVal;
    char pattern[64];
    snprintf(pattern, sizeof(pattern), "\"%s\"", key);
    const char* p = strstr(json, pattern);
    if (p == NULL) return defaultVal;
    p = strchr(p + strlen(pattern), ':');
    if (p == NULL) return defaultVal;
    char* endPtr = NULL;
    long val = strtol(p + 1, &endPtr, 10);
    if (endPtr == p + 1) return defaultVal;
    return (int)val;
}

static void EmitAttendanceSyncToJS(void) {
    if (!g_AttendHasCache) return;

    DWORD elapsedSec = (GetTickCount() - g_AttendStartTick) / 1000u;
    char json[1536];
    int pos = snprintf(
        json, sizeof(json),
        "{\"curIndex\":%u,\"elapsedSeconds\":%lu,\"earnedDays\":[",
        (unsigned)g_AttendCurIndex, (unsigned long)elapsedSec);

    int first = 1;
    for (uint32_t i = 0; i < 28u; ++i) {
        if (g_AttendEarned[i] != 0) {
            pos += snprintf(json + pos, sizeof(json) - (size_t)pos,
                            "%s%u", first ? "" : ",", (unsigned)(i + 1u));
            first = 0;
        }
    }

    pos += snprintf(json + pos, sizeof(json) - (size_t)pos, "],\"claimedRewards\":[");
    first = 1;
    for (uint32_t i = 0; i < (uint32_t)g_AttendClaimedCount; ++i) {
        pos += snprintf(json + pos, sizeof(json) - (size_t)pos,
                        "%s%u", first ? "" : ",", (unsigned)g_AttendClaimed[i]);
        first = 0;
    }

    snprintf(json + pos, sizeof(json) - (size_t)pos, "]}");
    PatchUltralight_SendGameToJS("attendance:sync", json);
}

static BOOL IsRewardClaimedInCache(uint8_t rewardId) {
    for (uint32_t i = 0; i < (uint32_t)g_AttendClaimedCount; ++i) {
        if (g_AttendClaimed[i] == rewardId) return TRUE;
    }
    return FALSE;
}

static BOOL HasClaimableAttendanceReward(void) {
    if (!g_AttendHasCache) return FALSE;
    uint32_t totalEarned = 0;
    for (uint32_t i = 0; i < 28u; ++i) {
        if (g_AttendEarned[i] != 0) {
            totalEarned++;
            if (!IsRewardClaimedInCache((uint8_t)(i + 1u))) return TRUE;
        }
    }
    // Hitos semanales (101=Sem1, 102=Sem2, 103=Sem3) y mes completo (128=28 días)
    for (uint32_t w = 0; w < 3u; ++w) {
        BOOL weekFull = TRUE;
        for (uint32_t d = w * 7u; d < (w + 1u) * 7u; ++d) {
            if (g_AttendEarned[d] == 0) { weekFull = FALSE; break; }
        }
        if (weekFull && !IsRewardClaimedInCache((uint8_t)(101u + w))) return TRUE;
    }
    if (totalEarned >= 28u && !IsRewardClaimedInCache(128u)) return TRUE;
    return FALSE;
}

static void SyncAttendIconWin(void) {
    if (!g_AttendIconWin || !g_AttendHasCache) return;
    uint8_t* icon = (uint8_t*)g_AttendIconWin;
    *(uint16_t*)(icon + 0x1C) &= (uint16_t)~1u; // visible en el HUD
    *(uint8_t*)(icon + 0x164) = 1u;             // habilitado
    PFN_AttendIconSetAlert setAlert = (PFN_AttendIconSetAlert)(uintptr_t)FIESTA_ADDR_ATTEND_ICON_ALERT;
    setAlert(g_AttendIconWin, HasClaimableAttendanceReward() ? 1u : 0u);
}

static uint32_t __thiscall Hook_AttendIconInit(void* self, int a1) {
    uint32_t res = g_OrigAttendIconInit(self, a1);
    if (res & 0xFFu) {
        g_AttendIconWin = self;
        SyncAttendIconWin();
    }
    return res;
}

static void __thiscall Hook_AttendIconClick(void* self, int a1, int a2) {
    g_AttendIconWin = self;
    if (a1 == 0) {
        XelionLog("[Bridge] AttendIconWin clicked -> sending attendance:toggle");
        PatchUltralight_SendGameToJS("attendance:toggle", "{}");
        return;
    }
    if (g_OrigAttendIconClick) {
        g_OrigAttendIconClick(self, a1, a2);
    }
}

static void* __thiscall Hook_AttendIconDtor(void* self, uint8_t flags) {
    if (g_AttendIconWin == self) {
        g_AttendIconWin = NULL;
    }
    return g_OrigAttendIconDtor(self, flags);
}

static void EmitCharSelectSlotToJS(uint8_t slot) {
    if (slot < 6u) {
        char json[64];
        snprintf(json, sizeof(json), "{\"slot\":%u}", (unsigned)slot);
        PatchUltralight_SendGameToJS("charselect:select", json);
    } else {
        PatchUltralight_SendGameToJS("charselect:hide", "{}");
    }
}

static BOOL SendToWorldSocket(uint8_t dept, uint16_t cmd, const void* body, uint16_t bodyLen);

static uint32_t __thiscall Hook_CharSelectInit(void* self, void* arg) {
    uint32_t res = g_OrigCharSelectInit(self, arg);
    if (res & 0xFFu) {
        g_InCharSelect = TRUE;
        g_LastCharSelectSlot = 0xFFu;
        PatchUltralight_SendGameToJS("charselect:hide", "{}");
        if (g_CharSelectHasData) {
            PatchUltralight_SendGameToJS("charselect:data", g_CharSelectJson);
        }
        BOOL reqSent = SendToWorldSocket(63u, 2u, NULL, 0u); // 0xFC02: pedir resumen actualizado a WorldService
        XelionLog("[Bridge] CharSelectInit -> sent 0xFC02=%d", (int)reqSent);
    }
    return res;
}

static void __thiscall Hook_CharSelectUpdate(void* self, uint32_t dt) {
    g_OrigCharSelectUpdate(self, dt);
    if (!g_InCharSelect) return;

    uint8_t curSlot = *(const volatile uint8_t*)(uintptr_t)FIESTA_ADDR_CHARSELECT_SLOT_BYTE;
    if (curSlot != g_LastCharSelectSlot) {
        g_LastCharSelectSlot = curSlot;
        XelionLog("[Bridge] CharSelect slot changed -> %u", (unsigned)curSlot);
        EmitCharSelectSlotToJS(curSlot);
    }
}

static void __thiscall Hook_CharSelectExit(void* self) {
    if (g_InCharSelect) {
        g_InCharSelect = FALSE;
        g_LastCharSelectSlot = 0xFFu;
        XelionLog("[Bridge] CharSelectExit -> charselect:hide");
        PatchUltralight_SendGameToJS("charselect:hide", "{}");
    }
    g_OrigCharSelectExit(self);
}

static void AddClaimedRewardToCache(uint8_t rewardId) {
    for (uint32_t i = 0; i < (uint32_t)g_AttendClaimedCount; ++i) {
        if (g_AttendClaimed[i] == rewardId) return;
    }
    if (g_AttendClaimedCount < 255u) {
        g_AttendClaimed[g_AttendClaimedCount++] = rewardId;
    }
}

static BOOL SendToWorldSocket(uint8_t dept, uint16_t cmd, const void* body, uint16_t bodyLen) {
    uint8_t* netClient = (uint8_t*)(uintptr_t)FIESTA_ADDR_NET_CLIENT;
    void* worldPgNet = *(void**)(netClient + 0x20);
    if (worldPgNet == NULL) {
        XelionLog("[Bridge] World PgNet socket is NULL (dept=%u cmd=%u)", (unsigned)dept, (unsigned)cmd);
        return FALSE;
    }

    uint16_t header = (uint16_t)(((uint16_t)(dept & 0x3Fu) << 10) | (cmd & 0x3FFu));
    PFN_PgNetWrite fnHdr = (PFN_PgNetWrite)(uintptr_t)FIESTA_ADDR_PGNET_HDR;
    PFN_PgNetWrite fnBody = (PFN_PgNetWrite)(uintptr_t)FIESTA_ADDR_PGNET_BODY;
    PFN_PgNetFlush fnFlush = (PFN_PgNetFlush)(uintptr_t)FIESTA_ADDR_PGNET_FLUSH;

    fnHdr(worldPgNet, &header, 2u);
    if (body != NULL && bodyLen > 0) {
        fnBody(worldPgNet, body, (uint32_t)bodyLen);
    } else {
        uint8_t dummy = 0;
        fnBody(worldPgNet, &dummy, 1u);
    }
    fnFlush(worldPgNet);
    return TRUE;
}

BOOL BridgePackets_SendRaw(uint8_t dept, uint16_t cmd, const void* body, uint16_t bodyLen) {
    if ((dept & 0x3Fu) == 4u) {
        return SendToWorldSocket(dept, cmd, body, bodyLen);
    }
    void* netClient = (void*)(uintptr_t)FIESTA_ADDR_NET_CLIENT;
    PFN_FiestaSendPacket fn = (PFN_FiestaSendPacket)(uintptr_t)FIESTA_ADDR_SEND_ZONE;
    return fn(netClient, (uint32_t)(dept & 0x3Fu), (uint32_t)(cmd & 0x3FFu), body, (uint32_t)bodyLen) != 0;
}

void BridgePackets_SendWaterClickProbe(HWND hwnd, int mx, int my) {
    if (g_InCharSelect) return;
    void* cam = *(void* const*)(uintptr_t)0x00B19EA8u;
    if (cam == NULL) return;

    float w = 0.0f, h = 0.0f;
    RECT rc;
    if (hwnd != NULL && GetClientRect(hwnd, &rc) && rc.right > 0 && rc.bottom > 0) {
        w = (float)rc.right;
        h = (float)rc.bottom;
    } else {
        uint32_t sw = *(const uint32_t*)(uintptr_t)0x00A77A04u;
        uint32_t sh = *(const uint32_t*)(uintptr_t)0x00A77A08u;
        if (sw == 0 || sh == 0) return;
        w = (float)sw;
        h = (float)sh;
    }
    if (mx < 0 || my < 0 || (float)mx > w || (float)my > h) return;

    // NiCamera::m_aafWorldToCam[4][4] en cam + 0xB0 (verificado en 0x008273d0 / 0x008B6F70)
    const float* m = (const float*)((const uint8_t*)cam + 0xB0);
    float buf[14];
    buf[0]  = (float)mx / w;
    buf[1]  = 1.0f - ((float)my / h);
    buf[2]  = m[0];  buf[3]  = m[1];  buf[4]  = m[2];  buf[5]  = m[3];   // row 0
    buf[6]  = m[4];  buf[7]  = m[5];  buf[8]  = m[6];  buf[9]  = m[7];   // row 1
    buf[10] = m[12]; buf[11] = m[13]; buf[12] = m[14]; buf[13] = m[15];  // row 3
    BridgePackets_SendRaw(63u, 10u, buf, (uint16_t)sizeof(buf)); // 0xFC0A (C2S)
}

static BOOL OnNetPacketDecoded(uint32_t dept, uint32_t cmd,
                               const uint8_t* body, uint32_t bodyLen) {
    // XelionCore custom S2C: dept 63, cmd 1 (0xFC01) -> resumen extendido de selección de personajes (JSON)
    if (dept == 63u && cmd == 1u) {
        if (body != NULL && bodyLen > 0u) {
            uint32_t copyLen = bodyLen;
            if (copyLen >= sizeof(g_CharSelectJson)) {
                copyLen = (uint32_t)(sizeof(g_CharSelectJson) - 1u);
            }
            memcpy(g_CharSelectJson, body, copyLen);
            g_CharSelectJson[copyLen] = '\0';
            g_CharSelectHasData = TRUE;
            XelionLog("[Bridge] Recv 0xFC01 charselect:data (%u bytes)", (unsigned)copyLen);
            PatchUltralight_SendGameToJS("charselect:data", g_CharSelectJson);
            if (g_InCharSelect && g_LastCharSelectSlot < 6u) {
                EmitCharSelectSlotToJS(g_LastCharSelectSlot);
            }
        }
        return TRUE;
    }

    // XelionCore custom S2C: dept 63, cmd 3 (0xFC03) -> Monstruopedia de la cuenta (JSON)
    if (dept == 63u && cmd == 3u) {
        if (body != NULL && bodyLen > 0u) {
            uint32_t copyLen = bodyLen;
            if (copyLen >= sizeof(g_MonsterpediaJson)) {
                copyLen = (uint32_t)(sizeof(g_MonsterpediaJson) - 1u);
            }
            memcpy(g_MonsterpediaJson, body, copyLen);
            g_MonsterpediaJson[copyLen] = '\0';
            g_MonsterpediaHasData = TRUE;
            XelionLog("[Bridge] Recv 0xFC03 monsterpedia:sync (%u bytes)", (unsigned)copyLen);
            PatchUltralight_SendGameToJS("monsterpedia:sync", g_MonsterpediaJson);
        }
        return TRUE;
    }

    // XelionCore custom S2C: dept 63, cmd 5 (0xFC05) -> Estado en vivo de la mascota invocada (JSON)
    if (dept == 63u && cmd == 5u) {
        if (body != NULL && bodyLen > 0u) {
            uint32_t copyLen = bodyLen;
            if (copyLen >= sizeof(g_PetSyncJson)) {
                copyLen = (uint32_t)(sizeof(g_PetSyncJson) - 1u);
            }
            memcpy(g_PetSyncJson, body, copyLen);
            g_PetSyncJson[copyLen] = '\0';
            g_PetSyncHasData = TRUE;
            PatchUltralight_SendGameToJS("pet:sync", g_PetSyncJson);
        }
        return TRUE;
    }

    // XelionCore custom S2C: dept 63, cmd 8 (0xFC08) -> Tag flotante <de NombreDueño> sobre mascotas
    if (dept == 63u && cmd == 8u && body != NULL && bodyLen >= 1u) {
        uint8_t count = body[0];
        XelionLog("[Bridge] Recv 0xFC08 count=%u", (unsigned)count);
        uint32_t off = 1u;
        for (uint8_t i = 0; i < count && off + 22u <= bodyLen; ++i, off += 22u) {
            uint16_t handle = (uint16_t)(body[off] | (body[off + 1u] << 8));
            char owner[21];
            memcpy(owner, body + off + 2u, 20u);
            owner[20] = '\0';
            PatchPetTag_Set(handle, owner);
        }
        return TRUE;
    }

    // XelionCore custom S2C: dept 63, cmd 9 (0xFC09) -> Alerta UI de zona de pesca (JSON)
    if (dept == 63u && cmd == 9u) {
        if (body != NULL && bodyLen > 0u) {
            char fishJson[2048];
            uint32_t copyLen = bodyLen;
            if (copyLen >= sizeof(fishJson)) {
                copyLen = (uint32_t)(sizeof(fishJson) - 1u);
            }
            memcpy(fishJson, body, copyLen);
            fishJson[copyLen] = '\0';
            XelionLog("[Bridge] Recv 0xFC09 fishing:zoneAlert (%u bytes)", (unsigned)copyLen);
            PatchUltralight_SendGameToJS("fishing:zoneAlert", fishJson);
        }
        return TRUE;
    }

    // PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E -> dept 7, cmd 14): limpiar tag si era una mascota
    if (dept == 7u && cmd == 14u && body != NULL && bodyLen >= 2u) {
        uint16_t handle = (uint16_t)(body[0] | (body[1] << 8));
        PatchPetTag_Remove(handle);
        return FALSE; // dejar que Fiesta.bin procese el despawn normalmente
    }

    if (dept != 4u) return FALSE;

    // PROTO_NC_CHAR_EVENT_ATTENDANCE_LIST_CLIENT_CMD (0x10ED -> dept 4, cmd 237)
    // Consumido por el bridge: la UI Ultralight reemplaza la ventana nativa de asistencia
    // (evita que Fiesta.exe crashee al buscar rewardIds diarios 1..28 en AttendReward.shn).
    if (cmd == 237u && body != NULL && bodyLen >= 66u) {
        uint8_t newCurIdx = body[36];
        if (!g_AttendHasCache || newCurIdx != g_AttendCurIndex) {
            g_AttendStartTick = GetTickCount();
        }
        g_AttendHasCache = TRUE;
        g_AttendCurIndex = newCurIdx;
        memcpy(g_AttendEarned, body + 37, 28u);

        uint8_t rewNum = body[65];
        if ((uint32_t)rewNum > bodyLen - 66u) {
            rewNum = (uint8_t)(bodyLen - 66u);
        }
        g_AttendClaimedCount = rewNum;
        if (rewNum > 0) {
            memcpy(g_AttendClaimed, body + 66, rewNum);
        }

        XelionLog("[Bridge] Recv 0x10ED curIdx=%u rewNum=%u", (unsigned)newCurIdx, (unsigned)rewNum);
        SyncAttendIconWin();
        EmitAttendanceSyncToJS();
        return TRUE;
    }

    // PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_ACK (0x10F2 -> dept 4, cmd 242)
    if (cmd == 242u && body != NULL && bodyLen >= 4u) {
        uint8_t index = body[0];
        uint8_t rewardId = body[1];
        uint16_t errCode = (uint16_t)(body[2] | (body[3] << 8));
        char json[160];
        if (errCode == 0) {
            AddClaimedRewardToCache(rewardId);
            SyncAttendIconWin();
            snprintf(json, sizeof(json),
                     "{\"ok\":true,\"index\":%u,\"rewardId\":%u}",
                     (unsigned)index, (unsigned)rewardId);
        } else {
            snprintf(json, sizeof(json),
                     "{\"ok\":false,\"index\":%u,\"rewardId\":%u,\"error\":%u}",
                     (unsigned)index, (unsigned)rewardId, (unsigned)errCode);
        }
        XelionLog("[Bridge] Recv 0x10F2 -> attendance:claimed %s", json);
        PatchUltralight_SendGameToJS("attendance:claimed", json);
        return TRUE;
    }

    // PROTO_NC_CHAR_EVENT_ATTENDANCE_CHECK_CMD (0x10F4 -> dept 4, cmd 244)
    if (cmd == 244u) {
        return TRUE;
    }

    // PROTO_NC_CHAR_EVENT_ATTENDANCE_CHANGE_DAY_CMD (0x10F5 -> dept 4, cmd 245)
    if (cmd == 245u && body != NULL && bodyLen >= 1u) {
        g_AttendCurIndex = body[0];
        g_AttendStartTick = GetTickCount();
        EmitAttendanceSyncToJS();
        return TRUE;
    }

    // PROTO_NC_CHER_EVENT_ATTENDANCE_CHANGE_START_CMD (0x10F6 -> dept 4, cmd 246)
    if (cmd == 246u) {
        g_AttendCurIndex = 0;
        memset(g_AttendEarned, 0, sizeof(g_AttendEarned));
        g_AttendClaimedCount = 0;
        g_AttendStartTick = GetTickCount();
        EmitAttendanceSyncToJS();
        return TRUE;
    }

    // PROTO_NC_XELION_SHOP_CATALOG_ACK (0x1385 -> dept 4, cmd 901)
    // Formato: [uint16 chunkIdx][uint16 totalChunks][jsonBytes...]
    if (cmd == 901u && body != NULL && bodyLen >= 4u) {
        uint16_t chunkIdx    = (uint16_t)(body[0] | (body[1] << 8));
        uint16_t totalChunks = (uint16_t)(body[2] | (body[3] << 8));
        const uint8_t* chunkData = body + 4;
        uint32_t chunkLen = bodyLen - 4u;

        if (chunkIdx == 0) {
            g_ShopCatLen = 0;
            g_ShopCatExpectIdx = 0;
        }
        if (chunkIdx == g_ShopCatExpectIdx && totalChunks > 0) {
            size_t needed = g_ShopCatLen + (size_t)chunkLen + 1u;
            if (needed > g_ShopCatCap && needed <= (2u * 1024u * 1024u)) {
                size_t newCap = g_ShopCatCap ? g_ShopCatCap * 2u : 32768u;
                while (newCap < needed) newCap *= 2u;
                char* nb = (char*)realloc(g_ShopCatBuf, newCap);
                if (nb != NULL) {
                    g_ShopCatBuf = nb;
                    g_ShopCatCap = newCap;
                }
            }
            if (g_ShopCatBuf != NULL && g_ShopCatLen + (size_t)chunkLen + 1u <= g_ShopCatCap) {
                memcpy(g_ShopCatBuf + g_ShopCatLen, chunkData, chunkLen);
                g_ShopCatLen += (size_t)chunkLen;
                g_ShopCatBuf[g_ShopCatLen] = '\0';
                g_ShopCatExpectIdx++;

                if (chunkIdx + 1u >= totalChunks) {
                    XelionLog("[Bridge] Recv 0x1385 shop:catalog complete (%u chunks, %u bytes)",
                              (unsigned)totalChunks, (unsigned)g_ShopCatLen);
                    PatchUltralight_SendGameToJS("shop:catalog", g_ShopCatBuf);
                    g_ShopCatLen = 0;
                    g_ShopCatExpectIdx = 0;
                }
            }
        }
        return TRUE;
    }

    // PROTO_NC_XELION_SHOP_BUY_ACK (0x1387 -> dept 4, cmd 903)
    if (cmd == 903u && body != NULL && bodyLen > 0) {
        char* json = (char*)malloc(bodyLen + 1u);
        if (json != NULL) {
            memcpy(json, body, bodyLen);
            json[bodyLen] = '\0';
            XelionLog("[Bridge] Recv 0x1387 shop:buyResult %s", json);
            PatchUltralight_SendGameToJS("shop:buyResult", json);
            free(json);
        }
        return TRUE;
    }

    // PROTO_NC_XELION_SHOP_CHAR_LOOKUP_ACK (0x1389 -> dept 4, cmd 905)
    if (cmd == 905u && body != NULL && bodyLen > 0) {
        char* json = (char*)malloc(bodyLen + 1u);
        if (json != NULL) {
            memcpy(json, body, bodyLen);
            json[bodyLen] = '\0';
            XelionLog("[Bridge] Recv 0x1389 shop:charLookupResult %s", json);
            PatchUltralight_SendGameToJS("shop:charLookupResult", json);
            free(json);
        }
        return TRUE;
    }

    // PROTO_NC_XELION_SHOP_HISTORY_ACK (0x138B -> dept 4, cmd 907)
    if (cmd == 907u && body != NULL && bodyLen > 0) {
        char* json = (char*)malloc(bodyLen + 1u);
        if (json != NULL) {
            memcpy(json, body, bodyLen);
            json[bodyLen] = '\0';
            XelionLog("[Bridge] Recv 0x138B shop:history (%u bytes)", (unsigned)bodyLen);
            PatchUltralight_SendGameToJS("shop:history", json);
            free(json);
        }
        return TRUE;
    }

    // PROTO_NC_XELION_SHOP_LIMITED_ACK (0x138D -> dept 4, cmd 909)
    if (cmd == 909u && body != NULL && bodyLen > 0) {
        char* json = (char*)malloc(bodyLen + 1u);
        if (json != NULL) {
            memcpy(json, body, bodyLen);
            json[bodyLen] = '\0';
            XelionLog("[Bridge] Recv 0x138D shop:limitedItems (%u bytes)", (unsigned)bodyLen);
            PatchUltralight_SendGameToJS("shop:limitedItems", json);
            free(json);
        }
        return TRUE;
    }

    return FALSE;
}

static uint8_t __fastcall Hook_NetCallVfunc6(void* netObj, void** vtable,
                                            uint32_t dept, uint32_t cmd,
                                            uint32_t bodyLen, const uint8_t* body) {
    if (OnNetPacketDecoded(dept, cmd, body, bodyLen)) {
        return 1;
    }
    PFN_NetVfunc6 origFn = (PFN_NetVfunc6)vtable[6];
    return origFn(netObj, dept, cmd, bodyLen, body);
}

void BridgePackets_Install(void) {
    uint8_t* patchSite = (uint8_t*)(uintptr_t)FIESTA_ADDR_NET_CALL_V6;
    if (patchSite[0] != 0x8B || patchSite[1] != 0x42 || patchSite[2] != 0x18 ||
        patchSite[3] != 0xFF || patchSite[4] != 0xD0) {
        XelionLog("[Bridge] Signature mismatch at 0x%08X, skipping recv hook.", FIESTA_ADDR_NET_CALL_V6);
        return;
    }
    DWORD oldProt = 0;
    if (!VirtualProtect(patchSite, 5, PAGE_EXECUTE_READWRITE, &oldProt)) {
        XelionLog("[Bridge] VirtualProtect failed at 0x%08X", FIESTA_ADDR_NET_CALL_V6);
        return;
    }
    int32_t rel = (int32_t)((uintptr_t)&Hook_NetCallVfunc6 - (FIESTA_ADDR_NET_CALL_V6 + 5u));
    patchSite[0] = 0xE8;
    memcpy(patchSite + 1, &rel, sizeof(rel));
    VirtualProtect(patchSite, 5, oldProt, &oldProt);
    FlushInstructionCache(GetCurrentProcess(), patchSite, 5);
    XelionLog("[Bridge] Installed NetCallVfunc6 CALL hook at 0x%08X", FIESTA_ADDR_NET_CALL_V6);

    // Saltar carga nativa de AttendReward.shn (0x0045F66C -> 0x0045F6A8):
    // la UI de Asistencia y sus premios se gestionan 100% en AttendanceReward.json + Ultralight.
    uint8_t* attendSite = (uint8_t*)(uintptr_t)FIESTA_ADDR_LOAD_ATTEND_REWARD;
    if (attendSite[0] == 0x6A && attendSite[1] == 0x01 && attendSite[2] == 0x68 &&
        attendSite[3] == 0xE0 && attendSite[4] == 0x46 && attendSite[5] == 0x97 && attendSite[6] == 0x00) {
        DWORD attendProt = 0;
        if (VirtualProtect(attendSite, 2, PAGE_EXECUTE_READWRITE, &attendProt)) {
            attendSite[0] = 0xEB; // JMP SHORT +0x3A -> 0x0045F6A8 (KQVoteDesc.shn)
            attendSite[1] = 0x3A;
            VirtualProtect(attendSite, 2, attendProt, &attendProt);
            FlushInstructionCache(GetCurrentProcess(), attendSite, 2);
            XelionLog("[Bridge] Patched AttendReward.shn loader skip at 0x%08X", FIESTA_ADDR_LOAD_ATTEND_REWARD);
        }
    }

    // Hooks de AttendIconWin (slime del HUD): capturar instancia, mostrar/encender según premios
    // disponibles y redirigir el click a nuestra UI Ultralight en vez de AttendCheckWin nativo.
    const uint8_t* initFn = (const uint8_t*)(uintptr_t)FIESTA_ADDR_ATTEND_ICON_INIT;
    if (initFn[0] == 0x55 && initFn[1] == 0x8B && initFn[2] == 0xEC &&
        initFn[3] == 0x6A && initFn[4] == 0xFF) {
        g_OrigAttendIconInit = (PFN_AttendIconInit)XelionInstallDetour(
            FIESTA_ADDR_ATTEND_ICON_INIT, (void*)Hook_AttendIconInit, 5);
    }
    const uint8_t* clickFn = (const uint8_t*)(uintptr_t)FIESTA_ADDR_ATTEND_ICON_CLICK;
    if (clickFn[0] == 0x55 && clickFn[1] == 0x8B && clickFn[2] == 0xEC &&
        clickFn[3] == 0x83 && clickFn[4] == 0x7D && clickFn[5] == 0x08 && clickFn[6] == 0x00) {
        g_OrigAttendIconClick = (PFN_AttendIconClick)XelionInstallDetour(
            FIESTA_ADDR_ATTEND_ICON_CLICK, (void*)Hook_AttendIconClick, 7);
    }
    const uint8_t* dtorFn = (const uint8_t*)(uintptr_t)FIESTA_ADDR_ATTEND_ICON_DTOR;
    if (dtorFn[0] == 0x55 && dtorFn[1] == 0x8B && dtorFn[2] == 0xEC &&
        dtorFn[3] == 0x56 && dtorFn[4] == 0x8B && dtorFn[5] == 0xF1) {
        g_OrigAttendIconDtor = (PFN_AttendIconDtor)XelionInstallDetour(
            FIESTA_ADDR_ATTEND_ICON_DTOR, (void*)Hook_AttendIconDtor, 6);
    }
    XelionLog("[Bridge] Installed AttendIconWin hooks: init=%p click=%p dtor=%p",
              (void*)g_OrigAttendIconInit, (void*)g_OrigAttendIconClick, (void*)g_OrigAttendIconDtor);

    // Hooks de CharSelectFrameWork / CharSelectInfoWin para el panel extendido top-right
    const uint8_t* csInit = (const uint8_t*)(uintptr_t)FIESTA_ADDR_CHARSELECT_INIT;
    if (csInit[0] == 0x55 && csInit[1] == 0x8B && csInit[2] == 0xEC &&
        csInit[3] == 0x83 && csInit[4] == 0xEC && csInit[5] == 0x08) {
        g_OrigCharSelectInit = (PFN_CharSelectInit)XelionInstallDetour(
            FIESTA_ADDR_CHARSELECT_INIT, (void*)Hook_CharSelectInit, 6);
    }
    const uint8_t* csUpd = (const uint8_t*)(uintptr_t)FIESTA_ADDR_CHARSELECT_UPDATE;
    if (csUpd[0] == 0x55 && csUpd[1] == 0x8B && csUpd[2] == 0xEC &&
        csUpd[3] == 0x83 && csUpd[4] == 0xEC && csUpd[5] == 0x18) {
        g_OrigCharSelectUpdate = (PFN_CharSelectUpdate)XelionInstallDetour(
            FIESTA_ADDR_CHARSELECT_UPDATE, (void*)Hook_CharSelectUpdate, 6);
    }
    const uint8_t* csExit = (const uint8_t*)(uintptr_t)FIESTA_ADDR_CHARSELECT_EXIT;
    if (csExit[0] == 0x53 && csExit[1] == 0x56 && csExit[2] == 0x8B &&
        csExit[3] == 0xF1 && csExit[4] == 0x8B && csExit[5] == 0x8E) {
        g_OrigCharSelectExit = (PFN_CharSelectExit)XelionInstallDetour(
            FIESTA_ADDR_CHARSELECT_EXIT, (void*)Hook_CharSelectExit, 10);
    }
    XelionLog("[Bridge] Installed CharSelect hooks: init=%p update=%p exit=%p",
              (void*)g_OrigCharSelectInit, (void*)g_OrigCharSelectUpdate, (void*)g_OrigCharSelectExit);
}

void BridgePackets_OnJSEvent(const char* eventName, const char* jsonPayload) {
    if (eventName == NULL) return;
    if (jsonPayload == NULL) jsonPayload = "{}";

    if (strcmp(eventName, "ui:ping") == 0) {
        char reply[512];
        snprintf(reply, sizeof(reply),
                 "{\"ok\":true,\"tick\":%lu,\"echo\":%s}",
                 (unsigned long)GetTickCount(),
                 jsonPayload[0] ? jsonPayload : "null");
        PatchUltralight_SendGameToJS("game:pong", reply);
        return;
    }

    if (strcmp(eventName, "attendance:requestSync") == 0) {
        EmitAttendanceSyncToJS();
        return;
    }

    if (strcmp(eventName, "charselect:requestSync") == 0) {
        if (g_CharSelectHasData) {
            PatchUltralight_SendGameToJS("charselect:data", g_CharSelectJson);
        } else if (g_InCharSelect) {
            SendToWorldSocket(63u, 2u, NULL, 0u);
        }
        if (g_InCharSelect && g_LastCharSelectSlot < 6u) {
            EmitCharSelectSlotToJS(g_LastCharSelectSlot);
        } else {
            PatchUltralight_SendGameToJS("charselect:hide", "{}");
        }
        return;
    }

    if (strcmp(eventName, "monsterpedia:requestSync") == 0) {
        if (g_MonsterpediaHasData) {
            PatchUltralight_SendGameToJS("monsterpedia:sync", g_MonsterpediaJson);
        }
        BOOL sent = SendToWorldSocket(63u, 4u, NULL, 0u); // 0xFC04: consultar tMonsterpedia por cuenta
        XelionLog("[Bridge] JS monsterpedia:requestSync -> sent 0xFC04=%d", (int)sent);
        return;
    }

    if (strcmp(eventName, "ui:windowState") == 0) {
        int openCount = ExtractJsonInt(jsonPayload, "openCount", 0);
        PatchUltralight_SetOpenWindowCount(openCount);
        return;
    }

    if (strcmp(eventName, "pet:requestSync") == 0) {
        if (g_PetSyncHasData) {
            PatchUltralight_SendGameToJS("pet:sync", g_PetSyncJson);
        }
        uint8_t dummy = 0;
        BOOL sent = BridgePackets_SendRaw(63u, 6u, &dummy, 1u); // 0xFC06: solicitar estado de pet invocada
        XelionLog("[Bridge] JS pet:requestSync -> sent 0xFC06=%d", (int)sent);
        return;
    }

    if (strcmp(eventName, "pet:summon") == 0 ||
        strcmp(eventName, "pet:unsummon") == 0 ||
        strcmp(eventName, "pet:setMode") == 0) {
        size_t len = strlen(jsonPayload);
        if (len > 512u) len = 512u;
        BOOL sent = BridgePackets_SendRaw(63u, 7u, jsonPayload, (uint16_t)len); // 0xFC07: acciones de pet UI
        XelionLog("[Bridge] JS %s (%u bytes) -> sent 0xFC07=%d", eventName, (unsigned)len, (int)sent);
        return;
    }

    if (strcmp(eventName, "attendance:claim") == 0) {
        int day = ExtractJsonInt(jsonPayload, "day", 0);
        int index = ExtractJsonInt(jsonPayload, "index", day > 0 ? day - 1 : 0);
        int rewardId = ExtractJsonInt(jsonPayload, "rewardId", day > 0 ? day : 1);
        if (index < 0) index = 0;
        if (index > 255) index = 255;
        if (rewardId < 1) rewardId = 1;
        if (rewardId > 255) rewardId = 255;

        uint8_t pktBody[2];
        pktBody[0] = (uint8_t)index;
        pktBody[1] = (uint8_t)rewardId;
        BOOL sent = BridgePackets_SendRaw(4u, 241u, pktBody, 2u); // 0x10F1
        XelionLog("[Bridge] JS attendance:claim index=%d rewardId=%d -> sent=%d", index, rewardId, (int)sent);
        return;
    }

    if (strcmp(eventName, "shop:requestCatalog") == 0) {
        uint8_t dummy = 0;
        BOOL sent = BridgePackets_SendRaw(4u, 900u, &dummy, 1u); // 0x1384
        XelionLog("[Bridge] JS shop:requestCatalog -> sent=%d", (int)sent);
        return;
    }

    if (strcmp(eventName, "shop:buy") == 0) {
        size_t len = strlen(jsonPayload);
        if (len > 4096u) len = 4096u;
        BOOL sent = BridgePackets_SendRaw(4u, 902u, jsonPayload, (uint16_t)len); // 0x1386
        XelionLog("[Bridge] JS shop:buy (%u bytes) -> sent=%d", (unsigned)len, (int)sent);
        return;
    }

    if (strcmp(eventName, "shop:lookupChar") == 0) {
        size_t len = strlen(jsonPayload);
        if (len > 512u) len = 512u;
        BOOL sent = BridgePackets_SendRaw(4u, 904u, jsonPayload, (uint16_t)len); // 0x1388
        XelionLog("[Bridge] JS shop:lookupChar (%u bytes) -> sent=%d", (unsigned)len, (int)sent);
        return;
    }

    if (strcmp(eventName, "shop:requestHistory") == 0) {
        uint8_t dummy = 0;
        BOOL sent = BridgePackets_SendRaw(4u, 906u, &dummy, 1u); // 0x138A
        XelionLog("[Bridge] JS shop:requestHistory -> sent=%d", (int)sent);
        return;
    }

    if (strcmp(eventName, "shop:requestLimited") == 0) {
        uint8_t dummy = 0;
        BOOL sent = BridgePackets_SendRaw(4u, 908u, &dummy, 1u); // 0x138C
        XelionLog("[Bridge] JS shop:requestLimited -> sent=%d", (int)sent);
        return;
    }
}