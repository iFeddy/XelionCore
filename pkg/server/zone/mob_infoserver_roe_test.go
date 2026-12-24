package zone

import (
	"path/filepath"
	"testing"
)

// TestMobInfoServer_ROEPrimaryStatsParity valida las fórmulas verificadas en Zone.exe:
//   - Parameter::Container::InitFromMob @ 0x0043C550 (MobInfoServer Str/Con/Dex/Int/Men/AC/TB/MR/MB -> Base)
//   - Parameter::Container::c_MakeTotal @ 0x004C9B65..0x004C9BAE (clamp >= 1 para Str/Con/Dex/Int/Men)
//   - RulesOfEngagement::roe_TH    @ 0x004FC700 (max(1, Dex) + TH)
//   - RulesOfEngagement::roe_TB    @ 0x004FC950 (max(1, Dex) + TB)
//   - RulesOfEngagement::roe_AC    @ 0x004FCBC0 (max(1, Con) + AC)
//   - RulesOfEngagement::roe_MR    @ 0x004FD3B0 (max(1, Men) + MR)
//   - RulesOfEngagement::roe_MinMA @ 0x004FD640 / roe_MaxMA @ 0x004FD910 (max(1, Int) + MA)
//   - RulesOfEngagement::roe_MinWC @ 0x004FDCD0 / roe_MaxWC @ 0x004FEA10 (max(1, Str) + WC)
func TestMobInfoServer_ROEPrimaryStatsParity(t *testing.T) {
	t.Run("ClampZeroPrimaryStatsToOne", func(t *testing.T) {
		m := &ZoneMonster{AC: 10, MR: 8, TB: 5}
		if got := m.EffectiveAC(); got != 11 {
			t.Fatalf("EffectiveAC() with Con=0 = %d, want 11 (10 + max(1,0))", got)
		}
		if got := m.EffectiveMR(); got != 9 {
			t.Fatalf("EffectiveMR() with Men=0 = %d, want 9 (8 + max(1,0))", got)
		}
		if got := m.EffectiveTB(); got != 6 {
			t.Fatalf("EffectiveTB() with Dex=0 = %d, want 6 (5 + max(1,0))", got)
		}
		if got := m.EffectiveTH(20); got != 21 {
			t.Fatalf("EffectiveTH(20) with Dex=0 = %d, want 21 (20 + max(1,0))", got)
		}
		loWC, hiWC := m.EffectiveWC(15, 25)
		if loWC != 16 || hiWC != 26 {
			t.Fatalf("EffectiveWC(15,25) with Str=0 = (%d,%d), want (16,26)", loWC, hiWC)
		}
		loMA, hiMA := m.EffectiveMA(12, 18)
		if loMA != 13 || hiMA != 19 {
			t.Fatalf("EffectiveMA(12,18) with Int=0 = (%d,%d), want (13,19)", loMA, hiMA)
		}
	})

	t.Run("HoneyingAndPhinoFlieFromRealSHN", func(t *testing.T) {
		dataDir := filepath.Join("..", "..", "..", "data")
		ds, err := LoadAllData(dataDir)
		if err != nil {
			t.Fatalf("LoadAllData failed: %v", err)
		}
		cat := ds.MobCatalog
		if cat == nil {
			t.Fatalf("MobCatalog nil")
		}

		zm := NewZoneMap(1, "Rou", "Roumen")
		defer zm.gameLoop.Stop()

		honey := zm.SpawnMobFromTemplate(cat.ByInx["honeying"], 1000, 1000, 0, "", 0, false)
		if honey == nil {
			t.Fatalf("failed to spawn Honeying")
		}
		// MobInfoServer.shn: Honeying AC=12 TB=17 MR=9 Str=41 Dex=19 Con=12 Int=7 Men=10
		if got := honey.EffectiveAC(); got != int(honey.AC)+int(honey.Con) {
			t.Fatalf("Honeying EffectiveAC = %d, want %d (AC=%d + Con=%d)", got, int(honey.AC)+int(honey.Con), honey.AC, honey.Con)
		}
		if got := honey.EffectiveMR(); got != int(honey.MR)+int(honey.Men) {
			t.Fatalf("Honeying EffectiveMR = %d, want %d (MR=%d + Men=%d)", got, int(honey.MR)+int(honey.Men), honey.MR, honey.Men)
		}
		if got := honey.EffectiveTB(); got != int(honey.TB)+int(honey.Dex) {
			t.Fatalf("Honeying EffectiveTB = %d, want %d (TB=%d + Dex=%d)", got, int(honey.TB)+int(honey.Dex), honey.TB, honey.Dex)
		}
		if got := honey.EffectiveTH(honey.TH); got != int(honey.TH)+int(honey.Dex) {
			t.Fatalf("Honeying EffectiveTH = %d, want %d (TH=%d + Dex=%d)", got, int(honey.TH)+int(honey.Dex), honey.TH, honey.Dex)
		}
		loWC, hiWC := honey.EffectiveWC(honey.MinWC, honey.MaxWC)
		if loWC != int(honey.MinWC)+int(honey.Str) || hiWC != int(honey.MaxWC)+int(honey.Str) {
			t.Fatalf("Honeying EffectiveWC = (%d,%d), want (%d,%d)", loWC, hiWC, int(honey.MinWC)+int(honey.Str), int(honey.MaxWC)+int(honey.Str))
		}

		phino := zm.SpawnMobFromTemplate(cat.ByInx["phinoflie"], 1100, 1000, 0, "", 0, false)
		if phino == nil {
			t.Fatalf("failed to spawn PhinoFlie")
		}
		// MobInfoServer.shn: PhinoFlie MR=23 Int=60 Men=24
		if got := phino.EffectiveMR(); got != int(phino.MR)+int(phino.Men) {
			t.Fatalf("PhinoFlie EffectiveMR = %d, want %d", got, int(phino.MR)+int(phino.Men))
		}
		loMA, hiMA := phino.EffectiveMA(phino.MinMA, phino.MaxMA)
		if loMA != int(phino.MinMA)+int(phino.Int) || hiMA != int(phino.MaxMA)+int(phino.Int) {
			t.Fatalf("PhinoFlie EffectiveMA = (%d,%d), want (%d,%d)", loMA, hiMA, int(phino.MinMA)+int(phino.Int), int(phino.MaxMA)+int(phino.Int))
		}
	})

	t.Run("SkillBlastUsesMobConAndMen", func(t *testing.T) {
		zm := NewZoneMap(1, "Rou", "Roumen")
		defer zm.gameLoop.Stop()

		h := &Handler{}
		caster := &ZonePlayer{
			CurrentMap: zm,
			EquipMinWC: 200, EquipMaxWC: 200,
			EquipMinMA: 200, EquipMaxMA: 200,
			Str: 20, Int: 20,
		}

		mobLow := &ZoneMonster{Handle: 101, CurHP: 5000, MaxHP: 5000, AC: 20, Con: 1, MR: 20, Men: 1}
		mobHigh := &ZoneMonster{Handle: 102, CurHP: 5000, MaxHP: 5000, AC: 20, Con: 80, MR: 20, Men: 80}

		physSkill := &SkillDef{ID: 1, MinWC: 50, MaxWC: 50, SkillHitType: SHT_ALWAYHIT}
		magSkill := &SkillDef{ID: 2, MinMA: 50, MaxMA: 50, SkillHitType: SHT_ALWAYHIT}

		resLowPhys, _ := h.resolveSkillBlastOnEntity(caster, mobLow, physSkill, 0, 0)
		resHighPhys, _ := h.resolveSkillBlastOnEntity(caster, mobHigh, physSkill, 0, 0)
		// Fórmula oficial multiplicativa roe_Damage (0x00500510): (atk * (lv + 1)) / def
		// Con=1 -> def=21 (dmg=25, crit=51); Con=80 -> def=100 (dmg=5, crit=10).
		if resLowPhys.Damage <= resHighPhys.Damage || resHighPhys.Damage == 0 {
			t.Fatalf("physical skill Con mitigation unexpected: low=%d high=%d (expected low > high > 0)",
				resLowPhys.Damage, resHighPhys.Damage)
		}

		resLowMag, _ := h.resolveSkillBlastOnEntity(caster, mobLow, magSkill, 0, 0)
		resHighMag, _ := h.resolveSkillBlastOnEntity(caster, mobHigh, magSkill, 0, 0)
		if resLowMag.Damage <= resHighMag.Damage || resHighMag.Damage == 0 {
			t.Fatalf("magic skill Men mitigation unexpected: low=%d high=%d (expected low > high > 0)",
				resLowMag.Damage, resHighMag.Damage)
		}
	})
}
