package world

import (
	"sync"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// PromotionRewardItem modela un elemento RewardList (4B exactos: uint16 nItemID, uint16 nItemLot)
// de PROTO_NC_PROMOTION_DB_REWARD_ACK (0xA005) y PROTO_NC_PROMOTION_REWARD_ITEM_CMD (0xA006).
type PromotionRewardItem struct {
	ItemID  uint16
	ItemLot uint16
}

// PromotionRule define las recompensas otorgadas a cuentas promocionales al alcanzar un nivel/clase.
type PromotionRule struct {
	PromoType byte
	Step      byte
	MinLevel  byte
	ClassMask byte // 0 = todas las clases; >0 = Job específico
	Rewards   []PromotionRewardItem
}

// PromotionManager administra el subsistema oficial NC_PROMOTION (Dept 40: 0xA001..0xA006).
type PromotionManager struct {
	mu           sync.RWMutex
	promoUsers   map[int]bool // accountID -> bIsPromotion
	rules        []PromotionRule
}

func NewPromotionManager() *PromotionManager {
	return &PromotionManager{
		promoUsers: make(map[int]bool),
	}
}

// RegisterRule agrega una regla promocional (por ejemplo, pack de nivel/clase).
func (pm *PromotionManager) RegisterRule(rule PromotionRule) {
	if pm == nil {
		return
	}
	pm.mu.Lock()
	pm.rules = append(pm.rules, rule)
	pm.mu.Unlock()
}

// SetPromotionUserFlag marca o desmarca una cuenta en caché de sesión promocional.
func (pm *PromotionManager) SetPromotionUserFlag(accountID int, isPromo bool) {
	if pm == nil || accountID <= 0 {
		return
	}
	pm.mu.Lock()
	if !isPromo {
		delete(pm.promoUsers, accountID)
	} else {
		pm.promoUsers[accountID] = true
	}
	pm.mu.Unlock()
}

// IsCachedPromotionUser indica si la cuenta tiene la bandera promocional activa en sesión.
func (pm *PromotionManager) IsCachedPromotionUser(accountID int) bool {
	if pm == nil || accountID <= 0 {
		return false
	}
	pm.mu.RLock()
	v := pm.promoUsers[accountID]
	pm.mu.RUnlock()
	return v
}

func (pm *PromotionManager) matchingRules(classID, level byte) []PromotionRule {
	if pm == nil {
		return nil
	}
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	var out []PromotionRule
	for _, r := range pm.rules {
		if level < r.MinLevel {
			continue
		}
		if r.ClassMask != 0 && r.ClassMask != classID {
			continue
		}
		if len(r.Rewards) == 0 {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (h *Handler) promoMgr() *PromotionManager {
	h.mu.Lock()
	if h.promotionMgr == nil {
		h.promotionMgr = NewPromotionManager()
	}
	pm := h.promotionMgr
	h.mu.Unlock()
	return pm
}

// PromotionManager retorna el gestor de promociones de WorldService (para configuración y tests).
func (h *Handler) PromotionManager() *PromotionManager {
	return h.promoMgr()
}

func (h *Handler) getPromotionRepo() database.PromotionRepository {
	if h == nil || h.charRepo == nil {
		return nil
	}
	pr, _ := h.charRepo.(database.PromotionRepository)
	return pr
}

// buildPromotionDBRewardAck construye PROTO_NC_PROMOTION_DB_REWARD_ACK (0xA005, 14B + N*4B exactos en PDB).
func buildPromotionDBRewardAck(userNo uint32, worldNo byte, charNo uint32, classID, level byte, dbErr uint16, rewards []PromotionRewardItem) *protocol.PacketWriter {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_PROMOTION_DB_REWARD_ACK)
	pw.WriteUint32(userNo)
	pw.WriteByte(worldNo)
	pw.WriteUint32(charNo)
	pw.WriteByte(classID)
	pw.WriteByte(level)
	pw.WriteUint16(dbErr)
	pw.WriteByte(byte(len(rewards)))
	for _, it := range rewards {
		pw.WriteUint16(it.ItemID)
		pw.WriteUint16(it.ItemLot)
	}
	return pw
}

// buildPromotionRewardItemCmd construye PROTO_NC_PROMOTION_REWARD_ITEM_CMD (0xA006, 1B + N*4B exactos en PDB).
func buildPromotionRewardItemCmd(rewards []PromotionRewardItem) *protocol.PacketWriter {
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_PROMOTION_REWARD_ITEM_CMD)
	pw.WriteByte(byte(len(rewards)))
	for _, it := range rewards {
		pw.WriteUint16(it.ItemID)
		pw.WriteUint16(it.ItemLot)
	}
	return pw
}

// handlePromotionUserReq procesa PROTO_NC_PROMOTION_USER_REQ (0xA001):
// consulta p_IsPromotionUser, responde PROTO_NC_PROMOTION_USER_ACK (0xA002) y notifica PROTO_NC_PROMOTION_USER_CMD (0xA003).
func (h *Handler) handlePromotionUserReq(client *network.Client, pkt *protocol.Packet) {
	if client == nil {
		return
	}
	userNo := client.AccountID
	if pkt != nil && pkt.Reader != nil && pkt.Reader.Remaining() >= 4 {
		if reqUser, err := pkt.Reader.ReadUint32(); err == nil && reqUser > 0 {
			userNo = int(reqUser)
		}
	}

	isPromo := h.promoMgr().IsCachedPromotionUser(userNo)
	if !isPromo {
		if pr := h.getPromotionRepo(); pr != nil {
			if ok, err := pr.IsPromotionUser(userNo); err == nil && ok {
				isPromo = true
			}
		}
	}
	h.promoMgr().SetPromotionUserFlag(userNo, isPromo)

	var flag byte
	if isPromo {
		flag = 1
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_PROMOTION_USER_ACK)
	ack.WriteUint32(uint32(userNo))
	ack.WriteByte(flag)
	_ = client.SendPacket(ack)

	if isPromo {
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_PROMOTION_USER_CMD)
		cmd.WriteUint32(uint32(userNo))
		cmd.WriteByte(1)
		_ = client.SendPacket(cmd)

		h.BroadcastToZones("wms_NC_PROMOTION_USER_CMD", map[string]interface{}{
			"account_id":   userNo,
			"char_id":      client.CharacterID,
			"is_promotion": true,
		})
	}
}

// handlePromotionUserCmd procesa PROTO_NC_PROMOTION_USER_CMD (0xA003).
func (h *Handler) handlePromotionUserCmd(client *network.Client, pkt *protocol.Packet) {
	if client == nil {
		return
	}
	userNo := client.AccountID
	isPromo := true
	if pkt != nil && pkt.Reader != nil && pkt.Reader.Remaining() >= 5 {
		if u, err := pkt.Reader.ReadUint32(); err == nil && u > 0 {
			userNo = int(u)
		}
		if b, err := pkt.Reader.ReadByte(); err == nil {
			isPromo = b != 0
		}
	}
	h.promoMgr().SetPromotionUserFlag(userNo, isPromo)
}

// handlePromotionDBRewardReq procesa PROTO_NC_PROMOTION_DB_REWARD_REQ (0xA004):
// verifica p_IsPromotionUser + idempotencia en p_Promotion_Get, persiste p_Promotion_Set,
// entrega recompensas y emite PROTO_NC_PROMOTION_DB_REWARD_ACK (0xA005) + PROTO_NC_PROMOTION_REWARD_ITEM_CMD (0xA006).
func (h *Handler) handlePromotionDBRewardReq(client *network.Client, pkt *protocol.Packet) {
	if client == nil {
		return
	}
	userNo := uint32(client.AccountID)
	worldNo := byte(h.worldID)
	charNo := uint32(client.CharacterID)
	var classID, level byte
	if pkt != nil && pkt.Reader != nil && pkt.Reader.Remaining() >= 11 {
		userNo, _ = pkt.Reader.ReadUint32()
		worldNo, _ = pkt.Reader.ReadByte()
		charNo, _ = pkt.Reader.ReadUint32()
		classID, _ = pkt.Reader.ReadByte()
		level, _ = pkt.Reader.ReadByte()
	}

	rewards, dbErr := h.evaluateAndGrantPromotions(int(userNo), int(charNo), classID, level)
	_ = client.SendPacket(buildPromotionDBRewardAck(userNo, worldNo, charNo, classID, level, dbErr, rewards))
	if dbErr == 0 && len(rewards) > 0 {
		_ = client.SendPacket(buildPromotionRewardItemCmd(rewards))
		h.logModerationAction(108, int(charNo), int(charNo), int(level), len(rewards), int(classID))
	}
}

// handlePromotionRewardItemCmd procesa PROTO_NC_PROMOTION_REWARD_ITEM_CMD (0xA006) reenviando si el cliente consulta.
func (h *Handler) handlePromotionRewardItemCmd(client *network.Client, pkt *protocol.Packet) {
	if client == nil || client.CharacterID <= 0 {
		return
	}
	var classID, level byte
	if h.charRepo != nil {
		if ch, err := h.charRepo.GetCharacterByID(client.CharacterID); err == nil && ch != nil {
			classID = ch.Job
			level = ch.Level
		}
	}
	h.CheckAndGrantPromotionRewardsForClient(client, classID, level)
}

// evaluateAndGrantPromotions evalúa reglas promocionales elegibles con idempotencia vía p_Promotion_Get / p_Promotion_Set.
func (h *Handler) evaluateAndGrantPromotions(accountID, charID int, classID, level byte) ([]PromotionRewardItem, uint16) {
	if accountID <= 0 || charID <= 0 {
		return nil, 1
	}
	pr := h.getPromotionRepo()
	isPromo := h.promoMgr().IsCachedPromotionUser(accountID)
	if !isPromo && pr != nil {
		if ok, err := pr.IsPromotionUser(accountID); err == nil && ok {
			isPromo = true
			h.promoMgr().SetPromotionUserFlag(accountID, true)
		}
	}
	if !isPromo {
		return nil, 2 // cuenta no es promocional
	}

	rules := h.promoMgr().matchingRules(classID, level)
	if len(rules) == 0 {
		return nil, 0
	}

	var granted []PromotionRewardItem
	for _, rule := range rules {
		if pr != nil {
			if cnt, _, err := pr.GetPromotion(charID, rule.PromoType, rule.Step); err == nil && cnt > 0 {
				continue // ya reclamado previamente
			}
			if err := pr.SetPromotion(charID, rule.PromoType, rule.Step, 1); err != nil {
				return nil, 3
			}
		}
		granted = append(granted, rule.Rewards...)
	}
	return granted, 0
}

// CheckAndGrantPromotionRewardsForClient verifica y entrega recompensas promocionales al loguear o subir de nivel.
func (h *Handler) CheckAndGrantPromotionRewardsForClient(client *network.Client, classID, level byte) int {
	if client == nil || client.AccountID <= 0 || client.CharacterID <= 0 {
		return 0
	}
	rewards, dbErr := h.evaluateAndGrantPromotions(client.AccountID, client.CharacterID, classID, level)
	if dbErr != 0 || len(rewards) == 0 {
		return 0
	}
	_ = client.SendPacket(buildPromotionRewardItemCmd(rewards))
	h.logModerationAction(108, client.CharacterID, client.CharacterID, int(level), len(rewards), int(classID))
	return len(rewards)
}
