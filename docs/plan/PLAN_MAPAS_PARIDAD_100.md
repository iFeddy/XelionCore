# Plan Maestro de Paridad 100%: Sistema Completo de Mapas, Geometría (`BlockInfo`), PvP/PK (`FreeBattle`/`PartyBattle`), Permisos, `SubLayer`, Instancias (`MapClusterManager`) y `LuaField` contra `re/XelZone.exe` + `re/pdo/Zone.pdb` + `WorldManager.pdb`

> **Modelos de IA recomendados para ejecutar este plan:** **`Gemini 4 Neon`** (`High`) para fases de arquitectura crítica (`30B`, `30C`, `30E`, `30F` o ejecución unificada), **`Gemini 4 Hydrogen`** (`Medium`) para fases determinísticas de datos/permisos/tests (`30A`, `30D`, `30G`), y **`Gemini 4 Argon`** (`High` / `Medium`) como alternativa con pool de cuota independiente. Ver la [Matriz de Modelos y Cuota en la Sección 7](#7-matriz-de-modelos-de-ia-recomendados-gemini-4-neon-hydrogen-argon-y-estrategia-de-cuota) y los [Prompts Optimizados en la Sección 8](#8-prompts-listos-para-copiar-y-pegar-optimizados-para-ahorro-extremo-de-tokens).

---

## 1. Objetivo y Reglas Innegociables

Alcanzar **100% de fidelidad binaria, geométrica, de protocolo, de combate territorial y de ciclo de vida de instancias** en todo el subsistema de **Mapas** de `XelionCore` (`pkg/data/field`, `pkg/data/blockinfo`, `pkg/data/npc`, `pkg/data/mobregen`, `pkg/data/misc`, `pkg/script/lua`, `pkg/server/zone`, `pkg/server/world`) respecto a la fuente de verdad oficial: `re/XelZone.exe`, `re/pdo/Zone.pdb`, `re/pdo/WorldManager.pdb`, `re/client/Fiesta.bin.*` y el universo real de datos en `data/`.

### Reglas Mandatorias en Todas las Fases (Alineadas con `AGENTS.md`)
1. **Cero Omisiones, Cero Hardcodes y Cero Coordenadas Inventadas:** Ninguna dimensión de mapa, rango de visión (`Sight`), tiempo de inmortalidad (`ImmortalSec`), daño PvP/PK, pérdida de EXP, requisito de entrada a instancia ni punto de retorno (`RegenCity`/`Respawn.Spots`) puede usar constantes arbitrarias (como `(1000, 1000)`, `"Rou"`, `AOIRange=1600` o `WidthTiles*100/8`). Todo valor proviene 1:1 de `re/XelZone.exe`, `re/pdo/Zone.pdb` o `data/`.
2. **Nomenclatura Oficial 100% Idéntica a `Zone.pdb` / `WorldManager.pdb`:** Todos los paquetes (`PROTO_NC_MAP_*`, `PROTO_NC_INSTANCE_DUNGEON_*`, `PROTO_NC_BRIEFINFO_*`, `PROTO_NC_SCENARIO_*`), enums (`FIELD_MAP_TYPE`, `ID_LEVEL_TYPE`, `ModeIDLvType`, `INSTANCE_DUNGEON::CATEGORY`, `FieldContainer::ENTER_MAP_ERR`, `MapBlock::DoorAction`, `WM_Link`, `StateSetType`, `FieldMap::FM_MarkingError`, `FieldMap::WarpResult`) y estructuras deben coincidir exactamente con el PDB en nombres, tamaños (`sizeof`) y offsets.
3. **Verificación ASM Antes de Implementar:** Ante cualquier rama ambigua en handlers de mapa, portales o instancias, desensamblar la dirección exacta en `re/XelZone.exe` con `scripts/disasm_pdb_handler.py` antes de escribir código.
4. **Cero Mutaciones en `re/`:** La carpeta `re/` es estrictamente de solo lectura y jamás debe modificarse ni incluir archivos `.go`.
5. **Seguridad ante Cuota de Tokens:** El plan se divide en **7 sub-fases atómicas (`30A` a `30G`)**, diseñadas para ejecutarse secuencialmente en una sola pasada (`/goal`) o una sub-fase por sesión limpia, cerrando cada una con compilación verde (`go build ./...`), tests dedicados y `git commit`.

---

## 2. Auditoría Cuantitativa de Paridad Actual (Estado Real Verificado contra PDB + ASM + `data/`)

### 2.1 Veredicto Global de Paridad por Subsistema de Mapas

| Subsistema de Mapas | Paridad Actual Estimada | Diagnóstico Verificado en `re/XelZone.exe` / `Zone.pdb` vs `XelionCore` | Severidad |
| :--- | :---: | :--- | :---: |
| **Catálogo de Mapas (`FieldList.json` vs `MapInfo.shn`)** | **~68%** | Existen `228/228` mapas únicos (`246` filas con multi-slots de `Rou`/`KDHero`/`KDHBat1`/`KDArena`), pero el commit `448fdd96` eliminó `kq` (`FIELD_MAP_TYPE` `0..4`), `subFrom`, `subTo`, `scriptName` (`OX_field`), `teleport.systemMap`, `usrSubLayer` y `checkSum`. `isKq` booleano colapsó `KQ`, `MiniHouse`, `InstanceDungeon` y `Tutorial` en un mismo `true` (`100` mapas). `ZoneMap.Width`/`Height` está escalado **2x mal** (`*100/8` en lugar de `*50/8` de `mbi_Load @ 0x0049E775`). `MapInfo.Sight` (`1600..10000`) se ignora (AOI fijo en `1600`). | **Alta** |
| **Geometría y Colisiones (`BlockInfo`: `.shbd`/`.shab`/`.sbi`/`.aid`)** | **~52%** | **3 bugs graves:** (1) `map.go:399` busca `.shbd` por `MapID` en vez de `MapInfo.MapFolderName` (`mbib_Load @ 0x0049E940`): **35 mapas quedan sin colisiones (`BlockData == nil`)**, cuando en realidad **228/228 tienen `.shbd`**. (2) `IsAttackBlocked` (`shbd.go:72`) usa `.shbd` en lugar de `.shab` (`mbi_IsAttackBlock @ 0x0049DF00`), bloqueando ataques/skills en 196 mapas que no tienen `.shab`. (3) `.sbi` omite `DA_BREAK=2`, ignora `AttackBlock` de puertas y no emite `0x1C10`/`0x1C11` (`ShineDoor`), y `.aid` (`34` mapas) no dispara `fm_AreaEntry`/`fm_AreaLeave` del servidor. | **Crítica** |
| **PK / Free Battle Zones / Abyss PvP (`NC_MAP` + `IsEnemy`)** | **~15%** | **Causa raíz exacta del bug reportado:** (1) `XelionCore` **nunca envía** los paquetes S2C de zona PvP en `handleClientReady` (`sp_NC_MAP_LOGINCOMPLETE_CMD @ 0x004440C9..0x00444109`): `0x1818` (`PARTYBATTLEZONE_ON`, requerido por `Fbattle01..04` y los 11 Abyss!), `0x1812` (`FREEPKZONE_ON`, requerido por `KDHBat1` y `cSetFreeBattle`), `0x1828` (`KQTEAMBATTLEZONE_ON`), `0x1827` (`FIELD_ATTRIBUTE`), `0x182B` (`CAN_USE_REVIVEITEM`) ni `0x182C` (`INDUN_LEVEL_VIEW`). Sin `0x1818`/`0x1812`, **el cliente bloquea atacar a otros jugadores**. (2) En servidor falta `ShinePlayer::so_mobile_IsEnemy` (`0x00430570`) y los skills AoE (`selectAoEMonsters`), `AreaSkill` y `MagicField` solo iteran monstruos (jamás dañan jugadores enemigos). (3) Faltan `ImmortalSec` (AbState `0x123`), `NameHide`, `ExpLoss` PvE/PK y `SubLayer`. | **Crítica** |
| **Permisos de Mapa (`FieldAttr`) y Teleports (`Wing`/`TownPortal`/`RandomGate`)** | **~22%** | De los **12 permisos** de `FieldList.json`, solo `CanSkill` (y parcialmente `LinkIn`/`LinkOut`) se valida; los otros **11** (`CanRestart`, `CanTrade`, `CanMiniHouse`, `CanItem`, `Chat`, `Shout`, `CanBooth`, `CanProduce`, `CanRide`, `CanStone`, `CanParty`) se cargan y se ignoran. `handleWingFly` (`handler.go:2924`) ignora el slot `where` y warpea a `TownName` (el mapa actual). `handleTownPortal` omite verificación de item/owner y `TP_GroupNo`. `RandomGate` (5 NPCs `GB_Touter`) no elige destino aleatorio. | **Alta** |
| **Instance Dungeons (`MapClusterManager` / `IDGate` / `ModeIDGate`)** | **~18%** | **Causa raíz de instancias rotas:** (1) No existe `ClusterManager`/`MapCluster` por `(Category, RegisterNumber, ID_LEVEL_TYPE)`: `instances_lua.go:577` crea instancias por `player.Char.ID`, impidiendo que Party/Raid/Guild entren juntos. (2) Los `11` `IDGate` y `4` `ModeIDGate` se tratan como `Gate` plano (`map.go:689`) y warpean al mapa estático sin abrir menú de dificultad (`0xA40C`) ni validar `fc_CanEnterIndun` (5 requisitos: nivel, party/raid, quest, item+consumo, `MaxUseCount`). (3) `CreateInstanceMap` carga `loadMapNPCs(instanceKey)` -> **0 NPCs/gates dentro de la instancia**, no carga `MobRegen/Instant/`, corrompe `tCharacter.TownName` en MySQL con la clave efímera, pasa `modeIDLv=0` a `MapBuff.shn` (desactivando los 5 buffs de `ModeIDLv=1`), no tiene `mc_Routine` ni libera memoria (`mm.maps` hace leak). | **Crítica** |
| **Hooks `FieldMap::LuaField` y Escenarios de Mapa (`Map/`/`Promote/`/`Tutorial/`/`Wedding/`/`GT`)** | **~45%** | `FieldMap::LuaField` tiene 7 callbacks (`PlyMapLogin`, `PlyMapLogout`, `ObjectDied`, `PlyItemUse`, `TutorialStep`, `ServantSummon`, `RankingValue`); hoy solo `PlyMapLogin` está cableado (`map.go:946`). Faltan `TutorialMap` cluster (`cm_AddTutorialMapCluster`, `MaxChr=100`), `JobDungeon` (`Promote/`), `Map/OXField.lua` (`scriptName` borrado en `448fdd96`) y `Map/Monkey.lua`. | **Media-Alta** |
| **Topología Multi-Nodo S2S (`Zone <-> World`)** | **~65%** | Existe `ResolveMapEndpoint`, `IssueZoneTransfer`, `LINKOTHER` (`0x180A`) y `LINKSAME` (`0x1809`), pero faltan `PROTO_NC_MAP_REGIST_CMD` (`0x180F`), `PROTO_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD` (`0xA419`), `LEVEL_SELECT_CHECK/JOIN` S2S (`0xA408..0xA411`) y `RankingServer` de instancias (`0xA412..0xA425`). | **Media** |
| **PARIDAD GLOBAL DE MAPAS** | **~41%** | Núcleo de navegación básica y KQ funcional, pero **PK/FreeBattle**, **Instancias**, **BlockInfo (`.shab` + `MapFolderName`)** y **Permisos/Teleports** tienen brechas estructurales críticas frente a `XelZone.exe`. | — |

---

### 2.2 Inventario Exhaustivo de TODOS los Archivos de Mapas (`SHN`, `JSON`/`TXT`, `BlockInfo`, `MobRegen`, `LuaScript`)

#### A. Archivos `.shn` Relacionados con Mapas (18 Tablas Oficiales)

| # | Archivo (`data/`) | Filas | Struct PDB (`Zone.pdb`) | Uso Real en `re/XelZone.exe` | Estado Actual en `XelionCore` | Acción en Plan |
| :-: | :--- | ---: | :--- | :--- | :--- | :---: |
| 1 | `MapInfo.shn` | 228 | `MapInfo` (`76B`) | ID de cliente, `MapFolderName` (para `BlockInfo`), `RegenX/Y`, `KingdomMap`, `InSide`, `Sight` (`1600..10000`), `IsWMLink`. | Solo se usa `ID` (en `resolveClientMapID`). `MapFolderName`, `Sight`, `InSide`, `KingdomMap` y `RegenX/Y` **NO se usan**. | **30A** |
| 2 | `View/MapViewInfo.shn` | 228 | Cliente / Checksum | Referencia de cliente (BGM, minimapa, coordenadas UI, `MWP_IsMove`) + MD5 anti-tamper. | Cargado en `SHNTables` y `ChecksumEngine`. | **Verificado** |
| 3 | `FieldLvCondition.shn` | 74 | `FieldLvCondition` (`38B`) | Validación de rango `LvFrom..LvTo` por `(MapIndex, ModeIDLv)` en `fc_CanEnterField` y `fc_CanEnterIndun` (`64` filas `ModeIDLv=1`, `10` filas `ModeIDLv=2`). | `canEnterField` ignora `ModeIDLv=2` y `handleMapLinkScrollReq` busca `LvFrom/LvTo` erróneamente en `MapInfo.shn`. | **30A / 30D / 30E** |
| 4 | `MapBuff.shn` | 5 | `MapBuff` (`48B`) | `mbdb_SetAbstate` (`0x004645C0`): aplica `StaIDBuff_100/80/60/40/20` en `Tower01`, `WarBL`, `WarL`, `Tower02`, `WarN` según `(MapName, ModeIDLv=1)`. | Cargado y cableado en `abstate_world.go`, pero `map.go:931` pasa `modeIDLv=0` y las instancias pasan `AdlF_id_...` en vez de `BaseMapID`. | **30E / 30F** |
| 5 | `StateField.shn` | 6 | `StateField` (`48B`) | `fm_IsRefuseAbstate` (`0x00464540`, `SST_NOT_HERE=0`: bloquea `StaHide` en `BH_Helga` y `BH_Cracker`) y buffs/debuffs forzados (`SST_SET_HERE=1`: 4 debuffs en `B_Cracker`). | Activo en `abstate_world.go`, pero debe resolver siempre por `BaseMapID` en instancias. | **30F** |
| 6 | `TownPortal.shn` | 11 | `TownPortal` (`43B`) | `sp_NC_MAP_TOWNPORTAL_REQ` (`0x0049FE70`): `Index (0..10)`, `MinLevel`, `TP_GroupNo (0..3)`, `MapName`, `X`, `Y`. | Usado en `handler.go:2842`, pero omite validación de item/owner y `TP_GroupNo` + `LinkOut`. | **30D** |
| 7 | `MapLinkPoint.shn` | 16.851 | `CDataReader` (`14B`/fila) | **Verificado en ASM (`0x005B6992`, solo 3 xrefs):** cargado en `Zone.exe` **exclusivamente** para validación de checksum MD5 del cliente (Auto-Way-Finding client-side). | Cargado en `SHNTables` y `WorldService`; sin consultas runtime (correcto según ASM). | **30F (test)** |
| 8 | `MapWayPoint.shn` | 15.795 | `CDataReader` (`11B`/fila) | **Verificado en ASM (`0x005B69F0`, solo 3 xrefs):** cargado en `Zone.exe` **exclusivamente** para checksum MD5 del cliente (nodos de ruta cliente). | Cargado en `SHNTables` y `WorldService`; sin consultas runtime (correcto según ASM). | **30F (test)** |
| 9 | `KingdomQuestMap.shn` | 28 | `KingdomQuestMap` | Mapeo de pools `BaseMap` -> submapas KQ (`KDArena500`, `KDSoccer00`, etc.). | Usado en Fase 27 (KQ). | **Verificado** |
| 10 | `NpcSchedule.shn` | 0 | `NpcSchedule` (`42B`) | Horarios de aparición de NPCs por fecha/ciclo (`nm_SetNPC @ 0x004C67F2`). Archivo oficial tiene `0` filas actualmente. | Cargado en `SHNTables` y `WorldService` sin lógica de scheduler. | **30F** |
| 11–18 | `GuildTournament*.shn` (8 tablas) | Varias | `GuildTournament*` | `GuildTournament`, `Require`, `Occupy`, `Score`, `Skill`, `Reward`, `LvGap`, `MasterBuff`. | Cargadas en `GTCatalog` (`phase15_catalogs.go`), falta conectar puertas `DoorA0..B2` y reglas de mapa `GuildT01..04`. | **30B / 30E** |

#### B. Archivos JSON / TXT de Configuración de Mapas (Convertidos desde `World/` Legacy)

| # | Archivo (`data/`) | Registros | Fuente Legacy `Zone.exe` | Estado Actual en `XelionCore` | Brecha Detectada | Fase |
| :-: | :--- | ---: | :--- | :--- | :--- | :---: |
| 1 | `World/Map/FieldList.json` | 246 (`228` únicos) | `Field.txt` (`#Table FieldList`) | Cargado por `pkg/data/field`. | Faltan `kq` (`FIELD_MAP_TYPE`), `subFrom`, `subTo`, `scriptName`, `teleport.systemMap`, `usrSubLayer`, `checkSum` (recuperables 1:1 de `git show 448fdd96~1:data/World/Map/FieldList.json`). `11/12` permisos y todos los flags `combat.isFreePk`/`isPartyBattle`/`isPkKq`/`nameHide`/`itemDropByKilled` + `immortalSec` + `expLoss` **sin efecto**. | **30A / 30C / 30D** |
| 2 | `World/Map/InstanceDungeon.json` | 17 | `Field.txt` (`#Table InstanceDungeon`) | Cargado por `pkg/data/field`. | Ignorado por `IDGate`/`ModeIDGate`; `handleInstanceDungeonLevelSelectMenuAck` elige la primera fila que matchee `ModeIDLv` ignorando el NPC! `EntranceType`, `Guild`, `Individual`, `NeedQuest`, `NeedItem`, `Consume`, `LimitTime`, `MaxUseCount` **no se validan**. | **30E** |
| 3 | `World/Map/GuildTournament.json` | 4 (`GuildT01..04`) | `Field.txt` (`#Table GuildTournamentMap`) | Cargado por `pkg/data/field`. | `StoneX/Y/Dir`, `GldARgX/Y`, `GldBRgX/Y` y `DoorA0..B2` no se integran con `ShineDoor` / `.sbi` al arrancar torneo. | **30B / 30E** |
| 4 | `World/Map/TutorialMap.json` | 1 (`RouT`, `MaxChr=100`) | `Field.txt` (`#Table TutorialMap`) | Solo consultado al crear personaje en `WorldService`. | Falta `cm_AddTutorialMapCluster` (clúster multi-instancia de `RouT` con límite 100 jugadores por sala y script `Tutorial/Tutorial.lua`). | **30E** |
| 5 | `World/NPC/Maps/*.json` | 94 mapas | `NPC/*.txt` | Cargado por `pkg/data/npc`. | En `ZoneMap`, `loadMapNPCs(instanceKey)` falla en instancias (0 NPCs/gates). Los `11` `IDGate`, `4` `ModeIDGate` y `5` `RandomGate` se tratan como `Gate` plano. | **30D / 30E** |
| 6 | `World/NPC/LinkTable.json` | Completo | `NPC/LinkTable.txt` | Usado por `triggerGateWarp`. | `NPCManager::LinkInformTemplete.Party` (`+0x60`) no se consulta; `ModeIDGate` no usa `LinkTable` sino `(1000, 1000)`. | **30E** |
| 7 | `World/Misc/RecallCoord.json` | Pergaminos retorno | `World/RecallCoord.txt` | Cargado por `pkg/data/misc` y usado en `handler.go:4896` e `items_use_effects.go:95`. | Verificar que respete `LinkOut`/`LinkIn` del mapa origen/destino. | **30D** |
| 8 | `World/Misc/StealthMatrix.json` | Matriz capas | `World/SubLayerInteract.txt` | Cargado por `pkg/data/misc`, pero **solo usado en `mob_ai.go`** para aggro de mobs vs jugadores ocultos. | **0 usos en AOI, visibilidad player-player ni `SubLayer`** (`so_SubLayer_CanSee` / `so_SubLayer_CanAttack` / GM Hide `0x120` / GT Observer `0x121`). | **30C** |
| 9 | `MobRegen/*.json` + `Instant/` + `KingdomQuest/` | `88` + `9` + `29` | `MobRegen/*.txt` | `pkg/data/mobregen.LoadMapRegen` soporta las 3 carpetas, pero `map.go` usa otro cargador sin precargar `Instant/` en `CreateInstanceMap`. | Las `9` dungeons con `MobRegen/Instant/*.json` (`AdlF`, `AdlFH`, `Leviathan`, `Siren`, `Tower01..03`, `UrgDragon`, `WarH`) no spawnean mobs desde `Instant/` al crear instancia. | **30A / 30E** |
| 10 | `MobRoam/*.json` | Patrullas | `MobRoam/*.txt` | Usado en `mob_ai.go`. | Debe resolver por `BaseMapID` dentro de instancias. | **30E** |
| 11 | `Script/MapName.json` | Nombres UI | `Script/MapName.txt` | Cargado por `pkg/data/script`. | Verificar uso en mensajes de error `fc_EnterMapErrMsg`. | **30E** |

#### C. Archivos Binarios de Geometría `data/BlockInfo/` (356 Archivos en Disco)

| Extensión | Cantidad en `data/BlockInfo/` | ¿Lo carga `re/XelZone.exe`? | Función Exacta en `re/XelZone.exe` (`mbi_Load @ 0x0049E3B0`) | Estado Actual en `XelionCore` | Brecha Crítica | Fase |
| :--- | ---: | :---: | :--- | :--- | :--- | :---: |
| **`.shbd`** | **204** | **SÍ** | Mapa de bits de colisión de **movimiento** (`mbi_MoveBlockBuffer`, `1 bit = 1 tile` de `6.25` unidades = `50/8`). Carga por `MapInfo.MapFolderName` (`228/228` mapas cubiertos!). | Cargado por `MapID` exacto -> **35 mapas quedan sin colisiones**! Además se usa por error para `IsAttackBlocked`, y `ZoneMap.Width`/`Height` multiplica por `12.5` en vez de `6.25`. | **Crítica** (3 bugs) | **30A / 30B** |
| **`.shab`** | **8** (`KDArena`, `KDCake`, `KDHBat1`, `KDWater`, `Leviathan`, `RouTemDn01`, `Tower02`, `UrgDragon`) | **SÍ** | Mapa de bits de colisión de **ataque / LoS** (`mbi_AttackBlockBuffer`). `mbi_IsAttackBlock` (`0x0049DF00`) consulta **exclusivamente** este buffer (si no existe `.shab`, retorna `false`). | Parseado en `blockinfo`, pero **`shbd.go:72` ejecuta Bresenham sobre `.shbd` (`IsMoveBlocked`)** en vez de `.shab`! Bloquea ataques/skills indebidamente en 196+ mapas. | **Crítica** | **30B** |
| **`.sbi`** | **33** | **SÍ** | Bloques dinámicos de **puertas** (`MapDoorArray`, hasta 32 `MapDoorBlockElement` de 56B con `DA_CLOSE=0`, `DA_OPEN=1`, `DA_BREAK=2`, aplicando bitmasks a MoveBlock y AttackBlock). | Parseado en `sbi.go`, pero solo soporta `OPEN/CLOSE` (falta `DA_BREAK=2`), `IsWorldAttackBlocked` ignora puertas, y `ShineDoor` no sincroniza `0x1C10`/`0x1C11` al entrar jugadores al mapa. | **Alta** | **30B** |
| **`.aid`** | **34** | **SÍ** | Polígonos/regiones nombradas (`AreaInfoData` en `MapBlockInformation+0x24`) consultadas por `fm_AreaEntry` (`0x00427E80`), `fm_AreaLeave` (`0x00509950`) y `cGetAreaObject*`. | Parseado en `aid.go`, usado por `cGetAreaObject*`, pero el movimiento del servidor **no evalúa transiciones** `AreaEntry`/`AreaLeave` (solo espera `0x6C06`/`0x6C08` del cliente). | **Media-Alta** | **30B** |
| **`.bdt`** | **74** | **NO** | Dump legacy de editor; `XelZone.exe` construye `BlockingDistribute` QuadTree en RAM desde `.shbd` (`bd_Initialize @ 0x00438C80`). | Carga lazy en `blockinfo/store.go` (correcto mantener lazy por compatibilidad de tests). | Ninguna | **Verificado** |
| **`.shmd`** | **2** (`Eld`, `Rou`) | **NO** | Escena 3D exclusiva del cliente (`Fiesta.bin`). | Ignorado por el servidor (correcto). | Ninguna | **Verificado** |
| **`.shad`** | **1** (`Rou`) | **NO** | Dato auxiliar legacy no referenciado en `XelZone.exe`. | Ignorado por el servidor (correcto). | Ninguna | **Verificado** |

#### D. Scripts Lua de Mapas e Instancias (`data/LuaScript/`)

| Carpeta | Archivos | Carpetas / Ejemplos | Estado Actual en `XelionCore` | Brecha | Fase |
| :--- | ---: | :--- | :--- | :--- | :---: |
| `LuaScript/ID/` | 204 | 26 subcarpetas (`AdlF`, `AdlFH`, `Bla`, `CrystalCastle`, `CrystalCH`, `GraveYard/H`, `IyzelTower/H`, `Leviathan/H`, `SD_Vale01`, `SecretLab/H`, `Siren/H`, `WarBL/H`, `WarH/H`, `WarL/H`, `WarN/H`) — 91 C-APIs | Solo se disparan parcialmente cuando `handleInstanceDungeonLevelSelectMenuAck` crea una instancia rota; `IDGate` jamás las dispara; faltan hooks `PlyMapLogout`, `ObjectDied`, `RankingValue` y `cIndunRankResult`. | **Crítica** | **30E / 30F** |
| `LuaScript/Promote/` | 17 | `JobChange1.lua`, `JobChange2-1.lua`, `Job2_Forest/`, `Job2_Gamb/` — 34 C-APIs | Sin enlace de creación de instancia de promoción ni hooks `ObjectDied`/`AreaEntry`. | **Alta** | **30E / 30F** |
| `LuaScript/Tutorial/` | 2 | `Tutorial.lua`, `TutorialData.lua` — 26 C-APIs (`cMoveLayer`, `cMobRegen_XY_Layer`, `cProgressTutorial`) | `TutorialMap.json` (`RouT`) no corre como `TutorialMapCluster` ni despacha `TutorialStep` (`LuaField+0x3C`). | **Alta** | **30E / 30F** |
| `LuaScript/Map/` | 2 | `OXField.lua`, `Monkey.lua` | `scriptName: "Map/OXFieldInit"` fue eliminado de `FieldList.json` en commit `448fdd96`; no se inicia script de campo en mapas normales. | **Media** | **30A / 30F** |
| `LuaScript/Guild/` | 2 | `GuildTournament.lua`, `GuildTournament1.lua` | Parcialmente integrado en `instances_lua.go`; requiere puertas `ShineDoor`/`.sbi` y `SubLayer` de observadores (`0x121`). | **Media** | **30B / 30C / 30E** |
| `LuaScript/Wedding/` | 1 | `Wedding.lua` | Mapa `Wedding` sin `.shbd` por case-mismatch (`wedding.shbd`), sin `MapLogin`/`MapLogout` Lua hooks. | **Media** | **30A / 30F** |
| `LuaScript/KQ/` | 29+ | Kingdom Quests | Cubierto por Fase 27 (`27A`–`27D` completos). | Ver Fase 27E | **Verificado** |

---

## 3. Arquitectura Objetivo (Flujo Completo de Mapas, PK/PvP, BlockInfo e Instancias)

```mermaid
flowchart TD
    subgraph DATA["Universo de Datos de Mapas (data/)"]
        FL["FieldList.json (45 campos FieldAttr + FIELD_MAP_TYPE 0..4)"]
        MI["MapInfo.shn (228 filas: ID, MapFolderName, Sight, InSide, RegenX/Y)"]
        IDJ["InstanceDungeon.json (17) + TutorialMap.json + GuildTournament.json"]
        SHNS["FieldLvCondition.shn (74) + MapBuff.shn (5) + StateField.shn (6) + TownPortal.shn (11)"]
        BI["BlockInfo: .shbd (204 Move) + .shab (8 Attack LoS) + .sbi (33 Doors) + .aid (34 Areas)"]
        MR["MobRegen (88 root + 9 Instant + 29 KQ) + NPC/Maps (94) + LinkTable + StealthMatrix"]
    end

    subgraph CLUSTER["MapClusterManager + FieldContainer (ZoneService)"]
        FC["FieldContainer: fc_CanEnterField / fc_CanEnterIndun (5 checks)"]
        CM["ClusterManager: MapCluster[BaseMap] -> InstanceMap[Category, RegNum, ID_LEVEL_TYPE]"]
        MC["mc_Routine: Warnings 5m/1m + Timeout + Empty Destroy + fm_KickAll(RegenCity)"]
    end

    subgraph MAP["ZoneMap (BaseMapID != InstanceKey)"]
        GEO["Geometría: Width=Tiles*50/8 | Move=.shbd+.sbi | Attack=.shab+.sbi | Area=.aid"]
        AOI["AOI Grid (rango = MapInfo.Sight) + SubLayer::CanSee(StealthMatrix)"]
        PVP["Combate Territorial: so_mobile_IsEnemy (Auto + Skill + AoE + AreaBMP + MagicField)"]
        PERM["12 Permisos FieldAttr + ImmortalSec (0x123) + NameHide + ExpLoss"]
        LUA["FieldMap::LuaField (7 hooks: MapLogin, MapLogout, ObjectDied, ItemUse, TutorialStep, ServantSummon, RankingValue)"]
    end

    subgraph NET["Protocolo Oficial NC_MAP (Dept 6) & NC_INSTANCE_DUNGEON (Dept 41)"]
        LOGIN["sp_NC_MAP_LOGINCOMPLETE_CMD -> 0x1827 + 0x1812/0x1818/0x1828 + 0x182B + 0x182C + MapBuff"]
        GATES["NPCRole: Gate | IDGate | ModeIDGate (0xA40C/0xA40D) | RandomGate | MultyLink (0x181F)"]
        DOORS["ShineDoor: 0x1C10 BUILDDOOR + 0x1C11 BRIEFINFO_DOOR + 0x5C06 DOORSTATE"]
        RANK["IndunRank: 0xA417/0xA418 List + 0xA412 Result + WorldService RankingServer"]
    end

    DATA --> FC
    DATA --> MAP
    GATES --> FC
    FC --> CM
    CM --> MAP
    MC --> CM
    MAP --> LOGIN
    MAP --> DOORS
    MAP --> RANK
    GEO --> PVP
    AOI --> PVP
    PERM --> PVP
```

---

## 4. Especificación Exhaustiva por Sub-Fase (`30A` a `30G`)

---

### FASE 30A — Metadatos `FieldAttr` (`0xAD`), Enums PDB, `MapInfo.shn` (`MapFolderName` / `Sight`), Escala `Width`/`Height` y `MobRegen/Instant/`

#### Evidencia Ground-Truth (`re/pdo/Zone.pdb` + `re/XelZone.exe`)
- **`FieldOption::FieldAttr` (`sizeof = 173 / 0xAD`):**
  - `+0x00` `Name3 mapidclient`, `+0x0D` `char[4] subfrom`, `+0x11` `char[4] subto`, `+0x15` `uint8 serial`, `+0x16` `char[32] _mapname`, **`+0x36` `uint8 KingdomQuestMap` (`enum FIELD_MAP_TYPE`: `0..4`)**, `+0x37` `uint32 width`, `+0x3B` `uint32 height`, **`+0x3F` `uint16 immortal_millisec`**, `+0x41` `char[32] script`, `+0x61` `uint8 ItemDropByKilled`, `+0x62..+0x66` `attack {PKer, EnemyGuild, PartyMember, Mob, Summoned}`, `+0x67` `ispkkq`, `+0x68` `isfreepk`, `+0x69` `ispartybattle`, `+0x6A` `NameHide`, `+0x6B` `LinkIn`, `+0x6C` `LinkOut`, `+0x6D` `SystemMap`, `+0x6E` `Name3 regencity`, `+0x7A` `regenloc[4]`, `+0x9A` `regenspots`, `+0x9B..+0xA6` los 12 permisos (`canrestart`, `cantrade`, `byCanMiniHouset`, `byCanItem`, `byCanSkill`, `byCanChat`, `byCanShout`, `byBooth`, `byProduce`, `byCanRide`, `canstoneuse`, `canparty`), `+0xA7` `uint16 explost_atdead_bymob`, `+0xA9` `uint16 explost_atdead_byply`, `+0xAB` `uint8 playersublayer`, `+0xAC` `uint8 checksum`.
- **`MapInfo` (`sizeof = 76 / 0x4C`):** `+0x00 ID`, `+0x02 MapName`, `+0x0E Name`, `+0x2E IsWMLink`, `+0x32 RegenX`, `+0x36 RegenY`, `+0x3A KingdomMap`, **`+0x3B MapFolderName`**, `+0x47 InSide`, **`+0x48 Sight` (`1600..10000`)**.
- **`MapBlockInformationBox::mbib_Load` (`0x0049E940`) + `fm_Init` (`0x00464D50`):** `fm_Init` pasa `MapInfo->MapFolderName` a `mbib_Load`/`mbi_Load`, cubriendo **228/228 mapas** (hoy 35 mapas fallan por usar `MapID` o por case-mismatch como `Wedding`/`wedding` y `Linkfield01`/`LinkField01`).
- **`MapBlockInformation::mbi_Load` (`0x0049E775`):** `mbi_mapxsize = (mbi_blockxsize * 625) / 100` (`WidthTiles * 50 / 8 = WidthTiles * 6.25`), consistente con `WorldToTile = world * 8 / 50`. Hoy `map.go:416` hace `WidthTiles * 100 / 8` (**2x más grande**).

#### Cambios Exactos a Implementar
1. **Crear `pkg/server/zone/map_enums.go`** con todos los enums exactos de `re/pdo/Zone.pdb`:
   - `FIELD_MAP_TYPE`: `FMT_NORMAL=0`, `FMT_KINGDOMQUEST=1`, `FMT_MINIHOUSE=2`, `FMT_INSTANCEDUNGEON=3`, `FMT_TUTORIAL=4`, `FMT_MAX=5`.
   - `ID_LEVEL_TYPE`: `ILT_EASY=0`, `ILT_NORMAL=1`, `ILT_HARD=2`, `ILT_MAX=3`.
   - `ModeIDLvType`: `MIL_EASY=0`, `MIL_NORMAL=1`, `MIL_HARD=2`, `MAX_MODEIDLVTYPE=3`.
   - `InstanceDungeonCategory`: `CATEGORY_CLASSIC=-1`, `CATEGORY_PARTY=0`, `CATEGORY_GUILD=1`, `CATEGORY_INDIVIDUAL=2`, `CATEGORY_RAID=3`.
   - `EnterMapErr`: `ENTER_MAP_ERR_NONE=0`, `ENTER_MAP_ERR_DATA_NULL=1`, `ENTER_MAP_ERR_LEVEL_LIMIT=2`, `ENTER_MAP_ERR_PARTY_LIMIT=3`, `ENTER_MAP_ERR_NEED_PARTY_OR_QUEST=4`, `ENTER_MAP_ERR_NEED_RAID=5`, `ENTER_MAP_ERR_NEED_ITEM=6`.
   - `DoorAction`: `DA_CLOSE=0`, `DA_OPEN=1`, `DA_BREAK=2`.
   - `FM_MarkingError`: `FM_MARKSUCCESS=0`, `FM_MAPNOTEXIST=1`, `FM_OTHERMAP=2`, `FM_BLOCKED=3`.
   - `WarpResult`: `WR_NOBLOCK=0`, `WR_BLOCKED=1`, `WR_TOOLONG=2`.
   - `StateSetType`: `SST_NOT_HERE=0`, `SST_SET_HERE=1`, `MAX_STATESETTYPE=2`.
2. **Restaurar metadatos perdidos en `data/World/Map/FieldList.json` y `pkg/data/field/field.go`:**
   - Recuperar desde `git show 448fdd96~1:data/World/Map/FieldList.json` (sin reintroducir `Job2_TimeG` ni los spots `{0,0}` podados en `b9e87eda`, y preservando los cambios de `Rou` en `860771fc`) los campos `subFrom`, `subTo`, `fieldMapType` (`kq` int `0..4`, mapeado además contra `MapInfo.shn::KingdomMap`, `InstanceDungeon.json`, `TutorialMap.json`, `MHBasic`), `scriptName` (`OX_field` -> `"Map/OXFieldInit"`), `teleport.systemMap`, `usrSubLayer` y `checkSum`.
   - Exponerlos en `field.FieldEntry` (`pkg/data/field/field.go`) manteniendo `IsKQ bool` para retrocompatibilidad y añadiendo `FieldMapType uint8` (`FMT_*`) y helper `IsInstanceDungeon()`, `IsMiniHouse()`, `IsTutorial()`, `IsSystemMap()`.
3. **Crear catálogo estructurado `MapInfoCatalog` en `pkg/server/zone/map_info_catalog.go` (alimentado desde `ds.SHNTables["MapInfo"]`):**
   - Indexación `O(1)` por `strings.ToLower(MapName)` y por `ID` (`uint16`) con los 10 campos de `MapInfo.shn` (`ID`, `MapName`, `Name`, `IsWMLink`, `RegenX`, `RegenY`, `KingdomMap`, `MapFolderName`, `InSide`, `Sight`).
   - Reemplazar la búsqueda lineal `O(N)` de `resolveClientMapID` (`handler.go:2505`) por lookup `O(1)` en `MapInfoCatalog`.
4. **Corregir carga de `BlockInfo`, escala de dimensiones y `Sight` en `pkg/server/zone/map.go` y `pkg/server/zone/aoi.go`:**
   - Separar en `ZoneMap`: `MapID` (identificador único de runtime/instancia) vs `BaseMapID` (clave oficial en `FieldList.json`/`MapInfo.shn`/`NPC`/`MobRegen`).
   - Al construir un `ZoneMap`, resolver `blockKey = mapInfo.MapFolderName` (fallback `BaseMapID`) y buscar case-insensitive en `blockStore` (`GetSHBD`, `GetSHAB`, `GetSBI`, `GetAID`) -> **228/228 mapas con `.shbd` cargado**.
   - Corregir `ZoneMap.Width = shbd.WidthTiles * 50 / 8` y `ZoneMap.Height = shbd.HeightTiles * 50 / 8` (`mbi_Load @ 0x0049E775`).
   - Configurar el rango AOI de `SpatialGrid` / `ZoneMap` con `mapInfo.Sight` (piso `1600`, soportando `2000`, `2400`, `2500`, `3000`, `4000`, `6000`, `10000` según `MapInfo.shn`).
5. **Unificar `MobRegen` (`root` + `Instant/` + `KingdomQuest/`) en `pkg/server/zone/data_store.go` y `map.go`:**
   - Garantizar que `LoadAllData` indexe también los 9 archivos de `data/MobRegen/Instant/*.json` y los 29 de `data/MobRegen/KingdomQuest/*.json`, y que `ZoneMap` cargue spawns por `BaseMapID`.
6. **Tests de cierre (`pkg/server/zone/maps_fase30a_metadata_test.go`):**
   - Verificar `228/228` mapas con `MapInfo` + `.shbd` cargado vía `MapFolderName` (incluyendo `FroTundra`, `BorIce`, `LTower`, `Kas`, `Wedding`, `Linkfield01`, `KDPShipE1`, `SX_Tower01`).
   - Verificar `Width == WidthTiles * 50 / 8`, `Sight` por mapa (`1600..10000`), `FIELD_MAP_TYPE` correcto (`Rou=0`, `KDPrtShip=1`, `MHBasic=2`, `AdlF=3`, `RouT=4`) y carga de los 9 `MobRegen/Instant/*.json`.

---

### FASE 30B — Geometría `BlockInfo`: Separación `.shbd` vs `.shab` LoS, Puertas `.sbi` (`DA_BREAK` + `ShineDoor` `0x1C10`/`0x1C11`) y Áreas `.aid` (`fm_AreaEntry`/`fm_AreaLeave`)

#### Evidencia Ground-Truth (`re/XelZone.exe` + `re/pdo/Zone.pdb`)
- **`MapBlockInformation::mbi_IsAttackBlock` (`0x0049DF00`):**
  - Verifica `[this+0x18]` (`mbi_AttackBlockBuffer`, cargado únicamente desde `.shab`). Si es `NULL` (196 de 204 mapas), **retorna `0` (`false`) inmediatamente**. Solo los 8 mapas con `.shab` (`KDArena`, `KDCake`, `KDHBat1`, `KDWater`, `Leviathan`, `RouTemDn01`, `Tower02`, `UrgDragon`) tienen bloqueo de ataque estático.
  - Hoy `pkg/data/blockinfo/shbd.go:72` hace `IsAttackBlocked -> Bresenham(IsMoveBlocked)` sobre `.shbd`, rompiendo el combate a distancia/skills sobre vallas, puentes, desniveles y bordes de agua en todo el mundo.
- **`MapBlockInformation::mbi_IsMoveBlock` (`0x0049DF70`):** consulta `[this+0x14]` (`mbi_MoveBlockBuffer`, `.shbd`) modificado dinámicamente por `MapDoorArray` (`.sbi`).
- **`MapDoorBlockElement::mdbe_DoorAction` (`0x0049E080`) + `ShineDoor` (`so_door_Build @ 0x0043F7B0`, `so_door_DoorAction @ 0x00550770`):**
  - Soporta `DoorAction`: `DA_CLOSE (0)`, `DA_OPEN (1)` y `DA_BREAK (2)` (`DA_OPEN` y `DA_BREAK` despejan la máscara de colisión de la puerta; `DA_CLOSE` la restaura; actualiza tanto MoveBlock como AttackBlock si la puerta posee layer de ataque).
  - `PROTO_NC_BRIEFINFO_BUILDDOOR_CMD` (`0x1C10`, `48B`): `handle(2) + mobid(2) + coord(9: X(4)+Y(4)+Dir(1)) + doorstate(1) + blockindex(32: Name8) + scale(2)`.
  - `PROTO_NC_BRIEFINFO_DOOR_CMD` (`0x1C11`, `1 + N*48B`): enviado a jugadores al entrar al mapa (`AddPlayer`) con todas las puertas activas del mapa.
  - `PROTO_NC_SCENARIO_DOORSTATE_CMD` (`0x5C06`, `3B`): `door(2) + doorstate(1)`, difundido por `so_door_DoorAction` (`so_AllInMap`).
- **`FieldMap::fm_AreaEntry` (`0x00427E80`) y `FieldMap::fm_AreaLeave` (`0x00509950`):**
  - Evalúan en tiempo real contra `mbi_AreaData` (`.aid`, 34 mapas) si una coordenada `(X, Y)` entró o salió de un área nombrada, disparando triggers de escenario/Lua sin depender de que el cliente envíe `0x6C06`/`0x6C08`.

#### Cambios Exactos a Implementar
1. **Corregir `pkg/data/blockinfo/` (`shbd.go`, `auxiliary.go`, `sbi.go`, `store.go`):**
   - Corregir `SHBD.IsAttackBlocked` / agregar `MapCollisionView` o método en `ZoneMap.IsWorldAttackBlocked(x1, y1, x2, y2)` que:
     - Si el mapa tiene `.shab` (`m.shab != nil`), trace Bresenham sobre `.shab` (`m.shab.IsAttackBlocked(tx, ty)`).
     - Si el mapa **NO** tiene `.shab` (`m.shab == nil`), **NO** consulte `.shbd` (paridad `0x0049DF00`).
     - Consulte siempre puertas cerradas activas (`m.doors.IsDoorAttackBlocked(tx, ty)`) en los 33 mapas con `.sbi`.
   - Añadir soporte completo de `DA_BREAK = 2` en `sbi.go` (`DoorAction` con `DA_CLOSE`, `DA_OPEN`, `DA_BREAK`, y método `IsDoorAttackBlocked` alineado al estado de la puerta).
   - Agregar lookup case-insensitive `O(1)` para `.shab` (`GetSHAB`) igual que `.shbd`/`.sbi`/`.aid` en `store.go`.
2. **Completar entidad `ShineDoor` y sincronización en `pkg/server/zone/map.go` y `instances_lua.go`:**
   - Struct `ZoneDoor` (`Handle`, `MobID`, `X`, `Y`, `Dir`, `State byte`, `BlockIndex string`, `Scale uint16`) registrado en `ZoneMap.doorsByHandle`.
   - En `cDoorBuild`: asignar handle real, marcar `.sbi` según estado inicial, emitir `PROTO_NC_BRIEFINFO_BUILDDOOR_CMD` (`0x1C10`, 48B exactos) a todo el mapa.
   - En `cDoorAction`: aceptar `DA_CLOSE(0)`, `DA_OPEN(1)` y `DA_BREAK(2)`, aplicar `mdbe_DoorAction` sobre `.sbi` y emitir `PROTO_NC_SCENARIO_DOORSTATE_CMD` (`0x5C06`, 3B) a todo el mapa.
   - En `ZoneMap.AddPlayer`: si el mapa tiene `ZoneDoor` activas, enviar `PROTO_NC_BRIEFINFO_DOOR_CMD` (`0x1C11`, 1B count + N×48B) al jugador entrante para que vea puertas ya construidas/abiertas/rotas.
   - Conectar las 6 puertas oficiales (`DoorA0..B2`) de `GuildTournament.json` en `GuildT01..04`.
3. **Evaluación server-side de áreas `.aid` (`fm_AreaEntry` / `fm_AreaLeave`) en `pkg/server/zone/map.go`:**
   - Guardar en `ZonePlayer.ActiveAreas map[string]struct{}` las áreas `.aid` en las que está actualmente el jugador.
   - Al entrar al mapa (`AddPlayer`), moverse (`MovePlayer`/`StopPlayer`) o teletransportarse en el mismo mapa, computar las áreas `.aid` que contienen `(X, Y)` y disparar los callbacks Lua/escenario para áreas nuevas (`AreaEntry`) y abandonadas (`AreaLeave`).
4. **Verificar `fm_FindBlockLocation` (`0x004630F0`) y `fm_IsStraightPath` (`0x004636E0`):**
   - Asegurar que `Dash`/`Jump`/`Knockback`/`MobMove` usen `IsWorldMoveBlocked` (`.shbd` + `.sbi`) y nunca se bloqueen falsamente por `.shab` ni atraviesen puertas cerradas `.sbi`.
5. **Tests de cierre (`pkg/server/zone/maps_fase30b_blockinfo_doors_aid_test.go`):**
   - Validar que en un mapa sin `.shab` (ej. `Rou`, `Fbattle01`, `Eld`) `IsWorldAttackBlocked` retorne `false` sobre un tile bloqueado en `.shbd`, mientras que en `UrgDragon`/`Tower02`/`KDArena` (con `.shab`) retorne `true` en tiles `.shab` y `false` en tiles abiertos.
   - Validar ciclo `cDoorBuild` (`0x1C10`, 48B) -> `AddPlayer` (`0x1C11`) -> `DA_CLOSE` bloquea paso/ataque -> `DA_OPEN`/`DA_BREAK` (`0x5C06`, 3B) libera paso/ataque.
   - Validar transición `.aid` server-side (`AreaEntry` al entrar, `AreaLeave` al salir).

---

### FASE 30C — Fix Crítico de PK / Free Battle Zones / Abyss PvP, Paquetes `NC_MAP` en Login, `so_mobile_IsEnemy` 1:1, `ImmortalSec`, `NameHide`, `ExpLoss` y `SubLayer`

#### Evidencia Ground-Truth (`re/XelZone.exe` + `re/pdo/Zone.pdb`)
1. **Emisión exacta de paquetes de modo de mapa en `sp_NC_MAP_LOGINCOMPLETE_CMD` (`0x00443390..0x00444930`):**
   - **`0x004435CE` / `0x00443616`:** Si `FieldAttr+0x6A` (`NameHide != 0`) -> ocultar identidad (`bic_HideMyIdentity @ 0x0043C180`).
   - **`0x00443721..0x00443786`:** Asignar `SubLayer`: `FieldAttr+0xAB` (`playersublayer`), sobrescrito a capa `3` (`AdminHide`) si AbState `0x120`, o capa `2` (`Observer`) si AbState `0x121`.
   - **`0x0044389C..0x004438DC`:** Leer `FieldAttr+0x3F` (`immortal_millisec`: `5000`/`7000`/`10000` ms) -> si `> 0`, aplicar AbState `0x123` (`291`, inmunidad temporal al cambiar de mapa).
   - **`0x0054AA20` (`so_ply_SendFieldAttribute`):** Enviar **`PROTO_NC_MAP_FIELD_ATTRIBUTE_CMD` (`0x1827`, 6B wire = 2B op + 4B `uint32(FIELD_MAP_TYPE)`)**.
   - **`0x004440C9..0x00444109` (Bloque crítico PvP/PK):**
     - Si `so_IsTeamPVPKQ()` -> enviar **`PROTO_NC_MAP_KQTEAMBATTLEZONE_ON_CMD` (`0x1828`, 0B payload)**.
     - Si `FieldMap+0x54` (`fm_PKField != 0`, inicializado en `fm_Init @ 0x00464F80` desde `FieldAttr+0x68` `isfreepk` o activado dinámicamente por `cSetFreeBattle @ 0x005EBFE0` / `&SetPVP @ 0x00420230`) -> enviar **`PROTO_NC_MAP_FREEPKZONE_ON_CMD` (`0x1812`, 0B payload)**.
     - Si `FieldAttr+0x69` (`ispartybattle != 0`: **`Fbattle01..04` y los 11 mapas Abyss `AlDn02`, `ArkDn02`, `CemDn02`, `ElfDn02`, `FireDn02`, `ForDn02`, `GblDn02`, `PriDn02`, `PsyInDn02`, `SwaDn02`, `ValDn02`**) -> enviar **`PROTO_NC_MAP_PARTYBATTLEZONE_ON_CMD` (`0x1818`, 0B payload)**.
   - **`0x005616F0` (`so_ply_SendCanUseReviveItem`):** Enviar **`PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD` (`0x182B`, 1B `bCanUseReviveItem`)**.
   - **`0x004447CA..0x00444824`:** Si `FieldMap.eIndunLevel < ILT_MAX (3)` -> enviar **`PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD` (`0x182C`, 4B `uint32(eIndunLevel)`)**.
2. **Evaluación oficial de hostilidad `ShinePlayer::so_mobile_IsEnemy` (`0x00430570`) y `TargetAnalyser_Player::ta_enemy` (`0x00591DA0`):**
   - Rechaza si `target == self`, `attacker` o `target` están muertos/sin mapa, o si `!so_SubLayer_CanAttack(attacker, target)` (`0x0049ACB0`).
   - Resuelve propietario si `target` es mascota/invocación.
   - Si `target` es jugador:
     1. Inmunidad de entrada al mapa (`AbState 0x123` en objetivo -> no atacable; si el atacante tiene `0x123`, atacar la cancela anticipadamente).
     2. Duelo activo mutuo (`attacker.DuelOpponent == target`) -> `true`.
     3. **`FieldMap.FreePKActive` (`fm_PKField`, `FieldAttr.Combat.IsFreePk` o `cSetFreeBattle`)** -> `true` (en `KDHBat1` o mapas con `&SetPVP`/`cSetFreeBattle(field, 1)`).
     4. **`IsTeamPVPKQ`** (`MapInfo.KingdomMap == 4` / KQ PvP por equipos) + `so_smo_TargetIsEnemyKQTeam` -> `true`.
     5. **`FieldAttr.Combat.IsPartyBattle`** (**Free Battle Zones `Fbattle01..04` y los 11 mapas Abyss!**): si atacante NO tiene party (`PartyID == 0`) **O** `attacker.PartyID != target.PartyID` -> **`true`**! (Miembros de la misma party son aliados -> `false`).
     6. **Guild War (`IsGuildEnemy`)** (si `FieldAttr.Combat.EnemyGuild != 0`) -> `true`.
     7. **Guild Tournament (`fm_GuildTournamentEnemy`)** -> `true` entre `GuildA` y `GuildB`.
     8. **PKer (`FieldAttr.Combat.PKer`)** -> según bandera PKer.
     9. En cualquier otro caso (ciudades/mapas PvE normales) -> **`false`** (evita PvP ilegal por paquetes spoofeados).
3. **Fórmulas oficiales de `ExpLoss` al morir (`0x0042E030` / `0x0042E130`):**
   - `sp_LostExpWhenKilledByMob` (`0x0042E030`): `loss = ((nextLvExp - curLvExp) / 100) * uint64(FieldAttr.ExpLoss.ByMonster) / 1000` (clamp al piso del nivel actual).
   - `sp_LostExpWhenKilledByPlayerInPKField` (`0x0042E130`): análogo usando `FieldAttr.ExpLoss.ByPlayer` (activo en los 9 mapas Abyss con `byPlayer = 1000`).

#### Cambios Exactos a Implementar
1. **Sincronización de zona PvP/PK y atributos en `handleClientReady` (`pkg/server/zone/handler.go`) y `cSetFreeBattle` / `&SetPVP`:**
   - Emitir en orden oficial en `handleClientReady` (`sp_NC_MAP_LOGINCOMPLETE_CMD`):
     1. Aplicar `SubLayer` inicial (`FieldAttr.UsrSubLayer` / `0x120` GM Hide / `0x121` GT Observer).
     2. Aplicar `ImmortalSec` (AbState `0x123` = `291` con duración `FieldAttr.ImmortalSec` ms si `> 0`).
     3. Enviar `PROTO_NC_MAP_FIELD_ATTRIBUTE_CMD` (`0x1827`, 4B `FieldMapType`).
     4. Enviar `PROTO_NC_MAP_KQTEAMBATTLEZONE_ON_CMD` (`0x1828`), `PROTO_NC_MAP_FREEPKZONE_ON_CMD` (`0x1812`) y/o `PROTO_NC_MAP_PARTYBATTLEZONE_ON_CMD` (`0x1818`).
     5. Enviar `PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD` (`0x182B`, 1B).
     6. Si es instancia con dificultad válida (`eIndunLevel < 3`), enviar `PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD` (`0x182C`, 4B).
   - En `ZoneMap`: agregar `FreePKActive bool` (inicializado desde `FieldEntry.Combat.IsFreePk`) y `CanUseReviveItem bool` (default `true`, mutable por `cSetCanUseReviveItem`).
   - En `cSetFreeBattle` (`pkg/script/lua/apis.go` + `ZoneWorldBridge`) y comando GM `&SetPVP`: actualizar `zMap.FreePKActive` y difundir `PROTO_NC_MAP_FREEPKZONE_ON_CMD` (`0x1812`) u `OFF` (`0x1813`) a todo el mapa.
   - En `cSetCanUseReviveItem`: actualizar `zMap.CanUseReviveItem` y difundir `PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD` (`0x182B`) a todo el mapa (y validar `zMap.CanUseReviveItem` al usar ítem de resurrección `0x2035`/`NC_ITEM_REVIVEITEMUSE_CMD`).
2. **Crear `pkg/server/zone/pvp_hostility.go` portando 1:1 `ShinePlayer::so_mobile_IsEnemy` (`0x00430570`) y `so_SubLayer_CanSee`/`CanAttack`:**
   - Implementar `CanAttackPlayer(attacker, target *ZonePlayer, zMap *ZoneMap) bool` y `IsEnemyPlayer(attacker, target *ZonePlayer, zMap *ZoneMap) bool` siguiendo exactamente las 9 reglas verificadas arriba.
   - Cablearlo en:
     - **Auto-ataque PvP (`combat.go`):** verificar `CanAttackPlayer` antes de aplicar daño y cancelar AbState `0x123` del atacante al iniciar ataque.
     - **Skills single-target contra jugador (`combat.go` / `skill_blast.go`):** validar `CanAttackPlayer` para skills ofensivas (y aliado `IsAllyPlayer` para heals/buffs).
     - **Skills AoE (`skill_blast.go`):** agregar `selectAoEEnemyPlayers(attacker, zMap, cx, cy, radius, maxTargets)` junto a `selectAoEMonsters` y despachar daño/AbStates PvP mediante `roe_engine.go` + `NC_BAT_SKILLDAMAGE` / `NC_SKILL_SKILLBLAST`.
     - **Skills de área geométrica (`skill_area.go` + `AreaBMP`):** evaluar también jugadores enemigos dentro de la máscara BMP.
     - **Campos mágicos (`magic_field.go`):** en cada tick de `ShineMagicField`, aplicar daño/debuffs a jugadores enemigos (`CanAttackPlayer`) además de monstruos.
     - **SubAbStates de área (`abstate_actors_special.go`):** `SAA_AREADAMAGE` (`0x245A`) y `SAA_BOMB` deben alcanzar jugadores enemigos en mapas PvP/FreeBattle.
3. **`SubLayer` (`StealthMatrix.json` / `SubLayerInteract.txt`) en `pkg/server/zone/aoi.go`, `map.go` y `character.go`:**
   - Agregar `SubLayer byte` (`0=Base`, `1=Hide`, `2=Observer`, `3=AdminHide`, etc., alineado con `StealthMatrix.json`) y `LayerMain uint32` (`SubLayer::Layer`, 8B) en `ZonePlayer` y `ZoneMonster`.
   - Filtrar envío de `BRIEFINFO` y broadcasts AOI con `so_SubLayer_CanSee(viewer, target)` usando `MiscStore.CanSee(viewerLayer, targetLayer)`.
   - Cablear `cMoveLayer` y `cMobRegen_XY_Layer` (usados por `Tutorial/Tutorial.lua`) para aislar entidades por capa real.
4. **`ExpLoss`, `NameHide` y `ItemDropByKilled` (`stats_pvp.go`, `combat.go`, `briefinfo`):**
   - Aplicar `sp_LostExpWhenKilledByMob` y `sp_LostExpWhenKilledByPlayerInPKField` según `FieldAttr.ExpLoss.ByMonster` / `ByPlayer` (respetando protecciones de ítems/scrolls).
   - Aplicar `NameHide` (`FieldAttr.Combat.NameHide`) ocultando nombre/gremio en `BRIEFINFO` si activo.
   - Aplicar regla `ItemDropByKilled` (`FieldAttr.Combat.ItemDropByKilled`).
5. **Tests de cierre (`pkg/server/zone/maps_fase30c_pk_pvp_sublayer_test.go`):**
   - Verificar que al entrar a `Fbattle01` y `ValDn02`, `handleClientReady` emite exactamente `0x1827`, `0x1818` (`PARTYBATTLEZONE_ON`), `0x182B` y aplica AbState `0x123` (`5000ms`).
   - Verificar que al entrar a `KDHBat1`, emite `0x1812` (`FREEPKZONE_ON`), y que `cSetFreeBattle(field, 1/0)` emite `0x1812`/`0x1813`.
   - Verificar combate real en `Fbattle01`: 2 jugadores sin party se hacen daño por auto-ataque, skill single-target, skill AoE y `ShineMagicField`; 2 jugadores en la **misma party** NO se hacen daño; en `Rou` (town) ningún jugador puede dañar a otro fuera de duelo/war.
   - Verificar `SubLayer` (`Base` no ve ni ataca `AdminHide`/`Observer`), `ExpLoss` PvE y PK en `ValDn02` (`byPlayer=1000`).

---

### FASE 30D — Cumplimiento de los 12 Permisos de `FieldAttr`, `WingSave`/`WingFly`, `TownPortal`, `MapLinkScroll`, `RandomGate` y `ToNormalCoord`

#### Evidencia Ground-Truth (`re/XelZone.exe` + `FieldList.json`)
- **Permisos no aplicados hoy en `FieldList.json`:**
  - `!canRestart` (`46` mapas: instancias, GT, KQ), `!canTrade` (`46` mapas: `Fbattle01..04`, Abyss, KQ, instancias), `!canMiniHouse` (`11` mapas: `EldPri`, `GBHouse`, `Job*`, `KDArena`), `!canItem` (`2` mapas: `EldPri`, `KDSoccer_W`), `!canSkill` (`6` mapas, ya activo), `!chat` (`0`), `!shout` (`13` mapas: Abyss, `EldPri`, etc.), `!canBooth` (`62` mapas: dungeons, `Fbattle`, Abyss), `!canProduce` (`2`: `KDSoccer_W`, `Wedding`), `!canRide` (`54` mapas: dungeons, Abyss, bosses), `!canStone` (`2`: `KDHero`, `KDSoccer_W`), `!canParty` (`14`: `GuildT01..04`, `Job*`, etc.), `!teleport.linkIn` (`88`), `!teleport.linkOut` (`78`).
- **`sp_NC_MAP_WING_SAVE_REQ` (`0x00589C80`) / `sp_NC_MAP_WING_FLY_REQ` (`0x00589F00`):** guardan y teletransportan usando coordenadas guardadas del ítem Wing/slot `where`, validando `LinkIn`/`LinkOut` y estado de personaje (bitmask `0x46`). Hoy `handleWingFly` (`handler.go:2924`) teletransporta a `player.Char.TownName` (mapa actual!).
- **`sp_NC_MAP_TOWNPORTAL_REQ` (`0x0049FE70`):** valida dueño del portal abierto (`0x0049FFA3`), `TP_GroupNo`, `MinLevel`, `LinkOut` del mapa actual y `canEnterField` del destino.
- **`NPCRole_RandomMulti_Portal::nrb_Role` (`0x004C3850`):** para los 5 NPCs con rol `RandomGate` (`GB_Touter`), elige un destino aleatorio de los links asociados en `LinkTable.json` (`GBHouse01..05`).
- **`sp_NC_MAP_TONORMALCOORD_CMD` (`0x005522A0`):** tras desatascar al jugador de un tile bloqueado, notifica la nueva coordenada válida al cliente (`MOVEFAIL` + `syncMoveAOI`).

#### Cambios Exactos a Implementar
1. **Crear helper centralizado `pkg/server/zone/map_permissions.go`** y cablear los **12 permisos** de `FieldAttr` (más `LinkIn`/`LinkOut`) en sus handlers exactos (respetando bypass GM solo donde `XelZone.exe` lo contempla):
   - `CanTrade` -> `handleSafeTradeProposeReq` / `handleSafeTradeAcceptReq`.
   - `CanBooth` -> `handleBoothOpenReq` (los 62 mapas donde no se permite tienda).
   - `CanRide` -> `handleMoverRideReq` / item mount use (los 54 mapas donde no se permite montura).
   - `CanMiniHouse` -> `handleMiniHouseBuildReq` (los 11 mapas bloqueados).
   - `CanProduce` -> `handleProduceStartReq` / crafting (`KDSoccer_W`, `Wedding`).
   - `CanStone` -> `handleSoulStone*` (`KDHero`, `KDSoccer_W`).
   - `CanItem` -> `handleItemUseReq` (`EldPri`, `KDSoccer_W`).
   - `CanParty` -> `WorldService` / `Zone` party invite/join (`GuildT01..04`, `Job*`).
   - `Chat` / `Shout` -> `handleNormalChat` / `WorldService` shout (los 13 mapas sin shout).
   - `CanRestart` -> `handleCharRevive*` (restricción de "Revivir en el lugar" / restart en los 46 mapas).
   - `Teleport.LinkOut` -> `RecallCoord` scrolls, `WingFly`, `TownPortal`, `MapLinkScroll` y skills de recall.
2. **Corregir `handleWingSave` (`0x1814`), `handleWingFly` (`0x1816`) y `handleTownPortal` (`0x181A`) en `pkg/server/zone/handler.go`:**
   - Guardar en `ZonePlayer.SavedWingLocations map[byte]WingLocation` (`MapID`, `X`, `Y`) al recibir `0x1814` (validando `!LinkIn`/`!LinkOut`/`SystemMap` -> no permitir guardar dentro de instancias/KQ/Abyss) y consumirlo en `0x1816` respetando el índice `where` y coordenadas exactas guardadas.
   - En `handleTownPortal`: validar que el jugador tenga un TownPortal activo (o ítem/grupo `TP_GroupNo` válido), `MinLevel`, `LinkOut` del mapa actual y `canEnterField` del destino.
3. **Corregir `handleMapLinkScrollReq` (`pkg/server/zone/items_use_utilities.go:749`):**
   - Leer requisitos de nivel desde `FieldLvCondition.shn` (no columnas `LvFrom`/`LvTo` inexistentes en `MapInfo.shn`), validar `LinkOut` del mapa actual y `LinkIn` del destino.
4. **Implementar `NPCRole_RandomMulti_Portal` (`RandomGate`) y corregir `handleToNormalCoord` (`0x181C`):**
   - En `handleNPCClick`: cuando `npc.Role == "RandomGate"`, recolectar los destinos configurados para el prefijo/arg en `LinkTable.json` y seleccionar uno uniformemente al azar antes de `WarpPlayer`.
   - En `handleToNormalCoord`: emitir `PROTO_NC_ACT_MOVEFAIL_CMD` + `syncMoveAOI` cuando se reubique al jugador.
5. **Tests de cierre (`pkg/server/zone/maps_fase30d_permissions_teleports_test.go`):**
   - Probar rechazo en cada uno de los 12 permisos en mapas reales (`Fbattle01` rechaza Trade y Booth, `AlDn02` rechaza Ride y Shout, `EldPri` rechaza Item/Skill/MiniHouse, `GuildT01` rechaza Party/Restart, etc.).
   - Probar ciclo `WingSave(slot)` -> warp a otro mapa -> `WingFly(slot)` vuelve exactamente al mapa y `(X, Y)` guardados; rechazo en mapa `!LinkOut`.
   - Probar `RandomGate`, `TownPortal` (`TP_GroupNo` + `MinLevel`) y `ToNormalCoord` con emisión `MOVEFAIL`.

---

### FASE 30E — Motor Completo de Instance Dungeons (`MapClusterManager`), `IDGate`/`ModeIDGate`, `fc_CanEnterIndun`, `MapBuff`, `MobRegen/Instant`, `IndunRank` y Clústeres (`TutorialMap`/`JobDungeon`/`GT`/`Wedding`)

#### Evidencia Ground-Truth (`re/XelZone.exe` + `re/pdo/Zone.pdb`)
- **`MapClusterManager::MapCluster` (`sizeof = 40980 / 0xA014`):**
  - `mc_MapIndex` (`Name3`), `mc_Map[512]` (`InstanceMap`, `sizeof = 80 / 0x50` cada slot), `mc_MapNumber`, `mc_Pointer`.
  - **`InstanceMap` (`sizeof = 80`):** `+0x00 FieldMap*`, `+0x04 RegisterNumber`, `+0x08 IsTimerSet`, `+0x09 IsDelayTimerSet`, `+0x0C TimeToDestroy`, `+0x14 EmptytoMsgDelay`, `+0x1C bIsLimitTime`, `+0x20 LimitExpirationTime`, `+0x28 bIsFailDelayTime`, `+0x2C FailDelayTime`, `+0x34 bIsLimitTimeWarning`, `+0x38 LimitExpirationTimeWarningLevel_1`, `+0x40 LimitExpirationTimeWarningLevel_2`, `+0x48 Category (PARTY/GUILD/INDIVIDUAL/RAID)`, `+0x4C eIndunLevel (EASY/NORMAL/HARD)`.
- **Funciones verificadas en `re/XelZone.exe`:**
  - `FieldContainer::fc_CanEnterIndun` (`0x004624D0`) + `fc_EnterMapErrMsg` (`0x004626E0`): valida en orden exacto:
    1. Nivel en `FieldLvCondition.shn` por `(MapIDClient, ModeIDLv)` -> `ENTER_MAP_ERR_LEVEL_LIMIT (2)`.
    2. `EntranceType` (`0/1/2` = Party, `3` = Raid, `4` = Party o Raid) y flags `Guild`/`Individual` -> determina `(Category, RegisterNumber)` o retorna `ENTER_MAP_ERR_PARTY_LIMIT (3)` / `ENTER_MAP_ERR_NEED_RAID (5)`.
    3. `NeedQuest != 0`: verifica que el jugador tenga la misión activa -> `ENTER_MAP_ERR_NEED_PARTY_OR_QUEST (4)`.
    4. `NeedItem != "-"`: verifica stock `>= Consume` (y consume `Consume` unidades al confirmar entrada) -> `ENTER_MAP_ERR_NEED_ITEM (6)`.
    5. `MaxUseCount`: validado en `cm_PlayerinToInstanceDungeon` (`0x00486D80`, `@ 0x00486E5D`) contra cantidad de jugadores en la instancia.
  - `NPCRole_ID_Portal::nrb_Role` (`0x004C33F0`): para los **11 `IDGate`**, ejecuta `fc_CanEnterIndun` directamente y entra/crea la instancia compartida por `(Category, RegisterNumber, ModeIDLv)` usando coordenadas de `LinkTable.json`.
  - `NPCRole_Mode_ID_Portal::nrb_Role` (`0x004C35D0`): para los **4 `ModeIDGate`**, envía `PROTO_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_REQ` (`0xA40C`, `15B + N*4B`: `nNPCHandle(2) + sMapIndex(12) + nMenuCount(1) + eLevelType[N](4*N)`).
  - `sp_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_ACK` (`0x00485810`): valida `sp_GetModeIDWaitState`, `!sp_IsInTrade`, `sma_IsReady`, `nNPCHandle` válido y distancia al NPC (`so_DistanceSquar`), `eLevelType < ILT_MAX`, busca `InstanceDungeonInfo` por `(NPC.Argument, eLevelType)`, ejecuta `fc_CanEnterIndun`, y realiza `cm_PlayerinToInstanceDungeon` con coordenadas de `LinkTable.json`.
  - `MapCluster::mc_Routine` (`0x004868D0`): verifica en cada tick:
    - Instancia vacía (`!fm_Exist`) -> arranca `TimeToDestroy` y envía `0xA401` (`EMPTY_DUNGEON_CMD`) / al reingresar alguien envía `0xA403` (`RESET_COUNTDOWN_CMD`).
    - Advertencias de tiempo límite (`LimitTimeMessageFirst` a 5 min, `LimitTimeMessageSecond` a 1 min vía broadcast al mapa).
    - Expiración de `LimitTime` -> `mc_MissoionFailInstance("DungeonTimeout")` + `FailDelayTime` -> `mc_DeleteInstanceDungeon` (`0x00486710`: `fm_KickAll` hacia `FieldAttr.Respawn.City` + `Spots[0]`, `fm_DropFilm`, `fm_ClearObject`, libera slot y elimina del `MapManager`).
  - `sp_NC_INSTANCE_DUNGEON_RANK_LIST_REQ` (`0x00564DB0`) -> `sp_SendIndunList` (`0x00564830`) -> envía `PROTO_NC_INSTANCE_DUNGEON_RANK_LIST_ACK` (`0xA418`, `nMapCount(2) + N * SHINE_INDUN_INFO(13B)`).
  - `cIndunRankResult` (`0x005EE4D0`) -> envía `PROTO_NC_INSTANCE_DUNGEON_RANK_RESULT_CMD` (`0xA412`, `PlayTime H/M/S(3) + nRankCount(2) + N * SHINE_INDUN_RANK_CLIENT(48B: CharID(20) + Class(1) + pad(3) + DamageDealt(8) + DamageTaken(8) + HealingDone(8))`).
  - `ClusterManager::cm_AddTutorialMapCluster` (`0x004A0860`): pool dinámico de `RouT` con límite `TutorialMap.MaxChr = 100` y script `Tutorial/Tutorial.lua`.

#### Cambios Exactos a Implementar
1. **Crear `pkg/server/zone/instance_cluster.go` (port 1:1 de `MapClusterManager::ClusterManager` y `MapCluster`):**
   - Implementar `ClusterManager`, `MapCluster` y `InstanceSlot` con clave `(BaseMapID, Category, RegisterNumber, LevelType)`.
   - Métodos oficiales: `FindExistByRegNum`, `FindEmptySlot`, `ChangeCategory`, `PlayerInToInstanceDungeon`, `DeleteInstanceDungeon`, `GetLimitTime`, `ResetCountdown`, `RoutineTick` (conectado al loop de 1s de `ZoneServer`).
   - Implementar `CanEnterIndun(player, info) (EnterMapErr, uint32, InstanceDungeonCategory)` y `SendEnterMapErrMsg(player, err, info)` portando 1:1 `0x004624D0` y `0x004626E0`.
2. **Corregir despacho de `IDGate` y `ModeIDGate` en `pkg/server/zone/handler.go` e `instances_lua.go`:**
   - En `handleNPCClick`:
     - Si `npc.Role == "IDGate"`: invocar `h.handleIDGateClick(player, npc)` -> buscar `InstanceDungeonInfo` por `npc.RoleArg`, validar `CanEnterIndun`, consumir `NeedItem` si corresponde, crear/unir vía `ClusterManager`, warpear a coordenadas exactas de `LinkTable.json`.
     - Si `npc.Role == "ModeIDGate"`: invocar `h.handleModeIDGateClick(player, npc)` -> recopilar los niveles (`ModeIDLv`) definidos en `InstanceDungeon.json` para `npc.RoleArg`, marcar `player.ModeIDWaitState = true` y `player.PendingIndunNPCHandle = npc.Handle`, y enviar `PROTO_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_REQ` (`0xA40C`).
   - Reescribir `handleInstanceDungeonLevelSelectMenuAck` (`0xA40D`) en `instances_lua.go`: validar `nNPCHandle`, distancia al NPC, `ModeIDWaitState`, `!InTrade`, resolver `InstanceDungeonInfo` exacto para `(npc.RoleArg, eLevelType)`, validar `CanEnterIndun`, consumir `NeedItem`, obtener/crear instancia compartida por Party/Raid/Guild/Individual en `ClusterManager` y warpear a coordenadas exactas de `LinkTable.json` (eliminando el hardcode `(1000, 1000)` y el bug de seleccionar el primer dungeon de la lista!).
3. **Corregir `CreateInstanceMap` y persistencia segura en DB (`pkg/server/zone/map.go` y `handler.go`):**
   - `CreateInstanceMap(instanceKey, baseMapID, modeIDLv, scriptPath)` mantiene `zMap.MapID = instanceKey`, `zMap.BaseMapID = baseMapID`, `zMap.IndunLevel = modeIDLv`, carga NPCs/gates desde `npcStore.GetNPCs(baseMapID)`, carga spawns desde `MobRegen/Instant/<baseMapID>.json` (o `MobRegen/<baseMapID>.json`), carga `BlockInfo` vía `MapInfo[baseMapID].MapFolderName`, y aplica `MapBuff.shn` con `modeIDLv` real (`ApplyMapBuffsOnMapEnter(p, zMap, zMap.BaseMapID, uint32(zMap.IndunLevel))`).
   - En `WarpPlayer` y `tick30s` (`CHARSAVE`): si `player.CurrentMap` es instancia (`FMT_INSTANCEDUNGEON`, `FMT_KINGDOMQUEST`, `FMT_TUTORIAL` o `SystemMap`), **NO sobrescribir `tCharacter.TownName` con la clave efímera de instancia**; persistir la posición de retorno (`PreInstanceReturnMap/X/Y` o `FieldAttr.Respawn.City` + `Spots[0]`). Al loguear un personaje cuya instancia ya no existe, aplicar `sp_EscapeFromEmptyID` (`0x00440910`) devolviéndolo a `RegenCity`.
   - En `fm_KickAll` / expiración de instancia: expulsar a todos los jugadores hacia `FieldAttr.Respawn.City` + `Respawn.Spots[0]` (eliminando `"Rou", 1000, 1000`), detener/cerrar VM Lua y eliminar la instancia de `mm.maps` (cero leak de RAM).
4. **Completar Ranking de Instancias (`0xA412`, `0xA417`/`0xA418`, `0xA41B..0xA425`) y Clústeres Especiales:**
   - Llevar contadores por jugador dentro de la instancia (`IndunDamageDealt`, `IndunDamageTaken`, `IndunHealingDone` actualizados en `roe_engine.go` y heals) y emitir `PROTO_NC_INSTANCE_DUNGEON_RANK_RESULT_CMD` (`0xA412`) exacto desde `cIndunRankResult`.
   - Arreglar `handleInstanceDungeonRankListReq` (`0xA417`) para devolver `SHINE_INDUN_INFO` (13B × N) de todas las entradas de `InstanceDungeon.json` (`sp_SendIndunList @ 0x00564830`).
   - Implementar `TutorialMapCluster` (`RouT`, `MaxChr=100`, script `Tutorial/Tutorial.lua`) y soporte de instancias `JobDungeon` (`Promote/*`).
   - Conectar `smfm_DeleteInstanceDungeon` (`0x0050F370`) cuando el líder solicita reiniciar/borrar la instancia.
5. **Tests de cierre (`pkg/server/zone/maps_fase30e_instances_cluster_test.go`):**
   - Probar que 2 jugadores en la misma Party al clickear un `IDGate` o elegir dificultad en un `ModeIDGate` (`0xA40C` -> `0xA40D`) aterrizan en **el mismo `ZoneMap` instanciado**, en las coordenadas de `LinkTable.json`, con los NPCs internos y `MobRegen/Instant/` cargados, recibiendo `0x182C` (`INDUN_LEVEL_VIEW`) y el buff de `MapBuff.shn` (`ModeIDLv=1`).
   - Probar las 5 validaciones de `fc_CanEnterIndun` (nivel, party/raid, quest, item+consumo, `MaxUseCount`).
   - Probar que `CHARSAVE` dentro de una instancia NO corrompe `TownName` con la clave efímera, y que `mc_Routine` envía warnings, expulsa a `RegenCity` y libera la instancia de `mm.maps`.

---

### FASE 30F — Hooks Completos `FieldMap::LuaField` (7 Callbacks), Scripts de Mapa (`Map/`/`Promote/`/`Tutorial/`/`Wedding/`), Multi-Nodo S2S (`WorldService`) y `NpcSchedule`

#### Evidencia Ground-Truth (`re/pdo/Zone.pdb` + `re/pdo/WorldManager.pdb`)
- **`FieldMap::LuaField` (`sizeof = 200`):**
  - `+0x00` `LuaScriptScenario* LuaScript`
  - `+0x04` `PlyMapLogin` *(ya existe)*
  - `+0x20` **`PlyItemUse`** *(faltante)*
  - `+0x3C` **`TutorialStep`** *(faltante)*
  - `+0x58` **`PlyMapLogout`** *(faltante)*
  - `+0x74` **`ObjectDied`** *(faltante)*
  - `+0x90` **`ServantSummon`** *(faltante)*
  - `+0xAC` **`RankingValue`** *(faltante)*
- **`WorldManager.pdb` (S2S de Mapas e Instancias):**
  - `fc_NC_MAP_REGIST_CMD` (`0x180F`), `fc_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD` (`0xA419`), `fc_NC_MAP_LINKSTART_CMD` (`0x180B`), `fc_NC_MAP_LINKEND_CMD` (`0x180C`), `fc_NC_MAP_LINKRESERVE_REQ` (`0x180D`), `fc_NC_INSTANCE_DUNGEON_LEVEL_SELECT_CHECK_REQ`/`ECHO_ACK` (`0xA408..0xA40B`), `fc_NC_INSTANCE_DUNGEON_LEVEL_SELECT_JOIN_REQ`/`ECHO_ACK` (`0xA40E..0xA411`), `fc_NC_INSTANCE_DUNGEON_EMPTY_DUNGEON_CMD` (`0xA401`), `fc_NC_INSTANCE_DUNGEON_RESET_COUNTDOWN_CMD` (`0xA403`), `RankingServer` (`0xA413..0xA425`).

#### Cambios Exactos a Implementar
1. **Cablear los 7 callbacks de `FieldMap::LuaField` en `pkg/server/zone/instances_lua.go`, `map.go`, `combat.go` y `handler.go`:**
   - Registrar en `cFieldScriptFunc` los nombres oficiales (`MapLogin`, `MapLogout`, `ObjectDied`, `ItemUse`, `TutorialStep`, `ServantSummon`, `RankingValue` — con aliases case-insensitive si algún script usa variante).
   - Disparar `PlyMapLogout` en `ZoneMap.RemovePlayer`, `ObjectDied` al morir un jugador o monstruo en el mapa, `PlyItemUse` al usar ítem dentro de mapa con script, `TutorialStep` en avance de tutorial, `ServantSummon` al invocar esbirros y `RankingValue` al solicitar puntuación de instancia.
2. **Arranque de scripts de campo (`FieldAttr.ScriptName`) en mapas no-instancia:**
   - Soportar carga del script declarado en `FieldList.json::scriptName` (ej. `OX_field` -> `data/LuaScript/Map/OXField.lua`, y `Monkey.lua` / `Wedding.lua` al activar evento).
   - Auditar las `91` C-APIs invocadas por `data/LuaScript/ID/`, `Promote/` y `Tutorial/` contra `pkg/script/lua/apis.go` y completar cualquier binding faltante o stub no conectado a `ZoneMap` (en especial `cSetFreeBattle`, `cSetCanUseReviveItem`, `cDoorBuild`, `cDoorAction`, `cGroupRegenInstance`, `cIndunRankResult`, `cMoveLayer`, `cMobRegen_XY_Layer`, `cLinkToAll`, `cDropFilm`).
3. **Alinear S2S `Zone <-> World` y `RankingServer` en `pkg/server/world/s2s_coordinator.go` y `pkg/server/zone/s2s_wms.go`:**
   - Registrar mapas e instancias disponibles en World (`0x180F` / `0xA419`) y rutear `LEVEL_SELECT_CHECK`/`JOIN` en despliegues multi-nodo.
   - Conectar pestañas de Ranking de Instancias en `WorldService` (`0xA41B` DamageDealt, `0xA41C` DamageTaken, `0xA41D` HealingDone, `0xA41E` MyRank -> `0xA421..0xA424`) usando los SPs/tablas de ranking existentes.
4. **Soporte estructural para `NpcSchedule.shn` y verificación de `MapLinkPoint.shn` / `MapWayPoint.shn`:**
   - Añadir scheduler ligero para `NpcSchedule.shn` (actualmente `0` filas; si se añaden filas futuras, programa spawn/despawn automático por `NS_Year..NS_LifeHour`).
   - Confirmar en test que `MapLinkPoint.shn` (`16.851` filas) y `MapWayPoint.shn` (`15.795` filas) forman parte del catálogo/checksums sin lecturas redundantes.
5. **Tests de cierre (`pkg/server/zone/maps_fase30f_luafield_s2s_test.go`):**
   - Verificar disparo de los 7 callbacks de `LuaField` (`MapLogin`, `MapLogout`, `ObjectDied`, `ItemUse`, `TutorialStep`, `ServantSummon`, `RankingValue`) y ejecución real de un script representativo de `ID/`, `Promote/`, `Tutorial/` y `Map/OXField.lua`.
   - Verificar registro S2S `0x180F`/`0xA419` y consulta de ranking de instancias `0xA41B..0xA41E`.

---

### FASE 30G — Suite Automática de Paridad 100% de Mapas, Auditoría Anti-Hardcode y Cierre

#### Alcance Técnico Exacto
1. **Crear `pkg/audit/fase30_maps_parity_test.go`** verificando automáticamente:
   - **Cobertura de Datos `100%`:**
     - `228/228` mapas en `MapInfo.shn` y `FieldList.json` presentes y cruzados sin discrepancias.
     - `228/228` mapas resuelven a un `.shbd` real mediante `MapInfo.MapFolderName` (`0` mapas sin geometría).
     - `8/8` `.shab`, `33/33` `.sbi`, `34/34` `.aid`, `9/9` `MobRegen/Instant/*.json`, `17/17` `InstanceDungeon.json`, `4/4` `GuildTournament.json`, `1/1` `TutorialMap.json`, `74/74` `FieldLvCondition.shn`, `5/5` `MapBuff.shn`, `6/6` `StateField.shn`, `11/11` `TownPortal.shn`.
   - **Paridad de Protocolo (`Zone.pdb`):**
     - Presencia y `sizeof` exacto de todos los paquetes `PROTO_NC_MAP_*` (`0x1801..0x182C`), `PROTO_NC_INSTANCE_DUNGEON_*` (`0xA401..0xA425`), `PROTO_NC_BRIEFINFO_BUILDDOOR_CMD` (`0x1C10`, 48B), `PROTO_NC_BRIEFINFO_DOOR_CMD` (`0x1C11`) y `PROTO_NC_SCENARIO_DOORSTATE_CMD` (`0x5C06`, 3B).
   - **Cero Hardcodes Regresivos (AST / Escaneo estático):**
     - Prohibido `WidthTiles * 100 / 8` en `map.go`, prohibido `IsMoveBlocked` dentro de `IsAttackBlocked`, prohibido warp hardcoded a `(1000, 1000)` o `"Rou"` en `instances_lua.go`, prohibido escribir `instanceKey` en `tCharacter.TownName`.
   - **E2E Funcionales Críticos:**
     - Escenario E2E Free Battle Zone (`Fbattle01`) + Abyss (`ValDn02`) + FreePK (`KDHBat1`).
     - Escenario E2E Party Instance Dungeon (`IDGate` + `ModeIDGate` `0xA40C`/`0xA40D` + `fc_CanEnterIndun` + `mc_Routine` cleanup).
2. **Actualizar `docs/plan/README.md`** registrando la **Fase 30 (Mapas — Paridad 100%)** como **Completada** al pasar toda la suite en verde y cerrar con `git commit`.

---

## 5. Matriz Comparativa de Paridad (Antes vs. Después del Plan)

| Dimensión Técnica | Estado Actual (Antes) | Estado Objetivo (Después de Fase 30A–30G) |
| :--- | :--- | :--- |
| **Mapas con `.shbd` cargado en runtime** | `193 / 228` (**35 mapas sin colisiones**) | **`228 / 228` (100% vía `MapInfo.MapFolderName`)** |
| **Escala `ZoneMap.Width` / `Height`** | `WidthTiles * 12.5` (**2x inflado**) | **`WidthTiles * 6.25` (`* 50 / 8`, paridad `0x0049E775`)** |
| **Rango AOI por mapa (`MapInfo.Sight`)** | Fijo en `1600` | **Dinámico por mapa (`1600` a `10000`)** |
| **AttackBlock / LoS (`.shab` vs `.shbd`)** | Usa `.shbd` (bloquea ataques en 196+ mapas) | **Usa exclusivamente `.shab` (`8` mapas) + `.sbi` puertas (`0x0049DF00`)** |
| **Puertas `.sbi` y `ShineDoor`** | Solo `OPEN/CLOSE`, sin `0x1C10`/`0x1C11` al entrar | **`DA_CLOSE`/`DA_OPEN`/`DA_BREAK`, Move+AttackBlock y `0x1C10`/`0x1C11`/`0x5C06`** |
| **Áreas de evento `.aid` (`34` mapas)** | Solo dependiente de `0x6C06`/`0x6C08` cliente | **Detección server-side `fm_AreaEntry`/`fm_AreaLeave` en tiempo real** |
| **Free Battle Zones (`Fbattle01..04`) y Abyss (`11` mapas)** | **Rotos:** cliente sin `0x1818`, servidor sin `IsEnemy` ni AoE PvP | **100% funcionales:** `0x1818`/`0x1812`/`0x1828`/`0x1827`/`0x182B`, `so_mobile_IsEnemy` en Auto+Skill+AoE+AreaBMP+MagicField |
| **Inmunidad de mapa, `ExpLoss`, `NameHide`, `SubLayer`** | Ninguno cableado en mapas/AOI | **`ImmortalSec` (`0x123`), `ExpLoss` PvE/PK, `NameHide`, `SubLayer` (`StealthMatrix`) en AOI y combate** |
| **Permisos `FieldAttr` (`12` flags)** | `1 / 12` aplicado (`CanSkill`) | **`12 / 12` aplicados + `LinkIn`/`LinkOut`/`SystemMap`** |
| **Teleports (`Wing`, `TownPortal`, `RandomGate`, `MapLinkScroll`)** | `WingFly` va al mapa actual; `RandomGate` fijo; `MapLinkScroll` busca cols inexistentes | **100% paridad ASM (`0x00589C80`/`0x00589F00`/`0x0049FE70`/`0x004C3850`)** |
| **Instance Dungeons (`IDGate` / `ModeIDGate` / `MapCluster`)** | Por `CharID` (party no entra junta), 0 NPCs internos, `(1000,1000)`, corrompe `TownName`, leak de RAM | **`ClusterManager` por `(Category, RegNum, ModeIDLv)`, `fc_CanEnterIndun` (5 checks), `MobRegen/Instant/`, `MapBuff` con `ModeIDLv`, `mc_Routine` + cleanup + `IndunRank`** |
| **`FieldMap::LuaField` callbacks** | `1 / 7` (`PlyMapLogin`) | **`7 / 7` (`PlyMapLogin`, `PlyMapLogout`, `ObjectDied`, `PlyItemUse`, `TutorialStep`, `ServantSummon`, `RankingValue`)** |

---

## 6. Plan de Verificación y Comandos Obligatorios

Cada sub-fase debe compilar sin advertencias y pasar sus pruebas específicas antes de cerrar commit:

1. **Verificación por Sub-Fase:**
   - **30A:** `go build ./... && go test -v ./pkg/data/field ./pkg/data/blockinfo ./pkg/data/mobregen && go test -v ./pkg/server/zone -run "TestMapsFase30A"`
   - **30B:** `go build ./... && go test -v ./pkg/data/blockinfo && go test -v ./pkg/server/zone -run "TestMapsFase30B|TestDoor|TestBlock"`
   - **30C:** `go build ./... && go test -v ./pkg/server/zone -run "TestMapsFase30C|TestPvP|TestFreeBattle|TestSubLayer|TestROE"`
   - **30D:** `go build ./... && go test -v ./pkg/server/zone -run "TestMapsFase30D|TestWing|TestTownPortal|TestMapLink"`
   - **30E:** `go build ./... && go test -v ./pkg/server/zone -run "TestMapsFase30E|TestIndun|TestInstance|TestTutorial"`
   - **30F:** `go build ./... && go test -v ./pkg/script/lua ./pkg/server/world -run "Test.*Indun|Test.*Map" && go test -v ./pkg/server/zone -run "TestMapsFase30F"`
   - **30G (Cierre Final):**
     ```bash
     go build ./... && go test -v ./pkg/audit -run "TestFase30" && go test -p 1 -count=1 ./pkg/data/... ./pkg/script/lua/... ./pkg/server/zone/... ./pkg/server/world/...
     ```
2. **Prueba Manual Recomendada con Cliente Real (`Fiesta.bin`) tras 30C y 30E:**
   - Entrar a `Fbattle01` con 2 cuentas sin party -> confirmar aviso de Free Battle Zone en cliente (`0x1818`), atacar con auto-ataque + skill single + AoE + MagicField -> confirmar daño y muerte/resurrección; luego armar party juntos -> confirmar que ya no se dañan entre sí.
   - Entrar con una party de 2 jugadores por un `IDGate` y por un `ModeIDGate` (eligiendo dificultad en `IndunLevelSelectWin`, `0xA40C`/`0xA40D`) -> confirmar que ambos se ven dentro de la misma instancia, que existen NPCs/gates internos y mobs de `MobRegen/Instant/`, desconectar y reconectar -> confirmar retorno seguro a `RegenCity`.

---

## 7. Matriz de Modelos de IA Recomendados (`Gemini 4 Neon`, `Hydrogen`, `Argon`) y Estrategia de Cuota

Para maximizar la calidad en los subsistemas con lógica concurrente/binaria compleja sin desperdiciar cuota (`Argon` dispone de pool de cuota independiente del pool `Neon`/`Hydrogen`), se recomienda la siguiente asignación:

| Fase / Modo de Ejecución | Archivos Exactos a Modificar | Modelo Principal Recomendado | Alternativa (Balance de Cuota) | Nivel de Razonamiento | Justificación Técnica |
| :--- | :--- | :---: | :---: | :---: | :--- |
| **Todo en Uno (`30A` a `30G` juntas)** | `data/World/Map/FieldList.json`, `pkg/data/field/*`, `pkg/data/blockinfo/*`, `pkg/server/zone/*`, `pkg/server/world/*`, `pkg/audit/fase30_maps_parity_test.go` | **`Gemini 4 Neon`** (`gemini-4-neon-high`) | **`Gemini 4 Argon`** (`gemini-4-argon-high`) | **`High`** | Ahorra ~60% de tokens de contexto repetido en una sola sesión larga con `/goal`. Si la cuota `Neon` está ajustada, usar **`Argon (High)`** o dividir en 2 bloques (`30A–30D` y `30E–30G`). |
| **Fase 30A:** `FieldAttr` (`0xAD`), Enums PDB, `MapInfoCatalog` (`MapFolderName`/`Sight`), `Width`/`Height`, `MobRegen/Instant` | `data/World/Map/FieldList.json`, `pkg/data/field/field.go`, `pkg/server/zone/{map_enums.go, map_info_catalog.go, map.go, aoi.go, data_store.go}` | **`Gemini 4 Hydrogen`** (`gemini-4-hydrogen-medium`) | **`Gemini 4 Argon`** (`gemini-4-argon-medium`) | **`Medium`** | Trabajo determinístico de estructuras de datos, restauración desde `git show 448fdd96~1` y lookups `O(1)`. No requiere `High`. |
| **Fase 30B:** `.shab` LoS, `.sbi` `DA_BREAK` + `ShineDoor` (`0x1C10`/`0x1C11`/`0x5C06`) y `.aid` `AreaEntry`/`AreaLeave` | `pkg/data/blockinfo/{shbd.go, sbi.go, auxiliary.go, store.go}`, `pkg/server/zone/{map.go, instances_lua.go}` | **`Gemini 4 Neon`** (`gemini-4-neon-high`) | **`Gemini 4 Argon`** (`gemini-4-argon-high`) | **`High`** | Bitmasks de `.sbi`/`.shab`, layouts exactos de paquetes `48B` (`0x1C10`) y concurrencia en `ZoneMap` al moverse sobre áreas `.aid`. |
| **Fase 30C:** Fix PK / Free Battle / Abyss (`0x1812`/`0x1818`/`0x1827`/`0x1828`/`0x182B`/`0x182C`), `so_mobile_IsEnemy`, AoE PvP, `ImmortalSec`, `ExpLoss`, `SubLayer` | `pkg/server/zone/{pvp_hostility.go, handler.go, combat.go, skill_blast.go, skill_area.go, magic_field.go, abstate_actors_special.go, stats_pvp.go, aoi.go, map.go}` | **`Gemini 4 Neon`** (`gemini-4-neon-high`) | **`Gemini 4 Argon`** (`gemini-4-argon-high`) | **`High`** | Subsistema más sensible de gameplay: cruza combate (`roe_engine.go`), AOI, `SubLayer`, AbStates (`0x123`/`0x120`/`0x121`) y paquetes críticos de cliente. |
| **Fase 30D:** 12 Permisos `FieldAttr`, `WingSave`/`WingFly`, `TownPortal`, `MapLinkScroll`, `RandomGate`, `ToNormalCoord` | `pkg/server/zone/{map_permissions.go, handler.go, items_use_utilities.go}` | **`Gemini 4 Hydrogen`** (`gemini-4-hydrogen-medium`) | **`Gemini 4 Argon`** (`gemini-4-argon-medium`) | **`Medium`** | Validaciones acotadas y reglas tabulares bien definidas por cada handler. Ideal para `Hydrogen (Medium)`. |
| **Fase 30E:** `ClusterManager`/`MapCluster`, `IDGate`/`ModeIDGate` (`0xA40C`/`0xA40D`), `fc_CanEnterIndun`, `mc_Routine`, `IndunRank`, `TutorialMap`/`JobDungeon` | `pkg/server/zone/{instance_cluster.go, instances_lua.go, map.go, handler.go, abstate_world.go}` | **`Gemini 4 Neon`** (`gemini-4-neon-high`) | **`Gemini 4 Argon`** (`gemini-4-argon-high`) | **`High`** | Arquitectura concurrente de ciclo de vida de instancias compartidas por Party/Raid/Guild, prevención de leaks y persistencia segura en DB. |
| **Fase 30F:** `LuaField` (7 callbacks), `OXField`/`Monkey`/`Wedding`, S2S `Zone<->World` (`0x180F`/`0xA419`/Ranking) y `NpcSchedule` | `pkg/server/zone/{instances_lua.go, map.go, s2s_wms.go}`, `pkg/script/lua/apis.go`, `pkg/server/world/{s2s_coordinator.go, handler.go}` | **`Gemini 4 Neon`** (`gemini-4-neon-high`) | **`Gemini 4 Argon`** (`gemini-4-argon-high`) | **`High`** | Coordinación S2S `Zone <-> World` y puente de callbacks entre Go y runtime `gopher-lua`. |
| **Fase 30G:** Suite de Auditoría Automática `fase30_maps_parity_test.go` + Regresión + Cierre `README.md` | `pkg/audit/fase30_maps_parity_test.go`, `docs/plan/README.md` | **`Gemini 4 Hydrogen`** (`gemini-4-hydrogen-medium`) | **`Gemini 4 Argon`** (`gemini-4-argon-medium`) | **`Medium`** | Escritura de suite de auditoría/regresión sobre contratos ya implementados. |

> [!TIP]
> **Estrategia Óptima de Cuota y Calidad:** Si querés resolver primero los **2 bugs críticos jugables** (PK/Free Battle Zone + Instancias) con el menor consumo posible, ejecutá **`30A + 30B + 30C`** en una sesión con **`Gemini 4 Neon (High)`** (o **`Argon (High)`**), y luego **`30D + 30E + 30F + 30G`** en una segunda sesión limpia.

---

## 8. Prompts Listos para Copiar y Pegar (Optimizados para Ahorro Extremo de Tokens)

### Opción A: Prompt Unificado (Todas las Fases `30A` a `30G` en una sola ejecución con `/goal`)
> **Modelo a seleccionar:** **`Gemini 4 Neon (High)`** o **`Gemini 4 Argon (High)`**

```text
/goal Ejecutá las Fases 30A, 30B, 30C, 30D, 30E, 30F y 30G completas de docs/plan/PLAN_MAPAS_PARIDAD_100.md siguiendo AGENTS.md (100% paridad con re/XelZone.exe, re/pdo/Zone.pdb y WorldManager.pdb; cero hardcodes; cero modificaciones en re/).
REGLAS ESTRICTAS DE AHORRO DE TOKENS:
1) Ejecutá fase por fase en orden estricto (30A -> 30G), leyendo únicamente los archivos listados en cada fase del plan y haciendo 1 git commit por sub-fase al pasar sus tests específicos.
2) NO corras go test ./... completo entre sub-fases: corré únicamente go build ./... y el filtro -run de la sub-fase actual (Sección 6 del plan). Recién al cerrar 30G corré la suite final de pkg/audit y paquetes afectados.
3) Respetá exactamente los opcodes, tamaños de paquete y offsets PDB/ASM documentados en el plan (0x1812/0x1813, 0x1818/0x1819, 0x1827, 0x1828/0x1829, 0x182B, 0x182C, 0xA40C/0xA40D, 0xA412, 0xA417/0xA418, 0x1C10/0x1C11, 0x5C06).
4) Al finalizar 30G en verde, actualizá docs/plan/README.md marcando la Fase 30 (Mapas) como Completada y hacé commit en main.
```

---

### Opción B: Prompts Modulares por Sub-Fase (1 sesión limpia por fase)

#### Prompt Fase 30A — Metadatos `FieldAttr`, `MapInfoCatalog` (`MapFolderName`/`Sight`), `Width`/`Height` y `MobRegen/Instant/`
> **Modelo:** **`Gemini 4 Hydrogen (Medium)`** o **`Gemini 4 Argon (Medium)`**

```text
/goal Ejecutá la Fase 30A de docs/plan/PLAN_MAPAS_PARIDAD_100.md siguiendo AGENTS.md.
1) Creá pkg/server/zone/map_enums.go con todos los enums oficiales de mapas/instancias/puertas de Zone.pdb y pkg/server/zone/map_info_catalog.go (lookup O(1) sobre MapInfo.shn: ID, MapFolderName, Sight, InSide, KingdomMap, RegenX/Y).
2) Restaurá en data/World/Map/FieldList.json (desde git show 448fdd96~1:data/World/Map/FieldList.json sin reintroducir Job2_TimeG ni spots {0,0} y conservando el cambio de Rou en 860771fc) y en pkg/data/field/field.go los campos fieldMapType (FIELD_MAP_TYPE 0..4), subFrom, subTo, scriptName, teleport.systemMap, usrSubLayer y checkSum.
3) En pkg/server/zone/map.go y aoi.go: separá MapID vs BaseMapID, resolvé BlockInfo vía MapInfo.MapFolderName (case-insensitive, cubriendo 228/228 mapas), corregí Width/Height a WidthTiles*50/8 (mbi_Load 0x0049E775), usá MapInfo.Sight en AOI y asegurá indexación de MobRegen/Instant/ y KingdomQuest/ en data_store.go.
4) Creá pkg/server/zone/maps_fase30a_metadata_test.go, validá con:
   go build ./... && go test -v ./pkg/data/field ./pkg/data/blockinfo ./pkg/data/mobregen && go test -v ./pkg/server/zone -run "TestMapsFase30A"
   y hacé commit en main.
```

#### Prompt Fase 30B — Geometría `BlockInfo` (`.shab` LoS, `.sbi` `DA_BREAK` + `ShineDoor` y `.aid` `AreaEntry`/`AreaLeave`)
> **Modelo:** **`Gemini 4 Neon (High)`** o **`Gemini 4 Argon (High)`**

```text
/goal Ejecutá la Fase 30B de docs/plan/PLAN_MAPAS_PARIDAD_100.md siguiendo AGENTS.md.
1) En pkg/data/blockinfo/{shbd.go, sbi.go, auxiliary.go, store.go}: separá estrictamente MoveBlock (.shbd) de AttackBlock (.shab, paridad mbi_IsAttackBlock 0x0049DF00: mapas sin .shab retornan false), agregá DA_BREAK=2 y IsDoorAttackBlocked en sbi.go, y GetSHAB O(1) case-insensitive en store.go.
2) En pkg/server/zone/{map.go, instances_lua.go}: implementá ZoneDoor (ShineDoor) con PROTO_NC_BRIEFINFO_BUILDDOOR_CMD (0x1C10, 48B), PROTO_NC_BRIEFINFO_DOOR_CMD (0x1C11 en AddPlayer) y PROTO_NC_SCENARIO_DOORSTATE_CMD (0x5C06, 3B en cDoorAction), más las puertas DoorA0..B2 de GuildTournament.json.
3) Cableá detección server-side de áreas .aid (fm_AreaEntry 0x00427E80 / fm_AreaLeave 0x00509950) en AddPlayer/MovePlayer/StopPlayer disparando los callbacks Lua de área.
4) Creá pkg/server/zone/maps_fase30b_blockinfo_doors_aid_test.go, validá con:
   go build ./... && go test -v ./pkg/data/blockinfo && go test -v ./pkg/server/zone -run "TestMapsFase30B|TestDoor|TestBlock"
   y hacé commit en main.
```

#### Prompt Fase 30C — Fix PK / Free Battle Zones / Abyss PvP, Paquetes `NC_MAP`, `so_mobile_IsEnemy`, `ImmortalSec`, `ExpLoss` y `SubLayer`
> **Modelo:** **`Gemini 4 Neon (High)`** o **`Gemini 4 Argon (High)`**

```text
/goal Ejecutá la Fase 30C de docs/plan/PLAN_MAPAS_PARIDAD_100.md siguiendo AGENTS.md.
1) En handleClientReady (pkg/server/zone/handler.go), portá sp_NC_MAP_LOGINCOMPLETE_CMD (0x0044389C..0x00444824): aplicá SubLayer y AbState 0x123 (ImmortalSec ms), y emití PROTO_NC_MAP_FIELD_ATTRIBUTE_CMD (0x1827), PROTO_NC_MAP_KQTEAMBATTLEZONE_ON_CMD (0x1828), PROTO_NC_MAP_FREEPKZONE_ON_CMD (0x1812), PROTO_NC_MAP_PARTYBATTLEZONE_ON_CMD (0x1818 para Fbattle01..04 y los 11 Abyss), PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD (0x182B) y PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD (0x182C). Cableá cSetFreeBattle (0x1812/0x1813), &SetPVP y cSetCanUseReviveItem (0x182B).
2) Creá pkg/server/zone/pvp_hostility.go portando 1:1 ShinePlayer::so_mobile_IsEnemy (0x00430570) y so_SubLayer_CanSee/CanAttack (StealthMatrix.json), y cablealo en auto-ataque (combat.go), skills single-target y AoE (skill_blast.go), AreaSkill (skill_area.go), ShineMagicField (magic_field.go) y SAA_AREADAMAGE/BOMB (abstate_actors_special.go).
3) Integrá SubLayer (incluyendo 0x120 GM Hide, 0x121 GT Observer, cMoveLayer y cMobRegen_XY_Layer) en aoi.go/map.go, NameHide en BRIEFINFO, ExpLoss PvE/PK (0x0042E030/0x0042E130) e ItemDropByKilled en stats_pvp.go.
4) Creá pkg/server/zone/maps_fase30c_pk_pvp_sublayer_test.go, validá con:
   go build ./... && go test -v ./pkg/server/zone -run "TestMapsFase30C|TestPvP|TestFreeBattle|TestSubLayer"
   y hacé commit en main.
```

#### Prompt Fase 30D — Los 12 Permisos `FieldAttr`, `WingSave`/`WingFly`, `TownPortal`, `MapLinkScroll`, `RandomGate` y `ToNormalCoord`
> **Modelo:** **`Gemini 4 Hydrogen (Medium)`** o **`Gemini 4 Argon (Medium)`**

```text
/goal Ejecutá la Fase 30D de docs/plan/PLAN_MAPAS_PARIDAD_100.md siguiendo AGENTS.md.
1) Creá pkg/server/zone/map_permissions.go y aplicá los 12 permisos de FieldAttr (CanRestart, CanTrade, CanMiniHouse, CanItem, CanSkill, Chat, Shout, CanBooth, CanProduce, CanRide, CanStone, CanParty) más LinkIn/LinkOut en sus handlers correspondientes.
2) Corregí handleWingSave (0x1814) y handleWingFly (0x1816) para guardar/teletransportar por slot where con (MapID, X, Y) reales validando LinkIn/LinkOut/SystemMap; corregí handleTownPortal (0x181A) validando owner/TP_GroupNo/MinLevel/LinkOut; corregí handleMapLinkScrollReq usando FieldLvCondition.shn en vez de MapInfo.shn.
3) Implementá NPCRole_RandomMulti_Portal (RandomGate -> destino aleatorio en LinkTable) y corregí handleToNormalCoord (0x181C) para enviar MOVEFAIL + syncMoveAOI tras desatascar.
4) Creá pkg/server/zone/maps_fase30d_permissions_teleports_test.go, validá con:
   go build ./... && go test -v ./pkg/server/zone -run "TestMapsFase30D|TestWing|TestTownPortal|TestMapLink"
   y hacé commit en main.
```

#### Prompt Fase 30E — `ClusterManager`/`MapCluster`, `IDGate`/`ModeIDGate`, `fc_CanEnterIndun`, `mc_Routine`, `MapBuff`, `MobRegen/Instant`, `IndunRank` y Clústeres Especiales
> **Modelo:** **`Gemini 4 Neon (High)`** o **`Gemini 4 Argon (High)`**

```text
/goal Ejecutá la Fase 30E de docs/plan/PLAN_MAPAS_PARIDAD_100.md siguiendo AGENTS.md.
1) Creá pkg/server/zone/instance_cluster.go portando MapClusterManager::ClusterManager/MapCluster (clave BaseMapID + Category PARTY/GUILD/INDIVIDUAL/RAID + RegisterNumber + ID_LEVEL_TYPE), fc_CanEnterIndun (0x004624D0: 5 checks Nivel/Party-Raid/Quest/Item+Consumo/MaxUseCount), fc_EnterMapErrMsg (0x004626E0), mc_Routine (0x004868D0: warnings, timeout, empty destroy, fm_KickAll a RegenCity) y mc_DeleteInstanceDungeon (0x00486710).
2) Despachá IDGate (NPCRole_ID_Portal 0x004C33F0) y ModeIDGate (NPCRole_Mode_ID_Portal 0x004C35D0 -> 0xA40C) y reescribí handleInstanceDungeonLevelSelectMenuAck (0xA40D, 0x00485810) usando nNPCHandle real, coordenadas de LinkTable.json e instancia compartida por Party/Raid/Guild.
3) Corregí CreateInstanceMap para resolver NPCs, MobRegen/Instant/, BlockInfo, StateField y MapBuff (con ModeIDLv real) usando BaseMapID; impedí que WarpPlayer/CHARSAVE sobrescriban TownName en MySQL con claves efímeras de instancia; agregá sp_EscapeFromEmptyID, IndunRank (0xA412/0xA417/0xA418) y TutorialMapCluster (RouT, MaxChr=100) + JobDungeon.
4) Creá pkg/server/zone/maps_fase30e_instances_cluster_test.go, validá con:
   go build ./... && go test -v ./pkg/server/zone -run "TestMapsFase30E|TestIndun|TestInstance|TestTutorial"
   y hacé commit en main.
```

#### Prompt Fase 30F y 30G — `LuaField` (7 Callbacks), S2S `Zone<->World`, `NpcSchedule`, Auditoría Automática `fase30_maps_parity_test.go` y Cierre
> **Modelo:** **`Gemini 4 Neon (High)`** o **`Gemini 4 Argon (High)`**

```text
/goal Ejecutá las Fases 30F y 30G de docs/plan/PLAN_MAPAS_PARIDAD_100.md siguiendo AGENTS.md.
1) Cableá los 7 callbacks oficiales de FieldMap::LuaField (PlyMapLogin, PlyMapLogout, ObjectDied, PlyItemUse, TutorialStep, ServantSummon, RankingValue), la carga de scriptName en mapas normales (ej. OX_field -> Map/OXField.lua) y completá cualquier C-API faltante usada por data/LuaScript/{ID,Promote,Tutorial,Map,Guild,Wedding}/.
2) Alineá S2S Zone<->World (0x180F, 0xA419, LEVEL_SELECT_CHECK/JOIN multi-nodo y pestañas IndunRank 0xA41B..0xA424 en WorldService) y agregá soporte estructural de NpcSchedule.shn.
3) Creá pkg/audit/fase30_maps_parity_test.go verificando cobertura 228/228 de mapas y .shbd, 8/8 .shab, 33/33 .sbi, 34/34 .aid, 9/9 MobRegen/Instant, opcodes NC_MAP/NC_INSTANCE_DUNGEON, anti-hardcode AST y flujos E2E de Free Battle Zone + Instance Dungeon.
4) Actualizá docs/plan/README.md agregando la Fase 30 (Mapas — Paridad 100%) como Completada, validá con:
   go build ./... && go test -v ./pkg/audit -run "TestFase30" && go test -p 1 -count=1 ./pkg/data/... ./pkg/script/lua/... ./pkg/server/zone/... ./pkg/server/world/...
   y hacé commit en main.
```
