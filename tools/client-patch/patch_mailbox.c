// Mailbox (Dept 0x36, Game\Mailbox.nif) Patch
// Targets AstraClient Fiesta.exe (ImageBase 0x00400000, non-ASLR).
// 1:1 parity with 10.7.2/Fiesta.exe MailboxWin (dept 0x36 = 54, opcodes 0xD802..0xD81B).

#include "patch_common.h"
#include <stdio.h>
#include <string.h>

#define MAIL_DEPT           0x36
#define MAIL_SLOT_ID_BASE   300 // virtual slotId 300..329 for IconSlot001..IconSlot030
#define MAIL_MAX_SLOTS      30
#define MAIL_MAX_LIST       50

#define CMD_ID_MAIL_TOGGLE  0x1E // exact 10.7.2 Mailbox button cmdId
#define CMD_ID_MAIL_CLOSE   0x120
#define CMD_ID_MAIL_TAB1    0x121
#define CMD_ID_MAIL_TAB2    0x122
#define CMD_ID_MAIL_CLAIM   0x123
#define CMD_ID_MAIL_DEL     0x124
#define CMD_ID_MAIL_DELALL  0x125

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

// AstraClient function pointers (ImageBase 0x00400000)
typedef void* (__cdecl    *fn_MB_LoadNifTex_t)(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas);
typedef void  (__thiscall *fn_MB_AddNifTex_t)(void* texObj, void* nif, const char* nodeName);
typedef void* (__cdecl    *fn_MB_CreateStaticImg_t)(int x, int y, void* texObj, void* parentWnd, int z1, int z2);
typedef void* (__cdecl    *fn_MB_CreateToggleBtn_t)(int x, int y, void* texObj, void* parentWnd, int cmdId, int z1, int z2);
typedef void* (__cdecl    *fn_MB_CreateEquipSlot_t)(int x, int y, int equipSlotId, void* parentWnd);
typedef void  (__thiscall *fn_MB_SetSlotIcon_t)(void* slotWidget, void* itemObj, int flag);
typedef void  (__thiscall *fn_MB_SlotEnable_t)(void* slotWidget, int flag);
typedef void  (__cdecl    *fn_MB_InitPaths_t)(void);
typedef char* (__cdecl    *fn_MB_BuildPath_t)(const char* dir, const char* file);
typedef void  (__cdecl    *fn_MB_LoadNifStream_t)(const char* path, void** outNode, uint32_t loadArg);
typedef void  (__thiscall *fn_MB_DispatchPacket_t)(void* gameMgr, uint32_t dept, uint32_t cmd, uint32_t pktLen, const uint8_t* pktData);

static const fn_MB_LoadNifTex_t      mb_LoadNifTex      = (fn_MB_LoadNifTex_t)0x008babc0;
static const fn_MB_AddNifTex_t       mb_AddNifTex       = (fn_MB_AddNifTex_t)0x008bb0d0;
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

// UI widgets & state
static void* g_MailInactiveBtn = NULL;
static void* g_MailActiveBtn = NULL;
static void* g_MailBgWidgets[8] = {0};
static int   g_MailBgCount = 0;
static void* g_MailCloseBtn = NULL;
static void* g_MailTab1Btn = NULL;
static void* g_MailTab2Btn = NULL;
static void* g_MailClaimBtn = NULL;
static void* g_MailDelBtn = NULL;
static void* g_MailDelAllBtn = NULL;
static void* g_MailSlotWidgets[MAIL_MAX_SLOTS] = {0};

static int         g_MailOpen = 0;
static int         g_MailTab = 0;
static uint32_t    g_UnreadCount = 0;
static MailSummary g_MailList[MAIL_MAX_LIST];
static int         g_MailCount = 0;
static int         g_SelectedMailIdx = -1;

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

static void ApplyMailboxVisibility(void) {
    int show = g_MailOpen ? 1 : 0;
    XelionSetWidgetVisible(g_MailInactiveBtn, !show);
    XelionSetWidgetVisible(g_MailActiveBtn,   show);
    for (int i = 0; i < g_MailBgCount; i++) {
        XelionSetWidgetVisible(g_MailBgWidgets[i], show);
    }
    XelionSetWidgetVisible(g_MailCloseBtn, show);
    XelionSetWidgetVisible(g_MailTab1Btn, show);
    XelionSetWidgetVisible(g_MailTab2Btn, show);
    XelionSetWidgetVisible(g_MailClaimBtn, show);
    XelionSetWidgetVisible(g_MailDelBtn, show);
    XelionSetWidgetVisible(g_MailDelAllBtn, show);

    for (int i = 0; i < MAIL_MAX_SLOTS; i++) {
        if (g_MailSlotWidgets[i]) {
            XelionSetEquipSlotVisible(g_MailSlotWidgets[i], show);
        }
    }
}

void PatchMailbox_OnInvCreate(void* invWin, void* chrInvNif, int frameBaseX, int frameBaseY) {
    g_MailInactiveBtn = NULL;
    g_MailActiveBtn   = NULL;
    g_MailBgCount = 0;
    memset(g_MailBgWidgets, 0, sizeof(g_MailBgWidgets));
    g_MailCloseBtn = NULL;
    g_MailTab1Btn = NULL;
    g_MailTab2Btn = NULL;
    g_MailClaimBtn = NULL;
    g_MailDelBtn = NULL;
    g_MailDelAllBtn = NULL;
    memset(g_MailSlotWidgets, 0, sizeof(g_MailSlotWidgets));
    g_MailOpen = 0;

    if (!invWin || !chrInvNif) return;

    // 1. Create Mailbox button inside ChrInv.nif (gray MailboxDisable when closed, lit MailboxNor when open)
    typedef void (__thiscall *fn_SetTT_t)(void*, const char*);
    void* ttMgr = *(void**)0x00a83098;
    int mx = 0, my = 0;
    void* mbInactTex = mb_LoadNifTex(chrInvNif, "MailboxDisable", &mx, &my, NULL);
    if (mbInactTex) {
        mb_AddNifTex(mbInactTex, chrInvNif, "MailboxOver");
        mb_AddNifTex(mbInactTex, chrInvNif, "MailboxClick");
        g_MailInactiveBtn = mb_CreateToggleBtn(mx - frameBaseX, my - frameBaseY, mbInactTex, invWin, CMD_ID_MAIL_TOGGLE, 0, 0);
        if (g_MailInactiveBtn && ttMgr) {
            *(void**)((char*)g_MailInactiveBtn + 0x110) = ttMgr;
            ((fn_SetTT_t)0x008b2920)(g_MailInactiveBtn, "Buz\xF3n de correo");
        }
    }
    int ax = 0, ay = 0;
    void* mbActTex = mb_LoadNifTex(chrInvNif, "MailboxNor", &ax, &ay, NULL);
    if (mbActTex) {
        mb_AddNifTex(mbActTex, chrInvNif, "MailboxOver");
        mb_AddNifTex(mbActTex, chrInvNif, "MailboxClick");
        int rx = (mx != 0 || my != 0) ? (mx - frameBaseX) : (ax - frameBaseX);
        int ry = (mx != 0 || my != 0) ? (my - frameBaseY) : (ay - frameBaseY);
        g_MailActiveBtn = mb_CreateToggleBtn(rx, ry, mbActTex, invWin, CMD_ID_MAIL_TOGGLE, 0, 0);
        if (g_MailActiveBtn && ttMgr) {
            *(void**)((char*)g_MailActiveBtn + 0x110) = ttMgr;
            ((fn_SetTT_t)0x008b2920)(g_MailActiveBtn, "Buz\xF3n de correo");
        }
    }

    // 2. Load Game\Mailbox.nif and attach panel to the left of InventoryWin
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

    int fx = 0, fy = 0;
    void* frameTex = mb_LoadNifTex(mbNif, "Frame", &fx, &fy, NULL);
    int panelW = frameTex ? GetTexWidthMB(frameTex) : 460;
    if (panelW <= 0) panelW = 460;
    int offX = -panelW - 4;
    int offY = 0;

    if (frameTex && g_MailBgCount < 8) {
        g_MailBgWidgets[g_MailBgCount++] = mb_CreateStaticImg(offX, offY, frameTex, invWin, 0, 0);
    }

    const char* bgNodes[] = { "Theme", "Panel01", "Panel02", "WinTitle" };
    for (int i = 0; i < 4; i++) {
        int nx = 0, ny = 0;
        void* tex = mb_LoadNifTex(mbNif, bgNodes[i], &nx, &ny, NULL);
        if (tex && g_MailBgCount < 8) {
            g_MailBgWidgets[g_MailBgCount++] = mb_CreateStaticImg(offX + (nx - fx), offY + (ny - fy), tex, invWin, 0, 0);
        }
    }

    // Close button
    int clx = 0, cly = 0;
    void* clsTex = mb_LoadNifTex(mbNif, "ClsNor", &clx, &cly, NULL);
    if (clsTex) {
        mb_AddNifTex(clsTex, mbNif, "ClsOver");
        mb_AddNifTex(clsTex, mbNif, "ClsClick");
        g_MailCloseBtn = mb_CreateToggleBtn(offX + (clx - fx), offY + (cly - fy), clsTex, invWin, CMD_ID_MAIL_CLOSE, 0, 0);
    }

    // Tab01 (Inbox) & Tab02 (Gift/System)
    int t1x = 0, t1y = 0;
    void* t1Tex = mb_LoadNifTex(mbNif, "Tab01_Off", &t1x, &t1y, NULL);
    if (t1Tex) {
        mb_AddNifTex(t1Tex, mbNif, "Tab01_On");
        g_MailTab1Btn = mb_CreateToggleBtn(offX + (t1x - fx), offY + (t1y - fy), t1Tex, invWin, CMD_ID_MAIL_TAB1, 0, 0);
    }
    int t2x = 0, t2y = 0;
    void* t2Tex = mb_LoadNifTex(mbNif, "Tab02_Off", &t2x, &t2y, NULL);
    if (t2Tex) {
        mb_AddNifTex(t2Tex, mbNif, "Tab02_On");
        g_MailTab2Btn = mb_CreateToggleBtn(offX + (t2x - fx), offY + (t2y - fy), t2Tex, invWin, CMD_ID_MAIL_TAB2, 0, 0);
    }

    // Claim attachment button (OpenGift)
    int gx = 0, gy = 0;
    void* gTex = mb_LoadNifTex(mbNif, "OpenGiftOff", &gx, &gy, NULL);
    if (gTex) {
        mb_AddNifTex(gTex, mbNif, "OpenGiftOn");
        mb_AddNifTex(gTex, mbNif, "OpenGiftClick");
        mb_AddNifTex(gTex, mbNif, "OpenGiftDis");
        g_MailClaimBtn = mb_CreateToggleBtn(offX + (gx - fx), offY + (gy - fy), gTex, invWin, CMD_ID_MAIL_CLAIM, 0, 0);
    }

    // Delete & Delete All buttons
    int dx = 0, dy = 0;
    void* dTex = mb_LoadNifTex(mbNif, "DeleteMailBtnNor", &dx, &dy, NULL);
    if (dTex) {
        mb_AddNifTex(dTex, mbNif, "DeleteMailBtnOver");
        mb_AddNifTex(dTex, mbNif, "DeleteMailBtnClick");
        mb_AddNifTex(dTex, mbNif, "DeleteMailBtnDis");
        g_MailDelBtn = mb_CreateToggleBtn(offX + (dx - fx), offY + (dy - fy), dTex, invWin, CMD_ID_MAIL_DEL, 0, 0);
    }
    int dax = 0, day = 0;
    void* daTex = mb_LoadNifTex(mbNif, "DeleteAllBtnNor", &dax, &day, NULL);
    if (daTex) {
        mb_AddNifTex(daTex, mbNif, "DeleteAllBtnOver");
        mb_AddNifTex(daTex, mbNif, "DeleteAllBtnClick");
        mb_AddNifTex(daTex, mbNif, "DeleteAllBtnDis");
        g_MailDelAllBtn = mb_CreateToggleBtn(offX + (dax - fx), offY + (day - fy), daTex, invWin, CMD_ID_MAIL_DELALL, 0, 0);
    }

    // 30 attachment slots (IconSlot001..IconSlot030)
    int slotsCreated = 0;
    for (int i = 0; i < MAIL_MAX_SLOTS; i++) {
        char nodeName[32];
        snprintf(nodeName, sizeof(nodeName), "IconSlot%03d", i + 1);
        int sx = 0, sy = 0;
        void* stex = mb_LoadNifTex(mbNif, nodeName, &sx, &sy, NULL);
        if (!stex) continue;

        int rx = offX + (sx - fx);
        int ry = offY + (sy - fy);
        void* slotW = mb_CreateEquipSlot(rx + 1, ry + 1, MAIL_SLOT_ID_BASE + i, invWin);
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
            g_MailSlotWidgets[i] = slotW;
            slotsCreated++;
        }
    }

    ReleaseNiObjectMB(mbNif);
    ApplyMailboxVisibility();
    XelionLog("[Mailbox] Initialized Mailbox.nif panelW=%d slots=%d", panelW, slotsCreated);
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
            // Exact 10.7.2: send 0xD815 PROTO_NC_MAIL_OPEN_REQ
            XelionSendZonePacket(gameMgr, OP_MAIL_OPEN_REQ, NULL, 0);
        }
        ApplyMailboxVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_CLOSE) {
        g_MailOpen = 0;
        ApplyMailboxVisibility();
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_TAB1) {
        g_MailTab = 0;
        uint8_t tab = 0;
        XelionSendZonePacket(gameMgr, OP_MAIL_TAB_REQ, &tab, 1);
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_TAB2) {
        g_MailTab = 1;
        uint8_t tab = 1;
        XelionSendZonePacket(gameMgr, OP_MAIL_TAB_REQ, &tab, 1);
        return 1;
    }
    if (cmdId == CMD_ID_MAIL_CLAIM) {
        if (g_SelectedMailIdx >= 0 && g_SelectedMailIdx < g_MailCount) {
            uint8_t buf[5];
            uint32_t id = g_MailList[g_SelectedMailIdx].id;
            memcpy(buf, &id, 4);
            buf[4] = 0; // claim all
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
    return 0;
}

int PatchMailbox_OnSlotUpdate(void* slotW) {
    uint32_t storageType = *(uint32_t*)((char*)slotW + 0x1c4);
    int slotId = *(int*)((char*)slotW + 0x1c0);
    if (storageType == MAIL_DEPT && slotId >= MAIL_SLOT_ID_BASE && slotId < MAIL_SLOT_ID_BASE + MAIL_MAX_SLOTS) {
        void** vtbl = *(void***)slotW;
        typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
        ((fn_SetU32_t)vtbl[0x100 / 4])(slotW, 0);
        *(uint8_t*)((char*)slotW + 0xfe) = g_MailOpen ? 1 : 0;
        return 1;
    }
    return 0;
}

int PatchMailbox_OnSlotDblClick(void* invWin, int slotId) {
    if (slotId < MAIL_SLOT_ID_BASE || slotId >= MAIL_SLOT_ID_BASE + MAIL_MAX_SLOTS) {
        return 0;
    }
    int idx = slotId - MAIL_SLOT_ID_BASE;
    if (idx < g_MailCount) {
        g_SelectedMailIdx = idx;
        void* gameMgr = invWin ? *(void**)((char*)invWin + 0x128) : NULL;
        uint8_t buf[5];
        uint32_t id = g_MailList[idx].id;
        memcpy(buf, &id, 4);
        buf[4] = 0;
        XelionSendZonePacket(gameMgr, OP_MAIL_CLAIM_REQ, buf, 5);
    }
    return 1;
}

int PatchMailbox_OnSlotClick(void* invWin, int slotId) {
    if (slotId < MAIL_SLOT_ID_BASE || slotId >= MAIL_SLOT_ID_BASE + MAIL_MAX_SLOTS) {
        return 0;
    }
    int idx = slotId - MAIL_SLOT_ID_BASE;
    if (idx < g_MailCount) {
        g_SelectedMailIdx = idx;
        void* gameMgr = invWin ? *(void**)((char*)invWin + 0x128) : NULL;
        uint8_t buf[8] = {0};
        uint32_t id = g_MailList[idx].id;
        memcpy(buf, &id, 4);
        XelionSendZonePacket(gameMgr, OP_MAIL_READ_REQ, buf, 8);
    }
    return 1;
}

void PatchMailbox_OnClearAll(void) {
    g_MailOpen = 0;
    g_MailTab = 0;
    g_UnreadCount = 0;
    g_MailCount = 0;
    g_SelectedMailIdx = -1;
}

// Intercept ZoneClient::DispatchPacket (0x004be490) for dept == 0x36 (Mailbox S2C)
static void __thiscall Hook_DispatchPacket(void* gameMgr, uint32_t dept, uint32_t cmd, uint32_t pktLen, const uint8_t* pktData) {
    if (dept == MAIL_DEPT && pktData && pktLen >= 2) {
        const uint8_t* payload = pktData + 2;
        uint32_t payLen = pktLen - 2;

        if (cmd == 0x16 && payLen >= 6) {
            // 0xD816 PROTO_NC_MAIL_OPEN_ACK
            uint16_t errCode = 0;
            memcpy(&errCode, payload, 2);
            memcpy(&g_UnreadCount, payload + 2, 4);
            XelionLog("[Mailbox] OPEN_ACK err=%u unread=%u", (unsigned)errCode, (unsigned)g_UnreadCount);
        } else if (cmd == 0x08 && payLen >= 2) {
            // 0xD808 PROTO_NC_MAIL_LIST_ACK
            uint8_t tab = payload[0];
            uint8_t cnt = payload[1];
            if (cnt > MAIL_MAX_LIST) cnt = MAIL_MAX_LIST;
            g_MailCount = 0;
            uint32_t off = 2;
            // Entry size: 4+1+1+2+4+4+16+32 = 64 bytes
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
            g_SelectedMailIdx = (g_MailCount > 0) ? 0 : -1;
            XelionLog("[Mailbox] LIST_ACK tab=%u count=%d", (unsigned)tab, g_MailCount);
        } else if (cmd == 0x1B && payLen >= 4) {
            // 0xD81B PROTO_NC_MAIL_UNREAD_CMD
            memcpy(&g_UnreadCount, payload, 4);
            XelionLog("[Mailbox] UNREAD_CMD unread=%u", (unsigned)g_UnreadCount);
        } else if (cmd == 0x10 && payLen >= 6) {
            uint32_t id = 0;
            uint16_t err = 0;
            memcpy(&id, payload, 4);
            memcpy(&err, payload + 4, 2);
            XelionLog("[Mailbox] CLAIM_ACK mail=%u err=%u", (unsigned)id, (unsigned)err);
        } else if (cmd == 0x13 && payLen >= 6) {
            uint32_t id = 0;
            uint16_t err = 0;
            memcpy(&id, payload, 4);
            memcpy(&err, payload + 4, 2);
            XelionLog("[Mailbox] DELETE_ACK mail=%u err=%u", (unsigned)id, (unsigned)err);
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
