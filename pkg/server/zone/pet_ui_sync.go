package zone

import (
	"encoding/json"
	"math"
	"time"

	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

const (
	// XelionCore custom opcodes (dept 63) para la ventana dedicada PetWindow.vue (Ultralight).
	xelionPetSyncOpCode      uint16 = (63 << 10) | 5 // 0xFC05 (S2C)
	xelionPetSyncReqOpCode   uint16 = (63 << 10) | 6 // 0xFC06 (C2S)
	xelionPetActionReqOpCode uint16 = (63 << 10) | 7 // 0xFC07 (C2S)
)

type xelionPetEntry struct {
	PetRegNum     uint32  `json:"petRegNum"`
	PupID         uint32  `json:"pupId"`
	PupIDX        string  `json:"pupIdx"`
	SpeciesName   string  `json:"speciesName"`
	Role          string  `json:"role"`
	Name          string  `json:"name"`
	ItemID        uint16  `json:"itemId"`
	IsActive      bool    `json:"isActive"`
	Level         uint16  `json:"level"`
	MaxLevel      int     `json:"maxLevel"`
	Exp           uint64  `json:"exp"`
	NextExp       uint64  `json:"nextExp"`
	HP            int     `json:"hp"`
	MaxHP         int     `json:"maxHp"`
	SP            int     `json:"sp"`
	MaxSP         int     `json:"maxSp"`
	Str           int     `json:"str"`
	End           int     `json:"end"`
	Int           int     `json:"int"`
	Dex           int     `json:"dex"`
	Spr           int     `json:"spr"`
	MinDmg        int     `json:"minDmg"`
	MaxDmg        int     `json:"maxDmg"`
	Def           int     `json:"def"`
	MDef          int     `json:"mDef"`
	HitRate       int     `json:"hitRate"`
	Evasion       int     `json:"evasion"`
	CritRate      float64 `json:"critRate"`
	AttackRange   int32   `json:"attackRange"`
	AttackSpeedMs int     `json:"attackSpeedMs"`
	HPRegen       int     `json:"hpRegen"`
	SPRegen       int     `json:"spRegen"`
	Mind          uint8   `json:"mind"`
	MindLabel     string  `json:"mindLabel"`
	Stress        uint8   `json:"stress"`
	CombatMode    uint8   `json:"combatMode"` // 0=Pasivo, 1=Asistir, 2=Defensivo
}

type xelionPetActiveRuntime struct {
	Handle             uint16 `json:"handle"`
	AIActive           bool   `json:"aiActive"`
	PendingNewName     bool   `json:"pendingNewName"`
	MasterCalling      bool   `json:"masterCalling"`
	IsMoving           bool   `json:"isMoving"`
	IsRunning          bool   `json:"isRunning"`
	MindFrac           int32  `json:"mindFrac"`
	StressFrac         int32  `json:"stressFrac"`
	CombatTargetHandle uint16 `json:"combatTargetHandle"`
	AnimationIndex     string `json:"animationIndex"`
	SummonedSeconds    int64  `json:"summonedSeconds"`
	DistToMaster       int    `json:"distToMaster"`
}

type xelionPetSyncPayload struct {
	Pets                 []xelionPetEntry        `json:"pets"`
	ActivePetRegNum      uint32                  `json:"activePetRegNum"`
	ActiveRuntime        *xelionPetActiveRuntime `json:"activeRuntime,omitempty"`
	CooldownRemainingSec int                     `json:"cooldownRemainingSec"`
	MaxLevel             int                     `json:"maxLevel"`
	OwnerLevel           int                     `json:"ownerLevel"`
	ErrorMsg             string                  `json:"errorMsg,omitempty"`
}

type xelionPetActionReq struct {
	Action    string `json:"action"`    // "summon" | "unsummon" | "setMode"
	PetRegNum uint32 `json:"petRegNum"` // nPetNo
	Mode      uint8  `json:"mode"`      // 0=Pasivo, 1=Asistir, 2=Defensivo
}

func petMindLabel(mind uint8) string {
	switch {
	case mind >= 67:
		return "Alegre"
	case mind >= 34:
		return "Neutral"
	default:
		return "Tímida"
	}
}

func (h *Handler) resolvePupIDXAndSpecies(pupID uint32) (string, string) {
	pupIDX := "P_Slime"
	species := ""
	if h.dataStore != nil && h.dataStore.PupCatalog != nil {
		def := h.dataStore.PupCatalog.MainByID[pupID]
		if def == nil {
			def = h.dataStore.PupCatalog.MainByID[1]
		}
		if def != nil {
			pupIDX = def.PupIDX
			species = h.dataStore.PupCatalog.DefaultViewName(def.PupIDX)
		}
	}
	if species == "" {
		species = pupIDX
	}
	return pupIDX, species
}

// InvalidatePetCache fuerza la recarga de tPetNew en el próximo SendPetUISync.
func (h *Handler) InvalidatePetCache(player *ZonePlayer) {
	if player != nil {
		player.PetCacheLoaded = false
	}
}

// SendPetUISync envía el listado completo de mascotas y el estado en vivo de la mascota activa (0xFC05).
func (h *Handler) SendPetUISync(player *ZonePlayer) {
	h.sendPetUISyncWithError(player, "")
}

func (h *Handler) sendPetUISyncWithError(player *ZonePlayer, errMsg string) {
	if h == nil || player == nil || player.Client == nil || player.Char == nil {
		return
	}

	maxLvl := h.petMaxLevel()
	var activeReg uint32
	var runtime *xelionPetActiveRuntime

	if player.Pet != nil {
		player.Pet.mu.RLock()
		activeReg = player.Pet.PetRegNum
		rt := &xelionPetActiveRuntime{
			Handle:             player.Pet.Handle,
			AIActive:           player.Pet.AIActive,
			PendingNewName:     player.Pet.PendingNewName,
			MasterCalling:      player.Pet.MasterCalling,
			IsMoving:           player.Pet.IsMoving,
			IsRunning:          player.Pet.IsRunning,
			MindFrac:           player.Pet.MindFrac,
			StressFrac:         player.Pet.StressFrac,
			CombatTargetHandle: player.Pet.CombatTargetHandle,
			AnimationIndex:     player.Pet.AnimationIndex,
		}
		summonedAt := player.Pet.SummonedAt
		px, py := player.Pet.X, player.Pet.Y
		player.Pet.mu.RUnlock()

		if !summonedAt.IsZero() {
			if s := int64(time.Since(summonedAt).Seconds()); s > 0 {
				rt.SummonedSeconds = s
			}
		}
		dx := float64(int32(player.Char.XPos) - px)
		dy := float64(int32(player.Char.YPos) - py)
		rt.DistToMaster = int(math.Round(math.Hypot(dx, dy)))
		runtime = rt
	}

	var entries []xelionPetEntry
	if h.charRepo != nil {
		if !player.PetCacheLoaded {
			if dbPets, err := h.charRepo.GetPetsByOwner(player.Char.ID); err == nil {
				player.PetCollectionCache = dbPets
				player.PetCacheLoaded = true
			}
		}
		dbPets := player.PetCollectionCache
		if len(dbPets) > 0 {
			entries = make([]xelionPetEntry, 0, len(dbPets))
			for _, pd := range dbPets {
				if pd == nil {
					continue
				}
				pupID := pd.PupID
				if pupID == 0 {
					pupID = 1
				}
				itemID := pd.ItemID
				if itemID == 0 {
					switch pupID {
					case 2:
						itemID = 63805
					case 3:
						itemID = 63806
					default:
						itemID = 63804
					}
				}
				pupIDX, species := h.resolvePupIDXAndSpecies(pupID)
				lvl := pd.Level
				if lvl < 1 {
					lvl = 1
				}
				exp := pd.Exp
				mind := pd.Mind
				stress := pd.Stress
				mode := pd.CombatMode
				isActive := player.Pet != nil && uint32(pd.PetNo) == activeReg

				stats := h.dataStore.PetStore.ComputeStats(pupIDX, int(lvl))
				curHP := pd.CurHP
				if curHP < 0 {
					curHP = 0
				}
				if curHP > stats.MaxHP {
					curHP = stats.MaxHP
				}
				curSP := pd.CurSP
				if curSP < 0 {
					curSP = 0
				}
				if curSP > stats.MaxSP {
					curSP = stats.MaxSP
				}

				if isActive {
					player.Pet.mu.RLock()
					lvl = player.Pet.Level
					exp = player.Pet.Exp
					curHP = player.Pet.CurHP
					curSP = player.Pet.CurSP
					mind = player.Pet.Mind
					stress = player.Pet.Stress
					mode = player.Pet.CombatMode
					stats = h.dataStore.PetStore.ComputeStats(pupIDX, int(lvl))
					player.Pet.mu.RUnlock()
				}

				entries = append(entries, xelionPetEntry{
					PetRegNum:     uint32(pd.PetNo),
					PupID:         pupID,
					PupIDX:        pupIDX,
					SpeciesName:   species,
					Role:          stats.Role,
					Name:          pd.PetName,
					ItemID:        itemID,
					IsActive:      isActive,
					Level:         lvl,
					MaxLevel:      maxLvl,
					Exp:           exp,
					NextExp:       h.dataStore.PetStore.NextExpForLevel(int(lvl), maxLvl),
					HP:            curHP,
					MaxHP:         stats.MaxHP,
					SP:            curSP,
					MaxSP:         stats.MaxSP,
					Str:           stats.Strength,
					End:           stats.Constitution,
					Int:           stats.Intelligence,
					Dex:           stats.Dexterity,
					Spr:           stats.MentalPower,
					MinDmg:        stats.MinDmg,
					MaxDmg:        stats.MaxDmg,
					Def:           stats.Def,
					MDef:          stats.MDef,
					HitRate:       stats.HitRate,
					Evasion:       stats.Evasion,
					CritRate:      stats.CritRate,
					AttackRange:   stats.AttackRange,
					AttackSpeedMs: stats.AttackSpeedMs,
					HPRegen:       stats.HPRegen,
					SPRegen:       stats.SPRegen,
					Mind:          mind,
					MindLabel:     petMindLabel(mind),
					Stress:        stress,
					CombatMode:    mode,
				})
			}
		}
	}

	if player.Pet != nil {
		player.Pet.mu.Lock()
		player.Pet.UIDirty = false
		player.Pet.mu.Unlock()
	}

	cdRem := 0
	if !player.PetSummonCooldownUntil.IsZero() && time.Now().Before(player.PetSummonCooldownUntil) {
		cdRem = int(time.Until(player.PetSummonCooldownUntil).Seconds()) + 1
	}

	payload := xelionPetSyncPayload{
		Pets:                 entries,
		ActivePetRegNum:      activeReg,
		ActiveRuntime:        runtime,
		CooldownRemainingSec: cdRem,
		MaxLevel:             maxLvl,
		OwnerLevel:           int(player.Char.Level),
		ErrorMsg:             errMsg,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	pw := protocol.NewPacketWriter(xelionPetSyncOpCode)
	pw.WriteBytes(raw)
	_ = player.Client.SendPacket(pw)
}

func (h *Handler) handleXelionPetSyncReq(client *network.Client) {
	player, ok := h.getPlayer(client)
	if !ok {
		return
	}
	h.InvalidatePetCache(player)
	h.SendPetUISync(player)
}

func (h *Handler) handleXelionPetActionReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	rem := pkt.Reader.Remaining()
	if rem <= 0 {
		return
	}
	raw, err := pkt.Reader.ReadBytes(rem)
	if err != nil {
		return
	}
	var req xelionPetActionReq
	if err := json.Unmarshal(raw, &req); err != nil {
		return
	}

	switch req.Action {
	case "summon":
		if okSummon, msg := h.SummonPetByRegNum(player, req.PetRegNum); !okSummon {
			h.sendPetUISyncWithError(player, msg)
		}
	case "unsummon":
		h.UnsummonPlayerPet(player, false)
	case "setMode":
		mode := req.Mode
		if mode > 2 {
			mode = 1
		}
		if player.Pet != nil && (req.PetRegNum == 0 || player.Pet.PetRegNum == req.PetRegNum) {
			player.Pet.mu.Lock()
			player.Pet.CombatMode = mode
			if mode == 0 {
				player.Pet.CombatTargetHandle = 0
			}
			reg := player.Pet.PetRegNum
			lv := player.Pet.Level
			exp := player.Pet.Exp
			hp := player.Pet.CurHP
			sp := player.Pet.CurSP
			player.Pet.mu.Unlock()
			if h.charRepo != nil && reg > 0 {
				_ = h.charRepo.SavePetCombatState(int(reg), lv, exp, hp, sp, mode)
			}
		} else if h.charRepo != nil && req.PetRegNum > 0 {
			if pd, err := h.charRepo.GetPetInfo(int(req.PetRegNum)); err == nil && pd != nil && (pd.OwnerNo == 0 || pd.OwnerNo == player.Char.ID) {
				_ = h.charRepo.SavePetCombatState(pd.PetNo, pd.Level, pd.Exp, pd.CurHP, pd.CurSP, mode)
				h.InvalidatePetCache(player)
			}
		}
		h.SendPetUISync(player)
	}
}
