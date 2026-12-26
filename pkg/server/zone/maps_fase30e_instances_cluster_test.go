package zone

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/field"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestMapsFase30E_SharedPartyInstanceIDGateAndModeIDGate(t *testing.T) {
	h, ds, mm := setupFase30CHandler(t)
	h.npcStore = ds.NPCStore

	// 1. Probar IDGate (AdlFGate00 -> AdlF, ModeIDLv=1) con 2 jugadores en la misma Party
	// Ambos deben aterrizar en EL MISMO ZoneMap instanciado con coordenadas de LinkTable.json, NPCs internos y MobRegen/Instant/
	srcMap := mm.GetOrCreateMap("AdlVal01")
	idGateNPC := &ZoneNPC{
		Handle:  901,
		MobID:   100,
		Name:    "IDGateAdlF",
		Map:     "AdlVal01",
		X:       2000,
		Y:       2000,
		Role:    "IDGate",
		RoleArg: "AdlFGate00",
		IsGate:  true,
	}
	srcMap.mu.Lock()
	srcMap.npcs[idGateNPC.Handle] = idGateNPC
	srcMap.mu.Unlock()

	adlfLvFrom, _, okLv := LookupFieldLvCondition(ds, "AdlF", 1)
	if !okLv || adlfLvFrom == 0 {
		adlfLvFrom = 100
	}
	p1, conn1 := makePvPPlayer(t, h, srcMap, 6001, "PartyLeader", 2010, 2010, adlfLvFrom)
	p2, conn2 := makePvPPlayer(t, h, srcMap, 6002, "PartyMember", 2020, 2010, adlfLvFrom)
	p1.PartyID = 555
	p2.PartyID = 555
	srcMap.AddPlayer(p1)
	srcMap.AddPlayer(p2)
	_ = drainCaptured30(t, conn1)
	_ = drainCaptured30(t, conn2)

	clickReq := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NPCCLICK_CMD)
	clickReq.WriteUint16(idGateNPC.Handle)
	h.handleActNPCClickCmd(p1.Client, protocol.NewPacket(clickReq.Data()))
	h.handleActNPCClickCmd(p2.Client, protocol.NewPacket(clickReq.Data()))

	if !p1.CurrentMap.IsInstance || !p2.CurrentMap.IsInstance {
		t.Fatalf("expected both party members inside an instance map, got p1=%s(%v) p2=%s(%v)",
			p1.CurrentMap.MapID, p1.CurrentMap.IsInstance, p2.CurrentMap.MapID, p2.CurrentMap.IsInstance)
	}
	if p1.CurrentMap != p2.CurrentMap {
		t.Fatalf("expected party members to share the SAME instance ZoneMap, got %s vs %s",
			p1.CurrentMap.MapID, p2.CurrentMap.MapID)
	}
	if !strings.EqualFold(p1.CurrentMap.EffectiveBaseMapID(), "AdlF") {
		t.Errorf("expected EffectiveBaseMapID='AdlF', got %q", p1.CurrentMap.EffectiveBaseMapID())
	}
	// Coordenadas de LinkTable.json para AdlFGate00 (no hardcode 1000, 1000)
	wantX, wantY, _ := ResolveIndunSpawnCoords(h, "AdlFGate00", "AdlF")
	if p1.Char.XPos != wantX || p1.Char.YPos != wantY {
		t.Errorf("IDGate spawn coords mismatch: expected (%d,%d), got (%d,%d)", wantX, wantY, p1.Char.XPos, p1.Char.YPos)
	}
	if len(p1.CurrentMap.GetAllMonsters()) == 0 {
		t.Errorf("expected Instant MobRegen monsters spawned in AdlF instance")
	}

	// ClientReady dentro de la instancia debe emitir 0x182C (INDUN_LEVEL_VIEW = 1) y conservar PreInstanceReturnMap
	_ = drainCaptured30(t, conn1)
	h.handleClientReady(p1.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGINCOMPLETE_CMD).Data()))
	pktsReady := drainCaptured30(t, conn1)
	sawIndunLevel := false
	for _, pkt := range pktsReady {
		if pkt.OpCode == protocol.PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD && len(pkt.Payload) == 4 {
			if binary.LittleEndian.Uint32(pkt.Payload) == uint32(ILT_NORMAL) {
				sawIndunLevel = true
			}
		}
	}
	if !sawIndunLevel {
		t.Errorf("expected PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD (0x182C) with ILT_NORMAL=1")
	}
	if strings.Contains(p1.Char.TownName, "_id_") {
		t.Errorf("tCharacter.TownName must NEVER be overwritten with ephemeral instanceKey, got %q", p1.Char.TownName)
	}

	// 2. Probar ModeIDGate (BerFrz013 -> Siren Normal/Hard: 0xA40C -> 0xA40D)
	berMap := mm.GetOrCreateMap("BerFrz01")
	modeGateNPC := &ZoneNPC{
		Handle:  902,
		MobID:   101,
		Name:    "ModeIDGateSiren",
		Map:     "BerFrz01",
		X:       3000,
		Y:       3000,
		Role:    "ModeIDGate",
		RoleArg: "BerFrz013",
		IsGate:  true,
	}
	berMap.mu.Lock()
	berMap.npcs[modeGateNPC.Handle] = modeGateNPC
	berMap.mu.Unlock()

	sirenLvFrom, _, okSirenLv := LookupFieldLvCondition(ds, "Siren", 2)
	if !okSirenLv || sirenLvFrom == 0 {
		sirenLvFrom = 105
	}
	p3, conn3 := makePvPPlayer(t, h, berMap, 6003, "ModeTester", 3010, 3010, sirenLvFrom)
	p3.PartyID = 777
	berMap.AddPlayer(p3)
	_ = drainCaptured30(t, conn3)

	clickMode := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NPCCLICK_CMD)
	clickMode.WriteUint16(modeGateNPC.Handle)
	h.handleActNPCClickCmd(p3.Client, protocol.NewPacket(clickMode.Data()))

	pktsMode := drainCaptured30(t, conn3)
	sawMenuReq := false
	for _, pkt := range pktsMode {
		if pkt.OpCode == protocol.PROTO_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_REQ {
			sawMenuReq = true
			// 2B handle + 12B mapIndex + 1B count(2) + 2*4B levels = 23B
			if len(pkt.Payload) != 23 || pkt.Payload[14] != 2 {
				t.Errorf("0xA40C expected 23B with menuCount=2 (Normal+Hard), got len=%d count=%d", len(pkt.Payload), pkt.Payload[14])
			}
		}
	}
	if !sawMenuReq {
		t.Fatalf("ModeIDGate click expected PROTO_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_REQ (0xA40C)")
	}

	// Enviar 0xA40D eligiendo Hard (ILT_HARD = 2)
	ackMode := protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_ACK)
	ackMode.WriteUint16(modeGateNPC.Handle)
	ackMode.WriteUint32(uint32(ILT_HARD))
	h.handleInstanceDungeonLevelSelectMenuAck(p3.Client, protocol.NewPacket(ackMode.Data()))

	if !p3.CurrentMap.IsInstance || !strings.EqualFold(p3.CurrentMap.EffectiveBaseMapID(), "Siren") || p3.CurrentMap.IndunLevel != ILT_HARD {
		t.Fatalf("ModeIDGate ACK(Hard) expected Siren instance with ILT_HARD, got map=%s base=%s lvl=%d",
			p3.CurrentMap.MapID, p3.CurrentMap.EffectiveBaseMapID(), p3.CurrentMap.IndunLevel)
	}
	if len(p3.CurrentMap.GetAllNPCs()) == 0 {
		t.Errorf("expected internal NPCs/gates loaded via BaseMapID in Siren instance (data/World/NPC/Maps/Siren.json)")
	}

	// 3. Probar MapBuff.shn con ModeIDLv=1 en instancia Tower01
	t1Slot, errT1 := mm.ClusterManager.PlayerInToInstanceDungeon(mm, p1, field.InstanceDungeonEntry{
		Argument:   "GateRouVal016",
		IDNo:       2,
		MapID:      "Tower01",
		ModeIDLv:   1,
		MaxUseChr:  5,
		LimitTime:  1800,
		ScriptName: "ID/IyzelTower/IyzelTower",
	}, CATEGORY_PARTY, 888)
	if errT1 != ENTER_MAP_ERR_NONE || t1Slot == nil {
		t.Fatalf("Tower01 PlayerInToInstanceDungeon failed: %v", errT1)
	}
	pBuff, _ := makePvPPlayer(t, h, t1Slot.Map, 6004, "TowerBuffUser", 1000, 1000, 50)
	t1Slot.Map.AddPlayer(pBuff)
	hasMapBuff := false
	for _, st := range pBuff.ActiveStates {
		if st != nil && st.FromMapBuff {
			hasMapBuff = true
			break
		}
	}
	if !hasMapBuff {
		t.Errorf("Tower01 instance (ModeIDLv=1) expected MapBuff.shn AbState applied via BaseMapID + EffectiveModeIDLv")
	}
}

func TestMapsFase30E_CanEnterIndun5ChecksRoutineCleanupAndRankList(t *testing.T) {
	h, ds, mm := setupFase30CHandler(t)
	rouMap := mm.GetOrCreateMap("Rou")
	p, conn := makePvPPlayer(t, h, rouMap, 6101, "CheckUser", 4134, 6488, 10)
	rouMap.AddPlayer(p)

	// 1. Check Nivel (AdlF ModeIDLv=1 desde FieldLvCondition.shn)
	adlfLvFrom, _, _ := LookupFieldLvCondition(ds, "AdlF", 1)
	if adlfLvFrom <= 1 {
		adlfLvFrom = 100
	}
	adlfInfo := field.InstanceDungeonEntry{MapID: "AdlF", ModeIDLv: 1, EntranceType: 2, MaxUseChr: 5}
	p.Char.Level = adlfLvFrom - 1
	if err, _, _ := CanEnterIndun(h, p, adlfInfo); err != ENTER_MAP_ERR_LEVEL_LIMIT {
		t.Errorf("expected ENTER_MAP_ERR_LEVEL_LIMIT for Lv%d in AdlF (min=%d), got %v", p.Char.Level, adlfLvFrom, err)
	}

	// 2. Check Party / Raid
	p.Char.Level = adlfLvFrom
	if err, _, _ := CanEnterIndun(h, p, adlfInfo); err != ENTER_MAP_ERR_PARTY_LIMIT {
		t.Errorf("expected ENTER_MAP_ERR_PARTY_LIMIT without party, got %v", err)
	}
	raidInfo := field.InstanceDungeonEntry{MapID: "AdlF", ModeIDLv: 1, EntranceType: 3, MaxUseChr: 20}
	if err, _, _ := CanEnterIndun(h, p, raidInfo); err != ENTER_MAP_ERR_NEED_RAID {
		t.Errorf("expected ENTER_MAP_ERR_NEED_RAID without raid, got %v", err)
	}

	// 3. Check Quest
	p.PartyID = 999
	questInfo := field.InstanceDungeonEntry{MapID: "AdlF", ModeIDLv: 1, EntranceType: 2, NeedQuest: 12345, MaxUseChr: 5}
	if err, _, _ := CanEnterIndun(h, p, questInfo); err != ENTER_MAP_ERR_NEED_PARTY_OR_QUEST {
		t.Errorf("expected ENTER_MAP_ERR_NEED_PARTY_OR_QUEST without quest 12345, got %v", err)
	}
	p.ActiveQuestIDs = map[int]bool{12345: true}
	if err, _, _ := CanEnterIndun(h, p, questInfo); err != ENTER_MAP_ERR_NONE {
		t.Errorf("expected ENTER_MAP_ERR_NONE with quest 12345 active, got %v", err)
	}

	// 4. Check Item
	sdLvFrom, _, _ := LookupFieldLvCondition(ds, "SD_Vale01", 1)
	if sdLvFrom > 0 {
		p.Char.Level = sdLvFrom
	}
	itemInfo := field.InstanceDungeonEntry{MapID: "SD_Vale01", ModeIDLv: 1, EntranceType: 4, NeedItem: "ID_SD_Vale01_Ticket", Consume: 1, MaxUseChr: 20}
	if err, _, _ := CanEnterIndun(h, p, itemInfo); err != ENTER_MAP_ERR_NEED_ITEM {
		t.Errorf("expected ENTER_MAP_ERR_NEED_ITEM without ticket, got %v", err)
	}
	p.Char.Level = adlfLvFrom

	// 5. Check MaxUseChr + mc_Routine expiration + cleanup from mm.maps (zero RAM leak)
	smallInfo := field.InstanceDungeonEntry{MapID: "AdlF", ModeIDLv: 1, EntranceType: 2, LimitTime: 600, MaxUseChr: 1}
	slot, errSlot := mm.ClusterManager.PlayerInToInstanceDungeon(mm, p, smallInfo, CATEGORY_PARTY, 999)
	if errSlot != ENTER_MAP_ERR_NONE || slot == nil {
		t.Fatalf("failed to create slot: %v", errSlot)
	}
	instKey := slot.InstanceKey
	h.WarpPlayerForce(p, instKey, 1000, 1000, 0)
	slot.Map.AddPlayer(p)

	pExtra, _ := makePvPPlayer(t, h, rouMap, 6102, "ExtraParty", 4134, 6488, 90)
	pExtra.PartyID = 999
	if _, errFull := mm.ClusterManager.PlayerInToInstanceDungeon(mm, pExtra, smallInfo, CATEGORY_PARTY, 999); errFull != ENTER_MAP_ERR_PARTY_LIMIT {
		t.Errorf("expected ENTER_MAP_ERR_PARTY_LIMIT when MaxUseChr=1 full, got %v", errFull)
	}

	// Avanzar reloj de mc_Routine más allá de LimitExpirationTime + FailDelayTime -> expulsión a RegenCity y liberación de mm.maps
	mm.ClusterManager.RoutineTick(mm, slot.LimitExpirationTime.Add(-4*time.Minute))
	if !slot.Warning5MinSent {
		t.Errorf("expected 5m warning triggered by RoutineTick")
	}
	mm.ClusterManager.RoutineTick(mm, slot.LimitExpirationTime.Add(time.Second))
	if !slot.IsFailDelayTime {
		t.Errorf("expected IsFailDelayTime set on LimitExpirationTime")
	}
	mm.ClusterManager.RoutineTick(mm, slot.FailDelayTime.Add(time.Second))
	if !slot.Destroyed {
		t.Errorf("expected slot Destroyed after FailDelayTime")
	}
	if mm.GetMap(instKey) != nil {
		t.Errorf("expected destroyed instance %s removed from MapManager (zero RAM leak)", instKey)
	}
	if p.CurrentMap == nil || p.CurrentMap.IsInstance {
		t.Errorf("expected kicked player returned to safe non-instance map, got %+v", p.CurrentMap)
	}

	// 6. PROTO_NC_INSTANCE_DUNGEON_RANK_LIST_REQ (0xA417) -> 0xA418 con los 17 dungeons de InstanceDungeon.json
	_ = drainCaptured30(t, conn)
	h.handleInstanceDungeonRankListReq(p.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_LIST_REQ).Data()))
	pktsRank := drainCaptured30(t, conn)
	sawRankAck := false
	wantCount := len(ds.FieldStore.GetAllInstanceDungeons())
	for _, pkt := range pktsRank {
		if pkt.OpCode == protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_LIST_ACK {
			sawRankAck = true
			if len(pkt.Payload) != 2+wantCount*13 {
				t.Errorf("0xA418 expected %d bytes (2 + %d*13), got %d", 2+wantCount*13, wantCount, len(pkt.Payload))
			}
			gotCount := int(binary.LittleEndian.Uint16(pkt.Payload[0:2]))
			if gotCount != wantCount {
				t.Errorf("0xA418 expected nMapCount=%d, got %d", wantCount, gotCount)
			}
		}
	}
	if !sawRankAck {
		t.Errorf("expected PROTO_NC_INSTANCE_DUNGEON_RANK_LIST_ACK (0xA418)")
	}

	// 7. TutorialMapCluster (RouT, MaxChr=100)
	tut1 := mm.ClusterManager.EnterTutorialMapCluster(mm, p)
	tut2 := mm.ClusterManager.EnterTutorialMapCluster(mm, pExtra)
	if tut1 == nil || tut2 == nil || tut1 != tut2 || !strings.EqualFold(tut1.EffectiveBaseMapID(), "RouT") {
		t.Errorf("TutorialMapCluster expected shared RouT instance below MaxChr=100, got %v vs %v", tut1, tut2)
	}
}
