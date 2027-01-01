package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlockA_QuestDataSHNLayoutAndHardenedHandlers(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	if ds.QuestCatalog == nil {
		t.Fatalf("QuestCatalog not loaded")
	}

	// 1. Verificar parseo real de QuestData.shn: ScriptStart/Doing/End, MobKills stride 8, QuestDrops stride 0x20, CheckClass
	q1 := ds.QuestCatalog.GetQuest(1)
	if q1 == nil {
		t.Fatalf("expected Quest 1 in QuestCatalog")
	}
	if q1.ScriptStart == "" {
		t.Errorf("expected Quest 1 ScriptStart non-empty")
	}
	if !q1.CheckClass || q1.RequiredClass != 1 {
		t.Errorf("expected Quest 1 CheckClass=true RequiredClass=1 (Fighter), got %v/%d", q1.CheckClass, q1.RequiredClass)
	}
	if q37 := ds.QuestCatalog.GetQuest(37); q37 == nil || len(q37.MobKills) < 2 {
		t.Errorf("expected Quest 37 to parse >=2 MobKill slots (stride 8), got %v", q37)
	}
	if q14 := ds.QuestCatalog.GetQuest(14); q14 == nil || len(q14.Drops) == 0 {
		t.Errorf("expected Quest 14 to parse QuestDrops (stride 0x20), got %v", q14)
	} else if q14.Drops[0].ItemID != 3079 || q14.Drops[0].DropRate != 1000000 {
		t.Errorf("unexpected Quest 14 Drop[0]: %+v", q14.Drops[0])
	}

	p, conn := newTestClientAndPlayer(t, repo, ds, zMap, h, 9801, "QuestBlockA", 10, 1000, 1000)
	p.Char.TCharacter.Class = 1 // Fighter
	p.State = 1

	// Registrar una misión sintética controlada para validar todos los guards
	testQ := &QuestDef{
		QuestID:       9901,
		Enabled:       true,
		CheckLevel:    true,
		MinLevel:      5,
		MaxLevel:      20,
		CheckClass:    true,
		RequiredClass: 1, // Fighter
		IsRepeatable:  true,
		MobKills:      []QuestMobReq{{Enabled: true, MobOrSpeciesID: 77, Count: 2}},
		ItemCollects:  []QuestItemReq{{Enabled: true, ItemID: 3079, Count: 2}},
		Drops:         []QuestDropDef{{Enabled: true, MobID: 77, ItemID: 3079, DropRate: 1000000, MinCount: 1, MaxCount: 1}},
		ExpEnabled:    true,
		RewardExp:     500,
		MoneyEnabled:  true,
		RewardMoney:   250,
		Rewards: []QuestRewardDef{
			{Mode: 1, Type: 2, ItemID: 3080, Count: 1},
			{Mode: 2, Type: 2, ItemID: 3081, Count: 1},
			{Mode: 2, Type: 2, ItemID: 3082, Count: 1},
		},
	}
	ds.QuestCatalog.ByID[testQ.QuestID] = testQ
	defer delete(ds.QuestCatalog.ByID, testQ.QuestID)

	// 2a. Clase incorrecta -> 0x0B50
	p.Char.TCharacter.Class = 16 // Mage
	if errCode := h.startQuestForPlayer(p, testQ.QuestID, 0); errCode != 0x0B50 {
		t.Fatalf("expected 0x0B50 for wrong class, got 0x%04X", errCode)
	}
	p.Char.TCharacter.Class = 1 // Fighter

	// 2b. Jugador muerto -> 0x0B53 en START_REQ y 0x0B5A en READ_REQ
	p.State = 3
	reqBuf := make([]byte, 2)
	binary.LittleEndian.PutUint16(reqBuf, testQ.QuestID)
	conn.clear()
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_QUEST_START_REQ, reqBuf))
	if acks := conn.findByOpcode(protocol.PROTO_NC_QUEST_START_ACK); len(acks) == 0 || binary.LittleEndian.Uint16(acks[0].Payload) != 0x0B53 {
		t.Fatalf("expected 0x0B53 when dead, got %v", acks)
	}
	conn.clear()
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_QUEST_READ_REQ, reqBuf))
	if acks := conn.findByOpcode(protocol.PROTO_NC_QUEST_READ_ACK); len(acks) == 0 || binary.LittleEndian.Uint16(acks[0].Payload) != 0x0B5A {
		t.Fatalf("expected 0x0B5A on READ_REQ when dead, got %v", acks)
	}
	p.State = 1

	// 2c. Aceptar quest correctamente
	if errCode := h.startQuestForPlayer(p, testQ.QuestID, 0); errCode != 0 {
		t.Fatalf("expected errCode=0 starting quest, got 0x%04X", errCode)
	}

	// 2d. Anti-exploit: intentar completar SIN matar mobs ni tener ítems -> PROTO_NC_QUEST_ERR (0x0C0D)
	conn.clear()
	ackBuf := make([]byte, 7)
	binary.LittleEndian.PutUint16(ackBuf[0:2], testQ.QuestID)
	binary.LittleEndian.PutUint32(ackBuf[3:7], 1)
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_QUEST_SCRIPT_CMD_ACK, ackBuf))
	if errs := conn.findByOpcode(protocol.PROTO_NC_QUEST_ERR); len(errs) == 0 || binary.LittleEndian.Uint16(errs[0].Payload) != 0x0C0D {
		t.Fatalf("expected anti-exploit PROTO_NC_QUEST_ERR 0x0C0D, got %v", errs)
	}

	// 2e. Matar 3 veces mob 77 -> debe dropear exactamente 2 ítems (tope de ItemCollects) y no 3
	h.OnQuestMobKilled(p, 77)
	h.OnQuestMobKilled(p, 77)
	h.OnQuestMobKilled(p, 77)
	if cnt := h.countInventoryItemUnits(p.Char.ID, 3079); cnt != 2 {
		t.Fatalf("expected quest drop capped at 2 units, got %d", cnt)
	}

	// 2f. Entregar quest con 2 recompensas seleccionables -> emite NEED_SELECT_ITEM_CMD
	conn.clear()
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_QUEST_SCRIPT_CMD_ACK, ackBuf))
	if len(conn.findByOpcode(protocol.PROTO_NC_QUEST_REWARD_NEED_SELECT_ITEM_CMD)) == 0 {
		t.Fatalf("expected PROTO_NC_QUEST_REWARD_NEED_SELECT_ITEM_CMD")
	}

	// 2g. Selección fuera de rango -> 0x0C0D
	conn.clear()
	badSel := make([]byte, 6)
	binary.LittleEndian.PutUint16(badSel[0:2], testQ.QuestID)
	binary.LittleEndian.PutUint32(badSel[2:6], 99)
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_QUEST_REWARD_SELECT_ITEM_INDEX_CMD, badSel))
	if errs := conn.findByOpcode(protocol.PROTO_NC_QUEST_ERR); len(errs) == 0 || binary.LittleEndian.Uint16(errs[0].Payload) != 0x0C0D {
		t.Fatalf("expected 0x0C0D for out-of-bounds reward selection, got %v", errs)
	}

	// 2h. Selección válida (idx=1) -> completa, otorga EXP + Money + Items y emite EXP_CHANGED_CMD
	expBefore := p.Char.TCharacterState.Exp
	moneyBefore := p.Char.TCharacterState.Money
	conn.clear()
	goodSel := make([]byte, 6)
	binary.LittleEndian.PutUint16(goodSel[0:2], testQ.QuestID)
	binary.LittleEndian.PutUint32(goodSel[2:6], 1)
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_QUEST_REWARD_SELECT_ITEM_INDEX_CMD, goodSel))
	if p.Char.TCharacterState.Exp != expBefore+500 || p.Char.TCharacterState.Money != moneyBefore+250 {
		t.Fatalf("expected Exp+=500 Money+=250, got Exp=%d Money=%d", p.Char.TCharacterState.Exp-expBefore, p.Char.TCharacterState.Money-moneyBefore)
	}
	if len(conn.findByOpcode(protocol.PROTO_NC_CHAR_EXP_CHANGED_CMD)) == 0 {
		t.Fatalf("expected PROTO_NC_CHAR_EXP_CHANGED_CMD on quest completion")
	}

	// 2i. Re-aceptar misión repetible (upsert sin error) y luego abandonar -> limpia drops y conserva RepeatCount
	if errCode := h.startQuestForPlayer(p, testQ.QuestID, 0); errCode != 0 {
		t.Fatalf("expected repeatable quest re-accept errCode=0, got 0x%04X", errCode)
	}
	h.OnQuestMobKilled(p, 77) // dropea 1 ítem 3079
	p.LastQuestGiveUpAt = time.Time{}
	conn.clear()
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_QUEST_GIVE_UP_REQ, reqBuf))
	if acks := conn.findByOpcode(protocol.PROTO_NC_QUEST_GIVE_UP_ACK); len(acks) == 0 || binary.LittleEndian.Uint16(acks[0].Payload[2:4]) != 0 {
		t.Fatalf("expected GIVE_UP_ACK errCode=0, got %v", acks)
	}
	if cnt := h.countInventoryItemUnits(p.Char.ID, 3079); cnt != 0 {
		t.Fatalf("expected quest drop items cleaned on give up, got %d remaining", cnt)
	}

	// 3. NC_MENU: resetPlayerNPCState emite PROTO_NC_MENU_SERVERMENU_CLOSE_CMD (0x3C0F)
	p.PendingMenuNPC = 55
	p.PendingMenuCallbacks = []string{"OnMenu"}
	conn.clear()
	h.resetPlayerNPCState(p)
	if len(conn.findByOpcode(protocol.PROTO_NC_MENU_SERVERMENU_CLOSE_CMD)) == 0 {
		t.Fatalf("expected PROTO_NC_MENU_SERVERMENU_CLOSE_CMD on resetPlayerNPCState")
	}
}
