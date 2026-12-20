package zone

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestMailboxFullLifecycle(t *testing.T) {
	h, _, sender, conn := setupItemBlockTestEnv(t)
	repo := h.charRepo

	// Configurar dinero e ítem en el remitente
	sender.Char.TCharacterState.Money = 5000
	attached := &database.Item{
		Owner:       sender.Char.ID,
		ItemID:      5001,
		StorageType: 9,
		Storage:     2,
		Flags:       3,
	}
	if err := repo.CreateItem(attached); err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}

	// 1. Enviar correo a sí mismo con 1200 copper y el ítem del slot 2
	conn.clear()
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_SEND_REQ)
	writeFixedString(pw, sender.Char.Name, 16)
	pw.WriteUint32(0) // flags = Inbox normal
	writeFixedString(pw, "Hola Xelion", 32)
	writeFixedString(pw, "Probando el correo oficial 10.7.2", 512)
	pw.WriteUint32(1200)
	pw.WriteUint32(2) // slot 2
	h.handleMailSendReq(sender.Client, protocol.NewPacket(pw.Data()))

	sendOK := false
	for _, p := range conn.findByOpcode(protocol.PROTO_NC_MAIL_SEND_ACK) {
		if len(p.Payload) >= 2 && binary.LittleEndian.Uint16(p.Payload[0:2]) == 0 {
			sendOK = true
		}
	}
	if !sendOK {
		t.Fatalf("expected PROTO_NC_MAIL_SEND_ACK(0)")
	}
	if sender.Char.TCharacterState.Money != 3800 {
		t.Fatalf("sender money after send = %d, want 3800", sender.Char.TCharacterState.Money)
	}
	if h.findItemAt(sender.Char.ID, 9, 2) != nil {
		t.Fatalf("slot 2 should be empty after mailing item")
	}

	// 2. Abrir Mailbox (0xD815) -> OPEN_ACK(unread=1) + LIST_ACK(count=1)
	conn.clear()
	openPw := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_OPEN_REQ)
	h.handleMailOpenReq(sender.Client, protocol.NewPacket(openPw.Data()))

	foundOpen := false
	for _, p := range conn.findByOpcode(protocol.PROTO_NC_MAIL_OPEN_ACK) {
		if len(p.Payload) >= 6 &&
			binary.LittleEndian.Uint16(p.Payload[0:2]) == 0 &&
			binary.LittleEndian.Uint32(p.Payload[2:6]) == 1 {
			foundOpen = true
		}
	}
	var mailID uint32
	for _, p := range conn.findByOpcode(protocol.PROTO_NC_MAIL_LIST_ACK) {
		if len(p.Payload) >= 6 && p.Payload[1] == 1 {
			mailID = binary.LittleEndian.Uint32(p.Payload[2:6])
		}
	}
	if !foundOpen || mailID == 0 {
		t.Fatalf("expected OPEN_ACK(unread=1) and LIST_ACK(mailID>0), got open=%v mailID=%d", foundOpen, mailID)
	}

	// 3. Reclamar adjuntos (0xD80F) -> devuelve 1200 copper + ítem 5001 (x3)
	conn.clear()
	claimPw := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_CLAIM_REQ)
	claimPw.WriteUint32(mailID)
	claimPw.WriteByte(0) // claim all
	h.handleMailClaimReq(sender.Client, protocol.NewPacket(claimPw.Data()))

	if sender.Char.TCharacterState.Money != 5000 {
		t.Fatalf("money after claim = %d, want 5000", sender.Char.TCharacterState.Money)
	}
	items, _ := repo.GetCharacterItems(sender.Char.ID)
	foundClaimed := false
	for _, it := range items {
		if it.StorageType == 9 && it.ItemID == 5001 && it.Flags == 3 {
			foundClaimed = true
		}
	}
	if !foundClaimed {
		t.Fatalf("claimed item 5001 (x3) not found in Box 9")
	}

	// 4. Eliminar correo ahora sin adjuntos (0xD812)
	conn.clear()
	delPw := protocol.NewPacketWriter(protocol.PROTO_NC_MAIL_DELETE_REQ)
	delPw.WriteUint32(mailID)
	delPw.WriteByte(0)
	h.handleMailDeleteReq(sender.Client, protocol.NewPacket(delPw.Data()))

	delOK := false
	for _, p := range conn.findByOpcode(protocol.PROTO_NC_MAIL_DELETE_ACK) {
		if len(p.Payload) >= 6 && binary.LittleEndian.Uint16(p.Payload[4:6]) == 0 {
			delOK = true
		}
	}
	if !delOK {
		t.Fatalf("expected DELETE_ACK(0)")
	}
	rem, _ := repo.ListMails(sender.Char.ID, false)
	if len(rem) != 0 {
		t.Fatalf("expected 0 remaining mails, got %d", len(rem))
	}
}
