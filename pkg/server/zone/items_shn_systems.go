package zone

import (
	"math/rand"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
)

// ActiveSetEffect representa un efecto de set activo por cantidad de piezas equipadas (SetItem.shn + SetItemEffect.shn).
type ActiveSetEffect struct {
	SetIndex   string
	Pieces     int
	EffectName string
	SkillGroup string
	Argument   uint32
}

// WeaponAttribInfo modela una fila de WeaponAttrib.shn.
type WeaponAttribInfo struct {
	WeaponType       uint8
	UsableDegree     uint16
	IsUsableInMoving bool
	HitRate          uint16
}

// applyGradeItemOptions suma los stats innatos de GradeItemOption.shn (STR, CON, DEX, INT, MEN) de un ítem equipado.
func (h *Handler) applyGradeItemOptions(player *ZonePlayer, info *item.ItemInfo) {
	if h == nil || player == nil || info == nil || info.InxName == "" {
		return
	}
	tbl := h.getSHN("GradeItemOption")
	if tbl == nil {
		return
	}
	row := tbl.FindRow("ItemIndex", info.InxName)
	if row == nil {
		return
	}
	if v := row.GetInt("STR"); v > 0 {
		player.EquipStr += uint32(v)
	}
	if v := row.GetInt("CON"); v > 0 {
		player.EquipEnd += uint32(v)
	}
	if v := row.GetInt("DEX"); v > 0 {
		player.EquipDex += uint32(v)
	}
	if v := row.GetInt("INT"); v > 0 {
		player.EquipInt += uint32(v)
	}
	if v := row.GetInt("MEN"); v > 0 {
		player.EquipSpr += uint32(v)
	}
}

// applyAccAndBraceletUpgradeBonus aplica bonos de mejora (+1..+12) desde AccUpGradeInfo.shn y BRAccUpgradeInfo.shn.
func (h *Handler) applyAccAndBraceletUpgradeBonus(player *ZonePlayer, info *item.ItemInfo, upgradeLv uint8) {
	if h == nil || player == nil || info == nil || upgradeLv == 0 {
		return
	}
	// Brazaletes (Class 38) -> BRAccUpgradeInfo.shn
	if info.Class == 38 {
		if tbl := h.getSHN("BRAccUpgradeInfo"); tbl != nil {
			if row := tbl.FindRow("InxName", info.InxName); row != nil {
				factor := float64(row.GetInt("UpFactor"))
				if factor <= 0 {
					factor = 1.0
				}
				bonus := uint32(float64(upgradeLv) * factor)
				if bonus == 0 {
					bonus = uint32(upgradeLv)
				}
				player.EquipMinWC += bonus
				player.EquipMaxWC += bonus
				player.EquipAC += bonus
				return
			}
		}
	}
	// Accesorios (Class 4: Amulet / Ring / Earring) -> AccUpGradeInfo.shn
	if info.Class == 4 {
		if tbl := h.getSHN("AccUpGradeInfo"); tbl != nil && len(tbl.Rows) > 0 {
			// AccUpGradeInfo indexa por grupo/tier; aplicar escalado proporcional al nivel de upgrade
			factor := 1.0
			for i := range tbl.Rows {
				r := &tbl.Rows[i]
				if r.GetUint16("ID") == info.ID || strings.EqualFold(strings.TrimSpace(r.GetString("InxName")), info.InxName) {
					if f := float64(r.GetInt("UpFactor")); f > 0 {
						factor = f
					}
					break
				}
			}
			bonus := uint32(float64(upgradeLv) * factor)
			if bonus == 0 {
				bonus = uint32(upgradeLv)
			}
			player.EquipAC += bonus
			player.EquipMR += bonus
		}
	}
}

// evaluateEquippedSetEffects calcula los sets activos (SetItem.shn + SetItemEffect.shn) sobre Box 8
// y aplica sus bonos de stats al jugador.
func (h *Handler) evaluateEquippedSetEffects(player *ZonePlayer, equipped []*database.Item) []ActiveSetEffect {
	if h == nil || player == nil || h.itemStore == nil {
		return nil
	}
	setTbl := h.getSHN("SetItem")
	effTbl := h.getSHN("SetItemEffect")
	if setTbl == nil || effTbl == nil {
		return nil
	}

	// Contar piezas equipadas por prefijo/SetItem Index en ItemInfoServer.shn o SetItem.shn
	setCounts := make(map[string]int)
	srvTbl := h.getSHN("ItemInfoServer")
	for _, it := range equipped {
		if it == nil || it.StorageType != 8 {
			continue
		}
		info, ok := h.itemStore.GetItemInfo(it.ItemID)
		if !ok || info == nil || info.InxName == "" {
			continue
		}
		setName := ""
		if srvTbl != nil {
			if row := srvTbl.FindRow("InxName", info.InxName); row != nil {
				if s := strings.TrimSpace(row.GetString("SetItemName")); s != "" && s != "-" {
					setName = s
				}
			}
		}
		if setName != "" {
			setCounts[setName]++
		}
	}
	if len(setCounts) == 0 {
		return nil
	}

	var active []ActiveSetEffect
	var groupBonuses map[uint32]map[uint32]int
	var skillCat *SkillCatalog
	if h.dataStore != nil {
		skillCat = h.dataStore.SkillCatalog
	}
	for i := range setTbl.Rows {
		r := &setTbl.Rows[i]
		idx := strings.TrimSpace(r.GetString("Index"))
		need := int(r.GetUint32("Piece"))
		if idx == "" || need <= 0 || setCounts[idx] < need {
			continue
		}
		effName := strings.TrimSpace(r.GetString("Effect"))
		if effName == "" {
			continue
		}
		ae := ActiveSetEffect{SetIndex: idx, Pieces: need, EffectName: effName}
		if er := effTbl.FindRow("Effect", effName); er != nil {
			ae.SkillGroup = strings.TrimSpace(er.GetString("SkillGroup"))
			ae.Argument = er.GetUint32("Argument")
			seType := er.GetUint32("Index")
			if ae.SkillGroup != "" && ae.SkillGroup != "-" && ae.Argument > 0 && skillCat != nil {
				// En SetItemEffect.shn Argument viene en escala base 1000 (ej. 1200 = +200 permille, 800 = -200 permille)
				delta := int(ae.Argument) - 1000
				if seType == SEIT_COOLTIME_RATE_DECREASE || seType == SEIT_USESP_RATE_DECREASE {
					if delta < 0 {
						delta = -delta
					}
				}
				if delta != 0 {
					prefix := strings.ToLower(ae.SkillGroup)
					seenGroup := make(map[uint32]bool)
					for skInx, grpIDs := range skillCat.ActiveSkillGroupsByInx {
						if !strings.HasPrefix(skInx, prefix) {
							continue
						}
						for _, gID := range grpIDs {
							if gID == 0 || seenGroup[gID] {
								continue
							}
							seenGroup[gID] = true
							if groupBonuses == nil {
								groupBonuses = make(map[uint32]map[uint32]int)
							}
							if groupBonuses[gID] == nil {
								groupBonuses[gID] = make(map[uint32]int)
							}
							groupBonuses[gID][seType] += delta
						}
					}
				}
			}
		}
		active = append(active, ae)
	}
	player.SkillGroupBonuses = groupBonuses
	return active
}

// lookupWeaponAttrib consulta WeaponAttrib.shn por WeaponType.
func (h *Handler) lookupWeaponAttrib(weaponType uint8) (WeaponAttribInfo, bool) {
	var out WeaponAttribInfo
	if h == nil {
		return out, false
	}
	tbl := h.getSHN("WeaponAttrib")
	if tbl == nil {
		return out, false
	}
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		if r.GetByte("WeaponType") == weaponType {
			return WeaponAttribInfo{
				WeaponType:       weaponType,
				UsableDegree:     r.GetUint16("UsableDegree"),
				IsUsableInMoving: r.GetByte("IsUsableInMoving") != 0,
				HitRate:          r.GetUint16("HitRate"),
			}, true
		}
	}
	return out, false
}

// rollEnchantSocketSuccess consulta EnchantSocketRate.shn por (grade, existingSockets) y tira el RNG de éxito (0..100).
func (h *Handler) rollEnchantSocketSuccess(grade uint8, existingSockets int) bool {
	if h == nil {
		return true
	}
	tbl := h.getSHN("EnchantSocketRate")
	if tbl == nil || len(tbl.Rows) == 0 {
		return true
	}
	gradeIdx := int(grade)
	if gradeIdx > 0 {
		gradeIdx--
	}
	var matchedRow = -1
	for i := range tbl.Rows {
		if int(tbl.Rows[i].GetByte("ItemGradeType")) == gradeIdx {
			matchedRow = i
			break
		}
	}
	if matchedRow < 0 {
		return true
	}
	col := "Socket1"
	switch existingSockets {
	case 0:
		col = "Socket0"
	case 1:
		col = "Socket1"
	default:
		col = "Socket2"
	}
	rate := int(tbl.Rows[matchedRow].GetUint16(col))
	if rate <= 0 || rate >= 100 {
		return true
	}
	return rand.Intn(100) < rate
}

// isChargedBuffDeletable valida contra ChargedDeletableBuff.shn si el buff pago puede ser borrado manualmente (0x112E).
func (h *Handler) isChargedBuffDeletable(buffHandle uint16) bool {
	if h == nil || buffHandle == 0 {
		return false
	}
	delTbl := h.getSHN("ChargedDeletableBuff")
	ceTbl := h.getSHN("ChargedEffect")
	if delTbl == nil || ceTbl == nil || len(delTbl.Rows) == 0 {
		return true // sin tablas cargadas en tests aislados
	}
	itemInx := ""
	for i := range ceTbl.Rows {
		if ceTbl.Rows[i].GetUint16("Handle") == buffHandle {
			itemInx = strings.TrimSpace(ceTbl.Rows[i].GetString("ItemID"))
			break
		}
	}
	if itemInx == "" {
		return false
	}
	return delTbl.FindRow("CDI_IDX", itemInx) != nil
}

// openItemPackage implementa UseItemItemPackage usando ItemPackage.shn (ItemID -> Content x Number).
func (h *Handler) openItemPackage(player *ZonePlayer, itemInx string) bool {
	if h == nil || player == nil || itemInx == "" || h.itemStore == nil {
		return false
	}
	tbl := h.getSHN("ItemPackage")
	if tbl == nil {
		return false
	}
	delivered := false
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		if !strings.EqualFold(strings.TrimSpace(r.GetString("ItemID")), itemInx) {
			continue
		}
		contentInx := strings.TrimSpace(r.GetString("Content"))
		num := r.GetUint32("Number")
		if num == 0 {
			num = 1
		}
		if cInfo, ok := h.itemStore.GetItemInfoByName(contentInx); ok && cInfo != nil {
			if _, ok := h.addItemToInventory(player, cInfo.ID, num, nil); ok {
				delivered = true
			}
		}
	}
	return delivered
}

// shouldLogItemDrop consulta ItemDropLog.shn para determinar si el drop de `itemID` debe auditarse en GameLog.
func (h *Handler) shouldLogItemDrop(itemID uint16) bool {
	if h == nil || itemID == 0 {
		return false
	}
	tbl := h.getSHN("ItemDropLog")
	if tbl == nil {
		return false
	}
	for i := range tbl.Rows {
		if uint16(tbl.Rows[i].GetUint32("ItemID")) == itemID {
			return true
		}
	}
	return false
}

// isEventOrKQTransientItem devuelve true si el ítem está en ItemInvenDel.shn o es un ítem temporal de evento/KQ
// (prefijo KQ_ / Class 33 minas / Class 34 proyectiles de evento) que debe limpiarse al cambiar de mapa o salir de KQ/logout.
func (h *Handler) isEventOrKQTransientItem(info *item.ItemInfo) bool {
	if h == nil || info == nil || info.InxName == "" {
		return false
	}
	if tbl := h.getSHN("ItemInvenDel"); tbl != nil {
		if tbl.FindRow("InxName", info.InxName) != nil {
			return true
		}
	}
	if info.Class == 33 || info.Class == 34 {
		return true
	}
	upper := strings.ToUpper(info.InxName)
	if strings.HasPrefix(upper, "KQ_") && info.Class != 15 {
		return true
	}
	return false
}

// cleanupEventAndKQItems barre Box 9 (Inven) y elimina ítems listados en ItemInvenDel.shn
// o ítems transitorios de eventos/KQ al cambiar de mapa o desconectarse.
func (h *Handler) cleanupEventAndKQItems(player *ZonePlayer) int {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil || h.itemStore == nil {
		return 0
	}
	items, err := h.charRepo.GetCharacterItems(player.Char.ID)
	if err != nil || len(items) == 0 {
		return 0
	}
	removed := 0
	for _, it := range items {
		if it == nil || it.StorageType != 9 {
			continue
		}
		info, ok := h.itemStore.GetItemInfo(it.ItemID)
		if !ok || info == nil {
			continue
		}
		if !h.isEventOrKQTransientItem(info) {
			continue
		}
		_ = h.charRepo.DeleteItem(it.ItemKey)
		if player.Client != nil {
			h.sendCellChangeFull(player.Client, 9, it.Storage, nil, 0xFFFF)
		}
		removed++
	}
	return removed
}
