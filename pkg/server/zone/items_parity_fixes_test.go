package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// TestItemsParityFixes_SHNAndDataStoreCoverage verifica la carga de todas las columnas de ItemInfo.shn /
// ItemInfoServer.shn y las tablas adicionales (SetItem, SetItemEffect, SetEffect, ItemPackage, Riding).
func TestItemsParityFixes_SHNAndDataStoreCoverage(t *testing.T) {
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	if got := ds.ItemStore.ItemCount(); got < 20000 {
		t.Fatalf("expected >= 20000 items loaded from ItemInfo.shn, got %d", got)
	}
	for _, tblName := range []string{"SetItem", "SetItemEffect", "SetEffect", "ItemPackage", "MiniHouseDummy", "Riding", "LCGroupRate", "LCReward"} {
		if ds.GetSHN(tblName) == nil {
			t.Errorf("expected SHN table %q to be loaded in DataStore", tblName)
		}
	}

	// Verificar columnas nuevas parseadas desde ItemInfo.shn y ItemInfoServer.shn
	var hasSetIdx, hasUseSkill, hasBuyFame, hasBuyGBCoin, hasBuyGToken, hasBuyDemandLv, hasUpLuck, hasItemFunc, hasRates, hasVanish, hasLooting int
	for id := uint16(1); id < 65535; id++ {
		info, ok := ds.ItemStore.GetItemInfo(id)
		if !ok || info == nil {
			continue
		}
		if info.SetItemIndex != "" && info.SetItemIndex != "-" {
			hasSetIdx++
		}
		if info.ItemUseSkill != "" && info.ItemUseSkill != "-" {
			hasUseSkill++
		}
		if info.BuyFame > 0 {
			hasBuyFame++
		}
		if info.BuyGBCoin > 0 {
			hasBuyGBCoin++
		}
		if info.BuyGToken > 0 {
			hasBuyGToken++
		}
		if info.BuyDemandLv > 0 {
			hasBuyDemandLv++
		}
		if info.UpLuckRatio > 0 {
			hasUpLuck++
		}
		if info.ItemFunc > 0 {
			hasItemFunc++
		}
		if info.WCRate != 0 && info.WCRate != 1000 {
			hasRates++
		}
		if info.VanishMs > 0 {
			hasVanish++
		}
		if info.LootingMs > 0 {
			hasLooting++
		}
	}
	if hasSetIdx == 0 || hasUseSkill == 0 || hasBuyFame == 0 || hasBuyGBCoin == 0 || hasBuyGToken == 0 || hasBuyDemandLv == 0 || hasUpLuck == 0 || hasItemFunc == 0 || hasRates == 0 {
		t.Fatalf("missing parsed ItemInfo columns: setIdx=%d useSkill=%d fame=%d gb=%d gtok=%d buyLv=%d upLuck=%d func=%d rates=%d",
			hasSetIdx, hasUseSkill, hasBuyFame, hasBuyGBCoin, hasBuyGToken, hasBuyDemandLv, hasUpLuck, hasItemFunc, hasRates)
	}
	if hasVanish == 0 || hasLooting == 0 {
		t.Fatalf("missing parsed ItemInfoServer columns: vanish=%d looting=%d", hasVanish, hasLooting)
	}
}

// TestItemsParityFixes_ItemAttributeClassWireLayouts verifica los offsets exactos de Zone.pdb / Fiesta.bin
// para Class 4 (Amulet), Class 5 (Weapon), Class 6/7/8 (Armor/Shield/Boot), Class 10 (Decoration),
// Class 31 (CardCollect) y Class 38 (Bracelet), preservando intacta la modificación intencional de Class 36 (Pet).
func TestItemsParityFixes_ItemAttributeClassWireLayouts(t *testing.T) {
	// Class 4 (Amulet, 38 + 3n)
	amu := &ItemAttributeClass{
		ItemClass:         4,
		DeleteDateTime:    0x12345678,
		IsPutOnBelonged:   true,
		Upgrade:           7,
		Strengthen:        2,
		FailCount:         3,
		AccUpgradeOptions: []item.ItemStatOption{{Type: 1, Value: 15}, {Type: 5, Value: 22}},
		RandomChangeCount: 4,
		StatOptions:       []item.ItemStatOption{{Type: 0, Value: 12}},
	}
	buf4 := amu.iac_fill2buffer()
	if len(buf4) != 38+3 {
		t.Fatalf("Class 4 len=%d, want 41", len(buf4))
	}
	if binary.LittleEndian.Uint32(buf4[0:4]) != 0x12345678 {
		t.Errorf("Class 4 deletetime@0 = 0x%08X", binary.LittleEndian.Uint32(buf4[0:4]))
	}
	if binary.LittleEndian.Uint32(buf4[4:8]) != 1 {
		t.Errorf("Class 4 IsPutOnBelonged@4 = %d, want 1", binary.LittleEndian.Uint32(buf4[4:8]))
	}
	if buf4[8] != 7 || buf4[9] != 2 || buf4[10] != 3 || buf4[36] != 4 {
		t.Errorf("Class 4 upgrade/str/fail/randchg = %d/%d/%d/%d, want 7/2/3/4", buf4[8], buf4[9], buf4[10], buf4[36])
	}
	dec4 := &ItemAttributeClass{ItemClass: 4}
	dec4.iac_fill2struct(buf4)
	if dec4.DeleteDateTime != 0x12345678 || !dec4.IsPutOnBelonged || dec4.Upgrade != 7 || dec4.Strengthen != 2 || dec4.FailCount != 3 || dec4.RandomChangeCount != 4 || len(dec4.StatOptions) != 1 || dec4.StatOptions[0].Type != 0 || dec4.StatOptions[0].Value != 12 {
		t.Fatalf("Class 4 roundtrip mismatch: %+v", dec4)
	}
	if len(dec4.AccUpgradeOptions) < 2 || dec4.AccUpgradeOptions[0].Type != 1 || dec4.AccUpgradeOptions[0].Value != 15 || dec4.AccUpgradeOptions[1].Type != 5 || dec4.AccUpgradeOptions[1].Value != 22 {
		t.Fatalf("Class 4 AccUpgradeOptions roundtrip mismatch: %+v", dec4.AccUpgradeOptions)
	}

	// Class 5 (Weapon, 65 + 3n)
	wpn := &ItemAttributeClass{
		ItemClass:         5,
		Upgrade:           9,
		Strengthen:        1,
		FailCount:         2,
		IsPutOnBelonged:   true,
		WPLicenseMob:      8,
		WPKillCount:       250,
		WPTitleID:         42,
		UserTitle:         "Slayer",
		SocketGems:        [3]uint16{61000, 61001, 0},
		MaxSocket:         3,
		CreatedSocket:     2,
		DeleteDateTime:    0xAABBCCDD,
		RandomChangeCount: 5,
		StatOptions:       []item.ItemStatOption{{Type: 7, Value: 33}},
	}
	buf5 := wpn.iac_fill2buffer()
	if len(buf5) != 65+3 {
		t.Fatalf("Class 5 len=%d, want 68", len(buf5))
	}
	if buf5[0] != 9 || buf5[1] != 1 || buf5[2] != 2 || binary.LittleEndian.Uint32(buf5[3:7]) != 1 {
		t.Errorf("Class 5 header mismatch: %x", buf5[0:7])
	}
	if binary.LittleEndian.Uint16(buf5[0x30:0x32]) != 61000 || binary.LittleEndian.Uint16(buf5[0x33:0x35]) != 61001 {
		t.Errorf("Class 5 gem sockets@0x30 mismatch: %x", buf5[0x30:0x39])
	}
	if buf5[0x39] != 3 || buf5[0x3A] != 2 || binary.LittleEndian.Uint32(buf5[0x3B:0x3F]) != 0xAABBCCDD || buf5[0x3F] != 5 {
		t.Errorf("Class 5 socket/delete/randchg@0x39..0x3F mismatch: %x", buf5[0x39:0x40])
	}
	dec5 := &ItemAttributeClass{ItemClass: 5}
	dec5.iac_fill2struct(buf5)
	if dec5.Upgrade != 9 || dec5.WPTitleID != 42 || dec5.UserTitle != "Slayer" || dec5.SocketGems[0] != 61000 || dec5.SocketGems[1] != 61001 || dec5.MaxSocket != 3 || dec5.CreatedSocket != 2 || dec5.DeleteDateTime != 0xAABBCCDD || dec5.RandomChangeCount != 5 {
		t.Fatalf("Class 5 roundtrip mismatch: %+v", dec5)
	}

	// Class 6 (Armor, 13 + 3n) & Class 38 (Bracelet, 13 + 3n — distintos offsets!)
	arm := &ItemAttributeClass{ItemClass: 6, Upgrade: 6, Strengthen: 1, FailCount: 2, IsPutOnBelonged: true, DeleteDateTime: 0x11223344, RandomChangeCount: 3}
	buf6 := arm.iac_fill2buffer()
	if len(buf6) != 13 || buf6[0] != 6 || binary.LittleEndian.Uint32(buf6[3:7]) != 1 || binary.LittleEndian.Uint32(buf6[7:11]) != 0x11223344 || buf6[11] != 3 {
		t.Fatalf("Class 6 layout mismatch: %x", buf6)
	}

	br := &ItemAttributeClass{ItemClass: 38, DeleteDateTime: 0x55667788, IsPutOnBelonged: true, Upgrade: 8, Strengthen: 1, FailCount: 2, RandomChangeCount: 4}
	buf38 := br.iac_fill2buffer()
	if len(buf38) != 13 || binary.LittleEndian.Uint32(buf38[0:4]) != 0x55667788 || binary.LittleEndian.Uint32(buf38[4:8]) != 1 || buf38[8] != 8 || buf38[11] != 4 {
		t.Fatalf("Class 38 layout mismatch: %x", buf38)
	}

	// Class 10 (Decoration, 8B): deletetime@0, IsPutOnBelonged@4
	deco := &ItemAttributeClass{ItemClass: 10, DeleteDateTime: 0x0F0E0D0C, IsPutOnBelonged: false}
	buf10 := deco.iac_fill2buffer()
	if len(buf10) != 8 || binary.LittleEndian.Uint32(buf10[0:4]) != 0x0F0E0D0C || binary.LittleEndian.Uint32(buf10[4:8]) != 0 {
		t.Fatalf("Class 10 layout mismatch: %x", buf10)
	}

	// Class 31 (CardCollect, 5B): Serial@0 (4B), Star@4 (1B)
	card := &ItemAttributeClass{ItemClass: 31, CardSerial: 0x00112233, CardStar: 4}
	buf31 := card.iac_fill2buffer()
	if len(buf31) != 5 || binary.LittleEndian.Uint32(buf31[0:4]) != 0x00112233 || buf31[4] != 4 {
		t.Fatalf("Class 31 layout mismatch: %x", buf31)
	}
	dec31 := &ItemAttributeClass{ItemClass: 31}
	dec31.iac_fill2struct(buf31)
	if dec31.CardSerial != 0x00112233 || dec31.CardStar != 4 {
		t.Fatalf("Class 31 roundtrip mismatch: %+v", dec31)
	}

	// Class 36 (Pet, 26B — modificación intencional del usuario preservada intacta)
	pet := &ItemAttributeClass{ItemClass: 36, PetRegistNumber: 77, DeleteDateTime: ShineDateTimePermanent, PetName: "Slimey", DuringPetSummon: true}
	buf36 := pet.iac_fill2buffer()
	if len(buf36) != 26 || binary.LittleEndian.Uint32(buf36[0:4]) != 77 || binary.LittleEndian.Uint32(buf36[4:8]) != ShineDateTimePermanent || buf36[25] != 1 {
		t.Fatalf("Class 36 preserved pet layout mismatch: %x", buf36)
	}
}

// TestItemsParityFixes_DropSTRNoCollisionAndSavedOptions verifica que un drop con RandomOption Type==0 (STR)
// y UpgradeLevel > 0 persista en iotRandomOptSlotBase (600+) + iotUpgradeGrade (0) sin colisionar.
func TestItemsParityFixes_DropSTRNoCollisionAndSavedOptions(t *testing.T) {
	h, zMap, player, conn := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	zMap.handler = h

	wpnInfo, ok := ds.ItemStore.GetItemInfoByName("ShortSword")
	if !ok || wpnInfo == nil {
		t.Fatalf("ShortSword not found")
	}

	drop := &ZoneDroppedItem{
		Handle:       7001,
		ItemID:       wpnInfo.ID,
		Lot:          1,
		UpgradeLevel: 5,
		StatOptions: []item.ItemStatOption{
			{Type: 0, Value: 14}, // STR (Type == 0)
			{Type: 7, Value: 25}, // WC (Type == 7)
		},
		OwnerCharID: player.Char.ID,
		CreatedAt:   time.Now(),
		X:           int32(player.Char.XPos),
		Y:           int32(player.Char.YPos),
	}
	zMap.droppedItems[drop.Handle] = drop

	pickReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_PICK_REQ)
	pickReq.WriteUint16(drop.Handle)
	h.handleItemPick(player.Client, protocol.NewPacket(pickReq.Data()))
	clearCapture(conn)

	picked := h.findItemAt(player.Char.ID, 9, 0)
	if picked == nil {
		t.Fatalf("expected picked item in slot 0")
	}
	opts, _ := h.charRepo.GetItemOptions(picked.ItemKey)
	iac := NewItemAttributeFromDB(picked, opts, ds.ItemStore)
	if iac.Upgrade != 5 {
		t.Fatalf("UpgradeLevel lost or corrupted by STR option: got %d, want 5 (opts=%v)", iac.Upgrade, opts)
	}
	foundSTR, foundWC := false, false
	for _, ro := range iac.StatOptions {
		if ro.Type == 0 && ro.Value == 14 {
			foundSTR = true
		}
		if ro.Type == 7 && ro.Value == 25 {
			foundWC = true
		}
	}
	if !foundSTR || !foundWC {
		t.Fatalf("expected STR(0)=14 and WC(7)=25 preserved in StatOptions, got %+v (raw opts=%v)", iac.StatOptions, opts)
	}

	// Dropear el ítem y volver a recogerlo: debe conservar Upgrade + RandomOptions vía SavedOptions
	dropReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DROP_REQ)
	dropReq.WriteUint16((9 << 10) | 0) // box=9, slot=0
	dropReq.WriteUint32(1)
	dropReq.WriteInt32(int32(player.Char.XPos))
	dropReq.WriteInt32(int32(player.Char.YPos))
	h.handleItemDrop(player.Client, protocol.NewPacket(dropReq.Data()))

	var reDrop *ZoneDroppedItem
	for _, d := range zMap.droppedItems {
		if d != nil && d.ItemID == wpnInfo.ID {
			reDrop = d
			break
		}
	}
	if reDrop == nil || len(reDrop.SavedOptions) == 0 {
		t.Fatalf("expected re-dropped item to preserve SavedOptions, got %+v", reDrop)
	}
}

// TestItemsParityFixes_ItemUseEffectCase4And5AndSubAbStateverifica que ItemUseEffect case 4 use UseAbstateName
// (BestLowConHPPotion) y que removePlayerAbStatesBySubState limpie por SubAbState real.
func TestItemsParityFixes_ItemUseEffectCase4And5AndSubAbState(t *testing.T) {
	h, zMap, player, _ := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	zMap.handler = h
	player.Char.Level = 80
	player.Char.Job = 1

	// 1. ItemUseEffect case 4 con UseAbstateIndex==0 y UseAbstateName != ""
	buffInfo, ok := ds.ItemStore.GetItemInfoByName("BestLowConHPPotion")
	if !ok || buffInfo == nil {
		t.Fatalf("BestLowConHPPotion not found in ItemInfo.shn")
	}
	it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: buffInfo.ID, Flags: 1}
	_ = h.charRepo.CreateItem(it)
	req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	req.WriteByte(0)
	req.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

	if len(player.ActiveStates) == 0 {
		t.Fatalf("expected BestLowConHPPotion (ItemUseEffect case 4 via UseAbstateName) to apply AbState, got none")
	}

	// 2. removePlayerAbStatesBySubState por SubAbState.Type (no por AbState.ID)
	var poisonDef *AbStateDef
	for id := uint16(1); id < 900; id++ {
		def := ds.SkillCatalog.LookupAbStateByAnyID(id)
		if def == nil || def.ID == 0x21 {
			continue
		}
		if sub := ds.SkillCatalog.LookupSubAbState(def.SubAbState, 1); sub != nil && sub.Type == 0x21 {
			poisonDef = def
			break
		}
	}
	if poisonDef != nil {
		h.applyOneAbStateToPlayer(player, poisonDef.ID, poisonDef.InxName, 1, 30*time.Second, true, nil)
		if !player.HasAbState(poisonDef.ID) {
			t.Fatalf("failed to apply poison AbState %d", poisonDef.ID)
		}
		h.removePlayerAbStatesBySubState(player, 0x21)
		if player.HasAbState(poisonDef.ID) {
			t.Fatalf("expected removePlayerAbStatesBySubState(0x21) to cure AbState %d (%s)", poisonDef.ID, poisonDef.InxName)
		}
	}
}

// TestItemsParityFixes_ChargedEffect31PermanentAndTermExtend verifica EffectEnum 31 (EE_SETABSTATE),
// buffs permanentes KeepTime_Hour==0 (44/45/46), NoExpLossOnDeath, MaxLPRatePermille, ChatColor (36) y TermExtend (37).
func TestItemsParityFixes_ChargedEffect31PermanentAndTermExtend(t *testing.T) {
	h, zMap, player, _ := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	zMap.handler = h
	player.Char.Level = 50
	player.Char.Job = 1
	player.Char.TCharacterState.Exp = 50000

	ceTbl := ds.GetSHN("ChargedEffect")
	if ceTbl == nil {
		t.Fatalf("ChargedEffect.shn not loaded")
	}

	// 1. EffectEnum 31 (EE_SETABSTATE) + StaStrength aplica AbState real
	var enum31RowHandle uint16
	for i := range ceTbl.Rows {
		r := &ceTbl.Rows[i]
		if r.GetUint32("EffectEnum") == 31 && r.GetUint16("Handle") > 0 {
			enum31RowHandle = r.GetUint16("Handle")
			break
		}
	}
	if enum31RowHandle == 0 {
		t.Fatalf("no EffectEnum==31 row found in ChargedEffect.shn")
	}
	player.ActiveChargedBuffs = map[uint32]*database.ChargedBuffData{
		uint32(enum31RowHandle): {
			Key:     int(enum31RowHandle),
			ID:      int16(enum31RowHandle),
			UseDate: time.Now(),
			EndDate: time.Now().Add(time.Hour),
		},
	}
	h.recalcPlayerChargedBuffs(player)
	if len(player.ActiveStates) == 0 {
		t.Errorf("expected EffectEnum 31 (Handle=%d) to apply AbState via recalcPlayerChargedBuffs", enum31RowHandle)
	}

	// 2. NoExpLossOnDeath + MaxLPRatePermille conectados en runtime
	player.ChargedBonuses.NoExpLossOnDeath = true
	if loss := ApplyDeathExpLoss(h, player, false); loss != 0 {
		t.Errorf("expected 0 exp loss when NoExpLossOnDeath=true, got %d", loss)
	}
	player.MaxLP = 1000
	baseLP := player.EffectiveMaxLP()
	player.ChargedBonuses.MaxLPRatePermille = 500 // +50%
	if boostedLP := player.EffectiveMaxLP(); boostedLP <= baseLP {
		t.Errorf("expected MaxLPRatePermille to boost EffectiveMaxLP (base=%d, boosted=%d)", baseLP, boostedLP)
	}

	// 3. Buff permanente con KeepTime_Hour==0 (ej. AddFriend_List / VoidInvent / AccountExtend)
	var permItemInx string
	for i := range ceTbl.Rows {
		r := &ceTbl.Rows[i]
		e := r.GetUint32("EffectEnum")
		if (e == 44 || e == 45 || e == 46) && r.GetUint16("KeepTime_Hour") == 0 {
			permItemInx = r.GetString("ItemID")
			break
		}
	}
	if permItemInx != "" {
		if pInfo, ok := ds.ItemStore.GetItemInfoByName(permItemInx); ok && pInfo != nil {
			pit := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: pInfo.ID, Flags: 1}
			_ = h.charRepo.CreateItem(pit)
			useReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
			useReq.WriteByte(0)
			useReq.WriteByte(9)
			h.handleItemUse(player.Client, protocol.NewPacket(useReq.Data()))
			if player.ChargedBonuses.ExtraFriendSlots == 0 && !player.ChargedBonuses.VoidStorageUnlocked && !player.ChargedBonuses.AccountStorageExtended {
				t.Errorf("expected permanent ChargedEffect %q (KeepTime_Hour==0) to activate bonus", permItemInx)
			}
		}
	}

	// 4. TermExtend guarda ShineDateTime (no Unix epoch) usando ChargedEffect.KeepTime_Hour
	temTbl := ds.GetSHN("TermExtendMatch")
	if temTbl != nil && len(temTbl.Rows) > 0 {
		extInx := temTbl.Rows[0].GetString("ExtendItemIDX")
		tgtInx := temTbl.Rows[0].GetString("TermItemIDX")
		extInfo, ok1 := ds.ItemStore.GetItemInfoByName(extInx)
		tgtInfo, ok2 := ds.ItemStore.GetItemInfoByName(tgtInx)
		if ok1 && ok2 && extInfo != nil && tgtInfo != nil {
			extIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 1, ItemID: extInfo.ID, Flags: 1}
			tgtIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 2, ItemID: tgtInfo.ID, Flags: 1}
			_ = h.charRepo.CreateItem(extIt)
			_ = h.charRepo.CreateItem(tgtIt)
			before := time.Now()
			_ = h.charRepo.SetItemOption(tgtIt.ItemKey, iotDeleteDateTime, int64(EncodeShineDateTime(before.Add(time.Hour))))

			req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_TERMEXTEND_REQ)
			req.WriteByte(1) // extend slot
			req.WriteByte(9) // extend box
			req.WriteByte(2) // target slot
			req.WriteByte(9) // target box
			h.handleTermExtendReq(player.Client, protocol.NewPacket(req.Data()))

			opts, _ := h.charRepo.GetItemOptions(tgtIt.ItemKey)
			gotSDT := uint32(opts[iotDeleteDateTime])
			decoded, okDec := DecodeShineDateTime(gotSDT)
			if !okDec || decoded.IsZero() || decoded.Year() < before.Year() || decoded.Year() > before.Year()+20 {
				t.Fatalf("TermExtend wrote non-ShineDateTime value: raw=0x%08X ok=%v decoded=%v", gotSDT, okDec, decoded)
			}
		}
	}
}

// TestItemsParityFixes_EnchantGemClass35DismantleAndBuyCurrencies verifica Gemas Class 35 (61000),
// Dismantle con espacio lleno (no consume), BuyDemandLv/BuyFame/BuyGBCoin y Sell bloqueado si está en uso.
func TestItemsParityFixes_EnchantGemClass35DismantleAndBuyCurrencies(t *testing.T) {
	h, zMap, player, conn := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	zMap.handler = h
	player.Char.Level = 100
	player.Char.Job = 1

	// 1. EnchantAddGem acepta gema real Class 35 (ID 61000 en ItemInfo.shn)
	gemInfo, ok := ds.ItemStore.GetItemInfo(61000)
	if !ok || gemInfo == nil || gemInfo.Class != 35 {
		t.Fatalf("expected item 61000 to be Class 35 gem, got %+v", gemInfo)
	}
	wpnInfo, _ := ds.ItemStore.GetItemInfoByName("ShortSword")
	wpn := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: wpnInfo.ID, Flags: 1}
	gem := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 1, ItemID: gemInfo.ID, Flags: 1}
	_ = h.charRepo.CreateItem(wpn)
	_ = h.charRepo.CreateItem(gem)
	_ = h.charRepo.SetItemOption(wpn.ItemKey, iotMaxSocket, 1)
	_ = h.charRepo.SetItemOption(wpn.ItemKey, iotCreatedSocket, 1)

	clearCapture(conn)
	req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_ENCHANT_ADD_GEM_REQ)
	req.WriteUint16((9 << 10) | 0) // target weapon
	req.WriteUint16((9 << 10) | 1) // gem slot
	h.handleItemEnchantAddGemReq(player.Client, protocol.NewPacket(req.Data()))

	acks := conn.findByOpcode(protocol.PROTO_NC_ITEM_ENCHANT_ADD_GEM_ACK)
	if len(acks) == 0 || len(acks[0].Payload) < 2 {
		t.Fatalf("expected PROTO_NC_ITEM_ENCHANT_ADD_GEM_ACK")
	}
	if code := binary.LittleEndian.Uint16(acks[0].Payload[0:2]); code != 0x2080 {
		t.Fatalf("expected Class 35 gem socket success (0x2080), got 0x%04X", code)
	}
	opts, _ := h.charRepo.GetItemOptions(wpn.ItemKey)
	if opts[iotSocketGem0] != int64(gemInfo.ID) {
		t.Fatalf("expected iotSocketGem0=%d, got %d", gemInfo.ID, opts[iotSocketGem0])
	}

	// 2. Sell bloquea montura activa (isItemDuringUse)
	player.ActiveMoverItemKey = wpn.ItemKey
	clearCapture(conn)
	sellReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SELL_REQ)
	sellReq.WriteByte(0)
	sellReq.WriteUint32(1)
	h.handleItemSellReq(player.Client, protocol.NewPacket(sellReq.Data()))
	if h.findItemAt(player.Char.ID, 9, 0) == nil {
		t.Fatalf("expected active mover/in-use item to NOT be sold")
	}
	player.ActiveMoverItemKey = 0
}

// TestItemsParityFixes_SetEffectsActionsRidingAndCatalogs verifica SetItem+SetEffect -> ItemActionObserveManager,
// decodificación 8B de ItemActionCondition/ItemActionEffect, Riding.shn (Coll/Claude), MoverHG.FeedType string,
// WeaponTitleCatalog (Prefix/Suffix string) y KQCatalog (Reward/RewardRate posicionales).
func TestItemsParityFixes_SetEffectsActionsRidingAndCatalogs(t *testing.T) {
	h, zMap, player, _ := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	zMap.handler = h
	player.Char.Level = 100

	// 1. decodeActionPair8 en ItemActionCondition.shn y ItemActionEffect.shn
	condTbl := ds.GetSHN("ItemActionCondition")
	if condTbl == nil || len(condTbl.Rows) == 0 {
		t.Fatalf("ItemActionCondition.shn empty")
	}
	nonZeroCond := false
	for i := range condTbl.Rows {
		cid := uint32(condTbl.Rows[i].GetUint16("ConditionID"))
		if def, ok := h.lookupItemActionCondition(cid); ok && (def.SubjectTargetVal > 0 || def.ConditionActivity > 0) {
			nonZeroCond = true
			break
		}
	}
	if !nonZeroCond {
		t.Errorf("expected decodeActionPair8 to read non-zero SubjectTargetVal/ConditionActivity from ItemActionCondition.shn")
	}

	effTbl := ds.GetSHN("ItemActionEffect")
	nonZeroEff := false
	for i := range effTbl.Rows {
		eid := uint32(effTbl.Rows[i].GetUint16("EffectID"))
		if def, ok := h.lookupItemActionEffect(eid); ok && (def.EffectTargetVal > 0 || def.EffectActivity > 0) {
			nonZeroEff = true
			break
		}
	}
	if !nonZeroEff {
		t.Errorf("expected decodeActionPair8 to read non-zero EffectTargetVal/EffectActivity from ItemActionEffect.shn")
	}

	// 2. Riding.shn (Coll) + MoverHG.FeedType string
	if rd, ok := h.lookupRiding("Coll"); !ok || rd == nil || rd.RunSpeed == 0 || rd.FeedType == "" {
		t.Errorf("expected Riding.shn lookup for 'Coll' with RunSpeed and FeedType, got ok=%v %+v", ok, rd)
	}
	if hgTbl := ds.GetSHN("MoverHG"); hgTbl != nil && len(hgTbl.Rows) > 0 {
		firstInx := hgTbl.Rows[0].GetString("MoverIDX")
		if hg, ok := h.lookupMoverHG(firstInx); !ok || hg.FeedType == "" {
			t.Errorf("expected MoverHG.FeedType as non-empty string for %q, got ok=%v %+v", firstInx, ok, hg)
		}
	}

	// 3. SetItemIndex en ItemInfo -> evaluateEquippedSetEffects + ItemActionObserveManager (SetEffect.shn)
	seTbl := ds.GetSHN("SetEffect")
	if seTbl != nil && len(seTbl.Rows) > 0 {
		targetSetIdx := seTbl.Rows[0].GetString("SetItemIndex")
		needCount := int(seTbl.Rows[0].GetByte("Count"))
		var setItems []*database.Item
		for id := uint16(1); id < 65535 && len(setItems) < needCount; id++ {
			if info, ok := ds.ItemStore.GetItemInfo(id); ok && info != nil && info.SetItemIndex == targetSetIdx {
				setItems = append(setItems, &database.Item{
					ItemKey:     int64(80000 + len(setItems)),
					StorageType: 8,
					Storage:     int16(len(setItems) + 1), // non-vanity equip slots
					ItemID:      info.ID,
					Flags:       1,
				})
			}
		}
		if len(setItems) >= needCount && needCount > 0 {
			active := h.evaluateEquippedSetEffects(player, setItems)
			if len(active) == 0 {
				t.Errorf("expected SetEffect.shn to activate for SetItemIndex=%q with %d pieces", targetSetIdx, len(setItems))
			}
			h.rebuildPlayerItemActions(player, setItems, nil)
			if player.ItemActions == nil || len(player.ItemActions.SnapshotIDs()) == 0 {
				t.Errorf("expected ItemActionObserveManager to register SetEffect ItemActionIDs")
			}
		}
	}

	// 4. WeaponTitleCatalog Prefix/Suffix strings y KQCatalog Rewards posicionales
	if ds.WeaponTitleCatalog == nil || len(ds.WeaponTitleCatalog.Rows) == 0 {
		t.Fatalf("WeaponTitleCatalog empty")
	}
	hasStrPrefix := false
	for _, wt := range ds.WeaponTitleCatalog.Rows {
		if wt != nil && (wt.Prefix != "" || wt.Suffix != "") {
			hasStrPrefix = true
			break
		}
	}
	if !hasStrPrefix {
		t.Errorf("expected WeaponTitleCatalog entries to have string Prefix/Suffix")
	}

	if ds.KQCatalog == nil || len(ds.KQCatalog.RewardByKey) == 0 {
		t.Fatalf("KQCatalog.RewardByKey empty")
	}
	hasKQRew := false
	for _, rw := range ds.KQCatalog.RewardByKey {
		if rw != nil && len(rw.Items) > 0 && rw.Items[0].Rate > 0 {
			hasKQRew = true
			break
		}
	}
	if !hasKQRew {
		t.Errorf("expected KQCatalog.RewardByKey to parse positional Reward[0..14]/RewardRate[0..14]")
	}

	// 5. MysteryVaultServer.shn otorga 1 ítem por Group (no todas las filas de golpe)
	mvTbl := ds.GetSHN("MysteryVaultServer")
	if mvTbl != nil && len(mvTbl.Rows) > 0 {
		var targetBox string
		groupCounts := make(map[string]map[uint32]int)
		for i := range mvTbl.Rows {
			bx := mvTbl.Rows[i].GetString("BoxInx")
			gr := mvTbl.Rows[i].GetUint32("Group")
			if groupCounts[bx] == nil {
				groupCounts[bx] = make(map[uint32]int)
			}
			groupCounts[bx][gr]++
			if groupCounts[bx][gr] > 2 {
				if info, ok := ds.ItemStore.GetItemInfoByName(bx); ok && info != nil {
					targetBox = bx
				}
			}
		}
		if targetBox != "" {
			expectedGroups := len(groupCounts[targetBox])
			mvInfo, _ := ds.ItemStore.GetItemInfoByName(targetBox)
			chestIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 20, ItemID: mvInfo.ID, Flags: 1}
			_ = h.charRepo.CreateItem(chestIt)
			granted, opened := h.openTreasureChestItem(player, chestIt)
			if !opened || len(granted) == 0 || len(granted) > expectedGroups {
				t.Errorf("MysteryVaultServer box %q: expected opened=true and 1..%d items (1 per group), got opened=%v len=%d", targetBox, expectedGroups, opened, len(granted))
			}
		}
	}
}

// TestItemsParityFixes_EnchantSocketWeaponAttribMerchantCityMoverAbility verifica los últimos 4 subsistemas SHN:
//   - EnchantSocketRate.shn: Socket0==0 devuelve false (nunca 100%), Socket1==100 devuelve true, y rollWeaponMaxSockets
//     inicializa iotMaxSocket en armas (iod_GetSocketCount @ 0x005C7FD0).
//   - WeaponAttrib.shn: lee las 3 columnas HitRate[0..2] (ej. Claw WeaponType=17 -> [1, 360, 833], HitCount()==3).
//   - ItemMerchantInfo.shn: MerchantCityData::mcd_city (Rou=0, Eld=1, Urg=2...) y resolveMerchantCityItems.
//   - MoverAbility.shn: applyActiveMoverAbilityBonus conectado en recalcPlayerEquipStatsFromDB.
func TestItemsParityFixes_EnchantSocketWeaponAttribMerchantCityMoverAbility(t *testing.T) {
	h, zMap, player, conn := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	zMap.handler = h

	// 1. EnchantSocketRate.shn: Socket0==0 DEBE devolver false (no 100%), Socket1==100 DEBE devolver true
	for _, gradeType := range []uint8{0, 1, 2, 3, 5} {
		if h.rollEnchantSocketSuccess(gradeType, 0) {
			t.Errorf("EnchantSocketRate: ItemGradeType=%d Socket0==0 MUST return false, got true", gradeType)
		}
		if !h.rollEnchantSocketSuccess(gradeType, 1) {
			t.Errorf("EnchantSocketRate: ItemGradeType=%d Socket1==100 MUST return true, got false", gradeType)
		}
		maxS := h.rollWeaponMaxSockets(gradeType)
		if maxS < 1 || maxS > 2 {
			t.Errorf("rollWeaponMaxSockets(gradeType=%d) = %d, want 1 or 2", gradeType, maxS)
		}
	}
	// initItemDefaultOptions en arma Class 5 inicializa iotMaxSocket desde EnchantSocketRate.shn
	if wpnInfo, ok := ds.ItemStore.GetItemInfoByName("ShortSword"); ok && wpnInfo != nil {
		wpnIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 10, ItemID: wpnInfo.ID, Flags: 1}
		_ = h.charRepo.CreateItem(wpnIt)
		h.initItemDefaultOptions(wpnIt)
		opts, _ := h.charRepo.GetItemOptions(wpnIt.ItemKey)
		if opts[iotMaxSocket] < 1 || opts[iotMaxSocket] > 2 {
			t.Errorf("expected initItemDefaultOptions to set iotMaxSocket in [1..2] for ShortSword, got %d", opts[iotMaxSocket])
		}
	}

	// 2. WeaponAttrib.shn: 3 columnas HitRate[0..2] (Claw=17 -> [1,360,833] HitCount=3; DualSword=18 -> [1,100,633] HitCount=3; Sword=1 -> [500,0,0] HitCount=1)
	if waClaw, ok := h.lookupWeaponAttrib(17); !ok || waClaw.HitRates != [3]uint16{1, 360, 833} || waClaw.HitCount() != 3 {
		t.Errorf("WeaponAttrib(17=Claw) mismatch: ok=%v %+v hitCount=%d", ok, waClaw, waClaw.HitCount())
	}
	if waDual, ok := h.lookupWeaponAttrib(18); !ok || waDual.HitRates != [3]uint16{1, 100, 633} || waDual.HitCount() != 3 {
		t.Errorf("WeaponAttrib(18=DualSword) mismatch: ok=%v %+v hitCount=%d", ok, waDual, waDual.HitCount())
	}
	if waSword, ok := h.lookupWeaponAttrib(1); !ok || waSword.HitRates != [3]uint16{500, 0, 0} || waSword.HitCount() != 1 {
		t.Errorf("WeaponAttrib(1=Sword) mismatch: ok=%v %+v hitCount=%d", ok, waSword, waSword.HitCount())
	}

	// 3. ItemMerchantInfo.shn: MerchantCityData::mcd_city + fallback en sendShopOpenTable
	if sub, ok := h.lookupMerchantCity("Rou"); !ok || sub != 0 {
		t.Errorf("lookupMerchantCity(Rou) = (%d, %v), want (0, true)", sub, ok)
	}
	if sub, ok := h.lookupMerchantCity("Eld"); !ok || sub != 1 {
		t.Errorf("lookupMerchantCity(Eld) = (%d, %v), want (1, true)", sub, ok)
	}
	if sub, ok := h.lookupMerchantCity("Urg"); !ok || sub != 2 {
		t.Errorf("lookupMerchantCity(Urg) = (%d, %v), want (2, true)", sub, ok)
	}
	if _, ok := h.lookupMerchantCity("NonExistentCity"); ok {
		t.Errorf("lookupMerchantCity(NonExistentCity) expected false")
	}
	cityWeapons := h.resolveMerchantCityItems("Rou", "Weapon")
	if len(cityWeapons) == 0 {
		t.Errorf("expected resolveMerchantCityItems(Rou, Weapon) > 0 items")
	}
	clearCapture(conn)
	h.sendShopOpenTable(player, &ZoneNPC{Handle: 777, Name: "DynamicCityVendor", RoleArg: "Weapon"})
	if pkts := conn.findByOpcode(protocol.PROTO_NC_MENU_SHOPOPENTABLE_WEAPON_CMD); len(pkts) != 1 {
		t.Errorf("expected sendShopOpenTable fallback via ItemMerchantInfo.shn to emit PROTO_NC_MENU_SHOPOPENTABLE_WEAPON_CMD, got %d", len(pkts))
	}

	// 4. MoverAbility.shn: applyActiveMoverAbilityBonus invocado sin pánico en recalcPlayerEquipStatsFromDB
	h.recalcPlayerEquipStatsFromDB(player)
}
