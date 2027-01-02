package world

import (
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// GuildOnlinePlayer representa la sesión activa de un jugador para difusión en tiempo real.
type GuildOnlinePlayer struct {
	CharID   int
	CharName string
	Client   *network.Client
}

// GuildPendingInvite almacena una invitación de gremio pendiente de confirmación.
type GuildPendingInvite struct {
	GuildID         int
	GuildName       string
	InviterCharID   int
	InviterCharName string
	ExpiresAt       time.Time
}

// ActiveGuildWar modela una guerra activa entre dos gremios (CGuildWar en WorldManager.exe).
type ActiveGuildWar struct {
	GuildAID   int
	GuildAName string
	GuildBID   int
	GuildBName string
	ScoreA     uint32
	ScoreB     uint32
	StartedAt  time.Time
	ExpiresAt  time.Time
}

// AcademyRewardMoneyInput representa una entrada de PROTO_NC_GUILD_ACADEMY_SET_REWARD_MONEY_REQ.
type AcademyRewardMoneyInput struct {
	Level int16
	Money int64
}

// AcademyRewardItemInput representa una entrada de PROTO_NC_GUILD_ACADEMY_SET_REWARD_ITEM_REQ.
type AcademyRewardItemInput struct {
	Level  int16
	ItemID int
	Count  int64
}

// GuildManager administra la lógica de negocios y la difusión de eventos de Gremios y Academia.
type GuildManager struct {
	mu                 sync.RWMutex
	charRepo           database.CharacterRepository
	shnCat             *GuildSHNCatalog
	zoneNotifier       func(symbol string, payload map[string]interface{})
	gameLogHook        func(logType, actorCharID, targetCharID, guildID, int1 int)
	onlinePlayers      map[int]*GuildOnlinePlayer    // CharID -> Session
	onlineByName       map[string]*GuildOnlinePlayer // lowercase(CharName) -> Session
	pendingInvites     map[int]*GuildPendingInvite   // TargetCharID -> Invite
	pendingAcadPromote map[int]*GuildPendingInvite   // StudentCharID -> Promotion Invite
	activeWars         map[int]*ActiveGuildWar       // GuildID -> ActiveGuildWar
	tournamentJoined   map[int]int                   // GuildID -> GTNo
}

// NewGuildManager inicializa el administrador de Gremios y Academia.
func NewGuildManager(repo database.CharacterRepository) *GuildManager {
	return &GuildManager{
		charRepo:           repo,
		onlinePlayers:      make(map[int]*GuildOnlinePlayer),
		onlineByName:       make(map[string]*GuildOnlinePlayer),
		pendingInvites:     make(map[int]*GuildPendingInvite),
		pendingAcadPromote: make(map[int]*GuildPendingInvite),
		activeWars:         make(map[int]*ActiveGuildWar),
		tournamentJoined:   make(map[int]int),
	}
}

// SetSHNCatalog inyecta el catálogo de 9 tablas SHN de Gremio/Academia/Torneo.
func (gm *GuildManager) SetSHNCatalog(cat *GuildSHNCatalog) {
	gm.mu.Lock()
	defer gm.mu.Unlock()
	gm.shnCat = cat
}

// SetGameLogHook vincula la auditoría GameLog Tipo A (eventos de gremio).
func (gm *GuildManager) SetGameLogHook(fn func(logType, actorCharID, targetCharID, guildID, int1 int)) {
	gm.mu.Lock()
	defer gm.mu.Unlock()
	gm.gameLogHook = fn
}

// SetZoneNotifier vincula el emisor S2S World -> Zone (BroadcastToZones).
func (gm *GuildManager) SetZoneNotifier(fn func(symbol string, payload map[string]interface{})) {
	gm.mu.Lock()
	defer gm.mu.Unlock()
	gm.zoneNotifier = fn
}

func (gm *GuildManager) notifyZones(symbol string, payload map[string]interface{}) {
	gm.mu.RLock()
	fn := gm.zoneNotifier
	gm.mu.RUnlock()
	if fn != nil {
		fn(symbol, payload)
	}
}

// SyncRenameCache difunde a los miembros conectados del gremio un cambio de nombre recibido desde ZoneService.
func (gm *GuildManager) SyncRenameCache(guildID int, newName string) {
	if guildID <= 0 || strings.TrimSpace(newName) == "" {
		return
	}
	pkt := protocol.New_PROTO_NC_GUILD_NAME_ACK(uint32(guildID), newName, 0, 0)
	gm.BroadcastToGuild(guildID, pkt, 0)
}

// SyncRetypeCache actualiza/notifica a miembros conectados cuando ZoneService cambia el tipo de gremio.
func (gm *GuildManager) SyncRetypeCache(guildID int, newType byte) {
	if guildID <= 0 || gm.charRepo == nil {
		return
	}
	g, err := gm.charRepo.GetGuild(guildID)
	if err == nil && g != nil {
		_ = newType
		gm.BroadcastToGuild(guildID, protocol.New_PROTO_NC_GUILD_NAME_ACK(uint32(guildID), g.Name, 0, 0), 0)
	}
}

// RegisterOnline registra la sesión de un jugador y notifica su conexión al gremio si corresponde.
func (gm *GuildManager) RegisterOnline(client *network.Client, charID int, charName string) {
	gm.mu.Lock()
	player := &GuildOnlinePlayer{
		CharID:   charID,
		CharName: charName,
		Client:   client,
	}
	gm.onlinePlayers[charID] = player
	gm.onlineByName[strings.ToLower(strings.TrimSpace(charName))] = player
	gm.mu.Unlock()

	// Avisar al gremio o academia que el miembro inició sesión
	guild, _, err := gm.charRepo.GetGuildByCharID(charID)
	if err == nil && guild != nil {
		gm.BroadcastToGuild(guild.ID, protocol.New_PROTO_NC_GUILD_MEMBER_LOGON_CMD(charName), charID)
	} else if acad, _, aErr := gm.charRepo.GetAcademyByCharID(charID); aErr == nil && acad != nil {
		pkt := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_LOGON_CMD)
		pkt.WriteString(charName, 20)
		gm.BroadcastToAcademy(acad.GuildID, pkt, charID)
	}
}

// UnregisterOnline remueve la sesión activa y notifica desconexión a sus compañeros de gremio o academia.
func (gm *GuildManager) UnregisterOnline(charID int) {
	gm.mu.Lock()
	player, ok := gm.onlinePlayers[charID]
	if ok {
		delete(gm.onlinePlayers, charID)
		delete(gm.onlineByName, strings.ToLower(strings.TrimSpace(player.CharName)))
		delete(gm.pendingInvites, charID)
		delete(gm.pendingAcadPromote, charID)
	}
	gm.mu.Unlock()

	if player != nil {
		guild, _, err := gm.charRepo.GetGuildByCharID(charID)
		if err == nil && guild != nil {
			gm.BroadcastToGuild(guild.ID, protocol.New_PROTO_NC_GUILD_MEMBER_LOGOFF_CMD(player.CharName), charID)
		} else if acad, _, aErr := gm.charRepo.GetAcademyByCharID(charID); aErr == nil && acad != nil {
			pkt := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_LOGOFF_CMD)
			pkt.WriteString(player.CharName, 20)
			gm.BroadcastToAcademy(acad.GuildID, pkt, charID)
		}
	}
}

// BroadcastToGuild envía un paquete a todos los miembros online de un gremio (excluyendo opcionalmente a un CharID).
func (gm *GuildManager) BroadcastToGuild(guildID int, packet *protocol.PacketWriter, excludeCharID int) {
	members, err := gm.charRepo.GetGuildMembers(guildID)
	if err != nil {
		return
	}

	gm.mu.RLock()
	defer gm.mu.RUnlock()

	for _, m := range members {
		if m.CharID == excludeCharID {
			continue
		}
		if p, ok := gm.onlinePlayers[m.CharID]; ok && p.Client != nil {
			_ = p.Client.SendPacket(packet)
		}
	}
}

// BroadcastToAcademy envía un paquete a todos los alumnos online de una academia.
func (gm *GuildManager) BroadcastToAcademy(guildID int, packet *protocol.PacketWriter, excludeCharID int) {
	students, err := gm.charRepo.GetAcademyMembers(guildID)
	if err != nil {
		return
	}

	gm.mu.RLock()
	defer gm.mu.RUnlock()

	for _, s := range students {
		if s.CharID == excludeCharID {
			continue
		}
		if p, ok := gm.onlinePlayers[s.CharID]; ok && p.Client != nil {
			_ = p.Client.SendPacket(packet)
		}
	}
}

// ============================================================================
// HANDLERS OFICIALES DE GREMIO (DEPARTAMENTO 29)
// ============================================================================

// HandleGuildList devuelve la lista oficial de gremios activos (PROTO_NC_GUILD_LIST_ACK 0x7404).
func (gm *GuildManager) HandleGuildList(client *network.Client, partMask byte) {
	guilds, err := gm.charRepo.GetAllGuilds()
	if err != nil {
		log.Printf("[Guild] Error loading guild list: %v", err)
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_LIST_ACK(1, partMask, 0, 0, nil))
		return
	}

	var entries []protocol.GuildListItemEntry
	for _, g := range guilds {
		entries = append(entries, protocol.GuildListItemEntry{
			GuildNo:      g.GuildID,
			GuildName:    g.GuildName,
			MasterCharID: g.MasterCharName,
			Type:         g.Type,
			Grade:        g.Grade,
			MemberCnt:    g.MemberCount,
			MaxMembers:   g.MaxMembers,
		})
	}

	resp := protocol.New_PROTO_NC_GUILD_LIST_ACK(0, partMask, uint16(len(entries)), uint16(len(entries)), entries)
	_ = client.SendPacket(resp)
}

// HandleGuildMake crea un nuevo gremio e inicializa al creador como Maestro (PROTO_NC_GUILD_MAKE_ACK 0x7406).
func (gm *GuildManager) HandleGuildMake(client *network.Client, name, password string, guildType byte) {
	charID := client.CharacterID
	if charID <= 0 {
		return
	}

	cleanName := strings.TrimSpace(name)
	if len(cleanName) < 2 || len(cleanName) > 16 {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MAKE_ACK(0x1a28, 0, cleanName, guildType, time.Now())) // WorldManager.exe: bad guild name
		return
	}

	if gm.charRepo != nil {
		if existing, _, _ := gm.charRepo.GetGuildByCharID(charID); existing != nil {
			_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MAKE_ACK(0x0cc5, uint32(existing.ID), cleanName, guildType, time.Now())) // already in guild
			return
		}
		if acad, _, _ := gm.charRepo.GetAcademyByCharID(charID); acad != nil {
			_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MAKE_ACK(0x0cc8, 0, cleanName, guildType, time.Now())) // currently in academy
			return
		}
		if ch, err := gm.charRepo.GetCharacterByID(charID); err == nil && ch != nil && ch.Level < 20 {
			_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MAKE_ACK(0x0cc2, 0, cleanName, guildType, time.Now())) // level < 20 (0x14)
			return
		}
	}

	guildID, err := gm.charRepo.CreateGuild(charID, cleanName, password, guildType)
	if err != nil {
		log.Printf("[Guild] Failed to create guild '%s' by char %d: %v", cleanName, charID, err)
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MAKE_ACK(1, 0, cleanName, guildType, time.Now()))
		return
	}
	gm.mu.RLock()
	glHook := gm.gameLogHook
	gm.mu.RUnlock()
	if glHook != nil {
		glHook(1, charID, 0, guildID, int(guildType))
	}

	now := time.Now()
	log.Printf("[Guild] Guild '%s' (ID: %d) successfully created by char %d", cleanName, guildID, charID)
	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MAKE_ACK(0, uint32(guildID), cleanName, guildType, now))

	// Enviar información detallada del gremio recién creado
	gm.HandleMyGuildInfo(client)
}

// HandleMyGuildInfo despacha los datos completos del gremio del jugador (PROTO_NC_GUILD_MY_GUILD_INFO_ACK 0x7419).
func (gm *GuildManager) HandleMyGuildInfo(client *network.Client) {
	charID := client.CharacterID
	if charID <= 0 {
		return
	}

	guild, _, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil || guild.DismissStatus != 0 {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MY_GUILD_INFO_ACK(1, nil))
		return
	}

	members, _ := gm.charRepo.GetGuildMembers(guild.ID)
	maxMbr := guild.MaxMembers
	if gm.shnCat != nil {
		if shnMax := gm.shnCat.MaxMembersForGrade(guild.Grade); shnMax > 0 && maxMbr == 0 {
			maxMbr = shnMax
		}
	}
	var warStatus byte
	var warEnemyName string
	var warEnemyGrade byte
	if guild.WarEnemy > 0 {
		warStatus = 1
		if eg, eErr := gm.charRepo.GetGuild(guild.WarEnemy); eErr == nil && eg != nil {
			warEnemyName = eg.Name
			warEnemyGrade = eg.Grade
		}
	}
	details := &protocol.GuildClientDetails{
		No:             uint32(guild.ID),
		Name:           guild.Name,
		Money:          guild.Money,
		Type:           guild.Type,
		Grade:          guild.Grade,
		Fame:           guild.Fame,
		StoneLevel:     guild.StoneLevel,
		Exp:            guild.Exp,
		CreateDate:     guild.CreateDate,
		NumMembers:     uint16(len(members)),
		MaxMembers:     maxMbr,
		WarStatus:      warStatus,
		WarRequestDate: guild.WarRequestDate,
		WarStartDate:   guild.WarStartDate,
		WarEndDate:     guild.WarEndDate,
		WarEnemy:       uint32(guild.WarEnemy),
		WarEnemyName:   warEnemyName,
		WarEnemyGrade:  warEnemyGrade,
		WarWinCount:    uint32(guild.WarWinCount),
		WarLoseCount:   uint32(guild.WarLoseCount),
		WarDrawCount:   uint32(guild.WarDrawCount),
		DismissStatus:  guild.DismissStatus,
		DismissDate:    guild.DismissDate,
		Intro:          guild.Intro,
		NotifyDate:     guild.NotifyDate,
		NotifyCharID:   guild.NotifyCharID,
		Notify:         guild.Notify,
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MY_GUILD_INFO_ACK(0, details))
}

// HandleMemberList envía la lista de todos los miembros del gremio (PROTO_NC_GUILD_MEMBER_LIST_ACK 0x741B).
func (gm *GuildManager) HandleMemberList(client *network.Client) {
	charID := client.CharacterID
	if charID <= 0 {
		return
	}

	guild, _, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_LIST_ACK(0, 0, 0, nil))
		return
	}

	members, err := gm.charRepo.GetGuildMembers(guild.ID)
	if err != nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_LIST_ACK(0, 0, 0, nil))
		return
	}

	gm.mu.RLock()
	var entries []protocol.GuildMemberClientEntry
	for _, m := range members {
		_, isOnline := gm.onlinePlayers[m.CharID]
		entries = append(entries, protocol.GuildMemberClientEntry{
			Name:      m.CharName,
			Grade:     m.Grade,
			Flags:     uint32(m.Flags),
			ExpRatio:  uint16(m.ExpRatio),
			Intro:     m.Intro,
			LogonTime: m.LastLogin,
			IsOnline:  isOnline,
			ClassID:   m.Class,
			Level:     m.Level,
			IsParty:   0,
			Map:       m.Map,
		})
	}
	gm.mu.RUnlock()

	cnt := uint16(len(entries))
	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_LIST_ACK(cnt, 0, cnt, entries))
}

// HandleInvite procesa la invitación de un jugador a unirse al gremio (OpCodes 0x7409 / 0x740B).
func (gm *GuildManager) HandleInvite(client *network.Client, targetName string) {
	charID := client.CharacterID
	guild, myMember, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil || myMember == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_INVITE_ACK(targetName, 1))
		return
	}

	// Solo Maestro (0) o SubMaestro (1) pueden invitar
	if myMember.Grade > 1 {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_INVITE_ACK(targetName, 1))
		return
	}

	targetKey := strings.ToLower(strings.TrimSpace(targetName))
	gm.mu.Lock()
	targetPlayer, isOnline := gm.onlineByName[targetKey]
	if !isOnline || targetPlayer == nil {
		gm.mu.Unlock()
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_INVITE_ACK(targetName, 1))
		return
	}

	// Registrar invitación pendiente (expira en 30 segundos)
	gm.pendingInvites[targetPlayer.CharID] = &GuildPendingInvite{
		GuildID:         guild.ID,
		GuildName:       guild.Name,
		InviterCharID:   charID,
		InviterCharName: myMember.CharName,
		ExpiresAt:       time.Now().Add(30 * time.Second),
	}
	gm.mu.Unlock()

	// Enviar solicitud emergente al jugador invitado
	_ = targetPlayer.Client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_JOIN_REQ(guild.Name, myMember.CharName))
	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_INVITE_ACK(targetName, 0))
}

// HandleJoinAck procesa la respuesta del jugador a la invitación de gremio (OpCode 0x740C).
func (gm *GuildManager) HandleJoinAck(client *network.Client, guildName string, joinAck byte) {
	charID := client.CharacterID
	gm.mu.Lock()
	invite, ok := gm.pendingInvites[charID]
	delete(gm.pendingInvites, charID)
	gm.mu.Unlock()

	if !ok || invite == nil || time.Now().After(invite.ExpiresAt) {
		return
	}

	if joinAck != 1 {
		log.Printf("[Guild] Target char %d rejected invitation to guild '%s'", charID, guildName)
		return
	}

	// Validar que no pertenezca ya a un gremio/academia y que el gremio no exceda MaxOfMember (GuildGradeData.shn)
	if existing, _, _ := gm.charRepo.GetGuildByCharID(charID); existing != nil {
		return
	}
	if acad, _, _ := gm.charRepo.GetAcademyByCharID(charID); acad != nil {
		return
	}
	if g, gErr := gm.charRepo.GetGuild(invite.GuildID); gErr == nil && g != nil {
		maxMbr := g.MaxMembers
		if gm.shnCat != nil {
			if shnMax := gm.shnCat.MaxMembersForGrade(g.Grade); shnMax > 0 {
				maxMbr = shnMax
			}
		}
		if curMbrs, mErr := gm.charRepo.GetGuildMembers(invite.GuildID); mErr == nil && maxMbr > 0 && len(curMbrs) >= int(maxMbr) {
			return
		}
	}

	// Agregar a tGuildMember (Grade 4 = Newbie)
	err := gm.charRepo.AddGuildMember(invite.GuildID, charID, 4)
	if err != nil {
		log.Printf("[Guild] Error joining guild: %v", err)
		return
	}
	gm.notifyZones("wms_NC_GUILD_ZONE_MEMBER_JOIN_CMD", map[string]interface{}{
		"guild_id": invite.GuildID,
		"char_id":  charID,
	})

	// Cargar datos del personaje para difusión
	ch, err := gm.charRepo.GetCharacterByID(charID)
	if err != nil || ch == nil {
		return
	}

	memberEntry := protocol.GuildMemberClientEntry{
		Name:      ch.Name,
		Grade:     4,
		Flags:     0,
		ExpRatio:  0,
		Intro:     "",
		LogonTime: time.Now(),
		IsOnline:  true,
		ClassID:   ch.Job,
		Level:     ch.Level,
		IsParty:   0,
		Map:       strconv.Itoa(int(ch.Map)),
	}

	// Anunciar a todo el gremio la incorporación del nuevo miembro
	gm.BroadcastToGuild(invite.GuildID, protocol.New_PROTO_NC_GUILD_MEMBER_JOIN_CMD(memberEntry), 0)

	// Actualizar al nuevo miembro
	gm.HandleMyGuildInfo(client)
	gm.HandleMemberList(client)
}

// HandleLeave procesa la salida voluntaria de un miembro del gremio (OpCode 0x741C).
func (gm *GuildManager) HandleLeave(client *network.Client) {
	charID := client.CharacterID
	guild, member, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil || member == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_LEAVE_ACK(1))
		return
	}

	// El maestro no puede abandonar sin transferir o disolver
	if member.Grade == 0 {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_LEAVE_ACK(1))
		return
	}

	err = gm.charRepo.RemoveGuildMember(guild.ID, charID)
	if err != nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_LEAVE_ACK(1))
		return
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_LEAVE_ACK(0))
	gm.BroadcastToGuild(guild.ID, protocol.New_PROTO_NC_GUILD_MEMBER_LEAVE_CMD(member.CharName), charID)
	gm.notifyZones("wms_NC_GUILD_ZONE_MEMBER_LEAVE_CMD", map[string]interface{}{
		"guild_id": guild.ID,
		"char_id":  charID,
	})
}

// HandleVanish expulsa a un miembro del gremio (OpCode 0x740E).
func (gm *GuildManager) HandleVanish(client *network.Client, targetName string) {
	charID := client.CharacterID
	guild, myMember, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil || myMember == nil || myMember.Grade > 1 {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_VANISH_ACK(targetName, 1))
		return
	}

	targetCh, err := gm.charRepo.GetCharacterByName(targetName)
	if err != nil || targetCh == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_VANISH_ACK(targetName, 1))
		return
	}

	err = gm.charRepo.RemoveGuildMember(guild.ID, targetCh.ID)
	if err != nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_VANISH_ACK(targetName, 1))
		return
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_VANISH_ACK(targetName, 0))
	gm.BroadcastToGuild(guild.ID, protocol.New_PROTO_NC_GUILD_MEMBER_VANISH_CMD(targetName), 0)
}

// HandleGrade cambia el rango de un miembro (OpCode 0x7416).
func (gm *GuildManager) HandleGrade(client *network.Client, targetName string, newGrade byte) {
	charID := client.CharacterID
	guild, myMember, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil || myMember == nil || myMember.Grade != 0 {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_GRADE_ACK(targetName, newGrade, 1))
		return
	}

	targetCh, err := gm.charRepo.GetCharacterByName(targetName)
	if err != nil || targetCh == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_GRADE_ACK(targetName, newGrade, 1))
		return
	}

	// Validar límite por rango (GuildGradeData.shn:MaxOfGradeMember)
	if gm.shnCat != nil && newGrade > 0 {
		if maxForGrade := gm.shnCat.MaxOfGradeMember(guild.Grade, newGrade); maxForGrade > 0 {
			if mbrs, mErr := gm.charRepo.GetGuildMembers(guild.ID); mErr == nil {
				curCount := 0
				for _, m := range mbrs {
					if m.Grade == newGrade && m.CharID != targetCh.ID {
						curCount++
					}
				}
				if curCount >= int(maxForGrade) {
					_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_GRADE_ACK(targetName, newGrade, 1))
					return
				}
			}
		}
	}

	// Transferencia de Maestro: si newGrade == 0, degradar al maestro actual a rango 1
	if newGrade == 0 && targetCh.ID != charID {
		_ = gm.charRepo.SetGuildMemberGrade(guild.ID, charID, 1)
		gm.BroadcastToGuild(guild.ID, protocol.New_PROTO_NC_GUILD_MEMBER_GRADE_CMD(myMember.CharName, 1), 0)
	}

	err = gm.charRepo.SetGuildMemberGrade(guild.ID, targetCh.ID, newGrade)
	if err != nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_GRADE_ACK(targetName, newGrade, 1))
		return
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_MEMBER_GRADE_ACK(targetName, newGrade, 0))
	gm.BroadcastToGuild(guild.ID, protocol.New_PROTO_NC_GUILD_MEMBER_GRADE_CMD(targetName, newGrade), 0)
}

// HandleNotify actualiza el mensaje de anuncio del gremio (OpCode 0x7410).
func (gm *GuildManager) HandleNotify(client *network.Client, notify string) {
	charID := client.CharacterID
	guild, myMember, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil || myMember == nil || myMember.Grade > 1 {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_NOTIFY_ACK(1))
		return
	}

	err = gm.charRepo.SetGuildNotify(guild.ID, myMember.CharName, notify)
	if err != nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_NOTIFY_ACK(1))
		return
	}

	now := time.Now()
	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_NOTIFY_ACK(0))
	gm.BroadcastToGuild(guild.ID, protocol.New_PROTO_NC_GUILD_NOTIFY_CMD(now, myMember.CharName, notify), 0)
}

// HandleDismiss disuelve el gremio por orden de su Maestro (OpCode 0x7407).
func (gm *GuildManager) HandleDismiss(client *network.Client) {
	charID := client.CharacterID
	guild, myMember, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil || myMember == nil || myMember.Grade != 0 {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_DISMISS_ACK(1))
		return
	}

	if err := gm.charRepo.SetGuildDismiss(guild.ID, 1); err != nil {
		_ = gm.charRepo.DismissGuild(guild.ID)
	}

	now := time.Now()
	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_DISMISS_ACK(0))
	gm.BroadcastToGuild(guild.ID, protocol.New_PROTO_NC_GUILD_DISMISS_CMD(guild.Name, 1, now), 0)
}

// HandleGuildIntroReq actualiza la descripción general del gremio vía p_Guild_SetIntro.
func (gm *GuildManager) HandleGuildIntroReq(client *network.Client, intro string) {
	if gm.charRepo == nil || client.CharacterID <= 0 {
		return
	}
	g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
	if err != nil || g == nil || m == nil || m.Grade > 1 {
		return
	}
	_ = gm.charRepo.SetGuildIntro(g.ID, intro)
}

// HandleChat transmite un mensaje por el canal oficial de chat del gremio (OpCode 0x7473).
func (gm *GuildManager) HandleChat(client *network.Client, msg string) {
	charID := client.CharacterID
	guild, member, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil || member == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_CHAT_ACK(1))
		return
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_CHAT_ACK(0))
	packet := protocol.New_PROTO_NC_GUILD_CHAT_CMD(uint32(guild.ID), member.CharName, msg)
	gm.BroadcastToGuild(guild.ID, packet, 0)
}

// ============================================================================
// HANDLERS OFICIALES DE ACADEMIA DE GREMIO (DEPARTAMENTO 38)
// ============================================================================

// HandleAcademyList retorna el directorio público de academias (OpCode 0x980B).
func (gm *GuildManager) HandleAcademyList(client *network.Client, partMask byte) {
	guilds, err := gm.charRepo.GetAllGuilds()
	if err != nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_LIST_ACK(1, partMask, 0, 0, nil))
		return
	}

	var entries []protocol.AcademyListItemEntry
	for _, g := range guilds {
		students, _ := gm.charRepo.GetAcademyMembers(int(g.GuildID))
		entries = append(entries, protocol.AcademyListItemEntry{
			GuildName:           g.GuildName,
			GuildMasterName:     g.MasterCharName,
			NumOfGuildMembers:   g.MemberCount,
			NumOfAcademyMembers: uint16(len(students)),
			NumOfGraduate:       0,
		})
	}

	cnt := uint32(len(entries))
	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_LIST_ACK(0, partMask, cnt, cnt, entries))
}

// HandleAcademyMyInfo envía la información detallada de la academia del gremio (OpCode 0x9807).
func (gm *GuildManager) HandleAcademyMyInfo(client *network.Client) {
	charID := client.CharacterID
	guild, _, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MY_GUILD_ACADEMY_INFO_ACK(1, nil))
		return
	}

	academy, err := gm.charRepo.GetGuildAcademy(guild.ID)
	if err != nil || academy == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MY_GUILD_ACADEMY_INFO_ACK(1, nil))
		return
	}

	students, _ := gm.charRepo.GetAcademyMembers(guild.ID)
	details := &protocol.AcademyClientDetails{
		AcademyMasterName: academy.MasterCharName,
		NumAcademyMembers: uint16(len(students)),
		MaxAcademyMembers: academy.MaxMember,
		AcademyPoint:      academy.Point,
		AcademyRank:       1,
		BuffUntilTime:     int32(academy.BuffEndTime.Unix()),
		Intro:             academy.Intro,
		NotifyDate:        academy.NotifyDate,
		NotifyCharID:      academy.NotifyCharID,
		Notify:            academy.Notify,
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MY_GUILD_ACADEMY_INFO_ACK(0, details))
}

// HandleAcademyMemberList envía los aprendices inscritos en la academia (OpCode 0x980D).
func (gm *GuildManager) HandleAcademyMemberList(client *network.Client) {
	charID := client.CharacterID
	guild, _, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_LIST_ACK(0, 0, 0, nil))
		return
	}

	students, err := gm.charRepo.GetAcademyMembers(guild.ID)
	if err != nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_LIST_ACK(0, 0, 0, nil))
		return
	}

	gm.mu.RLock()
	var entries []protocol.AcademyMemberClientEntry
	for _, s := range students {
		_, isOnline := gm.onlinePlayers[s.CharID]
		entries = append(entries, protocol.AcademyMemberClientEntry{
			Name:      s.CharName,
			Grade:     s.Grade,
			Intro:     "",
			LogonTime: s.LastLogin,
			IsOnline:  isOnline,
			ClassID:   s.Class,
			Level:     s.Level,
			IsParty:   0,
			Map:       s.Map,
			JoinTime:  s.JoinDate,
			JoinLevel: s.JoinLevel,
		})
	}
	gm.mu.RUnlock()

	cnt := uint16(len(entries))
	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_LIST_ACK(cnt, 0, cnt, entries))
}

// HandleAcademyJoin inscribe a un jugador a la academia de un gremio (OpCode 0x9811).
func (gm *GuildManager) HandleAcademyJoin(client *network.Client, guildName string) {
	charID := client.CharacterID
	ch, err := gm.charRepo.GetCharacterByID(charID)
	if err != nil || ch == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_JOIN_ACK(guildName, 1))
		return
	}

	guilds, err := gm.charRepo.GetAllGuilds()
	if err != nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_JOIN_ACK(guildName, 1))
		return
	}

	var targetGuild *database.GuildListItem
	for _, g := range guilds {
		if strings.EqualFold(g.GuildName, strings.TrimSpace(guildName)) {
			targetGuild = g
			break
		}
	}

	if targetGuild == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_JOIN_ACK(guildName, 1))
		return
	}

	err = gm.charRepo.AddAcademyMember(int(targetGuild.GuildID), charID, ch.Level)
	if err != nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_JOIN_ACK(guildName, 1))
		return
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_JOIN_ACK(guildName, 0))

	studentEntry := protocol.AcademyMemberClientEntry{
		Name:      ch.Name,
		Grade:     0,
		Intro:     "",
		LogonTime: time.Now(),
		IsOnline:  true,
		ClassID:   ch.Job,
		Level:     ch.Level,
		IsParty:   0,
		Map:       strconv.Itoa(int(ch.Map)),
		JoinTime:  time.Now(),
		JoinLevel: ch.Level,
	}

	gm.BroadcastToAcademy(int(targetGuild.GuildID), protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_JOIN_CMD(studentEntry), 0)
}

// HandleAcademyLeave retira a un alumno de la academia (OpCode 0x981B).
func (gm *GuildManager) HandleAcademyLeave(client *network.Client) {
	charID := client.CharacterID
	ch, err := gm.charRepo.GetCharacterByID(charID)
	if err != nil || ch == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_LEAVE_ACK(1))
		return
	}

	academy, _, _ := gm.charRepo.GetAcademyByCharID(charID)
	if academy == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_LEAVE_ACK(1))
		return
	}

	_ = gm.charRepo.RemoveAcademyMember(academy.GuildID, charID)
	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_LEAVE_ACK(0))
	gm.BroadcastToAcademy(academy.GuildID, protocol.New_PROTO_NC_GUILD_ACADEMY_MEMBER_LEAVE_CMD(ch.Name), charID)
}

// HandleAcademyChat difunde un mensaje por el chat de la academia (OpCode 0x9868).
func (gm *GuildManager) HandleAcademyChat(client *network.Client, msg string) {
	charID := client.CharacterID
	ch, err := gm.charRepo.GetCharacterByID(charID)
	if err != nil || ch == nil {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_CHAT_ACK(1))
		return
	}

	academy, _, _ := gm.charRepo.GetAcademyByCharID(charID)
	if academy == nil {
		// También permitir al maestro o miembros del gremio hablar en el chat de academia
		guild, _, _ := gm.charRepo.GetGuildByCharID(charID)
		if guild != nil {
			_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_CHAT_ACK(0))
			packet := protocol.New_PROTO_NC_GUILD_ACADEMY_CHAT_CMD(uint32(guild.ID), ch.Name, msg)
			gm.BroadcastToAcademy(guild.ID, packet, 0)
			return
		}
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_CHAT_ACK(1))
		return
	}
	// Verificar silencio de chat (ChatBanEnd)
	if _, aMbr, _ := gm.charRepo.GetAcademyByCharID(charID); aMbr != nil && !aMbr.ChatBanEnd.IsZero() && time.Now().Before(aMbr.ChatBanEnd) {
		_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_CHAT_ACK(1))
		return
	}

	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_ACADEMY_CHAT_ACK(0))
	packet := protocol.New_PROTO_NC_GUILD_ACADEMY_CHAT_CMD(uint32(academy.GuildID), ch.Name, msg)
	gm.BroadcastToAcademy(academy.GuildID, packet, 0)
}

// HandleGuildGradeUpReq sube el grado del gremio validando NeedFame de GuildGradeData.shn (0x7414).
func (gm *GuildManager) HandleGuildGradeUpReq(client *network.Client) {
	sendAck := func(errCode uint16) {
		resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_GRADE_ACK)
		resp.WriteUint16(errCode)
		_ = client.SendPacket(resp)
	}
	if gm.charRepo == nil || client.CharacterID <= 0 {
		sendAck(1)
		return
	}
	g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
	if err != nil || g == nil || m == nil || m.Grade != 0 {
		sendAck(1)
		return
	}
	nextGrade := g.Grade + 1
	if gm.shnCat != nil {
		if needFame := gm.shnCat.NeedFameForGrade(nextGrade); needFame > 0 && g.Fame < needFame {
			sendAck(1)
			return
		}
	}
	if err := gm.charRepo.SetGuildGrade(g.ID, nextGrade); err != nil {
		sendAck(1)
		return
	}
	sendAck(0)
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_GRADE_CMD)
	cmd.WriteByte(nextGrade)
	gm.BroadcastToGuild(g.ID, cmd, 0)
}

// HandleGuildMoneyAddReq deposita Cen en la tesorería del gremio (0x741E).
func (gm *GuildManager) HandleGuildMoneyAddReq(client *network.Client, amount uint64) {
	sendAck := func(errCode uint16) {
		resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_MONEY_ADD_ACK)
		resp.WriteUint16(errCode)
		_ = client.SendPacket(resp)
	}
	if gm.charRepo == nil || client.CharacterID <= 0 || amount == 0 {
		sendAck(1)
		return
	}
	g, _, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
	if err != nil || g == nil {
		sendAck(1)
		return
	}
	_, total, err := gm.charRepo.AddGuildMoney(g.ID, client.CharacterID, int64(amount))
	if err != nil {
		sendAck(1)
		return
	}
	sendAck(0)
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_MONEY_ADD_CMD)
	cmd.WriteUint64(uint64(total))
	gm.BroadcastToGuild(g.ID, cmd, 0)
}

// HandleGuildMoneySubReq retira Cen de la tesorería del gremio (0x7412).
func (gm *GuildManager) HandleGuildMoneySubReq(client *network.Client, amount uint64) {
	sendAck := func(errCode uint16) {
		resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_MONEY_SUB_ACK)
		resp.WriteUint16(errCode)
		_ = client.SendPacket(resp)
	}
	if gm.charRepo == nil || client.CharacterID <= 0 || amount == 0 {
		sendAck(1)
		return
	}
	g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
	if err != nil || g == nil || m == nil || m.Grade > 1 {
		sendAck(1)
		return
	}
	_, total, err := gm.charRepo.SubGuildMoney(g.ID, client.CharacterID, int64(amount))
	if err != nil {
		sendAck(1)
		return
	}
	sendAck(0)
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_MONEY_SUB_CMD)
	cmd.WriteUint64(uint64(total))
	gm.BroadcastToGuild(g.ID, cmd, 0)
}

// HandleGuildMemberIntroReq actualiza la presentación personal de un miembro (0x7420).
func (gm *GuildManager) HandleGuildMemberIntroReq(client *network.Client, intro string) {
	sendAck := func(errCode uint16) {
		resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_MEMBER_INTRO_ACK)
		resp.WriteUint16(errCode)
		_ = client.SendPacket(resp)
	}
	if gm.charRepo == nil || client.CharacterID <= 0 {
		sendAck(1)
		return
	}
	g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
	if err != nil || g == nil || m == nil {
		sendAck(1)
		return
	}
	if err := gm.charRepo.SetGuildMemberIntro(g.ID, client.CharacterID, intro); err != nil {
		sendAck(1)
		return
	}
	sendAck(0)
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_MEMBER_INTRO_CMD)
	cmd.WriteString(m.CharName, 20)
	cmd.WriteString(intro, 64)
	gm.BroadcastToGuild(g.ID, cmd, 0)
}

// ============================================================================
// EXTENSIÓN OFICIAL: GUILD SUBSYSTEM (DEPARTAMENTO 29)
// ============================================================================

// HandleWarReq procesa la declaración de guerra entre gremios (0x7422).
func (gm *GuildManager) HandleWarReq(client *network.Client, targetName string) {
	sendErr := func(code uint16) {
		resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_WAR_ACK)
		resp.WriteUint16(code)
		_ = client.SendPacket(resp)
	}
	charID := client.CharacterID
	if gm.charRepo == nil || charID <= 0 {
		sendErr(0x0d24)
		return
	}
	myGuild, myMember, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || myGuild == nil || myMember == nil || myMember.Grade != 0 {
		sendErr(0x0d24) // no tiene gremio o no es maestro (WorldManager.exe Recv_NC_GUILD_WAR_REQ)
		return
	}
	cleanTarget := strings.TrimSpace(targetName)
	var targetGuildID int
	var targetGuildName string
	if guilds, gErr := gm.charRepo.GetAllGuilds(); gErr == nil {
		for _, g := range guilds {
			if strings.EqualFold(g.GuildName, cleanTarget) {
				targetGuildID = int(g.GuildID)
				targetGuildName = g.GuildName
				break
			}
		}
	}
	if targetGuildID == 0 || targetGuildID == myGuild.ID {
		sendErr(0x0d25) // gremio objetivo no existe / inválido
		return
	}
	gm.mu.Lock()
	if gm.tournamentJoined[myGuild.ID] > 0 {
		gm.mu.Unlock()
		sendErr(0x1bc0) // self in tournament
		return
	}
	if gm.tournamentJoined[targetGuildID] > 0 {
		gm.mu.Unlock()
		sendErr(0x1bc1) // target in tournament
		return
	}
	if existing, busy := gm.activeWars[myGuild.ID]; busy && existing != nil {
		gm.mu.Unlock()
		sendErr(0x0d23) // ya en guerra / cooldown
		return
	}
	now := time.Now()
	war := &ActiveGuildWar{
		GuildAID:   myGuild.ID,
		GuildAName: myGuild.Name,
		GuildBID:   targetGuildID,
		GuildBName: targetGuildName,
		StartedAt:  now,
		ExpiresAt:  now.Add(60 * time.Minute),
	}
	gm.activeWars[myGuild.ID] = war
	gm.activeWars[targetGuildID] = war
	gm.mu.Unlock()

	_ = gm.charRepo.SetGuildWar(myGuild.ID, targetGuildID)
	_ = gm.charRepo.SetGuildWar(targetGuildID, myGuild.ID)

	sendErr(0)

	// Difundir inicio de guerra a ambos gremios y notificar a ZoneService (pvp_hostility.go)
	startCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_WAR_START_CMD)
	startCmd.WriteUint32(uint32(myGuild.ID))
	startCmd.WriteString(myGuild.Name, 16)
	startCmd.WriteUint32(uint32(targetGuildID))
	startCmd.WriteString(targetGuildName, 16)
	gm.BroadcastToGuild(myGuild.ID, startCmd, 0)
	gm.BroadcastToGuild(targetGuildID, startCmd, 0)

	gm.notifyZones("wms_NC_GUILD_ZONE_WAR_START_CMD", map[string]interface{}{
		"guild_a": myGuild.ID,
		"guild_b": targetGuildID,
	})
}

// RecordGuildWarKill suma puntaje por baja en Guild War usando GuildGradeScoreData.shn y GuildLevelScoreData.shn.
func (gm *GuildManager) RecordGuildWarKill(killerGuildID, victimGuildID int, killerGrade, victimGrade, victimLevel byte) uint32 {
	pts := uint32(1)
	gm.mu.Lock()
	war := gm.activeWars[killerGuildID]
	if war == nil || (war.GuildAID != victimGuildID && war.GuildBID != victimGuildID) {
		gm.mu.Unlock()
		return 0
	}
	if gm.shnCat != nil {
		pts = gm.shnCat.WarKillScore(killerGrade, victimGrade, victimLevel)
	}
	if war.GuildAID == killerGuildID {
		war.ScoreA += pts
	} else {
		war.ScoreB += pts
	}
	sA, sB := war.ScoreA, war.ScoreB
	gA, gB := war.GuildAID, war.GuildBID
	gm.mu.Unlock()

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_WAR_SCORE_CMD)
	cmd.WriteUint32(sA)
	cmd.WriteUint32(sB)
	gm.BroadcastToGuild(gA, cmd, 0)
	gm.BroadcastToGuild(gB, cmd, 0)
	return pts
}

// HandleWarScoreReq retorna el marcador actual de la guerra activa (0x7428).
func (gm *GuildManager) HandleWarScoreReq(client *network.Client) {
	var sA, sB uint32
	if gm.charRepo != nil && client.CharacterID > 0 {
		if g, _, err := gm.charRepo.GetGuildByCharID(client.CharacterID); err == nil && g != nil {
			gm.mu.RLock()
			if war := gm.activeWars[g.ID]; war != nil {
				sA, sB = war.ScoreA, war.ScoreB
			}
			gm.mu.RUnlock()
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_WAR_SCORE_ACK)
	resp.WriteUint16(0)
	resp.WriteUint32(sA)
	resp.WriteUint32(sB)
	_ = client.SendPacket(resp)
}

// UpdateGuildWars ejecuta CGuildWar::Update (expiración autónoma de guerras de gremio activas).
func (gm *GuildManager) UpdateGuildWars(now time.Time) int {
	gm.mu.Lock()
	var expired []*ActiveGuildWar
	seen := make(map[*ActiveGuildWar]bool)
	ended := 0
	for gid, war := range gm.activeWars {
		if war == nil || !now.Before(war.ExpiresAt) {
			delete(gm.activeWars, gid)
			ended++
			if war != nil && !seen[war] {
				seen[war] = true
				expired = append(expired, war)
			}
		}
	}
	gm.mu.Unlock()

	for _, war := range expired {
		if gm.charRepo != nil {
			switch {
			case war.ScoreA > war.ScoreB:
				_ = gm.charRepo.SetGuildWarResult(war.GuildAID, 1, 0, 0)
				_ = gm.charRepo.SetGuildWarResult(war.GuildBID, 0, 1, 0)
			case war.ScoreB > war.ScoreA:
				_ = gm.charRepo.SetGuildWarResult(war.GuildAID, 0, 1, 0)
				_ = gm.charRepo.SetGuildWarResult(war.GuildBID, 1, 0, 0)
			default:
				_ = gm.charRepo.SetGuildWarResult(war.GuildAID, 0, 0, 1)
				_ = gm.charRepo.SetGuildWarResult(war.GuildBID, 0, 0, 1)
			}
		}
		endCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_WAR_END_CMD)
		endCmd.WriteUint32(war.ScoreA)
		endCmd.WriteUint32(war.ScoreB)
		gm.BroadcastToGuild(war.GuildAID, endCmd, 0)
		gm.BroadcastToGuild(war.GuildBID, endCmd, 0)
		gm.notifyZones("wms_NC_GUILD_ZONE_WAR_END_CMD", map[string]interface{}{
			"guild_a": war.GuildAID,
			"guild_b": war.GuildBID,
		})
	}
	return ended
}

// UpdateGuildTournaments verifica el calendario de GuildTournament.shn y lanza wms_NC_GUILD_TOURNAMENT_START_CMD.
func (gm *GuildManager) UpdateGuildTournaments(now time.Time) int {
	if gm.shnCat == nil || gm.charRepo == nil {
		return 0
	}
	ts := gm.shnCat.TournamentScheduleTimestamps(now)
	if now.Before(ts[3]) || now.After(ts[8]) {
		return 0
	}
	gm.mu.Lock()
	var guildIDs []int
	for gid, gtNo := range gm.tournamentJoined {
		if gtNo > 0 {
			guildIDs = append(guildIDs, gid)
		}
	}
	if len(guildIDs) < 2 {
		gm.mu.Unlock()
		return 0
	}
	started := 0
	for i := 0; i+1 < len(guildIDs); i += 2 {
		gA, gB := guildIDs[i], guildIDs[i+1]
		delete(gm.tournamentJoined, gA)
		delete(gm.tournamentJoined, gB)
		started++
		seed := started
		gm.mu.Unlock()
		gm.notifyZones("wms_NC_GUILD_TOURNAMENT_START_CMD", map[string]interface{}{
			"guild_a": gA,
			"guild_b": gB,
			"seed":    seed,
		})
		gm.mu.Lock()
	}
	gm.mu.Unlock()
	return started
}

// ForceWarExpiryForTest expira manualmente una guerra activa (para pruebas de CGuildWar::Update).
func (gm *GuildManager) ForceWarExpiryForTest(guildID int) {
	gm.mu.Lock()
	defer gm.mu.Unlock()
	if war := gm.activeWars[guildID]; war != nil {
		war.ExpiresAt = time.Now().Add(-1 * time.Second)
	}
}

// ActiveWarCount retorna la cantidad de entradas en tabla de guerras activas.
func (gm *GuildManager) ActiveWarCount() int {
	gm.mu.RLock()
	defer gm.mu.RUnlock()
	return len(gm.activeWars)
}

// HandleWarAbleListReq retorna la lista de gremios disponibles para guerra (0x7424).
func (gm *GuildManager) HandleWarAbleListReq(client *network.Client) {
	var myGuildID int
	if gm.charRepo != nil && client.CharacterID > 0 {
		if g, _, err := gm.charRepo.GetGuildByCharID(client.CharacterID); err == nil && g != nil {
			myGuildID = g.ID
		}
	}
	var eligible []*database.GuildListItem
	if gm.charRepo != nil {
		if guilds, err := gm.charRepo.GetAllGuilds(); err == nil {
			gm.mu.RLock()
			for _, g := range guilds {
				if g.ID == myGuildID {
					continue
				}
				if gm.activeWars[g.ID] != nil || gm.tournamentJoined[g.ID] > 0 {
					continue
				}
				eligible = append(eligible, g)
			}
			gm.mu.RUnlock()
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_WAR_ABLE_LIST_ACK)
	resp.WriteUint16(0) // Error: 0
	resp.WriteByte(0x03)
	resp.WriteUint16(uint16(len(eligible)))
	for _, g := range eligible {
		resp.WriteUint32(g.GuildID)
		resp.WriteString(g.GuildName, 16)
		resp.WriteByte(g.Grade)
	}
	_ = client.SendPacket(resp)
}

// HandleWarListReq retorna las guerras activas del gremio (0x7426).
func (gm *GuildManager) HandleWarListReq(client *network.Client) {
	gm.mu.RLock()
	seen := make(map[*ActiveGuildWar]bool)
	var wars []*ActiveGuildWar
	for _, w := range gm.activeWars {
		if w != nil && !seen[w] {
			seen[w] = true
			wars = append(wars, w)
		}
	}
	gm.mu.RUnlock()

	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_WAR_LIST_ACK)
	resp.WriteUint16(0)
	resp.WriteByte(0x03)
	resp.WriteUint16(uint16(len(wars)))
	for _, w := range wars {
		resp.WriteString(w.GuildAName, 16)
		resp.WriteString(w.GuildBName, 16)
	}
	_ = client.SendPacket(resp)
}

func writeGuildTM(pw *protocol.PacketWriter, t time.Time) {
	if t.IsZero() {
		pw.Fill(36, 0)
		return
	}
	pw.WriteInt32(int32(t.Second()))
	pw.WriteInt32(int32(t.Minute()))
	pw.WriteInt32(int32(t.Hour()))
	pw.WriteInt32(int32(t.Day()))
	pw.WriteInt32(int32(t.Month() - 1))
	pw.WriteInt32(int32(t.Year() - 1900))
	pw.WriteInt32(int32(t.Weekday()))
	pw.WriteInt32(int32(t.YearDay() - 1))
	pw.WriteInt32(0)
}

func writeGuildHistoryEntries(pw *protocol.PacketWriter, history []*database.GuildHistoryData) {
	now := time.Now()
	total := uint16(len(history))
	pw.WriteUint16(0)     // Error
	pw.WriteUint16(total) // TotalHistoryCount
	pw.WriteUint16(total) // HistoryCount
	pw.WriteUint16(0)     // HistoryIndex
	for i, h := range history {
		pw.WriteUint32(uint32(i + 1))             // nHistoryNumber (4B)
		pw.WriteUint16(uint16(now.Year()))        // nYear (2B)
		pw.WriteByte(byte(now.Month()))           // nMon (1B)
		pw.WriteByte(byte(now.Day()))             // nDay (1B)
		pw.WriteString(h.Text, 20)                // sCharName (20B)
		pw.WriteUint32(uint32(h.HistoryType))     // nMessageType (4B)
	}
}

// HandleGuildNameReq permite cambiar o consultar el nombre del gremio (0x7476).
// Struct oficial PDB: PROTO_NC_GUILD_NAME_ACK (22 bytes: nNo[4], Name[16], EmblemInfo[2])
func (gm *GuildManager) HandleGuildNameReq(client *network.Client, newName string) {
	var guildNo uint32
	var ptFile, ptIcon byte
	if gm.charRepo != nil && client.CharacterID > 0 {
		if g, _, err := gm.charRepo.GetGuildByCharID(client.CharacterID); err == nil && g != nil {
			guildNo = uint32(g.ID)
			if strings.TrimSpace(newName) == "" {
				newName = g.Name
			}
			if emb, eErr := gm.charRepo.GetGuildEmblem(g.ID); eErr == nil && emb != nil {
				ptFile, ptIcon = byte(emb.Color), byte(emb.Icon)
			}
		}
	}
	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_NAME_ACK(guildNo, newName, ptFile, ptIcon))
}

// HandleGuildNameByIDReq responde PROTO_NC_GUILD_NAME_ACK por ID de gremio (PROTO_NC_GUILD_NAME_REQ: 4B uint32 nNo).
func (gm *GuildManager) HandleGuildNameByIDReq(client *network.Client, guildNo uint32) {
	var gName string
	var ptFile, ptIcon byte
	if gm.charRepo != nil && guildNo > 0 {
		if g, err := gm.charRepo.GetGuild(int(guildNo)); err == nil && g != nil {
			gName = g.Name
		}
		if emb, eErr := gm.charRepo.GetGuildEmblem(int(guildNo)); eErr == nil && emb != nil {
			ptFile, ptIcon = byte(emb.Color), byte(emb.Icon)
		}
	}
	if gName == "" && gm.charRepo != nil && client.CharacterID > 0 {
		if g, _, err := gm.charRepo.GetGuildByCharID(client.CharacterID); err == nil && g != nil {
			if guildNo == 0 {
				guildNo = uint32(g.ID)
			}
			gName = g.Name
			if emb, eErr := gm.charRepo.GetGuildEmblem(g.ID); eErr == nil && emb != nil {
				ptFile, ptIcon = byte(emb.Color), byte(emb.Icon)
			}
		}
	}
	_ = client.SendPacket(protocol.New_PROTO_NC_GUILD_NAME_ACK(guildNo, gName, ptFile, ptIcon))
}

// HandleTournamentJoinReq inscribe al gremio en el torneo validando GuildTournamentRequire.shn (0x747A).
// Struct oficial PDB: PROTO_NC_GUILD_TOURNAMENT_JOIN_ACK (8 bytes: nGuildNo[4], nTeamPosition[2], nError[2])
func (gm *GuildManager) HandleTournamentJoinReq(client *network.Client, gtNo int) {
	sendAck := func(gNo uint32, errCode uint16) {
		resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_JOIN_ACK)
		resp.WriteUint32(gNo)     // nGuildNo
		resp.WriteUint16(0)       // nTeamPosition
		resp.WriteUint16(errCode) // nError
		_ = client.SendPacket(resp)
	}
	charID := client.CharacterID
	if gm.charRepo == nil || charID <= 0 {
		sendAck(uint32(gtNo), 0x0d47)
		return
	}
	guild, member, err := gm.charRepo.GetGuildByCharID(charID)
	if err != nil || guild == nil || member == nil || member.Grade > 1 {
		sendAck(uint32(gtNo), 0x0d47) // invalid guild or rank (WorldManager.exe Recv_NC_GUILD_TOURNAMENT_JOIN_REQ)
		return
	}
	// Validar requisitos de GuildTournamentRequire.shn (MinLv, MinMem, JoinMoney) cuando el catálogo está cargado
	var minLv, minMem uint8
	var joinMoney uint64
	if gm.shnCat != nil {
		minLv = gm.shnCat.GTRequire.MinLv
		minMem = gm.shnCat.GTRequire.MinMem
		joinMoney = gm.shnCat.GTRequire.JoinMoney
		if mbrs, mErr := gm.charRepo.GetGuildMembers(guild.ID); mErr == nil && minMem > 1 {
			qualified := 0
			for _, m := range mbrs {
				if m.Level >= minLv {
					qualified++
				}
			}
			if qualified < int(minMem) {
				sendAck(uint32(guild.ID), 0x0d48) // requisitos de miembros/nivel insuficientes
				return
			}
		}
		if joinMoney > 0 && guild.Money < joinMoney {
			sendAck(uint32(guild.ID), 0x0d49) // fondos insuficientes
			return
		}
	}
	gm.mu.Lock()
	if prevGT := gm.tournamentJoined[guild.ID]; prevGT > 0 {
		gm.mu.Unlock()
		sendAck(uint32(guild.ID), 0x0d4a) // already joined
		return
	}
	if gtNo == 0 {
		gtNo = 1
	}
	gm.tournamentJoined[guild.ID] = gtNo
	gm.mu.Unlock()

	if joinMoney > 0 {
		_ = gm.charRepo.SetGuildMoney(guild.ID, guild.Money-joinMoney)
	}
	_ = gm.charRepo.RegisterGuildTournament(gtNo, guild.ID, charID, int64(joinMoney), int(minLv), int(minMem))
	sendAck(uint32(guild.ID), 0)
}

// HandleTournamentListReq devuelve los torneos de gremio programados desde GuildTournament.shn (0x747E).
// Struct oficial PDB: PROTO_NC_GUILD_TOURNAMENT_LIST_ACK (1014 bytes)
func (gm *GuildManager) HandleTournamentListReq(client *network.Client) {
	tournaments, _ := gm.charRepo.GetAllGuildTournaments()
	now := time.Now()
	var times [9]time.Time
	if gm.shnCat != nil {
		times = gm.shnCat.TournamentScheduleTimestamps(now)
	} else {
		for i := range times {
			times[i] = now
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_LIST_ACK)
	resp.WriteUint16(0) // nError
	for i := 0; i < 9; i++ {
		resp.WriteInt32(int32(times[i].Unix())) // 9 x time_t timestamps (Time_Start .. Time_Finish)
	}
	for i := 0; i < 9; i++ {
		writeGuildTM(resp, times[i]) // 9 x struct tm (36 bytes cada uno)
	}
	resp.WriteByte(0) // nMatchType
	for i := 0; i < 31; i++ {
		if i < len(tournaments) {
			resp.WriteByte(tournaments[i].State)
			resp.WriteUint32(uint32(tournaments[i].GTNo))
			resp.WriteString("", 16)
		} else {
			resp.Fill(21, 0) // GUILD_TOURNAMENT_LIST (21 bytes)
		}
	}
	_ = client.SendPacket(resp)
}

// HandleMyTournamentMatchTimeReq consulta el horario del torneo del gremio (0x74C3).
// Struct oficial PDB: PROTO_NC_GUILD_MY_GUILD_TOURNAMENT_MATCH_TIME_ACK (45 bytes: Error[2], GT_COND_INFO[43])
func (gm *GuildManager) HandleMyTournamentMatchTimeReq(client *network.Client) {
	var isJoin byte
	var matchTime time.Time
	if gm.charRepo != nil && client.CharacterID > 0 {
		if g, _, err := gm.charRepo.GetGuildByCharID(client.CharacterID); err == nil && g != nil {
			gm.mu.RLock()
			if gm.tournamentJoined[g.ID] > 0 {
				isJoin = 1
			}
			gm.mu.RUnlock()
		}
	}
	if gm.shnCat != nil {
		ts := gm.shnCat.TournamentScheduleTimestamps(time.Now())
		matchTime = ts[3] // Time_Match_161
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_MY_GUILD_TOURNAMENT_MATCH_TIME_ACK)
	resp.WriteUint16(0) // Error (2B)
	resp.WriteByte(isJoin)
	if matchTime.IsZero() {
		resp.WriteInt32(0)
		resp.Fill(36, 0)
	} else {
		resp.WriteInt32(int32(matchTime.Unix()))
		writeGuildTM(resp, matchTime)
	}
	resp.WriteByte(0)      // nGTGrade (1B)
	resp.WriteByte(isJoin) // bIsJoin (1B)
	_ = client.SendPacket(resp)
}

// HandleTournamentJoinListReq lista de gremios inscritos en el torneo (0x74E9).
// Struct oficial PDB: PROTO_NC_GUILD_TOURNAMENT_JOIN_LIST_ACK (9 bytes: Error[2], PartMask[1], nGTNo[4], nJoinGuildNum[2])
func (gm *GuildManager) HandleTournamentJoinListReq(client *network.Client, gtNo int) {
	if gtNo == 0 {
		gtNo = 1
	}
	var regs []*database.GuildTournamentRegistData
	if gm.charRepo != nil {
		regs, _ = gm.charRepo.GetGuildTournamentRegistList(gtNo)
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_JOIN_LIST_ACK)
	resp.WriteUint16(0)                  // Error
	resp.WriteByte(0x03)                 // PartMask
	resp.WriteUint32(uint32(gtNo))       // nGTNo
	resp.WriteUint16(uint16(len(regs)))  // nJoinGuildNum
	for _, r := range regs {
		resp.WriteUint32(uint32(r.GuildID))
		resp.WriteString(r.GuildName, 16)
	}
	_ = client.SendPacket(resp)
}

// HandleTokenInfoReq consulta los tokens acumulados por el gremio en tGuild (0x74BE).
// Struct oficial PDB: PROTO_NC_GUILD_MY_GUILD_TOKEN_INFO_ACK (10 bytes: Error[2], nGuildToken[8])
func (gm *GuildManager) HandleTokenInfoReq(client *network.Client) {
	charID := client.CharacterID
	guild, _, err := gm.charRepo.GetGuildByCharID(charID)
	token := 0
	if err == nil && guild != nil {
		token, _ = gm.charRepo.GetGuildToken(guild.ID)
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_MY_GUILD_TOKEN_INFO_ACK)
	resp.WriteUint16(0) // Error
	resp.WriteUint64(uint64(token))
	_ = client.SendPacket(resp)
}

// HandleHistoryListReq consulta el historial oficial del gremio en tGuildHistory (0x74FD).
// Struct oficial PDB: PROTO_NC_GUILD_HISTORY_LIST_ACK (8 bytes + N * 32 GUILD_HISTORY)
func (gm *GuildManager) HandleHistoryListReq(client *network.Client) {
	charID := client.CharacterID
	guild, _, err := gm.charRepo.GetGuildByCharID(charID)
	var history []*database.GuildHistoryData
	if err == nil && guild != nil {
		history, _ = gm.charRepo.GetGuildHistory(guild.ID)
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_HISTORY_LIST_ACK)
	writeGuildHistoryEntries(resp, history)
	_ = client.SendPacket(resp)
}

// HandleEmblemCheckAvailabilityReq valida la disponibilidad de un emblema (0x7501).
func (gm *GuildManager) HandleEmblemCheckAvailabilityReq(client *network.Client) {
	var errCode uint16
	if gm.charRepo != nil && client.CharacterID > 0 {
		g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
		if err != nil || g == nil || m == nil || m.Grade != 0 {
			errCode = 1
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_EMBLEM_CHECK_AVAILABILITY_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleEmblemSaveReq guarda el emblema del gremio en tGuildEmblem vía usp_GuildEmblem_SetInfo (0x7505).
func (gm *GuildManager) HandleEmblemSaveReq(client *network.Client, emblemData []byte) {
	var errCode uint16
	if gm.charRepo != nil && client.CharacterID > 0 {
		g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
		if err != nil || g == nil || m == nil || m.Grade != 0 {
			errCode = 1
		} else {
			color, icon := 0, 0
			if len(emblemData) >= 2 {
				color = int(emblemData[0])
				icon = int(emblemData[1])
			}
			if sErr := gm.charRepo.SetGuildEmblem(g.ID, color, icon); sErr != nil {
				errCode = 1
			} else {
				gm.BroadcastToGuild(g.ID, protocol.New_PROTO_NC_GUILD_NAME_ACK(uint32(g.ID), g.Name, byte(color), byte(icon)), 0)
			}
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_EMBLEM_SAVE_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// ============================================================================
// EXTENSIÓN OFICIAL: GUILD ACADEMY SUBSYSTEM (DEPARTAMENTO 38)
// ============================================================================

// HandleAcademyRankInfo consulta el ranking real de la academia y su buff (0x9809).
// Struct oficial PDB: PROTO_NC_GUILD_ACADEMY_MY_ACADEMY_RANK_INFO_ACK (14 bytes: Error[2], Point[4], Rank[4], BuffUntil[4])
func (gm *GuildManager) HandleAcademyRankInfo(client *network.Client) {
	var point, rank uint32 = 0, 1
	var buffUntil int32
	if gm.charRepo != nil && client.CharacterID > 0 {
		var gid int
		if g, _, err := gm.charRepo.GetGuildByCharID(client.CharacterID); err == nil && g != nil {
			gid = g.ID
		} else if ac, _, err := gm.charRepo.GetAcademyByCharID(client.CharacterID); err == nil && ac != nil {
			gid = ac.GuildID
		}
		if gid > 0 {
			if ac, err := gm.charRepo.GetGuildAcademy(gid); err == nil && ac != nil {
				point = ac.Point
				if !ac.BuffEndTime.IsZero() {
					buffUntil = int32(ac.BuffEndTime.Unix())
				}
			}
			if rankings, rErr := gm.charRepo.GetAcademyRankingList(1); rErr == nil {
				for _, rk := range rankings {
					if rk.GuildID == gid {
						rank = rk.Ranking
						if rk.Point > point {
							point = rk.Point
						}
						break
					}
				}
			}
			// Aplicar buff de ranking de academia desde GuildAcademyRank.shn si corresponde
			if gm.shnCat != nil {
				if rankBuff, needPt, ok := gm.shnCat.AcademyRankBuff(rank); ok && rankBuff != "" && point >= needPt {
					gm.notifyZones("wms_NC_GUILD_ACADEMY_ZONE_GUILD_ACADEMY_MASTER_BUFF_CMD", map[string]interface{}{
						"guild_id":  gid,
						"buff_name": rankBuff,
						"buff_sec":  3600,
					})
				}
			}
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MY_ACADEMY_RANK_INFO_ACK)
	resp.WriteUint16(0) // Error
	resp.WriteUint32(point)
	resp.WriteUint32(rank)
	resp.WriteInt32(buffUntil)
	_ = client.SendPacket(resp)
}

// HandleAcademyVanish expulsa a un estudiante de la academia validando permisos (0x9816).
func (gm *GuildManager) HandleAcademyVanish(client *network.Client, targetName string) {
	var errCode uint16
	guild, myMember, gErr := gm.charRepo.GetGuildByCharID(client.CharacterID)
	if gErr != nil || guild == nil || myMember == nil || myMember.Grade > 1 {
		errCode = 1
	} else {
		targetCh, err := gm.charRepo.GetCharacterByName(targetName)
		if err != nil || targetCh == nil {
			errCode = 1
		} else if academy, _, _ := gm.charRepo.GetAcademyByCharID(targetCh.ID); academy == nil || academy.GuildID != guild.ID {
			errCode = 1
		} else {
			_ = gm.charRepo.RemoveAcademyMember(academy.GuildID, targetCh.ID)
			cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_VANISH_CMD)
			cmd.WriteString(targetName, 20)
			gm.BroadcastToAcademy(academy.GuildID, cmd, 0)
			gm.notifyZones("wms_NC_GUILD_ACADEMY_ZONE_MEMBER_LEAVE_CMD", map[string]interface{}{
				"guild_id": academy.GuildID,
				"char_id":  targetCh.ID,
			})
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_VANISH_ACK)
	resp.WriteString(targetName, 20)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademyMasterTeleport transporta al estudiante al maestro notificando a ZoneService (0x981F).
func (gm *GuildManager) HandleAcademyMasterTeleport(client *network.Client) {
	var errCode uint16
	if gm.charRepo != nil && client.CharacterID > 0 {
		ac, _, err := gm.charRepo.GetAcademyByCharID(client.CharacterID)
		if err != nil || ac == nil {
			errCode = 1
		} else if fullAc, _ := gm.charRepo.GetGuildAcademy(ac.GuildID); fullAc != nil && fullAc.MasterChar > 0 {
			gm.notifyZones("wms_NC_GUILD_ACADEMY_ZONE_MASTER_TELEPORT_CMD", map[string]interface{}{
				"char_id":        client.CharacterID,
				"master_char_id": fullAc.MasterChar,
				"guild_id":       ac.GuildID,
			})
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MASTER_TELEPORT_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademyChatBan silencia a un alumno en el chat de academia en tGuildAcademy (0x9821).
// Struct oficial PDB: PROTO_NC_GUILD_ACADEMY_MEMBER_CHAT_BAN_ACK (2 bytes: Error[2])
func (gm *GuildManager) HandleAcademyChatBan(client *network.Client, targetName string, minutes int) {
	var errCode uint16
	charID := client.CharacterID
	guild, myMember, _ := gm.charRepo.GetGuildByCharID(charID)
	targetCh, _ := gm.charRepo.GetCharacterByName(targetName)
	if guild == nil || myMember == nil || myMember.Grade > 1 || targetCh == nil {
		errCode = 1
	} else {
		_ = gm.charRepo.SetAcademyChatBan(guild.ID, targetCh.ID, minutes)
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_CHAT_BAN_CMD)
		cmd.WriteString(targetName, 20)
		gm.BroadcastToAcademy(guild.ID, cmd, 0)
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_CHAT_BAN_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademyChatBanCancel cancela el silencio de un alumno en tGuildAcademy (0x988A).
// Struct oficial PDB: PROTO_NC_GUILD_ACADEMY_MEMBER_CHAT_BAN_CANCEL_ACK (2 bytes: Error[2])
func (gm *GuildManager) HandleAcademyChatBanCancel(client *network.Client, targetName string) {
	var errCode uint16
	charID := client.CharacterID
	guild, myMember, _ := gm.charRepo.GetGuildByCharID(charID)
	targetCh, _ := gm.charRepo.GetCharacterByName(targetName)
	if guild == nil || myMember == nil || myMember.Grade > 1 || targetCh == nil {
		errCode = 1
	} else {
		_ = gm.charRepo.SetAcademyChatBan(guild.ID, targetCh.ID, 0)
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_CHAT_BAN_CANCEL_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademyNotify actualiza el mensaje de la academia validando permisos y difundiendo NOTIFY_CMD (0x9824).
func (gm *GuildManager) HandleAcademyNotify(client *network.Client, notify string) {
	var errCode uint16
	charID := client.CharacterID
	guild, myMember, _ := gm.charRepo.GetGuildByCharID(charID)
	senderName := client.CharName
	if senderName == "" {
		senderName = client.Username
	}
	if guild == nil || myMember == nil || myMember.Grade > 1 {
		errCode = 1
	} else {
		_ = gm.charRepo.SetAcademyNotify(guild.ID, senderName, notify)
		now := time.Now()
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_NOTIFY_CMD)
		cmd.WriteInt32(int32(now.Unix()))
		writeGuildTM(cmd, now)
		cmd.WriteString(senderName, 20)
		nBytes := []byte(notify)
		cmd.WriteUint16(uint16(len(nBytes)))
		cmd.WriteBytes(nBytes)
		gm.BroadcastToAcademy(guild.ID, cmd, 0)
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_NOTIFY_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademyGuildInvite promueve a un alumno al gremio formal (0x9829).
func (gm *GuildManager) HandleAcademyGuildInvite(client *network.Client, targetName string) {
	var errCode uint16
	guild, myMember, _ := gm.charRepo.GetGuildByCharID(client.CharacterID)
	if guild == nil || myMember == nil || myMember.Grade > 1 {
		errCode = 1
	} else {
		targetKey := strings.ToLower(strings.TrimSpace(targetName))
		gm.mu.Lock()
		targetPlayer, isOnline := gm.onlineByName[targetKey]
		if isOnline && targetPlayer != nil {
			gm.pendingAcadPromote[targetPlayer.CharID] = &GuildPendingInvite{
				GuildID:         guild.ID,
				GuildName:       guild.Name,
				InviterCharID:   client.CharacterID,
				InviterCharName: myMember.CharName,
				ExpiresAt:       time.Now().Add(30 * time.Second),
			}
		}
		gm.mu.Unlock()
		if isOnline && targetPlayer != nil && targetPlayer.Client != nil {
			req := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_GUILD_JOIN_REQ)
			req.WriteString(guild.Name, 16)
			req.WriteString(myMember.CharName, 20)
			_ = targetPlayer.Client.SendPacket(req)
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_GUILD_INVITE_ACK)
	resp.WriteString(targetName, 20)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademyGuildJoinAck respuesta a la promoción a miembro de gremio (0x982C).
// Struct oficial PDB: PROTO_NC_GUILD_ACADEMY_MEMBER_GUILD_JOIN_ACK (37 bytes: GuildName[16], sInviteSourceCharID[20], JoinAck[1])
func (gm *GuildManager) HandleAcademyGuildJoinAck(client *network.Client, guildName, inviteSource string, isAccept byte) {
	charID := client.CharacterID
	gm.mu.Lock()
	inv := gm.pendingAcadPromote[charID]
	delete(gm.pendingAcadPromote, charID)
	gm.mu.Unlock()

	if isAccept != 0 && inv != nil && time.Now().Before(inv.ExpiresAt) && gm.charRepo != nil {
		if err := gm.charRepo.RaiseAcademyMember(inv.GuildID, charID, 4); err == nil {
			if ch, cErr := gm.charRepo.GetCharacterByID(charID); cErr == nil && ch != nil {
				cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_GUILD_JOIN_CMD)
				cmd.WriteString(ch.Name, 20)
				gm.BroadcastToAcademy(inv.GuildID, cmd, 0)
			}
			gm.notifyZones("wms_NC_GUILD_ACADEMY_ZONE_MEMBER_GUILD_JOIN_CMD", map[string]interface{}{
				"guild_id": inv.GuildID,
				"char_id":  charID,
			})
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_MEMBER_GUILD_JOIN_ACK)
	resp.WriteString(guildName, 16)
	resp.WriteString(inviteSource, 20)
	resp.WriteByte(isAccept)
	_ = client.SendPacket(resp)
}

// HandleAcademyGetRewardMoney consulta recompensas de dinero reales en tGuildAcademyReward (0x9831).
// Struct oficial PDB: PROTO_NC_GUILD_ACADEMY_GET_REWARD_MONEY_ACK (3 bytes header: Error[2], NumOfRewardGood[1])
func (gm *GuildManager) HandleAcademyGetRewardMoney(client *network.Client) {
	var rewards []*database.AcademyRewardData
	if gm.charRepo != nil && client.CharacterID > 0 {
		if g, _, err := gm.charRepo.GetGuildByCharID(client.CharacterID); err == nil && g != nil {
			rewards, _ = gm.charRepo.GetAcademyRewardsAll(g.ID, 1)
		} else if ac, _, err := gm.charRepo.GetAcademyByCharID(client.CharacterID); err == nil && ac != nil {
			rewards, _ = gm.charRepo.GetAcademyRewardsAll(ac.GuildID, 1)
		}
	}
	if len(rewards) > 255 {
		rewards = rewards[:255]
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_GET_REWARD_MONEY_ACK)
	resp.WriteUint16(0) // Error
	resp.WriteByte(byte(len(rewards)))
	for _, rw := range rewards {
		resp.WriteUint16(uint16(rw.Level))
		resp.WriteUint64(uint64(rw.Value))
	}
	_ = client.SendPacket(resp)
}

// HandleAcademyGetRewardItem consulta recompensas de ítems reales en tGuildAcademyReward (0x9835).
// Struct oficial PDB: PROTO_NC_GUILD_ACADEMY_GET_REWARD_ITEM_ACK (3 bytes header: Error[2], NumOfRewardGood[1])
func (gm *GuildManager) HandleAcademyGetRewardItem(client *network.Client) {
	var rewards []*database.AcademyRewardData
	if gm.charRepo != nil && client.CharacterID > 0 {
		if g, _, err := gm.charRepo.GetGuildByCharID(client.CharacterID); err == nil && g != nil {
			rewards, _ = gm.charRepo.GetAcademyRewardsAll(g.ID, 2)
		} else if ac, _, err := gm.charRepo.GetAcademyByCharID(client.CharacterID); err == nil && ac != nil {
			rewards, _ = gm.charRepo.GetAcademyRewardsAll(ac.GuildID, 2)
		}
	}
	if len(rewards) > 255 {
		rewards = rewards[:255]
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_GET_REWARD_ITEM_ACK)
	resp.WriteUint16(0) // Error
	resp.WriteByte(byte(len(rewards)))
	for _, rw := range rewards {
		resp.WriteUint16(uint16(rw.Level))
		resp.WriteUint16(uint16(rw.ItemID))
		resp.WriteUint16(uint16(rw.Value))
	}
	_ = client.SendPacket(resp)
}

// HandleAcademySetRewardMoney fija recompensa monetaria (wrapper legacy).
func (gm *GuildManager) HandleAcademySetRewardMoney(client *network.Client, money uint64) {
	gm.HandleAcademySetRewardMoneyEntries(client, []AcademyRewardMoneyInput{{Level: 20, Money: int64(money)}})
}

// HandleAcademySetRewardMoneyEntries persiste entradas de PROTO_NC_GUILD_ACADEMY_SET_REWARD_MONEY_REQ (0x9839).
func (gm *GuildManager) HandleAcademySetRewardMoneyEntries(client *network.Client, entries []AcademyRewardMoneyInput) {
	var errCode uint16
	if gm.charRepo != nil && client.CharacterID > 0 {
		g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
		if err != nil || g == nil || m == nil || m.Grade > 1 {
			errCode = 1
		} else {
			for _, e := range entries {
				_ = gm.charRepo.SetAcademyReward(g.ID, e.Level, 1, e.Money, 0)
			}
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_SET_REWARD_MONEY_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademySetRewardItem fija recompensa de ítems (wrapper legacy).
func (gm *GuildManager) HandleAcademySetRewardItem(client *network.Client, itemID uint16) {
	gm.HandleAcademySetRewardItemEntries(client, []AcademyRewardItemInput{{Level: 20, ItemID: int(itemID), Count: 1}})
}

// HandleAcademySetRewardItemEntries persiste entradas de PROTO_NC_GUILD_ACADEMY_SET_REWARD_ITEM_REQ (0x983D).
func (gm *GuildManager) HandleAcademySetRewardItemEntries(client *network.Client, entries []AcademyRewardItemInput) {
	var errCode uint16
	if gm.charRepo != nil && client.CharacterID > 0 {
		g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
		if err != nil || g == nil || m == nil || m.Grade > 1 {
			errCode = 1
		} else {
			for _, e := range entries {
				cnt := e.Count
				if cnt <= 0 {
					cnt = 1
				}
				_ = gm.charRepo.SetAcademyReward(g.ID, e.Level, 2, cnt, e.ItemID)
			}
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_SET_REWARD_ITEM_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademyClearRewardMoney limpia recompensas de dinero en tGuildAcademyReward (0x9841).
func (gm *GuildManager) HandleAcademyClearRewardMoney(client *network.Client) {
	var errCode uint16
	if gm.charRepo != nil && client.CharacterID > 0 {
		g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
		if err != nil || g == nil || m == nil || m.Grade > 1 {
			errCode = 1
		} else if existing, _ := gm.charRepo.GetAcademyRewardsAll(g.ID, 1); len(existing) > 0 {
			for _, rw := range existing {
				_ = gm.charRepo.DelAcademyReward(g.ID, rw.Level, 1)
			}
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_CLEAR_REWARD_MONEY_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademyClearRewardItem limpia recompensas de ítems en tGuildAcademyReward (0x9845).
func (gm *GuildManager) HandleAcademyClearRewardItem(client *network.Client) {
	var errCode uint16
	if gm.charRepo != nil && client.CharacterID > 0 {
		g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
		if err != nil || g == nil || m == nil || m.Grade > 1 {
			errCode = 1
		} else if existing, _ := gm.charRepo.GetAcademyRewardsAll(g.ID, 2); len(existing) > 0 {
			for _, rw := range existing {
				_ = gm.charRepo.DelAcademyReward(g.ID, rw.Level, 2)
			}
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_CLEAR_REWARD_ITEM_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademyGetGraduate consulta alumnos graduados reales en tGuildAcademyGraduate (0x9849).
// Struct oficial PDB: PROTO_NC_GUILD_ACADEMY_GET_GRADUATE_ACK (67 bytes + N * 103 EACH_GRADUATE_DATA)
func (gm *GuildManager) HandleAcademyGetGraduate(client *network.Client) {
	charID := client.CharacterID
	guild, _, _ := gm.charRepo.GetGuildByCharID(charID)
	var grads []*database.AcademyGraduateData
	var guildNo uint32
	var guildName string
	guildMakeDate := time.Now()
	if guild != nil {
		guildNo = uint32(guild.ID)
		guildName = guild.Name
		if !guild.CreateDate.IsZero() {
			guildMakeDate = guild.CreateDate
		}
		grads, _ = gm.charRepo.GetAcademyGraduatesDetailed(guild.ID)
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_GET_GRADUATE_ACK)
	resp.WriteUint16(0)                       // Error (2B)
	resp.WriteByte(0x03)                      // PartMask (1B)
	resp.WriteUint32(guildNo)                 // nGuildNo (4B)
	resp.WriteString(guildName, 16)           // sGuildName (16B)
	resp.WriteInt32(int32(guildMakeDate.Unix()))
	writeGuildTM(resp, guildMakeDate)         // tm_dGuildMakeDate (36B)
	resp.WriteUint16(uint16(len(grads)))      // nAllGraduateCount (2B)
	resp.WriteUint16(uint16(len(grads)))      // NumOfEachGraduateData (2B)
	for _, gr := range grads {
		resp.WriteString(gr.CharName, 20)
		resp.WriteByte(gr.Class)
		resp.WriteByte(gr.JoinLevel)
		resp.WriteInt32(int32(gr.JoinDate.Unix()))
		writeGuildTM(resp, gr.JoinDate)
		resp.WriteByte(gr.GraduateLevel)
		resp.WriteInt32(int32(gr.GraduateDate.Unix()))
		writeGuildTM(resp, gr.GraduateDate)
	}
	_ = client.SendPacket(resp)
}

// HandleAcademyGetRankingList consulta el ranking real de academias desde tGuildAcademyRanking (0x984D).
// Struct oficial PDB: PROTO_NC_GUILD_ACADEMY_GET_RANKING_LIST_ACK (51 bytes + N * 44 GUILD_ACADEMY_EACH_RANKING_DATA)
func (gm *GuildManager) HandleAcademyGetRankingList(client *network.Client) {
	now := time.Now()
	var rankings []*database.AcademyRankingData
	if gm.charRepo != nil {
		rankings, _ = gm.charRepo.GetAcademyRankingList(1)
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_GET_RANKING_LIST_ACK)
	resp.WriteUint16(0)                    // Error (2B)
	resp.WriteByte(0x03)                   // PartMask (1B)
	resp.WriteInt32(int32(now.Unix()))     // dAggregationDate (4B)
	writeGuildTM(resp, now)                // tm_dAggregationDate (36B)
	resp.WriteUint32(uint32(len(rankings))) // nAllRankingCount (4B)
	resp.WriteUint32(uint32(len(rankings))) // NumOfEachRankingData (4B)
	for _, rk := range rankings {
		resp.WriteUint32(rk.Ranking)
		resp.WriteString(rk.GuildName, 16)
		resp.WriteString(rk.MasterName, 20)
		resp.WriteUint32(rk.Point)
	}
	_ = client.SendPacket(resp)
}

// HandleAcademySetMaster nombra al director de la academia en tGuildAcademy (0x9859).
// Struct oficial PDB: PROTO_NC_GUILD_ACADEMY_SET_MASTER_ACK (2 bytes: Error[2])
func (gm *GuildManager) HandleAcademySetMaster(client *network.Client, newMasterName string) {
	var errCode uint16
	if gm.charRepo != nil && client.CharacterID > 0 {
		g, m, err := gm.charRepo.GetGuildByCharID(client.CharacterID)
		targetCh, cErr := gm.charRepo.GetCharacterByName(newMasterName)
		if err != nil || g == nil || m == nil || m.Grade != 0 || cErr != nil || targetCh == nil {
			errCode = 1
		} else if sErr := gm.charRepo.SetAcademyMaster(g.ID, targetCh.ID); sErr != nil {
			errCode = 1
		} else {
			cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_SET_MASTER_CMD)
			cmd.WriteString(targetCh.Name, 20)
			gm.BroadcastToAcademy(g.ID, cmd, 0)
			gm.BroadcastToGuild(g.ID, cmd, 0)
		}
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_SET_MASTER_ACK)
	resp.WriteUint16(errCode)
	_ = client.SendPacket(resp)
}

// HandleAcademyMemberLevelUp procesa el leveo de un aprendiz: suma puntos (GuildAcademyLevelUp.shn),
// difunde buff de academia (GuildAcademy.shn) a ZoneService y gradúa al nivel 60.
func (gm *GuildManager) HandleAcademyMemberLevelUp(charID int, newLevel byte) {
	if gm.charRepo == nil || charID <= 0 {
		return
	}
	ac, _, err := gm.charRepo.GetAcademyByCharID(charID)
	if err != nil || ac == nil {
		return
	}
	var pts, buffSec uint32
	var buffName string
	if gm.shnCat != nil {
		if p, bt, ok := gm.shnCat.AcademyLevelUpReward(uint16(newLevel)); ok {
			pts, buffSec = p, bt
		}
		buffName = gm.shnCat.AcademyConfig.BuffName
	}
	if pts > 0 {
		_ = gm.charRepo.SetAcademyMemberLevelUp(ac.GuildID, charID, int(pts))
	}
	if buffName != "" && buffSec > 0 {
		gm.notifyZones("wms_NC_GUILD_ACADEMY_ZONE_GUILD_BUFF_CMD", map[string]interface{}{
			"guild_id":  ac.GuildID,
			"buff_name": buffName,
			"buff_sec":  int(buffSec),
		})
	}
	if newLevel >= 60 {
		_ = gm.charRepo.SetAcademyGraduate(ac.GuildID, charID)
	}
}

// HandleAcademyHistoryList consulta el historial de la academia en tGuildHistory (0x988F).
// Struct oficial PDB: PROTO_NC_GUILD_ACADEMY_HISTORY_LIST_ACK (8 bytes + N * 32 GUILD_HISTORY)
func (gm *GuildManager) HandleAcademyHistoryList(client *network.Client) {
	charID := client.CharacterID
	guild, _, err := gm.charRepo.GetGuildByCharID(charID)
	var history []*database.GuildHistoryData
	if err == nil && guild != nil {
		history, _ = gm.charRepo.GetGuildHistory(guild.ID)
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_HISTORY_LIST_ACK)
	writeGuildHistoryEntries(resp, history)
	_ = client.SendPacket(resp)
}
