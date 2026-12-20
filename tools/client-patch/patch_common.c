#include "patch_common.h"
#include <stdio.h>
#include <stdarg.h>
#include <string.h>

static int g_logChecked = 0;
static int g_logEnabled = 0;

static int IsLoggingEnabled(void) {
    if (!g_logChecked) {
        g_logChecked = 1;
        char path[MAX_PATH];
        DWORD len = GetModuleFileNameA(NULL, path, MAX_PATH);
        if (len > 0 && len < MAX_PATH) {
            char* slash = strrchr(path, '\\');
            if (!slash) slash = strrchr(path, '/');
            if (slash) slash[1] = '\0';
            else path[0] = '\0';
            if (strlen(path) + 20 < MAX_PATH) {
                strcat(path, "rescore\\debug.flag");
                DWORD attrs = GetFileAttributesA(path);
                if (attrs != INVALID_FILE_ATTRIBUTES && !(attrs & FILE_ATTRIBUTE_DIRECTORY)) {
                    g_logEnabled = 1;
                }
            }
        }
    }
    return g_logEnabled;
}

void XelionLog(const char* fmt, ...) {
    if (!IsLoggingEnabled()) return;
    FILE* f = fopen("xelion_patch.log", "a");
    if (!f) return;
    va_list ap;
    va_start(ap, fmt);
    vfprintf(f, fmt, ap);
    fprintf(f, "\n");
    va_end(ap);
    fclose(f);
}

void* XelionInstallDetour(uintptr_t targetAddr, void* hookFn, size_t stealLen) {
    if (stealLen < 5) return NULL;

    uint8_t* tramp = (uint8_t*)VirtualAlloc(
        NULL, stealLen + 5, MEM_COMMIT | MEM_RESERVE, PAGE_EXECUTE_READWRITE);
    if (!tramp) return NULL;

    memcpy(tramp, (void*)targetAddr, stealLen);
    tramp[stealLen] = 0xE9;
    *(int32_t*)(tramp + stealLen + 1) =
        (int32_t)((targetAddr + stealLen) - ((uintptr_t)tramp + stealLen + 5));

    DWORD oldProt = 0;
    if (!VirtualProtect((void*)targetAddr, stealLen, PAGE_EXECUTE_READWRITE, &oldProt)) {
        return NULL;
    }
    uint8_t* dst = (uint8_t*)targetAddr;
    dst[0] = 0xE9;
    *(int32_t*)(dst + 1) = (int32_t)((uintptr_t)hookFn - (targetAddr + 5));
    for (size_t i = 5; i < stealLen; i++) {
        dst[i] = 0x90;
    }
    VirtualProtect((void*)targetAddr, stealLen, oldProt, &oldProt);
    FlushInstructionCache(GetCurrentProcess(), (void*)targetAddr, stealLen);
    return tramp;
}

BOOL XelionPatchCall32(uintptr_t callAddr, void* newTarget) {
    uint8_t* p = (uint8_t*)callAddr;
    if (p[0] != 0xE8) return FALSE;

    DWORD oldProt = 0;
    if (!VirtualProtect(p, 5, PAGE_EXECUTE_READWRITE, &oldProt)) return FALSE;
    *(int32_t*)(p + 1) = (int32_t)((uintptr_t)newTarget - (callAddr + 5));
    VirtualProtect(p, 5, oldProt, &oldProt);
    FlushInstructionCache(GetCurrentProcess(), p, 5);
    return TRUE;
}

BOOL XelionPatchBytes(uintptr_t targetAddr, const void* data, size_t len) {
    DWORD oldProt = 0;
    if (!VirtualProtect((void*)targetAddr, len, PAGE_EXECUTE_READWRITE, &oldProt)) return FALSE;
    memcpy((void*)targetAddr, data, len);
    VirtualProtect((void*)targetAddr, len, oldProt, &oldProt);
    FlushInstructionCache(GetCurrentProcess(), (void*)targetAddr, len);
    return TRUE;
}
