package zone

import (
	"math"
	"sync"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestSecurity_BuyWithoutNPCRejected(t *testing.T) {
	h, _, player, conn := setupItemBlockTestEnv(t)
	repo := h.charRepo
	player.Char.Level = 100
	player.Char.TCharacterState.Money = 1000000
	player.OpenNPCMobID = 0 // Sin NPC abierto (intento de inyección de paquete)

	var targetID uint16
	for id := uint16(1); id < 10000; id++ {
		if info, ok := h.itemStore.GetItemInfo(id); ok && info != nil && info.BuyPrice > 0 {
			targetID = id
			break
		}
	}
	if targetID == 0 {
		t.Fatal("no buyable item found")
	}

	req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_BUY_REQ)
	req.WriteUint16(targetID)
	req.WriteUint32(1)
	h.handleItemBuyReq(player.Client, protocol.NewPacket(req.Data()))

	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_BUY_ACK); code != errItemBuyNotInShop {
		t.Fatalf("buy without open NPC err = 0x%04X, want 0x%04X", code, errItemBuyNotInShop)
	}
	items, _ := repo.GetCharacterItems(player.Char.ID)
	if len(items) != 0 {
		t.Fatalf("expected 0 items created when buying without NPC, got %d", len(items))
	}
	if player.Char.TCharacterState.Money != 1000000 {
		t.Fatalf("money modified on rejected buy: got %d", player.Char.TCharacterState.Money)
	}
}

func TestSecurity_MailBlockedDuringTradeAndDoubleClaimRejected(t *testing.T) {
	h, _, sender, senderConn := setupItemBlockTestEnv(t)
	repo := h.charRepo
	sender.Char.TCharacterState.Money = 50000

	// Crear destinatario en el repo
	receiverChar := &database.Character{
		ID:        999202,
		AccountID: 2,
		Name:      "MailVictim",
		Level:     10,
		Job:       1,
		TCharacterState: database.TCharacterState{
			Money: 1000,
		},
	}
	_ = repo.CreateCharacter(receiverChar)

	// Crear un ítem intercambiable en Box 9 slot 0 del remitente
	it := &database.Item{
		ItemKey:     7770001,
		Owner:       sender.Char.ID,
		StorageType: 9,
		Storage:     0,
		ItemID:      1,
		Flags:       1,
	}
	_ = repo.CreateItem(it)

	// 1. Intentar enviar correo mientras ActiveTrade != nil -> debe rechazarse
	sender.ActiveTrade = &SafeTradeSession{}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_SEND_REQ)
	pw.WriteString(receiverChar.Name, 16)
	pw.WriteUint32(0)
	pw.WriteString("DupeTest", 32)
	pw.WriteString("Body", 512)
	pw.WriteUint32(10000)
	pw.WriteUint32(0) // slot 0
	h.handleMailSendReq(sender.Client, protocol.NewPacket(pw.Data()))

	if code := lastErrU16(t, senderConn, protocol.PROTO_NC_MAIL_SEND_ACK); code == 0 {
		t.Fatal("mail send during ActiveTrade must fail, got success (0)")
	}
	if sender.Char.TCharacterState.Money != 50000 {
		t.Fatalf("sender money changed during rejected mail: %d", sender.Char.TCharacterState.Money)
	}
	if found := h.findItemAt(sender.Char.ID, 9, 0); found == nil {
		t.Fatal("sender item disappeared on rejected mail")
	}
	sender.ActiveTrade = nil
	clearCapture(senderConn)

	// 2. Envío legítimo + intento de doble reclamo (double-claim)
	pw2 := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_SEND_REQ)
	pw2.WriteString(receiverChar.Name, 16)
	pw2.WriteUint32(0)
	pw2.WriteString("Legit", 32)
	pw2.WriteString("Body", 512)
	pw2.WriteUint32(5000)
	pw2.WriteUint32(0)
	h.handleMailSendReq(sender.Client, protocol.NewPacket(pw2.Data()))
	if code := lastErrU16(t, senderConn, protocol.PROTO_NC_MAIL_SEND_ACK); code != 0 {
		t.Fatalf("legit mail send failed with %d", code)
	}
	if h.findItemAt(sender.Char.ID, 9, 0) != nil {
		t.Fatal("sender item was not removed after mail send")
	}

	mails, _ := repo.ListMails(receiverChar.ID, false)
	if len(mails) != 1 {
		t.Fatalf("expected 1 mail in receiver inbox, got %d", len(mails))
	}
	mailID := mails[0].ID

	// Primer reclamo debe funcionar; segundo debe fallar
	if err := repo.ClaimMailAttachments(mailID, receiverChar.ID, true, true); err != nil {
		t.Fatalf("first ClaimMailAttachments failed: %v", err)
	}
	if err := repo.ClaimMailAttachments(mailID, receiverChar.ID, true, true); err == nil {
		t.Fatal("second ClaimMailAttachments MUST fail (double-claim dupe!)")
	}
}

func TestSecurity_BoothOverflowAndDuplicateSlotRejected(t *testing.T) {
	h, _, seller, sellerConn := setupItemBlockTestEnv(t)
	repo := h.charRepo
	it := &database.Item{
		ItemKey:     7770002,
		Owner:       seller.Char.ID,
		StorageType: 9,
		Storage:     0,
		ItemID:      1,
		Flags:       5,
	}
	_ = repo.CreateItem(it)

	// 1. Abrir Booth con UnitCost * Lot > MaxInt64 (overflow) -> 0x0A42
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_OPEN_REQ)
	pw.WriteString("OverflowShop", 30)
	pw.WriteByte((1 << 1) | 1) // 1 item, isSell=true
	pw.WriteByte(0)            // invSlot 0
	pw.WriteByte(0)            // boothSlot 0
	pw.WriteUint64(uint64(math.MaxInt64))
	pw.WriteUint16(2) // MaxInt64 * 2 overflows int64!
	h.handleBoothOpenReq(seller.Client, protocol.NewPacket(pw.Data()))
	if code := lastErrU16(t, sellerConn, protocol.PROTO_NC_BOOTH_OPEN_ACK); code != 0x0A42 {
		t.Fatalf("booth overflow open err = 0x%04X, want 0x0A42", code)
	}
	if seller.ActiveBooth != nil {
		t.Fatal("booth must not open on UnitCost*Lot overflow")
	}
	clearCapture(sellerConn)

	// 2. Abrir Booth poniendo el MISMO invSlot=0 en dos boothSlots distintos -> 0x0A43
	pw2 := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_OPEN_REQ)
	pw2.WriteString("DupSlotShop", 30)
	pw2.WriteByte((2 << 1) | 1) // 2 items, isSell=true
	pw2.WriteByte(0)            // invSlot 0
	pw2.WriteByte(0)            // boothSlot 0
	pw2.WriteUint64(100)
	pw2.WriteUint16(1)
	pw2.WriteByte(0) // mismo invSlot 0!
	pw2.WriteByte(1) // boothSlot 1
	pw2.WriteUint64(100)
	pw2.WriteUint16(1)
	h.handleBoothOpenReq(seller.Client, protocol.NewPacket(pw2.Data()))
	if code := lastErrU16(t, sellerConn, protocol.PROTO_NC_BOOTH_OPEN_ACK); code != 0x0A43 {
		t.Fatalf("booth duplicate invSlot err = 0x%04X, want 0x0A43", code)
	}
	if seller.ActiveBooth != nil {
		t.Fatal("booth must not open with duplicate inventory slots")
	}
}

func TestSecurity_GuildStorageConcurrentWithdrawBounded(t *testing.T) {
	h, _, p1, _ := setupItemBlockTestEnv(t)
	repo := h.charRepo
	gID, err := repo.CreateGuild(p1.Char.ID, "AntiDupeGuild", "", 1)
	if err != nil {
		t.Fatalf("CreateGuild failed: %v", err)
	}
	_ = repo.SetGuildMoney(gID, 10000)
	p1.Char.TCharacterState.Money = 0

	// 2 goroutines intentando retirar los 10000 al mismo tiempo
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_GUILD_STORAGE_WITHDRAW_REQ)
			pw.WriteUint64(10000)
			h.handleItemGuildStorageWithdrawReq(p1.Client, protocol.NewPacket(pw.Data()))
		}()
	}
	wg.Wait()

	if p1.Char.TCharacterState.Money != 10000 {
		t.Fatalf("concurrent guild withdraw duped money! got %d, want 10000", p1.Char.TCharacterState.Money)
	}
}

func TestSecurity_CasinoCoinOverflowRejected(t *testing.T) {
	h, _, p, conn := setupItemBlockTestEnv(t)
	p.Char.TCharacterState.Money = 1000
	p.CasinoCoins = 0

	// 1e17 * 100 desbordaría int64 a negativo; debe rechazarse con 0x280c sin tocar oro ni coins
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_BUY_REQ)
	pw.WriteUint64(100000000000000000)
	h.handleGambleCoinBuyReq(p.Client, protocol.NewPacket(pw.Data()))

	if code := lastErrU16(t, conn, protocol.PROTO_NC_GAMBLE_COIN_BUY_ACK); code != 0x280c {
		t.Fatalf("casino overflow buy err = 0x%04X, want 0x280C", code)
	}
	if p.Char.TCharacterState.Money != 1000 || p.CasinoCoins != 0 {
		t.Fatalf("casino overflow mutated state: money=%d coins=%d", p.Char.TCharacterState.Money, p.CasinoCoins)
	}
	clearCapture(conn)

	// También debe rechazar venta con overflow
	pwSell := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_SELL_REQ)
	pwSell.WriteUint64(100000000000000000)
	h.handleGambleCoinSellReq(p.Client, protocol.NewPacket(pwSell.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_GAMBLE_COIN_SELL_ACK); code != 0x2814 {
		t.Fatalf("casino overflow sell err = 0x%04X, want 0x2814", code)
	}
}

