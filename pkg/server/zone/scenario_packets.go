package zone

import (
	"math"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// ============================================================================
// Dept 27: Emisores Oficiales NC_SCENARIO (0x6C01..0x6C1E)
// ============================================================================

func (m *ZoneMap) sendScenarioToTarget(handle uint32, pw *protocol.PacketWriter) {
	if m == nil || pw == nil {
		return
	}
	if handle != 0 {
		if p := m.GetPlayer(uint16(handle)); p != nil && p.Client != nil {
			_ = p.Client.SendPacket(pw)
			return
		}
	}
	for _, p := range m.GetPlayers() {
		if p.Client != nil {
			_ = p.Client.SendPacket(pw)
		}
	}
}

func (m *ZoneMap) SendScenarioRunEffect(handle uint32, effectName string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_RUNEFFECT_CMD)
	pw.WriteUint16(uint16(handle))
	writeFixedStr(pw, effectName, 32)
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioAnimation(handle uint32, animName string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_ANIMATION_CMD)
	pw.WriteUint16(uint16(handle))
	writeFixedStr(pw, animName, 32)
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioMessageNPC(npcHandle uint32, msg string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_MESSAGENPC_CMD)
	pw.WriteUint16(uint16(npcHandle))
	if len(msg) > 250 {
		msg = msg[:250]
	}
	pw.WriteByte(byte(len(msg)))
	pw.WriteBytes([]byte(msg))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioMessageNotice(msg string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_MESSAGENOTICE_CMD)
	if len(msg) > 250 {
		msg = msg[:250]
	}
	pw.WriteByte(byte(len(msg)))
	pw.WriteBytes([]byte(msg))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioAreaEntryReq(handle uint32, areaIndex string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_AREAENTRY_REQ)
	writeFixedStr(pw, areaIndex, 32) // Name8
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioAreaLeaveReq(handle uint32, areaIndex string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_AREALEAVE_REQ)
	writeFixedStr(pw, areaIndex, 32) // Name8
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioLight(r, g, b, intensity int) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_LIGHT_CMD)
	pw.WriteByte(byte(r))
	pw.WriteByte(byte(g))
	pw.WriteByte(byte(b))
	pw.WriteUint16(uint16(intensity))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioObjTypeChange(handle uint32, newType byte) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_OBJTYPECHANGE_CMD)
	pw.WriteUint16(uint16(handle))
	pw.WriteByte(newType)
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioChatWin(speaker, msg string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_CHATWIN_CMD)
	writeFixedStr(pw, speaker, 32)
	if len(msg) > 250 {
		msg = msg[:250]
	}
	pw.WriteByte(byte(len(msg)))
	pw.WriteBytes([]byte(msg))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioAnimate(handle uint32, animID int, forced bool) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_ANIMATE_CMD)
	pw.WriteUint16(uint16(handle))
	pw.WriteUint32(uint32(animID))
	if forced {
		pw.WriteByte(1)
	} else {
		pw.WriteByte(0)
	}
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioFog(fogType int, depth float64) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_FOG_CMD)
	pw.WriteUint32(uint32(fogType))
	pw.WriteUint32(math.Float32bits(float32(depth)))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioPlayerLikeMobAnimate(handle uint32, animID int) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_PLAYERLIKEMOB_ANIMATE_CMD)
	pw.WriteUint16(uint16(handle))
	pw.WriteUint32(uint32(animID))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioBriefEffect(effectName string, x, y float64) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_BRIEFEFFECT_CMD)
	writeFixedStr(pw, effectName, 32)
	pw.WriteUint32(uint32(int32(x)))
	pw.WriteUint32(uint32(int32(y)))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioNPCChat(npcHandle uint32, msg string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_NPCCHAT_CMD)
	pw.WriteUint16(uint16(npcHandle))
	if len(msg) > 250 {
		msg = msg[:250]
	}
	pw.WriteByte(byte(len(msg)))
	pw.WriteBytes([]byte(msg))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioMessage(msgType byte, msg string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_MESSAGE_CMD)
	pw.WriteByte(msgType)
	if len(msg) > 250 {
		msg = msg[:250]
	}
	pw.WriteByte(byte(len(msg)))
	pw.WriteBytes([]byte(msg))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioCameraMove(handle uint32, x, y, z float64) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_CAMERA_MOVE_CMD)
	pw.WriteUint32(math.Float32bits(float32(x)))
	pw.WriteUint32(math.Float32bits(float32(y)))
	pw.WriteUint32(math.Float32bits(float32(z)))
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioScriptMessage(handle uint32, smInx string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_SCRIPTMESSAGE_CMD)
	writeFixedStr(pw, smInx, 32) // SM_Inx en data/Client/ScriptMsg.shn
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioMapMark(handle uint32, groupID, x, y, keepSec int) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_MAPMARK_CMD)
	pw.WriteByte(1) // count=1 IconInfo (15B)
	pw.WriteUint16(uint16(groupID))
	pw.WriteUint32(uint32(x))
	pw.WriteUint32(uint32(y))
	pw.WriteUint32(uint32(keepSec))
	pw.WriteByte(1)
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioMapObjectControl(objName string, state int) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_MAP_OBJECT_CONTROL_CMD)
	writeFixedStr(pw, objName, 32)
	pw.WriteByte(byte(state))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioDialog(handle uint32, speaker, msg string) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_DIALOG_CMD)
	writeFixedStr(pw, speaker, 32)
	if len(msg) > 250 {
		msg = msg[:250]
	}
	pw.WriteByte(byte(len(msg)))
	pw.WriteBytes([]byte(msg))
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioTopView(handle uint32, enable bool) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_TOPVIEW_CMD)
	if enable {
		pw.WriteByte(1)
	} else {
		pw.WriteByte(0)
	}
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioSystemMessage(handle uint32, code uint16) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_SYSTEM_MESSAGE_CMD)
	pw.WriteUint16(code)
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioHideOtherPlayer(handle uint32, hide bool) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_HIDE_OTHER_PLAYER_CMD)
	if hide {
		pw.WriteByte(1)
	} else {
		pw.WriteByte(0)
	}
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioEffectTimer(effectID, sec int) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_EFFECT_TIMER_CMD)
	pw.WriteUint32(uint32(effectID))
	pw.WriteUint32(uint32(sec))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioDirectionalArrow(handle uint32, x, y int, show bool) {
	if !show {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_DEL_DIRECTIONAL_ARROW_CMD)
		m.sendScenarioToTarget(handle, pw)
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_DIRECTIONAL_ARROW_CMD)
	pw.WriteByte(1)
	pw.WriteUint32(uint32(x))
	pw.WriteUint32(uint32(y))
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioRankingList(handle uint32) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_RANKING_LIST_CMD)
	pw.WriteByte(0)
	m.sendScenarioToTarget(handle, pw)
}

func (m *ZoneMap) SendScenarioTimerStart(sec int) {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_TIMER_START_CMD)
	pw.WriteUint32(uint32(sec))
	m.sendScenarioToTarget(0, pw)
}

func (m *ZoneMap) SendScenarioTimerEnd() {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_TIMER_END_CMD)
	m.sendScenarioToTarget(0, pw)
}

// ============================================================================
// Implementación de lua.ScenarioExtendedBridge en ZoneWorldBridge
// ============================================================================

func (b *ZoneWorldBridge) targetMap(mapName string) *ZoneMap {
	if b.zMap == nil {
		return nil
	}
	if mapName == "" {
		return b.zMap
	}
	return b.zMap.resolveTargetMap(mapName)
}

func (b *ZoneWorldBridge) GetScriptString(tableName, key string) string {
	if b.zMap != nil && b.zMap.dataStore != nil && b.zMap.dataStore.Script != nil {
		if s, ok := b.zMap.dataStore.Script.Get(tableName, key); ok {
			return s
		}
	}
	return ""
}

func (b *ZoneWorldBridge) ScenarioLight(mapName string, r, g, bCol, intensity int) {
	if zm := b.targetMap(mapName); zm != nil {
		zm.SendScenarioLight(r, g, bCol, intensity)
	}
}

func (b *ZoneWorldBridge) ScenarioFog(mapName string, fogType int, depth float64) {
	if zm := b.targetMap(mapName); zm != nil {
		zm.SendScenarioFog(fogType, depth)
	}
}

func (b *ZoneWorldBridge) ScenarioCameraMove(handle uint32, camX, camY, camZ float64) {
	if b.zMap != nil {
		b.zMap.SendScenarioCameraMove(handle, camX, camY, camZ)
	}
}

func (b *ZoneWorldBridge) ScenarioNPCChat(handle uint32, msg string) {
	if b.zMap != nil {
		b.zMap.SendScenarioNPCChat(handle, msg)
	}
}

func (b *ZoneWorldBridge) ScenarioDialog(handle uint32, speaker, msg string) {
	if b.zMap != nil {
		b.zMap.SendScenarioDialog(handle, speaker, msg)
	}
}

func (b *ZoneWorldBridge) ScenarioHideOtherPlayer(handle uint32, hide bool) {
	if b.zMap != nil {
		b.zMap.SendScenarioHideOtherPlayer(handle, hide)
	}
}

func (b *ZoneWorldBridge) ScenarioTopView(handle uint32, enable bool) {
	if b.zMap != nil {
		b.zMap.SendScenarioTopView(handle, enable)
	}
}

func (b *ZoneWorldBridge) ScenarioDirectionalArrow(handle uint32, x, y int, show bool) {
	if b.zMap != nil {
		b.zMap.SendScenarioDirectionalArrow(handle, x, y, show)
	}
}

func (b *ZoneWorldBridge) ScenarioEffectTimer(mapName string, effectID, sec int) {
	if zm := b.targetMap(mapName); zm != nil {
		zm.SendScenarioEffectTimer(effectID, sec)
	}
}

func (b *ZoneWorldBridge) ScenarioBriefEffect(mapName, effectName string, x, y float64) {
	if zm := b.targetMap(mapName); zm != nil {
		zm.SendScenarioBriefEffect(effectName, x, y)
	}
}

func (b *ZoneWorldBridge) ScenarioMapMark(handle uint32, groupID, x, y, keepSec int) {
	if b.zMap != nil {
		b.zMap.SendScenarioMapMark(handle, groupID, x, y, keepSec)
	}
}

func (b *ZoneWorldBridge) ScenarioMapObjectControl(mapName, objName string, state int) {
	if zm := b.targetMap(mapName); zm != nil {
		zm.SendScenarioMapObjectControl(objName, state)
	}
}

func (b *ZoneWorldBridge) GetMobIDByInx(mobInx string) uint32 {
	if b.zMap != nil && b.zMap.dataStore != nil && b.zMap.dataStore.MobCatalog != nil {
		if tmpl := b.zMap.dataStore.MobCatalog.LookupTemplate(mobInx); tmpl != nil {
			return uint32(tmpl.ID)
		}
	}
	return 0
}

func (b *ZoneWorldBridge) GetNPCHandleByInx(mapName, mobInx string) uint32 {
	zm := b.targetMap(mapName)
	if zm == nil {
		return 0
	}
	zm.mu.RLock()
	defer zm.mu.RUnlock()
	for h, npc := range zm.npcs {
		if strings.EqualFold(npc.Name, mobInx) {
			return uint32(h)
		}
	}
	return 0
}

func (b *ZoneWorldBridge) GetItemIndexByInx(itemInx string) uint32 {
	if b.zMap != nil && b.zMap.dataStore != nil && b.zMap.dataStore.ItemStore != nil {
		if info, ok := b.zMap.dataStore.ItemStore.GetItemInfoByName(itemInx); ok && info != nil {
			return uint32(info.ID)
		}
	}
	return 0
}

func (b *ZoneWorldBridge) UseMoney(handle uint32, amount int64) bool {
	if b.zMap == nil || amount <= 0 {
		return false
	}
	p := b.zMap.GetPlayer(uint16(handle))
	if p == nil || p.Char == nil || p.Char.TCharacterState.Money < amount {
		return false
	}
	p.Char.TCharacterState.Money -= amount
	if b.zMap.handler != nil && b.zMap.handler.charRepo != nil {
		_ = b.zMap.handler.charRepo.UpdateCharacter(p.Char)
	}
	return true
}

func (b *ZoneWorldBridge) RevivalAll(mapName string) {
	zm := b.targetMap(mapName)
	if zm == nil {
		return
	}
	for _, p := range zm.GetPlayers() {
		if p.State == 3 && p.Char != nil {
			p.State = 1
			if p.MaxHP > 0 {
				p.Char.TCharacterState.HP = int(p.MaxHP)
			}
			if p.MaxSP > 0 {
				p.Char.TCharacterState.SP = int(p.MaxSP)
			}
		}
	}
}

func (b *ZoneWorldBridge) DePolymorph(handle uint32) {
	if b.zMap == nil {
		return
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil {
		p.AbPolymorphID = 0
	}
}

func (b *ZoneWorldBridge) ClassChangeOpen(handle uint32) {
	if b.zMap == nil {
		return
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Client != nil {
		_ = p.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CLASSCHANGE_CMD))
	}
}

func (b *ZoneWorldBridge) LevelUp(handle uint32) {
	if b.zMap == nil {
		return
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil && p.Char.Level < 150 {
		p.Char.Level++
		if b.zMap.handler != nil && b.zMap.handler.charRepo != nil {
			_ = b.zMap.handler.charRepo.UpdateCharacter(p.Char)
		}
	}
}

func (b *ZoneWorldBridge) FreeStatInit(handle uint32) {
	if b.zMap == nil {
		return
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
		p.Char.TCharacter.Strength = 0
		p.Char.TCharacter.Constitute = 0
		p.Char.TCharacter.Dexterity = 0
		p.Char.TCharacter.Intelligence = 0
		p.Char.TCharacter.MentalPower = 0
		if b.zMap.handler != nil && b.zMap.handler.charRepo != nil {
			_ = b.zMap.handler.charRepo.UpdateCharacter(p.Char)
		}
	}
}

func (b *ZoneWorldBridge) GetTargetHandle(handle uint32) uint32 {
	if b.zMap == nil {
		return 0
	}
	b.zMap.mu.RLock()
	mob := b.zMap.mobs[uint16(handle)]
	b.zMap.mu.RUnlock()
	if mob != nil {
		return uint32(mob.TargetHandle)
	}
	return 0
}

func (b *ZoneWorldBridge) ClearTarget(handle uint32) {
	if b.zMap == nil {
		return
	}
	b.zMap.mu.RLock()
	mob := b.zMap.mobs[uint16(handle)]
	b.zMap.mu.RUnlock()
	if mob != nil {
		mob.TargetHandle = 0
	}
}

func (b *ZoneWorldBridge) GetNearObjects(mapName string, x, y, radius float64, objType int) []uint32 {
	zm := b.targetMap(mapName)
	if zm == nil {
		return nil
	}
	r2 := radius * radius
	var res []uint32
	if objType == 0 || objType == 2 {
		for _, p := range zm.GetPlayers() {
			if p.Char == nil {
				continue
			}
			dx := float64(p.Char.XPos) - x
			dy := float64(p.Char.YPos) - y
			if dx*dx+dy*dy <= r2 {
				res = append(res, uint32(p.MapObjectID))
			}
		}
	}
	if objType == 0 || objType == 3 {
		zm.mu.RLock()
		for h, mob := range zm.mobs {
			if mob == nil || mob.IsDead {
				continue
			}
			mx, my := mob.GetPosition()
			dx := float64(mx) - x
			dy := float64(my) - y
			if dx*dx+dy*dy <= r2 {
				res = append(res, uint32(h))
			}
		}
		zm.mu.RUnlock()
	}
	return res
}

func (b *ZoneWorldBridge) CountAliveMobs(mapName, mobInx string) int {
	zm := b.targetMap(mapName)
	if zm == nil {
		return 0
	}
	zm.mu.RLock()
	defer zm.mu.RUnlock()
	cnt := 0
	for _, mob := range zm.mobs {
		if mob == nil || mob.IsDead {
			continue
		}
		if mobInx == "" || strings.EqualFold(mob.InxName, mobInx) {
			cnt++
		}
	}
	return cnt
}

func (b *ZoneWorldBridge) CompleteQuestScenario(handle uint32, scenarioID uint16) {
	if b.zMap == nil || b.zMap.handler == nil {
		return
	}
	p := b.zMap.GetPlayer(uint16(handle))
	if p == nil || p.Char == nil || b.zMap.handler.charRepo == nil {
		return
	}
	quests, _ := b.zMap.handler.charRepo.GetCharacterQuests(p.Char.ID)
	for _, q := range quests {
		if q.Status == 1 && (uint16(q.QuestNo) == scenarioID || scenarioID == 0) {
			buf := make([]byte, 30)
			copy(buf, q.Data)
			buf[qdataEndLocScen] |= 0x02
			_ = b.zMap.handler.charRepo.SetCharacterQuest(p.Char.ID, q.QuestNo, q.Status, buf)
		}
	}
}

func (b *ZoneWorldBridge) RemoveAbnormalStateByName(handle uint32, staName string) {
	if b.zMap == nil || b.zMap.dataStore == nil {
		return
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil {
		for idx, st := range p.ActiveStates {
			if st != nil && strings.EqualFold(st.Name, staName) {
				delete(p.ActiveStates, idx)
			}
		}
	}
}

func (b *ZoneWorldBridge) BanFromArea(mapName, areaName string) {
	zm := b.targetMap(mapName)
	if zm == nil || zm.handler == nil {
		return
	}
	for _, p := range zm.GetPlayers() {
		if p.Char != nil && zm.bridgeIsInAreaByMap(uint32(p.MapObjectID), zm.MapID, areaName) {
			zm.handler.WarpPlayer(p, "Rou", 5000, 5000, 0)
		}
	}
}
