# Plan de Paridad 100%: Movimiento de Personajes (Click-to-Move / WASD) e IA/Combate/Dirección de Mobs

## 1. Objetivo
Lograr **100% de paridad binaria y de comportamiento** entre `XelionCore`, `Zone.exe`/`Zone.pdb` ([docs/Servicios/Zone.md](../Servicios/Zone.md)) y el cliente oficial (`re/client/Fiesta.bin.asm` / `Fiesta.bin.c`) en:
1. **Movimiento de personajes (C2S y S2C):** Click-to-Move, WASD, paradas, saltos, velocidades (buffs/debuffs/monturas), validación de estados (`CanMove`, muerte, tienda) e interpolación server-side.
2. **Entrada en combate, interrupción de roam y dirección de mobs:** Evitar que mobs sigan caminando al ser atacados, asegurar aggro en todos los tipos de ataque (daño, MISS, debuff/taunt, `MobAIReturn`, `RegenAni`), corregir velocidades de persecución/retorno y orientar el modelo 3D del mob hacia su objetivo.
3. **Paridad de protocolo (`pkg/protocol/`):** Alias Go oficiales para todos los opcodes typedef de `NC_ACT_*`.

---

## 2. Hallazgos Verificados en `Fiesta.bin` y `Zone.md`

### 2.1 Cadencia de Envío C2S del Cliente (`Fiesta.bin.asm`)
- El cliente **nunca** envía los legacy `0x2003` (`PROTO_NC_ACT_WALK_REQ`) ni `0x2005` (`PROTO_NC_ACT_RUN_REQ`), ni tiene paquete C2S separado de rotación.
- Todo movimiento C2S pasa por `0x4c52c0` (`GameFrameWork::MoveMyChar`):
  - `PROTO_NC_ACT_MOVEWALK_CMD` (`0x2017`, 16 B: `from.x, from.y, to.x, to.y` en `int32`) — `0x49e090`
  - `PROTO_NC_ACT_MOVERUN_CMD` (`0x2019`, 16 B: `from.x, from.y, to.x, to.y` en `int32`) — `0x49e170`
  - `PROTO_NC_ACT_STOP_REQ` (`0x2012`, 8 B: `loc.x, loc.y` en `int32`) — `0x49e330`
  - `PROTO_NC_ACT_JUMP_CMD` (`0x2024`, 0 B) — `0x49e430`
  - `PROTO_NC_ACT_CHANGEMODE_REQ` (`0x2008`, 1 B: `uint8 mode`) — `0x49e260`
- **No usa timer fijo en ms**, sino segmentación por distancia + eventos:
  - **WASD/AutoRun (`0x4c8a60`):** envía al cambiar teclas o al recorrer **`> 50.0` unidades** (`0x972510 = 50.0`, lookahead `<= 100` u contra `.shbd`). Al soltar teclas envía `0x2012` (`STOP_REQ`).
  - **Click-to-Move (`0x65e970` -> `0x65e0c0`):** calcula waypoints A* y divide cada tramo en segmentos `segLen`; al re-cliquear a mitad de segmento envía inmediatamente un nuevo `0x2017`/`0x2019` con `from = posición visual actual`.

### 2.2 Interpolación S2C y Combate en el Cliente (`Fiesta.bin.c` / `.asm`)
- `PROTO_NC_ACT_SOMEONEMOVEWALK_CMD` (`0x2018`, 22 B) y `PROTO_NC_ACT_SOMEONEMOVERUN_CMD` (`0x201A`, 22 B) son **ignorados** si `handle == MyChar.handle`. Para terceros/mobs, interpolan desde la posición visual actual hasta `to` con `eff_speed = speed * (dist(curr, to) / dist(from, to))`.
- `PROTO_NC_ACT_MOVEFAIL_CMD` (`0x201B`, 8 B) teletransporta/frena a `MyChar` en `(back.x, back.y)`.
- **Ningún paquete `NC_BAT_*` (`0x2447`, `0x2448`, `0x2449`, `0x244F`, `0x2452`) detiene el movimiento en el cliente.** Si un mob estaba en roam (`0x2018`) y no recibe `PROTO_NC_ACT_SOMEONESTOP_CMD` (`0x2013`) o un nuevo `PROTO_NC_ACT_SOMEONEMOVERUN_CMD` (`0x201A`), el cliente sigue interpolando el roam mientras pelea.
- La dirección (`dir` uint8) usa rango `0..179` (`2°` por unidad, `0° = +Y`, `90° = +X`, `atan2(dx, dy)`). Como `0x2013` y `0x2447` no llevan ángulo, orientar un mob estacionario requiere actualizar `mob.Direct` y emitir un micro-paso de orientación cuando corresponde.

---

## 3. Fases de Implementación

### Fase 1: Paridad de Protocolo (`pkg/protocol/`)
- Agregar los type-aliases oficiales faltantes en `pkg/protocol/zone_structs_act.go` y registrarlos en `pkg/protocol/zone_gamelog_registry.go`:
  - `PROTO_NC_ACT_RUN_REQ_DATA = PROTO_NC_ACT_WALK_REQ_DATA`
  - `PROTO_NC_ACT_SOMEONERUN_CMD_DATA = PROTO_NC_ACT_SOMEONEWALK_CMD_DATA`
  - `PROTO_NC_ACT_MOVERUN_CMD_DATA = PROTO_NC_ACT_MOVEWALK_CMD_DATA`
  - `PROTO_NC_ACT_SOMEONEMOVERUN_CMD_DATA = PROTO_NC_ACT_SOMEONEMOVEWALK_CMD_DATA`
  - `PROTO_NC_ACT_REINFORCE_WALK_CMD_DATA = PROTO_NC_ACT_REINFORCE_RUN_CMD_DATA`

### Fase 2: Movimiento de Personajes & Click-to-Move (`pkg/server/zone/`)
1. **Interpolación server-side de movimiento de jugadores (`character.go`, `map.go`, `gameloop.go`):**
   - Agregar estado de movimiento en `ZonePlayer`: `IsMoving bool`, `MoveStartX/Y float64`, `MoveDestX/Y float64`, `MovePosX/Y float64`, `MoveSpeed uint16`, `MoveWalk bool`, `MoveUpdatedAt time.Time`.
   - En `MovePlayer` / `MovePlayerCmd`:
     - Avanzar primero la posición interpolada actual al instante `now` (`AdvancePlayerMovement(p, now)`).
     - Validar `fromX, fromY` contra la posición interpolada actual (tolerancia `0x9c40 = 200²`), en lugar del viejo destino final.
     - Validar `.shbd` y puertas desde la posición actual real hacia `toX, toY`.
     - Guardar `(from -> to)` con `IsMoving = true` y velocidad actual, sin teletransportar `p.Char.XPos/YPos` instantáneamente a `toX/toY` (usar `fromX/fromY` sincronizado y avanzar en `tick100ms`).
     - Emitir `SOMEONEMOVEWALK_CMD`/`SOMEONEMOVERUN_CMD` con `from = posición actual real` y `to = toX, toY`.
   - En `tick100ms` (`gameloop.go`): interpolar cada jugador en movimiento usando `dt * speed`, actualizar `p.Char.XPos/YPos` y sincronizar AOI si cruza de celda.
   - En `StopPlayer`: avanzar interpolación a `now`, validar contra posición actual, limpiar `IsMoving = false`, fijar `p.Char.XPos = x; p.Char.YPos = y`, actualizar AOI y emitir `SOMEONESTOP_CMD`.
   - Al hacer warp/teletransporte/muerte: limpiar `IsMoving = false` (`ClearPlayerMovement`).
2. **Validación de estados y AbStates (`map.go`, `handler.go`, `abstate_engine.go`, `character.go`, `items_movers.go`):**
   - Rechazar movimiento con `sendMoveFail` si `!p.CanMove()`, `p.State == 3` (muerto) o `p.State == 4` (tienda).
   - Abortar casteos no-móviles también en `handleWalk`/`handleRun`.
   - En `handleMoveWalk`/`handleMoveRun`, si `from == to`, tratar como `StopPlayer` limpio en vez de forzar `sendMoveFail` a una posición obsoleta.
   - En `RecalculateAbStateStats` (`abstate_engine.go`): restar `st.SpeedDownRate` en `AbSpeedRate` y enviar `PROTO_NC_ACT_MOVESPEED_CMD` (`0x203E`) al jugador cuando cambie su velocidad efectiva.
   - En `GetMoveSpeed` (`character.go`): aplicar `AbSpeedRate` (escala `/1000`, mínimo 10) y separar `MoverWalkSpeed` / `MoverRunSpeed` en monturas.
   - En `dismountPlayerMover` (`items_movers.go`): enviar `PROTO_NC_ACT_MOVESPEED_CMD` (`0x203E`) al jugador al desmontar (y no colisionar `State == 6` con `Rest/Sit` en `gameloop.go`).
   - En `syncMoveAOI` (`map.go`): no reenviar `movePw` a jugadores que acaban de recibir `LOGINCHARACTER_CMD` en el mismo tick (`entered`).

### Fase 3: Mobs — Entrada en Combate, Interrupción de Roam, Velocidad y Dirección (`pkg/server/zone/`)
1. **Interrupción inmediata de roam al entrar en combate (`mob_ai.go`, `monster.go`):**
   - Al pasar de `MobAIRoam`/`MobAIIdle`/`MobAIReturn` a combate (por `RecordDamage`, `AddAggro` o `scanAggroTarget`), limpiar `mob.IsMoving = false` y emitir `PROTO_NC_ACT_SOMEONESTOP_CMD` (`0x2013`) en la posición actual `(mob.X, mob.Y)` si el mob estaba en movimiento.
   - En `tickMobCombat`, si el objetivo ya está dentro de `atkRange` y `mob.IsMoving` seguía en `true`, frenar con `SOMEONESTOP_CMD` antes de atacar.
2. **Transición desde `MobAIReturn` y `RegenAni`:**
   - En `RecordDamage` (`monster.go`): incluir `MobAIReturn` en la transición a `MobAIChase` (igual que `AddAggro`).
   - En `TickMonsters100ms` (`mob_ai.go`): si `len(mob.Aggro) > 0`, permitir que el mob responda aunque `RegenAniComplete == false`.
3. **Aggro en MISS y skills debuff/taunt de 0 daño:**
   - En `combat.go` (`handleSwingStart`), `gameloop.go` (`executeAutoAttack`) y `pet_combat.go` (`TickPetCombat`): si un golpe hace MISS contra un `*ZoneMonster`, llamar a `AddAggro(attackerHandle, 1)` y frenar su roam.
   - En `skill_blast.go` (`resolveSkillBlastOnEntity` -> `IsPureBuff()` -> `*ZoneMonster`): llamar a `te.AddAggro(caster.MapObjectID, 10)` y frenar su roam.
4. **Dirección real del mob (`mob.Direct`) y orientación visual hacia el objetivo:**
   - Actualizar `mob.Direct` (`atan2(dx, dy)` -> `0..179`) en `tickMobRoam`, `tickMobReturn`, `moveMonsterStep` y `executeMonsterAttack`.
   - En `executeMonsterAttack` / `tickMobCombatAgainstPet`: si el mob cambió significativamente su orientación respecto al objetivo sin haberse movido en este tick, emitir micro-orientación (`SOMEONEMOVEWALK_CMD` de 2 unidades hacia el objetivo, igual que `pet_combat.go`) para que `Fiesta.bin` gire el modelo 3D hacia el atacante.
   - Usar el ángulo real del defensor (`mob.Direct * 2` o `player.Rotation * 2`) en `CalculateAngleDeg` (`combat.go`, `gameloop.go`, `mob_ai.go`).
5. **Paridad de velocidad y Stun/Root en mobs (`mob_ai.go`):**
   - Corregir factor de paso en `tickMobCombat` (`200 ms -> runSpeed * 0.2`, no `0.3`) y `tickMobReturn` (`200 ms -> speed * 0.2`, no `0.35`) para coincidir `1.0×` con el `speed` enviado en `SOMEONEMOVERUN_CMD`.
   - Actualizar `m.grid.UpdateEntityPosition(mob, int(sx), int(sy))` al llegar al spawn en `tickMobReturn`.
   - Respetar `IsStun`/`IsRoot` en `mob.ActiveStates` antes de mover o atacar.

### Fase 4: Verificación y Tests de Paridad
- Crear `pkg/server/zone/movement_mob_parity_test.go` cubriendo:
  - Click-to-move con re-click a mitad de camino y `STOP_REQ` sin `MOVEFAIL_CMD` falso.
  - Rechazo de movimiento bajo Stun/Root (`CanMove() == false`) y muerte.
  - `AbSpeedRate` / `SpeedDownRate` y emisión de `PROTO_NC_ACT_MOVESPEED_CMD` (`0x203E`).
  - Interrupción de mob en `MobAIRoam` al ser atacado en rango (emite `SOMEONESTOP_CMD` y gira `mob.Direct` hacia el atacante).
  - Mob en `MobAIReturn` atacado con golpe normal transiciona a `MobAIChase`.
  - Golpe MISS y skill debuff (0 daño) generan aggro y sacan al mob de roam.
- Ejecutar `go test ./pkg/protocol/... ./pkg/server/zone/...`.
