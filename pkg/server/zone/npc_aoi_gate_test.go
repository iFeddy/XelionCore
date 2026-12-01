package zone

import (
	"bytes"
	"encoding/binary"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

type aoiCaptureConn struct {
	buf bytes.Buffer
}

func (c *aoiCaptureConn) Read(b []byte) (int, error)         { return 0, net.ErrClosed }
func (c *aoiCaptureConn) Write(b []byte) (int, error)        { return c.buf.Write(b) }
func (c *aoiCaptureConn) Close() error                       { return nil }
func (c *aoiCaptureConn) LocalAddr() net.Addr                { return &net.TCPAddr{} }
func (c *aoiCaptureConn) RemoteAddr() net.Addr               { return &net.TCPAddr{} }
func (c *aoiCaptureConn) SetDeadline(t time.Time) error      { return nil }
func (c *aoiCaptureConn) SetReadDeadline(t time.Time) error  { return nil }
func (c *aoiCaptureConn) SetWriteDeadline(t time.Time) error { return nil }

func decodeCapturedPackets(t *testing.T, raw []byte) []struct {
	OpCode  uint16
	Payload []byte
} {
	t.Helper()
	var out []struct {
		OpCode  uint16
		Payload []byte
	}
	pos := 0
	for pos < len(raw) {
		var plen int
		if raw[pos] != 0 {
			plen = int(raw[pos])
			pos++
		} else {
			if pos+3 > len(raw) {
				t.Fatalf("truncated extended length at %d", pos)
			}
			plen = int(binary.LittleEndian.Uint16(raw[pos+1 : pos+3]))
			pos += 3
		}
		if pos+plen > len(raw) || plen < 2 {
			t.Fatalf("truncated packet len=%d at %d (total=%d)", plen, pos, len(raw))
		}
		op := binary.LittleEndian.Uint16(raw[pos : pos+2])
		payload := make([]byte, plen-2)
		copy(payload, raw[pos+2:pos+plen])
		out = append(out, struct {
			OpCode  uint16
			Payload []byte
		}{OpCode: op, Payload: payload})
		pos += plen
	}
	return out
}

func TestRouNGateToWhereResolution(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	mm := NewMapManager(ds.FieldStore)
	mm.SetNPCStore(ds.NPCStore, ds.MobInfoSHN)
	mm.SetDataStore(ds)
	rouN := mm.GetOrCreateMap("RouN")
	if rouN == nil {
		t.Fatal("RouN map not created")
	}

	want := map[string]string{
		"GateRou1":   "RouCos02",
		"GateRou2":   "RouCos01",
		"GateRou4":   "RouCos03",
		"Fbattle011": "Fbattle01",
		"SD_Vale011": "SD_Vale01",
	}
	found := make(map[string]string)
	for _, g := range rouN.GetGates() {
		found[g.RoleArg] = g.GateToWhere
		if exp, ok := want[g.RoleArg]; ok {
			if g.GateToWhere != exp {
				t.Errorf("gate %s: GateToWhere=%q, want %q", g.RoleArg, g.GateToWhere, exp)
			}
			// Verificar serialización exacta en PROTO_NC_BRIEFINFO_MOB_CMD (Zone.exe so_SetGateBriefInform @ 0x00557BC0)
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MOB_CMD)
			pw.WriteByte(1)
			g.WriteRegenMob(pw)
			data := pw.Data()
			// 2B opcode + 1B mobnum + 0x0E flagstate + 0x0F gate2where(12B)
			entry := data[3:]
			if entry[0x0E] != 1 {
				t.Errorf("gate %s: flagstate=%d, want 1", g.RoleArg, entry[0x0E])
			}
			gotWhere := strings.TrimRight(string(entry[0x0F:0x0F+12]), "\x00")
			if gotWhere != exp {
				t.Errorf("gate %s serialized gate2where=%q, want %q", g.RoleArg, gotWhere, exp)
			}
		}
	}
	for arg := range want {
		if _, ok := found[arg]; !ok {
			t.Errorf("expected gate %s in RouN, not found", arg)
		}
	}
}

func TestNPCReenterAOISendsBriefInfoMob(t *testing.T) {
	zMap := NewZoneMap(150, "RouN", "Roumen")
	julia := &ZoneNPC{
		Handle: 50,
		MobID:  29,
		Name:   "RouSoulMctJulia",
		Map:    "RouN",
		X:      7305,
		Y:      8999,
		Role:   "Merchant",
	}
	zMap.mu.Lock()
	zMap.npcs[julia.Handle] = julia
	zMap.grid.AddEntity(julia)
	zMap.mu.Unlock()

	cc := &aoiCaptureConn{}
	cli, _ := network.NewClient(cc, nil)
	player := &ZonePlayer{
		MapObjectID: 1,
		Client:      cli,
		CurrentMap:  zMap,
		Char:        &database.Character{ID: 1, Name: "Hero", XPos: 7305, YPos: 8999},
	}
	zMap.grid.AddEntity(player)

	// 1. Alejarse de Julia (cruzar varias celdas AOI) -> debe recibir BRIEFINFODELETE para handle 50
	cc.buf.Reset()
	movePw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_MOVERUN_CMD)
	zMap.syncMoveAOI(player, 1000, 1000, movePw)
	pktsOut := decodeCapturedPackets(t, cc.buf.Bytes())
	gotDelete := false
	for _, pkt := range pktsOut {
		if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD && len(pkt.Payload) >= 2 {
			if binary.LittleEndian.Uint16(pkt.Payload[0:2]) == julia.Handle {
				gotDelete = true
			}
		}
	}
	if !gotDelete {
		t.Fatalf("expected BRIEFINFODELETE for Julia (handle %d) when leaving AOI", julia.Handle)
	}

	// 2. Volver cerca de Julia -> debe recibir PROTO_NC_BRIEFINFO_MOB_CMD (0x1C09) con handle 50
	cc.buf.Reset()
	zMap.syncMoveAOI(player, 7305, 8999, movePw)
	pktsIn := decodeCapturedPackets(t, cc.buf.Bytes())
	gotRespawn := false
	for _, pkt := range pktsIn {
		if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_MOB_CMD && len(pkt.Payload) >= 3 {
			// Payload: 1B mobnum + 149B entry (primeros 2B = handle)
			if binary.LittleEndian.Uint16(pkt.Payload[1:3]) == julia.Handle {
				gotRespawn = true
			}
		}
	}
	if !gotRespawn {
		t.Fatalf("expected PROTO_NC_BRIEFINFO_MOB_CMD (0x1C09) re-sending Julia (handle %d) on AOI re-entry", julia.Handle)
	}
}
