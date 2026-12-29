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
// 3. ChrStatusWin Native "Monstruopedia" Button (below "Colección" @ Btn04Nor)
//    - 0x004DCF94: CALL 0x8babc0 (LoadNifTex "Btn04Nor") -> capture nif & atlas
//    - 0x004DCFE8: CALL 0x8bdb90 (CreateToggleBtn cmdId=0x17) -> also create
//                  native "Monstruopedia" button (cmdId=0x18) at (x, y + h + 4)
//    - 0x004DAB90: ChrStatusWin::OnCommand -> intercept cmdId=0x18 and toggle
//                  Ultralight MonsterpediaWindow via "monsterpedia:toggle"
// ---------------------------------------------------------------------------
#define CMD_ID_MONSTERPEDIA 0x18u

typedef void*   (__cdecl    *PFN_LoadNifTex)(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas);
typedef void    (__thiscall *PFN_AddNifTex)(void* texObj, void* nif, const char* nodeName);
typedef void*   (__cdecl    *PFN_CreateToggleBtn)(int x, int y, void* texObj, void* parentWnd, int cmdId, int z1, int z2);
typedef void    (__thiscall *PFN_SetTooltip)(void* widget, const char* text);
typedef void*   (__cdecl    *PFN_GetFont)(int fontId);
typedef void*   (__cdecl    *PFN_CreateLabel)(int x, int y, int w, int h, void* font, void* parent, int z1, int z2);
typedef int     (__thiscall *PFN_GetInt)(void* widget);
typedef void    (__thiscall *PFN_SetAlign)(void* widget, int align);
typedef void    (__thiscall *PFN_SetMousePass)(void* widget, int flag);
typedef void    (__thiscall *PFN_ChrStatusOnCommand)(void* self, uint32_t cmdId, uint32_t param);

#define CHRSTATUS_BTN_EXTRA_W 20

static const PFN_LoadNifTex       g_HudLoadNifTex       = (PFN_LoadNifTex)0x008babc0;
static const PFN_AddNifTex        g_HudAddNifTex        = (PFN_AddNifTex)0x008bb0d0;
static const PFN_CreateToggleBtn  g_HudCreateToggleBtn  = (PFN_CreateToggleBtn)0x008bdb90;
static const PFN_SetTooltip       g_HudSetTooltip       = (PFN_SetTooltip)0x008b2920;
static const PFN_GetFont          g_HudGetFont          = (PFN_GetFont)0x0041b480;
static const PFN_CreateLabel      g_HudCreateLabel      = (PFN_CreateLabel)0x008b44a0;

static PFN_ChrStatusOnCommand g_origChrStatusOnCommand = NULL;
static void* g_CollectNif   = NULL;
static void* g_CollectAtlas = NULL;

// Widens every polygon in every frame (0..frameCount-1) of a UIButton's NiScreenElements
// by shifting right-side vertices (x > curW/2) by +extraW while keeping UVs untouched.
// Preserves crisp 1px borders with zero seam and updates frame->width (+0x1c) so GetWidth()
// and the centered label match automatically.
static void WidenButton(void* btn, int frameCount, int extraW) {
    if (!btn || extraW <= 0) return;
    void* wrapper = *(void**)((uint8_t*)btn + 0x120);
    if (!wrapper) return;
    void* imgImpl = *(void**)((uint8_t*)wrapper + 0x08);
    if (!imgImpl) return;

    void** frames = *(void***)((uint8_t*)imgImpl + 0x24);
    void** elems  = *(void***)((uint8_t*)imgImpl + 0x0C);
    if (!frames || !elems) return;

    for (int f = 0; f < frameCount; f++) {
        void* frame = frames[f];
        void* elem  = elems[f];
        if (!frame || !elem) continue;

        int curW = *(int*)((uint8_t*)frame + 0x1C);
        if (curW <= 0) continue;

        uint16_t  maxPolys = *(uint16_t*)((uint8_t*)elem + 0x60);
        uint16_t* polyMap  = *(uint16_t**)((uint8_t*)elem + 0x5C);
        uint16_t* polyDesc = *(uint16_t**)((uint8_t*)elem + 0x58);
        float*    verts    = *(float**)((uint8_t*)elem + 0x20);
        if (!polyMap || !polyDesc || !verts) continue;

        float halfW = (float)curW * 0.5f;
        for (uint16_t p = 0; p < maxPolys; p++) {
            uint16_t mapped = polyMap[p];
            if (mapped == 0xFFFFu) continue;
            uint16_t numVerts = polyDesc[mapped * 4 + 0];
            uint16_t vertOff  = polyDesc[mapped * 4 + 1];
            for (uint16_t v = 0; v < numVerts; v++) {
                float* vx = &verts[(vertOff + v) * 3];
                if (*vx > halfW) {
                    *vx += (float)extraW;
                }
            }
        }

        *(int*)((uint8_t*)frame + 0x1C) = curW + extraW;
    }
}

static void* __cdecl Hook_LoadCollectBtnTex(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas) {
    g_CollectNif   = nif;
    g_CollectAtlas = uiAtlas;
    return g_HudLoadNifTex(nif, nodeName, outX, outY, uiAtlas);
}

// Generic hook for 3-frame buttons in ChrStatusWin ("Cambiar" @ 0x4DB18D, "Atributo libre" @ 0x4DD0EA):
// grows leftward by CHRSTATUS_BTN_EXTRA_W so the right edge stays flush inside the frame.
static void* __cdecl Hook_CreateWide3Btn(int x, int y, void* texObj, void* parentWnd, int cmdId, int z1, int z2) {
    void* btn = g_HudCreateToggleBtn(x - CHRSTATUS_BTN_EXTRA_W, y, texObj, parentWnd, cmdId, z1, z2);
    WidenButton(btn, 3, CHRSTATUS_BTN_EXTRA_W);
    return btn;
}

static void* __cdecl Hook_CreateCollectBtn(int x, int y, void* texObj, void* parentWnd, int cmdId, int z1, int z2) {
    int wideX = x - CHRSTATUS_BTN_EXTRA_W;
    void* collectBtn = g_HudCreateToggleBtn(wideX, y, texObj, parentWnd, cmdId, z1, z2);
    WidenButton(collectBtn, 4, CHRSTATUS_BTN_EXTRA_W);
    if (!collectBtn || !g_CollectNif || !g_CollectAtlas || !parentWnd) {
        return collectBtn;
    }

    // Measure widened "Colección" button size via native vtable getters (0x90=width, 0x94=height)
    void** btnVtb = *(void***)collectBtn;
    int btnW = 76 + CHRSTATUS_BTN_EXTRA_W;
    int btnH = 22;
    if (btnVtb) {
        PFN_GetInt getW = (PFN_GetInt)btnVtb[0x90 / 4];
        PFN_GetInt getH = (PFN_GetInt)btnVtb[0x94 / 4];
        if (getW) btnW = getW(collectBtn);
        if (getH) btnH = getH(collectBtn);
    }

    int dummyX = 0, dummyY = 0;
    void* pediaTex = g_HudLoadNifTex(g_CollectNif, "Btn04Nor", &dummyX, &dummyY, g_CollectAtlas);
    if (!pediaTex) {
        XelionLog("[HUD] Failed to load Btn04Nor for Monstruopedia button");
        return collectBtn;
    }
    g_HudAddNifTex(pediaTex, g_CollectNif, "Btn04Click");
    g_HudAddNifTex(pediaTex, g_CollectNif, "Btn04Over");
    g_HudAddNifTex(pediaTex, g_CollectNif, "Btn04Disable");

    int pediaY = y + btnH + 4;
    void* pediaBtn = g_HudCreateToggleBtn(wideX, pediaY, pediaTex, parentWnd, (int)CMD_ID_MONSTERPEDIA, 0, 0);
    if (pediaBtn) {
        WidenButton(pediaBtn, 4, CHRSTATUS_BTN_EXTRA_W);
        *(void**)((uint8_t*)pediaBtn + 0x110) = *(void**)0x00A83098;
        g_HudSetTooltip(pediaBtn, "Monstruopedia\nConsulta los monstruos descubiertos y sus drops.");

        void* font = g_HudGetFont(7);
        void* lbl = g_HudCreateLabel(0, 0, btnW, btnH, font, pediaBtn, 0, 0);
        if (lbl) {
            void** lblVtb = *(void***)lbl;
            if (lblVtb) {
                PFN_SetAlign     setAlign = (PFN_SetAlign)lblVtb[0x1E8 / 4];
                PFN_SetText      setText  = (PFN_SetText)lblVtb[0x1D8 / 4];
                PFN_SetMousePass setPass  = (PFN_SetMousePass)lblVtb[0xF0 / 4];
                if (setAlign) setAlign(lbl, 5);
                if (setText)  setText(lbl, "Monstruopedia");
                if (setPass)  setPass(lbl, 0);
            }
        }
        XelionLog("[HUD] Created native Monstruopedia button in ChrStatusWin at (%d,%d) size=%dx%d",
                  wideX, pediaY, btnW, btnH);
    }

    return collectBtn;
}

static void __thiscall Hook_ChrStatusOnCommand(void* self, uint32_t cmdId, uint32_t param) {
    if (cmdId == CMD_ID_MONSTERPEDIA) {
        XelionLog("[HUD] ChrStatusWin Monstruopedia button clicked -> monsterpedia:toggle");
        PatchUltralight_SendGameToJS("monsterpedia:toggle", "{}");
        return;
    }
    if (g_origChrStatusOnCommand) {
        g_origChrStatusOnCommand(self, cmdId, param);
    }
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

    // 3. ChrStatusWin native "Monstruopedia" button + widen all 4 buttons leftward (+20px)
    const uint8_t* cmdFn = (const uint8_t*)0x004DAB90;
    if (cmdFn[0] == 0x55 && cmdFn[1] == 0x8B && cmdFn[2] == 0xEC &&
        cmdFn[3] == 0x8B && cmdFn[4] == 0x45 && cmdFn[5] == 0x08 &&
        *(uint8_t*)0x004DCF94 == 0xE8 && *(uint8_t*)0x004DCFE8 == 0xE8 &&
        *(uint8_t*)0x004DB18D == 0xE8 && *(uint8_t*)0x004DD0EA == 0xE8) {
        g_origChrStatusOnCommand = (PFN_ChrStatusOnCommand)XelionInstallDetour(
            0x004DAB90, (void*)Hook_ChrStatusOnCommand, 6);
        XelionPatchCall32(0x004DB18D, (void*)Hook_CreateWide3Btn);     // "Cambiar"
        XelionPatchCall32(0x004DCF94, (void*)Hook_LoadCollectBtnTex);
        XelionPatchCall32(0x004DCFE8, (void*)Hook_CreateCollectBtn);   // "Colección" + "Monstruopedia"
        XelionPatchCall32(0x004DD0EA, (void*)Hook_CreateWide3Btn);     // "Atributo libre"
    } else {
        XelionLog("[HUD] ChrStatusWin signature mismatch, skipping Monstruopedia button");
    }

    XelionLog("[HUD] Installed hooks: targetHp=%p chatTime=%p chrStatusCmd=%p",
              (void*)g_origTargetWinUpdate, (void*)g_origChatBoardAdd, (void*)g_origChrStatusOnCommand);
}
