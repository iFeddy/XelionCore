package zone

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
)

func TestSocialDept_FriendPointRewardSHNAndPartyLootShiftAndRaidWMS(t *testing.T) {
	ds := &DataStore{SHNTables: make(map[string]*shn.File)}
	fprRaw, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "FriendPointReward.shn"))
	if err != nil {
		t.Fatalf("failed to read FriendPointReward.shn: %v", err)
	}
	fprFile, err := shn.Parse(fprRaw)
	if err != nil {
		t.Fatalf("failed to parse FriendPointReward.shn: %v", err)
	}
	iiRaw, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "ItemInfo.shn"))
	if err != nil {
		t.Fatalf("failed to read ItemInfo.shn: %v", err)
	}
	iiFile, err := shn.Parse(iiRaw)
	if err != nil {
		t.Fatalf("failed to parse ItemInfo.shn: %v", err)
	}
	ds.SHNTables["FriendPointReward"] = fprFile
	ds.SHNTables["ItemInfo"] = iiFile

	repo := database.NewMemoryCharacterRepository()
	h := NewHandler(repo, nil, nil, nil, nil)
	h.dataStore = ds

	// 1. Verificar sorteo real ponderado desde FriendPointReward.shn (3 cols: InxName, Lot, FPR_Rate)
	itemID, lot, ok := h.rollFriendPointReward()
	if !ok || itemID == 0 || lot == 0 {
		t.Fatalf("expected valid reward rolled from FriendPointReward.shn, got itemID=%d lot=%d ok=%v", itemID, lot, ok)
	}

	// 2. Verificar decodificación de PartyFlags ((lootType << 8) | itemGrade) en resolveDropLooter
	zMap := &ZoneMap{MapID: "Rou", players: make(map[uint16]*ZonePlayer)}
	c1 := &network.Client{CharacterID: 501, CharName: "Leader"}
	c2 := &network.Client{CharacterID: 502, CharName: "Member"}
	p1 := &ZonePlayer{MapObjectID: 1, Client: c1, Char: &database.Character{ID: 501, Name: "Leader", Level: 30, CurHP: 100}, CurrentMap: zMap}
	p2 := &ZonePlayer{MapObjectID: 2, Client: c2, Char: &database.Character{ID: 502, Name: "Member", Level: 30, CurHP: 100}, CurrentMap: zMap}
	zMap.players[1] = p1
	zMap.players[2] = p2
	h.mu.Lock()
	h.players[c1] = p1
	h.players[c2] = p2
	h.mu.Unlock()

	partyNo, err := repo.CreateParty(501, (PartyLootMaster<<8)|2) // flags = 0x0302
	if err != nil {
		t.Fatalf("CreateParty failed: %v", err)
	}
	_ = repo.AddPartyMember(partyNo, 502, 0)

	owner, allCanLoot := h.resolveDropLooter(zMap, 0, 0, 1000, false, 502, p2)
	if allCanLoot || owner != 501 {
		t.Fatalf("expected Master loot (flags=0x0302) to assign owner=501, got owner=%d allCanLoot=%v", owner, allCanLoot)
	}

	// 3. Verificar WMS Raid sync (wms_NC_RAID_ZONE_MAKE_CMD / LOOTING_TYPE / SET_LOOTER) y Raid loot
	h.ApplyIncomingWMS("wms_NC_RAID_ZONE_MAKE_CMD", 0, 1, map[string]interface{}{
		"raid_id":    77,
		"leader_id":  501,
		"member_ids": []int{501, 502},
		"loot_type":  PartyLootMaster,
		"item_grade": 1,
	})
	if p1.RaidID != 77 || p2.RaidID != 77 {
		t.Fatalf("expected RaidID=77 synced to both players via wms_NC_RAID_ZONE_MAKE_CMD, got (%d,%d)", p1.RaidID, p2.RaidID)
	}
	h.ApplyIncomingWMS("wms_NC_RAID_ZONE_SET_LOOTER_CMD", 0, 1, map[string]interface{}{
		"raid_id":   77,
		"looter_id": 502,
	})
	raidOwner, raidFFA := h.resolveDropLooter(zMap, 0, 0, 1000, false, 501, p1)
	if raidFFA || raidOwner != 502 {
		t.Fatalf("expected Raid Master loot with Looter=502 to assign owner=502, got owner=%d ffa=%v", raidOwner, raidFFA)
	}

	// 4. Verificar WMS HolyPromise MY_UP_ZONE + AwardHolyPromiseCenReward
	h.ApplyIncomingWMS("wms_NC_HOLY_PROMISE_MY_UP_ZONE", 0, 1, map[string]interface{}{
		"char_id":    502,
		"up_char_id": 501,
	})
	if p2.HolyPromiseUpCharID != 501 {
		t.Fatalf("expected HolyPromiseUpCharID=501 synced via wms_NC_HOLY_PROMISE_MY_UP_ZONE, got %d", p2.HolyPromiseUpCharID)
	}
	if !h.AwardHolyPromiseCenReward(p2, 5000, 10) {
		t.Fatalf("expected AwardHolyPromiseCenReward to succeed")
	}
	rem, _ := repo.GetHolyPromiseRemainMoney(501)
	if rem != 5000 {
		t.Fatalf("expected master 501 remain money 5000, got %d", rem)
	}
}
