package world

import (
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func readRawPacketFromPipe(t *testing.T, conn net.Conn) (uint16, []byte) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	lenBuf := make([]byte, 1)
	if _, err := conn.Read(lenBuf); err != nil {
		t.Fatalf("failed reading packet len: %v", err)
	}
	pktLen := int(lenBuf[0])
	if pktLen == 0 {
		ext := make([]byte, 2)
		if _, err := conn.Read(ext); err != nil {
			t.Fatalf("failed reading ext packet len: %v", err)
		}
		pktLen = int(binary.LittleEndian.Uint16(ext))
	}
	payload := make([]byte, pktLen)
	read := 0
	for read < pktLen {
		n, err := conn.Read(payload[read:])
		if err != nil {
			t.Fatalf("failed reading packet payload: %v", err)
		}
		read += n
	}
	opcode := binary.LittleEndian.Uint16(payload[:2])
	return opcode, payload[2:]
}

func TestAttendance_ClaimAndSyncParity(t *testing.T) {
	memRepo := database.NewMemoryCharacterRepository()
	h := NewHandler(memRepo, nil, nil, "127.0.0.1", 9015)

	now := time.Now().Local()
	day := now.Day()
	if day > attendCycleDays {
		day = attendCycleDays
	}
	todayIdx := byte(day - 1)
	todayRewardID := byte(day)

	h.dataStore = &WorldDataStore{
		inxToItemID: map[string]uint16{
			"BestLowHpPotion": 1001,
		},
	}
	h.attendance().daily[day] = AttendanceDailyReward{
		Day:      day,
		ItemInx:  "BestLowHpPotion",
		Quantity: 5,
	}

	srvConn, cliConn := net.Pipe()
	defer srvConn.Close()
	defer cliConn.Close()

	client, err := network.NewClient(srvConn, nil)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	client.IsAuthenticated = true
	client.AccountID = 100
	client.CharacterID = 42

	// 1. Primera sincronización (sin asistencias previas) debe enviar 0x10ED con 66 bytes exactos (RewardNum=0)
	go h.sendAttendanceList(client)
	op, body := readRawPacketFromPipe(t, cliConn)
	if op != protocol.PROTO_NC_CHAR_EVENT_ATTENDANCE_LIST_CLIENT_CMD {
		t.Fatalf("expected 0x10ED, got 0x%04X", op)
	}
	if len(body) != 66 {
		t.Fatalf("expected official 66-byte 0x10ED payload when RewardNum=0, got %d bytes", len(body))
	}
	// Verificar tEventStart.tm_year (offset 20) y tm_mon (offset 16)
	tmMon := int32(binary.LittleEndian.Uint32(body[16:20]))
	tmYear := int32(binary.LittleEndian.Uint32(body[20:24]))
	if tmMon != int32(now.Month()-1) || tmYear != int32(now.Year()-1900) {
		t.Fatalf("invalid tEventStart tm: mon=%d year=%d", tmMon, tmYear)
	}
	if body[65] != 0 {
		t.Fatalf("expected RewardNum=0, got %d", body[65])
	}

	// 2. Intentar cobrar antes de cumplir el tiempo online -> 0x10F2 con nError=attendErrNotYet (2)
	reqPayload := []byte{todayIdx, todayRewardID}
	pktNotYet := &protocol.Packet{
		OpCode: protocol.PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_REQ,
		Reader: protocol.NewPacketReader(reqPayload),
	}
	go h.handleAttendanceReward(client, pktNotYet)
	op, body = readRawPacketFromPipe(t, cliConn)
	if op != protocol.PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_ACK {
		t.Fatalf("expected 0x10F2, got 0x%04X", op)
	}
	if len(body) != 4 || binary.LittleEndian.Uint16(body[2:4]) != attendErrNotYet {
		t.Fatalf("expected nError=%d before earning day, got body=%v", attendErrNotYet, body)
	}

	// 3. Registrar asistencia del día (simula JoinKeepTime cumplido) y cobrar -> 0x10F2 con nError=0
	earnedDate := time.Date(now.Year(), now.Month(), day, 0, 0, 0, 0, now.Location())
	if ret, err := memRepo.CheckAttendance(client.CharacterID, earnedDate); err != nil || ret != 0 {
		t.Fatalf("CheckAttendance failed: ret=%d err=%v", ret, err)
	}
	pkt := &protocol.Packet{
		OpCode: protocol.PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_REQ,
		Reader: protocol.NewPacketReader(reqPayload),
	}
	go h.handleAttendanceReward(client, pkt)
	op, body = readRawPacketFromPipe(t, cliConn)
	if op != protocol.PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_ACK {
		t.Fatalf("expected 0x10F2, got 0x%04X", op)
	}
	if len(body) != 4 {
		t.Fatalf("expected 4-byte 0x10F2, got %d", len(body))
	}
	if body[0] != todayIdx || body[1] != todayRewardID || binary.LittleEndian.Uint16(body[2:4]) != attendErrNone {
		t.Fatalf("unexpected 0x10F2 body: %v", body)
	}

	// Verificar que el ítem se entregó al Reward Inventory (nStorageType = 2)
	rewardItems, err := memRepo.GetCharacterItems(client.CharacterID)
	if err != nil {
		t.Fatalf("GetCharacterItems failed: %v", err)
	}
	foundReward := false
	for _, it := range rewardItems {
		if it.StorageType == attendRewardStorage && it.ItemID == 1001 && it.Flags == 5 {
			foundReward = true
			break
		}
	}
	if !foundReward {
		t.Fatalf("expected reward item 1001 x5 in storage %d, got %+v", attendRewardStorage, rewardItems)
	}

	// 4. Reintento duplicado el mismo día -> 0x10F2 con nError=attendErrDup (3)
	pktDup := &protocol.Packet{
		OpCode: protocol.PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_REQ,
		Reader: protocol.NewPacketReader(reqPayload),
	}
	go h.handleAttendanceReward(client, pktDup)
	op, body = readRawPacketFromPipe(t, cliConn)
	if op != protocol.PROTO_NC_CHAR_EVENT_ATTENDANCE_REWARD_ACK {
		t.Fatalf("expected 0x10F2, got 0x%04X", op)
	}
	if binary.LittleEndian.Uint16(body[2:4]) != attendErrDup {
		t.Fatalf("expected nError=%d on duplicate claim, got %v", attendErrDup, body)
	}

	// 5. Segunda sincronización (0x10ED) debe reflejar asistencia y RewardList[0] == todayRewardID (67 bytes exactos)
	go h.sendAttendanceList(client)
	op, body = readRawPacketFromPipe(t, cliConn)
	if op != protocol.PROTO_NC_CHAR_EVENT_ATTENDANCE_LIST_CLIENT_CMD {
		t.Fatalf("expected 0x10ED, got 0x%04X", op)
	}
	if len(body) != 67 {
		t.Fatalf("expected 67-byte 0x10ED payload (66 + 1 reward), got %d", len(body))
	}
	if body[37+todayIdx] != 1 {
		t.Fatalf("expected AttendanceArray[%d] == 1, got %d", todayIdx, body[37+todayIdx])
	}
	if body[65] != 1 || body[66] != todayRewardID {
		t.Fatalf("expected RewardNum=1 and RewardList[0]=%d, got num=%d list=%v", todayRewardID, body[65], body[66:])
	}
}
