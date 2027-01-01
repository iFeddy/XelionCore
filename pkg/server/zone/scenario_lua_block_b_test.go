package zone

import (
	"testing"

	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/script/lua"
	glua "github.com/yuin/gopher-lua"
)

func TestBlockB_ScenarioPacketsScriptStringsAndLuaAPIs(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	p, conn := newTestClientAndPlayer(t, repo, ds, zMap, h, 9802, "ScenarioHero", 30, 1000, 1000)

	// 1. Verificar que ZoneWorldBridge satisface lua.ScenarioExtendedBridge
	br := &ZoneWorldBridge{zMap: zMap}
	var _ lua.ScenarioExtendedBridge = br

	eng, err := lua.NewEngine(lua.Config{Bridge: br})
	if err != nil {
		t.Fatalf("lua.NewEngine failed: %v", err)
	}
	defer eng.Close()
	zMap.mu.Lock()
	zMap.luaEngine = eng
	zMap.mu.Unlock()

	// 2. Probar cGetScriptString conectado a data/Script/*.json + señales + NC_SCENARIO + globales LuaScript/MobBehavior
	if err := eng.DoString(`
		linkTitle = cGetScriptString("MenuString", "LinkTitle")
		yesStr = cGetScriptString("ETC", "Yes")
		SendSignal("phase_1")
		sig1 = WaitSignal("phase_1")
		sig2 = WaitSignal("phase_1")
		sx, sy = GetCircularScatter(100, 200, 50)
		cls = GetPlayerClass(0)
		alive = CountAliveMobs("Rou", "")
		mobCnt = cHowManyMob("")
		curMap = cCurrentMap()
		SetMapLight("Rou", 120, 130, 140, 80)
		SetMapFog("Rou", 1, 250.5)
		cTopView(0, 1)
		cHideOtherPlayer(0, 1)
		cDirectionalArrow(0, 500, 600)
		cEffectTimer("Rou", 10, 30)
		cMapMark(0, 1, 100, 200, 15)
		cMapObjectControl("Rou", "Gate01", 1)
		cNPCChat(1, "Hello")
		cMobDialog(0, "RouHelper", "Welcome")
		BroadcastBriefEffect("Rou", "Eff_Test", 100, 200)
		cPermillage(1000)
		cRetRate(100)
	`); err != nil {
		t.Fatalf("Lua Block B script execution failed: %v", err)
	}

	if got := eng.GetGlobal("linkTitle").String(); got == "" {
		t.Errorf("expected cGetScriptString(MenuString, LinkTitle) non-empty")
	}
	if got := eng.GetGlobal("yesStr").String(); got == "" {
		t.Errorf("expected cGetScriptString(ETC, Yes) non-empty")
	}
	if !glua.LVAsBool(eng.GetGlobal("sig1")) || glua.LVAsBool(eng.GetGlobal("sig2")) {
		t.Errorf("expected SendSignal/WaitSignal edge trigger (true then false)")
	}

	// 3. Verificar emisión real de paquetes NC_SCENARIO (Dept 27)
	expectedOps := []uint16{
		protocol.PROTO_NC_SCENARIO_LIGHT_CMD,
		protocol.PROTO_NC_SCENARIO_FOG_CMD,
		protocol.PROTO_NC_SCENARIO_TOPVIEW_CMD,
		protocol.PROTO_NC_SCENARIO_HIDE_OTHER_PLAYER_CMD,
		protocol.PROTO_NC_SCENARIO_DIRECTIONAL_ARROW_CMD,
		protocol.PROTO_NC_SCENARIO_EFFECT_TIMER_CMD,
		protocol.PROTO_NC_SCENARIO_MAPMARK_CMD,
		protocol.PROTO_NC_SCENARIO_MAP_OBJECT_CONTROL_CMD,
		protocol.PROTO_NC_SCENARIO_NPCCHAT_CMD,
		protocol.PROTO_NC_SCENARIO_DIALOG_CMD,
		protocol.PROTO_NC_SCENARIO_BRIEFEFFECT_CMD,
	}
	for _, op := range expectedOps {
		if len(conn.findByOpcode(op)) == 0 {
			t.Errorf("expected NC_SCENARIO opcode 0x%04X to be emitted", op)
		}
	}

	// 4. Verificar dispatch de AreaEntry callback registrado en ScenarioInterrupts
	if err := eng.DoString(`
		enteredArea = ""
		function OnCustomAreaEnter(area, handle)
			enteredArea = area
		end
	`); err != nil {
		t.Fatalf("register callback failed: %v", err)
	}
	br.ScenarioSetInterrupt("Rou", "AreaEntry:BossRoom", "OnCustomAreaEnter")
	areaBuf := make([]byte, 32)
	copy(areaBuf, "BossRoom")
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_SCENARIO_AREAENTRY_ACK, areaBuf))
	if got := eng.GetGlobal("enteredArea").String(); got != "BossRoom" {
		t.Errorf("expected custom AreaEntry callback to capture 'BossRoom', got %q", got)
	}
}
