package zone

import (
	"encoding/binary"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Constantes de tipos en tItemOptions (sin colisionar con RandomOption 1..14 ni con p_Item_Upgrade IOT_NUMBER=0).
const (
	iotUpgradeGrade        int16 = 0
	iotFailCount           int16 = 510
	iotEndureEndTime       int16 = 511
	iotEndureGrade         int16 = 512
	iotHP                  int16 = 513
	iotIsPutOnBelonged     int16 = 514
	iotRandomChangeCount   int16 = 515
	iotRareFailCount       int16 = 516
	iotUseableDateTime     int16 = 517
	iotDeleteDateTime      int16 = 518
	iotAmount              int16 = 519
	iotChargedNumber       int16 = 520
	iotFurnitureKey        int16 = 521
	iotMoverGrade          int16 = 522
	iotMaxSocket           int16 = 523
	iotCreatedSocket       int16 = 524
	iotSocketGem0          int16 = 525
	iotSocketGem1          int16 = 526
	iotSocketGem2          int16 = 527
	iotSocketGemLot0       int16 = 528
	iotSocketGemLot1       int16 = 529
	iotSocketGemLot2       int16 = 530
	iotWPTitleID           int16 = 531
	iotWPLicenseMob        int16 = 532
	iotWPKillCount         int16 = 533
	iotPetID               int16 = 534
	iotPetRegNo            int16 = 535
	iotPetHungry           int16 = 536
	iotDuringRide          int16 = 537
	iotDuringPetSummon     int16 = 538
	iotCardStar            int16 = 539
	iotCardSerial          int16 = 540
	iotStrengthen          int16 = 541
	iotWPLicenseMob1       int16 = 542
	iotWPKillCount1        int16 = 543
	iotWPLicenseMob2       int16 = 544
	iotWPKillCount2        int16 = 545
	iotWPTitleGrade        int16 = 546
	iotRandomOptSlotBase   int16 = 600 // 600..607 -> (Type << 16) | Value
	iotAccUpgOptBase       int16 = 620 // 620..627 -> (Type << 16) | Value (Class 4 Amulet UpgradeOption, Zone.pdb ShineItemAttr_Amulet)
)

// ItemAttributeClass implementa los 62 métodos oficiales iac_* de Zone.pdb para
// codificación/decodificación binaria de atributos, mejora, durabilidad, montura, mascota, cofres y wptitle.
type ItemAttributeClass struct {
	ItemKey           int64
	ItemID            uint16
	ItemClass         uint8
	Lot               uint32
	Amount            uint32
	ChargedNumber     uint32
	Upgrade           uint8
	Strengthen        uint8
	FailCount         uint16
	RareFailCount     uint16
	Grade             uint8
	EndureGrade       uint8
	EndureEndTime     uint32
	HP                uint32
	Hungry            uint16
	UseableDateTime   uint32
	DeleteDateTime    uint32
	IsPutOnBelonged   bool
	RandomChangeCount uint16
	MaxSocket         uint8
	CreatedSocket     uint8
	SocketGems        [3]uint16
	SocketGemLots     [3]uint8
	DuringPetSummon   bool
	DuringRide        bool
	PetID             uint16
	PetName           string
	PetRegistNumber   uint32
	FurnitureKey      uint32
	StatOptions       []item.ItemStatOption
	AccUpgradeOptions []item.ItemStatOption // ShineItemAttr_Amulet::UpgradeOption (+0x0B, 25B)
	ChestItems        []uint64
	WPTitleID         uint16
	WPLicenseMob      uint16
	WPKillCount       uint32
	WPMobKills        [3]struct {
		MobID     uint16
		KillCount uint32
	}
	WPTitleGrade      uint8
	UserTitle         string // ShineItemAttr_Weapon::usertitle (+0x1B, 21B)
	CardStar          uint8
	CardSerial        uint32
}

// NewItemAttributeFromDB construye un ItemAttributeClass poblado desde un database.Item + tItemOptions.
func NewItemAttributeFromDB(it *database.Item, opts map[int16]int64, itemStore *item.Store) *ItemAttributeClass {
	iac := &ItemAttributeClass{}
	if it == nil {
		return iac
	}
	iac.ItemKey = it.ItemKey
	iac.ItemID = it.ItemID
	iac.Lot = uint32(it.Flags)
	if iac.Lot == 0 {
		iac.Lot = 1
	}
	if itemStore != nil {
		if cls, ok := itemStore.GetItemClass(it.ItemID); ok {
			iac.ItemClass = cls
		}
	}
	if opts == nil {
		return iac
	}
	if v, ok := opts[iotUpgradeGrade]; ok && v >= 0 {
		iac.Upgrade = uint8(v)
	}
	if v, ok := opts[iotStrengthen]; ok && v >= 0 {
		iac.Strengthen = uint8(v)
	}
	if v, ok := opts[iotFailCount]; ok {
		iac.FailCount = uint16(v)
	}
	if v, ok := opts[iotRareFailCount]; ok {
		iac.RareFailCount = uint16(v)
	}
	if v, ok := opts[iotEndureEndTime]; ok {
		iac.EndureEndTime = uint32(v)
	}
	if v, ok := opts[iotEndureGrade]; ok {
		iac.EndureGrade = uint8(v)
	}
	if v, ok := opts[iotHP]; ok {
		iac.HP = uint32(v)
	}
	if v, ok := opts[iotIsPutOnBelonged]; ok && v != 0 {
		iac.IsPutOnBelonged = true
	}
	if v, ok := opts[iotRandomChangeCount]; ok {
		iac.RandomChangeCount = uint16(v)
	}
	if v, ok := opts[iotUseableDateTime]; ok {
		iac.UseableDateTime = uint32(v)
	}
	if v, ok := opts[iotDeleteDateTime]; ok {
		iac.DeleteDateTime = uint32(v)
	}
	if v, ok := opts[iotAmount]; ok {
		iac.Amount = uint32(v)
	}
	if v, ok := opts[iotChargedNumber]; ok {
		iac.ChargedNumber = uint32(v)
	}
	if v, ok := opts[iotFurnitureKey]; ok {
		iac.FurnitureKey = uint32(v)
	}
	if v, ok := opts[iotMoverGrade]; ok {
		iac.Grade = uint8(v)
	}
	if v, ok := opts[iotMaxSocket]; ok {
		iac.MaxSocket = uint8(v)
	}
	if v, ok := opts[iotCreatedSocket]; ok {
		iac.CreatedSocket = uint8(v)
	}
	for i := 0; i < 3; i++ {
		if v, ok := opts[iotSocketGem0+int16(i)]; ok {
			iac.SocketGems[i] = uint16(v)
		}
		if v, ok := opts[iotSocketGemLot0+int16(i)]; ok {
			iac.SocketGemLots[i] = uint8(v)
		}
	}
	if v, ok := opts[iotWPTitleID]; ok {
		iac.WPTitleID = uint16(v)
	}
	if v, ok := opts[iotWPTitleGrade]; ok && v >= 0 {
		iac.WPTitleGrade = uint8(v)
	}
	if v, ok := opts[iotWPLicenseMob]; ok {
		iac.WPLicenseMob = uint16(v)
		iac.WPMobKills[0].MobID = uint16(v)
	} else if v, ok := opts[200]; ok && v > 0 {
		iac.WPLicenseMob = uint16(v)
		iac.WPMobKills[0].MobID = uint16(v)
	}
	if v, ok := opts[iotWPKillCount]; ok {
		iac.WPKillCount = uint32(v)
		iac.WPMobKills[0].KillCount = uint32(v)
	} else if v, ok := opts[201]; ok && v > 0 {
		iac.WPKillCount = uint32(v)
		iac.WPMobKills[0].KillCount = uint32(v)
	}
	if v, ok := opts[iotWPLicenseMob1]; ok && v > 0 {
		iac.WPMobKills[1].MobID = uint16(v)
	}
	if v, ok := opts[iotWPKillCount1]; ok && v > 0 {
		iac.WPMobKills[1].KillCount = uint32(v)
	}
	if v, ok := opts[iotWPLicenseMob2]; ok && v > 0 {
		iac.WPMobKills[2].MobID = uint16(v)
	}
	if v, ok := opts[iotWPKillCount2]; ok && v > 0 {
		iac.WPMobKills[2].KillCount = uint32(v)
	}
	if v, ok := opts[iotCardStar]; ok {
		iac.CardStar = uint8(v)
	}
	if v, ok := opts[iotCardSerial]; ok {
		iac.CardSerial = uint32(v)
	}
	if v, ok := opts[iotPetID]; ok {
		iac.PetID = uint16(v)
	}
	if v, ok := opts[iotPetRegNo]; ok {
		iac.PetRegistNumber = uint32(v)
	}
	if v, ok := opts[iotPetHungry]; ok {
		iac.Hungry = uint16(v)
	}
	if v, ok := opts[iotDuringRide]; ok && v != 0 {
		iac.DuringRide = true
	}
	if v, ok := opts[iotDuringPetSummon]; ok && v != 0 {
		iac.DuringPetSummon = true
	}

	// Leer RandomOptions guardadas en slots 600..607 primero
	for s := int16(0); s < 8; s++ {
		if encoded, ok := opts[iotRandomOptSlotBase+s]; ok && encoded > 0 {
			optType := uint8(encoded >> 16)
			optVal := uint16(encoded & 0xFFFF)
			iac.StatOptions = append(iac.StatOptions, item.ItemStatOption{Type: optType, Value: optVal})
		}
	}
	// Leer UpgradeOptions de Amulet (Class 4) guardadas en slots 620..627
	for s := int16(0); s < 8; s++ {
		if encoded, ok := opts[iotAccUpgOptBase+s]; ok && encoded > 0 {
			optType := uint8(encoded >> 16)
			optVal := uint16(encoded & 0xFFFF)
			iac.AccUpgradeOptions = append(iac.AccUpgradeOptions, item.ItemStatOption{Type: optType, Value: optVal})
		}
	}
	// Compatibilidad con opciones legacy guardadas directamente por tipo 1..14
	if len(iac.StatOptions) == 0 {
		for k := int16(1); k <= 14; k++ {
			if val, ok := opts[k]; ok && val > 0 {
				iac.StatOptions = append(iac.StatOptions, item.ItemStatOption{Type: uint8(k), Value: uint16(val)})
			}
		}
	}
	return iac
}

// === Los 62 Métodos Oficiales ItemAttributeClass (`iac_*` de Zone.pdb) ===

func (c *ItemAttributeClass) iac_ClearItemOptionUpgrade() {
	c.Upgrade = 0
}

func (c *ItemAttributeClass) iac_DropItemMake(itemID uint16, itemClass uint8, lot uint32, opts []item.ItemStatOption) {
	c.ItemID = itemID
	c.ItemClass = itemClass
	if lot == 0 {
		lot = 1
	}
	c.Lot = lot
	c.StatOptions = append([]item.ItemStatOption(nil), opts...)
}

func (c *ItemAttributeClass) iac_EndOfOption(idx int) bool {
	return idx < 0 || idx >= len(c.StatOptions)
}

func (c *ItemAttributeClass) iac_FindOption(optType uint8) (item.ItemStatOption, int, bool) {
	for i, o := range c.StatOptions {
		if o.Type == optType {
			return o, i, true
		}
	}
	return item.ItemStatOption{}, -1, false
}

// iac_FoodEat aplica restauración de comida/poción o alimento de mascota/montura sobre el ItemAttributeClass y devuelve energía/HP/SP ganados.
func (c *ItemAttributeClass) iac_FoodEat(feedAmount uint16) uint16 {
	const maxHungry = uint16(10000)
	if c.Hungry+feedAmount > maxHungry {
		c.Hungry = maxHungry
	} else {
		c.Hungry += feedAmount
	}
	return c.Hungry
}

func (c *ItemAttributeClass) iac_GetAmount() uint32            { return c.Amount }
func (c *ItemAttributeClass) iac_GetAttrSize() int             { return item.CalcAttrSizeForClass(c.ItemClass, c.attrInnerCount()) }
func (c *ItemAttributeClass) iac_GetChargedNumber() uint32     { return c.ChargedNumber }
func (c *ItemAttributeClass) iac_GetDeteleDateTime() uint32    { return c.DeleteDateTime }
func (c *ItemAttributeClass) iac_GetDuringPetSummon() bool     { return c.DuringPetSummon }
func (c *ItemAttributeClass) iac_GetDuringRide() bool          { return c.DuringRide }
func (c *ItemAttributeClass) iac_GetEndureEndTime() uint32     { return c.EndureEndTime }
func (c *ItemAttributeClass) iac_GetGrade() uint8              { return c.Grade }
func (c *ItemAttributeClass) iac_GetHP() uint32                { return c.HP }
func (c *ItemAttributeClass) iac_GetHungry() uint16            { return c.Hungry }
func (c *ItemAttributeClass) iac_GetIsPutOnBelonged() bool     { return c.IsPutOnBelonged }
func (c *ItemAttributeClass) iac_GetItemOptionStruct() []item.ItemStatOption {
	out := make([]item.ItemStatOption, len(c.StatOptions))
	copy(out, c.StatOptions)
	return out
}
func (c *ItemAttributeClass) iac_GetItemOptionUpgrade() uint8        { return c.Upgrade }
func (c *ItemAttributeClass) iac_GetLot() uint32                     { return c.Lot }
func (c *ItemAttributeClass) iac_GetPetID() uint16                   { return c.PetID }
func (c *ItemAttributeClass) iac_GetPetName() string                 { return c.PetName }
func (c *ItemAttributeClass) iac_GetPetRegistNumber() uint32         { return c.PetRegistNumber }
func (c *ItemAttributeClass) iac_GetRandomOptionChangeCount() uint16 { return c.RandomChangeCount }
func (c *ItemAttributeClass) iac_GetRareFailCount() uint16           { return c.RareFailCount }
func (c *ItemAttributeClass) iac_GetUseableDateTime() uint32         { return c.UseableDateTime }
func (c *ItemAttributeClass) iac_Getitemchest() []uint64             { return append([]uint64(nil), c.ChestItems...) }
func (c *ItemAttributeClass) iac_Getupgrade() uint8                  { return c.Upgrade }
func (c *ItemAttributeClass) iac_InvenStore(lot uint32)              { c.Lot += lot }
func (c *ItemAttributeClass) iac_ItemClass() uint8                   { return c.ItemClass }
func (c *ItemAttributeClass) iac_SetAmount(v uint32)                 { c.Amount = v }
func (c *ItemAttributeClass) iac_SetChargedNumber(v uint32)          { c.ChargedNumber = v }
func (c *ItemAttributeClass) iac_SetDeteleDateTime(v uint32)         { c.DeleteDateTime = v }
func (c *ItemAttributeClass) iac_SetDuringPetSummon(v bool)          { c.DuringPetSummon = v }
func (c *ItemAttributeClass) iac_SetDuringRide(v bool)               { c.DuringRide = v }
func (c *ItemAttributeClass) iac_SetEndTime(v uint32)                { c.UseableDateTime = v }
func (c *ItemAttributeClass) iac_SetEndureEndTime(v uint32)          { c.EndureEndTime = v }
func (c *ItemAttributeClass) iac_SetEndureGrade(v uint8)             { c.EndureGrade = v }
func (c *ItemAttributeClass) iac_SetFurnitureKey(v uint32)           { c.FurnitureKey = v }
func (c *ItemAttributeClass) iac_SetGrade(v uint8)                   { c.Grade = v }
func (c *ItemAttributeClass) iac_SetHP(v uint32)                     { c.HP = v }
func (c *ItemAttributeClass) iac_SetIsPutOnBelonged(v bool)          { c.IsPutOnBelonged = v }
func (c *ItemAttributeClass) iac_SetItemOptionUpgrade(v uint8)       { c.Upgrade = v }
func (c *ItemAttributeClass) iac_SetLot(v uint32)                    { c.Lot = v }
func (c *ItemAttributeClass) iac_SetPetID(v uint16)                  { c.PetID = v }
func (c *ItemAttributeClass) iac_SetPetName(v string)                { c.PetName = v }
func (c *ItemAttributeClass) iac_SetPetRegistNumber(v uint32)        { c.PetRegistNumber = v }
func (c *ItemAttributeClass) iac_SetRandomOptionChangeCount(v uint16) {
	c.RandomChangeCount = v
}
func (c *ItemAttributeClass) iac_SetRareFailCount(v uint16)  { c.RareFailCount = v }
func (c *ItemAttributeClass) iac_SetUseableDateTime(v uint32) { c.UseableDateTime = v }

func (c *ItemAttributeClass) iac_Setoption(optType uint8, val uint16) {
	for i := range c.StatOptions {
		if c.StatOptions[i].Type == optType {
			c.StatOptions[i].Value = val
			return
		}
	}
	if len(c.StatOptions) < 8 {
		c.StatOptions = append(c.StatOptions, item.ItemStatOption{Type: optType, Value: val})
	}
}

func (c *ItemAttributeClass) iac_StepGet() int {
	return len(c.StatOptions)
}

func (c *ItemAttributeClass) iac_charge(delta uint32) uint32 {
	c.ChargedNumber += delta
	return c.ChargedNumber
}

// iac_equipbriefinfo retorna el campo compacto de 1 byte de apariencia de equipo: (Upgrade & 0x0F).
func (c *ItemAttributeClass) iac_equipbriefinfo() uint8 {
	return c.Upgrade & 0x0F
}

func (c *ItemAttributeClass) attrInnerCount() int {
	if c.ItemClass == 15 {
		return len(c.ChestItems)
	}
	if c.ItemClass == 13 {
		return int(c.MaxSocket)
	}
	return len(c.StatOptions)
}

// iac_fill2buffer serializa ItemAttributeClass al formato binario exacto de Fiesta Online
// verificado 1:1 contra Zone.pdb y Fiesta.bin.asm (sub_668fc0 @ 0x00669000..0x00669a92).
func (c *ItemAttributeClass) iac_fill2buffer() []byte {
	buf := item.BuildItemAttrBuffer(c.ItemClass, c.Lot, c.StatOptions, c.attrInnerCount())
	if len(buf) == 0 {
		return buf
	}
	dt := c.DeleteDateTime
	if dt == 0 {
		dt = c.UseableDateTime
	}
	switch c.ItemClass {
	case 4: // Amulet / Ring (38 + 3*n, Zone.pdb ShineItemAttr_Amulet & Fiesta.bin.asm):
		// +0x00 deletetime(4B), +0x04 IsPutOnBelonged(4B), +0x08 upgrade(1B), +0x09 strengthen(1B),
		// +0x0A upgradefailcount(1B), +0x0B UpgradeOption(25B), +0x24 randomOptionChangedCount(1B), +0x25 option
		binary.LittleEndian.PutUint32(buf[0:4], dt)
		if c.IsPutOnBelonged {
			binary.LittleEndian.PutUint32(buf[4:8], 1)
		}
		buf[8] = c.Upgrade
		buf[9] = c.Strengthen
		buf[10] = uint8(c.FailCount)
		upgOpt := EncodeItemOptionsMap(c.AccUpgradeOptions)
		copy(buf[11:36], upgOpt[:])
		buf[36] = uint8(c.RandomChangeCount)
	case 5: // Weapon (65 + 3*n, Zone.pdb ShineItemAttr_Weapon & Fiesta.bin.asm):
		// +0x00 upgrade(1B), +0x01 strengthen(1B), +0x02 upgradefailcount(1B), +0x03 IsPutOnBelonged(4B),
		// +0x07 mobkills[3](3x6B, 0xFFFF vacío), +0x19 CharacterTitleMobID(2B), +0x1B usertitle(21B),
		// +0x30 gemSockets[3](3x3B: gemID 2B + restCount 1B), +0x39 maxSocket(1B), +0x3A createdSocket(1B),
		// +0x3B deletetime(4B), +0x3F randomOptionChangedCount(1B), +0x40 option
		buf[0] = c.Upgrade
		buf[1] = c.Strengthen
		buf[2] = uint8(c.FailCount)
		if c.IsPutOnBelonged {
			binary.LittleEndian.PutUint32(buf[3:7], 1)
		}
		// Fiesta.bin.asm 0x00520ca0..0x00520ce7 / 0x00522cbb..0x00522cd8:
		// 3 slots de WeaponTitle/License de 6B c/u en buf[7..12], buf[13..18], buf[19..24].
		// Centinela de slot vacío = 0xFFFF (BuildItemAttrBuffer ya los inicializa en 0xFFFF).
		for i := 0; i < 3; i++ {
			slotMob := c.WPMobKills[i].MobID
			slotKills := c.WPMobKills[i].KillCount
			if i == 0 && slotMob == 0 && c.WPLicenseMob != 0 && c.WPLicenseMob != 0xFFFF {
				slotMob = c.WPLicenseMob
				slotKills = c.WPKillCount
			}
			if slotMob != 0 && slotMob != 0xFFFF {
				off := 7 + i*6
				binary.LittleEndian.PutUint16(buf[off:off+2], slotMob)
				binary.LittleEndian.PutUint32(buf[off+2:off+6], slotKills)
			}
		}
		binary.LittleEndian.PutUint16(buf[25:27], c.WPTitleID)
		if c.UserTitle != "" {
			copy(buf[27:47], c.UserTitle)
			buf[47] = 0
		}
		for i := 0; i < 3; i++ {
			off := 48 + i*3
			binary.LittleEndian.PutUint16(buf[off:off+2], c.SocketGems[i])
			buf[off+2] = c.SocketGemLots[i]
		}
		buf[57] = c.MaxSocket
		buf[58] = c.CreatedSocket
		if dt != 0 && len(buf) >= 63 {
			binary.LittleEndian.PutUint32(buf[59:63], dt)
		}
		buf[63] = uint8(c.RandomChangeCount)
	case 6, 7, 8: // Armor, Shield, Boot (13 + 3*n, Zone.pdb ShineItemAttr_Armor/Shield/Boot):
		// +0x00 upgrade(1B), +0x01 strengthen(1B), +0x02 upgradefailcount(1B), +0x03 IsPutOnBelonged(4B),
		// +0x07 deletetime(4B), +0x0B randomOptionChangedCount(1B), +0x0C option
		buf[0] = c.Upgrade
		buf[1] = c.Strengthen
		buf[2] = uint8(c.FailCount)
		if c.IsPutOnBelonged {
			binary.LittleEndian.PutUint32(buf[3:7], 1)
		}
		if dt != 0 && len(buf) >= 11 {
			binary.LittleEndian.PutUint32(buf[7:11], dt)
		}
		buf[11] = uint8(c.RandomChangeCount)
	case 38: // Bracelet (13 + 3*n, Zone.pdb ShineItemAttr_Bracelet & Fiesta.bin.asm):
		// +0x00 deletetime(4B), +0x04 IsPutOnBelonged(4B), +0x08 upgrade(1B), +0x09 strengthen(1B),
		// +0x0A upgradefailcount(1B), +0x0B randomOptionChangedCount(1B), +0x0C option
		binary.LittleEndian.PutUint32(buf[0:4], dt)
		if c.IsPutOnBelonged {
			binary.LittleEndian.PutUint32(buf[4:8], 1)
		}
		buf[8] = c.Upgrade
		buf[9] = c.Strengthen
		buf[10] = uint8(c.FailCount)
		buf[11] = uint8(c.RandomChangeCount)
	case 10: // Decoration / Costume (8B, Zone.pdb ShineItemAttr_Decoration & ItemAttrCls_Decoration::iac_fill2buffer 0x0063E890)
		// +0x00 deletetime(4B), +0x04 IsPutOnBelonged(4B)
		binary.LittleEndian.PutUint32(buf[0:4], dt)
		if c.IsPutOnBelonged {
			binary.LittleEndian.PutUint32(buf[4:8], 1)
		}
	case 23: // Riding / Mover (19B, verificado en Zone.exe 0x0063E460..0x006400F0)
		// buf[0..1]=Hungry, buf[2..5]=DeleteDateTime(ShineDateTime), buf[6..7]=DuringRide(bit15),
		// buf[8..11]=IsPutOnBelonged, buf[12..15]=HP, buf[16]=Grade, buf[17..18]=RareFailCount
		binary.LittleEndian.PutUint16(buf[0:2], c.Hungry)
		binary.LittleEndian.PutUint32(buf[2:6], dt)
		if c.DuringRide {
			buf[7] |= 0x80 // bit 15 of word at buf[6..7] (0x0063F560: shr ax, 0xf)
		}
		if c.IsPutOnBelonged {
			binary.LittleEndian.PutUint32(buf[8:12], 1)
		}
		binary.LittleEndian.PutUint32(buf[12:16], c.HP)
		buf[16] = c.Grade
		binary.LittleEndian.PutUint16(buf[17:19], c.RareFailCount)
	case 29: // GBCoin (12B, Fiesta.bin.asm 0x006695d8: MOV EBX, 0xc -> 3 DWORDs)
		if len(buf) >= 12 {
			gbdt := c.UseableDateTime
			if gbdt == 0 {
				gbdt = ShineDateTimePermanent
			}
			binary.LittleEndian.PutUint32(buf[8:12], gbdt)
		}
	case 36: // Pet / Minimon (26B, Zone.exe 0x004D06D0/0x004D05F0/0x00517D00/0x0063F470)
		// buf[0..3]=PetRegistNumber (0xFFFFFFFF si nuevo), buf[4..7]=0xFFFFFFFF/DeleteDateTime,
		// buf[8..23]=PetName(16B), buf[24]=NUL, buf[25]=DuringPetSummon
		if c.PetRegistNumber > 0 {
			binary.LittleEndian.PutUint32(buf[0:4], c.PetRegistNumber)
		} else {
			binary.LittleEndian.PutUint32(buf[0:4], 0xFFFFFFFF)
		}
		if c.DeleteDateTime > 0 {
			binary.LittleEndian.PutUint32(buf[4:8], c.DeleteDateTime)
		} else {
			binary.LittleEndian.PutUint32(buf[4:8], 0xFFFFFFFF)
		}
		copy(buf[8:24], c.PetName)
		buf[24] = 0
		if c.DuringPetSummon {
			buf[25] = 1
		}
	case 2, 18, 24, 26, 27, 37: // 4-byte classes: DwrdLot(2), MiniHouseSkin(18), Amount(24), CostumWeapon(26), ActionItem(27), CostumShield(37)
		var val uint32
		switch c.ItemClass {
		case 18: // MiniHouseSkin: 4B = UseableDateTime (0 cuando aún no se activó; nunca escribir Lot=1 que el cliente interpreta como 1970 vencido)
			val = c.UseableDateTime
		case 26, 37: // CostumWeapon / CostumShield: 4B = EndureEndTime (0 si sin activar)
			val = c.EndureEndTime
		case 27: // ActionItem: 4B = DeleteDateTime / UseableDateTime (0 si sin activar)
			val = dt
		case 24: // AmountHP / AmountMP
			if c.Amount > 0 {
				val = c.Amount
			} else if c.ChargedNumber > 0 {
				val = c.ChargedNumber
			} else {
				val = c.Lot
			}
		default: // Class 2 (DwrdLot)
			val = c.Lot
		}
		binary.LittleEndian.PutUint32(buf[0:4], val)
	case 9: // Furniture (36B, Zone.exe 0x0063E3E0/0x0063E400/0x0063FD30/0x0063FF40)
		// buf[1..2]=FurnitureKey, buf[3..6]=DeleteDateTime, buf[23..26]=EndureEndTime, buf[27]=EndureGrade
		binary.LittleEndian.PutUint16(buf[1:3], uint16(c.FurnitureKey))
		binary.LittleEndian.PutUint32(buf[3:7], c.DeleteDateTime)
		binary.LittleEndian.PutUint32(buf[23:27], c.EndureEndTime)
		buf[27] = c.EndureGrade
	case 31: // CardCollect (5B, Zone.pdb & Fiesta.bin.asm 0x006698f7): buf[0..3]=SerialNumber(4B), buf[4]=Star(1B)
		if len(buf) >= 5 {
			binary.LittleEndian.PutUint32(buf[0:4], c.CardSerial)
			buf[4] = c.CardStar
		}
	}
	return buf
}

// iac_fill2struct deserializa un buffer binario de atributo en los campos de ItemAttributeClass.
func (c *ItemAttributeClass) iac_fill2struct(buf []byte) bool {
	if len(buf) == 0 {
		return c.ItemClass == 17 || c.ItemClass == 32
	}
	switch c.ItemClass {
	case 4:
		if len(buf) < 38 {
			return false
		}
		c.DeleteDateTime = binary.LittleEndian.Uint32(buf[0:4])
		c.UseableDateTime = c.DeleteDateTime
		c.IsPutOnBelonged = binary.LittleEndian.Uint32(buf[4:8]) != 0
		c.Upgrade = buf[8]
		c.Strengthen = buf[9]
		c.FailCount = uint16(buf[10])
		c.AccUpgradeOptions = parseOptionList(buf[11], buf[12:36])
		c.RandomChangeCount = uint16(buf[36])
		return c.parseTailOptions(buf[37], buf[38:])
	case 5:
		if len(buf) < 65 {
			return false
		}
		c.Upgrade = buf[0]
		c.Strengthen = buf[1]
		c.FailCount = uint16(buf[2])
		c.IsPutOnBelonged = binary.LittleEndian.Uint32(buf[3:7]) != 0
		if lic := binary.LittleEndian.Uint16(buf[7:9]); lic != 0xFFFF {
			c.WPLicenseMob = lic
			c.WPKillCount = binary.LittleEndian.Uint32(buf[9:13])
		} else {
			c.WPLicenseMob = 0
			c.WPKillCount = 0
		}
		c.WPTitleID = binary.LittleEndian.Uint16(buf[25:27])
		c.UserTitle = strings.TrimRight(string(buf[27:48]), "\x00")
		for i := 0; i < 3; i++ {
			off := 48 + i*3
			c.SocketGems[i] = binary.LittleEndian.Uint16(buf[off : off+2])
			c.SocketGemLots[i] = buf[off+2]
		}
		c.MaxSocket = buf[57]
		c.CreatedSocket = buf[58]
		c.DeleteDateTime = binary.LittleEndian.Uint32(buf[59:63])
		c.UseableDateTime = c.DeleteDateTime
		c.RandomChangeCount = uint16(buf[63])
		return c.parseTailOptions(buf[64], buf[65:])
	case 6, 7, 8:
		if len(buf) < 13 {
			return false
		}
		c.Upgrade = buf[0]
		c.Strengthen = buf[1]
		c.FailCount = uint16(buf[2])
		c.IsPutOnBelonged = binary.LittleEndian.Uint32(buf[3:7]) != 0
		c.DeleteDateTime = binary.LittleEndian.Uint32(buf[7:11])
		c.UseableDateTime = c.DeleteDateTime
		c.RandomChangeCount = uint16(buf[11])
		return c.parseTailOptions(buf[12], buf[13:])
	case 38:
		if len(buf) < 13 {
			return false
		}
		c.DeleteDateTime = binary.LittleEndian.Uint32(buf[0:4])
		c.UseableDateTime = c.DeleteDateTime
		c.IsPutOnBelonged = binary.LittleEndian.Uint32(buf[4:8]) != 0
		c.Upgrade = buf[8]
		c.Strengthen = buf[9]
		c.FailCount = uint16(buf[10])
		c.RandomChangeCount = uint16(buf[11])
		return c.parseTailOptions(buf[12], buf[13:])
	case 9:
		if len(buf) < 36 {
			return false
		}
		c.FurnitureKey = uint32(binary.LittleEndian.Uint16(buf[1:3]))
		c.DeleteDateTime = binary.LittleEndian.Uint32(buf[3:7])
		c.EndureEndTime = binary.LittleEndian.Uint32(buf[23:27])
		c.EndureGrade = buf[27]
		return true
	case 10:
		if len(buf) < 8 {
			return false
		}
		c.DeleteDateTime = binary.LittleEndian.Uint32(buf[0:4])
		c.UseableDateTime = c.DeleteDateTime
		c.IsPutOnBelonged = binary.LittleEndian.Uint32(buf[4:8]) != 0
		return true
	case 31:
		if len(buf) < 5 {
			return false
		}
		c.CardSerial = binary.LittleEndian.Uint32(buf[0:4])
		c.CardStar = buf[4]
		return true
	case 0, 11, 12, 14, 16, 19, 20, 22, 25, 28, 33, 34, 39:
		c.Lot = uint32(buf[0])
		return true
	case 29: // GBCoin (12B, Fiesta.bin.asm 0x006695d8)
		if len(buf) < 12 {
			return false
		}
		c.UseableDateTime = binary.LittleEndian.Uint32(buf[8:12])
		return true
	case 1, 3, 21, 35:
		if len(buf) < 2 {
			return false
		}
		c.Lot = uint32(binary.LittleEndian.Uint16(buf[0:2]))
		return true
	case 2, 18, 24, 26, 27, 37:
		if len(buf) < 4 {
			return false
		}
		v := binary.LittleEndian.Uint32(buf[0:4])
		c.Lot = v
		if c.ItemClass == 26 || c.ItemClass == 37 {
			c.EndureEndTime = v
		} else if c.ItemClass == 18 {
			c.UseableDateTime = v
		} else if c.ItemClass == 27 {
			c.DeleteDateTime = v
		} else if c.ItemClass == 24 {
			c.Amount = v
		}
		return true
	case 23:
		if len(buf) < 19 {
			return false
		}
		c.Hungry = binary.LittleEndian.Uint16(buf[0:2])
		c.DeleteDateTime = binary.LittleEndian.Uint32(buf[2:6])
		c.UseableDateTime = c.DeleteDateTime
		c.DuringRide = (binary.LittleEndian.Uint16(buf[6:8]) >> 15) != 0
		c.IsPutOnBelonged = binary.LittleEndian.Uint32(buf[8:12]) != 0
		c.HP = binary.LittleEndian.Uint32(buf[12:16])
		c.Grade = buf[16]
		c.RareFailCount = binary.LittleEndian.Uint16(buf[17:19])
		return true
	case 36:
		if len(buf) < 26 {
			return false
		}
		reg := binary.LittleEndian.Uint32(buf[0:4])
		if reg != 0xFFFFFFFF {
			c.PetRegistNumber = reg
		} else {
			c.PetRegistNumber = 0
		}
		dt := binary.LittleEndian.Uint32(buf[4:8])
		if dt != 0xFFFFFFFF {
			c.DeleteDateTime = dt
		}
		c.PetName = strings.TrimRight(string(buf[8:24]), "\x00")
		c.DuringPetSummon = buf[25] != 0
		return true
	default:
		return true
	}
}

func parseOptionList(flag uint8, tail []byte) []item.ItemStatOption {
	n := int(flag >> 1)
	if n <= 0 || len(tail) < n*3 {
		return nil
	}
	out := make([]item.ItemStatOption, 0, n)
	for i := 0; i < n; i++ {
		off := i * 3
		out = append(out, item.ItemStatOption{
			Type:  tail[off],
			Value: binary.LittleEndian.Uint16(tail[off+1 : off+3]),
		})
	}
	return out
}

func (c *ItemAttributeClass) parseTailOptions(flag uint8, tail []byte) bool {
	n := int(flag >> 1)
	if len(tail) < n*3 {
		return false
	}
	c.StatOptions = parseOptionList(flag, tail)
	return true
}

func (c *ItemAttributeClass) iac_islotitem() bool {
	return c.ItemClass <= 3 || c.ItemClass == 11 || c.ItemClass == 12 || c.ItemClass == 14 || c.ItemClass == 16
}

func (c *ItemAttributeClass) iac_itemcreate(itemID uint16, itemClass uint8, lot uint32) {
	c.ItemID = itemID
	c.ItemClass = itemClass
	if lot == 0 {
		lot = 1
	}
	c.Lot = lot
}

func (c *ItemAttributeClass) iac_wptitle_Getlicencemob() uint16 { return c.WPLicenseMob }
func (c *ItemAttributeClass) iac_wptitle_Gettitle() uint16      { return c.WPTitleID }
func (c *ItemAttributeClass) iac_wptitle_Setlicense(mobID uint16) {
	c.WPLicenseMob = mobID
}
func (c *ItemAttributeClass) iac_wptitle_Settitle(titleID uint16) {
	c.WPTitleID = titleID
}
func (c *ItemAttributeClass) iac_wptitle_mobkilladd(delta uint32) uint32 {
	c.WPKillCount += delta
	return c.WPKillCount
}

// buildItemAttrFromDB serializa un ítem con todas sus opciones DB en []byte para red.
func (h *Handler) buildItemAttrFromDB(it *database.Item) []byte {
	if it == nil {
		return nil
	}
	var opts map[int16]int64
	if h.charRepo != nil && it.ItemKey > 0 {
		opts, _ = h.charRepo.GetItemOptions(it.ItemKey)
	}
	iac := NewItemAttributeFromDB(it, opts, h.itemStore)
	if iac.ItemClass == 36 && iac.PetRegistNumber > 0 && iac.PetName == "" && h.charRepo != nil {
		if pd, err := h.charRepo.GetPetInfo(int(iac.PetRegistNumber)); err == nil && pd != nil {
			iac.PetName = pd.PetName
		}
	}
	if iac.ItemClass == 5 && iac.UserTitle == "" && (iac.WPTitleID > 0 || iac.WPLicenseMob > 0) && h.charRepo != nil && it.ItemKey > 0 {
		if txt, err := h.charRepo.GetWeaponTitleText(it.ItemKey); err == nil && txt != "" {
			iac.UserTitle = txt
		}
	}
	return iac.iac_fill2buffer()
}

// buildItemPacketInform construye un bloque [datasize(1B = 2+len(attr)) | itemid(2B) | attr].
func (h *Handler) buildItemPacketInform(it *database.Item) []byte {
	if it == nil || it.ItemID == 0 || it.ItemID == 0xFFFF {
		return nil
	}
	attr := h.buildItemAttrFromDB(it)
	out := make([]byte, 3+len(attr))
	out[0] = byte(2 + len(attr))
	binary.LittleEndian.PutUint16(out[1:3], it.ItemID)
	copy(out[3:], attr)
	return out
}

// buildItemInlineAttr serializa iti_fill2buffer_union (`itemid(2B) | attr`) sin byte datasize inicial,
// usado por PROTO_NC_TRADE_OPPOSITUPBOARD_CMD (0x4C10), BoothItemList SELL y BoothItemInfo.
func (h *Handler) buildItemInlineAttr(it *database.Item) []byte {
	if it == nil || it.ItemID == 0 || it.ItemID == 0xFFFF {
		return nil
	}
	attr := h.buildItemAttrFromDB(it)
	out := make([]byte, 2+len(attr))
	binary.LittleEndian.PutUint16(out[0:2], it.ItemID)
	copy(out[2:], attr)
	return out
}

// buildItemPacketInformWithLoc construye un PROTO_ITEMPACKET_INFORM oficial de ias_FillBufferItem:
// [0] datasize (= 4 + len(attr)) | [1..2] location ((box<<10)|slot) | [3..4] itemid | [5..] attr.
func (h *Handler) buildItemPacketInformWithLoc(box uint8, slot int16, it *database.Item) []byte {
	if it == nil || it.ItemID == 0 || it.ItemID == 0xFFFF {
		return nil
	}
	attr := h.buildItemAttrFromDB(it)
	loc := (uint16(box) << 10) | (uint16(slot) & 0x03FF)
	out := make([]byte, 5+len(attr))
	out[0] = byte(4 + len(attr))
	binary.LittleEndian.PutUint16(out[1:3], loc)
	binary.LittleEndian.PutUint16(out[3:5], it.ItemID)
	copy(out[5:], attr)
	return out
}

// buildFixed103ItemInfo rellena el buffer fijo de 103 bytes usado en Repurchase (`SHINE_ITEM_STRUCT`)
// según so_ply_SellItemList_Insert (Zone.exe VA 0x00537B24..0x00537B51 -> iti_fill2buffer_union: 2B itemID + attr sin byte datasize).
func (h *Handler) buildFixed103ItemInfo(it *database.Item) [103]byte {
	var out [103]byte
	raw := h.buildItemInlineAttr(it)
	if len(raw) > 103 {
		raw = raw[:103]
	}
	copy(out[:], raw)
	return out
}

// syncPlayerMoney persiste y notifica PROTO_NC_CHAR_CENCHANGE_CMD (0x1033) al cliente.
func (h *Handler) syncPlayerMoney(player *ZonePlayer) {
	if player == nil || player.Char == nil {
		return
	}
	if h.charRepo != nil {
		_ = h.charRepo.SaveCharMoney(player.Char.ID, player.Char.TCharacterState.Money)
	}
	if player.Client != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CENCHANGE_CMD)
		pw.WriteUint64(uint64(player.Char.TCharacterState.Money))
		_ = player.Client.SendPacket(pw)
	}
}

// addItemToInventory crea o apila un ítem en el inventario (box=9) y notifica PROTO_NC_ITEM_CELLCHANGE_CMD.
func (h *Handler) addItemToInventory(player *ZonePlayer, itemID uint16, lot uint32, opts []item.ItemStatOption) (*database.Item, bool) {
	if player == nil || player.Char == nil || h.charRepo == nil || itemID == 0 || itemID == 0xFFFF {
		return nil, false
	}
	if lot == 0 {
		lot = 1
	}
	maxLot := uint32(1)
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(itemID); ok && info != nil && info.MaxLot > 0 {
			maxLot = info.MaxLot
		}
	}
	// Intentar apilar si MaxLot > 1 y no tiene opciones personalizadas
	if maxLot > 1 && len(opts) == 0 {
		items, err := h.charRepo.GetCharacterItems(player.Char.ID)
		if err == nil {
			for _, existing := range items {
				if existing != nil && existing.StorageType == 9 && existing.ItemID == itemID {
					curLot := uint32(existing.Flags)
					if curLot == 0 {
						curLot = 1
					}
					if curLot+lot <= maxLot {
						existing.Flags = int32(curLot + lot)
						_ = h.charRepo.UpdateItemFlags(existing.ItemKey, int(existing.Flags))
						if player.Client != nil {
							h.sendCellChange(player.Client, 9, existing.Storage, existing, 0xFFFF)
						}
						return existing, true
					}
				}
			}
		}
	}
	slot, ok := h.findFreeInvenSlot(player.Char.ID)
	if !ok {
		return nil, false
	}
	newIt := &database.Item{
		StorageType: 9,
		Owner:       player.Char.ID,
		Storage:     slot,
		ItemID:      itemID,
		Flags:       int32(lot),
	}
	if err := h.charRepo.CreateItem(newIt); err != nil {
		return nil, false
	}
	h.initItemDefaultOptions(newIt)
	for i, opt := range opts {
		if i >= 8 {
			break
		}
		encoded := (int64(opt.Type) << 16) | int64(opt.Value)
		_ = h.charRepo.SetItemOption(newIt.ItemKey, iotRandomOptSlotBase+int16(i), encoded)
	}
	if player.Client != nil {
		h.sendCellChangeFull(player.Client, 9, slot, newIt, 0xFFFF)
	}
	return newIt, true
}

// sendCellChangeFull envía PROTO_NC_ITEM_CELLCHANGE_CMD / EQUIPCHANGE_CMD usando buildItemAttrFromDB completo.
func (h *Handler) sendCellChangeFull(client interface{ SendPacket(*protocol.PacketWriter) error }, box uint8, slot int16, it *database.Item, exchange uint16) {
	if client == nil {
		return
	}
	if box == 8 {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIPCHANGE_CMD)
		pw.WriteUint16(exchange)
		pw.WriteByte(byte(slot))
		if it == nil || it.ItemID == 0xFFFF {
			pw.WriteUint16(0xFFFF)
		} else {
			pw.WriteUint16(it.ItemID)
			pw.WriteBytes(h.buildItemAttrFromDB(it))
		}
		_ = client.SendPacket(pw)
		return
	}
	loc := (uint16(box) << 10) | (uint16(slot) & 0x03FF)
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_CELLCHANGE_CMD)
	pw.WriteUint16(exchange)
	pw.WriteUint16(loc)
	if it == nil || it.ItemID == 0xFFFF {
		pw.WriteUint16(0xFFFF)
	} else {
		pw.WriteUint16(it.ItemID)
		pw.WriteBytes(h.buildItemAttrFromDB(it))
	}
	_ = client.SendPacket(pw)
}

// consumeItemUnits consume `qty` unidades de un ítem (decrementa Flags o elimina de DB y envía CellChange).
func (h *Handler) consumeItemUnits(player *ZonePlayer, it *database.Item, qty uint32) bool {
	if player == nil || it == nil || h.charRepo == nil || qty == 0 {
		return false
	}
	curLot := uint32(it.Flags)
	if curLot == 0 {
		curLot = 1
	}
	if curLot < qty {
		return false
	}
	if curLot == qty {
		if err := h.charRepo.DeleteItem(it.ItemKey); err != nil {
			return false
		}
		h.sendCellChangeFull(player.Client, it.StorageType, it.Storage, nil, 0xFFFF)
		return true
	}
	it.Flags = int32(curLot - qty)
	if err := h.charRepo.UpdateItemFlags(it.ItemKey, int(it.Flags)); err != nil {
		return false
	}
	h.sendCellChangeFull(player.Client, it.StorageType, it.Storage, it, 0xFFFF)
	return true
}

// === Caches y Consultas SHN de la Fase 14 ===

type BelongRule struct {
	PutOnBelonged bool
	NoDrop        bool
	NoSell        bool
	NoStorage     bool
	NoTrade       bool
	NoDelete      bool
}

type phase14SHNCache struct {
	mu             sync.RWMutex
	belongInit     bool
	belongRules    map[int]BelongRule
	belongByItemID map[uint16]BelongRule
	itemShopLots   map[string]uint32
	itemMoneyCost  map[string]struct {
		MoneyIdx string
		MoneyLot uint16
	}
	marketSubTypes map[string]uint32
}

var p14Cache phase14SHNCache

func (h *Handler) getSHN(name string) *shn.File {
	if h == nil || h.dataStore == nil {
		return nil
	}
	return h.dataStore.GetSHN(name)
}

func (h *Handler) getBelongRule(itemID uint16) BelongRule {
	if h == nil || h.dataStore == nil {
		return BelongRule{}
	}
	p14Cache.mu.RLock()
	ready := p14Cache.belongInit
	if ready {
		rule := p14Cache.belongByItemID[itemID]
		p14Cache.mu.RUnlock()
		return rule
	}
	p14Cache.mu.RUnlock()

	itemInfoSHN := h.getSHN("ItemInfo")
	belongTbl := h.getSHN("BelongTypeInfo")
	if itemInfoSHN == nil || belongTbl == nil {
		return BelongRule{}
	}

	p14Cache.mu.Lock()
	if !p14Cache.belongInit {
		p14Cache.belongRules = make(map[int]BelongRule, len(belongTbl.Rows))
		for _, r := range belongTbl.Rows {
			k := r.GetInt("BT_Inx")
			p14Cache.belongRules[k] = BelongRule{
				PutOnBelonged: r.GetInt("PutOnBelonged") != 0,
				NoDrop:        r.GetInt("NoDrop") != 0,
				NoSell:        r.GetInt("NoSell") != 0,
				NoStorage:     r.GetInt("NoStorage") != 0,
				NoTrade:       r.GetInt("NoTrade") != 0,
				NoDelete:      r.GetInt("NoDelete") != 0,
			}
		}
		p14Cache.belongByItemID = make(map[uint16]BelongRule, len(itemInfoSHN.Rows))
		for _, r := range itemInfoSHN.Rows {
			bt := r.GetInt("BT_Inx")
			if bt == 0 {
				continue
			}
			if rule, ok := p14Cache.belongRules[bt]; ok {
				p14Cache.belongByItemID[r.GetUint16("ID")] = rule
			}
		}
		p14Cache.belongInit = true
	}
	rule := p14Cache.belongByItemID[itemID]
	p14Cache.mu.Unlock()
	return rule
}

func (h *Handler) isItemBound(it *database.Item) bool {
	if it == nil {
		return false
	}
	if h.charRepo != nil && it.ItemKey > 0 {
		opts, err := h.charRepo.GetItemOptions(it.ItemKey)
		if err == nil && opts[iotIsPutOnBelonged] != 0 {
			return true
		}
	}
	return false
}

// isChargedItemDuringUse porta ItemGroupClassifier::igc_ChargedDuringUse (Zone.exe @ 0x00490630):
// devuelve true si un ítem Cash/Charged (ItemGradeType == 4) ya tiene temporizador activado en tItemOptions.
func (h *Handler) isChargedItemDuringUse(it *database.Item) bool {
	if h == nil || it == nil || it.ItemKey <= 0 || h.charRepo == nil || h.itemStore == nil {
		return false
	}
	info, ok := h.itemStore.GetItemInfo(it.ItemID)
	if !ok || info == nil || !h.isItemChargedGrade(info.InxName) {
		return false
	}
	opts, err := h.charRepo.GetItemOptions(it.ItemKey)
	if err != nil || len(opts) == 0 {
		return false
	}
	return opts[iotUseableDateTime] != 0 || opts[iotDeleteDateTime] != 0 || opts[iotEndureEndTime] != 0
}

func (h *Handler) getShopBundleLot(inxName string) uint32 {
	tbl := h.getSHN("ItemShop")
	if tbl == nil || inxName == "" {
		return 1
	}
	if row := tbl.FindRow("InxName", inxName); row != nil {
		if lot := row.GetUint32("Lot"); lot > 0 {
			return lot
		}
	}
	return 1
}

func (h *Handler) getMarketSearchType(inxName string) uint32 {
	if h == nil || inxName == "" {
		return 0
	}
	mktTbl := h.getSHN("MarketSearchInfo")
	if mktTbl == nil {
		return 0
	}
	var subType int
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfoByName(inxName); ok && info != nil {
			subType = int(info.ItemAuctionGroup)
		}
	}
	if subType <= 0 {
		if iiTbl := h.getSHN("ItemInfo"); iiTbl != nil {
			if row := iiTbl.FindRow("InxName", inxName); row != nil {
				subType = row.GetInt("ItemAuctionGroup")
			}
		}
	}
	if subType <= 0 {
		return 0
	}
	if mRow := mktTbl.FindRowInt("AuctionSubType", int64(subType)); mRow != nil {
		return uint32(mRow.GetInt("MarketSearchType"))
	}
	return 0
}

// encodeSHNDateTimestamp codifica la fecha actual + días en formato compacto uint32 compatible con ShineDateTime.
// isItemChargedGrade devuelve true si el ítem tiene ItemGradeType == 4 (IGT_CHARGED) en ItemInfo.shn.
// En el cliente oficial (Fiesta.bin.asm 0x0051dd02 / 0x006d286d), los ítems temporales con ItemGradeType == 4
// nacen con DateTime = 0 (sin activar) y empiezan a contar recién en el primer equip/uso.
func (h *Handler) isItemChargedGrade(inxName string) bool {
	if h == nil || inxName == "" {
		return false
	}
	if tbl := h.getSHN("ItemInfo"); tbl != nil {
		if row := tbl.FindRow("InxName", inxName); row != nil {
			return row.GetInt("ItemGradeType") == 4
		}
	}
	return false
}

// initItemDefaultOptions inicializa opciones temporales/durabilidad/cantidad por defecto
// al crear un ítem en DB (ChargedEffect.shn, MoverMain.shn, ItemInfo.MaxLot para Class 24, Hungry para Class 23/36).
func (h *Handler) initItemDefaultOptions(it *database.Item) {
	if h == nil || it == nil || it.ItemKey <= 0 || h.charRepo == nil || h.itemStore == nil {
		return
	}
	info, ok := h.itemStore.GetItemInfo(it.ItemID)
	if !ok || info == nil {
		return
	}
	now := time.Now()
	isCharged := h.isItemChargedGrade(info.InxName)

	// 1. ChargedEffect.shn: duración de ítems temporales en formato oficial ShineDateTime (Zone.exe 0x0063E510).
	// Los ítems con ItemGradeType == 4 (Cash/Charged) nacen con DateTime = 0 y se activan al primer equip/uso.
	if tbl := h.getSHN("ChargedEffect"); tbl != nil && info.InxName != "" {
		if row := tbl.FindRow("ItemID", info.InxName); row != nil {
			keepHours := int(row.GetUint16("KeepTime_Hour"))
			effEnum := row.GetUint32("EffectEnum")
			effVal := row.GetUint16("EffectValue")
			if !isCharged && keepHours > 0 && (effEnum == 9 || effEnum == 28 || info.Class == 9 || info.Class == 10 || info.Class == 18 || info.Class == 26 || info.Class == 27 || info.Class == 36 || info.Class == 37) {
				sdt := EncodeShineDateTime(now.Add(time.Duration(keepHours) * time.Hour))
				_ = h.charRepo.SetItemOption(it.ItemKey, iotUseableDateTime, int64(sdt))
				_ = h.charRepo.SetItemOption(it.ItemKey, iotDeleteDateTime, int64(sdt))
				if info.Class == 9 || info.Class == 26 || info.Class == 37 {
					_ = h.charRepo.SetItemOption(it.ItemKey, iotEndureEndTime, int64(sdt))
				}
			} else if effEnum == 28 && effVal > 0 && (info.Class == 26 || info.Class == 37) {
				_ = h.charRepo.SetItemOption(it.ItemKey, iotEndureEndTime, int64(effVal))
			}
		}
	}

	// 2. Class 23 (Riding / Mover): DurationHour desde MoverItem.shn -> MoverMain.shn + Hungry inicial desde MoverHG.shn / Riding.shn
	if info.Class == 23 {
		initHungry := int64(1000)
		if hg, hasHG := h.lookupMoverHG(info.InxName); hasHG {
			if hg.CreateHG > 0 {
				initHungry = int64(hg.CreateHG)
			} else if hg.MaxHG > 0 {
				initHungry = int64(hg.MaxHG)
			}
		} else if ridTbl := h.getSHN("Riding"); ridTbl != nil {
			if row := ridTbl.FindRow("ItemID", info.InxName); row != nil {
				if ih := row.GetUint16("InitHgauge"); ih > 0 {
					initHungry = int64(ih)
				} else if mg := row.GetUint16("HGauge"); mg > 0 {
					initHungry = int64(mg)
				}
			}
		}
		_ = h.charRepo.SetItemOption(it.ItemKey, iotPetHungry, initHungry)
		durationHours := h.lookupMoverDurationHours(info.InxName)
		if durationHours > 0 {
			if !isCharged {
				sdt := EncodeShineDateTime(now.Add(time.Duration(durationHours) * time.Hour))
				_ = h.charRepo.SetItemOption(it.ItemKey, iotUseableDateTime, int64(sdt))
				_ = h.charRepo.SetItemOption(it.ItemKey, iotDeleteDateTime, int64(sdt))
			}
		} else {
			_ = h.charRepo.SetItemOption(it.ItemKey, iotDeleteDateTime, int64(ShineDateTimePermanent))
		}
	}

	// 3. Class 24 (AmountHP / AmountMP): capacidad inicial desde ItemInfo.MaxLot o ItemUseEffect.UseValueA
	if info.Class == 24 {
		amount := uint32(info.MaxLot)
		if amount == 0 {
			if eff, hasEff := h.itemStore.GetItemUseEffect(info.InxName); hasEff && eff != nil && eff.UseValueA > 0 {
				amount = uint32(eff.UseValueA)
			}
		}
		if amount > 0 {
			_ = h.charRepo.SetItemOption(it.ItemKey, iotAmount, int64(amount))
		}
	}

	// 4. Class 36 (Pet / Minimon): Hungry inicial 10000
	if info.Class == 36 {
		_ = h.charRepo.SetItemOption(it.ItemKey, iotPetHungry, 10000)
	}

	// 5. Class 5 (Weapon): sockets iniciales desde EnchantSocketRate.shn (iod_GetSocketCount @ 0x005C7FD0)
	//    solo si el ítem todavía no tiene iotMaxSocket persistido.
	if info.Class == 5 {
		existingOpts, _ := h.charRepo.GetItemOptions(it.ItemKey)
		if existingOpts[iotMaxSocket] == 0 {
			if maxSock := h.rollWeaponMaxSockets(uint8(info.ItemGradeType)); maxSock > 0 {
				_ = h.charRepo.SetItemOption(it.ItemKey, iotMaxSocket, int64(maxSock))
			}
		}
	}
}

// activateTimedItemIfNeeded inicia el contador de expiración (ShineDateTime) de un ítem temporal
// Charged (ItemGradeType == 4) en su primer equip/uso si todavía tenía DateTime == 0.
func (h *Handler) activateTimedItemIfNeeded(it *database.Item) bool {
	if h == nil || it == nil || it.ItemKey <= 0 || h.charRepo == nil || h.itemStore == nil {
		return false
	}
	info, ok := h.itemStore.GetItemInfo(it.ItemID)
	if !ok || info == nil {
		return false
	}
	if opts, err := h.charRepo.GetItemOptions(it.ItemKey); err == nil {
		if opts[iotUseableDateTime] > 0 || opts[iotDeleteDateTime] > 0 {
			return false // ya activado o permanente
		}
	}
	hours := 0
	if info.Class == 23 {
		hours = h.lookupMoverDurationHours(info.InxName)
	}
	if hours == 0 {
		if tbl := h.getSHN("ChargedEffect"); tbl != nil && info.InxName != "" {
			if row := tbl.FindRow("ItemID", info.InxName); row != nil {
				keepHours := int(row.GetUint16("KeepTime_Hour"))
				effEnum := row.GetUint32("EffectEnum")
				if keepHours > 0 && (effEnum == 9 || effEnum == 28 || info.Class == 9 || info.Class == 10 || info.Class == 18 || info.Class == 23 || info.Class == 26 || info.Class == 27 || info.Class == 36 || info.Class == 37) {
					hours = keepHours
				}
			}
		}
	}
	if hours <= 0 {
		return false
	}
	sdt := EncodeShineDateTime(time.Now().Add(time.Duration(hours) * time.Hour))
	_ = h.charRepo.SetItemOption(it.ItemKey, iotUseableDateTime, int64(sdt))
	_ = h.charRepo.SetItemOption(it.ItemKey, iotDeleteDateTime, int64(sdt))
	if info.Class == 9 || info.Class == 26 || info.Class == 37 {
		_ = h.charRepo.SetItemOption(it.ItemKey, iotEndureEndTime, int64(sdt))
	}
	return true
}

// lookupMoverDurationHours busca DurationHour en MoverItem.shn -> MoverMain.shn para un InxName de Mover.
func (h *Handler) lookupMoverDurationHours(itemInx string) int {
	if h == nil || itemInx == "" {
		return 0
	}
	moverInx := itemInx
	if miTbl := h.getSHN("MoverItem"); miTbl != nil {
		if row := miTbl.FindRow("ItemIDX", itemInx); row != nil {
			if idx := strings.TrimSpace(row.GetString("MoverIDX")); idx != "" {
				moverInx = idx
			}
		}
	}
	if mmTbl := h.getSHN("MoverMain"); mmTbl != nil {
		if row := mmTbl.FindRow("MoverIDX", moverInx); row != nil {
			return int(row.GetUint16("DurationHour"))
		}
	}
	return 0
}

// ShineDateTimePermanent es el centinela oficial de duración infinita en Zone.exe (0x0063E530: 2255-12-31 23:59).
const ShineDateTimePermanent uint32 = 0x76BBECFF

// EncodeShineDateTime empaqueta un time.Time al bitfield oficial ShineDateTime (32 bits)
// verificado bit a bit en ItemAttributeClass::iac_SetEndTime (Zone.exe VA 0x0063E510):
//   - bits  0..7  (8b): year - 2000
//   - bits  8..12 (5b): month (1..12)
//   - bits 13..18 (6b): day (1..31)
//   - bits 19..24 (6b): hour (0..23)
//   - bits 25..30 (6b): minute (0..59)
func EncodeShineDateTime(t time.Time) uint32 {
	if t.IsZero() {
		return ShineDateTimePermanent
	}
	if t.Year() < 2255 {
		t = t.Local()
	}
	yr := t.Year() - 2000
	if yr < 0 {
		yr = 0
	}
	if yr > 255 {
		yr = 255
	}
	v := uint32(t.Minute() & 0x3F)
	v = (v << 6) | uint32(t.Hour()&0x3F)
	v = (v << 6) | uint32(t.Day()&0x3F)
	v = v << 13
	v |= (uint32(t.Month()) << 8) & 0x1F00
	v |= uint32(uint8(yr))
	return v
}

// DecodeShineDateTime decodifica un bitfield ShineDateTime (32 bits) en time.Time.
// Devuelve (zero, false) si es 0 o ShineDateTimePermanent (0x76BBECFF).
func DecodeShineDateTime(v uint32) (time.Time, bool) {
	if v == 0 || v == ShineDateTimePermanent {
		return time.Time{}, false
	}
	yr := int(v&0xFF) + 2000
	mo := int((v >> 8) & 0x1F)
	dy := int((v >> 13) & 0x3F)
	hr := int((v >> 19) & 0x3F)
	mn := int((v >> 25) & 0x3F)
	if mo < 1 || mo > 12 || dy < 1 || dy > 31 || hr > 23 || mn > 59 {
		return time.Time{}, false
	}
	return time.Date(yr, time.Month(mo), dy, hr, mn, 0, 0, time.Local), true
}

// isShineDateTimeExpired evalúa si un valor guardado en tItemOptions (ShineDateTime oficial o Unix epoch legacy) venció.
func isShineDateTimeExpired(raw int64, now time.Time) bool {
	if raw <= 0 {
		return false
	}
	u := uint32(raw)
	if u == ShineDateTimePermanent {
		return false
	}
	// Si decodifica como ShineDateTime válido dentro del rango operativo (2000..2100), comparar como ShineDateTime
	if dt, ok := DecodeShineDateTime(u); ok && dt.Year() >= 2000 && dt.Year() <= 2100 {
		return now.After(dt)
	}
	return now.Unix() > raw
}

// isItemExpired devuelve true si el ítem tiene iotUseableDateTime o iotDeleteDateTime vencido.
func (h *Handler) isItemExpired(it *database.Item) bool {
	if h == nil || it == nil || it.ItemKey <= 0 || h.charRepo == nil {
		return false
	}
	opts, err := h.charRepo.GetItemOptions(it.ItemKey)
	if err != nil || len(opts) == 0 {
		return false
	}
	now := time.Now()
	if ts, ok := opts[iotUseableDateTime]; ok && ts > 0 {
		if isShineDateTimeExpired(ts, now) {
			return true
		}
	}
	if ts, ok := opts[iotDeleteDateTime]; ok && ts > 0 {
		if isShineDateTimeExpired(ts, now) {
			return true
		}
	}
	return false
}

// tickExpiredInventoryItems vence y remueve automáticamente ítems caducados en Box 8 (Equip) y Box 9 (Inven).
func (h *Handler) tickExpiredInventoryItems(player *ZonePlayer, now time.Time) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	items, err := h.charRepo.GetCharacterItems(player.Char.ID)
	if err != nil || len(items) == 0 {
		return
	}
	equipChanged := false
	for _, it := range items {
		if it == nil || (it.StorageType != 8 && it.StorageType != 9) {
			continue
		}
		if !h.isItemExpired(it) {
			continue
		}
		box := it.StorageType
		slot := it.Storage
		_ = h.charRepo.DeleteItem(it.ItemKey)
		if player.Client != nil {
			h.sendCellChangeFull(player.Client, box, slot, nil, 0xFFFF)
		}
		if box == 8 {
			equipChanged = true
			h.broadcastEquipAppearance(player, byte(slot), 0xFFFF, 0)
		}
	}
	if equipChanged {
		h.syncPlayerEquipsAndStats(player)
	}
}

func encodeShineEndTimeDays(baseTS uint32, addDays uint32) uint32 {
	now := uint32(time.Now().Unix())
	if baseTS > now {
		return baseTS + addDays*86400
	}
	return now + addDays*86400
}

// encodeSHNDateTimeDummy helper exported for tests
func EncodeItemOptionsMap(opts []item.ItemStatOption) [25]byte {
	var out [25]byte
	n := len(opts)
	if n > 8 {
		n = 8
	}
	out[0] = byte((n << 1) | 1)
	for i := 0; i < n; i++ {
		off := 1 + i*3
		out[off] = opts[i].Type
		binary.LittleEndian.PutUint16(out[off+1:off+3], opts[i].Value)
	}
	return out
}
