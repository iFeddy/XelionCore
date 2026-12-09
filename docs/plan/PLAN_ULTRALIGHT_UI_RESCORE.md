# Plan Modular — Interfaz In-Game con Ultralight (Latest `win-x64`) + Vue 3 + Tailwind + Vite (`bin/Client/rescore/`)

**Rama:** `feat/ultralight-1-3-0`  
**Objetivo:** Integrar un overlay web moderno (Vue 3 + Tailwind CSS + Vite con HMR in-game) dentro de `Fiesta.bin` (Win32 x86 / DirectX 9 / Gamebryo 2.0.2) mediante un **Helper Out-of-Process x64** comunicado con nuestro proxy `tools/client-patch/dinput8.dll`, desplegando todos los binarios, recursos y UI compilada en **`bin/Client/rescore/`**.

---

## 1. Arquitectura y Garantías Técnicas Obligatorias

```text
[ Fiesta.bin (Win32 x86 / DirectX 9 — NiDX9Renderer) ]
   └── bin/Client/dinput8.dll (zig cc -target x86-windows-gnu)
         ├── Init Thread (fuera de DllMain loader lock):
         │     • Espera d3d9.dll y ventana del juego.
         │     • Crea dummy IDirect3DDevice9 en ventana oculta, lee vtable[42] (EndScene)
         │       y vtable[16] (Reset), destruye dummy e instala XelionInstallDetour.
         │     • Subclasea WndProc (SetWindowLongA GWL_WNDPROC).
         │     • Lanza bin/Client/rescore/xelion-ui-host.exe vinculado a Win32 Job Object
         │       (JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE).
         ├── Hook EndScene (hilo principal):
         │     1. Verifica GetRenderTarget(0) == GetBackBuffer(0, 0) (ignora RTs auxiliares).
         │     2. Drena la cola thread-safe de comandos IPC (CRITICAL_SECTION) → único punto
         │        donde se invoca SendPacket (0x006d35d0) o se toca memoria de Fiesta.bin.
         │     3. Si frameSeq cambió en Shared Memory, copia solo dirtyRect a IDirect3DTexture9
         │        (D3DUSAGE_DYNAMIC, D3DFMT_A8R8G8B8, D3DPOOL_DEFAULT).
         │     4. stateBlock->Capture() → configura alpha blending / FVF / shaders NULL →
         │        dibuja fullscreen quad → stateBlock->Apply().
         │     5. Llama al EndScene original de Gamebryo.
         ├── Hook Reset:
         │     • Libera stateBlock e IDirect3DTexture9 ANTES del Reset original.
         │     • Si cambió width/height del backbuffer, envía IPC_CMD_RESIZE(w, h, ++gen).
         ├── Hook WndProc + DInput8:
         │     • Mouse: hit-test por canal Alpha(x, y) en el slot activo del Shared Memory.
         │       alpha == 0 → pasa a Fiesta.bin; alpha > 0 → consume y envía por Pipe al Host.
         │     • Teclado: si uiHasKeyboardFocus == true (reportado por Vue en focusin/focusout),
         │       intercepta WM_KEYDOWN/UP/CHAR y limpia buffer de teclado en DInput8.
         └── Pipe Reader Thread:
               • Lee comandos del Host y los encola bajo CRITICAL_SECTION (NUNCA llama 0x006d35d0).

[ bin/Client/rescore/xelion-ui-host.exe (Win64 x64 — C puro + Ultralight CAPI) ]
   └── Ultralight SDK Latest win-x64 (Ultralight/CAPI.h + AppCore/CAPI.h)
         ├── 1 sola ULView transparente a pantalla completa (CPU renderer BGRA 32-bit).
         ├── DEV: lee bin/Client/rescore/xelion_ui.ini → url=http://localhost:5173 (Vite HMR).
         ├── PROD: carga file:///ui/index.html desde bin/Client/rescore/ui/.
         ├── Double-buffered Shared Memory: Local\XelionUI_FB_<pid>_<gen> (sin tearing).
         └── JS Bridge (JavaScriptCore CAPI): window.xelion.send(ns, payload) <-> window.__xelionEmit.
```

---

## 2. Organización de Carpetas

```text
XelionCore/
├── tools/
│   ├── client-patch/                     # Proxy DLL Win32 x86 (ya existente)
│   │   ├── dinput8.c                     # Registra PatchUltralight_Install()
│   │   ├── patch_common.h / .c
│   │   ├── patch_ultralight.c            # Hooks DX9 + WndProc + DInput8 + IPC + Cola MainThread
│   │   ├── patch_ultralight_ipc.h        # Structs binarios compartidos x86 <-> x64 (#pragma pack(1))
│   │   ├── ui_bridges/                   # Adaptadores opcionales por feature (si leen memoria local)
│   │   │   └── bridge_packets.c          # Puente genérico JS <-> SendPacket (0x006d35d0)
│   │   └── build.ps1                     # Compila DLL x86 + Host x64 + copia UI dist -> bin/Client/rescore/
│   │
│   ├── ultralight-host/                  # Helper Win64 (xelion-ui-host.exe) — 100% genérico
│   │   ├── main.c                        # C puro (Ultralight/CAPI.h + AppCore/CAPI.h)
│   │   ├── download_sdk.ps1              # Descarga/extrae Ultralight latest win-x64 en sdk/
│   │   ├── build.ps1                     # zig cc -target x86_64-windows-gnu contra sdk/lib/*.lib
│   │   └── sdk/                          # (en .gitignore) include/, lib/, bin/, resources/
│   │
│   └── client-ui/                        # App SPA única: Vite + Vue 3 + Tailwind + Pinia
│       ├── package.json
│       ├── vite.config.ts                # base: './', build.outDir: 'dist'
│       ├── index.html                    # body bg-transparent overflow-hidden
│       ├── public/assets/                # Íconos/arte estático (.webp/.png)
│       └── src/
│           ├── main.ts
│           ├── App.vue                   # Capas: HUD -> Windows -> Modals -> Toasts (+ DevDock)
│           ├── core/
│           │   ├── bridge/
│           │   │   ├── xelion.ts         # Bridge tipado (Ultralight real / mock en Chrome)
│           │   │   └── focus.ts          # focusin/focusout global -> uiHasKeyboardFocus
│           │   ├── windows/
│           │   │   ├── windowStore.ts    # open/close/toggle, z-index, pila ESC
│           │   │   ├── windowRegistry.ts # Mapeo lazy id -> componente Vue
│           │   │   └── GameWindow.vue    # Marco reutilizable: drag, cerrar, z-index
│           │   └── dev/
│           │       └── DevDock.vue       # Solo en DEV browser: botones para abrir pantallas mock
│           ├── shared/
│           │   ├── components/           # GameButton, ItemSlot, CurrencyBar, Tooltip
│           │   ├── composables/          # useXelionEvent, useDraggable
│           │   └── styles/               # tailwind.css, theme.css
│           └── features/                 # 1 carpeta autocontenida por pantalla/sistema
│               ├── shop/                 # ShopWindow.vue, shopStore.ts, shop.types.ts, shop.mock.ts
│               ├── pet/                  # PetWindow.vue, petStore.ts, pet.types.ts, pet.mock.ts
│               └── attendance/           # AttendanceWindow.vue, attendanceStore.ts, attendance.mock.ts
│
└── bin/
    └── Client/
        ├── Fiesta.bin
        ├── dinput8.dll                   # Proxy x86
        └── rescore/                      # Todo el runtime Ultralight + UI aislado aquí
            ├── xelion-ui-host.exe        # Helper x64
            ├── xelion_ui.ini             # Solo en dev: url=http://localhost:5173
            ├── Ultralight.dll
            ├── UltralightCore.dll
            ├── WebCore.dll
            ├── AppCore.dll
            ├── resources/                # icudt*.dat, cacert.pem
            └── ui/                       # Build estático de tools/client-ui/dist/
```

**Actualizar `.gitignore`:**
```gitignore
tools/ultralight-host/sdk/
tools/ultralight-host/*.exe
tools/client-ui/node_modules/
tools/client-ui/dist/
bin/Client/rescore/
```

---

## 3. Fases de Implementación (`U1` a `U6`)

### Fase U1 — Descarga del SDK Ultralight Latest (`win-x64`) y Contrato IPC Compartido
1. Crear `tools/ultralight-host/download_sdk.ps1` para descargar y descomprimir el último SDK `win-x64` de Ultralight (`https://ultralig.ht` / release 1.4.0+) en `tools/ultralight-host/sdk/` y verificar que existan `include/Ultralight/CAPI.h`, `lib/*.lib`, `bin/*.dll` y `resources/`.
2. Actualizar `.gitignore` con las rutas de SDK, `node_modules`, `dist` y `bin/Client/rescore/`.
3. Crear `tools/client-patch/patch_ultralight_ipc.h` (`#pragma pack(push, 1)`):
   * `XelionFBHeader`: `uint32_t magic`, `uint32_t version`, `uint32_t generation`, `uint32_t width`, `uint32_t height`, `uint32_t stride`, `volatile uint32_t activeSlot` (`0` o `1`), `volatile uint32_t frameSeq`, `int32_t dirtyX/Y/W/H`, `uint32_t slotOffset[2]`.
   * Nombre del Shared Memory por generación: `Local\XelionUI_FB_<pid>_<gen>`.
   * Nombre del Named Pipe: `\\.\pipe\XelionUI_IPC_<pid>`.
   * Structs de mensajes IPC: `IPC_CMD_RESIZE`, `IPC_EVT_RESIZED`, `IPC_INPUT_MOUSE`, `IPC_INPUT_WHEEL`, `IPC_INPUT_KEY`, `IPC_INPUT_CHAR`, `IPC_UI_FOCUS` (`uiHasKeyboardFocus`), `IPC_JS_TO_GAME` (JSON/binary payload), `IPC_GAME_TO_JS` (JSON/binary payload), `IPC_CMD_SHUTDOWN`.

### Fase U2 — Helper x64 (`tools/ultralight-host/`) en C Puro
1. Crear `tools/ultralight-host/main.c` usando exclusivamente `<Ultralight/CAPI.h>` y `<AppCore/CAPI.h>`:
   * Argumentos CLI: `--pid <gamePid> --width <w> --height <h> --rescore <path>` (lee `xelion_ui.ini` dentro de `rescore/` si existe; si no, carga `file:///ui/index.html`).
   * Inicializa `ULConfig` (`resource_path_prefix`), `ULRenderer`, `ULView` con `is_transparent = true`.
   * Registra en JavaScriptCore (`ulViewLockJSContext`): `window.xelion.send(event, jsonPayload)` y `window.xelion.setKeyboardFocus(bool)` → escriben en el Named Pipe.
   * Bucle principal: procesa mensajes del Pipe (`Mouse`, `Wheel`, `Key`, `Char`, `Resize`, `GameToJS`), llama `ulUpdate` + `ulRender`, copia `ulBitmapLockPixels` al slot inactivo del Shared Memory, actualiza `dirtyRect`, hace flip atómico de `activeSlot` e incrementa `frameSeq`.
   * Ante `IPC_CMD_RESIZE(w, h, nextGen)`: llama `ulViewResize`, crea `Local\XelionUI_FB_<pid>_<nextGen>`, mapea, responde `IPC_EVT_RESIZED` y libera el mapping anterior.
2. Crear `tools/ultralight-host/build.ps1`: compila `xelion-ui-host.exe` con `zig cc -target x86_64-windows-gnu` enlazando las `.lib` CAPI de `sdk/lib/` y despliega `xelion-ui-host.exe`, `sdk/bin/*.dll` y `sdk/resources/` a `bin/Client/rescore/`.

### Fase U3 — Hook DX9 + `WndProc` + `DInput8` + Cola Main-Thread (`tools/client-patch/patch_ultralight.c`)
1. Crear `tools/client-patch/patch_ultralight.c` y registrar `PatchUltralight_Install()` en `dinput8.c` y `patch_common.h`.
2. **Init Thread:** espera `d3d9.dll` y HWND de Fiesta; obtiene `EndScene` (`vtable[42]`) y `Reset` (`vtable[16]`) con dummy device temporal; instala detours con `XelionInstallDetour`; lanza `rescore\xelion-ui-host.exe` en un Job Object.
3. **Render DX9 seguro para `NiDX9Renderer`:**
   * Verifica `GetRenderTarget(0) == GetBackBuffer(0, 0)`.
   * Crea perezosamente `IDirect3DStateBlock9` (`D3DSBT_ALL`) e `IDirect3DTexture9` dinámica (`D3DFMT_A8R8G8B8`, `D3DPOOL_DEFAULT`).
   * En `EndScene`: drena cola IPC → actualiza textura desde `activeSlot` si cambió `frameSeq` → `Capture()` → `SetVertexShader(NULL)` / `SetPixelShader(NULL)` / alpha blending (`SRCALPHA`/`INVSRCALPHA`, premultiplied si corresponde al bitmap de Ultralight) → `DrawPrimitiveUP` quad fullscreen → `Apply()` → llama `EndScene` original.
   * En `Reset`: libera `stateBlock` y textura *antes* del `Reset` original; tras `Reset` exitoso, si cambió la resolución, envía `IPC_CMD_RESIZE`.
4. **Input seguro:**
   * `WndProc`: hit-test `Alpha(x, y) > 0` en el slot activo para mouse/rueda; si `uiHasKeyboardFocus == true`, consume `WM_KEYDOWN/UP/CHAR` y los manda por Pipe.
   * En `dinput8.c`: opcionalmente interceptar `IDirectInputDevice8::GetDeviceState` para limpiar el estado de teclado cuando `uiHasKeyboardFocus == true`.
5. **Cola Main-Thread:** `CRITICAL_SECTION` + ring buffer para drenar `IPC_JS_TO_GAME` al inicio de `EndScene` antes de llamar `0x006d35d0` (`SendPacket`).

### Fase U4 — Proyecto Frontend (`tools/client-ui/` — Vite + Vue 3 + Tailwind + Pinia)
1. Inicializar `tools/client-ui/` con Vite + Vue 3 + TypeScript + Pinia + Tailwind CSS.
2. Implementar `src/core/`:
   * `bridge/xelion.ts`: API tipada `xelion.send(event, data)`, `xelion.on(event, cb)`, detección automática de entorno (Ultralight real vs mock en navegador).
   * `bridge/focus.ts`: listener global `focusin` / `focusout` sobre `INPUT`, `TEXTAREA`, `[contenteditable]` que sincroniza `uiHasKeyboardFocus`.
   * `windows/windowStore.ts`, `windowRegistry.ts` (carga *lazy*) y `GameWindow.vue` (drag, z-index, botón cerrar, pila `ESC`).
   * `dev/DevDock.vue`: barra flotante visible solo en `DEV` (o con `F9`) para abrir cualquier pantalla con datos mock.
3. Crear una pantalla demo inicial (`src/features/demo/` o `src/features/shop/` skeleton) con un `<input>` de búsqueda y un botón que envía un evento de ida y vuelta al juego para validar: transparencia, hit-test alpha, foco de teclado sin mover al personaje, drag y Vite HMR in-game.

### Fase U5 — Integración `build.ps1 -Deploy` y Pruebas In-Game en `Fiesta.bin`
1. Actualizar `tools/client-patch/build.ps1` para que `-Deploy` copie `dinput8.dll` a `bin/Client/` y sincronice `xelion-ui-host.exe`, DLLs/resources de Ultralight y `tools/client-ui/dist/` en `bin/Client/rescore/`.
2. **Checklist de verificación en vivo con `Fiesta.bin`:**
   * Arranque limpio sin corromper modelos 3D, sombras ni UI nativa de Gamebryo (`StateBlock` OK).
   * Clicks en zona transparente mueven al personaje; clicks sobre `<GameWindow>` no pasan al juego.
   * Escribir en `<input>` dentro de Vue no abre inventario (`I`), no salta (`Espacio`) ni dispara skills.
   * Cambio de resolución y Alt+Tab (`Reset()`) sin crash ni pérdida de textura.
   * Vite HMR funcionando en vivo dentro de `Fiesta.bin` con `bin/Client/rescore/xelion_ui.ini`.
   * Cierre de `Fiesta.bin` cierra automáticamente `xelion-ui-host.exe` (Job Object).

### Fase U6 — Puente con Servidor Go (`XelionCore`) y Primeras Pantallas Reales
1. Definir `bridge_packets.c` para enviar/recibir paquetes entre Vue y `XelionCore` desde el hilo principal (`0x006d35d0`).
2. Implementar las primeras features reales en `src/features/` (`shop`, `pet`, `attendance`) reutilizando `<GameWindow>` y `src/shared/components/`.
