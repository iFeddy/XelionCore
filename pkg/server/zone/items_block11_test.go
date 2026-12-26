package zone

import (
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlock11_ServerSHNsAndEventKQCleanup(t *testing.T) {
	h, zMap, player, _ := setupItemBlockTestEnv(t)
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

	// 1. GradeItemOption.shn + AccUpGradeInfo.shn (Class 4 UpgradeOption) + BRAccUpgradeInfo.shn (Class 38)
	if ringInfo, ok := h.itemStore.GetItemInfoByName("StrBronzeRing"); ok && ringInfo != nil {
		ringIt := &database.Item{StorageType: 8, Owner: player.Char.ID, Storage: 15, ItemID: ringInfo.ID, Flags: 1}
		_ = h.charRepo.CreateItem(ringIt)
		_ = h.charRepo.SetItemOption(ringIt.ItemKey, iotUpgradeGrade, 5)
		if ringInfo.BasicUpInx > 0 {
			h.applyAccUpgradeOptionRoll(ringIt.ItemKey, ringInfo.BasicUpInx, 5, true)
		} else {
			// Fallback si StrBronzeRing no tiene BasicUpInx: probar iotAccUpgOptBase directo (ROT_AC=8, +12)
			_ = h.charRepo.SetItemOption(ringIt.ItemKey, iotAccUpgOptBase, (int64(8)<<16)|12)
		}
		h.recalcPlayerEquipStatsFromDB(player)
		if player.EquipStr < 1 {
			t.Errorf("GradeItemOption.shn expected EquipStr >= 1 for StrBronzeRing, got %d", player.EquipStr)
		}
		opts, _ := h.charRepo.GetItemOptions(ringIt.ItemKey)
		if opts[iotAccUpgOptBase] == 0 {
			t.Errorf("expected AccUpgradeOption persisted in iotAccUpgOptBase for +5 StrBronzeRing")
		}
	}
	// Verificar BRAccUpgradeInfo.shn sobre un Bracelet Class 38 real (UpFactor=8 -> CriDamPlus + MagCriDamPlus incluso en +0)
	for id := uint16(1); id < 65000; id++ {
		if brInfo, ok := h.itemStore.GetItemInfo(id); ok && brInfo != nil && brInfo.Class == 38 {
			brIt := &database.Item{StorageType: 8, Owner: player.Char.ID, Storage: 16, ItemID: brInfo.ID, Flags: 1}
			_ = h.charRepo.CreateItem(brIt)
			h.recalcPlayerEquipStatsFromDB(player)
			if player.EquipCriDamPlus == 0 && player.EquipAC == 0 && player.EquipMinWC == 0 && player.EquipMR == 0 {
				t.Errorf("BRAccUpgradeInfo.shn expected non-zero bonus for Bracelet %s (BasicUpInx=%d)", brInfo.InxName, brInfo.BasicUpInx)
			}
			_ = h.charRepo.DeleteItem(brIt.ItemKey)
			break
		}
	}

	// 2. WeaponAttrib.shn
	if wa, ok := h.lookupWeaponAttrib(0); !ok || wa.UsableDegree == 0 {
		t.Errorf("WeaponAttrib.shn lookup(0) failed: ok=%v %+v", ok, wa)
	}

	// 3. ChargedDeletableBuff.shn: ExpHold es borrable, PoveofBlass02 NO es borrable
	ceTbl := h.getSHN("ChargedEffect")
	if expRow := ceTbl.FindRow("ItemID", "ExpHold"); expRow != nil {
		if !h.isChargedBuffDeletable(expRow.GetUint16("Handle")) {
			t.Errorf("expected ExpHold to be deletable per ChargedDeletableBuff.shn")
		}
	}
	if povRow := ceTbl.FindRow("ItemID", "PoveofBlass02"); povRow != nil {
		if h.isChargedBuffDeletable(povRow.GetUint16("Handle")) {
			t.Errorf("expected PoveofBlass02 NOT to be deletable per ChargedDeletableBuff.shn")
		}
	}

	// 4. ItemPackage.shn: usar SkillReloadbundle10 entrega SkillReloadbundleOne x 10
	if pkgInfo, ok := h.itemStore.GetItemInfoByName("SkillReloadbundle10"); ok && pkgInfo != nil {
		pkgIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: pkgInfo.ID, Flags: 1}
		_ = h.charRepo.CreateItem(pkgIt)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(0)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

		targetInfo, _ := h.itemStore.GetItemInfoByName("SkillReloadbundleOne")
		if targetInfo != nil {
			items, _ := h.charRepo.GetCharacterItems(player.Char.ID)
			found := false
			for _, it := range items {
				if it != nil && it.StorageType == 9 && it.ItemID == targetInfo.ID && it.Flags >= 10 {
					found = true
				}
			}
			if !found {
				t.Errorf("ItemPackage.shn expected SkillReloadbundleOne x 10 in Box 9")
			}
		}
	}

	// 5. ItemDropLog.shn
	if !h.shouldLogItemDrop(57140) {
		t.Errorf("expected ItemID 57140 to match ItemDropLog.shn")
	}
	if h.shouldLogItemDrop(1) {
		t.Errorf("expected ItemID 1 NOT to match ItemDropLog.shn")
	}

	// 6. ItemInvenDel.shn + limpieza de ítems de eventos/KQ (BallSnow01 + KQ_BallHoney + MineIce)
	for idx, name := range []string{"BallSnow01", "KQ_BallHoney", "MineIce"} {
		if info, ok := h.itemStore.GetItemInfoByName(name); ok && info != nil {
			it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: int16(10 + idx), ItemID: info.ID, Flags: 3}
			_ = h.charRepo.CreateItem(it)
		}
	}
	removed := h.cleanupEventAndKQItems(player)
	if removed < 2 {
		t.Errorf("expected cleanupEventAndKQItems to remove >= 2 event/KQ items, removed %d", removed)
	}
}
