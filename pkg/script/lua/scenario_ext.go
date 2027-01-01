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
}
