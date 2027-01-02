package world

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func newTestSocialClient(t *testing.T, charID int, charName, username string) *network.Client {
	t.Helper()
	sConn, cConn := net.Pipe()
	go func() { _, _ = io.Copy(io.Discard, cConn) }()
	t.Cleanup(func() {
		_ = sConn.Close()
		_ = cConn.Close()
	})
	c, _ := network.NewClient(sConn, nil)
	c.CharacterID = charID
	c.CharName = charName
	c.Username = username
	return c
}

func TestSocialDept_RaidConvertSlotMoveAndCharName(t *testing.T) {
	repo := database.NewMemoryCharacterRepository()
	pm := NewPartyManager(repo)
	rm := NewRaidManager(repo, pm)

	var wmsEvents []string
	rm.SetWMSEmitter(func(sym string, payload map[string]interface{}) {
		wmsEvents = append(wmsEvents, sym)
	})

	c1 := newTestSocialClient(t, 101, "HeroOne", "acc_one")
	c2 := newTestSocialClient(t, 102, "HeroTwo", "acc_two")
	c3 := newTestSocialClient(t, 103, "HeroThree", "acc_three")

	pm.RegisterOnline(c1, 101, "HeroOne", 1, 50)
	pm.RegisterOnline(c2, 102, "HeroTwo", 6, 48)
	pm.RegisterOnline(c3, 103, "HeroThree", 11, 45)

	// Crear Party con c1 y c2
	pm.InviteMember(c1, "HeroTwo")
	pm.AcceptInvite(c2)
	pm.SetLooting(c1, 1, 2) // Sequential, grade 2

	// Convertir Party -> Raid
	rm.HandleMake(c1)

	raidID, ok := rm.charToRaid[101]
	if !ok {
		t.Fatalf("expected leader 101 in raid")
	}
	raid := rm.raids[raidID]
	if raid.LeaderName != "HeroOne" {
		t.Fatalf("expected LeaderName='HeroOne' (CharName), got %q", raid.LeaderName)
	}
	if len(raid.Members) != 2 {
		t.Fatalf("expected 2 members migrated from Party to Raid, got %d", len(raid.Members))
	}
	if raid.LootingType != 1 || raid.ItemGrade != 2 {
		t.Fatalf("expected raid loot config (1,2) inherited from Party, got (%d,%d)", raid.LootingType, raid.ItemGrade)
	}
	if _, stillInParty := pm.charToParty[101]; stillInParty {
		t.Fatalf("expected old party cleaned up after conversion to Raid")
	}

	// Invitar c3 -> slot (0,2), sacar c2 -> slot (0,1) libre, mover c3 a (0,1)
	rm.HandleInvitation(c1, "HeroThree")
	rm.HandleInvitationAnswer(c3, 1, "HeroOne")
	if raid.Members[103].PartyIndex != 0 || raid.Members[103].SlotIndex != 2 {
		t.Fatalf("expected HeroThree at (0,2), got (%d,%d)", raid.Members[103].PartyIndex, raid.Members[103].SlotIndex)
	}
	rm.HandleLeave(c2)
	rm.HandleSlotMove(c1, 2, 1, "HeroThree", "")
	if raid.Members[103].PartyIndex != 0 || raid.Members[103].SlotIndex != 1 {
		t.Fatalf("expected HeroThree moved to (0,1), got (%d,%d)", raid.Members[103].PartyIndex, raid.Members[103].SlotIndex)
	}

	// Re-invitar c2 -> debe tomar el primer slot libre (0,2) sin colisionar con (0,1)
	rm.HandleInvitation(c1, "HeroTwo")
	rm.HandleInvitationAnswer(c2, 1, "HeroOne")
	if raid.Members[102].PartyIndex != 0 || raid.Members[102].SlotIndex != 2 {
		t.Fatalf("expected HeroTwo in first free slot (0,2), got (%d,%d)", raid.Members[102].PartyIndex, raid.Members[102].SlotIndex)
	}

	if len(wmsEvents) == 0 || wmsEvents[0] != "wms_NC_RAID_ZONE_MAKE_CMD" {
		t.Fatalf("expected wms_NC_RAID_ZONE_MAKE_CMD emitted, got %v", wmsEvents)
	}
}

func TestSocialDept_FriendExtraSlotsAndFilter(t *testing.T) {
	repo := database.NewMemoryCharacterRepository()
	pm := NewPartyManager(repo)
	fm := NewFriendManager(repo, pm)

	if got := fm.MaxFriendSlots(201); got != 50 {
		t.Fatalf("expected base 50 friend slots, got %d", got)
	}
	fm.SetExtraFriendSlots(201, 20)
	if got := fm.MaxFriendSlots(201); got != 70 {
		t.Fatalf("expected 70 friend slots with AddFriend_List=+20, got %d", got)
	}

	// Verificar límite real en AddFriendWithMax
	for i := 1; i <= 52; i++ {
		if err := repo.AddFriendWithMax(201, 1000+i, fm.MaxFriendSlots(201)); err != nil {
			t.Fatalf("unexpected error adding friend #%d within limit 70: %v", i, err)
		}
	}
	// Sin extra slots, el límite 50 debe rechazar el #51
	for i := 1; i <= 50; i++ {
		if err := repo.AddFriendWithMax(202, 2000+i, fm.MaxFriendSlots(202)); err != nil {
			t.Fatalf("unexpected error adding friend #%d: %v", i, err)
		}
	}
	if err := repo.AddFriendWithMax(202, 2051, fm.MaxFriendSlots(202)); err == nil {
		t.Fatalf("expected error exceeding 50 friend slots")
	}
}

func TestSocialDept_HolyPromiseRewardSHNAndValidations(t *testing.T) {
	repo := database.NewMemoryCharacterRepository()
	hpm := NewHolyPromiseManager(repo)

	hpSHNPath := filepath.Join("..", "..", "..", "data", "HolyPromiseReward.shn")
	hpRaw, err := os.ReadFile(hpSHNPath)
	if err != nil {
		t.Fatalf("failed to read HolyPromiseReward.shn: %v", err)
	}
	hpFile, err := shn.Parse(hpRaw)
	if err != nil {
		t.Fatalf("failed to parse HolyPromiseReward.shn: %v", err)
	}
	iiSHNPath := filepath.Join("..", "..", "..", "data", "ItemInfo.shn")
	iiRaw, err := os.ReadFile(iiSHNPath)
	if err != nil {
		t.Fatalf("failed to read ItemInfo.shn: %v", err)
	}
	iiFile, err := shn.Parse(iiRaw)
	if err != nil {
		t.Fatalf("failed to parse ItemInfo.shn: %v", err)
	}

	loaded := hpm.LoadRewardSHN(hpFile, iiFile)
	if loaded == 0 {
		t.Fatalf("expected >0 HolyPromiseReward rows loaded")
	}
	rewardsLv10 := hpm.LookupRewards(10, 1)
	if len(rewardsLv10) == 0 {
		t.Fatalf("expected HolyPromiseReward entries for level 10 class 1")
	}
	if itemID := hpm.ResolveRewardItemID(rewardsLv10[0].ItemIndex); itemID == 0 {
		t.Fatalf("expected non-zero ItemID for %q", rewardsLv10[0].ItemIndex)
	}

	// Crear personajes para validar nivel, ciclo y cooldown
	if err := repo.CreateCharacter(&database.Character{ID: 301, AccountID: 50, Slot: 3, Name: "HPMasterAudit", Job: 1, Level: 50}); err != nil {
		t.Fatalf("CreateCharacter HPMasterAudit failed: %v", err)
	}
	if err := repo.CreateCharacter(&database.Character{ID: 302, AccountID: 51, Slot: 4, Name: "HPPupilAudit", Job: 1, Level: 10}); err != nil {
		t.Fatalf("CreateCharacter HPPupilAudit failed: %v", err)
	}
	mChar, err := repo.GetCharacterByName("HPMasterAudit")
	if err != nil || mChar == nil {
		t.Fatalf("GetCharacterByName HPMasterAudit failed: %v", err)
	}
	pChar, err := repo.GetCharacterByName("HPPupilAudit")
	if err != nil || pChar == nil {
		t.Fatalf("GetCharacterByName HPPupilAudit failed: %v", err)
	}
	mChar.Level = 50
	pChar.Level = 10

	mc := newTestSocialClient(t, mChar.ID, "HPMasterAudit", "acc_master")
	pc := newTestSocialClient(t, pChar.ID, "HPPupilAudit", "acc_pupil")

	var wmsSyms []string
	hpm.SetWMSEmitter(func(sym string, payload map[string]interface{}) {
		wmsSyms = append(wmsSyms, sym)
	})

	hpm.HandleSetUpReq(mc, "HPPupilAudit", "HPMasterAudit", pc, pChar.ID)
	hpm.HandleSetUpConfirmAck(pc, "HPPupilAudit", "HPMasterAudit", 1, mc)

	hp, _ := repo.GetHolyPromise(pChar.ID)
	if hp == nil || hp.UpCharNo != mChar.ID {
		t.Fatalf("expected HPPupilAudit linked to HPMasterAudit (%d), got %+v", mChar.ID, hp)
	}
	if len(wmsSyms) == 0 || wmsSyms[0] != "wms_NC_HOLY_PROMISE_MY_UP_ZONE" {
		t.Fatalf("expected wms_NC_HOLY_PROMISE_MY_UP_ZONE emitted, got %v", wmsSyms)
	}

	// Nivel-up del aprendiz debe devolver recompensas de HolyPromiseReward.shn
	granted := hpm.OnMemberLevelUp(pChar.ID, "HPPupilAudit", 1, 10, nil)
	if len(granted) == 0 {
		t.Fatalf("expected HolyPromiseReward granted on level 10")
	}

	// Disolución por el aprendiz aplica cooldown de 24h
	hpm.HandleDelUpReq(pc, mc)
	hpAfter, _ := repo.GetHolyPromise(pChar.ID)
	if hpAfter == nil || hpAfter.RejoinableDate.Before(time.Now().Add(23*time.Hour)) {
		t.Fatalf("expected 24h rejoin cooldown set after HandleDelUpReq, got %+v", hpAfter)
	}
	_ = protocol.PROTO_NC_HOLY_PROMISE_LIST_CMD
}
