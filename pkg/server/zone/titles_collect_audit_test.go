package zone

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestAudit09_WT_ItemInvenBitfield_3Slots_UserTitle_CombatBonus(t *testing.T) {
	ds, h, repo, _ := loadFase13TestEnv(t)
	zMap := h.mapManager.GetOrCreateMap("Rou")
	p, conn := newTestClientAndPlayer(t, repo, ds, zMap, h, 701, "Slayer", 30, 2000, 2000)

	// Buscar un arma Class 5 y una licencia Class 16 reales en ItemInfo.shn
	var wpnItemID, licItemID uint16
	for id := uint16(1); id < 65000; id++ {
		info, ok := ds.ItemStore.GetItemInfo(id)
		if !ok || info == nil {
			continue
		}
		if wpnItemID == 0 && info.Class == 5 {
			wpnItemID = id
		}
		if licItemID == 0 && info.Class == 16 {
			licItemID = id
		}
		if wpnItemID != 0 && licItemID != 0 {
			break
		}
	}
	if wpnItemID == 0 || licItemID == 0 {
		t.Fatalf("missing Class 5 weapon (%d) or Class 16 license (%d) in ItemInfo.shn", wpnItemID, licItemID)
	}

	// Usar MobID 2 de WeaponTitleData.shn (Level 0: KillCount=3, MinAdd=1300, MaxAdd=1300)
	wtDef0 := ds.WeaponTitleCatalog.ByKey[(uint32(2) << 8)]
	if wtDef0 == nil {
		t.Fatalf("expected WeaponTitleData row for MobID=2 Level=0")
	}

	wpn := &database.Item{StorageType: 8, Owner: p.Char.ID, Storage: int16(Slot_Weapon), ItemID: wpnItemID, Flags: 1}
	if err := repo.CreateItem(wpn); err != nil {
		t.Fatalf("CreateItem weapon: %v", err)
	}
	lic := &database.Item{StorageType: 9, Owner: p.Char.ID, Storage: 5, ItemID: licItemID, Flags: 2}
	if err := repo.CreateItem(lic); err != nil {
		t.Fatalf("CreateItem license: %v", err)
	}

	// 1. PROTO_NC_WT_LICENSE_REQ (0x5C01) con ITEM_INVEN oficial (storage<<10 | slot)
	licInv := uint16((9 << 10) | 5)
	wepInv := uint16((8 << 10) | uint16(Slot_Weapon))
	conn.clear()
	h.HandlePacket(p.Client, makeIncomingPacket(protocol.PROTO_NC_WT_LICENSE_REQ, func(pw *protocol.PacketWriter) {
		pw.WriteUint16(licInv)
		pw.WriteUint16(wepInv)
		pw.WriteUint16(2) // MobID 2
		pw.WriteByte(1)   // bSet = 1
	}))

	acks := conn.findByOpcode(protocol.PROTO_NC_WT_LICENSE_ACK)
	if len(acks) != 1 || len(acks[0].Payload) != 7 {
		t.Fatalf("expected 1x 7B PROTO_NC_WT_LICENSE_ACK, got count=%d", len(acks))
	}
	if errCode := binary.LittleEndian.Uint16(acks[0].Payload[5:7]); errCode != 0 {
		t.Fatalf("expected errCode=0, got 0x%04X", errCode)
	}
	if licAfter := h.findItemAt(p.Char.ID, 9, 5); licAfter == nil || licAfter.Flags != 1 {
		t.Fatalf("expected license Flags decremented to 1, got %+v", licAfter)
	}

	// 2. Verificar 3 slots mobkills[3] + UserTitle hidratado desde tItemTitle
	_ = repo.SetItemOption(wpn.ItemKey, iotWPLicenseMob1, 8)
	_ = repo.SetItemOption(wpn.ItemKey, iotWPKillCount1, 12)
	attr := h.buildItemAttrFromDB(wpn)
	if len(attr) < 64 {
		t.Fatalf("expected weapon attr >= 64B, got %dB", len(attr))
	}
	if gotMob0 := binary.LittleEndian.Uint16(attr[7:9]); gotMob0 != 2 {
		t.Fatalf("slot 0 mobID expected 2, got %d", gotMob0)
	}
	if gotMob1 := binary.LittleEndian.Uint16(attr[13:15]); gotMob1 != 8 {
		t.Fatalf("slot 1 mobID expected 8, got %d", gotMob1)
	}
	if gotKills1 := binary.LittleEndian.Uint32(attr[15:19]); gotKills1 != 12 {
		t.Fatalf("slot 1 kills expected 12, got %d", gotKills1)
	}
	if gotMob2 := binary.LittleEndian.Uint16(attr[19:21]); gotMob2 != 0xFFFF {
		t.Fatalf("slot 2 empty sentinel expected 0xFFFF, got 0x%04X", gotMob2)
	}
	if userTitle := string(attr[27:33]); userTitle != "Slayer" {
		t.Fatalf("expected hydrated UserTitle 'Slayer', got %q", userTitle)
	}

	// 3. Matar MobID 2 (KillCount + 1 veces) -> debe emitir PROTO_NC_WT_GRADE_CMD (0x5C03) SOLO 1 vez con ITEM_INVEN empaquetado
	conn.clear()
	for i := uint32(0); i <= wtDef0.MobKillCount; i++ {
		h.OnWeaponTitleMobKilled(p, 2)
	}
	gradeCmds := conn.findByOpcode(protocol.PROTO_NC_WT_GRADE_CMD)
	if len(gradeCmds) != 1 {
		t.Fatalf("expected exactly 1 PROTO_NC_WT_GRADE_CMD on grade-up, got %d", len(gradeCmds))
	}
	if len(gradeCmds[0].Payload) != 3 {
		t.Fatalf("expected 3B PROTO_NC_WT_GRADE_CMD, got %dB", len(gradeCmds[0].Payload))
	}
	if gotInven := binary.LittleEndian.Uint16(gradeCmds[0].Payload[0:2]); gotInven != wepInv {
		t.Fatalf("expected packed ITEM_INVEN 0x%04X in GRADE_CMD, got 0x%04X", wepInv, gotInven)
	}

	// 4. Verificar bonos cargados en ZonePlayer y aplicados en combate contra MobID 2
	if p.EquipWTMobID != 2 || p.EquipWTMinAdd != wtDef0.MinAdd || p.EquipWTMaxAdd != wtDef0.MaxAdd {
		t.Fatalf("expected WeaponTitle bonuses (mob=2, min=%d, max=%d), got mob=%d min=%d max=%d",
			wtDef0.MinAdd, wtDef0.MaxAdd, p.EquipWTMobID, p.EquipWTMinAdd, p.EquipWTMaxAdd)
	}
	expectedDmg := (100 * int(wtDef0.MinAdd)) / 1000
	if boosted := p.ApplyWeaponTitleDamageBonus(2, 100); boosted != expectedDmg {
		t.Fatalf("expected boosted dmg %d against MobID 2, got %d", expectedDmg, boosted)
	}
	if unboosted := p.ApplyWeaponTitleDamageBonus(99, 100); unboosted != 100 {
		t.Fatalf("expected unboosted dmg 100 against MobID 99, got %d", unboosted)
	}
}

func TestAudit09_CT_Persistence_AbState_Permit_KilledByMob(t *testing.T) {
	ds, h, repo, _ := loadFase13TestEnv(t)
	zMap := h.mapManager.GetOrCreateMap("Rou")
	p, conn := newTestClientAndPlayer(t, repo, ds, zMap, h, 702, "TitledHero", 20, 2000, 2000)

	// Buscar un título con estado definido en CharacterTitleStateServer.shn que resuelva a un AbState real
	var targetType uint8
	var targetElem uint8
	for tType, def := range ds.TitleCatalog.ByType {
		if def == nil || len(def.States) == 0 {
			continue
		}
		for lv, st := range def.States {
			if abID, _, _, _, ok := h.resolveAbStateInfo(st.StateName, int(st.Strength)); ok && abID > 0 {
				targetType = tType
				targetElem = lv
				break
			}
		}
		if targetType != 0 {
			break
		}
	}
	if targetType == 0 {
		t.Fatalf("no CharacterTitleStateServer entry resolved to an AbState")
	}

	// Desbloquear título con ElementValue=1234
	_ = repo.SetCharacterTitleProgress(p.Char.ID, targetType, targetElem, 1234)
	conn.clear()
	h.HandlePacket(p.Client, makeIncomingPacket(protocol.PROTO_NC_CT_SET_CURRENT_REQ, func(pw *protocol.PacketWriter) {
		pw.WriteByte(targetType)
		pw.WriteByte(targetElem)
		pw.WriteUint16(42)
	}))

	// 1. Verificar AbState de CharacterTitleStateServer.shn aplicado
	if p.ActiveTitleAbStateID == 0 {
		t.Fatalf("expected ActiveTitleAbStateID > 0 for title type=%d elem=%d", targetType, targetElem)
	}
	if len(conn.findByOpcode(protocol.PROTO_NC_BAT_ABSTATESET_CMD)) == 0 {
		t.Fatalf("expected PROTO_NC_BAT_ABSTATESET_CMD emitted on title equip")
	}

	// 2. Verificar persistencia sin corromper progreso real en tCharacterTitle
	curType, curElem, curMob, err := repo.GetCurrentCharacterTitle(p.Char.ID)
	if err != nil || curType != targetType || curElem != targetElem || curMob != 42 {
		t.Fatalf("expected persisted current title (%d,%d,42), got (%d,%d,%d, err=%v)",
			targetType, targetElem, curType, curElem, curMob, err)
	}
	titles, _ := repo.GetCharacterTitles(p.Char.ID)
	preserved := false
	for _, td := range titles {
		if td.TitleType == int16(targetType) && td.ElementValue == 1234 {
			preserved = true
		}
	}
	if !preserved {
		t.Fatalf("expected real title progress (ElementValue=1234) preserved, got %+v", titles)
	}

	// 3. Verificar OnPlayerKilledByMobTitles dispara Type 9 y Type 8 (mob nivel menor)
	h.OnPlayerKilledByMobTitles(p, &ZoneMonster{Level: 5})
	titlesAfter, _ := repo.GetCharacterTitles(p.Char.ID)
	has9, has8 := false, false
	for _, td := range titlesAfter {
		if td.TitleType == int16(TitleTypeKilledByMob) {
			has9 = true
		}
		if td.TitleType == int16(TitleTypeKilledByDiffMob) {
			has8 = true
		}
	}
	if !has9 || !has8 {
		t.Fatalf("expected both TitleTypeKilledByMob(9) and TitleTypeKilledByDiffMob(8) recorded, got has9=%v has8=%v", has9, has8)
	}
}

func TestAudit09_Collect_RewardType_MultiChoice_CardRegistValidation(t *testing.T) {
	ds, h, repo, _ := loadFase13TestEnv(t)
	zMap := h.mapManager.GetOrCreateMap("Rou")
	p, conn := newTestClientAndPlayer(t, repo, ds, zMap, h, 703, "CardMaster", 20, 2000, 2000)

	// 1. Intentar registrar ítem Class != 31 -> debe devolver 0x2B92 (Zone.exe 0x0062862B)
	var nonCardID uint16
	for id := uint16(1); id < 65000; id++ {
		if info, ok := ds.ItemStore.GetItemInfo(id); ok && info != nil && info.Class == 5 {
			nonCardID = id
			break
		}
	}
	badItem := &database.Item{StorageType: 9, Owner: p.Char.ID, Storage: 0, ItemID: nonCardID, Flags: 1}
	_ = repo.CreateItem(badItem)
	conn.clear()
	h.HandlePacket(p.Client, makeIncomingPacket(protocol.PROTO_NC_COLLECT_CARDREGIST_REQ, func(pw *protocol.PacketWriter) {
		pw.WriteByte(0)
	}))
	regAcks := conn.findByOpcode(protocol.PROTO_NC_COLLECT_CARDREGIST_ACK)
	if len(regAcks) != 1 || binary.LittleEndian.Uint16(regAcks[0].Payload[8:10]) != 0x2B92 {
		t.Fatalf("expected 0x2B92 for non-Class31 item, got %d acks", len(regAcks))
	}

	// 2. Registrar carta Class 31 con 3 estrellas (0x2B90) y rechazar duplicado con 2 estrellas (0x2B91 anti-downgrade)
	var cardDef *CollectCardDef
	var cardItemID uint16
	for _, cd := range ds.CollectCatalog.CardsByID {
		if cd != nil && cd.CardGradeType == 1 {
			if info, ok := ds.ItemStore.GetItemInfoByName(cd.ItemInx); ok && info != nil && info.Class == 31 {
				cardDef = cd
				cardItemID = info.ID
				break
			}
		}
	}
	if cardDef == nil {
		t.Fatalf("expected at least one Grade 1 Class 31 card in CollectCard.shn")
	}
	c1 := &database.Item{StorageType: 9, Owner: p.Char.ID, Storage: 1, ItemID: cardItemID, Flags: 1}
	_ = repo.CreateItem(c1)
	_ = repo.SetItemOption(c1.ItemKey, iotCardStar, 3)
	conn.clear()
	h.HandlePacket(p.Client, makeIncomingPacket(protocol.PROTO_NC_COLLECT_CARDREGIST_REQ, func(pw *protocol.PacketWriter) {
		pw.WriteByte(1)
	}))
	regAcks = conn.findByOpcode(protocol.PROTO_NC_COLLECT_CARDREGIST_ACK)
	if len(regAcks) != 1 || binary.LittleEndian.Uint16(regAcks[0].Payload[8:10]) != 0x2B90 {
		t.Fatalf("expected 0x2B90 on first card register")
	}

	c1Low := &database.Item{StorageType: 9, Owner: p.Char.ID, Storage: 2, ItemID: cardItemID, Flags: 1}
	_ = repo.CreateItem(c1Low)
	_ = repo.SetItemOption(c1Low.ItemKey, iotCardStar, 2)
	conn.clear()
	h.HandlePacket(p.Client, makeIncomingPacket(protocol.PROTO_NC_COLLECT_CARDREGIST_REQ, func(pw *protocol.PacketWriter) {
		pw.WriteByte(2)
	}))
	regAcks = conn.findByOpcode(protocol.PROTO_NC_COLLECT_CARDREGIST_ACK)
	if len(regAcks) != 1 || binary.LittleEndian.Uint16(regAcks[0].Payload[8:10]) != 0x2B91 {
		t.Fatalf("expected 0x2B91 anti-downgrade error, got 0x%04X", binary.LittleEndian.Uint16(regAcks[0].Payload[8:10]))
	}

	// 3. Verificar RewardID=8 tiene múltiples opciones en CollectCardReward.shn y reclama exactamente la elegida
	choices := ds.CollectCatalog.RewardChoicesByID[8]
	if len(choices) < 2 {
		t.Fatalf("expected >= 2 reward choices for CC_RewardID=8 in CollectCardReward.shn, got %d", len(choices))
	}
	chosenDef := choices[1]
	chosenItem, ok := ds.ItemStore.GetItemInfoByName(chosenDef.RewardItemInx)
	if !ok || chosenItem == nil {
		t.Fatalf("reward item %q not found in ItemInfo.shn", chosenDef.RewardItemInx)
	}

	// Sin suficientes cartas -> 0x2BAC (cca_IsRewardCondition == false)
	conn.clear()
	h.HandlePacket(p.Client, makeIncomingPacket(protocol.PROTO_NC_COLLECT_REWARD_REQ, func(pw *protocol.PacketWriter) {
		pw.WriteUint16(8)
		pw.WriteUint16(chosenItem.ID)
	}))
	rwAcks := conn.findByOpcode(protocol.PROTO_NC_COLLECT_REWARD_ACK)
	if len(rwAcks) != 1 || binary.LittleEndian.Uint16(rwAcks[0].Payload[2:4]) != 0x2BAC {
		t.Fatalf("expected 0x2BAC when CardLot not met, got 0x%04X", binary.LittleEndian.Uint16(rwAcks[0].Payload[2:4]))
	}

	// Poblar las cartas necesarias para RewardID=8 y reclamar opción 2 -> 0x2BA8 + ítem exacto
	added := 1
	for _, cd := range ds.CollectCatalog.CardsByID {
		if added >= int(chosenDef.CardLot) {
			break
		}
		if cd.CardID == cardDef.CardID {
			continue
		}
		_ = repo.RegisterCollectionCard(p.Char.ID, int(cd.CardID), int64(added+10), 1, 0)
		added++
	}
	conn.clear()
	h.HandlePacket(p.Client, makeIncomingPacket(protocol.PROTO_NC_COLLECT_REWARD_REQ, func(pw *protocol.PacketWriter) {
		pw.WriteUint16(8)
		pw.WriteUint16(chosenItem.ID)
	}))
	rwAcks = conn.findByOpcode(protocol.PROTO_NC_COLLECT_REWARD_ACK)
	if len(rwAcks) != 1 || binary.LittleEndian.Uint16(rwAcks[0].Payload[2:4]) != 0x2BA8 {
		t.Fatalf("expected 0x2BA8 on multi-choice reward claim, got 0x%04X", binary.LittleEndian.Uint16(rwAcks[0].Payload[2:4]))
	}

	// Re-reclamar RewardID=8 -> 0x2BA9 (ya reclamada)
	conn.clear()
	h.HandlePacket(p.Client, makeIncomingPacket(protocol.PROTO_NC_COLLECT_REWARD_REQ, func(pw *protocol.PacketWriter) {
		pw.WriteUint16(8)
		pw.WriteUint16(chosenItem.ID)
	}))
	rwAcks = conn.findByOpcode(protocol.PROTO_NC_COLLECT_REWARD_ACK)
	if len(rwAcks) != 1 || binary.LittleEndian.Uint16(rwAcks[0].Payload[2:4]) != 0x2BA9 {
		t.Fatalf("expected 0x2BA9 on duplicate reward claim, got 0x%04X", binary.LittleEndian.Uint16(rwAcks[0].Payload[2:4]))
	}
}
