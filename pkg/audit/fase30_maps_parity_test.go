package audit_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/field"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/server/zone"
)

func TestFase30_DataCoverage100Percent(t *testing.T) {
	dataDir := filepath.Join("..", "..", "data")
	ds, err := zone.LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("zone.LoadAllData failed: %v", err)
	}

	// 1. 228/228 mapas únicos en MapInfo.shn y FieldList.json cruzados y con .shbd vía MapFolderName
	if ds.MapInfoCatalog == nil || ds.MapInfoCatalog.Count() != 228 {
		t.Fatalf("expected 228 MapInfo.shn entries, got %d", ds.MapInfoCatalog.Count())
	}

	uniqueFields := make(map[string]*field.FieldEntry)
	for _, f := range ds.FieldStore.GetAllFields() {
		uniqueFields[strings.ToLower(strings.TrimSpace(f.MapID))] = f
	}
	if len(uniqueFields) != 228 {
		t.Errorf("expected 228 unique maps in FieldList.json, got %d", len(uniqueFields))
	}

	var missingSHBD []string
	var missingInFieldList []string
	for _, mi := range ds.MapInfoCatalog.All() {
		if _, ok := uniqueFields[strings.ToLower(mi.MapName)]; !ok {
			missingInFieldList = append(missingInFieldList, mi.MapName)
		}
		if ds.BlockInfo.GetSHBD(mi.MapFolderName) == nil && ds.BlockInfo.GetSHBD(mi.MapName) == nil {
			missingSHBD = append(missingSHBD, mi.MapName+"("+mi.MapFolderName+")")
		}
	}
	if len(missingInFieldList) > 0 {
		t.Errorf("maps in MapInfo.shn missing from FieldList.json: %v", missingInFieldList)
	}
	if len(missingSHBD) > 0 {
		t.Errorf("maps missing .shbd via MapFolderName (expected 228/228): %v", missingSHBD)
	}

	// 2. Geometría BlockInfo: 8/8 .shab, 33/33 .sbi, 34/34 .aid
	if len(ds.BlockInfo.SHAB) != 8 {
		t.Errorf("expected 8 .shab files, got %d", len(ds.BlockInfo.SHAB))
	}
	if len(ds.BlockInfo.SBI) != 33 {
		t.Errorf("expected 33 .sbi files, got %d", len(ds.BlockInfo.SBI))
	}
	if len(ds.BlockInfo.AID) != 34 {
		t.Errorf("expected 34 .aid files, got %d", len(ds.BlockInfo.AID))
	}

	// 3. MobRegen/Instant (9), InstanceDungeon (17), GuildTournament (>=3), TutorialMap (1)
	if len(ds.MobRegenInstant) != 9 {
		t.Errorf("expected 9 MobRegen/Instant/*.json files, got %d", len(ds.MobRegenInstant))
	}
	if got := len(ds.FieldStore.GetAllInstanceDungeons()); got != 17 {
		t.Errorf("expected 17 InstanceDungeon.json entries, got %d", got)
	}
	if ds.FieldStore.TutorialMap() == nil || !strings.EqualFold(ds.FieldStore.TutorialMap().MapID, "RouT") {
		t.Errorf("expected TutorialMap.json with MapID=RouT")
	}
	for _, gtMap := range []string{"GuildT02", "GuildT03", "GuildT04"} {
		if _, ok := ds.FieldStore.GetGuildTournament(gtMap); !ok {
			t.Errorf("expected GuildTournament.json entry for %s", gtMap)
		}
	}

	// 4. SHNs oficiales de mapas: FieldLvCondition(74), MapBuff(5), StateField(6), TownPortal(11)
	checkSHNCount := func(name string, want int) {
		t.Helper()
		f := ds.GetSHN(name)
		if f == nil || len(f.Rows) != want {
			got := 0
			if f != nil {
				got = len(f.Rows)
			}
			t.Errorf("%s.shn: expected %d rows, got %d", name, want, got)
		}
	}
	checkSHNCount("FieldLvCondition", 74)
	checkSHNCount("MapBuff", 5)
	checkSHNCount("StateField", 6)
	checkSHNCount("TownPortal", 11)
}

func TestFase30_ProtocolOpcodesAndWireSizes(t *testing.T) {
	// Verificar valores exactos de OpCodes de Mapas, Puertas e Instance Dungeons
	if protocol.PROTO_NC_MAP_FREEPKZONE_ON_CMD != 0x1812 || protocol.PROTO_NC_MAP_FREEPKZONE_OFF_CMD != 0x1813 {
		t.Errorf("FREEPKZONE opcodes mismatch")
	}
	if protocol.PROTO_NC_MAP_PARTYBATTLEZONE_ON_CMD != 0x1818 || protocol.PROTO_NC_MAP_PARTYBATTLEZONE_OFF_CMD != 0x1819 {
		t.Errorf("PARTYBATTLEZONE opcodes mismatch")
	}
	if protocol.PROTO_NC_MAP_FIELD_ATTRIBUTE_CMD != 0x1827 {
		t.Errorf("FIELD_ATTRIBUTE opcode mismatch")
	}
	if protocol.PROTO_NC_MAP_KQTEAMBATTLEZONE_ON_CMD != 0x1828 || protocol.PROTO_NC_MAP_KQTEAMBATTLEZONE_OFF_CMD != 0x1829 {
		t.Errorf("KQTEAMBATTLEZONE opcodes mismatch")
	}
	if protocol.PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD != 0x182B || protocol.PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD != 0x182C {
		t.Errorf("CAN_USE_REVIVEITEM / INDUN_LEVEL_VIEW opcodes mismatch")
	}
	if protocol.PROTO_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_REQ != 0xA40C || protocol.PROTO_NC_INSTANCE_DUNGEON_LEVEL_SELECT_MENU_ACK != 0xA40D {
		t.Errorf("LEVEL_SELECT_MENU opcodes mismatch")
	}
	if protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_RESULT_CMD != 0xA412 {
		t.Errorf("RANK_RESULT opcode mismatch")
	}
	if protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_LIST_REQ != 0xA417 || protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_LIST_ACK != 0xA418 {
		t.Errorf("RANK_LIST opcodes mismatch")
	}
	if protocol.PROTO_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD != 0xA419 {
		t.Errorf("INDUN_MAP_REGIST opcode mismatch")
	}
	if protocol.PROTO_NC_BRIEFINFO_BUILDDOOR_CMD != 0x1C0F || protocol.PROTO_NC_BRIEFINFO_DOOR_CMD != 0x1C10 {
		t.Errorf("BUILDDOOR/DOOR opcodes mismatch")
	}
	if protocol.PROTO_NC_SCENARIO_DOORSTATE_CMD != 0x6C09 {
		t.Errorf("SCENARIO_DOORSTATE opcode mismatch")
	}

	// Verificar FixedWireSize PDB de structs clave
	if sz := (&protocol.PROTO_NC_BRIEFINFO_BUILDDOOR_CMD_DATA{}).FixedWireSize(); sz != 48 {
		t.Errorf("PROTO_NC_BRIEFINFO_BUILDDOOR_CMD_DATA FixedWireSize: expected 48, got %d", sz)
	}
	if sz := (&protocol.PROTO_NC_BRIEFINFO_DOOR_CMD_DATA{}).FixedWireSize(); sz != 1 {
		t.Errorf("PROTO_NC_BRIEFINFO_DOOR_CMD_DATA FixedWireSize: expected 1, got %d", sz)
	}
	if sz := (&protocol.PROTO_NC_SCENARIO_DOORSTATE_CMD_DATA{}).FixedWireSize(); sz != 3 {
		t.Errorf("PROTO_NC_SCENARIO_DOORSTATE_CMD_DATA FixedWireSize: expected 3, got %d", sz)
	}
}

func TestFase30_AntiHardcodeStaticAST(t *testing.T) {
	root := filepath.Join("..", "..")

	// 1. Prohibido WidthTiles * 100 / 8 en pkg/server/zone/map.go
	mapSrc, err := os.ReadFile(filepath.Join(root, "pkg", "server", "zone", "map.go"))
	if err != nil {
		t.Fatalf("read map.go: %v", err)
	}
	if strings.Contains(string(mapSrc), "WidthTiles * 100 / 8") || strings.Contains(string(mapSrc), "HeightTiles * 100 / 8") {
		t.Errorf("regression: WidthTiles/HeightTiles * 100 / 8 found in pkg/server/zone/map.go (must be * 50 / 8)")
	}

	// 2. Prohibido IsMoveBlocked dentro de IsAttackBlocked en pkg/data/blockinfo/shbd.go (verificado por AST)
	fset := token.NewFileSet()
	shbdAST, err := parser.ParseFile(fset, filepath.Join(root, "pkg", "data", "blockinfo", "shbd.go"), nil, 0)
	if err != nil {
		t.Fatalf("parse shbd.go: %v", err)
	}
	for _, decl := range shbdAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Name.Name != "IsAttackBlocked" {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "IsMoveBlocked" {
				t.Errorf("regression: IsAttackBlocked in shbd.go must NEVER call IsMoveBlocked (mbi_IsAttackBlock 0x0049DF00 parity)")
			}
			return true
		})
	}

	// 3. Prohibido warp hardcoded a (1000, 1000) o "Rou" en pkg/server/zone/instances_lua.go (verificado por AST sobre llamadas)
	instAST, err := parser.ParseFile(fset, filepath.Join(root, "pkg", "server", "zone", "instances_lua.go"), nil, 0)
	if err != nil {
		t.Fatalf("parse instances_lua.go: %v", err)
	}
	ast.Inspect(instAST, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel.Name == "WarpPlayer" || sel.Sel.Name == "bridgeLinkToAll" {
			lit1000 := 0
			for _, arg := range call.Args {
				if bl, ok := arg.(*ast.BasicLit); ok {
					if bl.Value == "1000" {
						lit1000++
					}
					if bl.Value == `"Rou"` {
						t.Errorf("regression: hardcoded \"Rou\" warp found in instances_lua.go (%s)", sel.Sel.Name)
					}
				}
			}
			if lit1000 >= 2 {
				t.Errorf("regression: hardcoded (1000, 1000) warp found in instances_lua.go (%s)", sel.Sel.Name)
			}
		}
		return true
	})

	// 4. Verificar guarda IsEphemeralMap en gameloop.go y handler.go para proteger tCharacter.TownName
	for _, rel := range []string{
		filepath.Join("pkg", "server", "zone", "gameloop.go"),
		filepath.Join("pkg", "server", "zone", "handler.go"),
	} {
		src, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if !strings.Contains(string(src), "IsEphemeralMap") {
			t.Errorf("%s must guard SaveCharLocation with IsEphemeralMap to prevent corrupting TownName", rel)
		}
	}
}

func TestFase30_E2E_FreeBattleAndInstanceDungeon(t *testing.T) {
	dataDir := filepath.Join("..", "..", "data")
	ds, err := zone.LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData failed: %v", err)
	}

	mm := zone.NewMapManager(ds.FieldStore)
	mm.SetBlockStore(ds.BlockInfo)
	mm.SetNPCStore(ds.NPCStore, ds.MobInfoSHN)
	mm.SetDataStore(ds)
	defer mm.StopAll()

	h := zone.NewHandler(nil, nil, ds.ClassStore, ds.FieldStore, ds.ChkEngine)
	h.SetDataStore(ds)
	mm.SetHandler(h)

	// E2E 1: Free Battle Zone (Fbattle01) + Abyss (ValDn02) + FreePK (KDHBat1)
	fbMap := mm.GetOrCreateMap("Fbattle01")
	pA := &zone.ZonePlayer{MapObjectID: 11001, State: 1, Char: &database.Character{ID: 8001, Name: "E2E_A", Level: 80, CurHP: 1000}}
	pB := &zone.ZonePlayer{MapObjectID: 11002, State: 1, Char: &database.Character{ID: 8002, Name: "E2E_B", Level: 80, CurHP: 1000}}
	if !zone.CanAttackPlayer(pA, pB, fbMap) {
		t.Errorf("E2E Fbattle01: solo players must be enemies")
	}
	pA.PartyID = 42
	pB.PartyID = 42
	if zone.CanAttackPlayer(pA, pB, fbMap) {
		t.Errorf("E2E Fbattle01: same-party players must be allies")
	}
	kdMap := mm.GetOrCreateMap("KDHBat1")
	if !kdMap.IsFreePKActive() || !zone.CanAttackPlayer(pA, pB, kdMap) {
		t.Errorf("E2E KDHBat1: FreePKZone must allow PvP even in same party")
	}
	valMap := mm.GetOrCreateMap("ValDn02")
	if !valMap.IsPartyBattleZone() {
		t.Errorf("E2E ValDn02: Abyss map must be PartyBattleZone (0x1818)")
	}

	// E2E 2: Party Instance Dungeon compartido vía ClusterManager + RoutineTick cleanup
	adlfLv, _, _ := zone.LookupFieldLvCondition(ds, "AdlF", 1)
	pA.Char.Level = adlfLv
	pB.Char.Level = adlfLv
	info := field.InstanceDungeonEntry{
		Argument:     "AdlFGate00",
		IDNo:         8,
		MapID:        "AdlF",
		ScriptName:   "ID/AdlF/AdlF",
		ModeIDLv:     1,
		EntranceType: 2,
		LimitTime:    300,
		MaxUseChr:    5,
	}
	errCode, regNum, cat := zone.CanEnterIndun(h, pA, info)
	if errCode != zone.ENTER_MAP_ERR_NONE || cat != zone.CATEGORY_PARTY || regNum != 42 {
		t.Fatalf("E2E CanEnterIndun failed: err=%v cat=%v reg=%d", errCode, cat, regNum)
	}
	slotA, eA := mm.ClusterManager.PlayerInToInstanceDungeon(mm, pA, info, cat, regNum)
	slotB, eB := mm.ClusterManager.PlayerInToInstanceDungeon(mm, pB, info, cat, regNum)
	if eA != zone.ENTER_MAP_ERR_NONE || eB != zone.ENTER_MAP_ERR_NONE || slotA != slotB {
		t.Fatalf("E2E Party members must share identical InstanceSlot: eA=%v eB=%v same=%v", eA, eB, slotA == slotB)
	}
	instKey := slotA.InstanceKey
	// Empty countdown + cleanup
	now := time.Now()
	mm.ClusterManager.RoutineTick(mm, now)
	mm.ClusterManager.RoutineTick(mm, now.Add(2*time.Minute))
	if mm.GetMap(instKey) != nil {
		t.Errorf("E2E RoutineTick failed to clean up empty instance %s from MapManager", instKey)
	}
}
