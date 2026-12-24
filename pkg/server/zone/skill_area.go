package zone

import (
	"math"
	"sort"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/areabmp"
)

// GetAreaSkillInfo replica SkillDataBox::sdb_GetAreaSkillInfo (re/XelZone.exe @ 0x00585730):
// busca en AreaSkill.shn la entrada cuyo AS_SkillInx y AS_Step coincidan exactamente.
func GetAreaSkillInfo(cat *SkillCatalog, skillInx string, step uint8) *AreaSkillDef {
	if cat == nil || skillInx == "" {
		return nil
	}
	entries := cat.AreaSkillsByInx[strings.ToLower(skillInx)]
	for i := range entries {
		if entries[i].Step == step {
			return &entries[i]
		}
	}
	return nil
}

// AreaSkillScanner replica AxialListLimitAreaScan (re/XelZone.exe @ 0x004C1A00 allas_Init y 0x004C1B10):
// ancla la máscara AreaBMP según AS_ImagePin y la orienta según AS_IsDirection.
type AreaSkillScanner struct {
	AreaDef     *AreaSkillDef
	BMP         *areabmp.CFsAreaBMP
	AnchorX     float64
	AnchorY     float64
	Cos         float64
	Sin         float64
	IsDirection bool
}

// NewAreaSkillScanner inicializa el escáner 1:1 con AxialListLimitAreaScan::allas_Init (0x004C1A00):
//   - AS_ImagePin == 1 -> ancla en (targetX, targetY)
//   - AS_ImagePin == 0 (o cualquier otro) -> ancla en (casterX, casterY)
//   - AS_IsDirection != 0 -> calcula vector unitario (cos, sin) de caster -> target;
//     si caster == target usa la orientación casterDir (0..179 -> grados = dir*2).
func NewAreaSkillScanner(areaDef *AreaSkillDef, bmp *areabmp.CFsAreaBMP, casterX, casterY, targetX, targetY float64, casterDir uint8) *AreaSkillScanner {
	if areaDef == nil || bmp == nil {
		return nil
	}
	anchorX := casterX
	anchorY := casterY
	if areaDef.ImagePin == 1 {
		anchorX = targetX
		anchorY = targetY
	}

	cosA := 1.0
	sinA := 0.0
	if areaDef.IsDirection {
		dx := targetX - casterX
		dy := targetY - casterY
		distSq := dx*dx + dy*dy
		if distSq > 1e-6 {
			dist := math.Sqrt(distSq)
			cosA = dx / dist
			sinA = dy / dist
		} else {
			rad := float64(casterDir) * 2.0 * math.Pi / 180.0
			cosA = math.Cos(rad)
			sinA = math.Sin(rad)
		}
	}

	return &AreaSkillScanner{
		AreaDef:     areaDef,
		BMP:         bmp,
		AnchorX:     anchorX,
		AnchorY:     anchorY,
		Cos:         cosA,
		Sin:         sinA,
		IsDirection: areaDef.IsDirection,
	}
}

// Contains evalúa si el punto mundial (tx, ty) cae en un píxel activo (> 0) de la máscara BMP.
// Retorna (hit, pixelRatePermille) replicando 0x004C1B10 (valor_pixel * 10, default 1000).
func (s *AreaSkillScanner) Contains(tx, ty float64) (bool, int) {
	if s == nil || s.BMP == nil {
		return false, 1000
	}
	dx := tx - s.AnchorX
	dy := ty - s.AnchorY

	var localX, localY float64
	if s.IsDirection {
		// Proyección al espacio local orientado por el vector unitario (Cos, Sin):
		// eje +X local apunta hacia el target (forward), eje +Y local es perpendicular.
		localX = dx*s.Cos + dy*s.Sin
		localY = -dx*s.Sin + dy*s.Cos
	} else {
		localX = dx
		localY = dy
	}

	px := int(math.Round(localX + float64(s.BMP.Width)/2.0))
	py := int(math.Round(localY + float64(s.BMP.Height)/2.0))

	val := s.BMP.PixelAt(px, py)
	if val == 0 {
		return false, 1000
	}
	// En Zone.exe 0x004C1B2E: eax = pixel * 10 (ej. 100 -> 1000 permille; 255 -> 1000 cap).
	rate := int(val) * 10
	if rate > 1000 || val == 255 {
		rate = 1000
	}
	return true, rate
}

// AreaSkillHit vincula un monstruo alcanzado por AreaBMP con su multiplicador de píxel (permille, 10..1000).
type AreaSkillHit struct {
	Mob          *ZoneMonster
	RatePermille int
}

// SelectAreaSkillMonstersWithRates selecciona monstruos vivos usando AreaSkill.shn + AreaBMP/
// devolviendo el peso de cada píxel (permille, Zone.exe 0x004C1B2E) y soportando rotación acumulada
// extraRotDeg para MagicFields rotatorios (SS_BMP_MAGICFIELD_ROTATIONSPEED_RIGHT).
func SelectAreaSkillMonstersWithRates(zMap *ZoneMap, ds *DataStore, casterX, casterY, targetX, targetY int, casterDir uint8, skill *SkillDef, step uint8, extraRotDeg float64) ([]AreaSkillHit, bool) {
	if zMap == nil || ds == nil || ds.SkillCatalog == nil || ds.AreaBMP == nil || skill == nil {
		return nil, false
	}
	areaDef := GetAreaSkillInfo(ds.SkillCatalog, skill.InxName, step)
	if areaDef == nil || areaDef.BMPIndex == "" {
		return nil, false
	}
	bmp := ds.AreaBMP.GetBMP(areaDef.BMPIndex)
	if bmp == nil {
		return nil, false
	}
	scanner := NewAreaSkillScanner(areaDef, bmp, float64(casterX), float64(casterY), float64(targetX), float64(targetY), casterDir)
	if scanner == nil {
		return nil, false
	}
	if extraRotDeg != 0 {
		rad := extraRotDeg * math.Pi / 180.0
		c := math.Cos(rad)
		s := math.Sin(rad)
		newCos := scanner.Cos*c - scanner.Sin*s
		newSin := scanner.Sin*c + scanner.Cos*s
		scanner.Cos = newCos
		scanner.Sin = newSin
		scanner.IsDirection = true
	}

	type mobDist struct {
		mob    *ZoneMonster
		rate   int
		distSq float64
	}
	var candidates []mobDist
	for _, mob := range zMap.GetAllMonsters() {
		if mob == nil {
			continue
		}
		mob.mu.RLock()
		dead := mob.IsDead || mob.CurHP <= 0
		mob.mu.RUnlock()
		if dead {
			continue
		}
		mx, my := mob.GetPosition()
		if hit, rate := scanner.Contains(float64(mx), float64(my)); hit {
			dx := float64(mx) - scanner.AnchorX
			dy := float64(my) - scanner.AnchorY
			candidates = append(candidates, mobDist{mob: mob, rate: rate, distSq: dx*dx + dy*dy})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].distSq < candidates[j].distSq
	})

	limit := len(candidates)
	if skill.TargetNumber > 0 && skill.TargetNumber < limit {
		limit = skill.TargetNumber
	}

	out := make([]AreaSkillHit, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, AreaSkillHit{Mob: candidates[i].mob, RatePermille: candidates[i].rate})
	}
	return out, true
}

// SelectAreaSkillMonsters selecciona monstruos vivos usando AreaSkill.shn + AreaBMP/ para (skill, step).
// Retorna (mobs, true) si la skill posee definición AreaSkill + BMP válida;
// retorna (nil, false) si no tiene máscara AreaSkill (el caller debe usar selectAoEMonsters).
func SelectAreaSkillMonsters(zMap *ZoneMap, ds *DataStore, casterX, casterY, targetX, targetY int, casterDir uint8, skill *SkillDef, step uint8) ([]*ZoneMonster, bool) {
	hits, ok := SelectAreaSkillMonstersWithRates(zMap, ds, casterX, casterY, targetX, targetY, casterDir, skill, step, 0)
	if !ok {
		return nil, false
	}
	out := make([]*ZoneMonster, len(hits))
	for i, h := range hits {
		out[i] = h.Mob
	}
	return out, true
}

// GetSkillGroupBonus consulta ActiveSkillGroup.shn (2.288 filas) para una skill dada y suma
// las bonificaciones acumuladas para el SkillEffectIncreaseType solicitado (0..14) provenientes de:
//  1. PassiveSkill.shn (ActiveSkillGroupInx coincidente con alguno de los grupos de la skill)
//  2. Bonificaciones de ítems/sets equipados registradas en player.SkillGroupBonuses
//     (SetItemEffect / ItemActionObserveManager::EventRunBySkillGroupIndex).
func GetSkillGroupBonus(player *ZonePlayer, skillDef *SkillDef, seType uint32, ds *DataStore) int {
	if player == nil || skillDef == nil || ds == nil || ds.SkillCatalog == nil {
		return 0
	}
	groups := ds.SkillCatalog.ActiveSkillGroupsByInx[strings.ToLower(skillDef.InxName)]
	if len(groups) == 0 {
		return 0
	}
	groupSet := make(map[uint32]struct{}, len(groups))
	for _, g := range groups {
		if g != 0 {
			groupSet[g] = struct{}{}
		}
	}
	if len(groupSet) == 0 {
		return 0
	}

	total := 0

	// 1. Bonificaciones por PassiveSkill.ActiveSkillGroupInx
	for skillNo := range player.LearnedSkills {
		if skillNo < PassiveSkillIDOffset {
			continue
		}
		ps := ds.SkillCatalog.PassivesByID[skillNo-PassiveSkillIDOffset]
		if ps == nil || ps.ActiveSkillGroupInx == 0 {
			continue
		}
		if _, match := groupSet[ps.ActiveSkillGroupInx]; !match {
			continue
		}
		switch seType {
		case SEIT_DAMAGE_RATE_INCREASE:
			if ps.WCRateUp > 0 {
				total += ps.WCRateUp
			}
			if ps.MARateUp > 0 {
				total += ps.MARateUp
			}
		case SEIT_KEEPTIME_RATE_INCREASE:
			total += ps.KeepTimeBuffUPRate
		case SEIT_HEAL_RATE_INCREASE:
			total += ps.HealUpRate
		}
	}

	// 2. Bonificaciones registradas por sets/ítems equipados (SkillGroupBonuses[groupID][seType])
	if player.SkillGroupBonuses != nil {
		for g := range groupSet {
			if byType, ok := player.SkillGroupBonuses[g]; ok {
				total += byType[seType]
			}
		}
	}

	return total
}
