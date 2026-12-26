package zone

import (
	"encoding/binary"
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestDropsParity_Block1_ExpPartyAndBonuses(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}

	// 1. Curva oficial ExpRecalculation.json byLevelDiff (Zone.exe @ 0x00481810)
	t.Run("GetLevelDiffExpRate", func(t *testing.T) {
		cs := ds.CombatStore
		cases := []struct {
			diff int
			want int
		}{
			{-35, 0},
			{-30, 0},
			{-29, 200},
			{-15, 1200}, // interpolado entre -24 (1200) y -10 (1200)
			{-5, 1200},
			{-2, 1050},
			{0, 1000},
			{2, 950},
			{6, 500},
			{10, 5},
			{11, 0},
			{50, 0},
		}
		for _, tc := range cases {
			if got := cs.GetLevelDiffExpRate(tc.diff); got != tc.want {
				t.Errorf("GetLevelDiffExpRate(%d) = %d, want %d", tc.diff, got, tc.want)
			}
		}
	})

	// 2. Reparto multi-atacante proporcional al daño (HitMeList::EnemyList::el_ExpDistribute @ 0x004828B0)
	t.Run("MultiAttackerDamageProportionalExp", func(t *testing.T) {
		repo := database.NewMemoryCharacterRepository()
		h := &Handler{
			dataStore: ds,
			itemStore: ds.ItemStore,
			charRepo:  repo,
		}
		zm := NewZoneMap(10, "Eld", "Elderine")
		zm.SetDataStore(ds)

		pA := &ZonePlayer{
			MapObjectID: 101,
			Char: &database.Character{
				ID: 101, Name: "SoloA", Level: 20, XPos: 500, YPos: 500,
			},
		}
		pB := &ZonePlayer{
			MapObjectID: 102,
			Char: &database.Character{
				ID: 102, Name: "SoloB", Level: 20, XPos: 520, YPos: 500,
			},
		}
		zm.AddPlayer(pA)
		zm.AddPlayer(pB)

		mob := &ZoneMonster{
			Handle:   5001,
			MobID:    1,
			InxName:  "TestMob",
			Level:    20, // diff=0 -> 1000/1000
			Exp:      1000,
			EXPRange: 1500,
			Rank:     5, // Verificar que NO otorga fama hardcodeada
			X:        510,
			Y:        500,
			DamageContrib: map[int]int{
				101: 750,
				102: 250,
			},
		}

		h.HandleMonsterDeath(zm, mob, pA)
		if pA.Char.TCharacterState.Exp != 750 {
			t.Fatalf("SoloA expected 750 EXP (75%% dmg), got %d", pA.Char.TCharacterState.Exp)
		}
		if pB.Char.TCharacterState.Exp != 250 {
			t.Fatalf("SoloB expected 250 EXP (25%% dmg), got %d", pB.Char.TCharacterState.Exp)
		}
		if pA.Char.TCharacterState.Fame != 0 {
			t.Fatalf("expected no hardcoded fame gain for Rank>=4, got %d", pA.Char.TCharacterState.Fame)
		}
	})

	// 3. Party EXP: NearFriendInformationSummary (nfis_ExpBase (lv+5)^2 + nfis_ExpBonus lv^2 si topLv-lv<=20)
	t.Run("PartyExpSquaredWeightingAndBonusEligibility", func(t *testing.T) {
		repo := database.NewMemoryCharacterRepository()
		h := &Handler{
			dataStore: ds,
			itemStore: ds.ItemStore,
			charRepo:  repo,
		}
		zm := NewZoneMap(11, "Eld", "Elderine")
		zm.SetDataStore(ds)

		// Crear party con miembro Lv 10 y miembro Lv 40 (topLv - lv = 30 > 20 -> Lv 10 NO cobra bonus de party)
		partyNo, err := repo.CreateParty(201, 0)
		if err != nil || partyNo <= 0 {
			t.Fatalf("CreateParty: %v", err)
		}
		if err := repo.AddPartyMember(partyNo, 202, 0); err != nil {
			t.Fatalf("AddPartyMember: %v", err)
		}

		pHigh := &ZonePlayer{
			MapObjectID: 201,
			Char: &database.Character{
				ID: 201, Name: "HighLv", Level: 40, XPos: 600, YPos: 600,
			},
		}
		pLow := &ZonePlayer{
			MapObjectID: 202,
			Char: &database.Character{
				ID: 202, Name: "LowLv", Level: 10, XPos: 620, YPos: 600,
			},
		}
		zm.AddPlayer(pHigh)
		zm.AddPlayer(pLow)

		// Mob Lv 35:
		//   pHigh (40): diff = +5 -> ExpRecalculation = 650/1000
		//   pLow  (10): diff = -25 -> ExpRecalculation = 1000/1000
		// sumBase = (40+5)^2 + (10+5)^2 = 2025 + 225 = 2250
		// Para groupExp = 10000:
		//   pLow base = 10000 * 225 / 2250 = 1000 (sin bonus porque 40-10=30 > 20)
		//   pHigh base = 10000 * 2025 / 2250 = 9000 + 100% del bonusPool (solo pHigh es elegible)
		mob := &ZoneMonster{
			Handle:   5002,
			MobID:    2,
			InxName:  "PartyTestMob",
			Level:    35,
			Exp:      10000,
			EXPRange: 1500,
			X:        610,
			Y:        600,
			DamageContrib: map[int]int{
				201: 1000,
			},
		}

		// Paridad Zone.exe lid_Call (0x00483538..0x00483557): PartyBonusByMember se indexa por cantidad
		// de miembros ELEGIBLES (topLv - lv <= 20), que en este caso es 1 (solo pHigh) -> ratio = 1000 (bonusPool = 0).
		pt := getPartyBonusTables(ds)
		memberRatio := 1000
		if pt != nil {
			if r, ok := pt.ByMember[1]; ok {
				memberRatio = r
			}
		}
		bonusPool := uint64(0)
		if memberRatio > 1000 {
			bonusPool = (10000 * uint64(memberRatio-1000)) / 1000
		}
		wantLowRaw := uint64(1000)
		if pt != nil {
			if lim, ok := pt.MaxLvLim[10]; ok && lim > 0 && wantLowRaw > lim {
				wantLowRaw = lim
			}
		}
		wantHighRaw := uint64(9000) + bonusPool
		if pt != nil {
			if lim, ok := pt.MaxLvLim[40]; ok && lim > 0 && wantHighRaw > lim {
				wantHighRaw = lim
			}
		}
		wantHigh := (wantHighRaw * uint64(ds.CombatStore.GetLevelDiffExpRate(5))) / 1000
		wantLow := (wantLowRaw * uint64(ds.CombatStore.GetLevelDiffExpRate(-25))) / 1000

		h.HandleMonsterDeath(zm, mob, pHigh)
		if uint64(pHigh.Char.TCharacterState.Exp) != wantHigh {
			t.Fatalf("pHigh EXP = %d, want %d (memberRatio=%d, bonusPool=%d)", pHigh.Char.TCharacterState.Exp, wantHigh, memberRatio, bonusPool)
		}
		if uint64(pLow.Char.TCharacterState.Exp) != wantLow {
			t.Fatalf("pLow EXP = %d, want %d", pLow.Char.TCharacterState.Exp, wantLow)
		}
	})

	// 4. AbState EXP (SAA_EXPRATE) + RestExp acotados a Common.MaxExpBonus (3000)
	t.Run("AbStateAndRestExpCappedAtMaxExpBonus", func(t *testing.T) {
		h := &Handler{dataStore: ds}
		p := &ZonePlayer{
			Char: &database.Character{
				ID: 301, Level: 30,
			},
			AbExpRate:        2500, // +250%
			RestExpBonusRate: 1,    // +10% (RestExpRate=1100) -> total 3600 -> capped a MaxExpBonus=3000 (3x)
		}
		got := h.applyLevelDiffAndPlayerExpBonuses(p, 1000, 30)
		if got != 3000 {
			t.Fatalf("expected capped EXP=3000 (300%% MaxExpBonus), got %d", got)
		}

		// Sin exceso: +50% AbState + 10% RestExp = 1600 (1.6x)
		p.AbExpRate = 500
		got2 := h.applyLevelDiffAndPlayerExpBonuses(p, 1000, 30)
		if got2 != 1600 {
			t.Fatalf("expected EXP=1600 (160%%), got %d", got2)
		}
	})
}

func TestDropsParity_Block2_DropRateForcedUpgradeLootModesAndCenSplit(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}

	// 1. Penalización de DropRate por nivel (Zone.exe dilfs_ItemDrop @ 0x0048F015) + AbDropRate + FieldBonus
	t.Run("DropRateLevelPenaltyAndBonuses", func(t *testing.T) {
		zm := NewZoneMap(20, "Eld", "Elderine")
		killer := &ZonePlayer{Char: &database.Character{ID: 401, Level: 10}}

		// diff < 0 -> 1000 (100%)
		if got := computeDropRateMultiplier(zm, killer, 20); got != 1000 {
			t.Fatalf("diff=-10: expected 1000, got %d", got)
		}
		// diff = 0 -> 1000 (100%)
		if got := computeDropRateMultiplier(zm, killer, 10); got != 1000 {
			t.Fatalf("diff=0: expected 1000, got %d", got)
		}
		// diff = +5 -> (10 - 5) * 100 = 500 (50%)
		killer.Char.Level = 15
		if got := computeDropRateMultiplier(zm, killer, 10); got != 500 {
			t.Fatalf("diff=+5: expected 500, got %d", got)
		}
		if eff := effectiveDropRate(400_000, 500); eff != 200_000 {
			t.Fatalf("effectiveDropRate(400000, 500) = %d, want 200000", eff)
		}
		// diff = +10 -> 0%
		killer.Char.Level = 20
		if got := computeDropRateMultiplier(zm, killer, 10); got != 0 {
			t.Fatalf("diff=+10: expected 0, got %d", got)
		}
		// AbDropRate (+200) + FieldDropRateBonus (+150) se suman
		killer.Char.Level = 15 // base 500
		killer.AbDropRate = 200
		zm.FieldDropRateBonus = 150
		if got := computeDropRateMultiplier(zm, killer, 10); got != 850 {
			t.Fatalf("diff=+5 + AbDropRate(200) + FieldBonus(150): expected 850, got %d", got)
		}
	})

	// 2. Item_ForcedUpgrade [minUp, maxUp] en rollAndSpawnDropEntry
	t.Run("ForcedUpgradeMinMaxRange", func(t *testing.T) {
		h := &Handler{dataStore: ds, itemStore: ds.ItemStore}
		zm := NewZoneMap(21, "Eld", "Elderine")
		zm.SetDataStore(ds)

		// Elegir un ítem existente en ItemStore
		var sampleInx string
		for _, cand := range []string{"ShortSword", "LongSword", "HP_Potion01"} {
			if info, ok := ds.ItemStore.GetItemInfoByName(cand); ok && info != nil {
				sampleInx = info.InxName
				break
			}
		}
		if sampleInx == "" {
			t.Fatal("no sample item found in ItemStore")
		}

		offsetPos := func() (int32, int32) { return 500, 500 }
		for i := 0; i < 10; i++ {
			h.rollAndSpawnDropEntry(zm, sampleInx, 1, 3, 5, map[string]bool{}, offsetPos, 9001, 401, false, nil)
		}
		zm.mu.RLock()
		count := len(zm.droppedItems)
		for _, di := range zm.droppedItems {
			if di.UpgradeLevel < 3 || di.UpgradeLevel > 5 {
				zm.mu.RUnlock()
				t.Fatalf("expected UpgradeLevel in [3,5], got %d", di.UpgradeLevel)
			}
		}
		zm.mu.RUnlock()
		if count != 10 {
			t.Fatalf("expected 10 dropped items spawned, got %d", count)
		}
	})

	// 3. CLooting::GetLooter (FFA / Sequential / Random) y reparto de Cen en Party
	t.Run("PartyLootModesAndCenSplit", func(t *testing.T) {
		repo := database.NewMemoryCharacterRepository()
		h := &Handler{dataStore: ds, itemStore: ds.ItemStore, charRepo: repo}
		zm := NewZoneMap(22, "Eld", "Elderine")
		zm.SetDataStore(ds)

		p1 := &ZonePlayer{MapObjectID: 501, Char: &database.Character{ID: 501, Name: "M1", Level: 20, XPos: 700, YPos: 700}}
		p2 := &ZonePlayer{MapObjectID: 502, Char: &database.Character{ID: 502, Name: "M2", Level: 20, XPos: 720, YPos: 700}}
		zm.AddPlayer(p1)
		zm.AddPlayer(p2)

		// A) FFA (flags=0) -> owner=0, allCanLoot=true
		pFFA, err := repo.CreateParty(501, PartyLootFreeForAll)
		if err != nil {
			t.Fatalf("CreateParty FFA: %v", err)
		}
		_ = repo.AddPartyMember(pFFA, 502, 0)
		owner, ffa := h.resolveDropLooter(zm, 710, 700, 1500, false, 501, p1)
		if owner != 0 || !ffa {
			t.Fatalf("FFA: expected owner=0 ffa=true, got owner=%d ffa=%v", owner, ffa)
		}

		// Reparto de Cen en party (101 Cen -> picker 51, partner 50)
		h.distributePickedCen(zm, p1, 101)
		if p1.Char.TCharacterState.Money != 51 || p2.Char.TCharacterState.Money != 50 {
			t.Fatalf("Cen split (101): expected p1=51 p2=50, got p1=%d p2=%d",
				p1.Char.TCharacterState.Money, p2.Char.TCharacterState.Money)
		}

		// B) Sequential (flags=1) -> rota 501 -> 502 -> 501
		repo2 := database.NewMemoryCharacterRepository()
		h2 := &Handler{dataStore: ds, itemStore: ds.ItemStore, charRepo: repo2}
		pSeq, err := repo2.CreateParty(501, PartyLootSequential)
		if err != nil {
			t.Fatalf("CreateParty Seq: %v", err)
		}
		_ = repo2.AddPartyMember(pSeq, 502, 0)
		partyLootCursor.Delete(pSeq)
		o1, f1 := h2.resolveDropLooter(zm, 710, 700, 1500, false, 501, p1)
		o2, f2 := h2.resolveDropLooter(zm, 710, 700, 1500, false, 501, p1)
		o3, f3 := h2.resolveDropLooter(zm, 710, 700, 1500, false, 501, p1)
		if f1 || f2 || f3 || o1 == o2 || o1 != o3 {
			t.Fatalf("Sequential: expected alternating owners (o1!=o2, o1==o3, ffa=false), got (%d,%v) (%d,%v) (%d,%v)",
				o1, f1, o2, f2, o3, f3)
		}

		// C) Random (flags=2) -> siempre miembro válido (501 o 502) y ffa=false
		repo3 := database.NewMemoryCharacterRepository()
		h3 := &Handler{dataStore: ds, itemStore: ds.ItemStore, charRepo: repo3}
		pRnd, err := repo3.CreateParty(501, PartyLootRandom)
		if err != nil {
			t.Fatalf("CreateParty Random: %v", err)
		}
		_ = repo3.AddPartyMember(pRnd, 502, 0)
		for i := 0; i < 10; i++ {
			o, f := h3.resolveDropLooter(zm, 710, 700, 1500, false, 501, p1)
			if f || (o != 501 && o != 502) {
				t.Fatalf("Random: expected owner in {501,502} and ffa=false, got (%d,%v)", o, f)
			}
		}
	})
}

func TestTitlesParity_CTKillMobAndLevelUp(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}

	repo := database.NewMemoryCharacterRepository()
	h := &Handler{dataStore: ds, charRepo: repo}

	// 1. Matar un Slime Lv 1 siendo jugador Lv 1 solo avanza Type 11 (Monster Hunter) con ElementNo=0xFF sin falsos desbloqueos
	p1 := &ZonePlayer{
		MapObjectID: 601,
		Char: &database.Character{
			ID: 601, Name: "SlimeTester", Level: 1, TCharacter: database.TCharacter{Class: 1},
		},
	}
	slime := &ZoneMonster{Handle: 7001, MobID: 1, InxName: "Slime", Level: 1}
	h.OnMonsterKilledTitles(p1, slime)

	titles, err := repo.GetCharacterTitles(601)
	if err != nil {
		t.Fatalf("GetCharacterTitles: %v", err)
	}
	if len(titles) != 1 || titles[0].TitleType != int16(TitleTypeKillMob) {
		t.Fatalf("expected ONLY Type 11 (Monster Hunter) tracked on Slime kill, got %+v", titles)
	}
	if titles[0].ElementValue != 1 || titles[0].ElementNo != TitleElementLocked {
		t.Fatalf("expected ElementValue=1 ElementNo=0xFF (not unlocked yet, Value0=1000), got val=%d elem=%d",
			titles[0].ElementValue, titles[0].ElementNo)
	}

	// 2. Jugador Lv 12 matando Slime Lv 1 (mob.Level+10=11 < 12) NO debe sumar a Type 11 (Zone.exe @ 0x005CBEE7)
	pHigh := &ZonePlayer{
		MapObjectID: 602,
		Char: &database.Character{
			ID: 602, Name: "HighTester", Level: 12, TCharacter: database.TCharacter{Class: 1},
		},
	}
	h.OnMonsterKilledTitles(pHigh, slime)
	highTitles, _ := repo.GetCharacterTitles(602)
	if len(highTitles) != 0 {
		t.Fatalf("expected no title progress when mob.Level+10 < player.Level, got %+v", highTitles)
	}

	// 3. Alcanzar Value0=1000 en Type 11 desbloquea Stage 0 (ElementNo=0) y otorga Fame0=10
	h.UnlockOrAdvanceTitle(p1, TitleTypeKillMob, 999, false)
	titles, _ = repo.GetCharacterTitles(601)
	foundStage0 := false
	for _, tt := range titles {
		if tt.TitleType == int16(TitleTypeKillMob) && tt.ElementNo == 0 && tt.ElementValue == 1000 {
			foundStage0 = true
		}
	}
	if !foundStage0 {
		t.Fatalf("expected Type 11 Stage 0 unlocked at 1000 kills, got %+v", titles)
	}
	if p1.Char.TCharacterState.Fame != 10 {
		t.Fatalf("expected Fame0=10 on Type 11 Stage 0 unlock, got %d", p1.Char.TCharacterState.Fame)
	}

	// 4. CT_LevelUp para Fighter Lv 10 solo avanza Type 45 (Apprentice Fighter), nunca Type 118 (Silver Medalist)
	p1.Char.Level = 10
	h.OnPlayerLevelUpTitles(p1)
	titles, _ = repo.GetCharacterTitles(601)
	foundFighter := false
	for _, tt := range titles {
		if tt.TitleType == 118 || tt.TitleType == 46 || tt.TitleType == 47 || tt.TitleType == 48 {
			t.Fatalf("unexpected non-Fighter level title Type %d unlocked", tt.TitleType)
		}
		if tt.TitleType == int16(TitleTypeLevelFighter) && tt.ElementNo == 0 {
			foundFighter = true
		}
	}
	if !foundFighter {
		t.Fatalf("expected Fighter level title Type 45 Stage 0 unlocked at Lv 10, got %+v", titles)
	}
}

func TestSlimeDropInRouRealDataStore(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}

	repo := database.NewMemoryCharacterRepository()
	h := NewHandler(repo, nil, ds.ClassStore, ds.FieldStore, ds.ChkEngine)
	h.SetDataStore(ds)

	rou := h.MapManager().GetOrCreateMap("Rou")
	if rou == nil {
		t.Fatal("Rou map not created")
	}

	// Verificar que ItemDropGroupIndex (ItemInfoServer.shn DropGroupA/DropGroupB) resuelve LowCarcass
	grpIdx := getItemDropGroupIndex(ds)
	if grpIdx == nil || len(grpIdx.ByGroup["lowcarcass"]) == 0 {
		t.Fatal("expected ItemInfoServer.shn DropGroupA/DropGroupB to index 'lowcarcass' items")
	}

	cc := &aoiCaptureConn{}
	cli, _ := network.NewClient(cc, nil)
	player := &ZonePlayer{
		MapObjectID: 10,
		Client:      cli,
		CurrentMap:  rou,
		Char: &database.Character{
			ID: 10, Name: "RouSlimeKiller", Level: 1, XPos: 6500, YPos: 6500,
		},
	}
	rou.AddPlayer(player)

	// Matar 10 Slimes reales en Rou con el jugador en AOI
	cc.buf.Reset()
	for i := 0; i < 10; i++ {
		slime, err := rou.SpawnMonsterByInx("Slime", 6520, 6500, false)
		if err != nil {
			t.Fatalf("SpawnMonsterByInx Slime: %v", err)
		}
		slime.CurHP = 1
		rou.ApplyDamageToMonster(slime, player, 100)
	}

	rou.mu.RLock()
	totalDrops := len(rou.droppedItems)
	rou.mu.RUnlock()

	pkts := decodeCapturedPackets(t, cc.buf.Bytes())
	dropPkts := 0
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_DROPEDITEM_CMD {
			if len(pkt.Payload) != 15 {
				t.Fatalf("expected PROTO_NC_BRIEFINFO_DROPEDITEM_CMD payload=15B, got %dB", len(pkt.Payload))
			}
			dropPkts++
		}
	}
	if totalDrops == 0 {
		t.Fatalf("expected >0 dropped items in Rou after killing 10 Slimes, got 0")
	}
	if dropPkts != totalDrops {
		t.Fatalf("expected %d PROTO_NC_BRIEFINFO_DROPEDITEM_CMD (0x1C0A) packets sent to player in AOI, got %d", totalDrops, dropPkts)
	}
}

func TestDropsFullParity_OwnerAttrPickAndAllCanLoot(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}

	// (a) Boss/Helga: dueño del loot por mayor daño acumulado (TopDamage), NO por último golpe (killer)
	t.Run("TopDamageOwnerNotLastHit", func(t *testing.T) {
		repo := database.NewMemoryCharacterRepository()
		h := NewHandler(repo, nil, ds.ClassStore, ds.FieldStore, ds.ChkEngine)
		h.SetDataStore(ds)
		zm := h.MapManager().GetOrCreateMap("Rou")

		pTop := &ZonePlayer{MapObjectID: 801, Char: &database.Character{ID: 801, Name: "TopDPS", Level: 1, XPos: 6500, YPos: 6500}}
		pLast := &ZonePlayer{MapObjectID: 802, Char: &database.Character{ID: 802, Name: "LastHit", Level: 1, XPos: 6510, YPos: 6500}}
		zm.AddPlayer(pTop)
		zm.AddPlayer(pLast)

		dmgSnap := map[int]uint64{
			801: 9500, // mayor daño acumulado
			802: 500,  // último golpe
		}
		ownerID, looter := h.resolveTopDamageLooter(zm, dmgSnap, pLast)
		if ownerID != 801 || looter != pTop {
			t.Fatalf("expected TopDamage owner=801 (TopDPS), got owner=%d looter=%v", ownerID, looter)
		}

		// También con suma de daño de Party (Party A: 4000+4000=8000 > Solo B: 6000)
		pA1 := &ZonePlayer{MapObjectID: 803, Char: &database.Character{ID: 803, Name: "PartyA1", Level: 1, XPos: 6500, YPos: 6500}}
		pA2 := &ZonePlayer{MapObjectID: 804, Char: &database.Character{ID: 804, Name: "PartyA2", Level: 1, XPos: 6505, YPos: 6500}}
		zm.AddPlayer(pA1)
		zm.AddPlayer(pA2)
		partyNo, _ := repo.CreateParty(803, PartyLootMaster)
		_ = repo.AddPartyMember(partyNo, 804, 0)

		partyDmg := map[int]uint64{
			803: 4000,
			804: 4000, // suma Party A = 8000
			802: 6000, // Solo B (último golpe) = 6000
		}
		pOwner, pLooter := h.resolveTopDamageLooter(zm, partyDmg, pLast)
		if pOwner != 803 && pOwner != 804 {
			t.Fatalf("expected winning party member (803 or 804) for total party dmg 8000 > solo 6000, got %d", pOwner)
		}
		dropOwner, dropFFA := h.resolveDropLooter(zm, 6500, 6500, 1500, false, pOwner, pLooter)
		if dropFFA || dropOwner != 803 {
			t.Fatalf("expected PartyLootMaster to assign master 803, got owner=%d ffa=%v", dropOwner, dropFFA)
		}
	})

	// (b) Penalización de nivel: Slime Lv 1 dropea para Lv 1 y tiene 0% para Lv 11+
	t.Run("SlimeLevelPenaltyZeroAtLv11Plus", func(t *testing.T) {
		repo := database.NewMemoryCharacterRepository()
		h := NewHandler(repo, nil, ds.ClassStore, ds.FieldStore, ds.ChkEngine)
		h.SetDataStore(ds)
		rou := h.MapManager().GetOrCreateMap("Rou")

		pLv11 := &ZonePlayer{MapObjectID: 811, Char: &database.Character{ID: 811, Name: "Lv11", Level: 11, XPos: 6600, YPos: 6600}}
		rou.AddPlayer(pLv11)
		if mult := computeDropRateMultiplier(rou, pLv11, 1); mult != 0 {
			t.Fatalf("Slime Lv 1 vs Player Lv 11: expected dropMult=0, got %d", mult)
		}
		rou.mu.Lock()
		rou.droppedItems = make(map[uint16]*ZoneDroppedItem)
		rou.mu.Unlock()
		for i := 0; i < 10; i++ {
			slime, _ := rou.SpawnMonsterByInx("Slime", 6610, 6600, false)
			slime.CurHP = 1
			rou.ApplyDamageToMonster(slime, pLv11, 100)
		}
		rou.mu.RLock()
		gotDrops := len(rou.droppedItems)
		rou.mu.RUnlock()
		if gotDrops != 0 {
			t.Fatalf("expected 0 drops for Lv 11 killing 10 Lv 1 Slimes, got %d", gotDrops)
		}
	})

	// (c), (d) y (e): Attr por destinatario en 0x1C0A/0x1C0B, PICK_REQ con protección temporal y AllCanLoot
	t.Run("PerViewerAttrPickProtectionAndAllCanLoot", func(t *testing.T) {
		repo := database.NewMemoryCharacterRepository()
		h := NewHandler(repo, nil, ds.ClassStore, ds.FieldStore, ds.ChkEngine)
		h.SetDataStore(ds)
		zm := h.MapManager().GetOrCreateMap("Rou")

		ccOwner := &aoiCaptureConn{}
		cliOwner, _ := network.NewClient(ccOwner, nil)
		pOwner := &ZonePlayer{
			MapObjectID: 821, Client: cliOwner, CurrentMap: zm,
			Char: &database.Character{ID: 821, Name: "DropOwner", Level: 10, XPos: 7000, YPos: 7000},
		}

		ccOther := &aoiCaptureConn{}
		cliOther, _ := network.NewClient(ccOther, nil)
		pOther := &ZonePlayer{
			MapObjectID: 822, Client: cliOther, CurrentMap: zm,
			Char: &database.Character{ID: 822, Name: "ThirdParty", Level: 10, XPos: 7020, YPos: 7000},
		}
		h.mu.Lock()
		h.players[cliOwner] = pOwner
		h.players[cliOther] = pOther
		h.mu.Unlock()
		zm.AddPlayer(pOwner)
		zm.AddPlayer(pOther)

		// (c) Drop con dueño 821: dueño recibe Attr=0x08 (bit 3 looting=1), tercero recibe Attr=0x00 (looting=0)
		ccOwner.buf.Reset()
		ccOther.buf.Reset()
		di := zm.SpawnMonsterDrop(3001, 1, 1, 7010, 7000, 9001, 821, 30*time.Second, false, false, nil)

		ownerPkts := decodeCapturedPackets(t, ccOwner.buf.Bytes())
		otherPkts := decodeCapturedPackets(t, ccOther.buf.Bytes())
		var ownerAttr, otherAttr byte
		var gotOwner, gotOther bool
		for _, pkt := range ownerPkts {
			if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_DROPEDITEM_CMD && len(pkt.Payload) == 15 {
				ownerAttr = pkt.Payload[0x0E]
				gotOwner = true
			}
		}
		for _, pkt := range otherPkts {
			if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_DROPEDITEM_CMD && len(pkt.Payload) == 15 {
				otherAttr = pkt.Payload[0x0E]
				gotOther = true
			}
		}
		if !gotOwner || ownerAttr&DropAttrLootingBit == 0 {
			t.Fatalf("owner expected 0x1C0A with looting bit 0x08 set, got found=%v attr=0x%02X", gotOwner, ownerAttr)
		}
		if !gotOther || otherAttr&DropAttrLootingBit != 0 {
			t.Fatalf("third party expected 0x1C0A with looting bit 0x08 clear, got found=%v attr=0x%02X", gotOther, otherAttr)
		}

		// Verificar también 0x1C0B (SendDroppedItems)
		ccOwner.buf.Reset()
		ccOther.buf.Reset()
		zm.SendDroppedItems(pOwner)
		zm.SendDroppedItems(pOther)
		for _, pkt := range decodeCapturedPackets(t, ccOwner.buf.Bytes()) {
			if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_ITEMONFIELD_CMD && len(pkt.Payload) >= 16 {
				if pkt.Payload[1+0x0E]&DropAttrLootingBit == 0 {
					t.Fatalf("0x1C0B owner expected looting bit 0x08, got 0x%02X", pkt.Payload[1+0x0E])
				}
			}
		}
		for _, pkt := range decodeCapturedPackets(t, ccOther.buf.Bytes()) {
			if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_ITEMONFIELD_CMD && len(pkt.Payload) >= 16 {
				if pkt.Payload[1+0x0E]&DropAttrLootingBit != 0 {
					t.Fatalf("0x1C0B third party expected looting bit clear, got 0x%02X", pkt.Payload[1+0x0E])
				}
			}
		}

		// (d) Tercero intenta recoger antes de OwnerExpiresAt -> PROTO_NC_ITEM_PICK_ACK con error 0x0345
		sendPick := func(cli *network.Client, handle uint16) *protocol.Packet {
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_PICK_REQ)
			pw.WriteUint16(handle)
			return protocol.NewPacket(pw.Data())
		}
		ccOther.buf.Reset()
		h.handleItemPick(cliOther, sendPick(cliOther, di.Handle))
		gotDenied := false
		for _, pkt := range decodeCapturedPackets(t, ccOther.buf.Bytes()) {
			if pkt.OpCode == protocol.PROTO_NC_ITEM_PICK_ACK && len(pkt.Payload) >= 8 {
				errCode := binary.LittleEndian.Uint16(pkt.Payload[6:8])
				if errCode == 0x0345 {
					gotDenied = true
				}
			}
		}
		if !gotDenied {
			t.Fatalf("expected third-party PICK_REQ before OwnerExpiresAt to fail with 0x0345")
		}

		// Expirar OwnerExpiresAt -> CleanupExpiredDrops libera ownership, re-envía 0x1C0A con 0x08 y permite PICK_REQ (0x0341)
		di.OwnerExpiresAt = time.Now().Add(-1 * time.Second)
		ccOther.buf.Reset()
		zm.CleanupExpiredDrops(DefaultDropDespawnAge)
		gotUnlocked := false
		for _, pkt := range decodeCapturedPackets(t, ccOther.buf.Bytes()) {
			if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_DROPEDITEM_CMD && len(pkt.Payload) == 15 {
				if pkt.Payload[0x0E]&DropAttrLootingBit != 0 {
					gotUnlocked = true
				}
			}
		}
		if !gotUnlocked {
			t.Fatalf("expected CleanupExpiredDrops to re-broadcast 0x1C0A with Attr 0x08 on ownership expiry")
		}
		ccOther.buf.Reset()
		h.handleItemPick(cliOther, sendPick(cliOther, di.Handle))
		gotSuccess := false
		for _, pkt := range decodeCapturedPackets(t, ccOther.buf.Bytes()) {
			if pkt.OpCode == protocol.PROTO_NC_ITEM_PICK_ACK && len(pkt.Payload) >= 8 {
				errCode := binary.LittleEndian.Uint16(pkt.Payload[6:8])
				if errCode == 0x0341 {
					gotSuccess = true
				}
			}
		}
		if !gotSuccess {
			t.Fatalf("expected third-party PICK_REQ after OwnerExpiresAt to succeed with 0x0341")
		}

		// (e) Drop libre (AllCanLoot=true): Attr=0x08 y recogida libre para cualquier jugador
		ccOther.buf.Reset()
		freeDi := zm.SpawnMonsterDrop(3001, 1, 1, 7010, 7000, 9002, 821, 30*time.Second, true, false, nil)
		gotFreeAttr := false
		for _, pkt := range decodeCapturedPackets(t, ccOther.buf.Bytes()) {
			if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_DROPEDITEM_CMD && len(pkt.Payload) == 15 {
				if pkt.Payload[0x0E]&DropAttrLootingBit != 0 {
					gotFreeAttr = true
				}
			}
		}
		if !gotFreeAttr {
			t.Fatalf("expected AllCanLoot drop to send Attr 0x08 to third party")
		}
		ccOther.buf.Reset()
		h.handleItemPick(cliOther, sendPick(cliOther, freeDi.Handle))
		gotFreePick := false
		for _, pkt := range decodeCapturedPackets(t, ccOther.buf.Bytes()) {
			if pkt.OpCode == protocol.PROTO_NC_ITEM_PICK_ACK && len(pkt.Payload) >= 8 {
				if binary.LittleEndian.Uint16(pkt.Payload[6:8]) == 0x0341 {
					gotFreePick = true
				}
			}
		}
		if !gotFreePick {
			t.Fatalf("expected AllCanLoot drop to allow immediate pickup (0x0341) by third party")
		}

		// (f) Rango de handles DropItem [0x2904, 0x34BC) (Fiesta.bin 0x72ADD0) y PROTO_NC_MAP_LOGOUT_CMD (0x1805)
		// al recoger (looter + AOI) y al expirar (Zone.exe ShineDropItem::so_LogoutPacketBroadcast @ 0x00553B30)
		ccOwner.buf.Reset()
		ccOther.buf.Reset()
		logoutDi := zm.SpawnMonsterDrop(3001, 1, 1, 7010, 7000, 9003, 821, 30*time.Second, false, false, nil)
		if logoutDi.Handle < DropItemHandleMin || logoutDi.Handle >= DropItemHandleMax {
			t.Fatalf("expected drop handle in [0x%04X, 0x%04X), got 0x%04X (%d)", DropItemHandleMin, DropItemHandleMax, logoutDi.Handle, logoutDi.Handle)
		}
		ccOwner.buf.Reset()
		ccOther.buf.Reset()
		h.handleItemPick(cliOwner, sendPick(cliOwner, logoutDi.Handle))

		checkLogout := func(who string, raw []byte, expectHandle uint16) {
			gotLogout := false
			for _, pkt := range decodeCapturedPackets(t, raw) {
				if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD && len(pkt.Payload) == 2 && binary.LittleEndian.Uint16(pkt.Payload) == expectHandle {
					t.Fatalf("%s received deprecated 0x1C0E BRIEFINFODELETE for drop handle 0x%04X; expected 0x1805 PROTO_NC_MAP_LOGOUT_CMD", who, expectHandle)
				}
				if pkt.OpCode == protocol.PROTO_NC_MAP_LOGOUT_CMD && len(pkt.Payload) == 2 && binary.LittleEndian.Uint16(pkt.Payload) == expectHandle {
					gotLogout = true
				}
			}
			if !gotLogout {
				t.Fatalf("%s did not receive PROTO_NC_MAP_LOGOUT_CMD (0x1805) for picked drop handle 0x%04X", who, expectHandle)
			}
		}
		checkLogout("looter", ccOwner.buf.Bytes(), logoutDi.Handle)
		checkLogout("other-in-AOI", ccOther.buf.Bytes(), logoutDi.Handle)

		// Expiración de drop -> también emite PROTO_NC_MAP_LOGOUT_CMD (0x1805)
		expDi := zm.SpawnDroppedItem(3001, 1, 1, 7010, 7000, 9004, 0)
		if expDi.Handle < DropItemHandleMin || expDi.Handle >= DropItemHandleMax {
			t.Fatalf("expected SpawnDroppedItem handle in [0x%04X, 0x%04X), got 0x%04X", DropItemHandleMin, DropItemHandleMax, expDi.Handle)
		}
		expDi.CreatedAt = time.Now().Add(-5 * time.Minute)
		ccOwner.buf.Reset()
		zm.CleanupExpiredDrops(1 * time.Minute)
		checkLogout("expire-AOI", ccOwner.buf.Bytes(), expDi.Handle)
	})
}
