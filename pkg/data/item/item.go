package item

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
)

// ItemStatOption represents a single 3-byte stat option in ItemAttributeClass (type + value).
type ItemStatOption struct {
	Type  uint8
	Value uint16
}

// CalcAttrSizeForClass calculates the dynamic binary attribute size in bytes emulating
// iac_fill2buffer in Zone.exe based on ItemClass and the number of options/inner items (numOpts).
func CalcAttrSizeForClass(itemClass uint8, numOpts int) int {
	if numOpts < 0 {
		numOpts = 0
	}
	switch itemClass {
	case 6, 7, 8, 38: // Armor, Shield, Boot, Bracelet: 13 + (3 * numOpts)
		return 13 + (3 * numOpts)
	case 5: // Weapon: 65 + (3 * numOpts)
		return 65 + (3 * numOpts)
	case 4: // Amulet / Ring: 38 + (3 * numOpts)
		return 38 + (3 * numOpts)
	case 15: // Chest: 1 + (8 * items_adentro)
		return 1 + (8 * numOpts)
	case 13: // BindItem: 1 + (10 * count)
		return 1 + (10 * numOpts)
	case 10: // Decoration: 8 bytes fixed
		return 8
	case 0, 11, 12, 14, 16, 19, 20, 22, 25, 28, 33, 34, 39: // Simple 1-byte classes (ByteLot, Scrolls, Gems, Capsule(28, Fiesta.bin.asm 0x0066959d), IDTickets(39), etc.)
		return 1
	case 1, 3, 21, 35: // 2-byte classes (WordLot, QuestLot, KQStep, ActiveSkill)
		return 2
	case 2, 18, 24, 26, 27, 37: // 4-byte classes (DwrdLot, MiniHouseSkin, Amount, CostumWeapon, ActionItem, CostumShield)
		return 4
	case 9: // Furniture
		return 36
	case 17, 32: // KingdomQuestItem / NoEffect (0-byte payload in iac_fill2buffer)
		return 0
	case 23: // Riding
		return 19
	case 29: // GBCoin (12 bytes, Fiesta.bin.asm 0x006695d8: MOV EBX, 0xc)
		return 12
	case 30: // CardCollect_Close
		return 9
	case 31: // CardCollect
		return 5
	case 36: // Pet
		return 26
	default:
		return 4
	}
}

// GetAttrSizeForClass returns the base (0-option) attribute payload size in bytes for a given ItemClass.
func GetAttrSizeForClass(itemClass uint8) int {
	return CalcAttrSizeForClass(itemClass, 0)
}

// BuildItemAttrBuffer serializes the dynamic item attribute slice (attr) emulating iac_fill2buffer.
// The returned byte slice has the exact dynamic length required by PROTO_NC_CHAR_CLIENT_ITEM_CMD without trailing zero padding.
func BuildItemAttrBuffer(itemClass uint8, amount uint32, opts []ItemStatOption, innerCount int) []byte {
	numOpts := len(opts)
	if itemClass == 13 || itemClass == 15 {
		numOpts = innerCount
	}
	size := CalcAttrSizeForClass(itemClass, numOpts)
	if size == 0 {
		return nil
	}
	buf := make([]byte, size)

	switch itemClass {
	case 6, 7, 8, 38: // Armor, Shield, Boot, Bracelet: offset 12 holds (numOpts << 1) | 1
		buf[12] = byte((numOpts << 1) | 1)
		writeStatOptions(buf[13:], opts)
	case 5: // Weapon: offset 64 holds (numOpts << 1) | 1
		// Fiesta.bin.asm 0x00520ca8 / 0x00522cd8: los 3 slots de WeaponTitle/License (6B c/u en
		// buf[7..12], buf[13..18], buf[19..24]) usan 0xFFFF como centinela de slot vacío;
		// dejar 0x0000 hace que el cliente muestre 3 títulos falsos y "Creador <>" en el tooltip.
		binary.LittleEndian.PutUint16(buf[7:9], 0xFFFF)
		binary.LittleEndian.PutUint16(buf[13:15], 0xFFFF)
		binary.LittleEndian.PutUint16(buf[19:21], 0xFFFF)
		buf[64] = byte((numOpts << 1) | 1)
		writeStatOptions(buf[65:], opts)
	case 4: // Amulet / Ring: offset 37 holds (numOpts << 1) | 1
		buf[37] = byte((numOpts << 1) | 1)
		writeStatOptions(buf[38:], opts)
	case 15: // Chest: 1 byte count + (8 * items_adentro)
		buf[0] = byte(numOpts)
	case 13: // BindItem: 1 byte count + (10 * count)
		buf[0] = byte(numOpts)
	case 10: // Decoration: 8 bytes fixed
		// Initialized to 8 clean bytes
	case 0, 11, 12, 14, 16, 19, 20, 22, 25, 28, 33, 34, 39: // 1 byte fixed
		if amount == 0 {
			amount = 1
		}
		buf[0] = byte(amount)
	case 1, 3, 21, 35: // 2 bytes fixed
		if amount == 0 {
			amount = 1
		}
		binary.LittleEndian.PutUint16(buf[0:2], uint16(amount))
	case 2, 18, 24, 26, 27, 37: // 4 bytes fixed
		if amount == 0 {
			amount = 1
		}
		binary.LittleEndian.PutUint32(buf[0:4], amount)
	}

	return buf
}

func writeStatOptions(dst []byte, opts []ItemStatOption) {
	for i, opt := range opts {
		off := i * 3
		if off+3 <= len(dst) {
			dst[off] = opt.Type
			binary.LittleEndian.PutUint16(dst[off+1:off+3], opt.Value)
		}
	}
}

// ItemOptionEntry defines weight distribution for a bonus stat degree and type.
type ItemOptionEntry struct {
	Degree  int    `json:"degree"`
	Type    string `json:"type"`
	Weights []int  `json:"weights"`
}

// ItemUseFunction defines the server-side action to invoke when consuming an item.
type ItemUseFunction struct {
	Broadcast   bool   `json:"broadcast"`
	UseFunction string `json:"useFunction"`
}

// StatRange defines a minimum and maximum attribute bonus boundary.
type StatRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// RandomOptionEntry defines the green/blue stat generation rules for named equipment.
type RandomOptionEntry struct {
	Unidentified bool      `json:"unidentified"`
	MinOptions   int       `json:"minOptions"`
	MaxOptions   int       `json:"maxOptions"`
	STR          StatRange `json:"str"`
	CON          StatRange `json:"con"`
	DEX          StatRange `json:"dex"`
	INT          StatRange `json:"int"`
	MEN          StatRange `json:"men"`
}

// TreasureRewardItem represents an individual item drop within a container or chest.
type TreasureRewardItem struct {
	ItemID     string `json:"itemId"`
	Lot        int    `json:"lot"`
	UpgradeMin int    `json:"upgradeMin"`
	UpgradeMax int    `json:"upgradeMax"`
	Rate       int    `json:"rate"`
}

// TreasureContainer represents a treasure chest, gift bag, or reward box.
type TreasureContainer struct {
	ContainerID string               `json:"containerId"`
	DummyID     string               `json:"dummyId"`
	MinLot      int                  `json:"minLot"`
	MaxLot      int                  `json:"maxLot"`
	Rewards     []TreasureRewardItem `json:"rewards"`
}

// ItemInfo holds the official item definition parsed from ItemInfo.shn + ItemInfoServer.shn.
type ItemInfo struct {
	ID                     uint16
	InxName                string
	Name                   string
	SortOrder              int
	Type                   uint32
	Class                  uint8
	MaxLot                 uint32
	Equip                  uint8
	ItemAuctionGroup       uint32 // ItemInfo.shn ItemAuctionGroup -> MarketSearchInfo.shn AuctionSubType
	ItemGradeType          uint32 // ItemInfo.shn ItemGradeType (0=Normal..4=Charged)
	TwoHand                bool
	WeaponType             uint8
	ArmorType              uint8  // ItemInfo.shn ArmorType
	AtkSpeed               uint32
	DemandLv               uint32
	Grade                  uint32
	MinWC                  uint32
	MaxWC                  uint32
	AC                     uint32
	MinMA                  uint32
	MaxMA                  uint32
	MR                     uint32
	TH                     uint32
	TB                     uint32
	WCRate                 uint32 // ItemInfo.shn WCRate (base 1000)
	MARate                 uint32 // ItemInfo.shn MARate (base 1000)
	ACRate                 uint32 // ItemInfo.shn ACRate (base 1000)
	MRRate                 uint32 // ItemInfo.shn MRRate (base 1000)
	CriMinWc               uint32 // ItemInfo.shn CriMinWc
	CriMaxWc               uint32 // ItemInfo.shn CriMaxWc
	CriMinMa               uint32 // ItemInfo.shn CriMinMa
	CriMaxMa               uint32 // ItemInfo.shn CriMaxMa
	UseClass               uint32
	BuyPrice               uint32
	SellPrice              uint32
	BuyDemandLv            uint8  // ItemInfo.shn BuyDemandLv (Zone.exe @ 0x00524BDF)
	BuyFame                uint32 // ItemInfo.shn BuyFame (err 0x020C)
	BuyGToken              uint32 // ItemInfo.shn BuyGToken (err 0x020F)
	BuyGBCoin              uint32 // ItemInfo.shn BuyGBCoin (err 0x020E)
	UpLimit                uint8
	BasicUpInx             uint16 // ItemInfo.shn BasicUpInx -> UpgradeInfo/AccUpGradeInfo/BRAccUpgradeInfo ID
	UpSucRatio             uint16 // ItemInfo.shn UpSucRatio (base 1000)
	UpLuckRatio            uint16 // ItemInfo.shn UpLuckRatio (base 1000, critical upgrade rate)
	UpResource             uint8  // ItemInfo.shn UpResource (stone tier/group)
	AddUpInx               uint16 // ItemInfo.shn AddUpInx -> UpgradeInfo.shn ID
	ShieldAC               uint32 // ItemInfo.shn ShieldAC
	HitRatePlus            uint32 // ItemInfo.shn HitRatePlus (MH / Magic Hit)
	EvaRatePlus            uint32 // ItemInfo.shn EvaRatePlus (MB / Magic Block)
	CriRate                uint32 // ItemInfo.shn CriRate (probabilidad crítica física en permille)
	MACriPlus              uint32 // ItemInfo.shn MACriPlus (probabilidad crítica mágica en permille)
	CriDamPlus             uint32 // ItemInfo.shn CriDamPlus (daño crítico físico adicional en permille)
	MagCriDamPlus          uint32 // ItemInfo.shn MagCriDamPlus (daño crítico mágico adicional en permille)
	CriTB                  uint32 // ItemInfo.shn CrlTB (resistencia a crítico)
	BTInx                  uint32 // ItemInfo.shn BT_Inx -> BelongTypeInfo.shn
	TitleName              string // ItemInfo.shn TitleName
	ItemUseSkill           string // ItemInfo.shn ItemUseSkill -> ActiveSkill.shn InxName
	SetItemIndex           string // ItemInfo.shn SetItemIndex -> SetItem.shn / SetEffect.shn
	ItemFunc               uint32 // ItemInfo.shn ItemFunc (1=EndureKit, 2=EndureKit_F, 6=PutOnClear, etc.)
	// Campos de ItemInfoServer.shn
	MarketIndex            string // ItemInfoServer.shn MarketIndex
	City                   uint8  // ItemInfoServer.shn City
	VanishMs               uint32 // ItemInfoServer.shn Vanish (despawn ms en suelo)
	LootingMs              uint32 // ItemInfoServer.shn looting (propiedad temporal ms)
	DropRateKilledByMob    uint16 // ItemInfoServer.shn DropRateKilledByMob
	DropRateKilledByPlayer uint16 // ItemInfoServer.shn DropRateKilledByPlayer
	ISETIndex              uint32 // ItemInfoServer.shn ISET_Index
	KQItem                 bool   // ItemInfoServer.shn +0xDA (exe: 0x0050FA5C sp_RemoveKQItem)
	PKKQUse                bool   // ItemInfoServer.shn PK_KQ_USE
	KQItemDrop             bool   // ItemInfoServer.shn +0xDC (exe: 0x0049701F sp_KQItemDrop)
	PreventAttack          bool   // ItemInfoServer.shn PreventAttack
}

// ItemUseEffect holds the official consumable recovery/buff effect parsed from ItemUseEffect.shn.
type ItemUseEffect struct {
	ItemIndex       string
	UseEffectA      uint32
	UseValueA       uint16
	UseEffectB      uint32
	UseValueB       uint16
	UseEffectC      uint32
	UseValueC       uint16
	UseAbstateName  string
	UseAbstateIndex uint32
}

// Store holds the parsed item configurations for ZoneService.
type Store struct {
	mu            sync.RWMutex
	options       []ItemOptionEntry
	useFunctions  map[string]ItemUseFunction
	randomOptions map[string]RandomOptionEntry
	containers    map[string]TreasureContainer
	itemClasses   map[uint16]uint8
	itemsByID     map[uint16]*ItemInfo
	itemsByName   map[string]*ItemInfo
	useEffects     map[string]*ItemUseEffect
	useClasses     map[uint32]map[string]bool
	useClassesByID map[uint32]map[byte]bool
	classPrefixes  map[byte]string
}

// NewStore initializes a new empty Item store.
func NewStore() *Store {
	return &Store{
		useFunctions:   make(map[string]ItemUseFunction),
		randomOptions:  make(map[string]RandomOptionEntry),
		containers:     make(map[string]TreasureContainer),
		itemClasses:    make(map[uint16]uint8),
		itemsByID:      make(map[uint16]*ItemInfo),
		itemsByName:    make(map[string]*ItemInfo),
		useEffects:     make(map[string]*ItemUseEffect),
		useClasses:     make(map[uint32]map[string]bool),
		useClassesByID: make(map[uint32]map[byte]bool),
		classPrefixes:  make(map[byte]string),
	}
}

// LoadDir loads all 4 item JSON files from the designated directory.
func (s *Store) LoadDir(dir string) error {
	// 1. ItemOptions.json
	optData, err := os.ReadFile(filepath.Join(dir, "ItemOptions.json"))
	if err != nil {
		return fmt.Errorf("read ItemOptions.json: %w", err)
	}
	var loadedOptions []ItemOptionEntry
	if err := json.Unmarshal(optData, &loadedOptions); err != nil {
		return fmt.Errorf("unmarshal ItemOptions.json: %w", err)
	}

	// 2. ItemUseFunction.json
	useData, err := os.ReadFile(filepath.Join(dir, "ItemUseFunction.json"))
	if err != nil {
		return fmt.Errorf("read ItemUseFunction.json: %w", err)
	}
	loadedUse := make(map[string]ItemUseFunction)
	if err := json.Unmarshal(useData, &loadedUse); err != nil {
		return fmt.Errorf("unmarshal ItemUseFunction.json: %w", err)
	}

	// 3. RandomOptionTable.json
	randData, err := os.ReadFile(filepath.Join(dir, "RandomOptionTable.json"))
	if err != nil {
		return fmt.Errorf("read RandomOptionTable.json: %w", err)
	}
	loadedRand := make(map[string]RandomOptionEntry)
	if err := json.Unmarshal(randData, &loadedRand); err != nil {
		return fmt.Errorf("unmarshal RandomOptionTable.json: %w", err)
	}

	// 4. TreasureReward.json
	treasData, err := os.ReadFile(filepath.Join(dir, "TreasureReward.json"))
	if err != nil {
		return fmt.Errorf("read TreasureReward.json: %w", err)
	}
	var loadedContainers []TreasureContainer
	if err := json.Unmarshal(treasData, &loadedContainers); err != nil {
		return fmt.Errorf("unmarshal TreasureReward.json: %w", err)
	}

	// Normalize lookups to case-insensitive
	normUse := make(map[string]ItemUseFunction, len(loadedUse))
	for k, v := range loadedUse {
		normUse[strings.ToLower(k)] = v
	}

	normRand := make(map[string]RandomOptionEntry, len(loadedRand))
	for k, v := range loadedRand {
		normRand[strings.ToLower(k)] = v
	}

	normContainers := make(map[string]TreasureContainer, len(loadedContainers))
	for _, c := range loadedContainers {
		normContainers[strings.ToLower(c.ContainerID)] = c
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.options = loadedOptions
	s.useFunctions = normUse
	s.randomOptions = normRand
	s.containers = normContainers

	return nil
}

// GetUseFunction returns the use function configuration for an item (case-insensitive).
func (s *Store) GetUseFunction(itemID string) (*ItemUseFunction, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn, ok := s.useFunctions[strings.ToLower(itemID)]
	if !ok {
		return nil, false
	}
	return &fn, true
}

// GetRandomOption returns the random stat rules for a drop item (case-insensitive).
func (s *Store) GetRandomOption(dropItemIndex string) (*RandomOptionEntry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.randomOptions[strings.ToLower(dropItemIndex)]
	if !ok {
		return nil, false
	}
	return &entry, true
}

// GetContainer returns a treasure container and its reward contents (case-insensitive).
func (s *Store) GetContainer(containerID string) (*TreasureContainer, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.containers[strings.ToLower(containerID)]
	if !ok {
		return nil, false
	}
	return &c, true
}

// Options returns all option degrees and their distribution weights.
func (s *Store) Options() []ItemOptionEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	res := make([]ItemOptionEntry, len(s.options))
	copy(res, s.options)
	return res
}

// LoadItemInfoSHN loads official item definitions from ItemInfo.shn on disk.
func (s *Store) LoadItemInfoSHN(filePath string) error {
	file, err := shn.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read %s: %w", filePath, err)
	}
	return s.LoadItemInfoFromSHN(file)
}

// LoadItemInfoFromSHN loads official item definitions from a pre-parsed ItemInfo.shn.
func (s *Store) LoadItemInfoFromSHN(file *shn.File) error {
	if file == nil {
		return fmt.Errorf("nil ItemInfo SHN file")
	}

	classes := make(map[uint16]uint8, file.RecordCount)
	byID := make(map[uint16]*ItemInfo, file.RecordCount)
	byName := make(map[string]*ItemInfo, file.RecordCount)

	for i := range file.Rows {
		row := &file.Rows[i]
		id := row.GetUint16("ID")
		inxName := strings.TrimSpace(row.GetString("InxName"))
		cls := uint8(row.GetInt("Class"))
		info := &ItemInfo{
			ID:               id,
			InxName:          inxName,
			Name:             strings.TrimSpace(row.GetString("Name")),
			SortOrder:        -1,
			Type:             uint32(row.GetInt("Type")),
			Class:            cls,
			MaxLot:           uint32(row.GetInt("MaxLot")),
			Equip:            uint8(row.GetInt("Equip")),
			ItemAuctionGroup: uint32(row.GetInt("ItemAuctionGroup")),
			ItemGradeType:    uint32(row.GetInt("ItemGradeType")),
			TwoHand:          row.GetByte("TwoHand") != 0,
			WeaponType:       row.GetByte("WeaponType"),
			ArmorType:        row.GetByte("ArmorType"),
			AtkSpeed:         uint32(row.GetInt("AtkSpeed")),
			DemandLv:         uint32(row.GetInt("DemandLv")),
			Grade:            uint32(row.GetInt("Grade")),
			MinWC:            uint32(row.GetInt("MinWC")),
			MaxWC:            uint32(row.GetInt("MaxWC")),
			AC:               uint32(row.GetInt("AC")),
			MinMA:            uint32(row.GetInt("MinMA")),
			MaxMA:            uint32(row.GetInt("MaxMA")),
			MR:               uint32(row.GetInt("MR")),
			TH:               uint32(row.GetInt("TH")),
			TB:               uint32(row.GetInt("TB")),
			WCRate:           uint32(row.GetInt("WCRate")),
			MARate:           uint32(row.GetInt("MARate")),
			ACRate:           uint32(row.GetInt("ACRate")),
			MRRate:           uint32(row.GetInt("MRRate")),
			CriMinWc:         uint32(row.GetInt("CriMinWc")),
			CriMaxWc:         uint32(row.GetInt("CriMaxWc")),
			CriMinMa:         uint32(row.GetInt("CriMinMa")),
			CriMaxMa:         uint32(row.GetInt("CriMaxMa")),
			UseClass:         uint32(row.GetInt("UseClass")),
			BuyPrice:         uint32(row.GetInt("BuyPrice")),
			SellPrice:        uint32(row.GetInt("SellPrice")),
			BuyDemandLv:      row.GetByte("BuyDemandLv"),
			BuyFame:          uint32(row.GetInt("BuyFame")),
			BuyGToken:        uint32(row.GetInt("BuyGToken")),
			BuyGBCoin:        uint32(row.GetInt("BuyGBCoin")),
			UpLimit:          row.GetByte("UpLimit"),
			BasicUpInx:       row.GetUint16("BasicUpInx"),
			UpSucRatio:       row.GetUint16("UpSucRatio"),
			UpLuckRatio:      row.GetUint16("UpLuckRatio"),
			UpResource:       row.GetByte("UpResource"),
			AddUpInx:         row.GetUint16("AddUpInx"),
			ShieldAC:         uint32(row.GetInt("ShieldAC")),
			HitRatePlus:      uint32(row.GetInt("HitRatePlus")),
			EvaRatePlus:      uint32(row.GetInt("EvaRatePlus")),
			CriRate:          uint32(row.GetInt("CriRate")),
			MACriPlus:        uint32(row.GetInt("MACriPlus")),
			CriDamPlus:       uint32(row.GetInt("CriDamPlus")),
			MagCriDamPlus:    uint32(row.GetInt("MagCriDamPlus")),
			CriTB:            uint32(row.GetInt("CrlTB")),
			BTInx:            uint32(row.GetInt("BT_Inx")),
			TitleName:        strings.TrimSpace(row.GetString("TitleName")),
			ItemUseSkill:     strings.TrimSpace(row.GetString("ItemUseSkill")),
			SetItemIndex:     strings.TrimSpace(row.GetString("SetItemIndex")),
			ItemFunc:         uint32(row.GetInt("ItemFunc")),
		}
		classes[id] = cls
		byID[id] = info
		if inxName != "" {
			byName[strings.ToLower(inxName)] = info
		}
	}

	s.mu.Lock()
	s.itemClasses = classes
	s.itemsByID = byID
	s.itemsByName = byName
	s.mu.Unlock()

	return nil
}

// LoadInventoryDataSHN loads official inventory sorting and class eligibility data from disk.
func (s *Store) LoadInventoryDataSHN(itemInfoServerPath, itemSortPath, useClassTypeInfoPath, classNamePath string) error {
	itemSort, err := shn.ReadFile(itemSortPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", itemSortPath, err)
	}
	itemInfoServer, err := shn.ReadFile(itemInfoServerPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", itemInfoServerPath, err)
	}
	useClassInfo, err := shn.ReadFile(useClassTypeInfoPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", useClassTypeInfoPath, err)
	}
	classNameInfo, err := shn.ReadFile(classNamePath)
	if err != nil {
		return fmt.Errorf("read %s: %w", classNamePath, err)
	}
	return s.LoadInventoryDataFromSHN(itemInfoServer, itemSort, useClassInfo, classNameInfo)
}

// LoadInventoryDataFromSHN loads official inventory sorting and class eligibility data from pre-parsed SHN tables.
func (s *Store) LoadInventoryDataFromSHN(itemInfoServer, itemSort, useClassInfo, classNameInfo *shn.File) error {
	if itemInfoServer == nil || itemSort == nil || useClassInfo == nil || classNameInfo == nil {
		return fmt.Errorf("missing pre-parsed SHN table for inventory data")
	}

	sortOrder := make(map[string]int, itemSort.RecordCount)
	for i := range itemSort.Rows {
		row := &itemSort.Rows[i]
		name := strings.ToLower(strings.TrimSpace(row.GetString("ItemSort_Index")))
		if name != "" {
			sortOrder[name] = i
		}
	}

	type itemServerFlags struct {
		hasOrder               bool
		order                  int
		marketIndex            string
		city                   uint8
		vanishMs               uint32
		lootingMs              uint32
		dropRateKilledByMob    uint16
		dropRateKilledByPlayer uint16
		isetIndex              uint32
		kqItem                 bool
		pkKQUse                bool
		kqItemDrop             bool
		preventAttack          bool
	}
	itemOrders := make(map[uint16]itemServerFlags, itemInfoServer.RecordCount)
	for i := range itemInfoServer.Rows {
		row := &itemInfoServer.Rows[i]
		id := row.GetUint16("ID")
		category := strings.ToLower(strings.TrimSpace(row.GetString("ItemSort_Index")))
		order, ok := sortOrder[category]
		itemOrders[id] = itemServerFlags{
			hasOrder:               ok,
			order:                  order,
			marketIndex:            strings.TrimSpace(row.GetString("MarketIndex")),
			city:                   row.GetByte("City"),
			vanishMs:               row.GetUint32("Vanish"),
			lootingMs:              row.GetUint32("looting"),
			dropRateKilledByMob:    row.GetUint16("DropRateKilledByMob"),
			dropRateKilledByPlayer: row.GetUint16("DropRateKilledByPlayer"),
			isetIndex:              uint32(row.GetInt("ISET_Index")),
			kqItem:                 row.GetByte("KQItem") != 0,
			pkKQUse:                row.GetByte("PK_KQ_USE") != 0,
			kqItemDrop:             row.GetByte("KQ_Item_Drop") != 0,
			preventAttack:          row.GetByte("PreventAttack") != 0,
		}
	}

	classColumns := make([]string, 0, len(useClassInfo.Columns)-1)
	for _, column := range useClassInfo.Columns {
		if column.Name != "" && column.Name != "UseClass" {
			classColumns = append(classColumns, column.Name)
		}
	}
	useClasses := make(map[uint32]map[string]bool, useClassInfo.RecordCount)
	useClassesByID := make(map[uint32]map[byte]bool, useClassInfo.RecordCount)
	for i := range useClassInfo.Rows {
		row := &useClassInfo.Rows[i]
		useClass := uint32(row.GetInt("UseClass"))
		allowed := make(map[string]bool, len(classColumns))
		allowedByID := make(map[byte]bool, len(classColumns))
		for idx, class := range classColumns {
			canUse := row.GetByte(class) != 0
			allowed[strings.ToLower(class)] = canUse
			// En UseClassTypeInfo.shn las columnas son posicionales por ClassID (1=Fig, 2=Cfig, ..., 19=Warl, ..., 27=Sav).
			// ClassName.shn trunca acPrefix a 3 caracteres ("Cfi", "Hcl", "Har", "Wma", "War"), por lo que el índice posicional es la única fuente exacta.
			allowedByID[byte(idx+1)] = canUse
		}
		useClasses[useClass] = allowed
		useClassesByID[useClass] = allowedByID
	}

	classPrefixes := make(map[byte]string, classNameInfo.RecordCount)
	for i := range classNameInfo.Rows {
		row := &classNameInfo.Rows[i]
		classID := row.GetByte("ClassID")
		prefix := strings.TrimSpace(row.GetString("acPrefix"))
		if prefix != "" && prefix != "-" {
			classPrefixes[classID] = prefix
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for id, flags := range itemOrders {
		if info, ok := s.itemsByID[id]; ok {
			if flags.hasOrder {
				info.SortOrder = flags.order
			}
			info.MarketIndex = flags.marketIndex
			info.City = flags.city
			info.VanishMs = flags.vanishMs
			info.LootingMs = flags.lootingMs
			info.DropRateKilledByMob = flags.dropRateKilledByMob
			info.DropRateKilledByPlayer = flags.dropRateKilledByPlayer
			info.ISETIndex = flags.isetIndex
			info.KQItem = flags.kqItem
			info.PKKQUse = flags.pkKQUse
			info.KQItemDrop = flags.kqItemDrop
			info.PreventAttack = flags.preventAttack
		}
	}
	s.useClasses = useClasses
	s.useClassesByID = useClassesByID
	s.classPrefixes = classPrefixes
	return nil
}

// CanUseItemByClassID checks eligibility using the official ClassName class ID.
func (s *Store) CanUseItemByClassID(itemID uint16, classID byte) (bool, bool) {
	if s == nil {
		return false, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	info, ok := s.itemsByID[itemID]
	if !ok {
		return false, false
	}
	if byID, ok := s.useClassesByID[info.UseClass]; ok {
		if allowed, ok := byID[classID]; ok {
			return allowed, true
		}
	}
	prefix, ok := s.classPrefixes[classID]
	if !ok {
		return false, false
	}
	classes, ok := s.useClasses[info.UseClass]
	if !ok {
		return false, false
	}
	allowed, ok := classes[strings.ToLower(prefix)]
	return allowed, ok
}

// LoadItemUseEffectSHN loads official consumable recovery/buff definitions from ItemUseEffect.shn on disk.
func (s *Store) LoadItemUseEffectSHN(filePath string) error {
	file, err := shn.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read %s: %w", filePath, err)
	}
	return s.LoadItemUseEffectFromSHN(file)
}

// LoadItemUseEffectFromSHN loads official consumable recovery/buff definitions from a pre-parsed ItemUseEffect.shn.
func (s *Store) LoadItemUseEffectFromSHN(file *shn.File) error {
	if file == nil {
		return fmt.Errorf("nil ItemUseEffect SHN file")
	}

	effects := make(map[string]*ItemUseEffect, file.RecordCount)
	for i := range file.Rows {
		row := &file.Rows[i]
		idx := strings.TrimSpace(row.GetString("ItemIndex"))
		if idx == "" {
			continue
		}
		effects[strings.ToLower(idx)] = &ItemUseEffect{
			ItemIndex:       idx,
			UseEffectA:      uint32(row.GetInt("UseEffectA")),
			UseValueA:       row.GetUint16("UseValueA"),
			UseEffectB:      uint32(row.GetInt("UseEffectB")),
			UseValueB:       row.GetUint16("UseValueB"),
			UseEffectC:      uint32(row.GetInt("UseEffectC")),
			UseValueC:       row.GetUint16("UseValueC"),
			UseAbstateName:  strings.TrimSpace(row.GetString("UseAbstateName")),
			UseAbstateIndex: uint32(row.GetInt("UseAbstateIndex")),
		}
	}

	s.mu.Lock()
	s.useEffects = effects
	s.mu.Unlock()

	return nil
}

// ItemCount returns the number of loaded ItemInfo definitions.
func (s *Store) ItemCount() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.itemsByID)
}

// GetItemInfo returns the full ItemInfo for a given itemID.
func (s *Store) GetItemInfo(itemID uint16) (*ItemInfo, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	info, ok := s.itemsByID[itemID]
	return info, ok
}

// GetItemInfoByName returns the full ItemInfo for a given InxName (case-insensitive).
func (s *Store) GetItemInfoByName(inxName string) (*ItemInfo, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	info, ok := s.itemsByName[strings.ToLower(strings.TrimSpace(inxName))]
	return info, ok
}

// GetItemUseEffect returns the consumable recovery/buff effect for an item InxName (case-insensitive).
func (s *Store) GetItemUseEffect(inxName string) (*ItemUseEffect, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	eff, ok := s.useEffects[strings.ToLower(strings.TrimSpace(inxName))]
	return eff, ok
}

// GetItemClass returns the official ItemClass for a given itemID.
func (s *Store) GetItemClass(itemID uint16) (uint8, bool) {
	if s == nil {
		return 0, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	cls, ok := s.itemClasses[itemID]
	return cls, ok
}

// GetItemAttrSize returns the base binary attribute payload size in bytes for an item (0 options).
func (s *Store) GetItemAttrSize(itemID uint16) int {
	cls, ok := s.GetItemClass(itemID)
	if !ok {
		return 4 // default fallback: Amount (4 bytes)
	}
	return CalcAttrSizeForClass(cls, 0)
}

// BuildItemAttr serializes the dynamic attribute byte slice for an item emulating iac_fill2buffer.
func (s *Store) BuildItemAttr(itemID uint16, amount uint32, opts []ItemStatOption, innerCount int) []byte {
	cls, ok := s.GetItemClass(itemID)
	if !ok {
		cls = 24 // default fallback: Class 24 (Amount, 4 bytes)
	}
	return BuildItemAttrBuffer(cls, amount, opts, innerCount)
}
