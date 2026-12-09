// XelionCore — Ultralight 2.0 Out-of-Process Overlay Module (Win32 x86)
//
// Hooks DirectX 9 EndScene (vtable[42]) and Reset (vtable[16]) safely for
// Gamebryo 2.0.2 (NiDX9Renderer), subclasses the game HWND for alpha hit-tested
// mouse/wheel/keyboard input, launches rescore\xelion-ui-host.exe in a Job Object,
// and bridges JS <-> Game events onto the main render thread.

#include "patch_common.h"
#include "patch_ultralight_ipc.h"

#include <d3d9.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#ifndef GET_X_LPARAM
#define GET_X_LPARAM(lp) ((int)(short)LOWORD(lp))
#endif
#ifndef GET_Y_LPARAM
#define GET_Y_LPARAM(lp) ((int)(short)HIWORD(lp))
#endif
#ifndef WM_MOUSEHWHEEL
#define WM_MOUSEHWHEEL 0x020E
#endif

typedef IDirect3D9* (WINAPI *PFN_Direct3DCreate9)(UINT SDKVersion);
typedef HRESULT (WINAPI *PFN_EndScene)(IDirect3DDevice9* dev);
typedef HRESULT (WINAPI *PFN_Reset)(IDirect3DDevice9* dev, D3DPRESENT_PARAMETERS* pPresentationParameters);

typedef struct OverlayVertex {
    float x, y, z, rhw;
    float u, v;
} OverlayVertex;

#define OVERLAY_FVF (D3DFVF_XYZRHW | D3DFVF_TEX1)

// Main-thread JS -> Game ring buffer
#define JS_QUEUE_CAP 64

typedef struct JsQueueItem {
    char* eventName;
    char* jsonPayload;
} JsQueueItem;

static CRITICAL_SECTION g_fbLock;
static CRITICAL_SECTION g_pipeWriteLock;
static CRITICAL_SECTION g_jsQueueLock;
static BOOL g_locksInit = FALSE;

static HWND g_gameHwnd = NULL;
static WNDPROC g_origWndProc = NULL;

static PFN_EndScene g_origEndScene = NULL;
static PFN_Reset g_origReset = NULL;

static IDirect3DStateBlock9* g_stateBlock = NULL;
static IDirect3DTexture9* g_overlayTex = NULL;
static uint32_t g_texW = 0;
static uint32_t g_texH = 0;
static uint32_t g_lastUploadedGen = 0;
static uint32_t g_lastUploadedSeq = 0;
static uint32_t g_requestedGen = 1;

static HANDLE g_hFbMap = NULL;
static uint8_t* g_fbBase = NULL;
static XelionFBHeader* g_fbHdr = NULL;

static HANDLE g_hPipe = INVALID_HANDLE_VALUE;
static HANDLE g_hJob = NULL;
static HANDLE g_hHostProc = NULL;
static volatile LONG g_pipeConnected = 0;
static volatile LONG g_uiHasKeyboardFocus = 0;
static volatile LONG g_uiMouseCaptured = 0;

static JsQueueItem g_jsQueue[JS_QUEUE_CAP];
static uint32_t g_jsQueueHead = 0;
static uint32_t g_jsQueueTail = 0;

// ---------------------------------------------------------------------------
// Public API
// ---------------------------------------------------------------------------
BOOL PatchUltralight_HasKeyboardFocus(void) {
    return InterlockedCompareExchange(&g_uiHasKeyboardFocus, 0, 0) != 0;
}

// ---------------------------------------------------------------------------
// Named Pipe helpers
// ---------------------------------------------------------------------------
static BOOL PipeWriteAll(HANDLE hPipe, const void* data, size_t len) {
    if (hPipe == INVALID_HANDLE_VALUE || hPipe == NULL) return FALSE;
    const uint8_t* ptr = (const uint8_t*)data;
    size_t remaining = len;
    while (remaining > 0) {
        DWORD written = 0;
        if (!WriteFile(hPipe, ptr, (DWORD)remaining, &written, NULL) || written == 0) {
            return FALSE;
        }
        ptr += written;
        remaining -= written;
    }
    return TRUE;
}

static BOOL PipeReadAll(HANDLE hPipe, void* data, size_t len) {
    if (hPipe == INVALID_HANDLE_VALUE || hPipe == NULL) return FALSE;
    uint8_t* ptr = (uint8_t*)data;
    size_t remaining = len;
    while (remaining > 0) {
        DWORD got = 0;
        if (!ReadFile(hPipe, ptr, (DWORD)remaining, &got, NULL) || got == 0) {
            return FALSE;
        }
        ptr += got;
        remaining -= got;
    }
    return TRUE;
}

static BOOL PipeSendMsg(uint32_t type, const void* payload, uint32_t payloadLen) {
    if (!g_locksInit || InterlockedCompareExchange(&g_pipeConnected, 0, 0) == 0) return FALSE;
    EnterCriticalSection(&g_pipeWriteLock);
    BOOL ok = FALSE;
    if (g_hPipe != INVALID_HANDLE_VALUE) {
        XelionIpcHeader hdr;
        hdr.type = type;
        hdr.payloadLen = payloadLen;
        ok = PipeWriteAll(g_hPipe, &hdr, sizeof(hdr));
        if (ok && payloadLen > 0 && payload != NULL) {
            ok = PipeWriteAll(g_hPipe, payload, payloadLen);
        }
    }
    LeaveCriticalSection(&g_pipeWriteLock);
    return ok;
}

BOOL PatchUltralight_SendGameToJS(const char* eventName, const char* jsonPayload) {
    if (!g_locksInit || InterlockedCompareExchange(&g_pipeConnected, 0, 0) == 0) return FALSE;
    if (eventName == NULL) return FALSE;
    if (jsonPayload == NULL) jsonPayload = "{}";

    size_t nameLen = strlen(eventName);
    size_t dataLen = strlen(jsonPayload);
    if (nameLen > 0xFFFFu) return FALSE;
    size_t totalPayload = sizeof(XelionIpcEventHeader) + nameLen + dataLen;
    if (totalPayload > XELION_UI_MAX_PAYLOAD_BYTES) return FALSE;

    XelionIpcHeader hdr;
    hdr.type = XELION_IPC_GAME_TO_JS;
    hdr.payloadLen = (uint32_t)totalPayload;

    XelionIpcEventHeader evt;
    evt.nameLen = (uint16_t)nameLen;
    evt.reserved = 0;
    evt.dataLen = (uint32_t)dataLen;

    EnterCriticalSection(&g_pipeWriteLock);
    BOOL ok = FALSE;
    if (g_hPipe != INVALID_HANDLE_VALUE) {
        ok = PipeWriteAll(g_hPipe, &hdr, sizeof(hdr)) &&
             PipeWriteAll(g_hPipe, &evt, sizeof(evt)) &&
             (nameLen == 0 || PipeWriteAll(g_hPipe, eventName, nameLen)) &&
             (dataLen == 0 || PipeWriteAll(g_hPipe, jsonPayload, dataLen));
    }
    LeaveCriticalSection(&g_pipeWriteLock);
    return ok;
}

// ---------------------------------------------------------------------------
// Main-thread JS -> Game queue
// ---------------------------------------------------------------------------
static void EnqueueJSEvent(const char* namePtr, size_t nameLen,
                           const char* dataPtr, size_t dataLen) {
    char* nameCopy = (char*)malloc(nameLen + 1);
    char* dataCopy = (char*)malloc(dataLen + 1);
    if (!nameCopy || !dataCopy) {
        free(nameCopy);
        free(dataCopy);
        return;
    }
    memcpy(nameCopy, namePtr, nameLen);
    nameCopy[nameLen] = '\0';
    memcpy(dataCopy, dataPtr, dataLen);
    dataCopy[dataLen] = '\0';

    EnterCriticalSection(&g_jsQueueLock);
    uint32_t nextTail = (g_jsQueueTail + 1u) % JS_QUEUE_CAP;
    if (nextTail == g_jsQueueHead) {
        // Queue full: drop oldest
        free(g_jsQueue[g_jsQueueHead].eventName);
        free(g_jsQueue[g_jsQueueHead].jsonPayload);
        g_jsQueueHead = (g_jsQueueHead + 1u) % JS_QUEUE_CAP;
    }
    g_jsQueue[g_jsQueueTail].eventName = nameCopy;
    g_jsQueue[g_jsQueueTail].jsonPayload = dataCopy;
    g_jsQueueTail = nextTail;
    LeaveCriticalSection(&g_jsQueueLock);
}

static void DrainJSQueueOnMainThread(void) {
    if (!g_locksInit) return;
    for (;;) {
        JsQueueItem item = { NULL, NULL };
        EnterCriticalSection(&g_jsQueueLock);
        if (g_jsQueueHead != g_jsQueueTail) {
            item = g_jsQueue[g_jsQueueHead];
            g_jsQueue[g_jsQueueHead].eventName = NULL;
            g_jsQueue[g_jsQueueHead].jsonPayload = NULL;
            g_jsQueueHead = (g_jsQueueHead + 1u) % JS_QUEUE_CAP;
        }
        LeaveCriticalSection(&g_jsQueueLock);

        if (item.eventName == NULL) break;
        BridgePackets_OnJSEvent(item.eventName, item.jsonPayload ? item.jsonPayload : "{}");
        free(item.eventName);
        free(item.jsonPayload);
    }
}

// ---------------------------------------------------------------------------
// Shared Memory attachment & Alpha hit-test
// ---------------------------------------------------------------------------
static void OpenSharedMemoryGeneration(uint32_t generation) {
    char mapName[128];
    snprintf(mapName, sizeof(mapName), XELION_UI_FB_NAME_FMT,
             (unsigned long)GetCurrentProcessId(), generation);

    HANDLE hNewMap = OpenFileMappingA(FILE_MAP_READ, FALSE, mapName);
    if (hNewMap == NULL) {
        XelionLog("[Ultralight] OpenFileMappingA(%s) failed: %lu", mapName, GetLastError());
        return;
    }

    uint8_t* newBase = (uint8_t*)MapViewOfFile(hNewMap, FILE_MAP_READ, 0, 0, 0);
    if (newBase == NULL) {
        XelionLog("[Ultralight] MapViewOfFile(%s) failed: %lu", mapName, GetLastError());
        CloseHandle(hNewMap);
        return;
    }

    XelionFBHeader* hdr = (XelionFBHeader*)newBase;
    if (hdr->magic != XELION_UI_FB_MAGIC || hdr->version != XELION_UI_IPC_VERSION) {
        XelionLog("[Ultralight] Invalid FB header in %s", mapName);
        UnmapViewOfFile(newBase);
        CloseHandle(hNewMap);
        return;
    }

    EnterCriticalSection(&g_fbLock);
    HANDLE oldMap = g_hFbMap;
    uint8_t* oldBase = g_fbBase;
    g_hFbMap = hNewMap;
    g_fbBase = newBase;
    g_fbHdr = hdr;
    g_lastUploadedSeq = 0; // force re-upload on next EndScene
    LeaveCriticalSection(&g_fbLock);

    if (oldBase) UnmapViewOfFile(oldBase);
    if (oldMap) CloseHandle(oldMap);

    XelionLog("[Ultralight] Attached SharedMemory %s (%ux%u, gen=%u)",
              mapName, hdr->width, hdr->height, hdr->generation);
}

static BOOL UltralightHitTestAlpha(int x, int y) {
    if (!g_locksInit) return FALSE;
    BOOL hit = FALSE;

    EnterCriticalSection(&g_fbLock);
    if (g_fbHdr != NULL && g_fbBase != NULL) {
        uint32_t w = g_fbHdr->width;
        uint32_t h = g_fbHdr->height;
        if (x >= 0 && y >= 0 && (uint32_t)x < w && (uint32_t)y < h) {
            uint32_t slot = g_fbHdr->activeSlot & 1u;
            const uint8_t* pixels = g_fbBase + g_fbHdr->slotOffset[slot];
            const uint8_t* px = pixels + (size_t)y * g_fbHdr->stride + (size_t)x * 4u;
            if (px[3] > 0) {
                hit = TRUE;
            }
        }
    }
    LeaveCriticalSection(&g_fbLock);
    return hit;
}

// ---------------------------------------------------------------------------
// IPC Reader Thread
// ---------------------------------------------------------------------------
static DWORD WINAPI IpcReaderThread(LPVOID param) {
    (void)param;

    if (!ConnectNamedPipe(g_hPipe, NULL)) {
        DWORD err = GetLastError();
        if (err != ERROR_PIPE_CONNECTED) {
            XelionLog("[Ultralight] ConnectNamedPipe failed: %lu", err);
            return 1;
        }
    }

    InterlockedExchange(&g_pipeConnected, 1);
    XelionLog("[Ultralight] IPC pipe connected.");

    uint8_t* rxBuf = (uint8_t*)malloc(XELION_UI_MAX_PAYLOAD_BYTES);
    if (!rxBuf) return 2;

    for (;;) {
        XelionIpcHeader hdr;
        if (!PipeReadAll(g_hPipe, &hdr, sizeof(hdr))) {
            XelionLog("[Ultralight] IPC pipe disconnected.");
            break;
        }
        if (hdr.payloadLen > XELION_UI_MAX_PAYLOAD_BYTES) {
            XelionLog("[Ultralight] IPC payload overflow: %u", hdr.payloadLen);
            break;
        }
        if (hdr.payloadLen > 0) {
            if (!PipeReadAll(g_hPipe, rxBuf, hdr.payloadLen)) {
                break;
            }
        }

        switch (hdr.type) {
            case XELION_IPC_EVT_READY:
            case XELION_IPC_EVT_RESIZED:
                if (hdr.payloadLen == sizeof(XelionIpcResize)) {
                    const XelionIpcResize* r = (const XelionIpcResize*)rxBuf;
                    OpenSharedMemoryGeneration(r->generation);
                }
                break;

            case XELION_IPC_EVT_FOCUS:
                if (hdr.payloadLen == sizeof(XelionIpcFocus)) {
                    const XelionIpcFocus* f = (const XelionIpcFocus*)rxBuf;
                    InterlockedExchange(&g_uiHasKeyboardFocus, f->hasKeyboardFocus ? 1 : 0);
                }
                break;

            case XELION_IPC_JS_TO_GAME:
                if (hdr.payloadLen >= sizeof(XelionIpcEventHeader)) {
                    const XelionIpcEventHeader* evt = (const XelionIpcEventHeader*)rxBuf;
                    if (sizeof(XelionIpcEventHeader) + (size_t)evt->nameLen + (size_t)evt->dataLen <= hdr.payloadLen) {
                        const char* namePtr = (const char*)(rxBuf + sizeof(XelionIpcEventHeader));
                        const char* dataPtr = namePtr + evt->nameLen;
                        EnqueueJSEvent(namePtr, evt->nameLen, dataPtr, evt->dataLen);
                    }
                }
                break;

            default:
                break;
        }
    }

    InterlockedExchange(&g_pipeConnected, 0);
    InterlockedExchange(&g_uiHasKeyboardFocus, 0);
    free(rxBuf);
    return 0;
}

// ---------------------------------------------------------------------------
// DX9 Overlay Resources & Rendering
// ---------------------------------------------------------------------------
static void ReleaseDX9Resources(void) {
    if (g_overlayTex) {
        g_overlayTex->lpVtbl->Release(g_overlayTex);
        g_overlayTex = NULL;
    }
    if (g_stateBlock) {
        g_stateBlock->lpVtbl->Release(g_stateBlock);
        g_stateBlock = NULL;
    }
    g_texW = 0;
    g_texH = 0;
    g_lastUploadedGen = 0;
    g_lastUploadedSeq = 0;
}

static BOOL g_loggedFirstEndScene = FALSE;
static BOOL g_loggedFirstDraw = FALSE;

static void RenderOverlayOnDevice(IDirect3DDevice9* dev) {
    if (!g_locksInit || dev == NULL) return;

    // Guard: only render when the active render target is the primary backbuffer
    // (avoids drawing UI onto NiDX9Renderer shadow maps or offscreen targets).
    IDirect3DSurface9* rt0 = NULL;
    IDirect3DSurface9* backBuf = NULL;
    if (FAILED(dev->lpVtbl->GetRenderTarget(dev, 0, &rt0)) || rt0 == NULL) {
        return;
    }
    if (FAILED(dev->lpVtbl->GetBackBuffer(dev, 0, 0, D3DBACKBUFFER_TYPE_MONO, &backBuf)) || backBuf == NULL) {
        rt0->lpVtbl->Release(rt0);
        return;
    }
    BOOL isBackBuffer = (rt0 == backBuf);
    rt0->lpVtbl->Release(rt0);
    backBuf->lpVtbl->Release(backBuf);

    if (!g_loggedFirstEndScene) {
        g_loggedFirstEndScene = TRUE;
        XelionLog("[Ultralight] First EndScene reached (dev=0x%08X, isBackBuffer=%d)",
                  (unsigned)(uintptr_t)dev, (int)isBackBuffer);
    }
    if (!isBackBuffer) {
        return;
    }

    EnterCriticalSection(&g_fbLock);
    if (g_fbHdr == NULL || g_fbBase == NULL || g_fbHdr->width == 0 || g_fbHdr->height == 0) {
        LeaveCriticalSection(&g_fbLock);
        return;
    }

    uint32_t fbW = g_fbHdr->width;
    uint32_t fbH = g_fbHdr->height;
    uint32_t fbGen = g_fbHdr->generation;
    uint32_t fbSeq = g_fbHdr->frameSeq;

    if (g_stateBlock == NULL) {
        HRESULT sbHr = dev->lpVtbl->CreateStateBlock(dev, D3DSBT_ALL, &g_stateBlock);
        if (FAILED(sbHr)) {
            XelionLog("[Ultralight] CreateStateBlock failed: 0x%08X", (unsigned)sbHr);
            LeaveCriticalSection(&g_fbLock);
            return;
        }
    }

    if (g_overlayTex == NULL || g_texW != fbW || g_texH != fbH) {
        if (g_overlayTex) {
            g_overlayTex->lpVtbl->Release(g_overlayTex);
            g_overlayTex = NULL;
        }
        HRESULT texHr = dev->lpVtbl->CreateTexture(
            dev, fbW, fbH, 1, D3DUSAGE_DYNAMIC, D3DFMT_A8R8G8B8,
            D3DPOOL_DEFAULT, &g_overlayTex, NULL);
        if (FAILED(texHr)) {
            XelionLog("[Ultralight] CreateTexture(%ux%u) failed: 0x%08X", fbW, fbH, (unsigned)texHr);
            LeaveCriticalSection(&g_fbLock);
            return;
        }
        g_texW = fbW;
        g_texH = fbH;
        g_lastUploadedGen = 0;
        g_lastUploadedSeq = 0;
    }

    if (fbSeq != 0 && (fbGen != g_lastUploadedGen || fbSeq != g_lastUploadedSeq)) {
        uint32_t slot = g_fbHdr->activeSlot & 1u;
        const uint8_t* srcPixels = g_fbBase + g_fbHdr->slotOffset[slot];
        uint32_t srcStride = g_fbHdr->stride;

        D3DLOCKED_RECT locked;
        if (SUCCEEDED(g_overlayTex->lpVtbl->LockRect(g_overlayTex, 0, &locked, NULL, D3DLOCK_DISCARD))) {
            uint8_t* dstRow = (uint8_t*)locked.pBits;
            const uint8_t* srcRow = srcPixels;
            if ((uint32_t)locked.Pitch == srcStride) {
                memcpy(dstRow, srcRow, (size_t)srcStride * (size_t)fbH);
            } else {
                for (uint32_t y = 0; y < fbH; ++y) {
                    memcpy(dstRow, srcRow, srcStride);
                    dstRow += locked.Pitch;
                    srcRow += srcStride;
                }
            }
            g_overlayTex->lpVtbl->UnlockRect(g_overlayTex, 0);
            g_lastUploadedGen = fbGen;
            g_lastUploadedSeq = fbSeq;
        }
    }
    LeaveCriticalSection(&g_fbLock);

    if (g_overlayTex == NULL || g_stateBlock == NULL || g_lastUploadedSeq == 0) {
        return;
    }

    // Capture full DX9 device state so NiDX9Renderer is never corrupted
    g_stateBlock->lpVtbl->Capture(g_stateBlock);

    D3DVIEWPORT9 vp;
    vp.X = 0;
    vp.Y = 0;
    vp.Width = g_texW;
    vp.Height = g_texH;
    vp.MinZ = 0.0f;
    vp.MaxZ = 1.0f;
    dev->lpVtbl->SetViewport(dev, &vp);

    dev->lpVtbl->SetVertexShader(dev, NULL);
    dev->lpVtbl->SetPixelShader(dev, NULL);
    dev->lpVtbl->SetFVF(dev, OVERLAY_FVF);

    dev->lpVtbl->SetRenderState(dev, D3DRS_ZENABLE, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_ZWRITEENABLE, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_CULLMODE, D3DCULL_NONE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_LIGHTING, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_FOGENABLE, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_SCISSORTESTENABLE, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_ALPHATESTENABLE, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_ALPHABLENDENABLE, TRUE);
    // Ultralight CPU bitmap uses premultiplied BGRA8 alpha
    dev->lpVtbl->SetRenderState(dev, D3DRS_SRCBLEND, D3DBLEND_ONE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_DESTBLEND, D3DBLEND_INVSRCALPHA);
    dev->lpVtbl->SetRenderState(dev, D3DRS_SEPARATEALPHABLENDENABLE, FALSE);

    dev->lpVtbl->SetTexture(dev, 0, (IDirect3DBaseTexture9*)g_overlayTex);
    dev->lpVtbl->SetTextureStageState(dev, 0, D3DTSS_COLOROP, D3DTOP_SELECTARG1);
    dev->lpVtbl->SetTextureStageState(dev, 0, D3DTSS_COLORARG1, D3DTA_TEXTURE);
    dev->lpVtbl->SetTextureStageState(dev, 0, D3DTSS_ALPHAOP, D3DTOP_SELECTARG1);
    dev->lpVtbl->SetTextureStageState(dev, 0, D3DTSS_ALPHAARG1, D3DTA_TEXTURE);
    dev->lpVtbl->SetTextureStageState(dev, 1, D3DTSS_COLOROP, D3DTOP_DISABLE);
    dev->lpVtbl->SetTextureStageState(dev, 1, D3DTSS_ALPHAOP, D3DTOP_DISABLE);

    dev->lpVtbl->SetSamplerState(dev, 0, D3DSAMP_MINFILTER, D3DTEXF_POINT);
    dev->lpVtbl->SetSamplerState(dev, 0, D3DSAMP_MAGFILTER, D3DTEXF_POINT);
    dev->lpVtbl->SetSamplerState(dev, 0, D3DSAMP_MIPFILTER, D3DTEXF_NONE);
    dev->lpVtbl->SetSamplerState(dev, 0, D3DSAMP_ADDRESSU, D3DTADDRESS_CLAMP);
    dev->lpVtbl->SetSamplerState(dev, 0, D3DSAMP_ADDRESSV, D3DTADDRESS_CLAMP);

    float w = (float)g_texW;
    float h = (float)g_texH;
    OverlayVertex quad[4] = {
        { -0.5f,     -0.5f,     0.0f, 1.0f, 0.0f, 0.0f },
        {  w - 0.5f, -0.5f,     0.0f, 1.0f, 1.0f, 0.0f },
        { -0.5f,      h - 0.5f, 0.0f, 1.0f, 0.0f, 1.0f },
        {  w - 0.5f,  h - 0.5f, 0.0f, 1.0f, 1.0f, 1.0f },
    };
    dev->lpVtbl->DrawPrimitiveUP(dev, D3DPT_TRIANGLESTRIP, 2, quad, sizeof(OverlayVertex));

    g_stateBlock->lpVtbl->Apply(g_stateBlock);

    if (!g_loggedFirstDraw) {
        g_loggedFirstDraw = TRUE;
        XelionLog("[Ultralight] First overlay quad drawn (%ux%u, frameSeq=%u)",
                  g_texW, g_texH, g_lastUploadedSeq);
    }
}

static HRESULT WINAPI Hook_EndScene(IDirect3DDevice9* dev) {
    DrainJSQueueOnMainThread();
    RenderOverlayOnDevice(dev);
    return g_origEndScene(dev);
}

static HRESULT WINAPI Hook_Reset(IDirect3DDevice9* dev, D3DPRESENT_PARAMETERS* pParams) {
    ReleaseDX9Resources();
    HRESULT hr = g_origReset(dev, pParams);
    if (SUCCEEDED(hr) && pParams != NULL && pParams->BackBufferWidth > 0 && pParams->BackBufferHeight > 0) {
        uint32_t newW = pParams->BackBufferWidth;
        uint32_t newH = pParams->BackBufferHeight;
        uint32_t curW = 0, curH = 0;

        EnterCriticalSection(&g_fbLock);
        if (g_fbHdr) {
            curW = g_fbHdr->width;
            curH = g_fbHdr->height;
        }
        LeaveCriticalSection(&g_fbLock);

        if (newW != curW || newH != curH) {
            XelionIpcResize req;
            req.width = newW;
            req.height = newH;
            req.generation = ++g_requestedGen;
            PipeSendMsg(XELION_IPC_CMD_RESIZE, &req, sizeof(req));
            XelionLog("[Ultralight] Requested resize %ux%u (gen=%u)", newW, newH, req.generation);
        }
    }
    return hr;
}

// ---------------------------------------------------------------------------
// WndProc Hook (Alpha Hit-Test + Keyboard Focus Routing)
// ---------------------------------------------------------------------------
static uint16_t GetCurrentModifiers(void) {
    uint16_t m = 0;
    if (GetKeyState(VK_MENU) & 0x8000)    m |= 1;
    if (GetKeyState(VK_CONTROL) & 0x8000) m |= 2;
    if (GetKeyState(VK_SHIFT) & 0x8000)   m |= 4;
    return m;
}

static LRESULT CALLBACK Hook_WndProc(HWND hwnd, UINT msg, WPARAM wParam, LPARAM lParam) {
    if (InterlockedCompareExchange(&g_pipeConnected, 0, 0) != 0) {
        switch (msg) {
            case WM_MOUSEMOVE: {
                int x = GET_X_LPARAM(lParam);
                int y = GET_Y_LPARAM(lParam);
                XelionIpcMouse m;
                m.eventType = XELION_MOUSE_MOVE;
                m.button = XELION_MOUSE_BTN_NONE;
                m.modifiers = GetCurrentModifiers();
                m.x = x;
                m.y = y;
                PipeSendMsg(XELION_IPC_INPUT_MOUSE, &m, sizeof(m));
                if (InterlockedCompareExchange(&g_uiMouseCaptured, 0, 0) != 0) {
                    return 0;
                }
                break;
            }

            case WM_LBUTTONDOWN:
            case WM_RBUTTONDOWN:
            case WM_MBUTTONDOWN: {
                int x = GET_X_LPARAM(lParam);
                int y = GET_Y_LPARAM(lParam);
                if (UltralightHitTestAlpha(x, y)) {
                    XelionIpcMouse m;
                    m.eventType = XELION_MOUSE_DOWN;
                    m.button = (msg == WM_LBUTTONDOWN) ? XELION_MOUSE_BTN_LEFT
                             : (msg == WM_RBUTTONDOWN) ? XELION_MOUSE_BTN_RIGHT
                                                       : XELION_MOUSE_BTN_MIDDLE;
                    m.modifiers = GetCurrentModifiers();
                    m.x = x;
                    m.y = y;
                    InterlockedExchange(&g_uiMouseCaptured, 1);
                    PipeSendMsg(XELION_IPC_INPUT_MOUSE, &m, sizeof(m));
                    return 0;
                } else if (msg == WM_LBUTTONDOWN && PatchUltralight_HasKeyboardFocus()) {
                    // Clicking transparent game world clears UI keyboard focus
                    InterlockedExchange(&g_uiHasKeyboardFocus, 0);
                    PatchUltralight_SendGameToJS("ui:blur", "{}");
                }
                break;
            }

            case WM_LBUTTONUP:
            case WM_RBUTTONUP:
            case WM_MBUTTONUP: {
                int x = GET_X_LPARAM(lParam);
                int y = GET_Y_LPARAM(lParam);
                BOOL wasCaptured = (InterlockedExchange(&g_uiMouseCaptured, 0) != 0);
                if (wasCaptured || UltralightHitTestAlpha(x, y)) {
                    XelionIpcMouse m;
                    m.eventType = XELION_MOUSE_UP;
                    m.button = (msg == WM_LBUTTONUP) ? XELION_MOUSE_BTN_LEFT
                             : (msg == WM_RBUTTONUP) ? XELION_MOUSE_BTN_RIGHT
                                                     : XELION_MOUSE_BTN_MIDDLE;
                    m.modifiers = GetCurrentModifiers();
                    m.x = x;
                    m.y = y;
                    PipeSendMsg(XELION_IPC_INPUT_MOUSE, &m, sizeof(m));
                    return 0;
                }
                break;
            }

            case WM_MOUSEWHEEL:
            case WM_MOUSEHWHEEL: {
                POINT pt = { GET_X_LPARAM(lParam), GET_Y_LPARAM(lParam) };
                ScreenToClient(hwnd, &pt);
                if (UltralightHitTestAlpha(pt.x, pt.y)) {
                    short delta = GET_WHEEL_DELTA_WPARAM(wParam);
                    XelionIpcWheel w;
                    w.deltaX = (msg == WM_MOUSEHWHEEL) ? (int32_t)delta : 0;
                    w.deltaY = (msg == WM_MOUSEWHEEL)  ? (int32_t)delta : 0;
                    w.x = pt.x;
                    w.y = pt.y;
                    PipeSendMsg(XELION_IPC_INPUT_WHEEL, &w, sizeof(w));
                    return 0;
                }
                break;
            }

            case WM_KEYDOWN:
            case WM_SYSKEYDOWN:
                if (wParam == VK_F9) {
                    XelionLog("[Ultralight] F9 pressed -> sending dev:toggle");
                    PatchUltralight_SendGameToJS("dev:toggle", "{}");
                    return 0;
                }
                if (PatchUltralight_HasKeyboardFocus()) {
                    XelionIpcKey k;
                    k.isKeyUp = 0;
                    k.isSystemKey = (msg == WM_SYSKEYDOWN) ? 1 : 0;
                    k.modifiers = GetCurrentModifiers();
                    k.virtualKeyCode = (uint32_t)wParam;
                    k.nativeKeyCode = (uint32_t)lParam;
                    PipeSendMsg(XELION_IPC_INPUT_KEY, &k, sizeof(k));
                    return 0;
                }
                break;

            case WM_KEYUP:
            case WM_SYSKEYUP:
                if (PatchUltralight_HasKeyboardFocus()) {
                    XelionIpcKey k;
                    k.isKeyUp = 1;
                    k.isSystemKey = (msg == WM_SYSKEYUP) ? 1 : 0;
                    k.modifiers = GetCurrentModifiers();
                    k.virtualKeyCode = (uint32_t)wParam;
                    k.nativeKeyCode = (uint32_t)lParam;
                    PipeSendMsg(XELION_IPC_INPUT_KEY, &k, sizeof(k));
                    return 0;
                }
                break;

            case WM_CHAR:
                if (PatchUltralight_HasKeyboardFocus()) {
                    XelionIpcChar c;
                    c.utf16Char = (uint16_t)wParam;
                    c.modifiers = GetCurrentModifiers();
                    PipeSendMsg(XELION_IPC_INPUT_CHAR, &c, sizeof(c));
                    return 0;
                }
                break;

            case WM_DESTROY:
                PipeSendMsg(XELION_IPC_CMD_SHUTDOWN, NULL, 0);
                break;

            default:
                break;
        }
    }

    return CallWindowProcA(g_origWndProc, hwnd, msg, wParam, lParam);
}

// ---------------------------------------------------------------------------
// Init Helpers (Find HWND, Detect x86 Prologue, Launch Host in Job Object)
// ---------------------------------------------------------------------------
typedef struct FindHwndCtx {
    DWORD pid;
    HWND  hwnd;
} FindHwndCtx;

static BOOL CALLBACK EnumWindowsProc(HWND hwnd, LPARAM lParam) {
    FindHwndCtx* ctx = (FindHwndCtx*)lParam;
    DWORD wpid = 0;
    GetWindowThreadProcessId(hwnd, &wpid);
    if (wpid == ctx->pid && IsWindowVisible(hwnd) && GetWindow(hwnd, GW_OWNER) == NULL) {
        RECT rc;
        if (GetClientRect(hwnd, &rc) && (rc.right - rc.left) >= 320 && (rc.bottom - rc.top) >= 200) {
            ctx->hwnd = hwnd;
            return FALSE;
        }
    }
    return TRUE;
}

static void* HookDX9VtableSlot(void** vtbl, size_t index, void* hookFn) {
    DWORD oldProt = 0;
    if (!VirtualProtect(&vtbl[index], sizeof(void*), PAGE_READWRITE, &oldProt)) {
        return NULL;
    }
    void* orig = vtbl[index];
    vtbl[index] = hookFn;
    VirtualProtect(&vtbl[index], sizeof(void*), oldProt, &oldProt);
    return orig;
}

static BOOL HookDX9Vtable(void) {
    HMODULE hD3D9 = GetModuleHandleA("d3d9.dll");
    if (!hD3D9) return FALSE;

    PFN_Direct3DCreate9 pCreate9 = (PFN_Direct3DCreate9)GetProcAddress(hD3D9, "Direct3DCreate9");
    if (!pCreate9) return FALSE;

    IDirect3D9* d3d = pCreate9(D3D_SDK_VERSION);
    if (!d3d) return FALSE;

    WNDCLASSA wc;
    memset(&wc, 0, sizeof(wc));
    wc.lpfnWndProc = DefWindowProcA;
    wc.hInstance = GetModuleHandleA(NULL);
    wc.lpszClassName = "XelionDummyDX9Class";
    RegisterClassA(&wc);

    HWND dummyHwnd = CreateWindowA(
        wc.lpszClassName, "Dummy", WS_OVERLAPPEDWINDOW,
        0, 0, 100, 100, NULL, NULL, wc.hInstance, NULL);

    D3DPRESENT_PARAMETERS pp;
    memset(&pp, 0, sizeof(pp));
    pp.Windowed = TRUE;
    pp.SwapEffect = D3DSWAPEFFECT_DISCARD;
    pp.hDeviceWindow = dummyHwnd ? dummyHwnd : g_gameHwnd;
    pp.BackBufferFormat = D3DFMT_UNKNOWN;

    // Try HARDWARE_VERTEXPROCESSING first (what NiDX9Renderer uses), then SOFTWARE_VERTEXPROCESSING,
    // and hook each distinct vtable pointer so both HAL device classes are covered.
    DWORD behaviorList[2] = {
        D3DCREATE_HARDWARE_VERTEXPROCESSING | D3DCREATE_DISABLE_DRIVER_MANAGEMENT,
        D3DCREATE_SOFTWARE_VERTEXPROCESSING | D3DCREATE_DISABLE_DRIVER_MANAGEMENT
    };
    void** hookedVtbls[2] = { NULL, NULL };
    int hookedCount = 0;

    for (int i = 0; i < 2; ++i) {
        IDirect3DDevice9* dummyDev = NULL;
        HRESULT hr = d3d->lpVtbl->CreateDevice(
            d3d, D3DADAPTER_DEFAULT, D3DDEVTYPE_HAL, pp.hDeviceWindow,
            behaviorList[i], &pp, &dummyDev);
        if (FAILED(hr) || dummyDev == NULL) {
            continue;
        }
        void** vtbl = *(void***)dummyDev;
        BOOL already = FALSE;
        for (int j = 0; j < hookedCount; ++j) {
            if (hookedVtbls[j] == vtbl) already = TRUE;
        }
        if (!already) {
            void* origReset = HookDX9VtableSlot(vtbl, 16, (void*)Hook_Reset);
            void* origEndScene = HookDX9VtableSlot(vtbl, 42, (void*)Hook_EndScene);
            if (origReset && origEndScene) {
                if (!g_origReset) g_origReset = (PFN_Reset)origReset;
                if (!g_origEndScene) g_origEndScene = (PFN_EndScene)origEndScene;
                hookedVtbls[hookedCount++] = vtbl;
                XelionLog("[Ultralight] VTable-hooked DX9[%d] vtbl=0x%08X Reset=0x%08X EndScene=0x%08X",
                          i, (unsigned)(uintptr_t)vtbl,
                          (unsigned)(uintptr_t)origReset,
                          (unsigned)(uintptr_t)origEndScene);
            }
        }
        dummyDev->lpVtbl->Release(dummyDev);
    }

    BOOL ok = (hookedCount > 0);
    if (!ok) {
        XelionLog("[Ultralight] Dummy CreateDevice failed for both HW and SW VP.");
    }

    if (dummyHwnd) DestroyWindow(dummyHwnd);
    UnregisterClassA(wc.lpszClassName, wc.hInstance);
    d3d->lpVtbl->Release(d3d);
    return ok;
}

static BOOL LaunchUiHostProcess(uint32_t initW, uint32_t initH) {
    char clientDir[MAX_PATH];
    DWORD len = GetModuleFileNameA(NULL, clientDir, MAX_PATH);
    if (len == 0) return FALSE;
    char* slash = strrchr(clientDir, '\\');
    if (slash) *slash = '\0';

    char rescoreDir[MAX_PATH];
    char hostExe[MAX_PATH];
    snprintf(rescoreDir, sizeof(rescoreDir), "%s\\rescore", clientDir);
    snprintf(hostExe, sizeof(hostExe), "%s\\xelion-ui-host.exe", rescoreDir);

    if (GetFileAttributesA(hostExe) == INVALID_FILE_ATTRIBUTES) {
        XelionLog("[Ultralight] Host binary not found at %s (overlay disabled)", hostExe);
        return FALSE;
    }

    // Create Named Pipe server BEFORE launching child host
    char pipeName[128];
    snprintf(pipeName, sizeof(pipeName), XELION_UI_PIPE_NAME_FMT, (unsigned long)GetCurrentProcessId());
    g_hPipe = CreateNamedPipeA(
        pipeName,
        PIPE_ACCESS_DUPLEX,
        PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT,
        1,
        XELION_UI_MAX_PAYLOAD_BYTES,
        XELION_UI_MAX_PAYLOAD_BYTES,
        0,
        NULL);
    if (g_hPipe == INVALID_HANDLE_VALUE) {
        XelionLog("[Ultralight] CreateNamedPipeA(%s) failed: %lu", pipeName, GetLastError());
        return FALSE;
    }

    // Create Job Object so closing Fiesta.bin always terminates xelion-ui-host.exe
    g_hJob = CreateJobObjectA(NULL, NULL);
    if (g_hJob != NULL) {
        JOBOBJECT_EXTENDED_LIMIT_INFORMATION jeli;
        memset(&jeli, 0, sizeof(jeli));
        jeli.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
        SetInformationJobObject(g_hJob, JobObjectExtendedLimitInformation, &jeli, sizeof(jeli));
    }

    // Start IPC reader thread before spawning host so ConnectNamedPipe is ready
    HANDLE hReader = CreateThread(NULL, 0, IpcReaderThread, NULL, 0, NULL);
    if (hReader) CloseHandle(hReader);

    char cmdLine[1024];
    snprintf(cmdLine, sizeof(cmdLine),
             "\"%s\" --pid %lu --width %u --height %u --rescore \"%s\"",
             hostExe, (unsigned long)GetCurrentProcessId(), initW, initH, rescoreDir);

    STARTUPINFOA si;
    PROCESS_INFORMATION pi;
    memset(&si, 0, sizeof(si));
    memset(&pi, 0, sizeof(pi));
    si.cb = sizeof(si);

    if (!CreateProcessA(
            hostExe, cmdLine, NULL, NULL, FALSE,
            CREATE_NO_WINDOW | CREATE_SUSPENDED, NULL, rescoreDir, &si, &pi)) {
        XelionLog("[Ultralight] CreateProcessA(%s) failed: %lu", hostExe, GetLastError());
        CloseHandle(g_hPipe);
        g_hPipe = INVALID_HANDLE_VALUE;
        return FALSE;
    }

    if (g_hJob != NULL) {
        AssignProcessToJobObject(g_hJob, pi.hProcess);
    }
    ResumeThread(pi.hThread);
    CloseHandle(pi.hThread);
    g_hHostProc = pi.hProcess;

    XelionLog("[Ultralight] Launched %s (pid=%lu, %ux%u)",
              hostExe, (unsigned long)pi.dwProcessId, initW, initH);
    return TRUE;
}

static DWORD WINAPI UltralightInitThread(LPVOID param) {
    (void)param;

    // Wait for d3d9.dll and main game window
    for (int i = 0; i < 300; ++i) {
        if (GetModuleHandleA("d3d9.dll") != NULL) {
            FindHwndCtx ctx = { GetCurrentProcessId(), NULL };
            EnumWindows(EnumWindowsProc, (LPARAM)&ctx);
            if (ctx.hwnd != NULL) {
                g_gameHwnd = ctx.hwnd;
                break;
            }
        }
        Sleep(100);
    }

    if (g_gameHwnd == NULL) {
        XelionLog("[Ultralight] Timed out waiting for d3d9.dll / game HWND.");
        return 1;
    }

    RECT rc;
    GetClientRect(g_gameHwnd, &rc);
    uint32_t initW = (rc.right > rc.left) ? (uint32_t)(rc.right - rc.left) : 1024;
    uint32_t initH = (rc.bottom > rc.top) ? (uint32_t)(rc.bottom - rc.top) : 768;

    if (!LaunchUiHostProcess(initW, initH)) {
        return 2;
    }

    if (!HookDX9Vtable()) {
        XelionLog("[Ultralight] Failed to hook DX9 vtable.");
        return 3;
    }

    g_origWndProc = (WNDPROC)SetWindowLongPtrA(
        g_gameHwnd, GWLP_WNDPROC, (LONG_PTR)Hook_WndProc);
    XelionLog("[Ultralight] Subclassed HWND 0x%08X (%ux%u).",
              (unsigned)(uintptr_t)g_gameHwnd, initW, initH);
    return 0;
}

void PatchUltralight_Install(void) {
    if (!g_locksInit) {
        InitializeCriticalSection(&g_fbLock);
        InitializeCriticalSection(&g_pipeWriteLock);
        InitializeCriticalSection(&g_jsQueueLock);
        g_locksInit = TRUE;
    }

    HANDLE hThread = CreateThread(NULL, 0, UltralightInitThread, NULL, 0, NULL);
    if (hThread) {
        CloseHandle(hThread);
    }
    XelionLog("[Ultralight] Init thread started.");
}
