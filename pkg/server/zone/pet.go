package zone

import (
	"sync"
	"time"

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

// BroadcastPetSpawn emite PROTO_NC_BRIEFINFO_REGENPET_CMD (0x1C1C, 63B) a todos los jugadores en AOI (incluyendo al dueño).
func (m *ZoneMap) BroadcastPetSpawn(pet *ZonePet) {
	if m == nil || pet == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_REGENPET_CMD)
	WriteRegenPet(pw, pet)
	x, y := pet.GetPosition()
	if m.grid != nil {
		m.grid.BroadcastAOI(pw, x, y, 0)
	} else {
		m.Broadcast(pw, 0)
	}
}

// SendPetList envía un lote de ZonePet a target mediante PROTO_NC_BRIEFINFO_PET_CMD (0x1C1D, 1 + N*63 bytes).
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
