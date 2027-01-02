package zone

import (
	"log"
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// CharacterTitleStage representa uno de los 4 niveles (0..3) de un título en CharacterTitleData.shn.
type CharacterTitleStage struct {
	ElementNo byte
	Title     string
	Value     uint32
	Fame      uint32
}

// CharacterTitleStateDef representa un buff pasivo asociado a un título en CharacterTitleStateServer.shn.
type CharacterTitleStateDef struct {
	Type      uint8
	TitleLV   uint8
	StateName string
	Strength  uint8
}

// CharacterTitleDef almacena la definición completa de un título oficial desde CharacterTitleData.shn.
type CharacterTitleDef struct {
	Type    uint8
	Permit  int
	Refresh int
	Stages  [4]CharacterTitleStage
	States  map[uint8]CharacterTitleStateDef // TitleLV -> estado
}

// TitleCatalog indexa CharacterTitleData.shn, CharacterTitleStateServer.shn y CollectCardTitle.shn.
type TitleCatalog struct {
	ByType             map[uint8]*CharacterTitleDef
	KillTitleTypes     []uint8          // Tipos que avanzan por matar monstruos o jefes
	LevelTitleTypes    []uint8          // Tipos que avanzan por nivel alcanzado
	CardTitleByItemInx map[string]uint8 // CC_ItemInx -> CharacterTitle Type (CollectCardTitle.shn)
}

// BuildTitleCatalog construye el índice oficial de títulos desde DataStore.
func BuildTitleCatalog(ds *DataStore) *TitleCatalog {
	cat := &TitleCatalog{
		ByType:             make(map[uint8]*CharacterTitleDef),
		CardTitleByItemInx: make(map[string]uint8),
	}
	if ds == nil {
		return cat
	}

	// 1. CharacterTitleData.shn
	if f := ds.GetSHN("CharacterTitleData"); f != nil {
		for _, row := range f.Rows {
			tVal := row.GetInt("Type")
			if tVal < 0 || tVal > 255 {
				continue
			}
			t := uint8(tVal)
			def := &CharacterTitleDef{
				Type:    t,
				Permit:  row.GetInt("Permit"),
				Refresh: row.GetInt("Refresh"),
				States:  make(map[uint8]CharacterTitleStateDef),
			}
			def.Stages[0] = CharacterTitleStage{
				ElementNo: 0,
				Title:     strings.TrimSpace(row.GetString("Title0")),
				Value:     uint32(row.GetInt("Value0")),
				Fame:      uint32(row.GetInt("Fame0")),
			}
			def.Stages[1] = CharacterTitleStage{
				ElementNo: 1,
				Title:     strings.TrimSpace(row.GetString("Title1")),
				Value:     uint32(row.GetInt("Value1")),
				Fame:      uint32(row.GetInt("Fame1")),
			}
			def.Stages[2] = CharacterTitleStage{
				ElementNo: 2,
				Title:     strings.TrimSpace(row.GetString("Title2")),
				Value:     uint32(row.GetInt("Value2")),
				Fame:      uint32(row.GetInt("Fame2")),
			}
			def.Stages[3] = CharacterTitleStage{
				ElementNo: 3,
				Title:     strings.TrimSpace(row.GetString("Title3")),
				Value:     uint32(row.GetInt("Value3")),
				Fame:      uint32(row.GetInt("Fame3")),
			}
			cat.ByType[t] = def
		}
	}

	// Mapeo oficial 1:1 con CCharacterTitleZone en re/Zone.exe:
	//   - CT_KillMob (0x005CBE70): Type 11 ("Monster Hunter", V=[1000,10000,100000,1000000])
	//   - CT_LevelUp (0x005CC2F0): Types 45 (Fighter), 46 (Cleric), 47 (Archer), 48 (Mage), 60 (Trickster), 113 (Crusader)
	if _, ok := cat.ByType[TitleTypeKillMob]; ok {
		cat.KillTitleTypes = []uint8{TitleTypeKillMob}
	}
	for _, lvType := range []uint8{
		TitleTypeLevelFighter,
		TitleTypeLevelCleric,
		TitleTypeLevelArcher,
		TitleTypeLevelMage,
		TitleTypeLevelTrickster,
		TitleTypeLevelCrusader,
	} {
		if _, ok := cat.ByType[lvType]; ok {
			cat.LevelTitleTypes = append(cat.LevelTitleTypes, lvType)
		}
	}

	// 2. CharacterTitleStateServer.shn
	if f := ds.GetSHN("CharacterTitleStateServer"); f != nil {
		for _, row := range f.Rows {
			tVal := row.GetInt("Type")
			if tVal < 0 || tVal > 255 {
				continue
			}
			t := uint8(tVal)
			lv := row.GetByte("TitleLV")
			if def := cat.ByType[t]; def != nil {
				def.States[lv] = CharacterTitleStateDef{
					Type:      t,
					TitleLV:   lv,
					StateName: strings.TrimSpace(row.GetString("StateName")),
					Strength:  row.GetByte("Strength"),
				}
			}
		}
	}

	// 3. CollectCardTitle.shn
	if f := ds.GetSHN("CollectCardTitle"); f != nil {
		for _, row := range f.Rows {
			tVal := row.GetInt("Type")
			itemInx := strings.ToLower(strings.TrimSpace(row.GetString("CC_ItemInx")))
			if itemInx != "" && tVal >= 0 && tVal <= 255 {
				cat.CardTitleByItemInx[itemInx] = uint8(tVal)
			}
		}
	}

	return cat
}

// CollectCardDef representa una carta de colección desde CollectCard.shn + CollectCardDropRate.shn.
type CollectCardDef struct {
	CardID        uint16
	ItemInx       string
	CardGradeType int
	CardMobGroup  int
	DropRate      uint16
}

// CollectRewardDef representa una recompensa de álbum desde CollectCardReward.shn.
type CollectRewardDef struct {
	RewardID       uint16
	CardRewardType int
	CardLot        uint16
	RewardItemInx  string
	RewardLot      uint16
}

// CollectStarRule representa la probabilidad de estrella según el grado en CollectCardStarRate.shn.
type CollectStarRule struct {
	CardGradeType int
	StarLot       uint8
	StarRate      uint16
}

// CollectCatalog indexa todas las tablas CollectCard*.shn oficiales.
type CollectCatalog struct {
	CardsByID         map[uint16]*CollectCardDef
	CardsByItemInx    map[string]*CollectCardDef
	MobGroupByMob     map[string][]int
	CardsByMobGrp     map[int][]*CollectCardDef
	RewardsByID       map[uint16]*CollectRewardDef
	RewardChoicesByID map[uint16][]*CollectRewardDef // Múltiples ítems elegibles para un mismo CC_RewardID (ej. ID 8)
	StarRatesByGrd    map[int][]CollectStarRule
}

// BuildCollectCatalog construye el índice completo de cartas de colección desde DataStore.
func BuildCollectCatalog(ds *DataStore) *CollectCatalog {
	cat := &CollectCatalog{
		CardsByID:         make(map[uint16]*CollectCardDef),
		CardsByItemInx:    make(map[string]*CollectCardDef),
		MobGroupByMob:     make(map[string][]int),
		CardsByMobGrp:     make(map[int][]*CollectCardDef),
		RewardsByID:       make(map[uint16]*CollectRewardDef),
		RewardChoicesByID: make(map[uint16][]*CollectRewardDef),
		StarRatesByGrd:    make(map[int][]CollectStarRule),
	}
	if ds == nil {
		return cat
	}

	dropRates := make(map[uint16]uint16)
	if f := ds.GetSHN("CollectCardDropRate"); f != nil {
		for _, row := range f.Rows {
			id := row.GetUint16("CC_CardID")
			rate := row.GetUint16("CC_CardGetRate")
			if id > 0 {
				dropRates[id] = rate
			}
		}
	}

	if f := ds.GetSHN("CollectCard"); f != nil {
		for _, row := range f.Rows {
			cardID := row.GetUint16("CC_CardID")
			itemInx := strings.TrimSpace(row.GetString("CC_ItemInx"))
			if cardID == 0 || itemInx == "" {
				continue
			}
			grp := row.GetInt("CC_CardMobGroup")
			c := &CollectCardDef{
				CardID:        cardID,
				ItemInx:       itemInx,
				CardGradeType: row.GetInt("CC_CardGradeType"),
				CardMobGroup:  grp,
				DropRate:      dropRates[cardID],
			}
			cat.CardsByID[cardID] = c
			cat.CardsByItemInx[strings.ToLower(itemInx)] = c
			cat.CardsByMobGrp[grp] = append(cat.CardsByMobGrp[grp], c)
		}
	}

	if f := ds.GetSHN("CollectCardMobGroup"); f != nil {
		for _, row := range f.Rows {
			mobInx := strings.ToLower(strings.TrimSpace(row.GetString("CC_MobInx")))
			grp := row.GetInt("CC_CardMobGroup")
			if mobInx != "" && grp != 0 {
				cat.MobGroupByMob[mobInx] = append(cat.MobGroupByMob[mobInx], grp)
			}
		}
	}

	if f := ds.GetSHN("CollectCardReward"); f != nil {
		for _, row := range f.Rows {
			rwID := row.GetUint16("CC_RewardID")
			if rwID == 0 {
				continue
			}
			rw := &CollectRewardDef{
				RewardID:       rwID,
				CardRewardType: row.GetInt("CC_CardRewardType"),
				CardLot:        row.GetUint16("CC_CardLot"),
				RewardItemInx:  strings.TrimSpace(row.GetString("CC_RewardItemInx")),
				RewardLot:      row.GetUint16("CC_RewardLot"),
			}
			if _, exists := cat.RewardsByID[rwID]; !exists {
				cat.RewardsByID[rwID] = rw
			}
			cat.RewardChoicesByID[rwID] = append(cat.RewardChoicesByID[rwID], rw)
		}
	}

	if f := ds.GetSHN("CollectCardStarRate"); f != nil {
		for _, row := range f.Rows {
			grd := row.GetInt("CC_CardGradeType")
			cat.StarRatesByGrd[grd] = append(cat.StarRatesByGrd[grd], CollectStarRule{
				CardGradeType: grd,
				StarLot:       row.GetByte("CC_StarLot"),
				StarRate:      row.GetUint16("CC_StarRate"),
			})
		}
	}

	return cat
}

// CardsForMob devuelve todas las cartas asociables a un MobInx oficial.
func (c *CollectCatalog) CardsForMob(mobInx string) []*CollectCardDef {
	if c == nil || mobInx == "" {
		return nil
	}
	groups := c.MobGroupByMob[strings.ToLower(strings.TrimSpace(mobInx))]
	if len(groups) == 0 {
		return nil
	}
	var out []*CollectCardDef
	for _, g := range groups {
		out = append(out, c.CardsByMobGrp[g]...)
	}
	return out
}

// RollStar calcula las estrellas (1..N) de una carta registrada usando CollectCardStarRate.shn.
func (c *CollectCatalog) RollStar(gradeType int) byte {
	if c == nil {
		return 1
	}
	rules := c.StarRatesByGrd[gradeType]
	if len(rules) == 0 {
		return 1
	}
	var total int
	for _, r := range rules {
		total += int(r.StarRate)
	}
	if total <= 0 {
		return 1
	}
	roll := rand.Intn(total)
	acc := 0
	for _, r := range rules {
		acc += int(r.StarRate)
		if roll < acc {
			if r.StarLot == 0 {
				return 1
			}
			return r.StarLot
		}
	}
	return 1
}

// CheckRewardCondition replica CardCollectionAlbum::cca_IsRewardCondition (re/XelZone.exe @ 0x00628D60):
// cuenta las cartas registradas por CC_CardGradeType (0..3) y evalúa CC_CardRewardType:
//   - 0..3: cantidad de cartas de grado == CardRewardType >= CardLot
//   - 4:    total de cartas registradas (grados 0..3) >= CardLot
func (c *CollectCatalog) CheckRewardCondition(rwDef *CollectRewardDef, ownedCards []*database.CollectionCardData) bool {
	if c == nil || rwDef == nil {
		return false
	}
	var counts [4]int
	for _, card := range ownedCards {
		if card == nil {
			continue
		}
		def := c.CardsByID[uint16(card.CardID)]
		if def == nil {
			continue
		}
		if def.CardGradeType >= 0 && def.CardGradeType < 4 {
			counts[def.CardGradeType]++
		}
	}
	switch rwDef.CardRewardType {
	case 0, 1, 2, 3:
		return counts[rwDef.CardRewardType] >= int(rwDef.CardLot)
	case 4:
		total := counts[0] + counts[1] + counts[2] + counts[3]
		return total >= int(rwDef.CardLot)
	default:
		return false
	}
}

// Constantes oficiales de tipos de títulos de CCharacterTitleZone en re/Zone.exe.
const (
	TitleTypeKilledByDiffMob uint8 = 8   // CT_KilledByMob @ 0x005CBDD0 ("Joker Punchline")
	TitleTypeKilledByMob     uint8 = 9   // CT_KilledByMob @ 0x005CBDD0 ("Tough Cookie")
	TitleTypeKillMob         uint8 = 11  // CT_KillMob @ 0x005CBE70 ("Monster Hunter")
	TitleTypeLevelFighter    uint8 = 45  // CT_LevelUp @ 0x005CC2F0
	TitleTypeLevelCleric     uint8 = 46  // CT_LevelUp @ 0x005CC2F0
	TitleTypeLevelArcher     uint8 = 47  // CT_LevelUp @ 0x005CC2F0
	TitleTypeLevelMage       uint8 = 48  // CT_LevelUp @ 0x005CC2F0
	TitleTypeLevelTrickster  uint8 = 60  // CT_LevelUp @ 0x005CC2F0
	TitleTypeLevelCrusader   uint8 = 113 // CT_LevelUp @ 0x005CC2F0

	// TitleElementLocked indica progreso acumulado en DB sin ningún stage (0..3) desbloqueado aún.
	TitleElementLocked byte = 0xFF
)

// ---------- Dept 24: Títulos de Personaje (PROTO_NC_CT_*) ----------

// ApplyCharacterTitleState aplica (o remueve) el AbState oficial de CharacterTitleStateServer.shn
// asociado al título equipado (CurrentTitleType, CurrentTitleElement).
func (h *Handler) ApplyCharacterTitleState(p *ZonePlayer) {
	if h == nil || p == nil || p.Char == nil {
		return
	}
	// 1. Remover el AbState del título anterior si había uno activo
	if p.ActiveTitleAbStateID > 0 {
		oldID := p.ActiveTitleAbStateID
		p.RemoveAbState(oldID)
		p.ActiveTitleAbStateID = 0
		if p.Client != nil {
			rst := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			rst.WriteUint16(oldID)
			_ = p.Client.SendPacket(rst)
		}
	}
	if p.CurrentTitleType == 0 && p.CurrentTitleElement == 0 {
		return
	}
	if h.dataStore == nil || h.dataStore.TitleCatalog == nil {
		return
	}
	def := h.dataStore.TitleCatalog.ByType[p.CurrentTitleType]
	if def == nil || len(def.States) == 0 {
		return
	}
	stDef, ok := def.States[p.CurrentTitleElement]
	if !ok {
		stDef, ok = def.States[p.CurrentTitleElement+1]
	}
	if !ok || stDef.StateName == "" || stDef.StateName == "-" {
		return
	}
	strength := int(stDef.Strength)
	if strength <= 0 {
		strength = 1
	}
	abID, dur, abDef, sub, resolved := h.resolveAbStateInfo(stDef.StateName, strength)
	if !resolved || abID == 0 {
		return
	}
	if dur <= 0 {
		dur = 24 * time.Hour
	}
	st := &ActiveAbState{
		ID:        abID,
		Name:      stDef.StateName,
		Level:     strength,
		Duration:  dur,
		ExpiresAt: time.Now().Add(dur),
		IsBuff:    true,
	}
	if abDef != nil {
		st.StateGrade = int(abDef.StateGrade)
	}
	if sub != nil {
		st.StateType = uint16(sub.Type)
		st.SubType = uint16(sub.SubType)
		st.Actions = sub.Actions
		applySubAbStateActions(st, sub.Actions, int(p.EffectiveMaxHP()))
	}
	p.AddAbState(st)
	p.ActiveTitleAbStateID = abID
	if p.Client != nil {
		setPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
		setPkt.WriteUint16(abID)
		setPkt.WriteUint32(uint32(dur / time.Millisecond))
		_ = p.Client.SendPacket(setPkt)
	}
}

// handleCTSetCurrentReq implementa PROTO_NC_CT_SET_CURRENT_REQ (0x6001):
// Cambia el título equipado activo del jugador, aplica su AbState de CharacterTitleStateServer.shn
// y difunde PROTO_NC_CT_SET_SOMEONECHANGE_CMD (0x6003).
func (h *Handler) handleCTSetCurrentReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}

	titleType, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	elementNo, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	mobID, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	var errCode uint16
	if titleType != 0 || elementNo != 0 {
		// Validar título oficial, Permit (Permit==1: siempre equipable; Permit==0: requiere desbloqueo en DB)
		autoPermit := false
		if h.dataStore != nil && h.dataStore.TitleCatalog != nil {
			def := h.dataStore.TitleCatalog.ByType[titleType]
			if def == nil {
				errCode = 0x0A03
			} else if def.Permit == 1 {
				autoPermit = true
			}
		}
		if errCode == 0 && !autoPermit && h.charRepo != nil {
			titles, err := h.charRepo.GetCharacterTitles(player.Char.ID)
			if err != nil {
				errCode = 0x0A03
			} else {
				found := false
				for _, t := range titles {
					if t != nil && t.TitleType == int16(titleType) && t.ElementNo != TitleElementLocked {
						if t.ElementNo >= elementNo {
							found = true
							break
						}
					}
				}
				if !found {
					errCode = 0x0A03
				}
			}
		}
	}

	if errCode == 0 {
		player.CurrentTitleType = titleType
		player.CurrentTitleElement = elementNo
		player.CurrentTitleMobID = mobID
		player.LastTitleChangeAt = time.Now()
		if h.charRepo != nil {
			_ = h.charRepo.SetCurrentCharacterTitle(player.Char.ID, titleType, elementNo, mobID)
		}
		h.ApplyCharacterTitleState(player)
	}

	// PROTO_NC_CT_SET_CURRENT_ACK (0x6002, 6B): Type(1), ElementNo(1), MobID(2), Error(2)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_CT_SET_CURRENT_ACK)
	ack.WriteByte(titleType)
	ack.WriteByte(elementNo)
	ack.WriteUint16(mobID)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)

	// PROTO_NC_CT_SET_SOMEONECHANGE_CMD (0x6003, 6B): hnd(2), Type(1), ElementNo(1), MobID(2)
	if errCode == 0 {
		bcast := protocol.NewPacketWriter(protocol.PROTO_NC_CT_SET_SOMEONECHANGE_CMD)
		bcast.WriteUint16(player.MapObjectID)
		bcast.WriteByte(titleType)
		bcast.WriteByte(elementNo)
		bcast.WriteUint16(mobID)
		if player.CurrentMap != nil && player.CurrentMap.grid != nil {
			px, py := player.GetPosition()
			player.CurrentMap.grid.BroadcastAOI(bcast, px, py, player.MapObjectID)
		}
	}
}

// UnlockOrAdvanceTitle registra o incrementa progreso hacia un título en CharacterTitleData.shn
// y emite PROTO_NC_CT_SET_CMD (0x6004) cuando se alcanza un nuevo nivel del título.
func (h *Handler) UnlockOrAdvanceTitle(p *ZonePlayer, titleType uint8, deltaOrAbsolute int64, isAbsolute bool) {
	if h == nil || p == nil || p.Char == nil {
		return
	}
	var def *CharacterTitleDef
	if h.dataStore != nil && h.dataStore.TitleCatalog != nil {
		def = h.dataStore.TitleCatalog.ByType[titleType]
	}

	curElement := TitleElementLocked
	var curVal int64
	hasExisting := false
	if h.charRepo != nil {
		if existing, err := h.charRepo.GetCharacterTitles(p.Char.ID); err == nil {
			for _, t := range existing {
				if t != nil && t.TitleType == int16(titleType) {
					hasExisting = true
					if t.ElementValue > curVal {
						curVal = t.ElementValue
					}
					if t.ElementNo != TitleElementLocked && (curElement == TitleElementLocked || t.ElementNo > curElement) {
						curElement = t.ElementNo
					}
				}
			}
		}
	}

	newVal := curVal
	if isAbsolute {
		if deltaOrAbsolute > newVal {
			newVal = deltaOrAbsolute
		}
	} else {
		newVal += deltaOrAbsolute
	}

	newElem := curElement
	var fameGain uint32
	unlockedNewStage := false
	if def != nil {
		for idx, st := range def.Stages {
			// Ignorar stages vacíos o sin umbral positivo (evita falsos desbloqueos cuando Value0 == 0)
			if st.Title == "" || st.Value == 0 {
				continue
			}
			if newVal >= int64(st.Value) {
				stageElem := byte(idx)
				if newElem == TitleElementLocked || stageElem > newElem {
					newElem = stageElem
					fameGain += st.Fame
					unlockedNewStage = true
				}
			}
		}
	} else if !hasExisting {
		newElem = 0
		unlockedNewStage = true
	}

	if !hasExisting && !unlockedNewStage && newVal <= curVal && (def == nil || def.Refresh == 0) {
		return
	}

	if h.charRepo != nil {
		if err := h.charRepo.SetCharacterTitleProgress(p.Char.ID, titleType, newElem, newVal); err != nil {
			log.Printf("[Zone][Title] Error SetCharacterTitleProgress char %d type %d: %v", p.Char.ID, titleType, err)
			return
		}
	}

	if fameGain > 0 && h.charRepo != nil {
		beforeFame := p.Char.TCharacterState.Fame
		_ = h.charRepo.AddCharFame(p.Char.ID, int(fameGain))
		if p.Char.TCharacterState.Fame == beforeFame {
			p.Char.TCharacterState.Fame += int(fameGain)
		}
		if p.Client != nil {
			famePkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_FAMECHANGE_CMD)
			famePkt.WriteUint32(uint32(p.Char.TCharacterState.Fame))
			_ = p.Client.SendPacket(famePkt)
		}
	}

	if unlockedNewStage && p.Client != nil {
		// PROTO_NC_CT_SET_CMD (0x6004, 2B): Type(1), ElementNo(1)
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_CT_SET_CMD)
		cmd.WriteByte(titleType)
		cmd.WriteByte(newElem)
		_ = p.Client.SendPacket(cmd)
	}
}

// OnMonsterKilledTitles replica CCharacterTitleZone::CT_KillMob (Zone.exe @ 0x005CBE70):
// incrementa únicamente Type 11 ("Monster Hunter", V=[1000,10000,100000,1000000])
// cuando mob.Level + 10 >= player.Level.
func (h *Handler) OnMonsterKilledTitles(p *ZonePlayer, mob *ZoneMonster) {
	if h == nil || p == nil || p.Char == nil || mob == nil || h.dataStore == nil || h.dataStore.TitleCatalog == nil {
		return
	}
	if int(mob.Level)+10 < int(p.Char.Level) {
		return
	}
	if _, ok := h.dataStore.TitleCatalog.ByType[TitleTypeKillMob]; !ok {
		return
	}
	h.UnlockOrAdvanceTitle(p, TitleTypeKillMob, 1, false)
}

// OnPlayerKilledByMobTitles replica CCharacterTitleZone::CT_KilledByMob (Zone.exe @ 0x005CBDD0):
// avanza Type 9 ("Tough Cookie") siempre y Type 8 ("Joker Punchline") si el mob es de nivel menor al jugador.
func (h *Handler) OnPlayerKilledByMobTitles(p *ZonePlayer, mob *ZoneMonster) {
	if h == nil || p == nil || p.Char == nil || mob == nil || h.dataStore == nil || h.dataStore.TitleCatalog == nil {
		return
	}
	if _, ok := h.dataStore.TitleCatalog.ByType[TitleTypeKilledByMob]; ok {
		h.UnlockOrAdvanceTitle(p, TitleTypeKilledByMob, 1, false)
	}
	if int(mob.Level) < int(p.Char.Level) {
		if _, ok := h.dataStore.TitleCatalog.ByType[TitleTypeKilledByDiffMob]; ok {
			h.UnlockOrAdvanceTitle(p, TitleTypeKilledByDiffMob, 1, false)
		}
	}
}

// OnPlayerLevelUpTitles replica CCharacterTitleZone::CT_LevelUp (Zone.exe @ 0x005CC2F0):
// avanza únicamente el título de nivel correspondiente a la rama de clase del jugador.
func (h *Handler) OnPlayerLevelUpTitles(p *ZonePlayer) {
	if h == nil || p == nil || p.Char == nil || h.dataStore == nil || h.dataStore.TitleCatalog == nil {
		return
	}
	cls := p.Char.TCharacter.Class
	if cls == 0 {
		cls = byte(p.Char.Job)
	}
	var tType uint8
	switch {
	case cls >= 1 && cls <= 5:
		tType = TitleTypeLevelFighter
	case cls >= 6 && cls <= 10:
		tType = TitleTypeLevelCleric
	case cls >= 11 && cls <= 15:
		tType = TitleTypeLevelArcher
	case cls >= 16 && cls <= 20:
		tType = TitleTypeLevelMage
	case cls >= 21 && cls <= 25:
		tType = TitleTypeLevelTrickster
	case cls >= 26 && cls <= 27:
		tType = TitleTypeLevelCrusader
	default:
		return
	}
	if _, ok := h.dataStore.TitleCatalog.ByType[tType]; !ok {
		return
	}
	h.UnlockOrAdvanceTitle(p, tType, int64(p.Char.Level), true)
}

// ---------- Dept 49: Colección de Cartas (PROTO_NC_COLLECT_*) ----------

// writeCardCollectBlock serializa PROTO_NC_CHAR_CARDCOLLECT_CMD: chrregnum(4), number(2), []CardInform(11B c/u).
func writeCardCollectBlock(pw *protocol.PacketWriter, charID uint32, cards []*database.CollectionCardData) {
	pw.WriteUint32(charID)
	pw.WriteUint16(uint16(len(cards)))
	for _, c := range cards {
		var rt uint32
		if !c.RegistTime.IsZero() {
			// Fiesta.bin.asm 0x004bbb4e (mktime) / 0x0049cbd1 -> 0x004e9710:
			// RegistTime es un timestamp Unix de 32 bits (time_t).
			rt = uint32(c.RegistTime.Unix())
		}
		pw.WriteUint32(rt)
		pw.WriteUint32(uint32(c.SerialNo))
		pw.WriteUint16(uint16(c.CardID))
		pw.WriteByte(c.StarNumber)
	}
}

// writeCardBookmarkBlock serializa PROTO_NC_CHAR_CARDCOLLECT_BOOKMARK_CMD: chrregnum(4), number(2), []Bookmark(4B c/u).
func writeCardBookmarkBlock(pw *protocol.PacketWriter, charID uint32, bookmarks []*database.CollectionBookmarkData) {
	pw.WriteUint32(charID)
	pw.WriteUint16(uint16(len(bookmarks)))
	for _, b := range bookmarks {
		pw.WriteUint16(uint16(b.Slot))
		pw.WriteUint16(uint16(b.CardID))
	}
}

// sendPlayerCollectionOnLogin envía las 3 tablas de colección del personaje al entrar al mapa.
func (h *Handler) sendPlayerCollectionOnLogin(p *ZonePlayer) {
	if h == nil || p == nil || p.Client == nil || p.Char == nil || h.charRepo == nil {
		return
	}
	cards, _ := h.charRepo.GetCollectionCards(p.Char.ID)
	if len(cards) > 0 {
		pkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_CARDCOLLECT_CMD)
		writeCardCollectBlock(pkt, uint32(p.Char.ID), cards)
		_ = p.Client.SendPacket(pkt)
	}

	bookmarks, _ := h.charRepo.GetCollectionFavorites(p.Char.ID)
	if len(bookmarks) > 0 {
		bmPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_CARDCOLLECT_BOOKMARK_CMD)
		writeCardBookmarkBlock(bmPkt, uint32(p.Char.ID), bookmarks)
		_ = p.Client.SendPacket(bmPkt)
	}

	rewards, _ := h.charRepo.GetCollectionRewards(p.Char.ID)
	if len(rewards) > 0 {
		rwPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLIENT_CARDCOLLECT_REWARD_CMD)
		rwPkt.WriteUint32(uint32(p.Char.ID))
		rwPkt.WriteUint16(uint16(len(rewards)))
		for _, rwID := range rewards {
			rwPkt.WriteUint16(uint16(rwID))
		}
		_ = p.Client.SendPacket(rwPkt)
	}
}

// handleCollectPeepingReq implementa PROTO_NC_COLLECT_PEEPING_REQ (0xC401):
// Inspecciona la colección de cartas y favoritos de otro jugador y responde 0xC405 y 0xC406.
func (h *Handler) handleCollectPeepingReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}

	targetName, err := pkt.Reader.ReadString(20)
	if err != nil {
		return
	}

	var targetCharID int
	var errCode uint16
	if tp, found := h.GetPlayerByName(targetName); found && tp != nil && tp.Char != nil {
		targetCharID = tp.Char.ID
	} else if h.charRepo != nil {
		if ch, err := h.charRepo.GetCharacterByName(targetName); err == nil && ch != nil {
			targetCharID = ch.ID
		} else {
			errCode = 1
		}
	} else {
		errCode = 1
	}

	var cards []*database.CollectionCardData
	var bookmarks []*database.CollectionBookmarkData
	if errCode == 0 && h.charRepo != nil {
		cards, _ = h.charRepo.GetCollectionCards(targetCharID)
		bookmarks, _ = h.charRepo.GetCollectionFavorites(targetCharID)
	}

	// 1. PROTO_NC_COLLECT_PEEPING_COLLECT_ACK (0xC405)
	ack1 := protocol.NewPacketWriter(protocol.PROTO_NC_COLLECT_PEEPING_COLLECT_ACK)
	ack1.WriteString(targetName, 20)
	ack1.WriteUint16(errCode)
	writeCardCollectBlock(ack1, uint32(targetCharID), cards)
	_ = client.SendPacket(ack1)

	// 2. PROTO_NC_COLLECT_PEEPING_COLLECT_BOOKMARK_ACK (0xC406)
	ack2 := protocol.NewPacketWriter(protocol.PROTO_NC_COLLECT_PEEPING_COLLECT_BOOKMARK_ACK)
	ack2.WriteString(targetName, 20)
	ack2.WriteUint16(errCode)
	writeCardBookmarkBlock(ack2, uint32(targetCharID), bookmarks)
	_ = client.SendPacket(ack2)
}

// handleCollectCardRegistReq implementa PROTO_NC_COLLECT_CARDREGIST_REQ (0xC408):
// Registra una carta desde el inventario (Box 9), calcula su estrella desde CollectCardStarRate.shn,
// persiste serial/registro vía usp_Collection_* y responde PROTO_NC_COLLECT_CARDREGIST_ACK (0xC40B).
func (h *Handler) handleCollectCardRegistReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	invenSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}

	sendAck := func(cardID uint16, star byte, serial uint32, errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_COLLECT_CARDREGIST_ACK)
		ack.WriteByte(invenSlot)
		ack.WriteUint16(cardID)
		ack.WriteByte(star)
		ack.WriteUint32(serial)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	srcItem := h.findItemAt(player.Char.ID, 9, int16(invenSlot))
	if srcItem == nil {
		sendAck(0, 0, 0, 0x2B91)
		return
	}

	if h.dataStore == nil || h.dataStore.CollectCatalog == nil || h.itemStore == nil {
		sendAck(0, 0, 0, 0x2B91)
		return
	}
	info, ok := h.itemStore.GetItemInfo(srcItem.ItemID)
	if !ok || info == nil {
		sendAck(0, 0, 0, 0x2B91)
		return
	}
	// sp_NC_COLLECT_CARDREGIST_REQ @ 0x0062862B: exige ItemClass == 31 (0x1F), si no err = 0x2B92
	if info.Class != 31 {
		sendAck(0, 0, 0, 0x2B92)
		return
	}
	cardDef := h.dataStore.CollectCatalog.CardsByItemInx[strings.ToLower(info.InxName)]
	if cardDef == nil {
		sendAck(0, 0, 0, 0x2B92)
		return
	}

	// Si la carta ya tiene Star/Serial asignados al abrirse (MobCardOpen), preservarlos al registrarla
	var star byte
	var nextSerial int64
	if opts, err := h.charRepo.GetItemOptions(srcItem.ItemKey); err == nil {
		if v, ok := opts[iotCardStar]; ok && v > 0 {
			star = byte(v)
		}
		if v, ok := opts[iotCardSerial]; ok && v > 0 {
			nextSerial = v
		}
	}
	if star == 0 {
		star = h.dataStore.CollectCatalog.RollStar(cardDef.CardGradeType)
	}
	// Anti-downgrade: si la carta ya está registrada en el álbum con >= estrellas, rechazar
	if existingCards, err := h.charRepo.GetCollectionCards(player.Char.ID); err == nil {
		for _, ec := range existingCards {
			if ec != nil && uint16(ec.CardID) == cardDef.CardID && ec.StarNumber >= star {
				sendAck(cardDef.CardID, star, uint32(nextSerial), 0x2B91)
				return
			}
		}
	}
	if nextSerial == 0 {
		nextSerial = 1
		if serials, err := h.charRepo.GetCollectionSerialList(); err == nil {
			nextSerial = serials[int(cardDef.CardID)] + 1
		}
		if err := h.charRepo.SetCollectionSerialCount(int(cardDef.CardID), nextSerial); err != nil {
			log.Printf("[Zone][Collect] SetCollectionSerialCount err: %v", err)
		}
	}

	if err := h.charRepo.RegisterCollectionCard(player.Char.ID, int(cardDef.CardID), nextSerial, star, srcItem.ItemKey); err != nil {
		log.Printf("[Zone][Collect] RegisterCollectionCard err: %v", err)
		sendAck(cardDef.CardID, star, uint32(nextSerial), 1)
		return
	}

	// Consumir 1 carta del inventario:
	// usp_Collection_setCard ya elimina la fila de tItem cuando se pasa itemKey (Flags <= 1).
	if srcItem.Flags > 1 {
		srcItem.Flags--
		_ = h.charRepo.UpdateItemFlags(srcItem.ItemKey, int(srcItem.Flags))
		h.sendCellChange(client, 9, int16(invenSlot), srcItem, 0xFFFF)
	} else {
		h.sendCellChange(client, 9, int16(invenSlot), nil, 0xFFFF)
	}

	// Desbloquear título asociado si la carta figura en CollectCardTitle.shn
	if h.dataStore.TitleCatalog != nil {
		if titleType, hasTitle := h.dataStore.TitleCatalog.CardTitleByItemInx[strings.ToLower(cardDef.ItemInx)]; hasTitle {
			h.UnlockOrAdvanceTitle(player, titleType, 1, true)
		}
	}

	// Fiesta.bin.asm 0x004bbac4: código de éxito oficial de 0xC40B = 0x2B90
	sendAck(cardDef.CardID, star, uint32(nextSerial), 0x2B90)
}

// handleCollectBookmarkRegistReq implementa PROTO_NC_COLLECT_BOOKMARK_REGIST_REQ (0xC40C).
func (h *Handler) handleCollectBookmarkRegistReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	slot, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	cardID, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	// Fiesta.bin.asm 0x004b37ce: éxito oficial de 0xC40F = 0x2BA0; CardID=0xFFFF o 0 remueve el marcador
	errCode := uint16(0x2BA0)
	regist := cardID != 0 && cardID != 0xFFFF
	if regist {
		cards, _ := h.charRepo.GetCollectionCards(player.Char.ID)
		owned := false
		for _, c := range cards {
			if c != nil && uint16(c.CardID) == cardID {
				owned = true
				break
			}
		}
		if !owned {
			errCode = 0x2BA1
		}
	}

	if errCode == 0x2BA0 {
		if err := h.charRepo.SetCollectionFavorite(player.Char.ID, byte(slot), int(cardID), regist); err != nil {
			errCode = 0x2BA1
		}
	}

	// PROTO_NC_COLLECT_BOOKMARK_REGIST_ACK (0xC40F, 6B): BookMarkSlot(2), CardID(2), err(2)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_COLLECT_BOOKMARK_REGIST_ACK)
	ack.WriteUint16(slot)
	ack.WriteUint16(cardID)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// handleCollectRewardReq implementa PROTO_NC_COLLECT_REWARD_REQ (0xC410).
func (h *Handler) handleCollectRewardReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	rewardID, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	rewardItemID, _ := pkt.Reader.ReadUint16() // RewardItem elegido por cliente (para RewardID con múltiples opciones, ej. ID 8)

	sendAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_COLLECT_REWARD_ACK)
		ack.WriteUint16(rewardID)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	if h.dataStore == nil || h.dataStore.CollectCatalog == nil || h.itemStore == nil {
		sendAck(0x2BAB)
		return
	}

	// Verificar que no haya sido reclamada antes (Zone.exe 0x00628F94 -> 0x2BA9)
	claimed, _ := h.charRepo.GetCollectionRewards(player.Char.ID)
	for _, cid := range claimed {
		if uint16(cid) == rewardID {
			sendAck(0x2BA9)
			return
		}
	}

	// Resolver CollectCardReward.shn respetando múltiples opciones por RewardID (Zone.exe 0x00628FD8 -> 0x2BAB)
	choices := h.dataStore.CollectCatalog.RewardChoicesByID[rewardID]
	var rwDef *CollectRewardDef
	var rewardItemInfo *item.ItemInfo
	if len(choices) > 0 {
		if rewardItemID > 0 {
			if reqInfo, okReq := h.itemStore.GetItemInfo(rewardItemID); okReq && reqInfo != nil {
				for _, ch := range choices {
					if strings.EqualFold(ch.RewardItemInx, reqInfo.InxName) {
						rwDef = ch
						rewardItemInfo = reqInfo
						break
					}
				}
			}
		}
		if rwDef == nil && (rewardItemID == 0 || len(choices) == 1) {
			rwDef = choices[0]
			if info, ok := h.itemStore.GetItemInfoByName(rwDef.RewardItemInx); ok {
				rewardItemInfo = info
			}
		}
	}
	if rwDef == nil || rewardItemInfo == nil {
		sendAck(0x2BAB)
		return
	}

	// Evaluar CC_CardRewardType y CC_CardLot (cca_IsRewardCondition @ 0x00628D60 -> 0x2BAC)
	cards, _ := h.charRepo.GetCollectionCards(player.Char.ID)
	if !h.dataStore.CollectCatalog.CheckRewardCondition(rwDef, cards) {
		sendAck(0x2BAC)
		return
	}

	freeSlot, hasSlot := h.findFreeInvenSlot(player.Char.ID)
	if !hasSlot {
		sendAck(0x2BAA)
		return
	}

	lot := int32(rwDef.RewardLot)
	if lot <= 0 {
		lot = 1
	}

	if err := h.charRepo.SetCollectionReward(player.Char.ID, int(rewardID)); err != nil {
		sendAck(0x2BA9)
		return
	}

	newItem := &database.Item{
		StorageType: 9,
		Owner:       player.Char.ID,
		Storage:     freeSlot,
		ItemID:      rewardItemInfo.ID,
		Flags:       lot,
	}
	if err := h.charRepo.CreateItem(newItem); err != nil {
		sendAck(0x2BAA)
		return
	}
	h.initItemDefaultOptions(newItem)
	h.sendCellChange(client, 9, freeSlot, newItem, 0xFFFF)

	// Fiesta.bin.asm 0x004b385d: código de éxito oficial de 0xC413 = 0x2BA8
	sendAck(0x2BA8)
	_ = time.Now()
}
