package zone

import (
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// calcOfficialSkillAttackPower implementa RulesOfEngagementPhisycalSkill::roe_AttackPower (0x00506B40)
// y RulesOfEngagementMagicalSkill::roe_AttackPower (0x00506ED0):
//
//	minAtk = minBase + (minBase * rateMin) / 1000.0 + addMin + empDmgBonus
//	maxAtk = maxBase + (maxBase * rateMax) / 1000.0 + addMax + empDmgBonus
//	result = minAtk + rb_largerandom(int(maxAtk - minAtk))
func calcOfficialSkillAttackPower(player *ZonePlayer, skill *SkillDef, empDmg uint8) int {
	if skill == nil {
		return 35
	}
	empBonus := float64(skill.EmpowerDamageBonus(empDmg))
	var minBase, maxBase, minRate, maxRate, minAdd, maxAdd float64

	if skill.IsMagical() {
		if player != nil {
			minBase = float64(player.EffectiveMinMA())
			maxBase = float64(player.EffectiveMaxMA())
		}
		minRate = float64(skill.MinMARate)
		maxRate = float64(skill.MaxMARate)
		minAdd = float64(skill.MinMA)
		maxAdd = float64(skill.MaxMA)
	} else {
		if player != nil {
			minBase = float64(player.EffectiveMinWC())
			maxBase = float64(player.EffectiveMaxWC())
		}
		minRate = float64(skill.MinWCRate)
		maxRate = float64(skill.MaxWCRate)
		minAdd = float64(skill.MinWC)
		maxAdd = float64(skill.MaxWC)
	}

	minAtk := minBase + (minBase*minRate)/1000.0 + minAdd + empBonus
	maxAtk := maxBase + (maxBase*maxRate)/1000.0 + maxAdd + empBonus
	if maxAtk < minAtk {
		maxAtk = minAtk
	}

	span := int(maxAtk - minAtk)
	val := int(minAtk)
	if span > 0 {
		val += rand.Intn(span + 1)
	}
	if val < 1 {
		val = 1
	}
	return val
}

// calcOfficialSkillHeal implementa smo_SkillBlast heal (Zone.exe 0x005817CE..0x00581980):
// heal = baseHeal + empowerDamageBonus(nibble 0).
func calcOfficialSkillHeal(skill *SkillDef, empDmg uint8) int {
	if skill == nil {
		return 0
	}
	base := skill.HealAmount()
	if base <= 0 {
		return 0
	}
	return base + skill.EmpowerDamageBonus(empDmg)
}

// selectAoEMonsters implementa la selección oficial de objetivos AoE de sbe_BlastObject (0x00583BC0)
// y sbe_BlastLocate (0x00584160):
//   - radio = Area / 2 (shr edx, 1 en 0x00583DD5 / 0x0058430F)
//   - sector cónico si 0 < SkillDegree < 360
//   - ordenamiento por distancia ascendente (qsort 0x00583E93 / 0x00584338)
//   - tope de objetivos TargetNumber ([eax+0x107])
func selectAoEMonsters(zMap *ZoneMap, casterX, casterY, centerX, centerY int, skill *SkillDef) []*ZoneMonster {
	if zMap == nil {
		return nil
	}
	radius := 200.0
	if skill != nil && skill.Area > 0 {
		radius = float64(skill.Area) / 2.0
	}
	radiusSq := radius * radius

	useCone := skill != nil && skill.SkillDegree > 0 && skill.SkillDegree < 360
	halfConeRad := 0.0
	dirAngle := 0.0
	if useCone {
		halfConeRad = (float64(skill.SkillDegree) / 2.0) * math.Pi / 180.0
		dirAngle = math.Atan2(float64(centerY-casterY), float64(centerX-casterX))
		if skill.DirectionRotate != 0 {
			dirAngle += float64(skill.DirectionRotate) * math.Pi / 180.0
		}
	}

	type mobDist struct {
		mob    *ZoneMonster
		distSq float64
	}
	var candidates []mobDist
	for _, mob := range zMap.GetAllMonsters() {
		if mob == nil {
			continue
		}
		mob.mu.RLock()
		dead := mob.IsDead || mob.CurHP <= 0
		mob.mu.RUnlock()
		if dead {
			continue
		}
		mx, my := mob.GetPosition()
		dx := float64(mx - centerX)
		dy := float64(my - centerY)
		dSq := dx*dx + dy*dy
		if dSq > radiusSq {
			continue
		}
		if useCone && dSq > 0 {
			ang := math.Atan2(float64(my-casterY), float64(mx-casterX))
			diff := math.Abs(ang - dirAngle)
			for diff > math.Pi {
				diff = math.Abs(2*math.Pi - diff)
			}
			if diff > halfConeRad {
				continue
			}
		}
		candidates = append(candidates, mobDist{mob: mob, distSq: dSq})
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].distSq < candidates[j].distSq
	})

	limit := len(candidates)
	if skill != nil && skill.TargetNumber > 0 && skill.TargetNumber < limit {
		limit = skill.TargetNumber
	}

	out := make([]*ZoneMonster, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, candidates[i].mob)
	}
	return out
}

// selectAllyPlayersInArea selecciona aliados vivos (el lanzador y miembros de su party) dentro de Area/2
// para curaciones AoE (SE_WHOLEHEAL / SS_WHOLEHEALAMOUNT / SS_HEALFRIENDRATE) y buffs/cleanses de área.
func selectAllyPlayersInArea(zMap *ZoneMap, caster *ZonePlayer, centerX, centerY int, skill *SkillDef) []*ZonePlayer {
	if zMap == nil || caster == nil {
		return nil
	}
	radius := 200.0
	if skill != nil && skill.Area > 0 {
		radius = float64(skill.Area) / 2.0
	}
	radiusSq := radius * radius
	hasRepo := zMap.handler != nil && zMap.handler.charRepo != nil

	type plyDist struct {
		p      *ZonePlayer
		distSq float64
	}
	var candidates []plyDist
	for _, p := range zMap.GetPlayers() {
		if p == nil || p.Char == nil || p.State == 3 || p.Char.CurHP <= 0 {
			continue
		}
		if p != caster && hasRepo && !arePlayersInSameParty(caster, p) {
			continue
		}
		px, py := p.GetPosition()
		dx := float64(px - centerX)
		dy := float64(py - centerY)
		dSq := dx*dx + dy*dy
		if dSq <= radiusSq {
			candidates = append(candidates, plyDist{p: p, distSq: dSq})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].distSq < candidates[j].distSq
	})
	limit := len(candidates)
	if skill != nil && skill.TargetNumber > 0 && skill.TargetNumber < limit {
		limit = skill.TargetNumber
	}
	out := make([]*ZonePlayer, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, candidates[i].p)
	}
	return out
}

// calcOfficialSkillAggro calcula el aggro oficial de ActiveSkillInfoServer.shn:
// aggro = (dmg * AggroPerDmg) / 1000 + AbsoluteAggro.
func calcOfficialSkillAggro(skill *SkillDef, dmg int) int {
	if skill == nil {
		if dmg > 0 {
			return dmg
		}
		return 10
	}
	aggro := (dmg*skill.AggroPerDmg)/1000 + skill.AbsoluteAggro
	if skill.AggroPerDmg == 0 && skill.AbsoluteAggro == 0 && dmg > 0 {
		aggro = dmg
	}
	if aggro < 1 && (dmg > 0 || skill.AbsoluteAggro > 0) {
		aggro = 1
	}
	return aggro
}

// applyOfficialSkillAggro aplica el aggro oficial de ActiveSkillInfoServer.shn (AggroPerDmg, AbsoluteAggro)
// y los especiales SS_WHOLEAGGRORATE (24), SS_WHOLEAGGRORANGE (28) y SS_TOPAGGRONO (62).
// alreadyAddedDmg indica cuánto aggro ya registró RecordDamage(dmg) para evitar doble conteo.
func applyOfficialSkillAggro(zMap *ZoneMap, caster *ZonePlayer, mob *ZoneMonster, skill *SkillDef, dmg int, alreadyAddedDmg int) {
	if caster == nil || mob == nil {
		return
	}
	if skill != nil && skill.HasSpecial(SS_TOPAGGRONO) {
		// SS_TOPAGGRONO (62): no genera amenaza adicional si el caster ya lidera el aggro del mob
		mob.mu.RLock()
		isTop := mob.TargetHandle == caster.MapObjectID
		mob.mu.RUnlock()
		if isTop {
			return
		}
	}
	officialAggro := calcOfficialSkillAggro(skill, dmg)
	if zMap != nil && zMap.handler != nil && zMap.handler.dataStore != nil && skill != nil {
		if aggroBonus := GetSkillGroupBonus(caster, skill, SEIT_AGGRO_RATE_INCREASE, zMap.handler.dataStore); aggroBonus != 0 {
			officialAggro += (officialAggro * aggroBonus) / 1000
		}
	}
	delta := officialAggro - alreadyAddedDmg
	if delta > 0 {
		mob.AddAggro(caster.MapObjectID, delta)
	}

	// SS_WHOLEAGGRORATE (24) / SS_WHOLEAGGRORANGE (28): multiplica aggro en todos los mobs cercanos
	if skill != nil && zMap != nil && skill.HasSpecial(SS_WHOLEAGGRORATE) {
		rate := skill.SpecialVal(SS_WHOLEAGGRORATE)
		aggroRange := skill.SpecialVal(SS_WHOLEAGGRORANGE)
		if aggroRange <= 0 && skill.Area > 0 {
			aggroRange = skill.Area / 2
		}
		if aggroRange <= 0 {
			aggroRange = 300
		}
		rangeSq := int64(aggroRange) * int64(aggroRange)
		cx, cy := caster.GetPosition()
		for _, other := range zMap.GetAllMonsters() {
			if other == nil {
				continue
			}
			other.mu.RLock()
			dead := other.IsDead || other.CurHP <= 0
			cur := other.Aggro[caster.MapObjectID]
			other.mu.RUnlock()
			if dead {
				continue
			}
			mx, my := other.GetPosition()
			dx := int64(mx - cx)
			dy := int64(my - cy)
			if dx*dx+dy*dy > rangeSq {
				continue
			}
			base := cur
			if base < officialAggro {
				base = officialAggro
			}
			extra := (base * rate) / 1000
			if extra > 0 {
				other.AddAggro(caster.MapObjectID, extra)
			}
		}
	}
}

// resolveSkillBlastOnEntity resuelve un impacto individual de smo_SkillBlast (0x00581160):
// soporta curación (isHeal=1), daño físico/mágico (RulesOfEngagement), AbState 0x16D (1-dmg),
// absorción 0xC9/0xCA y aplicación de hasta 4 AbStates (StaNameA..D) con empower de duración.
func (h *Handler) resolveSkillBlastOnEntity(caster *ZonePlayer, target GridEntity, skill *SkillDef, empDmg, empKeep uint8) (skillDamageTarget, bool) {
	return h.resolveSkillBlastOnEntityWithMult(caster, target, skill, empDmg, empKeep, 1000)
}

// resolveSkillBlastOnEntityWithMult extiende resolveSkillBlastOnEntity con DmgMultiplier en permille
// (para DamageBySoul.json, MultiHitType.DmgRate y ActiveSkillGroup.shn).
func (h *Handler) resolveSkillBlastOnEntityWithMult(caster *ZonePlayer, target GridEntity, skill *SkillDef, empDmg, empKeep uint8, dmgMult int) (skillDamageTarget, bool) {
	if caster == nil || target == nil {
		return skillDamageTarget{}, false
	}

	// 1. Curación (Zone.exe 0x005817CE..0x00581980 + bono PassiveSkill HealUPRate + curaciones porcentuales 29G-1)
	healAmt := calcOfficialSkillHeal(skill, empDmg)
	if healAmt == 0 && skill != nil {
		if tp, ok := target.(*ZonePlayer); ok && tp != nil {
			healAmt = CalcSpecialPercentHeal(skill, int(tp.EffectiveMaxHP()))
		}
	}
	if healAmt > 0 {
		if caster != nil && caster.AbHealRate != 0 {
			healAmt += (healAmt * caster.AbHealRate) / 1000
		}
		if h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
			healRateUp := 0
			if pb := h.dataStore.SkillCatalog.ComputePassiveBonuses(caster); pb.HealUpRate > 0 {
				healRateUp += pb.HealUpRate
			}
			if grpHeal := GetSkillGroupBonus(caster, skill, SEIT_HEAL_RATE_INCREASE, h.dataStore); grpHeal != 0 {
				healRateUp += grpHeal
			}
			if healRateUp != 0 {
				healAmt += (healAmt * healRateUp) / 1000
			}
		}
		if tp, ok := target.(*ZonePlayer); ok && tp.Char != nil {
			// SAA_HEALAMOUNT (30) / SAA_HEALAMOUNTMINUS (82) en el objetivo de la curación
			if tp.AbHealAmountMod != 0 {
				healAmt += tp.AbHealAmountMod
				if healAmt < 0 {
					healAmt = 0
				}
			}
			oldHP := tp.Char.CurHP
			tp.Char.CurHP += healAmt
			if tp.Char.CurHP > tp.MaxHP {
				tp.Char.CurHP = tp.MaxHP
			}
			actualHealed := tp.Char.CurHP - oldHP
			if actualHealed < 0 {
				actualHealed = 0
			}
			if actualHealed > 0 && caster != nil && caster.CurrentMap != nil && caster.CurrentMap.IsInstance {
				caster.IndunHealingDone += uint64(actualHealed)
			}
			restHP := uint32(tp.Char.CurHP)
			if tp.Client != nil {
				hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
				hpCmd.WriteUint32(restHP)
				hpCmd.WriteUint16(tp.NextHPChangeOrder())
				_ = tp.Client.SendPacket(hpCmd)
			}
			appliedAb := h.applySkillAbStatesToPlayerWithCaster(caster, tp, skill, empKeep)
			return skillDamageTarget{
				Handle:    tp.MapObjectID,
				Damage:    uint32(actualHealed),
				RestHP:    restHP,
				IsHeal:    true,
				IsAbState: appliedAb,
			}, false
		}
	}

	// 1b. Buff / Party-Buff / Cure / Dispel / Detect / StealEnchant / HPConvertSP / Debuff / Taunt puro (sin daño directo ni heal)
	if skill != nil && (skill.IsPureBuff() || !skill.HasDirectDamage(empDmg)) {
		if skill.HasSpecial(SS_DETECT) {
			RevealHiddenPlayersInRange(caster.CurrentMap, caster, float64(skill.Area))
		}
		if skill.HasSpecial(SS_HPCONVERTSP) || skill.HasSpecial(SS_STEALENCHANT) {
			h.ApplySkillCoreSpecials(caster, target, skill, 0)
		}
		switch te := target.(type) {
		case *ZonePlayer:
			dispelled := h.ApplySkillDispelOrCure(caster, te, skill)
			appliedAb := h.applySkillAbStatesToPlayerWithCaster(caster, te, skill, empKeep)
			var restHP uint32
			if te.Char != nil {
				restHP = uint32(te.Char.CurHP)
			}
			return skillDamageTarget{
				Handle:    te.MapObjectID,
				Damage:    0,
				RestHP:    restHP,
				IsAbState: appliedAb || dispelled,
			}, false
		case *ZoneMonster:
			dispelled := h.ApplySkillDispelOrCure(caster, te, skill)
			appliedAb := h.applySkillAbStatesToMonsterWithCaster(caster.CurrentMap, caster, te, skill, empKeep)
			if caster != nil && caster.CurrentMap != nil {
				applyOfficialSkillAggro(caster.CurrentMap, caster, te, skill, 0, 0)
				caster.CurrentMap.stopMonsterMovement(te)
				cx, cy := caster.GetPosition()
				caster.CurrentMap.faceMonsterToward(te, int32(cx), int32(cy), true)
			}
			return skillDamageTarget{
				Handle:    te.Handle,
				Damage:    0,
				RestHP:    uint32(te.CurHP),
				IsAbState: appliedAb || dispelled,
			}, false
		}
	}

	// 2. Daño físico, mágico, elemental, Volley, PyRate, Teva MaxHP% o HealAttack (SS_UNDEADTODMG)
	// vía motor oficial RulesOfEngagement (roe_engine.go) con soporte completo de SkillEffectType (0..16).
	forceCrit := caster != nil && caster.Char != nil && getGMForceCritical(caster.Char.ID)
	staticDmg := 0
	if caster != nil && caster.Char != nil {
		staticDmg = getGMStaticDamage(caster.Char.ID)
	}

	effRes := ResolveSkillEffectType(skill, target)
	ruleKind := effRes.RuleKind

	var ds *DataStore
	if h != nil {
		ds = h.dataStore
	}

	if dmgMult <= 0 {
		dmgMult = 1000
	}
	if grpBonus := GetSkillGroupBonus(caster, skill, SEIT_DAMAGE_RATE_INCREASE, ds); grpBonus != 0 {
		dmgMult += grpBonus
	}
	// Consumir contador HideDamage (sasa_Act_AttackCount @ 0x00408EF0) y romper sigilo al castear skill ofensiva
	if hideBonus := ConsumeHideDamageAttackCount(caster.CurrentMap, caster); hideBonus > 0 {
		dmgMult += hideBonus
	}
	if caster.IsHidden() {
		BreakPlayerHide(caster.CurrentMap, caster)
	}

	// SE_EXT_TEVA_MAXHP_DAMAGE (16) / SS_EXT_TEVA_MAXHP_RATE (81) y SE_PYRATEDAMAGE (15) / SS_HPRATE (39, ej. ECrabAtkSkill=700):
	// daño porcentual sobre MaxHP del objetivo.
	var res ROEResult
	if (effRes.IsMaxHPDamage || (effRes.IsPyRateDamage && skill != nil && skill.HasSpecial(SS_HPRATE))) && staticDmg == 0 {
		ratePermille := 0
		if skill != nil {
			if effRes.IsMaxHPDamage {
				ratePermille = skill.SpecialVal(SS_EXT_TEVA_MAXHP_RATE)
			} else {
				ratePermille = skill.SpecialVal(SS_HPRATE)
			}
		}
		if ratePermille <= 0 {
			ratePermille = 100
		}
		var targetMaxHP int
		switch te := target.(type) {
		case *ZoneMonster:
			targetMaxHP = te.MaxHP
		case *ZonePlayer:
			targetMaxHP = int(te.EffectiveMaxHP())
			if targetMaxHP <= 0 {
				targetMaxHP = te.MaxHP
			}
		}
		pctDmg := (targetMaxHP * ratePermille) / 1000
		if pctDmg < 1 {
			pctDmg = 1
		}
		res = ROEResult{Hit: true, Damage: pctDmg, HitRatePermille: 1000, AngleRate: 1000, LvGapRate: 1000}
	} else {
		res = ROEEvaluate(ruleKind, ROEArg{
			Attacker:      caster,
			Defender:      target,
			Skill:         skill,
			EmpDmg:        empDmg,
			SkillRate:     1000,
			DmgMultiplier: dmgMult,
			AttAttr:       effRes.ElementAttr,
			AngleDeg:      -1,
			ForceHit:      staticDmg > 0 || forceCrit,
			ForceCrit:     forceCrit,
			StaticDamage:  staticDmg,
		}, ds)
	}

	// Fallo / bloqueo -> flag 0x0004 (ismissed) en PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD
	if res.IsMissed || res.IsBlocked {
		var curHP uint32
		var targetHandle uint16
		switch te := target.(type) {
		case *ZoneMonster:
			curHP = uint32(te.CurHP)
			targetHandle = te.Handle
			if caster.CurrentMap != nil {
				te.AddAggro(caster.MapObjectID, 1)
				caster.CurrentMap.stopMonsterMovement(te)
				cx, cy := caster.GetPosition()
				caster.CurrentMap.faceMonsterToward(te, int32(cx), int32(cy), true)
			}
		case *ZonePlayer:
			targetHandle = te.MapObjectID
			if te.Char != nil {
				curHP = uint32(te.Char.CurHP)
			}
		}
		// PSkillSetAbstate: PS_MEDMGMISSCRIUPRATE (3) al fallar ataque con skill (Shame01..04)
		h.TriggerPassiveSetAbstate(caster, PS_MEDMGMISSCRIUPRATE, caster, true, nil)
		return skillDamageTarget{
			Handle:   targetHandle,
			Damage:   0,
			RestHP:   curHP,
			IsMissed: true,
		}, false
	}

	dmg := res.Damage
	isCrit := res.IsCrit
	if res.IsImmune {
		dmg = 0
		isCrit = false
	}

	// Absorción daño->heal por AbState 0xC9 (phys) / 0xCA (mag) (Zone.exe 0x00581F26..0x00581FB0)
	if res.AbsorbToHeal {
		if tp, ok := target.(*ZonePlayer); ok && tp.Char != nil {
			tp.Char.CurHP += dmg
			if tp.Char.CurHP > tp.MaxHP {
				tp.Char.CurHP = tp.MaxHP
			}
			restHP := uint32(tp.Char.CurHP)
			if tp.Client != nil {
				hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
				hpCmd.WriteUint32(restHP)
				hpCmd.WriteUint16(tp.NextHPChangeOrder())
				_ = tp.Client.SendPacket(hpCmd)
			}
			return skillDamageTarget{
				Handle: tp.MapObjectID,
				Damage: uint32(dmg),
				RestHP: restHP,
				IsHeal: true,
			}, false
		}
	}

	// Aplicar daño
	var restHP uint32
	var isDead bool
	var appliedAb bool
	switch te := target.(type) {
	case *ZoneMonster:
		if extraDmg := h.ApplySkillCoreSpecials(caster, te, skill, dmg); extraDmg > 0 {
			dmg += extraDmg
		}
		if dmg > 0 {
			dmg = caster.ApplyWeaponTitleDamageBonus(te.MobID, dmg)
			BreakCaptivateOnDamage(caster.CurrentMap, te)
		}
		restHP, isDead = caster.CurrentMap.ApplyDamageToMonster(te, caster, dmg)
		if dmg > 0 {
			ApplyReflectionDamage(caster.CurrentMap, te, caster, dmg)
			h.ApplyDmgCoolTimeDown(caster, time.Now())
		}
		if !isDead {
			h.ApplyCriticalStunIfTriggered(caster.CurrentMap, caster, te, res)
			h.ApplySkillDispelOrCure(caster, te, skill)
			applyOfficialSkillAggro(caster.CurrentMap, caster, te, skill, dmg, dmg)
			appliedAb = h.applySkillAbStatesToMonsterWithCaster(caster.CurrentMap, caster, te, skill, empKeep)
			h.ApplyDebuffTimeAddSpecials(te, skill, time.Now())
			h.TriggerPassiveSetAbstate(caster, PS_CBOWATKRATEKNOCKBACK, te, true, nil)
			if skill != nil && skill.Area > 0 {
				h.TriggerPassiveSetAbstate(caster, PS_AREAENEMYSPDOWN, te, true, nil)
			}
		}
		if skill != nil && skill.AddSoul > 0 {
			caster.GrantSouls(te.Handle, skill.AddSoul)
		}
		h.TriggerPassiveSetAbstate(caster, PS_SKILLSPUSEDOWN, caster, true, nil)
		return skillDamageTarget{
			Handle:    te.Handle,
			Damage:    uint32(dmg),
			RestHP:    restHP,
			IsCrit:    isCrit,
			IsDead:    isDead,
			IsAbState: appliedAb,
		}, isDead
	case *ZonePlayer:
		if te.Char != nil {
			if extraDmg := h.ApplySkillCoreSpecials(caster, te, skill, dmg); extraDmg > 0 {
				dmg += extraDmg
			}
			if !res.IsImmune && dmg > 0 {
				dmg = te.AbsorbDamageWithShield(caster.CurrentMap, dmg)
			}
			if dmg > 0 {
				BreakCaptivateOnDamage(caster.CurrentMap, te)
				restHP, isDead = ApplyPlayerDamageWithMinHP(te, dmg)
				if te.IsHidden() {
					BreakPlayerHide(caster.CurrentMap, te)
				}
			} else {
				restHP = uint32(te.Char.CurHP)
			}
			if te.Client != nil {
				hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
				hpCmd.WriteUint32(restHP)
				hpCmd.WriteUint16(te.NextHPChangeOrder())
				_ = te.Client.SendPacket(hpCmd)
			}
			if dmg > 0 {
				ApplyReflectionDamage(caster.CurrentMap, te, caster, dmg)
				h.ApplyDmgCoolTimeDown(caster, time.Now())
				if counterDmg, ok := ConsumeCrossCounter(te, dmg, time.Now()); ok && counterDmg > 0 && caster.Char != nil {
					cRest, cDead := ApplyPlayerDamageWithMinHP(caster, counterDmg)
					if caster.Client != nil {
						hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
						hpCmd.WriteUint32(cRest)
						hpCmd.WriteUint16(caster.NextHPChangeOrder())
						_ = caster.Client.SendPacket(hpCmd)
					}
					if cDead && caster.CurrentMap != nil {
						emitReallyKill(caster.CurrentMap, caster.MapObjectID, te.MapObjectID)
						sendCharDeadMenu(caster)
					}
				}
			}
			if !isDead {
				h.ApplyCriticalStunIfTriggered(caster.CurrentMap, caster, te, res)
				h.ApplySkillDispelOrCure(caster, te, skill)
				appliedAb = h.applySkillAbStatesToPlayerWithCaster(caster, te, skill, empKeep)
				h.ApplyDebuffTimeAddSpecials(te, skill, time.Now())
				h.TriggerPassiveSetAbstate(caster, PS_CBOWATKRATEKNOCKBACK, te, true, nil)
				if skill != nil && skill.Area > 0 {
					h.TriggerPassiveSetAbstate(caster, PS_AREAENEMYSPDOWN, te, true, nil)
				}
			}
			if skill != nil && skill.AddSoul > 0 {
				caster.GrantSouls(te.MapObjectID, skill.AddSoul)
			}
			h.TriggerPassiveSetAbstate(caster, PS_SKILLSPUSEDOWN, caster, true, nil)
		}
		return skillDamageTarget{
			Handle:    te.MapObjectID,
			Damage:    uint32(dmg),
			RestHP:    restHP,
			IsCrit:    isCrit,
			IsDead:    isDead,
			IsAbState: appliedAb,
		}, isDead
	}

	return skillDamageTarget{}, false
}

// applyCureOrDispel implementa so_SkillCure (Zone.exe 0x0042C440):
// remueve debuffs en aliados (Cure/Release) o buffs en enemigos (Expel/Dispel), sincroniza stats
// y envía 0x2429(0) + 0x2428 por cada estado eliminado.
func (h *Handler) applyCureOrDispel(target *ZonePlayer, isCure, isDispelEnemy bool, maxRemove int) bool {
	if target == nil || len(target.ActiveStates) == 0 {
		return false
	}
	var toRemove []uint16
	for id, st := range target.ActiveStates {
		if st == nil {
			continue
		}
		if isCure && st.IsDebuff && !st.IsBuff {
			toRemove = append(toRemove, id)
		} else if isDispelEnemy && st.IsBuff {
			toRemove = append(toRemove, id)
		}
	}
	if len(toRemove) == 0 {
		return false
	}
	sort.Slice(toRemove, func(i, j int) bool { return toRemove[i] < toRemove[j] })
	if maxRemove > 0 && len(toRemove) > maxRemove {
		toRemove = toRemove[:maxRemove]
	}
	for _, id := range toRemove {
		target.RemoveAbState(id)
		if target.Client != nil {
			inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
			inform.WriteUint32(uint32(id))
			inform.WriteUint32(0)
			_ = target.Client.SendPacket(inform)
		}
		if target.CurrentMap != nil {
			resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			resetCmd.WriteUint16(target.MapObjectID)
			resetCmd.WriteUint32(uint32(id))
			target.CurrentMap.Broadcast(resetCmd, 0)
		}
	}
	h.syncPlayerAbStateParams(target)
	return true
}

// resolveAbStateInfo obtiene ID, duración base, metadatos y acciones desde Abstate.shn + SubAbstate.shn.
func (h *Handler) resolveAbStateInfo(name string, strength int) (id uint16, dur time.Duration, def *AbStateDef, sub *SubAbStateDef, ok bool) {
	if h == nil || h.dataStore == nil {
		return 0, 0, nil, nil, false
	}
	if h.dataStore.SkillCatalog != nil {
		if d := h.dataStore.SkillCatalog.LookupAbState(name); d != nil {
			ms := 10000
			s := h.dataStore.SkillCatalog.LookupSubAbState(d.SubAbState, strength)
			if s != nil && s.KeepTimeMs > 0 {
				ms = s.KeepTimeMs
			}
			return d.ID, time.Duration(ms) * time.Millisecond, d, s, true
		}
	}
	return 0, 0, nil, nil, false
}

// applyOneAbStateToPlayer agrega un AbState al jugador, aplica los modificadores de SubAbstate.shn,
// sincroniza stats en cliente y envía los paquetes oficiales S2C:
// PROTO_NC_BAT_ABSTATEINFORM_CMD (0x2429, 8B) al jugador y PROTO_NC_BAT_ABSTATESET_CMD (0x2426, 6B) al AOI.
func (h *Handler) applyOneAbStateToPlayer(target *ZonePlayer, abID uint16, name string, strength int, dur time.Duration, isBuff bool, sub *SubAbStateDef) {
	var abDef *AbStateDef
	if h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		abDef = h.dataStore.SkillCatalog.LookupAbStateByIndex(abID)
	}
	h.applyOneAbStateToPlayerWithContext(target, target, abID, name, strength, dur, isBuff, abDef, sub, EF_JUSTENCHANTBATTLEOBJECT, 0)
}

// applyOneAbStateToPlayerWithContext porta el pipeline completo so_AbnormalState_Set (0x004161C0) ->
// fm_IsRefuseAbstate (0x00464540) -> resistencias del jugador -> asl_AbstateSet (0x0040D020) /
// bp_AbStateChange (0x00591CE0) -> 12 AbnormalStateElement* lifecycles.
func (h *Handler) applyOneAbStateToPlayerWithContext(
	caster, target *ZonePlayer,
	abID uint16,
	name string,
	strength int,
	dur time.Duration,
	isBuff bool,
	abDef *AbStateDef,
	sub *SubAbStateDef,
	enchantFrom int,
	auraSourceHandle uint16,
) bool {
	if target == nil {
		return false
	}
	var cat *SkillCatalog
	if h != nil && h.dataStore != nil {
		cat = h.dataStore.SkillCatalog
	}
	if abDef == nil && cat != nil {
		abDef = cat.LookupAbStateByIndex(abID)
	}

	// 1. StateField.shn (FieldMap::fm_IsRefuseAbstate @ 0x00464540): rechazar si StateSet == 0 en el mapa
	if cat != nil && target.CurrentMap != nil {
		if IsRefuseAbStateOnMap(cat, target.CurrentMap, target.CurrentMap.MapID, name) {
			return false
		}
	}

	// 2. Resistencias del jugador por DispelAttr / SubDispelAttr (Poison, Disease, Curse, GTI, Speed)
	if !isBuff && abDef != nil && CheckPlayerAbStateResist(target, abDef, nil) {
		return false
	}

	// 3. Prioridad, sobreescritura y Duplicate stacking (asl_AbstateSet @ 0x0040D020 + bp_AbStateChange @ 0x00591CE0)
	decision := CheckAndResolveAbStateSet(target.ActiveStates, cat, abDef, sub, strength)
	if decision.Result == SAP_VANISH {
		return false
	}
	resolvedStrength := decision.ResolvedStrength
	// Si Duplicate incrementó la fuerza, re-resolver SubAbStateDef para la fuerza nueva
	if resolvedStrength != strength && cat != nil {
		if upgradedSub := cat.LookupSubAbState(name, resolvedStrength); upgradedSub != nil {
			sub = upgradedSub
		}
	}

	// Remover estados existentes más débiles reemplazados por SAP_SUBSCRIPT
	for _, rid := range decision.ReplaceIDs {
		h.removeAndNotifyPlayerAbState(target, target.CurrentMap, rid)
	}

	st := &ActiveAbState{
		ID:               abID,
		Name:             name,
		Level:            resolvedStrength,
		Duration:         dur,
		ExpiresAt:        time.Now().Add(dur),
		IsBuff:           isBuff,
		IsDebuff:         !isBuff,
		EnchantFrom:      enchantFrom,
		AuraSourceHandle: auraSourceHandle,
	}
	if caster != nil {
		st.CasterHandle = caster.MapObjectID
		if caster.Char != nil {
			st.CasterLevel = uint8(caster.Char.Level)
		}
		// Snapshot de ataque del caster (aeo_GetCasterAttackPower @ 0x00401270)
		maxWC := int(caster.EffectiveMaxWC())
		maxMA := int(caster.EffectiveMaxMA())
		st.CasterWC = maxWC
		st.CasterMA = maxMA
		if maxMA > maxWC {
			st.CasterAttackPower = maxMA
		} else {
			st.CasterAttackPower = maxWC
		}
	}
	if abDef != nil {
		st.StateGrade = int(abDef.StateGrade)
	}
	if sub != nil {
		st.StateType = uint16(sub.Type)
		st.SubType = uint16(sub.SubType)
		st.Actions = sub.Actions
		applySubAbStateActions(st, sub.Actions, target.MaxHP)
	}
	elemKind := ResolveAbnormalStateElementKind(abDef, sub)
	AbnormalStateElementLifecycle{Kind: elemKind}.OnSet(st, target.MaxHP)

	target.AddAbState(st)
	h.syncPlayerAbStateParams(target)

	if target.Client != nil {
		inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
		inform.WriteUint32(uint32(abID))
		inform.WriteUint32(uint32(dur.Milliseconds()))
		_ = target.Client.SendPacket(inform)
	}
	if target.CurrentMap != nil {
		// Zone.exe so_AbnormalState_BroadcastSet (VA 0x00405738): difunde 0x2427 excluyendo al objetivo,
		// porque el objetivo ya recibió 0x2429 con el keepTimeMs exacto (enviarle 0x2427 pisa y borra el timer).
		setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
		setCmd.WriteUint16(target.MapObjectID)
		setCmd.WriteUint32(uint32(abID))
		target.CurrentMap.broadcastSkillAOI(setCmd, target.MapObjectID, target.MapObjectID)
		if st.PolymorphID != 0 {
			broadcastPolymorph(target.CurrentMap, target.MapObjectID, st.PolymorphID, abID)
		}
		if st.IsHide {
			BroadcastHideToEnemies(target.CurrentMap, target)
		}
		if st.HasScanEnemy {
			RevealHiddenPlayersInRange(target.CurrentMap, target, 400)
		}
		if st.AwayDist > 0 {
			ApplyKnockbackAway(target.CurrentMap, caster, target, st.AwayDist)
		}
		if st.ReleaseAction {
			ApplyReleaseAction(target)
		}
	}
	return true
}

// applySkillAbStatesToPlayer aplica los hasta 4 AbStates (StaNameA..D) definidos en la skill.
func (h *Handler) applySkillAbStatesToPlayer(target *ZonePlayer, skill *SkillDef, empKeep uint8) bool {
	return h.applySkillAbStatesToPlayerWithCaster(target, target, skill, empKeep)
}

// applySkillAbStatesToPlayerWithCaster aplica los hasta 4 AbStates (StaNameA..D) definidos en la skill
// sumando el bono de duración de empower track 2 (Zone.exe 0x005824A7..0x00582791) y PassiveStats.KeepTimeBuffUPRate,
// enviando 0x2429 + 0x2427 y propagando los hasta 5 PartyState1..5 según PartyRange y PartyEnchantNumber.
func (h *Handler) applySkillAbStatesToPlayerWithCaster(caster, target *ZonePlayer, skill *SkillDef, empKeep uint8) bool {
	if target == nil || skill == nil || h.dataStore == nil {
		return false
	}
	applied := false
	extraMs := skill.EmpowerKeepTimeBonus(empKeep)
	keepTimeUpRate := 0
	if caster != nil {
		keepTimeUpRate = caster.PassiveStats.KeepTimeBuffUPRate
		if h != nil && h.dataStore != nil {
			keepTimeUpRate += GetSkillGroupBonus(caster, skill, SEIT_KEEPTIME_RATE_INCREASE, h.dataStore)
		}
	}
	for _, entry := range skill.AbStates {
		if entry.Name == "" || entry.Name == "-" || entry.SucRate <= 0 {
			continue
		}
		if entry.SucRate < 1000 && rand.Intn(1000) >= entry.SucRate {
			continue
		}
		abID, baseDur, def, sub, ok := h.resolveAbStateInfo(entry.Name, entry.Strength)
		if !ok {
			continue
		}
		isBuff := IsAbStateDefBuff(def)
		baseDur = ResolveSkillAbKeepTimeOverride(skill, baseDur)
		dur := ComputeOfficialAbStateDuration(baseDur, def, extraMs, keepTimeUpRate, isBuff)

		// Si el estado es un portador de aura (Party/GldAca/WedCpl con PartyState1..5),
		// propagar todos los PartyState1..5 válidos al portador y aliados elegibles en rango.
		if def != nil && def.HasPartyAura() {
			if h.ApplyAuraAbStates(caster, target, def, entry.Strength, dur) {
				applied = true
			}
			continue
		}

		if h.applyOneAbStateToPlayerWithContext(caster, target, abID, entry.Name, entry.Strength, dur, isBuff, def, sub, EF_JUSTENCHANTBATTLEOBJECT, 0) {
			applied = true
		}
	}
	return applied
}

// applySkillAbStatesToMonster aplica los hasta 4 AbStates de la skill a un monstruo vivo
// aplicando MobResist.shn, asl_AbstateSet/bp_AbStateChange y difunde PROTO_NC_BAT_ABSTATESET_CMD (0x2426, 6B) al AOI.
func (h *Handler) applySkillAbStatesToMonster(zMap *ZoneMap, mob *ZoneMonster, skill *SkillDef, empKeep uint8) bool {
	return h.applySkillAbStatesToMonsterWithCaster(zMap, nil, mob, skill, empKeep)
}

func (h *Handler) applySkillAbStatesToMonsterWithCaster(zMap *ZoneMap, caster *ZonePlayer, mob *ZoneMonster, skill *SkillDef, empKeep uint8) bool {
	if mob == nil || skill == nil || h.dataStore == nil {
		return false
	}
	var cat *SkillCatalog
	if h.dataStore != nil {
		cat = h.dataStore.SkillCatalog
	}
	applied := false
	extraMs := skill.EmpowerKeepTimeBonus(empKeep)
	for _, entry := range skill.AbStates {
		if entry.Name == "" || entry.Name == "-" || entry.SucRate <= 0 {
			continue
		}
		if entry.SucRate < 1000 && rand.Intn(1000) >= entry.SucRate {
			continue
		}
		abID, baseDur, abDef, sub, ok := h.resolveAbStateInfo(entry.Name, entry.Strength)
		if !ok {
			continue
		}
		// StateField.shn: rechazar si el mapa prohíbe este estado
		if cat != nil && zMap != nil && IsRefuseAbStateOnMap(cat, zMap, zMap.MapID, entry.Name) {
			continue
		}
		// Zone.exe ShineMob::so_AbnormalState_Resist (0x00416660): evaluar MobResist.shn por SubDispelIndex
		if abDef != nil && mob.CheckAbStateResist(abDef.SubDispelIndex) {
			continue
		}

		mob.mu.RLock()
		decision := CheckAndResolveAbStateSet(mob.ActiveStates, cat, abDef, sub, entry.Strength)
		mob.mu.RUnlock()
		if decision.Result == SAP_VANISH {
			continue
		}
		resolvedStr := decision.ResolvedStrength
		if resolvedStr != entry.Strength && cat != nil {
			if upgradedSub := cat.LookupSubAbState(entry.Name, resolvedStr); upgradedSub != nil {
				sub = upgradedSub
			}
		}

		baseDur = ResolveSkillAbKeepTimeOverride(skill, baseDur)
		dur := ComputeOfficialAbStateDuration(baseDur, abDef, extraMs, 0, false)
		st := &ActiveAbState{
			ID:          abID,
			Name:        entry.Name,
			Level:       resolvedStr,
			Duration:    dur,
			ExpiresAt:   time.Now().Add(dur),
			IsDebuff:    true,
			EnchantFrom: EF_JUSTENCHANTBATTLEOBJECT,
		}
		if caster != nil {
			st.CasterHandle = caster.MapObjectID
			if caster.Char != nil {
				st.CasterLevel = uint8(caster.Char.Level)
			}
			maxWC := int(caster.EffectiveMaxWC())
			maxMA := int(caster.EffectiveMaxMA())
			st.CasterWC = maxWC
			st.CasterMA = maxMA
			if maxMA > maxWC {
				st.CasterAttackPower = maxMA
			} else {
				st.CasterAttackPower = maxWC
			}
		}
		if abDef != nil {
			st.StateGrade = int(abDef.StateGrade)
		}
		if sub != nil {
			st.StateType = uint16(sub.Type)
			st.SubType = uint16(sub.SubType)
			st.Actions = sub.Actions
			applySubAbStateActions(st, sub.Actions, int(mob.MaxHP))
		}
		elemKind := ResolveAbnormalStateElementKind(abDef, sub)
		AbnormalStateElementLifecycle{Kind: elemKind}.OnSet(st, int(mob.MaxHP))

		mob.mu.Lock()
		if mob.ActiveStates == nil {
			mob.ActiveStates = make(map[uint16]*ActiveAbState)
		}
		for _, rid := range decision.ReplaceIDs {
			delete(mob.ActiveStates, rid)
		}
		mob.ActiveStates[abID] = st
		mob.mu.Unlock()

		if zMap != nil {
			if st.AwayDist > 0 {
				ApplyKnockbackAway(zMap, caster, mob, st.AwayDist)
			}
			if st.MonsterStick && caster != nil {
				ApplyMonsterStick(mob, caster.MapObjectID)
			}
			for _, rid := range decision.ReplaceIDs {
				resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
				resetCmd.WriteUint16(mob.Handle)
				resetCmd.WriteUint32(uint32(rid))
				zMap.Broadcast(resetCmd, 0)
			}
			setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
			setCmd.WriteUint16(mob.Handle)
			setCmd.WriteUint32(uint32(abID))
			zMap.Broadcast(setCmd, 0)
		}
		applied = true
	}
	return applied
}

// savePlayerAbStates persiste en tCharacterState los AbStates activos según AbStateSaveTypeInfo.shn (IsSaveLogoff == 1)
// al desconectar o guardar personaje (Zone.exe so_SaveAbnormalState).
func (h *Handler) savePlayerAbStates(player *ZonePlayer) {
	h.persistPlayerAbStates(player, false)
}

// savePlayerAbStatesForLink persiste en tCharacterState los AbStates con IsSaveLink == 1 antes de un warp inter-zona.
func (h *Handler) savePlayerAbStatesForLink(player *ZonePlayer) {
	h.persistPlayerAbStates(player, true)
}

func (h *Handler) persistPlayerAbStates(player *ZonePlayer, isMapLink bool) {
	if h == nil || h.charRepo == nil || player == nil || player.Char == nil || len(player.ActiveStates) == 0 {
		return
	}
	now := time.Now()
	var cat *SkillCatalog
	if h.dataStore != nil {
		cat = h.dataStore.SkillCatalog
	}
	for id, st := range player.ActiveStates {
		if st == nil || st.ExpiresAt.IsZero() {
			continue
		}
		restMs := int(st.ExpiresAt.Sub(now).Milliseconds())
		if restMs <= 1000 {
			continue
		}
		shouldSave := false
		if cat != nil {
			if abDef := cat.LookupAbStateByIndex(id); abDef != nil {
				rule := cat.AbStateSaveRule(abDef.SaveType)
				if isMapLink {
					shouldSave = rule.IsSaveLink
				} else {
					shouldSave = rule.IsSaveLogoff
				}
			} else {
				shouldSave = st.IsBuff && restMs >= 5000
			}
		} else {
			shouldSave = st.IsBuff && restMs >= 5000
		}
		if !shouldSave {
			continue
		}
		stateTimeMs := int(st.Duration.Milliseconds())
		if stateTimeMs < restMs {
			stateTimeMs = restMs
		}
		_ = h.charRepo.SetCharacterState(player.Char.ID, int16(id), int16(st.Level), stateTimeMs, restMs, 0, 0, 0, 0, 0)
	}
}

// clearPlayerAbStatesByRule remueve los AbStates activos que no sobreviven al evento (muerte o cambio de mapa)
// según las columnas IsSaveDie / IsSaveLink de AbStateSaveTypeInfo.shn.
func (h *Handler) clearPlayerAbStatesByRule(player *ZonePlayer, keepFn func(AbStateSaveTypeRule) bool) int {
	if player == nil || len(player.ActiveStates) == 0 {
		return 0
	}
	var cat *SkillCatalog
	if h != nil && h.dataStore != nil {
		cat = h.dataStore.SkillCatalog
	}
	removed := 0
	for id, st := range player.ActiveStates {
		saveType := 0
		if cat != nil {
			if abDef := cat.LookupAbStateByIndex(id); abDef != nil {
				saveType = abDef.SaveType
			}
		}
		if keepFn(cat.AbStateSaveRule(saveType)) {
			continue
		}
		wasPoly := st != nil && st.PolymorphID != 0
		player.RemoveAbState(id)
		if wasPoly {
			broadcastPolymorph(player.CurrentMap, player.MapObjectID, 0xFFFF, id)
		}
		if player.Client != nil {
			inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
			inform.WriteUint32(uint32(id))
			inform.WriteUint32(0)
			_ = player.Client.SendPacket(inform)
		}
		if player.CurrentMap != nil {
			resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			resetCmd.WriteUint16(player.MapObjectID)
			resetCmd.WriteUint32(uint32(id))
			player.CurrentMap.Broadcast(resetCmd, 0)
		}
		removed++
	}
	if removed > 0 {
		if h != nil {
			h.syncPlayerAbStateParams(player)
		} else {
			player.RecalculateAbStateStats()
		}
	}
	return removed
}

// clearPlayerAbStatesOnDie limpia al morir todos los AbStates con IsSaveDie == 0 (SaveType 0 y 1).
func (h *Handler) clearPlayerAbStatesOnDie(player *ZonePlayer) int {
	return h.clearPlayerAbStatesByRule(player, func(r AbStateSaveTypeRule) bool { return r.IsSaveDie })
}

// clearPlayerAbStatesOnMapLink limpia al cambiar de mapa los AbStates con IsSaveLink == 0 (SaveType 0).
func (h *Handler) clearPlayerAbStatesOnMapLink(player *ZonePlayer) int {
	return h.clearPlayerAbStatesByRule(player, func(r AbStateSaveTypeRule) bool { return r.IsSaveLink })
}

// restorePlayerAbStates reconstruye los AbStates persistidos en tCharacterState al ingresar al mapa,
// recalcula stats y envía PROTO_NC_BAT_ABSTATEINFORM_NOEFFECT_CMD (0x242A, 8B) al cliente
// (verificado en Zone.exe aeo_InformAfterLogin VA 0x00409A20).
func (h *Handler) restorePlayerAbStates(player *ZonePlayer, states []*database.CharacterStateData) {
	if player == nil || len(states) == 0 {
		return
	}
	now := time.Now()
	var cat *SkillCatalog
	if h != nil && h.dataStore != nil {
		cat = h.dataStore.SkillCatalog
	}
	restored := false
	for _, cs := range states {
		if cs == nil || cs.RestTime <= 0 || cs.StateNo < 0 {
			continue
		}
		abID := uint16(cs.StateNo)
		dur := time.Duration(cs.StateTime) * time.Millisecond
		restDur := time.Duration(cs.RestTime) * time.Millisecond
		if dur < restDur {
			dur = restDur
		}
		strength := int(cs.StateLevel)
		if strength <= 0 {
			strength = 1
		}
		st := &ActiveAbState{
			ID:        abID,
			Level:     strength,
			Duration:  dur,
			ExpiresAt: now.Add(restDur),
			IsBuff:    true,
			IsDebuff:  false,
		}
		if cat != nil {
			if abDef := cat.LookupAbStateByIndex(abID); abDef != nil {
				st.Name = abDef.InxName
				st.IsBuff = IsAbStateDefBuff(abDef)
				st.IsDebuff = !st.IsBuff
				if sub := cat.LookupSubAbState(abDef.SubAbState, strength); sub != nil {
					st.StateType = uint16(sub.Type)
					st.SubType = uint16(sub.SubType)
					st.Actions = sub.Actions
					applySubAbStateActions(st, sub.Actions, player.MaxHP)
				}
			}
		}
		player.AddAbState(st)
		restored = true
		if player.Client != nil {
			noEff := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_NOEFFECT_CMD)
			noEff.WriteUint32(uint32(abID))
			noEff.WriteUint32(uint32(cs.RestTime))
			_ = player.Client.SendPacket(noEff)
		}
	}
	if restored {
		if h != nil {
			h.syncPlayerAbStateParams(player)
		} else {
			player.RecalculateAbStateStats()
		}
	}
}

// sendAbStateInformAfterLogin emite PROTO_NC_BAT_ABSTATEINFORM_NOEFFECT_CMD (0x242A) para todos los AbStates
// activos del jugador una vez completado el ingreso al mapa (Zone.exe aeo_InformAfterLogin VA 0x00409A20).
func (h *Handler) sendAbStateInformAfterLogin(player *ZonePlayer) {
	if player == nil || player.Client == nil || len(player.ActiveStates) == 0 {
		return
	}
	now := time.Now()
	for id, st := range player.ActiveStates {
		if st == nil || st.ExpiresAt.IsZero() {
			continue
		}
		restMs := int(st.ExpiresAt.Sub(now).Milliseconds())
		if restMs <= 0 {
			continue
		}
		noEff := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_NOEFFECT_CMD)
		noEff.WriteUint32(uint32(id))
		noEff.WriteUint32(uint32(restMs))
		_ = player.Client.SendPacket(noEff)
		if st.PolymorphID != 0 {
			broadcastPolymorph(player.CurrentMap, player.MapObjectID, st.PolymorphID, id)
		}
	}
	if h != nil {
		h.syncPlayerAbStateParams(player)
	}
}
