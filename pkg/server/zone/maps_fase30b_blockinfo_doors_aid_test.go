package zone

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/data/blockinfo"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func newCaptureClient30(t *testing.T) (*network.Client, *aoiCaptureConn) {
	t.Helper()
	conn := &aoiCaptureConn{}
	cli, err := network.NewClient(conn, nil)
	if err != nil {
		t.Fatalf("network.NewClient failed: %v", err)
	}
	return cli, conn
}

func drainCaptured30(t *testing.T, conn *aoiCaptureConn) []struct {
	OpCode  uint16
	Payload []byte
} {
	t.Helper()
	raw := append([]byte(nil), conn.buf.Bytes()...)
	conn.buf.Reset()
	if len(raw) == 0 {
		return nil
	}
	return decodeCapturedPackets(t, raw)
}

func TestMapsFase30B_AttackBlockUsesSHABNotSHBD(t *testing.T) {
	ds := loadFase30DataStore(t)
	mm := NewMapManager(ds.FieldStore)
	mm.SetBlockStore(ds.BlockInfo)
	mm.SetDataStore(ds)
	defer mm.StopAll()

	// 1. Mapas SIN .shab (Rou, Fbattle01, Eld): IsWorldAttackBlocked DEBE retornar false incluso sobre tiles bloqueados en .shbd
	for _, mapID := range []string{"Rou", "Fbattle01", "Eld"} {
		zMap := mm.GetOrCreateMap(mapID)
		if zMap.blockInfo == nil {
			t.Fatalf("map %s missing .shbd", mapID)
		}
		if zMap.shab != nil {
			t.Fatalf("expected map %s to have no .shab", mapID)
		}
		// Buscar un tile realmente bloqueado en .shbd
		var bx, by uint32
		found := false
		for y := uint32(1); y < zMap.blockInfo.HeightTiles-1 && !found; y++ {
			for x := uint32(1); x < zMap.blockInfo.WidthTiles-1; x++ {
				if zMap.blockInfo.IsMoveBlocked(x, y) {
					bx, by = x, y
					found = true
					break
				}
			}
		}
		if !found {
			t.Fatalf("expected at least one move-blocked tile in %s.shbd", mapID)
		}
		wx0, wy0 := blockinfo.TileToWorld(bx-1, by)
		wx1, wy1 := blockinfo.TileToWorld(bx+1, by)
		if zMap.IsWorldAttackBlocked(wx0, wy0, wx1, wy1) {
			t.Errorf("map %s (no .shab): IsWorldAttackBlocked returned true on .shbd-only blocked tile (%d,%d)", mapID, bx, by)
		}
	}

	// 2. Mapas CON .shab (UrgDragon, Tower02, KDArena): IsWorldAttackBlocked DEBE retornar true en tiles .shab bloqueados y false en abiertos
	for _, mapID := range []string{"UrgDragon", "Tower02", "KDArena"} {
		zMap := mm.GetOrCreateMap(mapID)
		if zMap.shab == nil {
			t.Fatalf("expected map %s to have .shab loaded", mapID)
		}
		var bx, by uint32
		var fx, fy uint32
		foundBlocked, foundFree := false, false
		for y := uint32(2); y < zMap.shab.HeightTiles-2 && (!foundBlocked || !foundFree); y++ {
			for x := uint32(2); x < zMap.shab.WidthTiles-2; x++ {
				if !foundBlocked && zMap.shab.IsBlocked(x, y) {
					bx, by = x, y
					foundBlocked = true
				}
				if !foundFree && !zMap.shab.IsBlocked(x, y) && !zMap.shab.IsBlocked(x+1, y) && !zMap.shab.IsBlocked(x+2, y) {
					fx, fy = x, y
					foundFree = true
				}
			}
		}
		if !foundBlocked {
			t.Fatalf("expected blocked tile in %s.shab", mapID)
		}
		wx0, wy0 := blockinfo.TileToWorld(bx-1, by)
		wx1, wy1 := blockinfo.TileToWorld(bx+1, by)
		if !zMap.IsWorldAttackBlocked(wx0, wy0, wx1, wy1) {
			t.Errorf("map %s (.shab): expected IsWorldAttackBlocked=true across blocked tile (%d,%d)", mapID, bx, by)
		}
		if foundFree {
			fwx0, fwy0 := blockinfo.TileToWorld(fx, fy)
			fwx1, fwy1 := blockinfo.TileToWorld(fx+2, fy)
			if zMap.IsWorldAttackBlocked(fwx0, fwy0, fwx1, fwy1) {
				t.Errorf("map %s (.shab): expected IsWorldAttackBlocked=false across free tiles (%d,%d)->(%d,%d)", mapID, fx, fy, fx+2, fy)
			}
		}
	}
}

func TestMapsFase30B_ShineDoorProtocolAndSBICollision(t *testing.T) {
	ds := loadFase30DataStore(t)
	mm := NewMapManager(ds.FieldStore)
	mm.SetBlockStore(ds.BlockInfo)
	mm.SetDataStore(ds)
	defer mm.StopAll()

	zMap := mm.GetOrCreateMap("AdlF")
	if zMap.doors == nil || len(zMap.doors.DoorList) == 0 {
		t.Fatalf("expected AdlF.sbi doors loaded")
	}

	// Encontrar un tile bloqueado por DoorBlock01 en MoveBlock y AttackBlock
	d1 := zMap.doors.Doors["DoorBlock01"]
	if d1 == nil {
		t.Fatalf("DoorBlock01 missing in AdlF.sbi")
	}
	var moveTileX, moveTileY uint32
	var atkTileX, atkTileY uint32
	foundMove, foundAtk := false, false
	for y := d1.Top; y <= d1.Bottom; y++ {
		for x := d1.Left; x <= d1.Right; x++ {
			if !foundMove && zMap.doors.IsDoorMoveBlocked(x, y) {
				moveTileX, moveTileY = x, y
				foundMove = true
			}
			if !foundAtk && zMap.doors.IsDoorAttackBlocked(x, y) {
				atkTileX, atkTileY = x, y
				foundAtk = true
			}
		}
	}
	if !foundMove {
		t.Fatalf("expected move-blocked tile in AdlF DoorBlock01")
	}

	// Jugador 1 entra antes de BuildDoor para recibir 0x1C0F (BUILDDOOR 48B) y 0x6C09 (DOORSTATE 3B)
	c1, conn1 := newCaptureClient30(t)
	p1 := &ZonePlayer{Client: c1, Char: &database.Character{ID: 301, Name: "DoorP1", XPos: 1000, YPos: 1000, CurHP: 100}}
	zMap.AddPlayer(p1)
	_ = drainCaptured30(t, conn1)

	door := zMap.BuildDoor(123, 1500, 1600, 90, "DoorBlock01", 1000, DA_CLOSE)
	if door == nil || door.Handle == 0 {
		t.Fatalf("BuildDoor failed")
	}

	pkts1 := drainCaptured30(t, conn1)
	foundBuild := false
	for _, p := range pkts1 {
		if p.OpCode == protocol.PROTO_NC_BRIEFINFO_BUILDDOOR_CMD {
			foundBuild = true
			if len(p.Payload) != 48 {
				t.Errorf("PROTO_NC_BRIEFINFO_BUILDDOOR_CMD payload size: expected 48, got %d", len(p.Payload))
			}
			gotH := binary.LittleEndian.Uint16(p.Payload[0:2])
			if gotH != door.Handle {
				t.Errorf("expected door handle %d, got %d", door.Handle, gotH)
			}
		}
	}
	if !foundBuild {
		t.Errorf("expected PROTO_NC_BRIEFINFO_BUILDDOOR_CMD (0x%04X) broadcast on BuildDoor", protocol.PROTO_NC_BRIEFINFO_BUILDDOOR_CMD)
	}

	// Jugador 2 entra después y debe recibir PROTO_NC_BRIEFINFO_DOOR_CMD (1B count + 48B door)
	c2, conn2 := newCaptureClient30(t)
	p2 := &ZonePlayer{Client: c2, Char: &database.Character{ID: 302, Name: "DoorP2", XPos: 1000, YPos: 1000, CurHP: 100}}
	zMap.AddPlayer(p2)
	pkts2 := drainCaptured30(t, conn2)
	foundDoorList := false
	for _, p := range pkts2 {
		if p.OpCode == protocol.PROTO_NC_BRIEFINFO_DOOR_CMD {
			foundDoorList = true
			if len(p.Payload) != 1+48 || p.Payload[0] != 1 {
				t.Errorf("PROTO_NC_BRIEFINFO_DOOR_CMD expected 49B (count=1), got len=%d count=%d", len(p.Payload), p.Payload[0])
			}
		}
	}
	if !foundDoorList {
		t.Errorf("expected PROTO_NC_BRIEFINFO_DOOR_CMD (0x%04X) on AddPlayer", protocol.PROTO_NC_BRIEFINFO_DOOR_CMD)
	}

	// Con puerta cerrada (DA_CLOSE): bloquea movimiento y ataque
	mwX, mwY := blockinfo.TileToWorld(moveTileX, moveTileY)
	if !zMap.IsWorldMoveBlocked(mwX, mwY) {
		t.Errorf("expected closed door to block move at tile (%d,%d)", moveTileX, moveTileY)
	}
	if foundAtk {
		awX0, awY0 := blockinfo.TileToWorld(atkTileX-1, atkTileY)
		awX1, awY1 := blockinfo.TileToWorld(atkTileX+1, atkTileY)
		if !zMap.IsWorldAttackBlocked(awX0, awY0, awX1, awY1) {
			t.Errorf("expected closed door to block attack across tile (%d,%d)", atkTileX, atkTileY)
		}
	}

	// DA_BREAK = 2 libera movimiento y ataque y emite PROTO_NC_SCENARIO_DOORSTATE_CMD (3B)
	_ = drainCaptured30(t, conn1)
	if !zMap.SetDoorAction(door.Handle, "DoorBlock01", DA_BREAK) {
		t.Fatalf("SetDoorAction(DA_BREAK) failed")
	}
	if zMap.doors.IsDoorMoveBlocked(moveTileX, moveTileY) {
		t.Errorf("expected DA_BREAK to clear door move block")
	}
	if foundAtk && zMap.doors.IsDoorAttackBlocked(atkTileX, atkTileY) {
		t.Errorf("expected DA_BREAK to clear door attack block")
	}
	pktsState := drainCaptured30(t, conn1)
	foundState := false
	for _, p := range pktsState {
		if p.OpCode == protocol.PROTO_NC_SCENARIO_DOORSTATE_CMD {
			foundState = true
			if len(p.Payload) != 3 {
				t.Errorf("PROTO_NC_SCENARIO_DOORSTATE_CMD expected 3B, got %d", len(p.Payload))
			}
			if p.Payload[2] != byte(DA_BREAK) {
				t.Errorf("expected DoorState=DA_BREAK(2), got %d", p.Payload[2])
			}
		}
	}
	if !foundState {
		t.Errorf("expected PROTO_NC_SCENARIO_DOORSTATE_CMD (0x%04X) broadcast on SetDoorAction", protocol.PROTO_NC_SCENARIO_DOORSTATE_CMD)
	}

	// Verificar puertas oficiales de GuildTournament.json en instancia GT (GuildT04: 3 DoorsA + 3 DoorsB = 6)
	gtInst := mm.CreateInstanceMap("GuildT04", "gt_30b_test", "GT", 1, 1800, "")
	if gtInst == nil {
		t.Fatalf("CreateInstanceMap(GuildT04) failed")
	}
	if len(gtInst.doorsByHandle) != 6 {
		t.Errorf("expected 6 GuildTournament doors spawned in GuildT04, got %d", len(gtInst.doorsByHandle))
	}
}

func TestMapsFase30B_ServerSideAIDAreaEntryAndLeave(t *testing.T) {
	ds := loadFase30DataStore(t)
	mm := NewMapManager(ds.FieldStore)
	mm.SetBlockStore(ds.BlockInfo)
	mm.SetDataStore(ds)
	defer mm.StopAll()

	// RouN.aid tiene el área MH_Zone1 centrada en (6411, 6527)
	zMap := mm.GetOrCreateMap("RouN")
	if zMap.aid == nil {
		t.Fatalf("expected RouN.aid loaded")
	}

	var events []string
	zMap.onAreaTransition = func(areaName string, p *ZonePlayer, entered bool) {
		if entered {
			events = append(events, "ENTER:"+areaName)
		} else {
			events = append(events, "LEAVE:"+areaName)
		}
	}

	p := &ZonePlayer{Char: &database.Character{ID: 303, Name: "AreaTester", XPos: 100, YPos: 100, CurHP: 100}}
	zMap.AddPlayer(p)
	if len(events) != 0 {
		t.Fatalf("expected 0 area events outside MH_Zone1, got %v", events)
	}

	// Mover dentro de MH_Zone1
	p.Char.XPos = 6411
	p.Char.YPos = 6527
	zMap.SyncPlayerPositionAOI(p)

	foundEnter := false
	for _, ev := range events {
		if ev == "ENTER:MH_Zone1" {
			foundEnter = true
		}
	}
	if !foundEnter {
		t.Fatalf("expected ENTER:MH_Zone1 on entering area, got %v", events)
	}

	// Salir del área
	events = nil
	p.Char.XPos = 100
	p.Char.YPos = 100
	zMap.SyncPlayerPositionAOI(p)

	foundLeave := false
	for _, ev := range events {
		if ev == "LEAVE:MH_Zone1" {
			foundLeave = true
		}
	}
	if !foundLeave {
		t.Fatalf("expected LEAVE:MH_Zone1 on leaving area, got %v", events)
	}
}
