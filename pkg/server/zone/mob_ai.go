package zone

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/misc"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/script/lua"
	glua "github.com/yuin/gopher-lua"
)

// ZoneWorldBridge implementa lua.WorldBridge conectando scripts Lua AIScript / MobBehaviorDescript
// directamente al estado vivo de un ZoneMap.
type ZoneWorldBridge struct {
	zMap *ZoneMap
}

func NewZoneWorldBridge(zMap *ZoneMap) *ZoneWorldBridge {
	return &ZoneWorldBridge{zMap: zMap}
}

func (b *ZoneWorldBridge) GetObjectHP(handle uint32) int32 {
	if b.zMap == nil {
		return 0
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
		return int32(p.Char.CurHP)
	}
	if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		mob.mu.RLock()
		defer mob.mu.RUnlock()
		return int32(mob.CurHP)
	}
	return 0
}

func (b *ZoneWorldBridge) SetObjectHP(handle uint32, hp int32) {
	if b.zMap == nil {
		return
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
		p.Char.CurHP = int(hp)
	}
	if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		mob.mu.Lock()
		mob.CurHP = int(hp)
		if mob.CurHP <= 0 {
			mob.CurHP = 0
			mob.IsDead = true
		}
		mob.mu.Unlock()
	}
}

func (b *ZoneWorldBridge) KillObject(handle uint32) {
	if b.zMap == nil {
		return
	}
	if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		mob.mu.Lock()
		mob.CurHP = 0
		alreadyDead := mob.IsDead
		mob.IsDead = true
		mob.mu.Unlock()
		if !alreadyDead {
			b.zMap.NotifyMonsterDeath(mob, nil)
		}
		return
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
		p.Char.CurHP = 0
		p.State = 3
		if p.OnDeath != nil {
			p.OnDeath(p)
		}
		emitReallyKill(b.zMap, p.MapObjectID, p.MapObjectID)
	}
}

func (b *ZoneWorldBridge) GetObjectType(handle uint32) int {
	if b.zMap == nil {
		return 0
	}
	if b.zMap.GetPlayer(uint16(handle)) != nil {
		return 2
	}
	if b.zMap.GetMonster(uint16(handle)) != nil {
		return 6
	}
	if b.zMap.GetPetByHandle(uint16(handle)) != nil {
		return 12 // ObjectType.Pet
	}
	return 0
}

func (b *ZoneWorldBridge) GetObjectCoord(handle uint32) (float64, float64, string, bool) {
	if b.zMap == nil {
		return 0, 0, "", false
	}
	if ent := b.zMap.GetEntity(uint16(handle)); ent != nil {
		x, y := ent.GetPosition()
		return float64(x), float64(y), b.zMap.MapID, true
	}
	return 0, 0, b.zMap.MapID, false
}

func (b *ZoneWorldBridge) GetMaster(handle uint32) uint32 {
	if b.zMap != nil {
		if pet := b.zMap.GetPetByHandle(uint16(handle)); pet != nil {
			return uint32(pet.MasterHandle)
		}
	}
	return 0
}
func (b *ZoneWorldBridge) GetAdminLevel(handle uint32) int {
	if b.zMap != nil {
		if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
			return int(p.Char.AdminLevel)
		}
	}
	return 0
}
func (b *ZoneWorldBridge) GetPlayerName(handle uint32) string {
	if b.zMap != nil {
		if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
			return p.Char.Name
		}
		if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
			return mob.Name
		}
	}
	return ""
}
func (b *ZoneWorldBridge) GetCharNo(handle uint32) int64 {
	if b.zMap != nil {
		if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
			return int64(p.Char.ID)
		}
	}
	return 0
}
func (b *ZoneWorldBridge) GetLevel(handle uint32) int {
	if b.zMap != nil {
		if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
			return int(p.Char.Level)
		}
		if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
			return int(mob.Level)
		}
	}
	return 1
}
func (b *ZoneWorldBridge) GetBaseClass(handle uint32) int {
	if b.zMap != nil {
		if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
			return int(p.Char.Job)
		}
	}
	return 1
}
func (b *ZoneWorldBridge) IsPlayerExist(handle uint32) bool {
	return b.zMap != nil && b.zMap.GetPlayer(uint16(handle)) != nil
}
func (b *ZoneWorldBridge) IsObjectDead(handle uint32) bool {
	if b.zMap == nil {
		return true
	}
	if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		mob.mu.RLock()
		defer mob.mu.RUnlock()
		return mob.IsDead
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
		return p.Char.CurHP <= 0 || p.State == 3
	}
	if pet := b.zMap.GetPetByHandle(uint16(handle)); pet != nil {
		return false
	}
	return true
}
func (b *ZoneWorldBridge) IsMovable(handle uint32) bool {
	return !b.IsObjectDead(handle)
}
func (b *ZoneWorldBridge) GetWhoKillMe(handle uint32) uint32 {
	if b.zMap != nil {
		if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
			mob.mu.RLock()
			defer mob.mu.RUnlock()
			return uint32(mob.LastAttacker)
		}
	}
	return 0
}

func (b *ZoneWorldBridge) MoveTo(handle uint32, x, y float64, speed float64) {
	if b.zMap == nil {
		return
	}
	if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		if !b.zMap.IsPositionWalkable(x, y) {
			return
		}
		spd := uint16(speed)
		if spd == 0 {
			spd = mob.WalkSpeed
		}
		b.zMap.moveMonsterStep(mob, int32(x), int32(y), spd, false)
	}
}

func (b *ZoneWorldBridge) MoveStop(handle uint32) {
	if b.zMap == nil {
		return
	}
	if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		mob.mu.Lock()
		mob.IsMoving = false
		mx, my := mob.X, mob.Y
		mob.mu.Unlock()
		stop := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONESTOP_CMD)
		stop.WriteUint16(mob.Handle)
		stop.WriteInt32(mx)
		stop.WriteInt32(my)
		b.zMap.grid.BroadcastAOI(stop, int(mx), int(my), 0)
	}
}

func (b *ZoneWorldBridge) CastTeleport(handle uint32, mapName string, x, y float64) {
	if b.zMap != nil {
		b.zMap.bridgeCastTeleport(handle, mapName, x, y)
	}
}
func (b *ZoneWorldBridge) CameraMove(handle uint32, cameraID int) {
	if b.zMap != nil {
		b.zMap.SendScenarioCameraMove(handle, float64(cameraID), 0, 0)
	}
}
func (b *ZoneWorldBridge) Animate(handle uint32, animID int, forced bool) {
	if b.zMap != nil {
		b.zMap.SendScenarioAnimate(handle, animID, forced)
	}
}
func (b *ZoneWorldBridge) Emotion(handle uint32, emotionID int) {
	if b.zMap != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEEMOTICON_CMD)
		pw.WriteUint16(uint16(handle))
		pw.WriteByte(byte(emotionID))
		b.zMap.Broadcast(pw, 0)
	}
}
func (b *ZoneWorldBridge) PlaySound(soundID int, x, y float64) {}
func (b *ZoneWorldBridge) ObjectEffect(handle uint32, effectID int) {
	if b.zMap == nil || effectID <= 0 {
		return
	}
	x, y, _, ok := b.GetObjectCoord(handle)
	if !ok {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_OBJECT_EFFECT_CMD)
	pw.WriteUint16(uint16(handle))
	pw.WriteUint32(uint32(effectID))
	if b.zMap.grid != nil {
		b.zMap.grid.BroadcastAOI(pw, int(x), int(y), 0)
	} else {
		b.zMap.Broadcast(pw, 0)
	}
}

func (b *ZoneWorldBridge) MobRegenXY(mobID uint32, mapName string, x, y float64, layer int) uint32 {
	if b.zMap == nil {
		return 0
	}
	b.zMap.mu.RLock()
	cat := b.zMap.mobCatalog
	b.zMap.mu.RUnlock()
	if cat == nil {
		return 0
	}
	tmpl := cat.ByID[uint16(mobID)]
	if tmpl == nil {
		return 0
	}
	mob := b.zMap.SpawnMobFromTemplate(tmpl, int32(x), int32(y), 0, "", tmpl.RegenIntervalSec, true)
	if mob != nil {
		if layer > 0 {
			mob.mu.Lock()
			mob.LayerMain = uint32(layer)
			mob.mu.Unlock()
		}
		return uint32(mob.Handle)
	}
	return 0
}

func (b *ZoneWorldBridge) MobRegenCircle(mobID uint32, mapName string, cx, cy float64, radius float64) uint32 {
	angle := rand.Float64() * 2 * math.Pi
	dist := rand.Float64() * radius
	return b.MobRegenXY(mobID, mapName, cx+math.Cos(angle)*dist, cy+math.Sin(angle)*dist, 0)
}

func (b *ZoneWorldBridge) MobRegenRectangle(mobID uint32, mapName string, x1, y1, x2, y2 float64) uint32 {
	rx := x1
	if x2 > x1 {
		rx = x1 + rand.Float64()*(x2-x1)
	}
	ry := y1
	if y2 > y1 {
		ry = y1 + rand.Float64()*(y2-y1)
	}
	return b.MobRegenXY(mobID, mapName, rx, ry, 0)
}

func (b *ZoneWorldBridge) NPCRegen(npcID uint32, mapName string, x, y float64) uint32 {
	if b.zMap != nil {
		return b.zMap.bridgeNPCRegen(npcID, mapName, x, y)
	}
	return 0
}
func (b *ZoneWorldBridge) NPCVanish(handle uint32) {
	if b.zMap != nil {
		b.zMap.bridgeNPCVanish(handle)
	}
}
func (b *ZoneWorldBridge) GroupRegen(groupID uint32, mapName string) int {
	if b.zMap != nil {
		return b.zMap.bridgeGroupRegen(groupID, mapName)
	}
	return 0
}

func (b *ZoneWorldBridge) AggroSet(mobHandle, targetHandle uint32, amount int) {
	if b.zMap == nil {
		return
	}
	if mob := b.zMap.GetMonster(uint16(mobHandle)); mob != nil {
		mob.AddAggro(uint16(targetHandle), amount)
	}
}

func (b *ZoneWorldBridge) AggroReset(mobHandle uint32) {
	if b.zMap == nil {
		return
	}
	if mob := b.zMap.GetMonster(uint16(mobHandle)); mob != nil {
		mob.ResetAggro()
	}
}

func (b *ZoneWorldBridge) DoorAction(doorName string, action int) bool {
	if b.zMap != nil {
		return b.zMap.SetDoorAction(0, doorName, DoorAction(action))
	}
	return false
}
func (b *ZoneWorldBridge) DoorBuild(doorName string) bool {
	if b.zMap != nil {
		d := b.zMap.BuildDoor(0, 0, 0, 0, doorName, 1000, DA_CLOSE)
		return d != nil
	}
	return false
}
func (b *ZoneWorldBridge) CloseAllDoors() {
	if b.zMap != nil && b.zMap.doors != nil {
		b.zMap.doors.CloseAllDoors()
	}
}
func (b *ZoneWorldBridge) GetCurMapIndex() int {
	if b.zMap != nil {
		return int(b.zMap.ID)
	}
	return 0
}
func (b *ZoneWorldBridge) GetMapName() string {
	if b.zMap != nil {
		return b.zMap.MapID
	}
	return ""
}
func (b *ZoneWorldBridge) IsInArea(areaName string, x, y float64) bool {
	if b.zMap != nil && b.zMap.dataStore != nil && b.zMap.dataStore.BlockInfo != nil {
		if aid := b.zMap.dataStore.BlockInfo.GetAID(b.zMap.MapID); aid != nil {
			return aid.Contains(areaName, x, y)
		}
	}
	return false
}
func (b *ZoneWorldBridge) IsInMap(handle uint32, mapName string) bool {
	if b.zMap == nil || !strings.EqualFold(b.zMap.MapID, mapName) {
		return false
	}
	return b.zMap.GetEntity(uint16(handle)) != nil
}
func (b *ZoneWorldBridge) SetAbstate(handle uint32, stateID uint16, strength uint16, durationSec uint32) {
	if b.zMap == nil {
		return
	}
	st := &ActiveAbState{ID: stateID, Level: int(strength), ExpiresAt: time.Now().Add(time.Duration(durationSec) * time.Second)}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil {
		p.AddAbState(st)
	} else if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		mob.AddAbState(st)
	}
}
func (b *ZoneWorldBridge) ResetAbstate(handle uint32, stateID uint16) {
	if b.zMap == nil {
		return
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil {
		p.RemoveAbState(stateID)
	} else if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		mob.RemoveAbState(stateID)
	}
}
func (b *ZoneWorldBridge) GetAbstate(handle uint32, stateID uint16) (int, bool) {
	if b.zMap == nil {
		return 0, false
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil {
		if st := p.GetAbState(stateID); st != nil {
			return st.Level, true
		}
	} else if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		if st := mob.GetAbState(stateID); st != nil {
			return st.Level, true
		}
	}
	return 0, false
}
func (b *ZoneWorldBridge) Heal(handle uint32, amount int32) {
	if b.zMap == nil || amount <= 0 {
		return
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
		p.Char.CurHP += int(amount)
		if p.Char.CurHP > p.MaxHP {
			p.Char.CurHP = p.MaxHP
		}
	} else if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		mob.mu.RLock()
		dmgMin := int(mob.DmgByHealMin)
		dmgMax := int(mob.DmgByHealMax)
		mob.mu.RUnlock()
		if dmgMax > 0 {
			// MobInfoServer.DmgByHealMin..Max: no-muertos que reciben daño al ser curados
			if dmgMin > dmgMax {
				dmgMin = dmgMax
			}
			dmg := dmgMin
			if dmgMax > dmgMin {
				dmg += rand.Intn(dmgMax - dmgMin + 1)
			}
			if dmg > 0 {
				b.zMap.ApplyDamageToMonster(mob, nil, dmg)
			}
			return
		}
		mob.mu.Lock()
		mob.CurHP += int(amount)
		if mob.CurHP > mob.MaxHP {
			mob.CurHP = mob.MaxHP
		}
		mob.mu.Unlock()
	}
}
func (b *ZoneWorldBridge) Damaged(handle uint32, attackerHandle uint32, damage int32) {
	if b.zMap == nil || damage <= 0 {
		return
	}
	if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		var attacker *ZonePlayer
		if attackerHandle != 0 {
			attacker = b.zMap.GetPlayer(uint16(attackerHandle))
		}
		b.zMap.ApplyDamageToMonster(mob, attacker, int(damage))
	} else if p := b.zMap.GetPlayer(uint16(handle)); p != nil {
		b.zMap.applyMonsterDamageToPlayer(nil, p, int(damage), false)
	}
}
func (b *ZoneWorldBridge) SkillBlast(handle uint32, skillID uint16, x, y float64) {}
func (b *ZoneWorldBridge) EndOfKingdomQuest(success bool) {
	if b.zMap != nil {
		b.zMap.bridgeEndOfKingdomQuest(success)
	}
}
func (b *ZoneWorldBridge) TimerStart(timerID int, seconds int) {
	if b.zMap != nil {
		b.zMap.mu.Lock()
		if b.zMap.aiTimersSec == nil {
			b.zMap.aiTimersSec = make(map[int]int64)
		}
		b.zMap.aiTimersSec[timerID] = time.Now().Unix() + int64(seconds)
		b.zMap.mu.Unlock()
	}
}
func (b *ZoneWorldBridge) TimerEnd(timerID int) {
	if b.zMap != nil {
		b.zMap.mu.Lock()
		delete(b.zMap.aiTimersSec, timerID)
		b.zMap.mu.Unlock()
	}
}
func (b *ZoneWorldBridge) ScoreBoard(recordType int, charNo int64, score int) {}
func (b *ZoneWorldBridge) SendRankingList()                                   {}
func (b *ZoneWorldBridge) Notice(msg string) {
	if b.zMap != nil {
		b.zMap.bridgeBroadcastNotice(msg)
	}
}
func (b *ZoneWorldBridge) NoticeString(msg string) {
	if b.zMap != nil {
		b.zMap.bridgeBroadcastNotice(msg)
	}
}
func (b *ZoneWorldBridge) ScriptMsg(handle uint32, msg string) {
	if b.zMap == nil || msg == "" || msg == "-" {
		return
	}
	if pet := b.zMap.GetPetByHandle(uint16(handle)); pet != nil {
		px, py := pet.GetPosition()
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SCRIPT_MSG_CMD)
		pw.WriteUint16(pet.Handle)
		pw.WriteString(msg, 32)
		pw.Fill(5, 0) // nlen[5] = 0 (sin contenido extra)
		if b.zMap.grid != nil {
			b.zMap.grid.BroadcastAOI(pw, px, py, 0)
		} else {
			b.zMap.Broadcast(pw, 0)
		}
		return
	}
	b.zMap.bridgeScriptMsg(handle, msg)
}
func (b *ZoneWorldBridge) SysMsg(handle uint32, code int) {
	if b.zMap != nil {
		b.zMap.bridgeSysMsg(handle, uint16(code))
	}
}
func (b *ZoneWorldBridge) SomebodyShout(handle uint32, msg string) {}
func (b *ZoneWorldBridge) SendGameLogDataType4(charNo int64, mapName string, x, y, z int, int1, int2, int3 int) {
	if b.zMap != nil && b.zMap.handler != nil && b.zMap.handler.gameLogDispatcher != nil {
		b.zMap.handler.gameLogDispatcher.EnqueueType4(1, int(charNo), mapName, x, y, z, int1, int2, int3)
	}
}
func (b *ZoneWorldBridge) SendGameLogDataType5(charNo int64, int1, int2 int) {
	if b.zMap != nil && b.zMap.handler != nil && b.zMap.handler.gameLogDispatcher != nil {
		b.zMap.handler.gameLogDispatcher.EnqueueType5(1, int(charNo), int1, int2)
	}
}
func (b *ZoneWorldBridge) PetGetMind(petHandle uint32) int {
	if b.zMap != nil {
		return b.zMap.bridgePetGetMind(petHandle)
	}
	return 50
}
func (b *ZoneWorldBridge) PetChangeMind(petHandle uint32, newMind int) {
	if b.zMap != nil {
		b.zMap.bridgePetChangeMind(petHandle, newMind)
	}
}
func (b *ZoneWorldBridge) PetUnsummon(petHandle uint32) {
	if b.zMap != nil {
		b.zMap.bridgePetUnsummon(petHandle)
	}
}
func (b *ZoneWorldBridge) PetGetActionRecord(petHandle uint32, action string) (string, string, string, string, bool) {
	if b.zMap != nil {
		return b.zMap.bridgePetGetActionRecord(petHandle, action)
	}
	return "Idle", "SM_PetIdle", "", "", true
}
func (b *ZoneWorldBridge) PetGetRunSpeed(petHandle uint32) int {
	if b.zMap != nil {
		if pet := b.zMap.GetPetByHandle(uint16(petHandle)); pet != nil {
			if b.zMap.dataStore != nil && b.zMap.dataStore.PupCatalog != nil {
				if def := b.zMap.dataStore.PupCatalog.MainByID[pet.PupID]; def != nil && def.PupSpeed > 0 {
					return int(def.PupSpeed)
				}
			}
			if pet.MoveSpeed > 0 {
				return int(pet.MoveSpeed)
			}
		}
	}
	return 130
}
func (b *ZoneWorldBridge) PetGetWalkSpeed(petHandle uint32) int {
	runSpd := b.PetGetRunSpeed(petHandle)
	walk := runSpd / 2
	if walk < 40 {
		walk = 40
	}
	return walk
}
func (b *ZoneWorldBridge) PetGetStress(petHandle uint32) int {
	if b.zMap != nil {
		return b.zMap.bridgePetGetStress(petHandle)
	}
	return 5
}
func (b *ZoneWorldBridge) PetIsMasterCalling(petHandle uint32) bool {
	if b.zMap != nil {
		if pet := b.zMap.GetPetByHandle(uint16(petHandle)); pet != nil {
			pet.mu.Lock()
			calling := pet.MasterCalling
			pet.MasterCalling = false
			pet.mu.Unlock()
			return calling
		}
	}
	return false
}
func (b *ZoneWorldBridge) PetSaveTendency(petHandle uint32) bool {
	if b.zMap != nil {
		return b.zMap.bridgePetSaveTendency(petHandle)
	}
	return true
}
func (b *ZoneWorldBridge) ServerMenu(playerHandle, npcHandle uint32, title string, options []lua.MenuOptionEntry) {
	if b.zMap != nil {
		b.zMap.bridgeServerMenu(playerHandle, npcHandle, title, options)
	}
}
func (b *ZoneWorldBridge) NPCMenuOpen(npcHandle, playerHandle uint32) {
	if b.zMap != nil {
		b.zMap.bridgeNPCMenuOpen(npcHandle, playerHandle)
	}
}
func (b *ZoneWorldBridge) resolveMap(mapName string) *ZoneMap {
	if b == nil || b.zMap == nil {
		return nil
	}
	if mapName == "" || strings.EqualFold(mapName, b.zMap.MapID) {
		return b.zMap
	}
	if b.zMap.handler != nil && b.zMap.handler.mapManager != nil {
		if target := b.zMap.handler.mapManager.GetMap(mapName); target != nil {
			return target
		}
	}
	return nil
}

func (b *ZoneWorldBridge) QuestResult(mapName, result string) {
	if zm := b.resolveMap(mapName); zm != nil {
		zm.bridgeQuestResult(mapName, result)
	}
}
func (b *ZoneWorldBridge) QuestResultIndividual(playerHandle uint32, result string) {
	if b.zMap != nil {
		b.zMap.bridgeQuestResultIndividual(playerHandle, result)
	}
}
func (b *ZoneWorldBridge) QuestMobKill(playerHandle uint32, questID uint16, mobID uint32, count int) {
	if b.zMap != nil {
		b.zMap.bridgeQuestMobKill(playerHandle, questID, mobID, count)
	}
}
func (b *ZoneWorldBridge) QuestMobKillAllInMap(mapName string, questID uint16, mobID uint32, maxCount int) {
	if b.zMap != nil {
		b.zMap.bridgeQuestMobKillAllInMap(mapName, questID, mobID, maxCount)
	}
}
func (b *ZoneWorldBridge) GetTutorialInfo(playerHandle uint32) int {
	if b.zMap != nil {
		return b.zMap.bridgeGetTutorialInfo(playerHandle)
	}
	return 0
}
func (b *ZoneWorldBridge) SaveTutorialInfo(playerHandle uint32, saveType, step int) {
	if b.zMap != nil {
		b.zMap.bridgeSaveTutorialInfo(playerHandle, saveType, step)
	}
}
func (b *ZoneWorldBridge) ProgressTutorial(playerHandle uint32, step int) {
	if b.zMap != nil {
		b.zMap.bridgeProgressTutorial(playerHandle, step)
		if p := b.zMap.GetPlayer(uint16(playerHandle)); p != nil {
			b.zMap.NotifyTutorialStep(p, step)
		}
	}
}
func (b *ZoneWorldBridge) ShowKQTimerWithLife(mapName string, seconds int) {
	if zm := b.resolveMap(mapName); zm != nil {
		zm.bridgeShowKQTimerWithLife(seconds)
	}
}
func (b *ZoneWorldBridge) ShowKQTimerWithLifeObj(playerHandle uint32, seconds int) {
	if b.zMap != nil {
		b.zMap.bridgeShowKQTimerWithLifeObj(playerHandle, seconds)
	}
}
func (b *ZoneWorldBridge) GetKQLimitSecond(mapName string) int {
	if sec, ok := b.GetKQLimitSecondExact(mapName); ok {
		return sec
	}
	return 0
}
func (b *ZoneWorldBridge) GetKQTeamType(handle uint32) int {
	return b.GetKQTeamTypeExact(handle)
}
func (b *ZoneWorldBridge) IsKQJoiner(handle uint32) bool {
	return b.IsKQJoinerExact(handle)
}
func (b *ZoneWorldBridge) KQRewardIndex(playerHandle uint32, rewardIndex string) {
	b.KQRewardIndexExact(playerHandle, rewardIndex)
}
func (b *ZoneWorldBridge) ScoreBoardAllInMap(mapName string, show bool, round, redWin, redScore, blueWin, blueScore int) {
	if zm := b.resolveMap(mapName); zm != nil {
		zm.bridgeScoreBoardAllInMap(show, round, redWin, redScore, blueWin, blueScore)
	}
}
func (b *ZoneWorldBridge) IndunRankResult(mapName string, args []int) {
	if zm := b.resolveMap(mapName); zm != nil {
		zm.bridgeIndunRankResult(args)
	}
}
func (b *ZoneWorldBridge) RewardAll(mapName, rewardType string) {
	_ = b.RewardKQMap(mapName, rewardType)
}
func (b *ZoneWorldBridge) RewardItem(playerHandle uint32, itemInx string, count int) {
	if b.zMap != nil {
		b.zMap.bridgeRewardItem(playerHandle, itemInx, count)
	}
}
func (b *ZoneWorldBridge) InvenItemDestroy(playerHandle uint32, itemInx string, count int) int {
	if b.zMap != nil {
		return b.zMap.bridgeInvenItemDestroy(playerHandle, itemInx, count)
	}
	return 0
}
func (b *ZoneWorldBridge) GetItemLot(playerHandle uint32, itemInx string) (int, bool) {
	if b.zMap != nil {
		return b.zMap.bridgeGetItemLot(playerHandle, itemInx)
	}
	return 0, false
}
func (b *ZoneWorldBridge) DropItem(itemInx string, mobHandle, playerHandle uint32, rate int) {
	if b.zMap != nil {
		b.zMap.bridgeDropItem(itemInx, mobHandle, playerHandle, rate)
	}
}
func (b *ZoneWorldBridge) SpawnNamedNPC(mapName, mobInx string, x, y float64, dir, scale int) uint32 {
	if b.zMap != nil {
		return b.zMap.bridgeSpawnNamedNPC(mobInx, x, y, dir)
	}
	return 0
}
func (b *ZoneWorldBridge) ScenarioSetTimeLimit(field string, seconds int) {
	if b.zMap != nil {
		b.zMap.mu.Lock()
		b.zMap.InstanceLimitSec = seconds
		b.zMap.mu.Unlock()
	}
}
func (b *ZoneWorldBridge) ScenarioSetInterrupt(field, eventName, callback string) {
	if b.zMap != nil {
		b.zMap.mu.Lock()
		if b.zMap.ScenarioInterrupts == nil {
			b.zMap.ScenarioInterrupts = make(map[string]string)
		}
		b.zMap.ScenarioInterrupts[eventName] = callback
		b.zMap.mu.Unlock()
	}
}
func (b *ZoneWorldBridge) ScenarioSetScriptFile(field, scriptName string) {}
func (b *ZoneWorldBridge) ScenarioSendChatWindow(field, speaker, dialogKey string) {
	if zm := b.targetMap(field); zm != nil {
		msg := dialogKey
		if zm.dataStore != nil && zm.dataStore.Script != nil {
			if s, ok := zm.dataStore.Script.Get("Scenario", dialogKey); ok && s != "" {
				msg = s
			} else if s, ok := zm.dataStore.Script.Get("Wedding", dialogKey); ok && s != "" {
				msg = s
			}
		}
		zm.SendScenarioChatWin(speaker, msg)
	}
}
func (b *ZoneWorldBridge) ScenarioEnd(field string) {
	if b.zMap != nil {
		b.zMap.bridgeScenarioEnd()
	}
}
func (b *ZoneWorldBridge) ScenarioFindPlayer(field, charName, mode string) uint32 {
	if b.zMap != nil {
		for _, p := range b.zMap.GetPlayers() {
			if p.Char != nil && strings.EqualFold(p.Char.Name, charName) {
				return uint32(p.MapObjectID)
			}
		}
	}
	return 0
}
func (b *ZoneWorldBridge) ScenarioCompleteWedding(groomHandle, brideHandle uint32) {
	if b.zMap != nil {
		b.zMap.bridgeCompleteWedding(groomHandle, brideHandle)
	}
}
func (b *ZoneWorldBridge) ScenarioApplyAbnormalState(handle uint32, staName string, level, durationMs int) {
	if b.zMap != nil {
		b.zMap.bridgeApplyAbstateByName(handle, staName, level, durationMs)
	}
}
func (b *ZoneWorldBridge) ScenarioSetNPCInteractHandler(npcHandle uint32, callback string) {
	if b.zMap != nil {
		b.zMap.mu.Lock()
		if b.zMap.NPCInteractCB == nil {
			b.zMap.NPCInteractCB = make(map[uint32]string)
		}
		b.zMap.NPCInteractCB[npcHandle] = callback
		b.zMap.mu.Unlock()
	}
}
func (b *ZoneWorldBridge) ScenarioRegisterCaptureFlag(field string, npcHandle uint32, redEffect, blueEffect string) {
	if b.zMap != nil {
		b.zMap.bridgeRegisterGTFlag(npcHandle, redEffect, blueEffect)
	}
}
func (b *ZoneWorldBridge) ScenarioRegisterGTPortal(field string, npcHandle, flagHandle uint32, redName, blueName string) {
	if b.zMap != nil {
		b.zMap.bridgeRegisterGTPortal(npcHandle, flagHandle)
	}
}
func (b *ZoneWorldBridge) ScenarioRegisterGuildGate(field string, npcHandle uint32, guildName string, flagHandle uint32, gateName string) {
	if b.zMap != nil {
		b.zMap.bridgeRegisterGTGate(npcHandle, guildName, flagHandle)
	}
}
func (b *ZoneWorldBridge) ScenarioBroadcastToField(field, msg string) {
	if b.zMap != nil {
		b.zMap.bridgeBroadcastNotice(msg)
	}
}
func (b *ZoneWorldBridge) ScenarioEvaluateMatchScore(field string) string {
	if b.zMap != nil {
		return b.zMap.bridgeEvaluateGTMatchScore()
	}
	return ""
}
func (b *ZoneWorldBridge) ScenarioRewardGuildTournament(field, winningGuild string) {
	if b.zMap != nil {
		b.zMap.bridgeRewardGuildTournament(winningGuild)
	}
}
func (b *ZoneWorldBridge) ScenarioWait(seconds int) {
	// No bloquea invocaciones síncronas dentro del GameLoop o tests unitarios
}

// ============================================================================
// Implementación LuaFieldRuntimeBridge (firmas oficiales Zone.exe)
// ============================================================================

func (b *ZoneWorldBridge) MobRegenXYByName(mapName, mobInx string, x, y float64, dir, layer int) uint32 {
	if b.zMap != nil {
		return b.zMap.bridgeMobRegenXYByName(mapName, mobInx, x, y, dir, layer)
	}
	return 0
}
func (b *ZoneWorldBridge) MobRegenCircleByName(mapName, mobInx string, x, y, radius float64) uint32 {
	if b.zMap != nil {
		angle := rand.Float64() * 2 * math.Pi
		dist := rand.Float64() * radius
		return b.zMap.bridgeMobRegenXYByName(mapName, mobInx, x+math.Cos(angle)*dist, y+math.Sin(angle)*dist, 0, 0)
	}
	return 0
}
func (b *ZoneWorldBridge) MobRegenRectByName(mapName, mobInx string, x1, y1, x2, y2 float64) uint32 {
	if b.zMap != nil {
		rx := x1
		if x2 > x1 {
			rx = x1 + rand.Float64()*(x2-x1)
		}
		ry := y1
		if y2 > y1 {
			ry = y1 + rand.Float64()*(y2-y1)
		}
		return b.zMap.bridgeMobRegenXYByName(mapName, mobInx, rx, ry, 0, 0)
	}
	return 0
}
func (b *ZoneWorldBridge) GroupRegenByName(mapName, groupInx string) int {
	if b.zMap != nil {
		return b.zMap.bridgeGroupRegenByName(mapName, groupInx, 0, 0, 0, 0)
	}
	return 0
}
func (b *ZoneWorldBridge) GroupRegenInstanceXY(mapName, groupInx string, x, y, radius float64, maxCount int) int {
	if b.zMap != nil {
		return b.zMap.bridgeGroupRegenByName(mapName, groupInx, x, y, radius, maxCount)
	}
	return 0
}
func (b *ZoneWorldBridge) NPCRegenByName(mapName, npcInx string, x, y float64, dir int) uint32 {
	if b.zMap != nil {
		return b.zMap.bridgeSpawnNamedNPC(npcInx, x, y, dir)
	}
	return 0
}
func (b *ZoneWorldBridge) MobSuicideByMap(mapName string, handle uint32) {
	if b.zMap != nil {
		b.zMap.bridgeMobSuicideByMap(mapName, handle)
	}
}
func (b *ZoneWorldBridge) VanishAll(mapName, mobInx string) {
	if b.zMap != nil {
		b.zMap.bridgeVanishAll(mapName, mobInx)
	}
}
func (b *ZoneWorldBridge) VanishReserv(mapName, mobInx string, seconds int) {
	if b.zMap != nil {
		b.zMap.mu.Lock()
		if b.zMap.VanishTimers == nil {
			b.zMap.VanishTimers = make(map[string]int64)
		}
		b.zMap.VanishTimers[mobInx] = time.Now().Unix() + int64(seconds)
		b.zMap.mu.Unlock()
	}
}
func (b *ZoneWorldBridge) VanishTimer(mapName string, seconds int) {
	if b.zMap != nil {
		b.zMap.mu.Lock()
		if b.zMap.VanishTimers == nil {
			b.zMap.VanishTimers = make(map[string]int64)
		}
		b.zMap.VanishTimers["*"] = time.Now().Unix() + int64(seconds)
		b.zMap.mu.Unlock()
	}
}
func (b *ZoneWorldBridge) SetDeadDelayTime(handle uint16, seconds int) bool {
	if b.zMap == nil {
		return false
	}
	b.zMap.mu.RLock()
	mob, ok := b.zMap.mobs[handle]
	b.zMap.mu.RUnlock()
	if !ok || mob == nil {
		return false
	}
	mob.mu.Lock()
	mob.DeadDelayTime = seconds
	mob.mu.Unlock()
	return true
}
func (b *ZoneWorldBridge) ObjectCount(mapName string, objType int) int {
	if b.zMap != nil {
		return b.zMap.bridgeObjectCount(mapName, objType)
	}
	return 0
}
func (b *ZoneWorldBridge) GetPlayerListInMap(mapName string) []uint32 {
	if b.zMap != nil {
		return b.zMap.bridgeGetPlayerList(mapName)
	}
	return nil
}
func (b *ZoneWorldBridge) LinkToAll(srcMap, destMap string, x, y float64) {
	if b.zMap != nil {
		b.zMap.bridgeLinkToAll(srcMap, destMap, x, y)
	}
}
func (b *ZoneWorldBridge) DoorBuildByField(fieldName, mobInx string, x, y float64, dir int, scale float64) uint32 {
	if b.zMap != nil {
		return b.zMap.bridgeDoorBuildByField(fieldName, mobInx, x, y, dir, scale)
	}
	return 0
}
func (b *ZoneWorldBridge) DoorActionByField(fieldOrHandle interface{}, blockName, action string) bool {
	if b.zMap != nil {
		return b.zMap.bridgeDoorActionByField(fieldOrHandle, blockName, action)
	}
	return false
}
func (b *ZoneWorldBridge) IsInAreaByMap(handle uint32, mapName, areaName string) bool {
	if b.zMap != nil {
		return b.zMap.bridgeIsInAreaByMap(handle, mapName, areaName)
	}
	return false
}
func (b *ZoneWorldBridge) SetAbstateByName(handle uint32, staName string, level, durationMs int) {
	if b.zMap != nil {
		b.zMap.bridgeApplyAbstateByName(handle, staName, level, durationMs)
	}
}
func (b *ZoneWorldBridge) SetAbstateInArea(mapName, staName string, level, durationMs int, areaName string, cx, cy, radius float64) {
	if b.zMap != nil {
		b.zMap.bridgeSetAbstateInArea(mapName, staName, level, durationMs, areaName, cx, cy, radius)
	}
}
func (b *ZoneWorldBridge) EndOfKingdomQuestMap(mapName string) bool {
	if zm := b.resolveMap(mapName); zm != nil {
		return zm.bridgeEndOfKingdomQuest(true) // exe: 0x005DF1F0
	}
	return false
}

// Implementación 1:1 de lua.LuaKQRuntimeBridge (Zone.exe Fase 27D).
var _ lua.LuaKQRuntimeBridge = (*ZoneWorldBridge)(nil)

func (b *ZoneWorldBridge) GetKQLimitSecondExact(mapName string) (int, bool) {
	if zm := b.resolveMap(mapName); zm != nil {
		return zm.bridgeGetKQLimitSecond() // exe: 0x005E5390
	}
	return 0, false
}

func (b *ZoneWorldBridge) ShowKQTimerWithLifeMap(mapName string, seconds int) bool {
	if zm := b.resolveMap(mapName); zm != nil {
		zm.bridgeShowKQTimerWithLife(seconds) // exe: 0x005E54F0 (0x0810)
		return true
	}
	return false
}

func (b *ZoneWorldBridge) ShowKQTimerWithLifeObjExact(playerHandle uint32, seconds int) bool {
	if b.zMap == nil {
		return false
	}
	return b.zMap.bridgeShowKQTimerWithLifeObj(playerHandle, seconds) // exe: 0x005E5690 (0x0810)
}

func (b *ZoneWorldBridge) VanishTimerMap(mapName string) bool {
	zm := b.resolveMap(mapName)
	if zm == nil {
		return false
	}
	// exe: 0x005E5840 (cVanishTimer -> PROTO_NC_MISC_RESTMINUTE_CMD 0x0810 con flag=1, sec=0)
	zm.bridgeShowKQTimerWithLife(0)
	return true
}

func (b *ZoneWorldBridge) GetKQTeamTypeExact(handle uint32) int {
	if b.zMap == nil || handle == 0 {
		return int(kqTeamMax) // exe: 0x005E823C (KQTT_MAX = 2)
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil {
		return int(p.KQTeam) // exe: 0x0055A830
	}
	if b.zMap.handler != nil {
		if p := b.zMap.handler.findPlayerByHandle(uint16(handle)); p != nil {
			return int(p.KQTeam)
		}
	}
	return int(kqTeamMax) // exe: 0x005E823C
}

func (b *ZoneWorldBridge) IsKQJoinerExact(handle uint32) bool {
	if b.zMap == nil || handle == 0 {
		return false // exe: 0x005E8387
	}
	p := b.zMap.GetPlayer(uint16(handle))
	if p == nil && b.zMap.handler != nil {
		p = b.zMap.handler.findPlayerByHandle(uint16(handle))
	}
	if p == nil || p.Char == nil {
		return false
	}
	// exe: 0x005E8371 (ShinePlayer::so_ply_IsKQJoiner @ 0x005615D0)
	if b.zMap.handler != nil {
		return b.zMap.handler.so_ply_IsKQJoiner(p)
	}
	return p.Char.KQHandle != 0 && p.Char.KQHandle != kqInvalidHandle
}

func (b *ZoneWorldBridge) KQRewardIndexExact(playerHandle uint32, rewardIndex string) {
	if b.zMap != nil {
		b.zMap.bridgeKQRewardIndex(playerHandle, rewardIndex) // exe: 0x005E4000 -> 0x0052EA80
	}
}

func (b *ZoneWorldBridge) RewardKQMap(mapName, rewardType string) bool {
	if zm := b.resolveMap(mapName); zm != nil {
		return zm.bridgeRewardAll(rewardType) // exe: 0x005DF060 -> 0x004288C0
	}
	return false
}

func (b *ZoneWorldBridge) SetTeamBattleMap(mapName string, enabled bool) {
	zm := b.resolveMap(mapName)
	if zm == nil {
		return
	}
	// exe: 0x005E83E0 (cSetTeamBattle): actualiza elem->Info.IsTeamPVP (+0x16C) y emite 0x1828 / 0x1829.
	if zm.handler != nil {
		kqHandle := zm.fm_GetKQhandle()
		if kqHandle != kqInvalidHandle {
			if elem, _, ok := zm.handler.kqState().container.kqc_SearchHandle(kqHandle); ok && elem != nil {
				if enabled {
					elem.Info.IsTeamPVP = 1 // exe: 0x005E855F
				} else {
					elem.Info.IsTeamPVP = 0 // exe: 0x005E855F
				}
			}
		}
	}
	op := protocol.PROTO_NC_MAP_KQTEAMBATTLEZONE_OFF_CMD // exe: 0x005E858C (0x1829)
	if enabled {
		op = protocol.PROTO_NC_MAP_KQTEAMBATTLEZONE_ON_CMD // exe: 0x005E858C (0x1828)
	}
	pw := protocol.NewPacketWriter(op)
	for _, p := range zm.GetPlayers() {
		if p != nil && p.Client != nil {
			_ = p.Client.SendPacket(pw)
		}
	}
}

func (b *ZoneWorldBridge) QuestResultMap(mapName, result string) bool {
	if zm := b.resolveMap(mapName); zm != nil {
		return zm.bridgeQuestResult(mapName, result) // exe: 0x005E30D0
	}
	return false
}

func (b *ZoneWorldBridge) QuestResultIndividualExact(playerHandle uint32, result string) bool {
	if b.zMap == nil {
		return false
	}
	return b.zMap.bridgeQuestResultIndividual(playerHandle, result) // exe: 0x005ECCA0
}

func (b *ZoneWorldBridge) ScoreInfoAllInMap(mapName string, scores []uint32) {
	zm := b.resolveMap(mapName)
	if zm == nil {
		return
	}
	// exe: 0x005E3970 (cScoreInfo_AllInMap -> PROTO_NC_KQ_SCORE_INFO_CMD 0x5836, 2 x uint32)
	var s0, s1 uint32
	if len(scores) > 0 {
		s0 = scores[0]
	}
	if len(scores) > 1 {
		s1 = scores[1]
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_KQ_SCORE_INFO_CMD)
	pw.WriteUint32(s0)
	pw.WriteUint32(s1)
	for _, p := range zm.GetPlayers() {
		if p != nil && p.Client != nil {
			_ = p.Client.SendPacket(pw)
		}
	}
}

func (b *ZoneWorldBridge) ScoreInfoObj(playerHandle uint32, scores []uint32) {
	if b.zMap == nil {
		return
	}
	p := b.zMap.GetPlayer(uint16(playerHandle))
	if p == nil && b.zMap.handler != nil {
		p = b.zMap.handler.findPlayerByHandle(uint16(playerHandle))
	}
	if p == nil || p.Client == nil {
		return
	}
	// exe: 0x005E3790 (cScoreInfo -> PROTO_NC_KQ_SCORE_INFO_CMD 0x5836, 2 x uint32)
	var s0, s1 uint32
	if len(scores) > 0 {
		s0 = scores[0]
	}
	if len(scores) > 1 {
		s1 = scores[1]
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_KQ_SCORE_INFO_CMD)
	pw.WriteUint32(s0)
	pw.WriteUint32(s1)
	_ = p.Client.SendPacket(pw)
}

func (b *ZoneWorldBridge) TimerMap(mapName string, seconds int) bool {
	zm := b.resolveMap(mapName)
	if zm == nil {
		return false
	}
	// exe: 0x005DD310 (cTimer -> PROTO_NC_SCENARIO_TIMER_CMD 0x6C16, uint16 sec)
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_TIMER_CMD)
	pw.WriteUint16(uint16(seconds))
	for _, p := range zm.GetPlayers() {
		if p != nil && p.Client != nil {
			_ = p.Client.SendPacket(pw)
		}
	}
	return true
}

func (b *ZoneWorldBridge) TimerObj(playerHandle uint32, seconds int) bool {
	if b.zMap == nil {
		return false
	}
	p := b.zMap.GetPlayer(uint16(playerHandle))
	if p == nil && b.zMap.handler != nil {
		p = b.zMap.handler.findPlayerByHandle(uint16(playerHandle))
	}
	if p == nil || p.Client == nil {
		return false
	}
	// exe: 0x005DD4B0 (cTimer_Obj -> PROTO_NC_SCENARIO_TIMER_CMD 0x6C16, uint16 sec)
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_SCENARIO_TIMER_CMD)
	pw.WriteUint16(uint16(seconds))
	_ = p.Client.SendPacket(pw)
	return true
}
func (b *ZoneWorldBridge) RegisterFieldScriptFunc(mapName, eventName, funcName string) bool {
	if b.zMap != nil {
		target := b.zMap.resolveTargetMap(mapName)
		if target == nil {
			target = b.zMap
		}
		return target.RegisterFieldScriptCallback(eventName, funcName)
	}
	return false
}
func (b *ZoneWorldBridge) RegisterAIScriptFunc(handle uint32, eventName, funcName string) bool {
	if b.zMap != nil && handle != 0 {
		b.zMap.mu.Lock()
		if b.zMap.AIScriptFuncs == nil {
			b.zMap.AIScriptFuncs = make(map[uint32]map[string]string)
		}
		if b.zMap.AIScriptFuncs[handle] == nil {
			b.zMap.AIScriptFuncs[handle] = make(map[string]string)
		}
		b.zMap.AIScriptFuncs[handle][eventName] = funcName
		b.zMap.mu.Unlock()
		if strings.EqualFold(eventName, "Entrance") || strings.EqualFold(eventName, "Routine") {
			if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
				mob.mu.Lock()
				mob.AIScriptFunc = funcName
				mob.mu.Unlock()
			}
		}
		return true
	}
	return false
}
func (b *ZoneWorldBridge) TimerStartMap(mapName string, timerID, seconds int) {
	b.TimerStart(timerID, seconds)
}
func (b *ZoneWorldBridge) TimerEndMap(mapName string, timerID int) {
	b.TimerEnd(timerID)
}
func (b *ZoneWorldBridge) SetFreeBattleMap(mapName string, enabled bool) {
	if b.zMap == nil {
		return
	}
	target := b.zMap.resolveTargetMap(mapName)
	if target != nil {
		target.SetFreePKActive(enabled)
	}
}
func (b *ZoneWorldBridge) SetCanUseReviveItemMap(mapName string, enabled bool) {
	if b.zMap == nil {
		return
	}
	target := b.zMap.resolveTargetMap(mapName)
	if target != nil {
		target.SetCanUseReviveItem(enabled)
	}
}
func (b *ZoneWorldBridge) MoveLayer(handle uint32, layer int) {
	if b.zMap == nil || handle == 0 {
		return
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil {
		p.LayerMain = uint32(layer)
		return
	}
	if mob := b.zMap.GetMonster(uint16(handle)); mob != nil {
		mob.mu.Lock()
		mob.LayerMain = uint32(layer)
		mob.mu.Unlock()
	}
}

func resolveZoneDataDir() string {
	for _, cand := range []string{"data", filepath.Join("..", "..", "..", "data"), filepath.Join("..", "..", "data")} {
		if fi, err := os.Stat(filepath.Join(cand, "MobBehaviorDescript")); err == nil && fi.IsDir() {
			return cand
		}
		if fi, err := os.Stat(filepath.Join(cand, "LuaScript")); err == nil && fi.IsDir() {
			return cand
		}
	}
	return "data"
}

var (
	aiScriptFuncDeclRe = regexp.MustCompile(`(?m)^\s*function\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	aiScriptIndexMu    sync.RWMutex
	aiScriptIndexByDir = make(map[string]map[string]string) // dataRoot -> (funcName / lowerFuncName -> scriptPath)
)

// getAIScriptFuncIndex escanea una sola vez data/LuaScript/AIScript/*.lua para indexar funcName -> scriptPath.
func getAIScriptFuncIndex(dataRoot string) map[string]string {
	absRoot, err := filepath.Abs(dataRoot)
	if err != nil {
		absRoot = dataRoot
	}
	aiScriptIndexMu.RLock()
	if idx, ok := aiScriptIndexByDir[absRoot]; ok {
		aiScriptIndexMu.RUnlock()
		return idx
	}
	aiScriptIndexMu.RUnlock()

	idx := make(map[string]string)
	if matches, err := filepath.Glob(filepath.Join(absRoot, "LuaScript", "AIScript", "*.lua")); err == nil {
		for _, p := range matches {
			src, rErr := os.ReadFile(p)
			if rErr != nil {
				continue
			}
			for _, sub := range aiScriptFuncDeclRe.FindAllSubmatch(src, -1) {
				if len(sub) >= 2 {
					fn := string(sub[1])
					idx[fn] = p
					idx[strings.ToLower(fn)] = p
				}
			}
		}
	}

	aiScriptIndexMu.Lock()
	aiScriptIndexByDir[absRoot] = idx
	aiScriptIndexMu.Unlock()
	return idx
}

func (m *ZoneMap) needsEagerLuaAI() bool {
	if m == nil {
		return false
	}
	dataRoot := resolveZoneDataDir()
	kqLua := filepath.Join(dataRoot, "MobBehaviorDescript", "KQ", m.MapID+".lua")
	if _, err := os.Stat(kqLua); err == nil {
		return true
	}
	for _, mob := range m.GetAllMonsters() {
		if mob == nil {
			continue
		}
		mob.mu.RLock()
		hasAI := mob.AIScriptFunc != ""
		mob.mu.RUnlock()
		if hasAI {
			return true
		}
	}
	return false
}

func (m *ZoneMap) loadAIScriptForFunc(eng *lua.Engine, dataRoot, funcName string) {
	if eng == nil || funcName == "" {
		return
	}
	if eng.GetGlobal(funcName).Type() == glua.LTFunction {
		return
	}
	idx := getAIScriptFuncIndex(dataRoot)
	scriptPath, ok := idx[funcName]
	if !ok {
		scriptPath, ok = idx[strings.ToLower(funcName)]
	}
	if !ok || scriptPath == "" {
		return
	}

	m.mu.Lock()
	if m.loadedAIScripts == nil {
		m.loadedAIScripts = make(map[string]bool)
	}
	if m.loadedAIScripts[scriptPath] {
		m.mu.Unlock()
		return
	}
	m.loadedAIScripts[scriptPath] = true
	m.mu.Unlock()

	_ = eng.DoFile(scriptPath)
}

// ensureMapLuaAI inicializa perezosamente la VM Lua del mapa si aún no existe y la retorna.
func (m *ZoneMap) ensureMapLuaAI() *lua.Engine {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	eng := m.luaEngine
	m.mu.RUnlock()
	if eng != nil {
		return eng
	}
	m.initMapLuaAI()
	m.mu.RLock()
	eng = m.luaEngine
	m.mu.RUnlock()
	return eng
}

// initMapLuaAI carga DefaultBehavior.lua, el script KQ del mapa y selectivamente solo los AIScript usados por mobs del mapa.
func (m *ZoneMap) initMapLuaAI() {
	m.mu.Lock()
	if m.luaEngine != nil {
		m.mu.Unlock()
		return
	}
	dataRoot := resolveZoneDataDir()
	bridge := NewZoneWorldBridge(m)
	eng, err := lua.NewEngine(lua.Config{
		BasePath: filepath.Join(dataRoot, "LuaScript"),
		Bridge:   bridge,
	})
	if err != nil {
		m.mu.Unlock()
		return
	}
	m.worldBridge = bridge
	m.luaEngine = eng
	m.mu.Unlock()

	defaultLua := filepath.Join(dataRoot, "MobBehaviorDescript", "DefaultBehavior.lua")
	if _, err := os.Stat(defaultLua); err == nil {
		_ = eng.DoFile(defaultLua)
	}
	kqLua := filepath.Join(dataRoot, "MobBehaviorDescript", "KQ", m.MapID+".lua")
	if _, err := os.Stat(kqLua); err == nil {
		_ = eng.DoFile(kqLua)
	}
	// Carga selectiva: solo los AIScript correspondientes a mobs con AIScriptFunc presentes en este mapa
	for _, mob := range m.GetAllMonsters() {
		if mob == nil {
			continue
		}
		mob.mu.RLock()
		fn := mob.AIScriptFunc
		mob.mu.RUnlock()
		if fn != "" {
			m.loadAIScriptForFunc(eng, dataRoot, fn)
		}
	}
}

// RunMobBehaviorLua ejecuta el script Lua oficial de comportamiento para un monstruo (MobBehaviorDescript / AIScript).
func (m *ZoneMap) RunMobBehaviorLua(mob *ZoneMonster, funcName string) (handled bool) {
	if m == nil || mob == nil || funcName == "" {
		return false
	}
	eng := m.ensureMapLuaAI()
	if eng == nil {
		return false
	}
	if eng.GetGlobal(funcName).Type() != glua.LTFunction {
		m.loadAIScriptForFunc(eng, resolveZoneDataDir(), funcName)
	}

	rets, err := eng.CallFunction(funcName, glua.LNumber(mob.Handle), glua.LNumber(m.ID))
	if err != nil {
		return false
	}
	if len(rets) > 0 {
		if num, ok := rets[0].(glua.LNumber); ok && int(num) == 1 {
			// ReturnAI.END = 1
			return true
		}
	}
	return false
}

// BroadcastMobChat emite un diálogo de monstruo desde data/World/Misc/MobChat.json si existe para ese evento.
func (m *ZoneMap) BroadcastMobChat(mob *ZoneMonster, category string) {
	if m == nil || mob == nil {
		return
	}
	m.mu.RLock()
	ds := m.dataStore
	m.mu.RUnlock()
	if ds == nil || ds.MiscStore == nil {
		return
	}
	chats := ds.MiscStore.MobChats()
	var entries []misc.MobChatEntry
	switch strings.ToLower(category) {
	case "peace":
		entries = chats.Peace
	case "attack":
		entries = chats.Attack
	case "damaged":
		entries = chats.Damaged
	case "dead":
		entries = chats.Dead
	case "helpmain":
		entries = chats.HelpMain
	case "helpsub":
		entries = chats.HelpSub
	case "racerescue":
		entries = chats.RaceRescue
	}
	var matched []misc.MobChatEntry
	for _, e := range entries {
		if strings.EqualFold(e.Mob, mob.InxName) && len(e.Messages) > 0 {
			matched = append(matched, e)
		}
	}
	if len(matched) == 0 {
		return
	}
	chosen := matched[rand.Intn(len(matched))]
	// Zone.exe MobChatElemBox::mceb_AttackChat (0x004AEDF0): respetar Rate0 (permille 0..1000) en eventos no-Peace.
	if !strings.EqualFold(category, "peace") && chosen.Rate0 > 0 && chosen.Rate0 < 1000 {
		if rand.Intn(1000) > chosen.Rate0 {
			return
		}
	}
	text := chosen.Messages[rand.Intn(len(chosen.Messages))]
	if text == "" {
		return
	}
	mx, my := mob.GetPosition()
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONECHAT_CMD)
	pw.WriteByte(0) // itemLinkDataCount
	pw.WriteUint16(mob.Handle)
	pw.WriteByte(byte(len(text)))
	pw.WriteByte(0x02) // flag: chatwin=1, GMColor=0
	pw.WriteByte(0)    // nChatFontColorID
	pw.WriteByte(0)    // nChatBalloonColorID
	pw.WriteString(text, len(text))
	m.grid.BroadcastAOI(pw, mx, my, 0)
}

// TickMonsters100ms ejecuta la máquina de estados AI de todos los monstruos del mapa en cada tick de 100ms.
func (m *ZoneMap) TickMonsters100ms(now time.Time) {
	mobs := m.GetAllMonsters()
	if len(mobs) == 0 {
		return
	}

	m.mu.RLock()
	ds := m.dataStore
	cat := m.mobCatalog
	m.mu.RUnlock()

	for _, mob := range mobs {
		if mob == nil {
			continue
		}

		mob.mu.RLock()
		isDead := mob.IsDead
		respawnAt := mob.RespawnTime
		corpseDeleteAt := mob.CorpseDeleteAt
		aiScript := mob.AIScriptFunc
		mob.mu.RUnlock()

		// 1. Ciclo de Desaparición de cadáver (10s + DeadDelayTime tras muerte, Zone.exe @ 0x0056BDEC) y Respawn
		// Zone.exe :: MobBreeder::mb_Routine (@ 0x004B54E0..0x004B5560) espera a que som_GetObject(handle) == NULL
		// (cadáver eliminado con 0x1C0E) antes de contar mb_CurRegenSec para el respawn.
		if isDead {
			if !corpseDeleteAt.IsZero() {
				if !now.Before(corpseDeleteAt) {
					mob.mu.Lock()
					mob.CorpseDeleteAt = time.Time{}
					mx, my := mob.X, mob.Y
					noRegen := mob.RegenIntervalSec < 0
					mob.mu.Unlock()

					delPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
					delPkt.WriteUint16(mob.Handle)
					if m.grid != nil {
						m.grid.BroadcastAOI(delPkt, int(mx), int(my), 0)
					}
					if noRegen {
						m.mu.Lock()
						delete(m.mobs, mob.Handle)
						m.monstersDirty = true
						m.mu.Unlock()
					}
				}
				continue
			}
			if !respawnAt.IsZero() && !now.Before(respawnAt) {
				m.respawnMonster(mob)
			}
			continue
		}

		// 1b. MobRegenAni.shn (Zone.exe ShineMob::sm_DuringRegen @ 0x0055E760):
		// mientras la animación de respawn no finalizó, omitir IA/aggro salvo que IsAggro == true.
		mob.mu.Lock()
		regenDone := mob.RegenAniComplete
		hasPendingAggro := len(mob.Aggro) > 0
		allowAggroDuringRegen := hasPendingAggro
		if !regenDone {
			if mob.RegenAniUntil.IsZero() || !now.Before(mob.RegenAniUntil) {
				mob.RegenAniComplete = true
				regenDone = true
			} else if mob.Template != nil && mob.Template.RegenAni != nil && mob.Template.RegenAni.IsAggro {
				allowAggroDuringRegen = true
			}
		}
		mob.mu.Unlock()
		if !regenDone && !allowAggroDuringRegen {
			continue
		}

		// 2. Hook opcional de AIScript Lua oficial
		if aiScript != "" {
			if m.RunMobBehaviorLua(mob, aiScript) {
				continue
			}
		}

		// 2b. SubAbnormalStateFear (SAA_FEAR=38): movimiento forzado aleatorio validado contra .shbd
		if IsEntityFeared(mob) {
			TickFearForcedMovement(m, mob, now)
			continue
		}

		// 3. Evaluar tabla de aggro y triggers
		mob.mu.RLock()
		hasAggro := len(mob.Aggro) > 0
		aiState := mob.AIState
		mob.mu.RUnlock()

		if !hasAggro && aiState != MobAIReturn {
			// A. Detección agresiva respetando StealthMatrix.json + LoS .shbd
			if m.scanAggroTarget(mob, ds) {
				continue
			}
			// B. Patrullaje MobRoam o desplazamiento pasivo
			m.tickMobRoam(mob, now)
			continue
		}

		if aiState == MobAIReturn {
			m.tickMobReturn(mob, now)
			continue
		}

		// 4. Combate y persecución (Chase / Attack)
		m.tickMobCombat(mob, now, ds, cat)
	}
}

// TickMonsters1s ejecuta recuperación de HP fuera de combate y ticks de AbState de monstruos.
func (m *ZoneMap) TickMonsters1s(now time.Time) {
	mobs := m.GetAllMonsters()
	for _, mob := range mobs {
		if mob == nil {
			continue
		}
		mob.mu.Lock()
		if mob.IsDead {
			mob.mu.Unlock()
			continue
		}

		// MobLifeTime.shn (Zone.exe ShineMob::so_mob_SetLifeTime @ 0x0055E5B0):
		// TTL automático en segundos para mobs temporales/invocados.
		if !mob.LifeExpireAt.IsZero() && !now.Before(mob.LifeExpireAt) {
			mob.IsDead = true
			mob.AIState = MobAIDead
			mx, my := mob.X, mob.Y
			handle := mob.Handle
			mob.mu.Unlock()

			if m.grid != nil {
				m.grid.RemoveEntity(handle)
			}
			delPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
			delPkt.WriteUint16(handle)
			if m.grid != nil {
				m.grid.BroadcastAOI(delPkt, int(mx), int(my), 0)
			} else {
				m.Broadcast(delPkt, 0)
			}
			m.mu.Lock()
			delete(m.mobs, handle)
			m.monstersDirty = true
			m.mu.Unlock()
			continue
		}

		// Recuperación de HP en paz (PceHPRcv cada PceHPRcvDly ms)
		if len(mob.Aggro) == 0 && mob.PeaceHPRecov > 0 && mob.CurHP < mob.MaxHP {
			dly := time.Duration(mob.PeaceHPRecovDly) * time.Millisecond
			if dly <= 0 {
				dly = 3 * time.Second
			}
			if mob.LastPeaceHPAt.IsZero() || now.Sub(mob.LastPeaceHPAt) >= dly {
				mob.CurHP += mob.PeaceHPRecov
				if mob.CurHP > mob.MaxHP {
					mob.CurHP = mob.MaxHP
				}
				mob.LastPeaceHPAt = now
			}
		}

		// MobChat.json categoría Peace: intervalo periódico [Rate0, Rate1] ms fuera de combate
		firePeaceChat := false
		if len(mob.Aggro) == 0 && m.dataStore != nil && m.dataStore.MiscStore != nil {
			if mob.NextPeaceChatAt.IsZero() {
				if entries := m.dataStore.MiscStore.MobChats().Peace; len(entries) > 0 {
					for _, e := range entries {
						if strings.EqualFold(e.Mob, mob.InxName) && len(e.Messages) > 0 {
							minMs := e.Rate0
							maxMs := e.Rate1
							if minMs <= 0 {
								minMs = 15000
							}
							if maxMs < minMs {
								maxMs = minMs
							}
							delayMs := minMs
							if maxMs > minMs {
								delayMs += rand.Intn(maxMs - minMs + 1)
							}
							mob.NextPeaceChatAt = now.Add(time.Duration(delayMs) * time.Millisecond)
							break
						}
					}
				}
			} else if !now.Before(mob.NextPeaceChatAt) {
				firePeaceChat = true
				mob.NextPeaceChatAt = time.Time{}
			}
		}
		fireCycleTriggers := len(mob.Triggers) > 0 && (mob.LastCycleTriggerAt.IsZero() || now.Sub(mob.LastCycleTriggerAt) >= time.Second)
		if fireCycleTriggers {
			mob.LastCycleTriggerAt = now
		}

		// Recuperación de HP en combate (MobInfoServer.AtkHPRcv cada AtkHPRcvDly ms)
		if len(mob.Aggro) > 0 && mob.AtkHPRcv > 0 && mob.CurHP < mob.MaxHP {
			dly := time.Duration(mob.AtkHPRcvDly) * time.Millisecond
			if dly <= 0 {
				dly = 3 * time.Second
			}
			if mob.LastAtkHPAt.IsZero() || now.Sub(mob.LastAtkHPAt) >= dly {
				mob.CurHP += int(mob.AtkHPRcv)
				if mob.CurHP > mob.MaxHP {
					mob.CurHP = mob.MaxHP
				}
				mob.LastAtkHPAt = now
			}
		}

		// Decaída/reset de aggro por inactividad (MobInfoServer.ResetInterval / CutInterval / CutNonAT)
		if len(mob.Aggro) > 0 && !mob.LastDamagedAt.IsZero() {
			idleDur := now.Sub(mob.LastDamagedAt)
			if mob.ResetInterval > 0 && idleDur >= time.Duration(mob.ResetInterval)*time.Second {
				mob.Aggro = nil
				mob.TargetHandle = 0
				if mob.ReturnToRegen {
					mob.AIState = MobAIReturn
				} else {
					mob.AIState = MobAIIdle
				}
			} else if mob.CutInterval > 0 && mob.CutNonAT > 0 && idleDur >= time.Duration(mob.CutInterval)*time.Second {
				cut := int(mob.CutNonAT)
				for th, score := range mob.Aggro {
					if score <= cut {
						delete(mob.Aggro, th)
					} else {
						mob.Aggro[th] = score - cut
					}
				}
				if len(mob.Aggro) == 0 {
					mob.TargetHandle = 0
					if mob.ReturnToRegen {
						mob.AIState = MobAIReturn
					} else {
						mob.AIState = MobAIIdle
					}
				}
			}
		}

		// Ticks de DoT escalados y expiración de AbState (Fase 29F-1 + PROTO_NC_BAT_DOTDAMAGE_CMD 0x243C)
		type mobDotTick struct {
			abID         uint16
			dmg          int
			casterHandle uint16
		}
		var dotTicks []mobDotTick
		var areaStates []*ActiveAbState
		var expiredStates []*ActiveAbState
		var expiredAbStates []uint16
		for id, st := range mob.ActiveStates {
			if st != nil && st.IsAreaDamage {
				areaStates = append(areaStates, st)
			}
			if HasDotEffect(st) {
				interval := st.DotInterval
				if interval <= 0 {
					interval = 2 * time.Second
				}
				if st.LastDotTick.IsZero() || now.Sub(st.LastDotTick) >= interval {
					st.LastDotTick = now
					dmg := ComputeDotTickDamage(st, int(mob.MaxHP), int(mob.CurHP), mob.ActiveStates)
					if dmg > 0 {
						if st.DotDieDamage > 0 && int(mob.CurHP) <= dmg {
							dmg += st.DotDieDamage
						}
						dotTicks = append(dotTicks, mobDotTick{
							abID:         st.ID,
							dmg:          dmg,
							casterHandle: st.CasterHandle,
						})
					}
				}
			}
			if !st.ExpiresAt.IsZero() && now.After(st.ExpiresAt) {
				delete(mob.ActiveStates, id)
				expiredAbStates = append(expiredAbStates, id)
				expiredStates = append(expiredStates, st)
			}
		}
		if len(mob.ActiveStates) == 0 {
			mob.ActiveStates = nil
		}
		lastAttackerHandle := mob.LastAttacker
		mob.mu.Unlock()

		if firePeaceChat {
			m.BroadcastMobChat(mob, "Peace")
		}
		if fireCycleTriggers {
			m.EvaluateMobSettingTriggers(mob, nil, MobSettingEvent{Type: MobSettingEventCycle, Now: now})
		}

		for _, ast := range areaStates {
			ProcessAreaDamageTick(m.handler, m, mob, ast, now)
		}
		for _, est := range expiredStates {
			ProcessAbStateDetach(m.handler, m, mob, est)
		}

		for _, id := range expiredAbStates {
			resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			resetCmd.WriteUint16(mob.Handle)
			resetCmd.WriteUint32(uint32(id))
			m.Broadcast(resetCmd, 0)
		}

		for _, dt := range dotTicks {
			var killer *ZonePlayer
			if dt.casterHandle != 0 {
				killer = m.GetPlayer(dt.casterHandle)
			}
			if killer == nil && lastAttackerHandle != 0 {
				killer = m.GetPlayer(lastAttackerHandle)
			}
			restHP, isDead := m.ApplyDamageToMonster(mob, killer, dt.dmg)
			EmitMonsterDotDamage(m, mob, dt.abID, dt.dmg, restHP)
			if isDead {
				break
			}
		}
	}
}

func (m *ZoneMap) respawnMonster(mob *ZoneMonster) {
	m.mu.RLock()
	rg := m.regenGroups[mob.RegenGroupID]
	m.mu.RUnlock()

	sx, sy := mob.SpawnX, mob.SpawnY
	if rg != nil {
		sx, sy = m.pickWalkableCoordInGroup(rg.Def)
	}

	nowRespawn := time.Now()
	mob.mu.Lock()
	mob.IsDead = false
	mob.CurHP = mob.MaxHP
	mob.CurSP = mob.MaxSP
	mob.X = sx
	mob.Y = sy
	mob.Direct = mob.SpawnDirect
	mob.SpawnedAt = nowRespawn
	mob.CorpseDeleteAt = time.Time{}
	mob.RespawnTime = time.Time{}
	mob.Aggro = nil
	mob.DamageContrib = nil
	mob.FiredTriggers = nil
	mob.ActiveStates = nil
	mob.TargetHandle = 0
	mob.LastAttacker = 0
	mob.LastKillerChar = 0
	mob.AttackSeqIndex = 0
	mob.LastSkillName = ""
	mob.AnimationLevel = 0 // Reset MobConditionServer.shn
	mob.HelpCalled = false
	mob.IsMoving = false
	mob.RoamIndex = 0
	mob.RoamReverse = false
	mob.RoamWaitUntil = time.Time{}
	mob.NextPeaceChatAt = time.Time{}
	// Reset MobLifeTime.shn y MobRegenAni.shn en cada respawn
	if mob.Template != nil && mob.Template.LifeTimeSec > 0 {
		mob.LifeExpireAt = nowRespawn.Add(time.Duration(mob.Template.LifeTimeSec) * time.Second)
	} else {
		mob.LifeExpireAt = time.Time{}
	}
	if mob.Template != nil && mob.Template.RegenAni != nil && mob.Template.RegenAni.RegenTimeMs > 0 {
		mob.RegenAniUntil = nowRespawn.Add(time.Duration(mob.Template.RegenAni.RegenTimeMs) * time.Millisecond)
		mob.RegenAniComplete = false
		if mob.Template.RegenAni.GroupAbStateIDX != "" && m.dataStore != nil && m.dataStore.SkillCatalog != nil {
			applyRegenAniAbState(mob, mob.Template.RegenAni, m.dataStore.SkillCatalog, nowRespawn)
		}
	} else {
		mob.RegenAniUntil = time.Time{}
		mob.RegenAniComplete = true
	}
	if mob.Route != nil || mob.IsRoaming {
		mob.AIState = MobAIRoam
	} else {
		mob.AIState = MobAIIdle
	}
	mob.mu.Unlock()

	if m.grid != nil {
		m.grid.AddEntity(mob)
	}
	m.BroadcastMobSpawn(mob, true)
}

func (m *ZoneMap) scanAggroTarget(mob *ZoneMonster, ds *DataStore) bool {
	mob.mu.RLock()
	// En MobInfoServer.shn: EnemyDetectType 0 = pasivo, 1 = agresivo, 2 = no-combate (NPCs, Gather/Herb/Mine/Chest)
	aggressive := mob.EnemyDetectType == 1 && mob.IsKillableByUser && mob.MobType != 6 && mob.MobType < 9
	detectRange := mob.DetectRange
	mx, my := mob.X, mob.Y
	mob.mu.RUnlock()

	if !aggressive || detectRange <= 0 {
		return false
	}

	players := m.grid.GetSurroundingPlayers(int(mx), int(my))
	var chosen *ZonePlayer
	var chosenPet *ZonePet
	bestDist := float64(detectRange + 1)

	for _, p := range players {
		if p == nil || p.Char == nil || p.Char.CurHP <= 0 || p.State == 3 {
			continue
		}
		px, py := p.GetPosition()
		dist := math.Hypot(float64(px)-float64(mx), float64(py)-float64(my))
		if dist > float64(detectRange) {
			continue
		}
		// SubAbnormalStateCannotTarget: omitir objetivos no targeteables en escaneo de aggro
		if IsEntityCannotTarget(p) {
			continue
		}
		// Validar SubLayer y LayerMain (AdminHide 0x120, Observer 0x121, cMoveLayer)
		if !SubLayerCanMobSeePlayer(mob, p, m) {
			continue
		}
		// Validar sigilo (AbnormalStateHide / SAA_HIDEENEMY=65 / Type=60) mediante StealthMatrix.json
		if p.IsHidden() {
			if ds == nil || ds.MiscStore == nil || !ds.MiscStore.CanSee("Mob", "Hide") {
				continue
			}
		}
		// Validar LoS de ataque (.shab + .sbi puertas, paridad Zone.exe mbi_IsAttackBlock 0x0049DF00)
		if m.IsWorldAttackBlocked(float64(mx), float64(my), float64(px), float64(py)) {
			continue
		}
		if dist < bestDist {
			bestDist = dist
			chosen = p
			chosenPet = nil
		}
	}

	// Evaluar también mascotas activas con la misma lógica de detección y distancia
	for _, pet := range m.GetActivePets() {
		if pet == nil {
			continue
		}
		pet.mu.RLock()
		hp := pet.CurHP
		dead := pet.IsDead
		pending := pet.PendingNewName
		px, py := pet.X, pet.Y
		pet.mu.RUnlock()
		if dead || hp <= 0 || pending {
			continue
		}
		dist := math.Hypot(float64(px)-float64(mx), float64(py)-float64(my))
		if dist > float64(detectRange) {
			continue
		}
		if m.IsWorldAttackBlocked(float64(mx), float64(my), float64(px), float64(py)) {
			continue
		}
		if dist < bestDist {
			bestDist = dist
			chosen = nil
			chosenPet = pet
		}
	}

	if chosen != nil {
		mob.AddAggro(chosen.MapObjectID, 10)
		m.stopMonsterMovement(mob)
		m.BroadcastMobChat(mob, "Attack")
		return true
	}
	if chosenPet != nil {
		mob.AddAggro(chosenPet.Handle, 10)
		m.stopMonsterMovement(mob)
		m.BroadcastMobChat(mob, "Attack")
		return true
	}
	return false
}

func (m *ZoneMap) tickMobRoam(mob *ZoneMonster, now time.Time) {
	if !mob.CanMove() {
		m.stopMonsterMovement(mob)
		return
	}
	mob.mu.Lock()
	if !mob.RoamWaitUntil.IsZero() && now.Before(mob.RoamWaitUntil) {
		mob.mu.Unlock()
		return
	}
	if !mob.LastMoveTick.IsZero() && now.Sub(mob.LastMoveTick) < 300*time.Millisecond {
		mob.mu.Unlock()
		return
	}
	mob.LastMoveTick = now

	var targetX, targetY int32
	var startFromX, startFromY int32
	startedNewWalk := false

	if mob.Route != nil && len(mob.Route.Points) > 0 {
		if mob.RoamIndex < 0 || mob.RoamIndex >= len(mob.Route.Points) {
			mob.RoamIndex = 0
		}
		wp := mob.Route.Points[mob.RoamIndex]
		targetX, targetY = int32(wp.X), int32(wp.Y)
		dist := math.Hypot(float64(targetX-mob.X), float64(targetY-mob.Y))
		if dist <= 25.0 {
			// Llegó al waypoint: avanzar índice según LoopMode (rotate vs return)
			mob.X, mob.Y = targetX, targetY
			mob.IsMoving = false
			restMs := mob.RoamRestTimeMs
			if restMs <= 0 {
				restMs = 800
			}
			mob.RoamWaitUntil = now.Add(time.Duration(restMs) * time.Millisecond)

			mode := strings.ToLower(mob.Route.LoopMode)
			if mode == "return" {
				if !mob.RoamReverse {
					if mob.RoamIndex+1 < len(mob.Route.Points) {
						mob.RoamIndex++
					} else if len(mob.Route.Points) > 1 {
						mob.RoamReverse = true
						mob.RoamIndex--
					}
				} else {
					if mob.RoamIndex-1 >= 0 {
						mob.RoamIndex--
					} else if len(mob.Route.Points) > 1 {
						mob.RoamReverse = false
						mob.RoamIndex++
					}
				}
			} else {
				mob.RoamIndex = (mob.RoamIndex + 1) % len(mob.Route.Points)
			}
			mob.mu.Unlock()
			if m.grid != nil {
				m.grid.UpdateEntityPosition(mob, int(targetX), int(targetY))
			}
			return
		}
		if !mob.IsMoving {
			mob.DestX, mob.DestY = targetX, targetY
			mob.IsMoving = true
			startFromX, startFromY = mob.X, mob.Y
			startedNewWalk = true
		}
	} else if (mob.IsRoaming && mob.RoamDistance > 0) || (mob.WalkSpeed > 0 && mob.IsKillableByUser) {
		roamDist := mob.RoamDistance
		if roamDist <= 0 {
			roamDist = 180
		}
		if !mob.IsMoving {
			angle := rand.Float64() * 2 * math.Pi
			r := float64(roamDist) * (0.3 + 0.7*rand.Float64())
			candX := mob.SpawnX + int32(math.Cos(angle)*r)
			candY := mob.SpawnY + int32(math.Sin(angle)*r)
			if !m.IsPositionWalkable(float64(candX), float64(candY)) {
				mob.RoamWaitUntil = now.Add(1500 * time.Millisecond)
				mob.mu.Unlock()
				return
			}
			mob.DestX = candX
			mob.DestY = candY
			mob.IsMoving = true
			startFromX, startFromY = mob.X, mob.Y
			startedNewWalk = true
		}
		targetX, targetY = mob.DestX, mob.DestY
		if math.Hypot(float64(targetX-mob.X), float64(targetY-mob.Y)) <= 20.0 {
			mob.X, mob.Y = targetX, targetY
			mob.IsMoving = false
			restMs := mob.RoamRestTimeMs
			if restMs <= 0 {
				restMs = 3000 + rand.Intn(4000)
			}
			mob.RoamWaitUntil = now.Add(time.Duration(restMs) * time.Millisecond)
			mob.mu.Unlock()
			if m.grid != nil {
				m.grid.UpdateEntityPosition(mob, int(targetX), int(targetY))
			}
			return
		}
	} else {
		mob.mu.Unlock()
		return
	}

	nx, ny := stepToward(mob.X, mob.Y, targetX, targetY, float64(mob.WalkSpeed)*0.3)
	walkSpeed := mob.WalkSpeed
	mob.mu.Unlock()

	if !m.IsPositionWalkable(float64(nx), float64(ny)) {
		mob.mu.Lock()
		mob.IsMoving = false
		mob.RoamWaitUntil = now.Add(1500 * time.Millisecond)
		mob.mu.Unlock()
		return
	}

	// Emitir 0x2018 UNA sola vez al iniciar el trayecto completo (el cliente interpola start -> dest);
	// en los ticks siguientes solo actualizamos la posición interna en el servidor y la grilla AOI.
	if startedNewWalk && m.grid != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEMOVEWALK_CMD)
		pw.WriteUint16(mob.Handle)
		pw.WriteInt32(startFromX)
		pw.WriteInt32(startFromY)
		pw.WriteInt32(targetX)
		pw.WriteInt32(targetY)
		pw.WriteUint16(walkSpeed)
		pw.WriteUint16(0)
		m.grid.BroadcastAOI(pw, int(startFromX), int(startFromY), 0)
	}

	mob.mu.Lock()
	if dx, dy := targetX-mob.X, targetY-mob.Y; dx != 0 || dy != 0 {
		deg := math.Atan2(float64(dx), float64(dy)) * 180.0 / math.Pi
		if deg < 0 {
			deg += 360
		}
		mob.Direct = int16(math.Round(deg)) % 360
	}
	mob.X = nx
	mob.Y = ny
	mob.mu.Unlock()
	if m.grid != nil {
		m.grid.UpdateEntityPosition(mob, int(nx), int(ny))
	}
}

func (m *ZoneMap) tickMobReturn(mob *ZoneMonster, now time.Time) {
	if !mob.CanMove() {
		m.stopMonsterMovement(mob)
		return
	}
	mob.mu.Lock()
	if !mob.LastMoveTick.IsZero() && now.Sub(mob.LastMoveTick) < 200*time.Millisecond {
		mob.mu.Unlock()
		return
	}
	mob.LastMoveTick = now
	sx, sy := mob.SpawnX, mob.SpawnY
	mx, my := mob.X, mob.Y
	speed := mob.RunSpeed
	if speed == 0 {
		speed = 115
	}
	dist := math.Hypot(float64(sx-mx), float64(sy-my))
	if dist <= 30.0 {
		mob.X = sx
		mob.Y = sy
		mob.Direct = mob.SpawnDirect
		mob.CurHP = mob.MaxHP
		mob.CurSP = mob.MaxSP
		mob.Aggro = nil
		mob.DamageContrib = nil
		mob.FiredTriggers = nil
		mob.ActiveStates = nil
		mob.TargetHandle = 0
		mob.HelpCalled = false
		mob.IsMoving = false
		if mob.Route != nil || mob.IsRoaming {
			mob.AIState = MobAIRoam
		} else {
			mob.AIState = MobAIIdle
		}
		mob.mu.Unlock()
		if m.grid != nil {
			m.grid.UpdateEntityPosition(mob, int(sx), int(sy))
		}
		stop := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONESTOP_CMD)
		stop.WriteUint16(mob.Handle)
		stop.WriteInt32(sx)
		stop.WriteInt32(sy)
		if m.grid != nil {
			m.grid.BroadcastAOI(stop, int(sx), int(sy), 0)
		}
		return
	}
	nx, ny := stepToward(mx, my, sx, sy, float64(speed)*0.2)
	mob.mu.Unlock()

	m.moveMonsterStep(mob, nx, ny, speed, true)
}

func (m *ZoneMap) tickMobCombat(mob *ZoneMonster, now time.Time, ds *DataStore, cat *MobCatalog) {
	mob.mu.RLock()
	targetH := mob.TargetHandle
	mx, my := mob.X, mob.Y
	sx, sy := mob.SpawnX, mob.SpawnY
	followRange := mob.FollowRange
	returnToRegen := mob.ReturnToRegen
	atkRange := mob.AttackRange
	swingMs := mob.SwingTimeMs
	if swingMs <= 0 {
		swingMs = 1000
	}
	atkDelay := time.Duration(swingMs+mob.AttackDelayMs) * time.Millisecond
	lastAtk := mob.LastAttackAt
	runSpeed := mob.RunSpeed
	walkSpeed := mob.WalkSpeed
	walkChase := mob.WalkChase != 0
	hp := mob.CurHP
	maxHP := mob.MaxHP
	helpCalled := mob.HelpCalled
	familyCount := mob.FamilyRescueCnt
	familyArea := mob.FamilyRescueArea
	mob.mu.RUnlock()

	// Zone.exe ShineMob::so_AttackRange (0x005566C0): target.so_BodySize() (30 jugador) + mob.BodySize() + MobWeapon.Range
	if atkRange <= 0 {
		atkRange = 10
	}
	atkRange = mob.BodySize() + 30 + atkRange

	if runSpeed == 0 {
		runSpeed = 105
	}
	chaseSpeed := runSpeed
	chaseIsRun := true
	if walkChase && walkSpeed > 0 {
		chaseSpeed = walkSpeed
		chaseIsRun = false
	}

	target := m.GetPlayer(targetH)
	if target == nil {
		if pet := m.GetPetByHandle(targetH); pet != nil {
			m.tickMobCombatAgainstPet(mob, pet, now, mx, my, sx, sy, followRange, returnToRegen, atkRange, atkDelay, lastAtk, runSpeed)
			return
		}
	}
	if target == nil || target.Char == nil || target.Char.CurHP <= 0 || target.State == 3 {
		nextH := mob.RemoveAggroTarget(targetH)
		if nextH == 0 {
			mob.mu.Lock()
			if returnToRegen {
				mob.AIState = MobAIReturn
			} else {
				mob.AIState = MobAIIdle
			}
			mob.mu.Unlock()
		}
		return
	}

	px, py := target.GetPosition()
	leashDist := math.Hypot(float64(mx-sx), float64(my-sy))
	targetLeashDist := math.Hypot(float64(int32(px)-sx), float64(int32(py)-sy))
	if returnToRegen && followRange > 0 && (leashDist > float64(followRange) || targetLeashDist > float64(followRange*2)) {
		mob.ResetAggro()
		mob.mu.Lock()
		mob.AIState = MobAIReturn
		mob.mu.Unlock()
		return
	}

	// Llamada de auxilio de familia si HP < 50% o según trigger
	// Verificado en Zone.exe sm_DuringBattle (0x00568E36): umbral ((MaxHP * 0x19a) >> 10) (~40% HP).
	if !helpCalled && familyCount > 0 && maxHP > 0 && hp <= (maxHP*410)/1024 {
		mob.mu.Lock()
		mob.HelpCalled = true
		mob.mu.Unlock()
		m.callFamilyHelp(mob, target, familyArea, familyCount)
	}

	distToTarget := math.Hypot(float64(px)-float64(mx), float64(py)-float64(my))
	if distToTarget > float64(atkRange) {
		if !mob.CanMove() {
			m.stopMonsterMovement(mob)
			return
		}
		mob.mu.Lock()
		if !mob.LastMoveTick.IsZero() && now.Sub(mob.LastMoveTick) < 200*time.Millisecond {
			mob.mu.Unlock()
			return
		}
		mob.LastMoveTick = now
		mob.AIState = MobAIChase
		nx, ny := stepToward(mx, my, int32(px), int32(py), float64(chaseSpeed)*0.2)
		mob.mu.Unlock()

		if m.IsPositionWalkable(float64(nx), float64(ny)) {
			m.moveMonsterStep(mob, nx, ny, chaseSpeed, chaseIsRun)
		}
		return
	}

	// En rango de ataque: frenar inmediatamente si venía caminando (roam/chase) y orientar hacia el objetivo
	m.stopMonsterMovement(mob)
	m.faceMonsterToward(mob, int32(px), int32(py), true)
	if !mob.CanAttack() {
		return
	}
	if !lastAtk.IsZero() && now.Sub(lastAtk) < atkDelay {
		return
	}
	m.executeMonsterAttack(mob, target, now, ds, cat)
}

func (m *ZoneMap) tickMobCombatAgainstPet(
	mob *ZoneMonster,
	pet *ZonePet,
	now time.Time,
	mx, my, sx, sy int32,
	followRange int,
	returnToRegen bool,
	atkRange int,
	atkDelay time.Duration,
	lastAtk time.Time,
	runSpeed uint16,
) {
	pet.mu.RLock()
	petHP := pet.CurHP
	petDead := pet.IsDead
	petH := pet.Handle
	masterH := pet.MasterHandle
	px, py := pet.X, pet.Y
	pet.mu.RUnlock()

	owner := m.GetPlayer(masterH)
	if petDead || petHP <= 0 || owner == nil || owner.Pet != pet {
		nextH := mob.RemoveAggroTarget(petH)
		if nextH == 0 {
			mob.mu.Lock()
			if returnToRegen {
				mob.AIState = MobAIReturn
			} else {
				mob.AIState = MobAIIdle
			}
			mob.mu.Unlock()
		}
		return
	}

	leashDist := math.Hypot(float64(mx-sx), float64(my-sy))
	targetLeashDist := math.Hypot(float64(px-sx), float64(py-sy))
	if returnToRegen && followRange > 0 && (leashDist > float64(followRange) || targetLeashDist > float64(followRange*2)) {
		mob.ResetAggro()
		mob.mu.Lock()
		mob.AIState = MobAIReturn
		mob.mu.Unlock()
		return
	}

	distToTarget := math.Hypot(float64(px-mx), float64(py-my))
	if distToTarget > float64(atkRange) {
		if !mob.CanMove() {
			m.stopMonsterMovement(mob)
			return
		}
		mob.mu.Lock()
		if !mob.LastMoveTick.IsZero() && now.Sub(mob.LastMoveTick) < 200*time.Millisecond {
			mob.mu.Unlock()
			return
		}
		mob.LastMoveTick = now
		mob.AIState = MobAIChase
		nx, ny := stepToward(mx, my, px, py, float64(runSpeed)*0.2)
		mob.mu.Unlock()

		if m.IsPositionWalkable(float64(nx), float64(ny)) {
			m.moveMonsterStep(mob, nx, ny, runSpeed, true)
		}
		return
	}

	m.stopMonsterMovement(mob)
	m.faceMonsterToward(mob, px, py, true)
	if !mob.CanAttack() {
		return
	}
	if !lastAtk.IsZero() && now.Sub(lastAtk) < atkDelay {
		return
	}

	mob.mu.Lock()
	mob.LastAttackAt = now
	mob.AIState = MobAIAttack
	mob.mu.Unlock()

	swingStart := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SWING_START_CMD)
	swingStart.WriteUint16(mob.Handle)
	swingStart.WriteUint16(petH)
	swingStart.WriteUint8(1)
	swingStart.WriteUint16(1000)
	swingStart.WriteUint8(1)
	swingStart.WriteUint8(1)
	m.Broadcast(swingStart, 0)

	if m.handler != nil {
		m.handler.DamagePet(m, owner, mob.Handle, 0)
	}
	if owner.Pet == nil {
		mob.RemoveAggroTarget(petH)
	}
}

func (m *ZoneMap) callFamilyHelp(caller *ZoneMonster, target *ZonePlayer, radius, maxAllies int) {
	if caller == nil || target == nil || maxAllies <= 0 {
		return
	}
	if radius <= 0 {
		radius = 450
	}
	m.BroadcastMobChat(caller, "HelpMain")
	cx, cy := caller.GetPosition()
	recruited := 0
	for _, ally := range m.GetAllMonsters() {
		if recruited >= maxAllies {
			break
		}
		if ally == nil || ally.Handle == caller.Handle {
			continue
		}
		ally.mu.RLock()
		dead := ally.IsDead
		busy := len(ally.Aggro) > 0
		sameSpecies := caller.IsSameSpecies(ally)
		sameRace := ally.RaceType != 0 && ally.RaceType == caller.RaceType
		sameFamily := sameSpecies || sameRace
		ax, ay := ally.X, ally.Y
		ally.mu.RUnlock()

		if dead || busy || !sameFamily {
			continue
		}
		if math.Hypot(float64(ax)-float64(cx), float64(ay)-float64(cy)) <= float64(radius) {
			ally.AddAggro(target.MapObjectID, 5)
			if sameSpecies {
				m.BroadcastMobChat(ally, "HelpSub")
			} else {
				m.BroadcastMobChat(ally, "RaceRescue")
			}
			recruited++
		}
	}
}

func asPermilleInt(v any) int {
	if v == nil {
		return 0
	}
	switch t := v.(type) {
	case int:
		return t
	case float64:
		return int(t)
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		if err == nil {
			return n
		}
	}
	n, _ := strconv.Atoi(strings.TrimSpace(fmt.Sprint(v)))
	return n
}

func (m *ZoneMap) executeMonsterAttack(mob *ZoneMonster, target *ZonePlayer, now time.Time, ds *DataStore, cat *MobCatalog) {
	px, py := target.GetPosition()
	mob.mu.Lock()
	mob.LastAttackAt = now
	mob.AIState = MobAIAttack
	skillName := ""
	if mob.MobAI != nil {
		// 1. Rotar por Sequence (Zone.exe AttackElement4Mob::ae4m_NextSkill @ 0x004A9730)
		seqIdx := -1
		if len(mob.MobAI.Sequence) > 0 {
			seqIdx = mob.AttackSeqIndex % len(mob.MobAI.Sequence)
			ord := mob.MobAI.Sequence[seqIdx]
			mob.AttackSeqIndex++
			if ord.Attack != "" && ord.Attack != "-" && !strings.EqualFold(ord.Attack, "Attack") {
				skillName = ord.Attack
			}
		}

		// 2. Evaluar SkillChanges (HPLow_ChangeOrder, HPLow, NextSkill, TargetState, OutOfRange)
		hpPermille := 1000
		if mob.MaxHP > 0 {
			hpPermille = mob.CurHP * 1000 / mob.MaxHP
		}
		dist := math.Hypot(float64(int(mob.X)-px), float64(int(mob.Y)-py))
		effRange := float64(mob.BodySize() + 30 + mob.AttackRange)
		if skillName != "" && cat != nil {
			if sd := cat.SkillsByInx[strings.ToLower(skillName)]; sd != nil && sd.Range > 0 {
				effRange = float64(mob.BodySize() + 30 + sd.Range)
			}
		}

		for _, sc := range mob.MobAI.SkillChanges {
			condLow := strings.ToLower(strings.TrimSpace(sc.Condition))
			fromStr := strings.TrimSpace(fmt.Sprint(sc.From))
			toStr := strings.TrimSpace(sc.To)
			matchesFrom := fromStr == "" || fromStr == "-" || strings.EqualFold(fromStr, skillName)

			switch {
			case condLow == "nextskill":
				if mob.LastSkillName != "" && strings.EqualFold(fromStr, mob.LastSkillName) && toStr != "" {
					if toStr == "-" {
						skillName = ""
					} else {
						skillName = toStr
					}
				}
			case condLow == "hplow_changeorder":
				thresh := asPermilleInt(sc.Value)
				if thresh > 0 && thresh <= 100 {
					thresh *= 10
				}
				if thresh > 0 && hpPermille <= thresh && seqIdx >= 0 && asPermilleInt(sc.From) == seqIdx && toStr != "" {
					if toStr == "-" {
						skillName = ""
					} else {
						skillName = toStr
					}
				}
			case strings.Contains(condLow, "hp"):
				thresh := asPermilleInt(sc.Value)
				if thresh > 0 && thresh <= 100 {
					thresh *= 10
				}
				if thresh > 0 && hpPermille <= thresh && matchesFrom && toStr != "" {
					if toStr == "-" {
						skillName = ""
					} else {
						skillName = toStr
					}
				}
			case strings.Contains(condLow, "targetstate"):
				// Zone.exe ShineMob::sm_SkillExchange_TargetState (0x004BB390)
				valStr := strings.TrimSpace(fmt.Sprint(sc.Value))
				if valStr != "" && valStr != "-" && matchesFrom && target != nil {
					hasState := false
					for _, st := range target.ActiveStates {
						if st != nil && strings.EqualFold(st.Name, valStr) {
							hasState = true
							break
						}
					}
					if hasState && toStr != "" {
						if toStr == "-" {
							skillName = ""
						} else {
							skillName = toStr
						}
					}
				}
			case strings.Contains(condLow, "outofrange"):
				// Zone.exe ShineMob::sm_SkillExchange_OutOfRange (0x004BAEF0)
				if dist > effRange && matchesFrom {
					if toStr == "-" || toStr == "" {
						skillName = ""
					} else {
						skillName = toStr
					}
				}
			}
		}
		mob.LastSkillName = skillName
	}
	minWC := mob.MinWC
	maxWC := mob.MaxWC
	minMA := mob.MinMA
	maxMA := mob.MaxMA
	th := mob.TH
	mh := mob.MH
	atkSpd := mob.AttackSpeed
	atkType := 0
	var staName string
	var staStrength, staRate, aggroInit uint16
	if mob.Template != nil && mob.Template.StaName != "" {
		staName = mob.Template.StaName
		staStrength = uint16(mob.Template.StaStrength)
		staRate = uint16(mob.Template.StaRate)
	}
	// Paridad Zone.exe ShineMob::so_mob_SelectWeapon (0x004AB8AA): si MobAttackSequence
	// no eligió una skill específica, seleccionar arma/skill de MobWeapon.shn por BlastRate y SP disponible.
	if skillName == "" && mob.Template != nil && len(mob.Template.Weapons) > 0 {
		if wIdx, we := mob.SelectWeaponWithCatalog(now, ds); we != nil {
			if we.Skill != "" {
				skillName = we.Skill
			}
			atkType = we.AtkType
			if we.MinWC > 0 || we.MaxWC > 0 {
				minWC = we.MinWC
				maxWC = we.MaxWC
			}
			if we.MinMA > 0 || we.MaxMA > 0 {
				minMA = we.MinMA
				maxMA = we.MaxMA
			}
			if we.TH > 0 {
				th = uint32(we.TH)
			}
			if we.MH > 0 {
				mh = uint32(we.MH)
			}
			if we.AtkSpd > 0 {
				atkSpd = we.AtkSpd
			}
			if we.StaName != "" {
				staName = we.StaName
				staStrength = we.StaStrength
				staRate = we.StaRate
			}
			aggroInit = we.AggroInitialize
			if we.AtkDly > 0 {
				if mob.WeaponCooldowns == nil {
					mob.WeaponCooldowns = make(map[int]time.Time)
				}
				mob.WeaponCooldowns[wIdx] = now.Add(time.Duration(we.AtkDly) * time.Millisecond)
			}
		}
	}
	if atkSpd == 0 {
		atkSpd = 1000
	}

	mob.mu.Unlock()

	var skillDef *MobSkillDef
	if skillName != "" && cat != nil {
		skillDef = cat.SkillsByInx[strings.ToLower(skillName)]
	}

	// Emisión de inicio de swing o skill
	swingStart := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SWING_START_CMD)
	swingStart.WriteUint16(mob.Handle)
	swingStart.WriteUint16(target.MapObjectID)
	swingStart.WriteUint8(1)
	swingStart.WriteUint16(atkSpd)
	swingStart.WriteUint8(1)
	swingStart.WriteUint8(1)
	m.Broadcast(swingStart, 0)

	// Determinar ataque mágico (enum ATKTYPE AT_MAGIC = 2) vs físico y skill oficial de ActiveSkill.shn
	var activeSkill *SkillDef
	if skillName != "" && ds != nil && ds.SkillCatalog != nil {
		activeSkill = ds.SkillCatalog.GetByInx(skillName)
	}
	isMagic := atkType == 2 || ((minMA > 0 || maxMA > 0) && maxWC == 0) || (activeSkill != nil && activeSkill.IsMagical())
	ruleKind := ROENormalPY
	if isMagic {
		ruleKind = ROENormalMA
		if activeSkill != nil || skillDef != nil {
			ruleKind = ROEMagicalSkill
		}
	} else if activeSkill != nil || skillDef != nil {
		ruleKind = ROEPhysicalSkill
	}

	// Parámetros efectivos de arma/skill del mob para roe_engine.go (MobWeapon.shn + MobSkillDef)
	var overrideMin, overrideMax, overrideHit int
	if isMagic {
		overrideMin, overrideMax = mob.EffectiveMA(minMA, maxMA)
		overrideHit = mob.EffectiveTH(mh)
		if activeSkill == nil && skillDef != nil && skillDef.MaxMA > 0 {
			overrideMin += int(skillDef.MinMA)
			overrideMax += int(skillDef.MaxMA)
		}
	} else {
		overrideMin, overrideMax = mob.EffectiveWC(minWC, maxWC)
		overrideHit = mob.EffectiveTH(th)
		if activeSkill == nil && skillDef != nil && skillDef.MaxWC > 0 {
			overrideMin += int(skillDef.MinWC)
			overrideMax += int(skillDef.MaxWC)
		}
	}
	// Evaluación unificada 1:1 sobre RulesOfEngagement (roe_engine.go):
	// HitRate, ShieldBlock, IsDamageImmune, Crit 2.0x (derivado de Mob.Dex sin hack -50), roe_CriticalStun (0x133),
	// DamageByAngle, so_ply_DecreaseDmgPassiveSkill, DamageLvGapEVP.shn, AbDmgDownRate, RangeIntercept y LastDmgRatio.
	res := ROEEvaluate(ruleKind, ROEArg{
		Attacker:       mob,
		Defender:       target,
		Skill:          activeSkill,
		AngleDeg:       -1,
		OverrideMinAtk: overrideMin,
		OverrideMaxAtk: overrideMax,
		OverrideHit:    overrideHit,
	}, ds)

	if res.IsMissed || res.IsBlocked {
		var curHP uint32
		if target.Char != nil {
			curHP = uint32(target.Char.CurHP)
		}
		emitSwingDamage(m, mob, target, mob.Handle, target.MapObjectID, 0, curHP, false, true, false, 1)
		return
	}

	if res.AbsorbToHeal && target.Char != nil {
		target.Char.CurHP += res.Damage
		if target.Char.CurHP > target.MaxHP {
			target.Char.CurHP = target.MaxHP
		}
		if target.Client != nil {
			hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
			hpCmd.WriteUint32(uint32(target.Char.CurHP))
			hpCmd.WriteUint16(target.NextHPChangeOrder())
			_ = target.Client.SendPacket(hpCmd)
		}
		return
	}

	dmg := res.Damage
	isCrit := res.IsCrit
	if res.IsImmune {
		dmg = 0
		isCrit = false
	}

	m.applyMonsterDamageToPlayerROE(mob, target, dmg, isCrit, true)

	// Zone.exe ShineMob::smo_SwingDamage (0x00433A70): roe_CriticalStun, MobWeapon.StaName/StaStrength/StaRate,
	// AbStates de la ActiveSkill del mob (con el MOB como caster real, NO el target!) y AggroInitialize.
	m.mu.RLock()
	h := m.handler
	m.mu.RUnlock()
	if h != nil {
		if target.State != 3 {
			h.ApplyCriticalStunIfTriggered(m, mob, target, res)
		}
		applyMobAbState := func(abName string, str int) {
			abID, dur, def, sub, ok := h.resolveAbStateInfo(abName, str)
			if !ok {
				return
			}
			isBuff := IsAbStateDefBuff(def)
			if h.applyOneAbStateToPlayerWithContext(nil, target, abID, abName, str, dur, isBuff, def, sub, EF_JUSTENCHANTSWING, 0) {
				if st := target.GetAbState(abID); st != nil {
					st.CasterHandle = mob.Handle
					st.CasterLevel = mob.Level
					_, mobWC := mob.EffectiveWC(minWC, maxWC)
					_, mobMA := mob.EffectiveMA(minMA, maxMA)
					st.CasterWC = mobWC
					st.CasterMA = mobMA
					if mobMA > mobWC {
						st.CasterAttackPower = mobMA
					} else {
						st.CasterAttackPower = mobWC
					}
				}
			}
		}
		if staName != "" && staRate > 0 && rand.Intn(1000) < int(staRate) {
			str := int(staStrength)
			if str <= 0 {
				str = 1
			}
			applyMobAbState(staName, str)
		}
		if activeSkill != nil {
			for _, ab := range activeSkill.AbStates {
				if ab.Name == "" || ab.SucRate <= 0 {
					continue
				}
				if rand.Intn(1000) < ab.SucRate {
					str := ab.Strength
					if str <= 0 {
						str = 1
					}
					applyMobAbState(ab.Name, str)
				}
			}
		}
	}
	if aggroInit > 0 && rand.Intn(1000) < int(aggroInit) {
		mob.RemoveAggroTarget(target.MapObjectID)
	}
}

func (m *ZoneMap) applyMonsterDamageToPlayer(mob *ZoneMonster, target *ZonePlayer, dmg int, isCrit bool) {
	m.applyMonsterDamageToPlayerROE(mob, target, dmg, isCrit, false)
}

func (m *ZoneMap) applyMonsterDamageToPlayerROE(mob *ZoneMonster, target *ZonePlayer, dmg int, isCrit bool, roeApplied bool) {
	if target == nil || target.Char == nil || dmg < 0 {
		return
	}
	if dmg == 0 && !roeApplied {
		return
	}
	if target.State == 3 {
		// Ya muerto: no re-matar (evita DEADMENU duplicados y REVIVE_REQ repetidos).
		if mob != nil {
			mob.RemoveAggroTarget(target.MapObjectID)
		}
		return
	}
	if target.IsGMImmortal {
		dmg = 0
		isCrit = false
	} else {
		if !roeApplied && target.AbDmgDownRate > 0 {
			dmg = ApplyNormalDamageDown(dmg, target.AbDmgDownRate)
		}
		if dmg > 0 {
			dmg = target.AbsorbDamageWithShield(m, dmg)
		}
	}
	var restHP uint32
	var isDead bool
	if dmg > 0 {
		BreakCaptivateOnDamage(m, target)
		restHP, isDead = ApplyPlayerDamageWithMinHP(target, dmg)
		if target.IsHidden() {
			BreakPlayerHide(m, target)
		}
	} else {
		restHP = uint32(target.Char.CurHP)
		isDead = target.Char.CurHP <= 0
	}

	var attackerH uint16
	var mobID uint16
	if mob != nil {
		attackerH = mob.Handle
		mobID = mob.MobID
	}

	emitSwingDamage(m, mob, target, attackerH, target.MapObjectID, uint16(dmg), restHP, isCrit, false, isDead, 1)

	if isDead && mob != nil && m.handler != nil {
		m.handler.OnPlayerKilledByMobTitles(target, mob)
	}

	// Reflejo de daño (SAA_REFLECTDAMAGE=61) y postura CrossCounter (SS_CROSSCOUNTER=34) contra el mob atacante
	if dmg > 0 && mob != nil {
		if target.AbReflectRate > 0 {
			ApplyReflectionDamage(m, target, mob, dmg)
		}
		if counterDmg, okCC := ConsumeCrossCounter(target, dmg, time.Now()); okCC && counterDmg > 0 {
			mRest, mDead := m.ApplyDamageToMonster(mob, target, counterDmg)
			wireCD := uint16(counterDmg)
			if counterDmg > 0xFFFF {
				wireCD = 0xFFFF
			}
			emitSwingDamage(m, target, mob, target.MapObjectID, mob.Handle, wireCD, mRest, false, false, mDead, 1)
		}
	}

	if mob != nil && target.Pet != nil && m.handler != nil {
		target.Pet.mu.Lock()
		target.Pet.LastOwnerAttackerHandle = mob.Handle
		px, py := target.Pet.X, target.Pet.Y
		petReg := target.Pet.PetRegNum
		target.Pet.mu.Unlock()
		if target.Char != nil && mob.HasPetDamage(target.Char.ID, petReg) {
			mx, my := mob.GetPosition()
			if math.Hypot(float64(mx-int(px)), float64(my-int(py))) <= 140 && rand.Intn(100) < 35 {
				m.handler.DamagePet(m, target, mob.Handle, dmg)
			}
		}
	}

	if target.Client != nil {
		hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
		hpCmd.WriteUint32(restHP)
		hpCmd.WriteUint16(target.NextHPChangeOrder())
		_ = target.Client.SendPacket(hpCmd)
	}

	if isDead {
		if mob != nil {
			mob.RemoveAggroTarget(target.MapObjectID)
		}

		m.mu.RLock()
		h := m.handler
		m.mu.RUnlock()
		ApplyDeathExpLoss(h, target, false)
		sendCharDeadMenu(target)

		if h != nil && h.gameLogDispatcher != nil {
			px, py := target.GetPosition()
			h.gameLogDispatcher.EnqueueType8(8, target.Char.ID, m.MapID, px, py, 0, int(mobID))
		}
	}
}

func stepToward(fx, fy, tx, ty int32, stepDist float64) (int32, int32) {
	dx := float64(tx - fx)
	dy := float64(ty - fy)
	dist := math.Hypot(dx, dy)
	if dist <= stepDist || dist == 0 {
		return tx, ty
	}
	ratio := stepDist / dist
	return fx + int32(math.Round(dx*ratio)), fy + int32(math.Round(dy*ratio))
}

// stopMonsterMovement detiene el desplazamiento visual del mob en el cliente (PROTO_NC_ACT_SOMEONESTOP_CMD 0x2013)
// si estaba caminando/corriendo, evitando que siga interpolando un roam viejo al entrar en combate.
func (m *ZoneMap) stopMonsterMovement(mob *ZoneMonster) bool {
	if m == nil || mob == nil {
		return false
	}
	mob.mu.Lock()
	if !mob.IsMoving {
		mob.mu.Unlock()
		return false
	}
	mob.IsMoving = false
	mx, my := mob.X, mob.Y
	handle := mob.Handle
	mob.mu.Unlock()

	if m.grid != nil {
		stop := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONESTOP_CMD)
		stop.WriteUint16(handle)
		stop.WriteInt32(mx)
		stop.WriteInt32(my)
		m.grid.BroadcastAOI(stop, int(mx), int(my), 0)
	}
	return true
}

// faceMonsterToward actualiza mob.Direct (0..359°) hacia (tx, ty) y, si sendVisualOrient es true y el giro >= 15°,
// emite un micro-paso PROTO_NC_ACT_SOMEONEMOVEWALK_CMD (2u) para que Fiesta.bin rote el modelo 3D hacia el objetivo.
func (m *ZoneMap) faceMonsterToward(mob *ZoneMonster, tx, ty int32, sendVisualOrient bool) {
	if m == nil || mob == nil {
		return
	}
	mob.mu.Lock()
	dx := float64(tx - mob.X)
	dy := float64(ty - mob.Y)
	dist := math.Hypot(dx, dy)
	if dist <= 1.0 {
		mob.mu.Unlock()
		return
	}
	deg := math.Atan2(dx, dy) * 180.0 / math.Pi
	if deg < 0 {
		deg += 360
	}
	newDir := int16(math.Round(deg)) % 360
	diff := math.Abs(float64(newDir - mob.Direct))
	if diff > 180 {
		diff = 360 - diff
	}
	mob.Direct = newDir
	mx, my := mob.X, mob.Y
	handle := mob.Handle
	walkSpeed := mob.WalkSpeed
	mob.mu.Unlock()

	if !sendVisualOrient || diff < 15.0 || m.grid == nil {
		return
	}
	if walkSpeed == 0 {
		walkSpeed = 60
	}
	ox := mx + int32(math.Round((dx/dist)*2.0))
	oy := my + int32(math.Round((dy/dist)*2.0))
	if ox == mx && oy == my {
		return
	}
	facePkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEMOVEWALK_CMD)
	facePkt.WriteUint16(handle)
	facePkt.WriteInt32(mx)
	facePkt.WriteInt32(my)
	facePkt.WriteInt32(ox)
	facePkt.WriteInt32(oy)
	facePkt.WriteUint16(walkSpeed)
	facePkt.WriteUint16(0)
	m.grid.BroadcastAOI(facePkt, int(mx), int(my), 0)
}

func (m *ZoneMap) moveMonsterStep(mob *ZoneMonster, nx, ny int32, speed uint16, running bool) {
	mob.mu.Lock()
	fromX, fromY := mob.X, mob.Y
	if dx, dy := nx-fromX, ny-fromY; dx != 0 || dy != 0 {
		deg := math.Atan2(float64(dx), float64(dy)) * 180.0 / math.Pi
		if deg < 0 {
			deg += 360
		}
		mob.Direct = int16(math.Round(deg)) % 360
	}
	mob.X = nx
	mob.Y = ny
	mob.IsMoving = true
	mob.mu.Unlock()

	if m.grid != nil {
		m.grid.UpdateEntityPosition(mob, int(nx), int(ny))
	}

	op := protocol.PROTO_NC_ACT_SOMEONEMOVEWALK_CMD
	if running {
		op = protocol.PROTO_NC_ACT_SOMEONEMOVERUN_CMD
	}
	pw := protocol.NewPacketWriter(op)
	pw.WriteUint16(mob.Handle)
	pw.WriteInt32(fromX)
	pw.WriteInt32(fromY)
	pw.WriteInt32(nx)
	pw.WriteInt32(ny)
	pw.WriteUint16(speed)
	pw.WriteUint16(0)
	if m.grid != nil {
		m.grid.BroadcastAOI(pw, int(nx), int(ny), 0)
	}
}

// ApplyDamageToMonster aplica daño unificado al monstruo, registra aggro/contribución y dispara su muerte oficial.
func (m *ZoneMap) ApplyDamageToMonster(mob *ZoneMonster, attacker *ZonePlayer, dmg int) (restHP uint32, isDead bool) {
	if mob == nil || dmg <= 0 {
		return 0, false
	}
	var atkHandle uint16
	var charID int
	if attacker != nil {
		atkHandle = attacker.MapObjectID
		if attacker.Char != nil {
			charID = attacker.Char.ID
		}
	}

	mob.mu.Lock()
	if mob.IsDead {
		mob.mu.Unlock()
		return 0, false
	}
	if mob.CurHP <= dmg {
		mob.CurHP = 0
		mob.IsDead = true
		isDead = true
	} else {
		mob.CurHP -= dmg
	}
	restHP = uint32(mob.CurHP)
	mob.NextHPChangeOrder()
	mob.mu.Unlock()

	mob.RecordDamage(atkHandle, charID, dmg)
	if m.IsInstance && attacker != nil && dmg > 0 {
		attacker.IndunDamageDealt += uint64(dmg)
	}

	if isDead {
		m.NotifyObjectDied(atkHandle, mob.Handle)
		m.NotifyMonsterDeath(mob, attacker)
	} else {
		m.stopMonsterMovement(mob)
		if attacker != nil {
			px, py := attacker.GetPosition()
			m.faceMonsterToward(mob, int32(px), int32(py), true)
		}
		m.triggerMobAutoActionOnDamaged(mob, attacker)
		m.EvaluateMobSettingTriggers(mob, attacker, MobSettingEvent{Type: MobSettingEventAttackMob, Now: time.Now()})
		m.checkMobCondition(mob)
		m.BroadcastMobChat(mob, "Damaged")
		for _, p := range m.GetPlayers() {
			if p != nil && p.Client != nil && p.TargetHandle == mob.Handle {
				sendTargetInfoWithSecondary(p.Client, m, mob.Handle)
			}
		}
	}
	return restHP, isDead
}

// triggerMobAutoActionOnDamaged replica BossFieldContent::MobAutomaticActionList::maal_MobDamaged
// (Zone.exe @ 0x005D4C40, invocada desde ShineMob::so_DamagedBy+0x19B):
// para reglas de MobAutoAction.shn con ActionType == 1 (ApplyAbState), evalúa
// rand(1000) < EffectRate y dist^2 < Range^2, aplicando StateInx (con Strength) al atacante.
func (m *ZoneMap) triggerMobAutoActionOnDamaged(mob *ZoneMonster, attacker *ZonePlayer) {
	if m == nil || mob == nil || attacker == nil {
		return
	}
	m.mu.RLock()
	h := m.handler
	m.mu.RUnlock()
	if h == nil || h.dataStore == nil || h.dataStore.MobCatalog == nil {
		return
	}
	rules := h.dataStore.MobCatalog.AutoActions[strings.ToLower(mob.InxName)]
	if len(rules) == 0 {
		return
	}
	mx, my := mob.GetPosition()
	px, py := attacker.GetPosition()
	dx := int64(px - mx)
	dy := int64(py - my)
	distSq := dx*dx + dy*dy

	for _, r := range rules {
		if r.ActionType != 1 || r.StateInx == "" {
			continue
		}
		// MobAutoAction.Attack (maal_Load @ 0x005D4B18): Attack == 0 aplica en cualquier daño físico/normal
		if r.Attack != 0 && r.Attack != 1 {
			continue
		}
		if r.EffectRate <= 0 || rand.Intn(1000) >= r.EffectRate {
			continue
		}
		if r.Range > 0 && distSq >= int64(r.Range)*int64(r.Range) {
			continue
		}
		if abID, dur, def, sub, ok := h.resolveAbStateInfo(r.StateInx, r.Strength); ok {
			isBuff := def != nil && def.DispelIndex != 2
			// MobAutoAction.Target: 1 = self (mob), 0x0F (15) u otro = atacante
			if r.Target == 1 {
				mob.mu.Lock()
				if mob.ActiveStates == nil {
					mob.ActiveStates = make(map[uint16]*ActiveAbState)
				}
				mob.ActiveStates[abID] = &ActiveAbState{
					ID:        abID,
					Name:      r.StateInx,
					Level:     r.Strength,
					Duration:  dur,
					ExpiresAt: time.Now().Add(dur),
					IsBuff:    isBuff,
					IsDebuff:  !isBuff,
				}
				mob.mu.Unlock()
			} else {
				h.applyOneAbStateToPlayer(attacker, abID, r.StateInx, r.Strength, dur, isBuff, sub)
			}
		}
	}
}

// checkMobCondition replica ShineMob::so_mob_CheckCondition (Zone.exe @ 0x00554420) y
// ShineMob::so_mob_SetAnimationLevel (Zone.exe @ 0x00553460):
// evalúa las condiciones de MobConditionServer.shn en orden secuencial según AnimationLevel
// y difunde PROTO_NC_ACT_ANIMATION_LEVEL_CHANGE_CMD (0x2076, 3B: handle uint16 + aniLv uint8).
func (m *ZoneMap) checkMobCondition(mob *ZoneMonster) {
	if m == nil || mob == nil {
		return
	}
	m.mu.RLock()
	h := m.handler
	m.mu.RUnlock()
	if h == nil || h.dataStore == nil || h.dataStore.MobCatalog == nil {
		return
	}
	conds := h.dataStore.MobCatalog.Conditions[strings.ToLower(mob.InxName)]
	if len(conds) == 0 {
		return
	}
	mob.mu.Lock()
	curLv := int(mob.AnimationLevel)
	if curLv >= len(conds) || mob.MaxHP <= 0 {
		mob.mu.Unlock()
		return
	}
	cond := conds[curLv]
	matched := false
	if cond.MCType == 0 { // HP percentage
		hpPct := (mob.CurHP * 100) / mob.MaxHP
		if hpPct >= cond.MCValueMin && hpPct <= cond.MCValueMax {
			matched = true
		}
	}
	if !matched {
		mob.mu.Unlock()
		return
	}
	mob.AnimationLevel++
	newLv := mob.AnimationLevel
	mx, my := int(mob.X), int(mob.Y)
	handle := mob.Handle
	mob.mu.Unlock()

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_ANIMATION_LEVEL_CHANGE_CMD)
	pw.WriteUint16(handle)
	pw.WriteByte(newLv)
	if m.grid != nil {
		m.grid.BroadcastAOI(pw, mx, my, 0)
	} else {
		m.Broadcast(pw, 0)
	}
}

// NotifyMonsterDeath delega la muerte del monstruo al pipeline completo de EXP, drops, anuncios y títulos.
func (m *ZoneMap) NotifyMonsterDeath(mob *ZoneMonster, killer *ZonePlayer) {
	m.NotifyMonsterDeathAt(mob, killer, time.Now())
}

// NotifyMonsterDeathAt ejecuta NotifyMonsterDeath con timestamp explícito para cálculo determinista de respawn dinámico.
func (m *ZoneMap) NotifyMonsterDeathAt(mob *ZoneMonster, killer *ZonePlayer, now time.Time) {
	if m == nil || mob == nil {
		return
	}
	if m.grid != nil {
		m.grid.RemoveEntity(mob.Handle)
	}
	m.BroadcastMobChat(mob, "Dead")
	m.EvaluateMobSettingTriggers(mob, killer, MobSettingEvent{Type: MobSettingEventDie, Now: now})

	m.mu.RLock()
	h := m.handler
	m.mu.RUnlock()

	// Zone.exe @ 0x0056BDEC: (DeadDelayTime*10 + 100) ticks de 100ms = 10s antes de som_FreeObject (0x1C0E BRIEFINFODELETE)
	// Zone.exe @ 0x004B54FA: MobBreeder::mb_Routine ajusta el intervalo dinámico con DeltaSecs/Deltas y KillNum.
	mob.mu.Lock()
	mob.AIState = MobAIDead
	mob.IsMoving = false
	delaySec := 10 + mob.DeadDelayTime
	if delaySec < 0 {
		delaySec = 0
	}
	mob.CorpseDeleteAt = now.Add(time.Duration(delaySec) * time.Second)
	regenSec := mob.computeDynamicRespawnSecLocked(now)
	if regenSec < 0 {
		mob.RespawnTime = time.Time{}
	} else {
		// Zone.exe @ 0x004B54E0..0x004B5560 (MobBreeder::mb_Routine):
		// el timer de respawn (mb_CurRegenSec * 10 ticks) arranca recién cuando som_GetObject devuelve NULL
		// (después de los 10s + DeadDelayTime del cadáver en 0x0056BDEC).
		mob.RespawnTime = mob.CorpseDeleteAt.Add(time.Duration(regenSec) * time.Second)
	}
	mob.mu.Unlock()

	if h != nil {
		h.HandleMonsterDeath(m, mob, killer)
		h.RecordKQMobKillWithMob(m, mob, killer) // exe: 0x00499FF0 (KQContributeList::kqcl_SendMobKill + MobInfoServer.KQKillPoint)
	}
}
