// XelionCore Client Patch Proxy DLL (dinput8.dll - Win32 x86)
// Entrypoint & DirectInput8Create forwarding; registers all patch_*.c modules.

#include "patch_common.h"
#include <string.h>

typedef HRESULT (WINAPI *PFN_DirectInput8Create)(
    HINSTANCE hinst, DWORD dwVersion, REFIID riidltf, LPVOID* ppvOut, void* punkOuter);

static HMODULE g_realDInput8 = NULL;
static PFN_DirectInput8Create g_realDirectInput8Create = NULL;

static void LoadRealDInput8(void) {
    if (g_realDInput8) return;
    char sysPath[MAX_PATH];
    UINT len = GetSystemDirectoryA(sysPath, MAX_PATH);
    if (len > 0 && len < MAX_PATH - 16) {
        strcat(sysPath, "\\dinput8.dll");
        g_realDInput8 = LoadLibraryA(sysPath);
        if (g_realDInput8) {
            g_realDirectInput8Create =
                (PFN_DirectInput8Create)GetProcAddress(g_realDInput8, "DirectInput8Create");
        }
    }
}

HRESULT WINAPI Proxy_DirectInput8Create(
    HINSTANCE hinst, DWORD dwVersion, REFIID riidltf, LPVOID* ppvOut, void* punkOuter)
{
    LoadRealDInput8();
    if (!g_realDirectInput8Create) {
        return E_FAIL;
    }
    return g_realDirectInput8Create(hinst, dwVersion, riidltf, ppvOut, punkOuter);
}

static void InstallAllPatches(void) {
    PatchBeautyShop_Install();
    PatchFont_Install();
    PatchVanity_Install();
    PatchVoidStorage_Install();
    PatchMailbox_Install();
    PatchLogin_Install();
    PatchWindow_Install();
    PatchLoading_Install();
    PatchHud_Install();
}

BOOL WINAPI DllMain(HINSTANCE hinstDLL, DWORD fdwReason, LPVOID lpvReserved) {
    (void)lpvReserved;
    if (fdwReason == DLL_PROCESS_ATTACH) {
        DisableThreadLibraryCalls(hinstDLL);
        InstallAllPatches();
    } else if (fdwReason == DLL_PROCESS_DETACH) {
        if (g_realDInput8) {
            FreeLibrary(g_realDInput8);
            g_realDInput8 = NULL;
        }
    }
    return TRUE;
}
