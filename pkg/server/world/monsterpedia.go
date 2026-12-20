package world

import (
	"encoding/json"
	"log"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Opcodes custom reservados de XelionCore (dept 63) para Monstruopedia:
//   - 0xFC04 (C2S): solicitado por bridge_packets.c cuando la UI pide monsterpedia:requestSync
//   - 0xFC03 (S2C): interceptado y consumido por bridge_packets.c antes del dispatcher nativo
const (
	xelionMonsterpediaSyncOpCode uint16 = (63 << 10) | 3 // 0xFC03 (S2C)
	xelionMonsterpediaReqOpCode  uint16 = (63 << 10) | 4 // 0xFC04 (C2S)
)

type monsterpediaSyncPayload struct {
	Seen []database.MonsterpediaEntry `json:"seen"`
}

func (h *Handler) getMonsterpediaRepo() database.MonsterpediaRepository {
	if mr, ok := h.charRepo.(database.MonsterpediaRepository); ok {
		return mr
	}
	return nil
}

// handleMonsterpediaSync consulta tMonsterpedia por cuenta (usp_Monsterpedia_GetByUser)
// y devuelve el JSON a la UI Ultralight vía 0xFC03.
func (h *Handler) handleMonsterpediaSync(client *network.Client) {
	if client == nil || !client.IsAuthenticated || client.AccountID <= 0 {
		return
	}

	seen := make([]database.MonsterpediaEntry, 0)
	if repo := h.getMonsterpediaRepo(); repo != nil {
		entries, err := repo.GetMonsterpediaByUser(client.AccountID)
		if err != nil {
			log.Printf("[World][%s] Error loading monsterpedia for account %d: %v",
				client.RemoteAddr(), client.AccountID, err)
		} else {
			seen = entries
		}
	}
	database.EnrichMonsterpediaEntries(seen)

	payload, err := json.Marshal(monsterpediaSyncPayload{Seen: seen})
	if err != nil {
		log.Printf("[World][%s] Error marshaling monsterpedia sync: %v", client.RemoteAddr(), err)
		return
	}

	pw := protocol.NewPacketWriter(xelionMonsterpediaSyncOpCode)
	pw.WriteBytes(payload)
	_ = client.SendPacket(pw)
}
