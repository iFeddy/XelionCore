package zone

import (
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// === Mejora de Ítems (0x3017, 0x306D, 0x306F, 0x3051) ===

// Códigos de resultado/error oficiales de Zone.exe para forja, encantamiento y producción
const (
	errUpgradeSuccess     uint16 = 0x08C3
	errUpgradeCritSuccess uint16 = 0x08C4
	errUpgradeFail        uint16 = 0x08C5
	errUpgradeDowngrade   uint16 = 0x08C6
	errUpgradeDestroy     uint16 = 0x08C7
	errUpgradeNoTarget    uint16 = 0x08C8
	errUpgradeNotEquip    uint16 = 0x08C9
	errUpgradeMaxLv       uint16 = 0x08CA
	errUpgradeNoCen       uint16 = 0x08CB
	errUpgradeBadState    uint16 = 0x08D6

	errNewUpgradeNotEquip   uint16 = 0x3801
	errNewUpgradeSuccess    uint16 = 0x3803
	errNewUpgradeFail       uint16 = 0x3804
	errNewUpgradeDowngrade  uint16 = 0x3805 // 0x0053E8C0: Downgrade (-1), NUNCA destrucción
	errNewUpgradeBadGrade   uint16 = 0x3807
	errNewUpgradeMaxLv      uint16 = 0x3808

	errBraceletBadStone    uint16 = 0x3C02
	errBraceletNotTarget   uint16 = 0x3C05
	errBraceletSuccess     uint16 = 0x3C07
	errBraceletCritSuccess uint16 = 0x3C08
	errBraceletFail        uint16 = 0x3C09
	errBraceletDowngrade   uint16 = 0x3C0A
	errBraceletDestroy     uint16 = 0x3C0B

	errMoverUpgradeSuccess   uint16 = 0x3228
	errMoverUpgradeBadState  uint16 = 0x3229
	errMoverUpgradeNoItem    uint16 = 0x322A
	errMoverUpgradeFull      uint16 = 0x322B
	errMoverUpgradeDBFail    uint16 = 0x322C
	errMoverUpgradeSameSlot  uint16 = 0x322D
	errMoverUpgradeIsRare    uint16 = 0x322E

	errEnchantSocketSuccess   uint16 = 0x20A0
	errEnchantSocketState     uint16 = 0x20A1
	errEnchantSocketNoItem    uint16 = 0x20A2
	errEnchantSocketBadDrill  uint16 = 0x20A3
	errEnchantSocketNotWeapon uint16 = 0x20A4
	errEnchantSocketMax       uint16 = 0x20A5

	errEnchantAddGemSuccess   uint16 = 0x2080
	errEnchantAddGemState     uint16 = 0x2081
	errEnchantAddGemNoItem    uint16 = 0x2082
	errEnchantAddGemNotWeapon uint16 = 0x2083
	errEnchantAddGemNotGem    uint16 = 0x2084
	errEnchantAddGemNoSlot    uint16 = 0x2085
	errEnchantAddGemGradeDiff uint16 = 0x2087
	errEnchantAddGemDuplicate uint16 = 0x2088

	errEnchantRemGemSuccess    uint16 = 0x2090
	errEnchantRemGemState      uint16 = 0x2091
	errEnchantRemGemNoItem     uint16 = 0x2092
	errEnchantRemGemBadRemover uint16 = 0x2093
	errEnchantRemGemNotWeapon  uint16 = 0x2094
	errEnchantRemGemEmpty      uint16 = 0x2095

	errRandomOptSuccess        uint16 = 0x3248
	errRandomOptBadState       uint16 = 0x3249
	errRandomOptInvalid        uint16 = 0x324A
	errRandomRecoverSuccess    uint16 = 0x3251
	errRandomRecoverState      uint16 = 0x3252
	errRandomRecoverNoItem     uint16 = 0x3253
	errRandomRecoverZeroCount  uint16 = 0x3254
	errRandomRecoverNoCatalyst uint16 = 0x3256

	errDismantleSuccess  uint16 = 0x1680
	errDismantleBadState uint16 = 0x1681
	errDismantleNoMenu   uint16 = 0x1682
	errDismantleBadLot   uint16 = 0x1683
	errDismantleInvalid  uint16 = 0x1686
	errDismantleOverLv   uint16 = 0x1687
	errDismantleZeroQty  uint16 = 0x168A
	errDismantleFull     uint16 = 0x168B

	errMixSuccess       uint16 = 0x37C0
	errMixMinUpgrade    uint16 = 0x37C1
	errMixEquipped      uint16 = 0x37C2
	errMixMismatch      uint16 = 0x37C4
	errMixBadSubItem    uint16 = 0x37C5
	errMixInvalidRecipe uint16 = 0x37C6
	errMixFull          uint16 = 0x37C7

	errProduceSuccess       uint16 = 0x0B01
	errProduceInvalidRecipe uint16 = 0x0B04
	errProduceBadState      uint16 = 0x0B07
	errProduceNoMat         uint16 = 0x0B08
	errProduceFail          uint16 = 0x0B09
	errProduceFull          uint16 = 0x0B11
)

type upgradeRowRates struct {
	criFail    int
	downFail   int
	normalFail int
	addRate    int // columna nCon (+0x0A)
	luckySuc   int // columna LuckySuc (+0x0C)
}

// getSingleDataValue lee SingleData.shn (CSingleDataMap::GetValue, Zone.exe VA 0x0062EFC0).
func (h *Handler) getSingleDataValue(key string) (uint16, bool) {
	tbl := h.getSHN("SingleData")
	if tbl == nil {
		return 0, false
	}
	if row := tbl.FindRow("SingleDataIDX", key); row != nil {
		return uint16(row.GetInt("SingleDataValue")), true
	}
	return 0, false
}

// getSpecialItemID resuelve un ítem especial de SpecialItemIdent (ItemDataBox::idb_Load, VA 0x00649F00..0x0064AE3E).
func (h *Handler) getSpecialItemID(inxName string) (uint16, bool) {
	if h.itemStore == nil {
		return 0, false
	}
	if info, ok := h.itemStore.GetItemInfoByName(inxName); ok && info != nil {
		return info.ID, true
	}
	return 0, false
}

func (h *Handler) moverMaxGrade() int {
	if tbl := h.getSHN("RareMoverSubRate"); tbl != nil && len(tbl.Rows) > 1 {
		return len(tbl.Rows) - 1 // CMoverUpgradeData::DataRead (0x004C079C)
	}
	return 5
}

// isRareMoverItemID implementa CMoverUpgradeData::IsRareMover (Zone.exe VA 0x004C0500).
func (h *Handler) isRareMoverItemID(itemID uint16) bool {
	tbl := h.getSHN("RareMoverEachRate")
	if tbl == nil || h.itemStore == nil {
		return false
	}
	for _, r := range tbl.Rows {
		inx := strings.TrimSpace(r.GetString("RMER_ItemIDX"))
		if info, ok := h.itemStore.GetItemInfoByName(inx); ok && info != nil && info.ID == itemID {
			return true
		}
	}
	return false
}

// rollRareMoverItemID implementa CMoverUpgradeData::GetRareMoverItemID (Zone.exe VA 0x004C0490).
func (h *Handler) rollRareMoverItemID() (uint16, bool) {
	tbl := h.getSHN("RareMoverEachRate")
	if tbl == nil || h.itemStore == nil || len(tbl.Rows) == 0 {
		return 0, false
	}
	type entry struct {
		id   uint16
		rate int
	}
	var pool []entry
	total := 0
	for _, r := range tbl.Rows {
		inx := strings.TrimSpace(r.GetString("RMER_ItemIDX"))
		rate := r.GetInt("RMER_Rate")
		if rate <= 0 {
			continue
		}
		if info, ok := h.itemStore.GetItemInfoByName(inx); ok && info != nil {
			total += rate
			pool = append(pool, entry{id: info.ID, rate: total})
		}
	}
	if total <= 0 || len(pool) == 0 {
		return 0, false
	}
	roll := rand.Intn(total) + 1 // 0x004C04C4..0x004C04E3: 1..total
	for _, e := range pool {
		if roll <= e.rate {
			return e.id, true
		}
	}
	return pool[len(pool)-1].id, true
}

// rollIsRareMover implementa CMoverUpgradeData::GetIsRareMover (Zone.exe VA 0x004C03B0).
func (h *Handler) rollIsRareMover(failCount int, subGrade int) bool {
	rateTbl := h.getSHN("RareMoverRate")
	if rateTbl == nil || len(rateTbl.Rows) == 0 {
		return false
	}
	idx := failCount
	if idx < 0 {
		idx = 0
	}
	if idx >= len(rateTbl.Rows) {
		idx = len(rateTbl.Rows) - 1 // 0x004C03F6: clamp al último registro
	}
	rate := rateTbl.Rows[idx].GetInt("RMR_Rate")
	if subTbl := h.getSHN("RareMoverSubRate"); subTbl != nil && subGrade >= 0 && subGrade < len(subTbl.Rows) {
		rate += subTbl.Rows[subGrade].GetInt("RMR_SubRate")
	}
	roll := rand.Intn(1000) + 1 // 0x004C0432..0x004C0441: 1..1000, éxito si rate >= roll
	return rate >= roll
}

// lookupItemUpRatios lee UpSucRatio y UpLuckRatio (tasa de crítico +2) desde ItemInfo.shn.
func (h *Handler) lookupItemUpRatios(itemID uint16) (upSucRatio, upLuckRatio int) {
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(itemID); ok && info != nil {
			return int(info.UpSucRatio), int(info.UpLuckRatio)
		}
	}
	tbl := h.getSHN("ItemInfo")
	if tbl == nil {
		return 0, 0
	}
	if row := tbl.FindRowInt("ID", int64(itemID)); row != nil {
		upSucRatio = row.GetInt("UpSucRatio")
		upLuckRatio = row.GetInt("UpLuckRatio")
	}
	return upSucRatio, upLuckRatio
}

// lookupEquipUpgradeRates implementa Item_Upgrade (Zone.exe VA 0x0053CD20..0x0053CE29) y BRAccUpgradeDataBox::GetBRAccUpgrade (0x0043B850):
//   - Bracelet (Class 38): BRAccUpgrade.shn agrupado por ID == equip.Grade, tomando el curLv-ésimo registro del grupo
//   - Amulet (Class 4): AccUpgrade.shn por índice (equip.Grade - 1) * 12 + curLv
//   - Normal: ItemUpgrade.shn por índice (equip.Grade - 1) * 12 + curLv
//   - Las 3 tablas tienen columnas oficiales: ID, CriFail, DownFail, NormalFail, nCon, LuckySuc.
func (h *Handler) lookupEquipUpgradeRates(eqInfo *item.ItemInfo, curLv int, isBracelet bool) upgradeRowRates {
	out := upgradeRowRates{criFail: 50, downFail: 100, normalFail: 50, addRate: 0, luckySuc: 0}
	if eqInfo == nil {
		return out
	}
	if isBracelet {
		if tbl := h.getSHN("BRAccUpgrade"); tbl != nil {
			targetGrade := int(eqInfo.Grade)
			if targetGrade < 1 {
				targetGrade = 1
			}
			seen := 0
			for i := range tbl.Rows {
				if tbl.Rows[i].GetInt("ID") != targetGrade {
					continue
				}
				if seen == curLv {
					row := tbl.Rows[i]
					out.criFail = row.GetInt("CriFail")
					out.downFail = row.GetInt("DownFail")
					out.normalFail = row.GetInt("NormalFail")
					out.addRate = row.GetInt("nCon")
					out.luckySuc = row.GetInt("LuckySuc")
					return out
				}
				seen++
			}
			// Fallback si el grado supera los grupos definidos
			if curLv >= 0 && curLv < len(tbl.Rows) {
				row := tbl.Rows[curLv]
				out.criFail = row.GetInt("CriFail")
				out.downFail = row.GetInt("DownFail")
				out.normalFail = row.GetInt("NormalFail")
				out.addRate = row.GetInt("nCon")
				out.luckySuc = row.GetInt("LuckySuc")
			}
		}
		return out
	}
	if eqInfo.Class == 4 {
		if tbl := h.getSHN("AccUpgrade"); tbl != nil {
			idx := curLv
			if eqInfo.Grade >= 1 {
				cand := int(eqInfo.Grade-1)*12 + curLv
				if cand >= 0 && cand < len(tbl.Rows) {
					idx = cand
				}
			}
			if idx >= 0 && idx < len(tbl.Rows) {
				row := tbl.Rows[idx]
				out.criFail = row.GetInt("CriFail")
				out.downFail = row.GetInt("DownFail")
				out.normalFail = row.GetInt("NormalFail")
				out.addRate = row.GetInt("nCon")
				out.luckySuc = row.GetInt("LuckySuc")
				return out
			}
		}
	}
	if tbl := h.getSHN("ItemUpgrade"); tbl != nil {
		idx := curLv
		if eqInfo.Grade >= 1 {
			idx = int(eqInfo.Grade-1)*12 + curLv
		}
		if idx >= 0 && idx < len(tbl.Rows) {
			row := tbl.Rows[idx]
			out.criFail = row.GetInt("CriFail")
			out.downFail = row.GetInt("DownFail")
			out.normalFail = row.GetInt("NormalFail")
			out.addRate = row.GetInt("nCon")
			out.luckySuc = row.GetInt("LuckySuc")
			return out
		}
		if row := tbl.FindRowInt("ID", int64(curLv+1)); row != nil {
			out.criFail = row.GetInt("CriFail")
			out.downFail = row.GetInt("DownFail")
			out.normalFail = row.GetInt("NormalFail")
			out.addRate = row.GetInt("nCon")
			out.luckySuc = row.GetInt("LuckySuc")
		}
	}
	return out
}

// applyAccUpgradeOptionRoll implementa AccUpgradeDataBox::augdb_RandomOptionUpgrade (Zone.exe @ 0x005C5C60):
// al mejorar un accesorio Class 4 (Amulet/Ring/Earring), consulta AccUpGradeInfo.shn por ID == BasicUpInx
// y Success == (1 en éxito, 0 en fallo/downgrade), tira [Min<lv>, Max<lv>] acotado por Limit<lv> y persiste en iotAccUpgOptBase..+7.
func (h *Handler) applyAccUpgradeOptionRoll(itemKey int64, basicUpInx uint16, newLv int, isSuccess bool) {
	if h == nil || h.charRepo == nil || itemKey <= 0 || basicUpInx == 0 || newLv <= 0 {
		return
	}
	tbl := h.getSHN("AccUpGradeInfo")
	if tbl == nil {
		return
	}
	lv := newLv
	if lv > 12 {
		lv = 12
	}
	wantSuc := 0
	if isSuccess {
		wantSuc = 1
	}
	minCol := fmt.Sprintf("Min%d", lv)
	maxCol := fmt.Sprintf("Max%d", lv)
	limCol := fmt.Sprintf("Limit%d", lv)

	opts, _ := h.charRepo.GetItemOptions(itemKey)
	existing := make(map[uint8]uint16)
	var order []uint8
	for s := int16(0); s < 8; s++ {
		if enc, ok := opts[iotAccUpgOptBase+s]; ok && enc > 0 {
			tp := uint8(enc >> 16)
			vl := uint16(enc & 0xFFFF)
			if _, seen := existing[tp]; !seen {
				order = append(order, tp)
			}
			existing[tp] = vl
		}
	}

	changed := false
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		if r.GetUint16("ID") != basicUpInx || r.GetInt("Success") != wantSuc {
			continue
		}
		minV := r.GetInt(minCol)
		maxV := r.GetInt(maxCol)
		limV := r.GetInt(limCol)
		if maxV <= 0 && minV <= 0 {
			continue
		}
		if maxV < minV {
			maxV = minV
		}
		roll := minV
		if maxV > minV {
			roll += rand.Intn(maxV - minV + 1)
		}
		if roll <= 0 {
			continue
		}
		tp := uint8(r.GetInt("UpFactor"))
		curVal := int(existing[tp])
		if isSuccess {
			curVal += roll
		} else {
			curVal -= roll
			if curVal < 0 {
				curVal = 0
			}
		}
		if limV > 0 && curVal > limV {
			curVal = limV
		}
		if _, seen := existing[tp]; !seen && len(order) < 8 {
			order = append(order, tp)
		}
		existing[tp] = uint16(curVal)
		changed = true
	}

	if !changed {
		return
	}
	slot := int16(0)
	for _, tp := range order {
		if slot >= 8 {
			break
		}
		vl := existing[tp]
		if vl == 0 {
			continue
		}
		enc := (int64(tp) << 16) | int64(vl)
		_ = h.charRepo.SetItemOption(itemKey, iotAccUpgOptBase+slot, enc)
		slot++
	}
	for ; slot < 8; slot++ {
		if opts[iotAccUpgOptBase+slot] != 0 {
			_ = h.charRepo.SetItemOption(itemKey, iotAccUpgOptBase+slot, 0)
		}
	}
}

func (h *Handler) handleItemUpgradeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	equipSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	rawSlot, _ := pkt.Reader.ReadByte()
	leftSlot, _ := pkt.Reader.ReadByte()
	rightSlot, _ := pkt.Reader.ReadByte()
	giftMoney, _ := pkt.Reader.ReadUint32()
	midSlot, _ := pkt.Reader.ReadByte()

	h.executeEquipmentUpgrade(player, equipSlot, rawSlot, leftSlot, rightSlot, midSlot, giftMoney, protocol.PROTO_NC_ITEM_UPGRADE_ACK, false)
}

func (h *Handler) handleItemNewUpgradeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	equipSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	rawSlot, _ := pkt.Reader.ReadByte()
	h.executeEquipmentUpgrade(player, equipSlot, rawSlot, 0xFF, 0xFF, 0xFF, 0, protocol.PROTO_NC_ITEM_NEW_UPGRADE_ACK, false)
}

func (h *Handler) handleItemBraceletUpgradeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	equipSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	rawSlot, _ := pkt.Reader.ReadByte()
	h.executeEquipmentUpgrade(player, equipSlot, rawSlot, 0xFF, 0xFF, 0xFF, 0, protocol.PROTO_NC_ITEM_BRACELET_UPGRADE_ACK, true)
}

func (h *Handler) executeEquipmentUpgrade(player *ZonePlayer, equipSlot, rawSlot, leftSlot, rightSlot, midSlot uint8, giftMoney uint32, ackOpcode uint16, isBracelet bool) {
	isNewUpgrade := ackOpcode == protocol.PROTO_NC_ITEM_NEW_UPGRADE_ACK
	sendAck := func(code uint16) {
		ack := protocol.NewPacketWriter(ackOpcode)
		ack.WriteUint16(code)
		_ = player.Client.SendPacket(ack)
	}

	pickCodes := func() (succ, crit, fail, down, destroy, noTarget, notEquip, badStone, maxLv, noCen, badState uint16) {
		switch ackOpcode {
		case protocol.PROTO_NC_ITEM_NEW_UPGRADE_ACK:
			// 0x0053EC18: sin destrucción, 0x3805 es Downgrade (-1), 0x3808 es MaxLv, 0x08D6 estado
			return errNewUpgradeSuccess, errNewUpgradeSuccess, errNewUpgradeFail, errNewUpgradeDowngrade, errNewUpgradeDowngrade,
				errUpgradeBadState, errNewUpgradeNotEquip, errNewUpgradeBadGrade, errNewUpgradeMaxLv, errUpgradeNoCen, errUpgradeBadState
		case protocol.PROTO_NC_ITEM_BRACELET_UPGRADE_ACK:
			// 0x0053F5B4: 0x3C05 = maxLv/notBracelet, 0x3C02 = badStone, 0x08D6 = estado
			return errBraceletSuccess, errBraceletCritSuccess, errBraceletFail, errBraceletDowngrade, errBraceletDestroy,
				errUpgradeBadState, errBraceletNotTarget, errBraceletBadStone, errBraceletNotTarget, errUpgradeNoCen, errUpgradeBadState
		default:
			return errUpgradeSuccess, errUpgradeCritSuccess, errUpgradeFail, errUpgradeDowngrade, errUpgradeDestroy,
				errUpgradeNoTarget, errUpgradeNotEquip, errUpgradeNotEquip, errUpgradeMaxLv, errUpgradeNoCen, errUpgradeBadState
		}
	}
	cSucc, cCrit, cFail, cDown, cDestroy, cNoTarget, cNotEquip, cBadStone, cMaxLv, cNoCen, cBadState := pickCodes()

	// 0x0053D291 / 0x0053E3F2 / 0x0053ECD2: bitmask 0x46 -> 0x08D6
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(cBadState)
		return
	}

	eq := h.findItemAt(player.Char.ID, 9, int16(equipSlot))
	if eq == nil {
		sendAck(cNoTarget)
		return
	}
	raw := h.findItemAt(player.Char.ID, 9, int16(rawSlot))
	if raw == nil || rawSlot == equipSlot {
		sendAck(cBadStone)
		return
	}
	if uint64(player.Char.TCharacterState.Money) < uint64(giftMoney) {
		sendAck(cNoCen)
		return
	}

	upLimit := 12
	var eqInfo, rawInfo *item.ItemInfo
	if h.itemStore != nil {
		var ok bool
		eqInfo, ok = h.itemStore.GetItemInfo(eq.ItemID)
		if !ok || eqInfo == nil {
			sendAck(cNoTarget)
			return
		}
		if eqInfo.Equip == 0 || eqInfo.Equip == 255 {
			sendAck(cNotEquip)
			return
		}
		if eqInfo.UpLimit > 0 {
			upLimit = int(eqInfo.UpLimit)
		}
		rawInfo, _ = h.itemStore.GetItemInfo(raw.ItemID)
	}

	// sp_NC_ITEM_BRACELET_UPGRADE_REQ: target debe ser Bracelet (Class == 0x26 = 38)
	if isBracelet && eqInfo != nil && eqInfo.Class != 0x26 {
		sendAck(errBraceletNotTarget)
		return
	}

	// sp_NC_ITEM_NEW_UPGRADE_REQ (0x0053E63C..0x0053E67B): Grade >= 6 y equip.Grade == raw.Grade
	if isNewUpgrade && eqInfo != nil && rawInfo != nil {
		if eqInfo.Grade < 6 || rawInfo.Grade < 6 {
			sendAck(errNewUpgradeBadGrade)
			return
		}
		if eqInfo.Grade != rawInfo.Grade {
			sendAck(errNewUpgradeNotEquip)
			return
		}
	}

	opts, _ := h.charRepo.GetItemOptions(eq.ItemKey)
	curLv := int(opts[iotUpgradeGrade])
	failCount := int(opts[iotFailCount])
	if curLv >= upLimit {
		sendAck(cMaxLv)
		return
	}

	var lIt, rIt, mIt *database.Item
	if leftSlot != 0xFF {
		lIt = h.findItemAt(player.Char.ID, 9, int16(leftSlot))
	}
	if rightSlot != 0xFF {
		rIt = h.findItemAt(player.Char.ID, 9, int16(rightSlot))
	}
	if midSlot != 0xFF {
		mIt = h.findItemAt(player.Char.ID, 9, int16(midSlot))
	}

	rates := h.lookupEquipUpgradeRates(eqInfo, curLv, isBracelet)
	rawSuc, rawFail := h.lookupItemUpRatios(raw.ItemID)
	var leftSuc, leftFail, rightSuc, rightFail, midSuc, midFail int
	if lIt != nil {
		leftSuc, leftFail = h.lookupItemUpRatios(lIt.ItemID)
	}
	if rIt != nil {
		rightSuc, rightFail = h.lookupItemUpRatios(rIt.ItemID)
	}
	if mIt != nil {
		midSuc, midFail = h.lookupItemUpRatios(mIt.ItemID)
	}

	// 0x0053CC18..0x0053CCAD: multiplicadores de failCount por piedras left/right
	effFailCount := failCount
	if lIt != nil && rIt != nil {
		effFailCount = (failCount * 25) / 10
	} else if lIt != nil {
		effFailCount = (failCount * 13) / 10
	} else if rIt != nil {
		effFailCount = (failCount * 12) / 10
	}

	criFail := rates.criFail
	downFail := rates.downFail
	normFail := rates.normalFail
	addRate := rates.addRate
	tier6Mode := isNewUpgrade || (eqInfo != nil && rawInfo != nil && eqInfo.Grade >= 6 && rawInfo.Grade >= 6)

	var failThreshold int
	if isBracelet {
		// 0x0053CEA7..0x0053CFFB: BR_UPSORCE02 (SingleData) anula CriFail; 03/04 anulan CriFail+DownFail
		br02, ok02 := h.getSingleDataValue("BR_UPSORCE02")
		br03, ok03 := h.getSingleDataValue("BR_UPSORCE03")
		br04, ok04 := h.getSingleDataValue("BR_UPSORCE04")
		if ok02 && raw.ItemID == br02 {
			criFail = 0
		} else if (ok03 && raw.ItemID == br03) || (ok04 && raw.ItemID == br04) {
			criFail = 0
			downFail = 0
		}
		failThreshold = normFail - rawSuc
		if failThreshold < 0 {
			failThreshold = 0
		}
	} else if tier6Mode {
		// 0x0053CF85..0x0053D020: Tier 6+ anula CriFail, AddRate, DemandLv, +120 y Crit (+2)
		criFail = 0
		if rawInfo != nil && rawInfo.Class == 4 {
			downFail = 0
		}
		failThreshold = normFail
	} else {
		// 0x0053CFAE..0x0053D024: failThreshold = failSum - (AddRate*failCount - DemandLv + 120 + raw.UpSucRatio + mid.UpSucRatio)
		demandLv := 0
		if eqInfo != nil {
			demandLv = int(eqInfo.DemandLv)
		}
		failSum := criFail + downFail + normFail
		bonus := addRate*effFailCount - demandLv + 120 + rawSuc + midSuc
		failThreshold = failSum - bonus
	}

	// Roll 1 (0x0053D024): éxito si r1 > failThreshold
	r1 := rand.Intn(1000)
	destroy := 0
	newLv := curLv
	resCode := cFail

	if r1 > failThreshold {
		// Roll 3 (0x0053D127..0x0053D1B0): crítico (+2) usa UpLuckRatio + LuckySuc; desactivado en Tier 6+
		critRate := rawFail + leftFail + rightFail + midFail + rates.luckySuc
		if !tier6Mode && curLv+2 <= upLimit && critRate > 0 && rand.Intn(1000) < critRate {
			newLv = curLv + 2
			resCode = cCrit
		} else {
			newLv = curLv + 1
			resCode = cSucc
		}
		failCount = 0
	} else {
		failCount++
		failSum := criFail + downFail + normFail
		if curLv == 0 || failSum <= 0 {
			// 0x0053D113: curLv == 0 fuerza NormalFail
			resCode = cFail
		} else {
			// Roll 2 (0x0053D02A..0x0053D122): escalar CriFail y DownFail sobre failSum
			r2 := rand.Intn(1000)
			criBound := (criFail * 1000) / failSum
			downBound := criBound + (downFail*1000)/failSum
			if !tier6Mode && criFail > 0 && r2 < criBound {
				if lIt != nil && leftSuc > 0 && rand.Intn(1000) < leftSuc {
					resCode = cFail
				} else {
					destroy = 1
					resCode = cDestroy
				}
			} else if downFail > 0 && r2 < downBound {
				if rIt != nil && rightSuc > 0 && rand.Intn(1000) < rightSuc {
					resCode = cFail
				} else {
					newLv = curLv - 1
					resCode = cDown
				}
			} else {
				resCode = cFail
			}
		}
	}

	if err := h.charRepo.UpgradeItemFull(
		player.Char.ID, eq.ItemKey, destroy, iotUpgradeGrade, int64(newLv), iotFailCount, int64(failCount),
		spDeleteKeyIfLast(raw), spDeleteKeyIfLast(lIt), spDeleteKeyIfLast(rIt), spDeleteKeyIfLast(mIt), int64(giftMoney),
	); err != nil {
		sendAck(cBadState)
		return
	}
	for _, it := range []*database.Item{raw, lIt, rIt, mIt} {
		h.finishSPConsumedItem(player, it)
	}
	if giftMoney > 0 {
		player.Char.TCharacterState.Money -= int64(giftMoney)
		h.syncPlayerMoney(player)
	}
	if destroy != 0 {
		h.sendCellChangeFull(player.Client, 9, int16(equipSlot), nil, 0xFFFF)
	} else {
		// Class 4 (Amulet/Ring/Earring): actualizar ShineItemAttr_Amulet::UpgradeOption vía AccUpGradeInfo.shn
		if eqInfo != nil && eqInfo.Class == 4 && eqInfo.BasicUpInx > 0 {
			if resCode == cSucc || resCode == cCrit {
				h.applyAccUpgradeOptionRoll(eq.ItemKey, eqInfo.BasicUpInx, newLv, true)
			} else if resCode == cDown {
				h.applyAccUpgradeOptionRoll(eq.ItemKey, eqInfo.BasicUpInx, curLv, false)
			}
		}
		h.sendCellChangeFull(player.Client, 9, int16(equipSlot), eq, 0xFFFF)
	}

	sendAck(resCode)

	// AnnounceSystem_ItemUpgrade (Zone.exe @ 0x005B8E50): notificar mejoras altas (+9 o superior)
	if destroy == 0 && (resCode == cSucc || resCode == cCrit) && newLv >= 9 && eqInfo != nil && player.CurrentMap != nil {
		msg := fmt.Sprintf("[Upgrade] %s ha mejorado %s a +%d!", player.Char.Name, eqInfo.Name, newLv)
		notice := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NOTICE_CMD)
		notice.WriteByte(0)
		notice.WriteByte(byte(len(msg)))
		notice.WriteBytes([]byte(msg))
		player.CurrentMap.Broadcast(notice, 0)
	}

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType7(1, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(eq.ItemID), newLv, failCount)
	}
}

// handleItemMoverUpgradeReq implementa sp_NC_ITEM_MOVER_UPGRADE_REQ (0x3051, VA 0x0051C850):
//   - Modo 1 (mainGrade < maxGrade): 100% éxito sin RNG, newGrade = min(maxGrade, mainGrade + subGrade + 1)
//   - Modo 2 (mainGrade >= maxGrade): roll RareMoverRate; fallo incrementa rareFailCount y emite 0x3228 con (0, 0)
func (h *Handler) handleItemMoverUpgradeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	mainSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	subSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}

	sendAck := func(errCode uint16, rare, isGradeUp, outSlot uint8, it *database.Item) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_MOVER_UPGRADE_ACK)
		ack.WriteUint16(errCode)
		ack.WriteByte(rare)
		ack.WriteByte(isGradeUp)
		ack.WriteByte(outSlot)
		if it != nil {
			ack.WriteUint16(it.ItemID)
			var attr [101]byte
			copy(attr[:], h.buildItemAttrFromDB(it))
			ack.WriteBytes(attr[:])
		} else {
			ack.WriteUint16(0x0000) // 0x0051C8E4: zero-fill en error temprano
			var zero [101]byte
			ack.WriteBytes(zero[:])
		}
		_ = client.SendPacket(ack)
	}

	// 0x0051C9CF: bitmask / riding -> 0x3229
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil || player.MoverHandle != 0 {
		sendAck(errMoverUpgradeBadState, 0, 0, mainSlot, nil)
		return
	}
	// 0x0051C949: mainSlot == subSlot -> 0x322D
	if mainSlot == subSlot {
		sendAck(errMoverUpgradeSameSlot, 0, 0, mainSlot, nil)
		return
	}
	mainIt := h.findItemAt(player.Char.ID, 9, int16(mainSlot))
	subIt := h.findItemAt(player.Char.ID, 9, int16(subSlot))
	// 0x0051CD19: faltante o no Mover -> 0x322A
	if mainIt == nil || subIt == nil {
		sendAck(errMoverUpgradeNoItem, 0, 0, mainSlot, nil)
		return
	}
	if h.itemStore != nil {
		mInfo, okM := h.itemStore.GetItemInfo(mainIt.ItemID)
		sInfo, okS := h.itemStore.GetItemInfo(subIt.ItemID)
		if !okM || mInfo == nil || mInfo.Class != 0x17 || !okS || sInfo == nil || sInfo.Class != 0x17 {
			sendAck(errMoverUpgradeNoItem, 0, 0, mainSlot, nil)
			return
		}
	}

	// 0x0051CB7C: IsRareMover(main) -> 0x322E
	if h.isRareMoverItemID(mainIt.ItemID) {
		sendAck(errMoverUpgradeIsRare, 0, 0, mainSlot, nil)
		return
	}

	opts, _ := h.charRepo.GetItemOptions(mainIt.ItemKey)
	subOpts, _ := h.charRepo.GetItemOptions(subIt.ItemKey)
	mainGrade := int(opts[iotMoverGrade])
	subGrade := int(subOpts[iotMoverGrade])
	maxGrade := h.moverMaxGrade()

	if mainGrade < maxGrade {
		// Modo 1 (0x0051D470..0x0051D4BB): 100% éxito garantizado
		newGrade := mainGrade + subGrade + 1
		if newGrade > maxGrade {
			newGrade = maxGrade
		}
		_ = h.charRepo.SetItemOption(mainIt.ItemKey, iotMoverGrade, int64(newGrade))
		h.consumeItemUnits(player, subIt, 1)
		h.sendCellChangeFull(client, 9, int16(mainSlot), mainIt, 0xFFFF)
		sendAck(errMoverUpgradeSuccess, 0, 1, mainSlot, mainIt)
	} else {
		// Modo 2 (0x0051D122..0x0051D503): CMoverUpgradeData::GetIsRareMover(failCount, subGrade)
		if h.rollIsRareMover(int(opts[iotRareFailCount]), subGrade) {
			rareItemID, hasRare := h.rollRareMoverItemID()
			if !hasRare {
				sendAck(errMoverUpgradeDBFail, 0, 0, mainSlot, nil)
				return
			}
			freeSlot, hasFree := h.findFreeInvenSlot(player.Char.ID)
			if !hasFree {
				sendAck(errMoverUpgradeFull, 0, 0, mainSlot, nil)
				return
			}
			// Crea nuevo ítem Rare Mover en freeSlot y elimina ambos main y sub (0x0051D1B1..0x0051D228)
			newRare := &database.Item{
				StorageType: 9,
				Owner:       player.Char.ID,
				Storage:     freeSlot,
				ItemID:      rareItemID,
				Flags:       1,
			}
			if err := h.charRepo.CreateItem(newRare); err != nil {
				sendAck(errMoverUpgradeDBFail, 0, 0, mainSlot, nil)
				return
			}
			h.initItemDefaultOptions(newRare)
			h.consumeItemUnits(player, mainIt, 1)
			h.consumeItemUnits(player, subIt, 1)
			h.sendCellChangeFull(client, 9, freeSlot, newRare, 0xFFFF)
			sendAck(errMoverUpgradeSuccess, 1, 1, uint8(freeSlot), newRare)
		} else {
			// Fallo RNG: incrementa rareFailCount y responde 0x3228 con (0, 0) (0x00468D87)
			_ = h.charRepo.SetItemOption(mainIt.ItemKey, iotRareFailCount, opts[iotRareFailCount]+1)
			h.consumeItemUnits(player, subIt, 1)
			h.sendCellChangeFull(client, 9, int16(mainSlot), mainIt, 0xFFFF)
			sendAck(errMoverUpgradeSuccess, 0, 0, mainSlot, mainIt)
		}
	}

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType7(2, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(mainIt.ItemID), mainGrade, 0)
	}
}

// === Gemas & Sockets (0x3040, 0x3042, 0x3044) contra EnchantSocketRate.shn ===

func (h *Handler) readItemInvenSlot(pkt *protocol.Packet) (uint8, int16, uint16, bool) {
	loc, err := pkt.Reader.ReadUint16()
	if err != nil {
		return 0, 0, 0, false
	}
	box := uint8(loc >> 10)
	if box == 0 {
		box = 9
	}
	return box, int16(loc & 0x03FF), loc, true
}

// spDeleteKeyIfLast devuelve el ItemKey solo cuando se consume la última unidad del stack,
// evitando que los SPs legacy que llaman p_Item_Delete destruyan el stack completo.
func spDeleteKeyIfLast(it *database.Item) int64 {
	if it != nil && it.Flags <= 1 {
		return it.ItemKey
	}
	return 0
}

func (h *Handler) finishSPConsumedItem(player *ZonePlayer, it *database.Item) {
	if player == nil || it == nil {
		return
	}
	if it.Flags <= 1 {
		h.sendCellChangeFull(player.Client, it.StorageType, it.Storage, nil, 0xFFFF)
		return
	}
	h.consumeItemUnits(player, it, 1)
}

func (h *Handler) handleItemEnchantAddNewSocketReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	eqBox, eqSlot, eqLoc, ok1 := h.readItemInvenSlot(pkt)
	drBox, drSlot, _, ok2 := h.readItemInvenSlot(pkt)
	if !ok1 || !ok2 {
		return
	}
	sendAck := func(errCode uint16, count uint8) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_ENCHANT_ADD_NEW_SOCKET_ACK)
		ack.WriteUint16(errCode)
		ack.WriteUint16(eqLoc)
		ack.WriteByte(count)
		_ = client.SendPacket(ack)
	}
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(errEnchantSocketState, 0)
		return
	}
	eq := h.findItemAt(player.Char.ID, eqBox, eqSlot)
	drill := h.findItemAt(player.Char.ID, drBox, drSlot)
	// 0x00522F98: faltante -> 0x20A2
	if eq == nil || drill == nil {
		sendAck(errEnchantSocketNoItem, 0)
		return
	}
	// 0x00522DC3: equip.ItemType != 5 (arma) -> 0x20A4
	if h.itemStore != nil {
		if eqInfo, ok := h.itemStore.GetItemInfo(eq.ItemID); ok && eqInfo != nil && eqInfo.Class != 5 {
			sendAck(errEnchantSocketNotWeapon, 0)
			return
		}
	}
	// 0x00522DDC..0x00522DEB: drill.ItemID != word [0x14D504CE] ("EnchantSocketAdd") -> 0x20A3
	if drillID, ok := h.getSpecialItemID("EnchantSocketAdd"); ok && drill.ItemID != drillID {
		sendAck(errEnchantSocketBadDrill, 0)
		return
	}
	opts, _ := h.charRepo.GetItemOptions(eq.ItemKey)
	curTotal := opts[iotMaxSocket]
	curCreated := opts[iotCreatedSocket]
	// 0x00522DF5..0x00522E00: máximo 1 socket creado (>= 1 -> 0x20A5)
	if curCreated >= 1 {
		sendAck(errEnchantSocketMax, uint8(curCreated))
		return
	}
	// Consultar tasa oficial de EnchantSocketRate.shn por ItemGradeType y slot destino (curTotal+1 -> Socket1/Socket2)
	if h.itemStore != nil {
		if eqInfo, ok := h.itemStore.GetItemInfo(eq.ItemID); ok && eqInfo != nil {
			targetSlot := int(curTotal) + 1
			if !h.rollEnchantSocketSuccess(uint8(eqInfo.ItemGradeType), targetSlot) {
				h.consumeItemUnits(player, drill, 1)
				sendAck(0x20A6, uint8(curCreated))
				return
			}
		}
	}
	newCount, _, err := h.charRepo.EnchantAddSocket(player.Char.ID, eq.ItemKey, spDeleteKeyIfLast(drill), iotCreatedSocket)
	if err != nil {
		sendAck(errEnchantSocketMax, uint8(curCreated))
		return
	}
	// 0x00522E29..0x00522E2C: incrementa AMBOS totalSocket (523) y createdSocket (524)
	_ = h.charRepo.SetItemOption(eq.ItemKey, iotMaxSocket, curTotal+1)
	_ = h.charRepo.SetItemOption(eq.ItemKey, iotCreatedSocket, curCreated+1)
	h.finishSPConsumedItem(player, drill)
	h.sendCellChangeFull(client, eqBox, eqSlot, eq, 0xFFFF)
	sendAck(errEnchantSocketSuccess, newCount)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType7(3, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(eq.ItemID), int(newCount), 0)
	}
}

func (h *Handler) handleItemEnchantAddGemReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	eqBox, eqSlot, eqLoc, ok1 := h.readItemInvenSlot(pkt)
	gmBox, gmSlot, _, ok2 := h.readItemInvenSlot(pkt)
	if !ok1 || !ok2 {
		return
	}
	sendAck := func(errCode uint16, gemID uint16, sockIdx uint8) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_ENCHANT_ADD_GEM_ACK)
		ack.WriteUint16(errCode)
		ack.WriteUint16(eqLoc)
		ack.WriteUint16(gemID)
		ack.WriteByte(sockIdx)
		_ = client.SendPacket(ack)
	}
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(errEnchantAddGemState, 0, 0)
		return
	}
	eq := h.findItemAt(player.Char.ID, eqBox, eqSlot)
	gem := h.findItemAt(player.Char.ID, gmBox, gmSlot)
	// 0x0052296F: faltante -> 0x2082
	if eq == nil || gem == nil {
		sendAck(errEnchantAddGemNoItem, 0, 0)
		return
	}
	if h.itemStore != nil {
		eqInfo, eqOk := h.itemStore.GetItemInfo(eq.ItemID)
		gemInfo, gemOk := h.itemStore.GetItemInfo(gem.ItemID)
		// 0x00522963: equip.ItemType != 5 -> 0x2083
		if eqOk && eqInfo != nil && eqInfo.Class != 5 {
			sendAck(errEnchantAddGemNotWeapon, 0, 0)
			return
		}
		// Gemas de encantamiento reales en ItemInfo.shn son Class 35 (0x23, 61000.. EnM_*);
		// Class 34 (0x22) son proyectiles de evento (BallSnow01), solo aceptado si figura en ActionEffectItem.shn.
		if gemOk && gemInfo != nil && gemInfo.Class != 35 {
			inActionEffect := false
			if gemInfo.Class == 34 {
				if tbl := h.getSHN("ActionEffectItem"); tbl != nil {
					for _, row := range tbl.Rows {
						if uint16(row.GetInt("SHINE_ITEM_ID")) == gem.ItemID {
							inActionEffect = true
							break
						}
					}
				}
			}
			if !inActionEffect {
				sendAck(errEnchantAddGemNotGem, 0, 0)
				return
			}
		}
		// 0x005226AD: gem.Grade != equip.Grade -> 0x2087
		if eqOk && gemOk && eqInfo != nil && gemInfo != nil && gemInfo.Grade != eqInfo.Grade {
			sendAck(errEnchantAddGemGradeDiff, 0, 0)
			return
		}
	}
	opts, _ := h.charRepo.GetItemOptions(eq.ItemKey)
	totalSockets := int(opts[iotMaxSocket])
	if created := int(opts[iotCreatedSocket]); created > totalSockets {
		totalSockets = created
	}
	if totalSockets <= 0 {
		sendAck(errEnchantAddGemNoSlot, 0, 0)
		return
	}
	// 0x00522729: rechazar gema duplicada ya engarzada -> 0x2088
	sockIdx := -1
	for i := 0; i < totalSockets && i < 3; i++ {
		existingGem := opts[iotSocketGem0+int16(i)]
		if existingGem == int64(gem.ItemID) {
			sendAck(errEnchantAddGemDuplicate, 0, 0)
			return
		}
		if existingGem == 0 && sockIdx < 0 {
			sockIdx = i
		}
	}
	if sockIdx < 0 {
		sendAck(errEnchantAddGemNoSlot, 0, 0)
		return
	}
	// 0x00522781..0x0052279D: carga de gema desde ActionEffectItem.shn (SHINE_ITEM_ID, EnchantMaxLot; o 0xFF si 0)
	gemCharge := byte(0xFF)
	if tbl := h.getSHN("ActionEffectItem"); tbl != nil {
		for _, row := range tbl.Rows {
			if uint16(row.GetInt("SHINE_ITEM_ID")) == gem.ItemID {
				if c := row.GetInt("EnchantMaxLot"); c > 0 && c <= 255 {
					gemCharge = byte(c)
				}
				break
			}
		}
	}
	if err := h.charRepo.EnchantAddGem(player.Char.ID, eq.ItemKey, spDeleteKeyIfLast(gem), byte(sockIdx), int(gem.ItemID), gemCharge); err != nil {
		sendAck(errEnchantAddGemNoSlot, 0, 0)
		return
	}
	_ = h.charRepo.SetItemOption(eq.ItemKey, iotSocketGem0+int16(sockIdx), int64(gem.ItemID))
	_ = h.charRepo.SetItemOption(eq.ItemKey, iotSocketGemLot0+int16(sockIdx), int64(gemCharge))
	h.finishSPConsumedItem(player, gem)
	h.sendCellChangeFull(client, eqBox, eqSlot, eq, 0xFFFF)
	if eqBox == 8 {
		h.syncPlayerEquipsAndStats(player)
	}
	sendAck(errEnchantAddGemSuccess, gem.ItemID, uint8(sockIdx))

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType7(4, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(eq.ItemID), int(gem.ItemID), sockIdx)
	}
}

func (h *Handler) handleItemEnchantRemoveGemReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	eqBox, eqSlot, eqLoc, ok1 := h.readItemInvenSlot(pkt)
	rmBox, rmSlot, _, ok2 := h.readItemInvenSlot(pkt)
	sockIdx, err := pkt.Reader.ReadByte()
	if !ok1 || !ok2 || err != nil || sockIdx >= 3 {
		return
	}
	sendAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_ENCHANT_REMOVE_GEM_ACK)
		ack.WriteUint16(errCode)
		ack.WriteUint16(eqLoc)
		ack.WriteByte(sockIdx)
		_ = client.SendPacket(ack)
	}
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(errEnchantRemGemState)
		return
	}
	eq := h.findItemAt(player.Char.ID, eqBox, eqSlot)
	rem := h.findItemAt(player.Char.ID, rmBox, rmSlot)
	// 0x00522C96: faltante -> 0x2092
	if eq == nil || rem == nil {
		sendAck(errEnchantRemGemNoItem)
		return
	}
	// 0x00522A8B: equip.ItemType != 5 -> 0x2094
	if h.itemStore != nil {
		if eqInfo, ok := h.itemStore.GetItemInfo(eq.ItemID); ok && eqInfo != nil && eqInfo.Class != 5 {
			sendAck(errEnchantRemGemNotWeapon)
			return
		}
	}
	// 0x00522AA4..0x00522AB3: remover.ItemID != word [0x14D504CC] ("EnchantSocketReload") -> 0x2093
	if remID, ok := h.getSpecialItemID("EnchantSocketReload"); ok && rem.ItemID != remID {
		sendAck(errEnchantRemGemBadRemover)
		return
	}
	opts, _ := h.charRepo.GetItemOptions(eq.ItemKey)
	// 0x00522AD8: socket vacío -> 0x2095
	if opts[iotSocketGem0+int16(sockIdx)] == 0 {
		sendAck(errEnchantRemGemEmpty)
		return
	}
	remKey := spDeleteKeyIfLast(rem)
	needItem := byte(0)
	if remKey != 0 {
		needItem = 1
	}
	if _, err := h.charRepo.EnchantRemoveGem(player.Char.ID, eq.ItemKey, remKey, sockIdx, needItem, 0); err != nil {
		sendAck(errEnchantRemGemEmpty)
		return
	}
	_ = h.charRepo.SetItemOption(eq.ItemKey, iotSocketGem0+int16(sockIdx), 0)
	_ = h.charRepo.SetItemOption(eq.ItemKey, iotSocketGemLot0+int16(sockIdx), 0)
	h.finishSPConsumedItem(player, rem)
	h.sendCellChangeFull(client, eqBox, eqSlot, eq, 0xFFFF)
	if eqBox == 8 {
		h.syncPlayerEquipsAndStats(player)
	}
	sendAck(errEnchantRemGemSuccess)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType7(5, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(eq.ItemID), int(sockIdx), 0)
	}
}

// === Random Options (0x3053, 0x3061, 0x306B) ===

func (h *Handler) handleRandomOptionChangeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	itemSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	stuffSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}

	sendAck := func(errCode uint16, rolled []item.ItemStatOption) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RANDOMOPTION_CHANGE_ACK)
		ack.WriteUint16(errCode)
		encoded := EncodeItemOptionsMap(rolled)
		ack.WriteBytes(encoded[:])
		_ = client.SendPacket(ack)
	}

	// 0x00520EC7..0x0052107C: estado/trade/riding/bounds -> 0x3249
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil || player.MoverHandle != 0 || int16(itemSlot) >= bagPhysicalMaxSlots(9) || int16(stuffSlot) >= bagPhysicalMaxSlots(9) {
		sendAck(errRandomOptBadState, nil)
		return
	}
	it := h.findItemAt(player.Char.ID, 9, int16(itemSlot))
	stuff := h.findItemAt(player.Char.ID, 9, int16(stuffSlot))
	// 0x00521088..0x005212F0: faltante/inválido/límite -> 0x324A
	if it == nil || stuff == nil || stuff.Flags <= 0 {
		sendAck(errRandomOptInvalid, nil)
		return
	}

	// 0x00521204: stuff.ItemID != word [0x14D504D2] ("RandomOption") -> 0x324A
	if roItemID, ok := h.getSpecialItemID("RandomOption"); ok && stuff.ItemID != roItemID {
		sendAck(errRandomOptInvalid, nil)
		return
	}

	opts, _ := h.charRepo.GetItemOptions(it.ItemKey)
	limitRO := int64(10)
	if v, ok := h.getSingleDataValue("LimitRandomOption"); ok {
		limitRO = int64(v)
	}
	if opts[iotRandomChangeCount] >= limitRO { // LimitRandomOption (0x005212DE)
		sendAck(errRandomOptInvalid, nil)
		return
	}

	var rolled []item.ItemStatOption
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(it.ItemID); ok && info != nil {
			// rot_FillOption (0x00493590): usa catálogo oficial ponderado + Fisher-Yates
			rolled = h.RollItemRandomOptions(info.InxName)
		}
	}
	if len(rolled) == 0 {
		sendAck(errRandomOptInvalid, nil)
		return
	}

	pairs := make([]ItemOptionPair, len(rolled))
	for i, r := range rolled {
		pairs[i] = ItemOptionPair{Type: r.Type, Value: r.Value}
	}

	_ = h.charRepo.SetItemOption(it.ItemKey, iotRandomChangeCount, opts[iotRandomChangeCount]+1)
	h.consumeItemUnits(player, stuff, 1)
	// 0x0051D7EE: notificar actualización de celda con changeCount++
	h.sendCellChangeFull(client, 9, int16(itemSlot), it, 0xFFFF)

	player.PendingRandomOpt = &PendingRandomOption{
		ItemKey:   it.ItemKey,
		ItemID:    it.ItemID,
		InvenSlot: itemSlot,
		Options:   pairs,
	}
	sendAck(errRandomOptSuccess, rolled)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType7(6, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(it.ItemID), len(pairs), 0)
	}
}

func (h *Handler) handleRandomOptionChangeAcceptReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RANDOMOPTION_CHANGE_ACCEPT_ACK)
	if player.PendingRandomOpt == nil {
		ack.WriteUint16(errRandomOptInvalid)
		_ = client.SendPacket(ack)
		return
	}
	pending := player.PendingRandomOpt
	player.PendingRandomOpt = nil

	// 0x0051DB5E..0x0051DB8C: verificar que pendingSlot conserve exacto ItemKey e ItemID -> sino 0x324A
	it := h.findItemAt(player.Char.ID, 9, int16(pending.InvenSlot))
	if it == nil || it.ItemKey != pending.ItemKey || it.ItemID != pending.ItemID {
		ack.WriteUint16(errRandomOptInvalid)
		_ = client.SendPacket(ack)
		return
	}

	for i := 0; i < 8; i++ {
		if i < len(pending.Options) {
			enc := (int64(pending.Options[i].Type) << 16) | int64(pending.Options[i].Value)
			_ = h.charRepo.SetItemOption(pending.ItemKey, iotRandomOptSlotBase+int16(i), enc)
		} else {
			_ = h.charRepo.SetItemOption(pending.ItemKey, iotRandomOptSlotBase+int16(i), 0)
		}
	}
	h.sendCellChangeFull(client, 9, int16(pending.InvenSlot), it, 0xFFFF)
	ack.WriteUint16(errRandomOptSuccess)
	_ = client.SendPacket(ack)
}

func (h *Handler) handleRandomOptionRecoverCountLimitReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	itemSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	// 0x0051DFFA: byte +3 es recoverCount
	recoverCount, err := pkt.Reader.ReadByte()
	if err != nil {
		recoverCount = 1
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RANDOMOPTION_RECOVER_COUNT_LIMIT_ACK)
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		ack.WriteUint16(errRandomRecoverState)
		_ = client.SendPacket(ack)
		return
	}
	it := h.findItemAt(player.Char.ID, 9, int16(itemSlot))
	if it == nil {
		ack.WriteUint16(errRandomRecoverNoItem) // 0x3253 (0x0051DEE1)
		_ = client.SendPacket(ack)
		return
	}
	opts, _ := h.charRepo.GetItemOptions(it.ItemKey)
	curCount := opts[iotRandomChangeCount]
	// 0x0051DFFA..0x0051E046 / 0x0051E51C: curCount == 0 o curCount < recoverCount -> 0x3254
	if recoverCount == 0 || curCount <= 0 || curCount < int64(recoverCount) {
		ack.WriteUint16(errRandomRecoverZeroCount)
		_ = client.SendPacket(ack)
		return
	}

	// 0x0051E086..0x0051E4BE: buscar y consumir recoverCount unidades de word [0x14D504D8] ("RandomOption_Recover") -> 0x3256 si faltan
	recItemID, hasRecItem := h.getSpecialItemID("RandomOption_Recover")
	if !hasRecItem {
		ack.WriteUint16(0x3255) // 0x0051E0AF: definición de RandomOption_Recover ausente
		_ = client.SendPacket(ack)
		return
	}
	var catalystStacks []*database.Item
	var totalCatalyst uint32
	items, _ := h.charRepo.GetCharacterItems(player.Char.ID)
	for _, cand := range items {
		if cand == nil || cand.StorageType != 9 || cand.ItemKey == it.ItemKey || cand.ItemID != recItemID {
			continue
		}
		c := uint32(cand.Flags)
		if c == 0 {
			c = 1
		}
		totalCatalyst += c
		catalystStacks = append(catalystStacks, cand)
	}
	if totalCatalyst < uint32(recoverCount) {
		ack.WriteUint16(errRandomRecoverNoCatalyst) // 0x3256
		_ = client.SendPacket(ack)
		return
	}
	rem := uint32(recoverCount)
	for _, st := range catalystStacks {
		if rem == 0 {
			break
		}
		avail := uint32(st.Flags)
		if avail == 0 {
			avail = 1
		}
		take := rem
		if take > avail {
			take = avail
		}
		h.consumeItemUnits(player, st, take)
		rem -= take
	}

	// 0x0051E01E: newCount = curCount - recoverCount
	_ = h.charRepo.SetItemOption(it.ItemKey, iotRandomChangeCount, curCount-int64(recoverCount))
	h.sendCellChangeFull(client, 9, int16(itemSlot), it, 0xFFFF)
	ack.WriteUint16(errRandomRecoverSuccess)
	_ = client.SendPacket(ack)
}

// === Desmantelar, Mezclar y Producción (0x302A, 0x3069, 0x2035, 0x2039) ===

// handleItemDismantleReq implementa sp_NC_ITEM_DISMANTLE_REQ (0x302A, VA 0x005293C0):
//   - Indexa ItemDismantle.shn por curLv (0..12), lee 1 cantidad uint32 en [baseCol + Grade - 1]
//   - Entrega un ítem fijo (cristal de desmantelamiento) en esa cantidad exacta (sin RNG).
func (h *Handler) handleItemDismantleReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	slot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	sendAck := func(code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DISMANTLE_ACK)
		ack.WriteUint16(code)
		_ = client.SendPacket(ack)
	}

	// 0x00529468: bitmask 0x46 -> 0x1681
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(errDismantleBadState)
		return
	}

	it := h.findItemAt(player.Char.ID, 9, int16(slot))
	tbl := h.getSHN("ItemDismantle")
	if it == nil || tbl == nil || h.itemStore == nil {
		sendAck(errDismantleInvalid)
		return
	}
	// 0x00529612: lot != 1 -> 0x1683
	curLot := uint32(it.Flags)
	if curLot == 0 {
		curLot = 1
	}
	if curLot != 1 {
		sendAck(errDismantleBadLot)
		return
	}
	info, ok := h.itemStore.GetItemInfo(it.ItemID)
	// 0x00529468..0x0052967A: ItemType in {4,5,6,7,8}, Grade 1..5, UpLimit <= 12 -> 0x1686
	if !ok || info == nil || info.Class < 4 || info.Class > 8 || info.Grade < 1 || info.Grade > 5 || info.UpLimit > 12 {
		sendAck(errDismantleInvalid)
		return
	}
	opts, _ := h.charRepo.GetItemOptions(it.ItemKey)
	curLv := int(opts[iotUpgradeGrade])
	upLimit := int(info.UpLimit)
	if upLimit == 0 {
		upLimit = 12
	}
	// 0x0052984E: curLv > UpLimit -> 0x1687
	if curLv > upLimit || curLv < 0 || curLv >= len(tbl.Rows) {
		sendAck(errDismantleOverLv)
		return
	}

	// 0x00529689..0x00529759: GetRecord(curLv) -> [row + baseCol + (Grade - 1)] es la CANTIDAD
	row := tbl.Rows[curLv]
	baseCol := 2 // Armor (6)
	switch info.Class {
	case 5: // Weapon
		baseCol = 17
	case 7: // Shield
		baseCol = 12
	case 8: // Boot
		baseCol = 7
	case 4: // Amulet
		baseCol = 22
	}
	colIdx := baseCol + int(info.Grade-1)
	var qty uint32
	if colIdx < row.ColumnCount() {
		qty = row.GetUint32At(colIdx)
	}
	if qty == 0 {
		sendAck(errDismantleZeroQty) // 0x168A
		return
	}

	// 0x0052975C: ítem fijo word [0x14D504C2] = "Karis" (ItemDataBox::idb_Load 0x0064A69E -> [esi+0x932])
	rewardItemID, hasKaris := h.getSpecialItemID("Karis")
	if !hasKaris {
		sendAck(errDismantleInvalid)
		return
	}

	// Verificar espacio (o stack existente de Karis con hueco) ANTES de destruir el ítem a desmantelar
	canFit := false
	if _, hasFree := h.findFreeInvenSlot(player.Char.ID); hasFree {
		canFit = true
	} else if kInfo, ok := h.itemStore.GetItemInfo(rewardItemID); ok && kInfo != nil && kInfo.MaxLot > 1 {
		if allIt, err := h.charRepo.GetCharacterItems(player.Char.ID); err == nil {
			for _, ex := range allIt {
				if ex != nil && ex.StorageType == 9 && ex.ItemID == rewardItemID && uint32(ex.Flags)+qty <= kInfo.MaxLot {
					canFit = true
					break
				}
			}
		}
	}
	if !canFit {
		sendAck(errDismantleFull)
		return
	}

	h.consumeItemUnits(player, it, 1)
	if _, added := h.addItemToInventory(player, rewardItemID, qty, nil); !added {
		sendAck(errDismantleFull)
		return
	}
	sendAck(errDismantleSuccess)

	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueTypeD(1, player.Char.ID, it.ItemKey, int(rewardItemID), int(qty))
	}
}

func (h *Handler) handleItemMixItemReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	subSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	leftSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	rightSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	sendAck := func(code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_MIX_ITEM_ACK)
		ack.WriteUint16(code)
		_ = client.SendPacket(ack)
	}

	// 0x005215DB..0x0052160C: estado/lock inválido retorna silenciosamente sin ACK
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		return
	}

	// 0x00521612..0x00521765: subSlot es obligatorio y debe ser SingleData.GetValue("AddMixItem") -> 0x37C5
	if subSlot == 0xFF {
		sendAck(errMixBadSubItem)
		return
	}
	subIt := h.findItemAt(player.Char.ID, 9, int16(subSlot))
	if subIt == nil {
		sendAck(errMixBadSubItem)
		return
	}
	if addMixID, ok := h.getSingleDataValue("AddMixItem"); ok && subIt.ItemID != addMixID {
		sendAck(errMixBadSubItem)
		return
	}

	leftIt := h.findItemAt(player.Char.ID, 9, int16(leftSlot))
	rightIt := h.findItemAt(player.Char.ID, 9, int16(rightSlot))
	// 0x00521767..0x00521920: faltante left/right -> 0x37C6
	if leftIt == nil || rightIt == nil || h.itemStore == nil {
		sendAck(errMixInvalidRecipe)
		return
	}
	// 0x00521973..0x005219AC: leftSlot != rightSlot y left.ItemID == right.ItemID -> 0x37C4
	if leftSlot == rightSlot || leftIt.ItemID != rightIt.ItemID {
		sendAck(errMixMismatch)
		return
	}
	// 0x005219B1..0x00521A24: ambos ítems deben tener curLv >= SingleData.GetValue("MixMinUpgrade") -> 0x37C1
	if minUpg, ok := h.getSingleDataValue("MixMinUpgrade"); ok && minUpg > 0 {
		lOpts, _ := h.charRepo.GetItemOptions(leftIt.ItemKey)
		rOpts, _ := h.charRepo.GetItemOptions(rightIt.ItemKey)
		if lOpts[iotUpgradeGrade] < int64(minUpg) || rOpts[iotUpgradeGrade] < int64(minUpg) {
			sendAck(errMixMinUpgrade)
			return
		}
	}

	leftInfo, ok := h.itemStore.GetItemInfo(leftIt.ItemID)
	if !ok || leftInfo == nil {
		sendAck(errMixInvalidRecipe)
		return
	}
	tbl := h.getSHN("ItemMix")
	if tbl == nil {
		sendAck(errMixInvalidRecipe)
		return
	}
	row := tbl.FindRow("Raw_ItemIDX", leftInfo.InxName)
	if row == nil {
		sendAck(errMixInvalidRecipe)
		return
	}
	mixIdx := strings.TrimSpace(row.GetString("Mix_ItemIDX"))
	mixInfo, ok := h.itemStore.GetItemInfoByName(mixIdx)
	if !ok || mixInfo == nil {
		sendAck(errMixInvalidRecipe)
		return
	}
	// 0x00521A99..0x00521B6B: requiere slot libre incondicionalmente -> 0x37C7
	if _, hasSpace := h.findFreeInvenSlot(player.Char.ID); !hasSpace {
		sendAck(errMixFull)
		return
	}

	h.consumeItemUnits(player, subIt, 1)
	h.consumeItemUnits(player, leftIt, 1)
	h.consumeItemUnits(player, rightIt, 1)
	// 0x00521BDD..0x00521D98: inicializa opciones aleatorias (rot_FillOption)
	rolledOpts := h.RollItemRandomOptions(mixInfo.InxName)
	created, ok := h.addItemToInventory(player, mixInfo.ID, 1, rolledOpts)
	if !ok {
		sendAck(errMixFull)
		return
	}
	sendAck(errMixSuccess)

	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueTypeD(2, player.Char.ID, created.ItemKey, int(mixInfo.ID), 1)
	}
}

func (h *Handler) handleActProduceCastReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	prodID, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	sendFail := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_PRODUCE_CAST_FAIL_ACK)
		ack.WriteUint16(prodID)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	if player.State == 3 || player.ActiveTrade != nil || player.ActiveBooth != nil || !CanMapProduce(player.CurrentMap) {
		sendFail(errProduceBadState)
		return
	}

	tbl := h.getSHN("Produce")
	if tbl == nil || h.itemStore == nil {
		sendFail(errProduceFail)
		return
	}
	row := tbl.FindRowInt("ProductID", int64(prodID))
	if row == nil {
		sendFail(errProduceInvalidRecipe)
		return
	}

	// Validar NeededMasteryType / NeededMasteryGain (Produce.shn) cuando el jugador tiene mastery inicializada o requisito > 0
	needMasteryType := uint32(row.GetInt("NeededMasteryType"))
	needMasteryGain := uint32(row.GetInt("NeededMasteryGain"))
	if needMasteryGain > 0 && player.ProduceMastery != nil {
		if player.ProduceMastery[needMasteryType] < needMasteryGain {
			sendFail(errProduceBadState)
			return
		}
	}

	// Validar y acumular materiales Raw0..Raw7 con Quantity0..Quantity7 a través de MÚLTIPLES stacks en Box 9
	items, _ := h.charRepo.GetCharacterItems(player.Char.ID)
	type matNeed struct {
		it  *database.Item
		qty uint32
	}
	var toConsume []matNeed
	reservedByKey := make(map[int64]uint32)
	for i := 0; i < 8; i++ {
		rawName := strings.TrimSpace(row.GetString(fmt.Sprintf("Raw%d", i)))
		qInt := row.GetInt(fmt.Sprintf("Quantity%d", i))
		if qInt <= 0 || rawName == "" || rawName == "-" {
			continue
		}
		need := uint32(qInt)
		rawInfo, rOk := h.itemStore.GetItemInfoByName(rawName)
		if !rOk || rawInfo == nil {
			sendFail(errProduceNoMat)
			return
		}
		var gathered uint32
		for _, it := range items {
			if it == nil || it.StorageType != 9 || it.ItemID != rawInfo.ID {
				continue
			}
			cur := uint32(it.Flags)
			if cur == 0 {
				cur = 1
			}
			used := reservedByKey[it.ItemKey]
			if cur <= used {
				continue
			}
			avail := cur - used
			take := need - gathered
			if take > avail {
				take = avail
			}
			reservedByKey[it.ItemKey] += take
			toConsume = append(toConsume, matNeed{it: it, qty: take})
			gathered += take
			if gathered >= need {
				break
			}
		}
		if gathered < need {
			sendFail(errProduceNoMat)
			return
		}
	}

	prodIdx := strings.TrimSpace(row.GetString("Product"))
	prodInfo, ok := h.itemStore.GetItemInfoByName(prodIdx)
	if !ok || prodInfo == nil {
		sendFail(errProduceInvalidRecipe)
		return
	}
	prodLot := uint32(row.GetInt("Lot"))
	if prodLot == 0 {
		prodLot = 1
	}
	if _, hasSpace := h.findFreeInvenSlot(player.Char.ID); !hasSpace {
		sendFail(errProduceFull)
		return
	}

	// Produce.shn no define columna CastTime; tiempo estándar oficial 2000ms (o SingleData)
	castMs := 2000
	if v, ok := h.getSingleDataValue("ProduceCastTime"); ok && v > 0 {
		castMs = int(v)
	}
	mats := make([]ProduceMaterialReq, 0, len(toConsume))
	for _, c := range toConsume {
		mats = append(mats, ProduceMaterialReq{
			ItemKey: c.it.ItemKey,
			Slot:    c.it.Storage,
			Qty:     c.qty,
		})
	}
	now := time.Now()
	player.ActiveProduce = &ProduceSession{
		ProductID:    prodID,
		ResultItemID: prodInfo.ID,
		ResultLot:    prodLot,
		MasteryType:  uint32(row.GetInt("MasteryType")),
		MasteryGain:  uint32(row.GetInt("MasteryGain")),
		StartedAt:    now,
		CompleteAt:   now.Add(time.Duration(castMs) * time.Millisecond),
		CastMillis:   castMs,
		StartX:       player.Char.XPos,
		StartY:       player.Char.YPos,
		Materials:    mats,
	}
	suc := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_PRODUCE_CAST_SUC_ACK)
	suc.WriteUint16(prodID)
	suc.WriteUint16(errProduceSuccess)
	_ = client.SendPacket(suc)
}

// tickActiveProduce completa un crafteo diferido al vencer CastMillis o lo cancela si el jugador se mueve/muere.
func (h *Handler) tickActiveProduce(player *ZonePlayer, now time.Time) {
	if h == nil || player == nil || player.ActiveProduce == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	sess := player.ActiveProduce
	if player.State == 3 || player.Char.XPos != sess.StartX || player.Char.YPos != sess.StartY {
		player.ActiveProduce = nil
		if player.CurrentMap != nil {
			abortCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_PRODUCE_CASTABORT_CMD)
			abortCmd.WriteUint16(player.MapObjectID)
			player.CurrentMap.Broadcast(abortCmd, 0)
		}
		return
	}
	if now.Before(sess.CompleteAt) {
		return
	}
	player.ActiveProduce = nil

	sendFail := func(code uint16) {
		if player.Client == nil {
			return
		}
		fail := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_PRODUCE_CAST_FAIL_ACK)
		fail.WriteUint16(sess.ProductID)
		fail.WriteUint16(code)
		_ = player.Client.SendPacket(fail)
	}

	// Revalidar materiales antes de consumir
	var resolved []*database.Item
	for _, m := range sess.Materials {
		it := h.findItemAt(player.Char.ID, 9, m.Slot)
		if it == nil || it.ItemKey != m.ItemKey || uint32(it.Flags) < m.Qty {
			sendFail(errProduceNoMat)
			return
		}
		resolved = append(resolved, it)
	}
	if _, hasSpace := h.findFreeInvenSlot(player.Char.ID); !hasSpace {
		sendFail(errProduceFull)
		return
	}

	for i, m := range sess.Materials {
		h.consumeItemUnits(player, resolved[i], m.Qty)
	}
	created, ok := h.addItemToInventory(player, sess.ResultItemID, sess.ResultLot, nil)
	if !ok {
		sendFail(errProduceFull)
		return
	}

	// Otorgar MasteryGain de Produce.shn escalado por ChargedBonuses.CraftExpRatePermille (ExpertKnowhow enum 25)
	if sess.MasteryGain > 0 {
		gain := sess.MasteryGain
		if player.ChargedBonuses.CraftExpRatePermille != 0 {
			scaled := (int(gain) * (1000 + player.ChargedBonuses.CraftExpRatePermille)) / 1000
			if scaled > 0 {
				gain = uint32(scaled)
			}
		}
		if player.ProduceMastery == nil {
			player.ProduceMastery = make(map[uint32]uint32)
		}
		player.ProduceMastery[sess.MasteryType] += gain
	}

	if player.Client != nil {
		makeCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_PRODUCE_MAKE_CMD)
		makeCmd.WriteUint16(sess.ResultItemID)
		makeCmd.WriteUint16(errProduceSuccess)
		_ = player.Client.SendPacket(makeCmd)
	}
	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueTypeD(3, player.Char.ID, created.ItemKey, int(sess.ResultItemID), int(sess.ResultLot))
	}
}

func (h *Handler) handleActProduceCastAbortCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	player.ActiveProduce = nil
	if player.CurrentMap != nil {
		abortCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_PRODUCE_CASTABORT_CMD)
		abortCmd.WriteUint16(player.MapObjectID)
		player.CurrentMap.Broadcast(abortCmd, 0)
	}
}
