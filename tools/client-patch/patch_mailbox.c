// Mailbox (Dept 0x36, Game\Mailbox.nif) Patch
// Targets AstraClient Fiesta.exe (ImageBase 0x00400000, non-ASLR).
// 1:1 parity with 10.7.2/Fiesta.exe MailboxWin (Frame) + MailboxGiftWin (Frame01).

#include "patch_common.h"
#include <stdio.h>
#include <string.h>

#define MAIL_DEPT           0x36
#define MAIL_SLOT_ID_BASE   300 // virtual slotId 300..329 for IconSlot001..IconSlot030
#define MAIL_MAX_SLOTS      30
#define MAIL_MAX_LIST       50
#define MAIL_VISIBLE_ROWS   8

#define CMD_ID_MAIL_TOGGLE      0x1E // exact 10.7.2 Mailbox button cmdId
#define CMD_ID_MAIL_CLOSE       0x120
#define CMD_ID_MAIL_TAB1        0x121
#define CMD_ID_MAIL_TAB2        0x122
#define CMD_ID_MAIL_GIFT_TOGGLE 0x123
#define CMD_ID_MAIL_GIFT_CLOSE  0x124
#define CMD_ID_MAIL_DEL         0x125
#define CMD_ID_MAIL_DELALL      0x126
#define CMD_ID_MAIL_NEW         0x127
#define CMD_ID_MAIL_REPLY       0x128
#define CMD_ID_MAIL_FORWARD     0x129
#define CMD_ID_MAIL_SEND        0x12A
#define CMD_ID_MAIL_TAKE_CASH   0x12B
#define CMD_ID_MAIL_TAKE_ITEMS  0x12C
#define CMD_ID_MAIL_PREV_ROW    0x12D
#define CMD_ID_MAIL_NEXT_ROW    0x12E

// Exact 10.7.2 opcodes (dept 0x36 = 54)
#define OP_MAIL_READ_REQ    0xD802
#define OP_MAIL_READ_ACK    0xD803
#define OP_MAIL_SEND_REQ    0xD804
#define OP_MAIL_SEND_ACK    0xD805
#define OP_MAIL_LIST_REQ    0xD807
#define OP_MAIL_LIST_ACK    0xD808
#define OP_MAIL_TAB_REQ     0xD80C
#define OP_MAIL_CLAIM_REQ   0xD80F
#define OP_MAIL_CLAIM_ACK   0xD810
#define OP_MAIL_DELETE_REQ  0xD812
#define OP_MAIL_DELETE_ACK  0xD813
#define OP_MAIL_OPEN_REQ    0xD815
#define OP_MAIL_OPEN_ACK    0xD816
#define OP_MAIL_UNREAD_CMD  0xD81B

// CP1252 Spanish strings
#define STR_MAIL_TITLE      "Buz\xF3n de correo"
#define STR_GIFT_TITLE      "Adjuntos"
#define STR_MAIL_TAB_INBOX  "Recibidos"
#define STR_MAIL_TAB_GIFT   "Regalos"
#define STR_MAIL_NEW        "Nuevo correo"
#define STR_MAIL_REPLY      "Responder"
#define STR_MAIL_FORWARD    "Reenviar"
#define STR_MAIL_DEL        "Eliminar correo"
#define STR_MAIL_DELALL     "Eliminar le\xED" "dos"
#define STR_MAIL_SEND       "Enviar correo"
#define STR_MAIL_GIFT       "Ver adjuntos / regalos"
#define STR_MAIL_TAKE_CASH  "Recoger dinero"
#define STR_MAIL_TAKE_ITEMS "Recoger objetos"

// AstraClient function pointers (ImageBase 0x00400000)
typedef void*   (__cdecl    *fn_MB_LoadNifTex_t)(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas);
typedef void    (__thiscall *fn_MB_AddNifTex_t)(void* texObj, void* nif, const char* nodeName);
typedef uint8_t (__cdecl    *fn_MB_GetNodeRect_t)(void* nif, const char* nodeName, int* outX, int* outY, int* outW, int* outH);
typedef void*   (__cdecl    *fn_MB_GetFont_t)(int fontId);
typedef void*   (__cdecl    *fn_MB_CreateText_t)(int x, int y, int w, int h, void* font, void* parentWnd, int z1, int z2);
typedef void    (__thiscall *fn_MB_SetTooltip_t)(void* widget, const char* text);
typedef void*   (__cdecl    *fn_MB_CreateStaticImg_t)(int x, int y, void* texObj, void* parentWnd, int z1, int z2);
typedef void*   (__cdecl    *fn_MB_CreateToggleBtn_t)(int x, int y, void* texObj, void* parentWnd, int cmdId, int z1, int z2);
typedef void*   (__cdecl    *fn_MB_CreateEquipSlot_t)(int x, int y, int equipSlotId, void* parentWnd);
typedef void    (__thiscall *fn_MB_SetSlotIcon_t)(void* slotWidget, void* itemObj, int flag);
typedef void    (__thiscall *fn_MB_SlotEnable_t)(void* slotWidget, int flag);
typedef void    (__cdecl    *fn_MB_InitPaths_t)(void);
typedef char*   (__cdecl    *fn_MB_BuildPath_t)(const char* dir, const char* file);
typedef void    (__cdecl    *fn_MB_LoadNifStream_t)(const char* path, void** outNode, uint32_t loadArg);
typedef void    (__thiscall *fn_MB_DispatchPacket_t)(void* gameMgr, uint32_t dept, uint32_t cmd, uint32_t pktLen, const uint8_t* pktData);

static const fn_MB_LoadNifTex_t      mb_LoadNifTex      = (fn_MB_LoadNifTex_t)0x008babc0;
static const fn_MB_AddNifTex_t       mb_AddNifTex       = (fn_MB_AddNifTex_t)0x008bb0d0;
static const fn_MB_GetNodeRect_t     mb_GetNodeRect     = (fn_MB_GetNodeRect_t)0x008b6c60;
static const fn_MB_GetFont_t         mb_GetFont         = (fn_MB_GetFont_t)0x0041b480;
static const fn_MB_CreateText_t      mb_CreateText      = (fn_MB_CreateText_t)0x008b44a0;
static const fn_MB_SetTooltip_t      mb_SetTooltip      = (fn_MB_SetTooltip_t)0x008b2920;
static const fn_MB_CreateStaticImg_t mb_CreateStaticImg = (fn_MB_CreateStaticImg_t)0x008b3930;
static const fn_MB_CreateToggleBtn_t mb_CreateToggleBtn = (fn_MB_CreateToggleBtn_t)0x008bdb90;
static const fn_MB_CreateEquipSlot_t mb_CreateEquipSlot = (fn_MB_CreateEquipSlot_t)0x00519680;
static const fn_MB_SetSlotIcon_t     mb_SetSlotIcon     = (fn_MB_SetSlotIcon_t)0x005b4880;
static const fn_MB_SlotEnable_t      mb_SlotEnable      = (fn_MB_SlotEnable_t)0x005b1e80;
static const fn_MB_InitPaths_t       mb_InitPaths       = (fn_MB_InitPaths_t)0x0041a840;
static const fn_MB_BuildPath_t       mb_BuildPath       = (fn_MB_BuildPath_t)0x00403c80;
static const fn_MB_LoadNifStream_t   mb_LoadNifStream   = (fn_MB_LoadNifStream_t)0x008b6130;

static fn_MB_DispatchPacket_t g_OrigDispatchPacket = NULL;

typedef struct {
    uint32_t id;
    uint8_t  isRead;
    uint8_t  hasItem;
    uint16_t itemID;
    uint32_t money;
    uint32_t createdUnix;
    char     sender[17];
    char     subject[33];
} MailSummary;

// Draggable child tracking (relative to MailboxWin Frame)
#define MAX_MB_CHILDREN 160
typedef struct {
    void* widget;
    int   relX;
    int   relY;
} MBChild;

static MBChild g_MBChildren[MAX_MB_CHILDREN];
static int     g_MBChildCount = 0;

static void TrackMBWidget(void* w, int relX, int relY) {
    if (!w || g_MBChildCount >= MAX_MB_CHILDREN) return;
    g_MBChildren[g_MBChildCount].widget = w;
    g_MBChildren[g_MBChildCount].relX   = relX;
    g_MBChildren[g_MBChildCount].relY   = relY;
    g_MBChildCount++;
}

static int MBGetX(void* w) {
    if (!w) return 0;
    void** vtbl = *(void***)w;
    typedef int (__thiscall *fn_GetInt_t)(void*);
    return ((fn_GetInt_t)vtbl[0xa4 / 4])(w);
}

static int MBGetY(void* w) {
    if (!w) return 0;
    void** vtbl = *(void***)w;
    typedef int (__thiscall *fn_GetInt_t)(void*);
    return ((fn_GetInt_t)vtbl[0xa8 / 4])(w);
}

static void MBSetPos(void* w, int x, int y) {
    if (!w) return;
    void** vtbl = *(void***)w;
    typedef void (__thiscall *fn_SetInt_t)(void*, int);
    ((fn_SetInt_t)vtbl[0xac / 4])(w, x);
    ((fn_SetInt_t)vtbl[0xb0 / 4])(w, y);
}

static void MBSetText(void* lbl, const char* text) {
    if (!lbl || !text) return;
    void** tv = *(void***)lbl;
    typedef void (__thiscall *fn_SetStr_t)(void*, const char*);
    ((fn_SetStr_t)tv[0x1d8 / 4])(lbl, text);
}

static void* MBCreateLabel(void* invWin, int x, int y, int w, int h, int fontId, int centered, const char* text) {
    void* font = mb_GetFont(fontId);
    void* lbl = mb_CreateText(x, y, w, h, font, invWin, 0, 0);
    if (lbl) {
        void** tv = *(void***)lbl;
        typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
        typedef void (__thiscall *fn_SetPtr_t)(void*, const void*);
        if (centered) {
            ((fn_SetU32_t)tv[0x1e8 / 4])(lbl, 1);
        }
        ((fn_SetPtr_t)tv[0x1d4 / 4])(lbl, (const void*)0x00a5e780);
        ((fn_SetPtr_t)tv[0x1d8 / 4])(lbl, text ? text : "");
        XelionSetWidgetDrawOnly(lbl, 0);
    }
    return lbl;
}

static void MBAttachTooltip(void* btn, const char* text) {
    if (!btn || !text) return;
    void* ttMgr = *(void**)0x00a83098;
    if (ttMgr) {
        *(void**)((char*)btn + 0x110) = ttMgr;
        mb_SetTooltip(btn, text);
    }
}

static int GetTexWidthMB(void* texObj) {
    if (!texObj) return 0;
    void** arr = *(void***)((char*)texObj + 0x24);
    if (!arr || !arr[0]) return 0;
    return *(int*)((char*)arr[0] + 0x14);
}

static void ReleaseNiObjectMB(void* obj) {
    if (!obj) return;
    volatile LONG* refPtr = (volatile LONG*)((char*)obj + 4);
    if (InterlockedDecrement(refPtr) == 0) {
        void** vtbl = *(void***)obj;
        typedef void (__thiscall *fn_Dtor_t)(void*, uint32_t);
        ((fn_Dtor_t)vtbl[0])(obj, 1);
    }
}

// Main Inventory button (inactive when closed, active when open)
static void* g_MailInactiveBtn = NULL;
static void* g_MailActiveBtn   = NULL;

// Window 1: MailboxWin (Frame)
static void* g_MBBgWidgets[24] = {0};
static int   g_MBBgCount = 0;
static void* g_MBTitleText = NULL;
static void* g_MBCloseBtn = NULL;
static void* g_MBTab1ActBtn = NULL;
static void* g_MBTab1InactBtn = NULL;
static void* g_MBTab2ActBtn = NULL;
static void* g_MBTab2InactBtn = NULL;
static void* g_MBNewBtn = NULL;
static void* g_MBReplyBtn = NULL;
static void* g_MBForwardBtn = NULL;
static void* g_MBDelBtn = NULL;
static void* g_MBDelAllBtn = NULL;
static void* g_MBSendBtn = NULL;
static void* g_MBOpenGiftActBtn = NULL;
static void* g_MBOpenGiftInactBtn = NULL;
static void* g_MBPrevRowBtn = NULL;
static void* g_MBNextRowBtn = NULL;
static void* g_MBRowLabels[MAIL_VISIBLE_ROWS] = {0};
static void* g_MBTab1Label = NULL;
static void* g_MBTab2Label = NULL;
static void* g_MBColLabels[4] = {0}; // Remitente, Asunto, Recibido, Mensaje
static void* g_MBSendBtnLabel = NULL;
static void* g_MBSenderLabel = NULL;
static void* g_MBSenderVal = NULL;
static void* g_MBSubjectLabel = NULL;
static void* g_MBSubjectVal = NULL;
static void* g_MBBodyVal = NULL;

// Window 2: MailboxGiftWin (Frame01)
static void* g_GiftBgWidgets[16] = {0};
static int   g_GiftBgCount = 0;
static void* g_GiftTitleText = NULL;
static void* g_GiftCloseBtn = NULL;
static void* g_GiftTakeCashBtn = NULL;
static void* g_GiftTakeItemsBtn = NULL;
static void* g_GiftTakeCashLabel = NULL;
static void* g_GiftTakeItemsLabel = NULL;
static void* g_GiftGemText = NULL;
static void* g_GiftGoldText = NULL;
static void* g_GiftSilverText = NULL;
static void* g_GiftCopperText = NULL;
static void* g_GiftSlotBgImgs[MAIL_MAX_SLOTS]  = {0};
static void* g_GiftSlotWidgets[MAIL_MAX_SLOTS] = {0};

// State
static int         g_MailOpen = 0;
static int         g_GiftOpen = 0;
static int         g_MailTab = 0;
static uint32_t    g_UnreadCount = 0;
static MailSummary g_MailList[MAIL_MAX_LIST];
static int         g_MailCount = 0;
static int         g_SelectedMailIdx = -1;
static char        g_CurSender[24] = {0};
static char        g_CurSubject[40] = {0};
static char        g_CurBody[520] = {0};
static uint32_t    g_CurMoney = 0;

// Drag state
static int g_MBPanelW = 480;
static int g_MBOffX = -486;
static int g_MBOffY = 0;
static int g_MBDragging = 0;
static int g_MBPrevLBtn = 0;
static int g_MBDragStartMX = 0;
static int g_MBDragStartMY = 0;
static int g_MBDragStartOX = 0;
static int g_MBDragStartOY = 0;

static void RepositionMailboxPanels(int offX, int offY) {
    g_MBOffX = offX;
    g_MBOffY = offY;
    for (int i = 0; i < g_MBChildCount; i++) {
        MBSetPos(g_MBChildren[i].widget, offX + g_MBChildren[i].relX, offY + g_MBChildren[i].relY);
    }
}

static void UpdateMailboxPanelDrag(void) {
    int lbtnDown = (GetAsyncKeyState(VK_LBUTTON) & 0x8000) ? 1 : 0;
    if (!g_MailOpen) {
        g_MBDragging = 0;
        g_MBPrevLBtn = lbtnDown;
        return;
    }
    void* invWin = XelionGetInvWin();
    HWND hWnd = GetActiveWindow();
    if (!invWin || !hWnd) {
        g_MBDragging = 0;
        g_MBPrevLBtn = lbtnDown;
        return;
    }
    POINT pt;
    if (!GetCursorPos(&pt) || !ScreenToClient(hWnd, &pt)) {
        g_MBPrevLBtn = lbtnDown;
        return;
    }

    if (lbtnDown && !g_MBPrevLBtn) {
        if (*(void**)0x00b59830 == NULL) {
            int invX = MBGetX(invWin);
            int invY = MBGetY(invWin);
            int px = invX + g_MBOffX;
            int py = invY + g_MBOffY;
            if (pt.x >= px && pt.x <= px + g_MBPanelW - 36 && pt.y >= py && pt.y <= py + 32) {
                g_MBDragging = 1;
                g_MBDragStartMX = pt.x;
                g_MBDragStartMY = pt.y;
                g_MBDragStartOX = g_MBOffX;
                g_MBDragStartOY = g_MBOffY;
            }
        }
    } else if (lbtnDown && g_MBDragging) {
        int nx = g_MBDragStartOX + (pt.x - g_MBDragStartMX);
        int ny = g_MBDragStartOY + (pt.y - g_MBDragStartMY);
        if (nx != g_MBOffX || ny != g_MBOffY) {
            RepositionMailboxPanels(nx, ny);
        }
    } else if (!lbtnDown) {
        g_MBDragging = 0;
    }
    g_MBPrevLBtn = lbtnDown;
}

static void RefreshMailboxTextUI(void) {
    for (int i = 0; i < MAIL_VISIBLE_ROWS; i++) {
        if (!g_MBRowLabels[i]) continue;
        if (i < g_MailCount) {
            char line[96];
            const char* mark = (i == g_SelectedMailIdx) ? "> " : "  ";
            const char* tag  = g_MailList[i].isRead ? "" : "[Nuevo] ";
            snprintf(line, sizeof(line), "%s%s%s - %s", mark, tag, g_MailList[i].sender, g_MailList[i].subject);
            MBSetText(g_MBRowLabels[i], line);
        } else if (i == 0 && g_MailCount == 0) {
            MBSetText(g_MBRowLabels[i], "  (Sin correos)");
        } else {
            MBSetText(g_MBRowLabels[i], "");
        }
    }

    if (g_SelectedMailIdx >= 0 && g_SelectedMailIdx < g_MailCount) {
        MBSetText(g_MBSenderVal, g_CurSender[0] ? g_CurSender : g_MailList[g_SelectedMailIdx].sender);
        MBSetText(g_MBSubjectVal, g_CurSubject[0] ? g_CurSubject : g_MailList[g_SelectedMailIdx].subject);
        MBSetText(g_MBBodyVal, g_CurBody);
    } else {
        MBSetText(g_MBSenderVal, "");
        MBSetText(g_MBSubjectVal, "");
        MBSetText(g_MBBodyVal, "");
    }

    // Currency breakdown (1 Gem = 1000g, 1g = 1000s, 1s = 1000c)
    uint32_t m = g_CurMoney;
    uint32_t c = m % 1000; m /= 1000;
    uint32_t s = m % 1000; m /= 1000;
    uint32_t g = m % 1000; m /= 1000;
    uint32_t gem = m;
    char num[16];
    snprintf(num, sizeof(num), "%u", gem); MBSetText(g_GiftGemText, num);
    snprintf(num, sizeof(num), "%u", g);   MBSetText(g_GiftGoldText, num);
    snprintf(num, sizeof(num), "%u", s);   MBSetText(g_GiftSilverText, num);
    snprintf(num, sizeof(num), "%u", c);   MBSetText(g_GiftCopperText, num);
}

static void ApplyMailboxVisibility(void) {
    int show = g_MailOpen ? 1 : 0;
    int showGift = (show && g_GiftOpen) ? 1 : 0;

    // Main Inventory button state
    XelionSetWidgetVisible(g_MailInactiveBtn, !show);
    XelionSetWidgetVisible(g_MailActiveBtn,   show);

    // Window 1: MailboxWin
    for (int i = 0; i < g_MBBgCount; i++) {
        XelionSetWidgetVisible(g_MBBgWidgets[i], show);
    }
    XelionSetWidgetDrawOnly(g_MBTitleText, show);
    XelionSetWidgetVisible(g_MBCloseBtn, show);
    XelionSetWidgetVisible(g_MBTab1ActBtn,   show && (g_MailTab == 0));
    XelionSetWidgetVisible(g_MBTab1InactBtn, show && (g_MailTab != 0));
    XelionSetWidgetVisible(g_MBTab2ActBtn,   show && (g_MailTab == 1));
    XelionSetWidgetVisible(g_MBTab2InactBtn, show && (g_MailTab != 1));
    XelionSetWidgetVisible(g_MBNewBtn, show);
    XelionSetWidgetVisible(g_MBReplyBtn, show);
    XelionSetWidgetVisible(g_MBForwardBtn, show);
    XelionSetWidgetVisible(g_MBDelBtn, show);
    XelionSetWidgetVisible(g_MBDelAllBtn, show);
    XelionSetWidgetVisible(g_MBSendBtn, show);
    XelionSetWidgetVisible(g_MBOpenGiftActBtn,   show && g_GiftOpen);
    XelionSetWidgetVisible(g_MBOpenGiftInactBtn, show && !g_GiftOpen);
    XelionSetWidgetVisible(g_MBPrevRowBtn, show);
    XelionSetWidgetVisible(g_MBNextRowBtn, show);

    for (int i = 0; i < MAIL_VISIBLE_ROWS; i++) {
        XelionSetWidgetDrawOnly(g_MBRowLabels[i], show);
    }
    XelionSetWidgetDrawOnly(g_MBTab1Label, show);
    XelionSetWidgetDrawOnly(g_MBTab2Label, show);
    for (int i = 0; i < 4; i++) {
        XelionSetWidgetDrawOnly(g_MBColLabels[i], show);
    }
    XelionSetWidgetDrawOnly(g_MBSendBtnLabel, show);
    XelionSetWidgetDrawOnly(g_MBSenderLabel, show);
    XelionSetWidgetDrawOnly(g_MBSenderVal, show);
    XelionSetWidgetDrawOnly(g_MBSubjectLabel, show);
    XelionSetWidgetDrawOnly(g_MBSubjectVal, show);
    XelionSetWidgetDrawOnly(g_MBBodyVal, show);

    // Window 2: MailboxGiftWin (Frame01)
    for (int i = 0; i < g_GiftBgCount; i++) {
        XelionSetWidgetVisible(g_GiftBgWidgets[i], showGift);
    }
    XelionSetWidgetDrawOnly(g_GiftTitleText, showGift);
    XelionSetWidgetVisible(g_GiftCloseBtn, showGift);
    XelionSetWidgetVisible(g_GiftTakeCashBtn, showGift);
    XelionSetWidgetVisible(g_GiftTakeItemsBtn, showGift);
    XelionSetWidgetDrawOnly(g_GiftTakeCashLabel, showGift);
    XelionSetWidgetDrawOnly(g_GiftTakeItemsLabel, showGift);
    XelionSetWidgetDrawOnly(g_GiftGemText, showGift);
    XelionSetWidgetDrawOnly(g_GiftGoldText, showGift);
    XelionSetWidgetDrawOnly(g_GiftSilverText, showGift);
    XelionSetWidgetDrawOnly(g_GiftCopperText, showGift);

    for (int i = 0; i < MAIL_MAX_SLOTS; i++) {
        if (g_GiftSlotBgImgs[i]) {
            XelionSetWidgetDrawOnly(g_GiftSlotBgImgs[i], showGift);
        }
        if (g_GiftSlotWidgets[i]) {
            XelionSetEquipSlotVisible(g_GiftSlotWidgets[i], showGift);
        }
    }
}

static void RequestReadSelectedMail(void* gameMgr) {
    if (g_SelectedMailIdx < 0 || g_SelectedMailIdx >= g_MailCount) return;
    uint8_t buf[8] = {0};
    uint32_t id = g_MailList[g_SelectedMailIdx].id;
    memcpy(buf, &id, 4);
    XelionSendZonePacket(gameMgr, OP_MAIL_READ_REQ, buf, 8);
}

void PatchMailbox_OnInvCreate(void* invWin, void* chrInvNif, int frameBaseX, int frameBaseY) {
    g_MailInactiveBtn = NULL;
    g_MailActiveBtn   = NULL;
    g_MBBgCount = 0;
    g_GiftBgCount = 0;
    g_MBChildCount = 0;
    memset(g_MBBgWidgets, 0, sizeof(g_MBBgWidgets));
    memset(g_GiftBgWidgets, 0, sizeof(g_GiftBgWidgets));
    memset(g_MBRowLabels, 0, sizeof(g_MBRowLabels));
    memset(g_MBColLabels, 0, sizeof(g_MBColLabels));
    memset(g_GiftSlotBgImgs, 0, sizeof(g_GiftSlotBgImgs));
    memset(g_GiftSlotWidgets, 0, sizeof(g_GiftSlotWidgets));
    g_MBTitleText = g_MBCloseBtn = NULL;
    g_MBTab1ActBtn = g_MBTab1InactBtn = g_MBTab2ActBtn = g_MBTab2InactBtn = NULL;
    g_MBTab1Label = g_MBTab2Label = g_MBSendBtnLabel = NULL;
    g_MBNewBtn = g_MBReplyBtn = g_MBForwardBtn = g_MBDelBtn = g_MBDelAllBtn = g_MBSendBtn = NULL;
    g_MBOpenGiftActBtn = g_MBOpenGiftInactBtn = g_MBPrevRowBtn = g_MBNextRowBtn = NULL;
    g_MBSenderLabel = g_MBSenderVal = g_MBSubjectLabel = g_MBSubjectVal = g_MBBodyVal = NULL;
    g_GiftTitleText = g_GiftCloseBtn = g_GiftTakeCashBtn = g_GiftTakeItemsBtn = NULL;
    g_GiftTakeCashLabel = g_GiftTakeItemsLabel = NULL;
    g_GiftGemText = g_GiftGoldText = g_GiftSilverText = g_GiftCopperText = NULL;
    g_MailOpen = 0;
    g_GiftOpen = 0;
    g_MBDragging = 0;

    if (!invWin || !chrInvNif) return;

    // 1. Main Inventory Mailbox button (gray MailboxDisable when closed, lit MailboxNor when open)
    int mx = 0, my = 0;
    void* mbInactTex = mb_LoadNifTex(chrInvNif, "MailboxDisable", &mx, &my, NULL);
    if (mbInactTex) {
        mb_AddNifTex(mbInactTex, chrInvNif, "MailboxOver");
        mb_AddNifTex(mbInactTex, chrInvNif, "MailboxClick");
        g_MailInactiveBtn = mb_CreateToggleBtn(mx - frameBaseX, my - frameBaseY, mbInactTex, invWin, CMD_ID_MAIL_TOGGLE, 0, 0);
        MBAttachTooltip(g_MailInactiveBtn, STR_MAIL_TITLE);
    }
    int ax = 0, ay = 0;
    void* mbActTex = mb_LoadNifTex(chrInvNif, "MailboxNor", &ax, &ay, NULL);
    if (mbActTex) {
        mb_AddNifTex(mbActTex, chrInvNif, "MailboxOver");
        mb_AddNifTex(mbActTex, chrInvNif, "MailboxClick");
        int rx = (mx != 0 || my != 0) ? (mx - frameBaseX) : (ax - frameBaseX);
        int ry = (mx != 0 || my != 0) ? (my - frameBaseY) : (ay - frameBaseY);
        g_MailActiveBtn = mb_CreateToggleBtn(rx, ry, mbActTex, invWin, CMD_ID_MAIL_TOGGLE, 0, 0);
        MBAttachTooltip(g_MailActiveBtn, STR_MAIL_TITLE);
    }

    // 2. Load Game\Mailbox.nif
    if (!*(uint8_t*)0x00a7e71c) {
        mb_InitPaths();
    }
    const char* mbPath = mb_BuildPath((const char*)0x00a7e510, "Game\\Mailbox.nif");
    void* mbNif = NULL;
    mb_LoadNifStream(mbPath, &mbNif, *(uint32_t*)0x00b597b0);
    if (!mbNif) {
        XelionLog("[Mailbox] Warning: failed to load %s", mbPath ? mbPath : "(null)");
        return;
    }

    // =========================================================================
    // WINDOW 1: MailboxWin (exact 10.7.2 @ 0x4f06e8..0x4f1bc3)
    // =========================================================================
    int fx = 0, fy = 0;
    void* frameTex = mb_LoadNifTex(mbNif, "Frame", &fx, &fy, NULL);
    g_MBPanelW = frameTex ? GetTexWidthMB(frameTex) : 480;
    if (g_MBPanelW <= 0) g_MBPanelW = 480;
    g_MBOffX = -g_MBPanelW - 6;
    g_MBOffY = 0;

    if (frameTex && g_MBBgCount < 24) {
        void* w = mb_CreateStaticImg(g_MBOffX, g_MBOffY, frameTex, invWin, 0, 0);
        g_MBBgWidgets[g_MBBgCount++] = w;
        TrackMBWidget(w, 0, 0);
    }

    // Capture rects BEFORE mb_LoadNifTex zeroes node coordinates!
    int mlx = 0, mly = 0, mlw = 200, mlh = 160;
    int hasMailListRect = mb_GetNodeRect(mbNif, "MailList", &mlx, &mly, &mlw, &mlh);

    int colX[4] = {0}, colY[4] = {0}, colW[4] = {0}, colH[4] = {0}, colOk[4] = {0};
    const char* colNodes[4] = { "Title01Nor", "Title02Nor", "Title03Nor", "Title04Nor" };
    const char* colNames[4] = { "Remitente", "Asunto", "Recibido", "Mensaje" };
    for (int i = 0; i < 4; i++) {
        colOk[i] = mb_GetNodeRect(mbNif, colNodes[i], &colX[i], &colY[i], &colW[i], &colH[i]);
    }

    int sendRectX = 0, sendRectY = 0, sendRectW = 0, sendRectH = 0;
    int hasSendRect = mb_GetNodeRect(mbNif, "SendBtnNor", &sendRectX, &sendRectY, &sendRectW, &sendRectH);

    const char* win1Bgs[] = {
        "Theme", "Panel01", "IconSlotA",
        "Title00Nor", "Title01Nor", "Title02Nor", "Title03Nor", "Title04Nor",
        "MailList", "MailContentContainer", "SlideBar"
    };
    for (int i = 0; i < (int)(sizeof(win1Bgs) / sizeof(win1Bgs[0])); i++) {
        int nx = 0, ny = 0;
        void* tex = mb_LoadNifTex(mbNif, win1Bgs[i], &nx, &ny, NULL);
        if (tex && g_MBBgCount < 24) {
            int relX = nx - fx;
            int relY = ny - fy;
            void* w = mb_CreateStaticImg(g_MBOffX + relX, g_MBOffY + relY, tex, invWin, 0, 0);
            g_MBBgWidgets[g_MBBgCount++] = w;
            TrackMBWidget(w, relX, relY);
        }
    }

    // Column header labels on top of Title01Nor..Title04Nor
    for (int i = 0; i < 4; i++) {
        if (colOk[i]) {
            int relX = colX[i] - fx;
            int relY = (colY[i] - fy) + 2;
            g_MBColLabels[i] = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY, colW[i], colH[i], 2, 1, colNames[i]);
            TrackMBWidget(g_MBColLabels[i], relX, relY);
        }
    }

    // Centered WinTitle ("Buzón de correo")
    int tx = 0, ty = 0, tw = 0, th = 0;
    if (mb_GetNodeRect(mbNif, "WinTitle", &tx, &ty, &tw, &th)) {
        int relX = tx - fx;
        int relY = (ty - fy) + 2;
        g_MBTitleText = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY, tw, th, 7, 1, STR_MAIL_TITLE);
        TrackMBWidget(g_MBTitleText, relX, relY);
    }

    // Close button
    int clx = 0, cly = 0;
    void* clsTex = mb_LoadNifTex(mbNif, "ClsNor", &clx, &cly, NULL);
    if (clsTex) {
        mb_AddNifTex(clsTex, mbNif, "ClsOver");
        mb_AddNifTex(clsTex, mbNif, "ClsClick");
        int relX = clx - fx, relY = cly - fy;
        g_MBCloseBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, clsTex, invWin, CMD_ID_MAIL_CLOSE, 0, 0);
        TrackMBWidget(g_MBCloseBtn, relX, relY);
    }

    // Tab01 (Inbox) & Tab02 (Gift) — mutually exclusive active/inactive
    int t1x = 0, t1y = 0, t1w = 0, t1h = 0;
    if (mb_GetNodeRect(mbNif, "Tab01_Off", &t1x, &t1y, &t1w, &t1h)) {
        int relX = t1x - fx, relY = t1y - fy, dx = 0, dy = 0;
        void* act = mb_LoadNifTex(mbNif, "Tab01_On", &dx, &dy, NULL);
        if (act) {
            mb_AddNifTex(act, mbNif, "Tab01_On");
            mb_AddNifTex(act, mbNif, "Tab01_On");
            g_MBTab1ActBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, act, invWin, CMD_ID_MAIL_TAB1, 0, 0);
            MBAttachTooltip(g_MBTab1ActBtn, STR_MAIL_TAB_INBOX);
            TrackMBWidget(g_MBTab1ActBtn, relX, relY);
        }
        void* inact = mb_LoadNifTex(mbNif, "Tab01_Off", &dx, &dy, NULL);
        if (inact) {
            mb_AddNifTex(inact, mbNif, "Tab01_On");
            mb_AddNifTex(inact, mbNif, "Tab01_On");
            g_MBTab1InactBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, inact, invWin, CMD_ID_MAIL_TAB1, 0, 0);
            MBAttachTooltip(g_MBTab1InactBtn, STR_MAIL_TAB_INBOX);
            TrackMBWidget(g_MBTab1InactBtn, relX, relY);
        }
        g_MBTab1Label = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY + 3, t1w, t1h, 2, 1, STR_MAIL_TAB_INBOX);
        TrackMBWidget(g_MBTab1Label, relX, relY + 3);
    }
    int t2x = 0, t2y = 0, t2w = 0, t2h = 0;
    if (mb_GetNodeRect(mbNif, "Tab02_Off", &t2x, &t2y, &t2w, &t2h)) {
        int relX = t2x - fx, relY = t2y - fy, dx = 0, dy = 0;
        void* act = mb_LoadNifTex(mbNif, "Tab02_On", &dx, &dy, NULL);
        if (act) {
            mb_AddNifTex(act, mbNif, "Tab02_On");
            mb_AddNifTex(act, mbNif, "Tab02_On");
            g_MBTab2ActBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, act, invWin, CMD_ID_MAIL_TAB2, 0, 0);
            MBAttachTooltip(g_MBTab2ActBtn, STR_MAIL_TAB_GIFT);
            TrackMBWidget(g_MBTab2ActBtn, relX, relY);
        }
        void* inact = mb_LoadNifTex(mbNif, "Tab02_Off", &dx, &dy, NULL);
        if (inact) {
            mb_AddNifTex(inact, mbNif, "Tab02_On");
            mb_AddNifTex(inact, mbNif, "Tab02_On");
            g_MBTab2InactBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, inact, invWin, CMD_ID_MAIL_TAB2, 0, 0);
            MBAttachTooltip(g_MBTab2InactBtn, STR_MAIL_TAB_GIFT);
            TrackMBWidget(g_MBTab2InactBtn, relX, relY);
        }
        g_MBTab2Label = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY + 3, t2w, t2h, 2, 1, STR_MAIL_TAB_GIFT);
        TrackMBWidget(g_MBTab2Label, relX, relY + 3);
    }

    // SlideBar Up/Down buttons to cycle selected mail row
    {
        int ux = 0, uy = 0;
        void* uTex = mb_LoadNifTex(mbNif, "SlideBar_UpBtnNor", &ux, &uy, NULL);
        if (uTex) {
            mb_AddNifTex(uTex, mbNif, "SlideBar_UpBtnOver");
            mb_AddNifTex(uTex, mbNif, "SlideBar_UpBtnClick");
            int relX = ux - fx, relY = uy - fy;
            g_MBPrevRowBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, uTex, invWin, CMD_ID_MAIL_PREV_ROW, 0, 0);
            TrackMBWidget(g_MBPrevRowBtn, relX, relY);
        }
        int dx = 0, dy = 0;
        void* dTex = mb_LoadNifTex(mbNif, "SlideBar_DnBtnNor", &dx, &dy, NULL);
        if (dTex) {
            mb_AddNifTex(dTex, mbNif, "SlideBar_DnBtnOver");
            mb_AddNifTex(dTex, mbNif, "SlideBar_DnBtnClick");
            int relX = dx - fx, relY = dy - fy;
            g_MBNextRowBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, dTex, invWin, CMD_ID_MAIL_NEXT_ROW, 0, 0);
            TrackMBWidget(g_MBNextRowBtn, relX, relY);
        }
    }

    // Mail list row labels inside MailList rect (captured BEFORE mb_LoadNifTex!)
    if (hasMailListRect) {
        int baseRelX = (mlx - fx) + 6;
        int baseRelY = (mly - fy) + 6;
        int rowH = (mlh > 20) ? ((mlh - 12) / MAIL_VISIBLE_ROWS) : 18;
        if (rowH < 14) rowH = 14;
        for (int i = 0; i < MAIL_VISIBLE_ROWS; i++) {
            int relY = baseRelY + i * rowH;
            g_MBRowLabels[i] = MBCreateLabel(invWin, g_MBOffX + baseRelX, g_MBOffY + relY, mlw - 12, rowH, 2, 0, "");
            TrackMBWidget(g_MBRowLabels[i], baseRelX, relY);
        }
    }

    // Reader pane labels (SenderName, SenderNameValue, Subject, SubjectValue, MailContentInput)
    {
        int x = 0, y = 0, w = 0, h = 0;
        if (mb_GetNodeRect(mbNif, "SenderName", &x, &y, &w, &h)) {
            g_MBSenderLabel = MBCreateLabel(invWin, g_MBOffX + (x - fx), g_MBOffY + (y - fy), w, h, 2, 0, "De:");
            TrackMBWidget(g_MBSenderLabel, x - fx, y - fy);
        }
        if (mb_GetNodeRect(mbNif, "SenderNameValue", &x, &y, &w, &h)) {
            g_MBSenderVal = MBCreateLabel(invWin, g_MBOffX + (x - fx), g_MBOffY + (y - fy), w, h, 2, 0, "");
            TrackMBWidget(g_MBSenderVal, x - fx, y - fy);
        }
        if (mb_GetNodeRect(mbNif, "Subject", &x, &y, &w, &h)) {
            g_MBSubjectLabel = MBCreateLabel(invWin, g_MBOffX + (x - fx), g_MBOffY + (y - fy), w, h, 2, 0, "Asunto:");
            TrackMBWidget(g_MBSubjectLabel, x - fx, y - fy);
        }
        if (mb_GetNodeRect(mbNif, "SubjectValue", &x, &y, &w, &h)) {
            g_MBSubjectVal = MBCreateLabel(invWin, g_MBOffX + (x - fx), g_MBOffY + (y - fy), w, h, 2, 0, "");
            TrackMBWidget(g_MBSubjectVal, x - fx, y - fy);
        }
        if (mb_GetNodeRect(mbNif, "MailContentInput", &x, &y, &w, &h)) {
            g_MBBodyVal = MBCreateLabel(invWin, g_MBOffX + (x - fx) + 4, g_MBOffY + (y - fy) + 4, w - 8, h - 8, 2, 0, "");
            TrackMBWidget(g_MBBodyVal, (x - fx) + 4, (y - fy) + 4);
        }
    }

    // Bottom action buttons
    {
        int bx = 0, by = 0;
        void* tex = mb_LoadNifTex(mbNif, "NewMailBtnNor", &bx, &by, NULL);
        if (tex) {
            mb_AddNifTex(tex, mbNif, "NewMailBtnOver");
            mb_AddNifTex(tex, mbNif, "NewMailBtnClick");
            g_MBNewBtn = mb_CreateToggleBtn(g_MBOffX + (bx - fx), g_MBOffY + (by - fy), tex, invWin, CMD_ID_MAIL_NEW, 0, 0);
            MBAttachTooltip(g_MBNewBtn, STR_MAIL_NEW);
            TrackMBWidget(g_MBNewBtn, bx - fx, by - fy);
        }
        tex = mb_LoadNifTex(mbNif, "ReplyBtnNorm", &bx, &by, NULL);
        if (tex) {
            mb_AddNifTex(tex, mbNif, "ReplyBtnOver");
            mb_AddNifTex(tex, mbNif, "ReplyBtnClick");
            g_MBReplyBtn = mb_CreateToggleBtn(g_MBOffX + (bx - fx), g_MBOffY + (by - fy), tex, invWin, CMD_ID_MAIL_REPLY, 0, 0);
            MBAttachTooltip(g_MBReplyBtn, STR_MAIL_REPLY);
            TrackMBWidget(g_MBReplyBtn, bx - fx, by - fy);
        }
        tex = mb_LoadNifTex(mbNif, "ForwardMailBtnNor", &bx, &by, NULL);
        if (tex) {
            mb_AddNifTex(tex, mbNif, "ForwardMailBtnOver");
            mb_AddNifTex(tex, mbNif, "ForwardMailBtnClick");
            g_MBForwardBtn = mb_CreateToggleBtn(g_MBOffX + (bx - fx), g_MBOffY + (by - fy), tex, invWin, CMD_ID_MAIL_FORWARD, 0, 0);
            MBAttachTooltip(g_MBForwardBtn, STR_MAIL_FORWARD);
            TrackMBWidget(g_MBForwardBtn, bx - fx, by - fy);
        }
        tex = mb_LoadNifTex(mbNif, "DeleteMailBtnNor", &bx, &by, NULL);
        if (tex) {
            mb_AddNifTex(tex, mbNif, "DeleteMailBtnOver");
            mb_AddNifTex(tex, mbNif, "DeleteMailBtnClick");
            g_MBDelBtn = mb_CreateToggleBtn(g_MBOffX + (bx - fx), g_MBOffY + (by - fy), tex, invWin, CMD_ID_MAIL_DEL, 0, 0);
            MBAttachTooltip(g_MBDelBtn, STR_MAIL_DEL);
            TrackMBWidget(g_MBDelBtn, bx - fx, by - fy);
        }
        tex = mb_LoadNifTex(mbNif, "DeleteAllBtnNor", &bx, &by, NULL);
        if (tex) {
            mb_AddNifTex(tex, mbNif, "DeleteAllBtnOver");
            mb_AddNifTex(tex, mbNif, "DeleteAllBtnClick");
            g_MBDelAllBtn = mb_CreateToggleBtn(g_MBOffX + (bx - fx), g_MBOffY + (by - fy), tex, invWin, CMD_ID_MAIL_DELALL, 0, 0);
            MBAttachTooltip(g_MBDelAllBtn, STR_MAIL_DELALL);
            TrackMBWidget(g_MBDelAllBtn, bx - fx, by - fy);
        }
        tex = mb_LoadNifTex(mbNif, "SendBtnNor", &bx, &by, NULL);
        if (tex) {
            mb_AddNifTex(tex, mbNif, "SendBtnOver");
            mb_AddNifTex(tex, mbNif, "SendBtnClick");
            g_MBSendBtn = mb_CreateToggleBtn(g_MBOffX + (bx - fx), g_MBOffY + (by - fy), tex, invWin, CMD_ID_MAIL_SEND, 0, 0);
            MBAttachTooltip(g_MBSendBtn, STR_MAIL_SEND);
            TrackMBWidget(g_MBSendBtn, bx - fx, by - fy);
            if (hasSendRect) {
                int relX = sendRectX - fx, relY = (sendRectY - fy) + 3;
                g_MBSendBtnLabel = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY, sendRectW, sendRectH, 2, 1, "Enviar");
                TrackMBWidget(g_MBSendBtnLabel, relX, relY);
            }
        }
        int gx = 0, gy = 0, gw = 0, gh = 0;
        if (mb_GetNodeRect(mbNif, "OpenGiftOff", &gx, &gy, &gw, &gh)) {
            int relX = gx - fx, relY = gy - fy, dx = 0, dy = 0;
            void* inact = mb_LoadNifTex(mbNif, "OpenGiftOff", &dx, &dy, NULL);
            if (inact) {
                mb_AddNifTex(inact, mbNif, "OpenGiftOver");
                mb_AddNifTex(inact, mbNif, "OpenGiftClick");
                g_MBOpenGiftInactBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, inact, invWin, CMD_ID_MAIL_GIFT_TOGGLE, 0, 0);
                MBAttachTooltip(g_MBOpenGiftInactBtn, STR_MAIL_GIFT);
                TrackMBWidget(g_MBOpenGiftInactBtn, relX, relY);
            }
            void* act = mb_LoadNifTex(mbNif, "OpenGiftOn", &dx, &dy, NULL);
            if (act) {
                mb_AddNifTex(act, mbNif, "OpenGiftOver");
                mb_AddNifTex(act, mbNif, "OpenGiftClick");
                g_MBOpenGiftActBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, act, invWin, CMD_ID_MAIL_GIFT_TOGGLE, 0, 0);
                MBAttachTooltip(g_MBOpenGiftActBtn, STR_MAIL_GIFT);
                TrackMBWidget(g_MBOpenGiftActBtn, relX, relY);
            }
        }
    }

    // =========================================================================
    // WINDOW 2: MailboxGiftWin (exact 10.7.2 @ 0x4ec91b..0x4ed0bc, Frame01)
    // Positioned to the left of MailboxWin
    // =========================================================================
    int f1x = 0, f1y = 0;
    void* frame01Tex = mb_LoadNifTex(mbNif, "Frame01", &f1x, &f1y, NULL);
    int giftW = frame01Tex ? GetTexWidthMB(frame01Tex) : 260;
    if (giftW <= 0) giftW = 260;
    int giftRelOffX = -giftW - 4;
    int giftRelOffY = 0;

    if (frame01Tex && g_GiftBgCount < 16) {
        void* w = mb_CreateStaticImg(g_MBOffX + giftRelOffX, g_MBOffY + giftRelOffY, frame01Tex, invWin, 0, 0);
        g_GiftBgWidgets[g_GiftBgCount++] = w;
        TrackMBWidget(w, giftRelOffX, giftRelOffY);
    }

    const char* win2Bgs[] = {
        "Theme01", "Panel03", "Panel02", "IconSlotB",
        "GemBtn", "GoldBtn", "SilverBtn", "CopperBtn"
    };
    for (int i = 0; i < (int)(sizeof(win2Bgs) / sizeof(win2Bgs[0])); i++) {
        int nx = 0, ny = 0;
        void* tex = mb_LoadNifTex(mbNif, win2Bgs[i], &nx, &ny, NULL);
        if (tex && g_GiftBgCount < 16) {
            int relX = giftRelOffX + (nx - f1x);
            int relY = giftRelOffY + (ny - f1y);
            void* w = mb_CreateStaticImg(g_MBOffX + relX, g_MBOffY + relY, tex, invWin, 0, 0);
            g_GiftBgWidgets[g_GiftBgCount++] = w;
            TrackMBWidget(w, relX, relY);
        }
    }

    // Gift window title ("Adjuntos")
    if (mb_GetNodeRect(mbNif, "WinTitle01", &tx, &ty, &tw, &th)) {
        int relX = giftRelOffX + (tx - f1x);
        int relY = giftRelOffY + (ty - f1y) + 2;
        g_GiftTitleText = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY, tw, th, 7, 1, STR_GIFT_TITLE);
        TrackMBWidget(g_GiftTitleText, relX, relY);
    }

    // Gift close, TakeCash, TakeItems buttons
    {
        int bx = 0, by = 0;
        void* tex = mb_LoadNifTex(mbNif, "ClsNor01", &bx, &by, NULL);
        if (tex) {
            mb_AddNifTex(tex, mbNif, "ClsOver01");
            mb_AddNifTex(tex, mbNif, "ClsClick01");
            int relX = giftRelOffX + (bx - f1x), relY = giftRelOffY + (by - f1y);
            g_GiftCloseBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, tex, invWin, CMD_ID_MAIL_GIFT_CLOSE, 0, 0);
            TrackMBWidget(g_GiftCloseBtn, relX, relY);
        }
        int tcX = 0, tcY = 0, tcW = 0, tcH = 0;
        int hasTc = mb_GetNodeRect(mbNif, "TakeCashNor", &tcX, &tcY, &tcW, &tcH);
        tex = mb_LoadNifTex(mbNif, "TakeCashNor", &bx, &by, NULL);
        if (tex) {
            mb_AddNifTex(tex, mbNif, "TakeCashOver");
            mb_AddNifTex(tex, mbNif, "TakeCashClick");
            int relX = giftRelOffX + (bx - f1x), relY = giftRelOffY + (by - f1y);
            g_GiftTakeCashBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, tex, invWin, CMD_ID_MAIL_TAKE_CASH, 0, 0);
            MBAttachTooltip(g_GiftTakeCashBtn, STR_MAIL_TAKE_CASH);
            TrackMBWidget(g_GiftTakeCashBtn, relX, relY);
            if (hasTc) {
                g_GiftTakeCashLabel = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY + 3, tcW, tcH, 2, 1, "Dinero");
                TrackMBWidget(g_GiftTakeCashLabel, relX, relY + 3);
            }
        }
        int tiX = 0, tiY = 0, tiW = 0, tiH = 0;
        int hasTi = mb_GetNodeRect(mbNif, "TakeItemsNor", &tiX, &tiY, &tiW, &tiH);
        tex = mb_LoadNifTex(mbNif, "TakeItemsNor", &bx, &by, NULL);
        if (tex) {
            mb_AddNifTex(tex, mbNif, "TakeItemsOver");
            mb_AddNifTex(tex, mbNif, "TakeItemsClick");
            int relX = giftRelOffX + (bx - f1x), relY = giftRelOffY + (by - f1y);
            g_GiftTakeItemsBtn = mb_CreateToggleBtn(g_MBOffX + relX, g_MBOffY + relY, tex, invWin, CMD_ID_MAIL_TAKE_ITEMS, 0, 0);
            MBAttachTooltip(g_GiftTakeItemsBtn, STR_MAIL_TAKE_ITEMS);
            TrackMBWidget(g_GiftTakeItemsBtn, relX, relY);
            if (hasTi) {
                g_GiftTakeItemsLabel = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY + 3, tiW, tiH, 2, 1, "Objetos");
                TrackMBWidget(g_GiftTakeItemsLabel, relX, relY + 3);
            }
        }
    }

    // Currency value labels (GemInput, GoldInput, SilverInput, CopperInput)
    {
        int x = 0, y = 0, w = 0, h = 0;
        if (mb_GetNodeRect(mbNif, "GemInput", &x, &y, &w, &h)) {
            int relX = giftRelOffX + (x - f1x), relY = giftRelOffY + (y - f1y);
            g_GiftGemText = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY, w, h, 2, 1, "0");
            TrackMBWidget(g_GiftGemText, relX, relY);
        }
        if (mb_GetNodeRect(mbNif, "GoldInput", &x, &y, &w, &h)) {
            int relX = giftRelOffX + (x - f1x), relY = giftRelOffY + (y - f1y);
            g_GiftGoldText = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY, w, h, 2, 1, "0");
            TrackMBWidget(g_GiftGoldText, relX, relY);
        }
        if (mb_GetNodeRect(mbNif, "SilverInput", &x, &y, &w, &h)) {
            int relX = giftRelOffX + (x - f1x), relY = giftRelOffY + (y - f1y);
            g_GiftSilverText = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY, w, h, 2, 1, "0");
            TrackMBWidget(g_GiftSilverText, relX, relY);
        }
        if (mb_GetNodeRect(mbNif, "CopperInput", &x, &y, &w, &h)) {
            int relX = giftRelOffX + (x - f1x), relY = giftRelOffY + (y - f1y);
            g_GiftCopperText = MBCreateLabel(invWin, g_MBOffX + relX, g_MBOffY + relY, w, h, 2, 1, "0");
            TrackMBWidget(g_GiftCopperText, relX, relY);
        }
    }

    // 30 attachment slot backgrounds FIRST, then 30 interactive slots ON TOP
    int sRelX[MAIL_MAX_SLOTS], sRelY[MAIL_MAX_SLOTS], sValid[MAIL_MAX_SLOTS];
    memset(sValid, 0, sizeof(sValid));
    for (int i = 0; i < MAIL_MAX_SLOTS; i++) {
        char nodeName[32];
        snprintf(nodeName, sizeof(nodeName), "IconSlot%03d", i + 1);
        int sx = 0, sy = 0;
        void* stex = mb_LoadNifTex(mbNif, nodeName, &sx, &sy, NULL);
        if (!stex) continue;

        int relX = giftRelOffX + (sx - f1x);
        int relY = giftRelOffY + (sy - f1y);
        sRelX[i] = relX;
        sRelY[i] = relY;
        sValid[i] = 1;

        g_GiftSlotBgImgs[i] = mb_CreateStaticImg(g_MBOffX + relX, g_MBOffY + relY, stex, invWin, 0, 0);
        XelionSetWidgetDrawOnly(g_GiftSlotBgImgs[i], 0);
        TrackMBWidget(g_GiftSlotBgImgs[i], relX, relY);
    }

    int slotsCreated = 0;
    for (int i = 0; i < MAIL_MAX_SLOTS; i++) {
        if (!sValid[i]) continue;
        int relX = sRelX[i] + 1;
        int relY = sRelY[i] + 1;
        void* slotW = mb_CreateEquipSlot(g_MBOffX + relX, g_MBOffY + relY, MAIL_SLOT_ID_BASE + i, invWin);
        if (slotW) {
            mb_SetSlotIcon(slotW, NULL, 1);
            void** vtbl = *(void***)slotW;
            typedef void (__thiscall *fn_SetCmd_t)(void*, uint32_t);
            ((fn_SetCmd_t)vtbl[0x204 / 4])(slotW, 5);
            ((fn_SetCmd_t)vtbl[0x230 / 4])(slotW, 6);

            *(uint32_t*)((char*)slotW + 0x1c4) = MAIL_DEPT;
            *(uint32_t*)((char*)slotW + 0x110) = *(uint32_t*)0x00a81bb4;
            *(uint32_t*)((char*)slotW + 0x130) = 1;
            *(uint8_t*) ((char*)slotW + 0x1c8) = 0;
            mb_SlotEnable(slotW, 0);
            g_GiftSlotWidgets[i] = slotW;
            TrackMBWidget(slotW, relX, relY);
            slotsCreated++;
        }
    }

    ReleaseNiObjectMB(mbNif);
    RefreshMailboxTextUI();
    ApplyMailboxVisibility();
    XelionLog("[Mailbox] Initialized MailboxWin(w=%d) + MailboxGiftWin(w=%d, slots=%d, tracked=%d)",
              g_MBPanelW, giftW, slotsCreated, g_MBChildCount);
}

void PatchMailbox_OnRefreshEquipPanel(void* invWin) {
    (void)invWin;
    ApplyMailboxVisibility();
}

int PatchMailbox_OnCommand(void* invWin, uint32_t cmdId) {
    void* gameMgr = invWin ? *(void**)((char*)invWin + 0x128) : NULL;

    if (cmdId == CMD_ID_MAIL_TOGGLE) {
        g_MailOpen = !g_MailOpen;
        if (g_MailOpen) {
            XelionSendZonePacket(gameMgr, OP_MAIL_OPEN_REQ, NULL, 0);
        } else {
            g_GiftOpen = 0;
        }
        ApplyMailboxVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_CLOSE) {
        g_MailOpen = 0;
        g_GiftOpen = 0;
        ApplyMailboxVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_TAB1) {
        g_MailTab = 0;
        uint8_t tab = 0;
        XelionSendZonePacket(gameMgr, OP_MAIL_TAB_REQ, &tab, 1);
        ApplyMailboxVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_TAB2) {
        g_MailTab = 1;
        uint8_t tab = 1;
        XelionSendZonePacket(gameMgr, OP_MAIL_TAB_REQ, &tab, 1);
        ApplyMailboxVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_GIFT_TOGGLE) {
        g_GiftOpen = !g_GiftOpen;
        ApplyMailboxVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_GIFT_CLOSE) {
        g_GiftOpen = 0;
        ApplyMailboxVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_PREV_ROW) {
        if (g_MailCount > 0 && g_SelectedMailIdx > 0) {
            g_SelectedMailIdx--;
            RefreshMailboxTextUI();
            RequestReadSelectedMail(gameMgr);
        }
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_NEXT_ROW) {
        if (g_MailCount > 0 && g_SelectedMailIdx + 1 < g_MailCount) {
            g_SelectedMailIdx++;
            RefreshMailboxTextUI();
            RequestReadSelectedMail(gameMgr);
        }
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_TAKE_CASH || cmdId == CMD_ID_MAIL_TAKE_ITEMS) {
        if (g_SelectedMailIdx >= 0 && g_SelectedMailIdx < g_MailCount) {
            uint8_t buf[5];
            uint32_t id = g_MailList[g_SelectedMailIdx].id;
            memcpy(buf, &id, 4);
            buf[4] = (cmdId == CMD_ID_MAIL_TAKE_CASH) ? 1 : 2;
            XelionSendZonePacket(gameMgr, OP_MAIL_CLAIM_REQ, buf, 5);
        }
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_DEL) {
        if (g_SelectedMailIdx >= 0 && g_SelectedMailIdx < g_MailCount) {
            uint8_t buf[5];
            uint32_t id = g_MailList[g_SelectedMailIdx].id;
            memcpy(buf, &id, 4);
            buf[4] = 0;
            XelionSendZonePacket(gameMgr, OP_MAIL_DELETE_REQ, buf, 5);
        }
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_DELALL) {
        uint8_t buf[5] = {0, 0, 0, 0, 1};
        XelionSendZonePacket(gameMgr, OP_MAIL_DELETE_REQ, buf, 5);
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_NEW || cmdId == CMD_ID_MAIL_REPLY || cmdId == CMD_ID_MAIL_FORWARD || cmdId == CMD_ID_MAIL_SEND) {
        // Refresh inbox list for now until compose text input box is wired
        XelionSendZonePacket(gameMgr, OP_MAIL_LIST_REQ, NULL, 0);
        return 1;
    }
    return 0;
}

int PatchMailbox_OnSlotUpdate(void* slotW) {
    uint32_t storageType = *(uint32_t*)((char*)slotW + 0x1c4);
    int slotId = *(int*)((char*)slotW + 0x1c0);
    if (storageType == MAIL_DEPT && slotId >= MAIL_SLOT_ID_BASE && slotId < MAIL_SLOT_ID_BASE + MAIL_MAX_SLOTS) {
        if (slotId == MAIL_SLOT_ID_BASE) {
            UpdateMailboxPanelDrag();
        }
        void** vtbl = *(void***)slotW;
        typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
        ((fn_SetU32_t)vtbl[0x100 / 4])(slotW, 0);
        *(uint8_t*)((char*)slotW + 0xfe) = (g_MailOpen && g_GiftOpen) ? 1 : 0;
        return 1;
    }
    return 0;
}

int PatchMailbox_OnSlotDblClick(void* invWin, int slotId) {
    if (slotId < MAIL_SLOT_ID_BASE || slotId >= MAIL_SLOT_ID_BASE + MAIL_MAX_SLOTS) {
        return 0;
    }
    if (g_SelectedMailIdx >= 0 && g_SelectedMailIdx < g_MailCount) {
        void* gameMgr = invWin ? *(void**)((char*)invWin + 0x128) : NULL;
        uint8_t buf[5];
        uint32_t id = g_MailList[g_SelectedMailIdx].id;
        memcpy(buf, &id, 4);
        buf[4] = 0; // claim all
        XelionSendZonePacket(gameMgr, OP_MAIL_CLAIM_REQ, buf, 5);
    }
    return 1;
}

int PatchMailbox_OnSlotClick(void* invWin, int slotId) {
    if (slotId < MAIL_SLOT_ID_BASE || slotId >= MAIL_SLOT_ID_BASE + MAIL_MAX_SLOTS) {
        return 0;
    }
    (void)invWin;
    return 1;
}

void PatchMailbox_OnClearAll(void) {
    g_MailOpen = 0;
    g_GiftOpen = 0;
    g_MailTab = 0;
    g_UnreadCount = 0;
    g_MailCount = 0;
    g_SelectedMailIdx = -1;
    g_CurSender[0] = 0;
    g_CurSubject[0] = 0;
    g_CurBody[0] = 0;
    g_CurMoney = 0;
    g_MBDragging = 0;
}

// Intercept ZoneClient::DispatchPacket (0x004be490) for dept == 0x36 (Mailbox S2C)
static void __thiscall Hook_DispatchPacket(void* gameMgr, uint32_t dept, uint32_t cmd, uint32_t pktLen, const uint8_t* pktData) {
    if (dept == MAIL_DEPT && pktData && pktLen >= 2) {
        const uint8_t* payload = pktData + 2;
        uint32_t payLen = pktLen - 2;

        if (cmd == 0x16 && payLen >= 6) {
            uint16_t errCode = 0;
            memcpy(&errCode, payload, 2);
            memcpy(&g_UnreadCount, payload + 2, 4);
            XelionLog("[Mailbox] OPEN_ACK err=%u unread=%u", (unsigned)errCode, (unsigned)g_UnreadCount);
        } else if (cmd == 0x08 && payLen >= 2) {
            uint8_t tab = payload[0];
            uint8_t cnt = payload[1];
            if (cnt > MAIL_MAX_LIST) cnt = MAIL_MAX_LIST;
            g_MailCount = 0;
            uint32_t off = 2;
            for (uint8_t i = 0; i < cnt && off + 64 <= payLen; i++) {
                MailSummary* m = &g_MailList[g_MailCount++];
                memset(m, 0, sizeof(*m));
                memcpy(&m->id, payload + off, 4); off += 4;
                m->isRead = payload[off++];
                m->hasItem = payload[off++];
                memcpy(&m->itemID, payload + off, 2); off += 2;
                memcpy(&m->money, payload + off, 4); off += 4;
                memcpy(&m->createdUnix, payload + off, 4); off += 4;
                memcpy(m->sender, payload + off, 16); off += 16;
                memcpy(m->subject, payload + off, 32); off += 32;
            }
            if (g_MailCount > 0) {
                if (g_SelectedMailIdx < 0 || g_SelectedMailIdx >= g_MailCount) {
                    g_SelectedMailIdx = 0;
                }
                g_CurMoney = g_MailList[g_SelectedMailIdx].money;
                RequestReadSelectedMail(gameMgr);
            } else {
                g_SelectedMailIdx = -1;
                g_CurSender[0] = g_CurSubject[0] = g_CurBody[0] = 0;
                g_CurMoney = 0;
            }
            RefreshMailboxTextUI();
            XelionLog("[Mailbox] LIST_ACK tab=%u count=%d", (unsigned)tab, g_MailCount);
        } else if (cmd == 0x03 && payLen >= 573) {
            // 0xD803 PROTO_NC_MAIL_READ_ACK:
            //   uint32 id, uint32 money, uint16 itemID, uint16 itemLot, uint8 upgrade,
            //   char[16] sender, char[32] subject, char[512] body
            memcpy(&g_CurMoney, payload + 4, 4);
            memset(g_CurSender, 0, sizeof(g_CurSender));
            memset(g_CurSubject, 0, sizeof(g_CurSubject));
            memset(g_CurBody, 0, sizeof(g_CurBody));
            memcpy(g_CurSender,  payload + 13, 16);
            memcpy(g_CurSubject, payload + 29, 32);
            memcpy(g_CurBody,    payload + 61, 512);
            RefreshMailboxTextUI();
        } else if (cmd == 0x1B && payLen >= 4) {
            memcpy(&g_UnreadCount, payload, 4);
            XelionLog("[Mailbox] UNREAD_CMD unread=%u", (unsigned)g_UnreadCount);
        }
        return;
    }
    g_OrigDispatchPacket(gameMgr, dept, cmd, pktLen, pktData);
}

void PatchMailbox_Install(void) {
    if (*(uint8_t*)0x004be490 != 0x55) {
        XelionLog("[Mailbox] Binary signature mismatch at 0x004be490, skipping.");
        return;
    }
    g_OrigDispatchPacket = (fn_MB_DispatchPacket_t)XelionInstallDetour(
        0x004be490, (void*)Hook_DispatchPacket, 6);
    XelionLog("[Mailbox] Installed DispatchPacket hook orig=%p", (void*)g_OrigDispatchPacket);
}
