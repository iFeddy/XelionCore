package zone

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
)

type mobSHNSpec struct {
	Num      int
	Name     string
	RelPath  string
	Rows     int
	Cols     int
	RecLen   int
	IsClient bool
}

var mobSHNInventory = []mobSHNSpec{
	{1, "MobInfo.shn", "MobInfo.shn", 5376, 15, 110, true},
	{2, "MobInfoServer.shn", "MobInfoServer.shn", 5376, 49, 169, false},
	{3, "MobWeapon.shn", "MobWeapon.shn", 5179, 22, 154, false},
	{4, "MobKillAble.shn", "MobKillAble.shn", 3, 4, 9, false},
	{5, "MobKillAnnounce.shn", "MobKillAnnounce.shn", 11, 2, 10, false},
	{6, "MobAutoAction.shn", "MobAutoAction.shn", 4, 8, 83, false},
	{7, "MobConditionServer.shn", "MobConditionServer.shn", 6, 5, 47, false},
	{8, "MobViewInfo.shn", "MobViewInfo.shn", 5376, 17, 311, true},
	{9, "NPCViewInfo.shn", "NPCViewInfo.shn", 784, 29, 634, true},
	{10, "MobSpecies.shn", "MobSpecies.shn", 3386, 5, 136, false},
	{11, "MobResist.shn", "MobResist.shn", 37, 11, 54, false},
	{12, "MobAbStateDropSetting.shn", "MobAbStateDropSetting.shn", 6, 4, 73, false},
	{13, "MobKillLog.shn", "MobKillLog.shn", 26, 1, 6, false},
	{14, "MobLifeTime.shn", "MobLifeTime.shn", 47, 2, 36, false},
	{15, "MobRegenAni.shn", "MobRegenAni.shn", 3, 4, 69, false},
	{16, "NpcSchedule.shn", "NpcSchedule.shn", 0, 9, 44, false},
	{17, "MobNoFadeIn.shn", "MobNoFadeIn.shn", 75, 1, 34, true},
	{18, "MobConditionView.shn", filepath.Join("View", "MobConditionView.shn"), 39, 4, 43, true},
	{19, "MobCoordinate.shn", filepath.Join("Client", "MobCoordinate.shn"), 7868, 8, 38, true},
	{20, "MobKillAnnounceText.shn", filepath.Join("Client", "MobKillAnnounceText.shn"), 11, 2, 134, true},
	{21, "MobRandomIdleAni.shn", filepath.Join("Client", "MobRandomIdleAni.shn"), 6, 2, 38, true},
	{22, "NpcDialogData.shn", filepath.Join("Client", "NpcDialogData.shn"), 464, 3, 67, true},
}

func sha256File(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestMobSHNParity_Fase1(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	loaded := make(map[string]*shn.File, len(mobSHNInventory))

	// 1. Esquema y parseo de los 22 SHNs
	t.Run("SchemaAndParse", func(t *testing.T) {
		for _, spec := range mobSHNInventory {
			p := filepath.Join(dataDir, spec.RelPath)
			f, err := shn.ReadFile(p)
			if err != nil {
				t.Fatalf("#%02d %s: ReadFile error: %v", spec.Num, spec.Name, err)
			}
			if len(f.Rows) != int(f.RecordCount) {
				t.Errorf("#%02d %s: len(Rows)=%d != RecordCount=%d", spec.Num, spec.Name, len(f.Rows), f.RecordCount)
			}
			if len(f.Rows) != spec.Rows {
				t.Errorf("#%02d %s: rows=%d, want %d", spec.Num, spec.Name, len(f.Rows), spec.Rows)
			}
			if len(f.Columns) != spec.Cols {
				t.Errorf("#%02d %s: cols=%d, want %d", spec.Num, spec.Name, len(f.Columns), spec.Cols)
			}
			if f.RowSize != spec.RecLen {
				t.Errorf("#%02d %s: recLen=%d, want %d", spec.Num, spec.Name, f.RowSize, spec.RecLen)
			}
			loaded[spec.Name] = f
		}
	})

	// 2. Paridad 1:1 MobInfo == MobInfoServer == MobViewInfo
	t.Run("OneToOneParity", func(t *testing.T) {
		mi := loaded["MobInfo.shn"]
		mis := loaded["MobInfoServer.shn"]
		mvi := loaded["MobViewInfo.shn"]

		if len(mi.Rows) != len(mis.Rows) || len(mi.Rows) != len(mvi.Rows) {
			t.Fatalf("row count mismatch: MobInfo=%d MobInfoServer=%d MobViewInfo=%d",
				len(mi.Rows), len(mis.Rows), len(mvi.Rows))
		}

		// MobInfo == MobViewInfo debe ser 100% estricto 1:1 por ID e InxName.
		for i := range mi.Rows {
			idA := mi.Rows[i].GetUint16("ID")
			inxA := strings.TrimSpace(mi.Rows[i].GetString("InxName"))
			idV := mvi.Rows[i].GetUint16("ID")
			inxV := strings.TrimSpace(mvi.Rows[i].GetString("InxName"))
			if idA != idV || inxA != inxV {
				t.Errorf("MobViewInfo row %d mismatch: MobInfo=(%d,%q) vs MobViewInfo=(%d,%q)",
					i, idA, inxA, idV, inxV)
				break
			}
		}

		// MobInfo == MobInfoServer debe ser 100% estricto 1:1 por ID e InxName.
		var idMismatches, inxMismatches int
		for i := range mi.Rows {
			idA := uint32(mi.Rows[i].GetUint16("ID"))
			inxA := strings.TrimSpace(mi.Rows[i].GetString("InxName"))
			idS := mis.Rows[i].GetUint32("ID")
			inxS := strings.TrimSpace(mis.Rows[i].GetString("InxName"))
			if idA != idS {
				idMismatches++
			}
			if !strings.EqualFold(inxA, inxS) {
				inxMismatches++
			}
		}
		if idMismatches > 0 || inxMismatches > 0 {
			t.Errorf("MobInfo vs MobInfoServer 1:1 mismatch: idMismatches=%d inxMismatches=%d",
				idMismatches, inxMismatches)
		}
	})

	// 3. Duplicados data/ vs data/View/ (SHA-256 idéntico)
	t.Run("ViewDuplicatesSHA256", func(t *testing.T) {
		for _, name := range []string{"MobViewInfo.shn", "NPCViewInfo.shn"} {
			hRoot := sha256File(t, filepath.Join(dataDir, name))
			hView := sha256File(t, filepath.Join(dataDir, "View", name))
			if hRoot != hView {
				t.Errorf("%s SHA-256 mismatch between data/ (%s) and data/View/ (%s)", name, hRoot, hView)
			}
		}
	})

	// 4. Claves foráneas
	t.Run("ForeignKeys", func(t *testing.T) {
		mi := loaded["MobInfo.shn"]
		miByID := make(map[uint32]string, len(mi.Rows))
		miByInx := make(map[string]uint32, len(mi.Rows))
		for _, r := range mi.Rows {
			id := uint32(r.GetUint16("ID"))
			inx := strings.ToLower(strings.TrimSpace(r.GetString("InxName")))
			miByID[id] = inx
			miByInx[inx] = id
		}

		// Tablas con FK estricto 0 huérfanos contra MobInfo.InxName
		strictInxFKs := []struct {
			file string
			col  string
		}{
			{"MobAutoAction.shn", "MobInx"},
			{"MobConditionServer.shn", "MobInx"},
			{"MobAbStateDropSetting.shn", "MobInx"},
			{"MobLifeTime.shn", "MobIndex"},
			{"MobRegenAni.shn", "MobIDX"},
			{"MobConditionView.shn", "MobInx"},
			{"MobRandomIdleAni.shn", "MobInx"},
		}
		for _, fk := range strictInxFKs {
			f := loaded[fk.file]
			for i, r := range f.Rows {
				v := strings.TrimSpace(r.GetString(fk.col))
				if v == "" || v == "-" {
					continue
				}
				if _, ok := miByInx[strings.ToLower(v)]; !ok {
					t.Errorf("%s row %d: orphan %s=%q not in MobInfo.InxName", fk.file, i, fk.col, v)
				}
			}
		}

		// Tablas con huérfanos conocidos upstream (reportar conteo para auditoría)
		auditInxFKs := []struct {
			file string
			col  string
		}{
			{"MobWeapon.shn", "InxName"},
			{"MobSpecies.shn", "MobName"},
			{"MobNoFadeIn.shn", "MobInx"},
			{"NpcDialogData.shn", "MobIDX"},
		}
		for _, fk := range auditInxFKs {
			f := loaded[fk.file]
			orphans := 0
			for _, r := range f.Rows {
				v := strings.TrimSpace(r.GetString(fk.col))
				if v == "" || v == "-" {
					continue
				}
				if _, ok := miByInx[strings.ToLower(v)]; !ok {
					orphans++
				}
			}
			t.Logf("FK audit %s.%s -> MobInfo.InxName: rows=%d orphans=%d", fk.file, fk.col, len(f.Rows), orphans)
		}

		// MobInfoServer.ResIndex -> MobResist.InxName (estricto 0 huérfanos)
		mr := loaded["MobResist.shn"]
		mrKeys := make(map[string]struct{}, len(mr.Rows))
		for _, r := range mr.Rows {
			mrKeys[strings.ToLower(strings.TrimSpace(r.GetString("InxName")))] = struct{}{}
		}
		mis := loaded["MobInfoServer.shn"]
		for i, r := range mis.Rows {
			res := strings.TrimSpace(r.GetString("ResIndex"))
			if res == "" || res == "-" {
				continue
			}
			if _, ok := mrKeys[strings.ToLower(res)]; !ok {
				t.Errorf("MobInfoServer row %d: orphan ResIndex=%q not in MobResist.InxName", i, res)
			}
		}

		// MobViewInfo.NpcViewIndex -> NPCViewInfo.TypeIndex
		nvi := loaded["NPCViewInfo.shn"]
		nviKeys := make(map[uint16]struct{}, len(nvi.Rows))
		for _, r := range nvi.Rows {
			nviKeys[r.GetUint16("TypeIndex")] = struct{}{}
		}
		nviOrphans := 0
		for _, r := range loaded["MobViewInfo.shn"].Rows {
			idx := r.GetUint16("NpcViewIndex")
			if idx != 0 {
				if _, ok := nviKeys[idx]; !ok {
					nviOrphans++
				}
			}
		}
		t.Logf("FK audit MobViewInfo.NpcViewIndex -> NPCViewInfo.TypeIndex: orphans=%d", nviOrphans)

		// MobCoordinate.Mob_ID -> MobInfo.ID (estricto 0 huérfanos)
		for i, r := range loaded["MobCoordinate.shn"].Rows {
			id := uint32(r.GetUint16("Mob_ID"))
			if _, ok := miByID[id]; !ok {
				t.Errorf("MobCoordinate row %d: orphan Mob_ID=%d not in MobInfo.ID", i, id)
				break
			}
		}

		// MobKillAnnounce.MobID -> MobInfo.ID y TextIndex -> MobKillAnnounceText.TextIndex
		mkat := loaded["MobKillAnnounceText.shn"]
		textKeys := make(map[int]struct{}, len(mkat.Rows))
		for _, r := range mkat.Rows {
			textKeys[r.GetInt("TextIndex")] = struct{}{}
		}
		for i, r := range loaded["MobKillAnnounce.shn"].Rows {
			mobID := r.GetUint32("MobID")
			if _, ok := miByID[mobID]; !ok {
				t.Errorf("MobKillAnnounce row %d: orphan MobID=%d not in MobInfo.ID", i, mobID)
			}
			txtIdx := r.GetInt("TextIndex")
			if _, ok := textKeys[txtIdx]; !ok {
				t.Errorf("MobKillAnnounce row %d: orphan TextIndex=%d not in MobKillAnnounceText", i, txtIdx)
			}
		}

		// MobKillLog.MobID -> MobInfo.ID (estricto 0 huérfanos)
		mklOrphans := 0
		for i, r := range loaded["MobKillLog.shn"].Rows {
			mobID := r.GetUint32("MobID")
			if _, ok := miByID[mobID]; !ok {
				t.Errorf("MobKillLog row %d: orphan MobID=%d not in MobInfo.ID", i, mobID)
				mklOrphans++
			}
		}
		if mklOrphans != 0 {
			t.Errorf("MobKillLog.MobID -> MobInfo.ID: expected 0 orphans, got %d", mklOrphans)
		}
	})

	// 5. Paridad Cliente: los 9 SHNs de cliente idénticos en AstraClient/ressystem/
	t.Run("ClientRessystemParity", func(t *testing.T) {
		clientDir := filepath.Join("..", "..", "..", "..", "AstraClient", "ressystem")
		if _, err := os.Stat(clientDir); err != nil {
			t.Skipf("AstraClient/ressystem not present at %s: %v", clientDir, err)
		}
		for _, spec := range mobSHNInventory {
			if !spec.IsClient {
				continue
			}
			hServer := sha256File(t, filepath.Join(dataDir, spec.RelPath))
			hClient := sha256File(t, filepath.Join(clientDir, spec.Name))
			if hServer != hClient {
				t.Errorf("#%02d %s: SHA-256 mismatch vs AstraClient/ressystem/ (server=%s client=%s)",
					spec.Num, spec.Name, hServer, hClient)
			}
		}
	})
}
