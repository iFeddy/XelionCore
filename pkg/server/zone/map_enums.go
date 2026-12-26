package zone

// Enums oficiales 1:1 verificados en re/pdo/Zone.pdb y re/XelZone.exe para el subsistema de Mapas,
// BlockInfo, Puertas, StateField e Instance Dungeons.

// FIELD_MAP_TYPE (Zone.pdb: FieldOption::FieldAttr+0x36 KingdomQuestMap, enviado en PROTO_NC_MAP_FIELD_ATTRIBUTE_CMD 0x1827).
type FIELD_MAP_TYPE uint32

const (
	FMT_NORMAL          FIELD_MAP_TYPE = 0
	FMT_KINGDOMQUEST    FIELD_MAP_TYPE = 1
	FMT_MINIHOUSE       FIELD_MAP_TYPE = 2
	FMT_INSTANCEDUNGEON FIELD_MAP_TYPE = 3
	FMT_TUTORIAL        FIELD_MAP_TYPE = 4
	FMT_MAX             FIELD_MAP_TYPE = 5
)

// ID_LEVEL_TYPE (Zone.pdb: MapClusterManager::InstanceMap+0x4C, enviado en PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD 0x182C y 0xA40C/0xA40D).
type ID_LEVEL_TYPE uint32

const (
	ILT_EASY   ID_LEVEL_TYPE = 0
	ILT_NORMAL ID_LEVEL_TYPE = 1
	ILT_HARD   ID_LEVEL_TYPE = 2
	ILT_MAX    ID_LEVEL_TYPE = 3
)

// ModeIDLvType (Zone.pdb: FieldLvCondition.shn / InstanceDungeon.json ModeIDLv).
type ModeIDLvType uint32

const (
	MIL_EASY         ModeIDLvType = 0
	MIL_NORMAL       ModeIDLvType = 1
	MIL_HARD         ModeIDLvType = 2
	MAX_MODEIDLVTYPE ModeIDLvType = 3
)

// InstanceDungeonCategory (Zone.pdb: INSTANCE_DUNGEON::CATEGORY, MapClusterManager::InstanceMap+0x48).
type InstanceDungeonCategory int32

const (
	CATEGORY_CLASSIC    InstanceDungeonCategory = -1
	CATEGORY_PARTY      InstanceDungeonCategory = 0
	CATEGORY_GUILD      InstanceDungeonCategory = 1
	CATEGORY_INDIVIDUAL InstanceDungeonCategory = 2
	CATEGORY_RAID       InstanceDungeonCategory = 3
)

// EnterMapErr (Zone.pdb: FieldContainer::ENTER_MAP_ERR, retornado por fc_CanEnterIndun @ 0x004624D0).
type EnterMapErr int32

const (
	ENTER_MAP_ERR_NONE                EnterMapErr = 0
	ENTER_MAP_ERR_DATA_NULL           EnterMapErr = 1
	ENTER_MAP_ERR_LEVEL_LIMIT         EnterMapErr = 2
	ENTER_MAP_ERR_PARTY_LIMIT         EnterMapErr = 3
	ENTER_MAP_ERR_NEED_PARTY_OR_QUEST EnterMapErr = 4
	ENTER_MAP_ERR_NEED_RAID           EnterMapErr = 5
	ENTER_MAP_ERR_NEED_ITEM           EnterMapErr = 6
)

// DoorAction (Zone.pdb: MapBlock::DoorAction, usado en mdbe_DoorAction @ 0x0049E080 y 0x5C06).
type DoorAction byte

const (
	DA_CLOSE DoorAction = 0
	DA_OPEN  DoorAction = 1
	DA_BREAK DoorAction = 2
)

// FM_MarkingError (Zone.pdb: FieldMap::FM_MarkingError).
type FM_MarkingError int32

const (
	FM_MARKSUCCESS FM_MarkingError = 0
	FM_MAPNOTEXIST FM_MarkingError = 1
	FM_OTHERMAP    FM_MarkingError = 2
	FM_BLOCKED     FM_MarkingError = 3
)

// WarpResult (Zone.pdb: FieldMap::WarpResult).
type WarpResult int32

const (
	WR_NOBLOCK WarpResult = 0
	WR_BLOCKED WarpResult = 1
	WR_TOOLONG WarpResult = 2
)

// StateSetType (Zone.pdb: StateField.shn StateSet).
type StateSetType uint8

const (
	SST_NOT_HERE     StateSetType = 0
	SST_SET_HERE     StateSetType = 1
	MAX_STATESETTYPE StateSetType = 2
)
