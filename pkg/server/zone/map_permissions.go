package zone

import (
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/field"
)

// WingLocation almacena un destino guardado por slot en PROTO_NC_MAP_WING_SAVE_REQ (0x1814).
type WingLocation struct {
	MapID string
	X     int
	Y     int
}

func mapFieldEntry(zMap *ZoneMap) *field.FieldEntry {
	if zMap == nil {
		return nil
	}
	return zMap.FieldEntry
}

// Los 12 permisos oficiales de FieldOption::FieldAttr (+0x9B..+0xA6 en Zone.pdb)
// y los flags de teletransporte (+0x6B LinkIn, +0x6C LinkOut, +0x6D SystemMap).

func CanMapRestart(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.CanRestart
	}
	return true
}

func CanMapTrade(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.CanTrade
	}
	return true
}

func CanMapMiniHouse(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.CanMiniHouse
	}
	return true
}

func CanMapItem(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.CanItem
	}
	return true
}

// CanMapDrop valida si el mapa permite tirar ítems al suelo (Zone.exe sp_NC_ITEM_DROP_REQ @ 0x0052A016 -> 0x030E).
func CanMapDrop(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		if fe.IsMiniHouse() || !fe.Permissions.CanItem {
			return false
		}
	}
	return true
}

func CanMapSkill(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.CanSkill
	}
	return true
}

func CanMapChat(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.Chat
	}
	return true
}

func CanMapShout(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.Shout
	}
	return true
}

func CanMapBooth(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.CanBooth
	}
	return true
}

func CanMapProduce(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.CanProduce
	}
	return true
}

func CanMapRide(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.CanRide
	}
	return true
}

func CanMapStone(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.CanStone
	}
	return true
}

func CanMapParty(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Permissions.CanParty
	}
	return true
}

func CanMapLinkIn(fe *field.FieldEntry) bool {
	if fe != nil {
		return fe.Teleport.LinkIn
	}
	return true
}

func CanMapLinkOut(zMap *ZoneMap) bool {
	if fe := mapFieldEntry(zMap); fe != nil {
		return fe.Teleport.LinkOut
	}
	return true
}

// CanMapWingSave valida si un jugador puede guardar coordenadas de Wing en el mapa actual
// (Zone.exe sp_NC_MAP_WING_SAVE_REQ @ 0x00589C80): requiere LinkIn && LinkOut && !SystemMap && !IsInstance.
func CanMapWingSave(zMap *ZoneMap) bool {
	if zMap == nil {
		return false
	}
	if zMap.IsInstance {
		return false
	}
	if fe := mapFieldEntry(zMap); fe != nil {
		if !fe.Teleport.LinkIn || !fe.Teleport.LinkOut || fe.Teleport.SystemMap {
			return false
		}
		if fe.IsInstanceDungeon() || fe.IsKingdomQuest() || fe.IsMiniHouse() || fe.IsTutorial() {
			return false
		}
	}
	return true
}

// LookupFieldLvCondition consulta el rango oficial [LvFrom, LvTo] en FieldLvCondition.shn
// para (MapIndex, ModeIDLv). Si modeIDLv == 0, acepta la primera coincidencia (ModeIDLv == 1 por defecto).
func LookupFieldLvCondition(ds *DataStore, mapID string, modeIDLv uint32) (lvFrom, lvTo uint8, found bool) {
	if ds == nil {
		return 0, 255, false
	}
	tbl := ds.GetSHN("FieldLvCondition")
	if tbl == nil {
		return 0, 255, false
	}
	norm := strings.TrimSpace(mapID)
	if norm == "" {
		return 0, 255, false
	}
	var fallbackRowIdx = -1
	for i := range tbl.Rows {
		row := &tbl.Rows[i]
		if !strings.EqualFold(strings.TrimSpace(row.GetString("MapIndex")), norm) {
			continue
		}
		rowMode := uint32(row.GetInt("ModeIDLv"))
		if modeIDLv != 0 && rowMode == modeIDLv {
			from := uint8(row.GetInt("LvFrom"))
			to := uint8(row.GetInt("LvTo"))
			if to == 0 {
				to = 255
			}
			return from, to, true
		}
		if fallbackRowIdx == -1 {
			fallbackRowIdx = i
		}
	}
	if modeIDLv == 0 && fallbackRowIdx >= 0 {
		row := &tbl.Rows[fallbackRowIdx]
		from := uint8(row.GetInt("LvFrom"))
		to := uint8(row.GetInt("LvTo"))
		if to == 0 {
			to = 255
		}
		return from, to, true
	}
	return 0, 255, false
}
