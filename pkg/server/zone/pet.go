package zone

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

const (
	// Rango de handles exclusivos para ZonePet en ZoneMap (sin colisión con Players, Drops, NPCs, Mobs ni Movers).
	PetHandleMin uint16 = 60000
	PetHandleMax uint16 = 65000

	// Tamaño exacto de PROTO_NC_BRIEFINFO_REGENPET_CMD (0x1C1C) en Zone.md y Fiesta.bin.
	RegenPetWireSize = 63

	// Máximo de mascotas por lote PROTO_NC_BRIEFINFO_PET_CMD (0x1C1D): 1 + 16*63 = 1009 bytes.
	BriefInfoPetMaxBatch = 16
)

// ZonePet representa una mascota invocada en un ZoneMap con identidad, posición, tendencia y estado de IA.
type ZonePet struct {
	mu sync.RWMutex

	// Identidad
	Handle       uint16
	MasterHandle uint16
	MasterCharID int
	MasterName   string // Nombre del dueño (para tag <de Nombre> en dinput8.dll vía 0xFC08)
	PetRegNum    uint32 // nPetNo en tPetNew
	PupID        uint32 // PupID en PupMain.shn (1=P_Slime, 2=P_Honeying, 3=P_Kebing)
	PupIDX       string // PupIDX en PupMain.shn ("P_Slime", etc.)
	Name         string // Nombre personalizado (máx 16 bytes)

	// Referencia de inventario
	ItemSlot uint16
	ItemKey  int64
	ItemID   uint16

	// Estado espacial
	X              int32
	Y              int32
	Dir            uint8 // escala Fiesta: grados / 2 (0..180)
	TargetX        int32
	TargetY        int32
	IsMoving       bool
	IsRunning      bool
	MoveSpeed      uint16
	AnimationIndex string // 32 bytes en BRIEFINFO_REGENPET_CMD

	// Estado de tendencia e IA
	Mind               uint8 // 1..100
	Stress             uint8 // 1..10
	MindFrac           int32 // acumulador en milésimas para PupFactorCondition.Value
	StressFrac         int32 // acumulador en milésimas para PupFactorCondition.Value
	PendingNewName     bool
	FirstSummon        bool
	MasterCalling      bool
	FollowTargetHandle uint16
	FollowGap          int32
	FollowStop         int32
	AIActive           bool
	SummonedAt         time.Time
	LastSaveAt         time.Time
	LastAITickAt       time.Time

	// Estado de combate, nivel y progresión (data/World/Pet/)
	Level                   uint16
	Exp                     uint64
	NextExp                 uint64
	CurHP                   int
	MaxHP                   int
	CurSP                   int
	MaxSP                   int
	HPChangeOrder           uint16
	MinDmg                  int
	MaxDmg                  int
	Def                     int
	MDef                    int
	HitRate                 int
	Evasion                 int
	CritRate                float64
	AttackRange             int32
	AttackSpeedMs           int
	HPRegen                 int
	SPRegen                 int
	Role                    string
	CombatMode              uint8 // 0=Pasivo, 1=Asistir, 2=Defensivo
	CombatTargetHandle      uint16
	LastAttackAt            time.Time
	LastCombatAt            time.Time
	LastOwnerAttackerHandle uint16
	IsDead                  bool
	CorpseDeleteAt          time.Time
	UIDirty                 bool
}

// GetHandle implementa GridEntity para ZonePet.
func (p *ZonePet) GetHandle() uint16 {
	return p.Handle
}

// GetPosition implementa GridEntity para ZonePet.
func (p *ZonePet) GetPosition() (int, int) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return int(p.X), int(p.Y)
}

// GetEntityType implementa GridEntity para ZonePet.
func (p *ZonePet) GetEntityType() GridEntityType {
	return GridEntityPet
}

// GetClient implementa GridEntity para ZonePet.
func (p *ZonePet) GetClient() *network.Client {
	return nil
}

// WriteRegenPet serializa exactamente los 63 bytes oficiales de PROTO_NC_BRIEFINFO_REGENPET_CMD (0x1C1C).
// Layout verificado en docs/Servicios/Zone.md y Fiesta.bin (sub_6491e0 / sub_6492f0):
//   0x00 (2B):  uint16 nHandle
//   0x02 (4B):  uint32 nID (PupID; 0xFFFFFFFF = inválido)
//   0x06 (9B):  SHINE_COORD_TYPE XYDir (int32 X, int32 Y, uint8 Dir)
//   0x0F (16B): char[16] sPetName
//   0x1F (32B): char[32] sAnimationIndex
// Total = 63 bytes.
func WriteRegenPet(pw *protocol.PacketWriter, pet *ZonePet) {
	if pw == nil || pet == nil {
		return
	}
	pet.mu.RLock()
	handle := pet.Handle
	pupID := pet.PupID
	x := pet.X
	y := pet.Y
	dir := pet.Dir
	name := pet.Name
	anim := pet.AnimationIndex
	pet.mu.RUnlock()

	pw.WriteUint16(handle)       // 0x00: 2B
	pw.WriteUint32(pupID)        // 0x02: 4B
	pw.WriteInt32(x)             // 0x06: 4B
	pw.WriteInt32(y)             // 0x0A: 4B
	pw.WriteByte(dir)            // 0x0E: 1B
	pw.WriteString(name, 16)     // 0x0F: 16B
	pw.WriteString(anim, 32)     // 0x1F: 32B
}

// AllocPetHandle asigna un handle único en [PetHandleMin, PetHandleMax) sin colisiones.
func (m *ZoneMap) AllocPetHandle() uint16 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.nextPetHandle < PetHandleMin || m.nextPetHandle >= PetHandleMax {
		m.nextPetHandle = PetHandleMin
	}
	span := int(PetHandleMax - PetHandleMin)
	for i := 0; i < span; i++ {
		cand := m.nextPetHandle
		m.nextPetHandle++
		if m.nextPetHandle >= PetHandleMax {
			m.nextPetHandle = PetHandleMin
		}
		if m.pets == nil || m.pets[cand] == nil {
			return cand
		}
	}
	h := m.nextPetHandle
	m.nextPetHandle++
	if m.nextPetHandle >= PetHandleMax {
		m.nextPetHandle = PetHandleMin
	}
	return h
}

// RegisterPet inserta una ZonePet en el mapa y en la grilla espacial AOI.
func (m *ZoneMap) RegisterPet(pet *ZonePet) {
	if m == nil || pet == nil {
		return
	}
	if pet.Handle == 0 {
		pet.Handle = m.AllocPetHandle()
	}
	m.mu.Lock()
	if m.pets == nil {
		m.pets = make(map[uint16]*ZonePet)
	}
	m.pets[pet.Handle] = pet
	m.mu.Unlock()

	if m.grid != nil {
		m.grid.AddEntity(pet)
	}
}

// UnregisterPet elimina una ZonePet del mapa y de la grilla espacial AOI.
func (m *ZoneMap) UnregisterPet(petHandle uint16) *ZonePet {
	if m == nil || petHandle == 0 {
		return nil
	}
	m.mu.Lock()
	var removed *ZonePet
	if m.pets != nil {
		removed = m.pets[petHandle]
		delete(m.pets, petHandle)
	}
	m.mu.Unlock()

	if m.grid != nil {
		m.grid.RemoveEntity(petHandle)
	}
	return removed
}

// GetPetByHandle devuelve la ZonePet activa por su handle.
func (m *ZoneMap) GetPetByHandle(handle uint16) *ZonePet {
	if m == nil || handle == 0 {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.pets == nil {
		return nil
	}
	return m.pets[handle]
}

// GetPetByMaster devuelve la ZonePet activa cuyo dueño tiene masterHandle.
func (m *ZoneMap) GetPetByMaster(masterHandle uint16) *ZonePet {
	if m == nil || masterHandle == 0 {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, pet := range m.pets {
		if pet != nil && pet.MasterHandle == masterHandle {
			return pet
		}
	}
	return nil
}

// GetActivePets devuelve una copia de todas las ZonePet activas en el mapa.
func (m *ZoneMap) GetActivePets() []*ZonePet {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.pets) == 0 {
		return nil
	}
	out := make([]*ZonePet, 0, len(m.pets))
	for _, pet := range m.pets {
		if pet != nil {
			out = append(out, pet)
		}
	}
	return out
}

const xelionPetOwnerOpCode uint16 = (63 << 10) | 8 // 0xFC08 (S2C)

func buildPetOwnerPacket(pets []*ZonePet) *protocol.PacketWriter {
	if len(pets) == 0 {
		return nil
	}
	count := len(pets)
	if count > BriefInfoPetMaxBatch {
		count = BriefInfoPetMaxBatch
	}
	pw := protocol.NewPacketWriter(xelionPetOwnerOpCode)
	pw.WriteByte(byte(count))
	for i := 0; i < count; i++ {
		pet := pets[i]
		if pet == nil {
			continue
		}
		pet.mu.RLock()
		h := pet.Handle
		owner := pet.MasterName
		pet.mu.RUnlock()
		pw.WriteUint16(h)
		writeFixedStr(pw, owner, 20)
	}
	return pw
}

// BroadcastPetSpawn emite PROTO_NC_BRIEFINFO_REGENPET_CMD (0x1C1C, 63B) y 0xFC08 (tag dueño) a todos los jugadores en AOI.
func (m *ZoneMap) BroadcastPetSpawn(pet *ZonePet) {
	if m == nil || pet == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_REGENPET_CMD)
	WriteRegenPet(pw, pet)
	ownerPkt := buildPetOwnerPacket([]*ZonePet{pet})
	x, y := pet.GetPosition()
	if m.grid != nil {
		m.grid.BroadcastAOI(pw, x, y, 0)
		if ownerPkt != nil {
			m.grid.BroadcastAOI(ownerPkt, x, y, 0)
		}
	} else {
		m.Broadcast(pw, 0)
		if ownerPkt != nil {
			m.Broadcast(ownerPkt, 0)
		}
	}
}

// SendPetList envía un lote de ZonePet a target mediante PROTO_NC_BRIEFINFO_PET_CMD (0x1C1D, 1 + N*63 bytes) y 0xFC08 (tag dueño).
func (m *ZoneMap) SendPetList(target *ZonePlayer, pets []*ZonePet) {
	if target == nil || target.Client == nil || len(pets) == 0 {
		return
	}
	for i := 0; i < len(pets); i += BriefInfoPetMaxBatch {
		end := i + BriefInfoPetMaxBatch
		if end > len(pets) {
			end = len(pets)
		}
		chunk := pets[i:end]
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_PET_CMD)
		pw.WriteByte(byte(len(chunk)))
		for _, pet := range chunk {
			WriteRegenPet(pw, pet)
		}
		_ = target.Client.SendPacket(pw)
		if ownerPkt := buildPetOwnerPacket(chunk); ownerPkt != nil {
			_ = target.Client.SendPacket(ownerPkt)
		}
		for _, pet := range chunk {
			if pet == nil {
				continue
			}
			pet.mu.RLock()
			dead := pet.IsDead
			handle := pet.Handle
			pet.mu.RUnlock()
			if !dead && handle != 0 {
				idlePkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_EVENT_CODE_ACTION_CMD)
				idlePkt.WriteUint16(handle)
				idlePkt.WriteUint32(petEventCodeIdle)
				_ = target.Client.SendPacket(idlePkt)
			}
		}
	}
}

// SendPets envía todas las ZonePet visibles en el AOI de target mediante PROTO_NC_BRIEFINFO_PET_CMD (0x1C1D).
func (m *ZoneMap) SendPets(target *ZonePlayer) {
	if m == nil || target == nil || target.Client == nil || target.Char == nil {
		return
	}
	var petsInAOI []*ZonePet
	if m.grid != nil {
		surrounding := m.grid.GetSurroundingEntities(target.Char.XPos, target.Char.YPos)
		for _, ent := range surrounding {
			if pet, ok := ent.(*ZonePet); ok && pet != nil {
				petsInAOI = append(petsInAOI, pet)
			}
		}
	} else {
		petsInAOI = m.GetActivePets()
	}
	if len(petsInAOI) > 0 {
		m.SendPetList(target, petsInAOI)
	}
}

// BroadcastPetDespawn emite PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E) al AOI de la mascota.
func (m *ZoneMap) BroadcastPetDespawn(petHandle uint16, x, y int32) {
	if m == nil || petHandle == 0 {
		return
	}
	delPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
	delPkt.WriteUint16(petHandle)
	if m.grid != nil {
		m.grid.BroadcastAOI(delPkt, int(x), int(y), 0)
	} else {
		m.Broadcast(delPkt, 0)
	}
}

// CleanupPlayerPetOnLeave limpia la mascota invocada al desconectarse o salir del mapa.
// Si keepSummonAttr es true (LINK_RESUMMON entre mapas), mantiene DuringPetSummon=1 en el ítem.
func (m *ZoneMap) CleanupPlayerPetOnLeave(p *ZonePlayer, keepSummonAttr bool) {
	if m == nil || p == nil {
		return
	}
	pet := p.Pet
	if pet == nil {
		pet = m.GetPetByMaster(p.MapObjectID)
	}
	if pet == nil {
		p.ActivePet = nil
		return
	}

	pet.mu.Lock()
	pet.AIActive = false
	petHandle := pet.Handle
	petRegNum := pet.PetRegNum
	mind := pet.Mind
	stress := pet.Stress
	x, y := pet.X, pet.Y
	itemKey := pet.ItemKey
	pet.mu.Unlock()

	// 1. Persistir tendencia actual (Mind, Stress) en tPetNew
	if m.handler != nil && m.handler.charRepo != nil && petRegNum > 0 {
		_ = m.handler.charRepo.SetPetTendency(int(petRegNum), mind, stress)
	}

	// 2. Limpiar DuringPetSummon en tItemOptions si no es LINK_RESUMMON
	if !keepSummonAttr && m.handler != nil && m.handler.charRepo != nil && itemKey > 0 {
		_ = m.handler.charRepo.SetItemOption(itemKey, iotDuringPetSummon, 0)
	}

	// 3. Desregistrar del mapa/grilla y emitir BRIEFINFODELETE al AOI
	m.UnregisterPet(petHandle)
	m.BroadcastPetDespawn(petHandle, x, y)
	p.Pet = nil
	p.ActivePet = nil
}

// syncLegacyActivePetState sincroniza player.ActivePet con player.Pet para compatibilidad con helpers legacy.
func syncLegacyActivePetState(player *ZonePlayer, pet *ZonePet) {
	if player == nil {
		return
	}
	if pet == nil {
		player.ActivePet = nil
		return
	}
	pet.mu.RLock()
	defer pet.mu.RUnlock()
	player.ActivePet = &ActivePetState{
		Handle:     pet.Handle,
		PetID:      int(pet.PetRegNum),
		ItemKey:    pet.ItemKey,
		PetType:    uint16(pet.PupID),
		Mind:       pet.Mind,
		Hunger:     pet.Mind,
		Stress:     pet.Stress,
		Tendency:   int16(pet.Mind),
		SummonedAt: pet.SummonedAt,
	}
}

// sendPetUseItemFailAck emite PROTO_NC_PET_USE_ITEM_FAIL_ACK (0xD411, 2B: uint16 nError).
func (h *Handler) sendPetUseItemFailAck(client *network.Client, errCode uint16) {
	if client == nil {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_PET_USE_ITEM_FAIL_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// IsPetItemSummoned indica si un ítem ItemClass 36 corresponde a la mascota actualmente invocada.
func (h *Handler) IsPetItemSummoned(player *ZonePlayer, itemKey int64) bool {
	if player == nil || itemKey <= 0 {
		return false
	}
	if player.Pet != nil && player.Pet.ItemKey == itemKey {
		return true
	}
	if h.charRepo != nil {
		if opts, err := h.charRepo.GetItemOptions(itemKey); err == nil && opts[iotDuringPetSummon] != 0 {
			return true
		}
	}
	return false
}

// OnPetItemDestroyed elimina el registro de tPetNew cuando un ítem ItemClass 36 es destruido definitivamente.
func (h *Handler) OnPetItemDestroyed(ownerNo int, itemKey int64) {
	if h == nil || h.charRepo == nil || itemKey <= 0 {
		return
	}
	opts, err := h.charRepo.GetItemOptions(itemKey)
	if err != nil {
		return
	}
	if petRegNo := opts[iotPetRegNo]; petRegNo > 0 {
		_ = h.charRepo.DeletePet(ownerNo, int(petRegNo))
		if h.gameLogDispatcher != nil {
			h.gameLogDispatcher.EnqueueTypeG(6, ownerNo, "", 0, 0, 0, int(petRegNo), itemKey, 0, 0, 0)
		}
	}
}

// UnsummonPlayerPet desinvoca limpiamente la mascota activa de player, persiste (Mind, Stress) en tPetNew,
// actualiza DuringPetSummon en tItemOptions/cliente y emite BRIEFINFODELETE al AOI.
func (h *Handler) UnsummonPlayerPet(player *ZonePlayer, keepSummonAttr bool) bool {
	if h == nil || player == nil || player.Pet == nil {
		return false
	}
	pet := player.Pet
	pet.mu.Lock()
	pet.AIActive = false
	petHandle := pet.Handle
	petRegNum := pet.PetRegNum
	itemKey := pet.ItemKey
	itemSlot := pet.ItemSlot
	mind := pet.Mind
	stress := pet.Stress
	level := pet.Level
	exp := pet.Exp
	curHP := pet.CurHP
	curSP := pet.CurSP
	combatMode := pet.CombatMode
	x, y := pet.X, pet.Y
	pet.mu.Unlock()

	if h.charRepo != nil && petRegNum > 0 {
		_ = h.charRepo.SetPetTendency(int(petRegNum), mind, stress)
		if level < 1 {
			level = 1
		}
		_ = h.charRepo.SavePetCombatState(int(petRegNum), level, exp, curHP, curSP, combatMode)
	}
	if !keepSummonAttr && h.charRepo != nil && itemKey > 0 {
		_ = h.charRepo.SetItemOption(itemKey, iotDuringPetSummon, 0)
		if player.Client != nil && player.Char != nil {
			if srcItem := h.findItemAt(player.Char.ID, 9, int16(itemSlot)); srcItem != nil && srcItem.ItemKey == itemKey {
				h.sendCellChangeFull(player.Client, srcItem.StorageType, srcItem.Storage, srcItem, 0xFFFF)
			}
		}
	}

	mapID := ""
	if player.CurrentMap != nil {
		mapID = player.CurrentMap.MapID
		player.CurrentMap.UnregisterPet(petHandle)
		player.CurrentMap.BroadcastPetDespawn(petHandle, x, y)
	}

	player.Pet = nil
	player.ActivePet = nil
	h.SendPetUISync(player)

	if h.gameLogDispatcher != nil && player.Char != nil {
		h.gameLogDispatcher.EnqueueTypeG(4, player.Char.ID, mapID, player.Char.XPos, player.Char.YPos, 0, int(petRegNum), int64(petHandle), int(mind), int(stress), 0)
	}
	return true
}

// HandleUsePetItem procesa el uso de un ítem ItemClass == 36 (P_Slime 63804, P_Honeying 63805, P_Kebing 63806).
// Modificación intencional de XelionCore: al invocar la cápsula, registra la mascota en tPetNew y consume el ítem del inventario;
// las invocaciones/desinvocaciones posteriores se realizan directamente desde tPetNew (SummonPetByRegNum / UnsummonPlayerPet).
func (h *Handler) HandleUsePetItem(player *ZonePlayer, srcItem *database.Item, info *item.ItemInfo) {
	if h == nil || player == nil || player.Char == nil || srcItem == nil || info == nil {
		return
	}
	// 1. Validaciones previas
	if player.State == 3 || player.ActiveTrade != nil || player.ActiveBooth != nil || h.isPlayerInMiniHouse(player) || player.CurrentMap == nil {
		h.sendPetUseItemFailAck(player.Client, 1)
		return
	}

	var pupMain *PupMainDef
	if h.dataStore != nil && h.dataStore.PupCatalog != nil {
		pupMain = h.dataStore.PupCatalog.MainByItemIDX[strings.ToLower(strings.TrimSpace(info.InxName))]
	}
	if pupMain == nil {
		h.sendPetUseItemFailAck(player.Client, 1)
		return
	}

	// 2. Leer atributos persistidos del ítem (ItemAttributeClass 26B)
	var opts map[int16]int64
	if h.charRepo != nil && srcItem.ItemKey > 0 {
		opts, _ = h.charRepo.GetItemOptions(srcItem.ItemKey)
	}
	iac := NewItemAttributeFromDB(srcItem, opts, h.itemStore)

	// 3. Caso A: Desinvocar si el ítem corresponde a la pet activa
	if player.Pet != nil && (player.Pet.ItemKey == srcItem.ItemKey || iac.DuringPetSummon) {
		h.UnsummonPlayerPet(player, false)
		return
	}
	// Si hay otra mascota invocada, desinvocarla limpiamente antes de invocar la nueva
	if player.Pet != nil {
		h.UnsummonPlayerPet(player, false)
	}

	// 4. Caso B (Primera invocación: PetRegistNumber == 0) vs Caso C (Invocación normal: PetRegistNumber > 0)
	now := time.Now()
	var petRegNum uint32
	var petName string
	var mind, stress uint8
	firstSummon := false

	if iac.PetRegistNumber == 0 {
		firstSummon = true
		mind, stress = h.dataStore.PupCatalog.RollInitialTendency(pupMain.PupIDX)
		petName = h.dataStore.PupCatalog.DefaultViewName(pupMain.PupIDX)
		if petName == "" {
			petName = info.Name
		}
		if len(petName) > 16 {
			petName = petName[:16]
		}
		if h.charRepo != nil {
			createdNo, err := h.charRepo.CreatePet(player.Char.ID, petName, mind, stress)
			if err != nil || createdNo <= 0 {
				h.sendPetUseItemFailAck(player.Client, 2)
				return
			}
			petRegNum = uint32(createdNo)
			_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotPetID, int64(pupMain.PupID))
			_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotPetRegNo, int64(petRegNum))
			_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotDuringPetSummon, 1)
		} else {
			petRegNum = 1
		}
	} else {
		petRegNum = iac.PetRegistNumber
		if h.charRepo != nil {
			pd, err := h.charRepo.GetPetInfo(int(petRegNum))
			if err != nil || pd == nil || (pd.OwnerNo != 0 && pd.OwnerNo != player.Char.ID) {
				h.sendPetUseItemFailAck(player.Client, 2)
				return
			}
			petName = pd.PetName
			mind = pd.Mind
			stress = pd.Stress
			if mind < PupMindMin {
				mind = PupMindMin
			}
			if stress < PupStressMin {
				stress = PupStressMin
			}
			_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotDuringPetSummon, 1)
		} else {
			petName = iac.PetName
			mind, stress = 50, 5
		}
	}

	// Si se invocó desde cápsula ItemClass 36, eliminar el ítem del inventario para no ocupar espacio
	if srcItem.ItemKey > 0 && h.charRepo != nil {
		_ = h.charRepo.UpdatePetMetadata(int(petRegNum), pupMain.PupID, srcItem.ItemID)
		_ = h.charRepo.DeleteItem(srcItem.ItemKey)
		h.sendCellChangeFull(player.Client, srcItem.StorageType, srcItem.Storage, nil, 0xFFFF)
	}
	h.InvalidatePetCache(player)

	// 5. Crear y registrar ZonePet en el mapa con stats calculados
	level := uint16(1)
	var exp uint64
	curHP := 0
	curSP := 0
	combatMode := uint8(1)
	if !firstSummon && h.charRepo != nil {
		if pd, err := h.charRepo.GetPetInfo(int(petRegNum)); err == nil && pd != nil {
			if pd.Level >= 1 {
				level = pd.Level
			}
			exp = pd.Exp
			curHP = pd.CurHP
			curSP = pd.CurSP
			combatMode = pd.CombatMode
		}
	}
	pet := h.buildZonePetEntity(player, petRegNum, pupMain, petName, srcItem.ItemID, mind, stress, level, exp, curHP, curSP, combatMode, firstSummon, now)

	player.Pet = pet
	syncLegacyActivePetState(player, pet)
	player.CurrentMap.RegisterPet(pet)
	player.CurrentMap.BroadcastPetSpawn(pet)
	emitPetEventCode(player.CurrentMap, pet.Handle, pet.X, pet.Y, petEventCodeIdle)
	h.SendPetUISync(player)

	// 6. En primera invocación, enviar S2C PROTO_NC_PET_ASK_NEW_NAME_REQ (0xD405, 7B)
	if firstSummon && player.Client != nil {
		ask := protocol.NewPacketWriter(protocol.PROTO_NC_PET_ASK_NEW_NAME_REQ)
		ask.WriteUint16(pet.Handle) // 0x00: uint16 nPetHandle
		ask.WriteUint32(pet.PupID)  // 0x02: uint32 nPetID (PupID)
		ask.WriteByte(1)            // 0x06: uint8 nFirstSummon
		_ = player.Client.SendPacket(ask)
	}

	if h.gameLogDispatcher != nil {
		actionCode := 5 // summon
		if firstSummon {
			actionCode = 1 // create + first summon
		}
		h.gameLogDispatcher.EnqueueTypeG(actionCode, player.Char.ID, player.CurrentMap.MapID,
			player.Char.XPos, player.Char.YPos, 0, int(petRegNum), int64(pet.Handle), int(mind), int(stress), 0)
	}
}

func (h *Handler) petMaxLevel() int {
	if h != nil && h.dataStore != nil && h.dataStore.CombatStore != nil {
		if m := h.dataStore.CombatStore.MaxLevel(); m > 0 {
			return m
		}
	}
	return 150
}

func (h *Handler) buildZonePetEntity(
	player *ZonePlayer,
	petRegNum uint32,
	pupMain *PupMainDef,
	petName string,
	itemID uint16,
	mind, stress uint8,
	level uint16,
	exp uint64,
	curHP, curSP int,
	combatMode uint8,
	firstSummon bool,
	now time.Time,
) *ZonePet {
	if level < 1 {
		level = 1
	}
	if combatMode > 2 {
		combatMode = 1
	}
	stats := h.dataStore.PetStore.ComputeStats(pupMain.PupIDX, int(level))
	if curHP <= 0 || curHP > stats.MaxHP {
		curHP = stats.MaxHP
	}
	if curSP <= 0 || curSP > stats.MaxSP {
		curSP = stats.MaxSP
	}
	nextExp := h.dataStore.PetStore.NextExpForLevel(int(level), h.petMaxLevel())

	var followHandle uint16
	var followGap int32
	if !firstSummon {
		followHandle = player.MapObjectID
		followGap = 130
	}

	return &ZonePet{
		Handle:             player.CurrentMap.AllocPetHandle(),
		MasterHandle:       player.MapObjectID,
		MasterCharID:       player.Char.ID,
		MasterName:         player.Char.Name,
		PetRegNum:          petRegNum,
		PupID:              pupMain.PupID,
		PupIDX:             pupMain.PupIDX,
		Name:               petName,
		ItemID:             itemID,
		X:                  int32(player.Char.XPos + 70),
		Y:                  int32(player.Char.YPos + 70),
		Dir:                0,
		MoveSpeed:          pupMain.PupSpeed,
		AnimationIndex:     "",
		Mind:               mind,
		Stress:             stress,
		PendingNewName:     firstSummon,
		FirstSummon:        firstSummon,
		FollowTargetHandle: followHandle,
		FollowGap:          followGap,
		FollowStop:         0,
		AIActive:           !firstSummon,
		SummonedAt:     now,
		LastSaveAt:     now,
		Level:          level,
		Exp:            exp,
		NextExp:        nextExp,
		CurHP:          curHP,
		MaxHP:          stats.MaxHP,
		CurSP:          curSP,
		MaxSP:          stats.MaxSP,
		HPChangeOrder:  1,
		MinDmg:         stats.MinDmg,
		MaxDmg:         stats.MaxDmg,
		Def:            stats.Def,
		MDef:           stats.MDef,
		HitRate:        stats.HitRate,
		Evasion:        stats.Evasion,
		CritRate:       stats.CritRate,
		AttackRange:    stats.AttackRange,
		AttackSpeedMs:  stats.AttackSpeedMs,
		HPRegen:        stats.HPRegen,
		SPRegen:        stats.SPRegen,
		Role:           stats.Role,
		CombatMode:     combatMode,
	}
}

// SummonPetByRegNum invoca una mascota registrada en tPetNew directamente desde PetWindow.vue (0xFC07).
func (h *Handler) SummonPetByRegNum(player *ZonePlayer, petRegNum uint32) (bool, string) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil {
		return false, "Estado del servidor no disponible."
	}
	if player.State == 3 || player.ActiveTrade != nil || player.ActiveBooth != nil || h.isPlayerInMiniHouse(player) || player.CurrentMap == nil {
		return false, "No podés invocar mascotas en este estado."
	}
	now := time.Now()
	if !player.PetSummonCooldownUntil.IsZero() && now.Before(player.PetSummonCooldownUntil) {
		rem := int(time.Until(player.PetSummonCooldownUntil).Seconds()) + 1
		return false, "En enfriamiento (" + strconv.Itoa(rem) + "s)."
	}
	pd, err := h.charRepo.GetPetInfo(int(petRegNum))
	if err != nil || pd == nil || (pd.OwnerNo != 0 && pd.OwnerNo != player.Char.ID) {
		return false, "Mascota no encontrada."
	}
	var pupMain *PupMainDef
	if h.dataStore != nil && h.dataStore.PupCatalog != nil {
		pupMain = h.dataStore.PupCatalog.MainByID[pd.PupID]
		if pupMain == nil {
			pupMain = h.dataStore.PupCatalog.MainByID[1]
		}
	}
	if pupMain == nil {
		return false, "Especie de mascota no disponible."
	}

	if player.Pet != nil {
		h.UnsummonPlayerPet(player, false)
	}

	mind, stress := pd.Mind, pd.Stress
	if mind < PupMindMin {
		mind = PupMindMin
	}
	if stress < PupStressMin {
		stress = PupStressMin
	}
	itemID := pd.ItemID
	if itemID == 0 {
		switch pupMain.PupID {
		case 2:
			itemID = 63805
		case 3:
			itemID = 63806
		default:
			itemID = 63804
		}
	}

	// Si estaba muerta (CurHP==0), al reinvocar revive con HP/SP completos.
	pet := h.buildZonePetEntity(player, petRegNum, pupMain, pd.PetName, itemID, mind, stress, pd.Level, pd.Exp, pd.CurHP, pd.CurSP, pd.CombatMode, false, now)
	player.Pet = pet
	player.PetSummonCooldownUntil = now.Add(30 * time.Second)
	syncLegacyActivePetState(player, pet)
	player.CurrentMap.RegisterPet(pet)
	player.CurrentMap.BroadcastPetSpawn(pet)
	emitPetEventCode(player.CurrentMap, pet.Handle, pet.X, pet.Y, petEventCodeIdle)
	h.SendPetUISync(player)

	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueTypeG(5, player.Char.ID, player.CurrentMap.MapID,
			player.Char.XPos, player.Char.YPos, 0, int(petRegNum), int64(pet.Handle), int(mind), int(stress), 0)
	}
	return true, ""
}

// NotifyPetMasterCalled activa MasterCalling cuando el dueño pronuncia el nombre de su mascota en el chat normal.
func (h *Handler) NotifyPetMasterCalled(player *ZonePlayer, chatText string) {
	if player == nil || player.Pet == nil || chatText == "" {
		return
	}
	pet := player.Pet
	pet.mu.RLock()
	petName := strings.TrimSpace(pet.Name)
	pet.mu.RUnlock()
	if petName == "" {
		return
	}
	if strings.Contains(strings.ToLower(chatText), strings.ToLower(petName)) {
		pet.mu.Lock()
		pet.MasterCalling = true
		pet.mu.Unlock()
		if player.CurrentMap != nil {
			player.CurrentMap.ApplyPetFactorCondition(pet, PupFactorCondMasterCall)
			player.CurrentMap.ApplyPetFactorCondition(pet, PupFactorCondStressDecCall)
		}
	}
}

// NotifyPetMasterEmoticon responde a un gesto/emoción del dueño llamando la atención de su mascota.
func (h *Handler) NotifyPetMasterEmoticon(player *ZonePlayer) {
	if player == nil || player.Pet == nil {
		return
	}
	pet := player.Pet
	pet.mu.Lock()
	pet.MasterCalling = true
	pet.mu.Unlock()
	if player.CurrentMap != nil {
		player.CurrentMap.ApplyPetFactorCondition(pet, PupFactorCondStressDecRest)
	}
}
