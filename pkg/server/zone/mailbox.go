package zone

import (
	"fmt"
	"math"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Mailbox (Dept 0x36 = 54) — 10.7.2/Fiesta.exe parity.
// Opcodes verificados en 10.7.2/Fiesta.exe @ 0x58b400 y 0x5c6e50..0x5c7130:
//   - 0xD815 PROTO_NC_MAIL_OPEN_REQ   -> 0xD816 OPEN_ACK + 0xD808 LIST_ACK
//   - 0xD807 PROTO_NC_MAIL_LIST_REQ   -> 0xD808 LIST_ACK
//   - 0xD80C PROTO_NC_MAIL_TAB_REQ    -> 0xD808 LIST_ACK (tab 0 = Inbox, 1 = Gift)
//   - 0xD802 PROTO_NC_MAIL_READ_REQ   -> 0xD803 READ_ACK
//   - 0xD804 PROTO_NC_MAIL_SEND_REQ   -> 0xD805 SEND_ACK (+ 0xD81B UNREAD_CMD al destinatario)
//   - 0xD80F PROTO_NC_MAIL_CLAIM_REQ  -> 0xD810 CLAIM_ACK (+ 0xD808 LIST_ACK)
//   - 0xD812 PROTO_NC_MAIL_DELETE_REQ -> 0xD813 DELETE_ACK (+ 0xD808 LIST_ACK)

func writeFixedString(pw *protocol.PacketWriter, s string, size int) {
	buf := make([]byte, size)
	copy(buf, []byte(s))
	pw.WriteBytes(buf)
}

func readFixedString(pr *protocol.PacketReader, size int) (string, error) {
	b, err := pr.ReadBytes(size)
	if err != nil {
		return "", err
	}
	for i, c := range b {
		if c == 0 {
			return strings.TrimSpace(string(b[:i])), nil
		}
	}
	return strings.TrimSpace(string(b)), nil
}

func (h *Handler) sendMailListAck(client *network.Client, charNo int, giftOnly bool) {
	if h.charRepo == nil {
		return
	}
	mails, err := h.charRepo.ListMails(charNo, giftOnly)
	if err != nil {
		return
	}
	if len(mails) > 50 {
		mails = mails[:50]
	}

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_LIST_ACK)
	if giftOnly {
		pw.WriteByte(1)
	} else {
		pw.WriteByte(0)
	}
	pw.WriteByte(byte(len(mails)))
	for _, m := range mails {
		pw.WriteUint32(m.ID)
		if m.IsRead {
			pw.WriteByte(1)
		} else {
			pw.WriteByte(0)
		}
		if m.ItemID > 0 {
			pw.WriteByte(1)
		} else {
			pw.WriteByte(0)
		}
		pw.WriteUint16(m.ItemID)
		pw.WriteUint32(uint32(m.Money))
		pw.WriteUint32(uint32(m.CreatedAt.Unix()))
		writeFixedString(pw, m.SenderName, 16)
		writeFixedString(pw, m.Subject, 32)
	}
	_ = client.SendPacket(pw)
}

// handleMailOpenReq (0xD815): botón Mailbox del inventario.
func (h *Handler) handleMailOpenReq(client *network.Client, _ *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	unread, _ := h.charRepo.CountUnreadMails(player.Char.ID)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_OPEN_ACK)
	ack.WriteUint16(0) // err = OK
	ack.WriteUint32(uint32(unread))
	_ = client.SendPacket(ack)

	h.sendMailListAck(client, player.Char.ID, false)
}

// handleMailListReq (0xD807): refrescar bandeja de entrada.
func (h *Handler) handleMailListReq(client *network.Client, _ *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	h.sendMailListAck(client, player.Char.ID, false)
}

// handleMailTabReq (0xD80C): cambiar tab (0 = Inbox, 1 = Gift/System).
func (h *Handler) handleMailTabReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	tab, err := pkt.Reader.ReadByte()
	if err != nil {
		tab = 0
	}
	h.sendMailListAck(client, player.Char.ID, tab != 0)
}

// handleMailReadReq (0xD802): leer un correo y marcarlo como leído.
func (h *Handler) handleMailReadReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	mailID, err := pkt.Reader.ReadUint32()
	if err != nil {
		return
	}
	_, _ = pkt.Reader.ReadUint32() // flags

	m, err := h.charRepo.GetMail(mailID, player.Char.ID)
	if err != nil || m == nil {
		return
	}
	if !m.IsRead {
		_ = h.charRepo.MarkMailRead(mailID, player.Char.ID)
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_READ_ACK)
	ack.WriteUint32(m.ID)
	ack.WriteUint32(uint32(m.Money))
	ack.WriteUint16(m.ItemID)
	ack.WriteUint16(uint16(m.ItemLot))
	ack.WriteByte(m.ItemUpgrade)
	writeFixedString(ack, m.SenderName, 16)
	writeFixedString(ack, m.Subject, 32)
	writeFixedString(ack, m.Body, 512)
	_ = client.SendPacket(ack)
}

// handleMailSendReq (0xD804, 572 bytes exactos de 10.7.2 @ 0x5c6e50):
//   [0..15]    char[16] recipientName
//   [16..19]   uint32   flags (bit 0 = gift)
//   [20..51]   char[32] subject
//   [52..563]  char[512] body
//   [564..567] uint32   money (copper)
//   [568..571] uint32   itemInvenSlot (0xFFFFFFFF = sin ítem)
func (h *Handler) handleMailSendReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	sendAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_SEND_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	// Anti-duplicación: prohibir envío de correo mientras hay Trade/Booth activo o estado inválido
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(1)
		return
	}

	toName, err := readFixedString(pkt.Reader, 16)
	if err != nil || toName == "" {
		sendAck(1)
		return
	}
	flags, err := pkt.Reader.ReadUint32()
	if err != nil {
		sendAck(1)
		return
	}
	subject, err := readFixedString(pkt.Reader, 32)
	if err != nil {
		sendAck(1)
		return
	}
	body, err := readFixedString(pkt.Reader, 512)
	if err != nil {
		sendAck(1)
		return
	}
	moneyU32, err := pkt.Reader.ReadUint32()
	if err != nil {
		sendAck(1)
		return
	}
	itemSlotU32, err := pkt.Reader.ReadUint32()
	if err != nil {
		sendAck(1)
		return
	}

	targetChar, err := h.charRepo.GetCharacterByName(toName)
	if err != nil || targetChar == nil {
		sendAck(2) // destinatario no existe
		return
	}

	player.moneyMu.Lock()
	defer player.moneyMu.Unlock()

	money := int64(moneyU32)
	if money > 0 && (player.Char.TCharacterState.Money < 0 || player.Char.TCharacterState.Money < money) {
		sendAck(3) // dinero insuficiente
		return
	}

	var attachedItem *database.Item
	var attachedOpts map[int16]int64
	if itemSlotU32 != 0xFFFFFFFF {
		maxSlots := h.charBagMaxSlots(player.Char.ID, 9)
		if itemSlotU32 >= uint32(maxSlots) {
			sendAck(4) // slot fuera de rango
			return
		}
		attachedItem = h.findItemAt(player.Char.ID, 9, int16(itemSlotU32))
		if attachedItem == nil {
			sendAck(4) // ítem no encontrado
			return
		}
		if h.getBelongRule(attachedItem.ItemID).NoTrade || h.isItemBound(attachedItem) || h.IsPetItemSummoned(player, attachedItem.ItemKey) || h.isChargedItemDuringUse(attachedItem) {
			sendAck(5) // ítem intransferible / ligado / mascota invocada / cash en uso
			return
		}
		if opts, optErr := h.charRepo.GetItemOptions(attachedItem.ItemKey); optErr == nil && len(opts) > 0 {
			attachedOpts = opts
		}
	}

	mail := &database.Mail{
		SenderCharNo:   player.Char.ID,
		SenderName:     player.Char.Name,
		ReceiverCharNo: targetChar.ID,
		ReceiverName:   targetChar.Name,
		Subject:        subject,
		Body:           body,
		Money:          money,
		IsGift:         (flags & 1) != 0,
	}
	if attachedItem != nil {
		mail.ItemID = attachedItem.ItemID
		mail.ItemLot = attachedItem.Flags
		if mail.ItemLot <= 0 {
			mail.ItemLot = 1
		}
		mail.ItemKey = attachedItem.ItemKey
		mail.ItemOptions = attachedOpts
		if upg, ok := attachedOpts[iotUpgradeGrade]; ok && upg > 0 {
			mail.ItemUpgrade = uint8(upg)
		}
		// Anti-duplicación: remover el ítem ANTES de crear el correo; si SendMail falla, revertir con todas sus tItemOptions.
		if err := h.charRepo.DeleteItem(attachedItem.ItemKey); err != nil {
			sendAck(6)
			return
		}
	}

	if _, err := h.charRepo.SendMail(mail); err != nil {
		if attachedItem != nil {
			if cErr := h.charRepo.CreateItem(attachedItem); cErr == nil {
				for k, v := range attachedOpts {
					_ = h.charRepo.SetItemOption(attachedItem.ItemKey, k, v)
				}
			}
		}
		sendAck(6)
		return
	}

	// Descontar dinero y notificar celda vacía al remitente
	if money > 0 {
		player.Char.TCharacterState.Money -= money
		h.syncPlayerMoney(player)
	}
	if attachedItem != nil {
		h.sendCellChangeFull(client, 9, attachedItem.Storage, nil, 0xFFFF)
	}

	sendAck(0)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		var itemKey int64
		var itemID, itemLot int
		if attachedItem != nil {
			itemKey = attachedItem.ItemKey
			itemID = int(attachedItem.ItemID)
			itemLot = int(mail.ItemLot)
		}
		h.gameLogDispatcher.EnqueueTypeC(2, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, targetChar.ID, itemKey, itemID, itemLot, int(money))
	}

	// Notificar al destinatario si está conectado en esta zona
	h.mu.RLock()
	var targetPlayer *ZonePlayer
	for _, p := range h.players {
		if p != nil && p.Char != nil && p.Char.ID == targetChar.ID {
			targetPlayer = p
			break
		}
	}
	h.mu.RUnlock()

	if targetPlayer != nil && targetPlayer.Client != nil {
		unread, _ := h.charRepo.CountUnreadMails(targetChar.ID)
		notify := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_UNREAD_CMD)
		notify.WriteUint32(uint32(unread))
		_ = targetPlayer.Client.SendPacket(notify)
	}
}

// handleMailClaimReq (0xD80F): reclamar dinero y/o ítem adjunto de un correo.
func (h *Handler) handleMailClaimReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	mailID, err := pkt.Reader.ReadUint32()
	if err != nil {
		return
	}
	claimType, err := pkt.Reader.ReadByte()
	if err != nil {
		claimType = 0
	}

	sendClaimAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_CLAIM_ACK)
		ack.WriteUint32(mailID)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendClaimAck(1)
		return
	}

	player.moneyMu.Lock()
	defer player.moneyMu.Unlock()

	m, err := h.charRepo.GetMail(mailID, player.Char.ID)
	if err != nil || m == nil {
		sendClaimAck(1)
		return
	}

	wantMoney := (claimType == 0 || claimType == 1) && m.Money > 0
	wantItem := (claimType == 0 || claimType == 2) && m.ItemID > 0
	if !wantMoney && !wantItem {
		sendClaimAck(1)
		return
	}

	if wantMoney && (player.Char.TCharacterState.Money < 0 || player.Char.TCharacterState.Money > math.MaxInt64-m.Money) {
		sendClaimAck(3) // overflow de Cen
		return
	}

	var freeSlot int16 = -1
	var newItem *database.Item
	if wantItem {
		slot, hasFree := h.findFreeInvenSlotExcluding(player.Char.ID, -1)
		if !hasFree {
			sendClaimAck(2) // inventario lleno
			return
		}
		freeSlot = slot

		lot := m.ItemLot
		if lot <= 0 {
			lot = 1
		}
		newItem = &database.Item{
			ItemKey:     m.ItemKey,
			Owner:       player.Char.ID,
			ItemID:      m.ItemID,
			StorageType: 9,
			Storage:     freeSlot,
			Flags:       lot,
		}
		// Crear ítem + restaurar 100% de tItemOptions antes de limpiar tMail;
		// player.moneyMu serializa reclamos del mismo personaje y si ClaimMailAttachments falla hacemos rollback.
		if err := h.charRepo.CreateItem(newItem); err != nil {
			sendClaimAck(3)
			return
		}
		if len(m.ItemOptions) > 0 {
			for k, v := range m.ItemOptions {
				_ = h.charRepo.SetItemOption(newItem.ItemKey, k, v)
			}
		} else {
			h.initItemDefaultOptions(newItem)
			if m.ItemUpgrade > 0 {
				_ = h.charRepo.SetItemOption(newItem.ItemKey, iotUpgradeGrade, int64(m.ItemUpgrade))
			}
		}
	}

	if err := h.charRepo.ClaimMailAttachments(mailID, player.Char.ID, wantMoney, wantItem); err != nil {
		if newItem != nil {
			_ = h.charRepo.DeleteItem(newItem.ItemKey)
		}
		sendClaimAck(3)
		return
	}

	if wantMoney {
		player.Char.TCharacterState.Money += m.Money
		h.syncPlayerMoney(player)
	}
	if newItem != nil {
		h.sendCellChangeFull(client, 9, freeSlot, newItem, 0xFFFF)
	}

	sendClaimAck(0)
	h.sendMailListAck(client, player.Char.ID, m.IsGift)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		var claimedMoney int
		if wantMoney {
			claimedMoney = int(m.Money)
		}
		var itemKey int64
		var itemID, itemLot int
		if newItem != nil {
			itemKey = newItem.ItemKey
			itemID = int(newItem.ItemID)
			itemLot = int(newItem.Flags)
		}
		h.gameLogDispatcher.EnqueueTypeC(3, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, m.SenderCharNo, itemKey, itemID, itemLot, claimedMoney)
	}
}

// handleMailAttachReq (0xD809): pre-validación de adjunto de inventario antes de enviar correo.
func (h *Handler) handleMailAttachReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	sendAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_SEND_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(1)
		return
	}
	slot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	if int16(slot) >= h.charBagMaxSlots(player.Char.ID, 9) {
		sendAck(4)
		return
	}
	it := h.findItemAt(player.Char.ID, 9, int16(slot))
	if it == nil {
		sendAck(4)
		return
	}
	if h.getBelongRule(it.ItemID).NoTrade || h.isItemBound(it) || h.IsPetItemSummoned(player, it.ItemKey) || h.isChargedItemDuringUse(it) {
		sendAck(5)
		return
	}
	sendAck(0)
}

// handleMailDeleteReq (0xD812): eliminar un correo (o todos los leídos sin adjuntos si deleteAll=1).
func (h *Handler) handleMailDeleteReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	mailID, err := pkt.Reader.ReadUint32()
	if err != nil {
		return
	}
	deleteAll, err := pkt.Reader.ReadByte()
	if err != nil {
		deleteAll = 0
	}

	sendDelAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_DELETE_ACK)
		ack.WriteUint32(mailID)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	if deleteAll != 0 {
		mails, _ := h.charRepo.ListMails(player.Char.ID, false)
		for _, m := range mails {
			if m != nil && m.Money == 0 && m.ItemID == 0 {
				_ = h.charRepo.DeleteMail(m.ID, player.Char.ID)
			}
		}
		sendDelAck(0)
		h.sendMailListAck(client, player.Char.ID, false)
		return
	}

	m, err := h.charRepo.GetMail(mailID, player.Char.ID)
	if err != nil || m == nil {
		sendDelAck(1)
		return
	}
	if m.Money > 0 || m.ItemID > 0 {
		sendDelAck(2) // reclamar adjuntos primero
		return
	}
	if err := h.charRepo.DeleteMail(mailID, player.Char.ID); err != nil {
		sendDelAck(3)
		return
	}

	sendDelAck(0)
	h.sendMailListAck(client, player.Char.ID, m.IsGift)
}

// FormatMailSummary devuelve un resumen legible para logs/debug.
func FormatMailSummary(m *database.Mail) string {
	if m == nil {
		return "<nil>"
	}
	return fmt.Sprintf("Mail#%d from=%s subj=%q money=%d item=%d(x%d)",
		m.ID, m.SenderName, m.Subject, m.Money, m.ItemID, m.ItemLot)
}
