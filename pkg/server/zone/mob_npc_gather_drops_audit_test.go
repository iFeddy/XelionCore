package zone

import (
	"encoding/binary"
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/mobregen"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func newAuditTestClient(t *testing.T) (*aoiCaptureConn, *network.Client) {
	t.Helper()
	conn := &aoiCaptureConn{}
	cli, err := network.NewClient(conn, nil)
	if err != nil {
		t.Fatalf("network.NewClient: %v", err)
	}
	return conn, cli
}

func auditFindByOpcode(t *testing.T, conn *aoiCaptureConn, opcode uint16) [][]byte {
	t.Helper()
	var out [][]byte
	for _, pkt := range decodeCapturedPackets(t, conn.buf.Bytes()) {
		if pkt.OpCode == opcode {
			out = append(out, pkt.Payload)
		}
	}
	return out
}

func auditClearConn(conn *aoiCaptureConn) {
	conn.buf.Reset()
}

func TestAuditParity_GatherSHN_MobTypesAndTools(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	gc := ds.GatherCatalog
	if gc == nil || len(gc.Entries) != 6 {
		t.Fatalf("expected 6 Gather.shn entries, got %+v", gc)
	}

	// 1. Verificar mapeo oficial de ShineMob::so_mob_CanGathered (0x0046AF50):
	//    MobType 8/22 = Mining, 9/21 = Herbing, 10 = WoodCutting, 11 (GuildGate) & 0/1/4 = NO recolectable
	if gType, ok := GatherTypeForMobType(8); !ok || gType != GatherTypeMining {
		t.Fatalf("MobType 8 expected Mining(1), got (%d,%v)", gType, ok)
	}
	if gType, ok := GatherTypeForMobType(22); !ok || gType != GatherTypeMining {
		t.Fatalf("MobType 22 expected Mining(1), got (%d,%v)", gType, ok)
	}
	if gType, ok := GatherTypeForMobType(9); !ok || gType != GatherTypeHerbing {
		t.Fatalf("MobType 9 expected Herbing(0), got (%d,%v)", gType, ok)
	}
	if gType, ok := GatherTypeForMobType(21); !ok || gType != GatherTypeHerbing {
		t.Fatalf("MobType 21 expected Herbing(0), got (%d,%v)", gType, ok)
	}
	if gType, ok := GatherTypeForMobType(10); !ok || gType != GatherTypeWoodCutting {
		t.Fatalf("MobType 10 expected WoodCutting(2), got (%d,%v)", gType, ok)
	}
	for _, nonGather := range []int{0, 1, 4, 6, 11} {
		if _, ok := GatherTypeForMobType(nonGather); ok {
			t.Fatalf("MobType %d must NOT be gatherable", nonGather)
		}
	}

	// 2. Mining exige herramienta (Pickaxe / MinerPickaxe / AlchemistPickaxe / Kebypick)
	pickaxeInfo, okPick := ds.ItemStore.GetItemInfoByName("Pickaxe")
	if !okPick || pickaxeInfo == nil {
		t.Fatal("Pickaxe not found in ItemInfo.shn")
	}
	if picker, code := gc.CanGather(8, func(uint16) bool { return false }); code != ErrGatherNoTool || picker != 0xFFFF {
		t.Fatalf("Mining without pickaxe: got picker=%d code=0x%04X, want 0xFFFF / 0x0B0C", picker, code)
	}
	if picker, code := gc.CanGather(8, func(id uint16) bool { return id == pickaxeInfo.ID }); code != ErrGatherSuccess || picker != pickaxeInfo.ID {
		t.Fatalf("Mining with Pickaxe(%d): got picker=%d code=0x%04X, want %d / 0x0B01", pickaxeInfo.ID, picker, code, pickaxeInfo.ID)
	}
	if picker, code := gc.CanGather(9, func(uint16) bool { return false }); code != ErrGatherSuccess || picker != 0xFFFF {
		t.Fatalf("Herbing: got picker=%d code=0x%04X, want 0xFFFF / 0x0B01", picker, code)
	}
	if picker, code := gc.CanGather(10, func(uint16) bool { return false }); code != ErrGatherSuccess || picker != 0xFFFF {
		t.Fatalf("WoodCutting: got picker=%d code=0x%04X, want 0xFFFF / 0x0B01", picker, code)
	}

	// 3. Flujo handler completo: rechazar Slime (MobType 4), permitir Herb (MobType 9) y validar estados
	repo := database.NewMemoryCharacterRepository()
	h := &Handler{dataStore: ds, itemStore: ds.ItemStore, charRepo: repo, players: make(map[*network.Client]*ZonePlayer)}
	zm := NewZoneMap(1, "Eld", "Elderine")
	zm.SetDataStore(ds)
	zm.SetHandler(h)

	conn, client := newAuditTestClient(t)
	p := &ZonePlayer{
		Client:      client,
		MapObjectID: 100,
		CurrentMap:  zm,
		State:       1,
		Char:        &database.Character{ID: 100, Name: "Gatherer", Level: 10, XPos: 500, YPos: 500},
	}
	h.players[client] = p
	zm.AddPlayer(p)

	slime := NewZoneMonster(2001, 0, "Slime", "Eld", 510, 500, 0, 1, 50, 0, 1, 1, 1, 2, 1, 1, 5)
	slime.MobType = 4
	zm.AddMonster(slime)

	herb := NewZoneMonster(2002, 50, "Herb1", "Eld", 515, 500, 0, 1, 10, 0, 1, 1, 0, 0, 0, 0, 0)
	herb.MobType = 9
	zm.AddMonster(herb)

	// Intentar recolectar Slime -> 0x0B02 (NO debe iniciar ni matar)
	reqSlime := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_GATHERSTART_REQ)
	reqSlime.WriteUint16(slime.Handle)
	auditClearConn(conn)
	h.handleGatherStart(client, protocol.NewPacket(reqSlime.Data()))
	acks := auditFindByOpcode(t, conn, protocol.PROTO_NC_ACT_GATHERSTART_ACK)
	if len(acks) != 1 || len(acks[0]) < 6 {
		t.Fatalf("expected 1 GATHERSTART_ACK for Slime, got %d", len(acks))
	}
	if errCode := binary.LittleEndian.Uint16(acks[0][4:6]); errCode != ErrGatherInvalidObject {
		t.Fatalf("Slime gather errCode=0x%04X, want 0x%04X", errCode, ErrGatherInvalidObject)
	}
	if p.GatheringObj != 0 || slime.IsDead {
		t.Fatal("Slime must never enter gathering or die from gather")
	}

	// Recolectar Herb -> éxito (0x0B01) + doble inicio -> 0x0B05 + completar -> 0x0B01 y Herb muerto
	reqHerb := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_GATHERSTART_REQ)
	reqHerb.WriteUint16(herb.Handle)
	auditClearConn(conn)
	h.handleGatherStart(client, protocol.NewPacket(reqHerb.Data()))
	acks = auditFindByOpcode(t, conn, protocol.PROTO_NC_ACT_GATHERSTART_ACK)
	if len(acks) != 1 || binary.LittleEndian.Uint16(acks[0][4:6]) != ErrGatherSuccess {
		t.Fatalf("Herb gather start failed: %+v", acks)
	}
	if p.GatheringObj != herb.Handle {
		t.Fatalf("expected GatheringObj=%d, got %d", herb.Handle, p.GatheringObj)
	}
	// Segundo inicio mientras ya recolecta -> 0x0B05
	auditClearConn(conn)
	h.handleGatherStart(client, protocol.NewPacket(reqHerb.Data()))
	acks = auditFindByOpcode(t, conn, protocol.PROTO_NC_ACT_GATHERSTART_ACK)
	if len(acks) != 1 || binary.LittleEndian.Uint16(acks[0][4:6]) != ErrGatherAlreadyGathering {
		t.Fatalf("double gather start expected 0x0B05, got %+v", acks)
	}

	auditClearConn(conn)
	h.handleGatherComplete(client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_ACT_GATHERCOMPLETE_REQ).Data()))
	compAcks := auditFindByOpcode(t, conn, protocol.PROTO_NC_ACT_GATHERCOMPLETE_ACK)
	if len(compAcks) != 1 || binary.LittleEndian.Uint16(compAcks[0][0:2]) != ErrGatherSuccess {
		t.Fatalf("Herb gather complete expected 0x0B01, got %+v", compAcks)
	}
	if !herb.IsDead || p.GatheringObj != 0 {
		t.Fatalf("expected Herb dead and GatheringObj cleared, dead=%v obj=%d", herb.IsDead, p.GatheringObj)
	}
}

func TestAuditParity_ReactionTypeSHN_And_NPCRoles(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	if ds.ReactionTypeCatalog == nil {
		t.Fatal("ReactionTypeCatalog is nil")
	}
	if ecode, ok := ds.ReactionTypeCatalog.Lookup(1, "LC_Machine"); !ok || ecode != 800000 {
		t.Fatalf("ReactionType(1, LC_Machine) = (%d,%v), want (800000,true)", ecode, ok)
	}

	repo := database.NewMemoryCharacterRepository()
	h := &Handler{
		dataStore: ds,
		itemStore: ds.ItemStore,
		npcStore:  ds.NPCStore,
		charRepo:  repo,
		players:   make(map[*network.Client]*ZonePlayer),
	}
	zm := NewZoneMap(2, "RouN", "Roumen")
	zm.SetDataStore(ds)
	zm.SetHandler(h)

	conn, client := newAuditTestClient(t)
	p := &ZonePlayer{
		Client:      client,
		MapObjectID: 101,
		CurrentMap:  zm,
		State:       1,
		Char:        &database.Character{ID: 101, Name: "NpcTester", Level: 20, XPos: 1000, YPos: 1000},
	}
	h.players[client] = p
	zm.AddPlayer(p)

	// 1. ReactionType.shn: LC_Machine emite 0x2072 con Ecode=800000; NPC común con MobID=1 NO emite 0x2072
	lcNpc := &ZoneNPC{Handle: 3001, MobID: 1, Name: "LC_Machine", Map: "RouN", X: 1010, Y: 1000, Menu: 1, Role: "NPCMenu", RoleArg: "ExchangeCoin"}
	plainNpc := &ZoneNPC{Handle: 3002, MobID: 1, Name: "PlainNPC", Map: "RouN", X: 1010, Y: 1000, Menu: 1}
	zm.mu.Lock()
	zm.npcs[lcNpc.Handle] = lcNpc
	zm.npcs[plainNpc.Handle] = plainNpc
	zm.mu.Unlock()

	clickLC := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NPCCLICK_CMD)
	clickLC.WriteUint16(lcNpc.Handle)
	auditClearConn(conn)
	h.handleActNPCClickCmd(client, protocol.NewPacket(clickLC.Data()))
	actPkts := auditFindByOpcode(t, conn, protocol.PROTO_NC_ACT_NPC_ACTION_CMD)
	if len(actPkts) != 1 || len(actPkts[0]) != 7 {
		t.Fatalf("LC_Machine click expected 1 0x2072 (7B), got %d", len(actPkts))
	}
	if ecode := binary.LittleEndian.Uint32(actPkts[0][3:7]); ecode != 800000 {
		t.Fatalf("LC_Machine 0x2072 nECode=%d, want 800000", ecode)
	}

	clickPlain := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NPCCLICK_CMD)
	clickPlain.WriteUint16(plainNpc.Handle)
	auditClearConn(conn)
	h.handleActNPCClickCmd(client, protocol.NewPacket(clickPlain.Data()))
	if got := len(auditFindByOpcode(t, conn, protocol.PROTO_NC_ACT_NPC_ACTION_CMD)); got != 0 {
		t.Fatalf("PlainNPC with MobID=1 must NOT emit bogus 0x2072 from NPCAction.json, got %d", got)
	}

	// 2. NPCRole_MenuOpen (NPCMenu): Guild(0x3C0C), ExchangeCoin(0xBC0C), RandomOption(0x3C0E), Ranking(0x3C10)
	menuCases := []struct {
		arg  string
		want uint16
	}{
		{"Guild", protocol.PROTO_NC_MENU_GUILDMENUOPEN_CMD},
		{"ExchangeCoin", protocol.PROTO_NC_GAMBLE_COIN_EXCHANGEMACHINE_UI_OPEN_CMD},
		{"RandomOption", protocol.PROTO_NC_MENU_RANDOMOPTION_CMD},
		{"Ranking", protocol.PROTO_NC_MENU_INDUNRANK_CMD},
	}
	for _, mc := range menuCases {
		auditClearConn(conn)
		h.openNPCRole(p, &ZoneNPC{Handle: 3010, Role: "NPCMenu", RoleArg: mc.arg})
		if got := len(auditFindByOpcode(t, conn, mc.want)); got != 1 {
			t.Errorf("NPCMenu/%s expected opcode 0x%04X, got %d packets", mc.arg, mc.want, got)
		}
	}

	// 3. StoreManager emite las 4 páginas (0..3) en Box 6 y marca AccountStorageOpen=true
	auditClearConn(conn)
	h.openNPCRole(p, &ZoneNPC{Handle: 3011, Role: "StoreManager"})
	if !p.AccountStorageOpen {
		t.Error("StoreManager must set AccountStorageOpen=true")
	}
	if got := len(auditFindByOpcode(t, conn, protocol.PROTO_NC_MENU_OPENSTORAGE_CMD)); got != 4 {
		t.Errorf("StoreManager expected 4 OPENSTORAGE_CMD pages, got %d", got)
	}
}

func TestAuditParity_ActionRangeFactorSHN(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	arc := ds.ActionRangeCatalog
	if arc == nil || len(arc.Entries) != 8 {
		t.Fatalf("expected 8 ActionRangeFactor.shn rows, got %+v", arc)
	}
	// Row 0: RangeType=0 (HP permille), [0, 200)
	if !arc.CheckRange(0, 150, 1000, 100, 100, 50) {
		t.Error("ActionRange 0 (HP 150/1000 = 150 < 200) expected true")
	}
	if arc.CheckRange(0, 200, 1000, 100, 100, 50) {
		t.Error("ActionRange 0 (HP 200/1000 = 200, half-open <200) expected false")
	}
	// Row 4: RangeType=4 (Level), [20, 49)
	if !arc.CheckRange(4, 100, 100, 100, 100, 25) {
		t.Error("ActionRange 4 (Level 25 in [20,49)) expected true")
	}
	if arc.CheckRange(4, 100, 100, 100, 100, 50) {
		t.Error("ActionRange 4 (Level 50 outside [20,49)) expected false")
	}
}

func TestAuditParity_BriefInfo_NoDuplicateMovers_InformLootingBit_And_Visible(t *testing.T) {
	zm := NewZoneMap(3, "Eld", "Elderine")
	h := &Handler{players: make(map[*network.Client]*ZonePlayer)}
	zm.SetHandler(h)

	conn, client := newAuditTestClient(t)
	p := &ZonePlayer{
		Client:      client,
		MapObjectID: 105,
		CurrentMap:  zm,
		State:       1,
		Char:        &database.Character{ID: 105, Name: "BriefTester", Level: 10, XPos: 200, YPos: 200},
	}
	h.players[client] = p
	zm.AddPlayer(p)

	// Registrar un Mover activo
	zm.mu.Lock()
	if zm.activeMovers == nil {
		zm.activeMovers = make(map[uint16]*ZoneMoverBrief)
	}
	zm.activeMovers[4001] = &ZoneMoverBrief{Handle: 4001, ID: 1, HP: 100, X: 200, Y: 200}
	zm.npcs[4002] = &ZoneNPC{Handle: 4002, MobID: 28, Name: "RouSmithJames", X: 210, Y: 200}
	zm.mu.Unlock()
	di := zm.SpawnMonsterDrop(100, 1, 1, 210, 200, 0, p.Char.ID, 30*time.Second, false, false, nil)

	// 1. SendNPCs y SendDroppedItems NO deben emitir 0x1C1B (PROTO_NC_BRIEFINFO_MOVER_CMD)
	auditClearConn(conn)
	zm.SendNPCs(p)
	zm.SendDroppedItems(p)
	if got := len(auditFindByOpcode(t, conn, protocol.PROTO_NC_BRIEFINFO_MOVER_CMD)); got != 0 {
		t.Fatalf("SendNPCs/SendDroppedItems must NOT emit duplicate 0x1C1B movers, got %d", got)
	}

	// 2. handleBriefInfoInform (0x1C01) sobre drop debe activar bit 0x08 (DropAttrLootingBit) para el dueño
	auditClearConn(conn)
	inf := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_INFORM_CMD)
	inf.WriteUint16(p.MapObjectID)
	inf.WriteUint16(protocol.PROTO_NC_BRIEFINFO_DROPEDITEM_CMD)
	inf.WriteUint16(di.Handle)
	h.handleBriefInfoInform(client, protocol.NewPacket(inf.Data()))
	dropPkts := auditFindByOpcode(t, conn, protocol.PROTO_NC_BRIEFINFO_DROPEDITEM_CMD)
	if len(dropPkts) != 1 || len(dropPkts[0]) != 15 {
		t.Fatalf("0x1C01 drop expected 1 15B packet, got %d", len(dropPkts))
	}
	if dropPkts[0][14]&DropAttrLootingBit == 0 {
		t.Fatalf("0x1C01 drop for owner must set DropAttrLootingBit (0x08), got attr=0x%02X", dropPkts[0][14])
	}

	// 3. Mob con Visible == false NO debe enviarse por SendMobs ni 0x1C01
	invis := NewZoneMonster(4005, 1, "HiddenMob", "Eld", 220, 200, 0, 1, 100, 0, 1, 1, 1, 2, 1, 1, 10)
	invis.Visible = false
	zm.AddMonster(invis)
	auditClearConn(conn)
	zm.SendMobs(p, []*ZoneMonster{invis})
	if got := len(auditFindByOpcode(t, conn, protocol.PROTO_NC_BRIEFINFO_MOB_CMD)); got != 0 {
		t.Fatalf("Visible=false mob must NOT be sent in SendMobs, got %d", got)
	}
}

func TestAuditParity_MobRespawnResets_KillAbleCheat_And_WeaponSP(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	zm := NewZoneMap(4, "Eld", "Elderine")
	zm.SetDataStore(ds)

	tmpl := ds.MobCatalog.ByInx["kdsoccer_ball"]
	if tmpl == nil {
		t.Fatal("KDSoccer_Ball template missing")
	}
	mob := zm.SpawnMobFromTemplate(tmpl, 300, 300, 0, "", 10, false)
	mob.AnimationLevel = 3
	mob.RegenAniComplete = true
	mob.IsDead = true

	zm.respawnMonster(mob)
	if mob.AnimationLevel != 0 {
		t.Errorf("respawnMonster must reset AnimationLevel=0, got %d", mob.AnimationLevel)
	}
	if mob.RegenAniComplete {
		t.Error("respawnMonster must reset RegenAniComplete=false for MobRegenAni mobs")
	}

	// MobKillAble.shn Cheat=0 bloquea &killallmob (killMonsterByGM)
	immortal := NewZoneMonster(5010, 99, "NoCheatMob", "Eld", 320, 300, 0, 1, 100, 0, 1, 1, 1, 2, 1, 1, 0)
	immortal.IsKillableByCheat = false
	zm.AddMonster(immortal)
	if killMonsterByGM(zm, immortal, nil) || immortal.IsDead {
		t.Fatal("killMonsterByGM must respect IsKillableByCheat == false")
	}

	// SelectWeaponWithCatalog valida SP disponible contra ActiveSkill.shn DemandSP
	var spSkill *MobSkillDef
	for _, sk := range ds.MobCatalog.SkillsByInx {
		if sk.DemandSP > 10 {
			spSkill = sk
			break
		}
	}
	if spSkill != nil {
		casterMob := &ZoneMonster{
			CurSP: 0,
			Template: &MobTemplate{
				Weapons: []MobWeaponEntry{
					{Skill: spSkill.InxName, BlastRate: 1000},
				},
			},
		}
		if idx, we := casterMob.SelectWeaponWithCatalog(time.Now(), ds); idx != -1 || we != nil {
			t.Fatalf("expected skill %s (DemandSP=%d) to be skipped with CurSP=0, got idx=%d", spSkill.InxName, spSkill.DemandSP, idx)
		}
		casterMob.CurSP = int(spSkill.DemandSP)
		if idx, we := casterMob.SelectWeaponWithCatalog(time.Now(), ds); idx != 0 || we == nil {
			t.Fatalf("expected skill %s to be selected with CurSP=%d, got idx=%d", spSkill.InxName, casterMob.CurSP, idx)
		}
	}
}

func TestAuditParity_ExpRaid_PartyLvDiff_And_AnnounceS2S(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}

	// 1. PartyBonusByLvDiff.shn preserva valores negativos (sin abs(diff))
	pt := getPartyBonusTables(ds)
	if pt == nil || !pt.HasLvDiff {
		t.Fatal("PartyBonusByLvDiff.shn not loaded")
	}
	lvChecks := map[int]int{-30: 0, -29: 200, -15: 1200, -5: 1200, 0: 1000, 6: 500, 11: 0}
	for diff, want := range lvChecks {
		if got, ok := pt.LookupLvDiffHandicap(diff); !ok || got != want {
			t.Errorf("LookupLvDiffHandicap(%d) = (%d,%v), want (%d,true)", diff, got, ok, want)
		}
	}

	// 2. Raid EXP sharing (ed_FindReidInfo @ 0x00483190) + MobKillAnnounce (0x2459 global S2C, NO 0x2458 a clientes!)
	repo := database.NewMemoryCharacterRepository()
	h := &Handler{
		dataStore: ds,
		itemStore: ds.ItemStore,
		charRepo:  repo,
		players:   make(map[*network.Client]*ZonePlayer),
		s2s:       NewS2SCoordinator(),
	}
	zmA := NewZoneMap(10, "Eld", "Elderine")
	zmA.SetDataStore(ds)
	zmA.SetHandler(h)
	zmB := NewZoneMap(11, "RouN", "Roumen")
	zmB.SetDataStore(ds)
	zmB.SetHandler(h)

	conn1, c1 := newAuditTestClient(t)
	conn2, c2 := newAuditTestClient(t)
	connOtherMap, cOther := newAuditTestClient(t)
	r1 := &ZonePlayer{Client: c1, MapObjectID: 701, CurrentMap: zmA, State: 1, RaidID: 42, Char: &database.Character{ID: 701, Name: "RaidA", Level: 30, CurHP: 100, XPos: 500, YPos: 500}}
	r2 := &ZonePlayer{Client: c2, MapObjectID: 702, CurrentMap: zmA, State: 1, RaidID: 42, Char: &database.Character{ID: 702, Name: "RaidB", Level: 30, CurHP: 100, XPos: 540, YPos: 500}}
	other := &ZonePlayer{Client: cOther, MapObjectID: 703, CurrentMap: zmB, State: 1, Char: &database.Character{ID: 703, Name: "OtherMap", Level: 30, CurHP: 100, XPos: 500, YPos: 500}}
	h.players[c1] = r1
	h.players[c2] = r2
	h.players[cOther] = other
	zmA.AddPlayer(r1)
	zmA.AddPlayer(r2)
	zmB.AddPlayer(other)

	// Elegir un boss real de MobKillAnnounce.shn
	var bossID uint16
	for id := range ds.MobCatalog.KillAnnounce {
		bossID = id
		break
	}
	boss := &ZoneMonster{
		Handle:        6001,
		MobID:         bossID,
		InxName:       "AuditBoss",
		Level:         30,
		Exp:           1000,
		EXPRange:      1500,
		BroadAtDead:   true,
		X:             520,
		Y:             500,
		DamageContrib: map[int]int{701: 1000},
	}

	auditClearConn(conn1)
	auditClearConn(conn2)
	auditClearConn(connOtherMap)
	h.HandleMonsterDeath(zmA, boss, r1)

	if r1.Char.TCharacterState.Exp <= 0 || r2.Char.TCharacterState.Exp <= 0 {
		t.Fatalf("expected Raid EXP shared between r1(%d) and r2(%d)", r1.Char.TCharacterState.Exp, r2.Char.TCharacterState.Exp)
	}
	// 0x2459 debe llegar a r1, r2 Y other (otro mapa!); 0x2458 y 0x244C NUNCA deben enviarse a clientes TCP!
	if len(auditFindByOpcode(t, connOtherMap, protocol.PROTO_NC_BAT_CLIENT_MOB_KILL_ANNOUNCE_CMD)) != 1 {
		t.Fatal("expected 0x2459 MobKillAnnounce on players in other maps too")
	}
	if len(auditFindByOpcode(t, conn1, protocol.PROTO_NC_BAT_WORLD_MOB_KILL_ANNOUNCE_CMD)) != 0 {
		t.Fatal("S2S opcode 0x2458 must NEVER be sent to game client sockets")
	}
	if len(auditFindByOpcode(t, conn1, protocol.PROTO_NC_BAT_MOBSLAYER_CMD)) != 0 {
		t.Fatal("S2S opcode 0x244C (BroadAtDead) must NEVER be sent to game client sockets")
	}
}

func TestAuditParity_Drops_TwoStage_And_JSONLoaders(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}

	// 1. Verificar case-insensitivity de cargadores JSON y no colisión KDHBat1.json
	if npcs := ds.NPCStore.GetNPCs("roun", true); len(npcs) == 0 {
		t.Error("expected case-insensitive NPCStore.GetNPCs(\"roun\", true) to find RouN NPCs")
	}
	if regens, err := mobregen.LoadAll(filepath.Join(dataDir, "MobRegen")); err != nil || regens["KDHBat1"] == nil {
		t.Fatalf("mobregen.LoadAll KDHBat1 check failed: err=%v", err)
	}
	// Verificar que LinkTable.json no devuelve entradas deshabilitadas (ej. GateRouTemDn013)
	if _, ok := ds.NPCStore.GetLinkByArg("GateRouTemDn013"); ok {
		t.Error("GetLinkByArg must NOT return disabled LinkTable entries (enabled: false)")
	}

	// 2. Verificar doble roll de DropRate
	if rollDropTwoStage(1_000_000, 0, 1000) {
		t.Error("rollDropTwoStage with stage1=0 must never drop")
	}
	if !rollDropTwoStage(1_000_000, 1000, 1000) {
		t.Error("rollDropTwoStage with 100%/100% must always drop")
	}
}
