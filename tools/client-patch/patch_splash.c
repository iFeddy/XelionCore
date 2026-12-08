// Module: patch_splash.c
// Purpose: Displays an unskippable 2.5-second company logo splash (rescore\xc.png)
//          with smooth fade-in / hold / fade-out inside the main client window
//          immediately after CreateWindowExA and BEFORE the engine starts Direct3D
//          and renders "Now Loading". External PNG -> no DLL rebuild needed on art changes.

#include "patch_common.h"
#include <stdio.h>
#include <string.h>

static const wchar_t* const kSplashRelPath = L"rescore\\xc.png";
static const DWORD kTotalMs   = 4000;
static const DWORD kFadeInMs  = 600;
static const DWORD kFadeOutMs = 600;

typedef struct {
    UINT32 GdiplusVersion;
    void*  DebugEventCallback;
    BOOL   SuppressBackgroundThread;
    BOOL   SuppressExternalCodecs;
} XelGdiplusStartupInput;

typedef int (WINAPI *PFN_GdiplusStartup)(ULONG_PTR*, const XelGdiplusStartupInput*, void*);
typedef void (WINAPI *PFN_GdiplusShutdown)(ULONG_PTR);
typedef int (WINAPI *PFN_GdipCreateBitmapFromFile)(const WCHAR*, void**);
typedef int (WINAPI *PFN_GdipGetImageWidth)(void*, UINT*);
typedef int (WINAPI *PFN_GdipGetImageHeight)(void*, UINT*);
typedef int (WINAPI *PFN_GdipCreateFromHDC)(HDC, void**);
typedef int (WINAPI *PFN_GdipSetInterpolationMode)(void*, int);
typedef int (WINAPI *PFN_GdipGraphicsClear)(void*, UINT);
typedef int (WINAPI *PFN_GdipDrawImageRectI)(void*, void*, int, int, int, int);
typedef int (WINAPI *PFN_GdipDeleteGraphics)(void*);
typedef int (WINAPI *PFN_GdipDisposeImage)(void*);

static int g_splashDone = 0;

static int BuildSplashPathW(WCHAR* outBuf, size_t outCap) {
    DWORD len = GetModuleFileNameW(NULL, outBuf, (DWORD)outCap);
    if (len == 0 || len >= outCap) return 0;

    WCHAR* slash = wcsrchr(outBuf, L'\\');
    if (!slash) slash = wcsrchr(outBuf, L'/');
    if (slash) {
        slash[1] = L'\0';
    } else {
        outBuf[0] = L'\0';
    }

    if (wcslen(outBuf) + wcslen(kSplashRelPath) + 1 >= outCap) return 0;
    wcscat(outBuf, kSplashRelPath);
    return 1;
}

static HBITMAP CreateDib32(HDC refDc, int w, int h, uint8_t** outBits) {
    BITMAPINFO bmi;
    memset(&bmi, 0, sizeof(bmi));
    bmi.bmiHeader.biSize        = sizeof(BITMAPINFOHEADER);
    bmi.bmiHeader.biWidth       = w;
    bmi.bmiHeader.biHeight      = -h; // top-down
    bmi.bmiHeader.biPlanes      = 1;
    bmi.bmiHeader.biBitCount    = 32;
    bmi.bmiHeader.biCompression = BI_RGB;
    void* bits = NULL;
    HBITMAP hbm = CreateDIBSection(refDc, &bmi, DIB_RGB_COLORS, &bits, NULL, 0);
    if (outBits) *outBits = (uint8_t*)bits;
    return hbm;
}

static void PumpWindowMessagesNonSkippable(HWND hwnd) {
    MSG msg;
    while (PeekMessageA(&msg, hwnd, 0, 0, PM_REMOVE)) {
        switch (msg.message) {
            case WM_KEYDOWN:
            case WM_KEYUP:
            case WM_SYSKEYDOWN:
            case WM_SYSKEYUP:
            case WM_CHAR:
            case WM_LBUTTONDOWN:
            case WM_LBUTTONUP:
            case WM_RBUTTONDOWN:
            case WM_RBUTTONUP:
            case WM_MBUTTONDOWN:
            case WM_MBUTTONUP:
            case WM_CLOSE:
                // Unskippable: ignore input and close during splash
                break;
            case WM_PAINT:
                ValidateRect(hwnd, NULL);
                break;
            default:
                TranslateMessage(&msg);
                DispatchMessageA(&msg);
                break;
        }
    }
}

void PatchSplash_ShowOnWindow(HWND hwnd) {
    if (g_splashDone || !hwnd || !IsWindow(hwnd)) return;
    g_splashDone = 1;

    WCHAR pathW[MAX_PATH];
    if (!BuildSplashPathW(pathW, MAX_PATH)) return;

    DWORD attrs = GetFileAttributesW(pathW);
    if (attrs == INVALID_FILE_ATTRIBUTES || (attrs & FILE_ATTRIBUTE_DIRECTORY)) {
        XelionLog("[Splash] rescore\\xc.png not found -> skipping splash");
        return;
    }

    HMODULE hGdip = LoadLibraryA("gdiplus.dll");
    if (!hGdip) {
        XelionLog("[Splash] Failed to load gdiplus.dll -> skipping splash");
        return;
    }

    PFN_GdiplusStartup         pStartup    = (PFN_GdiplusStartup)GetProcAddress(hGdip, "GdiplusStartup");
    PFN_GdiplusShutdown        pShutdown   = (PFN_GdiplusShutdown)GetProcAddress(hGdip, "GdiplusShutdown");
    PFN_GdipCreateBitmapFromFile pLoadBmp  = (PFN_GdipCreateBitmapFromFile)GetProcAddress(hGdip, "GdipCreateBitmapFromFile");
    PFN_GdipGetImageWidth      pGetW       = (PFN_GdipGetImageWidth)GetProcAddress(hGdip, "GdipGetImageWidth");
    PFN_GdipGetImageHeight     pGetH       = (PFN_GdipGetImageHeight)GetProcAddress(hGdip, "GdipGetImageHeight");
    PFN_GdipCreateFromHDC      pFromHdc    = (PFN_GdipCreateFromHDC)GetProcAddress(hGdip, "GdipCreateFromHDC");
    PFN_GdipSetInterpolationMode pSetInterp = (PFN_GdipSetInterpolationMode)GetProcAddress(hGdip, "GdipSetInterpolationMode");
    PFN_GdipGraphicsClear      pClear      = (PFN_GdipGraphicsClear)GetProcAddress(hGdip, "GdipGraphicsClear");
    PFN_GdipDrawImageRectI     pDrawRect   = (PFN_GdipDrawImageRectI)GetProcAddress(hGdip, "GdipDrawImageRectI");
    PFN_GdipDeleteGraphics     pDelGfx     = (PFN_GdipDeleteGraphics)GetProcAddress(hGdip, "GdipDeleteGraphics");
    PFN_GdipDisposeImage       pDispImg    = (PFN_GdipDisposeImage)GetProcAddress(hGdip, "GdipDisposeImage");

    if (!pStartup || !pShutdown || !pLoadBmp || !pGetW || !pGetH ||
        !pFromHdc || !pClear || !pDrawRect || !pDelGfx || !pDispImg) {
        XelionLog("[Splash] Missing GDI+ exports -> skipping splash");
        FreeLibrary(hGdip);
        return;
    }

    ULONG_PTR gdipToken = 0;
    XelGdiplusStartupInput si = { 1, NULL, FALSE, FALSE };
    if (pStartup(&gdipToken, &si, NULL) != 0) {
        XelionLog("[Splash] GdiplusStartup failed -> skipping splash");
        FreeLibrary(hGdip);
        return;
    }

    void* img = NULL;
    if (pLoadBmp(pathW, &img) != 0 || !img) {
        XelionLog("[Splash] Failed to decode rescore\\xc.png -> skipping splash");
        pShutdown(gdipToken);
        FreeLibrary(hGdip);
        return;
    }

    UINT imgW = 0, imgH = 0;
    pGetW(img, &imgW);
    pGetH(img, &imgH);
    if (imgW == 0 || imgH == 0) {
        pDispImg(img);
        pShutdown(gdipToken);
        FreeLibrary(hGdip);
        return;
    }

    // Make sure the main window is visible before drawing
    ShowWindow(hwnd, SW_SHOW);
    UpdateWindow(hwnd);

    RECT rc;
    GetClientRect(hwnd, &rc);
    int cw = rc.right - rc.left;
    int ch = rc.bottom - rc.top;
    if (cw <= 0 || ch <= 0) {
        cw = 1024;
        ch = 768;
    }

    // Fit logo proportionally within 45% of client area
    double maxW = (double)cw * 0.45;
    double maxH = (double)ch * 0.45;
    double scale = 1.0;
    if ((double)imgW > maxW) scale = maxW / (double)imgW;
    if ((double)imgH * scale > maxH) scale = maxH / (double)imgH;

    int drawW = (int)((double)imgW * scale);
    int drawH = (int)((double)imgH * scale);
    if (drawW < 1) drawW = 1;
    if (drawH < 1) drawH = 1;
    int drawX = (cw - drawW) / 2;
    int drawY = (ch - drawH) / 2;

    HDC wndDc = GetDC(hwnd);
    HDC srcDc = CreateCompatibleDC(wndDc);
    HDC dstDc = CreateCompatibleDC(wndDc);

    uint8_t* srcBits = NULL;
    uint8_t* dstBits = NULL;
    HBITMAP srcBmp = CreateDib32(wndDc, cw, ch, &srcBits);
    HBITMAP dstBmp = CreateDib32(wndDc, cw, ch, &dstBits);

    if (wndDc && srcDc && dstDc && srcBmp && dstBmp && srcBits && dstBits) {
        HGDIOBJ oldSrc = SelectObject(srcDc, srcBmp);
        HGDIOBJ oldDst = SelectObject(dstDc, dstBmp);

        void* gfx = NULL;
        if (pFromHdc(srcDc, &gfx) == 0 && gfx) {
            if (pSetInterp) pSetInterp(gfx, 7); // InterpolationModeHighQualityBicubic
            pClear(gfx, 0xFF000000);            // Solid black background
            pDrawRect(gfx, img, drawX, drawY, drawW, drawH);
            pDelGfx(gfx);
        }

        XelionLog("[Splash] Showing rescore\\xc.png (%ux%u -> %dx%d in %dx%d) for %lums",
                  imgW, imgH, drawW, drawH, cw, ch, (unsigned long)kTotalMs);

        size_t totalBytes = (size_t)cw * (size_t)ch * 4;
        DWORD t0 = GetTickCount();

        for (;;) {
            DWORD elapsed = GetTickCount() - t0;
            if (elapsed >= kTotalMs) break;

            uint32_t alpha = 255;
            if (elapsed < kFadeInMs) {
                alpha = (elapsed * 255) / kFadeInMs;
            } else if (elapsed > kTotalMs - kFadeOutMs) {
                alpha = ((kTotalMs - elapsed) * 255) / kFadeOutMs;
            }

            if (alpha >= 255) {
                memcpy(dstBits, srcBits, totalBytes);
            } else if (alpha == 0) {
                memset(dstBits, 0, totalBytes);
            } else {
                for (size_t i = 0; i < totalBytes; i += 4) {
                    dstBits[i + 0] = (uint8_t)((srcBits[i + 0] * alpha) >> 8);
                    dstBits[i + 1] = (uint8_t)((srcBits[i + 1] * alpha) >> 8);
                    dstBits[i + 2] = (uint8_t)((srcBits[i + 2] * alpha) >> 8);
                    dstBits[i + 3] = 255;
                }
            }

            BitBlt(wndDc, 0, 0, cw, ch, dstDc, 0, 0, SRCCOPY);
            PumpWindowMessagesNonSkippable(hwnd);
            Sleep(16);
        }

        // Leave clean black frame before Fiesta.exe starts Direct3D + "Now Loading"
        PatBlt(wndDc, 0, 0, cw, ch, BLACKNESS);

        SelectObject(srcDc, oldSrc);
        SelectObject(dstDc, oldDst);
    }

    if (srcBmp) DeleteObject(srcBmp);
    if (dstBmp) DeleteObject(dstBmp);
    if (srcDc)  DeleteDC(srcDc);
    if (dstDc)  DeleteDC(dstDc);
    if (wndDc)  ReleaseDC(hwnd, wndDc);

    pDispImg(img);
    pShutdown(gdipToken);
    FreeLibrary(hGdip);
}
