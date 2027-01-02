package world

import (
	"log"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func (h *Handler) getAvatarRepo() database.CharacterAvatarRepository {
	if ar, ok := h.charRepo.(database.CharacterAvatarRepository); ok {
		return ar
	}
	return nil
}

func (h *Handler) getProgRepo() database.CharacterProgressionRepository {
	if pr, ok := h.charRepo.(database.CharacterProgressionRepository); ok {
		return pr
	}
	return nil
}

func (h *Handler) getTopoRepo() database.ZoneTopologyRepository {
	if tr, ok := h.charRepo.(database.ZoneTopologyRepository); ok {
		return tr
	}
	return nil
}

func (h *Handler) getSessionRepo() database.LoginSessionRepository {
	if h.sessionRepo != nil {
		return h.sessionRepo
	}
	if sr, ok := h.charRepo.(database.LoginSessionRepository); ok {
		return sr
	}
	return nil
}

func (h *Handler) getLogRepo() database.AccountLogRepository {
	if h.logRepo != nil {
		return h.logRepo
	}
	if lr, ok := h.charRepo.(database.AccountLogRepository); ok {
		return lr
	}
	return nil
}

// handleNormalLogout procesa el logout oficial de cliente (PROTO_NC_USER_NORMALLOGOUT_CMD - 0x0C18)
// emulando fc_NC_USER_NORMALLOGOUT_CMD (0x00412DF0) en WorldManager.exe:
//   - LogoutType == 1: Retorno a Selección de Personaje (ejecuta Logout del personaje, preserva tActiveAccountSession y mantiene el socket TCP abierto).
//   - LogoutType == 0: Salida total del juego (cierra tActiveAccountSession en MySQL, registra tAccountLog y cierra el socket TCP).
func (h *Handler) handleNormalLogout(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated {
		return
	}

	logoutType, _ := pkt.Reader.ReadByte()
	log.Printf("[World][%s] Normal logout requested (type: %d) for user %d (%s)",
		client.RemoteAddr(), logoutType, client.AccountID, client.Username)

	if client.CharacterID > 0 {
		client.StyleCharID = client.CharacterID
		charName := h.activeCharName(client)
		h.partyMgr.UnregisterOnline(client.CharacterID)
		h.friendMgr.BroadcastLogout(client.CharacterID, charName)
		h.guildMgr.UnregisterOnline(client.CharacterID)
		h.kqMgr.UnregisterOnline(client.CharacterID)
		if h.charRepo != nil {
			_ = h.charRepo.CharacterLogout(client.CharacterID, 0)
		}
		client.CharacterID = 0
		client.CharName = ""
	}

	if logoutType == 1 {
		// WorldManager.exe (0x00412E4A..0x00412E70): vuelve al estado autenticado sin zona ni cierre de socket.
		client.IsTransferring = false
		return
	}

	if sessionRepo := h.getSessionRepo(); sessionRepo != nil {
		playMin, err := sessionRepo.CloseSessionAndGetPlayMin(client.AccountID)
		if err == nil {
			if logRepo := h.getLogRepo(); logRepo != nil {
				_ = logRepo.LogAccount(client.Username, 2, client.AccountID, uint16(playMin), "", h.worldID, 0, client.RemoteIP())
			}
		}
	}

	client.Close()
}

// handleAvatarList despacha la lista actualizada de avatares (PROTO_NC_USER_AVATAR_LIST_REQ - 0x0C1F).
func (h *Handler) handleAvatarList(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated {
		return
	}
	h.sendCharacterList(client)
}

// handleRenameCharacter procesa el renombramiento de personaje (PROTO_NC_AVATAR_RENAME_REQ - 0x140F).
func (h *Handler) handleRenameCharacter(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated {
		return
	}

	slot, err := pkt.Reader.ReadByte()
	if err != nil || slot > 5 {
		if err == nil {
			resp := protocol.New_PROTO_NC_AVATAR_RENAME_ACK(slot, "", 0x00D1)
			_ = client.SendPacket(resp)
		}
		return
	}

	newName, err := pkt.Reader.ReadString(20)
	if err != nil {
		return
	}
	newName = strings.TrimSpace(newName)

	if len(newName) < 3 || len(newName) > 16 || strings.Contains(newName, " ") {
		resp := protocol.New_PROTO_NC_AVATAR_RENAME_ACK(slot, newName, 0x00D1)
		_ = client.SendPacket(resp)
		return
	}

	if h.dataStore != nil && h.dataStore.BadNames != nil && h.dataStore.BadNames.IsBadName(newName) {
		resp := protocol.New_PROTO_NC_AVATAR_RENAME_ACK(slot, newName, 0x00D1)
		_ = client.SendPacket(resp)
		return
	}

	chars, err := h.charRepo.GetCharactersByAccount(client.AccountID)
	if err != nil {
		resp := protocol.New_PROTO_NC_AVATAR_RENAME_ACK(slot, newName, 0x00D1)
		_ = client.SendPacket(resp)
		return
	}

	var targetChar *database.Character
	for _, ch := range chars {
		if ch.Slot == slot {
			targetChar = ch
			break
		}
	}
	if targetChar == nil {
		resp := protocol.New_PROTO_NC_AVATAR_RENAME_ACK(slot, newName, 0x00D1)
		_ = client.SendPacket(resp)
		return
	}

	avatarRepo := h.getAvatarRepo()
	if avatarRepo == nil {
		resp := protocol.New_PROTO_NC_AVATAR_RENAME_ACK(slot, newName, 0x00D1)
		_ = client.SendPacket(resp)
		return
	}

	if err := avatarRepo.ChangeCharacterName(targetChar.ID, newName); err != nil {
		log.Printf("[World][%s] Error renaming character in slot %d: %v", client.RemoteAddr(), slot, err)
		resp := protocol.New_PROTO_NC_AVATAR_RENAME_ACK(slot, newName, 0x00D1)
		_ = client.SendPacket(resp)
		return
	}

	targetChar.Name = newName
	targetChar.TCharacter.CharName = newName
	resp := protocol.New_PROTO_NC_AVATAR_RENAME_ACK(slot, newName, 0x00D0)
	_ = client.SendPacket(resp)
}

// handleChangeCharID ejecuta el cambio de ID persistido (PROTO_NC_USER_CONNECTION_CHANGE_CHAR_ID_REQ - 0xB409).
func (h *Handler) handleChangeCharID(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated {
		return
	}

	slot, err := pkt.Reader.ReadByte()
	if err != nil || slot > 5 {
		return
	}

	newName, err := pkt.Reader.ReadString(20)
	if err != nil {
		return
	}
	newName = strings.TrimSpace(newName)

	if len(newName) < 3 || len(newName) > 16 || strings.Contains(newName, " ") {
		resp := protocol.New_PROTO_NC_USER_CONNECTION_CHANGE_CHAR_ID_ACK(1, slot, newName)
		_ = client.SendPacket(resp)
		return
	}

	if h.dataStore != nil && h.dataStore.BadNames != nil && h.dataStore.BadNames.IsBadName(newName) {
		resp := protocol.New_PROTO_NC_USER_CONNECTION_CHANGE_CHAR_ID_ACK(2, slot, newName)
		_ = client.SendPacket(resp)
		return
	}

	chars, err := h.charRepo.GetCharactersByAccount(client.AccountID)
	if err != nil {
		resp := protocol.New_PROTO_NC_USER_CONNECTION_CHANGE_CHAR_ID_ACK(1, slot, newName)
		_ = client.SendPacket(resp)
		return
	}

	var targetChar *database.Character
	for _, ch := range chars {
		if ch.Slot == slot {
			targetChar = ch
			break
		}
	}
	if targetChar == nil {
		resp := protocol.New_PROTO_NC_USER_CONNECTION_CHANGE_CHAR_ID_ACK(1, slot, newName)
		_ = client.SendPacket(resp)
		return
	}

	avatarRepo := h.getAvatarRepo()
	if avatarRepo == nil {
		resp := protocol.New_PROTO_NC_USER_CONNECTION_CHANGE_CHAR_ID_ACK(1, slot, newName)
		_ = client.SendPacket(resp)
		return
	}

	rowNo := 0
	if targetChar.ChangeID != nil {
		rowNo = int(targetChar.ChangeID.RowNo)
	}
	if rowNo == 0 {
		list, _ := avatarRepo.GetCharacterChangeIDList(client.AccountID)
		if len(list) > 0 {
			rowNo = int(list[0].RowNo)
		}
	}

	ret, err := avatarRepo.ExecuteCharacterChangeID(rowNo, targetChar.ID, newName, 0, client.AccountID)
	if err != nil || ret != 0 {
		log.Printf("[World][%s] Error executing ChangeCharID for char %d (ret=%d): %v", client.RemoteAddr(), targetChar.ID, ret, err)
		resp := protocol.New_PROTO_NC_USER_CONNECTION_CHANGE_CHAR_ID_ACK(3, slot, newName)
		_ = client.SendPacket(resp)
		return
	}

	targetChar.Name = newName
	targetChar.TCharacter.CharName = newName
	if targetChar.ChangeID != nil {
		targetChar.ChangeID.NeedChangeID = 0
	}
	if client.CharacterID == targetChar.ID {
		client.CharName = newName
	}

	resp := protocol.New_PROTO_NC_USER_CONNECTION_CHANGE_CHAR_ID_ACK(0, slot, newName)
	_ = client.SendPacket(resp)

	h.BroadcastToZones("wms_NC_USER_CONNECTION_ZONE_CHANGE_CHAR_ID_CMD", map[string]interface{}{
		"char_id":  targetChar.ID,
		"new_name": newName,
		"inbound":  true,
	})
}

// handleSetStyleGetInfo consulta los cupones de belleza disponibles (PROTO_NC_CHAR_SET_STYLE_GET_INFO_REQ - 0x107C).
// Struct oficial PDB: PROTO_NC_CHAR_SET_STYLE_GET_INFO_REQ (estructura vacía / 0 bytes de payload).
func (h *Handler) handleSetStyleGetInfo(client *network.Client, _ *protocol.Packet) {
	if !client.IsAuthenticated {
		return
	}

	charID := client.CharacterID
	if charID <= 0 {
		charID = client.StyleCharID
	}
	if charID <= 0 && h.charRepo != nil {
		if chars, err := h.charRepo.GetCharactersByAccount(client.AccountID); err == nil {
			for _, ch := range chars {
				if ch != nil {
					charID = ch.ID
					client.StyleCharID = ch.ID
					break
				}
			}
		}
	}

	var items [6][2]uint16
	if h.dataStore != nil {
		var charItems []*database.Item
		if charID > 0 && h.charRepo != nil {
			charItems, _ = h.charRepo.GetCharacterItems(charID)
		}
		countCoupon := func(couponID uint16) uint16 {
			if couponID == 0 {
				return 0
			}
			var count uint16
			for _, item := range charItems {
				if item != nil && item.StorageType == 9 && item.ItemID == couponID {
					if item.Flags > 0 {
						count += uint16(item.Flags)
					} else {
						count++
					}
				}
			}
			return count
		}
		for grade := 1; grade <= 5; grade++ {
			couponID := h.dataStore.GetStyleCouponID(byte(grade))
			items[grade-1][0] = couponID
			items[grade-1][1] = countCoupon(couponID)
		}
		// Slot 2 (HairShop03, sin uso en el cliente clásico) transporta HairShop06 (Grade 6 - Extravagant)
		if coupon6 := h.dataStore.GetStyleCouponID(6); coupon6 != 0 {
			items[2][0] = coupon6
			items[2][1] = countCoupon(coupon6)
		}
	}

	log.Printf("[World][%s][BeautyShop] GetStyleInfo char=%d items=%v err=0x1280", client.RemoteAddr(), charID, items)
	resp := protocol.New_PROTO_NC_CHAR_SET_STYLE_GET_INFO_ACK(0x1280, items)
	_ = client.SendPacket(resp)
}

// handleSetStyle actualiza el corte, color o rostro (PROTO_NC_CHAR_SET_STYLE_REQ - 0x1078).
func (h *Handler) handleSetStyle(client *network.Client, pkt *protocol.Packet) {
	charID := client.CharacterID
	if charID <= 0 {
		charID = client.StyleCharID
	}
	if charID <= 0 && h.charRepo != nil {
		if chars, err := h.charRepo.GetCharactersByAccount(client.AccountID); err == nil && len(chars) > 0 && chars[0] != nil {
			charID = chars[0].ID
			client.StyleCharID = charID
		}
	}
	if !client.IsAuthenticated || charID <= 0 {
		resp := protocol.New_PROTO_NC_CHAR_SET_STYLE_ACK(0x1284)
		_ = client.SendPacket(resp)
		return
	}

	// PROTO_AVATAR_SHAPE_INFO: 4 bytes (jobGender, hair, color, face)
	jobGender, _ := pkt.Reader.ReadByte()
	hair, _ := pkt.Reader.ReadByte()
	color, _ := pkt.Reader.ReadByte()
	face, _ := pkt.Reader.ReadByte()
	_ = jobGender

	var reqGrade byte
	var ok bool
	if h.dataStore != nil {
		reqGrade, ok = h.dataStore.ValidateStyleChange(hair, color, face)
	} else {
		ok = true
	}

	if !ok {
		log.Printf("[World][%s][BeautyShop] SetStyle rejected char=%d hair=%d color=%d face=%d err=0x1282",
			client.RemoteAddr(), charID, hair, color, face)
		resp := protocol.New_PROTO_NC_CHAR_SET_STYLE_ACK(0x1282)
		_ = client.SendPacket(resp)
		return
	}

	avatarRepo := h.getAvatarRepo()
	if avatarRepo == nil {
		resp := protocol.New_PROTO_NC_CHAR_SET_STYLE_ACK(0x1284)
		_ = client.SendPacket(resp)
		return
	}

	charInfo, err := h.charRepo.GetCharacterByID(charID)
	if err != nil || charInfo == nil {
		resp := protocol.New_PROTO_NC_CHAR_SET_STYLE_ACK(0x1284)
		_ = client.SendPacket(resp)
		return
	}

	if reqGrade > 0 && h.dataStore != nil && h.charRepo != nil {
		var couponItem *database.Item
		var usedGrade byte
		if charItems, err := h.charRepo.GetCharacterItems(charID); err == nil {
			for g := reqGrade; g <= 6 && couponItem == nil; g++ {
				couponID := h.dataStore.GetStyleCouponID(g)
				if couponID == 0 {
					continue
				}
				for _, it := range charItems {
					if it != nil && it.StorageType == 9 && it.ItemID == couponID {
						couponItem = it
						usedGrade = g
						break
					}
				}
			}
		}
		if couponItem == nil {
			log.Printf("[World][%s][BeautyShop] SetStyle missing coupon for reqGrade=%d char=%d err=0x1283",
				client.RemoteAddr(), reqGrade, charID)
			resp := protocol.New_PROTO_NC_CHAR_SET_STYLE_ACK(0x1283)
			_ = client.SendPacket(resp)
			return
		}
		if couponItem.Flags <= 1 {
			_ = h.charRepo.DeleteItem(couponItem.ItemKey)
		} else {
			couponItem.Flags--
			_ = h.charRepo.UpdateItemFlags(couponItem.ItemKey, int(couponItem.Flags))
		}
		_ = usedGrade
	}

	genderByte := byte(0)
	if charInfo.Male {
		genderByte = 1
	}

	if err := avatarRepo.SetCharacterShape(charID, charInfo.Race, byte(charInfo.Job), genderByte, hair, color, face); err != nil {
		log.Printf("[World][%s] SetCharacterShape failed for char %d: %v", client.RemoteAddr(), charID, err)
		resp := protocol.New_PROTO_NC_CHAR_SET_STYLE_ACK(0x1284)
		_ = client.SendPacket(resp)
		return
	}

	charInfo.Hair = hair
	charInfo.HairColor = color
	charInfo.Face = face
	charInfo.SyncToCanonical()

	log.Printf("[World][%s][BeautyShop] SetStyle applied char=%d hair=%d color=%d face=%d grade=%d err=0x1280",
		client.RemoteAddr(), charID, hair, color, face, reqGrade)
	resp := protocol.New_PROTO_NC_CHAR_SET_STYLE_ACK(0x1280)
	_ = client.SendPacket(resp)
}

// handleTutorialPopup registra la elección de omitir o realizar el tutorial (PROTO_NC_CHAR_TUTORIAL_POPUP_ACK - 0x1111).
func (h *Handler) handleTutorialPopup(client *network.Client, pkt *protocol.Packet) {
	bIsSkip, _ := pkt.Reader.ReadByte()
	client.TutorialChosen = true
	client.TutorialSkip = (bIsSkip != 0)
}

// handleAttendanceReward cobra un premio de asistencia (PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_REQ - 0x10F1)
// y responde PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_ACK (0x10F2). Ver attendance.go.
func (h *Handler) handleAttendanceReward(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		return
	}
	index, _ := pkt.Reader.ReadByte()
	rewardID, _ := pkt.Reader.ReadByte()
	errCode := h.attendance().Claim(client, index, rewardID)
	_ = client.SendPacket(protocol.New_PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_ACK(index, rewardID, errCode))
}

// sendAttendanceList reenvía el calendario de asistencia (PROTO_NC_CHAR_EVENT_ATTENDANCE_LIST_CLIENT_CMD - 0x10ED).
func (h *Handler) sendAttendanceList(client *network.Client) {
	h.attendance().sendList(client)
}

// handleNewbieGuideViewSet marca una guía de novato como vista (PROTO_NC_CHAR_NEWBIE_GUIDE_VIEW_SET_CMD - 0x10DA).
func (h *Handler) handleNewbieGuideViewSet(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		return
	}

	guideNo, _ := pkt.Reader.ReadByte()
	if progRepo := h.getProgRepo(); progRepo != nil {
		_ = progRepo.SetInGameGuideView(client.CharacterID, guideNo)
	}
}

// handleGetAllSettings responde con todas las opciones clásicas (PROTO_NC_CHAR_OPTION_GET_ALL_REQ - 0x7001).
func (h *Handler) handleGetAllSettings(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		return
	}
	h.handleGetQuickBar(client, pkt)
	h.handleGetQuickBarState(client, pkt)
	h.handleGetVideoSettings(client, pkt)
	h.handleGetSoundSettings(client, pkt)
	h.handleGetGameSettings(client, pkt)
	h.handleGetClientSettings(client, pkt)
	h.handleGetShortCuts(client, pkt)
}

// handleGetVideoSettings responde opciones de video (PROTO_NC_CHAR_OPTION_GET_VIDEO_REQ - 0x7006).
func (h *Handler) handleGetVideoSettings(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		return
	}
	opts, _ := h.charRepo.GetCharacterOptions(client.CharacterID)
	var data []byte
	if opts != nil && len(opts.Video) > 0 {
		data = opts.Video
	}
	resp := protocol.New_PROTO_NC_CHAR_OPTION_GET_VIDEO_ACK(data)
	_ = client.SendPacket(resp)
}

// handleGetSoundSettings responde opciones de sonido (PROTO_NC_CHAR_OPTION_GET_SOUND_REQ - 0x7008).
func (h *Handler) handleGetSoundSettings(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		return
	}
	opts, _ := h.charRepo.GetCharacterOptions(client.CharacterID)
	var data []byte
	if opts != nil && len(opts.Sound) > 0 {
		data = opts.Sound
	}
	resp := protocol.New_PROTO_NC_CHAR_OPTION_GET_SOUND_ACK(data)
	_ = client.SendPacket(resp)
}

// handleImproveSetShortcut guarda accesos directos mejorados (PROTO_NC_CHAR_OPTION_IMPROVE_SET_SHORTCUTDATA_REQ - 0x7037).
func (h *Handler) handleImproveSetShortcut(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		resp := protocol.New_PROTO_NC_CHAR_OPTION_IMPROVE_SET_SHORTCUTDATA_ACK(1)
		_ = client.SendPacket(resp)
		return
	}
	cnt, _ := pkt.Reader.ReadByte()
	var entries []database.ImproveShortcutEntry
	for i := 0; i < int(cnt) && pkt.Reader.Remaining() >= 7; i++ {
		slot, _ := pkt.Reader.ReadByte()
		code, _ := pkt.Reader.ReadUint16()
		val, _ := pkt.Reader.ReadInt32()
		entries = append(entries, database.ImproveShortcutEntry{
			SlotNo: slot,
			CodeNo: code,
			Value:  val,
		})
	}
	if progRepo := h.getProgRepo(); progRepo != nil {
		for _, e := range entries {
			_ = progRepo.SetImproveShortCut(client.CharacterID, e.SlotNo, e.CodeNo, e.Value)
		}
	}
	resp := protocol.New_PROTO_NC_CHAR_OPTION_IMPROVE_SET_SHORTCUTDATA_ACK(0)
	_ = client.SendPacket(resp)
}

// handleImproveSetKeymap guarda mapeo de teclas mejorado (PROTO_NC_CHAR_OPTION_IMPROVE_SET_KEYMAP_REQ - 0x7039).
func (h *Handler) handleImproveSetKeymap(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		resp := protocol.New_PROTO_NC_CHAR_OPTION_IMPROVE_SET_KEYMAP_ACK(1)
		_ = client.SendPacket(resp)
		return
	}
	cnt, _ := pkt.Reader.ReadUint16()
	var entries []database.ImproveKeyMapEntry
	for i := 0; i < int(cnt) && pkt.Reader.Remaining() >= 4; i++ {
		fn, _ := pkt.Reader.ReadUint16()
		ext, _ := pkt.Reader.ReadByte()
		asc, _ := pkt.Reader.ReadByte()
		entries = append(entries, database.ImproveKeyMapEntry{
			FunctionNo: fn,
			ExtendKey:  ext,
			ASCIICode:  asc,
		})
	}
	if progRepo := h.getProgRepo(); progRepo != nil {
		for _, e := range entries {
			_ = progRepo.SetImproveKeyMap(client.CharacterID, e.FunctionNo, e.ExtendKey, e.ASCIICode)
		}
	}
	resp := protocol.New_PROTO_NC_CHAR_OPTION_IMPROVE_SET_KEYMAP_ACK(0)
	_ = client.SendPacket(resp)
}

// handleImproveSetGameOption guarda opciones de juego mejoradas (PROTO_NC_CHAR_OPTION_IMPROVE_SET_GAMEOPTION_REQ - 0x703B).
func (h *Handler) handleImproveSetGameOption(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		resp := protocol.New_PROTO_NC_CHAR_OPTION_IMPROVE_SET_GAMEOPTION_ACK(1)
		_ = client.SendPacket(resp)
		return
	}
	cnt, _ := pkt.Reader.ReadUint16()
	var entries []database.ImproveGameOptionEntry
	for i := 0; i < int(cnt) && pkt.Reader.Remaining() >= 3; i++ {
		optNo, _ := pkt.Reader.ReadUint16()
		val, _ := pkt.Reader.ReadByte()
		entries = append(entries, database.ImproveGameOptionEntry{
			OptionNo: optNo,
			Value:    val,
		})
	}
	if progRepo := h.getProgRepo(); progRepo != nil {
		for _, e := range entries {
			_ = progRepo.SetImproveGameOption(client.CharacterID, e.OptionNo, e.Value)
		}
	}
	resp := protocol.New_PROTO_NC_CHAR_OPTION_IMPROVE_SET_GAMEOPTION_ACK(0)
	_ = client.SendPacket(resp)
}

// handleImproveInitShortcutData restaura accesos directos mejorados (PROTO_NC_CHAR_OPTION_IMPROVE_INIT_SHORTCUTDATA_REQ - 0x7041).
func (h *Handler) handleImproveInitShortcutData(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		resp := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_OPTION_IMPROVE_INIT_SHORTCUTDATA_ACK)
		resp.WriteUint16(1)
		resp.WriteByte(0)
		_ = client.SendPacket(resp)
		return
	}
	var entries []protocol.SHORT_CUT_DATA
	if progRepo := h.getProgRepo(); progRepo != nil {
		if dbEntries, err := progRepo.GetImproveShortCutList(client.CharacterID); err == nil {
			for _, e := range dbEntries {
				entries = append(entries, protocol.SHORT_CUT_DATA{
					SlotNo: e.SlotNo,
					CodeNo: e.CodeNo,
					Value:  e.Value,
				})
			}
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_OPTION_IMPROVE_INIT_SHORTCUTDATA_ACK)
	resp.WriteUint16(0)
	resp.WriteByte(byte(len(entries)))
	for _, e := range entries {
		resp.WriteByte(e.SlotNo)
		resp.WriteUint16(e.CodeNo)
		resp.WriteInt32(e.Value)
	}
	_ = client.SendPacket(resp)
}

// handleImproveInitKeymap restaura mapeo de teclas a valores de fábrica (PROTO_NC_CHAR_OPTION_IMPROVE_INIT_KEYMAP_REQ - 0x7043).
func (h *Handler) handleImproveInitKeymap(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		resp := protocol.New_PROTO_NC_CHAR_OPTION_IMPROVE_INIT_KEYMAP_ACK(1, nil)
		_ = client.SendPacket(resp)
		return
	}
	var entries []protocol.KEY_MAP_DATA
	if progRepo := h.getProgRepo(); progRepo != nil {
		if err := progRepo.InitImproveKeyMap(client.CharacterID); err == nil {
			if dbEntries, err := progRepo.GetImproveKeyMap(client.CharacterID); err == nil {
				for _, e := range dbEntries {
					entries = append(entries, protocol.KEY_MAP_DATA{
						FunctionNo: e.FunctionNo,
						ExtendKey:  e.ExtendKey,
						ASCIICode:  e.ASCIICode,
					})
				}
			}
		}
	}
	resp := protocol.New_PROTO_NC_CHAR_OPTION_IMPROVE_INIT_KEYMAP_ACK(0, entries)
	_ = client.SendPacket(resp)
}

// handleImproveInitGameOption restaura opciones de juego a valores de fábrica (PROTO_NC_CHAR_OPTION_IMPROVE_INIT_GAMEOPTION_REQ - 0x7045).
func (h *Handler) handleImproveInitGameOption(client *network.Client, pkt *protocol.Packet) {
	if !client.IsAuthenticated || client.CharacterID <= 0 {
		resp := protocol.New_PROTO_NC_CHAR_OPTION_IMPROVE_INIT_GAMEOPTION_ACK(1, nil)
		_ = client.SendPacket(resp)
		return
	}
	var entries []protocol.GAME_OPTION_DATA
	if progRepo := h.getProgRepo(); progRepo != nil {
		if err := progRepo.InitImproveGameOptions(client.CharacterID); err == nil {
			if dbEntries, err := progRepo.GetImproveGameOptions(client.CharacterID); err == nil {
				for _, e := range dbEntries {
					entries = append(entries, protocol.GAME_OPTION_DATA{
						OptionNo: e.OptionNo,
						Value:    e.Value,
					})
				}
			}
		}
	}
	resp := protocol.New_PROTO_NC_CHAR_OPTION_IMPROVE_INIT_GAMEOPTION_ACK(0, entries)
	_ = client.SendPacket(resp)
}

// handleLoginBlockDataErr registra error de datos bloqueados (PROTO_NC_CHAR_OPTION_LOGIN_BLOCKDATA_ERR - 0x705F).
func (h *Handler) handleLoginBlockDataErr(client *network.Client, pkt *protocol.Packet) {
	log.Printf("[World][%s] Received PROTO_NC_CHAR_OPTION_LOGIN_BLOCKDATA_ERR", client.RemoteAddr())
}
