# Plan: Integración y Paridad `Zone.exe` de los 22 SHNs de Mobs/NPCs

> **Objetivo:** Verificar paridad 1:1 con `Zone.pdb`/`Zone.exe`, `WorldManager.pdb` y `Fiesta.bin` para los **22 `.shn` de mobs/NPCs** en `XelionCore`, cubriendo esquema binario, integridad referencial (`MobID`/`InxName`), lógica de servidor y sincronización con `AstraClient/ressystem/`.

---

## 1. Inventario Completo (22 SHNs)

| # | Archivo | Ruta en `XelionCore` | Filas | Cols | RecLen | Gamigo | Estado en `XelionCore` |
| :-: | :--- | :--- | --: | --: | --: | :---: | :--- |
| 1 | `MobInfo.shn` | `data/MobInfo.shn` | 5376 | 15 | 110 | ✅ | Activo (`mob.go`, `map.go`, `data_store.go`, `checksum.go`) |
| 2 | `MobInfoServer.shn` | `data/MobInfoServer.shn` | 5376 | 49 | 169 | ✅* | Activo (`mob.go`, validación 1:1 en `data_store.go`) |
| 3 | `MobWeapon.shn` | `data/MobWeapon.shn` | 5179 | 22 | 154 | ✅ | Activo (`mob.go`, `cMobWeaponRate` Lua) |
| 4 | `MobKillAble.shn` | `data/MobKillAble.shn` | 3 | 4 | 9 | N/A | Activo (`mob.go`: `KillAble` flags) |
| 5 | `MobKillAnnounce.shn` | `data/MobKillAnnounce.shn` | 7 | 2 | 10 | N/A | Activo (`mob.go`, `drops.go`) — revisar vs 11 textos en #20 |
| 6 | `MobAutoAction.shn` | `data/MobAutoAction.shn` | 4 | 8 | 83 | N/A | Activo (`mob.go`: `AutoActions`) |
| 7 | `MobConditionServer.shn` | `data/MobConditionServer.shn` | 6 | 5 | 47 | N/A | Activo (`mob.go`: `Conditions`) |
| 8 | `MobViewInfo.shn` | `data/MobViewInfo.shn` + `data/View/` | 5376 | 17 | 311 | ✅ | Checksum #33 (`checksum.go`, `static_data.go`) |
| 9 | `NPCViewInfo.shn` | `data/NPCViewInfo.shn` + `data/View/` | 784 | 29 | 634 | ✅ | Checksum #34 (`checksum.go`, `static_data.go`) |
| 10 | `MobSpecies.shn` | `data/MobSpecies.shn` | 3386 | 5 | 136 | ✅ | Solo catálogo (`shn_catalog.go`) — integrar lógica |
| 11 | `MobResist.shn` | `data/MobResist.shn` | 37 | 11 | 54 | N/A | Solo catálogo (`shn_catalog.go`) — integrar lógica |
| 12 | `MobAbStateDropSetting.shn` | `data/MobAbStateDropSetting.shn` | 6 | 4 | 73 | N/A | Solo catálogo (`shn_catalog.go`) — integrar lógica |
| 13 | `MobKillLog.shn` | `data/MobKillLog.shn` | 33 | 1 | 6 | N/A | Solo catálogo (`shn_catalog.go`) — integrar lógica |
| 14 | `MobLifeTime.shn` | `data/MobLifeTime.shn` | 47 | 2 | 36 | ⚠️** | Solo catálogo (`shn_catalog.go`) — integrar lógica |
| 15 | `MobRegenAni.shn` | `data/MobRegenAni.shn` | 3 | 4 | 69 | ✅ | Solo catálogo (`shn_catalog.go`) — verificar uso en `Zone.pdb` |
| 16 | `NpcSchedule.shn` | `data/NpcSchedule.shn` | 0 | 9 | 44 | N/A | Cargado en `WorldService` + `shn_catalog.go` (vacío) |
| 17 | `MobNoFadeIn.shn` | `data/MobNoFadeIn.shn` | 75 | 1 | 34 | ✅ | Solo cliente (`ressystem/`) |
| 18 | `MobConditionView.shn` | `data/View/MobConditionView.shn` | 39 | 4 | 43 | ✅ | Solo cliente (`ressystem/`) |
| 19 | `MobCoordinate.shn` | `data/Client/MobCoordinate.shn` | 7868 | 8 | 38 | ✅ | Solo cliente (`ressystem/`) |
| 20 | `MobKillAnnounceText.shn` | `data/Client/MobKillAnnounceText.shn` | 11 | 2 | 134 | ✅ | Solo cliente (`ressystem/`) |
| 21 | `MobRandomIdleAni.shn` | `data/Client/MobRandomIdleAni.shn` | 6 | 2 | 38 | ✅ | Solo cliente (`ressystem/`) |
| 22 | `NpcDialogData.shn` | `data/Client/NpcDialogData.shn` | 464 | 3 | 67 | ✅ | Solo cliente (`ressystem/`, convertido 4→3 cols) |

*\* `MobInfoServer.shn` reconstruido 1:1 con `MobInfo.shn` (5376 filas).*
*\*\* `MobLifeTime.shn` en Gamigo es otra tabla (3 filas, 4 cols); conservar el clásico (47 filas, `MobIndex`/`LifeTime`).*

---

## 2. Fases de Ejecución

### Fase 1 — Integridad Binaria y Referencial (0 código de juego)
Validar con un único script/test Go (`pkg/server/zone/mob_shn_parity_test.go`):
1. **Esquema y parseo:** los 22 `.shn` leen sin error vía `shn.ReadFile`, `len(Rows) == RecordCount`.
2. **Paridad 1:1:** `MobInfo.shn` (5376) == `MobInfoServer.shn` (5376) == `MobViewInfo.shn` (5376) por `ID` e `InxName`.
3. **Duplicados `data/` vs `data/View/`:** SHA-256 idéntico en `MobViewInfo.shn` y `NPCViewInfo.shn`.
4. **Claves foráneas:**
   - `MobWeapon`, `MobSpecies`, `NPCViewInfo`, `MobResist`, `MobAutoAction`, `MobConditionServer`, `MobAbStateDropSetting`, `MobLifeTime`, `MobRegenAni`, `MobNoFadeIn`, `MobConditionView`, `MobRandomIdleAni`, `NpcDialogData` → validar huérfanos contra `MobInfo.InxName`.
   - `MobKillAnnounce.MobID`, `MobKillLog.MobID`, `MobCoordinate.Mob_ID` → validar contra `MobInfo.ID`.
   - `MobKillAnnounce.TextIndex` → validar contra `MobKillAnnounceText.TextIndex` (y agregar los 4 bosses nuevos de Gamigo `TextIndex` 7/9/10/11 si corresponde en `MobKillAnnounce.shn`).
5. **Paridad Cliente:** los 9 `.shn` de cliente (#1, #8, #9, #17–#22) idénticos en `AstraClient/ressystem/`.

### Fase 2 — Auditoría `Zone.pdb` de los 7 SHNs Activos (#1–#7)
Contrastar `pkg/server/zone/mob.go`, `combat.go`, `mob_ai.go` y `drops.go` contra `re/pdo/Zone.pdb` (vía `scripts/disasm_pdb_handler.py` / símbolos de `CMob*`):
- **#1 `MobInfo.shn` + #2 `MobInfoServer.shn`:** verificar que cada columna usada en `Zone.exe` (`Size`, `WalkSpeed`, `RunSpeed`, `AC`, `MR`, `MobEXP`, `Blooding`, `MobRaceType`, `IsBoss`, `SightRange`, `AttackRange`, `MobWeaponType`, etc.) se mapee al mismo offset/campo en `MobTemplate`.
- **#3 `MobWeapon.shn`:** verificar selección de arma por índice/probabilidad, `MinWC/MaxWC/MinMA/MaxMA`, `AttackSpeed`, `Range`, `Skill` y `HitRate` frente a `CMob::Attack` en `Zone.pdb`.
- **#4 `MobKillAble.shn`:** verificar los 4 campos (`MobKillInx` + flags de quién puede dañar/matar al mob) en `combat.go`.
- **#5 `MobKillAnnounce.shn`:** verificar opcode `0x2458`/`0x2459` (`PROTO_NC_BRIEFINFO_MOB_KILL_ANNOUNCE_CMD` o equivalente en `Zone.pdb`) y payload exacto.
- **#6 `MobAutoAction.shn`:** verificar triggers (HP%, tiempo, estado) y ejecución en `mob_ai.go`.
- **#7 `MobConditionServer.shn`:** verificar evaluación de condiciones en `mob_ai.go` / spawn.

### Fase 3 — Integración `Zone.pdb` de los 7 SHNs Pendientes (#10–#16)
Consultar en `re/pdo/Zone.pdb` (y `WorldManager.pdb` para `NpcSchedule`) cómo `Zone.exe` consume cada tabla e implementar solo lo que realmente ejecuta el binario oficial:
1. **`MobSpecies.shn` (#10):** índice de especie/familia del mob (usado en bonus de daño por especie / skills / títulos).
2. **`MobResist.shn` (#11):** resistencias por `InxName` (veneno, enfermedad, maldición, stun, etc.) aplicadas en `abstate_engine.go` / `combat.go`.
3. **`MobAbStateDropSetting.shn` (#12):** drops o inmunidades condicionadas por `AbState` activo al morir (`drops.go`).
4. **`MobKillLog.shn` (#13):** whitelist de `MobID` que disparan registro en `GameLog` al morir (`drops.go` / `gamelog`).
5. **`MobLifeTime.shn` (#14):** TTL automático en segundos (`LifeTime`) para mobs invocados/temporales en el tick del `gameloop.go`.
6. **`MobRegenAni.shn` (#15):** verificar en `Zone.pdb` si `Zone.exe` lee `RegenTime`/`GroupAbStateIDX`/`IsAggro` al hacer respawn o si solo envía animación.
7. **`NpcSchedule.shn` (#16):** verificar en `WorldManager.pdb`/`Zone.pdb` aparición/desaparición programada de NPCs por horario (mantener soporte aunque la tabla actual tenga 0 filas).

### Fase 4 — Verificación Final y Cierre
- Ejecutar:
  - `go test ./pkg/data/shn/... ./pkg/server/zone/... ./pkg/server/world/...`
  - Actualizar hash esperado en `pkg/data/shn/checksum_test.go` si corresponde tras `fix/skills` y `feat/update-mobs`.
- Confirmar arranque limpio de `ZoneService` (`0` warnings de SHNs faltantes o desfasados).
- Confirmar 0 diferencias SHA-256 en `AstraClient/ressystem/` y prueba in-game (spawn de mobs nuevos, diálogo NPC, anuncio de boss, combate).

---

## 3. Reglas de Ahorro de Tokens al Ejecutar este Plan
- **No leer SHNs completos en texto:** inspeccionar esquemas/huérfanos siempre con 1 script Python puntual que imprima solo conteos y anomalías.
- **Búsqueda quirúrgica en `Zone.pdb` / `Fiesta.bin.asm`:** consultar símbolo puntual por nombre (`MobResist`, `MobLifeTime`, `MobKillLog`, etc.), nunca volcados masivos.
- **Agrupar por lote:** implementar Fase 1 en un único archivo de test; Fase 2 y Fase 3 agrupando cambios por archivo Go (`mob.go`, `combat.go`, `drops.go`, `abstate_engine.go`).
