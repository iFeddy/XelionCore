package zone

import (
	"log"
	"math"
	"math/rand"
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
	ByMember map[int]int      // count -> ratio (1000 = 100%)
	ByLvDiff map[int]int      // abs(maxLv - memberLv) -> ratio (1000 = 100%)
	MaxLvLim map[uint8]uint64 // level -> max bonus exp cap
	MaxMemK  int
	MaxDiffK int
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
	if f := ds.GetSHN("PartyBonusByLvDiff"); f != nil {
		for _, row := range f.Rows {
			diff := int(int16(row.GetUint16("PB_LvDiff")))
			if diff < 0 {
				diff = -diff
			}
			ratio := int(row.GetUint16("PB_BonusRatio"))
			t.ByLvDiff[diff] = ratio
			if diff > t.MaxDiffK {
				t.MaxDiffK = diff
			}
		}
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
	// se determina por el mayor daño total acumulado (individual o suma de party), no por el último golpe.
	looterOwnerCharID, looterPlayer := h.resolveTopDamageLooter(zMap, dmgSnap, killer)
	h.generateMonsterDrops(zMap, mobID, mobInx, mobHandle, mobX, mobY, mobLevel, expRange, allCanLoot, looterOwnerCharID, looterPlayer, killer)

	// 2b. MobAbStateDropSetting.shn + GroupAbState.shn (Zone.exe BossFieldContent::MobAbstateCheckAtDead::macad_AbstateCheck @ 0x005D3880)
	if h.dataStore != nil && h.dataStore.MobCatalog != nil {
		if bonusDrops := mob.EvalAbStateDropBonusWithSkillCatalog(h.dataStore.MobCatalog, h.dataStore.SkillCatalog); bonusDrops > 0 {
			for i := 0; i < bonusDrops; i++ {
				h.generateMonsterDrops(zMap, mobID, mobInx, mobHandle, mobX, mobY, mobLevel, expRange, allCanLoot, looterOwnerCharID, looterPlayer, killer)
			}
		}
	}

	// 2c. StateMob.shn: al morir un ConditionMobInx, limpiar AbStates vinculados en TargetMobInx vivos
	h.EvaluateStateMobOnDeath(zMap, mob)

	// 3. Anuncio oficial MobKillAnnounce.shn (0x2459 / 0x2458), MobKillLog.shn y BroadAtDead (0x244C)
	if h.dataStore != nil && h.dataStore.MobCatalog != nil {
		if textIdx, hasAnn := h.dataStore.MobCatalog.KillAnnounce[mobID]; hasAnn {
			h.broadcastMobKillAnnounce(zMap, textIdx)
		}
		if h.dataStore.MobCatalog.KillLog[mobID] && h.gameLogDispatcher != nil {
			h.gameLogDispatcher.EnqueueType8(7, looterOwnerCharID, zMap.MapID, int(mobX), int(mobY), 0, int(mobID))
		}
	}
	if mob.BroadAtDead {
		if pkt := buildMobSlayerPacket(mob); pkt != nil {
			zMap.Broadcast(pkt, 0)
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
func (h *Handler) distributeMonsterExp(zMap *ZoneMap, mobID, mobHandle uint16, mobX, mobY int32, mobLevel uint8, monEXP uint32, expRange int, dmgSnap map[int]uint64, killer *ZonePlayer) {
	if monEXP == 0 {
		return
	}

	// 1. Agrupar contribuciones de daño por entidad (solo o party) dentro de expRange
	groupsByKey := make(map[int]*expAttackerGroup)
	var orderedGroups []*expAttackerGroup
	var totalDmg uint64

	addContributor := func(p *ZonePlayer, dmg uint64) {
		if p == nil || p.Char == nil || p.State == 3 || dmg == 0 {
			return
		}
		px, py := p.GetPosition()
		if math.Hypot(float64(px-int(mobX)), float64(py-int(mobY))) > float64(expRange) {
			return
		}
		partyNo := 0
		if h.charRepo != nil {
			if pno, _, _, err := h.charRepo.GetPartyByChar(p.Char.ID); err == nil && pno > 0 {
				partyNo = pno
			}
		}
		key := -p.Char.ID
		if partyNo > 0 {
			key = partyNo
		}
		grp, exists := groupsByKey[key]
		if !exists {
			var members []*ZonePlayer
			if partyNo > 0 {
				members = h.resolvePartyMembersInRange(zMap, partyNo, mobX, mobY, expRange)
			}
			if len(members) == 0 {
				members = []*ZonePlayer{p}
			}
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
		partyNo := 0
		if h.charRepo != nil {
			if pno, _, _, err := h.charRepo.GetPartyByChar(killer.Char.ID); err == nil && pno > 0 {
				partyNo = pno
			}
		}
		var members []*ZonePlayer
		if partyNo > 0 {
			members = h.resolvePartyMembersInRange(zMap, partyNo, mobX, mobY, expRange)
		}
		if len(members) == 0 {
			members = []*ZonePlayer{killer}
		}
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

		// Party / Raid: NearFriendInformationSummary (Zone.exe 0x00482500 - 0x004826B0)
		// 1. nfis_TopLevelFind
		var topLv uint8
		for _, p := range grp.members {
			if p.Char.Level > topLv {
				topLv = p.Char.Level
			}
		}

		// 2. nfis_BonusCheck (0x00482500): sumBase = Σ(lv+5)^2, sumBonus = Σ(lv^2) para (topLv - lv) <= 20
		var sumBase, sumBonus uint64
		for _, p := range grp.members {
			lv := uint64(p.Char.Level)
			sumBase += (lv + 5) * (lv + 5)
			if int(topLv)-int(p.Char.Level) <= 20 {
				sumBonus += lv * lv
			}
		}
		if sumBase == 0 {
			continue
		}

		// 3. Ratio de bonus por cantidad de miembros (acotado a MaxMemK, sin extrapolación lineal)
		memberRatio := 1000
		if partyTables != nil {
			if r, ok := partyTables.ByMember[nMembers]; ok {
				memberRatio = r
			} else if nMembers > partyTables.MaxMemK && partyTables.MaxMemK > 0 {
				memberRatio = partyTables.ByMember[partyTables.MaxMemK]
			}
		} else if h.dataStore != nil && h.dataStore.CombatStore != nil {
			memberRatio = h.dataStore.CombatStore.GetPartyExpBonus(nMembers)
		}

		var bonusPool uint64
		if memberRatio > 1000 {
			bonusPool = (groupExp * uint64(memberRatio-1000)) / 1000
		}

		for _, p := range grp.members {
			lv := uint64(p.Char.Level)
			// nfis_ExpBase (0x004825A0): floor(groupExp * (lv+5)^2 / sumBase)
			share := (groupExp * (lv + 5) * (lv + 5)) / sumBase
			// nfis_ExpBonus (0x00482620): floor(bonusPool * lv^2 / sumBonus) si topLv - lv <= 20
			if int(topLv)-int(p.Char.Level) <= 20 && sumBonus > 0 && bonusPool > 0 {
				share += (bonusPool * lv * lv) / sumBonus
			}
			// nfis_ExpLimitCut (0x00482560): PartyBonusLimit.shn
			if partyTables != nil {
				if lim, ok := partyTables.MaxLvLim[p.Char.Level]; ok && lim > 0 && share > lim {
					share = lim
				}
			}

			share = h.applyLevelDiffAndPlayerExpBonuses(p, share, mobLevel)
			if share > 0 {
				h.AddPlayerExpAndCheckLevelUp(p, share, mobID, mobHandle, mobX, mobY, zMap.MapID)
			}
		}
	}
}

// applyLevelDiffAndPlayerExpBonuses aplica la curva oficial ExpRecalculation.json byLevelDiff (0x00481810)
// y los multiplicadores de EXP del jugador (AbState SAA_EXPRATE + RestExp) acotados a Common.MaxExpBonus.
func (h *Handler) applyLevelDiffAndPlayerExpBonuses(p *ZonePlayer, baseExp uint64, mobLevel uint8) uint64 {
	if p == nil || p.Char == nil || baseExp == 0 {
		return 0
	}
	// ChargedEffect enum 38 (ExpHold): bloquea ganancia de experiencia mientras esté activo
	if p.ChargedBonuses.ExpHold {
		return 0
	}

	// 1. Curva por diferencia de nivel (playerLevel - mobLevel)
	exp := baseExp
	if h.dataStore != nil && h.dataStore.CombatStore != nil {
		diff := int(p.Char.Level) - int(mobLevel)
		lvRate := h.dataStore.CombatStore.GetLevelDiffExpRate(diff)
		if lvRate <= 0 {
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

func (h *Handler) applyRestExpBonus(p *ZonePlayer, baseExp uint64) uint64 {
	add := h.getRestExpAddRate(p)
	if add <= 0 {
		return baseExp
	}
	boosted := (baseExp * uint64(1000+add)) / 1000
	if boosted <= baseExp {
		return baseExp
	}
	return boosted
}

// AddPlayerExpAndCheckLevelUp añade EXP al jugador, gestiona múltiples subidas de nivel y emite paquetes + GameLog.
// Verificado en Zone.exe sp_GainExp (0x0042D830): emite PROTO_NC_BAT_EXPGAIN_CMD (0x240B, 6B),
// PROTO_NC_BAT_LEVELUP_CMD (0x240C, 235B) y broadcast PROTO_NC_BAT_SUMEONELEVELUP_CMD (0x240D, 4B).
func (h *Handler) AddPlayerExpAndCheckLevelUp(p *ZonePlayer, expGain uint64, mobID, mobHandle uint16, mobX, mobY int32, mapID string) {
	if p == nil || p.Char == nil || expGain == 0 {
		return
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

		if h.gameLogDispatcher != nil {
			h.gameLogDispatcher.EnqueueType2(1, p.Char.ID, mapID, int(mobX), int(mobY), 0, int(p.Char.Level), 0)
		}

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

	for cid, d := range dmgSnap {
		if cid <= 0 || d == 0 {
			continue
		}
		partyNo := 0
		if h.charRepo != nil {
			if pno, _, _, err := h.charRepo.GetPartyByChar(cid); err == nil && pno > 0 {
				partyNo = pno
			}
		}
		key := -cid
		if partyNo > 0 {
			key = partyNo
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
			ent.topPlayer = h.findPlayerInMapByCharID(zMap, cid)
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
//   - Sequential (1): rota entre los miembros cercanos de la party con cursor por partyNo
//   - Random (2): miembro aleatorio entre los miembros cercanos de la party
//   - Master (3): líder de la party (masterCharNo)
func (h *Handler) resolveDropLooter(zMap *ZoneMap, mobX, mobY int32, expRange int, allCanLoot bool, defaultOwner int, looter *ZonePlayer) (int, bool) {
	if allCanLoot {
		return 0, true
	}
	if h.charRepo == nil || looter == nil || looter.Char == nil {
		return defaultOwner, false
	}
	partyNo, masterCharNo, lootMode, err := h.charRepo.GetPartyByChar(looter.Char.ID)
	if err != nil || partyNo <= 0 {
		return defaultOwner, false
	}
	members := h.resolvePartyMembersInRange(zMap, partyNo, mobX, mobY, expRange)
	if len(members) <= 1 {
		return defaultOwner, false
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
		if masterCharNo > 0 {
			return masterCharNo, false
		}
		return defaultOwner, false
	default:
		return defaultOwner, false
	}
}

func (h *Handler) generateMonsterDrops(zMap *ZoneMap, mobID uint16, mobInx string, mobHandle uint16, mobX, mobY int32, mobLevel uint8, expRange int, allCanLoot bool, ownerCharID int, looterPlayer *ZonePlayer, killer *ZonePlayer) {
	if h.dataStore == nil || h.itemStore == nil {
		return
	}

	dropMult := computeDropRateMultiplier(zMap, killer, mobLevel)
	if dropMult <= 0 {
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
			excluded := make(map[string]bool, len(tbl.ExcludedItems))
			for _, ex := range tbl.ExcludedItems {
				excluded[strings.ToLower(strings.TrimSpace(ex))] = true
			}

			// 1. Money / Cen
			if tbl.Money.Rate > 0 && tbl.Money.Max >= tbl.Money.Min && tbl.Money.Max > 0 {
				effRate := effectiveDropRate(tbl.Money.Rate, dropMult)
				if effRate > 0 && rand.Intn(1_000_000) < effRate {
					cenAmt := tbl.Money.Min
					if tbl.Money.Max > tbl.Money.Min {
						cenAmt += rand.Intn(tbl.Money.Max - tbl.Money.Min + 1)
					}
					if cenAmt > 0 {
						dx, dy := offsetPos()
						moneyItemID := h.resolveMoneyItemID()
						dropOwner, dropFFA := h.resolveDropLooter(zMap, mobX, mobY, expRange, allCanLoot, ownerCharID, looterRef)
						di := zMap.SpawnMonsterDrop(moneyItemID, uint32(cenAmt), cenAmt, dx, dy, mobHandle, dropOwner, DefaultDropOwnershipDuration, dropFFA, true, nil)
						if h.gameLogDispatcher != nil {
							h.gameLogDispatcher.EnqueueType6(1, dropOwner, zMap.MapID, int(dx), int(dy), 0, int(moneyItemID), int64(cenAmt))
						}
						if di != nil && killer != nil && (killer.IsAutoPick || killer.ChargedBonuses.AutoPickEnabled) && (dropFFA || di.OwnerCharID == 0 || di.OwnerCharID == killer.Char.ID) {
							h.autoPickDroppedItem(zMap, killer, di)
						}
					}
				}
			}

			// 2. TradeBoxes
			for _, tb := range tbl.TradeBoxes {
				effRate := effectiveDropRate(tb.Rate, dropMult)
				if effRate <= 0 {
					continue
				}
				if rand.Intn(1_000_000) < effRate {
					dropOwner, dropFFA := h.resolveDropLooter(zMap, mobX, mobY, expRange, allCanLoot, ownerCharID, looterRef)
					h.rollAndSpawnDropEntry(zMap, tb.Box, 1, 0, 0, excluded, offsetPos, mobHandle, dropOwner, dropFFA, killer)
				}
			}

			// 3. Drops regulares o grupos
			for _, de := range tbl.Drops {
				effRate := effectiveDropRate(de.Rate, dropMult)
				if effRate <= 0 {
					continue
				}
				if rand.Intn(1_000_000) < effRate {
					qty := de.Num
					if qty <= 0 {
						qty = 1
					}
					dropOwner, dropFFA := h.resolveDropLooter(zMap, mobX, mobY, expRange, allCanLoot, ownerCharID, looterRef)
					h.rollAndSpawnDropEntry(zMap, de.Item, qty, de.MinUpgrade, de.MaxUpgrade, excluded, offsetPos, mobHandle, dropOwner, dropFFA, killer)
				}
			}
		}
	}

	// B. Drops de Cartas de Colección (CollectCardMobGroup.shn + CollectCardDropRate.shn)
	if h.dataStore.CollectCatalog != nil && mobInx != "" {
		cards := h.dataStore.CollectCatalog.CardsForMob(mobInx)
		for _, c := range cards {
			effRate := effectiveDropRate(int(c.DropRate), dropMult)
			if effRate <= 0 {
				continue
			}
			// CC_CardGetRate en Fiesta está en escala por 1,000,000
			if rand.Intn(1_000_000) < effRate {
				if info, ok := h.itemStore.GetItemInfoByName(c.ItemInx); ok && info != nil {
					dx, dy := offsetPos()
					dropOwner, dropFFA := h.resolveDropLooter(zMap, mobX, mobY, expRange, allCanLoot, ownerCharID, looterRef)
					di := zMap.SpawnMonsterDrop(info.ID, 1, 1, dx, dy, mobHandle, dropOwner, DefaultDropOwnershipDuration, dropFFA, false, nil)
					if h.gameLogDispatcher != nil {
						h.gameLogDispatcher.EnqueueType6(1, dropOwner, zMap.MapID, int(dx), int(dy), 0, int(info.ID), 1)
					}
					if di != nil && killer != nil && (killer.IsAutoPick || killer.ChargedBonuses.AutoPickEnabled) && (dropFFA || di.OwnerCharID == 0 || di.OwnerCharID == killer.Char.ID) {
						h.autoPickDroppedItem(zMap, killer, di)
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
	if entries, isGrp := h.dataStore.DropStore.GetGroup(targetInx); isGrp && len(entries) > 0 {
		chosen := entries[rand.Intn(len(entries))]
		itemInx = chosen.ItemID
		if chosen.MaxQuantity >= chosen.MinQuantity && chosen.MaxQuantity > 0 {
			qty = chosen.MinQuantity
			if chosen.MaxQuantity > chosen.MinQuantity {
				qty += rand.Intn(chosen.MaxQuantity - chosen.MinQuantity + 1)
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
		if upg > 15 {
			upg = 15
		}
		upgradeLv = byte(upg)
	}

	opts := h.RollItemRandomOptions(info.InxName)
	dx, dy := offsetPos()
	di := zMap.SpawnMonsterDrop(info.ID, uint32(qty), flags, dx, dy, mobHandle, ownerCharID, DefaultDropOwnershipDuration, allCanLoot, false, opts)
	if di != nil && upgradeLv > 0 {
		di.UpgradeLevel = upgradeLv
	}

	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueType6(1, ownerCharID, zMap.MapID, int(dx), int(dy), 0, int(info.ID), int64(qty))
	}

	if di != nil && killer != nil && (killer.IsAutoPick || killer.ChargedBonuses.AutoPickEnabled) && (allCanLoot || di.OwnerCharID == 0 || di.OwnerCharID == killer.Char.ID) {
		h.autoPickDroppedItem(zMap, killer, di)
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

func (h *Handler) resolveMoneyItemID() uint16 {
	if h.dataStore != nil {
		if f := h.dataStore.GetSHN("ItemMoney"); f != nil && len(f.Rows) > 0 {
			for _, row := range f.Rows {
				if id := row.GetUint16("ItemID"); id > 0 {
					return id
				}
				if id := row.GetUint16("ID"); id > 0 {
					return id
				}
				if inx := strings.TrimSpace(row.GetString("InxName")); inx != "" {
					if info, ok := h.itemStore.GetItemInfoByName(inx); ok && info != nil {
						return info.ID
					}
				}
			}
		}
	}
	if h.itemStore != nil {
		for _, cand := range []string{"Money", "Money01", "Money00", "Gold"} {
			if info, ok := h.itemStore.GetItemInfoByName(cand); ok && info != nil {
				return info.ID
			}
		}
	}
	return 20 // Money01 fallback ID estándar cuando ItemMoney.shn sólo define rangos gráficos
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
	for _, opt := range consumed.StatOptions {
		_ = h.charRepo.SetItemOption(newItem.ItemKey, int16(opt.Type), int64(opt.Value))
	}
	if player.Client != nil {
		h.sendCellChangeWithOptions(player.Client, 9, freeSlot, newItem, consumed.StatOptions, consumed.UpgradeLevel, 0xFFFF)
	}
}

func (h *Handler) sendCellChangeWithOptions(client *network.Client, box uint8, slot int16, it *database.Item, opts []item.ItemStatOption, upgrade byte, exchange uint16) {
	if client == nil {
		return
	}
	if len(opts) == 0 && upgrade == 0 {
		h.sendCellChange(client, box, slot, it, exchange)
		return
	}
	loc := (uint16(box) << 10) | (uint16(slot) & 0x03FF)
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_CELLCHANGE_CMD)
	pw.WriteUint16(exchange)
	pw.WriteUint16(loc)
	if it == nil || it.ItemID == 0xFFFF {
		pw.WriteUint16(0xFFFF)
	} else {
		pw.WriteUint16(it.ItemID)
		var attrBuf []byte
		if h.itemStore != nil {
			attrBuf = h.itemStore.BuildItemAttr(it.ItemID, uint32(it.Flags), opts, int(upgrade))
		} else {
			attrBuf = []byte{byte(it.Flags)}
		}
		pw.WriteBytes(attrBuf)
	}
	_ = client.SendPacket(pw)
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

func (h *Handler) broadcastMobKillAnnounce(zMap *ZoneMap, textIndex uint32) {
	cliCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_CLIENT_MOB_KILL_ANNOUNCE_CMD)
	cliCmd.WriteUint32(textIndex)
	if zMap != nil {
		zMap.Broadcast(cliCmd, 0)
	}

	wldCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_WORLD_MOB_KILL_ANNOUNCE_CMD)
	wldCmd.WriteUint32(textIndex)
	h.mu.RLock()
	clients := make([]*network.Client, 0, len(h.players))
	for c := range h.players {
		clients = append(clients, c)
	}
	h.mu.RUnlock()
	for _, c := range clients {
		_ = c.SendPacket(wldCmd)
	}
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

	var errCode uint16
	if h.charRepo != nil {
		if err := h.charRepo.SetAutoPick(player.Char.ID, enabled); err != nil {
			log.Printf("[Zone][AutoPick] Error SetAutoPick char %d: %v", player.Char.ID, err)
			errCode = 1
		}
	}
	if errCode == 0 {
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
	if errCode == 0 {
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
