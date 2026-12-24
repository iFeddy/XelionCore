package zone

import (
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// EmitSkillWarpCmd emite PROTO_NC_SKILL_WARP_CMD (0x4828, 20 bytes exactos):
// Object[2] + FromX[4] + FromY[4] + ToX[4] + ToY[4] + SkillID[2].
func EmitSkillWarpCmd(zMap *ZoneMap, handle uint16, fromX, fromY, toX, toY int32, skillID uint16) {
	if zMap == nil || handle == 0 {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_WARP_CMD)
	pw.WriteUint16(handle)
	pw.WriteInt32(fromX)
	pw.WriteInt32(fromY)
	pw.WriteInt32(toX)
	pw.WriteInt32(toY)
	pw.WriteUint16(skillID)
	if zMap.grid != nil {
		zMap.grid.BroadcastAOI(pw, int(toX), int(toY), 0)
	} else {
		zMap.Broadcast(pw, 0)
	}
}

// EmitSkillJumpCmd emite PROTO_NC_SKILL_JUMP_CMD (0x482D, 21 bytes exactos):
// NObject[2] + FromX[4] + FromY[4] + ToX[4] + ToY[4] + NDirect[1] + SkillID[2].
func EmitSkillJumpCmd(zMap *ZoneMap, handle uint16, fromX, fromY, toX, toY int32, dir uint8, skillID uint16) {
	if zMap == nil || handle == 0 {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_JUMP_CMD)
	pw.WriteUint16(handle)
	pw.WriteInt32(fromX)
	pw.WriteInt32(fromY)
	pw.WriteInt32(toX)
	pw.WriteInt32(toY)
	pw.WriteByte(dir)
	pw.WriteUint16(skillID)
	if zMap.grid != nil {
		zMap.grid.BroadcastAOI(pw, int(toX), int(toY), 0)
	} else {
		zMap.Broadcast(pw, 0)
	}
}

// ExecuteSkillDisplacement ejecuta skills de desplazamiento oficial:
// SS_TELEPORT (4), SS_WARPING (25), SS_DASH (36), SS_DASH2 (38), SS_JWALK (43),
// SS_JUMP (58), SS_MOVE_CHR (67), SS_HIDE_CHR_START (68), SS_HIDE_CHR_END (69),
// SS_RECALL (70) y SS_EXT_SUDDEN_SLASH (78).
func (h *Handler) ExecuteSkillDisplacement(caster *ZonePlayer, target GridEntity, skill *SkillDef, destX, destY int32) bool {
	if caster == nil || caster.Char == nil || caster.CurrentMap == nil || skill == nil {
		return false
	}
	zMap := caster.CurrentMap
	fromX, fromY := int32(caster.Char.XPos), int32(caster.Char.YPos)

	// SS_HIDE_CHR_START (68) / SS_HIDE_CHR_END (69): visibilidad temporal durante animación de salto/dash
	if skill.HasSpecial(SS_HIDE_CHR_START) {
		caster.IsHiddenSkill = true
		brk := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
		brk.WriteUint16(caster.MapObjectID)
		if zMap.grid != nil {
			zMap.grid.BroadcastAOI(brk, int(fromX), int(fromY), caster.MapObjectID)
		} else {
			zMap.Broadcast(brk, caster.MapObjectID)
		}
	}
	if skill.HasSpecial(SS_HIDE_CHR_END) {
		caster.IsHiddenSkill = false
		spawnSelf := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD)
		caster.WriteCharacterDisplay(spawnSelf)
		if zMap.grid != nil {
			zMap.grid.BroadcastAOI(spawnSelf, int(fromX), int(fromY), caster.MapObjectID)
		} else {
			zMap.Broadcast(spawnSelf, caster.MapObjectID)
		}
	}

	// SS_EXT_SUDDEN_SLASH (78): teletransporte detrás del objetivo usando su BodySize real
	if skill.HasSpecial(SS_EXT_SUDDEN_SLASH) && target != nil {
		tx, ty := target.GetPosition()
		dx := float64(tx - int(fromX))
		dy := float64(ty - int(fromY))
		dist := math.Hypot(dx, dy)
		offset := 30.0
		if mob, ok := target.(*ZoneMonster); ok && mob != nil && mob.BodySize() > 0 {
			offset = float64(mob.BodySize())
		}
		if dist > 1 {
			destX = int32(math.Round(float64(tx) + (dx/dist)*offset))
			destY = int32(math.Round(float64(ty) + (dy/dist)*offset))
		} else {
			destX, destY = int32(tx), int32(ty)
		}
	}

	// SS_RECALL (70): atrae al objetivo aliado hacia el caster o retorna al caster al punto de destino
	if skill.HasSpecial(SS_RECALL) {
		if tp, ok := target.(*ZonePlayer); ok && tp != nil && tp.Char != nil && tp != caster {
			oldX, oldY := int32(tp.Char.XPos), int32(tp.Char.YPos)
			if zMap.IsPositionWalkable(float64(fromX), float64(fromY)) {
				tp.Char.XPos = int(fromX)
				tp.Char.YPos = int(fromY)
				if zMap.grid != nil {
					zMap.grid.UpdateEntityPosition(tp, int(fromX), int(fromY))
				}
				EmitSkillWarpCmd(zMap, tp.MapObjectID, oldX, oldY, fromX, fromY, skill.ID)
				return true
			}
		}
	}

	// Validar destino contra .shbd si está disponible
	if destX == 0 && destY == 0 {
		return false
	}
	if !zMap.IsPositionWalkable(float64(destX), float64(destY)) {
		return false
	}

	caster.Char.XPos = int(destX)
	caster.Char.YPos = int(destY)
	if zMap.grid != nil {
		zMap.grid.UpdateEntityPosition(caster, int(destX), int(destY))
	}

	// SS_JUMP (58) / SS_JWALK (43): emitir PROTO_NC_SKILL_JUMP_CMD (0x482D, 21B)
	if skill.HasSpecial(SS_JUMP) || skill.HasSpecial(SS_JWALK) {
		EmitSkillJumpCmd(zMap, caster.MapObjectID, fromX, fromY, destX, destY, caster.Rotation, skill.ID)
		return true
	}

	// SS_TELEPORT (4), SS_WARPING (25), SS_DASH (36), SS_DASH2 (38), SS_MOVE_CHR (67), SS_EXT_SUDDEN_SLASH (78)
	if skill.HasSpecial(SS_TELEPORT) || skill.HasSpecial(SS_WARPING) || skill.HasSpecial(SS_DASH) ||
		skill.HasSpecial(SS_DASH2) || skill.HasSpecial(SS_MOVE_CHR) || skill.HasSpecial(SS_EXT_SUDDEN_SLASH) ||
		skill.HasSpecial(SS_RECALL) || skill.EffectType == SE_TELEPORT {
		EmitSkillWarpCmd(zMap, caster.MapObjectID, fromX, fromY, destX, destY, skill.ID)
		return true
	}
	return false
}

// CalcSpecialPercentHeal calcula curaciones porcentuales y de área genuinas de SkillSpecial:
// SS_WHOLEHEALAMOUNT (5, plano), SS_DIEHPUP (11), SS_HEALFRIENDRATE (50) y SS_EXT_KAREN_HEAL_RATE (76).
// Usa exclusivamente escala permille (/1000) oficial de ActiveSkill.shn y excluye skills ofensivas
// (SS_THHPUP/SS_HPUPRATE de PowerDrain y SS_HPRATE de ECrabAtkSkill).
func CalcSpecialPercentHeal(skill *SkillDef, targetMaxHP int) int {
	if skill == nil || targetMaxHP <= 0 {
		return 0
	}
	if v := skill.SpecialVal(SS_WHOLEHEALAMOUNT); v > 0 {
		return v
	}
	for _, spIdx := range []int{SS_HEALFRIENDRATE, SS_EXT_KAREN_HEAL_RATE, SS_DIEHPUP} {
		if rate := skill.SpecialVal(spIdx); rate > 0 {
			return (targetMaxHP * rate) / 1000
		}
	}
	return 0
}

// ApplySkillCoreSpecials ejecuta los efectos especiales core de Fase 29G-1 sobre impacto/casteo:
// - SS_HPCONVERTSP (16): convierte HP del caster en SP (0x240E + 0x240F 4B exactos)
// - SS_MANABURN (6): quema SP del objetivo y retorna daño extra real (0x240F 4B exactos)
// - SS_STEALENCHANT (15): con probabilidad SpecialValue permille (ej. 500 = 50%), roba 1 buff DA_GOOD
//   de jugador o monstruo preservando tiempo restante y emitiendo 0x2428 (6B) + 0x2429 (8B) + 0x2427 (6B)
// - SS_THHPUP (10) / SS_HPUPRATE (17): robo/curación al CASTER tras golpear (PowerDrain01..03)
// - SS_SUCKHP (72): robo de vida proporcional al daño infligido
func (h *Handler) ApplySkillCoreSpecials(caster *ZonePlayer, target GridEntity, skill *SkillDef, dealtDamage int) int {
	if caster == nil || caster.Char == nil || skill == nil {
		return 0
	}
	extraDmg := 0
	casterMaxHP := int(caster.EffectiveMaxHP())
	if casterMaxHP <= 0 {
		casterMaxHP = caster.MaxHP
	}
	casterMaxSP := int(caster.EffectiveMaxSP())
	if casterMaxSP <= 0 {
		casterMaxSP = caster.MaxSP
	}

	// 1. SS_HPCONVERTSP (16): convierte HP del caster en SP
	if v := skill.SpecialVal(SS_HPCONVERTSP); v > 0 {
		hpCost := v
		if caster.Char.CurHP > hpCost+1 {
			caster.Char.CurHP -= hpCost
			caster.Char.CurSP += hpCost
			if casterMaxSP > 0 && caster.Char.CurSP > casterMaxSP {
				caster.Char.CurSP = casterMaxSP
			}
			if caster.Client != nil {
				hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
				hpCmd.WriteUint32(uint32(caster.Char.CurHP))
				hpCmd.WriteUint16(caster.NextHPChangeOrder())
				_ = caster.Client.SendPacket(hpCmd)

				// PROTO_NC_BAT_SPCHANGE_CMD (0x240F) = 4 bytes exactos según Zone.pdb
				spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
				spCmd.WriteUint32(uint32(caster.Char.CurSP))
				_ = caster.Client.SendPacket(spCmd)
			}
		}
	}

	// 2. SS_MANABURN (6): quema SP del objetivo y devuelve daño adicional a aplicar sobre su HP
	if burnVal := skill.SpecialVal(SS_MANABURN); burnVal > 0 && target != nil {
		if tp, ok := target.(*ZonePlayer); ok && tp.Char != nil {
			drained := burnVal
			if drained > tp.Char.CurSP {
				drained = tp.Char.CurSP
			}
			if drained > 0 {
				tp.Char.CurSP -= drained
				extraDmg += drained
				if tp.Client != nil {
					// PROTO_NC_BAT_SPCHANGE_CMD (0x240F) = 4 bytes exactos según Zone.pdb
					spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
					spCmd.WriteUint32(uint32(tp.Char.CurSP))
					_ = tp.Client.SendPacket(spCmd)
				}
			}
		} else {
			extraDmg += burnVal
		}
	}

	// 3. SS_STEALENCHANT (15): SpecialValue = probabilidad permille (ej. StealEnchant01 = 500 = 50%).
	// Roba 1 buff DA_GOOD de jugador o monstruo preservando tiempo restante y emitiendo paquetes PDB exactos.
	if stealChance := skill.SpecialVal(SS_STEALENCHANT); stealChance > 0 && target != nil {
		if stealChance >= 1000 || rand.Intn(1000) < stealChance {
			var cat *SkillCatalog
			if h != nil && h.dataStore != nil {
				cat = h.dataStore.SkillCatalog
			}
			isGoodBuff := func(st *ActiveAbState) bool {
				if st == nil || !st.IsBuff {
					return false
				}
				if cat != nil {
					if def := cat.LookupAbStateByIndex(st.ID); def != nil {
						return def.DispelIndex == DA_GOOD
					}
				}
				return true
			}
			now := time.Now()
			var stolen *ActiveAbState
			switch te := target.(type) {
			case *ZonePlayer:
				if te != nil && te != caster {
					ids := make([]uint16, 0, len(te.ActiveStates))
					for id, st := range te.ActiveStates {
						if isGoodBuff(st) {
							ids = append(ids, id)
						}
					}
					sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
					if len(ids) > 0 {
						chosen := te.ActiveStates[ids[0]]
						copySt := *chosen
						stolen = &copySt
						notifyRemovePlayerAbState(te, te.CurrentMap, chosen.ID)
						te.RecalculateAbStateStats()
					}
				}
			case *ZoneMonster:
				if te != nil {
					te.mu.Lock()
					ids := make([]uint16, 0, len(te.ActiveStates))
					for id, st := range te.ActiveStates {
						if isGoodBuff(st) {
							ids = append(ids, id)
						}
					}
					sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
					if len(ids) > 0 {
						chosen := te.ActiveStates[ids[0]]
						copySt := *chosen
						stolen = &copySt
						delete(te.ActiveStates, chosen.ID)
					}
					te.mu.Unlock()
					if stolen != nil && caster.CurrentMap != nil {
						resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
						resetCmd.WriteUint16(te.Handle)
						resetCmd.WriteUint32(uint32(stolen.ID))
						caster.CurrentMap.Broadcast(resetCmd, 0)
					}
				}
			}
			if stolen != nil {
				remain := stolen.Duration
				if !stolen.ExpiresAt.IsZero() {
					if r := stolen.ExpiresAt.Sub(now); r > 0 {
						remain = r
					} else {
						remain = time.Second
					}
				}
				if remain <= 0 {
					remain = 5 * time.Second
				}
				stolen.CasterHandle = caster.MapObjectID
				stolen.EnchantFrom = EF_JUSTENCHANTSTEALENCHANT
				stolen.Duration = remain
				stolen.ExpiresAt = now.Add(remain)
				caster.AddAbState(stolen)
				if h != nil {
					h.syncPlayerAbStateParams(caster)
				} else {
					caster.RecalculateAbStateStats()
				}
				// PROTO_NC_BAT_ABSTATEINFORM_CMD (0x2429, 8B unicast) + PROTO_NC_BAT_ABSTATESET_CMD (0x2427, 6B AOI)
				if caster.Client != nil {
					inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
					inform.WriteUint32(uint32(stolen.ID))
					inform.WriteUint32(uint32(remain.Milliseconds()))
					_ = caster.Client.SendPacket(inform)
				}
				if caster.CurrentMap != nil {
					setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
					setCmd.WriteUint16(caster.MapObjectID)
					setCmd.WriteUint32(uint32(stolen.ID))
					caster.CurrentMap.broadcastSkillAOI(setCmd, caster.MapObjectID, caster.MapObjectID)
				}
			}
		}
	}

	// 4. SS_THHPUP (10) / SS_HPUPRATE (17) (ej. PowerDrain01..03): cura al CASTER al golpear
	if dealtDamage > 0 && (skill.HasSpecial(SS_THHPUP) || skill.HasSpecial(SS_HPUPRATE)) {
		chance := skill.SpecialVal(SS_HPUPRATE)
		if chance <= 0 || chance >= 1000 || rand.Intn(1000) < chance {
			heal := skill.SpecialVal(SS_THHPUP)
			if heal <= 0 && chance > 0 && casterMaxHP > 0 {
				heal = (casterMaxHP * chance) / 1000
			}
			if heal > 0 {
				caster.Char.CurHP += heal
				if casterMaxHP > 0 && caster.Char.CurHP > casterMaxHP {
					caster.Char.CurHP = casterMaxHP
				}
				if caster.Client != nil {
					hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
					hpCmd.WriteUint32(uint32(caster.Char.CurHP))
					hpCmd.WriteUint16(caster.NextHPChangeOrder())
					_ = caster.Client.SendPacket(hpCmd)
				}
			}
		}
	}

	// 5. SS_SUCKHP (72): robo de vida (heal = dealtDamage * SpecialValue / 1000)
	if suckRate := skill.SpecialVal(SS_SUCKHP); suckRate > 0 && dealtDamage > 0 {
		heal := (dealtDamage * suckRate) / 1000
		if heal < 1 {
			heal = 1
		}
		caster.Char.CurHP += heal
		if casterMaxHP > 0 && caster.Char.CurHP > casterMaxHP {
			caster.Char.CurHP = casterMaxHP
		}
		if caster.Client != nil {
			hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
			hpCmd.WriteUint32(uint32(caster.Char.CurHP))
			hpCmd.WriteUint16(caster.NextHPChangeOrder())
			_ = caster.Client.SendPacket(hpCmd)
		}
	}

	return extraDmg
}

// ApplySkillDispelOrCure implementa el motor completo de los 13 especiales oficiales de Dispel/Cure
// verificados en re/XelZone.exe (so_SkillCure @ 0x0042C594) y data/ActiveSkill.shn:
//   - SS_CURE (2): remueve DA_DISEASE (3) o DA_POISON (4) con StateGrade <= SpecialValue
//   - SS_DISPEL (3), SS_DISPELALL (8), SS_DISPELONE (9), SS_DISPELRANDOM (26): modo de remoción + tope de grado
//   - SS_DISPELDEBUFF (20), SS_DISPELCURSE (21), SS_DISPELPOISON (22), SS_DISPELDISEASE (23),
//     SS_DISPELDEEPER (35), SS_DISPELBUFF (37): filtros estrictos por DispelAttr
//   - SS_BOMBDISPELALL (48): remueve y detona todos los estados DA_BOMB (10) / IsBomb
//   - SS_DISPELABSTATE (65): remueve el AbState específico (por índice o RawID vía LookupAbStateByAnyID)
//
// Opera sobre *ZonePlayer y *ZoneMonster emitiendo 0x2429(0) + 0x2428.
func (h *Handler) ApplySkillDispelOrCure(caster *ZonePlayer, target GridEntity, skill *SkillDef) bool {
	if target == nil || skill == nil {
		return false
	}
	var cat *SkillCatalog
	if h != nil && h.dataStore != nil {
		cat = h.dataStore.SkillCatalog
	}

	allowedAttr := make(map[int]int) // DispelAttr -> maxGrade (0 = sin límite)
	modeAll := false
	modeOne := false
	modeRandom := false
	modeVal := 0
	bombDispel := false
	var specificAbIDs []uint16
	hasCureSpecial := false

	for _, sp := range skill.Specials {
		switch sp.Index {
		case SS_CURE:
			hasCureSpecial = true
			allowedAttr[DA_DISEASE] = sp.Value
			allowedAttr[DA_POISON] = sp.Value
			if sp.Value > 0 {
				modeVal = sp.Value
			}
			modeAll = true
		case SS_DISPELDEBUFF:
			allowedAttr[DA_DEBUFF] = sp.Value
		case SS_DISPELCURSE:
			allowedAttr[DA_CURSE] = sp.Value
		case SS_DISPELPOISON:
			allowedAttr[DA_POISON] = sp.Value
		case SS_DISPELDISEASE:
			allowedAttr[DA_DISEASE] = sp.Value
		case SS_DISPELDEEPER:
			allowedAttr[DA_DEEPER] = sp.Value
		case SS_DISPELBUFF:
			allowedAttr[DA_GOOD] = sp.Value
		case SS_DISPELALL:
			modeAll = true
			if sp.Value > 0 {
				modeVal = sp.Value
			}
		case SS_DISPELONE:
			modeOne = true
			if sp.Value > 0 {
				modeVal = sp.Value
			}
		case SS_DISPELRANDOM:
			modeRandom = true
			if sp.Value > 0 {
				modeVal = sp.Value
			}
		case SS_DISPEL:
			modeOne = true
			if sp.Value > 0 {
				modeVal = sp.Value
			}
		case SS_BOMBDISPELALL:
			bombDispel = true
		case SS_DISPELABSTATE:
			if sp.Value > 0 {
				specificAbIDs = append(specificAbIDs, uint16(sp.Value))
			}
		}
	}

	hasAnyExplicit := hasCureSpecial || len(allowedAttr) > 0 || modeAll || modeOne || modeRandom || bombDispel || len(specificAbIDs) > 0
	if !hasAnyExplicit {
		if skill.EffectType == SE_CURE {
			allowedAttr[DA_DISEASE] = 0
			allowedAttr[DA_POISON] = 0
			modeOne = true
		} else if skill.EffectType == SE_DISPEL && !skill.HasSpecial(SS_STEALENCHANT) {
			modeOne = true
		} else {
			return false
		}
	}

	// Determinar filtro por defecto cuando se usa SS_DISPELALL/ONE/RANDOM sin filtro explícito de DispelAttr
	defaultFilterDebuff := false
	defaultFilterBuff := false
	if len(allowedAttr) == 0 && !bombDispel && len(specificAbIDs) == 0 {
		if tp, ok := target.(*ZonePlayer); ok && caster != nil && (tp == caster || arePlayersInSameParty(caster, tp)) {
			defaultFilterDebuff = true
		} else {
			defaultFilterBuff = true
		}
	}

	// Pre-resolver IDs de SS_DISPELABSTATE (65) aceptando tanto AbStataIndex (0..791) como RawID de AbState.shn
	specificIndexSet := make(map[uint16]bool, len(specificAbIDs)*2)
	for _, rawOrIdx := range specificAbIDs {
		specificIndexSet[rawOrIdx] = true
		if cat != nil {
			if def := cat.AbStateByRawID[rawOrIdx]; def != nil {
				specificIndexSet[def.ID] = true
			}
			if def := cat.AbStateByIndex[rawOrIdx]; def != nil {
				specificIndexSet[def.ID] = true
			}
		}
	}

	stateMatches := func(id uint16, st *ActiveAbState) (match bool, isBombMatch bool) {
		if st == nil {
			return false, false
		}
		if len(specificIndexSet) > 0 && specificIndexSet[id] {
			return true, false
		}
		var dispAttr int = -1
		grade := st.StateGrade
		if cat != nil {
			if def := cat.LookupAbStateByIndex(id); def != nil {
				dispAttr = def.DispelIndex
				if grade == 0 {
					grade = int(def.StateGrade)
				}
			}
		}
		if dispAttr < 0 {
			if st.IsBomb {
				dispAttr = DA_BOMB
			} else if st.IsBuff && !st.IsDebuff {
				dispAttr = DA_GOOD
			} else {
				dispAttr = DA_DEBUFF
			}
		}
		if bombDispel && (st.IsBomb || dispAttr == DA_BOMB) {
			return true, true
		}
		if len(allowedAttr) > 0 {
			if maxG, ok := allowedAttr[dispAttr]; ok {
				capG := maxG
				if capG <= 0 {
					capG = modeVal
				}
				if capG <= 0 || grade <= capG {
					return true, false
				}
			}
			return false, false
		}
		if defaultFilterDebuff {
			isDebuff := dispAttr == DA_DEBUFF || dispAttr == DA_DISEASE || dispAttr == DA_POISON ||
				dispAttr == DA_CURSE || dispAttr == DA_STUN || dispAttr == DA_FEAR || dispAttr == DA_DEEPER || dispAttr == DA_BOMB
			if isDebuff && (modeVal <= 0 || grade <= modeVal) {
				return true, false
			}
		}
		if defaultFilterBuff {
			if (dispAttr == DA_GOOD || (skill.HasSpecial(SS_DETECT) && dispAttr == DA_HIDE)) && (modeVal <= 0 || grade <= modeVal) {
				return true, false
			}
		}
		return false, false
	}

	type cand struct {
		id     uint16
		st     *ActiveAbState
		isBomb bool
	}

	selectCandidates := func(states map[uint16]*ActiveAbState) []cand {
		var list []cand
		for id, st := range states {
			if m, b := stateMatches(id, st); m {
				list = append(list, cand{id: id, st: st, isBomb: b})
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i].id < list[j].id })
		if len(list) == 0 {
			return nil
		}
		if bombDispel || modeAll || len(specificIndexSet) > 0 {
			return list
		}
		if modeRandom {
			idx := rand.Intn(len(list))
			return []cand{list[idx]}
		}
		if modeOne {
			return list[:1]
		}
		return list
	}

	switch te := target.(type) {
	case *ZonePlayer:
		if len(te.ActiveStates) == 0 {
			return false
		}
		chosen := selectCandidates(te.ActiveStates)
		if len(chosen) == 0 {
			return false
		}
		for _, c := range chosen {
			notifyRemovePlayerAbState(te, te.CurrentMap, c.id)
			if c.isBomb && te.CurrentMap != nil {
				DetonateBombAbState(h, te.CurrentMap, te, c.st)
			}
		}
		if h != nil {
			h.syncPlayerAbStateParams(te)
		} else {
			te.RecalculateAbStateStats()
		}
		return true

	case *ZoneMonster:
		te.mu.Lock()
		chosen := selectCandidates(te.ActiveStates)
		for _, c := range chosen {
			delete(te.ActiveStates, c.id)
		}
		te.mu.Unlock()
		if len(chosen) == 0 {
			return false
		}
		var zMap *ZoneMap
		if caster != nil {
			zMap = caster.CurrentMap
		}
		for _, c := range chosen {
			if zMap != nil {
				resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
				resetCmd.WriteUint16(te.Handle)
				resetCmd.WriteUint32(uint32(c.id))
				zMap.Broadcast(resetCmd, 0)
				if c.isBomb {
					DetonateBombAbState(h, zMap, te, c.st)
				}
			}
		}
		return true
	}

	return false
}
