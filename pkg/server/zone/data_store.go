package zone

import (
	"fmt"
	"log"
	"path/filepath"

	"github.com/iFeddy/XelionCore/pkg/data/areabmp"
	"github.com/iFeddy/XelionCore/pkg/data/blockinfo"
	"github.com/iFeddy/XelionCore/pkg/data/classparam"
	"github.com/iFeddy/XelionCore/pkg/data/combat"
	"github.com/iFeddy/XelionCore/pkg/data/drop"
	"github.com/iFeddy/XelionCore/pkg/data/field"
	fishingdata "github.com/iFeddy/XelionCore/pkg/data/fishing"
	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/data/kq"
	"github.com/iFeddy/XelionCore/pkg/data/misc"
	"github.com/iFeddy/XelionCore/pkg/data/mobattack"
	"github.com/iFeddy/XelionCore/pkg/data/mobregen"
	"github.com/iFeddy/XelionCore/pkg/data/mobroam"
	"github.com/iFeddy/XelionCore/pkg/data/mobsetting"
	"github.com/iFeddy/XelionCore/pkg/data/npc"
	"github.com/iFeddy/XelionCore/pkg/data/npcitem"
	petdata "github.com/iFeddy/XelionCore/pkg/data/pet"
	"github.com/iFeddy/XelionCore/pkg/data/questparser"
	"github.com/iFeddy/XelionCore/pkg/data/script"
	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"strings"
)

// DataStore contiene en memoria RAM todos los subsistemas de datos oficiales del juego cargados para Zone.
type DataStore struct {
	DataDir            string
	ClassStore         *classparam.Store
	FieldStore         *field.Store
	ItemStore          *item.Store
	NPCStore           *npc.Store
	MobRegen           map[string]*mobregen.MapRegen
	MobRegenInstant    map[string]*mobregen.MapRegen // data/MobRegen/Instant/*.json (lower(mapName) -> regen)
	MobRegenKQ         map[string]*mobregen.MapRegen // data/MobRegen/KingdomQuest/*.json (lower(mapName) -> regen)
	MobSetting         *mobsetting.Database
	MobAttack          *mobattack.Database
	MobRoam            *mobroam.Database
	DropStore          *drop.Store
	CombatStore        *combat.Store
	NPCItem            *npcitem.Database
	MiscStore          *misc.Store
	QuestParser        *questparser.Store
	Script             *script.Database
	ChkEngine          *shn.ChecksumEngine
	BlockInfo          *blockinfo.Store
	AreaBMP            *areabmp.Store
	SHNTables          map[string]*shn.File
	ActiveSkillSHN     *shn.File
	PassiveSkillSHN    *shn.File
	MobInfoSHN         *shn.File
	PassiveSkillMap    map[uint16]bool
	ActiveSkillMap     map[uint16]bool
	SkillCatalog       *SkillCatalog
	SpecialSkills      *SpecialSkillConfig
	MobCatalog         *MobCatalog
	TitleCatalog       *TitleCatalog
	CollectCatalog     *CollectCatalog
	QuestCatalog       *QuestCatalog
	KQCatalog          *KQCatalog
	KQStore            *kq.Store
	KQItemBox          *KQItemDataBox
	KQMapInfo          map[string]*KQMapInfoEntry
	GTCatalog          *GTCatalog
	GTICatalog         *GTICatalog
	MiniHouseCatalog   *MiniHouseCatalog
	PetCatalog         *PetCatalog
	PupCatalog         *PupCatalog
	PetStore           *petdata.Store
	FishingStore       *fishingdata.Store
	WeaponTitleCatalog *WeaponTitleCatalog
	CasinoCatalog      *CasinoCatalog
	AdminLvCatalog      *AdminLvCatalog
	AnnounceCatalog     *AnnounceCatalog
	SpamerCatalog       *SpamerCatalog
	MapInfoCatalog      *MapInfoCatalog
	NpcSchedule         *NpcScheduleManager
	GatherCatalog       *GatherCatalog
	ReactionTypeCatalog *ReactionTypeCatalog
	ActionRangeCatalog  *ActionRangeCatalog
	SingleData          map[string]uint16 // SingleData.shn (CSingleDataMap: DMG_MinusArea, SenMaxLP, etc.)
}

// GetMobRegen resuelve la configuración de respawn para baseMapID priorizando la carpeta correspondiente
// (Instant/ para instancias, KingdomQuest/ para KQ, raíz para mapas normales) con fallback a MobRegen global.
func (ds *DataStore) GetMobRegen(baseMapID string, isInstance, isKQ bool) *mobregen.MapRegen {
	if ds == nil {
		return nil
	}
	lower := strings.ToLower(strings.TrimSpace(baseMapID))
	if lower == "" {
		return nil
	}
	if isKQ && ds.MobRegenKQ != nil {
		if mr, ok := ds.MobRegenKQ[lower]; ok && mr != nil {
			return mr
		}
	}
	if isInstance && ds.MobRegenInstant != nil {
		if mr, ok := ds.MobRegenInstant[lower]; ok && mr != nil {
			return mr
		}
	}
	if ds.MobRegen != nil {
		for k, v := range ds.MobRegen {
			if strings.EqualFold(k, lower) {
				return v
			}
		}
	}
	if ds.MobRegenInstant != nil {
		if mr, ok := ds.MobRegenInstant[lower]; ok && mr != nil {
			return mr
		}
	}
	if ds.MobRegenKQ != nil {
		if mr, ok := ds.MobRegenKQ[lower]; ok && mr != nil {
			return mr
		}
	}
	return nil
}

// GetSingleData consulta una clave oficial de SingleData.shn (insensible a mayúsculas/minúsculas).
func (ds *DataStore) GetSingleData(key string) (uint16, bool) {
	if ds == nil || key == "" {
		return 0, false
	}
	if ds.SingleData != nil {
		if v, ok := ds.SingleData[strings.ToLower(strings.TrimSpace(key))]; ok {
			return v, true
		}
	}
	if f := ds.GetSHN("SingleData"); f != nil {
		for i := range f.Rows {
			r := &f.Rows[i]
			if strings.EqualFold(strings.TrimSpace(r.GetString("SingleDataIDX")), key) {
				return r.GetUint16("SingleDataValue"), true
			}
		}
	}
	return 0, false
}

// GetSHN retorna una tabla .shn por nombre o nombre base (búsqueda O(1) insensible a mayúsculas/minúsculas).
func (ds *DataStore) GetSHN(name string) *shn.File {
	if ds == nil || ds.SHNTables == nil {
		return nil
	}
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	if f, ok := ds.SHNTables[base]; ok {
		return f
	}
	if f, ok := ds.SHNTables[strings.ToLower(base)]; ok {
		return f
	}
	for k, v := range ds.SHNTables {
		if strings.EqualFold(k, base) {
			return v
		}
	}
	return nil
}

// PassiveSkillIDOffset es el offset oficial de Zone.exe (0x7530 = 30000, VA 0x0057F27E)
// utilizado en tSkill.nSkillNo para distinguir skills pasivas (>= 30000) de activas (< 30000),
// ya que ActiveSkill.shn y PassiveSkill.shn comparten el mismo rango de IDs base (0..842).
const PassiveSkillIDOffset uint16 = 0x7530

// IsPassiveSkill verifica si un skillID (formato tSkill/protocolo) corresponde a una skill pasiva (>= 0x7530).
func (ds *DataStore) IsPassiveSkill(skillID uint16) bool {
	if skillID < PassiveSkillIDOffset {
		return false
	}
	if ds == nil || ds.PassiveSkillMap == nil {
		return true
	}
	return ds.PassiveSkillMap[skillID-PassiveSkillIDOffset]
}

// LoadAllData carga en memoria RAM la totalidad del universo de datos estáticos de ZoneService
// sin lecturas duplicadas de tablas .shn.
func LoadAllData(dataDir string) (*DataStore, error) {
	ds := &DataStore{}

	// 1. Catálogo exhaustivo de las 180 tablas .shn reales en disco (cargado primero para 0 re-lecturas)
	var err error
	ds.SHNTables, err = LoadAllSHNTables(dataDir)
	if err != nil {
		return nil, fmt.Errorf("error cargando catálogo SHN: %w", err)
	}
	log.Printf("[Zone][Data] Successfully indexed %d unique SHN table keys in RAM (180 required SHNs verified).", len(ds.SHNTables)/2)

	// 2. ClassParam
	ds.ClassStore, err = classparam.Load(filepath.Join(dataDir, "World", "ClassParam"))
	if err != nil {
		log.Printf("[Zone][Data] Warning: ClassParam load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d character classes.", ds.ClassStore.ClassCount())
	}

	// 3. Field / Map
	ds.FieldStore, err = field.Load(filepath.Join(dataDir, "World", "Map"))
	if err != nil {
		log.Printf("[Zone][Data] Warning: Field load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d field definitions.", ds.FieldStore.FieldCount())
	}

	// 4. Item Store (reutilizando tablas *shn.File ya cargadas + World/Item JSONs)
	ds.ItemStore = item.NewStore()
	if itemInfoSHN := ds.GetSHN("ItemInfo"); itemInfoSHN != nil {
		err = ds.ItemStore.LoadItemInfoFromSHN(itemInfoSHN)
	} else {
		err = ds.ItemStore.LoadItemInfoSHN(filepath.Join(dataDir, "ItemInfo.shn"))
	}
	if err != nil {
		log.Printf("[Zone][Data] Warning: ItemInfo.shn load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d item definitions from ItemInfo.shn.", ds.ItemStore.ItemCount())
	}

	if fSrv, fSort, fUse, fCls := ds.GetSHN("ItemInfoServer"), ds.GetSHN("ItemSort"), ds.GetSHN("UseClassTypeInfo"), ds.GetSHN("ClassName"); fSrv != nil && fSort != nil && fUse != nil && fCls != nil {
		err = ds.ItemStore.LoadInventoryDataFromSHN(fSrv, fSort, fUse, fCls)
	} else {
		err = ds.ItemStore.LoadInventoryDataSHN(
			filepath.Join(dataDir, "ItemInfoServer.shn"),
			filepath.Join(dataDir, "ItemSort.shn"),
			filepath.Join(dataDir, "UseClassTypeInfo.shn"),
			filepath.Join(dataDir, "ClassName.shn"),
		)
	}
	if err != nil {
		log.Printf("[Zone][Data] Warning: inventory item data load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded official inventory sort order and class-use matrix.")
	}

	if useEffSHN := ds.GetSHN("ItemUseEffect"); useEffSHN != nil {
		err = ds.ItemStore.LoadItemUseEffectFromSHN(useEffSHN)
	} else {
		err = ds.ItemStore.LoadItemUseEffectSHN(filepath.Join(dataDir, "ItemUseEffect.shn"))
	}
	if err != nil {
		log.Printf("[Zone][Data] Warning: ItemUseEffect.shn load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded consumable recovery effects from ItemUseEffect.shn.")
	}
	if err := ds.ItemStore.LoadDir(filepath.Join(dataDir, "World", "Item")); err != nil {
		log.Printf("[Zone][Data] Warning: World/Item JSON load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded item options, containers, and random options.")
	}

	// 5. NPCs y links de mapas
	ds.NPCStore, err = npc.Load(filepath.Join(dataDir, "World", "NPC"))
	if err != nil {
		log.Printf("[Zone][Data] Warning: NPC load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded NPC database (26 map spawns, LinkTable, Actions).")
	}

	// 6. Mob Regen (raíz + Instant/ + KingdomQuest/ indexados sin colisiones)
	mobRegenDir := filepath.Join(dataDir, "MobRegen")
	ds.MobRegen, err = mobregen.LoadAll(mobRegenDir)
	if err != nil {
		log.Printf("[Zone][Data] Warning: MobRegen load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d map mob respawn configurations.", len(ds.MobRegen))
	}
	ds.MobRegenInstant = make(map[string]*mobregen.MapRegen)
	if instRegens, instErr := mobregen.LoadAll(filepath.Join(mobRegenDir, "Instant")); instErr == nil {
		for k, v := range instRegens {
			ds.MobRegenInstant[strings.ToLower(strings.TrimSpace(k))] = v
		}
		log.Printf("[Zone][Data] Indexed %d Instant MobRegen configurations.", len(ds.MobRegenInstant))
	}
	ds.MobRegenKQ = make(map[string]*mobregen.MapRegen)
	if kqRegens, kqErr := mobregen.LoadAll(filepath.Join(mobRegenDir, "KingdomQuest")); kqErr == nil {
		for k, v := range kqRegens {
			ds.MobRegenKQ[strings.ToLower(strings.TrimSpace(k))] = v
		}
		log.Printf("[Zone][Data] Indexed %d KingdomQuest MobRegen configurations.", len(ds.MobRegenKQ))
	}

	// 7. Mob Setting & Behavior
	ds.MobSetting, err = mobsetting.LoadFromDir(filepath.Join(dataDir, "MobSetting"))
	if err != nil {
		log.Printf("[Zone][Data] Warning: MobSetting load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d monster action configurations.", len(ds.MobSetting.Actions))
	}

	// 8. Mob Attack Sequences
	ds.MobAttack, err = mobattack.LoadFromDir(filepath.Join(dataDir, "MobAttackSequence"))
	if err != nil {
		log.Printf("[Zone][Data] Warning: MobAttack load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d monster attack sequences.", len(ds.MobAttack.Mobs))
	}

	// 9. Mob Roam
	ds.MobRoam, err = mobroam.LoadFromDir(filepath.Join(dataDir, "MobRoam"))
	if err != nil {
		log.Printf("[Zone][Data] Warning: MobRoam load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d monster roam paths.", len(ds.MobRoam.Routes))
	}

	// 10. Drop Store
	ds.DropStore = drop.NewStore()
	if err := ds.DropStore.LoadDir(filepath.Join(dataDir, "World", "Drop")); err != nil {
		log.Printf("[Zone][Data] Warning: Drop load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d monster drop tables and %d drop groups.",
			ds.DropStore.MobCount(), ds.DropStore.GroupCount())
	}

	// 11. Combat Store
	ds.CombatStore = combat.NewStore()
	if err := ds.CombatStore.LoadDir(filepath.Join(dataDir, "World", "Combat")); err != nil {
		log.Printf("[Zone][Data] Warning: Combat load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded combat formulas and experience tables (Max Level: %d).",
			ds.CombatStore.MaxLevel())
	}

	// 12. NPC Merchant Items
	ds.NPCItem, err = npcitem.LoadFromDir(filepath.Join(dataDir, "NPCItemList"))
	if err != nil {
		log.Printf("[Zone][Data] Warning: NPCItemList load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d merchant inventories.", len(ds.NPCItem.Merchants))
	}

	// 14. Misc Store
	ds.MiscStore = misc.NewStore()
	if err := ds.MiscStore.LoadDir(filepath.Join(dataDir, "World", "Misc")); err != nil {
		log.Printf("[Zone][Data] Warning: Misc load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded misc game mechanics and stealth matrix.")
	}

	// 15. Quest Parser
	ds.QuestParser = questparser.NewStore()
	if err := ds.QuestParser.LoadFile(filepath.Join(dataDir, "World", "Quest", "QuestParser.json")); err != nil {
		log.Printf("[Zone][Data] Warning: QuestParser load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d quest parser entries.", ds.QuestParser.Count())
	}

	// 16. Scripts
	ds.Script, err = script.LoadFromDir(filepath.Join(dataDir, "Script"))
	if err != nil {
		log.Printf("[Zone][Data] Warning: Script load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d game event script tables.", len(ds.Script.Tables))
	}

	// 17. Checksum Engine (49 SHNs reutilizando hashes MD5 ya calculados en ds.SHNTables)
	ds.ChkEngine, err = shn.NewChecksumEngineFromFiles(ds.SHNTables, dataDir, filepath.Join(dataDir, "View"))
	if err != nil {
		log.Printf("[Zone][Data] Warning: ChecksumEngine error: %v", err)
	} else {
		log.Printf("[Zone][Data] Initialized ChecksumEngine with 49 SHN files.")
	}

	// 18. ActiveSkill.shn (reutilizado desde ds.SHNTables)
	ds.ActiveSkillSHN = ds.GetSHN("ActiveSkill")
	if ds.ActiveSkillSHN == nil {
		ds.ActiveSkillSHN, err = shn.ReadFile(filepath.Join(dataDir, "ActiveSkill.shn"))
	} else {
		err = nil
	}
	if err != nil || ds.ActiveSkillSHN == nil {
		log.Printf("[Zone][Data] Warning: ActiveSkill.shn load error: %v", err)
	} else {
		if err := ValidateActiveSkillParity(ds); err != nil {
			return nil, err
		}
		if err := ValidateItemInfoParity(ds); err != nil {
			return nil, err
		}
		log.Printf("[Zone][Data] Loaded ActiveSkill.shn (%d skills).", ds.ActiveSkillSHN.RecordCount)
		ds.ActiveSkillMap = make(map[uint16]bool, len(ds.ActiveSkillSHN.Rows))
		for i := range ds.ActiveSkillSHN.Rows {
			ds.ActiveSkillMap[ds.ActiveSkillSHN.Rows[i].GetUint16("ID")] = true
		}
		ds.SkillCatalog = BuildSkillCatalog(ds)
	}

	// 19. PassiveSkill.shn (reutilizado desde ds.SHNTables)
	ds.PassiveSkillSHN = ds.GetSHN("PassiveSkill")
	if ds.PassiveSkillSHN == nil {
		ds.PassiveSkillSHN, err = shn.ReadFile(filepath.Join(dataDir, "PassiveSkill.shn"))
	} else {
		err = nil
	}
	if err != nil || ds.PassiveSkillSHN == nil {
		log.Printf("[Zone][Data] Warning: PassiveSkill.shn load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded PassiveSkill.shn (%d passive skills).", ds.PassiveSkillSHN.RecordCount)
		ds.PassiveSkillMap = make(map[uint16]bool, len(ds.PassiveSkillSHN.Rows))
		for i := range ds.PassiveSkillSHN.Rows {
			ds.PassiveSkillMap[ds.PassiveSkillSHN.Rows[i].GetUint16("ID")] = true
		}
	}

	// 20. MobInfo.shn (reutilizado desde ds.SHNTables)
	ds.MobInfoSHN = ds.GetSHN("MobInfo")
	if ds.MobInfoSHN == nil {
		ds.MobInfoSHN, err = shn.ReadFile(filepath.Join(dataDir, "MobInfo.shn"))
	} else {
		err = nil
	}
	if err != nil || ds.MobInfoSHN == nil {
		return nil, fmt.Errorf("MobInfo.shn load error: %w", err)
	}
	log.Printf("[Zone][Data] Loaded MobInfo.shn (%d monsters).", ds.MobInfoSHN.RecordCount)

	mobInfoServer := ds.GetSHN("MobInfoServer")
	if mobInfoServer == nil {
		mobInfoServer, err = shn.ReadFile(filepath.Join(dataDir, "MobInfoServer.shn"))
		if err != nil || mobInfoServer == nil {
			return nil, fmt.Errorf("MobInfoServer.shn load error: %w", err)
		}
	}
	if ds.MobInfoSHN.RecordCount != mobInfoServer.RecordCount {
		return nil, fmt.Errorf("MobInfo.shn (%d rows) != MobInfoServer.shn (%d rows): row count mismatch, aborting",
			ds.MobInfoSHN.RecordCount, mobInfoServer.RecordCount)
	}

	// 21. Universo de Geometría y Colisiones (BlockInfo/, .bdt lazy) y MapInfoCatalog O(1)
	ds.MapInfoCatalog = BuildMapInfoCatalog(ds.GetSHN("MapInfo"))
	log.Printf("[Zone][Data] Indexed %d MapInfo.shn entries in O(1) MapInfoCatalog.", ds.MapInfoCatalog.Count())
	ds.NpcSchedule = BuildNpcScheduleManager(ds.GetSHN("NpcSchedule"))
	ds.GatherCatalog = BuildGatherCatalog(ds.GetSHN("Gather"), ds.ItemStore)
	ds.ReactionTypeCatalog = BuildReactionTypeCatalog(ds.GetSHN("ReactionType"))
	ds.ActionRangeCatalog = BuildActionRangeCatalog(ds.GetSHN("ActionRangeFactor"))

	blockInfoPath := filepath.Join(dataDir, "BlockInfo")
	ds.BlockInfo, err = blockinfo.LoadAll(blockInfoPath)
	if err != nil {
		log.Printf("[Zone][Data] Warning: BlockInfo load error: %v", err)
	} else {
		for _, entry := range ds.MapInfoCatalog.All() {
			ds.BlockInfo.SetFolderAlias(entry.MapName, entry.MapFolderName)
		}
		log.Printf("[Zone][Data] Loaded %d geometry/collision files from BlockInfo/ (%d shbd, %d sbi, %d aid, %d bdt, %d shab, %d shmd, %d shad).",
			ds.BlockInfo.TotalCount(), len(ds.BlockInfo.SHBD), len(ds.BlockInfo.SBI), len(ds.BlockInfo.AID),
			len(ds.BlockInfo.BDT), len(ds.BlockInfo.SHAB), len(ds.BlockInfo.SHMD), len(ds.BlockInfo.SHAD))
	}

	// 22. Máscaras AoE de Habilidades (AreaBMP/ - 44+ máscaras)
	areaBMPPath := filepath.Join(dataDir, "AreaBMP")
	ds.AreaBMP, err = areabmp.LoadAll(areaBMPPath)
	if err != nil {
		log.Printf("[Zone][Data] Warning: AreaBMP load error: %v", err)
	} else {
		log.Printf("[Zone][Data] Loaded %d AoE masks from AreaBMP/.", ds.AreaBMP.Count())
	}

	ds.DataDir = dataDir
	ds.MobCatalog = BuildMobCatalog(ds)
	ds.TitleCatalog = BuildTitleCatalog(ds)
	ds.CollectCatalog = BuildCollectCatalog(ds)
	ds.BuildPhase15Catalogs(dataDir)
	if ps, err := petdata.Load(filepath.Join(dataDir, "World", "Pet")); err != nil {
		log.Printf("[Zone][Data] Warning: PetStore load error: %v", err)
	} else {
		ds.PetStore = ps
		log.Printf("[Zone][Data] Loaded PetStore (%d species, %d exp levels).", len(ps.Species), ps.MaxExpLvl)
	}
	ds.AdminLvCatalog = BuildAdminLvCatalog(ds)
	ds.AnnounceCatalog = BuildAnnounceCatalog(ds)
	ds.SpamerCatalog = BuildSpamerCatalog(ds)
	ds.LoadKQOfficialData(dataDir)

	if sdSHN := ds.GetSHN("SingleData"); sdSHN != nil {
		ds.SingleData = make(map[string]uint16, len(sdSHN.Rows))
		for i := range sdSHN.Rows {
			r := &sdSHN.Rows[i]
			k := strings.ToLower(strings.TrimSpace(r.GetString("SingleDataIDX")))
			if k != "" {
				ds.SingleData[k] = r.GetUint16("SingleDataValue")
			}
		}
	}

	// Fishing Store (data/World/Fishing)
	fishingDir := filepath.Join(dataDir, "World", "Fishing")
	if fs, fsErr := fishingdata.Load(fishingDir); fsErr != nil {
		log.Printf("[Zone][Data] Warning: Fishing load error: %v", fsErr)
	} else {
		ds.FishingStore = fs
		log.Printf("[Zone][Data] Loaded FishingStore: %d maps, %d spots, %d loot tables.",
			len(fs.SpotsByMap), fs.TotalSpots, len(fs.LootTables))
	}

	return ds, nil
}

// ValidateActiveSkillParity exige paridad exacta de filas entre ActiveSkill.shn y ActiveSkillInfoServer.shn.
// Si difieren en cantidad de filas, retorna error para abortar el arranque de ZoneService.
func ValidateActiveSkillParity(ds *DataStore) error {
	if ds == nil || ds.ActiveSkillSHN == nil {
		return nil
	}
	srvSHN := ds.GetSHN("ActiveSkillInfoServer")
	if srvSHN == nil {
		return fmt.Errorf("ActiveSkillInfoServer.shn no cargado (ActiveSkill.shn tiene %d filas)", len(ds.ActiveSkillSHN.Rows))
	}
	if len(ds.ActiveSkillSHN.Rows) != len(srvSHN.Rows) {
		return fmt.Errorf("desfase de filas entre ActiveSkill.shn (%d) y ActiveSkillInfoServer.shn (%d): abortando arranque de zona",
			len(ds.ActiveSkillSHN.Rows), len(srvSHN.Rows))
	}
	return nil
}

// ValidateItemInfoParity exige paridad exacta de filas entre ItemInfo.shn e ItemInfoServer.shn.
// Si difieren en cantidad de filas, retorna error para abortar el arranque de ZoneService.
func ValidateItemInfoParity(ds *DataStore) error {
	if ds == nil {
		return nil
	}
	itemSHN := ds.GetSHN("ItemInfo")
	if itemSHN == nil {
		return nil
	}
	srvSHN := ds.GetSHN("ItemInfoServer")
	if srvSHN == nil {
		return fmt.Errorf("ItemInfoServer.shn no cargado (ItemInfo.shn tiene %d filas)", len(itemSHN.Rows))
	}
	if len(itemSHN.Rows) != len(srvSHN.Rows) {
		return fmt.Errorf("desfase de filas entre ItemInfo.shn (%d) e ItemInfoServer.shn (%d): abortando arranque de zona",
			len(itemSHN.Rows), len(srvSHN.Rows))
	}
	return nil
}
