package world

import (
	"sort"
	"strings"
	"sync"

	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// RegisteredIndunMap representa una entrada registrada por ZoneService vía PROTO_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD (0xA419).
type RegisteredIndunMap struct {
	MapID    string
	ModeIDLv byte
	IDNo     int
	ZoneNo   uint16
}

// ZoneMapRegistry mantiene el mapeo S2S Zone -> Mapas (0x180F) e Instancias (0xA419) en WorldService.
type ZoneMapRegistry struct {
	mu           sync.RWMutex
	mapToZone    map[string]uint16
	indunEntries []RegisteredIndunMap
}

// NewZoneMapRegistry inicializa un registro S2S de mapas e instancias vacío.
func NewZoneMapRegistry() *ZoneMapRegistry {
	return &ZoneMapRegistry{
		mapToZone: make(map[string]uint16),
	}
}

// RegisterZoneMaps registra los mapas servidos por un nodo ZoneService (fc_NC_MAP_REGIST_CMD 0x180F).
func (r *ZoneMapRegistry) RegisterZoneMaps(zoneNo uint16, maps []string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range maps {
		k := strings.ToLower(strings.TrimSpace(m))
		if k != "" {
			r.mapToZone[k] = zoneNo
		}
	}
}

// RegisterInstanceDungeons registra las instancias anunciadas por ZoneService (fc_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD 0xA419).
func (r *ZoneMapRegistry) RegisterInstanceDungeons(zoneNo uint16, entries []RegisteredIndunMap) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	filtered := r.indunEntries[:0]
	for _, e := range r.indunEntries {
		if e.ZoneNo != zoneNo {
			filtered = append(filtered, e)
		}
	}
	for _, e := range entries {
		if e.ZoneNo == 0 {
			e.ZoneNo = zoneNo
		}
		filtered = append(filtered, e)
		if k := strings.ToLower(strings.TrimSpace(e.MapID)); k != "" {
			r.mapToZone[k] = e.ZoneNo
		}
	}
	r.indunEntries = filtered
}

// ResolveZoneForMap retorna el ZoneNo propietario de un mapa o instancia.
func (r *ZoneMapRegistry) ResolveZoneForMap(mapID string) (uint16, bool) {
	if r == nil {
		return 0, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	z, ok := r.mapToZone[strings.ToLower(strings.TrimSpace(mapID))]
	return z, ok
}

// RegisteredInstanceDungeons retorna una copia de las instancias registradas vía 0xA419.
func (r *ZoneMapRegistry) RegisteredInstanceDungeons() []RegisteredIndunMap {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]RegisteredIndunMap, len(r.indunEntries))
	copy(out, r.indunEntries)
	return out
}

// IndunRankRecord almacena una marca individual para el RankingServer de Instance Dungeons (0xA41B..0xA424).
type IndunRankRecord struct {
	MapID        string
	ModeIDLv     byte
	CharID       int
	CharName     string
	CharClass    byte
	DamageDealt  uint64
	DamageTaken  uint64
	HealingDone  uint64
	ClearTimeSec uint32
}

// IndunRankStore administra las tablas de ranking de instancias en WorldService.
type IndunRankStore struct {
	mu      sync.RWMutex
	records []IndunRankRecord
}

// NewIndunRankStore crea un almacén vacío de rankings de instancias.
func NewIndunRankStore() *IndunRankStore {
	return &IndunRankStore{}
}

// SaveRecord inserta o actualiza el mejor registro de un personaje en (MapID, ModeIDLv).
func (s *IndunRankStore) SaveRecord(rec IndunRankRecord) {
	if s == nil || rec.MapID == "" || rec.CharName == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.records {
		cur := &s.records[i]
		if strings.EqualFold(cur.MapID, rec.MapID) && cur.ModeIDLv == rec.ModeIDLv && strings.EqualFold(cur.CharName, rec.CharName) {
			if rec.DamageDealt > cur.DamageDealt {
				cur.DamageDealt = rec.DamageDealt
			}
			if rec.DamageTaken > cur.DamageTaken {
				cur.DamageTaken = rec.DamageTaken
			}
			if rec.HealingDone > cur.HealingDone {
				cur.HealingDone = rec.HealingDone
			}
			if rec.ClearTimeSec > 0 && (cur.ClearTimeSec == 0 || rec.ClearTimeSec < cur.ClearTimeSec) {
				cur.ClearTimeSec = rec.ClearTimeSec
			}
			return
		}
	}
	s.records = append(s.records, rec)
}

// QueryTab devuelve los registros ordenados para una pestaña (0=DamageDealt, 1=DamageTaken, 2=HealingDone).
func (s *IndunRankStore) QueryTab(mapID string, modeIDLv byte, tab int, limit int) []IndunRankRecord {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	var list []IndunRankRecord
	for _, r := range s.records {
		if mapID != "" && !strings.EqualFold(r.MapID, mapID) {
			continue
		}
		if modeIDLv != 0 && r.ModeIDLv != modeIDLv {
			continue
		}
		list = append(list, r)
	}
	s.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		switch tab {
		case 1:
			return list[i].DamageTaken > list[j].DamageTaken
		case 2:
			return list[i].HealingDone > list[j].HealingDone
		default:
			return list[i].DamageDealt > list[j].DamageDealt
		}
	})
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	return list
}

// FindMyRecord retorna el registro de un personaje en (mapID, modeIDLv) y su posición (1-indexed).
func (s *IndunRankStore) FindMyRecord(mapID string, modeIDLv byte, charName string) (IndunRankRecord, uint32, bool) {
	sorted := s.QueryTab(mapID, modeIDLv, 0, 0)
	for i, r := range sorted {
		if strings.EqualFold(r.CharName, charName) {
			return r, uint32(i + 1), true
		}
	}
	return IndunRankRecord{}, 0, false
}

// writeIndunRankTabResponse serializa PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_*_ACK (19B header + N*30B entries).
func writeIndunRankTabResponse(client *network.Client, op uint16, records []IndunRankRecord, tab int, myRank uint32) {
	if client == nil {
		return
	}
	resp := protocol.NewPacketWriter(op)
	resp.Fill(12, 0) // shapeInfo1st, 2nd, 3th (3 * 4B)
	resp.WriteUint16(0)
	resp.WriteUint32(myRank)
	count := len(records)
	if count > 20 {
		count = 20
	}
	resp.WriteByte(byte(count))
	for i := 0; i < count; i++ {
		r := records[i]
		resp.WriteString(r.CharName, 20)
		resp.WriteByte(r.CharClass)
		resp.WriteByte(0)
		var val uint64
		switch tab {
		case 1:
			val = r.DamageTaken
		case 2:
			val = r.HealingDone
		default:
			val = r.DamageDealt
		}
		resp.WriteUint64(val)
	}
	_ = client.SendPacket(resp)
}
