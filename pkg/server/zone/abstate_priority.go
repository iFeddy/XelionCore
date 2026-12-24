package zone

import (
	"math/rand"
	"strings"
	"time"
)

// AbnormalStateElementKind representa los 12 ciclos de vida oficiales AbnormalStateElement*
// verificados en re/XelZone.exe (vtables 0x6a36bc..0x6a3b3c, constructor 0x0040F1E0 y tabla 0x00875228).
type AbnormalStateElementKind uint8

const (
	ASE_Normal          AbnormalStateElementKind = iota // "Normal" (vtable 0x6a36bc)
	ASE_Party                                           // "Party" (vtable 0x6a374c)
	ASE_GldAca                                          // "GldAca" (vtable 0x6a380c)
	ASE_WedCpl                                          // "WedCpl" (vtable 0x6a3b3c)
	ASE_Recover                                         // "Recover" (vtable 0x6a36ec)
	ASE_ReinforcedMove                                  // "ReinforcedMove" (vtable 0x6a371c)
	ASE_RestCount                                       // "RestCount" (vtable 0x6a377c)
	ASE_Tick                                            // "Tick" (vtable 0x6a37ac)
	ASE_EachTick                                        // "EachTick" (vtable 0x6a37dc)
	ASE_Hide                                            // "Hide" (vtable 0x6a383c)
	ASE_Polymorph                                       // "Polymorph" (vtable 0x6a386c)
	ASE_RestCountHPRate                                 // "RestCountHPRate" (vtable 0x6a389c)
)

// String retorna el nombre exacto de la clase AbnormalStateElement* en re/XelZone.exe (0x00401520..0x004015D0).
func (k AbnormalStateElementKind) String() string {
	switch k {
	case ASE_Normal:
		return "Normal"
	case ASE_Party:
		return "Party"
	case ASE_GldAca:
		return "GldAca"
	case ASE_WedCpl:
		return "WedCpl"
	case ASE_Recover:
		return "Recover"
	case ASE_ReinforcedMove:
		return "ReinforcedMove"
	case ASE_RestCount:
		return "RestCount"
	case ASE_Tick:
		return "Tick"
	case ASE_EachTick:
		return "EachTick"
	case ASE_Hide:
		return "Hide"
	case ASE_Polymorph:
		return "Polymorph"
	case ASE_RestCountHPRate:
		return "RestCountHPRate"
	default:
		return "Normal"
	}
}

// ResolveAbnormalStateElementKind determina cuál de los 12 ciclos de vida AbnormalStateElement*
// corresponde a un par (AbStateDef, SubAbStateDef) según la arquitectura de re/XelZone.exe (0x0040F1E0 + 0x00875228).
func ResolveAbnormalStateElementKind(abDef *AbStateDef, sub *SubAbStateDef) AbnormalStateElementKind {
	if abDef != nil {
		inxLower := strings.ToLower(abDef.InxName)
		// Variantes de aura de grupo/academia/pareja (AbState.shn: StaAcaMsBuf10PMain/7PMain, StaWeddingBuff)
		if strings.Contains(inxLower, "gldaca") || strings.Contains(inxLower, "academy") || strings.Contains(inxLower, "acamsbuf") {
			return ASE_GldAca
		}
		if strings.Contains(inxLower, "wedcpl") || strings.Contains(inxLower, "couple") || strings.Contains(inxLower, "wedding") {
			return ASE_WedCpl
		}
		if abDef.HasPartyAura() {
			return ASE_Party
		}
		if abDef.DispelIndex == DA_HIDE {
			return ASE_Hide
		}
	}

	if sub != nil {
		hasHide := false
		hasPoly := false
		hasCount := false
		hasShieldRate := false
		hasTick := false
		hasArea := false
		hasDot := false
		hasHeal := false
		hasSpeed := false

		for _, act := range sub.Actions {
			switch act.Index {
			case SAA_HIDEENEMY:
				hasHide = true
			case SAA_METAABILITY, SAA_METASKIN:
				hasPoly = true
			case SAA_COUNT, SAA_IGNOREHITS:
				hasCount = true
			case SAA_SHIELDRATE:
				hasShieldRate = true
			case SAA_TICK:
				hasTick = true
			case SAA_AREA:
				hasArea = true
			case SAA_DOTDAMAGE, SAA_MAXHPRATEDAMAGE, SAA_HPRATEDAMAGE, SAA_DOTWCRATE, SAA_DOTMARATE:
				hasDot = true
			case SAA_CONHEAL, SAA_HEALAMOUNT:
				hasHeal = true
			case SAA_SPEEDRATE, SAA_SPEEDDOWNRATE:
				hasSpeed = true
			}
		}

		switch {
		case hasHide:
			return ASE_Hide
		case hasPoly:
			return ASE_Polymorph
		case hasShieldRate && hasCount:
			return ASE_RestCountHPRate
		case hasCount:
			return ASE_RestCount
		case hasTick && hasArea:
			return ASE_EachTick
		case hasTick && hasHeal && !hasDot:
			return ASE_Recover
		case hasTick || hasDot:
			return ASE_Tick
		case hasSpeed && sub.Type == 20:
			return ASE_ReinforcedMove
		}
	}

	return ASE_Normal
}

// HasPartyAura indica si el AbStateDef declara al menos un PartyState1..5 válido
// (excluye "", "-" y "0", usado en 7 AbStates de bosses como StaMobAPU01 / StaBH_Helga*).
func (d *AbStateDef) HasPartyAura() bool {
	if d == nil {
		return false
	}
	for _, ps := range d.PartyStates {
		if ps != "" && ps != "-" && ps != "0" {
			return true
		}
	}
	return false
}

// AbnormalStateElementLifecycle define los eventos de ciclo de vida de cada uno de los 12
// AbnormalStateElement* oficiales de re/XelZone.exe.
type AbnormalStateElementLifecycle struct {
	Kind AbnormalStateElementKind
}

// OnSet inicializa el estado al aplicarse sobre el objetivo.
func (l AbnormalStateElementLifecycle) OnSet(st *ActiveAbState, targetMaxHP int) {
	if st == nil {
		return
	}
	st.ElementKind = l.Kind
	switch l.Kind {
	case ASE_Hide:
		st.IsHide = true
	case ASE_RestCount:
		if st.RestCount <= 0 && st.ShieldHits > 0 {
			st.RestCount = st.ShieldHits
		}
	case ASE_RestCountHPRate:
		if st.RestCount <= 0 {
			st.RestCount = 1
		}
		if st.ShieldHP <= 0 && targetMaxHP > 0 {
			for _, a := range st.Actions {
				if a.Index == SAA_SHIELDRATE && a.Arg > 0 {
					st.ShieldHP = (targetMaxHP * a.Arg) / 1000
					break
				}
			}
		}
	case ASE_Recover, ASE_Tick, ASE_EachTick:
		if st.DotInterval <= 0 {
			st.DotInterval = 2 * time.Second
		}
	}
}

// OnHitReceived procesa el impacto recibido sobre un estado con ciclo de vida reactivo
// (Hide, RestCount, RestCountHPRate). Retorna true si el estado debe expirar/removerse.
func (l AbnormalStateElementLifecycle) OnHitReceived(st *ActiveAbState) (shouldRemove bool) {
	if st == nil {
		return false
	}
	switch l.Kind {
	case ASE_Hide:
		// Recibir daño rompe el sigilo inmediatamente
		return true
	case ASE_RestCount, ASE_RestCountHPRate:
		if st.RestCount > 0 {
			st.RestCount--
			if st.RestCount == 0 {
				return true
			}
		}
	}
	return false
}

// IsPeriodic indica si el ciclo de vida requiere ticks periódicos (Tick, EachTick, Recover, Party, GldAca, WedCpl).
func (l AbnormalStateElementLifecycle) IsPeriodic() bool {
	switch l.Kind {
	case ASE_Tick, ASE_EachTick, ASE_Recover, ASE_Party, ASE_GldAca, ASE_WedCpl:
		return true
	default:
		return false
	}
}

// EvaluateAbStatePriority porta 1:1 SubAbstatePriority::PriorityBase::bp_AbStateChange (re/XelZone.exe @ 0x00591CE0).
// Compara los 4 pares (ActionIndex, ActionArg) del estado existente vs el estado entrante y devuelve:
//   - SAP_NORELATION (0): algún ActionIndex difiere -> coexisten.
//   - SAP_SUBSCRIPT  (1): el entrante es superior (o igual con al menos un Arg > 0) -> reemplaza al existente.
//   - SAP_VANISH     (2): el existente es superior (o todos iguales con Arg <= 0) -> descarta el entrante.
func EvaluateAbStatePriority(existing, incoming [4]SubAbStateAction) int {
	hasPositiveEqual := false
	for i := 0; i < 4; i++ {
		if existing[i].Index != incoming[i].Index {
			return SAP_NORELATION
		}
		if existing[i].Arg < incoming[i].Arg {
			return SAP_SUBSCRIPT
		}
		if existing[i].Arg > incoming[i].Arg {
			return SAP_VANISH
		}
		if existing[i].Arg > 0 {
			hasPositiveEqual = true
		}
	}
	if hasPositiveEqual {
		return SAP_SUBSCRIPT
	}
	return SAP_VANISH
}

// AbStateSetDecision resume el resultado de AbstateListInObject::asl_AbstateSet (re/XelZone.exe @ 0x0040D020).
type AbStateSetDecision struct {
	Result           int      // SAP_NORELATION / SAP_SUBSCRIPT / SAP_VANISH
	ResolvedStrength int      // Fuerza final tras Duplicate stacking (0x0040A3D6..0x0040A425)
	ReplaceIDs       []uint16 // IDs de estados existentes más débiles a remover antes de aplicar el nuevo
}

// CheckAndResolveAbStateSet porta 1:1 AbstateListInObject::asl_AbstateSet (0x0040D020) y AbstateElement::ae_Set (0x0040A340):
//   - Valida Strength en [1..39].
//   - Si el mismo AbStateID ya está activo, aplica Duplicate stacking y rechaza si existing.Level > resolvedStrength.
//   - Si el AbStateID es nuevo y SubAbState.Type != 0x26 (38), busca estados activos con igual (Type, SubType)
//     y decide con bp_AbStateChange (0x00591CE0) si coexisten, reemplazan o se descartan.
//   - También respeta MainStateInx + StateGrade de AbState.shn.
func CheckAndResolveAbStateSet(
	existingStates map[uint16]*ActiveAbState,
	cat *SkillCatalog,
	abDef *AbStateDef,
	sub *SubAbStateDef,
	incomingStrength int,
) AbStateSetDecision {
	if incomingStrength <= 0 {
		incomingStrength = 1
	}
	if incomingStrength > 39 {
		return AbStateSetDecision{Result: SAP_VANISH, ResolvedStrength: incomingStrength}
	}
	if abDef == nil {
		return AbStateSetDecision{Result: SAP_SUBSCRIPT, ResolvedStrength: incomingStrength}
	}

	// 1. Caso: el mismo AbStateID ya está activo en el objeto (0x0040D0FA -> 0x0040A340)
	if existing := existingStates[abDef.ID]; existing != nil {
		resolvedStr := incomingStrength
		// 0x0040A3D6..0x0040A415: AbState.Duplicate (stacking de fuerza)
		if abDef.Duplicate > 0 {
			nextStr := existing.Level + 1
			if resolvedStr < nextStr {
				resolvedStr = nextStr
			}
			if resolvedStr > int(abDef.Duplicate) {
				resolvedStr = int(abDef.Duplicate)
			}
		}
		// 0x0040A431..0x0040A437: si existingStrength > newStrength -> rechazar (SAP_VANISH)
		if existing.Level > resolvedStr {
			return AbStateSetDecision{Result: SAP_VANISH, ResolvedStrength: resolvedStr}
		}
		return AbStateSetDecision{
			Result:           SAP_SUBSCRIPT,
			ResolvedStrength: resolvedStr,
		}
	}

	// 2. Caso: AbStateID aún no está activo -> comparar prioridades contra activos (0x0040D109..0x0040D24C)
	decision := AbStateSetDecision{
		Result:           SAP_NORELATION,
		ResolvedStrength: incomingStrength,
	}

	if sub != nil && sub.Type != 0x26 { // 0x26 = 38 saltea el loop de prioridad en 0x0040D117
		inType := uint16(sub.Type)
		inSubType := uint16(sub.SubType)
		for exID, ex := range existingStates {
			if ex == nil {
				continue
			}
			if ex.StateType == inType && ex.SubType == inSubType {
				res := EvaluateAbStatePriority(ex.Actions, sub.Actions)
				switch res {
				case SAP_VANISH:
					return AbStateSetDecision{Result: SAP_VANISH, ResolvedStrength: incomingStrength}
				case SAP_SUBSCRIPT:
					decision.Result = SAP_SUBSCRIPT
					decision.ReplaceIDs = append(decision.ReplaceIDs, exID)
				}
			}
		}
	}

	// 3. Verificación por MainStateInx + StateGrade (AbState.shn)
	if abDef.MainStateInx != "" && abDef.MainStateInx != "-" && cat != nil {
		for exID, ex := range existingStates {
			if ex == nil || exID == abDef.ID {
				continue
			}
			exDef := cat.LookupAbStateByIndex(exID)
			if exDef == nil {
				continue
			}
			if strings.EqualFold(exDef.MainStateInx, abDef.MainStateInx) {
				if exDef.StateGrade > abDef.StateGrade {
					return AbStateSetDecision{Result: SAP_VANISH, ResolvedStrength: incomingStrength}
				}
				if exDef.StateGrade <= abDef.StateGrade {
					alreadyMarked := false
					for _, rid := range decision.ReplaceIDs {
						if rid == exID {
							alreadyMarked = true
							break
						}
					}
					if !alreadyMarked {
						decision.ReplaceIDs = append(decision.ReplaceIDs, exID)
					}
					decision.Result = SAP_SUBSCRIPT
				}
			}
		}
	}

	return decision
}

// ComputeOfficialAbStateDuration calcula la duración final de un AbState aplicando:
//   - Base KeepTime de SubAbState.shn
//   - KeepTimeRatio / KeepTimePower de AbState.shn (si aplica)
//   - EmpowerKeepTimeBonus (track 2)
//   - PassiveStats.KeepTimeBuffUPRate (permille, solo buffs)
func ComputeOfficialAbStateDuration(
	baseDur time.Duration,
	abDef *AbStateDef,
	empowerKeepMs int,
	keepTimeBuffUpRate int,
	isBuff bool,
) time.Duration {
	dur := baseDur
	if abDef != nil && abDef.KeepTimeRatio > 0 && abDef.KeepTimeRatio != 1000 {
		dur = time.Duration((int64(dur) * int64(abDef.KeepTimeRatio)) / 1000)
	}
	if empowerKeepMs > 0 {
		if abDef == nil || abDef.KeepTimePower != 0 || empowerKeepMs > 0 {
			dur += time.Duration(empowerKeepMs) * time.Millisecond
		}
	}
	if isBuff && keepTimeBuffUpRate > 0 {
		// KeepTimePower == 1 en AbState.shn habilita escalado adicional por pasiva/poder (o buff normal)
		dur += time.Duration((int64(dur) * int64(keepTimeBuffUpRate)) / 1000)
	}
	if dur <= 0 {
		dur = 10 * time.Second
	}
	return dur
}

// CheckPlayerAbStateResist evalúa las resistencias del jugador en so_AbnormalState_Set (0x004161C0)
// según DispelAttr (Poison, Disease, Curse) y SubDispelAttr (GTIResist, MoveSpeed).
// Si rng es nil, usa rand.Intn. Retorna true si el estado fue resistido.
func CheckPlayerAbStateResist(p *ZonePlayer, abDef *AbStateDef, rng func(int) int) bool {
	if p == nil || abDef == nil {
		return false
	}
	// Los buffs nunca son resistidos
	if abDef.DispelIndex == DA_NONE || abDef.DispelIndex == DA_GOOD || abDef.DispelIndex == DA_CHARGED {
		return false
	}
	if rng == nil {
		rng = rand.Intn
	}

	resistPermille := 0
	switch abDef.DispelIndex {
	case DA_POISON:
		resistPermille += p.AbResistPoison
	case DA_DISEASE:
		resistPermille += p.AbResistDisease
	case DA_CURSE:
		resistPermille += p.AbResistCurse
	}

	switch abDef.SubDispelIndex {
	case SDA_GTIRESIST:
		resistPermille += p.AbResistGTI
	case SDA_MOVESPEED:
		resistPermille += p.AbResistSpeed
	}

	if resistPermille <= 0 {
		return false
	}
	if resistPermille >= 1000 {
		return true
	}
	return rng(1000) < resistPermille
}

// GetGroupAbStates retorna las entradas oficiales de GroupAbState.shn para un GroupAbStateIDX.
func (c *SkillCatalog) GetGroupAbStates(groupIDX string) []GroupAbStateEntry {
	if c == nil || groupIDX == "" || groupIDX == "-" {
		return nil
	}
	return c.GroupAbStates[strings.ToLower(strings.TrimSpace(groupIDX))]
}

// IsAbStateInGroup indica si un AbState (y opcionalmente su fuerza) pertenece a un GroupAbStateIDX de GroupAbState.shn.
func (c *SkillCatalog) IsAbStateInGroup(groupIDX, abStateInx string, strength int) bool {
	entries := c.GetGroupAbStates(groupIDX)
	for _, e := range entries {
		if strings.EqualFold(e.AbStateIDX, abStateInx) {
			if e.Strength == 0 || strength <= 0 || strength >= int(e.Strength) {
				return true
			}
		}
	}
	return false
}

// HasGroupAbState verifica si el mapa de estados activos contiene algún estado miembro del grupo GroupAbStateIDX.
func HasGroupAbState(states map[uint16]*ActiveAbState, cat *SkillCatalog, groupIDX string) (bool, int) {
	if len(states) == 0 || cat == nil {
		return false, 0
	}
	entries := cat.GetGroupAbStates(groupIDX)
	if len(entries) == 0 {
		return false, 0
	}
	for _, e := range entries {
		for _, st := range states {
			if st == nil {
				continue
			}
			if strings.EqualFold(st.Name, e.AbStateIDX) {
				if e.Strength == 0 || st.Level >= int(e.Strength) {
					return true, st.Level
				}
			}
		}
	}
	return false, 0
}

// LookupActionEffectAbStates retorna las entradas de ActionEffectAbState.shn para un ItemActionID.
func (c *SkillCatalog) LookupActionEffectAbStates(itemActionID uint16) []ActionEffectAbStateEntry {
	if c == nil || len(c.ActionEffectAbStates) == 0 {
		return nil
	}
	var out []ActionEffectAbStateEntry
	for _, list := range c.ActionEffectAbStates {
		for _, e := range list {
			if e.ItemActionID == itemActionID {
				out = append(out, e)
			}
		}
	}
	return out
}

// ApplyActionEffectAbStates aplica los AbStates configurados en ActionEffectAbState.shn
// cuando un jugador dispara un ItemActionID. Retorna cuántos estados se aplicaron.
func (h *Handler) ApplyActionEffectAbStates(p *ZonePlayer, itemActionID uint16) int {
	if h == nil || p == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return 0
	}
	entries := h.dataStore.SkillCatalog.LookupActionEffectAbStates(itemActionID)
	if len(entries) == 0 {
		return 0
	}
	applied := 0
	for _, e := range entries {
		if e.InxName == "" || e.InxName == "-" {
			continue
		}
		str := e.Strength
		if str <= 0 {
			str = 1
		}
		if abID, dur, def, sub, ok := h.resolveAbStateInfo(e.InxName, str); ok {
			isBuff := IsAbStateDefBuff(def)
			if h.applyOneAbStateToPlayerWithContext(p, p, abID, e.InxName, str, dur, isBuff, def, sub, EF_JUSTENCHANTITEMUSE, 0) {
				applied++
			}
		}
	}
	return applied
}
