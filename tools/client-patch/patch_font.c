// Module: patch_font.c
// Purpose: Loads bundled static TTF fonts (e.g. Inter) from ressystem\fonts\ via
//          AddFontResourceExA(FR_PRIVATE) and redirects GDI32 CreateFontA/IndirectA
//          via IAT hooking on Fiesta.bin so all client UI/chat typography uses it.

#include "patch_common.h"
#include <stdio.h>
#include <string.h>

#ifndef FR_PRIVATE
#define FR_PRIVATE 0x10
#endif

static const char* const kTargetFontA     = "Inter";
static const wchar_t* const kTargetFontW  = L"Inter";
static const char* const kTargetBoldA     = "Inter SemiBold";
static const wchar_t* const kTargetBoldW  = L"Inter SemiBold";
static const int kUseSystemFont = 0;

static const char* const kBundledFontFiles[] = {
    "Inter-Regular.ttf",
    "Inter-Italic.ttf",
    "Inter-SemiBold.ttf",
    "Inter-SemiBoldItalic.ttf",
};

typedef HFONT (WINAPI *PFN_CreateFontA)(
    int cHeight, int cWidth, int cEscapement, int cOrientation,
    int cWeight, DWORD bItalic, DWORD bUnderline, DWORD bStrikeOut,
    DWORD iCharSet, DWORD iOutPrecision, DWORD iClipPrecision,
    DWORD iQuality, DWORD iPitchAndFamily, LPCSTR pszFaceName);

typedef HFONT (WINAPI *PFN_CreateFontIndirectA)(const LOGFONTA* lplf);

typedef HFONT (WINAPI *PFN_CreateFontW)(
    int cHeight, int cWidth, int cEscapement, int cOrientation,
    int cWeight, DWORD bItalic, DWORD bUnderline, DWORD bStrikeOut,
    DWORD iCharSet, DWORD iOutPrecision, DWORD iClipPrecision,
    DWORD iQuality, DWORD iPitchAndFamily, LPCWSTR pszFaceName);

typedef HFONT (WINAPI *PFN_CreateFontIndirectW)(const LOGFONTW* lplf);

static PFN_CreateFontA         g_origCreateFontA         = NULL;
static PFN_CreateFontIndirectA g_origCreateFontIndirectA = NULL;
static PFN_CreateFontW         g_origCreateFontW         = NULL;
static PFN_CreateFontIndirectW g_origCreateFontIndirectW = NULL;

static int g_fontLoaded = 0;
static int g_logCount   = 0;

// Mantiene la altura original del cliente sin alterarla para respetar el eje vertical exacto de la UI.
static int AdjustFontHeight(int h) {
    return h;
}

static int WantsBold(const char* origFace, int origWeight) {
    if (origWeight >= FW_SEMIBOLD) return 1;
    if (origFace && _stricmp(origFace, "verdanab") == 0) return 1;
    return 0;
}

static HFONT WINAPI Hook_CreateFontA(
    int cHeight, int cWidth, int cEscapement, int cOrientation,
    int cWeight, DWORD bItalic, DWORD bUnderline, DWORD bStrikeOut,
    DWORD iCharSet, DWORD iOutPrecision, DWORD iClipPrecision,
    DWORD iQuality, DWORD iPitchAndFamily, LPCSTR pszFaceName)
{
    LPCSTR face = pszFaceName;
    DWORD quality = iQuality;
    int height = cHeight;
    int weight = cWeight;
    if (g_fontLoaded) {
        height = AdjustFontHeight(cHeight);
        if (WantsBold(pszFaceName, cWeight)) {
            face = kTargetBoldA;
            weight = FW_NORMAL; // Evita faux-bold de GDI32 sobre Inter SemiBold
        } else {
            face = kTargetFontA;
            weight = FW_NORMAL;
        }
        if (g_logCount < 16) {
            XelionLog("[Font] CreateFontA('%s', h=%d, w=%d, italic=%lu) -> '%s' (w=%d)",
                      pszFaceName ? pszFaceName : "(null)", cHeight, cWeight,
                      (unsigned long)bItalic, face, weight);
            g_logCount++;
        }
        // ANTIALIASED_QUALITY evita artefactos RGB de ClearType al renderizar GDI sobre texturas D3D9
        quality = ANTIALIASED_QUALITY;
    }
    return g_origCreateFontA(height, cWidth, cEscapement, cOrientation,
                             weight, bItalic, bUnderline, bStrikeOut,
                             iCharSet, iOutPrecision, iClipPrecision,
                             quality, iPitchAndFamily, face);
}

static HFONT WINAPI Hook_CreateFontIndirectA(const LOGFONTA* lplf) {
    if (g_fontLoaded && lplf) {
        LOGFONTA lf = *lplf;
        LONG origW = lf.lfWeight;
        const char* targetFace = WantsBold(lf.lfFaceName, (int)origW) ? kTargetBoldA : kTargetFontA;
        lf.lfHeight = (LONG)AdjustFontHeight((int)lf.lfHeight);
        lf.lfWeight = FW_NORMAL;
        if (g_logCount < 16) {
            XelionLog("[Font] CreateFontIndirectA('%s', h=%ld, w=%ld, italic=%u) -> '%s' (w=400)",
                      lf.lfFaceName, (long)lf.lfHeight, (long)origW,
                      (unsigned)lf.lfItalic, targetFace);
            g_logCount++;
        }
        strncpy(lf.lfFaceName, targetFace, LF_FACESIZE - 1);
        lf.lfFaceName[LF_FACESIZE - 1] = '\0';
        lf.lfQuality = ANTIALIASED_QUALITY;
        return g_origCreateFontIndirectA(&lf);
    }
    return g_origCreateFontIndirectA(lplf);
}

static HFONT WINAPI Hook_CreateFontW(
    int cHeight, int cWidth, int cEscapement, int cOrientation,
    int cWeight, DWORD bItalic, DWORD bUnderline, DWORD bStrikeOut,
    DWORD iCharSet, DWORD iOutPrecision, DWORD iClipPrecision,
    DWORD iQuality, DWORD iPitchAndFamily, LPCWSTR pszFaceName)
{
    LPCWSTR face = pszFaceName;
    DWORD quality = iQuality;
    int height = cHeight;
    int weight = cWeight;
    if (g_fontLoaded) {
        height = AdjustFontHeight(cHeight);
        face = (cWeight >= FW_SEMIBOLD) ? kTargetBoldW : kTargetFontW;
        weight = FW_NORMAL;
        quality = ANTIALIASED_QUALITY;
    }
    return g_origCreateFontW(height, cWidth, cEscapement, cOrientation,
                             weight, bItalic, bUnderline, bStrikeOut,
                             iCharSet, iOutPrecision, iClipPrecision,
                             quality, iPitchAndFamily, face);
}

static HFONT WINAPI Hook_CreateFontIndirectW(const LOGFONTW* lplf) {
    if (g_fontLoaded && lplf) {
        LOGFONTW lf = *lplf;
        const wchar_t* targetFace = (lf.lfWeight >= FW_SEMIBOLD) ? kTargetBoldW : kTargetFontW;
        lf.lfHeight = (LONG)AdjustFontHeight((int)lf.lfHeight);
        lf.lfWeight = FW_NORMAL;
        wcsncpy(lf.lfFaceName, targetFace, LF_FACESIZE - 1);
        lf.lfFaceName[LF_FACESIZE - 1] = L'\0';
        lf.lfQuality = ANTIALIASED_QUALITY;
        return g_origCreateFontIndirectW(&lf);
    }
    return g_origCreateFontIndirectW(lplf);
}

static BOOL PatchIATEntry(HMODULE mod, const char* dllName, const char* funcName,
                          void* hookFn, void** origOut)
{
    if (!mod) return FALSE;
    uint8_t* base = (uint8_t*)mod;
    IMAGE_DOS_HEADER* dos = (IMAGE_DOS_HEADER*)base;
    if (dos->e_magic != IMAGE_DOS_SIGNATURE) return FALSE;

    IMAGE_NT_HEADERS* nt = (IMAGE_NT_HEADERS*)(base + dos->e_lfanew);
    if (nt->Signature != IMAGE_NT_SIGNATURE) return FALSE;

    DWORD impRva = nt->OptionalHeader.DataDirectory[IMAGE_DIRECTORY_ENTRY_IMPORT].VirtualAddress;
    if (!impRva) return FALSE;

    IMAGE_IMPORT_DESCRIPTOR* desc = (IMAGE_IMPORT_DESCRIPTOR*)(base + impRva);
    for (; desc->Name; desc++) {
        const char* name = (const char*)(base + desc->Name);
        if (_stricmp(name, dllName) != 0) continue;

        IMAGE_THUNK_DATA* origThunk = desc->OriginalFirstThunk
            ? (IMAGE_THUNK_DATA*)(base + desc->OriginalFirstThunk)
            : (IMAGE_THUNK_DATA*)(base + desc->FirstThunk);
        IMAGE_THUNK_DATA* iatThunk = (IMAGE_THUNK_DATA*)(base + desc->FirstThunk);

        for (; origThunk->u1.AddressOfData; origThunk++, iatThunk++) {
            if (IMAGE_SNAP_BY_ORDINAL(origThunk->u1.Ordinal)) continue;
            IMAGE_IMPORT_BY_NAME* ibn = (IMAGE_IMPORT_BY_NAME*)(base + origThunk->u1.AddressOfData);
            if (strcmp((const char*)ibn->Name, funcName) != 0) continue;

            DWORD oldProt = 0;
            if (!VirtualProtect(&iatThunk->u1.Function, sizeof(uintptr_t), PAGE_READWRITE, &oldProt)) {
                return FALSE;
            }
            if (origOut) {
                *origOut = (void*)(uintptr_t)iatThunk->u1.Function;
            }
            iatThunk->u1.Function = (uintptr_t)hookFn;
            VirtualProtect(&iatThunk->u1.Function, sizeof(uintptr_t), oldProt, &oldProt);
            return TRUE;
        }
    }
    return FALSE;
}

static int LoadBundledFonts(void) {
    char exePath[MAX_PATH];
    DWORD len = GetModuleFileNameA(NULL, exePath, MAX_PATH);
    if (len == 0 || len >= MAX_PATH) return 0;

    char* slash = strrchr(exePath, '\\');
    if (slash) *(slash + 1) = '\0';

    int loaded = 0;
    for (size_t i = 0; i < sizeof(kBundledFontFiles) / sizeof(kBundledFontFiles[0]); i++) {
        char fontPath[MAX_PATH];
        snprintf(fontPath, sizeof(fontPath), "%sressystem\\Fonts\\%s", exePath, kBundledFontFiles[i]);
        int added = AddFontResourceExA(fontPath, FR_PRIVATE, 0);
        if (added > 0) {
            XelionLog("[Font] Loaded private TTF: %s (faces=%d)", fontPath, added);
            loaded += added;
        }
    }
    return loaded;
}

void PatchFont_Install(void) {
    if (!kUseSystemFont) {
        int loaded = LoadBundledFonts();
        if (loaded <= 0) {
            XelionLog("[Font] No custom TTF found in ressystem\\Fonts\\ -> keeping default client fonts.");
            return;
        }
    }
    g_fontLoaded = 1;

    HMODULE mainMod = GetModuleHandleA(NULL);
    BOOL okA  = PatchIATEntry(mainMod, "GDI32.dll", "CreateFontA",         (void*)Hook_CreateFontA,         (void**)&g_origCreateFontA);
    BOOL okIA = PatchIATEntry(mainMod, "GDI32.dll", "CreateFontIndirectA", (void*)Hook_CreateFontIndirectA, (void**)&g_origCreateFontIndirectA);
    BOOL okW  = PatchIATEntry(mainMod, "GDI32.dll", "CreateFontW",         (void*)Hook_CreateFontW,         (void**)&g_origCreateFontW);
    BOOL okIW = PatchIATEntry(mainMod, "GDI32.dll", "CreateFontIndirectW", (void*)Hook_CreateFontIndirectW, (void**)&g_origCreateFontIndirectW);

    XelionLog("[Font] IAT hooks installed -> target='%s' (CreateFontA=%d CreateFontIndirectA=%d CreateFontW=%d CreateFontIndirectW=%d)",
              kTargetFontA, okA, okIA, okW, okIW);
}
