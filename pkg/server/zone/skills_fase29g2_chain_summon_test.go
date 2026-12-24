package zone

import (
	"encoding/binary"
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/misc"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestFase29G2_ChainLightning_0x245E_And_DmgDownRate(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	caster, _, drainCaster := newFase29DTestPlayerAndClient(t, h, zMap, "ChainMage", 1000, 1000)
	caster.EquipMinMA = 200
	caster.EquipMaxMA = 200
	caster.Char.Level = 30

	mob1 := NewZoneMonster(5101, 100, "MobA", zMap.MapID, 1050, 1000, 0, 10, 5000, 100, 10, 10, 10, 10, 10, 10, 50)
	mob2 := NewZoneMonster(5102, 100, "MobB", zMap.MapID, 1120, 1000, 0, 10, 5000, 100, 10, 10, 10, 10, 10, 10, 50)
	mob3 := NewZoneMonster(5103, 100, "MobC", zMap.MapID, 1190, 1000, 0, 10, 5000, 100, 10, 10, 10, 10, 10, 10, 50)
	mobFar := NewZoneMonster(5104, 100, "MobFar", zMap.MapID, 2500, 2500, 0, 10, 5000, 100, 10, 10, 10, 10, 10, 10, 50)
	zMap.AddMonster(mob1)
	zMap.AddMonster(mob2)
	zMap.AddMonster(mob3)
	zMap.AddMonster(mobFar)

	chainSkill := &SkillDef{
		ID:           7701,
		InxName:      "ChainLightning01",
		EffectType:   SE_LIGHTNINGDAMAGE,
		SkillHitType: SHT_ALWAYHIT,
		MinMA:        100,
		MaxMA:        100,
		Specials: [5]SkillSpecialEntry{
			{Index: SS_RANDOMTARGETNUMBER, Value: 3},
			{Index: SS_NEXTTARGETAREA, Value: 150},
			{Index: SS_DMGDOWNRATE, Value: 200},    // -20% por salto
			{Index: SS_MAXDMGDOWNRATE, Value: 300}, // tope -30%
			{Index: SS_SHOTSPEED, Value: 150},
		},
	}

	// Verificar reducción progresiva y tope MAXDMGDOWNRATE
	if m0 := CalcChainJumpDmgMultiplier(chainSkill, 1000, 0); m0 != 1000 {
		t.Fatalf("jump 0 mult = %d, want 1000", m0)
	}
	if m1 := CalcChainJumpDmgMultiplier(chainSkill, 1000, 1); m1 != 800 {
		t.Fatalf("jump 1 mult = %d, want 800", m1)
	}
	if m2 := CalcChainJumpDmgMultiplier(chainSkill, 1000, 2); m2 != 700 {
		t.Fatalf("jump 2 mult = %d, want 700 (capped by SS_MAXDMGDOWNRATE=300)", m2)
	}

	_ = drainCaster()
	hits, _ := h.ExecuteChainLightningSkill(caster, mob1, chainSkill, 42, 0, 0, 1000, func(n int) int { return 0 })
	if len(hits) != 3 {
		t.Fatalf("chain hits = %d, want 3 (mobFar out of SS_NEXTTARGETAREA)", len(hits))
	}
	if mobFar.CurHP != 5000 {
		t.Fatalf("mobFar should not be hit, CurHP=%d", mobFar.CurHP)
	}
	if hits[0].Damage <= hits[1].Damage || hits[1].Damage <= hits[2].Damage {
		t.Fatalf("expected decreasing damage across chain jumps: jump0=%d jump1=%d jump2=%d",
			hits[0].Damage, hits[1].Damage, hits[2].Damage)
	}

	// Verificar 3 paquetes PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD (0x245E, 8B payload)
	pkts := drainCaster()
	var wavePkts []fase29DPacket
	for _, p := range pkts {
		if p.OpCode == protocol.PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD {
			wavePkts = append(wavePkts, p)
		}
	}
	if len(wavePkts) != 3 {
		t.Fatalf("expected 3 PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD (0x245E) packets, got %d", len(wavePkts))
	}
	for i, wp := range wavePkts {
		if len(wp.Payload) != 8 {
			t.Fatalf("0x245E[%d] payload len = %d, want 8", i, len(wp.Payload))
		}
		bIdx := binary.LittleEndian.Uint16(wp.Payload[0:2])
		skID := binary.LittleEndian.Uint16(wp.Payload[2:4])
		shotHnd := binary.LittleEndian.Uint16(wp.Payload[4:6])
		tgtHnd := binary.LittleEndian.Uint16(wp.Payload[6:8])
		if bIdx != 42 || skID != 7701 {
			t.Fatalf("0x245E[%d] header mismatch: bIdx=%d skID=%d", i, bIdx, skID)
		}
		if i == 0 && (shotHnd != caster.MapObjectID || tgtHnd != mob1.Handle) {
			t.Fatalf("0x245E[0] hop mismatch: shot=%d tgt=%d", shotHnd, tgtHnd)
		}
		if i > 0 && shotHnd != hits[i-1].Handle {
			t.Fatalf("0x245E[%d] chain continuity broken: shot=%d, prev=%d", i, shotHnd, hits[i-1].Handle)
		}
	}
}

func TestFase29G2_DmgShare_NotTarget_And_RandomTarget(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	caster, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "ShareCaster", 1000, 1000)

	m1 := NewZoneMonster(5201, 100, "M1", zMap.MapID, 1020, 1000, 0, 10, 1000, 100, 10, 10, 10, 10, 10, 10, 50)
	m2 := NewZoneMonster(5202, 100, "M2", zMap.MapID, 1040, 1000, 0, 10, 1000, 100, 10, 10, 10, 10, 10, 10, 50)
	m3 := NewZoneMonster(5203, 100, "M3", zMap.MapID, 1060, 1000, 0, 10, 1000, 100, 10, 10, 10, 10, 10, 10, 50)
	zMap.AddMonster(m1)
	zMap.AddMonster(m2)
	zMap.AddMonster(m3)

	shareSkill := &SkillDef{
		ID:           7702,
		Area:         400,
		TargetNumber: 3,
		Specials: [5]SkillSpecialEntry{
			{Index: SS_DMGSHARE, Value: 1},
			{Index: SS_NOTTARGET, Value: 1},
			{Index: SS_RANDOMTARGET, Value: 2},
		},
	}

	// SS_DMGSHARE: 1000 dividido entre 4 objetivos = 250
	if mult := CalcDmgShareMultiplier(shareSkill, 1000, 4); mult != 250 {
		t.Fatalf("SS_DMGSHARE mult(4) = %d, want 250", mult)
	}

	// SS_NOTTARGET: excluye objetivo primario m1
	filtered := ExcludePrimaryTarget([]GridEntity{m1, m2, m3}, m1.Handle, shareSkill)
	if len(filtered) != 2 {
		t.Fatalf("SS_NOTTARGET len = %d, want 2", len(filtered))
	}
	for _, e := range filtered {
		if e.GetHandle() == m1.Handle {
			t.Fatalf("SS_NOTTARGET should have excluded primary target %d", m1.Handle)
		}
	}

	// SS_RANDOMTARGET (alsst_SkillBlast_RandomTarget): selecciona exactamente 2 objetivos aleatorios
	picked := SelectRandomTargetsInArea(zMap, caster, 1030, 1000, shareSkill, func(n int) int { return 0 })
	if len(picked) != 2 {
		t.Fatalf("SS_RANDOMTARGET picked = %d, want 2", len(picked))
	}

	// SS_RANDOMTARGETSPOT
	sx, sy := SelectRandomTargetSpot(1000, 1000, 100, func(n int) int {
		if n == 360 {
			return 0
		}
		return 50
	})
	if sx != 1050 || sy != 1000 {
		t.Fatalf("SS_RANDOMTARGETSPOT = (%d,%d), want (1050,1000)", sx, sy)
	}
}

func TestFase29G2_TargetHPDownDmgUpRate_And_BackStab(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	caster, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "Assassin", 1000, 1000)
	caster.EquipMinWC = 150
	caster.EquipMaxWC = 150
	caster.Char.Level = 30

	// Mob mirando hacia +X (direct=0). Atacar desde (-X) = espalda (angle=180°), desde (+X) = frente (angle=0°)
	mobFull := NewZoneMonster(5301, 100, "FullHP", zMap.MapID, 1050, 1000, 0, 10, 1000, 100, 10, 10, 10, 10, 10, 10, 50)
	mobLow := NewZoneMonster(5302, 100, "LowHP", zMap.MapID, 1050, 1000, 0, 10, 1000, 100, 10, 10, 10, 10, 10, 10, 50)
	mobLow.CurHP = 200 // 80% HP faltante

	execSkill := &SkillDef{
		ID:           7703,
		EffectType:   SE_PHYSICDAMAGE,
		SkillHitType: SHT_ALWAYHIT,
		MinWC:        100,
		MaxWC:        100,
		Specials: [5]SkillSpecialEntry{
			{Index: SS_TARGETHPDOWNDMGUPRATE, Value: 1000}, // hasta +100% según HP faltante
		},
	}

	resFull := ROEEvaluate(ROEPhysicalSkill, ROEArg{
		Attacker: caster, Defender: mobFull, Skill: execSkill, AngleDeg: 0, ForceHit: true, DisableCrit: true,
	}, h.dataStore)
	resLow := ROEEvaluate(ROEPhysicalSkill, ROEArg{
		Attacker: caster, Defender: mobLow, Skill: execSkill, AngleDeg: 0, ForceHit: true, DisableCrit: true,
	}, h.dataStore)
	if resLow.Damage <= resFull.Damage {
		t.Fatalf("SS_TARGETHPDOWNDMGUPRATE should deal more damage at 20%% HP (%d) than at 100%% HP (%d)", resLow.Damage, resFull.Damage)
	}

	// BackStab (SS_EXT_BACKSTAB = 77): espalda (180°) vs frente (0°)
	backstabSkill := &SkillDef{
		ID:           7704,
		InxName:      "BackStab01",
		EffectType:   SE_PHYSICDAMAGE,
		SkillHitType: SHT_ALWAYHIT,
		MinWC:        100,
		MaxWC:        100,
		Specials: [5]SkillSpecialEntry{
			{Index: SS_EXT_BACKSTAB, Value: 500}, // +50% desde la espalda
		},
	}
	resFront := ROEEvaluate(ROEPhysicalSkill, ROEArg{
		Attacker: caster, Defender: mobFull, Skill: backstabSkill, AngleDeg: 0, ForceHit: true, DisableCrit: true,
	}, h.dataStore)
	resBack := ROEEvaluate(ROEPhysicalSkill, ROEArg{
		Attacker: caster, Defender: mobFull, Skill: backstabSkill, AngleDeg: 180, ForceHit: true, DisableCrit: true,
	}, h.dataStore)
	if resBack.Damage <= resFront.Damage {
		t.Fatalf("BackStab from behind (%d) should exceed front (%d)", resBack.Damage, resFront.Damage)
	}
}

func TestFase29G2_SetAbStateMe_DebuffTimeAdd_And_DmgCoolTimeDown(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	caster, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "BuffCaster", 1000, 1000)

	// Inicializar SkillCatalog de prueba
	h.dataStore = &DataStore{
		SkillCatalog: &SkillCatalog{
			ByID:           make(map[uint16]*SkillDef),
			ByInx:          make(map[string]*SkillDef),
			AbStateByInx:   make(map[string]*AbStateDef),
			AbStateByIndex: make(map[uint16]*AbStateDef),
		},
	}
	h.dataStore.SkillCatalog.AbStateByIndex[555] = &AbStateDef{ID: 555, InxName: "StaSelfPower", SubAbState: "StaSelfPower", DispelIndex: DA_GOOD}
	h.dataStore.SkillCatalog.AbStateByIndex[556] = &AbStateDef{ID: 556, InxName: "StaCurseTest", SubAbState: "StaCurseTest", DispelIndex: DA_CURSE}
	h.dataStore.SkillCatalog.AbStateByIndex[557] = &AbStateDef{ID: 557, InxName: "StaFireBurn", SubAbState: "StaFireBurn", DispelIndex: DA_DEBUFF}
	h.dataStore.SkillCatalog.AbStateByIndex[558] = &AbStateDef{ID: 558, InxName: "StaPoisonTest", SubAbState: "StaPoisonTest", DispelIndex: DA_POISON}

	// 1. SS_SETABSTATEME (59) + SS_ABKEEPTIME (61)
	selfSkill := &SkillDef{
		ID: 7710,
		Specials: [5]SkillSpecialEntry{
			{Index: SS_SETABSTATEME, Value: 555},
			{Index: SS_ABKEEPTIME, Value: 25000},
		},
	}
	if !h.ApplySkillSpecialSetAbStateMe(caster, selfSkill, 0) {
		t.Fatalf("ApplySkillSpecialSetAbStateMe should return true")
	}
	stSelf := caster.GetAbState(555)
	if stSelf == nil {
		t.Fatalf("expected AbState 555 on caster")
	}
	if stSelf.EnchantFrom != EF_SKILLSPECIAL {
		t.Fatalf("EnchantFrom = %d, want EF_SKILLSPECIAL (%d)", stSelf.EnchantFrom, EF_SKILLSPECIAL)
	}
	if stSelf.Duration != 25*time.Second {
		t.Fatalf("Duration = %v, want 25s (from SS_ABKEEPTIME)", stSelf.Duration)
	}

	// 2. SS_CURSETIMEADD (40), SS_FIRETIMEADD (41), SS_POSIONTIMEADD (44)
	mob := NewZoneMonster(5401, 100, "DebuffedMob", zMap.MapID, 1050, 1000, 0, 10, 2000, 100, 10, 10, 10, 10, 10, 10, 50)
	now := time.Now()
	mob.ActiveStates = map[uint16]*ActiveAbState{
		556: {ID: 556, Name: "StaCurseTest", Duration: 5 * time.Second, ExpiresAt: now.Add(5 * time.Second), IsDebuff: true},
		557: {ID: 557, Name: "StaFireBurn", Duration: 5 * time.Second, ExpiresAt: now.Add(5 * time.Second), IsDebuff: true},
		558: {ID: 558, Name: "StaPoisonTest", Duration: 5 * time.Second, ExpiresAt: now.Add(5 * time.Second), IsDebuff: true},
	}
	extSkill := &SkillDef{
		ID: 7711,
		Specials: [5]SkillSpecialEntry{
			{Index: SS_CURSETIMEADD, Value: 3000},
			{Index: SS_FIRETIMEADD, Value: 4000},
			{Index: SS_POSIONTIMEADD, Value: 5000},
		},
	}
	extended := h.ApplyDebuffTimeAddSpecials(mob, extSkill, now)
	if extended != 3 {
		t.Fatalf("ApplyDebuffTimeAddSpecials extended = %d, want 3", extended)
	}
	if mob.ActiveStates[556].Duration != 8*time.Second {
		t.Fatalf("Curse duration = %v, want 8s", mob.ActiveStates[556].Duration)
	}
	if mob.ActiveStates[557].Duration != 9*time.Second {
		t.Fatalf("Fire duration = %v, want 9s", mob.ActiveStates[557].Duration)
	}
	if mob.ActiveStates[558].Duration != 10*time.Second {
		t.Fatalf("Poison duration = %v, want 10s", mob.ActiveStates[558].Duration)
	}

	// 3. SS_DMGCOLLTIMEDOWN (46) (csl_DmgCoolTimeDown @ 0x00449080)
	cdSkill := &SkillDef{
		ID: 7712,
		Specials: [5]SkillSpecialEntry{
			{Index: SS_DMGCOLLTIMEDOWN, Value: 2000},
		},
	}
	h.dataStore.SkillCatalog.ByID[7712] = cdSkill
	caster.SkillCooldowns = map[uint16]time.Time{
		7712: now.Add(10 * time.Second),
	}
	if reduced := h.ApplyDmgCoolTimeDown(caster, now); reduced != 1 {
		t.Fatalf("ApplyDmgCoolTimeDown reduced = %d, want 1", reduced)
	}
	rem := caster.SkillCooldowns[7712].Sub(now)
	if rem != 8*time.Second {
		t.Fatalf("remaining cooldown = %v, want 8s", rem)
	}

	// 4. SS_CROSSCOUNTER (34)
	ccSkill := &SkillDef{
		ID:       7713,
		Specials: [5]SkillSpecialEntry{{Index: SS_CROSSCOUNTER, Value: 1500}},
	}
	ActivateCrossCounter(caster, ccSkill, now)
	counterDmg, ok := ConsumeCrossCounter(caster, 200, now.Add(1*time.Second))
	if !ok || counterDmg != 300 {
		t.Fatalf("ConsumeCrossCounter = (%d, %v), want (300, true)", counterDmg, ok)
	}
}

func TestFase29G2_SkillMechanics_Entrap01_And_SlowShot01(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()

	// Cargar data/World/Misc/SkillMechanics.json real
	miscStore := misc.NewStore()
	miscDir := filepath.Join("..", "..", "..", "data", "World", "Misc")
	if err := miscStore.LoadDir(miscDir); err != nil {
		t.Fatalf("failed to load real SkillMechanics.json from %s: %v", miscDir, err)
	}
	h.dataStore = &DataStore{
		MiscStore: miscStore,
		SkillCatalog: &SkillCatalog{
			ByID:           make(map[uint16]*SkillDef),
			ByInx:          make(map[string]*SkillDef),
			AbStateByInx:   make(map[string]*AbStateDef),
			AbStateByIndex: make(map[uint16]*AbStateDef),
		},
	}
	zMap.dataStore = h.dataStore

	// Registrar subSkills reales referenciadas por Entrap01 y SlowShot01
	entrapSub := &SkillDef{
		ID:           8801,
		InxName:      "EntrapFlowerWide01",
		EffectType:   SE_PHYSICDAMAGE,
		SkillHitType: SHT_ALWAYHIT,
		MinWC:        80,
		MaxWC:        80,
		Area:         300,
		TargetNumber: 5,
	}
	slowShotSub := &SkillDef{
		ID:           8802,
		InxName:      "SlowShot_arrow01",
		EffectType:   SE_PHYSICDAMAGE,
		SkillHitType: SHT_ALWAYHIT,
		MinWC:        60,
		MaxWC:        60,
	}
	h.dataStore.SkillCatalog.ByID[entrapSub.ID] = entrapSub
	h.dataStore.SkillCatalog.ByInx["entrapflowerwide01"] = entrapSub
	h.dataStore.SkillCatalog.ByID[slowShotSub.ID] = slowShotSub
	h.dataStore.SkillCatalog.ByInx["slowshot_arrow01"] = slowShotSub
	h.dataStore.SkillCatalog.AbStateByInx["staentraphide"] = &AbStateDef{ID: 601, InxName: "StaEntrapHide", SubAbState: "StaEntrapHide", DispelIndex: DA_HIDE}
	h.dataStore.SkillCatalog.AbStateByIndex[601] = h.dataStore.SkillCatalog.AbStateByInx["staentraphide"]

	caster, _, drainCaster := newFase29DTestPlayerAndClient(t, h, zMap, "Ranger", 1000, 1000)
	caster.EquipMinWC = 100
	caster.EquipMaxWC = 100
	caster.Char.Level = 20

	// 1. Trampa Entrap01: spawn -> enemigo se acerca -> dispara EntrapFlowerWide01 -> despawnea
	entrapSkill := &SkillDef{
		ID:         8800,
		InxName:    "Entrap01",
		EffectType: SE_SUMMON,
		Specials:   [5]SkillSpecialEntry{{Index: SS_SUMMON, Value: 1}},
	}
	now := time.Now()
	spawned := h.SpawnSkillSummon(caster, nil, 0, 0, entrapSkill, now)
	if len(spawned) != 1 {
		t.Fatalf("Entrap01 spawned = %d, want 1", len(spawned))
	}
	trap := spawned[0]
	if trap.Config.MobIndex != "EntrapFlower" || !trap.Hidden || trap.RemainingTriggers != 1 {
		t.Fatalf("Entrap01 trap mismatch: mob=%s hidden=%v rem=%d", trap.Config.MobIndex, trap.Hidden, trap.RemainingTriggers)
	}

	// Enemigo lejos inicialmente: no debe disparar
	enemy := NewZoneMonster(5501, 100, "Goblin", zMap.MapID, 1500, 1000, 0, 10, 2000, 100, 10, 10, 10, 10, 10, 10, 50)
	zMap.AddMonster(enemy)
	TickSkillSummons(zMap, now.Add(100*time.Millisecond))
	if trap.TriggeredCount != 0 || len(zMap.GetActiveSkillSummons()) != 1 {
		t.Fatalf("Entrap01 should not trigger while enemy is far (500 units away)")
	}

	// Enemigo entra al radio de la trampa (1020, 1000): debe disparar EntrapFlowerWide01 y despawnear
	_ = drainCaster()
	enemy.mu.Lock()
	enemy.X = 1020
	enemy.Y = 1000
	enemy.mu.Unlock()
	TickSkillSummons(zMap, now.Add(200*time.Millisecond))
	if trap.TriggeredCount != 1 {
		t.Fatalf("Entrap01 TriggeredCount = %d, want 1", trap.TriggeredCount)
	}
	if enemy.CurHP >= 2000 {
		t.Fatalf("Entrap01 subSkill EntrapFlowerWide01 should have damaged enemy, CurHP=%d", enemy.CurHP)
	}
	if len(zMap.GetActiveSkillSummons()) != 0 {
		t.Fatalf("Entrap01 should despawn after activeTime=1 trigger, remaining=%d", len(zMap.GetActiveSkillSummons()))
	}
	pkts := drainCaster()
	hasDespawn := false
	for _, p := range pkts {
		if p.OpCode == protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD {
			hasDespawn = true
		}
	}
	if !hasDespawn {
		t.Fatalf("expected PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E) on trap despawn")
	}

	// 2. Proyectil perseguidor SlowShot01 (moveType=Chase, filter=Target, subSkill=SlowShot_arrow01)
	slowSkill := &SkillDef{
		ID:         8810,
		InxName:    "SlowShot01",
		EffectType: SE_SUMMON,
		Specials:   [5]SkillSpecialEntry{{Index: SS_SUMMON, Value: 1}},
	}
	enemy2 := NewZoneMonster(5502, 100, "Orc", zMap.MapID, 1060, 1000, 0, 10, 2000, 100, 10, 10, 10, 10, 10, 10, 50)
	zMap.AddMonster(enemy2)
	spawnedSlow := h.SpawnSkillSummon(caster, enemy2, 0, 0, slowSkill, now)
	if len(spawnedSlow) != 1 || spawnedSlow[0].Config.MobIndex != "SlowShot_arrow" {
		t.Fatalf("SlowShot01 should spawn SlowShot_arrow")
	}
	// Tick persigue al objetivo (60 -> 35 -> 10 <= aggro 30) y dispara SlowShot_arrow01
	for step := 1; step <= 4; step++ {
		TickSkillSummons(zMap, now.Add(time.Duration(step*100)*time.Millisecond))
	}
	if enemy2.CurHP >= 2000 {
		t.Fatalf("SlowShot01 should have chased and hit enemy2 with SlowShot_arrow01, CurHP=%d", enemy2.CurHP)
	}
	if len(zMap.GetActiveSkillSummons()) != 0 {
		t.Fatalf("SlowShot01 should despawn after hitting target")
	}
}

func TestFase29G2_SkillEffectTypes_And_Metamorphosis(t *testing.T) {
	h, zMap := makeFase29F1HandlerAndMap()
	caster, _, drainCaster := newFase29DTestPlayerAndClient(t, h, zMap, "EffectTester", 1000, 1000)

	cases := []struct {
		effType  uint32
		wantKind ROERuleKind
		wantElem int
		wantPy   bool
		wantVol  bool
		wantTeva bool
	}{
		{SE_PHYSICDAMAGE, ROEPhysicalSkill, 0, false, false, false},
		{SE_MAGICDAMAGE, ROEMagicalSkill, 0, false, false, false},
		{SE_FIREDAMAGE, ROEMagicalSkill, 64, false, false, false},
		{SE_COLDDAMAGE, ROEMagicalSkill, 64, false, false, false},
		{SE_LIGHTNINGDAMAGE, ROEMagicalSkill, 64, false, false, false},
		{SE_VOLLEY, ROEPhysicalSkill, 0, false, true, false},
		{SE_PYRATEDAMAGE, ROEPhysicalSkill, 0, true, false, false},
		{SE_EXT_TEVA_MAXHP_DAMAGE, ROEMagicalSkill, 0, false, false, true},
	}
	for _, tc := range cases {
		sk := &SkillDef{EffectType: tc.effType}
		got := ResolveSkillEffectType(sk, nil)
		if got.RuleKind != tc.wantKind || got.ElementAttr != tc.wantElem || got.IsPyRateDamage != tc.wantPy || got.IsVolley != tc.wantVol || got.IsMaxHPDamage != tc.wantTeva {
			t.Fatalf("ResolveSkillEffectType(%d) = %+v, want kind=%d elem=%d py=%v vol=%v teva=%v",
				tc.effType, got, tc.wantKind, tc.wantElem, tc.wantPy, tc.wantVol, tc.wantTeva)
		}
	}

	// SS_METAMORPHOSIS (33) / SE_METAMORPHOSIS (14) -> emite PROTO_NC_CHAR_POLYMORPH_CMD (0x10AF)
	metaSkill := &SkillDef{
		ID:         8820,
		InxName:    "MetaTest",
		EffectType: SE_METAMORPHOSIS,
		Specials:   [5]SkillSpecialEntry{{Index: SS_METAMORPHOSIS, Value: 312}},
	}
	_ = drainCaster()
	if !h.ApplySkillMetamorphosis(caster, caster, metaSkill, 0) {
		t.Fatalf("ApplySkillMetamorphosis should return true")
	}
	if caster.AbPolymorphID != 312 {
		t.Fatalf("AbPolymorphID = %d, want 312", caster.AbPolymorphID)
	}
	foundPoly := false
	for _, p := range drainCaster() {
		if p.OpCode == protocol.PROTO_NC_CHAR_POLYMORPH_CMD {
			foundPoly = true
		}
	}
	if !foundPoly {
		t.Fatalf("expected PROTO_NC_CHAR_POLYMORPH_CMD (0x10AF)")
	}
}
