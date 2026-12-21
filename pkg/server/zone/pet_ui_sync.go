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
	xelionPetSyncOpCode    uint16 = (63 << 10) | 5 // 0xFC05 (S2C)
	xelionPetSyncReqOpCode uint16 = (63 << 10) | 6 // 0xFC06 (C2S)
)

type xelionPetDetailState struct {
	Handle             uint16 `json:"handle"`
	PetRegNum          uint32 `json:"petRegNum"`
	PupID              uint32 `json:"pupId"`
	PupIDX             string `json:"pupIdx"`
	SpeciesName        string `json:"speciesName"`
	Name               string `json:"name"`
	ItemID             uint16 `json:"itemId"`
	ItemSlot           uint16 `json:"itemSlot"`
	HP                 uint32 `json:"hp"`
	MaxHP              uint32 `json:"maxHp"`
	SP                 uint32 `json:"sp"`
	MaxSP              uint32 `json:"maxSp"`
	Mind               uint8  `json:"mind"`
	MindLabel          string `json:"mindLabel"`
	MindFrac           int32  `json:"mindFrac"`
	Stress             uint8  `json:"stress"`
	StressFrac         int32  `json:"stressFrac"`
	MapID              string `json:"mapId"`
	X                  int32  `json:"x"`
	Y                  int32  `json:"y"`
	Dir                uint8  `json:"dir"`
	DirDeg             int    `json:"dirDeg"`
	TargetX            int32  `json:"targetX"`
	TargetY            int32  `json:"targetY"`
	IsMoving           bool   `json:"isMoving"`
	IsRunning          bool   `json:"isRunning"`
	MoveSpeed          uint16 `json:"moveSpeed"`
	BaseSpeed          uint16 `json:"baseSpeed"`
	DistToMaster       int    `json:"distToMaster"`
	AIActive           bool   `json:"aiActive"`
	PendingNewName     bool   `json:"pendingNewName"`
	MasterCalling      bool   `json:"masterCalling"`
	FollowTargetHandle uint16 `json:"followTargetHandle"`
	FollowGap          int32  `json:"followGap"`
	FollowStop         int32  `json:"followStop"`
	AnimationIndex     string `json:"animationIndex"`
	SummonedSeconds    int64  `json:"summonedSeconds"`
}

type xelionPetSyncPayload struct {
	Summoned bool                  `json:"summoned"`
	Pet      *xelionPetDetailState `json:"pet,omitempty"`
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

// SendPetUISync envía el estado completo en vivo de la mascota invocada a la UI Ultralight (0xFC05).
func (h *Handler) SendPetUISync(player *ZonePlayer) {
	if h == nil || player == nil || player.Client == nil {
		return
	}

	pet := player.Pet
	if pet == nil {
		raw, err := json.Marshal(xelionPetSyncPayload{Summoned: false})
		if err != nil {
			return
		}
		pw := protocol.NewPacketWriter(xelionPetSyncOpCode)
		pw.WriteBytes(raw)
		_ = player.Client.SendPacket(pw)
		return
	}

	pet.mu.RLock()
	st := &xelionPetDetailState{
		Handle:             pet.Handle,
		PetRegNum:          pet.PetRegNum,
		PupID:              pet.PupID,
		PupIDX:             pet.PupIDX,
		Name:               pet.Name,
		ItemID:             pet.ItemID,
		ItemSlot:           pet.ItemSlot,
		HP:                 100,
		MaxHP:              100,
		SP:                 50,
		MaxSP:              50,
		Mind:               pet.Mind,
		MindLabel:          petMindLabel(pet.Mind),
		MindFrac:           pet.MindFrac,
		Stress:             pet.Stress,
		StressFrac:         pet.StressFrac,
		X:                  pet.X,
		Y:                  pet.Y,
		Dir:                pet.Dir,
		DirDeg:             int(pet.Dir) * 2,
		TargetX:            pet.TargetX,
		TargetY:            pet.TargetY,
		IsMoving:           pet.IsMoving,
		IsRunning:          pet.IsRunning,
		MoveSpeed:          pet.MoveSpeed,
		BaseSpeed:          130,
		AIActive:           pet.AIActive,
		PendingNewName:     pet.PendingNewName,
		MasterCalling:      pet.MasterCalling,
		FollowTargetHandle: pet.FollowTargetHandle,
		FollowGap:          pet.FollowGap,
		FollowStop:         pet.FollowStop,
		AnimationIndex:     pet.AnimationIndex,
	}
	summonedAt := pet.SummonedAt
	pet.mu.RUnlock()

	if !summonedAt.IsZero() {
		sec := int64(time.Since(summonedAt).Seconds())
		if sec < 0 {
			sec = 0
		}
		st.SummonedSeconds = sec
	}

	if h.dataStore != nil && h.dataStore.PupCatalog != nil {
		if def := h.dataStore.PupCatalog.MainByID[st.PupID]; def != nil && def.PupSpeed > 0 {
			st.BaseSpeed = def.PupSpeed
		}
		if name := h.dataStore.PupCatalog.DefaultViewName(st.PupIDX); name != "" {
			st.SpeciesName = name
		}
	}
	if st.SpeciesName == "" {
		st.SpeciesName = st.PupIDX
	}

	if player.CurrentMap != nil {
		st.MapID = player.CurrentMap.MapID
	}
	if player.Char != nil {
		dx := float64(int32(player.Char.XPos) - st.X)
		dy := float64(int32(player.Char.YPos) - st.Y)
		st.DistToMaster = int(math.Round(math.Hypot(dx, dy)))
	}

	raw, err := json.Marshal(xelionPetSyncPayload{
		Summoned: true,
		Pet:      st,
	})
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
	h.SendPetUISync(player)
}
