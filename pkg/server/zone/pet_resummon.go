package zone

import (
	"encoding/binary"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// PetLinkResummonWireSize es el tamaño oficial de 23 bytes para 0x4033 y 0xD412.
const PetLinkResummonWireSize = 23

// PetLinkResummonState replica byte-a-byte PROTO_NC_CHARSAVE_2WLDMAN_PET_LINK_RESUMMON_CMD (0x4033)
// y PROTO_NC_PET_LINK_RESUMMON_CMD (0xD412).
type PetLinkResummonState struct {
	CharNo       uint32 // 0x00: uint32 nCharNo
	DoResummon   uint8  // 0x04: uint8  bDoResummon
	ResummonCode uint64 // 0x05: uint64 xResummonCode
	SummonSlot   uint16 // 0x0D: uint16 nSummonSlot
	ID           uint32 // 0x0F: uint32 nId (PupID)
	RegNum       uint32 // 0x13: uint32 nRegNum (nPetNo)
}

// EncodePetLinkResummon23 serializa 23 bytes exactos de 0x4033 / 0xD412.
func EncodePetLinkResummon23(st *PetLinkResummonState) []byte {
	buf := make([]byte, PetLinkResummonWireSize)
	if st == nil {
		return buf
	}
	binary.LittleEndian.PutUint32(buf[0x00:0x04], st.CharNo)
	buf[0x04] = st.DoResummon
	binary.LittleEndian.PutUint64(buf[0x05:0x0D], st.ResummonCode)
	binary.LittleEndian.PutUint16(buf[0x0D:0x0F], st.SummonSlot)
	binary.LittleEndian.PutUint32(buf[0x0F:0x13], st.ID)
	binary.LittleEndian.PutUint32(buf[0x13:0x17], st.RegNum)
	return buf
}

// DecodePetLinkResummon23 deserializa 23 bytes exactos de 0x4033 / 0xD412.
func DecodePetLinkResummon23(buf []byte) (*PetLinkResummonState, bool) {
	if len(buf) < PetLinkResummonWireSize {
		return nil, false
	}
	return &PetLinkResummonState{
		CharNo:       binary.LittleEndian.Uint32(buf[0x00:0x04]),
		DoResummon:   buf[0x04],
		ResummonCode: binary.LittleEndian.Uint64(buf[0x05:0x0D]),
		SummonSlot:   binary.LittleEndian.Uint16(buf[0x0D:0x0F]),
		ID:           binary.LittleEndian.Uint32(buf[0x0F:0x13]),
		RegNum:       binary.LittleEndian.Uint32(buf[0x13:0x17]),
	}, true
}

// StorePendingPetResummon registra un estado pendiente de LINK_RESUMMON (local o recibido por S2S 0xD412).
func (h *Handler) StorePendingPetResummon(st *PetLinkResummonState) {
	if h == nil || st == nil || st.CharNo == 0 {
		return
	}
	h.petResummonMu.Lock()
	if h.pendingPetResummon == nil {
		h.pendingPetResummon = make(map[uint32]*PetLinkResummonState)
	}
	if st.DoResummon != 0 {
		cp := *st
		h.pendingPetResummon[st.CharNo] = &cp
	} else {
		delete(h.pendingPetResummon, st.CharNo)
	}
	h.petResummonMu.Unlock()
}

// PreparePetLinkResummon guarda el estado de la mascota activa antes de abandonar un mapa por portal/link.
// Mantiene DuringPetSummon=1 en tItemOptions y marca player.PetLinkTransfer=true para que RemovePlayer no lo limpie.
func (h *Handler) PreparePetLinkResummon(player *ZonePlayer) *PetLinkResummonState {
	if h == nil || player == nil || player.Char == nil || player.Pet == nil {
		return nil
	}
	pet := player.Pet
	pet.mu.RLock()
	st := &PetLinkResummonState{
		CharNo:       uint32(player.Char.ID),
		DoResummon:   1,
		ResummonCode: uint64(time.Now().UnixNano()),
		SummonSlot:   pet.ItemSlot,
		ID:           pet.PupID,
		RegNum:       pet.PetRegNum,
	}
	mind := pet.Mind
	stress := pet.Stress
	pet.mu.RUnlock()

	if h.charRepo != nil && st.RegNum > 0 {
		_ = h.charRepo.SetPetTendency(int(st.RegNum), mind, stress)
	}
	player.PetLinkTransfer = true
	h.StorePendingPetResummon(st)

	// Emitir S2S wms_NC_PET_LINK_RESUMMON_CMD si hay coordinador S2S/WMS conectado
	h.PublishOutboundWMS("wms_NC_PET_LINK_RESUMMON_CMD", map[string]interface{}{
		"nCharNo":       st.CharNo,
		"bDoResummon":   st.DoResummon,
		"xResummonCode": st.ResummonCode,
		"nSummonSlot":   st.SummonSlot,
		"nId":           st.ID,
		"nRegNum":       st.RegNum,
	})
	return st
}

// TryPetLinkResummonOnMapLogin re-invoca automáticamente la mascota al completar MAP_LOGIN_COMPLETE
// en el mapa destino (sin enviar S2C 0xD405), validando que el ítem en nSummonSlot sigue presente.
func (h *Handler) TryPetLinkResummonOnMapLogin(player *ZonePlayer) bool {
	if h == nil || player == nil || player.Char == nil || player.CurrentMap == nil {
		return false
	}
	player.PetLinkTransfer = false

	h.petResummonMu.Lock()
	var st *PetLinkResummonState
	if h.pendingPetResummon != nil {
		st = h.pendingPetResummon[uint32(player.Char.ID)]
		delete(h.pendingPetResummon, uint32(player.Char.ID))
	}
	h.petResummonMu.Unlock()

	if st == nil || st.DoResummon == 0 || st.RegNum == 0 {
		return false
	}
	if player.Pet != nil {
		return true
	}

	// Validar ítem en nSummonSlot (box 9)
	srcItem := h.findItemAt(player.Char.ID, 9, int16(st.SummonSlot))
	if srcItem == nil {
		return false
	}
	var opts map[int16]int64
	if h.charRepo != nil {
		opts, _ = h.charRepo.GetItemOptions(srcItem.ItemKey)
	}
	if uint32(opts[iotPetRegNo]) != st.RegNum {
		if h.charRepo != nil {
			_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotDuringPetSummon, 0)
		}
		return false
	}

	// Cargar datos persistidos de tPetNew
	petName := ""
	mind, stress := uint8(50), uint8(5)
	if h.charRepo != nil {
		pd, err := h.charRepo.GetPetInfo(int(st.RegNum))
		if err != nil || pd == nil || (pd.OwnerNo != 0 && pd.OwnerNo != player.Char.ID) {
			_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotDuringPetSummon, 0)
			return false
		}
		petName = pd.PetName
		mind = pd.Mind
		stress = pd.Stress
		_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotDuringPetSummon, 1)
	}

	pupIDX := ""
	pupSpeed := uint16(130)
	if h.dataStore != nil && h.dataStore.PupCatalog != nil {
		if def := h.dataStore.PupCatalog.MainByID[st.ID]; def != nil {
			pupIDX = def.PupIDX
			pupSpeed = def.PupSpeed
		} else if h.itemStore != nil {
			if info, ok := h.itemStore.GetItemInfo(srcItem.ItemID); ok && info != nil {
				if def := h.dataStore.PupCatalog.MainByItemIDX[strings.ToLower(info.InxName)]; def != nil {
					st.ID = def.PupID
					pupIDX = def.PupIDX
					pupSpeed = def.PupSpeed
				}
			}
		}
	}

	now := time.Now()
	pet := &ZonePet{
		Handle:         player.CurrentMap.AllocPetHandle(),
		MasterHandle:   player.MapObjectID,
		MasterCharID:   player.Char.ID,
		PetRegNum:      st.RegNum,
		PupID:          st.ID,
		PupIDX:         pupIDX,
		Name:           petName,
		ItemSlot:       st.SummonSlot,
		ItemKey:        srcItem.ItemKey,
		ItemID:         srcItem.ItemID,
		X:              int32(player.Char.XPos + 25),
		Y:              int32(player.Char.YPos + 25),
		Dir:            0,
		MoveSpeed:      pupSpeed,
		AnimationIndex: "",
		Mind:           mind,
		Stress:         stress,
		PendingNewName: false,
		FirstSummon:    false,
		AIActive:       true,
		SummonedAt:     now,
		LastSaveAt:     now,
	}

	player.Pet = pet
	syncLegacyActivePetState(player, pet)
	player.CurrentMap.RegisterPet(pet)
	player.CurrentMap.BroadcastPetSpawn(pet)

	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueTypeG(5, player.Char.ID, player.CurrentMap.MapID,
			player.Char.XPos, player.Char.YPos, 0, int(st.RegNum), int64(pet.Handle), int(mind), int(stress), 0)
	}
	return true
}

// Guard para uso de protocol package si se expanden paquetes directos.
var _ = protocol.PROTO_NC_PET_LINK_RESUMMON_CMD
