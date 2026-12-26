package world

import (
	"bytes"
	"encoding/binary"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/field"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/s2s"
)

type worldCaptureConn30F struct {
	buf bytes.Buffer
}

func (c *worldCaptureConn30F) Read(b []byte) (int, error)         { return 0, net.ErrClosed }
func (c *worldCaptureConn30F) Write(b []byte) (int, error)        { return c.buf.Write(b) }
func (c *worldCaptureConn30F) Close() error                       { return nil }
func (c *worldCaptureConn30F) LocalAddr() net.Addr                { return &net.TCPAddr{} }
func (c *worldCaptureConn30F) RemoteAddr() net.Addr               { return &net.TCPAddr{} }
func (c *worldCaptureConn30F) SetDeadline(t time.Time) error      { return nil }
func (c *worldCaptureConn30F) SetReadDeadline(t time.Time) error  { return nil }
func (c *worldCaptureConn30F) SetWriteDeadline(t time.Time) error { return nil }

func TestWorldFase30F_MapRegistAndIndunRankTabs(t *testing.T) {
	h := NewHandler(nil, nil, nil, "127.0.0.1", 9210)

	// 1. Registro S2S 0x180F y 0xA419 desde ZoneService #3
	h.HandleZoneEvent(3, s2s.Event{
		Symbol: "wms_NC_MAP_REGIST_CMD",
		Payload: map[string]interface{}{
			"maps": []string{"Rou", "AdlVal01"},
		},
	})
	h.HandleZoneEvent(3, s2s.Event{
		Symbol: "wms_NC_INSTANCE_DUNGEON_MAP_REGIST_CMD",
		Payload: map[string]interface{}{
			"induns": []map[string]interface{}{
				{"map_id": "AdlF", "mode_id_lv": 1, "id_no": 8, "zone_no": 3},
			},
		},
	})

	if z, ok := h.zoneMapRegistry.ResolveZoneForMap("AdlF"); !ok || z != 3 {
		t.Fatalf("expected AdlF registered on zone 3, got zone=%d ok=%v", z, ok)
	}
	if len(h.zoneMapRegistry.RegisteredInstanceDungeons()) != 1 {
		t.Fatalf("expected 1 registered instance dungeon")
	}

	// 2. Guardar ranking de instancia vía S2S 0xA414 y consultar pestañas 0xA41B..0xA41E
	h.HandleZoneEvent(3, s2s.Event{
		Symbol: "wms_NC_INSTANCE_DUNGEON_RANK_SAVE_WORLD_CMD",
		Payload: map[string]interface{}{
			"map_id":         "AdlF",
			"mode_id_lv":     1,
			"char_id":        101,
			"char_name":      "HeroRank",
			"char_class":     5,
			"clear_time_sec": 320,
			"damage_dealt":   950000,
			"damage_taken":   12000,
			"healing_done":   45000,
		},
	})

	conn := &worldCaptureConn30F{}
	cli, err := network.NewClient(conn, nil)
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	cli.CharName = "HeroRank"

	req := protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_DAMAGEDEALT_REQ)
	req.WriteString("AdlF", 12)
	req.WriteByte(1)
	h.handleBattleRankClearTime(cli, protocol.NewPacket(req.Data()))

	raw := conn.buf.Bytes()
	if len(raw) < 2+19 {
		t.Fatalf("expected 0xA421 response >= 21 bytes, got %d", len(raw))
	}
	// Strip wire framing (len + opcode): verificar que incluyó 1 registro (nCount == 1)
	// Encabezado wire: 1B len (o 3B si >=255), 2B opcode
	op := binary.LittleEndian.Uint16(raw[1:3])
	if op != protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_DAMAGEDEALT_ACK {
		t.Errorf("expected opcode 0x%04X, got 0x%04X", protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_DAMAGEDEALT_ACK, op)
	}
	payload := raw[3:]
	if len(payload) != 19+32 {
		t.Fatalf("expected 0xA421 payload size 51B (19 + 1*32B SHINE_INDUN_RANK_CLIENT_VALUE), got %d", len(payload))
	}
	if payload[18] != 1 {
		t.Errorf("expected nCount=1 in DamageDealt rank tab, got %d", payload[18])
	}
	if gotVal := binary.LittleEndian.Uint64(payload[19+24 : 19+32]); gotVal != 950000 {
		t.Errorf("expected SHINE_INDUN_RANK_CLIENT_VALUE.nValue at +24 == 950000, got %d", gotVal)
	}

	// MyRank (0xA41E -> 0xA424, 62B exactos PDB: +0x02 Prev, +0x20 Curr)
	conn.buf.Reset()
	myReq := protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_TAB_MYRANK_REQ)
	myReq.WriteString("AdlF", 12)
	myReq.WriteByte(1)
	h.handleBattleRankMyScore(cli, protocol.NewPacket(myReq.Data()))
	rawMy := conn.buf.Bytes()
	if len(rawMy) != 3+62 {
		t.Fatalf("expected 0xA424 wire size 65B (3+62), got %d", len(rawMy))
	}
	myPay := rawMy[3:]
	if currDealt := binary.LittleEndian.Uint64(myPay[32:40]); currDealt != 950000 {
		t.Errorf("expected nCurrDamageDealt at +0x20 == 950000, got %d", currDealt)
	}
	if currTaken := binary.LittleEndian.Uint64(myPay[40:48]); currTaken != 12000 {
		t.Errorf("expected nCurrDamageTaken at +0x28 == 12000, got %d", currTaken)
	}
	if currHeal := binary.LittleEndian.Uint64(myPay[48:56]); currHeal != 45000 {
		t.Errorf("expected nCurrHealingDone at +0x30 == 45000, got %d", currHeal)
	}

	// Full Rank Req (0xA41A -> 0xA41F, 1972B exactos PDB)
	conn.buf.Reset()
	fullReq := protocol.NewPacketWriter(protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_REQ)
	fullReq.WriteUint16(1)
	fullReq.WriteString("AdlF", 12)
	fullReq.WriteByte(1)
	h.handleBattleRankFullReq(cli, protocol.NewPacket(fullReq.Data()))
	rawFull := conn.buf.Bytes()
	// Frame largo: 1B(0) + 2B(len=1974) + 2B(op=0xA41F) + 1972B payload = 1977B
	if len(rawFull) != 5+1972 {
		t.Fatalf("expected 0xA41F wire size 1977B (5+1972), got %d", len(rawFull))
	}
	if gotOp := binary.LittleEndian.Uint16(rawFull[3:5]); gotOp != protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_ACK {
		t.Errorf("expected opcode 0x%04X, got 0x%04X", protocol.PROTO_NC_INSTANCE_DUNGEON_RANK_ACK, gotOp)
	}

	// 3. Validación FieldAttr.Permissions.CanParty en WorldService (GuildT01 bloquea, Rou permite)
	fieldStore, err := field.Load(filepath.Join("..", "..", "..", "data", "World", "Map"))
	if err != nil {
		t.Fatalf("field.Load failed: %v", err)
	}
	repo := database.NewMemoryCharacterRepositoryWithFile("")
	chGT := &database.Character{AccountID: 1, Name: "GTFighter", TownName: "GuildT01", Level: 50}
	chRou := &database.Character{AccountID: 2, Name: "RouAlly", TownName: "Rou", Level: 50}
	_ = repo.CreateCharacter(chGT)
	_ = repo.CreateCharacter(chRou)

	hw := NewHandler(repo, nil, &WorldDataStore{Fields: fieldStore}, "127.0.0.1", 9210)
	if hw.canMapAllowParty("GuildT01") {
		t.Errorf("expected WorldService CanParty=false on GuildT01")
	}
	if !hw.canMapAllowParty("Rou") {
		t.Errorf("expected WorldService CanParty=true on Rou")
	}
	if hw.canCharNameUseParty("GTFighter") {
		t.Errorf("expected GTFighter on GuildT01 rejected for party")
	}
	if !hw.canCharNameUseParty("RouAlly") {
		t.Errorf("expected RouAlly on Rou allowed for party")
	}
}
