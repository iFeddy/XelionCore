package world

import (
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
)

func TestGuildSHNCatalog_All9WorldSHNsAndRuntimeFormulas(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadWorldDataStore(dataDir)
	if err != nil {
		t.Fatalf("LoadWorldDataStore failed: %v", err)
	}
	cat := BuildGuildSHNCatalog(ds)

	if len(cat.Grades) == 0 {
		t.Fatalf("expected GuildGradeData.shn rows loaded")
	}
	if cat.MaxMembersForGrade(1) == 0 {
		t.Fatalf("expected MaxMembersForGrade(1) > 0")
	}
	if len(cat.LevelScores) == 0 {
		t.Fatalf("expected GuildLevelScoreData.shn rows loaded")
	}
	if score := cat.WarKillScore(0, 0, 100); score == 0 {
		t.Fatalf("expected positive WarKillScore from GuildGradeScoreData + GuildLevelScoreData")
	}
	if cat.AcademyConfig.BuffName == "" {
		t.Fatalf("expected GuildAcademy.shn BuffName loaded")
	}
	if len(cat.AcademyLvUp) == 0 {
		t.Fatalf("expected GuildAcademyLevelUp.shn rows loaded")
	}
	if len(cat.AcademyRanks) == 0 {
		t.Fatalf("expected GuildAcademyRank.shn rows loaded")
	}
	if len(cat.Tournaments) == 0 {
		t.Fatalf("expected GuildTournament.shn rows loaded")
	}
	if cat.GTRequire.MinLv == 0 || cat.GTRequire.MinMem == 0 {
		t.Fatalf("expected GuildTournamentRequire.shn MinLv/MinMem loaded, got %+v", cat.GTRequire)
	}
	if len(cat.GTRewards) == 0 {
		t.Fatalf("expected GuildTournamentReward.shn rows loaded")
	}
	ts := cat.TournamentScheduleTimestamps(time.Now())
	if ts[0].IsZero() || ts[8].Before(ts[0]) {
		t.Fatalf("expected valid ordered schedule timestamps from GuildTournament.shn: %v", ts)
	}
}

func TestGuildManager_AuditP0P1Fixes(t *testing.T) {
	repo := database.NewMemoryCharacterRepositoryWithFile("")
	c1 := &database.Character{ID: 1, AccountID: 1, Name: "MasterA", Level: 80, Job: 1}
	_ = repo.CreateCharacter(c1)
	c2 := &database.Character{ID: 2, AccountID: 2, Name: "StudentB", Level: 15, Job: 1}
	_ = repo.CreateCharacter(c2)
	c3 := &database.Character{ID: 3, AccountID: 3, Name: "MasterB", Level: 80, Job: 1}
	_ = repo.CreateCharacter(c3)

	gm := NewGuildManager(repo)
	var s2sEvents []string
	gm.SetZoneNotifier(func(sym string, payload map[string]interface{}) {
		s2sEvents = append(s2sEvents, sym)
	})

	gA, err := repo.CreateGuild(c1.ID, "AlphaGuild", "pw", 1)
	if err != nil {
		t.Fatalf("CreateGuild A: %v", err)
	}
	gB, err := repo.CreateGuild(c3.ID, "BetaGuild", "pw", 1)
	if err != nil {
		t.Fatalf("CreateGuild B: %v", err)
	}
	_ = repo.CreateGuildAcademy(gA, c1.ID)
	_ = repo.AddAcademyMember(gA, c2.ID, 15)

	// 1. Emblem persistence
	if err := repo.SetGuildEmblem(gA, 5, 12); err != nil {
		t.Fatalf("SetGuildEmblem: %v", err)
	}
	emb, err := repo.GetGuildEmblem(gA)
	if err != nil || emb == nil || emb.Color != 5 || emb.Icon != 12 {
		t.Fatalf("unexpected emblem: %+v err=%v", emb, err)
	}

	// 2. Academy Graduate Detailed (fixes P0 level-as-charID bug)
	if err := repo.SetAcademyGraduate(gA, c2.ID); err != nil {
		t.Fatalf("SetAcademyGraduate: %v", err)
	}
	grads, err := repo.GetAcademyGraduatesDetailed(gA)
	if err != nil || len(grads) != 1 || grads[0].CharName != "StudentB" {
		t.Fatalf("expected StudentB in detailed graduates, got %+v err=%v", grads, err)
	}

	// 3. Guild War S2S Start + Kill Score + Expiry End
	cConn, sConn := net.Pipe()
	defer cConn.Close()
	defer sConn.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := sConn.Read(buf); err != nil {
				return
			}
		}
	}()
	cliA, _ := network.NewClient(cConn, nil)
	cliA.CharacterID = c1.ID
	cliA.CharName = "MasterA"
	gm.HandleWarReq(cliA, "BetaGuild")
	if gm.ActiveWarCount() != 2 {
		t.Fatalf("expected 2 entries in activeWars, got %d", gm.ActiveWarCount())
	}
	if pts := gm.RecordGuildWarKill(gA, gB, 0, 0, 80); pts == 0 {
		t.Fatalf("expected war kill score > 0")
	}
	gm.ForceWarExpiryForTest(gA)
	gm.UpdateGuildWars(time.Now().Add(time.Minute))
	if gm.ActiveWarCount() != 0 {
		t.Fatalf("expected 0 active wars after expiry")
	}
	hasStart, hasEnd := false, false
	for _, ev := range s2sEvents {
		if ev == "wms_NC_GUILD_ZONE_WAR_START_CMD" {
			hasStart = true
		}
		if ev == "wms_NC_GUILD_ZONE_WAR_END_CMD" {
			hasEnd = true
		}
	}
	if !hasStart || !hasEnd {
		t.Fatalf("expected S2S war start & end events, got %v", s2sEvents)
	}
}
