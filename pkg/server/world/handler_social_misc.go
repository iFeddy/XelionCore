package world

import (
	"log"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// ============================================================================
// DEPARTAMENTO 2: MISC, SEGURIDAD, URLS, APEX, SPAM
// ============================================================================

func (h *Handler) handleClientDebug(client *network.Client, pkt *protocol.Packet) {
	msgBytes, _ := pkt.Reader.ReadBytes(pkt.Reader.Remaining())
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_CLIENT_DEBUG_MSG_CMD)
	resp.WriteUint16(uint16(client.CharacterID)) // wldmanhandle
	resp.WriteUint16(uint16(len(msgBytes)))    // msg_size
	if len(msgBytes) > 0 {
		resp.WriteBytes(msgBytes)
	}
	_ = client.SendPacket(resp)
}

func (h *Handler) handleHeartbeat(client *network.Client, pkt *protocol.Packet) {
	_ = client.SendPacket(protocol.New_PROTO_NC_MISC_HEARTBEAT_ACK())
}

func (h *Handler) handlePing(client *network.Client, pkt *protocol.Packet) {
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_PINGTEST_TOOL_WM_CLIENT_ZONE_DB)
	resp.Fill(130, 0)
	_ = client.SendPacket(resp)
}

func (h *Handler) handleWebKey(client *network.Client, pkt *protocol.Packet) {
	var key string
	if h.accountRepo != nil {
		k, err := h.accountRepo.GetOrIssueWebKey(client.AccountID, "")
		if err == nil {
			key = k
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_WEB_KEY_ACK)
	resp.WriteUint16(0) // Error (2B)
	var keyBuf [32]byte
	copy(keyBuf[:], key)
	resp.WriteBytes(keyBuf[:]) // WebKey (32B)
	_ = client.SendPacket(resp)
}

func (h *Handler) handleItemShopURL(client *network.Client, pkt *protocol.Packet) {
	shopURL := "https://xelion.online/itemshop"
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_ITEMSHOP_URL_ACK)
	resp.WriteUint16(0)                   // nError (2B)
	resp.WriteUint16(uint16(len(shopURL))) // nLen (2B)
	resp.WriteBytes([]byte(shopURL))
	_ = client.SendPacket(resp)
}

func (h *Handler) handleApexServerData(client *network.Client, pkt *protocol.Packet) {
	log.Printf("[World][%s] Received Apex anticheat data len=%d", client.RemoteAddr(), pkt.Reader.Remaining())
}

func (h *Handler) handleCSReq(client *network.Client, pkt *protocol.Packet) {
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_CS_ACK)
	resp.WriteUint16(0)
	_ = client.SendPacket(resp)
}

func (h *Handler) handleCSAck(client *network.Client, pkt *protocol.Packet) {
	// CS Ack processed
}

func (h *Handler) handleUseCenBilling(client *network.Client, pkt *protocol.Packet) {
	// Use cen billing processed
}

func (h *Handler) handleXtrapData(client *network.Client, pkt *protocol.Packet) {
	// X-Trap data telemetry processed
}

func (h *Handler) handleHackScan(client *network.Client, pkt *protocol.Packet) {
	hackType, _ := pkt.Reader.ReadInt16()
	desc, _ := pkt.Reader.ReadString(pkt.Reader.Remaining())
	if h.logRepo != nil {
		_ = h.logRepo.AddHackScanLogFull(client.AccountID, h.worldID, client.CharacterID, hackType, client.RemoteIP(), client.Username, desc)
	}
	log.Printf("[World][%s] HackScan logged: type=%d, desc=%s", client.RemoteAddr(), hackType, desc)
}

func (h *Handler) handleClientLoadingBug(client *network.Client, pkt *protocol.Packet) {
	mapName, _ := pkt.Reader.ReadString(16)
	failType, _ := pkt.Reader.ReadInt16()
	failCnt, _ := pkt.Reader.ReadInt16()
	if h.charRepo != nil {
		_ = h.charRepo.SetClientLoadingBug(client.CharacterID, strings.TrimRight(mapName, "\x00"), failType, failCnt)
	}
	log.Printf("[World][%s] Client loading bug detected on map %s (failType=%d, failCnt=%d)", client.RemoteAddr(), mapName, failType, failCnt)
}

// handleSpammerReport procesa PROTO_NC_MISC_SPAMMER_REPORT_REQ (20 bytes: Name5 sSpammerName).
// Usa SpamerReport.shn (SR_Term, SR_Number, SR_Message) para contar reportes únicos antes de sancionar.
func (h *Handler) handleSpammerReport(client *network.Client, pkt *protocol.Packet) {
	var targetCharID int
	if pkt.Reader.Remaining() >= 20 {
		spammerName, _ := pkt.Reader.ReadString(20)
		if h.charRepo != nil {
			if ch, err := h.charRepo.GetCharacterByName(strings.TrimSpace(spammerName)); err == nil && ch != nil {
				targetCharID = ch.ID
			}
		}
	} else if pkt.Reader.Remaining() >= 12 {
		id, _ := pkt.Reader.ReadUint32()
		_, _ = pkt.Reader.ReadInt32()
		_, _ = pkt.Reader.ReadInt32()
		targetCharID = int(id)
	}

	var errCode uint16
	if targetCharID <= 0 {
		errCode = 1
	} else {
		triggered, cnt, cfg := h.recordSpammerReport(client.AccountID, targetCharID, time.Now())
		if triggered {
			if h.charRepo != nil {
				_ = h.charRepo.SetSpamBlockTime(targetCharID, 600, 0)
			}
			h.logModerationAction(102, client.CharacterID, targetCharID, 0, cnt, int(cfg.SRTerm))
			log.Printf("[World][AntiSpam] %s (targetCharID=%d, reports=%d/%d in %ds)",
				cfg.SRMessage, targetCharID, cnt, cfg.SRNumber, cfg.SRTerm)
		}
	}

	resp := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_SPAMMER_REPORT_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

func (h *Handler) handleSpamFilterSet(client *network.Client, pkt *protocol.Packet) {
	spread, _ := pkt.Reader.ReadByte()
	block, _ := pkt.Reader.ReadByte()
	rate, _ := pkt.Reader.ReadByte()
	if h.charRepo != nil {
		_ = h.charRepo.SetSpamFilter(client.AccountID, spread, block, rate)
	}
}

func (h *Handler) findOnlineClientByCharName(charName string) *network.Client {
	targetKey := strings.ToLower(strings.TrimSpace(strings.TrimRight(charName, "\x00")))
	if targetKey == "" {
		return nil
	}
	h.mu.Lock()
	var found *network.Client
	for _, c := range h.activeClients {
		if strings.ToLower(strings.TrimSpace(c.CharName)) == targetKey {
			found = c
			break
		}
	}
	h.mu.Unlock()
	if found != nil {
		return found
	}
	if h.partyMgr != nil {
		h.partyMgr.mu.RLock()
		if mem, ok := h.partyMgr.onlineChars[targetKey]; ok && mem.Client != nil {
			found = mem.Client
		}
		h.partyMgr.mu.RUnlock()
	}
	return found
}

func (h *Handler) handleChatBan(client *network.Client, pkt *protocol.Packet) {
	var spammerName string
	var targetCharID int
	duration := 600
	if pkt.Reader.Remaining() >= 20 {
		spammerName, _ = pkt.Reader.ReadString(20)
		if h.charRepo != nil {
			if ch, err := h.charRepo.GetCharacterByName(strings.TrimSpace(spammerName)); err == nil && ch != nil {
				targetCharID = ch.ID
			}
		}
	} else {
		id, _ := pkt.Reader.ReadUint32()
		dur, _ := pkt.Reader.ReadInt32()
		targetCharID = int(id)
		if dur > 0 {
			duration = int(dur)
		}
	}

	var errCode uint16
	if !h.isCharGM(client) {
		errCode = 1
	} else if targetCharID <= 0 {
		errCode = 2
	} else {
		if h.charRepo != nil {
			_ = h.charRepo.SetSpamBlockTime(targetCharID, duration, 0)
		}
		h.setWorldSpamBlocked(targetCharID, duration)
		h.logModerationAction(103, client.CharacterID, targetCharID, 0, duration, 0)
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_SPAMMER_CHAT_BAN_ACK)
	resp.WriteString(spammerName, 20)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// ============================================================================
// DEPARTAMENTO 8: CHAT, WHISPERS, NOTICES
// ============================================================================

// isCharGM evalúa estrictamente sender.AdminLevel > 0 desde tCharacter (solo usa client.Admin > 1 si no hay charRepo).
func (h *Handler) isCharGM(client *network.Client) bool {
	if client == nil {
		return false
	}
	if h.charRepo != nil && client.CharacterID > 0 {
		if ch, err := h.charRepo.GetCharacterByID(client.CharacterID); err == nil && ch != nil {
			return ch.AdminLevel > 0
		}
	}
	return client.Admin > 1
}

func (h *Handler) handleWhisper(client *network.Client, pkt *protocol.Packet) {
	itemLinkCount, _ := pkt.Reader.ReadByte()
	targetNameBytes, _ := pkt.Reader.ReadBytes(20)
	targetName := strings.TrimRight(string(targetNameBytes), "\x00")
	msgLen, _ := pkt.Reader.ReadByte()
	msgBytes, _ := pkt.Reader.ReadBytes(int(msgLen))
	msg := string(msgBytes)
	var linkData []byte
	if itemLinkCount > 0 {
		expectedLinks := int(itemLinkCount) * 103
		if pkt.Reader.Remaining() >= expectedLinks {
			linkData, _ = pkt.Reader.ReadBytes(expectedLinks)
		} else {
			itemLinkCount = 0
		}
	}
	senderName := h.activeCharName(client)
	senderIsGM := h.isCharGM(client)
	if !senderIsGM && h.isWorldSpamBlocked(client.CharacterID) {
		failResp := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WHISPERFAIL_ACK)
		failResp.WriteUint16(0x0F69)
		failResp.WriteString(targetName, 20)
		_ = client.SendPacket(failResp)
		return
	}

	targetClient := h.findOnlineClientByCharName(targetName)
	if targetClient == nil || targetClient.CharacterID == 0 {
		failResp := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WHISPERFAIL_ACK)
		failResp.WriteUint16(0x0F69) // fc_NC_ACT_WHISPER_REQ (0x0041C610): target offline -> 3945
		failResp.WriteString(targetName, 20)
		_ = client.SendPacket(failResp)
		return
	}
	// Si el destinatario tiene bloqueado al remitente en NC_CHAT_RESTRICT (y el remitente no es GM), rechazar whisper.
	if !senderIsGM && h.isChatRestricted(targetClient.AccountID, senderName) {
		failResp := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WHISPERFAIL_ACK)
		failResp.WriteUint16(0x0F6A)
		failResp.WriteString(targetName, 20)
		_ = client.SendPacket(failResp)
		return
	}

	// Sender success ACK: [To Destinatario] (22 + len + links)
	succResp := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WHISPERSUCCESS_ACK)
	succResp.WriteByte(itemLinkCount)
	succResp.WriteString(targetName, 20)
	succResp.WriteByte(byte(len(msg)))
	succResp.WriteBytes([]byte(msg))
	if itemLinkCount > 0 && len(linkData) > 0 {
		succResp.WriteBytes(linkData)
	}
	_ = client.SendPacket(succResp)

	// Delivery to receiver: PROTO_NC_ACT_SOMEONEWHISPER_CMD (OpCode 0x200D)
	// Fiesta.bin.asm sub_4a9c80 (0x4a9d6a): TEST byte ptr [ESI + 0x15], 0x1 -> bit 0 = GM blue font.
	// Evalúa únicamente sender.AdminLevel > 0 (nunca target.AdminLevel) y entrega UNA sola vez vía WorldService.
	var gmFlag byte
	if h.isCharGM(client) {
		gmFlag = 1
	}
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEWHISPER_CMD)
	cmd.WriteByte(itemLinkCount)
	cmd.WriteString(senderName, 20)
	cmd.WriteByte(gmFlag)
	cmd.WriteByte(byte(len(msg)))
	cmd.WriteBytes([]byte(msg))
	if itemLinkCount > 0 && len(linkData) > 0 {
		cmd.WriteBytes(linkData)
	}
	_ = targetClient.SendPacket(cmd)
}

func (h *Handler) handleNotice(client *network.Client, pkt *protocol.Packet) {
	if client.Admin == 0 {
		return
	}
	msgLen, _ := pkt.Reader.ReadByte()
	msgBytes, _ := pkt.Reader.ReadBytes(int(msgLen))
	if len(msgBytes) > 250 {
		msgBytes = msgBytes[:250]
	}
	noticeMsg := string(msgBytes)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NOTICE_CMD)
	cmd.WriteByte(0)
	cmd.WriteByte(byte(len(msgBytes)))
	cmd.WriteBytes(msgBytes)

	h.mu.Lock()
	clients := make([]*network.Client, 0, len(h.activeClients))
	for _, c := range h.activeClients {
		clients = append(clients, c)
	}
	h.mu.Unlock()
	for _, c := range clients {
		_ = c.SendPacket(cmd)
	}

	h.BroadcastToZones("wms_NC_CT_CHARTTING_CMD", map[string]interface{}{
		"type":    "notice",
		"message": noticeMsg,
	})
}

func (h *Handler) handlePartyChat(client *network.Client, pkt *protocol.Packet) {
	itemLinkCount, _ := pkt.Reader.ReadByte()
	msgLen, _ := pkt.Reader.ReadByte()
	msgBytes, _ := pkt.Reader.ReadBytes(int(msgLen))
	msg := string(msgBytes)
	var linkData []byte
	if itemLinkCount > 0 {
		expectedLinks := int(itemLinkCount) * 103
		if pkt.Reader.Remaining() >= expectedLinks {
			linkData, _ = pkt.Reader.ReadBytes(expectedLinks)
		} else {
			itemLinkCount = 0
		}
	}

	h.partyMgr.mu.RLock()
	defer h.partyMgr.mu.RUnlock()
	pID, inParty := h.partyMgr.charToParty[client.CharacterID]
	if !inParty {
		return
	}
	party, ok := h.partyMgr.parties[pID]
	if !ok {
		return
	}

	senderName := h.activeCharName(client)
	senderIsGM := h.isCharGM(client)
	if !senderIsGM && h.isWorldSpamBlocked(client.CharacterID) {
		return
	}

	// Struct oficial PDB: PROTO_NC_ACT_PARTYCHAT_CMD (talker[20], itemLinkDataCount[1], len[1], content[len], links)
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_PARTYCHAT_CMD)
	cmd.WriteString(senderName, 20)
	cmd.WriteByte(itemLinkCount)
	cmd.WriteByte(byte(len(msg)))
	cmd.WriteBytes([]byte(msg))
	if itemLinkCount > 0 && len(linkData) > 0 {
		cmd.WriteBytes(linkData)
	}

	for _, m := range party.Members {
		if m.Client != nil {
			if !senderIsGM && h.isChatRestricted(m.Client.AccountID, senderName) {
				continue
			}
			_ = m.Client.SendPacket(cmd)
		}
	}
}

// ============================================================================
// DEPARTAMENTO 31: PRISON (tPrison)
// ============================================================================

func (h *Handler) handlePrisonSendIn(client *network.Client, pkt *protocol.Packet) {
	targetName, _ := pkt.Reader.ReadString(20)
	minutes, _ := pkt.Reader.ReadInt16()
	var reason, remark string
	if pkt.Reader.Remaining() >= 80 {
		reason, _ = pkt.Reader.ReadString(16)
		remark, _ = pkt.Reader.ReadString(64)
	} else {
		reason, _ = pkt.Reader.ReadString(pkt.Reader.Remaining())
	}

	cleanTarget := strings.TrimSpace(targetName)
	var errCode uint16
	var targetCharID int
	if !h.isCharGM(client) {
		errCode = 1
	} else if cleanTarget == "" || minutes <= 0 {
		errCode = 1
	} else {
		if h.charRepo != nil {
			if ch, err := h.charRepo.GetCharacterByName(cleanTarget); err == nil && ch != nil {
				targetCharID = ch.ID
			}
			_ = h.charRepo.AddPrison(h.activeCharName(client), cleanTarget, minutes, reason, remark)
		}
		h.prisonMu.Lock()
		if h.activePrisons == nil {
			h.activePrisons = make(map[string]*PrisonSentence)
		}
		h.activePrisons[strings.ToLower(cleanTarget)] = &PrisonSentence{
			CharName:  cleanTarget,
			Reason:    reason,
			Remark:    remark,
			ExpiresAt: time.Now().Add(time.Duration(minutes) * time.Minute),
		}
		h.prisonMu.Unlock()
	}

	resp := protocol.NewPacketWriter(protocol.PROTO_NC_PRISON_ADD_GM_ACK)
	resp.WriteString(targetName, 20)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)

	if errCode == 0 {
		if tc := h.findOnlineClientByCharName(cleanTarget); tc != nil {
			h.sendPrisonOKCmd(tc, uint16(minutes), reason, remark)
		}
		h.logModerationAction(104, client.CharacterID, targetCharID, 0, int(minutes), 0)
		h.BroadcastToZones("wms_NC_ZONE_PRISON_GO_REQ", map[string]interface{}{
			"charName": cleanTarget,
			"char_id":  targetCharID,
			"minutes":  int(minutes),
		})
	}
}

// handlePrisonTakeOut procesa PROTO_NC_PRISON_END_REQ (0x7C09, estructura vacía / 0 bytes en PDB).
// Struct oficial S2C PDB: PROTO_NC_PRISON_END_ACK (6 bytes: err uint16, nPrisonSecond uint32).
func (h *Handler) handlePrisonTakeOut(client *network.Client, _ *protocol.Packet) {
	targetCharID := client.CharacterID
	targetName := strings.TrimSpace(h.activeCharName(client))
	if targetName == "" && h.charRepo != nil && targetCharID > 0 {
		if ch, err := h.charRepo.GetCharacterByID(targetCharID); err == nil && ch != nil {
			targetName = ch.Name
		}
	}

	// Validar que la condena realmente haya expirado (salvo GM)
	var remSec uint32
	if targetName != "" && !h.isCharGM(client) {
		h.prisonMu.Lock()
		if st := h.activePrisons[strings.ToLower(targetName)]; st != nil {
			if diff := time.Until(st.ExpiresAt); diff > 0 {
				remSec = uint32(diff.Seconds()) + 1
			}
		}
		h.prisonMu.Unlock()
	}
	if remSec > 0 {
		resp := protocol.NewPacketWriter(protocol.PROTO_NC_PRISON_END_ACK)
		resp.WriteUint16(1) // err: condena aún activa
		resp.WriteUint32(remSec)
		_ = client.SendPacket(resp)
		return
	}

	if h.charRepo != nil && targetCharID > 0 {
		_ = h.charRepo.EndPrison(targetCharID)
	}
	if targetName != "" {
		h.prisonMu.Lock()
		delete(h.activePrisons, strings.ToLower(targetName))
		h.prisonMu.Unlock()
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_PRISON_END_ACK)
	resp.WriteUint16(0)
	resp.WriteUint32(0)
	_ = client.SendPacket(resp)
	_ = client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_PRISON_UNDOING_CMD))

	h.logModerationAction(105, client.CharacterID, targetCharID, 0, 0, 0)
	h.BroadcastToZones("wms_NC_ZONE_PRISON_END_CMD", map[string]interface{}{
		"charName": targetName,
		"char_id":  targetCharID,
	})
}

func (h *Handler) handlePrisonAlterTime(client *network.Client, pkt *protocol.Packet) {
	targetName, _ := pkt.Reader.ReadString(20)
	minutes, _ := pkt.Reader.ReadInt16()
	var reason, remark string
	if pkt.Reader.Remaining() >= 80 {
		reason, _ = pkt.Reader.ReadString(16)
		remark, _ = pkt.Reader.ReadString(64)
	} else {
		reason, _ = pkt.Reader.ReadString(pkt.Reader.Remaining())
	}

	cleanTarget := strings.TrimSpace(targetName)
	var errCode uint16
	var targetCharID int
	if !h.isCharGM(client) {
		errCode = 1
	} else if cleanTarget == "" || minutes <= 0 {
		errCode = 1
	} else {
		if h.charRepo != nil {
			if ch, err := h.charRepo.GetCharacterByName(cleanTarget); err == nil && ch != nil {
				targetCharID = ch.ID
			}
			_ = h.charRepo.AlterPrison(h.activeCharName(client), cleanTarget, minutes, reason, remark)
		}
		h.prisonMu.Lock()
		if h.activePrisons == nil {
			h.activePrisons = make(map[string]*PrisonSentence)
		}
		h.activePrisons[strings.ToLower(cleanTarget)] = &PrisonSentence{
			CharName:  cleanTarget,
			Reason:    reason,
			Remark:    remark,
			ExpiresAt: time.Now().Add(time.Duration(minutes) * time.Minute),
		}
		h.prisonMu.Unlock()
		h.logModerationAction(106, client.CharacterID, targetCharID, 0, int(minutes), 0)
	}

	resp := protocol.NewPacketWriter(protocol.PROTO_NC_PRISON_ALTER_GM_ACK)
	resp.WriteString(targetName, 20)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

func (h *Handler) handlePrisonConfirm(client *network.Client, pkt *protocol.Packet) {
	// Struct oficial PDB: PROTO_NC_PRISON_GET_ACK (84 bytes: err[2], nMinute[2], sReason[16], sRemark[64])
	charName := strings.ToLower(strings.TrimSpace(h.activeCharName(client)))
	var remMin uint16
	var reason, remark string
	h.prisonMu.Lock()
	if st := h.activePrisons[charName]; st != nil {
		diff := time.Until(st.ExpiresAt)
		if diff > 0 {
			remMin = uint16((diff.Seconds() + 59) / 60)
			reason = st.Reason
			remark = st.Remark
		}
	}
	h.prisonMu.Unlock()
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_PRISON_GET_ACK)
	resp.WriteUint16(0)      // err
	resp.WriteUint16(remMin) // nMinute
	resp.WriteString(reason, 16)
	resp.WriteString(remark, 64)
	_ = client.SendPacket(resp)
}

// OnPrisonTimer ejecuta CPrisonServer::OnPrisonTimer (WorldManager.exe 0x00458360):
// libera automáticamente personajes cuya condena venció y notifica a ZoneService vía S2S.
func (h *Handler) OnPrisonTimer(now time.Time) int {
	h.prisonMu.Lock()
	var expired []*PrisonSentence
	for k, st := range h.activePrisons {
		if st == nil || !now.Before(st.ExpiresAt) {
			if st != nil {
				expired = append(expired, st)
			}
			delete(h.activePrisons, k)
		}
	}
	h.prisonMu.Unlock()

	for _, st := range expired {
		var charID int
		if h.charRepo != nil {
			if ch, err := h.charRepo.GetCharacterByName(st.CharName); err == nil && ch != nil {
				charID = ch.ID
				_ = h.charRepo.EndPrison(charID)
			}
		}
		if tc := h.findOnlineClientByCharName(st.CharName); tc != nil {
			_ = tc.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_PRISON_UNDOING_CMD))
		}
		h.logModerationAction(105, 0, charID, 0, 0, 0)
		h.BroadcastToZones("wms_NC_ZONE_PRISON_END_CMD", map[string]interface{}{
			"charName": st.CharName,
			"char_id":  charID,
		})
	}
	return len(expired)
}

// ForcePrisonExpiryForTest adelanta el vencimiento de prisión de un personaje para tests determinísticos.
func (h *Handler) ForcePrisonExpiryForTest(charName string) {
	h.prisonMu.Lock()
	defer h.prisonMu.Unlock()
	if st := h.activePrisons[strings.ToLower(strings.TrimSpace(charName))]; st != nil {
		st.ExpiresAt = time.Now().Add(-1 * time.Second)
	}
}

// ActivePrisonCount retorna la cantidad de condenas activas registradas en WorldManager.
func (h *Handler) ActivePrisonCount() int {
	h.prisonMu.Lock()
	defer h.prisonMu.Unlock()
	return len(h.activePrisons)
}

// RunWorldTick ejecuta un ciclo autónomo completo de WorldManager (KQ + Prison + GuildWar).
func (h *Handler) RunWorldTick(now time.Time) {
	if h.kqMgr != nil {
		h.kqMgr.DoKingdomQuest(now) // exe: 0x00406769
	}
	if h.guildMgr != nil {
		h.guildMgr.UpdateGuildWars(now)
		h.guildMgr.UpdateGuildTournaments(now)
	}
	h.OnPrisonTimer(now)
}

// KQManager retorna el gestor KQ (usado por suites de auditoría).
func (h *Handler) KQManager() *KQManager { return h.kqMgr }

// GuildManager retorna el gestor de gremios (usado por suites de auditoría).
func (h *Handler) GuildManager() *GuildManager { return h.guildMgr }

// PartyManager retorna el gestor de grupos (usado por suites de auditoría).
func (h *Handler) PartyManager() *PartyManager { return h.partyMgr }

// ============================================================================
// DEPARTAMENTO 32: REPORT (tReport en AccountLog)
// ============================================================================

func (h *Handler) handleReportAdd(client *network.Client, pkt *protocol.Packet) {
	targetName, _ := pkt.Reader.ReadString(20)
	var reportType, reason, chatLog string
	if pkt.Reader.Remaining() >= 274 {
		reportType, _ = pkt.Reader.ReadString(16)
		reason, _ = pkt.Reader.ReadString(256)
		chatLogSize, _ := pkt.Reader.ReadUint16()
		if int(chatLogSize) > 0 && pkt.Reader.Remaining() >= int(chatLogSize) {
			chatLog, _ = pkt.Reader.ReadString(int(chatLogSize))
		} else {
			chatLog, _ = pkt.Reader.ReadString(pkt.Reader.Remaining())
		}
	} else {
		reportType = "IN_GAME"
		reason, _ = pkt.Reader.ReadString(64)
		chatLog, _ = pkt.Reader.ReadString(pkt.Reader.Remaining())
	}

	cleanTarget := strings.TrimSpace(targetName)
	var errCode uint16
	var regNo int
	if cleanTarget == "" {
		errCode = 1
	} else {
		if h.logRepo != nil {
			r := &database.Report{
				Reporter:       client.AccountID,
				ReporterCharID: h.activeCharName(client),
				Harmer:         cleanTarget,
				WorldNo:        h.worldID,
				ReportType:     reportType,
				Reason:         reason,
				ChatLog:        chatLog,
			}
			regNo, _ = h.logRepo.AddReport(r)
		}
		h.logModerationAction(107, client.CharacterID, 0, regNo, 0, 0)
	}

	// Struct oficial PDB: PROTO_NC_REPORT_ADD_ACK (26 bytes: sHarmer[20], nRegNumber[4], err[2])
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_REPORT_ADD_ACK)
	resp.WriteString(cleanTarget, 20)
	resp.WriteUint32(uint32(regNo))
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

func (h *Handler) handleReportCancel(client *network.Client, pkt *protocol.Packet) {
	regNo, _ := pkt.Reader.ReadUint32()
	var retCode int16
	if h.logRepo != nil {
		allowed := h.isCharGM(client)
		if !allowed {
			if reps, err := h.logRepo.GetReports(client.AccountID, h.worldID); err == nil {
				for _, r := range reps {
					if r != nil && uint32(r.RegNumber) == regNo {
						allowed = true
						break
					}
				}
			}
		}
		if !allowed {
			retCode = 1
		} else {
			retCode, _ = h.logRepo.DeleteReport(int(regNo))
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_REPORT_CANCEL_ACK)
	resp.WriteUint32(regNo)
	resp.WriteInt16(retCode)
	_ = client.SendPacket(resp)
}

func (h *Handler) handleReportGet(client *network.Client, pkt *protocol.Packet) {
	var reports []*database.ReportSummary
	if h.logRepo != nil {
		reports, _ = h.logRepo.GetReports(client.AccountID, h.worldID)
	}
	if len(reports) == 0 {
		resp := protocol.NewPacketWriter(protocol.PROTO_NC_REPORT_GET_ACK)
		resp.WriteUint16(0) // err
		resp.WriteUint32(0) // nRegNumber
		resp.WriteByte(0)   // byReportResult
		var emptyRemark [128]byte
		resp.WriteBytes(emptyRemark[:])
		_ = client.SendPacket(resp)
		return
	}
	for _, r := range reports {
		resp := protocol.NewPacketWriter(protocol.PROTO_NC_REPORT_GET_ACK)
		resp.WriteUint16(0) // err
		resp.WriteUint32(uint32(r.RegNumber))
		resp.WriteByte(r.Result)
		var remarkBuf [128]byte
		copy(remarkBuf[:], r.Remark)
		resp.WriteBytes(remarkBuf[:])
		_ = client.SendPacket(resp)
	}
}

// ============================================================================
// DEPARTAMENTO 37: HOLY PROMISE (tHolyPromise)
// ============================================================================

func (h *Handler) handleHolyPromiseSetUp(client *network.Client, pkt *protocol.Packet) {
	charID, _ := pkt.Reader.ReadString(20)
	upCharID, _ := pkt.Reader.ReadString(20)

	targetName := upCharID
	if strings.EqualFold(h.activeCharName(client), upCharID) {
		targetName = charID
	}

	targetClient := h.findOnlineClientByCharName(targetName)
	var targetID int
	if targetClient != nil {
		targetID = targetClient.CharacterID
	}

	h.holyPromiseMgr.HandleSetUpReq(client, charID, upCharID, targetClient, targetID)
}

func (h *Handler) handleHolyPromiseSetUpConfirm(client *network.Client, pkt *protocol.Packet) {
	charID, _ := pkt.Reader.ReadString(20)
	upCharID, _ := pkt.Reader.ReadString(20)
	accept, _ := pkt.Reader.ReadByte()

	requesterName := charID
	if strings.EqualFold(h.activeCharName(client), charID) {
		requesterName = upCharID
	}

	reqClient := h.findOnlineClientByCharName(requesterName)
	h.holyPromiseMgr.HandleSetUpConfirmAck(client, charID, upCharID, accept, reqClient)
}

func (h *Handler) handleHolyPromiseDelUp(client *network.Client, pkt *protocol.Packet) {
	var masterClient *network.Client
	data, _ := h.charRepo.GetHolyPromise(client.CharacterID)
	if data != nil && data.UpCharNo > 0 {
		h.mu.Lock()
		for _, c := range h.activeClients {
			if c.CharacterID == data.UpCharNo {
				masterClient = c
				break
			}
		}
		h.mu.Unlock()
	}
	h.holyPromiseMgr.HandleDelUpReq(client, masterClient)
}

func (h *Handler) handleHolyPromiseDelDown(client *network.Client, pkt *protocol.Packet) {
	downCharName, _ := pkt.Reader.ReadString(20)
	pupilClient := h.findOnlineClientByCharName(downCharName)
	var pupilID int
	if pupilClient != nil {
		pupilID = pupilClient.CharacterID
	} else {
		ch, err := h.charRepo.GetCharacterByName(downCharName)
		if err == nil && ch != nil {
			pupilID = ch.ID
		}
	}
	h.holyPromiseMgr.HandleDelDownReq(client, downCharName, pupilID, pupilClient)
}

// ============================================================================
// DEPARTAMENTO 41: BATTLE RANK / INSTANCE DUNGEONS
// ============================================================================

func writeIndunRankEmptyTab(client *network.Client, op uint16) {
	// Struct oficial PDB: PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_*_ACK (19 bytes header: 3*4B shape, uint16 err, uint32 rank, uint8 count)
	resp := protocol.NewPacketWriter(op)
	resp.Fill(12, 0)    // shapeInfo1st, 2nd, 3th (3 * 4B)
	resp.WriteUint16(0) // nErr
	resp.WriteUint32(0) // nRank
	resp.WriteByte(0)   // nCount
	_ = client.SendPacket(resp)
}

func readIndunRankTabQuery(pkt *protocol.Packet) (mapID string, modeLv byte) {
	if pkt == nil || pkt.Reader == nil {
		return "", 0
	}
	if pkt.Reader.Remaining() >= 12 {
		raw, _ := pkt.Reader.ReadString(12)
		mapID = strings.TrimRight(strings.TrimSpace(raw), "\x00")
	}
	if pkt.Reader.Remaining() >= 1 {
		modeLv, _ = pkt.Reader.ReadByte()
	}
	return mapID, modeLv
}

func (h *Handler) handleBattleRankClearTime(client *network.Client, pkt *protocol.Packet) {
	mapID, modeLv := readIndunRankTabQuery(pkt)
	records := h.indunRankStore.QueryTab(mapID, modeLv, 0, 20)
	_, myRank, _ := h.indunRankStore.FindMyRecordByTab(mapID, modeLv, client.CharName, 0)
	writeIndunRankTabResponse(client, protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_DAMAGEDEALT_ACK, records, 0, myRank)
}

func (h *Handler) handleBattleRankScore(client *network.Client, pkt *protocol.Packet) {
	mapID, modeLv := readIndunRankTabQuery(pkt)
	records := h.indunRankStore.QueryTab(mapID, modeLv, 1, 20)
	_, myRank, _ := h.indunRankStore.FindMyRecordByTab(mapID, modeLv, client.CharName, 1)
	writeIndunRankTabResponse(client, protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_DAMAGETAKEN_ACK, records, 1, myRank)
}

func (h *Handler) handleBattleRankPoint(client *network.Client, pkt *protocol.Packet) {
	mapID, modeLv := readIndunRankTabQuery(pkt)
	records := h.indunRankStore.QueryTab(mapID, modeLv, 2, 20)
	_, myRank, _ := h.indunRankStore.FindMyRecordByTab(mapID, modeLv, client.CharName, 2)
	writeIndunRankTabResponse(client, protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_HEALINGDONE_ACK, records, 2, myRank)
}

func (h *Handler) handleBattleRankMyScore(client *network.Client, pkt *protocol.Packet) {
	// Struct oficial PDB (WorldManager.pdb): PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_MYRANK_ACK (62 bytes exactos):
	// +0x00 nErr(2) | +0x02 nPrevDamageDealt(8) | +0x0A nPrevDamageTaken(8) | +0x12 nPrevHealingDone(8)
	// +0x1A..+0x1F nPrevPlayTime(H,M,S,Y,Mo,D: 6B)
	// +0x20 nCurrDamageDealt(8) | +0x28 nCurrDamageTaken(8) | +0x30 nCurrHealingDone(8)
	// +0x38..+0x3D nCurrPlayTime(H,M,S,Y,Mo,D: 6B)
	mapID, modeLv := readIndunRankTabQuery(pkt)
	rec, _, found := h.indunRankStore.FindMyRecordByTab(mapID, modeLv, client.CharName, 0)
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_MYRANK_ACK)
	if !found {
		resp.Fill(62, 0)
	} else {
		resp.WriteUint16(0) // +0x00: nErr (2B)
		// Bloque Prev (+0x02..+0x1F = 30B)
		resp.WriteUint64(rec.PrevDamageDealt)
		resp.WriteUint64(rec.PrevDamageTaken)
		resp.WriteUint64(rec.PrevHealingDone)
		writeIndunPlayTimeDate(resp, rec.PrevClearTimeSec, rec.PrevRecordedAt)
		// Bloque Curr (+0x20..+0x3D = 30B)
		resp.WriteUint64(rec.DamageDealt)
		resp.WriteUint64(rec.DamageTaken)
		resp.WriteUint64(rec.HealingDone)
		writeIndunPlayTimeDate(resp, rec.ClearTimeSec, rec.RecordedAt)
	}
	_ = client.SendPacket(resp)
}

// handleBattleRankFullReq atiende PROTO_NC_INSTANCE_DUNGEON_RANK_REQ (0xA41A) devolviendo
// un PROTO_NC_INSTANCE_DUNGEON_RANK_ACK (0xA41F, 1972B exactos) por cada SHINE_INDUN_INFO solicitado.
func (h *Handler) handleBattleRankFullReq(client *network.Client, pkt *protocol.Packet) {
	if client == nil || pkt == nil || pkt.Reader == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	count, _ := pkt.Reader.ReadUint16()
	for i := uint16(0); i < count; i++ {
		if pkt.Reader.Remaining() < 13 {
			break
		}
		raw, _ := pkt.Reader.ReadString(12)
		mapID := strings.TrimRight(strings.TrimSpace(raw), "\x00")
		modeLv, _ := pkt.Reader.ReadByte()
		dealt := h.indunRankStore.QueryTab(mapID, modeLv, 0, 20)
		taken := h.indunRankStore.QueryTab(mapID, modeLv, 1, 20)
		healed := h.indunRankStore.QueryTab(mapID, modeLv, 2, 20)
		writeIndunRankFullResponse(client, mapID, modeLv, dealt, taken, healed)
	}
}

// ============================================================================
// DEPARTAMENTO 42: CHAT RESTRICT (tChatBlock)
// ============================================================================

func (h *Handler) handleChatRestrictAdd(client *network.Client, pkt *protocol.Packet) {
	var targetName string
	var targetCharID uint32
	var isGM byte
	var isDeleted byte
	var errCode uint16
	if pkt.Reader.Remaining() >= 20 {
		targetName, _ = pkt.Reader.ReadString(20)
		targetName = strings.TrimSpace(targetName)
		if h.charRepo != nil {
			if ch, err := h.charRepo.GetCharacterByName(targetName); err == nil && ch != nil {
				targetCharID = uint32(ch.ID)
				if ch.AdminLevel > 0 {
					isGM = 1
					errCode = 2 // No se puede bloquear a un GM
				}
			} else {
				errCode = 1
			}
		}
	} else {
		targetCharID, _ = pkt.Reader.ReadUint32()
		if h.charRepo != nil && targetCharID > 0 {
			if ch, err := h.charRepo.GetCharacterByID(int(targetCharID)); err == nil && ch != nil {
				targetName = ch.Name
				if ch.AdminLevel > 0 {
					isGM = 1
					errCode = 2
				}
			} else {
				errCode = 1
			}
		}
	}
	if errCode == 0 {
		if h.charRepo != nil && targetCharID > 0 {
			_ = h.charRepo.AddChatRestrict(client.AccountID, int(targetCharID))
		}
		h.addChatRestrictCache(client.AccountID, targetName, isGM != 0, isDeleted != 0)
	}
	// Struct oficial PDB: PROTO_NC_CHAT_RESTRICT_ADD_ACK (24 bytes: nError[2], sCharID[20], bIsGM[1], bIsDeleted[1])
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_CHAT_RESTRICT_ADD_ACK)
	resp.WriteUint16(errCode)
	resp.WriteString(targetName, 20)
	resp.WriteByte(isGM)
	resp.WriteByte(isDeleted)
	_ = client.SendPacket(resp)
}

func (h *Handler) handleChatRestrictDel(client *network.Client, pkt *protocol.Packet) {
	var targetName string
	var targetCharID uint32
	if pkt.Reader.Remaining() >= 20 {
		targetName, _ = pkt.Reader.ReadString(20)
		targetName = strings.TrimSpace(targetName)
		if h.charRepo != nil {
			if ch, err := h.charRepo.GetCharacterByName(targetName); err == nil && ch != nil {
				targetCharID = uint32(ch.ID)
			}
		}
	} else {
		targetCharID, _ = pkt.Reader.ReadUint32()
		if h.charRepo != nil && targetCharID > 0 {
			if ch, err := h.charRepo.GetCharacterByID(int(targetCharID)); err == nil && ch != nil {
				targetName = ch.Name
			}
		}
	}
	if h.charRepo != nil && targetCharID > 0 {
		_ = h.charRepo.DelChatRestrict(client.AccountID, int(targetCharID))
	}
	h.delChatRestrictCache(client.AccountID, targetName)
	// Struct oficial PDB: PROTO_NC_CHAT_RESTRICT_DEL_ACK (22 bytes: nError[2], sChatRestrictCharID[20])
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_CHAT_RESTRICT_DEL_ACK)
	resp.WriteUint16(0)
	resp.WriteString(targetName, 20)
	_ = client.SendPacket(resp)
}

func (h *Handler) handleChatRestrictDelAll(client *network.Client, pkt *protocol.Packet) {
	if h.charRepo != nil {
		_ = h.charRepo.DelAllChatRestrict(client.AccountID)
	}
	h.delAllChatRestrictCache(client.AccountID)
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_CHAT_RESTRICT_DEL_ALL_ACK)
	resp.WriteUint16(0)
	_ = client.SendPacket(resp)
}
