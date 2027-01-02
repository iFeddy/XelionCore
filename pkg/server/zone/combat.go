package zone

import (
	"math"
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// CalculateAngleDeg calcula la diferencia angular en grados (0..180) entre el encaramiento del defensor y la posición del atacante.
// En DamageByAngle.json / Zone.exe roe_Damage: 0 grados = frontal (1000), 90 grados = flanco (1100), 180 grados = espalda (1200).
func CalculateAngleDeg(attX, attY, defX, defY float64, defDirect int16) int {
	// En Fiesta, Direct va de 0 a 360 o 0 a 255. Normalizamos a radianes.
	defAngleRad := float64(defDirect) * math.Pi / 180.0
	dx := attX - defX
	dy := attY - defY
	if dx == 0 && dy == 0 {
		return 180
	}
	attackAngleRad := math.Atan2(dy, dx)
	diffRad := math.Abs(attackAngleRad - defAngleRad)
	for diffRad > math.Pi {
		diffRad = 2*math.Pi - diffRad
	}
	return int(diffRad * 180.0 / math.Pi)
}

// CalculatePhysicalDamage evalúa el daño físico usando la fórmula multiplicativa oficial de RulesOfEngagement
// (roe_Damage 0x00500510 + crítico 2.0x 0x005060BC + DamageByAngle.json).
func CalculatePhysicalDamage(attackerAtk, defenderDef, angleDeg int, isMonster bool, lvGap int, soulRate int, isCrit bool, combatStore interface{ GetAngleDamageRate(bool, int) int }) int {
	dmg := ROEDamageBase(float64(attackerAtk), float64(defenderDef), 1, 1000)

	if isCrit {
		dmg = ROEApplyCritMultiplier(dmg, 0)
	}

	angleMult := 1000
	if combatStore != nil {
		angleMult = combatStore.GetAngleDamageRate(isMonster, angleDeg)
	}

	if soulRate <= 0 {
		soulRate = 1000
	}

	total := ((dmg * float64(angleMult)) / 1000.0) * (float64(soulRate) / 1000.0)
	if total < 1.0 {
		return 1
	}
	return int(math.Round(total))
}

// CheckHit evalúa precisión (TH) frente a evasión (TB) usando la fórmula oficial de Zone.exe roe_HitRate:
// permille = int(TH * 850.0 / TB), comparado contra well512_GetRandom(1000).
func CheckHit(aimRate, evasionRate int) bool {
	return CheckHitPermille(ROECalcHitRatePermille(aimRate, evasionRate, 0))
}

// ROECalcHitRatePermille replica RulesOfEngagementNormalPY::roe_HitRate (0x005011F0, const 850.0 / 1000.0).
func ROECalcHitRatePermille(th, tb, freeStatHitRate int) int {
	if th <= 0 {
		th = 10
	}
	if tb <= 0 {
		tb = 1
	}
	permille := int((float64(th)*850.0)/float64(tb)) - freeStatHitRate
	if permille < 50 {
		permille = 50
	}
	return permille
}

// CheckHitPermille tira contra 1000 per-mille (Zone.exe well512_GetRandom(1000)).
func CheckHitPermille(permille int) bool {
	if permille >= 1000 {
		return true
	}
	if permille <= 0 {
		return false
	}
	return rand.Intn(1000) < permille
}

// ROECalcCritRatePermille replica RulesOfEngagementNormalPY::roe_CriticalRate (0x00501700, mínimo 1.0 per-mille).
func ROECalcCritRatePermille(criSum, targetCritResist, freeStatCritRate int) int {
	rate := criSum - targetCritResist + freeStatCritRate
	if rate < 1 {
		rate = 1
	}
	return rate
}

// CheckCritPermille evalúa un crítico en escala oficial per-mille (0..1000).
func CheckCritPermille(permille int) bool {
	if permille < 1 {
		permille = 1
	}
	if permille >= 1000 {
		return true
	}
	return rand.Intn(1000) < permille
}

// ROECalcShieldBlockPermille replica RulesOfEngagementNormalPY::roe_ShieldBlock (0x004FF860):
// ((DefSB + EquipSB) * sbRate) / 1000 en escala per-mille.
func ROECalcShieldBlockPermille(defSB, equipSB, sbRate int) int {
	if sbRate <= 0 {
		sbRate = 1000
	}
	block := ((defSB + equipSB) * sbRate) / 1000
	if block < 0 {
		return 0
	}
	return block
}

// CheckShieldBlock evalúa bloqueo con escudo cuando el defensor lleva escudo equipado (Zone.exe 0x004FF860).
func CheckShieldBlock(defSB, equipSB, sbRate int, shieldEquipped bool) bool {
	if !shieldEquipped {
		return false
	}
	permille := ROECalcShieldBlockPermille(defSB, equipSB, sbRate)
	if permille <= 0 {
		return false
	}
	if permille >= 1000 {
		return true
	}
	return rand.Intn(1000) < permille
}

// CheckCrit evalúa probabilidad de golpe crítico (porcentaje 0..100 escalado a per-mille oficial).
func CheckCrit(critRate, critResist int) bool {
	if critRate <= 0 {
		return false
	}
	permille := (critRate - critResist) * 10
	if permille < 50 {
		permille = 50
	}
	if permille > 800 {
		permille = 800
	}
	return rand.Intn(1000) < permille
}

// writeTargetInfo construye PROTO_NC_BAT_TARGETINFO_CMD (0x2402, 30B payload = 32B wire).
// Verificado en Zone.exe to_SendInform (0x0042B3F0): order=0 para objetivo directo, order=1 para objetivo del objetivo.
func buildTargetInfoPacket(order uint8, targetHandle uint16, entity GridEntity) *protocol.PacketWriter {
	info := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_TARGETINFO_CMD)
	info.WriteUint8(order)
	info.WriteUint16(targetHandle)

	var hpOrder uint16

	switch e := entity.(type) {
	case *ZonePlayer:
		var hp, sp uint32
		var lv uint8 = 1
		if e.Char != nil {
			hp = uint32(e.Char.CurHP)
			sp = uint32(e.Char.CurSP)
			lv = uint8(e.Char.Level)
		}
		hpOrder = e.HPChangeOrder
		info.WriteUint32(hp)
		info.WriteUint32(uint32(e.EffectiveMaxHP()))
		info.WriteUint32(sp)
		info.WriteUint32(uint32(e.EffectiveMaxSP()))
		info.WriteUint32(uint32(e.CurLP))            // targetlp
		info.WriteUint32(uint32(e.EffectiveMaxLP())) // targetmaxlp
		info.WriteUint8(lv)
	case *ZoneMonster:
		e.mu.RLock()
		hp := uint32(e.CurHP)
		maxHP := uint32(e.MaxHP)
		sp := uint32(e.CurSP)
		maxSP := uint32(e.MaxSP)
		lv := e.Level
		hpOrder = e.HPChangeOrder
		e.mu.RUnlock()
		info.WriteUint32(hp)
		info.WriteUint32(maxHP)
		info.WriteUint32(sp)
		info.WriteUint32(maxSP)
		info.WriteUint32(0) // targetlp
		info.WriteUint32(0) // targetmaxlp
		info.WriteUint8(lv)
	case *ZonePet:
		e.mu.RLock()
		hp := uint32(e.CurHP)
		maxHP := uint32(e.MaxHP)
		sp := uint32(e.CurSP)
		maxSP := uint32(e.MaxSP)
		lv := uint8(e.Level)
		hpOrder = e.HPChangeOrder
		e.mu.RUnlock()
		if maxHP == 0 {
			hp, maxHP = 100, 100
		}
		if maxSP == 0 {
			sp, maxSP = 50, 50
		}
		if lv == 0 {
			lv = 1
		}
		if hpOrder == 0 {
			hpOrder = 1
		}
		info.WriteUint32(hp)
		info.WriteUint32(maxHP)
		info.WriteUint32(sp)
		info.WriteUint32(maxSP)
		info.WriteUint32(0)
		info.WriteUint32(0)
		info.WriteUint8(lv)
	default:
		hpOrder = 1
		info.WriteUint32(100)
		info.WriteUint32(100)
		info.WriteUint32(50)
		info.WriteUint32(50)
		info.WriteUint32(0)
		info.WriteUint32(0)
		info.WriteUint8(1)
	}

	info.WriteUint16(hpOrder) // hpchangeorder
	return info
}

// sendTargetInfoWithSecondary envía TARGETINFO_CMD (order=0) y, si el objetivo tiene su propio objetivo activo,
// envía el TARGETINFO_CMD secundario (order=1) alineado con to_SendInform (0x0042B562).
func sendTargetInfoWithSecondary(client *network.Client, zMap *ZoneMap, targetHandle uint16) {
	if client == nil || zMap == nil || targetHandle == 0 {
		return
	}
	entity := zMap.GetEntity(targetHandle)
	if entity == nil {
		return
	}
	_ = client.SendPacket(buildTargetInfoPacket(0, targetHandle, entity))

	var secondaryHandle uint16
	switch e := entity.(type) {
	case *ZonePlayer:
		secondaryHandle = e.TargetHandle
	case *ZoneMonster:
		e.mu.RLock()
		secondaryHandle = e.TargetHandle
		e.mu.RUnlock()
	}
	if secondaryHandle != 0 {
		if secEntity := zMap.GetEntity(secondaryHandle); secEntity != nil {
			_ = client.SendPacket(buildTargetInfoPacket(1, secondaryHandle, secEntity))
		}
	}
}

// notifyTargetObservers actualiza el Target-of-Target (order=0 + order=1) en todos los jugadores del mapa
// que actualmente tienen seleccionado a subjectHandle (paridad Zone.exe TargetObject::to_SendInform).
func notifyTargetObservers(zMap *ZoneMap, subjectHandle uint16) {
	if zMap == nil || subjectHandle == 0 {
		return
	}
	var newSecondary uint16
	if subj := zMap.GetEntity(subjectHandle); subj != nil {
		switch e := subj.(type) {
		case *ZonePlayer:
			newSecondary = e.TargetHandle
		case *ZoneMonster:
			e.mu.RLock()
			newSecondary = e.TargetHandle
			e.mu.RUnlock()
		}
	}
	for _, obs := range zMap.GetPlayers() {
		if obs != nil && obs.Client != nil && obs.TargetHandle == subjectHandle {
			obs.SecondaryTargetHandle = newSecondary
			sendTargetInfoWithSecondary(obs.Client, zMap, subjectHandle)
		}
	}
}

// handleTargettingReq implementa PROTO_NC_BAT_TARGETTING_REQ (0x2401).
// Verificado en Zone.exe sp_NC_BAT_TARGETTING_REQ (0x0042FFE0).
func (h *Handler) handleTargettingReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	// sp_NC_BAT_TARGETTING_REQ: jugador muerto o con estado bloqueante (0x188=392) no puede targetear
	if player.State == 3 || (player.Char != nil && player.Char.CurHP <= 0) || player.GetAbState(392) != nil {
		return
	}

	targetHandle, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	entity := player.CurrentMap.GetEntity(targetHandle)
	if entity == nil {
		return
	}

	if IsEntityCannotTarget(entity) {
		return
	}
	if tp, isPlayer := entity.(*ZonePlayer); isPlayer && !CanSeeHiddenPlayer(player, tp) {
		return
	}

	player.TargetHandle = targetHandle
	switch e := entity.(type) {
	case *ZonePlayer:
		player.SecondaryTargetHandle = e.TargetHandle
	case *ZoneMonster:
		e.mu.RLock()
		player.SecondaryTargetHandle = e.TargetHandle
		e.mu.RUnlock()
		h.recordMonsterpediaSeenOnTarget(player, e)
	default:
		player.SecondaryTargetHandle = 0
	}
	sendTargetInfoWithSecondary(client, player.CurrentMap, targetHandle)
	notifyTargetObservers(player.CurrentMap, player.MapObjectID)
}

// handleUntargetReq implementa PROTO_NC_BAT_UNTARGET_REQ (0x2408).
// Verificado en Zone.exe sp_NC_BAT_UNTARGET_REQ (0x0042B6A0).
func (h *Handler) handleUntargetReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	player.TargetHandle = 0
	player.SecondaryTargetHandle = 0
	player.IsAutoAttacking = false
	player.PendingCeaseFireAt = time.Time{}
	if player.CurrentMap != nil {
		emitCeaseFire(player.CurrentMap, player.MapObjectID)
		notifyTargetObservers(player.CurrentMap, player.MapObjectID)
	}
}

// handleBashStartCmd implementa PROTO_NC_BAT_BASHSTART_CMD (0x242B).
func (h *Handler) handleBashStartCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.State == 3 || (player.Char != nil && player.Char.CurHP <= 0) || player.TargetHandle == 0 || !player.CanAttack() {
		return
	}
	player.IsAutoAttacking = true
	player.PendingCeaseFireAt = time.Time{}
}

// handleBashStopCmd implementa PROTO_NC_BAT_BASHSTOP_CMD (0x2432).
func (h *Handler) handleBashStopCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	player.IsAutoAttacking = false
	player.PendingCeaseFireAt = time.Time{}
	if player.CurrentMap != nil {
		emitCeaseFire(player.CurrentMap, player.MapObjectID)
	}
}

// handleAssistReq implementa PROTO_NC_BAT_ASSIST_REQ (0x243E).
// Verificado en Zone.exe sp_NC_BAT_ASSIST_REQ (0x0042B7A0): responde PROTO_NC_BAT_ASSIST_ACK (0x243F, 2B target).
func (h *Handler) handleAssistReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}

	tankerHandle, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	entity := player.CurrentMap.GetEntity(tankerHandle)
	if entity == nil {
		return
	}

	var assistedTarget uint16 = 0xFFFF
	switch t := entity.(type) {
	case *ZonePlayer:
		if t.TargetHandle != 0 {
			assistedTarget = t.TargetHandle
			player.TargetHandle = assistedTarget
		}
	case *ZoneMonster:
		t.mu.RLock()
		if t.TargetHandle != 0 {
			assistedTarget = t.TargetHandle
			player.TargetHandle = assistedTarget
		}
		t.mu.RUnlock()
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ASSIST_ACK)
	ack.WriteUint16(assistedTarget)
	_ = client.SendPacket(ack)
}

// skillDamageTarget encapsula un objetivo impactado para PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD (0x2452).
type skillDamageTarget struct {
	Handle    uint16
	Damage    uint32
	RestHP    uint32
	IsCrit    bool
	IsMissed  bool
	IsHeal    bool
	IsAbState bool
	IsResist  bool
	IsDead    bool
}

// emitSkillBashHitDamage construye y difunde PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD (0x2452, 5 + 14*N bytes).
func emitSkillBashHitDamage(zMap *ZoneMap, index, caster uint16, targets []skillDamageTarget) {
	if zMap == nil || len(targets) == 0 {
		return
	}
	// En Zone.exe PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD envía targetnum (uint8) + SkillDamage[targetnum].
	if len(targets) > 255 {
		targets = targets[:255]
	}
	pkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD)
	pkt.WriteUint16(index)
	pkt.WriteUint16(caster)
	pkt.WriteUint8(uint8(len(targets)))
	for _, t := range targets {
		pkt.WriteUint16(t.Handle)
		var flag uint16 = 0x0001 // isdamage
		if t.IsCrit {
			flag |= 0x0002 // iscritical
		}
		if t.IsMissed {
			flag &^= 0x0001
			flag |= 0x0004 // ismissed
		}
		if t.IsHeal {
			flag &^= 0x0001
			flag |= 0x0010 // isheal (Zone.exe SkillResultBuffer +0x26)
		}
		if t.IsAbState {
			flag |= 0x0020 // isabstate
		}
		if t.IsResist {
			flag |= 0x0040 // isresist
		}
		if t.IsDead {
			flag |= 0x0100 // isDead
		}
		var hpOrder uint16
		if m := zMap.GetMonster(t.Handle); m != nil {
			hpOrder = m.NextHPChangeOrder()
		} else if p := zMap.GetPlayer(t.Handle); p != nil {
			hpOrder = p.NextHPChangeOrder()
		}
		pkt.WriteUint16(flag)
		pkt.WriteUint32(t.Damage)
		pkt.WriteUint32(t.RestHP)
		pkt.WriteUint16(hpOrder) // hpchangeorder
	}
	zMap.broadcastSkillAOI(pkt, caster, 0)
}

// broadcastSkillAOI difunde un paquete de skill por AOI alrededor de la entidad origen (Zone.exe so_AllOfRange).
// Si el mapa no tiene SpatialGrid inicializado, hace fallback a Broadcast de mapa.
func (m *ZoneMap) broadcastSkillAOI(pw *protocol.PacketWriter, originHandle, excludeHandle uint16) {
	if m == nil || pw == nil {
		return
	}
	if m.grid != nil {
		if ent := m.GetEntity(originHandle); ent != nil {
			ox, oy := ent.GetPosition()
			m.grid.BroadcastAOI(pw, ox, oy, excludeHandle)
			return
		}
	}
	m.Broadcast(pw, excludeHandle)
}

// calcOfficialSkillMaxRange implementa la fórmula exacta de rango de Zone.exe
// (sp_NC_BAT_SKILLBASH_OBJ_CAST_REQ 0x0058016E..0x005801A8 / FLD 0x0057F8EE..0x0057F92B):
//
//	baseRange = objSize + skillRange
//	maxRange  = min((baseRange * 10) >> 3, baseRange + 60)
func calcOfficialSkillMaxRange(objSize, skillRange int) int {
	base := objSize + skillRange
	if base < 0 {
		base = 0
	}
	scaled := (base * 10) >> 3
	if scaled-base > 0x3C {
		return base + 0x3C
	}
	return scaled
}

// calcOfficialSkillCosts implementa las fórmulas de csl_SPCheck (Zone.exe 0x0055B920):
//   - HPCost = baseHP + (MaxHP * hpRate) / 1000
//   - LPCost = baseLP
//   - SPCost = max(0, baseSP + (MaxSP * spRate) / 1000 - empowerSPReduction)
func calcOfficialSkillCosts(skill *SkillDef, maxHP, maxSP int, empowerSPLevel uint8) (hpCost, spCost, lpCost int) {
	if skill == nil {
		return 0, 10, 0
	}
	hpCost = skill.HP + (maxHP*skill.HPRate)/1000
	lpCost = skill.LP
	spCost = skill.SP + (maxSP*skill.SPRate)/1000 - skill.EmpowerSPReduction(empowerSPLevel)
	if spCost < 0 {
		spCost = 0
	}
	return hpCost, spCost, lpCost
}

// EffectiveMaxLP retorna el LP máximo efectivo del jugador (BaseLP + PassiveStats.MaxLP + SAA_LPAMOUNT + ChargedBuff LPIncrease).
func (p *ZonePlayer) EffectiveMaxLP() int {
	if p == nil {
		return 0
	}
	base := p.BaseLP
	if p.MaxLP > base {
		base = p.MaxLP
	}
	total := base + p.PassiveStats.MaxLP + p.AbLPAmount
	if p.ChargedBonuses.MaxLPRatePermille != 0 && total > 0 {
		total = (total * (1000 + p.ChargedBonuses.MaxLPRatePermille)) / 1000
	}
	if total < 0 {
		total = 0
	}
	return total
}

// SetLP actualiza CurLP del jugador (acotado entre 0 y EffectiveMaxLP si MaxLP > 0)
// y emite PROTO_NC_BAT_LPCHANGE_CMD (0x245F, 4B: uint32 nLP).
func (p *ZonePlayer) SetLP(newLP int) {
	if p == nil {
		return
	}
	if newLP < 0 {
		newLP = 0
	}
	if maxLP := p.EffectiveMaxLP(); maxLP > 0 && newLP > maxLP {
		newLP = maxLP
	}
	p.CurLP = newLP
	if p.Client != nil {
		lpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_LPCHANGE_CMD)
		lpCmd.WriteUint32(uint32(p.CurLP))
		_ = p.Client.SendPacket(lpCmd)
	}
}

// effectiveMaxSoul retorna el tope de Souls del jugador (default 7 según DamageBySoul.json).
func (p *ZonePlayer) effectiveMaxSoul() uint8 {
	if p == nil || p.MaxSoul == 0 {
		return 7
	}
	return p.MaxSoul
}

// GrantSouls incrementa CurSoul (capeado a MaxSoul) y emite PROTO_NC_BAT_SOULCOLLECT_CMD (0x2453, 3B).
func (p *ZonePlayer) GrantSouls(targetHandle uint16, add uint8) uint8 {
	if p == nil || add == 0 {
		return 0
	}
	maxS := p.effectiveMaxSoul()
	next := int(p.CurSoul) + int(add)
	if next > int(maxS) {
		next = int(maxS)
	}
	p.CurSoul = uint8(next)
	if targetHandle != 0 {
		p.SoulTargetHandle = targetHandle
	}
	if p.Client != nil {
		sc := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOULCOLLECT_CMD)
		sc.WriteUint16(targetHandle)
		sc.WriteUint8(p.CurSoul)
		_ = p.Client.SendPacket(sc)
	}
	return p.CurSoul
}

// ConsumeSouls consume las Souls acumuladas cuando skill.DemandSoul > 0, retorna la cantidad
// consumida (para indexar DamageBySoul.json) y emite PROTO_NC_BAT_SOULCOLLECT_CMD (0x2453, 3B).
func (p *ZonePlayer) ConsumeSouls(targetHandle uint16, demand uint8) uint8 {
	if p == nil || demand == 0 || p.CurSoul < demand {
		return 0
	}
	consumed := p.CurSoul
	p.CurSoul = 0
	if p.Client != nil {
		sc := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOULCOLLECT_CMD)
		sc.WriteUint16(targetHandle)
		sc.WriteUint8(0)
		_ = p.Client.SendPacket(sc)
	}
	return consumed
}

// calcOfficialSkillCostsForPlayer aplica SAA_USESPRATE (72), SAA_USESPDOWN (100) y SEIT_USESP_RATE_DECREASE sobre calcOfficialSkillCosts.
func calcOfficialSkillCostsForPlayer(player *ZonePlayer, skill *SkillDef, empSP uint8) (hpCost, spCost, lpCost int) {
	maxHP, maxSP := 0, 0
	var ds *DataStore
	if player != nil {
		maxHP = player.MaxHP
		maxSP = player.MaxSP
		if player.CurrentMap != nil && player.CurrentMap.handler != nil {
			ds = player.CurrentMap.handler.dataStore
		}
	}
	hpCost, spCost, lpCost = calcOfficialSkillCosts(skill, maxHP, maxSP, empSP)
	if player != nil && spCost > 0 {
		spCost = ApplyUseSPDown(player, spCost)
		if ds != nil && skill != nil {
			if dec := GetSkillGroupBonus(player, skill, SEIT_USESP_RATE_DECREASE, ds); dec > 0 {
				spCost -= (spCost * dec) / 1000
				if spCost < 0 {
					spCost = 0
				}
			}
		}
	}
	return hpCost, spCost, lpCost
}

// calcEffectiveCastTimeMs calcula el tiempo de casteo final en ms aplicando PassiveStats.CastingTime,
// AbCastTimeMod (SAA_CASTINGTIMEPLUS), AbCastDelayMs (0x004072B0) y DelCastTime (0x004024D0).
func (h *Handler) calcEffectiveCastTimeMs(player *ZonePlayer, skill *SkillDef) int {
	if skill == nil || skill.CastTimeMs <= 0 {
		return 0
	}
	castMs := skill.CastTimeMs
	if player != nil && ConsumeDelCastTime(player.CurrentMap, player, &castMs) {
		return 0
	}
	if h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil && player != nil {
		if pb := h.dataStore.SkillCatalog.ComputePassiveBonuses(player); pb.CastingTimeRate > 0 && pb.CastingTimeRate != 1000 {
			castMs = (castMs * pb.CastingTimeRate) / 1000
		}
	}
	if player != nil {
		castMs += GetCastDelayMs(player)
	}
	if castMs < 0 {
		castMs = 0
	}
	return castMs
}

// checkWeaponDemandType valida WeaponDemandType (ActiveSkill.shn DemandType 0..14) contra el arma/escudo
// equipado en ItemInfo.shn. Error oficial en re/XelZone.exe @ 0x0058005A..0x00580081: 0x0FC8.
func (h *Handler) checkWeaponDemandType(player *ZonePlayer, demandType uint32) bool {
	switch demandType {
	case DT_NONE, DT_ALL:
		return true
	}
	if player == nil || player.Char == nil {
		return false
	}
	// Resolver arma principal (Slot_Weapon = 12) y secundaria/escudo (Slot_Weapon2 = 10)
	var mainID, offID uint16
	if player.Char.Equips != nil {
		mainID = player.Char.GetEquip(Slot_Weapon)
		offID = player.Char.GetEquip(Slot_Weapon2)
	}
	hasMain := mainID != 0 && mainID != 0xFFFF
	hasOff := offID != 0 && offID != 0xFFFF

	if demandType == DT_SHIELD {
		if !hasOff {
			return false
		}
		if h != nil && h.dataStore != nil && h.dataStore.ItemStore != nil {
			if info, ok := h.dataStore.ItemStore.GetItemInfo(offID); ok && info != nil {
				// Shield: Equip == Slot_Weapon2 (10) o Class == 2 (Shield) / WeaponType == 6
				return info.Equip == Slot_Weapon2 || info.WeaponType == 6 || info.Class == 2
			}
		}
		return true
	}

	if !hasMain && !hasOff {
		return false
	}
	if demandType == DT_WEAPON {
		return hasMain || hasOff
	}

	// Para demandas específicas de tipo de arma, consultar ItemInfo.shn del arma equipada
	weaponID := mainID
	if !hasMain {
		weaponID = offID
	}
	if h == nil || h.dataStore == nil || h.dataStore.ItemStore == nil {
		return true
	}
	info, ok := h.dataStore.ItemStore.GetItemInfo(weaponID)
	if !ok || info == nil {
		return false
	}
	switch demandType {
	case DT_ONEHAND:
		return !info.TwoHand
	case DT_TWOHAND:
		return info.TwoHand
	case DT_HAMMER:
		return info.WeaponType == 13
	case DT_MACE:
		return info.WeaponType == 5
	case DT_BOW:
		return info.WeaponType == 2
	case DT_CBOW:
		return info.WeaponType == 10
	case DT_STAFF:
		return info.WeaponType == 3
	case DT_WAND:
		return info.WeaponType == 11
	case DT_CLAW:
		return info.WeaponType == 18
	case DT_DSWORD:
		return info.WeaponType == 17
	case DT_BLADE:
		return info.WeaponType == 1 || info.WeaponType == 21
	default:
		return true
	}
}

// findBox9ItemByID busca en inventario Box 9 (StorageType == 9) un ítem con ItemID y cantidad mínima qty.
func findBox9ItemByID(player *ZonePlayer, itemID uint16, minQty int) *database.Item {
	if player == nil || player.Char == nil || itemID == 0 || itemID == 0xFFFF {
		return nil
	}
	if minQty < 1 {
		minQty = 1
	}
	for _, it := range player.Char.Items {
		if it == nil || it.StorageType != 9 || it.ItemID != itemID {
			continue
		}
		qty := int(it.Flags)
		if qty <= 0 {
			qty = 1
		}
		if qty >= minQty {
			return it
		}
	}
	return nil
}

// checkSkillUseItems valida UseItem/ItemNumber y DemandItem1/DemandItem2 en Box 9 (error oficial 0x0FC8).
func (h *Handler) checkSkillUseItems(player *ZonePlayer, skill *SkillDef) bool {
	if skill == nil {
		return true
	}
	if skill.UseItem > 0 && skill.UseItem != 0xFFFF {
		need := skill.ItemNumber
		if need < 1 {
			need = 1
		}
		if findBox9ItemByID(player, skill.UseItem, need) == nil {
			return false
		}
	}
	if skill.DemandItem1 > 0 && skill.DemandItem1 != 0xFFFF {
		if findBox9ItemByID(player, skill.DemandItem1, 1) == nil {
			return false
		}
	}
	if skill.DemandItem2 > 0 && skill.DemandItem2 != 0xFFFF {
		if findBox9ItemByID(player, skill.DemandItem2, 1) == nil {
			return false
		}
	}
	return true
}

// consumeSkillUseItems consume UseItem * max(1, ItemNumber) desde Box 9 al completar el casteo.
func (h *Handler) consumeSkillUseItems(player *ZonePlayer, skill *SkillDef) {
	if player == nil || skill == nil || skill.UseItem == 0 || skill.UseItem == 0xFFFF {
		return
	}
	need := skill.ItemNumber
	if need < 1 {
		need = 1
	}
	it := findBox9ItemByID(player, skill.UseItem, need)
	if it == nil {
		return
	}
	if h != nil && h.charRepo != nil {
		h.consumeItemUnits(player, it, uint32(need))
		return
	}
	// Fallback en memoria (tests unitarios sin charRepo)
	curLot := int(it.Flags)
	if curLot <= 0 {
		curLot = 1
	}
	if curLot <= need {
		filtered := player.Char.Items[:0]
		for _, x := range player.Char.Items {
			if x != it {
				filtered = append(filtered, x)
			}
		}
		player.Char.Items = filtered
	} else {
		it.Flags = int32(curLot - need)
	}
}

// checkUsableDegree valida un cono frontal UsableDegree (0 < UsableDegree < 360) usando la convención
// oficial de Fiesta.bin / map.go (encodeCoordDir: Atan2(dx, dy), 0°=+Y Norte, 90°=+X Este, sentido horario,
// almacenado en unidades de 2° de 0..179).
func checkUsableDegree(player *ZonePlayer, tx, ty int, skill *SkillDef) bool {
	if player == nil || skill == nil || skill.UsableDegree == 0 || skill.UsableDegree >= 360 {
		return true
	}
	px, py := player.GetPosition()
	dx := float64(tx - px)
	dy := float64(ty - py)
	if dx == 0 && dy == 0 {
		return true
	}
	targetRad := math.Atan2(dx, dy)
	// En Fiesta player.Rotation va en unidades de 2 grados (0..179) con 0°=+Y (Norte), sentido horario.
	casterRad := float64(player.Rotation) * 2.0 * math.Pi / 180.0
	diff := math.Abs(targetRad - casterRad)
	for diff > math.Pi {
		diff = math.Abs(2*math.Pi - diff)
	}
	halfCone := (float64(skill.UsableDegree) / 2.0) * math.Pi / 180.0
	return diff <= halfCone+1e-6
}

// facePlayerToward actualiza player.Rotation hacia (tx, ty) usando la convención oficial de Fiesta.bin
// (encodeCoordDir: Atan2(dx, dy), 0°=+Y Norte, 90°=+X Este) al iniciar un casteo dirigido.
func facePlayerToward(player *ZonePlayer, tx, ty int) {
	if player == nil {
		return
	}
	px, py := player.GetPosition()
	dx, dy := tx-px, ty-py
	if dx == 0 && dy == 0 {
		return
	}
	deg := math.Atan2(float64(dx), float64(dy)) * 180.0 / math.Pi
	rot := encodeCoordDir(int16(math.Round(deg)))
	player.Rotation = rot
	if player.Char != nil {
		player.Char.TCharacterState.Rotation = rot
	}
}

// checkSkillAbstateCastAllowed porta ShinePlayer::sp_AbstateCheck (Zone.exe @ 0x00408BE0, invocado en
// sp_NC_BAT_SKILLBASH_OBJ_CAST_REQ @ 0x0057FEC0 -> 0x0FD4).
// Solo rechaza con 0x0FD4 ("ya hay un efecto de nivel superior activo") cuando una skill puramente de AbState
// (sin daño directo ni curación ni resurrección) tendría todos sus AbStates descartados (SAP_VANISH) por
// efectos de nivel superior ya activos en el objetivo.
func (h *Handler) checkSkillAbstateCastAllowed(skillDef *SkillDef, targetEntity interface{}) bool {
	if h == nil || skillDef == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return true
	}
	// Skills ofensivas con daño directo, curaciones o resurrecciones nunca se bloquean por prioridad de AbState secundario.
	if !skillDef.IsPureBuff() || skillDef.IsHealSkill() || skillDef.IsReviveSkill() {
		return true
	}
	tp, ok := targetEntity.(*ZonePlayer)
	if !ok || tp == nil || len(tp.ActiveStates) == 0 {
		return true
	}
	cat := h.dataStore.SkillCatalog
	checked := 0
	for _, entry := range skillDef.AbStates {
		if entry.Name == "" || entry.Name == "-" {
			continue
		}
		abDef := cat.LookupAbState(entry.Name)
		if abDef == nil {
			continue
		}
		checked++
		sub := cat.LookupSubAbState(abDef.InxName, entry.Strength)
		dec := CheckAndResolveAbStateSet(tp.ActiveStates, cat, abDef, sub, entry.Strength)
		if dec.Result != SAP_VANISH {
			return true
		}
	}
	return checked == 0
}

// mapIsInside indica si el mapa es un interior (para validar SkillDef.CannotInside -> 0x0FD8 en 0x0057FE47).
func (h *Handler) mapIsInside(zMap *ZoneMap) bool {
	if zMap == nil {
		return false
	}
	if zMap.IsInside {
		return true
	}
	if h != nil && h.dataStore != nil {
		if tbl := h.dataStore.GetSHN("MapInfo"); tbl != nil {
			for i := range tbl.Rows {
				row := &tbl.Rows[i]
				if strings.EqualFold(strings.TrimSpace(row.GetString("MapName")), zMap.MapID) {
					return row.GetInt("IsInside") != 0 || row.GetInt("InSide") != 0
				}
			}
		}
	}
	return false
}

// checkMoverUseSkill valida MoverUseSkill.shn si existen restricciones configuradas para la montura activa.
func (h *Handler) checkMoverUseSkill(player *ZonePlayer, skill *SkillDef) bool {
	if h == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil || skill == nil || player == nil {
		return true
	}
	if len(h.dataStore.SkillCatalog.MoverUseSkills) == 0 || player.ActiveRideItemID == 0 {
		return true
	}
	var moverInx string
	if h.dataStore.ItemStore != nil {
		if info, ok := h.dataStore.ItemStore.GetItemInfo(player.ActiveRideItemID); ok && info != nil {
			moverInx = strings.ToLower(info.InxName)
		}
	}
	if moverInx == "" {
		return true
	}
	allowed, hasEntries := h.dataStore.SkillCatalog.MoverUseSkills[moverInx]
	if !hasEntries || len(allowed) == 0 {
		return true
	}
	for _, skInx := range allowed {
		if strings.EqualFold(skInx, skill.InxName) {
			return true
		}
	}
	return false
}

// calcOfficialSkillCooldown implementa csl_CoolTimeCheck / smo_ply_SkillCoolTime (Zone.exe 0x0046A420 / 0x0055B6A0).
func calcOfficialSkillCooldown(skill *SkillDef, empowerCoolLevel uint8) time.Duration {
	if skill == nil {
		return 50 * time.Millisecond
	}
	dlyMs := skill.DlyTimeMs - skill.EmpowerCoolTimeReduction(empowerCoolLevel)
	if dlyMs < 0 {
		dlyMs = 0
	}
	return time.Duration(dlyMs) * time.Millisecond
}

// mapCanUseSkill verifica FieldInfo.CanSkill (Zone.exe [field+0x9F] != 0, 0x0057FB0E / 0x0057F515).
func (h *Handler) mapCanUseSkill(zMap *ZoneMap) bool {
	if zMap == nil {
		return false
	}
	if h.dataStore != nil && h.dataStore.FieldStore != nil {
		if f, ok := h.dataStore.FieldStore.GetField(zMap.MapID); ok && f != nil {
			return f.Permissions.CanSkill
		}
	}
	return true
}

// isPlayerStateValidForSkill valida el estado del jugador (Zone.exe (1<<state)&0x0004: solo Normal/InGame).
// En XelionCore State==1 (Normal) y State==2 (Player) representan el estado InGame normal.
func isPlayerStateValidForSkill(state byte) bool {
	return state == 1 || state == 2
}

// emitCeaseFire difunde PROTO_NC_BAT_CEASE_FIRE_CMD (0x243D, 2B: attackerHandle) al mapa.
// Verificado en Zone.exe CeaseFireSender::cfs_Process @ 0x0056684E:
//   - [esi + 4] es el handle del atacante que cesa el ataque para volver a animación idle en todos los clientes.
func emitCeaseFire(zMap *ZoneMap, attackerHandle uint16) {
	if zMap == nil || attackerHandle == 0 {
		return
	}
	ceaseCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_CEASE_FIRE_CMD)
	ceaseCmd.WriteUint16(attackerHandle)
	zMap.Broadcast(ceaseCmd, 0)
}

// emitReallyKill difunde PROTO_NC_BAT_REALLYKILL_CMD (0x244A, 4B payload = 6B wire).
// Verificado en Zone.exe so_mob_SendReallyKill (0x00553760).
// Si ambos son jugadores distintos (y no es un duelo amistoso), contabiliza la baja PK,
// persiste nPKCount vía p_Char_SavePKCount y difunde PROTO_NC_BAT_PKINPKFIELD_CLIENT_CMD (0x244B, 8B).
func emitReallyKill(zMap *ZoneMap, deadHandle, attackerHandle uint16) {
	if zMap == nil || deadHandle == 0 {
		return
	}
	killCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_REALLYKILL_CMD)
	killCmd.WriteUint16(deadHandle)
	killCmd.WriteUint16(attackerHandle)
	zMap.Broadcast(killCmd, 0)

	// Detener auto-ataque de todos los jugadores cuyo target acaba de morir y diferir
	// PROTO_NC_BAT_CEASE_FIRE_CMD (0x243D) hasta que termine su animación de swing actual
	// (Zone.exe so_mob_SendReallyKill NO emite 0x243D en 0ms; CeaseFireSender lo emite al finalizar el swing).
	now := time.Now()
	var ds *DataStore
	if zMap.handler != nil {
		ds = zMap.handler.dataStore
	}
	scheduleCeaseFire := func(p *ZonePlayer) {
		if p == nil {
			return
		}
		atkInterval := time.Duration(PlayerAutoAttackSpeedMs(p, ds)) * time.Millisecond
		swingEnd := p.LastAttackTime.Add(atkInterval)
		if !p.LastAttackTime.IsZero() && swingEnd.After(now) {
			p.PendingCeaseFireAt = swingEnd
		} else {
			p.PendingCeaseFireAt = time.Time{}
			emitCeaseFire(zMap, p.MapObjectID)
		}
	}

	zMap.mu.RLock()
	var stoppedAttackers []*ZonePlayer
	for _, p := range zMap.players {
		if p != nil && ((p.IsAutoAttacking && p.TargetHandle == deadHandle) || (p.MapObjectID == attackerHandle && attackerHandle != deadHandle)) {
			if p.TargetHandle == deadHandle {
				p.IsAutoAttacking = false
				p.TargetHandle = 0
			}
			stoppedAttackers = append(stoppedAttackers, p)
		}
	}
	zMap.mu.RUnlock()
	for _, p := range stoppedAttackers {
		scheduleCeaseFire(p)
	}

	if attackerHandle == 0 || attackerHandle == deadHandle {
		return
	}
	victim := zMap.GetPlayer(deadHandle)
	attacker := zMap.GetPlayer(attackerHandle)
	if victim == nil || attacker == nil || attacker.Char == nil || victim.Char == nil {
		return
	}
	if attacker.TargetHandle == deadHandle {
		attacker.IsAutoAttacking = false
		attacker.TargetHandle = 0
		notifyTargetObservers(zMap, attacker.MapObjectID)
	}
	// No contabilizar bajas PK en duelos amistosos
	if attacker.DuelOpponentHandle == victim.MapObjectID && victim.DuelOpponentHandle == attacker.MapObjectID {
		return
	}
	attacker.PKCount++
	attacker.Char.TCharacterState.PKCount = attacker.PKCount
	if zMap.handler != nil && zMap.handler.charRepo != nil {
		_ = zMap.handler.charRepo.SaveCharPKCount(attacker.Char.ID, attacker.PKCount)
	}
	pkCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_PKINPKFIELD_CLIENT_CMD)
	pkCmd.WriteUint16(attacker.MapObjectID)
	pkCmd.WriteUint16(victim.MapObjectID)
	pkCmd.WriteUint32(uint32(attacker.PKCount))
	zMap.Broadcast(pkCmd, 0)
}

// emitSwingDamage emite PROTO_NC_BAT_SWING_DAMAGE_CMD (0x2448, 16B payload) al atacante y defensor,
// y PROTO_NC_BAT_SOMEONESWING_DAMAGE_CMD (0x2449, 13B payload) al resto de jugadores en el mapa.
// Verificado 1:1 en Zone.exe smo_SwingDamage (0x004334FD..0x00433810).
func emitSwingDamage(zMap *ZoneMap, attacker, defender GridEntity, attackerHandle, defenderHandle uint16, dmg uint16, restHP uint32, isCrit, isMissed, isDead bool, atkSeq uint8) {
	if zMap == nil {
		return
	}

	var dmgFlag uint16
	if isCrit {
		dmgFlag |= 0x0001 // iscritical
	}
	if isMissed {
		dmgFlag |= 0x0004 // ismissed
	}
	if isDead {
		dmgFlag |= 0x0020 // isDead
	}

	var hpOrder uint16
	switch def := defender.(type) {
	case *ZonePlayer:
		if def != nil {
			hpOrder = def.NextHPChangeOrder()
		}
	case *ZoneMonster:
		if def != nil {
			def.mu.RLock()
			hpOrder = def.HPChangeOrder
			def.mu.RUnlock()
			if hpOrder == 0 {
				hpOrder = 1
			}
		}
	case *ZonePet:
		if def != nil {
			def.mu.RLock()
			hpOrder = def.HPChangeOrder
			def.mu.RUnlock()
			if hpOrder == 0 {
				hpOrder = 1
			}
		}
	}

	swingDmg := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SWING_DAMAGE_CMD)
	swingDmg.WriteUint16(attackerHandle)
	swingDmg.WriteUint16(defenderHandle)
	swingDmg.WriteUint16(dmgFlag)
	swingDmg.WriteUint16(dmg)
	swingDmg.WriteUint32(restHP)
	swingDmg.WriteUint16(hpOrder) // hpchangeorder
	swingDmg.WriteUint8(1)        // damageindex
	swingDmg.WriteUint8(atkSeq)   // attacksequence

	var petOwnerHandle uint16
	if atkP, ok := attacker.(*ZonePlayer); ok && atkP != nil && atkP.Client != nil {
		_ = atkP.Client.SendPacket(swingDmg)
	}
	if defP, ok := defender.(*ZonePlayer); ok && defP != nil && defP.Client != nil && defP.MapObjectID != attackerHandle {
		_ = defP.Client.SendPacket(swingDmg)
	}
	if atkPet, ok := attacker.(*ZonePet); ok && atkPet != nil {
		if owner := zMap.GetPlayer(atkPet.MasterHandle); owner != nil && owner.Client != nil {
			_ = owner.Client.SendPacket(swingDmg)
			petOwnerHandle = owner.MapObjectID
		}
	}
	if defPet, ok := defender.(*ZonePet); ok && defPet != nil {
		if owner := zMap.GetPlayer(defPet.MasterHandle); owner != nil && owner.Client != nil && owner.MapObjectID != petOwnerHandle {
			_ = owner.Client.SendPacket(swingDmg)
			petOwnerHandle = owner.MapObjectID
		}
	}

	var someoneFlag uint8
	if isMissed {
		someoneFlag |= 0x01 // bit 0: isMissed
	}
	someoneDmg := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOMEONESWING_DAMAGE_CMD)
	someoneDmg.WriteUint16(attackerHandle)
	someoneDmg.WriteUint16(defenderHandle)
	someoneDmg.WriteUint8(someoneFlag)
	someoneDmg.WriteUint32(restHP)
	someoneDmg.WriteUint16(hpOrder) // hpchangeorder
	someoneDmg.WriteUint8(1)        // damageindex
	someoneDmg.WriteUint8(atkSeq)   // attacksequence

	zMap.mu.RLock()
	for id, p := range zMap.players {
		if p == nil || p.Client == nil || p.HideExceptMe {
			continue
		}
		if id == attackerHandle || id == defenderHandle || (petOwnerHandle != 0 && id == petOwnerHandle) {
			continue
		}
		_ = p.Client.SendPacket(someoneDmg)
	}
	zMap.mu.RUnlock()

	if isDead {
		emitReallyKill(zMap, defenderHandle, attackerHandle)
	}
}

// sendSkillBashCastFail envía PROTO_NC_BAT_SKILLBASH_CAST_FAIL_ACK (0x2434, 2B uint16 errCode)
// alineado con Zone.exe so_SendErrorCode / smo_ply_SkillCastFail (0x00579480).
func sendSkillBashCastFail(client *network.Client, errCode uint16) {
	if client == nil {
		return
	}
	failAck := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_CAST_FAIL_ACK)
	failAck.WriteUint16(errCode)
	_ = client.SendPacket(failAck)
}

// emitSkillBashHitBlast difunde PROTO_NC_BAT_SKILLBASH_HIT_BLAST_CMD (0x2457, 6B payload)
// a todo el AOI incluyendo al lanzador (paridad Zone.exe smo_SkillBash_Blast VA 0x0057CC56..0x0057CC9F).
func emitSkillBashHitBlast(zMap *ZoneMap, castIndex, casterHandle, skillID uint16) {
	if zMap == nil {
		return
	}
	blastCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_HIT_BLAST_CMD)
	blastCmd.WriteUint16(castIndex)
	blastCmd.WriteUint16(casterHandle)
	blastCmd.WriteUint16(skillID)
	zMap.broadcastSkillAOI(blastCmd, casterHandle, 0)
}

// sendSkillCoolTime envía PROTO_NC_SKILL_COOLTIME_CMD (0x4821, 6B payload: uint16 skill + uint32 sec)
// sincronizando el temporizador de recarga en el cliente (Zone.exe so_ply_NewSkillCoolTime VA 0x00569260).
func sendSkillCoolTime(client *network.Client, skillID uint16, cd time.Duration) {
	if client == nil || cd < time.Second {
		return
	}
	coolSec := uint32(cd.Milliseconds() / 1000)
	if coolSec == 0 {
		return
	}
	cdCmd := protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_COOLTIME_CMD)
	cdCmd.WriteUint16(skillID)
	cdCmd.WriteUint32(coolSec)
	_ = client.SendPacket(cdCmd)
}

// handleSkillBashObjCastReq implementa PROTO_NC_BAT_SKILLBASH_OBJ_CAST_REQ (0x2440).
// Verificado en Zone.exe sp_NC_BAT_SKILLBASH_OBJ_CAST_REQ (0x0057FA50) + smo_SkillBash_Casting (0x0057BEF0).
func (h *Handler) handleSkillBashObjCastReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil || player.Char == nil {
		return
	}

	skillID, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	targetObj, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	// 1. Validación de estado del jugador (Zone.exe 0x0057FAEA: (1<<state)&0x0004 -> 0x0FC0)
	// Si está montado en un Mover, consultar MoverUseSkill.shn antes de rechazar.
	mountedSkillAllowed := false
	if (player.MoverHandle > 0 || player.ActiveMoverItemKey > 0) && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if sk := h.dataStore.SkillCatalog.Get(skillID); sk != nil && h.canPlayerUseSkillWhileMounted(player, sk.InxName) {
			mountedSkillAllowed = true
		}
	}
	if (!isPlayerStateValidForSkill(player.State) && !mountedSkillAllowed) || player.Char.CurHP <= 0 {
		sendSkillBashCastFail(client, 0x0FC0)
		return
	}
	// 2. Validación de mapa canUseSkill (Zone.exe 0x0057FB0E -> 0x0FC3)
	if !h.mapCanUseSkill(player.CurrentMap) {
		sendSkillBashCastFail(client, 0x0FC3)
		return
	}
	// 3. Ya casteando, aturdido, bajo Fear o bajo Captivate (Zone.exe 0x0057FB5C: [esi+0x1E78]&0x04 -> 0x0FCC)
	if player.CastingSkillID != 0 || player.IsStunned() || IsEntityFeared(player) || IsEntityCaptivated(player) {
		sendSkillBashCastFail(client, 0x0FCC)
		return
	}
	// 4. AbStates 0x123 (291) y 0x1F3 (499) en caster (Zone.exe 0x0057FC6A..0x0057FCBF -> 0x0FC1)
	if player.HasAbState(0x123) || player.HasAbState(0x1F3) {
		sendSkillBashCastFail(client, 0x0FC1)
		return
	}
	// 5. Silence / OneUseSilence (Zone.exe 0x0058001E: smo_SkillBlastOption() == 2 -> 0x0FC7)
	if CheckAndConsumeSilence(player.CurrentMap, player) {
		sendSkillBashCastFail(client, 0x0FC7)
		return
	}

	// 6. Validar objetivo en mapa y si sigue vivo
	targetEntity := player.CurrentMap.GetEntity(targetObj)
	if targetEntity == nil {
		sendSkillBashCastFail(client, 0x0FC4)
		return
	}
	targetObjSize := 0
	switch te := targetEntity.(type) {
	case *ZoneMonster:
		te.mu.RLock()
		dead := te.IsDead || te.CurHP <= 0
		te.mu.RUnlock()
		if dead {
			sendSkillBashCastFail(client, 0x0FC3)
			return
		}
		targetObjSize = te.BodySize()
	case *ZonePlayer:
		isRevive := h.dataStore != nil && h.dataStore.SkillCatalog != nil && h.dataStore.SkillCatalog.Get(skillID).IsReviveSkill()
		isDeadPlayer := te.State == 3 || (te.Char != nil && te.Char.CurHP <= 0)
		if isRevive {
			if !isDeadPlayer {
				sendSkillBashCastFail(client, 0x0FC3)
				return
			}
		} else if isDeadPlayer {
			sendSkillBashCastFail(client, 0x0FC3)
			return
		}
		// Zone.exe 0x0057FCC1: target con AbState 0x1F3 -> abort silencioso; 0x123 -> 0x0FC2
		if te.HasAbState(0x1F3) {
			return
		}
		if te.HasAbState(0x123) {
			sendSkillBashCastFail(client, 0x0FC2)
			return
		}
	}

	// 7. Validar línea de visión (LoS) con .shbd (Zone.exe 0x0057FD52: so_FindBlockLocate -> 0x0FD1)
	px, py := player.GetPosition()
	tx, ty := targetEntity.GetPosition()
	if player.CurrentMap.IsWorldAttackBlocked(float64(px), float64(py), float64(tx), float64(ty)) {
		sendSkillBashCastFail(client, 0x0FD1)
		return
	}

	// 8. Lookup en SkillCatalog y validación de existencia / no-pasiva (Zone.exe 0x0057FD92..0x0057FDF6 -> 0x0FC6)
	var skillDef *SkillDef
	if h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if h.dataStore.IsPassiveSkill(skillID) {
			sendSkillBashCastFail(client, 0x0FC6)
			return
		}
		skillDef = h.dataStore.SkillCatalog.Get(skillID)
		if skillDef == nil {
			sendSkillBashCastFail(client, 0x0FC6)
			return
		}
		// Verificar que el jugador haya aprendido la skill (csl_CoolTimeCheck 0x0046A420 -> 0x0FC8)
		if player.LearnedSkills != nil && !player.HasSkill(skillID) {
			sendSkillBashCastFail(client, 0x0FC8)
			return
		}
	}

	// 8a. Validación oficial PvP (ShinePlayer::so_mobile_IsEnemy @ 0x00430570) para skills ofensivas contra jugadores
	if tp, isPlayerTarget := targetEntity.(*ZonePlayer); isPlayerTarget {
		isFriendlySkill := skillDef != nil && (skillDef.IsHealSkill() || skillDef.IsPureBuff() || skillDef.IsReviveSkill())
		if !isFriendlySkill {
			if !CanAttackPlayer(player, tp, player.CurrentMap) {
				sendSkillBashCastFail(client, 0x0FC3)
				return
			}
			CancelMapImmunityOnAttack(player)
		}
	} else {
		CancelMapImmunityOnAttack(player)
	}

	// 8b. Interceptar ToggleSkill.shn (BurnPain01..06): alterna ON/OFF con 0x245C/0x245D
	if skillDef != nil {
		if _, isToggle := h.IsToggleSkill(skillDef); isToggle {
			if !isToggleSkillOn(player, skillDef.ID) {
				if !h.checkWeaponDemandType(player, skillDef.DemandType) {
					sendSkillBashCastFail(client, 0x0FC8)
					return
				}
			}
			_, _, empKeepToggle, _ := player.GetSkillEmpower(skillID)
			h.HandleToggleSkillCast(player, skillDef, empKeepToggle)
			return
		}
	}

	// 8c. Validaciones Fase 29D verificadas en re/Zone.exe (0x0057FE00..0x00580085):
	//   - CannotInside   (0x0057FE47 -> 0x0FD8)
	//   - sp_AbstateCheck(0x0057FEC0 -> 0x0FD4)
	//   - DemandSoul     (0x0057FF32 -> 0x0FD3)
	//   - WeaponDemandType + UseItem/DemandItem1/DemandItem2 (0x0057FE74/0x0058007C -> 0x0FC8)
	if skillDef != nil {
		if skillDef.CannotInside && h.mapIsInside(player.CurrentMap) {
			sendSkillBashCastFail(client, 0x0FD8)
			return
		}
		if !h.checkSkillAbstateCastAllowed(skillDef, targetEntity) {
			sendSkillBashCastFail(client, 0x0FD4)
			return
		}
		if skillDef.DemandSoul > 0 && player.CurSoul < skillDef.DemandSoul {
			sendSkillBashCastFail(client, 0x0FD3)
			return
		}
		if !h.checkWeaponDemandType(player, skillDef.DemandType) {
			sendSkillBashCastFail(client, 0x0FC8)
			return
		}
		if !h.checkSkillUseItems(player, skillDef) {
			sendSkillBashCastFail(client, 0x0FC8)
			return
		}
	}
	// Al castear una skill sobre un objetivo, el cliente gira hacia él; alinear rotación server-side.
	facePlayerToward(player, tx, ty)

	// 9. Validar cooldown activo individual y de grupo DlyGroupNum (Zone.exe 0x0046A420 -> 0x0FC8)
	now := time.Now()
	if !player.AbIgnoreCoolTime {
		if player.SkillCooldowns != nil {
			if cdUntil, onCD := player.SkillCooldowns[skillID]; onCD && now.Before(cdUntil) {
				sendSkillBashCastFail(client, 0x0FC8)
				return
			}
		}
		if skillDef != nil && skillDef.DlyGroupNum > 0 && player.SkillGroupCooldowns != nil {
			if grpUntil, onGrpCD := player.SkillGroupCooldowns[skillDef.DlyGroupNum]; onGrpCD && now.Before(grpUntil) {
				sendSkillBashCastFail(client, 0x0FC8)
				return
			}
		}
	}

	// 10. Validar costos HP / LP / SP (Zone.exe csl_SPCheck 0x0055B920 + 0x005800D5..0x00580169)
	_, empSP, _, empCool := player.GetSkillEmpower(skillID)
	hpCost, spCost, lpCost := calcOfficialSkillCostsForPlayer(player, skillDef, empSP)
	if hpCost > 0 && player.Char.CurHP <= hpCost {
		sendSkillBashCastFail(client, 0x0FD5)
		return
	}
	if lpCost > 0 && player.CurLP < lpCost {
		sendSkillBashCastFail(client, 0x0FDC)
		return
	}
	if player.Char.CurSP < spCost {
		sendSkillBashCastFail(client, 0x0FC9)
		return
	}

	// 11. Validar distancia máxima oficial (Zone.exe 0x0058016E..0x005801A8 -> 0x0FCA)
	maxRange := 450
	if skillDef != nil && skillDef.Range > 0 {
		maxRange = calcOfficialSkillMaxRange(targetObjSize, skillDef.Range)
	}
	dx := int64(px - tx)
	dy := int64(py - ty)
	if dx*dx+dy*dy > int64(maxRange)*int64(maxRange) {
		sendSkillBashCastFail(client, 0x0FCA)
		return
	}

	player.CastingSkillID = skillID
	player.CastingTargetHandle = targetObj
	empDmg, _, empKeep, _ := player.GetSkillEmpower(skillID)

	castMs := h.calcEffectiveCastTimeMs(player, skillDef)

	// Confirmar inicio de casteo exitoso: PROTO_NC_BAT_SKILLBASH_CAST_SUC_ACK (0x2435, vacío)
	_ = client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_CAST_SUC_ACK))

	if castMs > 0 {
		// Difundir inicio de barra de casteo a AOI: PROTO_NC_BAT_SOMEONESKILLBASH_OBJ_CAST_CMD (0x2442, 6B)
		someoneCast := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOMEONESKILLBASH_OBJ_CAST_CMD)
		someoneCast.WriteUint16(skillID)
		someoneCast.WriteUint16(player.MapObjectID)
		someoneCast.WriteUint16(targetObj)
		player.CurrentMap.broadcastSkillAOI(someoneCast, player.MapObjectID, player.MapObjectID)

		player.PendingCast = &PendingSkillCast{
			SkillID:   skillID,
			IsField:   false,
			TargetObj: targetObj,
			ExecuteAt: now.Add(time.Duration(castMs) * time.Millisecond),
			IsMoving:  skillDef.IsMovingSkill || skillDef.HasSpecial(SS_FLYDURINGCAST),
			HPCost:    hpCost,
			SPCost:    spCost,
			LPCost:    lpCost,
			EmpDmg:    empDmg,
			EmpKeep:   empKeep,
			EmpCool:   empCool,
			SkillDef:  skillDef,
		}
		return
	}

	h.finishObjSkillCast(player, skillID, targetObj, skillDef, hpCost, spCost, lpCost, empDmg, empKeep, empCool, now)
}

func (h *Handler) finishObjSkillCast(player *ZonePlayer, skillID, targetObj uint16, skillDef *SkillDef, hpCost, spCost, lpCost int, empDmg, empKeep, empCool uint8, now time.Time) {
	if player == nil || player.CurrentMap == nil || player.Char == nil {
		return
	}
	defer func() {
		player.PendingCast = nil
		player.CastingSkillID = 0
		player.CastingTargetHandle = 0
	}()

	targetEntity := player.CurrentMap.GetEntity(targetObj)
	if targetEntity == nil {
		return
	}
	if mob, isMob := targetEntity.(*ZoneMonster); isMob && mob.IsDead {
		return
	}
	if tp, isPlayer := targetEntity.(*ZonePlayer); isPlayer && tp.State == 3 {
		if skillDef == nil || !skillDef.IsReviveSkill() {
			return
		}
	}

	if player.SkillCooldowns == nil {
		player.SkillCooldowns = make(map[uint16]time.Time)
	}
	skillCD := calcOfficialSkillCooldown(skillDef, empCool)
	if skillCD > 0 && skillDef != nil && h.dataStore != nil {
		if dec := GetSkillGroupBonus(player, skillDef, SEIT_COOLTIME_RATE_DECREASE, h.dataStore); dec > 0 {
			ms := skillCD.Milliseconds()
			ms -= (ms * int64(dec)) / 1000
			if ms < 0 {
				ms = 0
			}
			skillCD = time.Duration(ms) * time.Millisecond
		}
	}
	if player.AbIgnoreCoolTime {
		skillCD = 0
	} else {
		player.SkillCooldowns[skillID] = now.Add(skillCD)
		if skillDef != nil && skillDef.DlyGroupNum > 0 && skillDef.DlyTimeGroupMs > 0 {
			if player.SkillGroupCooldowns == nil {
				player.SkillGroupCooldowns = make(map[int]time.Time)
			}
			player.SkillGroupCooldowns[skillDef.DlyGroupNum] = now.Add(time.Duration(skillDef.DlyTimeGroupMs) * time.Millisecond)
		}
	}

	// Consumir HP, SP, LP, UseItem y DemandSoul según csl_SPCheck y notificar cambios
	if hpCost > 0 {
		player.Char.CurHP -= hpCost
		if player.Char.CurHP < 1 {
			player.Char.CurHP = 1
		}
		if player.Client != nil {
			hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
			hpCmd.WriteUint32(uint32(player.Char.CurHP))
			hpCmd.WriteUint16(player.NextHPChangeOrder())
			_ = player.Client.SendPacket(hpCmd)
		}
	}
	if spCost > 0 {
		player.Char.CurSP -= spCost
		if player.Char.CurSP < 0 {
			player.Char.CurSP = 0
		}
		if player.Client != nil {
			spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
			spCmd.WriteUint32(uint32(player.Char.CurSP))
			_ = player.Client.SendPacket(spCmd)
		}
	}
	if lpCost > 0 {
		player.SetLP(player.CurLP - lpCost)
	}
	h.consumeSkillUseItems(player, skillDef)
	soulDmgRate := 1000
	if skillDef != nil && skillDef.DemandSoul > 0 {
		consumed := player.ConsumeSouls(targetObj, skillDef.DemandSoul)
		if consumed > 0 && h.dataStore != nil && h.dataStore.CombatStore != nil {
			soulDmgRate = h.dataStore.CombatStore.GetSoulDamageRate(int(skillDef.DemandSoul), int(consumed))
		}
	}

	castIndex := player.NextSkillCastIndex()

	// Lanzador recibe PROTO_NC_BAT_SKILLBASH_HIT_OBJ_START_CMD (0x244E, 6B payload = 8B wire)
	if player.Client != nil {
		startCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_HIT_OBJ_START_CMD)
		startCmd.WriteUint16(skillID)
		startCmd.WriteUint16(targetObj)
		startCmd.WriteUint16(castIndex)
		_ = player.Client.SendPacket(startCmd)
	}

	// Circundantes en AOI reciben PROTO_NC_BAT_SOMEONESKILLBASH_HIT_OBJ_START_CMD (0x244F, 8B payload = 10B wire)
	someoneStart := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOMEONESKILLBASH_HIT_OBJ_START_CMD)
	someoneStart.WriteUint16(player.MapObjectID)
	someoneStart.WriteUint16(skillID)
	someoneStart.WriteUint16(targetObj)
	someoneStart.WriteUint16(castIndex)
	player.CurrentMap.broadcastSkillAOI(someoneStart, player.MapObjectID, player.MapObjectID)

	// Resolver impacto: si es Revive (SkillTargetState == 1) sobre jugador muerto, ofrecer resurrección (0x4829)
	if skillDef != nil && skillDef.IsReviveSkill() {
		if tp, ok := targetEntity.(*ZonePlayer); ok && tp != nil {
			tp.PendingRevive = true
			tp.PendingReviveRate = 1000 // 100% HP/SP (sp_ReviveNow 0x3E8)
			if tp.Client != nil {
				_ = tp.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_SOMEONEREVAVALTOME_CMD))
			}
		}
		emitSkillBashHitBlast(player.CurrentMap, castIndex, player.MapObjectID, skillID)
		sendSkillCoolTime(player.Client, skillID, skillCD)
		return
	}

	// SS_SUMMON (32) / SE_SUMMON (13): invocar trampa/totem/mob desde SkillMechanics.json
	if skillDef != nil && IsSkillSummon(skillDef) {
		h.SpawnSkillSummon(player, targetEntity, 0, 0, skillDef, now)
		h.ApplySkillSpecialPostCastHooks(player, targetEntity, skillDef, empKeep, now)
		emitSkillBashHitBlast(player.CurrentMap, castIndex, player.MapObjectID, skillID)
		sendSkillCoolTime(player.Client, skillID, skillCD)
		return
	}

	// SS_METAMORPHOSIS (33) / SE_METAMORPHOSIS (14): transformación completa (0x10AF)
	if skillDef != nil && IsSkillMetamorphosis(skillDef) {
		polyTarget := player
		if tp, ok := targetEntity.(*ZonePlayer); ok && tp != nil {
			polyTarget = tp
		}
		h.ApplySkillMetamorphosis(player, polyTarget, skillDef, empKeep)
		h.ApplySkillSpecialPostCastHooks(player, targetEntity, skillDef, empKeep, now)
		emitSkillBashHitBlast(player.CurrentMap, castIndex, player.MapObjectID, skillID)
		sendSkillCoolTime(player.Client, skillID, skillCD)
		return
	}

	// MultiHitType.shn (213 skills con HitID != 0): encola impactos escalonados en tick100ms
	if skillDef != nil && skillDef.HitID != 0 && h.EnqueueMultiHits(player, skillDef, castIndex, false, targetObj, 0, 0, empDmg, empKeep, soulDmgRate, now) {
		h.ApplySkillSpecialPostCastHooks(player, targetEntity, skillDef, empKeep, now)
		emitSkillBashHitBlast(player.CurrentMap, castIndex, player.MapObjectID, skillID)
		sendSkillCoolTime(player.Client, skillID, skillCD)
		return
	}

	// Desplazamiento oficial (SS_TELEPORT, SS_WARPING, SS_DASH, SS_DASH2, SS_JWALK, SS_JUMP, SS_MOVE_CHR, SS_RECALL, SS_EXT_SUDDEN_SLASH)
	if skillDef != nil && skillDef.IsTeleportSkill() {
		tx0, ty0 := targetEntity.GetPosition()
		h.ExecuteSkillDisplacement(player, targetEntity, skillDef, int32(tx0), int32(ty0))
	}

	// Resolver impacto usando motor oficial smo_SkillBlast (ChainLightning, RandomTarget, AreaSkill/AreaBMP, AoE Heal/Buff, AoE, DmgShare, NotTarget)
	px, py := player.GetPosition()
	tx, ty := targetEntity.GetPosition()
	var hitTargets []skillDamageTarget
	var deadEntities []GridEntity

	if skillDef != nil && skillDef.IsHealSkill() && skillDef.Area > 0 && skillDef.TargetNumber > 1 {
		// Curación en área (SE_WHOLEHEAL / SS_WHOLEHEALAMOUNT / SS_HEALFRIENDRATE): curar aliados/party en radio Area/2
		allies := selectAllyPlayersInArea(player.CurrentMap, player, tx, ty, skillDef)
		for _, ally := range allies {
			res, _ := h.resolveSkillBlastOnEntityWithMult(player, ally, skillDef, empDmg, empKeep, soulDmgRate)
			hitTargets = append(hitTargets, res)
		}
	} else if HasChainLightningSpecial(skillDef) {
		hitTargets, deadEntities = h.ExecuteChainLightningSkill(player, targetEntity, skillDef, castIndex, empDmg, empKeep, soulDmgRate, nil)
	} else if skillDef != nil && skillDef.HasSpecial(SS_RANDOMTARGET) && !skillDef.IsHealSkill() && !skillDef.IsPureBuff() {
		centerX, centerY := tx, ty
		if IsSkillCenteredOnCaster(skillDef) {
			centerX, centerY = px, py
		}
		randTargets := ExcludePrimaryTarget(SelectRandomTargetsInArea(player.CurrentMap, player, centerX, centerY, skillDef, nil), targetObj, skillDef)
		mult := CalcDmgShareMultiplier(skillDef, soulDmgRate, len(randTargets))
		for _, ent := range randTargets {
			res, dead := h.resolveSkillBlastOnEntityWithMult(player, ent, skillDef, empDmg, empKeep, mult)
			hitTargets = append(hitTargets, res)
			if dead {
				deadEntities = append(deadEntities, ent)
			}
		}
	} else if areaHits, usedArea := SelectAreaSkillMonstersWithRates(player.CurrentMap, h.dataStore, px, py, tx, ty, player.Rotation, skillDef, 0, 0); usedArea && !skillDef.IsHealSkill() && !skillDef.IsPureBuff() {
		rateByHandle := make(map[uint16]int, len(areaHits))
		ents := make([]GridEntity, 0, len(areaHits))
		for _, ah := range areaHits {
			ents = append(ents, ah.Mob)
			rateByHandle[ah.Mob.Handle] = ah.RatePermille
		}
		if plyAreaHits, okP := SelectAreaSkillEnemyPlayersWithRates(player, player.CurrentMap, h.dataStore, px, py, tx, ty, player.Rotation, skillDef, 0, 0); okP {
			for _, pah := range plyAreaHits {
				ents = append(ents, pah.Player)
				rateByHandle[pah.Player.MapObjectID] = pah.RatePermille
			}
		}
		ents = ExcludePrimaryTarget(ents, targetObj, skillDef)
		mult := CalcDmgShareMultiplier(skillDef, soulDmgRate, len(ents))
		for _, ent := range ents {
			pixRate := rateByHandle[ent.GetHandle()]
			if pixRate <= 0 {
				pixRate = 1000
			}
			effMult := (mult * pixRate) / 1000
			res, dead := h.resolveSkillBlastOnEntityWithMult(player, ent, skillDef, empDmg, empKeep, effMult)
			hitTargets = append(hitTargets, res)
			if dead {
				deadEntities = append(deadEntities, ent)
			}
		}
	} else if skillDef != nil && skillDef.Area > 0 && skillDef.TargetNumber > 1 && !skillDef.IsHealSkill() && !skillDef.IsPureBuff() {
		// Skill objetivo con AoE alrededor del target (sbe_BlastObject 0x00583BC0)
		centerX, centerY := tx, ty
		if IsSkillCenteredOnCaster(skillDef) {
			centerX, centerY = px, py
		}
		mobs := selectAoEMonsters(player.CurrentMap, px, py, centerX, centerY, skillDef)
		enemyPlayers := selectAoEEnemyPlayers(player, player.CurrentMap, px, py, centerX, centerY, skillDef)
		ents := make([]GridEntity, 0, len(mobs)+len(enemyPlayers))
		for _, m := range mobs {
			ents = append(ents, m)
		}
		for _, ep := range enemyPlayers {
			ents = append(ents, ep)
		}
		ents = ExcludePrimaryTarget(ents, targetObj, skillDef)
		mult := CalcDmgShareMultiplier(skillDef, soulDmgRate, len(ents))
		for _, ent := range ents {
			res, dead := h.resolveSkillBlastOnEntityWithMult(player, ent, skillDef, empDmg, empKeep, mult)
			hitTargets = append(hitTargets, res)
			if dead {
				deadEntities = append(deadEntities, ent)
			}
		}
	} else {
		res, dead := h.resolveSkillBlastOnEntityWithMult(player, targetEntity, skillDef, empDmg, empKeep, soulDmgRate)
		hitTargets = append(hitTargets, res)
		if dead {
			deadEntities = append(deadEntities, targetEntity)
		}
	}

	h.ApplySkillSpecialPostCastHooks(player, targetEntity, skillDef, empKeep, now)

	if skillDef == nil || (!skillDef.IsPureBuff() && (skillDef.HasDirectDamage(empDmg) || skillDef.IsHealSkill())) {
		emitSkillBashHitDamage(player.CurrentMap, castIndex, player.MapObjectID, hitTargets)
	}
	emitSkillBashHitBlast(player.CurrentMap, castIndex, player.MapObjectID, skillID)
	sendSkillCoolTime(player.Client, skillID, skillCD)

	for _, de := range deadEntities {
		emitReallyKill(player.CurrentMap, de.GetHandle(), player.MapObjectID)
		if defP, ok := de.(*ZonePlayer); ok {
			ApplyDeathExpLoss(h, defP, true)
			ApplyItemDropByKilled(player.CurrentMap, defP, player)
			sendCharDeadMenu(defP) // el menú va a la víctima, no al atacante
		}
	}

	if skillDef != nil && (skillDef.MagicFieldDurationMs() > 0 || skillDef.HasSpecial(SS_EXT_MAGICFIELD_AOE)) {
		player.CurrentMap.SpawnMagicField(player, skillDef, int32(tx), int32(ty), empDmg, empKeep, castIndex)
	}
}

// handleSkillBashFldCastReq implementa PROTO_NC_BAT_SKILLBASH_FLD_CAST_REQ (0x2441).
// Verificado en Zone.exe sp_NC_BAT_SKILLBASH_FLD_CAST_REQ (0x0057F400).
func (h *Handler) handleSkillBashFldCastReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil || player.Char == nil {
		return
	}

	skillID, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	fldX, err := pkt.Reader.ReadInt32()
	if err != nil {
		return
	}
	fldY, err := pkt.Reader.ReadInt32()
	if err != nil {
		return
	}

	// 1. Estado del jugador (Zone.exe 0x0057F4A2 -> 0x0FC0); si está montado en Mover, validar MoverUseSkill.shn
	mountedSkillAllowed := false
	if (player.MoverHandle > 0 || player.ActiveMoverItemKey > 0) && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if sk := h.dataStore.SkillCatalog.Get(skillID); sk != nil && h.canPlayerUseSkillWhileMounted(player, sk.InxName) {
			mountedSkillAllowed = true
		}
	}
	if (!isPlayerStateValidForSkill(player.State) && !mountedSkillAllowed) || player.Char.CurHP <= 0 {
		sendSkillBashCastFail(client, 0x0FC0)
		return
	}
	// 2. AbStates 0x123 / 0x1F3 en caster (Zone.exe 0x0057F4D8..0x0057F504 -> 0x0FC1)
	if player.HasAbState(0x123) || player.HasAbState(0x1F3) {
		sendSkillBashCastFail(client, 0x0FC1)
		return
	}
	// 3. Mapa canUseSkill (Zone.exe 0x0057F515 -> 0x0FC3)
	if !h.mapCanUseSkill(player.CurrentMap) {
		sendSkillBashCastFail(client, 0x0FC3)
		return
	}
	// 4. Ya casteando, aturdido, bajo Fear o bajo Captivate (Zone.exe 0x0057F594 -> 0x0FCC)
	if player.CastingSkillID != 0 || player.IsStunned() || IsEntityFeared(player) || IsEntityCaptivated(player) {
		sendSkillBashCastFail(client, 0x0FCC)
		return
	}
	// 5. Silence / OneUseSilence (Zone.exe 0x0057F7BF -> 0x0FC7)
	if CheckAndConsumeSilence(player.CurrentMap, player) {
		sendSkillBashCastFail(client, 0x0FC7)
		return
	}

	// 6. LoS en FLD (Zone.exe 0x0057F605..0x0057F638 -> 0x0FD1)
	px, py := player.GetPosition()
	if player.CurrentMap.IsWorldAttackBlocked(float64(px), float64(py), float64(fldX), float64(fldY)) {
		sendSkillBashCastFail(client, 0x0FD1)
		return
	}

	// 7. Lookup en SkillCatalog y validación de existencia / aprendizaje (Zone.exe 0x0057F648..0x0057F69A -> 0x0FC6 / 0x0FC8)
	var skillDef *SkillDef
	if h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if h.dataStore.IsPassiveSkill(skillID) {
			sendSkillBashCastFail(client, 0x0FC6)
			return
		}
		skillDef = h.dataStore.SkillCatalog.Get(skillID)
		if skillDef == nil {
			sendSkillBashCastFail(client, 0x0FC6)
			return
		}
		if player.LearnedSkills != nil && !player.HasSkill(skillID) {
			sendSkillBashCastFail(client, 0x0FC8)
			return
		}
	}

	// 8. Si es skill de teleport/dash, validar move-block (Zone.exe 0x0057F6F8..0x0057F74C -> 0x0FD1)
	if skillDef != nil && skillDef.IsTeleportSkill() && player.CurrentMap.blockInfo != nil {
		if player.CurrentMap.blockInfo.IsWorldMoveBlocked(float64(fldX), float64(fldY)) {
			sendSkillBashCastFail(client, 0x0FD1)
			return
		}
	}

	// 8b. Interceptar ToggleSkill.shn en FLD cast
	if skillDef != nil {
		if _, isToggle := h.IsToggleSkill(skillDef); isToggle {
			if !isToggleSkillOn(player, skillDef.ID) {
				if !h.checkWeaponDemandType(player, skillDef.DemandType) {
					sendSkillBashCastFail(client, 0x0FC8)
					return
				}
			}
			_, _, empKeepToggle, _ := player.GetSkillEmpower(skillID)
			h.HandleToggleSkillCast(player, skillDef, empKeepToggle)
			return
		}
	}

	// 8c. Validaciones Fase 29D en FLD cast (CannotInside, DemandSoul, WeaponDemandType, UseItem)
	if skillDef != nil {
		if skillDef.CannotInside && h.mapIsInside(player.CurrentMap) {
			sendSkillBashCastFail(client, 0x0FD8)
			return
		}
		if skillDef.DemandSoul > 0 && player.CurSoul < skillDef.DemandSoul {
			sendSkillBashCastFail(client, 0x0FD3)
			return
		}
		if !h.checkWeaponDemandType(player, skillDef.DemandType) {
			sendSkillBashCastFail(client, 0x0FC8)
			return
		}
		if !h.checkSkillUseItems(player, skillDef) {
			sendSkillBashCastFail(client, 0x0FC8)
			return
		}
	}
	// Alinear rotación server-side hacia el punto de casteo (el cliente gira hacia el objetivo).
	facePlayerToward(player, int(fldX), int(fldY))

	// 9. Cooldown activo (Zone.exe 0x0046A420 -> 0x0FC8)
	now := time.Now()
	if !player.AbIgnoreCoolTime {
		if player.SkillCooldowns != nil {
			if cdUntil, onCD := player.SkillCooldowns[skillID]; onCD && now.Before(cdUntil) {
				sendSkillBashCastFail(client, 0x0FC8)
				return
			}
		}
		if skillDef != nil && skillDef.DlyGroupNum > 0 && player.SkillGroupCooldowns != nil {
			if grpUntil, onGrpCD := player.SkillGroupCooldowns[skillDef.DlyGroupNum]; onGrpCD && now.Before(grpUntil) {
				sendSkillBashCastFail(client, 0x0FC8)
				return
			}
		}
	}

	// 10. Costos HP / LP / SP (Zone.exe 0x0057F869..0x0057F8E9)
	_, empSP, _, empCool := player.GetSkillEmpower(skillID)
	hpCost, spCost, lpCost := calcOfficialSkillCostsForPlayer(player, skillDef, empSP)
	if skillDef == nil {
		spCost = 15
	}
	if hpCost > 0 && player.Char.CurHP <= hpCost {
		sendSkillBashCastFail(client, 0x0FD5)
		return
	}
	if lpCost > 0 && player.CurLP < lpCost {
		sendSkillBashCastFail(client, 0x0FDC)
		return
	}
	if player.Char.CurSP < spCost {
		sendSkillBashCastFail(client, 0x0FC9)
		return
	}

	// 11. Rango máximo oficial FLD (Zone.exe 0x0057F8EE..0x0057F92B -> 0x0FCA)
	maxRange := 600
	if skillDef != nil && skillDef.Range > 0 {
		maxRange = calcOfficialSkillMaxRange(0, skillDef.Range)
	}
	dx := int64(px) - int64(fldX)
	dy := int64(py) - int64(fldY)
	if dx*dx+dy*dy > int64(maxRange)*int64(maxRange) {
		sendSkillBashCastFail(client, 0x0FCA)
		return
	}

	player.CastingSkillID = skillID
	empDmg, _, empKeep, _ := player.GetSkillEmpower(skillID)

	castMs := h.calcEffectiveCastTimeMs(player, skillDef)

	_ = client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_CAST_SUC_ACK))

	if castMs > 0 {
		// Difundir inicio de barra de casteo a AOI: PROTO_NC_BAT_SOMEONESKILLBASH_FLD_CAST_CMD (0x2443, 12B)
		someoneCast := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOMEONESKILLBASH_FLD_CAST_CMD)
		someoneCast.WriteUint16(skillID)
		someoneCast.WriteUint16(player.MapObjectID)
		someoneCast.WriteInt32(fldX)
		someoneCast.WriteInt32(fldY)
		player.CurrentMap.broadcastSkillAOI(someoneCast, player.MapObjectID, player.MapObjectID)

		player.PendingCast = &PendingSkillCast{
			SkillID:   skillID,
			IsField:   true,
			FldX:      fldX,
			FldY:      fldY,
			ExecuteAt: now.Add(time.Duration(castMs) * time.Millisecond),
			IsMoving:  skillDef.IsMovingSkill || skillDef.HasSpecial(SS_FLYDURINGCAST),
			HPCost:    hpCost,
			SPCost:    spCost,
			LPCost:    lpCost,
			EmpDmg:    empDmg,
			EmpKeep:   empKeep,
			EmpCool:   empCool,
			SkillDef:  skillDef,
		}
		return
	}

	h.finishFldSkillCast(player, skillID, fldX, fldY, skillDef, hpCost, spCost, lpCost, empDmg, empKeep, empCool, now)
}

func (h *Handler) finishFldSkillCast(player *ZonePlayer, skillID uint16, fldX, fldY int32, skillDef *SkillDef, hpCost, spCost, lpCost int, empDmg, empKeep, empCool uint8, now time.Time) {
	if player == nil || player.CurrentMap == nil || player.Char == nil {
		return
	}
	defer func() {
		player.PendingCast = nil
		player.CastingSkillID = 0
		player.CastingTargetHandle = 0
	}()

	if player.SkillCooldowns == nil {
		player.SkillCooldowns = make(map[uint16]time.Time)
	}
	skillCD := calcOfficialSkillCooldown(skillDef, empCool)
	if skillCD > 0 && skillDef != nil && h.dataStore != nil {
		if dec := GetSkillGroupBonus(player, skillDef, SEIT_COOLTIME_RATE_DECREASE, h.dataStore); dec > 0 {
			ms := skillCD.Milliseconds()
			ms -= (ms * int64(dec)) / 1000
			if ms < 0 {
				ms = 0
			}
			skillCD = time.Duration(ms) * time.Millisecond
		}
	}
	if player.AbIgnoreCoolTime {
		skillCD = 0
	} else {
		player.SkillCooldowns[skillID] = now.Add(skillCD)
		if skillDef != nil && skillDef.DlyGroupNum > 0 && skillDef.DlyTimeGroupMs > 0 {
			if player.SkillGroupCooldowns == nil {
				player.SkillGroupCooldowns = make(map[int]time.Time)
			}
			player.SkillGroupCooldowns[skillDef.DlyGroupNum] = now.Add(time.Duration(skillDef.DlyTimeGroupMs) * time.Millisecond)
		}
	}

	if hpCost > 0 {
		player.Char.CurHP -= hpCost
		if player.Char.CurHP < 1 {
			player.Char.CurHP = 1
		}
		if player.Client != nil {
			hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
			hpCmd.WriteUint32(uint32(player.Char.CurHP))
			hpCmd.WriteUint16(player.NextHPChangeOrder())
			_ = player.Client.SendPacket(hpCmd)
		}
	}
	if spCost > 0 {
		player.Char.CurSP -= spCost
		if player.Char.CurSP < 0 {
			player.Char.CurSP = 0
		}
		if player.Client != nil {
			spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
			spCmd.WriteUint32(uint32(player.Char.CurSP))
			_ = player.Client.SendPacket(spCmd)
		}
	}
	if lpCost > 0 {
		player.SetLP(player.CurLP - lpCost)
	}
	h.consumeSkillUseItems(player, skillDef)
	soulDmgRate := 1000
	if skillDef != nil && skillDef.DemandSoul > 0 {
		consumed := player.ConsumeSouls(0, skillDef.DemandSoul)
		if consumed > 0 && h.dataStore != nil && h.dataStore.CombatStore != nil {
			soulDmgRate = h.dataStore.CombatStore.GetSoulDamageRate(int(skillDef.DemandSoul), int(consumed))
		}
	}

	castIndex := player.NextSkillCastIndex()

	// Lanzador recibe PROTO_NC_BAT_SKILLBASH_HIT_FLD_START_CMD (0x2450, 12B payload)
	if player.Client != nil {
		fldCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_HIT_FLD_START_CMD)
		fldCmd.WriteUint16(skillID)
		fldCmd.WriteInt32(fldX)
		fldCmd.WriteInt32(fldY)
		fldCmd.WriteUint16(castIndex)
		_ = player.Client.SendPacket(fldCmd)
	}

	// Circundantes en AOI reciben PROTO_NC_BAT_SOMEONESKILLBASH_HIT_FLD_START_CMD (0x2451, 14B payload)
	someoneFld := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOMEONESKILLBASH_HIT_FLD_START_CMD)
	someoneFld.WriteUint16(player.MapObjectID)
	someoneFld.WriteUint16(skillID)
	someoneFld.WriteInt32(fldX)
	someoneFld.WriteInt32(fldY)
	someoneFld.WriteUint16(castIndex)
	player.CurrentMap.broadcastSkillAOI(someoneFld, player.MapObjectID, player.MapObjectID)

	// SS_SUMMON (32) / SE_SUMMON (13): invocar trampa/totem/mob desde SkillMechanics.json en FLD
	if skillDef != nil && IsSkillSummon(skillDef) {
		h.SpawnSkillSummon(player, nil, fldX, fldY, skillDef, now)
		h.ApplySkillSpecialPostCastHooks(player, nil, skillDef, empKeep, now)
		emitSkillBashHitBlast(player.CurrentMap, castIndex, player.MapObjectID, skillID)
		sendSkillCoolTime(player.Client, skillID, skillCD)
		return
	}

	// SS_METAMORPHOSIS (33) / SE_METAMORPHOSIS (14): transformación completa (0x10AF)
	if skillDef != nil && IsSkillMetamorphosis(skillDef) {
		h.ApplySkillMetamorphosis(player, player, skillDef, empKeep)
		h.ApplySkillSpecialPostCastHooks(player, nil, skillDef, empKeep, now)
		emitSkillBashHitBlast(player.CurrentMap, castIndex, player.MapObjectID, skillID)
		sendSkillCoolTime(player.Client, skillID, skillCD)
		return
	}

	// MultiHitType.shn (213 skills con HitID != 0): encola impactos escalonados en tick100ms
	if skillDef != nil && skillDef.HitID != 0 && h.EnqueueMultiHits(player, skillDef, castIndex, true, 0, fldX, fldY, empDmg, empKeep, soulDmgRate, now) {
		h.ApplySkillSpecialPostCastHooks(player, nil, skillDef, empKeep, now)
		emitSkillBashHitBlast(player.CurrentMap, castIndex, player.MapObjectID, skillID)
		sendSkillCoolTime(player.Client, skillID, skillCD)
		return
	}

	// Desplazamiento oficial en FLD (SS_TELEPORT, SS_WARPING, SS_DASH, SS_DASH2, SS_JWALK, SS_JUMP, SS_MOVE_CHR)
	if skillDef != nil && skillDef.IsTeleportSkill() {
		h.ExecuteSkillDisplacement(player, nil, skillDef, fldX, fldY)
	}

	// Selección oficial AoE: Heal/Buff de aliados, SS_RANDOMTARGETSPOT, SS_RANDOMTARGET, AreaSkill.shn + AreaBMP/ o sbe_BlastLocate
	px, py := player.GetPosition()
	centerX, centerY := int(fldX), int(fldY)
	if skillDef != nil && skillDef.HasSpecial(SS_RANDOMTARGETSPOT) {
		r := skillDef.SpecialVal(SS_RANDOMTARGETSPOT)
		if r <= 0 {
			r = skillDef.Area / 2
		}
		centerX, centerY = SelectRandomTargetSpot(centerX, centerY, r, nil)
	}
	var hitTargets []skillDamageTarget
	var deadHandles []uint16
	if skillDef != nil && skillDef.IsHealSkill() {
		allies := selectAllyPlayersInArea(player.CurrentMap, player, centerX, centerY, skillDef)
		for _, ally := range allies {
			res, _ := h.resolveSkillBlastOnEntityWithMult(player, ally, skillDef, empDmg, empKeep, soulDmgRate)
			hitTargets = append(hitTargets, res)
		}
	} else if skillDef != nil && skillDef.IsPureBuff() {
		if skillDef.Area > 0 && skillDef.TargetNumber > 1 {
			for _, ally := range selectAllyPlayersInArea(player.CurrentMap, player, centerX, centerY, skillDef) {
				res, _ := h.resolveSkillBlastOnEntityWithMult(player, ally, skillDef, empDmg, empKeep, soulDmgRate)
				hitTargets = append(hitTargets, res)
			}
		} else {
			res, _ := h.resolveSkillBlastOnEntityWithMult(player, player, skillDef, empDmg, empKeep, soulDmgRate)
			hitTargets = append(hitTargets, res)
		}
	} else if skillDef != nil && skillDef.HasSpecial(SS_RANDOMTARGET) {
		randTargets := SelectRandomTargetsInArea(player.CurrentMap, player, centerX, centerY, skillDef, nil)
		mult := CalcDmgShareMultiplier(skillDef, soulDmgRate, len(randTargets))
		for _, ent := range randTargets {
			res, isDead := h.resolveSkillBlastOnEntityWithMult(player, ent, skillDef, empDmg, empKeep, mult)
			hitTargets = append(hitTargets, res)
			if isDead {
				deadHandles = append(deadHandles, ent.GetHandle())
			}
		}
	} else if areaHits, usedArea := SelectAreaSkillMonstersWithRates(player.CurrentMap, h.dataStore, px, py, centerX, centerY, player.Rotation, skillDef, 0, 0); usedArea {
		plyAreaHits, _ := SelectAreaSkillEnemyPlayersWithRates(player, player.CurrentMap, h.dataStore, px, py, centerX, centerY, player.Rotation, skillDef, 0, 0)
		CancelMapImmunityOnAttack(player)
		mult := CalcDmgShareMultiplier(skillDef, soulDmgRate, len(areaHits)+len(plyAreaHits))
		for _, ah := range areaHits {
			effMult := (mult * ah.RatePermille) / 1000
			res, isDead := h.resolveSkillBlastOnEntityWithMult(player, ah.Mob, skillDef, empDmg, empKeep, effMult)
			hitTargets = append(hitTargets, res)
			if isDead {
				deadHandles = append(deadHandles, ah.Mob.Handle)
			}
		}
		for _, pah := range plyAreaHits {
			effMult := (mult * pah.RatePermille) / 1000
			res, isDead := h.resolveSkillBlastOnEntityWithMult(player, pah.Player, skillDef, empDmg, empKeep, effMult)
			hitTargets = append(hitTargets, res)
			if isDead {
				deadHandles = append(deadHandles, pah.Player.MapObjectID)
			}
		}
	} else {
		mobs := selectAoEMonsters(player.CurrentMap, px, py, centerX, centerY, skillDef)
		enemyPlayers := selectAoEEnemyPlayers(player, player.CurrentMap, px, py, centerX, centerY, skillDef)
		CancelMapImmunityOnAttack(player)
		mult := CalcDmgShareMultiplier(skillDef, soulDmgRate, len(mobs)+len(enemyPlayers))
		for _, mob := range mobs {
			res, isDead := h.resolveSkillBlastOnEntityWithMult(player, mob, skillDef, empDmg, empKeep, mult)
			hitTargets = append(hitTargets, res)
			if isDead {
				deadHandles = append(deadHandles, mob.Handle)
			}
		}
		for _, ep := range enemyPlayers {
			res, isDead := h.resolveSkillBlastOnEntityWithMult(player, ep, skillDef, empDmg, empKeep, mult)
			hitTargets = append(hitTargets, res)
			if isDead {
				deadHandles = append(deadHandles, ep.MapObjectID)
			}
		}
	}

	h.ApplySkillSpecialPostCastHooks(player, nil, skillDef, empKeep, now)

	if skillDef == nil || (!skillDef.IsPureBuff() && (skillDef.HasDirectDamage(empDmg) || skillDef.IsHealSkill())) {
		emitSkillBashHitDamage(player.CurrentMap, castIndex, player.MapObjectID, hitTargets)
	}
	emitSkillBashHitBlast(player.CurrentMap, castIndex, player.MapObjectID, skillID)
	sendSkillCoolTime(player.Client, skillID, skillCD)
	for _, deadH := range deadHandles {
		emitReallyKill(player.CurrentMap, deadH, player.MapObjectID)
		if defP := player.CurrentMap.GetPlayer(deadH); defP != nil {
			ApplyDeathExpLoss(h, defP, true)
			ApplyItemDropByKilled(player.CurrentMap, defP, player)
			sendCharDeadMenu(defP)
		}
	}

	if skillDef != nil && (skillDef.MagicFieldDurationMs() > 0 || skillDef.HasSpecial(SS_EXT_MAGICFIELD_AOE)) {
		player.CurrentMap.SpawnMagicField(player, skillDef, fldX, fldY, empDmg, empKeep, castIndex)
	}
}

// FinishPendingSkillCast completa una habilidad con CastTime > 0 cuando llega ExecuteAt en tick100ms.
func (h *Handler) FinishPendingSkillCast(player *ZonePlayer, now time.Time) {
	if player == nil || player.PendingCast == nil {
		return
	}
	pc := player.PendingCast
	if now.Before(pc.ExecuteAt) {
		return
	}
	if player.State == 3 || player.IsStunned() || player.IsSilenced() {
		h.abortCastAndBroadcast(player)
		return
	}
	if pc.IsField {
		h.finishFldSkillCast(player, pc.SkillID, pc.FldX, pc.FldY, pc.SkillDef, pc.HPCost, pc.SPCost, pc.LPCost, pc.EmpDmg, pc.EmpKeep, pc.EmpCool, now)
	} else {
		h.finishObjSkillCast(player, pc.SkillID, pc.TargetObj, pc.SkillDef, pc.HPCost, pc.SPCost, pc.LPCost, pc.EmpDmg, pc.EmpKeep, pc.EmpCool, now)
	}
}

// abortCastAndBroadcast cancela un casteo activo y difunde PROTO_NC_BAT_SOMEONESKILLBASH_CASTCUT_CMD (0x2438).
func (h *Handler) abortCastAndBroadcast(player *ZonePlayer) {
	if player == nil {
		return
	}
	player.PendingCast = nil
	player.CastingSkillID = 0
	player.CastingTargetHandle = 0
	if player.CurrentMap != nil {
		cutCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOMEONESKILLBASH_CASTCUT_CMD)
		cutCmd.WriteUint16(player.MapObjectID)
		player.CurrentMap.broadcastSkillAOI(cutCmd, player.MapObjectID, 0)
	}
}

// abortNonMovingCastOnMove cancela la canalización si el jugador se mueve con una skill !IsMovingSkill.
func (h *Handler) abortNonMovingCastOnMove(player *ZonePlayer) {
	if player == nil || player.PendingCast == nil || player.PendingCast.IsMoving {
		return
	}
	h.abortCastAndBroadcast(player)
}

// handleSkillBashCastAbortReq implementa PROTO_NC_BAT_SKILLBASH_CASTABORT_REQ (0x2444).
// Verificado en Zone.exe sp_NC_BAT_SKILLBASH_CASTABORT_REQ (0x0057C480) + sp_NC_BAT_SKILLBASH_CASTABORT_CMD (0x00579F10).
func (h *Handler) handleSkillBashCastAbortReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}

	var errCode uint16
	if player.State == 6 {
		// Zone.exe 0x0057C4EE: estado 6 -> 0x20E9
		errCode = 0x20E9
	} else if !isPlayerStateValidForSkill(player.State) {
		// Zone.exe 0x0057C538: bitmask (1<<state)&0x0004 falla -> 0x20EA
		errCode = 0x20EA
	} else {
		// Zone.exe 0x00579F10 (sp_NC_BAT_SKILLBASH_CASTABORT_CMD): emite 0x2438 (4B)
		errCode = 0x20E8
		cutCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOMEONESKILLBASH_CASTCUT_CMD)
		cutCmd.WriteUint16(player.MapObjectID)
		if player.CastingSkillID != 0 {
			player.PendingCast = nil
			player.CastingSkillID = 0
			player.CastingTargetHandle = 0
			if player.CurrentMap != nil {
				// Broadcast por AOI (so_AllOfRange 0x0057A0AC..0x0057A0DD)
				player.CurrentMap.broadcastSkillAOI(cutCmd, player.MapObjectID, 0)
			}
		} else {
			// Si no estaba casteando, envía 0x2438 solo al propio jugador (0x0057A016..0x0057A09E)
			_ = client.SendPacket(cutCmd)
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_CASTABORT_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// isMoverStateValidForSkill valida el estado del jinete/montura (Zone.exe so_smv_SkillBash_*: bitmask 0x0006 -> estados 1, 2 o 6 montado).
func isMoverStateValidForSkill(player *ZonePlayer) bool {
	if player == nil || player.Char == nil || player.Char.CurHP <= 0 {
		return false
	}
	if player.State == 3 {
		return false
	}
	return player.State == 1 || player.State == 2 || player.State == 6
}

// handleMoverSkillBashObjCastReq implementa PROTO_NC_MOVER_SKILLBASH_OBJ_CAST_REQ (0xCC0E).
// Verificado en Zone.exe ShineMover::so_smv_SkillBash_Object (0x00580800):
// bitmask 0x0006, sin consumo de SP del jugador, cooldown en MoverSkillList (msl_CoolTimeCheck),
// rango oficial min(1.25x, +60), LoS (0x0FD1) y error 0x0FD6 para objetivo inválido.
func (h *Handler) handleMoverSkillBashObjCastReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil || player.Char == nil {
		return
	}

	skillID, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	targetObj, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	if !isMoverStateValidForSkill(player) {
		sendSkillBashCastFail(client, 0x0FC0)
		return
	}
	targetEntity := player.CurrentMap.GetEntity(targetObj)
	if targetEntity == nil {
		sendSkillBashCastFail(client, 0x0FC4)
		return
	}
	if !h.mapCanUseSkill(player.CurrentMap) {
		sendSkillBashCastFail(client, 0x0FC3)
		return
	}
	if player.CastingSkillID != 0 || player.IsStunned() {
		sendSkillBashCastFail(client, 0x0FCC)
		return
	}
	if player.IsSilenced() {
		sendSkillBashCastFail(client, 0x0FC7)
		return
	}
	if player.HasAbState(0x123) || player.HasAbState(0x1F3) {
		sendSkillBashCastFail(client, 0x0FC1)
		return
	}

	targetObjSize := 0
	switch te := targetEntity.(type) {
	case *ZoneMonster:
		te.mu.RLock()
		dead := te.IsDead || te.CurHP <= 0
		killable := te.IsKillableByUser
		te.mu.RUnlock()
		if dead || !killable {
			// Zone.exe 0x00580974 / 0x00580BD3: target no matable -> 0x0FD6
			sendSkillBashCastFail(client, 0x0FD6)
			return
		}
		targetObjSize = te.BodySize()
	case *ZonePlayer:
		if te.HasAbState(0x1F3) || te.State == 3 || (te.Char != nil && te.Char.CurHP <= 0) {
			sendSkillBashCastFail(client, 0x0FD6)
			return
		}
		if te.HasAbState(0x123) {
			sendSkillBashCastFail(client, 0x0FC2)
			return
		}
	}

	px, py := player.GetPosition()
	tx, ty := targetEntity.GetPosition()
	if player.CurrentMap.IsWorldAttackBlocked(float64(px), float64(py), float64(tx), float64(ty)) {
		sendSkillBashCastFail(client, 0x0FD1)
		return
	}

	var skillDef *SkillDef
	if h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if h.dataStore.IsPassiveSkill(skillID) {
			sendSkillBashCastFail(client, 0x0FC6)
			return
		}
		skillDef = h.dataStore.SkillCatalog.Get(skillID)
		if skillDef == nil {
			sendSkillBashCastFail(client, 0x0FC6)
			return
		}
		if !h.checkMoverUseSkill(player, skillDef) {
			sendSkillBashCastFail(client, 0x0FC6)
			return
		}
	}

	// MoverSkillList::msl_CoolTimeCheck (0x00580C52) — sin consumo de SP del jugador
	now := time.Now()
	if player.MoverSkillCooldowns != nil {
		if cdUntil, onCD := player.MoverSkillCooldowns[skillID]; onCD && now.Before(cdUntil) {
			sendSkillBashCastFail(client, 0x0FC8)
			return
		}
	}

	maxRange := 450
	if skillDef != nil && skillDef.Range > 0 {
		maxRange = calcOfficialSkillMaxRange(targetObjSize, skillDef.Range)
	}
	dx := int64(px - tx)
	dy := int64(py - ty)
	if dx*dx+dy*dy > int64(maxRange)*int64(maxRange) {
		sendSkillBashCastFail(client, 0x0FCA)
		return
	}

	player.CastingSkillID = skillID
	if player.MoverSkillCooldowns == nil {
		player.MoverSkillCooldowns = make(map[uint16]time.Time)
	}
	player.MoverSkillCooldowns[skillID] = now.Add(calcOfficialSkillCooldown(skillDef, 0))

	_ = client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_CAST_SUC_ACK))
	castIndex := player.NextSkillCastIndex()

	casterHandle := player.MapObjectID
	if player.MoverHandle != 0 {
		casterHandle = player.MoverHandle
	}

	startCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_HIT_OBJ_START_CMD)
	startCmd.WriteUint16(skillID)
	startCmd.WriteUint16(targetObj)
	startCmd.WriteUint16(castIndex)
	_ = client.SendPacket(startCmd)

	someoneStart := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOMEONESKILLBASH_HIT_OBJ_START_CMD)
	someoneStart.WriteUint16(casterHandle)
	someoneStart.WriteUint16(skillID)
	someoneStart.WriteUint16(targetObj)
	someoneStart.WriteUint16(castIndex)
	player.CurrentMap.broadcastSkillAOI(someoneStart, player.MapObjectID, player.MapObjectID)

	res, dead := h.resolveSkillBlastOnEntity(player, targetEntity, skillDef, 0, 0)
	emitSkillBashHitDamage(player.CurrentMap, castIndex, casterHandle, []skillDamageTarget{res})
	emitSkillBashHitBlast(player.CurrentMap, castIndex, casterHandle, skillID)
	if dead {
		emitReallyKill(player.CurrentMap, targetObj, player.MapObjectID)
		if defP, ok := targetEntity.(*ZonePlayer); ok {
			sendCharDeadMenu(defP)
		}
	}
	player.CastingSkillID = 0
}

// handleMoverSkillBashFldCastReq implementa PROTO_NC_MOVER_SKILLBASH_FLD_CAST_REQ (0xCC0F).
// Verificado en Zone.exe ShineMover::so_smv_SkillBash_Location (0x00580CF0).
func (h *Handler) handleMoverSkillBashFldCastReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil || player.Char == nil {
		return
	}

	skillID, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	fldX, err := pkt.Reader.ReadInt32()
	if err != nil {
		return
	}
	fldY, err := pkt.Reader.ReadInt32()
	if err != nil {
		return
	}

	if !isMoverStateValidForSkill(player) {
		sendSkillBashCastFail(client, 0x0FC0)
		return
	}
	if !h.mapCanUseSkill(player.CurrentMap) {
		sendSkillBashCastFail(client, 0x0FC3)
		return
	}
	if player.CastingSkillID != 0 || player.IsStunned() {
		sendSkillBashCastFail(client, 0x0FCC)
		return
	}
	if player.IsSilenced() {
		sendSkillBashCastFail(client, 0x0FC7)
		return
	}
	if player.HasAbState(0x123) || player.HasAbState(0x1F3) {
		sendSkillBashCastFail(client, 0x0FC1)
		return
	}

	px, py := player.GetPosition()
	if player.CurrentMap.IsWorldAttackBlocked(float64(px), float64(py), float64(fldX), float64(fldY)) {
		sendSkillBashCastFail(client, 0x0FD1)
		return
	}

	var skillDef *SkillDef
	if h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if h.dataStore.IsPassiveSkill(skillID) {
			sendSkillBashCastFail(client, 0x0FC6)
			return
		}
		skillDef = h.dataStore.SkillCatalog.Get(skillID)
		if skillDef == nil {
			sendSkillBashCastFail(client, 0x0FC6)
			return
		}
		if !h.checkMoverUseSkill(player, skillDef) {
			sendSkillBashCastFail(client, 0x0FC6)
			return
		}
	}

	if skillDef != nil && skillDef.IsTeleportSkill() && player.CurrentMap.blockInfo != nil {
		if player.CurrentMap.blockInfo.IsWorldMoveBlocked(float64(fldX), float64(fldY)) {
			sendSkillBashCastFail(client, 0x0FD1)
			return
		}
	}

	now := time.Now()
	if player.MoverSkillCooldowns != nil {
		if cdUntil, onCD := player.MoverSkillCooldowns[skillID]; onCD && now.Before(cdUntil) {
			sendSkillBashCastFail(client, 0x0FC8)
			return
		}
	}

	maxRange := 600
	if skillDef != nil && skillDef.Range > 0 {
		maxRange = calcOfficialSkillMaxRange(0, skillDef.Range)
	}
	dx := int64(px) - int64(fldX)
	dy := int64(py) - int64(fldY)
	if dx*dx+dy*dy > int64(maxRange)*int64(maxRange) {
		sendSkillBashCastFail(client, 0x0FCA)
		return
	}

	player.CastingSkillID = skillID
	if player.MoverSkillCooldowns == nil {
		player.MoverSkillCooldowns = make(map[uint16]time.Time)
	}
	player.MoverSkillCooldowns[skillID] = now.Add(calcOfficialSkillCooldown(skillDef, 0))

	_ = client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_CAST_SUC_ACK))
	castIndex := player.NextSkillCastIndex()

	casterHandle := player.MapObjectID
	if player.MoverHandle != 0 {
		casterHandle = player.MoverHandle
	}

	fldCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_HIT_FLD_START_CMD)
	fldCmd.WriteUint16(skillID)
	fldCmd.WriteInt32(fldX)
	fldCmd.WriteInt32(fldY)
	fldCmd.WriteUint16(castIndex)
	_ = client.SendPacket(fldCmd)

	someoneFld := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SOMEONESKILLBASH_HIT_FLD_START_CMD)
	someoneFld.WriteUint16(casterHandle)
	someoneFld.WriteUint16(skillID)
	someoneFld.WriteInt32(fldX)
	someoneFld.WriteInt32(fldY)
	someoneFld.WriteUint16(castIndex)
	player.CurrentMap.broadcastSkillAOI(someoneFld, player.MapObjectID, player.MapObjectID)

	mobs := selectAoEMonsters(player.CurrentMap, px, py, int(fldX), int(fldY), skillDef)
	enemyPlayers := selectAoEEnemyPlayers(player, player.CurrentMap, px, py, int(fldX), int(fldY), skillDef)
	var hitTargets []skillDamageTarget
	var deadHandles []uint16
	for _, mob := range mobs {
		res, isDead := h.resolveSkillBlastOnEntity(player, mob, skillDef, 0, 0)
		hitTargets = append(hitTargets, res)
		if isDead {
			deadHandles = append(deadHandles, mob.Handle)
		}
	}
	for _, ep := range enemyPlayers {
		res, isDead := h.resolveSkillBlastOnEntity(player, ep, skillDef, 0, 0)
		hitTargets = append(hitTargets, res)
		if isDead {
			deadHandles = append(deadHandles, ep.MapObjectID)
		}
	}

	emitSkillBashHitDamage(player.CurrentMap, castIndex, casterHandle, hitTargets)
	emitSkillBashHitBlast(player.CurrentMap, castIndex, casterHandle, skillID)
	for _, deadH := range deadHandles {
		emitReallyKill(player.CurrentMap, deadH, player.MapObjectID)
		if defP := player.CurrentMap.GetPlayer(deadH); defP != nil {
			ApplyDeathExpLoss(h, defP, true)
			ApplyItemDropByKilled(player.CurrentMap, defP, player)
			sendCharDeadMenu(defP)
		}
	}
	player.CastingSkillID = 0
}

// ExecuteAutoAttack realiza un golpe del bucle de auto-ataque contra el objetivo actual
// delegando íntegramente el cálculo al motor oficial RulesOfEngagement (roe_engine.go).
func (h *Handler) ExecuteAutoAttack(player *ZonePlayer, now time.Time) {
	if player == nil || player.CurrentMap == nil || player.TargetHandle == 0 || !player.IsAutoAttacking || !player.CanAttack() {
		return
	}

	targetEntity := player.CurrentMap.GetEntity(player.TargetHandle)
	if targetEntity == nil {
		player.IsAutoAttacking = false
		player.TargetHandle = 0
		emitCeaseFire(player.CurrentMap, player.MapObjectID)
		return
	}

	// Validar hostilidad oficial PvP (ShinePlayer::so_mobile_IsEnemy @ 0x00430570)
	if targetPlayer, isPlayerTarget := targetEntity.(*ZonePlayer); isPlayerTarget {
		if !CanAttackPlayer(player, targetPlayer, player.CurrentMap) {
			player.IsAutoAttacking = false
			emitCeaseFire(player.CurrentMap, player.MapObjectID)
			return
		}
	}

	// Validar distancia de ataque real según el arma equipada (ItemInfo.shn) + BodySize del objetivo
	px, py := player.GetPosition()
	tx, ty := targetEntity.GetPosition()
	dist := math.Hypot(float64(px-tx), float64(py-ty))
	maxRange := PlayerAutoAttackRange(player, targetEntity, h.dataStore)
	if dist > maxRange {
		return // Fuera de rango
	}

	// Validar línea de visión (LoS)
	if player.CurrentMap.IsWorldAttackBlocked(float64(px), float64(py), float64(tx), float64(ty)) {
		return // Ataque bloqueado por obstáculo
	}

	CancelMapImmunityOnAttack(player)
	player.LastAttackTime = now

	// Consultar WeaponAttrib.shn (UsableDegree, IsUsableInMoving, HitRate[0..2]) para el tipo de arma equipada
	wpnType := uint8(0)
	if wpn := PlayerEquippedWeapon(player, h.dataStore); wpn != nil {
		wpnType = uint8(wpn.WeaponType)
	}
	hitSeq := uint8(1)
	if wa, hasWA := h.lookupWeaponAttrib(wpnType); hasWA {
		if !wa.IsUsableInMoving && player.IsMoving {
			player.ClearMovement()
		}
		if hc := wa.HitCount(); hc > 1 && hc <= 3 {
			hitSeq = uint8(hc)
		}
	}

	// 1. Notificar inicio de animación de swing: PROTO_NC_BAT_SWING_START_CMD (0x2447, 9B payload)
	player.PendingCeaseFireAt = time.Time{}
	atkSpeedMs := PlayerAutoAttackSpeedMs(player, h.dataStore)
	swingStart := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SWING_START_CMD)
	swingStart.WriteUint16(player.MapObjectID)
	swingStart.WriteUint16(player.TargetHandle)
	swingStart.WriteUint8(1)                   // actioncode
	swingStart.WriteUint16(uint16(atkSpeedMs)) // attackspeed real desde ItemInfo.shn + AbAtkSpeedRate
	swingStart.WriteUint8(1)                   // damageindex
	swingStart.WriteUint8(hitSeq)              // attacksequence desde WeaponAttrib.shn HitRate[0..2]
	player.CurrentMap.Broadcast(swingStart, 0)

	// 2. Resolver golpe mediante RulesOfEngagement (NormalPY o NormalMA para Staff/Wand)
	staticDmg := 0
	forceCrit := false
	if player.Char != nil {
		staticDmg = getGMStaticDamage(player.Char.ID)
		forceCrit = getGMForceCritical(player.Char.ID)
	}

	ruleKind := ROENormalPY
	if wpn := PlayerEquippedWeapon(player, h.dataStore); wpn != nil && (wpn.WeaponType == 3 || wpn.WeaponType == 11) {
		ruleKind = ROENormalMA
	}

	// Consumir contador de HideDamage (sasa_Act_AttackCount @ 0x00408EF0) y romper sigilo al atacar
	atkDmgMult := 1000
	if hideBonus := ConsumeHideDamageAttackCount(player.CurrentMap, player); hideBonus > 0 {
		atkDmgMult += hideBonus
	}
	if player.IsHidden() {
		BreakPlayerHide(player.CurrentMap, player)
	}

	res := ROEEvaluate(ruleKind, ROEArg{
		Attacker:      player,
		Defender:      targetEntity,
		SkillRate:     1000,
		DmgMultiplier: atkDmgMult,
		Range:         int(dist),
		AngleDeg:      -1,
		ForceHit:      staticDmg > 0 || forceCrit,
		ForceCrit:     forceCrit,
		StaticDamage:  staticDmg,
	}, h.dataStore)

	if res.IsMissed || res.IsBlocked {
		var curHP uint32
		switch e := targetEntity.(type) {
		case *ZoneMonster:
			curHP = uint32(e.CurHP)
			e.AddAggro(player.MapObjectID, 1)
			player.CurrentMap.stopMonsterMovement(e)
			player.CurrentMap.faceMonsterToward(e, int32(px), int32(py), true)
		case *ZonePlayer:
			if e.Char != nil {
				curHP = uint32(e.Char.CurHP)
			}
		}
		emitSwingDamage(player.CurrentMap, player, targetEntity, player.MapObjectID, player.TargetHandle, 0, curHP, false, true, false, 1)
		// PSkillSetAbstate: PS_MEDMGMISSCRIUPRATE (3) al fallar ataque (Shame01..04)
		h.TriggerPassiveSetAbstate(player, PS_MEDMGMISSCRIUPRATE, player, true, nil)
		return
	}

	dmg := res.Damage
	isCrit := res.IsCrit
	if res.IsImmune {
		dmg = 0
		isCrit = false
	}

	var restHP uint32
	var isDead bool

	switch e := targetEntity.(type) {
	case *ZoneMonster:
		if dmg > 0 {
			dmg = player.ApplyWeaponTitleDamageBonus(e.MobID, dmg)
			BreakCaptivateOnDamage(player.CurrentMap, e)
		}
		restHP, isDead = player.CurrentMap.ApplyDamageToMonster(e, player, dmg)
	case *ZonePlayer:
		if e.Char != nil {
			if !res.IsImmune && dmg > 0 {
				dmg = e.AbsorbDamageWithShield(player.CurrentMap, dmg)
			}
			if dmg > 0 {
				BreakCaptivateOnDamage(player.CurrentMap, e)
				restHP, isDead = ApplyPlayerDamageWithMinHP(e, dmg)
				if e.IsHidden() {
					BreakPlayerHide(player.CurrentMap, e)
				}
			} else {
				restHP = uint32(e.Char.CurHP)
			}
			if e.Client != nil {
				hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
				hpCmd.WriteUint32(restHP)
				hpCmd.WriteUint16(e.NextHPChangeOrder())
				_ = e.Client.SendPacket(hpCmd)
			}
		}
	}

	// 4. Notificar impacto con daño (0x2448 atacante/defensor + 0x2449 entorno + 0x244A si muere)
	wireDmg := uint16(dmg)
	if dmg > 0xFFFF {
		wireDmg = 0xFFFF
	}
	emitSwingDamage(player.CurrentMap, player, targetEntity, player.MapObjectID, player.TargetHandle, wireDmg, restHP, isCrit, false, isDead, 1)

	// Reflejo de daño (SAA_REFLECTDAMAGE=61), reducción de cooldown al golpear (SS_DMGCOLLTIMEDOWN=46) y CrossCounter (SS_CROSSCOUNTER=34)
	if dmg > 0 {
		ApplyReflectionDamage(player.CurrentMap, targetEntity, player, dmg)
		h.ApplyDmgCoolTimeDown(player, now)
		if defP, ok := targetEntity.(*ZonePlayer); ok {
			if counterDmg, okCC := ConsumeCrossCounter(defP, dmg, now); okCC && counterDmg > 0 && player.Char != nil {
				cRest, cDead := ApplyPlayerDamageWithMinHP(player, counterDmg)
				if player.Client != nil {
					hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
					hpCmd.WriteUint32(cRest)
					hpCmd.WriteUint16(player.NextHPChangeOrder())
					_ = player.Client.SendPacket(hpCmd)
				}
				if cDead {
					emitReallyKill(player.CurrentMap, player.MapObjectID, defP.MapObjectID)
					sendCharDeadMenu(player)
				}
			}
		}
	}

	// PSkillSetAbstate: PS_CBOWATKRATEKNOCKBACK (0, Zone.exe @ 0x004334C3) y roe_CriticalStun (0x00500070 -> 0x133) al acertar auto-ataque
	if !isDead {
		h.ApplyCriticalStunIfTriggered(player.CurrentMap, player, targetEntity, res)
		h.TriggerPassiveSetAbstate(player, PS_CBOWATKRATEKNOCKBACK, targetEntity, true, nil)
	}

	if isDead {
		player.IsAutoAttacking = false
		player.TargetHandle = 0
		if defP, ok := targetEntity.(*ZonePlayer); ok {
			ApplyDeathExpLoss(h, defP, true)
			ApplyItemDropByKilled(player.CurrentMap, defP, player)
			sendCharDeadMenu(defP) // el menú va a la víctima, no al atacante
		}
	}
}
