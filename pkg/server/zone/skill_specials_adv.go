package zone

import (
	"math"
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// =============================================================================
// Fase 29G-2: SkillSpecial Avanzados, Chain Lightning (0x245E), RandomTarget
// (alsst_SkillBlast_RandomTarget @ 0x00583180), SS_SETABSTATEME (0x00416880),
// csl_DmgCoolTimeDown (0x00449080) y modificadores de daño/target/AbState.
// =============================================================================

// EmitLightningWave emite PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD (0x245E, 8B payload = 10B wire).
// Verificado en re/XelZone.exe @ 0x0057975A..0x0057978E y docs/Servicios/Zone.md:
//
//	struct PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD {
//	    uint16 nBIndex;    // índice de casteo/impacto
//	    uint16 nSkillID;   // ID de la skill
//	    uint16 nShotHnd;   // handle origen del salto (caster o target previo)
//	    uint16 nTargetHnd; // handle destino del salto
//	};
func EmitLightningWave(zMap *ZoneMap, castIndex, skillID, shotHnd, targetHnd uint16) {
	if zMap == nil || shotHnd == 0 || targetHnd == 0 {
		return
	}
	pkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD)
	pkt.WriteUint16(castIndex)
	pkt.WriteUint16(skillID)
	pkt.WriteUint16(shotHnd)
	pkt.WriteUint16(targetHnd)
	zMap.broadcastSkillAOI(pkt, shotHnd, 0)
}

// HasChainLightningSpecial indica si la skill utiliza encadenamiento entre objetivos
// (SS_RANDOMTARGETNUMBER = 52 + SS_NEXTTARGETAREA = 53, ej. ChainLightning).
func HasChainLightningSpecial(skill *SkillDef) bool {
	if skill == nil {
		return false
	}
	return skill.HasSpecial(SS_RANDOMTARGETNUMBER) && skill.HasSpecial(SS_NEXTTARGETAREA)
}

// CalcChainJumpDmgMultiplier implementa la reducción progresiva de daño por salto
// verificada en re/XelZone.exe @ 0x00581B9C..0x00581BDE:
//
//	downRate = SpecialVal(SS_DMGDOWNRATE) * jumpIdx
//	if HasSpecial(SS_MAXDMGDOWNRATE) && downRate > SpecialVal(SS_MAXDMGDOWNRATE) {
//	    downRate = SpecialVal(SS_MAXDMGDOWNRATE)
//	}
//	mult = baseMult - (baseMult * downRate) / 1000
func CalcChainJumpDmgMultiplier(skill *SkillDef, baseMult, jumpIdx int) int {
	if baseMult <= 0 {
		baseMult = 1000
	}
	if skill == nil || jumpIdx <= 0 || !skill.HasSpecial(SS_DMGDOWNRATE) {
		return baseMult
	}
	downRate := skill.SpecialVal(SS_DMGDOWNRATE) * jumpIdx
	if skill.HasSpecial(SS_MAXDMGDOWNRATE) {
		maxDown := skill.SpecialVal(SS_MAXDMGDOWNRATE)
		if maxDown >= 0 && downRate > maxDown {
			downRate = maxDown
		}
	}
	if downRate < 0 {
		downRate = 0
	}
	if downRate > 999 {
		downRate = 999
	}
	reduced := baseMult - (baseMult*downRate)/1000
	if reduced < 1 {
		reduced = 1
	}
	return reduced
}

// ChainShotSpeedMs retorna el intervalo estimado entre saltos derivado de SS_SHOTSPEED (56).
func ChainShotSpeedMs(skill *SkillDef) int {
	if skill == nil || !skill.HasSpecial(SS_SHOTSPEED) {
		return 0
	}
	spd := skill.SpecialVal(SS_SHOTSPEED)
	if spd <= 0 {
		return 0
	}
	return spd
}

// SelectChainLightningTargets selecciona la cadena de objetivos a partir del objetivo primario:
// hasta SS_RANDOMTARGETNUMBER (52) objetivos totales (mínimo 1), buscando cada salto dentro de
// SS_NEXTTARGETAREA (53) alrededor del objetivo anterior sin repetir handles ya golpeados.
func SelectChainLightningTargets(zMap *ZoneMap, caster *ZonePlayer, primaryTarget GridEntity, skill *SkillDef, randFn func(int) int) []GridEntity {
	if zMap == nil || primaryTarget == nil || skill == nil {
		return nil
	}
	if randFn == nil {
		randFn = rand.Intn
	}
	maxTargets := skill.SpecialVal(SS_RANDOMTARGETNUMBER)
	if maxTargets <= 0 {
		maxTargets = skill.TargetNumber
	}
	if maxTargets <= 0 {
		maxTargets = 1
	}
	jumpRadius := float64(skill.SpecialVal(SS_NEXTTARGETAREA))
	if jumpRadius <= 0 {
		if skill.Area > 0 {
			jumpRadius = float64(skill.Area)
		} else {
			jumpRadius = 250
		}
	}
	jumpRadiusSq := jumpRadius * jumpRadius

	chain := []GridEntity{primaryTarget}
	visited := map[uint16]bool{primaryTarget.GetHandle(): true}
	if caster != nil {
		visited[caster.MapObjectID] = true
	}

	cur := primaryTarget
	for len(chain) < maxTargets {
		cx, cy := cur.GetPosition()
		var candidates []GridEntity

		for _, mob := range zMap.GetAllMonsters() {
			if mob == nil || visited[mob.Handle] {
				continue
			}
			mob.mu.RLock()
			dead := mob.IsDead || mob.CurHP <= 0
			mob.mu.RUnlock()
			if dead || IsEntityCannotTarget(mob) {
				continue
			}
			mx, my := mob.GetPosition()
			dx := float64(mx - cx)
			dy := float64(my - cy)
			if dx*dx+dy*dy <= jumpRadiusSq {
				candidates = append(candidates, mob)
			}
		}

		// Si el primario era un jugador (PvP), también considerar otros jugadores enemigos cercanos
		if _, primaryIsPlayer := primaryTarget.(*ZonePlayer); primaryIsPlayer {
			zMap.mu.RLock()
			for _, p := range zMap.players {
				if p == nil || visited[p.MapObjectID] || p.State == 3 || (p.Char != nil && p.Char.CurHP <= 0) {
					continue
				}
				if caster != nil && !CanSeeHiddenPlayer(caster, p) {
					continue
				}
				px, py := p.GetPosition()
				dx := float64(px - cx)
				dy := float64(py - cy)
				if dx*dx+dy*dy <= jumpRadiusSq {
					candidates = append(candidates, p)
				}
			}
			zMap.mu.RUnlock()
		}

		if len(candidates) == 0 {
			break
		}
		pick := candidates[randFn(len(candidates))]
		visited[pick.GetHandle()] = true
		chain = append(chain, pick)
		cur = pick
	}
	return chain
}

// ExecuteChainLightningSkill ejecuta una skill de encadenamiento (ej. ChainLightning):
// emite PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD (0x245E) por cada salto y aplica la
// reducción progresiva de daño SS_DMGDOWNRATE (54) / SS_MAXDMGDOWNRATE (55).
func (h *Handler) ExecuteChainLightningSkill(
	caster *ZonePlayer,
	primaryTarget GridEntity,
	skill *SkillDef,
	castIndex uint16,
	empDmg, empKeep uint8,
	baseDmgMult int,
	randFn func(int) int,
) (hitTargets []skillDamageTarget, deadEntities []GridEntity) {
	if caster == nil || caster.CurrentMap == nil || primaryTarget == nil || skill == nil {
		return nil, nil
	}
	chain := SelectChainLightningTargets(caster.CurrentMap, caster, primaryTarget, skill, randFn)
	if len(chain) == 0 {
		return nil, nil
	}
	prevHandle := caster.MapObjectID
	for jumpIdx, target := range chain {
		targetHandle := target.GetHandle()
		EmitLightningWave(caster.CurrentMap, castIndex, skill.ID, prevHandle, targetHandle)
		jumpMult := CalcChainJumpDmgMultiplier(skill, baseDmgMult, jumpIdx)
		res, dead := h.resolveSkillBlastOnEntityWithMult(caster, target, skill, empDmg, empKeep, jumpMult)
		hitTargets = append(hitTargets, res)
		if dead {
			deadEntities = append(deadEntities, target)
		}
		prevHandle = targetHandle
	}
	return hitTargets, deadEntities
}

// SelectRandomTargetsInArea implementa AxialListScanSkillTarget::alsst_SkillBlast_RandomTarget
// (re/XelZone.exe @ 0x00583180) para SS_RANDOMTARGET (63): recolecta objetivos vivos dentro del área
// y escoge aleatoriamente hasta TargetNumber (o SS_RANDOMTARGET value) objetivos.
func SelectRandomTargetsInArea(zMap *ZoneMap, caster *ZonePlayer, centerX, centerY int, skill *SkillDef, randFn func(int) int) []GridEntity {
	if zMap == nil || skill == nil {
		return nil
	}
	if randFn == nil {
		randFn = rand.Intn
	}
	radius := 200.0
	if skill.Area > 0 {
		radius = float64(skill.Area) / 2.0
	}
	radiusSq := radius * radius

	var pool []GridEntity
	for _, mob := range zMap.GetAllMonsters() {
		if mob == nil {
			continue
		}
		mob.mu.RLock()
		dead := mob.IsDead || mob.CurHP <= 0
		mob.mu.RUnlock()
		if dead || IsEntityCannotTarget(mob) {
			continue
		}
		mx, my := mob.GetPosition()
		dx := float64(mx - centerX)
		dy := float64(my - centerY)
		if dx*dx+dy*dy <= radiusSq {
			pool = append(pool, mob)
		}
	}
	if len(pool) == 0 {
		return nil
	}

	limit := skill.TargetNumber
	if v := skill.SpecialVal(SS_RANDOMTARGET); v > 0 && (limit <= 0 || v < limit) {
		limit = v
	}
	if limit <= 0 {
		limit = 1
	}
	if limit >= len(pool) {
		return pool
	}

	// Fisher-Yates parcial determinístico con randFn
	out := make([]GridEntity, 0, limit)
	for i := 0; i < limit; i++ {
		j := i + randFn(len(pool)-i)
		pool[i], pool[j] = pool[j], pool[i]
		out = append(out, pool[i])
	}
	return out
}

// SelectRandomTargetSpot implementa SS_RANDOMTARGETSPOT (73): escoge un punto aleatorio dentro del
// radio especificado alrededor de (centerX, centerY).
func SelectRandomTargetSpot(centerX, centerY, radius int, randFn func(int) int) (int, int) {
	if radius <= 0 {
		return centerX, centerY
	}
	if randFn == nil {
		randFn = rand.Intn
	}
	angleDeg := randFn(360)
	dist := randFn(radius + 1)
	rad := float64(angleDeg) * math.Pi / 180.0
	x := centerX + int(math.Round(math.Cos(rad)*float64(dist)))
	y := centerY + int(math.Round(math.Sin(rad)*float64(dist)))
	return x, y
}

// ApplyTargetHPDownDmgUpRate implementa SS_TARGETHPDOWNDMGUPRATE (57) verificado en
// re/XelZone.exe @ 0x00581B09..0x00581B96:
// incrementa el daño inversamente proporcional al HP% restante del objetivo.
//
//	missingPermille = ((maxHP - curHP) * 1000) / maxHP
//	bonus = (dmg * missingPermille * rate) / 1_000_000
func ApplyTargetHPDownDmgUpRate(skill *SkillDef, target GridEntity, dmg int) int {
	if skill == nil || target == nil || dmg <= 0 || !skill.HasSpecial(SS_TARGETHPDOWNDMGUPRATE) {
		return dmg
	}
	rate := skill.SpecialVal(SS_TARGETHPDOWNDMGUPRATE)
	if rate <= 0 {
		return dmg
	}
	var curHP, maxHP int
	switch t := target.(type) {
	case *ZoneMonster:
		t.mu.RLock()
		curHP = t.CurHP
		maxHP = t.MaxHP
		t.mu.RUnlock()
	case *ZonePlayer:
		if t.Char != nil {
			curHP = t.Char.CurHP
		}
		maxHP = t.MaxHP
	}
	if maxHP <= 0 || curHP >= maxHP {
		return dmg
	}
	if curHP < 0 {
		curHP = 0
	}
	missingPermille := ((maxHP - curHP) * 1000) / maxHP
	bonus := (dmg * missingPermille * rate) / 1000000
	return dmg + bonus
}

// ResolveSkillAbKeepTimeOverride aplica SS_ABKEEPTIME (61) sobrescribiendo/extendiendo KeepTime
// del AbState aplicado por la skill (verificado en so_AbnormalState_Set_SS_SETABSTATEME @ 0x004168C7).
func ResolveSkillAbKeepTimeOverride(skill *SkillDef, baseDur time.Duration) time.Duration {
	if skill == nil || !skill.HasSpecial(SS_ABKEEPTIME) {
		return baseDur
	}
	overrideMs := skill.SpecialVal(SS_ABKEEPTIME)
	if overrideMs <= 0 {
		return baseDur
	}
	return time.Duration(overrideMs) * time.Millisecond
}

// ApplySkillSpecialSetAbStateMe implementa so_AbnormalState_Set_SS_SETABSTATEME
// (re/XelZone.exe @ 0x00416880): aplica el AbState indicado en SS_SETABSTATEME (59)
// al propio caster con EnchantFrom = EF_SKILLSPECIAL (0xD) y soporte de SS_ABKEEPTIME (61).
func (h *Handler) ApplySkillSpecialSetAbStateMe(caster *ZonePlayer, skill *SkillDef, empKeep uint8) bool {
	if caster == nil || skill == nil || !skill.HasSpecial(SS_SETABSTATEME) {
		return false
	}
	abIDVal := skill.SpecialVal(SS_SETABSTATEME)
	if abIDVal <= 0 {
		return false
	}
	abID := uint16(abIDVal)
	var abDef *AbStateDef
	var sub *SubAbStateDef
	name := ""
	dur := 10 * time.Second
	if h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		abDef = h.dataStore.SkillCatalog.LookupAbStateByAnyID(abID)
		if abDef != nil {
			abID = abDef.ID
			name = abDef.InxName
			sub = h.dataStore.SkillCatalog.LookupSubAbState(abDef.SubAbState, 1)
			if sub != nil && sub.KeepTimeMs > 0 {
				dur = time.Duration(sub.KeepTimeMs) * time.Millisecond
			}
		}
	}
	dur = ResolveSkillAbKeepTimeOverride(skill, dur)
	if extraMs := skill.EmpowerKeepTimeBonus(empKeep); extraMs > 0 {
		dur += time.Duration(extraMs) * time.Millisecond
	}
	isBuff := IsAbStateDefBuff(abDef)
	return h.applyOneAbStateToPlayerWithContext(caster, caster, abID, name, 1, dur, isBuff, abDef, sub, EF_SKILLSPECIAL, 0)
}

// ApplySkillSpecialSetAbStateFriend implementa SS_SETABSTATEFRIEND (51): aplica el AbState indicado
// a todos los aliados/miembros de party en área alrededor del caster (respetando SS_ABKEEPTIME).
func (h *Handler) ApplySkillSpecialSetAbStateFriend(caster *ZonePlayer, skill *SkillDef, empKeep uint8) int {
	if caster == nil || caster.CurrentMap == nil || skill == nil || !skill.HasSpecial(SS_SETABSTATEFRIEND) {
		return 0
	}
	abIDVal := skill.SpecialVal(SS_SETABSTATEFRIEND)
	if abIDVal <= 0 {
		return 0
	}
	abID := uint16(abIDVal)
	var abDef *AbStateDef
	var sub *SubAbStateDef
	name := ""
	dur := 10 * time.Second
	if h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		abDef = h.dataStore.SkillCatalog.LookupAbStateByAnyID(abID)
		if abDef != nil {
			abID = abDef.ID
			name = abDef.InxName
			sub = h.dataStore.SkillCatalog.LookupSubAbState(abDef.SubAbState, 1)
			if sub != nil && sub.KeepTimeMs > 0 {
				dur = time.Duration(sub.KeepTimeMs) * time.Millisecond
			}
		}
	}
	dur = ResolveSkillAbKeepTimeOverride(skill, dur)
	if extraMs := skill.EmpowerKeepTimeBonus(empKeep); extraMs > 0 {
		dur += time.Duration(extraMs) * time.Millisecond
	}

	radius := 300.0
	if skill.Area > 0 {
		radius = float64(skill.Area) / 2.0
	}
	radiusSq := radius * radius
	cx, cy := caster.GetPosition()

	caster.CurrentMap.mu.RLock()
	players := make([]*ZonePlayer, 0, len(caster.CurrentMap.players))
	for _, p := range caster.CurrentMap.players {
		players = append(players, p)
	}
	caster.CurrentMap.mu.RUnlock()

	var partyMembers map[int]bool
	if h != nil && h.charRepo != nil && caster.Char != nil {
		if partyNo, _, _, err := h.charRepo.GetPartyByChar(caster.Char.ID); err == nil && partyNo > 0 {
			if members, err := h.charRepo.GetPartyMembers(partyNo); err == nil {
				partyMembers = make(map[int]bool, len(members))
				for _, m := range members {
					if m != nil {
						partyMembers[m.CharNo] = true
					}
				}
			}
		}
	}

	applied := 0
	for _, p := range players {
		if p == nil || p.State == 3 || (p.Char != nil && p.Char.CurHP <= 0) {
			continue
		}
		if p.MapObjectID != caster.MapObjectID && len(partyMembers) > 0 {
			if p.Char == nil || !partyMembers[p.Char.ID] {
				continue
			}
		}
		px, py := p.GetPosition()
		dx := float64(px - cx)
		dy := float64(py - cy)
		if dx*dx+dy*dy > radiusSq {
			continue
		}
		if h.applyOneAbStateToPlayerWithContext(caster, p, abID, name, 1, dur, IsAbStateDefBuff(abDef), abDef, sub, EF_SKILLSPECIAL, 0) {
			applied++
		}
	}
	return applied
}

// ExcludePrimaryTarget implementa SS_NOTTARGET (60): excluye el handle del objetivo primario
// de la lista de objetivos afectados por un daño/efecto secundario.
func ExcludePrimaryTarget(targets []GridEntity, primaryHandle uint16, skill *SkillDef) []GridEntity {
	if skill == nil || !skill.HasSpecial(SS_NOTTARGET) || primaryHandle == 0 || len(targets) == 0 {
		return targets
	}
	out := make([]GridEntity, 0, len(targets))
	for _, t := range targets {
		if t != nil && t.GetHandle() != primaryHandle {
			out = append(out, t)
		}
	}
	return out
}

// CalcDmgShareMultiplier implementa SS_DMGSHARE (71): reparte el daño total entre todos los
// objetivos alcanzados (dmg / targetCount).
func CalcDmgShareMultiplier(skill *SkillDef, baseMult, targetCount int) int {
	if baseMult <= 0 {
		baseMult = 1000
	}
	if skill == nil || !skill.HasSpecial(SS_DMGSHARE) || targetCount <= 1 {
		return baseMult
	}
	shared := baseMult / targetCount
	if shared < 1 {
		shared = 1
	}
	return shared
}

// ActivateCrossCounter activa la postura de contraataque SS_CROSSCOUNTER (34) en el caster,
// leyendo la duración oficial desde SS_ABKEEPTIME o desde el SubAbState asociado a la skill.
func ActivateCrossCounter(caster *ZonePlayer, skill *SkillDef, now time.Time) {
	if caster == nil || skill == nil || !skill.HasSpecial(SS_CROSSCOUNTER) {
		return
	}
	rate := skill.SpecialVal(SS_CROSSCOUNTER)
	if rate <= 0 {
		rate = 1000
	}
	durMs := 0
	if skill.HasSpecial(SS_ABKEEPTIME) && skill.SpecialVal(SS_ABKEEPTIME) > 0 {
		durMs = skill.SpecialVal(SS_ABKEEPTIME)
	}
	if durMs <= 0 && caster.CurrentMap != nil && caster.CurrentMap.handler != nil {
		for _, ab := range skill.AbStates {
			if ab.Name != "" && ab.Name != "-" {
				if _, d, _, _, ok := caster.CurrentMap.handler.resolveAbStateInfo(ab.Name, ab.Strength); ok && d > 0 {
					durMs = int(d.Milliseconds())
					break
				}
			}
		}
	}
	if durMs <= 0 {
		durMs = 5000
	}
	caster.CrossCounterUntil = now.Add(time.Duration(durMs) * time.Millisecond)
	caster.CrossCounterRate = rate
	caster.CrossCounterSkillID = skill.ID
}

// ConsumeCrossCounter evalúa y consume la postura SS_CROSSCOUNTER (34) al recibir un ataque.
// Retorna el daño de contraataque (incomingDmg * CrossCounterRate / 1000) y si se disparó.
func ConsumeCrossCounter(defender *ZonePlayer, incomingDmg int, now time.Time) (int, bool) {
	if defender == nil || incomingDmg <= 0 || defender.CrossCounterUntil.IsZero() {
		return 0, false
	}
	if now.After(defender.CrossCounterUntil) {
		defender.CrossCounterUntil = time.Time{}
		defender.CrossCounterRate = 0
		defender.CrossCounterSkillID = 0
		return 0, false
	}
	rate := defender.CrossCounterRate
	if rate <= 0 {
		rate = 1000
	}
	counterDmg := (incomingDmg * rate) / 1000
	if counterDmg < 1 {
		counterDmg = 1
	}
	defender.CrossCounterUntil = time.Time{}
	defender.CrossCounterRate = 0
	defender.CrossCounterSkillID = 0
	return counterDmg, true
}

// ApplyDebuffTimeAddSpecials implementa SS_CURSETIMEADD (40), SS_FIRETIMEADD (41) y
// SS_POSIONTIMEADD (44): extiende la duración restante de debuffs activos de tipo Curse,
// Fire o Poison en el objetivo según el SpecialValue en milisegundos.
func (h *Handler) ApplyDebuffTimeAddSpecials(target GridEntity, skill *SkillDef, now time.Time) int {
	if target == nil || skill == nil {
		return 0
	}
	curseAdd := 0
	if skill.HasSpecial(SS_CURSETIMEADD) {
		curseAdd = skill.SpecialVal(SS_CURSETIMEADD)
	}
	fireAdd := 0
	if skill.HasSpecial(SS_FIRETIMEADD) {
		fireAdd = skill.SpecialVal(SS_FIRETIMEADD)
	}
	poisonAdd := 0
	if skill.HasSpecial(SS_POSIONTIMEADD) {
		poisonAdd = skill.SpecialVal(SS_POSIONTIMEADD)
	}
	if curseAdd <= 0 && fireAdd <= 0 && poisonAdd <= 0 {
		return 0
	}

	var cat *SkillCatalog
	if h != nil && h.dataStore != nil {
		cat = h.dataStore.SkillCatalog
	}

	states := getEntityActiveStates(target)
	if len(states) == 0 {
		return 0
	}

	extended := 0
	for id, st := range states {
		if st == nil || st.ExpiresAt.IsZero() || now.After(st.ExpiresAt) {
			continue
		}
		var dispelAttr int
		if cat != nil {
			if def := cat.LookupAbStateByIndex(id); def != nil {
				dispelAttr = def.DispelIndex
			}
		}
		lowerName := strings.ToLower(st.Name)
		addMs := 0
		if curseAdd > 0 && (dispelAttr == DA_CURSE || strings.Contains(lowerName, "curse")) {
			addMs += curseAdd
		}
		if poisonAdd > 0 && (dispelAttr == DA_POISON || strings.Contains(lowerName, "poison")) {
			addMs += poisonAdd
		}
		if fireAdd > 0 && (strings.Contains(lowerName, "fire") || strings.Contains(lowerName, "burn") || strings.Contains(lowerName, "flame") || strings.Contains(lowerName, "inferno")) {
			addMs += fireAdd
		}
		if addMs <= 0 {
			continue
		}
		delta := time.Duration(addMs) * time.Millisecond
		st.Duration += delta
		st.ExpiresAt = st.ExpiresAt.Add(delta)
		extended++

		if tp, ok := target.(*ZonePlayer); ok && tp.Client != nil {
			restMs := int(st.ExpiresAt.Sub(now).Milliseconds())
			if restMs < 0 {
				restMs = 0
			}
			inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
			inform.WriteUint32(uint32(id))
			inform.WriteUint32(uint32(restMs))
			_ = tp.Client.SendPacket(inform)
		}
	}
	return extended
}

// ApplyDmgCoolTimeDown implementa CharacterSkillList::csl_DmgCoolTimeDown (re/XelZone.exe @ 0x00449080):
// al causar daño, recorre todos los cooldowns activos del jugador y, para cada skill que tenga
// SS_DMGCOLLTIMEDOWN (46), reduce su tiempo de enfriamiento restante en SpecialVal(SS_DMGCOLLTIMEDOWN) ms.
func (h *Handler) ApplyDmgCoolTimeDown(player *ZonePlayer, now time.Time) int {
	if player == nil || len(player.SkillCooldowns) == 0 || h == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return 0
	}
	reducedCount := 0
	for skillID, cdUntil := range player.SkillCooldowns {
		if !now.Before(cdUntil) {
			continue
		}
		sk := h.dataStore.SkillCatalog.Get(skillID)
		if sk == nil || !sk.HasSpecial(SS_DMGCOLLTIMEDOWN) {
			continue
		}
		decMs := sk.SpecialVal(SS_DMGCOLLTIMEDOWN)
		if decMs <= 0 {
			continue
		}
		newUntil := cdUntil.Add(-time.Duration(decMs) * time.Millisecond)
		if !now.Before(newUntil) {
			delete(player.SkillCooldowns, skillID)
			sendSkillCoolTime(player.Client, skillID, 0)
		} else {
			player.SkillCooldowns[skillID] = newUntil
			sendSkillCoolTime(player.Client, skillID, newUntil.Sub(now))
		}
		reducedCount++
	}
	return reducedCount
}

// IsSkillCenteredOnCaster indica si la skill utiliza SS_HOLDME (42) o SS_SHOOTME (45)
// (sujeción/atracción o disparo centrado en el caster).
func IsSkillCenteredOnCaster(skill *SkillDef) bool {
	if skill == nil {
		return false
	}
	return skill.HasSpecial(SS_HOLDME) || skill.HasSpecial(SS_SHOOTME)
}

// ApplyHoldMePull atrae/sujeta al objetivo hacia la posición del caster cuando la skill tiene SS_HOLDME (42).
func ApplyHoldMePull(zMap *ZoneMap, caster *ZonePlayer, target GridEntity, skill *SkillDef) bool {
	if zMap == nil || caster == nil || target == nil || skill == nil || !skill.HasSpecial(SS_HOLDME) {
		return false
	}
	cx, cy := caster.GetPosition()
	tx, ty := target.GetPosition()
	dx := float64(cx - tx)
	dy := float64(cy - ty)
	dist := math.Hypot(dx, dy)
	if dist < 20 {
		return false
	}
	// Acercar el objetivo a distancia de contacto real (BodySize del objetivo)
	contactDist := 30.0
	if mob, ok := target.(*ZoneMonster); ok && mob != nil && mob.BodySize() > 0 {
		contactDist = float64(mob.BodySize())
	}
	if dist <= contactDist {
		return false
	}
	newX := int32(float64(cx) - (dx/dist)*contactDist)
	newY := int32(float64(cy) - (dy/dist)*contactDist)
	if zMap.blockInfo != nil && zMap.blockInfo.IsWorldMoveBlocked(float64(newX), float64(newY)) {
		return false
	}
	switch t := target.(type) {
	case *ZoneMonster:
		t.mu.Lock()
		t.X = newX
		t.Y = newY
		t.mu.Unlock()
		if zMap.grid != nil {
			zMap.grid.UpdateEntityPosition(t, int(newX), int(newY))
		}
		return true
	case *ZonePlayer:
		if t.Char != nil {
			t.Char.XPos = int(newX)
			t.Char.YPos = int(newY)
			zMap.SyncPlayerPositionAOI(t)
			EmitReinforceRun(t, newX, newY)
			return true
		}
	}
	return false
}

// ApplySkillBackStabAndUtmostMultiplier aplica las extensiones oficiales de data/ActiveSkill.shn:
//   - SS_EXT_UTMOST_ARROW (74): bonus de daño en permille para UtmostArrow01/02
//   - SS_EXT_BACKSTAB (77): bonus de daño cuando el ataque proviene de la espalda (angleDeg >= 135°)
func ApplySkillBackStabAndUtmostMultiplier(skill *SkillDef, attacker, defender GridEntity, baseMult int, explicitAngleDeg int) int {
	if baseMult <= 0 {
		baseMult = 1000
	}
	if skill == nil {
		return baseMult
	}
	if skill.HasSpecial(SS_EXT_UTMOST_ARROW) {
		if bonus := skill.SpecialVal(SS_EXT_UTMOST_ARROW); bonus > 0 {
			baseMult += bonus
		}
	}
	if skill.HasSpecial(SS_EXT_BACKSTAB) {
		angleDeg := explicitAngleDeg
		if angleDeg < 0 && attacker != nil && defender != nil {
			ax, ay := attacker.GetPosition()
			dx, dy := defender.GetPosition()
			var defFacing int16
			switch d := defender.(type) {
			case *ZoneMonster:
				defFacing = d.GetDirect()
			case *ZonePlayer:
				defFacing = int16(d.Rotation) * 2
			}
			angleDeg = CalculateAngleDeg(float64(ax), float64(ay), float64(dx), float64(dy), defFacing)
		}
		if angleDeg >= 135 {
			if bonus := skill.SpecialVal(SS_EXT_BACKSTAB); bonus > 0 {
				baseMult += bonus
			}
		}
	}
	return baseMult
}

// ApplySkillSpecialPostCastHooks despacha los SkillSpecial avanzados al completar el casteo:
// SS_SETABSTATEME (59), SS_SETABSTATEFRIEND (51), SS_CROSSCOUNTER (34), SS_FLYDURINGCAST (18),
// SS_SILVERWING (19), SS_DETECT (27), SS_HIDE (29), SS_Silience (30), SS_MESMERIZE (31), SS_AREATYPE (47).
func (h *Handler) ApplySkillSpecialPostCastHooks(caster *ZonePlayer, target GridEntity, skill *SkillDef, empKeep uint8, now time.Time) {
	if caster == nil || skill == nil {
		return
	}
	for _, sp := range skill.Specials {
		switch sp.Index {
		case SS_SETABSTATEME:
			h.ApplySkillSpecialSetAbStateMe(caster, skill, empKeep)
		case SS_SETABSTATEFRIEND:
			h.ApplySkillSpecialSetAbStateFriend(caster, skill, empKeep)
		case SS_CROSSCOUNTER:
			ActivateCrossCounter(caster, skill, now)
		case SS_DETECT:
			if caster.CurrentMap != nil {
				r := float64(skill.Area)
				if r <= 0 {
					r = 400
				}
				RevealHiddenPlayersInRange(caster.CurrentMap, caster, r)
			}
		case SS_HIDE:
			if caster.CurrentMap != nil && caster.IsHidden() {
				BroadcastHideToEnemies(caster.CurrentMap, caster)
			}
		case SS_FLYDURINGCAST, SS_SILVERWING, SS_Silience, SS_MESMERIZE, SS_AREATYPE:
			// SS_FLYDURINGCAST (18): permite movimiento/vuelo durante casteo
			// SS_SILVERWING (19): estado visual/movilidad SilverWing (gestionado por AbState de la skill)
			// SS_Silience (30) / SS_MESMERIZE (31): aplicados vía AbStates de la skill (SAA_SILIENCE / SubAbState)
			// SS_AREATYPE (47): tipo de geometría AoE (resuelto en selectAoEMonsters / SelectAreaSkillMonsters)
		}
	}
	if target != nil {
		h.ApplyDebuffTimeAddSpecials(target, skill, now)
		if caster.CurrentMap != nil {
			ApplyHoldMePull(caster.CurrentMap, caster, target, skill)
		}
	}
}
