// XelionCore — Ultralight 2.0 Out-of-Process Overlay Module (Win32 x86)
//
// Hooks Direct3DCreate9 via Fiesta.exe's GetProcAddress IAT to intercept the
// exact IDirect3DDevice9 instance created by Gamebryo 2.0.2 (NiDX9Renderer),
// vtable-hooks Reset (16) and EndScene (42), subclasses the game HWND for
// alpha hit-tested input, launches rescore\xelion-ui-host.exe in a Job Object,
// and communicates over a full-duplex OVERLAPPED Named Pipe + Shared Memory.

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

typedef FARPROC (WINAPI *PFN_GetProcAddress)(HMODULE hModule, LPCSTR lpProcName);
typedef IDirect3D9* (WINAPI *PFN_Direct3DCreate9)(UINT SDKVersion);
typedef HRESULT (WINAPI *PFN_D3D9_CreateDevice)(
    IDirect3D9* self, UINT Adapter, D3DDEVTYPE DeviceType, HWND hFocusWindow,
    DWORD BehaviorFlags, D3DPRESENT_PARAMETERS* pPresentationParameters,
    IDirect3DDevice9** ppReturnedDeviceInterface);
typedef HRESULT (WINAPI *PFN_EndScene)(IDirect3DDevice9* dev);
typedef HRESULT (WINAPI *PFN_Reset)(IDirect3DDevice9* dev, D3DPRESENT_PARAMETERS* pPresentationParameters);
typedef HRESULT (WINAPI *PFN_SetTransform)(IDirect3DDevice9* dev, D3DTRANSFORMSTATETYPE State, const D3DMATRIX* pMatrix);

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

typedef unsigned int (__fastcall *PFN_NiDX9_EndFrame)(void* self, void* edx);
#define FIESTA_ADDR_NIDX9_ENDFRAME 0x008E2580u

static PFN_GetProcAddress g_origGetProcAddress = NULL;
static PFN_Direct3DCreate9 g_origDirect3DCreate9 = NULL;
static PFN_D3D9_CreateDevice g_origCreateDevice = NULL;
static PFN_NiDX9_EndFrame g_origNiDX9EndFrame = NULL;
static PFN_Reset g_origReset = NULL;
static PFN_SetTransform g_origSetTransform = NULL;

static IDirect3DStateBlock9* g_stateBlock = NULL;
static IDirect3DTexture9* g_overlayTex = NULL;
static uint32_t g_texW = 0;
static uint32_t g_texH = 0;
static uint32_t g_lastUploadedGen = 0;
static uint32_t g_lastUploadedSeq = 0;
static uint32_t g_requestedGen = 1;
static BOOL g_loggedFirstEndScene = FALSE;
static BOOL g_loggedFirstDraw = FALSE;

static HANDLE g_hFbMap = NULL;
static uint8_t* g_fbBase = NULL;
static XelionFBHeader* g_fbHdr = NULL;

static HANDLE g_hPipe = INVALID_HANDLE_VALUE;
static HANDLE g_hReadEvent = NULL;
static HANDLE g_hWriteEvent = NULL;
static HANDLE g_hJob = NULL;
static HANDLE g_hHostProc = NULL;
static volatile LONG g_hostLaunched = 0;
static volatile LONG g_pipeConnected = 0;
static volatile LONG g_uiHasKeyboardFocus = 0;
static volatile LONG g_uiMouseCaptured = 0;

static JsQueueItem g_jsQueue[JS_QUEUE_CAP];
static uint32_t g_jsQueueHead = 0;
static uint32_t g_jsQueueTail = 0;

// ---------------------------------------------------------------------------
// Public API
// ---------------------------------------------------------------------------
static BOOL UltralightHitTestAlpha(int x, int y);

BOOL PatchUltralight_HasKeyboardFocus(void) {
    return InterlockedCompareExchange(&g_uiHasKeyboardFocus, 0, 0) != 0;
}

BOOL PatchUltralight_IsMouseCaptured(void) {
    return InterlockedCompareExchange(&g_uiMouseCaptured, 0, 0) != 0;
}

BOOL PatchUltralight_IsMouseOverUI(void) {
    if (InterlockedCompareExchange(&g_uiMouseCaptured, 0, 0) != 0) {
        return TRUE;
    }
    if (g_gameHwnd == NULL || InterlockedCompareExchange(&g_pipeConnected, 0, 0) == 0) {
        return FALSE;
    }
    POINT pt;
    if (!GetCursorPos(&pt) || !ScreenToClient(g_gameHwnd, &pt)) {
        return FALSE;
    }
    return UltralightHitTestAlpha(pt.x, pt.y);
}

// ---------------------------------------------------------------------------
// Full-Duplex OVERLAPPED Named Pipe I/O (zero read/write deadlock)
// ---------------------------------------------------------------------------
static BOOL PipeWriteAll(HANDLE hPipe, const void* data, size_t len) {
    if (hPipe == INVALID_HANDLE_VALUE || hPipe == NULL || g_hWriteEvent == NULL) return FALSE;
    const uint8_t* ptr = (const uint8_t*)data;
    size_t remaining = len;
    while (remaining > 0) {
        OVERLAPPED ov;
        memset(&ov, 0, sizeof(ov));
        ov.hEvent = g_hWriteEvent;
        ResetEvent(g_hWriteEvent);

        DWORD written = 0;
        BOOL ok = WriteFile(hPipe, ptr, (DWORD)remaining, &written, &ov);
        if (!ok) {
            if (GetLastError() != ERROR_IO_PENDING) {
                return FALSE;
            }
            if (!GetOverlappedResult(hPipe, &ov, &written, TRUE)) {
                return FALSE;
            }
        }
        if (written == 0) return FALSE;
        ptr += written;
        remaining -= written;
    }
    return TRUE;
}

static BOOL PipeReadAll(HANDLE hPipe, void* data, size_t len) {
    if (hPipe == INVALID_HANDLE_VALUE || hPipe == NULL || g_hReadEvent == NULL) return FALSE;
    uint8_t* ptr = (uint8_t*)data;
    size_t remaining = len;
    while (remaining > 0) {
        OVERLAPPED ov;
        memset(&ov, 0, sizeof(ov));
        ov.hEvent = g_hReadEvent;
        ResetEvent(g_hReadEvent);

        DWORD got = 0;
        BOOL ok = ReadFile(hPipe, ptr, (DWORD)remaining, &got, &ov);
        if (!ok) {
            if (GetLastError() != ERROR_IO_PENDING) {
                return FALSE;
            }
            if (!GetOverlappedResult(hPipe, &ov, &got, TRUE)) {
                return FALSE;
            }
        }
        if (got == 0) return FALSE;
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
    g_lastUploadedSeq = 0;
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
        int sx = x;
        int sy = y;
        if (g_gameHwnd != NULL) {
            RECT rc;
            if (GetClientRect(g_gameHwnd, &rc) && rc.right > rc.left && rc.bottom > rc.top) {
                int cw = rc.right - rc.left;
                int ch = rc.bottom - rc.top;
                if ((uint32_t)cw != w || (uint32_t)ch != h) {
                    sx = (int)((int64_t)x * (int64_t)w / cw);
                    sy = (int)((int64_t)y * (int64_t)h / ch);
                }
            }
        }
        if (sx >= 0 && sy >= 0 && (uint32_t)sx < w && (uint32_t)sy < h) {
            uint32_t slot = g_fbHdr->activeSlot & 1u;
            const uint8_t* pixels = g_fbBase + g_fbHdr->slotOffset[slot];
            const uint8_t* px = pixels + (size_t)sy * g_fbHdr->stride + (size_t)sx * 4u;
            if (px[3] > 0) {
                hit = TRUE;
            }
        }
    }
    LeaveCriticalSection(&g_fbLock);
    return hit;
}

// ---------------------------------------------------------------------------
// IPC Reader Thread (OVERLAPPED)
// ---------------------------------------------------------------------------
static DWORD WINAPI IpcReaderThread(LPVOID param) {
    (void)param;

    OVERLAPPED connOv;
    memset(&connOv, 0, sizeof(connOv));
    connOv.hEvent = g_hReadEvent;
    ResetEvent(g_hReadEvent);

    if (!ConnectNamedPipe(g_hPipe, &connOv)) {
        DWORD err = GetLastError();
        if (err == ERROR_IO_PENDING) {
            DWORD dummy = 0;
            if (!GetOverlappedResult(g_hPipe, &connOv, &dummy, TRUE)) {
                XelionLog("[Ultralight] ConnectNamedPipe overlapped failed: %lu", GetLastError());
                return 1;
            }
        } else if (err != ERROR_PIPE_CONNECTED) {
            XelionLog("[Ultralight] ConnectNamedPipe failed: %lu", err);
            return 1;
        }
    }

    InterlockedExchange(&g_pipeConnected, 1);
    XelionLog("[Ultralight] IPC pipe connected (overlapped full-duplex).");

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
    g_loggedFirstEndScene = FALSE;
    g_loggedFirstDraw = FALSE;
}

static void RenderOverlayOnDevice(IDirect3DDevice9* dev) {
    if (!g_locksInit || dev == NULL) return;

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
        uint32_t seqSnap = (g_fbHdr != NULL) ? g_fbHdr->frameSeq : 0;
        uint32_t genSnap = (g_fbHdr != NULL) ? g_fbHdr->generation : 0;
        XelionLog("[Ultralight] First EndScene reached (dev=0x%08X, isBackBuffer=%d, gen=%u, fbSeq=%u)",
                  (unsigned)(uintptr_t)dev, (int)isBackBuffer, genSnap, seqSnap);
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

static LRESULT CALLBACK Hook_WndProc(HWND hwnd, UINT msg, WPARAM wParam, LPARAM lParam);

static void EnsureWndProcSubclassed(void) {
    if (g_gameHwnd == NULL) return;
    WNDPROC cur = (WNDPROC)GetWindowLongPtrA(g_gameHwnd, GWLP_WNDPROC);
    if (cur != NULL && cur != Hook_WndProc) {
        g_origWndProc = cur;
        SetWindowLongPtrA(g_gameHwnd, GWLP_WNDPROC, (LONG_PTR)Hook_WndProc);
        XelionLog("[Ultralight] Re-subclassed game HWND 0x%08X (prev=0x%08X)",
                  (unsigned)(uintptr_t)g_gameHwnd, (unsigned)(uintptr_t)cur);
    }
}

#define FIESTA_ADDR_UI_MODAL_WIN      0x00B59774u
#define FIESTA_ADDR_LOGOUT_WIN_HIDE   0x005A4800u
#define FIESTA_ADDR_LOGOUT_WIN_SHOW   0x005A4840u
#define FIESTA_ADDR_SYSTEM_WIN_CREATE 0x0059B320u
#define FIESTA_ADDR_SYSTEM_WIN_DTOR   0x0059BF50u

typedef void         (__fastcall *PFN_LogoutWinHide)(void* self, void* edx);
typedef double       (__fastcall *PFN_LogoutWinShow)(void* self, void* edx);
typedef unsigned int (__fastcall *PFN_SystemWinCreate)(void* self, void* edx, int parent);
typedef void*        (__fastcall *PFN_SystemWinDtor)(void* self, void* edx, unsigned char flags);
typedef uint8_t      (__thiscall *PFN_PgWinIsShow)(void* self);

static PFN_LogoutWinHide   g_origLogoutWinHide    = NULL;
static PFN_LogoutWinShow   g_origLogoutWinShow    = NULL;
static PFN_SystemWinCreate g_origSystemWinCreate  = NULL;
static PFN_SystemWinDtor   g_origSystemWinDtor    = NULL;
static void*               g_systemWinPtr         = NULL;
static volatile LONG       g_logoutDimActive      = 0;
static volatile LONG       g_uiOpenWindowCount    = 0;
static volatile DWORD      g_suppressEscUntilTick = 0;
static BOOL                g_overlayRenderedPreUI = FALSE;

void PatchUltralight_SetOpenWindowCount(int count) {
    if (count < 0) count = 0;
    InterlockedExchange(&g_uiOpenWindowCount, (LONG)count);
}

BOOL PatchUltralight_ShouldSuppressEscape(void) {
    if (InterlockedCompareExchange(&g_uiOpenWindowCount, 0, 0) > 0) return TRUE;
    DWORD until = g_suppressEscUntilTick;
    if (until != 0 && (int32_t)(until - GetTickCount()) > 0) return TRUE;
    return FALSE;
}

static void __fastcall Hook_LogoutWinHide(void* self, void* edx) {
    InterlockedExchange(&g_logoutDimActive, 0);
    if (g_origLogoutWinHide) g_origLogoutWinHide(self, edx);
}

static double __fastcall Hook_LogoutWinShow(void* self, void* edx) {
    InterlockedExchange(&g_logoutDimActive, 1);
    return g_origLogoutWinShow ? g_origLogoutWinShow(self, edx) : 0.0;
}

static unsigned int __fastcall Hook_SystemWinCreate(void* self, void* edx, int parent) {
    unsigned int res = g_origSystemWinCreate ? g_origSystemWinCreate(self, edx, parent) : 0;
    if ((char)res != 0) {
        g_systemWinPtr = self;
    }
    return res;
}

static void* __fastcall Hook_SystemWinDtor(void* self, void* edx, unsigned char flags) {
    if (g_systemWinPtr == self) {
        g_systemWinPtr = NULL;
    }
    return g_origSystemWinDtor ? g_origSystemWinDtor(self, edx, flags) : self;
}

static BOOL ShouldRenderOverlayBehindUI(void) {
    if (InterlockedCompareExchange(&g_logoutDimActive, 0, 0) != 0) return TRUE;
    if (*(void* const*)(uintptr_t)FIESTA_ADDR_UI_MODAL_WIN != NULL) return TRUE;
    if (g_systemWinPtr != NULL) {
        void** vtbl = *(void***)g_systemWinPtr;
        if (vtbl != NULL && ((PFN_PgWinIsShow)vtbl[0x104 / 4])(g_systemWinPtr) != 0) {
            return TRUE;
        }
    }
    return FALSE;
}

void PatchUltralight_RenderPreUI(void* d3dDevice) {
    if (d3dDevice == NULL) return;
    if (!ShouldRenderOverlayBehindUI()) return;
    RenderOverlayOnDevice((IDirect3DDevice9*)d3dDevice);
    g_overlayRenderedPreUI = TRUE;
}

static unsigned int __fastcall Hook_NiDX9_EndFrame(void* self, void* edx) {
    EnsureWndProcSubclassed();
    DrainJSQueueOnMainThread();
    if (g_gameHwnd != NULL && PatchUltralight_HasKeyboardFocus() &&
        GetForegroundWindow() == g_gameHwnd && GetFocus() != g_gameHwnd) {
        SetFocus(g_gameHwnd);
    }

    BOOL alreadyRendered = g_overlayRenderedPreUI;
    g_overlayRenderedPreUI = FALSE;

    if (!alreadyRendered && self != NULL && *((const uint8_t*)self + 0x4F8) == 0) {
        IDirect3DDevice9* dev = *(IDirect3DDevice9**)((const uint8_t*)self + 0x84);
        if (dev != NULL) {
            RenderOverlayOnDevice(dev);
        }
    }
    return g_origNiDX9EndFrame(self, edx);
}

static void* HookComVtableSlot(void** vtbl, size_t index, void* hookFn);

static HRESULT WINAPI Hook_SetTransform(IDirect3DDevice9* dev, D3DTRANSFORMSTATETYPE State, const D3DMATRIX* pMatrix) {
    if (pMatrix != NULL) {
        PatchPetTag_OnSetTransform((DWORD)State, (const float*)pMatrix);
    }
    return g_origSetTransform(dev, State, pMatrix);
}

static HRESULT WINAPI Hook_Reset(IDirect3DDevice9* dev, D3DPRESENT_PARAMETERS* pParams) {
    ReleaseDX9Resources();
    PatchPetTag_OnLostDevice();
    HRESULT hr = g_origReset(dev, pParams);
    if (SUCCEEDED(hr)) {
        PatchPetTag_OnResetDevice();
        void** vtbl = *(void***)dev;
        void* r = HookComVtableSlot(vtbl, 16, (void*)Hook_Reset);
        if (r && r != (void*)Hook_Reset) g_origReset = (PFN_Reset)r;
        void* st = HookComVtableSlot(vtbl, 44, (void*)Hook_SetTransform);
        if (st && st != (void*)Hook_SetTransform) g_origSetTransform = (PFN_SetTransform)st;
        XelionLog("[Ultralight] Reset() succeeded (vtbl=0x%08X)", (unsigned)(uintptr_t)vtbl);
    }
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
                    if (GetFocus() != hwnd) {
                        SetFocus(hwnd);
                    }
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
                } else if (msg == WM_LBUTTONDOWN) {
                    if (PatchUltralight_HasKeyboardFocus()) {
                        InterlockedExchange(&g_uiHasKeyboardFocus, 0);
                        PatchUltralight_SendGameToJS("ui:blur", "{}");
                    }
                    BridgePackets_SendWaterClickProbe(hwnd, x, y);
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
                if (wParam == VK_ESCAPE && InterlockedCompareExchange(&g_uiOpenWindowCount, 0, 0) > 0) {
                    if ((lParam & 0x40000000) == 0) {
                        g_suppressEscUntilTick = GetTickCount() + 250u;
                        PatchUltralight_SendGameToJS("ui:escape", "{}");
                    }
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
                if (wParam == VK_ESCAPE && PatchUltralight_ShouldSuppressEscape()) {
                    return 0;
                }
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
                    uint16_t utf16 = (uint16_t)(wParam & 0xFFFFu);
                    if (utf16 >= 0x80u && utf16 <= 0xFFu) {
                        char ansiCh = (char)(utf16 & 0xFFu);
                        WCHAR wch = 0;
                        if (MultiByteToWideChar(CP_ACP, 0, &ansiCh, 1, &wch, 1) == 1) {
                            utf16 = (uint16_t)wch;
                        }
                    }
                    c.utf16Char = utf16;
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
// Host Launch (Job Object + OVERLAPPED Named Pipe)
// ---------------------------------------------------------------------------
static BOOL LaunchUiHostProcess(uint32_t initW, uint32_t initH) {
    if (InterlockedCompareExchange(&g_hostLaunched, 1, 0) != 0) {
        return TRUE;
    }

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

    g_hReadEvent = CreateEventA(NULL, TRUE, FALSE, NULL);
    g_hWriteEvent = CreateEventA(NULL, TRUE, FALSE, NULL);

    char pipeName[128];
    snprintf(pipeName, sizeof(pipeName), XELION_UI_PIPE_NAME_FMT, (unsigned long)GetCurrentProcessId());
    g_hPipe = CreateNamedPipeA(
        pipeName,
        PIPE_ACCESS_DUPLEX | FILE_FLAG_OVERLAPPED,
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

    g_hJob = CreateJobObjectA(NULL, NULL);
    if (g_hJob != NULL) {
        JOBOBJECT_EXTENDED_LIMIT_INFORMATION jeli;
        memset(&jeli, 0, sizeof(jeli));
        jeli.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
        SetInformationJobObject(g_hJob, JobObjectExtendedLimitInformation, &jeli, sizeof(jeli));
    }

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

// ---------------------------------------------------------------------------
// Direct3DCreate9 -> IDirect3D9::CreateDevice -> Real IDirect3DDevice9 VTable Hook
// ---------------------------------------------------------------------------
static void* HookComVtableSlot(void** vtbl, size_t index, void* hookFn) {
    DWORD oldProt = 0;
    if (!VirtualProtect(&vtbl[index], sizeof(void*), PAGE_READWRITE, &oldProt)) {
        return NULL;
    }
    void* orig = vtbl[index];
    if (orig != hookFn) {
        vtbl[index] = hookFn;
    }
    VirtualProtect(&vtbl[index], sizeof(void*), oldProt, &oldProt);
    return orig;
}

static HRESULT WINAPI Hook_D3D9_CreateDevice(
    IDirect3D9* self, UINT Adapter, D3DDEVTYPE DeviceType, HWND hFocusWindow,
    DWORD BehaviorFlags, D3DPRESENT_PARAMETERS* pPresentationParameters,
    IDirect3DDevice9** ppReturnedDeviceInterface)
{
    HRESULT hr = g_origCreateDevice(
        self, Adapter, DeviceType, hFocusWindow, BehaviorFlags,
        pPresentationParameters, ppReturnedDeviceInterface);

    if (SUCCEEDED(hr) && ppReturnedDeviceInterface != NULL && *ppReturnedDeviceInterface != NULL) {
        IDirect3DDevice9* realDev = *ppReturnedDeviceInterface;
        void** vtbl = *(void***)realDev;

        void* origReset = HookComVtableSlot(vtbl, 16, (void*)Hook_Reset);
        if (origReset != (void*)Hook_Reset) g_origReset = (PFN_Reset)origReset;

        void* origSetT = HookComVtableSlot(vtbl, 44, (void*)Hook_SetTransform);
        if (origSetT != (void*)Hook_SetTransform) g_origSetTransform = (PFN_SetTransform)origSetT;

        HWND targetHwnd = hFocusWindow;
        if (targetHwnd == NULL && pPresentationParameters != NULL) {
            targetHwnd = pPresentationParameters->hDeviceWindow;
        }

        uint32_t initW = 1024;
        uint32_t initH = 768;
        if (pPresentationParameters != NULL &&
            pPresentationParameters->BackBufferWidth > 0 &&
            pPresentationParameters->BackBufferHeight > 0) {
            initW = pPresentationParameters->BackBufferWidth;
            initH = pPresentationParameters->BackBufferHeight;
        } else if (targetHwnd != NULL) {
            RECT rc;
            if (GetClientRect(targetHwnd, &rc) && rc.right > rc.left && rc.bottom > rc.top) {
                initW = (uint32_t)(rc.right - rc.left);
                initH = (uint32_t)(rc.bottom - rc.top);
            }
        }

        XelionLog("[Ultralight] Intercepted real IDirect3DDevice9=0x%08X vtbl=0x%08X (%ux%u, hwnd=0x%08X)",
                  (unsigned)(uintptr_t)realDev, (unsigned)(uintptr_t)vtbl,
                  initW, initH, (unsigned)(uintptr_t)targetHwnd);

        if (targetHwnd != NULL && g_gameHwnd == NULL) {
            g_gameHwnd = targetHwnd;
            g_origWndProc = (WNDPROC)SetWindowLongPtrA(
                g_gameHwnd, GWLP_WNDPROC, (LONG_PTR)Hook_WndProc);
            XelionLog("[Ultralight] Subclassed game HWND 0x%08X", (unsigned)(uintptr_t)g_gameHwnd);
        }

        LaunchUiHostProcess(initW, initH);
    }

    return hr;
}

static IDirect3D9* WINAPI Hook_Direct3DCreate9(UINT SDKVersion) {
    IDirect3D9* d3d = g_origDirect3DCreate9(SDKVersion);
    if (d3d != NULL) {
        void** vtbl = *(void***)d3d;
        void* origCreateDev = HookComVtableSlot(vtbl, 16, (void*)Hook_D3D9_CreateDevice);
        if (origCreateDev != (void*)Hook_D3D9_CreateDevice) {
            g_origCreateDevice = (PFN_D3D9_CreateDevice)origCreateDev;
            XelionLog("[Ultralight] Hooked IDirect3D9::CreateDevice @ 0x%08X (vtbl=0x%08X)",
                      (unsigned)(uintptr_t)g_origCreateDevice, (unsigned)(uintptr_t)vtbl);
        }
    }
    return d3d;
}

static FARPROC WINAPI Hook_GetProcAddress(HMODULE hModule, LPCSTR lpProcName) {
    FARPROC res = g_origGetProcAddress(hModule, lpProcName);
    if (res != NULL && ((uintptr_t)lpProcName > 0xFFFFu)) {
        if (strcmp(lpProcName, "Direct3DCreate9") == 0) {
            g_origDirect3DCreate9 = (PFN_Direct3DCreate9)res;
            XelionLog("[Ultralight] Intercepted GetProcAddress(\"Direct3DCreate9\") -> 0x%08X",
                      (unsigned)(uintptr_t)res);
            return (FARPROC)Hook_Direct3DCreate9;
        }
    }
    return res;
}

static BOOL HookExeIatFunction(const char* dllName, const char* funcName, void* hookFn, void** outOrig) {
    uint8_t* base = (uint8_t*)GetModuleHandleA(NULL);
    if (!base) return FALSE;

    PIMAGE_DOS_HEADER dos = (PIMAGE_DOS_HEADER)base;
    if (dos->e_magic != IMAGE_DOS_SIGNATURE) return FALSE;

    PIMAGE_NT_HEADERS nt = (PIMAGE_NT_HEADERS)(base + dos->e_lfanew);
    if (nt->Signature != IMAGE_NT_SIGNATURE) return FALSE;

    DWORD impRva = nt->OptionalHeader.DataDirectory[IMAGE_DIRECTORY_ENTRY_IMPORT].VirtualAddress;
    if (impRva == 0) return FALSE;

    PIMAGE_IMPORT_DESCRIPTOR imp = (PIMAGE_IMPORT_DESCRIPTOR)(base + impRva);
    for (; imp->Name != 0; ++imp) {
        const char* modName = (const char*)(base + imp->Name);
        if (_stricmp(modName, dllName) != 0) continue;

        PIMAGE_THUNK_DATA origThunk = (PIMAGE_THUNK_DATA)(base + (imp->OriginalFirstThunk ? imp->OriginalFirstThunk : imp->FirstThunk));
        PIMAGE_THUNK_DATA iatThunk  = (PIMAGE_THUNK_DATA)(base + imp->FirstThunk);

        for (; origThunk->u1.AddressOfData != 0; ++origThunk, ++iatThunk) {
            if (IMAGE_SNAP_BY_ORDINAL(origThunk->u1.Ordinal)) continue;
            PIMAGE_IMPORT_BY_NAME ibn = (PIMAGE_IMPORT_BY_NAME)(base + origThunk->u1.AddressOfData);
            if (strcmp((const char*)ibn->Name, funcName) == 0) {
                DWORD oldProt = 0;
                if (!VirtualProtect(&iatThunk->u1.Function, sizeof(void*), PAGE_READWRITE, &oldProt)) {
                    return FALSE;
                }
                if (outOrig) *outOrig = (void*)(uintptr_t)iatThunk->u1.Function;
                iatThunk->u1.Function = (uintptr_t)hookFn;
                VirtualProtect(&iatThunk->u1.Function, sizeof(void*), oldProt, &oldProt);
                return TRUE;
            }
        }
    }
    return FALSE;
}

void PatchUltralight_Install(void) {
    if (!g_locksInit) {
        InitializeCriticalSection(&g_fbLock);
        InitializeCriticalSection(&g_pipeWriteLock);
        InitializeCriticalSection(&g_jsQueueLock);
        g_locksInit = TRUE;
    }

    // Hook NiDX9Renderer::vfunc_67 (0x008E2580, exact 10-byte prologue: PUSH ESI; MOV ESI,ECX; CMP [ESI+4F8],0)
    // Runs on every single frame rendered by Gamebryo right before IDirect3DDevice9::EndScene().
    g_origNiDX9EndFrame = (PFN_NiDX9_EndFrame)XelionInstallDetour(
        FIESTA_ADDR_NIDX9_ENDFRAME, (void*)Hook_NiDX9_EndFrame, 10);

    // Hook WaitingForLogoutWin::OnHide (7-byte MOV) & OnShow (6-byte FLD) so Ultralight
    // automatically renders behind the "Desconectando..." dark screen dim & modal dialog.
    g_origLogoutWinHide = (PFN_LogoutWinHide)XelionInstallDetour(
        FIESTA_ADDR_LOGOUT_WIN_HIDE, (void*)Hook_LogoutWinHide, 7);
    g_origLogoutWinShow = (PFN_LogoutWinShow)XelionInstallDetour(
        FIESTA_ADDR_LOGOUT_WIN_SHOW, (void*)Hook_LogoutWinShow, 6);

    // Hook SystemWin::Create (5-byte prologue) & Dtor (6-byte prologue) so the ESC Options
    // menu always renders on top of Ultralight even if opened from the HUD button.
    g_origSystemWinCreate = (PFN_SystemWinCreate)XelionInstallDetour(
        FIESTA_ADDR_SYSTEM_WIN_CREATE, (void*)Hook_SystemWinCreate, 5);
    g_origSystemWinDtor = (PFN_SystemWinDtor)XelionInstallDetour(
        FIESTA_ADDR_SYSTEM_WIN_DTOR, (void*)Hook_SystemWinDtor, 6);

    BOOL hooked = HookExeIatFunction(
        "KERNEL32.dll", "GetProcAddress",
        (void*)Hook_GetProcAddress, (void**)&g_origGetProcAddress);
    XelionLog("[Ultralight] Installed NiDX9::EndFrame detour=0x%08X + LogoutWin hooks + GetProcAddress IAT hook=%d",
              (unsigned)(uintptr_t)g_origNiDX9EndFrame, (int)hooked);
}
