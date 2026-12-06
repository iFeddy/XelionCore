// Void Storage / Extra CS Inventory (Box 18, Game\CSInvent.nif) Patch
// Targets AstraClient Fiesta.exe (ImageBase 0x00400000, non-ASLR).
// 1:1 parity with 10.7.2/Fiesta.exe CSTabInvestoryWin (StorageType = 18, 2 tabs x 144 slots = 288 slots).

#include "patch_common.h"
#include <stdio.h>
#include <string.h>

#define VOID_BOX_ID        18
#define VOID_TAB_SLOTS     144
#define VOID_TOTAL_SLOTS   288
#define VOID_SLOT_ID_BASE  100  // virtual equipSlotId 100..243 for the 144 visible slots

#define CMD_ID_VOID_TOGGLE 0x1F // exact 10.7.2 CSTab button cmdId
#define CMD_ID_VOID_CLOSE  0x110
#define CMD_ID_VOID_TAB1   0x111
#define CMD_ID_VOID_TAB2   0x112

// CP1252 Spanish strings (Fiesta.exe is Win32 ANSI/CP1252: 0xED = 'í')
#define STR_VOID_TITLE     "Inventario de vac\xEDos"
#define STR_VOID_TAB1      "Inventario de vac\xEDos I"
#define STR_VOID_TAB2      "Inventario de vac\xEDos II"

// AstraClient function pointers (verified @ ImageBase 0x00400000)
typedef void*   (__cdecl    *fn_VS_LoadNifTex_t)(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas);
typedef void    (__thiscall *fn_VS_AddNifTex_t)(void* texObj, void* nif, const char* nodeName);
typedef uint8_t (__cdecl    *fn_VS_GetNodeRect_t)(void* nif, const char* nodeName, int* outX, int* outY, int* outW, int* outH);
typedef void*   (__cdecl    *fn_VS_GetFont_t)(int fontId);
typedef void*   (__cdecl    *fn_VS_CreateText_t)(int x, int y, int w, int h, void* font, void* parentWnd, int z1, int z2);
typedef void    (__thiscall *fn_VS_SetTooltip_t)(void* widget, const char* text);
typedef void*   (__cdecl    *fn_VS_CreateStaticImg_t)(int x, int y, void* texObj, void* parentWnd, int z1, int z2);
typedef void*   (__cdecl    *fn_VS_CreateToggleBtn_t)(int x, int y, void* texObj, void* parentWnd, int cmdId, int z1, int z2);
typedef void*   (__cdecl    *fn_VS_CreateEquipSlot_t)(int x, int y, int equipSlotId, void* parentWnd);
typedef void    (__thiscall *fn_VS_SetSlotIcon_t)(void* slotWidget, void* itemObj, int flag);
typedef void    (__thiscall *fn_VS_SlotEnable_t)(void* slotWidget, int flag);
typedef void*   (__thiscall *fn_VS_GetSlotItem_t)(void* slotWidget);
typedef void*   (__cdecl    *fn_VS_ParseItemData_t)(const uint8_t* data, void* outBuf);
typedef void*   (__cdecl    *fn_VS_ParseClientItemEntry_t)(const uint8_t* entryPtr, uint16_t* outLoc, int* outBytesRead);
typedef void    (__thiscall *fn_VS_PlayItemSound_t)(void* soundMgr, uint32_t itemId);
typedef void    (__cdecl    *fn_VS_InitPaths_t)(void);
typedef char*   (__cdecl    *fn_VS_BuildPath_t)(const char* dir, const char* file);
typedef void    (__cdecl    *fn_VS_LoadNifStream_t)(const char* path, void** outNode, uint32_t loadArg);
typedef void    (__thiscall *fn_VS_OnCellChangeCmd_t)(void* gameMgr, uint32_t unused, const uint8_t* pkt);
typedef uint8_t (__thiscall *fn_VS_InvWinOnDrop_t)(void* slotW, void** dragPtrPtr, uint32_t a2, uint32_t a3);

static const fn_VS_LoadNifTex_t           vs_LoadNifTex           = (fn_VS_LoadNifTex_t)0x008babc0;
static const fn_VS_AddNifTex_t            vs_AddNifTex            = (fn_VS_AddNifTex_t)0x008bb0d0;
static const fn_VS_GetNodeRect_t          vs_GetNodeRect          = (fn_VS_GetNodeRect_t)0x008b6c60;
static const fn_VS_GetFont_t              vs_GetFont              = (fn_VS_GetFont_t)0x0041b480;
static const fn_VS_CreateText_t           vs_CreateText           = (fn_VS_CreateText_t)0x008b44a0;
static const fn_VS_SetTooltip_t           vs_SetTooltip           = (fn_VS_SetTooltip_t)0x008b2920;
static const fn_VS_CreateStaticImg_t      vs_CreateStaticImg      = (fn_VS_CreateStaticImg_t)0x008b3930;
static const fn_VS_CreateToggleBtn_t      vs_CreateToggleBtn      = (fn_VS_CreateToggleBtn_t)0x008bdb90;
static const fn_VS_CreateEquipSlot_t      vs_CreateEquipSlot      = (fn_VS_CreateEquipSlot_t)0x00519680;
static const fn_VS_SetSlotIcon_t          vs_SetSlotIcon          = (fn_VS_SetSlotIcon_t)0x005b4880;
static const fn_VS_SlotEnable_t           vs_SlotEnable           = (fn_VS_SlotEnable_t)0x005b1e80;
static const fn_VS_GetSlotItem_t          vs_GetSlotItem          = (fn_VS_GetSlotItem_t)0x005b4180;
static const fn_VS_ParseItemData_t        vs_ParseItemData        = (fn_VS_ParseItemData_t)0x006679f0;
static const fn_VS_ParseClientItemEntry_t vs_ParseClientItemEntry = (fn_VS_ParseClientItemEntry_t)0x00668fc0;
static const fn_VS_PlayItemSound_t        vs_PlayItemSound        = (fn_VS_PlayItemSound_t)0x0069b180;
static const fn_VS_InitPaths_t            vs_InitPaths            = (fn_VS_InitPaths_t)0x0041a840;
static const fn_VS_BuildPath_t            vs_BuildPath            = (fn_VS_BuildPath_t)0x00403c80;
static const fn_VS_LoadNifStream_t        vs_LoadNifStream        = (fn_VS_LoadNifStream_t)0x008b6130;

static fn_VS_OnCellChangeCmd_t g_OrigOnCellChangeCmd = NULL;
static fn_VS_InvWinOnDrop_t    g_OrigInvWinOnDrop    = NULL;

// Tracked movable panel child (for independent dragging)
#define MAX_PANEL_WIDGETS 320
typedef struct {
    void* widget;
    int   relX; // offset relative to panel Frame top-left
    int   relY;
} PanelChild;

static PanelChild g_PanelChildren[MAX_PANEL_WIDGETS];
static int        g_PanelChildCount = 0;

static void TrackPanelWidget(void* w, int relX, int relY) {
    if (!w || g_PanelChildCount >= MAX_PANEL_WIDGETS) return;
    g_PanelChildren[g_PanelChildCount].widget = w;
    g_PanelChildren[g_PanelChildCount].relX   = relX;
    g_PanelChildren[g_PanelChildCount].relY   = relY;
    g_PanelChildCount++;
}

static int WidgetGetX(void* w) {
    if (!w) return 0;
    void** vtbl = *(void***)w;
    typedef int (__thiscall *fn_GetInt_t)(void*);
    return ((fn_GetInt_t)vtbl[0xa4 / 4])(w);
}

static int WidgetGetY(void* w) {
    if (!w) return 0;
    void** vtbl = *(void***)w;
    typedef int (__thiscall *fn_GetInt_t)(void*);
    return ((fn_GetInt_t)vtbl[0xa8 / 4])(w);
}

static void WidgetSetPos(void* w, int x, int y) {
    if (!w) return;
    void** vtbl = *(void***)w;
    typedef void (__thiscall *fn_SetInt_t)(void*, int);
    ((fn_SetInt_t)vtbl[0xac / 4])(w, x);
    ((fn_SetInt_t)vtbl[0xb0 / 4])(w, y);
}

// Main InventoryWin toggle button (inactive when closed, active when open)
static void* g_CSTabInactiveBtn = NULL;
static void* g_CSTabActiveBtn   = NULL;

// Panel widgets
static void* g_CSBgWidgets[8] = {0}; // Frame, Theme, Panel01, Panel02, IconSlot
static int   g_CSBgCount = 0;
static void* g_CSTitleText = NULL;
static void* g_CSCloseBtn = NULL;
static void* g_CSTab1ActiveBtn   = NULL;
static void* g_CSTab1InactiveBtn = NULL;
static void* g_CSTab2ActiveBtn   = NULL;
static void* g_CSTab2InactiveBtn = NULL;
static void* g_CSTab1Roman = NULL;
static void* g_CSTab2Roman = NULL;
static void* g_CSSlotBgImgs[VOID_TAB_SLOTS]  = {0}; // 144 visible dark grid squares
static void* g_CSSlotWidgets[VOID_TAB_SLOTS] = {0}; // 144 interactive item widgets on top
static void* g_Box18Items[VOID_TOTAL_SLOTS]  = {0};

static int   g_VoidOpen = 0;
static int   g_VoidTab  = 0; // 0 = Tab I (0..143), 1 = Tab II (144..287)
static int   g_Box18ChunkActive = 0;

// Panel drag state (offset relative to InventoryWin)
static int   g_PanelW = 440;
static int   g_PanelOffX = -444;
static int   g_PanelOffY = 0;
static int   g_DraggingVoid = 0;
static int   g_PrevLBtnDown = 0;
static int   g_DragStartMouseX = 0;
static int   g_DragStartMouseY = 0;
static int   g_DragStartOffX = 0;
static int   g_DragStartOffY = 0;

static int GetTexWidth(void* texObj) {
    if (!texObj) return 0;
    void** arr = *(void***)((char*)texObj + 0x24);
    if (!arr || !arr[0]) return 0;
    return *(int*)((char*)arr[0] + 0x14);
}

static void AttachButtonTooltip(void* btn, const char* text) {
    if (!btn || !text) return;
    void* ttMgr = *(void**)0x00a83098;
    if (ttMgr) {
        *(void**)((char*)btn + 0x110) = ttMgr;
        vs_SetTooltip(btn, text);
    }
}

static void* CreateCenteredLabel(void* invWin, int x, int y, int w, int h, int fontId, const char* text) {
    void* font = vs_GetFont(fontId);
    void* lbl = vs_CreateText(x, y, w, h, font, invWin, 0, 0);
    if (lbl) {
        void** tv = *(void***)lbl;
        typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
        typedef void (__thiscall *fn_SetPtr_t)(void*, const void*);
        ((fn_SetU32_t)tv[0x1e8 / 4])(lbl, 1);                     // center align
        ((fn_SetPtr_t)tv[0x1d4 / 4])(lbl, (const void*)0x00a5e780); // official color
        ((fn_SetPtr_t)tv[0x1d8 / 4])(lbl, text);
        XelionSetWidgetDrawOnly(lbl, 0);
    }
    return lbl;
}

static void RepositionVoidPanel(int offX, int offY) {
    g_PanelOffX = offX;
    g_PanelOffY = offY;
    for (int i = 0; i < g_PanelChildCount; i++) {
        WidgetSetPos(g_PanelChildren[i].widget, offX + g_PanelChildren[i].relX, offY + g_PanelChildren[i].relY);
    }
}

static void UpdateVoidPanelDrag(void) {
    int lbtnDown = (GetAsyncKeyState(VK_LBUTTON) & 0x8000) ? 1 : 0;
    if (!g_VoidOpen) {
        g_DraggingVoid = 0;
        g_PrevLBtnDown = lbtnDown;
        return;
    }

    void* invWin = XelionGetInvWin();
    HWND hWnd = GetActiveWindow();
    if (!invWin || !hWnd) {
        g_DraggingVoid = 0;
        g_PrevLBtnDown = lbtnDown;
        return;
    }

    POINT pt;
    if (!GetCursorPos(&pt) || !ScreenToClient(hWnd, &pt)) {
        g_PrevLBtnDown = lbtnDown;
        return;
    }

    if (lbtnDown && !g_PrevLBtnDown) {
        // Mouse just pressed: check if inside Void Inventory title bar (excluding close button)
        if (*(void**)0x00b59830 == NULL) {
            int invX = WidgetGetX(invWin);
            int invY = WidgetGetY(invWin);
            int px = invX + g_PanelOffX;
            int py = invY + g_PanelOffY;
            if (pt.x >= px && pt.x <= px + g_PanelW - 36 && pt.y >= py && pt.y <= py + 32) {
                g_DraggingVoid = 1;
                g_DragStartMouseX = pt.x;
                g_DragStartMouseY = pt.y;
                g_DragStartOffX = g_PanelOffX;
                g_DragStartOffY = g_PanelOffY;
            }
        }
    } else if (lbtnDown && g_DraggingVoid) {
        int newOffX = g_DragStartOffX + (pt.x - g_DragStartMouseX);
        int newOffY = g_DragStartOffY + (pt.y - g_DragStartMouseY);
        if (newOffX != g_PanelOffX || newOffY != g_PanelOffY) {
            RepositionVoidPanel(newOffX, newOffY);
        }
    } else if (!lbtnDown) {
        g_DraggingVoid = 0;
    }

    g_PrevLBtnDown = lbtnDown;
}

static void ApplyVoidVisibility(void) {
    int show = g_VoidOpen ? 1 : 0;

    // Main Inventory button state: inactive when closed, active when open
    XelionSetWidgetVisible(g_CSTabInactiveBtn, !show);
    XelionSetWidgetVisible(g_CSTabActiveBtn,   show);

    for (int i = 0; i < g_CSBgCount; i++) {
        XelionSetWidgetVisible(g_CSBgWidgets[i], show);
    }
    XelionSetWidgetDrawOnly(g_CSTitleText, show);
    XelionSetWidgetVisible(g_CSCloseBtn, show);

    // Tab 1 & Tab 2: ONLY the active tab shows its active graphic; the other shows inactive!
    XelionSetWidgetVisible(g_CSTab1ActiveBtn,   show && (g_VoidTab == 0));
    XelionSetWidgetVisible(g_CSTab1InactiveBtn, show && (g_VoidTab != 0));
    XelionSetWidgetVisible(g_CSTab2ActiveBtn,   show && (g_VoidTab == 1));
    XelionSetWidgetVisible(g_CSTab2InactiveBtn, show && (g_VoidTab != 1));
    XelionSetWidgetDrawOnly(g_CSTab1Roman, show);
    XelionSetWidgetDrawOnly(g_CSTab2Roman, show);

    for (int i = 0; i < VOID_TAB_SLOTS; i++) {
        if (g_CSSlotBgImgs[i]) {
            XelionSetWidgetDrawOnly(g_CSSlotBgImgs[i], show);
        }
        if (g_CSSlotWidgets[i]) {
            int boxSlot = g_VoidTab * VOID_TAB_SLOTS + i;
            vs_SetSlotIcon(g_CSSlotWidgets[i], g_Box18Items[boxSlot], 1);
            XelionSetEquipSlotVisible(g_CSSlotWidgets[i], show);
        }
    }
}

static void ReleaseNiObject(void* obj) {
    if (!obj) return;
    volatile LONG* refPtr = (volatile LONG*)((char*)obj + 4);
    if (InterlockedDecrement(refPtr) == 0) {
        void** vtbl = *(void***)obj;
        typedef void (__thiscall *fn_Dtor_t)(void*, uint32_t);
        ((fn_Dtor_t)vtbl[0])(obj, 1);
    }
}

void PatchVoidStorage_OnInvCreate(void* invWin, void* chrInvNif, int frameBaseX, int frameBaseY) {
    g_CSTabInactiveBtn = NULL;
    g_CSTabActiveBtn   = NULL;
    g_CSBgCount = 0;
    g_PanelChildCount = 0;
    memset(g_CSBgWidgets, 0, sizeof(g_CSBgWidgets));
    g_CSTitleText = NULL;
    g_CSCloseBtn = NULL;
    g_CSTab1ActiveBtn   = NULL;
    g_CSTab1InactiveBtn = NULL;
    g_CSTab2ActiveBtn   = NULL;
    g_CSTab2InactiveBtn = NULL;
    g_CSTab1Roman = NULL;
    g_CSTab2Roman = NULL;
    memset(g_CSSlotBgImgs, 0, sizeof(g_CSSlotBgImgs));
    memset(g_CSSlotWidgets, 0, sizeof(g_CSSlotWidgets));
    g_VoidOpen = 0;
    g_DraggingVoid = 0;

    if (!invWin || !chrInvNif) return;

    // 1. Main Inventory CSTab button (two states: gray/dim CSTabDis when closed, lit CSTabOn when open)
    int bx = 0, by = 0;
    void* csInactTex = vs_LoadNifTex(chrInvNif, "CSTabDis", &bx, &by, NULL);
    if (csInactTex) {
        vs_AddNifTex(csInactTex, chrInvNif, "CSTabOn"); // hover shows lit
        vs_AddNifTex(csInactTex, chrInvNif, "CSTabOn"); // click shows lit
        g_CSTabInactiveBtn = vs_CreateToggleBtn(bx - frameBaseX, by - frameBaseY, csInactTex, invWin, CMD_ID_VOID_TOGGLE, 0, 0);
        AttachButtonTooltip(g_CSTabInactiveBtn, STR_VOID_TITLE);
    }
    int ax = 0, ay = 0;
    void* csActTex = vs_LoadNifTex(chrInvNif, "CSTabOn", &ax, &ay, NULL);
    if (csActTex) {
        vs_AddNifTex(csActTex, chrInvNif, "CSTabOn");
        vs_AddNifTex(csActTex, chrInvNif, "CSTabOn");
        int rx = (bx != 0 || by != 0) ? (bx - frameBaseX) : (ax - frameBaseX);
        int ry = (bx != 0 || by != 0) ? (by - frameBaseY) : (ay - frameBaseY);
        g_CSTabActiveBtn = vs_CreateToggleBtn(rx, ry, csActTex, invWin, CMD_ID_VOID_TOGGLE, 0, 0);
        AttachButtonTooltip(g_CSTabActiveBtn, STR_VOID_TITLE);
    }

    // 2. Load Game\CSInvent.nif and attach panel to the left of InventoryWin
    if (!*(uint8_t*)0x00a7e71c) {
        vs_InitPaths();
    }
    const char* csPath = vs_BuildPath((const char*)0x00a7e510, "Game\\CSInvent.nif");
    void* csNif = NULL;
    vs_LoadNifStream(csPath, &csNif, *(uint32_t*)0x00b597b0);
    if (!csNif) {
        XelionLog("[VoidStorage] Warning: failed to load %s", csPath ? csPath : "(null)");
        return;
    }

    int fx = 0, fy = 0;
    void* frameTex = vs_LoadNifTex(csNif, "Frame", &fx, &fy, NULL);
    g_PanelW = frameTex ? GetTexWidth(frameTex) : 440;
    if (g_PanelW <= 0) g_PanelW = 440;
    g_PanelOffX = -g_PanelW - 4;
    g_PanelOffY = 0;

    if (frameTex && g_CSBgCount < 8) {
        void* w = vs_CreateStaticImg(g_PanelOffX, g_PanelOffY, frameTex, invWin, 0, 0);
        g_CSBgWidgets[g_CSBgCount++] = w;
        TrackPanelWidget(w, 0, 0);
    }

    const char* bgNodes[] = { "Theme", "Panel01", "Panel02", "IconSlot" };
    for (int i = 0; i < 4; i++) {
        int nx = 0, ny = 0;
        void* tex = vs_LoadNifTex(csNif, bgNodes[i], &nx, &ny, NULL);
        if (tex && g_CSBgCount < 8) {
            int relX = nx - fx;
            int relY = ny - fy;
            void* w = vs_CreateStaticImg(g_PanelOffX + relX, g_PanelOffY + relY, tex, invWin, 0, 0);
            g_CSBgWidgets[g_CSBgCount++] = w;
            TrackPanelWidget(w, relX, relY);
        }
    }

    // Real centered WinTitle text ("Inventario de vacíos")
    int tx = 0, ty = 0, tw = 0, th = 0;
    if (vs_GetNodeRect(csNif, "WinTitle", &tx, &ty, &tw, &th)) {
        int relX = tx - fx;
        int relY = (ty - fy) + 2;
        g_CSTitleText = CreateCenteredLabel(invWin, g_PanelOffX + relX, g_PanelOffY + relY, tw, th, 7, STR_VOID_TITLE);
        TrackPanelWidget(g_CSTitleText, relX, relY);
    }

    // Close button
    int clx = 0, cly = 0;
    void* clsTex = vs_LoadNifTex(csNif, "ClsNor", &clx, &cly, NULL);
    if (clsTex) {
        vs_AddNifTex(clsTex, csNif, "ClsOver");
        vs_AddNifTex(clsTex, csNif, "ClsClick");
        int relX = clx - fx;
        int relY = cly - fy;
        g_CSCloseBtn = vs_CreateToggleBtn(g_PanelOffX + relX, g_PanelOffY + relY, clsTex, invWin, CMD_ID_VOID_CLOSE, 0, 0);
        TrackPanelWidget(g_CSCloseBtn, relX, relY);
    }

    // Tab I & Tab II buttons (active = *TabOn orange/gold, inactive = *TabOff blue; hover shows active)
    int t1x = 0, t1y = 0, t1w = 32, t1h = 32;
    vs_GetNodeRect(csNif, "Inv1thTabOff", &t1x, &t1y, &t1w, &t1h);
    int t1RelX = t1x - fx;
    int t1RelY = t1y - fy;
    {
        int dx = 0, dy = 0;
        void* actTex = vs_LoadNifTex(csNif, "Inv1thTabOn", &dx, &dy, NULL);
        if (actTex) {
            vs_AddNifTex(actTex, csNif, "Inv1thTabOn");
            vs_AddNifTex(actTex, csNif, "Inv1thTabOn");
            g_CSTab1ActiveBtn = vs_CreateToggleBtn(g_PanelOffX + t1RelX, g_PanelOffY + t1RelY, actTex, invWin, CMD_ID_VOID_TAB1, 0, 0);
            AttachButtonTooltip(g_CSTab1ActiveBtn, STR_VOID_TAB1);
            TrackPanelWidget(g_CSTab1ActiveBtn, t1RelX, t1RelY);
        }
        void* inactTex = vs_LoadNifTex(csNif, "Inv1thTabOff", &dx, &dy, NULL);
        if (inactTex) {
            vs_AddNifTex(inactTex, csNif, "Inv1thTabOn");
            vs_AddNifTex(inactTex, csNif, "Inv1thTabOn");
            g_CSTab1InactiveBtn = vs_CreateToggleBtn(g_PanelOffX + t1RelX, g_PanelOffY + t1RelY, inactTex, invWin, CMD_ID_VOID_TAB1, 0, 0);
            AttachButtonTooltip(g_CSTab1InactiveBtn, STR_VOID_TAB1);
            TrackPanelWidget(g_CSTab1InactiveBtn, t1RelX, t1RelY);
        }
        // Roman numeral "I" centered inside the small lower-right circle (font 2 = small crisp UI font)
        g_CSTab1Roman = CreateCenteredLabel(invWin, g_PanelOffX + t1RelX + 20, g_PanelOffY + t1RelY + 21, 16, 12, 2, "I");
        TrackPanelWidget(g_CSTab1Roman, t1RelX + 20, t1RelY + 21);
    }

    int t2x = 0, t2y = 0, t2w = 32, t2h = 32;
    vs_GetNodeRect(csNif, "Inv2thTabOff", &t2x, &t2y, &t2w, &t2h);
    int t2RelX = t2x - fx;
    int t2RelY = t2y - fy;
    {
        int dx = 0, dy = 0;
        void* actTex = vs_LoadNifTex(csNif, "Inv2thTabOn", &dx, &dy, NULL);
        if (actTex) {
            vs_AddNifTex(actTex, csNif, "Inv2thTabOn");
            vs_AddNifTex(actTex, csNif, "Inv2thTabOn");
            g_CSTab2ActiveBtn = vs_CreateToggleBtn(g_PanelOffX + t2RelX, g_PanelOffY + t2RelY, actTex, invWin, CMD_ID_VOID_TAB2, 0, 0);
            AttachButtonTooltip(g_CSTab2ActiveBtn, STR_VOID_TAB2);
            TrackPanelWidget(g_CSTab2ActiveBtn, t2RelX, t2RelY);
        }
        void* inactTex = vs_LoadNifTex(csNif, "Inv2thTabOff", &dx, &dy, NULL);
        if (inactTex) {
            vs_AddNifTex(inactTex, csNif, "Inv2thTabOn");
            vs_AddNifTex(inactTex, csNif, "Inv2thTabOn");
            g_CSTab2InactiveBtn = vs_CreateToggleBtn(g_PanelOffX + t2RelX, g_PanelOffY + t2RelY, inactTex, invWin, CMD_ID_VOID_TAB2, 0, 0);
            AttachButtonTooltip(g_CSTab2InactiveBtn, STR_VOID_TAB2);
            TrackPanelWidget(g_CSTab2InactiveBtn, t2RelX, t2RelY);
        }
        // Roman numeral "II" centered inside the small lower-right circle (font 2 = small crisp UI font)
        g_CSTab2Roman = CreateCenteredLabel(invWin, g_PanelOffX + t2RelX + 20, g_PanelOffY + t2RelY + 21, 16, 12, 2, "II");
        TrackPanelWidget(g_CSTab2Roman, t2RelX + 20, t2RelY + 21);
    }

    // 144 slot grid backgrounds FIRST (dark bordered squares), then 144 interactive InvWin widgets ON TOP
    int slotRelX[VOID_TAB_SLOTS];
    int slotRelY[VOID_TAB_SLOTS];
    int slotValid[VOID_TAB_SLOTS];
    memset(slotValid, 0, sizeof(slotValid));

    for (int i = 0; i < VOID_TAB_SLOTS; i++) {
        char nodeName[32];
        snprintf(nodeName, sizeof(nodeName), "EquipSlot%03d", i);
        int sx = 0, sy = 0;
        void* stex = vs_LoadNifTex(csNif, nodeName, &sx, &sy, NULL);
        if (!stex) continue;

        int relX = sx - fx;
        int relY = sy - fy;
        slotRelX[i] = relX;
        slotRelY[i] = relY;
        slotValid[i] = 1;

        g_CSSlotBgImgs[i] = vs_CreateStaticImg(g_PanelOffX + relX, g_PanelOffY + relY, stex, invWin, 0, 0);
        XelionSetWidgetDrawOnly(g_CSSlotBgImgs[i], 0);
        TrackPanelWidget(g_CSSlotBgImgs[i], relX, relY);
    }

    int createdSlots = 0;
    for (int i = 0; i < VOID_TAB_SLOTS; i++) {
        if (!slotValid[i]) continue;
        int relX = slotRelX[i] + 1;
        int relY = slotRelY[i] + 1;
        void* slotW = vs_CreateEquipSlot(g_PanelOffX + relX, g_PanelOffY + relY, VOID_SLOT_ID_BASE + i, invWin);
        if (slotW) {
            vs_SetSlotIcon(slotW, NULL, 1);
            void** vtbl = *(void***)slotW;
            typedef void (__thiscall *fn_SetCmd_t)(void*, uint32_t);
            ((fn_SetCmd_t)vtbl[0x204 / 4])(slotW, 5); // click
            ((fn_SetCmd_t)vtbl[0x230 / 4])(slotW, 6); // dbl-click

            *(uint32_t*)((char*)slotW + 0x1c4) = VOID_BOX_ID;
            *(uint32_t*)((char*)slotW + 0x110) = *(uint32_t*)0x00a81bb4;
            *(uint32_t*)((char*)slotW + 0x130) = 1;
            *(uint8_t*) ((char*)slotW + 0x1c8) = 0;
            vs_SlotEnable(slotW, 0);
            g_CSSlotWidgets[i] = slotW;
            TrackPanelWidget(slotW, relX, relY);
            createdSlots++;
        }
    }

    ReleaseNiObject(csNif);
    ApplyVoidVisibility();
    XelionLog("[VoidStorage] Initialized CSInvent.nif panelW=%d slots=%d tracked=%d", g_PanelW, createdSlots, g_PanelChildCount);
}

void PatchVoidStorage_OnRefreshEquipPanel(void* invWin) {
    (void)invWin;
    ApplyVoidVisibility();
}

int PatchVoidStorage_OnCommand(void* invWin, uint32_t cmdId) {
    (void)invWin;
    if (cmdId == CMD_ID_VOID_TOGGLE) {
        g_VoidOpen = !g_VoidOpen;
        ApplyVoidVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_VOID_CLOSE) {
        g_VoidOpen = 0;
        ApplyVoidVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_VOID_TAB1) {
        g_VoidTab = 0;
        ApplyVoidVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_VOID_TAB2) {
        g_VoidTab = 1;
        ApplyVoidVisibility();
        return 1;
    }
    return 0;
}

int PatchVoidStorage_OnSlotUpdate(void* slotW) {
    uint32_t storageType = *(uint32_t*)((char*)slotW + 0x1c4);
    int slotId = *(int*)((char*)slotW + 0x1c0);
    if (storageType == VOID_BOX_ID && slotId >= VOID_SLOT_ID_BASE && slotId < VOID_SLOT_ID_BASE + VOID_TAB_SLOTS) {
        if (slotId == VOID_SLOT_ID_BASE) {
            UpdateVoidPanelDrag();
        }
        int visIdx = slotId - VOID_SLOT_ID_BASE;
        int boxSlot = g_VoidTab * VOID_TAB_SLOTS + visIdx;
        void* expected = g_Box18Items[boxSlot];
        void* current  = vs_GetSlotItem(slotW);
        if (expected != current) {
            vs_SetSlotIcon(slotW, expected, 1);
        }
        void** vtbl = *(void***)slotW;
        typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
        if (!g_VoidOpen || *(uint8_t*)((char*)slotW + 0x1c8) == 0) {
            ((fn_SetU32_t)vtbl[0x100 / 4])(slotW, 0);
            *(uint8_t*)((char*)slotW + 0xfe) = 0;
            return 1;
        }
        ((fn_SetU32_t)vtbl[0x100 / 4])(slotW, expected ? 1 : 0);
        *(uint8_t*)((char*)slotW + 0xfe) = 1;
        return 1;
    }
    return 0;
}

int PatchVoidStorage_OnSlotDblClick(void* invWin, int slotId) {
    if (slotId < VOID_SLOT_ID_BASE || slotId >= VOID_SLOT_ID_BASE + VOID_TAB_SLOTS) {
        return 0;
    }
    int boxSlot = g_VoidTab * VOID_TAB_SLOTS + (slotId - VOID_SLOT_ID_BASE);
    if (!g_Box18Items[boxSlot]) {
        return 1;
    }
    void** invItems = (void**)0x00a8d124;
    int freeSlot = -1;
    for (int i = 0; i < 96; i++) {
        if (!invItems[i]) {
            freeSlot = i;
            break;
        }
    }
    if (freeSlot < 0) return 1;

    uint16_t fromLoc = (uint16_t)((VOID_BOX_ID << 10) | (boxSlot & 0x3FF));
    uint16_t toLoc   = (uint16_t)((9 << 10) | (freeSlot & 0x3FF));
    void* gameMgr = *(void**)((char*)invWin + 0x128);
    XelionSendItemReloc(gameMgr, fromLoc, toLoc);
    return 1;
}

int PatchVoidStorage_OnSlotClick(void* invWin, int slotId) {
    if (slotId < VOID_SLOT_ID_BASE || slotId >= VOID_SLOT_ID_BASE + VOID_TAB_SLOTS) {
        return 0;
    }
    int boxSlot = g_VoidTab * VOID_TAB_SLOTS + (slotId - VOID_SLOT_ID_BASE);
    void* itemObj = g_Box18Items[boxSlot];
    if (!itemObj) return 1;

    uint32_t mode = *(uint32_t*)0x00a81ba4;
    if (mode == 6 || mode == 7 || mode == 9) return 1;

    *(uint32_t*)((char*)invWin + 0x4f0) = 0;
    *(uint32_t*)((char*)invWin + 0x4e8) = VOID_BOX_ID;
    *(uint32_t*)((char*)invWin + 0x4f8) = 0;
    *(void**)   ((char*)invWin + 0x4f4) = itemObj;
    *(uint32_t*)((char*)invWin + 0x4ec) = (uint32_t)boxSlot;

    void** vtbl = *(void***)itemObj;
    typedef uint32_t (__thiscall *fn_GetIcon_t)(void*);
    *(uint32_t*)((char*)invWin + 0x520) = ((fn_GetIcon_t)vtbl[0x0c / 4])(itemObj);
    *(void**)   ((char*)invWin + 0x4dc) = invWin;
    *(void**)0x00b59830 = (char*)invWin + 0x4d4;

    uint16_t itemId = *(uint16_t*)((char*)itemObj + 8);
    vs_PlayItemSound((void*)0x00a6b738, (uint32_t)itemId);
    return 1;
}

// Hook InvWin::OnDrop (0x0051e390) — handles ALL 3 native drag-and-drop directions
static uint8_t __thiscall Hook_InvWin_OnDrop(void* slotW, void** dragPtrPtr, uint32_t a2, uint32_t a3) {
    if (slotW && dragPtrPtr && *dragPtrPtr && *(uint8_t*)((char*)slotW + 0x1c8) != 0) {
        void* dragWrap = *dragPtrPtr;
        void* dragInfo = *(void**)((char*)dragWrap + 4);
        if (dragInfo) {
            uint32_t dragType = *(uint32_t*)((char*)dragInfo + 8);
            uint32_t srcSlot  = *(uint32_t*)((char*)dragInfo + 12);
            uint32_t dstBox   = *(uint32_t*)((char*)slotW + 0x1c4);
            int      dstSlot  = *(int*)((char*)slotW + 0x1c0);

            if (dstBox == VOID_BOX_ID && dstSlot >= VOID_SLOT_ID_BASE && dstSlot < VOID_SLOT_ID_BASE + VOID_TAB_SLOTS) {
                int dstBox18 = g_VoidTab * VOID_TAB_SLOTS + (dstSlot - VOID_SLOT_ID_BASE);
                if (dragType == 0) {
                    uint16_t fromLoc = (uint16_t)((9 << 10) | (srcSlot & 0x3FF));
                    uint16_t toLoc   = (uint16_t)((VOID_BOX_ID << 10) | (dstBox18 & 0x3FF));
                    XelionSendItemReloc(NULL, fromLoc, toLoc);
                    return 1;
                }
                if (dragType == VOID_BOX_ID) {
                    if ((int)srcSlot != dstBox18) {
                        uint16_t fromLoc = (uint16_t)((VOID_BOX_ID << 10) | (srcSlot & 0x3FF));
                        uint16_t toLoc   = (uint16_t)((VOID_BOX_ID << 10) | (dstBox18 & 0x3FF));
                        XelionSendItemReloc(NULL, fromLoc, toLoc);
                    }
                    return 1;
                }
                return 0;
            }

            if (dstBox == 9 && dragType == VOID_BOX_ID) {
                uint16_t fromLoc = (uint16_t)((VOID_BOX_ID << 10) | (srcSlot & 0x3FF));
                uint16_t toLoc   = (uint16_t)((9 << 10) | (dstSlot & 0x3FF));
                XelionSendItemReloc(NULL, fromLoc, toLoc);
                return 1;
            }
        }
    }
    return g_OrigInvWinOnDrop(slotW, dragPtrPtr, a2, a3);
}

int PatchVoidStorage_OnLoadClientItems(const uint8_t* pkt) {
    if (!pkt || pkt[1] != VOID_BOX_ID) return 0;

    uint8_t count = pkt[0];
    uint8_t flag  = pkt[2];

    if (!g_Box18ChunkActive) {
        for (int i = 0; i < VOID_TOTAL_SLOTS; i++) {
            XelionSetRefCountedItem(&g_Box18Items[i], NULL);
        }
        g_Box18ChunkActive = 1;
    }

    int inPos = 3;
    int loaded = 0;
    for (uint8_t i = 0; i < count; i++) {
        uint8_t dataSize = pkt[inPos];
        int entryLen = 1 + (int)dataSize;
        uint16_t parsedLoc = 0;
        int bytesRead = 0;
        void* itemObj = vs_ParseClientItemEntry(pkt + inPos, &parsedLoc, &bytesRead);
        uint16_t box  = parsedLoc >> 10;
        uint16_t slot = parsedLoc & 0x3FF;
        if (box == VOID_BOX_ID && slot < VOID_TOTAL_SLOTS && itemObj) {
            XelionSetRefCountedItem(&g_Box18Items[slot], itemObj);
            loaded++;
        }
        inPos += (bytesRead > 0) ? bytesRead : entryLen;
    }

    if (flag & 1) {
        g_Box18ChunkActive = 0;
    }

    XelionLog("[VoidStorage] LoadClientItems(0x1047) box=18 count=%u flag=%u loaded=%d bytes=%d",
              (unsigned)count, (unsigned)flag, loaded, inPos);
    return inPos;
}

void PatchVoidStorage_OnClearAll(void) {
    for (int i = 0; i < VOID_TOTAL_SLOTS; i++) {
        XelionSetRefCountedItem(&g_Box18Items[i], NULL);
    }
    g_VoidOpen = 0;
    g_VoidTab  = 0;
    g_Box18ChunkActive = 0;
    g_DraggingVoid = 0;
}

// Intercept 0x3001 PROTO_NC_ITEM_CELLCHANGE_CMD for Box 18
static void __thiscall Hook_OnCellChangeCmd(void* gameMgr, uint32_t unused, const uint8_t* pkt) {
    if (pkt) {
        uint16_t loc = (uint16_t)pkt[2] | ((uint16_t)pkt[3] << 8);
        uint16_t box = loc >> 10;
        uint16_t slot = loc & 0x3FF;
        if (box == VOID_BOX_ID && slot < VOID_TOTAL_SLOTS) {
            uint8_t localBuf[128];
            void* itemObj = vs_ParseItemData(pkt + 4, localBuf);
            XelionSetRefCountedItem(&g_Box18Items[slot], itemObj);
            if (g_VoidOpen) {
                int tabStart = g_VoidTab * VOID_TAB_SLOTS;
                if ((int)slot >= tabStart && (int)slot < tabStart + VOID_TAB_SLOTS) {
                    void* w = g_CSSlotWidgets[slot - tabStart];
                    if (w) {
                        vs_SetSlotIcon(w, itemObj, 1);
                    }
                }
            }
            return;
        }
    }
    g_OrigOnCellChangeCmd(gameMgr, unused, pkt);
}

void PatchVoidStorage_Install(void) {
    if (*(uint8_t*)0x004aaa40 != 0x55 || *(uint8_t*)0x0051e390 != 0x55) {
        XelionLog("[VoidStorage] Binary signature mismatch, skipping.");
        return;
    }
    g_OrigOnCellChangeCmd = (fn_VS_OnCellChangeCmd_t)XelionInstallDetour(
        0x004aaa40, (void*)Hook_OnCellChangeCmd, 6);
    g_OrigInvWinOnDrop = (fn_VS_InvWinOnDrop_t)XelionInstallDetour(
        0x0051e390, (void*)Hook_InvWin_OnDrop, 6);
    XelionLog("[VoidStorage] Installed hooks cellChg=%p onDrop=%p",
              (void*)g_OrigOnCellChangeCmd, (void*)g_OrigInvWinOnDrop);
}
