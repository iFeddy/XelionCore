package zone

import (
	"math"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

const (
	petEventCodeIdle   uint32 = 101000
	petEventCodeAttack uint32 = 301000
	petEventCodeDie    uint32 = 501000

	petCombatModePassive   uint8 = 0
	petCombatModeAssist    uint8 = 1
	petCombatModeDefensive uint8 = 2
)

// broadcastPetTargetInfoRefresh reenvía PROTO_NC_BAT_TARGETINFO_CMD (0x2402) a todos los jugadores del mapa
// que tengan actualmente en target a petHandle (actualiza Nivel, HP/MaxHP y SP/MaxSP en vivo).
func (h *Handler) broadcastPetTargetInfoRefresh(zMap *ZoneMap, petHandle uint16) {
	if zMap == nil || petHandle == 0 {
		return
	}
	for _, p := range zMap.GetPlayers() {
		if p != nil && p.Client != nil && p.TargetHandle == petHandle {
			sendTargetInfoWithSecondary(p.Client, zMap, petHandle)
		}
	}
}

func emitPetEventCode(zMap *ZoneMap, petHandle uint16, x, y int32, code uint32) {
	if zMap == nil || petHandle == 0 {
		return
	}
	pkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_EVENT_CODE_ACTION_CMD)
	pkt.WriteUint16(petHandle)
	pkt.WriteUint32(code)
	if zMap.grid != nil {
		zMap.grid.BroadcastAOI(pkt, int(x), int(y), 0)
	} else {
		zMap.Broadcast(pkt, 0)
	}
}

// TickPetCombat ejecuta la selección de objetivo, persecución y ataques normales de la mascota activa.
func (h *Handler) TickPetCombat(player *ZonePlayer, now time.Time) {
	if h == nil || player == nil || player.Char == nil || player.CurrentMap == nil || player.Pet == nil {
		return
	}
	pet := player.Pet
	zMap := player.CurrentMap

	// Anti-AFK: al entrar a MiniHouse o abrir Booth, la mascota se desinvoca automáticamente.
	if h.isPlayerInMiniHouse(player) || player.ActiveBooth != nil {
		h.UnsummonPlayerPet(player, false)
		return
	}
	if player.State == 3 {
		pet.mu.Lock()
		pet.CombatTargetHandle = 0
		pet.mu.Unlock()
		return
	}

	pet.mu.RLock()
	dead := pet.IsDead
	pendingName := pet.PendingNewName
	mode := pet.CombatMode
	curTarget := pet.CombatTargetHandle
	ownerAttacker := pet.LastOwnerAttackerHandle
	atkRange := pet.AttackRange
	atkSpeedMs := pet.AttackSpeedMs
	lastAtk := pet.LastAttackAt
	petX, petY := pet.X, pet.Y
	petHandle := pet.Handle
	pet.mu.RUnlock()

	if dead || pendingName || mode == petCombatModePassive {
		if curTarget != 0 {
			pet.mu.Lock()
			pet.CombatTargetHandle = 0
			pet.mu.Unlock()
		}
		return
	}

	if atkRange <= 0 {
		atkRange = 75
	}
	if atkSpeedMs < 400 {
		atkSpeedMs = 1600
	}

	// Resolver objetivo según modo de combate
	var targetMob *ZoneMonster
	if curTarget != 0 {
		if ent := zMap.GetEntity(curTarget); ent != nil {
			if m, ok := ent.(*ZoneMonster); ok && !m.IsDead && m.CurHP > 0 {
				mx, my := m.GetPosition()
				if math.Hypot(float64(player.Char.XPos-mx), float64(player.Char.YPos-my)) <= 500 {
					targetMob = m
				}
			}
		}
	}

	if targetMob == nil {
		switch mode {
		case petCombatModeAssist:
			if player.TargetHandle != 0 {
				if ent := zMap.GetEntity(player.TargetHandle); ent != nil {
					if m, ok := ent.(*ZoneMonster); ok && !m.IsDead && m.CurHP > 0 {
						// Asistir solo si el dueño ya está atacando o tiene daño registrado
						if player.IsAutoAttacking || m.HasDamageFrom(player.Char.ID) {
							targetMob = m
						}
					}
				}
			}
		case petCombatModeDefensive:
			if ownerAttacker != 0 {
				if ent := zMap.GetEntity(ownerAttacker); ent != nil {
					if m, ok := ent.(*ZoneMonster); ok && !m.IsDead && m.CurHP > 0 {
						mx, my := m.GetPosition()
						if math.Hypot(float64(player.Char.XPos-mx), float64(player.Char.YPos-my)) <= 450 {
							targetMob = m
						}
					}
				}
			}
		}
		if targetMob != nil {
			pet.mu.Lock()
			pet.CombatTargetHandle = targetMob.Handle
			pet.mu.Unlock()
		} else if curTarget != 0 {
			pet.mu.Lock()
			pet.CombatTargetHandle = 0
			pet.mu.Unlock()
			emitPetEventCode(zMap, petHandle, petX, petY, petEventCodeIdle)
		}
	}

	if targetMob == nil {
		return
	}

	// Si está lejos del mob, correr hacia él
	mx, my := targetMob.GetPosition()
	dx := float64(mx - int(petX))
	dy := float64(my - int(petY))
	dist := math.Hypot(dx, dy)

	if dist > float64(atkRange) {
		pet.mu.Lock()
		pet.FollowTargetHandle = 0
		isMoving := pet.IsMoving
		curTX, curTY := pet.TargetX, pet.TargetY
		pet.mu.Unlock()
		if !isMoving || math.Hypot(float64(mx-int(curTX)), float64(my-int(curTY))) > 20 {
			zMap.StartPetMoveTo(pet, int32(mx), int32(my), 1000)
		}
		return
	}

	// En rango: respetar AttackSpeedMs
	if !lastAtk.IsZero() && now.Sub(lastAtk) < time.Duration(atkSpeedMs)*time.Millisecond {
		return
	}

	// Girar visualmente el modelo 3D de la mascota hacia el mob antes de atacar
	// (0x2013 SOMEONESTOP_CMD no lleva ángulo; un micro-paso SOMEONEMOVEWALK_CMD sí orienta el modelo en Fiesta.bin)
	if dist > 1 {
		deg := math.Atan2(dx, dy) * 180.0 / math.Pi
		if deg < 0 {
			deg += 360
		}
		pet.mu.Lock()
		pet.Dir = uint8((int(deg) / 2) % 180)
		baseSpeed := pet.MoveSpeed
		pet.mu.Unlock()
		if baseSpeed == 0 {
			baseSpeed = 130
		}
		toX := petX + int32(math.Round((dx/dist)*2.0))
		toY := petY + int32(math.Round((dy/dist)*2.0))
		facePkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEMOVEWALK_CMD)
		facePkt.WriteUint16(petHandle)
		facePkt.WriteInt32(petX)
		facePkt.WriteInt32(petY)
		facePkt.WriteInt32(toX)
		facePkt.WriteInt32(toY)
		facePkt.WriteUint16(baseSpeed)
		facePkt.WriteUint16(0)
		if zMap.grid != nil {
			zMap.grid.BroadcastAOI(facePkt, int(petX), int(petY), 0)
		} else {
			zMap.Broadcast(facePkt, 0)
		}
	}

	// Emitir animación oficial de ataque de mascota (EventCode 301000)
	actPkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_EVENT_CODE_ACTION_CMD)
	actPkt.WriteUint16(petHandle)
	actPkt.WriteUint32(petEventCodeAttack)
	if zMap.grid != nil {
		zMap.grid.BroadcastAOI(actPkt, int(petX), int(petY), 0)
	} else {
		zMap.Broadcast(actPkt, 0)
	}

	pet.mu.Lock()
	pet.LastAttackAt = now
	pet.LastCombatAt = now
	petReg := pet.PetRegNum
	pet.mu.Unlock()

	// Evaluación unificada sobre RulesOfEngagement (roe_engine.go):
	// HitRate, CritRate (2.0x oficial), DamageByAngle, DamageLvGapPVE.shn e IsDamageImmune.
	res := ROEEvaluate(ROENormalPY, ROEArg{
		Attacker: pet,
		Defender: targetMob,
		AngleDeg: -1,
	}, h.dataStore)

	if res.IsMissed || res.IsBlocked {
		targetMob.AddAggro(petHandle, 1)
		zMap.stopMonsterMovement(targetMob)
		zMap.faceMonsterToward(targetMob, petX, petY, true)
		emitSwingDamage(zMap, pet, targetMob, petHandle, targetMob.Handle, 0, uint32(targetMob.CurHP), false, true, false, 1)
		return
	}

	dmg := res.Damage
	isCrit := res.IsCrit
	if res.IsImmune {
		dmg = 0
		isCrit = false
	}

	// Aplicar daño al mob y registrar participación de la pet y del dueño
	targetMob.mu.Lock()
	if targetMob.IsDead || targetMob.CurHP <= 0 {
		targetMob.mu.Unlock()
		return
	}
	var isDead bool
	if targetMob.CurHP <= dmg {
		targetMob.CurHP = 0
		targetMob.IsDead = true
		isDead = true
	} else {
		targetMob.CurHP -= dmg
	}
	restHP := uint32(targetMob.CurHP)
	targetMob.NextHPChangeOrder()
	targetMob.mu.Unlock()

	// El loot/EXP se acredita a player.Char.ID, pero TODO el aggro del golpe va a la mascota (petHandle)
	targetMob.RecordDamage(0, player.Char.ID, dmg)
	targetMob.AddAggro(petHandle, dmg)
	targetMob.RecordPetDamage(player.Char.ID, petReg)

	wireDmg := uint16(dmg)
	if dmg > 65535 {
		wireDmg = 65535
	}
	emitSwingDamage(zMap, pet, targetMob, petHandle, targetMob.Handle, wireDmg, restHP, isCrit, false, isDead, 1)

	if isDead {
		pet.mu.Lock()
		pet.CombatTargetHandle = 0
		pet.mu.Unlock()
		emitPetEventCode(zMap, petHandle, petX, petY, petEventCodeIdle)
		h.HandleMonsterDeath(zMap, targetMob, player)
		emitReallyKill(zMap, targetMob.Handle, petHandle)
	}
}

// DamagePet aplica daño de un atacante a la mascota activa unificado sobre roe_engine.go
// (con HitRate, Crit 2.0x, DamageLvGapEVP.shn, DamageByAngle y animación de muerte 501000).
func (h *Handler) DamagePet(zMap *ZoneMap, player *ZonePlayer, attackerHandle uint16, rawDmg int) {
	if h == nil || zMap == nil || player == nil || player.Pet == nil {
		return
	}
	pet := player.Pet
	attacker := zMap.GetEntity(attackerHandle)

	dmg := rawDmg
	isCrit := false
	if attacker != nil {
		res := ROEEvaluate(ROENormalPY, ROEArg{
			Attacker: attacker,
			Defender: pet,
			AngleDeg: -1,
		}, h.dataStore)
		if res.IsMissed || res.IsBlocked {
			pet.mu.RLock()
			petH := pet.Handle
			curHP := pet.CurHP
			pet.mu.RUnlock()
			emitSwingDamage(zMap, attacker, pet, attackerHandle, petH, 0, uint32(curHP), false, true, false, 1)
			return
		}
		if res.IsImmune {
			dmg = 0
		} else {
			dmg = res.Damage
			isCrit = res.IsCrit
		}
	}
	if dmg <= 0 {
		return
	}

	pet.mu.Lock()
	if pet.CurHP <= dmg {
		pet.CurHP = 0
	} else {
		pet.CurHP -= dmg
	}
	pet.HPChangeOrder++
	pet.UIDirty = true
	restHP := uint32(pet.CurHP)
	isDead := pet.CurHP <= 0
	petH := pet.Handle
	petReg := pet.PetRegNum
	lv := pet.Level
	exp := pet.Exp
	sp := pet.CurSP
	mode := pet.CombatMode
	px, py := pet.X, pet.Y
	pet.LastCombatAt = time.Now()
	if isDead {
		pet.IsDead = true
		pet.AIActive = false
		pet.IsMoving = false
		pet.CombatTargetHandle = 0
		pet.CorpseDeleteAt = time.Now().Add(4 * time.Second)
	}
	pet.mu.Unlock()

	wireDmg := uint16(dmg)
	if dmg > 65535 {
		wireDmg = 65535
	}
	emitSwingDamage(zMap, attacker, pet, attackerHandle, petH, wireDmg, restHP, isCrit, false, isDead, 1)

	if isDead {
		diePkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_EVENT_CODE_ACTION_CMD)
		diePkt.WriteUint16(petH)
		diePkt.WriteUint32(petEventCodeDie)
		if zMap.grid != nil {
			zMap.grid.BroadcastAOI(diePkt, int(px), int(py), 0)
		} else {
			zMap.Broadcast(diePkt, 0)
		}
		if h.charRepo != nil && petReg > 0 {
			_ = h.charRepo.SavePetCombatState(int(petReg), lv, exp, 0, sp, mode)
		}
		h.SendPetUISync(player)
	}
}

// TickPetRegen1s regenera HP/SP de la mascota fuera de combate (4s sin daño/ataque).
func (h *Handler) TickPetRegen1s(player *ZonePlayer, now time.Time) {
	if player == nil || player.Pet == nil {
		return
	}
	pet := player.Pet
	pet.mu.Lock()
	if !pet.LastCombatAt.IsZero() && now.Sub(pet.LastCombatAt) < 4*time.Second {
		pet.mu.Unlock()
		return
	}
	if pet.CurHP > 0 && pet.CurHP < pet.MaxHP {
		pet.CurHP += pet.HPRegen
		if pet.CurHP > pet.MaxHP {
			pet.CurHP = pet.MaxHP
		}
		pet.HPChangeOrder++
		pet.UIDirty = true
	}
	if pet.CurSP < pet.MaxSP {
		pet.CurSP += pet.SPRegen
		if pet.CurSP > pet.MaxSP {
			pet.CurSP = pet.MaxSP
		}
		pet.UIDirty = true
	}
	pet.mu.Unlock()
}

// AwardPetExpOnMobKill otorga 40% de la EXP del mob a la mascota activa si participó y el dueño está activo.
func (h *Handler) AwardPetExpOnMobKill(player *ZonePlayer, mob *ZoneMonster, monEXP uint64, mobLevel uint8) {
	if h == nil || player == nil || player.Char == nil || player.Pet == nil || mob == nil || monEXP == 0 {
		return
	}
	// Anti-AFK: no gana EXP si el dueño está muerto, en MiniHouse o en Booth
	if player.State == 3 || h.isPlayerInMiniHouse(player) || player.ActiveBooth != nil {
		return
	}
	pet := player.Pet
	pet.mu.RLock()
	petReg := pet.PetRegNum
	petLvl := int(pet.Level)
	pet.mu.RUnlock()

	if !mob.HasPetDamage(player.Char.ID, petReg) {
		return
	}

	// 40% de la EXP base del mob (bonus sin restar al dueño)
	gain := uint64(math.Round(float64(monEXP) * 0.40))
	if diff := petLvl - int(mobLevel); diff >= 10 {
		gain = gain / 4
	} else if diff >= 5 {
		gain = gain / 2
	}
	if gain < 1 {
		gain = 1
	}

	maxCap := h.petMaxLevel()
	if int(player.Char.Level) < maxCap {
		maxCap = int(player.Char.Level)
	}
	if maxCap < 1 {
		maxCap = 1
	}

	leveledUp := false
	pet.mu.Lock()
	pet.Exp += gain
	pet.UIDirty = true
	nextExp := h.dataStore.PetStore.NextExpForLevel(int(pet.Level), h.petMaxLevel())
	for nextExp > 0 && pet.Exp >= nextExp {
		if int(pet.Level) >= maxCap {
			// Frena en 99% hasta que el dueño suba de nivel
			if pet.Exp >= nextExp {
				pet.Exp = nextExp - 1
			}
			break
		}
		pet.Exp -= nextExp
		pet.Level++
		leveledUp = true
		stats := h.dataStore.PetStore.ComputeStats(pet.PupIDX, int(pet.Level))
		pet.MaxHP = stats.MaxHP
		pet.CurHP = stats.MaxHP
		pet.MaxSP = stats.MaxSP
		pet.CurSP = stats.MaxSP
		pet.MinDmg = stats.MinDmg
		pet.MaxDmg = stats.MaxDmg
		pet.Def = stats.Def
		pet.MDef = stats.MDef
		pet.HitRate = stats.HitRate
		pet.Evasion = stats.Evasion
		pet.CritRate = stats.CritRate
		pet.AttackRange = stats.AttackRange
		pet.AttackSpeedMs = stats.AttackSpeedMs
		pet.HPRegen = stats.HPRegen
		pet.SPRegen = stats.SPRegen
		pet.Role = stats.Role
		pet.HPChangeOrder++
		nextExp = h.dataStore.PetStore.NextExpForLevel(int(pet.Level), h.petMaxLevel())
	}
	pet.NextExp = nextExp
	saveLvl := pet.Level
	saveExp := pet.Exp
	saveHP := pet.CurHP
	saveSP := pet.CurSP
	saveMode := pet.CombatMode
	pet.mu.Unlock()

	if h.charRepo != nil && petReg > 0 {
		_ = h.charRepo.SavePetCombatState(int(petReg), saveLvl, saveExp, saveHP, saveSP, saveMode)
	}
	if leveledUp {
		// Emitir PROTO_NC_BAT_SUMEONELEVELUP_CMD (0x240D) + baile de celebración (800000)
		if player.CurrentMap != nil {
			pet.mu.RLock()
			lvPetHandle := pet.Handle
			px, py := pet.X, pet.Y
			pet.mu.RUnlock()
			someoneLv := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SUMEONELEVELUP_CMD)
			someoneLv.WriteUint16(lvPetHandle)
			someoneLv.WriteUint16(mob.Handle)
			player.CurrentMap.Broadcast(someoneLv, 0)
			emitPetEventCode(player.CurrentMap, lvPetHandle, px, py, 800000)
			h.broadcastPetTargetInfoRefresh(player.CurrentMap, lvPetHandle)
		}
		h.SendPetUISync(player)
	}
}
