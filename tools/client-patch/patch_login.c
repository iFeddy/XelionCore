// Login Screen Enhancements (10.7.2/Fiesta.exe exact parity)
// Targets AstraClient Fiesta.exe (ImageBase 0x00400000, non-ASLR):
//   1. Top-left "Client Version" label on all login screens (LoginInputPanel + LoginServerList),
//      matching 10.7.2/Fiesta.exe @ 0x0055b030 (reads clientversion.txt, fallback "Client Version 10.7.2").
//   2. PatchLogPreviewWin (Game\PatchlogEntry.nif) replicating 10.7.2/Fiesta.exe @ 0x004acf20..0x004ad560:
//      - Exact atlases: Frame(NULL), Theme(0x13), Cls/Panel01/Panel02/Number(0x04), PrePage/NextPage(0x1d)
//      - Exact nodes: Frame, Theme, ClsNor/Click/Over, Panel01, Panel02, WinTitle(font 7, align 5),
//        Number(StaticImg), Number01(font 7, align 5, "1 / N"), TextBox, SlideBar, PrePage, NextPage
//      - Exact 10.7.2 positioning: CalcPosByRatio(screenW, screenH, totalW, totalH, 0.0f, 0.95f)

#include "patch_common.h"
#include <stdio.h>
#include <string.h>

#define MAX_NEWS_PAGES      8
#define MAX_NEWS_LINES      12
#define MAX_NEWS_WIDGETS    48

#define CMD_ID_NEWS_CLOSE   0x1F0
#define CMD_ID_NEWS_PREV    0x1F1
#define CMD_ID_NEWS_NEXT    0x1F2

// CP1252 Spanish strings
#define STR_NEWS_TITLE      "\xDAltimas noticias"
#define STR_DEFAULT_VER     "Client Version 10.7.2"

// AstraClient function pointers (verified @ ImageBase 0x00400000)
typedef void*   (__cdecl    *fn_LG_GetUIAtlas_t)(int atlasId);
typedef void*   (__cdecl    *fn_LG_LoadNifTex_t)(void* nif, const char* nodeName, int* outX, int* outY, void* uiAtlas);
typedef void    (__thiscall *fn_LG_AddNifTex_t)(void* texObj, void* nif, const char* nodeName);
typedef uint8_t (__cdecl    *fn_LG_GetNodeRect_t)(void* nif, const char* nodeName, int* outX, int* outY, int* outW, int* outH);
typedef void*   (__cdecl    *fn_LG_GetFont_t)(int fontId);
typedef void*   (__cdecl    *fn_LG_CreateText_t)(int x, int y, int w, int h, void* font, void* parentWnd, int z1, int z2);
typedef void*   (__cdecl    *fn_LG_CreateStaticImg_t)(int x, int y, void* texObj, void* parentWnd, int z1, int z2);
typedef void*   (__cdecl    *fn_LG_CreateToggleBtn_t)(int x, int y, void* texObj, void* parentWnd, int cmdId, int z1, int z2);
typedef void    (__cdecl    *fn_LG_InitPaths_t)(void);
typedef char*   (__cdecl    *fn_LG_BuildPath_t)(const char* dir, const char* file);
typedef void    (__cdecl    *fn_LG_LoadNifStream_t)(const char* path, void** outNode, uint32_t loadArg);
typedef void    (__cdecl    *fn_LG_CalcPosByRatio_t)(int scrW, int scrH, int winW, int winH, float rx, float ry, int* outX, int* outY);

typedef uint8_t (__thiscall *fn_LoginInputInit_t)(void* panel, void* scene);
typedef void    (__thiscall *fn_LoginInputOnCmd_t)(void* panel, uint32_t cmdId, uint32_t param);
typedef uint8_t (__thiscall *fn_LoginServerCreate_t)(void* panel, void* scene);

static const fn_LG_GetUIAtlas_t      lg_GetUIAtlas      = (fn_LG_GetUIAtlas_t)0x004291d0;
static const fn_LG_LoadNifTex_t      lg_LoadNifTex      = (fn_LG_LoadNifTex_t)0x008babc0;
static const fn_LG_AddNifTex_t       lg_AddNifTex       = (fn_LG_AddNifTex_t)0x008bb0d0;
static const fn_LG_GetNodeRect_t     lg_GetNodeRect     = (fn_LG_GetNodeRect_t)0x008b6c60;
static const fn_LG_GetFont_t         lg_GetFont         = (fn_LG_GetFont_t)0x0041b480;
static const fn_LG_CreateText_t      lg_CreateText      = (fn_LG_CreateText_t)0x008b44a0;
static const fn_LG_CreateStaticImg_t lg_CreateStaticImg = (fn_LG_CreateStaticImg_t)0x008b3930;
static const fn_LG_CreateToggleBtn_t lg_CreateToggleBtn = (fn_LG_CreateToggleBtn_t)0x008bdb90;
static const fn_LG_InitPaths_t       lg_InitPaths       = (fn_LG_InitPaths_t)0x0041a840;
static const fn_LG_BuildPath_t       lg_BuildPath       = (fn_LG_BuildPath_t)0x00403c80;
static const fn_LG_LoadNifStream_t   lg_LoadNifStream   = (fn_LG_LoadNifStream_t)0x008b6130;
static const fn_LG_CalcPosByRatio_t  lg_CalcPosByRatio  = (fn_LG_CalcPosByRatio_t)0x00401bf0;

static fn_LoginInputInit_t    g_OrigLoginInputInit    = NULL;
static fn_LoginInputOnCmd_t   g_OrigLoginInputOnCmd   = NULL;
static fn_LoginServerCreate_t g_OrigLoginServerCreate = NULL;

typedef struct {
    char lines[MAX_NEWS_LINES][96];
    int  lineCount;
} NewsPage;

static NewsPage g_NewsPages[MAX_NEWS_PAGES];
static int      g_NewsPageCount = 0;
static int      g_NewsCurPage = 0;
static int      g_NewsVisible = 1;

static void* g_NewsAllWidgets[MAX_NEWS_WIDGETS] = {0};
static int   g_NewsWidgetCount = 0;
static void* g_NewsLineLabels[MAX_NEWS_LINES] = {0};
static int   g_NewsMaxLines = 0;
static void* g_NewsPageNumLabel = NULL; // Number01 ("1 / 3")

static void TrackNewsWidget(void* w) {
    if (!w || g_NewsWidgetCount >= MAX_NEWS_WIDGETS) return;
    g_NewsAllWidgets[g_NewsWidgetCount++] = w;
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

static void ReadVersionString(char* out, size_t outSize) {
    snprintf(out, outSize, "%s", STR_DEFAULT_VER);
    FILE* f = fopen("clientversion.txt", "rb");
    if (!f) return;
    char buf[128] = {0};
    if (fgets(buf, sizeof(buf) - 1, f)) {
        size_t len = strlen(buf);
        while (len > 0 && (buf[len - 1] == '\r' || buf[len - 1] == '\n' || buf[len - 1] == ' ')) {
            buf[--len] = '\0';
        }
        if (len > 0) {
            snprintf(out, outSize, "%s", buf);
        }
    }
    fclose(f);
}

static void LoadNewsPages(void) {
    memset(g_NewsPages, 0, sizeof(g_NewsPages));
    g_NewsPageCount = 0;
    g_NewsCurPage = 0;

    FILE* f = fopen("news.txt", "rb");
    if (f) {
        int cur = 0;
        char buf[256];
        while (fgets(buf, sizeof(buf) - 1, f) && cur < MAX_NEWS_PAGES) {
            size_t len = strlen(buf);
            while (len > 0 && (buf[len - 1] == '\r' || buf[len - 1] == '\n')) {
                buf[--len] = '\0';
            }
            if (strncmp(buf, "---", 3) == 0) {
                if (g_NewsPages[cur].lineCount > 0 && cur + 1 < MAX_NEWS_PAGES) {
                    cur++;
                }
                continue;
            }
            if (g_NewsPages[cur].lineCount < MAX_NEWS_LINES) {
                snprintf(g_NewsPages[cur].lines[g_NewsPages[cur].lineCount++], 96, "%s", buf);
            }
        }
        fclose(f);
        g_NewsPageCount = (g_NewsPages[cur].lineCount > 0) ? (cur + 1) : cur;
        if (g_NewsPageCount > 0) return;
    }

    const char* p0[] = {
        "[1/3] Bienvenido a Xelion Online!",
        "",
        "- Mapas, loadings y minimapas 10.7.2.",
        "- Interfaz de login oficial restaurada.",
        "- Usa las flechas para ver mas noticias."
    };
    const char* p1[] = {
        "[2/3] Nuevos Sistemas de Inventario",
        "",
        "- Panel de estilos (slots 31..44) y",
        "  talisman Omamori activos.",
        "- Inventario de vacios (288 espacios)."
    };
    const char* p2[] = {
        "[3/3] Buzon de Correo y Personalizacion",
        "",
        "- Nuevo buzon de correo en el inventario.",
        "- Edita news.txt (separando con ---) y",
        "  clientversion.txt sin recompilar."
    };

    const char** allPages[3] = { p0, p1, p2 };
    int counts[3] = { 5, 5, 5 };
    g_NewsPageCount = 3;
    for (int p = 0; p < 3; p++) {
        g_NewsPages[p].lineCount = counts[p];
        for (int i = 0; i < counts[p]; i++) {
            snprintf(g_NewsPages[p].lines[i], 96, "%s", allPages[p][i]);
        }
    }
}

static void RefreshNewsPageUI(void) {
    if (g_NewsPageCount <= 0) return;
    if (g_NewsCurPage < 0) g_NewsCurPage = 0;
    if (g_NewsCurPage >= g_NewsPageCount) g_NewsCurPage = g_NewsPageCount - 1;

    NewsPage* pg = &g_NewsPages[g_NewsCurPage];
    for (int i = 0; i < g_NewsMaxLines; i++) {
        if (!g_NewsLineLabels[i]) continue;
        LGSetText(g_NewsLineLabels[i], (i < pg->lineCount) ? pg->lines[i] : "");
    }

    if (g_NewsPageNumLabel) {
        char numBuf[32];
        snprintf(numBuf, sizeof(numBuf), "%d / %d", g_NewsCurPage + 1, g_NewsPageCount);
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
    char verStr[128];
    ReadVersionString(verStr, sizeof(verStr));

    // Exact 10.7.2 @ 0x0055b030: x=5, y=0, w=400, h=20, font=0
    int px = LGGetX(parentPanel);
    int py = LGGetY(parentPanel);
    LGCreateLabel(parentPanel, 5 - px, 4 - py, 400, 20, 0, 0, verStr);
    XelionLog("[Login] Attached version label '%s' on panel=%p (panelPos=%d,%d)", verStr, parentPanel, px, py);
}

static void AttachLatestNewsPanel(void* parentPanel) {
    if (!parentPanel) return;

    g_NewsWidgetCount = 0;
    memset(g_NewsAllWidgets, 0, sizeof(g_NewsAllWidgets));
    memset(g_NewsLineLabels, 0, sizeof(g_NewsLineLabels));
    g_NewsMaxLines = 0;
    g_NewsPageNumLabel = NULL;
    g_NewsVisible = 1;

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

    // Exact 10.7.2 atlases: 0x04 (Cls/Panel01/Panel02/Number), 0x13 (Theme).
    // PrePage/NextPage use NULL so AstraClient reads their embedded Maininterface_4 textures from PatchlogEntry.nif.
    void* atlas04 = lg_GetUIAtlas(0x04);
    void* atlas13 = lg_GetUIAtlas(0x13);

    // Capture rects BEFORE lg_LoadNifTex zeroes node coordinates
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

    int tbX = 0, tbY = 0, tbW = 260, tbH = 180;
    int hasTextBox = lg_GetNodeRect(nif, "TextBox", &tbX, &tbY, &tbW, &tbH);

    // 1. Frame (0x4acf86: uiAtlas = NULL)
    int fx = 0, fy = 0;
    void* frameTex = lg_LoadNifTex(nif, "Frame", &fx, &fy, NULL);
    if (!frameTex) {
        LGReleaseNi(nif);
        return;
    }

    // Exact 10.7.2 @ 0x004ad524..0x004ad550 positioning using AstraClient CalcPosByRatio (0x00401bf0):
    //   ratioX = 0.0f (0x00000000), ratioY = 0.95f (0x3f733333)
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

    // 3. ClsNor / ClsClick / ClsOver (0x4ad027: exact order Nor -> Click -> Over)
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

    // 5. WinTitle (0x4ad153: font=7, align=5 center-middle)
    if (hasTitle) {
        TrackNewsWidget(LGCreateLabel(parentPanel, offX + (titleX - fx), offY + (titleY - fy), titleW, titleH, 7, 5, STR_NEWS_TITLE));
    }

    // 6. Number (0x4ad1e4: StaticImg background box with atlas04) + Number01 (0x4ad219: font=7, align=5)
    {
        int nx = 0, ny = 0;
        void* numTex = lg_LoadNifTex(nif, "Number", &nx, &ny, atlas04);
        if (numTex) TrackNewsWidget(lg_CreateStaticImg(offX + (nx - fx), offY + (ny - fy), numTex, parentPanel, 0, 0));
    }
    if (hasNum01) {
        g_NewsPageNumLabel = LGCreateLabel(parentPanel, offX + (num01X - fx), offY + (num01Y - fy), num01W, num01H, 7, 5, "1 / 3");
        TrackNewsWidget(g_NewsPageNumLabel);
    }

    // 7. SlideBar graphics (0x4ad3fc..0x4ad41f)
    {
        const char* sbNodes[4] = { "SlideBar", "SlideBar_UpBtnNor", "SlideBar_DnBtnNor", "SlideBar_SlideBtnMiddle" };
        for (int i = 0; i < 4; i++) {
            int nx = 0, ny = 0;
            void* tex = lg_LoadNifTex(nif, sbNodes[i], &nx, &ny, NULL);
            if (tex) TrackNewsWidget(lg_CreateStaticImg(offX + (nx - fx), offY + (ny - fy), tex, parentPanel, 0, 0));
        }
    }

    // 8. PrePageNor/Click/Over & NextPageNor/Click/Over (0x4ad466..0x4ad506: exact order Nor -> Click -> Over)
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

    // 9. TextBox news lines (0x4ad3a3)
    if (hasTextBox) {
        int baseX = offX + (tbX - fx) + 6;
        int baseY = offY + (tbY - fy) + 6;
        int lineH = 16;
        g_NewsMaxLines = (tbH - 12) / lineH;
        if (g_NewsMaxLines > MAX_NEWS_LINES) g_NewsMaxLines = MAX_NEWS_LINES;
        if (g_NewsMaxLines < 1) g_NewsMaxLines = 1;
        for (int i = 0; i < g_NewsMaxLines; i++) {
            g_NewsLineLabels[i] = LGCreateLabel(parentPanel, baseX, baseY + i * lineH, tbW - 12, lineH, 2, 0, "");
            TrackNewsWidget(g_NewsLineLabels[i]);
        }
    }

    LGReleaseNi(nif);
    LoadNewsPages();
    RefreshNewsPageUI();
    XelionLog("[Login] PatchLogPreviewWin: scr=(%d,%d) fRect=(%d,%d,%d,%d) total=(%d,%d) target=(%d,%d) widgets=%d",
              screenW, screenH, fRectX, fRectY, fRectW, fRectH, totalW, totalH, targetX, targetY, g_NewsWidgetCount);
}

static uint8_t __thiscall Hook_LoginInputInit(void* panel, void* scene) {
    uint8_t ok = g_OrigLoginInputInit(panel, scene);
    if (ok) {
        AttachVersionLabel(panel);
        AttachLatestNewsPanel(panel);
    }
    return ok;
}

static void __thiscall Hook_LoginInputOnCmd(void* panel, uint32_t cmdId, uint32_t param) {
    if (cmdId == CMD_ID_NEWS_CLOSE) {
        SetNewsPanelVisible(0);
        return;
    }
    if (cmdId == CMD_ID_NEWS_PREV) {
        if (g_NewsPageCount > 1) {
            g_NewsCurPage = (g_NewsCurPage - 1 + g_NewsPageCount) % g_NewsPageCount;
            RefreshNewsPageUI();
        }
        return;
    }
    if (cmdId == CMD_ID_NEWS_NEXT) {
        if (g_NewsPageCount > 1) {
            g_NewsCurPage = (g_NewsCurPage + 1) % g_NewsPageCount;
            RefreshNewsPageUI();
        }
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
    if (*(uint8_t*)0x00473470 != 0x55 || *(uint8_t*)0x004736d0 != 0x55 || *(uint8_t*)0x004740e0 != 0x55) {
        XelionLog("[Login] Binary signature mismatch, skipping module.");
        return;
    }
    g_OrigLoginInputInit = (fn_LoginInputInit_t)XelionInstallDetour(
        0x00473470, (void*)Hook_LoginInputInit, 6);
    g_OrigLoginInputOnCmd = (fn_LoginInputOnCmd_t)XelionInstallDetour(
        0x004736d0, (void*)Hook_LoginInputOnCmd, 8);
    g_OrigLoginServerCreate = (fn_LoginServerCreate_t)XelionInstallDetour(
        0x004740e0, (void*)Hook_LoginServerCreate, 5);
    XelionLog("[Login] Installed hooks inputInit=%p inputCmd=%p srvListCreate=%p",
              (void*)g_OrigLoginInputInit, (void*)g_OrigLoginInputOnCmd, (void*)g_OrigLoginServerCreate);
}
