package zone

import (
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
)

// MapInfoEntry representa una fila oficial de MapInfo.shn (sizeof = 76 / 0x4C en re/pdo/Zone.pdb).
// Offsets oficiales:
//
//	+0x00 ID (uint16)
//	+0x02 MapName (char[12])
//	+0x0E Name (char[32])
//	+0x2E IsWMLink (uint32)
//	+0x32 RegenX (int32)
//	+0x36 RegenY (int32)
//	+0x3A KingdomMap (uint8)
//	+0x3B MapFolderName (char[12])
//	+0x47 InSide (uint8)
//	+0x48 Sight (uint32, rango oficial 1600..10000)
type MapInfoEntry struct {
	ID            uint16
	MapName       string
	Name          string
	IsWMLink      uint32
	RegenX        int32
	RegenY        int32
	KingdomMap    byte
	MapFolderName string
	InSide        byte
	Sight         uint32
}

// MapInfoCatalog indexa O(1) las 228 filas oficiales de MapInfo.shn por MapName (case-insensitive) e ID.
type MapInfoCatalog struct {
	byName map[string]*MapInfoEntry
	byID   map[uint16]*MapInfoEntry
	all    []*MapInfoEntry
}

// BuildMapInfoCatalog construye el catálogo estructurado O(1) a partir de MapInfo.shn.
func BuildMapInfoCatalog(tbl *shn.File) *MapInfoCatalog {
	cat := &MapInfoCatalog{
		byName: make(map[string]*MapInfoEntry),
		byID:   make(map[uint16]*MapInfoEntry),
	}
	if tbl == nil {
		return cat
	}
	cat.all = make([]*MapInfoEntry, 0, len(tbl.Rows))
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		mapName := strings.TrimSpace(r.GetString("MapName"))
		if mapName == "" {
			continue
		}
		folder := strings.TrimSpace(r.GetString("MapFolderName"))
		if folder == "" {
			folder = mapName
		}
		sight := uint32(r.GetInt("Sight"))
		if sight < DefaultMinSight {
			sight = DefaultMinSight
		}
		entry := &MapInfoEntry{
			ID:            uint16(r.GetInt("ID")),
			MapName:       mapName,
			Name:          strings.TrimSpace(r.GetString("Name")),
			IsWMLink:      r.GetUint32("IsWMLink"),
			RegenX:        int32(r.GetInt("RegenX")),
			RegenY:        int32(r.GetInt("RegenY")),
			KingdomMap:    byte(r.GetInt("KingdomMap")),
			MapFolderName: folder,
			InSide:        byte(r.GetInt("InSide")),
			Sight:         sight,
		}
		cat.byName[strings.ToLower(mapName)] = entry
		cat.byID[entry.ID] = entry
		cat.all = append(cat.all, entry)
	}
	return cat
}

// GetByName devuelve la entrada oficial de MapInfo.shn para mapName (case-insensitive) en O(1).
func (c *MapInfoCatalog) GetByName(mapName string) (*MapInfoEntry, bool) {
	if c == nil {
		return nil, false
	}
	k := strings.ToLower(strings.TrimSpace(mapName))
	if k == "" {
		return nil, false
	}
	e, ok := c.byName[k]
	return e, ok
}

// GetByID devuelve la entrada oficial de MapInfo.shn por ID numérico de cliente en O(1).
func (c *MapInfoCatalog) GetByID(id uint16) (*MapInfoEntry, bool) {
	if c == nil {
		return nil, false
	}
	e, ok := c.byID[id]
	return e, ok
}

// ResolveFolderName retorna MapFolderName oficial para cargar BlockInfo (.shbd/.shab/.sbi/.aid),
// replicando FieldMap::fm_Init (0x00464D50) -> MapBlockInformationBox::mbib_Load (0x0049E940).
func (c *MapInfoCatalog) ResolveFolderName(mapName string) string {
	trimmed := strings.TrimSpace(mapName)
	if c != nil && trimmed != "" {
		if e, ok := c.byName[strings.ToLower(trimmed)]; ok && e.MapFolderName != "" {
			return e.MapFolderName
		}
	}
	return trimmed
}

// Count retorna la cantidad total de mapas indexados desde MapInfo.shn.
func (c *MapInfoCatalog) Count() int {
	if c == nil {
		return 0
	}
	return len(c.all)
}

// All retorna una copia de todas las entradas de MapInfo.shn.
func (c *MapInfoCatalog) All() []*MapInfoEntry {
	if c == nil || len(c.all) == 0 {
		return nil
	}
	res := make([]*MapInfoEntry, len(c.all))
	copy(res, c.all)
	return res
}
