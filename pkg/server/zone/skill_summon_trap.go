package zone

import (
	"math"
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/misc"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// =============================================================================
// Fase 29G-2: SS_SUMMON (32) / SE_SUMMON (13), SS_METAMORPHOSIS (33) /
// SE_METAMORPHOSIS (14) y soporte completo de data/World/Misc/SkillMechanics.json
// (SkillBreedMob: trampas Entrap01..05, proyectiles SlowShot01, totems, summons).
// =============================================================================

// ActiveSkillSummon representa una trampa, totem o invocación activa en un ZoneMap
// creada por una skill con SS_SUMMON (32) / SE_SUMMON (13) y SkillMechanics.json.
type ActiveSkillSummon struct {
	Handle            uint16
	Mob               *ZoneMonster
	Owner             *ZonePlayer
	OwnerHandle       uint16
	Config            misc.SkillBreedMob
	TargetHandle      uint16
	SpawnedAt         time.Time
	ExpiresAt         time.Time
	LastTriggerAt     time.Time
	RemainingTriggers int // Si Config.ActiveTime > 0 && <= 100: contador de activaciones (ej. 1 en Entrap01/SlowShot01)
	ActiveDurationEnd time.Time
	Hidden            bool
	TriggeredCount    int
}

// IsSkillSummon indica si la skill invoca una entidad/trampa/totem (SS_SUMMON=32 o SE_SUMMON=13).
func IsSkillSummon(skill *SkillDef) bool {
	if skill == nil {
		return false
	}
	return skill.EffectType == SE_SUMMON || skill.HasSpecial(SS_SUMMON)
}

// IsSkillMetamorphosis indica si la skill transforma al objetivo (SS_METAMORPHOSIS=33 o SE_METAMORPHOSIS=14).
func IsSkillMetamorphosis(skill *SkillDef) bool {
	if skill == nil {
		return false
	}
	return skill.EffectType == SE_METAMORPHOSIS || skill.HasSpecial(SS_METAMORPHOSIS)
}

// LookupSkillBreedMobs busca todas las filas de SkillMechanics.json -> skillBreedMobs
// asociadas al InxName de la skill (comparación case-insensitive).
func LookupSkillBreedMobs(ds *DataStore, skillInx string) []misc.SkillBreedMob {
	if ds == nil || ds.MiscStore == nil || skillInx == "" {
		return nil
	}
	var out []misc.SkillBreedMob
	for _, entry := range ds.MiscStore.Mechanics().SkillBreedMobs {
		if strings.EqualFold(entry.SkillIndex, skillInx) {
			out = append(out, entry)
		}
	}
	return out
}

// LookupSkillPolymorph busca la entrada de SkillMechanics.json -> polymorph para una skill.
func LookupSkillPolymorph(ds *DataStore, skillInx string) (misc.PolymorphEntry, bool) {
	if ds == nil || ds.MiscStore == nil || skillInx == "" {
		return misc.PolymorphEntry{}, false
	}
	for _, entry := range ds.MiscStore.Mechanics().Polymorph {
		if strings.EqualFold(entry.Skill, skillInx) {
			return entry, true
		}
	}
	return misc.PolymorphEntry{}, false
}

// AddSkillSummon registra un summon/trampa/totem activo en el mapa.
func (m *ZoneMap) AddSkillSummon(s *ActiveSkillSummon) {
	if m == nil || s == nil {
		return
	}
	m.mu.Lock()
	m.skillSummons = append(m.skillSummons, s)
	m.mu.Unlock()
}

// GetActiveSkillSummons retorna una copia de la lista de summons/trampas activos en el mapa.
func (m *ZoneMap) GetActiveSkillSummons() []*ActiveSkillSummon {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*ActiveSkillSummon, len(m.skillSummons))
	copy(out, m.skillSummons)
	return out
}

// despawnSkillSummon remueve el monstruo/trampa del mapa y difunde PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E).
func despawnSkillSummon(zMap *ZoneMap, s *ActiveSkillSummon) {
	if zMap == nil || s == nil {
		return
	}
	if s.Mob != nil {
		s.Mob.mu.Lock()
		s.Mob.IsDead = true
		s.Mob.CurHP = 0
		s.Mob.mu.Unlock()
		zMap.RemoveMonster(s.Handle)
	}
	delPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
	delPkt.WriteUint16(s.Handle)
	zMap.Broadcast(delPkt, 0)
}

// SpawnSkillSummon implementa SS_SUMMON (32) / SE_SUMMON (13) usando data/World/Misc/SkillMechanics.json.
// Spawnea `num` copias de `mobIndex` en la posición `Caster` o `Target`, configura `lifeTime`, `abState`
// inicial (ej. StaEntrapHide), `moveType` (Root/Chase/Rampage/Roam), `filter`, `interval`, `activeTime`
// y `subSkill`, y las registra en el bucle de ticks del mapa.
func (h *Handler) SpawnSkillSummon(
	caster *ZonePlayer,
	target GridEntity,
	fldX, fldY int32,
	skill *SkillDef,
	now time.Time,
) []*ActiveSkillSummon {
	if caster == nil || caster.CurrentMap == nil || skill == nil {
		return nil
	}
	zMap := caster.CurrentMap
	var ds *DataStore
	if h != nil {
		ds = h.dataStore
	}
	if ds == nil {
		ds = zMap.dataStore
	}

	entries := LookupSkillBreedMobs(ds, skill.InxName)
	if len(entries) == 0 {
		return nil
	}

	cx, cy := caster.GetPosition()
	var targetHandle uint16
	tx, ty := int(fldX), int(fldY)
	if target != nil {
		targetHandle = target.GetHandle()
		tx, ty = target.GetPosition()
	} else if fldX == 0 && fldY == 0 {
		tx, ty = cx, cy
	}

	var spawned []*ActiveSkillSummon
	for _, cfg := range entries {
		count := cfg.Num
		if count <= 0 {
			count = 1
		}

		// Posición base: Caster o Target
		baseX, baseY := cx, cy
		if strings.EqualFold(cfg.Target, "Target") {
			baseX, baseY = tx, ty
		}

		for i := 0; i < count; i++ {
			sx, sy := baseX, baseY
			if cfg.Range > 0 && (count > 1 || strings.EqualFold(cfg.Shape, "Random")) {
				ang := float64(i) * (2.0 * math.Pi / float64(count))
				if strings.EqualFold(cfg.Shape, "Random") {
					ang = rand.Float64() * 2.0 * math.Pi
				}
				sx = baseX + int(math.Round(math.Cos(ang)*float64(cfg.Range)))
				sy = baseY + int(math.Round(math.Sin(ang)*float64(cfg.Range)))
			}

			var mob *ZoneMonster
			if zMap.mobCatalog != nil {
				if tmpl := zMap.mobCatalog.LookupTemplate(cfg.MobIndex); tmpl != nil {
					mob = zMap.SpawnMobFromTemplate(tmpl, int32(sx), int32(sy), int16(caster.Rotation)*2, "", 0, false)
				}
			}
			if mob == nil {
				// Fallback determinístico cuando el mapa de test no carga MobInfo.shn completo
				zMap.mu.Lock()
				handle := zMap.nextObjID
				if handle == 0 {
					handle = 20000
				}
				zMap.nextObjID = handle + 1
				zMap.mu.Unlock()
				mob = NewZoneMonster(handle, 0, cfg.MobIndex, zMap.MapID, int32(sx), int32(sy), int16(caster.Rotation)*2, 1, 100, 100, 10, 10, 1, 1, 10, 10, 0)
				mob.InxName = cfg.MobIndex
				mob.RegenIntervalSec = -1
				zMap.AddMonster(mob)
			}

			// Aplicar AbState inicial de la trampa/invocación (ej. StaEntrapHide)
			hidden := false
			if cfg.AbState != "" && cfg.AbState != "-" {
				lowerAb := strings.ToLower(cfg.AbState)
				if strings.Contains(lowerAb, "hide") {
					hidden = true
				}
				if h != nil && ds != nil && ds.SkillCatalog != nil {
					if abID, baseDur, abDef, sub, ok := h.resolveAbStateInfo(cfg.AbState, 1); ok {
						dur := baseDur
						if cfg.LifeTime > 0 {
							dur = time.Duration(cfg.LifeTime) * time.Millisecond
						}
						st := &ActiveAbState{
							ID:           abID,
							Name:         cfg.AbState,
							Level:        1,
							Duration:     dur,
							ExpiresAt:    now.Add(dur),
							IsBuff:       true,
							IsHide:       hidden,
							CasterHandle: caster.MapObjectID,
							EnchantFrom:  EF_SKILLSPECIAL,
						}
						if sub != nil {
							st.Actions = sub.Actions
							applySubAbStateActions(st, sub.Actions, mob.MaxHP)
						}
						if abDef != nil {
							st.StateGrade = int(abDef.StateGrade)
						}
						mob.mu.Lock()
						if mob.ActiveStates == nil {
							mob.ActiveStates = make(map[uint16]*ActiveAbState)
						}
						mob.ActiveStates[abID] = st
						mob.mu.Unlock()
					}
				}
			}

			var expiresAt time.Time
			if cfg.LifeTime > 0 {
				expiresAt = now.Add(time.Duration(cfg.LifeTime) * time.Millisecond)
			} else {
				// Si lifeTime == 0 en tabla (ej. totems sin límite explícito), fallback seguro 150s
				expiresAt = now.Add(150 * time.Second)
			}

			remTriggers := 0
			var activeDurEnd time.Time
			if cfg.ActiveTime > 0 && cfg.ActiveTime <= 100 {
				// Contador de activaciones (ej. Entrap01 activeTime=1, SlowShot01 activeTime=1)
				remTriggers = cfg.ActiveTime
			} else if cfg.ActiveTime > 100 {
				// Ventana de tiempo activo en ms (ej. FirePole01 activeTime=30000 con interval=7000)
				activeDurEnd = now.Add(time.Duration(cfg.ActiveTime) * time.Millisecond)
			}

			s := &ActiveSkillSummon{
				Handle:            mob.Handle,
				Mob:               mob,
				Owner:             caster,
				OwnerHandle:       caster.MapObjectID,
				Config:            cfg,
				TargetHandle:      targetHandle,
				SpawnedAt:         now,
				ExpiresAt:         expiresAt,
				LastTriggerAt:     now,
				RemainingTriggers: remTriggers,
				ActiveDurationEnd: activeDurEnd,
				Hidden:            hidden,
			}
			zMap.AddSkillSummon(s)
			zMap.NotifyServantSummon(caster.MapObjectID, mob.Handle)
			spawned = append(spawned, s)
		}
	}
	return spawned
}

// TickSkillSummons actualiza todas las trampas, totems e invocaciones activas en el mapa:
//   - Despawnea las vencidas por lifeTime, activeTime o muerte del dueño (disappear == "Dead").
//   - Ejecuta movimiento según moveType (Root, Chase, Rampage, Roam).
//   - Evalúa trigger por intervalo o proximidad según filter (Enemy, Target, Always, CasterTarget, TargetAll).
//   - Al activarse, ejecuta subSkill con el dueño como caster sobre applyTarget (MyObj, MyLoc, TargetObj, TargetLoc),
//     decrementa activeTime y despawnea al agotarse.
func TickSkillSummons(zMap *ZoneMap, now time.Time) {
	if zMap == nil {
		return
	}
	zMap.mu.Lock()
	if len(zMap.skillSummons) == 0 {
		zMap.mu.Unlock()
		return
	}
	summons := make([]*ActiveSkillSummon, len(zMap.skillSummons))
	copy(summons, zMap.skillSummons)
	zMap.mu.Unlock()

	var toRemove []*ActiveSkillSummon
	removeSet := make(map[*ActiveSkillSummon]bool)

	for _, s := range summons {
		if s == nil || s.Mob == nil {
			removeSet[s] = true
			continue
		}

		// 1. Verificar expiración por lifeTime, activeDurationEnd o muerte
		s.Mob.mu.RLock()
		mobDead := s.Mob.IsDead || s.Mob.CurHP <= 0
		s.Mob.mu.RUnlock()

		ownerDead := s.Owner == nil || s.Owner.CurrentMap != zMap || s.Owner.State == 3 || (s.Owner.Char != nil && s.Owner.Char.CurHP <= 0)
		expired := (!s.ExpiresAt.IsZero() && !now.Before(s.ExpiresAt)) ||
			(!s.ActiveDurationEnd.IsZero() && !now.Before(s.ActiveDurationEnd))

		if mobDead || expired || (ownerDead && strings.EqualFold(s.Config.Disappear, "Dead")) {
			removeSet[s] = true
			toRemove = append(toRemove, s)
			continue
		}

		// 2. Movimiento según moveType (MiscData_Skill::MDS_AI: Root, Chase, Rampage, Roam)
		triggerTarget := findSummonValidTarget(zMap, s)
		if !strings.EqualFold(s.Config.MoveType, "Root") {
			stepSummonMovement(zMap, s, triggerTarget)
		}

		// 3. Evaluar si debe disparar subSkill
		if s.Config.SubSkill == "" || s.Config.SubSkill == "-" {
			continue
		}

		shouldTrigger := false
		if s.Config.Interval > 0 {
			if now.Sub(s.LastTriggerAt) >= time.Duration(s.Config.Interval)*time.Millisecond {
				if strings.EqualFold(s.Config.Filter, "Always") || triggerTarget != nil {
					shouldTrigger = true
				}
			}
		} else {
			// Trigger inmediato por proximidad (trampas Entrap01..05, proyectiles SlowShot01)
			if strings.EqualFold(s.Config.Filter, "Always") {
				shouldTrigger = true
			} else if triggerTarget != nil {
				sx, sy := s.Mob.GetPosition()
				tx, ty := triggerTarget.GetPosition()
				triggerRadius := summonTriggerRadius(s.Config)
				dx := float64(tx - sx)
				dy := float64(ty - sy)
				if dx*dx+dy*dy <= triggerRadius*triggerRadius {
					shouldTrigger = true
				}
			}
		}

		if !shouldTrigger {
			continue
		}

		s.LastTriggerAt = now
		s.TriggeredCount++
		executeSummonSubSkill(zMap, s, triggerTarget)

		if s.RemainingTriggers > 0 {
			s.RemainingTriggers--
			if s.RemainingTriggers <= 0 {
				removeSet[s] = true
				toRemove = append(toRemove, s)
			}
		}
	}

	if len(removeSet) > 0 {
		zMap.mu.Lock()
		kept := zMap.skillSummons[:0]
		for _, s := range zMap.skillSummons {
			if !removeSet[s] {
				kept = append(kept, s)
			}
		}
		zMap.skillSummons = kept
		zMap.mu.Unlock()

		for _, s := range toRemove {
			despawnSkillSummon(zMap, s)
		}
	}
}

func summonTriggerRadius(cfg misc.SkillBreedMob) float64 {
	if cfg.Range > 0 {
		return float64(cfg.Range)
	}
	if cfg.Aggro > 0 {
		return float64(cfg.Aggro)
	}
	return 100.0
}

// findSummonValidTarget busca un objetivo elegible según SkillBreedMob.Filter
// ("Enemy", "Target", "CasterTarget", "TargetAll", "Always").
func findSummonValidTarget(zMap *ZoneMap, s *ActiveSkillSummon) GridEntity {
	if zMap == nil || s == nil || s.Mob == nil {
		return nil
	}
	filter := strings.ToLower(strings.TrimSpace(s.Config.Filter))
	if filter == "" || filter == "-" {
		return nil
	}

	// Filter "Target" o "CasterTarget": prioriza el objetivo específico designado al castear
	if filter == "target" || filter == "castertarget" {
		hnd := s.TargetHandle
		if hnd == 0 && s.Owner != nil {
			hnd = s.Owner.TargetHandle
		}
		if hnd != 0 && hnd != s.Handle {
			if ent := zMap.GetEntity(hnd); ent != nil && isSummonTargetAlive(ent) {
				return ent
			}
		}
		if filter == "target" {
			return nil
		}
	}

	// Buscar el enemigo vivo más cercano a la trampa/totem (excluyendo la propia trampa y al dueño)
	sx, sy := s.Mob.GetPosition()
	bestDistSq := math.MaxFloat64
	var best GridEntity
	for _, mob := range zMap.GetAllMonsters() {
		if mob == nil || mob.Handle == s.Handle {
			continue
		}
		// No disparar sobre otras trampas/summons del mismo dueño
		if isMobOwnedSummon(zMap, mob.Handle, s.OwnerHandle) {
			continue
		}
		mob.mu.RLock()
		dead := mob.IsDead || mob.CurHP <= 0
		mob.mu.RUnlock()
		if dead {
			continue
		}
		mx, my := mob.GetPosition()
		dx := float64(mx - sx)
		dy := float64(my - sy)
		dSq := dx*dx + dy*dy
		if dSq < bestDistSq {
			bestDistSq = dSq
			best = mob
		}
	}
	return best
}

func isSummonTargetAlive(ent GridEntity) bool {
	switch e := ent.(type) {
	case *ZoneMonster:
		e.mu.RLock()
		alive := !e.IsDead && e.CurHP > 0
		e.mu.RUnlock()
		return alive
	case *ZonePlayer:
		return e.State != 3 && (e.Char == nil || e.Char.CurHP > 0)
	}
	return false
}

func isMobOwnedSummon(zMap *ZoneMap, mobHandle, ownerHandle uint16) bool {
	if zMap == nil || ownerHandle == 0 {
		return false
	}
	zMap.mu.RLock()
	defer zMap.mu.RUnlock()
	for _, s := range zMap.skillSummons {
		if s != nil && s.Handle == mobHandle && s.OwnerHandle == ownerHandle {
			return true
		}
	}
	return false
}

// stepSummonMovement avanza un paso de 100ms para summons con moveType Chase/Rampage/Roam.
func stepSummonMovement(zMap *ZoneMap, s *ActiveSkillSummon, target GridEntity) {
	if zMap == nil || s == nil || s.Mob == nil || target == nil {
		return
	}
	sx, sy := s.Mob.GetPosition()
	tx, ty := target.GetPosition()
	dx := float64(tx - sx)
	dy := float64(ty - sy)
	dist := math.Hypot(dx, dy)
	if dist <= 15.0 {
		return
	}
	// Velocidad real de MobInfo.shn (RunSpeed o WalkSpeed) en tick de 100ms
	speedPerSec := float64(s.Mob.RunSpeed)
	if speedPerSec <= 0 {
		speedPerSec = float64(s.Mob.WalkSpeed)
	}
	if speedPerSec <= 0 {
		speedPerSec = 100.0
	}
	step := speedPerSec * 0.1
	if step > dist {
		step = dist
	}
	nx := int(math.Round(float64(sx) + (dx/dist)*step))
	ny := int(math.Round(float64(sy) + (dy/dist)*step))
	s.Mob.mu.Lock()
	s.Mob.X = int32(nx)
	s.Mob.Y = int32(ny)
	s.Mob.mu.Unlock()
	if zMap.grid != nil {
		zMap.grid.UpdateEntityPosition(s.Mob, nx, ny)
	}
}

// executeSummonSubSkill ejecuta `Config.SubSkill` con el dueño de la trampa/totem como caster
// sobre el objetivo/ubicación determinada por `Config.ApplyTarget` (MyObj, MyLoc, TargetObj, TargetLoc).
func executeSummonSubSkill(zMap *ZoneMap, s *ActiveSkillSummon, triggerTarget GridEntity) {
	if zMap == nil || s == nil || s.Owner == nil || zMap.handler == nil {
		return
	}
	h := zMap.handler
	if h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return
	}
	subSkill := h.dataStore.SkillCatalog.GetByInx(s.Config.SubSkill)
	if subSkill == nil {
		return
	}

	sx, sy := s.Mob.GetPosition()
	centerX, centerY := sx, sy
	if triggerTarget != nil && (strings.EqualFold(s.Config.ApplyTarget, "TargetObj") || strings.EqualFold(s.Config.ApplyTarget, "TargetLoc")) {
		centerX, centerY = triggerTarget.GetPosition()
	}

	castIndex := s.Owner.NextSkillCastIndex()
	var hitTargets []skillDamageTarget
	var deadEntities []GridEntity

	if subSkill.Area > 0 && subSkill.TargetNumber > 1 {
		mobs := selectAoEMonsters(zMap, sx, sy, centerX, centerY, subSkill)
		for _, m := range mobs {
			if m.Handle == s.Handle || isMobOwnedSummon(zMap, m.Handle, s.OwnerHandle) {
				continue
			}
			res, dead := h.resolveSkillBlastOnEntity(s.Owner, m, subSkill, 0, 0)
			hitTargets = append(hitTargets, res)
			if dead {
				deadEntities = append(deadEntities, m)
			}
		}
	} else if triggerTarget != nil {
		res, dead := h.resolveSkillBlastOnEntity(s.Owner, triggerTarget, subSkill, 0, 0)
		hitTargets = append(hitTargets, res)
		if dead {
			deadEntities = append(deadEntities, triggerTarget)
		}
	}

	if len(hitTargets) > 0 && !subSkill.IsPureBuff() {
		emitSkillBashHitDamage(zMap, castIndex, s.Owner.MapObjectID, hitTargets)
	}
	emitSkillBashHitBlast(zMap, castIndex, s.Owner.MapObjectID, subSkill.ID)
	for _, de := range deadEntities {
		emitReallyKill(zMap, de.GetHandle(), s.Owner.MapObjectID)
	}
}

// ApplySkillMetamorphosis implementa SS_METAMORPHOSIS (33) / SE_METAMORPHOSIS (14):
// aplica transformación completa (METAABILITY + METASKIN + PROTO_NC_CHAR_POLYMORPH_CMD 0x10AF),
// consultando SkillMechanics.json -> polymorph cuando corresponde.
func (h *Handler) ApplySkillMetamorphosis(caster, target *ZonePlayer, skill *SkillDef, empKeep uint8) bool {
	if target == nil || skill == nil || !IsSkillMetamorphosis(skill) {
		return false
	}
	applied := h.applySkillAbStatesToPlayerWithCaster(caster, target, skill, empKeep)

	// Si el AbState ya aplicó SAA_METASKIN (PolymorphID != 0), ya se emitió 0x10AF.
	if target.AbPolymorphID != 0 {
		return true
	}

	// Resolver MobID de polimorfismo desde SpecialVal(SS_METAMORPHOSIS) o SkillMechanics.json -> polymorph
	var polyMobID uint16
	if v := skill.SpecialVal(SS_METAMORPHOSIS); v > 0 {
		polyMobID = uint16(v)
	}
	if polyMobID == 0 && h != nil && h.dataStore != nil {
		if polyEntry, ok := LookupSkillPolymorph(h.dataStore, skill.InxName); ok && polyEntry.MobIndex != "" {
			if h.dataStore.MobCatalog != nil {
				if tmpl := h.dataStore.MobCatalog.LookupTemplate(polyEntry.MobIndex); tmpl != nil {
					polyMobID = tmpl.ID
				}
			}
			if polyMobID == 0 {
				polyMobID = uint16(polyEntry.Serial + 1)
			}
		}
	}
	if polyMobID == 0 {
		return applied
	}

	var abID uint16
	if len(skill.AbStates) > 0 && skill.AbStates[0].Name != "" && skill.AbStates[0].Name != "-" && h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if def := h.dataStore.SkillCatalog.LookupAbState(skill.AbStates[0].Name); def != nil {
			abID = def.ID
		}
	}
	target.AbPolymorphID = polyMobID
	if target.CurrentMap != nil {
		broadcastPolymorph(target.CurrentMap, target.MapObjectID, polyMobID, abID)
	}
	return true
}
