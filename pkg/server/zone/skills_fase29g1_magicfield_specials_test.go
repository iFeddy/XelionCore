package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func makeFldCastPacket(skillID uint16, x, y int32) *protocol.Packet {
	payload := make([]byte, 10)
	binary.LittleEndian.PutUint16(payload[0:2], skillID)
	binary.LittleEndian.PutUint32(payload[2:6], uint32(x))
	binary.LittleEndian.PutUint32(payload[6:10], uint32(y))
	return &protocol.Packet{
		OpCode: protocol.PROTO_NC_BAT_SKILLBASH_FLD_CAST_REQ,
		Reader: protocol.NewPacketReader(payload),
	}
}

func findPacketsByOp(pkts []fase29DPacket, op uint16) []fase29DPacket {
	var out []fase29DPacket
	for _, p := range pkts {
		if p.OpCode == op {
			out = append(out, p)
		}
	}
	return out
}

// TestFase29G1_MagicField_OfficialHandle_AOI_PartyHeal_Dispel verifica:
//   - Rango oficial sohu_SetMagicFieldHandle (0x4FA4..0x509D)
//   - PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD (0x1C0C, 16B) al spawn
//   - PROTO_NC_BRIEFINFO_MAGICFIELDINFO_CMD (0x1C0D) al entrar jugador nuevo vía AddPlayer
//   - PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E) al expirar
//   - SS_MAGICFIELDPARTY (49, CrossDrop01 = 30000ms) y Dispel MagicField (WarH_FAvanas_Skill02_W = 200ms tick)
func TestFase29G1_MagicField_OfficialHandle_AOI_PartyHeal_Dispel(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)
	defer zMap.gameLoop.Stop()

	caster, _, drainCaster := newFase29DTestPlayerAndClient(t, h, zMap, "MFCleric", 1000, 1000)
	caster.Char.CurHP = 400
	caster.MaxHP = 1000
	_ = drainCaster()

	// 1. CrossDrop01 real desde ActiveSkill.shn (SS_MAGICFIELDPARTY=30000, SS_MAGICFIELD_TICK=1000, SS_HEALAMOUNT=240)
	crossDrop := ds.SkillCatalog.GetByInx("CrossDrop01")
	if crossDrop == nil {
		t.Fatal("CrossDrop01 no encontrada en ActiveSkill.shn")
	}
	if dur := crossDrop.MagicFieldDurationMs(); dur != 30000 {
		t.Fatalf("CrossDrop01.MagicFieldDurationMs() = %d, want 30000", dur)
	}

	mf := zMap.SpawnMagicField(caster, crossDrop, 1000, 1000, 0, 0, 1)
	if mf == nil {
		t.Fatal("SpawnMagicField(CrossDrop01) devolvió nil")
	}
	if mf.Handle < MagicFieldHandleMin || mf.Handle > MagicFieldHandleMax {
		t.Fatalf("MagicField handle 0x%04X fuera del rango oficial 0x%04X..0x%04X",
			mf.Handle, MagicFieldHandleMin, MagicFieldHandleMax)
	}
	if !mf.IsPartyHeal {
		t.Fatalf("CrossDrop01 debe crear MagicField con IsPartyHeal=true")
	}

	// Verificar 0x1C0C (exactamente 16 bytes de payload)
	spreadPkts := findPacketsByOp(drainCaster(), protocol.PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD)
	if len(spreadPkts) == 0 {
		t.Fatal("esperado PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD (0x1C0C)")
	}
	if len(spreadPkts[0].Payload) != 16 {
		t.Fatalf("PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD payload = %d bytes, want 16", len(spreadPkts[0].Payload))
	}

	// Verificar que un jugador entrante a AddPlayer recibe PROTO_NC_BRIEFINFO_MAGICFIELDINFO_CMD (0x1C0D)
	_, _, drainJoiner := newFase29DTestPlayerAndClient(t, h, zMap, "MFJoiner", 1020, 1000)
	infoPkts := findPacketsByOp(drainJoiner(), protocol.PROTO_NC_BRIEFINFO_MAGICFIELDINFO_CMD)
	if len(infoPkts) == 0 {
		t.Fatal("AddPlayer debe enviar PROTO_NC_BRIEFINFO_MAGICFIELDINFO_CMD (0x1C0D) para MagicFields activos")
	}
	if len(infoPkts[0].Payload) != 1+16 {
		t.Fatalf("0x1C0D payload len = %d, want 17 (1 count + 16B brief)", len(infoPkts[0].Payload))
	}

	// Ejecutar tick de curación de CrossDrop01 -> debe curar al caster
	zMap.executeMagicFieldTick(mf)
	if caster.Char.CurHP <= 400 {
		t.Fatalf("CrossDrop01 MagicField tick debe curar al caster: CurHP=%d", caster.Char.CurHP)
	}

	// Expirar MagicField y verificar PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E)
	_ = drainCaster()
	mf.ExpiresAt = time.Now().Add(-time.Second)
	zMap.gameLoop.tickMagicFields(time.Now())
	delPkts := findPacketsByOp(drainCaster(), protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
	if len(delPkts) == 0 {
		t.Fatal("expiración de MagicField debe emitir PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E)")
	}

	// 2. Dispel MagicField sub-segundo: WarH_FAvanas_Skill02_W (SS_DISPELABSTATE=26, tick=200ms)
	dispelMFSkill := ds.SkillCatalog.GetByInx("WarH_FAvanas_Skill02_W")
	if dispelMFSkill == nil {
		t.Fatal("WarH_FAvanas_Skill02_W no encontrada en ActiveSkill.shn")
	}
	caster.AddAbState(&ActiveAbState{ID: 26, Name: "TestTargetAb26", IsBuff: true, ExpiresAt: time.Now().Add(time.Minute)})
	mfDispel := zMap.SpawnMagicField(caster, dispelMFSkill, 1000, 1000, 0, 0, 2)
	if mfDispel == nil {
		t.Fatal("SpawnMagicField(WarH_FAvanas_Skill02_W) devolvió nil")
	}
	mfDispel.FirstTickAt = time.Now().Add(-time.Second)
	zMap.gameLoop.Step100ms()
	if caster.HasAbState(26) {
		t.Fatalf("WarH_FAvanas_Skill02_W MagicField tick debe disipar AbState 26 vía SS_DISPELABSTATE")
	}
}

// TestFase29G1_All13DispelAndCure verifica todos los especiales de Dispel/Cure con DispelAttr,
// StateGrade (so_SkillCure @ 0x0042C594), Bomb detonation (SS_BOMBDISPELALL) y SS_DISPELABSTATE.
func TestFase29G1_All13DispelAndCure(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)
	defer zMap.gameLoop.Stop()

	caster, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "DispelCleric", 1000, 1000)
	target, _, drainTarget := newFase29DTestPlayerAndClient(t, h, zMap, "DispelTarget", 1050, 1000)
	mob := spawnTestMob(zMap, 3001, 1060, 1000, 2000)

	// Buscar IDs reales (> 0) en AbState.shn de forma determinística (menor índice por DispelAttr)
	findAbByDispel := func(attr int, maxGrade uint8) *AbStateDef {
		var best *AbStateDef
		for _, ab := range ds.SkillCatalog.AbStateByIndex {
			if ab != nil && ab.ID > 0 && ab.RawID > 0 && ab.DispelIndex == attr && (maxGrade == 0 || ab.StateGrade <= maxGrade) {
				if best == nil || ab.ID < best.ID {
					best = ab
				}
			}
		}
		return best
	}
	abGood := findAbByDispel(DA_GOOD, 0)
	abPoison := findAbByDispel(DA_POISON, 0)
	abDisease := findAbByDispel(DA_DISEASE, 0)
	abCurse := findAbByDispel(DA_CURSE, 0)
	abDeeper := findAbByDispel(DA_DEEPER, 0)
	abDebuff := findAbByDispel(DA_DEBUFF, 0)
	if abGood == nil || abPoison == nil || abDisease == nil || abCurse == nil || abDeeper == nil || abDebuff == nil {
		t.Fatalf("faltan filas de AbState.shn por DispelAttr")
	}

	// 1. SS_CURE(2) con StateGrade=2: remueve Poison(grade<=2) y Disease(grade<=2), NO remueve Poison(grade=5) ni Curse
	target.AddAbState(&ActiveAbState{ID: abPoison.ID, Name: abPoison.InxName, StateGrade: 2, IsDebuff: true, ExpiresAt: time.Now().Add(time.Minute)})
	target.AddAbState(&ActiveAbState{ID: abCurse.ID, Name: abCurse.InxName, StateGrade: 1, IsDebuff: true, ExpiresAt: time.Now().Add(time.Minute)})
	cureSk := &SkillDef{ID: 9101, EffectType: SE_CURE, Specials: [5]SkillSpecialEntry{{Index: SS_CURE, Value: 2}}}
	if !h.ApplySkillDispelOrCure(caster, target, cureSk) {
		t.Fatal("SS_CURE(2) debió remover Poison grade 2")
	}
	if target.HasAbState(abPoison.ID) {
		t.Fatal("SS_CURE(2) no removió Poison grade 2")
	}
	if !target.HasAbState(abCurse.ID) {
		t.Fatal("SS_CURE(2) NO debe remover DA_CURSE (solo DA_DISEASE y DA_POISON según 0x0042C594)")
	}
	// Poison con StateGrade=5 > Value=2 NO debe removerse
	target.AddAbState(&ActiveAbState{ID: abPoison.ID, Name: abPoison.InxName, StateGrade: 5, IsDebuff: true, ExpiresAt: time.Now().Add(time.Minute)})
	if h.ApplySkillDispelOrCure(caster, target, cureSk) {
		t.Fatal("SS_CURE(grade=2) NO debe remover Poison con StateGrade=5")
	}
	target.RemoveAbState(abPoison.ID)

	// 2. SS_DISPELCURSE(21) + SS_DISPELDEEPER(35) (Release01)
	target.AddAbState(&ActiveAbState{ID: abDeeper.ID, Name: abDeeper.InxName, StateGrade: 1, IsDebuff: true, ExpiresAt: time.Now().Add(time.Minute)})
	relSk := &SkillDef{ID: 9102, EffectType: SE_DISPEL, Specials: [5]SkillSpecialEntry{
		{Index: SS_DISPELALL, Value: 5},
		{Index: SS_DISPELCURSE, Value: 5},
		{Index: SS_DISPELDEEPER, Value: 5},
	}}
	if !h.ApplySkillDispelOrCure(caster, target, relSk) || target.HasAbState(abCurse.ID) || target.HasAbState(abDeeper.ID) {
		t.Fatal("SS_DISPELCURSE + SS_DISPELDEEPER deben remover Curse y Deeper")
	}

	// 3. SS_DISPELBUFF(37) + SS_DISPELONE(9) sobre monstruo y jugador
	mob.AddAbState(&ActiveAbState{ID: abGood.ID, Name: abGood.InxName, StateGrade: 1, IsBuff: true, ExpiresAt: time.Now().Add(time.Minute)})
	buffDispelSk := &SkillDef{ID: 9103, EffectType: SE_DISPEL, Specials: [5]SkillSpecialEntry{
		{Index: SS_DISPELONE, Value: 5},
		{Index: SS_DISPELBUFF, Value: 5},
	}}
	if !h.ApplySkillDispelOrCure(caster, mob, buffDispelSk) {
		t.Fatal("SS_DISPELBUFF debe disipar buffs DA_GOOD también en monstruos")
	}
	if _, still := mob.ActiveStates[abGood.ID]; still {
		t.Fatal("buff DA_GOOD del monstruo debió ser removido")
	}

	// 4. SS_BOMBDISPELALL(48): remueve y detona estado Bomb emitiendo 0x245A
	_ = drainTarget()
	target.AddAbState(&ActiveAbState{
		ID: 444, Name: "StaBombTest", IsBomb: true, IsDebuff: true,
		DotDamage: 120, AreaRadius: 300, TargetAll: true, CasterHandle: caster.MapObjectID,
		ExpiresAt: time.Now().Add(time.Minute),
	})
	bombSk := &SkillDef{ID: 9104, EffectType: SE_DISPEL, Specials: [5]SkillSpecialEntry{{Index: SS_BOMBDISPELALL, Value: 0}}}
	if !h.ApplySkillDispelOrCure(caster, target, bombSk) || target.HasAbState(444) {
		t.Fatal("SS_BOMBDISPELALL debe remover estado Bomb")
	}
	areaPkts := findPacketsByOp(drainTarget(), protocol.PROTO_NC_BAT_AREADOTDAMAGE_CMD)
	if len(areaPkts) == 0 {
		t.Fatal("SS_BOMBDISPELALL debe detonar Bomb emitiendo PROTO_NC_BAT_AREADOTDAMAGE_CMD (0x245A)")
	}

	// 5. SS_DISPELABSTATE(65) con RawID vía LookupAbStateByAnyID
	target.AddAbState(&ActiveAbState{ID: abDebuff.ID, Name: abDebuff.InxName, IsDebuff: true, ExpiresAt: time.Now().Add(time.Minute)})
	specSk := &SkillDef{ID: 9105, EffectType: SE_DISPEL, Specials: [5]SkillSpecialEntry{{Index: SS_DISPELABSTATE, Value: int(abDebuff.RawID)}}}
	if !h.ApplySkillDispelOrCure(caster, target, specSk) || target.HasAbState(abDebuff.ID) {
		t.Fatalf("SS_DISPELABSTATE con RawID=%d debe remover AbState index=%d", abDebuff.RawID, abDebuff.ID)
	}
}

// TestFase29G1_CoreSpecials_WireSizes_And_CombatParity verifica:
//   - SS_HPCONVERTSP (16): 0x240F exactamente 4 bytes
//   - SS_MANABURN (6): 0x240F exactamente 4 bytes y extraDmg aplicado al HP del objetivo
//   - SS_STEALENCHANT (15): roba 1 buff DA_GOOD con tiempo restante y paquetes PDB exactos (0x2428 6B, 0x2429 8B, 0x2427 6B)
//   - PowerDrain01 (SS_THHPUP + SS_HPUPRATE): daña al enemigo y cura al CASTER (no al objetivo)
//   - ECrabAtkSkill (SE_PYRATEDAMAGE + SS_HPRATE=700): inflige 70% MaxHP de daño (no curación)
//   - SS_SUCKHP (72): robo de vida al caster
func TestFase29G1_CoreSpecials_WireSizes_And_CombatParity(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)
	defer zMap.gameLoop.Stop()

	caster, _, drainCaster := newFase29DTestPlayerAndClient(t, h, zMap, "CoreCaster", 1000, 1000)
	enemy, _, drainEnemy := newFase29DTestPlayerAndClient(t, h, zMap, "CoreEnemy", 1030, 1000)
	caster.MaxHP, caster.Char.CurHP = 2000, 1000
	caster.MaxSP, caster.Char.CurSP = 1000, 200
	enemy.MaxHP, enemy.Char.CurHP = 2000, 2000
	enemy.MaxSP, enemy.Char.CurSP = 1000, 600
	_ = drainCaster()
	_ = drainEnemy()

	// 1. SS_HPCONVERTSP (16): convierte 150 HP -> +150 SP, 0x240F debe medir EXACTAMENTE 4 bytes
	convSkill := &SkillDef{ID: 9201, InxName: "HPConvTest", Specials: [5]SkillSpecialEntry{{Index: SS_HPCONVERTSP, Value: 150}}}
	h.ApplySkillCoreSpecials(caster, caster, convSkill, 0)
	if caster.Char.CurHP != 850 || caster.Char.CurSP != 350 {
		t.Fatalf("SS_HPCONVERTSP: CurHP=%d CurSP=%d, want 850/350", caster.Char.CurHP, caster.Char.CurSP)
	}
	spPkts := findPacketsByOp(drainCaster(), protocol.PROTO_NC_BAT_SPCHANGE_CMD)
	if len(spPkts) == 0 || len(spPkts[0].Payload) != 4 {
		t.Fatalf("PROTO_NC_BAT_SPCHANGE_CMD (0x240F) debe medir 4 bytes exactos, got %v", spPkts)
	}

	// 2. SS_MANABURN (6): drena 300 SP de enemy (0x240F = 4B) y suma 300 al daño en resolveSkillBlastOnEntity
	manaBurnSk := &SkillDef{
		ID: 9202, InxName: "ManaBurnTest", EffectType: SE_DEFAULT, SkillHitType: SHT_ALWAYHIT,
		Specials: [5]SkillSpecialEntry{{Index: SS_MANABURN, Value: 300}},
	}
	_ = drainEnemy()
	hpBefore := enemy.Char.CurHP
	resMB, _ := h.resolveSkillBlastOnEntity(caster, enemy, manaBurnSk, 0, 0)
	if enemy.Char.CurSP != 300 {
		t.Fatalf("SS_MANABURN debió drenar 300 SP: CurSP=%d, want 300", enemy.Char.CurSP)
	}
	if int(resMB.Damage) < 300 || hpBefore-enemy.Char.CurHP < 300 {
		t.Fatalf("SS_MANABURN debió aplicar extraDmg>=300 al HP: res.Damage=%d hpDrop=%d", resMB.Damage, hpBefore-enemy.Char.CurHP)
	}
	enemySP := findPacketsByOp(drainEnemy(), protocol.PROTO_NC_BAT_SPCHANGE_CMD)
	if len(enemySP) == 0 || len(enemySP[0].Payload) != 4 {
		t.Fatalf("SS_MANABURN 0x240F debe medir 4 bytes exactos, got %v", enemySP)
	}

	// 3. SS_STEALENCHANT (15): roba 1 buff DA_GOOD preservando tiempo restante y wire PDB exacto
	var abGood *AbStateDef
	for _, ab := range ds.SkillCatalog.AbStateByIndex {
		if ab != nil && ab.DispelIndex == DA_GOOD {
			abGood = ab
			break
		}
	}
	if abGood == nil {
		t.Fatal("no se encontró AbState DA_GOOD")
	}
	enemy.AddAbState(&ActiveAbState{
		ID: abGood.ID, Name: abGood.InxName, Level: 1, IsBuff: true,
		Duration: 30 * time.Second, ExpiresAt: time.Now().Add(15 * time.Second),
	})
	_ = drainCaster()
	_ = drainEnemy()
	stealSk := &SkillDef{
		ID: 9203, InxName: "StealTest", EffectType: SE_DISPEL,
		Specials: [5]SkillSpecialEntry{{Index: SS_STEALENCHANT, Value: 1000}},
	}
	h.resolveSkillBlastOnEntity(caster, enemy, stealSk, 0, 0)
	if enemy.HasAbState(abGood.ID) {
		t.Fatal("SS_STEALENCHANT debió remover el buff del enemigo")
	}
	stolenSt := caster.GetAbState(abGood.ID)
	if stolenSt == nil || stolenSt.EnchantFrom != EF_JUSTENCHANTSTEALENCHANT {
		t.Fatalf("SS_STEALENCHANT debió transferir el buff al caster con EF_JUSTENCHANTSTEALENCHANT, got %+v", stolenSt)
	}
	cPkts := drainCaster()
	ePkts := drainEnemy()
	if inf := findPacketsByOp(cPkts, protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD); len(inf) == 0 || len(inf[0].Payload) != 8 {
		t.Fatalf("SS_STEALENCHANT caster debe recibir 0x2429 de 8 bytes exactos, got %v", inf)
	}
	if rst := findPacketsByOp(ePkts, protocol.PROTO_NC_BAT_ABSTATERESET_CMD); len(rst) == 0 || len(rst[0].Payload) != 6 {
		t.Fatalf("SS_STEALENCHANT debe emitir 0x2428 de 6 bytes exactos, got %v", rst)
	}
	if setAoi := findPacketsByOp(ePkts, protocol.PROTO_NC_BAT_ABSTATESET_CMD); len(setAoi) == 0 || len(setAoi[0].Payload) != 6 {
		t.Fatalf("SS_STEALENCHANT AOI debe emitir 0x2427 de 6 bytes exactos, got %v", setAoi)
	}

	// 4. PowerDrain01 real (SS_THHPUP=490, SS_HPUPRATE=1000): NO es IsHealSkill; daña al enemigo y cura al CASTER
	powerDrain := ds.SkillCatalog.GetByInx("PowerDrain01")
	if powerDrain == nil {
		t.Fatal("PowerDrain01 no encontrada en ActiveSkill.shn")
	}
	if powerDrain.IsHealSkill() {
		t.Fatal("PowerDrain01 NO debe clasificarse como IsHealSkill()")
	}
	caster.Char.CurHP = 500
	mob := spawnTestMob(zMap, 3010, 1020, 1000, 3000)
	mobHPBefore := mob.CurHP
	pdRes, _ := h.resolveSkillBlastOnEntity(caster, mob, powerDrain, 0, 0)
	if pdRes.IsHeal || mob.CurHP >= mobHPBefore {
		t.Fatalf("PowerDrain01 debe dañar al mob (no curarlo): isHeal=%v mobHP=%d/%d", pdRes.IsHeal, mob.CurHP, mobHPBefore)
	}
	if caster.Char.CurHP != 500+490 {
		t.Fatalf("PowerDrain01 debe curar al caster en +490: CurHP=%d, want 990", caster.Char.CurHP)
	}

	// 5. ECrabAtkSkill real (SE_PYRATEDAMAGE=15, SS_HPRATE=39=700): 70% MaxHP de daño (no curación)
	ecrab := ds.SkillCatalog.GetByInx("ECrabAtkSkill")
	if ecrab == nil {
		t.Fatal("ECrabAtkSkill no encontrada en ActiveSkill.shn")
	}
	if ecrab.IsHealSkill() {
		t.Fatal("ECrabAtkSkill NO debe clasificarse como IsHealSkill()")
	}
	enemy.MaxHP, enemy.Char.CurHP = 2000, 2000
	ecRes, _ := h.resolveSkillBlastOnEntity(caster, enemy, ecrab, 0, 0)
	if ecRes.IsHeal || ecRes.Damage != 1400 {
		t.Fatalf("ECrabAtkSkill debe infligir 70%% MaxHP=1400 de daño: got isHeal=%v dmg=%d", ecRes.IsHeal, ecRes.Damage)
	}
}

// TestFase29G1_Displacement_WiredInCast verifica ExecuteSkillDisplacement cableado en finishObjSkillCast / finishFldSkillCast:
//   - SS_WARPING / SS_TELEPORT / SS_EXT_SUDDEN_SLASH emiten 0x4828 (20B)
//   - SS_JUMP / SS_JWALK emiten 0x482D (21B)
func TestFase29G1_Displacement_WiredInCast(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)
	defer zMap.gameLoop.Stop()

	caster, client, drainCaster := newFase29DTestPlayerAndClient(t, h, zMap, "Jumper", 1000, 1000)
	jumpSk := &SkillDef{
		ID: 9301, InxName: "JumpTest", EffectType: SE_DEFAULT, Range: 400, DemandType: DT_NONE,
		Specials: [5]SkillSpecialEntry{{Index: SS_JUMP, Value: 1}},
	}
	ds.SkillCatalog.ByID[jumpSk.ID] = jumpSk
	_ = drainCaster()

	h.handleSkillBashFldCastReq(client, makeFldCastPacket(jumpSk.ID, 1120, 1000))
	if caster.Char.XPos != 1120 {
		t.Fatalf("SS_JUMP vía FLD cast debió mover caster.XPos a 1120, got %d", caster.Char.XPos)
	}
	jumpPkts := findPacketsByOp(drainCaster(), protocol.PROTO_NC_SKILL_JUMP_CMD)
	if len(jumpPkts) == 0 || len(jumpPkts[0].Payload) != 21 {
		t.Fatalf("SS_JUMP debe emitir PROTO_NC_SKILL_JUMP_CMD (0x482D) de 21 bytes exactos, got %v", jumpPkts)
	}

	warpSk := &SkillDef{
		ID: 9302, InxName: "WarpTest", EffectType: SE_TELEPORT, Range: 400, DemandType: DT_NONE,
		Specials: [5]SkillSpecialEntry{{Index: SS_WARPING, Value: 1}},
	}
	ds.SkillCatalog.ByID[warpSk.ID] = warpSk
	_ = drainCaster()

	h.handleSkillBashFldCastReq(client, makeFldCastPacket(warpSk.ID, 1250, 1000))
	if caster.Char.XPos != 1250 {
		t.Fatalf("SS_WARPING vía FLD cast debió mover caster.XPos a 1250, got %d", caster.Char.XPos)
	}
	warpPkts := findPacketsByOp(drainCaster(), protocol.PROTO_NC_SKILL_WARP_CMD)
	if len(warpPkts) == 0 || len(warpPkts[0].Payload) != 20 {
		t.Fatalf("SS_WARPING debe emitir PROTO_NC_SKILL_WARP_CMD (0x4828) de 20 bytes exactos, got %v", warpPkts)
	}
}

// TestFase29G1_RealSubAbStateActors_CritStun_And_LPWire verifica:
//   - Auto-activación de actores reales desde data/SubAbState.shn sin inyección manual de flags
//   - roe_CriticalStun (0x00500070 -> 0x133 StaCommonStun02)
//   - SelfRevive emite 0x4829 (0 bytes) y no 0x481E (2 bytes)
//   - WriteDetailedInfoExtra y buildTargetInfoPacket serializan EffectiveMaxLP / CurLP reales
func TestFase29G1_RealSubAbStateActors_CritStun_And_LPWire(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)
	defer zMap.gameLoop.Stop()

	buildFromRealSub := func(subInx string) *ActiveAbState {
		sub := ds.SkillCatalog.LookupSubAbState(subInx, 1)
		if sub == nil {
			t.Fatalf("SubAbState '%s' no encontrado en data/SubAbState.shn", subInx)
		}
		st := &ActiveAbState{
			ID:        100,
			Name:      subInx,
			StateType: uint16(sub.Type),
			SubType:   uint16(sub.SubType),
			Actions:   sub.Actions,
		}
		applySubAbStateActions(st, sub.Actions, 2000)
		return st
	}

	if st := buildFromRealSub("SubStaBombShot"); !st.IsBomb || HasDotEffect(st) {
		t.Fatalf("SubStaBombShot debe ser IsBomb=true y HasDotEffect=false: %+v", st)
	}
	if st := buildFromRealSub("SubStaBurnPainFoe"); !st.IsAreaDamage || HasDotEffect(st) {
		t.Fatalf("SubStaBurnPainFoe debe ser IsAreaDamage=true y HasDotEffect=false: %+v", st)
	}
	if st := buildFromRealSub("SubStaDelCastTime"); !st.DelCastTime {
		t.Fatalf("SubStaDelCastTime (Type=118) debe activar DelCastTime=true")
	}
	if st := buildFromRealSub("SubStaKarenCaptivate"); !st.IsCaptivate {
		t.Fatalf("SubStaKarenCaptivate (Type=70) debe activar IsCaptivate=true")
	}
	if st := buildFromRealSub("SubStaVacant"); !st.IsOneUseSilence {
		t.Fatalf("SubStaVacant (Type=88) debe activar IsOneUseSilence=true")
	}
	if st := buildFromRealSub("SubStaCrossCastingCoolTime"); !st.IgnoreCoolTime {
		t.Fatalf("SubStaCrossCastingCoolTime (Type=31) debe activar IgnoreCoolTime=true")
	}
	if st := buildFromRealSub("SubStaNotTarget"); !st.IsCannotTarget {
		t.Fatalf("SubStaNotTarget (Type=105) debe activar IsCannotTarget=true")
	}
	if st := buildFromRealSub("SubStaMagicSafeGuard"); st.ShieldHP != 2000 || st.LPAmount != 0 {
		t.Fatalf("SubStaMagicSafeGuard (Type=115, SAA=113) debe otorgar ShieldHP=2000 (no LPAmount): shield=%d lp=%d", st.ShieldHP, st.LPAmount)
	}
	if st := buildFromRealSub("SubStaLightArmor"); st.DmgDownRate != 500 || st.ShieldHP != 1000 {
		t.Fatalf("SubStaLightArmor (Type=116, SubType=2) debe otorgar ShieldHP=1000 y DmgDownRate=500: shield=%d down=%d", st.ShieldHP, st.DmgDownRate)
	}
	if st := buildFromRealSub("SubStaHideWC"); st.AttackCount != 1 || st.MonsterStick || st.TotalDamageRate != 2000 || st.DamageRate != 0 {
		t.Fatalf("SubStaHideWC (Type=106) debe fijar AttackCount=1, MonsterStick=false, TotalDamageRate=2000, DamageRate=0: %+v", st)
	}
	if st := buildFromRealSub("SubStaEglack04"); !st.IsMagicFieldActor || st.SetActiveSkill != 29408 {
		t.Fatalf("SubStaEglack04 (Type=107) debe activar IsMagicFieldActor=true y SetActiveSkill=29408: %+v", st)
	}
	if st := buildFromRealSub("SubStaMobMRS01"); st.MaImmuneRate != 1000 {
		t.Fatalf("SubStaMobMRS01 (Type=104) debe fijar MaImmuneRate=1000, got %d", st.MaImmuneRate)
	}
	if st := buildFromRealSub("SubStaMobACS01"); st.PyImmuneRate != 1000 {
		t.Fatalf("SubStaMobACS01 (Type=104) debe fijar PyImmuneRate=1000, got %d", st.PyImmuneRate)
	}
	if st := buildFromRealSub("SubStaRestore"); st.ConHealAmount <= 0 || st.HealAmountMod != 0 {
		t.Fatalf("SubStaRestore HoT no debe duplicar en HealAmountMod: conHeal=%d mod=%d", st.ConHealAmount, st.HealAmountMod)
	}

	// Verificar roe_CriticalStun (0x00500070 -> 0x133 StaCommonStun02)
	p, _, drainP := newFase29DTestPlayerAndClient(t, h, zMap, "CritHero", 1000, 1000)
	mob := spawnTestMob(zMap, 3050, 1020, 1000, 5000)
	resCrit := ROEEvaluate(ROENormalPY, ROEArg{
		Attacker:  p,
		Defender:  mob,
		ForceHit:  true,
		ForceCrit: true,
		RandFn:    func(n int) int { return 0 }, // < 200 -> dispara CriticalStun
	}, ds)
	if !resCrit.IsCrit || !resCrit.TriggerCritStun {
		t.Fatalf("esperado TriggerCritStun=true en crítico con roll=0: %+v", resCrit)
	}
	if !h.ApplyCriticalStunIfTriggered(zMap, p, mob, resCrit) {
		t.Fatal("ApplyCriticalStunIfTriggered debió aplicar AbState 0x133 al mob")
	}
	if mob.ActiveStates[CriticalStunAbStateID] == nil {
		t.Fatalf("mob debe tener activo AbState 0x%X (StaCommonStun02)", CriticalStunAbStateID)
	}

	// Verificar SelfRevive emite PROTO_NC_SKILL_SOMEONEREVAVALTOME_CMD (0x4829, 0B) y NO 0x481E
	p.AddAbState(&ActiveAbState{ID: 777, Name: "StaRebirth", StateType: SubAbTypeSelfRevive, IsSelfRevive: true, ReviveHealRate: 600, ExpiresAt: time.Now().Add(time.Minute)})
	_ = drainP()
	trig, _ := TriggerPlayerKilledAbStateActors(h, zMap, p)
	if !trig {
		t.Fatal("SelfRevive debió dispararse")
	}
	pkts := drainP()
	if revPrompt := findPacketsByOp(pkts, protocol.PROTO_NC_SKILL_SOMEONEREVAVALTOME_CMD); len(revPrompt) == 0 || len(revPrompt[0].Payload) != 0 {
		t.Fatalf("SelfRevive debe emitir 0x4829 con 0 bytes, got %v", revPrompt)
	}
	if wrongRev := findPacketsByOp(pkts, protocol.PROTO_NC_SKILL_REVIVE_CMD); len(wrongRev) > 0 {
		t.Fatalf("SelfRevive NO debe emitir 0x481E (revive ack 12B)")
	}

	// Verificar LP real en PROTO_NC_BAT_TARGETINFO_CMD (buildTargetInfoPacket)
	p.BaseLP = 150
	p.MaxLP = 150
	p.AbLPAmount = 25
	p.CurLP = 95
	tgtPkt := buildTargetInfoPacket(1, p.MapObjectID, p)
	raw := tgtPkt.Data()[2:] // saltar opcode 2B
	// Layout TARGETINFO_CMD payload: Order(1)+Handle(2)+CurHP(4)+MaxHP(4)+CurSP(4)+MaxSP(4)+CurLP(4)+MaxLP(4)...
	gotCurLP := binary.LittleEndian.Uint32(raw[19:23])
	gotMaxLP := binary.LittleEndian.Uint32(raw[23:27])
	if gotCurLP != 95 || gotMaxLP != 175 {
		t.Fatalf("TARGETINFO_CMD CurLP=%d MaxLP=%d, want 95/175", gotCurLP, gotMaxLP)
	}
}
