package zone

import (
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/data/shn"
)

// ============================================================================
// Gather.shn — gt_Load (0x0046A660), sp_GatherCheck (0x0046AD70),
// ShineMob::so_mob_CanGathered (0x0046AF50)
// ============================================================================

// GatherType enum oficial de Zone.pdb (GatherInfo.Type, offset +0x22).
const (
	GatherTypeHerbing     uint32 = 0 // MobType 9 (HERB1.., MINE_ICE) y 21 (BH_Pumpkin, SnowBall_IR)
	GatherTypeMining      uint32 = 1 // MobType 8 (MINE1, KQ_Core01..04) y 22
	GatherTypeWoodCutting uint32 = 2 // MobType 10 (WOOD1..5)
)

// Códigos de error oficiales de recolección (Zone.exe sp_NC_ACT_GATHERSTART_REQ / sp_GatherComplete).
const (
	ErrGatherSuccess          uint16 = 0x0B01
	ErrGatherInvalidObject    uint16 = 0x0B02
	ErrGatherInvalidState     uint16 = 0x0B04
	ErrGatherAlreadyGathering uint16 = 0x0B05
	ErrGatherNotGathering     uint16 = 0x0B06
	ErrGatherNoTool           uint16 = 0x0B0C
)

// GatherEntry representa una fila oficial completa (174B) de data/Gather.shn (struct GatherInfo en Zone.pdb).
type GatherEntry struct {
	GatherID      uint16
	Index         string
	Type          uint32
	NeededTools   [3]string
	NeededToolIDs [3]uint16 // 0xFFFF si "-" o sin herramienta requerida
	EqipItemView  string
	AniNumber     uint32
	Gauge         uint32
}

// GatherCatalog indexa las filas oficiales de data/Gather.shn en memoria RAM.
type GatherCatalog struct {
	Entries []GatherEntry
	ByType  map[uint32][]GatherEntry
}

// BuildGatherCatalog carga todas las 9 columnas de Gather.shn y resuelve NeededTool0..2 a ItemID
// replicando gt_Load (re/XelZone.exe @ 0x0046A660).
func BuildGatherCatalog(tbl *shn.File, itemStore *item.Store) *GatherCatalog {
	cat := &GatherCatalog{
		ByType: make(map[uint32][]GatherEntry),
	}
	if tbl == nil {
		return cat
	}
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		tools := [3]string{
			strings.TrimSpace(r.GetString("NeededTool0")),
			strings.TrimSpace(r.GetString("NeededTool1")),
			strings.TrimSpace(r.GetString("NeededTool2")),
		}
		toolIDs := [3]uint16{0xFFFF, 0xFFFF, 0xFFFF}
		for slot, tName := range tools {
			if tName == "" || tName == "-" {
				continue
			}
			if itemStore != nil {
				if info, ok := itemStore.GetItemInfoByName(tName); ok && info != nil {
					toolIDs[slot] = info.ID
				}
			}
		}
		entry := GatherEntry{
			GatherID:      r.GetUint16("GatherID"),
			Index:         strings.TrimSpace(r.GetString("Index")),
			Type:          uint32(r.GetInt("Type")),
			NeededTools:   tools,
			NeededToolIDs: toolIDs,
			EqipItemView:  strings.TrimSpace(r.GetString("EqipItemView")),
			AniNumber:     r.GetUint32("AniNumber"),
			Gauge:         r.GetUint32("Gauge"),
		}
		cat.Entries = append(cat.Entries, entry)
		cat.ByType[entry.Type] = append(cat.ByType[entry.Type], entry)
	}
	return cat
}

// GatherTypeForMobType mapea MobInfo.Type -> GatherType replicando exactamente el jump table
// de ShineMob::so_mob_CanGathered (re/XelZone.exe @ 0x0046AF50, tabla 0x0046B100/0x0046B110).
// Nota: MobType 11 es GuildGate01..05 (NO recolectable).
func GatherTypeForMobType(mobType int) (uint32, bool) {
	switch mobType {
	case 8, 22:
		return GatherTypeMining, true
	case 9, 21:
		return GatherTypeHerbing, true
	case 10:
		return GatherTypeWoodCutting, true
	default:
		return 0, false
	}
}

// CheckGather verifica Gather.shn para el GatherType dado replicando sp_GatherCheck (0x0046AD70).
// Devuelve (pickerItemID, errCode) donde pickerItemID es el primer ItemID de herramienta hallado en
// inventario o 0xFFFF cuando la fila no requiere herramienta (Herbing/WoodCutting).
func (c *GatherCatalog) CheckGather(gatherType uint32, hasItemFn func(itemID uint16) bool) (uint16, uint16) {
	if c == nil || len(c.Entries) == 0 {
		return 0xFFFF, ErrGatherNoTool
	}
	for _, entry := range c.Entries {
		if entry.Type != gatherType {
			continue
		}
		picker := uint16(0xFFFF)
		matched := 0
		for j := 0; j < 3; j++ {
			tid := entry.NeededToolIDs[j]
			if tid == 0xFFFF {
				// Si la columna original tenía nombre de herramienta pero no se resolvió en ItemInfo, no matchea.
				if entry.NeededTools[j] != "" && entry.NeededTools[j] != "-" {
					continue
				}
				matched++
				continue
			}
			if hasItemFn != nil && hasItemFn(tid) {
				if picker == 0xFFFF {
					picker = tid
				}
				matched++
			}
		}
		if matched == 3 {
			return picker, ErrGatherSuccess
		}
	}
	return 0xFFFF, ErrGatherNoTool
}

// CanGather implementa ShineMob::so_mob_CanGathered (re/XelZone.exe @ 0x0046AF50):
//   - Valida que mobType sea recolectable (8, 9, 10, 21, 22); de lo contrario retorna ErrGatherInvalidObject (0x0B02).
//   - Invoca CheckGather (sp_GatherCheck @ 0x0046AD70) sobre Gather.shn.
//   - Para Mining (MobType 8 / 22), exige explícitamente picker != 0xFFFF (0x0046AFF9 -> ErrGatherNoTool 0x0B0C).
func (c *GatherCatalog) CanGather(mobType int, hasItemFn func(itemID uint16) bool) (uint16, uint16) {
	gType, ok := GatherTypeForMobType(mobType)
	if !ok {
		return 0xFFFF, ErrGatherInvalidObject
	}
	picker, errCode := c.CheckGather(gType, hasItemFn)
	if gType == GatherTypeMining && picker == 0xFFFF {
		return 0xFFFF, ErrGatherNoTool
	}
	return picker, errCode
}

// ============================================================================
// ReactionType.shn — gReactionType (0x005B6D7A), so_ply_NpcReaction (0x00523B10)
// ============================================================================

// ReactionTypeEntry representa una fila oficial (40B) de data/ReactionType.shn.
type ReactionTypeEntry struct {
	RAType uint32
	MobInx string
	Ecode  uint32
}

// ReactionTypeCatalog indexa data/ReactionType.shn por (RAType, lower(MobInx)).
type ReactionTypeCatalog struct {
	Entries []ReactionTypeEntry
	byKey   map[reactionTypeKey]uint32
}

type reactionTypeKey struct {
	raType uint32
	mobInx string
}

// BuildReactionTypeCatalog carga todas las 3 columnas de data/ReactionType.shn.
func BuildReactionTypeCatalog(tbl *shn.File) *ReactionTypeCatalog {
	cat := &ReactionTypeCatalog{
		byKey: make(map[reactionTypeKey]uint32),
	}
	if tbl == nil {
		return cat
	}
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		raType := uint32(r.GetInt("RAType"))
		mobInx := strings.TrimSpace(r.GetString("MobInx"))
		ecode := r.GetUint32("Ecode")
		if mobInx == "" {
			continue
		}
		cat.Entries = append(cat.Entries, ReactionTypeEntry{
			RAType: raType,
			MobInx: mobInx,
			Ecode:  ecode,
		})
		cat.byKey[reactionTypeKey{raType: raType, mobInx: strings.ToLower(mobInx)}] = ecode
	}
	return cat
}

// Lookup retorna el Ecode de ReactionType.shn para (raType, mobInx) o (0, false) si no existe.
func (c *ReactionTypeCatalog) Lookup(raType uint8, mobInx string) (uint32, bool) {
	if c == nil || mobInx == "" {
		return 0, false
	}
	ecode, ok := c.byKey[reactionTypeKey{
		raType: uint32(raType),
		mobInx: strings.ToLower(strings.TrimSpace(mobInx)),
	}]
	return ecode, ok
}

// ============================================================================
// ActionRangeFactor.shn — ActionRangeFactors::DataProcess (0x005CF5A0),
// RangeCondition::_check (0x005CEEF0)
// ============================================================================

// ActionRangeEntry representa una fila oficial (12B) de data/ActionRangeFactor.shn.
type ActionRangeEntry struct {
	ActionRangeIndex uint32
	RangeType        uint32 // 0=HP permille, 1=HP, 2=SP permille, 3=SP, 4=Level
	RangeStart       uint16
	RangeEnd         uint16
}

// ActionRangeCatalog indexa data/ActionRangeFactor.shn por ActionRangeIndex.
type ActionRangeCatalog struct {
	Entries []ActionRangeEntry
	ByIndex map[uint32]ActionRangeEntry
}

// BuildActionRangeCatalog carga las 4 columnas de data/ActionRangeFactor.shn.
func BuildActionRangeCatalog(tbl *shn.File) *ActionRangeCatalog {
	cat := &ActionRangeCatalog{
		ByIndex: make(map[uint32]ActionRangeEntry),
	}
	if tbl == nil {
		return cat
	}
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		entry := ActionRangeEntry{
			ActionRangeIndex: uint32(r.GetInt("ActionRangeIndex")),
			RangeType:        uint32(r.GetInt("RangeType")),
			RangeStart:       r.GetUint16("RangeStart"),
			RangeEnd:         r.GetUint16("RangeEnd"),
		}
		cat.Entries = append(cat.Entries, entry)
		cat.ByIndex[entry.ActionRangeIndex] = entry
	}
	return cat
}

// CheckRange evalúa RangeCondition::_check (re/XelZone.exe @ 0x005CEEF0):
//   - RangeType 0: curHP * 1000 / maxHP
//   - RangeType 1: curHP
//   - RangeType 2: curSP * 1000 / maxSP
//   - RangeType 3: curSP
//   - RangeType 4: level
// Retorna true si RangeStart <= val && val < RangeEnd (0x005CEFBA..0x005CEFC4).
func (c *ActionRangeCatalog) CheckRange(index uint32, curHP, maxHP, curSP, maxSP int, level uint8) bool {
	if c == nil {
		return true
	}
	entry, ok := c.ByIndex[index]
	if !ok {
		return false
	}
	var val uint32
	switch entry.RangeType {
	case 0:
		if maxHP <= 0 {
			return false
		}
		if curHP < 0 {
			curHP = 0
		}
		val = uint32((int64(curHP) * 1000) / int64(maxHP))
	case 1:
		if curHP < 0 {
			curHP = 0
		}
		val = uint32(curHP)
	case 2:
		if maxSP <= 0 {
			return false
		}
		if curSP < 0 {
			curSP = 0
		}
		val = uint32((int64(curSP) * 1000) / int64(maxSP))
	case 3:
		if curSP < 0 {
			curSP = 0
		}
		val = uint32(curSP)
	case 4:
		val = uint32(level)
	default:
		return false
	}
	return val >= uint32(entry.RangeStart) && val < uint32(entry.RangeEnd)
}
