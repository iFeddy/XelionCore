// Beauty Shop 4th Tab Patch (Grade 6: "Extravagante" faces/hairs & "Combinado" colors)
// Targets AstraClient Fiesta.exe (ImageBase 0x00400000, non-ASLR).

#include "patch_common.h"

// -----------------------------------------------------------------------------
// Fiesta.exe function pointers
// -----------------------------------------------------------------------------
typedef void*    (__cdecl    *fn_LoadNifTex_t)(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas);
typedef void*    (__cdecl    *fn_GetUIAtlas_t)(int atlasId);
typedef void     (__thiscall *fn_AddNifTex_t)(void* texObj, void* nif, const char* nodeName);
typedef void*    (__cdecl    *fn_CreateTabBtn_t)(int x, int y, void* texObj, void* parentWnd, int cmdId, int zero);
typedef uint32_t (__cdecl    *fn_GetColor_t)(int colorIdx);
typedef void*    (__cdecl    *fn_CreateLabel_t)(int z0, int align3, int w, int h, uint32_t color, void* parentBtn, int z1, int z2);
typedef void     (__thiscall *fn_SetTextFlag_t)(void* textObj, int flag);

typedef void     (__thiscall *fn_LoadFaces_t)(void* hairShopWin, uint32_t maxGrade, uint32_t minGrade);
typedef void     (__thiscall *fn_LoadHairs_t)(void* hairShopWin, uint32_t maxGrade, uint32_t minGrade);
typedef void     (__thiscall *fn_LoadColors_t)(void* hairShopWin, uint32_t maxGrade, uint32_t minGrade);

typedef void     (__thiscall *fn_SelectShapeTab_t)(void* hairShopWin, uint8_t tabIdx);
typedef void     (__thiscall *fn_SelectColorTab_t)(void* hairShopWin, uint8_t tabIdx);
typedef void     (__thiscall *fn_OnCommand_t)(void* hairShopWin, int cmdId, uint32_t param);
typedef uint8_t  (__thiscall *fn_CalcCouponIdx_t)(void* frameWork, uint8_t* outChanged);

static const fn_LoadNifTex_t    g_LoadNifTex    = (fn_LoadNifTex_t)0x008babc0;
static const fn_GetUIAtlas_t    g_GetUIAtlas    = (fn_GetUIAtlas_t)0x004291d0;
static const fn_AddNifTex_t     g_AddNifTex     = (fn_AddNifTex_t)0x008bb0d0;
static const fn_CreateTabBtn_t  g_CreateTabBtn  = (fn_CreateTabBtn_t)0x004503a0;
static const fn_GetColor_t      g_GetColor      = (fn_GetColor_t)0x0041b480;
static const fn_CreateLabel_t   g_CreateLabel   = (fn_CreateLabel_t)0x008b44a0;
static const fn_SetTextFlag_t   g_SetTextFlag   = (fn_SetTextFlag_t)0x008c8eb0;

static const fn_LoadFaces_t     g_LoadFaces     = (fn_LoadFaces_t)0x0062acd0;
static const fn_LoadHairs_t     g_LoadHairs     = (fn_LoadHairs_t)0x0062ade0;
static const fn_LoadColors_t    g_LoadColors    = (fn_LoadColors_t)0x0062aff0;
static const fn_CalcCouponIdx_t g_CalcCouponIdx = (fn_CalcCouponIdx_t)0x00627a80;

static fn_SelectShapeTab_t g_OrigSelectShapeTab = NULL;
static fn_SelectColorTab_t g_OrigSelectColorTab = NULL;
static fn_OnCommand_t      g_OrigOnCommand      = NULL;

// -----------------------------------------------------------------------------
// Helper: Create a Beauty Shop tab button using posNode for (x, y) and
// texOffNode/texOnNode (Tab03) for the real native button skin/textures.
// -----------------------------------------------------------------------------
static void* CreateBeautyTabButton(
    void* hairShopWin,
    void* nifPtr,
    const char* posNode,
    const char* texOffNode,
    const char* texOnNode,
    int cmdId,
    const char* labelText)
{
    void* uiAtlas = g_GetUIAtlas(4);
    int x = 0, y = 0;
    if (!g_LoadNifTex(nifPtr, posNode, &x, &y, uiAtlas)) {
        XelionLog("[BeautyShop] NIF pos node '%s' not found, skipping cmdId=%d", posNode, cmdId);
        return NULL;
    }

    int dummyX = 0, dummyY = 0;
    void* texObj = g_LoadNifTex(nifPtr, texOffNode, &dummyX, &dummyY, uiAtlas);
    if (!texObj) {
        XelionLog("[BeautyShop] NIF tex node '%s' not found, skipping cmdId=%d", texOffNode, cmdId);
        return NULL;
    }
    g_AddNifTex(texObj, nifPtr, texOnNode);

    void* btn = g_CreateTabBtn(x, y, texObj, hairShopWin, cmdId, 0);
    if (!btn) {
        XelionLog("[BeautyShop] CreateTabBtn failed for '%s'", posNode);
        return NULL;
    }

    void** btnVtbl = *(void***)btn;
    typedef int (__thiscall *fn_GetDim_t)(void*);
    int w = ((fn_GetDim_t)btnVtbl[0x90 / 4])(btn);
    int h = ((fn_GetDim_t)btnVtbl[0x94 / 4])(btn);

    uint32_t bgColor = g_GetColor(0);
    void* label = g_CreateLabel(0, 3, w, h, bgColor, btn, 0, 0);
    if (label) {
        void** lblVtbl = *(void***)label;
        typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
        typedef void (__thiscall *fn_SetStr_t)(void*, const char*);

        ((fn_SetU32_t)lblVtbl[0x1e8 / 4])(label, 5);
        ((fn_SetStr_t)lblVtbl[0x1d8 / 4])(label, labelText);
        ((fn_SetU32_t)lblVtbl[0x1c4 / 4])(label, g_GetColor(3));

        void* innerText = *(void**)((char*)label + 0x120);
        if (innerText) {
            g_SetTextFlag(innerText, 1);
        }
        ((fn_SetU32_t)lblVtbl[0xf0 / 4])(label, 0);
    }

    XelionLog("[BeautyShop] Created tab '%s' (cmdId=%d) at (%d,%d) %dx%d -> %p",
              labelText, cmdId, x, y, w, h, btn);
    return btn;
}

// -----------------------------------------------------------------------------
// Hook: sub_62b0b0 (Shape tab selection: 0=Basic, 1=Premium, 2=Deluxe, 3=Grade6)
// -----------------------------------------------------------------------------
static void __thiscall Hook_SelectShapeTab(void* thisPtr, uint8_t tabIdx) {
    if (tabIdx == 3) {
        void** btns = (void**)((char*)thisPtr + 0x16c);
        for (int i = 0; i < 4; i++) {
            if (btns[i]) {
                *((uint8_t*)btns[i] + 0x17c) = (i == 3) ? 1 : 0;
            }
        }
        uint8_t mode = *((uint8_t*)thisPtr + 0x18c);
        if (mode == 1) {
            g_LoadHairs(thisPtr, 6, 6);
        } else if (mode == 2) {
            g_LoadFaces(thisPtr, 6, 6);
        }
        return;
    }
    g_OrigSelectShapeTab(thisPtr, tabIdx);
}

// -----------------------------------------------------------------------------
// Hook: sub_62b190 (Color tab selection: 0=Basic, 1=Premium, 2=Deluxe, 3=Grade6)
// -----------------------------------------------------------------------------
static void __thiscall Hook_SelectColorTab(void* thisPtr, uint8_t tabIdx) {
    if (tabIdx == 3) {
        void** btns = (void**)((char*)thisPtr + 0x17c);
        for (int i = 0; i < 4; i++) {
            if (btns[i]) {
                *((uint8_t*)btns[i] + 0x17c) = (i == 3) ? 1 : 0;
            }
        }
        g_LoadColors(thisPtr, 6, 6);
        return;
    }
    g_OrigSelectColorTab(thisPtr, tabIdx);
}

// -----------------------------------------------------------------------------
// Hook: CHairShopwin::vfunc_95 (0x0062b520) — button command dispatcher
// -----------------------------------------------------------------------------
static void __thiscall Hook_OnCommand(void* thisPtr, int cmdId, uint32_t param) {
    if (cmdId == 6 || cmdId == 11) {
        volatile DWORD* lastTick = (volatile DWORD*)0x00a8b9f8;
        DWORD now = GetTickCount();
        if (*lastTick != 0) {
            if ((DWORD)(now - *lastTick) < 500) {
                return;
            }
            *lastTick = 0;
        } else {
            *lastTick = now;
        }
        if (cmdId == 6) {
            Hook_SelectShapeTab(thisPtr, 3);
        } else {
            Hook_SelectColorTab(thisPtr, 3);
        }
        return;
    }
    g_OrigOnCommand(thisPtr, cmdId, param);
}

// -----------------------------------------------------------------------------
// Hook: Tail of CHairShopwin::vfunc_135 (replaces CALL 0x62b190 at 0x0062c930)
// -----------------------------------------------------------------------------
static void __thiscall Hook_VFunc135Tail(void* thisPtr, uint8_t tabIdx) {
    void* callerEbp = __builtin_frame_address(1);
    if (callerEbp) {
        void* nifPtr = *(void**)((char*)callerEbp - 0x134);
        if (nifPtr) {
            void* shapeTab4 = CreateBeautyTabButton(
                thisPtr, nifPtr, "Shape_Tab05_Off", "Shape_Tab03_Off", "Shape_Tab03_On", 6, "Extravagante");
            if (shapeTab4) {
                *(void**)((char*)thisPtr + 0x178) = shapeTab4;
                void** vtbl = *(void***)shapeTab4;
                typedef void (__thiscall *fn_SetBool_t)(void*, uint32_t);
                ((fn_SetBool_t)vtbl[0xf0 / 4])(shapeTab4, 0);
                ((fn_SetBool_t)vtbl[0x100 / 4])(shapeTab4, 0);
            }

            void* colorTab4 = CreateBeautyTabButton(
                thisPtr, nifPtr, "Color_Tab04_Off", "Color_Tab03_Off", "Color_Tab03_On", 11, "Combinado");
            if (colorTab4) {
                *(void**)((char*)thisPtr + 0x188) = colorTab4;
            }
        }
    }
    Hook_SelectColorTab(thisPtr, tabIdx);
}

// -----------------------------------------------------------------------------
// Hook: Replace CALL 0x627a80 at 0x00627bb4 inside sub_627b90 (OK coupon check)
// Grade 6 requires HairShop06 (30495) transported in unused slot items[2].
// -----------------------------------------------------------------------------
static uint8_t __thiscall Hook_CalcCouponIdx(void* frameWork, uint8_t* outChanged) {
    uint8_t idx = g_CalcCouponIdx(frameWork, outChanged);
    uint8_t curGender  = (*((uint8_t*)frameWork + 0x64)) >> 7;
    uint8_t origGender = *((uint8_t*)frameWork + 0xbf);
    if (curGender == origGender && idx >= 5) {
        uint16_t count6 = *(uint16_t*)((char*)frameWork + 0xa6 + 2 * 4);
        return (count6 > 0) ? 2 : 5;
    }
    return idx;
}

void PatchBeautyShop_Install(void) {
    if (*(uint8_t*)0x0062b0b0 != 0x55 || *(uint8_t*)0x0062b190 != 0x55 ||
        *(uint8_t*)0x0062b520 != 0x55 || *(uint8_t*)0x0062c930 != 0xE8) {
        XelionLog("[BeautyShop] Binary signature mismatch, skipping module.");
        return;
    }

    g_OrigSelectShapeTab = (fn_SelectShapeTab_t)XelionInstallDetour(0x0062b0b0, (void*)Hook_SelectShapeTab, 6);
    g_OrigSelectColorTab = (fn_SelectColorTab_t)XelionInstallDetour(0x0062b190, (void*)Hook_SelectColorTab, 5);
    g_OrigOnCommand      = (fn_OnCommand_t)XelionInstallDetour(0x0062b520, (void*)Hook_OnCommand, 10);
    BOOL okTail          = XelionPatchCall32(0x0062c930, (void*)Hook_VFunc135Tail);
    BOOL okCoupon        = XelionPatchCall32(0x00627bb4, (void*)Hook_CalcCouponIdx);

    XelionLog("[BeautyShop] Installed hooks: shape=%p color=%p cmd=%p tail=%d coupon=%d",
              (void*)g_OrigSelectShapeTab, (void*)g_OrigSelectColorTab,
              (void*)g_OrigOnCommand, okTail, okCoupon);
}
