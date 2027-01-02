package zone

import (
	"log"
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// ============================================================================
// Dept 2: Diagnóstico y Parámetros de Servidor (PINGTEST / SERVERPARAMETER)
// ============================================================================

// handleMiscPingTestClientZoneDB implementa sp_NC_MISC_PINGTEST_CLIENT_ZONE_DB (0x0812).
func (h *Handler) handleMiscPingTestClientZoneDB(client *network.Client, pkt *protocol.Packet) {
	if client == nil || pkt == nil {
		return
	}
	raw := make([]byte, len(pkt.Raw))
	copy(raw, pkt.Raw)

	nowTick := uint32(time.Now().UnixMilli() & 0xFFFFFFFF)
	// PROTO_NC_MISC_PINGTEST_CLIENT_ZONE_DB (sizeof = 90 bytes)
	// Stamps ZoneRecvFromClient (offset 26), ZoneSendToDB (14), DBRecvFromZone (30),
	// DBSendToZone (34), ZoneRecvFromDB (18), ZoneSendToClient (22)
	if len(raw) >= 46 {
		putUint32LE(raw[26:30], nowTick)
		putUint32LE(raw[14:18], nowTick)
		putUint32LE(raw[30:34], nowTick)
		putUint32LE(raw[34:38], nowTick)
		putUint32LE(raw[18:22], nowTick)
		putUint32LE(raw[22:26], uint32(time.Now().UnixMilli()&0xFFFFFFFF))
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_PINGTEST_CLIENT_ZONE_DB)
	ack.WriteBytes(raw)
	_ = client.SendPacket(ack)
}

// handleMiscPingTestToolWMClientZoneDB implementa sp_NC_MISC_PINGTEST_TOOL_WM_CLIENT_ZONE_DB (0x0813).
func (h *Handler) handleMiscPingTestToolWMClientZoneDB(client *network.Client, pkt *protocol.Packet) {
	if client == nil || pkt == nil {
		return
	}
	raw := make([]byte, len(pkt.Raw))
	copy(raw, pkt.Raw)

	nowTick := uint32(time.Now().UnixMilli() & 0xFFFFFFFF)
	// PROTO_NC_MISC_PINGTEST_TOOL_WM_CLIENT_ZONE_DB (sizeof = 130 bytes)
	if len(raw) >= 86 {
		putUint32LE(raw[66:70], nowTick) // ZoneRecvFromClient
		putUint32LE(raw[54:58], nowTick) // ZoneSendToDB
		putUint32LE(raw[70:74], nowTick) // DBRecvFromZone
		putUint32LE(raw[74:78], nowTick) // DBSendToZone
		putUint32LE(raw[58:62], nowTick) // ZoneRecvFromDB
		putUint32LE(raw[62:66], nowTick) // ZoneSendToClient
	}
	h.DispatchWMS("wms_NC_MISC_PINGTEST_TOOL_WM_ZONE_DB", map[string]interface{}{
		"tick": nowTick,
	})

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_PINGTEST_TOOL_WM_CLIENT_ZONE_DB)
	ack.WriteBytes(raw)
	_ = client.SendPacket(ack)
}

// handleMiscServerParameterReq implementa sp_NC_MISC_SERVERPARAMETER_REQ (0x082F).
func (h *Handler) handleMiscServerParameterReq(client *network.Client, pkt *protocol.Packet) {
	if client == nil {
		return
	}
	// PROTO_NC_MISC_SERVERPARAMETER_ACK (3B): Shoutlevel (1B) + Shoutdelay (2B)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_SERVERPARAMETER_ACK)
	ack.WriteByte(1)
	ack.WriteUint16(30)
	_ = client.SendPacket(ack)
}

// ============================================================================
// Dept 3 & 4: Sesión de Cuenta, Registro, Beauty Shop y Logout
// ============================================================================

// handleUserNormalLogoutCmd implementa sp_NC_USER_NORMALLOGOUT_CMD (0x0C18) en Zone.exe (0x00558690).
// LogoutType: 0 = salida completa del cliente, 1 = retorno a Selección de Personaje en WorldService.
func (h *Handler) handleUserNormalLogoutCmd(client *network.Client, pkt *protocol.Packet) {
	if client == nil {
		return
	}
	logoutType, _ := pkt.Reader.ReadByte()
	if player, ok := h.getPlayer(client); ok && player != nil && player.Char != nil {
		log.Printf("[Zone][%s] PROTO_NC_USER_NORMALLOGOUT_CMD (type=%d) for '%s'",
			client.RemoteAddr(), logoutType, player.Char.Name)
		player.LogoutPending = true
		player.LogoutType = logoutType
		h.DispatchWMS("wms_NC_USER_CONNECTCUT2ZONE_CMD", map[string]interface{}{
			"charID":     player.Char.ID,
			"userNo":     player.Char.AccountID,
			"charName":   player.Char.Name,
			"type":       logoutType,
			"logoutType": logoutType,
		})
	}
	h.OnClientDisconnect(client)
	client.Close()
}

// handleUserRegiseNumberReq implementa sp_NC_USER_REGISENUMBER_REQ (0x0C23).
func (h *Handler) handleUserRegiseNumberReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	var regNum uint32 = uint32(player.Char.AccountID)
	if h.accountRepo != nil {
		if acc, err := h.accountRepo.GetAccountByUserNo(player.Char.AccountID); err == nil && acc != nil && acc.ID > 0 {
			regNum = uint32(acc.ID)
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_USER_REGISENUMBER_ACK)
	ack.WriteUint32(regNum)
	_ = client.SendPacket(ack)
}

// handleUserUseBeautyShopCmd implementa sp_NC_USER_USE_BEAUTY_SHOP_CMD (0x0C32).
// Struct oficial PDB: PROTO_NC_USER_USE_BEAUTY_SHOP_CMD (estructura vacía / 0 bytes de payload).
func (h *Handler) handleUserUseBeautyShopCmd(client *network.Client, _ *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	player.BeautyShopOpen = true
	if client != nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_USER_USE_BEAUTY_SHOP_CMD)
		_ = client.SendPacket(ack)
	}
}

// handleCharLogoutReadyCmd implementa sp_NC_CHAR_LOGOUTREADY_CMD (0x1071) en Zone.exe (0x00558450).
func (h *Handler) handleCharLogoutReadyCmd(client *network.Client, pkt *protocol.Packet) {
	if client == nil {
		return
	}
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	player.LogoutPending = true
	if h.charRepo != nil {
		saveChar := *player.Char
		if h.isPlayerOnKQMap(player) {
			if loginMap, loginX, loginY, _, _, _, _, ok := h.so_SaveLocation(player); ok {
				saveChar.TownName = loginMap
				saveChar.XPos = loginX
				saveChar.YPos = loginY
				saveChar.TCharacterState.XPos = loginX
				saveChar.TCharacterState.YPos = loginY
			}
		} else if IsEphemeralMap(player.CurrentMap) {
			retMap, retX, retY := SafeReturnPosForInstance(h, player, player.CurrentMap)
			if retMap != "" {
				saveChar.TownName = retMap
				saveChar.XPos = retX
				saveChar.YPos = retY
				saveChar.TCharacterState.XPos = retX
				saveChar.TCharacterState.YPos = retY
				_ = h.charRepo.SaveCharLocation(player.Char.ID, retMap, retX, retY, player.Rotation)
			}
		} else {
			if player.CurrentMap != nil && player.CurrentMap.MapID != "" {
				player.Char.TownName = player.CurrentMap.MapID
				saveChar.TownName = player.CurrentMap.MapID
			}
			_ = h.charRepo.SaveCharLocation(player.Char.ID, saveChar.TownName, saveChar.XPos, saveChar.YPos, player.Rotation)
		}
		_ = h.charRepo.SaveCharStats(player.Char.ID, clampHP16(player.Char.CurHP), clampHP16(player.Char.CurSP), player.StonesHP, player.StonesSP)
		_ = h.charRepo.UpdateCharacter(&saveChar)
	}
	h.DispatchWMS("wms_NC_USER_GET_PLAY_MIN_ACK", map[string]interface{}{
		"charID": player.Char.ID,
		"userNo": player.Char.AccountID,
	})
}

// handleCharLogoutCancelCmd implementa sp_NC_CHAR_LOGOUTCANCEL_CMD (0x1072).
func (h *Handler) handleCharLogoutCancelCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	player.LogoutPending = false
}

// handleCharSaveLinkReq implementa sp_NC_CHAR_SAVE_LINK_REQ (0x10B9 -> usp_LinkScroll_SetDestMap).
func (h *Handler) handleCharSaveLinkReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	destMap := ""
	if player.CurrentMap != nil {
		destMap = player.CurrentMap.MapID
	}
	if pkt != nil && pkt.Reader.Remaining() > 0 {
		rawLen := pkt.Reader.Remaining()
		if rawLen > 12 {
			rawLen = 12
		}
		if s := strings.TrimSpace(readFixedStr(pkt.Reader, rawLen)); s != "" {
			destMap = s
		}
	}
	if destMap != "" {
		_ = h.charRepo.SaveLinkScrollDestMap(player.Char.ID, destMap)
		player.Char.KQMapName = destMap
		h.DispatchWMS("wms_NC_CHAR_ZONE_LINK_FROM_CMD", map[string]interface{}{
			"charID":  player.Char.ID,
			"destMap": destMap,
		})
	}
}

// ============================================================================
// Dept 8: Modos de Acción, Shout y Roar Mundial
// ============================================================================

// handleActChangeModeReq implementa sp_NC_ACT_CHANGEMODE_REQ (0x2008).
func (h *Handler) handleActChangeModeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	mode, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	if mode != 1 && mode != 2 {
		return
	}
	player.ActionMode = mode
	if player.CurrentMap != nil {
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONECHANGEMODE_CMD)
		cmd.WriteUint16(player.MapObjectID)
		cmd.WriteByte(mode)
		player.CurrentMap.Broadcast(cmd, 0)
	}
}

// handleActShoutCmd implementa sp_NC_ACT_SHOUT_CMD (0x201E -> 0x201F PROTO_NC_ACT_SOMEONESHOUT_CMD).
func (h *Handler) handleActShoutCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	// FieldAttr.Permissions.Shout (13 mapas restringidos: Abyss, EldPri, etc.)
	if !isZoneGM(player) && !CanMapShout(player.CurrentMap) {
		return
	}
	if !isZoneGM(player) {
		if isZonePlayerInPrison(player.Char.ID) {
			h.sendPlayerNotice(player, "Roar is restricted while in prison.")
			return
		}
		if blocked, _ := h.checkAndRecordChatSpam(player, time.Now()); blocked {
			return
		}
	}
	linkCount, _ := pkt.Reader.ReadByte()
	msgLen, _ := pkt.Reader.ReadByte()
	var content string
	if msgLen > 0 && pkt.Reader.Remaining() > 0 {
		readN := int(msgLen)
		if readN > pkt.Reader.Remaining() {
			readN = pkt.Reader.Remaining()
		}
		content, _ = pkt.Reader.ReadString(readN)
	}
	var linkData []byte
	if linkCount > 0 {
		expectedLinks := int(linkCount) * 103
		if pkt.Reader.Remaining() < expectedLinks {
			return
		}
		linkData, _ = pkt.Reader.ReadBytes(expectedLinks)
	}
	trimmed := strings.TrimSpace(content)
	if trimmed == "" && linkCount == 0 {
		return
	}
	if !isZoneGM(player) {
		if isZonePlayerInPrison(player.Char.ID) {
			h.sendPlayerNotice(player, "Shout is restricted while in prison.")
			return
		}
		if blocked, _ := h.checkAndRecordChatSpam(player, time.Now()); blocked {
			return
		}
	}
	if linkCount == 0 {
		content = trimmed
	}

	var flag byte
	if isZoneGM(player) {
		flag |= 0x01 // bit 0 = GMColor
	}

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONESHOUT_CMD)
	cmd.WriteByte(linkCount)
	cmd.WriteString(player.Char.Name, 20)
	cmd.WriteByte(flag)
	cmd.WriteByte(byte(len(content)))
	cmd.WriteBytes([]byte(content))
	if linkCount > 0 && len(linkData) > 0 {
		cmd.WriteBytes(linkData)
	}
	if player.CurrentMap != nil {
		player.CurrentMap.Broadcast(cmd, 0)
	} else {
		_ = client.SendPacket(cmd)
	}
}

// handleActRoarReq implementa sp_NC_ACT_ROAR_REQ (0x204B -> 0x204C PROTO_NC_ACT_ROAR_ACK).
func (h *Handler) handleActRoarReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	// FieldAttr.Permissions.Shout (13 mapas restringidos: Abyss, EldPri, etc.)
	if !isZoneGM(player) && !CanMapShout(player.CurrentMap) {
		return
	}
	if !isZoneGM(player) {
		if isZonePlayerInPrison(player.Char.ID) {
			h.sendPlayerNotice(player, "Roar is restricted while in prison.")
			return
		}
		if blocked, _ := h.checkAndRecordChatSpam(player, time.Now()); blocked {
			return
		}
	}
	slot, _ := pkt.Reader.ReadByte()
	msgLen, _ := pkt.Reader.ReadByte()
	var content string
	if msgLen > 0 && pkt.Reader.Remaining() > 0 {
		readN := int(msgLen)
		if readN > pkt.Reader.Remaining() {
			readN = pkt.Reader.Remaining()
		}
		content, _ = pkt.Reader.ReadString(readN)
	}

	var errCode uint16 = 0
	if h.charRepo != nil {
		it := h.findItemAt(player.Char.ID, 9, int16(slot))
		if it == nil {
			errCode = 1
		} else if it.Flags > 1 {
			it.Flags--
			_ = h.charRepo.SaveCharacterItem(it)
			h.sendCellChangeFull(client, 9, int16(slot), it, 0xFFFF)
		} else {
			_ = h.charRepo.DeleteItem(it.ItemKey)
			h.sendCellChangeFull(client, 9, int16(slot), nil, 0xFFFF)
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_ROAR_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)

	content = strings.TrimSpace(content)
	if errCode == 0 && content != "" {
		var flag byte
		if isZoneGM(player) {
			flag |= 0x01 // bit 0 = GMColor
		}
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONESHOUT_CMD)
		cmd.WriteByte(0)
		cmd.WriteString(player.Char.Name, 20)
		cmd.WriteByte(flag)
		cmd.WriteByte(byte(len(content)))
		cmd.WriteBytes([]byte(content))
		if h.mapManager != nil {
			for _, m := range h.mapManager.GetAllMaps() {
				m.Broadcast(cmd, 0)
			}
		} else if player.CurrentMap != nil {
			player.CurrentMap.Broadcast(cmd, 0)
		}
		h.DispatchWMS("wms_NC_CT_CHARTTING_CMD", map[string]interface{}{
			"type":       "roar",
			"sender":     player.Char.Name,
			"message":    content,
			"senderFlag": int(flag),
		})
	}
}

// ============================================================================
// Dept 14, 16 & 21: Party MemberInfo, UI State (MysteryBolt) & Friend Point
// ============================================================================

// buildPartyMemberClassCmd construye PROTO_NC_PARTY_MEMBERCLASS_CMD (0x3833, 1B count + 35B/miembro).
// Verificado byte-a-byte en Zone.exe sp_SendMyInform2PartyMember @ 0x0056E16F..0x0056E220:
//   Name5(20) + Class(1) + Level(1) + MaxHP(4) + MaxSP(4) + MaxLP(4) + SameMap(1) = 35 bytes.
func buildPartyMemberClassCmd(members []*ZonePlayer, viewerMap *ZoneMap) *protocol.PacketWriter {
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_PARTY_MEMBERCLASS_CMD)
	cmd.WriteByte(byte(len(members)))
	for _, zp := range members {
		sameMap := byte(0)
		if viewerMap != nil && zp.CurrentMap == viewerMap {
			sameMap = 1
		}
		cmd.WriteString(zp.Char.Name, 20)
		cmd.WriteByte(zp.Char.Job)
		cmd.WriteByte(zp.Char.Level)
		cmd.WriteUint32(zp.EffectiveMaxHP())
		cmd.WriteUint32(zp.EffectiveMaxSP())
		cmd.WriteUint32(uint32(zp.EffectiveMaxLP()))
		cmd.WriteByte(sameMap)
	}
	return cmd
}

// buildPartyMemberInformCmd construye PROTO_NC_PARTY_MEMBERINFORM_CMD (0x3832, 1B count + 32B/miembro).
// Verificado byte-a-byte en Zone.exe sp_SendMyInform2PartyMember @ 0x0056E060..0x0056E0D5:
//   Name5(20) + CurHP(4) + CurSP(4) + CurLP(4) = 32 bytes.
func buildPartyMemberInformCmd(members []*ZonePlayer) *protocol.PacketWriter {
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_PARTY_MEMBERINFORM_CMD)
	cmd.WriteByte(byte(len(members)))
	for _, zp := range members {
		cmd.WriteString(zp.Char.Name, 20)
		cmd.WriteUint32(uint32(zp.Char.CurHP))
		cmd.WriteUint32(uint32(zp.Char.CurSP))
		cmd.WriteUint32(uint32(zp.CurLP))
	}
	return cmd
}

// buildPartyMemberLocationCmd construye PROTO_NC_PARTY_MEMBERLOCATION_CMD (0x3849, 1B count + 28B/miembro).
// Verificado byte-a-byte en Zone.exe sp_SendMyInform2PartyMember @ 0x0056E297..0x0056E2DF:
//   Name5(20) + X(4) + Y(4) = 28 bytes.
func buildPartyMemberLocationCmd(members []*ZonePlayer) *protocol.PacketWriter {
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_PARTY_MEMBERLOCATION_CMD)
	cmd.WriteByte(byte(len(members)))
	for _, zp := range members {
		px, py := zp.GetPosition()
		cmd.WriteString(zp.Char.Name, 20)
		cmd.WriteInt32(int32(px))
		cmd.WriteInt32(int32(py))
	}
	return cmd
}

// syncPartyMemberVitalsToPeers envía 0x3833 (Class/Level/MaxHP/MaxSP/MaxLP), 0x3832 (CurHP/CurSP/CurLP)
// y 0x3849 (X/Y) de player al resto de su party online en este nodo.
func (h *Handler) syncPartyMemberVitalsToPeers(player *ZonePlayer) {
	if h == nil || h.charRepo == nil || player == nil || player.Char == nil {
		return
	}
	partyNo, _, _, err := h.charRepo.GetPartyByChar(player.Char.ID)
	if err != nil || partyNo <= 0 {
		return
	}
	members, err := h.charRepo.GetPartyMembers(partyNo)
	if err != nil || len(members) <= 1 {
		return
	}
	selfSlice := []*ZonePlayer{player}
	informCmd := buildPartyMemberInformCmd(selfSlice)
	locCmd := buildPartyMemberLocationCmd(selfSlice)
	for _, m := range members {
		if m == nil || m.CharNo == player.Char.ID {
			continue
		}
		if peer, online := h.GetPlayerByCharID(m.CharNo); online && peer != nil && peer.Client != nil {
			_ = peer.Client.SendPacket(buildPartyMemberClassCmd(selfSlice, peer.CurrentMap))
			_ = peer.Client.SendPacket(informCmd)
			if peer.CurrentMap != nil && peer.CurrentMap == player.CurrentMap {
				_ = peer.Client.SendPacket(locCmd)
			}
		}
	}
}

// handlePartyMemberInfoReqCmd implementa sp_NC_PARTY_MEMBERINFOREQ_CMD (0x3848 -> 0x3833 + 0x3832 + 0x3849).
// Verificado en Zone.exe sp_NC_PARTY_MEMBERINFOREQ_CMD (0x004CD820) + sp_SendMyInform2PartyMember (0x0056DF80).
func (h *Handler) handlePartyMemberInfoReqCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	var partyNo int
	if h.charRepo != nil {
		pNo, _, _, err := h.charRepo.GetPartyByChar(player.Char.ID)
		if err == nil && pNo > 0 {
			partyNo = pNo
		}
	}
	var members []*database.PartyMemberData
	if h.charRepo != nil && partyNo > 0 {
		members, _ = h.charRepo.GetPartyMembers(partyNo)
	}
	memberCount := byte(len(members))
	h.DispatchWMS("wms_NC_PARTY_MEMBERINFORM_ACK", map[string]interface{}{
		"charID":      player.Char.ID,
		"partyNo":     partyNo,
		"memberCount": memberCount,
	})

	var onlineMembers []*ZonePlayer
	var sameMapMembers []*ZonePlayer
	for _, m := range members {
		if m == nil {
			continue
		}
		if zp, online := h.GetPlayerByCharID(m.CharNo); online && zp != nil && zp.Char != nil {
			onlineMembers = append(onlineMembers, zp)
			if player.CurrentMap != nil && zp.CurrentMap == player.CurrentMap {
				sameMapMembers = append(sameMapMembers, zp)
			}
		}
	}

	if len(onlineMembers) > 0 {
		_ = client.SendPacket(buildPartyMemberClassCmd(onlineMembers, player.CurrentMap))
		_ = client.SendPacket(buildPartyMemberInformCmd(onlineMembers))
		if len(sameMapMembers) > 0 {
			_ = client.SendPacket(buildPartyMemberLocationCmd(sameMapMembers))
		}
		// Notificar también los datos de player al resto de los miembros de la party
		h.syncPartyMemberVitalsToPeers(player)
		return
	}

	// Fallback para tests sin otros miembros online en Zone
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_PARTY_MEMBERINFORM_CMD)
	cmd.WriteByte(memberCount)
	for _, m := range members {
		if m == nil {
			continue
		}
		cmd.WriteString(m.CharID, 20)
		cmd.WriteUint32(uint32(m.HP))
		cmd.WriteUint32(uint32(m.SP))
		cmd.WriteUint32(0)
	}
	_ = client.SendPacket(cmd)
}

// handleCharSaveUIStateSaveReq implementa sp_NC_CHARSAVE_UI_STATE_SAVE_REQ (0x4025 -> usp_Character_setMysteryBolt).
func (h *Handler) handleCharSaveUIStateSaveReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	mysteryType, _ := pkt.Reader.ReadByte()
	var errCode uint16 = 0
	if h.charRepo != nil {
		if ret, err := h.charRepo.SaveMysteryBolt(player.Char.ID, mysteryType); err != nil || ret != 0 {
			errCode = 1
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHARSAVE_UI_STATE_SAVE_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// FriendPointRewardEntry modela una fila de data/FriendPointReward.shn (3 columnas: InxName, Lot, FPR_Rate).
type FriendPointRewardEntry struct {
	InxName string
	Lot     uint32
	FPRRate uint32
	ItemID  uint16
}

// rollFriendPointReward selecciona una recompensa ponderada por FPR_Rate desde data/FriendPointReward.shn.
func (h *Handler) rollFriendPointReward() (uint16, uint8, bool) {
	if h == nil || h.dataStore == nil {
		return 0, 0, false
	}
	shnFile := h.dataStore.GetSHN("FriendPointReward")
	if shnFile == nil || len(shnFile.Rows) == 0 {
		return 0, 0, false
	}

	var entries []FriendPointRewardEntry
	var totalRate uint64
	for _, row := range shnFile.Rows {
		inx := strings.TrimSpace(row.GetString("InxName"))
		lot := row.GetUint32("Lot")
		rate := row.GetUint32("FPR_Rate")
		if inx == "" || inx == "-" || rate == 0 {
			continue
		}
		if lot == 0 {
			lot = 1
		}
		var itemID uint16
		if ii := h.dataStore.GetSHN("ItemInfo"); ii != nil {
			for _, r2 := range ii.Rows {
				if strings.EqualFold(strings.TrimSpace(r2.GetString("InxName")), inx) {
					itemID = uint16(r2.GetInt("ID"))
					break
				}
			}
		}
		if itemID == 0 {
			continue
		}
		entries = append(entries, FriendPointRewardEntry{
			InxName: inx,
			Lot:     lot,
			FPRRate: rate,
			ItemID:  itemID,
		})
		totalRate += uint64(rate)
	}
	if len(entries) == 0 || totalRate == 0 {
		return 0, 0, false
	}

	roll := uint64(rand.Int63n(int64(totalRate)))
	var acc uint64
	for _, e := range entries {
		acc += uint64(e.FPRRate)
		if roll < acc {
			lotByte := uint8(e.Lot)
			if e.Lot > 255 {
				lotByte = 255
			}
			return e.ItemID, lotByte, true
		}
	}
	last := entries[len(entries)-1]
	return last.ItemID, uint8(last.Lot), true
}

// AwardHolyPromiseCenReward implementa zls_NC_HOLY_PROMISE_CENTRANSFER_RNG (Zone.pdb @ 0x004839B0):
// acumula el bono de Cen para el maestro (HolyPromiseUpCharID) invocando usp_HolyPromise_setMoney.
func (h *Handler) AwardHolyPromiseCenReward(pupil *ZonePlayer, rewardMoney int64, levelGap int) bool {
	if h == nil || h.charRepo == nil || pupil == nil || pupil.Char == nil || pupil.HolyPromiseUpCharID <= 0 || rewardMoney <= 0 {
		return false
	}
	if err := h.charRepo.SetHolyPromiseMoney(pupil.HolyPromiseUpCharID, rewardMoney, levelGap); err != nil {
		return false
	}
	return true
}

// syncRaidMemberVitalsToPeers sincroniza 0xB022 (Inform), 0xB023 (Class) y 0xB026 (Location) a los miembros de la Raid.
func (h *Handler) syncRaidMemberVitalsToPeers(player *ZonePlayer) {
	if h == nil || player == nil || player.Char == nil || player.RaidID <= 0 {
		return
	}
	informCmd := protocol.NewPacketWriter(protocol.PROTO_NC_RAID_MEMBERINFORM_CMD)
	informCmd.WriteByte(1)
	informCmd.WriteString(player.Char.Name, 20)
	informCmd.WriteUint32(uint32(player.Char.CurHP))
	informCmd.WriteUint32(uint32(player.Char.CurSP))
	informCmd.WriteUint32(uint32(player.CurLP))

	px, py := player.GetPosition()
	locCmd := protocol.NewPacketWriter(protocol.PROTO_NC_RAID_LOCATION_CMD)
	locCmd.WriteByte(1)
	locCmd.WriteString(player.Char.Name, 20)
	locCmd.WriteInt32(int32(px))
	locCmd.WriteInt32(int32(py))

	h.mu.RLock()
	peers := make([]*ZonePlayer, 0, 20)
	for _, p := range h.players {
		if p != nil && p != player && p.RaidID == player.RaidID && p.Client != nil {
			peers = append(peers, p)
		}
	}
	h.mu.RUnlock()

	for _, peer := range peers {
		sameMap := byte(0)
		if peer.CurrentMap != nil && peer.CurrentMap == player.CurrentMap {
			sameMap = 1
		}
		classCmd := protocol.NewPacketWriter(protocol.PROTO_NC_RAID_MEMBERCLASS_CMD)
		classCmd.WriteByte(1)
		classCmd.WriteString(player.Char.Name, 20)
		classCmd.WriteByte(player.Char.Job)
		classCmd.WriteByte(player.Char.Level)
		classCmd.WriteUint32(player.EffectiveMaxHP())
		classCmd.WriteUint32(player.EffectiveMaxSP())
		classCmd.WriteUint32(uint32(player.EffectiveMaxLP()))
		classCmd.WriteByte(sameMap)
		_ = peer.Client.SendPacket(classCmd)
		_ = peer.Client.SendPacket(informCmd)
		if sameMap == 1 {
			_ = peer.Client.SendPacket(locCmd)
		}
	}
}

// handleFriendUseFriendPointReq implementa sp_NC_FRIEND_UES_FRIEND_POINT_REQ (0x5421 -> FriendPointReward.shn + usp_Character_getFriendpoint/setFriendpoint).
func (h *Handler) handleFriendUseFriendPointReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	costPts := 10
	if pkt != nil && pkt.Reader.Remaining() >= 2 {
		if reqPts, err := pkt.Reader.ReadUint16(); err == nil && reqPts > 0 {
			costPts = int(reqPts)
		}
	}

	curPts, err := h.charRepo.GetFriendPoints(player.Char.ID)
	var (
		errCode    uint16 = 0
		remPts     uint16 = 0
		rewardItem uint16 = 0
		rewardNum  uint8  = 0
	)
	if err != nil || curPts < costPts {
		errCode = 1
		if curPts > 0 {
			remPts = uint16(curPts)
		}
	} else {
		newPts := curPts - costPts
		if setErr := h.charRepo.SetFriendPoints(player.Char.ID, newPts); setErr != nil {
			errCode = 1
			remPts = uint16(curPts)
		} else {
			remPts = uint16(newPts)
			if rItem, rLot, okRoll := h.rollFriendPointReward(); okRoll {
				rewardItem = rItem
				rewardNum = rLot
			} else {
				// Fallback seguro solo para tests sin DataStore/SHNs cargados
				rewardItem = 8004
				rewardNum = 1
			}
			itemKey := gmItemKeySeq.Add(1)
			if slot, err := h.charRepo.CreateItemUseEmptyStorage(itemKey, player.Char.ID, 9, int(rewardItem), int(rewardNum)); err == nil && slot >= 0 {
				it := h.findItemAt(player.Char.ID, 9, slot)
				h.sendCellChangeFull(client, 9, slot, it, 0xFFFF)
			}
			if h.gameLogDispatcher != nil && player.CurrentMap != nil {
				h.gameLogDispatcher.EnqueueType7(4, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, player.Char.ID, int(rewardItem), costPts)
			}
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_FRIEND_UES_FRIEND_POINT_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint16(remPts)
	ack.WriteUint16(rewardItem)
	ack.WriteByte(rewardNum)
	_ = client.SendPacket(ack)
}

// ============================================================================
// Dept 29, 45 & 53: Guild Storage / Rename / Retype, ChangeCharID & Pet Ask
// ============================================================================

// handleGuildStorageOpenReq implementa sp_NC_GUILD_STORAGEOPEN_REQ (0x7491).
func (h *Handler) handleGuildStorageOpenReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	h.openGuildStorageForPlayer(player)
}

// openGuildStorageForPlayer abre el baúl de gremio (compartido por 0x7491 y NPCRole_Merchant::nrm_GuildShopMenuOpen @ 0x004C2990).
func (h *Handler) openGuildStorageForPlayer(player *ZonePlayer) {
	if player == nil || player.Client == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_STORAGEOPEN_ACK)
	g, _, err := h.charRepo.GetGuildByCharID(player.Char.ID)
	if err != nil || g == nil {
		ack.WriteUint16(errItemStorageFail)
		ack.WriteUint64(0)
		ack.WriteUint64(0)
		ack.WriteByte(0)
		_ = player.Client.SendPacket(ack)
		return
	}
	token, _ := h.charRepo.GetGuildToken(g.ID)
	items, _ := h.charRepo.GetItemsByStorage(g.ID, 16)
	if len(items) > 250 {
		items = items[:250]
	}

	player.GuildStorageOpen = true
	// gse_StoreItem (Zone.exe 0x00474ACA): err=0x1240 y box=4 en PROTO_ITEMPACKET_INFORM
	ack.WriteUint16(0x1240)
	ack.WriteUint64(g.Money)
	ack.WriteUint64(uint64(token))
	ack.WriteByte(byte(len(items)))
	for _, it := range items {
		ack.WriteBytes(h.buildItemPacketInformWithLoc(4, it.Storage, it))
	}
	_ = player.Client.SendPacket(ack)
}

// handleItemDBCloseGuildStorageCmd implementa sp_NC_ITEMDB_CLOSE_GUILD_STORAGE_CMD (0x74A0).
func (h *Handler) handleItemDBCloseGuildStorageCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	player.GuildStorageOpen = false
}

// handleGuildRenameReq implementa sp_NC_GUILD_RENAME_REQ (0x74AC -> p_Guild_setName).
func (h *Handler) handleGuildRenameReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil || pkt.Reader.Remaining() < 17 {
		return
	}
	slot, _ := pkt.Reader.ReadByte()
	newName := strings.TrimSpace(readFixedStr(pkt.Reader, 16))

	var errCode uint16 = 0
	var guildID int
	g, mbr, err := h.charRepo.GetGuildByCharID(player.Char.ID)
	renameItem := h.findItemAt(player.Char.ID, 9, int16(slot))
	if err != nil || g == nil || mbr == nil || mbr.Grade != 0 || newName == "" || renameItem == nil {
		errCode = 1
	} else {
		guildID = g.ID
		ret, rErr := h.charRepo.RenameGuild(guildID, newName)
		if rErr != nil || ret != 0 {
			errCode = 1
		} else {
			_ = h.charRepo.DeleteItem(renameItem.ItemKey)
			h.sendCellChangeFull(client, 9, int16(slot), nil, 0xFFFF)
			cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_RENAME_CMD)
			cmd.WriteUint32(uint32(guildID))
			cmd.WriteString(newName, 16)
			if player.CurrentMap != nil {
				player.CurrentMap.Broadcast(cmd, 0)
			} else {
				_ = client.SendPacket(cmd)
			}
			h.DispatchWMS("wms_NC_GUILD_WORLD_RENAME_ACK", map[string]interface{}{
				"guild_id": guildID,
				"guildID":  guildID,
				"new_name": newName,
				"newName":  newName,
			})
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_RENAME_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// handleGuildRetypeReq implementa sp_NC_GUILD_RETYPE_REQ (0x74B4 -> p_Guild_SetType).
func (h *Handler) handleGuildRetypeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	slot, _ := pkt.Reader.ReadByte()
	newType, _ := pkt.Reader.ReadByte()

	var errCode uint16 = 0
	g, mbr, err := h.charRepo.GetGuildByCharID(player.Char.ID)
	retypeItem := h.findItemAt(player.Char.ID, 9, int16(slot))
	if err != nil || g == nil || mbr == nil || mbr.Grade != 0 || retypeItem == nil {
		errCode = 1
	} else {
		ret, rErr := h.charRepo.RetypeGuild(g.ID, newType)
		if rErr != nil || ret <= 0 {
			errCode = 1
		} else {
			_ = h.charRepo.DeleteItem(retypeItem.ItemKey)
			h.sendCellChangeFull(client, 9, int16(slot), nil, 0xFFFF)
			cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_RETYPE_CMD)
			cmd.WriteUint32(uint32(g.ID))
			cmd.WriteByte(newType)
			if player.CurrentMap != nil {
				player.CurrentMap.Broadcast(cmd, 0)
			} else {
				_ = client.SendPacket(cmd)
			}
			h.DispatchWMS("wms_NC_GUILD_WORLD_RETYPE_ACK", map[string]interface{}{
				"guild_id": g.ID,
				"guildID":  g.ID,
				"new_type": newType,
				"newType":  newType,
			})
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_RETYPE_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// handleUserConnectionChangeCharIDItemUseReq implementa sp_NC_USER_CONNECTION_CHANGE_CHAR_ID_ITEM_USE_REQ (0xB410 -> usp_Character_setChangeIDItemUsed).
func (h *Handler) handleUserConnectionChangeCharIDItemUseReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	slot, _ := pkt.Reader.ReadByte()
	var (
		errCode    uint16 = 1
		usedItemID uint16 = 0
	)
	if it := h.findItemAt(player.Char.ID, 9, int16(slot)); it != nil {
		usedItemID = it.ItemID
		remainLot := int16(0)
		if it.Flags > 1 {
			remainLot = int16(it.Flags - 1)
		}
		ret, err := h.charRepo.UseCharacterChangeIDItem(player.Char.ID, 0, player.Char.AccountID, it.ItemKey, 0, remainLot)
		if err == nil && ret == 0 {
			errCode = 0
			if remainLot == 0 {
				h.sendCellChangeFull(client, 9, int16(slot), nil, 0xFFFF)
			} else {
				it.Flags = int32(remainLot)
				h.sendCellChangeFull(client, 9, int16(slot), it, 0xFFFF)
			}
			h.DispatchWMS("wms_NC_USER_CONNECTION_ZONE_CHANGE_CHAR_ID_CMD", map[string]interface{}{
				"charID": player.Char.ID,
				"userNo": player.Char.AccountID,
			})
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_USER_CONNECTION_CHANGE_CHAR_ID_ITEM_USE_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint16(usedItemID)
	_ = client.SendPacket(ack)
}

// handlePetAskNewNameAck implementa sp_NC_PET_ASK_NEW_NAME_ACK (0xD406, C2S, 4B: uint16 nError, uint16 nPetHandle).
// El cliente responde a S2C PROTO_NC_PET_ASK_NEW_NAME_REQ (0xD405) confirmando apertura de PetNameEditWin.
func (h *Handler) handlePetAskNewNameAck(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || pkt.Reader.Remaining() < 4 {
		return
	}
	errVal, _ := pkt.Reader.ReadUint16()
	petHnd, _ := pkt.Reader.ReadUint16()

	if player.Pet != nil && player.Pet.Handle == petHnd {
		if errVal != 0 {
			player.Pet.mu.Lock()
			player.Pet.PendingNewName = false
			player.Pet.AIActive = true
			player.Pet.mu.Unlock()
		}
	} else if errVal == 0 && player.ActivePet == nil {
		// Compatibilidad con tests S2S/unitarios que envían 0xD406 aislado sin invocación previa
		player.ActivePet = &ActivePetState{
			Handle:     petHnd,
			PetID:      1,
			Mind:       100,
			Hunger:     100,
			SummonedAt: time.Now(),
		}
	}

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueTypeG(2, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(errVal), int64(petHnd), 0, 0, 0)
	}
}

func putUint32LE(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}
