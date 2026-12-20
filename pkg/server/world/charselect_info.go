package world

import (
	"encoding/json"
	"log"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Opcodes custom reservados de XelionCore (dept 63):
//   - 0xFC02 (C2S): solicitado por bridge_packets.c al entrar en CharSelectFrameWork
//   - 0xFC01 (S2C): interceptado y consumido por bridge_packets.c antes del dispatcher nativo
const (
	xelionCharSelectInfoOpCode    uint16 = (63 << 10) | 1 // 0xFC01 (S2C)
	xelionCharSelectInfoReqOpCode uint16 = (63 << 10) | 2 // 0xFC02 (C2S)
)

type charSelectCharSummary struct {
	Slot           byte   `json:"slot"`
	ID             int    `json:"id"`
	Name           string `json:"name"`
	ClassID        byte   `json:"classId"`
	Level          byte   `json:"level"`
	HP             int    `json:"hp"`
	SP             int    `json:"sp"`
	Fame           int    `json:"fame"`
	Money          int64  `json:"money"`
	Kills          int    `json:"kills"`
	MapCode        string `json:"mapCode"`
	MapName        string `json:"mapName"`
	X              int    `json:"x"`
	Y              int    `json:"y"`
	InventoryCount int    `json:"inventoryCount"`
	InventoryMax   int    `json:"inventoryMax"`
	FriendsOnline  int    `json:"friendsOnline"`
	FriendsTotal   int    `json:"friendsTotal"`
}

type charSelectExtendedPayload struct {
	Cash       int                     `json:"cash"`
	Characters []charSelectCharSummary `json:"characters"`
}

func (h *Handler) resolveMapDisplayName(townName string, mapID uint16) (string, string) {
	mapCode := strings.TrimSpace(townName)
	mapName := mapCode

	if h.dataStore != nil && h.dataStore.MapInfo != nil {
		for _, row := range h.dataStore.MapInfo.Rows {
			rowCode := strings.TrimSpace(row.GetString("MapName"))
			matched := false
			if mapCode != "" && strings.EqualFold(rowCode, mapCode) {
				matched = true
			} else if mapCode == "" && mapID > 0 && row.GetUint16("MapIndex") == mapID {
				matched = true
				mapCode = rowCode
			}
			if matched {
				if display := strings.TrimSpace(row.GetString("Name")); display != "" {
					mapName = display
				} else if rowCode != "" {
					mapName = rowCode
				}
				break
			}
		}
	}

	if mapName == "" {
		mapName = mapCode
	}
	return mapCode, mapName
}

// sendCharSelectExtendedInfo envía a la UI Ultralight el resumen extendido de los personajes
// de la cuenta (cash, mochila, HP/SP, fama, kills, spawn y amigos online) tras sendCharacterList.
func (h *Handler) sendCharSelectExtendedInfo(client *network.Client, chars []*database.Character) {
	if client == nil || !client.IsAuthenticated {
		return
	}
	if chars == nil && h.charRepo != nil {
		loaded, err := h.charRepo.GetCharactersByAccount(client.AccountID)
		if err != nil {
			return
		}
		chars = loaded
	}

	cash := 0
	if h.shopRepo != nil && client.AccountID > 0 {
		if c, err := h.shopRepo.GetCash(client.AccountID, 0); err == nil {
			cash = c
		}
	}

	summaries := make([]charSelectCharSummary, 0, len(chars))
	for _, ch := range chars {
		if ch == nil {
			continue
		}

		hp := ch.CurHP
		if hp == 0 && ch.TCharacterState.HP > 0 {
			hp = ch.TCharacterState.HP
		}
		sp := ch.CurSP
		if sp == 0 && ch.TCharacterState.SP > 0 {
			sp = ch.TCharacterState.SP
		}

		invCount := 0
		if h.charRepo != nil {
			if items, err := h.charRepo.GetItemsByStorage(ch.ID, 9); err == nil {
				invCount = len(items)
			}
		}

		friendsOnline := 0
		friendsTotal := 0
		if h.charRepo != nil {
			if friends, err := h.charRepo.GetFriends(ch.ID); err == nil {
				friendsTotal = len(friends)
				if h.partyMgr != nil && friendsTotal > 0 {
					h.partyMgr.mu.RLock()
					for _, f := range friends {
						if onlineMem, exists := h.partyMgr.onlineChars[strings.ToLower(f.CharName)]; exists && onlineMem.Client != nil {
							friendsOnline++
						}
					}
					h.partyMgr.mu.RUnlock()
				}
			}
		}

		mapCode, mapName := h.resolveMapDisplayName(ch.TownName, ch.Map)

		summaries = append(summaries, charSelectCharSummary{
			Slot:           ch.Slot,
			ID:             ch.ID,
			Name:           ch.Name,
			ClassID:        ch.Job,
			Level:          ch.Level,
			HP:             hp,
			SP:             sp,
			Fame:           ch.TCharacterState.Fame,
			Money:          ch.TCharacterState.Money,
			Kills:          ch.TCharacterState.PKCount,
			MapCode:        mapCode,
			MapName:        mapName,
			X:              ch.XPos,
			Y:              ch.YPos,
			InventoryCount: invCount,
			InventoryMax:   96,
			FriendsOnline:  friendsOnline,
			FriendsTotal:   friendsTotal,
		})
	}

	payload, err := json.Marshal(charSelectExtendedPayload{
		Cash:       cash,
		Characters: summaries,
	})
	if err != nil {
		log.Printf("[World][%s] Error marshaling charselect extended info: %v", client.RemoteAddr(), err)
		return
	}

	pw := protocol.NewPacketWriter(xelionCharSelectInfoOpCode)
	pw.WriteBytes(payload)
	_ = client.SendPacket(pw)
}
