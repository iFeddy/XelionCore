package zone

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/data/npcitem"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlock2_BuySellRepurchaseStorageChargedReward(t *testing.T) {
	h, _, player, conn := setupItemBlockTestEnv(t)

	if h.dataStore == nil {
		h.dataStore = &DataStore{}
	}
	if h.dataStore.NPCItem == nil {
		npcDB, err := npcitem.LoadFromDir("../../../data/NPCItemList")
		if err != nil {
			t.Fatalf("LoadFromDir NPCItemList failed: %v", err)
		}
		h.dataStore.NPCItem = npcDB
	}

	// Registrar un NPC mercader oficial (RouSmithJames) en el mapa de prueba
	player.CurrentMap.AddNPC(&ZoneNPC{
		Handle:  500,
		MobID:   500,
		Name:    "RouSmithJames",
		Role:    "Merchant",
		RoleArg: "Weapon",
	})

	// Buscar un NPC mercader en el mapa y un ítem de su catálogo con BuyPrice > 0, SellPrice > 0 y DemandLv >= 2
	var buyableID uint16
	var buyPrice, sellPrice uint32
	var demandLv uint32
	var merchantMobID uint16
	foundBuyable := false
	for _, n := range player.CurrentMap.GetAllNPCs() {
		if n == nil || h.dataStore == nil || h.dataStore.NPCItem == nil {
			continue
		}
		m, ok := h.dataStore.NPCItem.GetMerchant(n.Name)
		if !ok || m == nil {
			m, ok = h.dataStore.NPCItem.GetMerchant(n.RoleArg)
		}
		if !ok || m == nil {
			continue
		}
		for id := uint16(0); id < 20000; id++ {
			if info, ok := h.itemStore.GetItemInfo(id); ok && info != nil && info.BuyPrice > 0 && info.SellPrice > 0 && info.DemandLv >= 2 && info.MaxLot >= 1 && !h.getBelongRule(id).NoSell && m.HasItem(info.InxName) {
				buyableID = id
				buyPrice = info.BuyPrice
				sellPrice = info.SellPrice
				demandLv = info.DemandLv
				merchantMobID = n.MobID
				foundBuyable = true
				break
			}
		}
		if foundBuyable {
			break
		}
	}
	if !foundBuyable {
		t.Fatal("could not find merchant buyable item with DemandLv >= 2")
	}
	player.OpenNPCMobID = merchantMobID

	// 1. BUY: nivel menor a DemandLv -> 0x0211 (0x00524BCE)
	player.Char.Level = byte(demandLv - 1)
	player.Char.TCharacterState.Money = int64(buyPrice * 10)
	buyReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_BUY_REQ)
	buyReq.WriteUint16(buyableID)
	buyReq.WriteUint32(1)
	h.handleItemBuyReq(player.Client, protocol.NewPacket(buyReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_BUY_ACK); code != 0x0211 {
		t.Fatalf("buy below DemandLv err = 0x%04X, want 0x0211", code)
	}
	clearCapture(conn)

	// 2. BUY: Cen insuficiente -> 0x020B (0x00524DA8, NO 0x020E!)
	player.Char.Level = byte(demandLv)
	player.Char.TCharacterState.Money = 0
	buyReq2 := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_BUY_REQ)
	buyReq2.WriteUint16(buyableID)
	buyReq2.WriteUint32(1)
	h.handleItemBuyReq(player.Client, protocol.NewPacket(buyReq2.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_BUY_ACK); code != 0x020B {
		t.Fatalf("buy no Cen err = 0x%04X, want 0x020B", code)
	}
	clearCapture(conn)

	// 3. BUY exitoso: no emite 0x3047; si tiene OpenNPCHandle emite 0x2072 (so_ply_NpcReaction)
	player.Char.TCharacterState.Money = int64(buyPrice * 10)
	player.OpenNPCHandle = 500
	buyReq3 := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_BUY_REQ)
	buyReq3.WriteUint16(buyableID)
	buyReq3.WriteUint32(1)
	h.handleItemBuyReq(player.Client, protocol.NewPacket(buyReq3.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_BUY_ACK); code != 0x0201 {
		t.Fatalf("buy ok err = 0x%04X, want 0x0201", code)
	}
	if len(conn.findByOpcode(protocol.PROTO_NC_ITEM_BUY_SUC_ACTION_CMD)) != 0 {
		t.Fatal("buy must NOT emit 0x3047")
	}
	if len(conn.findByOpcode(protocol.PROTO_NC_ACT_NPC_ACTION_CMD)) == 0 {
		t.Fatal("buy with OpenNPCHandle should emit 0x2072 (so_ply_NpcReaction)")
	}
	clearCapture(conn)

	// 4. SELL: lot > curLot hace clamp a curLot (0x00539337) y guarda en RepurchaseItems
	sellReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SELL_REQ)
	sellReq.WriteByte(0)
	sellReq.WriteUint32(99) // mayor que 1 -> clamp a 1
	h.handleItemSellReq(player.Client, protocol.NewPacket(sellReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_SELL_ACK); code != 0x0381 {
		t.Fatalf("sell with over-lot clamp err = 0x%04X, want 0x0381", code)
	}
	if len(player.RepurchaseItems) != 1 || player.RepurchaseItems[0].Price != uint64(sellPrice) {
		t.Fatalf("expected 1 repurchase entry with price %d, got %+v", sellPrice, player.RepurchaseItems)
	}
	clearCapture(conn)

	// 5. REPURCHASE: Cen insuficiente -> 0x366C (0x0053879D)
	player.Char.TCharacterState.Money = 0
	repReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_REPURCHASE_REQ)
	repReq.WriteUint16(player.RepurchaseItems[0].Handle)
	h.handleItemRepurchaseReq(player.Client, protocol.NewPacket(repReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_REPURCHASE_ACK); code != 0x366C {
		t.Fatalf("repurchase no Cen err = 0x%04X, want 0x366C", code)
	}
	clearCapture(conn)

	// 6. DEPOSIT: sin depósito abierto -> 4B 0x0F82; abierto con sobre-depósito -> clamp a Money
	player.AccountStorageOpen = false
	player.OpenNPCMobID = 0
	player.Char.TCharacterState.Money = 500
	depReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DEPOSIT_REQ)
	depReq.WriteUint64(1000)
	h.handleItemDepositReq(player.Client, protocol.NewPacket(depReq.Data()))
	if pkts := conn.findByOpcode(protocol.PROTO_NC_ITEM_DEPOSIT_ACK); len(pkts) == 0 || len(pkts[0].Payload) != 2 || binary.LittleEndian.Uint16(pkts[0].Payload) != 0x0F82 {
		t.Fatalf("deposit closed expected 2B payload 0x0F82, got %+v", pkts)
	}
	clearCapture(conn)

	player.AccountStorageOpen = true
	depReq2 := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DEPOSIT_REQ)
	depReq2.WriteUint64(1000) // clamp a 500
	h.handleItemDepositReq(player.Client, protocol.NewPacket(depReq2.Data()))
	if pkts := conn.findByOpcode(protocol.PROTO_NC_ITEM_DEPOSIT_ACK); len(pkts) == 0 || len(pkts[0].Payload) != 10 {
		t.Fatalf("deposit ok expected 10B payload, got %+v", pkts)
	}
	if player.Char.TCharacterState.Money != 0 {
		t.Fatalf("expected clamped deposit of 500 leaving Money=0, got %d", player.Char.TCharacterState.Money)
	}
	clearCapture(conn)

	// 7. ACCOUNT_STORAGE_OPEN_CMD emite 4 páginas (0..3) con maxpage=16
	player.AccountStorageOpen = false
	h.handleAccountStorageOpenCmd(player.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_ACCOUNT_STORAGE_OPEN_CMD).Data()))
	openPkts := conn.findByOpcode(protocol.PROTO_NC_MENU_OPENSTORAGE_CMD)
	if len(openPkts) != 4 {
		t.Fatalf("ACCOUNT_STORAGE_OPEN_CMD expected 4 pages, got %d", len(openPkts))
	}
	if openPkts[0].Payload[8] != 16 {
		t.Fatalf("expected maxpage=16 (0x10), got %d", openPkts[0].Payload[8])
	}
	clearCapture(conn)

	// 8. OPENSTORAGEPAGE_REQ: page >= 16 -> 0x3C07 con 0x0804
	badPage := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_OPENSTORAGEPAGE_REQ)
	badPage.WriteByte(16)
	h.handleItemOpenStoragePageReq(player.Client, protocol.NewPacket(badPage.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_MENU_OPENSTORAGE_FAIL_CMD); code != 0x0804 {
		t.Fatalf("open storage page 16 err = 0x%04X, want 0x0804", code)
	}
	clearCapture(conn)

	// 9. REWARDINVENOPEN_REQ en estado muerto (3) -> 0x302E con 0x1203
	player.State = 3
	rewReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_REWARDINVENOPEN_REQ)
	rewReq.WriteUint16(0)
	h.handleRewardInvenOpen(player.Client, protocol.NewPacket(rewReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_REWARDINVENOPENFAIL_ACK); code != 0x1203 {
		t.Fatalf("reward inven open dead err = 0x%04X, want 0x1203", code)
	}
	player.State = 1

	// 10. Repurchase al reloguear: 0x305B (PROTO_NC_ITEM_SELL_ITEM_LIST_CMD) en formato simg_FillBuffer_Client (0x0050E84F)
	h.saveRepurchaseList(player.Char.ID, []*RepurchaseEntry{
		{Handle: 7, ItemID: 253, Lot: 1, Price: 500},
	})
	player.RepurchaseItems = nil
	clearCapture(conn)
	h.restoreAndSendRepurchaseList(player)
	listPkts := conn.findByOpcode(protocol.PROTO_NC_ITEM_SELL_ITEM_LIST_CMD)
	if len(listPkts) != 1 {
		t.Fatalf("expected 1 PROTO_NC_ITEM_SELL_ITEM_LIST_CMD (0x305B), got %d", len(listPkts))
	}
	pl := listPkts[0].Payload
	if len(pl) < 6 || pl[0] != 1 {
		t.Fatalf("0x305B invalid header: len=%d count=%d", len(pl), pl[0])
	}
	gotHandle := uint16(pl[2]) | (uint16(pl[3]) << 8)
	gotItemID := uint16(pl[4]) | (uint16(pl[5]) << 8)
	if gotHandle != 7 || gotItemID != 253 {
		t.Fatalf("0x305B entry mismatch: handle=%d itemID=%d, want 7/253", gotHandle, gotItemID)
	}
	_ = database.Item{}
}
