package zone

import (
	"strings"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// IsToggleSkill consulta ToggleSkill.shn (6 filas: BurnPain01..06) y retorna su definición.
func (h *Handler) IsToggleSkill(skill *SkillDef) (*ToggleSkillDef, bool) {
	if h == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil || skill == nil {
		return nil, false
	}
	td, ok := h.dataStore.SkillCatalog.ToggleSkillsByInx[strings.ToLower(skill.InxName)]
	return td, ok && td != nil
}

// isToggleSkillOn replica CharaterSkillList::csl_Toggle_CheckOnOff (re/XelZone.exe @ 0x00445710).
func isToggleSkillOn(player *ZonePlayer, skillID uint16) bool {
	if player == nil || player.ToggleSkills == nil {
		return false
	}
	return player.ToggleSkills[skillID]
}

// setToggleSkillFamilyState replica CharaterSkillList::csl_Toggle_SetOnOff (re/XelZone.exe @ 0x00448CE0):
// marca on/off para la skill y todos los pasos/grados hermanos del mismo nombre base en ToggleSkill.shn.
func (h *Handler) setToggleSkillFamilyState(player *ZonePlayer, skill *SkillDef, on bool) {
	if player == nil || skill == nil {
		return
	}
	if player.ToggleSkills == nil {
		player.ToggleSkills = make(map[uint16]bool)
	}
	if on {
		player.ToggleSkills[skill.ID] = true
	} else {
		delete(player.ToggleSkills, skill.ID)
	}
	if h == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return
	}
	// Sincronizar otros pasos de la misma familia (prev/next list en 0x00448D30..0x00448E0B)
	basePrefix := strings.TrimRight(strings.ToLower(skill.InxName), "0123456789")
	if basePrefix == "" {
		return
	}
	for inxKey := range h.dataStore.SkillCatalog.ToggleSkillsByInx {
		if strings.TrimRight(inxKey, "0123456789") != basePrefix {
			continue
		}
		if sib := h.dataStore.SkillCatalog.GetByInx(inxKey); sib != nil && sib.ID != skill.ID {
			if on {
				// Solo activar el paso solicitado; apagar pasos hermanos para evitar duplicados
				delete(player.ToggleSkills, sib.ID)
			} else {
				delete(player.ToggleSkills, sib.ID)
			}
		}
	}
}

// ToggleSkillOn replica ShinePlayer::so_ply_ToggleSkill_On (re/XelZone.exe @ 0x00579500):
// verifica que el jugador no tenga AbStates 0x123 ni 0x1F3, activa el flag en ToggleSkills,
// aplica los StaNameA..D de la skill y emite PROTO_NC_BAT_TOGGLESKILL_ON_CMD (0x245C, 2B).
func (h *Handler) ToggleSkillOn(player *ZonePlayer, skill *SkillDef, empKeep uint8) bool {
	if player == nil || skill == nil {
		return false
	}
	if player.HasAbState(0x123) || player.HasAbState(0x1F3) {
		return false
	}
	h.setToggleSkillFamilyState(player, skill, true)
	h.applySkillAbStatesToPlayerWithCaster(player, player, skill, empKeep)

	if player.Client != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_TOGGLESKILL_ON_CMD)
		pw.WriteUint16(skill.ID)
		_ = player.Client.SendPacket(pw)
	}
	return true
}

// ToggleSkillOff replica ShinePlayer::so_ply_ToggleSkill_Off (re/XelZone.exe @ 0x005795D0) +
// reset de los 4 StaNameA..D (csl_Toggle_CanUseSkill_WeaponType @ 0x0044900B..0x0044905A):
// apaga el flag en ToggleSkills, remueve los AbStates asociados y emite PROTO_NC_BAT_TOGGLESKILL_OFF_CMD (0x245D, 2B).
func (h *Handler) ToggleSkillOff(player *ZonePlayer, skill *SkillDef) bool {
	if player == nil || skill == nil {
		return false
	}
	h.setToggleSkillFamilyState(player, skill, false)
	h.resetToggleSkillAbStates(player, skill)

	if player.Client != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_TOGGLESKILL_OFF_CMD)
		pw.WriteUint16(skill.ID)
		_ = player.Client.SendPacket(pw)
	}
	return true
}

// resetToggleSkillAbStates remueve del jugador los hasta 4 AbStates (StaNameA..D) asociados a una toggle skill.
func (h *Handler) resetToggleSkillAbStates(player *ZonePlayer, skill *SkillDef) {
	if player == nil || skill == nil || h == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return
	}
	removedAny := false
	for _, entry := range skill.AbStates {
		if entry.Name == "" || entry.Name == "-" {
			continue
		}
		abDef := h.dataStore.SkillCatalog.LookupAbState(entry.Name)
		if abDef == nil || abDef.ID == 0 {
			continue
		}
		if !player.HasAbState(abDef.ID) {
			continue
		}
		player.RemoveAbState(abDef.ID)
		removedAny = true
		if player.Client != nil {
			inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
			inform.WriteUint32(uint32(abDef.ID))
			inform.WriteUint32(0)
			_ = player.Client.SendPacket(inform)
		}
		if player.CurrentMap != nil {
			resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			resetCmd.WriteUint16(player.MapObjectID)
			resetCmd.WriteUint32(uint32(abDef.ID))
			player.CurrentMap.Broadcast(resetCmd, 0)
		}
	}
	if removedAny {
		h.syncPlayerAbStateParams(player)
	}
}

// HandleToggleSkillCast alterna ON/OFF cuando el jugador castea una skill presente en ToggleSkill.shn.
// Retorna true si la skill era una ToggleSkill y ya fue manejada completamente.
func (h *Handler) HandleToggleSkillCast(player *ZonePlayer, skill *SkillDef, empKeep uint8) bool {
	if player == nil || skill == nil {
		return false
	}
	if _, isToggle := h.IsToggleSkill(skill); !isToggle {
		return false
	}
	if isToggleSkillOn(player, skill.ID) {
		h.ToggleSkillOff(player, skill)
		return true
	}
	h.ToggleSkillOn(player, skill, empKeep)
	return true
}

// ToggleSkillAllOff replica ShinePlayer::so_ply_ToggleSkill_AllOff (0x00579670) ->
// CharaterSkillList::csl_Toggle_AllOff (0x00448F30): apaga todas las toggle skills activas
// (ej. al morir el jugador o salir del mapa).
func (h *Handler) ToggleSkillAllOff(player *ZonePlayer) {
	if player == nil || len(player.ToggleSkills) == 0 {
		return
	}
	ids := make([]uint16, 0, len(player.ToggleSkills))
	for id, on := range player.ToggleSkills {
		if on {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		var sk *SkillDef
		if h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
			sk = h.dataStore.SkillCatalog.Get(id)
		}
		if sk != nil {
			h.ToggleSkillOff(player, sk)
		} else {
			delete(player.ToggleSkills, id)
			if player.Client != nil {
				pw := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_TOGGLESKILL_OFF_CMD)
				pw.WriteUint16(id)
				_ = player.Client.SendPacket(pw)
			}
		}
	}
}

// CheckToggleSkillsWeaponChange replica CharaterSkillList::csl_Toggle_CanUseSkill_WeaponType
// (re/XelZone.exe @ 0x00448FA0): al equipar/desequipar armas, apaga toda toggle skill cuya
// WeaponDemandType ya no sea satisfecha por el equipamiento actual.
func (h *Handler) CheckToggleSkillsWeaponChange(player *ZonePlayer) {
	if player == nil || len(player.ToggleSkills) == 0 || h == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return
	}
	ids := make([]uint16, 0, len(player.ToggleSkills))
	for id, on := range player.ToggleSkills {
		if on {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		sk := h.dataStore.SkillCatalog.Get(id)
		if sk == nil {
			continue
		}
		if !h.checkWeaponDemandType(player, sk.DemandType) {
			h.ToggleSkillOff(player, sk)
		}
	}
}

// TickToggleSkills1s evalúa en tick1s las condiciones de auto-apagado de ToggleSkill.shn
// (ToggleSkillEnum::TS_HPRATEOFF = 0: si CurHP*1000/MaxHP <= TS_Value -> apagar).
func (h *Handler) TickToggleSkills1s(player *ZonePlayer) {
	if player == nil || player.Char == nil || len(player.ToggleSkills) == 0 {
		return
	}
	if player.State == 3 || player.Char.CurHP <= 0 {
		h.ToggleSkillAllOff(player)
		return
	}
	if h == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return
	}
	ids := make([]uint16, 0, len(player.ToggleSkills))
	for id, on := range player.ToggleSkills {
		if on {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		sk := h.dataStore.SkillCatalog.Get(id)
		if sk == nil {
			continue
		}
		td, ok := h.IsToggleSkill(sk)
		if !ok || td == nil {
			continue
		}
		switch td.Condition {
		case TS_HPRATEOFF:
			if player.MaxHP > 0 {
				hpPermille := (player.Char.CurHP * 1000) / player.MaxHP
				if hpPermille <= int(td.Value) {
					h.ToggleSkillOff(player, sk)
				}
			}
		}
	}
}
