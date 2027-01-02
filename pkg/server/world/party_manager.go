package world

import (
	"log"
	"strings"
	"sync"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// PartyMember representa un jugador dentro de un grupo oficial.
type PartyMember struct {
	CharID    int
	CharName  string
	Class     byte
	Level     byte
	IsMaster  bool
	Client    *network.Client
}

// Party representa un grupo de Fiesta Online administrado por WorldManager (CParty).
type Party struct {
	ID          uint16
	MasterName  string
	MasterID    int
	LooterName  string
	LooterID    int
	LootingType byte // 0: Free-for-all, 1: Round-Robin, 2: Leader-Loot
	ItemGrade   byte
	Members     []*PartyMember
}

// PartyFinderAd representa un anuncio en el buscador de grupos (0x3850).
type PartyFinderAd struct {
	MasterName string
	PartyID    uint16
	Level      byte
	Purpose    string
}

// PartyManager administra la coordinación global de grupos en WorldService.
type PartyManager struct {
	mu             sync.RWMutex
	charRepo       database.CharacterRepository
	nextPartyID    uint16
	parties        map[uint16]*Party
	charToParty    map[int]uint16
	onlineChars    map[string]*PartyMember // CharName (lowercase) -> PartyMember
	pendingInvites map[int]int             // TargetCharID -> InviterCharID
	finderAds      map[uint16]*PartyFinderAd
	onWMSEvent     func(symbol string, payload map[string]interface{})
}

// SetWMSEmitter conecta PartyManager con el bus S2S World -> Zone.
func (pm *PartyManager) SetWMSEmitter(fn func(symbol string, payload map[string]interface{})) {
	pm.mu.Lock()
	pm.onWMSEvent = fn
	pm.mu.Unlock()
}

func (pm *PartyManager) emitWMSLocked(symbol string, payload map[string]interface{}) {
	if pm.onWMSEvent != nil {
		pm.onWMSEvent(symbol, payload)
	}
}

// NewPartyManager inicializa el administrador de grupos con persistencia en Base de Datos.
func NewPartyManager(charRepo database.CharacterRepository) *PartyManager {
	return &PartyManager{
		charRepo:       charRepo,
		nextPartyID:    1,
		parties:        make(map[uint16]*Party),
		charToParty:    make(map[int]uint16),
		onlineChars:    make(map[string]*PartyMember),
		pendingInvites: make(map[int]int),
		finderAds:      make(map[uint16]*PartyFinderAd),
	}
}

// RegisterOnline registra la sesión de un personaje en WorldManager.
// Si ya pertenece a una party activa (ej. reconexión tras desconexión), restaura su sesión y notifica al grupo.
func (pm *PartyManager) RegisterOnline(client *network.Client, charID int, charName string, classID, level byte) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	key := strings.ToLower(strings.TrimSpace(charName))
	pm.onlineChars[key] = &PartyMember{
		CharID:   charID,
		CharName: charName,
		Class:    classID,
		Level:    level,
		Client:   client,
	}

	if partyID, inParty := pm.charToParty[charID]; inParty {
		if party, exists := pm.parties[partyID]; exists && party != nil {
			for _, m := range party.Members {
				if m.CharID == charID {
					m.Client = client
					m.Class = classID
					m.Level = level
					m.CharName = charName
					break
				}
			}
			// Notificar reconexión (PROTO_NC_PARTY_LOGININFO_CMD 0x383D, 20B) a los demás miembros online
			loginInfo := protocol.NewPacketWriter(protocol.PROTO_NC_PARTY_LOGININFO_CMD)
			loginInfo.WriteString(charName, 20)
			for _, m := range party.Members {
				if m.CharID != charID && m.Client != nil {
					_ = m.Client.SendPacket(loginInfo)
				}
			}
			pm.emitWMSLocked("wms_NC_PARTY_LOGIN_CMD", map[string]interface{}{
				"party_id":   int(party.ID),
				"char_id":    charID,
				"loot_type":  int(party.LootingType),
				"item_grade": int(party.ItemGrade),
				"looter_id":  party.LooterID,
			})
			pm.broadcastMemberListLocked(party)
		}
	}
}

// RenameOnlineChar actualiza el nombre en línea de un personaje tras wms_NC_USER_CONNECTION_ZONE_CHANGE_CHAR_ID_CMD.
func (pm *PartyManager) RenameOnlineChar(charID int, newName string) {
	if charID <= 0 || strings.TrimSpace(newName) == "" {
		return
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for k, m := range pm.onlineChars {
		if m != nil && m.CharID == charID {
			delete(pm.onlineChars, k)
			m.CharName = newName
			pm.onlineChars[strings.ToLower(strings.TrimSpace(newName))] = m
			break
		}
	}
}

// LeavePartyByCharID remueve un personaje desconectado en ZoneService de su grupo y presencia en línea.
func (pm *PartyManager) LeavePartyByCharID(charID int) {
	if charID <= 0 {
		return
	}
	pm.UnregisterOnline(charID)
}

// UnregisterOnline marca al personaje como desconectado (Offline) en su grupo, transfiere liderazgo si era
// líder al siguiente miembro online, y solo disuelve el grupo si ya no queda ningún miembro conectado.
func (pm *PartyManager) UnregisterOnline(charID int) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	var charName string
	for k, m := range pm.onlineChars {
		if m.CharID == charID {
			charName = m.CharName
			delete(pm.onlineChars, k)
			break
		}
	}
	delete(pm.pendingInvites, charID)

	partyID, inParty := pm.charToParty[charID]
	if !inParty {
		return
	}

	party, exists := pm.parties[partyID]
	if !exists {
		delete(pm.charToParty, charID)
		return
	}

	// Marcar al miembro como desconectado sin expulsarlo del grupo (paridad oficial WorldManager)
	var disconnected *PartyMember
	var firstOnline *PartyMember
	onlineCount := 0
	for _, m := range party.Members {
		if m.CharID == charID {
			m.Client = nil
			disconnected = m
			if charName == "" {
				charName = m.CharName
			}
		} else if m.Client != nil {
			onlineCount++
			if firstOnline == nil {
				firstOnline = m
			}
		}
	}

	// Si no queda ningún miembro online, disolver la party
	if onlineCount == 0 {
		pm.dissolvePartyLocked(party)
		return
	}

	// Notificar desconexión (PROTO_NC_PARTY_LOGOUTINFO_CMD 0x3847, 20B) a los miembros online
	if charName != "" {
		logoutInfo := protocol.NewPacketWriter(protocol.PROTO_NC_PARTY_LOGOUTINFO_CMD)
		logoutInfo.WriteString(charName, 20)
		for _, m := range party.Members {
			if m.Client != nil {
				_ = m.Client.SendPacket(logoutInfo)
			}
		}
	}
	pm.emitWMSLocked("wms_NC_PARTY_LOGOUT_CMD", map[string]interface{}{
		"party_id": int(party.ID),
		"char_id":  charID,
	})

	// Si el desconectado era el líder, transferir liderazgo al primer miembro online y moverlo al índice 0
	if party.MasterID == charID && firstOnline != nil {
		if disconnected != nil {
			disconnected.IsMaster = false
		}
		firstOnline.IsMaster = true
		party.MasterID = firstOnline.CharID
		party.MasterName = firstOnline.CharName
		// Reordenar para que el nuevo líder quede en party.Members[0]
		reordered := make([]*PartyMember, 0, len(party.Members))
		reordered = append(reordered, firstOnline)
		for _, m := range party.Members {
			if m.CharID != firstOnline.CharID {
				reordered = append(reordered, m)
			}
		}
		party.Members = reordered
		if pm.charRepo != nil {
			_ = pm.charRepo.SetPartyMaster(int(partyID), firstOnline.CharID)
		}
		cmCmd := protocol.NewPacketWriter(protocol.PROTO_NC_PARTY_CHANGEMASTER_CMD)
		cmCmd.WriteUint16(party.ID)
		cmCmd.WriteUint32(uint32(firstOnline.CharID))
		for _, m := range party.Members {
			if m.Client != nil {
				_ = m.Client.SendPacket(cmCmd)
			}
		}
	}

	pm.broadcastMemberListLocked(party)
}

// InviteMember procesa la solicitud de invitación a grupo (0x3802 PROTO_NC_PARTY_JOIN_REQ).
func (pm *PartyManager) InviteMember(inviter *network.Client, targetName string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	inviterID := inviter.CharacterID
	targetKey := strings.ToLower(strings.TrimSpace(targetName))
	target, exists := pm.onlineChars[targetKey]
	if !exists || target.Client == nil {
		log.Printf("[Party] Target '%s' is not online", targetName)
		_ = inviter.SendPacket(protocol.New_PROTO_NC_PARTY_JOIN_ACK(targetName, 0, 1)) // 1: Target offline / not found
		return
	}

	if target.CharID == inviterID {
		log.Printf("[Party] Cannot invite oneself")
		_ = inviter.SendPacket(protocol.New_PROTO_NC_PARTY_JOIN_ACK(targetName, 0, 5))
		return
	}

	// Verificar si el invitado ya está en un grupo
	if _, inParty := pm.charToParty[target.CharID]; inParty {
		log.Printf("[Party] Target '%s' is already in a party", targetName)
		_ = inviter.SendPacket(protocol.New_PROTO_NC_PARTY_JOIN_ACK(targetName, target.Class, 2)) // 2: Already in party
		return
	}

	// Verificar grupo del invitador
	var party *Party
	partyID, inParty := pm.charToParty[inviterID]
	if inParty {
		party = pm.parties[partyID]
		if party.MasterID != inviterID {
			log.Printf("[Party] Inviter %d is not party master", inviterID)
			_ = inviter.SendPacket(protocol.New_PROTO_NC_PARTY_JOIN_ACK(targetName, target.Class, 6))
			return
		}
		if len(party.Members) >= 5 {
			log.Printf("[Party] Party %d is full", partyID)
			_ = inviter.SendPacket(protocol.New_PROTO_NC_PARTY_JOIN_ACK(targetName, target.Class, 3)) // 3: Party is full
			return
		}
	}

	// Registrar invitación pendiente
	pm.pendingInvites[target.CharID] = inviterID

	// Obtener nombre del invitador
	var inviterName string
	for _, m := range pm.onlineChars {
		if m.CharID == inviterID {
			inviterName = m.CharName
			break
		}
	}
	if inviterName == "" {
		inviterName = inviter.Username
	}

	log.Printf("[Party] '%s' invited '%s' to party", inviterName, target.CharName)
	_ = target.Client.SendPacket(protocol.New_PROTO_NC_PARTY_JOINPROPOSE_REQ(inviterName))
}

// AcceptInvite procesa la aceptación de invitación (0x3804 PROTO_NC_PARTY_JOINPROPOSE_ALLOW_ACK).
func (pm *PartyManager) AcceptInvite(target *network.Client) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	targetID := target.CharacterID
	inviterID, hasInvite := pm.pendingInvites[targetID]
	if !hasInvite {
		return
	}
	delete(pm.pendingInvites, targetID)

	var targetMember *PartyMember
	for _, m := range pm.onlineChars {
		if m.CharID == targetID {
			targetMember = m
			break
		}
	}
	if targetMember == nil {
		return
	}

	var party *Party
	partyID, inParty := pm.charToParty[inviterID]
	if !inParty {
		// Crear nuevo grupo
		var inviterMember *PartyMember
		for _, m := range pm.onlineChars {
			if m.CharID == inviterID {
				inviterMember = m
				break
			}
		}
		if inviterMember == nil {
			return
		}

		newID := pm.nextPartyID
		pm.nextPartyID++

		inviterMember.IsMaster = true
		targetMember.IsMaster = false

		party = &Party{
			ID:         newID,
			MasterName: inviterMember.CharName,
			MasterID:   inviterMember.CharID,
			Members:    []*PartyMember{inviterMember, targetMember},
		}

		pm.parties[newID] = party
		pm.charToParty[inviterID] = newID
		pm.charToParty[targetID] = newID

		if pm.charRepo != nil {
			pID, err := pm.charRepo.CreateParty(inviterMember.CharID, 0)
			if err == nil && pID > 0 && uint16(pID) != newID {
				delete(pm.parties, newID)
				newID = uint16(pID)
				party.ID = newID
				pm.parties[newID] = party
				pm.charToParty[inviterID] = newID
				pm.charToParty[targetID] = newID
			}
			_ = pm.charRepo.AddPartyMember(int(newID), inviterMember.CharID, 1)
			_ = pm.charRepo.AddPartyMember(int(newID), targetMember.CharID, 0)
		}
		pm.emitWMSLocked("wms_NC_PARTY_FUNDAMENTAL_CMD", map[string]interface{}{
			"party_id":   int(party.ID),
			"master_id":  party.MasterID,
			"member_ids": []int{inviterID, targetID},
			"loot_type":  int(party.LootingType),
			"item_grade": int(party.ItemGrade),
		})
	} else {
		party = pm.parties[partyID]
		if len(party.Members) >= 5 {
			return
		}
		targetMember.IsMaster = false
		party.Members = append(party.Members, targetMember)
		pm.charToParty[targetID] = partyID

		if pm.charRepo != nil {
			_ = pm.charRepo.AddPartyMember(int(partyID), targetMember.CharID, 0)
		}
		pm.emitWMSLocked("wms_NC_PARTY_JOIN_CMD", map[string]interface{}{
			"party_id":   int(party.ID),
			"char_id":    targetID,
			"loot_type":  int(party.LootingType),
			"item_grade": int(party.ItemGrade),
			"looter_id":  party.LooterID,
		})
	}

	log.Printf("[Party] '%s' joined party %d (Total: %d members)",
		targetMember.CharName, party.ID, len(party.Members))

	// Notificar a todos los miembros con la lista actualizada
	pm.broadcastMemberListLocked(party)
}

// RejectInvite procesa el rechazo de invitación (0x3805 PROTO_NC_PARTY_JOINPROPOSE_REJECT_ACK).
func (pm *PartyManager) RejectInvite(target *network.Client) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	targetID := target.CharacterID
	inviterID, hasInvite := pm.pendingInvites[targetID]
	if !hasInvite {
		return
	}
	delete(pm.pendingInvites, targetID)

	for _, m := range pm.onlineChars {
		if m.CharID == inviterID && m.Client != nil {
			_ = m.Client.SendPacket(protocol.New_PROTO_NC_PARTY_JOIN_ACK("", 0, 4)) // 4: Rejected
			break
		}
	}
}

// LeaveParty procesa la salida voluntaria de un miembro (0x380A PROTO_NC_PARTY_LEAVE_REQ).
func (pm *PartyManager) LeaveParty(client *network.Client) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	charID := client.CharacterID
	partyID, inParty := pm.charToParty[charID]
	if !inParty {
		_ = client.SendPacket(protocol.New_PROTO_NC_PARTY_LEAVE_ACK(client.CharName, 1))
		return
	}

	delete(pm.charToParty, charID)
	party, exists := pm.parties[partyID]
	if !exists {
		return
	}

	if pm.charRepo != nil {
		_ = pm.charRepo.RemovePartyMember(int(partyID), charID)
	}

	var leaver *PartyMember
	newMembers := make([]*PartyMember, 0, len(party.Members)-1)
	for _, m := range party.Members {
		if m.CharID != charID {
			newMembers = append(newMembers, m)
		} else {
			leaver = m
		}
	}
	party.Members = newMembers

	// Confirmación al que se retira
	leaverName := client.CharName
	if leaver != nil {
		leaverName = leaver.CharName
	}
	_ = client.SendPacket(protocol.New_PROTO_NC_PARTY_LEAVE_ACK(leaverName, 0))
	pm.emitWMSLocked("wms_NC_PARTY_LEAVE_CMD", map[string]interface{}{
		"party_id": int(party.ID),
		"char_id":  charID,
	})

	// Si queda 1 o 0 miembros, disolver grupo
	if len(party.Members) <= 1 {
		pm.dissolvePartyLocked(party)
		return
	}

	// Si salió el líder, promover al primero, persistir y notificar CHANGEMASTER_CMD
	if party.MasterID == charID && len(party.Members) > 0 {
		newMaster := party.Members[0]
		newMaster.IsMaster = true
		party.MasterID = newMaster.CharID
		party.MasterName = newMaster.CharName
		if pm.charRepo != nil {
			_ = pm.charRepo.SetPartyMaster(int(partyID), newMaster.CharID)
		}
		cmCmd := protocol.NewPacketWriter(protocol.PROTO_NC_PARTY_CHANGEMASTER_CMD)
		cmCmd.WriteUint16(party.ID)
		cmCmd.WriteUint32(uint32(newMaster.CharID))
		for _, m := range party.Members {
			if m.Client != nil {
				_ = m.Client.SendPacket(cmCmd)
			}
		}
		pm.emitWMSLocked("wms_NC_PARTY_CHANGEMASTER_CMD", map[string]interface{}{
			"party_id":  int(party.ID),
			"master_id": newMaster.CharID,
		})
	}

	pm.broadcastMemberListLocked(party)
}

// KickMember procesa la expulsión de un miembro por parte del líder (0x3814 PROTO_NC_PARTY_KICKOFF_REQ).
func (pm *PartyManager) KickMember(master *network.Client, targetName string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	masterID := master.CharacterID
	partyID, inParty := pm.charToParty[masterID]
	if !inParty {
		return
	}
	party := pm.parties[partyID]
	if party.MasterID != masterID {
		return
	}

	targetKey := strings.ToLower(strings.TrimSpace(targetName))
	var kickedMember *PartyMember
	newMembers := make([]*PartyMember, 0, len(party.Members))
	for _, m := range party.Members {
		if strings.ToLower(m.CharName) == targetKey {
			kickedMember = m
		} else {
			newMembers = append(newMembers, m)
		}
	}

	if kickedMember == nil {
		_ = master.SendPacket(protocol.New_PROTO_NC_PARTY_KICKOFF_ACK(targetName, 1))
		return
	}

	delete(pm.charToParty, kickedMember.CharID)
	party.Members = newMembers

	if pm.charRepo != nil {
		_ = pm.charRepo.RemovePartyMember(int(partyID), kickedMember.CharID)
	}

	if kickedMember.Client != nil {
		_ = kickedMember.Client.SendPacket(protocol.New_PROTO_NC_PARTY_LEAVE_ACK(kickedMember.CharName, 0))
	}
	_ = master.SendPacket(protocol.New_PROTO_NC_PARTY_KICKOFF_ACK(targetName, 0))
	pm.emitWMSLocked("wms_NC_PARTY_KICKOFF_CMD", map[string]interface{}{
		"party_id": int(party.ID),
		"char_id":  kickedMember.CharID,
	})

	if len(party.Members) <= 1 {
		pm.dissolvePartyLocked(party)
		return
	}

	pm.broadcastMemberListLocked(party)
}

// ChangeMaster transfiere el liderazgo a otro miembro (0x3828 PROTO_NC_PARTY_CHANGEMASTER_REQ).
func (pm *PartyManager) ChangeMaster(master *network.Client, newMasterName string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	masterID := master.CharacterID
	partyID, inParty := pm.charToParty[masterID]
	if !inParty {
		return
	}
	party := pm.parties[partyID]
	if party.MasterID != masterID {
		return
	}

	targetKey := strings.ToLower(strings.TrimSpace(newMasterName))
	var newMaster *PartyMember
	for _, m := range party.Members {
		if strings.ToLower(m.CharName) == targetKey {
			newMaster = m
			break
		}
	}

	if newMaster == nil {
		_ = master.SendPacket(protocol.New_PROTO_NC_PARTY_CHANGEMASTER_ACK(newMasterName, 1))
		return
	}

	for _, m := range party.Members {
		m.IsMaster = (m.CharID == newMaster.CharID)
	}
	party.MasterID = newMaster.CharID
	party.MasterName = newMaster.CharName
	// Mover al nuevo líder al índice 0
	reordered := make([]*PartyMember, 0, len(party.Members))
	reordered = append(reordered, newMaster)
	for _, m := range party.Members {
		if m.CharID != newMaster.CharID {
			reordered = append(reordered, m)
		}
	}
	party.Members = reordered

	if pm.charRepo != nil {
		_ = pm.charRepo.SetPartyMaster(int(partyID), newMaster.CharID)
	}

	_ = master.SendPacket(protocol.New_PROTO_NC_PARTY_CHANGEMASTER_ACK(newMaster.CharName, 0))
	pm.emitWMSLocked("wms_NC_PARTY_CHANGEMASTER_CMD", map[string]interface{}{
		"party_id":  int(party.ID),
		"master_id": newMaster.CharID,
	})
	pm.broadcastMemberListLocked(party)
}

// SetLooting actualiza la regla de distribución de botín (0x384B PROTO_NC_PARTY_ITEM_LOOTING_SET).
func (pm *PartyManager) SetLooting(master *network.Client, lootType, itemGrade byte) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	masterID := master.CharacterID
	partyID, inParty := pm.charToParty[masterID]
	if !inParty {
		return
	}
	party := pm.parties[partyID]
	if party.MasterID != masterID {
		return
	}

	party.LootingType = lootType
	party.ItemGrade = itemGrade

	if pm.charRepo != nil {
		flags := (int(lootType) << 8) | int(itemGrade)
		_ = pm.charRepo.SetPartyFlags(int(partyID), flags)
	}

	cmd := protocol.New_PROTO_NC_PARTY_ITEM_LOOTING_CMD(lootType, itemGrade)
	for _, m := range party.Members {
		if m.Client != nil {
			_ = m.Client.SendPacket(cmd)
		}
	}
	pm.emitWMSLocked("wms_NC_PARTY_ITEM_LOOTING_ZONE_CMD", map[string]interface{}{
		"party_id":   int(party.ID),
		"loot_type":  int(lootType),
		"item_grade": int(itemGrade),
	})
}

// SetLooter asigna al recolector oficial del grupo (0x385A PROTO_NC_PARTY_SET_LOOTER_REQ).
func (pm *PartyManager) SetLooter(master *network.Client, looterName string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	masterID := master.CharacterID
	partyID, inParty := pm.charToParty[masterID]
	if !inParty {
		_ = master.SendPacket(protocol.New_PROTO_NC_PARTY_SET_LOOTER_ACK(looterName, 1))
		return
	}
	party := pm.parties[partyID]
	if party.MasterID != masterID {
		_ = master.SendPacket(protocol.New_PROTO_NC_PARTY_SET_LOOTER_ACK(looterName, 2))
		return
	}

	targetKey := strings.ToLower(strings.TrimSpace(looterName))
	var targetMember *PartyMember
	for _, m := range party.Members {
		if strings.ToLower(m.CharName) == targetKey {
			targetMember = m
			break
		}
	}

	if targetMember == nil {
		_ = master.SendPacket(protocol.New_PROTO_NC_PARTY_SET_LOOTER_ACK(looterName, 3))
		return
	}

	party.LooterName = targetMember.CharName
	party.LooterID = targetMember.CharID

	_ = master.SendPacket(protocol.New_PROTO_NC_PARTY_SET_LOOTER_ACK(targetMember.CharName, 0))

	broadCmd := protocol.New_PROTO_NC_PARTY_SET_LOOTER_BROAD_CMD(party.MasterName, targetMember.CharName)
	for _, m := range party.Members {
		if m.Client != nil {
			_ = m.Client.SendPacket(broadCmd)
		}
	}
	pm.emitWMSLocked("wms_NC_PARTY_ZONE_SET_LOOTER_CMD", map[string]interface{}{
		"party_id":  int(party.ID),
		"looter_id": targetMember.CharID,
	})
}

// AddFinderAd publica un anuncio en el buscador de grupos (0x3850).
func (pm *PartyManager) AddFinderAd(client *network.Client, purpose string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	charID := client.CharacterID
	partyID, inParty := pm.charToParty[charID]
	if !inParty {
		return
	}
	party := pm.parties[partyID]
	if party.MasterID != charID {
		return
	}

	level := byte(1)
	for _, m := range party.Members {
		if m.CharID == charID {
			level = m.Level
			break
		}
	}

	pm.finderAds[partyID] = &PartyFinderAd{
		MasterName: party.MasterName,
		PartyID:    partyID,
		Level:      level,
		Purpose:    purpose,
	}

	resp := protocol.NewPacketWriter(protocol.PROTO_NC_PARTY_FINDER_ADD_ACK)
	resp.WriteUint16(0) // Error: 0 (Success)
	_ = client.SendPacket(resp)
}

// DeleteFinderAd elimina el anuncio del buscador de grupos (0x3852).
func (pm *PartyManager) DeleteFinderAd(client *network.Client) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	charID := client.CharacterID
	partyID, inParty := pm.charToParty[charID]
	if inParty {
		delete(pm.finderAds, partyID)
	}

	resp := protocol.NewPacketWriter(protocol.PROTO_NC_PARTY_FINDER_DELETE_ACK)
	resp.WriteUint16(0) // Error: 0 (Success)
	_ = client.SendPacket(resp)
}

// ListFinderAds despacha todos los anuncios activos del buscador de grupos (0x3854).
func (pm *PartyManager) ListFinderAds(client *network.Client) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	entries := make([]protocol.PartyFinderEntry, 0, len(pm.finderAds))
	for _, ad := range pm.finderAds {
		entries = append(entries, protocol.PartyFinderEntry{
			MasterName: ad.MasterName,
			Purpose:    ad.Purpose,
		})
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_PARTY_FINDER_LIST_ACK(entries))
}

// SendMemberListToClient envía PROTO_NC_PARTY_MEMBER_LIST_CMD (0x3809) al jugador cuando termina de entrar
// al mapa (0x581B), asegurando que recupere la UI de su party tras reconectarse.
func (pm *PartyManager) SendMemberListToClient(client *network.Client) {
	if client == nil || client.CharacterID <= 0 {
		return
	}
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	partyID, inParty := pm.charToParty[client.CharacterID]
	if !inParty {
		return
	}
	party, exists := pm.parties[partyID]
	if !exists || party == nil {
		return
	}

	memberInfos := make([]protocol.PartyMemberInfo, 0, len(party.Members))
	for _, m := range party.Members {
		status := byte(0)
		if m.Client != nil {
			status = 1
		}
		memberInfos = append(memberInfos, protocol.PartyMemberInfo{
			MemberName:   m.CharName,
			MemberStatus: status,
			CharClass:    m.Class,
		})
	}
	_ = client.SendPacket(protocol.New_PROTO_NC_PARTY_MEMBER_LIST_CMD(memberInfos))
}

func (pm *PartyManager) broadcastMemberListLocked(party *Party) {
	memberInfos := make([]protocol.PartyMemberInfo, 0, len(party.Members))
	for _, m := range party.Members {
		// En PROTO_NC_PARTY_MEMBER_LIST_CMD (0x3809): memberstatus = 1 (Online), 0 (Offline).
		// El líder de la party es siempre el índice 0 (party.Members[0]).
		status := byte(0)
		if m.Client != nil {
			status = 1
		}
		memberInfos = append(memberInfos, protocol.PartyMemberInfo{
			MemberName:   m.CharName,
			MemberStatus: status,
			CharClass:    m.Class,
		})
	}

	cmd := protocol.New_PROTO_NC_PARTY_MEMBER_LIST_CMD(memberInfos)
	for _, m := range party.Members {
		if m.Client != nil {
			_ = m.Client.SendPacket(cmd)
		}
	}
}

// ExtractPartyForRaid convierte una Party existente en el grupo 0 de una nueva Raid,
// limpiando su registro de Party (sin enviar DISMISS de error al cliente) y devolviendo sus miembros y configuración de loot.
func (pm *PartyManager) ExtractPartyForRaid(leaderCharID int) ([]*PartyMember, byte, byte, bool) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	partyID, inParty := pm.charToParty[leaderCharID]
	if !inParty {
		return nil, 0, 0, false
	}
	party, exists := pm.parties[partyID]
	if !exists || party == nil || party.MasterID != leaderCharID {
		return nil, 0, 0, false
	}
	members := make([]*PartyMember, len(party.Members))
	copy(members, party.Members)
	lootType := party.LootingType
	itemGrade := party.ItemGrade

	if pm.charRepo != nil {
		_ = pm.charRepo.DeleteParty(int(party.ID))
	}
	for _, m := range party.Members {
		delete(pm.charToParty, m.CharID)
	}
	delete(pm.parties, party.ID)
	delete(pm.finderAds, party.ID)
	pm.emitWMSLocked("wms_NC_PARTY_DISMISS_CMD", map[string]interface{}{
		"party_id": int(party.ID),
	})
	return members, lootType, itemGrade, true
}

func (pm *PartyManager) dissolvePartyLocked(party *Party) {
	if pm.charRepo != nil {
		_ = pm.charRepo.DeleteParty(int(party.ID))
	}

	dismissCmd := protocol.New_PROTO_NC_PARTY_DISMISS_CMD(party.ID)
	for _, m := range party.Members {
		delete(pm.charToParty, m.CharID)
		if m.Client != nil {
			_ = m.Client.SendPacket(dismissCmd)
		}
	}
	delete(pm.parties, party.ID)
	delete(pm.finderAds, party.ID)
	pm.emitWMSLocked("wms_NC_PARTY_DISMISS_CMD", map[string]interface{}{
		"party_id": int(party.ID),
	})
	log.Printf("[Party] Party %d dissolved", party.ID)
}
