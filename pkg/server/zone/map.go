package zone

import (
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/blockinfo"
	"github.com/iFeddy/XelionCore/pkg/data/field"
	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/data/npc"
	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/script/lua"
)

// ZoneNPC representa un NPC o Gate activo en una instancia de mapa según la definición oficial.
type ZoneNPC struct {
	Handle      uint16
	MobID       uint16
	Name        string
	Map         string
	X           int32
	Y           int32
	Direct      int16
	Menu        uint8
	Role        string
	RoleArg     string
	IsGate      bool
	GateToWhere string
}

// GateLinkArg devuelve la clave de LinkTable.json (RoleArg) con fallback a GateToWhere.
func (n *ZoneNPC) GateLinkArg() string {
	if n == nil {
		return ""
	}
	if n.RoleArg != "" {
		return n.RoleArg
	}
	return n.GateToWhere
}

// GetHandle implementa GridEntity para ZoneNPC.
func (n *ZoneNPC) GetHandle() uint16 {
	return n.Handle
}

// GetPosition implementa GridEntity para ZoneNPC.
func (n *ZoneNPC) GetPosition() (int, int) {
	return int(n.X), int(n.Y)
}

// GetEntityType implementa GridEntity para ZoneNPC.
func (n *ZoneNPC) GetEntityType() GridEntityType {
	return GridEntityNPC
}

// GetClient implementa GridEntity para ZoneNPC.
func (n *ZoneNPC) GetClient() *network.Client {
	return nil
}

// WriteRegenMob serializa la entrada oficial de 149 bytes de PROTO_NC_BRIEFINFO_REGENMOB_CMD / MOB_CMD para un NPC o Gate.
// Verificado en Zone.exe ShineNPC::so_SetGateBriefInform (0x00557BC0) y ShineMob::so_mob_Regenerate (0x004B41B0).
func (n *ZoneNPC) WriteRegenMob(pw *protocol.PacketWriter) {
	pw.WriteUint16(n.Handle)               // 0x00: handle (2B)
	pw.WriteByte(0)                        // 0x02: mode (1B, 0=vivo/normal en so_mob_Regenerate)
	pw.WriteUint16(n.MobID)                // 0x03: mobid (2B)
	pw.WriteInt32(n.X)                     // 0x05: coord.x (4B)
	pw.WriteInt32(n.Y)                     // 0x09: coord.y (4B)
	pw.WriteByte(encodeCoordDir(n.Direct)) // 0x0D: coord.dir (1B, direct/2)
	if n.IsGate {
		pw.WriteByte(1)                   // 0x0E: flagstate = 1 (gate)
		pw.WriteString(n.GateToWhere, 12) // 0x0F: gate2where (12B)
		pw.Fill(87, 0)                    // 0x1B: resto de unión flag[99]
	} else {
		pw.WriteByte(0) // 0x0E: flagstate = 0
		pw.Fill(99, 0)  // 0x0F: abstatebit (99B)
	}
	pw.WriteString("", 32) // 0x72: sAnimation (32B)
	pw.WriteByte(0)        // 0x92: nAnimationLevel (1B)
	pw.WriteByte(0)        // 0x93: nKQTeamType (1B)
	pw.WriteByte(0)        // 0x94: bRegenAni (1B)
}

// DropAttrLootingBit es el bit 3 (0x08) de PROTO_NC_BRIEFINFO_DROPEDITEM_CMD.attr
// verificado en Zone.exe ShineDropItem::so_drpitm_CanLootingBitSet @ 0x0052A4A0 (al << 3; and al, 8).
const DropAttrLootingBit byte = 0x08

// CanPlayerLoot evalúa si el jugador p puede recoger este drop en el instante now
// (Zone.exe ShineDropItem::so_drpitm_CanLooting @ 0x0052A4E0).
func (d *ZoneDroppedItem) CanPlayerLoot(p *ZonePlayer, now time.Time) bool {
	if d == nil {
		return false
	}
	if d.AllCanLoot || d.OwnerCharID == 0 {
		return true
	}
	if !d.OwnerExpiresAt.IsZero() && !now.Before(d.OwnerExpiresAt) {
		return true
	}
	return p != nil && p.Char != nil && d.OwnerCharID == p.Char.ID
}

// AttrForViewer calcula el byte attr (offset 0x0E) personalizado por destinatario:
// bits 0..2 = rareness, bit 3 (0x08) = looting (1 si p puede recogerlo, 0 si no).
func (d *ZoneDroppedItem) AttrForViewer(p *ZonePlayer, now time.Time) byte {
	attr := d.Attr & 0x07
	if d.CanPlayerLoot(p, now) {
		attr |= DropAttrLootingBit
	}
	return attr
}

// WriteDropEntry serializa las 15 bytes oficiales de PROTO_NC_BRIEFINFO_DROPEDITEM_CMD (0x1C0A) y entradas de ITEMONFIELD_CMD (0x1C0B).
func (d *ZoneDroppedItem) WriteDropEntry(pw *protocol.PacketWriter) {
	pw.WriteUint16(d.Handle)        // 0x00: handle (2B)
	pw.WriteUint16(d.ItemID)        // 0x02: itemid (2B)
	pw.WriteInt32(d.X)              // 0x04: location.x (4B)
	pw.WriteInt32(d.Y)              // 0x08: location.y (4B)
	pw.WriteUint16(d.DropMobHandle) // 0x0C: dropmobhandle (2B)
	pw.WriteByte(d.Attr)            // 0x0E: attr (1B)
}

// WriteDropEntryForViewer serializa los 15 bytes de 0x1C0A/0x1C0B calculando el bit looting (0x08) para el jugador p.
func (d *ZoneDroppedItem) WriteDropEntryForViewer(pw *protocol.PacketWriter, p *ZonePlayer, now time.Time) {
	pw.WriteUint16(d.Handle)              // 0x00: handle (2B)
	pw.WriteUint16(d.ItemID)              // 0x02: itemid (2B)
	pw.WriteInt32(d.X)                    // 0x04: location.x (4B)
	pw.WriteInt32(d.Y)                    // 0x08: location.y (4B)
	pw.WriteUint16(d.DropMobHandle)       // 0x0C: dropmobhandle (2B)
	pw.WriteByte(d.AttrForViewer(p, now)) // 0x0E: attr (1B: rareness[0..2] | looting[3])
}

// BroadcastDropToAOI envía PROTO_NC_BRIEFINFO_DROPEDITEM_CMD (0x1C0A) personalizado por jugador en AOI
// (replicando ShineDropItem::so_drpitm_CanLootingBitSet @ 0x0052A420).
func (m *ZoneMap) BroadcastDropToAOI(di *ZoneDroppedItem, now time.Time) {
	if m == nil || m.grid == nil || di == nil {
		return
	}
	players := m.grid.GetSurroundingPlayers(int(di.X), int(di.Y))
	for _, viewer := range players {
		if viewer == nil || viewer.Client == nil || viewer.HideExceptMe {
			continue
		}
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_DROPEDITEM_CMD)
		di.WriteDropEntryForViewer(pw, viewer, now)
		_ = viewer.Client.SendPacket(pw)
	}
}

// ZoneMoverBrief modela una entrada PROTO_NC_BRIEFINFO_REGENMOVER_CMD (139B) para lotes PROTO_NC_BRIEFINFO_MOVER_CMD (0x1C1B).
type ZoneMoverBrief struct {
	Handle     uint16
	ID         uint32
	HP         uint32
	X          int32
	Y          int32
	Direct     int16
	AbstateBit [99]byte
	Grade      uint8
	SlotHandle [10]uint16
}

// WriteRegenMover serializa 139 bytes exactos de PROTO_NC_BRIEFINFO_REGENMOVER_CMD (Zone.exe bixmv_Send 0x0043E0D0).
func (mv *ZoneMoverBrief) WriteRegenMover(pw *protocol.PacketWriter) {
	pw.WriteUint16(mv.Handle)
	pw.WriteUint32(mv.ID)
	pw.WriteUint32(mv.HP)
	pw.WriteInt32(mv.X)
	pw.WriteInt32(mv.Y)
	pw.WriteByte(encodeCoordDir(mv.Direct))
	pw.WriteBytes(mv.AbstateBit[:])
	pw.WriteByte(mv.Grade)
	for i := 0; i < 10; i++ {
		pw.WriteUint16(mv.SlotHandle[i])
	}
}

// AllocMoverHandle asigna un handle único en el mapa para una entidad Mover (rango 45000..59999).
func (m *ZoneMap) AllocMoverHandle() uint16 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.nextMoverHandle < 45000 || m.nextMoverHandle >= 59999 {
		m.nextMoverHandle = 45000
	}
	h := m.nextMoverHandle
	m.nextMoverHandle++
	return h
}

// RegisterMover registra una entidad Mover activa en el mapa.
func (m *ZoneMap) RegisterMover(mv *ZoneMoverBrief) {
	if mv == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeMovers == nil {
		m.activeMovers = make(map[uint16]*ZoneMoverBrief)
	}
	m.activeMovers[mv.Handle] = mv
}

// GetMover recupera una entidad Mover activa por su handle.
func (m *ZoneMap) GetMover(handle uint16) *ZoneMoverBrief {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.activeMovers == nil {
		return nil
	}
	return m.activeMovers[handle]
}

// GetActiveMovers devuelve una copia de las entidades Mover activas en el mapa.
func (m *ZoneMap) GetActiveMovers() []*ZoneMoverBrief {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.activeMovers) == 0 {
		return nil
	}
	out := make([]*ZoneMoverBrief, 0, len(m.activeMovers))
	for _, mv := range m.activeMovers {
		if mv != nil {
			out = append(out, mv)
		}
	}
	return out
}

// UnregisterMover elimina una entidad Mover activa del mapa.
func (m *ZoneMap) UnregisterMover(handle uint16) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeMovers != nil {
		delete(m.activeMovers, handle)
	}
}

// ZoneMagicFieldBrief modela una entrada PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD (16B) para MAGICFIELDINFO_CMD (0x1C0D).
type ZoneMagicFieldBrief struct {
	Handle  uint16
	Caster  uint16
	SkillID uint16
	X       int32
	Y       int32
	Radius  uint16
}

// WriteMagicFieldSpread serializa 16 bytes exactos de PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD.
func (mf *ZoneMagicFieldBrief) WriteMagicFieldSpread(pw *protocol.PacketWriter) {
	pw.WriteUint16(mf.Handle)
	pw.WriteUint16(mf.Caster)
	pw.WriteUint16(mf.SkillID)
	pw.WriteInt32(mf.X)
	pw.WriteInt32(mf.Y)
	pw.WriteUint16(mf.Radius)
}

// ZoneDoorBrief modela una entrada PROTO_NC_BRIEFINFO_BUILDDOOR_CMD (48B) para PROTO_NC_BRIEFINFO_DOOR_CMD (0x1C10).
type ZoneDoorBrief struct {
	Handle     uint16
	MobID      uint16
	X          int32
	Y          int32
	Direct     int16
	DoorState  byte
	BlockIndex string
	Scale      uint16
}

// WriteBuildDoor serializa 48 bytes exactos de PROTO_NC_BRIEFINFO_BUILDDOOR_CMD (Zone.exe 0BriefInformationDoor 0x00549260).
func (d *ZoneDoorBrief) WriteBuildDoor(pw *protocol.PacketWriter) {
	scale := d.Scale
	if scale == 0 {
		scale = 1000 // 0x3e8 default en 0BriefInformationDoor (0x005492B6)
	}
	pw.WriteUint16(d.Handle)
	pw.WriteUint16(d.MobID)
	pw.WriteInt32(d.X)
	pw.WriteInt32(d.Y)
	pw.WriteByte(encodeCoordDir(d.Direct))
	pw.WriteByte(d.DoorState)
	pw.WriteString(d.BlockIndex, 32)
	pw.WriteUint16(scale)
}

// ZoneDroppedItem representa un ítem tirado en el suelo del mapa según PROTO_NC_BRIEFINFO_DROPEDITEM_CMD (0x1C0A).
type ZoneDroppedItem struct {
	Handle         uint16
	ItemID         uint16
	Lot            uint32
	Flags          int
	X              int32
	Y              int32
	DropMobHandle  uint16
	Attr           uint8
	OwnerCharID    int
	OwnerExpiresAt time.Time
	AllCanLoot     bool
	IsCenDrop      bool
	UpgradeLevel   byte
	StatOptions    []item.ItemStatOption
	SavedOptions   map[int16]int64 // Preserva todas las opciones de tItemOptions cuando un jugador tira un ítem al suelo
	DespawnAfter   time.Duration   // ItemInfoServer.shn Vanish (ms); 0 usa DefaultDropDespawnAge
	CreatedAt      time.Time
}

// GetHandle implementa GridEntity para ZoneDroppedItem.
func (d *ZoneDroppedItem) GetHandle() uint16 {
	return d.Handle
}

// GetPosition implementa GridEntity para ZoneDroppedItem.
func (d *ZoneDroppedItem) GetPosition() (int, int) {
	return int(d.X), int(d.Y)
}

// GetEntityType implementa GridEntity para ZoneDroppedItem.
func (d *ZoneDroppedItem) GetEntityType() GridEntityType {
	return GridEntityItem
}

// GetClient implementa GridEntity para ZoneDroppedItem.
func (d *ZoneDroppedItem) GetClient() *network.Client {
	return nil
}

// ActiveMagicField representa una zona persistente de daño/control en el suelo (Inferno, FrostNova, etc.).
type ActiveMagicField struct {
	Handle             uint16
	Caster             *ZonePlayer
	SkillDef           *SkillDef
	X                  int32
	Y                  int32
	Radius             uint16
	EmpDmg             uint8
	EmpKeep            uint8
	CastIndex          uint16
	ExpiresAt          time.Time
	FirstTickAt        time.Time
	LastTickAt         time.Time
	TickInterval       time.Duration
	RotationSpeedRight int
	RotationAngle      float64
	IsPartyHeal        bool
	IsAoEMagicField    bool
}

// ZoneMap manages the players and entities inside a single map instance with spatial grid AOI.
type ZoneMap struct {
	mu                 sync.RWMutex
	ID                 uint16
	MapID              string // Identificador único en runtime (instancia o mapa normal)
	BaseMapID          string // Clave oficial en FieldList.json / MapInfo.shn / NPC / MobRegen
	Name               string
	ShortName          string
	Width              int
	Height             int
	Sight              int
	IsInside           bool
	MapInfo            *MapInfoEntry
	nextObjID            uint16
	nextDropHandle       uint16
	nextMoverHandle      uint16
	nextPetHandle        uint16
	nextMagicFieldHandle uint16
	players            map[uint16]*ZonePlayer
	npcs               map[uint16]*ZoneNPC
	mobs               map[uint16]*ZoneMonster
	pets               map[uint16]*ZonePet
	activeMovers       map[uint16]*ZoneMoverBrief
	monstersSnapshot   []*ZoneMonster
	monstersDirty      bool
	gates              []*ZoneNPC
	droppedItems       map[uint16]*ZoneDroppedItem
	magicFields        []*ActiveMagicField
	skillSummons       []*ActiveSkillSummon
	tents              map[uint16]uint16 // MapObjectID -> tentID
	grid               *SpatialGrid
	blockInfo          *blockinfo.MapBlockInformation
	shab               *blockinfo.ArenaAttribute
	doors              *blockinfo.MapDoorArray
	aid                *blockinfo.AreaInfoData
	doorsByHandle      map[uint16]*ZoneDoorBrief
	doorsByBlock       map[string]*ZoneDoorBrief
	onAreaTransition   func(areaName string, p *ZonePlayer, entered bool)
	gameLoop           *MapGameLoop
	FieldEntry         *field.FieldEntry
	dataStore          *DataStore
	handler            *Handler
	mobCatalog         *MobCatalog
	regenGroups        map[string]*MobRegenGroup
	luaEngine          *lua.Engine
	petLuaEngine       *lua.Engine
	loadedAIScripts    map[string]bool
	worldBridge        *ZoneWorldBridge
	aiTimersSec        map[int]int64
	FieldDropRateBonus int // FieldMap::fm_GetFieldBonus (escala /1000, ej. +200 = +20%)

	// Estado PvP / ReviveItem / Dificultad de instancia (Zone.exe FieldMap+0x54 / sp_NC_MAP_LOGINCOMPLETE_CMD)
	FreePKActive     bool          // FieldMap+0x54 fm_PKField (FieldAttr.Combat.IsFreePk o cSetFreeBattle / &SetPVP / &setpk)
	FreePKOverride   *bool         // Override dinámico vía &setpk / &SetPVP / cSetFreeBattle (permite apagar PK incluso en mapas IsFreePk/IsPartyBattle)
	CanUseReviveItem bool          // cSetCanUseReviveItem -> 0x182B (default true)
	IndunLevel       ID_LEVEL_TYPE // ILT_EASY(0)/ILT_NORMAL(1)/ILT_HARD(2)/ILT_MAX(3=no instancia)

	// Campos de subsistemas de la Fase 15 (Instancias Lua, KQ, Guild Tournament y Bodas)
	IsInstance         bool
	InstanceKind       string // "ID", "KQ", "GT", "Wedding"
	InstanceDefID      uint16
	InstanceLimitSec   int
	InstanceStartedAt  time.Time
	ScenarioInterrupts map[string]string // EventName -> Lua callback
	FieldScriptFuncs   map[string]string // EventName ("MapLogin", etc.) -> Lua func name
	AIScriptFuncs      map[uint32]map[string]string
	VanishTimers       map[string]int64
	NPCInteractCB      map[uint32]string // npcHandle -> Lua callback
	KQScoreRed         int
	KQScoreBlue        int
	KQWinRed           int
	KQWinBlue          int
	KQTeamByChar       map[int]int
	KQHandle           uint32 // FieldMap+0x3C (exe: 0x004980C3 / 0x00497383, 0xFFFFFFFF = unbound)
	KQID               uint16 // FieldMap+0x40 (exe: 0x004980C6 / 0x00497386, 0xFFFF = unbound)
	KQScriptActive     bool   // CinemaComplex active film count > 0 (exe: 0x0043FC35)
	KQScriptName       string // Active KQ script name for cc_DropFilm / cc_PlayFilm
	KQInitValue        string // Active KQ script init value
	kqScriptTable      string // Tabla global Lua para scripts KQ migrados (ej. KQConditionOfHero)
	GTState            *GuildTournamentMatch
	WeddingState       *WeddingCeremonyState
}

// NewZoneMap creates a new map instance with real metadata and starts its GameLoop.
func NewZoneMap(id uint16, mapID, name string) *ZoneMap {
	zm := &ZoneMap{
		ID:             id,
		MapID:          mapID,
		BaseMapID:      mapID,
		Name:           name,
		ShortName:      mapID,
		Sight:          DefaultMinSight,
		nextObjID:      1,
		nextDropHandle: DropItemHandleMin,
		nextPetHandle:  PetHandleMin,
		players:        make(map[uint16]*ZonePlayer),
		npcs:           make(map[uint16]*ZoneNPC),
		mobs:           make(map[uint16]*ZoneMonster),
		pets:           make(map[uint16]*ZonePet),
		droppedItems:   make(map[uint16]*ZoneDroppedItem),
		tents:          make(map[uint16]uint16),
		doorsByHandle:  make(map[uint16]*ZoneDoorBrief),
		doorsByBlock:   make(map[string]*ZoneDoorBrief),
		grid:           NewSpatialGrid(DefaultMinSight),
		KQHandle:         kqInvalidHandle,
		KQID:             kqInvalidID,
		CanUseReviveItem: true,
		IndunLevel:       ILT_MAX,
	}
	zm.worldBridge = &ZoneWorldBridge{zMap: zm}
	zm.gameLoop = NewMapGameLoop(zm)
	zm.gameLoop.Start()
	return zm
}

// GetFieldMapType devuelve el FIELD_MAP_TYPE oficial (0..4) para PROTO_NC_MAP_FIELD_ATTRIBUTE_CMD (0x1827).
func (m *ZoneMap) GetFieldMapType() FIELD_MAP_TYPE {
	if m == nil {
		return FMT_NORMAL
	}
	if m.FieldEntry != nil {
		return FIELD_MAP_TYPE(m.FieldEntry.FieldMapType)
	}
	if m.IsInstance {
		switch strings.ToUpper(m.InstanceKind) {
		case "KQ":
			return FMT_KINGDOMQUEST
		case "TUTORIAL":
			return FMT_TUTORIAL
		default:
			return FMT_INSTANCEDUNGEON
		}
	}
	return FMT_NORMAL
}

// IsFreePKActive indica si el mapa tiene activo FreePKZone (FieldAttr.Combat.IsFreePk o cSetFreeBattle/&SetPVP/&setpk).
func (m *ZoneMap) IsFreePKActive() bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	override := m.FreePKOverride
	active := m.FreePKActive
	fe := m.FieldEntry
	m.mu.RUnlock()
	if override != nil {
		return *override
	}
	if active {
		return true
	}
	return fe != nil && fe.Combat.IsFreePk
}

// SetFreePKActive activa o desactiva dinámicamente FreePKZone (cSetFreeBattle @ 0x005EBFE0 / &SetPVP @ 0x00420230 / &setpk)
// y difunde PROTO_NC_MAP_FREEPKZONE_ON_CMD (0x1812) o OFF_CMD (0x1813) a todos los jugadores del mapa.
func (m *ZoneMap) SetFreePKActive(enabled bool) {
	if m == nil {
		return
	}
	v := enabled
	m.mu.Lock()
	m.FreePKActive = enabled
	m.FreePKOverride = &v
	m.mu.Unlock()
	op := protocol.PROTO_NC_MAP_FREEPKZONE_OFF_CMD
	if enabled {
		op = protocol.PROTO_NC_MAP_FREEPKZONE_ON_CMD
	}
	m.Broadcast(protocol.NewPacketWriter(op), 0)
}

// IsPartyBattleZone indica si el mapa es una Free Battle Zone (Fbattle01..04) o un mapa Abyss PvP (11 mapas).
func (m *ZoneMap) IsPartyBattleZone() bool {
	if m == nil || m.FieldEntry == nil {
		return false
	}
	m.mu.RLock()
	override := m.FreePKOverride
	m.mu.RUnlock()
	if override != nil && !*override {
		return false
	}
	return m.FieldEntry.Combat.IsPartyBattle
}

// IsTeamPVPKQActive indica si el mapa tiene activo combate PvP por equipos KQ (0x1828).
// IsTeamPVPKQActive porta 1:1 ShinePlayer::so_IsTeamPVPKQ (re/XelZone.exe @ 0x0055D6C0..0x0055D6FA):
// consulta fm_GetKQhandle() en KQContainer y verifica exclusivamente elem.Info.IsTeamPVP != 0 (offset +0x16C).
// No usa FieldAttr.Combat.IsPkKq ni MapInfo.KingdomMap==4 (Abyss/PartyBattle maps).
func (m *ZoneMap) IsTeamPVPKQActive() bool {
	if m == nil {
		return false
	}
	kqHnd := m.fm_GetKQhandle()
	if kqHnd != kqInvalidHandle && m.handler != nil {
		if elem, _, ok := m.handler.kqState().container.kqc_SearchHandle(kqHnd); ok && elem != nil {
			return elem.Info.IsTeamPVP != 0
		}
	}
	return false
}

// SetCanUseReviveItem configura si se permiten ítems de resurrección en el mapa (cSetCanUseReviveItem)
// y difunde PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD (0x182B, 1B) a todo el mapa.
func (m *ZoneMap) SetCanUseReviveItem(enabled bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.CanUseReviveItem = enabled
	m.mu.Unlock()
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD)
	if enabled {
		pw.WriteByte(1)
	} else {
		pw.WriteByte(0)
	}
	m.Broadcast(pw, 0)
}

// EffectiveModeIDLv retorna el ModeIDLv activo de una instancia (1=Normal, 2=Hard) para MapBuff.shn,
// o 0 si no es una instancia con dificultad asignada.
func (m *ZoneMap) EffectiveModeIDLv() uint32 {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	lvl := m.IndunLevel
	m.mu.RUnlock()
	if lvl < ILT_MAX {
		return uint32(lvl)
	}
	return 0
}

// EffectiveBaseMapID retorna la clave oficial de mapa base (BaseMapID si está definida, fallback MapID).
func (m *ZoneMap) EffectiveBaseMapID() string {
	if m == nil {
		return ""
	}
	if m.BaseMapID != "" {
		return m.BaseMapID
	}
	return m.MapID
}

// SetSight configura el radio de visión AOI del mapa desde MapInfo.Sight (piso DefaultMinSight = 1600).
func (m *ZoneMap) SetSight(sight int) {
	if m == nil {
		return
	}
	if sight < DefaultMinSight {
		sight = DefaultMinSight
	}
	m.mu.Lock()
	m.Sight = sight
	grid := m.grid
	m.mu.Unlock()
	if grid != nil {
		grid.SetSight(sight)
	}
}

// ApplyMapInfo aplica los atributos oficiales de MapInfo.shn (Sight, InSide, MapInfo) al ZoneMap.
func (m *ZoneMap) ApplyMapInfo(info *MapInfoEntry) {
	if m == nil || info == nil {
		return
	}
	m.mu.Lock()
	m.MapInfo = info
	m.IsInside = info.InSide != 0
	m.mu.Unlock()
	m.SetSight(int(info.Sight))
}

// SetCollisionData configura la geometría binaria (.shbd) y puertas (.sbi) para validación de movimiento.
// Paridad Zone.exe MapBlockInformation::mbi_Load @ 0x0049E775: mbi_mapxsize = (mbi_blockxsize * 625) / 100 = WidthTiles * 50 / 8.
func (m *ZoneMap) SetCollisionData(mbi *blockinfo.MapBlockInformation, doors *blockinfo.MapDoorArray) {
	var shab *blockinfo.ArenaAttribute
	if mbi != nil {
		shab = mbi.AttackBlock
	}
	m.SetGeometryData(mbi, shab, doors, nil)
}

// SetGeometryData configura la geometría completa del mapa (.shbd MoveBlock, .shab AttackBlock, .sbi Doors, .aid Areas).
func (m *ZoneMap) SetGeometryData(mbi *blockinfo.MapBlockInformation, shab *blockinfo.ArenaAttribute, doors *blockinfo.MapDoorArray, aid *blockinfo.AreaInfoData) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.blockInfo = mbi
	if shab == nil && mbi != nil {
		shab = mbi.AttackBlock
	}
	m.shab = shab
	m.doors = doors
	if aid != nil {
		m.aid = aid
	}
	if mbi != nil && mbi.WidthTiles > 0 && mbi.HeightTiles > 0 {
		m.Width = int(mbi.WidthTiles * 50 / 8)
		m.Height = int(mbi.HeightTiles * 50 / 8)
	}
}

// IsWorldAttackBlocked evalúa la línea de visión de ataque (LoS) con paridad exacta Zone.exe mbi_IsAttackBlock (0x0049DF00):
// 1. Si el mapa posee .shab (solo 8 mapas oficiales), traza Bresenham sobre .shab; si NO posee .shab, NO consulta .shbd.
// 2. Consulta siempre la capa AttackBlock de puertas .sbi cerradas (DA_CLOSE).
func (m *ZoneMap) IsWorldAttackBlocked(wx0, wy0, wx1, wy1 float64) bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	shab := m.shab
	if shab == nil && m.blockInfo != nil {
		shab = m.blockInfo.AttackBlock
	}
	doors := m.doors
	m.mu.RUnlock()

	if shab != nil && shab.IsWorldAttackBlocked(wx0, wy0, wx1, wy1) {
		return true
	}
	if doors != nil {
		tx0, ty0 := blockinfo.WorldToTile(wx0, wy0)
		tx1, ty1 := blockinfo.WorldToTile(wx1, wy1)
		if doors.IsDoorAttackPathBlocked(tx0, ty0, tx1, ty1) {
			return true
		}
	}
	return false
}

// IsWorldMoveBlocked evalúa si una coordenada de mundo está bloqueada por .shbd o por una puerta .sbi cerrada.
func (m *ZoneMap) IsWorldMoveBlocked(wx, wy float64) bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	mbi := m.blockInfo
	doors := m.doors
	m.mu.RUnlock()
	if mbi != nil && mbi.IsWorldMoveBlocked(wx, wy) {
		return true
	}
	if doors != nil {
		tx, ty := blockinfo.WorldToTile(wx, wy)
		if doors.IsDoorMoveBlocked(tx, ty) {
			return true
		}
	}
	return false
}

// BuildDoor construye una entidad ShineDoor (Zone.exe so_door_Build @ 0x0043F7B0), actualiza .sbi
// y transmite PROTO_NC_BRIEFINFO_BUILDDOOR_CMD (0x1C0F, 48B) a todo el mapa.
func (m *ZoneMap) BuildDoor(mobID uint16, x, y int32, dir int16, blockIndex string, scale uint16, initialState DoorAction) *ZoneDoorBrief {
	if m == nil {
		return nil
	}
	if scale == 0 {
		scale = 1000
	}
	m.mu.Lock()
	handle := m.nextObjID
	m.nextObjID++
	door := &ZoneDoorBrief{
		Handle:     handle,
		MobID:      mobID,
		X:          x,
		Y:          y,
		Direct:     dir,
		DoorState:  byte(initialState),
		BlockIndex: blockIndex,
		Scale:      scale,
	}
	if m.doorsByHandle == nil {
		m.doorsByHandle = make(map[uint16]*ZoneDoorBrief)
	}
	if m.doorsByBlock == nil {
		m.doorsByBlock = make(map[string]*ZoneDoorBrief)
	}
	m.doorsByHandle[handle] = door
	if blk := strings.ToLower(strings.TrimSpace(blockIndex)); blk != "" {
		m.doorsByBlock[blk] = door
	}
	doors := m.doors
	m.mu.Unlock()

	if doors != nil && blockIndex != "" {
		_ = doors.DoorAction(blockIndex, int(initialState))
	}

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BUILDDOOR_CMD)
	door.WriteBuildDoor(pw)
	m.Broadcast(pw, 0)
	return door
}

// SetDoorAction aplica DA_CLOSE(0), DA_OPEN(1) o DA_BREAK(2) sobre una puerta ShineDoor (so_door_DoorAction @ 0x00550770),
// actualiza .sbi (MoveBlock + AttackBlock) y difunde PROTO_NC_SCENARIO_DOORSTATE_CMD (0x6C09, 3B) a todo el mapa.
func (m *ZoneMap) SetDoorAction(handle uint16, blockIndex string, action DoorAction) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	var door *ZoneDoorBrief
	if handle != 0 && m.doorsByHandle != nil {
		door = m.doorsByHandle[handle]
	}
	if door == nil && blockIndex != "" && m.doorsByBlock != nil {
		door = m.doorsByBlock[strings.ToLower(strings.TrimSpace(blockIndex))]
	}
	if door != nil {
		door.DoorState = byte(action)
		if blockIndex == "" {
			blockIndex = door.BlockIndex
		}
		if handle == 0 {
			handle = door.Handle
		}
	}
	doors := m.doors
	m.mu.Unlock()

	sbiOK := false
	if doors != nil && blockIndex != "" {
		sbiOK = doors.DoorAction(blockIndex, int(action))
	}

	if handle != 0 {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_DOORSTATE_CMD)
		pw.WriteUint16(handle)
		pw.WriteByte(byte(action))
		m.Broadcast(pw, 0)
	}

	return door != nil || sbiOK
}

// SendDoors envía todas las puertas ShineDoor activas al jugador entrante usando PROTO_NC_BRIEFINFO_DOOR_CMD (0x1C10, 1B + N*48B).
func (m *ZoneMap) SendDoors(p *ZonePlayer) {
	if m == nil || p == nil || p.Client == nil {
		return
	}
	m.mu.RLock()
	if len(m.doorsByHandle) == 0 {
		m.mu.RUnlock()
		return
	}
	list := make([]*ZoneDoorBrief, 0, len(m.doorsByHandle))
	for _, d := range m.doorsByHandle {
		if d != nil {
			list = append(list, d)
		}
	}
	m.mu.RUnlock()

	for i := 0; i < len(list); i += BriefInfoMaxBatch {
		end := i + BriefInfoMaxBatch
		if end > len(list) {
			end = len(list)
		}
		chunk := list[i:end]
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_DOOR_CMD)
		pw.WriteByte(byte(len(chunk)))
		for _, d := range chunk {
			d.WriteBuildDoor(pw)
		}
		_ = p.Client.SendPacket(pw)
	}
}

// GetDoor recupera una entidad ShineDoor activa por su handle.
func (m *ZoneMap) GetDoor(handle uint16) *ZoneDoorBrief {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.doorsByHandle[handle]
}

// SpawnGuildTournamentDoors construye las 6 puertas oficiales (DoorA0..B2) declaradas en GuildTournament.json.
func (m *ZoneMap) SpawnGuildTournamentDoors() int {
	if m == nil || m.dataStore == nil || m.dataStore.FieldStore == nil {
		return 0
	}
	gt, ok := m.dataStore.FieldStore.GetGuildTournament(m.EffectiveBaseMapID())
	if !ok || gt == nil {
		return 0
	}
	count := 0
	spawnList := func(doors []field.TournamentDoor) {
		for _, td := range doors {
			if strings.TrimSpace(td.Block) == "" {
				continue
			}
			m.BuildDoor(0, int32(td.X), int32(td.Y), int16(td.Dir), td.Block, 1000, DA_CLOSE)
			count++
		}
	}
	spawnList(gt.DoorsA)
	spawnList(gt.DoorsB)
	return count
}

func (m *ZoneMap) getAID() *blockinfo.AreaInfoData {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	aid := m.aid
	ds := m.dataStore
	m.mu.RUnlock()
	if aid != nil {
		return aid
	}
	if ds != nil && ds.BlockInfo != nil {
		base := m.EffectiveBaseMapID()
		if ds.MapInfoCatalog != nil {
			if folder := ds.MapInfoCatalog.ResolveFolderName(base); folder != "" {
				if found := ds.BlockInfo.GetAID(folder); found != nil {
					return found
				}
			}
		}
		return ds.BlockInfo.GetAID(base)
	}
	return nil
}

// EvaluatePlayerAreas implementa FieldMap::fm_AreaEntry (0x00427E80) y fm_AreaLeave (0x00509950)
// evaluando en servidor las regiones .aid para la posición actual del jugador y disparando los hooks Lua.
func (m *ZoneMap) EvaluatePlayerAreas(p *ZonePlayer) {
	if m == nil || p == nil || p.Char == nil {
		return
	}
	aid := m.getAID()
	if aid == nil {
		return
	}
	nowList := aid.AreasAt(float64(p.Char.XPos), float64(p.Char.YPos))
	nowSet := make(map[string]struct{}, len(nowList))
	for _, name := range nowList {
		nowSet[name] = struct{}{}
	}
	if p.ActiveAreas == nil {
		p.ActiveAreas = make(map[string]struct{}, len(nowSet))
	}

	var entered, left []string
	for name := range nowSet {
		if _, wasIn := p.ActiveAreas[name]; !wasIn {
			entered = append(entered, name)
		}
	}
	for name := range p.ActiveAreas {
		if _, stillIn := nowSet[name]; !stillIn {
			left = append(left, name)
		}
	}
	p.ActiveAreas = nowSet

	for _, name := range left {
		m.NotifyAreaLeave(name, p)
	}
	for _, name := range entered {
		m.NotifyAreaEntry(name, p)
	}
}

// ClearPlayerAreas dispara AreaLeave para todas las áreas .aid activas cuando el jugador sale del mapa.
func (m *ZoneMap) ClearPlayerAreas(p *ZonePlayer) {
	if m == nil || p == nil || len(p.ActiveAreas) == 0 {
		return
	}
	prev := make([]string, 0, len(p.ActiveAreas))
	for name := range p.ActiveAreas {
		prev = append(prev, name)
	}
	p.ActiveAreas = nil
	for _, name := range prev {
		m.NotifyAreaLeave(name, p)
	}
}

// NotifyAreaEntry despacha el evento AreaEntry de FieldMap::fm_AreaEntry (0x00427E80) al script Lua y hooks del mapa.
func (m *ZoneMap) NotifyAreaEntry(areaName string, p *ZonePlayer) {
	if m == nil || p == nil || areaName == "" {
		return
	}
	m.mu.RLock()
	cb := m.onAreaTransition
	m.mu.RUnlock()
	if cb != nil {
		cb(areaName, p, true)
	}
	m.dispatchLuaAreaEvent("AreaEntry", areaName, p.MapObjectID)
}

// NotifyAreaLeave despacha el evento AreaLeave de FieldMap::fm_AreaLeave (0x00509950) al script Lua y hooks del mapa.
func (m *ZoneMap) NotifyAreaLeave(areaName string, p *ZonePlayer) {
	if m == nil || p == nil || areaName == "" {
		return
	}
	m.mu.RLock()
	cb := m.onAreaTransition
	m.mu.RUnlock()
	if cb != nil {
		cb(areaName, p, false)
	}
	m.dispatchLuaAreaEvent("AreaLeave", areaName, p.MapObjectID)
}

// GameLoop retorna el bucle de simulación del mapa.
func (m *ZoneMap) GameLoop() *MapGameLoop {
	return m.gameLoop
}

// Close finaliza el bucle de juego y libera recursos del mapa.
func (m *ZoneMap) Close() {
	if m.gameLoop != nil {
		m.gameLoop.Stop()
	}
	m.mu.Lock()
	if m.luaEngine != nil {
		m.luaEngine.Close()
		m.luaEngine = nil
	}
	m.mu.Unlock()
}

// MapManager manages active ZoneMap instances dynamically mapped from data/World/Map definitions.
type MapManager struct {
	mu             sync.RWMutex
	fieldStore     *field.Store
	npcStore       *npc.Store
	blockStore     *blockinfo.Store
	dataStore      *DataStore
	handler        *Handler
	ClusterManager *ClusterManager
	mobMap         map[string]uint16 // InxName -> MobID
	maps           map[string]*ZoneMap
	zoneFilter     int // -1 carga todos los mapas; >=0 filtra mapas pertenecientes a Zone0X
}

// NewMapManager initializes a new dynamic MapManager.
func NewMapManager(fieldStore *field.Store) *MapManager {
	return &MapManager{
		fieldStore:     fieldStore,
		ClusterManager: NewClusterManager(),
		mobMap:         make(map[string]uint16),
		maps:           make(map[string]*ZoneMap),
		zoneFilter:     -1,
	}
}

// RemoveMap detiene y elimina un ZoneMap efímero de mm.maps evitando fugas de RAM (mc_DeleteInstanceDungeon).
func (mm *MapManager) RemoveMap(mapID string) bool {
	if mm == nil {
		return false
	}
	key := strings.ToLower(strings.TrimSpace(mapID))
	mm.mu.Lock()
	zMap, ok := mm.maps[key]
	if ok {
		delete(mm.maps, key)
	}
	mm.mu.Unlock()
	if ok && zMap != nil {
		zMap.Close()
		return true
	}
	return false
}

// SetZoneFilter asigna el número de nodo Zone00..Zone04 (-1 = todos los mapas en modo single-node).
func (mm *MapManager) SetZoneFilter(zoneFilter int) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	mm.zoneFilter = zoneFilter
}

// ZoneFilter devuelve el filtro de nodo Zone activo (-1 en modo single-node).
func (mm *MapManager) ZoneFilter() int {
	mm.mu.RLock()
	defer mm.mu.RUnlock()
	return mm.zoneFilter
}

// OwnsMap indica si mapID pertenece a este proceso Zone según FieldList.Fiesta y InstanceDungeon.ZoneNumber.
func (mm *MapManager) OwnsMap(mapID string) bool {
	mm.mu.RLock()
	zf := mm.zoneFilter
	fs := mm.fieldStore
	mm.mu.RUnlock()
	if zf < 0 || fs == nil {
		return true
	}
	norm := strings.TrimSpace(mapID)
	if norm == "" {
		return false
	}
	if primary, ok := fs.GetField(norm); ok && primary != nil {
		fiestaNode := primary.Fiesta
		if fiestaNode == 99 {
			fiestaNode = 0
		}
		if fiestaNode == zf {
			return true
		}
		return false
	}
	for _, d := range fs.GetDungeonsByZone(zf) {
		if strings.EqualFold(d.MapID, norm) {
			return true
		}
	}
	return false
}

// PreloadZoneMaps pre-inicializa en RAM los mapas asignados al filtro de nodo activo.
func (mm *MapManager) PreloadZoneMaps() int {
	mm.mu.RLock()
	fs := mm.fieldStore
	zf := mm.zoneFilter
	mm.mu.RUnlock()
	if fs == nil {
		return 0
	}
	seen := make(map[string]struct{})
	loaded := 0
	for _, f := range fs.GetAllFields() {
		fiestaNode := f.Fiesta
		if fiestaNode == 99 {
			fiestaNode = 0
		}
		if zf >= 0 && fiestaNode != zf {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(f.MapID))
		if k == "" {
			continue
		}
		if _, exists := seen[k]; exists {
			continue
		}
		seen[k] = struct{}{}
		mm.GetOrCreateMap(f.MapID)
		loaded++
	}
	if zf >= 0 {
		for _, d := range fs.GetDungeonsByZone(zf) {
			k := strings.ToLower(strings.TrimSpace(d.MapID))
			if k == "" {
				continue
			}
			if _, exists := seen[k]; exists {
				continue
			}
			seen[k] = struct{}{}
			mm.GetOrCreateMap(d.MapID)
			loaded++
		}
	}
	return loaded
}

// GetAllMaps retorna un snapshot de todos los mapas activos administrados por este MapManager.
func (mm *MapManager) GetAllMaps() []*ZoneMap {
	mm.mu.RLock()
	defer mm.mu.RUnlock()
	res := make([]*ZoneMap, 0, len(mm.maps))
	for _, m := range mm.maps {
		if m != nil {
			res = append(res, m)
		}
	}
	return res
}

// StopAll detiene todos los MapGameLoop activos y libera los mapas administrados.
func (mm *MapManager) StopAll() {
	mm.mu.Lock()
	maps := make([]*ZoneMap, 0, len(mm.maps))
	for _, m := range mm.maps {
		if m != nil {
			maps = append(maps, m)
		}
	}
	mm.maps = make(map[string]*ZoneMap)
	mm.mu.Unlock()

	for _, m := range maps {
		if gl := m.GameLoop(); gl != nil {
			gl.Stop()
		}
	}
}

// resolveBlockKeyLocked resuelve el nombre de carpeta BlockInfo desde MapInfoCatalog.MapFolderName
// (paridad Zone.exe fm_Init @ 0x00464D50 -> mbib_Load @ 0x0049E940), con fallback a baseMapID.
func (mm *MapManager) resolveBlockKeyLocked(baseMapID string) string {
	if mm.dataStore != nil && mm.dataStore.MapInfoCatalog != nil {
		if folder := mm.dataStore.MapInfoCatalog.ResolveFolderName(baseMapID); folder != "" {
			return folder
		}
	}
	return baseMapID
}

// applyMapInfoLocked aplica la entrada de MapInfo.shn correspondiente al BaseMapID del ZoneMap.
func (mm *MapManager) applyMapInfoLocked(zMap *ZoneMap) {
	if zMap == nil || mm.dataStore == nil || mm.dataStore.MapInfoCatalog == nil {
		return
	}
	if info, ok := mm.dataStore.MapInfoCatalog.GetByName(zMap.EffectiveBaseMapID()); ok {
		zMap.ApplyMapInfo(info)
	}
}

// loadGeometryLocked carga .shbd, .shab, .sbi y .aid vía MapFolderName (con fallback a baseMapID).
func (mm *MapManager) loadGeometryLocked(zMap *ZoneMap) {
	if zMap == nil || mm.blockStore == nil {
		return
	}
	baseID := zMap.EffectiveBaseMapID()
	blockKey := mm.resolveBlockKeyLocked(baseID)
	mbi := mm.blockStore.GetSHBD(blockKey)
	if mbi == nil {
		mbi = mm.blockStore.GetSHBD(baseID)
	}
	shab := mm.blockStore.GetSHAB(blockKey)
	if shab == nil {
		shab = mm.blockStore.GetSHAB(baseID)
	}
	doors := mm.blockStore.NewInstanceDoors(blockKey)
	if doors == nil {
		doors = mm.blockStore.NewInstanceDoors(baseID)
	}
	aid := mm.blockStore.GetAID(blockKey)
	if aid == nil {
		aid = mm.blockStore.GetAID(baseID)
	}
	zMap.SetGeometryData(mbi, shab, doors, aid)
}

// SetBlockStore configura el repositorio de colisiones .shbd, .shab, .sbi y .aid.
func (mm *MapManager) SetBlockStore(blockStore *blockinfo.Store) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	mm.blockStore = blockStore

	for _, zMap := range mm.maps {
		mm.loadGeometryLocked(zMap)
	}
}

// SetNPCStore configures the NPC store and builds the MobID mapping from MobInfo.shn.
func (mm *MapManager) SetNPCStore(npcStore *npc.Store, mobInfoSHN *shn.File) {
	mm.mu.Lock()
	defer mm.mu.Unlock()

	mm.npcStore = npcStore
	if mobInfoSHN != nil {
		for _, row := range mobInfoSHN.Rows {
			name := strings.TrimSpace(row.GetString("InxName"))
			id := row.GetUint16("ID")
			if name != "" && id > 0 {
				mm.mobMap[strings.ToLower(name)] = id
			}
		}
		log.Printf("[Zone] Indexed %d monsters/NPCs from MobInfo.shn.", len(mm.mobMap))
	}

	for _, zMap := range mm.maps {
		mm.loadMapNPCs(zMap)
	}
}

func (mm *MapManager) resolveMobID(mobName string) uint16 {
	k := strings.ToLower(strings.TrimSpace(mobName))
	if id, ok := mm.mobMap[k]; ok {
		return id
	}
	return 1
}

func (mm *MapManager) loadMapNPCs(zMap *ZoneMap) {
	if mm.npcStore == nil {
		return
	}
	zMap.mu.Lock()
	defer zMap.mu.Unlock()

	npcs := mm.npcStore.GetNPCs(zMap.EffectiveBaseMapID(), true)
	if len(npcs) == 0 {
		return
	}

	zMap.npcs = make(map[uint16]*ZoneNPC)
	zMap.gates = nil

	nowSchedule := time.Now()
	for _, n := range npcs {
		if mm.dataStore != nil && mm.dataStore.NpcSchedule != nil && !mm.dataStore.NpcSchedule.ShouldSpawnNPC(n.MobName, nowSchedule) {
			continue
		}
		mobID := mm.resolveMobID(n.MobName)
		handle := zMap.nextObjID
		zMap.nextObjID++

		isGate := n.Role == "Gate" || n.Role == "IDGate" || n.Role == "ModeIDGate" || n.Role == "RandomGate"
		gateToWhere := ""
		if isGate {
			if link, ok := mm.npcStore.GetLinkByArg(n.RoleArg); ok {
				if mc := strings.TrimSpace(link.MapClient); mc != "" {
					gateToWhere = mc
				} else if ms := strings.TrimSpace(link.MapServer); ms != "" {
					gateToWhere = ms
				}
			}
			if gateToWhere == "" {
				gateToWhere = n.RoleArg
			}
		}

		zNPC := &ZoneNPC{
			Handle:      handle,
			MobID:       mobID,
			Name:        n.MobName,
			Map:         zMap.MapID,
			X:           n.X,
			Y:           n.Y,
			Direct:      n.Direct,
			Menu:        n.Menu,
			Role:        n.Role,
			RoleArg:     n.RoleArg,
			IsGate:      isGate,
			GateToWhere: gateToWhere,
		}
		zMap.npcs[handle] = zNPC
		if isGate {
			zMap.gates = append(zMap.gates, zNPC)
		}
		zMap.grid.AddEntity(zNPC)
	}
	log.Printf("[Zone][Map %s] Loaded %d NPCs (%d gates) into world and AOI.", zMap.MapID, len(zMap.npcs), len(zMap.gates))
}

// GetOrCreateMap retrieves an existing active map or instantiates one from field definitions.
func (mm *MapManager) GetOrCreateMap(mapID string) *ZoneMap {
	mm.mu.Lock()
	defer mm.mu.Unlock()

	normID := strings.TrimSpace(mapID)
	if normID == "" && mm.fieldStore != nil {
		if entry, ok := mm.fieldStore.GetFieldBySerial(0); ok && entry != nil {
			normID = entry.MapID
		}
	}
	key := strings.ToLower(normID)

	if existing, ok := mm.maps[key]; ok {
		return existing
	}

	var (
		serial uint16 = 0
		name   string = normID
		width  int    = 20000
		height int    = 20000
	)

	if mm.fieldStore != nil {
		if entry, ok := mm.fieldStore.GetField(normID); ok && entry != nil {
			serial = uint16(entry.Serial)
			name = entry.Name
			normID = entry.MapID
		}
	}

	zMap := NewZoneMap(serial, normID, name)
	zMap.BaseMapID = normID
	zMap.Width = width
	zMap.Height = height
	if mm.fieldStore != nil {
		if entry, ok := mm.fieldStore.GetField(normID); ok {
			zMap.FieldEntry = entry
			zMap.FreePKActive = entry.Combat.IsFreePk
		}
	}
	mm.applyMapInfoLocked(zMap)
	mm.loadGeometryLocked(zMap)

	mm.maps[key] = zMap
	ds := mm.dataStore
	handler := mm.handler
	log.Printf("[Zone] Initialized dynamic map '%s' (Serial: %d, Name: '%s', Size: %dx%d)",
		normID, serial, name, zMap.Width, zMap.Height)

	mm.loadMapNPCs(zMap)
	if handler != nil {
		zMap.SetHandler(handler)
	}
	if ds != nil {
		zMap.SetDataStore(ds)
	}
	if zMap.FieldEntry != nil && zMap.FieldEntry.ScriptName != "" && zMap.FieldEntry.ScriptName != "-" {
		zMap.LoadFieldScript(zMap.FieldEntry.ScriptName)
	}
	return zMap
}

// AssignObjectID assigns a unique MapObjectID to a player before in-game chunk transmission.
var (
	playerObjIDMu   sync.Mutex
	nextPlayerObjID uint16 = 10000
)

func allocPlayerObjectID() uint16 {
	playerObjIDMu.Lock()
	defer playerObjIDMu.Unlock()
	if nextPlayerObjID >= MagicFieldHandleMin && nextPlayerObjID <= MagicFieldHandleMax {
		nextPlayerObjID = MagicFieldHandleMax + 1
	}
	id := nextPlayerObjID
	nextPlayerObjID++
	if nextPlayerObjID >= MagicFieldHandleMin && nextPlayerObjID <= MagicFieldHandleMax {
		nextPlayerObjID = MagicFieldHandleMax + 1
	}
	if nextPlayerObjID >= 30000 {
		nextPlayerObjID = 10000
	}
	return id
}

// AssignObjectID asegura que el jugador tenga un MapObjectID único a nivel de Zona (10000..29999),
// disjunto del rango local de NPCs/mobs/drops (1..9999) para evitar colisiones de handle al cambiar de mapa con LINKSAME.
func (m *ZoneMap) AssignObjectID(p *ZonePlayer) {
	if p.MapObjectID == 0 {
		p.MapObjectID = allocPlayerObjectID()
	}
}

// AddPlayer registers a player into the map and handles mutual visibility via AOI.
func (m *ZoneMap) AddPlayer(p *ZonePlayer) {
	m.mu.Lock()
	if p.MapObjectID == 0 {
		p.MapObjectID = allocPlayerObjectID()
	}
	m.players[p.MapObjectID] = p
	m.mu.Unlock()

	p.CurrentMap = m
	m.grid.AddEntity(p)

	log.Printf("[Zone][Map %d] Added '%s' (MapObjectID: %d, Pos: %d,%d).",
		m.ID, p.Char.Name, p.MapObjectID, p.Char.XPos, p.Char.YPos)

	// Obtener entidades dentro del radio AOI (vecindad 3x3)
	surrounding := m.grid.GetSurroundingEntities(p.Char.XPos, p.Char.YPos)
	var otherPlayers []*ZonePlayer
	var mobsInAOI []*ZoneMonster
	var itemsInAOI []*ZoneDroppedItem

	for _, ent := range surrounding {
		if ent.GetHandle() == p.MapObjectID {
			continue
		}
		switch ent.GetEntityType() {
		case GridEntityPlayer:
			if zp, ok := ent.(*ZonePlayer); ok {
				otherPlayers = append(otherPlayers, zp)
			}
		case GridEntityMob:
			if zm, ok := ent.(*ZoneMonster); ok && !zm.IsDead {
				mobsInAOI = append(mobsInAOI, zm)
			}
		case GridEntityItem:
			if zi, ok := ent.(*ZoneDroppedItem); ok {
				itemsInAOI = append(itemsInAOI, zi)
			}
		}
	}

	// 1. Enviar jugadores en AOI visibles al jugador entrante (SubLayer + StealthMatrix + Hide)
	if p.Client != nil {
		visibleOthers := make([]*ZonePlayer, 0, len(otherPlayers))
		for _, other := range otherPlayers {
			if SubLayerCanSee(p, other, m) {
				visibleOthers = append(visibleOthers, other)
			}
		}
		for i := 0; i < len(visibleOthers); i += BriefInfoMaxBatch {
			end := i + BriefInfoMaxBatch
			if end > len(visibleOthers) {
				end = len(visibleOthers)
			}
			chunk := visibleOthers[i:end]
			spawnOthers := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_CHARACTER_CMD)
			spawnOthers.WriteByte(byte(len(chunk)))
			for _, other := range chunk {
				other.WriteCharacterDisplay(spawnOthers)
			}
			_ = p.Client.SendPacket(spawnOthers)
		}
	}

	// 2. Enviar jugador entrante a los otros jugadores en AOI (SubLayer + StealthMatrix + Hide)
	spawnSelf := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD)
	p.WriteCharacterDisplay(spawnSelf)
	for _, other := range otherPlayers {
		if other.Client != nil && !other.HideExceptMe && SubLayerCanSee(other, p, m) {
			_ = other.Client.SendPacket(spawnSelf)
		}
	}

	// 3. Enviar NPCs, Gates, Puertas (0x1C10), Monstruos vivos y Mascotas activas del mapa en AOI
	m.SendNPCs(p)
	m.SendDoors(p)
	if len(mobsInAOI) > 0 {
		m.SendMobs(p, mobsInAOI)
	}
	m.SendPets(p)
	m.SendActiveMagicFieldsToPlayer(p)

	// 4. Enviar ítems en AOI al jugador (lotes de máx 28 según bixi_Exchange 0x004401A0)
	for i := 0; i < len(itemsInAOI); i += BriefInfoMaxBatch {
		end := i + BriefInfoMaxBatch
		if end > len(itemsInAOI) {
			end = len(itemsInAOI)
		}
		chunk := itemsInAOI[i:end]
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_ITEMONFIELD_CMD)
		pw.WriteByte(byte(len(chunk)))
		now := time.Now()
		for _, di := range chunk {
			di.WriteDropEntryForViewer(pw, p, now)
		}
		_ = p.Client.SendPacket(pw)
	}

	// 5. Enviar Movers activos en el mapa al jugador entrante (PROTO_NC_BRIEFINFO_MOVER_CMD 0x1C1B)
	if p.Client != nil {
		if movers := m.GetActiveMovers(); len(movers) > 0 {
			for i := 0; i < len(movers); i += BriefInfoMaxBatch {
				end := i + BriefInfoMaxBatch
				if end > len(movers) {
					end = len(movers)
				}
				chunk := movers[i:end]
				mvPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MOVER_CMD)
				mvPkt.WriteByte(byte(len(chunk)))
				for _, mv := range chunk {
					mv.WriteRegenMover(mvPkt)
				}
				_ = p.Client.SendPacket(mvPkt)
			}
		}
	}

	// 5. Enviar sincronización de HP
	if p.Client != nil {
		hpUpdate := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
		hpUpdate.WriteUint32(uint32(p.Char.CurHP))
		hpUpdate.WriteUint16(p.NextHPChangeOrder())
		_ = p.Client.SendPacket(hpUpdate)
	}

	// 6. Hook oficial FieldScript "MapLogin" en instancias Lua (Zone.exe cFieldScriptFunc) + áreas .aid
	if m.IsInstance {
		p.IndunDamageDealt = 0
		p.IndunDamageTaken = 0
		p.IndunHealingDone = 0
	}
	m.NotifyPlayerMapLogin(p)
	m.EvaluatePlayerAreas(p)

	// 7. StateField.shn (StateSet == 1) y MapBuff.shn (mbdb_SetAbstate @ 0x004645C0) usando BaseMapID + ModeIDLv real
	if m.handler != nil {
		baseID := m.EffectiveBaseMapID()
		m.handler.ApplyStateFieldOnMapEnter(p, m, baseID)
		m.handler.ApplyMapBuffsOnMapEnter(p, m, baseID, m.EffectiveModeIDLv())
	}
}

// DropItemHandleMin..DropItemHandleMax define el rango oficial de handles de ítems tirados en el suelo
// verificado en Zone.exe (0x2904 = 10500) y en Fiesta.bin @ 0x0072ADD0 (rango [0x2904, 0x34BC) -> tipo 1 DropItem).
// El cliente solo elimina un drop del DropItemManager (0xA8D0D0) al recibir PROTO_NC_MAP_LOGOUT_CMD (0x1805)
// si el handle cae dentro de este rango.
const (
	DropItemHandleMin uint16 = 0x2904 // 10500
	DropItemHandleMax uint16 = 0x34BC // 13500 (exclusivo: 10500..13499)
)

// allocDropHandleLocked asigna un handle único en [DropItemHandleMin, DropItemHandleMax) manteniendo m.mu bloqueado.
func (m *ZoneMap) allocDropHandleLocked() uint16 {
	if m.nextDropHandle < DropItemHandleMin || m.nextDropHandle >= DropItemHandleMax {
		m.nextDropHandle = DropItemHandleMin
	}
	span := int(DropItemHandleMax - DropItemHandleMin)
	for i := 0; i < span; i++ {
		h := m.nextDropHandle
		m.nextDropHandle++
		if m.nextDropHandle >= DropItemHandleMax {
			m.nextDropHandle = DropItemHandleMin
		}
		if _, exists := m.droppedItems[h]; !exists {
			return h
		}
	}
	// Fallback si los 3000 slots simultáneos estuvieran ocupados
	h := m.nextDropHandle
	m.nextDropHandle++
	if m.nextDropHandle >= DropItemHandleMax {
		m.nextDropHandle = DropItemHandleMin
	}
	return h
}

// SpawnDroppedItem spawns an item on the ground and broadcasts PROTO_NC_BRIEFINFO_DROPEDITEM_CMD (0x1C0A, 15 bytes) to AOI.
func (m *ZoneMap) SpawnDroppedItem(itemID uint16, lot uint32, flags int, x, y int32, dropMobHandle uint16, ownerCharID int) *ZoneDroppedItem {
	m.mu.Lock()
	handle := m.allocDropHandleLocked()
	now := time.Now()
	di := &ZoneDroppedItem{
		Handle:        handle,
		ItemID:        itemID,
		Lot:           lot,
		Flags:         flags,
		X:             x,
		Y:             y,
		DropMobHandle: dropMobHandle,
		Attr:          0x00,
		OwnerCharID:   ownerCharID,
		AllCanLoot:    ownerCharID == 0,
		CreatedAt:     now,
	}
	if m.droppedItems == nil {
		m.droppedItems = make(map[uint16]*ZoneDroppedItem)
	}
	m.droppedItems[handle] = di
	m.mu.Unlock()

	m.grid.AddEntity(di)

	// PROTO_NC_BRIEFINFO_DROPEDITEM_CMD (0x1C0A, 15 bytes) personalizado por jugador en AOI
	m.BroadcastDropToAOI(di, now)

	return di
}

// ConsumeDroppedItem removes a dropped item from the map and broadcasts PROTO_NC_MAP_LOGOUT_CMD (0x1805) to AOI
// (Zone.exe ShineObjectClass::ShineDropItem::so_LogoutPacketBroadcast @ 0x00553B30).
func (m *ZoneMap) ConsumeDroppedItem(handle uint16, excludeHandle uint16) (*ZoneDroppedItem, bool) {
	m.mu.Lock()
	di, ok := m.droppedItems[handle]
	if ok {
		delete(m.droppedItems, handle)
	}
	m.mu.Unlock()

	if !ok || di == nil {
		return nil, false
	}

	m.grid.RemoveEntity(handle)

	delPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGOUT_CMD)
	delPkt.WriteUint16(handle)
	m.grid.BroadcastAOI(delPkt, int(di.X), int(di.Y), excludeHandle)

	return di, true
}

// CleanupExpiredDrops libera la propiedad temporal vencida (re-notificando Attr=0x08 en AOI)
// y elimina ítems del suelo cuya antigüedad supera maxAge (enviando 0x1805 PROTO_NC_MAP_LOGOUT_CMD).
func (m *ZoneMap) CleanupExpiredDrops(maxAge time.Duration) {
	m.mu.Lock()
	var expired []*ZoneDroppedItem
	var unlocked []*ZoneDroppedItem
	now := time.Now()
	for h, di := range m.droppedItems {
		limit := maxAge
		if di.DespawnAfter > 0 && maxAge >= DefaultDropDespawnAge {
			limit = di.DespawnAfter
		}
		if now.Sub(di.CreatedAt) >= limit {
			expired = append(expired, di)
			delete(m.droppedItems, h)
			continue
		}
		if di.OwnerCharID != 0 && !di.OwnerExpiresAt.IsZero() && !now.Before(di.OwnerExpiresAt) {
			di.OwnerCharID = 0
			di.AllCanLoot = true
			unlocked = append(unlocked, di)
		}
	}
	m.mu.Unlock()

	for _, di := range unlocked {
		m.BroadcastDropToAOI(di, now)
	}
	for _, di := range expired {
		m.grid.RemoveEntity(di.Handle)
		delPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGOUT_CMD)
		delPkt.WriteUint16(di.Handle)
		m.grid.BroadcastAOI(delPkt, int(di.X), int(di.Y), 0)
	}
}

// AddMonster registra un monstruo en el mapa y en la grilla espacial AOI.
func (m *ZoneMap) AddMonster(mob *ZoneMonster) {
	if mob == nil {
		return
	}
	m.mu.Lock()
	if mob.Handle == 0 {
		mob.Handle = m.nextObjID
		m.nextObjID++
	}
	m.mobs[mob.Handle] = mob
	m.monstersDirty = true
	m.mu.Unlock()

	if m.grid != nil {
		m.grid.AddEntity(mob)
	}
}

// RemoveMonster remueve un monstruo del mapa y de la grilla AOI.
func (m *ZoneMap) RemoveMonster(handle uint16) {
	m.mu.Lock()
	_, ok := m.mobs[handle]
	if ok {
		delete(m.mobs, handle)
		m.monstersDirty = true
	}
	m.mu.Unlock()

	if ok && m.grid != nil {
		m.grid.RemoveEntity(handle)
	}
}

// GetPlayer recupera un jugador por su MapObjectID.
func (m *ZoneMap) GetPlayer(handle uint16) *ZonePlayer {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.players[handle]
}

// GetMonster recupera un monstruo por su handle de mapa.
func (m *ZoneMap) GetMonster(handle uint16) *ZoneMonster {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.mobs[handle]
}

// GetAllMonsters retorna una instantánea inmutable cacheada de todos los monstruos en el mapa.
// En estado estable (sin spawns/despawns) opera en O(1) con 0 alocaciones por tick.
func (m *ZoneMap) GetAllMonsters() []*ZoneMonster {
	m.mu.RLock()
	if !m.monstersDirty {
		snap := m.monstersSnapshot
		m.mu.RUnlock()
		return snap
	}
	m.mu.RUnlock()

	m.mu.Lock()
	if m.monstersDirty {
		if len(m.mobs) == 0 {
			m.monstersSnapshot = nil
		} else {
			snap := make([]*ZoneMonster, 0, len(m.mobs))
			for _, mob := range m.mobs {
				snap = append(snap, mob)
			}
			m.monstersSnapshot = snap
		}
		m.monstersDirty = false
	}
	snap := m.monstersSnapshot
	m.mu.Unlock()
	return snap
}

// GetEntity recupera cualquier entidad activa (jugador, monstruo, NPC) por su handle.
func (m *ZoneMap) GetEntity(handle uint16) GridEntity {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if p, ok := m.players[handle]; ok {
		return p
	}
	if mob, ok := m.mobs[handle]; ok {
		return mob
	}
	if n, ok := m.npcs[handle]; ok {
		return n
	}
	if di, ok := m.droppedItems[handle]; ok {
		return di
	}
	if pet, ok := m.pets[handle]; ok {
		return pet
	}
	return nil
}

// SendDroppedItems transmits all dropped items on the field to a joining player using PROTO_NC_BRIEFINFO_ITEMONFIELD_CMD (0x1C0B), máx 28 por paquete.
func (m *ZoneMap) SendDroppedItems(p *ZonePlayer) {
	m.mu.RLock()
	items := make([]*ZoneDroppedItem, 0, len(m.droppedItems))
	for _, di := range m.droppedItems {
		items = append(items, di)
	}
	m.mu.RUnlock()

	if len(items) == 0 || p == nil || p.Client == nil {
		return
	}

	for i := 0; i < len(items); i += BriefInfoMaxBatch {
		end := i + BriefInfoMaxBatch
		if end > len(items) {
			end = len(items)
		}
		chunk := items[i:end]
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_ITEMONFIELD_CMD)
		pw.WriteByte(byte(len(chunk)))
		now := time.Now()
		for _, di := range chunk {
			di.WriteDropEntryForViewer(pw, p, now)
		}
		_ = p.Client.SendPacket(pw)
	}

	// 5. Enviar Movers activos en el mapa al jugador entrante (PROTO_NC_BRIEFINFO_MOVER_CMD 0x1C1B)
	if p.Client != nil {
		if movers := m.GetActiveMovers(); len(movers) > 0 {
			for i := 0; i < len(movers); i += BriefInfoMaxBatch {
				end := i + BriefInfoMaxBatch
				if end > len(movers) {
					end = len(movers)
				}
				chunk := movers[i:end]
				mvPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MOVER_CMD)
				mvPkt.WriteByte(byte(len(chunk)))
				for _, mv := range chunk {
					mv.WriteRegenMover(mvPkt)
				}
				_ = p.Client.SendPacket(mvPkt)
			}
		}
	}
}

// SendNPCs transmits all map NPCs and Gates to a player using official PROTO_NC_BRIEFINFO_MOB_CMD (0x1C09),
// ordenado de forma determinista por Handle y en lotes <= 20 entradas (<= 2983B, siempre por debajo de 4096B).
func (m *ZoneMap) SendNPCs(p *ZonePlayer) {
	m.mu.RLock()
	npcList := make([]*ZoneNPC, 0, len(m.npcs))
	for _, npc := range m.npcs {
		npcList = append(npcList, npc)
	}
	m.mu.RUnlock()
	sort.Slice(npcList, func(i, j int) bool {
		return npcList[i].Handle < npcList[j].Handle
	})
	m.SendNPCList(p, npcList)
}

// SendNPCList transmite una lista específica de NPCs/Gates usando PROTO_NC_BRIEFINFO_MOB_CMD (0x1C09),
// en lotes de máx 20 entradas (20 * 149 + 3 = 2983B < 4096B) para evitar truncamiento en el buffer del cliente.
func (m *ZoneMap) SendNPCList(p *ZonePlayer, npcList []*ZoneNPC) {
	if len(npcList) == 0 || p == nil || p.Client == nil {
		return
	}

	const maxNPCBatch = 20
	for i := 0; i < len(npcList); i += maxNPCBatch {
		end := i + maxNPCBatch
		if end > len(npcList) {
			end = len(npcList)
		}
		chunk := npcList[i:end]

		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MOB_CMD)
		pw.WriteByte(byte(len(chunk))) // mobnum (1 byte)
		for _, npc := range chunk {
			npc.WriteRegenMob(pw)
		}
		_ = p.Client.SendPacket(pw)
	}

	// 5. Enviar Movers activos en el mapa al jugador entrante (PROTO_NC_BRIEFINFO_MOVER_CMD 0x1C1B)
	if p.Client != nil {
		if movers := m.GetActiveMovers(); len(movers) > 0 {
			for i := 0; i < len(movers); i += BriefInfoMaxBatch {
				end := i + BriefInfoMaxBatch
				if end > len(movers) {
					end = len(movers)
				}
				chunk := movers[i:end]
				mvPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MOVER_CMD)
				mvPkt.WriteByte(byte(len(chunk)))
				for _, mv := range chunk {
					mv.WriteRegenMover(mvPkt)
				}
				_ = p.Client.SendPacket(mvPkt)
			}
		}
	}
}

// GetNPC retrieves an active NPC on this map by its handle.
func (m *ZoneMap) GetNPC(handle uint16) (*ZoneNPC, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	npc, ok := m.npcs[handle]
	return npc, ok
}

// GetAllNPCs returns a snapshot of all active NPCs on this map.
func (m *ZoneMap) GetAllNPCs() []*ZoneNPC {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := make([]*ZoneNPC, 0, len(m.npcs))
	for _, n := range m.npcs {
		list = append(list, n)
	}
	return list
}

// GetGates returns all gate NPCs configured on this map.
func (m *ZoneMap) GetGates() []*ZoneNPC {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := make([]*ZoneNPC, len(m.gates))
	copy(list, m.gates)
	return list
}

// FindGateNear searches for a gate within maxDist of the specified coordinates.
func (m *ZoneMap) FindGateNear(x, y int, maxDist float64) (*ZoneNPC, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, g := range m.gates {
		dx := float64(int(g.X) - x)
		dy := float64(int(g.Y) - y)
		dist := math.Sqrt(dx*dx + dy*dy)
		if dist <= maxDist {
			return g, true
		}
	}
	return nil, false
}

// RemovePlayer removes a player from the map and informs surrounding AOI.
func (m *ZoneMap) RemovePlayer(p *ZonePlayer) {
	// Limpiar mascota activa del jugador antes de abandonar el mapa (preservar DuringPetSummon si es LINK_RESUMMON).
	m.CleanupPlayerPetOnLeave(p, p != nil && p.PetLinkTransfer)

	// Hook oficial FieldScript "MapLogout" (FieldMap::LuaField+0x58 PlyMapLogout) y áreas .aid
	m.NotifyPlayerMapLogout(p)
	m.ClearPlayerAreas(p)

	// Limpiar AbStates exclusivos de mapa (StateField.shn / MapBuff.shn)
	if m.handler != nil && p != nil {
		m.handler.ClearStateFieldOnMapLeave(p, m)
		m.handler.ClearMapBuffsOnMapLeave(p, m)
	}

	m.mu.Lock()
	delete(m.players, p.MapObjectID)
	delete(m.tents, p.MapObjectID)
	objID := p.MapObjectID
	posX := p.Char.XPos
	posY := p.Char.YPos
	m.mu.Unlock()

	m.grid.RemoveEntity(objID)

	log.Printf("[Zone][Map %d] Player '%s' (MapObjectID: %d) left the map.", m.ID, p.Char.Name, objID)

	removePkt := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
	removePkt.WriteUint16(objID)
	m.grid.BroadcastAOI(removePkt, posX, posY, objID)
}

// Broadcast sends a packet to all players on the map, optionally skipping excludeID.
func (m *ZoneMap) Broadcast(pw *protocol.PacketWriter, excludeID uint16) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for id, player := range m.players {
		if id == excludeID || player.Client == nil || player.HideExceptMe {
			continue
		}
		_ = player.Client.SendPacket(pw)
	}
}

func (m *ZoneMap) sendMoveFail(p *ZonePlayer) {
	if p == nil || p.Client == nil || p.Char == nil {
		return
	}
	failPkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_MOVEFAIL_CMD)
	failPkt.WriteInt32(int32(p.Char.XPos))
	failPkt.WriteInt32(int32(p.Char.YPos))
	_ = p.Client.SendPacket(failPkt)
}

func (m *ZoneMap) validatePlayerMove(p *ZonePlayer, fromX, fromY, toX, toY int) bool {
	if p == nil || p.Char == nil {
		return false
	}
	// Paridad Zone.exe: rechazar movimiento si está muerto (State==3), en tienda (State==4) o bajo Stun/Root (CanMove).
	if p.State == 3 || p.State == 4 || !p.CanMove() {
		return false
	}
	dx := p.Char.XPos - fromX
	dy := p.Char.YPos - fromY
	if dx*dx+dy*dy > 0x9c40 {
		return false
	}
	if m.blockInfo != nil {
		if !m.blockInfo.OccupCellCheck(float64(toX), float64(toY), 1) {
			return false
		}
		if !m.blockInfo.OccupCellCheck(float64(fromX), float64(fromY), 1) {
			return false
		}
		if m.blockInfo.IsMovePathBlocked(fromX, fromY, toX, toY, 2) {
			return false
		}
	}
	if m.doors != nil {
		tx0, ty0 := blockinfo.WorldToTile(float64(fromX), float64(fromY))
		tx1, ty1 := blockinfo.WorldToTile(float64(toX), float64(toY))
		if m.doors.IsDoorMoveBlocked(tx1, ty1) || m.doors.IsDoorMovePathBlocked(tx0, ty0, tx1, ty1) {
			return false
		}
	}
	return true
}

func (m *ZoneMap) syncMoveAOI(p *ZonePlayer, toX, toY int, movePw *protocol.PacketWriter) {
	crossCell, entered, left := m.grid.UpdateEntityPosition(p, toX, toY)

	if crossCell {
		// A. Nuevas entidades que entraron al rango de visión
		// Nota: *ZoneNPC se envía con visibilidad de mapa completo en SendNPCs() al entrar al mapa
		// y no se borra por movimiento AOI (evitando que desaparezcan íconos del minimapa).
		enteredEnts := m.grid.GetEntitiesInCells(entered)
		var enteredMobs []*ZoneMonster
		var enteredPets []*ZonePet
		for _, e := range enteredEnts {
			if e.GetHandle() == p.MapObjectID {
				continue
			}
			if _, isNPC := e.(*ZoneNPC); isNPC {
				continue
			}
			if other, ok := e.(*ZonePlayer); ok && p.Client != nil {
				if SubLayerCanSee(p, other, m) {
					spawnOther := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD)
					other.WriteCharacterDisplay(spawnOther)
					_ = p.Client.SendPacket(spawnOther)
				}

				if other.Client != nil && !other.HideExceptMe && SubLayerCanSee(other, p, m) {
					spawnSelf := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD)
					p.WriteCharacterDisplay(spawnSelf)
					_ = other.Client.SendPacket(spawnSelf)
				}
			} else if mob, ok := e.(*ZoneMonster); ok && !mob.IsDead {
				enteredMobs = append(enteredMobs, mob)
			} else if pet, ok := e.(*ZonePet); ok && p.Client != nil {
				enteredPets = append(enteredPets, pet)
			} else if di, ok := e.(*ZoneDroppedItem); ok && p.Client != nil {
				pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_DROPEDITEM_CMD)
				di.WriteDropEntryForViewer(pw, p, time.Now())
				_ = p.Client.SendPacket(pw)
			}
		}
		if len(enteredMobs) > 0 {
			m.SendMobs(p, enteredMobs)
		}
		if len(enteredPets) > 0 {
			m.SendPetList(p, enteredPets)
		}

		// B. Entidades que salieron del rango de visión (excluir *ZoneNPC para mantenerlos en minimapa)
		leftEnts := m.grid.GetEntitiesInCells(left)
		for _, e := range leftEnts {
			if e.GetHandle() == p.MapObjectID {
				continue
			}
			if _, isNPC := e.(*ZoneNPC); isNPC {
				continue
			}
			if other, ok := e.(*ZonePlayer); ok {
				if p.Client != nil {
					delOther := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
					delOther.WriteUint16(other.MapObjectID)
					_ = p.Client.SendPacket(delOther)
				}
				if other.Client != nil {
					delSelf := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
					delSelf.WriteUint16(p.MapObjectID)
					_ = other.Client.SendPacket(delSelf)
				}
			} else if p.Client != nil {
				op := protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD
				if _, isDrop := e.(*ZoneDroppedItem); isDrop {
					op = protocol.PROTO_NC_MAP_LOGOUT_CMD
				}
				delPkt := protocol.NewPacketWriter(op)
				delPkt.WriteUint16(e.GetHandle())
				_ = p.Client.SendPacket(delPkt)
			}
		}

		// C. Jugadores en celdas superpuestas reciben el movimiento (si se especificó paquete)
		if movePw != nil {
			surrounding := m.grid.GetSurroundingPlayers(toX, toY)
			for _, other := range surrounding {
				if other.MapObjectID == p.MapObjectID || other.Client == nil || other.HideExceptMe {
					continue
				}
				_ = other.Client.SendPacket(movePw)
			}
		}
	} else if movePw != nil {
		// Difusión AOI a los jugadores en la vecindad 3x3
		m.grid.BroadcastAOI(movePw, toX, toY, p.MapObjectID)
	}
	m.EvaluatePlayerAreas(p)
}

// SyncPlayerPositionAOI actualiza la celda AOI del jugador durante la interpolación server-side.
func (m *ZoneMap) SyncPlayerPositionAOI(p *ZonePlayer) {
	if m == nil || p == nil || p.Char == nil || m.grid == nil {
		return
	}
	m.syncMoveAOI(p, p.Char.XPos, p.Char.YPos, nil)
}

// MovePlayer actualiza la posición del jugador para sp_NC_ACT_WALK_REQ (0x2003) / sp_NC_ACT_RUN_REQ (0x2005)
// y emite PROTO_NC_ACT_SOMEONEWALK_CMD (0x2004) / PROTO_NC_ACT_SOMEONERUN_CMD (0x2006).
func (m *ZoneMap) MovePlayer(p *ZonePlayer, oldX, oldY, newX, newY int, walk bool) {
	now := time.Now()
	p.AdvanceMovement(now)
	if !m.validatePlayerMove(p, oldX, oldY, newX, newY) {
		p.ClearMovement()
		m.sendMoveFail(p)
		return
	}

	srvFromX, srvFromY := oldX, oldY
	if dx, dy := newX-srvFromX, newY-srvFromY; dx != 0 || dy != 0 {
		// Fiesta.bin (0x006489fe -> MakeZRotation * (0,1,0)) usa (sin(a), cos(a)): 0°=+Y(N), 90°=+X(E), 180°=-Y(S), 270°=-X(W).
		deg := math.Atan2(float64(dx), float64(dy)) * 180.0 / math.Pi
		p.Rotation = encodeCoordDir(int16(math.Round(deg)))
		p.Char.TCharacterState.Rotation = p.Rotation
	}
	speed := p.GetMoveSpeed(walk)
	p.Char.XPos = srvFromX
	p.Char.YPos = srvFromY
	p.IsMoving = true
	p.MoveWalk = walk
	p.MoveSpeed = speed
	p.MovePosX = float64(srvFromX)
	p.MovePosY = float64(srvFromY)
	p.MoveDestX = float64(newX)
	p.MoveDestY = float64(newY)
	p.MoveUpdatedAt = now

	op := protocol.PROTO_NC_ACT_SOMEONERUN_CMD
	if walk {
		op = protocol.PROTO_NC_ACT_SOMEONEWALK_CMD
	}
	movePw := protocol.NewPacketWriter(op)
	movePw.WriteUint16(p.MapObjectID)
	movePw.WriteInt32(int32(srvFromX))
	movePw.WriteInt32(int32(srvFromY))
	movePw.WriteInt32(int32(newX))
	movePw.WriteInt32(int32(newY))
	m.syncMoveAOI(p, srvFromX, srvFromY, movePw)
}

// MovePlayerCmd valida colisiones contra .shbd y .sbi según Zone.exe (0x00457C60 / 0x00457FD0),
// actualiza la interpolación server-side + grilla AOI y transmite PROTO_NC_ACT_SOMEONEMOVEWALK_CMD / PROTO_NC_ACT_SOMEONEMOVERUN_CMD.
func (m *ZoneMap) MovePlayerCmd(p *ZonePlayer, fromX, fromY, toX, toY int, walk bool) {
	now := time.Now()
	p.AdvanceMovement(now)
	if !m.validatePlayerMove(p, fromX, fromY, toX, toY) {
		p.ClearMovement()
		m.sendMoveFail(p)
		return
	}

	srvFromX, srvFromY := fromX, fromY
	if dx, dy := toX-srvFromX, toY-srvFromY; dx != 0 || dy != 0 {
		// Fiesta.bin (0x006489fe -> MakeZRotation * (0,1,0)) usa (sin(a), cos(a)): 0°=+Y(N), 90°=+X(E), 180°=-Y(S), 270°=-X(W).
		deg := math.Atan2(float64(dx), float64(dy)) * 180.0 / math.Pi
		p.Rotation = encodeCoordDir(int16(math.Round(deg)))
		p.Char.TCharacterState.Rotation = p.Rotation
	}
	speed := p.GetMoveSpeed(walk)
	p.Char.XPos = srvFromX
	p.Char.YPos = srvFromY
	p.IsMoving = true
	p.MoveWalk = walk
	p.MoveSpeed = speed
	p.MovePosX = float64(srvFromX)
	p.MovePosY = float64(srvFromY)
	p.MoveDestX = float64(toX)
	p.MoveDestY = float64(toY)
	p.MoveUpdatedAt = now

	op := protocol.PROTO_NC_ACT_SOMEONEMOVERUN_CMD
	if walk {
		op = protocol.PROTO_NC_ACT_SOMEONEMOVEWALK_CMD
	}

	movePw := protocol.NewPacketWriter(op)
	movePw.WriteUint16(p.MapObjectID)  // 0x00: handle (2 bytes)
	movePw.WriteInt32(int32(srvFromX)) // 0x02: from.x (4 bytes)
	movePw.WriteInt32(int32(srvFromY)) // 0x06: from.y (4 bytes)
	movePw.WriteInt32(int32(toX))      // 0x0A: to.x (4 bytes)
	movePw.WriteInt32(int32(toY))      // 0x0E: to.y (4 bytes)
	movePw.WriteUint16(speed)          // 0x12: speed (2 bytes)
	movePw.WriteUint16(0)              // 0x14: moveattr (2 bytes, bit0=0)
	m.syncMoveAOI(p, srvFromX, srvFromY, movePw)
	if p.MoverHandle > 0 && m.handler != nil {
		m.handler.syncMoverPosition(p, srvFromX, srvFromY)
	}
}

// StopPlayer updates position and broadcasts stop to AOI according to sp_NC_ACT_STOP_REQ (0x00456FF0).
func (m *ZoneMap) StopPlayer(p *ZonePlayer, x, y int) {
	if p == nil || p.Char == nil {
		return
	}
	p.AdvanceMovement(time.Now())
	dx := p.Char.XPos - x
	dy := p.Char.YPos - y
	if dx*dx+dy*dy > 0x9c40 {
		p.ClearMovement()
		m.sendMoveFail(p)
		return
	}
	if m.blockInfo != nil && !m.blockInfo.OccupCellCheck(float64(x), float64(y), 1) {
		p.ClearMovement()
		m.sendMoveFail(p)
		return
	}
	if m.doors != nil {
		tx, ty := blockinfo.WorldToTile(float64(x), float64(y))
		if m.doors.IsDoorMoveBlocked(tx, ty) {
			p.ClearMovement()
			m.sendMoveFail(p)
			return
		}
	}

	p.Char.XPos = x
	p.Char.YPos = y
	p.ClearMovement()

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONESTOP_CMD)
	pw.WriteUint16(p.MapObjectID)
	pw.WriteInt32(int32(x))
	pw.WriteInt32(int32(y))
	m.syncMoveAOI(p, x, y, pw)
	if p.MoverHandle > 0 && m.handler != nil {
		m.handler.syncMoverPosition(p, x, y)
	}
}

// JumpPlayer broadcasts player jump to AOI.
func (m *ZoneMap) JumpPlayer(p *ZonePlayer) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEEONEJUMP_CMD)
	pw.WriteUint16(p.MapObjectID)
	m.grid.BroadcastAOI(pw, p.Char.XPos, p.Char.YPos, p.MapObjectID)
}

// EmoticonPlayer transmite PROTO_NC_ACT_SOMEONEEMOTICON_CMD (0x2021) de 3 bytes a la vecindad AOI.
func (m *ZoneMap) EmoticonPlayer(p *ZonePlayer, emoticonID byte) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEEMOTICON_CMD)
	pw.WriteUint16(p.MapObjectID)
	pw.WriteByte(emoticonID)
	m.grid.BroadcastAOI(pw, p.Char.XPos, p.Char.YPos, 0)
	m.TriggerNearbyMobEmoticon(p, emoticonID)
}

// EmoticonStopPlayer transmite PROTO_NC_ACT_SOMEONEEMOTICONSTOP_CMD (0x2023) de 5 bytes a la vecindad AOI.
func (m *ZoneMap) EmoticonStopPlayer(p *ZonePlayer, emoticonID byte, emoticonFrame uint16) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEEMOTICONSTOP_CMD)
	pw.WriteUint16(p.MapObjectID)
	pw.WriteByte(emoticonID)
	pw.WriteUint16(emoticonFrame)
	m.grid.BroadcastAOI(pw, p.Char.XPos, p.Char.YPos, 0)
}

// NormalChat broadcasts chat to players in the AOI neighborhood.
// NormalChat emite PROTO_NC_ACT_SOMEONECHAT_CMD sin enlaces de ítems.
func (m *ZoneMap) NormalChat(p *ZonePlayer, text string, color byte) {
	m.NormalChatWithLinks(p, text, color, 0, nil)
}

// NormalChatWithLinks emite PROTO_NC_ACT_SOMEONECHAT_CMD (0x2002) con cabecera oficial de 7 bytes
// verificada en Zone.exe (so_Chat @ 0x00458C90) + content + itemLinkData (count * 103B).
func (m *ZoneMap) NormalChatWithLinks(p *ZonePlayer, text string, color byte, linkCount byte, linkData []byte) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONECHAT_CMD)
	var flag byte = 0x02 // bit 1 = chatwin
	if color == 0x03 || isZoneGM(p) {
		flag |= 0x01 // bit 0 = GMColor
	}
	pw.WriteByte(linkCount)
	pw.WriteUint16(p.MapObjectID)
	pw.WriteByte(byte(len(text)))
	pw.WriteByte(flag)
	pw.WriteByte(p.Char.ChatFontColorID)    // nChatFontColorID
	pw.WriteByte(p.Char.ChatBalloonColorID) // nChatBalloonColorID
	pw.WriteString(text, len(text))
	if linkCount > 0 && len(linkData) > 0 {
		pw.WriteBytes(linkData)
	}
	m.grid.BroadcastAOI(pw, p.Char.XPos, p.Char.YPos, 0)
}

// PitchTent activa el modo de descanso en carpa/tienda para el jugador y difunde a la vecindad AOI.
func (m *ZoneMap) PitchTent(p *ZonePlayer, tentID uint16) {
	p.State = 4 // Resting
	p.TentID = tentID

	m.mu.Lock()
	if m.tents == nil {
		m.tents = make(map[uint16]uint16)
	}
	m.tents[p.MapObjectID] = tentID
	m.mu.Unlock()

	// PROTO_NC_ACT_SOMEONEPITCHTENT_CMD (0x2029, 14 bytes)
	// uint16 handle, CHARBRIEFINFO_CAMP camp (12 bytes)
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEPITCHTENT_CMD)
	pw.WriteUint16(p.MapObjectID)
	pw.WriteUint16(tentID)
	pw.WriteUint32(0xFFFFFFFF)
	pw.WriteUint32(0xFFFFFFFF)
	pw.WriteUint16(0xFFFF)
	m.grid.BroadcastAOI(pw, p.Char.XPos, p.Char.YPos, 0)
}

// FoldTent desarma la carpa, restablece el estado normal y difunde la apariencia visual a la vecindad AOI.
func (m *ZoneMap) FoldTent(p *ZonePlayer) {
	p.State = 1 // Normal
	p.TentID = 0

	m.mu.Lock()
	delete(m.tents, p.MapObjectID)
	m.mu.Unlock()

	// PROTO_NC_ACT_SOMEONEFOLDTENT_CMD (0x202C, 45 bytes)
	// uint16 handle, CHARBRIEFINFO_NOTCAMP shape (43 bytes = WriteEquipment)
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEFOLDTENT_CMD)
	pw.WriteUint16(p.MapObjectID)
	p.WriteEquipment(pw)
	m.grid.BroadcastAOI(pw, p.Char.XPos, p.Char.YPos, 0)
}
