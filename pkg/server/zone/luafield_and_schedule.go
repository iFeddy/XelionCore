package zone

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/script/lua"
	glua "github.com/yuin/gopher-lua"
)

// Nombres canónicos oficiales de los 7 callbacks de FieldMap::LuaField (sizeof = 200 en re/pdo/Zone.pdb):
//
//	+0x04 PlyMapLogin
//	+0x20 PlyItemUse
//	+0x3C TutorialStep
//	+0x58 PlyMapLogout
//	+0x74 ObjectDied
//	+0x90 ServantSummon
//	+0xAC RankingValue
const (
	LuaFieldEventMapLogin      = "MapLogin"
	LuaFieldEventItemUse       = "ItemUse"
	LuaFieldEventTutorialStep  = "TutorialStep"
	LuaFieldEventMapLogout     = "MapLogout"
	LuaFieldEventObjectDied    = "ObjectDied"
	LuaFieldEventServantSummon = "ServantSummon"
	LuaFieldEventRankingValue  = "RankingValue"
)

// NormalizeLuaFieldEvent mapea aliases de scripts Lua oficiales hacia los 7 slots canónicos de FieldMap::LuaField.
func NormalizeLuaFieldEvent(eventName string) string {
	switch strings.ToLower(strings.TrimSpace(eventName)) {
	case "maplogin", "plymaplogin":
		return LuaFieldEventMapLogin
	case "itemuse", "plyitemuse":
		return LuaFieldEventItemUse
	case "tutorialstep", "tutorial":
		return LuaFieldEventTutorialStep
	case "maplogout", "plymaplogout":
		return LuaFieldEventMapLogout
	case "objectdied", "mobdied", "playerdied":
		return LuaFieldEventObjectDied
	case "servantsummon":
		return LuaFieldEventServantSummon
	case "rankingvalue":
		return LuaFieldEventRankingValue
	default:
		return strings.TrimSpace(eventName)
	}
}

// RegisterFieldScriptCallback registra un callback en uno de los 7 slots de FieldMap::LuaField.
func (m *ZoneMap) RegisterFieldScriptCallback(eventName, funcName string) bool {
	if m == nil || strings.TrimSpace(eventName) == "" || strings.TrimSpace(funcName) == "" {
		return false
	}
	canon := NormalizeLuaFieldEvent(eventName)
	m.mu.Lock()
	if m.FieldScriptFuncs == nil {
		m.FieldScriptFuncs = make(map[string]string)
	}
	m.FieldScriptFuncs[canon] = strings.TrimSpace(funcName)
	m.mu.Unlock()
	return true
}

// InvokeFieldScriptCallback dispara un callback de FieldMap::LuaField si está registrado en el mapa.
func (m *ZoneMap) InvokeFieldScriptCallback(eventName string, args ...glua.LValue) bool {
	if m == nil {
		return false
	}
	canon := NormalizeLuaFieldEvent(eventName)
	m.mu.RLock()
	eng := m.luaEngine
	cb := ""
	if m.FieldScriptFuncs != nil {
		cb = m.FieldScriptFuncs[canon]
		if cb == "" {
			cb = m.FieldScriptFuncs[eventName]
		}
	}
	m.mu.RUnlock()
	if eng == nil || cb == "" {
		return false
	}
	_, err := eng.CallFunction(cb, args...)
	return err == nil
}

// 1. +0x04 PlyMapLogin
func (m *ZoneMap) NotifyPlayerMapLogin(p *ZonePlayer) bool {
	if m == nil || p == nil {
		return false
	}
	return m.InvokeFieldScriptCallback(LuaFieldEventMapLogin, glua.LString(m.MapID), glua.LNumber(p.MapObjectID))
}

// 2. +0x20 PlyItemUse
func (m *ZoneMap) NotifyPlayerItemUse(p *ZonePlayer, itemID uint16) bool {
	if m == nil || p == nil {
		return false
	}
	return m.InvokeFieldScriptCallback(LuaFieldEventItemUse, glua.LString(m.MapID), glua.LNumber(p.MapObjectID), glua.LNumber(itemID))
}

// 3. +0x3C TutorialStep
func (m *ZoneMap) NotifyTutorialStep(p *ZonePlayer, step int) bool {
	if m == nil || p == nil {
		return false
	}
	return m.InvokeFieldScriptCallback(LuaFieldEventTutorialStep, glua.LString(m.MapID), glua.LNumber(p.MapObjectID), glua.LNumber(step))
}

// 4. +0x58 PlyMapLogout
func (m *ZoneMap) NotifyPlayerMapLogout(p *ZonePlayer) bool {
	if m == nil || p == nil {
		return false
	}
	return m.InvokeFieldScriptCallback(LuaFieldEventMapLogout, glua.LString(m.MapID), glua.LNumber(p.MapObjectID))
}

// 5. +0x74 ObjectDied
func (m *ZoneMap) NotifyObjectDied(killerHandle, victimHandle uint16) bool {
	if m == nil || victimHandle == 0 {
		return false
	}
	return m.InvokeFieldScriptCallback(LuaFieldEventObjectDied, glua.LString(m.MapID), glua.LNumber(killerHandle), glua.LNumber(victimHandle))
}

// 6. +0x90 ServantSummon
func (m *ZoneMap) NotifyServantSummon(ownerHandle, servantHandle uint16) bool {
	if m == nil || servantHandle == 0 {
		return false
	}
	return m.InvokeFieldScriptCallback(LuaFieldEventServantSummon, glua.LString(m.MapID), glua.LNumber(ownerHandle), glua.LNumber(servantHandle))
}

// 7. +0xAC RankingValue
func (m *ZoneMap) NotifyRankingValue(p *ZonePlayer, value uint64) bool {
	if m == nil || p == nil {
		return false
	}
	return m.InvokeFieldScriptCallback(LuaFieldEventRankingValue, glua.LString(m.MapID), glua.LNumber(p.MapObjectID), glua.LNumber(value))
}

// resolveFieldScriptFilePath resuelve FieldAttr.ScriptName (ej. "Map/OXFieldInit" -> "data/LuaScript/Map/OXField.lua")
// o una ruta relativa directa dentro de data/LuaScript/.
func resolveFieldScriptFilePath(scriptName string) string {
	s := strings.TrimSpace(scriptName)
	if s == "" || s == "-" {
		return ""
	}
	dataDir := resolveZoneDataDir()
	luaRoot := filepath.Join(dataDir, "LuaScript")

	candidates := []string{
		filepath.Join(luaRoot, s),
		filepath.Join(luaRoot, s+".lua"),
	}
	if strings.HasSuffix(s, "Init") {
		base := strings.TrimSuffix(s, "Init")
		candidates = append(candidates, filepath.Join(luaRoot, base+".lua"))
	}
	for _, cand := range candidates {
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			return cand
		}
	}
	return ""
}

// LoadFieldScript carga e inicializa un script de campo (FieldAttr.ScriptName, ej. OX_field -> Map/OXField.lua)
// en un mapa normal o evento.
func (m *ZoneMap) LoadFieldScript(scriptName string) bool {
	if m == nil {
		return false
	}
	scriptPath := resolveFieldScriptFilePath(scriptName)
	if scriptPath == "" {
		return false
	}
	m.mu.Lock()
	if m.luaEngine != nil {
		m.mu.Unlock()
		return true
	}
	bridge := NewZoneWorldBridge(m)
	m.worldBridge = bridge
	luaRoot := filepath.Join(resolveZoneDataDir(), "LuaScript")
	eng, err := lua.NewEngine(lua.Config{
		BasePath: luaRoot,
		Bridge:   bridge,
	})
	if err != nil {
		m.mu.Unlock()
		return false
	}
	m.luaEngine = eng
	m.mu.Unlock()

	if err := eng.DoFile(scriptPath); err != nil {
		return false
	}
	return true
}

// ============================================================================
// NpcSchedule.shn (42B/fila en Zone.pdb: nm_SetNPC @ 0x004C67F2)
// ============================================================================

// NpcScheduleEntry representa una fila oficial de data/NpcSchedule.shn.
type NpcScheduleEntry struct {
	MobIndex string
	MapIndex string
	X        int32
	Y        int32
	Direct   int16
	Year     int
	Month    int
	Day      int
	Hour     int
	Minute   int
	LifeHour int
}

// IsActiveAt evalúa si la entrada de NpcSchedule.shn debe estar activa en el instante t.
func (e NpcScheduleEntry) IsActiveAt(t time.Time) bool {
	if e.MobIndex == "" || e.MapIndex == "" {
		return false
	}
	if e.Year == 0 && e.Month == 0 && e.Day == 0 {
		return true
	}
	start := time.Date(e.Year, time.Month(maxInt(1, e.Month)), maxInt(1, e.Day), e.Hour, e.Minute, 0, 0, t.Location())
	if t.Before(start) {
		return false
	}
	if e.LifeHour > 0 {
		end := start.Add(time.Duration(e.LifeHour) * time.Hour)
		return t.Before(end)
	}
	return true
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// NpcScheduleManager gestiona horarios de aparición/desaparición de NPCs desde NpcSchedule.shn.
type NpcScheduleManager struct {
	Entries []NpcScheduleEntry
}

// BuildNpcScheduleManager carga las filas de NpcSchedule.shn (actualmente 0 filas en el cliente oficial).
func BuildNpcScheduleManager(tbl *shn.File) *NpcScheduleManager {
	mgr := &NpcScheduleManager{}
	if tbl == nil || len(tbl.Rows) == 0 {
		return mgr
	}
	mgr.Entries = make([]NpcScheduleEntry, 0, len(tbl.Rows))
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		mgr.Entries = append(mgr.Entries, NpcScheduleEntry{
			MobIndex: strings.TrimSpace(r.GetString("NS_MobIndex")),
			MapIndex: strings.TrimSpace(r.GetString("NS_MapIndex")),
			X:        int32(r.GetInt("NS_X")),
			Y:        int32(r.GetInt("NS_Y")),
			Direct:   int16(r.GetInt("NS_Dir")),
			Year:     r.GetInt("NS_Year"),
			Month:    r.GetInt("NS_Month"),
			Day:      r.GetInt("NS_Day"),
			Hour:     r.GetInt("NS_Hour"),
			Minute:   r.GetInt("NS_Minute"),
			LifeHour: r.GetInt("NS_LifeHour"),
		})
	}
	return mgr
}

// ActiveEntriesForMap retorna las entradas programadas activas para mapID en el instante now.
func (m *NpcScheduleManager) ActiveEntriesForMap(mapID string, now time.Time) []NpcScheduleEntry {
	if m == nil || len(m.Entries) == 0 {
		return nil
	}
	var out []NpcScheduleEntry
	for _, e := range m.Entries {
		if strings.EqualFold(e.MapIndex, mapID) && e.IsActiveAt(now) {
			out = append(out, e)
		}
	}
	return out
}

// ============================================================================
// S2S Zone -> World: Registro de Mapas (0x180F / 0xA419) y Ranking de Instancias (0xA414)
// ============================================================================

// RegisterZoneMapsToWorld publica hacia WorldService el catálogo de mapas (PROTO_NC_MAP_REGIST_CMD 0x180F)
// e instancias (PROTO_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD 0xA419) servidos por este nodo ZoneService.
func (h *Handler) RegisterZoneMapsToWorld() (mapCount int, indunCount int) {
	if h == nil || h.fieldStore == nil {
		return 0, 0
	}
	var maps []string
	seen := make(map[string]struct{})
	for _, f := range h.fieldStore.GetAllFields() {
		if h.mapManager != nil && !h.mapManager.OwnsMap(f.MapID) {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(f.MapID))
		if k == "" {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		maps = append(maps, f.MapID)
	}
	h.PublishOutboundWMS("wms_NC_MAP_REGIST_CMD", map[string]interface{}{
		"opcode":  protocol.PROTO_NC_MAP_REGIST_CMD,
		"zone_no": int(h.zoneNo),
		"maps":    maps,
	})

	var induns []map[string]interface{}
	for _, d := range h.fieldStore.GetAllInstanceDungeons() {
		if h.mapManager != nil && h.mapManager.ZoneFilter() >= 0 && d.ZoneNumber != h.mapManager.ZoneFilter() {
			continue
		}
		induns = append(induns, map[string]interface{}{
			"map_id":     d.MapID,
			"mode_id_lv": d.ModeIDLv,
			"id_no":      d.IDNo,
			"zone_no":    d.ZoneNumber,
		})
	}
	h.PublishOutboundWMS("wms_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD", map[string]interface{}{
		"opcode":  protocol.PROTO_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD,
		"zone_no": int(h.zoneNo),
		"induns":  induns,
	})
	return len(maps), len(induns)
}

// PublishIndunRankToWorld envía el resultado de ranking de instancia hacia WorldService (0xA414).
func (h *Handler) PublishIndunRankToWorld(baseMapID string, modeIDLv int, clearTimeSec int, p *ZonePlayer) {
	if h == nil || p == nil || p.Char == nil {
		return
	}
	h.PublishOutboundWMS("wms_NC_INSTANCE_DUNGEON_RANK_SAVE_WORLD_CMD", map[string]interface{}{
		"opcode":         protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_SAVE_WORLD_CMD,
		"map_id":         baseMapID,
		"mode_id_lv":     modeIDLv,
		"clear_time_sec": clearTimeSec,
		"char_id":        p.Char.ID,
		"char_name":      p.Char.Name,
		"char_class":     int(p.Char.Job),
		"damage_dealt":   p.IndunDamageDealt,
		"damage_taken":   p.IndunDamageTaken,
		"healing_done":   p.IndunHealingDone,
	})
}
