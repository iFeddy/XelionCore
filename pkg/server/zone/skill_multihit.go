package zone

import (
	"math/rand"
	"sort"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// PendingMultiHit representa un impacto diferido de MultiHitType.shn (re/XelZone.exe @ 0x004C0FF0)
// encolado para ejecutarse en MapGameLoop.tick100ms al cumplirse ExecuteAt.
type PendingMultiHit struct {
	SkillID     uint16
	SkillDef    *SkillDef
	CastIndex   uint16
	IsField     bool
	TargetObj   uint16
	FldX        int32
	FldY        int32
	MapID       string
	EmpDmg      uint8
	EmpKeep     uint8
	SoulDmgRate int
	Element     MultiHitElementDef
	ExecuteAt   time.Time
}

// GetMultiHitElements devuelve los golpes ordenados por HitTime (ms) desde MultiHitType.shn
// para una skill con HitID != 0.
func (h *Handler) GetMultiHitElements(skill *SkillDef) []MultiHitElementDef {
	if h == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil || skill == nil || skill.HitID == 0 {
		return nil
	}
	elems := h.dataStore.SkillCatalog.MultiHitsByID[skill.HitID]
	if len(elems) == 0 {
		return nil
	}
	out := make([]MultiHitElementDef, len(elems))
	copy(out, elems)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].HitTime < out[j].HitTime
	})
	return out
}

// EnqueueMultiHits encola todos los golpes de MultiHitType.shn para una skill con HitID != 0.
// Los golpes con HitTime == 0 se ejecutan de inmediato; los posteriores se procesan en tick100ms.
// Retorna true si la skill tenía entradas MultiHit y fue delegada a este motor.
func (h *Handler) EnqueueMultiHits(
	player *ZonePlayer,
	skillDef *SkillDef,
	castIndex uint16,
	isField bool,
	targetObj uint16,
	fldX, fldY int32,
	empDmg, empKeep uint8,
	soulDmgRate int,
	now time.Time,
) bool {
	if player == nil || player.CurrentMap == nil || skillDef == nil || skillDef.HitID == 0 {
		return false
	}
	elems := h.GetMultiHitElements(skillDef)
	if len(elems) == 0 {
		return false
	}
	if soulDmgRate <= 0 {
		soulDmgRate = 1000
	}

	mapID := player.CurrentMap.MapID
	for _, elem := range elems {
		mh := &PendingMultiHit{
			SkillID:     skillDef.ID,
			SkillDef:    skillDef,
			CastIndex:   castIndex,
			IsField:     isField,
			TargetObj:   targetObj,
			FldX:        fldX,
			FldY:        fldY,
			MapID:       mapID,
			EmpDmg:      empDmg,
			EmpKeep:     empKeep,
			SoulDmgRate: soulDmgRate,
			Element:     elem,
			ExecuteAt:   now.Add(time.Duration(elem.HitTime) * time.Millisecond),
		}
		if elem.HitTime == 0 {
			h.executeOneMultiHit(player, mh)
		} else {
			player.PendingMultiHits = append(player.PendingMultiHits, mh)
		}
	}
	return true
}

// TickPendingMultiHits ejecuta en tick100ms los golpes pendientes de MultiHitType.shn cuyo ExecuteAt llegó.
// Aborta y limpia toda la cola si el caster murió o cambió de mapa.
func (h *Handler) TickPendingMultiHits(player *ZonePlayer, now time.Time) {
	if player == nil || len(player.PendingMultiHits) == 0 {
		return
	}
	if player.Char == nil || player.State == 3 || player.Char.CurHP <= 0 || player.CurrentMap == nil {
		player.PendingMultiHits = nil
		return
	}

	curMapID := player.CurrentMap.MapID
	remaining := player.PendingMultiHits[:0]
	for _, mh := range player.PendingMultiHits {
		if mh == nil {
			continue
		}
		if mh.MapID != curMapID {
			// El caster cambió de mapa: abortar golpes pendientes de otro mapa
			continue
		}
		if now.Before(mh.ExecuteAt) {
			remaining = append(remaining, mh)
			continue
		}
		h.executeOneMultiHit(player, mh)
		// Si el caster murió durante el impacto, descartar los golpes restantes
		if player.State == 3 || player.Char.CurHP <= 0 {
			player.PendingMultiHits = nil
			return
		}
	}
	if len(remaining) == 0 {
		player.PendingMultiHits = nil
	} else {
		player.PendingMultiHits = remaining
	}
}

// executeOneMultiHit resuelve un golpe individual de MultiHitType.shn aplicando DmgRate,
// AreaSkill.shn (con AS_Step del elemento), AbIndex/AbStr/AbRate propio del golpe y emitiendo
// PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD (0x2452).
func (h *Handler) executeOneMultiHit(player *ZonePlayer, mh *PendingMultiHit) {
	if player == nil || player.CurrentMap == nil || mh == nil || mh.SkillDef == nil {
		return
	}
	skillDef := mh.SkillDef
	dmgMult := int(mh.Element.DmgRate)
	if dmgMult <= 0 {
		dmgMult = 1000
	}
	if mh.SoulDmgRate > 0 && mh.SoulDmgRate != 1000 {
		dmgMult = (dmgMult * mh.SoulDmgRate) / 1000
	}

	px, py := player.GetPosition()
	var hitTargets []skillDamageTarget
	var deadEntities []GridEntity

	// Determinar centro de impacto y lista de objetivos (aplicando peso de píxel AreaBMP cuando exista)
	if mh.IsField {
		if areaHits, usedArea := SelectAreaSkillMonstersWithRates(
			player.CurrentMap, h.dataStore,
			px, py, int(mh.FldX), int(mh.FldY), player.Rotation,
			skillDef, mh.Element.ASStep, 0,
		); usedArea {
			for _, ah := range areaHits {
				effMult := (dmgMult * ah.RatePermille) / 1000
				res, dead := h.resolveSkillBlastOnEntityWithMult(player, ah.Mob, skillDef, mh.EmpDmg, mh.EmpKeep, effMult)
				if !dead && !res.IsMissed {
					h.applyMultiHitAbState(player, ah.Mob, mh.Element)
				}
				hitTargets = append(hitTargets, res)
				if dead {
					deadEntities = append(deadEntities, ah.Mob)
				}
			}
		} else {
			mobs := selectAoEMonsters(player.CurrentMap, px, py, int(mh.FldX), int(mh.FldY), skillDef)
			for _, mob := range mobs {
				res, dead := h.resolveSkillBlastOnEntityWithMult(player, mob, skillDef, mh.EmpDmg, mh.EmpKeep, dmgMult)
				if !dead && !res.IsMissed {
					h.applyMultiHitAbState(player, mob, mh.Element)
				}
				hitTargets = append(hitTargets, res)
				if dead {
					deadEntities = append(deadEntities, mob)
				}
			}
		}
	} else {
		targetEntity := player.CurrentMap.GetEntity(mh.TargetObj)
		tx, ty := px, py
		if targetEntity != nil {
			tx, ty = targetEntity.GetPosition()
		}
		areaHits, usedArea := SelectAreaSkillMonstersWithRates(
			player.CurrentMap, h.dataStore,
			px, py, tx, ty, player.Rotation,
			skillDef, mh.Element.ASStep, 0,
		)
		if usedArea {
			for _, ah := range areaHits {
				effMult := (dmgMult * ah.RatePermille) / 1000
				res, dead := h.resolveSkillBlastOnEntityWithMult(player, ah.Mob, skillDef, mh.EmpDmg, mh.EmpKeep, effMult)
				if !dead && !res.IsMissed {
					h.applyMultiHitAbState(player, ah.Mob, mh.Element)
				}
				hitTargets = append(hitTargets, res)
				if dead {
					deadEntities = append(deadEntities, ah.Mob)
				}
			}
		} else if skillDef.Area > 0 && skillDef.TargetNumber > 1 && !skillDef.IsHealSkill() && !skillDef.IsPureBuff() {
			mobs := selectAoEMonsters(player.CurrentMap, px, py, tx, ty, skillDef)
			for _, mob := range mobs {
				res, dead := h.resolveSkillBlastOnEntityWithMult(player, mob, skillDef, mh.EmpDmg, mh.EmpKeep, dmgMult)
				if !dead && !res.IsMissed {
					h.applyMultiHitAbState(player, mob, mh.Element)
				}
				hitTargets = append(hitTargets, res)
				if dead {
					deadEntities = append(deadEntities, mob)
				}
			}
		} else if targetEntity != nil {
			// Verificar si el target sigue vivo antes de impactar el golpe diferido
			alive := true
			switch te := targetEntity.(type) {
			case *ZoneMonster:
				te.mu.RLock()
				alive = !te.IsDead && te.CurHP > 0
				te.mu.RUnlock()
			case *ZonePlayer:
				alive = te.State != 3 && te.Char != nil && te.Char.CurHP > 0
			}
			if alive {
				res, dead := h.resolveSkillBlastOnEntityWithMult(player, targetEntity, skillDef, mh.EmpDmg, mh.EmpKeep, dmgMult)
				if !dead && !res.IsMissed {
					h.applyMultiHitAbState(player, targetEntity, mh.Element)
				}
				hitTargets = append(hitTargets, res)
				if dead {
					deadEntities = append(deadEntities, targetEntity)
				}
			}
		}
	}

	if len(hitTargets) > 0 && !skillDef.IsPureBuff() {
		emitSkillBashHitDamage(player.CurrentMap, mh.CastIndex, player.MapObjectID, hitTargets)
	}
	for _, de := range deadEntities {
		emitReallyKill(player.CurrentMap, de.GetHandle(), player.MapObjectID)
		if defP, ok := de.(*ZonePlayer); ok {
			sendCharDeadMenu(defP)
		}
	}
}

// applyMultiHitAbState aplica el AbIndex/AbStr/AbRate propio de un golpe de MultiHitType.shn.
func (h *Handler) applyMultiHitAbState(caster *ZonePlayer, target GridEntity, elem MultiHitElementDef) {
	if caster == nil || target == nil || elem.AbIndex == "" || elem.AbIndex == "-" {
		return
	}
	if elem.AbRate > 0 && elem.AbRate < 1000 && rand.Intn(1000) >= int(elem.AbRate) {
		return
	}
	abID, dur, abDef, sub, ok := h.resolveAbStateInfo(elem.AbIndex, int(elem.AbStr))
	if !ok || abID == 0 {
		return
	}
	switch te := target.(type) {
	case *ZonePlayer:
		isBuff := IsAbStateDefBuff(abDef)
		h.applyOneAbStateToPlayer(te, abID, elem.AbIndex, int(elem.AbStr), dur, isBuff, sub)
	case *ZoneMonster:
		if caster.CurrentMap == nil {
			return
		}
		st := &ActiveAbState{
			ID:        abID,
			Name:      elem.AbIndex,
			Level:     int(elem.AbStr),
			Duration:  dur,
			ExpiresAt: time.Now().Add(dur),
			IsDebuff:  true,
		}
		if sub != nil {
			applySubAbStateActions(st, sub.Actions, te.MaxHP)
		}
		te.AddAbState(st)
		setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
		setCmd.WriteUint16(te.Handle)
		setCmd.WriteUint32(uint32(abID))
		caster.CurrentMap.broadcastSkillAOI(setCmd, te.Handle, 0)
	}
}
