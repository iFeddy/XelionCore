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
#define FIESTA_ADDR_NET_CALL_V6    0x008C7C29u
#define ATTEND_KEEP_SECONDS        1800u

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
        "{\"curIndex\":%u,\"keepSeconds\":%u,\"elapsedSeconds\":%lu,\"earnedDays\":[",
        (unsigned)g_AttendCurIndex, (unsigned)ATTEND_KEEP_SECONDS, (unsigned long)elapsedSec);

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
    fnBody(worldPgNet, body, (uint32_t)bodyLen);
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

static BOOL OnNetPacketDecoded(uint32_t dept, uint32_t cmd,
                               const uint8_t* body, uint32_t bodyLen) {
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
}