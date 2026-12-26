package zone

import (
	"math"
	"math/rand"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Constantes oficiales de SubAbState.Type / umbrales verificados en re/XelZone.exe (Fase 29F-2).
const (
	// RangeInterceptRangeThreshold es el umbral de distancia (0x12C = 300 unidades) para
	// SubAbnormalStateActorRangeIntercept (re/XelZone.exe @ 0x004074F0).
	RangeInterceptRangeThreshold = 300

	// PartyRechargeMaxDistSq es el radio al cuadrado (0xF4240 = 1,000,000 = 1000^2) para
	// SubAbnormalStateActorPartyRecharge::sasa_Act_Killed (re/XelZone.exe @ 0x004078BF).
	PartyRechargeMaxDistSq = 1_000_000

	// FearMoveInterval es el intervalo de cambio de dirección en movimiento forzado por Fear.
	FearMoveInterval = 500 * time.Millisecond

	// DefaultAreaDamageRadius es el radio por defecto si SAA_AREA no está especificado.
	DefaultAreaDamageRadius = 200
)

// AreaDotTargetEntry modela una entrada PROTO_NC_BAT_AREADOTDAMAGE_CMD::targetinfo (12 bytes exactos).
// Verificado en pkg/protocol/zone_structs_unnamed.go:
//
//	Object[2] + Resthp[4] + Damage[4] + Hpchangeorder[2].
type AreaDotTargetEntry struct {
	Object        uint16
	RestHP        uint32
	Damage        uint32
	HPChangeOrder uint16
}

// EmitAreaDotDamage serializa y difunde PROTO_NC_BAT_AREADOTDAMAGE_CMD (0x245A).
// Header: 5 bytes (Abstate[2] + Centerobject[2] + Num[1]) + Num * 12 bytes (targetinfo).
// Verificado en re/XelZone.exe SubAbnormalStateActorAreaDamage::sasa_Routine @ 0x0040DA66.
func EmitAreaDotDamage(zMap *ZoneMap, abStateID, centerObj uint16, targets []AreaDotTargetEntry) {
	if zMap == nil || len(targets) == 0 {
		return
	}
	num := len(targets)
	if num > 255 {
		num = 255
		targets = targets[:255]
	}
	pkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_AREADOTDAMAGE_CMD)
	pkt.WriteUint16(abStateID)
	pkt.WriteUint16(centerObj)
	pkt.WriteByte(byte(num))
	for _, t := range targets {
		pkt.WriteUint16(t.Object)
		pkt.WriteUint32(t.RestHP)
		pkt.WriteUint32(t.Damage)
		pkt.WriteUint16(t.HPChangeOrder)
	}
	zMap.Broadcast(pkt, 0)
}

// EmitReinforceRun emite PROTO_NC_ACT_REINFORCE_RUN_CMD (0x2049, 8 bytes: SHINE_XY_TYPE X[4]+Y[4])
// al jugador desplazado (knockback SAA_AWAY/SAA_AWAYBACK/SAA_AWAYBACKSPOT o Fear).
// Verificado en pkg/protocol/zone_structs_act.go y pkg/protocol/opcodes.go (0x2049).
func EmitReinforceRun(p *ZonePlayer, x, y int32) {
	if p == nil || p.Client == nil {
		return
	}
	pkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_REINFORCE_RUN_CMD)
	pkt.WriteUint32(uint32(x))
	pkt.WriteUint32(uint32(y))
	_ = p.Client.SendPacket(pkt)
}

// collectAreaTargets escanea el mapa alrededor de holder filtrando por SAA_AREA(55),
// SAA_TARGETENEMY(45), SAA_TARGETALL(64), SAA_TARGETNOTME(66) y SAA_TARGETNUMVER(97).
func collectAreaTargets(zMap *ZoneMap, holder GridEntity, st *ActiveAbState) []GridEntity {
	if zMap == nil || holder == nil || st == nil {
		return nil
	}
	radius := st.AreaRadius
	if radius <= 0 {
		radius = DefaultAreaDamageRadius
	}
	radiusSq := int64(radius) * int64(radius)
	cx, cy := holder.GetPosition()
	holderHandle := getEntityHandle(holder)
	holderPlayer, holderIsPlayer := holder.(*ZonePlayer)
	casterPlayer := holderPlayer
	if st.CasterHandle != 0 {
		if cp, ok := zMap.GetEntity(st.CasterHandle).(*ZonePlayer); ok {
			casterPlayer = cp
		}
	}

	var out []GridEntity
	maxTargets := st.TargetNumber // 0 = sin límite

	// Evaluar jugadores
	for _, p := range zMap.GetPlayers() {
		if p == nil || p.Char == nil || p.State == 3 || p.Char.CurHP <= 0 {
			continue
		}
		if st.TargetNotMe && p.MapObjectID == holderHandle {
			continue
		}
		// Filtro enemigo vs todos (paridad so_mobile_IsEnemy para jugadores en mapas PvP/FreeBattle)
		if st.TargetEnemy && !st.TargetAll {
			if holderIsPlayer && p.MapObjectID == holderHandle {
				continue
			}
			if casterPlayer != nil && !CanAttackPlayer(casterPlayer, p, zMap) {
				continue
			}
		}
		px, py := p.GetPosition()
		dx := int64(px - cx)
		dy := int64(py - cy)
		if dx*dx+dy*dy > radiusSq {
			continue
		}
		out = append(out, p)
		if maxTargets > 0 && len(out) >= maxTargets {
			return out
		}
	}

	// Evaluar monstruos
	for _, m := range zMap.GetAllMonsters() {
		if m == nil {
			continue
		}
		m.mu.RLock()
		dead := m.IsDead || m.CurHP <= 0
		m.mu.RUnlock()
		if dead {
			continue
		}
		if st.TargetNotMe && m.Handle == holderHandle {
			continue
		}
		if st.TargetEnemy && !st.TargetAll && !holderIsPlayer {
			// Si el portador es un mob y solo busca enemigos, omite otros mobs
			continue
		}
		mx, my := m.GetPosition()
		dx := int64(mx - cx)
		dy := int64(my - cy)
		if dx*dx+dy*dy > radiusSq {
			continue
		}
		out = append(out, m)
		if maxTargets > 0 && len(out) >= maxTargets {
			return out
		}
	}

	return out
}

// applyAreaDamageToTargets aplica daño AoE de AreaDamage o Bomb sobre targets y emite 0x245A.
func applyAreaDamageToTargets(h *Handler, zMap *ZoneMap, holder GridEntity, st *ActiveAbState, targets []GridEntity) int {
	if zMap == nil || holder == nil || st == nil || len(targets) == 0 {
		return 0
	}
	var entries []AreaDotTargetEntry
	var casterPlayer *ZonePlayer
	if st.CasterHandle != 0 {
		if e := zMap.GetEntity(st.CasterHandle); e != nil {
			if cp, ok := e.(*ZonePlayer); ok {
				casterPlayer = cp
			}
		}
	}
	if casterPlayer == nil {
		if hp, ok := holder.(*ZonePlayer); ok {
			casterPlayer = hp
		}
	}

	for _, target := range targets {
		switch te := target.(type) {
		case *ZonePlayer:
			if te.Char == nil || te.State == 3 || te.Char.CurHP <= 0 {
				continue
			}
			dmg := ComputeDotTickDamage(st, int(te.EffectiveMaxHP()), te.Char.CurHP, te.ActiveStates)
			if dmg <= 0 {
				continue
			}
			BreakCaptivateOnDamage(zMap, te)
			restHP, isDead := ApplyPlayerDamageWithMinHP(te, dmg)
			order := te.NextHPChangeOrder()
			if te.Client != nil {
				hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
				hpCmd.WriteUint32(restHP)
				hpCmd.WriteUint16(order)
				_ = te.Client.SendPacket(hpCmd)
			}
			if isDead {
				TriggerPlayerKilledAbStateActors(h, zMap, te)
			}
			entries = append(entries, AreaDotTargetEntry{
				Object:        te.MapObjectID,
				RestHP:        restHP,
				Damage:        uint32(dmg),
				HPChangeOrder: order,
			})
		case *ZoneMonster:
			te.mu.RLock()
			dead := te.IsDead || te.CurHP <= 0
			maxHP := int(te.MaxHP)
			curHP := int(te.CurHP)
			states := te.ActiveStates
			te.mu.RUnlock()
			if dead {
				continue
			}
			dmg := ComputeDotTickDamage(st, maxHP, curHP, states)
			if dmg <= 0 {
				continue
			}
			BreakCaptivateOnDamage(zMap, te)
			restHP, _ := zMap.ApplyDamageToMonster(te, casterPlayer, dmg)
			entries = append(entries, AreaDotTargetEntry{
				Object:        te.Handle,
				RestHP:        restHP,
				Damage:        uint32(dmg),
				HPChangeOrder: 0,
			})
		}
	}

	if len(entries) > 0 {
		EmitAreaDotDamage(zMap, st.ID, getEntityHandle(holder), entries)
	}
	return len(entries)
}

// ProcessAreaDamageTick porta SubAbnormalStateActorAreaDamage::sasa_Routine
// (re/XelZone.exe @ 0x0040D8C0, Type="RangeDamage").
// En cada tick SAA_TICK, escanea SAA_AREA(55) filtrando por SAA_TARGETENEMY/ALL/NOTME hasta SAA_TARGETNUMVER(97),
// aplica daño AoE (emitiendo 0x245A) y/o aplica estados secundarios SAA_SETABSTATE(54) (ej. SubStaDeepFearMenDownRate, SubStaGTIVirusMove).
func ProcessAreaDamageTick(h *Handler, zMap *ZoneMap, holder GridEntity, st *ActiveAbState, now time.Time) int {
	if zMap == nil || holder == nil || st == nil || !st.IsAreaDamage {
		return 0
	}
	interval := st.DotInterval
	if interval <= 0 {
		interval = 1 * time.Second
	}
	if !st.LastDotTick.IsZero() && now.Sub(st.LastDotTick) < interval {
		return 0
	}
	st.LastDotTick = now

	targets := collectAreaTargets(zMap, holder, st)
	hits := applyAreaDamageToTargets(h, zMap, holder, st, targets)
	if len(targets) > 0 && h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		abIDs := st.SetAbStateTargets
		if len(abIDs) == 0 && st.SetAbStateTarget != 0 {
			abIDs = []uint16{st.SetAbStateTarget}
		}
		if len(abIDs) > 0 {
			cat := h.dataStore.SkillCatalog
			for _, t := range targets {
				for _, rawOrIdx := range abIDs {
					def := cat.LookupAbStateByAnyID(rawOrIdx)
					if def == nil {
						continue
					}
					sub := cat.LookupSubAbState(def.InxName, 1)
					dur := 5 * time.Second
					if sub != nil && sub.KeepTimeMs > 0 {
						dur = time.Duration(sub.KeepTimeMs) * time.Millisecond
					}
					isBuff := IsAbStateDefBuff(def)
					switch te := t.(type) {
					case *ZonePlayer:
						h.applyOneAbStateToPlayer(te, def.ID, def.InxName, 1, dur, isBuff, sub)
					case *ZoneMonster:
						secSt := &ActiveAbState{
							ID:        def.ID,
							Name:      def.InxName,
							Level:     1,
							Duration:  dur,
							ExpiresAt: now.Add(dur),
							IsBuff:    isBuff,
							IsDebuff:  !isBuff,
						}
						if sub != nil {
							secSt.StateType = uint16(sub.Type)
							secSt.SubType = uint16(sub.SubType)
							secSt.Actions = sub.Actions
							applySubAbStateActions(secSt, sub.Actions, int(te.MaxHP))
						}
						te.AddAbState(secSt)
						setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
						setCmd.WriteUint16(te.Handle)
						setCmd.WriteUint32(uint32(def.ID))
						zMap.Broadcast(setCmd, 0)
					}
				}
			}
			if hits == 0 {
				hits = len(targets)
			}
		}
	}
	return hits
}

// ProcessMagicFieldActorTick ejecuta el actor Type=107 (SubStaEglack04 / SubStaEglackMad04):
// en cada tick SAA_TICK dispara SAA_SETACTIVESKILL(105) centrado en el portador.
func ProcessMagicFieldActorTick(h *Handler, zMap *ZoneMap, holder GridEntity, st *ActiveAbState, now time.Time) bool {
	if h == nil || zMap == nil || holder == nil || st == nil || !st.IsMagicFieldActor || st.SetActiveSkill == 0 {
		return false
	}
	interval := st.DotInterval
	if interval <= 0 {
		interval = 1 * time.Second
	}
	if !st.LastDotTick.IsZero() && now.Sub(st.LastDotTick) < interval {
		return false
	}
	st.LastDotTick = now
	if h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return false
	}
	sk := h.dataStore.SkillCatalog.ByID[st.SetActiveSkill]
	if sk == nil {
		return false
	}
	var caster *ZonePlayer
	if st.CasterHandle != 0 {
		if cp, ok := zMap.GetEntity(st.CasterHandle).(*ZonePlayer); ok {
			caster = cp
		}
	}
	if caster == nil {
		if hp, ok := holder.(*ZonePlayer); ok {
			caster = hp
		}
	}
	if caster == nil {
		return false
	}
	hx, hy := holder.GetPosition()
	mobs := selectAoEMonsters(zMap, hx, hy, hx, hy, sk)
	if len(mobs) > 0 {
		for _, mob := range mobs {
			_, _ = h.resolveSkillBlastOnEntity(caster, mob, sk, 0, 0)
		}
		return true
	}
	_, _ = h.resolveSkillBlastOnEntity(caster, holder, sk, 0, 0)
	return true
}

// DetonateBombAbState porta SubAbnormalStateActorBomb::sasa_DetachObject
// (re/XelZone.exe @ 0x0040C520, Type="Bomb").
// Al expirar el AbState (o al detonarse con SS_BOMBDISPELALL), explota en SAA_AREA(55) infligiendo daño AoE
// y emitiendo PROTO_NC_BAT_AREADOTDAMAGE_CMD (0x245A).
func DetonateBombAbState(h *Handler, zMap *ZoneMap, holder GridEntity, st *ActiveAbState) int {
	if zMap == nil || holder == nil || st == nil || !st.IsBomb {
		return 0
	}
	targets := collectAreaTargets(zMap, holder, st)
	return applyAreaDamageToTargets(h, zMap, holder, st, targets)
}

// TriggerPlayerKilledAbStateActors porta las dos funciones sasa_Act_Killed verificadas en re/XelZone.exe:
//  1. SubAbnormalStateActorSelfRevive::sasa_Act_Killed (0x00407910): SAA_REVIVEHEALRATE(40) / SAA_DEADLYBLESSING(43)
//     marca PendingRevive=true y PendingReviveRate=rate en el jugador muerto.
//  2. SubAbnormalStateActorPartyRecharge::sasa_Act_Killed (0x00407730): SAA_DEADHPSPRECOVRATE(24)
//     recarga HP y SP a todos los miembros vivos de la party dentro de distSq < 0xF4240 (1000 unidades).
func TriggerPlayerKilledAbStateActors(h *Handler, zMap *ZoneMap, victim *ZonePlayer) (selfReviveTriggered bool, partyRecharged int) {
	if victim == nil || len(victim.ActiveStates) == 0 {
		return false, 0
	}

	var consumedSelfRevive []uint16
	var dieExplodeStates []*ActiveAbState
	partyRechargeRate := 0

	for id, st := range victim.ActiveStates {
		if st == nil {
			continue
		}
		// 0. SAA_DOTDIEDAMAGE (67): explosión AoE al morir el portador (ej. SubStaGTIBomb1)
		if st.DotDieDamage > 0 && st.AreaRadius > 0 {
			dieExplodeStates = append(dieExplodeStates, st)
		}
		// 1. SubAbnormalStateActorSelfRevive::sasa_Act_Killed (0x00407910)
		if st.IsSelfRevive || st.ReviveHealRate > 0 || st.DeadlyBlessing > 0 {
			rate := st.ReviveHealRate
			if rate <= 0 {
				rate = 1000 // 100% por defecto si solo tiene DeadlyBlessing o flag SelfRevive
			}
			victim.PendingRevive = true
			victim.PendingReviveRate = uint16(rate)
			selfReviveTriggered = true
			consumedSelfRevive = append(consumedSelfRevive, id)
		}
		// 2. SubAbnormalStateActorPartyRecharge::sasa_Act_Killed (0x00407730)
		if st.IsPartyRecharge || st.DeadHPSPRecovRate > 0 {
			rate := st.DeadHPSPRecovRate
			if rate > partyRechargeRate {
				partyRechargeRate = rate
			}
		}
	}

	// Ejecutar explosiones SAA_DOTDIEDAMAGE en área al morir
	if zMap != nil {
		for _, expSt := range dieExplodeStates {
			explodeSpec := *expSt
			explodeSpec.DotDamage = expSt.DotDieDamage
			targets := collectAreaTargets(zMap, victim, &explodeSpec)
			applyAreaDamageToTargets(h, zMap, victim, &explodeSpec, targets)
		}
	}

	// Remover estados SelfRevive consumidos y notificar al cliente
	for _, id := range consumedSelfRevive {
		notifyRemovePlayerAbState(victim, zMap, id)
	}
	if selfReviveTriggered && victim.Client != nil {
		// Emitir PROTO_NC_SKILL_SOMEONEREVAVALTOME_CMD (0x4829, 0 bytes según Zone.pdb) para habilitar auto-resurrección
		revCmd := protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_SOMEONEREVAVALTOME_CMD)
		_ = victim.Client.SendPacket(revCmd)
	}

	// Ejecutar PartyRecharge sobre miembros vivos de la party en rango < 1000 (0xF4240)
	if partyRechargeRate > 0 && zMap != nil && victim.Char != nil {
		vx, vy := victim.GetPosition()
		var partyCharIDs map[int]bool
		if h != nil && h.charRepo != nil {
			if partyNo, _, _, err := h.charRepo.GetPartyByChar(victim.Char.ID); err == nil && partyNo > 0 {
				if members, err := h.charRepo.GetPartyMembers(partyNo); err == nil {
					partyCharIDs = make(map[int]bool, len(members))
					for _, m := range members {
						if m != nil {
							partyCharIDs[m.CharNo] = true
						}
					}
				}
			}
		}

		for _, member := range zMap.GetPlayers() {
			if member == nil || member.Char == nil || member.MapObjectID == victim.MapObjectID {
				continue
			}
			// Solo miembros de la misma party (en 0x00407881..0x004078B4: vivos, state != 0 y state != 3)
			if partyCharIDs != nil {
				if !partyCharIDs[member.Char.ID] {
					continue
				}
			} else if h != nil && h.charRepo != nil {
				// Tiene repo pero víctima no está en party -> nadie recarga
				continue
			}
			if member.State == 0 || member.State == 3 || member.Char.CurHP <= 0 {
				continue
			}
			mx, my := member.GetPosition()
			dx := int64(mx - vx)
			dy := int64(my - vy)
			if dx*dx+dy*dy >= PartyRechargeMaxDistSq {
				continue
			}
			maxHP := int(member.EffectiveMaxHP())
			maxSP := int(member.EffectiveMaxSP())
			addHP := (maxHP * partyRechargeRate) / 1000
			addSP := (maxSP * partyRechargeRate) / 1000
			if addHP > 0 {
				member.Char.CurHP += addHP
				if member.Char.CurHP > maxHP {
					member.Char.CurHP = maxHP
				}
				if member.Client != nil {
					hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
					hpCmd.WriteUint32(uint32(member.Char.CurHP))
					hpCmd.WriteUint16(member.NextHPChangeOrder())
					_ = member.Client.SendPacket(hpCmd)
				}
			}
			if addSP > 0 {
				member.Char.CurSP += addSP
				if member.Char.CurSP > maxSP {
					member.Char.CurSP = maxSP
				}
				if member.Client != nil {
					spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
					spCmd.WriteUint32(uint32(member.Char.CurSP))
					_ = member.Client.SendPacket(spCmd)
				}
			}
			partyRecharged++
		}
	}

	return selfReviveTriggered, partyRecharged
}

// HasDeadlyBlessing indica si el jugador tiene activo SAA_DEADLYBLESSING (43), evitando penalización de muerte.
func HasDeadlyBlessing(p *ZonePlayer) bool {
	if p == nil {
		return false
	}
	for _, st := range p.ActiveStates {
		if st != nil && st.DeadlyBlessing > 0 {
			return true
		}
	}
	return false
}

// ApplyRangeIntercept porta 1:1 SubAbnormalStateActorRangeIntercept::sasa_Act_DamegeIntercept
// (re/XelZone.exe @ 0x004074F0): intercepta ataques con rango > 300 (0x12C).
// Exacto según ASM: si RestCount > 0, decrementa RestCount y anula el daño a 0; si RestCount <= 0, expira el estado.
func ApplyRangeIntercept(zMap *ZoneMap, attacker, defender GridEntity, dmg int) int {
	if attacker == nil || defender == nil || dmg <= 0 {
		return dmg
	}
	ax, ay := attacker.GetPosition()
	dx, dy := defender.GetPosition()
	distSq := int64(ax-dx)*int64(ax-dx) + int64(ay-dy)*int64(ay-dy)
	if distSq <= int64(RangeInterceptRangeThreshold)*int64(RangeInterceptRangeThreshold) {
		return dmg
	}

	switch d := defender.(type) {
	case *ZonePlayer:
		var expired []uint16
		for id, st := range d.ActiveStates {
			if st == nil || !st.IsRangeIntercept {
				continue
			}
			if st.RestCount > 0 {
				st.RestCount--
				dmg = 0
				if st.RestCount <= 0 {
					expired = append(expired, id)
				}
				break
			}
			expired = append(expired, id)
		}
		for _, id := range expired {
			notifyRemovePlayerAbState(d, zMap, id)
		}
		if len(expired) > 0 {
			d.RecalculateAbStateStats()
		}
	case *ZoneMonster:
		d.mu.Lock()
		var expired []uint16
		for id, st := range d.ActiveStates {
			if st == nil || !st.IsRangeIntercept {
				continue
			}
			if st.RestCount > 0 {
				st.RestCount--
				dmg = 0
				if st.RestCount <= 0 {
					expired = append(expired, id)
				}
				break
			}
			expired = append(expired, id)
		}
		for _, id := range expired {
			delete(d.ActiveStates, id)
		}
		d.mu.Unlock()
	}
	return dmg
}

// ApplyLastDmgRatioByAtk porta 1:1 SubAbnormalStateActorLastDmgRatio::sasa_Act_LastDamegeInterceptByAtk
// (re/XelZone.exe @ 0x00407570): lee SAA_TOTALDAMAGERATE (0x32 = 50) y aplica dmg = (dmg * arg) / 1000.
func ApplyLastDmgRatioByAtk(attacker GridEntity, dmg int) int {
	if attacker == nil || dmg <= 0 {
		return dmg
	}
	states := getEntityActiveStates(attacker)
	for _, st := range states {
		if st == nil || !st.IsLastDmgRatioAtk || st.TotalDamageRate <= 0 {
			continue
		}
		dmg = (dmg * st.TotalDamageRate) / 1000
		if dmg < 0 {
			dmg = 0
		}
	}
	return dmg
}

// ApplyLastDmgRatioByDef porta 1:1 SubAbnormalStateActorLastDmgRatio_DefSide::sasa_Act_LastDamegeInterceptByDef
// (re/XelZone.exe @ 0x00407650) y SubAbnormalStateActerTimeAttack::sasa_Act_LastDamegeInterceptByDef
// (re/XelZone.exe @ 0x0040BA30).
func ApplyLastDmgRatioByDef(defender GridEntity, dmg int, now time.Time) int {
	if defender == nil || dmg <= 0 {
		return dmg
	}
	states := getEntityActiveStates(defender)
	for _, st := range states {
		if st == nil {
			continue
		}
		// 1. SubAbnormalStateActorLastDmgRatio_DefSide (0x00407650): SAA_TOTALDAMAGERATE (0x32 = 50)
		if st.IsLastDmgRatioDef && st.TotalDamageRate > 0 {
			dmg = (dmg * st.TotalDamageRate) / 1000
			if dmg < 0 {
				dmg = 0
			}
		}
		// 2. SubAbnormalStateActerTimeAttack (0x0040BA30):
		// Exacto según ASM: si strength < 2, acelera el tiempo restante con SAA_DISPELSPEEDRATE (0x33=51, default 1000)
		// y promociona strength a 2; además aplica TotalDamageRate si fue configurado.
		if st.IsTimeAttack {
			if st.Level < 2 {
				speedRate := st.DispelSpeedRate
				if speedRate <= 0 {
					speedRate = 1000
				}
				if !st.ExpiresAt.IsZero() && st.ExpiresAt.After(now) {
					remainMs := st.ExpiresAt.Sub(now).Milliseconds()
					newRemainMs := (remainMs * 1000) / int64(speedRate)
					st.ExpiresAt = now.Add(time.Duration(newRemainMs) * time.Millisecond)
				}
				st.Level = 2
			}
			if st.TotalDamageRate > 0 {
				dmg = (dmg * st.TotalDamageRate) / 1000
				if dmg < 0 {
					dmg = 0
				}
			}
		}
	}
	return dmg
}

// ApplyDamageMinusByRange porta 1:1 SubAbnormalStateDamageMinus::sasa_Act_DagamgeMinusByRange (0x004094D0)
// y SubAbnormalStateRangeDamageMinusAtk::sasa_Act_DagamgeMinusByRange (0x004095F0).
func ApplyDamageMinusByRange(attacker, defender GridEntity, dmg int) int {
	return ApplyDamageMinusByRangeWithBase(attacker, defender, dmg, 0)
}

// ApplyDamageMinusByRangeWithBase aplica la reducción condicional por distancia usando baseRange real
// del ataque/habilidad y separando estrictamente estados defensivos (0x004094D0) vs ofensivos (0x004095F0).
func ApplyDamageMinusByRangeWithBase(attacker, defender GridEntity, dmg int, baseRange int) int {
	if attacker == nil || defender == nil || dmg <= 0 {
		return dmg
	}
	if baseRange < 0 {
		baseRange = 0
	}
	ax, ay := attacker.GetPosition()
	dx, dy := defender.GetPosition()
	distSq := int64(ax-dx)*int64(ax-dx) + int64(ay-dy)*int64(ay-dy)

	applyFromStates := func(states map[uint16]*ActiveAbState, defaultBaseRange int64, isDefSide bool) {
		for _, st := range states {
			if st == nil || st.DmgDownRate <= 0 {
				continue
			}
			if isDefSide {
				if st.IsDamageMinusAtk && !st.IsDamageMinusDef {
					continue
				}
				if !st.IsDamageMinusDef && !st.HasMeleeCond && !st.HasRangeCond && st.RangeOverDist <= 0 {
					continue
				}
			} else {
				if !st.IsDamageMinusAtk {
					continue
				}
			}
			var threshold int64
			if st.RangeOverDist > 0 {
				threshold = int64(st.RangeOverDist)
			} else {
				// Fórmula exacta ASM 0x00409556..0x00409562: ((5 * range + 0x258) * 2) >> 3
				threshold = ((5*defaultBaseRange + 600) * 2) >> 3
			}
			threshSq := threshold * threshold

			matched := false
			if st.HasRangeCond || st.RangeOverDist > 0 {
				if distSq > threshSq {
					matched = true
				}
			} else if st.HasMeleeCond {
				if distSq <= threshSq {
					matched = true
				}
			}
			if matched {
				dmg -= (dmg * st.DmgDownRate) / 1000
				if dmg < 0 {
					dmg = 0
				}
			}
		}
	}

	// Defensor (0x004094D0: SubAbnormalStateDamageMinus)
	applyFromStates(getEntityActiveStates(defender), int64(baseRange), true)
	// Atacante (0x004095F0: SubAbnormalStateRangeDamageMinusAtk)
	applyFromStates(getEntityActiveStates(attacker), int64(baseRange), false)

	return dmg
}

// GetCastDelayMs porta 1:1 SubAbnormalStateActorCastDelay::sasa_Act_CastDelay (re/XelZone.exe @ 0x004072B0).
// Devuelve el retardo adicional de casteo acumulado por SAA_CASTINGTIMEPLUS (0x1D = 29).
func GetCastDelayMs(p *ZonePlayer) int {
	if p == nil {
		return 0
	}
	return p.AbCastTimeMod + p.AbCastDelayMs
}

// ConsumeDelCastTime porta 1:1 SubAbnormalStateActorDelCastTime::sasa_Act_DelCastTime (re/XelZone.exe @ 0x004024D0).
// Exacto según ASM: si el jugador tiene un estado DelCastTime activo, anula *castMs = 0 y expira el estado de inmediato.
func ConsumeDelCastTime(zMap *ZoneMap, p *ZonePlayer, castMs *int) bool {
	if p == nil || !p.AbDelCastTime {
		return false
	}
	if castMs != nil {
		*castMs = 0
	}
	var toRemove []uint16
	for id, st := range p.ActiveStates {
		if st != nil && st.DelCastTime {
			toRemove = append(toRemove, id)
		}
	}
	for _, id := range toRemove {
		notifyRemovePlayerAbState(p, zMap, id)
	}
	if len(toRemove) > 0 {
		p.RecalculateAbStateStats()
	}
	return true
}

// HasIgnoreCoolTime porta 1:1 SubAbnormalStateActorIgnoreCoolTime::sasa_Act_CoolTimeIgnore (re/XelZone.exe @ 0x00500380).
func HasIgnoreCoolTime(p *ZonePlayer) bool {
	return p != nil && p.AbIgnoreCoolTime
}

// ApplyUseSPDown porta 1:1 SubAbnormalStateActorUseSPDown::sasa_Act_UseSPDown (re/XelZone.exe @ 0x004021D0).
// Aplica SAA_USESPRATE (72) y SAA_USESPDOWN (0x64 = 100): spCost -= (spCost * useSPDown) / 1000.
func ApplyUseSPDown(p *ZonePlayer, spCost int) int {
	if p == nil || spCost <= 0 {
		return spCost
	}
	if p.AbUseSPRate != 0 {
		spCost += (spCost * p.AbUseSPRate) / 1000
	}
	if p.AbUseSPDown != 0 {
		spCost -= (spCost * p.AbUseSPDown) / 1000
	}
	if spCost < 0 {
		spCost = 0
	}
	return spCost
}

// CheckAndConsumeSilence verifica silencio normal (SubAbnormalStateActorSilence) y
// SubAbnormalStateActorSilencetoone ("OneUseSilence").
// Si el bloqueo proviene de OneUseSilence, consume (remueve) ese AbState tras bloquear 1 skill.
func CheckAndConsumeSilence(zMap *ZoneMap, p *ZonePlayer) bool {
	if p == nil || len(p.ActiveStates) == 0 {
		return false
	}
	hasPermanentSilence := false
	var oneUseIDs []uint16
	for id, st := range p.ActiveStates {
		if st == nil {
			continue
		}
		if st.IsOneUseSilence {
			oneUseIDs = append(oneUseIDs, id)
		} else if st.IsSilence {
			hasPermanentSilence = true
		}
	}
	if len(oneUseIDs) > 0 {
		for _, id := range oneUseIDs {
			notifyRemovePlayerAbState(p, zMap, id)
		}
		p.RecalculateAbStateStats()
		return true
	}
	return hasPermanentSilence
}

// IsEntityFeared indica si la entidad está bajo SubAbnormalStateFear (SAA_FEAR = 38).
func IsEntityFeared(entity GridEntity) bool {
	for _, st := range getEntityActiveStates(entity) {
		if st != nil && st.IsFear {
			return true
		}
	}
	return false
}

// IsEntityCaptivated indica si la entidad está bajo SubAbnormalStateCaptivate (Mesmerize).
func IsEntityCaptivated(entity GridEntity) bool {
	for _, st := range getEntityActiveStates(entity) {
		if st != nil && st.IsCaptivate {
			return true
		}
	}
	return false
}

// IsEntityCannotTarget indica si la entidad está bajo SubAbnormalStateCannotTarget
// (no puede ser seleccionada en handleTargettingReq ni escaneada por aggro de mobs).
func IsEntityCannotTarget(entity GridEntity) bool {
	for _, st := range getEntityActiveStates(entity) {
		if st != nil && st.IsCannotTarget {
			return true
		}
	}
	return false
}

// BreakCaptivateOnDamage porta el comportamiento oficial de SubAbnormalStateCaptivate:
// al recibir cualquier daño, el estado de hipnosis/mesmerize se rompe inmediatamente.
func BreakCaptivateOnDamage(zMap *ZoneMap, entity GridEntity) bool {
	if entity == nil {
		return false
	}
	switch e := entity.(type) {
	case *ZonePlayer:
		var toRemove []uint16
		for id, st := range e.ActiveStates {
			if st != nil && st.IsCaptivate {
				toRemove = append(toRemove, id)
			}
		}
		if len(toRemove) == 0 {
			return false
		}
		for _, id := range toRemove {
			notifyRemovePlayerAbState(e, zMap, id)
		}
		e.RecalculateAbStateStats()
		return true
	case *ZoneMonster:
		e.mu.Lock()
		var toRemove []uint16
		for id, st := range e.ActiveStates {
			if st != nil && st.IsCaptivate {
				toRemove = append(toRemove, id)
			}
		}
		for _, id := range toRemove {
			delete(e.ActiveStates, id)
		}
		e.mu.Unlock()
		if len(toRemove) > 0 && zMap != nil {
			for _, id := range toRemove {
				resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
				resetCmd.WriteUint16(e.Handle)
				resetCmd.WriteUint32(uint32(id))
				zMap.Broadcast(resetCmd, 0)
			}
		}
		return len(toRemove) > 0
	}
	return false
}

// TickFearForcedMovement porta SubAbnormalStateFear::sasa_Routine (re/XelZone.exe @ 0x00406E34, SAA_FEAR=38).
// Mientras dura Fear, mueve periódicamente al jugador o monstruo en una dirección aleatoria libre
// validada contra .shbd (blockInfo) y emite PROTO_NC_ACT_REINFORCE_RUN_CMD (0x2049) al jugador.
func TickFearForcedMovement(zMap *ZoneMap, entity GridEntity, now time.Time) bool {
	if zMap == nil || entity == nil {
		return false
	}
	var fearState *ActiveAbState
	for _, st := range getEntityActiveStates(entity) {
		if st != nil && st.IsFear {
			fearState = st
			break
		}
	}
	if fearState == nil {
		return false
	}
	if !fearState.LastFearMove.IsZero() && now.Sub(fearState.LastFearMove) < FearMoveInterval {
		return false
	}
	fearState.LastFearMove = now

	cx, cy := entity.GetPosition()
	stepDist := 80.0
	startIdx := rand.Intn(8)
	var destX, destY int
	found := false

	for i := 0; i < 8; i++ {
		angle := float64((startIdx+i)%8) * (math.Pi / 4.0)
		candX := cx + int(math.Round(math.Cos(angle)*stepDist))
		candY := cy + int(math.Round(math.Sin(angle)*stepDist))
		if zMap.blockInfo != nil && zMap.blockInfo.IsWorldMoveBlocked(float64(candX), float64(candY)) {
			continue
		}
		destX, destY = candX, candY
		found = true
		break
	}
	if !found {
		return false
	}

	switch e := entity.(type) {
	case *ZonePlayer:
		if e.State == 3 || (e.Char != nil && e.Char.CurHP <= 0) {
			return false
		}
		e.IsAutoAttacking = false
		e.PendingCast = nil
		if e.Char != nil {
			e.Char.XPos = destX
			e.Char.YPos = destY
		}
		zMap.SyncPlayerPositionAOI(e)
		EmitReinforceRun(e, int32(destX), int32(destY))
		return true
	case *ZoneMonster:
		e.mu.Lock()
		dead := e.IsDead || e.CurHP <= 0
		if !dead {
			e.X = int32(destX)
			e.Y = int32(destY)
			e.IsMoving = false
		}
		e.mu.Unlock()
		if dead {
			return false
		}
		if zMap.grid != nil {
			zMap.grid.UpdateEntityPosition(e, destX, destY)
		}
		return true
	}
	return false
}

// ApplyKnockbackAway porta AbnormalStateReinforcedMove para SAA_AWAY(49), SAA_AWAYBACK(79) y SAA_AWAYBACKSPOT(109).
// Calcula destino en dirección opuesta al caster validando colisión .shbd paso a paso,
// desplaza la entidad y emite PROTO_NC_ACT_REINFORCE_RUN_CMD (0x2049).
func ApplyKnockbackAway(zMap *ZoneMap, caster, target GridEntity, dist int) (newX, newY int32, moved bool) {
	if zMap == nil || target == nil || dist <= 0 {
		return 0, 0, false
	}
	tx, ty := target.GetPosition()
	var dirX, dirY float64 = 1.0, 0.0
	if caster != nil {
		cx, cy := caster.GetPosition()
		dx := float64(tx - cx)
		dy := float64(ty - cy)
		length := math.Hypot(dx, dy)
		if length > 0.001 {
			dirX = dx / length
			dirY = dy / length
		}
	}

	// Avanzar en pasos discretos validando .shbd para detenerse justo antes de paredes
	const stepSize = 20.0
	steps := int(math.Ceil(float64(dist) / stepSize))
	if steps < 1 {
		steps = 1
	}
	bestX, bestY := tx, ty
	for i := 1; i <= steps; i++ {
		curDist := float64(dist) * (float64(i) / float64(steps))
		candX := tx + int(math.Round(dirX*curDist))
		candY := ty + int(math.Round(dirY*curDist))
		if zMap.blockInfo != nil && zMap.blockInfo.IsWorldMoveBlocked(float64(candX), float64(candY)) {
			break
		}
		bestX, bestY = candX, candY
	}

	if bestX == tx && bestY == ty {
		return int32(tx), int32(ty), false
	}

	switch t := target.(type) {
	case *ZonePlayer:
		if t.Char != nil {
			t.Char.XPos = bestX
			t.Char.YPos = bestY
		}
		zMap.SyncPlayerPositionAOI(t)
		EmitReinforceRun(t, int32(bestX), int32(bestY))
	case *ZoneMonster:
		t.mu.Lock()
		t.X = int32(bestX)
		t.Y = int32(bestY)
		t.IsMoving = false
		t.mu.Unlock()
		if zMap.grid != nil {
			zMap.grid.UpdateEntityPosition(t, bestX, bestY)
		}
	}
	return int32(bestX), int32(bestY), true
}

// ApplyReleaseAction porta SAA_RELESEACTION (62): interrumpe casteo, auto-ataque o descanso (Tent/Sit sin montura).
func ApplyReleaseAction(p *ZonePlayer) {
	if p == nil {
		return
	}
	p.IsAutoAttacking = false
	p.PendingCast = nil
	if p.State == 4 || (p.State == 6 && p.MoverHandle == 0 && p.ActiveRideItemID == 0) {
		p.State = 1
	}
}

// ApplyMonsterStick porta SAA_MONSTERSTICK (104): fija el objetivo del monstruo al caster (taunt stick).
func ApplyMonsterStick(mob *ZoneMonster, casterHandle uint16) bool {
	if mob == nil || casterHandle == 0 {
		return false
	}
	mob.mu.Lock()
	defer mob.mu.Unlock()
	if mob.IsDead || mob.CurHP <= 0 {
		return false
	}
	mob.TargetHandle = casterHandle
	if mob.Aggro == nil {
		mob.Aggro = make(map[uint16]int)
	}
	// Elevar amenaza al mínimo estricto por encima del líder actual para garantizar fijación
	maxAggro := 0
	for _, v := range mob.Aggro {
		if v > maxAggro {
			maxAggro = v
		}
	}
	mob.Aggro[casterHandle] = maxAggro + 1
	return true
}

// ClampPlayerHPToEffectiveMax porta SubAbnormalStateMaxHP: al expirar un buff de MaxHP,
// ajusta CurHP si excede el nuevo EffectiveMaxHP y notifica vía PROTO_NC_BAT_HPCHANGE_CMD.
func ClampPlayerHPToEffectiveMax(p *ZonePlayer) bool {
	if p == nil || p.Char == nil || p.State == 3 {
		return false
	}
	maxHP := int(p.EffectiveMaxHP())
	if maxHP > 0 && p.Char.CurHP > maxHP {
		p.Char.CurHP = maxHP
		if p.Client != nil {
			hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
			hpCmd.WriteUint32(uint32(p.Char.CurHP))
			hpCmd.WriteUint16(p.NextHPChangeOrder())
			_ = p.Client.SendPacket(hpCmd)
		}
		return true
	}
	return false
}

// ProcessDispelActorTick porta SubAbnormalStateActorDispel + SAA_DISPELSPEEDRATE (51):
// disipa periódicamente 1 estado negativo en cada tick del actor Dispel.
func ProcessDispelActorTick(zMap *ZoneMap, p *ZonePlayer, st *ActiveAbState, now time.Time) bool {
	if p == nil || st == nil || !st.IsDispelActor {
		return false
	}
	interval := st.DotInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	if !st.LastDotTick.IsZero() && now.Sub(st.LastDotTick) < interval {
		return false
	}
	st.LastDotTick = now

	for id, other := range p.ActiveStates {
		if other == nil || id == st.ID {
			continue
		}
		if other.IsDebuff && !other.IsBuff {
			notifyRemovePlayerAbState(p, zMap, id)
			p.RecalculateAbStateStats()
			return true
		}
	}
	return false
}

// ProcessAbStateDetach porta SubAbnormalStateActorDetachProcess::sasa_DetachObject (re/XelZone.exe @ 0x0040C1D0),
// SubAbnormalStateActorBomb::sasa_DetachObject (0x0040C520) y SubAbnormalStateMaxHP al expirar un AbState.
// Ejecuta:
//   - Detonación de Bomb (0x0040C520)
//   - Encadenamiento SAA_SETABSTATEME (52), SAA_SETABSTATEFRIEND (53), SAA_SETABSTATE (54), SAA_SETACTIVESKILL (105)
//   - Ajuste de CurHP <= EffectiveMaxHP (SubAbnormalStateMaxHP)
func ProcessAbStateDetach(h *Handler, zMap *ZoneMap, holder GridEntity, st *ActiveAbState) {
	if holder == nil || st == nil {
		return
	}
	// 1. SubAbnormalStateActorBomb::sasa_DetachObject (0x0040C520)
	if st.IsBomb && zMap != nil {
		DetonateBombAbState(h, zMap, holder, st)
	}

	// 2. SubAbnormalStateActorDetachProcess::sasa_DetachObject (0x0040C1D0)
	if h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		cat := h.dataStore.SkillCatalog
		applySecondaryByID := func(target GridEntity, abID uint16) {
			if target == nil || abID == 0 {
				return
			}
			def := cat.LookupAbStateByAnyID(abID)
			if def == nil {
				return
			}
			sub := cat.LookupSubAbState(def.InxName, 1)
			dur := 5 * time.Second
			if sub != nil && sub.KeepTimeMs > 0 {
				dur = time.Duration(sub.KeepTimeMs) * time.Millisecond
			}
			isBuff := IsAbStateDefBuff(def)
			switch te := target.(type) {
			case *ZonePlayer:
				h.applyOneAbStateToPlayer(te, def.ID, def.InxName, 1, dur, isBuff, sub)
			case *ZoneMonster:
				secSt := &ActiveAbState{
					ID:        def.ID,
					Name:      def.InxName,
					Level:     1,
					Duration:  dur,
					ExpiresAt: time.Now().Add(dur),
					IsBuff:    isBuff,
					IsDebuff:  !isBuff,
				}
				if sub != nil {
					secSt.StateType = uint16(sub.Type)
					secSt.SubType = uint16(sub.SubType)
					secSt.Actions = sub.Actions
					applySubAbStateActions(secSt, sub.Actions, int(te.MaxHP))
				}
				te.AddAbState(secSt)
				if zMap != nil {
					setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
					setCmd.WriteUint16(te.Handle)
					setCmd.WriteUint32(uint32(def.ID))
					zMap.Broadcast(setCmd, 0)
				}
			}
		}

		// SAA_SETABSTATEME (0x34 = 52)
		if st.SetAbStateMe != 0 {
			applySecondaryByID(holder, st.SetAbStateMe)
		}
		// SAA_SETABSTATEFRIEND (0x35 = 53)
		if st.SetAbStateFriend != 0 && zMap != nil {
			radius := st.AreaRadius
			if radius <= 0 {
				radius = DefaultAreaDamageRadius
			}
			radiusSq := int64(radius) * int64(radius)
			hx, hy := holder.GetPosition()
			for _, ally := range zMap.GetPlayers() {
				if ally == nil || ally.State == 3 {
					continue
				}
				ax, ay := ally.GetPosition()
				dx := int64(ax - hx)
				dy := int64(ay - hy)
				if dx*dx+dy*dy <= radiusSq {
					applySecondaryByID(ally, st.SetAbStateFriend)
				}
			}
		}
		// SAA_SETABSTATE (0x36 = 54)
		abTargets := st.SetAbStateTargets
		if len(abTargets) == 0 && st.SetAbStateTarget != 0 {
			abTargets = []uint16{st.SetAbStateTarget}
		}
		if len(abTargets) > 0 && zMap != nil {
			for _, t := range collectAreaTargets(zMap, holder, st) {
				for _, tid := range abTargets {
					applySecondaryByID(t, tid)
				}
			}
		}
		// SAA_SETACTIVESKILL (0x69 = 105)
		if st.SetActiveSkill != 0 && !st.IsMagicFieldActor {
			if sk := cat.ByID[st.SetActiveSkill]; sk != nil {
				var caster *ZonePlayer
				if st.CasterHandle != 0 && zMap != nil {
					if cp, ok := zMap.GetEntity(st.CasterHandle).(*ZonePlayer); ok {
						caster = cp
					}
				}
				if caster == nil {
					if hp, ok := holder.(*ZonePlayer); ok {
						caster = hp
					}
				}
				if caster != nil {
					if zMap != nil && st.AreaRadius > 0 {
						for _, t := range collectAreaTargets(zMap, holder, st) {
							_, _ = h.resolveSkillBlastOnEntity(caster, t, sk, 0, 0)
						}
					} else {
						_, _ = h.resolveSkillBlastOnEntity(caster, holder, sk, 0, 0)
					}
				}
			}
		}
	}

	// 3. SubAbnormalStateMaxHP: recortar CurHP si excede EffectiveMaxHP tras perder buff de MaxHP
	if hp, ok := holder.(*ZonePlayer); ok && (st.IsMaxHPActor || st.MaxHPMod > 0 || st.MaxHPRate > 0) {
		ClampPlayerHPToEffectiveMax(hp)
	}
}

// getEntityHandle devuelve el handle de mapa de ZonePlayer o ZoneMonster.
func getEntityHandle(entity GridEntity) uint16 {
	switch e := entity.(type) {
	case *ZonePlayer:
		return e.MapObjectID
	case *ZoneMonster:
		return e.Handle
	default:
		return 0
	}
}

// getEntityActiveStates retorna el mapa de estados activos de ZonePlayer o ZoneMonster.
func getEntityActiveStates(entity GridEntity) map[uint16]*ActiveAbState {
	switch e := entity.(type) {
	case *ZonePlayer:
		return e.ActiveStates
	case *ZoneMonster:
		e.mu.RLock()
		states := e.ActiveStates
		e.mu.RUnlock()
		return states
	default:
		return nil
	}
}
