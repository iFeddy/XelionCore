// XelionCore — Out-of-Process Ultralight 2.0 UI Host (Win64 x64, pure C)
//
// Runs as a child process of Fiesta.bin (Win32 x86) inside bin/Client/rescore/.
// Renders HTML/CSS/JS (Vue 3 + Tailwind + Vite) onto a CPU ULBitmapSurface and
// publishes double-buffered BGRA32 frames to Shared Memory (XelionFBHeader).
// Exchanges input, resize, focus, and JSON bridge events over a Named Pipe.

#define WIN32_LEAN_AND_MEAN
#include <windows.h>

#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include <AppCore/CAPI.h>
#include <JavaScriptCore/JavaScript.h>
#include <Ultralight/CAPI.h>

#include "../client-patch/patch_ultralight_ipc.h"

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

static void HandleMouse(const XelionIpcMouse* msg) {
    ULMouseEventType evType = kMouseEventType_MouseMoved;
    if (msg->eventType == XELION_MOUSE_DOWN) evType = kMouseEventType_MouseDown;
    else if (msg->eventType == XELION_MOUSE_UP) evType = kMouseEventType_MouseUp;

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
    ULKeyEventType evType = msg->isKeyUp ? kKeyEventType_KeyUp : kKeyEventType_RawKeyDown;
    ULKeyEvent evt = ulCreateKeyEventWindows(
        evType, (uintptr_t)msg->virtualKeyCode, (intptr_t)msg->nativeKeyCode,
        msg->isSystemKey != 0);
    ulViewFireKeyEvent(g_host.view, evt);
    ulDestroyKeyEvent(evt);
}

static void HandleChar(const XelionIpcChar* msg) {
    ULKeyEvent evt = ulCreateKeyEventWindows(
        kKeyEventType_Char, (uintptr_t)msg->utf16Char, 0, false);
    ulViewFireKeyEvent(g_host.view, evt);
    ulDestroyKeyEvent(evt);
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

    for (int iter = 0; iter < 64; ++iter) {
        DWORD avail = 0;
        if (!PeekNamedPipe(g_host.hPipe, NULL, 0, NULL, &avail, NULL)) {
            DWORD err = GetLastError();
            if (err == ERROR_BROKEN_PIPE || err == ERROR_PIPE_NOT_CONNECTED) {
                HostLog("IPC pipe closed by game client (err=%lu). Exiting.", err);
                g_host.running = false;
            }
            return;
        }
        if (avail < sizeof(XelionIpcHeader)) {
            return;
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
                if (hdr.payloadLen == sizeof(XelionIpcResize)) {
                    HandleResize((const XelionIpcResize*)g_host.rxBuf);
                }
                break;
            case XELION_IPC_INPUT_MOUSE:
                if (hdr.payloadLen == sizeof(XelionIpcMouse)) {
                    HandleMouse((const XelionIpcMouse*)g_host.rxBuf);
                }
                break;
            case XELION_IPC_INPUT_WHEEL:
                if (hdr.payloadLen == sizeof(XelionIpcWheel)) {
                    HandleWheel((const XelionIpcWheel*)g_host.rxBuf);
                }
                break;
            case XELION_IPC_INPUT_KEY:
                if (hdr.payloadLen == sizeof(XelionIpcKey)) {
                    HandleKey((const XelionIpcKey*)g_host.rxBuf);
                }
                break;
            case XELION_IPC_INPUT_CHAR:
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

    // Initialize Ultralight 2.0 platform & renderer
    ulEnablePlatformFontLoader();

    ULString baseDirStr = ulCreateString(g_host.rescoreDir);
    ulEnablePlatformFileSystem(baseDirStr);
    ulDestroyString(baseDirStr);

    char logPath[MAX_PATH];
    snprintf(logPath, sizeof(logPath), "%s\\ultralight.log", g_host.rescoreDir);
    ULString logPathStr = ulCreateString(logPath);
    ulEnableDefaultLogger(logPathStr);
    ulDestroyString(logPathStr);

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

    // Main loop (~60 Hz tick, exits cleanly on shutdown or parent death)
    int standaloneFrames = 0;
    while (g_host.running) {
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

        Sleep(16);
    }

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
