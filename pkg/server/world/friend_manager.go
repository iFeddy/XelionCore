package world

import (
	"log"
	"strings"
	"sync"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// FriendManager administra las interacciones sociales y persistencia de amigos en WorldService.
type FriendManager struct {
	mu               sync.RWMutex
	charRepo         database.CharacterRepository
	partyMgr         *PartyManager
	pendingInvites   map[int]int // TargetCharID -> RequesterCharID
	extraFriendSlots map[int]int // CharID -> ChargedBonuses.ExtraFriendSlots (AddFriend_List)
}

// NewFriendManager inicializa el gestor de amigos.
func NewFriendManager(repo database.CharacterRepository, pm *PartyManager) *FriendManager {
	return &FriendManager{
		charRepo:         repo,
		partyMgr:         pm,
		pendingInvites:   make(map[int]int),
		extraFriendSlots: make(map[int]int),
	}
}

// SetExtraFriendSlots actualiza los slots extra de amigos sincronizados desde Zone (AddFriend_List enum 44).
func (fm *FriendManager) SetExtraFriendSlots(charID, extra int) {
	if charID <= 0 {
		return
	}
	if extra < 0 {
		extra = 0
	}
	fm.mu.Lock()
	fm.extraFriendSlots[charID] = extra
	fm.mu.Unlock()
}

// MaxFriendSlots devuelve el límite máximo de amigos del personaje (base 50 + AddFriend_List).
func (fm *FriendManager) MaxFriendSlots(charID int) int {
	fm.mu.RLock()
	extra := fm.extraFriendSlots[charID]
	fm.mu.RUnlock()
	return 50 + extra
}

// SendFriendList despacha la lista oficial de amigos del jugador (PROTO_NC_FRIEND_LIST_CMD 0x5407).
func (fm *FriendManager) SendFriendList(client *network.Client) {
	charID := client.CharacterID
	if charID <= 0 {
		return
	}

	friends, err := fm.charRepo.GetFriends(charID)
	if err != nil {
		log.Printf("[Friend][%s] Error loading friends for char %d: %v", client.RemoteAddr(), charID, err)
		return
	}

	fm.partyMgr.mu.RLock()
	entries := make([]protocol.FriendEntry, 0, len(friends))
	for _, f := range friends {
		isOnline := false
		currentMap := f.Map
		if onlineMem, exists := fm.partyMgr.onlineChars[strings.ToLower(f.CharName)]; exists && onlineMem.Client != nil {
			isOnline = true
		}
		entries = append(entries, protocol.FriendEntry{
			CharName: f.CharName,
			IsOnline: isOnline,
			Map:      currentMap,
			Class:    f.Class,
			Level:    f.Level,
		})
	}
	fm.partyMgr.mu.RUnlock()

	log.Printf("[Friend][%s] Sent %d friend(s) to '%s'", client.RemoteAddr(), len(entries), client.Username)
	_ = client.SendPacket(protocol.New_PROTO_NC_FRIEND_LIST_CMD(entries))
}

// RequestFriend procesa la solicitud de agregar amigo (0x5401 PROTO_NC_FRIEND_SET_REQ).
func (fm *FriendManager) RequestFriend(requester *network.Client, targetName string) {
	fm.partyMgr.mu.RLock()
	targetMem, exists := fm.partyMgr.onlineChars[strings.ToLower(strings.TrimSpace(targetName))]
	fm.partyMgr.mu.RUnlock()

	if !exists || targetMem.Client == nil {
		log.Printf("[Friend] Target friend '%s' is not online", targetName)
		_ = requester.SendPacket(protocol.New_PROTO_NC_FRIEND_SET_ACK(requester.CharName, targetName, 1)) // 1: Not found / offline
		return
	}

	if targetMem.CharID == requester.CharacterID {
		log.Printf("[Friend] Cannot add oneself as friend")
		return
	}

	// Registrar solicitud pendiente
	fm.mu.Lock()
	fm.pendingInvites[targetMem.CharID] = requester.CharacterID
	fm.mu.Unlock()

	// Obtener nombre del solicitante
	requesterName := requester.CharName
	if requesterName == "" {
		requesterName = requester.Username
	}
	fm.partyMgr.mu.RLock()
	for _, m := range fm.partyMgr.onlineChars {
		if m.CharID == requester.CharacterID {
			requesterName = m.CharName
			break
		}
	}
	fm.partyMgr.mu.RUnlock()

	log.Printf("[Friend] '%s' requested friendship with '%s'", requesterName, targetMem.CharName)
	_ = targetMem.Client.SendPacket(protocol.New_PROTO_NC_FRIEND_SET_CONFIRM_REQ(requesterName, targetMem.CharName))
}

// AcceptFriend procesa la aceptación de solicitud (0x5404 PROTO_NC_FRIEND_SET_CONFIRM_ACK).
func (fm *FriendManager) AcceptFriend(target *network.Client) {
	fm.AcceptFriendConfirm(target, true)
}

// AcceptFriendConfirm procesa la respuesta accept_friend de PROTO_NC_FRIEND_SET_CONFIRM_ACK (41 bytes).
func (fm *FriendManager) AcceptFriendConfirm(target *network.Client, accept bool) {
	fm.mu.Lock()
	requesterID, hasInvite := fm.pendingInvites[target.CharacterID]
	if hasInvite {
		delete(fm.pendingInvites, target.CharacterID)
	}
	fm.mu.Unlock()

	if !hasInvite {
		return
	}

	if !accept {
		targetName := target.CharName
		if targetName == "" {
			targetName = target.Username
		}
		fm.partyMgr.mu.RLock()
		for _, m := range fm.partyMgr.onlineChars {
			if m.CharID == requesterID && m.Client != nil {
				reqName := m.Client.CharName
				if reqName == "" {
					reqName = m.Client.Username
				}
				_ = m.Client.SendPacket(protocol.New_PROTO_NC_FRIEND_REFUSE_CMD(targetName))
				_ = m.Client.SendPacket(protocol.New_PROTO_NC_FRIEND_SET_ACK(reqName, targetName, 1))
				break
			}
		}
		fm.partyMgr.mu.RUnlock()
		return
	}

	targetID := target.CharacterID
	targetName := target.CharName
	if targetName == "" {
		targetName = target.Username
	}

	// Persistir relación en base de datos tFriend (p_Friend_Set) respetando 50 + ExtraFriendSlots
	if err := fm.charRepo.AddFriendWithMax(requesterID, targetID, fm.MaxFriendSlots(requesterID)); err != nil {
		log.Printf("[Friend] Error persisting friendship (%d -> %d): %v", requesterID, targetID, err)
		_ = target.SendPacket(protocol.New_PROTO_NC_FRIEND_SET_ACK(targetName, "", 2))
		return
	}
	if err := fm.charRepo.AddFriendWithMax(targetID, requesterID, fm.MaxFriendSlots(targetID)); err != nil {
		log.Printf("[Friend] Error persisting reciprocal friendship (%d -> %d): %v", targetID, requesterID, err)
		_ = fm.charRepo.RemoveFriend(requesterID, targetID)
		_ = target.SendPacket(protocol.New_PROTO_NC_FRIEND_SET_ACK(targetName, "", 2))
		return
	}

	log.Printf("[Friend] Friendship established between char %d and char %d", requesterID, targetID)

	// Enviar PROTO_NC_FRIEND_ADD_CMD (0x5408) y refrescar lista de ambos
	var reqMember *PartyMember
	var targetMember *PartyMember
	fm.partyMgr.mu.RLock()
	for _, m := range fm.partyMgr.onlineChars {
		if m.CharID == requesterID {
			reqMember = m
		}
		if m.CharID == targetID {
			targetMember = m
		}
	}
	fm.partyMgr.mu.RUnlock()

	if reqMember != nil {
		_ = target.SendPacket(protocol.New_PROTO_NC_FRIEND_ADD_CMD(protocol.FriendEntry{
			CharName: reqMember.CharName,
			IsOnline: reqMember.Client != nil,
			Class:    reqMember.Class,
			Level:    reqMember.Level,
		}))
	}
	fm.SendFriendList(target)

	if reqMember != nil && reqMember.Client != nil {
		tEntry := protocol.FriendEntry{CharName: targetName, IsOnline: true}
		if targetMember != nil {
			tEntry.CharName = targetMember.CharName
			tEntry.Class = targetMember.Class
			tEntry.Level = targetMember.Level
		}
		_ = reqMember.Client.SendPacket(protocol.New_PROTO_NC_FRIEND_ADD_CMD(tEntry))
		fm.SendFriendList(reqMember.Client)
	}
}

// DeleteFriend procesa la eliminación de un amigo (0x5405 PROTO_NC_FRIEND_DEL_REQ).
func (fm *FriendManager) DeleteFriend(client *network.Client, friendName string) {
	charID := client.CharacterID
	charName := client.CharName
	if charName == "" {
		charName = client.Username
	}
	friendChar, err := fm.charRepo.GetCharacterByName(friendName)
	if err != nil || friendChar == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_FRIEND_DEL_ACK(charName, friendName, 1))
		return
	}

	if err := fm.charRepo.RemoveFriend(charID, friendChar.ID); err != nil {
		log.Printf("[Friend] Error removing friend %s for char %d: %v", friendName, charID, err)
		_ = client.SendPacket(protocol.New_PROTO_NC_FRIEND_DEL_ACK(charName, friendName, 1))
		return
	}

	log.Printf("[Friend] '%s' removed friend '%s'", charName, friendName)
	_ = client.SendPacket(protocol.New_PROTO_NC_FRIEND_DEL_ACK(charName, friendName, 0))

	// Notificar a ambos clientes: DEL_CMD (0x540C) al amigo removido + refresco de lista
	fm.SendFriendList(client)

	fm.partyMgr.mu.RLock()
	if fMem, exists := fm.partyMgr.onlineChars[strings.ToLower(friendName)]; exists && fMem.Client != nil {
		_ = fMem.Client.SendPacket(protocol.New_PROTO_NC_FRIEND_DEL_CMD(charName))
		fm.SendFriendList(fMem.Client)
	}
	fm.partyMgr.mu.RUnlock()
}

// SendFriendPoints responde la consulta de puntos de amistad (0x541D PROTO_NC_FRIEND_POINT_REQ).
func (fm *FriendManager) SendFriendPoints(client *network.Client) {
	charID := client.CharacterID
	points, err := fm.charRepo.GetFriendPoints(charID)
	if err != nil {
		points = 0
	}
	_ = client.SendPacket(protocol.New_PROTO_NC_FRIEND_POINT_ACK(uint16(points)))
}

// BroadcastLogin notifica a todos los amigos que el jugador se conectó (0x5409).
func (fm *FriendManager) BroadcastLogin(client *network.Client, charName, mapName string) {
	friends, err := fm.charRepo.GetFriends(client.CharacterID)
	if err != nil {
		return
	}

	cmd := protocol.New_PROTO_NC_FRIEND_LOGIN_CMD(charName, mapName)
	fm.partyMgr.mu.RLock()
	defer fm.partyMgr.mu.RUnlock()

	for _, f := range friends {
		if onlineMem, exists := fm.partyMgr.onlineChars[strings.ToLower(f.CharName)]; exists && onlineMem.Client != nil {
			_ = onlineMem.Client.SendPacket(cmd)
		}
	}
}

// BroadcastLogout notifica a todos los amigos que el jugador se desconectó (0x540A).
func (fm *FriendManager) BroadcastLogout(charID int, charName string) {
	friends, err := fm.charRepo.GetFriends(charID)
	if err != nil {
		return
	}

	cmd := protocol.New_PROTO_NC_FRIEND_LOGOUT_CMD(charName)
	fm.partyMgr.mu.RLock()
	defer fm.partyMgr.mu.RUnlock()

	for _, f := range friends {
		if onlineMem, exists := fm.partyMgr.onlineChars[strings.ToLower(f.CharName)]; exists && onlineMem.Client != nil {
			_ = onlineMem.Client.SendPacket(cmd)
		}
	}
}

// SendDiffFriendPoints notifica el delta de puntos de amistad (0x5425 PROTO_NC_FRIEND_GET_DIFF_FRIEND_POINT_CMD).
func (fm *FriendManager) SendDiffFriendPoints(client *network.Client) {
	if client == nil || client.CharacterID <= 0 || fm.charRepo == nil {
		return
	}
	diff, err := fm.charRepo.GetDiffFriendPoints(client.CharacterID)
	if err == nil && diff > 0 {
		_ = client.SendPacket(protocol.New_PROTO_NC_FRIEND_GET_DIFF_FRIEND_POINT_CMD(uint16(diff)))
	}
}

// BroadcastMapChange notifica cambio de mapa a los amigos online (0x540D).
func (fm *FriendManager) BroadcastMapChange(charID int, charName, mapName string) {
	fm.broadcastToOnlineFriends(charID, protocol.New_PROTO_NC_FRIEND_MAP_CMD(charName, mapName))
}

// BroadcastPartyState notifica ingreso/salida de party a los amigos online (0x540E).
func (fm *FriendManager) BroadcastPartyState(charID int, charName string, inParty bool) {
	flag := byte(0)
	if inParty {
		flag = 1
	}
	fm.broadcastToOnlineFriends(charID, protocol.New_PROTO_NC_FRIEND_PARTY_CMD(charName, flag))
}

// BroadcastLevelUp notifica subida de nivel a los amigos online (0x540F).
func (fm *FriendManager) BroadcastLevelUp(charID int, charName string, level byte) {
	fm.broadcastToOnlineFriends(charID, protocol.New_PROTO_NC_FRIEND_LEVEL_CMD(charName, level))
}

// BroadcastClassChange notifica cambio de clase a los amigos online (0x5418).
func (fm *FriendManager) BroadcastClassChange(charID int, charName string, classID byte) {
	fm.broadcastToOnlineFriends(charID, protocol.New_PROTO_NC_FRIEND_CLASS_CHANGE_CMD(charName, classID))
}

// BroadcastSpecialItem notifica a los amigos online la obtención de un ítem especial (0x5424).
func (fm *FriendManager) BroadcastSpecialItem(charID int, charName string, itemID uint16) {
	fm.broadcastToOnlineFriends(charID, protocol.New_PROTO_NC_FRIEND_SOMEONE_GET_SPECIALITEM_WORLD_CMD(charName, itemID))
}

func (fm *FriendManager) broadcastToOnlineFriends(charID int, pkt *protocol.PacketWriter) {
	if charID <= 0 || fm.charRepo == nil || pkt == nil {
		return
	}
	friends, err := fm.charRepo.GetFriends(charID)
	if err != nil {
		return
	}
	fm.partyMgr.mu.RLock()
	defer fm.partyMgr.mu.RUnlock()
	for _, f := range friends {
		if onlineMem, exists := fm.partyMgr.onlineChars[strings.ToLower(f.CharName)]; exists && onlineMem.Client != nil {
			_ = onlineMem.Client.SendPacket(pkt)
		}
	}
}

// FindFriends procesa la búsqueda de amigos online filtrando por clase y rango de nivel (0x541F PROTO_NC_FRIEND_FIND_FRIENDS_REQ).
func (fm *FriendManager) FindFriends(client *network.Client, pkt *protocol.Packet) {
	var filterClass, minLv, maxLv byte
	if pkt != nil && pkt.Reader != nil && pkt.Reader.Remaining() >= 3 {
		filterClass, _ = pkt.Reader.ReadByte()
		minLv, _ = pkt.Reader.ReadByte()
		maxLv, _ = pkt.Reader.ReadByte()
	}

	fm.partyMgr.mu.RLock()
	var results []protocol.FriendEntry
	for _, m := range fm.partyMgr.onlineChars {
		if m.CharID == client.CharacterID || m.Client == nil {
			continue
		}
		if filterClass != 0 && m.Class != filterClass {
			continue
		}
		if minLv > 0 && m.Level < minLv {
			continue
		}
		if maxLv > 0 && m.Level > maxLv {
			continue
		}
		results = append(results, protocol.FriendEntry{
			CharName: m.CharName,
			IsOnline: true,
			Map:      "",
			Class:    m.Class,
			Level:    m.Level,
		})
		if len(results) >= 20 {
			break
		}
	}
	fm.partyMgr.mu.RUnlock()

	_ = client.SendPacket(protocol.New_PROTO_NC_FRIEND_FIND_FRIENDS_ACK(0, results))
}
