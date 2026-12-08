// Module: patch_window.c
// Purpose: Renames the Fiesta client main window ("FiestaOnline" -> "Xelion Online")
//          and applies an external icon (xelion.ico in the client directory) to the
//          window, title bar, Alt+Tab switcher, and taskbar without needing to
//          recompile the DLL when xelion.ico is replaced.

#include "patch_common.h"
#include <stdio.h>
#include <string.h>

static const char* const kWindowTitle = "Xelion Online";
static const char* const kIconFile    = "xelion.ico";

typedef HWND (WINAPI *PFN_CreateWindowExA)(
    DWORD dwExStyle, LPCSTR lpClassName, LPCSTR lpWindowName, DWORD dwStyle,
    int X, int Y, int nWidth, int nHeight, HWND hWndParent, HMENU hMenu,
    HINSTANCE hInstance, LPVOID lpParam);

typedef BOOL (WINAPI *PFN_SetWindowTextA)(HWND hWnd, LPCSTR lpString);

static PFN_CreateWindowExA g_origCreateWindowExA = NULL;
static PFN_SetWindowTextA  g_origSetWindowTextA  = NULL;

static HICON g_iconBig      = NULL;
static HICON g_iconSmall    = NULL;
static int   g_iconsLoaded  = 0;
static HWND  g_patchedHwnd  = NULL;

HWND XelionGetMainHwnd(void) {
    return g_patchedHwnd;
}

static int ContainsFiestaCaseInsensitive(const char* s) {
    if (!s) return 0;
    const char* needle = "fiesta";
    for (; *s; ++s) {
        size_t i = 0;
        while (needle[i] && s[i]) {
            char a = s[i];
            if (a >= 'A' && a <= 'Z') a = (char)(a - 'A' + 'a');
            if (a != needle[i]) break;
            ++i;
        }
        if (needle[i] == '\0') return 1;
    }
    return 0;
}

static void EnsureIconsLoaded(void) {
    if (g_iconsLoaded) return;
    g_iconsLoaded = 1;

    char icoPath[MAX_PATH];
    DWORD len = GetModuleFileNameA(NULL, icoPath, MAX_PATH);
    if (len == 0 || len >= MAX_PATH) return;

    char* slash = strrchr(icoPath, '\\');
    if (!slash) slash = strrchr(icoPath, '/');
    if (slash) {
        slash[1] = '\0';
    } else {
        icoPath[0] = '\0';
    }

    if (strlen(icoPath) + strlen(kIconFile) + 1 >= MAX_PATH) return;
    strcat(icoPath, kIconFile);

    g_iconBig = (HICON)LoadImageA(
        NULL, icoPath, IMAGE_ICON, 0, 0, LR_LOADFROMFILE | LR_DEFAULTSIZE);
    g_iconSmall = (HICON)LoadImageA(
        NULL, icoPath, IMAGE_ICON,
        GetSystemMetrics(SM_CXSMICON), GetSystemMetrics(SM_CYSMICON),
        LR_LOADFROMFILE);
    if (!g_iconSmall) g_iconSmall = g_iconBig;

    if (g_iconBig || g_iconSmall) {
        XelionLog("[Window] Loaded icon '%s' (big=%p small=%p)",
                  icoPath, (void*)g_iconBig, (void*)g_iconSmall);
    } else {
        XelionLog("[Window] Icon '%s' not found or invalid (err=%lu) -> keeping default icon",
                  icoPath, (unsigned long)GetLastError());
    }
}

static void ApplyTitleAndIcon(HWND hwnd) {
    if (!hwnd || !IsWindow(hwnd)) return;
    EnsureIconsLoaded();

    if (g_origSetWindowTextA) {
        g_origSetWindowTextA(hwnd, kWindowTitle);
    } else {
        SetWindowTextA(hwnd, kWindowTitle);
    }

    if (g_iconBig) {
        SendMessageA(hwnd, WM_SETICON, ICON_BIG, (LPARAM)g_iconBig);
        SetClassLongPtrA(hwnd, GCLP_HICON, (LONG_PTR)g_iconBig);
    }
    if (g_iconSmall) {
        SendMessageA(hwnd, WM_SETICON, ICON_SMALL, (LPARAM)g_iconSmall);
        SetClassLongPtrA(hwnd, GCLP_HICONSM, (LONG_PTR)g_iconSmall);
    }

    // Prevent white WM_ERASEBKGND flash between splash fade-out and first Direct3D9 Present()
    SetClassLongPtrA(hwnd, GCLP_HBRBACKGROUND, (LONG_PTR)GetStockObject(BLACK_BRUSH));

    if (g_patchedHwnd != hwnd) {
        g_patchedHwnd = hwnd;
        XelionLog("[Window] Applied title '%s' and icon to hwnd=%p", kWindowTitle, (void*)hwnd);
    }
}

static HWND WINAPI Hook_CreateWindowExA(
    DWORD dwExStyle, LPCSTR lpClassName, LPCSTR lpWindowName, DWORD dwStyle,
    int X, int Y, int nWidth, int nHeight, HWND hWndParent, HMENU hMenu,
    HINSTANCE hInstance, LPVOID lpParam)
{
    int isMain = (hWndParent == NULL && (dwStyle & WS_CHILD) == 0 &&
                  ContainsFiestaCaseInsensitive(lpWindowName));
    LPCSTR finalTitle = isMain ? kWindowTitle : lpWindowName;

    HWND hwnd = g_origCreateWindowExA(
        dwExStyle, lpClassName, finalTitle, dwStyle,
        X, Y, nWidth, nHeight, hWndParent, hMenu, hInstance, lpParam);

    if (isMain && hwnd) {
        ApplyTitleAndIcon(hwnd);
        PatchSplash_ShowOnWindow(hwnd);
    }
    return hwnd;
}

static BOOL WINAPI Hook_SetWindowTextA(HWND hWnd, LPCSTR lpString) {
    if (ContainsFiestaCaseInsensitive(lpString) || (g_patchedHwnd && hWnd == g_patchedHwnd)) {
        BOOL ok = g_origSetWindowTextA(hWnd, kWindowTitle);
        if (g_patchedHwnd != hWnd) {
            ApplyTitleAndIcon(hWnd);
        }
        return ok;
    }
    return g_origSetWindowTextA(hWnd, lpString);
}

static int PatchUser32IAT(const char* funcName, void* hookFn, void** outOrig) {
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
        if (_stricmp(modName, "USER32.dll") != 0) continue;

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

typedef struct {
    DWORD pid;
    HWND  found;
} FindMainWndCtx;

static BOOL CALLBACK EnumProcFindMainWnd(HWND hwnd, LPARAM lParam) {
    FindMainWndCtx* ctx = (FindMainWndCtx*)lParam;
    DWORD pid = 0;
    GetWindowThreadProcessId(hwnd, &pid);
    if (pid != ctx->pid) return TRUE;
    if (GetWindow(hwnd, GW_OWNER) != NULL) return TRUE;

    char title[128];
    title[0] = '\0';
    GetWindowTextA(hwnd, title, (int)sizeof(title));
    if (ContainsFiestaCaseInsensitive(title) || strcmp(title, kWindowTitle) == 0) {
        ctx->found = hwnd;
        return FALSE;
    }
    if (IsWindowVisible(hwnd) && ctx->found == NULL) {
        ctx->found = hwnd;
    }
    return TRUE;
}

static DWORD WINAPI WindowWatcherThread(LPVOID param) {
    (void)param;
    DWORD pid = GetCurrentProcessId();
    for (int i = 0; i < 60; ++i) {
        Sleep(250);
        FindMainWndCtx ctx = { pid, NULL };
        EnumWindows(EnumProcFindMainWnd, (LPARAM)&ctx);
        if (ctx.found) {
            ApplyTitleAndIcon(ctx.found);
            // Re-apply once more shortly after in case Direct3D/Gamebryo resets window style/title
            Sleep(1000);
            ApplyTitleAndIcon(ctx.found);
            break;
        }
    }
    return 0;
}

void PatchWindow_Install(void) {
    int hCreate = PatchUser32IAT("CreateWindowExA", (void*)Hook_CreateWindowExA, (void**)&g_origCreateWindowExA);
    int hSetTxt = PatchUser32IAT("SetWindowTextA",  (void*)Hook_SetWindowTextA,  (void**)&g_origSetWindowTextA);
    XelionLog("[Window] Installed IAT hooks: CreateWindowExA=%d SetWindowTextA=%d", hCreate, hSetTxt);

    HANDLE th = CreateThread(NULL, 0, WindowWatcherThread, NULL, 0, NULL);
    if (th) CloseHandle(th);
}
