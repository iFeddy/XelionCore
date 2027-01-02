package world

import (
	"bytes"
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/s2s"
)

type mockWorldConn struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func newMockWorldConn() *mockWorldConn                { return &mockWorldConn{} }
func (c *mockWorldConn) Read(_ []byte) (int, error)   { return 0, nil }
func (c *mockWorldConn) Write(p []byte) (int, error)  { c.mu.Lock(); defer c.mu.Unlock(); return c.buf.Write(p) }
func (c *mockWorldConn) Close() error                 { return nil }
func (c *mockWorldConn) LocalAddr() net.Addr          { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9012} }
func (c *mockWorldConn) RemoteAddr() net.Addr         { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 55000} }
func (c *mockWorldConn) SetDeadline(time.Time) error  { return nil }
func (c *mockWorldConn) SetReadDeadline(time.Time) error  { return nil }
func (c *mockWorldConn) SetWriteDeadline(time.Time) error { return nil }

func (c *mockWorldConn) findPackets(wantOp uint16) [][]byte {
	c.mu.Lock()
	data := append([]byte(nil), c.buf.Bytes()...)
	c.mu.Unlock()
	var out [][]byte
	off := 0
	for off < len(data) {
		var bodyLen int
		if data[off] != 0 {
			bodyLen = int(data[off])
			off++
		} else {
			if off+3 > len(data) {
				break
			}
			bodyLen = int(binary.LittleEndian.Uint16(data[off+1 : off+3]))
			off += 3
		}
		if bodyLen < 2 || off+bodyLen > len(data) {
			break
		}
		op := binary.LittleEndian.Uint16(data[off : off+2])
		if op == wantOp {
			out = append(out, append([]byte(nil), data[off+2:off+bodyLen]...))
		}
		off += bodyLen
	}
	return out
}

func buildWorldTestPacket(op uint16, payload []byte) *protocol.Packet {
	return &protocol.Packet{
		OpCode: op,
		Reader: protocol.NewPacketReader(payload),
	}
}

func TestWorldModeration_PrisonAuthExpiry_ChatRestrict_SpamerReport_Announce(t *testing.T) {
	repo := database.NewMemoryCharacterRepository()
	ds, _ := LoadWorldDataStore("../../../data")
	h := NewHandler(repo, nil, ds, "127.0.0.1", 9210)

	// Crear 2 personajes: GM (AdminLevel=100) y Normal (AdminLevel=0)
	_ = repo.CreateCharacter(&database.Character{AccountID: 101, Slot: 0, Name: "ModGM", Level: 50, AdminLevel: 100})
	gmChar, _ := repo.GetCharacterByName("ModGM")
	_, _ = repo.SetAdminLevel(gmChar.ID, 100)

	_ = repo.CreateCharacter(&database.Character{AccountID: 102, Slot: 0, Name: "NormalTarget", Level: 20, AdminLevel: 0})
	normChar, _ := repo.GetCharacterByName("NormalTarget")

	gmConn := newMockWorldConn()
	gmClient, _ := network.NewClient(gmConn, nil)
	gmClient.AccountID = 101
	gmClient.CharacterID = gmChar.ID
	gmClient.CharName = gmChar.Name

	normConn := newMockWorldConn()
	normClient, _ := network.NewClient(normConn, nil)
	normClient.AccountID = 102
	normClient.CharacterID = normChar.ID
	normClient.CharName = normChar.Name

	h.mu.Lock()
	h.activeClients[101] = gmClient
	h.activeClients[102] = normClient
	h.mu.Unlock()

	// 1. PRISON rama negativa: jugador normal intenta encarcelar -> err=1
	prisonReq := make([]byte, 102)
	copy(prisonReq[0:20], "ModGM")
	binary.LittleEndian.PutUint16(prisonReq[20:22], 10)
	copy(prisonReq[22:38], "abuse")
	copy(prisonReq[38:102], "test")
	h.HandlePacket(normClient, buildWorldTestPacket(protocol.PROTO_NC_PRISON_ADD_GM_REQ, prisonReq))
	addAcks := normConn.findPackets(protocol.PROTO_NC_PRISON_ADD_GM_ACK)
	if len(addAcks) == 0 || binary.LittleEndian.Uint16(addAcks[0][20:22]) == 0 {
		t.Fatalf("expected non-GM PROTO_NC_PRISON_ADD_GM_REQ to fail with err != 0")
	}

	// 2. PRISON rama positiva: GM encarcela a NormalTarget -> OK_CMD (82B) al preso
	prisonReq2 := make([]byte, 102)
	copy(prisonReq2[0:20], "NormalTarget")
	binary.LittleEndian.PutUint16(prisonReq2[20:22], 15)
	copy(prisonReq2[22:38], "spam")
	copy(prisonReq2[38:102], "mute")
	h.HandlePacket(gmClient, buildWorldTestPacket(protocol.PROTO_NC_PRISON_ADD_GM_REQ, prisonReq2))
	okCmds := normConn.findPackets(protocol.PROTO_NC_PRISON_OK_CMD)
	if len(okCmds) == 0 || len(okCmds[0]) != 82 {
		t.Fatalf("expected PROTO_NC_PRISON_OK_CMD of 82 bytes sent to inmate, got count=%d", len(okCmds))
	}

	// Preso intenta salir antes de tiempo -> err=1 y nPrisonSecond > 0
	h.HandlePacket(normClient, buildWorldTestPacket(protocol.PROTO_NC_PRISON_END_REQ, nil))
	endAcks := normConn.findPackets(protocol.PROTO_NC_PRISON_END_ACK)
	if len(endAcks) == 0 || binary.LittleEndian.Uint16(endAcks[0][0:2]) != 1 || binary.LittleEndian.Uint32(endAcks[0][2:6]) == 0 {
		t.Fatalf("expected early PROTO_NC_PRISON_END_REQ to fail with err=1 and remaining seconds > 0")
	}

	// Expirar condena y liberar
	h.ForcePrisonExpiryForTest("NormalTarget")
	h.HandlePacket(normClient, buildWorldTestPacket(protocol.PROTO_NC_PRISON_END_REQ, nil))
	endAcks = normConn.findPackets(protocol.PROTO_NC_PRISON_END_ACK)
	lastEnd := endAcks[len(endAcks)-1]
	if binary.LittleEndian.Uint16(lastEnd[0:2]) != 0 {
		t.Fatalf("expected expired PROTO_NC_PRISON_END_REQ to succeed with err=0")
	}

	// 3. CHAT_RESTRICT: bloquear GM falla (err=2, bIsGM=1); bloquear jugador normal bloquea whisper
	crGM := make([]byte, 20)
	copy(crGM, "ModGM")
	h.HandlePacket(normClient, buildWorldTestPacket(protocol.PROTO_NC_CHAT_RESTRICT_ADD_REQ, crGM))
	crAcks := normConn.findPackets(protocol.PROTO_NC_CHAT_RESTRICT_ADD_ACK)
	if len(crAcks) == 0 || binary.LittleEndian.Uint16(crAcks[0][0:2]) != 2 || crAcks[0][22] != 1 {
		t.Fatalf("expected blocking GM in NC_CHAT_RESTRICT to return err=2 and bIsGM=1")
	}

	crNorm := make([]byte, 20)
	copy(crNorm, "NormalTarget")
	h.HandlePacket(gmClient, buildWorldTestPacket(protocol.PROTO_NC_CHAT_RESTRICT_ADD_REQ, crNorm))
	h.SendChatRestrictList(gmClient)
	if len(gmConn.findPackets(protocol.PROTO_NC_CHAT_RESTRICT_LIST_CMD)) == 0 {
		t.Fatalf("expected PROTO_NC_CHAT_RESTRICT_LIST_CMD sent")
	}
	if !h.isChatRestricted(gmClient.AccountID, "NormalTarget") {
		t.Fatalf("expected NormalTarget to be in gmClient chat restrict list")
	}

	// 4. SpamerReport.shn (SR_Number=5): 4 reportes no bloquean, 5to sí
	cfg := h.GetSpamerReportConfig()
	if cfg.SRTerm != 3600 || cfg.SRNumber != 5 {
		t.Fatalf("expected SpamerReport.shn SR_Term=3600, SR_Number=5, got %+v", cfg)
	}
	for repAcc := 200; repAcc < 204; repAcc++ {
		if trig, _, _ := h.recordSpammerReport(repAcc, normChar.ID, h.mod().spamBlockedTo[0]); trig {
			t.Fatalf("should not trigger before SR_Number=5")
		}
	}

	// 5. S2S Announce Z2W -> W2C broadcast
	h.HandleZoneEvent(0, s2s.Event{
		Symbol: "wms_NC_ANNOUNCE_Z2W_CMD",
		Payload: map[string]interface{}{
			"type":    4,
			"message": "Hero reached level 20!",
		},
	})
	if len(normConn.findPackets(protocol.PROTO_NC_ANNOUNCE_W2C_CMD)) == 0 {
		t.Fatalf("expected PROTO_NC_ANNOUNCE_W2C_CMD broadcast to world clients")
	}
}
