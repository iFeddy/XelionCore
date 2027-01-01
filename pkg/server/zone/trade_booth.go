package zone

import (
	"encoding/binary"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// lockTwoPlayersMoney bloquea los mutex de dinero/ítems de dos jugadores en orden determinístico por Char.ID
// para evitar deadlocks en operaciones concurrentes (Trade / Booth).
func lockTwoPlayersMoney(a, b *ZonePlayer) func() {
	if a == nil && b == nil {
		return func() {}
	}
	if a == nil {
		b.moneyMu.Lock()
		return func() { b.moneyMu.Unlock() }
	}
	if b == nil || a == b {
		a.moneyMu.Lock()
		return func() { a.moneyMu.Unlock() }
	}
	if a.Char != nil && b.Char != nil && a.Char.ID > b.Char.ID {
		a, b = b, a
	}
	a.moneyMu.Lock()
	b.moneyMu.Lock()
	return func() {
		b.moneyMu.Unlock()
		a.moneyMu.Unlock()
	}
}

// === Dept 19: SafeTrade (`NC_TRADE`) ===

const maxTradeBoardSlots = 12

type TradeBoardSlot struct {
	Occupied  bool
	InvenSlot uint8
	ItemKey   int64
	ItemID    uint16
	Lot       uint32
}

type SafeTradeSide struct {
	CharID   int
	Handle   uint16
	Cen      uint64
	Locked   bool
	Decided  bool
	Board    [maxTradeBoardSlots]TradeBoardSlot
}

type SafeTradeSession struct {
	mu       sync.Mutex
	SideA    *SafeTradeSide
	SideB    *SafeTradeSide
	Finished bool
}

func (s *SafeTradeSession) getSides(charID int) (mine, peer *SafeTradeSide) {
	if s.SideA.CharID == charID {
		return s.SideA, s.SideB
	}
	return s.SideB, s.SideA
}

func (s *SafeTradeSession) unlockBoth(h *Handler, pA, pB *ZonePlayer) {
	s.SideA.Locked = false
	s.SideA.Decided = false
	s.SideB.Locked = false
	s.SideB.Decided = false
	if pA != nil && pA.Client != nil {
		_ = pA.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_BOARDUNLOCK_CMD))
		_ = pA.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_OPPOSITBOARDUNLOCK_CMD))
	}
	if pB != nil && pB.Client != nil {
		_ = pB.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_BOARDUNLOCK_CMD))
		_ = pB.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_OPPOSITBOARDUNLOCK_CMD))
	}
}

func (h *Handler) findPlayerByHandle(handle uint16) *ZonePlayer {
	if handle == 0 {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, p := range h.players {
		if p != nil && p.MapObjectID == handle {
			return p
		}
	}
	return nil
}

func (h *Handler) findPlayerByCharID(charID int) *ZonePlayer {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, p := range h.players {
		if p != nil && p.Char != nil && p.Char.ID == charID {
			return p
		}
	}
	return nil
}

func (h *Handler) inRangeSq(a, b *ZonePlayer, maxSq int64) bool {
	if a == nil || b == nil || a.Char == nil || b.Char == nil || a.CurrentMap == nil || a.CurrentMap != b.CurrentMap {
		return false
	}
	dx := int64(a.Char.XPos) - int64(b.Char.XPos)
	dy := int64(a.Char.YPos) - int64(b.Char.YPos)
	return dx*dx+dy*dy <= maxSq
}

func sendTradeErrPacket(client *network.Client, op uint16, errCode uint16) {
	if client == nil {
		return
	}
	pw := protocol.NewPacketWriter(op)
	pw.WriteUint16(errCode)
	_ = client.SendPacket(pw)
}

// 1. 0x4C01 PROTO_NC_TRADE_PROPOSE_REQ
// Verificado en Zone.exe sp_NC_TRADE_PROPOSE_REQ (0x005925A0):
// bitmask 0x46 -> 0x06C1, self/mapa/estado inválido -> 0x06C2, distancia>1000 -> 0x06C3, sin objetivo -> 0x06C8, objetivo ocupado/booth/muerto -> 0x06CA.
func (h *Handler) handleTradeProposeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	targetHandle, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	if !checkItemStateMask(player, 0x46) {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_PROPOSENO_ACK, 0x06C1)
		return
	}
	if player.ActiveTrade != nil || player.ActiveBooth != nil || !CanMapTrade(player.CurrentMap) {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_PROPOSENO_ACK, 0x06C2)
		return
	}
	if targetHandle == player.MapObjectID {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_PROPOSENO_ACK, 0x06C2)
		return
	}
	target := h.findPlayerByHandle(targetHandle)
	if target == nil || target.Char == nil || target.Client == nil {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_PROPOSENO_ACK, 0x06C8)
		return
	}
	if !h.inRangeSq(player, target, 1000000) {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_PROPOSENO_ACK, 0x06C3)
		return
	}
	if target.ActiveTrade != nil || target.ActiveBooth != nil || target.PendingTradeFrom != 0 || !checkItemStateMask(target, 0x46) {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_PROPOSENO_ACK, 0x06CA)
		return
	}
	target.PendingTradeFrom = player.MapObjectID
	ask := protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_PROPOSE_ASK_REQ)
	ask.WriteUint16(player.MapObjectID)
	_ = target.Client.SendPacket(ask)
}

// 2. 0x4C03 PROTO_NC_TRADE_PROPOSE_ASKNO_ACK
func (h *Handler) handleTradeProposeAskNoAck(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	proposer := h.findPlayerByHandle(player.PendingTradeFrom)
	player.PendingTradeFrom = 0
	if proposer != nil && proposer.Client != nil {
		sendTradeErrPacket(proposer.Client, protocol.PROTO_NC_TRADE_PROPOSENO_ACK, 0x06C7)
	}
}

// 3. 0x4C06 PROTO_NC_TRADE_PROPOSEYES_ACK
func (h *Handler) handleTradeProposeYesAck(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	proposer := h.findPlayerByHandle(player.PendingTradeFrom)
	player.PendingTradeFrom = 0
	if proposer == nil || proposer.Char == nil || proposer.Client == nil ||
		proposer.ActiveTrade != nil || player.ActiveTrade != nil ||
		proposer.ActiveBooth != nil || player.ActiveBooth != nil ||
		!checkItemStateMask(player, 0x46) || !checkItemStateMask(proposer, 0x46) ||
		!CanMapTrade(player.CurrentMap) || !CanMapTrade(proposer.CurrentMap) {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_PROPOSENO_ACK, 0x06C8)
		return
	}
	if !h.inRangeSq(player, proposer, 1000000) {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_PROPOSENO_ACK, 0x06C3)
		return
	}

	sess := &SafeTradeSession{
		SideA: &SafeTradeSide{CharID: proposer.Char.ID, Handle: proposer.MapObjectID},
		SideB: &SafeTradeSide{CharID: player.Char.ID, Handle: player.MapObjectID},
	}
	proposer.ActiveTrade = sess
	player.ActiveTrade = sess
	if proposer.OnDeath == nil {
		proposer.OnDeath = h.onPlayerDied
	}
	if player.OnDeath == nil {
		player.OnDeath = h.onPlayerDied
	}

	_ = proposer.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_PROPOSE_ASKYES_ACK))

	startA := protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_START_CMD)
	startA.WriteUint16(player.MapObjectID)
	_ = proposer.Client.SendPacket(startA)

	startB := protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_START_CMD)
	startB.WriteUint16(proposer.MapObjectID)
	_ = player.Client.SendPacket(startB)
}

// 4. 0x4C07 PROTO_NC_TRADE_PROPOSE_CANCEL_CMD
func (h *Handler) handleTradeProposeCancelCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	// Limpiar propuestas entrantes hacia el jugador que cancela
	h.mu.RLock()
	for _, other := range h.players {
		if other != nil && other.PendingTradeFrom == player.MapObjectID {
			other.PendingTradeFrom = 0
			if other.Client != nil {
				_ = other.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_PROPOSE_CANCELED_CMD))
			}
		}
	}
	h.mu.RUnlock()
}

func (h *Handler) clearPendingTradeProposals(player *ZonePlayer) {
	if player == nil {
		return
	}
	player.PendingTradeFrom = 0
	h.mu.RLock()
	for _, other := range h.players {
		if other != nil && other.PendingTradeFrom == player.MapObjectID {
			other.PendingTradeFrom = 0
			if other.Client != nil {
				_ = other.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_PROPOSE_CANCELED_CMD))
			}
		}
	}
	h.mu.RUnlock()
}

func (h *Handler) onPlayerDied(player *ZonePlayer) {
	if player == nil {
		return
	}
	h.clearPendingTradeProposals(player)
	h.cancelTradeSession(player)
	h.closePlayerBooth(player)
}

func (h *Handler) cancelTradeSession(player *ZonePlayer) {
	if player == nil || player.Char == nil || player.ActiveTrade == nil {
		return
	}
	sess := player.ActiveTrade
	sess.mu.Lock()
	if sess.Finished {
		sess.mu.Unlock()
		return
	}
	sess.Finished = true
	_, peerSide := sess.getSides(player.Char.ID)
	sess.mu.Unlock()

	player.ActiveTrade = nil
	if peerSide != nil {
		if peer := h.findPlayerByCharID(peerSide.CharID); peer != nil {
			peer.ActiveTrade = nil
			if peer.Client != nil {
				_ = peer.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_CANCEL_CMD))
			}
		}
	}
	if player.Client != nil {
		_ = player.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_CANCEL_ACK))
	}
}

// 5. 0x4C0A PROTO_NC_TRADE_CANCEL_REQ & 0x200B PROTO_NC_ACT_ENDOFTRADE_CMD
func (h *Handler) handleTradeCancelReq(client *network.Client, pkt *protocol.Packet) {
	if player, ok := h.getPlayer(client); ok {
		h.cancelTradeSession(player)
	}
}

func (h *Handler) handleEndOfTradeCmd(client *network.Client, pkt *protocol.Packet) {
	if player, ok := h.getPlayer(client); ok && player != nil {
		if player.ActiveTrade != nil {
			h.cancelTradeSession(player)
		}
		h.resetPlayerNPCState(player)
	}
}

// 6. 0x4C0D PROTO_NC_TRADE_UPBOARD_REQ
// Verificado en Zone.exe sp_NC_TRADE_UPBOARD_REQ (0x00595280):
// errores PROTO_NC_TRADE_UPBOARDFAIL_ACK (0x4C0E): estado 0x0842, faltante 0x0843, slot lleno 0x0844, duplicado 0x0846, NoTrade/Ligado 0x0851; distancia>1000 -> sp_tradebreak.
func (h *Handler) handleTradeUpboardReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	if player.ActiveTrade == nil || player.State == 3 || player.State == 5 {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_UPBOARDFAIL_ACK, 0x0842)
		return
	}
	slotInven, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}

	sess := player.ActiveTrade
	sess.mu.Lock()
	if sess.Finished {
		sess.mu.Unlock()
		return
	}
	mine, peerSide := sess.getSides(player.Char.ID)
	peer := h.findPlayerByCharID(peerSide.CharID)
	if !h.inRangeSq(player, peer, 1000000) {
		sess.mu.Unlock()
		h.cancelTradeSession(player)
		return
	}
	// Zone.exe sp_NC_TRADE_UPBOARD_REQ (0x005953A3..0x005953CB): prohibido modificar el tablero estando bloqueado -> 0x0843
	if mine.Locked {
		sess.mu.Unlock()
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_UPBOARDFAIL_ACK, 0x0843)
		return
	}

	it := h.findItemAt(player.Char.ID, 9, int16(slotInven))
	if it == nil {
		sess.mu.Unlock()
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_UPBOARDFAIL_ACK, 0x0843)
		return
	}
	if h.getBelongRule(it.ItemID).NoTrade || h.isItemBound(it) || h.IsPetItemSummoned(player, it.ItemKey) || h.isChargedItemDuringUse(it) {
		sess.mu.Unlock()
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_UPBOARDFAIL_ACK, 0x0851)
		return
	}

	freeBoard := -1
	for i := 0; i < maxTradeBoardSlots; i++ {
		if mine.Board[i].Occupied && mine.Board[i].ItemKey == it.ItemKey {
			sess.mu.Unlock()
			sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_UPBOARDFAIL_ACK, 0x0846)
			return
		}
		if !mine.Board[i].Occupied && freeBoard < 0 {
			freeBoard = i
		}
	}
	if freeBoard < 0 {
		sess.mu.Unlock()
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_UPBOARDFAIL_ACK, 0x0844)
		return
	}

	lot := uint32(it.Flags)
	if lot == 0 {
		lot = 1
	}
	mine.Board[freeBoard] = TradeBoardSlot{
		Occupied:  true,
		InvenSlot: slotInven,
		ItemKey:   it.ItemKey,
		ItemID:    it.ItemID,
		Lot:       lot,
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_UPBOARD_ACK)
	ack.WriteByte(slotInven)
	ack.WriteByte(byte(freeBoard))
	_ = client.SendPacket(ack)

	if peer != nil && peer.Client != nil {
		// Zone.exe 0x00595610: PROTO_NC_TRADE_OPPOSITUPBOARD_CMD = slotboard(1B) + iti_fill2buffer_union(itemid+attr)
		opp := protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_OPPOSITUPBOARD_CMD)
		opp.WriteByte(byte(freeBoard))
		opp.WriteBytes(h.buildItemInlineAttr(it))
		_ = peer.Client.SendPacket(opp)
	}
	sess.unlockBoth(h, player, peer)
	sess.mu.Unlock()
}

// 7. 0x4C11 PROTO_NC_TRADE_DOWNBOARD_REQ
func (h *Handler) handleTradeDownboardReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	if player.ActiveTrade == nil || player.State == 3 || player.State == 5 {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_DOWNBOARDFAIL_ACK, 0x0842)
		return
	}
	slotBoard, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}

	sess := player.ActiveTrade
	sess.mu.Lock()
	if sess.Finished {
		sess.mu.Unlock()
		return
	}
	mine, peerSide := sess.getSides(player.Char.ID)
	peer := h.findPlayerByCharID(peerSide.CharID)
	if !h.inRangeSq(player, peer, 1000000) {
		sess.mu.Unlock()
		h.cancelTradeSession(player)
		return
	}
	if mine.Locked {
		sess.mu.Unlock()
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_DOWNBOARDFAIL_ACK, 0x0843)
		return
	}
	if int(slotBoard) >= maxTradeBoardSlots {
		sess.mu.Unlock()
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_DOWNBOARDFAIL_ACK, 0x0843)
		return
	}
	if !mine.Board[slotBoard].Occupied {
		sess.mu.Unlock()
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_DOWNBOARDFAIL_ACK, 0x0847)
		return
	}
	mine.Board[slotBoard] = TradeBoardSlot{}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_DOWNBOARD_ACK)
	ack.WriteByte(slotBoard)
	_ = client.SendPacket(ack)

	if peer != nil && peer.Client != nil {
		opp := protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_OPPOSITDOWNBOARD_CMD)
		opp.WriteByte(slotBoard)
		_ = peer.Client.SendPacket(opp)
	}
	sess.unlockBoth(h, player, peer)
	sess.mu.Unlock()
}

// 8. 0x4C15 PROTO_NC_TRADE_CENBOARDING_REQ
func (h *Handler) handleTradeCenBoardingReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	if player.ActiveTrade == nil || player.State == 3 || player.State == 5 {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_CENBOARDINGFAIL_ACK, 0x0842)
		return
	}
	cen, err := pkt.Reader.ReadUint64()
	if err != nil {
		return
	}

	sess := player.ActiveTrade
	sess.mu.Lock()
	if sess.Finished {
		sess.mu.Unlock()
		return
	}
	mine, peerSide := sess.getSides(player.Char.ID)
	peer := h.findPlayerByCharID(peerSide.CharID)
	if !h.inRangeSq(player, peer, 1000000) {
		sess.mu.Unlock()
		h.cancelTradeSession(player)
		return
	}
	// Zone.exe sp_NC_TRADE_CENBOARDING_REQ (0x005937DB..0x005937EA): prohibido modificar Cen estando bloqueado -> 0x0843
	if mine.Locked {
		sess.mu.Unlock()
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_CENBOARDINGFAIL_ACK, 0x0843)
		return
	}
	if player.Char.TCharacterState.Money < 0 || uint64(player.Char.TCharacterState.Money) < cen {
		sess.mu.Unlock()
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_CENBOARDINGFAIL_ACK, 0x0848)
		return
	}

	mine.Cen = cen

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_CENBOARDING_ACK)
	ack.WriteUint64(cen)
	_ = client.SendPacket(ack)

	if peer != nil && peer.Client != nil {
		opp := protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_OPPOSITCENBOARDING_CMD)
		opp.WriteUint64(cen)
		_ = peer.Client.SendPacket(opp)
	}
	sess.unlockBoth(h, player, peer)
	sess.mu.Unlock()
}

// 9. 0x4C19 PROTO_NC_TRADE_BOARDLOCK_REQ
func (h *Handler) handleTradeBoardLockReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}
	if player.ActiveTrade == nil || player.State == 3 || player.State == 5 {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_BOARDLOCKFAIL_ACK, 0x0842)
		return
	}
	sess := player.ActiveTrade
	sess.mu.Lock()
	if sess.Finished {
		sess.mu.Unlock()
		return
	}
	mine, peerSide := sess.getSides(player.Char.ID)
	peer := h.findPlayerByCharID(peerSide.CharID)
	if !h.inRangeSq(player, peer, 1000000) {
		sess.mu.Unlock()
		h.cancelTradeSession(player)
		return
	}
	// Zone.exe sp_NC_TRADE_BOARDLOCK_REQ (0x00593A04..0x00593A20): rechazar si ya está bloqueado
	if mine.Locked {
		sess.mu.Unlock()
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_BOARDLOCKFAIL_ACK, 0x0842)
		return
	}
	mine.Locked = true

	_ = client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_BOARDLOCK_ACK))
	if peer != nil && peer.Client != nil {
		_ = peer.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_OPPOSITBOARDLOCK_CMD))
	}
	sess.mu.Unlock()
}

// 10. 0x4C1F PROTO_NC_TRADE_DECIDE_REQ — intercambio atómico libre de duplicación
func (h *Handler) handleTradeDecideReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	if player.ActiveTrade == nil || player.State == 3 || player.State == 5 {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_DECIDEFAIL_ACK, 0x0842)
		return
	}
	sess := player.ActiveTrade
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.Finished {
		return
	}
	mine, peerSide := sess.getSides(player.Char.ID)
	peer := h.findPlayerByCharID(peerSide.CharID)
	if !h.inRangeSq(player, peer, 1000000) {
		sess.Finished = true
		player.ActiveTrade = nil
		if peer != nil {
			peer.ActiveTrade = nil
			if peer.Client != nil {
				_ = peer.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_CANCEL_CMD))
			}
		}
		if player.Client != nil {
			_ = player.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_CANCEL_ACK))
		}
		return
	}
	if !mine.Locked {
		sendTradeErrPacket(client, protocol.PROTO_NC_TRADE_DECIDEFAIL_ACK, 0x084A)
		return
	}
	mine.Decided = true
	_ = client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_DECIDE_ACK))

	if peer != nil && peer.Client != nil {
		_ = peer.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_OPPOSITDECIDE_CMD))
	}

	if !peerSide.Locked || !peerSide.Decided || peer == nil || peer.Char == nil {
		return
	}

	// Ambos jugadores bloquearon y confirmaron: validar inventario, distancia, Cen e ítems anti-duplicación
	pA := h.findPlayerByCharID(sess.SideA.CharID)
	pB := h.findPlayerByCharID(sess.SideB.CharID)
	unlockMoney := lockTwoPlayersMoney(pA, pB)
	defer unlockMoney()

	if pA == nil || pB == nil || pA.Char == nil || pB.Char == nil ||
		!h.inRangeSq(pA, pB, 1000000) ||
		pA.Char.TCharacterState.Money < 0 || pB.Char.TCharacterState.Money < 0 ||
		sess.SideA.Cen > uint64(math.MaxInt64) || sess.SideB.Cen > uint64(math.MaxInt64) ||
		uint64(pA.Char.TCharacterState.Money) < sess.SideA.Cen ||
		uint64(pB.Char.TCharacterState.Money) < sess.SideB.Cen ||
		pA.Char.TCharacterState.Money-int64(sess.SideA.Cen) > math.MaxInt64-int64(sess.SideB.Cen) ||
		pB.Char.TCharacterState.Money-int64(sess.SideB.Cen) > math.MaxInt64-int64(sess.SideA.Cen) {
		sess.Finished = true
		if pA != nil {
			pA.ActiveTrade = nil
			_ = pA.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_TRADEFAIL_CMD))
		}
		if pB != nil {
			pB.ActiveTrade = nil
			_ = pB.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_TRADEFAIL_CMD))
		}
		return
	}

	itemsFromA, okA := h.collectValidatedTradeItems(pA, &sess.SideA.Board)
	itemsFromB, okB := h.collectValidatedTradeItems(pB, &sess.SideB.Board)
	if !okA || !okB {
		sess.Finished = true
		pA.ActiveTrade = nil
		pB.ActiveTrade = nil
		_ = pA.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_TRADEFAIL_CMD))
		_ = pB.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_TRADEFAIL_CMD))
		return
	}
	freeA := h.listFreeInvenSlots(pA.Char.ID, len(itemsFromB)+len(itemsFromA))
	freeB := h.listFreeInvenSlots(pB.Char.ID, len(itemsFromA)+len(itemsFromB))

	if len(freeA) < len(itemsFromB) || len(freeB) < len(itemsFromA) {
		sess.Finished = true
		pA.ActiveTrade = nil
		pB.ActiveTrade = nil
		_ = pA.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_TRADEFAIL_CMD))
		_ = pB.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_TRADEFAIL_CMD))
		return
	}

	// Ejecutar transferencias atómicas con rollback completo si falla cualquier ítem intermedio
	type movedRecord struct {
		it        *database.Item
		origOwner int
		origSlot  int16
		newOwner  int
		newSlot   int16
		fromP     *ZonePlayer
		toP       *ZonePlayer
	}
	var moved []movedRecord
	rollbackMoved := func() {
		for i := len(moved) - 1; i >= 0; i-- {
			m := moved[i]
			_ = h.charRepo.SafeTradeAll(m.origOwner, m.newOwner, 0, m.it.ItemKey, 9, m.origSlot)
		}
		sess.Finished = true
		pA.ActiveTrade = nil
		pB.ActiveTrade = nil
		_ = pA.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_TRADEFAIL_CMD))
		_ = pB.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_TRADEFAIL_CMD))
	}

	for i, it := range itemsFromA {
		dstSlot := freeB[i]
		if err := h.charRepo.SafeTradeAll(pB.Char.ID, pA.Char.ID, 0, it.ItemKey, 9, dstSlot); err != nil {
			rollbackMoved()
			return
		}
		moved = append(moved, movedRecord{
			it: it, origOwner: pA.Char.ID, origSlot: it.Storage,
			newOwner: pB.Char.ID, newSlot: dstSlot, fromP: pA, toP: pB,
		})
	}
	for i, it := range itemsFromB {
		dstSlot := freeA[i]
		if err := h.charRepo.SafeTradeAll(pA.Char.ID, pB.Char.ID, 0, it.ItemKey, 9, dstSlot); err != nil {
			rollbackMoved()
			return
		}
		moved = append(moved, movedRecord{
			it: it, origOwner: pB.Char.ID, origSlot: it.Storage,
			newOwner: pA.Char.ID, newSlot: dstSlot, fromP: pB, toP: pA,
		})
	}

	// Todas las transferencias DB tuvieron éxito: aplicar cambios en RAM y notificar UI
	for _, m := range moved {
		m.it.Owner = m.newOwner
		m.it.Storage = m.newSlot
		h.sendCellChangeFull(m.fromP.Client, 9, m.origSlot, nil, 0xFFFF)
		h.sendCellChangeFull(m.toP.Client, 9, m.newSlot, m.it, 0xFFFF)
	}

	// Transferir Cen neta
	if sess.SideA.Cen > 0 || sess.SideB.Cen > 0 {
		pA.Char.TCharacterState.Money = pA.Char.TCharacterState.Money - int64(sess.SideA.Cen) + int64(sess.SideB.Cen)
		pB.Char.TCharacterState.Money = pB.Char.TCharacterState.Money - int64(sess.SideB.Cen) + int64(sess.SideA.Cen)
		h.syncPlayerMoney(pA)
		h.syncPlayerMoney(pB)
	}

	sess.Finished = true
	pA.ActiveTrade = nil
	pB.ActiveTrade = nil
	_ = pA.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_TRADECOMPLETE_CMD))
	_ = pB.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_TRADECOMPLETE_CMD))

	if h.gameLogDispatcher != nil && pA.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType4(1, pA.Char.ID, pA.CurrentMap.MapID, pA.Char.XPos, pA.Char.YPos, 0, pB.Char.ID, int(sess.SideA.Cen), len(itemsFromA))
		h.gameLogDispatcher.EnqueueType4(1, pB.Char.ID, pA.CurrentMap.MapID, pB.Char.XPos, pB.Char.YPos, 0, pA.Char.ID, int(sess.SideB.Cen), len(itemsFromB))
	}
}

func (h *Handler) collectValidatedTradeItems(player *ZonePlayer, board *[maxTradeBoardSlots]TradeBoardSlot) ([]*database.Item, bool) {
	var out []*database.Item
	for _, slot := range board {
		if !slot.Occupied {
			continue
		}
		it := h.findItemAt(player.Char.ID, 9, int16(slot.InvenSlot))
		if it == nil || it.ItemKey != slot.ItemKey {
			return nil, false
		}
		curLot := uint32(it.Flags)
		if curLot == 0 {
			curLot = 1
		}
		if curLot != slot.Lot {
			return nil, false
		}
		if h.getBelongRule(it.ItemID).NoTrade || h.isItemBound(it) || h.IsPetItemSummoned(player, it.ItemKey) || h.isChargedItemDuringUse(it) {
			return nil, false
		}
		out = append(out, it)
	}
	return out, true
}

func (h *Handler) listFreeInvenSlots(charID int, limit int) []int16 {
	items, _ := h.charRepo.GetCharacterItems(charID)
	used := make(map[int16]bool)
	for _, it := range items {
		if it != nil && it.StorageType == 9 {
			used[it.Storage] = true
		}
	}
	maxSlots := h.charBagMaxSlots(charID, 9)
	var out []int16
	for s := int16(0); s < maxSlots && len(out) < limit; s++ {
		if !used[s] {
			out = append(out, s)
		}
	}
	return out
}

// === Dept 26: Tiendas Personales / Kioscos (`NC_BOOTH`) ===

type BoothItemSlot struct {
	BoothSlot  uint8
	InvenSlot  uint8
	ItemKey    int64
	ItemID     uint16
	UnitCost   uint64
	Lot        uint16
	ItemHandle uint32
}

type PlayerBooth struct {
	mu          sync.Mutex
	OwnerHandle uint16
	OwnerCharID int
	IsSell      bool
	Signboard   [30]byte
	Slots       map[uint8]*BoothItemSlot
}

// 1. 0x6801 PROTO_NC_BOOTH_OPEN_REQ
// Verificado en Zone.exe sp_NC_BOOTH_OPEN_REQ (0x0058E900):
// errores PROTO_NC_BOOTH_OPEN_ACK (0x6802): estado 0x0A42, ítem faltante 0x0A43, NoTrade/Ligado 0x0A44, cerca de otro booth (<400u) 0x0A53; éxito 0x0A41.
func (h *Handler) handleBoothOpenReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || player.CurrentMap == nil {
		return
	}
	sendOpenAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_OPEN_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}
	if !checkItemStateMask(player, 0x26) || player.ActiveTrade != nil || player.ActiveBooth != nil || !CanMapBooth(player.CurrentMap) {
		sendOpenAck(0x0A42)
		return
	}
	signBytes, err := pkt.Reader.ReadBytes(30)
	if err != nil {
		return
	}
	flag, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	// Distancia mínima oficial a NPCs y a otros kioscos/tiendas en el mismo mapa (Zone.exe 0x58EA8C: push 0x190 = 400u -> 0x0A53)
	tooClose := false
	px, py := player.GetPosition()
	player.CurrentMap.mu.RLock()
	for _, npc := range player.CurrentMap.npcs {
		dx := int64(px) - int64(npc.X)
		dy := int64(py) - int64(npc.Y)
		if dx*dx+dy*dy < 400*400 {
			tooClose = true
			break
		}
	}
	player.CurrentMap.mu.RUnlock()
	if !tooClose {
		h.mu.RLock()
		for _, other := range h.players {
			if other != nil && other != player && (other.ActiveBooth != nil || other.State == 4) && other.CurrentMap == player.CurrentMap {
				if h.inRangeSq(player, other, 400*400-1) {
					tooClose = true
					break
				}
			}
		}
		h.mu.RUnlock()
	}
	if tooClose {
		sendOpenAck(0x0A53)
		return
	}

	isSell := (flag & 0x01) != 0
	numItems := int(flag >> 1)
	if numItems == 0 || numItems > 18 {
		sendOpenAck(0x0A43)
		return
	}

	booth := &PlayerBooth{
		OwnerHandle: player.MapObjectID,
		OwnerCharID: player.Char.ID,
		IsSell:      isSell,
		Slots:       make(map[uint8]*BoothItemSlot),
	}
	copy(booth.Signboard[:], signBytes)

	seenInvSlots := make(map[uint8]bool, numItems)
	seenBoothSlots := make(map[uint8]bool, numItems)
	var totalBuyCost uint64
	for i := 0; i < numItems; i++ {
		invSlot, err := pkt.Reader.ReadByte()
		if err != nil {
			sendOpenAck(0x0A43)
			return
		}
		boothSlot, err := pkt.Reader.ReadByte()
		if err != nil {
			sendOpenAck(0x0A43)
			return
		}
		unitCost, err := pkt.Reader.ReadUint64()
		if err != nil {
			sendOpenAck(0x0A43)
			return
		}
		lot, err := pkt.Reader.ReadUint16()
		if err != nil {
			sendOpenAck(0x0A43)
			return
		}
		if boothSlot >= 18 || seenBoothSlots[boothSlot] {
			sendOpenAck(0x0A43)
			return
		}
		seenBoothSlots[boothSlot] = true
		if lot == 0 {
			lot = 1
		}
		if unitCost > uint64(math.MaxInt64)/uint64(lot) {
			sendOpenAck(0x0A42)
			return
		}
		entry := &BoothItemSlot{
			BoothSlot:  boothSlot,
			InvenSlot:  invSlot,
			UnitCost:   unitCost,
			Lot:        lot,
			ItemHandle: (uint32(player.MapObjectID) << 16) | uint32(boothSlot),
		}
		if isSell {
			if seenInvSlots[invSlot] {
				sendOpenAck(0x0A43)
				return
			}
			it := h.findItemAt(player.Char.ID, 9, int16(invSlot))
			if it == nil {
				sendOpenAck(0x0A43)
				return
			}
			curLot := uint32(it.Flags)
			if curLot == 0 {
				curLot = 1
			}
			// En Zone.exe (0x0058EB6B), para tiendas de venta (isSell=true) el campo totallot del cliente
			// no se usa (puede traer basura de stack); siempre se vende el stack completo del invSlot.
			if curLot > math.MaxUint16 {
				curLot = math.MaxUint16
			}
			entry.Lot = uint16(curLot)
			if h.getBelongRule(it.ItemID).NoTrade || h.isItemBound(it) || h.IsPetItemSummoned(player, it.ItemKey) || h.isChargedItemDuringUse(it) {
				sendOpenAck(0x0A44)
				return
			}
			seenInvSlots[invSlot] = true
			entry.ItemKey = it.ItemKey
			entry.ItemID = it.ItemID
		} else {
			// Modo Compra: invSlot referencia el ítem muestra en inventario del comprador (Zone.exe StreetBoothBuy)
			it := h.findItemAt(player.Char.ID, 9, int16(invSlot))
			if it == nil {
				sendOpenAck(0x0A43)
				return
			}
			if h.getBelongRule(it.ItemID).NoTrade || h.isItemBound(it) {
				sendOpenAck(0x0A44)
				return
			}
			lineCost := unitCost * uint64(lot)
			if totalBuyCost > uint64(math.MaxInt64)-lineCost {
				sendOpenAck(0x0A42)
				return
			}
			totalBuyCost += lineCost
			entry.ItemID = it.ItemID
		}
		booth.Slots[boothSlot] = entry
	}
	if !isSell {
		if player.Char.TCharacterState.Money < 0 || uint64(player.Char.TCharacterState.Money) < totalBuyCost {
			sendOpenAck(0x0A59)
			return
		}
		if len(h.listFreeInvenSlots(player.Char.ID, numItems)) < 1 {
			sendOpenAck(0x0203)
			return
		}
	}

	player.ActiveBooth = booth
	player.State = 5 // Vendor
	if player.OnDeath == nil {
		player.OnDeath = h.onPlayerDied
	}

	sendOpenAck(0x0A41)

	tentHandle := h.resolveActiveMiniHouseHandle(player)
	player.TentID = tentHandle
	broad := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_SOMEONEOPEN_CMD)
	broad.WriteUint16(player.MapObjectID)
	broad.WriteUint16(tentHandle)
	broad.WriteUint32(0xFFFFFFFF)
	broad.WriteUint32(0xFFFFFFFF)
	broad.WriteUint16(0xFFFF)
	if isSell {
		broad.WriteByte(1)
	} else {
		broad.WriteByte(0)
	}
	broad.WriteBytes(booth.Signboard[:])
	player.CurrentMap.Broadcast(broad, 0)
}

func (h *Handler) closePlayerBooth(player *ZonePlayer) {
	if player == nil || player.ActiveBooth == nil {
		return
	}
	player.ActiveBooth = nil
	player.State = 1
	if player.CurrentMap != nil {
		closeBroad := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_SOMEONECLOSE_CMD)
		closeBroad.WriteUint16(player.MapObjectID)
		if player.Char != nil {
			player.WriteEquipment(closeBroad)
		} else {
			var shape [43]byte
			closeBroad.WriteBytes(shape[:])
		}
		player.CurrentMap.Broadcast(closeBroad, 0)

		closedSearch := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_SEARCH_BOOTH_CLOSED_CMD)
		closedSearch.WriteUint16(player.MapObjectID)
		player.CurrentMap.Broadcast(closedSearch, 0)
	}
}

// 2. 0x6804 PROTO_NC_BOOTH_CLOSE_REQ
func (h *Handler) handleBoothCloseReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_CLOSE_ACK)
	if player.ActiveBooth == nil {
		ack.WriteUint16(0x0A44)
		_ = client.SendPacket(ack)
		return
	}
	h.closePlayerBooth(player)
	ack.WriteUint16(0x0A41)
	_ = client.SendPacket(ack)
}

func (h *Handler) sendBoothEntry(client *network.Client, owner *ZonePlayer, isRefresh bool) {
	if owner == nil || owner.ActiveBooth == nil {
		return
	}
	b := owner.ActiveBooth
	b.mu.Lock()
	defer b.mu.Unlock()

	var op uint16
	if b.IsSell {
		op = protocol.PROTO_NC_BOOTH_ENTRY_SELL_ACK
		if isRefresh {
			op = protocol.PROTO_NC_BOOTH_REFRESH_SELL_ACK
		}
	} else {
		op = protocol.PROTO_NC_BOOTH_ENTRY_BUY_ACK
		if isRefresh {
			op = protocol.PROTO_NC_BOOTH_REFRESH_BUY_ACK
		}
	}

	// Zone.exe StreetBoothBuy/Sell::sb_Show2Client (0x0058D7FA / 0x0058F2E9): nError = 0x0A41
	pw := protocol.NewPacketWriter(op)
	pw.WriteUint16(0x0A41)
	pw.WriteUint16(owner.MapObjectID)
	pw.WriteByte(byte(len(b.Slots)))
	for _, s := range b.Slots {
		if b.IsSell {
			// sbs_FillBufferItem (0x0058D900): datasize(1B = 9+len(inline)) | slot(1B) | unitcost(8B) | inline(itemid+attr)
			it := h.findItemAt(owner.Char.ID, 9, int16(s.InvenSlot))
			if it == nil {
				it = &database.Item{ItemID: s.ItemID, Flags: int32(s.Lot)}
			}
			inline := h.buildItemInlineAttr(it)
			pw.WriteByte(byte(9 + len(inline)))
			pw.WriteByte(s.BoothSlot)
			pw.WriteUint64(s.UnitCost)
			pw.WriteBytes(inline)
		} else {
			// StreetBoothBuy::sb_Show2Client (0x0058D82C, stride 13B): slot(1B) | itemid(2B) | unitcost(8B) | restquantity(2B)
			pw.WriteByte(s.BoothSlot)
			pw.WriteUint16(s.ItemID)
			pw.WriteUint64(s.UnitCost)
			pw.WriteUint16(s.Lot)
		}
	}
	_ = client.SendPacket(pw)
}

// 3. 0x6807 PROTO_NC_BOOTH_ENTRY_REQ & 4. 0x680A PROTO_NC_BOOTH_REFRESH_REQ
func (h *Handler) handleBoothEntryReq(client *network.Client, pkt *protocol.Packet) {
	handle, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	owner := h.findPlayerByHandle(handle)
	if owner == nil || owner.ActiveBooth == nil || owner.State != 5 {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_ENTRY_SELL_ACK)
		pw.WriteUint16(0x0A5B)
		pw.WriteUint16(handle)
		pw.WriteByte(0)
		_ = client.SendPacket(pw)
		return
	}
	h.sendBoothEntry(client, owner, false)
}

func (h *Handler) handleBoothRefreshReq(client *network.Client, pkt *protocol.Packet) {
	handle, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	owner := h.findPlayerByHandle(handle)
	if owner == nil || owner.ActiveBooth == nil || owner.State != 5 {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_REFRESH_SELL_ACK)
		pw.WriteUint16(0x0A5B)
		pw.WriteUint16(handle)
		pw.WriteByte(0)
		_ = client.SendPacket(pw)
		return
	}
	h.sendBoothEntry(client, owner, true)
}

// 5. 0x680D PROTO_NC_BOOTH_ITEMTRADE_REQ
// Verificado en Zone.exe sp_NC_BOOTH_ITEMTRADE_REQ (0x0058DA30):
// errores PROTO_NC_BOOTH_ITEMTRADE_ACK (0x680E): estado 0x0A42, booth cerrado 0x0A5B, distancia>=300 0x0A4C, sin cen 0x020E, inventario lleno 0x0203; éxito 0x0A41.
func (h *Handler) handleBoothItemTradeReq(client *network.Client, pkt *protocol.Packet) {
	buyer, ok := h.getPlayer(client)
	if !ok || buyer == nil || buyer.Char == nil || h.charRepo == nil {
		return
	}
	boothHandle, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	slot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	reqNum, err := pkt.Reader.ReadUint16()
	if err != nil || reqNum == 0 {
		return
	}

	sendAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_ITEMTRADE_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	if !checkItemStateMask(buyer, 0x46) || buyer.ActiveTrade != nil || buyer.ActiveBooth != nil {
		sendAck(0x0A42)
		return
	}

	seller := h.findPlayerByHandle(boothHandle)
	if seller == nil || seller.Char == nil || seller == buyer {
		sendAck(0x0A42)
		return
	}
	if seller.ActiveBooth == nil || seller.State != 5 {
		sendAck(0x0A5B)
		return
	}
	if !h.inRangeSq(buyer, seller, 90000) {
		sendAck(0x0A4C)
		return
	}

	booth := seller.ActiveBooth
	autoCloseBooth := false

	func() {
		booth.mu.Lock()
		defer booth.mu.Unlock()

		unlockMoney := lockTwoPlayersMoney(buyer, seller)
		defer unlockMoney()

		entry, exists := booth.Slots[slot]
		if !exists || entry == nil || reqNum > entry.Lot {
			sendAck(0x0A42)
			return
		}
		// Anti-overflow: impedir wrap-around en UnitCost * reqNum o casteo negativo a int64
		if entry.UnitCost > uint64(math.MaxInt64)/uint64(reqNum) {
			sendAck(0x0A42)
			return
		}
		totalCost := entry.UnitCost * uint64(reqNum)

		var loggedItemKey int64
		if booth.IsSell {
			if buyer.Char.TCharacterState.Money < 0 || uint64(buyer.Char.TCharacterState.Money) < totalCost {
				sendAck(0x0A59) // Zone.exe StreetBoothSell::sb_Trade @ 0x00591AC0
				return
			}
			if seller.Char.TCharacterState.Money < 0 || seller.Char.TCharacterState.Money > math.MaxInt64-int64(totalCost) {
				sendAck(0x0A42)
				return
			}

			srcItem := h.findItemAt(seller.Char.ID, 9, int16(entry.InvenSlot))
			srcLot := uint32(0)
			if srcItem != nil {
				srcLot = uint32(srcItem.Flags)
				if srcLot == 0 {
					srcLot = 1
				}
			}
			if srcItem == nil || srcItem.ItemKey != entry.ItemKey || srcLot < uint32(reqNum) {
				sendAck(0x0A43)
				return
			}
			if h.getBelongRule(srcItem.ItemID).NoTrade || h.isItemBound(srcItem) || h.IsPetItemSummoned(seller, srcItem.ItemKey) || h.isChargedItemDuringUse(srcItem) {
				sendAck(0x0A44)
				return
			}

			transferredKey, okCode := h.transferStackAtomic(buyer, seller, srcItem, uint32(reqNum))
			if okCode != 0 {
				sendAck(okCode)
				return
			}
			loggedItemKey = transferredKey
			if srcLot == uint32(reqNum) {
				delete(booth.Slots, slot)
			} else {
				entry.Lot -= reqNum
			}

			buyer.Char.TCharacterState.Money -= int64(totalCost)
			seller.Char.TCharacterState.Money += int64(totalCost)
			h.syncPlayerMoney(buyer)
			h.syncPlayerMoney(seller)
		} else {
			// Modo Compra (StreetBoothBuy): visitor (`buyer`) vende `reqNum` unidades de `entry.ItemID` al dueño del kiosco (`seller`).
			if seller.Char.TCharacterState.Money < 0 || uint64(seller.Char.TCharacterState.Money) < totalCost {
				sendAck(0x0A59)
				return
			}
			if buyer.Char.TCharacterState.Money < 0 || buyer.Char.TCharacterState.Money > math.MaxInt64-int64(totalCost) {
				sendAck(0x0A42)
				return
			}
			// Buscar un stack del visitor que cubra `reqNum` de `entry.ItemID` y sea transferible
			visitorItems, _ := h.charRepo.GetCharacterItems(buyer.Char.ID)
			var srcItem *database.Item
			var srcLot uint32
			for _, it := range visitorItems {
				if it == nil || it.StorageType != 9 || it.ItemID != entry.ItemID {
					continue
				}
				lot := uint32(it.Flags)
				if lot == 0 {
					lot = 1
				}
				if lot < uint32(reqNum) {
					continue
				}
				if h.getBelongRule(it.ItemID).NoTrade || h.isItemBound(it) || h.IsPetItemSummoned(buyer, it.ItemKey) || h.isChargedItemDuringUse(it) {
					continue
				}
				srcItem = it
				srcLot = lot
				break
			}
			if srcItem == nil || srcLot < uint32(reqNum) {
				sendAck(0x0A43)
				return
			}

			transferredKey, okCode := h.transferStackAtomic(seller, buyer, srcItem, uint32(reqNum))
			if okCode != 0 {
				sendAck(okCode)
				return
			}
			loggedItemKey = transferredKey
			if entry.Lot == reqNum {
				delete(booth.Slots, slot)
			} else {
				entry.Lot -= reqNum
			}

			seller.Char.TCharacterState.Money -= int64(totalCost)
			buyer.Char.TCharacterState.Money += int64(totalCost)
			h.syncPlayerMoney(seller)
			h.syncPlayerMoney(buyer)
		}

		rem := uint16(0)
		if s2, ok := booth.Slots[slot]; ok {
			rem = s2.Lot
		}
		ref := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_BUYREFRESH_CMD)
		ref.WriteByte(slot)
		ref.WriteUint16(rem)
		if seller.Client != nil {
			_ = seller.Client.SendPacket(ref)
		}
		_ = client.SendPacket(ref)

		sendAck(0x0A41)

		if h.gameLogDispatcher != nil && buyer.CurrentMap != nil {
			h.gameLogDispatcher.EnqueueTypeC(1, buyer.Char.ID, buyer.CurrentMap.MapID, buyer.Char.XPos, buyer.Char.YPos, 0, seller.Char.ID, loggedItemKey, int(entry.ItemID), int(reqNum), int(totalCost))
		}

		if len(booth.Slots) == 0 {
			autoCloseBooth = true
		}
	}()

	if autoCloseBooth {
		h.closePlayerBooth(seller)
	}
}

// transferStackAtomic transfiere `qty` unidades de `srcItem` desde `from` hacia `to` usando
// SafeTradeAll (stack completo), SafeTradeMerge (fusión en stack existente sin opciones) o
// SafeTradeLot (división con copia íntegra de tItemOptions). Devuelve (itemKeyDestino, errCode=0 si OK).
func (h *Handler) transferStackAtomic(to, from *ZonePlayer, srcItem *database.Item, qty uint32) (int64, uint16) {
	srcLot := uint32(srcItem.Flags)
	if srcLot == 0 {
		srcLot = 1
	}
	if srcLot < qty {
		return 0, 0x0A43
	}
	srcOpts, _ := h.charRepo.GetItemOptions(srcItem.ItemKey)

	maxLot := uint32(1)
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(srcItem.ItemID); ok && info != nil && info.MaxLot > 0 {
			maxLot = info.MaxLot
		}
	}

	// 1. Intentar fusión atómica (SafeTradeMerge) si el ítem es apilable y no tiene opciones personalizadas
	if maxLot > 1 && len(srcOpts) == 0 {
		dstItems, err := h.charRepo.GetCharacterItems(to.Char.ID)
		if err == nil {
			for _, dst := range dstItems {
				if dst == nil || dst.StorageType != 9 || dst.ItemID != srcItem.ItemID {
					continue
				}
				dstLot := uint32(dst.Flags)
				if dstLot == 0 {
					dstLot = 1
				}
				if dstLot+qty > maxLot {
					continue
				}
				isDel := byte(0)
				if srcLot == qty {
					isDel = 1
				}
				if err := h.charRepo.SafeTradeMerge(to.Char.ID, dst.ItemKey, 0, from.Char.ID, srcItem.ItemKey, 0, 0, int64(qty), isDel); err != nil {
					return 0, 0x0A42
				}
				dst.Flags = int32(dstLot + qty)
				if isDel == 1 {
					h.sendCellChangeFull(from.Client, 9, srcItem.Storage, nil, 0xFFFF)
				} else {
					srcItem.Flags = int32(srcLot - qty)
					h.sendCellChangeFull(from.Client, 9, srcItem.Storage, srcItem, 0xFFFF)
				}
				h.sendCellChangeFull(to.Client, 9, dst.Storage, dst, 0xFFFF)
				return dst.ItemKey, 0
			}
		}
	}

	freeSlot, ok := h.findFreeInvenSlot(to.Char.ID)
	if !ok {
		return 0, 0x0203
	}

	// 2. Stack completo -> SafeTradeAll (mueve ItemKey + todas las tItemOptions sin pérdida)
	if srcLot == qty {
		if err := h.charRepo.SafeTradeAll(to.Char.ID, from.Char.ID, 0, srcItem.ItemKey, 9, freeSlot); err != nil {
			return 0, 0x0A42
		}
		h.sendCellChangeFull(from.Client, 9, srcItem.Storage, nil, 0xFFFF)
		srcItem.Owner = to.Char.ID
		srcItem.Storage = freeSlot
		h.sendCellChangeFull(to.Client, 9, freeSlot, srcItem, 0xFFFF)
		return srcItem.ItemKey, 0
	}

	// 3. Stack parcial hacia slot vacío -> SafeTradeLot + preservación de tItemOptions
	newKey := time.Now().UnixNano()
	if newKey == srcItem.ItemKey {
		newKey++
	}
	if err := h.charRepo.SafeTradeLot(to.Char.ID, newKey, 9, freeSlot, int(srcItem.ItemID), int(qty), 0, from.Char.ID, srcItem.ItemKey, 0, 0, int64(qty)); err != nil {
		return 0, 0x0A42
	}
	for k, v := range srcOpts {
		_ = h.charRepo.SetItemOption(newKey, k, v)
	}
	srcItem.Flags = int32(srcLot - qty)
	h.sendCellChangeFull(from.Client, 9, srcItem.Storage, srcItem, 0xFFFF)
	newItem := &database.Item{
		ItemKey:     newKey,
		Owner:       to.Char.ID,
		StorageType: 9,
		Storage:     freeSlot,
		ItemID:      srcItem.ItemID,
		Flags:       int32(qty),
	}
	h.sendCellChangeFull(to.Client, 9, freeSlot, newItem, 0xFFFF)
	return newKey, 0
}

// 6. 0x6810 PROTO_NC_BOOTH_INTERIORSTART_REQ
func (h *Handler) handleBoothInteriorStartReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	// Zone.exe sp_NC_BOOTH_INTERIORSTART_REQ (0x0058E702): requiere estado válido y permiso de mapa
	if (!checkItemStateMask(player, 0x26) && player.ActiveBooth == nil) || player.ActiveTrade != nil || !CanMapBooth(player.CurrentMap) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_INTERIORSTART_ACK)
		ack.WriteUint16(0x0A42)
		_ = client.SendPacket(ack)
		return
	}
	sign, _ := pkt.Reader.ReadBytes(30)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_INTERIORSTART_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	var sb [30]byte
	copy(sb[:], sign)
	broad := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_SOMEONEINTERIORSTART_CMD)
	broad.WriteUint16(player.MapObjectID)
	broad.WriteBytes(sb[:])
	player.CurrentMap.Broadcast(broad, 0)
}

// 7. 0x6813 PROTO_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_REQ (contra MarketSearchInfo.shn / ItemInfo.shn)
func (h *Handler) handleBoothSearchItemListCategorizedReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.CurrentMap == nil {
		return
	}
	category, err := pkt.Reader.ReadUint32()
	if err != nil {
		return
	}
	onlyMyClass, _ := pkt.Reader.ReadByte()
	bIsFirst, _ := pkt.Reader.ReadByte()
	_ = bIsFirst

	// Zone.exe sp_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_REQ (0x00439D18..0x00439D38): cooldown de 3s -> 0x31D8
	now := time.Now()
	if !player.LastBoothSearchAt.IsZero() && now.Sub(player.LastBoothSearchAt) < 3*time.Second {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_ACK)
		ack.WriteUint16(0x31D8)
		ack.WriteByte(0)
		_ = client.SendPacket(ack)
		return
	}
	player.LastBoothSearchAt = now

	type searchMatch struct {
		handle    uint32
		owner     uint16
		unitPrice uint64
		inform    []byte
	}
	const maxBoothSearchItems = 25 // Zone.exe @ 0x00439F35: mov ecx, 0x19
	var matches []searchMatch

	h.mu.RLock()
	for _, p := range h.players {
		if p == nil || p.ActiveBooth == nil || p.CurrentMap != player.CurrentMap || !p.ActiveBooth.IsSell {
			continue
		}
		b := p.ActiveBooth
		b.mu.Lock()
		for _, s := range b.Slots {
			if h.itemStore != nil {
				if info, ok := h.itemStore.GetItemInfo(s.ItemID); ok && info != nil {
					if category != 0 {
						if cat := h.getMarketSearchType(info.InxName); cat != category {
							continue
						}
					}
					if onlyMyClass != 0 && player.Char != nil {
						if can, know := h.itemStore.CanUseItemByClassID(s.ItemID, player.Char.Job); know && !can {
							continue
						}
					}
				} else if category != 0 {
					continue
				}
			}
			it := h.findItemAt(p.Char.ID, 9, int16(s.InvenSlot))
			if it == nil {
				it = &database.Item{ItemID: s.ItemID, Flags: int32(s.Lot)}
			}
			inform := h.buildItemInlineAttr(it)
			matches = append(matches, searchMatch{
				handle:    s.ItemHandle,
				owner:     p.MapObjectID,
				unitPrice: s.UnitCost,
				inform:    inform,
			})
			if len(matches) >= maxBoothSearchItems {
				break
			}
		}
		b.mu.Unlock()
		if len(matches) >= maxBoothSearchItems {
			break
		}
	}
	h.mu.RUnlock()

	// Zone.exe sp_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_REQ (0x00439D06 / 0x00439F42..0x439FB7):
	// nError = 0x31C8, nNumOfItems, cada BoothItemInfo = datasize(1B = 14+len(inline)) | handle(4) | owner(2) | price(8) | inline
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_SEARCH_ITEM_LIST_CATEGORIZED_ACK)
	ack.WriteUint16(0x31C8)
	ack.WriteByte(byte(len(matches)))
	for _, m := range matches {
		ack.WriteByte(byte(14 + len(m.inform)))
		ack.WriteUint32(m.handle)
		ack.WriteUint16(m.owner)
		ack.WriteUint64(m.unitPrice)
		ack.WriteBytes(m.inform)
	}
	_ = client.SendPacket(ack)
	_ = strings.Builder{}
	_ = binary.LittleEndian
}

// 8. 0x6815 PROTO_NC_BOOTH_SEARCH_BOOTH_POSITION_REQ
func (h *Handler) handleBoothSearchBoothPositionReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	itemHandle, err := pkt.Reader.ReadUint32() // nBoothItemHandle
	if err != nil {
		return
	}
	ownerHandle, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_SEARCH_BOOTH_POSITION_ACK)
	// Zone.exe sp_NC_BOOTH_SEARCH_BOOTH_POSITION_REQ (0x0043A1BA..0x0043A1F6)
	if ownerHandle == 0xFFFF {
		ack.WriteUint16(0x31D1)
		ack.WriteUint16(ownerHandle)
		ack.WriteUint32(0)
		ack.WriteUint32(0)
		_ = client.SendPacket(ack)
		return
	}
	if itemHandle == 0xFFFFFFFF {
		ack.WriteUint16(0x31D2)
		ack.WriteUint16(ownerHandle)
		ack.WriteUint32(0)
		ack.WriteUint32(0)
		_ = client.SendPacket(ack)
		return
	}
	owner := h.findPlayerByHandle(ownerHandle)
	itemStillExists := false
	if owner != nil && owner.Char != nil && owner.ActiveBooth != nil && owner.CurrentMap == player.CurrentMap {
		if itemHandle == 0 {
			itemStillExists = true
		} else {
			owner.ActiveBooth.mu.Lock()
			for _, s := range owner.ActiveBooth.Slots {
				if s != nil && s.ItemHandle == itemHandle {
					itemStillExists = true
					break
				}
			}
			owner.ActiveBooth.mu.Unlock()
		}
	}
	if !itemStillExists {
		ack.WriteUint16(0x31D3)
		ack.WriteUint16(ownerHandle)
		ack.WriteUint32(0)
		ack.WriteUint32(0)
	} else {
		ack.WriteUint16(0x31C8)
		ack.WriteUint16(ownerHandle)
		ack.WriteUint32(uint32(owner.Char.XPos))
		ack.WriteUint32(uint32(owner.Char.YPos))
	}
	_ = client.SendPacket(ack)
}
