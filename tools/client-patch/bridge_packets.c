// XelionCore — Main-Thread JS <-> Game Packet Bridge (Win32 x86)
//
// Executed exclusively on Fiesta.bin's main render thread (drained at the start
// of Hook_EndScene in patch_ultralight.c), making it 100% safe to invoke Fiesta's
// native SendPacket function (0x006d35d0) and game singletons.

#include "patch_common.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

// Native Fiesta.bin packet sender (verified in Fiesta.bin):
//   int __thiscall NetClient::SendPacket(void* this, uint16_t opcode, const void* body, uint16_t bodyLen)
// Note: Exposed behind a safe helper so U6 feature handlers can dispatch official
// PROTO_NC_* packets once the active NetClient instance pointer is bound.
#define FIESTA_ADDR_SEND_PACKET 0x006D35D0u

typedef int (__thiscall *PFN_FiestaSendPacket)(
    void* netClient, uint16_t opcode, const void* body, uint16_t bodyLen);

static uint16_t MakeNetCommand(uint8_t department, uint16_t command) {
    return (uint16_t)(((uint16_t)(department & 0x3Fu) << 10) | (command & 0x3FFu));
}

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

// Helper for future PROTO_NC_* packet sends from main thread
BOOL BridgePackets_SendRaw(void* netClient, uint8_t dept, uint16_t cmd,
                           const void* body, uint16_t bodyLen) {
    if (netClient == NULL) return FALSE;
    PFN_FiestaSendPacket fn = (PFN_FiestaSendPacket)(uintptr_t)FIESTA_ADDR_SEND_PACKET;
    uint16_t opcode = MakeNetCommand(dept, cmd);
    return fn(netClient, opcode, body, bodyLen) != 0;
}

void BridgePackets_OnJSEvent(const char* eventName, const char* jsonPayload) {
    if (eventName == NULL) return;
    if (jsonPayload == NULL) jsonPayload = "{}";

    XelionLog("[UI->Game] event='%s' payload=%s", eventName, jsonPayload);

    // Built-in round-trip diagnostic ping/pong (used by Demo & DevDock)
    if (strcmp(eventName, "ui:ping") == 0) {
        char reply[512];
        snprintf(reply, sizeof(reply),
                 "{\"ok\":true,\"tick\":%lu,\"echo\":%s}",
                 (unsigned long)GetTickCount(),
                 jsonPayload[0] ? jsonPayload : "null");
        PatchUltralight_SendGameToJS("game:pong", reply);
        return;
    }

    // Feature event routing stubs (ready for PROTO_NC_* binding):
    if (strcmp(eventName, "shop:buy") == 0) {
        PatchUltralight_SendGameToJS("shop:buyResult",
            "{\"ok\":true,\"message\":\"Compra recibida en main-thread (pendiente enlace NetClient)\"}");
        return;
    }

    if (strcmp(eventName, "pet:summon") == 0) {
        PatchUltralight_SendGameToJS("pet:status",
            "{\"ok\":true,\"state\":\"summoned\"}");
        return;
    }

    if (strcmp(eventName, "attendance:claim") == 0) {
        int day = ExtractJsonInt(jsonPayload, "day", 1);
        char reply[64];
        snprintf(reply, sizeof(reply), "{\"ok\":true,\"day\":%d}", day);
        PatchUltralight_SendGameToJS("attendance:claimed", reply);
        return;
    }
}