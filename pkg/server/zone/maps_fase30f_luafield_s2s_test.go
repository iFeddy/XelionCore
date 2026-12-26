package zone

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/script/lua"
	glua "github.com/yuin/gopher-lua"
)

type captureWMSBridge30F struct {
	events []WMSEvent
}

func (b *captureWMSBridge30F) PublishWMS(ev WMSEvent) {
	b.events = append(b.events, ev)
}

func TestMapsFase30F_All7LuaFieldCallbacksAndOXFieldScript(t *testing.T) {
	h, ds, mm := setupFase30CHandler(t)
	inst := mm.CreateInstanceMap("AdlF", "adlf_30f_callbacks", "ID", 8, 1800, "")
	if inst == nil {
		t.Fatalf("CreateInstanceMap failed")
	}

	eng, err := lua.NewEngine(lua.Config{
		BasePath: filepath.Join(resolveZoneDataDir(), "LuaScript"),
		Bridge:   inst.worldBridge,
	})
	if err != nil {
		t.Fatalf("lua.NewEngine failed: %v", err)
	}
	inst.mu.Lock()
	inst.luaEngine = eng
	inst.mu.Unlock()

	script := `
		fired = {}
		function OnLogin(f, h) fired["MapLogin"] = h end
		function OnItem(f, h, id) fired["ItemUse"] = id end
		function OnTut(f, h, st) fired["TutorialStep"] = st end
		function OnLogout(f, h) fired["MapLogout"] = h end
		function OnDied(f, k, v) fired["ObjectDied"] = v end
		function OnServant(f, o, s) fired["ServantSummon"] = s end
		function OnRank(f, h, v) fired["RankingValue"] = v end
		cFieldScriptFunc("adlf_30f_callbacks", "PlyMapLogin", "OnLogin")
		cFieldScriptFunc("adlf_30f_callbacks", "PlyItemUse", "OnItem")
		cFieldScriptFunc("adlf_30f_callbacks", "TutorialStep", "OnTut")
		cFieldScriptFunc("adlf_30f_callbacks", "PlyMapLogout", "OnLogout")
		cFieldScriptFunc("adlf_30f_callbacks", "ObjectDied", "OnDied")
		cFieldScriptFunc("adlf_30f_callbacks", "ServantSummon", "OnServant")
		cFieldScriptFunc("adlf_30f_callbacks", "RankingValue", "OnRank")
	`
	tmpScript := filepath.Join(t.TempDir(), "luafield_callbacks.lua")
	if err := os.WriteFile(tmpScript, []byte(script), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if err := eng.DoFile(tmpScript); err != nil {
		t.Fatalf("DoFile failed: %v", err)
	}

	p, _ := makePvPPlayer(t, h, inst, 7001, "LuaTester", 1000, 1000, 100)
	inst.AddPlayer(p)                           // 1. MapLogin
	inst.NotifyPlayerItemUse(p, 42)             // 2. ItemUse
	inst.NotifyTutorialStep(p, 7)               // 3. TutorialStep
	inst.NotifyObjectDied(p.MapObjectID, 555)   // 5. ObjectDied
	inst.NotifyServantSummon(p.MapObjectID, 88) // 6. ServantSummon
	inst.NotifyRankingValue(p, 9999)            // 7. RankingValue
	inst.RemovePlayer(p)                        // 4. MapLogout

	for _, key := range []string{
		LuaFieldEventMapLogin,
		LuaFieldEventItemUse,
		LuaFieldEventTutorialStep,
		LuaFieldEventMapLogout,
		LuaFieldEventObjectDied,
		LuaFieldEventServantSummon,
		LuaFieldEventRankingValue,
	} {
		val, err := eng.GetGlobalTableField("fired", key)
		if err != nil || val == glua.LNil || glua.LVAsNumber(val) == 0 {
			t.Errorf("expected LuaField callback %q to fire with non-zero payload, got val=%v err=%v", key, val, err)
		}
	}

	// Verificar carga automática de FieldAttr.ScriptName en mapa normal (OX_field -> Map/OXField.lua)
	oxMap := mm.GetOrCreateMap("OX_field")
	if oxMap == nil || oxMap.LuaEngine() == nil {
		t.Errorf("expected OX_field normal map to auto-load FieldAttr.ScriptName (Map/OXField.lua)")
	}

	// Verificar carga íntegra de MapLinkPoint.shn, MapWayPoint.shn y NpcSchedule.shn
	if mlp := ds.GetSHN("MapLinkPoint"); mlp == nil || len(mlp.Rows) != int(mlp.RecordCount) || len(mlp.Rows) < 10000 {
		t.Errorf("expected MapLinkPoint.shn loaded with all RecordCount rows (>10000), got %v", mlp != nil)
	}
	if mwp := ds.GetSHN("MapWayPoint"); mwp == nil || len(mwp.Rows) != int(mwp.RecordCount) || len(mwp.Rows) < 10000 {
		t.Errorf("expected MapWayPoint.shn loaded with all RecordCount rows (>10000), got %v", mwp != nil)
	}
	if ds.NpcSchedule == nil {
		t.Errorf("expected ds.NpcSchedule initialized from NpcSchedule.shn")
	}
	// Probar lógica de ventana temporal de NpcScheduleEntry
	entry := NpcScheduleEntry{MobIndex: "EventNPC", MapIndex: "Rou", Year: 2026, Month: 12, Day: 25, Hour: 10, Minute: 0, LifeHour: 2}
	if !entry.IsActiveAt(time.Date(2026, 12, 25, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("expected NpcScheduleEntry active inside LifeHour window")
	}
	if entry.IsActiveAt(time.Date(2026, 12, 25, 13, 0, 0, 0, time.UTC)) {
		t.Errorf("expected NpcScheduleEntry inactive outside LifeHour window")
	}

	// Verificar S2S Zone -> World: RegisterZoneMapsToWorld (0x180F + 0xA419)
	bridge := &captureWMSBridge30F{}
	h.SetWMSBridge(bridge)
	mapCnt, indunCnt := h.RegisterZoneMapsToWorld()
	if mapCnt != 228 || indunCnt != 17 {
		t.Errorf("RegisterZoneMapsToWorld expected (228 maps, 17 induns), got (%d, %d)", mapCnt, indunCnt)
	}
	var sawMapReg, sawIndunReg bool
	for _, ev := range bridge.events {
		if ev.Symbol == "wms_NC_MAP_REGIST_CMD" && ev.Payload["opcode"] == protocol.PROTO_NC_MAP_REGIST_CMD {
			sawMapReg = true
		}
		if ev.Symbol == "wms_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD" && ev.Payload["opcode"] == protocol.PROTO_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD {
			sawIndunReg = true
		}
	}
	if !sawMapReg || !sawIndunReg {
		t.Errorf("expected both 0x180F (%v) and 0xA419 (%v) S2S registration events published", sawMapReg, sawIndunReg)
	}
}
