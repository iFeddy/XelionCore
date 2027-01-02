package world

import (
	"fmt"
	"log"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/s2s"
)

// S2SSink define el canal vivo para publicar eventos wms_NC_* hacia nodos ZoneService conectados.
type S2SSink interface {
	Broadcast(ev s2s.Event)
	BroadcastExceptZone(ev s2s.Event, exceptZoneNo uint16)
	SendToZone(zoneNo uint16, ev s2s.Event) bool
}

// SetS2SSink inyecta el coordinador S2S vivo en el despachador de WorldService.
func (h *Handler) SetS2SSink(sink S2SSink) {
	h.mu.Lock()
	h.s2sSink = sink
	worldID := h.worldID
	km := h.kqMgr
	h.mu.Unlock()
	if km != nil {
		km.SetS2SSink(sink, worldID)
	}
}

// BroadcastToZones publica un evento oficial wms_NC_* hacia todos los nodos ZoneService conectados.
func (h *Handler) BroadcastToZones(symbol string, payload map[string]interface{}) {
	h.mu.Lock()
	sink := h.s2sSink
	worldID := h.worldID
	h.mu.Unlock()
	if sink == nil {
		return
	}
	sink.Broadcast(s2s.Event{
		Symbol:  symbol,
		WorldID: worldID,
		Payload: payload,
	})
}

// HandleZoneEvent procesa eventos wms_NC_* recibidos en vivo desde un proceso ZoneService.
func (h *Handler) HandleZoneEvent(zoneNo uint16, ev s2s.Event) {
	switch ev.Symbol {
	case "wms_NC_MISC_S2SCONNECTION_RDY":
		log.Printf("[World][S2S] ZoneService node #%d connected for World %d", zoneNo, h.worldID)

	case "wms_NC_USER_CONNECTCUT2ZONE_CMD":
		accID, ok := s2sInt(ev.Payload, "account_id")
		if !ok {
			accID, _ = s2sInt(ev.Payload, "userNo")
		}
		charID, ok := s2sInt(ev.Payload, "char_id")
		if !ok {
			charID, _ = s2sInt(ev.Payload, "charID")
		}
		logoutType, ok := s2sInt(ev.Payload, "logout_type")
		if !ok {
			logoutType, ok = s2sInt(ev.Payload, "logoutType")
			if !ok {
				logoutType, _ = s2sInt(ev.Payload, "type")
			}
		}
		h.handleZoneLogoutSync(accID, charID, byte(logoutType))

	case "wms_NC_CT_CHARTTING_CMD", "wms_NC_MISC_START_THE_BOOM_CMD":
		msg := s2sString(ev.Payload, "message")
		if msg == "" {
			return
		}
		typ := s2sString(ev.Payload, "type")
		sender := s2sString(ev.Payload, "sender")

		// Reenviar a otros nodos ZoneService distintos al origen para coherencia multi-zona
		h.mu.Lock()
		sink := h.s2sSink
		worldID := h.worldID
		h.mu.Unlock()
		if sink != nil {
			fwdPayload := make(map[string]interface{}, len(ev.Payload)+1)
			for k, v := range ev.Payload {
				fwdPayload[k] = v
			}
			fwdPayload["inbound"] = true
			sink.BroadcastExceptZone(s2s.Event{
				Symbol:  ev.Symbol,
				WorldID: worldID,
				ZoneNo:  ev.ZoneNo,
				Payload: fwdPayload,
			}, zoneNo)
		}
		// Nota: roar/shout se entregan únicamente vía ZoneService (local + resto de zonas por BroadcastExceptZone)
		// para evitar duplicar PROTO_NC_ACT_SOMEONESHOUT_CMD por el socket de WorldService.
		_ = typ
		_ = sender
		_ = msg

	case "wms_NC_USER_CONNECTION_ZONE_CHANGE_CHAR_ID_CMD":
		charID, _ := s2sInt(ev.Payload, "char_id")
		newName := s2sString(ev.Payload, "new_name")
		if charID > 0 && newName != "" {
			h.syncCharRenameInWorld(charID, newName)
		}

	case "wms_NC_GUILD_WORLD_RENAME_ACK":
		guildID, _ := s2sInt(ev.Payload, "guild_id")
		if guildID == 0 {
			guildID, _ = s2sInt(ev.Payload, "guildID")
		}
		newName := s2sString(ev.Payload, "new_name")
		if newName == "" {
			newName = s2sString(ev.Payload, "newName")
		}
		if guildID > 0 && newName != "" && h.guildMgr != nil {
			h.guildMgr.SyncRenameCache(guildID, newName)
		}

	case "wms_NC_GUILD_WORLD_RETYPE_ACK":
		guildID, _ := s2sInt(ev.Payload, "guild_id")
		if guildID == 0 {
			guildID, _ = s2sInt(ev.Payload, "guildID")
		}
		newType, okT := s2sInt(ev.Payload, "new_type")
		if !okT {
			newType, _ = s2sInt(ev.Payload, "newType")
		}
		if guildID > 0 && h.guildMgr != nil {
			h.guildMgr.SyncRetypeCache(guildID, byte(newType))
		}

	case "wms_NC_GUILD_ZONE_WAR_KILL_CMD":
		if h.guildMgr != nil {
			killerG, _ := s2sInt(ev.Payload, "killer_guild_id")
			victimG, _ := s2sInt(ev.Payload, "victim_guild_id")
			killerGrade, _ := s2sInt(ev.Payload, "killer_grade")
			victimGrade, _ := s2sInt(ev.Payload, "victim_grade")
			victimLv, _ := s2sInt(ev.Payload, "victim_level")
			if killerG > 0 && victimG > 0 {
				h.guildMgr.RecordGuildWarKill(killerG, victimG, byte(killerGrade), byte(victimGrade), byte(victimLv))
			}
		}

	case "wms_NC_GUILD_ACADEMY_MEMBER_LEVELUP_CMD":
		if h.guildMgr != nil {
			charID, _ := s2sInt(ev.Payload, "char_id")
			newLv, _ := s2sInt(ev.Payload, "level")
			if charID > 0 && newLv > 0 {
				h.guildMgr.HandleAcademyMemberLevelUp(charID, byte(newLv))
			}
		}

	case "wms_NC_PARTY_INFORM_REQ":
		if partyNo, ok := s2sInt(ev.Payload, "party_no"); ok && partyNo > 0 {
			h.BroadcastToZones("wms_NC_PARTY_INFORM_ACK", map[string]interface{}{
				"party_no": partyNo,
				"inbound":  true,
			})
		}

	case "wms_NC_ANNOUNCE_Z2W_CMD":
		msg := s2sString(ev.Payload, "message")
		if msg == "" {
			return
		}
		annType, _ := s2sInt(ev.Payload, "type")
		h.BroadcastSystemAnnounce(byte(annType), msg)
		h.mu.Lock()
		sink := h.s2sSink
		worldID := h.worldID
		h.mu.Unlock()
		if sink != nil {
			sink.BroadcastExceptZone(s2s.Event{
				Symbol:  "wms_NC_ANNOUNCE_W2C_CMD",
				WorldID: worldID,
				ZoneNo:  ev.ZoneNo,
				Payload: map[string]interface{}{
					"type":    annType,
					"message": msg,
					"inbound": true,
				},
			}, zoneNo)
		}

	case "wms_NC_WEDDING_GM_CMD":
		cmd := s2sString(ev.Payload, "cmd")
		charName := s2sString(ev.Payload, "char")
		log.Printf("[World][S2S][WeddingGM] cmd=%s char=%s args=%s", cmd, charName, s2sString(ev.Payload, "args"))

	case "wms_NC_CT_ADD_FRIEND_CMD":
		if h.friendMgr != nil {
			charID, _ := s2sInt(ev.Payload, "char_id")
			extra, _ := s2sInt(ev.Payload, "extra_slots")
			if charID > 0 {
				h.friendMgr.SetExtraFriendSlots(charID, extra)
			}
		}

	case "wms_NC_HOLY_PROMISE_MYUPPER_REQ":
		if h.holyPromiseMgr != nil && h.charRepo != nil {
			charID, _ := s2sInt(ev.Payload, "char_id")
			if charID > 0 {
				var upCharNo int
				if hp, err := h.charRepo.GetHolyPromise(charID); err == nil && hp != nil {
					upCharNo = hp.UpCharNo
				}
				h.BroadcastToZones("wms_NC_HOLY_PROMISE_MYUPPER_ACK", map[string]interface{}{
					"char_id":    charID,
					"up_char_id": upCharNo,
				})
			}
		}

	case "wms_NC_FRIEND_SOMEONE_GET_SPECIALITEM_ZONE_CMD":
		if h.friendMgr != nil {
			charID, _ := s2sInt(ev.Payload, "char_id")
			itemID, _ := s2sInt(ev.Payload, "item_id")
			charName := s2sString(ev.Payload, "char_name")
			if charID > 0 && itemID > 0 && charName != "" {
				h.friendMgr.BroadcastSpecialItem(charID, charName, uint16(itemID))
			}
		}

	case "wms_NC_FRIEND_LEVEL_CMD":
		charID, _ := s2sInt(ev.Payload, "char_id")
		level, _ := s2sInt(ev.Payload, "level")
		classID, _ := s2sInt(ev.Payload, "class_id")
		charName := s2sString(ev.Payload, "char_name")
		if charID > 0 && level > 0 && charName != "" {
			if h.friendMgr != nil {
				h.friendMgr.BroadcastLevelUp(charID, charName, byte(level))
			}
			if h.holyPromiseMgr != nil {
				h.holyPromiseMgr.OnMemberLevelUp(charID, charName, byte(classID), byte(level), h.findOnlineClientByCharID)
			}
			if c := h.findOnlineClientByCharID(charID); c != nil {
				h.CheckAndGrantPromotionRewardsForClient(c, byte(classID), byte(level))
			}
		}

	case "wms_NC_FRIEND_MAP_CMD":
		if h.friendMgr != nil {
			charID, _ := s2sInt(ev.Payload, "char_id")
			charName := s2sString(ev.Payload, "char_name")
			mapName := s2sString(ev.Payload, "map_name")
			if charID > 0 && charName != "" && mapName != "" {
				h.friendMgr.BroadcastMapChange(charID, charName, mapName)
			}
		}

	case "wms_NC_FRIEND_CLASS_CHANGE_CMD":
		if h.friendMgr != nil {
			charID, _ := s2sInt(ev.Payload, "char_id")
			classID, _ := s2sInt(ev.Payload, "class_id")
			charName := s2sString(ev.Payload, "char_name")
			if charID > 0 && charName != "" {
				h.friendMgr.BroadcastClassChange(charID, charName, byte(classID))
			}
		}

	case "wms_NC_KQ_Z2W_MAKE_ACK", "PROTO_NC_KQ_Z2W_MAKE_ACK":
		if h.kqMgr != nil {
			handle, okH := s2sInt(ev.Payload, "handle")
			errCode, okE := s2sInt(ev.Payload, "err")
			if !okE {
				errCode, _ = s2sInt(ev.Payload, "error")
			}
			if okH {
				h.kqMgr.HandleZ2WMakeAck(uint32(handle), uint16(errCode))
			}
		}

	case "wms_NC_KQ_Z2W_END_CMD", "PROTO_NC_KQ_Z2W_END_CMD":
		if h.kqMgr != nil {
			if handle, ok := s2sInt(ev.Payload, "handle"); ok {
				h.kqMgr.HandleZ2WEndCmd(uint32(handle))
			}
		}

	case "wms_NC_MAP_REGIST_CMD", "PROTO_NC_MAP_REGIST_CMD":
		if h.zoneMapRegistry != nil {
			var maps []string
			if raw, ok := ev.Payload["maps"].([]string); ok {
				maps = raw
			} else if rawAny, ok := ev.Payload["maps"].([]interface{}); ok {
				for _, item := range rawAny {
					if s, okS := item.(string); okS {
						maps = append(maps, s)
					}
				}
			}
			h.zoneMapRegistry.RegisterZoneMaps(zoneNo, maps)
		}

	case "wms_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD", "PROTO_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD":
		if h.zoneMapRegistry != nil {
			var entries []RegisteredIndunMap
			if raw, ok := ev.Payload["induns"].([]map[string]interface{}); ok {
				for _, m := range raw {
					mapID := s2sString(m, "map_id")
					modeLv, _ := s2sInt(m, "mode_id_lv")
					idNo, _ := s2sInt(m, "id_no")
					zNo, _ := s2sInt(m, "zone_no")
					if zNo == 0 {
						zNo = int(zoneNo)
					}
					if mapID != "" {
						entries = append(entries, RegisteredIndunMap{MapID: mapID, ModeIDLv: byte(modeLv), IDNo: idNo, ZoneNo: uint16(zNo)})
					}
				}
			} else if rawAny, ok := ev.Payload["induns"].([]interface{}); ok {
				for _, item := range rawAny {
					if m, okM := item.(map[string]interface{}); okM {
						mapID := s2sString(m, "map_id")
						modeLv, _ := s2sInt(m, "mode_id_lv")
						idNo, _ := s2sInt(m, "id_no")
						zNo, _ := s2sInt(m, "zone_no")
						if zNo == 0 {
							zNo = int(zoneNo)
						}
						if mapID != "" {
							entries = append(entries, RegisteredIndunMap{MapID: mapID, ModeIDLv: byte(modeLv), IDNo: idNo, ZoneNo: uint16(zNo)})
						}
					}
				}
			}
			h.zoneMapRegistry.RegisterInstanceDungeons(zoneNo, entries)
		}

	case "wms_NC_INSTANCE_DUNGEON_RANK_SAVE_WORLD_CMD", "PROTO_NC_INSTANCE_DUNGEON_RANK_SAVE_WORLD_CMD":
		if h.indunRankStore != nil {
			mapID := s2sString(ev.Payload, "map_id")
			modeLv, _ := s2sInt(ev.Payload, "mode_id_lv")
			charID, _ := s2sInt(ev.Payload, "char_id")
			charName := s2sString(ev.Payload, "char_name")
			charClass, _ := s2sInt(ev.Payload, "char_class")
			clearSec, _ := s2sInt(ev.Payload, "clear_time_sec")
			dealt, _ := s2sInt(ev.Payload, "damage_dealt")
			taken, _ := s2sInt(ev.Payload, "damage_taken")
			healed, _ := s2sInt(ev.Payload, "healing_done")
			h.indunRankStore.SaveRecord(IndunRankRecord{
				MapID:        mapID,
				ModeIDLv:     byte(modeLv),
				CharID:       charID,
				CharName:     charName,
				CharClass:    byte(charClass),
				DamageDealt:  uint64(dealt),
				DamageTaken:  uint64(taken),
				HealingDone:  uint64(healed),
				ClearTimeSec: uint32(clearSec),
			})
		}

	case "wms_NC_INSTANCE_DUNGEON_LEVEL_SELECT_CHECK_REQ", "wms_NC_INSTANCE_DUNGEON_LEVEL_SELECT_JOIN_REQ":
		// Enrutamiento multi-nodo hacia el ZoneService propietario de target_map
		targetMap := s2sString(ev.Payload, "map_id")
		if targetMap != "" && h.zoneMapRegistry != nil && h.s2sSink != nil {
			if targetZone, ok := h.zoneMapRegistry.ResolveZoneForMap(targetMap); ok {
				echoSym := "wms_NC_INSTANCE_DUNGEON_LEVEL_SELECT_CHECK_ECHO_REQ"
				if ev.Symbol == "wms_NC_INSTANCE_DUNGEON_LEVEL_SELECT_JOIN_REQ" {
					echoSym = "wms_NC_INSTANCE_DUNGEON_LEVEL_SELECT_JOIN_ECHO_REQ"
				}
				h.s2sSink.SendToZone(targetZone, s2s.Event{
					Symbol:  echoSym,
					WorldID: h.worldID,
					ZoneNo:  targetZone,
					Payload: ev.Payload,
				})
			}
		}
	}
}

func (h *Handler) handleZoneLogoutSync(accID, charID int, logoutType byte) {
	var charName string
	var target *network.Client
	h.mu.Lock()
	if accID > 0 {
		target = h.activeClients[accID]
	}
	if target == nil && charID > 0 {
		for _, c := range h.activeClients {
			if c != nil && c.CharacterID == charID {
				target = c
				break
			}
		}
	}
	if target != nil {
		charName = target.CharName
		if logoutType == 1 {
			// Retorno a Selección de Personaje: conservar socket en WorldService pero limpiar personaje activo
			target.CharacterID = 0
			target.CharName = ""
			target.IsTransferring = false
		} else {
			if target.AccountID > 0 && h.activeClients[target.AccountID] == target {
				delete(h.activeClients, target.AccountID)
			}
			target.CharacterID = 0
			target.CharName = ""
		}
	}
	h.mu.Unlock()

	if charID > 0 {
		if h.partyMgr != nil {
			h.partyMgr.LeavePartyByCharID(charID)
		}
		if h.raidMgr != nil {
			h.raidMgr.UnregisterOnline(charID)
		}
		if h.guildMgr != nil {
			h.guildMgr.UnregisterOnline(charID)
		}
		if h.kqMgr != nil {
			h.kqMgr.UnregisterOnline(charID)
			h.kqMgr.RemovePlayer(charID)
		}
		if h.friendMgr != nil && charName != "" {
			h.friendMgr.BroadcastLogout(charID, charName)
		}
		if h.holyPromiseMgr != nil && charName != "" {
			h.holyPromiseMgr.BroadcastLogout(charID, charName, h.findOnlineClientByCharID)
		}
	}

	if target != nil && logoutType != 1 {
		target.Close()
	}
	log.Printf("[World][S2S] Zone logout sync processed (Account=%d Char=%d LogoutType=%d)", accID, charID, logoutType)
}

func (h *Handler) syncCharRenameInWorld(charID int, newName string) {
	h.mu.Lock()
	for _, c := range h.activeClients {
		if c != nil && c.CharacterID == charID {
			c.CharName = newName
		}
	}
	h.mu.Unlock()

	if h.partyMgr != nil {
		h.partyMgr.RenameOnlineChar(charID, newName)
	}
}

func (h *Handler) broadcastNonTransferring(pkt *protocol.PacketWriter) {
	h.mu.Lock()
	clients := make([]*network.Client, 0, len(h.activeClients))
	for _, c := range h.activeClients {
		if c != nil && !c.IsTransferring && c.CharacterID > 0 {
			clients = append(clients, c)
		}
	}
	h.mu.Unlock()

	for _, c := range clients {
		_ = c.SendPacket(pkt)
	}
}

func s2sString(m map[string]interface{}, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func s2sInt(m map[string]interface{}, key string) (int, bool) {
	if m == nil {
		return 0, false
	}
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case uint16:
		return int(n), true
	case uint32:
		return int(n), true
	case byte:
		return int(n), true
	case float64:
		return int(n), true
	default:
		if s, ok := v.(string); ok {
			s = strings.TrimSpace(s)
			var val int
			if _, err := fmt.Sscanf(s, "%d", &val); err == nil {
				return val, true
			}
		}
		return 0, false
	}
}
