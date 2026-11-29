package zone

import (
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlock3_ForgeUpgradeSocketsGemsDismantleMixRandomOpt(t *testing.T) {
	h, _, player, conn := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds

	// Verificar que todos los SpecialItemIdent y SingleData oficiales existen en data/
	for _, name := range []string{"Karis", "EnchantSocketAdd", "EnchantSocketReload", "RandomOption", "RandomOption_Recover"} {
		if _, ok := h.getSpecialItemID(name); !ok {
			t.Fatalf("missing SpecialItemIdent %q in ItemInfo.shn", name)
		}
	}
	if v, ok := h.getSingleDataValue("LimitRandomOption"); !ok || v != 10 {
		t.Fatalf("SingleData LimitRandomOption = %d (ok=%v), want 10", v, ok)
	}
	if v, ok := h.getSingleDataValue("AddMixItem"); !ok || v != 928 {
		t.Fatalf("SingleData AddMixItem = %d (ok=%v), want 928", v, ok)
	}
	if v, ok := h.getSingleDataValue("MixMinUpgrade"); !ok || v != 7 {
		t.Fatalf("SingleData MixMinUpgrade = %d (ok=%v), want 7", v, ok)
	}

	// 1. NEW_UPGRADE: rechaza Grade < 6 con 0x3807 (0x0053E63C)
	lowEq := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: 0, Flags: 1} // LeatherBoots Grade 1
	stone := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 1, ItemID: 1, Flags: 5}
	_ = h.charRepo.CreateItem(lowEq)
	_ = h.charRepo.CreateItem(stone)
	nuReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_NEW_UPGRADE_REQ)
	nuReq.WriteByte(0)
	nuReq.WriteByte(1)
	h.handleItemNewUpgradeReq(player.Client, protocol.NewPacket(nuReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_NEW_UPGRADE_ACK); code != errNewUpgradeBadGrade {
		t.Fatalf("new upgrade Grade<6 err = 0x%04X, want 0x3807", code)
	}
	clearCapture(conn)

	// 2. ENCHANT_ADD_NEW_SOCKET: solo arma (Class==5 -> 0x20A4), drill == EnchantSocketAdd (-> 0x20A3), máx 1 socket creado (-> 0x20A5)
	var weaponID uint16
	for id := uint16(1); id < 20000; id++ {
		if info, ok := h.itemStore.GetItemInfo(id); ok && info != nil && info.Class == 5 && info.Grade == 3 {
			weaponID = id
			break
		}
	}
	weapon := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 2, ItemID: weaponID, Flags: 1}
	_ = h.charRepo.CreateItem(weapon)
	drillID, _ := h.getSpecialItemID("EnchantSocketAdd")
	drill := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 3, ItemID: drillID, Flags: 3}
	_ = h.charRepo.CreateItem(drill)

	// 2a. Non-weapon -> 0x20A4
	sockNonWep := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_ENCHANT_ADD_NEW_SOCKET_REQ)
	sockNonWep.WriteUint16((uint16(9) << 10) | 0) // boots
	sockNonWep.WriteUint16((uint16(9) << 10) | 3) // drill
	h.handleItemEnchantAddNewSocketReq(player.Client, protocol.NewPacket(sockNonWep.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_ENCHANT_ADD_NEW_SOCKET_ACK); code != errEnchantSocketNotWeapon {
		t.Fatalf("add socket non-weapon err = 0x%04X, want 0x20A4", code)
	}
	clearCapture(conn)

	// 2b. Wrong drill -> 0x20A3
	sockBadDrill := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_ENCHANT_ADD_NEW_SOCKET_REQ)
	sockBadDrill.WriteUint16((uint16(9) << 10) | 2)
	sockBadDrill.WriteUint16((uint16(9) << 10) | 1)
	h.handleItemEnchantAddNewSocketReq(player.Client, protocol.NewPacket(sockBadDrill.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_ENCHANT_ADD_NEW_SOCKET_ACK); code != errEnchantSocketBadDrill {
		t.Fatalf("add socket wrong drill err = 0x%04X, want 0x20A3", code)
	}
	clearCapture(conn)

	// 2c. 1st created socket succeeds (0x20A0) and increments BOTH 523 and 524; 2nd fails with 0x20A5 (max 1!)
	sockOK := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_ENCHANT_ADD_NEW_SOCKET_REQ)
	sockOK.WriteUint16((uint16(9) << 10) | 2)
	sockOK.WriteUint16((uint16(9) << 10) | 3)
	h.handleItemEnchantAddNewSocketReq(player.Client, protocol.NewPacket(sockOK.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_ENCHANT_ADD_NEW_SOCKET_ACK); code != errEnchantSocketSuccess {
		t.Fatalf("1st add socket err = 0x%04X, want 0x20A0", code)
	}
	opts, _ := h.charRepo.GetItemOptions(weapon.ItemKey)
	if opts[iotMaxSocket] != 1 || opts[iotCreatedSocket] != 1 {
		t.Fatalf("expected totalSocket=1 and createdSocket=1, got %d/%d", opts[iotMaxSocket], opts[iotCreatedSocket])
	}
	clearCapture(conn)

	h.handleItemEnchantAddNewSocketReq(player.Client, protocol.NewPacket(sockOK.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_ENCHANT_ADD_NEW_SOCKET_ACK); code != errEnchantSocketMax {
		t.Fatalf("2nd add socket err = 0x%04X, want 0x20A5 (max 1)", code)
	}
	clearCapture(conn)

	// 3. MOVER_UPGRADE: Modo 1 (mainGrade < maxGrade) es 100% éxito, newGrade = main + sub + 1
	var moverID uint16
	for id := uint16(1); id < 20000; id++ {
		if info, ok := h.itemStore.GetItemInfo(id); ok && info != nil && info.Class == 0x17 && !h.isRareMoverItemID(id) {
			moverID = id
			break
		}
	}
	if moverID != 0 {
		m1 := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 10, ItemID: moverID, Flags: 1}
		m2 := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 11, ItemID: moverID, Flags: 1}
		_ = h.charRepo.CreateItem(m1)
		_ = h.charRepo.CreateItem(m2)
		_ = h.charRepo.SetItemOption(m1.ItemKey, iotMoverGrade, 1)
		_ = h.charRepo.SetItemOption(m2.ItemKey, iotMoverGrade, 1)

		mvReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_MOVER_UPGRADE_REQ)
		mvReq.WriteByte(10)
		mvReq.WriteByte(11)
		h.handleItemMoverUpgradeReq(player.Client, protocol.NewPacket(mvReq.Data()))
		if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_MOVER_UPGRADE_ACK); code != errMoverUpgradeSuccess {
			t.Fatalf("mover upgrade mode 1 err = 0x%04X, want 0x3228", code)
		}
		mOpts, _ := h.charRepo.GetItemOptions(m1.ItemKey)
		if mOpts[iotMoverGrade] != 3 { // 1 + 1 + 1 = 3
			t.Fatalf("mover upgrade mode 1 newGrade = %d, want 3", mOpts[iotMoverGrade])
		}
		clearCapture(conn)
	}

	// 4. DISMANTLE: por curLv entrega Karis (0x14D504C2) en cantidad exacta (sin RNG)
	_ = h.charRepo.SetItemOption(weapon.ItemKey, iotUpgradeGrade, 5) // +5 en ItemDismantle.shn tiene qty > 0
	karisID, _ := h.getSpecialItemID("Karis")
	disReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DISMANTLE_REQ)
	disReq.WriteByte(2)
	h.handleItemDismantleReq(player.Client, protocol.NewPacket(disReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_DISMANTLE_ACK); code != errDismantleSuccess {
		t.Fatalf("dismantle +5 weapon err = 0x%04X, want 0x1680", code)
	}
	foundKaris := false
	items, _ := h.charRepo.GetCharacterItems(player.Char.ID)
	for _, it := range items {
		if it != nil && it.StorageType == 9 && it.ItemID == karisID && it.Flags > 0 {
			foundKaris = true
			break
		}
	}
	if !foundKaris {
		t.Fatalf("expected Karis (ItemID=%d) in inventory after dismantle", karisID)
	}
	clearCapture(conn)

	// 5. RANDOMOPTION_RECOVER: consume recoverCount unidades de RandomOption_Recover (0x14D504D8), si faltan -> 0x3256
	_ = h.charRepo.SetItemOption(lowEq.ItemKey, iotRandomChangeCount, 4)
	recReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RANDOMOPTION_RECOVER_COUNT_LIMIT_REQ)
	recReq.WriteByte(0) // lowEq
	recReq.WriteByte(2) // recoverCount = 2
	h.handleRandomOptionRecoverCountLimitReq(player.Client, protocol.NewPacket(recReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_RANDOMOPTION_RECOVER_COUNT_LIMIT_ACK); code != errRandomRecoverNoCatalyst {
		t.Fatalf("recover without catalyst err = 0x%04X, want 0x3256", code)
	}
	clearCapture(conn)

	recID, _ := h.getSpecialItemID("RandomOption_Recover")
	cat := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 15, ItemID: recID, Flags: 3}
	_ = h.charRepo.CreateItem(cat)
	h.handleRandomOptionRecoverCountLimitReq(player.Client, protocol.NewPacket(recReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_RANDOMOPTION_RECOVER_COUNT_LIMIT_ACK); code != errRandomRecoverSuccess {
		t.Fatalf("recover with catalyst err = 0x%04X, want 0x3251", code)
	}
	eqOpts, _ := h.charRepo.GetItemOptions(lowEq.ItemKey)
	if eqOpts[iotRandomChangeCount] != 2 || cat.Flags != 1 {
		t.Fatalf("expected changeCount=2 and catalyst Flags=1, got count=%d cat=%d", eqOpts[iotRandomChangeCount], cat.Flags)
	}
	clearCapture(conn)

	// 6. MIX_ITEM: subSlot obligatorio (0xFF -> 0x37C5); left != right -> 0x37C4
	mixBadSub := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_MIX_ITEM_REQ)
	mixBadSub.WriteByte(0xFF)
	mixBadSub.WriteByte(0)
	mixBadSub.WriteByte(1)
	h.handleItemMixItemReq(player.Client, protocol.NewPacket(mixBadSub.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_MIX_ITEM_ACK); code != errMixBadSubItem {
		t.Fatalf("mix with 0xFF subSlot err = 0x%04X, want 0x37C5", code)
	}
}
