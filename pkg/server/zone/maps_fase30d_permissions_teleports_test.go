package zone

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/data/blockinfo"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestMapsFase30D_All12FieldAttrPermissionsEnforced(t *testing.T) {
	h, _, mm := setupFase30CHandler(t)

	// 1. Fbattle01: CanTrade=false, CanBooth=false
	fbMap := mm.GetOrCreateMap("Fbattle01")
	p1, conn1 := makePvPPlayer(t, h, fbMap, 5001, "PermTrade1", 1000, 1000, 50)
	p2, _ := makePvPPlayer(t, h, fbMap, 5002, "PermTrade2", 1020, 1000, 50)
	fbMap.AddPlayer(p1)
	fbMap.AddPlayer(p2)
	_ = drainCaptured30(t, conn1)

	if CanMapTrade(fbMap) || CanMapBooth(fbMap) {
		t.Fatalf("Fbattle01 expected CanTrade=false and CanBooth=false")
	}
	tradeReq := protocol.NewPacketWriter(protocol.PROTO_NC_TRADE_PROPOSE_REQ)
	tradeReq.WriteUint16(p2.MapObjectID)
	h.handleTradeProposeReq(p1.Client, protocol.NewPacket(tradeReq.Data()))
	pkts := drainCaptured30(t, conn1)
	foundTradeDeny := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_TRADE_PROPOSENO_ACK {
			foundTradeDeny = true
		}
	}
	if !foundTradeDeny {
		t.Errorf("Fbattle01: expected PROTO_NC_TRADE_PROPOSENO_ACK when CanTrade=false")
	}

	boothReq := protocol.NewPacketWriter(protocol.PROTO_NC_BOOTH_OPEN_REQ)
	boothReq.WriteString("MyShop", 30)
	boothReq.WriteByte(0)
	h.handleBoothOpenReq(p1.Client, protocol.NewPacket(boothReq.Data()))
	pkts = drainCaptured30(t, conn1)
	foundBoothDeny := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_BOOTH_OPEN_ACK && len(pkt.Payload) >= 2 && binary.LittleEndian.Uint16(pkt.Payload) == 0x0A42 {
			foundBoothDeny = true
		}
	}
	if !foundBoothDeny {
		t.Errorf("Fbattle01: expected PROTO_NC_BOOTH_OPEN_ACK(0x0A42) when CanBooth=false")
	}

	// 2. AlDn02: CanRide=false, Shout=false
	alMap := mm.GetOrCreateMap("AlDn02")
	pAl, connAl := makePvPPlayer(t, h, alMap, 5003, "PermAl", 1000, 1000, 50)
	alMap.AddPlayer(pAl)
	_ = drainCaptured30(t, connAl)

	if CanMapRide(alMap) || CanMapShout(alMap) {
		t.Fatalf("AlDn02 expected CanRide=false and Shout=false")
	}
	rideReq := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_RIDE_ON_REQ)
	rideReq.WriteUint16(1)
	rideReq.WriteByte(0)
	h.handleMoverRideOn(pAl.Client, protocol.NewPacket(rideReq.Data()))
	pkts = drainCaptured30(t, connAl)
	foundRideDeny := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_MOVER_RIDE_ON_FAIL_CMD {
			foundRideDeny = true
		}
	}
	if !foundRideDeny {
		t.Errorf("AlDn02: expected PROTO_NC_MOVER_RIDE_ON_FAIL_CMD when CanRide=false")
	}

	shoutReq := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SHOUT_CMD)
	shoutReq.WriteByte(0)
	shoutReq.WriteByte(5)
	shoutReq.WriteString("hello", 5)
	h.handleActShoutCmd(pAl.Client, protocol.NewPacket(shoutReq.Data()))
	if len(drainCaptured30(t, connAl)) != 0 {
		t.Errorf("AlDn02: expected Shout blocked when Shout=false")
	}

	// 3. EldPri: CanItem=false, CanSkill=false, CanMiniHouse=false
	priMap := mm.GetOrCreateMap("EldPri")
	if CanMapItem(priMap) || CanMapSkill(priMap) || CanMapMiniHouse(priMap) {
		t.Fatalf("EldPri expected CanItem=false, CanSkill=false, CanMiniHouse=false")
	}
	pPri, connPri := makePvPPlayer(t, h, priMap, 5004, "PermPri", 1000, 1000, 50)
	priMap.AddPlayer(pPri)
	_ = drainCaptured30(t, connPri)
	mhReq := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_BUILDING_REQ)
	mhReq.WriteByte(5)
	mhReq.WriteString("", 9)
	mhReq.WriteString("House", 21)
	mhReq.WriteByte(0)
	h.handleMiniHouseBuildingReq(pPri.Client, protocol.NewPacket(mhReq.Data()))
	pkts = drainCaptured30(t, connPri)
	foundMHDeny := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_MINIHOUSE_BUILDING_ACK && len(pkt.Payload) >= 2 && binary.LittleEndian.Uint16(pkt.Payload) != 0 {
			foundMHDeny = true
		}
	}
	if !foundMHDeny {
		t.Errorf("EldPri: expected MiniHouse build rejected when CanMiniHouse=false")
	}

	// 4. GuildT04: CanParty=false, CanRestart=false; Wedding: CanProduce=false; KDHero: CanStone=false
	gtMap := mm.GetOrCreateMap("GuildT04")
	if CanMapParty(gtMap) || CanMapRestart(gtMap) {
		t.Errorf("GuildT04 expected CanParty=false and CanRestart=false")
	}
	wedMap := mm.GetOrCreateMap("Wedding")
	if CanMapProduce(wedMap) {
		t.Errorf("Wedding expected CanProduce=false")
	}
	kdhMap := mm.GetOrCreateMap("KDHero")
	if CanMapStone(kdhMap) {
		t.Errorf("KDHero expected CanStone=false")
	}
}

func TestMapsFase30D_WingSaveFlyTownPortalRandomGateAndToNormalCoord(t *testing.T) {
	h, ds, mm := setupFase30CHandler(t)

	// 1. WingSave (0x1814) en Rou (4200, 6500) -> warp a Eld -> WingFly (0x1816) vuelve a Rou (4200, 6500)
	rouMap := mm.GetOrCreateMap("Rou")
	p, conn := makePvPPlayer(t, h, rouMap, 5101, "WingTester", 4200, 6500, 60)
	rouMap.AddPlayer(p)
	_ = drainCaptured30(t, conn)

	saveReq := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_WING_SAVE_REQ)
	saveReq.WriteByte(2) // slot 2
	h.handleWingSave(p.Client, protocol.NewPacket(saveReq.Data()))
	pkts := drainCaptured30(t, conn)
	savedOK := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_MAP_WING_SAVE_ACK && len(pkt.Payload) >= 2 && binary.LittleEndian.Uint16(pkt.Payload) == 0 {
			savedOK = true
		}
	}
	if !savedOK {
		t.Fatalf("WingSave(slot 2) in Rou failed")
	}

	// Mover a Eld
	eldMap := mm.GetOrCreateMap("Eld")
	rouMap.RemovePlayer(p)
	p.CurrentMap = eldMap
	p.Char.TownName = "Eld"
	p.Char.XPos = 1500
	p.Char.YPos = 1500
	eldMap.AddPlayer(p)
	_ = drainCaptured30(t, conn)

	// WingFly(slot 2) debe regresar exactamente a Rou (4200, 6500), NO a Eld!
	flyReq := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_WING_FLY_REQ)
	flyReq.WriteByte(2)
	h.handleWingFly(p.Client, protocol.NewPacket(flyReq.Data()))
	if !strings.EqualFold(p.CurrentMap.MapID, "Rou") || p.Char.XPos != 4200 || p.Char.YPos != 6500 {
		t.Errorf("WingFly(slot 2) expected Rou (4200,6500), got %s (%d,%d)", p.CurrentMap.MapID, p.Char.XPos, p.Char.YPos)
	}

	// WingSave en mapa !LinkOut (EldPri) debe rechazarse con 0x1143
	priMap := mm.GetOrCreateMap("EldPri")
	p.CurrentMap = priMap
	_ = drainCaptured30(t, conn)
	h.handleWingSave(p.Client, protocol.NewPacket(saveReq.Data()))
	pkts = drainCaptured30(t, conn)
	wingDenied := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_MAP_WING_SAVE_ACK && len(pkt.Payload) >= 2 && binary.LittleEndian.Uint16(pkt.Payload) == 0x1143 {
			wingDenied = true
		}
	}
	if !wingDenied {
		t.Errorf("WingSave in EldPri (!LinkOut/SystemMap) expected 0x1143 rejection")
	}

	// 2. TownPortal (0x181A): valida TP_GroupNo y LinkOut
	p.CurrentMap = rouMap
	p.HasActiveTownPortal = true
	p.ActiveTownPortalGroup = 99 // grupo inválido para cualquier portal
	_ = drainCaptured30(t, conn)
	tpReq := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_TOWNPORTAL_REQ)
	tpReq.WriteByte(0)
	h.handleTownPortal(p.Client, protocol.NewPacket(tpReq.Data()))
	pkts = drainCaptured30(t, conn)
	tpDenied := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_MAP_TOWNPORTAL_ACK && len(pkt.Payload) >= 2 && binary.LittleEndian.Uint16(pkt.Payload) == 0x19C3 {
			tpDenied = true
		}
	}
	if !tpDenied {
		t.Errorf("TownPortal with mismatched TP_GroupNo expected 0x19C3 rejection")
	}

	// 3. RandomGate (GBHouse01 tiene 4 entradas distintas en LinkTable.json)
	links := ds.NPCStore.GetLinksByArg("GBHouse01")
	if len(links) < 4 {
		t.Fatalf("expected >=4 LinkTable entries for RandomGate GBHouse01, got %d", len(links))
	}
	p.HasActiveTownPortal = false
	p.CurrentMap = eldMap
	if !h.triggerRandomGateWarp(p, "GBHouse01") {
		t.Errorf("triggerRandomGateWarp(GBHouse01) returned false")
	}
	if !strings.EqualFold(p.CurrentMap.MapID, "GBHouse") {
		t.Errorf("RandomGate GBHouse01 expected warp to GBHouse, got %s", p.CurrentMap.MapID)
	}

	// 4. ToNormalCoord (0x181C): desatasca desde un tile bloqueado y emite PROTO_NC_ACT_MOVEFAIL_CMD
	p.CurrentMap = rouMap
	var bx, by uint32
	foundBlk := false
	for y := uint32(10); y < rouMap.blockInfo.HeightTiles-10 && !foundBlk; y++ {
		for x := uint32(10); x < rouMap.blockInfo.WidthTiles-10; x++ {
			if rouMap.blockInfo.IsMoveBlocked(x, y) && !rouMap.blockInfo.IsMoveBlocked(x+1, y) {
				bx, by = x, y
				foundBlk = true
				break
			}
		}
	}
	if !foundBlk {
		t.Fatalf("no boundary blocked tile found in Rou.shbd")
	}
	wx, wy := blockinfo.TileToWorld(bx, by)
	p.Char.XPos = int(wx)
	p.Char.YPos = int(wy)
	_ = drainCaptured30(t, conn)
	h.handleToNormalCoord(p.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_MAP_TONORMALCOORD_CMD).Data()))
	pkts = drainCaptured30(t, conn)
	sawMoveFail := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_ACT_MOVEFAIL_CMD {
			sawMoveFail = true
		}
	}
	if !sawMoveFail {
		t.Errorf("handleToNormalCoord expected PROTO_NC_ACT_MOVEFAIL_CMD after unstuck")
	}

	// 5. LookupFieldLvCondition usa FieldLvCondition.shn (no MapInfo.shn)
	if lvFrom, lvTo, ok := LookupFieldLvCondition(ds, "AdlF", 1); !ok || lvFrom == 0 || lvTo == 0 {
		t.Errorf("LookupFieldLvCondition(AdlF, 1) expected valid range from FieldLvCondition.shn, got (%d..%d, ok=%v)", lvFrom, lvTo, ok)
	}
}
