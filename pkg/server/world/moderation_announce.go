package world

import (
	"log"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// SpamerReportConfig contiene los parámetros oficiales de data/SpamerReport.shn.
type SpamerReportConfig struct {
	SRTerm    uint32 // ventana de conteo de reportes en segundos (SR_Term=3600)
	SRNumber  uint16 // cantidad de reportes únicos para disparar sanción (SR_Number=5)
	SRMessage string // mensaje oficial de aviso (SR_Message)
}

// GetSpamerReportConfig lee SR_Term, SR_Number y SR_Message desde WorldDataStore.SpamerReport.
func (h *Handler) GetSpamerReportConfig() SpamerReportConfig {
	cfg := SpamerReportConfig{
		SRTerm:    3600,
		SRNumber:  5,
		SRMessage: "Gold spammer has been reported",
	}
	if h == nil || h.dataStore == nil || h.dataStore.SpamerReport == nil || len(h.dataStore.SpamerReport.Rows) == 0 {
		return cfg
	}
	r := h.dataStore.SpamerReport.Rows[0]
	if term := r.GetUint32("SR_Term"); term > 0 {
		cfg.SRTerm = term
	}
	if num := r.GetUint16("SR_Number"); num > 0 {
		cfg.SRNumber = num
	}
	if msg := strings.TrimSpace(r.GetString("SR_Message")); msg != "" {
		cfg.SRMessage = msg
	}
	return cfg
}

type spamReportRecord struct {
	reporterAccID int
	reportedAt    time.Time
}

type chatRestrictEntry struct {
	CharName  string
	IsGM      bool
	IsDeleted bool
}

type worldModerationState struct {
	mu            sync.Mutex
	spamReports   map[int][]spamReportRecord            // targetCharID -> reportes recientes
	spamBlockedTo map[int]time.Time                     // charID -> bloqueado hasta
	chatRestricts map[int]map[string]*chatRestrictEntry // accountID -> lower(blockedCharName) -> entry
}

func newWorldModerationState() *worldModerationState {
	return &worldModerationState{
		spamReports:   make(map[int][]spamReportRecord),
		spamBlockedTo: make(map[int]time.Time),
		chatRestricts: make(map[int]map[string]*chatRestrictEntry),
	}
}

func (h *Handler) mod() *worldModerationState {
	h.mu.Lock()
	if h.modState == nil {
		h.modState = newWorldModerationState()
	}
	st := h.modState
	h.mu.Unlock()
	return st
}

func (h *Handler) getGameLogDispatcher() *database.GameLogDispatcher {
	h.mu.Lock()
	d := h.gameLogDispatcher
	h.mu.Unlock()
	return d
}

// recordSpammerReport registra un reporte anti-spam contra targetCharID usando SpamerReport.shn (SR_Term, SR_Number).
// Retorna (triggered=true, uniqueCount) si se alcanzó el umbral SR_Number en la ventana SR_Term.
func (h *Handler) recordSpammerReport(reporterAccID, targetCharID int, now time.Time) (bool, int, SpamerReportConfig) {
	cfg := h.GetSpamerReportConfig()
	st := h.mod()
	window := time.Duration(cfg.SRTerm) * time.Second

	st.mu.Lock()
	defer st.mu.Unlock()

	recs := st.spamReports[targetCharID]
	kept := recs[:0]
	alreadyReported := false
	for _, r := range recs {
		if now.Sub(r.reportedAt) <= window {
			kept = append(kept, r)
			if r.reporterAccID == reporterAccID {
				alreadyReported = true
			}
		}
	}
	if !alreadyReported {
		kept = append(kept, spamReportRecord{reporterAccID: reporterAccID, reportedAt: now})
	}
	st.spamReports[targetCharID] = kept

	count := len(kept)
	if count >= int(cfg.SRNumber) {
		st.spamReports[targetCharID] = nil
		st.spamBlockedTo[targetCharID] = now.Add(600 * time.Second)
		return true, count, cfg
	}
	return false, count, cfg
}

func (h *Handler) setWorldSpamBlocked(charID int, seconds int) {
	if charID <= 0 || seconds <= 0 {
		return
	}
	st := h.mod()
	st.mu.Lock()
	st.spamBlockedTo[charID] = time.Now().Add(time.Duration(seconds) * time.Second)
	st.mu.Unlock()
}

func (h *Handler) isWorldSpamBlocked(charID int) bool {
	if charID <= 0 {
		return false
	}
	st := h.mod()
	st.mu.Lock()
	exp, ok := st.spamBlockedTo[charID]
	if ok && time.Now().After(exp) {
		delete(st.spamBlockedTo, charID)
		ok = false
	}
	st.mu.Unlock()
	return ok
}

func (h *Handler) addChatRestrictCache(accountID int, charName string, isGM, isDeleted bool) {
	key := strings.ToLower(strings.TrimSpace(charName))
	if accountID <= 0 || key == "" {
		return
	}
	st := h.mod()
	st.mu.Lock()
	if st.chatRestricts[accountID] == nil {
		st.chatRestricts[accountID] = make(map[string]*chatRestrictEntry)
	}
	st.chatRestricts[accountID][key] = &chatRestrictEntry{
		CharName:  strings.TrimSpace(charName),
		IsGM:      isGM,
		IsDeleted: isDeleted,
	}
	st.mu.Unlock()
}

func (h *Handler) delChatRestrictCache(accountID int, charName string) {
	key := strings.ToLower(strings.TrimSpace(charName))
	if accountID <= 0 || key == "" {
		return
	}
	st := h.mod()
	st.mu.Lock()
	if m := st.chatRestricts[accountID]; m != nil {
		delete(m, key)
	}
	st.mu.Unlock()
}

func (h *Handler) delAllChatRestrictCache(accountID int) {
	if accountID <= 0 {
		return
	}
	st := h.mod()
	st.mu.Lock()
	delete(st.chatRestricts, accountID)
	st.mu.Unlock()
}

// isChatRestricted verifica si receiverAccountID tiene bloqueado a senderCharName en su lista NC_CHAT_RESTRICT.
func (h *Handler) isChatRestricted(receiverAccountID int, senderCharName string) bool {
	key := strings.ToLower(strings.TrimSpace(senderCharName))
	if receiverAccountID <= 0 || key == "" {
		return false
	}
	st := h.mod()
	st.mu.Lock()
	m := st.chatRestricts[receiverAccountID]
	_, blocked := m[key]
	st.mu.Unlock()
	return blocked
}

// SendChatRestrictList envía PROTO_NC_CHAT_RESTRICT_LIST_CMD (0xA802) al cliente:
// uint16 nChatRestrictListCnt + cnt * PROTO_CHAT_RESTRICT_INFO (sCharID[20], bIsGM[1], bIsDeleted[1]).
func (h *Handler) SendChatRestrictList(client *network.Client) {
	if client == nil || client.AccountID <= 0 {
		return
	}
	st := h.mod()
	st.mu.Lock()
	m := st.chatRestricts[client.AccountID]
	entries := make([]chatRestrictEntry, 0, len(m))
	for _, e := range m {
		if e != nil {
			entries = append(entries, *e)
		}
	}
	st.mu.Unlock()

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_CHAT_RESTRICT_LIST_CMD)
	pw.WriteUint16(uint16(len(entries)))
	for _, e := range entries {
		pw.WriteString(e.CharName, 20)
		if e.IsGM {
			pw.WriteByte(1)
		} else {
			pw.WriteByte(0)
		}
		if e.IsDeleted {
			pw.WriteByte(1)
		} else {
			pw.WriteByte(0)
		}
	}
	_ = client.SendPacket(pw)
}

// BroadcastSystemAnnounce envía PROTO_NC_ANNOUNCE_W2C_CMD (0x6402) a todos los clientes conectados a WorldService.
func (h *Handler) BroadcastSystemAnnounce(announceType byte, msg string) {
	if msg == "" {
		return
	}
	msgBytes := []byte(msg)
	if len(msgBytes) > 250 {
		msgBytes = msgBytes[:250]
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ANNOUNCE_W2C_CMD)
	pw.WriteByte(announceType)
	pw.WriteByte(byte(len(msgBytes) + 1))
	pw.WriteBytes(msgBytes)
	pw.WriteByte(0)

	h.mu.Lock()
	clients := make([]*network.Client, 0, len(h.activeClients))
	for _, c := range h.activeClients {
		if c != nil {
			clients = append(clients, c)
		}
	}
	h.mu.Unlock()
	for _, c := range clients {
		_ = c.SendPacket(pw)
	}
}

// sendPrisonOKCmd envía PROTO_NC_PRISON_OK_CMD (0x7C03, 82B exactos en PDB: nMinute[2], sReason[16], sRemark[64]).
func (h *Handler) sendPrisonOKCmd(target *network.Client, minutes uint16, reason, remark string) {
	if target == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_PRISON_OK_CMD)
	pw.WriteUint16(minutes)
	pw.WriteString(reason, 16)
	pw.WriteString(remark, 64)
	_ = target.SendPacket(pw)
}

// handlePrisonGiveUp procesa PROTO_NC_PRISON_GIVE_UP_REQ (0x7C15): cancela la solicitud de salida anticipada.
func (h *Handler) handlePrisonGiveUp(client *network.Client, _ *protocol.Packet) {
	if client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_PRISON_UNDOING_CMD)
	_ = client.SendPacket(pw)
}

// handlePrisonAdd procesa PROTO_NC_PRISON_ADD_REQ (0x7C17) validando estrictamente que el remitente sea GM.
func (h *Handler) handlePrisonAdd(client *network.Client, pkt *protocol.Packet) {
	h.handlePrisonSendIn(client, pkt)
}

func (h *Handler) logModerationAction(logType, actorCharID, targetCharID, targetID, int1, int2 int) {
	if d := h.getGameLogDispatcher(); d != nil {
		d.EnqueueTypeL(logType, actorCharID, targetCharID, targetID, 0, int1, int2, 0, 0)
	}
}

func (h *Handler) logGuildAction(logType, actorCharID, targetCharID, guildID, int1 int) {
	if d := h.getGameLogDispatcher(); d != nil {
		d.EnqueueTypeA(logType, actorCharID, targetCharID, guildID, 0, int1, 0, 0)
	} else {
		log.Printf("[World][GameLog] TypeA event=%d char=%d guild=%d", logType, actorCharID, guildID)
	}
}
