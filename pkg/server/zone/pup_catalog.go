package zone

import (
	"math/rand"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
)

// Constantes oficiales de PupCaseDesc.shn y PupPriority.shn.
const (
	PupCaseTypeAny uint32 = 40

	PupPriorityLink   uint32 = 0
	PupPriorityDie    uint32 = 1
	PupPriorityCall   uint32 = 2
	PupPriorityFollow uint32 = 3
	PupPriorityIdle   uint32 = 4

	PupFactorTypeMind   uint32 = 0
	PupFactorTypeStress uint32 = 1

	PupMindMin   uint8 = 1
	PupMindMax   uint8 = 100
	PupStressMin uint8 = 1
	PupStressMax uint8 = 10
)

// Constantes oficiales de PupFactorConditionType (PupFactorCondition.shn, 1..16).
// 1..11 operan sobre PupFactorType=0 (Mind), 12..16 operan sobre PupFactorType=1 (Stress).
const (
	PupFactorCondFollow     uint32 = 1
	PupFactorCondRevolution uint32 = 2
	PupFactorCondDance      uint32 = 3
	PupFactorCondAttack     uint32 = 4
	PupFactorCondTalk       uint32 = 5
	PupFactorCondNearMaster uint32 = 6
	PupFactorCondMasterCall uint32 = 7
	PupFactorCondMasterDie  uint32 = 8
	PupFactorCondFarAway    uint32 = 9
	PupFactorCondCombat     uint32 = 10
	PupFactorCondIdleTick   uint32 = 11

	PupFactorCondStressDecRest  uint32 = 12
	PupFactorCondStressDecCall  uint32 = 13
	PupFactorCondStressIncTime  uint32 = 14
	PupFactorCondStressIncAway  uint32 = 15
	PupFactorCondStressIncDeath uint32 = 16
)

// PupPriorityStringToID mapea los nombres de prioridad usados en PetBaseRoutineFunc.lua
// a PupPriorityType en PupPriority.shn y PupCaseDesc.shn.
var PupPriorityStringToID = map[string]uint32{
	"link":   PupPriorityLink,
	"die":    PupPriorityDie,
	"call":   PupPriorityCall,
	"follow": PupPriorityFollow,
	"idle":   PupPriorityIdle,
}

// PupAITypeIDToString mapea PupAIType (0..9) de PupCaseDesc.shn a los strings
// evaluados por PetBaseRoutineFunc.lua y PetBaseIdleActionFunc.lua.
var PupAITypeIDToString = map[uint32]string{
	0: "none",
	1: "follow",
	2: "revolution",
	3: "dance",
	4: "attack",
	5: "roaming",
	6: "rotation",
	7: "talk",
	8: "die",
	9: "script",
}

// PupFactorCondNameToID mapea los strings pasados a cPet_ChangeMind(petHandle, condName)
// desde PetBaseIdleActionFunc.lua a PupFactorConditionType de PupFactorCondition.shn.
var PupFactorCondNameToID = map[string]uint32{
	"follow":     PupFactorCondFollow,
	"revolution": PupFactorCondRevolution,
	"dance":      PupFactorCondDance,
	"attack":     PupFactorCondAttack,
	"talk":       PupFactorCondTalk,
}

// PupMainDef representa una fila de PupMain.shn.
type PupMainDef struct {
	PupID    uint32
	PupIDX   string
	ItemIDX  string
	PupSpeed uint16
}

// PupServerDef representa una fila de PupServer.shn.
type PupServerDef struct {
	PupIDX    string
	MinMind   uint8
	MaxMind   uint8
	MinStress uint8
	MaxStress uint8
}

// PupMindDef representa una fila de PupMind.shn.
type PupMindDef struct {
	PupMindType uint32
	MinMind     uint8
	MaxMind     uint8
}

// PupCaseDef representa una fila de PupCase.shn.
type PupCaseDef struct {
	PupCaseType uint32
	PupMindType uint32
	StressNum   uint8
}

// PupPriorityDef representa una fila de PupPriority.shn.
type PupPriorityDef struct {
	PupPriorityType uint32
	PriorityNum     uint8
}

// PupCaseDescDef representa una fila de PupCaseDesc.shn.
type PupCaseDescDef struct {
	PupPriorityType uint32
	PupCaseType     uint32
	PupIDX          string
	PupAIType       uint32
	SMInx           string
	ActionEffectID  uint32
	SoundFile       string
}

// PupFactorConditionDef representa una fila de PupFactorCondition.shn.
type PupFactorConditionDef struct {
	PupMindType            uint32
	PupFactorConditionType uint32
	PupFactorType          uint32
	IsMinus                uint8
	Value                  uint32
}

// PupViewDef representa una fila de View/PupView.shn.
type PupViewDef struct {
	PupIDX   string
	Name     string
	FileName string
	Texture  string
	PupSize  uint16
}

// PupCatalog indexa las 7 tablas oficiales de servidor Pup*.shn + View/PupView.shn.
type PupCatalog struct {
	MainByID         map[uint32]*PupMainDef
	MainByIDX        map[string]*PupMainDef
	MainByItemIDX    map[string]*PupMainDef
	ServerByIDX      map[string]*PupServerDef
	ViewByIDX        map[string]*PupViewDef
	MindRanges       []PupMindDef
	Cases            []PupCaseDef
	CaseByMindStress map[uint64]uint32 // (mindType<<8) | stress
	Priorities       map[uint32]uint8  // PupPriorityType -> PriorityNum
	CaseDescRows     []*PupCaseDescDef
	CaseDescByKey    map[uint64][]*PupCaseDescDef // (priorityType<<16) | caseType
	FactorCondRows   []*PupFactorConditionDef
	FactorConds      map[uint64][]*PupFactorConditionDef // (mindType<<16) | condType
}

// BuildPupCatalog carga e indexa PupMain, PupServer, PupMind, PupCase, PupCaseDesc,
// PupFactorCondition, PupPriority y View/PupView.
func BuildPupCatalog(ds *DataStore, dataDir string) *PupCatalog {
	cat := &PupCatalog{
		MainByID:         make(map[uint32]*PupMainDef),
		MainByIDX:        make(map[string]*PupMainDef),
		MainByItemIDX:    make(map[string]*PupMainDef),
		ServerByIDX:      make(map[string]*PupServerDef),
		ViewByIDX:        make(map[string]*PupViewDef),
		CaseByMindStress: make(map[uint64]uint32),
		Priorities:       make(map[uint32]uint8),
		CaseDescByKey:    make(map[uint64][]*PupCaseDescDef),
		FactorConds:      make(map[uint64][]*PupFactorConditionDef),
	}

	if f := ds.loadSHNWithFallback(dataDir, "PupMain"); f != nil {
		for _, r := range f.Rows {
			def := &PupMainDef{
				PupID:    uint32(r.GetInt("PupID")),
				PupIDX:   strings.TrimSpace(r.GetString("PupIDX")),
				ItemIDX:  strings.TrimSpace(r.GetString("ItemIDX")),
				PupSpeed: uint16(r.GetInt("PupSpeed")),
			}
			if def.PupID > 0 {
				cat.MainByID[def.PupID] = def
			}
			if def.PupIDX != "" {
				cat.MainByIDX[strings.ToLower(def.PupIDX)] = def
			}
			if def.ItemIDX != "" {
				cat.MainByItemIDX[strings.ToLower(def.ItemIDX)] = def
			}
		}
	}

	if f := ds.loadSHNWithFallback(dataDir, "PupServer"); f != nil {
		for _, r := range f.Rows {
			idx := strings.TrimSpace(r.GetString("PupIDX"))
			if idx == "" {
				continue
			}
			cat.ServerByIDX[strings.ToLower(idx)] = &PupServerDef{
				PupIDX:    idx,
				MinMind:   uint8(r.GetInt("MinMind")),
				MaxMind:   uint8(r.GetInt("MaxMind")),
				MinStress: uint8(r.GetInt("MinStress")),
				MaxStress: uint8(r.GetInt("MaxStress")),
			}
		}
	}

	if f := ds.loadSHNWithFallback(dataDir, "PupMind"); f != nil {
		for _, r := range f.Rows {
			cat.MindRanges = append(cat.MindRanges, PupMindDef{
				PupMindType: uint32(r.GetInt("PupMindType")),
				MinMind:     uint8(r.GetInt("MinMind")),
				MaxMind:     uint8(r.GetInt("MaxMind")),
			})
		}
	}

	if f := ds.loadSHNWithFallback(dataDir, "PupCase"); f != nil {
		for _, r := range f.Rows {
			cd := PupCaseDef{
				PupCaseType: uint32(r.GetInt("PupCaseType")),
				PupMindType: uint32(r.GetInt("PupMindType")),
				StressNum:   uint8(r.GetInt("StressNum")),
			}
			cat.Cases = append(cat.Cases, cd)
			key := (uint64(cd.PupMindType) << 8) | uint64(cd.StressNum)
			cat.CaseByMindStress[key] = cd.PupCaseType
		}
	}

	if f := ds.loadSHNWithFallback(dataDir, "PupPriority"); f != nil {
		for _, r := range f.Rows {
			pType := uint32(r.GetInt("PupPriorityType"))
			pNum := uint8(r.GetInt("PriorityNum"))
			cat.Priorities[pType] = pNum
		}
	}

	if f := ds.loadSHNWithFallback(dataDir, "PupCaseDesc"); f != nil {
		for _, r := range f.Rows {
			sm := strings.TrimSpace(r.GetString("SM_Inx"))
			if sm == "" {
				sm = "-"
			}
			snd := strings.TrimSpace(r.GetString("SoundFile"))
			if snd == "" {
				snd = "-"
			}
			idx := strings.TrimSpace(r.GetString("PupIDX"))
			if idx == "" {
				idx = "-"
			}
			def := &PupCaseDescDef{
				PupPriorityType: uint32(r.GetInt("PupPriorityType")),
				PupCaseType:     uint32(r.GetInt("PupCaseType")),
				PupIDX:          idx,
				PupAIType:       uint32(r.GetInt("PupAIType")),
				SMInx:           sm,
				ActionEffectID:  uint32(r.GetInt("ActionEffectID")),
				SoundFile:       snd,
			}
			cat.CaseDescRows = append(cat.CaseDescRows, def)
			key := (uint64(def.PupPriorityType) << 16) | uint64(def.PupCaseType)
			cat.CaseDescByKey[key] = append(cat.CaseDescByKey[key], def)
		}
	}

	if f := ds.loadSHNWithFallback(dataDir, "PupFactorCondition"); f != nil {
		for _, r := range f.Rows {
			def := &PupFactorConditionDef{
				PupMindType:            uint32(r.GetInt("PupMindType")),
				PupFactorConditionType: uint32(r.GetInt("PupFactorConditionType")),
				PupFactorType:          uint32(r.GetInt("PupFactorType")),
				IsMinus:                uint8(r.GetInt("IsMinus")),
				Value:                  uint32(r.GetInt("Value")),
			}
			cat.FactorCondRows = append(cat.FactorCondRows, def)
			key := (uint64(def.PupMindType) << 16) | uint64(def.PupFactorConditionType)
			cat.FactorConds[key] = append(cat.FactorConds[key], def)
		}
	}

	// PupView.shn (View/PupView.shn) para nombres visibles por defecto.
	var fv *shn.File
	if ds != nil {
		fv = ds.GetSHN("PupView")
	}
	if fv == nil && dataDir != "" {
		for _, p := range []string{
			filepath.Join(dataDir, "View", "PupView.shn"),
			filepath.Join(dataDir, "PupView.shn"),
		} {
			if loaded, err := shn.ReadFile(p); err == nil {
				fv = loaded
				break
			}
		}
	}
	if fv != nil {
		for _, r := range fv.Rows {
			idx := strings.TrimSpace(r.GetString("PupIDX"))
			if idx == "" {
				continue
			}
			cat.ViewByIDX[strings.ToLower(idx)] = &PupViewDef{
				PupIDX:   idx,
				Name:     strings.TrimSpace(r.GetString("Name")),
				FileName: strings.TrimSpace(r.GetString("FileName")),
				Texture:  strings.TrimSpace(r.GetString("Texture")),
				PupSize:  uint16(r.GetInt("PupSize")),
			}
		}
	}

	return cat
}

// ResolveMindType mapea Mind (1..100) a PupMindType (0..3) según PupMind.shn.
func (c *PupCatalog) ResolveMindType(mind uint8) uint32 {
	if mind < PupMindMin {
		mind = PupMindMin
	}
	if mind > PupMindMax {
		mind = PupMindMax
	}
	if c != nil {
		for _, r := range c.MindRanges {
			if mind >= r.MinMind && mind <= r.MaxMind {
				return r.PupMindType
			}
		}
	}
	switch {
	case mind <= 25:
		return 0
	case mind <= 50:
		return 1
	case mind <= 75:
		return 2
	default:
		return 3
	}
}

// ResolveCaseType mapea (Mind, Stress) a PupCaseType (0..39) según PupMind.shn y PupCase.shn.
func (c *PupCatalog) ResolveCaseType(mind, stress uint8) uint32 {
	if stress < PupStressMin {
		stress = PupStressMin
	}
	if stress > PupStressMax {
		stress = PupStressMax
	}
	mindType := c.ResolveMindType(mind)
	if c != nil {
		key := (uint64(mindType) << 8) | uint64(stress)
		if ct, ok := c.CaseByMindStress[key]; ok {
			return ct
		}
	}
	return mindType*10 + uint32(stress-1)
}

// SelectActionRecord elige un registro de PupCaseDesc.shn para (pupIDX, priorityType, mind, stress)
// y retorna los 4 strings exactos que espera cPet_GetActionRecord en Lua:
// (PupAITypeString, SM_Inx, HairEffect, SoundFile).
func (c *PupCatalog) SelectActionRecord(pupIDX string, priorityType uint32, mind, stress uint8) (aiType, smInx, effect, sound string, ok bool) {
	if c == nil {
		return "", "", "", "", false
	}
	caseType := c.ResolveCaseType(mind, stress)
	rows := c.CaseDescByKey[(uint64(priorityType)<<16)|uint64(caseType)]
	if len(rows) == 0 {
		rows = c.CaseDescByKey[(uint64(priorityType)<<16)|uint64(PupCaseTypeAny)]
	}
	if len(rows) == 0 {
		return "", "", "", "", false
	}

	candidates := make([]*PupCaseDescDef, 0, len(rows))
	for _, r := range rows {
		if r.PupIDX == "-" || strings.EqualFold(r.PupIDX, pupIDX) {
			candidates = append(candidates, r)
		}
	}
	if len(candidates) == 0 {
		candidates = rows
	}

	chosen := candidates[rand.Intn(len(candidates))]
	aiStr, exists := PupAITypeIDToString[chosen.PupAIType]
	if !exists {
		aiStr = "none"
	}
	effStr := "-"
	if chosen.ActionEffectID > 0 {
		effStr = strconv.FormatUint(uint64(chosen.ActionEffectID), 10)
	}
	sm := chosen.SMInx
	if sm == "" {
		sm = "-"
	}
	snd := chosen.SoundFile
	if snd == "" {
		snd = "-"
	}
	return aiStr, sm, effStr, snd, true
}

// SelectActionRecordByName es un wrapper que resuelve priorityName ("link", "die", "call", "follow", "idle").
func (c *PupCatalog) SelectActionRecordByName(pupIDX, priorityName string, mind, stress uint8) (aiType, smInx, effect, sound string, ok bool) {
	pType, exists := PupPriorityStringToID[strings.ToLower(strings.TrimSpace(priorityName))]
	if !exists {
		return "", "", "", "", false
	}
	return c.SelectActionRecord(pupIDX, pType, mind, stress)
}

// ApplyFactorCondition aplica la condición de PupFactorCondition.shn (escala en milésimas: 1000 = 1 punto)
// sobre (mind, stress) con acumuladores fraccionales y clamping estricto:
// Mind ∈ [1, 100], Stress ∈ [1, 10].
func (c *PupCatalog) ApplyFactorCondition(mind, stress uint8, mindFrac, stressFrac int32, condType uint32) (uint8, uint8, int32, int32) {
	if mind < PupMindMin {
		mind = PupMindMin
	}
	if mind > PupMindMax {
		mind = PupMindMax
	}
	if stress < PupStressMin {
		stress = PupStressMin
	}
	if stress > PupStressMax {
		stress = PupStressMax
	}
	if c == nil {
		return mind, stress, mindFrac, stressFrac
	}

	mindType := c.ResolveMindType(mind)
	defs := c.FactorConds[(uint64(mindType)<<16)|uint64(condType)]
	for _, d := range defs {
		delta := int32(d.Value)
		if delta == 0 {
			continue
		}
		if d.IsMinus != 0 {
			delta = -delta
		}
		switch d.PupFactorType {
		case PupFactorTypeMind:
			mindFrac += delta
			whole := mindFrac / 1000
			if whole != 0 {
				mindFrac -= whole * 1000
				next := int32(mind) + whole
				if next < int32(PupMindMin) {
					next = int32(PupMindMin)
					mindFrac = 0
				} else if next > int32(PupMindMax) {
					next = int32(PupMindMax)
					mindFrac = 0
				}
				mind = uint8(next)
			}
		case PupFactorTypeStress:
			stressFrac += delta
			whole := stressFrac / 1000
			if whole != 0 {
				stressFrac -= whole * 1000
				next := int32(stress) + whole
				if next < int32(PupStressMin) {
					next = int32(PupStressMin)
					stressFrac = 0
				} else if next > int32(PupStressMax) {
					next = int32(PupStressMax)
					stressFrac = 0
				}
				stress = uint8(next)
			}
		}
	}
	return mind, stress, mindFrac, stressFrac
}

// RollInitialTendency genera (Mind, Stress) iniciales en el rango de PupServer.shn.
func (c *PupCatalog) RollInitialTendency(pupIDX string) (mind, stress uint8) {
	if c != nil {
		if def, ok := c.ServerByIDX[strings.ToLower(strings.TrimSpace(pupIDX))]; ok {
			mind = def.MinMind
			if def.MaxMind > def.MinMind {
				mind = def.MinMind + uint8(rand.Intn(int(def.MaxMind-def.MinMind)+1))
			}
			stress = def.MinStress
			if def.MaxStress > def.MinStress {
				stress = def.MinStress + uint8(rand.Intn(int(def.MaxStress-def.MinStress)+1))
			}
			if mind < PupMindMin {
				mind = PupMindMin
			}
			if stress < PupStressMin {
				stress = PupStressMin
			}
			return mind, stress
		}
	}
	return 50, 5
}

// DefaultViewName retorna el nombre de PupView.shn para una mascota, o pupIDX si no existe.
func (c *PupCatalog) DefaultViewName(pupIDX string) string {
	if c != nil {
		if v, ok := c.ViewByIDX[strings.ToLower(strings.TrimSpace(pupIDX))]; ok && v.Name != "" {
			return v.Name
		}
	}
	return pupIDX
}
