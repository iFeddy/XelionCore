package zone

import (
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestAudit_MailPreservesAllItemOptionsAndBlocksNoTrade(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	sender, connS := newTestClientAndPlayer(t, repo, ds, zMap, h, 9601, "MailSender", 50, 1000, 1000)
	recv, connR := newTestClientAndPlayer(t, repo, ds, zMap, h, 9602, "MailRecv", 50, 1010, 1010)
	sender.Char.TCharacterState.Money = 10000
	recv.Char.TCharacterState.Money = 0

	// Buscar un ítem tradeable y un ítem NoTrade real desde ItemInfo.shn + BelongTypeInfo.shn
	var tradeableID, noTradeID uint16
	for id := uint16(1); id < 60000; id++ {
		info, ok := ds.ItemStore.GetItemInfo(id)
		if !ok || info == nil {
			continue
		}
		rule := h.getBelongRule(id)
		if tradeableID == 0 && !rule.NoTrade && !rule.PutOnBelonged && info.Class == 5 {
			tradeableID = id
		}
		if noTradeID == 0 && rule.NoTrade {
			noTradeID = id
		}
		if tradeableID != 0 && noTradeID != 0 {
			break
		}
	}
	if tradeableID == 0 || noTradeID == 0 {
		t.Fatalf("expected both tradeable (%d) and NoTrade (%d) items in SHN", tradeableID, noTradeID)
	}

	// 1. Verificar que NoTrade es rechazado en SEND_REQ y ATTACH_REQ (errCode 5)
	ntItem := &database.Item{
		ItemKey:     9601001,
		Owner:       sender.Char.ID,
		ItemID:      noTradeID,
		StorageType: 9,
		Storage:     0,
		Flags:       1,
	}
	if err := repo.CreateItem(ntItem); err != nil {
		t.Fatalf("CreateItem NoTrade failed: %v", err)
	}
	connS.clear()
	h.HandlePacket(sender.Client, buildTestPacket(protocol.PROTO_NC_MAIL_ATTACH_REQ, []byte{0}))
	attachErr := uint16(0)
	for _, p := range connS.findByOpcode(protocol.PROTO_NC_MAIL_SEND_ACK) {
		if len(p.Payload) >= 2 {
			attachErr = binary.LittleEndian.Uint16(p.Payload[0:2])
		}
	}
	if attachErr != 5 {
		t.Fatalf("expected ATTACH_REQ reject with err=5 for NoTrade item, got %d", attachErr)
	}

	connS.clear()
	sendNT := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_SEND_REQ)
	writeFixedString(sendNT, recv.Char.Name, 16)
	sendNT.WriteUint32(0)
	writeFixedString(sendNT, "NoTrade Test", 32)
	writeFixedString(sendNT, "Should fail", 512)
	sendNT.WriteUint32(0)
	sendNT.WriteUint32(0) // slot 0 = NoTrade
	h.handleMailSendReq(sender.Client, protocol.NewPacket(sendNT.Data()))
	sendNTErr := uint16(0)
	for _, p := range connS.findByOpcode(protocol.PROTO_NC_MAIL_SEND_ACK) {
		if len(p.Payload) >= 2 {
			sendNTErr = binary.LittleEndian.Uint16(p.Payload[0:2])
		}
	}
	if sendNTErr != 5 {
		t.Fatalf("expected SEND_REQ reject with err=5 for NoTrade item, got %d", sendNTErr)
	}

	// 2. Crear ítem tradeable con set completo de tItemOptions y enviarlo por Mail
	richItem := &database.Item{
		ItemKey:     9601002,
		Owner:       sender.Char.ID,
		ItemID:      tradeableID,
		StorageType: 9,
		Storage:     1,
		Flags:       1,
	}
	if err := repo.CreateItem(richItem); err != nil {
		t.Fatalf("CreateItem richItem failed: %v", err)
	}
	expectedOpts := map[int16]int64{
		iotUpgradeGrade:          9,
		iotStrengthen:            5,
		iotFailCount:             4,
		iotRandomOptSlotBase + 0: (1 << 16) | 25,
		iotRandomOptSlotBase + 1: (2 << 16) | 18,
		iotAccUpgOptBase + 0:     (3 << 16) | 12,
		iotCreatedSocket:         2,
		iotSocketGem0:            1234,
		iotUseableDateTime:       0x20270510,
		iotDeleteDateTime:        0x20270510,
		iotPetHungry:             850,
		iotWPTitleID:             777,
		iotWPKillCount:           500,
	}
	for k, v := range expectedOpts {
		if err := repo.SetItemOption(richItem.ItemKey, k, v); err != nil {
			t.Fatalf("SetItemOption(%d) failed: %v", k, err)
		}
	}

	connS.clear()
	connR.clear()
	sendOKPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_SEND_REQ)
	writeFixedString(sendOKPkt, recv.Char.Name, 16)
	sendOKPkt.WriteUint32(0)
	writeFixedString(sendOKPkt, "Arma +9", 32)
	writeFixedString(sendOKPkt, "Con todas las opciones", 512)
	sendOKPkt.WriteUint32(2500)
	sendOKPkt.WriteUint32(1) // slot 1
	h.handleMailSendReq(sender.Client, protocol.NewPacket(sendOKPkt.Data()))

	mails, err := repo.ListMails(recv.Char.ID, false)
	if err != nil || len(mails) != 1 {
		t.Fatalf("expected 1 mail for receiver, got %d (err=%v)", len(mails), err)
	}
	mailID := mails[0].ID
	if mails[0].ItemUpgrade != 9 {
		t.Fatalf("expected mail.ItemUpgrade=9, got %d", mails[0].ItemUpgrade)
	}

	// 3. Anti-overflow en ClaimMoney
	recv.Char.TCharacterState.Money = math.MaxInt64 - 100
	connR.clear()
	claimOverflow := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_CLAIM_REQ)
	claimOverflow.WriteUint32(mailID)
	claimOverflow.WriteByte(1) // money only
	h.handleMailClaimReq(recv.Client, protocol.NewPacket(claimOverflow.Data()))
	if recv.Char.TCharacterState.Money != math.MaxInt64-100 {
		t.Fatalf("money should remain unchanged on overflow attempt")
	}

	// 4. Reclamo normal -> preserva 100% de tItemOptions e ItemKey
	recv.Char.TCharacterState.Money = 100
	connR.clear()
	claimAll := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_CLAIM_REQ)
	claimAll.WriteUint32(mailID)
	claimAll.WriteByte(0)
	h.handleMailClaimReq(recv.Client, protocol.NewPacket(claimAll.Data()))

	if recv.Char.TCharacterState.Money != 2600 {
		t.Fatalf("receiver money = %d, want 2600", recv.Char.TCharacterState.Money)
	}
	recvItems, _ := repo.GetCharacterItems(recv.Char.ID)
	if len(recvItems) != 1 {
		t.Fatalf("expected 1 claimed item, got %d", len(recvItems))
	}
	gotOpts, err := repo.GetItemOptions(recvItems[0].ItemKey)
	if err != nil {
		t.Fatalf("GetItemOptions failed: %v", err)
	}
	for k, want := range expectedOpts {
		if gotOpts[k] != want {
			t.Fatalf("tItemOptions[%d] = %d, want %d (option lost in mail!)", k, gotOpts[k], want)
		}
	}
}

func TestAudit_TradeLockedReject_MissingItemAbort_AndDeathCancels(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	pA, connA := newTestClientAndPlayer(t, repo, ds, zMap, h, 9611, "LockA", 40, 2000, 2000)
	pB, connB := newTestClientAndPlayer(t, repo, ds, zMap, h, 9612, "LockB", 40, 2010, 2010)
	pA.Char.TCharacterState.Money = 5000
	pB.Char.TCharacterState.Money = 5000

	var eqID uint16
	for id := uint16(1); id < 60000; id++ {
		if info, ok := ds.ItemStore.GetItemInfo(id); ok && info != nil && info.Class == 5 && !h.getBelongRule(id).NoTrade {
			eqID = id
			break
		}
	}
	itA, ok := h.addItemToInventory(pA, eqID, 1, nil)
	if !ok {
		t.Fatalf("failed creating itemA")
	}

	// Iniciar Trade
	propBuf := make([]byte, 2)
	binary.LittleEndian.PutUint16(propBuf, pB.MapObjectID)
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_TRADE_PROPOSE_REQ, propBuf))
	h.HandlePacket(pB.Client, buildTestPacket(protocol.PROTO_NC_TRADE_PROPOSEYES_ACK, nil))

	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_TRADE_UPBOARD_REQ, []byte{byte(itA.Storage)}))
	cenBuf := make([]byte, 8)
	binary.LittleEndian.PutUint64(cenBuf, 1000)
	h.HandlePacket(pB.Client, buildTestPacket(protocol.PROTO_NC_TRADE_CENBOARDING_REQ, cenBuf))

	// Lock A -> intentar modificar Cen / Downboard / re-lock debe fallar (Zone.exe parity)
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_TRADE_BOARDLOCK_REQ, nil))
	connA.clear()
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_TRADE_DOWNBOARD_REQ, []byte{0}))
	if len(connA.findByOpcode(protocol.PROTO_NC_TRADE_DOWNBOARDFAIL_ACK)) == 0 {
		t.Fatalf("expected DOWNBOARDFAIL_ACK when board is locked")
	}
	connA.clear()
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_TRADE_CENBOARDING_REQ, cenBuf))
	if len(connA.findByOpcode(protocol.PROTO_NC_TRADE_CENBOARDINGFAIL_ACK)) == 0 {
		t.Fatalf("expected CENBOARDINGFAIL_ACK when board is locked")
	}
	connA.clear()
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_TRADE_BOARDLOCK_REQ, nil))
	if len(connA.findByOpcode(protocol.PROTO_NC_TRADE_BOARDLOCKFAIL_ACK)) == 0 {
		t.Fatalf("expected BOARDLOCKFAIL_ACK on duplicate lock")
	}

	// Simular desaparición del ítem de A antes del DECIDE -> debe abortar con TRADEFAIL_CMD y NO transferir Cen
	_ = repo.DeleteItem(itA.ItemKey)
	h.HandlePacket(pB.Client, buildTestPacket(protocol.PROTO_NC_TRADE_BOARDLOCK_REQ, nil))
	connA.clear()
	connB.clear()
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_TRADE_DECIDE_REQ, nil))
	h.HandlePacket(pB.Client, buildTestPacket(protocol.PROTO_NC_TRADE_DECIDE_REQ, nil))

	if len(connA.findByOpcode(protocol.PROTO_NC_TRADE_TRADEFAIL_CMD)) == 0 ||
		len(connB.findByOpcode(protocol.PROTO_NC_TRADE_TRADEFAIL_CMD)) == 0 {
		t.Fatalf("expected TRADEFAIL_CMD when boarded item vanished")
	}
	if pA.Char.TCharacterState.Money != 5000 || pB.Char.TCharacterState.Money != 5000 {
		t.Fatalf("money must not change on aborted trade: A=%d B=%d", pA.Char.TCharacterState.Money, pB.Char.TCharacterState.Money)
	}

	// Muerte de jugador durante Trade cancela la sesión y notifica al peer
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_TRADE_PROPOSE_REQ, propBuf))
	h.HandlePacket(pB.Client, buildTestPacket(protocol.PROTO_NC_TRADE_PROPOSEYES_ACK, nil))
	connB.clear()
	pA.Char.CurHP = 10
	ApplyPlayerDamageWithMinHP(pA, 999)
	if pA.ActiveTrade != nil || pB.ActiveTrade != nil {
		t.Fatalf("expected trade canceled upon player death")
	}
	if len(connB.findByOpcode(protocol.PROTO_NC_TRADE_CANCEL_CMD)) == 0 {
		t.Fatalf("expected peer to receive TRADE_CANCEL_CMD when partner dies")
	}
}

func TestAudit_BoothPartialSplit_AutoClose_BuyBooth_SearchAndDeath(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	seller, connS := newTestClientAndPlayer(t, repo, ds, zMap, h, 9621, "BoothSeller", 40, 3000, 3000)
	buyer, connB := newTestClientAndPlayer(t, repo, ds, zMap, h, 9622, "BoothBuyer", 40, 3050, 3050)
	seller.Char.TCharacterState.Money = 1000
	buyer.Char.TCharacterState.Money = 50000

	// Buscar ítem apilable (MaxLot >= 10) con categoría en MarketSearchInfo.shn
	var stackID uint16
	var stackCat uint32
	for id := uint16(1); id < 60000; id++ {
		info, ok := ds.ItemStore.GetItemInfo(id)
		if !ok || info == nil || info.MaxLot < 10 || h.getBelongRule(id).NoTrade {
			continue
		}
		if cat := h.getMarketSearchType(info.InxName); cat != 0 {
			stackID = id
			stackCat = cat
			break
		}
	}
	if stackID == 0 {
		t.Fatalf("no stackable categorized item found in SHN")
	}

	stackIt, ok := h.addItemToInventory(seller, stackID, 10, nil)
	if !ok {
		t.Fatalf("failed creating stack item")
	}

	// Abrir Booth de venta con 10 unidades a 100 Cen c/u
	openBuf := make([]byte, 31+12)
	copy(openBuf[0:30], "Potion Shop")
	openBuf[30] = 1 | (1 << 1)
	openBuf[31] = byte(stackIt.Storage)
	openBuf[32] = 0
	binary.LittleEndian.PutUint64(openBuf[33:41], 100)
	binary.LittleEndian.PutUint16(openBuf[41:43], 10)
	h.HandlePacket(seller.Client, buildTestPacket(protocol.PROTO_NC_BOOTH_OPEN_REQ, openBuf))
	if seller.ActiveBooth == nil {
		t.Fatalf("expected seller booth to open")
	}

	// 1. Verificar exclusión de distancia (<400u -> 0x0A53) al abrir segundo booth cerca
	buyerItem, _ := h.addItemToInventory(buyer, stackID, 2, nil)
	openNear := make([]byte, 31+12)
	copy(openNear[0:30], "Too Close")
	openNear[30] = 1 | (1 << 1)
	openNear[31] = byte(buyerItem.Storage)
	openNear[32] = 0
	binary.LittleEndian.PutUint64(openNear[33:41], 50)
	binary.LittleEndian.PutUint16(openNear[41:43], 2)
	connB.clear()
	h.HandlePacket(buyer.Client, buildTestPacket(protocol.PROTO_NC_BOOTH_OPEN_REQ, openNear))
	nearErr := uint16(0)
	for _, p := range connB.findByOpcode(protocol.PROTO_NC_BOOTH_OPEN_ACK) {
		if len(p.Payload) >= 2 {
			nearErr = binary.LittleEndian.Uint16(p.Payload[0:2])
		}
	}
	if nearErr != 0x0A53 {
		t.Fatalf("expected 0x0A53 when opening booth within 400u of another booth, got 0x%04X", nearErr)
	}

	// 2. Búsqueda por categoría correcta vs cooldown de 3s (0x31D8)
	connB.clear()
	searchReq := make([]byte, 6)
	binary.LittleEndian.PutUint32(searchReq[0:4], stackCat)
	h.HandlePacket(buyer.Client, buildTestPacket(protocol.PROTO_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_REQ, searchReq))
	sAcks := connB.findByOpcode(protocol.PROTO_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_ACK)
	if len(sAcks) == 0 || len(sAcks[0].Payload) < 3 || binary.LittleEndian.Uint16(sAcks[0].Payload[0:2]) != 0x31C8 || sAcks[0].Payload[2] != 1 {
		t.Fatalf("expected 1 match for category %d", stackCat)
	}
	// Inmediatamente repetir búsqueda -> debe devolver 0x31D8 por cooldown 3s
	connB.clear()
	h.HandlePacket(buyer.Client, buildTestPacket(protocol.PROTO_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_REQ, searchReq))
	sAcks2 := connB.findByOpcode(protocol.PROTO_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_ACK)
	if len(sAcks2) == 0 || binary.LittleEndian.Uint16(sAcks2[0].Payload[0:2]) != 0x31D8 {
		t.Fatalf("expected 0x31D8 cooldown on immediate second search")
	}
	// Resetear timestamp y buscar categoría distinta -> 0 resultados
	buyer.LastBoothSearchAt = time.Now().Add(-5 * time.Second)
	otherCat := stackCat + 1
	if otherCat > 7 {
		otherCat = 1
	}
	binary.LittleEndian.PutUint32(searchReq[0:4], otherCat)
	connB.clear()
	h.HandlePacket(buyer.Client, buildTestPacket(protocol.PROTO_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_REQ, searchReq))
	sAcks3 := connB.findByOpcode(protocol.PROTO_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_ACK)
	if len(sAcks3) == 0 || sAcks3[0].Payload[2] != 0 {
		t.Fatalf("expected 0 matches for wrong category %d, got %d", otherCat, sAcks3[0].Payload[2])
	}

	// 3. Compra parcial (3 de 10) -> fusión atómica en el stack existente de buyer (2 + 3 = 5)
	buyPart := make([]byte, 5)
	binary.LittleEndian.PutUint16(buyPart[0:2], seller.MapObjectID)
	buyPart[2] = 0
	binary.LittleEndian.PutUint16(buyPart[3:5], 3)
	h.HandlePacket(buyer.Client, buildTestPacket(protocol.PROTO_NC_BOOTH_ITEMTRADE_REQ, buyPart))

	if seller.Char.TCharacterState.Money != 1300 || buyer.Char.TCharacterState.Money != 49700 {
		t.Fatalf("partial booth cen mismatch: seller=%d buyer=%d", seller.Char.TCharacterState.Money, buyer.Char.TCharacterState.Money)
	}
	if seller.ActiveBooth == nil || seller.ActiveBooth.Slots[0].Lot != 7 {
		t.Fatalf("expected 7 units remaining in booth")
	}

	// 4. Comprar los 7 restantes -> auto-cierre del kiosco
	binary.LittleEndian.PutUint16(buyPart[3:5], 7)
	connS.clear()
	h.HandlePacket(buyer.Client, buildTestPacket(protocol.PROTO_NC_BOOTH_ITEMTRADE_REQ, buyPart))
	if seller.ActiveBooth != nil || seller.State == 5 {
		t.Fatalf("expected booth to auto-close when all slots sold out")
	}
	if seller.Char.TCharacterState.Money != 2000 || buyer.Char.TCharacterState.Money != 49000 {
		t.Fatalf("full booth cen mismatch: seller=%d buyer=%d", seller.Char.TCharacterState.Money, buyer.Char.TCharacterState.Money)
	}

	// 5. Modo Compra (Buy Booth): buyer abre booth comprando 2 unidades de stackID a 250 Cen; seller le vende 2 unidades
	_, _ = h.addItemToInventory(seller, stackID, 4, nil)
	buyOpen := make([]byte, 31+12)
	copy(buyOpen[0:30], "Buying Pots")
	buyOpen[30] = 0 | (1 << 1) // isSell=0, count=1
	buyOpen[31] = byte(buyerItem.Storage)
	buyOpen[32] = 0
	binary.LittleEndian.PutUint64(buyOpen[33:41], 250)
	binary.LittleEndian.PutUint16(buyOpen[41:43], 2)
	h.HandlePacket(buyer.Client, buildTestPacket(protocol.PROTO_NC_BOOTH_OPEN_REQ, buyOpen))
	if buyer.ActiveBooth == nil || buyer.ActiveBooth.IsSell {
		t.Fatalf("expected buy booth (IsSell=false) to open")
	}

	sellToBuyBooth := make([]byte, 5)
	binary.LittleEndian.PutUint16(sellToBuyBooth[0:2], buyer.MapObjectID)
	sellToBuyBooth[2] = 0
	binary.LittleEndian.PutUint16(sellToBuyBooth[3:5], 2)
	h.HandlePacket(seller.Client, buildTestPacket(protocol.PROTO_NC_BOOTH_ITEMTRADE_REQ, sellToBuyBooth))
	if buyer.ActiveBooth != nil {
		t.Fatalf("expected buy booth to auto-close once quota met")
	}
	if seller.Char.TCharacterState.Money != 2500 || buyer.Char.TCharacterState.Money != 48500 {
		t.Fatalf("buy booth cen mismatch: seller=%d buyer=%d", seller.Char.TCharacterState.Money, buyer.Char.TCharacterState.Money)
	}

	// 6. Muerte del vendedor cierra ActiveBooth automáticamente
	_, _ = h.addItemToInventory(buyer, stackID, 1, nil)
	h.HandlePacket(buyer.Client, buildTestPacket(protocol.PROTO_NC_BOOTH_OPEN_REQ, buyOpen))
	if buyer.ActiveBooth == nil {
		t.Fatalf("expected booth reopened before death test")
	}
	buyer.Char.CurHP = 10
	ApplyPlayerDamageWithMinHP(buyer, 999)
	if buyer.ActiveBooth != nil {
		t.Fatalf("expected booth closed upon owner death")
	}
}
