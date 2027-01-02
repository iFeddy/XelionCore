package zone

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

const (
	gambleGameTypeDiceTaisai   uint32 = 23
	gambleGameTypeSlotMachine  uint32 = 26
	slotMachineStateIdle       uint8  = 0
	slotMachineStateSpinning   uint8  = 1
	slotMachineStateWheelReady uint8  = 2
)

// twoDiceCombos enumera las 15 combinaciones de 2 dados (BetTypes 29..43).
var twoDiceCombos = [15][2]byte{
	{1, 2}, {1, 3}, {1, 4}, {1, 5}, {1, 6},
	{2, 3}, {2, 4}, {2, 5}, {2, 6},
	{3, 4}, {3, 5}, {3, 6},
	{4, 5}, {4, 6},
	{5, 6},
}

// slotMachinePaylines define las 8 líneas clásicas de 3x3 (3 horizontales, 3 verticales, 2 diagonales).
var slotMachinePaylines = [8][3]int{
	{0, 1, 2}, // Línea 0: fila superior
	{3, 4, 5}, // Línea 1: fila central
	{6, 7, 8}, // Línea 2: fila inferior
	{0, 3, 6}, // Línea 3: col izquierda
	{1, 4, 7}, // Línea 4: col central
	{2, 5, 8}, // Línea 5: col derecha
	{0, 4, 8}, // Línea 6: diagonal principal
	{2, 4, 6}, // Línea 7: diagonal secundaria
}

type diceTaisaiBet struct {
	CharNo   int
	Handle   uint16
	BetIndex uint16
	BetType  uint32
	Amount   uint32
}

type diceTaisaiTable struct {
	mu           sync.Mutex
	Players      map[uint16]*ZonePlayer
	Bets         map[uint32]diceTaisaiBet // (charNo<<16)|betIdx
	CurrWins     map[int]uint32           // charNo -> wins en sesión actual
	CurrNames    map[int]string           // charNo -> nombre
	DiceHistory  [21]byte
	ModeType     uint32
	GameStatus   uint32
	MaxBet       uint64
	TaxRate      uint16
	MasterRate   uint16
	UseMinLv     uint16
	CastTime     uint16
	DelayTime    uint16
	RoundStartAt time.Time
	ActiveItemID uint16
}

func newDiceTaisaiTable(maxBet uint64, taxRate uint16) *diceTaisaiTable {
	return &diceTaisaiTable{
		Players:   make(map[uint16]*ZonePlayer),
		Bets:      make(map[uint32]diceTaisaiBet),
		CurrWins:  make(map[int]uint32),
		CurrNames: make(map[int]string),
		MaxBet:    maxBet,
		TaxRate:   taxRate,
		CastTime:  30000,
		DelayTime: 15000,
	}
}

// Mesas separadas: Dept 43 (MiniHouse Dice en Cen) y Dept 47 (Casino House Dice en Coins).
var (
	miniHouseDiceTable = newDiceTaisaiTable(1500, 15)
	gambleDiceTable    = newDiceTaisaiTable(150000, 10)
)

// slotMachineSeats rastrea ocupación por NPC de máquina tragamonedas (GBJoinGameMember GameType 26).
var slotMachineSeats = struct {
	mu    sync.Mutex
	seats map[uint16]map[uint8]uint16 // npcHandle -> seatIdx -> playerHandle
}{
	seats: make(map[uint16]map[uint8]uint16),
}

// slotMachineSpinCounter cuenta giros globales para evaluar GBSMJPRate.shn (MinCount..MaxCount).
var slotMachineSpinCounter uint64

func (t *diceTaisaiTable) broadcast(pkt *protocol.PacketWriter) {
	t.mu.Lock()
	cls := make([]*network.Client, 0, len(t.Players))
	for _, p := range t.Players {
		if p != nil && p.Client != nil {
			cls = append(cls, p.Client)
		}
	}
	t.mu.Unlock()
	for _, c := range cls {
		_ = c.SendPacket(pkt)
	}
}

// belongDiceSession rastrea las tiradas únicas por drop en PartyDice (BelongDice.shn: DiceTimeLimit = 15s).
type belongDiceSession struct {
	ItemHandle uint16
	ItemID     uint16
	MapID      string
	ExpiresAt  time.Time
	UsedRolls  map[int32]bool
	MemberRoll map[int]int32
	MemberName map[int]string
	Eligible   map[int]bool
}

var belongDiceSessions = struct {
	mu       sync.Mutex
	sessions map[uint16]*belongDiceSession
}{
	sessions: make(map[uint16]*belongDiceSession),
}

// ============================================================================
// Helpers de protocolo y cálculos SHN (100% fieles a re/XelZone.exe)
// ============================================================================

// readDiceTaiSaiBetting decodifica DiceTaiSaiBetting (8B) según so_mh_DiceTaiSai_CanBetting (0x005130C8..0x005130E6):
// offset +0x00 = uint32 nBettingType (0..51), offset +0x04 = uint32 nBettingMoney/Coin.
func readDiceTaiSaiBetting(r *protocol.PacketReader) (betType uint32, amount uint32, ok bool) {
	if r.Remaining() < 8 {
		return 0, 0, false
	}
	bt, err1 := r.ReadUint32()
	amt, err2 := r.ReadUint32()
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return bt, amt, true
}

// writeDiceTaiSaiBetting serializa DiceTaiSaiBetting (8B): uint32 betType + uint32 amount.
func writeDiceTaiSaiBetting(w *protocol.PacketWriter, betType, amount uint32) {
	w.WriteUint32(betType)
	w.WriteUint32(amount)
}

// rollWeightedThreeDice sortea 3 dados (1..6) usando los 216 pesos de DiceRate.shn / GBDiceRate.shn.
func rollWeightedThreeDice(tbl *DiceRateTable) [3]byte {
	if tbl == nil || tbl.TotalWeight == 0 {
		return [3]byte{
			byte(rand.Intn(6) + 1),
			byte(rand.Intn(6) + 1),
			byte(rand.Intn(6) + 1),
		}
	}
	target := uint32(rand.Int63n(int64(tbl.TotalWeight)))
	var acc uint32
	idx := 215
	for i := 0; i < 216; i++ {
		acc += tbl.Weights[i]
		if target < acc {
			idx = i
			break
		}
	}
	d1 := byte(idx/36) + 1
	d2 := byte((idx%36)/6) + 1
	d3 := byte(idx%6) + 1
	return [3]byte{d1, d2, d3}
}

// evaluateDiceTaiSaiBet evalúa los 52 tipos oficiales de apuesta (0..51) contra DiceDividind / GBDiceDividind.
// Retorna (ganó, rateCentésimas) donde rate=100 equivale a 1x ganancia neta (pago bruto = stake + stake*rate/100).
func evaluateDiceTaiSaiBet(betType uint32, d [3]byte, div *DiceDividendDef) (bool, uint16) {
	sum := int(d[0]) + int(d[1]) + int(d[2])
	isTriple := d[0] == d[1] && d[1] == d[2]
	anyTripleBlocksSmallBig := div == nil || div.AnyTriple != 0

	rateAt := func(idx int, fallback uint16) uint16 {
		if div != nil && idx >= 0 && idx < len(div.Rates) && div.Rates[idx] > 0 {
			return div.Rates[idx]
		}
		return fallback
	}

	switch {
	case betType == 0: // Small (4..10)
		if sum >= 4 && sum <= 10 && (!isTriple || !anyTripleBlocksSmallBig) {
			return true, rateAt(0, 100)
		}
	case betType == 1: // Big (11..17)
		if sum >= 11 && sum <= 17 && (!isTriple || !anyTripleBlocksSmallBig) {
			return true, rateAt(1, 100)
		}
	case betType >= 2 && betType <= 7: // Specific Double (1..6)
		face := byte(betType - 1)
		cnt := 0
		for _, v := range d {
			if v == face {
				cnt++
			}
		}
		if cnt >= 2 {
			return true, rateAt(2, 800)
		}
	case betType >= 8 && betType <= 13: // Specific Triple (1..6)
		face := byte(betType - 7)
		if isTriple && d[0] == face {
			return true, rateAt(3, 15000)
		}
	case betType == 14: // Any Triple
		if isTriple {
			return true, rateAt(4, 2400)
		}
	case betType >= 15 && betType <= 28: // Sum 4..17
		targetSum := int(betType - 11) // 15->4 .. 28->17
		if sum == targetSum {
			dist := targetSum - 4
			if dist > 6 {
				dist = 17 - targetSum
			}
			// dist 0..6 -> Rates[5..11]
			fallbacks := [7]uint16{5000, 3000, 1800, 1200, 800, 600, 500}
			return true, rateAt(5+dist, fallbacks[dist])
		}
	case betType >= 29 && betType <= 43: // Two-dice combination (15 pares)
		pair := twoDiceCombos[betType-29]
		hasA, hasB := false, false
		for _, v := range d {
			if v == pair[0] {
				hasA = true
			}
			if v == pair[1] {
				hasB = true
			}
		}
		if hasA && hasB {
			return true, rateAt(11, 500)
		}
	case betType >= 44 && betType <= 49: // Single die (1..6)
		face := byte(betType - 43)
		cnt := 0
		for _, v := range d {
			if v == face {
				cnt++
			}
		}
		switch cnt {
		case 1:
			return true, rateAt(12, 100)
		case 2:
			return true, rateAt(13, 200)
		case 3:
			return true, rateAt(14, 300)
		}
	case betType == 50: // Odd
		if sum%2 == 1 && (!isTriple || !anyTripleBlocksSmallBig) {
			return true, rateAt(0, 100)
		}
	case betType == 51: // Even
		if sum%2 == 0 && (!isTriple || !anyTripleBlocksSmallBig) {
			return true, rateAt(1, 100)
		}
	}
	return false, 0
}

// casinoResetCutoff devuelve el instante del último reset diario según GBHouse.shn (ResetTimeHour/Min/Sec).
func (h *Handler) casinoResetCutoff(now time.Time) time.Time {
	hour, min, sec := 6, 0, 0
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
		hour = int(h.dataStore.CasinoCatalog.House.ResetTimeHour)
		min = int(h.dataStore.CasinoCatalog.House.ResetTimeMin)
		sec = int(h.dataStore.CasinoCatalog.House.ResetTimeSec)
	}
	cutoff := time.Date(now.Year(), now.Month(), now.Day(), hour, min, sec, 0, now.Location())
	if now.Before(cutoff) {
		cutoff = cutoff.Add(-24 * time.Hour)
	}
	return cutoff
}

// casinoExchangeMaxForLevel consulta GBExchangeMaxCoin.shn por nivel del personaje.
func (h *Handler) casinoExchangeMaxForLevel(level int) uint32 {
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil && len(h.dataStore.CasinoCatalog.ExchangeMaxByLevel) > 0 {
		lv := uint8(level)
		if level < 1 {
			lv = 1
		}
		if level > 255 {
			lv = 255
		}
		if v, ok := h.dataStore.CasinoCatalog.ExchangeMaxByLevel[lv]; ok && v > 0 {
			return v
		}
		// Fallback al nivel máximo configurado si el nivel del jugador excede la tabla
		var maxLv uint8
		var maxVal uint32
		for k, v := range h.dataStore.CasinoCatalog.ExchangeMaxByLevel {
			if k >= maxLv {
				maxLv = k
				maxVal = v
			}
		}
		if maxVal > 0 {
			return maxVal
		}
	}
	return 10000
}

// casinoGameMoneyRate retorna Copper por 1 CasinoCoin desde GBHouse.shn (GB_GameMoney).
func (h *Handler) casinoGameMoneyRate() uint64 {
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil && h.dataStore.CasinoCatalog.House.GameMoney > 0 {
		return uint64(h.dataStore.CasinoCatalog.House.GameMoney)
	}
	return 10
}

// casinoExchangeTaxPermille retorna GB_ExchangeTax (en milésimas) desde GBHouse.shn.
func (h *Handler) casinoExchangeTaxPermille() uint64 {
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
		tax := uint64(h.dataStore.CasinoCatalog.House.ExchangeTax)
		if tax <= 1000 {
			return tax
		}
	}
	return 20
}

// casinoJoinLimits retorna (minMembers, maxMembers) desde GBJoinGameMember.shn.
func (h *Handler) casinoJoinLimits(gameType uint32) (uint8, uint8) {
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
		if def, ok := h.dataStore.CasinoCatalog.JoinMemberByGameType[gameType]; ok && def.MaxJoinMember > 0 {
			return def.MinJoinMember, def.MaxJoinMember
		}
	}
	if gameType == gambleGameTypeSlotMachine {
		return 1, 2
	}
	return 1, 6
}

// casinoBanDuration retorna el tiempo de cooldown de GBBanTime.shn para el GameType dado.
func (h *Handler) casinoBanDuration(gameType uint32) time.Duration {
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
		if def, ok := h.dataStore.CasinoCatalog.BanTimeByGameType[gameType]; ok && def.BanType > 0 && def.BanTimeMs > 0 {
			return time.Duration(def.BanTimeMs) * time.Millisecond
		}
	}
	return 0
}

// casinoEventCode retorna GB_ECode desde GBEventCode.shn para (GameType, GB_ANI).
func (h *Handler) casinoEventCode(gameType, ani uint32) uint32 {
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
		if m, ok := h.dataStore.CasinoCatalog.EventCodes[gameType]; ok {
			if ec, ok2 := m[ani]; ok2 {
				return ec
			}
		}
	}
	return 0
}

// resolveSlotMachineNPCBetUnit resuelve BettingUnit usando GBSMNPC.shn -> GBSMBetCoin.shn.
func (h *Handler) resolveSlotMachineNPCBetUnit(player *ZonePlayer, npcHandle uint16) (uint16, bool) {
	var betUnit uint16 = 10
	foundNPC := false
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
		cat := h.dataStore.CasinoCatalog
		if len(cat.SlotBetCoins) > 0 {
			betUnit = cat.SlotBetCoins[0].Coins
		}
		if player != nil && player.CurrentMap != nil && npcHandle > 0 {
			if ent := player.CurrentMap.GetEntity(npcHandle); ent != nil {
				if mob, ok := ent.(*ZoneMonster); ok && mob.InxName != "" {
					if tier, okTier := cat.SlotNPCBetTier[mob.InxName]; okTier {
						foundNPC = true
						if c, okCoin := cat.SlotBetCoinByTier[tier]; okCoin && c > 0 {
							betUnit = c
						}
					}
				}
			}
		}
	}
	return betUnit, foundNPC
}

// ============================================================================
// Dept 12: PROTO_NC_ITEM_DICE_GAME_START_REQ (0x303C) - BelongDice / PartyDice
// ============================================================================

func (h *Handler) handleDiceGameStartReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 3 {
		return
	}
	itemHandle, _ := pkt.Reader.ReadUint16()
	isYes, _ := pkt.Reader.ReadByte()

	// 0x00517D78..0x00517DCA: buscar itemHandle vía som_GetObject -> si nulo, 0x303D con 0x2004
	var dropped *ZoneDroppedItem
	if player.CurrentMap != nil {
		if ent := player.CurrentMap.GetEntity(itemHandle); ent != nil {
			dropped, _ = ent.(*ZoneDroppedItem)
		}
	}
	if dropped == nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DICE_GAME_START_ACK)
		ack.WriteUint16(0x2004)
		_ = client.SendPacket(ack)
		return
	}

	// Leer DiceTimeLimit desde BelongDice.shn vía CasinoCatalog (default 15s)
	diceLimitSec := 15
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil && h.dataStore.CasinoCatalog.BelongDiceTimeLimitSec > 0 {
		diceLimitSec = h.dataStore.CasinoCatalog.BelongDiceTimeLimitSec
	}

	// Resolver destinatarios elegibles: miembros cercanos de la party (o el propio jugador si no tiene party)
	recipients := []*ZonePlayer{player}
	if player.CurrentMap != nil && h.charRepo != nil {
		if partyNo, _, _, err := h.charRepo.GetPartyByChar(player.Char.ID); err == nil && partyNo > 0 {
			px, py := player.GetPosition()
			if near := h.resolvePartyMembersInRange(player.CurrentMap, partyNo, int32(px), int32(py), 2500); len(near) > 0 {
				if len(near) > 20 {
					near = near[:20]
				}
				recipients = near
			}
		}
	}

	now := time.Now()
	belongDiceSessions.mu.Lock()
	sess := belongDiceSessions.sessions[itemHandle]
	if sess == nil || now.After(sess.ExpiresAt) || sess.ItemID != dropped.ItemID {
		mapID := ""
		if player.CurrentMap != nil {
			mapID = player.CurrentMap.MapID
		}
		elig := make(map[int]bool, len(recipients))
		for _, r := range recipients {
			if r != nil && r.Char != nil {
				elig[r.Char.ID] = true
			}
		}
		sess = &belongDiceSession{
			ItemHandle: itemHandle,
			ItemID:     dropped.ItemID,
			MapID:      mapID,
			ExpiresAt:  now.Add(time.Duration(diceLimitSec) * time.Second),
			UsedRolls:  make(map[int32]bool),
			MemberRoll: make(map[int]int32),
			MemberName: make(map[int]string),
			Eligible:   elig,
		}
		belongDiceSessions.sessions[itemHandle] = sess
	}

	// 0x00517D8D: byte[4] == 1; deduplicar tirada hasta 30 intentos (Zone.exe PartyDice)
	var roll int32
	if isYes == 1 {
		if prev, already := sess.MemberRoll[player.Char.ID]; already {
			roll = prev
		} else {
			for attempt := 0; attempt < 30; attempt++ {
				cand := int32(rand.Intn(100) + 1)
				if !sess.UsedRolls[cand] {
					roll = cand
					break
				}
				roll = cand
			}
			sess.UsedRolls[roll] = true
			sess.MemberRoll[player.Char.ID] = roll
			sess.MemberName[player.Char.ID] = player.Char.Name
		}
	} else {
		sess.MemberRoll[player.Char.ID] = 0
		sess.MemberName[player.Char.ID] = player.Char.Name
	}

	allResponded := len(sess.Eligible) > 0
	for cid := range sess.Eligible {
		if _, ok := sess.MemberRoll[cid]; !ok {
			allResponded = false
			break
		}
	}
	var finishedSess *belongDiceSession
	if allResponded {
		finishedSess = sess
		delete(belongDiceSessions.sessions, itemHandle)
	}
	belongDiceSessions.mu.Unlock()

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DICE_GAME_START_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	if h.charRepo != nil {
		if gameNo, err := h.charRepo.SetDiceGame(player.Char.ID, int64(itemHandle), fmt.Sprintf("%03d", roll%1000)); err == nil {
			_ = h.charRepo.SetDiceLog(gameNo, player.Char.ID, 0, 0, 1, isYes, 0, int64(roll))
		}
	}

	startCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DICE_GAME_START_CMD)
	startCmd.WriteUint16(player.MapObjectID)
	startCmd.WriteInt32(roll)
	for _, r := range recipients {
		if r != nil && r.Client != nil {
			_ = r.Client.SendPacket(startCmd)
		}
	}

	if finishedSess != nil {
		h.resolveBelongDiceSession(finishedSess, recipients)
	}

	if h.gameLogDispatcher != nil {
		mapID := ""
		if player.CurrentMap != nil {
			mapID = player.CurrentMap.MapID
		}
		h.gameLogDispatcher.EnqueueTypeI(1, player.Char.ID, mapID, player.Char.XPos, player.Char.YPos, 0, int(roll), int(dropped.ItemID))
	}
}

// resolveBelongDiceSession finaliza una ronda de PartyDice, anuncia al ganador y asigna el drop.
func (h *Handler) resolveBelongDiceSession(sess *belongDiceSession, recipients []*ZonePlayer) {
	if sess == nil {
		return
	}
	var winCharID int
	var winRoll int32 = -1
	var winName string
	for cid, r := range sess.MemberRoll {
		if r > winRoll {
			winRoll = r
			winCharID = cid
			winName = sess.MemberName[cid]
		}
	}
	if winRoll < 0 {
		winRoll = 0
	}

	// sd_DiceGameSendMsgResult (0x0052EE9E): offset +0x1C escribe dropped.ItemID (NO itemHandle!)
	resCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DICE_GAME_RESULT_CMD)
	resCmd.WriteUint16(0)
	writeFixedStr(resCmd, winName, 20)
	resCmd.WriteInt32(winRoll)
	resCmd.WriteUint16(sess.ItemID)

	if len(recipients) == 0 && winCharID > 0 {
		if wp := h.findPlayerByCharID(winCharID); wp != nil {
			recipients = []*ZonePlayer{wp}
		}
	}
	for _, r := range recipients {
		if r != nil && r.Client != nil {
			_ = r.Client.SendPacket(resCmd)
		}
	}

	// Entregar el ítem al ganador si sigue conectado y el drop existe en el mapa
	if winCharID > 0 && winRoll > 0 {
		if winner := h.findPlayerByCharID(winCharID); winner != nil && winner.CurrentMap != nil {
			if ent := winner.CurrentMap.GetEntity(sess.ItemHandle); ent != nil {
				if drop, ok := ent.(*ZoneDroppedItem); ok && drop != nil {
					drop.OwnerCharID = winner.Char.ID
				}
			}
		}
	}
}

// TickBelongDice1s expira sesiones de BelongDice tras DiceTimeLimit (15s) y resuelve ganadores automáticamente.
func (h *Handler) TickBelongDice1s(now time.Time) {
	belongDiceSessions.mu.Lock()
	var expired []*belongDiceSession
	for handle, sess := range belongDiceSessions.sessions {
		if now.After(sess.ExpiresAt) {
			expired = append(expired, sess)
			delete(belongDiceSessions.sessions, handle)
		}
	}
	belongDiceSessions.mu.Unlock()

	for _, sess := range expired {
		var recips []*ZonePlayer
		for cid := range sess.Eligible {
			if p := h.findPlayerByCharID(cid); p != nil {
				recips = append(recips, p)
			}
		}
		h.resolveBelongDiceSession(sess, recips)
	}
}

// ============================================================================
// Dept 43: NC_DICE_TAISAI (MiniHouse Dice — moneda: Cen / DiceGame.shn)
// ============================================================================

func (h *Handler) syncMiniHouseDiceConfigLocked(tbl *diceTaisaiTable) {
	if h.dataStore == nil || h.dataStore.CasinoCatalog == nil || len(h.dataStore.CasinoCatalog.DiceGames) == 0 {
		return
	}
	cfg := h.dataStore.CasinoCatalog.DiceGames[0]
	if tbl.ActiveItemID > 0 {
		if c, ok := h.dataStore.CasinoCatalog.DiceGameByItemID[tbl.ActiveItemID]; ok {
			cfg = c
		}
	}
	tbl.UseMinLv = cfg.UseMinLv
	tbl.TaxRate = cfg.GetSysRate
	tbl.MasterRate = cfg.GetMasterRate
	if cfg.MaxBetMoney > 0 {
		tbl.MaxBet = uint64(cfg.MaxBetMoney)
	}
	if cfg.CastTime > 0 {
		tbl.CastTime = cfg.CastTime
	}
	if cfg.DelayTime > 0 {
		tbl.DelayTime = cfg.DelayTime
	}
}

// handleDiceTaisaiGameJoinReq maneja PROTO_NC_DICE_TAISAI_GAME_JOIN_REQ (0xAC01).
func (h *Handler) handleDiceTaisaiGameJoinReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	miniHouseDiceTable.mu.Lock()
	h.syncMiniHouseDiceConfigLocked(miniHouseDiceTable)
	useMinLv := miniHouseDiceTable.UseMinLv
	var errCode uint16
	if useMinLv > 0 && int(player.Char.Level) < int(useMinLv) {
		errCode = 0x1c84 // nivel insuficiente (DiceGame.shn UseMinLv)
	} else {
		miniHouseDiceTable.Players[player.MapObjectID] = player
		player.CasinoDiceJoined = true
	}
	hist := miniHouseDiceTable.DiceHistory
	status := miniHouseDiceTable.GameStatus
	mode := miniHouseDiceTable.ModeType
	castTime := miniHouseDiceTable.CastTime
	delayTime := miniHouseDiceTable.DelayTime
	taxRate := miniHouseDiceTable.TaxRate
	maxBet := miniHouseDiceTable.MaxBet
	cnt := uint8(len(miniHouseDiceTable.Players))
	hnds := make([]uint16, 0, cnt)
	for hnd := range miniHouseDiceTable.Players {
		hnds = append(hnds, hnd)
	}
	miniHouseDiceTable.mu.Unlock()

	// PROTO_NC_DICE_TAISAI_GAME_JOIN_ACK (50B + gamers*2B)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_GAME_JOIN_ACK)
	ack.WriteUint16(errCode)
	ack.WriteBytes(hist[:])
	ack.WriteUint32(status)
	ack.WriteUint32(mode)
	ack.WriteUint16(castTime / 1000)
	ack.WriteUint32(uint32(delayTime))
	ack.WriteUint16(taxRate)
	ack.WriteUint64(maxBet)
	ack.WriteUint16(useMinLv)
	ack.WriteByte(cnt)
	for _, gh := range hnds {
		ack.WriteUint16(gh)
	}
	_ = client.SendPacket(ack)

	if errCode == 0 {
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_GAME_JOIN_CMD)
		cmd.WriteUint16(player.MapObjectID)
		miniHouseDiceTable.broadcast(cmd)

		// Sincronizar apuestas activas al recién llegado (PROTO_NC_DICE_TAISAI_GAME_BETTING_INFO_CMD 0xAC04)
		h.sendDiceTableBettingInfo(client, miniHouseDiceTable, false)
	}
}

// handleDiceTaisaiGameLeaveReq maneja PROTO_NC_DICE_TAISAI_GAME_LEAVE_REQ (0xAC05).
func (h *Handler) handleDiceTaisaiGameLeaveReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok {
		return
	}
	h.removePlayerFromDiceTable(player, miniHouseDiceTable, false, false)

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_GAME_LEAVE_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

// handleDiceTaisaiExpectIncomeMoneyReq maneja PROTO_NC_DICE_TAISAI_EXPECT_INCOME_MONEY_REQ (0xAC0B).
func (h *Handler) handleDiceTaisaiExpectIncomeMoneyReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	invenSlot, _ := pkt.Reader.ReadUint16()
	var gameCnt int
	var expect int64
	if h.charRepo != nil {
		gameCnt, expect, _ = h.charRepo.GetDiceExpect(player.Char.ID, int64(invenSlot))
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_EXPECT_INCOME_MONEY_ACK)
	ack.WriteUint16(0)
	ack.WriteUint16(invenSlot)
	ack.WriteUint32(uint32(gameCnt))
	ack.WriteUint64(uint64(expect))
	_ = client.SendPacket(ack)
}

// handleDiceTaisaiReceiptIncomeMoneyReq maneja PROTO_NC_DICE_TAISAI_RECEIPT_INCOME_MONEY_REQ (0xAC0F).
func (h *Handler) handleDiceTaisaiReceiptIncomeMoneyReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	invenSlot, _ := pkt.Reader.ReadUint16()
	var expect int64
	var errCode uint16
	var minGetMoney uint32
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil && len(h.dataStore.CasinoCatalog.DiceGames) > 0 {
		minGetMoney = h.dataStore.CasinoCatalog.DiceGames[0].MinGetMoney
	}
	if h.charRepo != nil {
		_, expect, _ = h.charRepo.GetDiceExpect(player.Char.ID, int64(invenSlot))
		if expect > 0 && expect < int64(minGetMoney) {
			errCode = 0x1d01
		} else if expect > 0 {
			player.moneyMu.Lock()
			_ = h.charRepo.SetDicePay(player.Char.ID, int64(invenSlot), expect)
			player.Char.TCharacterState.Money += expect
			_ = h.charRepo.SaveCharMoney(player.Char.ID, player.Char.TCharacterState.Money)
			player.moneyMu.Unlock()
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_RECEIPT_INCOME_MONEY_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint16(invenSlot)
	ack.WriteUint64(uint64(expect))
	_ = client.SendPacket(ack)
}

// handleDiceTaisaiGameModeChangeReq maneja PROTO_NC_DICE_TAISAI_GAME_MODE_CHANGE_REQ (0xAC13).
func (h *Handler) handleDiceTaisaiGameModeChangeReq(client *network.Client, pkt *protocol.Packet) {
	_, ok := h.getPlayer(client)
	if !ok {
		return
	}
	miniHouseDiceTable.mu.Lock()
	var mode uint32
	if pkt.Reader.Remaining() >= 4 {
		mode, _ = pkt.Reader.ReadUint32()
	} else {
		mode = 1 - miniHouseDiceTable.ModeType
	}
	miniHouseDiceTable.ModeType = mode
	miniHouseDiceTable.mu.Unlock()

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_GAME_MODE_CHANGE_ACK)
	ack.WriteUint16(0)
	ack.WriteUint32(mode)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_GAME_MODE_CHANGE_CMD)
	cmd.WriteUint32(mode)
	miniHouseDiceTable.broadcast(cmd)
}

// handleDiceTaisaiRankReq maneja PROTO_NC_DICE_TAISAI_RANK_REQ (0xAC16).
func (h *Handler) handleDiceTaisaiRankReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	type rankRow struct {
		Name string
		Wins uint32
	}
	var allRanks []rankRow
	if h.charRepo != nil {
		if rows, err := h.charRepo.GetDiceRank(player.Char.ID, 0); err == nil {
			for _, r := range rows {
				allRanks = append(allRanks, rankRow{Name: r.CharName, Wins: uint32(r.WinCount)})
			}
		}
	}
	miniHouseDiceTable.mu.Lock()
	currRanks := make([]rankRow, 0, len(miniHouseDiceTable.CurrWins))
	for cid, w := range miniHouseDiceTable.CurrWins {
		currRanks = append(currRanks, rankRow{Name: miniHouseDiceTable.CurrNames[cid], Wins: w})
	}
	miniHouseDiceTable.mu.Unlock()

	// PROTO_NC_DICE_TAISAI_RANK_ACK (484B + nRankCurrCnt*24B)
	// DiceRankInfo = 24B (Name 20B + uint32 wins) verificado en so_mh_DiceTaiSai_SendRank @ 0x00514060
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_RANK_ACK)
	ack.WriteUint16(0)
	histCnt := len(allRanks)
	if histCnt > 20 {
		histCnt = 20
	}
	ack.WriteByte(uint8(histCnt))
	histBuf := make([]byte, 480)
	for i := 0; i < histCnt; i++ {
		r := allRanks[i]
		copy(histBuf[i*24:i*24+20], r.Name)
		binary.LittleEndian.PutUint32(histBuf[i*24+20:i*24+24], r.Wins)
	}
	ack.WriteBytes(histBuf)
	currCnt := len(currRanks)
	if currCnt > 20 {
		currCnt = 20
	}
	ack.WriteByte(uint8(currCnt))
	for i := 0; i < currCnt; i++ {
		writeFixedStr(ack, currRanks[i].Name, 20)
		ack.WriteUint32(currRanks[i].Wins)
	}
	_ = client.SendPacket(ack)
}

// handleDiceTaisaiBettingReq maneja PROTO_NC_DICE_TAISAI_BETTING_REQ (0xAC1A).
// Layout oficial: DiceTaiSaiBetting (uint32 betType + uint32 amount) + uint16 betIdx (10B).
func (h *Handler) handleDiceTaisaiBettingReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	bType, amount, okRead := readDiceTaiSaiBetting(pkt.Reader)
	if !okRead || pkt.Reader.Remaining() < 2 {
		return
	}
	betIdx, _ := pkt.Reader.ReadUint16()

	miniHouseDiceTable.mu.Lock()
	maxBet := miniHouseDiceTable.MaxBet
	miniHouseDiceTable.mu.Unlock()

	var errCode uint16
	if amount == 0 {
		errCode = 0x1cbc // Zone.exe so_mh_DiceTaiSai_CanBetting (0x005130C8)
	} else if !player.CasinoDiceJoined || bType >= 0x34 {
		errCode = 0x1cb8 // not at table or invalid betType >= 52 (0x005130E6)
	} else if maxBet > 0 && uint64(amount) > maxBet {
		errCode = 0x1cb9 // exceeds DiceGame.shn MaxBetMoney
	} else {
		player.moneyMu.Lock()
		if player.Char.TCharacterState.Money < int64(amount) {
			errCode = 0x1cb9
		} else {
			player.Char.TCharacterState.Money -= int64(amount)
			if h.charRepo != nil {
				_ = h.charRepo.SaveCharMoney(player.Char.ID, player.Char.TCharacterState.Money)
			}
		}
		player.moneyMu.Unlock()
	}

	if errCode == 0 {
		key := (uint32(player.Char.ID) << 16) | uint32(betIdx)
		miniHouseDiceTable.mu.Lock()
		miniHouseDiceTable.Bets[key] = diceTaisaiBet{
			CharNo:   player.Char.ID,
			Handle:   player.MapObjectID,
			BetIndex: betIdx,
			BetType:  bType,
			Amount:   amount,
		}
		miniHouseDiceTable.mu.Unlock()
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_BETTING_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint16(betIdx)
	_ = client.SendPacket(ack)

	if errCode == 0 {
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_BETTING_CMD)
		cmd.WriteUint16(player.MapObjectID)
		writeDiceTaiSaiBetting(cmd, bType, amount)
		miniHouseDiceTable.broadcast(cmd)
	}
}

// handleDiceTaisaiBettingCancelReq maneja PROTO_NC_DICE_TAISAI_BETTING_CANCEL_REQ (0xAC1D).
func (h *Handler) handleDiceTaisaiBettingCancelReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	bType, amount, okRead := readDiceTaiSaiBetting(pkt.Reader)
	if !okRead || pkt.Reader.Remaining() < 2 {
		return
	}
	betIdx, _ := pkt.Reader.ReadUint16()

	key := (uint32(player.Char.ID) << 16) | uint32(betIdx)
	miniHouseDiceTable.mu.Lock()
	bet, exists := miniHouseDiceTable.Bets[key]
	if exists {
		delete(miniHouseDiceTable.Bets, key)
	}
	miniHouseDiceTable.mu.Unlock()

	var errCode uint16
	if !exists {
		errCode = 0x1cc4
	} else {
		player.moneyMu.Lock()
		player.Char.TCharacterState.Money += int64(bet.Amount)
		if h.charRepo != nil {
			_ = h.charRepo.SaveCharMoney(player.Char.ID, player.Char.TCharacterState.Money)
		}
		player.moneyMu.Unlock()
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_BETTING_CANCEL_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint16(betIdx)
	_ = client.SendPacket(ack)

	if errCode == 0 {
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_BETTING_CANCEL_CMD)
		cmd.WriteUint16(player.MapObjectID)
		writeDiceTaiSaiBetting(cmd, bType, amount)
		miniHouseDiceTable.broadcast(cmd)
	}
}

// rollThreeDiceAndResolve ejecuta la tirada ponderada oficial y liquida todas las apuestas de la mesa.
func (h *Handler) rollThreeDiceAndResolve(dept47 bool) [3]byte {
	var rateTbl *DiceRateTable
	var divTbl *DiceDividendDef
	var taxPct int
	var tbl *diceTaisaiTable
	var winCode, loseCode uint32

	if dept47 {
		tbl = gambleDiceTable
		taxPct = 10
		if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
			rateTbl = &h.dataStore.CasinoCatalog.GBDiceRate
			divTbl = &h.dataStore.CasinoCatalog.GBDiceDividend
			if tr, ok := h.dataStore.CasinoCatalog.TaxByGameType[gambleGameTypeDiceTaisai]; ok {
				taxPct = int(tr.TaxRate)
			}
		}
		winCode = h.casinoEventCode(gambleGameTypeDiceTaisai, 0)
		loseCode = h.casinoEventCode(gambleGameTypeDiceTaisai, 3)
	} else {
		tbl = miniHouseDiceTable
		taxPct = 15
		if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
			rateTbl = &h.dataStore.CasinoCatalog.DiceRate
			divTbl = &h.dataStore.CasinoCatalog.DiceDividend
			if len(h.dataStore.CasinoCatalog.DiceGames) > 0 {
				cfg := h.dataStore.CasinoCatalog.DiceGames[0]
				taxPct = int(cfg.GetSysRate)
				winCode = cfg.WinCode[0]
				loseCode = cfg.LoseCode[0]
			}
		}
	}

	d := rollWeightedThreeDice(rateTbl)
	// Formato estricto VARCHAR(3) para usp_Dice_setDice / usp_Gamble_setDice
	diceStr := fmt.Sprintf("%d%d%d", d[0], d[1], d[2])

	var gameNo int
	if h.charRepo != nil {
		if dept47 {
			gameNo, _ = h.charRepo.SetGambleDice(diceStr)
		} else {
			gameNo, _ = h.charRepo.SetDiceGame(0, 0, diceStr)
		}
	}

	tbl.mu.Lock()
	copy(tbl.DiceHistory[:18], tbl.DiceHistory[3:])
	copy(tbl.DiceHistory[18:21], d[:])
	bets := make([]diceTaisaiBet, 0, len(tbl.Bets))
	for k, b := range tbl.Bets {
		bets = append(bets, b)
		delete(tbl.Bets, k)
	}
	tbl.mu.Unlock()

	for _, b := range bets {
		won, rateCent := evaluateDiceTaiSaiBet(b.BetType, d, divTbl)
		var dividend int64
		if won && rateCent > 0 {
			profit := (int64(b.Amount) * int64(rateCent)) / 100
			tax := (profit * int64(taxPct)) / 100
			dividend = int64(b.Amount) + profit - tax
			if dividend < 0 {
				dividend = 0
			}
			if p := h.findPlayerByCharID(b.CharNo); p != nil {
				if dept47 {
					p.moneyMu.Lock()
					p.CasinoCoins += uint64(dividend)
					curCoins := p.CasinoCoins
					p.moneyMu.Unlock()
					if h.charRepo != nil {
						_ = h.charRepo.AddGambleCoin(b.CharNo, 0, dividend)
					}
					if p.Client != nil {
						coinCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD)
						coinCmd.WriteUint64(curCoins)
						_ = p.Client.SendPacket(coinCmd)
					}
				} else {
					p.moneyMu.Lock()
					p.Char.TCharacterState.Money += dividend
					if h.charRepo != nil {
						_ = h.charRepo.SaveCharMoney(b.CharNo, p.Char.TCharacterState.Money)
					}
					p.moneyMu.Unlock()
				}
				tbl.mu.Lock()
				tbl.CurrWins[b.CharNo]++
				if p.Char != nil {
					tbl.CurrNames[b.CharNo] = p.Char.Name
				}
				tbl.mu.Unlock()
			}
		}

		// Emitir emoción de victoria/derrota (DiceGame WinCode[0..2]/LoseCode[0..2] o GBEventCode 0..5)
		tier := uint32(0)
		if won {
			if dividend >= int64(b.Amount)*10 {
				tier = 2
			} else if dividend >= int64(b.Amount)*3 {
				tier = 1
			}
		} else if b.Amount >= 1000 {
			tier = 2
		} else if b.Amount >= 100 {
			tier = 1
		}
		var eCode uint32
		if dept47 {
			if won {
				eCode = h.casinoEventCode(gambleGameTypeDiceTaisai, tier)
			} else {
				eCode = h.casinoEventCode(gambleGameTypeDiceTaisai, 3+tier)
			}
		} else {
			if h.dataStore != nil && h.dataStore.CasinoCatalog != nil && len(h.dataStore.CasinoCatalog.DiceGames) > 0 {
				cfg := h.dataStore.CasinoCatalog.DiceGames[0]
				if won {
					eCode = cfg.WinCode[tier]
				} else {
					eCode = cfg.LoseCode[tier]
				}
			}
		}
		if eCode == 0 {
			if won {
				eCode = winCode
			} else {
				eCode = loseCode
			}
		}
		if eCode > 0 {
			if p := h.findPlayerByCharID(b.CharNo); p != nil && p.Client != nil {
				op := protocol.PROTO_NC_DICE_TAISAI_DICE_ROLL_RESULT_EMOTION_CMD
				if dept47 {
					op = protocol.PROTO_NC_GAMBLE_DICE_TAISAI_DICE_ROLL_RESULT_EMOTION_CMD
				}
				em := protocol.NewPacketWriter(op)
				em.WriteUint16(p.MapObjectID)
				em.WriteUint32(eCode)
				tbl.broadcast(em)
			}
		}

		if h.charRepo != nil {
			if dept47 {
				_ = h.charRepo.SetGambleDiceLog(gameNo, b.CharNo, int(b.BetIndex), int64(b.Amount), int(rateCent), byte(b.BetType), taxPct, dividend)
				if dividend > 0 {
					_, _ = h.charRepo.SetGambleDiceResult(gameNo, b.CharNo, dividend)
				}
			} else {
				_ = h.charRepo.SetDiceLog(gameNo, b.CharNo, int(b.BetIndex), int64(b.Amount), int(rateCent), byte(b.BetType), taxPct, dividend)
				if dividend > 0 {
					_ = h.charRepo.SetDiceResult(gameNo, b.CharNo, dividend)
				}
			}
		}
		if h.gameLogDispatcher != nil {
			_ = h.gameLogDispatcher.EnqueueTypeI(2, b.CharNo, "", 0, 0, 0, int(b.Amount), int(dividend))
		}
	}
	return d
}

// handleDiceTaisaiDiceRollReq maneja PROTO_NC_DICE_TAISAI_DICE_ROLL_REQ (0xAC20).
func (h *Handler) handleDiceTaisaiDiceRollReq(client *network.Client, pkt *protocol.Packet) {
	_, ok := h.getPlayer(client)
	if !ok {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_DICE_ROLL_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	rollCmd := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_DICE_ROLL_CMD)
	miniHouseDiceTable.broadcast(rollCmd)

	d := h.rollThreeDiceAndResolve(false)
	resCmd := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_DICE_ROLL_RESULT_CMD)
	resCmd.WriteUint16(0)
	resCmd.WriteBytes(d[:])
	miniHouseDiceTable.broadcast(resCmd)
}

// handleDiceTaisaiLargeAmountReq maneja PROTO_NC_DICE_TAISAI_LARGE_AMOUNT_REQ (0xAC28).
func (h *Handler) handleDiceTaisaiLargeAmountReq(client *network.Client, pkt *protocol.Packet) {
	_, ok := h.getPlayer(client)
	if !ok {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_LARGE_AMOUNT_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_DICE_TAISAI_LARGE_AMOUNT_CMD)
	cmd.WriteByte(0)
	miniHouseDiceTable.broadcast(cmd)
}

// ============================================================================
// Dept 47: NC_GAMBLE (House, Coin, Taisai Casino & SlotMachine)
// ============================================================================

// handleGambleHouseExitReq maneja PROTO_NC_GAMBLE_GAMBLEHOUSE_EXIT_REQ (0xBC02).
func (h *Handler) handleGambleHouseExitReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok {
		return
	}
	h.CleanupPlayerCasinoOnWarp(player)

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_GAMBLEHOUSE_EXIT_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	if player.CasinoPrevMap != "" {
		destMap, destX, destY := player.CasinoPrevMap, player.CasinoPrevX, player.CasinoPrevY
		player.CasinoPrevMap = ""
		h.WarpPlayer(player, destMap, destX, destY, player.Rotation)
	} else if player.Char != nil && player.Char.TownName != "" {
		h.WarpPlayer(player, player.Char.TownName, player.Char.XPos, player.Char.YPos, player.Rotation)
	}
}

// handleGambleCoinVipCardUIOpenReq maneja PROTO_NC_GAMBLE_COIN_VIPCARD_UI_OPEN_REQ (0xBC0D).
func (h *Handler) handleGambleCoinVipCardUIOpenReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	var coins, exchanged int64
	cutoff := h.casinoResetCutoff(time.Now())
	if h.charRepo != nil {
		coins, _ = h.charRepo.GetGambleCoin(player.Char.ID)
		exchanged, _ = h.charRepo.GetGambleExchangedCoin(player.Char.ID, cutoff)
	}
	player.moneyMu.Lock()
	player.CasinoCoins = uint64(coins)
	curCoins := player.CasinoCoins
	player.moneyMu.Unlock()

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_VIPCARD_UI_OPEN_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	coinCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD)
	coinCmd.WriteUint64(curCoins)
	_ = client.SendPacket(coinCmd)

	exCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_EXCHANGECOIN_CHANGE_CMD)
	exCmd.WriteUint64(uint64(exchanged))
	_ = client.SendPacket(exCmd)
}

// handleGambleCoinBuyReq maneja PROTO_NC_GAMBLE_COIN_BUY_REQ (0xBC0F).
// Verifica GBExchangeMaxCoin.shn por nivel y aplica GBHouse.shn (GB_GameMoney + ResetTime) + SP atómico.
func (h *Handler) handleGambleCoinBuyReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || pkt.Reader.Remaining() < 8 {
		return
	}
	coins, _ := pkt.Reader.ReadUint64()

	unitPrice := h.casinoGameMoneyRate()
	maxByLv := uint64(h.casinoExchangeMaxForLevel(int(player.Char.Level)))
	now := time.Now()
	cutoff := h.casinoResetCutoff(now)

	var errCode uint16
	maxBuyCoins := uint64(math.MaxInt64) / unitPrice
	var exchangedNow uint64

	player.moneyMu.Lock()
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		errCode = 0x280c
	} else if coins == 0 || coins > maxBuyCoins || player.CasinoCoins > math.MaxUint64-coins {
		errCode = 0x280c // Zone.exe sp_NC_GAMBLE_COIN_BUY_REQ: range/0/overflow
	} else {
		var alreadyExchanged int64
		if h.charRepo != nil {
			alreadyExchanged, _ = h.charRepo.GetGambleExchangedCoin(player.Char.ID, cutoff)
		}
		if alreadyExchanged < 0 {
			alreadyExchanged = 0
		}
		if uint64(alreadyExchanged)+coins > maxByLv {
			errCode = 0x280c // excede GBExchangeMaxCoin.shn para el nivel del personaje
		} else {
			costCen := int64(coins * unitPrice)
			if player.Char.TCharacterState.Money < 0 || player.Char.TCharacterState.Money < costCen {
				errCode = 0x280d // insufficient money
			} else {
				moneyBefore := player.Char.TCharacterState.Money
				if h.charRepo != nil {
					if err := h.charRepo.ExchangeMoneyToCoin(player.Char.ID, costCen, int64(coins), int64(maxByLv), now); err != nil {
						errCode = 0x280c
					}
				}
				if errCode == 0 {
					player.Char.TCharacterState.Money = moneyBefore - costCen
					player.CasinoCoins += coins
					exchangedNow = uint64(alreadyExchanged) + coins
					if h.gameLogDispatcher != nil {
						_ = h.gameLogDispatcher.EnqueueTypeI(3, player.Char.ID, "", player.Char.XPos, player.Char.YPos, 0, int(coins), int(costCen))
					}
				}
			}
		}
	}
	curCoins := player.CasinoCoins
	player.moneyMu.Unlock()

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_BUY_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)

	if errCode == 0 {
		cCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD)
		cCmd.WriteUint64(curCoins)
		_ = client.SendPacket(cCmd)

		exCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_EXCHANGECOIN_CHANGE_CMD)
		exCmd.WriteUint64(exchangedNow)
		_ = client.SendPacket(exCmd)
	}
}

// handleGambleCoinSellReq maneja PROTO_NC_GAMBLE_COIN_SELL_REQ (0xBC13).
// Aplica GBHouse.shn: gainCen = (coins * GB_GameMoney) * (1000 - GB_ExchangeTax) / 1000 (0x006168FB..0x00616912).
func (h *Handler) handleGambleCoinSellReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || pkt.Reader.Remaining() < 8 {
		return
	}
	coins, _ := pkt.Reader.ReadUint64()

	unitPrice := h.casinoGameMoneyRate()
	taxPermille := h.casinoExchangeTaxPermille()
	maxSellCoins := uint64(math.MaxInt64) / unitPrice

	var errCode uint16
	player.moneyMu.Lock()
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		errCode = 0x2814
	} else if coins == 0 || coins > maxSellCoins {
		errCode = 0x2814 // Zone.exe sp_NC_GAMBLE_COIN_SELL_REQ: range/0/overflow
	} else if player.CasinoCoins < coins {
		errCode = 0x2813 // insufficient coins
	} else {
		grossCen := coins * unitPrice
		netCen := (grossCen * (1000 - taxPermille)) / 1000
		gainCen := int64(netCen)
		if player.Char.TCharacterState.Money < 0 || player.Char.TCharacterState.Money > math.MaxInt64-gainCen {
			errCode = 0x2814
		} else {
			moneyBefore := player.Char.TCharacterState.Money
			if h.charRepo != nil {
				if err := h.charRepo.ExchangeCoinToMoney(player.Char.ID, gainCen, int64(coins)); err != nil {
					errCode = 0x2813
				}
			}
			if errCode == 0 {
				player.CasinoCoins -= coins
				player.Char.TCharacterState.Money = moneyBefore + gainCen
				if h.gameLogDispatcher != nil {
					_ = h.gameLogDispatcher.EnqueueTypeI(4, player.Char.ID, "", player.Char.XPos, player.Char.YPos, 0, int(coins), int(gainCen))
				}
			}
		}
	}
	curCoins := player.CasinoCoins
	player.moneyMu.Unlock()

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_SELL_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)

	if errCode == 0 {
		cCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD)
		cCmd.WriteUint64(curCoins)
		_ = client.SendPacket(cCmd)
	}
}

// handleGambleTypeAndWhereStandReq maneja PROTO_NC_GAMBLE_TYPE_AND_WHERE_STAND_REQ (0xBC17).
func (h *Handler) handleGambleTypeAndWhereStandReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || pkt.Reader.Remaining() < 2 {
		return
	}
	npcHnd, _ := pkt.Reader.ReadUint16()

	var gambleType uint32 = 1 // 1 = DiceTaisai, 2 = SlotMachine
	var whereStand uint8 = 0
	var errCode uint16

	if _, isSlotNPC := h.resolveSlotMachineNPCBetUnit(player, npcHnd); isSlotNPC {
		gambleType = 2
		_, maxMem := h.casinoJoinLimits(gambleGameTypeSlotMachine)
		slotMachineSeats.mu.Lock()
		occ := slotMachineSeats.seats[npcHnd]
		foundSeat := false
		for s := uint8(0); s < maxMem; s++ {
			if occ == nil || occ[s] == 0 {
				whereStand = s
				foundSeat = true
				break
			}
		}
		slotMachineSeats.mu.Unlock()
		if !foundSeat {
			errCode = 0x2608
		}
	} else {
		_, maxMem := h.casinoJoinLimits(gambleGameTypeDiceTaisai)
		gambleDiceTable.mu.Lock()
		cur := len(gambleDiceTable.Players)
		gambleDiceTable.mu.Unlock()
		if cur >= int(maxMem) {
			errCode = 0x2608
		} else {
			whereStand = uint8(cur)
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_TYPE_AND_WHERE_STAND_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint16(npcHnd)
	ack.WriteUint32(gambleType)
	ack.WriteByte(whereStand)
	_ = client.SendPacket(ack)
}

// handleGambleDiceTaisaiGameJoinReq maneja PROTO_NC_GAMBLE_DICE_TAISAI_GAME_JOIN_REQ (0xBC64).
func (h *Handler) handleGambleDiceTaisaiGameJoinReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok {
		return
	}
	_, maxMem := h.casinoJoinLimits(gambleGameTypeDiceTaisai)
	gambleDiceTable.mu.Lock()
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
		if h.dataStore.CasinoCatalog.GBDiceGame.MaxBetMoney > 0 {
			gambleDiceTable.MaxBet = uint64(h.dataStore.CasinoCatalog.GBDiceGame.MaxBetMoney)
		}
		if h.dataStore.CasinoCatalog.GBDiceGame.CastTime > 0 {
			gambleDiceTable.CastTime = h.dataStore.CasinoCatalog.GBDiceGame.CastTime
		}
		if h.dataStore.CasinoCatalog.GBDiceGame.DelayTime > 0 {
			gambleDiceTable.DelayTime = h.dataStore.CasinoCatalog.GBDiceGame.DelayTime
		}
		if tr, okTax := h.dataStore.CasinoCatalog.TaxByGameType[gambleGameTypeDiceTaisai]; okTax {
			gambleDiceTable.TaxRate = tr.TaxRate
		}
	}

	var errCode uint16
	if _, already := gambleDiceTable.Players[player.MapObjectID]; !already && len(gambleDiceTable.Players) >= int(maxMem) {
		errCode = 0x2615 // mesa llena (GBJoinGameMember.shn)
	} else {
		gambleDiceTable.Players[player.MapObjectID] = player
		player.CasinoGambleDiceJoined = true
	}
	hist := gambleDiceTable.DiceHistory
	status := gambleDiceTable.GameStatus
	mode := gambleDiceTable.ModeType
	castTime := gambleDiceTable.CastTime
	delayTime := gambleDiceTable.DelayTime
	taxRate := gambleDiceTable.TaxRate
	maxBet := gambleDiceTable.MaxBet
	cnt := uint8(len(gambleDiceTable.Players))
	hnds := make([]uint16, 0, cnt)
	for hnd := range gambleDiceTable.Players {
		hnds = append(hnds, hnd)
	}
	gambleDiceTable.mu.Unlock()

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_GAME_JOIN_ACK)
	ack.WriteUint16(errCode)
	ack.WriteBytes(hist[:])
	ack.WriteUint32(status)
	ack.WriteUint32(mode)
	ack.WriteUint16(castTime / 1000)
	ack.WriteUint32(uint32(delayTime))
	ack.WriteUint16(taxRate)
	ack.WriteUint64(maxBet)
	ack.WriteUint16(1)
	ack.WriteByte(cnt)
	for _, gh := range hnds {
		ack.WriteUint16(gh)
	}
	_ = client.SendPacket(ack)

	if errCode == 0 {
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_GAME_JOIN_CMD)
		cmd.WriteUint16(player.MapObjectID)
		gambleDiceTable.broadcast(cmd)

		// Sincronizar apuestas activas al recién llegado (PROTO_NC_GAMBLE_DICE_TAISAI_GAME_BETTING_INFO_CMD 0xBC67)
		h.sendDiceTableBettingInfo(client, gambleDiceTable, true)
	}
}

// handleGambleDiceTaisaiGameLeaveReq maneja PROTO_NC_GAMBLE_DICE_TAISAI_GAME_LEAVE_REQ (0xBC68).
func (h *Handler) handleGambleDiceTaisaiGameLeaveReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok {
		return
	}
	h.removePlayerFromDiceTable(player, gambleDiceTable, true, false)

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_GAME_LEAVE_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

// handleGambleDiceTaisaiAllRankReq maneja PROTO_NC_GAMBLE_DICE_TAISAI_ALL_RANK_REQ (0xBC6B).
func (h *Handler) handleGambleDiceTaisaiAllRankReq(client *network.Client, pkt *protocol.Packet) {
	_, ok := h.getPlayer(client)
	if !ok {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_ALL_RANK_ACK)
	ack.WriteUint16(0)
	if h.charRepo != nil {
		rows, _ := h.charRepo.GetGambleDiceRank()
		if len(rows) > 20 {
			rows = rows[:20]
		}
		ack.WriteByte(uint8(len(rows)))
		for _, r := range rows {
			writeFixedStr(ack, r.CharName, 20)
			ack.WriteUint32(uint32(r.WinCount))
		}
	} else {
		ack.WriteByte(0)
	}
	_ = client.SendPacket(ack)
}

// handleGambleDiceTaisaiCurrRankReq maneja PROTO_NC_GAMBLE_DICE_TAISAI_CURR_RANK_REQ (0xBC6F).
func (h *Handler) handleGambleDiceTaisaiCurrRankReq(client *network.Client, pkt *protocol.Packet) {
	_, ok := h.getPlayer(client)
	if !ok {
		return
	}
	type row struct {
		Name string
		Wins uint32
	}
	gambleDiceTable.mu.Lock()
	rows := make([]row, 0, len(gambleDiceTable.CurrWins))
	for cid, w := range gambleDiceTable.CurrWins {
		rows = append(rows, row{Name: gambleDiceTable.CurrNames[cid], Wins: w})
	}
	gambleDiceTable.mu.Unlock()
	if len(rows) > 20 {
		rows = rows[:20]
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_CURR_RANK_ACK)
	ack.WriteUint16(0)
	ack.WriteByte(uint8(len(rows)))
	for _, r := range rows {
		writeFixedStr(ack, r.Name, 20)
		ack.WriteUint32(r.Wins)
	}
	_ = client.SendPacket(ack)
}

// handleGambleDiceTaisaiBettingReq maneja PROTO_NC_GAMBLE_DICE_TAISAI_BETTING_REQ (0xBC71).
func (h *Handler) handleGambleDiceTaisaiBettingReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	bType, coins, okRead := readDiceTaiSaiBetting(pkt.Reader)
	if !okRead || pkt.Reader.Remaining() < 2 {
		return
	}
	betIdx, _ := pkt.Reader.ReadUint16()

	gambleDiceTable.mu.Lock()
	maxBet := gambleDiceTable.MaxBet
	gambleDiceTable.mu.Unlock()

	var errCode uint16
	if coins == 0 {
		errCode = 0x1cbc
	} else if !player.CasinoGambleDiceJoined || bType >= 0x34 {
		errCode = 0x1cb8
	} else if maxBet > 0 && uint64(coins) > maxBet {
		errCode = 0x1cb9
	} else {
		player.moneyMu.Lock()
		if player.CasinoCoins < uint64(coins) {
			errCode = 0x1cb9
		} else {
			player.CasinoCoins -= uint64(coins)
			if h.charRepo != nil {
				_ = h.charRepo.SubGambleCoin(player.Char.ID, int64(coins))
			}
		}
		player.moneyMu.Unlock()
	}

	if errCode == 0 {
		key := (uint32(player.Char.ID) << 16) | uint32(betIdx)
		gambleDiceTable.mu.Lock()
		gambleDiceTable.Bets[key] = diceTaisaiBet{
			CharNo:   player.Char.ID,
			Handle:   player.MapObjectID,
			BetIndex: betIdx,
			BetType:  bType,
			Amount:   coins,
		}
		if gambleDiceTable.RoundStartAt.IsZero() {
			gambleDiceTable.RoundStartAt = time.Now()
			startCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_BET_START_CMD)
			startCmd.WriteUint32(gambleDiceTable.ModeType)
			startCmd.WriteBytes(gambleDiceTable.DiceHistory[18:21])
			gambleDiceTable.mu.Unlock()
			gambleDiceTable.broadcast(startCmd)
		} else {
			gambleDiceTable.mu.Unlock()
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_BETTING_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint16(betIdx)
	_ = client.SendPacket(ack)

	if errCode == 0 {
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_BETTING_CMD)
		cmd.WriteUint16(player.MapObjectID)
		writeDiceTaiSaiBetting(cmd, bType, coins)
		gambleDiceTable.broadcast(cmd)
	}
}

// handleGambleDiceTaisaiBettingCancelReq maneja PROTO_NC_GAMBLE_DICE_TAISAI_BETTING_CANCEL_REQ (0xBC74).
func (h *Handler) handleGambleDiceTaisaiBettingCancelReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	bType, coins, okRead := readDiceTaiSaiBetting(pkt.Reader)
	if !okRead || pkt.Reader.Remaining() < 2 {
		return
	}
	betIdx, _ := pkt.Reader.ReadUint16()

	key := (uint32(player.Char.ID) << 16) | uint32(betIdx)
	gambleDiceTable.mu.Lock()
	bet, exists := gambleDiceTable.Bets[key]
	if exists {
		delete(gambleDiceTable.Bets, key)
	}
	gambleDiceTable.mu.Unlock()

	var errCode uint16
	if !exists {
		errCode = 0x1cc4
	} else {
		player.moneyMu.Lock()
		player.CasinoCoins += uint64(bet.Amount)
		curCoins := player.CasinoCoins
		player.moneyMu.Unlock()
		if h.charRepo != nil {
			_ = h.charRepo.AddGambleCoin(player.Char.ID, 0, int64(bet.Amount))
		}
		coinCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD)
		coinCmd.WriteUint64(curCoins)
		_ = client.SendPacket(coinCmd)
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_BETTING_CANCEL_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint16(betIdx)
	_ = client.SendPacket(ack)

	if errCode == 0 {
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_BETTING_CANCEL_CMD)
		cmd.WriteUint16(player.MapObjectID)
		writeDiceTaiSaiBetting(cmd, bType, coins)
		gambleDiceTable.broadcast(cmd)
	}
}

// handleGambleDiceTaisaiLargeAmountReq maneja PROTO_NC_GAMBLE_DICE_TAISAI_LARGE_AMOUNT_REQ (0xBC7D).
func (h *Handler) handleGambleDiceTaisaiLargeAmountReq(client *network.Client, pkt *protocol.Packet) {
	_, ok := h.getPlayer(client)
	if !ok {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_LARGE_AMOUNT_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_LARGE_AMOUNT_CMD)
	cmd.WriteByte(0)
	gambleDiceTable.broadcast(cmd)
}

// TickGambleDice1s resuelve la ronda automática de GambleHouse Dice tras GBDiceGame.shn DelayTime.
func (h *Handler) TickGambleDice1s(now time.Time) {
	gambleDiceTable.mu.Lock()
	shouldRoll := false
	if !gambleDiceTable.RoundStartAt.IsZero() && len(gambleDiceTable.Bets) > 0 {
		delay := time.Duration(gambleDiceTable.DelayTime) * time.Millisecond
		if delay <= 0 {
			delay = 15 * time.Second
		}
		if now.Sub(gambleDiceTable.RoundStartAt) >= delay {
			shouldRoll = true
			gambleDiceTable.RoundStartAt = time.Time{}
		}
	}
	gambleDiceTable.mu.Unlock()

	if shouldRoll {
		rollCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_DICE_ROLL_CMD)
		gambleDiceTable.broadcast(rollCmd)

		d := h.rollThreeDiceAndResolve(true)
		res := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_DICE_TAISAI_DICE_ROLL_RESULT_CMD)
		res.WriteUint16(0)
		res.WriteBytes(d[:])
		gambleDiceTable.broadcast(res)
	}
}

// ============================================================================
// Dept 47: NC_GAMBLE_SLOTMACHINE (Máquina de estados + 8 SHNs GBSM*)
// ============================================================================

// handleGambleSlotMachineJoinReq maneja PROTO_NC_GAMBLE_SLOTMACHINE_GAME_JOIN_REQ (0xBCC8).
func (h *Handler) handleGambleSlotMachineJoinReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok {
		return
	}
	var npcHandle uint16
	var whereStand uint8
	if pkt.Reader.Remaining() >= 4 {
		npcHandle, _ = pkt.Reader.ReadUint16()
		whereStand, _ = pkt.Reader.ReadByte()
		_, _ = pkt.Reader.ReadByte() // nDirect
	}

	var errCode uint16
	betUnit, _ := h.resolveSlotMachineNPCBetUnit(player, npcHandle)

	if !player.CasinoBanUntil.IsZero() && time.Now().Before(player.CasinoBanUntil) {
		errCode = 0x28c3 // baneado temporalmente (GBBanTime.shn)
	} else {
		_, maxMem := h.casinoJoinLimits(gambleGameTypeSlotMachine)
		slotMachineSeats.mu.Lock()
		if slotMachineSeats.seats[npcHandle] == nil {
			slotMachineSeats.seats[npcHandle] = make(map[uint8]uint16)
		}
		occ := slotMachineSeats.seats[npcHandle]
		if whereStand >= maxMem {
			whereStand = 0
		}
		if curHnd := occ[whereStand]; curHnd != 0 && curHnd != player.MapObjectID {
			errCode = 0x28c4 // asiento ocupado
		} else {
			occ[whereStand] = player.MapObjectID
		}
		slotMachineSeats.mu.Unlock()
	}

	if errCode == 0 {
		player.CasinoSlotNPCHandle = npcHandle
		player.CasinoSlotBetUnit = betUnit
		player.CasinoSlotState = slotMachineStateIdle
		player.CasinoSlotPendingWin = 0
		player.CasinoSlotPendingWinLine = 0
		player.CasinoSlotPendingJP = false
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_GAME_JOIN_ACK)
	ack.WriteUint16(betUnit)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)

	if errCode == 0 && h.charRepo != nil {
		if jps, err := h.charRepo.GetJackpotCoin("SLOT"); err == nil && len(jps) > 0 {
			jpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_JACKPOTINFO_CMD)
			jpCmd.WriteByte(uint8(len(jps)))
			for _, jp := range jps {
				jpCmd.WriteUint16(uint16(jp.BattingUnit))
				jpCmd.WriteUint32(uint32(jp.JackpotCoin))
			}
			_ = client.SendPacket(jpCmd)
		}
	}
}

// handleGambleSlotMachineLeaveReq maneja PROTO_NC_GAMBLE_SLOTMACHINE_GAME_LEAVE_REQ (0xBCCA).
func (h *Handler) handleGambleSlotMachineLeaveReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok {
		return
	}
	h.releasePlayerSlotMachine(player)
	if banDur := h.casinoBanDuration(gambleGameTypeSlotMachine); banDur > 0 {
		player.CasinoBanUntil = time.Now().Add(banDur)
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_GAME_LEAVE_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

// countActiveSlotLines cuenta cuántas líneas (1..8) están activadas en los 4 bytes de SLOTMACHINE_BettingLine.
func countActiveSlotLines(mask uint32) uint16 {
	if mask == 0 {
		return 1
	}
	// En Zone.exe SMS_Start (0x0061F5E4..0x0061F5F5) los 4 bytes codifican flags de líneas apostadas.
	var cnt uint16
	for i := uint(0); i < 8; i++ {
		if (mask & (1 << i)) != 0 {
			cnt++
		}
	}
	if cnt == 0 {
		return 1
	}
	return cnt
}

// handleGambleSlotMachineStartReq maneja PROTO_NC_GAMBLE_SLOTMACHINE_START_REQ (0xBCCC).
// Máquina de estados SMS_Start (0x0061F540): exige State==0 -> pasa a State==1 tras descontar apuesta.
func (h *Handler) handleGambleSlotMachineStartReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 4 {
		return
	}
	bettingMask, _ := pkt.Reader.ReadUint32()

	var errCode uint16
	if player.CasinoSlotState != slotMachineStateIdle {
		errCode = 0x28d0 // Zone.exe SMS_Start (0x0061F5C8): giro ya en curso
	} else {
		betUnit := player.CasinoSlotBetUnit
		if betUnit == 0 {
			betUnit, _ = h.resolveSlotMachineNPCBetUnit(player, player.CasinoSlotNPCHandle)
			player.CasinoSlotBetUnit = betUnit
		}
		lines := countActiveSlotLines(bettingMask)
		totalBet := uint64(betUnit) * uint64(lines)

		player.moneyMu.Lock()
		if totalBet == 0 || player.CasinoCoins < totalBet {
			errCode = 0x28ce // Zone.exe sp_NC_GAMBLE_SLOTMACHINE_START_REQ: monedas insuficientes
		} else {
			player.CasinoCoins -= totalBet
			curCoins := player.CasinoCoins
			player.moneyMu.Unlock()

			if h.charRepo != nil {
				_ = h.charRepo.SubGambleCoin(player.Char.ID, int64(totalBet))
			}
			player.CasinoSlotState = slotMachineStateSpinning
			player.CasinoSlotBettingMask = bettingMask
			player.CasinoSlotTotalBet = uint16(totalBet)
			player.CasinoSlotPendingWin = 0
			player.CasinoSlotPendingWinLine = 0
			player.CasinoSlotPendingJP = false

			cCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD)
			cCmd.WriteUint64(curCoins)
			_ = client.SendPacket(cCmd)
			goto sendAck
		}
		player.moneyMu.Unlock()
	}

sendAck:
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_START_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)
}

// rollWeightedSlotCard sortea una carta (0..8) según GBSMCardRate.shn.
func (h *Handler) rollWeightedSlotCard() byte {
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil && h.dataStore.CasinoCatalog.SlotCardTotalWeight > 0 {
		cat := h.dataStore.CasinoCatalog
		target := uint32(rand.Int63n(int64(cat.SlotCardTotalWeight)))
		var acc uint32
		for _, cr := range cat.SlotCardRates {
			acc += uint32(cr.Rate)
			if target < acc {
				return byte(cr.Card)
			}
		}
	}
	return byte(rand.Intn(9))
}

// cardMatchesSlotGroup verifica si una carta pertenece al GroupID definido en GBSMGroup.shn.
func cardMatchesSlotGroup(cat *CasinoCatalog, groupID uint8, card byte) bool {
	if cat == nil {
		return false
	}
	for _, c := range cat.SlotGroupCards[groupID] {
		if c == card {
			return true
		}
	}
	return false
}

// resolveSlotJPRate consulta GBSMJPRate.shn para el contador global de giros.
func (h *Handler) resolveSlotJPRate(spinCount uint64) uint32 {
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
		for _, r := range h.dataStore.CasinoCatalog.SlotJPRates {
			if spinCount >= uint64(r.MinCount) && spinCount <= uint64(r.MaxCount) {
				return r.JPRate
			}
		}
	}
	return 0
}

// computeSlotSpinResult calcula el tablero 3x3 y premios usando TODAS las tablas GBSM*.shn.
func (h *Handler) computeSlotSpinResult(betUnit uint16, bettingMask uint32) ([9]byte, uint32, uint16, bool) {
	spinCount := atomic.AddUint64(&slotMachineSpinCounter, 1)
	var screen [9]byte
	for i := 0; i < 9; i++ {
		screen[i] = h.rollWeightedSlotCard()
	}

	var cat *CasinoCatalog
	if h.dataStore != nil {
		cat = h.dataStore.CasinoCatalog
	}

	var winCoins uint32
	var winLine uint16
	isJackpot := false

	// 1. Verificar GBSMAll.shn (las 9 casillas pertenecen al mismo GroupID)
	if cat != nil {
		for _, rule := range cat.SlotAllRules {
			allMatch := true
			for i := 0; i < 9; i++ {
				if !cardMatchesSlotGroup(cat, rule.GroupID, screen[i]) {
					allMatch = false
					break
				}
			}
			if allMatch && rule.Num > 0 {
				winCoins += uint32(betUnit) * uint32(rule.RatioAll)
				winLine = 0x00FF
				if rule.IsJP != 0 {
					jpProb := h.resolveSlotJPRate(spinCount)
					if jpProb > 0 && uint32(rand.Intn(10000)) < jpProb {
						isJackpot = true
					}
				}
				break
			}
		}
	}

	// 2. Verificar GBSMLine.shn sobre las 8 líneas activas (si no ganó All)
	if winCoins == 0 && cat != nil {
		for lineIdx, cells := range slotMachinePaylines {
			if bettingMask != 0 && (bettingMask&(1<<uint(lineIdx))) == 0 {
				continue
			}
			c0, c1, c2 := screen[cells[0]], screen[cells[1]], screen[cells[2]]
			var bestRatio uint16
			for _, rule := range cat.SlotLineRules {
				if cardMatchesSlotGroup(cat, rule.GroupID, c0) &&
					cardMatchesSlotGroup(cat, rule.GroupID, c1) &&
					cardMatchesSlotGroup(cat, rule.GroupID, c2) {
					// Verificar variedad mínima si rule.Num > 1 (ej. GroupID 10 con 2 o 3 cartas distintas)
					if rule.Num > 1 {
						uniq := map[byte]bool{c0: true, c1: true, c2: true}
						if len(uniq) < int(rule.Num) {
							continue
						}
					}
					if rule.RatioLine > bestRatio {
						bestRatio = rule.RatioLine
					}
				}
			}
			if bestRatio > 0 {
				winLine |= 1 << uint(lineIdx)
				winCoins += uint32(betUnit) * uint32(bestRatio)
			}
		}
	}

	// 3. Verificar GBSMCenter.shn (símbolo especial en casilla central índice 4)
	if cat != nil {
		for _, rule := range cat.SlotCenterRules {
			if cardMatchesSlotGroup(cat, rule.GroupID, screen[4]) {
				winLine |= 1 << 8
				winCoins += uint32(betUnit) * uint32(rule.RatioCenter)
			}
		}
	}

	return screen, winCoins, winLine, isJackpot
}

// handleGambleSlotMachineStopButtonReq maneja PROTO_NC_GAMBLE_SLOTMACHINE_STOPBUTTON_REQ (0xBCCE).
// SMS_StopButton (0x0061F6E0): exige State==1, calcula el spin UNA SOLA VEZ y devuelve 0xBCCF (13B).
func (h *Handler) handleGambleSlotMachineStopButtonReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok {
		return
	}
	if player.CasinoSlotState != slotMachineStateSpinning {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_STOPBUTTON_ACK)
		ack.WriteUint16(0x28d7) // Zone.exe SMS_StopButton (0x0061F770)
		var empty [9]byte
		ack.WriteBytes(empty[:])
		_ = client.SendPacket(ack)
		return
	}

	betUnit := player.CasinoSlotBetUnit
	if betUnit == 0 {
		betUnit = 10
	}
	screen, winCoins, winLine, isJackpot := h.computeSlotSpinResult(betUnit, player.CasinoSlotBettingMask)
	player.CasinoSlotPendingScreen = screen
	player.CasinoSlotPendingWin = winCoins
	player.CasinoSlotPendingWinLine = winLine
	player.CasinoSlotPendingJP = isJackpot
	player.CasinoSlotState = slotMachineStateWheelReady

	// PROTO_NC_GAMBLE_SLOTMACHINE_STOPBUTTON_ACK (0xBCCF): 2B op + 2B nError + 9B screen = 13B (0x0061EA6C)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_STOPBUTTON_ACK)
	ack.WriteUint16(0)
	ack.WriteBytes(screen[:])
	_ = client.SendPacket(ack)
}

// handleGambleSlotMachineWheelStopReq maneja PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_REQ (0xBCD0).
// SMS_WheelStop (0x0061F930): exige State==2, liquida el resultado cacheado, persiste en DB y resetea State=0.
func (h *Handler) handleGambleSlotMachineWheelStopReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok {
		return
	}
	if player.CasinoSlotState != slotMachineStateWheelReady {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_ACK)
		ack.WriteUint16(0x28d7) // Zone.exe SMS_WheelStop (0x0061F9AF)
		ack.WriteUint16(0)
		ack.WriteUint32(0)
		ack.WriteUint16(0)
		_ = client.SendPacket(ack)
		return
	}

	betUnit := player.CasinoSlotBetUnit
	if betUnit == 0 {
		betUnit = 10
	}
	totalBet := player.CasinoSlotTotalBet
	if totalBet == 0 {
		totalBet = betUnit
	}
	screen := player.CasinoSlotPendingScreen
	winCoins := player.CasinoSlotPendingWin
	winLine := player.CasinoSlotPendingWinLine
	isJackpot := player.CasinoSlotPendingJP

	// Resetear estado inmediatamente antes de acreditar (evita re-entrada / doble pago)
	player.CasinoSlotState = slotMachineStateIdle
	player.CasinoSlotPendingWin = 0
	player.CasinoSlotPendingWinLine = 0
	player.CasinoSlotPendingJP = false

	// Aplicar tasa de impuesto / ahorro de jackpot desde GBTaxRate.shn (GameType 26)
	jpSaveRate := 100
	if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
		if tr, okTax := h.dataStore.CasinoCatalog.TaxByGameType[gambleGameTypeSlotMachine]; okTax {
			if tr.TaxRate > 0 && winCoins > 0 {
				winCoins -= (winCoins * uint32(tr.TaxRate)) / 100
			}
			if tr.JPSave > 0 && tr.JPSaveRate > 0 {
				jpSaveRate = int(tr.JPSaveRate)
			}
		}
	}

	var curCoins uint64
	if winCoins > 0 && player.Char != nil {
		player.moneyMu.Lock()
		player.CasinoCoins += uint64(winCoins)
		curCoins = player.CasinoCoins
		player.moneyMu.Unlock()
		if h.charRepo != nil {
			_ = h.charRepo.AddGambleCoin(player.Char.ID, 0, int64(winCoins))
		}
	}

	// Formato compacto de 9 dígitos para usp_Gamble_setSlotMachineResult (in_sGameResult VARCHAR(10))
	var resBytes [9]byte
	for i := 0; i < 9; i++ {
		resBytes[i] = '0' + (screen[i] % 10)
	}
	if h.charRepo != nil && player.Char != nil {
		_ = h.charRepo.SetSlotMachineResult(player.Char.ID, int64(betUnit), byte(winLine&0xFF),
			string(resBytes[:]), winCoins > 0, int64(winCoins), isJackpot, jpSaveRate)
	}
	if h.gameLogDispatcher != nil && player.Char != nil {
		_ = h.gameLogDispatcher.EnqueueTypeI(5, player.Char.ID, "", player.Char.XPos, player.Char.YPos, 0, int(totalBet), int(winCoins))
	}

	// PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_ACK (0xBCD1): 2B op + 2B err + 2B bet + 4B win + 2B WinLine = 12B (0x0061EBE1)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WHEELSTOP_ACK)
	ack.WriteUint16(0)
	ack.WriteUint16(totalBet)
	ack.WriteUint32(winCoins)
	ack.WriteUint16(winLine)
	_ = client.SendPacket(ack)

	// Emitir animación/emoción de SlotMachine desde GBEventCode.shn (GameType 26)
	slotAni := uint32(3) // derrota
	if winCoins > 0 {
		slotAni = 0
		if isJackpot {
			slotAni = 2
		} else if winCoins >= uint32(totalBet)*5 {
			slotAni = 1
		}
	}
	if eCode := h.casinoEventCode(gambleGameTypeSlotMachine, slotAni); eCode > 0 && player.CurrentMap != nil {
		actCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_PLAYERACT_CMD)
		actCmd.WriteUint16(player.MapObjectID)
		actCmd.WriteUint32(eCode)
		player.CurrentMap.Broadcast(actCmd, 0)
	}

	if winCoins > 0 {
		cCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD)
		cCmd.WriteUint64(curCoins)
		_ = client.SendPacket(cCmd)

		if isJackpot && player.Char != nil {
			// Entregar premio extra de GBReward.shn si está configurado para SlotMachine
			if h.dataStore != nil && h.dataStore.CasinoCatalog != nil {
				for _, rw := range h.dataStore.CasinoCatalog.RewardsByGameType[gambleGameTypeSlotMachine] {
					if rw.ItemInx != "" && h.itemStore != nil {
						if info, okItem := h.itemStore.GetItemInfoByName(rw.ItemInx); okItem && info != nil && h.charRepo != nil {
							_ = h.charRepo.CreateItem(&database.Item{
								Owner:       player.Char.ID,
								StorageType: 9,
								Storage:     0,
								ItemID:      info.ID,
								Flags:       1,
							})
						}
					}
				}
			}
			if player.CurrentMap != nil {
				jpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_SOMEONE_GET_JACKPOT_CMD)
				writeFixedStr(jpCmd, player.Char.Name, 20)
				jpCmd.WriteUint64(uint64(winCoins))
				player.CurrentMap.Broadcast(jpCmd, 0)
			}
		}
	}
}

// handleGambleSlotMachineJackpotRankingReq maneja PROTO_NC_GAMBLE_SLOTMACHINE_JACKPOTRANKING_REQ (0xBCD9).
// SLOTMACHINE_JackPotRank = 24B (Charid 20B + WinCoin uint32) verificado en smjpr_PacketMake @ 0x0061FF80 y 0x0061EC60 (3 + 24*N).
func (h *Handler) handleGambleSlotMachineJackpotRankingReq(client *network.Client, pkt *protocol.Packet) {
	_, ok := h.getPlayer(client)
	if !ok {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_JACKPOTRANKING_ACK)
	if h.charRepo != nil {
		rows, _ := h.charRepo.GetJackpotRanking("SLOT", 10)
		if len(rows) > 50 {
			rows = rows[:50]
		}
		ack.WriteByte(uint8(len(rows)))
		for _, r := range rows {
			writeFixedStr(ack, r.CharName, 20)
			ack.WriteUint32(uint32(r.JackpotCoin))
		}
	} else {
		ack.WriteByte(0)
	}
	_ = client.SendPacket(ack)
}

// handleGambleSlotMachineWinRankingReq maneja PROTO_NC_GAMBLE_SLOTMACHINE_WINRANKING_REQ (0xBCDB).
// SLOTMACHINE_JackPotRank = 24B (Charid 20B + WinCoin uint32) verificado en go_SMS_PacketMake_WintRank @ 0x00624520 y 0x0061ED90 (3 + 24*N).
func (h *Handler) handleGambleSlotMachineWinRankingReq(client *network.Client, pkt *protocol.Packet) {
	_, ok := h.getPlayer(client)
	if !ok {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_WINRANKING_ACK)
	if h.charRepo != nil {
		rows, _ := h.charRepo.GetJackpotRanking("SLOT", 0)
		if len(rows) > 50 {
			rows = rows[:50]
		}
		ack.WriteByte(uint8(len(rows)))
		for _, r := range rows {
			writeFixedStr(ack, r.CharName, 20)
			ack.WriteUint32(uint32(r.JackpotCoin))
		}
	} else {
		ack.WriteByte(0)
	}
	_ = client.SendPacket(ack)
}

// ============================================================================
// Limpieza segura en desconexión y Warp (sin re-entrada de locks ni fugas)
// ============================================================================

func (h *Handler) removePlayerFromDiceTable(player *ZonePlayer, tbl *diceTaisaiTable, dept47 bool, refundBets bool) {
	if player == nil {
		return
	}
	var refunded uint64
	wasMember := false

	tbl.mu.Lock()
	if _, ok := tbl.Players[player.MapObjectID]; ok {
		delete(tbl.Players, player.MapObjectID)
		wasMember = true
	}
	if refundBets && player.Char != nil {
		for k, b := range tbl.Bets {
			if b.CharNo == player.Char.ID {
				refunded += uint64(b.Amount)
				delete(tbl.Bets, k)
			}
		}
	}
	tbl.mu.Unlock()

	if dept47 {
		player.CasinoGambleDiceJoined = false
	} else {
		player.CasinoDiceJoined = false
	}

	if refunded > 0 && player.Char != nil {
		player.moneyMu.Lock()
		if dept47 {
			player.CasinoCoins += refunded
		} else {
			player.Char.TCharacterState.Money += int64(refunded)
		}
		player.moneyMu.Unlock()
		if h.charRepo != nil {
			if dept47 {
				_ = h.charRepo.AddGambleCoin(player.Char.ID, 0, int64(refunded))
			} else {
				_ = h.charRepo.SaveCharMoney(player.Char.ID, player.Char.TCharacterState.Money)
			}
		}
	}

	if wasMember {
		op := protocol.PROTO_NC_DICE_TAISAI_GAME_LEAVE_CMD
		if dept47 {
			op = protocol.PROTO_NC_GAMBLE_DICE_TAISAI_GAME_LEAVE_CMD
		}
		cmd := protocol.NewPacketWriter(op)
		cmd.WriteByte(0)
		cmd.WriteUint16(player.MapObjectID)
		tbl.broadcast(cmd)
	}
}

func (h *Handler) releasePlayerSlotMachine(player *ZonePlayer) {
	if player == nil {
		return
	}
	npcHnd := player.CasinoSlotNPCHandle
	slotMachineSeats.mu.Lock()
	if occ, ok := slotMachineSeats.seats[npcHnd]; ok {
		for seat, ph := range occ {
			if ph == player.MapObjectID {
				delete(occ, seat)
			}
		}
		if len(occ) == 0 {
			delete(slotMachineSeats.seats, npcHnd)
		}
	}
	slotMachineSeats.mu.Unlock()

	player.CasinoSlotNPCHandle = 0
	player.CasinoSlotBetUnit = 0
	player.CasinoSlotState = slotMachineStateIdle
	player.CasinoSlotBettingMask = 0
	player.CasinoSlotTotalBet = 0
	player.CasinoSlotPendingWin = 0
	player.CasinoSlotPendingWinLine = 0
	player.CasinoSlotPendingJP = false

	if npcHnd > 0 && player.CurrentMap != nil {
		standCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_SLOTMACHINE_STAND_UP_CMD)
		standCmd.WriteUint16(player.MapObjectID)
		standCmd.WriteUint16(npcHnd)
		player.CurrentMap.Broadcast(standCmd, 0)
	}
}

// sendDiceTableBettingInfo envía el resumen de apuestas activas de la mesa al jugador recién ingresado.
func (h *Handler) sendDiceTableBettingInfo(client *network.Client, tbl *diceTaisaiTable, dept47 bool) {
	if client == nil || tbl == nil {
		return
	}
	tbl.mu.Lock()
	bets := make([]diceTaisaiBet, 0, len(tbl.Bets))
	for _, b := range tbl.Bets {
		bets = append(bets, b)
	}
	tbl.mu.Unlock()
	if len(bets) == 0 {
		return
	}
	op := protocol.PROTO_NC_DICE_TAISAI_GAME_BETTING_INFO_CMD
	if dept47 {
		op = protocol.PROTO_NC_GAMBLE_DICE_TAISAI_GAME_BETTING_INFO_CMD
	}
	pkt := protocol.NewPacketWriter(op)
	if len(bets) > 255 {
		bets = bets[:255]
	}
	pkt.WriteByte(uint8(len(bets)))
	for _, b := range bets {
		pkt.WriteUint16(b.Handle)
		writeDiceTaiSaiBetting(pkt, b.BetType, b.Amount)
	}
	_ = client.SendPacket(pkt)
}

// CleanupPlayerCasinoOnDisconnect libera mesas de dados, reembolsa apuestas sin resolver,
// limpia elegibilidad en BelongDice y suelta SlotMachine.
func (h *Handler) CleanupPlayerCasinoOnDisconnect(player *ZonePlayer) {
	if player == nil {
		return
	}
	h.removePlayerFromDiceTable(player, miniHouseDiceTable, false, true)
	h.removePlayerFromDiceTable(player, gambleDiceTable, true, true)
	h.releasePlayerSlotMachine(player)
	if player.Char != nil {
		belongDiceSessions.mu.Lock()
		for _, sess := range belongDiceSessions.sessions {
			delete(sess.Eligible, player.Char.ID)
		}
		belongDiceSessions.mu.Unlock()
	}
}

// CleanupPlayerCasinoOnWarp limpia participación en mesas/slots al cambiar de mapa.
func (h *Handler) CleanupPlayerCasinoOnWarp(player *ZonePlayer) {
	h.CleanupPlayerCasinoOnDisconnect(player)
}
