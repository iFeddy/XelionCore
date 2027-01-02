package zone

import (
	"net"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestZoneGTCatalogAndGTICatalog_All14SHNs(t *testing.T) {
	_, ds, _, _, _ := setupFase14Handler(t)
	if ds.GTCatalog == nil {
		t.Fatalf("expected GTCatalog initialized")
	}
	if ds.GTCatalog.WinScore == 0 {
		t.Fatalf("expected GTWinScore.shn loaded")
	}
	if ds.GTCatalog.MasterBuffName(0) == "" {
		t.Fatalf("expected GuildTournamentMasterBuff.shn loaded")
	}
	if len(ds.GTCatalog.LvGaps) == 0 {
		t.Fatalf("expected GuildTournamentLvGap.shn loaded")
	}
	if ks := ds.GTCatalog.KillScore(0, 0, 0, 5); ks == 0 {
		t.Fatalf("expected KillScore > 0 from GuildTournamentScore + LvGap")
	}
	if len(ds.GTCatalog.Skills) == 0 {
		t.Fatalf("expected GuildTournamentSkill.shn loaded")
	}
	if len(ds.GTCatalog.Rewards) == 0 {
		t.Fatalf("expected GuildTournamentReward.shn loaded")
	}

	if ds.GTICatalog == nil {
		t.Fatalf("expected GTICatalog initialized")
	}
	if len(ds.GTICatalog.ServerByID) == 0 {
		t.Fatalf("expected GTIServer.shn loaded")
	}
	if len(ds.GTICatalog.ViewByID) == 0 {
		t.Fatalf("expected GTIView.shn loaded")
	}
	if len(ds.GTICatalog.BreedMobByInx) == 0 {
		t.Fatalf("expected GTIBreedSubject.shn loaded")
	}
	if len(ds.GTICatalog.GetRates) == 0 {
		t.Fatalf("expected GTIGetRate.shn loaded")
	}
	if len(ds.GTICatalog.RateGaps) == 0 {
		t.Fatalf("expected GTIGetRateGap.shn loaded")
	}
	rolled := ds.GTICatalog.RollGTIItem(500, false, func(n int) int { return 0 })
	if rolled == nil {
		t.Fatalf("expected RollGTIItem to select a valid GTIServerDef")
	}
}

func TestZoneGuildWarS2SAndObserverSubLayer(t *testing.T) {
	repo := database.NewMemoryCharacterRepositoryWithFile("")
	h := NewHandler(repo, nil, nil, nil, nil)
	c1 := &database.Character{ID: 1, AccountID: 1, Name: "FighterA", Level: 80, Job: 1}
	_ = repo.CreateCharacter(c1)
	c2 := &database.Character{ID: 2, AccountID: 2, Name: "FighterB", Level: 80, Job: 1}
	_ = repo.CreateCharacter(c2)

	c1Conn, s1Conn := net.Pipe()
	defer c1Conn.Close()
	defer s1Conn.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := s1Conn.Read(buf); err != nil {
				return
			}
		}
	}()
	cli1, _ := network.NewClient(c1Conn, nil)
	cli1.CharacterID = c1.ID
	cli2 := &network.Client{CharacterID: c2.ID}
	p1 := &ZonePlayer{Char: c1, GuildID: 10, Client: cli1}
	p2 := &ZonePlayer{Char: c2, GuildID: 20, Client: cli2}
	h.mu.Lock()
	h.players[p1.Client] = p1
	h.players[p2.Client] = p2
	h.mu.Unlock()

	// S2S War Start sets GuildWarEnemyGuildID for both guilds
	h.DispatchWMS("wms_NC_GUILD_ZONE_WAR_START_CMD", map[string]interface{}{
		"guild_a": 10,
		"guild_b": 20,
	})
	if p1.GuildWarEnemyGuildID != 20 || p2.GuildWarEnemyGuildID != 10 {
		t.Fatalf("expected GuildWarEnemyGuildID synced (20/10), got (%d/%d)", p1.GuildWarEnemyGuildID, p2.GuildWarEnemyGuildID)
	}

	// S2S War End clears GuildWarEnemyGuildID
	h.DispatchWMS("wms_NC_GUILD_ZONE_WAR_END_CMD", map[string]interface{}{
		"guild_a": 10,
		"guild_b": 20,
	})
	if p1.GuildWarEnemyGuildID != 0 || p2.GuildWarEnemyGuildID != 0 {
		t.Fatalf("expected GuildWarEnemyGuildID cleared, got (%d/%d)", p1.GuildWarEnemyGuildID, p2.GuildWarEnemyGuildID)
	}

	// Observer Enter sets SubLayerObserver
	pkt := &protocol.Packet{Reader: protocol.NewPacketReader([]byte{1})}
	h.handleGuildTournamentObserverEnterReq(p1.Client, pkt)
	if !p1.GTObserving || p1.SubLayer != SubLayerObserver {
		t.Fatalf("expected observer SubLayerObserver, got observing=%v sublayer=%v", p1.GTObserving, p1.SubLayer)
	}
}
