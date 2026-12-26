package zone

import (
	"encoding/binary"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// ItemActionDef modela una fila de ItemAction.shn.
type ItemActionDef struct {
	ItemActionID      uint32
	ConditionID       uint32
	EffectID          uint32
	CoolTime          uint32
	CoolGroupActionID uint32
}

// ActionPair8 decodifica una columna tipo 29 (8 bytes) de ItemActionCondition.shn / ItemActionEffect.shn:
// los 4 bytes bajos contienen el enum/tipo y los 4 bytes altos el valor/parámetro asociado.
type ActionPair8 struct {
	Type  uint32
	Value uint32
}

func decodeActionPair8(raw []byte) ActionPair8 {
	if len(raw) >= 8 {
		return ActionPair8{
			Type:  binary.LittleEndian.Uint32(raw[0:4]),
			Value: binary.LittleEndian.Uint32(raw[4:8]),
		}
	}
	if len(raw) >= 4 {
		return ActionPair8{
			Type: binary.LittleEndian.Uint32(raw[0:4]),
		}
	}
	return ActionPair8{}
}

// ItemActionConditionDef modela una fila de ItemActionCondition.shn (columnas tipo 29 de 8 bytes).
type ItemActionConditionDef struct {
	ConditionID       uint32
	SubjectTarget     uint8
	SubjectTargetVal  uint32
	ObjectTarget      uint8
	ObjectTargetVal   uint32
	ConditionActivity uint8
	ConditionValue    uint32
	ActivityRate      uint16
	Range             uint16
}

// ItemActionEffectDef modela una fila de ItemActionEffect.shn (columnas tipo 29 de 8 bytes).
type ItemActionEffectDef struct {
	EffectID        uint32
	EffectTarget    uint8
	EffectTargetVal uint32
	EffectActivity  uint8
	EffectActVal    uint32
	Value           uint32
	Area            uint16
}

// ItemActionObserveManager replica el observador oficial de Zone.pdb (ItemActionObserveManager):
// registra acciones activas por ítems equipados, gemas engarzadas (ActionEffectItem.shn) y sets (SetEffect.shn),
// manteniendo cooldowns por grupo (CoolGroupActionID) y disparando efectos en uso de ítem / combate / skill.
type ItemActionObserveManager struct {
	mu        sync.RWMutex
	Actions   map[uint32]uint32    // ItemActionID -> refcount
	GroupCool map[uint32]time.Time // CoolGroupActionID -> vencimiento
}

// NewItemActionObserveManager crea un gestor de acciones de ítem vacío.
func NewItemActionObserveManager() *ItemActionObserveManager {
	return &ItemActionObserveManager{
		Actions:   make(map[uint32]uint32),
		GroupCool: make(map[uint32]time.Time),
	}
}

func (m *ItemActionObserveManager) AddAction(actionID uint32) {
	if m == nil || actionID == 0 {
		return
	}
	m.mu.Lock()
	if m.Actions == nil {
		m.Actions = make(map[uint32]uint32)
	}
	m.Actions[actionID]++
	m.mu.Unlock()
}

func (m *ItemActionObserveManager) DelAction(actionID uint32) {
	if m == nil || actionID == 0 {
		return
	}
	m.mu.Lock()
	if m.Actions != nil {
		if c := m.Actions[actionID]; c <= 1 {
			delete(m.Actions, actionID)
		} else {
			m.Actions[actionID] = c - 1
		}
	}
	m.mu.Unlock()
}

func (m *ItemActionObserveManager) HasAction(actionID uint32) bool {
	if m == nil || actionID == 0 {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.Actions[actionID] > 0
}

func (m *ItemActionObserveManager) SnapshotIDs() []uint32 {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]uint32, 0, len(m.Actions))
	for id, cnt := range m.Actions {
		if cnt > 0 {
			out = append(out, id)
		}
	}
	return out
}

// lookupItemAction busca una definición en ItemAction.shn por ItemActionID.
func (h *Handler) lookupItemAction(actionID uint32) (ItemActionDef, bool) {
	var out ItemActionDef
	if h == nil || actionID == 0 {
		return out, false
	}
	tbl := h.getSHN("ItemAction")
	if tbl == nil {
		return out, false
	}
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		if uint32(r.GetInt("ItemActionID")) == actionID {
			return ItemActionDef{
				ItemActionID:      actionID,
				ConditionID:       uint32(r.GetInt("ConditionID")),
				EffectID:          uint32(r.GetInt("EffectID")),
				CoolTime:          uint32(r.GetInt("CoolTime")),
				CoolGroupActionID: uint32(r.GetInt("CoolGroupActionID")),
			}, true
		}
	}
	return out, false
}

// lookupItemActionCondition busca una fila en ItemActionCondition.shn por ConditionID
// decodificando los 8 bytes de SubjectTarget, ObjectTarget y ConditionActivity.
func (h *Handler) lookupItemActionCondition(condID uint32) (ItemActionConditionDef, bool) {
	var out ItemActionConditionDef
	if h == nil || condID == 0 {
		return out, false
	}
	tbl := h.getSHN("ItemActionCondition")
	if tbl == nil {
		return out, false
	}
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		if uint32(r.GetInt("ConditionID")) == condID {
			subj := decodeActionPair8(r.GetBytes("SubjectTarget"))
			obj := decodeActionPair8(r.GetBytes("ObjectTarget"))
			act := decodeActionPair8(r.GetBytes("ConditionActivity"))
			return ItemActionConditionDef{
				ConditionID:       condID,
				SubjectTarget:     uint8(subj.Type),
				SubjectTargetVal:  subj.Value,
				ObjectTarget:      uint8(obj.Type),
				ObjectTargetVal:   obj.Value,
				ConditionActivity: uint8(act.Type),
				ConditionValue:    act.Value,
				ActivityRate:      uint16(r.GetInt("ActivityRate")),
				Range:             uint16(r.GetInt("Range")),
			}, true
		}
	}
	return out, false
}

// lookupItemActionEffect busca una fila en ItemActionEffect.shn por EffectID
// decodificando los 8 bytes de EffectTarget y EffectActivity.
func (h *Handler) lookupItemActionEffect(effectID uint32) (ItemActionEffectDef, bool) {
	var out ItemActionEffectDef
	if h == nil || effectID == 0 {
		return out, false
	}
	tbl := h.getSHN("ItemActionEffect")
	if tbl == nil {
		return out, false
	}
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		if uint32(r.GetInt("EffectID")) == effectID {
			et := decodeActionPair8(r.GetBytes("EffectTarget"))
			ea := decodeActionPair8(r.GetBytes("EffectActivity"))
			return ItemActionEffectDef{
				EffectID:        effectID,
				EffectTarget:    uint8(et.Type),
				EffectTargetVal: et.Value,
				EffectActivity:  uint8(ea.Type),
				EffectActVal:    ea.Value,
				Value:           uint32(r.GetInt("Value")),
				Area:            uint16(r.GetInt("Area")),
			}, true
		}
	}
	return out, false
}

// lookupActionIDsForItem consulta ActionEffectItem.shn por SHINE_ITEM_ID.
func (h *Handler) lookupActionIDsForItem(itemID uint16) []uint32 {
	if h == nil || itemID == 0 {
		return nil
	}
	tbl := h.getSHN("ActionEffectItem")
	if tbl == nil {
		return nil
	}
	var out []uint32
	for i := range tbl.Rows {
		if tbl.Rows[i].GetUint16("SHINE_ITEM_ID") == itemID {
			if aid := uint32(tbl.Rows[i].GetUint16("ItemActionID")); aid > 0 {
				out = append(out, aid)
			}
		}
	}
	return out
}

// rebuildPlayerItemActions reconstruye player.ItemActions a partir del equipamiento en Box 8,
// gemas engarzadas en armas (ActionEffectItem.shn) y sets activos en SetEffect.shn.
func (h *Handler) rebuildPlayerItemActions(player *ZonePlayer, equipped []*database.Item, itemOpts map[int64]map[int16]int64) {
	if h == nil || player == nil {
		return
	}
	prevCool := map[uint32]time.Time(nil)
	if player.ItemActions != nil {
		player.ItemActions.mu.RLock()
		prevCool = player.ItemActions.GroupCool
		player.ItemActions.mu.RUnlock()
	}
	mgr := NewItemActionObserveManager()
	if prevCool != nil {
		mgr.GroupCool = prevCool
	}

	setCounts := make(map[string]int)
	for _, eq := range equipped {
		if eq == nil || eq.ItemID == 0 || eq.ItemID == 0xFFFF || IsVanitySlot(byte(eq.Storage)) {
			continue
		}
		// 1. Acciones directas del ítem equipado en ActionEffectItem.shn
		for _, aid := range h.lookupActionIDsForItem(eq.ItemID) {
			mgr.AddAction(aid)
		}
		// 2. Acciones de gemas engarzadas (iotSocketGem0..2)
		if itemOpts != nil {
			if opts := itemOpts[eq.ItemKey]; len(opts) > 0 {
				for s := int16(0); s < 3; s++ {
					if gemID := uint16(opts[iotSocketGem0+s]); gemID > 0 {
						for _, aid := range h.lookupActionIDsForItem(gemID) {
							mgr.AddAction(aid)
						}
					}
				}
			}
		}
		// 3. Conteo de piezas por SetItemIndex para SetEffect.shn
		if h.itemStore != nil {
			if info, ok := h.itemStore.GetItemInfo(eq.ItemID); ok && info != nil && info.SetItemIndex != "" && info.SetItemIndex != "-" {
				setCounts[strings.ToLower(info.SetItemIndex)]++
			}
		}
	}

	// 4. Registrar ItemActionIDs de SetEffect.shn cuyas piezas equipadas alcanzan Count
	if len(setCounts) > 0 {
		if seTbl := h.getSHN("SetEffect"); seTbl != nil {
			for i := range seTbl.Rows {
				r := &seTbl.Rows[i]
				sIdx := strings.ToLower(strings.TrimSpace(r.GetString("SetItemIndex")))
				need := int(r.GetByte("Count"))
				aid := uint32(r.GetUint16("ItemActionID"))
				if sIdx != "" && need > 0 && aid > 0 && setCounts[sIdx] >= need {
					mgr.AddAction(aid)
				}
			}
		}
	}

	player.ItemActions = mgr
}

// triggerItemActionsForItemID dispara todas las ItemAction vinculadas a itemID en ActionEffectItem.shn.
func (h *Handler) triggerItemActionsForItemID(player *ZonePlayer, itemID uint16) int {
	ids := h.lookupActionIDsForItem(itemID)
	fired := 0
	for _, aid := range ids {
		if h.evaluateItemAction(player, aid) {
			fired++
		}
	}
	return fired
}

// EventRunByItemUse dispara las acciones registradas en ItemActionObserveManager al usar un ítem equipado (Box 8).
func (h *Handler) EventRunByItemUse(player *ZonePlayer, itemID uint16) int {
	if h == nil || player == nil {
		return 0
	}
	fired := h.triggerItemActionsForItemID(player, itemID)
	if player.ItemActions != nil {
		for _, aid := range player.ItemActions.SnapshotIDs() {
			if act, ok := h.lookupItemAction(aid); ok && act.ConditionID > 0 {
				if cond, hasCond := h.lookupItemActionCondition(act.ConditionID); hasCond && cond.ConditionActivity == 10 {
					if h.evaluateItemAction(player, aid) {
						fired++
					}
				}
			}
		}
	}
	return fired
}

// evaluateItemAction evalúa ItemAction.shn -> ItemActionCondition.shn -> ItemActionEffect.shn + ActionEffectAbState.shn
// ejecutando efectos reales (Recover HP/SP, Apply AbState, Dispel) y respetando CoolGroupActionID.
func (h *Handler) evaluateItemAction(player *ZonePlayer, actionID uint32) bool {
	if h == nil || player == nil || actionID == 0 {
		return false
	}
	act, ok := h.lookupItemAction(actionID)
	if !ok {
		return false
	}
	// Evaluar cooldown por grupo de acción (CoolGroupActionID) o ActionID
	coolGrp := act.CoolGroupActionID
	if coolGrp == 0 {
		coolGrp = act.ItemActionID
	}
	now := time.Now()
	if player.ItemActions != nil {
		player.ItemActions.mu.RLock()
		endAt, exists := player.ItemActions.GroupCool[coolGrp]
		player.ItemActions.mu.RUnlock()
		if exists && now.Before(endAt) {
			return false
		}
	}
	cdKey := uint16(coolGrp & 0xFFFF)
	if player.ItemCooldowns != nil {
		if endAt, exists := player.ItemCooldowns[cdKey]; exists && now.Before(endAt) {
			return false
		}
	}
	// Evaluar probabilidad y ActionRangeFactor.shn (RangeCondition::_check @ 0x005CEEF0) en ItemActionCondition.shn
	if act.ConditionID > 0 {
		if cond, hasCond := h.lookupItemActionCondition(act.ConditionID); hasCond {
			if cond.ConditionActivity == 0 && h.dataStore != nil && h.dataStore.ActionRangeCatalog != nil && player.Char != nil {
				if !h.dataStore.ActionRangeCatalog.CheckRange(cond.ConditionValue, player.Char.CurHP, player.MaxHP, player.Char.CurSP, player.MaxSP, uint8(player.Char.Level)) {
					return false
				}
			}
			if cond.ActivityRate > 0 && cond.ActivityRate < 1000 && rand.Intn(1000) >= int(cond.ActivityRate) {
				return false
			}
		}
	}
	// Ejecutar efecto real desde ItemActionEffect.shn (EffectActivity.Type / EffectActVal / Value)
	if act.EffectID > 0 {
		if eff, hasEff := h.lookupItemActionEffect(act.EffectID); hasEff {
			h.applyItemActionEffect(player, eff)
		}
	}
	// Aplicar AbState vinculado en ActionEffectAbState.shn vía catálogo oficial (SubAbState + DispelAttr + EF_JUSTENCHANTITEMUSE)
	h.ApplyActionEffectAbStates(player, uint16(actionID))
	if act.CoolTime > 0 {
		endAt := now.Add(time.Duration(act.CoolTime) * time.Millisecond)
		if player.ItemActions != nil {
			player.ItemActions.mu.Lock()
			if player.ItemActions.GroupCool == nil {
				player.ItemActions.GroupCool = make(map[uint32]time.Time)
			}
			player.ItemActions.GroupCool[coolGrp] = endAt
			player.ItemActions.mu.Unlock()
		}
		if player.ItemCooldowns == nil {
			player.ItemCooldowns = make(map[uint16]time.Time)
		}
		player.ItemCooldowns[cdKey] = endAt
	}
	return true
}

// applyItemActionEffect ejecuta RecoverTypeEffect, AbStateTypeEffect y DispelAttrTypeEffect de ItemActionEffect.shn.
func (h *Handler) applyItemActionEffect(player *ZonePlayer, eff ItemActionEffectDef) {
	if h == nil || player == nil || player.Char == nil {
		return
	}
	switch eff.EffectActivity {
	case 1: // RecoverTypeEffect (EffectActVal: 0=HP, 1=SP, 2=HP%, 3=SP%)
		val := int(eff.Value)
		if val <= 0 {
			return
		}
		switch eff.EffectActVal {
		case 0:
			player.Char.CurHP += val
			if player.MaxHP > 0 && player.Char.CurHP > player.MaxHP {
				player.Char.CurHP = player.MaxHP
			}
			if player.Client != nil {
				hpPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
				hpPkt.WriteUint32(uint32(player.Char.CurHP))
				hpPkt.WriteUint16(player.NextHPChangeOrder())
				_ = player.Client.SendPacket(hpPkt)
			}
		case 1:
			player.Char.CurSP += val
			if player.MaxSP > 0 && player.Char.CurSP > player.MaxSP {
				player.Char.CurSP = player.MaxSP
			}
			if player.Client != nil {
				spPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
				spPkt.WriteUint32(uint32(player.Char.CurSP))
				_ = player.Client.SendPacket(spPkt)
			}
		case 2:
			if player.MaxHP > 0 {
				add := (player.MaxHP * val) / 1000
				player.Char.CurHP += add
				if player.Char.CurHP > player.MaxHP {
					player.Char.CurHP = player.MaxHP
				}
				if player.Client != nil {
					hpPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
					hpPkt.WriteUint32(uint32(player.Char.CurHP))
					hpPkt.WriteUint16(player.NextHPChangeOrder())
					_ = player.Client.SendPacket(hpPkt)
				}
			}
		case 3:
			if player.MaxSP > 0 {
				add := (player.MaxSP * val) / 1000
				player.Char.CurSP += add
				if player.Char.CurSP > player.MaxSP {
					player.Char.CurSP = player.MaxSP
				}
				if player.Client != nil {
					spPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
					spPkt.WriteUint32(uint32(player.Char.CurSP))
					_ = player.Client.SendPacket(spPkt)
				}
			}
		}
	case 2: // AbStateTypeEffect (EffectActVal = AbState RawID/Index, Value = strength)
		abID := uint16(eff.EffectActVal)
		strength := int(eff.Value)
		if strength <= 0 {
			strength = 1
		}
		if abID > 0 {
			abName, abDur := h.resolveAbStateDuration(abID)
			var sub *SubAbStateDef
			if h.dataStore != nil && h.dataStore.SkillCatalog != nil {
				if def := h.dataStore.SkillCatalog.LookupAbStateByAnyID(abID); def != nil {
					abID = def.ID
					abName = def.InxName
					sub = h.dataStore.SkillCatalog.LookupSubAbState(def.SubAbState, strength)
					if sub != nil && sub.KeepTimeMs > 0 {
						abDur = time.Duration(sub.KeepTimeMs) * time.Millisecond
					}
				}
			}
			h.applyOneAbStateToPlayer(player, abID, abName, strength, abDur, true, sub)
		}
	case 3: // DispelAttrTypeEffect (EffectActVal = SubAbState/DispelAttr)
		if eff.EffectActVal > 0 {
			h.removePlayerAbStatesBySubState(player, uint16(eff.EffectActVal))
		}
	}
}
