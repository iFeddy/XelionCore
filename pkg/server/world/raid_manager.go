package world

import (
	"log"
	"strings"
	"sync"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// RaidMember representa un miembro dentro de una banda (Raid).
type RaidMember struct {
	CharID      int
	CharName    string
	Class       byte
	Level       byte
	PartyIndex  byte // 0..3
	SlotIndex   byte // 0..4
	IsLeader    bool
	IsSubLeader bool
	Client      *network.Client
}

// Raid representa una banda oficial de hasta 20 jugadores (4 grupos x 5 miembros).
type Raid struct {
	ID          uint16
	LeaderID    int
	LeaderName  string
	LooterID    int
	LooterName  string
	SubLeaders  map[string]bool
	LootingType byte
	ItemGrade   byte
	PartyNos    [4]uint16
	Members     map[int]*RaidMember // CharID -> RaidMember
}

// RaidManager administra los grupos de banda (Dept 44) en WorldService.
type RaidManager struct {
	mu             sync.RWMutex
	charRepo       database.CharacterRepository
	partyMgr       *PartyManager
	nextRaidID     uint16
	raids          map[uint16]*Raid
	charToRaid     map[int]uint16
	pendingInvites map[int]uint16 // TargetCharID -> RaidID
	onWMSEvent     func(symbol string, payload map[string]interface{})
}

// NewRaidManager inicializa el administrador de bandas de WorldService.
func NewRaidManager(charRepo database.CharacterRepository, partyMgr *PartyManager) *RaidManager {
	return &RaidManager{
		charRepo:       charRepo,
		partyMgr:       partyMgr,
		nextRaidID:     1,
		raids:          make(map[uint16]*Raid),
		charToRaid:     make(map[int]uint16),
		pendingInvites: make(map[int]uint16),
	}
}

// SetWMSEmitter conecta RaidManager con el bus S2S World -> Zone.
func (rm *RaidManager) SetWMSEmitter(fn func(symbol string, payload map[string]interface{})) {
	rm.mu.Lock()
	rm.onWMSEvent = fn
	rm.mu.Unlock()
}

func (rm *RaidManager) emitWMSLocked(symbol string, payload map[string]interface{}) {
	if rm.onWMSEvent != nil {
		rm.onWMSEvent(symbol, payload)
	}
}

func (rm *RaidManager) resolveCharName(client *network.Client) string {
	if client == nil {
		return ""
	}
	if strings.TrimSpace(client.CharName) != "" {
		return client.CharName
	}
	if rm.partyMgr != nil && client.CharacterID > 0 {
		rm.partyMgr.mu.RLock()
		for _, m := range rm.partyMgr.onlineChars {
			if m != nil && m.CharID == client.CharacterID && strings.TrimSpace(m.CharName) != "" {
				name := m.CharName
				rm.partyMgr.mu.RUnlock()
				return name
			}
		}
		rm.partyMgr.mu.RUnlock()
	}
	return client.Username
}

func (r *Raid) findFirstFreeSlot() (byte, byte, bool) {
	var occupied [4][5]bool
	for _, m := range r.Members {
		if m != nil && m.PartyIndex < 4 && m.SlotIndex < 5 {
			occupied[m.PartyIndex][m.SlotIndex] = true
		}
	}
	for p := byte(0); p < 4; p++ {
		for s := byte(0); s < 5; s++ {
			if !occupied[p][s] {
				return p, s, true
			}
		}
	}
	return 0, 0, false
}

// RegisterOnline restaura la sesión de un miembro de Raid tras reconexión y notifica a la banda y a Zone.
func (rm *RaidManager) RegisterOnline(client *network.Client, charID int, charName string, classID, level byte) {
	if charID <= 0 {
		return
	}
	rm.mu.Lock()
	defer rm.mu.Unlock()

	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		return
	}
	raid, exists := rm.raids[raidID]
	if !exists || raid == nil {
		delete(rm.charToRaid, charID)
		return
	}
	if m, ok := raid.Members[charID]; ok && m != nil {
		m.Client = client
		if strings.TrimSpace(charName) != "" {
			m.CharName = charName
		}
		m.Class = classID
		m.Level = level
		loginCmd := protocol.New_PROTO_NC_RAID_LOGININFO_CMD(m.CharName)
		for _, other := range raid.Members {
			if other != nil && other.CharID != charID && other.Client != nil {
				_ = other.Client.SendPacket(loginCmd)
			}
		}
		rm.emitWMSLocked("wms_NC_RAID_ZONE_LOGIN_CMD", map[string]interface{}{
			"raid_id":    int(raid.ID),
			"char_id":    charID,
			"loot_type":  int(raid.LootingType),
			"item_grade": int(raid.ItemGrade),
			"leader_id":  raid.LeaderID,
			"looter_id":  raid.LooterID,
		})
	}
}

// SendMemberListToClient envía PROTO_NC_RAID_MEMBER_LIST_CMD (0xB005) al reconectar al mapa.
func (rm *RaidManager) SendMemberListToClient(client *network.Client) {
	if client == nil || client.CharacterID <= 0 {
		return
	}
	rm.mu.RLock()
	defer rm.mu.RUnlock()

	raidID, inRaid := rm.charToRaid[client.CharacterID]
	if !inRaid {
		return
	}
	raid, exists := rm.raids[raidID]
	if !exists || raid == nil {
		return
	}
	slots := make([]protocol.RaidMemberListSlot, 0, len(raid.Members))
	for _, m := range raid.Members {
		if m == nil {
			continue
		}
		st := byte(0)
		if m.Client != nil {
			st = 1
		}
		slots = append(slots, protocol.RaidMemberListSlot{
			PartyIndex:   m.PartyIndex,
			SlotIndex:    m.SlotIndex,
			CharName:     m.CharName,
			MemberStatus: st,
			CharClass:    m.Class,
		})
	}
	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_MEMBER_LIST_CMD(raid.ID, raid.PartyNos, raid.LootingType, raid.ItemGrade, slots))
}

// UnregisterOnline marca al miembro desconectado; si era líder transfiere liderazgo y si no queda nadie online disuelve la banda.
func (rm *RaidManager) UnregisterOnline(charID int) {
	if charID <= 0 {
		return
	}
	rm.mu.Lock()
	defer rm.mu.Unlock()

	delete(rm.pendingInvites, charID)
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		return
	}
	raid, exists := rm.raids[raidID]
	if !exists || raid == nil {
		delete(rm.charToRaid, charID)
		return
	}

	var disconnected *RaidMember
	var firstOnline *RaidMember
	onlineCount := 0
	for _, m := range raid.Members {
		if m == nil {
			continue
		}
		if m.CharID == charID {
			m.Client = nil
			disconnected = m
		} else if m.Client != nil {
			onlineCount++
			if firstOnline == nil {
				firstOnline = m
			}
		}
	}

	if onlineCount == 0 {
		rm.dissolveRaidLocked(raid)
		return
	}

	if disconnected != nil {
		logoutCmd := protocol.New_PROTO_NC_RAID_LOGOUTINFO_CMD(disconnected.CharName)
		for _, m := range raid.Members {
			if m != nil && m.Client != nil {
				_ = m.Client.SendPacket(logoutCmd)
			}
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_LOGOUT_CMD", map[string]interface{}{
		"raid_id": int(raid.ID),
		"char_id": charID,
	})

	if raid.LeaderID == charID && firstOnline != nil {
		if disconnected != nil {
			disconnected.IsLeader = false
		}
		firstOnline.IsLeader = true
		raid.LeaderID = firstOnline.CharID
		raid.LeaderName = firstOnline.CharName
		setLeaderBroad := protocol.New_PROTO_NC_RAID_SET_LEADER_BROAD_CMD("System", firstOnline.CharName, raid.PartyNos[firstOnline.PartyIndex], firstOnline.PartyIndex, firstOnline.SlotIndex)
		for _, om := range raid.Members {
			if om != nil && om.Client != nil {
				_ = om.Client.SendPacket(setLeaderBroad)
			}
		}
		rm.emitWMSLocked("wms_NC_RAID_ZONE_SET_LEADER_CMD", map[string]interface{}{
			"raid_id":   int(raid.ID),
			"leader_id": firstOnline.CharID,
		})
	}
}

func (rm *RaidManager) dissolveRaidLocked(raid *Raid) {
	if raid == nil {
		return
	}
	dismissCmd := protocol.New_PROTO_NC_RAID_DISMISS_BROAD_CMD(raid.ID)
	memberIDs := make([]int, 0, len(raid.Members))
	for _, m := range raid.Members {
		if m == nil {
			continue
		}
		memberIDs = append(memberIDs, m.CharID)
		delete(rm.charToRaid, m.CharID)
		if m.Client != nil {
			_ = m.Client.SendPacket(dismissCmd)
		}
	}
	delete(rm.raids, raid.ID)
	rm.emitWMSLocked("wms_NC_RAID_ZONE_DISMISS_CMD", map[string]interface{}{
		"raid_id":    int(raid.ID),
		"member_ids": memberIDs,
	})
	log.Printf("[Raid] Raid %d dissolved", raid.ID)
}

// HandleMake crea una nueva banda convirtiendo la Party actual del líder (si existe) al grupo 0 (0xB001).
func (rm *RaidManager) HandleMake(client *network.Client) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	if _, inRaid := rm.charToRaid[charID]; inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_MAKE_ACK(0, 1))
		return
	}

	leaderName := rm.resolveCharName(client)
	raidID := rm.nextRaidID
	rm.nextRaidID++

	raid := &Raid{
		ID:         raidID,
		LeaderID:   charID,
		LeaderName: leaderName,
		SubLeaders: make(map[string]bool),
		PartyNos:   [4]uint16{raidID * 10, raidID*10 + 1, raidID*10 + 2, raidID*10 + 3},
		Members:    make(map[int]*RaidMember),
	}

	var firstPartyChars [5]string
	var memberIDs []int

	if rm.partyMgr != nil {
		if pMembers, lootType, itemGrade, ok := rm.partyMgr.ExtractPartyForRaid(charID); ok && len(pMembers) > 0 {
			raid.LootingType = lootType
			raid.ItemGrade = itemGrade
			for idx, pm := range pMembers {
				if idx >= 5 || pm == nil {
					break
				}
				mName := pm.CharName
				if mName == "" && pm.Client != nil {
					mName = rm.resolveCharName(pm.Client)
				}
				raid.Members[pm.CharID] = &RaidMember{
					CharID:     pm.CharID,
					CharName:   mName,
					Class:      pm.Class,
					Level:      pm.Level,
					PartyIndex: 0,
					SlotIndex:  byte(idx),
					IsLeader:   pm.CharID == charID,
					Client:     pm.Client,
				}
				rm.charToRaid[pm.CharID] = raidID
				firstPartyChars[idx] = mName
				memberIDs = append(memberIDs, pm.CharID)
			}
		}
	}

	if len(raid.Members) == 0 {
		leaderMember := &RaidMember{
			CharID:     charID,
			CharName:   leaderName,
			PartyIndex: 0,
			SlotIndex:  0,
			IsLeader:   true,
			Client:     client,
		}
		raid.Members[charID] = leaderMember
		rm.charToRaid[charID] = raidID
		firstPartyChars[0] = leaderName
		memberIDs = append(memberIDs, charID)
	}

	rm.raids[raidID] = raid

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_MAKE_ACK(raidID, 0))
	broad := protocol.New_PROTO_NC_RAID_MAKE_BROAD_CMD(raidID, raid.PartyNos, firstPartyChars)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broad)
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_MAKE_CMD", map[string]interface{}{
		"raid_id":    int(raidID),
		"leader_id":  charID,
		"member_ids": memberIDs,
		"loot_type":  int(raid.LootingType),
		"item_grade": int(raid.ItemGrade),
	})
	log.Printf("[Raid] Raid %d created by '%s' (%d members)", raidID, leaderName, len(raid.Members))
}

// HandleLootingType configura la regla de botín de la banda (0xB008).
func (rm *RaidManager) HandleLootingType(client *network.Client, itemGrade, lootingType byte) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_LOOTING_TYPE_ACK(1))
		return
	}
	raid := rm.raids[raidID]
	if raid.LeaderID != charID {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_LOOTING_TYPE_ACK(2))
		return
	}

	raid.ItemGrade = itemGrade
	raid.LootingType = lootingType

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_LOOTING_TYPE_ACK(0))
	broadCmd := protocol.New_PROTO_NC_RAID_LOOTING_TYPE_BROAD_CMD(itemGrade, lootingType)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_LOOTING_TYPE_CMD", map[string]interface{}{
		"raid_id":    int(raid.ID),
		"loot_type":  int(lootingType),
		"item_grade": int(itemGrade),
	})
}

// HandleInvitation invita a un jugador a unirse a la banda (0xB00C).
func (rm *RaidManager) HandleInvitation(client *network.Client, targetName string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	inviterName := rm.resolveCharName(client)
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ACK(targetName, 1))
		return
	}
	raid := rm.raids[raidID]
	if raid.LeaderID != charID && !raid.SubLeaders[strings.ToLower(inviterName)] {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ACK(targetName, 2))
		return
	}

	if len(raid.Members) >= 20 {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ACK(targetName, 3))
		return
	}

	var targetClient *network.Client
	var targetID int
	if rm.partyMgr != nil {
		targetKey := strings.ToLower(strings.TrimSpace(targetName))
		rm.partyMgr.mu.RLock()
		if m, exists := rm.partyMgr.onlineChars[targetKey]; exists && m != nil {
			targetClient = m.Client
			targetID = m.CharID
		}
		rm.partyMgr.mu.RUnlock()
	}

	if targetClient == nil || targetID == 0 {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ACK(targetName, 4)) // Offline
		return
	}

	if _, alreadyInRaid := rm.charToRaid[targetID]; alreadyInRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ACK(targetName, 5)) // Already in raid
		return
	}

	rm.pendingInvites[targetID] = raidID
	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ACK(targetName, 0))
	_ = targetClient.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_CMD(inviterName))
}

// HandleInvitationAnswer procesa la respuesta a la invitación de banda (0xB00F).
func (rm *RaidManager) HandleInvitationAnswer(client *network.Client, isAllow byte, masterName string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	raidID, hasInvite := rm.pendingInvites[charID]
	if !hasInvite {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ANSWER_ACK(1))
		return
	}
	delete(rm.pendingInvites, charID)

	if isAllow == 0 {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ANSWER_ACK(0))
		return
	}

	raid, exists := rm.raids[raidID]
	if !exists || len(raid.Members) >= 20 {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ANSWER_ACK(2))
		return
	}

	partyIdx, slotIdx, hasSlot := raid.findFirstFreeSlot()
	if !hasSlot {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ANSWER_ACK(2))
		return
	}

	charName := rm.resolveCharName(client)
	var classID, level byte
	if rm.partyMgr != nil {
		rm.partyMgr.mu.RLock()
		if pm, ok := rm.partyMgr.onlineChars[strings.ToLower(strings.TrimSpace(charName))]; ok && pm != nil {
			classID = pm.Class
			level = pm.Level
		}
		rm.partyMgr.mu.RUnlock()
	}

	newMember := &RaidMember{
		CharID:     charID,
		CharName:   charName,
		Class:      classID,
		Level:      level,
		PartyIndex: partyIdx,
		SlotIndex:  slotIdx,
		Client:     client,
	}
	raid.Members[charID] = newMember
	rm.charToRaid[charID] = raidID

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_INVITATION_ANSWER_ACK(0))

	broadCmd := protocol.New_PROTO_NC_RAID_MEMBER_JOIN_BROAD_CMD(raid.PartyNos[partyIdx], partyIdx, slotIdx, charName)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_MEMBER_JOIN_CMD", map[string]interface{}{
		"raid_id":    int(raid.ID),
		"char_id":    charID,
		"party_idx":  int(partyIdx),
		"slot_idx":   int(slotIdx),
		"loot_type":  int(raid.LootingType),
		"item_grade": int(raid.ItemGrade),
		"leader_id":  raid.LeaderID,
		"looter_id":  raid.LooterID,
	})
	log.Printf("[Raid] '%s' joined Raid %d (Slot %d:%d)", charName, raidID, partyIdx, slotIdx)
}

// HandleLeave remueve al personaje de la banda (0xB014).
func (rm *RaidManager) HandleLeave(client *network.Client) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_LEAVE_ACK(1))
		return
	}
	raid, exists := rm.raids[raidID]
	if !exists {
		return
	}

	member, hasMember := raid.Members[charID]
	if !hasMember {
		return
	}

	delete(raid.Members, charID)
	delete(rm.charToRaid, charID)
	delete(raid.SubLeaders, strings.ToLower(member.CharName))

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_LEAVE_ACK(0))

	broadCmd := protocol.New_PROTO_NC_RAID_LEAVE_BROAD_CMD(raid.PartyNos[member.PartyIndex], member.PartyIndex, member.SlotIndex, member.CharName)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_LEAVE_CMD", map[string]interface{}{
		"raid_id": int(raid.ID),
		"char_id": charID,
	})

	if len(raid.Members) == 0 {
		rm.dissolveRaidLocked(raid)
	} else if raid.LeaderID == charID {
		for _, m := range raid.Members {
			if m == nil {
				continue
			}
			raid.LeaderID = m.CharID
			raid.LeaderName = m.CharName
			m.IsLeader = true
			setLeaderBroad := protocol.New_PROTO_NC_RAID_SET_LEADER_BROAD_CMD("System", m.CharName, raid.PartyNos[m.PartyIndex], m.PartyIndex, m.SlotIndex)
			for _, om := range raid.Members {
				if om != nil && om.Client != nil {
					_ = om.Client.SendPacket(setLeaderBroad)
				}
			}
			rm.emitWMSLocked("wms_NC_RAID_ZONE_SET_LEADER_CMD", map[string]interface{}{
				"raid_id":   int(raid.ID),
				"leader_id": m.CharID,
			})
			break
		}
	}
}

// HandleVanish expulsa a un miembro de la banda (0xB018).
func (rm *RaidManager) HandleVanish(client *network.Client, vanishName string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	cmdName := rm.resolveCharName(client)
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_VANISH_ACK(vanishName, 1))
		return
	}
	raid := rm.raids[raidID]
	if raid.LeaderID != charID && !raid.SubLeaders[strings.ToLower(cmdName)] {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_VANISH_ACK(vanishName, 2))
		return
	}

	targetKey := strings.ToLower(strings.TrimSpace(vanishName))
	var targetMember *RaidMember
	for _, m := range raid.Members {
		if m != nil && strings.ToLower(m.CharName) == targetKey {
			targetMember = m
			break
		}
	}

	if targetMember == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_VANISH_ACK(vanishName, 3))
		return
	}

	delete(raid.Members, targetMember.CharID)
	delete(rm.charToRaid, targetMember.CharID)
	delete(raid.SubLeaders, targetKey)

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_VANISH_ACK(targetMember.CharName, 0))
	if targetMember.Client != nil {
		_ = targetMember.Client.SendPacket(protocol.New_PROTO_NC_RAID_LEAVE_ACK(0))
	}

	broadCmd := protocol.New_PROTO_NC_RAID_VANISH_BROAD_CMD(raid.PartyNos[targetMember.PartyIndex], targetMember.PartyIndex, targetMember.SlotIndex, cmdName, targetMember.CharName)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_VANISH_CMD", map[string]interface{}{
		"raid_id": int(raid.ID),
		"char_id": targetMember.CharID,
	})
}

// HandleSlotMove intercambia o mueve miembros entre casillas de la banda actualizando PartyIndex/SlotIndex (0xB027).
func (rm *RaidManager) HandleSlotMove(client *network.Client, prePos, postPos uint32, preChar, postChar string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	cmdName := rm.resolveCharName(client)
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SLOT_MOVE_ACK(preChar, 1))
		return
	}
	raid := rm.raids[raidID]
	if raid.LeaderID != charID && !raid.SubLeaders[strings.ToLower(cmdName)] {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SLOT_MOVE_ACK(preChar, 2))
		return
	}

	// Actualizar índices de casilla en memoria (0..19 -> partyIdx = pos/5, slotIdx = pos%5)
	if prePos < 20 && postPos < 20 {
		preP, preS := byte(prePos/5), byte(prePos%5)
		postP, postS := byte(postPos/5), byte(postPos%5)
		var mPre, mPost *RaidMember
		for _, m := range raid.Members {
			if m == nil {
				continue
			}
			if (preChar != "" && strings.EqualFold(m.CharName, strings.TrimSpace(preChar))) || (mPre == nil && m.PartyIndex == preP && m.SlotIndex == preS) {
				mPre = m
			}
			if (postChar != "" && strings.EqualFold(m.CharName, strings.TrimSpace(postChar))) || (mPost == nil && m.PartyIndex == postP && m.SlotIndex == postS) {
				mPost = m
			}
		}
		if mPre != nil {
			mPre.PartyIndex = postP
			mPre.SlotIndex = postS
		}
		if mPost != nil && mPost != mPre {
			mPost.PartyIndex = preP
			mPost.SlotIndex = preS
		}
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SLOT_MOVE_ACK(preChar, 0))
	broadCmd := protocol.New_PROTO_NC_RAID_SLOT_MOVE_BROAD_CMD(cmdName, prePos, postPos, preChar, postChar)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_SLOT_MOVE_CMD", map[string]interface{}{
		"raid_id":  int(raid.ID),
		"pre_pos":  int(prePos),
		"post_pos": int(postPos),
	})
}

// HandleSetLeader transfiere el liderazgo de la banda (0xB02B).
func (rm *RaidManager) HandleSetLeader(client *network.Client, newLeaderName string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	cmdName := rm.resolveCharName(client)
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_LEADER_ACK(newLeaderName, 1))
		return
	}
	raid := rm.raids[raidID]
	if raid.LeaderID != charID {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_LEADER_ACK(newLeaderName, 2))
		return
	}

	targetKey := strings.ToLower(strings.TrimSpace(newLeaderName))
	var newLeader *RaidMember
	for _, m := range raid.Members {
		if m != nil && strings.ToLower(m.CharName) == targetKey {
			newLeader = m
			break
		}
	}

	if newLeader == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_LEADER_ACK(newLeaderName, 3))
		return
	}

	for _, m := range raid.Members {
		if m != nil {
			m.IsLeader = (m.CharID == newLeader.CharID)
		}
	}
	raid.LeaderID = newLeader.CharID
	raid.LeaderName = newLeader.CharName

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_LEADER_ACK(newLeader.CharName, 0))
	broadCmd := protocol.New_PROTO_NC_RAID_SET_LEADER_BROAD_CMD(cmdName, newLeader.CharName, raid.PartyNos[newLeader.PartyIndex], newLeader.PartyIndex, newLeader.SlotIndex)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_SET_LEADER_CMD", map[string]interface{}{
		"raid_id":   int(raid.ID),
		"leader_id": newLeader.CharID,
	})
}

// HandleSetSubLeader asigna un subjefe de banda (0xB030).
func (rm *RaidManager) HandleSetSubLeader(client *network.Client, subLeaderName string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	cmdName := rm.resolveCharName(client)
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_SUB_LEADER_ACK(subLeaderName, 1))
		return
	}
	raid := rm.raids[raidID]
	if raid.LeaderID != charID {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_SUB_LEADER_ACK(subLeaderName, 2))
		return
	}

	targetKey := strings.ToLower(strings.TrimSpace(subLeaderName))
	var target *RaidMember
	for _, m := range raid.Members {
		if m != nil && strings.ToLower(m.CharName) == targetKey {
			target = m
			break
		}
	}
	if target == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_SUB_LEADER_ACK(subLeaderName, 3))
		return
	}

	target.IsSubLeader = true
	raid.SubLeaders[targetKey] = true

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_SUB_LEADER_ACK(target.CharName, 0))
	broadCmd := protocol.New_PROTO_NC_RAID_SET_SUB_LEADER_BROAD_CMD(cmdName, target.CharName, raid.PartyNos[target.PartyIndex], target.PartyIndex, target.SlotIndex)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_SET_SUB_LEADER_CMD", map[string]interface{}{
		"raid_id": int(raid.ID),
		"char_id": target.CharID,
	})
}

// HandleDelSubLeader remueve a un subjefe de banda (0xB035).
func (rm *RaidManager) HandleDelSubLeader(client *network.Client, delSubLeaderName string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	cmdName := rm.resolveCharName(client)
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_DEL_SUB_LEADER_ACK(delSubLeaderName, 1))
		return
	}
	raid := rm.raids[raidID]
	if raid.LeaderID != charID {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_DEL_SUB_LEADER_ACK(delSubLeaderName, 2))
		return
	}

	targetKey := strings.ToLower(strings.TrimSpace(delSubLeaderName))
	var target *RaidMember
	for _, m := range raid.Members {
		if m != nil && strings.ToLower(m.CharName) == targetKey {
			target = m
			break
		}
	}
	if target == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_DEL_SUB_LEADER_ACK(delSubLeaderName, 3))
		return
	}

	target.IsSubLeader = false
	delete(raid.SubLeaders, targetKey)

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_DEL_SUB_LEADER_ACK(target.CharName, 0))
	broadCmd := protocol.New_PROTO_NC_RAID_DEL_SUB_LEADER_BROAD_CMD(cmdName, target.CharName, raid.PartyNos[target.PartyIndex], target.PartyIndex, target.SlotIndex)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_DEL_SUB_LEADER_CMD", map[string]interface{}{
		"raid_id": int(raid.ID),
		"char_id": target.CharID,
	})
}

// HandleSetLooter designa al recolector de banda (0xB03A).
func (rm *RaidManager) HandleSetLooter(client *network.Client, looterName string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	charID := client.CharacterID
	cmdName := rm.resolveCharName(client)
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_LOOTER_ACK(looterName, 1))
		return
	}
	raid := rm.raids[raidID]
	if raid.LeaderID != charID {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_LOOTER_ACK(looterName, 2))
		return
	}

	targetKey := strings.ToLower(strings.TrimSpace(looterName))
	var target *RaidMember
	for _, m := range raid.Members {
		if m != nil && strings.ToLower(m.CharName) == targetKey {
			target = m
			break
		}
	}
	if target == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_LOOTER_ACK(looterName, 3))
		return
	}

	raid.LooterID = target.CharID
	raid.LooterName = target.CharName

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_SET_LOOTER_ACK(target.CharName, 0))
	broadCmd := protocol.New_PROTO_NC_RAID_SET_LOOTER_BROAD_CMD(cmdName, target.CharName, raid.PartyNos[target.PartyIndex], target.PartyIndex, target.SlotIndex)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
	rm.emitWMSLocked("wms_NC_RAID_ZONE_SET_LOOTER_CMD", map[string]interface{}{
		"raid_id":   int(raid.ID),
		"looter_id": target.CharID,
	})
}

// HandleChat difunde un mensaje a todos los miembros de la banda (0xB03F).
func (rm *RaidManager) HandleChat(client *network.Client, chatText string) {
	rm.HandleChatWithLinks(client, chatText, 0, nil)
}

// HandleChatWithLinks difunde un mensaje con item-links opcionales a todos los miembros de la banda (0xB03F).
func (rm *RaidManager) HandleChatWithLinks(client *network.Client, chatText string, itemLinkCount byte, linkData []byte) {
	rm.mu.RLock()
	defer rm.mu.RUnlock()

	charID := client.CharacterID
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_CHAT_ACK(1))
		return
	}
	raid, exists := rm.raids[raidID]
	if !exists {
		return
	}

	talker := rm.resolveCharName(client)
	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_CHAT_ACK(0))
	broadCmd := protocol.New_PROTO_NC_RAID_CHAT_BROAD_CMD_WithLinks(talker, chatText, itemLinkCount, linkData)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
}

// HandleWarning emite un aviso destacado del líder a la banda (0xB042).
func (rm *RaidManager) HandleWarning(client *network.Client, warningText string) {
	rm.HandleWarningWithLinks(client, warningText, 0, nil)
}

// HandleWarningWithLinks emite un aviso destacado con item-links opcionales a la banda (0xB042).
func (rm *RaidManager) HandleWarningWithLinks(client *network.Client, warningText string, itemLinkCount byte, linkData []byte) {
	rm.mu.RLock()
	defer rm.mu.RUnlock()

	charID := client.CharacterID
	raidID, inRaid := rm.charToRaid[charID]
	if !inRaid {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_WARNING_ACK(1))
		return
	}
	raid, exists := rm.raids[raidID]
	if !exists {
		return
	}
	talker := rm.resolveCharName(client)
	if raid.LeaderID != charID && !raid.SubLeaders[strings.ToLower(talker)] {
		_ = client.SendPacket(protocol.New_PROTO_NC_RAID_WARNING_ACK(2))
		return
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_RAID_WARNING_ACK(0))
	broadCmd := protocol.New_PROTO_NC_RAID_WARNING_BROAD_CMD_WithLinks(talker, warningText, itemLinkCount, linkData)
	for _, m := range raid.Members {
		if m != nil && m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
}
