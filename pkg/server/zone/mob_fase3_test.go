package zone

import (
	"path/filepath"
	"testing"
	"time"
)

func TestMobFase3_PendingSHNIntegration(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	cat := ds.MobCatalog
	if cat == nil {
		t.Fatal("MobCatalog is nil")
	}

	// #10 MobSpecies.shn
	t.Run("MobSpecies", func(t *testing.T) {
		var withMembers *MobTemplate
		for _, tmpl := range cat.ByID {
			if len(tmpl.SpeciesMembers) > 0 {
				withMembers = tmpl
				break
			}
		}
		if withMembers == nil {
			t.Fatal("expected at least one mob with MobSpecies.shn SpeciesMembers")
		}
		zMap := NewZoneMap(1, "Eld", "Elderine")
		zMap.SetDataStore(ds)
		m1 := zMap.SpawnMobFromTemplate(withMembers, 0, 0, 0, "", 0, false)
		m2 := &ZoneMonster{InxName: withMembers.SpeciesMembers[0]}
		m3 := &ZoneMonster{InxName: "TotallyUnrelatedMob_XYZ"}
		if !m1.IsSameSpecies(m2) {
			t.Errorf("expected %s and %s to be same species via MobSpecies.shn", m1.InxName, m2.InxName)
		}
		if m1.IsSameSpecies(m3) {
			t.Errorf("expected %s and %s NOT to be same species", m1.InxName, m3.InxName)
		}
	})

	// #11 MobResist.shn + Abstate.SubDispelIndex (Zone.exe 0x00416660)
	t.Run("MobResist", func(t *testing.T) {
		if len(cat.Resists) != 37 {
			t.Fatalf("expected 37 MobResist entries, got %d", len(cat.Resists))
		}
		mob := &ZoneMonster{
			Resist: &MobResistEntry{
				InxName: "TestImmune",
				ResStun: 1000, // SubDispelIndex 1 -> 100% resist
				ResDot:  0,    // SubDispelIndex 4 -> 0% resist
			},
		}
		if !mob.CheckAbStateResist(1) {
			t.Error("expected SubDispelIndex=1 (ResStun=1000) to always resist")
		}
		if mob.CheckAbStateResist(4) {
			t.Error("expected SubDispelIndex=4 (ResDot=0) never to resist")
		}
		if mob.CheckAbStateResist(5) {
			t.Error("expected SubDispelIndex=5 (NONE in Zone.exe jump table) never to resist")
		}
	})

	// #12 MobAbStateDropSetting.shn (Zone.exe macad_AbstateCheck @ 0x005D3880)
	t.Run("MobAbStateDropSetting", func(t *testing.T) {
		if len(cat.AbStateDropSettings) == 0 {
			t.Fatal("expected MobAbStateDropSetting entries loaded")
		}
		// WereBear: DropType=0 (count), StaPuryImpactStun / StaBoneArrow / StaDeeper, MaxCount=3
		wb := &ZoneMonster{
			InxName: "WereBear",
			ActiveStates: map[uint16]*ActiveAbState{
				1: {Name: "StaPuryImpactStun", Level: 1},
				2: {Name: "StaBoneArrow", Level: 1},
			},
		}
		if got := wb.EvalAbStateDropBonus(cat); got != 2 {
			t.Errorf("WereBear with 2 matching AbStates: got bonus=%d, want 2", got)
		}
		// Torturer: DropType=1 (strength/stack), StaBoneArrow, MaxCount=10
		tort := &ZoneMonster{
			InxName: "Torturer",
			ActiveStates: map[uint16]*ActiveAbState{
				2: {Name: "StaBoneArrow", Level: 5},
			},
		}
		if got := tort.EvalAbStateDropBonus(cat); got != 5 {
			t.Errorf("Torturer with StaBoneArrow lv5: got bonus=%d, want 5", got)
		}
	})

	// #13 MobKillLog.shn
	t.Run("MobKillLog", func(t *testing.T) {
		if len(cat.KillLog) == 0 {
			t.Fatal("expected MobKillLog whitelist loaded")
		}
	})

	// #14 MobLifeTime.shn (TTL despawn en TickMonsters1s)
	t.Run("MobLifeTime", func(t *testing.T) {
		if len(cat.LifeTimes) != 47 {
			t.Fatalf("expected 47 MobLifeTime entries, got %d", len(cat.LifeTimes))
		}
		var ltMob *MobTemplate
		for inx := range cat.LifeTimes {
			if tmpl := cat.ByInx[inx]; tmpl != nil && tmpl.LifeTimeSec > 0 {
				ltMob = tmpl
				break
			}
		}
		if ltMob == nil {
			t.Fatal("expected at least one MobTemplate with LifeTimeSec > 0")
		}
		zMap := NewZoneMap(1, "Eld", "Elderine")
		zMap.SetDataStore(ds)
		mob := zMap.SpawnMobFromTemplate(ltMob, 100, 100, 0, "", -1, false)
		if mob.LifeExpireAt.IsZero() {
			t.Fatal("expected mob.LifeExpireAt to be initialized from MobLifeTime.shn")
		}
		// Simular expiración del TTL en TickMonsters1s
		zMap.TickMonsters1s(mob.LifeExpireAt.Add(time.Second))
		if len(zMap.GetAllMonsters()) != 0 {
			t.Fatalf("expected expired MobLifeTime mob to be despawned, still %d mobs", len(zMap.GetAllMonsters()))
		}
	})

	// #15 MobRegenAni.shn (Zone.exe sm_DuringRegen @ 0x0055E760)
	t.Run("MobRegenAni", func(t *testing.T) {
		if len(cat.RegenAnis) != 3 {
			t.Fatalf("expected 3 MobRegenAni entries, got %d", len(cat.RegenAnis))
		}
		ball := cat.ByInx["kdsoccer_ball"]
		if ball == nil || ball.RegenAni == nil || ball.RegenAni.RegenTimeMs != 1800 {
			t.Fatalf("expected KDSoccer_Ball RegenAni with RegenTimeMs=1800, got %+v", ball)
		}
		zMap := NewZoneMap(1, "Eld", "Elderine")
		zMap.SetDataStore(ds)
		mob := zMap.SpawnMobFromTemplate(ball, 100, 100, 0, "", 0, false)
		if mob.RegenAniComplete {
			t.Fatal("expected RegenAniComplete=false immediately after spawn")
		}
		// Antes de RegenTimeMs: sigue incompleto
		zMap.TickMonsters100ms(time.Now())
		if mob.RegenAniComplete {
			t.Fatal("expected RegenAniComplete=false before RegenAniUntil")
		}
		// Después de RegenTimeMs: se completa
		zMap.TickMonsters100ms(mob.RegenAniUntil.Add(100 * time.Millisecond))
		if !mob.RegenAniComplete {
			t.Fatal("expected RegenAniComplete=true after RegenAniUntil")
		}
	})
}
