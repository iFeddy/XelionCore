package zone

import (
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlock7_AmountPoolSubclassesCooldownsAndMinimon(t *testing.T) {
	h, zMap, player, conn := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	h.fieldStore = ds.FieldStore
	zMap.handler = h
	player.Char.Level = 50
	player.Char.Job = 1
	player.MaxHP = 1000
	player.MaxSP = 500

	// 1. AmountHP (Class 24: HPMPotion1): descuenta del pool sin borrar el ítem mientras quede saldo
	if info, ok := h.itemStore.GetItemInfoByName("HPMPotion1"); ok && info != nil {
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		_ = h.charRepo.SetItemOption(it.ItemKey, iotAmount, 2000)
		player.Char.CurHP = 600
		clearCapture(conn)

		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(0)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

		if player.Char.CurHP != 1000 {
			t.Errorf("AmountHP expected CurHP=1000, got %d", player.Char.CurHP)
		}
		if h.findItemAt(player.Char.ID, 9, 0) == nil {
			t.Fatalf("AmountHP should NOT be deleted while pool > 0")
		}
		opts, _ := h.charRepo.GetItemOptions(it.ItemKey)
		if opts[iotAmount] != 1600 {
			t.Errorf("AmountHP expected remaining pool=1600, got %d", opts[iotAmount])
		}
	}

	// 2. GBCoin (Class 29: GB_Coin01): acredita CasinoCoins y emite PROTO_NC_GAMBLE_COIN_CHANGE_CMD
	if info, ok := h.itemStore.GetItemInfoByName("GB_Coin01"); ok && info != nil {
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 1, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		before := player.CasinoCoins
		clearCapture(conn)

		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(1)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

		if player.CasinoCoins <= before {
			t.Errorf("GBCoin expected CasinoCoins > %d, got %d", before, player.CasinoCoins)
		}
		if pkts := conn.findByOpcode(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD); len(pkts) == 0 {
			t.Errorf("expected PROTO_NC_GAMBLE_COIN_CHANGE_CMD")
		}
	}

	// 3. MobCardOpen (Class 30: CC_Closed): otorga carta Class 31 + emite PROTO_NC_COLLECT_CARDOPEN_CMD (0xC407) con err=0x2B80
	if info, ok := h.itemStore.GetItemInfoByName("CC_Closed"); ok && info != nil {
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 2, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		clearCapture(conn)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(2)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

		items, _ := h.charRepo.GetCharacterItems(player.Char.ID)
		var grantedCard *database.Item
		for _, ci := range items {
			if ci != nil && ci.StorageType == 9 {
				if cInfo, ok := h.itemStore.GetItemInfo(ci.ItemID); ok && cInfo != nil && cInfo.Class == 31 {
					grantedCard = ci
					break
				}
			}
		}
		if grantedCard == nil {
			t.Errorf("MobCardOpen expected a Class 31 card granted in Box 9")
		} else {
			openPkts := conn.findByOpcode(protocol.PROTO_NC_COLLECT_CARDOPEN_CMD)
			if len(openPkts) == 0 || len(openPkts[0].Payload) < 3 {
				t.Fatalf("MobCardOpen expected PROTO_NC_COLLECT_CARDOPEN_CMD (0xC407), got count=%d", len(openPkts))
			}
			gotErr := uint16(openPkts[0].Payload[0]) | (uint16(openPkts[0].Payload[1]) << 8)
			gotSlot := openPkts[0].Payload[2]
			if gotErr != 0x2B80 {
				t.Errorf("0xC407 err = 0x%04X, want 0x2B80", gotErr)
			}
			if int16(gotSlot) != grantedCard.Storage {
				t.Errorf("0xC407 slot = %d, want %d", gotSlot, grantedCard.Storage)
			}
		}
	}

	// 4. WTL_* (Class 16) + LicenceClear sobre arma equipada (Box 8, Slot_Weapon)
	wpn := &database.Item{StorageType: 8, Owner: player.Char.ID, Storage: int16(Slot_Weapon), ItemID: 1, Flags: 1}
	_ = h.charRepo.CreateItem(wpn)
	if wtlInfo, ok := h.itemStore.GetItemInfoByName("WTL_Ratman"); ok && wtlInfo != nil {
		wtlIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 3, ItemID: wtlInfo.ID, Flags: 1}
		_ = h.charRepo.CreateItem(wtlIt)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(3)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

		opts, _ := h.charRepo.GetItemOptions(wpn.ItemKey)
		wantMobID := int64(h.resolveWTLMobID(wtlInfo))
		if opts[iotWPLicenseMob] != wantMobID || wantMobID == int64(wtlInfo.ID) {
			t.Errorf("WTL_Ratman expected real MobID iotWPLicenseMob=%d (not itemID %d), got %d", wantMobID, wtlInfo.ID, opts[iotWPLicenseMob])
		}
	}
	if lcInfo, ok := h.itemStore.GetItemInfoByName("LicenseClear"); ok && lcInfo != nil {
		lcIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 4, ItemID: lcInfo.ID, Flags: 1}
		_ = h.charRepo.CreateItem(lcIt)
		clearCapture(conn)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(4)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

		opts, _ := h.charRepo.GetItemOptions(wpn.ItemKey)
		if opts[iotWPLicenseMob] != 0 {
			t.Errorf("LicenseClear expected iotWPLicenseMob=0, got %d", opts[iotWPLicenseMob])
		}
		if pkts := conn.findByOpcode(protocol.PROTO_NC_CHARGED_DELETEWEAPONTITLE_CMD); len(pkts) == 0 {
			t.Errorf("expected PROTO_NC_CHARGED_DELETEWEAPONTITLE_CMD (0x900B)")
		}
	}

	// 5. UseItemPet (Class 36: P_Slime): registra en tPetNew, consume la cápsula del inventario (diseño intencional Class 36) y emite PROTO_NC_BRIEFINFO_REGENPET_CMD
	if petInfo, ok := h.itemStore.GetItemInfoByName("P_Slime"); ok && petInfo != nil {
		petIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 5, ItemID: petInfo.ID, Flags: 1}
		_ = h.charRepo.CreateItem(petIt)
		clearCapture(conn)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(5)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

		if player.Pet == nil || player.Pet.ItemID != petInfo.ID || player.Pet.PupID != 1 || player.ActivePet == nil || player.ActivePet.PetID == 0 {
			t.Fatalf("UseItemPet expected summoned P_Slime (ItemID=%d, PupID=1), got Pet=%+v ActivePet=%+v", petInfo.ID, player.Pet, player.ActivePet)
		}
		if h.findItemAt(player.Char.ID, 9, 5) != nil {
			t.Errorf("UseItemPet (Class 36 intentional design) should move pet capsule out of inventory into tPetNew")
		}
		if pkts := conn.findByOpcode(protocol.PROTO_NC_BRIEFINFO_REGENPET_CMD); len(pkts) == 0 {
			t.Errorf("expected PROTO_NC_BRIEFINFO_REGENPET_CMD (0x1C1C)")
		}
	}

	// 6. Cooldown (0x070D) + USEABORT (0x3019)
	if potInfo, ok := h.itemStore.GetItemInfoByName("HPPotion01"); ok && potInfo != nil {
		potIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 6, ItemID: potInfo.ID, Flags: 5}
		_ = h.charRepo.CreateItem(potIt)
		player.ItemUseEndAt = time.Now().Add(5 * time.Second)
		clearCapture(conn)

		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(6)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))
		if got := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_USE_ACK); got != 0x070D {
			t.Errorf("expected 0x070D during active ItemUseEndAt, got 0x%04X", got)
		}

		// USEABORT limpia ItemUseEndAt
		abortPkt := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USEABORT_CMD)
		h.handleItemUseAbortCmd(player.Client, protocol.NewPacket(abortPkt.Data()))
		if !player.ItemUseEndAt.IsZero() {
			t.Errorf("expected ItemUseEndAt cleared after USEABORT")
		}
	}

	// 7. Minimon Auto-Use en GameLoop (tickMinimonAutoUse)
	if potInfo, ok := h.itemStore.GetItemInfoByName("HPPotion01"); ok && potInfo != nil {
		player.MinimonNormalSlots[0] = potInfo.ID
		if !player.hasActiveMinimonAutoUse() {
			t.Fatalf("expected hasActiveMinimonAutoUse == true")
		}
		player.Char.CurHP = 300 // < 70% de 1000
		player.LastMinimonUseAt = time.Time{}
		clearCapture(conn)

		gl := NewMapGameLoop(zMap)
		gl.Step1s()

		if player.Char.CurHP <= 300 {
			t.Errorf("expected Minimon auto-use to heal HP above 300, got %d", player.Char.CurHP)
		}
	}
}
