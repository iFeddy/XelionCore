# Plan de Implementación 1:1 del Sistema Vanity / Disfraces Permanentes (`Equip 30..44`)

**Objetivo:** Portar el comportamiento oficial del sistema de **Vanity / Estilo Activo (`Equip 31..44`)** y el slot de **Talismán (`Equip 30`, Omamori)** de `10.7.2` hacia **`AstraClient` (`dinput8.dll` + `resmenu/game/ChrInv.nif`)** y **`XelionCore` (`ZoneService`)**, con **100% de fidelidad** respecto al binario oficial.

---

## 1. Ground Truth extraído de `fiesta-10.7.2/Fiesta.exe` y `ChrInv.nif`

`fiesta-10.7.2/Fiesta.exe` (`ImageBase = 0x00400000`, sin empaquetar) y `resmenu/game/ChrInv.nif` implementan los slots `30..44` dentro de la **misma ventana `InventoryWin`** y en la **misma caja `Box 8`** (`StorageType = 8`), sin crear una ventana separada:

### A. Nodos UI nuevos en `10.7.2/resmenu/game/ChrInv.nif`
- **`CSTabDis` / `CSTabOff` / `CSTabOn`** (referenciados en `0x006346D1`, `0x00634743`): botón de pestaña para alternar entre los casilleros de Costume clásico (`EquipSlot013..026`) y los de Vanity (`EquipSlotOvr013..026`).
- **`EquipSlotOvr013` .. `EquipSlotOvr026`** (bucle en `0x006337E3..0x00633883`, `14` casilleros): capa overlay de los 14 slots Vanity sobre los 14 slots de costume clásicos.
- **`IconLayover`** (referenciado en `0x0063389A`, guardado en `[edi + 0x710]`): badge/marca visual del slot overlay.

### B. Tabla exacta de los 15 slots nuevos (`Equip 30..44`) verificada en `.rdata` de `10.7.2/Fiesta.exe`

| Nodo NIF en `ChrInv.nif` | `Equip` en `10.7.2` | Dirección `.rdata` / ASM | Slot clásico espejo en `AstraClient` (`Fiesta.bin.c:47025-47041`) | Tipo de ítem |
| :--- | :-: | :--- | :-: | :--- |
| `EquipSlot012` | **`30`** (`0x1E`) | `0x00B3D8E0` (`15, 14, 21, 30`) | *(era `0` / vacío en Astra `v17[12]`)* | Talismán (`Omamori`, 15 ítems) |
| `EquipSlotOvr013` | **`37`** (`0x25`) | `0x00B3D900` (`37, 36, 35, 41`) | `EquipSlot013` → **`22`** (`0x16`) | Zapatos costume (`Cos_*S*`) |
| `EquipSlotOvr014` | **`36`** (`0x24`) | `0x00B3D900` | `EquipSlot014` → **`20`** (`0x14`) | Pantalones costume (`Cos_*P*`) |
| `EquipSlotOvr015` | **`35`** (`0x23`) | `0x00B3D900` | `EquipSlot015` → **`8`** (`0x08`) | Cuerpo costume (`COS_Nightmare01_P`, etc.) |
| `EquipSlotOvr016` | **`41`** (`0x29`) | `0x00B3D900` | `EquipSlot016` → **`17`** (`0x11`) | Efecto costume (`Cos_Eff_*`) |
| `EquipSlotOvr017` | **`33`** (`0x21`) | `0x00B3D8F0` (`33, 38, 32, 31`) | `EquipSlot017` → **`24`** (`0x18`) | Máscara/Barba (`Mask_*`) |
| `EquipSlotOvr018` | **`38`** (`0x26`) | `0x00B3D8F0` | `EquipSlot018` → **`25`** (`0x19`) | Minimon 1 (`Mini*`) |
| `EquipSlotOvr019` | **`32`** (`0x20`) | `0x00B3D8F0` | `EquipSlot019` → **`26`** (`0x1A`) | Gafas (`Glas_*`) |
| `EquipSlotOvr020` | **`31`** (`0x1F`) | `0x00B3D8F0` | `EquipSlot020` → **`27`** (`0x1B`) | Sombrero (`Hat_*`) |
| `EquipSlotOvr021` | **`42`** (`0x2A`) | `0x00B3D910` (`42, 43, 34, 44`) | `EquipSlot021` → **`11`** (`0x0B`) | Skin Arco (`CosW_*Bow*`) |
| `EquipSlotOvr022` | **`43`** (`0x2B`) | `0x00B3D910` | `EquipSlot022` → **`13`** (`0x0D`) | Skin Arma (`CosW_*`) |
| `EquipSlotOvr023` | **`34`** (`0x22`) | `0x00B3D910` | `EquipSlot023` → **`9`** (`0x09`) | Mochila/Alas (`Back_*`) |
| `EquipSlotOvr024` | **`44`** (`0x2C`) | `0x00B3D910` | `EquipSlot024` → **`29`** (`0x1D`) | Skin Escudo (`CosW_*Shield*`) |
| `EquipSlotOvr025` | **`39`** (`0x27`) | `0x006337B3` (`mov [ebp-0x40], 0x27`) | `EquipSlot025` → **`18`** (`0x12`) | Cola/Guitarra (`Tail_*`) |
| `EquipSlotOvr026` | **`40`** (`0x28`) | `0x006337C5` (`mov [ebp-0x3C], 0x28`) | `EquipSlot026` → **`28`** (`0x1C`) | Minimon 2 (reservado) |

### C. Correspondencia exacta en `AstraClient` (`re/client/Fiesta.bin.c`)
- Construcción de `InventoryWin` (`Game\ChrInv.nif`): líneas `46811..47061`.
- Constructor de widget de slot: `sub_519680(x, y, equipSlotID, parentWin)` (idéntico a `0x62c6c0` en `10.7.2`), seguido de `sub_5b4880(slot, 0, 1)`, box `*(slot + 0x1c4) = 8`, `*(slot + 0x110) = dat_a81bb4`, `*(slot + 0x130) = 1`.
- Los slots `0..29` se almacenan en `a0[equipSlot + 0x117]` (por eso en `AstraClient` NO se debe escribir fuera de `0..29` sobre `a0[]`; los widgets `30..44` vivirán en un array estático dentro de `patch_vanity.c`).

---

## 2. Plan de Implementación por Fases

### Fase 1 — Relevamiento restante en `re/client/Fiesta.bin.c` (solo lectura)
Antes de escribir `patch_vanity.c`, localizar las 4 direcciones restantes en `AstraClient`:
1. Función de validación al hacer doble clic / drag & drop en `InventoryWin` (donde rechaza `ItemInfo.Equip >= 30` sin emitir `0x300F`).
2. Función del handler S2C de `PROTO_NC_ITEM_EQUIPCHANGE_CMD` (`0x3002`) y lectura inicial de equipo en login (`0x1038`).
3. Función central de renderizado de malla 3D (`ChangeEquipMesh(actor, classicSlot, itemID)`).
4. Handler `OnCommand` de `InventoryWin` (para conmutar visibilidad entre los 14 slots clásicos `013..026` y los 14 overlay `Ovr013..026` al hacer clic en `CSTab`).

### Fase 2 — Soporte en servidor (`XelionCore`, `pkg/server/zone/`)
1. Ampliar `bagMaxSlots(8)` de `32` a `45` (`handler.go:2879`).
2. Permitir `Equip 30..44` en `handleItemEquip` (`0x300F`) y `handleItemUnequip` (`0x3012`), guardando en `tItem` con `nStorageType = 8, nStorage = 30..44`.
3. En `syncPlayerEquipsAndStats`: aplicar stats del slot `30` (Omamori) y mantener `31..44` puramente visuales (o según `ItemInfo.shn`).
4. Enviar slots `30..44` al cliente local mediante `PROTO_NC_ITEM_EQUIPCHANGE_CMD` (`0x3002`, cuyo `slot` ya es `uint8`) al equipar/desequipar y tras `0x1803` (`handleClientReady`), más broadcast de apariencia Vanity a jugadores en AOI sin alterar el `sizeof` fijo de `0x1C07`.

### Fase 3 — Parche cliente (`tools/client-patch/patch_vanity.c` + `ChrInv.nif`)
1. Copiar `10.7.2/resmenu/game/ChrInv.nif` a `AstraClient/resmenu/game/ChrInv.nif` (conserva 100% de los nodos clásicos + agrega `CSTab*`, `EquipSlotOvr013..026` e `IconLayover`).
2. En `patch_vanity.c` (compilado dentro de `dinput8.dll` con `zig cc`):
   - **Side-table en RAM**: `g_MyVanitySlots[15]` (widgets UI `30..44`), `g_MyVanityItems[15]` (`ItemID` + `attr`), y mapa `actorHandle -> uint16[15]` para otros jugadores.
   - **Hook en constructor de `InventoryWin`**: crea el widget de slot `30` en `EquipSlot012`, los 14 widgets `31..44` en `EquipSlotOvr013..026` (usando `sub_519680`), el badge `IconLayover` y el botón `CSTabOff`/`CSTabOn` (igual que `patch_beautyshop.c`).
   - **Hook de Equip/Use**: habilita `Equip 30..44` para que disparen `0x300F` (`PROTO_NC_ITEM_EQUIP_REQ`) y `0x3012` (`PROTO_NC_ITEM_UNEQUIP_REQ`) con el slot real `30..44`.
   - **Hook de `0x3002` (EquipChange)**: si `slot >= 30 && slot <= 44`, actualiza la side-table + el widget en `g_MyVanitySlots[slot - 30]` y dispara el refresh de malla 3D en el slot clásico espejo.
   - **Hook de Render 3D (`ChangeEquipMesh`)**: si el actor tiene un `ItemID` Vanity en el slot espejo del `classicSlot`, sustituye `itemID` por el del Vanity antes de invocar al renderer nativo.

### Fase 4 — Assets y Verificación E2E
1. Sincronizar los `.nif`/`.dds` faltantes de `reschar` / `resitem` (y `resmenu/itemshopicons` si aplica) desde `10.7.2` hacia `AstraClient`.
2. Compilar `dinput8.dll` y probar in-game con `[CM]Tronic`:
   - Equipar `COS_Nightmare05_2` (`Equip = 8`) + `COS_Nightmare01_P` (`Equip = 35`) simultáneamente.
   - Verificar prioridad visual del slot `35` sobre el `8`, restauración visual al desequipar `35`, persistencia al reloguear, visibilidad para un segundo jugador y equipo de talismán `Equip = 30`.
