package zone

import (
	"encoding/binary"
	"testing"
	"time"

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

func TestBlockC_QSCParserDailyResetAndSecondaryLuaAPIs(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	p, conn := newTestClientAndPlayer(t, repo, ds, zMap, h, 9803, "QSCTester", 10, 1000, 1000)
	p.Char.TCharacter.Class = 1

	// 1. Verificar intérprete QSC paso-a-paso sobre Quest 2 real de QuestData.shn (SAY 207 -> SAY 208 -> SAY 209 -> ACCEPT)
	q2 := ds.QuestCatalog.GetQuest(2)
	if q2 == nil || q2.ScriptStart == "" {
		t.Fatalf("expected Quest 2 with ScriptStart in QuestData.shn")
	}
	conn.clear()
	if !h.StartQuestQSC(p, q2.QuestID, q2.ScriptStart) {
		t.Fatalf("StartQuestQSC failed for Quest 2")
	}
	if pkts := conn.findByOpcode(protocol.PROTO_NC_QUEST_SCRIPT_CMD_REQ); len(pkts) != 1 {
		t.Fatalf("expected 1st SAY PROTO_NC_QUEST_SCRIPT_CMD_REQ, got %d", len(pkts))
	}
	// Enviar ACK del cliente para avanzar SAY 208 y SAY 209
	ackBuf := make([]byte, 7)
	binary.LittleEndian.PutUint16(ackBuf[0:2], q2.QuestID)
	binary.LittleEndian.PutUint32(ackBuf[3:7], 1)
	conn.clear()
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_QUEST_SCRIPT_CMD_ACK, ackBuf))
	if pkts := conn.findByOpcode(protocol.PROTO_NC_QUEST_SCRIPT_CMD_REQ); len(pkts) != 1 {
		t.Fatalf("expected 2nd SAY PROTO_NC_QUEST_SCRIPT_CMD_REQ, got %d", len(pkts))
	}

	// 2. Verificar CheckDailyQuestReset al cruzar medianoche UTC -> emite PROTO_NC_QUEST_RESET_TIME_CLIENT_CMD (0x441E)
	conn.clear()
	day1 := time.Date(2027, 1, 1, 23, 59, 50, 0, time.UTC)
	day2 := time.Date(2027, 1, 2, 0, 0, 5, 0, time.UTC)
	h.CheckDailyQuestReset(day1)
	if n := h.CheckDailyQuestReset(day2); n == 0 {
		t.Fatalf("expected CheckDailyQuestReset to notify connected players on UTC day rollover")
	}
	if len(conn.findByOpcode(protocol.PROTO_NC_QUEST_RESET_TIME_CLIENT_CMD)) == 0 {
		t.Fatalf("expected PROTO_NC_QUEST_RESET_TIME_CLIENT_CMD (0x441E) emitted on midnight rollover")
	}

	// 3. Verificar APIs secundarias Lua recién implementadas (CallNamedRoutine, cpp_RegCheck, cMobDialog_FileName, etc.)
	br := &ZoneWorldBridge{zMap: zMap}
	eng, err := lua.NewEngine(lua.Config{Bridge: br})
	if err != nil {
		t.Fatalf("lua.NewEngine failed: %v", err)
	}
	defer eng.Close()
	if err := eng.DoString(`
		ran = false
		function MySubRoutine() ran = true end
		CallNamedRoutine("MySubRoutine")
		hasFn = cpp_RegCheck("MySubRoutine")
		cMobDialog_FileName(0, "MenuString", "LinkTitle")
		cEffectMsg_AllInMap("Rou", "SM_Test")
		cScoreResultList()
		dmg = cSkillDamageCalculate(0, 1, 100)
	`); err != nil {
		t.Fatalf("Block C Lua execution failed: %v", err)
	}
	if !glua.LVAsBool(eng.GetGlobal("ran")) || !glua.LVAsBool(eng.GetGlobal("hasFn")) {
		t.Fatalf("expected CallNamedRoutine and cpp_RegCheck to succeed")
	}
}
