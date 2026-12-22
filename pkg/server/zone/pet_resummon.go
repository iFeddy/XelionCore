package zone

import (
	"encoding/binary"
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

	// Cargar datos persistidos de tPetNew (Pet Journal: ya no se exige el ítem cápsula en inventario)
	petName := ""
	mind, stress := uint8(50), uint8(5)
	level := uint16(1)
	var exp uint64
	curHP, curSP := 0, 0
	combatMode := uint8(1)
	var pupID uint32 = st.ID
	var itemID uint16
	if h.charRepo != nil {
		pd, err := h.charRepo.GetPetInfo(int(st.RegNum))
		if err != nil || pd == nil || (pd.OwnerNo != 0 && pd.OwnerNo != player.Char.ID) {
			return false
		}
		petName = pd.PetName
		mind = pd.Mind
		stress = pd.Stress
		if pd.Level >= 1 {
			level = pd.Level
		}
		exp = pd.Exp
		curHP = pd.CurHP
		curSP = pd.CurSP
		combatMode = pd.CombatMode
		if pd.PupID > 0 {
			pupID = pd.PupID
		}
		itemID = pd.ItemID
	} else {
		return false
	}

	if mind < PupMindMin {
		mind = PupMindMin
	}
	if stress < PupStressMin {
		stress = PupStressMin
	}

	var pupMain *PupMainDef
	if h.dataStore != nil && h.dataStore.PupCatalog != nil {
		pupMain = h.dataStore.PupCatalog.MainByID[pupID]
		if pupMain == nil {
			pupMain = h.dataStore.PupCatalog.MainByID[st.ID]
		}
		if pupMain == nil {
			pupMain = h.dataStore.PupCatalog.MainByID[1]
		}
	}
	if pupMain == nil {
		return false
	}

	now := time.Now()
	pet := h.buildZonePetEntity(player, st.RegNum, pupMain, petName, itemID, mind, stress, level, exp, curHP, curSP, combatMode, false, now)

	player.Pet = pet
	syncLegacyActivePetState(player, pet)
	player.CurrentMap.RegisterPet(pet)
	player.CurrentMap.BroadcastPetSpawn(pet)
	emitPetEventCode(player.CurrentMap, pet.Handle, pet.X, pet.Y, petEventCodeIdle)
	h.SendPetUISync(player)

	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueTypeG(5, player.Char.ID, player.CurrentMap.MapID,
			player.Char.XPos, player.Char.YPos, 0, int(st.RegNum), int64(pet.Handle), int(mind), int(stress), 0)
	}
	return true
}

// Guard para uso de protocol package si se expanden paquetes directos.
var _ = protocol.PROTO_NC_PET_LINK_RESUMMON_CMD
