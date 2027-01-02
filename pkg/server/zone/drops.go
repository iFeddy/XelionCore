package zone

import (
	"log"
	"math"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/combat"
	"github.com/iFeddy/XelionCore/pkg/data/drop"
	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

const (
	// DefaultDropOwnershipDuration define la ventana estándar de propiedad temporal tras morir un monstruo.
	DefaultDropOwnershipDuration = 30 * time.Second
	// DefaultDropDespawnAge define el tiempo máximo que un ítem permanece en el suelo antes de limpiarse.
	DefaultDropDespawnAge = 120 * time.Second

	// Modos oficiales de loteo en Party (Zone.exe CLooting::GetLooter @ 0x0042AB10 / LOOTING_TYPE).
	PartyLootFreeForAll = 0
	PartyLootSequential = 1
	PartyLootRandom     = 2
	PartyLootMaster     = 3
)

// RandomOptRule representa una regla de opción aleatoria de RandomOption.shn.
type RandomOptRule struct {
	OptionType uint8
	Min        uint32
	Max        uint32
	DropRate   uint32
}

// RandomOptCountRule representa una regla de cantidad máxima de opciones de RandomOptionCount.shn.
type RandomOptCountRule struct {
	LimitCount uint16
	DropRate   uint16
}

// RandomOptionCatalog indexa RandomOption.shn, RandomOptionCount.shn y ItemInfoServer.shn (RandomOptionDropGroup).
type RandomOptionCatalog struct {
	RulesByItem     map[string][]RandomOptRule
	CountsByItem    map[string][]RandomOptCountRule
	DropGroupByItem map[string]string // lower(ItemInfoServer.InxName) -> lower(RandomOptionDropGroup)
}

// PartyBonusTables indexa PartyBonusByMember.shn, PartyBonusByLvDiff.shn y PartyBonusLimit.shn.
type PartyBonusTables struct {
	ByMember    map[int]int      // eligibleCount -> ratio (1000 = 100%)
	ByLvDiff    map[int]int      // signed (playerLv - mobLv) -> ratio (1000 = 100%)
	LvDiffTable [301]int         // step-filled [-150..+150] (Zone.exe lh4ed_Load @ 0x00481A80)
	HasLvDiff   bool             // true si PartyBonusByLvDiff.shn cargó filas
	MaxLvLim    map[uint8]uint64 // level -> max bonus exp cap
	MaxMemK     int
	MaxDiffK    int
}

// LookupLvDiffHandicap replica LevelHandicap4ExpDrop::lh4ed_Handicap (re/XelZone.exe @ 0x00481810):
// devuelve el multiplicador en permille (1000 = 100%) para diff = playerLv - mobLv.
func (t *PartyBonusTables) LookupLvDiffHandicap(diff int) (int, bool) {
	if t == nil || !t.HasLvDiff {
		return 0, false
	}
	if diff < -150 {
		diff = -150
	} else if diff > 150 {
		diff = 150
	}
	return t.LvDiffTable[diff+150], true
}

var (
	randOptCache       sync.Map // *DataStore -> *RandomOptionCatalog
	partyCache         sync.Map // *DataStore -> *PartyBonusTables
	partyLootCursor    sync.Map // partyNo(int) -> *partyLootRotator
	itemDropGroupCache sync.Map // *DataStore -> *ItemDropGroupIndex
)

// ItemDropGroupIndex indexa ItemInfoServer.shn (DropGroupA / DropGroupB -> []*item.ItemInfo)
// replicando ItemDropFromMob::DropItemListInGroup::dilig_AppendItem en Zone.exe.
type ItemDropGroupIndex struct {
	ByGroup map[string][]*item.ItemInfo
}

func getItemDropGroupIndex(ds *DataStore) *ItemDropGroupIndex {
	if ds == nil || ds.ItemStore == nil {
		return nil
	}
	if v, ok := itemDropGroupCache.Load(ds); ok {
		return v.(*ItemDropGroupIndex)
	}
	idx := &ItemDropGroupIndex{
		ByGroup: make(map[string][]*item.ItemInfo),
	}
	if f := ds.GetSHN("ItemInfoServer"); f != nil {
		for _, row := range f.Rows {
			inx := strings.TrimSpace(row.GetString("InxName"))
			var info *item.ItemInfo
			if inx != "" {
				info, _ = ds.ItemStore.GetItemInfoByName(inx)
			}
			if info == nil {
				if id := row.GetUint16("ID"); id > 0 {
					info, _ = ds.ItemStore.GetItemInfo(id)
				}
			}
			if info == nil {
				continue
			}
			ga := strings.TrimSpace(row.GetString("DropGroupA"))
			gb := strings.TrimSpace(row.GetString("DropGroupB"))
			if ga != "" && ga != "-" {
				k := strings.ToLower(ga)
				idx.ByGroup[k] = append(idx.ByGroup[k], info)
			}
			if gb != "" && gb != "-" && !strings.EqualFold(gb, ga) {
				k := strings.ToLower(gb)
				idx.ByGroup[k] = append(idx.ByGroup[k], info)
			}
		}
	}
	actual, _ := itemDropGroupCache.LoadOrStore(ds, idx)
	return actual.(*ItemDropGroupIndex)
}

type partyLootRotator struct {
	mu  sync.Mutex
	idx int
}

func getRandomOptCatalog(ds *DataStore) *RandomOptionCatalog {
	if ds == nil {
		return nil
	}
	if v, ok := randOptCache.Load(ds); ok {
		return v.(*RandomOptionCatalog)
	}
	cat := &RandomOptionCatalog{
		RulesByItem:     make(map[string][]RandomOptRule),
		CountsByItem:    make(map[string][]RandomOptCountRule),
		DropGroupByItem: make(map[string]string),
	}
	if f := ds.GetSHN("ItemInfoServer"); f != nil {
		for _, row := range f.Rows {
			inx := strings.ToLower(strings.TrimSpace(row.GetString("InxName")))
			grp := strings.ToLower(strings.TrimSpace(row.GetString("RandomOptionDropGroup")))
			if inx != "" && grp != "" && grp != "-" {
				cat.DropGroupByItem[inx] = grp
			}
		}
	}
	if f := ds.GetSHN("RandomOption"); f != nil {
		for _, row := range f.Rows {
			inx := strings.ToLower(strings.TrimSpace(row.GetString("DropItemIndex")))
			if inx == "" {
				continue
			}
			cat.RulesByItem[inx] = append(cat.RulesByItem[inx], RandomOptRule{
				OptionType: uint8(row.GetInt("RandomOptionType")),
				Min:        uint32(row.GetInt("Min")),
				Max:        uint32(row.GetInt("Max")),
				DropRate:   uint32(row.GetInt("TypeDropRate")),
			})
		}
	}
	if f := ds.GetSHN("RandomOptionCount"); f != nil {
		for _, row := range f.Rows {
			inx := strings.ToLower(strings.TrimSpace(row.GetString("InxName")))
			if inx == "" {
				continue
			}
			cat.CountsByItem[inx] = append(cat.CountsByItem[inx], RandomOptCountRule{
				LimitCount: row.GetUint16("LimitCount"),
				DropRate:   row.GetUint16("LimitDropRate"),
			})
		}
	}
	actual, _ := randOptCache.LoadOrStore(ds, cat)
	return actual.(*RandomOptionCatalog)
}

func getPartyBonusTables(ds *DataStore) *PartyBonusTables {
	if ds == nil {
		return nil
	}
	if v, ok := partyCache.Load(ds); ok {
		return v.(*PartyBonusTables)
	}
	t := &PartyBonusTables{
		ByMember: make(map[int]int),
		ByLvDiff: make(map[int]int),
		MaxLvLim: make(map[uint8]uint64),
	}
	if f := ds.GetSHN("PartyBonusByMember"); f != nil {
		for _, row := range f.Rows {
			cnt := int(row.GetByte("PB_PartyMember"))
			if cnt == 0 {
				cnt = row.GetInt("PB_PartyMember")
			}
			ratio := int(row.GetUint16("PB_BonusRatio"))
			if ratio == 0 {
				ratio = row.GetInt("PB_BonusRatio")
			}
			t.ByMember[cnt] = ratio
			if cnt > t.MaxMemK {
				t.MaxMemK = cnt
			}
		}
	}
	if f := ds.GetSHN("PartyBonusByLvDiff"); f != nil && len(f.Rows) > 0 {
		type lvPoint struct {
			diff  int
			ratio int
		}
		points := make([]lvPoint, 0, len(f.Rows))
		for _, row := range f.Rows {
			diff := int(int16(row.GetUint16("PB_LvDiff")))
			ratio := int(row.GetUint16("PB_BonusRatio"))
			t.ByLvDiff[diff] = ratio
			points = append(points, lvPoint{diff: diff, ratio: ratio})
			if diff > t.MaxDiffK {
				t.MaxDiffK = diff
			}
		}
		sort.Slice(points, func(i, j int) bool { return points[i].diff < points[j].diff })
		// lh4ed_Load (re/XelZone.exe @ 0x00481A80): step-fill desde cada PB_LvDiff hasta +150
		for _, pt := range points {
			start := pt.diff
			if start < -150 {
				start = -150
			}
			for d := start; d <= 150; d++ {
				t.LvDiffTable[d+150] = pt.ratio
			}
		}
		t.HasLvDiff = true
	}
	if f := ds.GetSHN("PartyBonusLimit"); f != nil {
		for _, row := range f.Rows {
			lv := row.GetByte("PSE_ChrLv")
			lim := uint64(row.GetInt("PSE_ExpLimit"))
			if lv > 0 && lim > 0 {
				t.MaxLvLim[lv] = lim
			}
		}
	}
	actual, _ := partyCache.LoadOrStore(ds, t)
	return actual.(*PartyBonusTables)
}

// SpawnMonsterDrop coloca un ítem o Cen en el suelo con propiedad temporal y opciones aleatorias y difunde 0x1C0A.
func (m *ZoneMap) SpawnMonsterDrop(itemID uint16, lot uint32, flags int, x, y int32, dropMobHandle uint16, ownerCharID int, ownerDur time.Duration, allCanLoot bool, isCen bool, statOpts []item.ItemStatOption) *ZoneDroppedItem {
	if m == nil {
		return nil
	}
	var expiresAt time.Time
	if !allCanLoot && ownerCharID > 0 && ownerDur > 0 {
		expiresAt = time.Now().Add(ownerDur)
	}

	m.mu.Lock()
	h := m.allocDropHandleLocked()
	di := &ZoneDroppedItem{
		Handle:         h,
		ItemID:         itemID,
		Lot:            lot,
		Flags:          flags,
		X:              x,
		Y:              y,
		DropMobHandle:  dropMobHandle,
		Attr:           0x00,
		OwnerCharID:    ownerCharID,
		OwnerExpiresAt: expiresAt,
		AllCanLoot:     allCanLoot || ownerCharID == 0,
		IsCenDrop:      isCen,
		StatOptions:    statOpts,
		CreatedAt:      time.Now(),
	}
	if m.droppedItems == nil {
		m.droppedItems = make(map[uint16]*ZoneDroppedItem)
	}
	m.droppedItems[h] = di
	m.mu.Unlock()

	if m.grid != nil {
		m.grid.AddEntity(di)
	}

	// Zone.exe ShineDropItem::so_drpitm_CanLootingBitSet @ 0x0052A420:
	// envía 0x1C0A personalizado por jugador en AOI (bit 3 = 0x08 solo a quienes pueden recogerlo).
	m.BroadcastDropToAOI(di, di.CreatedAt)
	return di
}

// HandleMonsterDeath ejecuta el pipeline oficial completo cuando muere un monstruo:
// 1. EXP + Party/Raid sharing + RestExp + LevelUp + Fame
// 2. Drops probabilísticos (Cen, ItemDropTable, ItemDropGroup, CollectCard, RandomOption)
// 3. Propiedad temporal, AutoPick, MobKillAnnounce y GameLog Tipo 6
// 4. Progreso automático de títulos (CharacterTitleData.shn)
func (h *Handler) HandleMonsterDeath(zMap *ZoneMap, mob *ZoneMonster, killer *ZonePlayer) {
	if h == nil || zMap == nil || mob == nil {
		return
	}

	// Resolver killer si vino nil (ej. DoT/AoE) a partir del mayor daño registrado
	if killer == nil {
		topCharID := mob.TopDamageChar()
		if topCharID > 0 {
			killer = h.findPlayerInMapByCharID(zMap, topCharID)
		}
	}

	mob.mu.RLock()
	mobID := mob.MobID
	mobInx := mob.InxName
	mobHandle := mob.Handle
	mobX, mobY := mob.X, mob.Y
	mobLevel := mob.Level
	monEXP := mob.Exp
	expRange := mob.EXPRange
	allCanLoot := mob.AllCanLoot
	dmgSnap := make(map[int]uint64, len(mob.DamageContrib))
	for cid, d := range mob.DamageContrib {
		if cid > 0 && d > 0 {
			dmgSnap[cid] = uint64(d)
		}
	}
	mob.mu.RUnlock()

	if expRange <= 0 {
		expRange = 1500
	}

	// 1. Distribución de EXP multi-atacante / Solo / Party / Raid (Zone.exe el_ExpDistribute @ 0x004828B0)
	if monEXP > 0 && (killer != nil || len(dmgSnap) > 0) {
		h.distributeMonsterExp(zMap, mobID, mobHandle, mobX, mobY, mobLevel, monEXP, expRange, dmgSnap, killer)
		if killer != nil {
			h.AwardPetExpOnMobKill(killer, mob, uint64(monEXP), mobLevel)
		}
	}

	// 2. Generación de Drops (Cen, Items, Cartas) + AutoPick + GameLog Tipo 6
	// Zone.exe HitMeList::EnemyList::el_FindLooter @ 0x004822F0: el dueño/party del loot
	// se determina por el mayor daño total acumulado (individual o suma de party/raid), no por el último golpe.
	// Zone.exe dilfs_ItemDrop @ 0x0048F12E + macad_AbstateCheck @ 0x005D3880: abStateCnt selecciona la tabla
	// de drop para evaluar UNA sola vez (NO multiplica la tabla de loot).
	abStateCnt := 0
	if h.dataStore != nil && h.dataStore.MobCatalog != nil {
		abStateCnt = mob.EvalAbStateDropBonusWithSkillCatalog(h.dataStore.MobCatalog, h.dataStore.SkillCatalog)
	}
	looterOwnerCharID, looterPlayer := h.resolveTopDamageLooter(zMap, dmgSnap, killer)
	h.generateMonsterDrops(zMap, mobID, mobInx, mobHandle, mobX, mobY, mobLevel, expRange, allCanLoot, abStateCnt, looterOwnerCharID, looterPlayer, killer)

	// 2c. StateMob.shn: al morir un ConditionMobInx, limpiar AbStates vinculados en TargetMobInx vivos
	h.EvaluateStateMobOnDeath(zMap, mob)

	// 3. Anuncio oficial MobKillAnnounce.shn (0x2459 S2C global + 0x2458 S2S), MobKillLog.shn y BroadAtDead (0x244C S2S)
	if h.dataStore != nil && h.dataStore.MobCatalog != nil {
		if textIdx, hasAnn := h.dataStore.MobCatalog.KillAnnounce[mobID]; hasAnn {
			h.broadcastMobKillAnnounce(zMap, textIdx)
		}
		if h.dataStore.MobCatalog.KillLog[mobID] && h.gameLogDispatcher != nil {
			// AxialListMobKillLog::ali_Work (re/XelZone.exe @ 0x00429590): registrar cada jugador participante
			loggedAny := false
			for cid, dmg := range dmgSnap {
				if cid > 0 && dmg > 0 {
					h.gameLogDispatcher.EnqueueType8(7, cid, zMap.MapID, int(mobX), int(mobY), 0, int(mobID))
					loggedAny = true
				}
			}
			if !loggedAny && looterOwnerCharID > 0 {
				h.gameLogDispatcher.EnqueueType8(7, looterOwnerCharID, zMap.MapID, int(mobX), int(mobY), 0, int(mobID))
			}
		}
	}
	if mob.BroadAtDead {
		// ShineMob::so_KilledBy (re/XelZone.exe @ 0x00432A6C): 0x244C PROTO_NC_BAT_MOBSLAYER_CMD es S2S -> WorldManager
		if pkt := buildMobSlayerPacket(mob); pkt != nil {
			h.DispatchWMS("wms_NC_BAT_MOBSLAYER_CMD", map[string]interface{}{
				"mob_id":  mobID,
				"map":     zMap.MapID,
				"payload": pkt.Data(),
			})
		}
	}

	// 4. Progreso automático de títulos (Dept 24)
	if killer != nil && killer.Char != nil {
		h.OnMonsterKilledTitles(killer, mob)
		// 5. Progreso de misiones (Dept 17) y WeaponTitle (Dept 23)
		h.OnQuestMobKilled(killer, mobID)
		h.OnWeaponTitleMobKilled(killer, mobID)
	}
}

func (h *Handler) findPlayerInMapByCharID(zMap *ZoneMap, charID int) *ZonePlayer {
	if zMap == nil || charID <= 0 {
		return nil
	}
	zMap.mu.RLock()
	defer zMap.mu.RUnlock()
	for _, p := range zMap.players {
		if p != nil && p.Char != nil && p.Char.ID == charID {
			return p
		}
	}
	return nil
}

type expAttackerGroup struct {
	partyNo int
	dmg     uint64
	members []*ZonePlayer
}

// resolvePartyMembersInRange devuelve los miembros vivos de una party en zMap dentro de expRange del mob.
func (h *Handler) resolvePartyMembersInRange(zMap *ZoneMap, partyNo int, mobX, mobY int32, expRange int) []*ZonePlayer {
	if h.charRepo == nil || partyNo <= 0 {
		return nil
	}
	members, err := h.charRepo.GetPartyMembers(partyNo)
	if err != nil || len(members) == 0 {
		return nil
	}
	var inRange []*ZonePlayer
	seen := make(map[int]bool, len(members))
	for _, m := range members {
		if m == nil || seen[m.CharNo] {
			continue
		}
		p := h.findPlayerInMapByCharID(zMap, m.CharNo)
		if p == nil || p.Char == nil || p.State == 3 {
			continue
		}
		px, py := p.GetPosition()
		if math.Hypot(float64(px-int(mobX)), float64(py-int(mobY))) <= float64(expRange) {
			inRange = append(inRange, p)
			seen[m.CharNo] = true
		}
	}
	return inRange
}

// distributeMonsterExp replica HitMeList::EnemyList::el_ExpDistribute (0x004828B0 -> 0x00483360),
// GroupExpDistribute::NearFriendInformationSummary (0x00482500 - 0x004826B0) y la curva
// ExpRecalculation.json byLevelDiff (0x00481810).
// resolveRaidMembersInRange replica rt_GetNearRaidPlayer (re/XelZone.exe @ 0x005CE6D0):
// devuelve los miembros vivos de la raid raidID en zMap dentro de expRange del mob.
func (h *Handler) resolveRaidMembersInRange(zMap *ZoneMap, raidID int, mobX, mobY int32, expRange int) []*ZonePlayer {
	if zMap == nil || raidID <= 0 {
		return nil
	}
	var inRange []*ZonePlayer
	for _, p := range zMap.GetPlayers() {
		if p == nil || p.Char == nil || p.State == 3 || p.Char.CurHP <= 0 || p.RaidID != raidID {
			continue
		}
		px, py := p.GetPosition()
		if math.Hypot(float64(px-int(mobX)), float64(py-int(mobY))) <= float64(expRange) {
			inRange = append(inRange, p)
		}
	}
	return inRange
}

func (h *Handler) distributeMonsterExp(zMap *ZoneMap, mobID, mobHandle uint16, mobX, mobY int32, mobLevel uint8, monEXP uint32, expRange int, dmgSnap map[int]uint64, killer *ZonePlayer) {
	if monEXP == 0 {
		return
	}

	// 1. Agrupar contribuciones de daño por entidad (Raid, Party o Solo) dentro de expRange
	// Paridad Zone.exe el_ExpDistribute (0x004828B0) + ed_FindReidInfo (0x00483190).
	const raidKeyBase = 1_000_000_000
	groupsByKey := make(map[int]*expAttackerGroup)
	var orderedGroups []*expAttackerGroup
	var totalDmg uint64

	resolveGroupForPlayer := func(p *ZonePlayer) (key int, partyNo int, members []*ZonePlayer) {
		if p.RaidID > 0 {
			members = h.resolveRaidMembersInRange(zMap, p.RaidID, mobX, mobY, expRange)
			if len(members) == 0 {
				members = []*ZonePlayer{p}
			}
			return raidKeyBase + p.RaidID, 0, members
		}
		if h.charRepo != nil {
			if pno, _, _, err := h.charRepo.GetPartyByChar(p.Char.ID); err == nil && pno > 0 {
				partyNo = pno
			}
		}
		if partyNo > 0 {
			members = h.resolvePartyMembersInRange(zMap, partyNo, mobX, mobY, expRange)
			if len(members) == 0 {
				members = []*ZonePlayer{p}
			}
			return partyNo, partyNo, members
		}
		return -p.Char.ID, 0, []*ZonePlayer{p}
	}

	addContributor := func(p *ZonePlayer, dmg uint64) {
		if p == nil || p.Char == nil || p.State == 3 || dmg == 0 {
			return
		}
		px, py := p.GetPosition()
		if math.Hypot(float64(px-int(mobX)), float64(py-int(mobY))) > float64(expRange) {
			return
		}
		key, partyNo, members := resolveGroupForPlayer(p)
		grp, exists := groupsByKey[key]
		if !exists {
			grp = &expAttackerGroup{
				partyNo: partyNo,
				members: members,
			}
			groupsByKey[key] = grp
			orderedGroups = append(orderedGroups, grp)
		}
		grp.dmg += dmg
		totalDmg += dmg
	}

	for cid, d := range dmgSnap {
		if p := h.findPlayerInMapByCharID(zMap, cid); p != nil {
			addContributor(p, d)
		}
	}
	// Fallback cuando el mob muere sin daño registrado en DamageContrib (ej. kill directo/test)
	if len(orderedGroups) == 0 && killer != nil && killer.Char != nil && killer.State != 3 {
		_, partyNo, members := resolveGroupForPlayer(killer)
		orderedGroups = append(orderedGroups, &expAttackerGroup{
			partyNo: partyNo,
			dmg:     1,
			members: members,
		})
		totalDmg = 1
	}
	if len(orderedGroups) == 0 || totalDmg == 0 {
		return
	}

	partyTables := getPartyBonusTables(h.dataStore)

	for _, grp := range orderedGroups {
		groupExp := (uint64(monEXP) * grp.dmg) / totalDmg
		if groupExp == 0 {
			continue
		}
		nMembers := len(grp.members)
		if nMembers == 1 {
			p := grp.members[0]
			share := h.applyLevelDiffAndPlayerExpBonuses(p, groupExp, mobLevel)
			if share > 0 {
				h.AddPlayerExpAndCheckLevelUp(p, share, mobID, mobHandle, mobX, mobY, zMap.MapID)
			}
			continue
		}

		// Party / Raid: NearFriendInformationSummary (Zone.exe 0x00482500 - 0x004826B0 + lid_Call 0x004834F0)
		// 1. nfis_TopLevelFind
		var topLv uint8
		for _, p := range grp.members {
			if p.Char.Level > topLv {
				topLv = p.Char.Level
			}
		}

		// 2. nfis_BonusCheck (0x00482500):
		//    - sumBase = Σ(lv+5)^2
		//    - sumBonus = Σ(lv^2) para (topLv - lv) <= 20
		//    - eligibleBonusMembers = cantidad de miembros con (topLv - lv) <= 20 (lid_Call @ 0x00483538)
		var sumBase, sumBonus uint64
		eligibleBonusMembers := 0
		eligibleFlags := make([]bool, nMembers)
		for i, p := range grp.members {
			lv := uint64(p.Char.Level)
			sumBase += (lv + 5) * (lv + 5)
			if int(topLv)-int(p.Char.Level) <= 20 {
				sumBonus += lv * lv
				eligibleBonusMembers++
				eligibleFlags[i] = true
			}
		}
		if sumBase == 0 {
			continue
		}

		// 3. Ratio de bonus por cantidad de miembros ELEGIBLES (lid_Call @ 0x00483538..0x00483557)
		memberRatio := 1000
		if eligibleBonusMembers > 0 {
			if partyTables != nil {
				if r, ok := partyTables.ByMember[eligibleBonusMembers]; ok {
					memberRatio = r
				} else if eligibleBonusMembers > partyTables.MaxMemK && partyTables.MaxMemK > 0 {
					memberRatio = partyTables.ByMember[partyTables.MaxMemK]
				}
			} else if h.dataStore != nil && h.dataStore.CombatStore != nil {
				memberRatio = h.dataStore.CombatStore.GetPartyExpBonus(eligibleBonusMembers)
			}
		}

		var bonusPool uint64
		if memberRatio > 1000 {
			bonusPool = (groupExp * uint64(memberRatio-1000)) / 1000
		}

		// 4. nfis_ExpBase (0x004825A0) + nfis_ExpBonus (0x00482620)
		shares := make([]uint64, nMembers)
		for i, p := range grp.members {
			lv := uint64(p.Char.Level)
			share := (groupExp * (lv + 5) * (lv + 5)) / sumBase
			if eligibleFlags[i] && sumBonus > 0 && bonusPool > 0 {
				share += (bonusPool * lv * lv) / sumBonus
			}
			shares[i] = share
		}

		// 5. nfis_ExpLimitCut (0x00482560) + redistribución de excedente (lid_Call @ 0x00483596..0x0048359F)
		if partyTables != nil && len(partyTables.MaxLvLim) > 0 {
			var overflow uint64
			capped := make([]bool, nMembers)
			for i, p := range grp.members {
				if lim, ok := partyTables.MaxLvLim[p.Char.Level]; ok && lim > 0 && shares[i] > lim {
					overflow += shares[i] - lim
					shares[i] = lim
					capped[i] = true
				}
			}
			if overflow > 0 {
				var uncappedWeight uint64
				for i, p := range grp.members {
					if !capped[i] && eligibleFlags[i] {
						lv := uint64(p.Char.Level)
						uncappedWeight += lv * lv
					}
				}
				if uncappedWeight > 0 {
					for i, p := range grp.members {
						if !capped[i] && eligibleFlags[i] {
							lv := uint64(p.Char.Level)
							shares[i] += (overflow * lv * lv) / uncappedWeight
							if lim, ok := partyTables.MaxLvLim[p.Char.Level]; ok && lim > 0 && shares[i] > lim {
								shares[i] = lim
							}
						}
					}
				}
			}
		}

		// 6. nfis_ExpDistribute (0x004826B0)
		for i, p := range grp.members {
			share := h.applyLevelDiffAndPlayerExpBonuses(p, shares[i], mobLevel)
			if share > 0 {
				h.AddPlayerExpAndCheckLevelUp(p, share, mobID, mobHandle, mobX, mobY, zMap.MapID)
			}
		}
	}
}

// applyLevelDiffAndPlayerExpBonuses aplica PartyBonusByLvDiff.shn (lh4ed_Handicap @ 0x00481810,
// con fallback a ExpRecalculation.json byLevelDiff) y los multiplicadores de EXP del jugador
// (AbState SAA_EXPRATE + ChargedBuff + RestExp) acotados a Common.MaxExpBonus.
func (h *Handler) applyLevelDiffAndPlayerExpBonuses(p *ZonePlayer, baseExp uint64, mobLevel uint8) uint64 {
	if p == nil || p.Char == nil || baseExp == 0 {
		return 0
	}
	// ChargedEffect enum 38 (ExpHold): bloquea ganancia de experiencia mientras esté activo
	if p.ChargedBonuses.ExpHold {
		return 0
	}

	// 1. Curva oficial por diferencia de nivel (playerLevel - mobLevel)
	exp := baseExp
	diff := int(p.Char.Level) - int(mobLevel)
	lvRate := -1
	if pt := getPartyBonusTables(h.dataStore); pt != nil {
		if r, ok := pt.LookupLvDiffHandicap(diff); ok {
			lvRate = r
		}
	}
	if lvRate < 0 && h.dataStore != nil && h.dataStore.CombatStore != nil {
		lvRate = h.dataStore.CombatStore.GetLevelDiffExpRate(diff)
	}
	if lvRate >= 0 {
		if lvRate == 0 {
			return 0
		}
		exp = (exp * uint64(lvRate)) / 1000
		if exp == 0 {
			exp = 1
		}
	}

	// 2. Multiplicadores de jugador: AbState (SAA_EXPRATE) + ChargedBuff (EXPCard/SoulEvolution) + RestExp,
	// acotados a Common.MaxExpBonus (3000 = 300%, o más si el ChargedBuff supera 300%).
	bonusRate := 1000
	if p.AbExpRate > 0 {
		bonusRate += p.AbExpRate
	}
	if p.ChargedBonuses.ExpRatePermille > 0 {
		bonusRate += p.ChargedBonuses.ExpRatePermille
	}
	if restAdd := h.getRestExpAddRate(p); restAdd > 0 {
		bonusRate += restAdd
	}
	maxBonus := 3000
	if h.dataStore != nil && h.dataStore.CombatStore != nil {
		if mb := h.dataStore.CombatStore.Common().MaxExpBonus; mb > 0 {
			maxBonus = mb
		}
	}
	if bonusRate > maxBonus {
		bonusRate = maxBonus
	}
	if bonusRate != 1000 {
		exp = (exp * uint64(bonusRate)) / 1000
		if exp == 0 {
			exp = 1
		}
	}
	return exp
}

func (h *Handler) getRestExpAddRate(p *ZonePlayer) int {
	if h.dataStore == nil || h.dataStore.CombatStore == nil || p == nil || p.Char == nil {
		return 0
	}
	common := h.dataStore.CombatStore.Common()
	if common.RestExpRate <= 1000 {
		return 0
	}

	hasRestBonus := p.RestExpBonusRate > 0
	if !hasRestBonus && h.charRepo != nil {
		if t, err := h.charRepo.GetRestExpExecTime(p.Char.ID); err == nil && !t.IsZero() {
			minDur := time.Duration(common.MinNeedTime) * time.Second
			if minDur <= 0 {
				minDur = 6 * time.Hour
			}
			if time.Since(t) >= minDur {
				hasRestBonus = true
			}
		}
	}
	if !hasRestBonus {
		return 0
	}
	return common.RestExpRate - 1000
}

// AddPlayerExpAndCheckLevelUp añade EXP al jugador, gestiona múltiples subidas de nivel y emite paquetes + GameLog.
// Verificado en Zone.exe sp_GainExp (0x0042D830): emite PROTO_NC_BAT_EXPGAIN_CMD (0x240B, 6B),
// PROTO_NC_BAT_LEVELUP_CMD (0x240C, 235B) y broadcast PROTO_NC_BAT_SUMEONELEVELUP_CMD (0x240D, 4B).
func (h *Handler) AddPlayerExpAndCheckLevelUp(p *ZonePlayer, expGain uint64, mobID, mobHandle uint16, mobX, mobY int32, mapID string) {
	if p == nil || p.Char == nil || expGain == 0 {
		return
	}

	// Aplicar multiplicadores GM (&expbonus / &fieldbonus) a la EXP de monstruos.
	if mobID > 0 {
		if rate := getGMExpBonus(mapID); rate > 0 && rate != 100 {
			expGain = expGain * uint64(rate) / 100
			if expGain == 0 {
				expGain = 1
			}
		}
	}

	p.Char.TCharacterState.Exp += int64(expGain)

	// Cliente recibe PROTO_NC_BAT_EXPGAIN_CMD (0x240B, 6B payload = 8B wire)
	if p.Client != nil {
		expGainVal := uint32(expGain)
		if expGain > math.MaxUint32 {
			expGainVal = math.MaxUint32
		}
		expCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_EXPGAIN_CMD)
		expCmd.WriteUint32(expGainVal)
		expCmd.WriteUint16(mobHandle)
		_ = p.Client.SendPacket(expCmd)
	}

	var cs *combat.Store
	if h.dataStore != nil {
		cs = h.dataStore.CombatStore
	}
	maxLv := 125
	if cs != nil {
		if m := cs.MaxLevel(); m > 0 {
			maxLv = m
		}
		if c := cs.Common(); c.LevelLimit > 0 && c.LevelLimit < maxLv {
			maxLv = c.LevelLimit
		}
	}

	leveledUp := false
	for int(p.Char.Level) < maxLv {
		if cs == nil {
			break
		}
		nextExp, ok := cs.GetNextExp(int(p.Char.Level))
		if !ok || nextExp <= 0 || p.Char.TCharacterState.Exp < int64(nextExp) {
			break
		}

		p.Char.Level++
		p.Char.TCharacter.Level = p.Char.Level
		leveledUp = true

		// Actualizar ClassParam + equipo/opciones + recarga total de HP/SP al subir nivel (antes de serializar CHAR_PARAMETER_DATA)
		if h.classStore != nil {
			if lp, ok := h.classStore.GetParam(JobToClassName(p.Char.Job), int(p.Char.Level)); ok && lp != nil {
				p.LevelParam = *lp
			}
		}
		h.recalcPlayerEquipStatsFromDB(p)
		p.RecalculateBaseVitals(h.dataStore)
		p.Char.CurHP = int(p.EffectiveMaxHP())
		p.Char.CurSP = int(p.EffectiveMaxSP())

		prevExp, newNext := cs.GetExpProgression(int(p.Char.Level))
		p.PrevExp = uint64(prevExp)
		p.NextExp = uint64(newNext)

		if p.Client != nil {
			// PROTO_NC_BAT_LEVELUP_CMD (0x240C, 235B payload = 237B = 0xED wire): level(1), mobhandle(2), newparam(232)
			lvCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_LEVELUP_CMD)
			lvCmd.WriteByte(p.Char.Level)
			lvCmd.WriteUint16(mobHandle)
			p.WriteDetailedInfoExtra(lvCmd, true)
			_ = p.Client.SendPacket(lvCmd)

			h.syncPlayerVitals(p) //actualiza hp, sp max hp, max sp
			// Zone.exe @ 0x0058BD10: notificar puntos de atributo disponibles tras subir nivel (0x105B)
			h.sendRemainStatPoints(p)
		}

		if p.CurrentMap != nil {
			// PROTO_NC_BAT_SUMEONELEVELUP_CMD (0x240D, 4B payload = 6B wire): levelupplayer(2), mobhandle(2)
			someoneLv := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SUMEONELEVELUP_CMD)
			someoneLv.WriteUint16(p.MapObjectID)
			someoneLv.WriteUint16(mobHandle)
			p.CurrentMap.Broadcast(someoneLv, p.MapObjectID)
		}

		// Notificar a WorldService subida de nivel para puntos/buffs/graduación de Guild Academy
		h.DispatchWMS("wms_NC_GUILD_ACADEMY_MEMBER_LEVELUP_CMD", map[string]interface{}{
			"char_id": p.Char.ID,
			"level":   int(p.Char.Level),
		})

		if h.gameLogDispatcher != nil {
			h.gameLogDispatcher.EnqueueType2(1, p.Char.ID, mapID, int(mobX), int(mobY), 0, int(p.Char.Level), 0)
		}

		// AnnounceData.shn Type 4: '"%s" has just become level %d. Congratulations!' (Value=20)
		h.EmitSystemAnnounce(4, uint32(p.Char.Level), p.Char.Name, int(p.Char.Level))

		h.OnPlayerLevelUpTitles(p)
	}

	if h.charRepo != nil {
		if err := h.charRepo.SaveCharLevelExp(p.Char.ID, int16(p.Char.Level), p.Char.TCharacterState.Exp); err != nil {
			log.Printf("[Zone][Drops] Error SaveCharLevelExp char %d: %v", p.Char.ID, err)
		}
	}

	if h.gameLogDispatcher != nil {
		// Tipo 6 nType=2: ganancia de experiencia por muerte de mob (PROTO_NC_LOG_GAME_MKED)
		h.gameLogDispatcher.EnqueueType6(2, p.Char.ID, mapID, int(mobX), int(mobY), 0, int(mobID), int64(expGain))
	}

	_ = leveledUp
}

// computeDropRateMultiplier replica ItemDropFromMob::DropItemListForSpecies::dilfs_ItemDrop
// (Zone.exe @ 0x0048EF80 - 0x0048F05B):
// usa el nivel de killer (`so_KilledBy` pasa `edi=killer` a `dic_ItemDrop` -> `dilfs_ItemDrop`),
// aplicando `1000` si diff<0, `(10 - diff) * 100` si diff>=0 (0% a partir de +10 niveles),
// más bonus de AbState/charm del killer (`AbDropRate`) y `FieldDropRateBonus`.
func computeDropRateMultiplier(zMap *ZoneMap, killer *ZonePlayer, mobLevel uint8) int {
	mult := 1000
	if zMap != nil {
		if gmRate := getGMItemBonus(zMap.MapID); gmRate > 0 && gmRate != 100 {
			mult = mult * gmRate / 100
		}
	}
	if killer != nil && killer.Char != nil {
		diff := int(killer.Char.Level) - int(mobLevel)
		if diff >= 0 {
			mult = (10 - diff) * 100
			if mult < 0 {
				mult = 0
			}
		}
		if killer.AbDropRate != 0 {
			mult += killer.AbDropRate
		}
		if killer.ChargedBonuses.DropRatePermille > 0 {
			mult += killer.ChargedBonuses.DropRatePermille
		}
	}
	if zMap != nil && zMap.FieldDropRateBonus != 0 {
		mult += zMap.FieldDropRateBonus
	}
	if mult < 0 {
		mult = 0
	}
	return mult
}

func effectiveDropRate(baseRate, dropMult int) int {
	if baseRate <= 0 || dropMult <= 0 {
		return 0
	}
	eff := (int64(baseRate) * int64(dropMult)) / 1000
	if eff <= 0 {
		return 0
	}
	if eff > 1_000_000 {
		return 1_000_000
	}
	return int(eff)
}

// resolveTopDamageLooter replica HitMeList::EnemyList::el_FindLooter (Zone.exe @ 0x004822F0):
// agrupa el daño acumulado por entidad (Party o Solo) y elige al dueño/jugador representativo
// de la entidad con mayor daño total acumulado (en lugar del último golpe).
func (h *Handler) resolveTopDamageLooter(zMap *ZoneMap, dmgSnap map[int]uint64, killer *ZonePlayer) (int, *ZonePlayer) {
	type dmgEntity struct {
		totalDmg    uint64
		topCharID   int
		topCharDmg  uint64
		topPlayer   *ZonePlayer
	}
	entities := make(map[int]*dmgEntity)
	var best *dmgEntity

	const raidKeyBase = 1_000_000_000
	for cid, d := range dmgSnap {
		if cid <= 0 || d == 0 {
			continue
		}
		pObj := h.findPlayerInMapByCharID(zMap, cid)
		key := -cid
		if pObj != nil && pObj.RaidID > 0 {
			key = raidKeyBase + pObj.RaidID
		} else if h.charRepo != nil {
			if pno, _, _, err := h.charRepo.GetPartyByChar(cid); err == nil && pno > 0 {
				key = pno
			}
		}
		ent := entities[key]
		if ent == nil {
			ent = &dmgEntity{}
			entities[key] = ent
		}
		ent.totalDmg += d
		if d > ent.topCharDmg || (d == ent.topCharDmg && (ent.topCharID == 0 || cid < ent.topCharID)) {
			ent.topCharDmg = d
			ent.topCharID = cid
			ent.topPlayer = pObj
		}
	}

	for _, ent := range entities {
		if best == nil || ent.totalDmg > best.totalDmg {
			best = ent
		}
	}
	if best != nil && best.topCharID > 0 {
		return best.topCharID, best.topPlayer
	}
	if killer != nil && killer.Char != nil {
		return killer.Char.ID, killer
	}
	return 0, nil
}

// resolveDropLooter implementa CLooting::GetLooter (Zone.exe @ 0x0042AB10):
//   - FFA (0): owner=0, allCanLoot=true
//   - Sequential (1): rota entre los miembros cercanos de la party/raid con cursor por entidad
//   - Random (2): miembro aleatorio entre los miembros cercanos de la party/raid
//   - Master (3): recolector designado (LooterCharID) o líder de la party/raid (masterCharNo)
func (h *Handler) resolveDropLooter(zMap *ZoneMap, mobX, mobY int32, expRange int, allCanLoot bool, defaultOwner int, looter *ZonePlayer) (int, bool) {
	if allCanLoot {
		return 0, true
	}
	if looter == nil || looter.Char == nil {
		return defaultOwner, false
	}
	if zMap != nil && !CanMapParty(zMap) {
		return defaultOwner, false
	}

	// 1. Si el jugador pertenece a una Raid activa sincronizada vía wms_NC_RAID_ZONE_*
	if looter.RaidID > 0 {
		members := h.resolveRaidMembersInRange(zMap, looter.RaidID, mobX, mobY, expRange)
		if len(members) <= 1 {
			return defaultOwner, false
		}
		cursorKey := 1_000_000_000 + looter.RaidID
		switch int(looter.RaidLootMode) {
		case PartyLootFreeForAll:
			return 0, true
		case PartyLootSequential:
			v, _ := partyLootCursor.LoadOrStore(cursorKey, &partyLootRotator{})
			rot := v.(*partyLootRotator)
			rot.mu.Lock()
			picked := members[rot.idx%len(members)]
			rot.idx = (rot.idx + 1) % len(members)
			rot.mu.Unlock()
			return picked.Char.ID, false
		case PartyLootRandom:
			picked := members[rand.Intn(len(members))]
			return picked.Char.ID, false
		case PartyLootMaster:
			if looter.RaidLooterCharID > 0 {
				return looter.RaidLooterCharID, false
			}
			if looter.RaidLeaderCharID > 0 {
				return looter.RaidLeaderCharID, false
			}
			return defaultOwner, false
		default:
			return defaultOwner, false
		}
	}

	if h.charRepo == nil {
		return defaultOwner, false
	}
	partyNo, masterCharNo, rawFlags, err := h.charRepo.GetPartyByChar(looter.Char.ID)
	if err != nil || partyNo <= 0 {
		return defaultOwner, false
	}
	members := h.resolvePartyMembersInRange(zMap, partyNo, mobX, mobY, expRange)
	if len(members) <= 1 {
		return defaultOwner, false
	}
	// PartyManager guarda flags = (lootType << 8) | itemGrade en tParty.nFlags.
	// Compatibilidad: si rawFlags <= 3 y > 0 (tests directos sin shift), tomar rawFlags; de lo contrario (rawFlags >> 8) & 0xFF.
	lootMode := (rawFlags >> 8) & 0xFF
	if lootMode == 0 && rawFlags > 0 && rawFlags <= 3 {
		lootMode = rawFlags
	}
	if lootMode == 0 && looter.PartyLootMode > 0 {
		lootMode = int(looter.PartyLootMode)
	}
	switch lootMode {
	case PartyLootFreeForAll:
		return 0, true
	case PartyLootSequential:
		v, _ := partyLootCursor.LoadOrStore(partyNo, &partyLootRotator{})
		rot := v.(*partyLootRotator)
		rot.mu.Lock()
		picked := members[rot.idx%len(members)]
		rot.idx = (rot.idx + 1) % len(members)
		rot.mu.Unlock()
		return picked.Char.ID, false
	case PartyLootRandom:
		picked := members[rand.Intn(len(members))]
		return picked.Char.ID, false
	case PartyLootMaster:
		if looter.PartyLooterCharID > 0 {
			return looter.PartyLooterCharID, false
		}
		if masterCharNo > 0 {
			return masterCharNo, false
		}
		return defaultOwner, false
	default:
		return defaultOwner, false
	}
}

// computeDropStages replica el doble roll oficial de dilfs_ItemDrop (0x0048EF80) + dilfs_DropByRate (0x0048E9A8):
//   - Stage 1 (permille /1000): lvHandicap + paramDropRateBonus (AbDropRate + ChargedBuff)
//   - Stage 2 (permille /1000): 1000 + paramDropRateBonus + FieldDropRateBonus
func computeDropStages(zMap *ZoneMap, killer *ZonePlayer, mobLevel uint8) (stage1Permille int, stage2Mult int) {
	lvHandicap := 1000
	paramBonus := 0
	if killer != nil && killer.Char != nil {
		diff := int(killer.Char.Level) - int(mobLevel)
		if diff >= 0 {
			lvHandicap = (10 - diff) * 100
			if lvHandicap < 0 {
				lvHandicap = 0
			}
		}
		if killer.AbDropRate != 0 {
			paramBonus += killer.AbDropRate
		}
		if killer.ChargedBonuses.DropRatePermille > 0 {
			paramBonus += killer.ChargedBonuses.DropRatePermille
		}
	}
	stage1Permille = lvHandicap + paramBonus
	if stage1Permille < 0 {
		stage1Permille = 0
	}
	stage2Mult = 1000 + paramBonus
	if zMap != nil && zMap.FieldDropRateBonus != 0 {
		stage2Mult += zMap.FieldDropRateBonus
	}
	if stage2Mult < 0 {
		stage2Mult = 0
	}
	return stage1Permille, stage2Mult
}

// rollDropTwoStage ejecuta el doble roll oficial de re/XelZone.exe (dilfs_DropByRate @ 0x0048E9A8..0x0048E9F0):
//   1) rand(1000) < stage1Permille
//   2) rand(1_000_000) < baseRate * stage2Mult / 1000
func rollDropTwoStage(baseRate, stage1Permille, stage2Mult int) bool {
	if baseRate <= 0 || stage1Permille <= 0 || stage2Mult <= 0 {
		return false
	}
	if stage1Permille < 1000 && rand.Intn(1000) >= stage1Permille {
		return false
	}
	effRate := effectiveDropRate(baseRate, stage2Mult)
	return effRate > 0 && rand.Intn(1_000_000) < effRate
}

func (h *Handler) generateMonsterDrops(zMap *ZoneMap, mobID uint16, mobInx string, mobHandle uint16, mobX, mobY int32, mobLevel uint8, expRange int, allCanLoot bool, abStateCnt int, ownerCharID int, looterPlayer *ZonePlayer, killer *ZonePlayer) {
	if h.dataStore == nil || h.itemStore == nil {
		return
	}

	stage1Permille, stage2Mult := computeDropStages(zMap, killer, mobLevel)
	if stage1Permille <= 0 || stage2Mult <= 0 {
		return
	}

	looterRef := looterPlayer
	if looterRef == nil {
		looterRef = killer
	}

	spawnCount := 0
	offsetPos := func() (int32, int32) {
		ang := float64(spawnCount) * 1.15
		dist := 18.0 + float64(spawnCount%4)*6.0
		spawnCount++
		return mobX + int32(math.Cos(ang)*dist), mobY + int32(math.Sin(ang)*dist)
	}

	// A. Drops de tabla oficial (ItemDropTable.json + ItemDropGroup.json)
	if h.dataStore.DropStore != nil {
		if tbl, ok := h.dataStore.DropStore.GetMobDrop(mobInx); ok && tbl != nil {
			// dilfs_Drop (0x0048EC64): validar MapArea ("-" = cualquier mapa)
			mapArea := strings.TrimSpace(tbl.MapArea)
			areaOK := mapArea == "" || mapArea == "-" || strings.EqualFold(mapArea, zMap.EffectiveBaseMapID()) || strings.EqualFold(mapArea, zMap.MapID)
			// dilfs_ItemDrop (0x0048F12E): validar abStateCnt mínimo requerido por la tabla
			abOK := tbl.AbStateCnt <= 0 || abStateCnt >= tbl.AbStateCnt

			if areaOK && abOK {
				excluded := make(map[string]bool, len(tbl.ExcludedItems))
				for _, ex := range tbl.ExcludedItems {
					excluded[strings.ToLower(strings.TrimSpace(ex))] = true
				}

				// 1. Money / Cen
				if tbl.Money.Rate > 0 && tbl.Money.Max >= tbl.Money.Min && tbl.Money.Max > 0 {
					if rollDropTwoStage(tbl.Money.Rate, stage1Permille, stage2Mult) {
						cenAmt := tbl.Money.Min
						if tbl.Money.Max > tbl.Money.Min {
							cenAmt += rand.Intn(tbl.Money.Max - tbl.Money.Min + 1)
						}
						if cenAmt > 0 {
							dx, dy := offsetPos()
							moneyItemID := h.resolveMoneyItemID()
							dropOwner, dropFFA := h.resolveDropLooter(zMap, mobX, mobY, expRange, allCanLoot, ownerCharID, looterRef)
							_ = zMap.SpawnMonsterDrop(moneyItemID, uint32(cenAmt), cenAmt, dx, dy, mobHandle, dropOwner, DefaultDropOwnershipDuration, dropFFA, true, nil)
							if h.gameLogDispatcher != nil {
								h.gameLogDispatcher.EnqueueType6(1, dropOwner, zMap.MapID, int(dx), int(dy), 0, int(moneyItemID), int64(cenAmt))
							}
						}
					}
				}

				// 2. TradeBoxes
				for _, tb := range tbl.TradeBoxes {
					if rollDropTwoStage(tb.Rate, stage1Permille, stage2Mult) {
						dropOwner, dropFFA := h.resolveDropLooter(zMap, mobX, mobY, expRange, allCanLoot, ownerCharID, looterRef)
						h.rollAndSpawnDropEntry(zMap, tb.Box, 1, 0, 0, excluded, offsetPos, mobHandle, dropOwner, dropFFA, killer)
					}
				}

				// 3. Drops regulares o grupos
				for _, de := range tbl.Drops {
					// dilfs_Drop (0x0048ECF6): solo entradas con rule == 'r' (saltea rule == '-')
					if r := strings.TrimSpace(de.Rule); r != "" && !strings.EqualFold(r, "r") {
						continue
					}
					// dilfs_DropByRate (0x0048EA15): Num == 0 es entrada deshabilitada/agotada (NO cantidad de ítems; -1/0xFFFF = ilimitado)
					if de.Num == 0 {
						continue
					}
					if rollDropTwoStage(de.Rate, stage1Permille, stage2Mult) {
						dropOwner, dropFFA := h.resolveDropLooter(zMap, mobX, mobY, expRange, allCanLoot, ownerCharID, looterRef)
						h.rollAndSpawnDropEntry(zMap, de.Item, 1, de.MinUpgrade, de.MaxUpgrade, excluded, offsetPos, mobHandle, dropOwner, dropFFA, killer)
					}
				}
			}
		}
	}

	// B. Drops de Cartas de Colección (CollectCardMobGroup.shn + CollectCardDropRate.shn)
	if h.dataStore.CollectCatalog != nil && mobInx != "" {
		cards := h.dataStore.CollectCatalog.CardsForMob(mobInx)
		for _, c := range cards {
			if rollDropTwoStage(int(c.DropRate), stage1Permille, stage2Mult) {
				if info, ok := h.itemStore.GetItemInfoByName(c.ItemInx); ok && info != nil {
					dx, dy := offsetPos()
					dropOwner, dropFFA := h.resolveDropLooter(zMap, mobX, mobY, expRange, allCanLoot, ownerCharID, looterRef)
					_ = zMap.SpawnMonsterDrop(info.ID, 1, 1, dx, dy, mobHandle, dropOwner, DefaultDropOwnershipDuration, dropFFA, false, nil)
					if h.gameLogDispatcher != nil {
						h.gameLogDispatcher.EnqueueType6(1, dropOwner, zMap.MapID, int(dx), int(dy), 0, int(info.ID), 1)
					}
				}
			}
		}
	}
}

func (h *Handler) rollAndSpawnDropEntry(
	zMap *ZoneMap,
	targetInx string,
	qty int,
	minUp int,
	maxUp int,
	excluded map[string]bool,
	offsetPos func() (int32, int32),
	mobHandle uint16,
	ownerCharID int,
	allCanLoot bool,
	killer *ZonePlayer,
) {
	itemInx := targetInx
	var groupUpgradeRates []int
	if entries, isGrp := h.dataStore.DropStore.GetGroup(targetInx); isGrp && len(entries) > 0 {
		chosen := entries[rand.Intn(len(entries))]
		itemInx = chosen.ItemID
		groupUpgradeRates = chosen.UpgradeRates
		// ItemAttrCls_DwrdLot::iac_DropItemMake (0x0063F990): MinQuantity + ((MaxQuantity - MinQuantity + 1) * rand(1000)) / 1000
		if chosen.MaxQuantity >= chosen.MinQuantity && chosen.MaxQuantity > 0 {
			qty = chosen.MinQuantity
			if chosen.MaxQuantity > chosen.MinQuantity {
				qty += ((chosen.MaxQuantity - chosen.MinQuantity + 1) * rand.Intn(1000)) / 1000
			}
		}
	}
	if itemInx == "" {
		return
	}
	var info *item.ItemInfo
	if direct, ok := h.itemStore.GetItemInfoByName(itemInx); ok && direct != nil {
		if excluded[strings.ToLower(strings.TrimSpace(direct.InxName))] {
			return
		}
		info = direct
	} else if grpIdx := getItemDropGroupIndex(h.dataStore); grpIdx != nil {
		if pool := grpIdx.ByGroup[strings.ToLower(strings.TrimSpace(itemInx))]; len(pool) > 0 {
			var eligible []*item.ItemInfo
			for _, cand := range pool {
				if cand != nil && !excluded[strings.ToLower(strings.TrimSpace(cand.InxName))] {
					eligible = append(eligible, cand)
				}
			}
			if len(eligible) > 0 {
				info = eligible[rand.Intn(len(eligible))]
			}
		}
	}
	if info == nil {
		return
	}
	if qty <= 0 {
		qty = 1
	}

	flags := qty
	// dilig_Drop (re/XelZone.exe @ 0x0048E4A8): topear upgrade por ItemInfo.UpLimit ([edx+0xF0])
	maxAllowedUp := int(info.UpLimit)
	if maxAllowedUp <= 0 {
		maxAllowedUp = 15
	}
	var upgradeLv byte
	if maxUp > 0 || minUp > 0 {
		if minUp < 0 {
			minUp = 0
		}
		if maxUp < minUp {
			maxUp = minUp
		}
		upg := minUp
		if maxUp > minUp {
			upg += rand.Intn(maxUp - minUp + 1)
		}
		if upg > maxAllowedUp {
			upg = maxAllowedUp
		}
		upgradeLv = byte(upg)
	} else if len(groupUpgradeRates) > 0 {
		// ItemAttrCls_Weapon::iac_DropItemMake (0x0063F9DF): umbrales acumulados UpgradeRates[0..15] sobre rand(1000)
		hasRates := false
		for _, r := range groupUpgradeRates {
			if r > 0 {
				hasRates = true
				break
			}
		}
		if hasRates {
			roll := rand.Intn(1000)
			for lvl, threshold := range groupUpgradeRates {
				if threshold > roll {
					if lvl > maxAllowedUp {
						lvl = maxAllowedUp
					}
					upgradeLv = byte(lvl)
					break
				}
			}
		}
	}

	opts := h.RollItemRandomOptions(info.InxName)
	dx, dy := offsetPos()
	ownerDur := DefaultDropOwnershipDuration
	if info.LootingMs > 0 {
		ownerDur = time.Duration(info.LootingMs) * time.Millisecond
	}
	di := zMap.SpawnMonsterDrop(info.ID, uint32(qty), flags, dx, dy, mobHandle, ownerCharID, ownerDur, allCanLoot, false, opts)
	if di != nil {
		if upgradeLv > 0 {
			di.UpgradeLevel = upgradeLv
		}
		if info.VanishMs > 0 {
			di.DespawnAfter = time.Duration(info.VanishMs) * time.Millisecond
		}
	}

	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueType6(1, ownerCharID, zMap.MapID, int(dx), int(dy), 0, int(info.ID), int64(qty))
	}
	if h.shouldLogItemDrop(info.ID) {
		log.Printf("[Zone][ItemDropLog] Map=%s OwnerChar=%d ItemID=%d(%s) Qty=%d Upg=+%d Opts=%d Pos=(%d,%d)",
			zMap.MapID, ownerCharID, info.ID, info.InxName, qty, upgradeLv, len(opts), dx, dy)
	}
}

// RollItemRandomOptions genera opciones aleatorias oficiales desde RandomOptionCount.shn + RandomOption.shn + RandomOptionTable.json.
func (h *Handler) RollItemRandomOptions(itemInx string) []item.ItemStatOption {
	if h == nil || h.dataStore == nil || itemInx == "" {
		return nil
	}
	key := strings.ToLower(strings.TrimSpace(itemInx))
	roc := getRandomOptCatalog(h.dataStore)
	if roc != nil {
		if grp, ok := roc.DropGroupByItem[key]; ok && grp != "" {
			key = grp
		}
	}

	numOpts := 0
	if roc != nil {
		if cntRules := roc.CountsByItem[key]; len(cntRules) > 0 {
			var totalWeight int
			for _, r := range cntRules {
				totalWeight += int(r.DropRate)
			}
			if totalWeight > 0 {
				roll := rand.Intn(totalWeight)
				acc := 0
				for _, r := range cntRules {
					acc += int(r.DropRate)
					if roll < acc {
						numOpts = int(r.LimitCount)
						break
					}
				}
			}
		}
		if numOpts > 0 {
			rules := roc.RulesByItem[key]
			if len(rules) > 0 {
				if numOpts > len(rules) {
					numOpts = len(rules)
				}
				usedType := make(map[uint8]bool)
				var totalWeight int
				for _, r := range rules {
					totalWeight += int(r.DropRate)
				}
				var out []item.ItemStatOption
				for len(out) < numOpts && totalWeight > 0 {
					roll := rand.Intn(totalWeight)
					acc := 0
					var picked *RandomOptRule
					for i := range rules {
						acc += int(rules[i].DropRate)
						if roll < acc {
							picked = &rules[i]
							break
						}
					}
					if picked == nil || usedType[picked.OptionType] {
						// Seleccionar secuencialmente si colisiona tipo repetido
						found := false
						for i := range rules {
							if !usedType[rules[i].OptionType] {
								picked = &rules[i]
								found = true
								break
							}
						}
						if !found {
							break
						}
					}
					usedType[picked.OptionType] = true
					val := picked.Min
					if picked.Max > picked.Min {
						val += uint32(rand.Intn(int(picked.Max - picked.Min + 1)))
					}
					if val > 0 {
						out = append(out, item.ItemStatOption{Type: picked.OptionType, Value: uint16(val)})
					}
				}
				if len(out) > 0 {
					return out
				}
			}
		}
	}

	// Fallback a RandomOptionTable.json en ItemStore
	if h.itemStore != nil {
		if entry, ok := h.itemStore.GetRandomOption(key); ok && entry != nil && entry.MaxOptions > 0 {
			n := entry.MinOptions
			if entry.MaxOptions > entry.MinOptions {
				n += rand.Intn(entry.MaxOptions - entry.MinOptions + 1)
			}
			type statDef struct {
				optType uint8
				rng     item.StatRange
			}
			pool := []statDef{
				{0, entry.STR},
				{1, entry.CON},
				{2, entry.DEX},
				{3, entry.INT},
				{4, entry.MEN},
			}
			var avail []statDef
			for _, s := range pool {
				if s.rng.Max > 0 {
					avail = append(avail, s)
				}
			}
			rand.Shuffle(len(avail), func(i, j int) { avail[i], avail[j] = avail[j], avail[i] })
			if n > len(avail) {
				n = len(avail)
			}
			out := make([]item.ItemStatOption, 0, n)
			for i := 0; i < n; i++ {
				val := avail[i].rng.Min
				if avail[i].rng.Max > avail[i].rng.Min {
					val += rand.Intn(avail[i].rng.Max - avail[i].rng.Min + 1)
				}
				if val > 0 {
					out = append(out, item.ItemStatOption{Type: avail[i].optType, Value: uint16(val)})
				}
			}
			return out
		}
	}
	return nil
}

// resolveMoneyItemID devuelve el ItemID oficial de la moneda Cen en ItemInfo.shn.
// Nota: ItemMoney.shn es la tabla de precios de ítems por monedas alternativas (IM_ItemIDX/IM_MoneyIDX/IM_MoneyLot),
// no el catálogo de IDs de Cen en el suelo.
func (h *Handler) resolveMoneyItemID() uint16 {
	if h.itemStore != nil {
		for _, cand := range []string{"Money", "Money01", "Money00", "Gold"} {
			if info, ok := h.itemStore.GetItemInfoByName(cand); ok && info != nil {
				return info.ID
			}
		}
	}
	return 20
}

// persistPickedDropOptions persiste en tItemOptions todas las opciones de un ZoneDroppedItem recién recogido
// sin colisionar RandomOption Type 0 (STR) con iotUpgradeGrade (0).
func (h *Handler) persistPickedDropOptions(newItem *database.Item, dropped *ZoneDroppedItem) {
	if h == nil || h.charRepo == nil || newItem == nil || dropped == nil {
		return
	}
	if len(dropped.SavedOptions) > 0 {
		for k, v := range dropped.SavedOptions {
			_ = h.charRepo.SetItemOption(newItem.ItemKey, k, v)
		}
		return
	}
	h.initItemDefaultOptions(newItem)
	if dropped.UpgradeLevel > 0 {
		_ = h.charRepo.SetItemOption(newItem.ItemKey, iotUpgradeGrade, int64(dropped.UpgradeLevel))
	}
	for i, opt := range dropped.StatOptions {
		if i >= 8 {
			break
		}
		encoded := (int64(opt.Type) << 16) | int64(opt.Value)
		_ = h.charRepo.SetItemOption(newItem.ItemKey, iotRandomOptSlotBase+int16(i), encoded)
	}
}

// distributePickedCen reparte el Cen recogido en partes iguales entre los miembros cercanos de la party
// (enviando PROTO_NC_CHAR_CENCHANGE_CMD a cada miembro) o lo entrega completo al recolector si juega solo.
func (h *Handler) distributePickedCen(zMap *ZoneMap, picker *ZonePlayer, amount int64) {
	if picker == nil || picker.Char == nil || amount <= 0 {
		return
	}

	recipients := []*ZonePlayer{picker}
	if zMap != nil && h.charRepo != nil {
		if partyNo, _, _, err := h.charRepo.GetPartyByChar(picker.Char.ID); err == nil && partyNo > 0 {
			px, py := picker.GetPosition()
			if near := h.resolvePartyMembersInRange(zMap, partyNo, int32(px), int32(py), 1500); len(near) > 1 {
				recipients = near
			}
		}
	}

	n := int64(len(recipients))
	share := amount / n
	rem := amount % n

	for _, member := range recipients {
		gain := share
		if member.Char.ID == picker.Char.ID {
			gain += rem
		}
		if gain <= 0 {
			continue
		}
		beforeMoney := member.Char.TCharacterState.Money
		if h.charRepo != nil {
			_ = h.charRepo.AddCharMoney(member.Char.ID, gain)
		}
		if member.Char.TCharacterState.Money == beforeMoney {
			member.Char.TCharacterState.Money += gain
		}
		if member.Client != nil {
			cenCmd := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CENCHANGE_CMD)
			cenCmd.WriteUint64(uint64(member.Char.TCharacterState.Money))
			_ = member.Client.SendPacket(cenCmd)
		}
	}
}

// autoPickDroppedItem recoge automáticamente un ítem o Cen recién tirado para jugadores con AutoPick activo.
func (h *Handler) autoPickDroppedItem(zMap *ZoneMap, player *ZonePlayer, di *ZoneDroppedItem) {
	if zMap == nil || player == nil || player.Char == nil || di == nil {
		return
	}
	if di.IsCenDrop {
		consumed, ok := zMap.ConsumeDroppedItem(di.Handle, 0)
		if !ok || consumed == nil {
			return
		}
		amt := int64(consumed.Lot)
		if amt <= 0 {
			amt = 1
		}
		h.distributePickedCen(zMap, player, amt)
		return
	}

	if h.charRepo == nil {
		return
	}
	freeSlot, hasSlot := h.findFreeInvenSlot(player.Char.ID)
	if !hasSlot {
		return
	}
	consumed, ok := zMap.ConsumeDroppedItem(di.Handle, 0)
	if !ok || consumed == nil {
		return
	}
	lot := int32(consumed.Lot)
	if lot <= 0 {
		lot = 1
	}
	newItem := &database.Item{
		StorageType: 9,
		Owner:       player.Char.ID,
		Storage:     freeSlot,
		ItemID:      consumed.ItemID,
		Flags:       lot,
	}
	if err := h.charRepo.CreateItem(newItem); err != nil {
		return
	}
	h.persistPickedDropOptions(newItem, consumed)
	if player.Client != nil {
		h.sendCellChangeFull(player.Client, 9, freeSlot, newItem, 0xFFFF)
	}
}

func (h *Handler) sendCellChangeWithOptions(client *network.Client, box uint8, slot int16, it *database.Item, opts []item.ItemStatOption, upgrade byte, exchange uint16) {
	if client == nil {
		return
	}
	if it != nil && it.ItemKey > 0 {
		h.sendCellChangeFull(client, box, slot, it, exchange)
		return
	}
	h.sendCellChange(client, box, slot, it, exchange)
}

// buildMobSlayerPacket construye PROTO_NC_BAT_MOBSLAYER_CMD (0x244C) según Zone.pdb
// (invocado desde ShineMob::so_KilledBy @ 0x00432A6C cuando MobInfoServer.BroadAtDead != 0):
// killedmob (uint16) + number (uint8) + slayers[number] (uint32 CharID).
func buildMobSlayerPacket(mob *ZoneMonster) *protocol.PacketWriter {
	if mob == nil {
		return nil
	}
	mob.mu.RLock()
	mobID := mob.MobID
	slayers := make([]uint32, 0, len(mob.DamageContrib))
	for charID, dmg := range mob.DamageContrib {
		if charID > 0 && dmg > 0 {
			slayers = append(slayers, uint32(charID))
		}
	}
	mob.mu.RUnlock()
	if len(slayers) > 255 {
		slayers = slayers[:255]
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_MOBSLAYER_CMD)
	pw.WriteUint16(mobID)
	pw.WriteByte(byte(len(slayers)))
	for _, cid := range slayers {
		pw.WriteUint32(cid)
	}
	return pw
}

// broadcastMobKillAnnounce replica ShineMob::so_KilledBy (re/XelZone.exe @ 0x004329F6..0x00432A5E):
//   - S2C: difunde PROTO_NC_BAT_CLIENT_MOB_KILL_ANNOUNCE_CMD (0x2459, 4B nTextIndex) a TODOS los clientes conectados del Zone.
//   - S2S: despacha PROTO_NC_BAT_WORLD_MOB_KILL_ANNOUNCE_CMD (0x2458, 4B) exclusivamente por el bus S2S hacia WorldManager (nunca a clientes TCP).
func (h *Handler) broadcastMobKillAnnounce(zMap *ZoneMap, textIndex uint32) {
	cliCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_CLIENT_MOB_KILL_ANNOUNCE_CMD)
	cliCmd.WriteUint32(textIndex)

	sentClients := make(map[*network.Client]bool)
	h.mu.RLock()
	clients := make([]*network.Client, 0, len(h.players))
	for c := range h.players {
		clients = append(clients, c)
		sentClients[c] = true
	}
	h.mu.RUnlock()
	for _, c := range clients {
		_ = c.SendPacket(cliCmd)
	}
	if zMap != nil {
		for _, p := range zMap.GetPlayers() {
			if p != nil && p.Client != nil && !sentClients[p.Client] {
				_ = p.Client.SendPacket(cliCmd)
			}
		}
	}

	wldCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_WORLD_MOB_KILL_ANNOUNCE_CMD)
	wldCmd.WriteUint32(textIndex)
	h.DispatchWMS("wms_NC_BAT_WORLD_MOB_KILL_ANNOUNCE_CMD", map[string]interface{}{
		"text_index": textIndex,
		"payload":    wldCmd.Data(),
	})
}

// handleAutoPickReq implementa PROTO_NC_CHAR_CLIENT_AUTO_PICK_REQ (0x10BC -> CALL usp_Char_SetAutoPick).
func (h *Handler) handleAutoPickReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	bEnable, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	enabled := bEnable != 0

	// Zone.exe sp_SendAutoPickToClient @ 0x00560281: 0x10BD lleva errCode = 0x1E00 en éxito + bEnable (1B)
	var errCode uint16 = 0x1E00
	if h.charRepo != nil {
		if err := h.charRepo.SetAutoPick(player.Char.ID, enabled); err != nil {
			log.Printf("[Zone][AutoPick] Error SetAutoPick char %d: %v", player.Char.ID, err)
			errCode = 1
		}
	}
	if errCode == 0x1E00 {
		player.IsAutoPick = enabled
	}

	// PROTO_NC_CHAR_CLIENT_AUTO_PICK_ACK (0x10BD, 3B): err(2), bEnable(1)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_AUTO_PICK_ACK)
	ack.WriteUint16(errCode)
	if enabled {
		ack.WriteByte(1)
	} else {
		ack.WriteByte(0)
	}
	_ = client.SendPacket(ack)

	// PROTO_NC_CHAR_CLIENT_AUTO_PICK_CMD (0x10BE, 3B): player(2), bEnable(1)
	if errCode == 0x1E00 {
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_AUTO_PICK_CMD)
		cmd.WriteUint16(player.MapObjectID)
		if enabled {
			cmd.WriteByte(1)
		} else {
			cmd.WriteByte(0)
		}
		if player.CurrentMap != nil && player.CurrentMap.grid != nil {
			px, py := player.GetPosition()
			player.CurrentMap.grid.BroadcastAOI(cmd, px, py, 0)
		} else {
			_ = client.SendPacket(cmd)
		}
	}
}

// Unused import safeguard cleanly referencing drop package type if referenced indirectly
var _ = (*drop.MobDropTable)(nil)
