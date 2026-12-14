// Module: patch_loading.c
// Purpose: Hooks Fiesta.exe startup loading screen (sub_45a430 @ 0x0045A430) and
//          KERNEL32 CreateFileA while loading is active to render a modern HUD strip
//          (bottom-left: asset being loaded, bottom-right: percentage) and self-calibrate:
//            - First run (no rescore\loading.cache): uses the client's official stage
//              percentages (10/20/70/90/100) while displaying real loaded files and
//              counting total assets; saves total to rescore\loading.cache at 100%.
//            - Subsequent runs (rescore\loading.cache present): computes real linear
//              progress (10% -> 99% -> 100%) from cached total and updates BOTH the
//              native blue ProgressBar.tga and the bottom-right % in 1:1 sync, then
//              refreshes rescore\loading.cache at 100% so it stays self-calibrated.

#include "patch_common.h"
#include <stdio.h>
#include <string.h>

typedef void (__thiscall *PFN_DrawLoading)(void* app, const char* bgPath, const char* barPath, int percent);

typedef HANDLE (WINAPI *PFN_CreateFileA)(
    LPCSTR lpFileName, DWORD dwDesiredAccess, DWORD dwShareMode,
    LPSECURITY_ATTRIBUTES lpSecurityAttributes, DWORD dwCreationDisposition,
    DWORD dwFlagsAndAttributes, HANDLE hTemplateFile);

static PFN_DrawLoading g_origDrawLoading = NULL;
static PFN_CreateFileA g_origCreateFileA = NULL;

static const char* const kCacheRelPath = "rescore\\loading.cache";

static volatile LONG g_loadingActive = 0;
static volatile LONG g_inDrawLoading = 0;
static DWORD g_mainThreadId          = 0;

static void* g_savedApp      = NULL;
static char  g_savedBg[260]  = "";
static char  g_savedBar[260] = "";

static int   g_cachedTotal   = 0; // 0 = uncalibrated (first run), >0 = calibrated from loading.cache
static int   g_stagePct      = 0;
static int   g_displayPct    = 0;
static int   g_lastBarPct    = 0;
static int   g_totalFiles    = 0;
static DWORD g_lastDrawTick  = 0;
static char  g_lastFile[128] = "";
static char  g_curStatus[160] = "";

static HWND  g_overlayHwnd   = NULL;
static int   g_overlayW      = 0;
static int   g_overlayH      = 38;
static int   g_classReg      = 0;

static int BuildCachePathA(char* outBuf, size_t outCap) {
    DWORD len = GetModuleFileNameA(NULL, outBuf, (DWORD)outCap);
    if (len == 0 || len >= outCap) return 0;

    char* slash = strrchr(outBuf, '\\');
    if (!slash) slash = strrchr(outBuf, '/');
    if (slash) {
        slash[1] = '\0';
    } else {
        outBuf[0] = '\0';
    }

    if (strlen(outBuf) + strlen(kCacheRelPath) + 1 >= outCap) return 0;
    strcat(outBuf, kCacheRelPath);
    return 1;
}

static int LoadCachedTotal(void) {
    char path[MAX_PATH];
    if (!BuildCachePathA(path, sizeof(path))) return 0;

    HANDLE hf = g_origCreateFileA
        ? g_origCreateFileA(path, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL)
        : CreateFileA(path, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    if (hf == INVALID_HANDLE_VALUE) return 0;

    int32_t val = 0;
    DWORD readBytes = 0;
    BOOL ok = ReadFile(hf, &val, sizeof(val), &readBytes, NULL);
    CloseHandle(hf);

    if (!ok || readBytes != sizeof(val) || val < 100 || val > 1000000) return 0;
    return (int)val;
}

static void SaveCachedTotal(int total) {
    if (total < 100 || total > 1000000) return;

    char path[MAX_PATH];
    if (!BuildCachePathA(path, sizeof(path))) return;

    // Ensure rescore directory exists
    char dirPath[MAX_PATH];
    strncpy(dirPath, path, sizeof(dirPath) - 1);
    dirPath[sizeof(dirPath) - 1] = '\0';
    char* slash = strrchr(dirPath, '\\');
    if (slash) {
        *slash = '\0';
        CreateDirectoryA(dirPath, NULL);
    }

    HANDLE hf = g_origCreateFileA
        ? g_origCreateFileA(path, GENERIC_WRITE, 0, NULL, CREATE_ALWAYS, FILE_ATTRIBUTE_NORMAL, NULL)
        : CreateFileA(path, GENERIC_WRITE, 0, NULL, CREATE_ALWAYS, FILE_ATTRIBUTE_NORMAL, NULL);
    if (hf == INVALID_HANDLE_VALUE) return;

    int32_t val = (int32_t)total;
    DWORD written = 0;
    WriteFile(hf, &val, sizeof(val), &written, NULL);
    CloseHandle(hf);
}

// GDI+ flat API for crisp anti-aliased text rendering under Wine/macOS and Windows
typedef struct {
    UINT32 GdiplusVersion;
    void*  DebugEventCallback;
    BOOL   SuppressBackgroundThread;
    BOOL   SuppressExternalCodecs;
} LoadGdipInput;

typedef struct {
    float X, Y, Width, Height;
} LoadRectF;

typedef int  (WINAPI *PFN_LGdipStartup)(ULONG_PTR*, const LoadGdipInput*, void*);
typedef void (WINAPI *PFN_LGdipShutdown)(ULONG_PTR);
typedef int  (WINAPI *PFN_LGdipCreateFromHDC)(HDC, void**);
typedef int  (WINAPI *PFN_LGdipDeleteGraphics)(void*);
typedef int  (WINAPI *PFN_LGdipGraphicsClear)(void*, UINT);
typedef int  (WINAPI *PFN_LGdipSetTextRenderingHint)(void*, int);
typedef int  (WINAPI *PFN_LGdipCreateFontFamily)(const WCHAR*, void*, void**);
typedef int  (WINAPI *PFN_LGdipDeleteFontFamily)(void*);
typedef int  (WINAPI *PFN_LGdipCreateFont)(const void*, float, int, int, void**);
typedef int  (WINAPI *PFN_LGdipDeleteFont)(void*);
typedef int  (WINAPI *PFN_LGdipCreateSolidFill)(UINT, void**);
typedef int  (WINAPI *PFN_LGdipDeleteBrush)(void*);
typedef int  (WINAPI *PFN_LGdipCreateStringFormat)(int, LANGID, void**);
typedef int  (WINAPI *PFN_LGdipDeleteStringFormat)(void*);
typedef int  (WINAPI *PFN_LGdipSetStringFormatAlign)(void*, int);
typedef int  (WINAPI *PFN_LGdipSetStringFormatLineAlign)(void*, int);
typedef int  (WINAPI *PFN_LGdipDrawString)(void*, const WCHAR*, int, const void*, const LoadRectF*, const void*, const void*);
typedef int  (WINAPI *PFN_LGdipNewPrivateFontColl)(void**);
typedef int  (WINAPI *PFN_LGdipDelPrivateFontColl)(void**);
typedef int  (WINAPI *PFN_LGdipPrivateAddFontFile)(void*, const WCHAR*);

static HMODULE   g_gdipMod        = NULL;
static ULONG_PTR g_gdipToken      = 0;
static int       g_gdipReady      = 0;
static void*     g_gdipFontColl   = NULL;
static void*     g_gdipFamily     = NULL;
static void*     g_gdipFamilyBold = NULL;
static void*     g_gdipFontFile   = NULL;
static void*     g_gdipFontPct    = NULL;
static void*     g_gdipBrushLt    = NULL;
static void*     g_gdipBrushWh    = NULL;
static void*     g_gdipFmtLeft    = NULL;
static void*     g_gdipFmtRight   = NULL;

static PFN_LGdipShutdown             pLGdipShutdown    = NULL;
static PFN_LGdipCreateFromHDC        pLGdipFromHDC     = NULL;
static PFN_LGdipDeleteGraphics       pLGdipDelGfx      = NULL;
static PFN_LGdipGraphicsClear        pLGdipClear       = NULL;
static PFN_LGdipSetTextRenderingHint pLGdipSetTextHint = NULL;
static PFN_LGdipDeleteFontFamily     pLGdipDelFamily   = NULL;
static PFN_LGdipDeleteFont           pLGdipDelFont     = NULL;
static PFN_LGdipDeleteBrush          pLGdipDelBrush    = NULL;
static PFN_LGdipDeleteStringFormat   pLGdipDelFmt      = NULL;
static PFN_LGdipDrawString           pLGdipDrawString  = NULL;
static PFN_LGdipDelPrivateFontColl   pLGdipDelPrivColl = NULL;

static int BuildClientFilePathW(const WCHAR* rel, WCHAR* outBuf, size_t outCap) {
    DWORD len = GetModuleFileNameW(NULL, outBuf, (DWORD)outCap);
    if (len == 0 || len >= outCap) return 0;
    WCHAR* slash = wcsrchr(outBuf, L'\\');
    if (!slash) slash = wcsrchr(outBuf, L'/');
    if (slash) slash[1] = L'\0';
    else outBuf[0] = L'\0';
    if (wcslen(outBuf) + wcslen(rel) + 1 >= outCap) return 0;
    wcscat(outBuf, rel);
    return 1;
}

static void EnsureGdipResources(void) {
    if (g_gdipReady) return;
    g_gdipReady = -1;

    g_gdipMod = LoadLibraryA("gdiplus.dll");
    if (!g_gdipMod) return;

    PFN_LGdipStartup                  pStartup    = (PFN_LGdipStartup)GetProcAddress(g_gdipMod, "GdiplusStartup");
    PFN_LGdipCreateFontFamily         pCreateFam  = (PFN_LGdipCreateFontFamily)GetProcAddress(g_gdipMod, "GdipCreateFontFamilyFromName");
    PFN_LGdipCreateFont               pCreateFont = (PFN_LGdipCreateFont)GetProcAddress(g_gdipMod, "GdipCreateFont");
    PFN_LGdipCreateSolidFill          pCreateBr   = (PFN_LGdipCreateSolidFill)GetProcAddress(g_gdipMod, "GdipCreateSolidFill");
    PFN_LGdipCreateStringFormat       pCreateFmt  = (PFN_LGdipCreateStringFormat)GetProcAddress(g_gdipMod, "GdipCreateStringFormat");
    PFN_LGdipSetStringFormatAlign     pSetAlign   = (PFN_LGdipSetStringFormatAlign)GetProcAddress(g_gdipMod, "GdipSetStringFormatAlign");
    PFN_LGdipSetStringFormatLineAlign pSetL       = (PFN_LGdipSetStringFormatLineAlign)GetProcAddress(g_gdipMod, "GdipSetStringFormatLineAlign");
    PFN_LGdipNewPrivateFontColl       pNewColl    = (PFN_LGdipNewPrivateFontColl)GetProcAddress(g_gdipMod, "GdipNewPrivateFontCollection");
    PFN_LGdipPrivateAddFontFile       pAddFont    = (PFN_LGdipPrivateAddFontFile)GetProcAddress(g_gdipMod, "GdipPrivateAddFontFile");

    pLGdipShutdown    = (PFN_LGdipShutdown)GetProcAddress(g_gdipMod, "GdiplusShutdown");
    pLGdipFromHDC     = (PFN_LGdipCreateFromHDC)GetProcAddress(g_gdipMod, "GdipCreateFromHDC");
    pLGdipDelGfx      = (PFN_LGdipDeleteGraphics)GetProcAddress(g_gdipMod, "GdipDeleteGraphics");
    pLGdipClear       = (PFN_LGdipGraphicsClear)GetProcAddress(g_gdipMod, "GdipGraphicsClear");
    pLGdipSetTextHint = (PFN_LGdipSetTextRenderingHint)GetProcAddress(g_gdipMod, "GdipSetTextRenderingHint");
    pLGdipDelFamily   = (PFN_LGdipDeleteFontFamily)GetProcAddress(g_gdipMod, "GdipDeleteFontFamily");
    pLGdipDelFont     = (PFN_LGdipDeleteFont)GetProcAddress(g_gdipMod, "GdipDeleteFont");
    pLGdipDelBrush    = (PFN_LGdipDeleteBrush)GetProcAddress(g_gdipMod, "GdipDeleteBrush");
    pLGdipDelFmt      = (PFN_LGdipDeleteStringFormat)GetProcAddress(g_gdipMod, "GdipDeleteStringFormat");
    pLGdipDrawString  = (PFN_LGdipDrawString)GetProcAddress(g_gdipMod, "GdipDrawString");
    pLGdipDelPrivColl = (PFN_LGdipDelPrivateFontColl)GetProcAddress(g_gdipMod, "GdipDeletePrivateFontCollection");

    if (!pStartup || !pLGdipShutdown || !pLGdipFromHDC || !pLGdipDelGfx || !pLGdipClear ||
        !pCreateFam || !pCreateFont || !pCreateBr || !pCreateFmt || !pLGdipDrawString) {
        return;
    }

    LoadGdipInput si = { 1, NULL, FALSE, FALSE };
    if (pStartup(&g_gdipToken, &si, NULL) != 0) return;

    // Prefer bundled Inter TTF from ressystem\Fonts\ via GDI+ PrivateFontCollection
    int usedInter = 0;
    if (pNewColl && pAddFont && pNewColl(&g_gdipFontColl) == 0 && g_gdipFontColl) {
        WCHAR regPath[MAX_PATH], semiPath[MAX_PATH];
        if (BuildClientFilePathW(L"ressystem\\Fonts\\Inter-Regular.ttf", regPath, MAX_PATH)) {
            pAddFont(g_gdipFontColl, regPath);
        }
        if (BuildClientFilePathW(L"ressystem\\Fonts\\Inter-SemiBold.ttf", semiPath, MAX_PATH)) {
            pAddFont(g_gdipFontColl, semiPath);
        }
        if (pCreateFam(L"Inter", g_gdipFontColl, &g_gdipFamily) == 0 && g_gdipFamily) {
            usedInter = 1;
            if (pCreateFam(L"Inter SemiBold", g_gdipFontColl, &g_gdipFamilyBold) != 0) {
                g_gdipFamilyBold = NULL;
            }
        }
    }

    if (!g_gdipFamily) {
        if (pCreateFam(L"Tahoma", NULL, &g_gdipFamily) != 0 || !g_gdipFamily) {
            if (pCreateFam(L"Arial", NULL, &g_gdipFamily) != 0 || !g_gdipFamily) return;
        }
    }

    // UnitPixel = 2, FontStyleRegular = 0, FontStyleBold = 1
    pCreateFont(g_gdipFamily, 14.0f, 0, 2, &g_gdipFontFile);
    if (g_gdipFamilyBold) {
        pCreateFont(g_gdipFamilyBold, 15.0f, 0, 2, &g_gdipFontPct);
    } else {
        pCreateFont(g_gdipFamily, 15.0f, 1, 2, &g_gdipFontPct);
    }
    pCreateBr(0xFFD7DEE8, &g_gdipBrushLt);
    pCreateBr(0xFFFFFFFF, &g_gdipBrushWh);

    pCreateFmt(0, 0, &g_gdipFmtLeft);
    pCreateFmt(0, 0, &g_gdipFmtRight);
    if (pSetAlign && g_gdipFmtLeft)  pSetAlign(g_gdipFmtLeft, 0);   // StringAlignmentNear
    if (pSetAlign && g_gdipFmtRight) pSetAlign(g_gdipFmtRight, 2);  // StringAlignmentFar
    if (pSetL && g_gdipFmtLeft)      pSetL(g_gdipFmtLeft, 1);       // StringAlignmentCenter
    if (pSetL && g_gdipFmtRight)     pSetL(g_gdipFmtRight, 1);

    if (g_gdipFontFile && g_gdipFontPct && g_gdipBrushLt && g_gdipBrushWh) {
        g_gdipReady = 1;
        XelionLog("[Loading] GDI+ text font ready (Inter=%d)", usedInter);
    }
}

static void ShutdownGdipResources(void) {
    if (g_gdipFontFile && pLGdipDelFont)       { pLGdipDelFont(g_gdipFontFile); g_gdipFontFile = NULL; }
    if (g_gdipFontPct && pLGdipDelFont)        { pLGdipDelFont(g_gdipFontPct); g_gdipFontPct = NULL; }
    if (g_gdipFamilyBold && pLGdipDelFamily)   { pLGdipDelFamily(g_gdipFamilyBold); g_gdipFamilyBold = NULL; }
    if (g_gdipFamily && pLGdipDelFamily)       { pLGdipDelFamily(g_gdipFamily); g_gdipFamily = NULL; }
    if (g_gdipFontColl && pLGdipDelPrivColl)   { pLGdipDelPrivColl(&g_gdipFontColl); g_gdipFontColl = NULL; }
    if (g_gdipBrushLt && pLGdipDelBrush)       { pLGdipDelBrush(g_gdipBrushLt); g_gdipBrushLt = NULL; }
    if (g_gdipBrushWh && pLGdipDelBrush)       { pLGdipDelBrush(g_gdipBrushWh); g_gdipBrushWh = NULL; }
    if (g_gdipFmtLeft && pLGdipDelFmt)         { pLGdipDelFmt(g_gdipFmtLeft); g_gdipFmtLeft = NULL; }
    if (g_gdipFmtRight && pLGdipDelFmt)        { pLGdipDelFmt(g_gdipFmtRight); g_gdipFmtRight = NULL; }
    if (g_gdipToken && pLGdipShutdown)         { pLGdipShutdown(g_gdipToken); g_gdipToken = 0; }
    if (g_gdipMod)                             { FreeLibrary(g_gdipMod); g_gdipMod = NULL; }
    g_gdipReady = 0;
}

static void PaintOverlayDC(HDC hdc, int w, int h) {
    if (!hdc || w <= 0 || h <= 0) return;
    EnsureGdipResources();
    if (g_gdipReady != 1) return;

    BITMAPINFO bmi;
    memset(&bmi, 0, sizeof(bmi));
    bmi.bmiHeader.biSize        = sizeof(BITMAPINFOHEADER);
    bmi.bmiHeader.biWidth       = w;
    bmi.bmiHeader.biHeight      = -h;
    bmi.bmiHeader.biPlanes      = 1;
    bmi.bmiHeader.biBitCount    = 32;
    bmi.bmiHeader.biCompression = BI_RGB;

    void* bits = NULL;
    HDC memDc = CreateCompatibleDC(hdc);
    HBITMAP memBmp = CreateDIBSection(hdc, &bmi, DIB_RGB_COLORS, &bits, NULL, 0);
    if (memDc && memBmp && bits) {
        HGDIOBJ oldBmp = SelectObject(memDc, memBmp);

        void* gfx = NULL;
        if (pLGdipFromHDC(memDc, &gfx) == 0 && gfx) {
            if (pLGdipSetTextHint) pLGdipSetTextHint(gfx, 4); // TextRenderingHintAntiAlias
            pLGdipClear(gfx, 0xFF000000);

            if (g_curStatus[0]) {
                WCHAR wStatus[160];
                int n = MultiByteToWideChar(CP_ACP, 0, g_curStatus, -1, wStatus, 160);
                if (n > 1) {
                    LoadRectF rLeft = { 24.0f, 0.0f, (float)(w - 130), (float)h };
                    pLGdipDrawString(gfx, wStatus, n - 1, g_gdipFontFile, &rLeft, g_gdipFmtLeft, g_gdipBrushLt);
                }
            }

            WCHAR wPct[16];
            int pct = g_displayPct;
            if (pct < 0) pct = 0;
            if (pct > 100) pct = 100;
            int pn = swprintf(wPct, 16, L"%d%%", pct);
            if (pn > 0) {
                LoadRectF rRight = { (float)(w - 104), 0.0f, 80.0f, (float)h };
                pLGdipDrawString(gfx, wPct, pn, g_gdipFontPct, &rRight, g_gdipFmtRight, g_gdipBrushWh);
            }

            pLGdipDelGfx(gfx);
        }

        // Force opaque alpha channel across the DIB so Wine macdrv never clips glyphs
        uint8_t* p = (uint8_t*)bits;
        size_t total = (size_t)w * (size_t)h * 4;
        for (size_t i = 3; i < total; i += 4) p[i] = 0xFF;

        BitBlt(hdc, 0, 0, w, h, memDc, 0, 0, SRCCOPY);
        SelectObject(memDc, oldBmp);
    }

    if (memBmp) DeleteObject(memBmp);
    if (memDc)  DeleteDC(memDc);
}

static LRESULT CALLBACK OverlayWndProc(HWND hwnd, UINT msg, WPARAM wParam, LPARAM lParam) {
    switch (msg) {
        case WM_ERASEBKGND:
            return 1;
        case WM_PAINT: {
            PAINTSTRUCT ps;
            HDC hdc = BeginPaint(hwnd, &ps);
            PaintOverlayDC(hdc, g_overlayW, g_overlayH);
            EndPaint(hwnd, &ps);
            return 0;
        }
        default:
            return DefWindowProcA(hwnd, msg, wParam, lParam);
    }
}

static void EnsureOverlayWindow(void) {
    HWND mainHwnd = XelionGetMainHwnd();
    if (!mainHwnd || !IsWindow(mainHwnd)) return;

    RECT rc;
    if (!GetClientRect(mainHwnd, &rc)) return;
    int cw = rc.right - rc.left;
    int ch = rc.bottom - rc.top;
    if (cw < 160 || ch < 80) return;

    POINT pt = { 0, ch - g_overlayH };
    ClientToScreen(mainHwnd, &pt);
    g_overlayW = cw;

    if (!g_classReg) {
        WNDCLASSA wc;
        memset(&wc, 0, sizeof(wc));
        wc.lpfnWndProc   = OverlayWndProc;
        wc.hInstance     = GetModuleHandleA(NULL);
        wc.hbrBackground = (HBRUSH)GetStockObject(BLACK_BRUSH);
        wc.lpszClassName = "XelionLoadingOverlay";
        RegisterClassA(&wc);
        g_classReg = 1;
    }

    if (!g_overlayHwnd || !IsWindow(g_overlayHwnd)) {
        g_overlayHwnd = CreateWindowExA(
            WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE,
            "XelionLoadingOverlay",
            "",
            WS_POPUP | WS_VISIBLE,
            pt.x, pt.y, cw, g_overlayH,
            mainHwnd, NULL, GetModuleHandleA(NULL), NULL);
    } else {
        SetWindowPos(g_overlayHwnd, HWND_TOP, pt.x, pt.y, cw, g_overlayH,
                     SWP_NOACTIVATE | SWP_SHOWWINDOW);
    }
}

static void DestroyOverlayWindow(void) {
    if (g_overlayHwnd && IsWindow(g_overlayHwnd)) {
        DestroyWindow(g_overlayHwnd);
    }
    g_overlayHwnd = NULL;
    ShutdownGdipResources();
}

static void RenderLoadingStrip(const char* statusText, int pct) {
    if (statusText) {
        strncpy(g_curStatus, statusText, sizeof(g_curStatus) - 1);
        g_curStatus[sizeof(g_curStatus) - 1] = '\0';
    }
    g_displayPct = pct;

    EnsureOverlayWindow();
    if (!g_overlayHwnd || !IsWindow(g_overlayHwnd)) return;

    HDC hdc = GetDC(g_overlayHwnd);
    if (hdc) {
        PaintOverlayDC(hdc, g_overlayW, g_overlayH);
        ReleaseDC(g_overlayHwnd, hdc);
    }

    MSG msg;
    while (PeekMessageA(&msg, g_overlayHwnd, 0, 0, PM_REMOVE)) {
        TranslateMessage(&msg);
        DispatchMessageA(&msg);
    }
}

static void RedrawNativeBar(int pct) {
    if (!g_origDrawLoading || !g_savedApp || !g_savedBg[0] || !g_savedBar[0]) return;
    if (g_inDrawLoading) return;
    if (pct < 0) pct = 0;
    if (pct > 100) pct = 100;

    g_inDrawLoading = 1;
    g_origDrawLoading(g_savedApp, g_savedBg, g_savedBar, pct);
    g_lastBarPct = pct;
    g_inDrawLoading = 0;
}

static int IsInterestingAsset(const char* path, char* outBase, size_t outCap) {
    if (!path || !path[0]) return 0;

    const char* p1 = strrchr(path, '\\');
    const char* p2 = strrchr(path, '/');
    const char* base = p1 > p2 ? p1 : p2;
    base = base ? (base + 1) : path;
    if (!base[0]) return 0;

    if (_stricmp(base, "xelion_patch.log") == 0 ||
        _stricmp(base, "xc.png") == 0 ||
        _stricmp(base, "loading.cache") == 0 ||
        _stricmp(base, "NowLoading.TGA") == 0 ||
        _stricmp(base, "ProgressBar.tga") == 0) {
        return 0;
    }

    const char* dot = strrchr(base, '.');
    if (!dot) return 0;

    if (_stricmp(dot, ".shn") != 0 &&
        _stricmp(dot, ".nif") != 0 &&
        _stricmp(dot, ".dds") != 0 &&
        _stricmp(dot, ".tga") != 0 &&
        _stricmp(dot, ".png") != 0 &&
        _stricmp(dot, ".shbd") != 0 &&
        _stricmp(dot, ".shmd") != 0 &&
        _stricmp(dot, ".kfm") != 0 &&
        _stricmp(dot, ".kf") != 0 &&
        _stricmp(dot, ".mp3") != 0 &&
        _stricmp(dot, ".wav") != 0 &&
        _stricmp(dot, ".mco") != 0 &&
        _stricmp(dot, ".conf") != 0) {
        return 0;
    }

    strncpy(outBase, base, outCap - 1);
    outBase[outCap - 1] = '\0';
    return 1;
}

static int ComputeCalibratedPercent(int totalFiles) {
    if (g_cachedTotal <= 0) return g_stagePct;
    int pct = 10 + (totalFiles * 89) / g_cachedTotal;
    if (pct < 10) pct = 10;
    if (pct > 99) pct = 99;
    return pct;
}

static HANDLE WINAPI Hook_CreateFileA(
    LPCSTR lpFileName, DWORD dwDesiredAccess, DWORD dwShareMode,
    LPSECURITY_ATTRIBUTES lpSecurityAttributes, DWORD dwCreationDisposition,
    DWORD dwFlagsAndAttributes, HANDLE hTemplateFile)
{
    if (g_loadingActive && !g_inDrawLoading && GetCurrentThreadId() == g_mainThreadId) {
        char base[128];
        if (IsInterestingAsset(lpFileName, base, sizeof(base))) {
            if (_stricmp(base, g_lastFile) != 0) {
                strncpy(g_lastFile, base, sizeof(g_lastFile) - 1);
                g_lastFile[sizeof(g_lastFile) - 1] = '\0';
                g_totalFiles++;

                int barUpdated = 0;
                if (g_cachedTotal > 0) {
                    int realPct = ComputeCalibratedPercent(g_totalFiles);
                    if (realPct > g_displayPct) g_displayPct = realPct;

                    // Sync native blue ProgressBar.tga every +3% so bar and % match 1:1
                    if (g_displayPct >= g_lastBarPct + 3) {
                        RedrawNativeBar(g_displayPct);
                        barUpdated = 1;
                    }
                }

                DWORD now = GetTickCount();
                if (barUpdated || now - g_lastDrawTick >= 50) {
                    g_lastDrawTick = now;
                    char line[160];
                    snprintf(line, sizeof(line), "Cargando %s...", base);
                    RenderLoadingStrip(line, g_displayPct);
                }
            }
        }
    }

    return g_origCreateFileA(
        lpFileName, dwDesiredAccess, dwShareMode,
        lpSecurityAttributes, dwCreationDisposition,
        dwFlagsAndAttributes, hTemplateFile);
}

static void __thiscall Hook_DrawLoading(void* app, const char* bgPath, const char* barPath, int percent) {
    if (g_inDrawLoading) {
        g_origDrawLoading(app, bgPath, barPath, percent);
        return;
    }

    g_savedApp = app;
    if (bgPath) {
        strncpy(g_savedBg, bgPath, sizeof(g_savedBg) - 1);
        g_savedBg[sizeof(g_savedBg) - 1] = '\0';
    }
    if (barPath) {
        strncpy(g_savedBar, barPath, sizeof(g_savedBar) - 1);
        g_savedBar[sizeof(g_savedBar) - 1] = '\0';
    }

    g_stagePct = percent;
    int targetPct = percent;
    const char* stageLabel = "Cargando...";

    if (percent <= 10) {
        g_mainThreadId = GetCurrentThreadId();
        g_cachedTotal = LoadCachedTotal();
        g_totalFiles = 0;
        g_lastFile[0] = '\0';
        g_displayPct = percent;
        g_lastBarPct = percent;
        g_loadingActive = 1;
        targetPct = percent;
        stageLabel = "Inicializando subsistemas...";
        XelionLog("[Loading] Start (mode=%s, cachedTotal=%d)",
                  g_cachedTotal > 0 ? "calibrated" : "first-run", g_cachedTotal);
    } else if (percent >= 100) {
        g_loadingActive = 0;
        g_displayPct = 100;
        targetPct = 100;
        stageLabel = "Listo";
    } else if (g_cachedTotal > 0) {
        // Calibrated mode: keep real asset-based monotonic progress
        int realPct = ComputeCalibratedPercent(g_totalFiles);
        targetPct = realPct > g_displayPct ? realPct : g_displayPct;
        if (targetPct < 10) targetPct = 10;
        g_displayPct = targetPct;
        if (g_lastFile[0]) {
            static char keepLine[160];
            snprintf(keepLine, sizeof(keepLine), "Cargando %s...", g_lastFile);
            stageLabel = keepLine;
        }
    } else {
        // First-run (uncalibrated) mode: follow official client stage % directly
        g_displayPct = percent;
        targetPct = percent;
        if (g_lastFile[0]) {
            static char keepLine[160];
            snprintf(keepLine, sizeof(keepLine), "Cargando %s...", g_lastFile);
            stageLabel = keepLine;
        }
    }

    RedrawNativeBar(targetPct);
    g_lastDrawTick = GetTickCount();
    RenderLoadingStrip(stageLabel, targetPct);

    if (percent >= 100) {
        SaveCachedTotal(g_totalFiles);
        XelionLog("[Loading] Finished (100%%), tracked %d assets (prevCache=%d -> saved to %s)",
                  g_totalFiles, g_cachedTotal, kCacheRelPath);
        Sleep(120);
        DestroyOverlayWindow();
    }
}

static int PatchKernel32IAT(const char* funcName, void* hookFn, void** outOrig) {
    HMODULE base = GetModuleHandleA(NULL);
    if (!base) return 0;

    PIMAGE_DOS_HEADER dos = (PIMAGE_DOS_HEADER)base;
    if (dos->e_magic != IMAGE_DOS_SIGNATURE) return 0;

    PIMAGE_NT_HEADERS nt = (PIMAGE_NT_HEADERS)((uintptr_t)base + (uintptr_t)dos->e_lfanew);
    if (nt->Signature != IMAGE_NT_SIGNATURE) return 0;

    IMAGE_DATA_DIRECTORY impDir = nt->OptionalHeader.DataDirectory[IMAGE_DIRECTORY_ENTRY_IMPORT];
    if (impDir.VirtualAddress == 0 || impDir.Size == 0) return 0;

    PIMAGE_IMPORT_DESCRIPTOR imp =
        (PIMAGE_IMPORT_DESCRIPTOR)((uintptr_t)base + impDir.VirtualAddress);

    for (; imp->Name != 0; ++imp) {
        const char* modName = (const char*)((uintptr_t)base + imp->Name);
        if (_stricmp(modName, "KERNEL32.dll") != 0) continue;

        PIMAGE_THUNK_DATA origThunk = (PIMAGE_THUNK_DATA)(
            (uintptr_t)base + (imp->OriginalFirstThunk ? imp->OriginalFirstThunk : imp->FirstThunk));
        PIMAGE_THUNK_DATA iatThunk = (PIMAGE_THUNK_DATA)((uintptr_t)base + imp->FirstThunk);

        for (; origThunk->u1.AddressOfData != 0; ++origThunk, ++iatThunk) {
            if (IMAGE_SNAP_BY_ORDINAL(origThunk->u1.Ordinal)) continue;
            PIMAGE_IMPORT_BY_NAME ibn =
                (PIMAGE_IMPORT_BY_NAME)((uintptr_t)base + origThunk->u1.AddressOfData);
            if (strcmp((const char*)ibn->Name, funcName) != 0) continue;

            DWORD oldProt = 0;
            if (!VirtualProtect(&iatThunk->u1.Function, sizeof(void*), PAGE_READWRITE, &oldProt)) {
                return 0;
            }
            if (outOrig) *outOrig = (void*)(uintptr_t)iatThunk->u1.Function;
            iatThunk->u1.Function = (uintptr_t)hookFn;
            VirtualProtect(&iatThunk->u1.Function, sizeof(void*), oldProt, &oldProt);
            return 1;
        }
    }
    return 0;
}

void PatchLoading_Install(void) {
    // Verify prologue at 0x0045A430: 55 8B EC 6A FF (push ebp; mov ebp,esp; push -1)
    const uint8_t* fn = (const uint8_t*)0x0045A430;
    if (fn[0] != 0x55 || fn[1] != 0x8B || fn[2] != 0xEC || fn[3] != 0x6A || fn[4] != 0xFF) {
        XelionLog("[Loading] Signature mismatch at 0x0045A430 (%02X %02X %02X %02X %02X), skipping",
                  fn[0], fn[1], fn[2], fn[3], fn[4]);
        return;
    }

    g_origDrawLoading = (PFN_DrawLoading)XelionInstallDetour(0x0045A430, (void*)Hook_DrawLoading, 5);
    int hFile = PatchKernel32IAT("CreateFileA", (void*)Hook_CreateFileA, (void**)&g_origCreateFileA);
    XelionLog("[Loading] Installed hooks: drawLoading=%p createFileA=%d",
              (void*)g_origDrawLoading, hFile);
}
