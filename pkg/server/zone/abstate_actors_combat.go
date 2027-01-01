package zone

import (
	"math"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Constantes oficiales de SubAbstate.shn Type verificadas en data/SubAbstate.shn y re/XelZone.exe @ 0x00405A10..0x00406350.
const (
	SubAbTypeShield          uint16 = 16  // SubAbnormalStateActorShield (0x00407370, SAA_SHIELDAMOUNT=17)
	SubAbTypeManaShield      uint16 = 17  // SubAbnormalStateActorManaShield (0x00407400, SubStaRingShield)
	SubAbTypeBlooding        uint16 = 22  // DoT de sangrado (SubSta*Blooding)
	SubAbTypeMaxHP24         uint16 = 24  // SubAbnormalStateMaxHP
	SubAbTypeMaxHP25         uint16 = 25  // SubAbnormalStateMaxHP
	SubAbTypePartyRecharge   uint16 = 26  // SubAbnormalStateActorPartyRecharge (SubStaSacrifice)
	SubAbTypePoison27        uint16 = 27  // DoT (SubAbnormalStateActorPoison)
	SubAbTypeFear            uint16 = 28  // SubAbnormalStateFear (SubStaDrainMindFear)
	SubAbTypeHPHeal          uint16 = 29  // SubAbnormalStateActorHPHeal (SubStaRestore)
	SubAbTypeCastDelay       uint16 = 30  // SubAbnormalStateActorCastDelay (SubStaCurseMagicCasTime)
	SubAbTypeIgnoreCoolTime  uint16 = 31  // SubAbnormalStateActorIgnoreCoolTime (SubStaCrossCastingCoolTime)
	SubAbTypeSilence         uint16 = 32  // SubAbnormalStateActorSilence (SubStaReverseOrder)
	SubAbTypePoison          uint16 = 33  // SubAbnormalStateActorPoison (SubSta*Poison)
	SubAbTypeDisease         uint16 = 34  // SubAbnormalStateActorDisease (SubSta*Disease / PoisonShot)
	SubAbTypeMaxHP39         uint16 = 39  // SubAbnormalStateMaxHP
	SubAbTypeMaxHP40         uint16 = 40  // SubAbnormalStateMaxHP
	SubAbTypeSPHeal          uint16 = 41  // SubAbnormalStateActorSPHeal (SubStaBestLowConSPPotion)
	SubAbTypeSelfRevive      uint16 = 58  // SubAbnormalStateActorSelfRevive (SubStaRebirth)
	SubAbTypeRangeIntercept  uint16 = 59  // SubAbnormalStateActorRangeIntercept (0x004074F0, SubStaBuckler, SAA_COUNT=41)
	SubAbTypeRestCount       uint16 = 59  // Alias legacy de Type=59 (SubStaBuckler)
	SubAbTypeHide            uint16 = 60  // AbnormalStateHide (SubStaHide)
	SubAbTypeHPSPHeal        uint16 = 66  // SubAbnormalStateActorHPSPHeal (SubStaSoleFire)
	SubAbTypePoison67        uint16 = 67  // DoT (SubAbnormalStateActorPoison)
	SubAbTypeCaptivate       uint16 = 70  // SubAbnormalStateCaptivate (SubStaKarenCaptivate)
	SubAbTypeLastDmgRatioAtk uint16 = 75  // SubAbnormalStateActorLastDmgRatio (SubStaAngry, SAA_TOTALDAMAGERATE=50)
	SubAbTypeLastDmgRatioDef uint16 = 76  // SubAbnormalStateActorLastDmgRatio_DefSide (SubStaSpirit)
	SubAbTypeTimeAttack      uint16 = 77  // SubAbnormalStateActerTimeAttack (SubStaTimeAttack, SAA_DISPELSPEEDRATE=51)
	SubAbTypeDetachProcess   uint16 = 78  // SubAbnormalStateActorDetachProcess (SubStaCrackerDisease)
	SubAbTypeGTISpecial      uint16 = 82  // Actores GTI especiales (AreaDamage/Bomb/Reflect/Meta)
	SubAbTypeBurn            uint16 = 83  // DoT de quemadura (SubStaNortfBurn)
	SubAbTypeFitBlood        uint16 = 84  // DoT de sangrado (SubStaFitBlood)
	SubAbTypeOneUseSilence   uint16 = 88  // SubAbnormalStateActorSilencetoone (SubStaVacant)
	SubAbTypeShield92        uint16 = 92  // SubAbnormalStateActorShield
	SubAbTypeShield93        uint16 = 93  // SubAbnormalStateActorShield
	SubAbTypeBurnPainMe      uint16 = 94  // DoT personal (SubStaBurnPainMe)
	SubAbTypeAreaDamage95    uint16 = 95  // SubAbnormalStateActorAreaDamage (SubStaBurnPainFoe)
	SubAbTypeBomb            uint16 = 97  // SubAbnormalStateActorBomb (SubStaBombShot)
	SubAbTypeUseSPDown       uint16 = 100 // SubAbnormalStateActorUseSPDown (SubStaMagicDanceUseSPDown*)
	SubAbTypeAreaDamage101   uint16 = 101 // SubAbnormalStateActorAreaDamage (SubStaDeepFearMenDownRate)
	SubAbTypeImmune          uint16 = 104 // SubStaMobMRS01 / SubStaMobACS01 (inmunidad mágica/física)
	SubAbTypeCannotTarget    uint16 = 105 // SubAbnormalStateCannotTarget (SubStaNotTarget)
	SubAbTypeHideDamage      uint16 = 106 // SubAbnormalStateActorHideDamage (0x00408EF0, SubStaHideWC)
	SubAbTypeMagicField      uint16 = 107 // Actor de MagicField/Skill periódico (SubStaEglack04 / SubStaEglackMad04)
	SubAbTypeExpUpRate       uint16 = 109 // ExpUpRate
	SubAbTypeDropUpRate      uint16 = 110 // DropUpRate
	SubAbTypeDispel          uint16 = 113 // SubAbnormalStateActorDispel (SubStaKQSpImBuff)
	SubAbTypeDamageMinusDef  uint16 = 114 // SubAbnormalStateDamageMinus (SubStaStrongerRange/MeleeAttack)
	SubAbTypeShieldHPRate    uint16 = 115 // SubAbnormalStateActorShieldHPRate (0x00402390, SubStaLightTouch / SubStaMagicSafeGuard)
	SubAbTypeDamageDownRate  uint16 = 116 // SubAbnormalStateActorDamageDownRate (0x004023D0 / 0x00402450, SubStaLightMark / SubStaLightArmor)
	SubAbTypeMinHP           uint16 = 117 // SubAbnormalStateActorMinHP (0x004024F0, SAA_MINHP=114)
	SubAbTypeDelCastTime     uint16 = 118 // SubAbnormalStateActorDelCastTime (SubStaDelCastTime)
	SubAbTypeDamageMinusAtk  uint16 = 119 // SubAbnormalStateRangeDamageMinusAtk (0x004095F0)
	SubAbTypeSpellProtect    uint16 = 121 // SubStaSpellProtect (SAA_IGNOREHITS=122)
)

// DotCategory clasifica la familia de un DoT para aplicar SAA_ADD* / SAA_SUBTRACT*.
type DotCategory uint8

const (
	DotCategoryGeneric DotCategory = iota
	DotCategoryPoison
	DotCategoryBlooding
	DotCategoryDisease
)

// HotCategory clasifica el recurso curado por un HoT (HPHeal, SPHeal, HPSPHeal).
type HotCategory uint8

const (
	HotCategoryNone HotCategory = iota
	HotCategoryHP
	HotCategorySP
	HotCategoryHPSP
)

// ApplyNormalDamageDown porta 1:1 SubAbnormalStateActorDamageDownRate::sasa_Act_NormalDamageDown
// (re/XelZone.exe @ 0x004023D0, SAA_DMGDOWNRATE = 115 / 0x73).
// Si ratePermille >= 1000 el daño se reduce a 0; si no, dmg -= (dmg * ratePermille) / 1000.
func ApplyNormalDamageDown(dmg, ratePermille int) int {
	if dmg <= 0 || ratePermille <= 0 {
		return dmg
	}
	if ratePermille >= 1000 {
		return 0
	}
	res := dmg - (dmg*ratePermille)/1000
	if res < 0 {
		return 0
	}
	return res
}

// ApplyDotDamageDown porta 1:1 SubAbnormalStateActorDamageDownRate::sasa_Act_DotDamageDown
// (re/XelZone.exe @ 0x00402450, SAA_DOTDMGDOWNRATE = 111 / 0x6F).
// Si ratePermille >= 1000 el daño DoT se reduce a 0; si no, dmg -= (dmg * ratePermille) / 1000.
func ApplyDotDamageDown(dmg, ratePermille int) int {
	if dmg <= 0 || ratePermille <= 0 {
		return dmg
	}
	if ratePermille >= 1000 {
		return 0
	}
	res := dmg - (dmg*ratePermille)/1000
	if res < 0 {
		return 0
	}
	return res
}

// ApplyMinHPFloor porta 1:1 SubAbnormalStateActorMinHP::sasa_Act_MinHP
// (re/XelZone.exe @ 0x004024F0, SAA_MINHP = 114 / 0x72).
// Impide que el HP del jugador baje por debajo de AbMinHPFloor.
func ApplyMinHPFloor(p *ZonePlayer, candidateHP int) int {
	if p == nil || p.AbMinHPFloor <= 0 {
		return candidateHP
	}
	if candidateHP < p.AbMinHPFloor {
		return p.AbMinHPFloor
	}
	return candidateHP
}

// ApplyPlayerDamageWithMinHP aplica daño a p.Char.CurHP respetando SubAbnormalStateActorMinHP (0x004024F0).
// Solo marca muerte (State=3) cuando el HP final llega efectivamente a 0.
func ApplyPlayerDamageWithMinHP(p *ZonePlayer, dmg int) (restHP uint32, isDead bool) {
	if p == nil || p.Char == nil {
		return 0, false
	}
	if dmg > 0 {
		if p.CurrentMap != nil && p.CurrentMap.IsInstance {
			p.IndunDamageTaken += uint64(dmg)
		}
		nextHP := p.Char.CurHP - dmg
		if nextHP < 0 {
			nextHP = 0
		}
		nextHP = ApplyMinHPFloor(p, nextHP)
		p.Char.CurHP = nextHP
		if p.Char.CurHP <= 0 {
			p.Char.CurHP = 0
			p.State = 3 // Dead
			p.IsAutoAttacking = false
			p.TargetHandle = 0
			isDead = true
		}
	}
	if isDead && p.OnDeath != nil {
		p.OnDeath(p)
	}
	return uint32(p.Char.CurHP), isDead
}

// AbsorbDamageWithCombatActors porta 1:1 los actores de absorción y contadores de impacto de re/XelZone.exe:
//  1. AbnormalStateRestCount (SAA_COUNT=41) y SAA_IGNOREHITS (122, SubStaSpellProtect): descuenta 1 carga por golpe.
//  2. SubAbnormalStateActorShield::sasa_Act_DamegeAbsorpt (0x00407370, SAA_SHIELDAMOUNT=17) y
//     SubAbnormalStateActorShieldHPRate::sasa_Act_AllDamageAbsorb (0x00402390, SAA_SHIELDRATE=112 + RestCountHPRate).
//  3. SubAbnormalStateActorManaShield::sasa_Act_DamegeAbsorpt (0x00407400, Type=17): absorbe daño drenando CurSP 1:1
//     y rompe el escudo al agotarse SP, emitiendo PROTO_NC_BAT_SPCHANGE_CMD (0x240F).
func AbsorbDamageWithCombatActors(p *ZonePlayer, zMap *ZoneMap, dmg int) int {
	if p == nil || dmg <= 0 || len(p.ActiveStates) == 0 {
		return dmg
	}
	var broken []uint16
	spChanged := false

	// 1. Escudos por cargas / golpes ignorados (SAA_IGNOREHITS=122 y AbnormalStateRestCount SAA_COUNT=41 sin ShieldHP)
	for id, st := range p.ActiveStates {
		if st == nil {
			continue
		}
		if st.ShieldHits > 0 {
			st.ShieldHits--
			dmg = 0
			if st.ShieldHits <= 0 {
				broken = append(broken, id)
			}
			break
		}
		if st.RestCount > 0 && st.ShieldHP <= 0 && !st.IsRangeIntercept && st.ElementKind == ASE_RestCount {
			st.RestCount--
			dmg = 0
			if st.RestCount <= 0 {
				broken = append(broken, id)
			}
			break
		}
	}

	// 2. Escudos de HP: SubAbnormalStateActorShield (0x00407370) y SubAbnormalStateActorShieldHPRate (0x00402390)
	// Exacto según ASM: if (shield > dmg) { shield -= dmg; dmg = 0; } else { dmg -= shield; shield = 0; expire(); }
	if dmg > 0 {
		for id, st := range p.ActiveStates {
			if st == nil || st.ShieldHP <= 0 {
				continue
			}
			if st.ShieldHP > dmg {
				st.ShieldHP -= dmg
				dmg = 0
				if st.ElementKind == ASE_RestCountHPRate && st.RestCount > 0 {
					st.RestCount--
					if st.RestCount <= 0 {
						st.ShieldHP = 0
						broken = append(broken, id)
					}
				}
				break
			}
			dmg -= st.ShieldHP
			st.ShieldHP = 0
			if st.ElementKind == ASE_RestCountHPRate {
				st.RestCount = 0
			}
			broken = append(broken, id)
		}
	}

	// 3. ManaShield: SubAbnormalStateActorManaShield::sasa_Act_DamegeAbsorpt (0x00407400)
	// Exacto según ASM: if (curSP > dmg) { ConsumeSP(dmg); dmg = 0; } else { dmg -= curSP; ConsumeSP(curSP); expire(); }
	if dmg > 0 && p.Char != nil {
		for id, st := range p.ActiveStates {
			if st == nil || (!st.IsManaShield && st.StateType != SubAbTypeManaShield) {
				continue
			}
			curSP := p.Char.CurSP
			if curSP > dmg {
				p.Char.CurSP -= dmg
				dmg = 0
				spChanged = true
				break
			}
			if curSP > 0 {
				dmg -= curSP
				p.Char.CurSP = 0
				spChanged = true
			}
			broken = append(broken, id)
		}
	}

	if spChanged && p.Client != nil && p.Char != nil {
		spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
		spCmd.WriteUint32(uint32(p.Char.CurSP))
		_ = p.Client.SendPacket(spCmd)
	}

	if len(broken) > 0 {
		for _, id := range broken {
			notifyRemovePlayerAbState(p, zMap, id)
		}
		p.RecalculateAbStateStats()
	}
	return dmg
}

// notifyRemovePlayerAbState elimina un AbState de p y emite 0x2429(0) + 0x2428.
func notifyRemovePlayerAbState(p *ZonePlayer, zMap *ZoneMap, id uint16) {
	if p == nil {
		return
	}
	p.RemoveAbState(id)
	if p.Client != nil {
		inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
		inform.WriteUint32(uint32(id))
		inform.WriteUint32(0)
		_ = p.Client.SendPacket(inform)
	}
	if zMap != nil {
		resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
		resetCmd.WriteUint16(p.MapObjectID)
		resetCmd.WriteUint32(uint32(id))
		zMap.Broadcast(resetCmd, 0)
	}
}

// FindReflectAbStateID busca el ID de AbState activo que otorga SAA_REFLECTDAMAGE (61 / 0x3D).
// Paridad con re/XelZone.exe @ 0x0055DD1D..0x0055DD7D (default 0x0318 = 792 si no hay ID específico).
func FindReflectAbStateID(states map[uint16]*ActiveAbState) uint16 {
	for id, st := range states {
		if st != nil && st.ReflectRate > 0 {
			return id
		}
	}
	return 0x0318
}

// EmitReflectionDamage serializa y difunde PROTO_NC_BAT_REFLECTIONDAMAGE_CMD (0x245B, 14 bytes exactos).
// Layout verificado en pkg/protocol/zone_structs_bat.go y re/XelZone.exe @ 0x0055DCE5:
//
//	Abstate[2] + ReflectionObject[2] + TargetObject[2] + Resthp[4] + Damage[2] + Hpchangeorder[2].
func EmitReflectionDamage(zMap *ZoneMap, abStateID, reflectionObj, targetObj uint16, restHP uint32, dmg uint16, hpChangeOrder uint16) {
	if zMap == nil {
		return
	}
	pkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_REFLECTIONDAMAGE_CMD)
	pkt.WriteUint16(abStateID)
	pkt.WriteUint16(reflectionObj)
	pkt.WriteUint16(targetObj)
	pkt.WriteUint32(restHP)
	pkt.WriteUint16(dmg)
	pkt.WriteUint16(hpChangeOrder)
	zMap.Broadcast(pkt, 0)
}

// ApplyReflectionDamage ejecuta SAA_REFLECTDAMAGE (61) cuando defender recibe incomingDmg de attacker.
// Devuelve el daño reflejado (incomingDmg * reflectRate / 1000) al atacante y emite 0x245B.
// Respeta AbMinHPFloor si el atacante es jugador y evita bucles infinitos de reflejo.
func ApplyReflectionDamage(zMap *ZoneMap, defender GridEntity, attacker GridEntity, incomingDmg int) int {
	if zMap == nil || defender == nil || attacker == nil || incomingDmg <= 0 {
		return 0
	}

	var reflectRate int
	var abStateID uint16
	var defHandle uint16

	switch d := defender.(type) {
	case *ZonePlayer:
		reflectRate = d.AbReflectRate
		abStateID = FindReflectAbStateID(d.ActiveStates)
		defHandle = d.MapObjectID
	case *ZoneMonster:
		d.mu.RLock()
		for id, st := range d.ActiveStates {
			if st != nil && st.ReflectRate > 0 {
				reflectRate += st.ReflectRate
				if abStateID == 0 {
					abStateID = id
				}
			}
		}
		defHandle = d.Handle
		d.mu.RUnlock()
		if abStateID == 0 {
			abStateID = 0x0318
		}
	default:
		return 0
	}

	if reflectRate <= 0 {
		return 0
	}
	refDmg := (incomingDmg * reflectRate) / 1000
	if refDmg <= 0 {
		return 0
	}

	wireDmg := uint16(refDmg)
	if refDmg > 0xFFFF {
		wireDmg = 0xFFFF
	}

	switch a := attacker.(type) {
	case *ZonePlayer:
		if a.Char == nil || a.State == 3 {
			return 0
		}
		restHP, isDead := ApplyPlayerDamageWithMinHP(a, refDmg)
		order := a.NextHPChangeOrder()
		EmitReflectionDamage(zMap, abStateID, defHandle, a.MapObjectID, restHP, wireDmg, order)
		if a.Client != nil {
			hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
			hpCmd.WriteUint32(restHP)
			hpCmd.WriteUint16(order)
			_ = a.Client.SendPacket(hpCmd)
		}
		if isDead {
			emitReallyKill(zMap, a.MapObjectID, defHandle)
			sendCharDeadMenu(a)
		}
		return refDmg
	case *ZoneMonster:
		var killer *ZonePlayer
		if dp, ok := defender.(*ZonePlayer); ok {
			killer = dp
		}
		restHP, _ := zMap.ApplyDamageToMonster(a, killer, refDmg)
		a.mu.Lock()
		order := a.NextHPChangeOrder()
		a.mu.Unlock()
		EmitReflectionDamage(zMap, abStateID, defHandle, a.Handle, restHP, wireDmg, order)
		return refDmg
	}
	return 0
}

// IsHidden indica si el jugador tiene activo un estado de sigilo (AbnormalStateHide / SAA_HIDEENEMY=65 / Type=60).
func (p *ZonePlayer) IsHidden() bool {
	if p == nil || len(p.ActiveStates) == 0 {
		return false
	}
	for _, st := range p.ActiveStates {
		if st == nil {
			continue
		}
		if st.IsHide || st.ElementKind == ASE_Hide || st.StateType == SubAbTypeHide || strings.EqualFold(st.Name, "StaHide") {
			return true
		}
	}
	return false
}

// HasScanEnemyUser indica si el jugador tiene activo SAA_SCANENEMYUSER (63) para detectar enemigos ocultos.
func (p *ZonePlayer) HasScanEnemyUser() bool {
	if p == nil || len(p.ActiveStates) == 0 {
		return false
	}
	for _, st := range p.ActiveStates {
		if st != nil && st.HasScanEnemy {
			return true
		}
	}
	return false
}

// arePlayersInSameParty verifica si dos jugadores pertenecen a la misma party usando charRepo cuando está disponible.
func arePlayersInSameParty(a, b *ZonePlayer) bool {
	if a == nil || b == nil || a.Char == nil || b.Char == nil {
		return false
	}
	if a.CurrentMap == nil || a.CurrentMap.handler == nil || a.CurrentMap.handler.charRepo == nil {
		return false
	}
	repo := a.CurrentMap.handler.charRepo
	pA, _, _, errA := repo.GetPartyByChar(a.Char.ID)
	if errA != nil || pA <= 0 {
		return false
	}
	pB, _, _, errB := repo.GetPartyByChar(b.Char.ID)
	return errB == nil && pB == pA
}

// CanSeeHiddenPlayer determina si viewer puede ver a target cuando target está en sigilo (Hide).
// Pueden verlo: el propio jugador, GMs, miembros de la misma party y jugadores con SAA_SCANENEMYUSER (63).
func CanSeeHiddenPlayer(viewer, target *ZonePlayer) bool {
	if target == nil || !target.IsHidden() {
		return true
	}
	if viewer == nil {
		return false
	}
	if viewer.MapObjectID == target.MapObjectID {
		return true
	}
	if isZoneGM(viewer) {
		return true
	}
	if arePlayersInSameParty(viewer, target) {
		return true
	}
	if viewer.HasScanEnemyUser() {
		return true
	}
	return false
}

// BroadcastHideToEnemies envía PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E) a todos los jugadores enemigos en AOI
// que no pueden ver al jugador recién ocultado.
func BroadcastHideToEnemies(zMap *ZoneMap, hidden *ZonePlayer) {
	if zMap == nil || hidden == nil || hidden.Char == nil {
		return
	}
	hx, hy := hidden.GetPosition()
	surrounding := zMap.grid.GetSurroundingPlayers(hx, hy)
	brk := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
	brk.WriteUint16(hidden.MapObjectID)
	for _, other := range surrounding {
		if other == nil || other.Client == nil || other.MapObjectID == hidden.MapObjectID {
			continue
		}
		if !CanSeeHiddenPlayer(other, hidden) {
			_ = other.Client.SendPacket(brk)
		}
	}
}

// BreakPlayerHide remueve todos los estados de sigilo activos del jugador (al atacar, castear o recibir daño),
// notifica 0x2429(0) + 0x2428 y re-difunde PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD al AOI para hacerlo visible.
func BreakPlayerHide(zMap *ZoneMap, p *ZonePlayer) bool {
	if p == nil || !p.IsHidden() {
		return false
	}
	var hideIDs []uint16
	for id, st := range p.ActiveStates {
		if st != nil && (st.IsHide || st.ElementKind == ASE_Hide || st.StateType == SubAbTypeHide) {
			hideIDs = append(hideIDs, id)
		}
	}
	if len(hideIDs) == 0 {
		return false
	}
	for _, id := range hideIDs {
		notifyRemovePlayerAbState(p, zMap, id)
	}
	p.RecalculateAbStateStats()

	if zMap != nil && p.Char != nil && !p.IsGMHidden {
		px, py := p.GetPosition()
		surrounding := zMap.grid.GetSurroundingPlayers(px, py)
		spawnSelf := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD)
		p.WriteCharacterDisplay(spawnSelf)
		for _, other := range surrounding {
			if other == nil || other.Client == nil || other.MapObjectID == p.MapObjectID || other.HideExceptMe {
				continue
			}
			_ = other.Client.SendPacket(spawnSelf)
		}
	}
	return true
}

// ConsumeHideDamageAttackCount porta 1:1 SubAbnormalStateActorHideDamage::sasa_Act_AttackCount
// (re/XelZone.exe @ 0x00408EF0): descuenta 1 del contador de ataques de estados HideDamage (Type=106)
// o estados con AttackCount > 0, devolviendo el bono de daño (permille) para el primer golpe desde sigilo
// y expirando el estado cuando el contador llega a 0.
func ConsumeHideDamageAttackCount(zMap *ZoneMap, attacker *ZonePlayer) int {
	if attacker == nil || len(attacker.ActiveStates) == 0 {
		return 0
	}
	bonusRate := 0
	var expired []uint16
	for id, st := range attacker.ActiveStates {
		if st == nil {
			continue
		}
		if st.StateType != SubAbTypeHideDamage && st.AttackCount <= 0 {
			continue
		}
		if st.DamageRate > 0 {
			bonusRate += st.DamageRate
		} else if st.TotalDamageRate > 1000 {
			bonusRate += st.TotalDamageRate - 1000
		} else if st.TotalDamageRate > 0 {
			bonusRate += st.TotalDamageRate
		}
		if st.AttackCount > 0 {
			st.AttackCount--
			if st.AttackCount <= 0 {
				expired = append(expired, id)
			}
		} else {
			expired = append(expired, id)
		}
	}
	if len(expired) > 0 {
		for _, id := range expired {
			notifyRemovePlayerAbState(attacker, zMap, id)
		}
		attacker.RecalculateAbStateStats()
	}
	return bonusRate
}

// RevealHiddenPlayersInRange implementa la revelación de sigilo por SAA_SCANENEMYUSER (63) o SS_DETECT (27):
// escanea jugadores ocultos dentro del radio dado (excluyendo al scanner y su party) y rompe su Hide.
func RevealHiddenPlayersInRange(zMap *ZoneMap, scanner *ZonePlayer, radius float64) int {
	if zMap == nil || scanner == nil {
		return 0
	}
	if radius <= 0 {
		radius = 400
	}
	sx, sy := scanner.GetPosition()
	surrounding := zMap.grid.GetSurroundingPlayers(sx, sy)
	revealed := 0
	for _, other := range surrounding {
		if other == nil || other.MapObjectID == scanner.MapObjectID || !other.IsHidden() {
			continue
		}
		if arePlayersInSameParty(scanner, other) {
			continue
		}
		ox, oy := other.GetPosition()
		if math.Hypot(float64(ox-sx), float64(oy-sy)) > radius {
			continue
		}
		if BreakPlayerHide(zMap, other) {
			revealed++
		}
	}
	return revealed
}

// ClassifyDotCategory determina la familia del DoT (Poison, Blooding, Disease, Generic)
// según SubAbState.Type o el nombre del estado.
func ClassifyDotCategory(st *ActiveAbState) DotCategory {
	if st == nil {
		return DotCategoryGeneric
	}
	switch st.StateType {
	case SubAbTypePoison:
		return DotCategoryPoison
	case SubAbTypeBlooding, SubAbTypeFitBlood:
		return DotCategoryBlooding
	case SubAbTypeDisease:
		return DotCategoryDisease
	}
	low := strings.ToLower(st.Name)
	switch {
	case strings.Contains(low, "poison"):
		return DotCategoryPoison
	case strings.Contains(low, "blood") || strings.Contains(low, "bleed"):
		return DotCategoryBlooding
	case strings.Contains(low, "disease"):
		return DotCategoryDisease
	default:
		return DotCategoryGeneric
	}
}

// ClassifyHotCategory determina el tipo de actor de curación periódica (HPHeal, SPHeal, HPSPHeal).
func ClassifyHotCategory(st *ActiveAbState) HotCategory {
	if st == nil {
		return HotCategoryNone
	}
	switch st.StateType {
	case SubAbTypeSPHeal:
		return HotCategorySP
	case SubAbTypeHPSPHeal:
		return HotCategoryHPSP
	case SubAbTypeHPHeal:
		return HotCategoryHP
	}
	if st.ConHealAmount > 0 || st.DotDamage < 0 {
		low := strings.ToLower(st.Name)
		if strings.Contains(low, "hpsp") {
			return HotCategoryHPSP
		}
		if strings.Contains(low, "spheal") || strings.Contains(low, "consp") {
			return HotCategorySP
		}
		return HotCategoryHP
	}
	return HotCategoryNone
}

// HasDotEffect indica si un ActiveAbState produce daño periódico PERSONAL sobre su portador.
// Excluye actores IsAreaDamage (ej. SubStaBurnPainFoe) e IsBomb (ej. SubStaBombShot), que dañan en área / al detonar.
func HasDotEffect(st *ActiveAbState) bool {
	if st == nil || st.IsAreaDamage || st.IsBomb {
		return false
	}
	return st.DotDamage > 0 ||
		st.MaxHPRateDamage > 0 ||
		st.HPRateDamage > 0 ||
		st.DotWCRate > 0 ||
		st.DotMARate > 0
}

// HasHotEffect indica si un ActiveAbState produce curación periódica de HP y/o SP.
func HasHotEffect(st *ActiveAbState) bool {
	if st == nil {
		return false
	}
	return st.ConHealAmount > 0 || st.DotDamage < 0
}

// ComputeDotTickDamage calcula el daño exacto de un tick de DoT soportando los 15 SAA_* oficiales:
//   - SAA_DOTDAMAGE (27) plano
//   - SAA_MAXHPRATEDAMAGE (57): MaxHP * arg / 1000
//   - SAA_HPRATEDAMAGE (106): CurHP * arg / 1000
//   - SAA_DOTWCRATE (96): CasterWC * arg / 1000
//   - SAA_DOTMARATE (98): CasterMA * arg / 1000
//   - SAA_DOTRATE (48): multiplicador permille
//   - SAA_ADDALLDOTDMG (68), SAA_ADDBLOODINGDMG (69), SAA_ADDPOISONDMG (70)
//   - SAA_SUBTRACTALLDOTDMG (75), SAA_SUBTRACTBLOODINGDMG (76), SAA_SUBTRACTPOISONDMG (77)
//   - SAA_DOTDMGDOWNRATE (111): SubAbnormalStateActorDamageDownRate::sasa_Act_DotDamageDown (0x00402450)
func ComputeDotTickDamage(st *ActiveAbState, targetMaxHP, targetCurHP int, targetStates map[uint16]*ActiveAbState) int {
	if st == nil {
		return 0
	}
	dmg := 0
	if st.DotDamage > 0 {
		dmg += st.DotDamage
	}
	if st.MaxHPRateDamage > 0 && targetMaxHP > 0 {
		dmg += (targetMaxHP * st.MaxHPRateDamage) / 1000
	}
	if st.HPRateDamage > 0 && targetCurHP > 0 {
		dmg += (targetCurHP * st.HPRateDamage) / 1000
	}
	if st.DotWCRate > 0 {
		wc := st.CasterWC
		if wc <= 0 {
			wc = st.CasterAttackPower
		}
		if wc > 0 {
			dmg += (wc * st.DotWCRate) / 1000
		}
	}
	if st.DotMARate > 0 {
		ma := st.CasterMA
		if ma <= 0 {
			ma = st.CasterAttackPower
		}
		if ma > 0 {
			dmg += (ma * st.DotMARate) / 1000
		}
	}
	if dmg <= 0 {
		return 0
	}

	// Multiplicador SAA_DOTRATE (48) en permille
	if st.DotRate != 0 {
		dmg += (dmg * st.DotRate) / 1000
		if dmg < 0 {
			dmg = 0
		}
	}

	// Acumular modificadores SAA_ADD* / SAA_SUBTRACT* / SAA_DOTDMGDOWNRATE presentes en los estados del objetivo
	cat := ClassifyDotCategory(st)
	var addAll, addBlood, addPoison int
	var subAll, subBlood, subPoison int
	var dotDownRate int
	for _, ts := range targetStates {
		if ts == nil {
			continue
		}
		addAll += ts.AddAllDotDmg
		addBlood += ts.AddBloodingDmg
		addPoison += ts.AddPoisonDmg
		subAll += ts.SubAllDotDmg
		subBlood += ts.SubBloodingDmg
		subPoison += ts.SubPoisonDmg
		dotDownRate += ts.DotDmgDownRate
	}

	dmg += addAll - subAll
	switch cat {
	case DotCategoryPoison:
		dmg += addPoison - subPoison
	case DotCategoryBlooding:
		dmg += addBlood - subBlood
	}
	if dmg <= 0 {
		return 0
	}

	// Reducción porcentual oficial SAA_DOTDMGDOWNRATE (111) @ 0x00402450
	dmg = ApplyDotDamageDown(dmg, dotDownRate)
	return dmg
}

// ComputeHotTickHeal calcula la curación de HP y/o SP por tick para HPHeal, SPHeal y HPSPHeal,
// aplicando SAA_CONHEAL (28), SAA_HEALAMOUNT (30) y SAA_HEALAMOUNTMINUS (82).
func ComputeHotTickHeal(st *ActiveAbState, targetHealAmountMod int) (hpHeal int, spHeal int) {
	if st == nil {
		return 0, 0
	}
	amt := st.ConHealAmount
	if amt <= 0 && st.DotDamage < 0 {
		amt = -st.DotDamage
	}
	if amt <= 0 {
		return 0, 0
	}
	amt += targetHealAmountMod
	if amt <= 0 {
		return 0, 0
	}
	switch ClassifyHotCategory(st) {
	case HotCategorySP:
		return 0, amt
	case HotCategoryHPSP:
		return amt, amt
	case HotCategoryHP:
		return amt, 0
	default:
		return 0, 0
	}
}

// ProcessPlayerDotHotTick ejecuta un tick de DoT o HoT sobre un ZonePlayer,
// respetando AbMinHPFloor (0x004024F0), SAA_DOTDIEDAMAGE (67), ruptura de Hide,
// emisión de PROTO_NC_BAT_DOTDAMAGE_CMD (0x243C) y actualización de SP + 0x240F.
func ProcessPlayerDotHotTick(zMap *ZoneMap, p *ZonePlayer, st *ActiveAbState, now time.Time) (hpChanged, spChanged, killedByDot bool) {
	if p == nil || p.Char == nil || st == nil || p.Char.CurHP <= 0 {
		return false, false, false
	}
	interval := st.DotInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	if !st.LastDotTick.IsZero() && now.Sub(st.LastDotTick) < interval {
		return false, false, false
	}

	if HasDotEffect(st) {
		st.LastDotTick = now
		maxHP := int(p.EffectiveMaxHP())
		if maxHP <= 0 {
			maxHP = p.MaxHP
		}
		dmg := ComputeDotTickDamage(st, maxHP, p.Char.CurHP, p.ActiveStates)
		if dmg <= 0 {
			return false, false, false
		}
		if p.IsGMImmortal {
			dmg = 0
		} else {
			// Si el golpe de DoT sería letal y hay SAA_DOTDIEDAMAGE (67), sumar daño extra
			if st.DotDieDamage > 0 && p.Char.CurHP <= dmg {
				dmg += st.DotDieDamage
			}
			_, killedByDot = ApplyPlayerDamageWithMinHP(p, dmg)
			if dmg > 0 && p.IsHidden() {
				BreakPlayerHide(zMap, p)
			}
		}
		hpChanged = true

		if zMap != nil {
			wireDmg := uint16(dmg)
			if dmg > 0xFFFF {
				wireDmg = 0xFFFF
			}
			dotCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_DOTDAMAGE_CMD)
			dotCmd.WriteUint16(p.MapObjectID)
			dotCmd.WriteUint32(uint32(p.Char.CurHP))
			dotCmd.WriteUint16(wireDmg)
			dotCmd.WriteUint16(st.ID)
			dotCmd.WriteUint16(p.NextHPChangeOrder())
			dotCmd.WriteUint8(0) // IsMissDamage = 0
			zMap.Broadcast(dotCmd, 0)

			if killedByDot {
				emitReallyKill(zMap, p.MapObjectID, st.CasterHandle)
				sendCharDeadMenu(p)
			}
		}
		return hpChanged, false, killedByDot
	}

	if HasHotEffect(st) {
		st.LastDotTick = now
		hpHeal, spHeal := ComputeHotTickHeal(st, p.AbHealAmountMod)
		if hpHeal > 0 && p.Char.CurHP > 0 {
			maxHP := int(p.EffectiveMaxHP())
			if maxHP <= 0 {
				maxHP = p.MaxHP
			}
			if p.Char.CurHP < maxHP {
				oldHP := p.Char.CurHP
				p.Char.CurHP += hpHeal
				if p.Char.CurHP > maxHP {
					p.Char.CurHP = maxHP
				}
				if healed := p.Char.CurHP - oldHP; healed > 0 && zMap != nil && zMap.IsInstance {
					healer := p
					if st.CasterHandle != 0 && st.CasterHandle != p.MapObjectID {
						if caster := zMap.GetPlayer(st.CasterHandle); caster != nil {
							healer = caster
						}
					}
					healer.IndunHealingDone += uint64(healed)
				}
				hpChanged = true
			}
		}
		if spHeal > 0 && p.Char.CurHP > 0 {
			maxSP := int(p.EffectiveMaxSP())
			if maxSP <= 0 {
				maxSP = p.MaxSP
			}
			if p.Char.CurSP < maxSP {
				p.Char.CurSP += spHeal
				if p.Char.CurSP > maxSP {
					p.Char.CurSP = maxSP
				}
				spChanged = true
				if p.Client != nil {
					spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
					spCmd.WriteUint32(uint32(p.Char.CurSP))
					_ = p.Client.SendPacket(spCmd)
				}
			}
		}
		return hpChanged, spChanged, false
	}

	return false, false, false
}

// EmitMonsterDotDamage emite PROTO_NC_BAT_DOTDAMAGE_CMD (0x243C, 13B) al mapa para un tick de DoT sobre un monstruo.
func EmitMonsterDotDamage(zMap *ZoneMap, mob *ZoneMonster, abStateID uint16, dmg int, restHP uint32) {
	if zMap == nil || mob == nil || dmg <= 0 {
		return
	}
	wireDmg := uint16(dmg)
	if dmg > 0xFFFF {
		wireDmg = 0xFFFF
	}
	mob.mu.Lock()
	order := mob.NextHPChangeOrder()
	mob.mu.Unlock()

	dotCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_DOTDAMAGE_CMD)
	dotCmd.WriteUint16(mob.Handle)
	dotCmd.WriteUint32(restHP)
	dotCmd.WriteUint16(wireDmg)
	dotCmd.WriteUint16(abStateID)
	dotCmd.WriteUint16(order)
	dotCmd.WriteUint8(0) // IsMissDamage = 0
	zMap.Broadcast(dotCmd, 0)
}
