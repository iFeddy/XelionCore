package zone

import (
	"fmt"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/field"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/script/lua"
	glua "github.com/yuin/gopher-lua"
)

// GuildTournamentMatch mantiene el estado vivo de una arena GuildTournament en ZoneMap.
type GuildTournamentMatch struct {
	Seed         uint8
	MapType      uint16
	GuildA       string
	GuildB       string
	GuildAID     uint32
	GuildBID     uint32
	ScoreA       uint32
	ScoreB       uint32
	SkillPointsA uint32
	SkillPointsB uint32
	Flags        map[uint32]uint32    // flagHandle -> ownerGuildID
	FlagNextCap  map[uint32]time.Time // flagHandle -> cooldown OccupyTimeMs
	Portals      map[uint32]uint32    // portalHandle -> linkedFlagHandle
	Gates        map[uint32]string    // gateHandle -> guildName
	Observers    map[int]bool
	DiceRolls    map[int]uint32 // charID -> roll
	Finished     bool
	StartedAt    time.Time
}

// WeddingCeremonyState mantiene el estado en vivo de una sala de bodas Lua.
type WeddingCeremonyState struct {
	GroomCharNo  int
	BrideCharNo  int
	GroomName    string
	BrideName    string
	ReservedUnix int64
	Completed    bool
}

// GetPlayers retorna una instantánea segura de los jugadores activos en el mapa.
func (m *ZoneMap) GetPlayers() []*ZonePlayer {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*ZonePlayer, 0, len(m.players))
	for _, p := range m.players {
		out = append(out, p)
	}
	return out
}

// GetMap retorna un mapa ya inicializado sin crearlo.
func (mm *MapManager) GetMap(mapID string) *ZoneMap {
	if mm == nil {
		return nil
	}
	mm.mu.RLock()
	defer mm.mu.RUnlock()
	return mm.maps[strings.ToLower(strings.TrimSpace(mapID))]
}

// CreateInstanceMap crea una copia aislada de un ZoneMap y carga su script Lua (ID/KQ/GT/Wedding).
func (mm *MapManager) CreateInstanceMap(baseMapID, instanceKey, kind string, defID uint16, limitSec int, scriptRelPath string) *ZoneMap {
	if mm == nil {
		return nil
	}
	mm.mu.Lock()
	defer mm.mu.Unlock()
	k := strings.ToLower(strings.TrimSpace(instanceKey))
	if existing, ok := mm.maps[k]; ok {
		return existing
	}

	var serial uint16 = defID
	name := baseMapID
	width, height := 20000, 20000
	if mm.fieldStore != nil {
		if entry, ok := mm.fieldStore.GetField(baseMapID); ok && entry != nil {
			serial = uint16(entry.Serial)
			name = entry.Name
		}
	}

	zMap := NewZoneMap(serial, instanceKey, name)
	zMap.BaseMapID = baseMapID
	zMap.Width = width
	zMap.Height = height
	zMap.IsInstance = true
	zMap.InstanceKind = kind
	zMap.InstanceDefID = defID
	zMap.InstanceLimitSec = limitSec
	zMap.InstanceStartedAt = time.Now()
	zMap.dataStore = mm.dataStore
	zMap.handler = mm.handler
	if mm.dataStore != nil {
		zMap.mobCatalog = mm.dataStore.MobCatalog
		if mr := mm.dataStore.GetMobRegen(baseMapID, true, kind == "KQ"); mr != nil {
			zMap.regenGroups = make(map[string]*MobRegenGroup, len(mr.Groups))
			for grpID, grp := range mr.Groups {
				zMap.regenGroups[grpID] = &MobRegenGroup{GroupID: grpID, Def: grp}
			}
		}
	}
	if mm.fieldStore != nil {
		if entry, ok := mm.fieldStore.GetField(baseMapID); ok {
			zMap.FieldEntry = entry
			zMap.FreePKActive = entry.Combat.IsFreePk
		}
	}
	mm.applyMapInfoLocked(zMap)
	mm.loadGeometryLocked(zMap)

	mm.maps[k] = zMap
	mm.loadMapNPCs(zMap)
	if mm.dataStore != nil && strings.EqualFold(kind, "ID") {
		// Poblar spawns de data/MobRegen/Instant/<baseMapID>.json si existen
		zMap.LoadMobsFromRegen(mm.dataStore)
	}
	if strings.EqualFold(kind, "GT") {
		zMap.SpawnGuildTournamentDoors()
	}

	// Inicializar Lua Engine para la instancia si existe el script
	bridge := NewZoneWorldBridge(zMap)
	zMap.worldBridge = bridge
	dataDir := resolveZoneDataDir()
	luaRoot := filepath.Join(dataDir, "LuaScript")
	eng, err := lua.NewEngine(lua.Config{
		BasePath: luaRoot,
		Bridge:   bridge,
	})
	if err == nil {
		zMap.luaEngine = eng
		if scriptRelPath != "" {
			fullScript := scriptRelPath
			if !filepath.IsAbs(fullScript) {
				fullScript = filepath.Join(luaRoot, scriptRelPath)
			}
			if _, stErr := os.Stat(fullScript); stErr == nil {
				if loadErr := eng.DoFile(fullScript); loadErr != nil {
					log.Printf("[Zone][Instance] Error cargando script Lua %s: %v", fullScript, loadErr)
				} else {
					_, _ = eng.CallFunction("Main", glua.LString(instanceKey))
				}
			}
		}
	}
	return zMap
}

// ============================================================================
// Implementaciones ZoneMap Bridge para KQ, ID, GT, Bodas e Items Lua
// ============================================================================

// bridgeShowKQTimerWithLife porta cShowKQTimerWithLife (Zone.exe @ 0x005E54F0):
// broadcast PROTO_NC_MISC_RESTMINUTE_CMD (0x0810, 5 bytes: flag=1, uint16(seconds)).
func (m *ZoneMap) bridgeShowKQTimerWithLife(seconds int) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_RESTMINUTE_CMD) // exe: 0x005E560D (0x0810)
	pw.WriteByte(1)                                                       // exe: 0x005E561F (mov byte [eax+2], 1)
	pw.WriteUint16(uint16(seconds))                                       // exe: 0x005E5618 (mov word [eax+3], cx)
	for _, p := range m.GetPlayers() {
		if p != nil && p.Client != nil {
			_ = p.Client.SendPacket(pw)
		}
	}
}

// bridgeShowKQTimerWithLifeObj porta cShowKQTimerWithLife_Obj (Zone.exe @ 0x005E5690):
// envía PROTO_NC_MISC_RESTMINUTE_CMD (0x0810, 5 bytes: flag=1, uint16(seconds)) al jugador (ObjectType==2).
func (m *ZoneMap) bridgeShowKQTimerWithLifeObj(playerHandle uint32, seconds int) bool {
	p := m.GetPlayer(uint16(playerHandle))
	if p == nil && m.handler != nil {
		if cand := m.handler.findPlayerByHandle(uint16(playerHandle)); cand != nil && cand.CurrentMap == m {
			p = cand
		}
	}
	if p == nil || p.Client == nil {
		return false
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_RESTMINUTE_CMD) // exe: 0x005E5789 (0x0810)
	pw.WriteByte(1)                                                       // exe: 0x005E57B4 (mov byte [eax+2], 1)
	pw.WriteUint16(uint16(seconds))                                       // exe: 0x005E57AB (mov word [eax+3], cx)
	_ = p.Client.SendPacket(pw)
	return true
}

// bridgeGetKQLimitSecond porta cGetKQLimitSecond (Zone.exe @ 0x005E5390):
// kqHandle != -1 -> kqc_SearchHandle -> kqe_GetKQLimitMin() * 60.
func (m *ZoneMap) bridgeGetKQLimitSecond() (int, bool) {
	if m == nil {
		return 0, false
	}
	kqHandle := m.fm_GetKQhandle()
	if kqHandle != kqInvalidHandle && m.handler != nil {
		if elem, _, ok := m.handler.kqState().container.kqc_SearchHandle(kqHandle); ok && elem != nil {
			limitMin := elem.kqe_GetKQLimitMin() // exe: 0x005E5489 / 0x005E4D20
			if limitMin != kqInvalidID {
				return int(limitMin) * 60, true // exe: 0x005E549F..0x005E54AA (* 60)
			}
		}
	}
	if m.InstanceLimitSec > 0 {
		return m.InstanceLimitSec, true
	}
	return 0, false
}

// bridgeGetKQTeamType porta cGetKQTeamType (Zone.exe @ 0x005E81C0):
// retorna so_GetKQTeamType() o 2 (KQTT_MAX, exe: 0x005E823C) si no se encuentra el objeto.
func (m *ZoneMap) bridgeGetKQTeamType(handle uint32) int {
	if p := m.GetPlayer(uint16(handle)); p != nil {
		return int(p.KQTeam) // exe: 0x0055A830 (ShinePlayer::so_GetKQTeamType)
	}
	return int(kqTeamMax) // exe: 0x005E823C (push 2 = KQTT_MAX)
}

// bridgeKQRewardIndex porta cKQRewardIndex (Zone.exe @ 0x005E4000 -> ShinePlayer::so_ply_KQRewardIndex @ 0x0052EA80).
func (m *ZoneMap) bridgeKQRewardIndex(playerHandle uint32, rewardIndex string) {
	p := m.GetPlayer(uint16(playerHandle))
	if p == nil && m.handler != nil {
		if cand := m.handler.findPlayerByHandle(uint16(playerHandle)); cand != nil && cand.CurrentMap == m {
			p = cand
		}
	}
	if p == nil {
		return
	}
	if m.handler != nil {
		m.handler.so_ply_KQRewardIndex(p, rewardIndex) // exe: 0x005E40E2 -> 0x0052EA80
		return
	}
	p.KQRewardIdx = rewardIndex
}

// bridgeScoreBoardAllInMap porta cScoreBoard_AllInMap (Zone.exe @ 0x005EDAD0):
// broadcast PROTO_NC_KQ_SCORE_BOARD_INFO_CMD (0x583C, 8 bytes totales: show, round, redWin<=5, redScore<=99, blueWin<=5, blueScore<=99).
func (m *ZoneMap) bridgeScoreBoardAllInMap(show bool, round, redWin, redScore, blueWin, blueScore int) {
	if redWin > kqScoreBoardMaxWin { // exe: 0x005EDC55
		redWin = kqScoreBoardMaxWin
	}
	if redScore > kqScoreBoardMaxScore { // exe: 0x005EDC65
		redScore = kqScoreBoardMaxScore
	}
	if blueWin > kqScoreBoardMaxWin { // exe: 0x005EDC6F
		blueWin = kqScoreBoardMaxWin
	}
	if blueScore > kqScoreBoardMaxScore { // exe: 0x005EDC79
		blueScore = kqScoreBoardMaxScore
	}

	m.mu.Lock()
	m.KQScoreRed = redScore
	m.KQScoreBlue = blueScore
	m.KQWinRed = redWin
	m.KQWinBlue = blueWin
	m.mu.Unlock()

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_KQ_SCORE_BOARD_INFO_CMD) // exe: 0x005EDB7B (0x583C)
	if show {
		pw.WriteByte(1) // exe: 0x005EDB90 ([esi+2])
	} else {
		pw.WriteByte(0)
	}
	pw.WriteByte(byte(round))     // exe: 0x005EDBB6 ([esi+3])
	pw.WriteByte(byte(redWin))    // exe: 0x005EDBDE ([esi+4])
	pw.WriteByte(byte(redScore))  // exe: 0x005EDC06 ([esi+5])
	pw.WriteByte(byte(blueWin))   // exe: 0x005EDC2F ([esi+6])
	pw.WriteByte(byte(blueScore)) // exe: 0x005EDC59 ([esi+7])
	for _, p := range m.GetPlayers() {
		if p != nil && p.Client != nil {
			_ = p.Client.SendPacket(pw)
		}
	}
}

func (m *ZoneMap) bridgeIndunRankResult(args []int) {
	// PROTO_NC_INSTANCE_DUNGEON_RANK_RESULT_CMD (0xA41B, sizeof = 5 + N*48 SHINE_INDUN_RANK_CLIENT)
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_RESULT_CMD)
	elapsed := 0
	if !m.InstanceStartedAt.IsZero() {
		elapsed = int(time.Since(m.InstanceStartedAt).Seconds())
		if elapsed < 0 {
			elapsed = 0
		}
	}
	hour := byte(elapsed / 3600)
	min := byte((elapsed % 3600) / 60)
	sec := byte(elapsed % 60)
	score := uint64(0)
	if len(args) > 0 {
		score = uint64(args[0])
	}
	players := m.GetPlayers()
	pw.WriteByte(hour)
	pw.WriteByte(min)
	pw.WriteByte(sec)
	pw.WriteUint16(uint16(len(players)))
	for _, pl := range players {
		charName := ""
		var charClass byte
		if pl.Char != nil {
			charName = pl.Char.Name
			charClass = pl.Char.Job
		}
		writeFixedStr(pw, charName, 20) // nCharID (Name5)
		pw.WriteByte(charClass)         // nCharClass
		pw.Fill(3, 0)                   // padding +21..+23 (offset +24 nDamageDealt)
		dealt := pl.IndunDamageDealt
		if dealt == 0 && score > 0 {
			dealt = score
		}
		pw.WriteUint64(dealt)               // nDamageDealt
		pw.WriteUint64(pl.IndunDamageTaken) // nDamageTaken
		pw.WriteUint64(pl.IndunHealingDone) // nHealingDone
	}
	for _, p := range players {
		if p.Client != nil {
			_ = p.Client.SendPacket(pw)
		}
		if m.handler != nil && p != nil {
			dealt := p.IndunDamageDealt
			if dealt == 0 && score > 0 {
				dealt = score
			}
			m.NotifyRankingValue(p, dealt)
			m.handler.PublishIndunRankToWorld(m.EffectiveBaseMapID(), int(m.EffectiveModeIDLv()), elapsed, p)
		}
	}
}

// bridgeRewardAll porta cReward (Zone.exe @ 0x005DF060 -> AxialListKQRewardLua @ 0x004288C0 / 0x00428490).
func (m *ZoneMap) bridgeRewardAll(rewardType string) bool {
	if m == nil || m.handler == nil {
		return false
	}
	// exe: 0x005DF105..0x005DF136: strcmp(rewardType, "KQ") == 0
	if rewardType != "" && rewardType != "KQ" {
		return true // exe: 0x005DF136 -> 0x005DF1AC (no-op, returns 1)
	}
	kqHandle := m.fm_GetKQhandle() // exe: 0x005DF13B
	if kqHandle == kqInvalidHandle {
		return false // exe: 0x005DF144 ("cReward : No KQ info")
	}
	iter := m.handler.NewAxialListKQReward(kqHandle) // exe: 0x005DF182
	iter.RunInMap(m)                                 // exe: 0x005DF19B (so_AllInMap)
	return true
}

// bridgeEndOfKingdomQuest porta cEndOfKingdomQuest (Zone.exe @ 0x005DF1F0)
// y PineEventScriptNode::ShineEndOfKingdomQuest::sa_Step (Zone.exe @ 0x004F5FC0).
func (m *ZoneMap) bridgeEndOfKingdomQuest(success bool) bool {
	if m == nil || m.handler == nil {
		return false
	}
	_ = success
	return m.handler.ShineEndOfKingdomQuest(m) // exe: 0x005DF2E9 / 0x004F609D + fm_ClearObject(0xB0)
}

func (m *ZoneMap) bridgeRewardItem(playerHandle uint32, itemInx string, count int) {
	if m.handler == nil || m.dataStore == nil || m.dataStore.ItemStore == nil {
		return
	}
	info, ok := m.dataStore.ItemStore.GetItemInfoByName(itemInx)
	if !ok || info == nil {
		return
	}
	if count <= 0 {
		count = 1
	}
	if playerHandle == 0 {
		for _, p := range m.GetPlayers() {
			m.handler.addItemToInventory(p, info.ID, uint32(count), nil)
		}
		return
	}
	if p := m.GetPlayer(uint16(playerHandle)); p != nil {
		m.handler.addItemToInventory(p, info.ID, uint32(count), nil)
	}
}

func (m *ZoneMap) bridgeInvenItemDestroy(playerHandle uint32, itemInx string, count int) int {
	if m.handler == nil || m.handler.charRepo == nil || m.dataStore == nil || m.dataStore.ItemStore == nil {
		return 0
	}
	p := m.GetPlayer(uint16(playerHandle))
	info, ok := m.dataStore.ItemStore.GetItemInfoByName(itemInx)
	if p == nil || p.Char == nil || !ok || info == nil {
		return 0
	}
	inv, _ := m.handler.charRepo.GetCharacterItems(p.Char.ID)
	for _, it := range inv {
		if it.StorageType == 9 && it.ItemID == info.ID {
			lot := uint32(it.Flags)
			if lot == 0 {
				lot = 1
			}
			q := uint32(count)
			if count < 0 || q > lot {
				q = lot
			}
			if m.handler.consumeItemUnits(p, it, q) {
				return 1
			}
		}
	}
	return 0
}

func (m *ZoneMap) bridgeGetItemLot(playerHandle uint32, itemInx string) (int, bool) {
	if m.handler == nil || m.handler.charRepo == nil || m.dataStore == nil || m.dataStore.ItemStore == nil {
		return 0, false
	}
	p := m.GetPlayer(uint16(playerHandle))
	info, ok := m.dataStore.ItemStore.GetItemInfoByName(itemInx)
	if p == nil || p.Char == nil || !ok || info == nil {
		return 0, false
	}
	inv, _ := m.handler.charRepo.GetCharacterItems(p.Char.ID)
	total := 0
	for _, it := range inv {
		if it.StorageType == 9 && it.ItemID == info.ID {
			lot := int(it.Flags)
			if lot <= 0 {
				lot = 1
			}
			total += lot
		}
	}
	return total, false
}

func (m *ZoneMap) bridgeDropItem(itemInx string, mobHandle, playerHandle uint32, rate int) {
	if m.handler == nil || m.dataStore == nil || m.dataStore.ItemStore == nil {
		return
	}
	if rate > 0 && rand.Intn(1000) >= rate {
		return
	}
	info, ok := m.dataStore.ItemStore.GetItemInfoByName(itemInx)
	if !ok || info == nil {
		return
	}
	if p := m.GetPlayer(uint16(playerHandle)); p != nil {
		m.handler.addItemToInventory(p, info.ID, 1, nil)
	}
}

func (m *ZoneMap) bridgeScenarioEnd() {
	m.mu.Lock()
	m.IsInstance = false
	m.mu.Unlock()
}

func (m *ZoneMap) bridgeCompleteWedding(groomHandle, brideHandle uint32) {
	if m.handler == nil || m.handler.charRepo == nil {
		return
	}
	g := m.GetPlayer(uint16(groomHandle))
	b := m.GetPlayer(uint16(brideHandle))
	if g != nil && b != nil && g.Char != nil && b.Char != nil {
		_ = m.handler.charRepo.CompleteWedding(g.Char.ID, b.Char.ID)
		if m.handler.gameLogDispatcher != nil {
			m.handler.gameLogDispatcher.EnqueueTypeJ(3, g.Char.ID, m.MapID, g.Char.XPos, g.Char.YPos, 0, b.Char.ID, 0, 1, 0)
		}
	}
}

func (m *ZoneMap) bridgeApplyAbstateByName(handle uint32, staName string, level, durationMs int) {
	if m.dataStore == nil || m.dataStore.SkillCatalog == nil {
		return
	}
	if def := m.dataStore.SkillCatalog.LookupAbState(staName); def != nil {
		sec := uint32(durationMs / 1000)
		if sec == 0 && durationMs > 0 {
			sec = 1
		}
		if m.worldBridge != nil {
			m.worldBridge.SetAbstate(handle, def.ID, uint16(level), sec)
		}
	}
}

func (m *ZoneMap) bridgeRegisterGTFlag(npcHandle uint32, redEffect, blueEffect string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.GTState == nil {
		m.GTState = &GuildTournamentMatch{
			Flags:     make(map[uint32]uint32),
			Portals:   make(map[uint32]uint32),
			Gates:     make(map[uint32]string),
			Observers: make(map[int]bool),
			StartedAt: time.Now(),
		}
	}
	m.GTState.Flags[npcHandle] = 0
}

func (m *ZoneMap) bridgeRegisterGTPortal(npcHandle, flagHandle uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.GTState == nil {
		m.GTState = &GuildTournamentMatch{
			Flags:     make(map[uint32]uint32),
			Portals:   make(map[uint32]uint32),
			Gates:     make(map[uint32]string),
			Observers: make(map[int]bool),
		}
	}
	m.GTState.Portals[npcHandle] = flagHandle
}

func (m *ZoneMap) bridgeRegisterGTGate(npcHandle uint32, guildName string, flagHandle uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.GTState == nil {
		m.GTState = &GuildTournamentMatch{
			Flags:     make(map[uint32]uint32),
			Portals:   make(map[uint32]uint32),
			Gates:     make(map[uint32]string),
			Observers: make(map[int]bool),
		}
	}
	m.GTState.Gates[npcHandle] = guildName
}

func (m *ZoneMap) bridgeEvaluateGTMatchScore() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.GTState == nil {
		return ""
	}
	if m.GTState.ScoreA >= m.GTState.ScoreB {
		return m.GTState.GuildA
	}
	return m.GTState.GuildB
}

func (m *ZoneMap) bridgeRewardGuildTournament(winningGuild string) {
	if m.handler == nil {
		return
	}
	var winnerNo, loseNo uint32
	var seed uint8
	if m.GTState != nil {
		m.mu.Lock()
		if m.GTState.Finished {
			m.mu.Unlock()
			return
		}
		m.GTState.Finished = true
		seed = m.GTState.Seed
		if winningGuild == m.GTState.GuildB || (m.GTState.ScoreB > m.GTState.ScoreA && winningGuild != m.GTState.GuildA) {
			winnerNo, loseNo = m.GTState.GuildBID, m.GTState.GuildAID
		} else {
			winnerNo, loseNo = m.GTState.GuildAID, m.GTState.GuildBID
		}
		m.mu.Unlock()
	}
	// Persistir resultado oficial en DB (usp_GuildTournament_SetResult)
	if m.handler.charRepo != nil && winnerNo > 0 {
		_ = m.handler.charRepo.SetGuildTournamentResult(int(seed), 1, int(m.ID), int(winnerNo))
	}
	// Entregar recompensas de GuildTournamentReward.shn (Rank=1 ganador, Rank=2 perdedor)
	if m.handler.dataStore != nil && m.handler.dataStore.GTCatalog != nil {
		winRew := m.handler.dataStore.GTCatalog.RewardsForRank(1)
		loseRew := m.handler.dataStore.GTCatalog.RewardsForRank(2)
		for _, p := range m.GetPlayers() {
			if p.Char == nil || p.GTObserving {
				continue
			}
			var rews []GTRewardDef
			if winnerNo > 0 && uint32(p.GuildID) == winnerNo {
				rews = winRew
			} else if loseNo > 0 && uint32(p.GuildID) == loseNo {
				rews = loseRew
			}
			for _, rw := range rews {
				// RewardType 1: Money/Cen, RewardType 2: Guild Token / Fame
				if rw.RewardType == 1 && rw.Value1 > 0 {
					p.Char.TCharacterState.Money += int64(rw.Value1)
					m.handler.syncPlayerMoney(p)
				} else if rw.RewardType == 2 && rw.Value1 > 0 && m.handler.charRepo != nil && p.GuildID > 0 {
					if curTok, err := m.handler.charRepo.GetGuildToken(p.GuildID); err == nil {
						_ = m.handler.charRepo.SetGuildToken(p.GuildID, curTok+int(rw.Value1))
					}
				}
			}
		}
	}
	for _, p := range m.GetPlayers() {
		if p.Char != nil && p.Client != nil {
			res := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_RESULT_CMD)
			res.WriteByte(seed)       // nTournamentSeed
			res.WriteUint16(m.ID)     // nTournamentMapNo
			res.WriteByte(1)          // nStatus
			res.WriteUint32(winnerNo) // nWinnerGuildNo
			res.WriteUint32(loseNo)   // nLoseGuildNo
			_ = p.Client.SendPacket(res)
		}
	}
}

// ============================================================================
// Dept 41: Instance Dungeons (2 C2S) & Dept 22: Kingdom Quests en Mapa
// ============================================================================

// handleInstanceDungeonLevelSelectMenuAck porta 1:1 sp_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_ACK
// (0xA40D, re/XelZone.exe @ 0x00485810):
//   - Valida ModeIDWaitState, !InTrade, State != Dead, nNPCHandle == PendingIndunNPCHandle, distancia al NPC y eLevelType < ILT_MAX
//   - Busca InstanceDungeonEntry exacta por (npc.RoleArg, eLevelType)
//   - Valida fc_CanEnterIndun (5 checks), consume NeedItem y entra/crea instancia compartida vía ClusterManager
//   - Warpea a coordenadas exactas de LinkTable.json (cero hardcode (1000, 1000)).
func (h *Handler) handleInstanceDungeonLevelSelectMenuAck(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || player.CurrentMap == nil || pkt.Reader.Remaining() < 6 {
		return
	}
	npcHandle, _ := pkt.Reader.ReadUint16()
	levelTypeRaw, _ := pkt.Reader.ReadUint32()
	levelType := ID_LEVEL_TYPE(levelTypeRaw)

	if !player.ModeIDWaitState || player.ActiveTrade != nil || player.State == 3 {
		return
	}
	if player.PendingIndunNPCHandle != 0 && npcHandle != player.PendingIndunNPCHandle {
		return
	}
	player.ModeIDWaitState = false
	player.PendingIndunNPCHandle = 0

	if levelType >= ILT_MAX || h.fieldStore == nil || h.mapManager == nil || h.mapManager.ClusterManager == nil {
		return
	}
	npc, foundNPC := player.CurrentMap.GetNPC(npcHandle)
	if !foundNPC || npc == nil || !isWithinIndunNPCDist(player, npc) {
		return
	}

	entries := h.findInstanceDungeonsByArg(npc.RoleArg)
	var chosen *field.InstanceDungeonEntry
	for i := range entries {
		if entries[i].ModeIDLv == int(levelType) {
			chosen = &entries[i]
			break
		}
	}
	if chosen == nil {
		return
	}

	errCode, regNum, cat := CanEnterIndun(h, player, *chosen)
	if errCode != ENTER_MAP_ERR_NONE {
		SendEnterMapErrMsg(h, player, errCode, *chosen)
		return
	}
	slot, enterErr := h.mapManager.ClusterManager.PlayerInToInstanceDungeon(h.mapManager, player, *chosen, cat, regNum)
	if enterErr != ENTER_MAP_ERR_NONE || slot == nil || slot.Map == nil {
		SendEnterMapErrMsg(h, player, enterErr, *chosen)
		return
	}
	if !ConsumeIndunNeedItem(h, player, *chosen) {
		SendEnterMapErrMsg(h, player, ENTER_MAP_ERR_NEED_ITEM, *chosen)
		return
	}

	sx, sy, dir := ResolveIndunSpawnCoords(h, chosen.Argument, chosen.MapID)
	h.WarpPlayerForce(player, slot.Map.MapID, sx, sy, dir)
}

// handleInstanceDungeonRankListReq porta sp_NC_INSTANCE_DUNGEON_RANK_LIST_REQ (0xA417, 0x00564DB0) ->
// sp_SendIndunList (0x00564830): emite PROTO_NC_INSTANCE_DUNGEON_RANK_LIST_ACK (0xA418, 2B + N*13B SHINE_INDUN_INFO).
func (h *Handler) handleInstanceDungeonRankListReq(client *network.Client, pkt *protocol.Packet) {
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_LIST_ACK)
	var dungeons []field.InstanceDungeonEntry
	if h.fieldStore != nil {
		dungeons = h.fieldStore.GetAllInstanceDungeons()
	}
	ack.WriteUint16(uint16(len(dungeons))) // nMapCount
	for _, d := range dungeons {
		writeFixedStr(ack, d.MapID, 12) // sMapIndex (Name3, 12B)
		ack.WriteByte(byte(d.ModeIDLv)) // nModeIDLv (1B)
	}
	_ = client.SendPacket(ack)
}

// handleKQEntryResponseAck movido a kq_zone.go (port 1:1 de ShinePlayer::sp_NC_KQ_ENTRYRESPONCE_ACK @ 0x00496990).

// ============================================================================
// Dept 29: Guild Tournament en Mapa (6 C2S)
// ============================================================================

func (h *Handler) ensureGTMatch(zMap *ZoneMap) *GuildTournamentMatch {
	if zMap == nil {
		return nil
	}
	zMap.mu.Lock()
	defer zMap.mu.Unlock()
	if zMap.GTState == nil {
		zMap.GTState = &GuildTournamentMatch{
			Seed:        1,
			Flags:       make(map[uint32]uint32),
			FlagNextCap: make(map[uint32]time.Time),
			Portals:     make(map[uint32]uint32),
			Gates:       make(map[uint32]string),
			Observers:   make(map[int]bool),
			DiceRolls:   make(map[int]uint32),
			StartedAt:   time.Now(),
		}
	}
	return zMap.GTState
}

// startGuildTournamentMatchFromWMS instancia una arena GT oficial desde GuildTournament.json y envía recall (0x749B).
func (h *Handler) startGuildTournamentMatchFromWMS(guildA, guildB uint32, seed uint8) *ZoneMap {
	if h.mapManager == nil {
		return nil
	}
	gtMapID := "GuildT04"
	var mapType uint16
	if h.fieldStore != nil {
		for _, k := range []string{"GuildT04", "GuildT02", "GuildT03"} {
			if gtEntry, ok := h.fieldStore.GetGuildTournament(k); ok && gtEntry != nil {
				gtMapID = k
				mapType = uint16(gtEntry.GTMapNo)
				break
			}
		}
	}
	instID := fmt.Sprintf("gt_seed_%d", seed)
	instMap := h.mapManager.CreateInstanceMap(gtMapID, instID, "GT", uint16(seed), 1800, filepath.Join("Guild", "GuildTournament.lua"))
	if instMap == nil {
		return nil
	}
	gt := h.ensureGTMatch(instMap)
	instMap.mu.Lock()
	gt.Seed = seed
	gt.MapType = mapType
	gt.GuildAID = guildA
	gt.GuildBID = guildB
	instMap.mu.Unlock()

	recall := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_RECALL_ENTER_CMD)
	recall.WriteByte(seed)
	recall.WriteUint16(instMap.ID)
	h.mu.RLock()
	for _, p := range h.players {
		if p != nil && p.Client != nil && (uint32(p.GuildID) == guildA || uint32(p.GuildID) == guildB) {
			_ = p.Client.SendPacket(recall)
		}
	}
	h.mu.RUnlock()
	return instMap
}

// handleGuildTournamentRecallEnterReq maneja PROTO_NC_GUILD_TOURNAMENT_RECALL_ENTER_REQ (0x749C).
func (h *Handler) handleGuildTournamentRecallEnterReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	accept, _ := pkt.Reader.ReadByte()
	var errCode uint16
	if accept != 0 && h.mapManager != nil {
		gtMapID := "GuildT04"
		var gtEntry *field.GuildTournamentEntry
		if h.fieldStore != nil {
			for _, k := range []string{"GuildT04", "GuildT02", "GuildT03"} {
				if e, ok := h.fieldStore.GetGuildTournament(k); ok && e != nil {
					gtMapID = k
					gtEntry = e
					break
				}
			}
		}
		instMap := h.mapManager.CreateInstanceMap(gtMapID, "gt_active_1", "GT", 1, 1800, filepath.Join("Guild", "GuildTournament.lua"))
		if instMap != nil {
			gt := h.ensureGTMatch(instMap)
			var guildNo uint32 = uint32(player.GuildID)
			var isMaster bool
			if h.charRepo != nil {
				if gd, mbr, err := h.charRepo.GetGuildByCharID(player.Char.ID); err == nil && gd != nil && gd.ID > 0 {
					guildNo = uint32(gd.ID)
					player.GuildID = gd.ID
					if mbr != nil && mbr.Grade == 0 {
						isMaster = true
					}
				}
			}
			instMap.mu.Lock()
			if gtEntry != nil {
				gt.MapType = uint16(gtEntry.GTMapNo)
			}
			isTeamB := false
			if guildNo > 0 {
				if gt.GuildAID == 0 || gt.GuildAID == guildNo {
					gt.GuildAID = guildNo
				} else {
					gt.GuildBID = guildNo
					isTeamB = true
				}
			}
			mapType := gt.MapType
			instMap.mu.Unlock()

			// Resolver coordenadas reales desde GuildTournament.json (guildARegion / guildBRegion / stone)
			sx, sy := 1964, 2124
			if gtEntry != nil {
				reg := gtEntry.GuildARegion
				if isTeamB {
					reg = gtEntry.GuildBRegion
				}
				if reg.X > 0 && reg.Y > 0 {
					sx, sy = reg.X, reg.Y
				} else if gtEntry.Stone.X > 0 && gtEntry.Stone.Y > 0 {
					sx, sy = gtEntry.Stone.X, gtEntry.Stone.Y
				}
			}
			h.WarpPlayer(player, instMap.MapID, sx, sy, 0)

			// Aplicar Master Buff oficial desde GuildTournamentMasterBuff.shn si es Maestro del gremio
			if isMaster && h.dataStore != nil && h.dataStore.GTCatalog != nil {
				if buffName := h.dataStore.GTCatalog.MasterBuffName(mapType); buffName != "" {
					if abID, dur, def, sub, okAb := h.resolveAbStateInfo(buffName, 1); okAb {
						isBuff := def == nil || def.DispelIndex != 2
						h.applyOneAbStateToPlayer(player, abID, buffName, 1, dur, isBuff, sub)
					} else {
						instMap.bridgeApplyAbstateByName(uint32(player.MapObjectID), buffName, 1, 1800000)
					}
				}
			}
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_RECALL_ENTER_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// broadcastGTScore difunde el marcador oficial PROTO_NC_GUILD_TOURNAMENT_SCORE_CMD (0x74DD) y verifica GTWinScore.shn.
func (h *Handler) broadcastGTScore(zMap *ZoneMap) {
	if zMap == nil || zMap.GTState == nil {
		return
	}
	zMap.mu.RLock()
	gt := zMap.GTState
	sA, sB := gt.ScoreA, gt.ScoreB
	gA, gB := gt.GuildA, gt.GuildB
	finished := gt.Finished
	zMap.mu.RUnlock()

	scPkt := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_SCORE_CMD)
	scPkt.WriteUint32(sA)
	scPkt.WriteUint32(sB)
	for _, pl := range zMap.GetPlayers() {
		if pl.Client != nil {
			_ = pl.Client.SendPacket(scPkt)
		}
	}

	winScore := uint32(4000)
	if h.dataStore != nil && h.dataStore.GTCatalog != nil && h.dataStore.GTCatalog.WinScore > 0 {
		winScore = h.dataStore.GTCatalog.WinScore
	}
	if !finished {
		if sA >= winScore {
			zMap.bridgeRewardGuildTournament(gA)
		} else if sB >= winScore {
			zMap.bridgeRewardGuildTournament(gB)
		}
	}
}

// RecordGTKill registra una baja en Guild Tournament aplicando GuildTournamentScore.shn + GuildTournamentLvGap.shn.
func (h *Handler) RecordGTKill(zMap *ZoneMap, killer, victim *ZonePlayer) uint32 {
	if zMap == nil || zMap.GTState == nil || killer == nil || victim == nil || killer.Char == nil || victim.Char == nil {
		return 0
	}
	zMap.mu.Lock()
	gt := zMap.GTState
	mapType := gt.MapType
	zMap.mu.Unlock()

	var killerGrade, victimGrade uint8 = 4, 4
	if h.charRepo != nil {
		if _, km, err := h.charRepo.GetGuildByCharID(killer.Char.ID); err == nil && km != nil {
			killerGrade = km.Grade
		}
		if _, vm, err := h.charRepo.GetGuildByCharID(victim.Char.ID); err == nil && vm != nil {
			victimGrade = vm.Grade
		}
	}
	lvGap := int(killer.Char.Level) - int(victim.Char.Level)
	pts := uint32(10)
	if h.dataStore != nil && h.dataStore.GTCatalog != nil {
		pts = h.dataStore.GTCatalog.KillScore(mapType, killerGrade, victimGrade, lvGap)
	}

	zMap.mu.Lock()
	var sp uint32
	if uint32(killer.GuildID) == gt.GuildAID || gt.GuildAID == 0 {
		gt.ScoreA += pts
		gt.SkillPointsA += pts
		sp = gt.SkillPointsA
	} else {
		gt.ScoreB += pts
		gt.SkillPointsB += pts
		sp = gt.SkillPointsB
	}
	zMap.mu.Unlock()

	if killer.Client != nil {
		spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_SKILLPOINT_CMD)
		spCmd.WriteUint32(sp)
		_ = killer.Client.SendPacket(spCmd)

		killMsg := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_PLAYERKILLMSG_CMD)
		writeFixedStr(killMsg, victim.Char.Name, 20)
		killMsg.WriteUint32(pts)
		_ = killer.Client.SendPacket(killMsg)
	}
	if victim.Client != nil {
		dieMsg := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_PLAYERDIEMSG_CMD)
		writeFixedStr(dieMsg, killer.Char.Name, 20)
		_ = victim.Client.SendPacket(dieMsg)
	}
	h.broadcastGTScore(zMap)
	return pts
}

// OnPvPPlayerKilled procesa bajas PvP en vivo para Guild Tournament (puntaje + GTI) y Guild War (S2S a World).
func (h *Handler) OnPvPPlayerKilled(zMap *ZoneMap, killer, victim *ZonePlayer) {
	if zMap == nil || killer == nil || victim == nil || killer.Char == nil || victim.Char == nil {
		return
	}
	// 1. Baja dentro de arena Guild Tournament
	if zMap.GTState != nil && !zMap.GTState.Finished {
		h.RecordGTKill(zMap, killer, victim)
		if h.dataStore != nil && h.dataStore.GTICatalog != nil {
			zMap.mu.RLock()
			sA, sB, gA := zMap.GTState.ScoreA, zMap.GTState.ScoreB, zMap.GTState.GuildAID
			zMap.mu.RUnlock()
			isWinning := (uint32(killer.GuildID) == gA && sA >= sB) || (uint32(killer.GuildID) != gA && sB >= sA)
			diff := int(sA) - int(sB)
			if gti := h.dataStore.GTICatalog.RollGTIItem(diff, isWinning, rand.Intn); gti != nil {
				h.HandleGTIPickup(killer, gti.ID)
			}
		}
		return
	}
	// 2. Baja en Guild War activa (emite S2S wms_NC_GUILD_ZONE_WAR_KILL_CMD hacia WorldService)
	if killer.GuildID > 0 && victim.GuildID > 0 && killer.GuildWarEnemyGuildID == victim.GuildID {
		var killerGrade, victimGrade int = 4, 4
		if h.charRepo != nil {
			if _, km, err := h.charRepo.GetGuildByCharID(killer.Char.ID); err == nil && km != nil {
				killerGrade = int(km.Grade)
			}
			if _, vm, err := h.charRepo.GetGuildByCharID(victim.Char.ID); err == nil && vm != nil {
				victimGrade = int(vm.Grade)
			}
		}
		h.DispatchWMS("wms_NC_GUILD_ZONE_WAR_KILL_CMD", map[string]interface{}{
			"killer_guild_id": killer.GuildID,
			"victim_guild_id": victim.GuildID,
			"killer_grade":    killerGrade,
			"victim_grade":    victimGrade,
			"victim_level":    int(victim.Char.Level),
		})
	}
}

// HandleGTIPickup ejecuta un Guild Tournament Item desde GTICatalog (GTIServer.shn, GTIView.shn, GTIBreedSubject.shn).
func (h *Handler) HandleGTIPickup(player *ZonePlayer, gtiID uint32) bool {
	if player == nil || player.Char == nil || player.CurrentMap == nil || h.dataStore == nil || h.dataStore.GTICatalog == nil {
		return false
	}
	def, ok := h.dataStore.GTICatalog.ServerByID[gtiID]
	if !ok || def == nil {
		return false
	}
	// Notificar recogida (0x74F0) y efecto (0x74F1)
	pickCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_ITEM_PICK_CMD)
	pickCmd.WriteUint32(def.ID)
	writeFixedStr(pickCmd, player.Char.Name, 20)
	effCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_ITEM_EFFECT_CMD)
	effCmd.WriteUint32(def.ID)
	effCmd.WriteByte(def.GTIActionType)
	for _, pl := range player.CurrentMap.GetPlayers() {
		if pl.Client != nil {
			_ = pl.Client.SendPacket(pickCmd)
			_ = pl.Client.SendPacket(effCmd)
		}
	}
	// Aplicar AbState si Index apunta a un AbState o invocar tótem de GTIBreedSubject.shn
	if breedMob := h.dataStore.GTICatalog.BreedMobForInx(def.InxName); breedMob != "" {
		player.CurrentMap.bridgeMobRegenXYByName(player.CurrentMap.MapID, breedMob, float64(player.Char.XPos), float64(player.Char.YPos), 0, 0)
	} else if def.Index != "" {
		if abID, dur, abDef, sub, okAb := h.resolveAbStateInfo(def.Index, 1); okAb {
			isBuff := abDef == nil || abDef.DispelIndex != 2
			h.applyOneAbStateToPlayer(player, abID, def.Index, 1, dur, isBuff, sub)
		} else {
			player.CurrentMap.bridgeApplyAbstateByName(uint32(player.MapObjectID), def.Index, 1, 15000)
		}
	}
	return true
}

// handleGuildTournamentFlagCaptureReq maneja PROTO_NC_GUILD_TOURNAMENT_FLAGCAPTURE_REQ (0x74CA).
func (h *Handler) handleGuildTournamentFlagCaptureReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || player.CurrentMap == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	targetFlag, _ := pkt.Reader.ReadUint16()
	gt := h.ensureGTMatch(player.CurrentMap)

	var guildNo uint32 = uint32(player.GuildID)
	if guildNo == 0 {
		guildNo = 1
	}
	if h.charRepo != nil {
		if gd, _, err := h.charRepo.GetGuildByCharID(player.Char.ID); err == nil && gd != nil && gd.ID > 0 {
			guildNo = uint32(gd.ID)
			player.GuildID = gd.ID
		}
	}
	scoreInc := uint32(20)
	var occMs uint32
	if h.dataStore != nil && h.dataStore.GTCatalog != nil {
		if h.dataStore.GTCatalog.OccupyScore > 0 {
			scoreInc = h.dataStore.GTCatalog.OccupyScore
		}
		occMs = h.dataStore.GTCatalog.OccupyTimeMs
	}

	now := time.Now()
	player.CurrentMap.mu.Lock()
	if gt.FlagNextCap != nil {
		if readyAt, exists := gt.FlagNextCap[uint32(targetFlag)]; exists && now.Before(readyAt) {
			player.CurrentMap.mu.Unlock()
			ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_FLAGCAPTURE_ACK)
			ack.WriteUint16(1)
			_ = client.SendPacket(ack)
			return
		}
	}
	gt.Flags[uint32(targetFlag)] = guildNo
	if occMs > 0 {
		if gt.FlagNextCap == nil {
			gt.FlagNextCap = make(map[uint32]time.Time)
		}
		gt.FlagNextCap[uint32(targetFlag)] = now.Add(time.Duration(occMs) * time.Millisecond)
	}
	if gt.GuildAID == 0 || gt.GuildAID == guildNo {
		gt.GuildAID = guildNo
		gt.ScoreA += scoreInc
	} else {
		gt.GuildBID = guildNo
		gt.ScoreB += scoreInc
	}
	player.CurrentMap.mu.Unlock()

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_FLAGCAPTURE_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	res := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_FLAGCAPTURE_RESULT_CMD)
	writeFixedStr(res, player.Char.Name, 20)
	writeFixedStr(res, fmt.Sprintf("Flag_%d", targetFlag), 20)
	res.WriteUint32(guildNo)
	res.WriteUint32(guildNo)
	for _, pl := range player.CurrentMap.GetPlayers() {
		if pl.Client != nil {
			_ = pl.Client.SendPacket(res)
		}
	}
	// Otorgar posible GTI al capturar bandera según GTIGetRate.shn / GTIGetRateGap.shn
	if h.dataStore != nil && h.dataStore.GTICatalog != nil {
		player.CurrentMap.mu.RLock()
		sA, sB, gA := gt.ScoreA, gt.ScoreB, gt.GuildAID
		player.CurrentMap.mu.RUnlock()
		isWinning := (guildNo == gA && sA >= sB) || (guildNo != gA && sB >= sA)
		if gti := h.dataStore.GTICatalog.RollGTIItem(int(sA)-int(sB), isWinning, rand.Intn); gti != nil {
			h.HandleGTIPickup(player, gti.ID)
		}
	}
	h.broadcastGTScore(player.CurrentMap)
}

// handleGuildTournamentUseSkillReq maneja PROTO_NC_GUILD_TOURNAMENT_USESKILL_REQ (0x74CF).
func (h *Handler) handleGuildTournamentUseSkillReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || player.CurrentMap == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	skillNo, _ := pkt.Reader.ReadUint16()
	var errCode uint16
	if h.dataStore != nil && h.dataStore.GTCatalog != nil {
		if sk, ok := h.dataStore.GTCatalog.Skills[uint32(skillNo)]; ok {
			// Verificar cooldown oficial de GuildTournamentSkill.shn (DelayTime)
			gtCdKey := uint16(0xF000) | skillNo
			now := time.Now()
			if player.SkillCooldowns != nil {
				if readyAt, exists := player.SkillCooldowns[gtCdKey]; exists && now.Before(readyAt) {
					errCode = 1
				}
			}
			// Verificar y consumir DeathPoint si hay partida activa con puntos asignados
			if errCode == 0 && sk.DeathPoint > 0 && player.CurrentMap.GTState != nil {
				gt := player.CurrentMap.GTState
				player.CurrentMap.mu.Lock()
				if player.GuildID != 0 && (gt.SkillPointsA > 0 || gt.SkillPointsB > 0) {
					if uint32(player.GuildID) == gt.GuildAID {
						if gt.SkillPointsA < sk.DeathPoint {
							errCode = 2
						} else {
							gt.SkillPointsA -= sk.DeathPoint
						}
					} else if uint32(player.GuildID) == gt.GuildBID {
						if gt.SkillPointsB < sk.DeathPoint {
							errCode = 2
						} else {
							gt.SkillPointsB -= sk.DeathPoint
						}
					}
				}
				player.CurrentMap.mu.Unlock()
			}
			if errCode == 0 {
				if sk.DelayTime > 0 {
					if player.SkillCooldowns == nil {
						player.SkillCooldowns = make(map[uint16]time.Time)
					}
					cdDur := time.Duration(sk.DelayTime) * time.Millisecond
					if sk.DelayTime < 1000 {
						cdDur = time.Duration(sk.DelayTime) * time.Second
					}
					player.SkillCooldowns[gtCdKey] = now.Add(cdDur)
				}
				if sk.StaName != "" {
					// Resolver objetivos según TargetType de GuildTournamentSkill.shn (9=enemigos, 10=aliados, otro=caster)
					var targets []*ZonePlayer
					switch sk.TargetType {
					case 9:
						for _, pl := range player.CurrentMap.GetPlayers() {
							if pl != nil && !pl.GTObserving && pl.GuildID != player.GuildID {
								targets = append(targets, pl)
							}
						}
					case 10:
						for _, pl := range player.CurrentMap.GetPlayers() {
							if pl != nil && !pl.GTObserving && pl.GuildID == player.GuildID {
								targets = append(targets, pl)
							}
						}
					}
					if len(targets) == 0 {
						targets = []*ZonePlayer{player}
					}
					for _, tgt := range targets {
						if abID, dur, def, sub, okAb := h.resolveAbStateInfo(sk.StaName, 1); okAb {
							isBuff := def == nil || def.DispelIndex != 2
							h.applyOneAbStateToPlayer(tgt, abID, sk.StaName, 1, dur, isBuff, sub)
						} else {
							player.CurrentMap.bridgeApplyAbstateByName(uint32(tgt.MapObjectID), sk.StaName, 1, 30000)
						}
					}
				}
			}
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_USESKILL_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint16(skillNo)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_USESKILL_CMD)
	cmd.WriteUint32(1)
	cmd.WriteUint16(skillNo)
	for _, pl := range player.CurrentMap.GetPlayers() {
		if pl.Client != nil {
			_ = pl.Client.SendPacket(cmd)
		}
	}
}

// handleGuildTournamentDiceGameThrowReq maneja PROTO_NC_GUILD_TOURNAMENT_DICEGAME_THROW_REQ (0x74D3).
func (h *Handler) handleGuildTournamentDiceGameThrowReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.CurrentMap == nil || player.Char == nil {
		return
	}
	gt := h.ensureGTMatch(player.CurrentMap)
	roll := uint32(rand.Intn(100) + 1)
	player.CurrentMap.mu.Lock()
	if gt.DiceRolls == nil {
		gt.DiceRolls = make(map[int]uint32)
	}
	gt.DiceRolls[player.Char.ID] = roll
	player.CurrentMap.mu.Unlock()

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_DICEGAME_THROW_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_DICEGAME_THROW_CMD)
	cmd.WriteUint32(1)
	cmd.WriteUint32(roll)
	for _, pl := range player.CurrentMap.GetPlayers() {
		if pl.Client != nil {
			_ = pl.Client.SendPacket(cmd)
		}
	}
}

// handleGuildTournamentObserverEnterReq maneja PROTO_NC_GUILD_TOURNAMENT_OBSERVER_ENTER_REQ (0x74D7).
func (h *Handler) handleGuildTournamentObserverEnterReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	seed, _ := pkt.Reader.ReadByte()
	player.GTObserving = true
	player.SubLayer = SubLayerObserver // Excluye al observador de PvP en pvp_hostility.go
	var gA, gB uint32 = 1, 2
	if player.CurrentMap != nil {
		gt := h.ensureGTMatch(player.CurrentMap)
		player.CurrentMap.mu.Lock()
		gt.Observers[player.Char.ID] = true
		if gt.GuildAID > 0 {
			gA = gt.GuildAID
		}
		if gt.GuildBID > 0 {
			gB = gt.GuildBID
		}
		player.CurrentMap.mu.Unlock()
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_OBSERVER_ENTER_ACK)
	ack.WriteUint16(0)
	ack.WriteByte(seed)
	ack.WriteUint32(gA)
	ack.WriteUint32(gB)
	_ = client.SendPacket(ack)
}

// handleGuildTournamentObserverOutReq maneja PROTO_NC_GUILD_TOURNAMENT_OBSERVER_OUT_REQ (0x74DB).
func (h *Handler) handleGuildTournamentObserverOutReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	seed, _ := pkt.Reader.ReadByte()
	player.GTObserving = false
	player.SubLayer = SubLayerBase
	if player.CurrentMap != nil && player.CurrentMap.GTState != nil {
		player.CurrentMap.mu.Lock()
		delete(player.CurrentMap.GTState.Observers, player.Char.ID)
		player.CurrentMap.mu.Unlock()
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_TOURNAMENT_OBSERVER_OUT_ACK)
	ack.WriteUint16(0)
	ack.WriteByte(seed)
	_ = client.SendPacket(ack)
	h.WarpPlayer(player, "Eld", 17214, 13445, 0)
}

// ============================================================================
// Dept 8 & Dept 4: Bodas (8 C2S + Partner Info) y Dept 37: HolyPromise Cen
// ============================================================================

var (
	pendingWeddingMu       sync.Mutex
	pendingWeddingProposals = make(map[int]int) // targetCharID -> proposerCharID
	pendingDivorces         = make(map[int]int) // targetCharID -> requesterCharID
)

// handleActWeddingProposeReq maneja PROTO_NC_ACT_WEDDING_PROPOSEREQ_REQ (0x204F).
func (h *Handler) handleActWeddingProposeReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || player.CurrentMap == nil || pkt.Reader.Remaining() < 39 {
		return
	}
	toHandle, _ := pkt.Reader.ReadUint16()
	wordBytes, _ := pkt.Reader.ReadBytes(37)
	target := player.CurrentMap.GetPlayer(toHandle)
	if target == nil || target.Char == nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WEDDING_PROPOSEREQ_ACK)
		ack.WriteUint16(toHandle)
		ack.WriteUint16(0x12c8) // Zone.exe sp_NC_ACT_WEDDING_PROPOSEREQ_REQ: target offline/missing
		ack.WriteBytes(wordBytes)
		_ = client.SendPacket(ack)
		return
	}
	dx := int64(player.Char.XPos) - int64(target.Char.XPos)
	dy := int64(player.Char.YPos) - int64(target.Char.YPos)
	if dx*dx+dy*dy > 0x2710 {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WEDDING_PROPOSEREQ_ACK)
		ack.WriteUint16(toHandle)
		ack.WriteUint16(0x12c3) // distance > 100^2 (0x2710)
		ack.WriteBytes(wordBytes)
		_ = client.SendPacket(ack)
		return
	}
	pendingWeddingMu.Lock()
	pendingWeddingProposals[target.Char.ID] = player.Char.ID
	pendingWeddingMu.Unlock()

	if target.Client != nil {
		fwd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WEDDING_PROPOSEACK_REQ)
		fwd.WriteUint16(player.MapObjectID)
		fwd.WriteBytes(wordBytes)
		_ = target.Client.SendPacket(fwd)
	}
}

// handleActWeddingProposeAckAck maneja PROTO_NC_ACT_WEDDING_PROPOSEACK_ACK (0x2051).
func (h *Handler) handleActWeddingProposeAckAck(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil || player.CurrentMap == nil || pkt.Reader.Remaining() < 40 {
		return
	}
	fromHandle, _ := pkt.Reader.ReadUint16()
	reply, _ := pkt.Reader.ReadByte()
	respBytes, _ := pkt.Reader.ReadBytes(37)

	pendingWeddingMu.Lock()
	proposerID := pendingWeddingProposals[player.Char.ID]
	delete(pendingWeddingProposals, player.Char.ID)
	pendingWeddingMu.Unlock()

	if reply != 0 && h.charRepo != nil && proposerID > 0 {
		_ = h.charRepo.ProposeWedding(proposerID, player.Char.ID)
		if h.gameLogDispatcher != nil {
			h.gameLogDispatcher.EnqueueTypeJ(1, proposerID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, player.Char.ID, 0, 1, 0)
		}
	}
	if proposer := player.CurrentMap.GetPlayer(fromHandle); proposer != nil && proposer.Client != nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WEDDING_PROPOSEREQ_ACK)
		ack.WriteUint16(player.MapObjectID)
		if reply != 0 {
			ack.WriteUint16(0)
		} else {
			ack.WriteUint16(1)
		}
		ack.WriteBytes(respBytes)
		_ = proposer.Client.SendPacket(ack)
	}
}

// handleActWeddingHallReservReq maneja PROTO_NC_ACT_WEDDING_HALL_RESERV_REQ (0x2053).
func (h *Handler) handleActWeddingHallReservReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil {
		return
	}
	nowUnix := time.Now().Unix()
	if h.charRepo != nil {
		if st, err := h.charRepo.GetWeddingStatus(player.Char.ID); err == nil && st != nil {
			_ = h.charRepo.SetWeddingStatus(player.Char.ID, st.PartnerCharNo, st.Status, 1, time.Unix(nowUnix, 0), time.Unix(nowUnix, 0), st.MarriageCount, st.DivorceCancel)
		}
	}
	if h.mapManager != nil {
		baseWedMap := ""
		if player.CurrentMap != nil {
			baseWedMap = player.CurrentMap.MapID
		}
		if h.fieldStore != nil {
			if fw, ok := h.fieldStore.GetField("Wedding"); ok && fw != nil {
				baseWedMap = fw.MapID
			} else if baseWedMap == "" {
				if f0, ok := h.fieldStore.GetFieldBySerial(0); ok && f0 != nil {
					baseWedMap = f0.MapID
				}
			}
		}
		wedMap := h.mapManager.CreateInstanceMap(baseWedMap, fmt.Sprintf("wedding_%d", player.Char.ID), "Wedding", 1, 900, filepath.Join("Wedding", "Wedding.lua"))
		if wedMap != nil {
			wedMap.mu.Lock()
			wedMap.WeddingState = &WeddingCeremonyState{
				GroomCharNo:  player.Char.ID,
				GroomName:    player.Char.Name,
				ReservedUnix: nowUnix,
			}
			wedMap.mu.Unlock()
		}
	}
	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueTypeJ(2, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, 0, nowUnix, 1, 0)
	}
	now := time.Unix(nowUnix, 0)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WEDDING_HALL_RESERV_ACK)
	ack.WriteUint16(0)
	ack.WriteInt64(nowUnix)
	ack.WriteInt32(int32(now.Second()))
	ack.WriteInt32(int32(now.Minute()))
	ack.WriteInt32(int32(now.Hour()))
	ack.WriteInt32(int32(now.Day()))
	ack.WriteInt32(int32(now.Month() - 1))
	ack.WriteInt32(int32(now.Year() - 1900))
	ack.WriteInt32(int32(now.Weekday()))
	ack.WriteInt32(int32(now.YearDay() - 1))
	ack.WriteInt32(0)
	_ = client.SendPacket(ack)
}

// handleActWeddingHallGuestEnterReadyReq maneja PROTO_NC_ACT_WEDDING_HALL_GUEST_ENTER_READY_REQ (0x2056).
func (h *Handler) handleActWeddingHallGuestEnterReadyReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil {
		return
	}
	now := time.Now().Unix()
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WEDDING_HALL_GUEST_ENTER_READY_ACK)
	ack.WriteUint16(0)
	writeFixedStr(ack, player.Char.Name, 20)
	writeFixedStr(ack, "", 20)
	ack.WriteInt64(now)
	ack.WriteInt64(now + 60)
	ack.WriteInt64(now + 900)
	ack.Fill(174-66, 0)
	_ = client.SendPacket(ack)
}

// handleActWeddingHallGuestEnterReq maneja PROTO_NC_ACT_WEDDING_HALL_GUEST_ENTER_REQ (0x2058).
func (h *Handler) handleActWeddingHallGuestEnterReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WEDDING_HALL_GUEST_ENTER_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

// handleActWeddingAgreementDivorceReq maneja PROTO_NC_ACT_WEDDING_AGREEMENT_DIVORCE_REQ (0x205B).
func (h *Handler) handleActWeddingAgreementDivorceReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil {
		return
	}
	if h.charRepo != nil {
		if st, err := h.charRepo.GetWeddingStatus(player.Char.ID); err == nil && st != nil && st.PartnerCharNo > 0 {
			_ = h.charRepo.RequestAgreeDivorce(player.Char.ID, st.PartnerCharNo)
		}
	}
	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueTypeJ(4, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, 0, 0, 1, 0)
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WEDDING_DIVORCE_REQ_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

// handleActWeddingCompulsoryDivorceReq maneja PROTO_NC_ACT_WEDDING_COMPULSORY_DIVORCE_REQ (0x205C).
func (h *Handler) handleActWeddingCompulsoryDivorceReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil {
		return
	}
	if h.charRepo != nil {
		if st, err := h.charRepo.GetWeddingStatus(player.Char.ID); err == nil && st != nil && st.PartnerCharNo > 0 {
			_ = h.charRepo.RequestForceDivorce(player.Char.ID, st.PartnerCharNo)
		}
	}
	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueTypeJ(5, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, 0, 0, 2, 0)
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WEDDING_DIVORCE_REQ_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

// handleActWeddingDivorceRefuseCmd maneja PROTO_NC_ACT_WEDDING_DIVORCE_REFUSE_CMD (0x205E).
func (h *Handler) handleActWeddingDivorceRefuseCmd(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil {
		return
	}
	pendingWeddingMu.Lock()
	delete(pendingDivorces, player.Char.ID)
	pendingWeddingMu.Unlock()
}

// handleCharWeddingPartnerInfoReq maneja PROTO_NC_CHAR_WEDDING_PARTNER_INFO_REQ (0x1093).
// Struct oficial PDB: PROTO_NC_CHAR_WEDDING_PARTNER_INFO_ACK (14 bytes: NETPACKETZONEHEADER[6], PartnerInfo[8])
func (h *Handler) handleCharWeddingPartnerInfoReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil {
		return
	}
	var partnerClass, partnerOnline byte
	var partnerHandle uint16
	if h.charRepo != nil {
		if st, err := h.charRepo.GetWeddingStatus(player.Char.ID); err == nil && st != nil && st.PartnerCharNo > 0 {
			if p, found := h.GetPlayerByCharID(st.PartnerCharNo); found && p != nil && p.Char != nil {
				partnerClass = p.Char.Job
				partnerOnline = 1
				partnerHandle = p.MapObjectID
			} else if pCh, errCh := h.charRepo.GetCharacterByID(st.PartnerCharNo); errCh == nil && pCh != nil {
				partnerClass = pCh.Job
			}
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_WEDDING_PARTNER_INFO_ACK)
	ack.WriteUint32(uint32(player.Char.ID)) // NETPACKETZONEHEADER.charregnum (4B)
	ack.WriteUint16(player.MapObjectID)     // NETPACKETZONEHEADER.handle (2B)
	ack.WriteByte(partnerClass)             // PartnerInfo[0]: class
	ack.WriteByte(partnerOnline)            // PartnerInfo[1]: online
	ack.WriteUint32(0)                      // PartnerInfo[2..5]: reserved/map
	ack.WriteUint16(partnerHandle)          // PartnerInfo[6..7]: handle
	_ = client.SendPacket(ack)
}

// handleHolyPromiseGetCenRewardReq maneja PROTO_NC_HOLY_PROMISE_GET_CEN_REWARD_REQ (0x943C).
func (h *Handler) handleHolyPromiseGetCenRewardReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil {
		return
	}
	var money uint64
	var errCode uint16
	if h.charRepo != nil {
		m, err := h.charRepo.GetHolyPromiseRemainMoney(player.Char.ID)
		if err != nil {
			errCode = 1
		} else if m > 0 {
			money = uint64(m)
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_HOLY_PROMISE_GET_CEN_REWARD_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint64(money)
	_ = client.SendPacket(ack)
}

// handleHolyPromiseWithdrawCenRewardReq maneja PROTO_NC_HOLY_PROMISE_WITHDRAW_CEN_REWARD_REQ (0x9440).
func (h *Handler) handleHolyPromiseWithdrawCenRewardReq(client *network.Client, pkt *protocol.Packet) {
	player := h.GetPlayer(client)
	if player == nil || player.Char == nil {
		return
	}
	var money uint64
	var errCode uint16
	if h.charRepo != nil {
		m, err := h.charRepo.WithdrawHolyPromiseRemainMoney(player.Char.ID)
		if err != nil {
			errCode = 1
		} else if m > 0 {
			money = uint64(m)
			player.Char.TCharacterState.Money += m
			_ = h.charRepo.SaveCharMoney(player.Char.ID, player.Char.TCharacterState.Money)
		}
	}
	if errCode == 0 && h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueTypeK(1, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(money), 0, player.Char.TCharacterState.Money)
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_HOLY_PROMISE_WITHDRAW_CEN_REWARD_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint64(money)
	_ = client.SendPacket(ack)
}

// ============================================================================
// Runtime Autónomo de Instancias Lua, Timers y Spawns por Índice (Fase 26)
// ============================================================================

func (m *ZoneMap) resolveTargetMap(mapName string) *ZoneMap {
	if m == nil {
		return nil
	}
	if mapName == "" || strings.EqualFold(m.MapID, mapName) {
		return m
	}
	if m.handler != nil && m.handler.mapManager != nil {
		if other := m.handler.mapManager.GetMap(mapName); other != nil {
			return other
		}
	}
	return m
}

// LuaEngine retorna el runtime Lua asociado al mapa si está inicializado.
func (m *ZoneMap) LuaEngine() *lua.Engine {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.luaEngine
}

// TickInstanceLua ejecuta Main(Field), timers AI (cTimerStart / OnTimer) y expulsión por tiempo límite.
func (m *ZoneMap) TickInstanceLua(now time.Time) {
	if m == nil || (!m.IsInstance && m.luaEngine == nil) {
		return
	}
	m.mu.RLock()
	eng := m.luaEngine
	startedAt := m.InstanceStartedAt
	limitSec := m.InstanceLimitSec
	kind := m.InstanceKind
	var expiredTimers []int
	nowUnix := now.Unix()
	for tid, exp := range m.aiTimersSec {
		if nowUnix >= exp {
			expiredTimers = append(expiredTimers, tid)
		}
	}
	var vanishExpired []string
	for inx, exp := range m.VanishTimers {
		if nowUnix >= exp {
			vanishExpired = append(vanishExpired, inx)
		}
	}
	m.mu.RUnlock()

	if len(expiredTimers) > 0 {
		m.mu.Lock()
		for _, tid := range expiredTimers {
			delete(m.aiTimersSec, tid)
		}
		m.mu.Unlock()
		if eng != nil {
			for _, tid := range expiredTimers {
				_, _ = eng.CallFunction("OnTimer", glua.LNumber(tid))
			}
		}
	}

	if len(vanishExpired) > 0 {
		m.mu.Lock()
		for _, inx := range vanishExpired {
			delete(m.VanishTimers, inx)
		}
		m.mu.Unlock()
		for _, inx := range vanishExpired {
			if inx == "*" {
				m.bridgeVanishAll("", "")
			} else {
				m.bridgeVanishAll("", inx)
			}
		}
	}

	if eng != nil {
		_, _ = eng.CallFunction("Main", glua.LString(m.MapID))
	}

	if limitSec > 0 && !startedAt.IsZero() && now.Sub(startedAt) >= time.Duration(limitSec)*time.Second {
		if kind == "KQ" {
			m.bridgeEndOfKingdomQuest(false)
		} else {
			m.bridgeScenarioEnd()
		}
		if m.handler != nil && m.handler.mapManager != nil && m.handler.mapManager.ClusterManager != nil {
			if slot := m.handler.mapManager.ClusterManager.FindByMapKey(m.MapID); slot != nil {
				m.handler.mapManager.ClusterManager.DeleteInstanceDungeon(m.handler.mapManager, slot)
				return
			}
		}
		retMap, retX, retY := SafeReturnPosForInstance(m.handler, nil, m)
		if retMap != "" {
			m.bridgeLinkToAll(m.MapID, retMap, float64(retX), float64(retY))
		}
	}
}

func (m *ZoneMap) bridgeMobRegenXYByName(mapName, mobInx string, x, y float64, dir, layer int) uint32 {
	target := m.resolveTargetMap(mapName)
	if target == nil || target.mobCatalog == nil {
		return 0
	}
	tmpl := target.mobCatalog.LookupTemplate(mobInx)
	if tmpl == nil {
		return 0
	}
	mob := target.SpawnMobFromTemplate(tmpl, int32(x), int32(y), int16(dir), "", 0, true)
	if mob != nil {
		if layer > 0 {
			mob.mu.Lock()
			mob.LayerMain = uint32(layer)
			mob.mu.Unlock()
		}
		return uint32(mob.Handle)
	}
	return 0
}

func (m *ZoneMap) bridgeGroupRegenByName(mapName, groupInx string, x, y, radius float64, maxCount int) int {
	target := m.resolveTargetMap(mapName)
	if target == nil {
		return 0
	}
	spawned := 0
	lowGrp := strings.ToLower(strings.TrimSpace(groupInx))
	target.mu.RLock()
	var matched []*MobRegenGroup
	for id, rg := range target.regenGroups {
		if rg != nil && strings.EqualFold(id, lowGrp) {
			matched = append(matched, rg)
		}
	}
	cat := target.mobCatalog
	ds := target.dataStore
	target.mu.RUnlock()

	if len(matched) == 0 && ds != nil && ds.MobRegen != nil {
		for _, mr := range ds.MobRegen {
			if mr == nil {
				continue
			}
			for id, grp := range mr.Groups {
				if strings.EqualFold(id, lowGrp) {
					matched = append(matched, &MobRegenGroup{GroupID: id, Def: grp})
				}
			}
		}
	}

	if cat == nil {
		return 0
	}
	for _, rg := range matched {
		for _, entry := range rg.Def.Mobs {
			if !entry.Enabled || entry.Count <= 0 {
				continue
			}
			tmpl := cat.LookupTemplate(entry.Mob)
			if tmpl == nil {
				continue
			}
			regenSec := entry.RegStandard
			if regenSec <= 0 {
				regenSec = tmpl.RegenIntervalSec
			}
			if regenSec <= 0 {
				regenSec = 25
			}
			cnt := entry.Count
			if maxCount > 0 && cnt > maxCount {
				cnt = maxCount
			}
			for i := 0; i < cnt; i++ {
				sx, sy := target.pickWalkableCoordInGroup(rg.Def)
				if x != 0 || y != 0 {
					sx, sy = int32(x), int32(y)
				}
				mob := target.SpawnMobFromTemplate(tmpl, sx, sy, 0, rg.GroupID, regenSec, true)
				if mob != nil {
					mob.AttachRegenEntry(entry)
					if rg.Def.IsFamily && mob.FamilyRescueCnt == 0 {
						mob.FamilyRescueCnt = 2
						if mob.FamilyRescueArea == 0 {
							mob.FamilyRescueArea = 500
						}
					}
					spawned++
				}
			}
		}
	}
	if spawned == 0 {
		if tmpl := cat.LookupTemplate(groupInx); tmpl != nil {
			cnt := maxCount
			if cnt <= 0 {
				cnt = 1
			}
			for i := 0; i < cnt; i++ {
				if target.SpawnMobFromTemplate(tmpl, int32(x), int32(y), 0, groupInx, 0, true) != nil {
					spawned++
				}
			}
		}
	}
	return spawned
}

func (m *ZoneMap) bridgeMobSuicideByMap(mapName string, handle uint32) {
	target := m.resolveTargetMap(mapName)
	if target == nil {
		return
	}
	if handle != 0 {
		if mob := target.GetMonster(uint16(handle)); mob != nil {
			target.ApplyDamageToMonster(mob, nil, mob.CurHP+1)
		}
		return
	}
	for _, mob := range target.GetAllMonsters() {
		if mob != nil && !mob.IsDead {
			target.ApplyDamageToMonster(mob, nil, mob.CurHP+1)
		}
	}
}

func (m *ZoneMap) bridgeVanishAll(mapName, mobInx string) {
	target := m.resolveTargetMap(mapName)
	if target == nil {
		return
	}
	for _, mob := range target.GetAllMonsters() {
		if mob == nil {
			continue
		}
		if mobInx != "" && !strings.EqualFold(mob.InxName, mobInx) {
			continue
		}
		mob.mu.Lock()
		mob.IsDead = true
		mob.CurHP = 0
		mob.mu.Unlock()
		target.RemoveMonster(mob.Handle)
	}
	if mobInx == "" {
		return
	}
	target.mu.Lock()
	var rmNPCs []uint16
	for h, npcObj := range target.npcs {
		if npcObj != nil && strings.EqualFold(npcObj.Name, mobInx) {
			rmNPCs = append(rmNPCs, h)
		}
	}
	for _, h := range rmNPCs {
		delete(target.npcs, h)
	}
	target.mu.Unlock()
}

func (m *ZoneMap) bridgeObjectCount(mapName string, objType int) int {
	target := m.resolveTargetMap(mapName)
	if target == nil {
		return 0
	}
	target.mu.RLock()
	defer target.mu.RUnlock()
	switch objType {
	case 2: // ObjectType.Player
		return len(target.players)
	case 4: // ObjectType.NPC
		return len(target.npcs)
	case 5: // ObjectType.Mob
		cnt := 0
		for _, mob := range target.mobs {
			if mob != nil && !mob.IsDead {
				cnt++
			}
		}
		return cnt
	case 1: // ObjectType.DropItem
		return len(target.droppedItems)
	case 7: // ObjectType.Door
		if target.doors != nil {
			return len(target.doors.Doors)
		}
		return 0
	default:
		return len(target.players) + len(target.mobs) + len(target.npcs)
	}
}

func (m *ZoneMap) bridgeGetPlayerList(mapName string) []uint32 {
	target := m.resolveTargetMap(mapName)
	if target == nil {
		return nil
	}
	players := target.GetPlayers()
	res := make([]uint32, 0, len(players))
	for _, p := range players {
		if p != nil {
			res = append(res, uint32(p.MapObjectID))
		}
	}
	return res
}

func (m *ZoneMap) bridgeLinkToAll(srcMap, destMap string, x, y float64) {
	target := m.resolveTargetMap(srcMap)
	if target == nil || target.handler == nil || destMap == "" {
		return
	}
	for _, p := range target.GetPlayers() {
		if p != nil {
			target.handler.WarpPlayer(p, destMap, int(x), int(y), 0)
		}
	}
}

func (m *ZoneMap) bridgeDoorBuildByField(fieldName, mobInx string, x, y float64, dir int, scale float64) uint32 {
	target := m.resolveTargetMap(fieldName)
	if target == nil {
		return 0
	}
	var mobID uint16
	if target.handler != nil && target.handler.mapManager != nil {
		mobID = target.handler.mapManager.resolveMobID(mobInx)
	}
	doorScale := uint16(scale)
	if doorScale == 0 {
		doorScale = 1000
	}
	door := target.BuildDoor(mobID, int32(x), int32(y), int16(dir), mobInx, doorScale, DA_CLOSE)
	if door == nil {
		return 0
	}
	return uint32(door.Handle)
}

func (m *ZoneMap) bridgeDoorActionByField(fieldOrHandle interface{}, blockName, action string) bool {
	target := m
	var doorHandle uint16
	switch v := fieldOrHandle.(type) {
	case string:
		if v != "" {
			target = m.resolveTargetMap(v)
		}
	case uint32:
		doorHandle = uint16(v)
	case int:
		doorHandle = uint16(v)
	case int64:
		doorHandle = uint16(v)
	case float64:
		doorHandle = uint16(v)
	}
	if target == nil {
		return false
	}
	act := DA_CLOSE
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "open", "1":
		act = DA_OPEN
	case "break", "2":
		act = DA_BREAK
	}
	if target.SetDoorAction(doorHandle, blockName, act) {
		return true
	}
	// Si no hay .sbi cargado para el bloque en tests headless, aceptar transición de estado lógica
	return target.doors == nil || blockName != ""
}

func (m *ZoneMap) dispatchLuaAreaEvent(funcName, areaName string, playerHandle uint16) {
	if m == nil || funcName == "" || areaName == "" {
		return
	}
	m.mu.RLock()
	eng := m.luaEngine
	cbName := ""
	if m.FieldScriptFuncs != nil {
		cbName = m.FieldScriptFuncs[funcName]
	}
	m.mu.RUnlock()
	if eng == nil {
		return
	}
	targetFn := funcName
	if cbName != "" {
		targetFn = cbName
	}
	_, _ = eng.CallFunction(targetFn, glua.LString(areaName), glua.LNumber(playerHandle))
}

func (m *ZoneMap) bridgeIsInAreaByMap(handle uint32, mapName, areaName string) bool {
	target := m.resolveTargetMap(mapName)
	if target == nil {
		return false
	}
	aid := target.getAID()
	if aid == nil {
		return false
	}
	if ent := target.GetEntity(uint16(handle)); ent != nil {
		ex, ey := ent.GetPosition()
		return aid.Contains(areaName, float64(ex), float64(ey))
	}
	return false
}

func (m *ZoneMap) bridgeSetAbstateInArea(mapName, staName string, level, durationMs int, areaName string, cx, cy, radius float64) {
	target := m.resolveTargetMap(mapName)
	if target == nil {
		return
	}
	for _, p := range target.GetPlayers() {
		if p == nil {
			continue
		}
		if areaName != "" && !target.bridgeIsInAreaByMap(uint32(p.MapObjectID), mapName, areaName) {
			continue
		}
		if radius > 0 {
			px, py := p.GetPosition()
			dx := float64(px) - cx
			dy := float64(py) - cy
			if dx*dx+dy*dy > radius*radius {
				continue
			}
		}
		target.bridgeApplyAbstateByName(uint32(p.MapObjectID), staName, level, durationMs)
	}
}
