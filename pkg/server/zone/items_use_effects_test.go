package zone

import (
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestUseEffect_StatClearSkillEraseAmountHPStateItemChargedBuffRecall(t *testing.T) {
	h, _, player, conn := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	h.fieldStore = ds.FieldStore
	player.Char.Level = 50
	player.Char.Job = 1
	player.MaxHP = 1000
	player.MaxSP = 500

	// 1. StatClearStat (FreeStatusReloadAll)
	if info, ok := h.itemStore.GetItemInfoByName("FreeStatusReloadAll"); ok && info != nil {
		player.Char.TCharacter.Strength = 10
		player.Char.TCharacter.Constitute = 0
		player.Char.TCharacter.Dexterity = 5
		player.Char.TCharacter.Intelligence = 0
		player.Char.TCharacter.MentalPower = 0
		player.Char.TCharacter.RedistributePoint = 2
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(0)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))
		if player.Char.TCharacter.Strength != 0 || player.Char.TCharacter.Dexterity != 0 || player.Char.TCharacter.RedistributePoint != 17 {
			t.Fatalf("StatClearStat failed: str=%d dex=%d free=%d", player.Char.TCharacter.Strength, player.Char.TCharacter.Dexterity, player.Char.TCharacter.RedistributePoint)
		}
		clearCapture(conn)
	}

	// 2. StatClearEmpow (SkillReloadbundleAll)
	if info, ok := h.itemStore.GetItemInfoByName("SkillReloadbundleAll"); ok && info != nil {
		_ = h.charRepo.SaveCharacterSkill(player.Char.ID, &database.CharacterSkill{
			CharNo:             player.Char.ID,
			SkillNo:            101,
			SkillLevel:         1,
			SkillPowerDemage:   3,
			SkillPowerCoolTime: 2,
		})
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 1, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(1)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))
		skills, _ := h.charRepo.GetCharacterSkills(player.Char.ID)
		if len(skills) == 0 || skills[0].SkillPowerDemage != 0 || skills[0].SkillPowerCoolTime != 0 {
			t.Fatalf("StatClearEmpow failed: %+v", skills)
		}
		clearCapture(conn)
	}

	// 3. AmountHP (HPMPotion1)
	if info, ok := h.itemStore.GetItemInfoByName("HPMPotion1"); ok && info != nil {
		player.Char.CurHP = 250
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 2, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(2)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))
		if player.Char.CurHP != player.MaxHP {
			t.Fatalf("AmountHP expected CurHP=%d, got %d", player.MaxHP, player.Char.CurHP)
		}
		clearCapture(conn)
	}

	// 4. UseItemRecallScroll (StageRouRecallScroll -> RecallCoord.json: Rou (7597, 4492), StageEldRecallScroll -> Eld)
	if info, ok := h.itemStore.GetItemInfoByName("StageRouRecallScroll"); ok && info != nil {
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 3, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(3)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))
		if player.CurrentMap == nil || player.CurrentMap.MapID != "Rou" || player.Char.XPos != 7597 || player.Char.YPos != 4492 {
			t.Fatalf("StageRouRecallScroll expected warp to Rou (7597, 4492), got map=%v pos=(%d,%d)", player.CurrentMap, player.Char.XPos, player.Char.YPos)
		}
		clearCapture(conn)
	}
	if info, ok := h.itemStore.GetItemInfoByName("StageEldRecallScroll"); ok && info != nil {
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 4, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(4)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))
		if player.CurrentMap == nil || player.CurrentMap.MapID != "Eld" {
			t.Fatalf("StageEldRecallScroll expected warp to Eld, got %v", player.CurrentMap)
		}
		clearCapture(conn)
	}
}
