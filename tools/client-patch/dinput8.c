// XelionCore Client Patch Proxy DLL (dinput8.dll - Win32 x86)
// Entrypoint & DirectInput8Create forwarding; registers all patch_*.c modules.

#include "patch_common.h"
#include <string.h>

typedef HRESULT (WINAPI *PFN_DirectInput8Create)(
    HINSTANCE hinst, DWORD dwVersion, REFIID riidltf, LPVOID* ppvOut, void* punkOuter);

typedef HRESULT (WINAPI *PFN_DInput8_CreateDevice)(
    void* self, REFGUID rguid, void** lplpDirectInputDevice, void* pUnkOuter);

typedef HRESULT (WINAPI *PFN_DIDevice8_GetDeviceState)(
    void* self, DWORD cbData, LPVOID lpvData);

static HMODULE g_realDInput8 = NULL;
static PFN_DirectInput8Create g_realDirectInput8Create = NULL;
static PFN_DInput8_CreateDevice g_origCreateDevice = NULL;
static PFN_DIDevice8_GetDeviceState g_origGetDeviceState = NULL;
static volatile LONG g_dinputHooked = 0;
static volatile LONG g_deviceHooked = 0;

static void* HookComVtableSlot(void** vtable, size_t index, void* hookFn) {
    DWORD oldProt = 0;
    if (!VirtualProtect(&vtable[index], sizeof(void*), PAGE_READWRITE, &oldProt)) {
        return NULL;
    }
    void* orig = vtable[index];
    vtable[index] = hookFn;
    VirtualProtect(&vtable[index], sizeof(void*), oldProt, &oldProt);
    return orig;
}

static HRESULT WINAPI Hook_DIDevice8_GetDeviceState(void* self, DWORD cbData, LPVOID lpvData) {
    HRESULT hr = g_origGetDeviceState(self, cbData, lpvData);
    // Standard DirectInput8 keyboard state buffer is 256 bytes (c_dfDIKeyboard).
    // When Vue UI has keyboard focus (e.g. typing in an <input>), suppress game key polling.
    if (SUCCEEDED(hr) && cbData == 256 && lpvData != NULL && PatchUltralight_HasKeyboardFocus()) {
        memset(lpvData, 0, cbData);
    }
    return hr;
}

static HRESULT WINAPI Hook_DInput8_CreateDevice(
    void* self, REFGUID rguid, void** lplpDirectInputDevice, void* pUnkOuter)
{
    HRESULT hr = g_origCreateDevice(self, rguid, lplpDirectInputDevice, pUnkOuter);
    if (SUCCEEDED(hr) && lplpDirectInputDevice != NULL && *lplpDirectInputDevice != NULL) {
        if (InterlockedCompareExchange(&g_deviceHooked, 1, 0) == 0) {
            void** vtable = *(void***)(*lplpDirectInputDevice);
            // IDirectInputDevice8::GetDeviceState is vtable index 9
            g_origGetDeviceState = (PFN_DIDevice8_GetDeviceState)HookComVtableSlot(
                vtable, 9, (void*)Hook_DIDevice8_GetDeviceState);
            if (g_origGetDeviceState) {
                XelionLog("[DInput8] VTable-hooked IDirectInputDevice8::GetDeviceState @ 0x%08X",
                          (unsigned)(uintptr_t)g_origGetDeviceState);
            }
        }
    }
    return hr;
}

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
    HRESULT hr = g_realDirectInput8Create(hinst, dwVersion, riidltf, ppvOut, punkOuter);
    if (SUCCEEDED(hr) && ppvOut != NULL && *ppvOut != NULL) {
        if (InterlockedCompareExchange(&g_dinputHooked, 1, 0) == 0) {
            void** vtable = *(void***)(*ppvOut);
            // IDirectInput8::CreateDevice is vtable index 3
            g_origCreateDevice = (PFN_DInput8_CreateDevice)HookComVtableSlot(
                vtable, 3, (void*)Hook_DInput8_CreateDevice);
            if (g_origCreateDevice) {
                XelionLog("[DInput8] VTable-hooked IDirectInput8::CreateDevice @ 0x%08X",
                          (unsigned)(uintptr_t)g_origCreateDevice);
            }
        }
    }
    return hr;
}

static void InstallAllPatches(void) {
    PatchBeautyShop_Install();
    PatchFont_Install();
    PatchLogin_Install();
    PatchUltralight_Install();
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
