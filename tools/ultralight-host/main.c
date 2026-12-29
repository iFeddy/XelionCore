// XelionCore — Out-of-Process Ultralight 2.0 UI Host (Win64 x64, pure C)
//
// Runs as a child process of Fiesta.bin (Win32 x86) inside bin/Client/rescore/.
// Renders HTML/CSS/JS (Vue 3 + Tailwind + Vite) onto a CPU ULBitmapSurface and
// publishes double-buffered BGRA32 frames to Shared Memory (XelionFBHeader).
// Exchanges input, resize, focus, and JSON bridge events over a Named Pipe.

#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <mmsystem.h>

#include <ctype.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include <JavaScriptCore/JavaScript.h>
#include <Ultralight/CAPI.h>

#include "../client-patch/patch_ultralight_ipc.h"
#include "game_assets.h"

typedef struct HostState {
    DWORD        gamePid;
    uint32_t     width;
    uint32_t     height;
    uint32_t     generation;
    bool         standalone;
    bool         running;

    char         rescoreDir[MAX_PATH];
    char         initialUrl[1024];

    HANDLE       hParent;
    HANDLE       hPipe;

    HANDLE       hFbMap;
    uint8_t*     fbBase;
    XelionFBHeader* fbHdr;
    size_t       fbSize;

    ULRenderer   renderer;
    ULView       view;

    uint8_t*     rxBuf;
} HostState;

static HostState g_host;

// ---------------------------------------------------------------------------
// Logging
// ---------------------------------------------------------------------------
static void HostLog(const char* fmt, ...) {
    va_list ap;
    fprintf(stderr, "[xelion-ui-host] ");
    va_start(ap, fmt);
    vfprintf(stderr, fmt, ap);
    va_end(ap);
    fprintf(stderr, "\n");
    fflush(stderr);
}

// ---------------------------------------------------------------------------
// Named Pipe I/O helpers
// ---------------------------------------------------------------------------
static bool PipeWriteAll(HANDLE hPipe, const void* data, size_t len) {
    if (hPipe == INVALID_HANDLE_VALUE || hPipe == NULL) return false;
    const uint8_t* ptr = (const uint8_t*)data;
    size_t remaining = len;
    while (remaining > 0) {
        DWORD written = 0;
        if (!WriteFile(hPipe, ptr, (DWORD)remaining, &written, NULL)) {
            return false;
        }
        if (written == 0) return false;
        ptr += written;
        remaining -= written;
    }
    return true;
}

static bool PipeReadAll(HANDLE hPipe, void* data, size_t len) {
    if (hPipe == INVALID_HANDLE_VALUE || hPipe == NULL) return false;
    uint8_t* ptr = (uint8_t*)data;
    size_t remaining = len;
    while (remaining > 0) {
        DWORD got = 0;
        if (!ReadFile(hPipe, ptr, (DWORD)remaining, &got, NULL)) {
            return false;
        }
        if (got == 0) return false;
        ptr += got;
        remaining -= got;
    }
    return true;
}

static bool PipeSendMsg(uint32_t type, const void* payload, uint32_t payloadLen) {
    if (g_host.standalone || g_host.hPipe == INVALID_HANDLE_VALUE) return true;
    XelionIpcHeader hdr;
    hdr.type = type;
    hdr.payloadLen = payloadLen;
    if (!PipeWriteAll(g_host.hPipe, &hdr, sizeof(hdr))) return false;
    if (payloadLen > 0 && payload != NULL) {
        if (!PipeWriteAll(g_host.hPipe, payload, payloadLen)) return false;
    }
    return true;
}

static bool PipeSendEvent(uint32_t type, const char* eventName, size_t nameLen,
                          const char* jsonData, size_t dataLen) {
    if (g_host.standalone || g_host.hPipe == INVALID_HANDLE_VALUE) return true;
    if (nameLen > 0xFFFFu) return false;
    size_t totalPayload = sizeof(XelionIpcEventHeader) + nameLen + dataLen;
    if (totalPayload > XELION_UI_MAX_PAYLOAD_BYTES) return false;

    XelionIpcHeader hdr;
    hdr.type = type;
    hdr.payloadLen = (uint32_t)totalPayload;

    XelionIpcEventHeader evt;
    evt.nameLen = (uint16_t)nameLen;
    evt.reserved = 0;
    evt.dataLen = (uint32_t)dataLen;

    if (!PipeWriteAll(g_host.hPipe, &hdr, sizeof(hdr))) return false;
    if (!PipeWriteAll(g_host.hPipe, &evt, sizeof(evt))) return false;
    if (nameLen > 0 && !PipeWriteAll(g_host.hPipe, eventName, nameLen)) return false;
    if (dataLen > 0 && !PipeWriteAll(g_host.hPipe, jsonData, dataLen)) return false;
    return true;
}

// ---------------------------------------------------------------------------
// Shared Memory double-buffered framebuffer
// ---------------------------------------------------------------------------
static void DestroyFBMapping(HANDLE* phMap, uint8_t** ppBase) {
    if (*ppBase != NULL) {
        UnmapViewOfFile(*ppBase);
        *ppBase = NULL;
    }
    if (*phMap != NULL) {
        CloseHandle(*phMap);
        *phMap = NULL;
    }
}

static bool CreateFBMapping(DWORD pid, uint32_t generation, uint32_t width, uint32_t height,
                            HANDLE* outMap, uint8_t** outBase, size_t* outSize) {
    if (width == 0 || height == 0 || width > 8192 || height > 8192) {
        HostLog("Invalid framebuffer dimensions: %ux%u", width, height);
        return false;
    }

    uint32_t stride = width * 4u;
    size_t slotSize = (size_t)stride * (size_t)height;
    size_t headerSize = sizeof(XelionFBHeader); // 64 bytes
    size_t totalSize = headerSize + slotSize * 2u;

    char mapName[128];
    snprintf(mapName, sizeof(mapName), XELION_UI_FB_NAME_FMT, (unsigned long)pid, generation);

    DWORD sizeHigh = (DWORD)((uint64_t)totalSize >> 32);
    DWORD sizeLow  = (DWORD)(totalSize & 0xFFFFFFFFu);

    HANDLE hMap = CreateFileMappingA(
        INVALID_HANDLE_VALUE, NULL, PAGE_READWRITE, sizeHigh, sizeLow, mapName);
    if (hMap == NULL) {
        HostLog("CreateFileMappingA(%s) failed: %lu", mapName, GetLastError());
        return false;
    }

    uint8_t* base = (uint8_t*)MapViewOfFile(hMap, FILE_MAP_ALL_ACCESS, 0, 0, totalSize);
    if (base == NULL) {
        HostLog("MapViewOfFile(%s) failed: %lu", mapName, GetLastError());
        CloseHandle(hMap);
        return false;
    }

    memset(base, 0, totalSize);
    XelionFBHeader* hdr = (XelionFBHeader*)base;
    hdr->magic         = XELION_UI_FB_MAGIC;
    hdr->version       = XELION_UI_IPC_VERSION;
    hdr->generation    = generation;
    hdr->width         = width;
    hdr->height        = height;
    hdr->stride        = stride;
    hdr->activeSlot    = 0;
    hdr->frameSeq      = 0;
    hdr->dirtyX        = 0;
    hdr->dirtyY        = 0;
    hdr->dirtyW        = (int32_t)width;
    hdr->dirtyH        = (int32_t)height;
    hdr->slotOffset[0] = (uint32_t)headerSize;
    hdr->slotOffset[1] = (uint32_t)(headerSize + slotSize);
    hdr->reserved[0]   = 0;
    hdr->reserved[1]   = 0;

    *outMap  = hMap;
    *outBase = base;
    *outSize = totalSize;
    HostLog("Created SharedMemory %s (%ux%u, %zu bytes)", mapName, width, height, totalSize);
    return true;
}

static void PublishSurface(bool forceFull) {
    if (g_host.view == NULL || g_host.fbHdr == NULL) return;

    ULSurface surface = ulViewGetSurface(g_host.view);
    if (surface == NULL) return;

    ULIntRect dirty = ulSurfaceGetDirtyBounds(surface);
    bool needPublish = forceFull || (g_host.fbHdr->frameSeq == 0) || !ulIntRectIsEmpty(dirty);
    if (!needPublish) return;

    ULBitmap bmp = ulBitmapSurfaceGetBitmap((ULBitmapSurface)surface);
    if (bmp == NULL) return;

    uint32_t bmpW = ulBitmapGetWidth(bmp);
    uint32_t bmpH = ulBitmapGetHeight(bmp);
    uint32_t bmpRowBytes = ulBitmapGetRowBytes(bmp);
    if (bmpW == 0 || bmpH == 0) {
        return;
    }

    void* srcPixels = ulBitmapLockPixels(bmp);
    if (srcPixels == NULL) {
        ulSurfaceClearDirtyBounds(surface);
        return;
    }

    XelionFBHeader* hdr = g_host.fbHdr;
    uint32_t nextSlot = hdr->activeSlot ^ 1u;
    uint8_t* dstPixels = g_host.fbBase + hdr->slotOffset[nextSlot];
    uint32_t dstStride = hdr->stride;
    uint32_t copyH = (bmpH < g_host.height) ? bmpH : g_host.height;
    uint32_t copyRowBytes = (bmpRowBytes < dstStride) ? bmpRowBytes : dstStride;

    // Copy frame into inactive slot so alpha hit-testing in the client
    // always sees a consistent full-frame buffer on activeSlot.
    if (bmpRowBytes == dstStride && bmpH == g_host.height) {
        memcpy(dstPixels, srcPixels, (size_t)dstStride * (size_t)copyH);
    } else {
        const uint8_t* srcRow = (const uint8_t*)srcPixels;
        uint8_t* dstRow = dstPixels;
        for (uint32_t y = 0; y < copyH; ++y) {
            memcpy(dstRow, srcRow, copyRowBytes);
            srcRow += bmpRowBytes;
            dstRow += dstStride;
        }
    }

    ulBitmapUnlockPixels(bmp);
    ulSurfaceClearDirtyBounds(surface);

    int32_t dx = dirty.left;
    int32_t dy = dirty.top;
    int32_t dr = dirty.right;
    int32_t db = dirty.bottom;
    if (forceFull || ulIntRectIsEmpty(dirty)) {
        dx = 0; dy = 0; dr = (int32_t)bmpW; db = (int32_t)bmpH;
    }
    if (dx < 0) dx = 0;
    if (dy < 0) dy = 0;
    if (dr > (int32_t)bmpW) dr = (int32_t)bmpW;
    if (db > (int32_t)bmpH) db = (int32_t)bmpH;

    hdr->dirtyX = dx;
    hdr->dirtyY = dy;
    hdr->dirtyW = (dr > dx) ? (dr - dx) : 0;
    hdr->dirtyH = (db > dy) ? (db - dy) : 0;

    // Atomic flip + sequence bump with full memory fence
    InterlockedExchange((volatile LONG*)&hdr->activeSlot, (LONG)nextSlot);
    InterlockedIncrement((volatile LONG*)&hdr->frameSeq);
}

// ---------------------------------------------------------------------------
// JavaScriptCore Bridge (window.xelion.send / setKeyboardFocus / __dispatch)
// ---------------------------------------------------------------------------
static char* JSValueToUtf8Alloc(JSContextRef ctx, JSValueRef val, size_t* outLen) {
    JSStringRef jsStr = JSValueToStringCopy(ctx, val, NULL);
    if (jsStr == NULL) return NULL;
    size_t maxBytes = JSStringGetMaximumUTF8CStringSize(jsStr);
    char* buf = (char*)malloc(maxBytes);
    if (buf == NULL) {
        JSStringRelease(jsStr);
        return NULL;
    }
    size_t written = JSStringGetUTF8CString(jsStr, buf, maxBytes);
    JSStringRelease(jsStr);
    if (outLen != NULL) {
        *outLen = (written > 0) ? (written - 1) : 0;
    }
    return buf;
}

static JSValueRef JSBridge_Send(JSContextRef ctx, JSObjectRef function, JSObjectRef thisObject,
                                size_t argumentCount, const JSValueRef arguments[],
                                JSValueRef* exception) {
    (void)function;
    (void)thisObject;
    (void)exception;

    if (argumentCount < 1) {
        return JSValueMakeUndefined(ctx);
    }

    size_t nameLen = 0;
    char* eventName = JSValueToUtf8Alloc(ctx, arguments[0], &nameLen);
    if (eventName == NULL) {
        return JSValueMakeUndefined(ctx);
    }

    size_t dataLen = 0;
    char* jsonData = NULL;
    if (argumentCount >= 2 && !JSValueIsUndefined(ctx, arguments[1]) && !JSValueIsNull(ctx, arguments[1])) {
        jsonData = JSValueToUtf8Alloc(ctx, arguments[1], &dataLen);
    }

    PipeSendEvent(XELION_IPC_JS_TO_GAME, eventName, nameLen,
                  jsonData ? jsonData : "{}", jsonData ? dataLen : 2);

    free(eventName);
    free(jsonData);
    return JSValueMakeUndefined(ctx);
}

static JSValueRef JSBridge_SetKeyboardFocus(JSContextRef ctx, JSObjectRef function,
                                            JSObjectRef thisObject, size_t argumentCount,
                                            const JSValueRef arguments[], JSValueRef* exception) {
    (void)function;
    (void)thisObject;
    (void)exception;

    bool focused = (argumentCount >= 1) ? JSValueToBoolean(ctx, arguments[0]) : false;
    XelionIpcFocus msg;
    msg.hasKeyboardFocus = focused ? 1u : 0u;
    msg.reserved[0] = 0;
    msg.reserved[1] = 0;
    msg.reserved[2] = 0;
    PipeSendMsg(XELION_IPC_EVT_FOCUS, &msg, sizeof(msg));
    return JSValueMakeUndefined(ctx);
}

static JSValueRef JSReturnGameAssetJson(JSContextRef ctx, const char* virtualPath) {
    size_t sz = 0;
    uint8_t* raw = GameAssets_Open(virtualPath, strlen(virtualPath), &sz);
    if (!raw || sz == 0) {
        free(raw);
        return JSValueMakeNull(ctx);
    }
    char* nulTerm = (char*)malloc(sz + 1);
    if (!nulTerm) {
        free(raw);
        return JSValueMakeNull(ctx);
    }
    memcpy(nulTerm, raw, sz);
    nulTerm[sz] = '\0';
    free(raw);

    JSStringRef jstr = JSStringCreateWithUTF8CString(nulTerm);
    free(nulTerm);
    JSValueRef val = JSValueMakeFromJSONString(ctx, jstr);
    JSStringRelease(jstr);
    return val ? val : JSValueMakeNull(ctx);
}

static JSValueRef JSBridge_GetItemByInx(JSContextRef ctx, JSObjectRef function,
                                        JSObjectRef thisObject, size_t argumentCount,
                                        const JSValueRef arguments[], JSValueRef* exception) {
    (void)function;
    (void)thisObject;
    (void)exception;
    if (argumentCount < 1) return JSValueMakeNull(ctx);
    JSStringRef s = JSValueToStringCopy(ctx, arguments[0], NULL);
    if (!s) return JSValueMakeNull(ctx);
    char inx[64];
    JSStringGetUTF8CString(s, inx, sizeof(inx));
    JSStringRelease(s);
    char vpath[128];
    snprintf(vpath, sizeof(vpath), "game-asset/item/inx/%s.json", inx);
    return JSReturnGameAssetJson(ctx, vpath);
}

static JSValueRef JSBridge_GetItemById(JSContextRef ctx, JSObjectRef function,
                                       JSObjectRef thisObject, size_t argumentCount,
                                       const JSValueRef arguments[], JSValueRef* exception) {
    (void)function;
    (void)thisObject;
    (void)exception;
    if (argumentCount < 1) return JSValueMakeNull(ctx);
    double num = JSValueToNumber(ctx, arguments[0], NULL);
    if (num <= 0 || num > 65535) return JSValueMakeNull(ctx);
    char vpath[64];
    snprintf(vpath, sizeof(vpath), "game-asset/item/id/%u.json", (unsigned)num);
    return JSReturnGameAssetJson(ctx, vpath);
}

static JSValueRef JSBridge_GetMobByInx(JSContextRef ctx, JSObjectRef function,
                                       JSObjectRef thisObject, size_t argumentCount,
                                       const JSValueRef arguments[], JSValueRef* exception) {
    (void)function;
    (void)thisObject;
    (void)exception;
    if (argumentCount < 1) return JSValueMakeNull(ctx);
    JSStringRef s = JSValueToStringCopy(ctx, arguments[0], NULL);
    if (!s) return JSValueMakeNull(ctx);
    char inx[64];
    JSStringGetUTF8CString(s, inx, sizeof(inx));
    JSStringRelease(s);
    char vpath[128];
    snprintf(vpath, sizeof(vpath), "game-asset/mob/inx/%s.json", inx);
    return JSReturnGameAssetJson(ctx, vpath);
}

static JSValueRef JSBridge_GetMobById(JSContextRef ctx, JSObjectRef function,
                                      JSObjectRef thisObject, size_t argumentCount,
                                      const JSValueRef arguments[], JSValueRef* exception) {
    (void)function;
    (void)thisObject;
    (void)exception;
    if (argumentCount < 1) return JSValueMakeNull(ctx);
    double num = JSValueToNumber(ctx, arguments[0], NULL);
    if (num < 0 || num > 65535) return JSValueMakeNull(ctx);
    char vpath[64];
    snprintf(vpath, sizeof(vpath), "game-asset/mob/id/%u.json", (unsigned)num);
    return JSReturnGameAssetJson(ctx, vpath);
}

static void RegisterXelionJSBridge(ULView view) {
    JSContextRef ctx = ulViewLockJSContext(view);
    if (ctx == NULL) return;

    JSObjectRef globalObj = JSContextGetGlobalObject(ctx);
    JSStringRef xelionKey = JSStringCreateWithUTF8CString("xelion");

    JSValueRef existing = JSObjectGetProperty(ctx, globalObj, xelionKey, NULL);
    JSObjectRef xelionObj = NULL;
    if (JSValueIsObject(ctx, existing)) {
        xelionObj = JSValueToObject(ctx, existing, NULL);
    } else {
        xelionObj = JSObjectMake(ctx, NULL, NULL);
        JSObjectSetProperty(ctx, globalObj, xelionKey, xelionObj, kJSPropertyAttributeNone, NULL);
    }

    JSStringRef sendName = JSStringCreateWithUTF8CString("send");
    JSObjectRef sendFn = JSObjectMakeFunctionWithCallback(ctx, sendName, JSBridge_Send);
    JSObjectSetProperty(ctx, xelionObj, sendName, sendFn, kJSPropertyAttributeNone, NULL);
    JSStringRelease(sendName);

    JSStringRef focusName = JSStringCreateWithUTF8CString("setKeyboardFocus");
    JSObjectRef focusFn = JSObjectMakeFunctionWithCallback(ctx, focusName, JSBridge_SetKeyboardFocus);
    JSObjectSetProperty(ctx, xelionObj, focusName, focusFn, kJSPropertyAttributeNone, NULL);
    JSStringRelease(focusName);

    JSStringRef getInxName = JSStringCreateWithUTF8CString("getItemByInx");
    JSObjectRef getInxFn = JSObjectMakeFunctionWithCallback(ctx, getInxName, JSBridge_GetItemByInx);
    JSObjectSetProperty(ctx, xelionObj, getInxName, getInxFn, kJSPropertyAttributeNone, NULL);
    JSStringRelease(getInxName);

    JSStringRef getIdName = JSStringCreateWithUTF8CString("getItemById");
    JSObjectRef getIdFn = JSObjectMakeFunctionWithCallback(ctx, getIdName, JSBridge_GetItemById);
    JSObjectSetProperty(ctx, xelionObj, getIdName, getIdFn, kJSPropertyAttributeNone, NULL);
    JSStringRelease(getIdName);

    JSStringRef getMobInxName = JSStringCreateWithUTF8CString("getMobByInx");
    JSObjectRef getMobInxFn = JSObjectMakeFunctionWithCallback(ctx, getMobInxName, JSBridge_GetMobByInx);
    JSObjectSetProperty(ctx, xelionObj, getMobInxName, getMobInxFn, kJSPropertyAttributeNone, NULL);
    JSStringRelease(getMobInxName);

    JSStringRef getMobIdName = JSStringCreateWithUTF8CString("getMobById");
    JSObjectRef getMobIdFn = JSObjectMakeFunctionWithCallback(ctx, getMobIdName, JSBridge_GetMobById);
    JSObjectSetProperty(ctx, xelionObj, getMobIdName, getMobIdFn, kJSPropertyAttributeNone, NULL);
    JSStringRelease(getMobIdName);

    JSStringRelease(xelionKey);
    ulViewUnlockJSContext(view);
}

static void DispatchGameToJS(const char* eventName, size_t nameLen,
                             const char* jsonData, size_t dataLen) {
    if (g_host.view == NULL) return;

    JSContextRef ctx = ulViewLockJSContext(g_host.view);
    if (ctx == NULL) return;

    JSObjectRef globalObj = JSContextGetGlobalObject(ctx);
    JSStringRef xelionKey = JSStringCreateWithUTF8CString("xelion");
    JSValueRef xelionVal = JSObjectGetProperty(ctx, globalObj, xelionKey, NULL);
    JSStringRelease(xelionKey);

    if (JSValueIsObject(ctx, xelionVal)) {
        JSObjectRef xelionObj = JSValueToObject(ctx, xelionVal, NULL);
        JSStringRef dispKey = JSStringCreateWithUTF8CString("__dispatch");
        JSValueRef dispVal = JSObjectGetProperty(ctx, xelionObj, dispKey, NULL);
        JSStringRelease(dispKey);

        if (JSValueIsObject(ctx, dispVal)) {
            JSObjectRef dispFn = JSValueToObject(ctx, dispVal, NULL);
            if (JSObjectIsFunction(ctx, dispFn)) {
                char* nameZ = (char*)malloc(nameLen + 1);
                char* dataZ = (char*)malloc(dataLen + 1);
                if (nameZ != NULL && dataZ != NULL) {
                    memcpy(nameZ, eventName, nameLen);
                    nameZ[nameLen] = '\0';
                    memcpy(dataZ, jsonData, dataLen);
                    dataZ[dataLen] = '\0';

                    JSStringRef jsName = JSStringCreateWithUTF8CString(nameZ);
                    JSStringRef jsData = JSStringCreateWithUTF8CString(dataZ);
                    JSValueRef args[2];
                    args[0] = JSValueMakeString(ctx, jsName);
                    args[1] = JSValueMakeString(ctx, jsData);
                    JSObjectCallAsFunction(ctx, dispFn, xelionObj, 2, args, NULL);
                    JSStringRelease(jsName);
                    JSStringRelease(jsData);
                }
                free(nameZ);
                free(dataZ);
            }
        }
    }

    ulViewUnlockJSContext(g_host.view);
}

// ---------------------------------------------------------------------------
// Ultralight View Callbacks
// ---------------------------------------------------------------------------
static void OnWindowObjectReady(void* user_data, ULView caller,
                                unsigned long long frame_id, bool is_main_frame,
                                ULString url) {
    (void)user_data;
    (void)frame_id;
    (void)url;
    if (is_main_frame) {
        RegisterXelionJSBridge(caller);
    }
}

static void OnDOMReady(void* user_data, ULView caller,
                       unsigned long long frame_id, bool is_main_frame,
                       ULString url) {
    (void)user_data;
    (void)caller;
    (void)frame_id;
    if (is_main_frame) {
        HostLog("DOMReady: %.*s", (int)ulStringGetLength(url), ulStringGetData(url));
    }
}

static void OnAddConsoleMessage(void* user_data, ULView caller, ULMessageSource source,
                                ULMessageLevel level, ULString message,
                                unsigned int line_number, unsigned int column_number,
                                ULString source_id) {
    (void)user_data;
    (void)caller;
    (void)source;
    const char* lvlStr = "LOG";
    if (level == kMessageLevel_Warning) lvlStr = "WARN";
    else if (level == kMessageLevel_Error) lvlStr = "ERR";
    HostLog("[JS:%s] %.*s (%.*s:%u:%u)",
            lvlStr,
            (int)ulStringGetLength(message), ulStringGetData(message),
            (int)ulStringGetLength(source_id), ulStringGetData(source_id),
            line_number, column_number);
}

// ---------------------------------------------------------------------------
// IPC Message Handling (Client x86 -> Host x64)
// ---------------------------------------------------------------------------
static void HandleResize(const XelionIpcResize* req) {
    if (req->width == 0 || req->height == 0 || req->width > 8192 || req->height > 8192) {
        return;
    }

    uint32_t nextGen = (req->generation > g_host.generation)
                           ? req->generation
                           : (g_host.generation + 1u);

    HANDLE newMap = NULL;
    uint8_t* newBase = NULL;
    size_t newSize = 0;
    if (!CreateFBMapping(g_host.gamePid, nextGen, req->width, req->height,
                         &newMap, &newBase, &newSize)) {
        return;
    }

    HANDLE oldMap = g_host.hFbMap;
    uint8_t* oldBase = g_host.fbBase;

    g_host.hFbMap     = newMap;
    g_host.fbBase     = newBase;
    g_host.fbHdr      = (XelionFBHeader*)newBase;
    g_host.fbSize     = newSize;
    g_host.width      = req->width;
    g_host.height     = req->height;
    g_host.generation = nextGen;

    ulViewResize(g_host.view, req->width, req->height);
    ulUpdate(g_host.renderer);
    ulRefreshDisplay(g_host.renderer, 0);
    ulRender(g_host.renderer);
    PublishSurface(true);

    XelionIpcResize ack;
    ack.width      = g_host.width;
    ack.height     = g_host.height;
    ack.generation = g_host.generation;
    PipeSendMsg(XELION_IPC_EVT_RESIZED, &ack, sizeof(ack));

    DestroyFBMapping(&oldMap, &oldBase);
}

static unsigned int MapIpcModifiersToUL(uint16_t m) {
    unsigned int out = 0;
    if (m & 1u) out |= kKeyEventModifier_AltKey;
    if (m & 2u) out |= kKeyEventModifier_CtrlKey;
    if (m & 4u) out |= kKeyEventModifier_ShiftKey;
    return out;
}

static void HandleMouse(const XelionIpcMouse* msg) {
    ULMouseEventType evType = kMouseEventType_MouseMoved;
    if (msg->eventType == XELION_MOUSE_DOWN) {
        evType = kMouseEventType_MouseDown;
        if (g_host.view) ulViewFocus(g_host.view);
    } else if (msg->eventType == XELION_MOUSE_UP) {
        evType = kMouseEventType_MouseUp;
    }

    ULMouseButton btn = kMouseButton_None;
    if (msg->button == XELION_MOUSE_BTN_LEFT) btn = kMouseButton_Left;
    else if (msg->button == XELION_MOUSE_BTN_MIDDLE) btn = kMouseButton_Middle;
    else if (msg->button == XELION_MOUSE_BTN_RIGHT) btn = kMouseButton_Right;

    ULMouseEvent evt = ulCreateMouseEvent(evType, msg->x, msg->y, btn);
    ulViewFireMouseEvent(g_host.view, evt);
    ulDestroyMouseEvent(evt);
}

static void HandleWheel(const XelionIpcWheel* msg) {
    ULScrollEvent evt = ulCreateScrollEvent(
        kScrollEventType_ScrollByPixel, msg->deltaX, msg->deltaY, msg->x, msg->y);
    ulViewFireScrollEvent(g_host.view, evt);
    ulDestroyScrollEvent(evt);
}

static void HandleKey(const XelionIpcKey* msg) {
    if (g_host.view) ulViewFocus(g_host.view);
    ULKeyEventType evType = msg->isKeyUp ? kKeyEventType_KeyUp : kKeyEventType_RawKeyDown;
    unsigned int mods = MapIpcModifiersToUL(msg->modifiers);
    bool isRepeat = (!msg->isKeyUp) && ((msg->nativeKeyCode & (1u << 30)) != 0);
    ULString empty = ulCreateStringUTF8("", 0);
    ULKeyEvent evt = ulCreateKeyEvent(
        evType, mods, (int)msg->virtualKeyCode, (int)msg->nativeKeyCode,
        empty, empty, false, isRepeat, msg->isSystemKey != 0);
    ulViewFireKeyEvent(g_host.view, evt);
    ulDestroyKeyEvent(evt);
    ulDestroyString(empty);
}

static void HandleChar(const XelionIpcChar* msg) {
    if (g_host.view) ulViewFocus(g_host.view);
    if (msg->utf16Char < 0x20u) return; // control chars (Backspace/Enter/Tab/Esc) are handled by RawKeyDown
    unsigned int mods = MapIpcModifiersToUL(msg->modifiers);
    WCHAR wch = (WCHAR)msg->utf16Char;
    char utf8[8];
    int ulen = WideCharToMultiByte(CP_UTF8, 0, &wch, 1, utf8, (int)sizeof(utf8), NULL, NULL);
    if (ulen <= 0) return;
    ULString text = ulCreateStringUTF8(utf8, (size_t)ulen);
    ULKeyEvent evt = ulCreateKeyEvent(
        kKeyEventType_Char, mods, 0, 0, text, text, false, false, false);
    ulViewFireKeyEvent(g_host.view, evt);
    ulDestroyKeyEvent(evt);
    ulDestroyString(text);
}

static void HandleGameToJS(const uint8_t* payload, uint32_t payloadLen) {
    if (payloadLen < sizeof(XelionIpcEventHeader)) return;
    const XelionIpcEventHeader* evt = (const XelionIpcEventHeader*)payload;
    if (sizeof(XelionIpcEventHeader) + (size_t)evt->nameLen + (size_t)evt->dataLen > payloadLen) {
        return;
    }
    const char* namePtr = (const char*)(payload + sizeof(XelionIpcEventHeader));
    const char* dataPtr = namePtr + evt->nameLen;
    DispatchGameToJS(namePtr, evt->nameLen, dataPtr, evt->dataLen);
}

static void DrainPipeMessages(void) {
    if (g_host.standalone || g_host.hPipe == INVALID_HANDLE_VALUE) return;

    // Coalesce consecutive mouse-move and wheel events within the same frame so
    // scrollbar dragging never queues up stale CPU raster frames.
    XelionIpcMouse pendingMove;
    bool hasPendingMove = false;
    XelionIpcWheel pendingWheel;
    bool hasPendingWheel = false;

    for (int iter = 0; iter < 64; ++iter) {
        DWORD avail = 0;
        if (!PeekNamedPipe(g_host.hPipe, NULL, 0, NULL, &avail, NULL)) {
            DWORD err = GetLastError();
            if (err == ERROR_BROKEN_PIPE || err == ERROR_PIPE_NOT_CONNECTED) {
                HostLog("IPC pipe closed by game client (err=%lu). Exiting.", err);
                g_host.running = false;
            }
            break;
        }
        if (avail < sizeof(XelionIpcHeader)) {
            break;
        }

        XelionIpcHeader hdr;
        if (!PipeReadAll(g_host.hPipe, &hdr, sizeof(hdr))) {
            g_host.running = false;
            return;
        }
        if (hdr.payloadLen > XELION_UI_MAX_PAYLOAD_BYTES) {
            HostLog("IPC payload too large: %u", hdr.payloadLen);
            g_host.running = false;
            return;
        }
        if (hdr.payloadLen > 0) {
            if (!PipeReadAll(g_host.hPipe, g_host.rxBuf, hdr.payloadLen)) {
                g_host.running = false;
                return;
            }
        }

        switch (hdr.type) {
            case XELION_IPC_NOP:
                break;
            case XELION_IPC_CMD_RESIZE:
                if (hasPendingMove)  { HandleMouse(&pendingMove);  hasPendingMove  = false; }
                if (hasPendingWheel) { HandleWheel(&pendingWheel); hasPendingWheel = false; }
                if (hdr.payloadLen == sizeof(XelionIpcResize)) {
                    HandleResize((const XelionIpcResize*)g_host.rxBuf);
                }
                break;
            case XELION_IPC_INPUT_MOUSE:
                if (hdr.payloadLen == sizeof(XelionIpcMouse)) {
                    const XelionIpcMouse* m = (const XelionIpcMouse*)g_host.rxBuf;
                    if (m->eventType == 0) {
                        pendingMove = *m;
                        hasPendingMove = true;
                    } else {
                        if (hasPendingMove) { HandleMouse(&pendingMove); hasPendingMove = false; }
                        HandleMouse(m);
                    }
                }
                break;
            case XELION_IPC_INPUT_WHEEL:
                if (hdr.payloadLen == sizeof(XelionIpcWheel)) {
                    const XelionIpcWheel* w = (const XelionIpcWheel*)g_host.rxBuf;
                    if (!hasPendingWheel) {
                        pendingWheel = *w;
                        hasPendingWheel = true;
                    } else {
                        pendingWheel.deltaX += w->deltaX;
                        pendingWheel.deltaY += w->deltaY;
                        pendingWheel.x = w->x;
                        pendingWheel.y = w->y;
                    }
                }
                break;
            case XELION_IPC_INPUT_KEY:
                if (hasPendingMove)  { HandleMouse(&pendingMove);  hasPendingMove  = false; }
                if (hasPendingWheel) { HandleWheel(&pendingWheel); hasPendingWheel = false; }
                if (hdr.payloadLen == sizeof(XelionIpcKey)) {
                    HandleKey((const XelionIpcKey*)g_host.rxBuf);
                }
                break;
            case XELION_IPC_INPUT_CHAR:
                if (hasPendingMove)  { HandleMouse(&pendingMove);  hasPendingMove  = false; }
                if (hasPendingWheel) { HandleWheel(&pendingWheel); hasPendingWheel = false; }
                if (hdr.payloadLen == sizeof(XelionIpcChar)) {
                    HandleChar((const XelionIpcChar*)g_host.rxBuf);
                }
                break;
            case XELION_IPC_GAME_TO_JS:
                HandleGameToJS(g_host.rxBuf, hdr.payloadLen);
                break;
            case XELION_IPC_CMD_SHUTDOWN:
                HostLog("Received IPC_CMD_SHUTDOWN.");
                g_host.running = false;
                return;
            default:
                break;
        }
    }
    if (hasPendingMove)  HandleMouse(&pendingMove);
    if (hasPendingWheel) HandleWheel(&pendingWheel);
}

// ---------------------------------------------------------------------------
// Config & CLI parsing
// ---------------------------------------------------------------------------
static void ReadUrlFromIniIfPresent(void) {
    char iniPath[MAX_PATH];
    snprintf(iniPath, sizeof(iniPath), "%s\\xelion_ui.ini", g_host.rescoreDir);

    char buf[1024];
    DWORD len = GetPrivateProfileStringA("ui", "url", "", buf, (DWORD)sizeof(buf), iniPath);
    if (len > 0) {
        snprintf(g_host.initialUrl, sizeof(g_host.initialUrl), "%s", buf);
        HostLog("URL from xelion_ui.ini: %s", g_host.initialUrl);
    }
}

static void ParseArgs(int argc, char** argv) {
    g_host.gamePid    = 0;
    g_host.width      = 1024;
    g_host.height     = 768;
    g_host.generation = 1;
    g_host.standalone = false;
    g_host.running    = true;
    g_host.hPipe      = INVALID_HANDLE_VALUE;
    g_host.hParent    = NULL;

    // Default rescore dir: executable directory
    DWORD exeLen = GetModuleFileNameA(NULL, g_host.rescoreDir, MAX_PATH);
    if (exeLen > 0) {
        char* slash = strrchr(g_host.rescoreDir, '\\');
        if (slash != NULL) *slash = '\0';
    } else {
        snprintf(g_host.rescoreDir, sizeof(g_host.rescoreDir), ".");
    }

    snprintf(g_host.initialUrl, sizeof(g_host.initialUrl), "file:///ui/index.html");
    bool urlOverride = false;

    for (int i = 1; i < argc; ++i) {
        if (strcmp(argv[i], "--pid") == 0 && i + 1 < argc) {
            g_host.gamePid = (DWORD)strtoul(argv[++i], NULL, 10);
        } else if (strcmp(argv[i], "--width") == 0 && i + 1 < argc) {
            g_host.width = (uint32_t)strtoul(argv[++i], NULL, 10);
        } else if (strcmp(argv[i], "--height") == 0 && i + 1 < argc) {
            g_host.height = (uint32_t)strtoul(argv[++i], NULL, 10);
        } else if (strcmp(argv[i], "--rescore") == 0 && i + 1 < argc) {
            snprintf(g_host.rescoreDir, sizeof(g_host.rescoreDir), "%s", argv[++i]);
        } else if (strcmp(argv[i], "--url") == 0 && i + 1 < argc) {
            snprintf(g_host.initialUrl, sizeof(g_host.initialUrl), "%s", argv[++i]);
            urlOverride = true;
        } else if (strcmp(argv[i], "--standalone") == 0) {
            g_host.standalone = true;
        }
    }

    if (!urlOverride) {
        ReadUrlFromIniIfPresent();
    }
    if (g_host.gamePid == 0) {
        g_host.gamePid = GetCurrentProcessId();
        g_host.standalone = true;
    }
}

static bool ConnectIpcPipe(void) {
    if (g_host.standalone) return true;

    char pipeName[128];
    snprintf(pipeName, sizeof(pipeName), XELION_UI_PIPE_NAME_FMT, (unsigned long)g_host.gamePid);

    for (int attempt = 0; attempt < 50; ++attempt) {
        HANDLE h = CreateFileA(
            pipeName, GENERIC_READ | GENERIC_WRITE, 0, NULL, OPEN_EXISTING, 0, NULL);
        if (h != INVALID_HANDLE_VALUE) {
            g_host.hPipe = h;
            HostLog("Connected to IPC pipe %s", pipeName);
            return true;
        }
        DWORD err = GetLastError();
        if (err == ERROR_PIPE_BUSY) {
            WaitNamedPipeA(pipeName, 100);
        } else {
            Sleep(100);
        }
    }

    HostLog("Failed to connect to IPC pipe %s", pipeName);
    return false;
}

// ---------------------------------------------------------------------------
// Custom Ultralight Platform (FileSystem, FontLoader, Logger) — zero AppCore.dll
// Avoids AppCore.dll -> CoreMessaging.dll (WinRT) so xelion-ui-host runs on
// both Windows and macOS/Linux Wine/CrossOver without missing WinRT DLLs.
// ---------------------------------------------------------------------------
static CRITICAL_SECTION g_logLock;
static CRITICAL_SECTION g_fontLock;
static FILE*            g_ulLogFile = NULL;

static void FreeUlBuffer(void* user_data, void* data) {
    (void)user_data;
    free(data);
}

static void PlatformLog_Message(ULLogLevel level, ULString message) {
    static const char* kLevelNames[] = { "FATAL", "ERROR", "WARN", "INFO", "DEBUG" };
    const char* lvl = (level >= 0 && level <= kLogLevel_Debug) ? kLevelNames[level] : "LOG";
    const char* msg = ulStringGetData(message);
    size_t len = ulStringGetLength(message);

    EnterCriticalSection(&g_logLock);
    if (g_ulLogFile != NULL) {
        fprintf(g_ulLogFile, "[%s] %.*s\n", lvl, (int)len, msg ? msg : "");
        fflush(g_ulLogFile);
    }
    LeaveCriticalSection(&g_logLock);

    if (level <= kLogLevel_Error) {
        HostLog("[UL:%s] %.*s", lvl, (int)len, msg ? msg : "");
    }
}

static bool ResolveRescorePath(ULString ulPath, char* out, size_t outCap) {
    const char* rel = ulStringGetData(ulPath);
    size_t relLen = ulStringGetLength(ulPath);
    if (!rel || relLen == 0) return false;

    while (relLen > 0 && (*rel == '/' || *rel == '\\')) {
        rel++;
        relLen--;
    }

    size_t baseLen = strlen(g_host.rescoreDir);
    if (baseLen + 1 + relLen + 1 > outCap) return false;

    memcpy(out, g_host.rescoreDir, baseLen);
    out[baseLen] = '\\';
    for (size_t i = 0; i < relLen; i++) {
        char c = rel[i];
        out[baseLen + 1 + i] = (c == '/') ? '\\' : c;
    }
    out[baseLen + 1 + relLen] = '\0';
    return true;
}

static bool PlatformFS_FileExists(ULString path) {
    const char* rel = ulStringGetData(path);
    size_t relLen = ulStringGetLength(path);
    if (GameAssets_IsVirtualPath(rel, relLen)) {
        return GameAssets_Exists(rel, relLen);
    }
    char full[MAX_PATH * 2];
    if (!ResolveRescorePath(path, full, sizeof(full))) return false;
    DWORD attr = GetFileAttributesA(full);
    return (attr != INVALID_FILE_ATTRIBUTES) && ((attr & FILE_ATTRIBUTE_DIRECTORY) == 0);
}

static bool StrEndsWithI(const char* s, size_t len, const char* suffix) {
    size_t slen = strlen(suffix);
    if (len < slen) return false;
    const char* p = s + (len - slen);
    for (size_t i = 0; i < slen; i++) {
        if (tolower((unsigned char)p[i]) != tolower((unsigned char)suffix[i])) return false;
    }
    return true;
}

static ULString PlatformFS_GetMimeType(ULString path) {
    const char* s = ulStringGetData(path);
    size_t len = ulStringGetLength(path);
    if (GameAssets_IsVirtualPath(s, len)) {
        return ulCreateString(GameAssets_GetMimeType(s, len));
    }
    if (s && len > 0) {
        if (StrEndsWithI(s, len, ".html") || StrEndsWithI(s, len, ".htm")) return ulCreateString("text/html");
        if (StrEndsWithI(s, len, ".js") || StrEndsWithI(s, len, ".mjs"))   return ulCreateString("application/javascript");
        if (StrEndsWithI(s, len, ".css"))   return ulCreateString("text/css");
        if (StrEndsWithI(s, len, ".json"))  return ulCreateString("application/json");
        if (StrEndsWithI(s, len, ".svg"))   return ulCreateString("image/svg+xml");
        if (StrEndsWithI(s, len, ".png"))   return ulCreateString("image/png");
        if (StrEndsWithI(s, len, ".jpg") || StrEndsWithI(s, len, ".jpeg")) return ulCreateString("image/jpeg");
        if (StrEndsWithI(s, len, ".webp"))  return ulCreateString("image/webp");
        if (StrEndsWithI(s, len, ".gif"))   return ulCreateString("image/gif");
        if (StrEndsWithI(s, len, ".woff2")) return ulCreateString("font/woff2");
        if (StrEndsWithI(s, len, ".woff"))  return ulCreateString("font/woff");
        if (StrEndsWithI(s, len, ".ttf"))   return ulCreateString("font/ttf");
        if (StrEndsWithI(s, len, ".otf"))   return ulCreateString("font/otf");
    }
    return ulCreateString("application/octet-stream");
}

static ULString PlatformFS_GetCharset(ULString path) {
    (void)path;
    return ulCreateString("utf-8");
}

static ULBuffer PlatformFS_OpenFile(ULString path) {
    const char* rel = ulStringGetData(path);
    size_t relLen = ulStringGetLength(path);
    if (GameAssets_IsVirtualPath(rel, relLen)) {
        size_t sz = 0;
        uint8_t* data = GameAssets_Open(rel, relLen, &sz);
        if (!data) return NULL;
        return ulCreateBuffer(data, sz, NULL, FreeUlBuffer);
    }

    char full[MAX_PATH * 2];
    if (!ResolveRescorePath(path, full, sizeof(full))) return NULL;

    HANDLE h = CreateFileA(full, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    if (h == INVALID_HANDLE_VALUE) return NULL;

    LARGE_INTEGER sz;
    if (!GetFileSizeEx(h, &sz) || sz.QuadPart < 0 || sz.QuadPart > (128LL * 1024 * 1024)) {
        CloseHandle(h);
        return NULL;
    }

    size_t byteSize = (size_t)sz.QuadPart;
    uint8_t* buf = (uint8_t*)malloc(byteSize > 0 ? byteSize : 1);
    if (!buf) {
        CloseHandle(h);
        return NULL;
    }

    size_t totalRead = 0;
    while (totalRead < byteSize) {
        DWORD chunk = (DWORD)((byteSize - totalRead) > (16 * 1024 * 1024) ? (16 * 1024 * 1024) : (byteSize - totalRead));
        DWORD got = 0;
        if (!ReadFile(h, buf + totalRead, chunk, &got, NULL) || got == 0) {
            free(buf);
            CloseHandle(h);
            return NULL;
        }
        totalRead += got;
    }
    CloseHandle(h);

    return ulCreateBuffer(buf, byteSize, NULL, FreeUlBuffer);
}

static ULFontFile LoadFontViaGdi(const char* faceName, int weight, bool italic) {
    HDC hdc = CreateCompatibleDC(NULL);
    if (!hdc) return NULL;

    HFONT hFont = CreateFontA(
        -16, 0, 0, 0,
        weight > 0 ? weight : FW_NORMAL,
        italic ? TRUE : FALSE,
        FALSE, FALSE,
        DEFAULT_CHARSET,
        OUT_TT_PRECIS,
        CLIP_DEFAULT_PRECIS,
        DEFAULT_QUALITY,
        DEFAULT_PITCH | FF_DONTCARE,
        faceName
    );
    if (!hFont) {
        DeleteDC(hdc);
        return NULL;
    }

    HGDIOBJ old = SelectObject(hdc, hFont);
    DWORD sz = GetFontData(hdc, 0, 0, NULL, 0);
    ULFontFile result = NULL;
    if (sz != GDI_ERROR && sz > 0 && sz < (64 * 1024 * 1024)) {
        uint8_t* data = (uint8_t*)malloc(sz);
        if (data) {
            DWORD got = GetFontData(hdc, 0, 0, data, sz);
            if (got == sz) {
                ULBuffer ulBuf = ulCreateBuffer(data, sz, NULL, FreeUlBuffer);
                result = ulFontFileCreateFromBuffer(ulBuf);
                ulDestroyBuffer(ulBuf);
            } else {
                free(data);
            }
        }
    }
    SelectObject(hdc, old);
    DeleteObject(hFont);
    DeleteDC(hdc);
    return result;
}

static void LoadPrivateGameFonts(const char* rescoreDir) {
    char root[MAX_PATH];
    snprintf(root, sizeof(root), "%s", rescoreDir ? rescoreDir : ".");
    char* slash = strrchr(root, '\\');
    char* fslash = strrchr(root, '/');
    if (fslash > slash) slash = fslash;
    if (slash) *slash = '\0';

    char pattern[MAX_PATH * 2];
    snprintf(pattern, sizeof(pattern), "%s\\ressystem\\Fonts\\*.ttf", root);

    WIN32_FIND_DATAA fd;
    HANDLE hFind = FindFirstFileA(pattern, &fd);
    if (hFind == INVALID_HANDLE_VALUE) return;
    do {
        if ((fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) != 0) continue;
        char fullPath[MAX_PATH * 2];
        snprintf(fullPath, sizeof(fullPath), "%s\\ressystem\\Fonts\\%s", root, fd.cFileName);
        int added = AddFontResourceExA(fullPath, FR_PRIVATE, 0);
        HostLog("Loaded private TTF: %s (faces=%d)", fullPath, added);
    } while (FindNextFileA(hFind, &fd));
    FindClose(hFind);
}

static ULString PlatformFont_GetFallback(void) {
    return ulCreateString("Inter");
}

static ULString PlatformFont_GetFallbackForChars(ULString characters, int weight, bool italic) {
    (void)characters;
    (void)weight;
    (void)italic;
    return ulCreateString("Inter");
}

static ULFontFile PlatformFont_Load(ULString family, int weight, bool italic) {
    char face[128];
    const char* famData = ulStringGetData(family);
    size_t famLen = ulStringGetLength(family);
    if (famData && famLen > 0) {
        size_t n = famLen < (sizeof(face) - 1) ? famLen : (sizeof(face) - 1);
        memcpy(face, famData, n);
        face[n] = '\0';
    } else {
        strcpy(face, "Inter");
    }

    EnterCriticalSection(&g_fontLock);
    ULFontFile ff = NULL;
    if (_stricmp(face, "Inter") == 0) {
        if (weight >= 800) {
            ff = LoadFontViaGdi("Inter Black", FW_NORMAL, italic);
        } else if (weight >= 550 && weight < 650) {
            ff = LoadFontViaGdi("Inter SemiBold", FW_NORMAL, italic);
        }
    }
    if (!ff) {
        ff = LoadFontViaGdi(face, weight, italic);
    }
    if (!ff) {
        static const char* kFallbacks[] = { "Inter", "Segoe UI", "Arial", "Tahoma", "Liberation Sans", "DejaVu Sans", "Verdana" };
        for (size_t i = 0; i < sizeof(kFallbacks) / sizeof(kFallbacks[0]); i++) {
            ff = LoadFontViaGdi(kFallbacks[i], weight, italic);
            if (ff) break;
        }
    }
    LeaveCriticalSection(&g_fontLock);
    return ff;
}

static void InitUltralightPlatform(void) {
    InitializeCriticalSection(&g_logLock);
    InitializeCriticalSection(&g_fontLock);
    LoadPrivateGameFonts(g_host.rescoreDir);
    GameAssets_Init(g_host.rescoreDir);
    bool isHttpOrigin = (_strnicmp(g_host.initialUrl, "http://", 7) == 0 ||
                         _strnicmp(g_host.initialUrl, "https://", 8) == 0);
    GameAssets_SetUseDataUrls(isHttpOrigin);

    char logPath[MAX_PATH];
    snprintf(logPath, sizeof(logPath), "%s\\ultralight.log", g_host.rescoreDir);
    g_ulLogFile = fopen(logPath, "a");

    ULLogger logger;
    logger.log_message = PlatformLog_Message;
    ulPlatformSetLogger(logger);

    ULFileSystem fs;
    fs.file_exists        = PlatformFS_FileExists;
    fs.get_file_mime_type = PlatformFS_GetMimeType;
    fs.get_file_charset   = PlatformFS_GetCharset;
    fs.open_file          = PlatformFS_OpenFile;
    ulPlatformSetFileSystem(fs);

    ULFontLoader fl;
    fl.get_fallback_font                = PlatformFont_GetFallback;
    fl.get_fallback_font_for_characters = PlatformFont_GetFallbackForChars;
    fl.load                             = PlatformFont_Load;
    ulPlatformSetFontLoader(fl);
}

// ---------------------------------------------------------------------------
// Entry Point
// ---------------------------------------------------------------------------
int main(int argc, char** argv) {
    ParseArgs(argc, argv);

    HostLog("Starting Ultralight %s (WebKit %s) | pid=%lu | %ux%u | rescore=%s | url=%s",
            ulVersionString(), ulWebKitVersionString(),
            (unsigned long)g_host.gamePid, g_host.width, g_host.height,
            g_host.rescoreDir, g_host.initialUrl);

    g_host.rxBuf = (uint8_t*)malloc(XELION_UI_MAX_PAYLOAD_BYTES);
    if (g_host.rxBuf == NULL) {
        HostLog("Out of memory allocating IPC rxBuf");
        return 1;
    }

    if (!g_host.standalone) {
        g_host.hParent = OpenProcess(SYNCHRONIZE, FALSE, g_host.gamePid);
        if (!ConnectIpcPipe()) {
            free(g_host.rxBuf);
            return 2;
        }
    }

    if (!CreateFBMapping(g_host.gamePid, g_host.generation, g_host.width, g_host.height,
                         &g_host.hFbMap, &g_host.fbBase, &g_host.fbSize)) {
        if (g_host.hPipe != INVALID_HANDLE_VALUE) CloseHandle(g_host.hPipe);
        if (g_host.hParent != NULL) CloseHandle(g_host.hParent);
        free(g_host.rxBuf);
        return 3;
    }
    g_host.fbHdr = (XelionFBHeader*)g_host.fbBase;

    // Initialize Ultralight 2.0 platform & renderer (pure Ultralight CAPI, no AppCore.dll)
    InitUltralightPlatform();

    ULConfig cfg = ulCreateConfig();
    ULString resPrefix = ulCreateString("resources/");
    ulConfigSetResourcePathPrefix(cfg, resPrefix);
    ulDestroyString(resPrefix);

    g_host.renderer = ulCreateRenderer(cfg);
    ulDestroyConfig(cfg);
    if (g_host.renderer == NULL) {
        HostLog("ulCreateRenderer failed");
        DestroyFBMapping(&g_host.hFbMap, &g_host.fbBase);
        if (g_host.hPipe != INVALID_HANDLE_VALUE) CloseHandle(g_host.hPipe);
        if (g_host.hParent != NULL) CloseHandle(g_host.hParent);
        free(g_host.rxBuf);
        return 4;
    }

    ULViewConfig viewCfg = ulCreateViewConfig();
    ulViewConfigSetIsAccelerated(viewCfg, false);
    ulViewConfigSetIsTransparent(viewCfg, true);
    ulViewConfigSetEnableJavaScript(viewCfg, true);
    ulViewConfigSetEnableImages(viewCfg, true);
    ulViewConfigSetInitialFocus(viewCfg, true);
    ulViewConfigSetAllowUniversalAccessFromFileURLs(viewCfg, true);

    g_host.view = ulCreateView(g_host.renderer, g_host.width, g_host.height, viewCfg, NULL);
    ulDestroyViewConfig(viewCfg);
    if (g_host.view == NULL) {
        HostLog("ulCreateView failed");
        ulDestroyRenderer(g_host.renderer);
        DestroyFBMapping(&g_host.hFbMap, &g_host.fbBase);
        if (g_host.hPipe != INVALID_HANDLE_VALUE) CloseHandle(g_host.hPipe);
        if (g_host.hParent != NULL) CloseHandle(g_host.hParent);
        free(g_host.rxBuf);
        return 5;
    }

    ulViewSetWindowObjectReadyCallback(g_host.view, OnWindowObjectReady, NULL, NULL);
    ulViewSetDOMReadyCallback(g_host.view, OnDOMReady, NULL, NULL);
    ulViewSetAddConsoleMessageCallback(g_host.view, OnAddConsoleMessage, NULL, NULL);

    ULString urlStr = ulCreateString(g_host.initialUrl);
    ulViewLoadURL(g_host.view, urlStr);
    ulDestroyString(urlStr);

    // Notify client that initial Shared Memory generation is ready
    XelionIpcResize readyMsg;
    readyMsg.width      = g_host.width;
    readyMsg.height     = g_host.height;
    readyMsg.generation = g_host.generation;
    PipeSendMsg(XELION_IPC_EVT_READY, &readyMsg, sizeof(readyMsg));

    // Main loop (true 60 Hz frame pacing via 1ms timer resolution)
    timeBeginPeriod(1);
    int standaloneFrames = 0;
    while (g_host.running) {
        ULONGLONG frameStart = GetTickCount64();

        if (g_host.hParent != NULL) {
            if (WaitForSingleObject(g_host.hParent, 0) == WAIT_OBJECT_0) {
                HostLog("Parent process exited. Shutting down.");
                break;
            }
        }

        DrainPipeMessages();
        if (!g_host.running) break;

        ulUpdate(g_host.renderer);
        ulRefreshDisplay(g_host.renderer, 0);
        ulRender(g_host.renderer);
        PublishSurface(false);

        if (g_host.standalone && ++standaloneFrames >= 30) {
            HostLog("Standalone smoke test completed (%u frames, frameSeq=%u).",
                    (unsigned)standaloneFrames, (unsigned)g_host.fbHdr->frameSeq);
            break;
        }

        ULONGLONG elapsed = GetTickCount64() - frameStart;
        if (elapsed < 16) {
            Sleep((DWORD)(16 - elapsed));
        }
    }
    timeEndPeriod(1);

    // Teardown
    ulDestroyView(g_host.view);
    ulDestroyRenderer(g_host.renderer);
    DestroyFBMapping(&g_host.hFbMap, &g_host.fbBase);
    if (g_host.hPipe != INVALID_HANDLE_VALUE) CloseHandle(g_host.hPipe);
    if (g_host.hParent != NULL) CloseHandle(g_host.hParent);
    free(g_host.rxBuf);

    HostLog("Exited cleanly.");
    return 0;
}
