package zone

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

const xelionMonsterpediaSyncOpCode uint16 = (63 << 10) | 3 // 0xFC03 (S2C)

type monsterpediaJSONConfig struct {
	Mobs []struct {
		ID uint16 `json:"id"`
	} `json:"mobs"`
}

type monsterpediaNewlySeen struct {
	MobID uint16 `json:"mobId"`
	Name  string `json:"name"`
	Ts    int64  `json:"ts"`
}

type monsterpediaPushPayload struct {
	Seen      []database.MonsterpediaEntry `json:"seen"`
	NewlySeen *monsterpediaNewlySeen       `json:"newlySeen,omitempty"`
}

var (
	monsterpediaCatalogOnce sync.Once
	monsterpediaCatalogIDs  map[uint16]bool
)

func loadMonsterpediaCatalogIDs() map[uint16]bool {
	monsterpediaCatalogOnce.Do(func() {
		monsterpediaCatalogIDs = make(map[uint16]bool)
		candidates := []string{
			"data/World/Mob/Monsterpedia.json",
			"../data/World/Mob/Monsterpedia.json",
			"../../data/World/Mob/Monsterpedia.json",
			"../../../data/World/Mob/Monsterpedia.json",
		}
		for _, p := range candidates {
			raw, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			var cfg monsterpediaJSONConfig
			if err := json.Unmarshal(raw, &cfg); err != nil {
				log.Printf("[Zone][Monsterpedia] Error parseando %s: %v", p, err)
				return
			}
			for _, m := range cfg.Mobs {
				monsterpediaCatalogIDs[m.ID] = true
			}
			return
		}
	})
	return monsterpediaCatalogIDs
}

// recordMonsterpediaSeenOnTarget registra al mob como visto (killDelta=0) al hacerle click (0x2401),
// actualiza en vivo la UI Ultralight vía 0xFC03 y dispara el aviso discreto inferior.
func (h *Handler) recordMonsterpediaSeenOnTarget(player *ZonePlayer, mob *ZoneMonster) {
	if player == nil || player.Char == nil || player.Char.AccountID <= 0 || mob == nil {
		return
	}

	catalog := loadMonsterpediaCatalogIDs()
	if len(catalog) == 0 || !catalog[mob.MobID] {
		return
	}

	mr, ok := h.charRepo.(database.MonsterpediaRepository)
	if !ok || mr == nil {
		return
	}

	if player.MonsterpediaSeen == nil {
		player.MonsterpediaSeen = make(map[uint16]bool)
		if entries, err := mr.GetMonsterpediaByUser(player.Char.AccountID); err == nil {
			for _, entry := range entries {
				player.MonsterpediaSeen[entry.MobID] = true
			}
		}
	}

	if player.MonsterpediaSeen[mob.MobID] {
		return
	}

	if err := mr.RecordMonsterpediaSeen(player.Char.AccountID, mob.MobID, 0); err != nil {
		log.Printf("[Zone][Monsterpedia] Error registrando mob %d para cuenta %d: %v",
			mob.MobID, player.Char.AccountID, err)
		return
	}

	player.MonsterpediaSeen[mob.MobID] = true

	if player.Client == nil {
		return
	}

	seen, err := mr.GetMonsterpediaByUser(player.Char.AccountID)
	if err != nil || seen == nil {
		seen = make([]database.MonsterpediaEntry, 0, len(player.MonsterpediaSeen))
		for id := range player.MonsterpediaSeen {
			seen = append(seen, database.MonsterpediaEntry{MobID: id, KillCount: 0})
		}
	}

	database.EnrichMonsterpediaEntries(seen)

	mobName := mob.Name
	if mobName == "" {
		mobName = mob.InxName
	}
	if mobName == "" {
		mobName = fmt.Sprintf("Monstruo #%d", mob.MobID)
	}

	raw, err := json.Marshal(monsterpediaPushPayload{
		Seen: seen,
		NewlySeen: &monsterpediaNewlySeen{
			MobID: mob.MobID,
			Name:  mobName,
			Ts:    time.Now().UnixMilli(),
		},
	})
	if err != nil {
		return
	}

	pw := protocol.NewPacketWriter(xelionMonsterpediaSyncOpCode)
	pw.WriteBytes(raw)
	_ = player.Client.SendPacket(pw)
}
