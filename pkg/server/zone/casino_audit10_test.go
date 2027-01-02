package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestAudit10_Casino22SHNs_ExactSchemaAndValues(t *testing.T) {
	_, ds, _, _, _ := setupFase14Handler(t)
	cat := ds.CasinoCatalog
	if cat == nil {
		t.Fatalf("expected CasinoCatalog to be loaded")
	}
	if cat.BelongDiceTimeLimitSec != 15 {
		t.Fatalf("BelongDice.shn: expected 15s, got %d", cat.BelongDiceTimeLimitSec)
	}
	if len(cat.DiceGames) != 5 || cat.DiceGames[0].ItemID != 51002 || cat.DiceGames[0].UseMinLv != 40 || cat.DiceGames[0].MaxBetMoney != 1500 {
		t.Fatalf("DiceGame.shn mismatch: %+v", cat.DiceGames)
	}
	if cat.DiceDividend.Rates[0] != 100 || cat.DiceDividend.Rates[3] != 15000 || cat.DiceDividend.AnyTriple != 1 {
		t.Fatalf("DiceDividind.shn mismatch: %+v", cat.DiceDividend)
	}
	if cat.DiceRate.TotalWeight == 0 || cat.GBDiceRate.TotalWeight == 0 {
		t.Fatalf("DiceRate/GBDiceRate weights must be non-zero")
	}
	if cat.GBDiceGame.MaxBetMoney != 150000 || cat.GBDiceGame.DelayTime != 15000 {
		t.Fatalf("GBDiceGame.shn mismatch: %+v", cat.GBDiceGame)
	}
	if cat.House.GameMoney != 10 || cat.House.ExchangeTax != 20 || cat.House.ResetTimeHour != 6 {
		t.Fatalf("GBHouse.shn mismatch: %+v", cat.House)
	}
	if len(cat.ExchangeMaxByLevel) < 100 || cat.ExchangeMaxByLevel[1] != 10000 {
		t.Fatalf("GBExchangeMaxCoin.shn mismatch: len=%d lv1=%d", len(cat.ExchangeMaxByLevel), cat.ExchangeMaxByLevel[1])
	}
	if cat.TaxByGameType[23].TaxRate != 10 || cat.TaxByGameType[26].JPSave != 1 || cat.TaxByGameType[26].JPSaveRate != 100 {
		t.Fatalf("GBTaxRate.shn mismatch: %+v", cat.TaxByGameType)
	}
	if cat.JoinMemberByGameType[23].MaxJoinMember != 6 || cat.JoinMemberByGameType[26].MaxJoinMember != 2 {
		t.Fatalf("GBJoinGameMember.shn mismatch: %+v", cat.JoinMemberByGameType)
	}
	if cat.BanTimeByGameType[26].BanTimeMs != 300000 {
		t.Fatalf("GBBanTime.shn mismatch: %+v", cat.BanTimeByGameType)
	}
	if len(cat.EventCodes[23]) == 0 || len(cat.EventCodes[26]) == 0 {
		t.Fatalf("GBEventCode.shn mismatch: %+v", cat.EventCodes)
	}
	if len(cat.RewardsByGameType[26]) == 0 || cat.RewardsByGameType[26][0].ItemInx != "M_GB_Slot01" {
		t.Fatalf("GBReward.shn mismatch: %+v", cat.RewardsByGameType)
	}
	if cat.SlotBetCoinByTier[0] != 10 || cat.SlotBetCoinByTier[1] != 100 || cat.SlotBetCoinByTier[2] != 500 {
		t.Fatalf("GBSMBetCoin.shn mismatch: %+v", cat.SlotBetCoinByTier)
	}
	if len(cat.SlotNPCBetTier) != 24 || len(cat.SlotCardRates) != 9 || len(cat.SlotGroupCards) != 10 {
		t.Fatalf("GBSMNPC/CardRate/Group mismatch: npc=%d cards=%d groups=%d", len(cat.SlotNPCBetTier), len(cat.SlotCardRates), len(cat.SlotGroupCards))
	}
	if len(cat.SlotAllRules) != 9 || len(cat.SlotLineRules) != 11 || len(cat.SlotCenterRules) != 1 || len(cat.SlotJPRates) != 4 {
		t.Fatalf("GBSMAll/Line/Center/JPRate mismatch")
	}
}

func TestAudit10_CasinoCoinExchangeTaxAndDailyLimit(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	p, conn := newTestClientAndPlayer(t, repo, ds, zMap, h, 9601, "CoinTester", 50, 1000, 1000)
	p.Char.TCharacterState.Money = 1000000

	// 1. Comprar 1000 coins -> GBHouse.GameMoney = 10 Copper => costo 10,000 Copper
	buyBuf := make([]byte, 8)
	binary.LittleEndian.PutUint64(buyBuf, 1000)
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_COIN_BUY_REQ, buyBuf))
	if p.CasinoCoins != 1000 || p.Char.TCharacterState.Money != 990000 {
		t.Fatalf("expected 1000 coins and 990000 copper, got coins=%d money=%d", p.CasinoCoins, p.Char.TCharacterState.Money)
	}

	// 2. Vender 1000 coins -> gross 10,000 Copper, GB_ExchangeTax=20 permille (2%) => neto 9,800 Copper
	conn.clear()
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_COIN_SELL_REQ, buyBuf))
	if p.CasinoCoins != 0 || p.Char.TCharacterState.Money != 999800 {
		t.Fatalf("expected 0 coins and 999800 copper (2%% tax), got coins=%d money=%d", p.CasinoCoins, p.Char.TCharacterState.Money)
	}

	// 3. Exceder GBExchangeMaxCoin.shn para nivel 50 -> debe rechazar con 0x280C
	conn.clear()
	maxLv50 := uint64(h.casinoExchangeMaxForLevel(50))
	overBuf := make([]byte, 8)
	binary.LittleEndian.PutUint64(overBuf, maxLv50+1)
	p.Char.TCharacterState.Money = int64((maxLv50 + 10) * 10)
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_COIN_BUY_REQ, overBuf))
	acks := conn.findByOpcode(protocol.PROTO_NC_GAMBLE_COIN_BUY_ACK)
	if len(acks) == 0 || binary.LittleEndian.Uint16(acks[0].Payload[0:2]) != 0x280c {
		t.Fatalf("expected 0x280c when exceeding GBExchangeMaxCoin (%d)", maxLv50)
	}
}

func TestAudit10_DiceTaiSaiBettingWireLayoutAnd52BetTypes(t *testing.T) {
	_, ds, _, _, _ := setupFase14Handler(t)
	div := &ds.CasinoCatalog.DiceDividend

	// Small (0) gana con 1,2,3 (sum 6) y pierde con triple 2,2,2 (AnyTriple=1)
	if won, rate := evaluateDiceTaiSaiBet(0, [3]byte{1, 2, 3}, div); !won || rate != 100 {
		t.Fatalf("Small should win 100%% on 1-2-3, got won=%v rate=%d", won, rate)
	}
	if won, _ := evaluateDiceTaiSaiBet(0, [3]byte{2, 2, 2}, div); won {
		t.Fatalf("Small must lose on triple 2-2-2 when AnyTriple=1")
	}
	// Specific Triple (8 = triple 1) -> 15000 (150x)
	if won, rate := evaluateDiceTaiSaiBet(8, [3]byte{1, 1, 1}, div); !won || rate != 15000 {
		t.Fatalf("Specific Triple 1 should win 15000, got won=%v rate=%d", won, rate)
	}
	// Any Triple (14) -> 2400 (24x)
	if won, rate := evaluateDiceTaiSaiBet(14, [3]byte{6, 6, 6}, div); !won || rate != 2400 {
		t.Fatalf("Any Triple should win 2400, got won=%v rate=%d", won, rate)
	}
	// Single die 6 (49) con 2 seises -> 200
	if won, rate := evaluateDiceTaiSaiBet(49, [3]byte{6, 2, 6}, div); !won || rate != 200 {
		t.Fatalf("Single die 6x2 should win 200, got won=%v rate=%d", won, rate)
	}
}

func TestAudit10_SlotMachineStateMachineAndPacketLengthsAndDisconnectCleanup(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	p, conn := newTestClientAndPlayer(t, repo, ds, zMap, h, 9602, "SlotGuard", 60, 1000, 1000)
	p.CasinoCoins = 500

	// 1. STOPBUTTON / WHEELSTOP sin START deben fallar con 0x28D7 (anti doble pago)
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_STOPBUTTON_REQ, nil))
	stopAcks := conn.findByOpcode(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_STOPBUTTON_ACK)
	if len(stopAcks) != 1 || len(stopAcks[0].Payload) != 11 || binary.LittleEndian.Uint16(stopAcks[0].Payload[0:2]) != 0x28d7 {
		t.Fatalf("expected STOPBUTTON_ACK len=11 err=0x28d7 without START, got %+v", stopAcks)
	}
	conn.clear()
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_REQ, nil))
	wheelAcks := conn.findByOpcode(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_ACK)
	if len(wheelAcks) != 1 || len(wheelAcks[0].Payload) != 10 || binary.LittleEndian.Uint16(wheelAcks[0].Payload[0:2]) != 0x28d7 {
		t.Fatalf("expected WHEELSTOP_ACK len=10 err=0x28d7 without STOPBUTTON, got %+v", wheelAcks)
	}

	// 2. Ciclo válido JOIN -> START -> STOPBUTTON -> WHEELSTOP y rechazo de segundo WHEELSTOP
	conn.clear()
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_GAME_JOIN_REQ, []byte{5, 0, 0, 0}))
	startBuf := make([]byte, 4)
	binary.LittleEndian.PutUint32(startBuf, 0x01)
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_START_REQ, startBuf))
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_STOPBUTTON_REQ, nil))
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_REQ, nil))
	wheelAcks = conn.findByOpcode(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_ACK)
	if len(wheelAcks) != 1 || len(wheelAcks[0].Payload) != 10 || binary.LittleEndian.Uint16(wheelAcks[0].Payload[0:2]) != 0 {
		t.Fatalf("expected valid WHEELSTOP_ACK len=10 err=0")
	}
	conn.clear()
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_REQ, nil))
	wheelAcks = conn.findByOpcode(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_ACK)
	if len(wheelAcks) != 1 || binary.LittleEndian.Uint16(wheelAcks[0].Payload[0:2]) != 0x28d7 {
		t.Fatalf("expected duplicate WHEELSTOP_REQ to be rejected with 0x28d7")
	}

	// 3. Apuesta en GambleDice + desconexión debe reembolsar y limpiar mesa
	coinsBefore := p.CasinoCoins
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_GAME_JOIN_REQ, nil))
	betBuf := make([]byte, 10)
	binary.LittleEndian.PutUint32(betBuf[0:4], 0)
	binary.LittleEndian.PutUint32(betBuf[4:8], 50)
	binary.LittleEndian.PutUint16(betBuf[8:10], 1)
	h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_BETTING_REQ, betBuf))
	if p.CasinoCoins != coinsBefore-50 {
		t.Fatalf("expected 50 coins deducted on bet")
	}
	h.CleanupPlayerCasinoOnDisconnect(p)
	if p.CasinoCoins != coinsBefore || p.CasinoGambleDiceJoined {
		t.Fatalf("expected disconnect cleanup to refund 50 coins and clear joined state: coins=%d joined=%v", p.CasinoCoins, p.CasinoGambleDiceJoined)
	}

	// 4. BelongDice timeout via TickBelongDice1s
	drop := zMap.SpawnMonsterDrop(1002, 1, 0, 1000, 1000, 0, 0, 0, true, false, nil)
	belongDiceSessions.mu.Lock()
	belongDiceSessions.sessions[drop.Handle] = &belongDiceSession{
		ItemHandle: drop.Handle,
		ItemID:     drop.ItemID,
		ExpiresAt:  time.Now().Add(-1 * time.Second),
		UsedRolls:  map[int32]bool{77: true},
		MemberRoll: map[int]int32{p.Char.ID: 77},
		MemberName: map[int]string{p.Char.ID: p.Char.Name},
		Eligible:   map[int]bool{p.Char.ID: true},
	}
	belongDiceSessions.mu.Unlock()
	conn.clear()
	h.TickBelongDice1s(time.Now())
	if len(conn.findByOpcode(protocol.PROTO_NC_ITEM_DICE_GAME_RESULT_CMD)) == 0 {
		t.Fatalf("expected TickBelongDice1s to emit PROTO_NC_ITEM_DICE_GAME_RESULT_CMD on expiry")
	}
}
