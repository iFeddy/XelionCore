// Module: patch_hud.c
// Purpose: Native HUD & QoL enhancements for Fiesta.exe (replacing FSD9 v211-only
//          memory patches that do not run on AstraClient):
//            1. Target Mob HP Text: displays "HP/MaxHP (XX%)" on TargetWin's native
//               HP label ([TargetWin+0x328]) when targeting monsters (players keep
//               their stock HP/MaxHP display).
//            2. Chat Timestamps: prepends "[HH:mm] " (local PC clock) to player chat
//               lines added via ChatBoardFlex::AddMessage (0x005DBCB0), skipping
//               system/notice lines (channelMask == 0x4) and already-stamped lines.

#include "patch_common.h"
#include <stdio.h>
#include <string.h>
#include <ctype.h>

// ---------------------------------------------------------------------------
// 1. TargetWin Mob HP Text (TargetWin::vfunc_81 @ 0x005A08E0)
// ---------------------------------------------------------------------------
typedef void    (__thiscall *PFN_TargetWinUpdate)(void* targetWin, float dt);
typedef void*   (__thiscall *PFN_GetMobInfo)(void* obj);
typedef uint8_t (__thiscall *PFN_IsVisible)(void* win);
typedef uint32_t(__thiscall *PFN_GetU32)(void* obj);
typedef void    (__thiscall *PFN_SetVisible)(void* widget, uint32_t vis);
typedef void    (__thiscall *PFN_SetText)(void* widget, const char* text);

static PFN_TargetWinUpdate g_origTargetWinUpdate = NULL;

static void __thiscall Hook_TargetWinUpdate(void* targetWin, float dt) {
    g_origTargetWinUpdate(targetWin, dt);

    if (!targetWin) return;
    void* gameMgr = *(void**)0x00A8BCC4;
    if (!gameMgr) return;

    void* target = *(void**)((uint8_t*)gameMgr + 0xFC8);
    if (!target || target == gameMgr) return;

    // Only touch while TargetWin is actually visible
    void** winVtb = *(void***)targetWin;
    if (!winVtb) return;
    PFN_IsVisible isWinVis = (PFN_IsVisible)winVtb[0x104 / 4];
    if (!isWinVis || !isWinVis(targetWin)) return;

    // sub_6328d0 returns MobInfo* for monsters/NPCs and NULL for players
    PFN_GetMobInfo getMobInfo = (PFN_GetMobInfo)0x006328D0;
    void* mobInfo = getMobInfo(target);
    if (!mobInfo) return;

    // Skip doors / special objects (type 0x1D)
    if (*(uint32_t*)((uint8_t*)mobInfo + 0x63) == 0x1D) return;

    void** tgtVtb = *(void***)target;
    if (!tgtVtb) return;
    PFN_GetU32 getHp    = (PFN_GetU32)tgtVtb[0x5C / 4];
    PFN_GetU32 getMaxHp = (PFN_GetU32)tgtVtb[0x64 / 4];
    if (!getHp || !getMaxHp) return;

    uint32_t hp    = getHp(target);
    uint32_t maxHp = getMaxHp(target);
    if (maxHp <= 1) return; // Skip invincible town NPCs / dummy objects

    void* hpWidget = *(void**)((uint8_t*)targetWin + 0x328);
    if (!hpWidget) return;
    void** hpVtb = *(void***)hpWidget;
    if (!hpVtb) return;

    uint32_t pct = (hp >= maxHp) ? 100u : (uint32_t)(((uint64_t)hp * 100ull) / (uint64_t)maxHp);
    char buf[64];
    snprintf(buf, sizeof(buf), "%u/%u (%u%%)", hp, maxHp, pct);

    PFN_SetText    setText = (PFN_SetText)hpVtb[0x1D8 / 4];
    PFN_SetVisible setVis  = (PFN_SetVisible)hpVtb[0x100 / 4];
    if (setText) setText(hpWidget, buf);
    if (setVis)  setVis(hpWidget, 1);
}

// ---------------------------------------------------------------------------
// 2. Chat Timestamps (ChatBoardFlex::AddMessage @ 0x005DBCB0)
// ---------------------------------------------------------------------------
typedef void (__thiscall *PFN_ChatBoardAdd)(void* board, uint32_t channelMask, const char* text);

static PFN_ChatBoardAdd g_origChatBoardAdd = NULL;

static int AlreadyHasTimestamp(const char* s) {
    return s &&
           s[0] == '[' &&
           isdigit((unsigned char)s[1]) &&
           isdigit((unsigned char)s[2]) &&
           s[3] == ':' &&
           isdigit((unsigned char)s[4]) &&
           isdigit((unsigned char)s[5]) &&
           s[6] == ']';
}

static void __thiscall Hook_ChatBoardAdd(void* board, uint32_t channelMask, const char* text) {
    // Skip NULL/empty, system/notice lines (0x4), or lines already stamped with [HH:mm]
    if (!text || !text[0] || channelMask == 0x4u || AlreadyHasTimestamp(text)) {
        g_origChatBoardAdd(board, channelMask, text);
        return;
    }

    SYSTEMTIME st;
    GetLocalTime(&st);

    char stamped[512];
    snprintf(stamped, sizeof(stamped), "[%02u:%02u] %s",
             (unsigned)st.wHour, (unsigned)st.wMinute, text);

    g_origChatBoardAdd(board, channelMask, stamped);
}

// ---------------------------------------------------------------------------
// Module installer
// ---------------------------------------------------------------------------
void PatchHud_Install(void) {
    // 1. TargetWin::vfunc_81 @ 0x005A08E0: 55 8B EC A1 C4 BC A8 00
    const uint8_t* tgtFn = (const uint8_t*)0x005A08E0;
    if (tgtFn[0] == 0x55 && tgtFn[1] == 0x8B && tgtFn[2] == 0xEC &&
        tgtFn[3] == 0xA1 && tgtFn[4] == 0xC4 && tgtFn[5] == 0xBC &&
        tgtFn[6] == 0xA8 && tgtFn[7] == 0x00) {
        g_origTargetWinUpdate = (PFN_TargetWinUpdate)XelionInstallDetour(
            0x005A08E0, (void*)Hook_TargetWinUpdate, 8);
    } else {
        XelionLog("[HUD] TargetWin signature mismatch at 0x005A08E0, skipping HpText");
    }

    // 2. ChatBoardFlex::AddMessage @ 0x005DBCB0: 55 8B EC 56 8B 75 0C
    const uint8_t* chatFn = (const uint8_t*)0x005DBCB0;
    if (chatFn[0] == 0x55 && chatFn[1] == 0x8B && chatFn[2] == 0xEC &&
        chatFn[3] == 0x56 && chatFn[4] == 0x8B && chatFn[5] == 0x75 &&
        chatFn[6] == 0x0C) {
        g_origChatBoardAdd = (PFN_ChatBoardAdd)XelionInstallDetour(
            0x005DBCB0, (void*)Hook_ChatBoardAdd, 7);
    } else {
        XelionLog("[HUD] ChatBoard signature mismatch at 0x005DBCB0, skipping ChatTime");
    }

    XelionLog("[HUD] Installed hooks: targetHp=%p chatTime=%p",
              (void*)g_origTargetWinUpdate, (void*)g_origChatBoardAdd);
}
