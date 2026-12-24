package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func makeFase29F1HandlerAndMap() (*Handler, *ZoneMap) {
	h := &Handler{
		players: make(map[*network.Client]*ZonePlayer),
	}
	zMap := NewZoneMap(1, "Rou", "Roumen")
	zMap.handler = h
	return h, zMap
}

func TestFase29F1_ReflectDamage_0x245B(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()

	defender, _, drainDef := newFase29DTestPlayerAndClient(t, h, zMap, "DefReflect", 1000, 1000)
	attacker, _, drainAtk := newFase29DTestPlayerAndClient(t, h, zMap, "AtkReflect", 1020, 1000)

	// Aplicar SAA_REFLECTDAMAGE (61) = 250 permille (25%)
	st := &ActiveAbState{
		ID:        310,
		Name:      "StaReflect",
		ExpiresAt: time.Now().Add(30 * time.Second),
		IsBuff:    true,
	}
	applySubAbStateActions(st, [4]SubAbStateAction{{Index: SAA_REFLECTDAMAGE, Arg: 250}}, defender.MaxHP)
	defender.AddAbState(st)
	defender.RecalculateAbStateStats()
	if defender.AbReflectRate != 250 {
		t.Fatalf("AbReflectRate = %d, want 250", defender.AbReflectRate)
	}

	_ = drainDef()
	_ = drainAtk()

	attacker.Char.CurHP = 500
	refDmg := ApplyReflectionDamage(zMap, defender, attacker, 400)
	if refDmg != 100 {
		t.Fatalf("reflected damage = %d, want 100 (400 * 250 / 1000)", refDmg)
	}
	if attacker.Char.CurHP != 400 {
		t.Fatalf("attacker CurHP = %d, want 400", attacker.Char.CurHP)
	}

	// Verificar wire packet PROTO_NC_BAT_REFLECTIONDAMAGE_CMD (0x245B, 14 bytes exactos)
	pkts := drainDef()
	var found *fase29DPacket
	for i := range pkts {
		if pkts[i].OpCode == protocol.PROTO_NC_BAT_REFLECTIONDAMAGE_CMD {
			found = &pkts[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected PROTO_NC_BAT_REFLECTIONDAMAGE_CMD (0x245B), not received")
	}
	if len(found.Payload) != 14 {
		t.Fatalf("0x245B payload len = %d, want 14", len(found.Payload))
	}
	gotAb := binary.LittleEndian.Uint16(found.Payload[0:2])
	gotRefObj := binary.LittleEndian.Uint16(found.Payload[2:4])
	gotTgtObj := binary.LittleEndian.Uint16(found.Payload[4:6])
	gotRestHP := binary.LittleEndian.Uint32(found.Payload[6:10])
	gotDmg := binary.LittleEndian.Uint16(found.Payload[10:12])
	if gotAb != 310 || gotRefObj != defender.MapObjectID || gotTgtObj != attacker.MapObjectID || gotRestHP != 400 || gotDmg != 100 {
		t.Fatalf("0x245B fields mismatch: ab=%d refObj=%d tgtObj=%d restHP=%d dmg=%d",
			gotAb, gotRefObj, gotTgtObj, gotRestHP, gotDmg)
	}

	// Reflejo contra monstruo también daña al monstruo y emite 0x245B
	mob := &ZoneMonster{
		Handle: 2001,
		MobID:  100,
		CurHP:  800,
		MaxHP:  800,
		X:      1030,
		Y:      1000,
	}
	zMap.AddMonster(mob)
	_ = drainDef()
	mobRef := ApplyReflectionDamage(zMap, defender, mob, 400)
	if mobRef != 100 || mob.CurHP != 700 {
		t.Fatalf("mob reflect: dmg=%d curHP=%d, want 100 / 700", mobRef, mob.CurHP)
	}
}

func TestFase29F1_ManaShield_0x00407400(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	p, _, drain := newFase29DTestPlayerAndClient(t, h, zMap, "MageManaShield", 1000, 1000)
	p.Char.CurSP = 300
	p.MaxSP = 500

	st := &ActiveAbState{
		ID:        501,
		Name:      "StaRingShield",
		StateType: SubAbTypeManaShield,
		ExpiresAt: time.Now().Add(30 * time.Second),
		IsBuff:    true,
	}
	applySubAbStateActions(st, [4]SubAbStateAction{}, p.MaxHP)
	if !st.IsManaShield {
		t.Fatalf("SubAbTypeManaShield (17) must set IsManaShield=true")
	}
	p.AddAbState(st)
	_ = drain()

	// Golpe 1: 200 dmg < 300 SP -> absorbe todo, SP queda en 100, escudo sigue activo y emite 0x240F
	rem1 := p.AbsorbDamageWithShield(zMap, 200)
	if rem1 != 0 || p.Char.CurSP != 100 || !p.HasAbState(501) {
		t.Fatalf("hit 1: rem=%d curSP=%d active=%v, want 0 / 100 / true", rem1, p.Char.CurSP, p.HasAbState(501))
	}
	pkts1 := drain()
	foundSP := false
	for _, pk := range pkts1 {
		if pk.OpCode == protocol.PROTO_NC_BAT_SPCHANGE_CMD && len(pk.Payload) == 4 {
			if binary.LittleEndian.Uint32(pk.Payload) == 100 {
				foundSP = true
			}
		}
	}
	if !foundSP {
		t.Fatalf("expected PROTO_NC_BAT_SPCHANGE_CMD(100) after ManaShield drain")
	}

	// Golpe 2: 250 dmg >= 100 SP -> absorbe 100 SP, deja 150 dmg, SP=0, ManaShield se rompe
	rem2 := p.AbsorbDamageWithShield(zMap, 250)
	if rem2 != 150 || p.Char.CurSP != 0 || p.HasAbState(501) {
		t.Fatalf("hit 2: rem=%d curSP=%d active=%v, want 150 / 0 / false", rem2, p.Char.CurSP, p.HasAbState(501))
	}
}

func TestFase29F1_Shield_ShieldHPRate_RestCount_IgnoreHits(t *testing.T) {
	_, zMap := makeFase29F1HandlerAndMap()
	p := makeFase29ETestPlayer(1, 101, "ShieldTester", 1000, 1000)
	p.MaxHP = 2000

	// 1. SubAbnormalStateActorShield (0x00407370, SAA_SHIELDAMOUNT=17)
	stShield := &ActiveAbState{ID: 10, Name: "StaDivineShield", StateType: SubAbTypeShield, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stShield, [4]SubAbStateAction{{Index: SAA_SHIELDAMOUNT, Arg: 500}}, p.MaxHP)
	p.AddAbState(stShield)
	if rem := p.AbsorbDamageWithShield(zMap, 200); rem != 0 || stShield.ShieldHP != 300 || !p.HasAbState(10) {
		t.Fatalf("Shield hit1: rem=%d left=%d active=%v", rem, stShield.ShieldHP, p.HasAbState(10))
	}
	// Exacto según ASM 0x004073B7 (jg): cuando shield == dmg, se agota y expira
	if rem := p.AbsorbDamageWithShield(zMap, 300); rem != 0 || p.HasAbState(10) {
		t.Fatalf("Shield exact break: rem=%d active=%v, want 0 / false", rem, p.HasAbState(10))
	}

	// 2. SubAbnormalStateActorShieldHPRate (0x00402390, SAA_SHIELDRATE=112 + RestCountHPRate)
	stHPRate := &ActiveAbState{ID: 11, Name: "StaLightTouch", StateType: SubAbTypeShieldHPRate, ElementKind: ASE_RestCountHPRate, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stHPRate, [4]SubAbStateAction{{Index: SAA_SHIELDRATE, Arg: 250}, {Index: SAA_COUNT, Arg: 2}}, p.MaxHP)
	if stHPRate.ShieldHP != 500 {
		t.Fatalf("ShieldHPRate init = %d, want 500 (2000 * 250 / 1000)", stHPRate.ShieldHP)
	}
	p.AddAbState(stHPRate)
	if rem := p.AbsorbDamageWithShield(zMap, 300); rem != 0 || stHPRate.ShieldHP != 200 || stHPRate.RestCount != 1 {
		t.Fatalf("ShieldHPRate hit1: rem=%d shield=%d rest=%d", rem, stHPRate.ShieldHP, stHPRate.RestCount)
	}
	if rem := p.AbsorbDamageWithShield(zMap, 350); rem != 150 || p.HasAbState(11) {
		t.Fatalf("ShieldHPRate hit2: rem=%d active=%v, want 150 / false", rem, p.HasAbState(11))
	}

	// 3. AbnormalStateRestCount genérico (SAA_COUNT=41, sin restricción de rango) + SubStaBuckler (Type=59 RangeIntercept > 300)
	stRest := &ActiveAbState{ID: 12, Name: "StaCountGuard", ElementKind: ASE_RestCount, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stRest, [4]SubAbStateAction{{Index: SAA_COUNT, Arg: 2}}, p.MaxHP)
	p.AddAbState(stRest)
	if rem := p.AbsorbDamageWithShield(zMap, 999); rem != 0 || stRest.RestCount != 1 || !p.HasAbState(12) {
		t.Fatalf("RestCount hit1: rem=%d count=%d active=%v", rem, stRest.RestCount, p.HasAbState(12))
	}
	if rem := p.AbsorbDamageWithShield(zMap, 999); rem != 0 || p.HasAbState(12) {
		t.Fatalf("RestCount hit2: rem=%d active=%v, want 0 / false", rem, p.HasAbState(12))
	}
	// SubStaBuckler (Type=59 = SubAbTypeRangeIntercept): NO absorbe melee, sí intercepta ataques > 300 vía ApplyRangeIntercept
	stBuckler := &ActiveAbState{ID: 14, Name: "StaBuckler", StateType: SubAbTypeRangeIntercept, ElementKind: ASE_RestCount, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stBuckler, [4]SubAbStateAction{{Index: SAA_COUNT, Arg: 2}}, p.MaxHP)
	if !stBuckler.IsRangeIntercept {
		t.Fatalf("SubStaBuckler (Type=59) must auto-enable IsRangeIntercept=true")
	}
	p.AddAbState(stBuckler)
	if rem := p.AbsorbDamageWithShield(zMap, 500); rem != 500 || stBuckler.RestCount != 2 {
		t.Fatalf("SubStaBuckler must NOT be consumed by melee AbsorbDamageWithShield: rem=%d count=%d", rem, stBuckler.RestCount)
	}
	p.RemoveAbState(14)

	// 4. SAA_IGNOREHITS (122, SubStaSpellProtect)
	stIgn := &ActiveAbState{ID: 13, Name: "StaSpellProtect", StateType: SubAbTypeSpellProtect, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stIgn, [4]SubAbStateAction{{Index: SAA_IGNOREHITS, Arg: 2}}, p.MaxHP)
	p.AddAbState(stIgn)
	if rem := p.AbsorbDamageWithShield(zMap, 500); rem != 0 || stIgn.ShieldHits != 1 {
		t.Fatalf("IgnoreHits hit1: rem=%d hits=%d", rem, stIgn.ShieldHits)
	}
	if rem := p.AbsorbDamageWithShield(zMap, 500); rem != 0 || p.HasAbState(13) {
		t.Fatalf("IgnoreHits hit2: rem=%d active=%v, want 0 / false", rem, p.HasAbState(13))
	}
}

func TestFase29F1_ScaledDoTs_PlayerAndMob(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	p, _, drain := newFase29DTestPlayerAndClient(t, h, zMap, "DotTarget", 1000, 1000)
	p.MaxHP = 2000
	p.Char.CurHP = 1500

	// 1. SAA_DOTWCRATE (96) + SAA_DOTRATE (48) + SAA_ADDPOISONDMG (70) + SAA_DOTDMGDOWNRATE (111)
	stWC := &ActiveAbState{
		ID:        201,
		Name:      "StaPoisonWC",
		StateType: SubAbTypePoison,
		CasterWC:  400,
		ExpiresAt: time.Now().Add(time.Minute),
	}
	applySubAbStateActions(stWC, [4]SubAbStateAction{
		{Index: SAA_TICK, Arg: 1000},
		{Index: SAA_DOTWCRATE, Arg: 250}, // 400 * 250 / 1000 = 100
		{Index: SAA_DOTRATE, Arg: 200},   // +20% -> 120
	}, p.MaxHP)
	// Modificadores en el objetivo: +30 poison, -10 all, 500 permille DotDamageDown
	stMod := &ActiveAbState{ID: 202, Name: "StaDotMod", ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stMod, [4]SubAbStateAction{
		{Index: SAA_ADDPOISONDMG, Arg: 30},
		{Index: SAA_SUBTRACTALLDOTDMG, Arg: 10},
		{Index: SAA_DOTDMGDOWNRATE, Arg: 500},
	}, p.MaxHP)
	p.AddAbState(stWC)
	p.AddAbState(stMod)

	// (120 + 30 - 10) = 140; DotDamageDown 500 permille -> 70
	gotWC := ComputeDotTickDamage(stWC, p.MaxHP, p.Char.CurHP, p.ActiveStates)
	if gotWC != 70 {
		t.Fatalf("DOTWCRATE + mods + DOTDMGDOWNRATE = %d, want 70", gotWC)
	}

	// 2. SAA_DOTMARATE (98) + SAA_MAXHPRATEDAMAGE (57) + SAA_HPRATEDAMAGE (106)
	stMA := &ActiveAbState{
		ID:        203,
		Name:      "StaBloodMA",
		StateType: SubAbTypeBlooding,
		CasterMA:  500,
		ExpiresAt: time.Now().Add(time.Minute),
	}
	applySubAbStateActions(stMA, [4]SubAbStateAction{
		{Index: SAA_DOTMARATE, Arg: 300},      // 500 * 300 / 1000 = 150
		{Index: SAA_MAXHPRATEDAMAGE, Arg: 50}, // 2000 * 50 / 1000 = 100
		{Index: SAA_HPRATEDAMAGE, Arg: 100},   // 1500 * 100 / 1000 = 150
	}, p.MaxHP)
	// Total base = 400; sin DotDamageDown
	gotMA := ComputeDotTickDamage(stMA, p.MaxHP, p.Char.CurHP, map[uint16]*ActiveAbState{203: stMA})
	if gotMA != 400 {
		t.Fatalf("DOTMARATE+MAXHPRATE+HPRATE = %d, want 400", gotMA)
	}

	// 3. SAA_DOTDMGDOWNRATE >= 1000 -> 0 (paridad exacta ASM 0x00402499)
	if gotZero := ApplyDotDamageDown(500, 1000); gotZero != 0 {
		t.Fatalf("ApplyDotDamageDown(500, 1000) = %d, want 0", gotZero)
	}

	// 4. DoT escalado en monstruo emite PROTO_NC_BAT_DOTDAMAGE_CMD (0x243C, 13 bytes)
	mob := &ZoneMonster{
		Handle: 3001,
		MobID:  101,
		CurHP:  1000,
		MaxHP:  1000,
		X:      1010,
		Y:      1000,
		ActiveStates: map[uint16]*ActiveAbState{
			205: {
				ID:          205,
				Name:        "StaMobDotMA",
				StateType:   SubAbTypeDisease,
				CasterMA:    600,
				DotMARate:   250, // 150 dmg/tick
				DotInterval: time.Second,
				ExpiresAt:   time.Now().Add(time.Minute),
			},
		},
	}
	zMap.AddMonster(mob)
	_ = drain()
	zMap.TickMonsters1s(time.Now())
	if mob.CurHP != 850 {
		t.Fatalf("mob CurHP after DOTMARATE tick = %d, want 850", mob.CurHP)
	}
	pkts := drain()
	foundDot := false
	for _, pk := range pkts {
		if pk.OpCode == protocol.PROTO_NC_BAT_DOTDAMAGE_CMD && len(pk.Payload) == 13 {
			obj := binary.LittleEndian.Uint16(pk.Payload[0:2])
			rest := binary.LittleEndian.Uint32(pk.Payload[2:6])
			dmg := binary.LittleEndian.Uint16(pk.Payload[6:8])
			abID := binary.LittleEndian.Uint16(pk.Payload[8:10])
			if obj == mob.Handle && rest == 850 && dmg == 150 && abID == 205 {
				foundDot = true
			}
		}
	}
	if !foundDot {
		t.Fatalf("expected PROTO_NC_BAT_DOTDAMAGE_CMD (0x243C, 13B) for monster DoT tick")
	}
}

func TestFase29F1_HoTs_SPHeal_HPSPHeal_HealAmountMinus(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	p, _, drain := newFase29DTestPlayerAndClient(t, h, zMap, "HotTester", 1000, 1000)
	p.MaxHP = 1000
	p.MaxSP = 500
	p.Char.CurHP = 600
	p.Char.CurSP = 200

	// 1. SPHeal (Type=41) cura SP y emite PROTO_NC_BAT_SPCHANGE_CMD (0x240F)
	stSP := &ActiveAbState{ID: 301, Name: "StaConSP", StateType: SubAbTypeSPHeal, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stSP, [4]SubAbStateAction{{Index: SAA_TICK, Arg: 1000}, {Index: SAA_CONHEAL, Arg: 80}}, p.MaxHP)
	_ = drain()
	hpChg, spChg, _ := ProcessPlayerDotHotTick(zMap, p, stSP, time.Now())
	if hpChg || !spChg || p.Char.CurHP != 600 || p.Char.CurSP != 280 {
		t.Fatalf("SPHeal tick: hpChg=%v spChg=%v HP=%d SP=%d", hpChg, spChg, p.Char.CurHP, p.Char.CurSP)
	}
	pkts := drain()
	sawSP := false
	for _, pk := range pkts {
		if pk.OpCode == protocol.PROTO_NC_BAT_SPCHANGE_CMD && len(pk.Payload) == 4 && binary.LittleEndian.Uint32(pk.Payload) == 280 {
			sawSP = true
		}
	}
	if !sawSP {
		t.Fatalf("expected PROTO_NC_BAT_SPCHANGE_CMD(280) on SPHeal tick")
	}

	// 2. HPSPHeal (Type=66) + SAA_HEALAMOUNTMINUS (82) reduce curación en 25
	stMinus := &ActiveAbState{ID: 302, Name: "StaHealDebuff", ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stMinus, [4]SubAbStateAction{{Index: SAA_HEALAMOUNTMINUS, Arg: 25}}, p.MaxHP)
	p.AddAbState(stMinus)
	p.RecalculateAbStateStats()
	if p.AbHealAmountMod != -25 {
		t.Fatalf("AbHealAmountMod = %d, want -25", p.AbHealAmountMod)
	}

	stHPSP := &ActiveAbState{ID: 303, Name: "StaSoleFire", StateType: SubAbTypeHPSPHeal, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stHPSP, [4]SubAbStateAction{{Index: SAA_TICK, Arg: 1000}, {Index: SAA_CONHEAL, Arg: 100}}, p.MaxHP)
	hpChg, spChg, _ = ProcessPlayerDotHotTick(zMap, p, stHPSP, time.Now())
	if !hpChg || !spChg || p.Char.CurHP != 675 || p.Char.CurSP != 355 {
		t.Fatalf("HPSPHeal with -25 mod: HP=%d SP=%d, want 675 / 355", p.Char.CurHP, p.Char.CurSP)
	}
}

func TestFase29F1_Hide_HideDamage_Detect(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	rogue, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "RogueHide", 1000, 1000)
	enemy, _, drainEnemy := newFase29DTestPlayerAndClient(t, h, zMap, "EnemyViewer", 1050, 1000)

	// Aplicar Hide (SAA_HIDEENEMY=65 / Type=60)
	stHide := &ActiveAbState{ID: 401, Name: "StaHide", StateType: SubAbTypeHide, ElementKind: ASE_Hide, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stHide, [4]SubAbStateAction{{Index: SAA_HIDEENEMY, Arg: 1}}, rogue.MaxHP)
	rogue.AddAbState(stHide)

	if !rogue.IsHidden() {
		t.Fatalf("rogue.IsHidden() = false, want true")
	}
	if CanSeeHiddenPlayer(enemy, rogue) {
		t.Fatalf("enemy without SAA_SCANENEMYUSER must not see hidden rogue")
	}

	_ = drainEnemy()
	BroadcastHideToEnemies(zMap, rogue)
	pkts := drainEnemy()
	sawDelete := false
	for _, pk := range pkts {
		if pk.OpCode == protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD && len(pk.Payload) == 2 {
			if binary.LittleEndian.Uint16(pk.Payload) == rogue.MapObjectID {
				sawDelete = true
			}
		}
	}
	if !sawDelete {
		t.Fatalf("expected PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E) broadcast to enemy when entering Hide")
	}

	// SAA_SCANENEMYUSER (63) permite ver al jugador en sigilo y RevealHiddenPlayersInRange lo revela
	stScan := &ActiveAbState{ID: 402, Name: "StaDetect", ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stScan, [4]SubAbStateAction{{Index: SAA_SCANENEMYUSER, Arg: 1}}, enemy.MaxHP)
	enemy.AddAbState(stScan)
	if !CanSeeHiddenPlayer(enemy, rogue) {
		t.Fatalf("viewer with SAA_SCANENEMYUSER must see hidden rogue")
	}
	if rev := RevealHiddenPlayersInRange(zMap, enemy, 400); rev != 1 || rogue.IsHidden() {
		t.Fatalf("RevealHiddenPlayersInRange: rev=%d stillHidden=%v, want 1 / false", rev, rogue.IsHidden())
	}

	// SubAbnormalStateActorHideDamage::sasa_Act_AttackCount (0x00408EF0, Type=106)
	stHideDmg := &ActiveAbState{ID: 403, Name: "StaHideWC", StateType: SubAbTypeHideDamage, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stHideDmg, [4]SubAbStateAction{{Index: SAA_DAMAGERATE, Arg: 2000}}, rogue.MaxHP)
	rogue.AddAbState(stHideDmg)
	if bonus := ConsumeHideDamageAttackCount(zMap, rogue); bonus != 2000 || rogue.HasAbState(403) {
		t.Fatalf("HideDamage first hit: bonus=%d active=%v, want 2000 / false", bonus, rogue.HasAbState(403))
	}
}

func TestFase29F1_MinHPFloor_NormalDmgDown_DropRate(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	p, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "MinHPTester", 1000, 1000)
	p.Char.CurHP = 50

	// 1. SubAbnormalStateActorMinHP (0x004024F0, SAA_MINHP=114) impide morir por DoT y por PvP
	stMin := &ActiveAbState{ID: 501, Name: "StaMinHP", StateType: SubAbTypeMinHP, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stMin, [4]SubAbStateAction{{Index: SAA_MINHP, Arg: 10}}, p.MaxHP)
	p.AddAbState(stMin)
	p.RecalculateAbStateStats()

	// DoT letal de 500 dmg
	stDot := &ActiveAbState{ID: 502, Name: "StaLethalDot", DotDamage: 500, DotInterval: time.Second, ExpiresAt: time.Now().Add(time.Minute)}
	_, _, killed := ProcessPlayerDotHotTick(zMap, p, stDot, time.Now())
	if killed || p.Char.CurHP != 10 || p.State == 3 {
		t.Fatalf("MinHPFloor on DoT: killed=%v CurHP=%d State=%d, want false / 10 / !=3", killed, p.Char.CurHP, p.State)
	}

	// Daño PvP directo letal de 9999 dmg
	restHP, isDead := ApplyPlayerDamageWithMinHP(p, 9999)
	if isDead || restHP != 10 || p.State == 3 {
		t.Fatalf("MinHPFloor on PvP: isDead=%v restHP=%d State=%d, want false / 10 / !=3", isDead, restHP, p.State)
	}

	// 2. SubAbnormalStateActorDamageDownRate::sasa_Act_NormalDamageDown (0x004023D0, SAA_DMGDOWNRATE=115)
	if got := ApplyNormalDamageDown(1000, 300); got != 700 {
		t.Fatalf("ApplyNormalDamageDown(1000, 300) = %d, want 700", got)
	}
	if got := ApplyNormalDamageDown(1000, 1000); got != 0 {
		t.Fatalf("ApplyNormalDamageDown(1000, 1000) = %d, want 0", got)
	}

	// 3. SAA_DROPRATE (108) integrado en calcDropRateMultiplier (drops.go)
	stDrop := &ActiveAbState{ID: 503, Name: "StaDropUp", ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stDrop, [4]SubAbStateAction{{Index: SAA_DROPRATE, Arg: 250}}, p.MaxHP)
	p.AddAbState(stDrop)
	p.RecalculateAbStateStats()
	if p.AbDropRate != 250 {
		t.Fatalf("AbDropRate = %d, want 250", p.AbDropRate)
	}
	killer := &ZonePlayer{
		Char:       &database.Character{Level: 50},
		AbDropRate: p.AbDropRate,
	}
	mult := computeDropRateMultiplier(zMap, killer, 50)
	if mult != 1250 {
		t.Fatalf("calcDropRateMultiplier with AbDropRate=250: got %d, want 1250", mult)
	}
}
