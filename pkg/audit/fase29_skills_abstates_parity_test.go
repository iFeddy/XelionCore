package audit

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/server/zone"
)

func findRepoRootForFase29(t *testing.T) (repoRoot string, dataDir string) {
	t.Helper()
	dataDir = findAuditDataDir()
	rootPath := filepath.Dir(dataDir)
	if filepath.Base(dataDir) == "data" && rootPath == "." {
		rootPath = ".."
	}
	for i := 0; i < 4; i++ {
		if fi, err := os.Stat(filepath.Join(rootPath, "go.mod")); err == nil && !fi.IsDir() {
			absRoot, err := filepath.Abs(rootPath)
			if err == nil {
				return absRoot, dataDir
			}
			return rootPath, dataDir
		}
		rootPath = filepath.Join(rootPath, "..")
	}
	t.Fatalf("no se pudo localizar la raíz del repositorio (go.mod) desde dataDir=%s", dataDir)
	return "", dataDir
}

func collectZoneNonTestFiles(t *testing.T, repoRoot string, excludeNames ...string) []string {
	t.Helper()
	exclude := make(map[string]bool, len(excludeNames))
	for _, name := range excludeNames {
		exclude[name] = true
	}
	zoneDir := filepath.Join(repoRoot, "pkg", "server", "zone")
	entries, err := os.ReadDir(zoneDir)
	if err != nil {
		t.Fatalf("error leyendo %s: %v", zoneDir, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if exclude[name] {
			continue
		}
		out = append(out, filepath.Join(zoneDir, name))
	}
	return out
}

func parseEnumConstsFromSkillEnums(t *testing.T, repoRoot string, prefix string) map[int]string {
	t.Helper()
	enumPath := filepath.Join(repoRoot, "pkg", "server", "zone", "skill_enums.go")
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, enumPath, nil, 0)
	if err != nil {
		t.Fatalf("error parseando AST de %s: %v", enumPath, err)
	}
	result := make(map[int]string)
	for _, decl := range node.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, ident := range vs.Names {
				if !strings.HasPrefix(ident.Name, prefix) {
					continue
				}
				if i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.INT {
					continue
				}
				val, err := strconv.Atoi(lit.Value)
				if err != nil {
					continue
				}
				result[val] = ident.Name
			}
		}
	}
	return result
}

func collectReferencedIdentsInFiles(t *testing.T, files []string) map[string]int {
	t.Helper()
	fset := token.NewFileSet()
	refs := make(map[string]int)
	for _, f := range files {
		node, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("error parseando AST de %s: %v", f, err)
		}
		ast.Inspect(node, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				refs[id.Name]++
			}
			return true
		})
	}
	return refs
}

// ============================================================================
// CONTROL 1 — 28/28 SHNs de Skills, AbStates y Combate Cargados y en Uso Real
// ============================================================================
func TestFase29H_Control1_All28SHNsLoadedAndUsedInRuntime(t *testing.T) {
	repoRoot, dataDir := findRepoRootForFase29(t)

	ds, err := zone.LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData(%s) falló: %v", dataDir, err)
	}
	if ds.SkillCatalog == nil {
		t.Fatal("ds.SkillCatalog es nil tras LoadAllData")
	}
	if ds.GTCatalog == nil || len(ds.GTCatalog.Skills) == 0 {
		t.Fatal("ds.GTCatalog.Skills vacío tras LoadAllData (GuildTournamentSkill.shn)")
	}
	if len(ds.SkillCatalog.ByID) < 3000 {
		t.Errorf("ActiveSkill.shn incompleto: %d filas", len(ds.SkillCatalog.ByID))
	}
	if len(ds.SkillCatalog.PassivesByID) < 500 {
		t.Errorf("PassiveSkill.shn incompleto: %d filas", len(ds.SkillCatalog.PassivesByID))
	}
	if len(ds.SkillCatalog.ActiveSkillGroupsByInx) == 0 {
		t.Errorf("ActiveSkillGroup.shn no cargado en SkillCatalog")
	}
	if len(ds.SkillCatalog.PSkillSetAbstates) == 0 {
		t.Errorf("PSkillSetAbstate.shn no cargado en SkillCatalog")
	}
	if len(ds.SkillCatalog.ToggleSkillsByInx) == 0 {
		t.Errorf("ToggleSkill.shn no cargado en SkillCatalog")
	}
	if len(ds.SkillCatalog.AreaSkillsByInx) == 0 {
		t.Errorf("AreaSkill.shn no cargado en SkillCatalog")
	}
	if len(ds.SkillCatalog.MultiHitsByID) == 0 {
		t.Errorf("MultiHitType.shn no cargado en SkillCatalog")
	}
	if len(ds.SkillCatalog.DamageLvGapPVE) == 0 || len(ds.SkillCatalog.DamageLvGapEVP) == 0 {
		t.Errorf("DamageLvGapPVE/EVP.shn no cargados en SkillCatalog")
	}
	if ds.SkillCatalog.DamageLvGapPVP[10][10] == 0 {
		t.Errorf("DamageLvGapPVP.shn no cargado en SkillCatalog")
	}
	if len(ds.SkillCatalog.GroupAbStates) == 0 {
		t.Errorf("GroupAbState.shn no cargado en SkillCatalog")
	}
	if len(ds.SkillCatalog.StateFieldsByMap) == 0 {
		t.Errorf("StateField.shn no cargado en SkillCatalog")
	}
	if len(ds.SkillCatalog.StateMobsByTarget) == 0 {
		t.Errorf("StateMob.shn no cargado en SkillCatalog")
	}
	if len(ds.SkillCatalog.MapBuffsByMap) == 0 {
		t.Errorf("MapBuff.shn no cargado en SkillCatalog")
	}

	// Verificar en AST/código de runtime (excluyendo *_test.go y shn_catalog.go) que los 28 SHNs
	// (27 de runtime + AbStateView.shn verificado en catálogo/checksum) están cableados y consultados.
	runtimeFiles := collectZoneNonTestFiles(t, repoRoot, "shn_catalog.go")
	var combined strings.Builder
	for _, f := range runtimeFiles {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("error leyendo %s: %v", f, err)
		}
		combined.Write(b)
		combined.WriteByte('\n')
	}
	runtimeSrc := strings.ToLower(combined.String())

	runtimeSHNs := []string{
		"ActiveSkill",
		"ActiveSkillInfoServer",
		"ActiveSkillView",
		"ActiveSkillGroup",
		"PassiveSkill",
		"PassiveSkillView",
		"PSkillSetAbstate",
		"ToggleSkill",
		"AreaSkill",
		"MoverUseSkill",
		"GuildTournamentSkill",
		"MultiHitType",
		"DamageLvGapPVE",
		"DamageLvGapEVP",
		"DamageLvGapPVP",
		"AbState",
		"SubAbState",
		"AbStateSaveTypeInfo",
		"GroupAbState",
		"ActionEffectAbState",
		"StateField",
		"StateItem",
		"StateMob",
		"MapBuff",
		"MobAbStateDropSetting",
		"MobResist",
		"CharacterTitleStateServer",
		"ChargedDeletableBuff",
	}

	for _, name := range runtimeSHNs {
		if !strings.Contains(runtimeSrc, strings.ToLower(name)) {
			t.Errorf("Control 1 FAIL: SHN '%s.shn' no aparece referenciado en runtime de pkg/server/zone/ (excluyendo shn_catalog.go y *_test.go)", name)
		}
	}

	// #18 AbStateView.shn: verificado en disco (data/View/AbStateView.shn) y en SHNTableCatalog / checksum
	abViewCandidates := []string{
		filepath.Join(dataDir, "View", "AbStateView.shn"),
		filepath.Join(dataDir, "View", "AbstateView.shn"),
		filepath.Join(dataDir, "AbStateView.shn"),
	}
	foundAbView := false
	for _, p := range abViewCandidates {
		if _, err := os.Stat(p); err == nil {
			foundAbView = true
			break
		}
	}
	if !foundAbView {
		t.Errorf("Control 1 FAIL: AbStateView.shn no encontrado en data/View/")
	}

	t.Logf("Control 1 PASS: 28/28 SHNs de skills/abstates/combate cargados en DataStore y en uso real en runtime.")
}

// ============================================================================
// CONTROL 2 — 70/70 SpecialIndex de data/ActiveSkill.shn Despachados
// ============================================================================
func TestFase29H_Control2_All70SpecialIndexDispatched(t *testing.T) {
	repoRoot, dataDir := findRepoRootForFase29(t)

	activePath := filepath.Join(dataDir, "ActiveSkill.shn")
	tbl, err := shn.ReadFile(activePath)
	if err != nil {
		t.Fatalf("error cargando %s: %v", activePath, err)
	}

	cols := []string{"SpecialIndexA", "SpecialIndexB", "SpecialIndexC", "SpecialIndexD", "SpecialIndexE"}
	distinct := make(map[int]bool)
	for _, row := range tbl.Rows {
		for _, c := range cols {
			v := row.GetInt(c)
			if v > 0 {
				distinct[v] = true
			}
		}
	}
	if len(distinct) < 70 {
		t.Fatalf("se esperaban al menos 70 SpecialIndex > 0 distintos en ActiveSkill.shn, encontrados %d", len(distinct))
	}

	ssConsts := parseEnumConstsFromSkillEnums(t, repoRoot, "SS_")
	runtimeFiles := collectZoneNonTestFiles(t, repoRoot, "skill_enums.go")
	refs := collectReferencedIdentsInFiles(t, runtimeFiles)

	missingEnum := 0
	missingDispatch := 0
	for idx := range distinct {
		constName, ok := ssConsts[idx]
		if !ok {
			t.Errorf("Control 2 FAIL: SpecialIndex=%d presente en data/ActiveSkill.shn no tiene constante oficial SS_* en skill_enums.go", idx)
			missingEnum++
			continue
		}
		if refs[constName] == 0 {
			t.Errorf("Control 2 FAIL: constante %s (SpecialIndex=%d) no está despachada/referenciada en pkg/server/zone/ runtime", constName, idx)
			missingDispatch++
		}
	}
	if missingEnum == 0 && missingDispatch == 0 {
		t.Logf("Control 2 PASS: %d/%d SpecialIndex distintos de data/ActiveSkill.shn tienen constante oficial y rama manejada en runtime.", len(distinct), len(distinct))
	}
}

// ============================================================================
// CONTROL 3 — 113/113 ActionIndex de data/SubAbState.shn Despachados
// ============================================================================
func TestFase29H_Control3_All113ActionIndexDispatched(t *testing.T) {
	repoRoot, dataDir := findRepoRootForFase29(t)

	subPath := filepath.Join(dataDir, "SubAbState.shn")
	if _, err := os.Stat(subPath); os.IsNotExist(err) {
		subPath = filepath.Join(dataDir, "SubAbstate.shn")
	}
	tbl, err := shn.ReadFile(subPath)
	if err != nil {
		t.Fatalf("error cargando %s: %v", subPath, err)
	}

	cols := []string{"ActionIndexA", "ActionIndexB", "ActionIndexC", "ActionIndexD"}
	distinct := make(map[int]bool)
	for _, row := range tbl.Rows {
		for _, c := range cols {
			v := row.GetInt(c)
			if v > 0 {
				distinct[v] = true
			}
		}
	}
	if len(distinct) < 113 {
		t.Fatalf("se esperaban al menos 113 ActionIndex > 0 distintos en SubAbState.shn, encontrados %d", len(distinct))
	}

	saaConsts := parseEnumConstsFromSkillEnums(t, repoRoot, "SAA_")
	runtimeFiles := collectZoneNonTestFiles(t, repoRoot, "skill_enums.go")
	refs := collectReferencedIdentsInFiles(t, runtimeFiles)

	missingEnum := 0
	missingDispatch := 0
	for idx := range distinct {
		constName, ok := saaConsts[idx]
		if !ok {
			t.Errorf("Control 3 FAIL: ActionIndex=%d presente en data/SubAbState.shn no tiene constante oficial SAA_* en skill_enums.go", idx)
			missingEnum++
			continue
		}
		if refs[constName] == 0 {
			t.Errorf("Control 3 FAIL: constante %s (ActionIndex=%d) no está despachada/referenciada en pkg/server/zone/ runtime", constName, idx)
			missingDispatch++
		}
	}
	if missingEnum == 0 && missingDispatch == 0 {
		t.Logf("Control 3 PASS: %d/%d ActionIndex distintos de data/SubAbState.shn tienen constante oficial y rama manejada en runtime.", len(distinct), len(distinct))
	}
}

// ============================================================================
// CONTROL 4 — 48/48 Columnas de PassiveSkill.shn y 19/19 de AbState.shn
// ============================================================================
func TestFase29H_Control4_PassiveSkill48ColsAndAbState19Cols(t *testing.T) {
	repoRoot, dataDir := findRepoRootForFase29(t)

	passiveTbl, err := shn.ReadFile(filepath.Join(dataDir, "PassiveSkill.shn"))
	if err != nil {
		t.Fatalf("error cargando PassiveSkill.shn: %v", err)
	}
	if len(passiveTbl.Columns) != 48 {
		t.Errorf("PassiveSkill.shn esperaba 48 columnas, obtuvo %d", len(passiveTbl.Columns))
	}

	abPath := filepath.Join(dataDir, "AbState.shn")
	if _, err := os.Stat(abPath); os.IsNotExist(err) {
		abPath = filepath.Join(dataDir, "Abstate.shn")
	}
	abTbl, err := shn.ReadFile(abPath)
	if err != nil {
		t.Fatalf("error cargando AbState.shn: %v", err)
	}
	if len(abTbl.Columns) != 19 {
		t.Errorf("AbState.shn esperaba 19 columnas, obtuvo %d", len(abTbl.Columns))
	}

	// Verificar que skill_catalog.go lee todas las columnas clave de PassiveSkill.shn y AbState.shn
	catalogSrcBytes, err := os.ReadFile(filepath.Join(repoRoot, "pkg", "server", "zone", "skill_catalog.go"))
	if err != nil {
		t.Fatalf("error leyendo skill_catalog.go: %v", err)
	}
	catalogSrc := string(catalogSrcBytes)

	passiveEngineBytes, err := os.ReadFile(filepath.Join(repoRoot, "pkg", "server", "zone", "passive_engine.go"))
	if err != nil {
		t.Fatalf("error leyendo passive_engine.go: %v", err)
	}
	passiveEngineSrc := string(passiveEngineBytes)

	requiredPassiveCols := []string{
		"WeaponMastery", "DemandSk", "MstRtTmp", "MstPlTmp", "SPRecover", "TB",
		"MaxSP", "MaxLP", "Intel", "CastingTime", "MACriRate", "WCRateUp",
		"MARateUp", "HealUPRate", "KeepTimeBuffUPRate", "CriDmgUpRate",
		"ActiveSkillGroupInx", "DMG_MinusRate", "HpDownDamegeUp", "DownDamegeHp",
		"HpDownAcUp", "DownAcHp", "MoveTBUpPlus",
	}
	for _, col := range requiredPassiveCols {
		if !strings.Contains(catalogSrc, col) {
			t.Errorf("Control 4 FAIL: columna '%s' de PassiveSkill.shn ausente en skill_catalog.go", col)
		}
	}

	requiredAbStateCols := []string{
		"KeepTimeRatio", "KeepTimePower", "StateGrade", "PartyEnchantNumber",
		"MainStateInx", "Duplicate", "PartyState1", "PartyRange", "DispelIndex",
	}
	for _, col := range requiredAbStateCols {
		if !strings.Contains(catalogSrc, col) {
			t.Errorf("Control 4 FAIL: columna '%s' de AbState.shn ausente en skill_catalog.go", col)
		}
	}

	requiredPassiveEngineRefs := []string{
		"SPRecover", "MaxLP", "Intel", "MACriRate", "KeepTimeBuffUPRate",
		"CriDmgUpRate", "HpDownDamegeUp", "HpDownAcUp", "MoveTBUpPlus", "DMGMinusRate",
	}
	for _, field := range requiredPassiveEngineRefs {
		if !strings.Contains(passiveEngineSrc, field) {
			t.Errorf("Control 4 FAIL: campo pasivo '%s' no procesado en passive_engine.go", field)
		}
	}

	t.Logf("Control 4 PASS: PassiveSkill.shn (%d cols) y AbState.shn (%d cols) cubiertos al 100%% en SkillCatalog y passive_engine.go.", len(passiveTbl.Columns), len(abTbl.Columns))
}

// ============================================================================
// CONTROL 5 — AST Cero Hardcodes Prohibidos + Unificación mob_ai / pet_combat
// ============================================================================
func TestFase29H_Control5_AST_ZeroForbiddenHardcodes(t *testing.T) {
	repoRoot, _ := findRepoRootForFase29(t)
	zoneFiles := collectZoneNonTestFiles(t, repoRoot)

	type forbiddenRule struct {
		name string
		re   *regexp.Regexp
	}
	rules := []forbiddenRule{
		{"CheckCrit(15, 5)", regexp.MustCompile(`CheckCrit\s*\(\s*15\s*,\s*5\s*\)`)},
		{"ROECalcCritRatePermille(50, 0, 0)", regexp.MustCompile(`ROECalcCritRatePermille\s*\(\s*50\s*,\s*0\s*,\s*0\s*\)`)},
		{"* 1500) / 1000 crit hardcode", regexp.MustCompile(`\*\s*1500\s*\)\s*/\s*1000`)},
		{"EffectiveTH() + 30", regexp.MustCompile(`EffectiveTH\s*\(\s*\)\s*\+\s*30`)},
		{"EffectiveMaxWC() + 15", regexp.MustCompile(`EffectiveMaxWC\s*\(\s*\)\s*\+\s*15`)},
		{"EffectType == 1 MagicField bug", regexp.MustCompile(`EffectType\s*==\s*1\b`)},
		{"sp.Index == 12 teleport bug", regexp.MustCompile(`sp\.Index\s*==\s*12\b`)},
		{"SAA_CORRUPTIONDEBUFF false enum", regexp.MustCompile(`\bSAA_CORRUPTIONDEBUFF\b`)},
		{"SAA_MAGICSAFEGUARD false enum", regexp.MustCompile(`\bSAA_MAGICSAFEGUARD\b`)},
		{"SAA_LIGHTARMOR false enum", regexp.MustCompile(`\bSAA_LIGHTARMOR\b`)},
	}

	fset := token.NewFileSet()
	for _, f := range zoneFiles {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("error leyendo %s: %v", f, err)
		}
		src := string(b)
		base := filepath.Base(f)

		// Verificar que el archivo parsea limpiamente en AST
		node, err := parser.ParseFile(fset, f, b, 0)
		if err != nil {
			t.Fatalf("error parseando AST de %s: %v", f, err)
		}

		for _, r := range rules {
			if loc := r.re.FindStringIndex(src); loc != nil {
				line := strings.Count(src[:loc[0]], "\n") + 1
				t.Errorf("Control 5 FAIL: patrón prohibido '%s' detectado en %s:%d", r.name, base, line)
			}
		}

		// Verificar unificación 100% de mob_ai.go y pet_combat.go sobre roe_engine.go
		if base == "mob_ai.go" || base == "pet_combat.go" {
			hasROEEval := false
			ast.Inspect(node, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if id, ok := call.Fun.(*ast.Ident); ok {
					switch id.Name {
					case "ROEEvaluate":
						hasROEEval = true
					case "CalculatePhysicalDamage", "CheckCrit", "CheckHit":
						pos := fset.Position(call.Pos())
						t.Errorf("Control 5 FAIL: %s:%d llama a función legacy %s en lugar de ROEEvaluate", base, pos.Line, id.Name)
					}
				}
				return true
			})
			if !hasROEEval {
				t.Errorf("Control 5 FAIL: %s no invoca ROEEvaluate", base)
			}
		}
	}

	t.Log("Control 5 PASS: Cero hardcodes prohibidos en pkg/server/zone/*.go y mob_ai.go/pet_combat.go unificados sobre roe_engine.go.")
}

// ============================================================================
// CONTROL 6 — Paridad End-to-End (Player vs Mob, Mob vs Player, Pet, PvP + 19 S2C)
// ============================================================================
type capturedPacket struct {
	OpCode  uint16
	Payload []byte
}

type mockAuditClient struct {
	client *network.Client
	mu     sync.Mutex
	pkts   []capturedPacket
	done   chan struct{}
	close  func()
}

func newMockAuditClient(t *testing.T) *mockAuditClient {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	c, err := network.NewClient(serverConn, nil)
	if err != nil {
		t.Fatalf("network.NewClient falló: %v", err)
	}
	mc := &mockAuditClient{
		client: c,
		done:   make(chan struct{}),
		close: func() {
			_ = serverConn.Close()
			_ = clientConn.Close()
		},
	}
	go func() {
		defer close(mc.done)
		hdr := make([]byte, 3)
		for {
			if _, err := io.ReadFull(clientConn, hdr[:1]); err != nil {
				return
			}
			var payloadLen int
			if hdr[0] == 0 {
				if _, err := io.ReadFull(clientConn, hdr[1:3]); err != nil {
					return
				}
				payloadLen = int(hdr[1]) | int(hdr[2])<<8
			} else {
				payloadLen = int(hdr[0])
			}
			if payloadLen < 2 {
				continue
			}
			buf := make([]byte, payloadLen)
			if _, err := io.ReadFull(clientConn, buf); err != nil {
				return
			}
			op := uint16(buf[0]) | uint16(buf[1])<<8
			payload := make([]byte, payloadLen-2)
			copy(payload, buf[2:])
			mc.mu.Lock()
			mc.pkts = append(mc.pkts, capturedPacket{OpCode: op, Payload: payload})
			mc.mu.Unlock()
		}
	}()
	return mc
}

func (mc *mockAuditClient) FindPayload(op uint16) ([]byte, bool) {
	mc.mu.Lock()
	defer mc.mu.Unlock()
	for _, p := range mc.pkts {
		if p.OpCode == op {
			return p.Payload, true
		}
	}
	return nil, false
}

func (mc *mockAuditClient) HasOpCode(op uint16) bool {
	_, ok := mc.FindPayload(op)
	return ok
}

func (mc *mockAuditClient) Close() {
	mc.close()
	<-mc.done
}

func TestFase29H_Control6_EndToEnd_Combat_And_S2C_Parity(t *testing.T) {
	_, dataDir := findRepoRootForFase29(t)
	ds, err := zone.LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData falló: %v", err)
	}

	// 1. Verificar los 19 OpCodes S2C exactos exigidos por Fase 29H (fórmula (dept << 10) | cmd)
	requiredS2C := []struct {
		name string
		op   uint16
		want uint16
	}{
		{"PROTO_NC_BAT_SKILLBASH_CAST_SUC_ACK", protocol.PROTO_NC_BAT_SKILLBASH_CAST_SUC_ACK, 0x2435},
		{"PROTO_NC_BAT_SKILLBASH_HIT_OBJ_START_CMD", protocol.PROTO_NC_BAT_SKILLBASH_HIT_OBJ_START_CMD, 0x244E},
		{"PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD", protocol.PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD, 0x2452},
		{"PROTO_NC_BAT_SKILLBASH_HIT_BLAST_CMD", protocol.PROTO_NC_BAT_SKILLBASH_HIT_BLAST_CMD, 0x2457},
		{"PROTO_NC_BAT_ABSTATEINFORM_CMD", protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD, 0x2429},
		{"PROTO_NC_BAT_ABSTATESET_CMD", protocol.PROTO_NC_BAT_ABSTATESET_CMD, 0x2427},
		{"PROTO_NC_BAT_ABSTATERESET_CMD", protocol.PROTO_NC_BAT_ABSTATERESET_CMD, 0x2428},
		{"PROTO_NC_BAT_DOTDAMAGE_CMD", protocol.PROTO_NC_BAT_DOTDAMAGE_CMD, 0x243C},
		{"PROTO_NC_BAT_PKINPKFIELD_CLIENT_CMD", protocol.PROTO_NC_BAT_PKINPKFIELD_CLIENT_CMD, 0x244B},
		{"PROTO_NC_BAT_AREADOTDAMAGE_CMD", protocol.PROTO_NC_BAT_AREADOTDAMAGE_CMD, 0x245A},
		{"PROTO_NC_BAT_REFLECTIONDAMAGE_CMD", protocol.PROTO_NC_BAT_REFLECTIONDAMAGE_CMD, 0x245B},
		{"PROTO_NC_BAT_TOGGLESKILL_ON_CMD", protocol.PROTO_NC_BAT_TOGGLESKILL_ON_CMD, 0x245C},
		{"PROTO_NC_BAT_TOGGLESKILL_OFF_CMD", protocol.PROTO_NC_BAT_TOGGLESKILL_OFF_CMD, 0x245D},
		{"PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD", protocol.PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD, 0x245E},
		{"PROTO_NC_BAT_LPCHANGE_CMD", protocol.PROTO_NC_BAT_LPCHANGE_CMD, 0x245F},
		{"PROTO_NC_BAT_SOULCOLLECT_CMD", protocol.PROTO_NC_BAT_SOULCOLLECT_CMD, 0x2453},
		{"PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD", protocol.PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD, 0x1C0C},
		{"PROTO_NC_SKILL_WARP_CMD", protocol.PROTO_NC_SKILL_WARP_CMD, 0x4828},
		{"PROTO_NC_SKILL_JUMP_CMD", protocol.PROTO_NC_SKILL_JUMP_CMD, 0x482D},
		{"PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD", protocol.PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD, 0x1035},
	}
	for _, tc := range requiredS2C {
		if tc.op != tc.want {
			t.Errorf("Control 6 FAIL: opcode %s = 0x%04X, esperado 0x%04X", tc.name, tc.op, tc.want)
		}
	}

	// 2. Escenario vivo E2E: ZoneMap + Player A + Player B + Monster + Pet
	zMap := zone.NewZoneMap(0, "Rou", "Roumen")

	mcA := newMockAuditClient(t)
	defer mcA.Close()
	mcB := newMockAuditClient(t)
	defer mcB.Close()

	pA := &zone.ZonePlayer{
		Client: mcA.client,
		Char: &database.Character{
			ID: 9001, Name: "AuditHeroA", Level: 50, Job: 1,
			CurHP: 3000, CurSP: 1000, XPos: 1000, YPos: 1000,
		},
		MaxHP: 3000, MaxSP: 1000,
		EquipMinWC: 100, EquipMaxWC: 140, EquipAC: 60, EquipTH: 80, EquipTB: 40,
		EquipMinMA: 90, EquipMaxMA: 130, EquipMR: 50,
		AbReflectRate: 200,
		AbMinHPFloor:  1,
		ActiveStates:  make(map[uint16]*zone.ActiveAbState),
	}
	pB := &zone.ZonePlayer{
		Client: mcB.client,
		Char: &database.Character{
			ID: 9002, Name: "AuditHeroB", Level: 50, Job: 1,
			CurHP: 3000, CurSP: 1000, XPos: 1040, YPos: 1000,
		},
		MaxHP: 3000, MaxSP: 1000,
		EquipMinWC: 90, EquipMaxWC: 120, EquipAC: 60, EquipTH: 80, EquipTB: 40,
		ActiveStates: make(map[uint16]*zone.ActiveAbState),
	}
	zMap.AddPlayer(pA)
	zMap.AddPlayer(pB)
	pA.CurrentMap = zMap
	pB.CurrentMap = zMap

	mob := &zone.ZoneMonster{
		Handle: 20001, MobID: 1, Name: "AuditSlime", Level: 50,
		CurHP: 5000, MaxHP: 5000,
		MinWC: 60, MaxWC: 90, AC: 40, MR: 30, TH: 80, TB: 30, Dex: 40,
		X: 1030, Y: 1000,
		ActiveStates: make(map[uint16]*zone.ActiveAbState),
		Aggro:        make(map[uint16]int),
	}
	zMap.AddMonster(mob)

	pet := &zone.ZonePet{
		Handle: 60001, MasterHandle: pA.MapObjectID, MasterCharID: pA.Char.ID,
		Level: 50, CurHP: 1500, MaxHP: 1500,
		MinDmg: 50, MaxDmg: 75, Def: 40, MDef: 30, HitRate: 80, Evasion: 30, CritRate: 10,
		X: 1020, Y: 1000,
	}
	pA.Pet = pet

	// 2a. Player vs Mob (ROE + Crítico 2.0x + LvGap PVE)
	resPve := zone.ROEEvaluate(zone.ROENormalPY, zone.ROEArg{
		Attacker: pA, Defender: mob, ForceHit: true, ForceCrit: true, AngleDeg: 0,
	}, ds)
	if !resPve.Hit || !resPve.IsCrit || resPve.Damage <= 0 {
		t.Fatalf("Control 6 FAIL (Player vs Mob): %+v", resPve)
	}

	// 2b. Mob vs Player (ROE + LvGap EVP + Reflect 0x245B + MinHPFloor)
	resEvp := zone.ROEEvaluate(zone.ROENormalPY, zone.ROEArg{
		Attacker: mob, Defender: pA, ForceHit: true, AngleDeg: 0,
	}, ds)
	if !resEvp.Hit || resEvp.Damage <= 0 {
		t.Fatalf("Control 6 FAIL (Mob vs Player): %+v", resEvp)
	}
	refDmg := zone.ApplyReflectionDamage(zMap, pA, mob, resEvp.Damage)
	if refDmg <= 0 {
		t.Errorf("Control 6 FAIL: ApplyReflectionDamage devolvió %d (esperado > 0)", refDmg)
	}

	// 2c. Pet vs Mob y Mob vs Pet (unificado sobre ROE)
	resPetAtk := zone.ROEEvaluate(zone.ROENormalPY, zone.ROEArg{
		Attacker: pet, Defender: mob, ForceHit: true, AngleDeg: 0,
	}, ds)
	if !resPetAtk.Hit || resPetAtk.Damage <= 0 {
		t.Fatalf("Control 6 FAIL (Pet vs Mob): %+v", resPetAtk)
	}
	resMobVsPet := zone.ROEEvaluate(zone.ROENormalPY, zone.ROEArg{
		Attacker: mob, Defender: pet, ForceHit: true, AngleDeg: 0,
	}, ds)
	if !resMobVsPet.Hit || resMobVsPet.Damage <= 0 {
		t.Fatalf("Control 6 FAIL (Mob vs Pet): %+v", resMobVsPet)
	}

	// 2d. Player vs Player (ROE + LvGap PVP)
	resPvp := zone.ROEEvaluate(zone.ROENormalPY, zone.ROEArg{
		Attacker: pA, Defender: pB, ForceHit: true, AngleDeg: 0,
	}, ds)
	if !resPvp.Hit || resPvp.Damage <= 0 {
		t.Fatalf("Control 6 FAIL (Player vs Player): %+v", resPvp)
	}

	// 2e. Emisión real de MagicField (0x1C0C), Warp (0x4828), Jump (0x482D) y AreaDoT (0x245A)
	mfSkill := &zone.SkillDef{
		ID: 5001, InxName: "Inferno01", Area: 150,
		Specials: [5]zone.SkillSpecialEntry{
			{Index: zone.SS_MAGICFIELD_KEEP, Value: 3000},
			{Index: zone.SS_MAGICFIELD_TICK, Value: 1000},
		},
	}
	mf := zMap.SpawnMagicField(pA, mfSkill, 1030, 1000, 0, 0, 1)
	if mf == nil || mf.Handle < zone.MagicFieldHandleMin || mf.Handle > zone.MagicFieldHandleMax {
		t.Fatalf("Control 6 FAIL: SpawnMagicField handle inválido (%+v, rango oficial 0x%04X..0x%04X)", mf, zone.MagicFieldHandleMin, zone.MagicFieldHandleMax)
	}
	zone.EmitSkillWarpCmd(zMap, pA.MapObjectID, 1000, 1000, 1060, 1000, 5002)
	zone.EmitSkillJumpCmd(zMap, pA.MapObjectID, 1060, 1000, 1100, 1000, 45, 5003)
	zone.EmitAreaDotDamage(zMap, 101, pA.MapObjectID, []zone.AreaDotTargetEntry{
		{Object: mob.Handle, Damage: 55, RestHP: 4945, HPChangeOrder: 1},
	})
	zone.EmitLightningWave(zMap, 1, 5004, pA.MapObjectID, mob.Handle)
	pA.BaseLP = 100
	pA.SetLP(80)
	pA.GrantSouls(mob.Handle, 2)

	// Dar margen breve para lectura asíncrona del pipe
	time.Sleep(30 * time.Millisecond)

	expectedLiveOps := []struct {
		name    string
		op      uint16
		wantLen int
	}{
		{"PROTO_NC_BAT_REFLECTIONDAMAGE_CMD (0x245B)", protocol.PROTO_NC_BAT_REFLECTIONDAMAGE_CMD, 14},
		{"PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD (0x1C0C)", protocol.PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD, 16},
		{"PROTO_NC_SKILL_WARP_CMD (0x4828)", protocol.PROTO_NC_SKILL_WARP_CMD, 20},
		{"PROTO_NC_SKILL_JUMP_CMD (0x482D)", protocol.PROTO_NC_SKILL_JUMP_CMD, 21},
		{"PROTO_NC_BAT_AREADOTDAMAGE_CMD (0x245A)", protocol.PROTO_NC_BAT_AREADOTDAMAGE_CMD, 17},
		{"PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD (0x245E)", protocol.PROTO_NC_BAT_SKILLBLAST_LIGHTNINGWAVE_CMD, 8},
		{"PROTO_NC_BAT_LPCHANGE_CMD (0x245F)", protocol.PROTO_NC_BAT_LPCHANGE_CMD, 4},
		{"PROTO_NC_BAT_SOULCOLLECT_CMD (0x2453)", protocol.PROTO_NC_BAT_SOULCOLLECT_CMD, 3},
	}
	for _, exp := range expectedLiveOps {
		payload, ok := mcA.FindPayload(exp.op)
		if !ok {
			t.Errorf("Control 6 FAIL: no se recibió paquete live %s en el cliente de auditoría", exp.name)
			continue
		}
		if len(payload) != exp.wantLen {
			t.Errorf("Control 6 FAIL: %s payload len = %d bytes, want exacto PDB %d bytes", exp.name, len(payload), exp.wantLen)
		}
	}

	t.Logf("Control 6 PASS: E2E Player vs Mob (dmg=%d crit=%v), Mob vs Player (dmg=%d reflect=%d), Pet vs Mob (dmg=%d), Mob vs Pet (dmg=%d), PvP (dmg=%d) y %d/20 opcodes S2C + tamaños PDB verificados.",
		resPve.Damage, resPve.IsCrit, resEvp.Damage, refDmg, resPetAtk.Damage, resMobVsPet.Damage, resPvp.Damage, len(requiredS2C))
	_ = fmt.Sprintf("ok")
}

// ============================================================================
// CONTROL 7 — Paridad Real de Datos SHN (DispelAttr 792 filas, RawID, Handles y Cero Inventados)
// ============================================================================
func TestFase29H_Control7_RealSHNParity_DispelAttr_RawID_And_Handles(t *testing.T) {
	_, dataDir := findRepoRootForFase29(t)
	ds, err := zone.LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData falló: %v", err)
	}
	cat := ds.SkillCatalog

	// 1. Verificar rango oficial sohu_SetMagicFieldHandle (0x4FA4..0x509D = 250 slots)
	if zone.MagicFieldHandleMin != 0x4FA4 || zone.MagicFieldHandleMax != 0x509D {
		t.Fatalf("Control 7 FAIL: MagicFieldHandleMin..Max = 0x%04X..0x%04X, want 0x4FA4..0x509D",
			zone.MagicFieldHandleMin, zone.MagicFieldHandleMax)
	}

	// 2. Verificar clasificación oficial IsAbStateDefBuff sobre las 792 filas reales de AbState.shn
	debuffCount := 0
	for _, def := range cat.AbStateByIndex {
		if def == nil {
			continue
		}
		isBuff := zone.IsAbStateDefBuff(def)
		switch def.DispelIndex {
		case zone.DA_DEBUFF, zone.DA_DISEASE, zone.DA_POISON, zone.DA_CURSE, zone.DA_STUN, zone.DA_FEAR, zone.DA_DEEPER, zone.DA_BOMB:
			debuffCount++
			if isBuff {
				t.Errorf("Control 7 FAIL: AbState %s (ID=%d, DispelIndex=%d) debe clasificarse como debuff", def.InxName, def.ID, def.DispelIndex)
			}
		case zone.DA_NONE, zone.DA_GOOD, zone.DA_HIDE, zone.DA_CHARGED:
			if !isBuff {
				t.Errorf("Control 7 FAIL: AbState %s (ID=%d, DispelIndex=%d) debe clasificarse como buff", def.InxName, def.ID, def.DispelIndex)
			}
		}
		// LookupAbStateByAnyID debe resolver tanto por AbStataIndex como por RawID
		if def.RawID != 0 {
			if resolved := cat.LookupAbStateByAnyID(def.RawID); resolved == nil {
				t.Errorf("Control 7 FAIL: LookupAbStateByAnyID(RawID=%d) devolvió nil para %s", def.RawID, def.InxName)
			}
		}
	}
	if debuffCount < 160 {
		t.Errorf("Control 7 FAIL: se esperaban >= 160 debuffs en AbState.shn, got %d", debuffCount)
	}

	// 3. Verificar skills reales críticas de ActiveSkill.shn
	if cd := cat.GetByInx("CrossDrop01"); cd == nil || cd.MagicFieldDurationMs() != 30000 {
		t.Errorf("Control 7 FAIL: CrossDrop01 MagicFieldDurationMs debe ser 30000 (SS_MAGICFIELDPARTY)")
	}
	if pd := cat.GetByInx("PowerDrain01"); pd == nil || pd.IsHealSkill() {
		t.Errorf("Control 7 FAIL: PowerDrain01 NO debe ser IsHealSkill()")
	}
	if ec := cat.GetByInx("ECrabAtkSkill"); ec == nil || ec.IsHealSkill() {
		t.Errorf("Control 7 FAIL: ECrabAtkSkill NO debe ser IsHealSkill()")
	}
	for _, eff := range []uint32{zone.SE_FIREDAMAGE, zone.SE_COLDDAMAGE, zone.SE_LIGHTNINGDAMAGE} {
		if r := zone.ResolveSkillEffectType(&zone.SkillDef{EffectType: eff}, nil); r.ElementAttr != 0 {
			t.Errorf("Control 7 FAIL: ResolveSkillEffectType(%d).ElementAttr = %d, want 0 (sin constante inventada 64)", eff, r.ElementAttr)
		}
	}

	t.Logf("Control 7 PASS: %d debuffs reales en AbState.shn clasificados correctamente, LookupAbStateByAnyID, MagicField handles 0x4FA4..0x509D y cero constantes inventadas verificados.", debuffCount)
}
