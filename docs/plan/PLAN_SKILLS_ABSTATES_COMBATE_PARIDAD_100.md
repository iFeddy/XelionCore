# Plan Maestro de Paridad 100%: Skills Activas, Pasivas, AbStates y Motor de Combate (`RulesOfEngagement`) contra `re/XelZone.exe` + `re/pdo/Zone.pdb`

## 1. Objetivo y Reglas Innegociables
Lograr **100% de fidelidad binaria, matemática y de datos** entre `XelionCore` (`pkg/server/zone/`) y el servidor oficial `re/XelZone.exe` + `re/pdo/Zone.pdb` + los **28 archivos `.shn`** y JSONs de `data/` en todo lo referido a **Skills (Activas, Pasivas, Toggle, MultiHit, Area, Mover, GT), AbStates / SubAbStates y Combate (`RulesOfEngagement`)**.

### Reglas Mandatorias en Todas las Fases
1. **Cero Hardcodes:** Ningún cálculo de daño, precisión, crítico, multiplicador crítico, bloqueo, nivel-gap, ángulo, velocidad de ataque, rango, duración de estado, tick de DoT ni aggro puede usar constantes inventadas. Toda constante matemática proviene directamente del ASM de `re/XelZone.exe` o de `data/`.
2. **Nomenclatura Oficial 100% Idéntica a `Zone.pdb`:** Todos los enums (`SkillEffectType`, `SkillHitTp`, `SkillSpecial`, `SubAbstateAction`, `DispelAttr`, `SubDispelAttr`, `PS_ConditionEnum`, `ToggleSkillEnum`, `WeaponDemandType`, `SkillEffectIncreaseType`, `SubAbstatePriority::StateExchange`, `AbStateSaveTypeEnum`, `AttackType`, `AbnormalStateContainer::EnchantFrom`), paquetes (`PROTO_NC_*`) y nombres de tablas `.shn` deben coincidir 1:1 con `re/pdo/Zone.pdb`.
3. **Verificación ASM Obligatoria antes de Codificar:** Para toda subfunción que se porte, verificar el bloque ASM real en `re/XelZone.exe` (cruzado con `re/pdo/Zone.pdb`) antes de implementar.
4. **Seguridad ante Cuota de Tokens:** El plan se divide en **10 sub-fases atómicas (`29A` a `29H`)**, pensadas para ejecutarse **una por sesión limpia de chat** (o secuencialmente con `/goal`). Cada fase compila (`go build ./...`), pasa todos sus tests nuevos y existentes (`go test ./pkg/server/zone/... ./pkg/audit/...`) y cierra con su propio `git commit`.

---

## 2. Mapa de Fases y Progreso

| Orden | Sub-Fase | Alcance Principal | Archivos Clave | Nivel | Estado |
| :---: | :--- | :--- | :--- | :---: | :---: |
| **1** | **29A** | Enums 100% oficiales `Zone.pdb`, corrección de los 5 bugs críticos de mapeo y carga completa de los **28 SHNs** | `skill_enums.go`, `skill_catalog.go`, `abstate_engine.go`, `data_store.go` | `High` | **Completado** |
| **2** | **29B** | Motor matemático **`RulesOfEngagement` 1:1** (`roe_Damage`, `roe_CalcDamage`, `roe_HitRate`, `roe_CriticalRate`, `roe_ShieldBlock`, `DamageLvGap*`, `DamageByAngle`, `DamageBySoul`) y saneamiento total de auto-ataque | `roe_engine.go`, `combat.go`, `skill_blast.go`, `gameloop.go`, `character.go` | `High` | **Completado** |
| **3** | **29C** | **Skills Pasivas 100%**: `cpl_RecalcParam` (48/48 cols), `ChangeByConditionParam`, `so_ply_DecreaseDmgPassiveSkill`, **`PSkillSetAbstate.shn`** y `PreSkillCheck` | `passive_engine.go`, `skill_catalog.go`, `character.go`, `combat.go`, `skill_blast.go` | `High` | **Completado** |
| **4** | **29D** | Validaciones de casteo (`WeaponDemandType`, `UseItem`, `UsableDegree`, `CannotInside`), **Souls**, **LP**, **Aggro**, **`ToggleSkill.shn`**, **`MultiHitType.shn`**, **`AreaSkill.shn` + `AreaBMP/`**, **`ActiveSkillGroup.shn`** y **`MoverUseSkill.shn`** | `combat.go`, `skill_toggle.go`, `skill_multihit.go`, `skill_area.go`, `skill_blast.go`, `gameloop.go` | `High` | **Completado** |
| **5** | **29E** | Arquitectura `AbnormalStateContainer`: prioridades (`bp_AbStateChange`), `StateGrade`/`Duplicate`/`GroupAbState.shn`, auras `PartyState1..5`, **`StateField.shn`**, **`StateMob.shn`**, **`MapBuff.shn`**, **`MobAbStateDropSetting.shn`**, resistencias y los **12 `AbnormalStateElement*`** | `abstate_engine.go`, `abstate_priority.go`, `abstate_world.go`, `skill_blast.go`, `drops.go`, `handler.go` | `High` | **Completado** |
| **6** | **29F-1** | **`SubAbstateAction` (`SAA_*`) y `SubAbnormalStateActor*` — Parte 1 (Combate):** cableado de campos muertos (`AbCritRate`, `AbReflectRate`, `AbCastTimeMod`, `AbAtkSpeedRate`, `AbMinHPFloor`, `IsHide`), DoT/HoT escalados (`DOTWC`/`DOTMA`/`MAXHPRATE`/`HPRATE`/add/sub/down), escudos (`Shield`, `ManaShield`, `ShieldHPRate`, `RestCount`, `SAA_IGNOREHITS`) | `abstate_engine.go`, `abstate_actors_combat.go`, `gameloop.go`, `mob_ai.go`, `roe_engine.go` | `High` | **Completado** |
| **7** | **29F-2** | **`SubAbstateAction` (`SAA_*`) y `SubAbnormalStateActor*` — Parte 2 (Control y Especiales):** `AreaDamage` (`0x245A`), `Bomb`, `SelfRevive`, `PartyRecharge`, `RangeIntercept`, `LastDmgRatio`/`DefSide`/`TimeAttack`, `DamageMinusByRange`/`Atk`, `CastDelay`/`DelCastTime`/`IgnoreCoolTime`/`UseSPDown`, `Fear`, `Captivate`, `CannotTarget`, `Away`/`AwayBack`/`AwayBackSpot`, `SetAbstate*`/`SetActiveSkill`, `MetaAbility`/`MetaSkin`, `Dispel`, `MonsterStick`, `StopAni` | `abstate_actors_special.go`, `abstate_engine.go`, `gameloop.go`, `combat.go`, `stats_pvp.go` | `High` | **Completado** |
| **8** | **29G-1** | **`ShineMagicField` oficial** (`0x1C0C`/`0x1C0D`, Damage/Heal/Aggro/Delay/Rotation), **`smo_Dispel` + `so_SkillCure`** (los 13 `SS_DISPEL*`/`SS_CURE`), `SS_STEALENCHANT`, desplazamiento (`SS_TELEPORT`, `SS_WARPING`, `SS_DASH`/`2`, `SS_JUMP` `0x482D`, `SS_MOVE_CHR`, `SS_RECALL`, `SuddenSlash`), curación/HP/SP especiales (`SS_WHOLEHEALAMOUNT`, `SS_MANABURN`, `SS_UNDEADTODMG`, `SS_HPCONVERTSP`, `SS_SUCKHP`, `SS_THHPUP`/`DIEHPUP`/`HPRATE`/`HPUPRATE`, `BH_KarenHealRate`, `Teva` %HP) | `magic_field.go`, `skill_specials_core.go`, `skill_blast.go`, `combat.go`, `gameloop.go` | `High` | **Completado** |
| **9** | **29G-2** | **`SkillSpecial` restantes** (`SS_RANDOMTARGETNUMBER`/`SS_NEXTTARGETAREA` `0x245E`, `SS_DMGDOWNRATE`/`MAXDMGDOWNRATE`, `SS_TARGETHPDOWNDMGUPRATE`, `SS_SETABSTATEME`/`FRIEND`, `SS_NOTTARGET`, `SS_ABKEEPTIME`, `SS_RANDOMTARGET`/`SPOT`, `SS_DMGSHARE`, `SS_CROSSCOUNTER`, `SS_CURSE/FIRE/POISON_TIMEADD`, `SS_HOLDME`/`SHOOTME`, `SS_HIDE`/`DETECT`/`MESMERIZE`, `UtmostArrow`, `BackStab`), **`SS_SUMMON` + `SS_METAMORPHOSIS` + `SkillMechanics.json`** (trampas/totems/proyectiles) y `SkillEffectType` completo | `skill_specials_adv.go`, `skill_summon_trap.go`, `skill_blast.go`, `gameloop.go` | `High` | **Completado** |
| **10** | **29H** | **Unificación de Mobs/PvP en `roe_engine.go` + Auditoría Automática Final 100%** (AST anti-hardcode, cobertura `28/28` SHNs, `70/70` `SpecialIndex` usados, `113/113` `ActionIndex` usados, regresión completa del clúster) | `mob_ai.go`, `pet_combat.go`, `pkg/audit/fase29_skills_abstates_parity_test.go` | `High` | **Completado** |

---

## 3. Inventario Ground-Truth de los 28 SHNs Relacionados

| # | Archivo (`data/`) | Filas | Columnas | Fase que lo Cablea al 100% |
| :-: | :--- | ---: | ---: | :--- |
| 1 | `ActiveSkill.shn` | 3.052 | 96 | 29A (carga), 29B, 29D, 29G-1, 29G-2 |
| 2 | `ActiveSkillInfoServer.shn` | 3.052 | 19 | 29A (carga), 29B, 29D |
| 3 | `ActiveSkillView.shn` | 3.052 | 32 | 29A |
| 4 | `ActiveSkillGroup.shn` | 2.288 | 2 | 29A (carga), 29C, 29D |
| 5 | `PassiveSkill.shn` | 535 | 48 | 29A (carga), 29C |
| 6 | `PassiveSkillView.shn` | 535 | 10 | 29A, 29C |
| 7 | `PSkillSetAbstate.shn` | 16 | 5 | 29A (carga), 29C |
| 8 | `ToggleSkill.shn` | 6 | 3 | 29A (carga), 29D |
| 9 | `AreaSkill.shn` (+ `AreaBMP/` 44 `.bmp`) | 92 | 5 | 29A (carga), 29D |
| 10 | `MoverUseSkill.shn` | 0 | 2 | 29A (carga), 29D |
| 11 | `GuildTournamentSkill.shn` | 6 | 6 | 29A (verificar integración en `GTCatalog`) |
| 12 | `MultiHitType.shn` | 182 | 7 | 29A (carga), 29D |
| 13 | `DamageLvGapPVE.shn` | 24 | 2 | 29A (carga), 29B |
| 14 | `DamageLvGapEVP.shn` | 24 | 2 | 29A (carga), 29B |
| 15 | `DamageLvGapPVP.shn` | 151 | 151 | 29A (carga), 29B |
| 16 | `AbState.shn` | 792 | 19 | 29A (carga), 29E |
| 17 | `SubAbState.shn` | 2.222 | 14 | 29A (carga), 29E, 29F-1, 29F-2 |
| 18 | `AbStateView.shn` | 792 | — | Referencia cliente / checksum |
| 19 | `AbStateSaveTypeInfo.shn` | 4 | 4 | Ya activo; validado en 29E |
| 20 | `GroupAbState.shn` | 9 | 3 | 29A (carga), 29E |
| 21 | `ActionEffectAbState.shn` | 0 | 3 | 29A (carga), 29E |
| 22 | `StateField.shn` | 6 | 3 | 29A (carga), 29E |
| 23 | `StateItem.shn` | 60 | 4 | Ya activo; integrado con `asl_AbstateSet` en 29E |
| 24 | `StateMob.shn` | 6 | 4 | 29A (carga), 29E |
| 25 | `MapBuff.shn` | 5 | 3 | 29A (carga), 29E |
| 26 | `MobAbStateDropSetting.shn` | 6 | 4 | 29E (integrado en `drops.go` al morir mob) |
| 27 | `MobResist.shn` | 37 | 11 | Ya activo; unificado con `SubDispelAttr` en 29E |
| 28 | `CharacterTitleStateServer.shn` + `ChargedDeletableBuff.shn` | 823 / 4 | 4 / 1 | Verificado en 29E / 29H |

---

## 4. Especificación Exhaustiva por Sub-Fase

---

### FASE 29A — Enums Oficiales 100% (`Zone.pdb`), Corrección de Bugs Críticos de Mapeo y Carga Completa de los 28 SHNs

#### Alcance Técnico Exacto
1. **Crear `pkg/server/zone/skill_enums.go`** con la totalidad de los enums extraídos 1:1 de `re/pdo/Zone.pdb` (sin omisiones):
   - **`SkillEffectType` (0..16):** `SE_PHYSICDAMAGE=0`, `SE_MAGICDAMAGE=1`, `SE_FIREDAMAGE=2`, `SE_COLDDAMAGE=3`, `SE_LIGHTNINGDAMAGE=4`, `SE_HEALING=5`, `SE_TELEPORT=6`, `SE_REVIVAL=7`, `SE_CURE=8`, `SE_DISPEL=9`, `SE_WHOLEHEAL=10`, `SE_DEFAULT=11`, `SE_VOLLEY=12`, `SE_SUMMON=13`, `SE_METAMORPHOSIS=14`, `SE_PYRATEDAMAGE=15`, `MAX_SKILLEFFECTTYPE=16`.
   - **`SkillHitTp` (0..6):** `SHT_FROM_PY_NORMAL_HITRATE=0`, `SHT_FROM_MA_NORMAL_HITRATE=1`, `SHT_ALWAYHIT=2`, `SHT_CURE=3`, `SHT_DISPEL=4`, `SHT_MANABURN=5`, `MAX_SKILLHITTP=6`.
   - **`SkillSpecial` (0..74 oficiales + 74..81 de `data/ActiveSkill.shn`):**
     `SS_NONE=0`, `SS_HEALAMOUNT=1`, `SS_CURE=2`, `SS_DISPEL=3`, `SS_TELEPORT=4`, `SS_WHOLEHEALAMOUNT=5`, `SS_MANABURN=6`, `SS_UNDEADTODMG=7`, `SS_DISPELALL=8`, `SS_DISPELONE=9`, `SS_THHPUP=10`, `SS_DIEHPUP=11`, `SS_REVIVAL=12`, `SS_MAGICFIELD_TICK=13`, `SS_MAGICFIELD_KEEP=14`, `SS_STEALENCHANT=15`, `SS_HPCONVERTSP=16`, `SS_HPUPRATE=17`, `SS_FLYDURINGCAST=18`, `SS_SILVERWING=19`, `SS_DISPELDEBUFF=20`, `SS_DISPELCURSE=21`, `SS_DISPELPOISON=22`, `SS_DISPELDISEASE=23`, `SS_WHOLEAGGRORATE=24`, `SS_WARPING=25`, `SS_DISPELRANDOM=26`, `SS_DETECT=27`, `SS_WHOLEAGGRORANGE=28`, `SS_HIDE=29`, `SS_Silience=30`, `SS_MESMERIZE=31`, `SS_SUMMON=32`, `SS_METAMORPHOSIS=33`, `SS_CROSSCOUNTER=34`, `SS_DISPELDEEPER=35`, `SS_DASH=36`, `SS_DISPELBUFF=37`, `SS_DASH2=38`, `SS_HPRATE=39`, `SS_CURSETIMEADD=40`, `SS_FIRETIMEADD=41`, `SS_HOLDME=42`, `SS_JWALK=43`, `SS_POSIONTIMEADD=44`, `SS_SHOOTME=45`, `SS_DMGCOLLTIMEDOWN=46`, `SS_AREATYPE=47`, `SS_BOMBDISPELALL=48`, `SS_MAGICFIELDPARTY=49`, `SS_HEALFRIENDRATE=50`, `SS_SETABSTATEFRIEND=51`, `SS_RANDOMTARGETNUMBER=52`, `SS_NEXTTARGETAREA=53`, `SS_DMGDOWNRATE=54`, `SS_MAXDMGDOWNRATE=55`, `SS_SHOTSPEED=56`, `SS_TARGETHPDOWNDMGUPRATE=57`, `SS_JUMP=58`, `SS_SETABSTATEME=59`, `SS_NOTTARGET=60`, `SS_ABKEEPTIME=61`, `SS_TOPAGGRONO=62`, `SS_RANDOMTARGET=63`, `SS_MAGICFIELD_DELAY_START_TIME=64`, `SS_DISPELABSTATE=65`, `SS_BMP_MAGICFIELD_ROTATIONSPEED_RIGHT=66`, `SS_MOVE_CHR=67`, `SS_HIDE_CHR_START=68`, `SS_HIDE_CHR_END=69`, `SS_RECALL=70`, `SS_DMGSHARE=71`, `SS_SUCKHP=72`, `SS_RANDOMTARGETSPOT=73`, más las 6 extensiones verificadas en `data/ActiveSkill.shn`: `74` (`UtmostArrow`), `75` (`Inferno`/`FrostNova` MagicField), `76` (`BH_KarenHealRate`), `77` (`BackStab`), `78` (`SuddenSlash`), `81` (`Teva*` %MaxHP).
   - **`SubAbstateAction` (0..121 oficiales + 122 `SubStaSpellProtect`):** todas las 122 constantes exactas de `Zone.pdb` (`SAA_NONE=0` hasta `SAA_RANGEOVER=120`, `MAX_SUBABSTATEACTION=121`, `SAA_IGNOREHITS=122`).
   - **`DispelAttr` (0..12):** `DA_NONE=0`, `DA_GOOD=1`, `DA_DEBUFF=2`, `DA_DISEASE=3`, `DA_POISON=4`, `DA_CURSE=5`, `DA_STUN=6`, `DA_FEAR=7`, `DA_DEEPER=8`, `DA_HIDE=9`, `DA_BOMB=10`, `DA_CHARGED=11`.
   - **`SubDispelAttr` (0..14):** `SDA_NONE=0`, `SDA_STUN=1`, `SDA_MOVESPEED=2`, `SDA_FEAR=3`, `SDA_BLOODING=4`, `SDA_DEEPER=5`, `SDA_BLIND=6`, `SDA_REVERSE=7`, `SDA_BIND=8`, `SDA_MESMERIZE=9`, `SDA_SEVERBONE=10`, `SDA_KNOCKBACK=11`, `SDA_TBMINUS=12`, `SDA_GTIRESIST=13`.
   - **`PS_ConditionEnum` (0..4):** `PS_CBOWATKRATEKNOCKBACK=0`, `PS_SKILLSPUSEDOWN=1`, `PS_AREAENEMYSPDOWN=2`, `PS_MEDMGMISSCRIUPRATE=3`.
   - **`ToggleSkillEnum`:** `TS_HPRATEOFF=0`.
   - **`WeaponDemandType` (0..15):** `DT_ONEHAND=0` .. `DT_BLADE=14`.
   - **`SkillEffectIncreaseType` (0..15):** `SEIT_DAMAGE_RATE_INCREASE=0` .. `SEIT_STA_SHEILD_BLOCK_RATE_INCREASE=14`.
   - **`SubAbstatePriority::StateExchange` (0..2):** `SAP_NORELATION=0`, `SAP_SUBSCRIPT=1`, `SAP_VANISH=2`.
   - **`AbnormalStateContainer::EnchantFrom` (0..13):** `EF_DATABASE=0` .. `EF_SKILLSPECIAL=13`.
   - **`AttackType` (0..7):** `AT_NORMAL=0` .. `AT_BLOCK=6`.
2. **Corregir los 5 bugs críticos de mapeo inmediato:**
   - [skill_catalog.go](file:///Users/fedemac/Desktop/Xelion Online/XelionCore/pkg/server/zone/skill_catalog.go):
     - `MagicFieldDurationMs()`: leer `SS_MAGICFIELD_KEEP (14)` para duración y `SS_MAGICFIELD_TICK (13)` en `MagicFieldTickMs()`. **Eliminar** `if s.EffectType == 1 { return 3000 }` (bug que creaba MagicField de 3s en las 616 skills mágicas con `SE_MAGICDAMAGE`).
     - `IsTeleportSkill()`: reemplazar `sp.Index == 12` (que era `SS_REVIVAL`) por `SS_TELEPORT(4)`, `SS_WARPING(25)`, `SS_DASH(36)`, `SS_DASH2(38)`, `SS_JUMP(58)`, `SS_MOVE_CHR(67)` o `EffectType == SE_TELEPORT(6)`.
     - `CureDispelSpec()`: corregir `SS_DISPELONE (9)` (no es Cure) y cubrir todos los `SS_CURE(2)`, `SS_DISPEL(3)`, `SS_DISPELALL(8)`, `SS_DISPELONE(9)`, `SS_DISPELDEBUFF(20)`, `SS_DISPELCURSE(21)`, `SS_DISPELPOISON(22)`, `SS_DISPELDISEASE(23)`, `SS_DISPELRANDOM(26)`, `SS_DISPELDEEPER(35)`, `SS_DISPELBUFF(37)`, `SS_BOMBDISPELALL(48)`, `SS_DISPELABSTATE(65)` más `EffectType == SE_CURE(8) / SE_DISPEL(9)`.
   - [abstate_engine.go](file:///Users/fedemac/Desktop/Xelion Online/XelionCore/pkg/server/zone/abstate_engine.go):
     - Eliminar constantes falsas `SAA_CORRUPTIONDEBUFF=98`, `SAA_MAGICSAFEGUARD=113`, `SAA_LIGHTARMOR=116`, `SAA_KNOCKBACK=49`, `SAA_POLYMORPH=59`; usar los nombres oficiales de `skill_enums.go` (`SAA_DOTMARATE=98`, `SAA_LPAMOUNT=113`, `SAA_SPEEDRESISTRATE=116`, `SAA_AWAY=49`, `SAA_METAABILITY=58`, `SAA_METASKIN=59`).
     - Corregir `SAA_ATKSPEEDDOWNRATE(78)`: restar (`st.AtkSpeedRate -= a.Arg`), no sumar.
     - Corregir stats base: agregar `StrMod, StrRate, ConMod, ConRate, DexMod, DexRate, IntMod, IntRate, MenMod, MenRate` en `ActiveAbState`, poblar `p.AbStr..p.AbMenRate` en `RecalculateAbStateStats()`, y mapear `SAA_STRPLUS(2)`, `SAA_STRRATE(1)`, `SAA_STRMINUS(89)`, `SAA_DEXPLUS(7)`, `SAA_DEXMINUS(81)`, `SAA_INTPLUS(12)`, `SAA_INTRATE(37)`, `SAA_MENTALPLUS(14)`, `SAA_MENDOWNRATE(99)`, `SAA_ALLSTATEPLUS(39)`, `SAA_ALLSTATPLUS(119)` sobre los stats base (NO sobre `WCMod/MAMod/MRMod/TBMod/THMod`).
     - Corregir `ZonePlayer.CanAttack()`: comprobar `st.IsStun || st.IsNoAttack`.
3. **Completar carga de columnas y de los 13 SHNs faltantes en `SkillCatalog` (`skill_catalog.go`):**
   - `SkillDef`: agregar las columnas faltantes de `ActiveSkill.shn` (`Grade`, `Step`, `MaxStep`, `DemandSk`, `UseItem`, `ItemNumber`, `ItemOption`, `DemandItem1`, `DemandItem2`, `AC`, `MR`, `SkillClassifierA..C`, `nIMPT`) y `ActiveSkillInfoServer.shn` (`UsualAttack`, `PsySucRate`, `MagSucRate`, `StaLevel`, `DmgIncRate`, `DmgIncValue`, `AttackStart`, `AttackEnd`, `SwingTime`, `HitTime`).
   - `PassiveSkillDef`: agregar todas las columnas faltantes de `PassiveSkill.shn` (`WeaponMastery`, `DemandSk`, `MstRtTmp`, `MstPlTmp`, `SPRecover`, `MaxLP`, `Intel`, `MACriRate`, `HpDownDamegeUp`, `DownDamegeHp`, `HpDownAcUp`, `DownAcHp`, `MoveTBUpPlus`, `KeepTimeBuffUPRate`, `CriDmgUpRate`, `ActiveSkillGroupInx`).
   - `AbStateDef`: agregar `KeepTimeRatio`, `KeepTimePower`, `StateGrade`, `PartyEnchantNumber`, `MainStateInx`, `Duplicate`.
   - `SubAbStateDef`: agregar `ID`, `Type`, `SubType`.
   - Indexar en `SkillCatalog` los **13 SHNs nuevos**:
     - `ActiveSkillGroupByInx map[string]uint32` (`ActiveSkillGroup.shn`, 2.288 filas)
     - `PSkillSetAbstates map[string][]PSkillSetAbstateDef` (`PSkillSetAbstate.shn`, 16 filas)
     - `ToggleSkillsByInx map[string]*ToggleSkillDef` (`ToggleSkill.shn`, 6 filas)
     - `AreaSkillsByInx map[string][]AreaSkillDef` (`AreaSkill.shn`, 92 filas)
     - `MultiHitsByID map[uint16][]MultiHitElementDef` (`MultiHitType.shn`, 182 filas)
     - `DamageLvGapPVE []DamageLvGapEntry` (`DamageLvGapPVE.shn`, 24 filas)
     - `DamageLvGapEVP []DamageLvGapEntry` (`DamageLvGapEVP.shn`, 24 filas)
     - `DamageLvGapPVP [152][152]uint16` (`DamageLvGapPVP.shn`, 151 filas)
     - `GroupAbStates map[string][]GroupAbStateEntry` (`GroupAbState.shn`, 9 filas)
     - `StateFieldsByMap map[string][]StateFieldEntry` (`StateField.shn`, 6 filas)
     - `StateMobsByTarget map[string][]StateMobEntry` (`StateMob.shn`, 6 filas)
     - `MapBuffsByMap map[string][]MapBuffEntry` (`MapBuff.shn`, 5 filas)
     - `MoverUseSkills map[string][]string` (`MoverUseSkill.shn`) y `ActionEffectAbStates` (`ActionEffectAbState.shn`).
4. **Tests y cierre:** Crear `pkg/server/zone/skills_fase29a_enums_shn_test.go` verificando todos los enums vs valores reales de los `.shn`, que ninguna skill con `EffectType == SE_MAGICDAMAGE` genere `MagicFieldDurationMs() > 0` salvo las que tengan `SS_MAGICFIELD_KEEP(14)`, que `SAA_STRPLUS`/`SAA_INTPLUS` modifiquen `EffectiveStr`/`EffectiveInt`, y que los 13 SHNs nuevos se carguen con su conteo exacto de filas. `go build ./... && go test ./pkg/server/zone/...` + commit.

#### Prompt Listo para Ejecutar Fase 29A
> Ejecutá la **Fase 29A** de `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md`. Creá `pkg/server/zone/skill_enums.go` con todos los enums oficiales de `re/pdo/Zone.pdb`, corregí los 5 bugs críticos de mapeo en `skill_catalog.go` y `abstate_engine.go`, completá la carga de todas las columnas faltantes y de los 13 SHNs nuevos en `SkillCatalog`, y creá `pkg/server/zone/skills_fase29a_enums_shn_test.go`. Corré `go build ./...` y `go test ./pkg/server/zone/...` y hacé commit al quedar en verde.

---

### FASE 29B — Motor Matemático `RulesOfEngagement` 1:1 contra `XelZone.exe` y Saneamiento Total de Combate / Auto-Ataque

#### Fórmulas Verificadas en `re/XelZone.exe` (Ground Truth)
1. **`Parameter::Container` (`roe_TH` `0x004FC700`, `roe_TB` `0x004FC950`, `roe_AC` `0x004FCBC0`, `roe_MR` `0x004FD3B0`, `roe_MinMA` `0x004FD640`, `roe_MaxMA` `0x004FD910`, `roe_MinWC` `0x004FDBE0`, `roe_MaxWC` `0x004FEA10`):**
   - Cada stat combina las 4 capas multiplicativas en permille (`/ 1e12`, constante `0x006CFE28`) y las 5 capas aditivas, con piso mínimo `1.0`.
   - `FreeStat` (`PhysicalAttack`, `PhysicalDef`, `MagicAttack`, `MagicDef`) **NO** se suma dentro de `roe_AttackPower`/`roe_DefendPower` para el cociente; se aplica después en `NormalPY::roe_Damage` (`0x00500A30`) y `NormalMA::roe_Damage` (`0x00500E10`). (Mantener `Effective*` alineado con `0x1035` separando claramente `ROERaw*` vs `DisplayEffective*` tras verificar `0x00503E2E` en ASM).
2. **`RulesOfEngagement::roe_Damage` (`0x00500510`):**
   ```
   attackPower = (attackPower * arg.skillRate) / 1000.0
   if attackPower <= 0.0 { attackPower = 1.0 }
   baseDmg = (attackPower * (float64(attackerLevel) + 1.0)) / defendPower
   ```
   - `NormalPY::roe_Damage` (`0x00500A30`): `baseDmg + float64(attFreePhysAtk - defFreePhysDef)`.
   - `NormalMA::roe_Damage` (`0x00500E10`): `baseDmg + float64(attFreeMagAtk - defFreeMagDef)`.
3. **`RulesOfEngagement::roe_CalcDamage` (`0x00505C00`):**
   - Paso 1: Si defensor tiene AbState `0x16D` -> retorna `1`.
   - Paso 2: `roe_IsDamageImmune` (`0x00504390`/`0x005043E0`/`0x005044E0`) -> marca inmune y retorna `0`.
   - Paso 3: Roll de crítico (`roe_CriticalRate` + `arg.critBonus` vs `rand(1000)` + `roe_CriticalRateByGlobalAction`) -> si crítico, ejecuta `roe_CriticalStun` (`0x00500070`).
   - Paso 4: `atk = roe_AttackPower(arg)` (`NormalPY` `0x00506660`, `NormalMA` `0x005068D0`, `PhisycalSkill` `0x00506B40`, `MagicalSkill` `0x00506ED0`), `def = roe_DefendPower(arg)` (`NormalPY` `0x00501FA0` con `cbcp_GetValue` de HP bajo, `NormalMA` `0x00502C20`), `dmg = roe_Damage(arg, atk, def)`.
   - Paso 5: Factor de atributo/soul (`1024` ratio en `0x0050605C..0x005060B9`).
   - Paso 6: **Multiplicador Crítico Oficial (`0x005060BC..0x005060F8`):**
     ```
     if isCrit {
         dmg = dmg*2.0 + (dmg*float64(criDmgUpRate))/1000.0
     }
     ```
   - Paso 7: **`DamageByAngle.json`** (`0x00506100..0x00506172`) × `arg.dmgMultiplier / 1000.0` (ej. `DamageBySoul.json`, `MultiHitType.DmgRate`).
   - Paso 8: `defender.so_ply_DecreaseDmgPassiveSkill(attacker, dmg)` (`0x005651E0`).
   - Paso 9: **`roe_LevelGapDamageRevision` (`0x00500180`):**
     - Player -> Mob (`0x005C8220`): `gap = mobLv - plyLv`, primera fila de `DamageLvGapPVE.shn` donde `gap <= row.LvGap` -> `(dmg * rate) / 1000`.
     - Mob -> Player (`0x005C8280`): `gap = mobLv - plyLv`, primera fila de `DamageLvGapEVP.shn` donde `gap <= row.LvGap` -> `(dmg * rate) / 1000`.
     - Player -> Player (`0x005C81C0`): matriz `DamageLvGapPVP.shn[attLv][defLv]` -> `(dmg * rate) / 1000`.
   - Paso 10: Piso `dmg = max(1, dmg)`.
   - Paso 11: Hooks de `SubAbnormalStateActor` (rango > 300 `RangeIntercept`, `Shield`/`ManaShield`, `ShieldHPRate`, `DamageDownRate`, `LastDmgRatio_DefSide`/`TimeAttack`, `DamageMinusByRange`, `LastDmgRatio`, `DamageMinusAtk`).
4. **HitRate y ShieldBlock oficiales:**
   - `NormalPY::roe_HitRate` (`0x005011F0`), `NormalMA::roe_HitRate` (`0x005020B0`), `PhisycalSkill::roe_HitRate` (`0x00502D30`), `MagicalSkill::roe_HitRate` (`0x00503360`) respetando `SkillHitType` (`SHT_FROM_PY_NORMAL_HITRATE`, `SHT_FROM_MA_NORMAL_HITRATE`, `SHT_ALWAYHIT`, `SHT_CURE`, `SHT_DISPEL`, `SHT_MANABURN`), `SkilPyHitRate`/`SkilMaHitRate`, `SAA_MISSRATE`, `MoveTBUpPlus` y `roe_FreeStatHitRate` (`0x00500010`: si rango > 300, resta evasión FreeStat).
   - `NormalPY::roe_CriticalRate` (`0x00501700`), `NormalMA::roe_CriticalRate` (`0x00502550`), `PhisycalSkill::roe_CriticalRate` (`0x00503200`), `MagicalSkill::roe_CriticalRate` (`0x00503910`) + `roe_FreeStatCriRate` (`0x004FFDB0`) + `AbCritRate` + `PassiveSkill.MACriRate`.
   - `NormalPY::roe_ShieldBlock` (`0x004FF860`): `((DefSB + EquipSB) * sbRate / 1000) + FreeStat.BlockRate` cuando el defensor lleva escudo.
   - `RuleOfEngagementHealAttack::roe_CalcDamage` (`0x005002A0`): skills con `SS_UNDEADTODMG(7)` sobre mobs Undead.
5. **Saneamiento total de Auto-Ataque (`combat.go` + `gameloop.go`):**
   - **Eliminar la copia duplicada** `MapGameLoop.executeAutoAttack` en `gameloop.go` y delegar siempre a `Handler.ExecuteAutoAttack`.
   - Leer `AttackSpeed` real del arma equipada (`ItemInfo.shn` + `Common.json` + `AbAtkSpeedRate`) en lugar de `1000*time.Millisecond`.
   - Leer `Range` real del arma equipada (en lugar de `250.0` fijo).
   - Usar `roe_engine.go` completo (eliminar `+30` en TH, `+15` en WC, `CheckCrit(15, 5)`, `lvGap = 0`, `combatStore = nil`, `1500/1000` crit y `atk - def`).
   - En `skill_blast.go`, pasar toda skill dañina por `roe_engine.go` (evaluando Hit/Miss -> flag `0x0004`, ShieldBlock, Immune, Crit, Angle, LevelGap, Passives, AbStates).
6. **Tests y cierre:** Crear `pkg/server/zone/skills_fase29b_roe_parity_test.go` comparando cálculos numéricos contra casos golden verificados con el ASM de `XelZone.exe` (fórmula multiplicativa `(atk*(lv+1))/def`, crit 2.0x + `CriDmgUpRate`, `DamageLvGapPVE/EVP/PVP`, `SkillHitType`, `FreeStatHitRate` > 300, `ShieldBlock`, auto-ataque con arma real). `go build ./... && go test ./pkg/server/zone/...` + commit.

#### Prompt Listo para Ejecutar Fase 29B
> Ejecutá la **Fase 29B** de `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md`. Verificá cualquier offset faltante en `re/XelZone.exe`, creá `pkg/server/zone/roe_engine.go` con el port 1:1 de `RulesOfEngagement*` (daño multiplicativo `atk*(lv+1)/def`, crítico `2.0x + CriDmgUpRate`, `DamageLvGapPVE/EVP/PVP.shn`, `DamageByAngle.json`, `HitRate` con `SkillHitType`/`FreeStatHitRate`, `CriticalRate` con `FreeStatCriRate`/`AbCritRate`/`MACriRate`, `ShieldBlock`, `IsDamageImmune`, `HealAttack`), unificá `ExecuteAutoAttack` eliminando el duplicado en `gameloop.go` y todos los hardcodes en `combat.go`/`skill_blast.go`. Creá `pkg/server/zone/skills_fase29b_roe_parity_test.go`, validá `go build ./... && go test ./pkg/server/zone/...` y hacé commit.

---

### FASE 29C — Sistema Completo de Skills Pasivas (`PassiveSkill.shn`, `cpl_RecalcParam`, `ChangeByConditionParam` y `PSkillSetAbstate.shn`)

#### Alcance Técnico Exacto (Verificado en `0x00445940`, `0x00446A10`, `0x005651E0`)
1. **Crear `pkg/server/zone/passive_engine.go`:**
   - **Port 1:1 de `CharacterPassiveList::cpl_RecalcParam` (`0x00445940`):**
     - Extraer de `re/XelZone.exe` las dos tablas estáticas `0x008BEA98` (`MstPl*` offsets) y `0x008BEA40` (`MstRt*` offsets) indexadas por `(ItemInfo.WeaponType, TwoHandFlag)` para replicar al 100% qué columna aplica a cada arma (incluyendo `MstRtTmp`/`MstPlTmp`).
     - Separar exactamente: si `WeaponType == 3 (Staff2)` o `11 (Wand2)` -> bonos van a **MA** (`WeaponMAFlat`, `WeaponMARate`); en caso contrario -> van a **WC** (`WeaponWCFlat`, `WeaponWCRate`).
     - Cablear las **48 columnas de `PassiveSkill.shn`** en `ZonePlayer.PassiveStats` (recalculado al cargar personaje, equipar/desequipar arma, aprender o desaprender pasiva):
       - `SPRecover` (sumado a regeneración periódica de SP en `gameloop.go`).
       - `TB` (sumado a `EffectiveTB()` y `roe_TB` + sincronizado vía `0x1035`).
       - `MaxSP` (sumado a `EffectiveMaxSP()` + sincronizado vía `0x1035`).
       - `MaxLP` (sumado a `MaxLP` del jugador).
       - `Intel` (sumado a `EffectiveInt()` + sincronizado vía `0x1035`).
       - `CastingTime` (`!= 1000`, aplicado al tiempo de casteo).
       - `MACriRate` (aplicado en `roe_CriticalRate` mágico).
       - `WCRateUp` / `MARateUp` (capa multiplicativa de `Parameter::Container` en `roe_MinWC/MaxWC` y `roe_MinMA/MaxMA`).
       - `HealUPRate` (aplicado a curación de skills).
       - `KeepTimeBuffUPRate` (aplicado al calcular duración de buffs lanzados por el jugador).
       - `CriDmgUpRate` (aplicado en `roe_CalcDamage` `0x005060CE`).
       - `ActiveSkillGroupInx` (bonificación por grupo de `ActiveSkillGroup.shn`).
       - `DMG_MinusRate` (almacenado en `PassiveStats.DMGMinusRate`).
   - **Implementar `ChangeByConditionParam` (`cbcp_SetCondition` `0x004C8F10`, `cbcp_GetValue` `0x004C8FE0`, `cbcp_GetValue_Index` `0x004C9010`):**
     - `HpDownDamegeUp` + `DownDamegeHp`: bono condicional a `MinWC/MaxWC/MinMA/MaxMA` cuando `((MaxHP - CurHP) * 1000 / MaxHP) >= DownDamegeHp` (verificar desigualdad exacta en `0x004C8FE0`!).
     - `HpDownAcUp` + `DownAcHp`: bono condicional a `AC/MR` en `roe_DefendPower` (`0x0050206A`/`0x00502CE6`).
     - `MoveTBUpPlus`: bono condicional a `TB` cuando `player.IsMoving == true` en `roe_HitRate`.
   - **Port 1:1 de `ShinePlayer::so_ply_DecreaseDmgPassiveSkill` (`0x005651E0`):**
     - Leer `DMG_MinusArea` desde `data/` (verificar tabla de `CSingleDataMap` en ASM!).
     - Aplicar `DMG_MinusRate` **únicamente** cuando atacante es Monster (`type == 5`), distancia² <= `DMG_MinusArea²`, y verificación angular (`0x005652FB..0x00565380`).
   - **Port 1:1 de `CharacterPassiveList::cpl_SetAbstate` (`0x00446A10`) / `so_ply_PassiveSetAbstate` (`0x005798E0`) usando `PSkillSetAbstate.shn` (16 filas):**
     - `PS_CBOWATKRATEKNOCKBACK (0)`: al atacar con CrossBow (`WeaponType == 10`), tira `rand(1000) < PS_ConditioRate` -> aplica `PS_AbStateInx`/`Strength` al objetivo.
     - `PS_SKILLSPUSEDOWN (1)` (`MagicDance01..04`, `PointAttack01..04`): proc al ejecutar skill/ataque -> aplica `StaMagicDanceUseSPDown01..04` al caster.
     - `PS_AREAENEMYSPDOWN (2)` (`DeepFear01..04`): proc en skills AoE -> aplica `StaDeepFearMenDownRate01` (Strength 1..4).
     - `PS_MEDMGMISSCRIUPRATE (3)` (`Shame01..04`): proc al fallar un ataque (MISS) -> aplica `StaShameCRIUp01..04` al caster.
   - **Prerrequisitos de aprendizaje (`cpl_PreSkillCheck` `0x00445810` y `csl_PreSkillCheck` `0x00447110`):**
     - Validar `DemandSk` al aprender skills activas o pasivas (scrolls / NPC skill teach).
2. **Recalcular pasivas automáticamente** en: entrada al mapa, cambio de equipo (`Equip`/`Unequip`), aprendizaje (`SkillTeach`/`Scroll`) y desaprendizaje (`UNLEARN_REQ`) emitiendo diffs `0x1035`.
3. **Tests y cierre:** Crear `pkg/server/zone/skills_fase29c_passives_test.go` cubriendo Staff vs Sword mastery, `Intel`/`TB`/`MaxSP`/`SPRecover`, `HpDownDamegeUp`, `HpDownAcUp`, `MoveTBUpPlus`, `so_ply_DecreaseDmgPassiveSkill` por rango/ángulo, y los 4 triggers de `PSkillSetAbstate.shn`. `go build ./... && go test ./pkg/server/zone/...` + commit.

#### Prompt Listo para Ejecutar Fase 29C
> Ejecutá la **Fase 29C** de `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md`. Inspeccioná en `re/XelZone.exe` las tablas `0x8bea98`/`0x8bea40`, `cbcp_GetValue` (`0x004C8FE0`), la cola de `so_ply_DecreaseDmgPassiveSkill` (`0x00565320..0x00565390`) y los callers de `so_ply_PassiveSetAbstate` (`0x005798E0`). Implementá `pkg/server/zone/passive_engine.go` con todas las 48 columnas de `PassiveSkill.shn`, `ChangeByConditionParam`, `PSkillSetAbstate.shn` y `PreSkillCheck`. Creá `pkg/server/zone/skills_fase29c_passives_test.go`, corré `go build ./... && go test ./pkg/server/zone/...` y hacé commit.

---

### FASE 29D — Validaciones de Casteo, Souls, LP, Aggro, `ToggleSkill.shn`, `MultiHitType.shn`, `AreaSkill.shn` (`AreaBMP`), `ActiveSkillGroup.shn` y `MoverUseSkill.shn`

#### Alcance Técnico Exacto
1. **Validaciones completas en `handleSkillBashObjCastReq` / `handleSkillBashFldCastReq` (`combat.go`):**
   - **`WeaponDemandType` (`SkillDef.DemandType` 0..14):** verificar arma/escudo equipado en `ItemInfo.shn` (`DT_ONEHAND`, `DT_TWOHAND`, `DT_ALL`, `DT_WEAPON`, `DT_HAMMER`, `DT_MACE`, `DT_NONE`, `DT_SHIELD`, `DT_BOW`, `DT_CBOW`, `DT_STAFF`, `DT_WAND`, `DT_CLAW`, `DT_DSWORD`, `DT_BLADE`) con el código de error exacto de `Zone.exe` (verificar en `0x0057FE00..0x005800D0`).
   - **`UseItem` / `ItemNumber` / `DemandItem1` / `DemandItem2`:** validar y consumir ítems catalizadores / munición (flechas/balas) desde Box 9.
   - **`UsableDegree` y `CannotInside`:** validar cono frontal de orientación si `0 < UsableDegree < 360`, y bloqueo en mapas interiores (`CannotInside`).
   - **Tiempo de casteo y costos reales:** aplicar `AbCastTimeMod`, `DelCastTime`, `CastDelay` y `PassiveStats.CastingTime`; aplicar `SAA_USESPRATE(72)` y `SAA_USESPDOWN(100)` al costo de SP; respetar `IgnoreCoolTime`.
   - **Mover skills (`MoverUseSkill.shn`):** validar si la tabla tiene registros para la montura activa en `handleMoverSkillBashObjCastReq` / `Fld`.
2. **Sistema de Souls (`DemandSoul` en 104 skills, `AddSoul` en `ActiveSkillInfoServer.shn`, `DamageBySoul.json`):**
   - Agregar `CurSoul uint8` / `MaxSoul uint8` en `ZonePlayer`.
   - Validar `CurSoul >= skillDef.DemandSoul` al castear (código de error exacto de `Zone.exe`), consumir `DemandSoul`, aplicar multiplicador de `DamageBySoul.json` según `(DemandSoul, consumedSouls)`, sumar `skillDef.AddSoul` al acertar, y emitir `PROTO_NC_BAT_SOULCOLLECT_CMD` (`0x2453`).
3. **Sistema de LP (`CurLP`, `MaxLP`):**
   - Agregar `CurLP` / `MaxLP` en `ZonePlayer` (desde `ClassParam` + `PassiveStats.MaxLP` + `SAA_LPAMOUNT`).
   - Validar y consumir `SkillDef.LP` en `calcOfficialSkillCosts` (en lugar de rechazar siempre `lpCost > 0`), y emitir `PROTO_NC_BAT_LPCHANGE_CMD` (`0x245F`) al cambiar LP.
4. **Aggro oficial de skills (`ActiveSkillInfoServer.shn`):**
   - Reemplazar el aggro genérico/fijo `+10` por `dmg * AggroPerDamage / 1000 + AbsoluteAggro` (y `SS_WHOLEAGGRORATE(24)`, `SS_WHOLEAGGRORANGE(28)`, `SS_TOPAGGRONO(62)`).
5. **`ToggleSkill.shn` (`pkg/server/zone/skill_toggle.go`):**
   - Portar `CharaterSkillList::csl_Toggle_Store/SetOnOff/CheckOnOff/AllOff/CanUseSkill_WeaponType` (`0x00444BD0`, `0x00445710`, `0x00448CE0..0x00448FA0`) y `ShinePlayer::so_ply_ToggleSkill_On/Off/AllOff` (`0x005794F0..0x00579670`).
   - Al castear una skill presente en `ToggleSkill.shn` (`BurnPain01..06`): alternar ON/OFF, emitir `PROTO_NC_BAT_TOGGLESKILL_ON_CMD` (`0x245C`, 2B skillID) o `PROTO_NC_BAT_TOGGLESKILL_OFF_CMD` (`0x245D`, 2B skillID), aplicar/remover sus `StaNameA..D`.
   - En `tick1s`: evaluar `TS_HPRATEOFF` (`CurHP * 1000 / MaxHP <= TS_Value`) y cambio de arma / muerte -> apagar automáticamente y resetear AbStates asociados.
6. **`MultiHitType.shn` (`pkg/server/zone/skill_multihit.go`):**
   - Para las **213 skills con `HitID != 0`**, en lugar de un único impacto inmediato, encolar en `ZonePlayer.PendingMultiHits` cada `MultiHitElement` (ordenado por `HitTime` en ms).
   - En `tick100ms`, ejecutar cada golpe pendiente al cumplirse `ExecuteAt`, pasando `DmgRate`, `AS_Step` (para `AreaSkill.shn`) y aplicando `AbIndex`/`AbStr`/`AbRate` propios del golpe; emitir `PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD` por golpe y abortar si el caster muere o cambia de mapa.
7. **`AreaSkill.shn` + `AreaBMP/` (`pkg/server/zone/skill_area.go`):**
   - Portar `AxialListLimitAreaScan::allas_Init` (`0x004C1A00`) y `SkillDataBox::sdb_GetAreaSkillInfo` (`0x00585730`).
   - Cuando una skill tenga entrada en `AreaSkill.shn` (para `AS_Step = 0` o el `AS_Step` del MultiHit), evaluar inclusión de targets muestreando la máscara `DataStore.AreaBMP` (`AS_BMPIndex`) con anclaje `AS_ImagePin` y rotación según ángulo caster->target si `AS_IsDirection != 0`.
8. **`ActiveSkillGroup.shn` (`SkillEffectIncreaseType` 0..14):**
   - Exponer helper `GetSkillGroupBonus(player, skillDef, seType)` que consulte `ActiveSkillGroup.shn` + `SetItemEffect` / `PassiveSkill.ActiveSkillGroupInx` / ítems equipados (`ItemActionObserveManager::EventRunBySkillGroupIndex`).
9. **Tests y cierre:** Crear `pkg/server/zone/skills_fase29d_cast_toggle_multihit_area_test.go` cubriendo `WeaponDemandType`, consumo de Souls + `0x2453`, LP + `0x245F`, `ToggleSkill` (`BurnPain01` ON/OFF + `TS_HPRATEOFF` + `0x245C`/`0x245D`), `MultiHitType` (skill multi-golpe con 5 hits escalonados en `tick100ms`), `AreaSkill` + `AreaBMP` (`LightShot01` con rotación), y aggro oficial. `go build ./... && go test ./pkg/server/zone/...` + commit.

#### Prompt Listo para Ejecutar Fase 29D
> Ejecutá la **Fase 29D** de `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md`. Verificá en `re/XelZone.exe` los códigos de error de `DemandType`/`DemandSoul`/`UseItem`, `csl_Toggle_*` (`0x00448CE0..0x00448FA0`), `allas_Init` (`0x004C1A00`) y `MultiHitTable` (`0x004C0FF0`). Implementá las validaciones de casteo, Souls (`0x2453`), LP (`0x245F`), Aggro oficial, `skill_toggle.go` (`0x245C`/`0x245D`), `skill_multihit.go`, `skill_area.go` (`AreaSkill.shn` + `AreaBMP/`) y `ActiveSkillGroup.shn`. Creá `pkg/server/zone/skills_fase29d_cast_toggle_multihit_area_test.go`, corré `go build ./... && go test ./pkg/server/zone/...` y hacé commit.

---

### FASE 29E — Arquitectura `AbnormalStateContainer`: Prioridades, `StateExchange`, `GroupAbState`, Auras de Party, `StateField`, `StateMob`, `MapBuff`, `MobAbStateDropSetting` y los 12 `AbnormalStateElement*`

#### Alcance Técnico Exacto (Verificado en `0x0040D020`, `0x004161C0`, `0x004162D0`, `0x00464540`, `0x004645C0`, `0x00591CE0`)
1. **Motor de Prioridad y Sobreescritura (`pkg/server/zone/abstate_priority.go`):**
   - Portar 1:1 `SubAbstatePriority::PriorityBase::bp_AbStateChange` (`0x00591CE0`): compara los 4 pares `(ActionIndex, ActionArg)` del estado entrante vs existente y devuelve:
     - `SAP_NORELATION (0)`: coexisten (no son de la misma categoría/acción).
     - `SAP_SUBSCRIPT (1)`: el nuevo es superior o igual -> reemplaza al existente (remueve el viejo y aplica el nuevo).
     - `SAP_VANISH (2)`: el existente es más fuerte -> rechaza/descarta el nuevo.
   - Portar `AbstateListInObject::asl_AbstateSet` (`0x0040D020`):
     - Respetar `AbState.shn`: `StateGrade`, `Strength`, `Duplicate`, `MainStateInx`, `KeepTimeRatio`, `KeepTimePower`.
     - Aplicar `PassiveStats.KeepTimeBuffUPRate` y `EmpowerKeepTime` a la duración final.
     - Integrar **`GroupAbState.shn`** (9 filas): resolución de grupos de estados (`Sample_01`, `Sample_02`, etc.) para `MobAbStateDropSetting` y verificaciones de grupo.
2. **Resistencias y Bloqueos por Mapa en `so_AbnormalState_Set` (`0x004161C0` / `0x004162D0`):**
   - Consultar **`StateField.shn`** (`FieldMap::fm_IsRefuseAbstate` `0x00464540`): si `StateSet == 0` para `(MapName, AbStateInx)` (ej. `StaHide` en `BH_Helga` y `BH_Cracker`), rechazar la aplicación; si `StateSet == 1` (ej. `B_Cracker`), aplicar al entrar al mapa y limpiar al salir.
   - Evaluar resistencias del jugador según `DispelAttr` / `SubDispelAttr`: `AbResistPoison` (`DA_POISON`), `AbResistDisease` (`DA_DISEASE`), `AbResistCurse` (`DA_CURSE`), `SAA_GTIRESISTRATE(56)` (`SDA_GTIRESIST`), `SAA_SPEEDRESISTRATE(116)` (`SDA_MOVESPEED`).
   - Hook para `ActionEffectAbState.shn`.
3. **Auras y Estados de Mundo (`pkg/server/zone/abstate_world.go`):**
   - **Auras completas de `AbState.shn` (`PartyState1..5`, `PartyRange`, `PartyEnchantNumber`):** propagar los hasta 5 `PartyState` (no solo `PartyState1`), respetando `PartyEnchantNumber`, y soportar las variantes oficiales `AbnormalStatePartyEnchant` (`"Party"`), `AbnormalStateGuildAcademyMasterEnchant` (`"GldAca"`) y `AbnormalStateCouplePartyEnchant` (`"WedCpl"`) con actualización periódica de proximidad en `tick1s`.
   - **`MapBuff.shn` (`MapBuffDataBox::mbdb_SetAbstate` `0x004645C0`):** al entrar jugador a un mapa listado (`Tower01`, `WarBL`, `WarL`, `Tower02`, `WarN`), aplicar el `AbStateIDX` según `ModeIDLv` y removerlo al salir del mapa.
   - **`StateMob.shn` (6 filas):** al spawnear o morir un monstruo en un mapa, revisar relaciones `(TargetMobInx, ConditionMobInx, AbStateInx, Strength)` (ej. mientras `BH_Helga` está vivo, `BH_KaraTemplerAC` tiene `StaMobACPlus` Strength 2; al morir `BH_Helga`, se remueve).
   - **`MobAbStateDropSetting.shn` (6 filas):** en `drops.go`, al morir un mob, verificar si tiene activo alguno de los AbStates (o `GroupAbStateIDX`) configurados para aplicar `DropType`/`MaxCount` extra/condicional.
4. **Los 12 `AbnormalStateElement*` oficiales de `Zone.pdb`:**
   - Mapear `SubAbState.shn` (`Type` y `SubType`) desde `re/XelZone.exe` (`0x00875228` y fábrica de elementos) para instanciar el comportamiento correcto de ciclo de vida: `Normal`, `Party`, `GldAca`, `WedCpl`, `Recover`, `ReinforcedMove`, `RestCount`, `Tick`, `EachTick`, `Hide`, `Polymorph`, `RestCountHPRate`.
   - Almacenar `CasterHandle`, `CasterLevel`, `CasterAttackPower` en `ActiveAbState` (paridad con `aeo_GetCasterLevel` `0x00401260` y `aeo_GetCasterAttackPower` `0x00401270` necesarios para DoTs escalados en 29F).
5. **Tests y cierre:** Crear `pkg/server/zone/skills_fase29e_abstate_core_test.go` cubriendo `bp_AbStateChange` (`SAP_SUBSCRIPT`/`SAP_VANISH`/`SAP_NORELATION`), `StateField.shn` (rechazo de `StaHide` en `BH_Helga`), `MapBuff.shn` (`Tower01`), `StateMob.shn` (`BH_Helga` -> `BH_KaraTemplerAC`), `MobAbStateDropSetting.shn`, resistencias Poison/Disease/Curse y auras `PartyState1..5`. `go build ./... && go test ./pkg/server/zone/...` + commit.

#### Prompt Listo para Ejecutar Fase 29E
> Ejecutá la **Fase 29E** de `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md`. Verificá en `re/XelZone.exe` la tabla `0x00875228` de `SubAbState.Type/SubType`, `asl_AbstateSet` (`0x0040D020`), `fm_IsRefuseAbstate` (`0x00464540`) y `mbdb_SetAbstate` (`0x004645C0`). Implementá `abstate_priority.go`, `abstate_world.go`, `StateField.shn`, `StateMob.shn`, `MapBuff.shn`, `GroupAbState.shn`, `MobAbStateDropSetting.shn`, resistencias del jugador y los 12 ciclos de vida `AbnormalStateElement*`. Creá `pkg/server/zone/skills_fase29e_abstate_core_test.go`, corré `go build ./... && go test ./pkg/server/zone/...` y hacé commit.

---

### FASE 29F-1 — `SubAbstateAction` (`SAA_*`) y `SubAbnormalStateActor*` — Parte 1: Combate, DoT/HoT Escalados, Escudos y Sigilo

#### Alcance Técnico Exacto
1. **Cablear todos los campos muertos de `ZonePlayer` en runtime:**
   - `AbCritRate`: sumar en `roe_CriticalRate` (`roe_engine.go`).
   - `AbReflectRate` (`SAA_REFLECTDAMAGE = 61`): al recibir daño en jugador/mob, devolver `(dmg * AbReflectRate) / 1000` al atacante y emitir `PROTO_NC_BAT_REFLECTIONDAMAGE_CMD` (`0x245B`, verificar layout en `pkg/protocol/zone_structs_bat.go` y ASM!).
   - `AbCastTimeMod` (`SAA_CASTINGTIMEPLUS = 29`): aplicar al cálculo de `castMs` en `combat.go`.
   - `AbAtkSpeedRate` (`SAA_ATTACKSPEEDRATE = 21`, `SAA_ATKSPEEDDOWNRATE = 78`): aplicar a cadencia de auto-ataque y al campo `attackspeed` de `PROTO_NC_BAT_SWING_START_CMD`.
   - `AbMinHPFloor` (`SAA_MINHP = 114`, `SubAbnormalStateActorMinHP` `0x004024F0`): aplicar en **todas** las fuentes de daño (mobs, PvP, skills, DoT) impidiendo que `CurHP` baje de `MinHPFloor`.
   - `IsHide` (`SAA_HIDEENEMY = 65`, `AbnormalStateHide`): ocultar jugador a enemigos en AOI (`BRK` / omitir en `LOGINCHARACTER`), impedir targeteo enemigo, romper `Hide` automáticamente al atacar/castear/recibir daño (aplicando bonus de `SubAbnormalStateActorHideDamage` `0x00408EF0` en el primer golpe desde sigilo), y revelar con `SAA_SCANENEMYUSER(63)` / `SS_DETECT(27)`.
2. **DoT / HoT completos (en Jugadores Y en Monstruos — `gameloop.go` y `mob_ai.go`):**
   - `SubAbnormalStateActorPoison` (`"Poison"`), `SubAbnormalStateActorDisease` (`"Disease"`), `SubAbnormalStateActorHPHeal` (`"HPHeal"`), `SubAbnormalStateActorSPHeal` (`"SPHeal"`), `SubAbnormalStateActorHPSPHeal` (`"HPSPHeal"`).
   - Implementar los 15 `SAA_*` de DoT/HoT faltantes:
     - `SAA_DOTRATE (48)`: multiplicador de daño DoT.
     - `SAA_MAXHPRATEDAMAGE (57)`: daño por tick = `MaxHP * arg / 1000`.
     - `SAA_HPRATEDAMAGE (106)`: daño por tick = `CurHP * arg / 1000`.
     - `SAA_DOTWCRATE (96)`: daño por tick escalado con `CasterAttackPower` físico (`WC`).
     - `SAA_DOTMARATE (98)`: daño por tick escalado con `CasterAttackPower` mágico (`MA`).
     - `SAA_DOTDIEDAMAGE (67)`: daño adicional si el objetivo muere con el DoT.
     - `SAA_ADDALLDOTDMG (68)`, `SAA_ADDBLOODINGDMG (69)`, `SAA_ADDPOISONDMG (70)`: suman daño plano/porcentual a DoTs según tipo.
     - `SAA_SUBTRACTALLDOTDMG (75)`, `SAA_SUBTRACTBLOODINGDMG (76)`, `SAA_SUBTRACTPOISONDMG (77)`: reducen daño de DoTs.
     - `SAA_DOTDMGDOWNRATE (111)` (`SubAbnormalStateActorDamageDownRate::sasa_Act_DotDamageDown` `0x00402450`): reduce daño de DoTs en permille.
     - `SAA_CONHEAL (28)` vs `SAA_HEALAMOUNT (30)` vs `SAA_HEALAMOUNTMINUS (82)`: distinguir HoT continuo de curación/reducción de heal recibido.
   - Emitir `PROTO_NC_BAT_DOTDAMAGE_CMD` (`0x244B`) también para DoTs en monstruos y actualizar `CurSP` + `SPCHANGE_CMD` en `SPHeal`/`HPSPHeal`.
3. **Escudos y Contadores de Impacto (`abstate_actors_combat.go`):**
   - `SubAbnormalStateActorShield` (`0x00407370`, `SAA_SHIELDAMOUNT = 17`): absorbe daño hasta agotarse y resetea el estado.
   - `SubAbnormalStateActorManaShield` (`0x00407400`): absorbe daño consumiendo SP del defensor según ratio configurado; se rompe si SP llega a 0.
   - `SubAbnormalStateActorShieldHPRate` (`0x00402390`, `SAA_SHIELDRATE = 112`): escudo por % de MaxHP + `RestCountHPRate`.
   - `AbnormalStateRestCount` (`SAA_COUNT = 41`) y `SAA_IGNOREHITS = 122` (`SubStaSpellProtect`): descuenta 1 carga por golpe recibido y remueve el AbState al llegar a 0.
4. **Otros `SAA_*` de combate y economía:**
   - `SAA_DROPRATE (108)` (`SubAbnormalStateActorDropUpRate` `0x004022A0`): sumar al cálculo de probabilidad de drop en `drops.go`.
   - `SAA_MISSRATE (60)`: sumar penalización de fallo en `roe_HitRate`.
   - `SAA_LPAMOUNT (113)`: sumar/modificar LP en jugador.
   - `SAA_DMGDOWNRATE (115)` (`SubAbnormalStateActorDamageDownRate::sasa_Act_NormalDamageDown` `0x004023D0`): integrado en `roe_CalcDamage`.
5. **Tests y cierre:** Crear `pkg/server/zone/skills_fase29f1_abstate_combat_test.go` cubriendo `AbReflectRate` (`0x245B`), `ManaShield` (drenaje SP), `ShieldHPRate`, `RestCount`/`IgnoreHits`, `DOTWCRATE`/`DOTMARATE`/`MAXHPRATEDAMAGE`/`DOTDMGDOWNRATE` en jugador y mob, `Hide` + `HideDamage`, `MinHPFloor` en PvP/DoT y `SAA_DROPRATE`. `go build ./... && go test ./pkg/server/zone/...` + commit.

#### Prompt Listo para Ejecutar Fase 29F-1
> Ejecutá la **Fase 29F-1** de `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md`. Verificá en `re/XelZone.exe` las funciones `sasa_Act_DamegeAbsorpt` (`0x00407370`, `0x00407400`), `sasa_Act_AllDamageAbsorb` (`0x00402390`), `sasa_Act_NormalDamageDown`/`DotDamageDown` (`0x004023D0`/`0x00402450`), `sasa_Act_MinHP` (`0x004024F0`), `sasa_Act_AttackCount` (`0x00408EF0`) y `PROTO_NC_BAT_REFLECTIONDAMAGE_CMD` (`0x245B`). Implementá `pkg/server/zone/abstate_actors_combat.go`, cableá todos los campos muertos de `ZonePlayer`, los DoT/HoT escalados y los escudos. Creá `pkg/server/zone/skills_fase29f1_abstate_combat_test.go`, corré `go build ./... && go test ./pkg/server/zone/...` y hacé commit.

---

### FASE 29F-2 — `SubAbstateAction` (`SAA_*`) y `SubAbnormalStateActor*` — Parte 2: Control, CC, Ticks de Área y Actores Especiales

#### Alcance Técnico Exacto
1. **Crear `pkg/server/zone/abstate_actors_special.go`** portando 1:1 los actores restantes de `re/XelZone.exe`:
   - **`SubAbnormalStateActorAreaDamage` (`"RangeDamage"`):** en cada tick `SAA_TICK`, escanea área `SAA_AREA(55)` filtrando por `SAA_TARGETENEMY(45)` / `SAA_TARGETALL(64)` / `SAA_TARGETNOTME(66)` hasta `SAA_TARGETNUMVER(97)` objetivos, aplica daño/AbState y emite `PROTO_NC_BAT_AREADOTDAMAGE_CMD` (`0x245A`).
   - **`SubAbnormalStateActorBomb` (`"Bomb"`):** al expirar el tiempo del AbState (o detonarse por `SS_BOMBDISPELALL`), explota en `SAA_AREA(55)` infligiendo daño AoE.
   - **`SubAbnormalStateActorSelfRevive` (`0x00407910`, `SAA_REVIVEHEALRATE = 40`, `SAA_DEADHPSPRECOVRATE = 24`, `SAA_DEADLYBLESSING = 43`):** al morir un jugador con este estado activo, dispara auto-resurrección / recuperación de HP/SP al revivir (o evita penalización de muerte).
   - **`SubAbnormalStateActorPartyRecharge` (`0x00407730`):** al morir el portador, recarga HP/SP a miembros de la party en rango.
   - **`SubAbnormalStateActorRangeIntercept` (`0x004074F0`):** reduce/intercepta daño de ataques con rango > 300 (`0x12C`) dentro de `roe_CalcDamage`.
   - **`SubAbnormalStateActorLastDmgRatio` (`0x00407570`), `LastDmgRatio_DefSide` (`0x00407650`) y `SubAbnormalStateActerTimeAttack` (`0x0040BA30`):** multiplicadores finales de daño por atacante, por defensor y por tiempo transcurrido del estado.
   - **`SubAbnormalStateDamageMinus` (`0x004094D0`) y `SubAbnormalStateRangeDamageMinusAtk` (`0x004095F0`):** implementan `SAA_MELEE (117)`, `SAA_RANGE (118)` y `SAA_RANGEOVER (120)` ajustando daño según distancia atacante-defensor.
   - **`SubAbnormalStateActorCastDelay` (`0x004072B0`), `DelCastTime` (`0x004024D0`), `IgnoreCoolTime` (`0x00500380`), `UseSPDown` (`0x004021D0`, `SAA_USESPDOWN = 100` / `SAA_USESPRATE = 72`), `Silence` / `OneUseSilence` (`SubAbnormalStateActorSilencetoone` — se remueve tras bloquear 1 skill).**
   - **CC Avanzado y Movimiento Forzado:**
     - **`SubAbnormalStateFear` (`SAA_FEAR = 38`):** mientras dura Fear, en `tick100ms` mueve automáticamente al jugador/mob en dirección aleatoria libre (validada contra `.shbd`) emitiendo movimiento reforzado, impidiendo acciones voluntarias.
     - **`SubAbnormalStateCaptivate` (`"Captivate"` / Mesmerize):** bloquea movimiento/ataque/casteo, **se rompe inmediatamente** al recibir cualquier daño.
     - **`SubAbnormalStateCannotTarget`:** impide que el portador sea seleccionado en `handleTargettingReq` o escaneado por aggro de mobs.
     - **`SAA_AWAY (49)` / `SAA_AWAYBACK (79)` / `SAA_AWAYBACKSPOT (109)` (`AbnormalStateReinforcedMove`):** calcula destino de empuje en dirección opuesta al caster validando colisión `.shbd`, mueve la entidad y emite `PROTO_NC_ACT_REINFORCE_RUN_CMD` (`0x2035`).
   - **Efectos de Encadenamiento y Especiales:**
     - `SAA_SETABSTATEME (52)`, `SAA_SETABSTATEFRIEND (53)`, `SAA_SETABSTATE (54)`, `SAA_SETACTIVESKILL (105)`: dispara AbState o skill secundario en tick o al expirar (`SubAbnormalStateActorDetachProcess`).
     - `SAA_DISPELSPEEDRATE (51)` + `SubAbnormalStateActorDispel`: disipación periódica o acelerada.
     - `SAA_METAABILITY (58)` y `SAA_METASKIN (59)` (`AbnormalStatePolymorph`): separar cambio visual (`METASKIN` -> `0x10AF`) de reemplazo de atributos (`METAABILITY`).
     - `SAA_RELESEACTION (62)`, `SAA_MONSTERSTICK (104)` (forzar objetivo del mob hacia el caster / taunt stick), `SAA_STOPANI (110)`, `SubAbnormalStateMaxHP` (ajustar `CurHP` al expirar un buff de MaxHP si `CurHP > EffectiveMaxHP`).
2. **Tests y cierre:** Crear `pkg/server/zone/skills_fase29f2_abstate_actors_test.go` cubriendo `AreaDamage` (`0x245A`), `Bomb`, `SelfRevive`, `PartyRecharge`, `RangeIntercept`, `LastDmgRatio`/`DefSide`/`TimeAttack`, `Melee`/`Range`/`RangeOver`, `DelCastTime`/`IgnoreCoolTime`/`OneUseSilence`, `Fear` (movimiento forzado), `Captivate` (ruptura al recibir daño), `CannotTarget`, `SAA_AWAY` knockback y `MonsterStick`. `go build ./... && go test ./pkg/server/zone/...` + commit.

#### Prompt Listo para Ejecutar Fase 29F-2
> Ejecutá la **Fase 29F-2** de `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md`. Verificá en `re/XelZone.exe` las funciones `sasa_Act_Killed` (`0x00407730`, `0x00407910`), `sasa_Act_DamegeIntercept` (`0x004074F0`), `sasa_Act_LastDamegeInterceptByAtk/Def` (`0x00407570`, `0x00407650`, `0x0040BA30`), `sasa_Act_DagamgeMinusByRange/Atk` (`0x004094D0`, `0x004095F0`), `sasa_Act_CastDelay/DelCastTime/CoolTimeIgnore/UseSPDown` (`0x004072B0`, `0x004024D0`, `0x00500380`, `0x004021D0`) y `SubAbnormalStateFear/Captivate/Bomb/AreaDamage`. Implementá `pkg/server/zone/abstate_actors_special.go`, creá `pkg/server/zone/skills_fase29f2_abstate_actors_test.go`, corré `go build ./... && go test ./pkg/server/zone/...` y hacé commit.

---

### FASE 29G-1 — `ShineMagicField` Oficial y `SkillSpecial` de Core (Dispel/Cure, Desplazamiento, Curación/HP/SP y Robo)

#### Alcance Técnico Exacto
1. **Crear `pkg/server/zone/magic_field.go` (Port 1:1 de `ShineMagicField` `0x0055AFD0`, `0x00568810`, `0x0056D6B0`, `0x0056D7E0`, `0x00552F00`, `0x00579A50`):**
   - Asignar handle oficial de MagicField (`sohu_SetMagicFieldHandle`, rango de handles reservado verificado en `0x00548F80`).
   - Emitir `PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD` (`0x1C0C`) al spawnear en AOI, `PROTO_NC_BRIEFINFO_MAGICFIELDINFO_CMD` (`0x1C0D`) a jugadores que entren al AOI, y `PROTO_NC_BRIEFINFO_BRK_CMD` (`0x1C09`) al expirar (reemplazando el `ActiveMagicField` invisible actual).
   - Soportar los parámetros reales de `ActiveSkill.shn`:
     - `SS_MAGICFIELD_TICK (13)`: intervalo entre ticks en ms.
     - `SS_MAGICFIELD_KEEP (14)`: duración total en ms (+ `EmpowerKeepTime`).
     - `SS_MAGICFIELDPARTY (49)`: filtro de aliados/party (`AxialListMagicFieldHeal` `0x0056D2C0`).
     - `SS_MAGICFIELD_DELAY_START_TIME (64)`: retardo del primer tick (`so_mgcfld_FirstTickDelay` `0x00552F00`).
     - `SS_BMP_MAGICFIELD_ROTATIONSPEED_RIGHT (66)`: rotación de máscara `AreaBMP` por tick (`smfm_GetRotationDirect` `0x00579A50`).
     - `SpecialIndex 75` (`Inferno01..15`, `FrostNova01..20`, valor `1200`): comportamiento oficial de campo mágico de fuego/hielo.
     - `AxialListMagicFieldDamage` (`0x005682C0`), `AxialListMagicFieldHeal` (`0x0056D2C0`) y `AxialListMagicFieldAggro` (`0x0057AAD0`).
2. **Crear `pkg/server/zone/skill_specials_core.go`:**
   - **Dispel y Cure oficiales (`smo_Dispel` `0x0057D8E0` + `so_SkillCure` `0x0042C440`):**
     - `SS_CURE (2)` / `SE_CURE (8)`: cura estados negativos según `DispelAttr`.
     - `SS_DISPEL (3)` / `SE_DISPEL (9)`: disipa según configuración.
     - `SS_DISPELALL (8)`: remueve todos los removibles (`DispelAttr`).
     - `SS_DISPELONE (9)`: remueve 1 estado.
     - `SS_DISPELDEBUFF (20)`: remueve `DA_DEBUFF (2)`.
     - `SS_DISPELCURSE (21)`: remueve `DA_CURSE (5)`.
     - `SS_DISPELPOISON (22)`: remueve `DA_POISON (4)`.
     - `SS_DISPELDISEASE (23)`: remueve `DA_DISEASE (3)`.
     - `SS_DISPELRANDOM (26)`: remueve `SpecialValue` estados al azar.
     - `SS_DISPELDEEPER (35)`: remueve `DA_DEEPER (8)`.
     - `SS_DISPELBUFF (37)`: remueve `DA_GOOD (1)` en enemigo.
     - `SS_BOMBDISPELALL (48)`: remueve/detona `DA_BOMB (10)`.
     - `SS_DISPELABSTATE (65)`: remueve el `ABSTATEINDEX` específico en `SpecialValue`.
   - **`SS_STEALENCHANT (15)`:** roba `SpecialValue` buff(s) `DA_GOOD` del objetivo enemigo y los transfiere al caster con `EnchantFrom = EF_JUSTENCHANTSTEALENCHANT`.
   - **Desplazamiento / Teletransporte / Salto / Dash:**
     - `SS_TELEPORT (4)`, `SS_WARPING (25)`, `SS_DASH (36)`, `SS_DASH2 (38)`, `SS_JWALK (43)`, `SS_MOVE_CHR (67)`, `SS_HIDE_CHR_START (68)`/`END (69)`, `SS_RECALL (70)`, `SpecialIndex 78` (`SuddenSlash` detrás del target).
     - `SS_JUMP (58)`: port 1:1 de `ShineMobileObject::smo_JumpTo` (`0x0057DC80`) validando `.shbd`, actualizando AOI y emitiendo `PROTO_NC_SKILL_JUMP_CMD` (`0x482D`, 23 bytes payload: `handle[2] + oldX[4] + oldY[4] + newX[4] + newY[4] + dir[1] + skillID[2]`).
     - Emitir `PROTO_NC_SKILL_WARP_CMD` (`0x4828`) para `SS_TELEPORT`/`SS_WARPING`/`SS_RECALL`.
   - **Curación, HP/SP y Drenaje:**
     - `SS_WHOLEHEALAMOUNT (5)` / `SE_WHOLEHEAL (10)`: curación AoE a party/aliados en rango.
     - `SS_MANABURN (6)` (`SkillHitType == SHT_MANABURN`): quema SP del objetivo y convierte en daño según `SpecialValue`.
     - `SS_UNDEADTODMG (7)`: si el objetivo es mob Undead, usa `RuleOfEngagementHealAttack::roe_CalcDamage` (`0x005002A0`).
     - `SS_THHPUP (10)` / `SS_DIEHPUP (11)` / `SS_HPUPRATE (17)` / `SS_HPRATE (39)` / `SS_HEALFRIENDRATE (50)` / `SpecialIndex 76` (`BH_KarenHealRate`): curaciones porcentuales y bonos de HP.
     - `SS_HPCONVERTSP (16)`: convierte HP del caster en SP.
     - `SS_SUCKHP (72)`: robo de vida (`heal = dmg * SpecialValue / 1000` al caster + `HPCHANGE_CMD`).
     - `SpecialIndex 81` (`TevaHero_Skill03*` / `TevaBoss_Skill03*`): daño porcentual basado en `MaxHP` del objetivo (`SpecialValue` permille).
3. **Tests y cierre:** Crear `pkg/server/zone/skills_fase29g1_magicfield_specials_test.go` cubriendo `ShineMagicField` (`0x1C0C`/`0x1C0D`/`0x1C09`, tick/keep/delay/party heal/rotation), los 13 `SS_DISPEL*`/`SS_CURE`, `SS_STEALENCHANT`, `SS_JUMP` (`0x482D` 23B), `SS_DASH`/`SS_TELEPORT` (`0x4828`), `SS_MANABURN`, `SS_HPCONVERTSP`, `SS_SUCKHP` y `SS_UNDEADTODMG`. `go build ./... && go test ./pkg/server/zone/...` + commit.

#### Prompt Listo para Ejecutar Fase 29G-1
> Ejecutá la **Fase 29G-1** de `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md`. Verificá en `re/XelZone.exe` `ShineMagicField` (`0x0055AFD0`, `0x00568810`, `0x0056D6B0`, `0x00548F80`), `smo_Dispel` (`0x0057D8E0`), `so_SkillCure` (`0x0042C440`) y `smo_JumpTo` (`0x0057DC80`). Implementá `pkg/server/zone/magic_field.go` y `pkg/server/zone/skill_specials_core.go` integrándolos en `skill_blast.go`, `combat.go` y `gameloop.go`. Creá `pkg/server/zone/skills_fase29g1_magicfield_specials_test.go`, corré `go build ./... && go test ./pkg/server/zone/...` y hacé commit.

---

### FASE 29G-2 — `SkillSpecial` Avanzados, Chain Lightning, `SS_SUMMON` / `SkillMechanics.json` (Trampas/Totems) y `SkillEffectType`

#### Alcance Técnico Exacto
1. **Crear `pkg/server/zone/skill_specials_adv.go`:**
   - **Chain / Random / Multi-Target Routing:**
     - `SS_RANDOMTARGETNUMBER (52)` + `SS_NEXTTARGETAREA (53)` + `SS_DMGDOWNRATE (54)` + `SS_MAXDMGDOWNRATE (55)` + `SS_SHOTSPEED (56)`: encadenamiento entre objetivos (ej. `ChainLightning`) con reducción progresiva de daño por salto hasta `MAXDMGDOWNRATE` y emisión de `PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD` (`0x245E`).
     - `SS_RANDOMTARGET (63)` (`AxialListScanSkillTarget::alsst_SkillBlast_RandomTarget` `0x00583180`) y `SS_RANDOMTARGETSPOT (73)`: selección aleatoria de objetivos o puntos en el área.
   - **Modificadores de Daño, Target y AbState:**
     - `SS_TARGETHPDOWNDMGUPRATE (57)`: incremento de daño inversamente proporcional al HP% restante del objetivo.
     - `SS_SETABSTATEME (59)` (`so_AbnormalState_Set_SS_SETABSTATEME` `0x00416880`) y `SS_SETABSTATEFRIEND (51)`: aplica AbState al propio caster o a aliados en área al lanzar la skill.
     - `SS_NOTTARGET (60)`: excluye al objetivo primario del daño/efecto secundario.
     - `SS_ABKEEPTIME (61)`: sobrescribe/extiende `KeepTime` del AbState aplicado.
     - `SS_DMGSHARE (71)`: reparte el daño total entre todos los objetivos alcanzados (`dmg / targetCount`).
     - `SS_CROSSCOUNTER (34)`: postura de contraataque ante el próximo golpe.
     - `SS_CURSETIMEADD (40)`, `SS_FIRETIMEADD (41)`, `SS_POSIONTIMEADD (44)`: extiende duración de debuffs activos de tipo Curse/Fire/Poison en el objetivo.
     - `SS_HOLDME (42)` y `SS_SHOOTME (45)`: sujeción/atracción o disparo centrado en el caster.
     - `SS_DMGCOLLTIMEDOWN (46)`: llama a `csl_DmgCoolTimeDown` (`0x00449080`) al causar daño.
     - `SS_FLYDURINGCAST (18)`, `SS_SILVERWING (19)`, `SS_DETECT (27)`, `SS_HIDE (29)`, `SS_Silience (30)`, `SS_MESMERIZE (31)`, `SS_AREATYPE (47)`.
     - Extensiones `data/ActiveSkill.shn`: `SpecialIndex 74` (`UtmostArrow01/02`) y `SpecialIndex 77` (`BackStab01/02`: bonus cuando ataque proviene de la espalda `angle >= 135°`).
2. **Crear `pkg/server/zone/skill_summon_trap.go` (`SS_SUMMON = 32`, `SS_METAMORPHOSIS = 33` y `data/World/Misc/SkillMechanics.json`):**
   - Leer `DataStore.MiscStore` (`SkillMechanics.json` -> `skillBreedMobs`: `Entrap01..05`, `SlowShot01`, totems, invocaciones de habilidad).
   - Al ejecutar una skill con `SS_SUMMON (32)` / `SE_SUMMON (13)` (57 skills en `ActiveSkill.shn`):
     - Spawnear la entidad `mobIndex` (`num` copias) en la posición `target` (`Caster` o `Target`) con `lifeTime`, `abState` inicial (ej. `StaEntrapHide`), `moveType` (`Root`, `Chase`, `Rampage`, `Roam` — `MiscData_Skill::MDS_AI`), `filter` (`Enemy`, `Target`, `Always`, `CasterTarget`, `TargetAll`), `interval`, `activeTime`, `subSkill` y `applyTarget` (`MyLoc`, `MyObj`, `TargetLoc`, `TargetObj`).
     - En `tick100ms`/`tick1s`: ejecutar el trigger de la trampa/totem al acercarse un objetivo válido, disparar `subSkill` con el dueño como caster, decrementar `activeTime` y despawnear al agotarse `activeTime` o `lifeTime`.
   - `SS_METAMORPHOSIS (33)` / `SE_METAMORPHOSIS (14)`: aplicar transformación completa (`METAABILITY` + `METASKIN` + `PROTO_NC_CHAR_POLYMORPH_CMD` `0x10AF`).
3. **Soporte completo de `SkillEffectType` (`0..15`):**
   - Distinguir `SE_PHYSICDAMAGE (0)`, `SE_MAGICDAMAGE (1)`, `SE_FIREDAMAGE (2)`, `SE_COLDDAMAGE (3)`, `SE_LIGHTNINGDAMAGE (4)`, `SE_VOLLEY (12)` y `SE_PYRATEDAMAGE (15)` (daño porcentual/escalado físico) en `roe_engine.go` y `skill_blast.go`.
4. **Tests y cierre:** Crear `pkg/server/zone/skills_fase29g2_chain_summon_test.go` cubriendo `ChainLightning` (`0x245E` + `SS_DMGDOWNRATE`), `SS_DMGSHARE`, `SS_TARGETHPDOWNDMGUPRATE`, `SS_SETABSTATEME`, `SS_CURSE/FIRE/POISON_TIMEADD`, `BackStab` (espalda vs frente), y trampas `Entrap01` + `SlowShot01` desde `SkillMechanics.json` (spawn -> trigger enemigo -> ejecuta `EntrapFlowerWide01` -> despawn). `go build ./... && go test ./pkg/server/zone/...` + commit.

#### Prompt Listo para Ejecutar Fase 29G-2
> Ejecutá la **Fase 29G-2** de `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md`. Verificá en `re/XelZone.exe` `alsst_SkillBlast_RandomTarget` (`0x00583180`), `so_AbnormalState_Set_SS_SETABSTATEME` (`0x00416880`), `csl_DmgCoolTimeDown` (`0x00449080`), `PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD` (`0x245E`) y `MiscDataTable::mdt_ArgumentLoad` (`0x00581A62`). Implementá `pkg/server/zone/skill_specials_adv.go` y `pkg/server/zone/skill_summon_trap.go` (trampas/totems/summons de `SkillMechanics.json`) más todos los `SkillEffectType`. Creá `pkg/server/zone/skills_fase29g2_chain_summon_test.go`, corré `go build ./... && go test ./pkg/server/zone/...` y hacé commit.

---

### FASE 29H — Unificación Total de Combate de Mobs/Pets/PvP en `roe_engine.go` y Suite de Auditoría Automática 100%

#### Alcance Técnico Exacto
1. **Unificar `mob_ai.go` y `pet_combat.go` sobre `roe_engine.go`:**
   - Reemplazar cualquier cálculo paralelo en ataques normales y skills de monstruos (`mob_ai.go`) y pets (`pet_combat.go`) por `roe_engine.go` (incluyendo `DamageLvGapEVP.shn`, `DamageByAngle.json`, `so_ply_DecreaseDmgPassiveSkill`, `AbDmgDownRate`, `AbMinHPFloor`, `AbReflectRate`, `Shield`/`ManaShield`, `HitRate`, `CritRate` `2.0x`, `ShieldBlock`, y aplicación completa de `AbState` de skills de mobs).
   - Verificar que `GuildTournamentSkill.shn` use el motor oficial de AbStates y cooldowns.
2. **Crear `pkg/audit/fase29_skills_abstates_parity_test.go` (Controles Automáticos de Cierre 100%):**
   - **Control 1 (28/28 SHNs en Uso Real):** Verificar por AST/escaneo de `pkg/server/zone/` (excluyendo `*_test.go` y `shn_catalog.go`) que los 28 SHNs de skills/abstates/combate se cargan Y se consultan en runtime.
   - **Control 2 (70/70 `SpecialIndex` de `data/ActiveSkill.shn` Despachados):** Leer `data/ActiveSkill.shn` en vivo, recolectar los 70 `SpecialIndex` distintos > 0 y verificar que todos tienen constante oficial y rama manejada en `pkg/server/zone/`.
   - **Control 3 (113/113 `ActionIndex` de `data/SubAbState.shn` Despachados):** Leer `data/SubAbState.shn` en vivo, recolectar los 113 `ActionIndex` distintos > 0 y verificar que todos tienen constante oficial y rama manejada en `pkg/server/zone/`.
   - **Control 4 (48/48 Columnas de `PassiveSkill.shn` y 19/19 de `AbState.shn`):** Verificar cobertura completa en `SkillCatalog` y `passive_engine.go`.
   - **Control 5 (AST Cero Hardcodes Prohibidos):** Fallar el test si reaparece en `pkg/server/zone/*.go` (no test) cualquier fórmula hardcodeada prohibida: `CheckCrit(15, 5)`, `ROECalcCritRatePermille(50, 0, 0)`, `* 1500) / 1000` en críticos, `EffectiveTH() + 30`, `EffectiveMaxWC() + 15`, `EffectType == 1` como MagicField, `sp.Index == 12` como teleport, o `SAA_CORRUPTIONDEBUFF`/`SAA_MAGICSAFEGUARD`/`SAA_LIGHTARMOR`.
   - **Control 6 (Paridad End-to-End):** Simular una cadena completa Player vs Mob, Mob vs Player y Player vs Player verificando todos los paquetes S2C (`0x2435`, `0x244E`, `0x2452`, `0x2457`, `0x2429`, `0x2427`, `0x2428`, `0x244B`, `0x245A`, `0x245B`, `0x245C`, `0x245D`, `0x245E`, `0x245F`, `0x2453`, `0x1C0C`, `0x4828`, `0x482D`, `0x1035`).
3. **Verificación final completa:**
   - `go build ./...`
   - `go test -p 1 -count=1 ./pkg/protocol/... ./pkg/data/... ./pkg/server/zone/... ./pkg/audit/...`
   - Actualizar la tabla de progreso en `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md` y `docs/plan/README.md` y hacer commit final.

#### Prompt Listo para Ejecutar Fase 29H
> Ejecutá la **Fase 29H** de `docs/plan/PLAN_SKILLS_ABSTATES_COMBATE_PARIDAD_100.md`. Unificá `mob_ai.go` y `pet_combat.go` sobre `roe_engine.go`, creá `pkg/audit/fase29_skills_abstates_parity_test.go` con los 6 controles automáticos de paridad 100% (28/28 SHNs, 70/70 `SpecialIndex`, 113/113 `ActionIndex`, 48/48 pasivas, AST cero hardcodes y E2E), corré `go build ./... && go test -p 1 -count=1 ./pkg/protocol/... ./pkg/data/... ./pkg/server/zone/... ./pkg/audit/...`, actualizá el estado en `docs/plan/` y hacé commit.
