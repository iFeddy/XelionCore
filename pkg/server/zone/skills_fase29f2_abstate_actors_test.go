package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestFase29F2_AreaDamage_0x245A(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()

	caster, _, drainCaster := newFase29DTestPlayerAndClient(t, h, zMap, "AreaCaster", 1000, 1000)
	nearMob := &ZoneMonster{Handle: 3001, MobID: 100, CurHP: 500, MaxHP: 500, X: 1080, Y: 1000}
	farMob := &ZoneMonster{Handle: 3002, MobID: 100, CurHP: 500, MaxHP: 500, X: 1600, Y: 1000}
	zMap.AddMonster(nearMob)
	zMap.AddMonster(farMob)

	st := &ActiveAbState{
		ID:           401,
		Name:         "StaAreaDot",
		IsAreaDamage: true,
		ExpiresAt:    time.Now().Add(10 * time.Second),
	}
	applySubAbStateActions(st, [4]SubAbStateAction{
		{Index: SAA_TICK, Arg: 1000},
		{Index: SAA_AREA, Arg: 150},
		{Index: SAA_DOTDAMAGE, Arg: 80},
		{Index: SAA_TARGETENEMY, Arg: 1},
	}, caster.MaxHP)
	st.TargetNotMe = true

	_ = drainCaster()
	hitCount := ProcessAreaDamageTick(h, zMap, caster, st, time.Now())
	if hitCount != 1 {
		t.Fatalf("AreaDamage hitCount = %d, want 1 (only nearMob in radius 150)", hitCount)
	}
	if nearMob.CurHP != 420 {
		t.Fatalf("nearMob CurHP = %d, want 420", nearMob.CurHP)
	}
	if farMob.CurHP != 500 {
		t.Fatalf("farMob CurHP = %d, want 500 (out of radius)", farMob.CurHP)
	}

	// Verificar wire packet PROTO_NC_BAT_AREADOTDAMAGE_CMD (0x245A, 5B header + 1*12B = 17B)
	pkts := drainCaster()
	var found *fase29DPacket
	for i := range pkts {
		if pkts[i].OpCode == protocol.PROTO_NC_BAT_AREADOTDAMAGE_CMD {
			found = &pkts[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected PROTO_NC_BAT_AREADOTDAMAGE_CMD (0x245A), not received")
	}
	if len(found.Payload) != 5+12 {
		t.Fatalf("0x245A payload len = %d, want 17 (5B header + 12B targetinfo)", len(found.Payload))
	}
	gotAb := binary.LittleEndian.Uint16(found.Payload[0:2])
	gotCenter := binary.LittleEndian.Uint16(found.Payload[2:4])
	gotNum := found.Payload[4]
	gotObj := binary.LittleEndian.Uint16(found.Payload[5:7])
	gotRest := binary.LittleEndian.Uint32(found.Payload[7:11])
	gotDmg := binary.LittleEndian.Uint32(found.Payload[11:15])
	if gotAb != 401 || gotCenter != caster.MapObjectID || gotNum != 1 || gotObj != nearMob.Handle || gotRest != 420 || gotDmg != 80 {
		t.Fatalf("0x245A mismatch: ab=%d center=%d num=%d obj=%d rest=%d dmg=%d",
			gotAb, gotCenter, gotNum, gotObj, gotRest, gotDmg)
	}
}

func TestFase29F2_BombDetonationOnExpire(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()

	carrier, _, drainCarrier := newFase29DTestPlayerAndClient(t, h, zMap, "BombCarrier", 2000, 2000)
	mob1 := &ZoneMonster{Handle: 3101, MobID: 100, CurHP: 600, MaxHP: 600, X: 2050, Y: 2000}
	mob2 := &ZoneMonster{Handle: 3102, MobID: 100, CurHP: 600, MaxHP: 600, X: 2060, Y: 2010}
	zMap.AddMonster(mob1)
	zMap.AddMonster(mob2)

	st := &ActiveAbState{
		ID:          402,
		Name:        "StaBomb",
		IsBomb:      true,
		AreaRadius:  200,
		DotDamage:   150,
		TargetEnemy: true,
		TargetNotMe: true,
	}

	_ = drainCarrier()
	ProcessAbStateDetach(h, zMap, carrier, st)

	if mob1.CurHP != 450 || mob2.CurHP != 450 {
		t.Fatalf("Bomb AoE failed: mob1=%d mob2=%d, want 450 each", mob1.CurHP, mob2.CurHP)
	}
	pkts := drainCarrier()
	found0x245A := false
	for _, p := range pkts {
		if p.OpCode == protocol.PROTO_NC_BAT_AREADOTDAMAGE_CMD {
			found0x245A = true
			if p.Payload[4] != 2 {
				t.Fatalf("Bomb 0x245A Num = %d, want 2", p.Payload[4])
			}
		}
	}
	if !found0x245A {
		t.Fatalf("expected PROTO_NC_BAT_AREADOTDAMAGE_CMD (0x245A) on Bomb detonation")
	}
}

func TestFase29F2_SelfRevive_And_PartyRecharge_KilledActors(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()

	victim, _, drainVictim := newFase29DTestPlayerAndClient(t, h, zMap, "HeroVictim", 1000, 1000)
	allyNear, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "AllyNear", 1300, 1000) // dist 300 < 1000
	allyFar, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "AllyFar", 2500, 1000)   // dist 1500 >= 1000
	allyDead, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "AllyDead", 1050, 1000)

	allyNear.MaxHP, allyNear.MaxSP = 1000, 500
	allyNear.Char.CurHP, allyNear.Char.CurSP = 200, 100
	allyFar.MaxHP, allyFar.MaxSP = 1000, 500
	allyFar.Char.CurHP, allyFar.Char.CurSP = 200, 100
	allyDead.MaxHP, allyDead.MaxSP = 1000, 500
	allyDead.Char.CurHP, allyDead.Char.CurSP = 0, 0
	allyDead.State = 3

	// Aplicar SelfRevive (SAA_REVIVEHEALRATE=40 -> 600 permille) + DeadlyBlessing (43) + PartyRecharge (SAA_DEADHPSPRECOVRATE=24 -> 500 permille)
	sr := &ActiveAbState{ID: 410, Name: "StaSelfRevive", ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(sr, [4]SubAbStateAction{
		{Index: SAA_REVIVEHEALRATE, Arg: 600},
		{Index: SAA_DEADLYBLESSING, Arg: 1},
	}, victim.MaxHP)
	victim.AddAbState(sr)

	pr := &ActiveAbState{ID: 411, Name: "StaPartyRecharge", ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(pr, [4]SubAbStateAction{
		{Index: SAA_DEADHPSPRECOVRATE, Arg: 500},
	}, victim.MaxHP)
	victim.AddAbState(pr)

	if !HasDeadlyBlessing(victim) {
		t.Fatalf("HasDeadlyBlessing should be true before death")
	}

	_ = drainVictim()
	victim.Char.CurHP = 0
	victim.State = 3
	selfRev, recharged := TriggerPlayerKilledAbStateActors(h, zMap, victim)
	if !selfRev {
		t.Fatalf("expected SelfRevive to trigger on player death")
	}
	if !victim.PendingRevive || victim.PendingReviveRate != 600 {
		t.Fatalf("PendingRevive=%v Rate=%d, want true / 600", victim.PendingRevive, victim.PendingReviveRate)
	}
	if victim.HasAbState(410) {
		t.Fatalf("SelfRevive AbState 410 should be consumed on trigger")
	}
	if recharged != 1 {
		t.Fatalf("PartyRecharge count = %d, want 1 (only allyNear)", recharged)
	}
	if allyNear.Char.CurHP != 700 || allyNear.Char.CurSP != 350 {
		t.Fatalf("allyNear HP/SP = %d/%d, want 700/350", allyNear.Char.CurHP, allyNear.Char.CurSP)
	}
	if allyFar.Char.CurHP != 200 || allyDead.Char.CurHP != 0 {
		t.Fatalf("allyFar/allyDead should not be recharged: far=%d dead=%d", allyFar.Char.CurHP, allyDead.Char.CurHP)
	}
}

func TestFase29F2_RangeIntercept_0x004074F0(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()

	def, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "RangeDef", 1000, 1000)
	atkMelee, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "MeleeAtk", 1100, 1000)  // dist 100 <= 300
	atkRanged, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "RangeAtk", 1450, 1000) // dist 450 > 300

	def.AddAbState(&ActiveAbState{
		ID:               420,
		Name:             "StaRangeIntercept",
		IsRangeIntercept: true,
		RestCount:        2,
		ExpiresAt:        time.Now().Add(time.Minute),
	})

	// Ataque cuerpo a cuerpo (<= 300) NO se intercepta
	if got := ApplyRangeIntercept(zMap, atkMelee, def, 300); got != 300 {
		t.Fatalf("melee attack should not be intercepted: got %d, want 300", got)
	}
	// 1er ataque a distancia (> 300): interceptado (dmg=0), RestCount 2 -> 1
	if got := ApplyRangeIntercept(zMap, atkRanged, def, 300); got != 0 {
		t.Fatalf("1st ranged attack should be intercepted: got %d, want 0", got)
	}
	if !def.HasAbState(420) || def.GetAbState(420).RestCount != 1 {
		t.Fatalf("expected RestCount=1 after 1st intercept")
	}
	// 2do ataque a distancia: interceptado (dmg=0), RestCount 1 -> 0 y expira
	if got := ApplyRangeIntercept(zMap, atkRanged, def, 300); got != 0 {
		t.Fatalf("2nd ranged attack should be intercepted: got %d, want 0", got)
	}
	if def.HasAbState(420) {
		t.Fatalf("RangeIntercept state should expire when RestCount reaches 0")
	}
	// 3er ataque a distancia: ya sin estado, pasa completo
	if got := ApplyRangeIntercept(zMap, atkRanged, def, 300); got != 300 {
		t.Fatalf("3rd ranged attack should pass through: got %d, want 300", got)
	}
}

func TestFase29F2_LastDmgRatio_DefSide_And_TimeAttack(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()

	atk, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "LastAtk", 1000, 1000)
	def, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "LastDef", 1050, 1000)

	// 1. LastDmgRatio (0x00407570): atacante con SAA_TOTALDAMAGERATE = 1500 (1.5x)
	atk.AddAbState(&ActiveAbState{
		ID:                430,
		IsLastDmgRatioAtk: true,
		TotalDamageRate:   1500,
	})
	dmg := ApplyLastDmgRatioByAtk(atk, 200)
	if dmg != 300 {
		t.Fatalf("LastDmgRatioByAtk = %d, want 300", dmg)
	}

	// 2. LastDmgRatio_DefSide (0x00407650): defensor con SAA_TOTALDAMAGERATE = 800 (0.8x)
	now := time.Now()
	def.AddAbState(&ActiveAbState{
		ID:                431,
		IsLastDmgRatioDef: true,
		TotalDamageRate:   800,
	})
	// 3. TimeAttack (0x0040BA30): strength=1, DispelSpeedRate=2000 (reduce tiempo restante a la mitad), sube strength a 2
	ta := &ActiveAbState{
		ID:              432,
		IsTimeAttack:    true,
		Level:           1,
		DispelSpeedRate: 2000,
		ExpiresAt:       now.Add(10 * time.Second),
	}
	def.AddAbState(ta)

	dmg = ApplyLastDmgRatioByDef(def, dmg, now)
	if dmg != 240 {
		t.Fatalf("LastDmgRatioByDef = %d, want 240 (300 * 800 / 1000)", dmg)
	}
	if ta.Level != 2 {
		t.Fatalf("TimeAttack Level = %d, want 2 after hit", ta.Level)
	}
	remain := ta.ExpiresAt.Sub(now)
	if remain < 4500*time.Millisecond || remain > 5500*time.Millisecond {
		t.Fatalf("TimeAttack accelerated remain = %v, want ~5s", remain)
	}
}

func TestFase29F2_DamageMinus_Melee_Range_RangeOver(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()

	def, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "DmgMinusDef", 1000, 1000)
	atkNear, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "AtkNear", 1080, 1000) // dist 80 <= 150
	atkFar, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "AtkFar", 1400, 1000)   // dist 400 > 150

	// Caso A: SAA_MELEE (117) + SAA_DMGDOWNRATE (115) = 300 permille (30% reducción en melee)
	stMelee := &ActiveAbState{ID: 440}
	applySubAbStateActions(stMelee, [4]SubAbStateAction{
		{Index: SAA_MELEE, Arg: 1},
		{Index: SAA_DMGDOWNRATE, Arg: 300},
	}, def.MaxHP)
	def.AddAbState(stMelee)
	def.RecalculateAbStateStats()
	if def.AbDmgDownRate != 0 {
		t.Fatalf("conditional Melee DmgDownRate should not leak into unconditional AbDmgDownRate, got %d", def.AbDmgDownRate)
	}

	if got := ApplyDamageMinusByRange(atkNear, def, 1000); got != 700 {
		t.Fatalf("SAA_MELEE vs near attacker = %d, want 700", got)
	}
	if got := ApplyDamageMinusByRange(atkFar, def, 1000); got != 1000 {
		t.Fatalf("SAA_MELEE vs far attacker = %d, want 1000 (unchanged)", got)
	}
	def.RemoveAbState(440)

	// Caso B: SAA_RANGE (118) + SAA_DMGDOWNRATE (115) = 400 permille (40% reducción a distancia)
	stRange := &ActiveAbState{ID: 441}
	applySubAbStateActions(stRange, [4]SubAbStateAction{
		{Index: SAA_RANGE, Arg: 1},
		{Index: SAA_DMGDOWNRATE, Arg: 400},
	}, def.MaxHP)
	def.AddAbState(stRange)
	if got := ApplyDamageMinusByRange(atkNear, def, 1000); got != 1000 {
		t.Fatalf("SAA_RANGE vs near attacker = %d, want 1000", got)
	}
	if got := ApplyDamageMinusByRange(atkFar, def, 1000); got != 600 {
		t.Fatalf("SAA_RANGE vs far attacker = %d, want 600", got)
	}
	def.RemoveAbState(441)

	// Caso C: SAA_RANGEOVER (120) = 250 + SAA_DMGDOWNRATE (115) = 500 permille en atacante (0x004095F0)
	stOver := &ActiveAbState{ID: 442, IsDamageMinusAtk: true}
	applySubAbStateActions(stOver, [4]SubAbStateAction{
		{Index: SAA_RANGEOVER, Arg: 250},
		{Index: SAA_DMGDOWNRATE, Arg: 500},
	}, atkFar.MaxHP)
	atkFar.AddAbState(stOver)
	if got := ApplyDamageMinusByRange(atkFar, def, 1000); got != 500 {
		t.Fatalf("SAA_RANGEOVER(250) at dist 400 = %d, want 500", got)
	}
}

func TestFase29F2_CastDelay_DelCastTime_IgnoreCoolTime_UseSPDown_OneUseSilence(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	p, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "CasterActors", 1000, 1000)

	// 1. CastDelay (0x004072B0)
	p.AddAbState(&ActiveAbState{ID: 450, CastTimeModMs: 500, CastDelayMs: 250})
	p.RecalculateAbStateStats()
	if got := GetCastDelayMs(p); got != 750 {
		t.Fatalf("GetCastDelayMs = %d, want 750", got)
	}

	// 2. DelCastTime (0x004024D0): anula castTime y se consume inmediatamente
	p.AddAbState(&ActiveAbState{ID: 451, DelCastTime: true})
	p.RecalculateAbStateStats()
	castMs := 2000
	if !ConsumeDelCastTime(zMap, p, &castMs) || castMs != 0 {
		t.Fatalf("ConsumeDelCastTime failed: castMs=%d", castMs)
	}
	if p.HasAbState(451) || p.AbDelCastTime {
		t.Fatalf("DelCastTime should be consumed and removed after 1 use")
	}

	// 3. IgnoreCoolTime (0x00500380)
	p.AddAbState(&ActiveAbState{ID: 452, IgnoreCoolTime: true})
	p.RecalculateAbStateStats()
	if !HasIgnoreCoolTime(p) {
		t.Fatalf("HasIgnoreCoolTime should be true")
	}

	// 4. UseSPDown (0x004021D0, SAA_USESPDOWN=100)
	stSP := &ActiveAbState{ID: 453}
	applySubAbStateActions(stSP, [4]SubAbStateAction{{Index: SAA_USESPDOWN, Arg: 250}}, p.MaxHP)
	p.AddAbState(stSP)
	p.RecalculateAbStateStats()
	if got := ApplyUseSPDown(p, 200); got != 150 {
		t.Fatalf("ApplyUseSPDown(200, 250‰) = %d, want 150", got)
	}

	// 5. OneUseSilence (SubAbnormalStateActorSilencetoone): bloquea 1 skill y se remueve
	p.AddAbState(&ActiveAbState{ID: 454, IsOneUseSilence: true})
	if !CheckAndConsumeSilence(zMap, p) {
		t.Fatalf("1st CheckAndConsumeSilence should block skill")
	}
	if p.HasAbState(454) {
		t.Fatalf("OneUseSilence should be removed after blocking 1 skill")
	}
	if CheckAndConsumeSilence(zMap, p) {
		t.Fatalf("2nd CheckAndConsumeSilence should pass once OneUseSilence was consumed")
	}
}

func TestFase29F2_Fear_Captivate_CannotTarget_Knockback_MonsterStick(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()

	caster, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "CCMaster", 1000, 1000)
	target, _, drainTarget := newFase29DTestPlayerAndClient(t, h, zMap, "CCVictim", 1100, 1000)

	// 1. Fear (SAA_FEAR=38): bloquea acciones voluntarias y desplaza automáticamente con 0x2049
	stFear := &ActiveAbState{ID: 460, ExpiresAt: time.Now().Add(5 * time.Second)}
	applySubAbStateActions(stFear, [4]SubAbStateAction{{Index: SAA_FEAR, Arg: 1}}, target.MaxHP)
	target.AddAbState(stFear)
	if target.CanMove() || target.CanAttack() || target.CanCast() {
		t.Fatalf("feared player must not be able to move/attack/cast voluntarily")
	}
	_ = drainTarget()
	oldX, oldY := target.GetPosition()
	if !TickFearForcedMovement(zMap, target, time.Now()) {
		t.Fatalf("TickFearForcedMovement should move feared player")
	}
	newX, newY := target.GetPosition()
	if newX == oldX && newY == oldY {
		t.Fatalf("feared player position did not change (%d,%d)", newX, newY)
	}
	foundReinforce := false
	for _, p := range drainTarget() {
		if p.OpCode == protocol.PROTO_NC_ACT_REINFORCE_RUN_CMD && len(p.Payload) == 8 {
			foundReinforce = true
		}
	}
	if !foundReinforce {
		t.Fatalf("expected PROTO_NC_ACT_REINFORCE_RUN_CMD (0x2049, 8B) on Fear forced move")
	}
	target.RemoveAbState(460)

	// 2. Captivate (Mesmerize): bloquea todo y se rompe inmediatamente al recibir daño
	target.AddAbState(&ActiveAbState{ID: 461, IsCaptivate: true, ExpiresAt: time.Now().Add(10 * time.Second)})
	if target.CanMove() || target.CanAttack() || target.CanCast() {
		t.Fatalf("captivated player must not move/attack/cast")
	}
	if !BreakCaptivateOnDamage(zMap, target) {
		t.Fatalf("BreakCaptivateOnDamage should return true when breaking Captivate")
	}
	if target.HasAbState(461) || !target.CanMove() {
		t.Fatalf("Captivate must be removed immediately on damage")
	}

	// 3. CannotTarget
	target.AddAbState(&ActiveAbState{ID: 462, IsCannotTarget: true})
	if !IsEntityCannotTarget(target) {
		t.Fatalf("IsEntityCannotTarget should be true")
	}
	target.RemoveAbState(462)

	// 4. Knockback SAA_AWAY (49): empuja en dirección opuesta al caster (+X) y emite 0x2049
	if target.Char != nil {
		target.Char.XPos, target.Char.YPos = 1100, 1000
	}
	_ = drainTarget()
	kx, ky, moved := ApplyKnockbackAway(zMap, caster, target, 120)
	if !moved || kx != 1220 || ky != 1000 {
		t.Fatalf("ApplyKnockbackAway = (%d,%d, moved=%v), want (1220,1000, true)", kx, ky, moved)
	}
	foundKB := false
	for _, p := range drainTarget() {
		if p.OpCode == protocol.PROTO_NC_ACT_REINFORCE_RUN_CMD && len(p.Payload) == 8 {
			gotX := int32(binary.LittleEndian.Uint32(p.Payload[0:4]))
			gotY := int32(binary.LittleEndian.Uint32(p.Payload[4:8]))
			if gotX == 1220 && gotY == 1000 {
				foundKB = true
			}
		}
	}
	if !foundKB {
		t.Fatalf("expected 0x2049 with (1220,1000) on SAA_AWAY knockback")
	}

	// 5. MonsterStick (SAA_MONSTERSTICK=104): fija TargetHandle del mob al caster
	mob := &ZoneMonster{
		Handle:       3500,
		MobID:        100,
		CurHP:        500,
		MaxHP:        500,
		TargetHandle: target.MapObjectID,
		Aggro:        map[uint16]int{target.MapObjectID: 900},
	}
	if !ApplyMonsterStick(mob, caster.MapObjectID) {
		t.Fatalf("ApplyMonsterStick should return true")
	}
	if mob.TargetHandle != caster.MapObjectID || mob.Aggro[caster.MapObjectID] <= 900 {
		t.Fatalf("MonsterStick failed: target=%d aggro=%d", mob.TargetHandle, mob.Aggro[caster.MapObjectID])
	}
}

func TestFase29F2_MetaAbilityVsMetaSkin_MaxHPClamp_ReleaseAction_DispelActor(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	p, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "MiscActors", 1000, 1000)

	// 1. Separación SAA_METAABILITY (58) vs SAA_METASKIN (59)
	stAbility := &ActiveAbState{ID: 470}
	applySubAbStateActions(stAbility, [4]SubAbStateAction{{Index: SAA_METAABILITY, Arg: 77}}, p.MaxHP)
	if stAbility.MetaAbilityID != 77 || stAbility.MetaSkinID != 0 || stAbility.PolymorphID != 0 {
		t.Fatalf("SAA_METAABILITY should not set PolymorphID/MetaSkinID: ability=%d skin=%d poly=%d",
			stAbility.MetaAbilityID, stAbility.MetaSkinID, stAbility.PolymorphID)
	}
	stSkin := &ActiveAbState{ID: 471}
	applySubAbStateActions(stSkin, [4]SubAbStateAction{{Index: SAA_METASKIN, Arg: 88}}, p.MaxHP)
	if stSkin.MetaSkinID != 88 || stSkin.PolymorphID != 88 || stSkin.MetaAbilityID != 0 {
		t.Fatalf("SAA_METASKIN should set MetaSkinID & PolymorphID: ability=%d skin=%d poly=%d",
			stSkin.MetaAbilityID, stSkin.MetaSkinID, stSkin.PolymorphID)
	}

	// 2. SubAbnormalStateMaxHP: recortar CurHP al expirar buff de MaxHP
	p.MaxHP = 1000
	p.Char.CurHP = 1400
	if !ClampPlayerHPToEffectiveMax(p) || p.Char.CurHP != 1000 {
		t.Fatalf("ClampPlayerHPToEffectiveMax failed: CurHP=%d, want 1000", p.Char.CurHP)
	}

	// 3. SAA_RELESEACTION (62)
	p.IsAutoAttacking = true
	p.State = 6 // Sit
	ApplyReleaseAction(p)
	if p.IsAutoAttacking || p.State != 1 {
		t.Fatalf("ApplyReleaseAction failed: auto=%v state=%d", p.IsAutoAttacking, p.State)
	}

	// 4. SubAbnormalStateActorDispel: remueve 1 debuff por tick
	p.AddAbState(&ActiveAbState{ID: 472, IsDebuff: true, IsBuff: false})
	disp := &ActiveAbState{ID: 473, IsDispelActor: true, DotInterval: time.Second}
	p.AddAbState(disp)
	if !ProcessDispelActorTick(zMap, p, disp, time.Now()) {
		t.Fatalf("ProcessDispelActorTick should dispel 1 debuff")
	}
	if p.HasAbState(472) {
		t.Fatalf("debuff 472 should have been dispelled")
	}
}
