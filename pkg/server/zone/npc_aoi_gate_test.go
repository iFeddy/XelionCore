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

func TestNPCVisibleAcrossMapAndVanishDeletes(t *testing.T) {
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

	slime := NewZoneMonster(51, 1, "Slime", "RouN", 7305, 8999, 0, 1, 100, 10, 5, 5, 5, 10, 10, 5, 10)
	zMap.AddMonster(slime)

	cc := &aoiCaptureConn{}
	cli, _ := network.NewClient(cc, nil)
	player := &ZonePlayer{
		MapObjectID: 1,
		Client:      cli,
		CurrentMap:  zMap,
		Char:        &database.Character{ID: 1, Name: "Hero", XPos: 7305, YPos: 8999},
	}
	zMap.mu.Lock()
	zMap.players[player.MapObjectID] = player
	zMap.grid.AddEntity(player)
	zMap.mu.Unlock()

	// 1. Alejarse de Julia y del Slime -> Slime SÍ recibe BRIEFINFODELETE, Julia NO (permanece en minimapa)
	cc.buf.Reset()
	movePw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_MOVERUN_CMD)
	zMap.syncMoveAOI(player, 1000, 1000, movePw)
	pktsOut := decodeCapturedPackets(t, cc.buf.Bytes())
	gotDeleteNPC := false
	gotDeleteMob := false
	for _, pkt := range pktsOut {
		if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD && len(pkt.Payload) >= 2 {
			hnd := binary.LittleEndian.Uint16(pkt.Payload[0:2])
			if hnd == julia.Handle {
				gotDeleteNPC = true
			}
			if hnd == slime.Handle {
				gotDeleteMob = true
			}
		}
	}
	if gotDeleteNPC {
		t.Fatalf("did NOT expect BRIEFINFODELETE for ZoneNPC Julia (handle %d) when leaving AOI", julia.Handle)
	}
	if !gotDeleteMob {
		t.Fatalf("expected BRIEFINFODELETE for ZoneMonster Slime (handle %d) when leaving AOI", slime.Handle)
	}

	// 2. Volver cerca -> Slime se reenvía, Julia NO se duplica
	cc.buf.Reset()
	zMap.syncMoveAOI(player, 7305, 8999, movePw)
	pktsIn := decodeCapturedPackets(t, cc.buf.Bytes())
	gotMobRespawn := false
	gotNPCDup := false
	for _, pkt := range pktsIn {
		if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_MOB_CMD && len(pkt.Payload) >= 3 {
			hnd := binary.LittleEndian.Uint16(pkt.Payload[1:3])
			if hnd == slime.Handle {
				gotMobRespawn = true
			}
			if hnd == julia.Handle {
				gotNPCDup = true
			}
		}
	}
	if !gotMobRespawn {
		t.Fatalf("expected ZoneMonster Slime (handle %d) to be re-sent on AOI re-entry", slime.Handle)
	}
	if gotNPCDup {
		t.Fatalf("did NOT expect ZoneNPC Julia (handle %d) to be duplicated on AOI re-entry", julia.Handle)
	}

	// 3. NPCVanish (script dinámico) SÍ debe emitir BRIEFINFODELETE al mapa
	cc.buf.Reset()
	zMap.bridgeNPCVanish(uint32(julia.Handle))
	pktsVanish := decodeCapturedPackets(t, cc.buf.Bytes())
	gotVanish := false
	for _, pkt := range pktsVanish {
		if pkt.OpCode == protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD && len(pkt.Payload) >= 2 {
			if binary.LittleEndian.Uint16(pkt.Payload[0:2]) == julia.Handle {
				gotVanish = true
			}
		}
	}
	if !gotVanish {
		t.Fatalf("expected bridgeNPCVanish to broadcast BRIEFINFODELETE for Julia (handle %d)", julia.Handle)
	}
}

func TestGateWarpUsesRoleArgWhileMinimapKeepsGateToWhere(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}

	link, ok := ds.NPCStore.GetLinkByArg("GateEld2")
	if !ok {
		t.Fatal("expected GateEld2 in LinkTable.json")
	}
	if link.MapClient != "EldPri01" {
		t.Fatalf("expected GateEld2 MapClient=EldPri01, got %q", link.MapClient)
	}

	mm := NewMapManager(ds.FieldStore)
	mm.SetNPCStore(ds.NPCStore, ds.MobInfoSHN)
	mm.SetDataStore(ds)
	eldMap := mm.GetOrCreateMap("Eld")
	if eldMap == nil {
		t.Fatal("Eld map not created")
	}

	gate := &ZoneNPC{
		Handle:      700,
		MobID:       100,
		Name:        "GateEld2",
		Role:        "Gate",
		RoleArg:     "GateEld2",
		IsGate:      true,
		GateToWhere: "EldPri01",
		X:           1000,
		Y:           1000,
	}

	// 1. El minimapa conserva GateToWhere = "EldPri01"
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MOB_CMD)
	pw.WriteByte(1)
	gate.WriteRegenMob(pw)
	entry := pw.Data()[3:]
	gotWhere := strings.TrimRight(string(entry[0x0F:0x0F+12]), "\x00")
	if gotWhere != "EldPri01" {
		t.Fatalf("minimap gate2where=%q, want EldPri01", gotWhere)
	}

	// 2. GateLinkArg() devuelve "GateEld2" (con fallback a GateToWhere si RoleArg == "")
	if gate.GateLinkArg() != "GateEld2" {
		t.Fatalf("GateLinkArg()=%q, want GateEld2", gate.GateLinkArg())
	}
	fallbackGate := &ZoneNPC{IsGate: true, GateToWhere: "GateRou1"}
	if fallbackGate.GateLinkArg() != "GateRou1" {
		t.Fatalf("fallback GateLinkArg()=%q, want GateRou1", fallbackGate.GateLinkArg())
	}

	// 3. sendGateConfirmMenu guarda PendingGateWarpArg = "GateEld2" (no "EldPri01")
	cc := &aoiCaptureConn{}
	client, _ := network.NewClient(cc, nil)
	player := &ZonePlayer{
		Client:      client,
		MapObjectID: 1,
		CurrentMap:  eldMap,
		Char: &database.Character{
			ID: 1, Name: "PortalTester", Level: 50, XPos: 1000, YPos: 1000,
		},
	}
	h := &Handler{
		dataStore:  ds,
		mapManager: mm,
	}
	h.sendGateConfirmMenu(player, gate)
	if player.PendingGateWarpArg != "GateEld2" {
		t.Fatalf("PendingGateWarpArg=%q, want GateEld2", player.PendingGateWarpArg)
	}

	// 4. triggerGateWarp con GateLinkArg() resuelve "GateEld2" en LinkTable y emite PROTO_NC_MAP_LINKOTHER_CMD (0x1807) hacia EldPri01
	cc.buf.Reset()
	h.triggerGateWarp(player, gate.GateLinkArg())
	pkts := decodeCapturedPackets(t, cc.buf.Bytes())
	gotLinkOther := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_MAP_LINKOTHER_CMD || pkt.OpCode == protocol.PROTO_NC_MAP_LINKSAME_CMD {
			gotLinkOther = true
		}
	}
	if !gotLinkOther {
		t.Fatalf("expected triggerGateWarp(GateEld2) to send MAP_LINKOTHER/LINKSAME packet, got %d packets", len(pkts))
	}
}
