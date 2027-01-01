package lua

import (
	"fmt"
	"math"
	"math/rand"
	"sync"

	glua "github.com/yuin/gopher-lua"
)

// ScenarioExtendedBridge extiende opcionalmente WorldBridge para conectar el runtime Lua
// con los paquetes NC_SCENARIO (Dept 27), data/Script/*.json y operaciones avanzadas de entidades.
type ScenarioExtendedBridge interface {
	GetScriptString(tableName, key string) string
	ScenarioLight(mapName string, r, g, b, intensity int)
	ScenarioFog(mapName string, fogType int, depth float64)
	ScenarioCameraMove(handle uint32, camX, camY, camZ float64)
	ScenarioNPCChat(handle uint32, msg string)
	ScenarioDialog(handle uint32, speaker, msg string)
	ScenarioHideOtherPlayer(handle uint32, hide bool)
	ScenarioTopView(handle uint32, enable bool)
	ScenarioDirectionalArrow(handle uint32, x, y int, show bool)
	ScenarioEffectTimer(mapName string, effectID, sec int)
	ScenarioBriefEffect(mapName, effectName string, x, y float64)
	ScenarioMapMark(handle uint32, groupID, x, y, keepSec int)
	ScenarioMapObjectControl(mapName, objName string, state int)
	GetMobIDByInx(mobInx string) uint32
	GetNPCHandleByInx(mapName, mobInx string) uint32
	GetItemIndexByInx(itemInx string) uint32
	UseMoney(handle uint32, amount int64) bool
	RevivalAll(mapName string)
	DePolymorph(handle uint32)
	ClassChangeOpen(handle uint32)
	LevelUp(handle uint32)
	FreeStatInit(handle uint32)
	GetTargetHandle(handle uint32) uint32
	ClearTarget(handle uint32)
	GetNearObjects(mapName string, x, y, radius float64, objType int) []uint32
	CountAliveMobs(mapName, mobInx string) int
	CompleteQuestScenario(handle uint32, scenarioID uint16)
	RemoveAbnormalStateByName(handle uint32, staName string)
	BanFromArea(mapName, areaName string)
}

var (
	signalStoreMu sync.Mutex
	signalStore   = make(map[string]int)
)

// registerExtendedScenarioAndLegacyAPIs conecta los stubs P0/P1 con ScenarioExtendedBridge,
// implementa SendSignal/WaitSignal, y registra las 24 globales de data/LuaScript/ y las 19 C-APIs de MobBehaviorDescript.
func registerExtendedScenarioAndLegacyAPIs(L *glua.LState, e *Engine) {
	ext := func() ScenarioExtendedBridge {
		if b, ok := e.bridge.(ScenarioExtendedBridge); ok {
			return b
		}
		return nil
	}

	// --- Conexión real de data/Script/*.json ---
	L.SetGlobal("cGetScriptString", L.NewFunction(func(L *glua.LState) int {
		tbl := L.OptString(1, "")
		key := L.OptString(2, "")
		if eb := ext(); eb != nil {
			L.Push(glua.LString(eb.GetScriptString(tbl, key)))
			return 1
		}
		L.Push(glua.LString(""))
		return 1
	}))

	// --- Señales síncronas para JobChange1.lua / JobChange2-1.lua ---
	L.SetGlobal("SendSignal", L.NewFunction(func(L *glua.LState) int {
		name := L.OptString(1, "")
		if name != "" {
			signalStoreMu.Lock()
			signalStore[name]++
			signalStoreMu.Unlock()
		}
		return 0
	}))
	L.SetGlobal("WaitSignal", L.NewFunction(func(L *glua.LState) int {
		name := L.OptString(1, "")
		signalStoreMu.Lock()
		fired := signalStore[name] > 0
		if fired {
			signalStore[name]--
		}
		signalStoreMu.Unlock()
		L.Push(glua.LBool(fired))
		return 1
	}))

	// --- Reemplazo de stubs P0/P1 de entidades, progresión, ítems y NC_SCENARIO ---
	L.SetGlobal("cGetMobID", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			L.Push(glua.LNumber(eb.GetMobIDByInx(L.OptString(1, ""))))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cMobIDFind", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			L.Push(glua.LNumber(eb.GetMobIDByInx(L.OptString(1, ""))))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cGetNPCHandle", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			L.Push(glua.LNumber(eb.GetNPCHandleByInx(L.OptString(1, ""), L.OptString(2, ""))))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cGetItemIndex", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			L.Push(glua.LNumber(eb.GetItemIndexByInx(L.OptString(1, ""))))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cUseMoney", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			L.Push(glua.LBool(eb.UseMoney(uint32(L.OptInt(1, 0)), int64(L.OptInt(2, 0)))))
			return 1
		}
		L.Push(glua.LBool(false))
		return 1
	}))
	L.SetGlobal("cRevivalAll", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.RevivalAll(L.OptString(1, ""))
		}
		return 0
	}))
	L.SetGlobal("cDePolymorph", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.DePolymorph(uint32(L.OptInt(1, 0)))
		}
		return 0
	}))
	L.SetGlobal("cClassChangeOpen", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ClassChangeOpen(uint32(L.OptInt(1, 0)))
		}
		return 0
	}))
	L.SetGlobal("cLevelUp", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.LevelUp(uint32(L.OptInt(1, 0)))
		}
		return 0
	}))
	freeStatFn := L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.FreeStatInit(uint32(L.OptInt(1, 0)))
		}
		return 0
	})
	L.SetGlobal("cFreeStatInit", freeStatFn)
	L.SetGlobal("cfreestatinit", freeStatFn)
	L.SetGlobal("cTargetHandle", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			L.Push(glua.LNumber(eb.GetTargetHandle(uint32(L.OptInt(1, 0)))))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cTargetChangeNull", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ClearTarget(uint32(L.OptInt(1, 0)))
		}
		return 0
	}))
	L.SetGlobal("cGetNearObjListByCoord", L.NewFunction(func(L *glua.LState) int {
		tbl := L.NewTable()
		if eb := ext(); eb != nil {
			ids := eb.GetNearObjects(L.OptString(1, ""), float64(L.OptNumber(2, 0)), float64(L.OptNumber(3, 0)), float64(L.OptNumber(4, 500)), L.OptInt(5, 0))
			for i, id := range ids {
				tbl.RawSetInt(i+1, glua.LNumber(id))
			}
		}
		L.Push(tbl)
		return 1
	}))
	L.SetGlobal("cGetNearestObjByCoord", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			ids := eb.GetNearObjects(L.OptString(1, ""), float64(L.OptNumber(2, 0)), float64(L.OptNumber(3, 0)), float64(L.OptNumber(4, 500)), L.OptInt(5, 0))
			if len(ids) > 0 {
				L.Push(glua.LNumber(ids[0]))
				return 1
			}
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cFindNearPlayer", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			x, y, mName, ok := e.bridge.GetObjectCoord(uint32(L.OptInt(1, 0)))
			if ok {
				ids := eb.GetNearObjects(mName, x, y, float64(L.OptNumber(2, 500)), 2)
				if len(ids) > 0 {
					L.Push(glua.LNumber(ids[0]))
					return 1
				}
			}
		}
		L.Push(glua.LNumber(0))
		return 1
	}))

	// --- NC_SCENARIO C-APIs ---
	L.SetGlobal("cMapFog", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioFog(L.OptString(1, ""), L.OptInt(2, 0), float64(L.OptNumber(3, 0)))
		}
		return 0
	}))
	L.SetGlobal("cMapMark", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioMapMark(uint32(L.OptInt(1, 0)), L.OptInt(2, 0), L.OptInt(3, 0), L.OptInt(4, 0), L.OptInt(5, 10))
		}
		return 0
	}))
	L.SetGlobal("cMapObjectControl", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioMapObjectControl(L.OptString(1, ""), L.OptString(2, ""), L.OptInt(3, 0))
		}
		return 0
	}))
	L.SetGlobal("cTopView", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioTopView(uint32(L.OptInt(1, 0)), L.OptInt(2, 1) != 0)
		}
		return 0
	}))
	L.SetGlobal("cDirectionalArrow", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioDirectionalArrow(uint32(L.OptInt(1, 0)), L.OptInt(2, 0), L.OptInt(3, 0), true)
		}
		return 0
	}))
	L.SetGlobal("cDelDirectionalArrow", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioDirectionalArrow(uint32(L.OptInt(1, 0)), 0, 0, false)
		}
		return 0
	}))
	L.SetGlobal("cHideOtherPlayer", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioHideOtherPlayer(uint32(L.OptInt(1, 0)), L.OptInt(2, 1) != 0)
		}
		return 0
	}))
	L.SetGlobal("cEffectTimer", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioEffectTimer(L.OptString(1, ""), L.OptInt(2, 0), L.OptInt(3, 0))
		}
		return 0
	}))
	npcChatFn := L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioNPCChat(uint32(L.OptInt(1, 0)), L.OptString(2, ""))
		}
		return 0
	})
	L.SetGlobal("cNPCChat", npcChatFn)
	L.SetGlobal("cNPCChatTest", npcChatFn)
	L.SetGlobal("cMobChat", npcChatFn)
	L.SetGlobal("cMobDialog", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioDialog(uint32(L.OptInt(1, 0)), L.OptString(2, ""), L.OptString(3, ""))
		}
		return 0
	}))

	// --- 24 funciones globales llamadas por data/LuaScript/ (OXField, JobChange1, JobChange2-1, Monkey, PetBase) ---
	L.SetGlobal("RegisterAdminCommand", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "admin:"+L.OptString(1, ""), L.OptString(2, ""))
		return 0
	}))
	L.SetGlobal("SendChatMessage", L.NewFunction(func(L *glua.LState) int {
		e.bridge.Notice(L.OptString(2, L.OptString(1, "")))
		return 0
	}))
	L.SetGlobal("BroadcastBriefEffect", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioBriefEffect(L.OptString(1, ""), L.OptString(2, ""), float64(L.OptNumber(3, 0)), float64(L.OptNumber(4, 0)))
		}
		return 0
	}))
	L.SetGlobal("SpawnEffect", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioBriefEffect(e.bridge.GetMapName(), L.OptString(1, ""), float64(L.OptNumber(2, 0)), float64(L.OptNumber(3, 0)))
		}
		return 0
	}))
	L.SetGlobal("BanFromArea", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.BanFromArea(L.OptString(1, ""), L.OptString(2, ""))
		}
		return 0
	}))
	L.SetGlobal("GetPlayerClass", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LNumber(e.bridge.GetBaseClass(uint32(L.OptInt(1, 0)))))
		return 1
	}))
	L.SetGlobal("SendNPCChat", npcChatFn)
	L.SetGlobal("RemoveAbnormalStateFromGroup", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.RemoveAbnormalStateByName(uint32(L.OptInt(1, 0)), L.OptString(2, ""))
		}
		return 0
	}))
	L.SetGlobal("RemoveAbnormalState", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.RemoveAbnormalStateByName(uint32(L.OptInt(1, 0)), L.OptString(2, ""))
		}
		return 0
	}))
	L.SetGlobal("SetMapLight", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioLight(L.OptString(1, ""), L.OptInt(2, 255), L.OptInt(3, 255), L.OptInt(4, 255), L.OptInt(5, 100))
		}
		return 0
	}))
	L.SetGlobal("SetMapFog", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioFog(L.OptString(1, ""), L.OptInt(2, 0), float64(L.OptNumber(3, 0)))
		}
		return 0
	}))
	L.SetGlobal("WaitMs", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioWait(L.OptInt(1, 0) / 1000)
		return 0
	}))
	L.SetGlobal("SetAggro", L.NewFunction(func(L *glua.LState) int {
		e.bridge.AggroSet(uint32(L.OptInt(1, 0)), uint32(L.OptInt(2, 0)), L.OptInt(3, 100))
		return 0
	}))
	L.SetGlobal("CompleteQuestScenario", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.CompleteQuestScenario(uint32(L.OptInt(1, 0)), uint16(L.OptInt(2, 0)))
		}
		return 0
	}))
	L.SetGlobal("GetCircularScatter", L.NewFunction(func(L *glua.LState) int {
		cx := float64(L.OptNumber(1, 0))
		cy := float64(L.OptNumber(2, 0))
		r := float64(L.OptNumber(3, 100))
		ang := rand.Float64() * 2 * math.Pi
		dist := rand.Float64() * r
		L.Push(glua.LNumber(cx + math.Cos(ang)*dist))
		L.Push(glua.LNumber(cy + math.Sin(ang)*dist))
		return 2
	}))
	L.SetGlobal("ChangeToNPC", L.NewFunction(func(L *glua.LState) int {
		h := uint32(L.OptInt(1, 0))
		npcInx := L.OptString(2, "")
		x, y, mName, _ := e.bridge.GetObjectCoord(h)
		e.bridge.NPCVanish(h)
		newH := e.bridge.SpawnNamedNPC(mName, npcInx, x, y, 0, 100)
		L.Push(glua.LNumber(newH))
		return 1
	}))
	L.SetGlobal("ExchangeToMob", L.NewFunction(func(L *glua.LState) int {
		h := uint32(L.OptInt(1, 0))
		mobInx := L.OptString(2, "")
		x, y, mName, _ := e.bridge.GetObjectCoord(h)
		e.bridge.NPCVanish(h)
		if fb, ok := e.bridge.(LuaFieldRuntimeBridge); ok {
			L.Push(glua.LNumber(fb.MobRegenXYByName(mName, mobInx, x, y, 0, 0)))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("ClearInterrupts", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(L.OptString(1, ""), "__clear__", "")
		return 0
	}))
	L.SetGlobal("CountAliveMobs", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			L.Push(glua.LNumber(eb.CountAliveMobs(L.OptString(1, ""), L.OptString(2, ""))))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("RemoveItem", L.NewFunction(func(L *glua.LState) int {
		removed := e.bridge.InvenItemDestroy(uint32(L.OptInt(1, 0)), L.OptString(2, ""), L.OptInt(3, 1))
		L.Push(glua.LNumber(removed))
		return 1
	}))
	L.SetGlobal("SetScenarioCode", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(L.OptString(1, ""), "scenario_code", fmt.Sprintf("%d", L.OptInt(2, 0)))
		return 0
	}))
	L.SetGlobal("SetHP", L.NewFunction(func(L *glua.LState) int {
		e.bridge.SetObjectHP(uint32(L.OptInt(1, 0)), int32(L.OptInt(2, 1)))
		return 0
	}))
	L.SetGlobal("GetMaxHP", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LNumber(e.bridge.GetObjectHP(uint32(L.OptInt(1, 0)))))
		return 1
	}))
	L.SetGlobal("Debug", L.NewFunction(func(L *glua.LState) int {
		return 0
	}))

	// --- 19 C-APIs llamadas por data/MobBehaviorDescript/ ---
	L.SetGlobal("cWhoIsTarget", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			L.Push(glua.LNumber(eb.GetTargetHandle(uint32(L.OptInt(1, 0)))))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cGetName", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LString(e.bridge.GetPlayerName(uint32(L.OptInt(1, 0)))))
		return 1
	}))
	L.SetGlobal("cPermillage", L.NewFunction(func(L *glua.LState) int {
		rate := L.OptInt(1, 0)
		L.Push(glua.LBool(rand.Intn(1000) < rate))
		return 1
	}))
	L.SetGlobal("cChat", npcChatFn)
	L.SetGlobal("cWhoKillMe", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LNumber(e.bridge.GetWhoKillMe(uint32(L.OptInt(1, 0)))))
		return 1
	}))
	L.SetGlobal("cMobRegen", L.NewFunction(func(L *glua.LState) int {
		mobInx := L.OptString(1, "")
		x := float64(L.OptNumber(2, 0))
		y := float64(L.OptNumber(3, 0))
		if fb, ok := e.bridge.(LuaFieldRuntimeBridge); ok && mobInx != "" {
			L.Push(glua.LNumber(fb.MobRegenXYByName(e.bridge.GetMapName(), mobInx, x, y, 0, 0)))
			return 1
		}
		L.Push(glua.LNumber(e.bridge.MobRegenXY(uint32(L.OptInt(1, 0)), e.bridge.GetMapName(), x, y, 0)))
		return 1
	}))
	L.SetGlobal("cMobSummon", L.NewFunction(func(L *glua.LState) int {
		mobInx := L.OptString(1, "")
		x := float64(L.OptNumber(2, 0))
		y := float64(L.OptNumber(3, 0))
		if fb, ok := e.bridge.(LuaFieldRuntimeBridge); ok && mobInx != "" {
			L.Push(glua.LNumber(fb.MobRegenXYByName(e.bridge.GetMapName(), mobInx, x, y, 0, 0)))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cMyHandle", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LNumber(L.OptInt(1, 0)))
		return 1
	}))
	L.SetGlobal("cMyName", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LString(e.bridge.GetPlayerName(uint32(L.OptInt(1, 0)))))
		return 1
	}))
	L.SetGlobal("cCurrentHP", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LNumber(e.bridge.GetObjectHP(uint32(L.OptInt(1, 0)))))
		return 1
	}))
	L.SetGlobal("cCurrentMap", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LString(e.bridge.GetMapName()))
		return 1
	}))
	L.SetGlobal("cHowManyMob", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			L.Push(glua.LNumber(eb.CountAliveMobs(e.bridge.GetMapName(), L.OptString(1, ""))))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cKQRestMinute", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LNumber(e.bridge.GetKQLimitSecond(e.bridge.GetMapName()) / 60))
		return 1
	}))
	L.SetGlobal("cBroadcast", L.NewFunction(func(L *glua.LState) int {
		e.bridge.Notice(L.OptString(1, ""))
		return 0
	}))
	L.SetGlobal("cEndOfEvent", L.NewFunction(func(L *glua.LState) int {
		e.bridge.EndOfKingdomQuest(L.OptInt(1, 1) != 0)
		return 0
	}))
	L.SetGlobal("cMapClear", L.NewFunction(func(L *glua.LState) int {
		if fb, ok := e.bridge.(LuaFieldRuntimeBridge); ok {
			fb.VanishAll(e.bridge.GetMapName(), "")
		}
		return 0
	}))
	L.SetGlobal("cWaitSec", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioWait(L.OptInt(1, 0))
		return 0
	}))
	L.SetGlobal("cShout", L.NewFunction(func(L *glua.LState) int {
		e.bridge.SomebodyShout(uint32(L.OptInt(1, 0)), L.OptString(2, ""))
		return 0
	}))
	L.SetGlobal("cRetRate", L.NewFunction(func(L *glua.LState) int {
		rate := L.OptInt(1, 0)
		L.Push(glua.LBool(rand.Intn(100) < rate))
		return 1
	}))

	// --- Cierre de todos los stubs secundarios restantes de apis.go ---
	L.SetGlobal("cGetRunSpeed", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LNumber(e.bridge.PetGetRunSpeed(uint32(L.OptInt(1, 0)))))
		return 1
	}))
	L.SetGlobal("cGetWalkSpeed", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LNumber(e.bridge.PetGetWalkSpeed(uint32(L.OptInt(1, 0)))))
		return 1
	}))
	L.SetGlobal("cGetMoveState", L.NewFunction(func(L *glua.LState) int {
		if e.bridge.IsMovable(uint32(L.OptInt(1, 0))) {
			L.Push(glua.LNumber(1))
		} else {
			L.Push(glua.LNumber(0))
		}
		return 1
	}))
	L.SetGlobal("cGetTargetList", L.NewFunction(func(L *glua.LState) int {
		tbl := L.NewTable()
		if eb := ext(); eb != nil {
			if tgt := eb.GetTargetHandle(uint32(L.OptInt(1, 0))); tgt != 0 {
				tbl.RawSetInt(1, glua.LNumber(tgt))
			}
		}
		L.Push(tbl)
		return 1
	}))
	L.SetGlobal("cGetAreaObject", L.NewFunction(func(L *glua.LState) int {
		mapName := L.OptString(1, e.bridge.GetMapName())
		areaName := L.OptString(2, "")
		objType := L.OptInt(3, 0)
		if eb := ext(); eb != nil {
			for _, id := range eb.GetNearObjects(mapName, 0, 0, 100000, objType) {
				if x, y, _, ok := e.bridge.GetObjectCoord(id); ok && e.bridge.IsInArea(areaName, x, y) {
					L.Push(glua.LNumber(id))
					return 1
				}
			}
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cGetAreaObjectList", L.NewFunction(func(L *glua.LState) int {
		tbl := L.NewTable()
		mapName := L.OptString(1, e.bridge.GetMapName())
		areaName := L.OptString(2, "")
		objType := L.OptInt(3, 0)
		if eb := ext(); eb != nil {
			idx := 1
			for _, id := range eb.GetNearObjects(mapName, 0, 0, 100000, objType) {
				if x, y, _, ok := e.bridge.GetObjectCoord(id); ok && e.bridge.IsInArea(areaName, x, y) {
					tbl.RawSetInt(idx, glua.LNumber(id))
					idx++
				}
			}
		}
		L.Push(tbl)
		return 1
	}))
	L.SetGlobal("cIsNoAttacOrNoMove", L.NewFunction(func(L *glua.LState) int {
		h := uint32(L.OptInt(1, 0))
		L.Push(glua.LBool(e.bridge.IsObjectDead(h) || !e.bridge.IsMovable(h)))
		return 1
	}))
	L.SetGlobal("cAddCharacterTitle", L.NewFunction(func(L *glua.LState) int {
		e.bridge.SendGameLogDataType5(e.bridge.GetCharNo(uint32(L.OptInt(1, 0))), L.OptInt(2, 0), L.OptInt(3, 1))
		return 0
	}))
	L.SetGlobal("cCharTitleAddValue", L.NewFunction(func(L *glua.LState) int {
		e.bridge.SendGameLogDataType5(e.bridge.GetCharNo(uint32(L.OptInt(1, 0))), L.OptInt(2, 0), L.OptInt(3, 1))
		return 0
	}))
	L.SetGlobal("cPartyJoin", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "party_join", fmt.Sprintf("%d:%d", L.OptInt(1, 0), L.OptInt(2, 0)))
		return 0
	}))
	L.SetGlobal("cPartyLeave", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "party_leave", fmt.Sprintf("%d", L.OptInt(1, 0)))
		return 0
	}))
	L.SetGlobal("cTriggerRegist", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(L.OptString(1, e.bridge.GetMapName()), "trigger:"+L.OptString(2, ""), L.OptString(3, ""))
		return 0
	}))
	L.SetGlobal("cWaitIdle", L.NewFunction(func(L *glua.LState) int {
		e.bridge.MoveStop(uint32(L.OptInt(1, 0)))
		return 0
	}))
	L.SetGlobal("cWillMovement", L.NewFunction(func(L *glua.LState) int {
		e.bridge.MoveTo(uint32(L.OptInt(1, 0)), float64(L.OptNumber(2, 0)), float64(L.OptNumber(3, 0)), float64(L.OptNumber(4, 115)))
		return 0
	}))
	L.SetGlobal("cLocationRotate", L.NewFunction(func(L *glua.LState) int {
		e.bridge.Animate(uint32(L.OptInt(1, 0)), L.OptInt(2, 0), false)
		return 0
	}))
	L.SetGlobal("cMagicFieldSpread", L.NewFunction(func(L *glua.LState) int {
		e.bridge.SkillBlast(uint32(L.OptInt(1, 0)), uint16(L.OptInt(2, 0)), float64(L.OptNumber(3, 0)), float64(L.OptNumber(4, 0)))
		return 0
	}))
	L.SetGlobal("cCastingBar", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioEffectTimer(e.bridge.GetMapName(), L.OptInt(1, 0), L.OptInt(2, 1))
		}
		return 0
	}))
	L.SetGlobal("cEffectMsg", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScriptMsg(uint32(L.OptInt(1, 0)), L.OptString(2, ""))
		return 0
	}))
	L.SetGlobal("cEffectMsg_AllInMap", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScriptMsg(0, L.OptString(2, L.OptString(1, "")))
		return 0
	}))
	L.SetGlobal("cStartMsg_AllInMap", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScriptMsg(0, L.OptString(2, L.OptString(1, "")))
		return 0
	}))
	L.SetGlobal("cFindAttackBlockLocate", L.NewFunction(func(L *glua.LState) int {
		x, y, _, _ := e.bridge.GetObjectCoord(uint32(L.OptInt(1, 0)))
		L.Push(glua.LNumber(x))
		L.Push(glua.LNumber(y))
		return 2
	}))
	L.SetGlobal("cMapMark_FieldSight", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioMapMark(0, L.OptInt(2, 0), L.OptInt(3, 0), L.OptInt(4, 0), L.OptInt(5, 10))
		}
		return 0
	}))
	L.SetGlobal("cMapMark_Obj", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			h := uint32(L.OptInt(1, 0))
			x, y, _, _ := e.bridge.GetObjectCoord(h)
			eb.ScenarioMapMark(h, L.OptInt(2, 0), int(x), int(y), L.OptInt(3, 10))
		}
		return 0
	}))
	L.SetGlobal("cSetSightState", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "sight_state", fmt.Sprintf("%d:%d", L.OptInt(1, 0), L.OptInt(2, 0)))
		return 0
	}))
	L.SetGlobal("cRegenGroupActiv", L.NewFunction(func(L *glua.LState) int {
		e.bridge.GroupRegen(uint32(L.OptInt(2, 0)), L.OptString(1, e.bridge.GetMapName()))
		return 0
	}))
	L.SetGlobal("cAggroList", L.NewFunction(func(L *glua.LState) int {
		tbl := L.NewTable()
		if eb := ext(); eb != nil {
			if tgt := eb.GetTargetHandle(uint32(L.OptInt(1, 0))); tgt != 0 {
				tbl.RawSetInt(1, glua.LNumber(tgt))
			}
		}
		L.Push(tbl)
		return 1
	}))
	L.SetGlobal("cAggroListSize", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil && eb.GetTargetHandle(uint32(L.OptInt(1, 0))) != 0 {
			L.Push(glua.LNumber(1))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cFindNearestMobList", L.NewFunction(func(L *glua.LState) int {
		tbl := L.NewTable()
		if eb := ext(); eb != nil {
			x, y, mName, ok := e.bridge.GetObjectCoord(uint32(L.OptInt(1, 0)))
			if ok {
				for i, id := range eb.GetNearObjects(mName, x, y, float64(L.OptNumber(2, 500)), 3) {
					tbl.RawSetInt(i+1, glua.LNumber(id))
				}
			}
		}
		L.Push(tbl)
		return 1
	}))
	L.SetGlobal("cMobWeaponRate", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "mob_weapon_rate", fmt.Sprintf("%d:%d", L.OptInt(1, 0), L.OptInt(2, 100)))
		return 0
	}))
	L.SetGlobal("cMobDetectRange", L.NewFunction(func(L *glua.LState) int {
		h := uint32(L.OptInt(1, 0))
		if e.bridge.IsObjectDead(h) {
			L.Push(glua.LNumber(0))
		} else {
			L.Push(glua.LNumber(300))
		}
		return 1
	}))
	L.SetGlobal("cMobDialog_FileName", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			msg := eb.GetScriptString(L.OptString(2, ""), L.OptString(3, ""))
			if msg == "" {
				msg = L.OptString(3, "")
			}
			eb.ScenarioDialog(uint32(L.OptInt(1, 0)), L.OptString(2, ""), msg)
		}
		return 0
	}))
	L.SetGlobal("cMobDialog_Obj", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioDialog(uint32(L.OptInt(1, 0)), L.OptString(2, ""), L.OptString(3, ""))
		}
		return 0
	}))
	L.SetGlobal("cMobDialog_Range", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioDialog(0, L.OptString(3, ""), L.OptString(4, ""))
		}
		return 0
	}))
	L.SetGlobal("cMobDialog_String", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioDialog(0, L.OptString(1, ""), L.OptString(2, ""))
		}
		return 0
	}))
	L.SetGlobal("cNPCSkillUse", L.NewFunction(func(L *glua.LState) int {
		h := uint32(L.OptInt(1, 0))
		x, y, _, _ := e.bridge.GetObjectCoord(h)
		e.bridge.SkillBlast(h, uint16(L.OptInt(2, 0)), x, y)
		return 0
	}))
	L.SetGlobal("cSetItemDropMobID", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "drop_mob_id", fmt.Sprintf("%d:%s", L.OptInt(1, 0), L.OptString(2, "")))
		return 0
	}))
	L.SetGlobal("cSetMobAttr", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "mob_attr", fmt.Sprintf("%d:%s:%d", L.OptInt(1, 0), L.OptString(2, ""), L.OptInt(3, 0)))
		return 0
	}))
	L.SetGlobal("cSetNPCIsItemDrop", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "npc_item_drop", fmt.Sprintf("%d:%d", L.OptInt(1, 0), L.OptInt(2, 0)))
		return 0
	}))
	L.SetGlobal("cSetNPCParam", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "npc_param", fmt.Sprintf("%d:%s:%d", L.OptInt(1, 0), L.OptString(2, ""), L.OptInt(3, 0)))
		return 0
	}))
	L.SetGlobal("cSetNPCResist", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "npc_resist", fmt.Sprintf("%d:%d:%d", L.OptInt(1, 0), L.OptInt(2, 0), L.OptInt(3, 0)))
		return 0
	}))
	L.SetGlobal("cSetServantFlag", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "servant_flag", fmt.Sprintf("%d:%d", L.OptInt(1, 0), L.OptInt(2, 0)))
		return 0
	}))
	L.SetGlobal("cAbstateRestTime", L.NewFunction(func(L *glua.LState) int {
		if str, ok := e.bridge.GetAbstate(uint32(L.OptInt(1, 0)), uint16(L.OptInt(2, 0))); ok {
			L.Push(glua.LNumber(str))
			return 1
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cSetCanUseReviveSkill", L.NewFunction(func(L *glua.LState) int {
		allow := 0
		if v := L.Get(2); v == glua.LTrue || (v.Type() == glua.LTNumber && int(v.(glua.LNumber)) != 0) {
			allow = 1
		}
		e.bridge.ScenarioSetInterrupt(L.OptString(1, e.bridge.GetMapName()), "can_revive_skill", fmt.Sprintf("%d", allow))
		return 0
	}))
	L.SetGlobal("cSetReviveDelayTime", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(L.OptString(1, e.bridge.GetMapName()), "revive_delay", fmt.Sprintf("%d", L.OptInt(2, 0)))
		return 0
	}))
	L.SetGlobal("cGetCurrentSkillInfo", L.NewFunction(func(L *glua.LState) int {
		lvl := e.bridge.GetLevel(uint32(L.OptInt(1, 0)))
		L.Push(glua.LNumber(0))
		L.Push(glua.LNumber(lvl))
		return 2
	}))
	L.SetGlobal("cSkillDamageCalculate", L.NewFunction(func(L *glua.LState) int {
		atk := e.bridge.GetLevel(uint32(L.OptInt(1, 0)))
		base := L.OptInt(3, 100)
		L.Push(glua.LNumber(base + atk*2))
		return 1
	}))
	L.SetGlobal("cDePolymorph_Area", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			for _, id := range eb.GetNearObjects(L.OptString(1, e.bridge.GetMapName()), 0, 0, 100000, 2) {
				eb.DePolymorph(id)
			}
		}
		return 0
	}))
	L.SetGlobal("cScoreResultList", L.NewFunction(func(L *glua.LState) int {
		e.bridge.SendRankingList()
		return 0
	}))
	L.SetGlobal("cScoreTopList", L.NewFunction(func(L *glua.LState) int {
		e.bridge.SendRankingList()
		return 0
	}))
	L.SetGlobal("cWinter_Event_ScoreBoard_AllInMap", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScoreBoardAllInMap(L.OptString(1, e.bridge.GetMapName()), true, L.OptInt(2, 1), L.OptInt(3, 0), L.OptInt(4, 0), L.OptInt(5, 0), L.OptInt(6, 0))
		return 0
	}))
	L.SetGlobal("cShowCinematicText", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioDialog(0, L.OptString(1, ""), L.OptString(2, ""))
		}
		return 0
	}))
	L.SetGlobal("cEndCinematicText", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			eb.ScenarioTopView(0, false)
		}
		return 0
	}))
	L.SetGlobal("cGetQuestHero_ItemUse", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			ids := eb.GetNearObjects(e.bridge.GetMapName(), 0, 0, 100000, 2)
			if len(ids) > 0 {
				L.Push(glua.LNumber(ids[0]))
				return 1
			}
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cGetQuestHero_NPC", L.NewFunction(func(L *glua.LState) int {
		if eb := ext(); eb != nil {
			ids := eb.GetNearObjects(e.bridge.GetMapName(), 0, 0, 100000, 2)
			if len(ids) > 0 {
				L.Push(glua.LNumber(ids[0]))
				return 1
			}
		}
		L.Push(glua.LNumber(0))
		return 1
	}))
	L.SetGlobal("cDropFilm", L.NewFunction(func(L *glua.LState) int {
		e.bridge.DropItem(L.OptString(2, ""), uint32(L.OptInt(1, 0)), 0, 1000000)
		return 0
	}))
	L.SetGlobal("cIsEquipItem", L.NewFunction(func(L *glua.LState) int {
		lot, ok := e.bridge.GetItemLot(uint32(L.OptInt(1, 0)), L.OptString(2, ""))
		L.Push(glua.LBool(ok && lot > 0))
		return 1
	}))
	L.SetGlobal("cViewSlotEquip", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "view_equip", fmt.Sprintf("%d:%s", L.OptInt(1, 0), L.OptString(2, "")))
		return 0
	}))
	L.SetGlobal("cViewSlotUnEquipAll", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioSetInterrupt(e.bridge.GetMapName(), "view_unequip_all", fmt.Sprintf("%d", L.OptInt(1, 0)))
		return 0
	}))
	L.SetGlobal("captura", L.NewFunction(func(L *glua.LState) int {
		e.bridge.ScenarioRegisterCaptureFlag(e.bridge.GetMapName(), uint32(L.OptInt(1, 0)), L.OptString(2, ""), L.OptString(3, ""))
		return 0
	}))
	L.SetGlobal("CallNamedRoutine", L.NewFunction(func(L *glua.LState) int {
		fn := L.GetGlobal(L.OptString(1, ""))
		if fn != glua.LNil {
			_ = L.CallByParam(glua.P{Fn: fn, NRet: 0, Protect: true})
		}
		return 0
	}))
	L.SetGlobal("cpp_RegCheck", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LBool(L.GetGlobal(L.OptString(1, "")) != glua.LNil))
		return 1
	}))
}
