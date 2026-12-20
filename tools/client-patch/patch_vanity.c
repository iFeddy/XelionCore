// Vanity / Permanent Costume (Equip 31..44) & Omamori Talisman (Equip 30) Patch
// Targets AstraClient Fiesta.exe (ImageBase 0x00400000, non-ASLR).
// 1:1 parity with 10.7.2/Fiesta.exe InventoryWin (ChrInv.nif):
//   - Panel06 + Theme02 + Theme03 + IconLayover + EquipSlotOvr013..026 (side panel)
//   - VisualOver / VisualNor real Vanity toggle button (10.7.2 @ 0x00634f1f..0x00634f67)
//   - EquipSlot012 (Omamori slot 30)
//   - RefreshEquipPanel (0x00518140) collapse/expand sync
//   - Full double-click & drag-and-drop (both directions) for slots 30..44
//   - Native Gamebryo 3D mesh override (0x0065a740 / 0x0065b0f0 / 0x0048154e)

#include "patch_common.h"
#include <stdio.h>
#include <string.h>

#define VANITY_SLOT_MIN 30
#define VANITY_SLOT_MAX 44
#define VANITY_SLOT_COUNT 15
#define CMD_ID_VANITY 0x1D

// -----------------------------------------------------------------------------
// Fiesta.exe function pointers & globals (ImageBase 0x00400000)
// -----------------------------------------------------------------------------
typedef void*   (__cdecl    *fn_LoadNifTex_t)(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas);
typedef void*   (__cdecl    *fn_GetUIAtlas_t)(int atlasId);
typedef void    (__thiscall *fn_AddNifTex_t)(void* texObj, void* nif, const char* nodeName);
typedef void*   (__cdecl    *fn_CreateStaticImg_t)(int x, int y, void* texObj, void* parentWnd, int z1, int z2);
typedef void*   (__cdecl    *fn_CreateToggleBtn_t)(int x, int y, void* texObj, void* parentWnd, int cmdId, int z1, int z2);
typedef void*   (__cdecl    *fn_CreateEquipSlot_t)(int x, int y, int equipSlotId, void* parentWnd);
typedef void    (__thiscall *fn_SetSlotIcon_t)(void* slotWidget, void* itemObj, int flag);
typedef void    (__thiscall *fn_SlotEnable_t)(void* slotWidget, int flag);
typedef void*   (__thiscall *fn_GetSlotItem_t)(void* slotWidget);
typedef void    (__thiscall *fn_SlotUpdate_t)(void* slotWidget, float dt);
typedef void    (__thiscall *fn_SlotBaseUpdate_t)(void* slotWidget, float dt);
typedef void    (__thiscall *fn_SendUnequipReq_t)(void* netMgr, uint32_t equipSlot, uint32_t invenSlot);
typedef void*   (__cdecl    *fn_ParseItemData_t)(const uint8_t* data, void* outBuf);
typedef void    (__thiscall *fn_PlayItemSound_t)(void* soundMgr, uint32_t itemId);
typedef void    (__cdecl    *fn_InitPaths_t)(void);
typedef char*   (__cdecl    *fn_BuildPath_t)(const char* dir, const char* file);
typedef void    (__cdecl    *fn_LoadNifStream_t)(const char* path, void** outNode, uint32_t loadArg);
typedef void*   (__thiscall *fn_CloneNiNode_t)(void* node);
typedef void*   (__cdecl    *fn_OpNew_t)(uint32_t size);
typedef void*   (__thiscall *fn_UIEffectCtor_t)(void* fx, void* niNode);
typedef void    (__thiscall *fn_UIEffectAttach_t)(void* fx, void* parentWidget);
typedef void    (__thiscall *fn_UIEffectDetach_t)(void* fx, void* parentWidget);
typedef int     (__thiscall *fn_LoadClientItems_t)(void* itemMgr, const uint8_t* pkt, const uint8_t* pkt2);
typedef void*   (__cdecl    *fn_ParseClientItemEntry_t)(const uint8_t* entryPtr, uint16_t* outLoc, int* outBytesRead);
typedef void    (__thiscall *fn_ItemMgrClearAll_t)(void* itemMgr);

typedef void    (__thiscall *fn_SelectInvTab_t)(void* invWin, int tabIdx);
typedef void    (__thiscall *fn_RefreshEquipPanel_t)(void* invWin);
typedef uint8_t (__thiscall *fn_SetSlotItem_t)(void* invWin, int storageType, void* itemObj, int slotIdx);
typedef void    (__thiscall *fn_OnCommand_t)(void* invWin, uint32_t cmdId, uint32_t param);
typedef void    (__thiscall *fn_OnEquipDblClick_t)(void* invWin, int equipSlot);
typedef void    (__thiscall *fn_OnEquipClick_t)(void* invWin, int equipSlot);
typedef void    (__thiscall *fn_ItemMgrSetEquip_t)(void* itemMgr, void* itemObj, int slotIdx);
typedef void    (__thiscall *fn_OnEquipChangeCmd_t)(void* gameMgr, uint32_t unused, const uint8_t* pkt);
typedef uint8_t (__thiscall *fn_RendererEquip_t)(void* renderer, void* itemObj);
typedef uint8_t (__thiscall *fn_RendererUnequip_t)(void* renderer, int slotIdx);
typedef void    (__thiscall *fn_InitPlayerAttach_t)(void* mgr, void* localPlayer);

static const fn_LoadNifTex_t       g_LoadNifTex       = (fn_LoadNifTex_t)0x008babc0;
static const fn_GetUIAtlas_t       g_GetUIAtlas       = (fn_GetUIAtlas_t)0x004291d0;
static const fn_AddNifTex_t        g_AddNifTex        = (fn_AddNifTex_t)0x008bb0d0;
static const fn_CreateStaticImg_t  g_CreateStaticImg  = (fn_CreateStaticImg_t)0x008b3930;
static const fn_CreateToggleBtn_t  g_CreateToggleBtn  = (fn_CreateToggleBtn_t)0x008bdb90;
static const fn_CreateEquipSlot_t  g_CreateEquipSlot  = (fn_CreateEquipSlot_t)0x00519680;
static const fn_SetSlotIcon_t      g_SetSlotIcon      = (fn_SetSlotIcon_t)0x005b4880;
static const fn_SlotEnable_t       g_SlotEnable       = (fn_SlotEnable_t)0x005b1e80;
static const fn_GetSlotItem_t      g_GetSlotItem      = (fn_GetSlotItem_t)0x005b4180;
static const fn_SlotBaseUpdate_t   g_SlotBaseUpdate   = (fn_SlotBaseUpdate_t)0x005b1eb0;
static const fn_SendUnequipReq_t   g_SendUnequipReq   = (fn_SendUnequipReq_t)0x004a7c60;
static const fn_ParseItemData_t    g_ParseItemData    = (fn_ParseItemData_t)0x006679f0;
static const fn_PlayItemSound_t    g_PlayItemSound    = (fn_PlayItemSound_t)0x0069b180;
static const fn_SelectInvTab_t     g_SelectInvTab     = (fn_SelectInvTab_t)0x005176a0;
static const fn_InitPlayerAttach_t g_InitPlayerAttach = (fn_InitPlayerAttach_t)0x0067f570;
static const fn_InitPaths_t        g_InitPaths        = (fn_InitPaths_t)0x0041a840;
static const fn_BuildPath_t        g_BuildPath        = (fn_BuildPath_t)0x00403c80;
static const fn_LoadNifStream_t    g_LoadNifStream    = (fn_LoadNifStream_t)0x008b6130;
static const fn_CloneNiNode_t      g_CloneNiNode      = (fn_CloneNiNode_t)0x00821320;
static const fn_OpNew_t            g_OpNew            = (fn_OpNew_t)0x0079b9c1;
static const fn_UIEffectCtor_t     g_UIEffectCtor     = (fn_UIEffectCtor_t)0x00691320;
static const fn_UIEffectAttach_t      g_UIEffectAttach      = (fn_UIEffectAttach_t)0x006913d0;
static const fn_UIEffectDetach_t      g_UIEffectDetach      = (fn_UIEffectDetach_t)0x00691440;
static const fn_ParseClientItemEntry_t g_ParseClientItemEntry = (fn_ParseClientItemEntry_t)0x00668fc0;
static const fn_ItemMgrClearAll_t     g_ItemMgrClearAll     = (fn_ItemMgrClearAll_t)0x00667480;

static fn_RefreshEquipPanel_t g_OrigRefreshEquipPanel = NULL;
static fn_SetSlotItem_t       g_OrigSetSlotItem       = NULL;
static fn_SlotUpdate_t        g_OrigSlotUpdate        = NULL;
static fn_OnCommand_t         g_OrigOnCommand         = NULL;
static fn_OnEquipDblClick_t   g_OrigOnEquipDblClick   = NULL;
static fn_OnEquipClick_t      g_OrigOnEquipClick      = NULL;
static fn_ItemMgrSetEquip_t   g_OrigItemMgrSetEquip   = NULL;
static fn_LoadClientItems_t   g_OrigLoadClientItems   = NULL;
static fn_OnEquipChangeCmd_t  g_OrigOnEquipChangeCmd  = NULL;
static fn_RendererEquip_t     g_OrigRendererEquip     = NULL;
static fn_RendererUnequip_t   g_OrigRendererUnequip   = NULL;

// -----------------------------------------------------------------------------
// Static Vanity side-tables (never write OOB into InventoryWin+0x45c or 0xa8d424)
// Index = equipSlot - 30 (0 = Omamori 30, 1..14 = Vanity 31..44)
// -----------------------------------------------------------------------------
static void* g_InvWin = NULL;
static void* g_VisualBtn = NULL;
static void* g_Panel06 = NULL;
static void* g_Theme02 = NULL;
static void* g_Theme03 = NULL;
static void* g_IconLayover = NULL;
static void* g_OvrFX = NULL;
static int   g_OvrFXAttached = 0;
static void* g_MyVanityWidgets[VANITY_SLOT_COUNT] = {0};
static void* g_MyVanityBgImgs[VANITY_SLOT_COUNT]  = {0};
static void* g_MyVanityItemObjs[VANITY_SLOT_COUNT] = {0};
static int   g_VanityTabActive = 0;
static int   g_FrameBaseX = 0;    // Captured from the FIRST g_LoadNifTex("Frame") at 0x0051a767
static int   g_FrameBaseY = 0;
static int   g_Slot12RelX = 0;    // Captured from the FIRST g_LoadNifTex("EquipSlot012") at 0x0051b7d7
static int   g_Slot12RelY = 0;
static int   g_Slot12Valid = 0;

// Exact 14 overlay slots from 10.7.2 Fiesta.exe (.rdata 0x00B3D8F0..0x00B3D910)
static const int g_OvrSlotIds[14] = {
    37, 36, 35, 41,  // EquipSlotOvr013..016
    33, 38, 32, 31,  // EquipSlotOvr017..020
    42, 43, 34, 44,  // EquipSlotOvr021..024
    39, 40           // EquipSlotOvr025..026
};

static int VanityToClassic(int slot) {
    switch (slot) {
        case 31: return 27; // Hat
        case 32: return 26; // Glasses
        case 33: return 24; // Mask
        case 34: return 9;  // Back/Wing
        case 35: return 8;  // CosArmor
        case 36: return 20; // CosPants
        case 37: return 22; // CosBoots
        case 38: return 25; // Minimon1
        case 39: return 18; // Tail
        case 40: return 28; // Minimon2
        case 41: return 17; // CosEffect
        case 42: return 11; // CosBow
        case 43: return 13; // CosWeapon
        case 44: return 29; // CosShield
        default: return 0;
    }
}

static int ClassicToVanity(int slot) {
    switch (slot) {
        case 27: return 31;
        case 26: return 32;
        case 24: return 33;
        case 9:  return 34;
        case 8:  return 35;
        case 20: return 36;
        case 22: return 37;
        case 25: return 38;
        case 18: return 39;
        case 28: return 40;
        case 17: return 41;
        case 11: return 42;
        case 13: return 43;
        case 29: return 44;
        default: return 0;
    }
}

static void SetWidgetVisible(void* w, int visible) {
    if (!w) return;
    void** vtbl = *(void***)w;
    typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
    ((fn_SetU32_t)vtbl[0x100 / 4])(w, visible ? 1 : 0);
    ((fn_SetU32_t)vtbl[0x0f0 / 4])(w, visible ? 1 : 0);
}

static void SetWidgetDrawOnly(void* w, int visible) {
    if (!w) return;
    void** vtbl = *(void***)w;
    typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
    ((fn_SetU32_t)vtbl[0x100 / 4])(w, visible ? 1 : 0);
    ((fn_SetU32_t)vtbl[0x0f0 / 4])(w, 0); // click-through (10.7.2 @ 0x00638f86)
}

// Reads pixel height directly from g_LoadNifTex texObj (verified in PgWinSpr @ 0x008b3e85..0x008b3ea1)
static int GetTexObjHeight(void* texObj) {
    if (!texObj) return 0;
    void** arr = *(void***)((char*)texObj + 0x24);
    if (!arr || !arr[0]) return 0;
    return *(int*)((char*)arr[0] + 0x18);
}

// Exact 10.7.2 InvWin item-slot visibility sequence (0x00638ef0..0x00638f23)
static void SetEquipSlotVisible(void* slotW, int visible) {
    if (!slotW) return;
    void** vtbl = *(void***)slotW;
    typedef void (__thiscall *fn_SetFloat_t)(void*, float);
    g_SlotEnable(slotW, visible ? 1 : 0);
    *(uint8_t*)((char*)slotW + 0x1c8) = visible ? 1 : 0;
    ((fn_SetFloat_t)vtbl[0x144 / 4])(slotW, 0.0f);
}

static void SetRefCountedItem(void** dst, void* newObj) {
    void* oldObj = *dst;
    if (oldObj == newObj) return;
    if (oldObj) {
        volatile LONG* refPtr = (volatile LONG*)((char*)oldObj + 4);
        if (InterlockedDecrement(refPtr) == 0) {
            void** vtbl = *(void***)oldObj;
            typedef void (__thiscall *fn_Dtor_t)(void*, uint32_t);
            ((fn_Dtor_t)vtbl[0])(oldObj, 1);
        }
    }
    *dst = newObj;
    if (newObj) {
        volatile LONG* refPtr = (volatile LONG*)((char*)newObj + 4);
        InterlockedIncrement(refPtr);
    }
}

// -----------------------------------------------------------------------------
// Shared helpers exported to patch_voidstorage.c and patch_mailbox.c
// -----------------------------------------------------------------------------
void XelionSetWidgetVisible(void* w, int visible) { SetWidgetVisible(w, visible); }
void XelionSetWidgetDrawOnly(void* w, int visible) { SetWidgetDrawOnly(w, visible); }
void XelionSetEquipSlotVisible(void* w, int visible) { SetEquipSlotVisible(w, visible); }
void XelionSetRefCountedItem(void** slotPtr, void* newObj) { SetRefCountedItem(slotPtr, newObj); }
void* XelionGetInvWin(void) { return g_InvWin; }
void* XelionGetGameMgr(void) {
    if (!g_InvWin) return NULL;
    return *(void**)((char*)g_InvWin + 0x128);
}

void XelionSendZonePacket(void* gameMgr, uint16_t opcode, const void* payload, uint32_t len) {
    if (!gameMgr) gameMgr = XelionGetGameMgr();
    if (!gameMgr) return;
    void* zoneSock = *(void**)((char*)gameMgr + 0x908);
    if (!zoneSock) return;
    typedef void (__thiscall *fn_SockWrite_t)(void* sock, const void* buf, uint32_t len);
    const fn_SockWrite_t fnAppend = (fn_SockWrite_t)0x008c79d0;
    const fn_SockWrite_t fnFlush  = (fn_SockWrite_t)0x008c7a40;
    uint16_t op = opcode;
    if (payload && len > 0) {
        fnAppend(zoneSock, &op, 2);
        fnFlush(zoneSock, payload, len);
    } else {
        fnFlush(zoneSock, &op, 2);
    }
}

void XelionSendItemReloc(void* gameMgr, uint16_t fromLoc, uint16_t toLoc) {
    if (!gameMgr) gameMgr = XelionGetGameMgr();
    if (!gameMgr) return;
    typedef void (__thiscall *fn_SendItemReloc_t)(void* mgr, const uint16_t* fromP, const uint16_t* toP);
    const fn_SendItemReloc_t fnReloc = (fn_SendItemReloc_t)0x0049e8a0;
    uint16_t f = fromLoc;
    uint16_t t = toLoc;
    fnReloc(gameMgr, &f, &t);
}

static void ApplyVanityVisibility(void* invWin) {
    if (!invWin) return;

    // Respect ChrEquipON/Off collapse state ([invWin + 0x689]: 1 = expanded, 0 = collapsed)
    int equipExpanded = (*((uint8_t*)invWin + 0x689) != 0) ? 1 : 0;
    int showVanity = (equipExpanded && g_VanityTabActive) ? 1 : 0;

    // 10.7.2 Vanity side panel (Panel06 + Theme02 + Theme03 + IconLayover + EquipSlotOvr013..026)
    SetWidgetVisible(g_Panel06, showVanity);
    SetWidgetVisible(g_Theme02, showVanity);
    SetWidgetVisible(g_Theme03, showVanity);
    SetWidgetDrawOnly(g_IconLayover, showVanity);

    // 10.7.2 animated blue fire FX (ChrInvOvrFX.nif @ 0x0063901f..0x0063906c)
    if (g_OvrFX && g_Theme03) {
        void* fxRoot = *(void**)g_OvrFX;
        if (fxRoot) {
            uint16_t* flags = (uint16_t*)((char*)fxRoot + 0x1c);
            if (showVanity) {
                *flags &= (uint16_t)0xFFFE;
                if (!g_OvrFXAttached) {
                    g_UIEffectAttach(g_OvrFX, g_Theme03);
                    g_OvrFXAttached = 1;
                }
            } else {
                *flags |= (uint16_t)0x0001;
                if (g_OvrFXAttached) {
                    g_UIEffectDetach(g_OvrFX, g_Theme03);
                    g_OvrFXAttached = 0;
                }
            }
        }
    }

    for (int i = 0; i < 14; i++) {
        int vSlot = g_OvrSlotIds[i];
        void* vw = g_MyVanityWidgets[vSlot - VANITY_SLOT_MIN];
        void* bg = g_MyVanityBgImgs[vSlot - VANITY_SLOT_MIN];

        if (bg) {
            SetWidgetVisible(bg, showVanity);
        }
        if (vw) {
            SetEquipSlotVisible(vw, showVanity);
        }
    }

    // Slot 30 (Omamori) follows the main equipment panel expand/collapse state
    if (g_MyVanityWidgets[0]) {
        SetEquipSlotVisible(g_MyVanityWidgets[0], equipExpanded);
    }

    // VisualOver/VisualNor button follows the main equipment panel expand/collapse state
    SetWidgetVisible(g_VisualBtn, equipExpanded);
}

static void* CreateVanitySlotItemOnly(void* invWin, int rx, int ry, int equipSlotId) {
    void* slotW = g_CreateEquipSlot(rx + 1, ry + 1, equipSlotId, invWin);
    if (!slotW) {
        return NULL;
    }

    g_SetSlotIcon(slotW, NULL, 1);
    void** vtbl = *(void***)slotW;
    typedef void (__thiscall *fn_SetCmd_t)(void*, uint32_t);
    ((fn_SetCmd_t)vtbl[0x204 / 4])(slotW, 5); // click cmd (drag start)
    ((fn_SetCmd_t)vtbl[0x230 / 4])(slotW, 6); // dbl-click cmd (unequip)

    *(uint32_t*)((char*)slotW + 0x1c4) = 8;                        // Box 8 (Equip)
    *(uint32_t*)((char*)slotW + 0x110) = *(uint32_t*)0x00a81bb4;   // tooltip handler
    *(uint32_t*)((char*)slotW + 0x130) = 1;
    *(uint8_t*) ((char*)slotW + 0x1c8) = 1;
    g_SlotEnable(slotW, 1);

    // Re-attach existing item if InventoryWin was recreated (map change / relog)
    void* existing = g_MyVanityItemObjs[equipSlotId - VANITY_SLOT_MIN];
    if (existing) {
        g_SetSlotIcon(slotW, existing, 1);
    }

    g_MyVanityWidgets[equipSlotId - VANITY_SLOT_MIN] = slotW;
    return slotW;
}

// -----------------------------------------------------------------------------
// Hook 0A: Capture Frame's REAL (baseX, baseY) on its FIRST load at 0x0051a767.
// g_LoadNifTex zeroes a node's coordinates in-place after its first read, so
// capturing Frame here gives us the exact 10.7.2 baseX/baseY with zero hacks.
// -----------------------------------------------------------------------------
static void* __cdecl Hook_LoadFrameTex(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas) {
    void* res = g_LoadNifTex(nif, nodeName, outX, outY, uiAtlas);
    g_FrameBaseX = outX ? *outX : 0;
    g_FrameBaseY = outY ? *outY : 0;
    g_Slot12Valid = 0;
    XelionLog("[Vanity] Captured Frame base=(%d,%d)", g_FrameBaseX, g_FrameBaseY);
    return res;
}

// -----------------------------------------------------------------------------
// Hook 0B: Capture EquipSlot012's REAL (x, y) inside the EquipSlot%03d loop
// at 0x0051b7d7 (before g_LoadNifTex zeroes it for subsequent reads).
// -----------------------------------------------------------------------------
static void* __cdecl Hook_LoadEquipSlotTex(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas) {
    void* res = g_LoadNifTex(nif, nodeName, outX, outY, uiAtlas);
    if (res && nodeName && strcmp(nodeName, "EquipSlot012") == 0 && outX && outY) {
        g_Slot12RelX = *outX - g_FrameBaseX;
        g_Slot12RelY = *outY - g_FrameBaseY;
        g_Slot12Valid = 1;
        XelionLog("[Vanity] Captured EquipSlot012 raw=(%d,%d) -> rel=(%d,%d)",
                  *outX, *outY, g_Slot12RelX, g_Slot12RelY);
    }
    return res;
}

// -----------------------------------------------------------------------------
// Hook 0C: Panel05 creation in InventoryWin::Create (replaces CALL 0x8b3930 at 0x0051aac2)
// Creates 10.7.2's Panel06, Theme02 and Theme03 in exact Z-order (behind buttons/slots),
// using exact 10.7.2 coordinates (x - g_FrameBaseX, y - g_FrameBaseY).
// -----------------------------------------------------------------------------
static void* __cdecl Hook_Panel05_Create(int x, int y, void* texObj, void* invWin, int z1, int z2) {
    void* p5 = g_CreateStaticImg(x, y, texObj, invWin, z1, z2);
    g_Panel06 = NULL;
    g_Theme02 = NULL;
    g_Theme03 = NULL;
    g_OvrFX = NULL;
    g_OvrFXAttached = 0;

    void* callerEbp = __builtin_frame_address(1);
    if (callerEbp) {
        void* nifPtr = *(void**)((char*)callerEbp - 0xa8);
        if (nifPtr) {
            int px = 0, py = 0;
            void* t = g_LoadNifTex(nifPtr, "Panel06", &px, &py, NULL);
            if (t) {
                int rx = px - g_FrameBaseX;
                int ry = py - g_FrameBaseY;
                g_Panel06 = g_CreateStaticImg(rx, ry, t, invWin, 0, 0);
                XelionLog("[Vanity] Panel06 raw=(%d,%d) base=(%d,%d) -> (%d,%d) h=%d",
                          px, py, g_FrameBaseX, g_FrameBaseY, rx, ry, GetTexObjHeight(t));
            }

            void* skinAtlas = g_GetUIAtlas(0x13);
            px = 0; py = 0;
            t = g_LoadNifTex(nifPtr, "Theme02", &px, &py, skinAtlas);
            if (t) {
                g_Theme02 = g_CreateStaticImg(px - g_FrameBaseX, py - g_FrameBaseY, t, invWin, 0, 0);
            }

            px = 0; py = 0;
            t = g_LoadNifTex(nifPtr, "Theme03", &px, &py, NULL);
            if (t) {
                g_Theme03 = g_CreateStaticImg(px - g_FrameBaseX, py - g_FrameBaseY, t, invWin, 0, 0);
            }
        }
    }
    return p5;
}

// -----------------------------------------------------------------------------
// Hook 1: Tail of InventoryWin::Create (replaces CALL 0x5176a0 at 0x0051cd5d)
// Exact 10.7.2 Z-order (0x006337e3..0x006339c6):
//   1. EquipSlotOvr013..026 background boxes
//   2. IconLayover (blue silhouette layer, click-through)
//   3. EquipSlotOvr013..026 item icon widgets (ON TOP of IconLayover!)
//   4. VisualOver / VisualNor toggle button (aligned with g_VanityPanelDY)
// -----------------------------------------------------------------------------
static void __thiscall Hook_InventoryWin_CreateTail(void* invWin, int tabIdx) {
    g_InvWin = invWin;
    g_VisualBtn = NULL;
    g_IconLayover = NULL;
    memset(g_MyVanityWidgets, 0, sizeof(g_MyVanityWidgets));
    memset(g_MyVanityBgImgs, 0, sizeof(g_MyVanityBgImgs));

    void* callerEbp = __builtin_frame_address(1);
    if (callerEbp) {
        void* nifPtr = *(void**)((char*)callerEbp - 0xa8);
        if (nifPtr) {
            // 1. Slot 30 (Omamori) at EquipSlot012 (exact coords captured at 0x0051b7d7)
            if (g_Slot12Valid) {
                CreateVanitySlotItemOnly(invWin, g_Slot12RelX, g_Slot12RelY, 30);
            }

            // 2A. Create the 14 EquipSlotOvr013..026 background boxes FIRST (10.7.2 @ 0x006337e3)
            int ovrX[14] = {0};
            int ovrY[14] = {0};
            int ovrValid[14] = {0};
            char nodeName[32];
            for (int i = 0; i < 14; i++) {
                snprintf(nodeName, sizeof(nodeName), "EquipSlotOvr%03d", 13 + i);
                int sx = 0, sy = 0;
                void* bgTex = g_LoadNifTex(nifPtr, nodeName, &sx, &sy, NULL);
                if (bgTex) {
                    ovrX[i] = sx - g_FrameBaseX;
                    ovrY[i] = sy - g_FrameBaseY;
                    ovrValid[i] = 1;
                    g_MyVanityBgImgs[g_OvrSlotIds[i] - VANITY_SLOT_MIN] =
                        g_CreateStaticImg(ovrX[i], ovrY[i], bgTex, invWin, 0, 0);
                }
            }

            // 2B. Create IconLayover SECOND (behind item icons, 10.7.2 @ 0x00633889..0x006338f1)
            int ix = 0, iy = 0;
            void* layTex = g_LoadNifTex(nifPtr, "IconLayover", &ix, &iy, NULL);
            if (layTex) {
                g_IconLayover = g_CreateStaticImg(ix - g_FrameBaseX, iy - g_FrameBaseY, layTex, invWin, 0, 0);
                SetWidgetDrawOnly(g_IconLayover, 0);
            }

            // 2C. Create the 14 interactive item slot widgets THIRD (ON TOP of IconLayover, 10.7.2 @ 0x00633900)
            for (int i = 0; i < 14; i++) {
                if (ovrValid[i]) {
                    CreateVanitySlotItemOnly(invWin, ovrX[i], ovrY[i], g_OvrSlotIds[i]);
                }
            }

            // 3. REAL Vanity toggle button: VisualOver / VisualNor (exact 10.7.2 @ 0x00634f1f..0x00634f67)
            int vx = 0, vy = 0;
            void* visTex = g_LoadNifTex(nifPtr, "VisualOver", &vx, &vy, NULL);
            if (visTex) {
                g_AddNifTex(visTex, nifPtr, "VisualNor");
                int rvx = vx - g_FrameBaseX;
                int rvy = vy - g_FrameBaseY;
                g_VisualBtn = g_CreateToggleBtn(rvx, rvy, visTex, invWin, CMD_ID_VANITY, 0, 0);
                XelionLog("[Vanity] Created VisualOver/VisualNor h=%d raw=(%d,%d) -> (%d,%d) ptr=%p",
                          GetTexObjHeight(visTex), vx, vy, rvx, rvy, g_VisualBtn);
            } else {
                XelionLog("[Vanity] Warning: VisualOver not found in ChrInv.nif");
            }

            // 4. Blue animated fire FX: reseffect\ChrInvOvrFX.nif (10.7.2 @ 0x00632831..0x0063293c)
            if (g_Theme03) {
                if (!*(uint8_t*)0x00a7e71c) {
                    g_InitPaths();
                }
                const char* fxPath = g_BuildPath((const char*)0x00a7e1f8, "ChrInvOvrFX.nif");
                void* fxStream = NULL;
                g_LoadNifStream(fxPath, &fxStream, *(uint32_t*)0x00b597b0);
                if (fxStream) {
                    void* cloned = g_CloneNiNode(fxStream);
                    if (cloned) {
                        void* mem = g_OpNew(0x44);
                        if (mem) {
                            g_OvrFX = g_UIEffectCtor(mem, cloned);
                            if (g_OvrFX) {
                                void* fxRoot = *(void**)g_OvrFX;
                                if (fxRoot) {
                                    *(float*)((char*)fxRoot + 0x58) = 0.0f;
                                    *(float*)((char*)fxRoot + 0x5c) = 0.0f;
                                    *(float*)((char*)fxRoot + 0x60) = 1000.0f;
                                    *(uint16_t*)((char*)fxRoot + 0x1c) |= 0x0001;
                                }
                                *(uint8_t*)((char*)g_OvrFX + 0x41) = 1;
                                *(uint8_t*)((char*)g_OvrFX + 0x42) = 1;
                                XelionLog("[Vanity] Loaded ChrInvOvrFX.nif fx=%p root=%p", g_OvrFX, *(void**)g_OvrFX);
                            }
                        }
                    }
                    // Release temporary stream ref
                    volatile LONG* refPtr = (volatile LONG*)((char*)fxStream + 4);
                    if (InterlockedDecrement(refPtr) == 0) {
                        void** vtbl = *(void***)fxStream;
                        typedef void (__thiscall *fn_Dtor_t)(void*, uint32_t);
                        ((fn_Dtor_t)vtbl[0])(fxStream, 1);
                    }
                } else {
                    XelionLog("[Vanity] Warning: failed to load %s", fxPath ? fxPath : "(null)");
                }
            }

            ApplyVanityVisibility(invWin);
            PatchVoidStorage_OnInvCreate(invWin, nifPtr, g_FrameBaseX, g_FrameBaseY);
            PatchMailbox_OnInvCreate(invWin, nifPtr, g_FrameBaseX, g_FrameBaseY);
        }
    }

    g_SelectInvTab(invWin, tabIdx);
}

// -----------------------------------------------------------------------------
// Hook 2: InventoryWin::RefreshEquipPanel (0x00518140)
// Keeps Vanity side panel, Visual button & Omamori slot in sync with ChrEquipON/Off.
// -----------------------------------------------------------------------------
static void __thiscall Hook_RefreshEquipPanel(void* invWin) {
    g_OrigRefreshEquipPanel(invWin);
    ApplyVanityVisibility(invWin);
    PatchVoidStorage_OnRefreshEquipPanel(invWin);
    PatchMailbox_OnRefreshEquipPanel(invWin);
}

// -----------------------------------------------------------------------------
// Hook 3: InventoryWin::SetSlotItem (0x00515010)
// -----------------------------------------------------------------------------
static uint8_t __thiscall Hook_SetSlotItem(void* invWin, int storageType, void* itemObj, int slotIdx) {
    if (storageType == 8 && slotIdx >= VANITY_SLOT_MIN && slotIdx <= VANITY_SLOT_MAX) {
        void* w = g_MyVanityWidgets[slotIdx - VANITY_SLOT_MIN];
        XelionLog("[Vanity] SetSlotItem box=8 slot=%d item=%p widget=%p", slotIdx, itemObj, w);
        if (w) {
            g_SetSlotIcon(w, itemObj, 1);
            int equipExpanded = (*((uint8_t*)invWin + 0x689) != 0) ? 1 : 0;
            int showSlot = (slotIdx == 30) ? equipExpanded : (equipExpanded && g_VanityTabActive);
            SetEquipSlotVisible(w, showSlot);
        }
        return 1;
    }
    return g_OrigSetSlotItem(invWin, storageType, itemObj, slotIdx);
}

// -----------------------------------------------------------------------------
// Hook 3B: InvWin::Update (0x005161e0, vt[0x144])
// Original code checks `slotIdx < 0x1e` for Box 8 and otherwise wipes the slot
// icon to NULL on every single frame! Sync slots 30..44 against g_MyVanityItemObjs.
// -----------------------------------------------------------------------------
static void __thiscall Hook_SlotUpdate(void* slotW, float dt) {
    uint32_t storageType = *(uint32_t*)((char*)slotW + 0x1c4);
    int slotIdx = *(int*)((char*)slotW + 0x1c0);
    if (storageType == 8 && slotIdx >= VANITY_SLOT_MIN && slotIdx <= VANITY_SLOT_MAX) {
        void* expected = g_MyVanityItemObjs[slotIdx - VANITY_SLOT_MIN];
        void* current  = g_GetSlotItem(slotW);
        if (expected != current) {
            g_SetSlotIcon(slotW, expected, 1);
        }

        void** vtbl = *(void***)slotW;
        typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
        if (*(uint8_t*)((char*)slotW + 0x1c8) == 0) {
            ((fn_SetU32_t)vtbl[0x100 / 4])(slotW, 0);
            *(uint8_t*)((char*)slotW + 0xfe) = 0;
            return;
        }
        ((fn_SetU32_t)vtbl[0x100 / 4])(slotW, 1);
        *(uint8_t*)((char*)slotW + 0xfe) = 1;
        if (g_GetSlotItem(slotW) == NULL) {
            ((fn_SetU32_t)vtbl[0x100 / 4])(slotW, 0);
        }
        g_SlotBaseUpdate(slotW, dt);
        return;
    }
    if (PatchVoidStorage_OnSlotUpdate(slotW)) {
        g_SlotBaseUpdate(slotW, dt);
        return;
    }
    if (PatchMailbox_OnSlotUpdate(slotW)) {
        g_SlotBaseUpdate(slotW, dt);
        return;
    }
    g_OrigSlotUpdate(slotW, dt);
}

// -----------------------------------------------------------------------------
// Hook 4: ItemManager::SetEquipItem (0x004c2ae0)
// -----------------------------------------------------------------------------
static void __thiscall Hook_ItemMgr_SetEquipItem(void* itemMgr, void* itemObj, int slotIdx) {
    if (slotIdx >= VANITY_SLOT_MIN && slotIdx <= VANITY_SLOT_MAX) {
        XelionLog("[Vanity] ItemMgr::SetEquipItem slot=%d item=%p", slotIdx, itemObj);
        SetRefCountedItem(&g_MyVanityItemObjs[slotIdx - VANITY_SLOT_MIN], itemObj);
        return;
    }
    g_OrigItemMgrSetEquip(itemMgr, itemObj, slotIdx);
}

// -----------------------------------------------------------------------------
// Hook 4B: ItemManager::LoadClientItems (0x00666eb0, packet 0x1047 on login/relog)
// Original code writes [itemMgr + slot*4 + 0x304] directly without bounds check,
// corrupting MiniHouse pointers for slots 30..44 and skipping g_MyVanityItemObjs!
// Filter slots 30..44 cleanly into g_MyVanityItemObjs and forward 0..29 to orig.
// -----------------------------------------------------------------------------
static int __thiscall Hook_LoadClientItems(void* itemMgr, const uint8_t* pkt, const uint8_t* pkt2) {
    if (pkt && pkt[1] == 18) {
        int consumed = PatchVoidStorage_OnLoadClientItems(pkt);
        if (consumed > 0) return consumed;
    }
    if (pkt && pkt[1] == 8) {
        uint8_t count = pkt[0];
        uint8_t flag  = pkt[2];
        if (flag & 1) {
            for (int i = 0; i < VANITY_SLOT_COUNT; i++) {
                SetRefCountedItem(&g_MyVanityItemObjs[i], NULL);
            }
        }

        uint8_t filtered[4096];
        int outPos = 3;
        uint8_t outCount = 0;
        int inPos = 3;
        int ovrLoaded = 0;

        for (uint8_t i = 0; i < count; i++) {
            uint8_t dataSize = pkt[inPos];
            int entryLen = 1 + (int)dataSize;
            uint16_t loc = (uint16_t)pkt[inPos + 1] | ((uint16_t)pkt[inPos + 2] << 8);
            uint16_t box = loc >> 10;
            uint16_t slot = loc & 0x3FF;

            if (box == 8 && slot >= VANITY_SLOT_MIN && slot <= VANITY_SLOT_MAX) {
                uint16_t parsedLoc = 0;
                int bytesRead = 0;
                void* itemObj = g_ParseClientItemEntry(pkt + inPos, &parsedLoc, &bytesRead);
                if (itemObj) {
                    SetRefCountedItem(&g_MyVanityItemObjs[slot - VANITY_SLOT_MIN], itemObj);
                    // Release initial refcount from parser if SetRefCountedItem incremented it
                    // (g_ParseClientItemEntry returns a newly created item with refcount 0;
                    // SetRefCountedItem increments it to 1, matching 0x00667087!)
                    ovrLoaded++;
                }
                inPos += (bytesRead > 0) ? bytesRead : entryLen;
            } else {
                if (outPos + entryLen <= (int)sizeof(filtered)) {
                    memcpy(filtered + outPos, pkt + inPos, (size_t)entryLen);
                    outPos += entryLen;
                    outCount++;
                }
                inPos += entryLen;
            }
        }

        filtered[0] = outCount;
        filtered[1] = 8;
        filtered[2] = flag;
        XelionLog("[Vanity] LoadClientItems(0x1047) box=8 total=%u classic=%u overlay=%d bytes=%d",
                  (unsigned)count, (unsigned)outCount, ovrLoaded, inPos);
        g_OrigLoadClientItems(itemMgr, filtered, filtered);
        return inPos;
    }
    return g_OrigLoadClientItems(itemMgr, pkt, pkt2);
}

// -----------------------------------------------------------------------------
// Hook 4C: ItemManager::ClearAll on logout (replaces CALL 0x667480 at 0x0045c57f)
// Clears g_MyVanityItemObjs so switching characters never leaks overlay items.
// -----------------------------------------------------------------------------
static void __thiscall Hook_ItemMgr_ClearAll(void* itemMgr) {
    for (int i = 0; i < VANITY_SLOT_COUNT; i++) {
        SetRefCountedItem(&g_MyVanityItemObjs[i], NULL);
    }
    PatchVoidStorage_OnClearAll();
    PatchMailbox_OnClearAll();
    g_ItemMgrClearAll(itemMgr);
}

// -----------------------------------------------------------------------------
// Hook 5: InventoryWin::OnCommand (0x0051e8d0)
// -----------------------------------------------------------------------------
static void __thiscall Hook_OnCommand(void* invWin, uint32_t cmdId, uint32_t param) {
    if (cmdId == CMD_ID_VANITY) {
        g_VanityTabActive = !g_VanityTabActive;
        ApplyVanityVisibility(invWin);
        return;
    }
    if (PatchVoidStorage_OnCommand(invWin, cmdId)) return;
    if (PatchMailbox_OnCommand(invWin, cmdId)) return;
    g_OrigOnCommand(invWin, cmdId, param);
}

// -----------------------------------------------------------------------------
// Hook 6: InventoryWin::OnEquipDblClick (0x005171d0)
// -----------------------------------------------------------------------------
static void __thiscall Hook_OnEquipDblClick(void* invWin, int equipSlot) {
    if (PatchVoidStorage_OnSlotDblClick(invWin, equipSlot)) return;
    if (PatchMailbox_OnSlotDblClick(invWin, equipSlot)) return;
    if (equipSlot >= VANITY_SLOT_MIN && equipSlot <= VANITY_SLOT_MAX) {
        void* localPlayer = *(void**)0x00a8bcc4;
        if (!localPlayer || *((uint8_t*)localPlayer + 0x780) == 5) {
            return;
        }
        void* w = g_MyVanityWidgets[equipSlot - VANITY_SLOT_MIN];
        if (!w || !g_GetSlotItem(w)) {
            return;
        }
        void** invItems = (void**)0x00a8d124;
        int freeSlot = -1;
        for (int i = 0; i < 0xc0; i++) {
            if (!invItems[i]) {
                freeSlot = i;
                break;
            }
        }
        if (freeSlot < 0) return;

        void* netMgr = *(void**)((char*)invWin + 0x128);
        if (netMgr) {
            g_SendUnequipReq(netMgr, (uint32_t)equipSlot, (uint32_t)freeSlot);
        }
        return;
    }
    g_OrigOnEquipDblClick(invWin, equipSlot);
}

// -----------------------------------------------------------------------------
// Hook 7: InventoryWin::OnEquipClick (0x00518ad0)
// Supports native Drag-and-Drop out of slots 30..44 (0x00518e24..0x00518e71).
// -----------------------------------------------------------------------------
static void __thiscall Hook_OnEquipClick(void* invWin, int equipSlot) {
    if (PatchVoidStorage_OnSlotClick(invWin, equipSlot)) return;
    if (PatchMailbox_OnSlotClick(invWin, equipSlot)) return;
    if (equipSlot >= VANITY_SLOT_MIN && equipSlot <= VANITY_SLOT_MAX) {
        void* w = g_MyVanityWidgets[equipSlot - VANITY_SLOT_MIN];
        if (!w) return;
        void* itemObj = g_GetSlotItem(w);
        if (!itemObj) return;

        uint32_t mode = *(uint32_t*)0x00a81ba4;
        if (mode == 6 || mode == 7 || mode == 9) return;

        *(uint32_t*)((char*)invWin + 0x4f0) = 0;
        *(uint32_t*)((char*)invWin + 0x4e8) = 1; // dragType = 1 (Box 8 Equip)
        *(uint32_t*)((char*)invWin + 0x4f8) = 0;
        *(void**)   ((char*)invWin + 0x4f4) = itemObj;
        *(uint32_t*)((char*)invWin + 0x4ec) = (uint32_t)equipSlot;

        void** vtbl = *(void***)itemObj;
        typedef uint32_t (__thiscall *fn_GetIcon_t)(void*);
        *(uint32_t*)((char*)invWin + 0x520) = ((fn_GetIcon_t)vtbl[0x0c / 4])(itemObj);
        *(void**)   ((char*)invWin + 0x4dc) = invWin;
        *(void**)0x00b59830 = (char*)invWin + 0x4d4;

        uint16_t itemId = *(uint16_t*)((char*)itemObj + 8);
        g_PlayItemSound((void*)0x00a6b738, (uint32_t)itemId);
        return;
    }
    g_OrigOnEquipClick(invWin, equipSlot);
}

// -----------------------------------------------------------------------------
// Hook 8: CharacterEquipRenderer::EquipItem (0x0065a740)
// Handles both local player AND other players (AOI 0x1C07 / 0x1C03).
// -----------------------------------------------------------------------------
static uint8_t __thiscall Hook_RendererEquip(void* renderer, void* itemObj) {
    if (!itemObj) {
        return g_OrigRendererEquip(renderer, itemObj);
    }
    void* itemInfo = *(void**)((char*)itemObj + 0x70);
    if (!itemInfo) {
        return g_OrigRendererEquip(renderer, itemObj);
    }

    uint32_t origEquip = *(uint32_t*)((char*)itemInfo + 0x6e);

    // Case A: Vanity item (31..44) -> temporarily remap Equip to classic mirror slot
    if (origEquip >= 31 && origEquip <= 44) {
        int classicSlot = VanityToClassic((int)origEquip);
        if (classicSlot == 0) {
            return 0;
        }
        *(uint32_t*)((char*)itemInfo + 0x6e) = (uint32_t)classicSlot;
        uint8_t ret = g_OrigRendererEquip(renderer, itemObj);
        *(uint32_t*)((char*)itemInfo + 0x6e) = origEquip;
        return ret;
    }

    // Case B: Classic costume item on local player -> skip 3D overwrite if Vanity is equipped
    void* localPlayer = *(void**)0x00a8bcc4;
    if (localPlayer && renderer == (void*)((char*)localPlayer + 0x30c)) {
        int vSlot = ClassicToVanity((int)origEquip);
        if (vSlot != 0 && g_MyVanityItemObjs[vSlot - VANITY_SLOT_MIN] != NULL) {
            return 1;
        }
    }

    return g_OrigRendererEquip(renderer, itemObj);
}

// -----------------------------------------------------------------------------
// Hook 9: CharacterEquipRenderer::UnequipSlot (0x0065b0f0)
// -----------------------------------------------------------------------------
static uint8_t __thiscall Hook_RendererUnequip(void* renderer, int slotIdx) {
    void* localPlayer = *(void**)0x00a8bcc4;
    int isLocal = (localPlayer && renderer == (void*)((char*)localPlayer + 0x30c));

    // Case A: Unequipping a Vanity slot (31..44) -> restore classic mirror item or clear mirror mesh
    if (slotIdx >= 31 && slotIdx <= 44) {
        int classicSlot = VanityToClassic(slotIdx);
        if (classicSlot == 0) return 0;
        if (isLocal) {
            void** classicEquipObjs = (void**)0x00a8d424;
            void* classicObj = classicEquipObjs[classicSlot];
            if (classicObj) {
                return g_OrigRendererEquip(renderer, classicObj);
            }
        }
        return g_OrigRendererUnequip(renderer, classicSlot);
    }

    // Case B: Unequipping a classic costume slot while Vanity is equipped -> keep Vanity mesh
    if (isLocal) {
        int vSlot = ClassicToVanity(slotIdx);
        if (vSlot != 0 && g_MyVanityItemObjs[vSlot - VANITY_SLOT_MIN] != NULL) {
            return 1;
        }
    }

    return g_OrigRendererUnequip(renderer, slotIdx);
}

// -----------------------------------------------------------------------------
// Hook 10: On_NC_ITEM_EQUIPCHANGE_CMD (0x004ab400, packet 0x3002)
// Intercepts slots 30..44 safely without touching 0xa8d424[slot].
// -----------------------------------------------------------------------------
static void __thiscall Hook_OnEquipChangeCmd(void* gameMgr, uint32_t unused, const uint8_t* pkt) {
    if (pkt) {
        uint8_t slot = pkt[2];
        if (slot >= VANITY_SLOT_MIN && slot <= VANITY_SLOT_MAX) {
            uint8_t localBuf[128];
            void* itemObj = g_ParseItemData(pkt + 3, localBuf);
            XelionLog("[Vanity] OnEquipChangeCmd slot=%u item=%p", (unsigned)slot, itemObj);

            SetRefCountedItem(&g_MyVanityItemObjs[slot - VANITY_SLOT_MIN], itemObj);

            void* invWin = *(void**)((char*)gameMgr + 0x2bc);
            if (invWin) {
                Hook_SetSlotItem(invWin, 8, itemObj, (int)slot);
            }

            if (slot >= 31 && slot <= 44) {
                void* localPlayer = *(void**)0x00a8bcc4;
                if (localPlayer) {
                    void* renderer = (char*)localPlayer + 0x30c;
                    if (itemObj) {
                        Hook_RendererEquip(renderer, itemObj);
                    } else {
                        Hook_RendererUnequip(renderer, (int)slot);
                    }
                }
            }
            return;
        }
    }
    g_OrigOnEquipChangeCmd(gameMgr, unused, pkt);
}

// -----------------------------------------------------------------------------
// Hook 11: Initial 3D equip on map enter (replaces CALL 0x67f570 at 0x0048154e)
// Ensures equipped Vanity items (31..44) are rendered on login / map change.
// -----------------------------------------------------------------------------
static void __thiscall Hook_InitPlayerAttach(void* mgr, void* localPlayer) {
    g_InitPlayerAttach(mgr, localPlayer);
    if (localPlayer) {
        void* renderer = (char*)localPlayer + 0x30c;
        for (int s = 31; s <= 44; s++) {
            void* itemObj = g_MyVanityItemObjs[s - VANITY_SLOT_MIN];
            if (itemObj) {
                Hook_RendererEquip(renderer, itemObj);
            }
        }
    }
}

void PatchVanity_Install(void) {
    if (*(uint8_t*)0x00518140 != 0x53 || *(uint8_t*)0x005161e0 != 0x55 ||
        *(uint8_t*)0x00515010 != 0x55 || *(uint8_t*)0x0051e8d0 != 0x55 ||
        *(uint8_t*)0x005171d0 != 0x55 || *(uint8_t*)0x00518ad0 != 0x55 ||
        *(uint8_t*)0x004c2ae0 != 0x55 || *(uint8_t*)0x00666eb0 != 0x55 ||
        *(uint8_t*)0x004ab400 != 0x55 || *(uint8_t*)0x0065a740 != 0x55 ||
        *(uint8_t*)0x0065b0f0 != 0x55 || *(uint8_t*)0x0051cd5d != 0xE8 ||
        *(uint8_t*)0x0048154e != 0xE8 || *(uint8_t*)0x0051aac2 != 0xE8 ||
        *(uint8_t*)0x0051a767 != 0xE8 || *(uint8_t*)0x0051b7d7 != 0xE8 ||
        *(uint8_t*)0x0045c57f != 0xE8) {
        XelionLog("[Vanity] Binary signature mismatch, skipping module.");
        return;
    }

    g_OrigRefreshEquipPanel = (fn_RefreshEquipPanel_t)XelionInstallDetour(0x00518140, (void*)Hook_RefreshEquipPanel,    11);
    g_OrigSlotUpdate        = (fn_SlotUpdate_t)       XelionInstallDetour(0x005161e0, (void*)Hook_SlotUpdate,           6);
    g_OrigSetSlotItem       = (fn_SetSlotItem_t)      XelionInstallDetour(0x00515010, (void*)Hook_SetSlotItem,          6);
    g_OrigOnCommand         = (fn_OnCommand_t)        XelionInstallDetour(0x0051e8d0, (void*)Hook_OnCommand,            8);
    g_OrigOnEquipDblClick   = (fn_OnEquipDblClick_t)  XelionInstallDetour(0x005171d0, (void*)Hook_OnEquipDblClick,      8);
    g_OrigOnEquipClick      = (fn_OnEquipClick_t)     XelionInstallDetour(0x00518ad0, (void*)Hook_OnEquipClick,         9);
    g_OrigItemMgrSetEquip   = (fn_ItemMgrSetEquip_t)  XelionInstallDetour(0x004c2ae0, (void*)Hook_ItemMgr_SetEquipItem, 6);
    g_OrigLoadClientItems   = (fn_LoadClientItems_t)  XelionInstallDetour(0x00666eb0, (void*)Hook_LoadClientItems,      6);
    g_OrigOnEquipChangeCmd  = (fn_OnEquipChangeCmd_t) XelionInstallDetour(0x004ab400, (void*)Hook_OnEquipChangeCmd,     9);
    g_OrigRendererEquip     = (fn_RendererEquip_t)    XelionInstallDetour(0x0065a740, (void*)Hook_RendererEquip,        6);
    g_OrigRendererUnequip   = (fn_RendererUnequip_t)  XelionInstallDetour(0x0065b0f0, (void*)Hook_RendererUnequip,      6);

    BOOL okFrame      = XelionPatchCall32(0x0051a767, (void*)Hook_LoadFrameTex);
    BOOL okSlot12     = XelionPatchCall32(0x0051b7d7, (void*)Hook_LoadEquipSlotTex);
    BOOL okPanel05    = XelionPatchCall32(0x0051aac2, (void*)Hook_Panel05_Create);
    BOOL okCreateTail = XelionPatchCall32(0x0051cd5d, (void*)Hook_InventoryWin_CreateTail);
    BOOL okInitAttach = XelionPatchCall32(0x0048154e, (void*)Hook_InitPlayerAttach);
    BOOL okClearAll   = XelionPatchCall32(0x0045c57f, (void*)Hook_ItemMgr_ClearAll);

    XelionLog("[Vanity] Installed hooks: ref=%p upd=%p setSlot=%p cmd=%p dbl=%p clk=%p mgr=%p load=%p eqChg=%p renEq=%p renUn=%p frm=%d s12=%d p05=%d tail=%d init=%d clr=%d",
              (void*)g_OrigRefreshEquipPanel, (void*)g_OrigSlotUpdate, (void*)g_OrigSetSlotItem, (void*)g_OrigOnCommand,
              (void*)g_OrigOnEquipDblClick, (void*)g_OrigOnEquipClick, (void*)g_OrigItemMgrSetEquip,
              (void*)g_OrigLoadClientItems, (void*)g_OrigOnEquipChangeCmd, (void*)g_OrigRendererEquip,
              (void*)g_OrigRendererUnequip, okFrame, okSlot12, okPanel05, okCreateTail, okInitAttach, okClearAll);
}
