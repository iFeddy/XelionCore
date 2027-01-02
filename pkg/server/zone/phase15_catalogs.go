package zone

import (
	"encoding/binary"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
)

// loadSHNWithFallback intenta cargar una tabla desde DataStore RAM y, si no está en los 180
// archivos base, la lee desde disco (data/ o data/View/) y la cachea inmediatamente en ds.SHNTables.
func (ds *DataStore) loadSHNWithFallback(dataDir string, names ...string) *shn.File {
	for _, name := range names {
		if ds != nil {
			if f := ds.GetSHN(name); f != nil {
				return f
			}
		}
		if dataDir != "" {
			for _, sub := range []string{name + ".shn", filepath.Join("View", name+".shn")} {
				if f, err := shn.ReadFile(filepath.Join(dataDir, sub)); err == nil {
					if ds != nil {
						if ds.SHNTables == nil {
							ds.SHNTables = make(map[string]*shn.File)
						}
						base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
						ds.SHNTables[base] = f
						ds.SHNTables[strings.ToLower(base)] = f
					}
					return f
				}
			}
		}
	}
	return nil
}

// QuestMobReq define un requisito de cacería de una misión (QuestData.shn).
type QuestMobReq struct {
	Enabled        bool
	MobOrSpeciesID uint16
	IsSpecies      bool
	Count          uint8
}

// QuestItemReq define un requisito de recolección de ítem (QuestData.shn).
type QuestItemReq struct {
	Enabled bool
	ItemID  uint16
	Count   uint16
}

// QuestDropDef define un drop especial de misión cuando un mob muere (stride 0x20 en QuestData.shn).
type QuestDropDef struct {
	Enabled   bool
	IsSpecies bool
	MobID     uint16
	ItemID    uint16
	DropRate  uint32 // sobre 1,000,000 (1000000 = 100%)
	MinCount  uint16
	MaxCount  uint16
}

// QuestRewardDef define un ítem de recompensa fijo (Mode=1) o seleccionable (Mode=2).
type QuestRewardDef struct {
	Mode   uint8 // 1=Fixed, 2=Select
	Type   uint8 // 2=Item
	ItemID uint16
	Count  uint16
}

// QuestDef representa una misión completa parseada desde QuestData.shn + QuestDialog.shn + QuestScript.shn.
type QuestDef struct {
	QuestID        uint16
	TitleDialogID  uint32
	DescDialogID   uint32
	Title          string
	Desc           string
	QuestType      uint8 // hdr[0x11]
	IsRepeatable   bool  // hdr[0x12] != 0 || hdr[0x18] != 0 || hdr[0x58] != 0
	IsDaily        bool  // hdr[0x19] != 0
	CheckLevel     bool
	MinLevel       uint8
	MaxLevel       uint8
	Enabled        bool // hdr[0x1D] != 0 (StartNPC habilitado / misión activa)
	StartNPCID     uint16
	CheckPrevQuest bool
	PrevQuestID    uint16
	CheckClass     bool  // hdr[0x3E] != 0
	RequiredClass  uint8 // hdr[0x3F]
	HasEndNPC      bool  // hdr[0x5C] != 0
	EndNPCID       uint16
	MobKills       []QuestMobReq
	ItemCollects   []QuestItemReq
	Drops          []QuestDropDef
	ExpEnabled     bool
	RewardExp      uint32
	MoneyEnabled   bool
	RewardMoney    uint32
	Rewards        []QuestRewardDef
	ScriptID       uint16
	ScriptStart    string // columna ScriptStart de QuestData.shn
	ScriptDoing    string // columna ScriptDoing de QuestData.shn
	ScriptEnd      string // columna ScriptEnd de QuestData.shn
}

// QuestCatalog almacena las misiones, diálogos, scripts QSC y especies de QuestSpecies.shn.
type QuestCatalog struct {
	ByID         map[uint16]*QuestDef
	Dialogs      map[uint32]string
	Scripts      map[uint16]string
	SpeciesMobs  map[uint16][]uint16 // SpeciesID -> []MobID
	MobToSpecies map[uint16][]uint16 // MobID -> []SpeciesID
}

// GetQuest retorna la definición oficial de una misión.
func (c *QuestCatalog) GetQuest(id uint16) *QuestDef {
	if c == nil {
		return nil
	}
	return c.ByID[id]
}

// GetDialog retorna un diálogo oficial de QuestDialog.shn.
func (c *QuestCatalog) GetDialog(id uint32) string {
	if c == nil {
		return ""
	}
	return c.Dialogs[id]
}

// GetScript retorna el script QSC oficial de QuestScript.shn.
func (c *QuestCatalog) GetScript(id uint16) string {
	if c == nil {
		return ""
	}
	return c.Scripts[id]
}

// BuildQuestCatalog indexa QuestData.shn, QuestDialog.shn, QuestScript.shn y QuestSpecies.shn.
func BuildQuestCatalog(ds *DataStore, dataDir string) *QuestCatalog {
	cat := &QuestCatalog{
		ByID:         make(map[uint16]*QuestDef),
		Dialogs:      make(map[uint32]string),
		Scripts:      make(map[uint16]string),
		SpeciesMobs:  make(map[uint16][]uint16),
		MobToSpecies: make(map[uint16][]uint16),
	}

	if f := ds.loadSHNWithFallback(dataDir, "QuestDialog"); f != nil {
		for _, r := range f.Rows {
			id := r.GetUint32At(0)
			txt := r.GetString("Dialog")
			if txt == "" && r.ColumnCount() > 1 {
				txt = strings.TrimRight(string(r.GetBytesAt(1)), "\x00")
			}
			if id > 0 {
				cat.Dialogs[id] = txt
			}
		}
	}

	if f := ds.loadSHNWithFallback(dataDir, "QuestScript"); f != nil {
		for _, r := range f.Rows {
			id := uint16(r.GetIntAt(0))
			scr := r.GetString("Script")
			if scr == "" && r.ColumnCount() > 1 {
				scr = strings.TrimRight(string(r.GetBytesAt(1)), "\x00")
			}
			if id > 0 {
				cat.Scripts[id] = scr
			}
		}
	}

	if f := ds.loadSHNWithFallback(dataDir, "QuestSpecies"); f != nil {
		for _, r := range f.Rows {
			spID := uint16(r.GetIntAt(0))
			for col := 1; col < r.ColumnCount(); col++ {
				mobName := strings.TrimSpace(strings.TrimRight(string(r.GetBytesAt(col)), "\x00"))
				if mobName == "" || mobName == "-" {
					continue
				}
				var mobID uint16
				if ds.MobCatalog != nil {
					if tmpl := ds.MobCatalog.LookupTemplate(mobName); tmpl != nil {
						mobID = tmpl.ID
					}
				}
				if mobID == 0 {
					mobID = uint16(r.GetIntAt(col))
				}
				if mobID > 0 {
					cat.SpeciesMobs[spID] = append(cat.SpeciesMobs[spID], mobID)
					cat.MobToSpecies[mobID] = append(cat.MobToSpecies[mobID], spID)
				}
			}
		}
	}

	if f := ds.loadSHNWithFallback(dataDir, "QuestData"); f != nil {
		for _, r := range f.Rows {
			hdr := r.GetBytes("HeaderData")
			if len(hdr) < 680 {
				continue
			}
			qid := uint16(binary.LittleEndian.Uint32(hdr[0x04:0x08]))
			if qid == 0 {
				continue
			}
			titleID := binary.LittleEndian.Uint32(hdr[0x08:0x0C])
			descID := binary.LittleEndian.Uint32(hdr[0x0C:0x10])
			q := &QuestDef{
				QuestID:        qid,
				TitleDialogID:  titleID,
				DescDialogID:   descID,
				Title:          cat.Dialogs[titleID],
				Desc:           cat.Dialogs[descID],
				QuestType:      hdr[0x11],
				IsRepeatable:   hdr[0x12] != 0 || hdr[0x18] != 0 || hdr[0x58] != 0,
				IsDaily:        hdr[0x19] != 0,
				CheckLevel:     hdr[0x1A] != 0,
				MinLevel:       hdr[0x1B],
				MaxLevel:       hdr[0x1C],
				Enabled:        hdr[0x1D] != 0 || binary.LittleEndian.Uint16(hdr[0x1E:0x20]) != 0 || binary.LittleEndian.Uint16(hdr[0x5E:0x60]) != 0,
				StartNPCID:     binary.LittleEndian.Uint16(hdr[0x1E:0x20]),
				CheckPrevQuest: binary.LittleEndian.Uint16(hdr[0x38:0x3A]) != 0,
				PrevQuestID:    binary.LittleEndian.Uint16(hdr[0x3A:0x3C]),
				CheckClass:     hdr[0x3E] != 0,
				RequiredClass:  hdr[0x3F],
				HasEndNPC:      binary.LittleEndian.Uint16(hdr[0x5C:0x5E]) != 0,
				EndNPCID:       binary.LittleEndian.Uint16(hdr[0x5E:0x60]),
				ExpEnabled:     binary.LittleEndian.Uint16(hdr[0x204:0x206]) != 0,
				RewardExp:      binary.LittleEndian.Uint32(hdr[0x208:0x20C]),
				MoneyEnabled:   hdr[0x210] != 0,
				RewardMoney:    binary.LittleEndian.Uint32(hdr[0x214:0x218]),
				ScriptID:       qid,
				ScriptStart:    strings.TrimRight(r.GetString("ScriptStart"), "\x00"),
				ScriptDoing:    strings.TrimRight(r.GetString("ScriptDoing"), "\x00"),
				ScriptEnd:      strings.TrimRight(r.GetString("ScriptEnd"), "\x00"),
			}
			// MobKill slots: 4 slots de 8 bytes desde 0x64 (0x64, 0x6C, 0x74, 0x7C)
			for i := 0; i < 4; i++ {
				off := 0x64 + i*8
				if off+8 <= len(hdr) {
					en := binary.LittleEndian.Uint16(hdr[off:off+2]) != 0
					mobOrSp := binary.LittleEndian.Uint16(hdr[off+2 : off+4])
					isSp := hdr[off+4] != 0
					cnt := hdr[off+5]
					if en && mobOrSp > 0 && cnt > 0 {
						q.MobKills = append(q.MobKills, QuestMobReq{
							Enabled:        en,
							MobOrSpeciesID: mobOrSp,
							IsSpecies:      isSp,
							Count:          cnt,
						})
					}
				}
			}
			// ItemCollect slots: 5 slots de 6 bytes desde 0x84 (0x84..0xA1)
			for i := 0; i < 5; i++ {
				off := 0x84 + i*6
				if off+6 <= len(hdr) {
					en := binary.LittleEndian.Uint16(hdr[off:off+2]) != 0
					itemID := binary.LittleEndian.Uint16(hdr[off+2 : off+4])
					cnt := binary.LittleEndian.Uint16(hdr[off+4 : off+6])
					if en && itemID > 0 && cnt > 0 {
						q.ItemCollects = append(q.ItemCollects, QuestItemReq{
							Enabled: en,
							ItemID:  itemID,
							Count:   cnt,
						})
					}
				}
			}
			// QuestDrop slots: 10 slots de 32 bytes (0x20) desde 0xC0..0x1FF
			// Layout: +0x00 Enabled(u32), +0x04 IsSpecies(u32), +0x08 MobID(u32), +0x0C ActionType(u32),
			//         +0x10 ItemID(u32), +0x14 DropRate(u32 sobre 1,000,000), +0x18 MinCount(u32), +0x1C MaxCount(u32)
			for i := 0; i < 10; i++ {
				off := 0xC0 + i*0x20
				if off+0x20 <= 0x200 && off+0x20 <= len(hdr) {
					en := binary.LittleEndian.Uint32(hdr[off:off+4]) != 0
					isSp := binary.LittleEndian.Uint32(hdr[off+4:off+8]) != 0 && binary.LittleEndian.Uint32(hdr[off+4:off+8]) == 2
					mobID := uint16(binary.LittleEndian.Uint32(hdr[off+8 : off+12]))
					itemID := uint16(binary.LittleEndian.Uint32(hdr[off+16 : off+20]))
					rate := binary.LittleEndian.Uint32(hdr[off+20 : off+24])
					minCnt := uint16(binary.LittleEndian.Uint32(hdr[off+24 : off+28]))
					maxCnt := uint16(binary.LittleEndian.Uint32(hdr[off+28 : off+32]))
					if en && mobID > 0 && itemID > 0 {
						if minCnt == 0 {
							minCnt = 1
						}
						if maxCnt < minCnt {
							maxCnt = minCnt
						}
						q.Drops = append(q.Drops, QuestDropDef{
							Enabled:   en,
							IsSpecies: isSp,
							MobID:     mobID,
							ItemID:    itemID,
							DropRate:  rate,
							MinCount:  minCnt,
							MaxCount:  maxCnt,
						})
					}
				}
			}
			// Recompensas (stride 12 bytes desde 0x21C)
			for off := 0x21C; off+8 <= len(hdr); off += 12 {
				mode := hdr[off]
				typ := hdr[off+1]
				itemID := binary.LittleEndian.Uint16(hdr[off+4 : off+6])
				cnt := binary.LittleEndian.Uint16(hdr[off+6 : off+8])
				if mode != 0 && itemID > 0 {
					if cnt == 0 {
						cnt = 1
					}
					q.Rewards = append(q.Rewards, QuestRewardDef{
						Mode:   mode,
						Type:   typ,
						ItemID: itemID,
						Count:  cnt,
					})
				}
			}
			cat.ByID[qid] = q
		}
	}
	return cat
}

// KQDef define una Kingdom Quest desde KingdomQuest.shn y KingdomQuestMap.shn.
type KQDef struct {
	ID            uint16
	Title         string
	LimitTimeSec  int
	StartWaitSec  int
	MinLevel      uint8
	MaxLevel      uint8
	MinPlayers    int
	MaxPlayers    int
	DemandQuest   uint16
	DemandItem    uint16
	DemandMobKill uint16
	RewardIndex   string
	ScriptName    string
	BaseMap       string
	Maps          []string
}

// KQRewardItem define una recompensa posible dentro de KingdomQuestRew.shn.
type KQRewardItem struct {
	ItemInx string
	Rate    int
}

// KQRewardGroup agrupa las recompensas de KingdomQuestRew.shn por IndexString.
type KQRewardGroup struct {
	IndexString string
	BoxItemInx  string
	Items       []KQRewardItem
}

// KQCatalog almacena las definiciones de Kingdom Quest y sus recompensas.
type KQCatalog struct {
	ByID        map[uint16]*KQDef
	ByMap       map[string]*KQDef
	RewardByKey map[string]*KQRewardGroup
}

// BuildKQCatalog carga KingdomQuest.shn, KingdomQuestMap.shn y KingdomQuestRew.shn.
func BuildKQCatalog(ds *DataStore, dataDir string) *KQCatalog {
	cat := &KQCatalog{
		ByID:        make(map[uint16]*KQDef),
		ByMap:       make(map[string]*KQDef),
		RewardByKey: make(map[string]*KQRewardGroup),
	}

	mapsByID := make(map[uint16][]string)
	if fm := ds.loadSHNWithFallback(dataDir, "KingdomQuestMap"); fm != nil {
		for _, r := range fm.Rows {
			id := uint16(r.GetIntAt(0))
			if id == 0 {
				id = r.GetUint16("ID")
			}
			var mList []string
			for _, col := range fm.Columns {
				if strings.HasPrefix(col.Name, "Map") || col.Name == "BaseMap" {
					mName := strings.TrimSpace(r.GetString(col.Name))
					if mName != "" && mName != "-" {
						mList = append(mList, mName)
					}
				}
			}
			if id > 0 && len(mList) > 0 {
				mapsByID[id] = mList
			}
		}
	}

	if fkq := ds.loadSHNWithFallback(dataDir, "KingdomQuest"); fkq != nil {
		for _, r := range fkq.Rows {
			id := uint16(r.GetInt("ID"))
			if id == 0 {
				id = uint16(r.GetIntAt(0))
			}
			if id == 0 {
				continue
			}
			def := &KQDef{
				ID:            id,
				Title:         strings.TrimSpace(r.GetString("Title")),
				LimitTimeSec:  r.GetInt("LimitTime"),
				StartWaitSec:  r.GetInt("StartWaitTime"),
				MinLevel:      uint8(r.GetInt("MinLevel")),
				MaxLevel:      uint8(r.GetInt("MaxLevel")),
				MinPlayers:    r.GetInt("MinPlayers"),
				MaxPlayers:    r.GetInt("MaxPlayers"),
				DemandQuest:   uint16(r.GetInt("DemandQuest")),
				DemandItem:    uint16(r.GetInt("DemandItem")),
				DemandMobKill: uint16(r.GetInt("DemandMobKill")),
				RewardIndex:   strings.TrimSpace(r.GetString("RewardIndex")),
				ScriptName:    strings.TrimSpace(r.GetString("ScriptLanguage")),
				Maps:          mapsByID[id],
			}
			if def.LimitTimeSec <= 0 {
				def.LimitTimeSec = 1800
			}
			if len(def.Maps) > 0 {
				def.BaseMap = def.Maps[0]
				for _, m := range def.Maps {
					cat.ByMap[strings.ToLower(m)] = def
				}
			}
			if def.ScriptName != "" && !strings.Contains(def.ScriptName, "/") {
				cat.ByMap[strings.ToLower(def.ScriptName)] = def
			}
			cat.ByID[id] = def
		}
	}

	if fr := ds.loadSHNWithFallback(dataDir, "KingdomQuestRew"); fr != nil {
		// KingdomQuestRew.shn: cols 0=ID, 1=IndexString, 2=KQBoxItemIDX,
		// cols 3..17 = Reward[0..14] (uint16 RewardHandle -> ShineReward.shn),
		// cols 18..32 = RewardRate[0..14] (uint16)
		srByHandle := make(map[uint16]string)
		if fsr := ds.loadSHNWithFallback(dataDir, "ShineReward"); fsr != nil {
			for i := range fsr.Rows {
				sr := &fsr.Rows[i]
				if h := sr.GetUint16("RewardHandle"); h > 0 {
					srByHandle[h] = strings.TrimSpace(sr.GetString("Argument"))
				}
			}
		}
		for i := range fr.Rows {
			r := &fr.Rows[i]
			idxStr := strings.TrimSpace(r.GetString("IndexString"))
			if idxStr == "" {
				continue
			}
			grp := &KQRewardGroup{
				IndexString: idxStr,
				BoxItemInx:  strings.TrimSpace(r.GetString("KQBoxItemIDX")),
			}
			for slot := 0; slot < 15 && 18+slot < r.ColumnCount(); slot++ {
				handle := r.GetUint16At(3 + slot)
				if handle == 0 {
					continue
				}
				rate := int(r.GetUint16At(18 + slot))
				if rate <= 0 {
					rate = 100
				}
				itemInx := srByHandle[handle]
				if itemInx == "" {
					itemInx = fmt.Sprintf("%d", handle)
				}
				grp.Items = append(grp.Items, KQRewardItem{ItemInx: itemInx, Rate: rate})
			}
			cat.RewardByKey[strings.ToLower(idxStr)] = grp
		}
	}
	return cat
}

// GTSkillDef define un skill especial del Guild Tournament (GuildTournamentSkill.shn, 6 cols).
type GTSkillDef struct {
	MapType    uint16
	Index      uint32
	DeathPoint uint32
	StaName    string
	TargetType uint32
	DelayTime  uint32
}

// GTRewardDef define una recompensa de Guild Tournament (GuildTournamentReward.shn, 11 cols).
type GTRewardDef struct {
	Rank        uint8
	RewardGroup uint16
	RewardType  uint16
	Value1      uint32
	Value2      uint32
	Value3      uint32
	IOStr       uint32
	IOCon       uint32
	IODex       uint32
	IOInt       uint32
	IOMen       uint32
}

// GTLvGapDef modela una fila de GuildTournamentLvGap.shn (3 cols).
type GTLvGapDef struct {
	MapType   uint16
	LvGap     uint32
	PointRate uint16
}

// GTOccupyDef modela una fila de GuildTournamentOccupy.shn (3 cols).
type GTOccupyDef struct {
	MapType      uint16
	OccupyTimeMs uint32
	Score        uint32
}

// GTCatalog almacena todas las tablas GuildTournament*.shn y GTWinScore.shn en Zone.
type GTCatalog struct {
	MinLv        uint8
	MinMem       uint8
	JoinMoney    uint64
	OccupySec    uint32
	OccupyTimeMs uint32
	OccupyScore  uint32
	OccupyByMap  map[uint16]GTOccupyDef
	WinScore     uint32
	MasterBuffs  map[uint16]string
	LvGaps       []GTLvGapDef
	GradeScores  map[uint16][7][7]uint16
	Skills       map[uint32]*GTSkillDef
	Rewards      []GTRewardDef
}

// BuildGTCatalog carga todas las tablas GuildTournament*.shn y GTWinScore.shn (100% columnas).
func BuildGTCatalog(ds *DataStore, dataDir string) *GTCatalog {
	cat := &GTCatalog{
		MinLv:        1,
		MinMem:       1,
		OccupySec:    10,
		OccupyTimeMs: 60000,
		OccupyScore:  20,
		WinScore:     4000,
		OccupyByMap:  make(map[uint16]GTOccupyDef),
		MasterBuffs:  make(map[uint16]string),
		GradeScores:  make(map[uint16][7][7]uint16),
		Skills:       make(map[uint32]*GTSkillDef),
	}
	if fr := ds.loadSHNWithFallback(dataDir, "GuildTournamentRequire"); fr != nil && len(fr.Rows) > 0 {
		r := fr.Rows[0]
		if v := r.GetInt("MinLv"); v > 0 {
			cat.MinLv = uint8(v)
		}
		if v := r.GetInt("MinMem"); v > 0 {
			cat.MinMem = uint8(v)
		}
		cat.JoinMoney = uint64(r.GetInt("JoinMoney"))
	}
	if fo := ds.loadSHNWithFallback(dataDir, "GuildTournamentOccupy"); fo != nil && len(fo.Rows) > 0 {
		for i, r := range fo.Rows {
			mt := uint16(r.GetInt("MAP_TYPE"))
			occMs := uint32(r.GetInt("OccupyTime"))
			sc := uint32(r.GetInt("Score"))
			cat.OccupyByMap[mt] = GTOccupyDef{MapType: mt, OccupyTimeMs: occMs, Score: sc}
			if i == 0 {
				if occMs > 0 {
					cat.OccupySec = occMs
					cat.OccupyTimeMs = occMs
				}
				if sc > 0 {
					cat.OccupyScore = sc
				}
			}
		}
	}
	if fw := ds.loadSHNWithFallback(dataDir, "GTWinScore"); fw != nil && len(fw.Rows) > 0 {
		if v := uint32(fw.Rows[0].GetInt("WinScore")); v > 0 {
			cat.WinScore = v
		}
	}
	if fm := ds.loadSHNWithFallback(dataDir, "GuildTournamentMasterBuff"); fm != nil {
		for _, r := range fm.Rows {
			mt := uint16(r.GetInt("MAP_TYPE"))
			st := strings.TrimSpace(r.GetString("StateName"))
			if st != "" {
				cat.MasterBuffs[mt] = st
			}
		}
	}
	if flg := ds.loadSHNWithFallback(dataDir, "GuildTournamentLvGap"); flg != nil {
		for _, r := range flg.Rows {
			cat.LvGaps = append(cat.LvGaps, GTLvGapDef{
				MapType:   uint16(r.GetInt("MAP_TYPE")),
				LvGap:     uint32(r.GetInt("LvGap")),
				PointRate: uint16(r.GetInt("PointRate")),
			})
		}
	}
	if fsc := ds.loadSHNWithFallback(dataDir, "GuildTournamentScore"); fsc != nil {
		rowByMap := make(map[uint16]int)
		for _, r := range fsc.Rows {
			mt := uint16(r.GetInt("MAP_TYPE"))
			idx := rowByMap[mt]
			if idx < 7 {
				mat := cat.GradeScores[mt]
				for col := 0; col < 7; col++ {
					mat[idx][col] = uint16(r.GetIntAt(1 + col))
				}
				cat.GradeScores[mt] = mat
				rowByMap[mt] = idx + 1
			}
		}
	}
	if fs := ds.loadSHNWithFallback(dataDir, "GuildTournamentSkill"); fs != nil {
		for _, r := range fs.Rows {
			idx := uint32(r.GetInt("Index"))
			if idx == 0 {
				idx = uint32(r.GetIntAt(1))
			}
			if idx > 0 {
				cat.Skills[idx] = &GTSkillDef{
					MapType:    uint16(r.GetInt("MAP_TYPE")),
					Index:      idx,
					DeathPoint: uint32(r.GetInt("DeathPoint")),
					StaName:    strings.TrimSpace(r.GetString("StaName")),
					TargetType: uint32(r.GetInt("TargetType")),
					DelayTime:  uint32(r.GetInt("DlyTime")),
				}
			}
		}
	}
	if frw := ds.loadSHNWithFallback(dataDir, "GuildTournamentReward"); frw != nil {
		for _, r := range frw.Rows {
			cat.Rewards = append(cat.Rewards, GTRewardDef{
				Rank:        uint8(r.GetInt("Rank")),
				RewardGroup: uint16(r.GetInt("RewardGroup")),
				RewardType:  uint16(r.GetInt("RewardType")),
				Value1:      uint32(r.GetInt("Value1")),
				Value2:      uint32(r.GetInt("Value2")),
				Value3:      uint32(r.GetInt("Value3")),
				IOStr:       uint32(r.GetInt("IO_Str")),
				IOCon:       uint32(r.GetInt("IO_Con")),
				IODex:       uint32(r.GetInt("IO_Dex")),
				IOInt:       uint32(r.GetInt("IO_Int")),
				IOMen:       uint32(r.GetInt("IO_Men")),
			})
		}
	}
	return cat
}

// KillScore calcula los puntos por baja en GT usando GuildTournamentScore.shn y GuildTournamentLvGap.shn.
func (c *GTCatalog) KillScore(mapType uint16, killerGrade, victimGrade uint8, levelGap int) uint32 {
	if c == nil {
		return 10
	}
	var base uint32 = 10
	mat, ok := c.GradeScores[mapType]
	if !ok {
		mat = c.GradeScores[0]
	}
	if killerGrade < 7 && victimGrade < 7 && mat[killerGrade][victimGrade] > 0 {
		base = uint32(mat[killerGrade][victimGrade])
	}
	if levelGap < 0 {
		levelGap = -levelGap
	}
	var rate uint32 = 100
	for _, g := range c.LvGaps {
		if (g.MapType == mapType || g.MapType == 0) && uint32(levelGap) >= g.LvGap && g.PointRate > 0 {
			rate = uint32(g.PointRate)
		}
	}
	score := (base * rate) / 100
	if score == 0 {
		score = 1
	}
	return score
}

// MasterBuffName retorna el AbState oficial de GuildTournamentMasterBuff.shn para mapType.
func (c *GTCatalog) MasterBuffName(mapType uint16) string {
	if c == nil {
		return ""
	}
	if st, ok := c.MasterBuffs[mapType]; ok && st != "" {
		return st
	}
	return c.MasterBuffs[0]
}

// RewardsForRank retorna las recompensas configuradas en GuildTournamentReward.shn para rank.
func (c *GTCatalog) RewardsForRank(rank uint8) []GTRewardDef {
	if c == nil {
		return nil
	}
	var out []GTRewardDef
	for _, rw := range c.Rewards {
		if rw.Rank == rank {
			out = append(out, rw)
		}
	}
	return out
}

// GTIServerDef modela una fila completa de data/GTIServer.shn (7 cols).
type GTIServerDef struct {
	ID            uint32
	InxName       string
	SubjectTarget uint8
	EnemyNumber   uint8
	GTIActionType uint8
	Index         string
	Value         int
}

// GTIViewDef modela una fila completa de data/View/GTIView.shn (4 cols).
type GTIViewDef struct {
	ID        uint32
	InxName   string
	Name      string
	Advantage uint8
}

// GTIGetRateDef modela una fila completa de data/GTIGetRate.shn (7 cols).
type GTIGetRateDef struct {
	ID    uint32
	Win1  uint8
	Lose1 uint8
	Win2  uint8
	Lose2 uint8
	Win3  uint8
	Lose3 uint8
}

// GTICatalog indexa las 5 tablas oficiales de Guild Tournament Items (GTI*.shn).
type GTICatalog struct {
	ServerByID    map[uint32]*GTIServerDef
	ServerByInx   map[string][]*GTIServerDef
	ViewByID      map[uint32]*GTIViewDef
	BreedMobByInx map[string]string
	GetRates      []GTIGetRateDef
	RateGaps      map[uint32]uint16
}

// BuildGTICatalog carga GTIServer.shn, GTIView.shn, GTIBreedSubject.shn, GTIGetRate.shn y GTIGetRateGap.shn.
func BuildGTICatalog(ds *DataStore, dataDir string) *GTICatalog {
	cat := &GTICatalog{
		ServerByID:    make(map[uint32]*GTIServerDef),
		ServerByInx:   make(map[string][]*GTIServerDef),
		ViewByID:      make(map[uint32]*GTIViewDef),
		BreedMobByInx: make(map[string]string),
		RateGaps:      make(map[uint32]uint16),
	}
	if f := ds.loadSHNWithFallback(dataDir, "GTIServer"); f != nil {
		for _, r := range f.Rows {
			id := uint32(r.GetInt("ID"))
			inx := strings.TrimSpace(r.GetString("InxName"))
			def := &GTIServerDef{
				ID:            id,
				InxName:       inx,
				SubjectTarget: uint8(r.GetInt("SubjectTarget")),
				EnemyNumber:   uint8(r.GetInt("EnemyNumber")),
				GTIActionType: uint8(r.GetInt("GTIActionType")),
				Index:         strings.TrimSpace(r.GetString("Index")),
				Value:         r.GetInt("Value"),
			}
			if id > 0 {
				cat.ServerByID[id] = def
			}
			if inx != "" {
				key := strings.ToLower(inx)
				cat.ServerByInx[key] = append(cat.ServerByInx[key], def)
			}
		}
	}
	if fv := ds.loadSHNWithFallback(dataDir, "GTIView"); fv != nil {
		for _, r := range fv.Rows {
			id := uint32(r.GetInt("ID"))
			if id > 0 {
				cat.ViewByID[id] = &GTIViewDef{
					ID:        id,
					InxName:   strings.TrimSpace(r.GetString("InxName")),
					Name:      strings.TrimSpace(r.GetString("Name")),
					Advantage: uint8(r.GetInt("Advantage")),
				}
			}
		}
	}
	if fb := ds.loadSHNWithFallback(dataDir, "GTIBreedSubject"); fb != nil {
		for _, r := range fb.Rows {
			inx := strings.TrimSpace(r.GetString("InxName"))
			mob := strings.TrimSpace(r.GetString("MobIndex"))
			if inx != "" && mob != "" {
				cat.BreedMobByInx[strings.ToLower(inx)] = mob
			}
		}
	}
	if fg := ds.loadSHNWithFallback(dataDir, "GTIGetRate"); fg != nil {
		for _, r := range fg.Rows {
			id := uint32(r.GetInt("ID"))
			if id == 0 {
				id = uint32(r.GetIntAt(0))
			}
			if id > 0 {
				cat.GetRates = append(cat.GetRates, GTIGetRateDef{
					ID:    id,
					Win1:  uint8(r.GetInt("Win1")),
					Lose1: uint8(r.GetInt("Lose1")),
					Win2:  uint8(r.GetInt("Win2")),
					Lose2: uint8(r.GetInt("Lose2")),
					Win3:  uint8(r.GetInt("Win3")),
					Lose3: uint8(r.GetInt("Lose3")),
				})
			}
		}
	}
	if fgg := ds.loadSHNWithFallback(dataDir, "GTIGetRateGap"); fgg != nil {
		for _, r := range fgg.Rows {
			id := uint32(r.GetInt("ID"))
			if id == 0 {
				id = uint32(r.GetIntAt(0))
			}
			gap := uint16(r.GetInt("Gap"))
			if id > 0 {
				cat.RateGaps[id] = gap
			}
		}
	}
	return cat
}

// RollGTIItem selecciona un GTI usando GTIGetRateGap.shn y GTIGetRate.shn según la diferencia de puntaje.
func (c *GTICatalog) RollGTIItem(scoreDiff int, isWinning bool, rollFn func(int) int) *GTIServerDef {
	if c == nil || len(c.GetRates) == 0 {
		return nil
	}
	if scoreDiff < 0 {
		scoreDiff = -scoreDiff
	}
	tier := 1
	if g2, ok := c.RateGaps[2]; ok && scoreDiff >= int(g2) {
		tier = 2
	}
	if g3, ok := c.RateGaps[3]; ok && scoreDiff >= int(g3) {
		tier = 3
	}
	weightOf := func(gr GTIGetRateDef) int {
		switch tier {
		case 1:
			if isWinning {
				return int(gr.Win1)
			}
			return int(gr.Lose1)
		case 2:
			if isWinning {
				return int(gr.Win2)
			}
			return int(gr.Lose2)
		default:
			if isWinning {
				return int(gr.Win3)
			}
			return int(gr.Lose3)
		}
	}
	total := 0
	for _, gr := range c.GetRates {
		total += weightOf(gr)
	}
	if total <= 0 {
		return nil
	}
	pick := 0
	if rollFn != nil {
		pick = rollFn(total)
	}
	acc := 0
	for _, gr := range c.GetRates {
		acc += weightOf(gr)
		if pick < acc {
			if def, ok := c.ServerByID[gr.ID]; ok {
				return def
			}
		}
	}
	return nil
}

// BreedMobForInx resuelve el MobIndex de GTIBreedSubject.shn para un GTI_Breed*.
func (c *GTICatalog) BreedMobForInx(inxName string) string {
	if c == nil {
		return ""
	}
	return c.BreedMobByInx[strings.ToLower(strings.TrimSpace(inxName))]
}

// MiniHouseDef define un tipo de MiniHouse desde MiniHouse.shn (11/11 cols).
type MiniHouseDef struct {
	Handle     uint16
	ItemID     uint16
	ItemInx    string
	DummyType  string
	Backimage  string
	KeepHours  uint32
	HPTick     uint32
	SPTick     uint32
	HPRecovery uint32
	SPRecovery uint32
	Casting    uint32
	Slots      uint16
}

// MiniHouseDummyDef define una fila de MiniHouseDummy.shn (16/16 cols).
type MiniHouseDummyDef struct {
	No           uint16
	Index        string
	IconFileName string
	IconNum      uint16
	HPTick       uint32
	SPTick       uint32
	HPRecovery   uint32
	SPRecovery   uint32
	Casting      uint32
	Slots        uint8
	HouseAType   string
	HouseALoc    uint32
	HouseBType   string
	HouseBLoc    uint32
	HouseCType   string
	HouseCLoc    uint32
}

// MiniHouseEndureDef define los 4 umbrales de durabilidad de MiniHouseEndure.shn (5/5 cols).
type MiniHouseEndureDef struct {
	Handle uint16
	Endure [4]uint16
}

// MiniHouseFurnitureDef define un mueble de MiniHouseFurniture.shn (17/17 cols).
type MiniHouseFurnitureDef struct {
	Handle         uint16
	ItemID         uint16
	ItemInx        string
	FurnitureType  string
	InvenType      string
	GameType       uint32
	CanSet         bool
	Backimage      string
	Wall           bool
	Bottom         bool
	Ceiling        bool
	IsAnimation    bool
	Weight         uint16
	KeepTimeHour   uint16
	KeepTimeEndure uint16
	Grip           uint8
	MaxSlot        uint8
	MHEmotionID    uint8
	Endure         uint32
	ObjEffectID    uint32
}

// MiniHouseFurnitureObjEffectDef define un efecto de mueble de MiniHouseFurnitureObjEffect.shn (18/18 cols).
type MiniHouseFurnitureObjEffectDef struct {
	Handle      uint16
	ItemID      uint16
	ItemInx     string
	EffectEnum  uint32
	EffectIndex string
	ApplyRange  [5]uint32
	UseRange    [5]uint32
	NeedItem    string
	NeedItemID  uint16
	NeedMoney   uint32
	EffectName  string
	EffectSound string
}

// MiniHouseObjAniDef define una animación de objeto de MiniHouseObjAni.shn (14/14 cols).
type MiniHouseObjAniDef struct {
	Handle           uint16
	ItemID           uint16
	AniGroupIDMaxNum uint8
	AniGroupID       uint16
	EventCode        uint32
	NextAniHandle    uint16
	ActorMaxNum      uint8
	Actors           [3]uint32
	ActeeMaxNum      uint8
	Actees           [3]uint32
}

// MHEmotionDef referencia de data/Client/MHEmotion.shn (8/8 cols).
type MHEmotionDef struct {
	MHEmotionID    uint16
	ActionViewInfo uint8
	ActionIndex    uint8
	EventCode      uint32
	LegEventCode   uint32
	Name           string
	IconIndex      uint8
	IconFile       string
}

// MiniHouseCatalog almacena definiciones completas de MiniHouse*.shn y MHEmotion.shn.
type MiniHouseCatalog struct {
	ByItemID        map[uint16]*MiniHouseDef
	ByHandle        map[uint16]*MiniHouseDef
	DummyByNo       map[uint16]*MiniHouseDummyDef
	DummyByIndex    map[string]*MiniHouseDummyDef
	EndureByHandle  map[uint16]*MiniHouseEndureDef
	EndureByID      map[uint16]uint32
	Furniture       map[uint16]*MiniHouseFurnitureDef
	FurnitureByHnd  map[uint16]*MiniHouseFurnitureDef
	ObjEffectByHnd  map[uint16]*MiniHouseFurnitureObjEffectDef
	ObjEffectByItem map[uint16][]*MiniHouseFurnitureObjEffectDef
	ObjAniByHandle  map[uint16]*MiniHouseObjAniDef
	ObjAniByItem    map[uint16][]*MiniHouseObjAniDef
	EmotionsByID    map[uint16]*MHEmotionDef
	ValidEmotes     map[uint16]bool
}

// CalcEndureGrade calcula el grado oficial de durabilidad (0..4) según MiniHouseEndure.shn.
// 0 = sin degradación / máximo (o permanente), 1..4 = tramos de degradación según Endure[0..3].
func (c *MiniHouseCatalog) CalcEndureGrade(endureHandle uint16, remainHours uint32) uint8 {
	if c == nil || endureHandle == 0 {
		return 0
	}
	ed := c.EndureByHandle[endureHandle]
	if ed == nil {
		return 0
	}
	for i := 0; i < 4; i++ {
		if ed.Endure[i] > 0 && remainHours >= uint32(ed.Endure[i]) {
			return uint8(i)
		}
	}
	return 4
}

// BuildMiniHouseCatalog indexa todas las tablas MiniHouse*.shn (+ Client/MHEmotion.shn).
func BuildMiniHouseCatalog(ds *DataStore, dataDir string) *MiniHouseCatalog {
	cat := &MiniHouseCatalog{
		ByItemID:        make(map[uint16]*MiniHouseDef),
		ByHandle:        make(map[uint16]*MiniHouseDef),
		DummyByNo:       make(map[uint16]*MiniHouseDummyDef),
		DummyByIndex:    make(map[string]*MiniHouseDummyDef),
		EndureByHandle:  make(map[uint16]*MiniHouseEndureDef),
		EndureByID:      make(map[uint16]uint32),
		Furniture:       make(map[uint16]*MiniHouseFurnitureDef),
		FurnitureByHnd:  make(map[uint16]*MiniHouseFurnitureDef),
		ObjEffectByHnd:  make(map[uint16]*MiniHouseFurnitureObjEffectDef),
		ObjEffectByItem: make(map[uint16][]*MiniHouseFurnitureObjEffectDef),
		ObjAniByHandle:  make(map[uint16]*MiniHouseObjAniDef),
		ObjAniByItem:    make(map[uint16][]*MiniHouseObjAniDef),
		EmotionsByID:    make(map[uint16]*MHEmotionDef),
		ValidEmotes:     make(map[uint16]bool),
	}
	resolveItemByName := func(itemInx string) uint16 {
		itemInx = strings.TrimSpace(itemInx)
		if itemInx != "" && ds.ItemStore != nil {
			if info, ok := ds.ItemStore.GetItemInfoByName(itemInx); ok && info != nil {
				return info.ID
			}
		}
		return 0
	}
	resolveItemInx := func(r shn.Row) uint16 {
		if id := resolveItemByName(r.GetString("ItemID")); id > 0 {
			return id
		}
		if v := uint16(r.GetInt("ItemID")); v > 0 {
			return v
		}
		return 0
	}
	if f := ds.loadSHNWithFallback(dataDir, "MiniHouse"); f != nil {
		for _, r := range f.Rows {
			hnd := uint16(r.GetInt("Handle"))
			itemInx := strings.TrimSpace(r.GetString("ItemID"))
			itemID := resolveItemInx(r)
			def := &MiniHouseDef{
				Handle:     hnd,
				ItemID:     itemID,
				ItemInx:    itemInx,
				DummyType:  strings.TrimSpace(r.GetString("DummyType")),
				Backimage:  strings.TrimSpace(r.GetString("Backimage")),
				KeepHours:  uint32(r.GetInt("KeepTime_Hour")),
				HPTick:     uint32(r.GetInt("HPTick")),
				SPTick:     uint32(r.GetInt("SPTick")),
				HPRecovery: uint32(r.GetInt("HPRecovery")),
				SPRecovery: uint32(r.GetInt("SPRecovery")),
				Casting:    uint32(r.GetInt("Casting")),
				Slots:      uint16(r.GetInt("Slot")),
			}
			if def.ItemID > 0 {
				cat.ByItemID[def.ItemID] = def
			}
			cat.ByHandle[def.Handle] = def
		}
	}
	if fd := ds.loadSHNWithFallback(dataDir, "MiniHouseDummy"); fd != nil {
		for _, r := range fd.Rows {
			d := &MiniHouseDummyDef{
				No:           uint16(r.GetInt("No")),
				Index:        strings.TrimSpace(r.GetString("Index")),
				IconFileName: strings.TrimSpace(r.GetString("IconFileName")),
				IconNum:      uint16(r.GetInt("nIconNum")),
				HPTick:       uint32(r.GetInt("HPTick")),
				SPTick:       uint32(r.GetInt("SPTick")),
				HPRecovery:   uint32(r.GetInt("HPRecovery")),
				SPRecovery:   uint32(r.GetInt("SPRecovery")),
				Casting:      uint32(r.GetInt("Casting")),
				Slots:        uint8(r.GetInt("Slot")),
				HouseAType:   strings.TrimSpace(r.GetString("HouseAType")),
				HouseALoc:    uint32(r.GetInt("HouseALoc")),
				HouseBType:   strings.TrimSpace(r.GetString("HouseBType")),
				HouseBLoc:    uint32(r.GetInt("HouseBLoc")),
				HouseCType:   strings.TrimSpace(r.GetString("HouseCType")),
				HouseCLoc:    uint32(r.GetInt("HouseCLoc")),
			}
			cat.DummyByNo[d.No] = d
			if d.Index != "" {
				cat.DummyByIndex[strings.ToLower(d.Index)] = d
			}
		}
	}
	if fe := ds.loadSHNWithFallback(dataDir, "MiniHouseEndure"); fe != nil {
		for _, r := range fe.Rows {
			hnd := uint16(r.GetInt("Handle"))
			if hnd == 0 {
				hnd = uint16(r.GetIntAt(0))
			}
			ed := &MiniHouseEndureDef{Handle: hnd}
			for i := 0; i < 4; i++ {
				if r.ColumnCount() > i+1 {
					ed.Endure[i] = uint16(r.GetIntAt(i + 1))
				}
			}
			cat.EndureByHandle[hnd] = ed
			if ed.Endure[0] > 0 {
				cat.EndureByID[hnd] = uint32(ed.Endure[0])
			}
		}
	}
	if ff := ds.loadSHNWithFallback(dataDir, "MiniHouseFurniture"); ff != nil {
		for _, r := range ff.Rows {
			hnd := uint16(r.GetInt("Handle"))
			itemInx := strings.TrimSpace(r.GetString("ItemID"))
			id := resolveItemInx(r)
			if id == 0 {
				id = hnd
			}
			keepHour := uint16(r.GetInt("KeepTime_Hour"))
			keepEndure := uint16(r.GetInt("KeepTime_Endure"))
			endureVal := uint32(keepHour)
			if endureVal == 0 && keepEndure > 0 {
				endureVal = cat.EndureByID[keepEndure]
			}
			emoID := uint8(r.GetInt("MHEmotionID"))
			def := &MiniHouseFurnitureDef{
				Handle:         hnd,
				ItemID:         id,
				ItemInx:        itemInx,
				FurnitureType:  strings.TrimSpace(r.GetString("FurnitureType")),
				InvenType:      strings.TrimSpace(r.GetString("InvenType")),
				GameType:       uint32(r.GetInt("GameType")),
				CanSet:         r.GetInt("CanSet") != 0,
				Backimage:      strings.TrimSpace(r.GetString("Backimage")),
				Wall:           r.GetInt("WALL") != 0,
				Bottom:         r.GetInt("BOTTOM") != 0,
				Ceiling:        r.GetInt("CEILING") != 0,
				IsAnimation:    r.GetInt("IsAnimation") != 0,
				Weight:         uint16(r.GetInt("Weight")),
				KeepTimeHour:   keepHour,
				KeepTimeEndure: keepEndure,
				Grip:           uint8(r.GetInt("Grip")),
				MaxSlot:        uint8(r.GetInt("MaxSlot")),
				MHEmotionID:    emoID,
				Endure:         endureVal,
			}
			if id > 0 {
				cat.Furniture[id] = def
			}
			cat.FurnitureByHnd[hnd] = def
			if emoID > 0 {
				cat.ValidEmotes[uint16(emoID)] = true
			}
		}
	}
	if foe := ds.loadSHNWithFallback(dataDir, "MiniHouseFurnitureObjEffect"); foe != nil {
		for _, r := range foe.Rows {
			hnd := uint16(r.GetInt("Handle"))
			itemInx := strings.TrimSpace(r.GetString("ItemID"))
			itemID := resolveItemInx(r)
			needItem := strings.TrimSpace(r.GetString("NeedItem"))
			eff := &MiniHouseFurnitureObjEffectDef{
				Handle:      hnd,
				ItemID:      itemID,
				ItemInx:     itemInx,
				EffectEnum:  uint32(r.GetInt("EffectEnum")),
				EffectIndex: strings.TrimSpace(r.GetString("EffectIndex")),
				NeedItem:    needItem,
				NeedItemID:  resolveItemByName(needItem),
				NeedMoney:   uint32(r.GetInt("NeedMoney")),
				EffectName:  strings.TrimSpace(r.GetString("EffectName")),
				EffectSound: strings.TrimSpace(r.GetString("EffectSound")),
			}
			for i := 0; i < 5; i++ {
				if r.ColumnCount() > 4+i {
					eff.ApplyRange[i] = uint32(r.GetIntAt(4 + i))
				}
				if r.ColumnCount() > 9+i {
					eff.UseRange[i] = uint32(r.GetIntAt(9 + i))
				}
			}
			cat.ObjEffectByHnd[hnd] = eff
			if itemID > 0 {
				cat.ObjEffectByItem[itemID] = append(cat.ObjEffectByItem[itemID], eff)
				if fDef := cat.Furniture[itemID]; fDef != nil && fDef.ObjEffectID == 0 {
					fDef.ObjEffectID = uint32(hnd)
				}
			}
		}
	}
	if fa := ds.loadSHNWithFallback(dataDir, "MiniHouseObjAni"); fa != nil {
		for _, r := range fa.Rows {
			hnd := uint16(r.GetInt("Handle"))
			if hnd == 0 {
				hnd = uint16(r.GetIntAt(0))
			}
			ani := &MiniHouseObjAniDef{
				Handle:           hnd,
				ItemID:           uint16(r.GetInt("ItemID")),
				AniGroupIDMaxNum: uint8(r.GetInt("AniGroupIDMaxNum")),
				AniGroupID:       uint16(r.GetInt("AniGroupID")),
				EventCode:        uint32(r.GetInt("EventCode")),
				NextAniHandle:    uint16(r.GetInt("NextAniHandle")),
				ActorMaxNum:      uint8(r.GetInt("ActorMaxNum")),
				Actors: [3]uint32{
					uint32(r.GetInt("Actor01")),
					uint32(r.GetInt("Actor02")),
					uint32(r.GetInt("Actor03")),
				},
				ActeeMaxNum: uint8(r.GetInt("ActeeMaxNum")),
				Actees: [3]uint32{
					uint32(r.GetInt("Actee01")),
					uint32(r.GetInt("Actee02")),
					uint32(r.GetInt("Actee03")),
				},
			}
			cat.ObjAniByHandle[hnd] = ani
			if ani.ItemID > 0 {
				cat.ObjAniByItem[ani.ItemID] = append(cat.ObjAniByItem[ani.ItemID], ani)
			}
		}
	}
	// Referencia cliente: data/Client/MHEmotion.shn (8/8 cols)
	if fm := ds.loadSHNWithFallback(filepath.Join(dataDir, "Client"), "MHEmotion"); fm != nil {
		for _, r := range fm.Rows {
			emoID := uint16(r.GetInt("MHEmotionID"))
			if emoID == 0 {
				continue
			}
			em := &MHEmotionDef{
				MHEmotionID:    emoID,
				ActionViewInfo: uint8(r.GetInt("ActionViewInfo")),
				ActionIndex:    uint8(r.GetInt("ActionIndex")),
				EventCode:      uint32(r.GetInt("EventCode")),
				LegEventCode:   uint32(r.GetInt("LegEventCode")),
				Name:           strings.TrimSpace(r.GetString("Name")),
				IconIndex:      uint8(r.GetInt("IconIndex")),
				IconFile:       strings.TrimSpace(r.GetString("IconFile")),
			}
			cat.EmotionsByID[emoID] = em
			cat.ValidEmotes[emoID] = true
		}
	}
	return cat
}

// PetActionDef representa una acción de mascota en GTIServer.shn.
type PetActionDef struct {
	ID          uint32
	InxName     string
	ActionType  uint8
	TargetValue int
}

// PetCatalog indexa GTIServer.shn, GTIView.shn, GTIBreedSubject.shn y GTIGetRate.shn.
type PetCatalog struct {
	ActionsByInx map[string]*PetActionDef
	ViewNames    map[uint32]string
	GetRates     map[uint32]int
}

// BuildPetCatalog carga las tablas GTI*.shn.
func BuildPetCatalog(ds *DataStore, dataDir string) *PetCatalog {
	cat := &PetCatalog{
		ActionsByInx: make(map[string]*PetActionDef),
		ViewNames:    make(map[uint32]string),
		GetRates:     make(map[uint32]int),
	}
	if f := ds.loadSHNWithFallback(dataDir, "GTIServer"); f != nil {
		for _, r := range f.Rows {
			id := uint32(r.GetInt("ID"))
			inx := strings.TrimSpace(r.GetString("InxName"))
			if inx != "" {
				cat.ActionsByInx[strings.ToLower(inx)] = &PetActionDef{
					ID:          id,
					InxName:     inx,
					ActionType:  uint8(r.GetInt("GTIActionType")),
					TargetValue: r.GetInt("Value"),
				}
			}
		}
	}
	if fv := ds.loadSHNWithFallback(dataDir, "GTIView"); fv != nil {
		for _, r := range fv.Rows {
			id := uint32(r.GetInt("ID"))
			name := strings.TrimSpace(r.GetString("Name"))
			if id > 0 && name != "" {
				cat.ViewNames[id] = name
			}
		}
	}
	if fg := ds.loadSHNWithFallback(dataDir, "GTIGetRate"); fg != nil {
		for _, r := range fg.Rows {
			id := uint32(r.GetIntAt(0))
			if id > 0 {
				cat.GetRates[id] = r.GetIntAt(1)
			}
		}
	}
	return cat
}

// WeaponTitleDef define un rango de título de arma en WeaponTitleData.shn (todas las 16 columnas).
type WeaponTitleDef struct {
	MobID        uint16
	Level        uint8
	Prefix       string
	Suffix       string
	MobKillCount uint32
	MinAdd       uint16
	MaxAdd       uint16
	SP1Ref       uint8
	SP1Type      uint16
	SP1Value     uint32
	SP2Ref       uint8
	SP2Type      uint16
	SP2Value     uint32
	SP3Ref       uint8
	SP3Type      uint16
	SP3Value     uint32
}

// WeaponTitleCatalog almacena WeaponTitleData.shn.
type WeaponTitleCatalog struct {
	ByKey map[uint32]*WeaponTitleDef // (MobID<<8)|Level
	Rows  []*WeaponTitleDef
}

// BuildWeaponTitleCatalog carga WeaponTitleData.shn (Prefix y Suffix son STR(16)).
func BuildWeaponTitleCatalog(ds *DataStore, dataDir string) *WeaponTitleCatalog {
	cat := &WeaponTitleCatalog{
		ByKey: make(map[uint32]*WeaponTitleDef),
	}
	if f := ds.loadSHNWithFallback(dataDir, "WeaponTitleData"); f != nil {
		for i := range f.Rows {
			r := &f.Rows[i]
			def := &WeaponTitleDef{
				MobID:        r.GetUint16("MobID"),
				Level:        r.GetByte("Level"),
				Prefix:       strings.TrimSpace(r.GetString("Prefix")),
				Suffix:       strings.TrimSpace(r.GetString("Suffix")),
				MobKillCount: r.GetUint32("MobKillCount"),
				MinAdd:       r.GetUint16("MinAdd"),
				MaxAdd:       r.GetUint16("MaxAdd"),
				SP1Ref:       r.GetByte("SP1_Reference"),
				SP1Type:      r.GetUint16("SP1_Type"),
				SP1Value:     r.GetUint32("SP1_Value"),
				SP2Ref:       r.GetByte("SP2_Reference"),
				SP2Type:      r.GetUint16("SP2_Type"),
				SP2Value:     r.GetUint32("SP2_Value"),
				SP3Ref:       r.GetByte("SP3_Reference"),
				SP3Type:      r.GetUint16("SP3_Type"),
				SP3Value:     r.GetUint32("SP3_Value"),
			}
			key := (uint32(def.MobID) << 8) | uint32(def.Level)
			cat.ByKey[key] = def
			cat.Rows = append(cat.Rows, def)
		}
	}
	return cat
}

// DiceGameDef define una fila oficial de DiceGame.shn (14 columnas).
type DiceGameDef struct {
	ItemID        uint16
	UseMinLv      uint16
	GetSysRate    uint16
	GetMasterRate uint16
	MinGetMoney   uint32
	MaxBetMoney   uint32
	CastTime      uint16
	DelayTime     uint16
	WinCode       [3]uint32
	LoseCode      [3]uint32
}

// GBDiceGameDef define la configuración oficial de GBDiceGame.shn (3 columnas).
type GBDiceGameDef struct {
	MaxBetMoney uint32
	CastTime    uint16
	DelayTime   uint16
}

// DiceDividendDef define las 16 columnas de DiceDividind.shn / GBDiceDividind.shn.
type DiceDividendDef struct {
	Rates     [15]uint16 // DividendRate[0..14] en centésimas (100 = 1x, 800 = 8x, 15000 = 150x)
	AnyTriple uint8      // col #15: AnyTriple flag
}

// DiceRateTable almacena las 216 probabilidades ponderadas de DiceRate.shn / GBDiceRate.shn.
type DiceRateTable struct {
	Weights     [216]uint32
	TotalWeight uint32
}

// GBHouseDef almacena las 5 columnas de GBHouse.shn.
type GBHouseDef struct {
	GameMoney     uint32 // Copper por 1 CasinoCoin (ej. 10)
	ExchangeTax   uint32 // Impuesto en milésimas al vender coins (ej. 20 = 2.0%)
	ResetTimeHour uint8
	ResetTimeMin  uint8
	ResetTimeSec  uint8
}

// GBTaxRateDef almacena una fila de GBTaxRate.shn (GameType 23=Taisai, 26=SlotMachine).
type GBTaxRateDef struct {
	GameType   uint32
	TaxRate    uint16
	JPSave     uint32
	JPSaveRate uint16
}

// GBJoinMemberDef almacena una fila de GBJoinGameMember.shn.
type GBJoinMemberDef struct {
	GameType      uint32
	MinJoinMember uint8
	MaxJoinMember uint8
}

// GBBanTimeDef almacena una fila de GBBanTime.shn.
type GBBanTimeDef struct {
	GameType  uint32
	BanType   uint32
	BanTimeMs uint32
}

// GBRewardDef almacena una fila de GBReward.shn.
type GBRewardDef struct {
	GameType   uint32
	RewardType uint32
	ItemInx    string
}

// SlotBetCoinDef define una fila de GBSMBetCoin.shn.
type SlotBetCoinDef struct {
	BetTier uint32
	Coins   uint16
}

// SlotCardRateDef define una fila de GBSMCardRate.shn.
type SlotCardRateDef struct {
	Card uint32
	Rate uint16
}

// SlotAllDef define una fila de GBSMAll.shn.
type SlotAllDef struct {
	GroupID  uint8
	Num      uint8
	RatioAll uint16
	IsJP     uint8
}

// SlotLineDef define una fila de GBSMLine.shn.
type SlotLineDef struct {
	GroupID   uint8
	Num       uint8
	RatioLine uint16
}

// SlotCenterDef define una fila de GBSMCenter.shn.
type SlotCenterDef struct {
	GroupID     uint8
	RatioCenter uint16
}

// SlotJPRateDef define una fila de GBSMJPRate.shn.
type SlotJPRateDef struct {
	MinCount uint32
	MaxCount uint32
	JPRate   uint32
}

// CasinoCatalog almacena las 22 tablas oficiales de Dice/Taisai, GambleHouse y SlotMachine.
type CasinoCatalog struct {
	BelongDiceTimeLimitSec int
	DiceGames              []DiceGameDef
	DiceGameByItemID       map[uint16]DiceGameDef
	DiceDividend           DiceDividendDef
	DiceRate               DiceRateTable
	GBDiceGame             GBDiceGameDef
	GBDiceDividend         DiceDividendDef
	GBDiceRate             DiceRateTable
	House                  GBHouseDef
	ExchangeMaxByLevel     map[uint8]uint32
	TaxByGameType          map[uint32]GBTaxRateDef
	JoinMemberByGameType   map[uint32]GBJoinMemberDef
	BanTimeByGameType      map[uint32]GBBanTimeDef
	EventCodes             map[uint32]map[uint32]uint32 // GameType -> GB_ANI -> GB_ECode
	RewardsByGameType      map[uint32][]GBRewardDef
	SlotBetCoins           []SlotBetCoinDef
	SlotBetCoinByTier      map[uint32]uint16
	SlotNPCBetTier         map[string]uint32
	SlotCardRates          []SlotCardRateDef
	SlotCardTotalWeight    uint32
	SlotGroupCards         map[uint8][]uint8
	SlotAllRules           []SlotAllDef
	SlotLineRules          []SlotLineDef
	SlotCenterRules        []SlotCenterDef
	SlotJPRates            []SlotJPRateDef
}

// BuildCasinoCatalog carga las 22 tablas oficiales (BelongDice, Dice*, GB*, GBSM*) con mapeo 1:1.
func BuildCasinoCatalog(ds *DataStore, dataDir string) *CasinoCatalog {
	cat := &CasinoCatalog{
		BelongDiceTimeLimitSec: 15,
		DiceGameByItemID:       make(map[uint16]DiceGameDef),
		GBDiceGame: GBDiceGameDef{
			MaxBetMoney: 150000,
			CastTime:    30000,
			DelayTime:   15000,
		},
		House: GBHouseDef{
			GameMoney:     10,
			ExchangeTax:   20,
			ResetTimeHour: 6,
		},
		ExchangeMaxByLevel:   make(map[uint8]uint32),
		TaxByGameType:        make(map[uint32]GBTaxRateDef),
		JoinMemberByGameType: make(map[uint32]GBJoinMemberDef),
		BanTimeByGameType:    make(map[uint32]GBBanTimeDef),
		EventCodes:           make(map[uint32]map[uint32]uint32),
		RewardsByGameType:    make(map[uint32][]GBRewardDef),
		SlotBetCoinByTier:    make(map[uint32]uint16),
		SlotNPCBetTier:       make(map[string]uint32),
		SlotGroupCards:       make(map[uint8][]uint8),
	}

	// 1. BelongDice.shn (1 col: DiceTimeLimit)
	if f := ds.loadSHNWithFallback(dataDir, "BelongDice"); f != nil && len(f.Rows) > 0 {
		if lim := int(f.Rows[0].GetByte("DiceTimeLimit")); lim > 0 {
			cat.BelongDiceTimeLimitSec = lim
		}
	}

	// 2. DiceGame.shn (14 cols)
	if f := ds.loadSHNWithFallback(dataDir, "DiceGame"); f != nil {
		for _, r := range f.Rows {
			def := DiceGameDef{
				ItemID:        r.GetUint16("ItemID"),
				UseMinLv:      r.GetUint16("UseMinLv"),
				GetSysRate:    r.GetUint16("GetSysRate"),
				GetMasterRate: r.GetUint16("GetMasterRate"),
				MinGetMoney:   r.GetUint32("MinGetMoney"),
				MaxBetMoney:   r.GetUint32("MaxBetMoney"),
				CastTime:      r.GetUint16("CastTime"),
				DelayTime:     r.GetUint16("DelayTime"),
				WinCode: [3]uint32{
					uint32(r.GetIntAt(8)),
					uint32(r.GetIntAt(9)),
					uint32(r.GetIntAt(10)),
				},
				LoseCode: [3]uint32{
					uint32(r.GetIntAt(11)),
					uint32(r.GetIntAt(12)),
					uint32(r.GetIntAt(13)),
				},
			}
			cat.DiceGames = append(cat.DiceGames, def)
			if def.ItemID > 0 {
				cat.DiceGameByItemID[def.ItemID] = def
			}
		}
	}

	// 3. DiceDividind.shn (16 cols: DividendRate[0..14], AnyTriple)
	if f := ds.loadSHNWithFallback(dataDir, "DiceDividind"); f != nil && len(f.Rows) > 0 {
		r := f.Rows[0]
		for i := 0; i < 15; i++ {
			cat.DiceDividend.Rates[i] = uint16(r.GetIntAt(i))
		}
		cat.DiceDividend.AnyTriple = uint8(r.GetIntAt(15))
	}

	// 4. DiceRate.shn (216 filas: Rate)
	if f := ds.loadSHNWithFallback(dataDir, "DiceRate"); f != nil {
		for i := 0; i < len(f.Rows) && i < 216; i++ {
			w := f.Rows[i].GetUint32("Rate")
			cat.DiceRate.Weights[i] = w
			cat.DiceRate.TotalWeight += w
		}
	}

	// 5. GBDiceGame.shn (3 cols: MaxBetMoney, CastTime, DelayTime)
	if f := ds.loadSHNWithFallback(dataDir, "GBDiceGame"); f != nil && len(f.Rows) > 0 {
		r := f.Rows[0]
		if v := r.GetUint32("MaxBetMoney"); v > 0 {
			cat.GBDiceGame.MaxBetMoney = v
		}
		if v := r.GetUint16("CastTime"); v > 0 {
			cat.GBDiceGame.CastTime = v
		}
		if v := r.GetUint16("DelayTime"); v > 0 {
			cat.GBDiceGame.DelayTime = v
		}
	}

	// 6. GBDiceDividind.shn (16 cols: DividendRate[0..14], AnyTriple)
	if f := ds.loadSHNWithFallback(dataDir, "GBDiceDividind"); f != nil && len(f.Rows) > 0 {
		r := f.Rows[0]
		for i := 0; i < 15; i++ {
			cat.GBDiceDividend.Rates[i] = uint16(r.GetIntAt(i))
		}
		cat.GBDiceDividend.AnyTriple = uint8(r.GetIntAt(15))
	}

	// 7. GBDiceRate.shn (216 filas: Rate)
	if f := ds.loadSHNWithFallback(dataDir, "GBDiceRate"); f != nil {
		for i := 0; i < len(f.Rows) && i < 216; i++ {
			w := f.Rows[i].GetUint32("Rate")
			cat.GBDiceRate.Weights[i] = w
			cat.GBDiceRate.TotalWeight += w
		}
	}

	// 8. GBHouse.shn (5 cols)
	if f := ds.loadSHNWithFallback(dataDir, "GBHouse"); f != nil && len(f.Rows) > 0 {
		r := f.Rows[0]
		if gm := r.GetUint32("GB_GameMoney"); gm > 0 {
			cat.House.GameMoney = gm
		}
		cat.House.ExchangeTax = r.GetUint32("GB_ExchangeTax")
		cat.House.ResetTimeHour = r.GetByte("GB_ResetTimeHour")
		cat.House.ResetTimeMin = r.GetByte("GB_ResetTimeMin")
		cat.House.ResetTimeSec = r.GetByte("GB_ResetTimeSec")
	}

	// 9. GBExchangeMaxCoin.shn (125 filas: Level, ExchangeMaxCoin)
	if f := ds.loadSHNWithFallback(dataDir, "GBExchangeMaxCoin"); f != nil {
		for _, r := range f.Rows {
			lv := r.GetByte("Level")
			maxC := r.GetUint32("ExchangeMaxCoin")
			if lv > 0 {
				cat.ExchangeMaxByLevel[lv] = maxC
			}
		}
	}

	// 10. GBTaxRate.shn (4 cols: GameType, GB_TaxRate, GB_JPSave, GB_JPSaveRate)
	if f := ds.loadSHNWithFallback(dataDir, "GBTaxRate"); f != nil {
		for _, r := range f.Rows {
			gt := r.GetUint32("GameType")
			cat.TaxByGameType[gt] = GBTaxRateDef{
				GameType:   gt,
				TaxRate:    r.GetUint16("GB_TaxRate"),
				JPSave:     r.GetUint32("GB_JPSave"),
				JPSaveRate: r.GetUint16("GB_JPSaveRate"),
			}
		}
	}

	// 11. GBJoinGameMember.shn (3 cols: GameType, MinJoinMember, MaxJoinMember)
	if f := ds.loadSHNWithFallback(dataDir, "GBJoinGameMember"); f != nil {
		for _, r := range f.Rows {
			gt := r.GetUint32("GameType")
			cat.JoinMemberByGameType[gt] = GBJoinMemberDef{
				GameType:      gt,
				MinJoinMember: r.GetByte("MinJoinMember"),
				MaxJoinMember: r.GetByte("MaxJoinMember"),
			}
		}
	}

	// 12. GBBanTime.shn (3 cols: GameType, GB_Ban, GB_BanTime)
	if f := ds.loadSHNWithFallback(dataDir, "GBBanTime"); f != nil {
		for _, r := range f.Rows {
			gt := r.GetUint32("GameType")
			cat.BanTimeByGameType[gt] = GBBanTimeDef{
				GameType:  gt,
				BanType:   r.GetUint32("GB_Ban"),
				BanTimeMs: r.GetUint32("GB_BanTime"),
			}
		}
	}

	// 13. GBEventCode.shn (14 filas: GameType, GB_ANI, GB_ECode)
	if f := ds.loadSHNWithFallback(dataDir, "GBEventCode"); f != nil {
		for _, r := range f.Rows {
			gt := r.GetUint32("GameType")
			ani := r.GetUint32("GB_ANI")
			ec := r.GetUint32("GB_ECode")
			if cat.EventCodes[gt] == nil {
				cat.EventCodes[gt] = make(map[uint32]uint32)
			}
			cat.EventCodes[gt][ani] = ec
		}
	}

	// 14. GBReward.shn (3 cols: GameType, RewardType, Item_INX)
	if f := ds.loadSHNWithFallback(dataDir, "GBReward"); f != nil {
		for _, r := range f.Rows {
			gt := r.GetUint32("GameType")
			cat.RewardsByGameType[gt] = append(cat.RewardsByGameType[gt], GBRewardDef{
				GameType:   gt,
				RewardType: r.GetUint32("RewardType"),
				ItemInx:    strings.TrimSpace(r.GetString("Item_INX")),
			})
		}
	}

	// 15. GBSMBetCoin.shn (3 filas: GBSMBet, GBSMCoin)
	if f := ds.loadSHNWithFallback(dataDir, "GBSMBetCoin"); f != nil {
		for _, r := range f.Rows {
			tier := r.GetUint32("GBSMBet")
			coins := r.GetUint16("GBSMCoin")
			if coins > 0 {
				cat.SlotBetCoins = append(cat.SlotBetCoins, SlotBetCoinDef{
					BetTier: tier,
					Coins:   coins,
				})
				cat.SlotBetCoinByTier[tier] = coins
			}
		}
	}

	// 16. GBSMNPC.shn (24 filas: GBSM_MobInx, GBSMBet)
	if f := ds.loadSHNWithFallback(dataDir, "GBSMNPC"); f != nil {
		for _, r := range f.Rows {
			mobInx := strings.TrimSpace(r.GetString("GBSM_MobInx"))
			if mobInx != "" {
				cat.SlotNPCBetTier[mobInx] = r.GetUint32("GBSMBet")
			}
		}
	}

	// 17. GBSMCardRate.shn (9 filas: GBSMCard, GBSM_CardRate)
	if f := ds.loadSHNWithFallback(dataDir, "GBSMCardRate"); f != nil {
		for _, r := range f.Rows {
			def := SlotCardRateDef{
				Card: r.GetUint32("GBSMCard"),
				Rate: r.GetUint16("GBSM_CardRate"),
			}
			cat.SlotCardRates = append(cat.SlotCardRates, def)
			cat.SlotCardTotalWeight += uint32(def.Rate)
		}
	}

	// 18. GBSMGroup.shn (12 filas: GBSM_GroupID, GBSMCard)
	if f := ds.loadSHNWithFallback(dataDir, "GBSMGroup"); f != nil {
		for _, r := range f.Rows {
			gid := r.GetByte("GBSM_GroupID")
			card := uint8(r.GetUint32("GBSMCard"))
			cat.SlotGroupCards[gid] = append(cat.SlotGroupCards[gid], card)
		}
	}

	// 19. GBSMAll.shn (9 filas: GBSM_GroupID, GBSM_Num, GBSM_RatioAll, GBSM_IsJP)
	if f := ds.loadSHNWithFallback(dataDir, "GBSMAll"); f != nil {
		for _, r := range f.Rows {
			cat.SlotAllRules = append(cat.SlotAllRules, SlotAllDef{
				GroupID:  r.GetByte("GBSM_GroupID"),
				Num:      r.GetByte("GBSM_Num"),
				RatioAll: r.GetUint16("GBSM_RatioAll"),
				IsJP:     r.GetByte("GBSM_IsJP"),
			})
		}
	}

	// 20. GBSMLine.shn (11 filas: GBSM_GroupID, GBSM_Num, GBSM_RatioLine)
	if f := ds.loadSHNWithFallback(dataDir, "GBSMLine"); f != nil {
		for _, r := range f.Rows {
			cat.SlotLineRules = append(cat.SlotLineRules, SlotLineDef{
				GroupID:   r.GetByte("GBSM_GroupID"),
				Num:       r.GetByte("GBSM_Num"),
				RatioLine: r.GetUint16("GBSM_RatioLine"),
			})
		}
	}

	// 21. GBSMCenter.shn (1 fila: GBSM_GroupID, GBSM_RatioCenter)
	if f := ds.loadSHNWithFallback(dataDir, "GBSMCenter"); f != nil {
		for _, r := range f.Rows {
			cat.SlotCenterRules = append(cat.SlotCenterRules, SlotCenterDef{
				GroupID:     r.GetByte("GBSM_GroupID"),
				RatioCenter: r.GetUint16("GBSM_RatioCenter"),
			})
		}
	}

	// 22. GBSMJPRate.shn (4 filas: GBSM_MinCount, GBSM_MaxCount, GBSM_JPRate)
	if f := ds.loadSHNWithFallback(dataDir, "GBSMJPRate"); f != nil {
		for _, r := range f.Rows {
			cat.SlotJPRates = append(cat.SlotJPRates, SlotJPRateDef{
				MinCount: r.GetUint32("GBSM_MinCount"),
				MaxCount: r.GetUint32("GBSM_MaxCount"),
				JPRate:   r.GetUint32("GBSM_JPRate"),
			})
		}
	}

	return cat
}

// BuildPhase15Catalogs inicializa todos los catálogos de la Fase 15 en DataStore.
func (ds *DataStore) BuildPhase15Catalogs(dataDir string) {
	if ds == nil {
		return
	}
	ds.QuestCatalog = BuildQuestCatalog(ds, dataDir)
	ds.KQCatalog = BuildKQCatalog(ds, dataDir)
	ds.GTCatalog = BuildGTCatalog(ds, dataDir)
	ds.GTICatalog = BuildGTICatalog(ds, dataDir)
	ds.MiniHouseCatalog = BuildMiniHouseCatalog(ds, dataDir)
	ds.PetCatalog = BuildPetCatalog(ds, dataDir)
	ds.PupCatalog = BuildPupCatalog(ds, dataDir)
	ds.WeaponTitleCatalog = BuildWeaponTitleCatalog(ds, dataDir)
	ds.CasinoCatalog = BuildCasinoCatalog(ds, dataDir)
	log.Printf("[Zone][Data] Phase 15 Catalogs loaded: %d quests, %d dialogs, %d scripts, %d KQs, %d MiniHouses, %d Pups, %d WeaponTitles.",
		len(ds.QuestCatalog.ByID), len(ds.QuestCatalog.Dialogs), len(ds.QuestCatalog.Scripts),
		len(ds.KQCatalog.ByID), len(ds.MiniHouseCatalog.ByItemID), len(ds.PupCatalog.MainByID), len(ds.WeaponTitleCatalog.Rows))
}
