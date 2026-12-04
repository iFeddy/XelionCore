package world

import (
	"encoding/binary"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func readAllWirePackets(conn net.Conn, wait time.Duration) []*protocol.Packet {
	_ = conn.SetReadDeadline(time.Now().Add(wait))
	var out []*protocol.Packet
	hdr := make([]byte, 1)
	for {
		if _, err := conn.Read(hdr); err != nil {
			break
		}
		var n int
		if hdr[0] == 0 {
			ext := make([]byte, 2)
			if _, err := conn.Read(ext); err != nil {
				break
			}
			n = int(binary.LittleEndian.Uint16(ext))
		} else {
			n = int(hdr[0])
		}
		if n < 2 {
			break
		}
		buf := make([]byte, n)
		got := 0
		for got < n {
			k, err := conn.Read(buf[got:])
			if err != nil {
				break
			}
			got += k
		}
		if got < n {
			break
		}
		if p := protocol.NewPacket(buf); p != nil {
			out = append(out, p)
		}
	}
	return out
}

func makeWorldTestClient(t *testing.T, accID int, admin byte, charID int, charName string) (*network.Client, net.Conn) {
	t.Helper()
	srvConn, cliConn := net.Pipe()
	c, err := network.NewClient(srvConn, nil)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	c.AccountID = accID
	c.Admin = admin
	c.CharacterID = charID
	c.CharName = charName
	c.IsAuthenticated = true
	return c, cliConn
}

func TestWhisper_NoDuplicate_And_GMFlagBySenderAdminLevel(t *testing.T) {
	repo := database.NewMemoryCharacterRepositoryWithFile("")
	normalChar := &database.Character{AccountID: 5010, Name: "WhisperPlayer", Slot: 0, AdminLevel: 0}
	gmChar := &database.Character{AccountID: 5020, Name: "WhisperGM", Slot: 0, AdminLevel: 100}
	if err := repo.CreateCharacter(normalChar); err != nil {
		t.Fatalf("CreateCharacter normalChar failed: %v", err)
	}
	if err := repo.CreateCharacter(gmChar); err != nil {
		t.Fatalf("CreateCharacter gmChar failed: %v", err)
	}

	h := NewHandler(repo, nil, nil, "127.0.0.1", 9210)
	// Nota: cuentas normales en tUser tienen nAuthID = 1 (client.Admin == 1)
	cNormal, peerNormal := makeWorldTestClient(t, 5010, 1, normalChar.ID, normalChar.Name)
	defer cNormal.Close()
	defer peerNormal.Close()
	cGM, peerGM := makeWorldTestClient(t, 5020, 4, gmChar.ID, gmChar.Name)
	defer cGM.Close()
	defer peerGM.Close()

	h.mu.Lock()
	h.activeClients[5010] = cNormal
	h.activeClients[5020] = cGM
	h.mu.Unlock()

	// 1. Jugador normal (AdminLevel=0, client.Admin=1) susurra a GM (AdminLevel=100)
	// El GM debe recibir exactamente 1 paquete con flag=0 (normal rosa/violeta), NO azul GM.
	go func() {
		w := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WHISPER_REQ)
		w.WriteByte(0)
		w.WriteString("WhisperGM", 20)
		msg := "Hola GM"
		w.WriteByte(byte(len(msg)))
		w.WriteBytes([]byte(msg))
		h.HandlePacket(cNormal, &protocol.Packet{OpCode: protocol.PROTO_NC_ACT_WHISPER_REQ, Reader: protocol.NewPacketReader(w.Data()[2:])})
	}()

	pktsNormal := readAllWirePackets(peerNormal, 120*time.Millisecond)
	pktsGM := readAllWirePackets(peerGM, 120*time.Millisecond)

	var succCount int
	for _, p := range pktsNormal {
		if p.OpCode == protocol.PROTO_NC_ACT_WHISPERSUCCESS_ACK {
			succCount++
		}
	}
	if succCount != 1 {
		t.Fatalf("expected 1 WHISPERSUCCESS_ACK for sender, got %d", succCount)
	}

	var recvGM []*protocol.Packet
	for _, p := range pktsGM {
		if p.OpCode == protocol.PROTO_NC_ACT_SOMEONEWHISPER_CMD {
			recvGM = append(recvGM, p)
		}
	}
	if len(recvGM) != 1 {
		t.Fatalf("expected exactly 1 SOMEONEWHISPER_CMD for GM receiver (no duplicate), got %d", len(recvGM))
	}
	pay := recvGM[0].Raw[2:]
	if pay[21] != 0 {
		t.Fatalf("Player->GM whisper must have gmFlag=0 (normal pink/violet), got %d", pay[21])
	}
	if gotSender := strings.TrimRight(string(pay[1:21]), "\x00"); gotSender != "WhisperPlayer" {
		t.Fatalf("unexpected sender=%q", gotSender)
	}

	// 2. GM (AdminLevel=100) susurra a Jugador normal (AdminLevel=0)
	// El jugador debe recibir exactamente 1 paquete con flag=1 (azul grande GM).
	// Nota: con net.Pipe() el remitente recibe WHISPERSUCCESS_ACK antes de enviar al destinatario,
	// por lo que leemos peerGM primero (o en paralelo) para no bloquear Write.
	go func() {
		w := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WHISPER_REQ)
		w.WriteByte(0)
		w.WriteString("WhisperPlayer", 20)
		msg := "Hola jugador"
		w.WriteByte(byte(len(msg)))
		w.WriteBytes([]byte(msg))
		h.HandlePacket(cGM, &protocol.Packet{OpCode: protocol.PROTO_NC_ACT_WHISPER_REQ, Reader: protocol.NewPacketReader(w.Data()[2:])})
	}()

	_ = readAllWirePackets(peerGM, 120*time.Millisecond)
	pktsNormal2 := readAllWirePackets(peerNormal, 120*time.Millisecond)

	var recvNormal []*protocol.Packet
	for _, p := range pktsNormal2 {
		if p.OpCode == protocol.PROTO_NC_ACT_SOMEONEWHISPER_CMD {
			recvNormal = append(recvNormal, p)
		}
	}
	if len(recvNormal) != 1 {
		t.Fatalf("expected exactly 1 SOMEONEWHISPER_CMD for normal receiver, got %d", len(recvNormal))
	}
	if recvNormal[0].Raw[2+21] != 1 {
		t.Fatalf("GM->Player whisper must have gmFlag=1 (GM blue), got %d (charID=%d, raw=%x)", recvNormal[0].Raw[2+21], cGM.CharacterID, recvNormal[0].Raw)
	}

	// 3. Susurro a personaje offline -> WHISPERFAIL_ACK (0x0F69)
	go func() {
		w := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_WHISPER_REQ)
		w.WriteByte(0)
		w.WriteString("OfflineGhost", 20)
		msg := "Estas?"
		w.WriteByte(byte(len(msg)))
		w.WriteBytes([]byte(msg))
		h.HandlePacket(cNormal, &protocol.Packet{OpCode: protocol.PROTO_NC_ACT_WHISPER_REQ, Reader: protocol.NewPacketReader(w.Data()[2:])})
	}()
	pktsFail := readAllWirePackets(peerNormal, 120*time.Millisecond)
	foundFail := false
	for _, p := range pktsFail {
		if p.OpCode == protocol.PROTO_NC_ACT_WHISPERFAIL_ACK {
			code, _ := p.Reader.ReadUint16()
			if code != 0x0F69 {
				t.Fatalf("expected offline whisper fail code 0x0F69, got 0x%04X", code)
			}
			foundFail = true
		}
	}
	if !foundFail {
		t.Fatalf("expected PROTO_NC_ACT_WHISPERFAIL_ACK for offline target")
	}
}

func TestPartyAndGuildChat_SingleDelivery(t *testing.T) {
	repo := database.NewMemoryCharacterRepositoryWithFile("")
	ch1 := &database.Character{ID: 1, AccountID: 10, Name: "Leader", Slot: 0, AdminLevel: 100}
	ch2 := &database.Character{ID: 2, AccountID: 20, Name: "Member", Slot: 0, AdminLevel: 0}
	_ = repo.CreateCharacter(ch1)
	_ = repo.CreateCharacter(ch2)

	h := NewHandler(repo, nil, nil, "127.0.0.1", 9210)
	c1, p1 := makeWorldTestClient(t, 10, 4, ch1.ID, ch1.Name)
	defer c1.Close()
	defer p1.Close()
	c2, p2 := makeWorldTestClient(t, 20, 1, ch2.ID, ch2.Name)
	defer c2.Close()
	defer p2.Close()

	h.partyMgr.mu.Lock()
	h.partyMgr.parties[1] = &Party{
		ID: 1,
		Members: []*PartyMember{
			{CharID: ch1.ID, CharName: ch1.Name, Client: c1},
			{CharID: ch2.ID, CharName: ch2.Name, Client: c2},
		},
	}
	h.partyMgr.charToParty[ch1.ID] = 1
	h.partyMgr.charToParty[ch2.ID] = 1
	h.partyMgr.mu.Unlock()

	go func() {
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_PARTYCHAT_REQ)
		req.WriteByte(0)
		msg := "Hola Party"
		req.WriteByte(byte(len(msg)))
		req.WriteBytes([]byte(msg))
		h.HandlePacket(c1, &protocol.Packet{OpCode: protocol.PROTO_NC_ACT_PARTYCHAT_REQ, Reader: protocol.NewPacketReader(req.Data()[2:])})
	}()

	got1 := readAllWirePackets(p1, 100*time.Millisecond)
	got2 := readAllWirePackets(p2, 100*time.Millisecond)
	countOp := func(pkts []*protocol.Packet, op uint16) int {
		n := 0
		for _, p := range pkts {
			if p.OpCode == op {
				n++
			}
		}
		return n
	}
	if countOp(got1, protocol.PROTO_NC_ACT_PARTYCHAT_CMD) != 1 || countOp(got2, protocol.PROTO_NC_ACT_PARTYCHAT_CMD) != 1 {
		t.Fatalf("expected exactly 1 PARTYCHAT_CMD per party member, got m1=%d m2=%d",
			countOp(got1, protocol.PROTO_NC_ACT_PARTYCHAT_CMD), countOp(got2, protocol.PROTO_NC_ACT_PARTYCHAT_CMD))
	}
}
