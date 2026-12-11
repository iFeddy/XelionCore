#ifndef XELION_PATCH_COMMON_H
#define XELION_PATCH_COMMON_H

#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <stdint.h>
#include <stddef.h>

// Writes a timestamped/tagged line to xelion_patch.log in the client directory.
void XelionLog(const char* fmt, ...);

// Installs an x86 5-byte relative JMP detour at targetAddr, stealing stealLen (>= 5)
// prologue bytes into an executable trampoline and returning the trampoline pointer.
void* XelionInstallDetour(uintptr_t targetAddr, void* hookFn, size_t stealLen);

// Replaces the 32-bit relative target of an x86 E8 CALL instruction at callAddr.
BOOL XelionPatchCall32(uintptr_t callAddr, void* newTarget);

// Writes raw bytes to an address in the process image (handling VirtualProtect + ICache flush).
BOOL XelionPatchBytes(uintptr_t targetAddr, const void* data, size_t len);

// Module entrypoints (add new patch_*.c modules here)
void PatchBeautyShop_Install(void);
void PatchFont_Install(void);
void PatchLogin_Install(void);
void PatchUltralight_Install(void);
void BridgePackets_Install(void);

// Ultralight UI runtime helpers (implemented in patch_ultralight.c)
BOOL PatchUltralight_HasKeyboardFocus(void);
BOOL PatchUltralight_IsMouseOverUI(void);
BOOL PatchUltralight_IsMouseCaptured(void);
BOOL PatchUltralight_SendGameToJS(const char* eventName, const char* jsonPayload);

// Main-thread JS -> Game event bridge (implemented in bridge_packets.c)
void BridgePackets_OnJSEvent(const char* eventName, const char* jsonPayload);

#endif // XELION_PATCH_COMMON_H
