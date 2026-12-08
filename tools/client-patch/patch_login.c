// Login Screen Enhancements (10.7.2/Fiesta.exe parity)
// Targets AstraClient Fiesta.exe (ImageBase 0x00400000, non-ASLR):
//   1. Top-left "Client Version" label on all login screens (LoginInputPanel + LoginServerList),
//      reading directly from AstraClient's 0x0C65 GameVersionKey string at 0x00975ec8 (zero hardcode).
//   2. PatchLogPreviewWin (Game\PatchlogEntry.nif) replicating 10.7.2/Fiesta.exe @ 0x004acf20..0x004adb00
//      using AstraClient's own native PgWinList (0x00450d80), native SlideBar (0x0044ed70),
//      native Ni2DText pixel-width wrapping (0x008c01c0), and native mouse wheel handling (0x00473620).

#include "patch_common.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define MAX_NEWS_WIDGETS      32

#define CMD_ID_NEWS_CLOSE     0x1F0
#define CMD_ID_NEWS_PREV      0x1F1
#define CMD_ID_NEWS_NEXT      0x1F2
#define CMD_ID_NEWS_SLIDEBAR  0x1F3

// AstraClient's own 0x0C65 PROTO_NC_USER_CLIENT_VERSION_CHECK_REQ version key (VA 0x00975ec8)
#define ADDR_CLIENT_VERSION_KEY 0x00975ec8

// AstraClient global mouse state (verified @ 0x00404be0..0x00404c2a)
#define ADDR_MOUSE_X          0x00b59688
#define ADDR_MOUSE_Y          0x00b5968c
#define ADDR_MOUSE_WHEEL      0x00b5967c

// MSVC 2005 std::string (24 bytes, SSO <= 15 chars) as used by AstraClient @ 0x00405ce4
typedef struct {
    union {
        char  buf[16];
        char* ptr;
    } u;
    uint32_t size;
    uint32_t res;
} AstraMsvcString;

// PgWinList descriptor struct (28 bytes) as used by AstraClient @ 0x00405ca1..0x00405d92
typedef struct {
    void*    vecBegin;   // +0x00
    void*    vecEnd;     // +0x04
    void*    vecCap;     // +0x08
    uint32_t allocPad;   // +0x0c
    uint8_t  finalized;  // +0x10
    uint8_t  pad[3];     // +0x11
    uint32_t padX;       // +0x14 (10.7.2 PatchLogPreviewWin uses 3)
    uint32_t padY;       // +0x18 (10.7.2 PatchLogPreviewWin uses 0)
} AstraListDesc;

// AstraClient function pointers (all verified directly from AstraClient/Fiesta.exe @ 0x00400000)
typedef void*       (__cdecl    *fn_LG_GetUIAtlas_t)(int atlasId);
typedef void*       (__cdecl    *fn_LG_LoadNifTex_t)(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas);
typedef void        (__thiscall *fn_LG_AddNifTex_t)(void* texObj, void* nif, const char* nodeName);
typedef uint8_t     (__cdecl    *fn_LG_GetNodeRect_t)(void* nif, const char* nodeName, int* outX, int* outY, int* outW, int* outH);
typedef void*       (__cdecl    *fn_LG_GetFont_t)(int fontId);
typedef void*       (__cdecl    *fn_LG_CreateText_t)(int x, int y, int w, int h, void* font, void* parentWnd, int z1, int z2);
typedef void*       (__cdecl    *fn_LG_CreateStaticImg_t)(int x, int y, void* texObj, void* parentWnd, int z1, int z2);
typedef void*       (__cdecl    *fn_LG_CreateToggleBtn_t)(int x, int y, void* texObj, void* parentWnd, int cmdId, int z1, int z2);
typedef void        (__cdecl    *fn_LG_InitPaths_t)(void);
typedef char*       (__cdecl    *fn_LG_BuildPath_t)(const char* dir, const char* file);
typedef void        (__cdecl    *fn_LG_LoadNifStream_t)(const char* path, void** outNode, uint32_t loadArg);
typedef void        (__cdecl    *fn_LG_CalcPosByRatio_t)(int scrW, int scrH, int winW, int winH, float rx, float ry, int* outX, int* outY);

// Native PgWinList + SlideBar + Ni2DText::WrapLine in AstraClient
typedef void*       (__thiscall *fn_ListDesc_AddPart_t)(AstraListDesc* desc, uint32_t partType);
typedef void        (__thiscall *fn_ListDesc_Finalize_t)(AstraListDesc* desc, uint32_t arg);
typedef void        (__cdecl    *fn_ListDesc_DestroyElems_t)(void* begin, void* end, void* allocPtr, uint32_t unused);
typedef void        (__thiscall *fn_MsvcStr_Assign_t)(AstraMsvcString* str, const char* src, uint32_t len);
typedef void        (__thiscall *fn_StrVec_PushBack_t)(void* vec, const AstraMsvcString* str);
typedef void        (__cdecl    *fn_Msvc_Delete_t)(void* ptr);

typedef void*       (__cdecl    *fn_CreateListBox_t)(int x, int y, void* texObj, void* parentWnd, AstraListDesc* desc, int rowSpacing, int flag);
typedef void        (__thiscall *fn_ListBox_Clear_t)(void* lb);
typedef uint32_t    (__thiscall *fn_ListBox_AddLine_t)(void* lb, const char* text);
typedef uint8_t     (__thiscall *fn_ListBox_SetLineColor_t)(void* lb, uint32_t rowIdx, uint32_t r, uint32_t g, uint32_t b);
typedef void        (__thiscall *fn_ListBox_SetParam_t)(void* lb, uint32_t param);
typedef void        (__thiscall *fn_ListBox_Update_t)(void* lb);

typedef void*       (__cdecl    *fn_CreateSlideBar_t)(void* nif, const char* trackNode, const char* upPrefix, const char* dnPrefix, void* midTex, uint32_t unk0, void* parentWnd);
typedef void        (__thiscall *fn_SlideBar_SetPos_t)(void* sb, int pos);
typedef void        (__thiscall *fn_SlideBar_SetMaxRange_t)(void* sb, int maxRange);
typedef void        (__thiscall *fn_SlideBar_Scroll_t)(void* sb);

typedef const char* (__thiscall *fn_Ni2DText_WrapLine_t)(void* ni2dText, const char* str, int maxWidth, int wordWrapFlag);

// Login hooks
typedef uint8_t     (__thiscall *fn_LoginInputInit_t)(void* panel, void* scene);
typedef void        (__thiscall *fn_LoginInputUpdate_t)(void* panel, float dt);
typedef void        (__thiscall *fn_LoginInputOnCmd_t)(void* panel, uint32_t cmdId, uint32_t param);
typedef uint8_t     (__thiscall *fn_LoginServerCreate_t)(void* panel, void* scene);

static const fn_LG_GetUIAtlas_t         lg_GetUIAtlas          = (fn_LG_GetUIAtlas_t)0x004291d0;
static const fn_LG_LoadNifTex_t         lg_LoadNifTex          = (fn_LG_LoadNifTex_t)0x008babc0;
static const fn_LG_AddNifTex_t          lg_AddNifTex           = (fn_LG_AddNifTex_t)0x008bb0d0;
static const fn_LG_GetNodeRect_t        lg_GetNodeRect         = (fn_LG_GetNodeRect_t)0x008b6c60;
static const fn_LG_GetFont_t            lg_GetFont             = (fn_LG_GetFont_t)0x0041b480;
static const fn_LG_CreateText_t         lg_CreateText          = (fn_LG_CreateText_t)0x008b44a0;
static const fn_LG_CreateStaticImg_t    lg_CreateStaticImg     = (fn_LG_CreateStaticImg_t)0x008b3930;
static const fn_LG_CreateToggleBtn_t    lg_CreateToggleBtn     = (fn_LG_CreateToggleBtn_t)0x008bdb90;
static const fn_LG_InitPaths_t          lg_InitPaths           = (fn_LG_InitPaths_t)0x0041a840;
static const fn_LG_BuildPath_t          lg_BuildPath           = (fn_LG_BuildPath_t)0x00403c80;
static const fn_LG_LoadNifStream_t      lg_LoadNifStream       = (fn_LG_LoadNifStream_t)0x008b6130;
static const fn_LG_CalcPosByRatio_t     lg_CalcPosByRatio      = (fn_LG_CalcPosByRatio_t)0x00401bf0;

static const fn_ListDesc_AddPart_t      lg_ListDesc_AddPart    = (fn_ListDesc_AddPart_t)0x00451970;
static const fn_ListDesc_Finalize_t     lg_ListDesc_Finalize   = (fn_ListDesc_Finalize_t)0x004510d0;
static const fn_ListDesc_DestroyElems_t lg_ListDesc_Destroy    = (fn_ListDesc_DestroyElems_t)0x00453770;
static const fn_MsvcStr_Assign_t        lg_MsvcStr_Assign      = (fn_MsvcStr_Assign_t)0x004066f0;
static const fn_StrVec_PushBack_t       lg_StrVec_PushBack     = (fn_StrVec_PushBack_t)0x00406c20;
static const fn_Msvc_Delete_t           lg_Msvc_Delete         = (fn_Msvc_Delete_t)0x0079b653;

static const fn_CreateListBox_t         lg_CreateListBox       = (fn_CreateListBox_t)0x00450d80;
static const fn_ListBox_Clear_t         lg_ListBox_Clear       = (fn_ListBox_Clear_t)0x004514a0;
static const fn_ListBox_AddLine_t       lg_ListBox_AddLine     = (fn_ListBox_AddLine_t)0x004516f0;
static const fn_ListBox_SetLineColor_t  lg_ListBox_SetLineColor= (fn_ListBox_SetLineColor_t)0x0044f770;
static const fn_ListBox_SetParam_t      lg_ListBox_SetParam    = (fn_ListBox_SetParam_t)0x0044f890;
static const fn_ListBox_Update_t        lg_ListBox_Update      = (fn_ListBox_Update_t)0x0044fb90;

static const fn_CreateSlideBar_t        lg_CreateSlideBar      = (fn_CreateSlideBar_t)0x0044ed70;
static const fn_SlideBar_SetPos_t       lg_SlideBar_SetPos     = (fn_SlideBar_SetPos_t)0x0044e510;
static const fn_SlideBar_SetMaxRange_t  lg_SlideBar_SetMaxRange= (fn_SlideBar_SetMaxRange_t)0x0044e660;
static const fn_SlideBar_Scroll_t       lg_SlideBar_ScrollUp   = (fn_SlideBar_Scroll_t)0x0044e7f0;
static const fn_SlideBar_Scroll_t       lg_SlideBar_ScrollDown = (fn_SlideBar_Scroll_t)0x0044e830;

static const fn_Ni2DText_WrapLine_t     lg_Ni2DText_WrapLine   = (fn_Ni2DText_WrapLine_t)0x008c01c0;

static fn_LoginInputInit_t    g_OrigLoginInputInit    = NULL;
static fn_LoginInputUpdate_t  g_OrigLoginInputUpdate  = NULL;
static fn_LoginInputOnCmd_t   g_OrigLoginInputOnCmd   = NULL;
static fn_LoginServerCreate_t g_OrigLoginServerCreate = NULL;

typedef struct {
    uint32_t id;
    char     version[33];
    char     title[33];
    char*    content; // dynamically allocated: zero artificial truncation
} PatchlogEntry;

static PatchlogEntry* g_Entries     = NULL;
static int            g_EntryCount  = 0;
static int            g_CurEntryIdx = 0;
static int            g_NewsVisible = 1;

// Native UI widgets for PatchLogPreviewWin
static void* g_NewsAllWidgets[MAX_NEWS_WIDGETS] = {0};
static int   g_NewsWidgetCount  = 0;
static void* g_NewsTitleLabel   = NULL;
static void* g_NewsPageNumLabel = NULL; // Number01 ("1 / N")
static void* g_NewsListBox      = NULL; // Native PgWinList (0x00450d80)
static void* g_NewsSlideBar     = NULL; // Native SlideBar  (0x0044ed70)

static void TrackNewsWidget(void* w) {
    if (!w || g_NewsWidgetCount >= MAX_NEWS_WIDGETS) return;
    g_NewsAllWidgets[g_NewsWidgetCount++] = w;
}

static int LGGetWidth(void* w) {
    if (!w) return 0;
    void** vtbl = *(void***)w;
    typedef int (__thiscall *fn_GetInt_t)(void*);
    return ((fn_GetInt_t)vtbl[0x90 / 4])(w);
}

static int LGGetX(void* w) {
    if (!w) return 0;
    void** vtbl = *(void***)w;
    typedef int (__thiscall *fn_GetInt_t)(void*);
    return ((fn_GetInt_t)vtbl[0xa4 / 4])(w);
}

static int LGGetY(void* w) {
    if (!w) return 0;
    void** vtbl = *(void***)w;
    typedef int (__thiscall *fn_GetInt_t)(void*);
    return ((fn_GetInt_t)vtbl[0xa8 / 4])(w);
}

static void LGSetPos(void* w, int x, int y) {
    if (!w) return;
    void** vtbl = *(void***)w;
    typedef void (__thiscall *fn_SetPos_t)(void*, int, int);
    ((fn_SetPos_t)vtbl[0x134 / 4])(w, x, y);
}

static uint8_t LGHitTest(void* w, int mx, int my) {
    if (!w) return 0;
    void** vtbl = *(void***)w;
    typedef uint8_t (__thiscall *fn_HitTest_t)(void*, int, int);
    return ((fn_HitTest_t)vtbl[0x14c / 4])(w, mx, my);
}

static void LGSetVisible(void* w, int visible) {
    if (!w) return;
    void** vtbl = *(void***)w;
    typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
    ((fn_SetU32_t)vtbl[0x100 / 4])(w, visible ? 1 : 0);
    ((fn_SetU32_t)vtbl[0x0f0 / 4])(w, visible ? 1 : 0);
}

static void LGSetDrawOnly(void* w, int visible) {
    if (!w) return;
    void** vtbl = *(void***)w;
    typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
    ((fn_SetU32_t)vtbl[0x100 / 4])(w, visible ? 1 : 0);
    ((fn_SetU32_t)vtbl[0x0f0 / 4])(w, 0);
}

static void LGSetText(void* lbl, const char* text) {
    if (!lbl || !text) return;
    void** tv = *(void***)lbl;
    typedef void (__thiscall *fn_SetStr_t)(void*, const char*);
    ((fn_SetStr_t)tv[0x1d8 / 4])(lbl, text);
}

static void LGReleaseNi(void* obj) {
    if (!obj) return;
    volatile LONG* refPtr = (volatile LONG*)((char*)obj + 4);
    if (InterlockedDecrement(refPtr) == 0) {
        void** vtbl = *(void***)obj;
        typedef void (__thiscall *fn_Dtor_t)(void*, uint32_t);
        ((fn_Dtor_t)vtbl[0])(obj, 1);
    }
}

static void* LGCreateLabel(void* parent, int x, int y, int w, int h, int fontId, uint32_t align, const char* text) {
    void* font = lg_GetFont(fontId);
    void* lbl = lg_CreateText(x, y, w, h, font, parent, 0, 0);
    if (lbl) {
        void** tv = *(void***)lbl;
        typedef void (__thiscall *fn_SetU32_t)(void*, uint32_t);
        typedef void (__thiscall *fn_SetPtr_t)(void*, const void*);
        if (align != 0) {
            ((fn_SetU32_t)tv[0x1e8 / 4])(lbl, align);
        }
        ((fn_SetPtr_t)tv[0x1d4 / 4])(lbl, (const void*)0x00a5e780);
        ((fn_SetPtr_t)tv[0x1d8 / 4])(lbl, text ? text : "");
        LGSetDrawOnly(lbl, 1);
    }
    return lbl;
}

static void PushPartNodeName(void* part, const char* nodeName) {
    AstraMsvcString s;
    memset(&s, 0, sizeof(s));
    s.res = 0x0F;
    s.size = 0;
    s.u.buf[0] = '\0';
    lg_MsvcStr_Assign(&s, nodeName, (uint32_t)strlen(nodeName));
    lg_StrVec_PushBack((char*)part + 0x48, &s);
    if (s.res >= 0x10 && s.u.ptr) {
        lg_Msvc_Delete(s.u.ptr);
    }
}

static void FreePatchlogEntries(void) {
    if (g_Entries) {
        for (int i = 0; i < g_EntryCount; i++) {
            free(g_Entries[i].content);
        }
        free(g_Entries);
        g_Entries = NULL;
    }
    g_EntryCount = 0;
    g_CurEntryIdx = 0;
}

// Official Fiesta SHN decryption algorithm
static void DecryptSHN(uint8_t* buf, uint32_t len) {
    uint8_t key = (uint8_t)(len & 0xFF);
    for (int i = (int)len - 1; i >= 0; i--) {
        buf[i] ^= key;
        uint8_t tmp = (uint8_t)((i & 0x0F) + 0x55);
        tmp ^= (uint8_t)((i * 11) & 0xFF);
        tmp ^= key;
        tmp ^= 0xAA;
        key = tmp;
    }
}

// Loads ALL rows from official ressystem\Patchlog.shn (5 columns: ID, Version, Banner, Title, Content)
// Stored newest-first so page 1 shows the latest patch entry.
static void LoadPatchlogSHN(void) {
    FreePatchlogEntries();

    FILE* f = fopen("ressystem\\Patchlog.shn", "rb");
    if (!f) {
        XelionLog("[Login] Warning: ressystem\\Patchlog.shn not found");
        return;
    }

    fseek(f, 0, SEEK_END);
    long fileSize = ftell(f);
    fseek(f, 0, SEEK_SET);
    if (fileSize < 64) {
        fclose(f);
        return;
    }

    uint8_t* raw = (uint8_t*)malloc((size_t)fileSize);
    if (!raw) {
        fclose(f);
        return;
    }
    if (fread(raw, 1, (size_t)fileSize, f) != (size_t)fileSize) {
        free(raw);
        fclose(f);
        return;
    }
    fclose(f);

    // SHN header: [0..31] crypt header, [32..35] total file size, [36..fileSize] encrypted body
    uint32_t dataLen = (uint32_t)fileSize - 36u;
    if (dataLen < 16) {
        free(raw);
        return;
    }

    uint8_t* body = raw + 36;
    DecryptSHN(body, dataLen);

    uint32_t rows = 0, defLen = 0, cols = 0;
    memcpy(&rows,   body + 4,  4);
    memcpy(&defLen, body + 8,  4);
    memcpy(&cols,   body + 12, 4);
    (void)defLen;

    uint32_t off = 16u + cols * 56u;
    if (cols < 5 || rows == 0 || off >= dataLen) {
        free(raw);
        return;
    }

    PatchlogEntry* tmp = (PatchlogEntry*)calloc(rows, sizeof(PatchlogEntry));
    if (!tmp) {
        free(raw);
        return;
    }

    uint32_t parsed = 0;
    for (uint32_t r = 0; r < rows && off + 2 <= dataLen; r++) {
        uint16_t recLen = 0;
        memcpy(&recLen, body + off, 2);
        if (recLen < 103 || off + recLen > dataLen) break;

        const uint8_t* rec = body + off + 2;
        uint32_t recPayloadLen = recLen - 2;

        PatchlogEntry* e = &tmp[parsed++];
        memcpy(&e->id, rec, 4);
        memcpy(e->version, rec + 4, 32);
        e->version[32] = '\0';
        memcpy(e->title, rec + 68, 32);
        e->title[32] = '\0';

        uint32_t contentLen = (recPayloadLen > 100) ? (recPayloadLen - 100) : 0;
        e->content = (char*)malloc((size_t)contentLen + 1);
        if (e->content) {
            if (contentLen > 0) memcpy(e->content, rec + 100, contentLen);
            e->content[contentLen] = '\0';
        }

        off += recLen;
    }

    if (parsed > 0) {
        g_Entries = (PatchlogEntry*)calloc(parsed, sizeof(PatchlogEntry));
        if (g_Entries) {
            // Reverse order: newest patch first (index 0 = page 1)
            for (int i = (int)parsed - 1; i >= 0; i--) {
                g_Entries[g_EntryCount++] = tmp[i];
            }
        } else {
            for (uint32_t i = 0; i < parsed; i++) free(tmp[i].content);
        }
    }

    free(tmp);
    free(raw);
    XelionLog("[Login] Loaded %d entries from ressystem\\Patchlog.shn", g_EntryCount);
}

// Syncs native PgWinList scroll position with native SlideBar (exact 10.7.2 @ 0x004ad660 & Astra @ 0x00404bb0)
static void SyncListBoxWithSlideBar(void) {
    if (!g_NewsListBox) return;
    if (g_NewsSlideBar) {
        int maxScroll = *(int*)((char*)g_NewsListBox + 0x150);
        lg_SlideBar_SetMaxRange(g_NewsSlideBar, maxScroll);
        *(int*)((char*)g_NewsListBox + 0x158) = *(int*)((char*)g_NewsSlideBar + 0x12c);
    }
    lg_ListBox_Update(g_NewsListBox);
}

// Exact 10.7.2 @ 0x004adb12..0x004adb32: AddLine + SetLineColor(rowIdx, 255, 255, 255) (pure white)
static void AddNewsWhiteLine(const char* line) {
    if (!g_NewsListBox) return;
    uint32_t rowIdx = lg_ListBox_AddLine(g_NewsListBox, line ? line : "");
    lg_ListBox_SetLineColor(g_NewsListBox, rowIdx, 255, 255, 255);
}

// Wraps and appends full text into native PgWinList using AstraClient's native Ni2DText::WrapLine (0x008c01c0)
// Exact pattern from AstraClient @ 0x00405317..0x00405478 & 10.7.2 @ 0x004ad8df..0x004adb3a
static void PopulateListBoxText(const char* text) {
    if (!g_NewsListBox) return;

    lg_ListBox_Clear(g_NewsListBox);

    if (text && text[0]) {
        // Resolve native Ni2DText and pixel width from PgWinList row[0].col[0]
        void* ni2dText = NULL;
        int colWidth = 240;

        void** rowsBegin = *(void***)((char*)g_NewsListBox + 0x128);
        void** rowsEnd   = *(void***)((char*)g_NewsListBox + 0x12c);
        if (rowsBegin && rowsEnd > rowsBegin && rowsBegin[0]) {
            void* row0 = rowsBegin[0];
            void** colsBegin = *(void***)((char*)row0 + 0x14c);
            void** colsEnd   = *(void***)((char*)row0 + 0x150);
            if (colsBegin && colsEnd > colsBegin && colsBegin[0]) {
                void* col0 = colsBegin[0];
                void* inner = *(void**)((char*)col0 + 0x120);
                if (inner) ni2dText = *(void**)((char*)inner + 0x138);
                int w = LGGetWidth(col0);
                if (w > 20) colWidth = w - 10; // exact 10.7.2 @ 0x004ad9ae: width - 10
            }
        }

        const char* p = text;
        while (*p) {
            // Isolate one paragraph up to '\n' (handling '\r\n')
            const char* nl = strchr(p, '\n');
            size_t paraLen = nl ? (size_t)(nl - p) : strlen(p);
            size_t cleanLen = paraLen;
            while (cleanLen > 0 && p[cleanLen - 1] == '\r') cleanLen--;

            if (cleanLen == 0) {
                AddNewsWhiteLine("");
            } else {
                char* para = (char*)malloc(cleanLen + 1);
                if (para) {
                    memcpy(para, p, cleanLen);
                    para[cleanLen] = '\0';

                    const char* cur = para;
                    while (*cur) {
                        const char* next = NULL;
                        if (ni2dText) {
                            next = lg_Ni2DText_WrapLine(ni2dText, cur, colWidth, 1);
                        }
                        if (!next || next <= cur) {
                            // Remaining text fits on one line (or fallback)
                            AddNewsWhiteLine(cur);
                            break;
                        }
                        size_t chunkLen = (size_t)(next - cur);
                        char lineBuf[512];
                        if (chunkLen >= sizeof(lineBuf)) chunkLen = sizeof(lineBuf) - 1;
                        memcpy(lineBuf, cur, chunkLen);
                        lineBuf[chunkLen] = '\0';
                        // Trim trailing spaces/CR
                        while (chunkLen > 0 && (lineBuf[chunkLen - 1] == ' ' || lineBuf[chunkLen - 1] == '\r')) {
                            lineBuf[--chunkLen] = '\0';
                        }
                        AddNewsWhiteLine(lineBuf);
                        cur = next;
                        while (*cur == ' ') cur++;
                    }
                    free(para);
                }
            }

            if (!nl) break;
            p = nl + 1;
        }
    }

    lg_ListBox_SetParam(g_NewsListBox, 0);
    *(int*)((char*)g_NewsListBox + 0x158) = 0;
    lg_ListBox_Update(g_NewsListBox);

    if (g_NewsSlideBar) {
        int maxScroll = *(int*)((char*)g_NewsListBox + 0x150);
        lg_SlideBar_SetMaxRange(g_NewsSlideBar, maxScroll);
        lg_SlideBar_SetPos(g_NewsSlideBar, 0);
        *(int*)((char*)g_NewsListBox + 0x158) = *(int*)((char*)g_NewsSlideBar + 0x12c);
        lg_ListBox_Update(g_NewsListBox);
    }
}

static void RefreshNewsPageUI(void) {
    if (g_EntryCount <= 0 || !g_Entries) {
        if (g_NewsTitleLabel) LGSetText(g_NewsTitleLabel, "Patchlog");
        PopulateListBoxText("");
        if (g_NewsPageNumLabel) LGSetText(g_NewsPageNumLabel, "0 / 0");
        return;
    }

    if (g_CurEntryIdx < 0) g_CurEntryIdx = 0;
    if (g_CurEntryIdx >= g_EntryCount) g_CurEntryIdx = g_EntryCount - 1;

    const PatchlogEntry* e = &g_Entries[g_CurEntryIdx];
    if (g_NewsTitleLabel) {
        char titleBuf[80];
        if (e->version[0] && e->title[0]) {
            snprintf(titleBuf, sizeof(titleBuf), "%s - %s", e->version, e->title);
        } else if (e->title[0]) {
            snprintf(titleBuf, sizeof(titleBuf), "%s", e->title);
        } else {
            snprintf(titleBuf, sizeof(titleBuf), "Patch %s", e->version);
        }
        LGSetText(g_NewsTitleLabel, titleBuf);
    }

    PopulateListBoxText(e->content ? e->content : "");

    if (g_NewsPageNumLabel) {
        char numBuf[32];
        snprintf(numBuf, sizeof(numBuf), "%d / %d", g_CurEntryIdx + 1, g_EntryCount);
        LGSetText(g_NewsPageNumLabel, numBuf);
    }
}

static void SetNewsPanelVisible(int visible) {
    g_NewsVisible = visible ? 1 : 0;
    for (int i = 0; i < g_NewsWidgetCount; i++) {
        LGSetVisible(g_NewsAllWidgets[i], g_NewsVisible);
    }
}

static void AttachVersionLabel(void* parentPanel) {
    if (!parentPanel) return;

    // Read directly from AstraClient's own 0x0C65 GameVersionKey in memory (0x00975ec8) — zero hardcode!
    const char* exeVerKey = (const char*)ADDR_CLIENT_VERSION_KEY;
    char verStr[128];
    snprintf(verStr, sizeof(verStr), "Client Version %s", (exeVerKey && exeVerKey[0]) ? exeVerKey : "");

    // Exact 10.7.2 @ 0x0055b030: x=5, y=0, w=400, h=20, font=0
    int px = LGGetX(parentPanel);
    int py = LGGetY(parentPanel);
    LGCreateLabel(parentPanel, 5 - px, 4 - py, 400, 20, 0, 0, verStr);
    XelionLog("[Login] Attached version label '%s' (from 0x%08X) on panel=%p",
              verStr, (unsigned)ADDR_CLIENT_VERSION_KEY, parentPanel);
}

static void AttachLatestNewsPanel(void* parentPanel) {
    if (!parentPanel) return;

    g_NewsWidgetCount = 0;
    memset(g_NewsAllWidgets, 0, sizeof(g_NewsAllWidgets));
    g_NewsTitleLabel   = NULL;
    g_NewsPageNumLabel = NULL;
    g_NewsListBox      = NULL;
    g_NewsSlideBar     = NULL;
    g_NewsVisible      = 1;

    if (!*(uint8_t*)0x00a7e71c) {
        lg_InitPaths();
    }

    // Exact 10.7.2 @ 0x004acf31: Game\PatchlogEntry.nif
    const char* path = lg_BuildPath((const char*)0x00a7e510, "Game\\PatchlogEntry.nif");
    void* nif = NULL;
    lg_LoadNifStream(path, &nif, *(uint32_t*)0x00b597b0);
    if (!nif) {
        XelionLog("[Login] Warning: failed to load %s", path ? path : "(null)");
        return;
    }

    void* atlas04 = lg_GetUIAtlas(0x04);
    void* atlas13 = lg_GetUIAtlas(0x13);

    // Capture bounding rects BEFORE lg_LoadNifTex modifies node coordinates
    int fRectX = 0, fRectY = 0, fRectW = 0, fRectH = 0;
    lg_GetNodeRect(nif, "Frame", &fRectX, &fRectY, &fRectW, &fRectH);
    int totalW = fRectW;
    int totalH = fRectH;

    const char* boundNodes[] = { "Theme", "Panel01", "Panel02" };
    for (int i = 0; i < 3; i++) {
        int bx = 0, by = 0, bw = 0, bh = 0;
        if (lg_GetNodeRect(nif, boundNodes[i], &bx, &by, &bw, &bh)) {
            int right  = (bx - fRectX) + bw;
            int bottom = (by - fRectY) + bh;
            if (right  > totalW) totalW = right;
            if (bottom > totalH) totalH = bottom;
        }
    }

    int titleX = 0, titleY = 0, titleW = 200, titleH = 20;
    int hasTitle = lg_GetNodeRect(nif, "WinTitle", &titleX, &titleY, &titleW, &titleH);

    int num01X = 0, num01Y = 0, num01W = 40, num01H = 18;
    int hasNum01 = lg_GetNodeRect(nif, "Number01", &num01X, &num01Y, &num01W, &num01H);

    // 1. Frame (0x4acf86: uiAtlas = NULL)
    int fx = 0, fy = 0;
    void* frameTex = lg_LoadNifTex(nif, "Frame", &fx, &fy, NULL);
    if (!frameTex) {
        LGReleaseNi(nif);
        return;
    }

    // Exact 10.7.2 @ 0x004ad524..0x004ad550: CalcPosByRatio(screenW, screenH, totalW, totalH, 0.0f, 0.95f)
    int screenW = *(int*)0x00a77a04;
    int screenH = *(int*)0x00a77a08;
    if (screenW < 640) screenW = 1024;
    if (screenH < 480) screenH = 768;

    int targetX = 0, targetY = 0;
    lg_CalcPosByRatio(screenW, screenH, totalW, totalH, 0.0f, 0.95f, &targetX, &targetY);

    int px = LGGetX(parentPanel);
    int py = LGGetY(parentPanel);
    int offX = targetX - px;
    int offY = targetY - py;

    TrackNewsWidget(lg_CreateStaticImg(offX, offY, frameTex, parentPanel, 0, 0));

    // 2. Theme (0x4acfc6: uiAtlas = atlas13)
    {
        int nx = 0, ny = 0;
        void* tex = lg_LoadNifTex(nif, "Theme", &nx, &ny, atlas13);
        if (tex) TrackNewsWidget(lg_CreateStaticImg(offX + (nx - fx), offY + (ny - fy), tex, parentPanel, 0, 0));
    }

    // 3. ClsNor / ClsClick / ClsOver (0x4ad027: Nor -> Click -> Over)
    {
        int cx = 0, cy = 0;
        void* clsTex = lg_LoadNifTex(nif, "ClsNor", &cx, &cy, atlas04);
        if (clsTex) {
            lg_AddNifTex(clsTex, nif, "ClsClick");
            lg_AddNifTex(clsTex, nif, "ClsOver");
            TrackNewsWidget(lg_CreateToggleBtn(offX + (cx - fx), offY + (cy - fy), clsTex, parentPanel, CMD_ID_NEWS_CLOSE, 0, 0));
        }
    }

    // 4. Panel01 & Panel02 (0x4ad079, 0x4ad0a9: uiAtlas = atlas04)
    {
        const char* pNodes[2] = { "Panel01", "Panel02" };
        for (int i = 0; i < 2; i++) {
            int nx = 0, ny = 0;
            void* tex = lg_LoadNifTex(nif, pNodes[i], &nx, &ny, atlas04);
            if (tex) TrackNewsWidget(lg_CreateStaticImg(offX + (nx - fx), offY + (ny - fy), tex, parentPanel, 0, 0));
        }
    }

    // 5. WinTitle (0x4ad153: font=7, align=5)
    if (hasTitle) {
        g_NewsTitleLabel = LGCreateLabel(parentPanel, offX + (titleX - fx), offY + (titleY - fy), titleW, titleH, 7, 5, "");
        TrackNewsWidget(g_NewsTitleLabel);
    }

    // 6. Number (0x4ad1e4: StaticImg) + Number01 (0x4ad219: font=7, align=5)
    {
        int nx = 0, ny = 0;
        void* numTex = lg_LoadNifTex(nif, "Number", &nx, &ny, atlas04);
        if (numTex) TrackNewsWidget(lg_CreateStaticImg(offX + (nx - fx), offY + (ny - fy), numTex, parentPanel, 0, 0));
    }
    if (hasNum01) {
        g_NewsPageNumLabel = LGCreateLabel(parentPanel, offX + (num01X - fx), offY + (num01Y - fy), num01W, num01H, 7, 5, "1 / 1");
        TrackNewsWidget(g_NewsPageNumLabel);
    }

    // 7. Native PgWinList (TextBox) — exact 10.7.2 @ 0x004ad2c0..0x004ad3f2 & AstraClient @ 0x00405ca1..0x00405e38
    {
        AstraListDesc desc;
        memset(&desc, 0, sizeof(desc));

        // Part 1: row bar (ColumnBarNor + ColumnBarOver)
        void* part1 = lg_ListDesc_AddPart(&desc, 1);
        if (part1) {
            *(uint32_t*)part1 = 1;
            *(void**)((char*)part1 + 4) = nif;
            PushPartNodeName(part1, "ColumnBarNor");
            PushPartNodeName(part1, "ColumnBarOver");
        }

        // Part 2: text column (Column01)
        void* part2 = lg_ListDesc_AddPart(&desc, 2);
        if (part2) {
            *(uint32_t*)part2 = 2;
            *(void**)((char*)part2 + 4) = nif;
            PushPartNodeName(part2, "Column01");
        }

        // Exact 10.7.2 @ 0x004ad384: padX = 3, padY = 0
        desc.padX = 3;
        desc.padY = 0;
        lg_ListDesc_Finalize(&desc, 0);

        int tbx = 0, tby = 0;
        void* tbTex = lg_LoadNifTex(nif, "TextBox", &tbx, &tby, atlas04);
        if (!tbTex) tbTex = lg_LoadNifTex(nif, "TextBox", &tbx, &tby, NULL);
        if (tbTex) {
            g_NewsListBox = lg_CreateListBox(offX + (tbx - fx), offY + (tby - fy), tbTex, parentPanel, &desc, 0, 0);
            if (g_NewsListBox) {
                // Disable selection highlight on hover/click (AstraClient @ 0x00405e14)
                *((uint8_t*)g_NewsListBox + 0x15c) = 0;
                lg_ListBox_SetParam(g_NewsListBox, 0);
                lg_ListBox_Update(g_NewsListBox);
                TrackNewsWidget(g_NewsListBox);
            }
        }

        // Clean up AstraListDesc vector using AstraClient's own allocator (0x00405f73..0x00405fa5)
        if (desc.vecBegin) {
            lg_ListDesc_Destroy(desc.vecBegin, desc.vecEnd, &desc.allocPad, 0);
            lg_Msvc_Delete(desc.vecBegin);
        }
    }

    // 8. Native SlideBar — exact 10.7.2 @ 0x004ad3f3..0x004ad446 & AstraClient @ 0x00405e40..0x00405f04
    {
        int mx = 0, my = 0;
        void* midTex = lg_LoadNifTex(nif, "SlideBar_SlideBtnMiddle", &mx, &my, NULL);
        if (midTex) {
            g_NewsSlideBar = lg_CreateSlideBar(nif, "SlideBar", "SlideBar_UpBtn", "SlideBar_DnBtn", midTex, 0, parentPanel);
            if (g_NewsSlideBar) {
                *(uint32_t*)((char*)g_NewsSlideBar + 0x138) = CMD_ID_NEWS_SLIDEBAR; // parent OnCommand ID
                *(uint32_t*)((char*)g_NewsSlideBar + 0x130) = 1;                    // vertical orientation
                // CreateSlideBar places children at raw NIF coords inside SlideBar (0,0);
                // shift SlideBar by (offX - fx, offY - fy) to align pixel-perfectly with PatchlogEntry Frame.
                LGSetPos(g_NewsSlideBar, offX - fx, offY - fy);
                TrackNewsWidget(g_NewsSlideBar);
            }
        }
    }

    // 9. PrePageNor/Click/Over & NextPageNor/Click/Over (0x4ad466..0x4ad506: Nor -> Click -> Over)
    {
        int prx = 0, pry = 0;
        void* prevTex = lg_LoadNifTex(nif, "PrePageNor", &prx, &pry, NULL);
        if (prevTex) {
            lg_AddNifTex(prevTex, nif, "PrePageClick");
            lg_AddNifTex(prevTex, nif, "PrePageOver");
            TrackNewsWidget(lg_CreateToggleBtn(offX + (prx - fx), offY + (pry - fy), prevTex, parentPanel, CMD_ID_NEWS_PREV, 0, 0));
        }
        int nxx = 0, nxy = 0;
        void* nextTex = lg_LoadNifTex(nif, "NextPageNor", &nxx, &nxy, NULL);
        if (nextTex) {
            lg_AddNifTex(nextTex, nif, "NextPageClick");
            lg_AddNifTex(nextTex, nif, "NextPageOver");
            TrackNewsWidget(lg_CreateToggleBtn(offX + (nxx - fx), offY + (nxy - fy), nextTex, parentPanel, CMD_ID_NEWS_NEXT, 0, 0));
        }
    }

    LGReleaseNi(nif);
    LoadPatchlogSHN();
    RefreshNewsPageUI();

    int visRows = g_NewsListBox ? *(int*)((char*)g_NewsListBox + 0x14c) : 0;
    int maxScr  = g_NewsListBox ? *(int*)((char*)g_NewsListBox + 0x150) : 0;
    XelionLog("[Login] Native PatchLogPreviewWin: scr=(%d,%d) total=(%d,%d) target=(%d,%d) lb=%p sb=%p rows=%d maxScr=%d entries=%d",
              screenW, screenH, totalW, totalH, targetX, targetY,
              g_NewsListBox, g_NewsSlideBar, visRows, maxScr, g_EntryCount);
}

static uint8_t __thiscall Hook_LoginInputInit(void* panel, void* scene) {
    uint8_t ok = g_OrigLoginInputInit(panel, scene);
    if (ok) {
        AttachVersionLabel(panel);
        AttachLatestNewsPanel(panel);
    }
    return ok;
}

// Native mouse wheel handling (exact AstraClient CharCreateDescritWin::Update @ 0x00404be0..0x00404c2a)
static void __thiscall Hook_LoginInputUpdate(void* panel, float dt) {
    g_OrigLoginInputUpdate(panel, dt);

    if (g_NewsVisible && g_NewsListBox && g_NewsSlideBar) {
        int wheelDelta = *(int*)ADDR_MOUSE_WHEEL;
        if (wheelDelta != 0) {
            int mx = *(int*)ADDR_MOUSE_X;
            int my = *(int*)ADDR_MOUSE_Y;
            void* sbTrack = *(void**)((char*)g_NewsSlideBar + 0x120);
            if (LGHitTest(g_NewsListBox, mx, my) || (sbTrack && LGHitTest(sbTrack, mx, my))) {
                if (wheelDelta > 0) {
                    lg_SlideBar_ScrollUp(g_NewsSlideBar);
                } else {
                    lg_SlideBar_ScrollDown(g_NewsSlideBar);
                }
            }
        }
    }
}

static void __thiscall Hook_LoginInputOnCmd(void* panel, uint32_t cmdId, uint32_t param) {
    if (cmdId == CMD_ID_NEWS_CLOSE) {
        SetNewsPanelVisible(0);
        return;
    }
    if (cmdId == CMD_ID_NEWS_PREV) {
        if (g_EntryCount > 1) {
            if (g_NewsSlideBar) lg_SlideBar_SetPos(g_NewsSlideBar, 0);
            g_CurEntryIdx = (g_CurEntryIdx - 1 + g_EntryCount) % g_EntryCount;
            RefreshNewsPageUI();
        }
        return;
    }
    if (cmdId == CMD_ID_NEWS_NEXT) {
        if (g_EntryCount > 1) {
            if (g_NewsSlideBar) lg_SlideBar_SetPos(g_NewsSlideBar, 0);
            g_CurEntryIdx = (g_CurEntryIdx + 1) % g_EntryCount;
            RefreshNewsPageUI();
        }
        return;
    }
    if (cmdId == CMD_ID_NEWS_SLIDEBAR) {
        SyncListBoxWithSlideBar();
        return;
    }
    g_OrigLoginInputOnCmd(panel, cmdId, param);
}

static uint8_t __thiscall Hook_LoginServerCreate(void* panel, void* scene) {
    uint8_t ok = g_OrigLoginServerCreate(panel, scene);
    if (ok) {
        AttachVersionLabel(panel);
    }
    return ok;
}

void PatchLogin_Install(void) {
    if (*(uint8_t*)0x00473470 != 0x55 ||
        *(uint8_t*)0x00473620 != 0x56 ||
        *(uint8_t*)0x004736d0 != 0x55 ||
        *(uint8_t*)0x004740e0 != 0x55) {
        XelionLog("[Login] Binary signature mismatch, skipping module.");
        return;
    }
    g_OrigLoginInputInit = (fn_LoginInputInit_t)XelionInstallDetour(
        0x00473470, (void*)Hook_LoginInputInit, 6);
    g_OrigLoginInputUpdate = (fn_LoginInputUpdate_t)XelionInstallDetour(
        0x00473620, (void*)Hook_LoginInputUpdate, 9);
    g_OrigLoginInputOnCmd = (fn_LoginInputOnCmd_t)XelionInstallDetour(
        0x004736d0, (void*)Hook_LoginInputOnCmd, 8);
    g_OrigLoginServerCreate = (fn_LoginServerCreate_t)XelionInstallDetour(
        0x004740e0, (void*)Hook_LoginServerCreate, 5);
    XelionLog("[Login] Installed hooks inputInit=%p inputUpdate=%p inputCmd=%p srvListCreate=%p",
              (void*)g_OrigLoginInputInit, (void*)g_OrigLoginInputUpdate,
              (void*)g_OrigLoginInputOnCmd, (void*)g_OrigLoginServerCreate);
}
