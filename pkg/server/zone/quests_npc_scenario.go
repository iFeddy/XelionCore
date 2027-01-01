package zone

import (
	"encoding/binary"
	"fmt"
	"log"
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/script/lua"
	glua "github.com/yuin/gopher-lua"
)

const (
	maxSimultaneousDoingQuests = 20 // Límite oficial de misiones activas simultáneas
	maxNormalInventorySlots    = 96 // 4 páginas x 24 slots (StorageType=9)
	questDropRateScale         = 1000000
)

// Offsets oficiales dentro del blob de 30B (Status u8 + PLAYER_QUEST_DATA 29B) de PLAYER_QUEST_INFO (sizeof=32B en Zone.pdb).
const (
	qdataStatus      = 0  // unsigned char Status
	qdataStartTime   = 1  // __int64 StartTime (+0 en PLAYER_QUEST_DATA)
	qdataEndTime     = 9  // __int64 EndTime (+8 en PLAYER_QUEST_DATA)
	qdataRepeatCount = 17 // unsigned int RepeatCount (+16 en PLAYER_QUEST_DATA)
	qdataProgress    = 21 // unsigned char ProgressStep (+20 en PLAYER_QUEST_DATA)
	qdataMobCount    = 22 // unsigned char[5] End_NPCMobCount (+21 en PLAYER_QUEST_DATA)
	qdataEndLocScen  = 27 // bitfield End_Location / End_Scenario (+26 en PLAYER_QUEST_DATA)
	qdataRunTimeSec  = 28 // unsigned short End_RunningTimeSec (+27 en PLAYER_QUEST_DATA)
)

// Comandos oficiales enum QUEST_SCRIPT_COMMAND en Zone.pdb (STRUCT_QSC sizeof=101).
const (
	qscNone     uint32 = 0
	qscSay      uint32 = 2
	qscScenario uint32 = 3
	qscAccept   uint32 = 6
	qscCancel   uint32 = 7
	qscProgress uint32 = 8
	qscFailed   uint32 = 9
	qscDone     uint32 = 10
	qscLink     uint32 = 11
)

func writeStructQSC(pw *protocol.PacketWriter, cmd uint32, isPigeon byte, data []byte) {
	var qsc [101]byte
	binary.LittleEndian.PutUint32(qsc[0:4], cmd)
	qsc[4] = isPigeon
	if len(data) > 0 {
		copy(qsc[5:101], data)
	}
	pw.WriteBytes(qsc[:])
}

// ============================================================================
// ZoneMap Bridge Implementations (Quests, Mensajes, NPCs y Tutorial)
// ============================================================================

func (m *ZoneMap) bridgeCastTeleport(handle uint32, mapName string, x, y float64) {
	if m == nil || m.handler == nil {
		return
	}
	if mapName == "" {
		mapName = m.MapID
	}
	if handle == 0 {
		for _, p := range m.GetPlayers() {
			m.handler.WarpPlayer(p, mapName, int(x), int(y), p.Rotation)
		}
		return
	}
	if p := m.GetPlayer(uint16(handle)); p != nil {
		m.handler.WarpPlayer(p, mapName, int(x), int(y), p.Rotation)
	}
}

// AddNPC registra un nuevo NPC dinámico en el mapa y lo inserta en la grilla espacial.
func (m *ZoneMap) AddNPC(npc *ZoneNPC) {
	if m == nil || npc == nil {
		return
	}
	m.mu.Lock()
	if npc.Handle == 0 {
		m.nextObjID++
		npc.Handle = m.nextObjID
	}
	if npc.Map == "" {
		npc.Map = m.MapID
	}
	m.npcs[npc.Handle] = npc
	m.mu.Unlock()
	if m.grid != nil {
		m.grid.AddEntity(npc)
	}
}

// RemoveNPC elimina un NPC del mapa y su referencia espacial.
func (m *ZoneMap) RemoveNPC(handle uint16) {
	if m == nil {
		return
	}
	m.mu.Lock()
	npc := m.npcs[handle]
	delete(m.npcs, handle)
	m.mu.Unlock()
	if npc != nil {
		if m.grid != nil {
			m.grid.RemoveEntity(handle)
		}
		delPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
		delPkt.WriteUint16(handle)
		m.Broadcast(delPkt, 0)
	}
}

func (m *ZoneMap) bridgeNPCRegen(npcID uint32, mapName string, x, y float64) uint32 {
	if m == nil {
		return 0
	}
	zm := m
	if mapName != "" && m.handler != nil && m.handler.mapManager != nil && !strings.EqualFold(mapName, m.MapID) {
		if target := m.handler.mapManager.GetMap(mapName); target != nil {
			zm = target
		}
	}
	npc := &ZoneNPC{
		MobID:  uint16(npcID),
		X:      int32(x),
		Y:      int32(y),
		Direct: 0,
		Menu:   1,
	}
	zm.AddNPC(npc)
	return uint32(npc.Handle)
}

func (m *ZoneMap) bridgeSpawnNamedNPC(mobInx string, x, y float64, dir int) uint32 {
	if m == nil {
		return 0
	}
	var npcID uint16
	if m.dataStore != nil && m.dataStore.MobCatalog != nil {
		if tmpl := m.dataStore.MobCatalog.LookupTemplate(mobInx); tmpl != nil {
			npcID = tmpl.ID
		}
	}
	if npcID == 0 {
		npcID = 100
	}
	npc := &ZoneNPC{
		MobID:  npcID,
		Name:   mobInx,
		X:      int32(x),
		Y:      int32(y),
		Direct: int16(dir),
		Menu:   1,
	}
	m.AddNPC(npc)
	return uint32(npc.Handle)
}

func (m *ZoneMap) bridgeNPCVanish(handle uint32) {
	if m == nil {
		return
	}
	m.RemoveNPC(uint16(handle))
}

func (m *ZoneMap) bridgeGroupRegen(groupID uint32, mapName string) int {
	if m == nil || m.dataStore == nil || m.mobCatalog == nil {
		return 0
	}
	mr := m.dataStore.MobRegen[m.MapID]
	if mr == nil {
		return 0
	}
	count := 0
	grpStr := fmt.Sprintf("%d", groupID)
	for gKey, g := range mr.Groups {
		if gKey == grpStr || strings.Contains(strings.ToLower(gKey), strings.ToLower(grpStr)) {
			for _, me := range g.Mobs {
				if tmpl := m.mobCatalog.LookupTemplate(me.Mob); tmpl != nil {
					cnt := me.Count
					if cnt <= 0 {
						cnt = 1
					}
					for i := 0; i < cnt; i++ {
						m.SpawnMobFromTemplate(tmpl, int32(g.CenterX), int32(g.CenterY), 0, gKey, me.RegStandard, true)
						count++
					}
				}
			}
		}
	}
	return count
}

func (m *ZoneMap) bridgeBroadcastNotice(msg string) {
	if m == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NOTICE_CMD)
	msgBytes := []byte(msg)
	if len(msgBytes) > 250 {
		msgBytes = msgBytes[:250]
	}
	pw.WriteByte(0)
	pw.WriteByte(byte(len(msgBytes)))
	pw.WriteBytes(msgBytes)
	for _, p := range m.GetPlayers() {
		if p.Client != nil {
			_ = p.Client.SendPacket(pw)
		}
	}
}

func (m *ZoneMap) bridgeScriptMsg(handle uint32, msg string) {
	if m == nil {
		return
	}
	// PROTO_NC_ACT_SCRIPT_MSG_CMD (0x2079, sizeof = 39 + sum(nlen) -> wire = 41 + sum(nlen))
	// sScriptMsgIndex referencia SM_Inx en data/Client/ScriptMsg.shn (32B).
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SCRIPT_MSG_CMD)
	pw.WriteUint16(uint16(handle))
	writeFixedStr(pw, msg, 32) // sScriptMsgIndex
	var nlen [5]byte
	pw.WriteBytes(nlen[:])
	if handle != 0 {
		if p := m.GetPlayer(uint16(handle)); p != nil && p.Client != nil {
			_ = p.Client.SendPacket(pw)
			return
		}
	}
	for _, p := range m.GetPlayers() {
		if p.Client != nil {
			_ = p.Client.SendPacket(pw)
		}
	}
}

func (m *ZoneMap) bridgeSysMsg(handle uint32, code uint16) {
	if m == nil {
		return
	}
	if p := m.GetPlayer(uint16(handle)); p != nil && p.Client != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_MISCERROR_CMD)
		pw.WriteUint16(code)
		_ = p.Client.SendPacket(pw)
	}
}

func (m *ZoneMap) bridgeServerMenu(playerHandle, npcHandle uint32, title string, options []lua.MenuOptionEntry) {
	if m == nil {
		return
	}
	p := m.GetPlayer(uint16(playerHandle))
	if p == nil {
		return
	}
	p.PendingMenuNPC = uint16(npcHandle)
	p.PendingMenuCallbacks = make([]string, len(options))
	for i, opt := range options {
		p.PendingMenuCallbacks[i] = opt.Callback
	}
	if p.Client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MENU_SERVERMENU_REQ)
	writeFixedStr(pw, title, 128)
	pw.WriteByte(1) // Priority
	pw.WriteUint16(uint16(npcHandle))
	pw.WriteUint32(uint32(p.Char.XPos))
	pw.WriteUint32(uint32(p.Char.YPos))
	pw.WriteUint16(300) // LimitRange
	pw.WriteByte(byte(len(options)))
	for i, opt := range options {
		// SERVERMENU (sizeof = 33): +0 reply (u8), +1 string ([32]u8)
		pw.WriteByte(byte(i))
		writeFixedStr(pw, opt.Text, 32)
	}
	_ = p.Client.SendPacket(pw)
}

func (m *ZoneMap) bridgeNPCMenuOpen(npcHandle, playerHandle uint32) {
	if m == nil {
		return
	}
	p := m.GetPlayer(uint16(playerHandle))
	if p == nil || p.Client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NPCMENUOPEN_ACK)
	pw.WriteByte(1)
	_ = p.Client.SendPacket(pw)
}

// bridgeQuestResult porta cQuestResult (Zone.exe @ 0x005E30D0 -> AxialListKQEndLua @ 0x004289D0 / 0x00429E00).
func (m *ZoneMap) bridgeQuestResult(mapName, result string) bool {
	if m == nil || m.handler == nil {
		return false
	}
	var cmd uint16
	switch result {
	case "Success": // exe: 0x005E318E
		cmd = kqEndCmdComplete // 0x12 -> 0x5812 PROTO_NC_KQ_COMPLETE_CMD
	case "Fail": // exe: 0x005E31D6
		cmd = kqEndCmdFail // 0x13 -> 0x5813 PROTO_NC_KQ_FAIL_CMD
	default:
		return false
	}
	iter := m.handler.NewAxialListKQEndLua(kqEndDept, cmd) // exe: 0x005E31C5 / 0x005E3214
	iter.RunInMap(m)                                       // exe: 0x005E322C (so_AllInMap)
	m.fm_ClearObject(kqClearObjectMaskQuestResult)         // exe: 0x005E323D (fm_ClearObject(0x1B0))
	return true
}

// bridgeQuestResultIndividual porta cQuestResult_Individual (Zone.exe @ 0x005ECCA0):
// envía PROTO_NC_KQ_COMPLETE_CMD (0x5812) o PROTO_NC_KQ_FAIL_CMD (0x5813) al jugador (ObjectType==2).
func (m *ZoneMap) bridgeQuestResultIndividual(playerHandle uint32, result string) bool {
	if m == nil || m.handler == nil {
		return false
	}
	p := m.GetPlayer(uint16(playerHandle))
	if p == nil {
		if cand := m.handler.findPlayerByHandle(uint16(playerHandle)); cand != nil && cand.CurrentMap == m {
			p = cand
		}
	}
	if p == nil || p.Char == nil {
		return false
	}
	var op uint16
	switch result {
	case "Success": // exe: 0x005ECD85 -> 0x005ECDB9 (cmd=0x12)
		op = protocol.PROTO_NC_KQ_COMPLETE_CMD
	case "Fail": // exe: 0x005ECDBD -> 0x005ECDEB (cmd=0x13)
		op = protocol.PROTO_NC_KQ_FAIL_CMD
	default:
		return false
	}
	if p.Client != nil {
		_ = p.Client.SendPacket(protocol.NewPacketWriter(op)) // exe: 0x005ECDF9
	}
	return true
}

func (m *ZoneMap) bridgeQuestMobKill(playerHandle uint32, questID uint16, mobID uint32, count int) {
	if m == nil || m.handler == nil {
		return
	}
	p := m.GetPlayer(uint16(playerHandle))
	if p == nil {
		return
	}
	for i := 0; i < count; i++ {
		m.handler.advanceSpecificQuestMobKill(p, questID, uint16(mobID))
	}
}

func (m *ZoneMap) bridgeQuestMobKillAllInMap(mapName string, questID uint16, mobID uint32, maxCount int) {
	if m == nil || m.handler == nil {
		return
	}
	for _, p := range m.GetPlayers() {
		m.handler.advanceSpecificQuestMobKill(p, questID, uint16(mobID))
	}
}

func (m *ZoneMap) bridgeGetTutorialInfo(playerHandle uint32) int {
	if m == nil {
		return 0
	}
	if p := m.GetPlayer(uint16(playerHandle)); p != nil && p.Char != nil {
		return int(p.Char.TutorialStep)
	}
	return 0
}

func (m *ZoneMap) bridgeSaveTutorialInfo(playerHandle uint32, saveType, step int) {
	if m == nil || m.handler == nil {
		return
	}
	p := m.GetPlayer(uint16(playerHandle))
	if p == nil || p.Char == nil {
		return
	}
	p.Char.TutorialStep = byte(step)
	if m.handler.charRepo != nil {
		_ = m.handler.charRepo.UpdateCharacter(p.Char)
	}
	if p.Client != nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_TUTORIAL_STEP_SAVE_ACK)
		ack.WriteUint32(uint32(p.Char.ID))
		ack.WriteByte(byte(saveType))
		ack.WriteByte(byte(step))
		ack.Fill(3, 0)
		_ = p.Client.SendPacket(ack)
	}
}

func (m *ZoneMap) bridgeProgressTutorial(playerHandle uint32, step int) {
	if m == nil {
		return
	}
	p := m.GetPlayer(uint16(playerHandle))
	if p == nil || p.Client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_TUTORIAL_STEP_REQ)
	pw.WriteByte(byte(step))
	_ = p.Client.SendPacket(pw)
}

// ============================================================================
// Dept 17: Motor Completo de Misiones (Quests)
// ============================================================================

// GetPlayer devuelve el ZonePlayer asociado al cliente o nil.
func (h *Handler) GetPlayer(client *network.Client) *ZonePlayer {
	p, ok := h.getPlayer(client)
	if !ok {
		return nil
	}
	return p
}

func (h *Handler) getQuestCatalog() *QuestCatalog {
	if h.dataStore != nil {
		return h.dataStore.QuestCatalog
	}
	return nil
}

func (h *Handler) sendQuestErr(player *ZonePlayer, errCode uint16) {
	if player == nil || player.Client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_ERR)
	pw.WriteUint16(errCode)
	_ = player.Client.SendPacket(pw)
}

// handleQuestReadReq maneja PROTO_NC_QUEST_READ_REQ (0x4416 -> sp_NC_QUEST_READ_REQ @ 0x00578F90).
func (h *Handler) handleQuestReadReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	questID, _ := pkt.Reader.ReadUint16()
	if player.State == 3 {
		// sp_NC_QUEST_READ_REQ @ 0x00578FFC: !smo_IsActiveMode -> 0x0B5A
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_READ_ACK)
		ack.WriteUint16(0x0B5A)
		ack.WriteUint16(questID)
		_ = client.SendPacket(ack)
		return
	}
	var errCode uint16
	if qCat := h.getQuestCatalog(); qCat != nil && qCat.GetQuest(questID) == nil {
		errCode = 0x0B59 // Zone.exe sp_NC_QUEST_READ_REQ: quest not found / DB read fail
	} else if h.charRepo != nil {
		quests, _ := h.charRepo.GetCharacterQuests(player.Char.ID)
		found := false
		for _, q := range quests {
			if uint16(q.QuestNo) == questID {
				found = true
				buf := make([]byte, 30)
				copy(buf, q.Data)
				buf[qdataStatus] = byte(q.Status)
				buf[qdataProgress] |= 1 // flag de lectura en ProgressStep
				_ = h.charRepo.SetCharacterQuest(player.Char.ID, int(questID), q.Status, buf)
				break
			}
		}
		if !found {
			errCode = 0x0B59
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_READ_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint16(questID)
	_ = client.SendPacket(ack)
}

// handleQuestStartReq maneja PROTO_NC_QUEST_START_REQ (0x4414 -> sp_NC_QUEST_START_REQ @ 0x00578E90).
func (h *Handler) handleQuestStartReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	questID, _ := pkt.Reader.ReadUint16()
	var errCode uint16
	if player.State == 3 {
		errCode = 0x0B53 // sp_NC_QUEST_START_REQ @ 0x00578F0A: !smo_IsActiveMode
	} else {
		errCode = h.startQuestForPlayer(player, questID, 0)
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_START_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// handleQuestSelectStartReq maneja PROTO_NC_QUEST_SELECT_START_REQ (0x440F -> Recv_NC_QUEST_SELECT_START_REQ @ 0x005C0550).
func (h *Handler) handleQuestSelectStartReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || pkt.Reader.Remaining() < 4 {
		return
	}
	npcID, _ := pkt.Reader.ReadUint16()
	questID, _ := pkt.Reader.ReadUint16()
	errCode := h.startQuestForPlayer(player, questID, npcID)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_SELECT_START_ACK)
	ack.WriteUint16(npcID)
	ack.WriteUint16(questID)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// questClassMatches valida si la clase del personaje satisface RequiredClass usando QuestParser.json.
func (h *Handler) questClassMatches(playerClass, reqClass uint8) bool {
	if reqClass == 0 || playerClass == reqClass {
		return true
	}
	// Si QuestParser está cargado, verificar que la clase requerida sea válida y admitir progresión de rama
	// (Fighter: 1..5, Cleric: 6..10, Archer: 11..15, Mage: 16..20, Trickster: 21..25)
	if h.dataStore != nil && h.dataStore.QuestParser != nil {
		if _, ok := h.dataStore.QuestParser.GetName(int(reqClass)); !ok {
			return true
		}
	}
	if reqClass >= 1 && reqClass <= 25 && playerClass >= 1 && playerClass <= 25 {
		reqBase := (reqClass - 1) / 5
		plyBase := (playerClass - 1) / 5
		if reqBase == plyBase && playerClass >= reqClass {
			return true
		}
	}
	return false
}

func (h *Handler) startQuestForPlayer(player *ZonePlayer, questID, npcID uint16) uint16 {
	qCat := h.getQuestCatalog()
	var qDef *QuestDef
	if qCat != nil {
		qDef = qCat.GetQuest(questID)
		if qDef == nil {
			if npcID != 0 {
				return 0x0B47 // Recv_NC_QUEST_SELECT_START_REQ: QuestData nil
			}
			return 0x0B51 // sp_NC_QUEST_START_REQ: invalid quest/NPC
		}
		if !qDef.Enabled {
			return 0x0B51
		}
		if qDef.CheckLevel && (player.Char.Level < qDef.MinLevel || (qDef.MaxLevel > 0 && player.Char.Level > qDef.MaxLevel)) {
			return 0x0B50 // QuestPlayer_NotCheckNPC / requisitos incumplidos
		}
		if qDef.CheckClass && qDef.RequiredClass > 0 && !h.questClassMatches(player.Char.TCharacter.Class, qDef.RequiredClass) {
			return 0x0B50
		}
		if npcID != 0 && qDef.StartNPCID != 0 && qDef.StartNPCID != npcID {
			return 0x0B47 // Recv_NC_QUEST_SELECT_START_REQ: GetQuestStatusWithNPC == 0
		}
		if qDef.CheckPrevQuest && qDef.PrevQuestID > 0 && h.charRepo != nil {
			doneList, _ := h.charRepo.GetCharacterDoneQuests(player.Char.ID)
			foundPrev := false
			for _, dq := range doneList {
				if uint16(dq) == qDef.PrevQuestID {
					foundPrev = true
					break
				}
			}
			if !foundPrev {
				return 0x0B50
			}
		}
	}
	if h.charRepo != nil {
		existing, _ := h.charRepo.GetCharacterQuests(player.Char.ID)
		doingCount := 0
		var prevRepeat uint32
		now := time.Now().UTC()
		for _, q := range existing {
			if q.Status == 1 {
				doingCount++
				if uint16(q.QuestNo) == questID {
					return 0x0B41 // ya activa
				}
			} else if uint16(q.QuestNo) == questID && q.Status == 2 {
				if qDef != nil && !qDef.IsRepeatable && !qDef.IsDaily {
					return 0x0B42 // ya completada y no repetible
				}
				if len(q.Data) >= qdataRepeatCount+4 {
					prevRepeat = binary.LittleEndian.Uint32(q.Data[qdataRepeatCount : qdataRepeatCount+4])
				}
				if qDef != nil && qDef.IsDaily && len(q.Data) >= qdataEndTime+8 {
					endUnix := int64(binary.LittleEndian.Uint64(q.Data[qdataEndTime : qdataEndTime+8]))
					if endUnix > 0 {
						endDay := time.Unix(endUnix, 0).UTC().Format("2006-01-02")
						if endDay == now.Format("2006-01-02") {
							return 0x0B42 // diaria ya completada hoy
						}
					}
				}
			}
		}
		if doingCount >= maxSimultaneousDoingQuests {
			return 0x0B46 // límite de misiones simultáneas alcanzado
		}
		data := make([]byte, 30)
		data[qdataStatus] = 1
		binary.LittleEndian.PutUint64(data[qdataStartTime:qdataStartTime+8], uint64(now.Unix()))
		binary.LittleEndian.PutUint32(data[qdataRepeatCount:qdataRepeatCount+4], prevRepeat)
		data[qdataProgress] = 1
		// Usar SetCharacterQuest (p_Quest_Set upsert) para soportar misiones repetibles sin colisión PK en tQuest
		if err := h.charRepo.SetCharacterQuest(player.Char.ID, int(questID), 1, data); err != nil {
			return 6
		}
		h.syncQuestDoingPacket(player)
	}
	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType9(1, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int64(npcID), int(questID), 1)
	}
	return 0
}

func (h *Handler) syncQuestDoingPacket(player *ZonePlayer) {
	if player == nil || player.Client == nil || h.charRepo == nil || player.Char == nil {
		return
	}
	allQuests, _ := h.charRepo.GetCharacterQuests(player.Char.ID)
	var doing []*database.QuestData
	for _, q := range allQuests {
		if q.Status == 1 {
			doing = append(doing, q)
		}
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_QUEST_DOING_CMD)
	pw.WriteUint32(uint32(player.Char.ID))
	pw.WriteByte(1)
	pw.WriteByte(byte(len(doing)))
	for _, q := range doing {
		pw.WriteUint16(uint16(q.QuestNo))
		if len(q.Data) >= 30 {
			pw.WriteBytes(q.Data[:30])
		} else {
			pw.WriteBytes(q.Data)
			pw.Fill(30-len(q.Data), 0)
		}
	}
	_ = player.Client.SendPacket(pw)
}

// handleQuestGiveUpReq maneja PROTO_NC_QUEST_GIVE_UP_REQ (0x4407 -> Recv_NC_QUEST_GIVE_UP_REQ @ 0x005BD960).
func (h *Handler) handleQuestGiveUpReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	questID, _ := pkt.Reader.ReadUint16()
	now := time.Now()
	var errCode uint16
	if !player.LastQuestGiveUpAt.IsZero() && now.Sub(player.LastQuestGiveUpAt) < 100*time.Millisecond {
		errCode = 0x0B49 // Zone.exe sp_NC_QUEST_GIVE_UP_REQ 100ms cooldown
	} else {
		var qDef *QuestDef
		if qCat := h.getQuestCatalog(); qCat != nil {
			qDef = qCat.GetQuest(questID)
			if qDef == nil {
				errCode = 0x0B45
			}
		}
		if errCode == 0 && h.charRepo != nil {
			quests, _ := h.charRepo.GetCharacterQuests(player.Char.ID)
			var activeQuest *database.QuestData
			for _, q := range quests {
				if uint16(q.QuestNo) == questID && q.Status == 1 {
					activeQuest = q
					break
				}
			}
			if activeQuest == nil {
				errCode = 0x0B45 // !IsDoingQuest
			} else {
				// Limpiar ítems exclusivos de drop de la misión al abandonar
				if qDef != nil && len(qDef.Drops) > 0 {
					inv, _ := h.charRepo.GetCharacterItems(player.Char.ID)
					dropItemIDs := make(map[uint16]bool, len(qDef.Drops))
					for _, d := range qDef.Drops {
						if d.ItemID > 0 {
							dropItemIDs[d.ItemID] = true
						}
					}
					for _, it := range inv {
						if it.StorageType == 9 && dropItemIDs[it.ItemID] {
							qty := uint32(it.Flags)
							if qty == 0 {
								qty = 1
							}
							h.consumeItemUnits(player, it, qty)
						}
					}
				}
				// Replicar SetQuestInfoClearRepeat @ 0x005BDA57: conservar RepeatCount si ya tuvo repeticiones previas
				var repeatCount uint32
				if len(activeQuest.Data) >= qdataRepeatCount+4 {
					repeatCount = binary.LittleEndian.Uint32(activeQuest.Data[qdataRepeatCount : qdataRepeatCount+4])
				}
				var persistErr error
				if qDef != nil && (qDef.IsRepeatable || qDef.IsDaily) && repeatCount > 0 {
					cleared := make([]byte, 30)
					cleared[qdataStatus] = 2
					if len(activeQuest.Data) >= qdataEndTime+8 {
						copy(cleared[qdataEndTime:qdataEndTime+8], activeQuest.Data[qdataEndTime:qdataEndTime+8])
					}
					binary.LittleEndian.PutUint32(cleared[qdataRepeatCount:qdataRepeatCount+4], repeatCount)
					persistErr = h.charRepo.SetCharacterQuest(player.Char.ID, int(questID), 2, cleared)
				} else {
					persistErr = h.charRepo.DeleteCharacterQuest(player.Char.ID, int(questID))
				}
				if persistErr != nil {
					errCode = 0x0B45
				} else {
					player.LastQuestGiveUpAt = now
					if player.PendingQuestRewardSelect == questID {
						player.PendingQuestRewardSelect = 0
					}
					h.syncQuestDoingPacket(player)
				}
			}
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_GIVE_UP_ACK)
	ack.WriteUint16(questID)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
	if errCode == 0 && h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType9(2, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, 0, int(questID), 0)
	}
}

// handleQuestClientScenarioDoneReq maneja PROTO_NC_QUEST_CLIENT_SCENARIO_DONE_REQ (0x440B -> QuestPlayer_ScenarioDone_Server @ 0x005BD750).
func (h *Handler) handleQuestClientScenarioDoneReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	scenarioID, _ := pkt.Reader.ReadUint16()
	if player.Char != nil && h.charRepo != nil {
		quests, _ := h.charRepo.GetCharacterQuests(player.Char.ID)
		for _, q := range quests {
			if q.Status == 1 && (uint16(q.QuestNo) == scenarioID || scenarioID == 0) {
				buf := make([]byte, 30)
				copy(buf, q.Data)
				buf[qdataEndLocScen] |= 0x02 // bit End_Scenario en PLAYER_QUEST_DATA
				_ = h.charRepo.SetCharacterQuest(player.Char.ID, q.QuestNo, q.Status, buf)
			}
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_CLIENT_SCENARIO_DONE_ACK)
	ack.WriteUint16(scenarioID)
	_ = client.SendPacket(ack)
}

// SendQuestScenarioRun emite PROTO_NC_QUEST_SCENARIO_RUN_CMD (0x440E, sizeof=2) al cliente.
func (h *Handler) SendQuestScenarioRun(player *ZonePlayer, scenarioID uint16) {
	if player == nil || player.Client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_SCENARIO_RUN_CMD)
	pw.WriteUint16(scenarioID)
	_ = player.Client.SendPacket(pw)
}

// SendQuestResetTimeClient emite PROTO_NC_QUEST_RESET_TIME_CLIENT_CMD (0x441E) para sincronizar reset diario de quests.
func (h *Handler) SendQuestResetTimeClient(player *ZonePlayer, resetUnix uint64) {
	if player == nil || player.Client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_RESET_TIME_CLIENT_CMD)
	pw.WriteUint64(resetUnix)
	_ = player.Client.SendPacket(pw)
}

// SendQuestJobDungeonLinkFail emite PROTO_NC_QUEST_JOBDUNGEON_LINK_FAIL_CMD (0x4420).
func (h *Handler) SendQuestJobDungeonLinkFail(player *ZonePlayer, errCode uint16) {
	if player == nil || player.Client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_JOBDUNGEON_LINK_FAIL_CMD)
	pw.WriteUint16(errCode)
	_ = player.Client.SendPacket(pw)
}

func (h *Handler) getActiveDoingQuest(charID int, questID uint16) *database.QuestData {
	if h.charRepo == nil {
		return nil
	}
	quests, _ := h.charRepo.GetCharacterQuests(charID)
	for _, q := range quests {
		if uint16(q.QuestNo) == questID && q.Status == 1 {
			return q
		}
	}
	return nil
}

func (h *Handler) countInventoryItemUnits(charID int, itemID uint16) uint32 {
	if h.charRepo == nil {
		return 0
	}
	inv, _ := h.charRepo.GetCharacterItems(charID)
	var total uint32
	for _, it := range inv {
		if it.StorageType == 9 && it.ItemID == itemID {
			qty := uint32(it.Flags)
			if qty == 0 {
				qty = 1
			}
			total += qty
		}
	}
	return total
}

func (h *Handler) countFreeInventorySlots(charID int) int {
	if h.charRepo == nil {
		return maxNormalInventorySlots
	}
	inv, _ := h.charRepo.GetCharacterItems(charID)
	used := 0
	for _, it := range inv {
		if it.StorageType == 9 {
			used++
		}
	}
	if used >= maxNormalInventorySlots {
		return 0
	}
	return maxNormalInventorySlots - used
}

func (h *Handler) canCompleteQuest(player *ZonePlayer, qDef *QuestDef, active *database.QuestData) bool {
	if player == nil || player.Char == nil || qDef == nil || active == nil {
		return false
	}
	buf := make([]byte, 30)
	copy(buf, active.Data)
	for slotIdx, req := range qDef.MobKills {
		if slotIdx >= 5 || !req.Enabled {
			continue
		}
		if buf[qdataMobCount+slotIdx] < req.Count {
			return false
		}
	}
	for _, reqItem := range qDef.ItemCollects {
		if !reqItem.Enabled || reqItem.ItemID == 0 || reqItem.Count == 0 {
			continue
		}
		if h.countInventoryItemUnits(player.Char.ID, reqItem.ItemID) < uint32(reqItem.Count) {
			return false
		}
	}
	return true
}

// handleQuestScriptCmdAck maneja PROTO_NC_QUEST_SCRIPT_CMD_ACK (0x4402 -> Recv_NC_QUEST_SCRIPT_CMD_ACK @ 0x005BF0D0).
func (h *Handler) handleQuestScriptCmdAck(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || pkt.Reader.Remaining() < 7 {
		return
	}
	questID, _ := pkt.Reader.ReadUint16()
	qscStage, _ := pkt.Reader.ReadByte()
	result, _ := pkt.Reader.ReadUint32()

	if result == 0 {
		player.ActiveQSC = nil
		h.sendQuestErr(player, 0x0C0C) // Zone.exe Recv_NC_QUEST_SCRIPT_CMD_ACK (3084)
		return
	}
	// Si hay una sesión QSC paso-a-paso activa para esta quest, avanzar máquina de estados (QuestNext @ 0x005BDEF0)
	if player.ActiveQSC != nil && player.ActiveQSC.QuestID == questID {
		h.AdvanceQuestQSC(player, result)
		return
	}
	active := h.getActiveDoingQuest(player.Char.ID, questID)
	if active == nil {
		h.sendQuestErr(player, 0x0C0D) // Zone.exe Recv_NC_QUEST_SCRIPT_CMD_ACK @ 0x005BF1DE: QUEST UN-DRIVED COMMAND
		return
	}
	qCat := h.getQuestCatalog()
	var qDef *QuestDef
	if qCat != nil {
		qDef = qCat.GetQuest(questID)
	}
	if qDef == nil {
		if h.charRepo != nil {
			buf := make([]byte, 30)
			copy(buf, active.Data)
			buf[qdataStatus] = 2
			binary.LittleEndian.PutUint64(buf[qdataEndTime:qdataEndTime+8], uint64(time.Now().Unix()))
			buf[qdataProgress] = qscStage
			_ = h.charRepo.SetCharacterQuest(player.Char.ID, int(questID), 2, buf)
		}
		return
	}
	if !h.canCompleteQuest(player, qDef, active) {
		h.sendQuestErr(player, 0x0C0D)
		return
	}
	// Verifica si hay múltiples ítems seleccionables (Mode == 2) sin selección previa
	var selectableCount int
	for _, r := range qDef.Rewards {
		if r.Mode == 2 {
			selectableCount++
		}
	}
	if selectableCount > 1 {
		player.PendingQuestRewardSelect = questID
		need := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_REWARD_NEED_SELECT_ITEM_CMD)
		need.WriteUint16(questID)
		_ = client.SendPacket(need)
		return
	}
	h.completeQuestWithRewards(player, qDef, active, 0)
}

// handleQuestRewardSelectItemIndexCmd maneja PROTO_NC_QUEST_REWARD_SELECT_ITEM_INDEX_CMD (0x4411 -> @ 0x005BB490).
func (h *Handler) handleQuestRewardSelectItemIndexCmd(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || pkt.Reader.Remaining() < 6 {
		return
	}
	questID, _ := pkt.Reader.ReadUint16()
	selectedIdx, _ := pkt.Reader.ReadUint32()
	qCat := h.getQuestCatalog()
	if qCat == nil {
		return
	}
	qDef := qCat.GetQuest(questID)
	if qDef == nil {
		h.sendQuestErr(player, 0x0C0D)
		return
	}
	active := h.getActiveDoingQuest(player.Char.ID, questID)
	if active == nil || (player.PendingQuestRewardSelect != 0 && player.PendingQuestRewardSelect != questID) {
		h.sendQuestErr(player, 0x0C0D)
		return
	}
	var selectableCount int
	for _, r := range qDef.Rewards {
		if r.Mode == 2 {
			selectableCount++
		}
	}
	if selectableCount > 0 && int(selectedIdx) >= selectableCount {
		h.sendQuestErr(player, 0x0C0D)
		return
	}
	if !h.canCompleteQuest(player, qDef, active) {
		h.sendQuestErr(player, 0x0C0D)
		return
	}
	player.PendingQuestRewardSelect = 0
	h.completeQuestWithRewards(player, qDef, active, int(selectedIdx))
}

func (h *Handler) completeQuestWithRewards(player *ZonePlayer, qDef *QuestDef, active *database.QuestData, selectedIdx int) {
	if player == nil || player.Char == nil || qDef == nil || active == nil {
		return
	}
	// Validar espacio libre en inventario antes de entregar ítems (InvenCellReleaser_QuestReward @ 0x004881A0)
	neededSlots := 0
	selCheck := 0
	for _, rw := range qDef.Rewards {
		if rw.Mode == 1 {
			neededSlots++
		} else if rw.Mode == 2 {
			if selCheck == selectedIdx {
				neededSlots++
			}
			selCheck++
		}
	}
	if neededSlots > 0 && h.countFreeInventorySlots(player.Char.ID) < neededSlots {
		h.sendQuestErr(player, 0x0B48) // inventario lleno
		return
	}
	// Consumir ítems requeridos si están definidos en QuestData.shn
	if h.charRepo != nil {
		for _, reqItem := range qDef.ItemCollects {
			inv, _ := h.charRepo.GetCharacterItems(player.Char.ID)
			rem := uint32(reqItem.Count)
			for _, it := range inv {
				if it.StorageType == 9 && it.ItemID == reqItem.ItemID && rem > 0 {
					take := uint32(it.Flags)
					if take == 0 {
						take = 1
					}
					if take > rem {
						take = rem
					}
					if h.consumeItemUnits(player, it, take) {
						rem -= take
					}
				}
			}
		}
	}
	// Entregar EXP, Dinero e Ítems
	if qDef.ExpEnabled && qDef.RewardExp > 0 && !player.ChargedBonuses.ExpHold {
		expGain := int64(qDef.RewardExp)
		if player.ChargedBonuses.QuestExpRatePct > 0 {
			expGain = (expGain * int64(100+player.ChargedBonuses.QuestExpRatePct)) / 100
		}
		player.Char.TCharacterState.Exp += expGain
		if player.Client != nil {
			expPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_EXP_CHANGED_CMD)
			expPkt.WriteUint64(uint64(player.Char.TCharacterState.Exp))
			expPkt.WriteUint16(0)
			_ = player.Client.SendPacket(expPkt)
		}
	}
	if qDef.MoneyEnabled && qDef.RewardMoney > 0 {
		player.Char.TCharacterState.Money += int64(qDef.RewardMoney)
		if player.Client != nil {
			moneyPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD)
			moneyPkt.WriteByte(12) // CHAR_PARAM_MONEY
			moneyPkt.WriteUint64(uint64(player.Char.TCharacterState.Money))
			_ = player.Client.SendPacket(moneyPkt)
		}
	}
	selCounter := 0
	for _, rw := range qDef.Rewards {
		if rw.Mode == 1 {
			h.addItemToInventory(player, rw.ItemID, uint32(rw.Count), nil)
		} else if rw.Mode == 2 {
			if selCounter == selectedIdx {
				h.addItemToInventory(player, rw.ItemID, uint32(rw.Count), nil)
			}
			selCounter++
		}
	}
	if h.charRepo != nil {
		doneBlob := make([]byte, 30)
		copy(doneBlob, active.Data)
		doneBlob[qdataStatus] = 2
		binary.LittleEndian.PutUint64(doneBlob[qdataEndTime:qdataEndTime+8], uint64(time.Now().UTC().Unix()))
		prevRep := binary.LittleEndian.Uint32(doneBlob[qdataRepeatCount : qdataRepeatCount+4])
		binary.LittleEndian.PutUint32(doneBlob[qdataRepeatCount:qdataRepeatCount+4], prevRep+1)
		_ = h.charRepo.SetCharacterQuest(player.Char.ID, int(qDef.QuestID), 2, doneBlob)
		_ = h.charRepo.UpdateCharacter(player.Char)
	}
	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType9(3, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int64(qDef.EndNPCID), int(qDef.QuestID), int(qDef.RewardExp))
	}
	if player.Client != nil {
		// PROTO_NC_QUEST_SCRIPT_CMD_REQ (0x4401, sizeof = 103 -> wire = 105: nQuestID + STRUCT_QSC)
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_SCRIPT_CMD_REQ)
		pw.WriteUint16(qDef.QuestID)
		var qscData [2]byte
		binary.LittleEndian.PutUint16(qscData[0:2], qDef.QuestID)
		writeStructQSC(pw, qscDone, 0, qscData[:])
		_ = player.Client.SendPacket(pw)
	}
}

// OnQuestMobKilled actualiza misiones Doing cuando un jugador mata un monstruo.
func (h *Handler) OnQuestMobKilled(player *ZonePlayer, mobID uint16) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	qCat := h.getQuestCatalog()
	if qCat == nil {
		return
	}
	quests, _ := h.charRepo.GetCharacterQuests(player.Char.ID)
	type mobQuestHit struct {
		mobID   uint16
		questID uint16
	}
	var hits []mobQuestHit
	speciesList := qCat.MobToSpecies[mobID]
	for _, q := range quests {
		if q.Status != 1 {
			continue
		}
		qDef := qCat.GetQuest(uint16(q.QuestNo))
		if qDef == nil {
			continue
		}
		buf := make([]byte, 30)
		copy(buf, q.Data)
		updated := false
		for slotIdx, req := range qDef.MobKills {
			if slotIdx >= 5 || !req.Enabled {
				continue
			}
			matches := !req.IsSpecies && req.MobOrSpeciesID == mobID
			if !matches && req.IsSpecies {
				for _, spID := range speciesList {
					if spID == req.MobOrSpeciesID {
						matches = true
						break
					}
				}
			}
			if matches && buf[qdataMobCount+slotIdx] < req.Count {
				buf[qdataMobCount+slotIdx]++
				updated = true
				hits = append(hits, mobQuestHit{mobID: mobID, questID: qDef.QuestID})
			}
		}
		if updated {
			_ = h.charRepo.SetCharacterQuest(player.Char.ID, q.QuestNo, q.Status, buf)
		}
		for _, drp := range qDef.Drops {
			if !drp.Enabled || drp.ItemID == 0 {
				continue
			}
			dropMatches := !drp.IsSpecies && drp.MobID == mobID
			if !dropMatches && drp.IsSpecies {
				for _, spID := range speciesList {
					if spID == drp.MobID {
						dropMatches = true
						break
					}
				}
			}
			if !dropMatches {
				continue
			}
			// No exceder el máximo requerido por ItemCollects para este ítem
			maxNeed := uint32(0)
			for _, reqIt := range qDef.ItemCollects {
				if reqIt.Enabled && reqIt.ItemID == drp.ItemID {
					maxNeed += uint32(reqIt.Count)
				}
			}
			if maxNeed > 0 && h.countInventoryItemUnits(player.Char.ID, drp.ItemID) >= maxNeed {
				continue
			}
			// Evaluar DropRate (sobre 1,000,000)
			if drp.DropRate < questDropRateScale && uint32(rand.Intn(questDropRateScale)) >= drp.DropRate {
				continue
			}
			qty := uint32(drp.MinCount)
			if drp.MaxCount > drp.MinCount {
				qty += uint32(rand.Intn(int(drp.MaxCount-drp.MinCount) + 1))
			}
			if qty == 0 {
				qty = 1
			}
			h.addItemToInventory(player, drp.ItemID, qty, nil)
		}
	}
	if len(hits) > 0 && player.Client != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_NOTIFY_MOB_KILL_CMD)
		pw.WriteByte(byte(len(hits)))
		for _, hit := range hits {
			pw.WriteUint16(hit.mobID)
			pw.WriteUint16(hit.questID)
		}
		_ = player.Client.SendPacket(pw)
	}
}

func (h *Handler) advanceSpecificQuestMobKill(player *ZonePlayer, questID, mobID uint16) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	quests, _ := h.charRepo.GetCharacterQuests(player.Char.ID)
	for _, q := range quests {
		if uint16(q.QuestNo) == questID && q.Status == 1 {
			buf := make([]byte, 30)
			copy(buf, q.Data)
			buf[qdataMobCount]++
			_ = h.charRepo.SetCharacterQuest(player.Char.ID, q.QuestNo, q.Status, buf)
			if player.Client != nil {
				pw := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_NOTIFY_MOB_KILL_CMD)
				pw.WriteByte(1)
				pw.WriteUint16(mobID)
				pw.WriteUint16(questID)
				_ = player.Client.SendPacket(pw)
			}
			return
		}
	}
}

// ============================================================================
// Dept 15, Dept 8 (NPC Click/Menu), Dept 27 (Scenario) y Dept 4 (Tutorial)
// ============================================================================

// handleMenuServerMenuAck maneja PROTO_NC_MENU_SERVERMENU_ACK (0x3C02).
func (h *Handler) handleMenuServerMenuAck(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	reply, _ := pkt.Reader.ReadByte()
	idx := int(reply)
	if idx >= 10 || (player.OpenNPCHandle != 0 && !h.withinNPCRange(player, player.OpenNPCX, player.OpenNPCY)) {
		// Zone.exe sp_NC_MENU_SERVERMENU_ACK / sma_Reply (0x50FD40): distancia > 1000^2 o reply >= 10 -> sma_Reset
		h.resetPlayerNPCState(player)
		return
	}
	if player.PendingGateWarpArg != "" {
		gateArg := player.PendingGateWarpArg
		h.resetPlayerNPCState(player)
		if reply == 0 {
			h.triggerGateWarp(player, gateArg)
		}
		return
	}
	var cbName string
	if idx >= 0 && idx < len(player.PendingMenuCallbacks) {
		cbName = player.PendingMenuCallbacks[idx]
	}
	npcH := player.PendingMenuNPC
	player.PendingMenuCallbacks = nil
	if cbName != "" && player.CurrentMap != nil {
		player.CurrentMap.mu.RLock()
		eng := player.CurrentMap.luaEngine
		player.CurrentMap.mu.RUnlock()
		if eng != nil {
			_, _ = eng.CallFunction(cbName, glua.LNumber(npcH), glua.LNumber(player.MapObjectID), glua.LNumber(reply))
		}
	}
}

func (h *Handler) resetPlayerNPCState(player *ZonePlayer) {
	if player == nil {
		return
	}
	hadServerMenu := player.PendingMenuNPC != 0 || len(player.PendingMenuCallbacks) > 0 || player.PendingGateWarpArg != ""
	player.OpenNPCMobID = 0
	player.OpenNPCHandle = 0
	player.OpenNPCX = 0
	player.OpenNPCY = 0
	player.OpenMultyLinkNPC = 0
	player.OpenMultyLinkOptions = nil
	player.PendingMenuNPC = 0
	player.PendingMenuCallbacks = nil
	player.PendingGateWarpArg = ""
	if hadServerMenu && player.Client != nil {
		_ = player.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_MENU_SERVERMENU_CLOSE_CMD))
	}
}

func (h *Handler) withinNPCRange(player *ZonePlayer, x, y int32) bool {
	if player == nil || player.Char == nil {
		return false
	}
	dx := int64(x) - int64(player.Char.XPos)
	dy := int64(y) - int64(player.Char.YPos)
	return dx*dx+dy*dy <= 0xF4240
}

func (h *Handler) sendShopOpenTable(player *ZonePlayer, npc *ZoneNPC) {
	if player == nil || player.Client == nil || npc == nil || h.dataStore == nil || h.dataStore.NPCItem == nil || h.itemStore == nil {
		return
	}
	merchantKey := npc.Name
	if merchantKey == "" {
		merchantKey = npc.RoleArg
	}
	merchant, ok := h.dataStore.NPCItem.GetMerchant(merchantKey)
	if (!ok || merchant == nil) && npc.RoleArg != "" && npc.RoleArg != merchantKey {
		merchant, ok = h.dataStore.NPCItem.GetMerchant(npc.RoleArg)
	}
	type shopEntry struct {
		slot uint8
		id   uint16
	}
	var entries []shopEntry
	if ok && merchant != nil {
		for _, it := range merchant.GetAllItems() {
			info, found := h.itemStore.GetItemInfoByName(it.Item)
			if !found || info == nil {
				continue
			}
			entries = append(entries, shopEntry{slot: it.Slot, id: info.ID})
			if len(entries) >= 80 {
				break
			}
		}
	} else if player.CurrentMap != nil && npc.RoleArg != "" {
		// Fallback oficial de NPCRole_Merchant::nrm_ShopMenuOpen (0x004C287E): ItemMerchantInfo.shn + ItemInfoServer.shn
		cityItems := h.resolveMerchantCityItems(player.CurrentMap.MapID, npc.RoleArg)
		for idx, info := range cityItems {
			if idx >= 80 {
				break
			}
			entries = append(entries, shopEntry{slot: uint8(idx), id: info.ID})
		}
	}
	if len(entries) == 0 {
		return
	}

	opCode := protocol.PROTO_NC_MENU_SHOPOPENTABLE_ITEM_CMD
	switch strings.ToLower(npc.RoleArg) {
	case "weapon":
		opCode = protocol.PROTO_NC_MENU_SHOPOPENTABLE_WEAPON_CMD
	case "skill":
		opCode = protocol.PROTO_NC_MENU_SHOPOPENTABLE_SKILL_CMD
	}

	pw := protocol.NewPacketWriter(opCode)
	pw.WriteUint16(uint16(len(entries)))
	pw.WriteUint16(npc.Handle)
	for _, e := range entries {
		pw.WriteByte(e.slot)
		pw.WriteUint16(e.id)
	}
	_ = player.Client.SendPacket(pw)
}

// sendShopOpenSoulStone envía PROTO_NC_MENU_SHOPOPENSOULSTONE_CMD (0x3C05, sizeof = 24 bytes)
// con los valores oficiales de ClassParam (SoulHP/MAXSoulHP/PriceHPStone y SoulSP/MAXSoulSP/PriceSPStone).
func (h *Handler) sendShopOpenSoulStone(player *ZonePlayer) {
	if player == nil || player.Client == nil {
		return
	}
	maxHP := player.LevelParam.MAXSoulHP
	if maxHP <= 0 {
		maxHP = int(player.MaxStonesHP)
	}
	maxSP := player.LevelParam.MAXSoulSP
	if maxSP <= 0 {
		maxSP = int(player.MaxStonesSP)
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MENU_SHOPOPENSOULSTONE_CMD)
	pw.WriteUint32(uint32(player.LevelParam.SoulHP))       // hp.recover
	pw.WriteUint32(uint32(maxHP))                          // hp.maxnum
	pw.WriteUint32(uint32(player.LevelParam.PriceHPStone)) // hp.price
	pw.WriteUint32(uint32(player.LevelParam.SoulSP))       // sp.recover
	pw.WriteUint32(uint32(maxSP))                          // sp.maxnum
	pw.WriteUint32(uint32(player.LevelParam.PriceSPStone)) // sp.price
	_ = player.Client.SendPacket(pw)
}

// sendGateConfirmMenu envía PROTO_NC_MENU_SERVERMENU_REQ (0x3C01) con confirmación Yes/No
// replicando exactamente NPCRole_Portal::nrb_Role @ 0x004C3272 en Zone.pdb.
func (h *Handler) sendGateConfirmMenu(player *ZonePlayer, npc *ZoneNPC) {
	if player == nil || player.Client == nil || npc == nil {
		return
	}
	gateArg := npc.GateLinkArg()
	destMap := npc.GateToWhere
	if h.dataStore != nil && h.dataStore.NPCStore != nil && gateArg != "" {
		if link, ok := h.dataStore.NPCStore.GetLinkByArg(gateArg); ok {
			if link.MapClient != "" {
				destMap = link.MapClient
			} else if link.MapServer != "" {
				destMap = link.MapServer
			}
		}
	}
	mapDisplay := destMap
	if tbl := h.getSHN("MapInfo"); tbl != nil {
		for _, row := range tbl.Rows {
			if strings.EqualFold(strings.TrimSpace(row.GetString("MapName")), destMap) {
				if n := strings.TrimSpace(row.GetString("Name")); n != "" {
					mapDisplay = n
				}
				break
			}
		}
	}

	linkTitleFmt := "Do you want to move to %s field?"
	yesText := "Yes"
	noText := "No"
	if h.dataStore != nil && h.dataStore.Script != nil {
		if s, ok := h.dataStore.Script.Get("MenuString", "LinkTitle"); ok && s != "" {
			linkTitleFmt = s
		}
		if s, ok := h.dataStore.Script.Get("ETC", "Yes"); ok && s != "" {
			yesText = s
		}
		if s, ok := h.dataStore.Script.Get("ETC", "No"); ok && s != "" {
			noText = s
		}
	}
	title := fmt.Sprintf(linkTitleFmt, mapDisplay)

	player.PendingMenuNPC = npc.Handle
	player.PendingMenuCallbacks = nil
	player.PendingGateWarpArg = gateArg

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MENU_SERVERMENU_REQ)
	writeFixedStr(pw, title, 128)
	pw.WriteByte(1) // Priority
	pw.WriteUint16(npc.Handle)
	pw.WriteUint32(uint32(npc.X))
	pw.WriteUint32(uint32(npc.Y))
	pw.WriteUint16(1000) // LimitRange (0x3E8 en Zone.exe @ 0x4C3346)
	pw.WriteByte(2)      // num = 2 (Yes / No)
	pw.WriteByte(0)
	writeFixedStr(pw, yesText, 32)
	pw.WriteByte(1)
	writeFixedStr(pw, noText, 32)
	_ = player.Client.SendPacket(pw)
}

func (h *Handler) openNPCRole(player *ZonePlayer, npc *ZoneNPC) {
	if player == nil || player.Client == nil || npc == nil {
		return
	}
	switch {
	case strings.EqualFold(npc.Role, "Merchant"):
		switch strings.ToLower(strings.TrimSpace(npc.RoleArg)) {
		case "soulstone":
			h.sendShopOpenSoulStone(player)
		case "guild":
			// NPCRole_Merchant::nrm_GuildShopMenuOpen (re/XelZone.exe @ 0x004C2990)
			h.openGuildStorageForPlayer(player)
		default:
			h.sendShopOpenTable(player, npc)
		}
	case strings.EqualFold(npc.Role, "StoreManager"):
		// NPCRole_StoreManager::nrb_Role (re/XelZone.exe @ 0x004C4050): envía las 4 páginas (0..3) de Box 6
		player.AccountStorageOpen = true
		for p := uint8(0); p < 4; p++ {
			h.sendStoragePage(player, 6, p, 1)
		}
	case strings.EqualFold(npc.Role, "NPCMenu"):
		// NPCRole_MenuOpen::nrb_Role (re/XelZone.exe @ 0x004C4140..0x004C436D)
		switch strings.ToLower(strings.TrimSpace(npc.RoleArg)) {
		case "guild":
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_MENU_GUILDMENUOPEN_CMD)
			_ = player.Client.SendPacket(pw)
		case "exchangecoin":
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_EXCHANGEMACHINE_UI_OPEN_CMD)
			_ = player.Client.SendPacket(pw)
		case "randomoption":
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_MENU_RANDOMOPTION_CMD)
			_ = player.Client.SendPacket(pw)
		case "ranking":
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_MENU_INDUNRANK_CMD)
			_ = player.Client.SendPacket(pw)
		}
	}
}

// handleActNPCClickCmd maneja PROTO_NC_ACT_NPCCLICK_CMD (0x200A -> sp_NC_ACT_NPCCLICK_CMD @ 0x004C4B70).
func (h *Handler) handleActNPCClickCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	npcHandle, _ := pkt.Reader.ReadUint16()
	player.CurrentMap.mu.RLock()
	npc := player.CurrentMap.npcs[npcHandle]
	cbName := player.CurrentMap.NPCInteractCB[uint32(npcHandle)]
	eng := player.CurrentMap.luaEngine
	player.CurrentMap.mu.RUnlock()

	// Zone.exe 0x004C4660: NPC inexistente -> sp_EndOfTrade
	if npc == nil {
		h.resetPlayerNPCState(player)
		return
	}
	// InteractWithNPC (re/XelZone.exe @ 0x004C474B): rechazar jugador polimorfado en MobType 0x11
	if player.AbPolymorphID != 0 && h.dataStore != nil && h.dataStore.MobCatalog != nil {
		if polyTmpl := h.dataStore.MobCatalog.ByID[player.AbPolymorphID]; polyTmpl != nil && polyTmpl.MobType == 0x11 {
			h.resetPlayerNPCState(player)
			return
		}
	}
	// Zone.exe 0x004C4660 / cm_MenuAction: distancia cuadrada <= 0xF4240 (1000^2)
	if !h.withinNPCRange(player, npc.X, npc.Y) {
		h.resetPlayerNPCState(player)
		return
	}

	player.OpenNPCMobID = npc.MobID
	player.OpenNPCHandle = npc.Handle
	player.OpenNPCX = npc.X
	player.OpenNPCY = npc.Y
	player.OpenMultyLinkNPC = 0
	player.OpenMultyLinkOptions = nil

	// Roles oficiales de portales: IDGate (0x004C33F0), ModeIDGate (0x004C35D0 -> 0xA40C) y RandomGate (0x004C3850)
	if strings.EqualFold(npc.Role, "IDGate") {
		h.handleIDGateClick(player, npc)
		return
	}
	if strings.EqualFold(npc.Role, "ModeIDGate") {
		h.handleModeIDGateClick(player, npc)
		return
	}
	if strings.EqualFold(npc.Role, "RandomGate") {
		if gateArg := npc.GateLinkArg(); gateArg != "" {
			h.triggerRandomGateWarp(player, gateArg)
			return
		}
	}

	if gateArg := npc.GateLinkArg(); npc.IsGate && gateArg != "" {
		if strings.Contains(gateArg, ",") {
			// PROTO_NC_MAP_MULTY_LINK_CMD (0x181F, sizeof = 73 -> wire = 75)
			parts := strings.Split(gateArg, ",")
			if len(parts) > 5 {
				parts = parts[:5]
			}
			opts := make([]string, 0, len(parts))
			ml := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_MULTY_LINK_CMD)
			ml.WriteUint16(npcHandle)
			ml.WriteUint32(uint32(npc.X))
			ml.WriteUint32(uint32(npc.Y))
			ml.WriteUint16(350)
			ml.WriteByte(byte(len(parts)))
			for i := 0; i < 5; i++ {
				name := ""
				if i < len(parts) {
					name = strings.TrimSpace(parts[i])
					if name != "" {
						opts = append(opts, name)
					}
				}
				writeFixedStr(ml, name, 12)
			}
			player.OpenMultyLinkNPC = npc.Handle
			player.OpenMultyLinkOptions = opts
			_ = client.SendPacket(ml)
			return
		}
		h.sendGateConfirmMenu(player, npc)
		return
	}

	if cbName != "" && eng != nil {
		_, _ = eng.CallFunction(cbName, glua.LNumber(npcHandle), glua.LNumber(player.MapObjectID))
	}
	// ReactionType.shn (Zone.exe so_ply_NpcReaction @ 0x00523B10): emitir 0x2072 solo si existe fila para (RAType=1, npc.Name)
	if h.dataStore != nil && h.dataStore.ReactionTypeCatalog != nil {
		if ecode, hasReaction := h.dataStore.ReactionTypeCatalog.Lookup(1, npc.Name); hasReaction {
			actPkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NPC_ACTION_CMD)
			actPkt.WriteByte(1)
			actPkt.WriteUint16(npcHandle)
			actPkt.WriteUint32(ecode)
			_ = client.SendPacket(actPkt)
		}
	}
	if npc.Menu != 0 {
		openReq := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NPCMENUOPEN_REQ)
		openReq.WriteUint16(npc.MobID)
		_ = client.SendPacket(openReq)
		return
	}
	h.openNPCRole(player, npc)
}

// handleActNPCMenuOpenAck maneja PROTO_NC_ACT_NPCMENUOPEN_ACK (0x201D -> sp_NC_ACT_NPCMENUOPEN_ACK @ 0x004C4910).
func (h *Handler) handleActNPCMenuOpenAck(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.CurrentMap == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	reply, _ := pkt.Reader.ReadByte()
	if player.OpenNPCHandle == 0 {
		return
	}
	npc, found := player.CurrentMap.GetNPC(player.OpenNPCHandle)
	if !found || npc == nil || !h.withinNPCRange(player, npc.X, npc.Y) {
		h.resetPlayerNPCState(player)
		return
	}
	// sp_NC_ACT_NPCMENUOPEN_ACK @ 0x004C4A07: ejecuta NPCRoleBase::nrb_Role solo cuando reply == 1
	if reply == 1 {
		h.openNPCRole(player, npc)
	}
}

// handleActNPCMenuCmd maneja PROTO_NC_ACT_NPC_MENU_CMD (0x2073 -> sp_NC_ACT_NPC_MENU_CMD @ 0x004C2460).
func (h *Handler) handleActNPCMenuCmd(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	menuAck, _ := pkt.Reader.ReadByte()
	if menuAck == 0 {
		h.resetPlayerNPCState(player)
		return
	}
	// sp_NC_ACT_NPC_MENU_CMD @ 0x004C2460: invocar callback Lua registrado en el NPC abierto (LuaArgumentNPCMenu)
	if player.OpenNPCHandle != 0 && player.CurrentMap != nil {
		player.CurrentMap.mu.RLock()
		cbName := player.CurrentMap.NPCInteractCB[uint32(player.OpenNPCHandle)]
		eng := player.CurrentMap.luaEngine
		player.CurrentMap.mu.RUnlock()
		if cbName != "" && eng != nil {
			_, _ = eng.CallFunction(cbName, glua.LNumber(player.OpenNPCHandle), glua.LNumber(player.MapObjectID), glua.LNumber(menuAck))
		}
	}
}

// handleScenarioAreaEntryAck maneja PROTO_NC_SCENARIO_AREAENTRY_ACK (0x6C06 -> sp_NC_SCENARIO_AREAENTRY_ACK @ 0x0050CD90).
func (h *Handler) handleScenarioAreaEntryAck(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || pkt.Reader.Remaining() < 32 {
		return
	}
	areaBytes, _ := pkt.Reader.ReadBytes(32)
	areaName := strings.TrimRight(string(areaBytes), "\x00")
	if player.CurrentMap != nil {
		player.CurrentMap.mu.RLock()
		eng := player.CurrentMap.luaEngine
		cbName := ""
		if player.CurrentMap.ScenarioInterrupts != nil {
			if cb, ok := player.CurrentMap.ScenarioInterrupts["AreaEntry:"+areaName]; ok {
				cbName = cb
			} else if cb, ok := player.CurrentMap.ScenarioInterrupts["AreaEntry"]; ok {
				cbName = cb
			}
		}
		player.CurrentMap.mu.RUnlock()
		if eng != nil {
			if cbName != "" {
				player.CurrentMap.dispatchLuaAreaEvent(cbName, areaName, player.MapObjectID)
			} else {
				_, _ = eng.CallFunction("AreaEntry", glua.LString(areaName), glua.LNumber(player.MapObjectID))
			}
		}
	}
}

// handleScenarioAreaLeaveAck maneja PROTO_NC_SCENARIO_AREALEAVE_ACK (0x6C08 -> sp_NC_SCENARIO_AREALEAVE_ACK @ 0x0050CF00).
func (h *Handler) handleScenarioAreaLeaveAck(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || pkt.Reader.Remaining() < 32 {
		return
	}
	areaBytes, _ := pkt.Reader.ReadBytes(32)
	areaName := strings.TrimRight(string(areaBytes), "\x00")
	if player.CurrentMap != nil {
		player.CurrentMap.mu.RLock()
		eng := player.CurrentMap.luaEngine
		cbName := ""
		if player.CurrentMap.ScenarioInterrupts != nil {
			if cb, ok := player.CurrentMap.ScenarioInterrupts["AreaLeave:"+areaName]; ok {
				cbName = cb
			} else if cb, ok := player.CurrentMap.ScenarioInterrupts["AreaLeave"]; ok {
				cbName = cb
			}
		}
		player.CurrentMap.mu.RUnlock()
		if eng != nil {
			if cbName != "" {
				player.CurrentMap.dispatchLuaAreaEvent(cbName, areaName, player.MapObjectID)
			} else {
				_, _ = eng.CallFunction("AreaLeave", glua.LString(areaName), glua.LNumber(player.MapObjectID))
			}
		}
	}
}

// handleCharTutorialStepAck maneja PROTO_NC_CHAR_TUTORIAL_STEP_ACK (0x1117).
func (h *Handler) handleCharTutorialStepAck(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	step, _ := pkt.Reader.ReadByte()
	player.Char.TutorialStep = step
	if h.charRepo != nil {
		_ = h.charRepo.UpdateCharacter(player.Char)
	}
	if player.CurrentMap != nil {
		player.CurrentMap.mu.RLock()
		eng := player.CurrentMap.luaEngine
		player.CurrentMap.mu.RUnlock()
		if eng != nil {
			if _, err := eng.CallFunction("Tutorial_Step", glua.LNumber(player.MapObjectID), glua.LNumber(step)); err != nil {
				log.Printf("[Zone][Tutorial] Lua step %d callback info: %v", step, err)
			}
		}
	}
	saveCmd := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_TUTORIAL_STEP_SAVE_ACK)
	saveCmd.WriteUint32(uint32(player.Char.ID))
	saveCmd.WriteByte(step)
	saveCmd.Fill(4, 0)
	_ = client.SendPacket(saveCmd)
}
