package zone

import (
	"math"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// zoneMapLookupKeys retorna las posibles claves de nombre de mapa (MapID, ShortName, Name) en minúsculas
// para consultas contra StateField.shn y MapBuff.shn.
func zoneMapLookupKeys(zMap *ZoneMap, explicitName string) []string {
	seen := make(map[string]struct{}, 4)
	var keys []string
	add := func(s string) {
		k := strings.ToLower(strings.TrimSpace(s))
		if k == "" {
			return
		}
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
	}
	add(explicitName)
	if zMap != nil {
		add(zMap.EffectiveBaseMapID())
		add(zMap.MapID)
		add(zMap.ShortName)
		add(zMap.Name)
	}
	return keys
}

// IsRefuseAbStateOnMap porta 1:1 FieldMap::fm_IsRefuseAbstate (re/XelZone.exe @ 0x00464540) usando StateField.shn.
// Retorna true si el mapa rechaza explícitamente (StateSet == 0) la aplicación de abStateInx
// (por ejemplo, StaHide en BH_Helga y BH_Cracker).
func IsRefuseAbStateOnMap(cat *SkillCatalog, zMap *ZoneMap, mapName, abStateInx string) bool {
	if cat == nil || len(cat.StateFieldsByMap) == 0 || abStateInx == "" {
		return false
	}
	for _, mk := range zoneMapLookupKeys(zMap, mapName) {
		entries := cat.StateFieldsByMap[mk]
		for _, e := range entries {
			if e.StateSet == 0 && strings.EqualFold(e.AbStateInx, abStateInx) {
				return true
			}
		}
	}
	return false
}

// ApplyStateFieldOnMapEnter aplica los AbStates de StateField.shn con StateSet == 1 al entrar a un mapa
// (por ejemplo, B_Cracker en BH_Cracker) marcándolos con FromStateField = true.
func (h *Handler) ApplyStateFieldOnMapEnter(p *ZonePlayer, zMap *ZoneMap, mapName string) int {
	if h == nil || p == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return 0
	}
	cat := h.dataStore.SkillCatalog
	if len(cat.StateFieldsByMap) == 0 {
		return 0
	}
	applied := 0
	for _, mk := range zoneMapLookupKeys(zMap, mapName) {
		entries := cat.StateFieldsByMap[mk]
		for _, e := range entries {
			if e.StateSet != 1 || e.AbStateInx == "" || e.AbStateInx == "-" {
				continue
			}
			abID, dur, def, sub, ok := h.resolveAbStateInfo(e.AbStateInx, 1)
			if !ok {
				continue
			}
			if dur <= 0 {
				dur = 24 * time.Hour
			}
			isBuff := IsAbStateDefBuff(def)
			if h.applyOneAbStateToPlayerWithContext(p, p, abID, e.AbStateInx, 1, dur, isBuff, def, sub, EF_JUSTENCHANTGLOBALACTION, 0) {
				if st := p.GetAbState(abID); st != nil {
					st.FromStateField = true
				}
				applied++
			}
		}
		if len(entries) > 0 {
			break
		}
	}
	return applied
}

// ClearStateFieldOnMapLeave remueve todos los AbStates otorgados por StateField.shn al abandonar el mapa.
func (h *Handler) ClearStateFieldOnMapLeave(p *ZonePlayer, zMap *ZoneMap) int {
	if h == nil || p == nil || len(p.ActiveStates) == 0 {
		return 0
	}
	var toRemove []uint16
	for id, st := range p.ActiveStates {
		if st != nil && st.FromStateField {
			toRemove = append(toRemove, id)
		}
	}
	for _, id := range toRemove {
		h.removeAndNotifyPlayerAbState(p, zMap, id)
	}
	return len(toRemove)
}

// ApplyMapBuffsOnMapEnter porta 1:1 MapBuffDataBox::mbdb_SetAbstate (re/XelZone.exe @ 0x004645C0) usando MapBuff.shn.
// Aplica los buffs de mapa configurados (Tower01, WarBL, WarL, Tower02, WarN) para modeIDLv
// (si modeIDLv == 0, aplica entradas con ModeIDLv == 0 o todas las del mapa si no hay filtro de modo activo).
func (h *Handler) ApplyMapBuffsOnMapEnter(p *ZonePlayer, zMap *ZoneMap, mapName string, modeIDLv uint32) int {
	if h == nil || p == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return 0
	}
	cat := h.dataStore.SkillCatalog
	if len(cat.MapBuffsByMap) == 0 {
		return 0
	}
	applied := 0
	for _, mk := range zoneMapLookupKeys(zMap, mapName) {
		entries := cat.MapBuffsByMap[mk]
		if len(entries) == 0 {
			continue
		}
		for _, e := range entries {
			if modeIDLv != 0 && e.ModeIDLv != modeIDLv {
				continue
			}
			if e.AbStateIDX == "" || e.AbStateIDX == "-" {
				continue
			}
			abID, dur, def, sub, ok := h.resolveAbStateInfo(e.AbStateIDX, 1)
			if !ok {
				continue
			}
			if dur <= 0 {
				dur = 24 * time.Hour
			}
			isBuff := IsAbStateDefBuff(def)
			if h.applyOneAbStateToPlayerWithContext(p, p, abID, e.AbStateIDX, 1, dur, isBuff, def, sub, EF_JUSTENCHANTGLOBALACTION, 0) {
				if st := p.GetAbState(abID); st != nil {
					st.FromMapBuff = true
				}
				applied++
			}
		}
		break
	}
	return applied
}

// ClearMapBuffsOnMapLeave remueve todos los AbStates aplicados por MapBuff.shn al salir del mapa.
func (h *Handler) ClearMapBuffsOnMapLeave(p *ZonePlayer, zMap *ZoneMap) int {
	if h == nil || p == nil || len(p.ActiveStates) == 0 {
		return 0
	}
	var toRemove []uint16
	for id, st := range p.ActiveStates {
		if st != nil && st.FromMapBuff {
			toRemove = append(toRemove, id)
		}
	}
	for _, id := range toRemove {
		h.removeAndNotifyPlayerAbState(p, zMap, id)
	}
	return len(toRemove)
}

// EvaluateStateMobOnSpawn aplica StateMob.shn (6 filas) cuando un monstruo spawnea en zMap:
//   - Caso A: el monstruo spawneado es TargetMobInx y ya existe un ConditionMobInx vivo -> aplica AbStateInx/Strength al spawneado.
//   - Caso B: el monstruo spawneado es ConditionMobInx -> aplica AbStateInx/Strength a todos los TargetMobInx vivos en zMap.
func (h *Handler) EvaluateStateMobOnSpawn(zMap *ZoneMap, spawned *ZoneMonster) int {
	if h == nil || zMap == nil || spawned == nil || spawned.IsDead || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return 0
	}
	cat := h.dataStore.SkillCatalog
	if len(cat.StateMobsByTarget) == 0 {
		return 0
	}

	applied := 0
	spawnInx := strings.ToLower(strings.TrimSpace(spawned.InxName))
	allMobs := zMap.GetAllMonsters()

	// Caso A: spawned es TargetMobInx
	if rules := cat.StateMobsByTarget[spawnInx]; len(rules) > 0 {
		for _, r := range rules {
			condAlive := false
			for _, other := range allMobs {
				if other != nil && !other.IsDead && strings.EqualFold(other.InxName, r.ConditionMobInx) {
					condAlive = true
					break
				}
			}
			if condAlive {
				if h.applyStateMobAbState(zMap, spawned, r.AbStateInx, r.Strength) {
					applied++
				}
			}
		}
	}

	// Caso B: spawned es ConditionMobInx de algún TargetMobInx vivo en el mapa
	for _, rules := range cat.StateMobsByTarget {
		for _, r := range rules {
			if !strings.EqualFold(r.ConditionMobInx, spawned.InxName) {
				continue
			}
			for _, other := range allMobs {
				if other == nil || other.IsDead || !strings.EqualFold(other.InxName, r.TargetMobInx) {
					continue
				}
				if h.applyStateMobAbState(zMap, other, r.AbStateInx, r.Strength) {
					applied++
				}
			}
		}
	}

	return applied
}

// EvaluateStateMobOnDeath evalúa StateMob.shn cuando un monstruo muere en zMap:
// si era ConditionMobInx y no queda otro ConditionMobInx vivo en zMap, remueve el AbState de todos los TargetMobInx.
func (h *Handler) EvaluateStateMobOnDeath(zMap *ZoneMap, dead *ZoneMonster) int {
	if h == nil || zMap == nil || dead == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return 0
	}
	cat := h.dataStore.SkillCatalog
	if len(cat.StateMobsByTarget) == 0 {
		return 0
	}

	removed := 0
	allMobs := zMap.GetAllMonsters()
	for _, rules := range cat.StateMobsByTarget {
		for _, r := range rules {
			if !strings.EqualFold(r.ConditionMobInx, dead.InxName) {
				continue
			}
			// Verificar si queda algún otro ConditionMobInx vivo en el mapa
			anotherAlive := false
			for _, other := range allMobs {
				if other != nil && other.Handle != dead.Handle && !other.IsDead && strings.EqualFold(other.InxName, r.ConditionMobInx) {
					anotherAlive = true
					break
				}
			}
			if anotherAlive {
				continue
			}
			abDef := cat.LookupAbState(r.AbStateInx)
			if abDef == nil {
				continue
			}
			for _, target := range allMobs {
				if target == nil || target.IsDead || !strings.EqualFold(target.InxName, r.TargetMobInx) {
					continue
				}
				target.mu.Lock()
				_, had := target.ActiveStates[abDef.ID]
				if had {
					delete(target.ActiveStates, abDef.ID)
				}
				target.mu.Unlock()
				if had {
					removed++
					resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
					resetCmd.WriteUint16(target.Handle)
					resetCmd.WriteUint32(uint32(abDef.ID))
					zMap.Broadcast(resetCmd, 0)
				}
			}
		}
	}
	return removed
}

func (h *Handler) applyStateMobAbState(zMap *ZoneMap, mob *ZoneMonster, abStateInx string, strength int) bool {
	if mob == nil || abStateInx == "" || abStateInx == "-" {
		return false
	}
	if strength <= 0 {
		strength = 1
	}
	abID, dur, abDef, sub, ok := h.resolveAbStateInfo(abStateInx, strength)
	if !ok {
		return false
	}
	if dur <= 0 {
		dur = 24 * time.Hour
	}
	st := &ActiveAbState{
		ID:           abID,
		Name:         abStateInx,
		Level:        strength,
		Duration:     dur,
		ExpiresAt:    time.Now().Add(dur),
		IsBuff:       true,
		FromStateMob: true,
		EnchantFrom:  EF_JUSTENCHANTIMMORTALMOB,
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
	mob.ActiveStates[abID] = st
	mob.mu.Unlock()

	if zMap != nil {
		setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
		setCmd.WriteUint16(mob.Handle)
		setCmd.WriteUint32(uint32(abID))
		zMap.Broadcast(setCmd, 0)
	}
	return true
}

// removeAndNotifyPlayerAbState remueve un AbState de un jugador, sincroniza parámetros 0x1035
// y emite 0x2429(0) al jugador + 0x2428 al mapa.
func (h *Handler) removeAndNotifyPlayerAbState(p *ZonePlayer, zMap *ZoneMap, abID uint16) {
	if p == nil {
		return
	}
	p.RemoveAbState(abID)
	h.syncPlayerAbStateParams(p)
	if p.Client != nil {
		inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
		inform.WriteUint32(uint32(abID))
		inform.WriteUint32(0)
		_ = p.Client.SendPacket(inform)
	}
	if zMap != nil {
		resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
		resetCmd.WriteUint16(p.MapObjectID)
		resetCmd.WriteUint32(uint32(abID))
		zMap.Broadcast(resetCmd, 0)
	}
}

// collectEligibleAuraRecipients reúne los jugadores elegibles en el mapa del portador dentro de PartyRange
// según la variante oficial del aura:
//   - ASE_Party: miembros de la party del portador (vía charRepo.GetPartyByChar/GetPartyMembers)
//   - ASE_GldAca: miembros de la misma guild / academia (GuildAcademyID o Char.GuildID)
//   - ASE_WedCpl: pareja del portador (CouplePartnerCharID)
//
// Respeta PartyEnchantNumber (si > 0, acota el máximo de receptores adicionales).
func (h *Handler) collectEligibleAuraRecipients(holder *ZonePlayer, def *AbStateDef, elemKind AbnormalStateElementKind) []*ZonePlayer {
	if h == nil || holder == nil || holder.Char == nil || holder.CurrentMap == nil || def == nil {
		return nil
	}
	maxRange := float64(def.PartyRange)
	if maxRange <= 0 {
		maxRange = 1600
	}
	maxRecipients := def.PartyEnchantNumber
	hx, hy := holder.GetPosition()

	var recipients []*ZonePlayer
	tryAdd := func(candidate *ZonePlayer) bool {
		if candidate == nil || candidate.Char == nil || candidate.State == 3 || candidate.MapObjectID == holder.MapObjectID {
			return false
		}
		cx, cy := candidate.GetPosition()
		if math.Hypot(float64(cx-hx), float64(cy-hy)) > maxRange {
			return false
		}
		recipients = append(recipients, candidate)
		return maxRecipients > 0 && len(recipients) >= maxRecipients
	}

	switch elemKind {
	case ASE_GldAca:
		holder.CurrentMap.mu.RLock()
		mapPlayers := make([]*ZonePlayer, 0, len(holder.CurrentMap.players))
		for _, pl := range holder.CurrentMap.players {
			mapPlayers = append(mapPlayers, pl)
		}
		holder.CurrentMap.mu.RUnlock()
		for _, other := range mapPlayers {
			if other == nil || other.Char == nil || other.MapObjectID == holder.MapObjectID {
				continue
			}
			sameAcademy := holder.GuildAcademyID > 0 && other.GuildAcademyID == holder.GuildAcademyID
			if sameAcademy {
				if tryAdd(other) {
					break
				}
			}
		}
	case ASE_WedCpl:
		if holder.CouplePartnerCharID > 0 {
			if partner := h.findPlayerInMapByCharID(holder.CurrentMap, int(holder.CouplePartnerCharID)); partner != nil {
				tryAdd(partner)
			}
		}
	default: // ASE_Party
		if h.charRepo != nil {
			if partyNo, _, _, err := h.charRepo.GetPartyByChar(holder.Char.ID); err == nil && partyNo > 0 {
				if members, err := h.charRepo.GetPartyMembers(partyNo); err == nil {
					for _, m := range members {
						if m == nil || m.CharNo == holder.Char.ID {
							continue
						}
						mp := h.findPlayerInMapByCharID(holder.CurrentMap, m.CharNo)
						if tryAdd(mp) {
							break
						}
					}
				}
			}
		}
	}
	return recipients
}

// ApplyAuraAbStates porta 1:1 AbnormalStatePartyEnchant::ase_Routine (re/XelZone.exe @ 0x0040EDEB..0x0040EE0B):
// PartyState1..5 corresponde al tamaño del grupo en rango (1 miembro -> PartyState[0] .. 5+ -> PartyState[4]),
// evitando apilar los 5 tiers simultáneamente sobre el mismo jugador.
func (h *Handler) ApplyAuraAbStates(caster, holder *ZonePlayer, def *AbStateDef, strength int, dur time.Duration) bool {
	if h == nil || holder == nil || def == nil || !def.HasPartyAura() {
		return false
	}
	elemKind := ResolveAbnormalStateElementKind(def, nil)
	recipients := h.collectEligibleAuraRecipients(holder, def, elemKind)

	// Índice oficial [0..4] = clamp((1 + len(recipients)) - 1, 0, 4) (0x0040EDEB: cmp eax, 4)
	slotIdx := len(recipients)
	if slotIdx < 0 {
		slotIdx = 0
	}
	if slotIdx > 4 {
		slotIdx = 4
	}
	chosenName := def.PartyStates[slotIdx]
	if chosenName == "" || chosenName == "-" || chosenName == "0" {
		for _, psName := range def.PartyStates {
			if psName != "" && psName != "-" && psName != "0" {
				chosenName = psName
				break
			}
		}
	}
	if chosenName == "" || chosenName == "-" || chosenName == "0" {
		return false
	}

	pAbID, _, pDef, pSub, pOK := h.resolveAbStateInfo(chosenName, strength)
	if !pOK {
		return false
	}
	pIsBuff := IsAbStateDefBuff(pDef)
	appliedAny := h.applyOneAbStateToPlayerWithContext(caster, holder, pAbID, chosenName, strength, dur, pIsBuff, pDef, pSub, EF_PARTYBUFF2ME, 0)
	for _, rec := range recipients {
		h.applyOneAbStateToPlayerWithContext(caster, rec, pAbID, chosenName, strength, dur, pIsBuff, pDef, pSub, EF_PARTYBUFF2MEMBER, holder.MapObjectID)
	}
	return appliedAny
}

// TickAuraProximity actualiza en tick1s los estados propagados por auras de Party/GldAca/WedCpl:
// remueve estados con AuraSourceHandle != 0 cuyo portador haya muerto, abandonado el mapa o salido de rango.
func (h *Handler) TickAuraProximity(zMap *ZoneMap, now time.Time) {
	if h == nil || zMap == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return
	}
	zMap.mu.RLock()
	players := make([]*ZonePlayer, 0, len(zMap.players))
	for _, pl := range zMap.players {
		players = append(players, pl)
	}
	zMap.mu.RUnlock()
	if len(players) == 0 {
		return
	}
	byHandle := make(map[uint16]*ZonePlayer, len(players))
	for _, p := range players {
		if p != nil {
			byHandle[p.MapObjectID] = p
		}
	}

	for _, p := range players {
		if p == nil || p.State == 3 || len(p.ActiveStates) == 0 {
			continue
		}
		var stale []uint16
		px, py := p.GetPosition()
		for id, st := range p.ActiveStates {
			if st == nil || st.AuraSourceHandle == 0 {
				continue
			}
			src := byHandle[st.AuraSourceHandle]
			if src == nil || src.State == 3 || src.CurrentMap != zMap {
				stale = append(stale, id)
				continue
			}
			// Verificar que el portador siga teniendo el aura o esté dentro de rango
			maxRange := 1600.0
			if abDef := h.dataStore.SkillCatalog.LookupAbStateByIndex(id); abDef != nil && abDef.MainStateInx != "" && abDef.MainStateInx != "-" {
				if mainDef := h.dataStore.SkillCatalog.LookupAbState(abDef.MainStateInx); mainDef != nil && mainDef.PartyRange > 0 {
					maxRange = float64(mainDef.PartyRange)
				}
			}
			sx, sy := src.GetPosition()
			if math.Hypot(float64(px-sx), float64(py-sy)) > maxRange {
				stale = append(stale, id)
			}
		}
		for _, id := range stale {
			h.removeAndNotifyPlayerAbState(p, zMap, id)
		}
	}
}
