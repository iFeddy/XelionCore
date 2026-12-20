package world

import (
	"encoding/binary"
)

// PetLinkResummonWireSize es el tamaño exacto (23B) de PROTO_NC_CHARSAVE_2WLDMAN_PET_LINK_RESUMMON_CMD (0x4033)
// y PROTO_NC_PET_LINK_RESUMMON_CMD (0xD412) en docs/Servicios/WorldManager.md y Zone.md.
const PetLinkResummonWireSize = 23

// PetLinkResummonState modela la estructura oficial de 23 bytes para re-invocar una mascota tras cruzar un portal.
type PetLinkResummonState struct {
	CharNo       uint32 // 0x00: uint32 nCharNo
	DoResummon   uint8  // 0x04: uint8  bDoResummon
	ResummonCode uint64 // 0x05: uint64 xResummonCode
	SummonSlot   uint16 // 0x0D: uint16 nSummonSlot
	ID           uint32 // 0x0F: uint32 nId (PupID)
	RegNum       uint32 // 0x13: uint32 nRegNum (nPetNo en tPetNew)
}

// EncodePetLinkResummon serializa exactamente los 23 bytes oficiales de 0x4033 / 0xD412.
func EncodePetLinkResummon(st *PetLinkResummonState) []byte {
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

// DecodePetLinkResummon deserializa los 23 bytes oficiales de 0x4033 / 0xD412.
func DecodePetLinkResummon(buf []byte) (*PetLinkResummonState, bool) {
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

// HandleCharSavePetLinkResummon procesa PROTO_NC_CHARSAVE_2WLDMAN_PET_LINK_RESUMMON_CMD (0x4033)
// almacenando el estado pendiente y reenviando wms_NC_PET_LINK_RESUMMON_CMD (0xD412) a los nodos Zone.
func (h *Handler) HandleCharSavePetLinkResummon(st *PetLinkResummonState) {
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

	h.BroadcastToZones("wms_NC_PET_LINK_RESUMMON_CMD", map[string]interface{}{
		"nCharNo":       st.CharNo,
		"bDoResummon":   st.DoResummon,
		"xResummonCode": st.ResummonCode,
		"nSummonSlot":   st.SummonSlot,
		"nId":           st.ID,
		"nRegNum":       st.RegNum,
	})
}

// ConsumePendingPetResummon recupera y elimina el estado de resummon pendiente para nCharNo.
func (h *Handler) ConsumePendingPetResummon(charNo uint32) *PetLinkResummonState {
	if h == nil || charNo == 0 {
		return nil
	}
	h.petResummonMu.Lock()
	defer h.petResummonMu.Unlock()
	if h.pendingPetResummon == nil {
		return nil
	}
	st := h.pendingPetResummon[charNo]
	delete(h.pendingPetResummon, charNo)
	return st
}
