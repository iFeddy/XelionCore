package zone

import (
	"math/rand"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
)

// ActiveSetEffect representa un efecto de set activo por cantidad de piezas equipadas
// (SetItem.shn + SetItemEffect.shn y SetEffect.shn).
type ActiveSetEffect struct {
	SetIndex     string
	Pieces       int
	EffectName   string
	SkillGroup   string
	Argument     uint32
	ItemActionID uint32 // SetEffect.shn ItemActionID (>0 si proviene de SetEffect.shn)
}

// WeaponAttribInfo modela una fila completa de WeaponAttrib.shn (UsableDegree, IsUsableInMoving, HitRate[0..2]).
type WeaponAttribInfo struct {
	WeaponType       uint8
	UsableDegree     uint16
	IsUsableInMoving bool
	HitRate          uint16    // HitRates[0]
	HitRates         [3]uint16 // 3 tiempos de golpe en permille de AtkSpeed (cols 3, 4, 5)
}

// HitCount retorna la cantidad de golpes configurados en HitRate[0..2] (1 en armas estándar, 3 en Claw/DualSword).
func (w WeaponAttribInfo) HitCount() int {
	cnt := 0
	for _, r := range w.HitRates {
		if r > 0 {
			cnt++
		}
	}
	if cnt == 0 {
		return 1
	}
	return cnt
}

// applyGradeItemOptions aplica las 15 columnas de GradeItemOption.shn de un ítem equipado.
func (h *Handler) applyGradeItemOptions(player *ZonePlayer, info *item.ItemInfo) {
	if h == nil || player == nil || info == nil {
		return
	}
	player.applyGradeItemOptionsToPlayer(h.dataStore, info)
}

// applyAccAndBraceletUpgradeBonus aplica bonos de mejora desde BRAccUpgradeInfo.shn para Class 38 (Bracelet).
// Nota: para accesorios Class 4 (Amulet/Ring), sus bonos de upgrade viven en AccUpgradeOptions (iotAccUpgOptBase)
// generados por applyAccUpgradeOptionRoll (AccUpGradeInfo.shn) durante la mejora y sumados en so_RecalcEquipParam.
func (h *Handler) applyAccAndBraceletUpgradeBonus(player *ZonePlayer, info *item.ItemInfo, upgradeLv uint8) {
	if h == nil || player == nil || info == nil {
		return
	}
	if info.Class == 38 {
		player.applyBRAccUpgradeInfoBonus(h.dataStore, info.BasicUpInx, upgradeLv)
	}
}

// evaluateEquippedSetEffects calcula los sets activos sobre Box 8 (saltando Vanity 31..44)
// leyendo ItemInfo.SetItemIndex y evaluando TANTO SetItem.shn+SetItemEffect.shn COMO SetEffect.shn (1,417 filas).
func (h *Handler) evaluateEquippedSetEffects(player *ZonePlayer, equipped []*database.Item) []ActiveSetEffect {
	if h == nil || player == nil || h.itemStore == nil {
		return nil
	}

	// Contar piezas equipadas por ItemInfo.SetItemIndex (columna oficial de ItemInfo.shn)
	setCounts := make(map[string]int)
	for _, it := range equipped {
		if it == nil || (it.StorageType != 8 && it.StorageType != 0) || IsVanitySlot(byte(it.Storage)) {
			continue
		}
		info, ok := h.itemStore.GetItemInfo(it.ItemID)
		if !ok || info == nil {
			continue
		}
		setName := strings.TrimSpace(info.SetItemIndex)
		if setName != "" && setName != "-" {
			setCounts[strings.ToLower(setName)]++
		}
	}
	if len(setCounts) == 0 {
		player.SkillGroupBonuses = nil
		return nil
	}

	var active []ActiveSetEffect
	var groupBonuses map[uint32]map[uint32]int
	var skillCat *SkillCatalog
	if h.dataStore != nil {
		skillCat = h.dataStore.SkillCatalog
	}

	// 1. SetItem.shn + SetItemEffect.shn (bonificadores de skill groups: daño, cooldown, SP, keep time)
	if setTbl, effTbl := h.getSHN("SetItem"), h.getSHN("SetItemEffect"); setTbl != nil && effTbl != nil {
		for i := range setTbl.Rows {
			r := &setTbl.Rows[i]
			idx := strings.TrimSpace(r.GetString("Index"))
			need := int(r.GetByte("Piece"))
			if idx == "" || need <= 0 || setCounts[strings.ToLower(idx)] < need {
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
	}

	// 2. SetEffect.shn (1,417 filas: SetItemIndex, Count -> ItemActionID)
	if seTbl := h.getSHN("SetEffect"); seTbl != nil {
		for i := range seTbl.Rows {
			r := &seTbl.Rows[i]
			idx := strings.TrimSpace(r.GetString("SetItemIndex"))
			need := int(r.GetByte("Count"))
			aid := uint32(r.GetUint16("ItemActionID"))
			if idx == "" || need <= 0 || aid == 0 || setCounts[strings.ToLower(idx)] < need {
				continue
			}
			active = append(active, ActiveSetEffect{
				SetIndex:     idx,
				Pieces:       need,
				ItemActionID: aid,
			})
		}
	}

	player.SkillGroupBonuses = groupBonuses
	return active
}

// lookupWeaponAttrib consulta WeaponAttrib.shn por WeaponType (incluyendo las 3 columnas posicionales HitRate[0..2]).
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
			h0 := r.GetUint16At(3)
			if h0 == 0 {
				h0 = r.GetUint16("HitRate")
			}
			h1 := r.GetUint16At(4)
			h2 := r.GetUint16At(5)
			return WeaponAttribInfo{
				WeaponType:       weaponType,
				UsableDegree:     r.GetUint16("UsableDegree"),
				IsUsableInMoving: r.GetByte("IsUsableInMoving") != 0,
				HitRate:          h0,
				HitRates:         [3]uint16{h0, h1, h2},
			}, true
		}
	}
	return out, false
}

// rollWeaponMaxSockets implementa EnchantSocketRateDataChild::iod_GetSocketCount (XelZone.exe @ 0x005C7FD0):
// sortea los sockets iniciales (0, 1 o 2) de un arma según la distribución ponderada (Socket0, Socket1, Socket2)
// de EnchantSocketRate.shn indexada por ItemInfo.ItemGradeType.
func (h *Handler) rollWeaponMaxSockets(itemGradeType uint8) uint8 {
	if h == nil {
		return 0
	}
	tbl := h.getSHN("EnchantSocketRate")
	if tbl == nil || len(tbl.Rows) == 0 {
		return 0
	}
	var matchedRow = -1
	for i := range tbl.Rows {
		if tbl.Rows[i].GetByte("ItemGradeType") == itemGradeType {
			matchedRow = i
			break
		}
	}
	if matchedRow < 0 {
		return 0
	}
	r := &tbl.Rows[matchedRow]
	s0 := int(r.GetUint16("Socket0"))
	s1 := int(r.GetUint16("Socket1"))
	s2 := int(r.GetUint16("Socket2"))
	total := s0 + s1 + s2
	if total <= 0 {
		return 0
	}
	roll := rand.Intn(total)
	if roll < s0 {
		return 0
	}
	if roll < s0+s1 {
		return 1
	}
	return 2
}

// rollEnchantSocketSuccess consulta EnchantSocketRate.shn por (itemGradeType, socketSlot) y tira el RNG de éxito (0..100).
// Un rate <= 0 devuelve estrictamente false (nunca se convierte en 100%).
func (h *Handler) rollEnchantSocketSuccess(itemGradeType uint8, socketSlot int) bool {
	if h == nil {
		return false
	}
	tbl := h.getSHN("EnchantSocketRate")
	if tbl == nil || len(tbl.Rows) == 0 {
		return true
	}
	var matchedRow = -1
	for i := range tbl.Rows {
		if tbl.Rows[i].GetByte("ItemGradeType") == itemGradeType {
			matchedRow = i
			break
		}
	}
	if matchedRow < 0 {
		return false
	}
	col := "Socket1"
	switch socketSlot {
	case 0:
		col = "Socket0"
	case 1:
		col = "Socket1"
	default:
		col = "Socket2"
	}
	rate := int(tbl.Rows[matchedRow].GetUint16(col))
	if rate <= 0 {
		return false
	}
	if rate >= 100 {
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
		if row := tbl.FindRow("InxName", info.InxName); row != nil {
			if cond := row.GetInt("DelCondition"); cond == 0 || cond == 1 {
				return true
			}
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
