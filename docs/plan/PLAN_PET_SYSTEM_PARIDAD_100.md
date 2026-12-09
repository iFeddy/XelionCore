# Plan Exhaustivo de Implementación — Sistema de Mascotas (`NC_PET` / `PetSystem` / `Pup*.shn`) al 100% de Paridad Oficial

**Rama:** `feat/pet-system`  
**Alcance:** Paridad binaria, de protocolo, base de datos, tablas `.shn`, motor de IA en Lua y experiencia in-game 1:1 con `Zone.exe`, `WorldManager.exe`, `Character.exe` (`.pdb`), `World00_Character` (`.bak`), `data/LuaScript/PetSystem/` y el cliente objetivo `re/client/Fiesta.bin`.

---

## 1. Diagnóstico de Paridad Actual y Brechas Críticas Detectadas

La auditoría cruzada entre los PDBs oficiales (`docs/Servicios/Zone.md`, `WorldManager.md`, `Character.md`), los 8 archivos `Pup*.shn`, los 8 scripts `data/LuaScript/PetSystem/*.lua`, el cliente desensamblado (`re/client/Fiesta.bin.c`, `Fiesta.bin.asm`, `Fiesta.bin.h`) y el código Go actual de `XelionCore` arrojó **10 brechas críticas** que impiden hoy que el sistema funcione in-game:

| # | Componente | Estado Actual en `XelionCore` | Verdad Oficial (PDB + `Fiesta.bin` + `data/`) | Severidad |
| :-: | :--- | :--- | :--- | :-: |
| 1 | **Dirección C2S/S2C de `0xD405` y `0xD406`** | `handler.go:513` trata `PROTO_NC_PET_ASK_NEW_NAME_REQ` (`0xD405`) como **C2S** y crea la mascota ahí. | En `Zone.md` y `Fiesta.bin.c:28932` (`sub_4bb170`), **`0xD405` es S2C** (servidor ordena abrir `PetNameEditWin`) y **`0xD406` (`PROTO_NC_PET_ASK_NEW_NAME_ACK`) es C2S** (`0x0049d3b2`, `0x004bb214`). | Crítica |
| 2 | **Catálogo SHN incorrecto (`PetCatalog`)** | `pkg/server/zone/phase15_catalogs.go:643` carga `GTI*.shn` (`GTIServer`, `GTIView`, `GTIGetRate`) dentro de `PetCatalog`. | El sistema `NC_PET` usa exclusivamente las **7 tablas servidor `Pup*.shn`** (`PupMain`, `PupServer`, `PupMind`, `PupCase`, `PupCaseDesc`, `PupFactorCondition`, `PupPriority`) + `View/PupView.shn` (ya listadas en `shn_catalog.go:170-176`). | Crítica |
| 3 | **Visibilidad y Spawn en Mapa (`BRIEFINFO`)** | `PROTO_NC_BRIEFINFO_REGENPET_CMD` (`0x1C1C`, 63B) y `PROTO_NC_BRIEFINFO_PET_CMD` (`0x1C1D`, `1+N*63`B) están declaradas en `pkg/protocol`, pero **nunca se emiten** en `pkg/server/zone/`. | `Fiesta.bin.c:27273-27279` (`sub_6491e0` / `sub_6492f0`) requiere `0x1C1C` al invocar y `0x1C1D` en lote al entrar a mapa/AOI, más `PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD` al desinvocar. | Crítica |
| 4 | **Invocación desde Ítem (`ItemClass 36`)** | `handleItemUse` (`handler.go:3535`) no despacha ítems `ItemClass == 36` (`P_Slime` `63804`, `P_Honeying` `63805`, `P_Kebing` `63806`), ni usa `ItemAttributeClass` (26B), ni emite `PROTO_NC_PET_USE_ITEM_FAIL_ACK` (`0xD411`). | Al usar un ítem `ItemClass 36`: alterna summon/unsummon; si `PetRegistNumber == 0` crea registro en `tPetNew`, escribe `PetRegistNumber` en `tItem` y envía `S2C 0xD405 (nFirstSummon=1)`; si `> 0` carga de `tPetNew` e invoca directo. | Crítica |
| 5 | **Clave primaria errónea en `GetPetInfo` y campo faltante en `SetPetTendency`** | `MySQLCharacterRepository.GetPetInfo(ownerNo)` pasa `ownerNo` a `usp_Pet_getInfo`; `SetPetTendency(petNo, tendency)` pasa `stress = 0` fijo. | `usp_Pet_getInfo.sql` filtra `WHERE nPetNo = @nPetNo` (un personaje puede tener múltiples mascotas, cada ítem guarda su `nPetNo`); `PROTO_NC_PET_SET_TENDENCY_DB_REQ` persiste `(nPetMind, nPetStress)` ambos. | Crítica |
| 6 | **Punto de entrada Lua erróneo** | `TickActivePet` (`minihouse_pet_wt.go:1202`) invoca `eng.CallFunction("Pet_AI", handle, 1000)` en el motor Lua del mapa (que nunca carga `PetBase.lua`). | `data/LuaScript/PetSystem/PetBase.lua` define **`PetBase(nHandle, sMapIndex)`** y requiere `common`, `PetSystem/SubFunc`, `PetSystem/PetCommon`, `PetSystem/PetBaseActionData`, `PetSystem/PetBaseSubFunc`, `PetSystem/PetBaseSettingFunc`, `PetSystem/PetBaseIdleActionFunc`, `PetSystem/PetBaseRoutineFunc`. | Crítica |
| 7 | **Firmas incompatibles en `cPet_*`** | `cPet_Unsummon` busca por `petHandle`, `cPet_ChangeMind` sobreescribe `Mind` con `1..5` fijos, `cPet_GetActionRecord` devuelve campos `GTI*` inválidos. | `PetBaseRoutineFunc.lua:380` llama `cPet_Unsummon(nMasterHandle)`; `PetBaseIdleActionFunc.lua:356` llama `cPet_ChangeMind(petHandle, "follow"|"revolution"|"dance"|"attack"|"talk")` usando `PupFactorCondition.shn`; `cPet_GetActionRecord` devuelve `(PupAITypeString, SM_Inx, HairEffect, SoundFile)` desde `PupCaseDesc.shn`. | Crítica |
| 8 | **21 C-APIs genéricas de Lua sin soporte `ZonePet`** | `ZoneWorldBridge` (`mob_ai.go`) solo resuelve `ZoneMob` y `ZonePlayer` en `GetMaster`, `IsObjectDead`, `ObjectEffect`, `ObjectLocate`, `NearObjectList`, `Follow`, `RunTo`, `ActByEventCode`, etc. | `PetSystem` usa 29 C-APIs y trata a la mascota como objeto de mapa con `ObjectType.Pet == 12`, coordenadas propias `(X, Y, Dir)`, velocidad `PupSpeed` y handle único. | Alta |
| 9 | **Sin movimiento, animaciones ni `cPet_IsMasterCalling`** | `ActivePetState` no tiene coordenadas `(X, Y, Dir)` ni interpolación de movimiento ni broadcasts `NC_ACT_*`; `PetIsMasterCalling` no está conectado a interacción del dueño. | La mascota camina/corre por el mapa emitiendo `PROTO_NC_ACT_SOMEONEMOVERUN_CMD` / `SOMEONEMOVEWALK_CMD` / `SOMEONESTOP_CMD`, ejecuta `cActByEventCode` (`101000`/`301000`/`501000`/`800000`), efectos, sonidos y burbujas de chat (`Pup_*`). | Alta |
| 10 | **Sin `LINK_RESUMMON` entre mapas ni borrado en DB** | `PROTO_NC_CHARSAVE_2WLDMAN_PET_LINK_RESUMMON_CMD` (`0x4033`) y `PROTO_NC_PET_LINK_RESUMMON_CMD` (`0xD412`) no están cableados en el flujo de warp/portal; `DeletePet` nunca se invoca. | Al cruzar un portal/link (`PMM_LINK`), la mascota se guarda para re-invocación automática en el mapa destino (`bDoResummon=1`, `xResummonCode`, `nSummonSlot`, `nId`, `nRegNum`). | Media-Alta |

---

## 2. Fuente de la Verdad Oficial (Especificación Técnica 100% Verificada)

### 2.1 Catálogo Completo de OpCodes y Layouts Binarios (21 Paquetes)

Todos los tamaños, tipos y offsets provienen 1:1 de `docs/Servicios/Zone.md`, `WorldManager.md` y `Character.md`, verificados contra `re/client/Fiesta.bin.c` y `Fiesta.bin.asm`:

| OpCode | Hex | Dept / Cmd | Nombre Oficial (`PROTO_NC_*`) | Dirección | `sizeof` | Campos Exactos (Offset : Tipo `Nombre`) | Verificación `Fiesta.bin` |
| :-: | :-: | :-: | :--- | :-: | :-: | :--- | :--- |
| `7196` | `0x1C1C` | `7 / 28` | `PROTO_NC_BRIEFINFO_REGENPET_CMD` | S2C | `63B` | `0x00: uint16 nHandle`, `0x02: uint32 nID`, `0x06: SHINE_COORD_TYPE XYDir` (`int32 X`, `int32 Y`, `uint8 Dir` = 9B), `0x0F: char[16] sPetName`, `0x1F: char[32] sAnimationIndex` | `Fiesta.bin.c:27273` (`sub_6491e0`) |
| `7197` | `0x1C1D` | `7 / 29` | `PROTO_NC_BRIEFINFO_PET_CMD` | S2C | `1 + N*63B` | `0x00: uint8 nPetCnt`, `0x01: PROTO_NC_BRIEFINFO_REGENPET_CMD[nPetCnt] Pets` | `Fiesta.bin.c:27276` (`sub_6492f0`) |
| `4145` | `0x1031` | `4 / 49` | `PROTO_NC_CHAR_PET_CMD` | S2S | `0B` | Señalización sin payload (WorldManager/Character) | N/A (S2S) |
| `16435` | `0x4033` | `16 / 51` | `PROTO_NC_CHARSAVE_2WLDMAN_PET_LINK_RESUMMON_CMD` | S2S | `23B` | `0x00: uint32 nCharNo`, `0x04: uint8 bDoResummon`, `0x05: uint64 xResummonCode`, `0x0D: uint16 nSummonSlot`, `0x0F: uint32 nId`, `0x13: uint32 nRegNum` | N/A (S2S) |
| `54273` | `0xD401` | `53 / 1` | `PROTO_NC_PET_SET_TENDENCY_DB_REQ` | S2S | `8B` | `0x00: uint16 nMasterHandle`, `0x02: uint32 nPetRegNum`, `0x06: uint8 nPetMind`, `0x07: uint8 nPetStress` | N/A (S2S) |
| `54275` | `0xD403` | `53 / 3` | `PROTO_NC_PET_SET_NAME_DB_REQ` | S2S | `22B` | `0x00: uint16 nMasterHandle`, `0x02: uint32 nPetRegNum`, `0x06: char[16] sPetName` | N/A (S2S) |
| `54276` | `0xD404` | `53 / 4` | `PROTO_NC_PET_SET_NAME_DB_ACK` | S2S | `8B` | `0x00: uint16 nError`, `0x02: uint16 nMasterHandle`, `0x04: uint32 nPetRegNum` | N/A (S2S) |
| `54277` | `0xD405` | `53 / 5` | `PROTO_NC_PET_ASK_NEW_NAME_REQ` | **S2C** | `7B` | `0x00: uint16 nPetHandle`, `0x02: uint32 nPetID`, `0x06: uint8 nFirstSummon` | `Fiesta.bin.c:28932` (`sub_4bb170`) |
| `54278` | `0xD406` | `53 / 6` | `PROTO_NC_PET_ASK_NEW_NAME_ACK` | **C2S** | `4B` | `0x00: uint16 nError`, `0x02: uint16 nPetHandle` | `Fiesta.bin.asm:245242` (`0x49d3b2`), `288692` (`0x4bb214`) |
| `54279` | `0xD407` | `53 / 7` | `PROTO_NC_PET_SET_NAME_REQ` | **C2S** | `18B` | `0x00: uint16 nPetHandle`, `0x02: char[16] sPetName` | `Fiesta.bin.asm:278523` (`0x4b3f6f`) |
| `54280` | `0xD408` | `53 / 8` | `PROTO_NC_PET_SET_NAME_ACK` | **S2C** | `6B` | `0x00: uint16 nError`, `0x02: uint32 nPetID` | `Fiesta.bin.c:28935` (`sub_4b3e10`) |
| `54281` | `0xD409` | `53 / 9` | `PROTO_NC_PET_SET_NAME_CANCEL_REQ` | **C2S** | `2B` | `0x00: uint16 nPetHandle` | `Fiesta.bin.asm:245260` (`0x49d3d4`) |
| `54282` | `0xD40A` | `53 / 10` | `PROTO_NC_PET_SET_NAME_CANCEL_ACK` | **S2C** | `6B` | `0x00: uint16 nError`, `0x02: uint32 nPetID` | `Fiesta.bin.c:28938` (`sub_4b3ea0`) |
| `54283` | `0xD40B` | `53 / 11` | `PROTO_NC_PET_LOAD_INFO_DB_REQ` | S2S | `6B` | `0x00: uint16 nMasterHandle`, `0x02: uint32 nPetRegNum` | N/A (S2S) |
| `54284` | `0xD40C` | `53 / 12` | `PROTO_NC_PET_LOAD_INFO_DB_ACK` | S2S | `26B` | `0x00: uint16 nError`, `0x02: uint16 nMasterHandle`, `0x04: uint32 nPetRegNum`, `0x08: char[16] sPetName`, `0x18: uint8 nPetMind`, `0x19: uint8 nPetStress` | N/A (S2S) |
| `54285` | `0xD40D` | `53 / 13` | `PROTO_NC_PET_CREATE_DB_REQ` | S2S | `24B` | `0x00: uint16 nMasterHandle`, `0x02: uint32 nMasterRegNo`, `0x06: char[16] sPetName`, `0x16: uint8 nPetMind`, `0x17: uint8 nPetStress` | N/A (S2S) |
| `54286` | `0xD40E` | `53 / 14` | `PROTO_NC_PET_CREATE_DB_ACK` | S2S | `8B` | `0x00: uint16 nError`, `0x02: uint16 nMasterHandle`, `0x04: uint32 nPetRegNum` | N/A (S2S) |
| `54287` | `0xD40F` | `53 / 15` | `PROTO_NC_PET_REMOVE_DB_REQ` | S2S | `6B` | `0x00: uint16 nMasterHandle`, `0x02: uint32 nPetRegNum` | N/A (S2S) |
| `54288` | `0xD410` | `53 / 16` | `PROTO_NC_PET_REMOVE_DB_ACK` | S2S | `8B` | `0x00: uint16 nError`, `0x02: uint16 nMasterHandle`, `0x04: uint32 nPetRegNum` | N/A (S2S) |
| `54289` | `0xD411` | `53 / 17` | `PROTO_NC_PET_USE_ITEM_FAIL_ACK` | **S2C** | `2B` | `0x00: uint16 nError` | `Fiesta.bin.c:28941` (`sub_49d350`) |
| `54290` | `0xD412` | `53 / 18` | `PROTO_NC_PET_LINK_RESUMMON_CMD` | S2S | `23B` | `0x00: uint32 nCharNo`, `0x04: uint8 bDoResummon`, `0x05: uint64 xResummonCode`, `0x0D: uint16 nSummonSlot`, `0x0F: uint32 nId`, `0x13: uint32 nRegNum` | N/A (S2S) |
| `54291` | `0xD413` | `53 / 19` | `PROTO_NC_PET_SET_NAME_CMD` | **S2C** | `18B` | `0x00: uint16 nPetHandle`, `0x02: char[16] sPetName` | `Fiesta.bin.c:28944` (`sub_4a6250`) |

> **Nota crítica de `Fiesta.bin`:** En `sub_6491e0` (`0x1C1C`) y `sub_6492f0` (`0x1C1D`), el cliente verifica `nID != 0xFFFFFFFF` (`CMP dword ptr [ESI+0x2], -1`) y busca el `PupID` (`1=P_Slime`, `2=P_Honeying`, `3=P_Kebing`) en `PupMain.shn` / `PupView.shn`. El campo `nID` de `PROTO_NC_BRIEFINFO_REGENPET_CMD` y `nPetID` de `PROTO_NC_PET_ASK_NEW_NAME_REQ`/`SET_NAME_ACK`/`SET_NAME_CANCEL_ACK` corresponde al **`PupID`** (`uint32`), mientras que `nPetRegNum` (`nPetNo`) es el ID único en `tPetNew`.

---

### 2.2 Esquema de los 8 Archivos SHN (`Pup*.shn`) e Ítems `ItemClass 36`

1. **`data/PupMain.shn`** (3 filas — índice `152` en `shn_catalog.go`, checksum `#43` `SHN_PupMain`):
   * Columnas: `PupID` (`uint32`), `PupIDX` (`char[32]`), `ItemIDX` (`char[32]`), `PupSpeed` (`uint16`).
   * Filas oficiales:
     * `PupID=1`, `PupIDX="P_Slime"`, `ItemIDX="P_Slime"`, `PupSpeed=130` (ItemInfo `ID=63804`, `Type=1`, `Class=36`, `MaxLot=1`)
     * `PupID=2`, `PupIDX="P_Honeying"`, `ItemIDX="P_Honeying"`, `PupSpeed=130` (ItemInfo `ID=63805`, `Type=1`, `Class=36`, `MaxLot=1`)
     * `PupID=3`, `PupIDX="P_Kebing"`, `ItemIDX="P_Kebing"`, `PupSpeed=130` (ItemInfo `ID=63806`, `Type=1`, `Class=36`, `MaxLot=1`)
2. **`data/PupServer.shn`** (3 filas — índice `155`):
   * Columnas: `PupIDX` (`char[32]`), `MinMind` (`uint8`), `MaxMind` (`uint8`), `MinStress` (`uint8`), `MaxStress` (`uint8`).
   * Define los valores iniciales aleatorios al crear una mascota en `tPetNew`:
     * `P_Slime`: Mind `67..100`, Stress `4..7`
     * `P_Honeying`: Mind `34..66`, Stress `4..7`
     * `P_Kebing`: Mind `1..33`, Stress `4..7`
3. **`data/PupMind.shn`** (4 filas — índice `153`):
   * Columnas: `PupMindType` (`uint32`), `MinMind` (`uint8`), `MaxMind` (`uint8`).
   * Mapea `Mind` (`1..100`) → `PupMindType`: `0` (`1..25`), `1` (`26..50`), `2` (`51..75`), `3` (`76..100`).
4. **`data/PupCase.shn`** (40 filas — índice `149`):
   * Columnas: `PupCaseType` (`uint32`), `PupMindType` (`uint32`), `StressNum` (`uint8`).
   * Mapea `(PupMindType 0..3, StressNum 1..10)` → `PupCaseType` (`0..39`). El valor `40` en `PupCaseDesc.shn` actúa como wildcard (`ANY_CASE`).
5. **`data/PupPriority.shn`** (5 filas — índice `154`):
   * Columnas: `PupPriorityType` (`uint32`), `PriorityNum` (`uint8`).
   * Mapeo de prioridades contra `PetBaseRoutineFunc.lua`:
     * `0` → `"link"` (`PriorityNum=1`, `PupAIType=9`)
     * `1` → `"die"` (`PriorityNum=2`, `PupAIType=9`)
     * `2` → `"call"` (`PriorityNum=3`, `PupAIType=9`)
     * `3` → `"follow"` (`PriorityNum=4`, `PupAIType=9`)
     * `4` → `"idle"` (`PriorityNum=5`, `PupAIType=0..8`)
6. **`data/PupCaseDesc.shn`** (153 filas — índice `150`):
   * Columnas: `PupPriorityType` (`uint32`), `PupCaseType` (`uint32`), `PupIDX` (`char[32]`), `PupAIType` (`uint32`), `SM_Inx` (`char[32]`), `ActionEffectID` (`uint32`), `SoundFile` (`char[32]`).
   * Mapeo oficial de `PupAIType` (`0..9`) a strings requeridos por `PetBaseRoutineFunc.lua` y `PetBaseIdleActionFunc.lua`:
     * `0` → `"none"`, `1` → `"follow"`, `2` → `"revolution"`, `3` → `"dance"`, `4` → `"attack"`, `5` → `"roaming"`, `6` → `"rotation"`, `7` → `"talk"`, `8` → `"die"`, `9` → `"script"`.
7. **`data/PupFactorCondition.shn`** (64 filas — índice `151`):
   * Columnas: `PupMindType` (`uint32`), `PupFactorConditionType` (`uint32`), `PupFactorType` (`uint32` — `0=Mind`, `1=Stress`), `IsMinus` (`uint8`), `Value` (`uint32`, escala milésimas / `1000 = 1.0`).
8. **`data/View/PupView.shn`** (3 filas — referencia visual del cliente):
   * `PupIDX`, `Name` (`"Tamed Slime"`, `"Tamed Honeying"`, `"Tamed Kebing"`), `FileName`, `Texture`, `PupSize` (`800`).

**Layout binario de atributo de ítem `ItemClass == 36` (`26 bytes` en `item_attr.go:380`):**
```text
[0..1]   uint16  PetID             (PupID: 1=P_Slime, 2=P_Honeying, 3=P_Kebing)
[2..5]   uint32  PetRegistNumber   (nPetNo en tabla tPetNew; 0 = nunca invocado)
[6..7]   uint16  Hungry            (hambre / reservado)
[8]      uint8   DuringPetSummon   (1 = actualmente invocada, 0 = guardada)
[9..24]  char[16] PetName          (nombre personalizado Name4)
[25]     uint8   Padding           (0x00)
```

---

### 2.3 Base de Datos (`World00_Character`)

* **Tabla oficial `tPetNew`:**
  * `nPetNo INT IDENTITY PRIMARY KEY`
  * `nOwnerNo INT NOT NULL` (FK a `tCharacter.nCharNo`)
  * `sPetName NVARCHAR(16) NOT NULL`
  * `nPetMind TINYINT NOT NULL` (`1..100`)
  * `nPetStress TINYINT NOT NULL` (`1..10`)
* **Stored Procedures oficiales:**
  * `usp_Pet_getInfo(@nPetNo INT, @nRet INT OUTPUT)` → `SELECT nOwnerNo, sPetName, nPetMind, nPetStress FROM tPetNew WHERE nPetNo = @nPetNo`
  * `usp_Pet_setCreate(@nOwerNo INT, @sPetName NVARCHAR(16), @nPetMind TINYINT, @nPetStress TINYINT, @nRet INT OUTPUT)` → `INSERT INTO tPetNew ...; SELECT @@IDENTITY`
  * `usp_Pet_setName(@nPetNo INT, @sPetName NVARCHAR(16), @nRet INT OUTPUT)` → `UPDATE tPetNew SET sPetName = @sPetName WHERE nPetNo = @nPetNo`
  * `usp_Pet_setTendency(@nPetNo INT, @nPetMind TINYINT, @nPetStress TINYINT, @nRet INT OUTPUT)` → `UPDATE tPetNew SET nPetMind = @nPetMind, nPetStress = @nPetStress WHERE nPetNo = @nPetNo`
  * `usp_Pet_setDelete(@nOwnerNo INT, @nPetNo INT, @nRet INT OUTPUT)` → `DELETE FROM tPetNew WHERE nPetNo = @nPetNo AND nOwnerNo = @nOwnerNo`

---

### 2.4 Motor Lua `data/LuaScript/PetSystem/` y Matriz de las 29 C-APIs

**8 Scripts Oficiales:** `PetBase.lua`, `PetCommon.lua`, `SubFunc.lua`, `PetBaseActionData.lua`, `PetBaseSubFunc.lua`, `PetBaseSettingFunc.lua`, `PetBaseIdleActionFunc.lua`, `PetBaseRoutineFunc.lua`.

**Matriz de las 29 C-APIs requeridas (exactamente como las invocan los scripts oficiales):**

| # | Función Lua | Firma Exacta Usada por `PetSystem` | Retorno Esperado | Brecha Actual en `XelionCore` |
| :-: | :--- | :--- | :--- | :--- |
| 1 | `cExecCheck` | `cExecCheck("FuncName")` | none | OK |
| 2 | `cAssertLog` | `cAssertLog("msg")` | none | OK |
| 3 | `cCurrentSecond` | `cCurrentSecond()` | `number` (segundos float/int) | Verificar que soporte sub-segundos (`+ 0.2`) |
| 4 | `cRandomInt` | `cRandomInt(min, max)` | `int` inclusivo `[min, max]` | Verificar inclusividad `[min, max]` |
| 5 | `cAIScriptSet` | `cAIScriptSet(nHandle)` (1 arg = detach) | none | Soportar detach de `ZonePet` |
| 6 | `cGetMaster` | `cGetMaster(petHandle)` | `masterHandle` o `nil` | **Falta soporte `ZonePet`** |
| 7 | `cGetRegistNumber` | `cGetRegistNumber(handle)` | `charNo` (player) o `petRegNum` (pet) o `nil` | **Falta soporte `ZonePet`** |
| 8 | `cObjectLocate` | `cObjectLocate(handle)` | `x, y` o `nil` | **Falta soporte `ZonePet`** |
| 9 | `cDistanceSquar` | `cDistanceSquar(h1, h2)` **y** `cDistanceSquar(x1, y1, x2, y2)` | `dx*dx + dy*dy` o `nil` | **Falta soporte `ZonePet` y verificar sobrecarga 4 args** |
| 10 | `cIsObjectDead` | `cIsObjectDead(handle)` | `1` (muerto) / `0` (vivo) / `nil` | **Falta soporte `ZonePet`** |
| 11 | `cGetObjectMode` | `cGetObjectMode(masterHandle)` | `"normal"`, `"fight"`, `"corpse"`, `"riding"`, `"house"`, `"booth"`, `"linking"`, `"logoutwait"` | **Verificar que devuelva exactamente esos 8 strings** |
| 12 | `cNearObjectList` | `cNearObjectList(handle, dist, objType)` | varargs de handles (`ObjectType.Pet == 12`) | **Falta listar `ZonePet` cercanos** |
| 13 | `cGetDirect` | `cGetDirect(petHandle)` | ángulo en grados `0..359` | **Falta soporte `ZonePet`** |
| 14 | `cSetObjectDirect` | `cSetObjectDirect(petHandle, dir)` **y** `cSetObjectDirect(petHandle, x, y)` | none | **Falta soporte `ZonePet` y sobrecarga `(h, x, y)`** |
| 15 | `cGetAroundCoord` | `cGetAroundCoord(targetHandle, dir, gap)` | `x, y` | **Falta soporte `ZonePet` como target** |
| 16 | `cGetCoord_Circle` | `cGetCoord_Circle(cx, cy, radius)` | `x, y` | Verificar firma y distribución circular |
| 17 | `cRunTo` | `cRunTo(petHandle, x, y, speedRateMil)` | none | **Falta soporte movimiento `ZonePet`** |
| 18 | `cFollow` | `cFollow(petHandle, targetHandle, gap, stopDist)` | none | **Falta soporte seguimiento `ZonePet`** |
| 19 | `cActByEventCode` | `cActByEventCode(petHandle, eventCode)` (`101000`, `301000`, `501000`, `800000`) | non-nil si éxito | **Falta emitir animación/acción de `ZonePet`** |
| 20 | `cObjectEffect` | `cObjectEffect(petHandle, effectFile)` | none | **Falta soporte `ZonePet`** |
| 21 | `cObjectSound` | `cObjectSound(petHandle, soundFile)` | none | **Falta soporte `ZonePet`** |
| 22 | `cSimpleChatScriptMsg` | `cSimpleChatScriptMsg(petHandle, smInx)` | none | **Falta broadcast chat burbuja desde `ZonePet`** |
| 23 | `cPet_GetActionRecord` | `cPet_GetActionRecord(petHandle, "die"|"call"|"follow"|"idle")` | 4 strings: `aiType`, `smInx`, `hairEffect`, `soundFile` | **Reescribir contra `PupMind` + `PupCase` + `PupCaseDesc`** |
| 24 | `cPet_ChangeMind` | `cPet_ChangeMind(petHandle, "follow"|"revolution"|"dance"|"attack"|"talk")` | none | **Reescribir contra `PupFactorCondition.shn`** |
| 25 | `cPet_GetRunSpeed` | `cPet_GetRunSpeed(petHandle)` | `int` (`PupMain.PupSpeed`) | **Leer desde `PupMain.shn`** |
| 26 | `cPet_GetWalkSpeed` | `cPet_GetWalkSpeed(petHandle)` | `int` (walk speed derivado de `PupSpeed`) | **Leer desde `PupMain.shn`** |
| 27 | `cPet_IsMasterCalling` | `cPet_IsMasterCalling(petHandle)` | `bool` (`true`/`false`) | **Conectar con comando/llamado del dueño** |
| 28 | `cPet_SaveTendency` | `cPet_SaveTendency(petHandle)` | `1` (éxito) o `nil` (error) | **Persistir `(Mind, Stress)` reales en `tPetNew`** |
| 29 | `cPet_Unsummon` | `cPet_Unsummon(masterHandle)` | non-nil (éxito) o `nil` (error) | **Corregir parámetro: recibe `nMasterHandle`, NO `petHandle`** |

---

## 3. Plan de Ejecución Modular por Fases (`P1` a `P7`)

Cada fase cierra con `go build ./...` y `go test -p 1 -count=1 ./...` en verde y su propio commit atómico en `feat/pet-system`.

---

### Fase P1 — Catálogo Oficial `PupCatalog` (`Pup*.shn`) y Corrección de Persistencia (`tPetNew`)

**Objetivo:** Cargar las 7 tablas `.shn` oficiales de servidor de `Pup*` con resolución O(1) y corregir el repositorio `CharacterRepository` (MySQL y Memory) para soportar múltiples mascotas por personaje y persistencia exacta de `(Mind, Stress)`.

**Archivos a crear/modificar:**
* **Crear** `pkg/server/zone/pup_catalog.go`:
  * Definir structs: `PupMainDef`, `PupServerDef`, `PupMindDef`, `PupCaseDef`, `PupCaseDescDef`, `PupFactorConditionDef`, `PupPriorityDef`, `PupCatalog`.
  * Indexar:
    * `MainByID map[uint32]*PupMainDef` (`PupID`)
    * `MainByIDX map[string]*PupMainDef` (`PupIDX`, lowercase)
    * `MainByItemIDX map[string]*PupMainDef` (`ItemIDX`, lowercase — enlace directo con `ItemInfo.InxName`)
    * `ServerByIDX map[string]*PupServerDef` (`MinMind/MaxMind`, `MinStress/MaxStress`)
    * `MindRanges []PupMindDef` + helper `ResolveMindType(mind uint8) uint32`
    * `CaseByMindStress map[uint64]uint32` (`(mindType<<8)|stress`) + helper `ResolveCaseType(mind, stress uint8) uint32`
    * `CaseDescByKey map[uint64][]*PupCaseDescDef` (`(priorityType<<16)|caseType`) + helper `SelectActionRecord(pupIDX string, priorityType uint32, mind, stress uint8) (aiType string, smInx string, effect string, sound string, ok bool)` con selección ponderada/aleatoria priorizando filas específicas de `pupIDX` y wildcard `"-"`.
    * `FactorConds map[uint64][]*PupFactorConditionDef` (`(mindType<<16)|condType`) + helper `ApplyFactorCondition(mind, stress uint8, condType uint32) (newMind, newStress uint8)`.
    * Tablas de mapeo exactas `PupPriorityStringToID` (`"link":0`, `"die":1`, `"call":2`, `"follow":3`, `"idle":4`) y `PupAITypeIDToString` (`0:"none"`, `1:"follow"`, `2:"revolution"`, `3:"dance"`, `4:"attack"`, `5:"roaming"`, `6:"rotation"`, `7:"talk"`, `8:"die"`, `9:"script"`).
* **Modificar** `pkg/server/zone/data_store.go` y `pkg/server/zone/phase15_catalogs.go`:
  * Agregar `PupCatalog *PupCatalog` a `DataStore` y cargarlo en `BuildPupCatalog(ds, dataDir)` usando las 7 tablas `Pup*.shn` ya registradas en `shn_catalog.go:170-176`.
  * Mantener `PetCatalog` (`GTI*`) intacto para no romper tests existentes de GTI hasta deprecar su mal uso en `minihouse_pet_wt.go`.
* **Modificar** `pkg/database/character.go`, `pkg/database/mysql_character_social.go`, `pkg/database/mysql_character_phase15.go`, `pkg/database/memory_character_phase15.go`:
  * Corregir firma e implementación de `GetPetInfo(petNo int) (*PetData, error)` para buscar por `nPetNo` (exacto a `usp_Pet_getInfo.sql`), manteniendo compatibilidad si hace falta `GetPetInfoByOwner(ownerNo int)` para consultas auxiliares.
  * Corregir `SetPetTendency(petNo int, mind, stress byte) error` para enviar **ambos** parámetros a `CALL usp_Pet_setTendency(?, ?, ?, @out_nRet)`.
  * Asegurar `DeletePet(ownerNo, petNo int) error` en la interfaz `CharacterRepository` (tanto `MySQLCharacterRepository` como `MemoryCharacterRepository`).
  * Verificar/agregar migración SQL MySQL de `tPetNew`, `usp_Pet_getInfo`, `usp_Pet_setCreate`, `usp_Pet_setName`, `usp_Pet_setTendency`, `usp_Pet_setDelete`.

**Criterio de cierre P1:**
* Test unitario que carga los 7 `Pup*.shn` reales de `data/` y verifica las 3 mascotas (`P_Slime`, `P_Honeying`, `P_Kebing`), los 40 casos de `PupCase`, las 153 descripciones de `PupCaseDesc` y las 64 condiciones de `PupFactorCondition`.
* Test unitario de `MemoryCharacterRepository` con múltiples pets por `ownerNo`, `CreatePet` → `GetPetInfo(petNo)` → `SetPetName` → `SetPetTendency(petNo, mind, stress)` → `DeletePet`.

---

### Fase P2 — Entidad Espacial `ZonePet`, Handles y Visibilidad `BRIEFINFO` (`0x1C1C` / `0x1C1D`)

**Objetivo:** Promover la mascota a una entidad espacial real dentro de `ZoneMap` con handle único, ciclo de vida sincronizado con AOI y serialización exacta byte-a-byte de `PROTO_NC_BRIEFINFO_REGENPET_CMD` (`63B`) y `PROTO_NC_BRIEFINFO_PET_CMD` (`1 + N*63B`).

**Archivos a crear/modificar:**
* **Crear** `pkg/server/zone/pet.go`:
  * Definir struct `ZonePet`:
    * Identidad: `Handle uint16` (asignado desde el pool de handles del mapa para no colisionar con jugadores/mobs/NPCs/movers), `MasterHandle uint16`, `MasterCharID int`, `PetRegNum uint32` (`nPetNo`), `PupID uint32` (`1..3`), `PupIDX string`, `Name string` (máx 16B).
    * Referencia de inventario: `ItemSlot uint16`, `ItemKey int64` (para actualizar `DuringPetSummon` y `PetName` en `tItem`).
    * Estado espacial: `X int32`, `Y int32`, `Dir uint8` (0..180 en escala Fiesta `deg/2`), `TargetX int32`, `TargetY int32`, `IsMoving bool`, `MoveSpeed uint16`, `AnimationIndex string` (32B, ej. `"Idle"` o `""`).
    * Estado de tendencia y IA: `Mind uint8` (`1..100`), `Stress uint8` (`1..10`), `MindFrac int32`, `StressFrac int32` (acumuladores en milésimas para `PupFactorCondition.Value`), `PendingNewName bool`, `FirstSummon bool`, `MasterCalling bool`, `FollowTargetHandle uint16`, `FollowGap int32`, `FollowStop int32`, `AIActive bool`, `SummonedAt time.Time`, `LastSaveAt time.Time`.
  * Implementar `WriteRegenPet(pw *protocol.PacketWriter, pet *ZonePet)` con layout **exacto de 63 bytes**:
    * `0x00`: `WriteUint16(pet.Handle)` (2B)
    * `0x02`: `WriteUint32(pet.PupID)` (4B)
    * `0x06`: `WriteInt32(pet.X)`, `WriteInt32(pet.Y)`, `WriteByte(pet.Dir)` (`SHINE_COORD_TYPE`, 9B)
    * `0x0F`: `writeFixedStr(pw, pet.Name, 16)` (16B)
    * `0x1F`: `writeFixedStr(pw, pet.AnimationIndex, 32)` (32B)
    * Total verificado: `2 + 4 + 9 + 16 + 32 = 63 bytes`.
  * Implementar métodos en `ZoneMap`:
    * `RegisterPet(pet *ZonePet)` / `UnregisterPet(petHandle uint16)` (mapa `pets map[uint16]*ZonePet` protegido por `m.mu`).
    * `GetPetByHandle(handle uint16) *ZonePet` y `GetPetByMaster(masterHandle uint16) *ZonePet`.
    * `BroadcastPetSpawn(pet *ZonePet)` → envía `PROTO_NC_BRIEFINFO_REGENPET_CMD` (`0x1C1C`, 63B) a todo el AOI (incluyendo al dueño).
    * `SendPets(target *ZonePlayer)` / `SendPetList(target *ZonePlayer, pets []*ZonePet)` → envía lotes `PROTO_NC_BRIEFINFO_PET_CMD` (`0x1C1D`, `1B count + N*63B`, respetando límite seguro de paquete, p. ej. máx 16 pets por lote).
    * `BroadcastPetDespawn(petHandle uint16)` → envía `PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD` (`0x1C0E`) al AOI.
* **Modificar** `pkg/server/zone/map.go`, `pkg/server/zone/character.go` y ciclo de visibilidad/desconexión:
  * Inicializar `pets: make(map[uint16]*ZonePet)` en `NewZoneMap`.
  * Llamar a `SendPets(player)` al completar login en mapa (`MAP_LOGIN_COMPLETE` / `SendInitialBriefInfo`, junto a `SendPlayers`/`SendNPCs`/`SendMobs`) y en actualizaciones dinámicas de AOI cuando una pet entra o sale del rango de visión.
  * Asegurar limpieza automática de la pet en `RemovePlayer` / desconexión / kick: persistir tendencia `(Mind, Stress)` en `tPetNew`, limpiar `DuringPetSummon=0` en el ítem (excepto durante `LINK_RESUMMON`), `UnregisterPet`, `BroadcastPetDespawn`.

**Criterio de cierre P2:**
* Test binario que valida `len(payload) == 63` para `0x1C1C` y `len(payload) == 1 + N*63` para `0x1C1D`, con offsets exactos `0x00`, `0x02`, `0x06`, `0x0F`, `0x1F` coincidentes con `docs/Servicios/Zone.md` y `Fiesta.bin.asm:sub_6491e0`/`sub_6492f0`.
* Test de visibilidad: jugador A invoca pet → recibe `0x1C1C`; jugador B entra al mapa → recibe `0x1C1D` con la pet de A; jugador A se desconecta → B recibe `BRIEFINFODELETE`.

---

### Fase P3 — Invocación desde Ítem (`ItemClass 36`) y Protocolo `NC_PET` 1:1 con `Fiesta.bin`

**Objetivo:** Conectar el uso de ítems `ItemClass == 36` (`P_Slime` `63804`, `P_Honeying` `63805`, `P_Kebing` `63806`) con creación/carga en `tPetNew`, invocación/desinvocación, flujo completo de nombrado (`0xD405`→`0xD406`→`0xD407`/`0xD409`→`0xD408`/`0xD40A`/`0xD413`) y respuestas de error (`0xD411`).

**Archivos a modificar:**
* **`pkg/server/zone/handler.go` (`handleItemUse`, línea 3535) y `pkg/server/zone/pet.go`:**
  * Detectar `itemDef.Class == 36` (antes de entrar a efectos de pociones HP/SP):
    1. **Validaciones previas** (si falla → emitir `PROTO_NC_PET_USE_ITEM_FAIL_ACK` `0xD411` con el `nError` oficial):
       * Jugador muerto (`State == 3`), en trade, en booth, en minihouse, montado (`Riding`) si aplica, en mapa que prohíbe pets, o `PupMain.ByItemIDX[itemDef.InxName]` inexistente.
       * El ítem no debe consumirse (`Lot` permanece `1`).
    2. **Deserializar atributo 26B (`ItemAttributeClass`):**
       * Leer `PetID`, `PetRegistNumber`, `Hungry`, `DuringPetSummon`, `PetName`.
    3. **Caso A — Desinvocar (`player.ActivePet != nil`):**
       * Si el ítem usado es el mismo que la pet activa (`DuringPetSummon == true` o mismo `ItemKey`):
         * Ejecutar `UnsummonPlayerPet(player, false)` (guardar `(Mind, Stress)` en `tPetNew`, actualizar `DuringPetSummon = false` en `ItemAttributeClass` + `tItem`, enviar actualización de slot al cliente, `BroadcastPetDespawn`, log `GameLog` tipo G, detener Lua `PetBase`).
       * Si el jugador intenta invocar **otra** pet mientras ya tiene una activa:
         * Desinvocar la anterior limpiamente o rechazar con `PROTO_NC_PET_USE_ITEM_FAIL_ACK` (verificar rama exacta en `Zone.exe` / `Fiesta.bin`).
    4. **Caso B — Primera Invocación (`PetRegistNumber == 0`):**
       * Calcular `initMind` aleatorio en `[PupServer.MinMind, PupServer.MaxMind]` y `initStress` en `[PupServer.MinStress, PupServer.MaxStress]`.
       * Nombre inicial temporal: `PupView.Name` / `itemDef.Name` (truncado a 16B).
       * Llamar `charRepo.CreatePet(player.Char.ID, defaultName, initMind, initStress)` → obtiene `nPetRegNum`.
       * Guardar en el atributo 26B del ítem: `PetID = uint16(pupMain.PupID)`, `PetRegistNumber = uint32(nPetRegNum)`, `DuringPetSummon = true`, `PetName = defaultName` y persistir en `tItem` + notificar cambio de atributo de ítem al cliente.
       * Crear e insertar `ZonePet` en `ZoneMap` (posición inicial adyacente al dueño), emitir `PROTO_NC_BRIEFINFO_REGENPET_CMD` (`0x1C1C`) al AOI.
       * Marcar `pet.PendingNewName = true`, `pet.FirstSummon = true`.
       * **Enviar S2C `PROTO_NC_PET_ASK_NEW_NAME_REQ` (`0xD405`, 7B):** `nPetHandle` (`uint16`), `nPetID` (`uint32` = `PupID`), `nFirstSummon` (`1`).
       * El cliente abrirá `PetNameEditWin` y responderá automáticamente con `C2S 0xD406`.
    5. **Caso C — Invocación Normal (`PetRegistNumber > 0`):**
       * Cargar de `tPetNew` con `charRepo.GetPetInfo(int(attr.PetRegistNumber))` (si falla o `OwnerNo != player.Char.ID` → `PROTO_NC_PET_USE_ITEM_FAIL_ACK`).
       * Marcar `DuringPetSummon = true`, sincronizar `attr.PetName = pd.PetName`, persistir atributo de ítem y enviar actualización al cliente.
       * Spawnear `ZonePet` con `pd.PetName`, `pd.Mind`, `pd.Stress`, emitir `PROTO_NC_BRIEFINFO_REGENPET_CMD` (`0x1C1C`) y arrancar IA `PetBase.lua`.
* **`pkg/server/zone/handler.go` (switch principal, línea 513) y `pkg/server/zone/minihouse_pet_wt.go` / `handler_phase16.go`:**
  * **Corregir dispatch C2S de Dept 53:**
    * Remover `case protocol.PROTO_NC_PET_ASK_NEW_NAME_REQ:` del switch C2S (o loguear advertencia si algún test legacy lo envía; actualizar `fase15_quests_lua_minihouse_pet_casino_test.go` y `fase20` para seguir el flujo real `0x3015`→`S2C 0xD405`→`C2S 0xD406`).
    * **`handlePetAskNewNameAck` (`0xD406`, C2S, 4B):** Leer `nError` (`uint16`), `nPetHandle` (`uint16`). Validar que coincide con `player.ActivePet.Handle`. Si `nError != 0`, limpiar `PendingNewName` (el cliente no pudo abrir la ventana).
    * **`handlePetSetNameReq` (`0xD407`, C2S, 18B):** Leer `nPetHandle` (`uint16`), `sPetName` (`char[16]`). Validar:
      * Pet activa coincide con `nPetHandle` y está en estado de renombrado (`PendingNewName` o item rename).
      * Longitud `4 <= len(name) <= 16`, sin espacios/caracteres inválidos ni palabras prohibidas (`BadName`), devolviendo `errCode = 0x34C0` en `PROTO_NC_PET_SET_NAME_ACK` (`0xD408`, 6B: `nError`, `nPetID = pet.PupID`).
      * Si válido: `charRepo.SetPetName(int(pet.PetRegNum), player.Char.ID, cleanName)`, actualizar `pet.Name`, actualizar `ItemAttributeClass.PetName` en `tItem` y en el cliente, `pet.PendingNewName = false`, enviar `PROTO_NC_PET_SET_NAME_ACK` (`0xD408`, `err=0`, `nPetID=pet.PupID`) y broadcast **`PROTO_NC_PET_SET_NAME_CMD` (`0xD413`, 18B: `nPetHandle`, `sPetName`)** al AOI.
      * Arrancar la IA `PetBase.lua` si era `FirstSummon`.
    * **`handlePetSetNameCancelReq` (`0xD409`, C2S, 2B):** Leer `nPetHandle` (`uint16`). Limpiar `PendingNewName = false`, responder `PROTO_NC_PET_SET_NAME_CANCEL_ACK` (`0xD40A`, 6B: `nError=0`, `nPetID=pet.PupID`) y arrancar/continuar IA con el nombre actual.
* **Protección de operaciones de inventario sobre un ítem `ItemClass 36` invocado:**
  * En `DropItem`, `SellItem`, `TradeAdd`, `BoothAdd`, `MoveToStorage`, `DeleteItem`: si `DuringPetSummon == true`, bloquear la operación o desinvocar previamente; si el ítem se destruye definitivamente (`Drop` expirado o `Delete`), invocar `charRepo.DeletePet(ownerNo, petRegNum)`.

**Criterio de cierre P3:**
* Flujo completo verificado con packets exactos de `Fiesta.bin`: uso de `P_Slime` (`63804`) nuevo → `tPetNew` + `tItem` actualizados → `S2C 0xD405` → `C2S 0xD406` → rechazo nombre `<4` (`0x34C0` en `0xD408`) → nombre válido → `0xD408 (0)` + `0xD413` broadcast → segundo uso desinvoca (`BRIEFINFODELETE`) → tercer uso re-invoca directo sin `0xD405` con el nombre persistido.

---

### Fase P4 — Motor Lua `data/LuaScript/PetSystem/` y Las 29 C-APIs 100% Funcionales

**Objetivo:** Ejecutar sin modificaciones los 8 scripts oficiales de `data/LuaScript/PetSystem/` en Go (`gopher-lua`) y extender las 29 C-APIs para operar sobre `ZonePet` (`ObjectType.Pet == 12`).

**Archivos a modificar:**
* **`pkg/script/lua/engine.go` y `pkg/server/zone/map.go` / `pet.go`:**
  * Configurar `package.path` del `LuaEngine` para resolver `require("common")` y `require("PetSystem/...")` desde `data/LuaScript/?.lua`.
  * Cargar `data/LuaScript/PetSystem/PetBase.lua` una vez por `ZoneMap` (o en un `petLuaEngine` dedicado del mapa para aislar `gPetAIMemory["PetBase"]` sin contaminar scripts de KQ/field).
  * En `TickActivePet(player)` (`gameloop.go`):
    * Llamar a `petLuaEngine.CallFunction("PetBase", glua.LNumber(pet.Handle), glua.LString(m.MapID))` cuando `pet.AIActive && !pet.PendingNewName`.
    * Si retorna `ReturnAI.END` (`1`), desactivar/limpiar `pet.AIActive = false`.
    * Eliminar el decremento artificial `Mind-- / Hunger--` por tick que estaba hardcodeado en `minihouse_pet_wt.go:1191-1196` (el cambio de Mind/Stress lo gobiernan `PetBase*.lua` y `PupFactorCondition.shn`).
* **`pkg/script/lua/apis.go` y `pkg/script/lua/bridge.go`:**
  * Actualizar `cPet_ChangeMind`: pasar el string de condición (`"follow"`, `"revolution"`, `"dance"`, `"attack"`, `"talk"`) a `br.PetChangeMindByCondition(petHandle, condName)` para aplicar los deltas de `PupFactorCondition.shn` (en vez de sobreescribir `Mind = 1..5`).
  * Actualizar `cPet_Unsummon`: recibe **`masterHandle`** (según `PetBaseRoutineFunc.lua:380`), llama `br.PetUnsummonByMaster(masterHandle)` y devuelve `glua.LNumber(1)` si tuvo éxito o `glua.LNil` si falló.
  * Actualizar `cPet_GetActionRecord`: devuelve los 4 strings oficiales `(PupAITypeString, SM_Inx, HairEffect, SoundFile)` desde `PupCatalog.SelectActionRecord(...)`.
  * Actualizar `cDistanceSquar`: verificar soporte para **ambas** sobrecargas usadas por `PetBaseRoutineFunc.lua`:
    * 2 args: `cDistanceSquar(h1, h2)` (resolviendo Players, Mobs y Pets)
    * 4 args: `cDistanceSquar(x1, y1, x2, y2)` (línea 405 de `PetBaseRoutineFunc.lua`).
  * Actualizar `cSetObjectDirect`: verificar soporte para **ambas** sobrecargas usadas por `PetBaseRoutineFunc.lua` y `PetBaseIdleActionFunc.lua`:
    * 2 args: `cSetObjectDirect(handle, dir180)`
    * 3 args: `cSetObjectDirect(handle, targetX, targetY)` (calcula ángulo hacia el destino).
  * Verificar `cCurrentSecond()`: devolver `float64` con resolución sub-segundo (necesario para `PetMem["CurSec"] + 0.2 > cCurrentSecond()` en `PetBase.lua:79`).
* **`pkg/server/zone/mob_ai.go` (`ZoneWorldBridge`) y `pkg/server/zone/pet.go`:**
  * Extender **todas** las implementaciones genéricas para resolver `ZonePet` además de `ZoneMob`/`ZonePlayer`:
    * `GetMaster(petHandle)` → `pet.MasterHandle`.
    * `GetRegistNumber(handle)` → `player.Char.ID` si es player, `pet.PetRegNum` si es pet.
    * `ObjectLocate(handle)` → `(pet.X, pet.Y)` si es pet.
    * `IsObjectDead(handle)` → `0` si pet viva, `1` si no existe; para player `1` si `State == 3 || CurHP == 0`.
    * `GetObjectMode(handle)` → devolver exactamente los 8 strings que evalúa `PetBaseRoutineFunc.lua`: `"corpse"`, `"linking"`, `"logoutwait"`, `"house"`, `"booth"`, `"riding"`, `"fight"`, `"normal"`.
    * `NearObjectList(handle, dist, objType)` → cuando `objType == 12` (`ObjectType.Pet`), devolver handles de otras `ZonePet` en el mapa dentro del radio `dist` (excluyendo `handle` mismo).
    * `GetDirect(handle)` / `SetObjectDirect(handle, ...)`.
    * `GetAroundCoord(targetHandle, dir, gap)` → soportar `ZonePet` y `ZonePlayer`.
    * `Follow(petHandle, targetHandle, gap, stopDist)` → configurar estado de seguimiento en `ZonePet`.
    * `RunTo(petHandle, x, y, speedRateMil)` → iniciar movimiento de `ZonePet` hacia `(x, y)` a velocidad `(PupSpeed * speedRateMil) / 1000`.
    * `ActByEventCode(petHandle, eventCode)` → emitir acción/animación (`101000` Idle, `301000` Attack, `501000` Die, `800000` Dance).
    * `ObjectEffect(petHandle, effectFile)` → broadcast de efecto visual sobre `petHandle`.
    * `ObjectSound(petHandle, soundFile)` → broadcast de sonido sobre `petHandle`.
    * `SimpleChatScriptMsg(petHandle, smInx)` → broadcast de burbuja de diálogo (`Pup_001`..`Pup_xxx`) sobre `petHandle`.
    * `AIScriptSet(petHandle)` → si sin 2do arg, detener script (`pet.AIActive = false`).
    * `PetGetRunSpeed` / `PetGetWalkSpeed` → `PupMain.PupSpeed` y velocidad de caminata correspondiente.

**Criterio de cierre P4:**
* Test de integración que carga **`data/LuaScript/PetSystem/PetBase.lua` real** (sin sustituirlo por mocks) y ejecuta múltiples ticks verificando:
  * Inicialización `PetBaseInit` sin errores (`gPetAIMemory["PetBase"][handle]` poblado).
  * Transiciones `PMM_IDLE` → `PMM_AWAY` (cuando el dueño se mueve) → `PMM_FAR` (desinvocación vía `cPet_Unsummon(masterHandle)`) → `PMM_CALL` (cuando `MasterCalling=true`) → `PMM_DIE` (cuando el dueño entra en modo `"corpse"`).
  * Ejecución de `PetBaseIdleAction` con registros reales de `PupCaseDesc.shn` (`follow`, `revolution`, `dance`, `attack`, `roaming`, `rotation`, `talk`, `die`).

---

### Fase P5 — Movimiento en Tiempo Real, Animaciones `NC_ACT_*`, Llamado del Dueño y `PupFactorCondition`

**Objetivo:** Hacer que la mascota se mueva fluidamente en pantalla del cliente, rote, baile, muestre emociones/efectos/sonidos/diálogos y responda cuando el jugador la llama.

**Archivos a crear/modificar:**
* **`pkg/server/zone/pet.go` y `pkg/server/zone/gameloop.go`:**
  * Implementar `StepPetMovement(pet *ZonePet, dtSeconds float64)`:
    * Actualizar `FollowTargetHandle` (recalcular destino a distancia `FollowGap` hasta llegar a `FollowStop`).
    * Interpolar `(pet.X, pet.Y)` hacia `(pet.TargetX, pet.TargetY)` a `pet.MoveSpeed` unidades/seg.
    * Al iniciar desplazamiento: emitir **`PROTO_NC_ACT_SOMEONEMOVERUN_CMD`** (`0x2019`) o **`PROTO_NC_ACT_SOMEONEMOVEWALK_CMD`** (`0x2017`) al AOI (mismo formato que mobs/jugadores: `handle`, `fromX/Y`, `toX/Y`, `speed`, `moveAttr`).
    * Al llegar al destino o detenerse: emitir **`PROTO_NC_ACT_SOMEONESTOP_CMD`** (`0x2012`) con `handle`, `X`, `Y`, `Dir`.
  * Implementar emisión de paquetes para `cActByEventCode`, `cObjectEffect`, `cObjectSound`, `cSimpleChatScriptMsg` verificando los opcodes exactos en `Fiesta.bin.c` (`NC_ACT_SOMEONEEMOTICON_CMD` / `NC_ACT_ANIMATION_START_CMD` / `NC_ACT_OBJECT_SOUND_CMD` / `NC_ACT_OBJECT_EFFECT_CMD` / `NC_CHAT_SCRIPT_MSG_CMD` o equivalentes en `Zone.md`).
* **Llamado del dueño (`cPet_IsMasterCalling`):**
  * Detectar en `handleChatNormal` / `handleEmoticon` cuando el dueño escribe el nombre de su mascota (o ejecuta el comando/emoción de llamado): activar `pet.MasterCalling = true`.
  * En `bridgePetIsMasterCalling(petHandle)`: devolver `true` y resetear el flag (o mantenerlo durante la ventana corta de llamada hasta que `PetBaseRoutineFunc` entre en `PMM_CALL`).
* **Motor completo de `PupFactorCondition.shn`:**
  * Mapear las 16 `PupFactorConditionType` (`1..16`) sobre `PupFactorType` (`0=Mind`, `1=Stress`):
    * Condiciones 1..11 (Mind): acciones idle (`follow`, `revolution`, `dance`, `attack`, `talk`), proximidad al dueño, llamado, combate, muerte del dueño.
    * Condiciones 12..16 (Stress): tiempo prolongado invocado, dueño lejos, muerte del dueño, descanso/interacción positiva.
  * Acumular en milésimas (`Value / 1000`) y aplicar clamping estricto: `Mind ∈ [1, 100]`, `Stress ∈ [1, 10]`.
  * Persistir automáticamente al disparar `cPet_SaveTendency` (cada `PetSystem_nSecWaitSaveTendencyAtIdle` segundos) y al desinvocar.

**Criterio de cierre P5:**
* Test de movimiento que verifica emisión de `SOMEONEMOVERUN_CMD` y `SOMEONESTOP_CMD` al moverse el dueño y al ejecutar un patrón de `PetBaseActionData.lua` (`tRevolution`, `ttDance`).
* Test de `PupFactorCondition` verificando evolución de `(Mind, Stress)` dentro de `[1..100]` / `[1..10]` y su persistencia en DB.

---

### Fase P6 — Persistencia Entre Mapas (`LINK_RESUMMON`), `WorldService` y `GameLog`

**Objetivo:** Mantener la mascota invocada automáticamente cuando el personaje cruza portales o cambia de mapa (`Zone` ↔ `WorldManager`), y garantizar trazabilidad completa en `GameLog`.

**Archivos a modificar:**
* **`pkg/server/world/` (coordinación de resummon):**
  * Agregar tabla en memoria `pendingPetResummon map[uint32]*PetLinkResummonState` indexada por `nCharNo` con todos los campos de `PROTO_NC_CHARSAVE_2WLDMAN_PET_LINK_RESUMMON_CMD` (`nCharNo`, `bDoResummon`, `xResummonCode`, `nSummonSlot`, `nId`, `nRegNum`).
  * Exponer/manejar `PROTO_NC_CHARSAVE_2WLDMAN_PET_LINK_RESUMMON_CMD` (`0x4033`) al guardar estado previo a map link y despachar `PROTO_NC_PET_LINK_RESUMMON_CMD` (`0xD412`) al `Zone` destino (o directamente en el servicio unificado `WorldService`/`ZoneService`).
* **`pkg/server/zone/portal.go` / flujo `NC_MAP_LINK` y `MAP_LOGIN_COMPLETE`:**
  * Al iniciar cambio de mapa con `player.ActivePet != nil`:
    * Persistir `(Mind, Stress)` en `tPetNew`.
    * Guardar `PetLinkResummonState` (`bDoResummon=1`, `xResummonCode`, `nSummonSlot=pet.ItemSlot`, `nId=pet.PupID`, `nRegNum=pet.PetRegNum`).
    * Retirar `ZonePet` del mapa origen (`BroadcastPetDespawn`) **manteniendo** `DuringPetSummon=1` para el transfer.
    * Permitir que `PetBaseRoutineFunc` detecte modo `"linking"` (`PMM_LINK`) y limpie `gPetAIMemory`.
  * Al completar `MAP_LOGIN_COMPLETE` en el mapa destino:
    * Si existe `PetLinkResummonState` con `bDoResummon == 1`, validar que el ítem en `nSummonSlot` sigue coincidiendo con `nRegNum`, re-invocar automáticamente la `ZonePet` al lado del jugador, emitir `PROTO_NC_BRIEFINFO_REGENPET_CMD` (`0x1C1C`) y arrancar `PetBase.lua` (sin enviar `0xD405`).
    * Si falla la validación (p. ej. ítem ausente), limpiar `DuringPetSummon=0` y descartar resummon.
* **`GameLog` (`EnqueueTypeG`):**
  * Registrar todos los eventos oficiales del ciclo de vida de la mascota: creación (`1`), cambio de nombre (`2`), cambio/guardado de tendencia (`3`), desinvocación (`4`), invocación / resummon (`5`), borrado (`6`).

**Criterio de cierre P6:**
* Test de warp/portal entre dos mapas (`ZoneMap` A → `ZoneMap` B): mascota invocada en A desaparece de A (`BRIEFINFODELETE`), se guarda `PetLinkResummonState` (`23B`), al completar login en B reaparece automáticamente (`0x1C1C`) con el mismo nombre, `Mind` y `Stress` y su IA Lua activa.

---

### Fase P7 — Suite de Auditoría 100%, Regresión y Checklist de Prueba con Cliente Real (`Fiesta.bin`)

**Objetivo:** Validar cero regresiones en todo el repositorio, cobertura total de paridad binaria/funcional y preparar la verificación en vivo con `Fiesta.bin`.

**Tests a crear/actualizar:**
* **Crear** `pkg/server/zone/pet_system_parity_test.go`:
  1. **Paridad de tablas `Pup*.shn`:** validación de las 7 tablas servidor + `PupView.shn` + cruce con `ItemInfo.shn` (`63804`, `63805`, `63806`).
  2. **Paridad binaria wire-format:** round-trip y verificación de tamaño/offsets exactos de los 21 paquetes `NC_PET` + `0x1C1C` (63B) + `0x1C1D` (`1+N*63`B) + `ItemAttr` class 36 (26B).
  3. **Flujo E2E con protocolo real de `Fiesta.bin`:** `0x3015` (primera vez) → `S2C 0xD405` → `C2S 0xD406` → `C2S 0xD407` (error `<4` `0x34C0` y éxito) → `S2C 0xD408` + `S2C 0xD413` → `S2C 0x1C1C` → visibilidad AOI `S2C 0x1C1D` → desinvocación → re-invocación.
  4. **Motor Lua real (`data/LuaScript/PetSystem/PetBase.lua`):** ejecución de todos los estados `PMM_*` y acciones `PIAM_*` + interacción entre dos mascotas cercanas (`cNearObjectList(..., ObjectType.Pet)`).
  5. **Warp `LINK_RESUMMON`:** persistencia automática al cambiar de mapa.
  6. **Persistencia DB (`tPetNew`):** múltiples pets por personaje, renombrado, tendencia `(Mind, Stress)` y borrado.
* **Actualizar** tests existentes (`pkg/server/zone/fase15_quests_lua_minihouse_pet_casino_test.go`, `pkg/audit/fase20_binary_quests_menus_portals_subsystems_test.go`, `pkg/audit/exe_branch_and_dynamic_s2c_completeness_test.go`) para reflejar la dirección oficial (`0xD405` S2C, `0xD406` C2S) y eliminar expectativas obsoletas.
* **Comandos de verificación obligatorios:**
  ```powershell
  go build ./...
  go test -p 1 -count=1 ./...
  ```

**Checklist de prueba manual in-game con `Fiesta.bin`:**
1. Otorgar por comando GM los 3 ítems oficiales: `63804` (`P_Slime`), `63805` (`P_Honeying`), `63806` (`P_Kebing`).
2. Hacer doble clic sobre `Tamed Slime`: verificar que aparece el modelo del Slime junto al personaje y se abre la ventana `PetNameEditWin`.
3. Probar un nombre de `< 4` caracteres: verificar bloqueo/error `0x34C0`.
4. Ingresar un nombre válido (`4..16` caracteres): verificar que el nombre aparece sobre la mascota, se actualiza en el tooltip del ítem y otro cliente conectado lo ve en tiempo real (`0xD413` y `0x1C1D`).
5. Quedarse quieto (`PMM_IDLE`): verificar que la mascota baila, gira, habla (`Pup_*`) y muestra efectos/sonidos.
6. Caminar y correr (`PMM_AWAY`): verificar seguimiento fluido; alejarse al extremo del mapa (`PMM_FAR`): verificar auto-desinvocación (`cPet_Unsummon`).
7. Llamar a la mascota (`PMM_CALL`): verificar que corre hacia el dueño y lo mira.
8. Cruzar un portal a otro mapa (`PMM_LINK`): verificar re-invocación automática al cargar el mapa destino.
9. Volver a hacer clic en el ítem: verificar desinvocación limpia y re-invocación inmediata sin pedir nombre nuevamente.
10. Desconectarse y reconectarse: verificar que el nombre, `Mind` y `Stress` persisten en `tPetNew`.
