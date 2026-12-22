// XelionCore — Floating Pet Owner Tag (<de NombreDueño>) (Win32 x86, pure C)
// Uses Fiesta.bin's native NiCamera (0x00B19EA8), GetHeadWorldPos (0x00635400),
// and WorldToScreen (0x008B6F70) — exact same pipeline as SpeechBubbleWin —
// to render a crisp guild-style yellow label above each Pet's nameplate.

#include "patch_common.h"
#include <d3d9.h>
#include <stdio.h>
#include <string.h>

#define FIESTA_ADDR_OBJMGR           0x00A8BA98u
#define FIESTA_ADDR_GET_OBJECT       0x006466B0u
#define FIESTA_ADDR_IS_NAME_VISIBLE  0x006172F0u
#define FIESTA_ADDR_GET_HEAD_POS     0x00635400u
#define FIESTA_ADDR_WORLD_TO_SCREEN  0x008B6F70u
#define FIESTA_ADDR_MAIN_CAMERA_PTR  0x00B19EA8u
#define FIESTA_ADDR_SCREEN_WIDTH     0x00A77A04u
#define FIESTA_ADDR_SCREEN_HEIGHT    0x00A77A08u
#define FIESTA_ADDR_NAMETAG_BOX_OPT  0x00B44F33u
#define FIESTA_ADDR_NI_RENDERER_PTR  0x00B57368u
#define FIESTA_ADDR_POST_WORLD_CALL  0x004C991Bu
#define FIESTA_ADDR_POST_WORLD_ORIG  0x008AB260u
#define MAX_PET_TAGS                 64

typedef struct {
    float    x, y, z, rhw;
    D3DCOLOR color;
} PetTagQuadVertex;
#define PET_TAG_QUAD_FVF (D3DFVF_XYZRHW | D3DFVF_DIFFUSE)

typedef void    (__thiscall *PFN_PostWorldEnd)(void* mgr);
typedef void*   (__thiscall *PFN_GetObjectByHandle)(void* objMgr, uint32_t handle);
typedef uint8_t (__cdecl    *PFN_IsNameVisible)(uint32_t handle);
typedef void    (__thiscall *PFN_GetHeadWorldPos)(void* obj, float* outVec3);
typedef uint8_t (__cdecl    *PFN_WorldToScreen)(
    void* niCamera,
    float screenW,
    float screenH,
    float worldX,
    float worldY,
    float worldZ,
    float* outScreenVec3);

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
typedef INT     (WINAPI *PFN_FontDrawTextA)(void* self, void* sprite, LPCSTR str, INT count, LPRECT rect, DWORD format, D3DCOLOR color);
typedef HRESULT (WINAPI *PFN_FontNotify)(void* self);

typedef struct {
    uint16_t handle;
    char     owner[24];
} PetOwnerTag;

static PetOwnerTag            g_PetTags[MAX_PET_TAGS];
static void*                  g_TagFontSmall   = NULL;
static void*                  g_TagFontLarge   = NULL;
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

// Kept as no-op for header compatibility with patch_ultralight.c.
void PatchPetTag_OnSetTransform(DWORD state, const float* mat) {
    (void)state;
    (void)mat;
}

static BOOL EnsureTagFonts(IDirect3DDevice9* dev) {
    if (g_TagFontSmall != NULL && g_TagFontLarge != NULL) return TRUE;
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
    if (g_TagFontSmall == NULL) {
        void* fSmall = NULL;
        HRESULT hr = createFont(
            dev, 14, 0, FW_NORMAL, 1, FALSE, DEFAULT_CHARSET,
            OUT_DEFAULT_PRECIS, ANTIALIASED_QUALITY, DEFAULT_PITCH | FF_DONTCARE,
            "Inter SemiBold", &fSmall);
        if (FAILED(hr) || fSmall == NULL) {
            g_FontFailed = TRUE;
            return FALSE;
        }
        g_TagFontSmall = fSmall;
    }
    if (g_TagFontLarge == NULL) {
        void* fLarge = NULL;
        HRESULT hr = createFont(
            dev, 16, 0, FW_NORMAL, 1, FALSE, DEFAULT_CHARSET,
            OUT_DEFAULT_PRECIS, ANTIALIASED_QUALITY, DEFAULT_PITCH | FF_DONTCARE,
            "Inter SemiBold", &fLarge);
        if (FAILED(hr) || fLarge == NULL) {
            g_TagFontLarge = g_TagFontSmall;
        } else {
            g_TagFontLarge = fLarge;
        }
    }
    XelionLog("[PetTag] Created ID3DXFonts (Inter SemiBold 14 & 16)");
    return TRUE;
}

void PatchPetTag_OnLostDevice(void) {
    if (g_TagStateBlock != NULL) {
        g_TagStateBlock->lpVtbl->Release(g_TagStateBlock);
        g_TagStateBlock = NULL;
    }
    if (g_TagFontSmall != NULL) {
        void** vtbl = *(void***)g_TagFontSmall;
        ((PFN_FontNotify)vtbl[16])(g_TagFontSmall);
    }
    if (g_TagFontLarge != NULL && g_TagFontLarge != g_TagFontSmall) {
        void** vtbl = *(void***)g_TagFontLarge;
        ((PFN_FontNotify)vtbl[16])(g_TagFontLarge);
    }
}

void PatchPetTag_OnResetDevice(void) {
    if (g_TagFontSmall != NULL) {
        void** vtbl = *(void***)g_TagFontSmall;
        ((PFN_FontNotify)vtbl[17])(g_TagFontSmall);
    }
    if (g_TagFontLarge != NULL && g_TagFontLarge != g_TagFontSmall) {
        void** vtbl = *(void***)g_TagFontLarge;
        ((PFN_FontNotify)vtbl[17])(g_TagFontLarge);
    }
}

void PatchPetTag_Render(void* d3dDevice) {
    if (d3dDevice == NULL) return;

    int any = 0;
    for (int i = 0; i < MAX_PET_TAGS; ++i) {
        if (g_PetTags[i].handle != 0) {
            any = 1;
            break;
        }
    }
    if (!any) return;

    void* cam = *(void* const*)(uintptr_t)FIESTA_ADDR_MAIN_CAMERA_PTR;
    if (cam == NULL) return;

    uint32_t sw = *(const uint32_t*)(uintptr_t)FIESTA_ADDR_SCREEN_WIDTH;
    uint32_t sh = *(const uint32_t*)(uintptr_t)FIESTA_ADDR_SCREEN_HEIGHT;
    if (sw == 0 || sh == 0) return;

    IDirect3DDevice9* dev = (IDirect3DDevice9*)d3dDevice;
    if (!EnsureTagFonts(dev)) return;

    if (g_TagStateBlock == NULL) {
        if (FAILED(dev->lpVtbl->CreateStateBlock(dev, D3DSBT_ALL, &g_TagStateBlock))) {
            g_TagStateBlock = NULL;
        }
    }

    D3DVIEWPORT9 vp;
    vp.X = 0;
    vp.Y = 0;
    vp.Width = sw;
    vp.Height = sh;
    vp.MinZ = 0.0f;
    vp.MaxZ = 1.0f;

    if (g_TagStateBlock != NULL) {
        g_TagStateBlock->lpVtbl->Capture(g_TagStateBlock);
    }
    dev->lpVtbl->SetViewport(dev, &vp);
    dev->lpVtbl->SetVertexShader(dev, NULL);
    dev->lpVtbl->SetPixelShader(dev, NULL);
    dev->lpVtbl->SetRenderState(dev, D3DRS_ZENABLE, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_ZWRITEENABLE, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_CULLMODE, D3DCULL_NONE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_LIGHTING, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_FOGENABLE, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_SCISSORTESTENABLE, FALSE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_ALPHABLENDENABLE, TRUE);
    dev->lpVtbl->SetRenderState(dev, D3DRS_SRCBLEND, D3DBLEND_SRCALPHA);
    dev->lpVtbl->SetRenderState(dev, D3DRS_DESTBLEND, D3DBLEND_INVSRCALPHA);

    uint8_t largeNoBoxMode = *(const uint8_t*)(uintptr_t)FIESTA_ADDR_NAMETAG_BOX_OPT;
    void* activeFont = (largeNoBoxMode != 0) ? g_TagFontLarge : g_TagFontSmall;
    void** fontVtbl = *(void***)activeFont;
    PFN_FontDrawTextA     drawText      = (PFN_FontDrawTextA)fontVtbl[14];
    PFN_GetObjectByHandle getObj        = (PFN_GetObjectByHandle)(uintptr_t)FIESTA_ADDR_GET_OBJECT;
    PFN_IsNameVisible     isNameVisible = (PFN_IsNameVisible)(uintptr_t)FIESTA_ADDR_IS_NAME_VISIBLE;
    PFN_GetHeadWorldPos   getHeadPos    = (PFN_GetHeadWorldPos)(uintptr_t)FIESTA_ADDR_GET_HEAD_POS;
    PFN_WorldToScreen     worldToScreen = (PFN_WorldToScreen)(uintptr_t)FIESTA_ADDR_WORLD_TO_SCREEN;

    for (int i = 0; i < MAX_PET_TAGS; ++i) {
        if (g_PetTags[i].handle == 0 || g_PetTags[i].owner[0] == '\0') continue;
        if (!isNameVisible((uint32_t)g_PetTags[i].handle)) continue;
        void* pet = getObj((void*)(uintptr_t)FIESTA_ADDR_OBJMGR, (uint32_t)g_PetTags[i].handle);
        if (pet == NULL) continue;

        float headPos[3] = { 0.0f, 0.0f, 0.0f };
        getHeadPos(pet, headPos);

        float screenPos[3] = { 0.0f, 0.0f, 0.0f };
        if (!worldToScreen(cam, (float)sw, (float)sh, headPos[0], headPos[1], headPos[2], screenPos)) {
            continue;
        }
        if (screenPos[0] < -100.0f || screenPos[0] > (float)sw + 100.0f ||
            screenPos[1] < -50.0f  || screenPos[1] > (float)sh + 50.0f) {
            continue;
        }

        char label[40];
        snprintf(label, sizeof(label), "de %s", g_PetTags[i].owner);

        int cx = (int)screenPos[0];
        int cy = (largeNoBoxMode == 0)
            ? ((int)screenPos[1] - 6)   // Opción apagada (caja): 4px más abajo
            : ((int)screenPos[1] - 16); // Opción encendida (sin caja): más arriba

        if (largeNoBoxMode == 0) {
            // Opción apagada: Inter 14 + caja oscura semitransparente
            RECT rcCalc = { 0, 0, 0, 0 };
            drawText(activeFont, NULL, label, -1, &rcCalc, DT_CALCRECT | DT_SINGLELINE, 0xFFFFFFFFu);
            int tw = rcCalc.right - rcCalc.left;
            int th = rcCalc.bottom - rcCalc.top;
            if (tw > 0 && th > 0) {
                float x0 = (float)(cx - tw / 2 - 5) - 0.5f;
                float x1 = (float)(cx + (tw + 1) / 2 + 5) - 0.5f;
                float y0 = (float)(cy - 1) - 0.5f;
                float y1 = (float)(cy + th + 1) - 0.5f;
                PetTagQuadVertex bg[4] = {
                    { x0, y0, 0.0f, 1.0f, 0x8C000000u },
                    { x1, y0, 0.0f, 1.0f, 0x8C000000u },
                    { x0, y1, 0.0f, 1.0f, 0x8C000000u },
                    { x1, y1, 0.0f, 1.0f, 0x8C000000u },
                };
                dev->lpVtbl->SetTexture(dev, 0, NULL);
                dev->lpVtbl->SetFVF(dev, PET_TAG_QUAD_FVF);
                dev->lpVtbl->DrawPrimitiveUP(dev, D3DPT_TRIANGLESTRIP, 2, bg, sizeof(PetTagQuadVertex));
            }
        }

        RECT rcText = { cx - 100, cy, cx + 100, cy + 22 };
        drawText(activeFont, NULL, label, -1, &rcText, DT_CENTER | DT_NOCLIP | DT_SINGLELINE, 0xFFFFE040u);

        if (!g_LoggedFirstTag) {
            g_LoggedFirstTag = TRUE;
            XelionLog("[PetTag] First native-projected tag drawn: handle=0x%04X owner='%s' head=(%.1f,%.1f,%.1f) screen=(%.1f,%.1f)",
                      (unsigned)g_PetTags[i].handle, g_PetTags[i].owner,
                      headPos[0], headPos[1], headPos[2], screenPos[0], screenPos[1]);
        }
    }

    if (g_TagStateBlock != NULL) {
        g_TagStateBlock->lpVtbl->Apply(g_TagStateBlock);
    }
}

static void __fastcall Hook_PostWorldRender(void* self, void* edx) {
    (void)edx;
    ((PFN_PostWorldEnd)(uintptr_t)FIESTA_ADDR_POST_WORLD_ORIG)(self);

    void* niRenderer = *(void* const*)(uintptr_t)FIESTA_ADDR_NI_RENDERER_PTR;
    if (niRenderer != NULL && *((const uint8_t*)niRenderer + 0x4F8) == 0) {
        IDirect3DDevice9* dev = *(IDirect3DDevice9* const*)((const uint8_t*)niRenderer + 0x84);
        if (dev != NULL) {
            PatchPetTag_Render((void*)dev);
            PatchUltralight_RenderPreUI((void*)dev);
        }
    }
}

void PatchPetTag_Install(void) {
    if (*(const uint8_t*)(uintptr_t)FIESTA_ADDR_POST_WORLD_CALL != 0xE8) {
        XelionLog("[PetTag] Unexpected opcode at 0x%08X, skipping pre-UI render hook",
                  (unsigned)FIESTA_ADDR_POST_WORLD_CALL);
        return;
    }
    if (XelionPatchCall32(FIESTA_ADDR_POST_WORLD_CALL, (void*)Hook_PostWorldRender)) {
        XelionLog("[PetTag] Hooked pre-UI world render pass @ 0x%08X",
                  (unsigned)FIESTA_ADDR_POST_WORLD_CALL);
    } else {
        XelionLog("[PetTag] Failed to hook 0x%08X", (unsigned)FIESTA_ADDR_POST_WORLD_CALL);
    }
}
