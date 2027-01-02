package zone

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// ============================================================================
// AnnounceData.shn (Type, Message, Value) + NC_ANNOUNCE (0x6401 / 0x6402)
// ============================================================================

// AnnounceRule modela una fila oficial de data/AnnounceData.shn.
type AnnounceRule struct {
	Type    uint32
	Message string
	Value   uint32
}

// AnnounceCatalog indexa las reglas de anuncios del sistema de data/AnnounceData.shn.
type AnnounceCatalog struct {
	ByType map[uint32]*AnnounceRule
}

// BuildAnnounceCatalog construye el catálogo oficial desde AnnounceData.shn.
func BuildAnnounceCatalog(ds *DataStore) *AnnounceCatalog {
	cat := &AnnounceCatalog{
		ByType: make(map[uint32]*AnnounceRule),
	}
	if ds == nil {
		return cat
	}
	file := ds.GetSHN("AnnounceData.shn")
	if file == nil {
		return cat
	}
	for _, row := range file.Rows {
		t := row.GetUint32("Type")
		msg := strings.TrimSpace(row.GetString("Message"))
		val := row.GetUint32("Value")
		if t == 0 && (msg == "" || strings.EqualFold(msg, "N/A")) {
			continue
		}
		cat.ByType[t] = &AnnounceRule{
			Type:    t,
			Message: msg,
			Value:   val,
		}
	}
	log.Printf("[Zone][Announce] Indexed %d system announce rules from AnnounceData.shn.", len(cat.ByType))
	return cat
}

// Match evalúa si un evento cumple el umbral Value de AnnounceData.shn y devuelve la regla.
func (c *AnnounceCatalog) Match(announceType uint32, thresholdVal uint32) (*AnnounceRule, bool) {
	if c == nil || c.ByType == nil {
		return nil, false
	}
	rule, ok := c.ByType[announceType]
	if !ok || rule == nil || rule.Message == "" {
		return nil, false
	}
	if rule.Value > 0 && thresholdVal < rule.Value {
		return nil, false
	}
	return rule, true
}

// buildAnnouncePacket serializa PROTO_NC_ANNOUNCE_W2C_CMD (0x6402) / PROTO_NC_ANNOUNCE_Z2W_CMD (0x6401)
// siguiendo exactamente CAnnounceSystem::Send_PROTO_NC_ANNOUNCE_Z2W_CMD (Zone.exe @ 0x005B8D30):
// +0x00 uint8 Type | +0x01 uint8 Len (strlen+1 incluye NUL) | +0x02 char Message[Len]
func buildAnnouncePacket(opcode uint16, announceType byte, msg string) *protocol.PacketWriter {
	msgBytes := []byte(msg)
	if len(msgBytes) > 250 {
		msgBytes = msgBytes[:250]
	}
	pw := protocol.NewPacketWriter(opcode)
	pw.WriteByte(announceType)
	pw.WriteByte(byte(len(msgBytes) + 1))
	pw.WriteBytes(msgBytes)
	pw.WriteByte(0)
	return pw
}

// EmitSystemAnnounce formatea un anuncio desde AnnounceData.shn y lo difunde en esta zona + multi-zona vía WorldService.
func (h *Handler) EmitSystemAnnounce(announceType uint32, thresholdVal uint32, args ...any) bool {
	if h == nil || h.dataStore == nil || h.dataStore.AnnounceCatalog == nil {
		return false
	}
	rule, ok := h.dataStore.AnnounceCatalog.Match(announceType, thresholdVal)
	if !ok {
		return false
	}
	formatted := rule.Message
	if len(args) > 0 {
		formatted = fmt.Sprintf(rule.Message, args...)
	}
	pkt := buildAnnouncePacket(protocol.PROTO_NC_ANNOUNCE_W2C_CMD, byte(rule.Type), formatted)
	if h.mapManager != nil {
		for _, m := range h.mapManager.GetAllMaps() {
			if m != nil {
				m.Broadcast(pkt, 0)
			}
		}
	}
	h.publishExternalWMS("wms_NC_ANNOUNCE_Z2W_CMD", map[string]interface{}{
		"type":    int(rule.Type),
		"message": formatted,
	})
	return true
}

// publishExternalWMS publica un evento S2S hacia WorldService sin alterar el conteo fijo de 138 handlers oficiales WMS.
func (h *Handler) publishExternalWMS(symbol string, payload map[string]interface{}) {
	if h == nil || h.s2s == nil {
		return
	}
	h.s2s.mu.RLock()
	bridge := h.s2s.bridge
	h.s2s.mu.RUnlock()
	if bridge != nil {
		bridge.PublishWMS(WMSEvent{
			Symbol:  symbol,
			WorldID: h.worldID,
			ZoneNo:  h.zoneNo,
			Payload: payload,
		})
	}
}

// ============================================================================
// SpamerPenalty.shn + SpamerPenaltyRule.shn (Anti-Spam Chat en Runtime)
// ============================================================================

// SpamerPenaltyTier modela una fila de data/SpamerPenalty.shn.
type SpamerPenaltyTier struct {
	PenaltyLv     byte
	ChatBlockTime uint16 // segundos de bloqueo de chat
	ProbateTime   uint16 // segundos de periodo probatorio tras finalizar el bloqueo
}

// SpamerCatalog indexa SpamerPenalty.shn y SpamerPenaltyRule.shn.
type SpamerCatalog struct {
	SecondRule uint16 // ventana de detección en ms (SpamerPenaltyRule.shn)
	RepeatRule byte   // cantidad de mensajes en ventana para disparar sanción
	Tiers      map[byte]SpamerPenaltyTier
	MaxLevel   byte
}

// BuildSpamerCatalog construye el catálogo anti-spam desde SpamerPenalty.shn y SpamerPenaltyRule.shn.
func BuildSpamerCatalog(ds *DataStore) *SpamerCatalog {
	cat := &SpamerCatalog{
		SecondRule: 3000,
		RepeatRule: 3,
		Tiers:      make(map[byte]SpamerPenaltyTier),
	}
	if ds == nil {
		return cat
	}
	if ruleFile := ds.GetSHN("SpamerPenaltyRule.shn"); ruleFile != nil && len(ruleFile.Rows) > 0 {
		r := ruleFile.Rows[0]
		if sr := r.GetUint16("SecondRule"); sr > 0 {
			cat.SecondRule = sr
		}
		if rr := r.GetByte("RepeatRule"); rr > 0 {
			cat.RepeatRule = rr
		}
	}
	if penFile := ds.GetSHN("SpamerPenalty.shn"); penFile != nil {
		for _, r := range penFile.Rows {
			lv := r.GetByte("PenaltyLv")
			if lv == 0 {
				continue
			}
			tier := SpamerPenaltyTier{
				PenaltyLv:     lv,
				ChatBlockTime: r.GetUint16("ChatBlockTime"),
				ProbateTime:   r.GetUint16("ProbateTime"),
			}
			cat.Tiers[lv] = tier
			if lv > cat.MaxLevel {
				cat.MaxLevel = lv
			}
		}
	}
	log.Printf("[Zone][AntiSpam] Loaded %d penalty tiers (SecondRule=%dms, RepeatRule=%d).",
		len(cat.Tiers), cat.SecondRule, cat.RepeatRule)
	return cat
}

type playerSpamState struct {
	recentTimes  []time.Time
	penaltyLevel byte
	blockedUntil time.Time
	probateUntil time.Time
}

type zoneSpamTracker struct {
	mu      sync.Mutex
	players map[int]*playerSpamState
}

var globalSpamTracker = &zoneSpamTracker{
	players: make(map[int]*playerSpamState),
}

// cleanupPlayerSpamState limpia el estado anti-spam de un jugador al desconectarse.
func cleanupPlayerSpamState(charID int) {
	if charID <= 0 {
		return
	}
	globalSpamTracker.mu.Lock()
	delete(globalSpamTracker.players, charID)
	globalSpamTracker.mu.Unlock()
}

// checkAndRecordChatSpam evalúa SpamerPenaltyRule.shn y SpamerPenalty.shn.
// Retorna (blocked=true, remainingSec) si el jugador está silenciado por spam.
func (h *Handler) checkAndRecordChatSpam(player *ZonePlayer, now time.Time) (bool, int) {
	if player == nil || player.Char == nil || isZoneGM(player) {
		return false, 0
	}
	var cat *SpamerCatalog
	if h.dataStore != nil {
		cat = h.dataStore.SpamerCatalog
	}
	if cat == nil || cat.RepeatRule == 0 {
		return false, 0
	}

	charID := player.Char.ID
	globalSpamTracker.mu.Lock()
	st := globalSpamTracker.players[charID]
	if st == nil {
		st = &playerSpamState{}
		globalSpamTracker.players[charID] = st
	}

	// Si actualmente está bloqueado, rechazar chat sin re-escalar
	if now.Before(st.blockedUntil) {
		rem := int(st.blockedUntil.Sub(now).Seconds()) + 1
		globalSpamTracker.mu.Unlock()
		return true, rem
	}

	// Si venció el periodo probatorio (ProbateTime), resetear nivel de penalidad
	if st.penaltyLevel > 0 && !st.probateUntil.IsZero() && !now.Before(st.probateUntil) {
		st.penaltyLevel = 0
		st.probateUntil = time.Time{}
	}

	// Filtrar timestamps dentro de la ventana SecondRule ms
	window := time.Duration(cat.SecondRule) * time.Millisecond
	kept := st.recentTimes[:0]
	for _, ts := range st.recentTimes {
		if now.Sub(ts) <= window {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	st.recentTimes = kept

	if len(st.recentTimes) < int(cat.RepeatRule) {
		globalSpamTracker.mu.Unlock()
		return false, 0
	}

	// Disparó regla de spam: escalar PenaltyLv y aplicar ChatBlockTime + ProbateTime
	nextLv := st.penaltyLevel + 1
	if cat.MaxLevel > 0 && nextLv > cat.MaxLevel {
		nextLv = cat.MaxLevel
	}
	tier, ok := cat.Tiers[nextLv]
	if !ok {
		tier = SpamerPenaltyTier{PenaltyLv: nextLv, ChatBlockTime: 10, ProbateTime: 15}
	}
	st.penaltyLevel = tier.PenaltyLv
	st.recentTimes = nil
	st.blockedUntil = now.Add(time.Duration(tier.ChatBlockTime) * time.Second)
	st.probateUntil = st.blockedUntil.Add(time.Duration(tier.ProbateTime) * time.Second)
	blockSec := int(tier.ChatBlockTime)
	probateSec := int(tier.ProbateTime)
	globalSpamTracker.mu.Unlock()

	if h.charRepo != nil {
		_ = h.charRepo.SetSpamBlockTime(charID, blockSec, probateSec)
	}
	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueTypeL(101, charID, charID, int(tier.PenaltyLv), 0, blockSec, probateSec, 0, 0)
	}
	h.sendPlayerNotice(player, fmt.Sprintf("[AntiSpam] Chat blocked for %ds (Penalty Lv.%d).", blockSec, tier.PenaltyLv))
	return true, blockSec
}

// ============================================================================
// Estado de Prisión en ZoneService (S2S World <-> Zone)
// ============================================================================

type zonePrisonTracker struct {
	mu      sync.RWMutex
	inmates map[int]time.Time // charID -> expiresAt
}

var globalZonePrison = &zonePrisonTracker{
	inmates: make(map[int]time.Time),
}

func setZonePlayerPrison(charID int, inPrison bool, expiresAt time.Time) {
	if charID <= 0 {
		return
	}
	globalZonePrison.mu.Lock()
	if !inPrison {
		delete(globalZonePrison.inmates, charID)
	} else {
		globalZonePrison.inmates[charID] = expiresAt
	}
	globalZonePrison.mu.Unlock()
}

func isZonePlayerInPrison(charID int) bool {
	if charID <= 0 {
		return false
	}
	globalZonePrison.mu.RLock()
	exp, ok := globalZonePrison.inmates[charID]
	globalZonePrison.mu.RUnlock()
	if !ok {
		return false
	}
	if !exp.IsZero() && time.Now().After(exp) {
		setZonePlayerPrison(charID, false, time.Time{})
		return false
	}
	return true
}

// ============================================================================
// Eventos GM en ZoneService (NC_EVENT: wms_NC_EVENT_ADD_UPDATE / DEL)
// ============================================================================

type ZoneGMEvent struct {
	EventNo uint16
	Title   string
	RawData []byte
}

type zoneEventStore struct {
	mu     sync.RWMutex
	events map[uint16]*ZoneGMEvent
}

var globalZoneEvents = &zoneEventStore{
	events: make(map[uint16]*ZoneGMEvent),
}

func upsertZoneGMEvent(ev *ZoneGMEvent) {
	if ev == nil || ev.EventNo == 0 {
		return
	}
	globalZoneEvents.mu.Lock()
	globalZoneEvents.events[ev.EventNo] = ev
	globalZoneEvents.mu.Unlock()
}

func deleteZoneGMEvent(eventNo uint16) {
	globalZoneEvents.mu.Lock()
	delete(globalZoneEvents.events, eventNo)
	globalZoneEvents.mu.Unlock()
}

func activeZoneGMEventCount() int {
	globalZoneEvents.mu.RLock()
	n := len(globalZoneEvents.events)
	globalZoneEvents.mu.RUnlock()
	return n
}
