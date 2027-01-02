package zone

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/field"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// calcRemainStatPoints replica Zone.exe @ 0x0058BD10 + 0x0044A980:
//
//	remain = ExpTable[level].classStatPoints[job] - (Str + Con + Dex + Int + Men)
//
// Si CombatStore no está disponible (tests sintéticos), usa TCharacter.RedistributePoint como respaldo.
func (h *Handler) calcRemainStatPoints(player *ZonePlayer) uint8 {
	if player == nil || player.Char == nil {
		return 0
	}
	if h != nil && h.dataStore != nil && h.dataStore.CombatStore != nil {
		total := h.dataStore.CombatStore.GetTotalStatPoints(int(player.Char.Level), JobToExpTableKey(player.Char.Job)) + player.BonusStatPoints
		spent := player.Char.TCharacter.Strength +
			player.Char.TCharacter.Constitute +
			player.Char.TCharacter.Dexterity +
			player.Char.TCharacter.Intelligence +
			player.Char.TCharacter.MentalPower
		if total > spent {
			rem := total - spent
			if rem > 255 {
				return 255
			}
			return uint8(rem)
		}
	}
	if player.Char.TCharacter.RedistributePoint <= 0 {
		return 0
	}
	if player.Char.TCharacter.RedistributePoint > 255 {
		return 255
	}
	return uint8(player.Char.TCharacter.RedistributePoint)
}

// sendPlayerPrimaryBaseParam envía PROTO_NC_CHAR_BASEPARAMCHANGE_CMD (0x1034) solo para el stat primario
// modificado (0x00=Str, 0x01=Con, 0x02=Dex, 0x03=Int, 0x05=Men) con LevelParam + Alloc,
// replicando Zone.exe c_Storepure @ 0x0058B219 para mantener .base == .change (color blanco) sin equipo/buffs.
func sendPlayerPrimaryBaseParam(player *ZonePlayer, stat uint8) {
	if player == nil || player.Client == nil {
		return
	}
	var what uint8
	var baseVal uint32
	switch stat {
	case 0:
		what = 0x00
		baseVal = uint32(player.LevelParam.Strength) + uint32(player.Str)
	case 1:
		what = 0x01
		baseVal = uint32(player.LevelParam.Constitution) + uint32(player.End)
	case 2:
		what = 0x02
		baseVal = uint32(player.LevelParam.Dexterity) + uint32(player.Dex)
	case 3:
		what = 0x03
		baseVal = uint32(player.LevelParam.Intelligence) + uint32(player.Int)
	case 4:
		what = 0x05
		baseVal = uint32(player.LevelParam.MentalPower) + uint32(player.Spr)
	default:
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_BASEPARAMCHANGE_CMD)
	pw.WriteByte(1)
	pw.WriteByte(what)
	pw.WriteUint32(baseVal)
	_ = player.Client.SendPacket(pw)
}

// sendRemainStatPoints emite PROTO_NC_CHAR_STAT_REMAINPOINT_CMD (0x105B, 1 byte) con los puntos disponibles
// (Zone.exe @ 0x0058BD10; Fiesta.bin.c L27051: dat_a8cd24 = *v3).
func (h *Handler) sendRemainStatPoints(player *ZonePlayer) {
	if player == nil || player.Client == nil || player.Char == nil {
		return
	}
	remainCmd := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_STAT_REMAINPOINT_CMD)
	remainCmd.WriteUint8(h.calcRemainStatPoints(player))
	_ = player.Client.SendPacket(remainCmd)
}

// handleCharStatIncPointReq implementa PROTO_NC_CHAR_STAT_INCPOINT_REQ (0x105C).
// Incrementa el atributo solicitado (0=Str, 1=Con, 2=Dex, 3=Int, 4=Men), persiste mediante CALL p_Char_StatPoint_Inc y audita en GameLog Tipo 2.
func (h *Handler) handleCharStatIncPointReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	stat, err := pkt.Reader.ReadUint8()
	if err != nil {
		return
	}

	if stat > 4 || h.calcRemainStatPoints(player) == 0 {
		failAck := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_STAT_INCPOINTFAIL_ACK)
		failAck.WriteUint8(stat)
		_ = client.SendPacket(failAck)
		return
	}

	oldSnap := snapshotPlayerParams(player)

	if player.Char.TCharacter.RedistributePoint > 0 {
		player.Char.TCharacter.RedistributePoint--
	}
	switch stat {
	case 0:
		player.Char.TCharacter.Strength++
		player.Str = byte(player.Char.TCharacter.Strength)
	case 1:
		player.Char.TCharacter.Constitute++
		player.End = byte(player.Char.TCharacter.Constitute)
	case 2:
		player.Char.TCharacter.Dexterity++
		player.Dex = byte(player.Char.TCharacter.Dexterity)
	case 3:
		player.Char.TCharacter.Intelligence++
		player.Int = byte(player.Char.TCharacter.Intelligence)
	case 4:
		player.Char.TCharacter.MentalPower++
		player.Spr = byte(player.Char.TCharacter.MentalPower)
	}

	_ = h.charRepo.IncStatPoint(player.Char.ID, stat)

	// Recalcular FreeStatTable, MaxHP/MaxSP y notificar .base (0x1034) + todos los derivados y Estado Libre (0x1035)
	player.RecalculateBaseVitals(h.dataStore)
	sendPlayerPrimaryBaseParam(player, stat)
	sendPlayerParamDiffs(player, oldSnap)
	h.sendPlayerHPUpdate(player)
	h.sendPlayerSPUpdate(player)

	// Auditoría oficial en GameLog Tipo 2
	if h.gameLogDispatcher != nil {
		mapName := ""
		if player.CurrentMap != nil {
			mapName = player.CurrentMap.MapID
		}
		x, y := player.GetPosition()
		h.gameLogDispatcher.EnqueueType2(2, player.Char.ID, mapName, x, y, 0, int(stat), player.Char.TCharacter.RedistributePoint)
	}

	sucAck := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_STAT_INCPOINTSUC_ACK)
	sucAck.WriteUint8(stat)
	_ = client.SendPacket(sucAck)

	h.sendRemainStatPoints(player)
}

// handleCharStatDecPointReq implementa PROTO_NC_CHAR_STAT_DECPOINT_REQ (0x1062).
// Decrementa el atributo indicado, persiste mediante CALL p_Char_StatPoint_Dec y audita en GameLog Tipo 2.
func (h *Handler) handleCharStatDecPointReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	stat, err := pkt.Reader.ReadUint8()
	if err != nil {
		return
	}

	sendDecFail := func() {
		failAck := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_STAT_DECPOINTFAIL_ACK)
		failAck.WriteUint8(stat)
		_ = client.SendPacket(failAck)
	}
	if stat > 4 {
		sendDecFail()
		return
	}

	oldSnap := snapshotPlayerParams(player)

	switch stat {
	case 0:
		if player.Char.TCharacter.Strength <= 0 {
			sendDecFail()
			return
		}
		player.Char.TCharacter.Strength--
		player.Str = byte(player.Char.TCharacter.Strength)
	case 1:
		if player.Char.TCharacter.Constitute <= 0 {
			sendDecFail()
			return
		}
		player.Char.TCharacter.Constitute--
		player.End = byte(player.Char.TCharacter.Constitute)
	case 2:
		if player.Char.TCharacter.Dexterity <= 0 {
			sendDecFail()
			return
		}
		player.Char.TCharacter.Dexterity--
		player.Dex = byte(player.Char.TCharacter.Dexterity)
	case 3:
		if player.Char.TCharacter.Intelligence <= 0 {
			sendDecFail()
			return
		}
		player.Char.TCharacter.Intelligence--
		player.Int = byte(player.Char.TCharacter.Intelligence)
	case 4:
		if player.Char.TCharacter.MentalPower <= 0 {
			sendDecFail()
			return
		}
		player.Char.TCharacter.MentalPower--
		player.Spr = byte(player.Char.TCharacter.MentalPower)
	default:
		sendDecFail()
		return
	}

	player.Char.TCharacter.RedistributePoint++
	_ = h.charRepo.DecStatPoint(player.Char.ID, stat)

	player.RecalculateBaseVitals(h.dataStore)
	sendPlayerPrimaryBaseParam(player, stat)
	sendPlayerParamDiffs(player, oldSnap)
	h.sendPlayerHPUpdate(player)
	h.sendPlayerSPUpdate(player)

	if h.gameLogDispatcher != nil {
		mapName := ""
		if player.CurrentMap != nil {
			mapName = player.CurrentMap.MapID
		}
		x, y := player.GetPosition()
		h.gameLogDispatcher.EnqueueType2(2, player.Char.ID, mapName, x, y, 0, int(stat), player.Char.TCharacter.RedistributePoint)
	}

	sucAck := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_STAT_DECPOINTSUC_ACK)
	sucAck.WriteUint8(stat)
	_ = client.SendPacket(sucAck)

	h.sendRemainStatPoints(player)
}

// CanPromoteToClass valida la transición estricta del árbol oficial de clases de Fiesta Online (27 clases):
// no permite mezclar ramas ni saltear tiers (solo permite avanzar al siguiente tier directo de la misma rama).
func CanPromoteToClass(currentJob, targetJob byte) bool {
	switch currentJob {
	// Rama Fighter: 1(fig) -> 2(cfig) -> 3(war) -> 4(gla) | 5(kni)
	case 1:
		return targetJob == 2
	case 2:
		return targetJob == 3
	case 3:
		return targetJob == 4 || targetJob == 5

	// Rama Cleric: 6(cle) -> 7(hcle) -> 8(pal) -> 9(hol) | 10(gua)
	case 6:
		return targetJob == 7
	case 7:
		return targetJob == 8
	case 8:
		return targetJob == 9 || targetJob == 10

	// Rama Archer: 11(arc) -> 12(harc) -> 13(sco) -> 14(sha) | 15(ran)
	case 11:
		return targetJob == 12
	case 12:
		return targetJob == 13
	case 13:
		return targetJob == 14 || targetJob == 15

	// Rama Mage: 16(mag) -> 17(wmag) -> 18(enc) -> 19(warl) | 20(wiz)
	case 16:
		return targetJob == 17
	case 17:
		return targetJob == 18
	case 18:
		return targetJob == 19 || targetJob == 20

	// Rama Trickster/Joker: 21(jok) -> 22(chs) -> 23(cru) -> 24(cls) | 25(ass)
	case 21:
		return targetJob == 22
	case 22:
		return targetJob == 23
	case 23:
		return targetJob == 24 || targetJob == 25

	// Rama Crusader/Sentinel: 26(sen) -> 27(sav)
	case 26:
		return targetJob == 27
	default:
		return false
	}
}

// ParseClassArg resuelve un ID numérico (1..27), acPrefix oficial (fig..sav) o nombre de clase a su Job ID oficial.
func ParseClassArg(raw string) (byte, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if id, err := strconv.Atoi(s); err == nil {
		if id >= 1 && id <= 27 {
			return byte(id), true
		}
		return 0, false
	}
	low := strings.ToLower(s)
	aliases := map[string]byte{
		"warlock":   19,
		"trickster": 21,
		"crusader":  26,
	}
	if id, ok := aliases[low]; ok {
		return id, true
	}
	for id := byte(1); id <= 27; id++ {
		if strings.EqualFold(JobToExpTableKey(id), low) || strings.EqualFold(JobToClassName(id), low) {
			return id, true
		}
	}
	return 0, false
}

// promotePlayerClass ejecuta la promoción oficial de clase replicando Zone.exe @ 0x00452220..0x00452360:
//   - Valida árbol estricto con CanPromoteToClass
//   - Persiste vía p_Char_ChangeClass (ChangeCharacterClass)
//   - Recalcula ClassParam, equipo/opciones y FreeBonus
//   - Emite PROTO_NC_CHAR_PROMOTE_ACK (0x1059, 1B), broadcast PROTO_NC_CHAR_SOMEONEPROMOTE_CMD (0x105A, 3B),
//     PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD (0x1035) y PROTO_NC_CHAR_STAT_REMAINPOINT_CMD (0x105B).
func (h *Handler) promotePlayerClass(player *ZonePlayer, newClass byte) error {
	if player == nil || player.Char == nil {
		return fmt.Errorf("player unavailable")
	}
	oldClass := player.Char.Job
	if !CanPromoteToClass(oldClass, newClass) {
		return fmt.Errorf("invalid class promotion: %s(%d) -> %s(%d) (must advance strictly 1 tier within the same branch)",
			JobToClassName(oldClass), oldClass, JobToClassName(newClass), newClass)
	}

	oldSnap := snapshotPlayerParams(player)

	player.Char.Job = newClass
	player.Char.TCharacter.Class = newClass
	if h.charRepo != nil {
		if err := h.charRepo.ChangeCharacterClass(player.Char.ID, newClass); err != nil {
			player.Char.Job = oldClass
			player.Char.TCharacter.Class = oldClass
			return fmt.Errorf("ChangeCharacterClass failed: %w", err)
		}
	}

	if h.classStore != nil {
		if lp, ok := h.classStore.GetParam(JobToClassName(newClass), int(player.Char.Level)); ok && lp != nil {
			player.LevelParam = *lp
		}
	}
	h.recalcPlayerEquipStatsFromDB(player)
	player.RecalculateBaseVitals(h.dataStore)
	if player.Char.CurHP > int(player.EffectiveMaxHP()) {
		player.Char.CurHP = int(player.EffectiveMaxHP())
	}
	if player.Char.CurSP > int(player.EffectiveMaxSP()) {
		player.Char.CurSP = int(player.EffectiveMaxSP())
	}

	// 1. PROTO_NC_CHAR_PROMOTE_ACK (0x1059, 1B payload: newclass) — Zone.exe @ 0x00452220
	if player.Client != nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_PROMOTE_ACK)
		ack.WriteByte(newClass)
		_ = player.Client.SendPacket(ack)
	}

	// 2. PROTO_NC_CHAR_SOMEONEPROMOTE_CMD (0x105A, 3B payload: handle(2) + newclass(1)) — Zone.exe @ 0x00452310
	if player.CurrentMap != nil {
		bc := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_SOMEONEPROMOTE_CMD)
		bc.WriteUint16(player.MapObjectID)
		bc.WriteByte(newClass)
		player.CurrentMap.Broadcast(bc, player.MapObjectID)
	}

	// 3. PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD (0x1035) + HP/SP — Zone.exe @ 0x004522CD
	sendPlayerParamDiffs(player, oldSnap)
	h.sendPlayerHPUpdate(player)
	h.sendPlayerSPUpdate(player)

	// 4. PROTO_NC_CHAR_STAT_REMAINPOINT_CMD (0x105B) — Zone.exe @ 0x004522D1 -> 0x0058BD10
	h.sendRemainStatPoints(player)

	return nil
}

// sendCharDeadMenu envía PROTO_NC_CHAR_DEADMENU_CMD (0x104D, 9 bytes) para abrir la ventana de resurrección,
// dispara actores oficiales sasa_Act_Killed (SelfRevive, PartyRecharge, DeadlyBlessing, DotDieDamage)
// y limpia los AbStates que no sobreviven a la muerte según AbStateSaveTypeInfo.shn (IsSaveDie == 0).
func sendCharDeadMenu(p *ZonePlayer) {
	if p == nil {
		return
	}
	protectedByDeadlyBlessing := HasDeadlyBlessing(p)
	if p.CurrentMap != nil {
		p.CurrentMap.NotifyObjectDied(0, p.MapObjectID)
	}
	if p.CurrentMap != nil && p.CurrentMap.handler != nil {
		TriggerPlayerKilledAbStateActors(p.CurrentMap.handler, p.CurrentMap, p)
		p.CurrentMap.handler.onPlayerKQKnockDown(p)
		if !protectedByDeadlyBlessing {
			p.CurrentMap.handler.clearPlayerAbStatesOnDie(p)
		}
	}
	if p.Client == nil {
		return
	}
	pkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_DEADMENU_CMD)
	pkt.WriteUint32(300) // Second (300s = 5 min antes de respawn automático)
	pkt.WriteUint8(1)    // priority
	pkt.WriteUint32(0)   // eMenuType (0 = menú normal de resurrección)
	_ = p.Client.SendPacket(pkt)
}

// handleCharReviveReq implementa PROTO_NC_CHAR_REVIVE_REQ (0x104E).
// Verificado en Zone.exe sp_NC_CHAR_REVIVE_REQ (0x00452980) -> sp_ReviveReqProcess (0x00451BD0):
// restaura (MaxHP * 0x133) >> 10 (~30%), limpia debuffs y emite REVIVESAME_CMD (0x104F) o REVIVEOTHER_CMD (0x1050).
func (h *Handler) handleCharReviveReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || player.CurrentMap == nil {
		return
	}

	// Idempotencia: solo un jugador muerto (State == 3) puede revivir. Evita que REVIVE_REQ duplicados
	// (varios DEADMENU recibidos, doble click) disparen warps repetidos mientras el cliente aún carga el mapa.
	if player.State != 3 {
		return
	}

	// 1. Restaurar estado de vida: (MaxHP * 0x133) >> 10 (~30% en Zone.exe 0x00452046)
	player.State = 1 // Normal
	player.Char.CurHP = (player.MaxHP * 0x133) >> 10
	if player.Char.CurHP <= 0 {
		player.Char.CurHP = 50
	}
	player.IsAutoAttacking = false
	player.TargetHandle = 0

	// Limpiar debuffs / estados incapacitantes al revivir
	for id, st := range player.ActiveStates {
		if st != nil && (st.IsDebuff || st.IsStun || st.IsRoot || st.IsSilence) {
			player.RemoveAbState(id)
		}
	}

	// 2. Resolver mapa y coordenadas de respawn desde FieldList.json (nunca vacío)
	targetMapName, spawnX, spawnY := h.resolveReviveDestination(player)

	// 3. Traslado: si es el mismo mapa, revivir in-place con REVIVESAME_CMD (0x104F) + broadcast AOI
	// sin disparar sendInGameChunk; si es otro mapa, usar WarpPlayer (y fallback a REVIVESAME_CMD si se rechaza).
	sendReviveSame := func(x, y int) {
		sameCmd := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_REVIVESAME_CMD)
		sameCmd.WriteUint16(h.resolveClientMapID(player.CurrentMap.MapID, player.CurrentMap.ID))
		sameCmd.WriteInt32(int32(x))
		sameCmd.WriteInt32(int32(y))
		_ = client.SendPacket(sameCmd)
	}

	if strings.EqualFold(targetMapName, player.CurrentMap.MapID) {
		oldMap := player.CurrentMap
		// Despawnear el cadáver del AOI viejo (oldX, oldY) con PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E)
		// y removerlo de la grilla antes de enviar REVIVESAME_CMD (paridad Zone.exe sp_ReviveReqProcess).
		// Cuando el cliente termine de recargar el mismo mapa y envíe PROTO_NC_MAP_LOGINCOMPLETE_CMD (0x1803),
		// AddPlayer(player) lo re-insertará limpiamente en (spawnX, spawnY) y enviará 0x1C06 solo al AOI nuevo.
		oldMap.RemovePlayer(player)

		player.Char.XPos = spawnX
		player.Char.YPos = spawnY
		player.Char.TCharacterState.XPos = spawnX
		player.Char.TCharacterState.YPos = spawnY
		if h.charRepo != nil {
			_ = h.charRepo.SaveCharLocation(player.Char.ID, oldMap.MapID, spawnX, spawnY, player.Rotation)
		}
		sendReviveSame(spawnX, spawnY)
	} else if !h.WarpPlayer(player, targetMapName, spawnX, spawnY, player.Rotation) {
		// Warp rechazado (p. ej. condición de nivel): revivir en el lugar con REVIVESAME_CMD (0x104F, 10 bytes).
		sendReviveSame(player.Char.XPos, player.Char.YPos)
	}

	// 4. Sincronizar barra de vida al cliente
	hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
	hpCmd.WriteUint32(uint32(player.Char.CurHP))
	hpCmd.WriteUint16(player.NextHPChangeOrder())
	_ = client.SendPacket(hpCmd)
}

// resolveReviveDestination determina el mapa y coordenadas de resurrección según FieldList.json.
// Orden de resolución del mapa: Respawn.City del field actual -> CurrentMap.MapID -> Char.TownName.
// Cada candidato se valida contra el FieldStore (si existe) para no devolver jamás un MapID vacío
// o inexistente, que en WarpPlayer/GetOrCreateMap caería al field de Serial 0.
// Las coordenadas salen de Respawn.Spots[0] del field cuya configuración de respawn se usó;
// si no hay spot válido y el destino es el mismo mapa, se conservan las coordenadas actuales.
func (h *Handler) resolveReviveDestination(player *ZonePlayer) (string, int, int) {
	curX, curY := player.Char.XPos, player.Char.YPos
	curMapID := ""
	if player.CurrentMap != nil {
		curMapID = strings.TrimSpace(player.CurrentMap.MapID)
	}
	townName := strings.TrimSpace(player.Char.TownName)

	valid := func(id string) bool {
		if id == "" {
			return false
		}
		if h.fieldStore == nil {
			return true
		}
		f, ok := h.fieldStore.GetField(id)
		return ok && f != nil
	}

	// Field de origen: el FieldEntry cacheado en el mapa o, si falta, el del FieldStore.
	var entry *field.FieldEntry
	if player.CurrentMap != nil {
		entry = player.CurrentMap.FieldEntry
	}
	if entry == nil && h.fieldStore != nil {
		for _, id := range []string{curMapID, townName} {
			if id == "" {
				continue
			}
			if f, ok := h.fieldStore.GetField(id); ok && f != nil {
				entry = f
				break
			}
		}
	}

	target := ""
	x, y := curX, curY
	if entry != nil {
		city := strings.TrimSpace(entry.Respawn.City)
		if valid(city) {
			target = city
			for _, spot := range entry.Respawn.Spots {
				if spot.X > 0 && spot.Y > 0 {
					x, y = spot.X, spot.Y
					break
				}
			}
		}
	}
	if target == "" {
		for _, id := range []string{curMapID, townName} {
			if valid(id) {
				target = id
				break
			}
		}
	}
	if target == "" {
		// Último recurso: mapa actual tal cual (aunque no esté en FieldList) para no caer en Serial 0.
		target = curMapID
		if target == "" {
			target = townName
		}
	}
	// Si el destino es otro mapa y no hubo spot, usar el spot de respawn propio del mapa destino.
	if (x == curX && y == curY) && !strings.EqualFold(target, curMapID) && h.fieldStore != nil {
		if f, ok := h.fieldStore.GetField(target); ok && f != nil {
			for _, spot := range f.Respawn.Spots {
				if spot.X > 0 && spot.Y > 0 {
					x, y = spot.X, spot.Y
					break
				}
			}
		}
	}
	return target, x, y
}

// handleCharRebirthCmd implementa PROTO_NC_CHAR_REBIRTH_CMD (0x1102).
func (h *Handler) handleCharRebirthCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	if player.State != 3 || !player.PendingRevive {
		return
	}

	rate := int(player.PendingReviveRate)
	player.PendingRevive = false
	player.PendingReviveRate = 0

	player.State = 1
	if rate > 0 {
		player.Char.CurHP = (player.MaxHP * rate) / 1000
	} else {
		player.Char.CurHP = player.MaxHP / 2
	}
	if player.Char.CurHP <= 0 {
		player.Char.CurHP = 50
	}
	if player.MaxHP > 0 && player.Char.CurHP > player.MaxHP {
		player.Char.CurHP = player.MaxHP
	}

	hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
	hpCmd.WriteUint32(uint32(player.Char.CurHP))
	hpCmd.WriteUint16(player.NextHPChangeOrder()) // hpchangeorder
	_ = client.SendPacket(hpCmd)
}

// handleCharRebirthRejectCmd implementa PROTO_NC_CHAR_REBIRTH_REJECT_CMD (0x1103).
func (h *Handler) handleCharRebirthRejectCmd(client *network.Client, pkt *protocol.Packet) {
	// Rechazo silencioso de resurrección de clérigo
}

// handleItemReviveItemUseCmd implementa sp_NC_ITEM_REVIVEITEMUSE_CMD (0x3039, VA 0x00417580) y sp_ReviveNow (VA 0x0057D290).
func (h *Handler) handleItemReviveItemUseCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}

	sendReviveFail := func(op uint16, errCode uint16) {
		failCmd := protocol.NewPacketWriter(op)
		failCmd.WriteUint16(errCode)
		_ = client.SendPacket(failCmd)
	}

	if player.State != 3 {
		sendReviveFail(protocol.PROTO_NC_ITEM_REVIVEITEMUSEFAIL_CMD, 0x0701)
		return
	}
	if player.CurrentMap != nil && (!player.CurrentMap.CanUseReviveItem || !CanMapRestart(player.CurrentMap)) {
		sendReviveFail(protocol.PROTO_NC_ITEM_REVIVEITEMUSEFAIL_CMD, 0x0701)
		return
	}

	if h.itemStore != nil && h.charRepo != nil {
		// 0x00417619..0x00417669: buscar ítem especial LifeDust (o fallback si no está en SHN) -> 0x482B con 0x071F / 0x071E
		reviveID, hasRevID := h.getSpecialItemID("LifeDust")
		if !hasRevID {
			sendReviveFail(protocol.PROTO_NC_SKILL_REPLYREVIVEFAIL_CMD, 0x071F)
			return
		}
		items, _ := h.charRepo.GetCharacterItems(player.Char.ID)
		var reviveItem *database.Item
		for _, it := range items {
			if it != nil && it.StorageType == 9 && it.ItemID == reviveID && it.Flags > 0 {
				reviveItem = it
				break
			}
		}
		if reviveItem == nil || !h.consumeItemUnits(player, reviveItem, 1) {
			sendReviveFail(protocol.PROTO_NC_SKILL_REPLYREVIVEFAIL_CMD, 0x071E)
			return
		}
	}

	// sp_ReviveNow(1000) (0x0057D335..0x0057D4A4):
	// restaura 100% HP/SP, emite 0x481E (unicast), 0x481F (broadcast) y aplica AbState 0x123.
	player.State = 1
	player.Char.CurHP = player.MaxHP
	if player.Char.CurHP <= 0 {
		player.Char.CurHP = 100
	}
	player.Char.CurSP = player.MaxSP

	revCmd := protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_REVIVE_CMD)
	revCmd.WriteUint32(uint32(player.Char.CurHP))
	revCmd.WriteUint32(uint32(player.Char.CurSP))
	revCmd.WriteUint32(0) // LP
	_ = client.SendPacket(revCmd)

	if player.CurrentMap != nil {
		someRev := protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_SOMEONEREVIVE_CMD)
		someRev.WriteUint16(player.MapObjectID)
		someRev.WriteUint32(uint32(player.Char.CurHP))
		someRev.WriteUint32(uint32(player.Char.CurSP))
		someRev.WriteUint32(0) // LP
		player.CurrentMap.Broadcast(someRev, 0)
	}
	abName, abDur := h.resolveAbStateDuration(0x123)
	if abDur < 5*time.Second {
		abDur = 5 * time.Second
	}
	h.applyOneAbStateToPlayer(player, 0x123, abName, 1, abDur, true, nil)
}
