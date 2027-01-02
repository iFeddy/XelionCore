package zone

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/field"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

const (
	// MaxInstancesPerCluster coincide con MapCluster::mc_Map[512] en re/pdo/Zone.pdb (sizeof MapCluster = 40980).
	MaxInstancesPerCluster = 512
	// DefaultEmptyDestroySec es el tiempo de espera antes de destruir una instancia vacía (mc_Routine @ 0x004868D0).
	DefaultEmptyDestroySec = 60
	// DefaultFailDelaySec es el retardo entre timeout/fallo y expulsión (fm_KickAll).
	DefaultFailDelaySec = 10
)

// InstanceSlot porta MapClusterManager::InstanceMap (sizeof = 80 / 0x50 en re/pdo/Zone.pdb).
type InstanceSlot struct {
	mu                  sync.RWMutex
	Map                 *ZoneMap
	BaseMapID           string
	InstanceKey         string
	RegisterNumber      uint32
	Category            InstanceDungeonCategory
	IndunLevel          ID_LEVEL_TYPE
	Info                field.InstanceDungeonEntry
	IsTimerSet          bool
	IsDelayTimerSet     bool
	TimeToDestroy       time.Time
	EmptyToMsgDelay     time.Time
	LimitTimeSec        int
	LimitExpirationTime time.Time
	Warning5MinSent     bool
	Warning1MinSent     bool
	IsFailDelayTime     bool
	FailDelayTime       time.Time
	Destroyed           bool
}

// MapCluster porta MapClusterManager::MapCluster (sizeof = 40980 / 0xA014 en re/pdo/Zone.pdb).
type MapCluster struct {
	BaseMapID string
	Slots     []*InstanceSlot
}

// ClusterManager porta MapClusterManager::ClusterManager para Instance Dungeons, TutorialMap y JobDungeon.
type ClusterManager struct {
	mu            sync.RWMutex
	clusters      map[string]*MapCluster   // lower(BaseMapID) -> *MapCluster
	slotsByKey    map[string]*InstanceSlot // lower(InstanceKey) -> *InstanceSlot
	tutorialSlots []*InstanceSlot          // cm_AddTutorialMapCluster (RouT, MaxChr=100)
	seq           uint64
}

// NewClusterManager inicializa un gestor de clústeres de instancias vacío.
func NewClusterManager() *ClusterManager {
	return &ClusterManager{
		clusters:   make(map[string]*MapCluster),
		slotsByKey: make(map[string]*InstanceSlot),
	}
}

// FindExistByRegNum porta MapCluster::FindExistByRegNum buscando una instancia activa compartida por
// (BaseMapID, Category, RegisterNumber, IndunLevel).
func (cm *ClusterManager) FindExistByRegNum(baseMapID string, category InstanceDungeonCategory, regNum uint32, level ID_LEVEL_TYPE) *InstanceSlot {
	if cm == nil {
		return nil
	}
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	cl := cm.clusters[strings.ToLower(strings.TrimSpace(baseMapID))]
	if cl == nil {
		return nil
	}
	for _, slot := range cl.Slots {
		if slot == nil || slot.Destroyed {
			continue
		}
		if slot.Category == category && slot.RegisterNumber == regNum && slot.IndunLevel == level {
			return slot
		}
	}
	return nil
}

// FindByMapKey recupera el slot de instancia asociado a una clave de ZoneMap.MapID.
func (cm *ClusterManager) FindByMapKey(instanceKey string) *InstanceSlot {
	if cm == nil {
		return nil
	}
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.slotsByKey[strings.ToLower(strings.TrimSpace(instanceKey))]
}

// ChangeCategory actualiza la categoría y RegisterNumber de un slot activo (ej. Party -> Raid).
func (cm *ClusterManager) ChangeCategory(slot *InstanceSlot, newCat InstanceDungeonCategory, newRegNum uint32) {
	if slot == nil {
		return
	}
	slot.mu.Lock()
	slot.Category = newCat
	slot.RegisterNumber = newRegNum
	slot.mu.Unlock()
}

// ResetCountdown cancela el temporizador de instancia vacía y emite PROTO_NC_INSTANCE_DUNGEON_RESET_COUNTDOWN_CMD (0xA403).
func (cm *ClusterManager) ResetCountdown(slot *InstanceSlot) {
	if slot == nil {
		return
	}
	slot.mu.Lock()
	wasSet := slot.IsTimerSet
	slot.IsTimerSet = false
	slot.TimeToDestroy = time.Time{}
	zMap := slot.Map
	slot.mu.Unlock()
	if wasSet && zMap != nil {
		zMap.Broadcast(protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_RESET_COUNTDOWN_CMD), 0)
	}
}

// GetLimitTime retorna el tiempo límite restante en segundos para la instancia indicada.
func (cm *ClusterManager) GetLimitTime(instanceKey string) int {
	slot := cm.FindByMapKey(instanceKey)
	if slot == nil {
		return 0
	}
	slot.mu.RLock()
	defer slot.mu.RUnlock()
	if slot.LimitExpirationTime.IsZero() {
		return slot.LimitTimeSec
	}
	rem := int(time.Until(slot.LimitExpirationTime).Seconds())
	if rem < 0 {
		return 0
	}
	return rem
}

func resolveIndunScriptRelPath(scriptName string) string {
	s := strings.TrimSpace(scriptName)
	if s == "" || s == "-" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(s), ".lua") {
		return s
	}
	if strings.Contains(s, "/") || strings.Contains(s, "\\") {
		return s + ".lua"
	}
	return filepath.Join("ID", s, s+".lua")
}

// PlayerInToInstanceDungeon porta ClusterManager::cm_PlayerinToInstanceDungeon (re/XelZone.exe @ 0x00486D80):
//   - Reutiliza instancia existente compartida por (BaseMapID, Category, RegisterNumber, ModeIDLv).
//   - Valida MaxUseChr (@ 0x00486E5D).
//   - Si la instancia tenía timer de vacía activo, lo cancela (0xA403 RESET_COUNTDOWN_CMD).
//   - Si no existe, crea la instancia en MapManager con BaseMapID, IndunLevel, NPCs, BlockInfo y MobRegen/Instant/.
func (cm *ClusterManager) PlayerInToInstanceDungeon(mm *MapManager, player *ZonePlayer, info field.InstanceDungeonEntry, category InstanceDungeonCategory, regNum uint32) (*InstanceSlot, EnterMapErr) {
	if cm == nil || mm == nil || player == nil {
		return nil, ENTER_MAP_ERR_DATA_NULL
	}
	level := ID_LEVEL_TYPE(info.ModeIDLv)
	if level >= ILT_MAX {
		level = ILT_NORMAL
	}
	baseKey := strings.ToLower(strings.TrimSpace(info.MapID))

	// 1. Buscar slot existente compartido para (BaseMapID, Category, RegisterNumber, IndunLevel)
	if existing := cm.FindExistByRegNum(info.MapID, category, regNum, level); existing != nil && existing.Map != nil {
		if info.MaxUseChr > 0 {
			curPlayers := len(existing.Map.GetPlayers())
			alreadyInside := existing.Map.GetPlayer(player.MapObjectID) != nil
			if !alreadyInside && curPlayers >= info.MaxUseChr {
				return nil, ENTER_MAP_ERR_PARTY_LIMIT
			}
		}
		cm.ResetCountdown(existing)
		return existing, ENTER_MAP_ERR_NONE
	}

	// 2. Reservar slot vacío en el MapCluster del mapa base
	cm.mu.Lock()
	cl := cm.clusters[baseKey]
	if cl == nil {
		cl = &MapCluster{BaseMapID: info.MapID}
		cm.clusters[baseKey] = cl
	}
	if len(cl.Slots) >= MaxInstancesPerCluster {
		cm.mu.Unlock()
		return nil, ENTER_MAP_ERR_DATA_NULL
	}
	cm.seq++
	instKey := fmt.Sprintf("%s_id_%d_%d_%d_%d", info.MapID, int(category), regNum, int(level), cm.seq)
	cm.mu.Unlock()

	scriptPath := resolveIndunScriptRelPath(info.ScriptName)
	zMap := mm.CreateInstanceMap(info.MapID, instKey, "ID", uint16(info.IDNo), info.LimitTime, scriptPath)
	if zMap == nil {
		return nil, ENTER_MAP_ERR_DATA_NULL
	}
	zMap.mu.Lock()
	zMap.IndunLevel = level
	zMap.mu.Unlock()

	now := time.Now()
	slot := &InstanceSlot{
		Map:            zMap,
		BaseMapID:      info.MapID,
		InstanceKey:    instKey,
		RegisterNumber: regNum,
		Category:       category,
		IndunLevel:     level,
		Info:           info,
		LimitTimeSec:   info.LimitTime,
	}
	if info.LimitTime > 0 {
		slot.LimitExpirationTime = now.Add(time.Duration(info.LimitTime) * time.Second)
	}

	cm.mu.Lock()
	cl.Slots = append(cl.Slots, slot)
	cm.slotsByKey[strings.ToLower(instKey)] = slot
	cm.mu.Unlock()

	return slot, ENTER_MAP_ERR_NONE
}

// DeleteInstanceDungeon porta MapCluster::mc_DeleteInstanceDungeon (re/XelZone.exe @ 0x00486710):
// expulsa a todos los jugadores a RegenCity (fm_KickAll), cierra Lua/GameLoop y libera el mapa de MapManager.
func (cm *ClusterManager) DeleteInstanceDungeon(mm *MapManager, slot *InstanceSlot) {
	if cm == nil || slot == nil {
		return
	}
	slot.mu.Lock()
	if slot.Destroyed {
		slot.mu.Unlock()
		return
	}
	slot.Destroyed = true
	zMap := slot.Map
	baseKey := strings.ToLower(strings.TrimSpace(slot.BaseMapID))
	instKeyLower := strings.ToLower(strings.TrimSpace(slot.InstanceKey))
	slot.mu.Unlock()

	// 1. fm_KickAll: trasladar a todos los jugadores presentes hacia RegenCity / PreInstanceReturn
	if zMap != nil {
		players := zMap.GetPlayers()
		for _, p := range players {
			if p == nil {
				continue
			}
			if zMap.handler != nil {
				retMap, retX, retY := SafeReturnPosForInstance(zMap.handler, p, zMap)
				if retMap != "" {
					zMap.handler.WarpPlayerForce(p, retMap, retX, retY, 0)
					continue
				}
			}
			zMap.RemovePlayer(p)
		}
	}

	// 2. Remover del ClusterManager
	cm.mu.Lock()
	delete(cm.slotsByKey, instKeyLower)
	if cl := cm.clusters[baseKey]; cl != nil {
		filtered := cl.Slots[:0]
		for _, s := range cl.Slots {
			if s != nil && s != slot && !s.Destroyed {
				filtered = append(filtered, s)
			}
		}
		cl.Slots = filtered
	}
	cm.mu.Unlock()

	// 3. Cerrar GameLoop + Lua VM y eliminar de MapManager.maps (cero leak de RAM)
	if mm != nil && zMap != nil {
		mm.RemoveMap(zMap.MapID)
	} else if zMap != nil {
		zMap.Close()
	}
}

// RoutineTick porta MapCluster::mc_Routine (re/XelZone.exe @ 0x004868D0):
// gestiona advertencias de tiempo límite (5m / 1m), expiración de LimitTime,
// cuenta regresiva de instancia vacía (0xA401) y destrucción/limpieza de memoria.
func (cm *ClusterManager) RoutineTick(mm *MapManager, now time.Time) {
	if cm == nil {
		return
	}
	cm.mu.RLock()
	slots := make([]*InstanceSlot, 0, len(cm.slotsByKey))
	for _, s := range cm.slotsByKey {
		if s != nil && !s.Destroyed {
			slots = append(slots, s)
		}
	}
	cm.mu.RUnlock()

	var toDestroy []*InstanceSlot
	for _, slot := range slots {
		slot.mu.Lock()
		if slot.Destroyed || slot.Map == nil {
			slot.mu.Unlock()
			continue
		}
		zMap := slot.Map
		playerCount := len(zMap.GetPlayers())

		// A. Instancia vacía (!fm_Exist) -> arrancar TimeToDestroy + 0xA401
		if playerCount == 0 {
			if !slot.IsTimerSet {
				slot.IsTimerSet = true
				slot.TimeToDestroy = now.Add(DefaultEmptyDestroySec * time.Second)
				slot.mu.Unlock()
				zMap.Broadcast(protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_EMPTY_DUNGEON_CMD), 0)
				continue
			}
			if !now.Before(slot.TimeToDestroy) {
				slot.mu.Unlock()
				toDestroy = append(toDestroy, slot)
				continue
			}
		} else if slot.IsTimerSet {
			slot.IsTimerSet = false
			slot.TimeToDestroy = time.Time{}
			slot.mu.Unlock()
			zMap.Broadcast(protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_RESET_COUNTDOWN_CMD), 0)
			continue
		}

		// B. Advertencias y vencimiento de LimitTime
		if !slot.LimitExpirationTime.IsZero() {
			rem := slot.LimitExpirationTime.Sub(now)
			if rem <= 5*time.Minute && rem > time.Minute && !slot.Warning5MinSent {
				slot.Warning5MinSent = true
				slot.mu.Unlock()
				broadcastInstanceNotice(zMap, "5 minutes remaining before the instance closes.")
				continue
			}
			if rem <= time.Minute && rem > 0 && !slot.Warning1MinSent {
				slot.Warning1MinSent = true
				slot.mu.Unlock()
				broadcastInstanceNotice(zMap, "1 minute remaining before the instance closes.")
				continue
			}
			if rem <= 0 {
				if !slot.IsFailDelayTime {
					slot.IsFailDelayTime = true
					slot.FailDelayTime = now.Add(DefaultFailDelaySec * time.Second)
					slot.mu.Unlock()
					broadcastInstanceNotice(zMap, "Instance time limit expired. Returning to town shortly.")
					continue
				}
				if !now.Before(slot.FailDelayTime) {
					slot.mu.Unlock()
					toDestroy = append(toDestroy, slot)
					continue
				}
			}
		}
		slot.mu.Unlock()
	}

	for _, slot := range toDestroy {
		cm.DeleteInstanceDungeon(mm, slot)
	}
}

func broadcastInstanceNotice(zMap *ZoneMap, msg string) {
	if zMap == nil || msg == "" {
		return
	}
	if len(msg) > 250 {
		msg = msg[:250]
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NOTICE_CMD)
	pw.WriteByte(0)
	pw.WriteByte(byte(len(msg)))
	pw.WriteString(msg, len(msg))
	zMap.Broadcast(pw, 0)
}

// EnterTutorialMapCluster porta ClusterManager::cm_AddTutorialMapCluster (re/XelZone.exe @ 0x004A0860):
// pool dinámico de instancias RouT con tope TutorialMap.MaxChr (100) y script Tutorial/Tutorial.lua.
func (cm *ClusterManager) EnterTutorialMapCluster(mm *MapManager, player *ZonePlayer) *ZoneMap {
	if cm == nil || mm == nil || player == nil {
		return nil
	}
	mapID := "RouT"
	maxChr := 100
	scriptName := filepath.Join("Tutorial", "Tutorial.lua")
	if mm.fieldStore != nil {
		if tut := mm.fieldStore.TutorialMap(); tut != nil {
			if tut.MapID != "" {
				mapID = tut.MapID
			}
			if tut.MaxChr > 0 {
				maxChr = tut.MaxChr
			}
			if tut.ScriptName != "" {
				scriptName = resolveIndunScriptRelPath(tut.ScriptName)
			}
		}
	}

	cm.mu.Lock()
	for _, slot := range cm.tutorialSlots {
		if slot != nil && !slot.Destroyed && slot.Map != nil {
			if len(slot.Map.GetPlayers()) < maxChr {
				zMap := slot.Map
				cm.mu.Unlock()
				return zMap
			}
		}
	}
	cm.seq++
	instKey := fmt.Sprintf("%s_tut_%d", mapID, cm.seq)
	cm.mu.Unlock()

	zMap := mm.CreateInstanceMap(mapID, instKey, "Tutorial", 0, 0, scriptName)
	if zMap == nil {
		return nil
	}
	slot := &InstanceSlot{
		Map:         zMap,
		BaseMapID:   mapID,
		InstanceKey: instKey,
		Category:    CATEGORY_INDIVIDUAL,
		IndunLevel:  ILT_MAX,
	}
	cm.mu.Lock()
	cm.tutorialSlots = append(cm.tutorialSlots, slot)
	cm.slotsByKey[strings.ToLower(instKey)] = slot
	cm.mu.Unlock()
	return zMap
}

// CreateOrJoinJobDungeon crea o reutiliza una instancia de promoción (LuaScript/Promote/*) por personaje.
func (cm *ClusterManager) CreateOrJoinJobDungeon(mm *MapManager, player *ZonePlayer, baseMapID, scriptRelPath string) *ZoneMap {
	if cm == nil || mm == nil || player == nil || player.Char == nil {
		return nil
	}
	info := field.InstanceDungeonEntry{
		MapID:      baseMapID,
		ScriptName: scriptRelPath,
		ModeIDLv:   int(ILT_NORMAL),
		Individual: 1,
		MaxUseChr:  1,
	}
	slot, err := cm.PlayerInToInstanceDungeon(mm, player, info, CATEGORY_INDIVIDUAL, uint32(player.Char.ID))
	if err != ENTER_MAP_ERR_NONE || slot == nil {
		return nil
	}
	return slot.Map
}

// CanEnterIndun porta 1:1 FieldContainer::fc_CanEnterIndun (re/XelZone.exe @ 0x004624D0):
//  1. Nivel contra FieldLvCondition.shn (MapIndex, ModeIDLv) -> ENTER_MAP_ERR_LEVEL_LIMIT (2)
//  2. EntranceType (0/1/2=Party, 3=Raid, 4=Party/Raid) + Guild/Individual -> Category + RegNum
//  3. NeedQuest != 0 -> ENTER_MAP_ERR_NEED_PARTY_OR_QUEST (4)
//  4. NeedItem != "-" -> verifica stock >= max(1, Consume) -> ENTER_MAP_ERR_NEED_ITEM (6)
func CanEnterIndun(h *Handler, player *ZonePlayer, info field.InstanceDungeonEntry) (EnterMapErr, uint32, InstanceDungeonCategory) {
	if player == nil || player.Char == nil {
		return ENTER_MAP_ERR_DATA_NULL, 0, CATEGORY_CLASSIC
	}
	isAdmin := isZoneGM(player)

	// 1. Nivel (FieldLvCondition.shn por MapID + ModeIDLv)
	if !isAdmin && h != nil && h.dataStore != nil {
		if lvFrom, lvTo, ok := LookupFieldLvCondition(h.dataStore, info.MapID, uint32(info.ModeIDLv)); ok {
			if player.Char.Level < lvFrom || player.Char.Level > lvTo {
				return ENTER_MAP_ERR_LEVEL_LIMIT, 0, CATEGORY_CLASSIC
			}
		}
	}

	// 2. Categoría y RegisterNumber (EntranceType + Guild + Individual)
	partyID := player.PartyID
	if partyID == 0 && h != nil && h.charRepo != nil {
		if pid, _, _, err := h.charRepo.GetPartyByChar(player.Char.ID); err == nil && pid > 0 {
			partyID = pid
		}
	}
	raidID := player.RaidID
	guildID := player.GuildID

	var category InstanceDungeonCategory
	var regNum uint32

	switch {
	case info.Guild != 0 && guildID > 0:
		category = CATEGORY_GUILD
		regNum = uint32(guildID)
	case info.Individual != 0 && partyID == 0 && raidID == 0:
		category = CATEGORY_INDIVIDUAL
		regNum = uint32(player.Char.ID)
	case info.EntranceType == 3: // Solo Raid
		if raidID <= 0 {
			if isAdmin {
				category = CATEGORY_INDIVIDUAL
				regNum = uint32(player.Char.ID)
			} else {
				return ENTER_MAP_ERR_NEED_RAID, 0, CATEGORY_CLASSIC
			}
		} else {
			category = CATEGORY_RAID
			regNum = uint32(raidID)
		}
	case info.EntranceType == 4: // Party o Raid
		if raidID > 0 {
			category = CATEGORY_RAID
			regNum = uint32(raidID)
		} else if partyID > 0 {
			category = CATEGORY_PARTY
			regNum = uint32(partyID)
		} else if isAdmin {
			category = CATEGORY_INDIVIDUAL
			regNum = uint32(player.Char.ID)
		} else {
			return ENTER_MAP_ERR_PARTY_LIMIT, 0, CATEGORY_CLASSIC
		}
	default: // EntranceType 0, 1, 2 -> Party (o Individual si info.Individual != 0)
		if partyID > 0 {
			category = CATEGORY_PARTY
			regNum = uint32(partyID)
		} else if info.Individual != 0 || isAdmin {
			category = CATEGORY_INDIVIDUAL
			regNum = uint32(player.Char.ID)
		} else {
			return ENTER_MAP_ERR_PARTY_LIMIT, 0, CATEGORY_CLASSIC
		}
	}

	// 3. NeedQuest != 0
	if !isAdmin && info.NeedQuest != 0 && !player.HasActiveQuest(info.NeedQuest) {
		return ENTER_MAP_ERR_NEED_PARTY_OR_QUEST, 0, CATEGORY_CLASSIC
	}

	// 4. NeedItem != "-"
	needItem := strings.TrimSpace(info.NeedItem)
	if !isAdmin && needItem != "" && needItem != "-" {
		needQty := info.Consume
		if needQty <= 0 {
			needQty = 1
		}
		if !playerHasItemByInx(h, player, needItem, needQty) {
			return ENTER_MAP_ERR_NEED_ITEM, 0, CATEGORY_CLASSIC
		}
	}

	return ENTER_MAP_ERR_NONE, regNum, category
}

func playerHasItemByInx(h *Handler, player *ZonePlayer, itemInx string, minQty int) bool {
	if h == nil || player == nil || player.Char == nil || h.itemStore == nil || h.charRepo == nil {
		return false
	}
	info, ok := h.itemStore.GetItemInfoByName(itemInx)
	if !ok || info == nil {
		return false
	}
	items, err := h.charRepo.GetCharacterItems(player.Char.ID)
	if err != nil {
		return false
	}
	total := 0
	for _, it := range items {
		if it != nil && it.StorageType == 9 && it.ItemID == info.ID && it.Flags > 0 {
			total += int(it.Flags)
		}
	}
	return total >= minQty
}

// ConsumeIndunNeedItem descuenta info.Consume unidades de info.NeedItem al confirmar el ingreso a la instancia.
func ConsumeIndunNeedItem(h *Handler, player *ZonePlayer, info field.InstanceDungeonEntry) bool {
	needItem := strings.TrimSpace(info.NeedItem)
	if needItem == "" || needItem == "-" || info.Consume <= 0 {
		return true
	}
	if isZoneGM(player) {
		return true
	}
	if h == nil || player == nil || player.Char == nil || h.itemStore == nil || h.charRepo == nil {
		return false
	}
	itemInfo, ok := h.itemStore.GetItemInfoByName(needItem)
	if !ok || itemInfo == nil {
		return false
	}
	items, err := h.charRepo.GetCharacterItems(player.Char.ID)
	if err != nil {
		return false
	}
	remaining := info.Consume
	var matches []*database.Item
	for _, it := range items {
		if it != nil && it.StorageType == 9 && it.ItemID == itemInfo.ID && it.Flags > 0 {
			matches = append(matches, it)
		}
	}
	for _, it := range matches {
		if remaining <= 0 {
			break
		}
		take := int(it.Flags)
		if take > remaining {
			take = remaining
		}
		if h.consumeItemUnits(player, it, uint32(take)) {
			remaining -= take
		}
	}
	return remaining <= 0
}

// SendEnterMapErrMsg porta FieldContainer::fc_EnterMapErrMsg (re/XelZone.exe @ 0x004626E0).
func SendEnterMapErrMsg(h *Handler, player *ZonePlayer, errCode EnterMapErr, info field.InstanceDungeonEntry) {
	if h == nil || player == nil || errCode == ENTER_MAP_ERR_NONE {
		return
	}
	var msg string
	switch errCode {
	case ENTER_MAP_ERR_LEVEL_LIMIT:
		msg = fmt.Sprintf("Cannot enter %s: character level requirement not met.", info.MapID)
	case ENTER_MAP_ERR_PARTY_LIMIT:
		msg = fmt.Sprintf("Cannot enter %s: party requirement or instance capacity exceeded.", info.MapID)
	case ENTER_MAP_ERR_NEED_PARTY_OR_QUEST:
		msg = fmt.Sprintf("Cannot enter %s: required quest (%d) is not active.", info.MapID, info.NeedQuest)
	case ENTER_MAP_ERR_NEED_RAID:
		msg = fmt.Sprintf("Cannot enter %s: expedition (raid) is required.", info.MapID)
	case ENTER_MAP_ERR_NEED_ITEM:
		msg = fmt.Sprintf("Cannot enter %s: required item (%s) missing.", info.MapID, info.NeedItem)
	default:
		msg = fmt.Sprintf("Cannot enter %s right now.", info.MapID)
	}
	h.sendPlayerNotice(player, msg)
}

// ResolveIndunSpawnCoords obtiene las coordenadas oficiales de ingreso a una instancia desde LinkTable.json,
// con fallback a FieldEntry.Respawn.Spots[0] y MapInfo.RegenX/Y (cero hardcodes (1000, 1000)).
func ResolveIndunSpawnCoords(h *Handler, gateArg, baseMapID string) (int, int, byte) {
	if h != nil {
		ns := h.npcStore
		if ns == nil && h.dataStore != nil {
			ns = h.dataStore.NPCStore
		}
		if ns != nil && gateArg != "" {
			if link, ok := ns.GetLinkByArg(gateArg); ok {
				return int(link.X), int(link.Y), encodeCoordDir(link.Direct)
			}
		}
		if h.fieldStore != nil {
			if fe, ok := h.fieldStore.GetField(baseMapID); ok && fe != nil {
				for _, sp := range fe.Respawn.Spots {
					if sp.X > 0 && sp.Y > 0 {
						return sp.X, sp.Y, 0
					}
				}
			}
		}
		if h.dataStore != nil && h.dataStore.MapInfoCatalog != nil {
			if mi, ok := h.dataStore.MapInfoCatalog.GetByName(baseMapID); ok && mi != nil && (mi.RegenX > 0 || mi.RegenY > 0) {
				return int(mi.RegenX), int(mi.RegenY), 0
			}
		}
	}
	return 0, 0, 0
}

// IsEphemeralMap indica si el mapa NO debe persistirse como TownName en MySQL
// (instancias dinámicas, KQ, Tutorial o SystemMap).
func IsEphemeralMap(zMap *ZoneMap) bool {
	if zMap == nil {
		return false
	}
	if zMap.IsInstance {
		return true
	}
	if fe := zMap.FieldEntry; fe != nil {
		if fe.IsInstanceDungeon() || fe.IsKingdomQuest() || fe.IsTutorial() || fe.IsMiniHouse() || fe.IsSystemMap() {
			return true
		}
	}
	return false
}

// SafeReturnPosForInstance determina la ubicación de retorno segura (no-instancia) para persistencia en DB
// o expulsión de instancia (fm_KickAll / sp_EscapeFromEmptyID @ 0x00440910).
func SafeReturnPosForInstance(h *Handler, player *ZonePlayer, zMap *ZoneMap) (string, int, int) {
	if player != nil && player.PreInstanceReturnMap != "" {
		return player.PreInstanceReturnMap, player.PreInstanceReturnX, player.PreInstanceReturnY
	}
	if zMap != nil && zMap.FieldEntry != nil {
		city := strings.TrimSpace(zMap.FieldEntry.Respawn.City)
		if city != "" {
			for _, sp := range zMap.FieldEntry.Respawn.Spots {
				if sp.X > 0 && sp.Y > 0 {
					return city, sp.X, sp.Y
				}
			}
			if h != nil && h.fieldStore != nil {
				if cfe, ok := h.fieldStore.GetField(city); ok && cfe != nil {
					for _, sp := range cfe.Respawn.Spots {
						if sp.X > 0 && sp.Y > 0 {
							return cfe.MapID, sp.X, sp.Y
						}
					}
				}
			}
			return city, 0, 0
		}
	}
	if h != nil && h.fieldStore != nil {
		if f0, ok := h.fieldStore.GetFieldBySerial(0); ok && f0 != nil {
			x, y := 0, 0
			if len(f0.Respawn.Spots) > 0 {
				x, y = f0.Respawn.Spots[0].X, f0.Respawn.Spots[0].Y
			}
			return f0.MapID, x, y
		}
	}
	return "", 0, 0
}

// EscapeFromEmptyID porta ShinePlayer::sp_EscapeFromEmptyID (re/XelZone.exe @ 0x00440910):
// si el jugador se conecta en una clave de instancia inexistente o mapa de instancia sin slot activo,
// lo redirige de forma segura hacia FieldAttr.Respawn.City + Respawn.Spots[0].
func EscapeFromEmptyID(h *Handler, player *ZonePlayer) bool {
	if h == nil || player == nil || player.CurrentMap == nil {
		return false
	}
	zMap := player.CurrentMap
	if zMap.FieldEntry == nil || !zMap.FieldEntry.IsInstanceDungeon() {
		return false
	}
	if h.mapManager != nil && h.mapManager.ClusterManager != nil {
		if slot := h.mapManager.ClusterManager.FindByMapKey(zMap.MapID); slot != nil && !slot.Destroyed {
			return false
		}
	}
	if zMap.IsInstance {
		return false
	}
	retMap, retX, retY := SafeReturnPosForInstance(h, player, zMap)
	if retMap != "" && !strings.EqualFold(retMap, zMap.MapID) {
		return h.WarpPlayerForce(player, retMap, retX, retY, 0)
	}
	return false
}

// findInstanceDungeonsByArg retorna todas las filas de InstanceDungeon.json asociadas a un NPC Argument.
func (h *Handler) findInstanceDungeonsByArg(arg string) []field.InstanceDungeonEntry {
	if h == nil || h.fieldStore == nil || arg == "" {
		return nil
	}
	var out []field.InstanceDungeonEntry
	for _, d := range h.fieldStore.GetAllInstanceDungeons() {
		if strings.EqualFold(strings.TrimSpace(d.Argument), strings.TrimSpace(arg)) {
			out = append(out, d)
		}
	}
	return out
}

// handleIDGateClick porta NPCRole_ID_Portal::nrb_Role (re/XelZone.exe @ 0x004C33F0) para los 11 IDGate.
func (h *Handler) handleIDGateClick(player *ZonePlayer, npc *ZoneNPC) {
	if h == nil || player == nil || npc == nil || h.mapManager == nil || h.mapManager.ClusterManager == nil {
		return
	}
	entries := h.findInstanceDungeonsByArg(npc.RoleArg)
	if len(entries) == 0 {
		h.triggerGateWarp(player, npc.GateLinkArg())
		return
	}
	chosen := entries[0]
	errCode, regNum, cat := CanEnterIndun(h, player, chosen)
	if errCode != ENTER_MAP_ERR_NONE {
		SendEnterMapErrMsg(h, player, errCode, chosen)
		return
	}
	slot, enterErr := h.mapManager.ClusterManager.PlayerInToInstanceDungeon(h.mapManager, player, chosen, cat, regNum)
	if enterErr != ENTER_MAP_ERR_NONE || slot == nil || slot.Map == nil {
		SendEnterMapErrMsg(h, player, enterErr, chosen)
		return
	}
	if !ConsumeIndunNeedItem(h, player, chosen) {
		SendEnterMapErrMsg(h, player, ENTER_MAP_ERR_NEED_ITEM, chosen)
		return
	}
	sx, sy, dir := ResolveIndunSpawnCoords(h, chosen.Argument, chosen.MapID)
	h.WarpPlayerForce(player, slot.Map.MapID, sx, sy, dir)
}

// handleModeIDGateClick porta NPCRole_Mode_ID_Portal::nrb_Role (re/XelZone.exe @ 0x004C35D0) para los 4 ModeIDGate.
// Envía PROTO_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_REQ (0xA40C, 15B + N*4B):
//
//	nNPCHandle(2) + sMapIndex(12) + nMenuCount(1) + eLevelType[N](4*N)
func (h *Handler) handleModeIDGateClick(player *ZonePlayer, npc *ZoneNPC) {
	if h == nil || player == nil || player.Client == nil || npc == nil {
		return
	}
	entries := h.findInstanceDungeonsByArg(npc.RoleArg)
	if len(entries) == 0 {
		h.triggerGateWarp(player, npc.GateLinkArg())
		return
	}
	player.ModeIDWaitState = true
	player.PendingIndunNPCHandle = npc.Handle

	req := protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_REQ)
	req.WriteUint16(npc.Handle)              // +0x00: nNPCHandle (2B)
	writeFixedStr(req, entries[0].MapID, 12) // +0x02: sMapIndex (12B)
	req.WriteByte(byte(len(entries)))        // +0x0E: nMenuCount (1B)
	for _, e := range entries {
		req.WriteUint32(uint32(e.ModeIDLv)) // +0x0F + i*4: eLevelType (4B)
	}
	_ = player.Client.SendPacket(req)
}

// DeleteInstanceDungeonByLeader porta smfm_DeleteInstanceDungeon (re/XelZone.exe @ 0x0050F370)
// cuando el líder solicita reiniciar/borrar la instancia activa.
func (h *Handler) DeleteInstanceDungeonByLeader(player *ZonePlayer, baseMapID string, level ID_LEVEL_TYPE) bool {
	if h == nil || player == nil || h.mapManager == nil || h.mapManager.ClusterManager == nil {
		return false
	}
	cm := h.mapManager.ClusterManager
	var slot *InstanceSlot
	if player.PartyID > 0 {
		slot = cm.FindExistByRegNum(baseMapID, CATEGORY_PARTY, uint32(player.PartyID), level)
	}
	if slot == nil && player.RaidID > 0 {
		slot = cm.FindExistByRegNum(baseMapID, CATEGORY_RAID, uint32(player.RaidID), level)
	}
	if slot == nil && player.Char != nil {
		slot = cm.FindExistByRegNum(baseMapID, CATEGORY_INDIVIDUAL, uint32(player.Char.ID), level)
	}
	if slot == nil {
		return false
	}
	cm.DeleteInstanceDungeon(h.mapManager, slot)
	return true
}

func isWithinIndunNPCDist(player *ZonePlayer, npc *ZoneNPC) bool {
	if player == nil || npc == nil {
		return false
	}
	px, py := player.GetPosition()
	dx := float64(px - int(npc.X))
	dy := float64(py - int(npc.Y))
	return math.Hypot(dx, dy) <= 600.0
}
