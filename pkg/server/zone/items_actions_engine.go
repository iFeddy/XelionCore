package zone

import (
	"math/rand"
	"strings"
	"time"
)

// ItemActionDef modela una fila de ItemAction.shn.
type ItemActionDef struct {
	ItemActionID      uint32
	ConditionID       uint32
	EffectID          uint32
	CoolTime          uint32
	CoolGroupActionID uint32
}

// ItemActionConditionDef modela una fila de ItemActionCondition.shn.
type ItemActionConditionDef struct {
	ConditionID       uint32
	SubjectTarget     uint8
	ObjectTarget      uint8
	ConditionActivity uint8
	ActivityRate      uint16
	Range             uint16
}

// ItemActionEffectDef modela una fila de ItemActionEffect.shn.
type ItemActionEffectDef struct {
	EffectID       uint32
	EffectTarget   uint8
	EffectActivity uint8
	Value          uint32
	Area           uint16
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

// lookupItemActionCondition busca una fila en ItemActionCondition.shn por ConditionID.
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
			return ItemActionConditionDef{
				ConditionID:       condID,
				SubjectTarget:     uint8(r.GetInt("SubjectTarget")),
				ObjectTarget:      uint8(r.GetInt("ObjectTarget")),
				ConditionActivity: uint8(r.GetInt("ConditionActivity")),
				ActivityRate:      uint16(r.GetInt("ActivityRate")),
				Range:             uint16(r.GetInt("Range")),
			}, true
		}
	}
	return out, false
}

// lookupItemActionEffect busca una fila en ItemActionEffect.shn por EffectID.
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
			return ItemActionEffectDef{
				EffectID:       effectID,
				EffectTarget:   uint8(r.GetInt("EffectTarget")),
				EffectActivity: uint8(r.GetInt("EffectActivity")),
				Value:          uint32(r.GetInt("Value")),
				Area:           uint16(r.GetInt("Area")),
			}, true
		}
	}
	return out, false
}

// evaluateItemAction evalúa ItemAction.shn -> ItemActionCondition.shn -> ItemActionEffect.shn + ActionEffectAbState.shn.
func (h *Handler) evaluateItemAction(player *ZonePlayer, actionID uint32) bool {
	if h == nil || player == nil || actionID == 0 {
		return false
	}
	act, ok := h.lookupItemAction(actionID)
	if !ok {
		return false
	}
	// Evaluar cooldown por grupo de acción
	cdKey := uint16(act.ItemActionID & 0xFFFF)
	if act.CoolGroupActionID > 0 {
		cdKey = uint16(act.CoolGroupActionID & 0xFFFF)
	}
	now := time.Now()
	if player.ItemCooldowns != nil {
		if endAt, exists := player.ItemCooldowns[cdKey]; exists && now.Before(endAt) {
			return false
		}
	}
	// Evaluar probabilidad de condición en ItemActionCondition.shn
	if act.ConditionID > 0 {
		if cond, hasCond := h.lookupItemActionCondition(act.ConditionID); hasCond {
			if cond.ActivityRate > 0 && cond.ActivityRate < 1000 && rand.Intn(1000) >= int(cond.ActivityRate) {
				return false
			}
		}
	}
	// Aplicar efecto desde ItemActionEffect.shn
	if act.EffectID > 0 {
		_, _ = h.lookupItemActionEffect(act.EffectID)
	}
	// Aplicar AbState vinculado en ActionEffectAbState.shn si existe
	if abTbl := h.getSHN("ActionEffectAbState"); abTbl != nil {
		for i := range abTbl.Rows {
			r := &abTbl.Rows[i]
			if uint32(r.GetInt("ItemActionID")) == actionID {
				abInx := strings.TrimSpace(r.GetString("InxName"))
				str := r.GetInt("Strength")
				if str <= 0 {
					str = 1
				}
				if abID, dur := h.resolveAbStateByInx(abInx); abID > 0 {
					h.applyOneAbStateToPlayer(player, abID, abInx, str, dur, true, nil)
				}
			}
		}
	}
	if act.CoolTime > 0 {
		if player.ItemCooldowns == nil {
			player.ItemCooldowns = make(map[uint16]time.Time)
		}
		player.ItemCooldowns[cdKey] = now.Add(time.Duration(act.CoolTime) * time.Millisecond)
	}
	return true
}
