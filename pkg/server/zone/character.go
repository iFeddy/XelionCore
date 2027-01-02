package zone

import (
	"math"
	"math/rand"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/classparam"
	"github.com/iFeddy/XelionCore/pkg/data/combat"
	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// ItemSlot identifiers matching official server equipment slots.
const (
	Slot_None          byte = 0
	Slot_Helm          byte = 1
	Slot_CostumeHelm   byte = 2
	Slot_Necklace      byte = 6
	Slot_Armor         byte = 7
	Slot_CostumeArmor  byte = 8
	Slot_Wing          byte = 9
	Slot_Weapon2       byte = 10
	Slot_CostumeShield byte = 11
	Slot_Weapon        byte = 12
	Slot_CostumeWeapon byte = 13
	Slot_Ring          byte = 15
	Slot_Ring2         byte = 16
	Slot_Tail          byte = 18
	Slot_Pants         byte = 19
	Slot_CostumePants  byte = 20
	Slot_Boots         byte = 21
	Slot_CostumeBoots  byte = 22
	Slot_Earings       byte = 23
	Slot_Mask          byte = 24
	Slot_Minimon1      byte = 25
	Slot_Glasses       byte = 26
	Slot_Hat           byte = 27
	Slot_Pet           byte = 28 // Minimon2
	Slot_AccShield     byte = 29
	Slot_CosEffect     byte = 17

	// 10.7.2 Omamori talisman & Vanity / Permanent Costume overlay slots (Box 8, 30..44)
	Slot_Omamori        byte = 30
	Slot_VanityHat      byte = 31 // mirrors 27 (Hat)
	Slot_VanityGlasses  byte = 32 // mirrors 26 (Glasses)
	Slot_VanityMask     byte = 33 // mirrors 24 (Mask)
	Slot_VanityBack     byte = 34 // mirrors 9  (Wing/Back)
	Slot_VanityArmor    byte = 35 // mirrors 8  (CostumeArmor)
	Slot_VanityPants    byte = 36 // mirrors 20 (CostumePants)
	Slot_VanityBoots    byte = 37 // mirrors 22 (CostumeBoots)
	Slot_VanityMinimon1 byte = 38 // mirrors 25 (Minimon1)
	Slot_VanityTail     byte = 39 // mirrors 18 (Tail)
	Slot_VanityMinimon2 byte = 40 // mirrors 28 (Minimon2)
	Slot_VanityEffect   byte = 41 // mirrors 17 (CosEffect)
	Slot_VanityBow      byte = 42 // mirrors 11 (CostumeShield / CosBow)
	Slot_VanityWeapon   byte = 43 // mirrors 13 (CostumeWeapon)
	Slot_VanityShield   byte = 44 // mirrors 29 (AccShield)
)

// IsVanitySlot indica si el slot de equipamiento (Box 8) corresponde a la capa visual Vanity (31..44).
func IsVanitySlot(slot byte) bool {
	return slot >= Slot_VanityHat && slot <= Slot_VanityShield
}

// VanityToClassicSlot retorna el slot clásico espejo de un slot Vanity (31..44), o 0 si no aplica.
// Mapeo verificado 1:1 en .rdata de fiesta-10.7.2/Fiesta.exe (0x00B3D8F0..0x00B3D910, 0x006337B3..0x006337C5).
func VanityToClassicSlot(slot byte) byte {
	switch slot {
	case Slot_VanityHat:
		return Slot_Hat
	case Slot_VanityGlasses:
		return Slot_Glasses
	case Slot_VanityMask:
		return Slot_Mask
	case Slot_VanityBack:
		return Slot_Wing
	case Slot_VanityArmor:
		return Slot_CostumeArmor
	case Slot_VanityPants:
		return Slot_CostumePants
	case Slot_VanityBoots:
		return Slot_CostumeBoots
	case Slot_VanityMinimon1:
		return Slot_Minimon1
	case Slot_VanityTail:
		return Slot_Tail
	case Slot_VanityMinimon2:
		return Slot_Pet
	case Slot_VanityEffect:
		return Slot_CosEffect
	case Slot_VanityBow:
		return Slot_CostumeShield
	case Slot_VanityWeapon:
		return Slot_CostumeWeapon
	case Slot_VanityShield:
		return Slot_AccShield
	default:
		return 0
	}
}

// ClassicToVanitySlot retorna el slot Vanity espejo de un slot de costume clásico, o 0 si no aplica.
func ClassicToVanitySlot(slot byte) byte {
	switch slot {
	case Slot_Hat:
		return Slot_VanityHat
	case Slot_Glasses:
		return Slot_VanityGlasses
	case Slot_Mask:
		return Slot_VanityMask
	case Slot_Wing:
		return Slot_VanityBack
	case Slot_CostumeArmor:
		return Slot_VanityArmor
	case Slot_CostumePants:
		return Slot_VanityPants
	case Slot_CostumeBoots:
		return Slot_VanityBoots
	case Slot_Minimon1:
		return Slot_VanityMinimon1
	case Slot_Tail:
		return Slot_VanityTail
	case Slot_Pet:
		return Slot_VanityMinimon2
	case Slot_CosEffect:
		return Slot_VanityEffect
	case Slot_CostumeShield:
		return Slot_VanityBow
	case Slot_CostumeWeapon:
		return Slot_VanityWeapon
	case Slot_AccShield:
		return Slot_VanityShield
	default:
		return 0
	}
}

// JobToClassName mapea el ID oficial de las 27 clases del juego a su definición en data/World/ClassParam/.
func JobToClassName(job byte) string {
	switch job {
	case 1:
		return "Fighter"
	case 2:
		return "CleverFighter"
	case 3:
		return "Warrior"
	case 4:
		return "Gladiator"
	case 5:
		return "Knight"
	case 6:
		return "Cleric"
	case 7:
		return "HighCleric"
	case 8:
		return "Paladin"
	case 9:
		return "HolyKnight"
	case 10:
		return "Guardian"
	case 11:
		return "Archer"
	case 12:
		return "HawkArcher"
	case 13:
		return "Scout"
	case 14:
		return "SharpShooter"
	case 15:
		return "Ranger"
	case 16:
		return "Mage"
	case 17:
		return "WizMage"
	case 18:
		return "Enchanter"
	case 19:
		return "Warrock"
	case 20:
		return "Wizard"
	case 21:
		return "Joker"
	case 22:
		return "Chaser"
	case 23:
		return "Cruel"
	case 24:
		return "Closer"
	case 25:
		return "Assassin"
	case 26:
		return "Sentinel"
	case 27:
		return "Savior"
	default:
		return "Fighter"
	}
}

// JobToExpTableKey mapea el ID oficial de clase (1..27) a la clave de classStatPoints en ExpTable.json
// (paridad con CharClass::vtable[+0x38] en Zone.exe @ 0x0058BD76).
func JobToExpTableKey(job byte) string {
	switch job {
	case 1:
		return "fig"
	case 2:
		return "cfig"
	case 3:
		return "war"
	case 4:
		return "gla"
	case 5:
		return "kni"
	case 6:
		return "cle"
	case 7:
		return "hcle"
	case 8:
		return "pal"
	case 9:
		return "hol"
	case 10:
		return "gua"
	case 11:
		return "arc"
	case 12:
		return "harc"
	case 13:
		return "sco"
	case 14:
		return "sha"
	case 15:
		return "ran"
	case 16:
		return "mag"
	case 17:
		return "wmag"
	case 18:
		return "enc"
	case 19:
		return "warl"
	case 20:
		return "wiz"
	case 21:
		return "jok"
	case 22:
		return "chs"
	case 23:
		return "cru"
	case 24:
		return "cls"
	case 25:
		return "ass"
	case 26:
		return "sen"
	case 27:
		return "sav"
	default:
		return "fig"
	}
}

// PendingSkillCast representa una habilidad con CastTime > 0 en proceso de canalización en el tick de 100ms.
type PendingSkillCast struct {
	SkillID   uint16
	IsField   bool
	TargetObj uint16
	FldX      int32
	FldY      int32
	ExecuteAt time.Time
	IsMoving  bool
	HPCost    int
	SPCost    int
	LPCost    int
	EmpDmg    uint8
	EmpKeep   uint8
	EmpCool   uint8
	SkillDef  *SkillDef
}

// ZonePlayer representa a un jugador autenticado y activo en una instancia de ZoneServer.
type ZonePlayer struct {
	Client        *network.Client
	Char          *database.Character
	moneyMu       sync.Mutex // serializa mutaciones concurrentes de Money/ítems entre goroutines (Trade/Booth/Mail/GuildStorage)
	AccountID     int
	Username      string
	Admin         uint8
	CurrentMap    *ZoneMap
	MapObjectID   uint16
	WorldNo       byte
	State         byte // 1=Normal, 2=Player, 3=Dead, 4=Resting, 5=Vendor, 6=Mount
	Rotation      byte
	StonesHP         int16
	StonesSP         int16
	MaxStonesHP      int16
	MaxStonesSP      int16
	LastHPStoneUseAt time.Time // Cooldown oficial 7.0s (Zone.exe sp_HPStoneUse @ 0x0058925F: +0x46 ticks de 100ms)
	LastSPStoneUseAt time.Time // Cooldown oficial 7.0s (Zone.exe sp_SPStoneUse @ 0x00588B19: +0x46 ticks de 100ms)
	HPChangeOrder uint16
	MaxHP         int
	MaxSP         int
	Str           byte
	End           byte
	Dex           byte
	Int           byte
	Spr           byte
	LevelParam      classparam.LevelParam
	FreeBonus       combat.FreeStatBonusResult // Bonos de FreeStatTable.json por puntos repartidos (vtable[+0x468..+0x478] en Zone.exe)
	BonusStatPoints int                        // Puntos de atributo extra otorgados vía &statpoints <num>
	GMMaxHP         int                        // Override temporal de MaxHP vía &sethp (0 = fórmula oficial)
	GMMaxSP         int                        // Override temporal de MaxSP vía &setsp (0 = fórmula oficial)
	EquipMinWC    uint32
	EquipMaxWC    uint32
	EquipAC       uint32
	EquipMinMA    uint32
	EquipMaxMA    uint32
	EquipMR       uint32
	EquipTH       uint32
	EquipTB       uint32
	EquipMH       uint32
	EquipMB       uint32
	EquipStr      uint32
	EquipEnd      uint32
	EquipDex      uint32
	EquipInt      uint32
	EquipSpr      uint32
	EquipMaxHP         uint32
	EquipMaxSP         uint32
	EquipShieldAC      uint32
	EquipCriRate       uint32
	EquipMACriPlus     uint32
	EquipCriDamPlus    uint32
	EquipMagCriDamPlus uint32
	EquipCriTB         uint32
	EquipWCRate        int // ItemInfo.WCRate - 1000 acumulado (Zone.exe 0x004CAFBF)
	EquipMARate        int // ItemInfo.MARate - 1000 acumulado
	EquipACRate        int // ItemInfo.ACRate - 1000 acumulado
	EquipMRRate        int // ItemInfo.MRRate - 1000 acumulado
	EquipTHRate        int // GradeItemOption.ToHitRate - 1000 acumulado (Zone.exe 0x004CB113)
	EquipTBRate        int // GradeItemOption.ToBlockRate - 1000 acumulado (Zone.exe 0x004CB125)
	EquipResistPoison  uint32
	EquipResistDisease uint32
	EquipResistCurse   uint32
	EquipResistSpeed    uint32
	EquipDemandLvDown   uint32
	EquipMoveSpdRate    int // KQItem.shn MoveSpdRate acumulado en base 1000 (Zone.exe @ 0x004CB168, [ebx+0x133C])
	EquipAbsoluteAttack int // KQItem.shn AbsoluteAttack acumulado plano (Zone.exe @ 0x004CB172, [ebx+0x10C8])
	ItemActions         *ItemActionObserveManager
	// Bonificadores dinámicos acumulados por AbStates activos (SubAbstate.shn SAA_* oficial de Zone.pdb)
	AbStr           int
	AbStrRate       int
	AbCon           int
	AbConRate       int
	AbDex           int
	AbDexRate       int
	AbInt           int
	AbIntRate       int
	AbMen           int
	AbMenRate       int
	AbWC            int
	AbWCRate        int
	AbAC            int
	AbACRate        int
	AbMA            int
	AbMARate        int
	AbMR            int
	AbMRRate        int
	AbTH            int
	AbTHRate        int
	AbTB            int
	AbTBRate        int
	AbMH            int
	AbMHRate        int
	AbMB            int
	AbMBRate        int
	AbMaxHP         int
	AbMaxHPRate     int
	AbMaxSP         int
	AbMaxSPRate     int
	AbCritRate        int
	AbDamageRate      int
	AbDmgDownRate     int
	AbDotDmgDownRate  int
	AbMissRate        int
	AbPyImmuneRate    int
	AbMaImmuneRate    int
	AbShieldBlockRate int
	AbReflectRate     int
	AbHealRate        int
	AbHealAmountMod   int
	AbAddAllDotDmg    int
	AbAddBloodingDmg  int
	AbAddPoisonDmg    int
	AbSubAllDotDmg    int
	AbSubBloodingDmg  int
	AbSubPoisonDmg    int
	AbCastTimeMod     int
	IsHiddenSkill     bool
	AbCastDelayMs     int
	AbDelCastTime     bool
	AbIgnoreCoolTime  bool
	AbUseSPRate       int
	AbUseSPDown       int
	AbLPAmount        int
	AbMinHPFloor      int
	AbSpeedRate     int
	AbAtkSpeedRate  int
	AbExpRate       int
	AbDropRate      int
	AbResistPoison  int
	AbResistDisease int
	AbResistCurse   int
	AbResistGTI     int
	AbResistSpeed   int
	AbPolymorphID   uint16
	AbMetaAbilityID uint16
	// Identificadores sociales usados por auras GldAca / WedCpl (AbnormalStateElement*)
	GuildAcademyID      int64
	CouplePartnerCharID int64
	// PvP / Party / Guild / SubLayer (Zone.exe so_mobile_IsEnemy @ 0x00430570 y SubLayerInteract.txt)
	SubLayer             byte
	LayerMain            uint32
	PartyID              int
	PartyLootMode        byte
	PartyLootGrade       byte
	PartyLooterCharID    int
	RaidID               int
	RaidLootMode         byte
	RaidLootGrade        byte
	RaidLeaderCharID     int
	RaidLooterCharID     int
	HolyPromiseUpCharID  int
	GuildID              int
	GuildWarEnemyGuildID int
	DuelOpponentHandle   uint16
	IsPKer               bool
	// Áreas .aid activas en el mapa actual (FieldMap::fm_AreaEntry / fm_AreaLeave)
	ActiveAreas map[string]struct{}
	// Ubicaciones guardadas de Wing (0x1814/0x1816) y estado de TownPortal activo (0x181A)
	SavedWingLocations    map[byte]WingLocation
	HasActiveTownPortal   bool
	ActiveTownPortalGroup int
	ActiveTownPortalOwner uint16
	// Estado de Instance Dungeons (ModeIDGate 0xA40C/0xA40D, retorno seguro DB y métricas IndunRank 0xA412)
	ModeIDWaitState       bool
	PendingIndunNPCHandle uint16
	PreInstanceReturnMap  string
	PreInstanceReturnX    int
	PreInstanceReturnY    int
	IndunDamageDealt      uint64
	IndunDamageTaken      uint64
	IndunHealingDone      uint64
	ActiveQuestIDs        map[int]bool
	// Bonificadores de habilidades pasivas recalculados por cpl_RecalcParam (re/XelZone.exe @ 0x00445940)
	PassiveStats    PassiveParamContainer
	BaseLP          int
	MaxLP           int
	CurLP           int
	CurSoul         uint8
	MaxSoul         uint8
	SoulTargetHandle uint16
	LoginTime       time.Time
	LastWarpTime    time.Time

	// Campos de subsistemas de la Fase 11
	HideExceptMe bool
	TentID       uint16
	MoverHandle        uint16
	MoverSlot          uint8
	MoverSpeed         uint16
	MoverWalkSpeed     uint16
	ActiveRideItemID   uint16
	ActiveMoverItemKey int64
	ActiveMoverSlot    int16
	WalkSpeed          uint16
	RunSpeed           uint16
	// Interpolación server-side de movimiento (click-to-move / WASD)
	IsMoving      bool
	MoveWalk      bool
	MoveSpeed     uint16
	MovePosX      float64
	MovePosY      float64
	MoveDestX     float64
	MoveDestY     float64
	MoveUpdatedAt time.Time
	PrevExp       uint64
	NextExp       uint64
	GatheringObj      uint16
	GatheringExpireAt time.Time

	// Campos de subsistemas de la Fase 12 (Combate, Skills, AbState, PK)
	TargetHandle          uint16
	SecondaryTargetHandle uint16
	IsAutoAttacking       bool
	LastAttackTime        time.Time
	PendingCeaseFireAt    time.Time // CeaseFireSender diferido tras finalizar la animación de swing (Zone.exe 0x00566820)
	CastingSkillID        uint16
	CastingTargetHandle   uint16
	PendingCast           *PendingSkillCast
	CastingFieldX         int32
	CastingFieldY         int32
	CastingEndTime        time.Time
	NextCastIndex         uint16
	LearnedSkills         map[uint16]*database.CharacterSkill
	ToggleSkills          map[uint16]bool
	PendingMultiHits      []*PendingMultiHit
	SkillGroupBonuses     map[uint32]map[uint32]int
	SkillCooldowns        map[uint16]time.Time
	SkillGroupCooldowns   map[int]time.Time // Cooldowns compartidos por DlyGroupNum (ActiveSkill.shn)
	MoverSkillCooldowns   map[uint16]time.Time
	CrossCounterUntil     time.Time // SS_CROSSCOUNTER (34): postura activa de contraataque
	CrossCounterRate      int
	CrossCounterSkillID   uint16
	PendingRevive         bool
	PendingReviveRate     uint16
	ActiveStates          map[uint16]*ActiveAbState
	PKCount               int
	PKYellowTime          int
	LastSaveAt            time.Time
	RestTickCount         int
	HouseHPTickMs         uint32
	HouseSPTickMs         uint32

	// Campos de subsistemas de la Fase 13 (AutoPick, Títulos, RestExp)
	IsAutoPick               bool
	CurrentTitleType         byte
	CurrentTitleElement      byte
	CurrentTitleMobID        uint16
	ActiveTitleAbStateID     uint16    // AbState aplicado actualmente por CharacterTitleStateServer.shn
	LastTitleChangeAt        time.Time // Cooldown oficial sp_CharTitleChangeAvailable (Zone.exe @ 0x005608E0)
	RestExpBonusRate         int

	// Bonos activos del WeaponTitle equipado (WeaponTitleData.shn: MinAdd, MaxAdd, SP1..3)
	EquipWTMobID             uint16
	EquipWTGrade             uint8
	EquipWTMinAdd            uint16
	EquipWTMaxAdd            uint16
	EquipWTSP                [3]struct {
		Ref   uint8
		Type  uint16
		Value uint32
	}

	// Campos de subsistemas de la Fase 14 (Economía, Comercio, Booth, Forja & Crafting)
	OpenNPCMobID         uint16
	OpenNPCHandle        uint16
	OpenNPCX             int32
	OpenNPCY             int32
	OpenMultyLinkNPC     uint16
	OpenMultyLinkOptions []string
	ChargedInvenOpened   bool
	AccountStorageOpen   bool
	AcademyStorageOpen   bool
	RepurchaseItems      []*RepurchaseEntry
	PendingRandomOpt     *PendingRandomOption
	ActiveTrade          *SafeTradeSession
	PendingTradeFrom     uint16
	ActiveBooth          *PlayerBooth
	LastBoothSearchAt    time.Time
	OnDeath              func(*ZonePlayer)
	MinimonNormalSlots   [12]uint16
	MinimonChargedSlots  [12]uint16
	LastMinimonUseAt     time.Time
	ActiveChargedBuffs   map[uint32]*database.ChargedBuffData
	ChargedBonuses       ChargedBuffBonuses
	ActiveSetEffects     []ActiveSetEffect
	PendingItemUse       *PendingItemUseState
	ActiveProduce        *ProduceSession

	// Campos de subsistemas de la Fase 15 (Quests, Instancias/KQ/GT/Wedding, MiniHouse, Pets y Casino)
	PendingQuestRewardSelect uint16
	LastQuestGiveUpAt        time.Time
	ActiveQSC                *QuestScriptSession
	PendingMenuNPC           uint16
	PendingMenuCallbacks     []string
	PendingGateWarpArg       string
	ActivePet                *ActivePetState
	Pet                      *ZonePet
	PetLinkTransfer          bool // true durante portal/LINK_RESUMMON para conservar DuringPetSummon=1 en RemovePlayer
	PetSummonCooldownUntil   time.Time
	PetCollectionCache       []*database.PetData
	PetCacheLoaded           bool
	InsideMiniHouseOwner     int
	MiniHouseOpen            bool
	MiniHouseTitle           string
	MiniHousePassword        string
	MiniHouseMaxGuests       uint8
	CasinoCoins              uint64
	CasinoDiceJoined         bool
	CasinoGambleDiceJoined   bool
	CasinoPrevMap            string
	CasinoPrevX              int
	CasinoPrevY              int
	CasinoBanUntil           time.Time
	CasinoSlotNPCHandle      uint16
	CasinoSlotBetUnit        uint16
	CasinoSlotState          uint8 // 0=Idle, 1=Spinning (START), 2=Stopped (STOPBUTTON -> ready for WHEELSTOP)
	CasinoSlotBettingMask    uint32
	CasinoSlotTotalBet       uint16
	CasinoSlotPendingWin     uint32
	CasinoSlotPendingWinLine uint16
	CasinoSlotPendingScreen  [9]byte
	CasinoSlotPendingJP      bool
	KQTeam                   byte
	KQRewardIdx              string
	KQReturnMap              string
	KQReturnX                int
	KQReturnY                int
	KQRewardOrderSeq         uint16
	GTObserving              bool

	// Campos de subsistemas de la Fase 16 (GM, Sesión, Beauty, GuildStorage, ActionMode)
	IsGMHidden       bool
	IsGMImmortal     bool
	ActionMode       byte
	BeautyShopOpen   bool
	GuildStorageOpen bool
	LogoutPending    bool
	LogoutType       byte

	// Campos de sincronización 1:1 de Items (Zone.exe)
	EquipInProgress        bool      // [esi+0x173CC] lock de equip en curso (0x0292)
	LastArrangeAt          time.Time // so_ply_ArrangeInvenDelayCheck (50 ticks / 5s -> 0x30A9)
	ItemUseEndAt           time.Time // [esi+0x1D84] timer de uso/drop de ítem (USEABORT_CMD)
	ChargedWithdrawPending bool      // [esi+0x2A758] withdraw en curso (0x104B)
	ChatColorID            uint32    // so_ply_ChatColorInfoApply (0x563AC0)
	ItemCooldowns          map[uint16]time.Time
	ProduceMastery         map[uint32]uint32
	LastMoverHGTick        time.Time
	LastMoverRegenTick     time.Time
	MoverUpgradeAbStateID  uint16
	MonsterpediaSeen       map[uint16]bool // caché por sesión de mobs ya registrados en tMonsterpedia
}

// ActivePetState mantiene el estado vivo en mapa de la mascota invocada por un jugador.
type ActivePetState struct {
	Handle     uint16
	PetID      int
	ItemKey    int64
	PetType    uint16
	Mind       uint8
	Hunger     uint8
	Stress     uint8
	Tendency   int16
	SummonedAt time.Time
}

// RepurchaseEntry guarda un ítem vendido recientemente para PROTO_NC_ITEM_REPURCHASE_REQ (0x3059).
type RepurchaseEntry struct {
	Handle     uint16
	ItemID     uint16
	Lot        uint32
	Price      uint64
	Options    map[int16]int64
	InlineAttr []byte
}

// PendingRandomOption almacena la tirada de opciones aleatorias pendiente de aceptar (0x3053 -> 0x3061).
type PendingRandomOption struct {
	ItemKey   int64
	ItemID    uint16
	InvenSlot uint8
	Options   []ItemOptionPair
}

// ItemOptionPair representa un par tipo/valor de opción aleatoria en ItemOptionStorage (3B wire).
type ItemOptionPair struct {
	Type  uint8
	Value uint16
}

// ProduceMaterialReq representa un material reservado para completar un crafteo diferido.
type ProduceMaterialReq struct {
	ItemKey int64
	Slot    int16
	Qty     uint32
}

// ProduceSession representa una sesión activa de crafteo (`0x2035` PROTO_NC_ACT_PRODUCE_CAST_REQ).
type ProduceSession struct {
	ProductID    uint16
	ResultItemID uint16
	ResultLot    uint32
	MasteryType  uint32
	MasteryGain  uint32
	StartedAt    time.Time
	CompleteAt   time.Time
	CastMillis   int
	StartX       int
	StartY       int
	Materials    []ProduceMaterialReq
}

// GetHandle implementa GridEntity para ZonePlayer.
func (p *ZonePlayer) GetHandle() uint16 {
	return p.MapObjectID
}

// GetPosition implementa GridEntity para ZonePlayer.
func (p *ZonePlayer) GetPosition() (int, int) {
	if p.Char == nil {
		return 0, 0
	}
	return p.Char.XPos, p.Char.YPos
}

// GetEntityType implementa GridEntity para ZonePlayer.
func (p *ZonePlayer) GetEntityType() GridEntityType {
	return GridEntityPlayer
}

// GetClient implementa GridEntity para ZonePlayer.
func (p *ZonePlayer) GetClient() *network.Client {
	return p.Client
}

// NewZonePlayer inicializa un ZonePlayer cargando sus stats oficiales desde ClassParam y FreeStatTable.
func NewZonePlayer(client *network.Client, ch *database.Character, classStore *classparam.Store, combatStore *combat.Store) *ZonePlayer {
	className := JobToClassName(ch.Job)
	lvl := int(ch.Level)
	if lvl <= 0 {
		lvl = 1
	}

	var lp classparam.LevelParam
	if classStore != nil {
		if p, ok := classStore.GetParam(className, lvl); ok && p != nil {
			lp = *p
		}
	}

	// Obtener bonos oficiales de FreeStatTable.json
	var freeBonus combat.FreeStatBonusResult
	if combatStore != nil {
		freeBonus = combatStore.GetFreeStatBonus(
			ch.TCharacter.Strength,
			ch.TCharacter.Intelligence,
			ch.TCharacter.Dexterity,
			ch.TCharacter.Constitute,
			ch.TCharacter.MentalPower,
		)
	}

	// Calcular el MaxHP real: Vida base de la clase + FreeStatTable (AllocatedCon ya incluido en freeBonus.MaxHP)
	maxHP := lp.MaxHP + freeBonus.MaxHP
	if maxHP <= 0 {
		maxHP = 52
	}

	// Calcular el MaxSP real: Maná base de la clase + FreeStatTable (AllocatedMen ya incluido en freeBonus.MaxSP)
	maxSP := lp.MaxSP + freeBonus.MaxSP
	if maxSP <= 0 {
		maxSP = 10
	}

	// Obtener umbrales de experiencia real de ExpTable.json
	var prevExp, nextExp int64
	if combatStore != nil {
		prevExp, nextExp = combatStore.GetExpProgression(lvl)
	} else {
		prevExp = 0
		nextExp = 10
	}

	curHP := ch.CurHP
	if curHP <= 0 {
		curHP = maxHP
		ch.CurHP = curHP
	}
	curSP := ch.CurSP
	if curSP <= 0 {
		curSP = maxSP
		ch.CurSP = curSP
	}

	maxStonesHP := int16(lp.MAXSoulHP)
	if maxStonesHP <= 0 {
		maxStonesHP = 15
	}
	maxStonesSP := int16(lp.MAXSoulSP)
	if maxStonesSP <= 0 {
		maxStonesSP = 7
	}

	stonesHP := ch.TCharacterState.HPStones
	if stonesHP < 0 {
		stonesHP = 0
		ch.TCharacterState.HPStones = 0
	}
	stonesSP := ch.TCharacterState.SPStones
	if stonesSP < 0 {
		stonesSP = 0
		ch.TCharacterState.SPStones = 0
	}

	walkSpeed := uint16(33)
	runSpeed := uint16(127)
	if combatStore != nil {
		common := combatStore.Common()
		if common.WalkSpeed > 0 {
			walkSpeed = uint16(common.WalkSpeed)
		}
		if common.RunSpeed > 0 {
			runSpeed = uint16(common.RunSpeed)
		}
	}

	return &ZonePlayer{
		Client:       client,
		Char:         ch,
		State:        1,    // Normal
		Rotation:     0x55, // 85 grados
		LoginTime:    time.Now(),
		StonesHP:     stonesHP,
		StonesSP:     stonesSP,
		MaxStonesHP:  maxStonesHP,
		MaxStonesSP:  maxStonesSP,
		MaxHP:        maxHP,
		MaxSP:        maxSP,
		WalkSpeed:    walkSpeed,
		RunSpeed:     runSpeed,
		PrevExp:      uint64(prevExp),
		NextExp:      uint64(nextExp),
		Str:          byte(ch.TCharacter.Strength),
		End:          byte(ch.TCharacter.Constitute),
		Dex:          byte(ch.TCharacter.Dexterity),
		Int:          byte(ch.TCharacter.Intelligence),
		Spr:          byte(ch.TCharacter.MentalPower),
		LevelParam:   lp,
		FreeBonus:    freeBonus,
		PKCount:      ch.TCharacterState.PKCount,
		ActiveStates: make(map[uint16]*ActiveAbState),
	}
}

// GetMoveSpeed devuelve la velocidad actual de caminata o corrida según Zone.exe (so_WalkSpeed / so_RunSpeed),
// aplicando modificadores de montura y AbStates (SAA_SPEEDRATE / SAA_SPEEDDOWNRATE).
func (p *ZonePlayer) GetMoveSpeed(walk bool) uint16 {
	if p != nil && p.MoverHandle > 0 && p.MoverSpeed > 0 {
		if walk && p.MoverWalkSpeed > 0 {
			return p.MoverWalkSpeed
		}
		return p.MoverSpeed
	}
	var base uint16
	if walk {
		if p != nil && p.WalkSpeed > 0 {
			base = p.WalkSpeed
		} else {
			base = 33
		}
	} else {
		if p != nil && p.RunSpeed > 0 {
			base = p.RunSpeed
		} else {
			base = 127
		}
	}
	if p != nil {
		speedRate := p.AbSpeedRate + p.EquipMoveSpdRate
		if speedRate != 0 {
			scaled := int(base) + (int(base)*speedRate)/1000
			if scaled < 10 {
				scaled = 10
			}
			return uint16(scaled)
		}
	}
	return base
}

// ClearMovement detiene la interpolación server-side y sincroniza MovePos con Char.XPos/YPos.
func (p *ZonePlayer) ClearMovement() {
	if p == nil {
		return
	}
	p.IsMoving = false
	p.MoveUpdatedAt = time.Time{}
	if p.Char != nil {
		p.MovePosX = float64(p.Char.XPos)
		p.MovePosY = float64(p.Char.YPos)
		p.MoveDestX = p.MovePosX
		p.MoveDestY = p.MovePosY
	}
}

// AdvanceMovement interpola la posición del jugador a lo largo del segmento activo hasta el instante now.
func (p *ZonePlayer) AdvanceMovement(now time.Time) (moved bool, x int, y int) {
	if p == nil || p.Char == nil {
		return false, 0, 0
	}
	if !p.IsMoving {
		return false, p.Char.XPos, p.Char.YPos
	}
	if p.MoveUpdatedAt.IsZero() {
		p.MoveUpdatedAt = now
		return false, p.Char.XPos, p.Char.YPos
	}
	dt := now.Sub(p.MoveUpdatedAt).Seconds()
	if dt <= 0 {
		return false, p.Char.XPos, p.Char.YPos
	}
	if dt > 5.0 {
		dt = 5.0
	}
	speed := float64(p.MoveSpeed)
	if speed <= 0 {
		speed = float64(p.GetMoveSpeed(p.MoveWalk))
	}
	dx := p.MoveDestX - p.MovePosX
	dy := p.MoveDestY - p.MovePosY
	dist := math.Hypot(dx, dy)
	step := speed * dt
	if dist <= step || dist <= 0.5 {
		p.MovePosX = p.MoveDestX
		p.MovePosY = p.MoveDestY
		p.IsMoving = false
	} else {
		ratio := step / dist
		p.MovePosX += dx * ratio
		p.MovePosY += dy * ratio
	}
	p.MoveUpdatedAt = now
	nx := int(math.Round(p.MovePosX))
	ny := int(math.Round(p.MovePosY))
	changed := nx != p.Char.XPos || ny != p.Char.YPos
	p.Char.XPos = nx
	p.Char.YPos = ny
	return changed, nx, ny
}

// SendMoveSpeed emite PROTO_NC_ACT_MOVESPEED_CMD (0x203E, 4B) al cliente del jugador.
func (p *ZonePlayer) SendMoveSpeed() {
	if p == nil || p.Client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_MOVESPEED_CMD)
	pw.WriteUint16(p.GetMoveSpeed(true))
	pw.WriteUint16(p.GetMoveSpeed(false))
	_ = p.Client.SendPacket(pw)
}

// Effective* replican Parameter::Container::c_MakeTotal (Zone.exe @ 0x004C9A40) combinando:
//   - Base (LevelParam + puntos libres) + Equipamiento/Upgrades/Opciones + AbStates (flat + tasa /1000).
// Los 5 atributos primarios se truncan a mínimo 1 (0x004C9B65..0x004C9BAE).

func (p *ZonePlayer) EffectiveStr() uint32 {
	if p == nil {
		return 1
	}
	v := applyStatWithRate(uint32(p.LevelParam.Strength)+uint32(p.Str)+p.EquipStr, p.AbStr+p.ChargedBonuses.AllStatsBonus, p.AbStrRate)
	if v < 1 {
		return 1
	}
	return v
}

func (p *ZonePlayer) EffectiveCon() uint32 {
	if p == nil {
		return 1
	}
	v := applyStatWithRate(uint32(p.LevelParam.Constitution)+uint32(p.End)+p.EquipEnd, p.AbCon+p.ChargedBonuses.AllStatsBonus, p.AbConRate)
	if v < 1 {
		return 1
	}
	return v
}

func (p *ZonePlayer) EffectiveDex() uint32 {
	if p == nil {
		return 1
	}
	v := applyStatWithRate(uint32(p.LevelParam.Dexterity)+uint32(p.Dex)+p.EquipDex, p.AbDex+p.ChargedBonuses.AllStatsBonus, p.AbDexRate)
	if v < 1 {
		return 1
	}
	return v
}

func (p *ZonePlayer) EffectiveInt() uint32 {
	if p == nil {
		return 1
	}
	v := applyStatWithRate(uint32(p.LevelParam.Intelligence)+uint32(p.Int)+p.EquipInt+uint32(p.PassiveStats.Intel), p.AbInt+p.ChargedBonuses.AllStatsBonus, p.AbIntRate)
	if v < 1 {
		return 1
	}
	return v
}

func (p *ZonePlayer) EffectiveMen() uint32 {
	if p == nil {
		return 1
	}
	v := applyStatWithRate(uint32(p.LevelParam.MentalPower)+uint32(p.Spr)+p.EquipSpr, p.AbMen+p.ChargedBonuses.AllStatsBonus, p.AbMenRate)
	if v < 1 {
		return 1
	}
	return v
}

// metaAbilityTemplate devuelve la plantilla de MobInfo.shn activa bajo SAA_METAABILITY (58)
// si el jugador tiene una transformación con reemplazo de atributos.
func (p *ZonePlayer) metaAbilityTemplate() *MobTemplate {
	if p == nil || p.AbMetaAbilityID == 0 || p.CurrentMap == nil || p.CurrentMap.mobCatalog == nil {
		return nil
	}
	return p.CurrentMap.mobCatalog.ByID[p.AbMetaAbilityID]
}

// ROERawMinWC devuelve MinWC de Parameter::Container (ROE::CalcWClow @ 0x004FDBE0) SIN FreeStatTable[Str].
// Usado en RulesOfEngagement::roe_Damage (0x00500A30) para evitar doble conteo de FreeStat antes del cociente.
func (p *ZonePlayer) ROERawMinWC() uint32 {
	if p == nil {
		return 1
	}
	if tmpl := p.metaAbilityTemplate(); tmpl != nil && tmpl.MinWC > 0 {
		v := applyStatWithRate(tmpl.MinWC, p.AbWC, p.AbWCRate+p.ChargedBonuses.AtkRatePermille)
		if v < 1 {
			return 1
		}
		return v
	}
	base := p.EffectiveStr() + p.EquipMinWC + uint32(p.PassiveStats.WeaponWCFlat)
	v := applyStatWithRate(base, p.AbWC, p.AbWCRate+p.EquipWCRate+p.ChargedBonuses.AtkRatePermille+p.PassiveStats.WeaponWCRate+p.PassiveStats.WCRateUp)
	if v < 1 {
		return 1
	}
	return v
}

// EffectiveMinWC replica Zone.exe ShinePlayer::vtable[+0x34] @ 0x00503E2E -> ROE::CalcWClow @ 0x004FDBE0 + FreeStatTable[Str].
func (p *ZonePlayer) EffectiveMinWC() uint32 {
	if p == nil {
		return 1
	}
	return p.ROERawMinWC() + uint32(p.FreeBonus.PhysicalAttack)
}

// ROERawMaxWC devuelve MaxWC de Parameter::Container (ROE::CalcWChigh @ 0x004FEA10) SIN FreeStatTable[Str].
func (p *ZonePlayer) ROERawMaxWC() uint32 {
	if p == nil {
		return 1
	}
	if tmpl := p.metaAbilityTemplate(); tmpl != nil && tmpl.MaxWC > 0 {
		v := applyStatWithRate(tmpl.MaxWC, p.AbWC, p.AbWCRate+p.ChargedBonuses.AtkRatePermille)
		if v < 1 {
			return 1
		}
		return v
	}
	base := p.EffectiveStr() + p.EquipMaxWC + uint32(p.PassiveStats.WeaponWCFlat)
	v := applyStatWithRate(base, p.AbWC, p.AbWCRate+p.EquipWCRate+p.ChargedBonuses.AtkRatePermille+p.PassiveStats.WeaponWCRate+p.PassiveStats.WCRateUp)
	if v < 1 {
		return 1
	}
	return v
}

// EffectiveMaxWC replica Zone.exe ShinePlayer::vtable[+0x34] @ 0x00503E59 -> ROE::CalcWChigh @ 0x004FEA10 + FreeStatTable[Str].
func (p *ZonePlayer) EffectiveMaxWC() uint32 {
	if p == nil {
		return 1
	}
	return p.ROERawMaxWC() + uint32(p.FreeBonus.PhysicalAttack)
}

// ROERawAC devuelve AC de Parameter::Container (ROE::CalcAC @ 0x004FCBC0) SIN FreeStatTable[Con].
func (p *ZonePlayer) ROERawAC() uint32 {
	if p == nil {
		return 1
	}
	if tmpl := p.metaAbilityTemplate(); tmpl != nil && tmpl.AC > 0 {
		v := applyStatWithRate(tmpl.AC, p.AbAC, p.AbACRate+p.ChargedBonuses.DefRatePermille)
		if v < 1 {
			return 1
		}
		return v
	}
	v := applyStatWithRate(p.EffectiveCon()+p.EquipAC, p.AbAC, p.AbACRate+p.EquipACRate+p.ChargedBonuses.DefRatePermille)
	if v < 1 {
		return 1
	}
	return v
}

// EffectiveAC replica Zone.exe ShinePlayer::vtable[+0x34] @ 0x00503EE6 -> ROE::CalcAC @ 0x004FCBC0 + FreeStatTable[Con].
func (p *ZonePlayer) EffectiveAC() uint32 {
	if p == nil {
		return 1
	}
	return p.ROERawAC() + uint32(p.FreeBonus.PhysicalDef)
}

// EffectiveTH replica Zone.exe ShinePlayer::vtable[+0x34] @ 0x00503F3C -> ROE::CalcTH @ 0x004FC700 + FreeStatTable[Dex].
func (p *ZonePlayer) EffectiveTH() uint32 {
	if p == nil {
		return 1
	}
	return p.EffectiveDex() + applyStatWithRate(p.EquipTH, p.AbTH, p.AbTHRate+p.EquipTHRate) + uint32(p.FreeBonus.AimRate)
}

// EffectiveTB replica Zone.exe ShinePlayer::vtable[+0x34] @ 0x00503F67 -> ROE::CalcTB @ 0x004FC950 + FreeStatTable[Dex].
func (p *ZonePlayer) EffectiveTB() uint32 {
	if p == nil {
		return 1
	}
	return p.EffectiveDex() + applyStatWithRate(p.EquipTB+uint32(p.PassiveStats.TB), p.AbTB, p.AbTBRate+p.EquipTBRate) + uint32(p.FreeBonus.EvasionRate)
}

// ROERawMinMA devuelve MinMA de Parameter::Container (ROE::CalcMAlow @ 0x004FD640) SIN FreeStatTable[Int].
func (p *ZonePlayer) ROERawMinMA() uint32 {
	if p == nil {
		return 1
	}
	if tmpl := p.metaAbilityTemplate(); tmpl != nil && tmpl.MinMA > 0 {
		v := applyStatWithRate(tmpl.MinMA, p.AbMA, p.AbMARate+p.ChargedBonuses.AtkRatePermille)
		if v < 1 {
			return 1
		}
		return v
	}
	base := p.EffectiveInt() + p.EquipMinMA + uint32(p.PassiveStats.WeaponMAFlat)
	v := applyStatWithRate(base, p.AbMA, p.AbMARate+p.EquipMARate+p.ChargedBonuses.AtkRatePermille+p.PassiveStats.WeaponMARate+p.PassiveStats.MARateUp)
	if v < 1 {
		return 1
	}
	return v
}

// EffectiveMinMA replica Zone.exe ShinePlayer::vtable[+0x34] @ 0x00503E8A -> ROE::CalcMAlow @ 0x004FD640 + FreeStatTable[Int].
func (p *ZonePlayer) EffectiveMinMA() uint32 {
	if p == nil {
		return 1
	}
	return p.ROERawMinMA() + uint32(p.FreeBonus.MagicAttack)
}

// ROERawMaxMA devuelve MaxMA de Parameter::Container (ROE::CalcMAhigh @ 0x004FD910) SIN FreeStatTable[Int].
func (p *ZonePlayer) ROERawMaxMA() uint32 {
	if p == nil {
		return 1
	}
	if tmpl := p.metaAbilityTemplate(); tmpl != nil && tmpl.MaxMA > 0 {
		v := applyStatWithRate(tmpl.MaxMA, p.AbMA, p.AbMARate+p.ChargedBonuses.AtkRatePermille)
		if v < 1 {
			return 1
		}
		return v
	}
	base := p.EffectiveInt() + p.EquipMaxMA + uint32(p.PassiveStats.WeaponMAFlat)
	v := applyStatWithRate(base, p.AbMA, p.AbMARate+p.EquipMARate+p.ChargedBonuses.AtkRatePermille+p.PassiveStats.WeaponMARate+p.PassiveStats.MARateUp)
	if v < 1 {
		return 1
	}
	return v
}

// EffectiveMaxMA replica Zone.exe ShinePlayer::vtable[+0x34] @ 0x00503EBB -> ROE::CalcMAhigh @ 0x004FD910 + FreeStatTable[Int].
func (p *ZonePlayer) EffectiveMaxMA() uint32 {
	if p == nil {
		return 1
	}
	return p.ROERawMaxMA() + uint32(p.FreeBonus.MagicAttack)
}

// ROERawMR devuelve MR de Parameter::Container (ROE::CalcMR @ 0x004FD3B0) SIN FreeStatTable[Men].
func (p *ZonePlayer) ROERawMR() uint32 {
	if p == nil {
		return 1
	}
	if tmpl := p.metaAbilityTemplate(); tmpl != nil && tmpl.MR > 0 {
		v := applyStatWithRate(tmpl.MR, p.AbMR, p.AbMRRate+p.ChargedBonuses.DefRatePermille)
		if v < 1 {
			return 1
		}
		return v
	}
	v := applyStatWithRate(p.EffectiveMen()+p.EquipMR, p.AbMR, p.AbMRRate+p.EquipMRRate+p.ChargedBonuses.DefRatePermille)
	if v < 1 {
		return 1
	}
	return v
}

// EffectiveMR replica Zone.exe ShinePlayer::vtable[+0x34] @ 0x00503F11 -> ROE::CalcMR @ 0x004FD3B0 + FreeStatTable[Men].
func (p *ZonePlayer) EffectiveMR() uint32 {
	if p == nil {
		return 1
	}
	return p.ROERawMR() + uint32(p.FreeBonus.MagicDef)
}

func (p *ZonePlayer) EffectiveMH() uint32 {
	if p == nil {
		return 0
	}
	return applyStatWithRate(p.EquipMH, p.AbMH, p.AbMHRate)
}

func (p *ZonePlayer) EffectiveMB() uint32 {
	if p == nil {
		return 0
	}
	return applyStatWithRate(p.EquipMB, p.AbMB, p.AbMBRate)
}

// EffectiveMaxHP replica Zone.exe CharClass::CalcMaxHP (0x00449610) + CalcMaxHP (0x0054A670) + GetMaxHP (0x0055AC10):
//
//	FreeStatTable[AllocCon].MaxHP ya cubre AllocCon*5; el delta (EffectiveCon - LevelParam.Con - AllocCon)*5
//	cubre el END aportado por equipo, opciones y AbStates (ej. arma con END +2 => +10 MaxHP).
func (p *ZonePlayer) EffectiveMaxHP() uint32 {
	if p == nil {
		return 1
	}
	if p.GMMaxHP > 0 {
		return uint32(p.GMMaxHP)
	}
	if tmpl := p.metaAbilityTemplate(); tmpl != nil && tmpl.MaxHP > 0 {
		v := applyStatWithRate(uint32(tmpl.MaxHP), p.AbMaxHP, p.AbMaxHPRate+p.ChargedBonuses.MaxHPRatePermille)
		if v < 1 {
			return 1
		}
		return v
	}
	if p.LevelParam.MaxHP <= 0 {
		v := applyStatWithRate(uint32(p.MaxHP), p.AbMaxHP, p.AbMaxHPRate+p.ChargedBonuses.MaxHPRatePermille)
		if v < 1 {
			return 1
		}
		return v
	}
	extraCon := int(p.EffectiveCon()) - int(p.LevelParam.Constitution) - int(p.End)
	baseHP := p.LevelParam.MaxHP + extraCon*5 + p.FreeBonus.MaxHP + int(p.EquipMaxHP)
	if baseHP < 1 {
		baseHP = 1
	}
	scaled := (baseHP * (1000 + p.AbMaxHPRate + p.ChargedBonuses.MaxHPRatePermille)) / 1000
	total := scaled + p.AbMaxHP
	if total < 1 {
		return 1
	}
	return uint32(total)
}

// EffectiveMaxSP replica Zone.exe CharClass::CalcMaxSP (0x00449660) + CalcMaxSP (0x0055A8B0) + GetMaxSP (0x0055AC50):
//
//	FreeStatTable[AllocMen].MaxSP ya cubre AllocMen*5; el delta (EffectiveMen - LevelParam.Men - AllocMen)*5
//	cubre el SPR aportado por equipo, opciones y AbStates (ej. arma con SPR +2 => +10 MaxSP).
func (p *ZonePlayer) EffectiveMaxSP() uint32 {
	if p == nil {
		return 1
	}
	if p.GMMaxSP > 0 {
		return uint32(p.GMMaxSP)
	}
	if p.LevelParam.MaxSP <= 0 {
		v := applyStatWithRate(uint32(p.MaxSP)+uint32(p.PassiveStats.MaxSP), p.AbMaxSP, p.AbMaxSPRate+p.ChargedBonuses.MaxSPRatePermille)
		if v < 1 {
			return 1
		}
		return v
	}
	extraMen := int(p.EffectiveMen()) - int(p.LevelParam.MentalPower) - int(p.Spr)
	baseSP := p.LevelParam.MaxSP + extraMen*5 + p.FreeBonus.MaxSP
	if baseSP < 1 {
		baseSP = 1
	}
	scaled := (baseSP * (1000 + p.AbMaxSPRate + p.ChargedBonuses.MaxSPRatePermille)) / 1000
	total := scaled + int(p.EquipMaxSP) + p.AbMaxSP + p.PassiveStats.MaxSP
	if total < 1 {
		return 1
	}
	return uint32(total)
}

// RecalculateBaseVitals recalcula FreeBonus (FreeStatTable.json) y sincroniza MaxHP/MaxSP base
// según Zone.exe CharClass::CalcMaxHP (0x00449610) y CalcMaxSP (0x00449660).
func (p *ZonePlayer) RecalculateBaseVitals(ds *DataStore) {
	if p == nil {
		return
	}
	if p.Char != nil && ds != nil && ds.CombatStore != nil {
		p.FreeBonus = ds.CombatStore.GetFreeStatBonus(
			p.Char.TCharacter.Strength,
			p.Char.TCharacter.Intelligence,
			p.Char.TCharacter.Dexterity,
			p.Char.TCharacter.Constitute,
			p.Char.TCharacter.MentalPower,
		)
	}
	if p.LevelParam.MaxHP > 0 {
		extraCon := int(p.EffectiveCon()) - int(p.LevelParam.Constitution) - int(p.End)
		hp := p.LevelParam.MaxHP + extraCon*5 + p.FreeBonus.MaxHP + int(p.EquipMaxHP)
		if hp < 1 {
			hp = 1
		}
		p.MaxHP = hp
	}
	if p.LevelParam.MaxSP > 0 {
		extraMen := int(p.EffectiveMen()) - int(p.LevelParam.MentalPower) - int(p.Spr)
		sp := p.LevelParam.MaxSP + extraMen*5 + p.FreeBonus.MaxSP + int(p.EquipMaxSP)
		if sp < 1 {
			sp = 1
		}
		p.MaxSP = sp
	}
	if p.LevelParam.MAXSoulHP > 0 {
		p.MaxStonesHP = int16(p.LevelParam.MAXSoulHP)
	}
	if p.LevelParam.MAXSoulSP > 0 {
		p.MaxStonesSP = int16(p.LevelParam.MAXSoulSP)
	}
}

// applyUpgradeInfoBonus aplica los bonos de UpgradeInfo.shn según el jump table oficial de Zone.exe
// ShinePlayer::so_RecalcEquipParam @ 0x004CB2CF..0x004CB393 (jump table @ 0x004CB480, UpFactor 0..7):
//   - 0: AC
//   - 1: WCMin + WCMax
//   - 2: ShieldAC (bloqueo)
//   - 3: MAMin + MAMax
//   - 4: MR
//   - 5: ninguno
//   - 6: WCMin + WCMax + MAMin + MAMax
//   - 7: AC + MR
func (p *ZonePlayer) applyUpgradeInfoBonus(ds *DataStore, upInx uint16, upgradeLv uint8) {
	if p == nil || ds == nil || upInx == 0 || upgradeLv == 0 {
		return
	}
	tbl := ds.GetSHN("UpgradeInfo")
	if tbl == nil {
		return
	}
	row := tbl.FindRowInt("ID", int64(upInx))
	if row == nil {
		return
	}
	// Columnas UpgradeInfo.shn: 0=ID, 1=InxName, 2=UpFactor, 3..14=Updata[0..11] (+1..+12)
	colIdx := 2 + int(upgradeLv)
	if colIdx < 3 || colIdx >= row.ColumnCount() {
		return
	}
	val := uint32(row.GetIntAt(colIdx))
	if val == 0 {
		return
	}
	switch row.GetInt("UpFactor") {
	case 0:
		p.EquipAC += val
	case 1:
		p.EquipMinWC += val
		p.EquipMaxWC += val
	case 2: // UPG_SHIELDAC (Zone.exe @ 0x004CB303)
		p.EquipShieldAC += val
	case 3:
		p.EquipMinMA += val
		p.EquipMaxMA += val
	case 4:
		p.EquipMR += val
	case 6:
		p.EquipMinWC += val
		p.EquipMaxWC += val
		p.EquipMinMA += val
		p.EquipMaxMA += val
	case 7:
		p.EquipAC += val
		p.EquipMR += val
	}
}

// applyBRAccUpgradeInfoBonus replica ShinePlayer::so_RecalcEquipParam @ 0x004CB18A..0x004CB28A para Class 38 (Bracelet):
// indexa BRAccUpgradeInfo.shn por ID == BasicUpInx, lee BRAccUpdata[upgradeLv] (0-based, incluyendo +0, col 3..23)
// y despacha UpFactor 0..8 (incluyendo case 8: CriDamRate + MagCriDamRate).
func (p *ZonePlayer) applyBRAccUpgradeInfoBonus(ds *DataStore, upInx uint16, upgradeLv uint8) {
	if p == nil || ds == nil || upgradeLv > 20 {
		return
	}
	tbl := ds.GetSHN("BRAccUpgradeInfo")
	if tbl == nil {
		return
	}
	row := tbl.FindRowInt("ID", int64(upInx))
	if row == nil {
		return
	}
	// Columnas BRAccUpgradeInfo.shn: 0=ID, 1=InxName, 2=UpFactor, 3..23=BRAccUpdata[0..20]
	colIdx := 3 + int(upgradeLv)
	if colIdx < 3 || colIdx >= row.ColumnCount() {
		return
	}
	val := uint32(row.GetIntAt(colIdx))
	if val == 0 {
		return
	}
	switch row.GetInt("UpFactor") {
	case 0:
		p.EquipAC += val
	case 1:
		p.EquipMinWC += val
		p.EquipMaxWC += val
	case 2:
		p.EquipShieldAC += val
	case 3:
		p.EquipMinMA += val
		p.EquipMaxMA += val
	case 4:
		p.EquipMR += val
	case 6:
		p.EquipMinWC += val
		p.EquipMaxWC += val
		p.EquipMinMA += val
		p.EquipMaxMA += val
	case 7:
		p.EquipAC += val
		p.EquipMR += val
	case 8: // CriDamRate + MagCriDamRate (Zone.exe @ 0x004CB26E..0x004CB284)
		p.EquipCriDamPlus += val
		p.EquipMagCriDamPlus += val
	}
}

// applyGradeItemOptionsToPlayer aplica las 15 columnas estadísticas de GradeItemOption.shn
// según Zone.exe FillRandomOption (0x004CAA4A..0x004CAA95) + so_RecalcEquipParam (0x004CB0D9..0x004CB150).
func (p *ZonePlayer) applyGradeItemOptionsToPlayer(ds *DataStore, info *item.ItemInfo) {
	if p == nil || ds == nil || info == nil || info.InxName == "" {
		return
	}
	tbl := ds.GetSHN("GradeItemOption")
	if tbl == nil {
		return
	}
	row := tbl.FindRow("ItemIndex", info.InxName)
	if row == nil {
		return
	}
	if v := row.GetInt("STR"); v > 0 {
		p.EquipStr += uint32(v)
	}
	if v := row.GetInt("CON"); v > 0 {
		p.EquipEnd += uint32(v)
	}
	if v := row.GetInt("DEX"); v > 0 {
		p.EquipDex += uint32(v)
	}
	if v := row.GetInt("INT"); v > 0 {
		p.EquipInt += uint32(v)
	}
	if v := row.GetInt("MEN"); v > 0 {
		p.EquipSpr += uint32(v)
	}
	if v := row.GetInt("ResistPoison"); v > 0 {
		p.EquipResistPoison += uint32(v)
	}
	if v := row.GetInt("ResistDeaseas"); v > 0 {
		p.EquipResistDisease += uint32(v)
	}
	if v := row.GetInt("ResistCurse"); v > 0 {
		p.EquipResistCurse += uint32(v)
	}
	if v := row.GetInt("ResistMoveSpdDown"); v > 0 {
		p.EquipResistSpeed += uint32(v)
	}
	if v := row.GetInt("ToHitRate"); v > 0 {
		p.EquipTHRate += v - 1000
	}
	if v := row.GetInt("ToBlockRate"); v > 0 {
		p.EquipTBRate += v - 1000
	}
	if v := row.GetInt("MaxHP"); v > 0 {
		p.EquipMaxHP += uint32(v)
	}
	if v := row.GetInt("MaxSP"); v > 0 {
		p.EquipMaxSP += uint32(v)
	}
	if v := row.GetInt("WCPlus"); v > 0 {
		p.EquipMinWC += uint32(v)
		p.EquipMaxWC += uint32(v)
	}
	if v := row.GetInt("MAPlus"); v > 0 {
		p.EquipMinMA += uint32(v)
		p.EquipMaxMA += uint32(v)
	}
}

// applyItemStatOption aplica una opción de equipamiento (ItemStatOption) según Zone.pdb RandomOptionType (0..14)
// y Zone.exe FillRandomOption (0x004CA9E0) + so_RecalcEquipParam (0x004CB04C..0x004CB0D5):
//   0=STR, 1=CON, 2=DEX, 3=INT, 4=MEN, 5=TH, 6=CRI, 7=WC, 8=AC, 9=MA, 10=MR, 11=TB, 12=CRITICAL_TB, 13=DEMANDLVDOWN, 14=MAXHP.
func (p *ZonePlayer) applyItemStatOption(opt item.ItemStatOption) {
	if p == nil || opt.Value == 0 {
		return
	}
	v := uint32(opt.Value)
	switch opt.Type {
	case 0: // ROT_STR
		p.EquipStr += v
	case 1: // ROT_CON
		p.EquipEnd += v
	case 2: // ROT_DEX
		p.EquipDex += v
	case 3: // ROT_INT
		p.EquipInt += v
	case 4: // ROT_MEN
		p.EquipSpr += v
	case 5: // ROT_TH (Aim)
		p.EquipTH += v
	case 6: // ROT_CRI
		p.EquipCriRate += v
	case 7: // ROT_WC (MinWC + MaxWC)
		p.EquipMinWC += v
		p.EquipMaxWC += v
	case 8: // ROT_AC
		p.EquipAC += v
	case 9: // ROT_MA (MinMA + MaxMA)
		p.EquipMinMA += v
		p.EquipMaxMA += v
	case 10: // ROT_MR
		p.EquipMR += v
	case 11: // ROT_TB (Evasion)
		p.EquipTB += v
	case 12: // ROT_CRITICAL_TB
		p.EquipCriTB += v
	case 13: // ROT_DEMANDLVDOWN (reduce nivel requerido, no suma stat de combate)
		p.EquipDemandLvDown += v
	case 14: // ROT_MAXHP
		p.EquipMaxHP += v
	}
}

// RecalculateEquipmentStats suma los atributos oficiales de los ítems equipados desde ItemInfo.shn (so_RecalcEquipParam).
func (p *ZonePlayer) RecalculateEquipmentStats(itemStore *item.Store) {
	p.RecalculateEquipmentStatsWithDetails(itemStore, nil, nil, nil)
}

// RecalculateEquipmentStatsWithDetails replica ShinePlayer::so_RecalcEquipParam (Zone.exe @ 0x004CAB70):
// suma ItemInfo.shn (incluyendo MH/MB/ShieldAC/Rates), GradeItemOption.shn (15 cols), bonos de mejora
// de UpgradeInfo.shn / BRAccUpgradeInfo.shn / AccUpgradeOptions, opciones de tItemOptions y recalcula
// MaxHP/MaxSP base sin pisar bonificadores de AbState.
func (p *ZonePlayer) RecalculateEquipmentStatsWithDetails(itemStore *item.Store, ds *DataStore, equippedItems []*database.Item, itemOpts map[int64]map[int16]int64) {
	p.EquipMinWC = 0
	p.EquipMaxWC = 0
	p.EquipAC = 0
	p.EquipMinMA = 0
	p.EquipMaxMA = 0
	p.EquipMR = 0
	p.EquipTH = 0
	p.EquipTB = 0
	p.EquipMH = 0
	p.EquipMB = 0
	p.EquipStr = 0
	p.EquipEnd = 0
	p.EquipDex = 0
	p.EquipInt = 0
	p.EquipSpr = 0
	p.EquipMaxHP = 0
	p.EquipMaxSP = 0
	p.EquipShieldAC = 0
	p.EquipCriRate = 0
	p.EquipMACriPlus = 0
	p.EquipCriDamPlus = 0
	p.EquipMagCriDamPlus = 0
	p.EquipCriTB = 0
	p.EquipWCRate = 0
	p.EquipMARate = 0
	p.EquipACRate = 0
	p.EquipMRRate = 0
	p.EquipTHRate = 0
	p.EquipTBRate = 0
	p.EquipResistPoison = 0
	p.EquipResistDisease = 0
	p.EquipResistCurse = 0
	p.EquipResistSpeed = 0
	p.EquipDemandLvDown = 0
	p.EquipMoveSpdRate = 0
	p.EquipAbsoluteAttack = 0
	p.EquipWTMobID = 0
	p.EquipWTGrade = 0
	p.EquipWTMinAdd = 0
	p.EquipWTMaxAdd = 0
	p.EquipWTSP = [3]struct {
		Ref   uint8
		Type  uint16
		Value uint32
	}{}

	if p.Char == nil || itemStore == nil {
		return
	}

	applyBaseItemInfo := func(info *item.ItemInfo) {
		p.EquipMinWC += info.MinWC
		p.EquipMaxWC += info.MaxWC
		p.EquipAC += info.AC
		p.EquipMinMA += info.MinMA
		p.EquipMaxMA += info.MaxMA
		p.EquipMR += info.MR
		p.EquipTH += info.TH
		p.EquipTB += info.TB
		p.EquipShieldAC += info.ShieldAC
		p.EquipMH += info.HitRatePlus
		p.EquipMB += info.EvaRatePlus
		p.EquipCriRate += info.CriRate
		p.EquipMACriPlus += info.MACriPlus
		p.EquipCriDamPlus += info.CriDamPlus
		p.EquipMagCriDamPlus += info.MagCriDamPlus
		p.EquipCriTB += info.CriTB
		if info.WCRate > 0 {
			p.EquipWCRate += int(info.WCRate) - 1000
		}
		if info.MARate > 0 {
			p.EquipMARate += int(info.MARate) - 1000
		}
		if info.ACRate > 0 {
			p.EquipACRate += int(info.ACRate) - 1000
		}
		if info.MRRate > 0 {
			p.EquipMRRate += int(info.MRRate) - 1000
		}
	}

	// Si se proveyeron los registros completos de equipo (con ItemKey y opciones), aplicar ItemInfo + GradeItemOption + Upgrade + ItemOptions
	if len(equippedItems) > 0 {
		for _, eq := range equippedItems {
			if eq == nil || eq.ItemID == 0 || eq.ItemID == 0xFFFF {
				continue
			}
			// Los slots Vanity (31..44) son puramente cosméticos (no otorgan stats);
			// el slot 30 (Omamori / Talismán) sí aplica sus atributos normalmente.
			if IsVanitySlot(byte(eq.Storage)) {
				continue
			}
			info, ok := itemStore.GetItemInfo(eq.ItemID)
			if ok && info != nil {
				applyBaseItemInfo(info)
				p.applyGradeItemOptionsToPlayer(ds, info)
			}
			// KQItemDataBox::kqidb_GetData (Zone.exe @ 0x004CB15B..0x004CB172):
			// suma MoveSpdRate (+0x20 -> [ebx+0x133C]) y AbsoluteAttack (+0x22 -> [ebx+0x10C8]).
			if ds != nil && ds.KQItemBox != nil {
				if kqIt, okKQ := ds.KQItemBox.kqidb_GetData(eq.ItemID); okKQ && kqIt != nil {
					p.EquipMoveSpdRate += int(kqIt.MoveSpdRate)
					p.EquipAbsoluteAttack += int(kqIt.AbsoluteAttack)
				}
			}
			var opts map[int16]int64
			if itemOpts != nil {
				opts = itemOpts[eq.ItemKey]
			}
			iac := NewItemAttributeFromDB(eq, opts, itemStore)
			if ok && info != nil {
				if info.Class == 38 {
					// Bracelet (Class 38) consulta BRAccUpgradeInfo.shn por BasicUpInx incluso en +0 (0x004CB18A)
					p.applyBRAccUpgradeInfoBonus(ds, info.BasicUpInx, iac.Upgrade)
				} else if iac.Upgrade > 0 && info.Class != 4 {
					p.applyUpgradeInfoBonus(ds, info.BasicUpInx, iac.Upgrade)
					p.applyUpgradeInfoBonus(ds, info.AddUpInx, iac.Upgrade)
				}
			}
			for _, stOpt := range iac.StatOptions {
				p.applyItemStatOption(stOpt)
			}
			for _, accOpt := range iac.AccUpgradeOptions {
				p.applyItemStatOption(accOpt)
			}
			// WeaponTitleData.shn (so_weapontitle @ 0x004A9C90):
			// aplica MinAdd/MaxAdd y SP1..3 del título activo en el arma equipada (Class 5).
			if ok && info != nil && info.Class == 5 && ds != nil && ds.WeaponTitleCatalog != nil {
				p.applyWeaponTitleBonus(ds.WeaponTitleCatalog, iac)
			}
		}
		p.RecalculateBaseVitals(ds)
		return
	}

	if p.Char.Equips == nil {
		p.RecalculateBaseVitals(ds)
		return
	}

	for slot, itemID := range p.Char.Equips {
		if itemID == 0 || itemID == 0xFFFF || IsVanitySlot(slot) {
			continue
		}
		if info, ok := itemStore.GetItemInfo(itemID); ok && info != nil {
			applyBaseItemInfo(info)
			p.applyGradeItemOptionsToPlayer(ds, info)
			if ds != nil && ds.KQItemBox != nil {
				if kqIt, okKQ := ds.KQItemBox.kqidb_GetData(itemID); okKQ && kqIt != nil {
					p.EquipMoveSpdRate += int(kqIt.MoveSpdRate)
					p.EquipAbsoluteAttack += int(kqIt.AbsoluteAttack)
				}
			}
			var upg byte
			if p.Char.EquipUpgrades != nil {
				upg = p.Char.EquipUpgrades[slot]
			}
			if info.Class == 38 {
				p.applyBRAccUpgradeInfoBonus(ds, info.BasicUpInx, upg)
			} else if upg > 0 && info.Class != 4 {
				p.applyUpgradeInfoBonus(ds, info.BasicUpInx, upg)
				p.applyUpgradeInfoBonus(ds, info.AddUpInx, upg)
			}
		}
	}
	p.RecalculateBaseVitals(ds)
}

// applyWeaponTitleBonus resuelve y almacena los bonos de WeaponTitleData.shn
// (MinAdd, MaxAdd, SP1..3_Reference/Type/Value) del arma equipada (so_weapontitle @ 0x004A9C90).
func (p *ZonePlayer) applyWeaponTitleBonus(wtCat *WeaponTitleCatalog, iac *ItemAttributeClass) {
	if p == nil || wtCat == nil || iac == nil {
		return
	}
	mobID := iac.WPTitleID
	if mobID == 0 || mobID == 0xFFFF {
		return
	}
	var bestDef *WeaponTitleDef
	// Determinar el grado real alcanzado a partir de los 3 slots mobkills[3] si existe coincidencia
	var matchedKills uint32
	foundKills := false
	for i := 0; i < 3; i++ {
		if iac.WPMobKills[i].MobID == mobID {
			matchedKills = iac.WPMobKills[i].KillCount
			foundKills = true
			break
		}
	}
	if foundKills {
		for _, def := range wtCat.Rows {
			if def != nil && def.MobID == mobID && matchedKills >= def.MobKillCount {
				if bestDef == nil || def.Level >= bestDef.Level {
					bestDef = def
				}
			}
		}
	}
	if bestDef == nil {
		key := (uint32(mobID) << 8) | uint32(iac.WPTitleGrade)
		bestDef = wtCat.ByKey[key]
	}
	if bestDef == nil {
		// Fallback al nivel 0 si existe para ese MobID
		bestDef = wtCat.ByKey[(uint32(mobID) << 8)]
	}
	if bestDef == nil {
		return
	}
	p.EquipWTMobID = bestDef.MobID
	p.EquipWTGrade = bestDef.Level
	p.EquipWTMinAdd = bestDef.MinAdd
	p.EquipWTMaxAdd = bestDef.MaxAdd
	p.EquipWTSP[0] = struct {
		Ref   uint8
		Type  uint16
		Value uint32
	}{Ref: bestDef.SP1Ref, Type: bestDef.SP1Type, Value: bestDef.SP1Value}
	p.EquipWTSP[1] = struct {
		Ref   uint8
		Type  uint16
		Value uint32
	}{Ref: bestDef.SP2Ref, Type: bestDef.SP2Type, Value: bestDef.SP2Value}
	p.EquipWTSP[2] = struct {
		Ref   uint8
		Type  uint16
		Value uint32
	}{Ref: bestDef.SP3Ref, Type: bestDef.SP3Type, Value: bestDef.SP3Value}

	// Efectos SP con Reference == 0 aplican de forma pasiva global al equipar el arma
	for _, sp := range p.EquipWTSP {
		if sp.Ref == 0 && sp.Value > 0 && sp.Type == 1 {
			p.EquipCriRate += sp.Value
		}
	}
}

// ApplyWeaponTitleDamageBonus aplica MinAdd/MaxAdd (permille) y SP1..3 (Reference==1)
// de WeaponTitleData.shn al daño infligido contra el MobID del título activo del arma.
func (p *ZonePlayer) ApplyWeaponTitleDamageBonus(targetMobID uint16, dmg int) int {
	if p == nil || dmg <= 0 || targetMobID == 0 || p.EquipWTMobID != targetMobID {
		return dmg
	}
	out := dmg
	minAdd := int(p.EquipWTMinAdd)
	maxAdd := int(p.EquipWTMaxAdd)
	if maxAdd < minAdd {
		maxAdd = minAdd
	}
	if maxAdd >= 1000 {
		mult := minAdd
		if maxAdd > minAdd {
			mult = minAdd + rand.Intn(maxAdd-minAdd+1)
		}
		if mult > 0 {
			out = (out * mult) / 1000
		}
	} else if maxAdd > 0 {
		add := minAdd
		if maxAdd > minAdd {
			add = minAdd + rand.Intn(maxAdd-minAdd+1)
		}
		out += add
	}
	for _, sp := range p.EquipWTSP {
		if sp.Ref == 1 && sp.Value > 0 && sp.Type == 1 {
			out += int(sp.Value)
		}
	}
	if out < 1 {
		out = 1
	}
	return out
}

// clampHP16 acota un valor entero de HP/SP al rango no-negativo de int16 [0..32767]
// para llamadas a SaveCharStats sin riesgo de desbordamiento negativo en niveles altos.
func clampHP16(v int) int16 {
	if v < 0 {
		return 0
	}
	if v > 32767 {
		return 32767
	}
	return int16(v)
}

// WriteLook serializa la apariencia visual del avatar según PROTO_AVATAR_SHAPE_INFO (4 bytes).
func (p *ZonePlayer) WriteLook(pw *protocol.PacketWriter) {
	var genderBit byte = 0
	if p.Char.Male {
		genderBit = 1
	}
	race := p.Char.Race
	if race == 0 {
		race = 1
	}
	val := byte((race & 0x03) | ((p.Char.Job & 0x1F) << 2) | ((genderBit & 0x01) << 7))
	pw.WriteByte(val)
	pw.WriteByte(p.Char.Hair)
	pw.WriteByte(p.Char.HairColor)
	pw.WriteByte(p.Char.Face)
}

// getEffectiveVisualEquip retorna el ItemID visible para un slot clásico de costume,
// dando prioridad al slot Vanity (31..44) si el jugador tiene uno equipado.
func (p *ZonePlayer) getEffectiveVisualEquip(classicSlot byte, fallbackSlots ...byte) uint16 {
	if p == nil || p.Char == nil {
		return 0
	}
	if vanitySlot := ClassicToVanitySlot(classicSlot); vanitySlot != 0 {
		if id := p.Char.GetEquip(vanitySlot); id != 0 && id != 0xFFFF {
			return id
		}
	}
	if id := p.Char.GetEquip(classicSlot); id != 0 && id != 0xFFFF {
		return id
	}
	for _, fb := range fallbackSlots {
		if id := p.Char.GetEquip(fb); id != 0 && id != 0xFFFF {
			return id
		}
	}
	return 0
}

// WriteEquipment serializa el equipamiento según PROTO_EQUIPMENT (43 bytes oficiales en PDB).
// Empaqueta los niveles de mejora (0..15) de las 5 partes visuales en 3 bytes contiguos.
func (p *ZonePlayer) WriteEquipment(pw *protocol.PacketWriter) {
	pw.WriteUint16(p.Char.GetEquip(Slot_Helm))                                      // Equ_Head
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_Mask))                            // Equ_Mouth
	pw.WriteUint16(p.Char.GetEquip(Slot_Weapon))                                    // Equ_RightHand
	pw.WriteUint16(p.Char.GetEquip(Slot_Armor))                                     // Equ_Body
	pw.WriteUint16(p.Char.GetEquip(Slot_Weapon2))                                   // Equ_LeftHand (Shield/Dual)
	pw.WriteUint16(p.Char.GetEquip(Slot_Pants))                                     // Equ_Pant
	pw.WriteUint16(p.Char.GetEquip(Slot_Boots))                                     // Equ_Boot
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_CostumeBoots))                    // Equ_AccBoot
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_CostumePants))                    // Equ_AccPant
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_CostumeArmor))                    // Equ_AccBody
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_Hat, Slot_CostumeHelm))           // Equ_AccHeadA
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_Pet))                             // Equ_MiniMon_R (slot 28 / Vanity 40)
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_Glasses))                         // Equ_Eye
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_CostumeShield))                   // Equ_AccLeftHand
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_CostumeWeapon))                   // Equ_AccRightHand
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_Wing))                            // Equ_AccBack
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_CosEffect))                       // Equ_CosEff
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_Tail))                            // Equ_AccHip
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_Minimon1))                        // Equ_Minimon (slot 25 / Vanity 38)
	pw.WriteUint16(p.getEffectiveVisualEquip(Slot_AccShield))                       // Equ_AccShield

	// Serialización exacta de los 3 bytes de upgrade visual de Zone.pdb
	var rh, lh, body, pants, boots byte
	if p.Char != nil && p.Char.EquipUpgrades != nil {
		rh = p.Char.EquipUpgrades[Slot_Weapon] & 0x0F
		lh = p.Char.EquipUpgrades[Slot_Weapon2] & 0x0F
		body = p.Char.EquipUpgrades[Slot_Armor] & 0x0F
		pants = p.Char.EquipUpgrades[Slot_Pants] & 0x0F
		boots = p.Char.EquipUpgrades[Slot_Boots] & 0x0F
	}
	pw.WriteBytes([]byte{
		rh | (lh << 4),
		body | (pants << 4),
		boots,
	})
}

// WriteDetailedInfo serializa PROTO_NC_CHAR_BASE_CMD (105 bytes oficiales en PDB).
func (p *ZonePlayer) WriteDetailedInfo(pw *protocol.PacketWriter) {
	pw.WriteUint32(uint32(p.Char.ID))                    // chrregnum
	pw.WriteString(p.Char.Name, 20)                      // charid (Name5: 20 bytes)
	pw.WriteByte(p.Char.Slot)                            // slotno
	pw.WriteByte(p.Char.Level)                           // Level
	pw.WriteUint64(uint64(p.Char.TCharacterState.Exp))   // Experience
	pw.WriteUint16(0)                                    // CurPwrStone
	pw.WriteUint16(0)                                    // CurGrdStone
	pw.WriteUint16(uint16(p.StonesHP))                   // CurHPStone
	pw.WriteUint16(uint16(p.StonesSP))                   // CurSPStone
	pw.WriteUint32(uint32(p.Char.CurHP))                 // CurHP
	pw.WriteUint32(uint32(p.Char.CurSP))                 // CurSP
	pw.WriteUint32(uint32(p.CurLP))                      // CurLP
	pw.WriteUint32(uint32(p.Char.TCharacterState.Fame))  // fame
	pw.WriteUint64(uint64(p.Char.TCharacterState.Money)) // Cen (money)

	// logininfo: PROTO_NC_CHAR_BASE_CMD::LoginLocation (21 bytes)
	shortName := p.Char.TownName
	if p.CurrentMap != nil && p.CurrentMap.MapID != "" {
		shortName = p.CurrentMap.MapID
	}
	pw.WriteString(shortName, 12)       // currentmap (Name3: 12 bytes)
	pw.WriteUint32(uint32(p.Char.XPos)) // currentcoord.xy.x
	pw.WriteUint32(uint32(p.Char.YPos)) // currentcoord.xy.y
	pw.WriteByte(p.Rotation)            // currentcoord.dir

	// statdistribute: CHARSTATDISTSTR (6 bytes)
	pw.WriteByte(p.Str)                                     // Strength
	pw.WriteByte(p.End)                                     // Constitute
	pw.WriteByte(p.Dex)                                     // Dexterity
	pw.WriteByte(p.Int)                                     // Intelligence
	pw.WriteByte(p.Spr)                                     // MentalPower
	pw.WriteByte(byte(p.Char.TCharacter.RedistributePoint)) // RedistributePoint real

	pw.WriteByte(0)                 // pkyellowtime
	pw.WriteUint32(uint32(p.PKCount)) // pkcount
	pw.WriteUint16(0)               // prisonmin
	pw.WriteByte(p.Char.AdminLevel) // adminlevel real
	pw.Fill(4, 0)                   // flags (4 bytes)
}

// WriteDetailedInfoExtra serializa PROTO_NC_MAP_LOGIN_ACK (242 bytes oficiales en PDB).
func (p *ZonePlayer) WriteDetailedInfoExtra(pw *protocol.PacketWriter, levelUp bool) {
	if !levelUp {
		pw.WriteUint16(p.MapObjectID) // charhandle (2 bytes)
	}

	// CHAR_PARAMETER_DATA (232 bytes) — Zone.exe so_fill_CHAR_PARAMETER_DATA @ 0x005A2E00 + c_Storepure @ 0x00517BB9:
	// .base de Str..Men = LevelParam + PuntosRepartidos (así desnudo sin buffs .base == .change => blanco;
	// con equipo/buffs .change > .base => verde).
	pw.WriteUint64(p.PrevExp)                                       // PrevExp real
	pw.WriteUint64(p.NextExp)                                       // NextExp real
	pw.WriteUint32(uint32(p.LevelParam.Strength) + uint32(p.Str))   // Strength.base
	pw.WriteUint32(p.EffectiveStr())                                // Strength.change (Base + Equip + AbState)
	pw.WriteUint32(uint32(p.LevelParam.Constitution) + uint32(p.End)) // Constitute.base
	pw.WriteUint32(p.EffectiveCon())                                // Constitute.change
	pw.WriteUint32(uint32(p.LevelParam.Dexterity) + uint32(p.Dex))  // Dexterity.base
	pw.WriteUint32(p.EffectiveDex())                                // Dexterity.change
	pw.WriteUint32(uint32(p.LevelParam.Intelligence) + uint32(p.Int)) // Intelligence.base
	pw.WriteUint32(p.EffectiveInt())                                // Intelligence.change
	pw.WriteUint32(0)                                               // Wizdom.base (no usado en so_fill_CHAR_PARAMETER_DATA)
	pw.WriteUint32(0)                                               // Wizdom.change
	pw.WriteUint32(uint32(p.LevelParam.MentalPower) + uint32(p.Spr)) // MentalPower.base
	pw.WriteUint32(p.EffectiveMen())                                // MentalPower.change

	// WClow..MB: c_Storepure escribe 0 en todos los base (slots vtable CharClass +0x00..+0x1C = 0x449600);
	// total refleja so_RecalcEquipParam/Abstate/Passive/Last (so_fill_CHAR_PARAMETER_DATA @ 0x005A2E00).
	pw.WriteUint32(0)                  // WClow.base
	pw.WriteUint32(p.EffectiveMinWC()) // WClow.change
	pw.WriteUint32(0)                  // WChigh.base
	pw.WriteUint32(p.EffectiveMaxWC()) // WChigh.change
	pw.WriteUint32(0)                  // AC.base
	pw.WriteUint32(p.EffectiveAC())    // AC.change
	pw.WriteUint32(0)                  // TH.base
	pw.WriteUint32(p.EffectiveTH())    // TH.change
	pw.WriteUint32(0)                  // TB.base
	pw.WriteUint32(p.EffectiveTB())    // TB.change
	pw.WriteUint32(0)                  // MAlow.base
	pw.WriteUint32(p.EffectiveMinMA()) // MAlow.change
	pw.WriteUint32(0)                  // MAhigh.base
	pw.WriteUint32(p.EffectiveMaxMA()) // MAhigh.change
	pw.WriteUint32(0)                  // MR.base
	pw.WriteUint32(p.EffectiveMR())    // MR.change
	pw.WriteUint32(0)                  // MH.base
	pw.WriteUint32(p.EffectiveMH())    // MH.change
	pw.WriteUint32(0)                  // MB.base
	pw.WriteUint32(p.EffectiveMB())    // MB.change

	pw.WriteUint32(p.EffectiveMaxHP())         // MaxHp
	pw.WriteUint32(p.EffectiveMaxSP())         // MaxSp
	pw.WriteUint32(uint32(p.EffectiveMaxLP())) // MaxLp
	pw.WriteUint32(0)                          // MaxAp
	pw.WriteUint32(uint32(p.MaxStonesHP)) // MaxHPStone
	pw.WriteUint32(uint32(p.MaxStonesSP)) // MaxSPStone

	// PwrStone (16 bytes), GrdStone (16 bytes), Resistances (32 bytes): puestos a 0 en so_fill_CHAR_PARAMETER_DATA (+0xA8..+0xE7)
	pw.WriteBytes(make([]byte, 64))

	// logincoord: SHINE_XY_TYPE (8 bytes)
	if !levelUp {
		pw.WriteUint32(uint32(p.Char.XPos))
		pw.WriteUint32(uint32(p.Char.YPos))
	}
}

// Funcion para incrementar el contador de cambio de HP que lleva el paquete/cliente de hpchange
func (p *ZonePlayer) NextHPChangeOrder() uint16 {
	p.HPChangeOrder++
	if p.HPChangeOrder == 0 {
		p.HPChangeOrder = 1
	}
	return p.HPChangeOrder
}

// WriteCharacterDisplay serializa PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD (235 bytes exactos en PDB).
// Alineado con Zone.exe 0BriefInformationCharacter (0x00549090), sp_MakeTentBriefInfo (0x0056E720) y bia_Fill.
func (p *ZonePlayer) WriteCharacterDisplay(pw *protocol.PacketWriter) {
	var polymorphID uint16 = 0xFFFF
	for _, st := range p.ActiveStates {
		if st != nil && st.PolymorphID > 0 {
			polymorphID = st.PolymorphID
			break
		}
	}
	abBit := p.GetAbStateBit()

	displayName := p.Char.Name
	var guildID uint32 = uint32(p.GuildID)
	if p.CurrentMap != nil && p.CurrentMap.FieldEntry != nil && p.CurrentMap.FieldEntry.Combat.NameHide {
		displayName = ""
		guildID = 0
	}

	pw.WriteUint16(p.MapObjectID)     // 0x000 (0): unsigned short handle (2)
	pw.WriteString(displayName, 20)   // 0x002 (2): Name5 charid (20)
	pw.WriteInt32(int32(p.Char.XPos)) // 0x016 (22): coord.x (4)
	pw.WriteInt32(int32(p.Char.YPos)) // coord.y (4)
	pw.WriteByte(p.Rotation)          // coord.dir (1)
	pw.WriteByte(p.State)             // 0x01f (31): mode (1)
	pw.WriteByte(p.Char.Job)          // 0x020 (32): chrclass (1)
	p.WriteLook(pw)                   // 0x021 (33): PROTO_AVATAR_SHAPE_INFO (4)
	// 0x025 (37): shapedata union (45 bytes: CHARBRIEFINFO_NOTCAMP / CHARBRIEFINFO_CAMP / CHARBRIEFINFO_RIDE)
	if p.State == 4 {
		pw.WriteUint16(p.TentID)   // tentID (2): ItemID de ItemInfo.shn (31000=House_MushRoom, 31041=GoldCat, etc.)
		pw.WriteUint32(0xFFFFFFFF) // default camp placeholders (sp_MakeTentBriefInfo 0x0056E78C)
		pw.WriteUint32(0xFFFFFFFF)
		pw.WriteUint16(0xFFFF)
		pw.Fill(33, 0)
	} else if p.State == 5 && p.ActiveBooth != nil {
		pw.WriteUint16(p.TentID)   // CHARBRIEFINFO_BOOTH.camp (12B)
		pw.WriteUint32(0xFFFFFFFF)
		pw.WriteUint32(0xFFFFFFFF)
		pw.WriteUint16(0xFFFF)
		if p.ActiveBooth.IsSell {
			pw.WriteByte(1) // issell (1B)
		} else {
			pw.WriteByte(0)
		}
		pw.WriteBytes(p.ActiveBooth.Signboard[:]) // signboard (30B)
		pw.WriteUint16(0)                         // pad (2B -> total 45B)
	} else {
		p.WriteEquipment(pw) // 43 bytes
		pw.WriteUint16(0)    // 2 bytes pad
	}
	pw.WriteUint16(polymorphID)         // 0x052 (82): polymorph (2, 0xFFFF = sin transformación)
	pw.WriteByte(0xFF)                  // 0x054 (84): STOPEMOTICON_DESCRIPT.id (0xFF = ninguno en bic_InitBriefInfo)
	pw.WriteUint16(0)                   // 0x055 (85): STOPEMOTICON_DESCRIPT.frame (2)
	pw.WriteByte(p.CurrentTitleType)    // 0x057 (87): CHARTITLE_BRIEFINFO.Type (1)
	pw.WriteByte(p.CurrentTitleElement) // 0x058 (88): CHARTITLE_BRIEFINFO.ElementNo (1)
	pw.WriteUint16(p.CurrentTitleMobID) // 0x059 (89): CHARTITLE_BRIEFINFO.MobID (2)
	pw.WriteBytes(abBit[:])             // 0x05b (91): ABNORMAL_STATE_BIT abstatebit (99)
	pw.WriteUint32(guildID)             // 0x0be (190): myguild (4)
	pw.WriteByte(2)                     // 0x0c2 (194): type (1) = 2 en 0BriefInformationCharacter (0x005490F5)
	pw.WriteByte(0)                     // 0x0c3 (195): isGuildAcademyMember (1)
	if p.IsAutoPick {                   // 0x0c4 (196): IsAutoPick (1)
		pw.WriteByte(1)
	} else {
		pw.WriteByte(0)
	}
	pw.WriteByte(p.Char.Level)    // 0x0c5 (197): Level (1)
	pw.WriteString("", 32)        // 0x0c6 (198): sAnimation (32)
	pw.WriteUint16(p.MoverHandle) // 0x0e6 (230): nMoverHnd (2)
	pw.WriteByte(p.MoverSlot)     // 0x0e8 (232): nMoverSlot (1)
	pw.WriteByte(p.KQTeam)        // 0x0e9 (233): nKQTeamType (1)
	if p.hasActiveMinimonAutoUse() {
		pw.WriteByte(1) // 0x0ea (234): IsUseItemMinimon (1)
	} else {
		pw.WriteByte(0) // 0x0ea (234): IsUseItemMinimon (1)
	}
}

// HasActiveQuest verifica si el personaje tiene activa la misión questID (usado por fc_CanEnterIndun).
func (p *ZonePlayer) HasActiveQuest(questID int) bool {
	if p == nil || questID <= 0 {
		return false
	}
	if p.ActiveQuestIDs != nil && p.ActiveQuestIDs[questID] {
		return true
	}
	if p.CurrentMap != nil && p.CurrentMap.handler != nil && p.CurrentMap.handler.charRepo != nil && p.Char != nil {
		if quests, err := p.CurrentMap.handler.charRepo.GetCharacterQuests(p.Char.ID); err == nil {
			for _, q := range quests {
				if q != nil && q.QuestNo == questID && q.Status == 1 {
					return true
				}
			}
		}
	}
	return false
}

func (p *ZonePlayer) hasActiveMinimonAutoUse() bool {
	if p == nil {
		return false
	}
	for _, id := range p.MinimonNormalSlots {
		if id != 0 {
			return true
		}
	}
	for _, id := range p.MinimonChargedSlots {
		if id != 0 {
			return true
		}
	}
	return false
}

// SyncLearnedSkills sincroniza el caché en memoria de habilidades aprendidas del jugador.
func (p *ZonePlayer) SyncLearnedSkills(skills []*database.CharacterSkill) {
	if p == nil {
		return
	}
	p.LearnedSkills = make(map[uint16]*database.CharacterSkill, len(skills))
	for _, sk := range skills {
		if sk != nil {
			cp := *sk
			p.LearnedSkills[sk.SkillNo] = &cp
		}
	}
}

// HasSkill verifica si el jugador tiene aprendida la skill dada (csl_IsLearn).
func (p *ZonePlayer) HasSkill(skillID uint16) bool {
	if p == nil || p.LearnedSkills == nil {
		return false
	}
	_, ok := p.LearnedSkills[skillID]
	return ok
}

// GetLearnedSkill retorna la entrada aprendida de la skill o nil.
func (p *ZonePlayer) GetLearnedSkill(skillID uint16) *database.CharacterSkill {
	if p == nil || p.LearnedSkills == nil {
		return nil
	}
	return p.LearnedSkills[skillID]
}

// SetLearnedSkill registra o actualiza una skill aprendida en el caché en memoria.
func (p *ZonePlayer) SetLearnedSkill(sk *database.CharacterSkill) {
	if p == nil || sk == nil {
		return
	}
	if p.LearnedSkills == nil {
		p.LearnedSkills = make(map[uint16]*database.CharacterSkill)
	}
	cp := *sk
	p.LearnedSkills[sk.SkillNo] = &cp
}

// RemoveLearnedSkill elimina una skill aprendida del caché en memoria.
func (p *ZonePlayer) RemoveLearnedSkill(skillID uint16) {
	if p == nil || p.LearnedSkills == nil {
		return
	}
	delete(p.LearnedSkills, skillID)
}

// GetSkillEmpower retorna los 4 niveles de empoderamiento (0..5) de una skill aprendida:
// track 0 = damage/heal, track 1 = SP, track 2 = keepTime, track 3 = coolTime.
func (p *ZonePlayer) GetSkillEmpower(skillID uint16) (dmg, sp, keepTime, coolTime uint8) {
	sk := p.GetLearnedSkill(skillID)
	if sk == nil {
		return 0, 0, 0, 0
	}
	return sk.SkillPowerDemage, sk.SkillPowerSP, sk.SkillPowerKeepTime, sk.SkillPowerCoolTime
}

// TotalEmpowerUsed suma todos los puntos de empower invertidos en todas las skills aprendidas (csl_EmpowerSummary).
func (p *ZonePlayer) TotalEmpowerUsed() int {
	if p == nil || p.LearnedSkills == nil {
		return 0
	}
	total := 0
	for _, sk := range p.LearnedSkills {
		if sk != nil {
			total += int(sk.SkillPowerDemage) + int(sk.SkillPowerSP) + int(sk.SkillPowerKeepTime) + int(sk.SkillPowerCoolTime)
		}
	}
	return total
}

// MaxEmpowerPoints retorna el máximo de puntos de empower disponibles según nivel del personaje.
// En Fiesta Online oficial se gana 1 punto de empower por cada nivel a partir de nivel 2 (level - 1).
func (p *ZonePlayer) MaxEmpowerPoints() int {
	if p == nil || p.Char == nil || p.Char.Level <= 1 {
		return 0
	}
	return int(p.Char.Level) - 1
}

// NextSkillCastIndex genera un castIndex dinámico no nulo (1..65535), equivalente a sbec_GetIndex en Zone.exe.
func (p *ZonePlayer) NextSkillCastIndex() uint16 {
	if p == nil {
		return 1
	}
	p.NextCastIndex++
	if p.NextCastIndex == 0 {
		p.NextCastIndex = 1
	}
	return p.NextCastIndex
}
