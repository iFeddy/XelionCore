package world

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/s2s"
)

func TestWorldPromotion_FullFlow_AuthRewardIdempotencyAndLevelUp(t *testing.T) {
	repo := database.NewMemoryCharacterRepository()
	h := NewHandler(repo, nil, nil, "127.0.0.1", 9210)

	// Registrar regla promocional: Lv >= 10 otorga 2 ítems (ItemID 5001 x3 y ItemID 5002 x1)
	h.PromotionManager().RegisterRule(PromotionRule{
		PromoType: 1,
		Step:      1,
		MinLevel:  10,
		ClassMask: 0,
		Rewards: []PromotionRewardItem{
			{ItemID: 5001, ItemLot: 3},
			{ItemID: 5002, ItemLot: 1},
		},
	})

	_ = repo.CreateCharacter(&database.Character{AccountID: 301, Slot: 0, Name: "NonPromo", Level: 15, Job: 1})
	nonPromoChar, _ := repo.GetCharacterByName("NonPromo")

	_ = repo.CreateCharacter(&database.Character{AccountID: 302, Slot: 0, Name: "PromoHero", Level: 15, Job: 1})
	promoChar, _ := repo.GetCharacterByName("PromoHero")
	// Marcar cuenta 302 como usuario promocional en DB (p_Promotion_Set con step 0 de registro)
	if err := repo.SetPromotion(promoChar.ID, 0, 0, 1); err != nil {
		t.Fatalf("SetPromotion failed: %v", err)
	}

	nonConn := newMockWorldConn()
	nonClient, _ := network.NewClient(nonConn, nil)
	nonClient.AccountID = 301
	nonClient.CharacterID = nonPromoChar.ID
	nonClient.CharName = nonPromoChar.Name

	promoConn := newMockWorldConn()
	promoClient, _ := network.NewClient(promoConn, nil)
	promoClient.AccountID = 302
	promoClient.CharacterID = promoChar.ID
	promoClient.CharName = promoChar.Name

	h.mu.Lock()
	h.activeClients[301] = nonClient
	h.activeClients[302] = promoClient
	h.mu.Unlock()

	// 1. Rama negativa: cuenta no promocional -> USER_ACK flag=0 y DB_REWARD_ACK dbErr=2 (sin REWARD_ITEM_CMD)
	h.HandlePacket(nonClient, buildWorldTestPacket(protocol.PROTO_NC_PROMOTION_USER_REQ, nil))
	uAcks := nonConn.findPackets(protocol.PROTO_NC_PROMOTION_USER_ACK)
	if len(uAcks) != 1 || len(uAcks[0]) != 5 || uAcks[0][4] != 0 {
		t.Fatalf("expected non-promo USER_ACK flag=0, got %x", uAcks)
	}
	reqBuf := make([]byte, 11)
	binary.LittleEndian.PutUint32(reqBuf[0:4], 301)
	reqBuf[4] = 0
	binary.LittleEndian.PutUint32(reqBuf[5:9], uint32(nonPromoChar.ID))
	reqBuf[9] = 1
	reqBuf[10] = 15
	h.HandlePacket(nonClient, buildWorldTestPacket(protocol.PROTO_NC_PROMOTION_DB_REWARD_REQ, reqBuf))
	dbAcks := nonConn.findPackets(protocol.PROTO_NC_PROMOTION_DB_REWARD_ACK)
	if len(dbAcks) != 1 || len(dbAcks[0]) != 14 || binary.LittleEndian.Uint16(dbAcks[0][11:13]) != 2 {
		t.Fatalf("expected non-promo DB_REWARD_ACK 14B dbErr=2, got %x", dbAcks)
	}
	if len(nonConn.findPackets(protocol.PROTO_NC_PROMOTION_REWARD_ITEM_CMD)) != 0 {
		t.Fatalf("expected 0 REWARD_ITEM_CMD for non-promo user")
	}

	// 2. Rama positiva: cuenta promocional -> USER_ACK flag=1 + USER_CMD
	h.HandlePacket(promoClient, buildWorldTestPacket(protocol.PROTO_NC_PROMOTION_USER_REQ, nil))
	pAcks := promoConn.findPackets(protocol.PROTO_NC_PROMOTION_USER_ACK)
	if len(pAcks) != 1 || pAcks[0][4] != 1 {
		t.Fatalf("expected promo USER_ACK flag=1, got %x", pAcks)
	}
	if len(promoConn.findPackets(protocol.PROTO_NC_PROMOTION_USER_CMD)) != 1 {
		t.Fatalf("expected PROTO_NC_PROMOTION_USER_CMD sent to promo user")
	}

	// 3. Reclamo de recompensa vía DB_REWARD_REQ -> DB_REWARD_ACK (14 + 2*4 = 22B) + REWARD_ITEM_CMD (1 + 2*4 = 9B)
	reqPromo := make([]byte, 11)
	binary.LittleEndian.PutUint32(reqPromo[0:4], 302)
	reqPromo[4] = 0
	binary.LittleEndian.PutUint32(reqPromo[5:9], uint32(promoChar.ID))
	reqPromo[9] = 1
	reqPromo[10] = 15
	h.HandlePacket(promoClient, buildWorldTestPacket(protocol.PROTO_NC_PROMOTION_DB_REWARD_REQ, reqPromo))
	pDbAcks := promoConn.findPackets(protocol.PROTO_NC_PROMOTION_DB_REWARD_ACK)
	if len(pDbAcks) != 1 || len(pDbAcks[0]) != 22 || binary.LittleEndian.Uint16(pDbAcks[0][11:13]) != 0 || pDbAcks[0][13] != 2 {
		t.Fatalf("expected promo DB_REWARD_ACK 22B (14+2*4) err=0 count=2, got %x", pDbAcks)
	}
	rewCmds := promoConn.findPackets(protocol.PROTO_NC_PROMOTION_REWARD_ITEM_CMD)
	if len(rewCmds) != 1 || len(rewCmds[0]) != 9 || rewCmds[0][0] != 2 || binary.LittleEndian.Uint16(rewCmds[0][1:3]) != 5001 || binary.LittleEndian.Uint16(rewCmds[0][3:5]) != 3 {
		t.Fatalf("expected REWARD_ITEM_CMD 9B (1+2*4) with item 5001 x3, got %x", rewCmds)
	}

	// 4. Idempotencia: repetir el reclamo (o subir de nivel otra vez) NO vuelve a entregar el mismo step
	h.HandleZoneEvent(0, s2s.Event{
		Symbol: "wms_NC_FRIEND_LEVEL_CMD",
		Payload: map[string]interface{}{
			"char_id":   promoChar.ID,
			"char_name": promoChar.Name,
			"class_id":  1,
			"level":     16,
		},
	})
	if len(promoConn.findPackets(protocol.PROTO_NC_PROMOTION_REWARD_ITEM_CMD)) != 1 {
		t.Fatalf("expected idempotent promotion grant (still 1 REWARD_ITEM_CMD), got %d", len(promoConn.findPackets(protocol.PROTO_NC_PROMOTION_REWARD_ITEM_CMD)))
	}
}
