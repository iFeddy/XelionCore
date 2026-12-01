package zone

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/mobattack"
	"github.com/iFeddy/XelionCore/pkg/data/mobregen"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestMobFase2_ActiveSHNParity(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	cat := ds.MobCatalog
	if cat == nil {
		t.Fatal("MobCatalog is nil")
	}

	// 1. MobInfo + MobInfoServer + MobKillAble (3 flags) + ResIndex + Str..Men
	t.Run("MobInfoAndServerFields", func(t *testing.T) {
		slime := cat.ByInx["slime"]
		if slime == nil {
			t.Fatal("Slime not found in MobCatalog")
		}
		if slime.ResIndex == "" {
			t.Errorf("Slime.ResIndex should be loaded from MobInfoServer.shn")
		}
		if !slime.IsKillable || !slime.IsKillableByMob || !slime.IsKillableByCheat {
			t.Errorf("Slime MobKillInx=0 should have User/Mob/Cheat all true: got (%v,%v,%v)",
				slime.IsKillable, slime.IsKillableByMob, slime.IsKillableByCheat)
		}
		foundUnkillable := false
		for _, tmpl := range cat.ByID {
			if tmpl.MobKillInx == 1 {
				foundUnkillable = true
				if tmpl.IsKillable || tmpl.IsKillableByMob || tmpl.IsKillableByCheat {
					t.Errorf("Mob %s (MobKillInx=1) expected all killable flags false, got (%v,%v,%v)",
						tmpl.InxName, tmpl.IsKillable, tmpl.IsKillableByMob, tmpl.IsKillableByCheat)
				}
				break
			}
		}
		if !foundUnkillable {
			t.Error("expected at least one mob with MobKillInx=1")
		}
	})

	// 2. MobWeapon.shn: multi-weapon + BlastRate + cMobWeaponRate override + cooldown
	t.Run("MobWeaponMultiAndSelect", func(t *testing.T) {
		var multi *MobTemplate
		for _, tmpl := range cat.ByID {
			if len(tmpl.Weapons) >= 2 {
				multi = tmpl
				break
			}
		}
		if multi == nil {
			t.Fatal("expected at least one mob with >= 2 MobWeapon entries")
		}
		zMap := NewZoneMap(1, "Eld", "Elderine")
		zMap.SetDataStore(ds)
		mob := zMap.SpawnMobFromTemplate(multi, 0, 0, 0, "", 0, false)
		overrides := make([]uint16, len(multi.Weapons))
		overrides[len(multi.Weapons)-1] = 1000
		mob.WeaponRateOverrides = overrides

		now := time.Now()
		idx, we := mob.SelectWeapon(now)
		if idx != len(multi.Weapons)-1 || we == nil {
			t.Fatalf("expected weapon %d selected with rate=1000, got idx=%d", len(multi.Weapons)-1, idx)
		}
		mob.WeaponCooldowns = map[int]time.Time{idx: now.Add(10 * time.Second)}
		overrides[0] = 1000
		idx2, we2 := mob.SelectWeapon(now)
		if idx2 == idx || we2 == nil {
			t.Fatalf("expected cooldown to skip weapon %d, got idx2=%d", idx, idx2)
		}
	})

	// 3. MobConditionServer.shn: WarL_Pore AniLv 0 -> 1 (31..60% HP) -> 2 (0..30% HP)
	t.Run("MobConditionServerAniLv", func(t *testing.T) {
		pore := cat.ByInx["warl_pore"]
		if pore == nil {
			t.Fatal("WarL_Pore not found")
		}
		zMap := NewZoneMap(1, "Eld", "Elderine")
		zMap.SetDataStore(ds)
		zMap.SetHandler(&Handler{dataStore: ds})
		mob := zMap.SpawnMobFromTemplate(pore, 100, 100, 0, "", 0, false)
		mob.MaxHP = 1000
		mob.CurHP = 1000

		zMap.ApplyDamageToMonster(mob, nil, 200)
		if mob.AnimationLevel != 0 {
			t.Fatalf("at 80%% HP expected AniLv=0, got %d", mob.AnimationLevel)
		}
		zMap.ApplyDamageToMonster(mob, nil, 300)
		if mob.AnimationLevel != 1 {
			t.Fatalf("at 50%% HP expected AniLv=1, got %d", mob.AnimationLevel)
		}
		zMap.ApplyDamageToMonster(mob, nil, 300)
		if mob.AnimationLevel != 2 {
			t.Fatalf("at 20%% HP expected AniLv=2, got %d", mob.AnimationLevel)
		}
	})

	// 4. MobAutoAction.shn: B_CrackerGuardian aplica StaCrackerWCDownRate al atacante en rango
	t.Run("MobAutoActionOnDamaged", func(t *testing.T) {
		guard := cat.ByInx["b_crackerguardian"]
		if guard == nil {
			t.Fatal("B_CrackerGuardian not found")
		}
		zMap := NewZoneMap(1, "Eld", "Elderine")
		zMap.SetDataStore(ds)
		h := &Handler{dataStore: ds}
		zMap.SetHandler(h)

		mob := zMap.SpawnMobFromTemplate(guard, 500, 500, 0, "", 0, false)
		mob.MaxHP = 10000
		mob.CurHP = 10000

		farPlayer := &ZonePlayer{MapObjectID: 10, CurrentMap: zMap, MaxHP: 1000, Char: &database.Character{XPos: 3000, YPos: 500}}
		zMap.ApplyDamageToMonster(mob, farPlayer, 10)
		if len(farPlayer.ActiveStates) != 0 {
			t.Fatalf("out-of-range attacker should not receive MobAutoAction AbState, got %d states", len(farPlayer.ActiveStates))
		}

		nearPlayer := &ZonePlayer{MapObjectID: 11, CurrentMap: zMap, MaxHP: 1000, Char: &database.Character{XPos: 600, YPos: 500}}
		zMap.ApplyDamageToMonster(mob, nearPlayer, 10)
		if len(nearPlayer.ActiveStates) == 0 {
			t.Fatalf("in-range attacker should receive StaCrackerWCDownRate from MobAutoAction.shn")
		}
	})

	// 5. BodySize (so_BodySize = AbsoluteSize*50/1000), AtkHPRcv, ResetInterval/CutInterval y DmgByHeal
	t.Run("ZoneExeBodySizeAndCombatLoops", func(t *testing.T) {
		zMap := NewZoneMap(1, "Eld", "Elderine")
		zMap.SetDataStore(ds)
		zMap.SetHandler(&Handler{dataStore: ds})

		// BodySize = (AbsoluteSize * 50) / 1000
		mob := NewZoneMonster(400, 1, "TestBoss", "Eld", 100, 100, 0, 10, 1000, 100, 10, 10, 10, 20, 50, 10, 100)
		mob.AbsoluteSize = 2000
		if got := mob.BodySize(); got != 100 {
			t.Fatalf("BodySize(2000) = %d, want 100", got)
		}

		// AtkHPRcv en combate
		mob.CurHP = 500
		mob.AtkHPRcv = 75
		mob.AtkHPRcvDly = 1000
		mob.Aggro = map[uint16]int{1: 100}
		zMap.AddMonster(mob)
		zMap.TickMonsters1s(time.Now().Add(2 * time.Second))
		if mob.CurHP != 575 {
			t.Fatalf("AtkHPRcv in combat: CurHP=%d, want 575", mob.CurHP)
		}

		// CutInterval + CutNonAT decay de aggro por inactividad
		mob.CutInterval = 5
		mob.CutNonAT = 40
		mob.LastDamagedAt = time.Now().Add(-10 * time.Second)
		zMap.TickMonsters1s(time.Now())
		if mob.Aggro[1] != 60 {
			t.Fatalf("CutNonAT aggro decay: got %d, want 60", mob.Aggro[1])
		}

		// ResetInterval limpia aggro por completo
		mob.ResetInterval = 8
		zMap.TickMonsters1s(time.Now())
		if len(mob.Aggro) != 0 {
			t.Fatalf("ResetInterval should clear aggro, still %d entries", len(mob.Aggro))
		}

		// DmgByHealMin..Max daña no-muertos al curarlos
		mob.CurHP = 500
		mob.DmgByHealMin = 120
		mob.DmgByHealMax = 120
		bridge := NewZoneWorldBridge(zMap)
		bridge.Heal(uint32(mob.Handle), 200)
		if mob.CurHP != 380 {
			t.Fatalf("DmgByHeal should damage undead mob by 120: CurHP=%d, want 380", mob.CurHP)
		}
	})

	// 6. Ataque mágico (AtkType=2 -> MinMA/MaxMA/MH vs EquipMR), debuff on-hit (StaName/StaRate) y AggroInitialize
	t.Run("MagicAttackOnHitDebuffAndAggroInit", func(t *testing.T) {
		zMap := NewZoneMap(1, "Eld", "Elderine")
		zMap.SetDataStore(ds)
		zMap.SetHandler(&Handler{dataStore: ds})

		tmpl := &MobTemplate{
			ID:      9999,
			InxName: "TestMageMob",
			Weapons: []MobWeaponEntry{
				{
					AtkType:         2, // AT_MAGIC
					BlastRate:       1000,
					MinMA:           400,
					MaxMA:           400,
					MH:              9999,
					AtkSpd:          1000,
					StaName:         "StaCrackerWCDownRate",
					StaStrength:     1,
					StaRate:         1000,
					AggroInitialize: 1000,
				},
			},
		}
		mob := NewZoneMonster(401, 9999, "TestMageMob", "Eld", 100, 100, 0, 50, 1000, 100, 10, 10, 1, 1, 1, 10, 100)
		mob.Template = tmpl
		mob.Aggro = map[uint16]int{20: 500}

		// Jugador con AC altísimo pero MR=0 -> el ataque mágico ignora AC y hace daño real + aplica debuff + limpia aggro
		target := &ZonePlayer{
			MapObjectID: 20,
			CurrentMap:  zMap,
			MaxHP:       2000,
			EquipAC:     99999,
			EquipMR:     0,
			EquipTB:     0,
			Char:        &database.Character{ID: 77, CurHP: 2000, XPos: 120, YPos: 100},
		}
		zMap.executeMonsterAttack(mob, target, time.Now(), ds, cat)

		if target.Char.CurHP >= 2000 {
			t.Fatalf("magic attack (AtkType=2) should ignore EquipAC=99999 and deal damage, CurHP=%d", target.Char.CurHP)
		}
		if len(target.ActiveStates) == 0 {
			t.Fatalf("expected MobWeapon.StaName (StaRate=1000) to apply AbState on-hit")
		}
		if len(mob.Aggro) != 0 {
			t.Fatalf("expected MobWeapon.AggroInitialize=1000 to clear target aggro, got %v", mob.Aggro)
		}
	})

	// 7. BroadAtDead -> PROTO_NC_BAT_MOBSLAYER_CMD (0x244C) según Zone.pdb
	t.Run("BroadAtDeadMobSlayerPacket", func(t *testing.T) {
		mob := NewZoneMonster(402, 7000, "Helga", "Eld", 100, 100, 0, 105, 1000, 100, 10, 10, 10, 20, 50, 10, 100)
		mob.BroadAtDead = true
		mob.DamageContrib = map[int]int{101: 600, 202: 400}

		pw := buildMobSlayerPacket(mob)
		if pw == nil {
			t.Fatal("buildMobSlayerPacket returned nil")
		}
		if op := pw.OpCode(); op != protocol.PROTO_NC_BAT_MOBSLAYER_CMD {
			t.Fatalf("opcode=0x%04X, want 0x%04X", op, protocol.PROTO_NC_BAT_MOBSLAYER_CMD)
		}
		data := pw.Data()
		// Data() incluye 2B opcode + 2B killedmob + 1B number + 2*4B slayers = 13B
		if len(data) != 13 {
			t.Fatalf("PROTO_NC_BAT_MOBSLAYER_CMD len=%d, want 13", len(data))
		}
		if killed := binary.LittleEndian.Uint16(data[2:4]); killed != 7000 {
			t.Fatalf("killedmob=%d, want 7000", killed)
		}
		if num := data[4]; num != 2 {
			t.Fatalf("number=%d, want 2", num)
		}
	})

	// 8. MobAttackSequence SkillChanges: OutOfRange, TargetState y NextSkill
	t.Run("MobAttackSequenceOutOfRangeTargetStateNextSkill", func(t *testing.T) {
		zMap := NewZoneMap(1, "Eld", "Elderine")
		zMap.SetDataStore(ds)
		zMap.SetHandler(&Handler{dataStore: ds})

		mob := NewZoneMonster(403, 9998, "SeqBoss", "Eld", 100, 100, 0, 80, 1000, 100, 10, 10, 10, 10, 50, 10, 100)
		mob.AttackRange = 50
		mob.MobAI = &mobattack.MobAI{
			Mob: "SeqBoss",
			Sequence: []mobattack.AttackOrder{
				{Order: 0, Attack: "SkillA"},
				{Order: 1, Attack: "SkillA"},
			},
			SkillChanges: []mobattack.SkillChange{
				{Condition: "OutOfRange", Value: "-", From: "SkillA", To: "SkillRanged"},
				{Condition: "TargetState", Value: "StaPoison", From: "SkillA", To: "SkillPunish"},
				{Condition: "NextSkill", Value: "-", From: "SkillPunish", To: "SkillFinisher"},
			},
		}

		// A. OutOfRange: distancia 500 > effRange -> debe cambiar SkillA a SkillRanged
		farTarget := &ZonePlayer{MapObjectID: 30, CurrentMap: zMap, MaxHP: 1000, Char: &database.Character{ID: 80, CurHP: 1000, XPos: 600, YPos: 100}}
		zMap.executeMonsterAttack(mob, farTarget, time.Now(), ds, cat)
		if mob.LastSkillName != "SkillRanged" {
			t.Fatalf("OutOfRange: expected LastSkillName=SkillRanged, got %q", mob.LastSkillName)
		}

		// B. TargetState: cerca + target con StaPoison -> debe cambiar SkillA a SkillPunish
		nearTarget := &ZonePlayer{
			MapObjectID:  31,
			CurrentMap:   zMap,
			MaxHP:        1000,
			ActiveStates: map[uint16]*ActiveAbState{1: {Name: "StaPoison"}},
			Char:         &database.Character{ID: 81, CurHP: 1000, XPos: 120, YPos: 100},
		}
		zMap.executeMonsterAttack(mob, nearTarget, time.Now(), ds, cat)
		if mob.LastSkillName != "SkillPunish" {
			t.Fatalf("TargetState: expected LastSkillName=SkillPunish, got %q", mob.LastSkillName)
		}

		// C. NextSkill: tras SkillPunish -> debe encadenar SkillFinisher
		nearTarget.ActiveStates = nil
		zMap.executeMonsterAttack(mob, nearTarget, time.Now(), ds, cat)
		if mob.LastSkillName != "SkillFinisher" {
			t.Fatalf("NextSkill: expected LastSkillName=SkillFinisher, got %q", mob.LastSkillName)
		}
	})

	// 9. Auto-enlace de AIScriptFunc por InxName al spawnear + inicialización perezosa de VM Lua
	t.Run("AutoBindAIScriptFuncOnSpawn", func(t *testing.T) {
		// Un mob normal (Slime) NO debe inicializar la VM Lua del mapa
		slimeMap := NewZoneMap(1, "Eld", "Elderine")
		slimeMap.SetDataStore(ds)
		slime := cat.ByInx["slime"]
		if slime == nil {
			t.Fatal("Slime not found")
		}
		sm := slimeMap.SpawnMobFromTemplate(slime, 100, 100, 0, "", 0, false)
		if sm.AIScriptFunc != "" {
			t.Fatalf("Slime should not have AIScriptFunc, got %q", sm.AIScriptFunc)
		}
		if slimeMap.luaEngine != nil {
			t.Fatalf("Slime spawn should not lazily initialize map Lua VM")
		}

		// Un boss con script (BH_Albireo) debe auto-enlazar AIScriptFunc, inicializar VM Lua completa y ejecutar TickMonsters100ms
		bossMap := NewZoneMap(2, "AdlF", "AdlF")
		bossMap.SetDataStore(ds)
		bossTmpl := cat.ByInx["bh_albireo"]
		if bossTmpl == nil {
			t.Fatal("BH_Albireo not found in MobCatalog")
		}
		boss := bossMap.SpawnMobFromTemplate(bossTmpl, 500, 500, 0, "", 0, false)
		if boss.AIScriptFunc != bossTmpl.InxName {
			t.Fatalf("expected auto-bound AIScriptFunc=%q, got %q", bossTmpl.InxName, boss.AIScriptFunc)
		}
		if bossMap.luaEngine == nil {
			t.Fatal("expected map Lua VM to be initialized on demand for BH_Albireo")
		}
		if bossMap.worldBridge == nil {
			t.Fatal("expected ZoneWorldBridge to be attached to map Lua VM")
		}
		if bossMap.luaEngine.GetGlobal("cAIScriptFunc").Type().String() != "function" {
			t.Fatal("expected ZoneWorldBridge global cAIScriptFunc to be registered in map Lua VM")
		}
		if bossMap.luaEngine.GetGlobal("main").Type().String() != "function" {
			t.Fatal("expected DefaultBehavior.lua global main to be loaded in map Lua VM")
		}
		if bossMap.luaEngine.GetGlobal(boss.AIScriptFunc).Type().String() != "function" {
			t.Fatalf("expected Lua global function %q to be loaded in map VM", boss.AIScriptFunc)
		}
		// Instrumentar spy en Lua para comprobar que TickMonsters100ms invoca RunMobBehaviorLua -> BH_Albireo(handle, mapID)
		spyPath := filepath.Join(t.TempDir(), "spy.lua")
		spySrc := `
__orig_ai = BH_Albireo
__ai_calls = 0
__ai_last_handle = 0
function BH_Albireo(h, m)
	__ai_calls = __ai_calls + 1
	__ai_last_handle = h
	return __orig_ai(h, m)
end
`
		if err := os.WriteFile(spyPath, []byte(spySrc), 0644); err != nil {
			t.Fatalf("failed to write Lua spy: %v", err)
		}
		if err := bossMap.luaEngine.DoFile(spyPath); err != nil {
			t.Fatalf("failed to load Lua spy: %v", err)
		}
		bossMap.TickMonsters100ms(time.Now())
		if bossMap.luaEngine.GetGlobal("__ai_calls").String() == "0" {
			t.Fatal("expected TickMonsters100ms to invoke RunMobBehaviorLua -> BH_Albireo")
		}
		if boss.AIScriptFunc != bossTmpl.InxName {
			t.Fatalf("AIScriptFunc should be preserved after tick, got %q", boss.AIScriptFunc)
		}
		// Verificar que el ciclo de respawn preserva AIScriptFunc
		bossMap.respawnMonster(boss)
		if boss.AIScriptFunc != bossTmpl.InxName {
			t.Fatalf("AIScriptFunc should be preserved after respawn, got %q", boss.AIScriptFunc)
		}
	})

	// 10. Enlace de MobRoam por groupID (MobRegen) + avance por waypoints + reset limpio en respawn
	t.Run("MobRoamGroupIDBindingAndWaypoints", func(t *testing.T) {
		roamMap := NewZoneMap(3, "AdlThorn01", "AdlThorn01")
		roamMap.SetDataStore(ds)
		tmpl := cat.ByInx["fognepilim"]
		if tmpl == nil {
			t.Fatal("FogNepilim not found in MobCatalog")
		}
		rt, ok := ds.MobRoam.GetRoute("AdlThornR01")
		if !ok || len(rt.Points) < 2 {
			t.Fatalf("expected AdlThornR01 route with >=2 waypoints in MobRoam")
		}
		// Spawnear en el primer waypoint con groupID="AdlThornR01"
		wp0 := rt.Points[0]
		wp1 := rt.Points[1]
		mob := roamMap.SpawnMobFromTemplate(tmpl, int32(wp0.X), int32(wp0.Y), 0, "AdlThornR01", 60, false)
		if mob.Route == nil || mob.Route.Route != "AdlThornR01" {
			t.Fatalf("expected mob.Route bound to AdlThornR01 via groupID, got %+v", mob.Route)
		}
		if mob.AIState != MobAIRoam {
			t.Fatalf("expected MobAIRoam state, got %v", mob.AIState)
		}

		// Avanzar TickMonsters100ms simulando tiempo real: primero llega a wp0 (pasa a RoamIndex=1),
		// luego pasa RoamRestTimeMs y camina hacia wp1.
		base := time.Now()
		roamMap.TickMonsters100ms(base)
		if mob.RoamIndex != 1 {
			t.Fatalf("expected RoamIndex=1 after reaching wp0, got %d", mob.RoamIndex)
		}
		startX, startY := mob.X, mob.Y
		// Avanzar más allá del tiempo de descanso y simular varios ticks de movimiento
		cur := base.Add(10 * time.Second)
		for i := 0; i < 6; i++ {
			roamMap.TickMonsters100ms(cur)
			cur = cur.Add(500 * time.Millisecond)
		}
		if mob.X == startX && mob.Y == startY {
			t.Fatalf("expected mob to move from wp0(%d,%d) toward wp1(%d,%d), stayed at (%d,%d)",
				startX, startY, wp1.X, wp1.Y, mob.X, mob.Y)
		}
		if mob.DestX != int32(wp1.X) || mob.DestY != int32(wp1.Y) {
			t.Fatalf("expected mob destination=(%d,%d) [wp1], got (%d,%d)", wp1.X, wp1.Y, mob.DestX, mob.DestY)
		}

		// Verificar que respawnMonster preserva Route y resetea RoamIndex=0 y RoamReverse=false
		mob.RoamIndex = 2
		mob.RoamReverse = true
		roamMap.respawnMonster(mob)
		if mob.Route == nil || mob.Route.Route != "AdlThornR01" {
			t.Fatalf("expected Route preserved after respawn, got %+v", mob.Route)
		}
		if mob.RoamIndex != 0 || mob.RoamReverse {
			t.Fatalf("expected RoamIndex=0 and RoamReverse=false after respawn, got idx=%d rev=%v", mob.RoamIndex, mob.RoamReverse)
		}
		if mob.AIState != MobAIRoam {
			t.Fatalf("expected AIState=MobAIRoam after respawn, got %v", mob.AIState)
		}
	})

	// 11. Respawn dinámico oficial de MobRegen (Zone.exe 0x004B54FA): DeltaSecs/Deltas/RegMin/RegMax + KillNum + bridgeGroupRegenByName
	t.Run("MobRegenDynamicRespawnKillNumAndLuaGroup", func(t *testing.T) {
		// A) Aceleración y desaceleración con Rcos01_01 (KingCrab: std=5, min=1, max=7, deltas=[-3,-2,0,1,2], secs=[15,25,60,120])
		rcos, ok := ds.MobRegen["RouCos01"]
		if !ok {
			t.Fatal("RouCos01 MobRegen not found")
		}
		grp, ok := rcos.Groups["Rcos01_01"]
		if !ok || len(grp.Mobs) == 0 {
			t.Fatal("Rcos01_01 group not found in RouCos01")
		}
		entry := grp.Mobs[0]
		zm := NewZoneMap(4, "Eld", "Elderine")
		zm.SetDataStore(ds)
		kcTmpl := cat.LookupTemplate(entry.Mob)
		if kcTmpl == nil {
			t.Fatalf("template %q not found", entry.Mob)
		}
		mob := zm.SpawnMobFromTemplate(kcTmpl, 500, 500, 0, "Rcos01_01", entry.RegStandard, false)
		mob.AttachRegenEntry(entry)
		if mob.RegenIntervalSec != 5 {
			t.Fatalf("expected initial RegenIntervalSec=5, got %d", mob.RegenIntervalSec)
		}

		// Muerte rápida (alive=10s < 15s -> delta=-3 => 5-3 = 2s)
		t0 := time.Now()
		mob.SpawnedAt = t0
		zm.NotifyMonsterDeathAt(mob, nil, t0.Add(10*time.Second))
		if mob.RegenIntervalSec != 2 {
			t.Fatalf("fast kill (<15s): expected RegenIntervalSec=2, got %d", mob.RegenIntervalSec)
		}

		// Segunda muerte rápida (alive=20s < 25s -> delta=-2 => 2-2=0 clamped a RegMin=1)
		mob.SpawnedAt = t0
		zm.NotifyMonsterDeathAt(mob, nil, t0.Add(20*time.Second))
		if mob.RegenIntervalSec != 1 {
			t.Fatalf("second fast kill (<25s): expected clamped RegMin=1, got %d", mob.RegenIntervalSec)
		}

		// Banda neutra (alive=60s: no <25 y no >60 -> delta=0 => se mantiene en 1)
		mob.SpawnedAt = t0
		zm.NotifyMonsterDeathAt(mob, nil, t0.Add(60*time.Second))
		if mob.RegenIntervalSec != 1 {
			t.Fatalf("neutral band (==60s): expected RegenIntervalSec=1, got %d", mob.RegenIntervalSec)
		}

		// Muerte lenta (alive=90s > 60s y <=120s -> delta=+1 => 1+1 = 2)
		mob.SpawnedAt = t0
		zm.NotifyMonsterDeathAt(mob, nil, t0.Add(90*time.Second))
		if mob.RegenIntervalSec != 2 {
			t.Fatalf("slow kill (>60s): expected RegenIntervalSec=2, got %d", mob.RegenIntervalSec)
		}

		// Varias muertes muy lentas (alive=200s > 120s -> delta=+2 cada vez, clamped a RegMax=7)
		for i := 0; i < 4; i++ {
			mob.SpawnedAt = t0
			zm.NotifyMonsterDeathAt(mob, nil, t0.Add(200*time.Second))
		}
		if mob.RegenIntervalSec != 7 {
			t.Fatalf("very slow kills (>120s): expected clamped RegMax=7, got %d", mob.RegenIntervalSec)
		}

		// B) Corte por KillNum=1 usando el grupo real "boss" de data/MobRegen/R_Helga01.json
		rhelga, ok := ds.MobRegen["R_Helga01"]
		if !ok {
			t.Fatal("R_Helga01 MobRegen not found")
		}
		bossGrp, ok := rhelga.Groups["boss"]
		if !ok || len(bossGrp.Mobs) == 0 {
			t.Fatal("boss group not found in R_Helga01")
		}
		helgaEntry := bossGrp.Mobs[0]
		if helgaEntry.KillNum != 1 {
			t.Fatalf("expected R_Helga01 boss KillNum=1, got %d", helgaEntry.KillNum)
		}
		helgaTmpl := cat.LookupTemplate(helgaEntry.Mob)
		if helgaTmpl == nil {
			t.Fatalf("Helga template %q not found", helgaEntry.Mob)
		}
		helga := zm.SpawnMobFromTemplate(helgaTmpl, 600, 600, 0, "boss", helgaEntry.RegStandard, false)
		helga.AttachRegenEntry(helgaEntry)
		zm.NotifyMonsterDeathAt(helga, nil, t0.Add(30*time.Second))
		if helga.RegenIntervalSec != -1 || !helga.RespawnTime.IsZero() {
			t.Fatalf("KillNum=1 reached: expected no respawn (RegenIntervalSec=-1, RespawnTime=zero), got sec=%d respawn=%v",
				helga.RegenIntervalSec, helga.RespawnTime)
		}

		// C) bridgeGroupRegenByName respeta Enabled, IsFamily y RegStandard (grupo AdlThornR01: is_family=true, reg_standard=597)
		luaMap := NewZoneMap(5, "Eld", "Elderine")
		luaMap.SetDataStore(ds)
		before := len(luaMap.GetAllMonsters())
		spawned := luaMap.bridgeGroupRegenByName("", "AdlThornR01", 0, 0, 0, 0)
		if spawned != 1 {
			t.Fatalf("bridgeGroupRegenByName(AdlThornR01): expected 1 mob spawned, got %d", spawned)
		}
		mobs := luaMap.GetAllMonsters()
		if len(mobs) != before+1 {
			t.Fatalf("expected %d mobs on map, got %d", before+1, len(mobs))
		}
		var spawnedMob *ZoneMonster
		for _, mm := range mobs {
			if mm.RegenGroupID == "AdlThornR01" {
				spawnedMob = mm
				break
			}
		}
		if spawnedMob == nil {
			t.Fatal("spawned mob from AdlThornR01 not found")
		}
		if spawnedMob.RegenIntervalSec != 602 && spawnedMob.RegenIntervalSec != 597 {
			// AdlThornR01 tiene reg_standard=597, reg_min=602, reg_max=0 -> clamped a RegMin=602
			t.Fatalf("expected RegenIntervalSec=602 (clamped from RegStandard=597/RegMin=602), got %d", spawnedMob.RegenIntervalSec)
		}
		if spawnedMob.FamilyRescueCnt <= 0 || spawnedMob.FamilyRescueArea <= 0 {
			t.Fatalf("expected IsFamily active (FamilyRescueCnt>0, Area>0), got cnt=%d area=%d",
				spawnedMob.FamilyRescueCnt, spawnedMob.FamilyRescueArea)
		}
		if spawnedMob.Route == nil || spawnedMob.Route.Route != "AdlThornR01" {
			t.Fatalf("expected Route AdlThornR01 auto-bound via bridgeGroupRegenByName, got %+v", spawnedMob.Route)
		}

		// D) Verificar que bridgeGroupRegenByName omite entries con Enabled=false y aplica fallback IsFamily (2/500) + RegStandard
		luaMap.mu.Lock()
		luaMap.regenGroups["TestLuaFamilyGrp"] = &MobRegenGroup{
			GroupID: "TestLuaFamilyGrp",
			Def: mobregen.Group{
				Enabled:  true,
				IsFamily: true,
				CenterX:  800,
				CenterY:  800,
				Mobs: []mobregen.MobSpawnEntry{
					{Mob: "Slime", Count: 2, Enabled: false, RegStandard: 30},
					{Mob: "Slime", Count: 1, Enabled: true, RegStandard: 42},
				},
			},
		}
		luaMap.mu.Unlock()
		n2 := luaMap.bridgeGroupRegenByName("", "TestLuaFamilyGrp", 0, 0, 0, 0)
		if n2 != 1 {
			t.Fatalf("expected only 1 enabled entry spawned from TestLuaFamilyGrp, got %d", n2)
		}
		var slimeFam *ZoneMonster
		for _, mm := range luaMap.GetAllMonsters() {
			if mm.RegenGroupID == "TestLuaFamilyGrp" {
				slimeFam = mm
				break
			}
		}
		if slimeFam == nil {
			t.Fatal("TestLuaFamilyGrp mob not found")
		}
		if slimeFam.RegenIntervalSec != 42 {
			t.Fatalf("expected RegenIntervalSec=42 from entry.RegStandard, got %d", slimeFam.RegenIntervalSec)
		}
		if slimeFam.FamilyRescueCnt != 2 || slimeFam.FamilyRescueArea != 500 {
			t.Fatalf("expected IsFamily fallback (2/500), got cnt=%d area=%d",
				slimeFam.FamilyRescueCnt, slimeFam.FamilyRescueArea)
		}
	})

	// 12. Evaluación real de triggers data/MobSetting/*.json + data/World/NPC/NPCAction.json (ChristmasTree + DT_RadionOre)
	t.Run("MobSettingTriggersChristmasTreeAndRadionOre", func(t *testing.T) {
		evMap := NewZoneMap(6, "Eld", "Elderine")
		evMap.SetDataStore(ds)

		treeTmpl := cat.ByInx["christmastree"]
		if treeTmpl == nil {
			t.Fatal("ChristmasTree not found in MobCatalog")
		}
		tree := evMap.SpawnMobFromTemplate(treeTmpl, 1000, 1000, 0, "", 60, false)
		if len(tree.Triggers) == 0 {
			t.Fatal("expected ChristmasTree to have MobSetting triggers loaded")
		}

		player := &ZonePlayer{
			MapObjectID: 42,
			Char: &database.Character{
				ID:         42,
				Name:       "FestiveHero",
				Level:      50,
				XPos:       1050,
				YPos:       1000,
				CurHP:      200,
				CurSP:      100,
				TCharacter: database.TCharacter{Class: 1},
			},
			MaxHP: 1000,
			MaxSP: 500,
		}

		staSpUp := ds.SkillCatalog.LookupAbState("StaEventSpUp")
		staSpeed := ds.SkillCatalog.LookupAbState("StaEventSpeed")
		if staSpUp == nil || staSpeed == nil {
			t.Fatalf("expected StaEventSpUp and StaEventSpeed in SkillCatalog")
		}

		// Emote 23 (condition_id=12 -> dispell otros + AbState StaEventSpUp action_id=18)
		evMap.EmoticonPlayer(player, 23)
		if !player.HasAbState(staSpUp.ID) {
			t.Fatalf("expected emote 23 near ChristmasTree to apply StaEventSpUp (id=%d)", staSpUp.ID)
		}

		// Emote 24 (condition_id=13 -> dispell StaEventSpUp action_id=23 + AbState StaEventSpeed action_id=20)
		evMap.EmoticonPlayer(player, 24)
		if player.HasAbState(staSpUp.ID) {
			t.Fatalf("expected emote 24 near ChristmasTree to dispel StaEventSpUp (id=%d)", staSpUp.ID)
		}
		if !player.HasAbState(staSpeed.ID) {
			t.Fatalf("expected emote 24 near ChristmasTree to apply StaEventSpeed (id=%d)", staSpeed.ID)
		}

		// DT_RadionOre (condition_id=20 AttackMob -> action_id=31 AbState, 32 RestoreRate HP, 33 RestoreRate SP)
		oreTmpl := cat.ByInx["dt_radionore"]
		if oreTmpl == nil {
			t.Fatal("DT_RadionOre not found in MobCatalog")
		}
		ore := evMap.SpawnMobFromTemplate(oreTmpl, 2000, 2000, 0, "", 60, false)
		fired := evMap.EvaluateMobSettingTriggers(ore, player, MobSettingEvent{
			Type: MobSettingEventAttackMob,
			Now:  time.Now(),
		})
		if fired < 2 {
			t.Fatalf("expected AttackMob triggers on DT_RadionOre to execute (>=2), got %d", fired)
		}
		if player.Char.CurHP != player.MaxHP || player.Char.CurSP != player.MaxSP {
			t.Fatalf("expected DT_RadionOre RestoreRate HP/SP to heal to max (%d/%d), got (%d/%d)",
				player.MaxHP, player.MaxSP, player.Char.CurHP, player.Char.CurSP)
		}
	})
}
