package database

import (
	"fmt"
	"log"
	"sync"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
)

// MobServerStats expone los atributos de MobInfoServer.shn para un monstruo descubierto en la Monstruopedia.
type MobServerStats struct {
	Exp           uint32 `json:"exp"`
	AC            uint32 `json:"ac"`
	MR            uint32 `json:"mr"`
	Aggressive    bool   `json:"aggressive"`
	RaceType      uint32 `json:"raceType"`
	Rank          uint32 `json:"rank"`
	Str           uint32 `json:"str"`
	Dex           uint32 `json:"dex"`
	Con           uint32 `json:"con"`
	Int           uint32 `json:"int"`
	Men           uint32 `json:"men"`
	BleedResi     uint32 `json:"bleedResi"`
	StunResi      uint32 `json:"stunResi"`
	MoveSpeedResi uint32 `json:"moveSpeedResi"`
	FearResi      uint32 `json:"fearResi"`
}

// MonsterpediaEntry representa un monstruo visto/derrotado por cuenta en tMonsterpedia.
type MonsterpediaEntry struct {
	MobID     uint16          `json:"mobId"`
	KillCount uint32          `json:"killCount"`
	Stats     *MobServerStats `json:"stats,omitempty"`
}

// MonsterpediaRepository define las operaciones de persistencia de la Monstruopedia por cuenta.
type MonsterpediaRepository interface {
	GetMonsterpediaByUser(userNo int) ([]MonsterpediaEntry, error)
	RecordMonsterpediaSeen(userNo int, mobID uint16, killDelta uint32) error
}

var (
	mobServerStatsOnce sync.Once
	mobServerStatsMap  map[uint16]MobServerStats
)

func loadMobServerStatsMap() map[uint16]MobServerStats {
	mobServerStatsOnce.Do(func() {
		mobServerStatsMap = make(map[uint16]MobServerStats)
		candidates := []string{
			"data/MobInfoServer.shn",
			"../data/MobInfoServer.shn",
			"../../data/MobInfoServer.shn",
			"../../../data/MobInfoServer.shn",
		}
		var tbl *shn.File
		var err error
		for _, p := range candidates {
			tbl, err = shn.ReadFile(p)
			if err == nil && tbl != nil {
				break
			}
		}
		if tbl == nil {
			log.Printf("[Monsterpedia] No se pudo cargar MobInfoServer.shn: %v", err)
			return
		}
		for _, row := range tbl.Rows {
			id := uint16(row.GetUint32("ID"))
			mobServerStatsMap[id] = MobServerStats{
				Exp:           row.GetUint32("MonEXP"),
				AC:            row.GetUint32("AC"),
				MR:            row.GetUint32("MR"),
				Aggressive:    row.GetUint32("EnemyDetectType") > 0,
				RaceType:      row.GetUint32("MobRaceType"),
				Rank:          row.GetUint32("Rank"),
				Str:           row.GetUint32("Str"),
				Dex:           row.GetUint32("Dex"),
				Con:           row.GetUint32("Con"),
				Int:           row.GetUint32("Int"),
				Men:           row.GetUint32("Men"),
				BleedResi:     row.GetUint32("BloodingResi"),
				StunResi:      row.GetUint32("StunResi"),
				MoveSpeedResi: row.GetUint32("MoveSpeedResi"),
				FearResi:      row.GetUint32("FearResi"),
			}
		}
	})
	return mobServerStatsMap
}

// EnrichMonsterpediaEntries adjunta los stats oficiales de data/MobInfoServer.shn a cada mob descubierto.
func EnrichMonsterpediaEntries(entries []MonsterpediaEntry) {
	statsMap := loadMobServerStatsMap()
	if len(statsMap) == 0 {
		return
	}
	for i := range entries {
		if st, ok := statsMap[entries[i].MobID]; ok {
			cp := st
			entries[i].Stats = &cp
		}
	}
}

// GetMonsterpediaByUser recupera los monstruos vistos por la cuenta invocando usp_Monsterpedia_GetByUser.
func (r *MySQLCharacterRepository) GetMonsterpediaByUser(userNo int) ([]MonsterpediaEntry, error) {
	rows, err := r.db.Query("CALL usp_Monsterpedia_GetByUser(?)", userNo)
	if err != nil {
		return nil, fmt.Errorf("error calling usp_Monsterpedia_GetByUser(%d): %w", userNo, err)
	}
	defer rows.Close()

	entries := make([]MonsterpediaEntry, 0)
	for rows.Next() {
		var e MonsterpediaEntry
		if err := rows.Scan(&e.MobID, &e.KillCount); err != nil {
			return nil, fmt.Errorf("error scanning usp_Monsterpedia_GetByUser: %w", err)
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// RecordMonsterpediaSeen registra o incrementa un monstruo visto/derrotado por cuenta invocando usp_Monsterpedia_RecordSeen.
func (r *MySQLCharacterRepository) RecordMonsterpediaSeen(userNo int, mobID uint16, killDelta uint32) error {
	_, err := r.db.Exec("CALL usp_Monsterpedia_RecordSeen(?, ?, ?)", userNo, mobID, killDelta)
	if err != nil {
		return fmt.Errorf("error calling usp_Monsterpedia_RecordSeen(%d, %d, %d): %w", userNo, mobID, killDelta, err)
	}
	return nil
}
