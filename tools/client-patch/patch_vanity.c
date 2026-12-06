// Vanity / Permanent Costume (Equip 31..44) & Omamori Talisman (Equip 30) Patch
// Targets AstraClient Fiesta.exe (ImageBase 0x00400000, non-ASLR).
// Mirrors 10.7.2 InventoryWin Box 8 layout (ChrInv.nif: EquipSlot012, EquipSlotOvr013..026, CSTab).

#include "patch_common.h"
#include <stdio.h>
#include <string.h>

#define VANITY_SLOT_MIN 30
#define VANITY_SLOT_MAX 44
#define VANITY_SLOT_COUNT 15
#define CMD_ID_CSTAB 0x1D

// -----------------------------------------------------------------------------
// Fiesta.exe function pointers & globals (ImageBase 0x00400000)
// -----------------------------------------------------------------------------
typedef void*   (__cdecl    *fn_LoadNifTex_t)(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas);
typedef void    (__thiscall *fn_AddNifTex_t)(void* texObj, void* nif, const char* nodeName);
typedef void*   (__cdecl    *fn_CreateStaticImg_t)(int x, int y, void* texObj, void* parentWnd, int z1, int z2);
typedef void*   (__cdecl    *fn_CreateToggleBtn_t)(int x, int y, void* texObj, void* parentWnd, int cmdId, int z1, int z2);
typedef void*   (__cdecl    *fn_CreateTabBtn_t)(int x, int y, void* texObj, void* parentWnd, int cmdId, int zero);
typedef void*   (__cdecl    *fn_CreateEquipSlot_t)(int x, int y, int equipSlotId, void* parentWnd);
typedef void    (__thiscall *fn_SetSlotIcon_t)(void* slotWidget, void* itemObj, int flag);
typedef void    (__thiscall *fn_SlotEnable_t)(void* slotWidget, int flag);
typedef void*   (__thiscall *fn_GetSlotItem_t)(void* slotWidget);
typedef void    (__thiscall *fn_SendUnequipReq_t)(void* netMgr, uint32_t equipSlot, uint32_t invenSlot);
typedef void*   (__cdecl    *fn_ParseItemData_t)(const uint8_t* data, void* outBuf);

typedef void    (__thiscall *fn_SelectInvTab_t)(void* invWin, int tabIdx);
typedef uint8_t (__thiscall *fn_SetSlotItem_t)(void* invWin, int storageType, void* itemObj, int slotIdx);
typedef void    (__thiscall *fn_OnCommand_t)(void* invWin, uint32_t cmdId, uint32_t param);
typedef void    (__thiscall *fn_OnEquipDblClick_t)(void* invWin, int equipSlot);
typedef void    (__thiscall *fn_OnEquipClick_t)(void* invWin, int equipSlot);
typedef void    (__thiscall *fn_ItemMgrSetEquip_t)(void* itemMgr, void* itemObj, int slotIdx);
typedef void    (__thiscall *fn_OnEquipChangeCmd_t)(void* gameMgr, uint32_t unused, const uint8_t* pkt);
typedef uint8_t (__thiscall *fn_RendererEquip_t)(void* renderer, void* itemObj);
typedef uint8_t (__thiscall *fn_RendererUnequip_t)(void* renderer, int slotIdx);
typedef void    (__thiscall *fn_InitPlayerAttach_t)(void* mgr, void* localPlayer);

static const fn_LoadNifTex_t      g_LoadNifTex      = (fn_LoadNifTex_t)0x008babc0;
static const fn_AddNifTex_t       g_AddNifTex       = (fn_AddNifTex_t)0x008bb0d0;
static const fn_CreateStaticImg_t g_CreateStaticImg = (fn_CreateStaticImg_t)0x008b3930;
static const fn_CreateTabBtn_t    g_CreateTabBtn    = (fn_CreateTabBtn_t)0x004503a0;
static const fn_CreateEquipSlot_t g_CreateEquipSlot = (fn_CreateEquipSlot_t)0x00519680;
static const fn_SetSlotIcon_t     g_SetSlotIcon     = (fn_SetSlotIcon_t)0x005b4880;
static const fn_SlotEnable_t      g_SlotEnable      = (fn_SlotEnable_t)0x005b1e80;
static const fn_GetSlotItem_t     g_GetSlotItem     = (fn_GetSlotItem_t)0x005b4180;
static const fn_SendUnequipReq_t  g_SendUnequipReq  = (fn_SendUnequipReq_t)0x004a7c60;
static const fn_ParseItemData_t   g_ParseItemData   = (fn_ParseItemData_t)0x006679f0;
static const fn_SelectInvTab_t    g_SelectInvTab    = (fn_SelectInvTab_t)0x005176a0;
static const fn_InitPlayerAttach_t g_InitPlayerAttach = (fn_InitPlayerAttach_t)0x0067f570;

static fn_SetSlotItem_t      g_OrigSetSlotItem      = NULL;
static fn_OnCommand_t        g_OrigOnCommand        = NULL;
static fn_OnEquipDblClick_t  g_OrigOnEquipDblClick  = NULL;
static fn_OnEquipClick_t     g_OrigOnEquipClick     = NULL;
static fn_ItemMgrSetEquip_t  g_OrigItemMgrSetEquip  = NULL;
static fn_OnEquipChangeCmd_t g_OrigOnEquipChangeCmd = NULL;
static fn_RendererEquip_t    g_OrigRendererEquip    = NULL;
static fn_RendererUnequip_t  g_OrigRendererUnequip  = NULL;

// -----------------------------------------------------------------------------
// Static Vanity side-tables (never write OOB into InventoryWin+0x45c or 0xa8d424)
// Index = equipSlot - 30 (0 = Omamori 30, 1..14 = Vanity 31..44)
// -----------------------------------------------------------------------------
static void* g_InvWin = NULL;
static void* g_CSTabBtn = NULL;
static void* g_MyVanityWidgets[VANITY_SLOT_COUNT] = {0};
static void* g_MyVanityBgImgs[VANITY_SLOT_COUNT]  = {0};
static void* g_MyVanityItemObjs[VANITY_SLOT_COUNT] = {0};
static int   g_VanityTabActive = 0;

// Exact 14 overlay slots from 10.7.2 Fiesta.exe (.rdata 0x00B3D8F0..0x00B3D910)
static const int g_OvrSlotIds[14] = {
    37, 36, 35, 41,  // EquipSlotOvr013..016
    33, 38, 32, 31,  // EquipSlotOvr017..020
    42, 43, 34, 44,  // EquipSlotOvr021..024
    39, 40           // EquipSlotOvr025..026
};

// Classic mirror slots for EquipSlot013..026
static const int g_ClassicCostumeSlots[14] = {
    22, 20,  8, 17,  // EquipSlot013..016
    24, 25, 26, 27,  // EquipSlot017..020
    11, 13,  9, 29,  // EquipSlot021..024
    18, 28           // EquipSlot025..026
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

static void ApplyVanityTabVisibility(void* invWin) {
    if (!invWin) return;
    void** classicSlots = (void**)((char*)invWin + 0x45c);

    for (int i = 0; i < 14; i++) {
        int cSlot = g_ClassicCostumeSlots[i];
        int vSlot = g_OvrSlotIds[i];
        void* cw = classicSlots[cSlot];
        void* vw = g_MyVanityWidgets[vSlot - VANITY_SLOT_MIN];
        void* bg = g_MyVanityBgImgs[vSlot - VANITY_SLOT_MIN];

        if (cw) {
            SetWidgetVisible(cw, !g_VanityTabActive);
            g_SlotEnable(cw, !g_VanityTabActive);
        }
        if (bg) {
            SetWidgetVisible(bg, g_VanityTabActive);
        }
        if (vw) {
            SetWidgetVisible(vw, g_VanityTabActive);
            g_SlotEnable(vw, g_VanityTabActive);
        }
    }

    // Slot 30 (Omamori) stays visible on both tabs
    if (g_MyVanityWidgets[0]) {
        SetWidgetVisible(g_MyVanityWidgets[0], 1);
        g_SlotEnable(g_MyVanityWidgets[0], 1);
    }

    if (g_CSTabBtn) {
        *((uint8_t*)g_CSTabBtn + 0x17c) = g_VanityTabActive ? 1 : 0;
    }
}

static void* CreateVanitySlotWidget(void* invWin, void* nifPtr, const char* nodeName, int baseX, int baseY, int equipSlotId) {
    int x = 0, y = 0;
    void* bgTex = g_LoadNifTex(nifPtr, nodeName, &x, &y, NULL);
    if (!bgTex) {
        XelionLog("[Vanity] NIF node '%s' not found for slot %d", nodeName, equipSlotId);
        return NULL;
    }
    void* bgImg = g_CreateStaticImg(x - baseX, y - baseY, bgTex, invWin, 0, 0);
    g_MyVanityBgImgs[equipSlotId - VANITY_SLOT_MIN] = bgImg;

    void* slotW = g_CreateEquipSlot((x - baseX) + 1, (y - baseY) + 1, equipSlotId, invWin);
    if (!slotW) {
        return NULL;
    }

    g_SetSlotIcon(slotW, NULL, 1);
    void** vtbl = *(void***)slotW;
    typedef void (__thiscall *fn_SetCmd_t)(void*, uint32_t);
    ((fn_SetCmd_t)vtbl[0x204 / 4])(slotW, 5); // click cmd
    ((fn_SetCmd_t)vtbl[0x230 / 4])(slotW, 6); // dbl-click cmd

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
// Hook 1: Tail of InventoryWin::Create (replaces CALL 0x5176a0 at 0x0051cd5d)
// -----------------------------------------------------------------------------
static void __thiscall Hook_InventoryWin_CreateTail(void* invWin, int tabIdx) {
    g_InvWin = invWin;
    g_CSTabBtn = NULL;
    memset(g_MyVanityWidgets, 0, sizeof(g_MyVanityWidgets));
    memset(g_MyVanityBgImgs, 0, sizeof(g_MyVanityBgImgs));

    void* callerEbp = __builtin_frame_address(1);
    if (callerEbp) {
        void* nifPtr = *(void**)((char*)callerEbp - 0xa8);
        if (nifPtr) {
            int baseX = 0, baseY = 0;
            g_LoadNifTex(nifPtr, "Frame", &baseX, &baseY, NULL);

            // 1. Slot 30 (Omamori) at EquipSlot012
            CreateVanitySlotWidget(invWin, nifPtr, "EquipSlot012", baseX, baseY, 30);

            // 2. 14 Vanity overlay slots at EquipSlotOvr013..026
            char nodeName[32];
            for (int i = 0; i < 14; i++) {
                snprintf(nodeName, sizeof(nodeName), "EquipSlotOvr%03d", 13 + i);
                CreateVanitySlotWidget(invWin, nifPtr, nodeName, baseX, baseY, g_OvrSlotIds[i]);
            }

            // 3. CSTab toggle button (CSTabOff / CSTabOn)
            int tx = 0, ty = 0;
            void* tabTex = g_LoadNifTex(nifPtr, "CSTabOff", &tx, &ty, NULL);
            if (tabTex) {
                g_AddNifTex(tabTex, nifPtr, "CSTabOn");
                g_CSTabBtn = g_CreateTabBtn(tx - baseX, ty - baseY, tabTex, invWin, CMD_ID_CSTAB, 0);
                XelionLog("[Vanity] Created CSTab button at (%d,%d) -> %p", tx - baseX, ty - baseY, g_CSTabBtn);
            } else {
                XelionLog("[Vanity] Warning: CSTabOff not found in ChrInv.nif");
            }

            ApplyVanityTabVisibility(invWin);
        }
    }

    g_SelectInvTab(invWin, tabIdx);
}

// -----------------------------------------------------------------------------
// Hook 2: InventoryWin::SetSlotItem (0x00515010)
// -----------------------------------------------------------------------------
static uint8_t __thiscall Hook_SetSlotItem(void* invWin, int storageType, void* itemObj, int slotIdx) {
    if (storageType == 8 && slotIdx >= VANITY_SLOT_MIN && slotIdx <= VANITY_SLOT_MAX) {
        void* w = g_MyVanityWidgets[slotIdx - VANITY_SLOT_MIN];
        if (w) {
            g_SetSlotIcon(w, itemObj, 1);
        }
        return 1;
    }
    return g_OrigSetSlotItem(invWin, storageType, itemObj, slotIdx);
}

// -----------------------------------------------------------------------------
// Hook 3: ItemManager::SetEquipItem (0x004c2ae0)
// -----------------------------------------------------------------------------
static void __thiscall Hook_ItemMgr_SetEquipItem(void* itemMgr, void* itemObj, int slotIdx) {
    if (slotIdx >= VANITY_SLOT_MIN && slotIdx <= VANITY_SLOT_MAX) {
        SetRefCountedItem(&g_MyVanityItemObjs[slotIdx - VANITY_SLOT_MIN], itemObj);
        return;
    }
    g_OrigItemMgrSetEquip(itemMgr, itemObj, slotIdx);
}

// -----------------------------------------------------------------------------
// Hook 4: InventoryWin::OnCommand (0x0051e8d0)
// -----------------------------------------------------------------------------
static void __thiscall Hook_OnCommand(void* invWin, uint32_t cmdId, uint32_t param) {
    if (cmdId == CMD_ID_CSTAB) {
        g_VanityTabActive = !g_VanityTabActive;
        ApplyVanityTabVisibility(invWin);
        return;
    }
    g_OrigOnCommand(invWin, cmdId, param);
}

// -----------------------------------------------------------------------------
// Hook 5: InventoryWin::OnEquipDblClick (0x005171d0)
// -----------------------------------------------------------------------------
static void __thiscall Hook_OnEquipDblClick(void* invWin, int equipSlot) {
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
// Hook 6: InventoryWin::OnEquipClick (0x00518ad0) — prevent OOB on slots 30..44
// -----------------------------------------------------------------------------
static void __thiscall Hook_OnEquipClick(void* invWin, int equipSlot) {
    if (equipSlot >= VANITY_SLOT_MIN && equipSlot <= VANITY_SLOT_MAX) {
        return;
    }
    g_OrigOnEquipClick(invWin, equipSlot);
}

// -----------------------------------------------------------------------------
// Hook 7: CharacterEquipRenderer::EquipItem (0x0065a740)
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
// Hook 8: CharacterEquipRenderer::UnequipSlot (0x0065b0f0)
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
// Hook 9: On_NC_ITEM_EQUIPCHANGE_CMD (0x004ab400, packet 0x3002)
// Intercepts slots 30..44 safely without touching 0xa8d424[slot].
// -----------------------------------------------------------------------------
static void __thiscall Hook_OnEquipChangeCmd(void* gameMgr, uint32_t unused, const uint8_t* pkt) {
    if (pkt) {
        uint8_t slot = pkt[2];
        if (slot >= VANITY_SLOT_MIN && slot <= VANITY_SLOT_MAX) {
            uint8_t localBuf[128];
            void* itemObj = g_ParseItemData(pkt + 3, localBuf);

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
// Hook 10: Initial 3D equip on map enter (replaces CALL 0x67f570 at 0x0048154e)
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
    if (*(uint8_t*)0x00515010 != 0x55 || *(uint8_t*)0x0051e8d0 != 0x55 ||
        *(uint8_t*)0x005171d0 != 0x55 || *(uint8_t*)0x00518ad0 != 0x55 ||
        *(uint8_t*)0x004c2ae0 != 0x55 || *(uint8_t*)0x004ab400 != 0x55 ||
        *(uint8_t*)0x0065a740 != 0x55 || *(uint8_t*)0x0065b0f0 != 0x55 ||
        *(uint8_t*)0x0051cd5d != 0xE8 || *(uint8_t*)0x0048154e != 0xE8) {
        XelionLog("[Vanity] Binary signature mismatch, skipping module.");
        return;
    }

    g_OrigSetSlotItem      = (fn_SetSlotItem_t)     XelionInstallDetour(0x00515010, (void*)Hook_SetSlotItem,      6);
    g_OrigOnCommand        = (fn_OnCommand_t)       XelionInstallDetour(0x0051e8d0, (void*)Hook_OnCommand,        8);
    g_OrigOnEquipDblClick  = (fn_OnEquipDblClick_t) XelionInstallDetour(0x005171d0, (void*)Hook_OnEquipDblClick,  8);
    g_OrigOnEquipClick     = (fn_OnEquipClick_t)    XelionInstallDetour(0x00518ad0, (void*)Hook_OnEquipClick,     9);
    g_OrigItemMgrSetEquip  = (fn_ItemMgrSetEquip_t) XelionInstallDetour(0x004c2ae0, (void*)Hook_ItemMgr_SetEquipItem, 6);
    g_OrigOnEquipChangeCmd = (fn_OnEquipChangeCmd_t)XelionInstallDetour(0x004ab400, (void*)Hook_OnEquipChangeCmd, 9);
    g_OrigRendererEquip    = (fn_RendererEquip_t)   XelionInstallDetour(0x0065a740, (void*)Hook_RendererEquip,    6);
    g_OrigRendererUnequip  = (fn_RendererUnequip_t) XelionInstallDetour(0x0065b0f0, (void*)Hook_RendererUnequip,  6);

    BOOL okCreateTail = XelionPatchCall32(0x0051cd5d, (void*)Hook_InventoryWin_CreateTail);
    BOOL okInitAttach = XelionPatchCall32(0x0048154e, (void*)Hook_InitPlayerAttach);

    XelionLog("[Vanity] Installed hooks: setSlot=%p cmd=%p dbl=%p clk=%p mgr=%p eqChg=%p renEq=%p renUn=%p tail=%d init=%d",
              (void*)g_OrigSetSlotItem, (void*)g_OrigOnCommand, (void*)g_OrigOnEquipDblClick,
              (void*)g_OrigOnEquipClick, (void*)g_OrigItemMgrSetEquip, (void*)g_OrigOnEquipChangeCmd,
              (void*)g_OrigRendererEquip, (void*)g_OrigRendererUnequip, okCreateTail, okInitAttach);
}
