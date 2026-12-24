package zone

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestRuntime1_AbStateEffectsAndExpiration(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	loadSHN := func(rel ...string) *shn.File {
		t.Helper()
		f, err := shn.ReadFile(filepath.Join(append([]string{dataDir}, rel...)...))
		if err != nil {
			t.Fatalf("error leyendo %v: %v", rel, err)
		}
		return f
	}

	activeSHN := loadSHN("ActiveSkill.shn")
	abSHN := loadSHN("AbState.shn")
	subSHN := loadSHN("SubAbState.shn")

	h, zMap, player, _ := setupFase12TestEnvironment(t)
	ds := &DataStore{
		ActiveSkillSHN: activeSHN,
		SHNTables: map[string]*shn.File{
			"ActiveSkill": activeSHN,
			"Abstate":     abSHN,
			"SubAbstate":  subSHN,
		},
	}
	ds.SkillCatalog = BuildSkillCatalog(ds)
	h.dataStore = ds

	// MentalShout01 (Resist 1, ID=1760) -> StaMentalShoutMain (AbStataIndex=26) + PartyState1 StaMentalShout (AbStataIndex=27, +11 MA, +11 MR)
	resist1 := ds.SkillCatalog.Get(1760)
	if resist1 == nil {
		t.Fatalf("MentalShout01 (1760) no encontrado en ActiveSkill.shn")
	}
	if !resist1.IsPureBuff() {
		t.Fatalf("MentalShout01 debe clasificarse como IsPureBuff()")
	}

	res, dead := h.resolveSkillBlastOnEntity(player, player, resist1, 0, 0)
	if dead || res.Damage != 0 || !res.IsAbState {
		t.Fatalf("Resist 1 debe aplicar AbState sin daño: got damage=%d dead=%v isAbState=%v", res.Damage, dead, res.IsAbState)
	}
	if player.HasAbState(26) {
		t.Fatalf("Resist 1 NO debe duplicar el portador oculto 26 (StaMentalShoutMain)")
	}
	if !player.HasAbState(27) {
		t.Fatalf("Player debe tener AbStataIndex 27 (StaMentalShout)")
	}
	if player.AbMA != 11 || player.AbMR != 11 {
		t.Fatalf("Resist 1 debe sumar +11 MA y +11 MR (got AbMA=%d AbMR=%d)", player.AbMA, player.AbMR)
	}

	// Invincible (DivineShield01, ID=1800) -> ShieldHP=1040 absorbe 500 de daño
	invincible := ds.SkillCatalog.Get(1800)
	if invincible == nil {
		t.Fatalf("DivineShield01 (1800) no encontrado en ActiveSkill.shn")
	}
	h.resolveSkillBlastOnEntity(player, player, invincible, 0, 0)
	if rem := player.AbsorbDamageWithShield(zMap, 500); rem != 0 {
		t.Fatalf("Invincible (ShieldHP=1040) debe absorber 500 de daño completo, got rem=%d", rem)
	}

	// Verificar expiración en tick1s() de MapGameLoop
	player.ActiveStates[27].ExpiresAt = time.Now().Add(-time.Second)
	gl := NewMapGameLoop(zMap)
	gl.tick1s()
	if player.HasAbState(27) {
		t.Errorf("AbState 27 debería haber expirado tras tick1s()")
	}
	if player.AbMA != 0 || player.AbMR != 0 {
		t.Errorf("Tras expirar AbState 27, AbMA/AbMR deben volver a 0 (got %d/%d)", player.AbMA, player.AbMR)
	}
}

func TestRuntime2_PassiveSkillBonuses(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	loadSHN := func(rel ...string) *shn.File {
		t.Helper()
		f, err := shn.ReadFile(filepath.Join(append([]string{dataDir}, rel...)...))
		if err != nil {
			t.Fatalf("error leyendo %v: %v", rel, err)
		}
		return f
	}

	activeSHN := loadSHN("ActiveSkill.shn")
	passiveSHN := loadSHN("PassiveSkill.shn")
	itemSHN := loadSHN("ItemInfo.shn")

	h, _, player, _ := setupFase12TestEnvironment(t)
	ds := &DataStore{
		ActiveSkillSHN:  activeSHN,
		PassiveSkillSHN: passiveSHN,
		SHNTables: map[string]*shn.File{
			"ActiveSkill":  activeSHN,
			"PassiveSkill": passiveSHN,
			"ItemInfo":     itemSHN,
		},
	}
	ds.SkillCatalog = BuildSkillCatalog(ds)
	h.dataStore = ds

	// Buscar un ítem 1H Sword (WeaponType == 1) en ItemInfo.shn
	var swordID uint16
	for id, wt := range ds.SkillCatalog.ItemWeaponType {
		if wt == 1 {
			swordID = id
			break
		}
	}
	if swordID == 0 {
		t.Fatalf("no se encontró espada 1H (WeaponType=1) en ItemInfo.shn")
	}

	// Aprender BraveMastery01 (ID=0 -> MstRtSword1=100) + OHSwdMastery01 (ID=9 -> +3) + OHSwdMastery02 (ID=10 -> +7)
	player.SyncLearnedSkills([]*database.CharacterSkill{
		{SkillNo: PassiveSkillIDOffset + 0, SkillLevel: 1},
		{SkillNo: PassiveSkillIDOffset + 9, SkillLevel: 1},
		{SkillNo: PassiveSkillIDOffset + 10, SkillLevel: 1},
	})

	// Sin arma equipada -> maestría de espada no aplica
	player.Char.Equips = map[byte]uint16{}
	unarmed := ds.SkillCatalog.ComputePassiveBonuses(player)
	if unarmed.WeaponFlatPlus != 0 || unarmed.WeaponRatePermille != 0 {
		t.Errorf("sin arma no debería aplicar Sword1 mastery (got flat=%d rate=%d)", unarmed.WeaponFlatPlus, unarmed.WeaponRatePermille)
	}

	// Con espada 1H equipada -> debe coincidir con el máximo de las pasivas aprendidas (IDs 0, 9, 10) en PassiveSkill.shn
	player.Char.Equips = map[byte]uint16{10: swordID}
	armed := ds.SkillCatalog.ComputePassiveBonuses(player)
	expFlat, expRate := 0, 0
	for _, pid := range []uint16{0, 9, 10} {
		if ps := ds.SkillCatalog.PassivesByID[pid]; ps != nil {
			if ps.MstPl[1] > expFlat {
				expFlat = ps.MstPl[1]
			}
			if ps.MstRt[1] > expRate {
				expRate = ps.MstRt[1]
			}
		}
	}
	if armed.WeaponFlatPlus != expFlat || armed.WeaponRatePermille != expRate || expRate == 0 {
		t.Errorf("con espada 1H esperado flat=%d rate=%d, got flat=%d rate=%d", expFlat, expRate, armed.WeaponFlatPlus, armed.WeaponRatePermille)
	}
}

func TestRuntime3_CastTimeDelayAndAbort(t *testing.T) {
	h, zMap, player, client := setupFase12TestEnvironment(t)
	h.dataStore = &DataStore{
		SkillCatalog: &SkillCatalog{
			ByID: map[uint16]*SkillDef{
				501: {ID: 501, SP: 10, Range: 300, CastTimeMs: 1200, DlyTimeMs: 3000, MinMA: 50, MaxMA: 50, IsMovingSkill: false},
			},
		},
	}
	mob := NewZoneMonster(60, 102, "CastTarget", "Rou", int32(player.Char.XPos+40), int32(player.Char.YPos), 0, 5, 300, 50, 10, 5, 10, 20, 30, 10, 50)
	zMap.AddMonster(mob)
	player.SyncLearnedSkills([]*database.CharacterSkill{{SkillNo: 501, SkillLevel: 1}})
	player.Char.CurSP = 100

	// 1. Iniciar casteo con CastTime=1200ms -> NO debe dañar inmediatamente
	pkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_OBJ_CAST_REQ)
	pkt.WriteUint16(501)
	pkt.WriteUint16(mob.Handle)
	h.HandlePacket(client, protocol.NewPacket(pkt.Data()))
	if player.PendingCast == nil || player.CastingSkillID != 501 {
		t.Fatalf("Skill con CastTimeMs=1200 debe quedar en PendingCast")
	}
	if mob.CurHP != 300 {
		t.Fatalf("Skill con CastTimeMs=1200 no debe dañar antes de terminar el cast (mob HP=%d)", mob.CurHP)
	}

	// 2. Moverse con !IsMovingSkill cancela el casteo
	h.abortNonMovingCastOnMove(player)
	if player.PendingCast != nil || player.CastingSkillID != 0 {
		t.Fatalf("Moverse con !IsMovingSkill debe cancelar PendingCast")
	}

	// 3. Volver a castear y completar en FinishPendingSkillCast al vencer ExecuteAt
	h.HandlePacket(client, protocol.NewPacket(pkt.Data()))
	if player.PendingCast == nil {
		t.Fatalf("Segundo casteo debería crear PendingCast")
	}
	h.FinishPendingSkillCast(player, player.PendingCast.ExecuteAt.Add(10*time.Millisecond))
	if player.PendingCast != nil || player.CastingSkillID != 0 {
		t.Errorf("Tras FinishPendingSkillCast, PendingCast y CastingSkillID deben limpiarse")
	}
	if mob.CurHP >= 300 {
		t.Errorf("Tras completar CastTime, el mob debería haber recibido daño (HP=%d)", mob.CurHP)
	}
}

func TestRuntime4_SharedCooldownGroupAndClericRevive(t *testing.T) {
	h, zMap, cleric, clericClient := setupFase12TestEnvironment(t)
	h.dataStore = &DataStore{
		SkillCatalog: &SkillCatalog{
			ByID: map[uint16]*SkillDef{
				601:  {ID: 601, SP: 5, Range: 200, DlyTimeMs: 5000, DlyGroupNum: 77, DlyTimeGroupMs: 4000, MinMA: 30, MaxMA: 30},
				602:  {ID: 602, SP: 5, Range: 200, DlyTimeMs: 5000, DlyGroupNum: 77, DlyTimeGroupMs: 4000, MinMA: 30, MaxMA: 30},
				1620: {ID: 1620, SP: 10, Range: 400, DlyTimeMs: 5000, SkillTargetState: 1, Specials: [5]SkillSpecialEntry{{Index: 12}}},
			},
		},
	}
	mob := NewZoneMonster(60, 102, "GroupCDMob", "Rou", int32(cleric.Char.XPos+40), int32(cleric.Char.YPos), 0, 5, 500, 50, 10, 5, 10, 20, 30, 10, 50)
	zMap.AddMonster(mob)
	cleric.SyncLearnedSkills([]*database.CharacterSkill{
		{SkillNo: 601, SkillLevel: 1},
		{SkillNo: 602, SkillLevel: 1},
		{SkillNo: 1620, SkillLevel: 1},
	})
	cleric.Char.CurSP = 100

	// 1. Castear skill 601 (DlyGroupNum=77) debe bloquear skill 602 del mismo grupo
	p1 := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_OBJ_CAST_REQ)
	p1.WriteUint16(601)
	p1.WriteUint16(mob.Handle)
	h.HandlePacket(clericClient, protocol.NewPacket(p1.Data()))
	hpAfter601 := mob.CurHP
	if hpAfter601 >= 500 {
		t.Fatalf("Skill 601 debería haber dañado al mob")
	}

	p2 := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_OBJ_CAST_REQ)
	p2.WriteUint16(602)
	p2.WriteUint16(mob.Handle)
	h.HandlePacket(clericClient, protocol.NewPacket(p2.Data()))
	if mob.CurHP != hpAfter601 {
		t.Errorf("Skill 602 del mismo DlyGroupNum=77 debería estar bloqueada por cooldown compartido")
	}

	// 2. Cleric lanza Revival01 (1620, SkillTargetState=1) sobre un jugador muerto -> activa PendingRevive y envía 0x4829
	deadChar := &database.Character{ID: 777, Name: "DeadAlly", Level: 10, CurHP: 0, CurSP: 0}
	deadAlly := NewZonePlayer(nil, deadChar, nil, nil)
	deadAlly.CurrentMap = zMap
	deadAlly.MapObjectID = 10999
	deadAlly.MaxHP = 200
	deadAlly.MaxSP = 100
	deadAlly.State = 3 // Dead
	deadAlly.Char.XPos = cleric.Char.XPos + 30
	deadAlly.Char.YPos = cleric.Char.YPos
	zMap.AddPlayer(deadAlly)

	revPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_OBJ_CAST_REQ)
	revPkt.WriteUint16(1620)
	revPkt.WriteUint16(deadAlly.MapObjectID)
	h.HandlePacket(clericClient, protocol.NewPacket(revPkt.Data()))

	if !deadAlly.PendingRevive || deadAlly.PendingReviveRate != 1000 {
		t.Fatalf("Revival01 sobre jugador muerto debe marcar PendingRevive=true (rate=1000), got pending=%v rate=%d",
			deadAlly.PendingRevive, deadAlly.PendingReviveRate)
	}
}

func TestRuntime5_CureAndDispel(t *testing.T) {
	h, _, player, _ := setupFase12TestEnvironment(t)
	// Aplicar un debuff (ID 0 StaSeverBone) y un buff (ID 27 StaMentalShout)
	player.AddAbState(&ActiveAbState{ID: 0, Name: "StaSeverBone", IsDebuff: true, IsBuff: false, THMod: -300, ExpiresAt: time.Now().Add(time.Minute)})
	player.AddAbState(&ActiveAbState{ID: 27, Name: "StaMentalShout", IsBuff: true, IsDebuff: false, MAMod: 11, ExpiresAt: time.Now().Add(time.Minute)})
	player.RecalculateAbStateStats()

	// Cure [01] (ID 1660, EffectType=8, SpecialIndex=2, Value=1) debe remover SOLO el debuff (ID 0), manteniendo el buff (ID 27)
	cure01 := &SkillDef{ID: 1660, EffectType: 8, Specials: [5]SkillSpecialEntry{{Index: 2, Value: 1}}}
	res, dead := h.resolveSkillBlastOnEntity(player, player, cure01, 0, 0)
	if dead || res.Damage != 0 || !res.IsAbState {
		t.Fatalf("Cure 1 debe limpiar debuff sin daño: got dmg=%d dead=%v isAb=%v", res.Damage, dead, res.IsAbState)
	}
	if player.HasAbState(0) {
		t.Errorf("Cure 1 debería haber removido el debuff ID=0")
	}
	if !player.HasAbState(27) {
		t.Errorf("Cure 1 NO debería remover el buff ID=27")
	}

	// Expel / DispelMagic01 (SpecialIndex=8, Value=1) debe remover el buff ID=27
	dispel := &SkillDef{ID: 6420, EffectType: 9, Specials: [5]SkillSpecialEntry{{Index: 8, Value: 1}}}
	h.resolveSkillBlastOnEntity(player, player, dispel, 0, 0)
	if player.HasAbState(27) {
		t.Errorf("Dispel enemigo debería haber removido el buff ID=27")
	}
}

func TestRuntime6_MagicFieldGroundTicks(t *testing.T) {
	h, zMap, player, client := setupFase12TestEnvironment(t)
	zMap.handler = h
	mob := NewZoneMonster(7001, 100, "InfernoTarget", "Rou", int32(player.Char.XPos+20), int32(player.Char.YPos), 0, 5, 1000, 50, 10, 5, 10, 20, 30, 10, 50)
	zMap.AddMonster(mob)

	h.dataStore = &DataStore{
		SkillCatalog: &SkillCatalog{
			ByID: map[uint16]*SkillDef{
				6360: {
					ID:           6360,
					InxName:      "Inferno01",
					EffectType:   1,
					Area:         400,
					Range:        500,
					TargetNumber: 10,
					MinMA:        40,
					MaxMA:        50,
					Specials: [5]SkillSpecialEntry{
						{Index: SS_MAGICFIELD_TICK, Value: 1000},
						{Index: SS_MAGICFIELD_KEEP, Value: 3000},
					},
				},
			},
		},
	}
	player.SyncLearnedSkills([]*database.CharacterSkill{
		{SkillNo: 6360, SkillLevel: 1},
	})
	player.Char.CurSP = 200

	// Lanzar Inferno01 sobre el suelo en la posición del mob
	pkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_FLD_CAST_REQ)
	pkt.WriteUint16(6360)
	pkt.WriteInt32(int32(player.Char.XPos + 20))
	pkt.WriteInt32(int32(player.Char.YPos))
	h.HandlePacket(client, protocol.NewPacket(pkt.Data()))

	hpAfterCast := mob.CurHP
	if hpAfterCast >= 1000 {
		t.Fatalf("Inferno01 debería haber infligido daño inicial al mob (hp=%d)", hpAfterCast)
	}
	zMap.mu.RLock()
	fieldCount := len(zMap.magicFields)
	var mf *ActiveMagicField
	if fieldCount > 0 {
		mf = zMap.magicFields[0]
	}
	zMap.mu.RUnlock()
	if fieldCount != 1 || mf == nil {
		t.Fatalf("Inferno01 debería haber creado 1 ActiveMagicField en el mapa, got %d", fieldCount)
	}

	// Simular paso de 1 segundo -> el tick periódico debe volver a dañar al mob
	mf.LastTickAt = time.Now().Add(-1100 * time.Millisecond)
	zMap.gameLoop.tickMagicFields(time.Now())
	if mob.CurHP >= hpAfterCast {
		t.Errorf("MagicField tick de 1s debería volver a dañar al mob (antes=%d, después=%d)", hpAfterCast, mob.CurHP)
	}

	// Simular expiración -> el campo debe eliminarse del mapa
	mf.ExpiresAt = time.Now().Add(-100 * time.Millisecond)
	zMap.gameLoop.tickMagicFields(time.Now())
	zMap.mu.RLock()
	remaining := len(zMap.magicFields)
	zMap.mu.RUnlock()
	if remaining != 0 {
		t.Errorf("MagicField expirado debería eliminarse, quedaron %d", remaining)
	}
}

func TestRuntime7_AbStatePersistenceOnRelog(t *testing.T) {
	h, zMap, player, _ := setupFase12TestEnvironment(t)
	h.dataStore = &DataStore{
		SkillCatalog: &SkillCatalog{
			AbStateByInx: map[string]*AbStateDef{
				"staprotect": {ID: 26, InxName: "StaProtect", SubAbState: "SubProtect", DispelIndex: 1, SaveType: 1},
				"stastun":    {ID: 50, InxName: "StaStun", SubAbState: "SubStun", DispelIndex: 2, SaveType: 0},
			},
			AbStateByIndex: map[uint16]*AbStateDef{
				26: {ID: 26, InxName: "StaProtect", SubAbState: "SubProtect", DispelIndex: 1, SaveType: 1},
				50: {ID: 50, InxName: "StaStun", SubAbState: "SubStun", DispelIndex: 2, SaveType: 0},
			},
			SubAbStateByKey: map[string]*SubAbStateDef{
				subAbStateKey("SubProtect", 1): {
					InxName:    "SubProtect",
					Strength:   1,
					KeepTimeMs: 120000,
					Actions:    [4]SubAbStateAction{{Index: int(SAA_ACPLUS), Arg: 35}},
				},
			},
		},
	}

	// Jugador tiene 1 buff persistible (SaveType=1) y 1 debuff no persistible (SaveType=0)
	player.AddAbState(&ActiveAbState{
		ID:        26,
		Name:      "StaProtect",
		Level:     1,
		Duration:  2 * time.Minute,
		ExpiresAt: time.Now().Add(90 * time.Second),
		IsBuff:    true,
	})
	player.AddAbState(&ActiveAbState{
		ID:        50,
		Name:      "StaStun",
		Level:     1,
		Duration:  5 * time.Second,
		ExpiresAt: time.Now().Add(4 * time.Second),
		IsDebuff:  true,
	})

	// 1. Guardar al desconectar
	h.savePlayerAbStates(player)

	// 2. Simular relog con un nuevo ZonePlayer para el mismo Char.ID
	savedStates, err := h.charRepo.GetCharacterStates(player.Char.ID)
	if err != nil {
		t.Fatalf("GetCharacterStates falló: %v", err)
	}
	if len(savedStates) != 1 || savedStates[0].StateNo != 26 {
		t.Fatalf("Debe persistirse únicamente StaProtect (26), got %+v", savedStates)
	}

	relogPlayer := NewZonePlayer(nil, player.Char, nil, nil)
	relogPlayer.CurrentMap = zMap
	relogPlayer.MaxHP = 500
	h.restorePlayerAbStates(relogPlayer, savedStates)

	if !relogPlayer.HasAbState(26) {
		t.Fatalf("Al reloguear debería restaurarse StaProtect (26)")
	}
	if relogPlayer.HasAbState(50) {
		t.Errorf("Al reloguear NO debería restaurarse StaStun (SaveType=0)")
	}
	if relogPlayer.AbAC != 35 {
		t.Errorf("Al reloguear debería recalcularse AbAC=35 desde SubAbstate, got %d", relogPlayer.AbAC)
	}
}

func TestRuntime8_Imported977AbStateActions(t *testing.T) {
	_, zMap, player, _ := setupFase12TestEnvironment(t)

	// 1. ActionIndex=122 (SubStaSpellProtect: ignora 3 golpes y luego se rompe)
	sp := &ActiveAbState{ID: 641, Name: "StaSpellProtect", IsBuff: true, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(sp, [4]SubAbStateAction{{Index: SAA_IGNOREHITS, Arg: 3}}, 1000)
	player.AddAbState(sp)
	for hit := 1; hit <= 3; hit++ {
		if rem := player.AbsorbDamageWithShield(zMap, 999); rem != 0 {
			t.Fatalf("Golpe %d debería ser ignorado por SpellProtect (122), got rem=%d", hit, rem)
		}
	}
	if player.HasAbState(641) {
		t.Errorf("SpellProtect debería haberse removido tras absorber los 3 golpes")
	}
	if rem := player.AbsorbDamageWithShield(zMap, 500); rem != 500 {
		t.Errorf("Sin escudo, el 4to golpe debería pasar completo (got %d)", rem)
	}

	// 2. ActionIndex oficiales Zone.pdb: 17 (ShieldAmount), 115 (DmgDownRate), 20 (SpeedRate), 107 (ExpRate), 78 (AtkSpeedDownRate), 31 (PoisonResist), 59 (MetaSkin), 49 (Away)
	combo := &ActiveAbState{ID: 642, Name: "StaCombo977", IsBuff: true, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(combo, [4]SubAbStateAction{
		{Index: SAA_SHIELDAMOUNT, Arg: 2000},
		{Index: SAA_DMGDOWNRATE, Arg: 500},
		{Index: SAA_SPEEDRATE, Arg: 300},
		{Index: SAA_EXPRATE, Arg: 100},
	}, 1000)
	applySubAbStateActions(combo, [4]SubAbStateAction{
		{Index: SAA_ATKSPEEDDOWNRATE, Arg: 200},
		{Index: SAA_POISONRESISTRATE, Arg: 200},
		{Index: SAA_METASKIN, Arg: 9326},
		{Index: SAA_AWAY, Arg: 200},
	}, 1000)
	player.AddAbState(combo)
	player.RecalculateAbStateStats()

	if combo.ShieldHP != 2000 || player.AbDmgDownRate != 500 || player.AbSpeedRate != 300 || player.AbExpRate != 100 {
		t.Errorf("Efectos 17/115/20/107 incorrectos: shield=%d dmgDown=%d spd=%d exp=%d",
			combo.ShieldHP, player.AbDmgDownRate, player.AbSpeedRate, player.AbExpRate)
	}
	if player.AbAtkSpeedRate != -200 || player.AbResistPoison != 200 || player.AbPolymorphID != 9326 || !combo.IsStun || !combo.IsRoot {
		t.Errorf("Efectos 78/31/59/49 incorrectos: atkSpd=%d psn=%d poly=%d stun=%v root=%v",
			player.AbAtkSpeedRate, player.AbResistPoison, player.AbPolymorphID, combo.IsStun, combo.IsRoot)
	}
}

func TestGMCommand_SetAbState(t *testing.T) {
	abSHN, err := shn.ReadFile("../../../data/AbState.shn")
	if err != nil {
		t.Fatalf("AbState.shn: %v", err)
	}
	subSHN, err := shn.ReadFile("../../../data/SubAbState.shn")
	if err != nil {
		t.Fatalf("SubAbState.shn: %v", err)
	}
	adminSHN, err := shn.ReadFile("../../../data/AdminLvSet.shn")
	if err != nil {
		t.Fatalf("AdminLvSet.shn: %v", err)
	}
	activeSHN, err := shn.ReadFile("../../../data/ActiveSkill.shn")
	if err != nil {
		t.Fatalf("ActiveSkill.shn: %v", err)
	}
	ds := &DataStore{
		ActiveSkillSHN: activeSHN,
		SHNTables: map[string]*shn.File{
			"ActiveSkill":    activeSHN,
			"Abstate":        abSHN,
			"SubAbstate":     subSHN,
			"AdminLvSet":     adminSHN,
			"AdminLvSet.shn": adminSHN,
		},
	}
	ds.AdminLvCatalog = BuildAdminLvCatalog(ds)
	if reqLv, ok := ds.AdminLvCatalog.RequiredLevel("setabstate"); !ok || reqLv != 50 {
		t.Fatalf("AdminLvSet.shn debe definir 'setabstate' con ALS_Lv=50 (got ok=%v lv=%d)", ok, reqLv)
	}
	ds.SkillCatalog = BuildSkillCatalog(ds)
	h, _, player, _ := setupFase12TestEnvironment(t)
	h.dataStore = ds
	player.Char.AdminLevel = 100

	// 1. Por InxName importado de 9.7.7 (StaSpellProtect)
	if !h.handleGMCommand(player, "&setabstate StaSpellProtect 1 30") {
		t.Fatalf("&setabstate StaSpellProtect debería haberse manejado")
	}
	spDef := ds.SkillCatalog.LookupAbState("StaSpellProtect")
	if spDef == nil || !player.HasAbState(spDef.ID) {
		t.Fatalf("El jugador debería tener activo StaSpellProtect (def=%v)", spDef)
	}

	// 2. Por índice numérico (AbStataIndex = 26 -> StaProtect)
	if !h.handleGMCommand(player, "&setabstate 26") {
		t.Fatalf("&setabstate 26 debería haberse manejado")
	}
	if !player.HasAbState(26) {
		t.Errorf("El jugador debería tener activo AbState idx=26")
	}

	// 3. Limpiar con &setabstate clear
	if !h.handleGMCommand(player, "&setabstate clear") {
		t.Fatalf("&setabstate clear debería haberse manejado")
	}
	if len(player.ActiveStates) != 0 {
		t.Errorf("&setabstate clear debería limpiar todos los estados, quedaron %d", len(player.ActiveStates))
	}
}

func TestRuntime9_AbStateSaveTypeInfoRules(t *testing.T) {
	h, zMap, player, _ := setupFase12TestEnvironment(t)
	zMap.handler = h
	stSHN, err := shn.ReadFile("../../../data/AbStateSaveTypeInfo.shn")
	if err != nil {
		t.Fatalf("AbStateSaveTypeInfo.shn: %v", err)
	}
	activeSHN, err := shn.ReadFile("../../../data/ActiveSkill.shn")
	if err != nil {
		t.Fatalf("ActiveSkill.shn: %v", err)
	}
	ds := &DataStore{
		ActiveSkillSHN: activeSHN,
		SHNTables: map[string]*shn.File{
			"ActiveSkill":         activeSHN,
			"AbStateSaveTypeInfo": stSHN,
		},
	}
	cat := BuildSkillCatalog(ds)
	cat.AbStateByIndex[100] = &AbStateDef{ID: 100, InxName: "StaType0", SaveType: 0} // Link=0 Die=0 Logoff=0
	cat.AbStateByIndex[101] = &AbStateDef{ID: 101, InxName: "StaType1", SaveType: 1} // Link=1 Die=0 Logoff=1
	cat.AbStateByIndex[102] = &AbStateDef{ID: 102, InxName: "StaType2", SaveType: 2} // Link=1 Die=1 Logoff=1
	cat.AbStateByIndex[103] = &AbStateDef{ID: 103, InxName: "StaType3", SaveType: 3} // Link=1 Die=1 Logoff=0
	ds.SkillCatalog = cat
	h.dataStore = ds

	addAll := func() {
		for _, id := range []uint16{100, 101, 102, 103} {
			player.AddAbState(&ActiveAbState{ID: id, IsBuff: true, Duration: time.Minute, ExpiresAt: time.Now().Add(time.Minute)})
		}
	}

	// 1. Logoff: solo SaveType 1 y 2 deben guardarse en tCharacterState (NO 0 ni 3)
	addAll()
	h.savePlayerAbStates(player)
	saved, _ := h.charRepo.GetCharacterStates(player.Char.ID)
	savedSet := map[int16]bool{}
	for _, s := range saved {
		savedSet[s.StateNo] = true
	}
	if savedSet[100] || !savedSet[101] || !savedSet[102] || savedSet[103] {
		t.Fatalf("Logoff debe guardar solo SaveType 1 y 2 (101, 102), got %+v", savedSet)
	}

	// 2. Cambio de mapa (Link): SaveType 0 se borra; 1, 2 y 3 sobreviven
	addAll()
	h.clearPlayerAbStatesOnMapLink(player)
	if player.HasAbState(100) || !player.HasAbState(101) || !player.HasAbState(102) || !player.HasAbState(103) {
		t.Errorf("MapLink debe borrar solo SaveType 0 (got 100=%v 101=%v 102=%v 103=%v)",
			player.HasAbState(100), player.HasAbState(101), player.HasAbState(102), player.HasAbState(103))
	}

	// 3. Muerte (Die): SaveType 0 y 1 se borran; 2 y 3 sobreviven
	addAll()
	sendCharDeadMenu(player)
	if player.HasAbState(100) || player.HasAbState(101) || !player.HasAbState(102) || !player.HasAbState(103) {
		t.Errorf("Die debe borrar SaveType 0 y 1 y mantener 2 y 3 (got 100=%v 101=%v 102=%v 103=%v)",
			player.HasAbState(100), player.HasAbState(101), player.HasAbState(102), player.HasAbState(103))
	}
}

func TestRuntime10_ActiveSkillInfoServerParityCheck(t *testing.T) {
	asSHN, err := shn.ReadFile("../../../data/ActiveSkill.shn")
	if err != nil {
		t.Fatalf("ActiveSkill.shn: %v", err)
	}
	srvSHN, err := shn.ReadFile("../../../data/ActiveSkillInfoServer.shn")
	if err != nil {
		t.Fatalf("ActiveSkillInfoServer.shn: %v", err)
	}
	ds := &DataStore{
		ActiveSkillSHN: asSHN,
		SHNTables:      map[string]*shn.File{"ActiveSkill": asSHN, "ActiveSkillInfoServer": srvSHN},
	}
	if err := ValidateActiveSkillParity(ds); err != nil {
		t.Fatalf("Con los SHNs reales en paridad no debe fallar: %v", err)
	}
	// Simular desfase de filas -> debe retornar error para abortar el arranque
	badSrv := &shn.File{Rows: srvSHN.Rows[:len(srvSHN.Rows)-1]}
	ds.SHNTables["ActiveSkillInfoServer"] = badSrv
	if err := ValidateActiveSkillParity(ds); err == nil {
		t.Fatalf("Con distinta cantidad de filas entre ActiveSkill y ActiveSkillInfoServer debe retornar error")
	}
}
