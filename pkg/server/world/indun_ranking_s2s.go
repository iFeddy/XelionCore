package world

import (
	"sort"
	"strings"
	"sync"
	"time"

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

// IndunRankRecord almacena las marcas previas y actuales para el RankingServer de Instance Dungeons (0xA41A..0xA424).
type IndunRankRecord struct {
	MapID            string
	ModeIDLv         byte
	CharID           int
	CharName         string
	CharClass        byte
	DamageDealt      uint64
	DamageTaken      uint64
	HealingDone      uint64
	ClearTimeSec     uint32
	RecordedAt       time.Time
	PrevDamageDealt  uint64
	PrevDamageTaken  uint64
	PrevHealingDone  uint64
	PrevClearTimeSec uint32
	PrevRecordedAt   time.Time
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

// SaveRecord inserta o actualiza el registro de un personaje en (MapID, ModeIDLv),
// preservando la marca previa para PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_MYRANK_ACK (62B).
func (s *IndunRankStore) SaveRecord(rec IndunRankRecord) {
	if s == nil || rec.MapID == "" || rec.CharName == "" {
		return
	}
	if rec.RecordedAt.IsZero() {
		rec.RecordedAt = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.records {
		cur := &s.records[i]
		if strings.EqualFold(cur.MapID, rec.MapID) && cur.ModeIDLv == rec.ModeIDLv && strings.EqualFold(cur.CharName, rec.CharName) {
			cur.PrevDamageDealt = cur.DamageDealt
			cur.PrevDamageTaken = cur.DamageTaken
			cur.PrevHealingDone = cur.HealingDone
			cur.PrevClearTimeSec = cur.ClearTimeSec
			cur.PrevRecordedAt = cur.RecordedAt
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
			cur.RecordedAt = rec.RecordedAt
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

// FindMyRecordByTab retorna el registro de un personaje en (mapID, modeIDLv) y su posición (1-indexed) en esa pestaña.
func (s *IndunRankStore) FindMyRecordByTab(mapID string, modeIDLv byte, charName string, tab int) (IndunRankRecord, uint32, bool) {
	sorted := s.QueryTab(mapID, modeIDLv, tab, 0)
	for i, r := range sorted {
		if strings.EqualFold(r.CharName, charName) {
			return r, uint32(i + 1), true
		}
	}
	return IndunRankRecord{}, 0, false
}

// FindMyRecord retorna el registro de un personaje en (mapID, modeIDLv) ordenado por DamageDealt (tab 0).
func (s *IndunRankStore) FindMyRecord(mapID string, modeIDLv byte, charName string) (IndunRankRecord, uint32, bool) {
	return s.FindMyRecordByTab(mapID, modeIDLv, charName, 0)
}

// writeShineIndunRankClientValue serializa exactamente 32 bytes de SHINE_INDUN_RANK_CLIENT_VALUE (WorldManager.pdb):
// +0x00 Name5 nCharID(20B) | +0x14 uint8 nCharClass(1B) | +0x15..+0x17 pad(3B) | +0x18 uint64 nValue(8B).
func writeShineIndunRankClientValue(pw *protocol.PacketWriter, r IndunRankRecord, tab int) {
	pw.WriteString(r.CharName, 20)
	pw.WriteByte(r.CharClass)
	pw.Fill(3, 0) // alineación exacta +0x18 (WorldManager.pdb sizeof=32)
	var val uint64
	switch tab {
	case 1:
		val = r.DamageTaken
	case 2:
		val = r.HealingDone
	default:
		val = r.DamageDealt
	}
	pw.WriteUint64(val)
}

// writeIndunPlayTimeDate escribe 6 bytes (Hour, Minute, Second, Year-2000, Month, Day) para MYRANK_ACK (62B).
func writeIndunPlayTimeDate(pw *protocol.PacketWriter, clearSec uint32, ts time.Time) {
	pw.WriteByte(byte(clearSec / 3600))
	pw.WriteByte(byte((clearSec % 3600) / 60))
	pw.WriteByte(byte(clearSec % 60))
	if ts.IsZero() {
		pw.WriteByte(0)
		pw.WriteByte(0)
		pw.WriteByte(0)
		return
	}
	yr := ts.Year() - 2000
	if yr < 0 {
		yr = 0
	}
	pw.WriteByte(byte(yr))
	pw.WriteByte(byte(ts.Month()))
	pw.WriteByte(byte(ts.Day()))
}

// writeIndunRankTabResponse serializa PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_*_ACK (19B header + N*32B SHINE_INDUN_RANK_CLIENT_VALUE).
func writeIndunRankTabResponse(client *network.Client, op uint16, records []IndunRankRecord, tab int, myRank uint32) {
	if client == nil {
		return
	}
	resp := protocol.NewPacketWriter(op)
	resp.Fill(12, 0) // shapeInfo1st, 2nd, 3th (3 * 4B PROTO_AVATAR_SHAPE_INFO)
	resp.WriteUint16(0)
	resp.WriteUint32(myRank)
	count := len(records)
	if count > 20 {
		count = 20
	}
	resp.WriteByte(byte(count))
	for i := 0; i < count; i++ {
		writeShineIndunRankClientValue(resp, records[i], tab)
	}
	_ = client.SendPacket(resp)
}

// writeIndunRankFullResponse serializa PROTO_NC_INSTANCE_DUNGEON_RANK_ACK (0xA41F, 1972B exactos en WorldManager.pdb):
// SHINE_INDUN_INFO(13B) + 9*PROTO_AVATAR_SHAPE_INFO(36B) + 3 counts(3B) + 3 * 20 * SHINE_INDUN_RANK_CLIENT_VALUE(32B).
func writeIndunRankFullResponse(client *network.Client, mapID string, modeLv byte, dealt, taken, healed []IndunRankRecord) {
	if client == nil {
		return
	}
	resp := protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_ACK)
	resp.WriteString(mapID, 12)
	resp.WriteByte(modeLv)
	resp.Fill(36, 0) // 9 * PROTO_AVATAR_SHAPE_INFO (4B cada uno)
	clamp20 := func(n int) int {
		if n > 20 {
			return 20
		}
		return n
	}
	dc, tc, hc := clamp20(len(dealt)), clamp20(len(taken)), clamp20(len(healed))
	resp.WriteByte(byte(dc))
	resp.WriteByte(byte(tc))
	resp.WriteByte(byte(hc))
	writeSlot20 := func(list []IndunRankRecord, tab int) {
		for i := 0; i < 20; i++ {
			if i < len(list) {
				writeShineIndunRankClientValue(resp, list[i], tab)
			} else {
				resp.Fill(32, 0)
			}
		}
	}
	writeSlot20(dealt, 0)
	writeSlot20(taken, 1)
	writeSlot20(healed, 2)
	_ = client.SendPacket(resp)
}

// canMapAllowParty consulta FieldAttr.Permissions.CanParty en FieldList.json para un mapa dado.
func (h *Handler) canMapAllowParty(mapName string) bool {
	if h == nil || h.dataStore == nil || h.dataStore.Fields == nil || strings.TrimSpace(mapName) == "" {
		return true
	}
	if f, ok := h.dataStore.Fields.GetField(mapName); ok && f != nil {
		return f.Permissions.CanParty
	}
	return true
}

// canClientUseParty valida FieldAttr.Permissions.CanParty del mapa actual del cliente conectado a WorldService.
func (h *Handler) canClientUseParty(client *network.Client) bool {
	if h == nil || client == nil || client.CharacterID <= 0 || h.charRepo == nil {
		return true
	}
	ch, err := h.charRepo.GetCharacterByID(client.CharacterID)
	if err != nil || ch == nil {
		return true
	}
	return h.canMapAllowParty(ch.TownName)
}

// canCharNameUseParty valida FieldAttr.Permissions.CanParty del mapa actual del destinatario por nombre.
func (h *Handler) canCharNameUseParty(charName string) bool {
	if h == nil || h.charRepo == nil || strings.TrimSpace(charName) == "" {
		return true
	}
	ch, err := h.charRepo.GetCharacterByName(strings.TrimSpace(charName))
	if err != nil || ch == nil {
		return true
	}
	return h.canMapAllowParty(ch.TownName)
}
