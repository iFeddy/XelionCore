// XelionCore — Floating Pet Owner Tag (<de NombreDueño>) (Win32 x86, pure C)
// Renders a small guild-style yellow label above each active Pet nameplate using D3DXFont.

#include "patch_common.h"
#include <d3d9.h>
#include <math.h>
#include <stdio.h>
#include <string.h>

#define FIESTA_ADDR_OBJMGR      0x00A8BA98u
#define FIESTA_ADDR_GET_OBJECT  0x006466B0u
#define MAX_PET_TAGS            64

typedef void* (__thiscall *PFN_GetObjectByHandle)(void* objMgr, uint32_t handle);

typedef HRESULT (WINAPI *PFN_D3DXCreateFontA)(
    IDirect3DDevice9* pDevice,
    INT Height,
    UINT Width,
    UINT Weight,
    UINT MipLevels,
    BOOL Italic,
    DWORD CharSet,
    DWORD OutputPrecision,
    DWORD Quality,
    DWORD PitchAndFamily,
    LPCSTR pFaceName,
    void** ppFont);

// ID3DXFont vtable slots (d3dx9core.h):
//   Release=2, DrawTextA=14, OnLostDevice=16, OnResetDevice=17
typedef ULONG (WINAPI *PFN_FontRelease)(void* self);
typedef INT   (WINAPI *PFN_FontDrawTextA)(void* self, void* sprite, LPCSTR str, INT count, LPRECT rect, DWORD format, D3DCOLOR color);
typedef HRESULT (WINAPI *PFN_FontNotify)(void* self);

typedef struct {
    uint16_t handle;
    char     owner[24];
} PetOwnerTag;

static PetOwnerTag            g_PetTags[MAX_PET_TAGS];
static float                  g_PendingView[16];
static BOOL                   g_HasPendingView = FALSE;
static float                  g_LastView3D[16];
static float                  g_LastProj3D[16];
static BOOL                   g_HasView3D      = FALSE;
static BOOL                   g_HasProj3D      = FALSE;
static void*                  g_TagFont        = NULL;
static BOOL                   g_FontFailed     = FALSE;
static IDirect3DStateBlock9*  g_TagStateBlock  = NULL;
static BOOL                   g_LoggedFirstTag = FALSE;

void PatchPetTag_Set(uint16_t handle, const char* owner) {
    if (handle == 0) return;
    if (owner == NULL || owner[0] == '\0') {
        PatchPetTag_Remove(handle);
        return;
    }
    int freeSlot = -1;
    for (int i = 0; i < MAX_PET_TAGS; ++i) {
        if (g_PetTags[i].handle == handle) {
            strncpy(g_PetTags[i].owner, owner, sizeof(g_PetTags[i].owner) - 1);
            g_PetTags[i].owner[sizeof(g_PetTags[i].owner) - 1] = '\0';
            return;
        }
        if (freeSlot < 0 && g_PetTags[i].handle == 0) {
            freeSlot = i;
        }
    }
    if (freeSlot >= 0) {
        g_PetTags[freeSlot].handle = handle;
        strncpy(g_PetTags[freeSlot].owner, owner, sizeof(g_PetTags[freeSlot].owner) - 1);
        g_PetTags[freeSlot].owner[sizeof(g_PetTags[freeSlot].owner) - 1] = '\0';
    }
}

void PatchPetTag_Remove(uint16_t handle) {
    if (handle == 0) return;
    for (int i = 0; i < MAX_PET_TAGS; ++i) {
        if (g_PetTags[i].handle == handle) {
            g_PetTags[i].handle = 0;
            g_PetTags[i].owner[0] = '\0';
            return;
        }
    }
}

void PatchPetTag_Clear(void) {
    memset(g_PetTags, 0, sizeof(g_PetTags));
}

void PatchPetTag_OnSetTransform(DWORD state, const float* mat) {
    if (mat == NULL) return;
    if (state == (DWORD)D3DTS_VIEW) {
        memcpy(g_PendingView, mat, sizeof(g_PendingView));
        g_HasPendingView = TRUE;
    } else if (state == (DWORD)D3DTS_PROJECTION) {
        // NiDX9Renderer::vfunc_70 sets D3DTS_VIEW then D3DTS_PROJECTION.
        // Only commit view+proj for the main 3D world perspective camera:
        //   - perspective: m[15] ~= 0.0, m[11] ~= 1.0
        //   - not 1:1 unit pass: !(m[0] ~= 1.0 && m[5] ~= 1.0)
        //   - not origin-centered view: |V12| + |V13| + |V14| > 1.0
        if (fabsf(mat[15]) < 0.001f && fabsf(mat[11] - 1.0f) < 0.001f &&
            !(fabsf(mat[0] - 1.0f) < 0.001f && fabsf(mat[5] - 1.0f) < 0.001f) &&
            g_HasPendingView &&
            (fabsf(g_PendingView[12]) + fabsf(g_PendingView[13]) + fabsf(g_PendingView[14]) > 1.0f)) {
            memcpy(g_LastProj3D, mat, sizeof(g_LastProj3D));
            g_HasProj3D = TRUE;
            memcpy(g_LastView3D, g_PendingView, sizeof(g_LastView3D));
            g_HasView3D = TRUE;
        }
    }
}

static BOOL EnsureTagFont(IDirect3DDevice9* dev) {
    if (g_TagFont != NULL) return TRUE;
    if (g_FontFailed || dev == NULL) return FALSE;
    HMODULE d3dx = GetModuleHandleA("d3dx9_25.dll");
    if (d3dx == NULL) {
        d3dx = LoadLibraryA("d3dx9_25.dll");
    }
    if (d3dx == NULL) {
        g_FontFailed = TRUE;
        return FALSE;
    }
    PFN_D3DXCreateFontA createFont = (PFN_D3DXCreateFontA)GetProcAddress(d3dx, "D3DXCreateFontA");
    if (createFont == NULL) {
        g_FontFailed = TRUE;
        return FALSE;
    }
    void* font = NULL;
    HRESULT hr = createFont(
        dev,
        12,                     // small crisp guild-style height
        0,
        FW_BOLD,
        1,
        FALSE,
        DEFAULT_CHARSET,
        OUT_DEFAULT_PRECIS,
        ANTIALIASED_QUALITY,
        DEFAULT_PITCH | FF_DONTCARE,
        "Tahoma",
        &font);
    if (FAILED(hr) || font == NULL) {
        g_FontFailed = TRUE;
        return FALSE;
    }
    g_TagFont = font;
    XelionLog("[PetTag] Created ID3DXFont (Tahoma 12 bold)");
    return TRUE;
}

void PatchPetTag_OnLostDevice(void) {
    if (g_TagStateBlock != NULL) {
        g_TagStateBlock->lpVtbl->Release(g_TagStateBlock);
        g_TagStateBlock = NULL;
    }
    if (g_TagFont != NULL) {
        void** vtbl = *(void***)g_TagFont;
        ((PFN_FontNotify)vtbl[16])(g_TagFont);
    }
}

void PatchPetTag_OnResetDevice(void) {
    if (g_TagFont != NULL) {
        void** vtbl = *(void***)g_TagFont;
        ((PFN_FontNotify)vtbl[17])(g_TagFont);
    }
}

static BOOL ProjectPoint3D(float x, float y, float z, const D3DVIEWPORT9* vp, float* outX, float* outY) {
    const float* V = g_LastView3D;
    const float* P = g_LastProj3D;

    float vx = x * V[0] + y * V[4] + z * V[8]  + V[12];
    float vy = x * V[1] + y * V[5] + z * V[9]  + V[13];
    float vz = x * V[2] + y * V[6] + z * V[10] + V[14];
    float vw = x * V[3] + y * V[7] + z * V[11] + V[15];

    float cx = vx * P[0] + vy * P[4] + vz * P[8]  + vw * P[12];
    float cy = vx * P[1] + vy * P[5] + vz * P[9]  + vw * P[13];
    float cz = vx * P[2] + vy * P[6] + vz * P[10] + vw * P[14];
    float cw = vx * P[3] + vy * P[7] + vz * P[11] + vw * P[15];

    if (cw <= 0.001f) return FALSE;
    float invW = 1.0f / cw;
    float ndcX = cx * invW;
    float ndcY = cy * invW;
    float ndcZ = cz * invW;

    if (ndcZ < 0.0f || ndcZ > 1.0f) return FALSE;
    if (ndcX < -1.1f || ndcX > 1.1f || ndcY < -1.1f || ndcY > 1.1f) return FALSE;

    *outX = (float)vp->X + (ndcX + 1.0f) * 0.5f * (float)vp->Width;
    *outY = (float)vp->Y + (1.0f - ndcY) * 0.5f * (float)vp->Height;
    return TRUE;
}

void PatchPetTag_Render(void* d3dDevice) {
    if (!g_HasView3D || !g_HasProj3D || d3dDevice == NULL) return;

    int any = 0;
    for (int i = 0; i < MAX_PET_TAGS; ++i) {
        if (g_PetTags[i].handle != 0) {
            any = 1;
            break;
        }
    }
    if (!any) return;

    IDirect3DDevice9* dev = (IDirect3DDevice9*)d3dDevice;
    if (!EnsureTagFont(dev)) return;

    if (g_TagStateBlock == NULL) {
        if (FAILED(dev->lpVtbl->CreateStateBlock(dev, D3DSBT_ALL, &g_TagStateBlock))) {
            g_TagStateBlock = NULL;
        }
    }

    D3DVIEWPORT9 vp;
    BOOL hasViewport = FALSE;
    IDirect3DSurface9* rt = NULL;
    if (SUCCEEDED(dev->lpVtbl->GetRenderTarget(dev, 0, &rt)) && rt != NULL) {
        D3DSURFACE_DESC desc;
        if (SUCCEEDED(rt->lpVtbl->GetDesc(rt, &desc)) && desc.Width > 0 && desc.Height > 0) {
            vp.X = 0;
            vp.Y = 0;
            vp.Width = desc.Width;
            vp.Height = desc.Height;
            vp.MinZ = 0.0f;
            vp.MaxZ = 1.0f;
            hasViewport = TRUE;
        }
        rt->lpVtbl->Release(rt);
    }
    if (!hasViewport && FAILED(dev->lpVtbl->GetViewport(dev, &vp))) return;

    if (g_TagStateBlock != NULL) {
        g_TagStateBlock->lpVtbl->Capture(g_TagStateBlock);
    }
    dev->lpVtbl->SetViewport(dev, &vp);
    dev->lpVtbl->SetVertexShader(dev, NULL);
    dev->lpVtbl->SetPixelShader(dev, NULL);
    dev->lpVtbl->SetRenderState(dev, D3DRS_ZENABLE, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_SCISSORTESTENABLE, FALSE);

    void** fontVtbl = *(void***)g_TagFont;
    PFN_FontDrawTextA drawText = (PFN_FontDrawTextA)fontVtbl[14];
    PFN_GetObjectByHandle getObj = (PFN_GetObjectByHandle)(uintptr_t)FIESTA_ADDR_GET_OBJECT;

    for (int i = 0; i < MAX_PET_TAGS; ++i) {
        if (g_PetTags[i].handle == 0 || g_PetTags[i].owner[0] == '\0') continue;
        void* pet = getObj((void*)(uintptr_t)FIESTA_ADDR_OBJMGR, (uint32_t)g_PetTags[i].handle);
        if (pet == NULL) continue;

        // World position from Pet::vfunc_52 @ 0x42f670 (pet + 0x73C)
        const float* pos = (const float*)((const uint8_t*)pet + 0x73Cu);
        float sx = 0.0f, sy = 0.0f;
        if (!ProjectPoint3D(pos[0], pos[1], pos[2] + 38.0f, &vp, &sx, &sy)) continue;

        char label[40];
        snprintf(label, sizeof(label), "<de %s>", g_PetTags[i].owner);

        int cx = (int)sx;
        int cy = (int)sy - 14; // sit neatly above the native pet name

        RECT rcShadow = { cx - 99, cy + 1, cx + 101, cy + 21 };
        drawText(g_TagFont, NULL, label, -1, &rcShadow, DT_CENTER | DT_NOCLIP | DT_SINGLELINE, 0xFF000000u);

        RECT rcText = { cx - 100, cy, cx + 100, cy + 20 };
        drawText(g_TagFont, NULL, label, -1, &rcText, DT_CENTER | DT_NOCLIP | DT_SINGLELINE, 0xFFFFE040u);

        if (!g_LoggedFirstTag) {
            g_LoggedFirstTag = TRUE;
            XelionLog("[PetTag] First tag drawn: handle=0x%04X owner='%s' world=(%.1f,%.1f,%.1f) screen=(%.1f,%.1f)",
                      (unsigned)g_PetTags[i].handle, g_PetTags[i].owner,
                      pos[0], pos[1], pos[2], sx, sy);
        }
    }

    if (g_TagStateBlock != NULL) {
        g_TagStateBlock->lpVtbl->Apply(g_TagStateBlock);
    }
}
