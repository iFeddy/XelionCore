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

typedef HRESULT (WINAPI *PFN_DIDevice8_GetDeviceData)(
    void* self, DWORD cbObjectData, LPVOID rgdod, LPDWORD pdwInOut, DWORD dwFlags);

static HMODULE g_realDInput8 = NULL;
static PFN_DirectInput8Create g_realDirectInput8Create = NULL;
static PFN_DInput8_CreateDevice g_origCreateDevice = NULL;
static PFN_DIDevice8_GetDeviceState g_origGetDeviceState = NULL;
static PFN_DIDevice8_GetDeviceData g_origGetDeviceData = NULL;
static volatile LONG g_dinputHooked = 0;

static void* HookComVtableSlot(void** vtable, size_t index, void* hookFn) {
    DWORD oldProt = 0;
    if (!VirtualProtect(&vtable[index], sizeof(void*), PAGE_READWRITE, &oldProt)) {
        return NULL;
    }
    void* orig = vtable[index];
    if (orig != hookFn) {
        vtable[index] = hookFn;
    }
    VirtualProtect(&vtable[index], sizeof(void*), oldProt, &oldProt);
    return orig;
}

static HRESULT WINAPI Hook_DIDevice8_GetDeviceData(
    void* self, DWORD cbObjectData, LPVOID rgdod, LPDWORD pdwInOut, DWORD dwFlags)
{
    HRESULT hr = g_origGetDeviceData(self, cbObjectData, rgdod, pdwInOut, dwFlags);
    // Gamebryo's NiInputDI8Mouse reads buffered mouse events via GetDeviceData (cbObjectData == 0x14).
    // DIDEVICEOBJECTDATA starts with DWORD dwOfs: 0=X, 4=Y, 8=Z(wheel), 12..19=Buttons.
    if (SUCCEEDED(hr) && cbObjectData >= 16 && rgdod != NULL && pdwInOut != NULL && *pdwInOut > 0) {
        if (PatchUltralight_IsMouseOverUI()) {
            BOOL captured = PatchUltralight_IsMouseCaptured();
            uint8_t* base = (uint8_t*)rgdod;
            DWORD count = *pdwInOut;
            DWORD kept = 0;
            for (DWORD i = 0; i < count; ++i) {
                uint8_t* item = base + (size_t)i * cbObjectData;
                DWORD dwOfs = *(const DWORD*)item;
                // Drop all wheel/button events (dwOfs >= 8), and also X/Y while dragging a modal.
                BOOL drop = (dwOfs >= 8) || captured;
                if (!drop) {
                    if (kept != i) {
                        memcpy(base + (size_t)kept * cbObjectData, item, cbObjectData);
                    }
                    kept++;
                }
            }
            *pdwInOut = kept;
        }
    }
    return hr;
}

static HRESULT WINAPI Hook_DIDevice8_GetDeviceState(void* self, DWORD cbData, LPVOID lpvData) {
    HRESULT hr = g_origGetDeviceState(self, cbData, lpvData);
    if (SUCCEEDED(hr) && lpvData != NULL) {
        // Standard DirectInput8 keyboard state buffer is 256 bytes (c_dfDIKeyboard).
        // When Vue UI has keyboard focus (e.g. typing in an <input>), suppress game key polling.
        if (cbData == 256) {
            if (PatchUltralight_HasKeyboardFocus()) {
                memset(lpvData, 0, cbData);
            } else if (PatchUltralight_ShouldSuppressEscape()) {
                // DIK_ESCAPE == 0x01: let Ultralight close its top window before Fiesta opens SystemWin.
                ((uint8_t*)lpvData)[0x01] = 0;
            }
        }
        // Standard DirectInput8 mouse state buffer is 16 bytes (DIMOUSESTATE) or 20 bytes (DIMOUSESTATE2).
        else if ((cbData == 16 || cbData == 20) && PatchUltralight_IsMouseOverUI()) {
            uint8_t* bytes = (uint8_t*)lpvData;
            if (PatchUltralight_IsMouseCaptured()) {
                memset(bytes, 0, cbData);
            } else {
                memset(bytes + 8, 0, cbData - 8);
            }
        }
    }
    return hr;
}

static HRESULT WINAPI Hook_DInput8_CreateDevice(
    void* self, REFGUID rguid, void** lplpDirectInputDevice, void* pUnkOuter)
{
    HRESULT hr = g_origCreateDevice(self, rguid, lplpDirectInputDevice, pUnkOuter);
    if (SUCCEEDED(hr) && lplpDirectInputDevice != NULL && *lplpDirectInputDevice != NULL) {
        void** vtable = *(void***)(*lplpDirectInputDevice);
        // IDirectInputDevice8::GetDeviceState is vtable index 9; GetDeviceData is vtable index 10.
        void* origState = HookComVtableSlot(vtable, 9, (void*)Hook_DIDevice8_GetDeviceState);
        void* origData  = HookComVtableSlot(vtable, 10, (void*)Hook_DIDevice8_GetDeviceData);
        if (origState != (void*)Hook_DIDevice8_GetDeviceState) {
            g_origGetDeviceState = (PFN_DIDevice8_GetDeviceState)origState;
            XelionLog("[DInput8] VTable-hooked GetDeviceState @ 0x%08X", (unsigned)(uintptr_t)origState);
        }
        if (origData != (void*)Hook_DIDevice8_GetDeviceData) {
            g_origGetDeviceData = (PFN_DIDevice8_GetDeviceData)origData;
            XelionLog("[DInput8] VTable-hooked GetDeviceData @ 0x%08X", (unsigned)(uintptr_t)origData);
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
    PatchVanity_Install();
    PatchVoidStorage_Install();
    PatchMailbox_Install();
    PatchLogin_Install();
    PatchWindow_Install();
    PatchLoading_Install();
    PatchHud_Install();
    PatchPetTag_Install();
    PatchUltralight_Install();
    BridgePackets_Install();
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
