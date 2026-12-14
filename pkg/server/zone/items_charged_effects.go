package zone

import (
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// ChargedBuffBonuses agrega los efectos reales de gameplay de los 42 EffectEnum de ChargedEffect.shn
// (Zone.exe so_ply_ChargedBuff @ 0x005970C0).
type ChargedBuffBonuses struct {
	NoExpLossOnDeath       bool // enum 1: PoveofBlass
	ExtraInvenPages        int  // enum 2: AddInventory
	ExtraStoragePages      int  // enum 3: AddStorageBox
	ExtraBoothSlots        int  // enum 4: AddShopSlot (0x9010)
	AutoPickEnabled        bool // enum 5: LightingPickParts
	DropRatePermille       int  // enum 6/15/16: SoulRelease, DIncrease, Huntervoucher
	ExpRatePermille        int  // enum 7/18: SoulEvolution, EXPCard
	AtkRatePermille        int  // enum 8/10/12/20/22: SoulPower, APower, ADPower
	DefRatePermille        int  // enum 11/12/21/22: DPower, ADPower
	MaxHPRatePermille      int  // enum 13: HPIncrease
	MaxSPRatePermille      int  // enum 14: SPIncrease
	MoverNoHungryDrain     bool // enum 17: JewelCarrot
	AllStatsBonus          int  // enum 19: MightyPotion
	CraftExpRatePermille   int  // enum 25: ExpertKnowhow
	StorageAnywhere        bool // enum 33: StorageAnywhere
	MaxLPRatePermille      int  // enum 34: LPIncrease
	AutoPathFind           bool // enum 35: AutoPathFind
	ChatColorID            int  // enum 36: ChatColor
	ArenaTicket            bool // enum 37: TE_Arena
	ExpHold                bool // enum 38: ExpHold
	QuestExpRatePct        int  // enum 40: QExpBoost
	MailboxGlobal          bool // enum 41: MailboxGlobal
	ExtraMailSlots         int  // enum 42: MailboxAddItem
	ExtraGuildStoragePages int  // enum 43: GuildStorageIncrease
	ExtraFriendSlots       int  // enum 44: AddFriend_List
	VoidStorageUnlocked    bool // enum 45: VoidInvent
	AccountStorageExtended bool // enum 46: AccountExtend
}

// PendingItemUseState modela un ítem en casteo diferido (CastingTime > 0, cancelable con 0x3019 / movimiento / daño).
type PendingItemUseState struct {
	Slot       byte
	InvenType  byte
	ItemKey    int64
	ItemID     uint16
	CompleteAt time.Time
	StartX     int
	StartY     int
}

// recalcPlayerChargedBuffs recalcula player.ChargedBonuses a partir de player.ActiveChargedBuffs
// consultando ChargedEffect.shn (por Handle), sincroniza stats y notifica cambios de BoothSlotSize (0x9010).
func (h *Handler) recalcPlayerChargedBuffs(player *ZonePlayer) {
	if player == nil {
		return
	}
	prevBooth := player.ChargedBonuses.ExtraBoothSlots
	var b ChargedBuffBonuses
	now := time.Now()
	tbl := h.getSHN("ChargedEffect")

	for _, cb := range player.ActiveChargedBuffs {
		if cb == nil || (!cb.EndDate.IsZero() && !cb.EndDate.After(now)) {
			continue
		}
		if tbl == nil {
			continue
		}
		handle := uint16(cb.ID)
		for i := range tbl.Rows {
			r := &tbl.Rows[i]
			if r.GetUint16("Handle") != handle {
				continue
			}
			effEnum := r.GetUint32("EffectEnum")
			effVal := int(r.GetUint16("EffectValue"))
			rateDelta := func(v int) int {
				if v > 1000 {
					return v - 1000
				}
				return v
			}
			switch effEnum {
			case 1: // PoveofBlass
				b.NoExpLossOnDeath = true
			case 2: // AddInventory
				if effVal <= 0 {
					effVal = 1
				}
				b.ExtraInvenPages += effVal
			case 3: // AddStorageBox
				if effVal <= 0 {
					effVal = 1
				}
				b.ExtraStoragePages += effVal
			case 4: // AddShopSlot
				if effVal <= 0 {
					effVal = 10
				}
				b.ExtraBoothSlots += effVal
			case 5: // LightingPickParts
				b.AutoPickEnabled = true
			case 6: // SoulRelease
				b.DropRatePermille += rateDelta(effVal)
			case 7: // SoulEvolution
				b.ExpRatePermille += rateDelta(effVal)
			case 8: // SoulPower
				b.AtkRatePermille += rateDelta(effVal)
			case 10, 20: // APower
				b.AtkRatePermille += rateDelta(effVal)
			case 11, 21: // DPower
				b.DefRatePermille += rateDelta(effVal)
			case 12, 22: // ADPower
				d := rateDelta(effVal)
				b.AtkRatePermille += d
				b.DefRatePermille += d
			case 13: // HPIncrease
				b.MaxHPRatePermille += rateDelta(effVal)
			case 14: // SPIncrease
				b.MaxSPRatePermille += rateDelta(effVal)
			case 15, 16: // DIncrease / Huntervoucher
				b.DropRatePermille += rateDelta(effVal)
			case 17: // JewelCarrot
				b.MoverNoHungryDrain = true
			case 18: // EXPCard
				b.ExpRatePermille += rateDelta(effVal)
			case 19: // MightyPotion
				b.AllStatsBonus += effVal
			case 25: // ExpertKnowhow
				b.CraftExpRatePermille += rateDelta(effVal)
			case 33: // StorageAnywhere
				b.StorageAnywhere = true
			case 34: // LPIncrease
				b.MaxLPRatePermille += rateDelta(effVal)
			case 35: // AutoPathFind
				b.AutoPathFind = true
			case 36: // ChatColor
				b.ChatColorID = effVal
			case 37: // TE_Arena
				b.ArenaTicket = true
			case 38: // ExpHold
				b.ExpHold = true
			case 40: // QExpBoost
				b.QuestExpRatePct += effVal
			case 41: // MailboxGlobal
				b.MailboxGlobal = true
			case 42: // MailboxAddItem
				b.ExtraMailSlots += effVal
			case 43: // GuildStorageIncrease
				b.ExtraGuildStoragePages += effVal
			case 44: // AddFriend_List
				b.ExtraFriendSlots += effVal
			case 45: // VoidInvent
				b.VoidStorageUnlocked = true
			case 46: // AccountExtend
				b.AccountStorageExtended = true
			}
			break
		}
	}

	player.ChargedBonuses = b

	if player.Client != nil && b.ExtraBoothSlots != prevBooth {
		// Fiesta.bin.asm 0x0049b388 / 0x0056e136: dat_a65fac default = 5, máximo aceptado = 20 (0x14).
		// Cualquier valor > 0x14 es ignorado por el cliente (JA 0x49b398).
		boothSize := byte(5 + b.ExtraBoothSlots)
		if boothSize > 20 {
			boothSize = 20
		}
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_CHARGED_BOOTHSLOTSIZE_CMD)
		pw.WriteByte(boothSize)
		_ = player.Client.SendPacket(pw)
	}
	if player.Char != nil {
		h.syncPlayerEquipsAndStats(player)
	}
}

// cancelPendingItemUse cancela un casteo de ítem en progreso y emite PROTO_NC_ACT_CANCELCASTBAR (0x2048).
func (h *Handler) cancelPendingItemUse(player *ZonePlayer) {
	if player == nil || player.PendingItemUse == nil {
		return
	}
	player.PendingItemUse = nil
	player.ItemUseEndAt = time.Time{}
	if player.Client != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_CANCELCASTBAR)
		_ = player.Client.SendPacket(pw)
	}
}

// tickPendingItemUse completa el uso de ítem diferido cuando vence CastingTime o lo cancela si el jugador se movió/murió.
func (h *Handler) tickPendingItemUse(player *ZonePlayer, now time.Time) {
	if h == nil || player == nil || player.PendingItemUse == nil || player.Client == nil {
		return
	}
	p := player.PendingItemUse
	if player.State == 3 || (player.Char != nil && (player.Char.XPos != p.StartX || player.Char.YPos != p.StartY)) {
		h.cancelPendingItemUse(player)
		return
	}
	if now.Before(p.CompleteAt) {
		return
	}
	player.PendingItemUse = nil
	player.ItemUseEndAt = time.Time{}
	h.executeItemUseNow(player.Client, player, p.Slot, p.InvenType)
}
