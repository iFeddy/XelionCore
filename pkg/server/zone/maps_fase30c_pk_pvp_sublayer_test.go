package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func setupFase30CHandler(t *testing.T) (*Handler, *DataStore, *MapManager) {
	t.Helper()
	ds := loadFase30DataStore(t)
	mm := NewMapManager(ds.FieldStore)
	mm.SetBlockStore(ds.BlockInfo)
	mm.SetDataStore(ds)
	h := NewHandler(nil, nil, ds.ClassStore, ds.FieldStore, ds.ChkEngine)
	h.mapManager = mm
	h.SetDataStore(ds)
	mm.SetHandler(h)
	t.Cleanup(func() { mm.StopAll() })
	return h, ds, mm
}

func makePvPPlayer(t *testing.T, h *Handler, zMap *ZoneMap, id int, name string, x, y int, level byte) (*ZonePlayer, *aoiCaptureConn) {
	t.Helper()
	cli, conn := newCaptureClient30(t)
	ch := &database.Character{
		ID:    id,
		Name:  name,
		Job:   1,
		Level: level,
		CurHP: 1000,
		CurSP: 500,
		XPos:  x,
		YPos:  y,
		TCharacter: database.TCharacter{
			Strength:   30,
			Constitute: 20,
			Dexterity:  20,
		},
	}
	p := &ZonePlayer{
		Client:     cli,
		Char:       ch,
		CurrentMap: zMap,
		State:      1,
		MaxHP:      1000,
		MaxSP:      500,
		Str:        30,
		End:        20,
		Dex:        20,
	}
	p.RecalculateBaseVitals(h.dataStore)
	if p.MaxHP < 1000 {
		p.MaxHP = 1000
	}
	p.Char.CurHP = p.MaxHP
	h.mu.Lock()
	h.players[cli] = p
	h.mu.Unlock()
	zMap.AssignObjectID(p)
	return p, conn
}

func TestMapsFase30C_LoginCompleteEmitsPvPZonePacketsAndImmortalSec(t *testing.T) {
	h, _, mm := setupFase30CHandler(t)

	// 1. Free Battle Zone (Fbattle01) & Abyss (ValDn02): deben emitir 0x1827, 0x1818 (PARTYBATTLEZONE_ON), 0x182B y aplicar AbState 0x123
	for _, mapName := range []string{"Fbattle01", "ValDn02"} {
		zMap := mm.GetOrCreateMap(mapName)
		p, conn := makePvPPlayer(t, h, zMap, 4001, "FBUser", 1000, 1000, 50)
		h.handleClientReady(p.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGINCOMPLETE_CMD).Data()))

		pkts := drainCaptured30(t, conn)
		var sawAttr, sawPartyBattle, sawRevive bool
		for _, pkt := range pkts {
			switch pkt.OpCode {
			case protocol.PROTO_NC_MAP_FIELD_ATTRIBUTE_CMD:
				sawAttr = true
				if len(pkt.Payload) != 4 {
					t.Errorf("%s: 0x1827 expected 4B, got %d", mapName, len(pkt.Payload))
				}
			case protocol.PROTO_NC_MAP_PARTYBATTLEZONE_ON_CMD:
				sawPartyBattle = true
			case protocol.PROTO_NC_MAP_KQTEAMBATTLEZONE_ON_CMD:
				t.Errorf("%s: unexpected PROTO_NC_MAP_KQTEAMBATTLEZONE_ON_CMD (0x1828) on non-TeamPVPKQ map", mapName)
			case protocol.PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD:
				sawRevive = true
				if len(pkt.Payload) != 1 || pkt.Payload[0] != 1 {
					t.Errorf("%s: 0x182B expected 1B=1, got %v", mapName, pkt.Payload)
				}
			}
		}
		if !sawAttr || !sawPartyBattle || !sawRevive {
			t.Errorf("%s: missing login mode packets: 0x1827=%v 0x1818=%v 0x182B=%v", mapName, sawAttr, sawPartyBattle, sawRevive)
		}
		if zMap.FieldEntry != nil && zMap.FieldEntry.ImmortalSec > 0 && !p.HasAbState(0x123) {
			t.Errorf("%s: expected AbState 0x123 (ImmortalSec=%dms) applied on login", mapName, zMap.FieldEntry.ImmortalSec)
		}
	}

	// 2. FreePKZone (KDHBat1): debe emitir 0x1812 (FREEPKZONE_ON), y SetFreePKActive(false/true) emite 0x1813/0x1812
	kdMap := mm.GetOrCreateMap("KDHBat1")
	kdMap.KQScriptActive = true // KQ activa para que sp_EscapeFromEmptyKQ no expulse a Roumen
	pKD, connKD := makePvPPlayer(t, h, kdMap, 4002, "KDUser", 1000, 1000, 50)
	h.handleClientReady(pKD.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGINCOMPLETE_CMD).Data()))
	pktsKD := drainCaptured30(t, connKD)
	sawFreePK := false
	for _, pkt := range pktsKD {
		if pkt.OpCode == protocol.PROTO_NC_MAP_FREEPKZONE_ON_CMD {
			sawFreePK = true
		}
	}
	if !sawFreePK {
		t.Errorf("KDHBat1: expected PROTO_NC_MAP_FREEPKZONE_ON_CMD (0x1812) on login")
	}

	// Toggle dinámico vía bridge cSetFreeBattle (SetFreeBattleMap)
	kdMap.worldBridge.SetFreeBattleMap(kdMap.MapID, false)
	pktsOff := drainCaptured30(t, connKD)
	sawOff := false
	for _, pkt := range pktsOff {
		if pkt.OpCode == protocol.PROTO_NC_MAP_FREEPKZONE_OFF_CMD {
			sawOff = true
		}
	}
	if !sawOff {
		t.Errorf("SetFreeBattleMap(false): expected PROTO_NC_MAP_FREEPKZONE_OFF_CMD (0x1813)")
	}

	// Toggle vía comando GM &SetPVP 1
	pKD.Char.AdminLevel = 100
	if !h.handleGMCommand(pKD, "&SetPVP 1") {
		t.Errorf("&SetPVP 1 was not handled as GM command")
	}
	pktsOn := drainCaptured30(t, connKD)
	sawOn := false
	for _, pkt := range pktsOn {
		if pkt.OpCode == protocol.PROTO_NC_MAP_FREEPKZONE_ON_CMD {
			sawOn = true
		}
	}
	if !sawOn {
		t.Errorf("&SetPVP 1: expected PROTO_NC_MAP_FREEPKZONE_ON_CMD (0x1812)")
	}

	// 3. Instancia con IndunLevel < ILT_MAX: debe emitir 0x182C (INDUN_LEVEL_VIEW)
	instMap := mm.CreateInstanceMap("AdlF", "adlf_30c_lvl", "ID", 1, 1800, "")
	instMap.IndunLevel = ILT_NORMAL
	pInst, connInst := makePvPPlayer(t, h, instMap, 4003, "InstUser", 1000, 1000, 80)
	h.handleClientReady(pInst.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGINCOMPLETE_CMD).Data()))
	pktsInst := drainCaptured30(t, connInst)
	sawIndunLvl := false
	for _, pkt := range pktsInst {
		if pkt.OpCode == protocol.PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD && len(pkt.Payload) == 4 {
			if binary.LittleEndian.Uint32(pkt.Payload) == uint32(ILT_NORMAL) {
				sawIndunLvl = true
			}
		}
	}
	if !sawIndunLvl {
		t.Errorf("Instance with ILT_NORMAL: expected PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD (0x182C) with level=1")
	}
}

func TestMapsFase30C_FreeBattleCombatAutoAoEMagicFieldAndPartyAlly(t *testing.T) {
	h, _, mm := setupFase30CHandler(t)
	fbMap := mm.GetOrCreateMap("Fbattle01")

	p1, _ := makePvPPlayer(t, h, fbMap, 4101, "FighterA", 1000, 1000, 60)
	p2, _ := makePvPPlayer(t, h, fbMap, 4102, "FighterB", 1030, 1000, 60)
	fbMap.AddPlayer(p1)
	fbMap.AddPlayer(p2)

	// Sin party en Fbattle01: son enemigos (IsEnemyPlayer == true)
	if !CanAttackPlayer(p1, p2, fbMap) {
		t.Fatalf("Fbattle01: expected 2 solo players to be enemies (CanAttackPlayer=true)")
	}

	// 1. Auto-ataque hace daño real a p2
	hpBefore := p2.Char.CurHP
	p1.IsAutoAttacking = true
	p1.TargetHandle = p2.MapObjectID
	setGMStaticDamage(p1.Char.ID, 120)
	defer setGMStaticDamage(p1.Char.ID, 0)
	h.ExecuteAutoAttack(p1, time.Now())
	if p2.Char.CurHP >= hpBefore {
		t.Errorf("Fbattle01 auto-attack: expected p2 HP to drop below %d, got %d", hpBefore, p2.Char.CurHP)
	}

	// 2. Skill AoE (selectAoEEnemyPlayers + finishFldSkillCast) daña a p2
	hpBeforeAoE := p2.Char.CurHP
	aoeSkill := &SkillDef{ID: 9901, InxName: "TestAoEPvP", Area: 400, TargetNumber: 5, MinWC: 100, MaxWC: 100, SkillDegree: 360}
	h.finishFldSkillCast(p1, aoeSkill.ID, 1020, 1000, aoeSkill, 0, 0, 0, 0, 0, 0, time.Now())
	if p2.Char.CurHP >= hpBeforeAoE {
		t.Errorf("Fbattle01 AoE skill: expected p2 HP to drop below %d, got %d", hpBeforeAoE, p2.Char.CurHP)
	}

	// 3. ShineMagicField tick daña a p2
	hpBeforeMF := p2.Char.CurHP
	mf := &ActiveMagicField{
		Handle:    MagicFieldHandleMin,
		Caster:    p1,
		SkillDef:  aoeSkill,
		X:         1020,
		Y:         1000,
		Radius:    200,
		CastIndex: 1,
	}
	fbMap.executeMagicFieldTick(mf)
	if p2.Char.CurHP >= hpBeforeMF {
		t.Errorf("Fbattle01 ShineMagicField: expected p2 HP to drop below %d, got %d", hpBeforeMF, p2.Char.CurHP)
	}

	// 4. Misma Party en Fbattle01: NO son enemigos y no se dañan
	p1.PartyID = 777
	p2.PartyID = 777
	if CanAttackPlayer(p1, p2, fbMap) {
		t.Errorf("Fbattle01 same party: expected CanAttackPlayer=false")
	}
	hpAlly := p2.Char.CurHP
	p1.IsAutoAttacking = true
	p1.TargetHandle = p2.MapObjectID
	h.ExecuteAutoAttack(p1, time.Now())
	if p2.Char.CurHP != hpAlly {
		t.Errorf("Fbattle01 same party: ally should take 0 damage, went %d -> %d", hpAlly, p2.Char.CurHP)
	}

	// 5. En Rou (town normal): sin duelo ni guerra, ningún jugador puede dañar a otro
	rouMap := mm.GetOrCreateMap("Rou")
	r1, _ := makePvPPlayer(t, h, rouMap, 4103, "TownA", 4134, 6488, 60)
	r2, _ := makePvPPlayer(t, h, rouMap, 4104, "TownB", 4150, 6488, 60)
	rouMap.AddPlayer(r1)
	rouMap.AddPlayer(r2)
	if CanAttackPlayer(r1, r2, rouMap) {
		t.Errorf("Rou town: expected CanAttackPlayer=false between normal players")
	}
}

func TestMapsFase30C_SubLayerAndExpLossAbyss(t *testing.T) {
	h, ds, mm := setupFase30CHandler(t)
	valMap := mm.GetOrCreateMap("ValDn02")

	p1, _ := makePvPPlayer(t, h, valMap, 4201, "AbyssVictim", 1000, 1000, 50)
	p2, _ := makePvPPlayer(t, h, valMap, 4202, "AbyssAdmin", 1020, 1000, 50)

	// SubLayer AdminHide (0x120) y Observer (0x121): Base no ve ni puede atacar
	p2.AddAbState(&ActiveAbState{ID: 0x120, ExpiresAt: time.Now().Add(time.Minute)})
	if SubLayerCanSee(p1, p2, valMap) {
		t.Errorf("Base player should NOT see AdminHide (0x120) player")
	}
	if CanAttackPlayer(p1, p2, valMap) {
		t.Errorf("Base player should NOT attack AdminHide (0x120) player")
	}
	p2.RemoveAbState(0x120)
	p2.AddAbState(&ActiveAbState{ID: 0x121, ExpiresAt: time.Now().Add(time.Minute)})
	if SubLayerCanSee(p1, p2, valMap) {
		t.Errorf("Base player should NOT see Observer (0x121) player")
	}
	if CanAttackPlayer(p1, p2, valMap) {
		t.Errorf("Base player should NOT attack Observer (0x121) player")
	}

	// ExpLoss PK en ValDn02 (byPlayer = 1000 -> 1% de (nextLvExp - curLvExp))
	curLvExp, nextLvExp := ds.CombatStore.GetExpProgression(50)
	if nextLvExp <= curLvExp {
		t.Fatalf("CombatStore level 50->51 exp invalid: cur=%d next=%d", curLvExp, nextLvExp)
	}
	p1.Char.TCharacterState.Exp = curLvExp + (nextLvExp-curLvExp)/2
	expectedLoss := (uint64(nextLvExp-curLvExp) / 100) * uint64(valMap.FieldEntry.ExpLoss.ByPlayer) / 1000
	gotLoss := ApplyDeathExpLoss(h, p1, true)
	if gotLoss != expectedLoss || gotLoss == 0 {
		t.Errorf("ValDn02 PK ExpLoss: expected %d, got %d (byPlayer=%d)", expectedLoss, gotLoss, valMap.FieldEntry.ExpLoss.ByPlayer)
	}
}
