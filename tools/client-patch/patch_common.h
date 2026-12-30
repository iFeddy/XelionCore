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

// Shared helpers exported by patch_vanity.c (AstraClient UI & Zone network)
void  XelionSetWidgetVisible(void* w, int visible);
void  XelionSetWidgetDrawOnly(void* w, int visible);
void  XelionSetEquipSlotVisible(void* w, int visible);
void  XelionSetRefCountedItem(void** slotPtr, void* newObj);
void  XelionSendZonePacket(void* gameMgr, uint16_t opcode, const void* payload, uint32_t len);
void  XelionSendItemReloc(void* gameMgr, uint16_t fromLoc, uint16_t toLoc);
void* XelionGetInvWin(void);
void* XelionGetGameMgr(void);

// Module entrypoints (add new patch_*.c modules here)
void PatchBeautyShop_Install(void);
void PatchFont_Install(void);
void PatchVanity_Install(void);
void PatchVoidStorage_Install(void);
void PatchMailbox_Install(void);
void PatchLogin_Install(void);
void PatchWindow_Install(void);
void PatchLoading_Install(void);
void PatchHud_Install(void);
void PatchSplash_ShowOnWindow(HWND hwnd);
HWND XelionGetMainHwnd(void);
void PatchUltralight_Install(void);
void BridgePackets_Install(void);

// Ultralight UI runtime helpers (implemented in patch_ultralight.c)
BOOL PatchUltralight_HasKeyboardFocus(void);
BOOL PatchUltralight_IsMouseOverUI(void);
BOOL PatchUltralight_IsMouseCaptured(void);
BOOL PatchUltralight_SendGameToJS(const char* eventName, const char* jsonPayload);
void PatchUltralight_RenderPreUI(void* d3dDevice);
void PatchUltralight_SetOpenWindowCount(int count);
BOOL PatchUltralight_ShouldSuppressEscape(void);

// Main-thread JS -> Game event bridge (implemented in bridge_packets.c)
void BridgePackets_OnJSEvent(const char* eventName, const char* jsonPayload);
void BridgePackets_SendWaterClickProbe(HWND hwnd, int mx, int my);

// Floating pet owner nameplate tag (<de Nombre>) rendered with D3D9 ID3DXFont (patch_pet_tag.c)
void PatchPetTag_Install(void);
void PatchPetTag_Set(uint16_t handle, const char* owner);
void PatchPetTag_Remove(uint16_t handle);
void PatchPetTag_Clear(void);
void PatchPetTag_OnSetTransform(DWORD state, const float* mat);
void PatchPetTag_Render(void* d3dDevice);
void PatchPetTag_OnLostDevice(void);
void PatchPetTag_OnResetDevice(void);

// Shared InventoryWin / ItemMgr callbacks invoked by patch_vanity.c
void PatchVoidStorage_OnInvCreate(void* invWin, void* chrInvNif, int frameBaseX, int frameBaseY);
void PatchVoidStorage_OnRefreshEquipPanel(void* invWin);
int  PatchVoidStorage_OnCommand(void* invWin, uint32_t cmdId);
int  PatchVoidStorage_OnSlotUpdate(void* slotWidget);
int  PatchVoidStorage_OnSlotDblClick(void* invWin, int slotId);
int  PatchVoidStorage_OnSlotClick(void* invWin, int slotId);
int  PatchVoidStorage_OnLoadClientItems(const uint8_t* pkt);
void PatchVoidStorage_OnClearAll(void);

void PatchMailbox_OnInvCreate(void* invWin, void* chrInvNif, int frameBaseX, int frameBaseY);
void PatchMailbox_OnRefreshEquipPanel(void* invWin);
int  PatchMailbox_OnCommand(void* invWin, uint32_t cmdId);
int  PatchMailbox_OnSlotUpdate(void* slotWidget);
int  PatchMailbox_OnSlotDblClick(void* invWin, int slotId);
int  PatchMailbox_OnSlotClick(void* invWin, int slotId);
void PatchMailbox_OnClearAll(void);

#endif // XELION_PATCH_COMMON_H
