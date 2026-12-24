package zone

import (
	"math"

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
	}
	if skill.HasSpecial(SS_HIDE_CHR_END) {
		caster.IsHiddenSkill = false
	}

	// SS_EXT_SUDDEN_SLASH (78): teletransporte detrás del objetivo
	if skill.HasSpecial(SS_EXT_SUDDEN_SLASH) && target != nil {
		tx, ty := target.GetPosition()
		dx := float64(tx - int(fromX))
		dy := float64(ty - int(fromY))
		dist := math.Hypot(dx, dy)
		if dist > 1 {
			destX = int32(math.Round(float64(tx) + (dx/dist)*35.0))
			destY = int32(math.Round(float64(ty) + (dy/dist)*35.0))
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

	// SS_JUMP (58) / SS_JWALK (43): emitir PROTO_NC_SKILL_JUMP_CMD (0x482D)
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

// CalcSpecialPercentHeal calcula curaciones porcentuales y especiales de SkillSpecial:
// SS_WHOLEHEALAMOUNT (5), SS_THHPUP (10), SS_DIEHPUP (11), SS_HPUPRATE (17),
// SS_HPRATE (39), SS_HEALFRIENDRATE (50) y SS_EXT_KAREN_HEAL_RATE (76).
func CalcSpecialPercentHeal(skill *SkillDef, targetMaxHP int) int {
	if skill == nil || targetMaxHP <= 0 {
		return 0
	}
	if v := skill.SpecialVal(SS_WHOLEHEALAMOUNT); v > 0 {
		return v
	}
	for _, spIdx := range []int{SS_THHPUP, SS_DIEHPUP, SS_HPUPRATE, SS_HPRATE, SS_HEALFRIENDRATE, SS_EXT_KAREN_HEAL_RATE} {
		if rate := skill.SpecialVal(spIdx); rate > 0 {
			// Escala permille (1..1000) o porcentaje si <= 100
			if rate <= 100 {
				return (targetMaxHP * rate) / 100
			}
			return (targetMaxHP * rate) / 1000
		}
	}
	return 0
}

// ApplySkillCoreSpecials ejecuta los efectos especiales core de Fase 29G-1 sobre impacto/casteo:
// - SS_HPCONVERTSP (16): convierte HP del caster en SP
// - SS_MANABURN (6): quema SP del objetivo y convierte en daño
// - SS_STEALENCHANT (15): roba buffs DA_GOOD del objetivo enemigo al caster
// - SS_SUCKHP (72): robo de vida proporcional al daño infligido
func (h *Handler) ApplySkillCoreSpecials(caster *ZonePlayer, target GridEntity, skill *SkillDef, dealtDamage int) int {
	if caster == nil || caster.Char == nil || skill == nil {
		return 0
	}
	extraDmg := 0

	// 1. SS_HPCONVERTSP (16): convierte HP del caster en SP
	if v := skill.SpecialVal(SS_HPCONVERTSP); v > 0 {
		hpCost := v
		if caster.Char.CurHP > hpCost+1 {
			caster.Char.CurHP -= hpCost
			caster.Char.CurSP += hpCost
			if caster.Char.CurSP > caster.MaxSP {
				caster.Char.CurSP = caster.MaxSP
			}
			if caster.Client != nil {
				hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
				hpCmd.WriteUint32(uint32(caster.Char.CurHP))
				hpCmd.WriteUint16(caster.NextHPChangeOrder())
				_ = caster.Client.SendPacket(hpCmd)

				spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
				spCmd.WriteUint32(uint32(caster.Char.CurSP))
				spCmd.WriteUint16(caster.NextHPChangeOrder())
				_ = caster.Client.SendPacket(spCmd)
			}
		}
	}

	// 2. SS_MANABURN (6): quema SP del objetivo y suma daño proporcional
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
					spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
					spCmd.WriteUint32(uint32(tp.Char.CurSP))
					spCmd.WriteUint16(tp.NextHPChangeOrder())
					_ = tp.Client.SendPacket(spCmd)
				}
			}
		} else {
			extraDmg += burnVal
		}
	}

	// 3. SS_STEALENCHANT (15): roba hasta SpecialValue buffs DA_GOOD del objetivo enemigo al caster
	if stealCount := skill.SpecialVal(SS_STEALENCHANT); stealCount > 0 && target != nil {
		if tp, ok := target.(*ZonePlayer); ok && tp != nil && tp != caster {
			stolen := 0
			var toSteal []*ActiveAbState
			for _, st := range tp.ActiveStates {
				if st == nil || !st.IsBuff {
					continue
				}
				toSteal = append(toSteal, st)
				stolen++
				if stolen >= stealCount {
					break
				}
			}
			for _, st := range toSteal {
				tp.RemoveAbState(st.ID)
				if tp.CurrentMap != nil {
					resetPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_NOEFFECT_CMD)
					resetPkt.WriteUint16(tp.MapObjectID)
					resetPkt.WriteUint16(st.ID)
					tp.CurrentMap.Broadcast(resetPkt, 0)
				}
				clone := *st
				clone.CasterHandle = caster.MapObjectID
				caster.AddAbState(&clone)
				if caster.CurrentMap != nil {
					setPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
					setPkt.WriteUint16(caster.MapObjectID)
					setPkt.WriteUint16(clone.ID)
					setPkt.WriteUint16(uint16(clone.Level))
					setPkt.WriteUint32(uint32(clone.Duration.Milliseconds()))
					caster.CurrentMap.Broadcast(setPkt, 0)
				}
			}
			if len(toSteal) > 0 {
				tp.RecalculateAbStateStats()
				caster.RecalculateAbStateStats()
			}
		}
	}

	// 4. SS_SUCKHP (72): robo de vida (heal = dealtDamage * SpecialValue / 1000)
	if suckRate := skill.SpecialVal(SS_SUCKHP); suckRate > 0 && dealtDamage > 0 {
		heal := (dealtDamage * suckRate) / 1000
		if heal < 1 {
			heal = 1
		}
		caster.Char.CurHP += heal
		if caster.Char.CurHP > caster.MaxHP {
			caster.Char.CurHP = caster.MaxHP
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
