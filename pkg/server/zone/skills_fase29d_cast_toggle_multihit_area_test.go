package zone

import (
	"encoding/binary"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/areabmp"
	"github.com/iFeddy/XelionCore/pkg/data/combat"
	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func loadFase29DTestDataStore(t *testing.T) *DataStore {
	t.Helper()
	dataDir := filepath.Join("..", "..", "..", "data")
	tables := make(map[string]*shn.File)
	names := []string{
		"ActiveSkill", "ActiveSkillInfoServer", "ActiveSkillView",
		"PassiveSkill", "PassiveSkillView", "PSkillSetAbstate",
		"ActiveSkillGroup", "ToggleSkill", "AreaSkill", "MultiHitType",
		"MoverUseSkill", "Abstate", "SubAbstate", "AbStateSaveTypeInfo",
		"ItemInfo", "SingleData", "DamageLvGapPVE", "DamageLvGapEVP", "DamageLvGapPVP",
	}
	for _, n := range names {
		f, err := shn.ReadFile(filepath.Join(dataDir, n+".shn"))
		if err != nil {
			t.Fatalf("failed to load %s.shn: %v", n, err)
		}
		tables[n] = f
	}
	itemStore := item.NewStore()
	if err := itemStore.LoadItemInfoFromSHN(tables["ItemInfo"]); err != nil {
		t.Fatalf("LoadItemInfoFromSHN failed: %v", err)
	}
	combatStore := combat.NewStore()
	if err := combatStore.LoadDir(filepath.Join(dataDir, "World", "Combat")); err != nil {
		t.Fatalf("combat.LoadDir failed: %v", err)
	}
	areaBMPStore, err := areabmp.LoadAll(filepath.Join(dataDir, "AreaBMP"))
	if err != nil {
		t.Fatalf("areabmp.LoadAll failed: %v", err)
	}
	ds := &DataStore{
		SHNTables:       tables,
		ActiveSkillSHN:  tables["ActiveSkill"],
		PassiveSkillSHN: tables["PassiveSkill"],
		ItemStore:       itemStore,
		CombatStore:     combatStore,
		AreaBMP:         areaBMPStore,
	}
	ds.SkillCatalog = BuildSkillCatalog(ds)
	return ds
}

type fase29DPacket struct {
	OpCode  uint16
	Payload []byte
}

func newFase29DTestPlayerAndClient(t *testing.T, h *Handler, zMap *ZoneMap, name string, x, y int32) (*ZonePlayer, *network.Client, func() []fase29DPacket) {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	t.Cleanup(func() {
		_ = serverConn.Close()
		_ = clientConn.Close()
	})
	nc, _ := network.NewClient(serverConn, nil)

	// Drain packets asynchronously so net.Pipe never blocks SendPacket
	ch := make(chan fase29DPacket, 128)
	go func() {
		buf := make([]byte, 4096)
		var acc []byte
		for {
			n, err := clientConn.Read(buf)
			if n > 0 {
				acc = append(acc, buf[:n]...)
				for len(acc) >= 3 {
					var pktLen int
					var hdrLen int
					if acc[0] != 0 {
						pktLen = int(acc[0])
						hdrLen = 1
					} else {
						if len(acc) < 3 {
							break
						}
						pktLen = int(binary.LittleEndian.Uint16(acc[1:3]))
						hdrLen = 3
					}
					if len(acc) < hdrLen+pktLen {
						break
					}
					body := make([]byte, pktLen)
					copy(body, acc[hdrLen:hdrLen+pktLen])
					acc = acc[hdrLen+pktLen:]
					if len(body) >= 2 {
						op := binary.LittleEndian.Uint16(body[:2])
						ch <- fase29DPacket{OpCode: op, Payload: body[2:]}
					}
				}
			}
			if err != nil {
				return
			}
		}
	}()

	drain := func() []fase29DPacket {
		time.Sleep(15 * time.Millisecond)
		var out []fase29DPacket
		for {
			select {
			case p := <-ch:
				out = append(out, p)
			default:
				return out
			}
		}
	}

	p := &ZonePlayer{
		Client:       nc,
		State:        1,
		MaxHP:        2000,
		MaxSP:        1000,
		BaseLP:       200,
		MaxLP:        200,
		CurLP:        100,
		MaxSoul:      7,
		EquipMinWC:   80,
		EquipMaxWC:   100,
		EquipMinMA:   80,
		EquipMaxMA:   100,
		EquipTH:      150,
		EquipMH:      150,
		EquipAC:      50,
		EquipMR:      50,
		CurrentMap:   zMap,
		ActiveStates: make(map[uint16]*ActiveAbState),
		ToggleSkills: make(map[uint16]bool),
		Char: &database.Character{
			ID:     1,
			Name:   name,
			Level:  50,
			CurHP:  2000,
			CurSP:  1000,
			XPos:   int(x),
			YPos:   int(y),
			Equips: make(map[byte]uint16),
		},
	}
	zMap.AddPlayer(p)
	h.mu.Lock()
	h.players[nc] = p
	h.mu.Unlock()
	return p, nc, drain
}

func newFase29DHandlerAndMap(ds *DataStore) (*Handler, *ZoneMap) {
	h := &Handler{
		dataStore: ds,
		itemStore: ds.ItemStore,
		players:   make(map[*network.Client]*ZonePlayer),
	}
	zMap := NewZoneMap(1, "Rou", "Roumen")
	zMap.handler = h
	return h, zMap
}

func spawnTestMob(zMap *ZoneMap, handle uint16, x, y int32, hp int) *ZoneMonster {
	mob := &ZoneMonster{
		Handle:           handle,
		MobID:            100,
		InxName:          "Slime",
		Level:            10,
		MaxHP:            hp,
		CurHP:            hp,
		AC:               20,
		MR:               20,
		TB:               10,
		X:                x,
		Y:                y,
		IsKillableByUser: true,
		ActiveStates:     make(map[uint16]*ActiveAbState),
		Aggro:            make(map[uint16]int),
	}
	zMap.mu.Lock()
	zMap.mobs[handle] = mob
	zMap.monstersDirty = true
	zMap.mu.Unlock()
	return mob
}

func makeObjCastPacket(skillID, targetObj uint16) *protocol.Packet {
	payload := make([]byte, 4)
	binary.LittleEndian.PutUint16(payload[0:2], skillID)
	binary.LittleEndian.PutUint16(payload[2:4], targetObj)
	return &protocol.Packet{
		OpCode: protocol.PROTO_NC_BAT_SKILLBASH_OBJ_CAST_REQ,
		Reader: protocol.NewPacketReader(payload),
	}
}

func findCastFailCode(pkts []fase29DPacket) (uint16, bool) {
	for _, p := range pkts {
		if p.OpCode == protocol.PROTO_NC_BAT_SKILLBASH_CAST_FAIL_ACK && len(p.Payload) >= 2 {
			return binary.LittleEndian.Uint16(p.Payload[:2]), true
		}
	}
	return 0, false
}

// TestFase29D_CastValidations_WeaponUseItemDegreeInside verifica WeaponDemandType, UseItem, UsableDegree y CannotInside.
func TestFase29D_CastValidations_WeaponUseItemDegreeInside(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)
	p, nc, drain := newFase29DTestPlayerAndClient(t, h, zMap, "Validator", 1000, 1000)
	mob := spawnTestMob(zMap, 2001, 1050, 1000, 5000)

	// Buscar un arco (WeaponType == 2) real en ItemInfo.shn
	var bowID, staffID uint16
	for i := range ds.SHNTables["ItemInfo"].Rows {
		r := &ds.SHNTables["ItemInfo"].Rows[i]
		wt := r.GetByte("WeaponType")
		id := r.GetUint16("ID")
		if bowID == 0 && wt == 2 {
			bowID = id
		}
		if staffID == 0 && wt == 3 {
			staffID = id
		}
	}
	if bowID == 0 || staffID == 0 {
		t.Fatalf("expected bow and staff in ItemInfo.shn, got bow=%d staff=%d", bowID, staffID)
	}

	// Registrar skill sintética de prueba (< PassiveSkillIDOffset) con DemandType=DT_BOW, UseItem=9001 (x2), CannotInside=true, UsableDegree=90
	const testSkillID uint16 = 3991
	sk := &SkillDef{
		ID:           testSkillID,
		InxName:      "TestBowShot",
		DemandType:   DT_BOW,
		UseItem:      9001,
		ItemNumber:   2,
		CannotInside: true,
		UsableDegree: 90,
		Range:        400,
		SP:           10,
		MinWC:        50,
		MaxWC:        60,
		SkillHitType: SHT_ALWAYHIT,
	}
	ds.SkillCatalog.ByID[testSkillID] = sk

	// 1. CannotInside en mapa interior -> error 0x0FD8 (verificado en XelZone.exe @ 0x0057FE47)
	zMap.IsInside = true
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(testSkillID, mob.Handle))
	if code, ok := findCastFailCode(drain()); !ok || code != 0x0FD8 {
		t.Fatalf("CannotInside: expected 0x0FD8, got ok=%v code=0x%04X", ok, code)
	}
	zMap.IsInside = false

	// 2. checkUsableDegree usa la convención oficial de Fiesta.bin (0°=+Y Norte, 90°=+X Este, en unidades de 2°):
	//    mob está al Este (dx=+80, dy=0 -> 90° -> Rotation=45). Mirando al Oeste (Rotation=135 -> 270°) falla; mirando al Este (45) pasa.
	mobX, mobY := mob.GetPosition()
	p.Rotation = 135 // 270° (Oeste)
	if checkUsableDegree(p, mobX, mobY, sk) {
		t.Fatalf("checkUsableDegree: expected false when facing West (rot=135) toward East mob")
	}
	p.Rotation = 45 // 90° (Este, hacia el mob)
	if !checkUsableDegree(p, mobX, mobY, sk) {
		t.Fatalf("checkUsableDegree: expected true when facing East (rot=45) toward East mob")
	}

	// 3. WeaponDemandType: sin arco equipado (lleva Staff) -> error 0x0FC8
	p.Char.Equips[Slot_Weapon] = staffID
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(testSkillID, mob.Handle))
	if code, ok := findCastFailCode(drain()); !ok || code != 0x0FC8 {
		t.Fatalf("WeaponDemandType mismatch: expected 0x0FC8, got ok=%v code=0x%04X", ok, code)
	}

	// 4. Equipar arco pero sin flechas (UseItem=9001) en Box 9 -> error 0x0FC8
	p.Char.Equips[Slot_Weapon] = bowID
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(testSkillID, mob.Handle))
	if code, ok := findCastFailCode(drain()); !ok || code != 0x0FC8 {
		t.Fatalf("Missing UseItem: expected 0x0FC8, got ok=%v code=0x%04X", ok, code)
	}

	// 5. Agregar 5 flechas en Box 9 -> casteo exitoso y consumo de 2 unidades (quedan 3)
	arrowItem := &database.Item{StorageType: 9, Storage: 0, ItemID: 9001, Flags: 5}
	p.Char.Items = []*database.Item{arrowItem}
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(testSkillID, mob.Handle))
	pkts := drain()
	if code, failed := findCastFailCode(pkts); failed {
		t.Fatalf("Expected cast success with bow + arrows, got fail 0x%04X", code)
	}
	if arrowItem.Flags != 3 {
		t.Fatalf("Expected 3 arrows remaining after consuming 2, got %d", arrowItem.Flags)
	}
}

// TestFase29D_SoulsAndLP verifica DemandSoul (0x0FD3), AddSoul, DamageBySoul.json, 0x2453, LP (0x0FDC) y 0x245F.
func TestFase29D_SoulsAndLP(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)
	p, nc, drain := newFase29DTestPlayerAndClient(t, h, zMap, "JokerLP", 1000, 1000)
	mob := spawnTestMob(zMap, 2002, 1040, 1000, 50000)

	// Skill generadora de Souls (AddSoul = 2)
	const genSkillID uint16 = 3992
	ds.SkillCatalog.ByID[genSkillID] = &SkillDef{
		ID:           genSkillID,
		InxName:      "TestSoulGen",
		DemandType:   DT_NONE,
		Range:        400,
		SP:           5,
		MinWC:        40,
		MaxWC:        40,
		SkillHitType: SHT_ALWAYHIT,
		AddSoul:      2,
	}

	// Skill consumidora de Souls (DemandSoul = 2)
	const spendSkillID uint16 = 3993
	ds.SkillCatalog.ByID[spendSkillID] = &SkillDef{
		ID:           spendSkillID,
		InxName:      "TestSoulSpend",
		DemandType:   DT_NONE,
		DemandSoul:   2,
		Range:        400,
		SP:           5,
		MinWC:        100,
		MaxWC:        100,
		SkillHitType: SHT_ALWAYHIT,
	}

	// Skill con costo de LP (LP = 50)
	const lpSkillID uint16 = 3994
	ds.SkillCatalog.ByID[lpSkillID] = &SkillDef{
		ID:           lpSkillID,
		InxName:      "TestLPSkill",
		DemandType:   DT_NONE,
		Range:        400,
		LP:           50,
		MinWC:        40,
		MaxWC:        40,
		SkillHitType: SHT_ALWAYHIT,
	}

	// 1. Sin Souls suficientes -> 0x0FD3 (verificado en XelZone.exe @ 0x0057FF32)
	p.CurSoul = 1
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(spendSkillID, mob.Handle))
	if code, ok := findCastFailCode(drain()); !ok || code != 0x0FD3 {
		t.Fatalf("DemandSoul insufficient: expected 0x0FD3, got ok=%v code=0x%04X", ok, code)
	}

	// 2. Skill con AddSoul=2 otorga souls y emite PROTO_NC_BAT_SOULCOLLECT_CMD (0x2453)
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(genSkillID, mob.Handle))
	pkts := drain()
	if p.CurSoul != 3 {
		t.Fatalf("expected CurSoul=3 (1+2), got %d", p.CurSoul)
	}
	foundSoulPkt := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_BAT_SOULCOLLECT_CMD && len(pkt.Payload) == 3 && pkt.Payload[2] == 3 {
			foundSoulPkt = true
		}
	}
	if !foundSoulPkt {
		t.Fatalf("expected PROTO_NC_BAT_SOULCOLLECT_CMD (0x2453) with soul=3")
	}

	// 3. Consumir 5 souls en DemandSoul=2 (DamageBySoul.json rate=2000 -> 2x daño) y emite 0x2453(0)
	p.CurSoul = 5
	hpBefore := mob.CurHP
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(spendSkillID, mob.Handle))
	pkts = drain()
	if p.CurSoul != 0 {
		t.Fatalf("expected CurSoul=0 after consumption, got %d", p.CurSoul)
	}
	dmgWithSouls := hpBefore - mob.CurHP
	if dmgWithSouls <= 0 {
		t.Fatalf("expected positive damage with souls, got %d", dmgWithSouls)
	}
	foundZeroSoul := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_BAT_SOULCOLLECT_CMD && len(pkt.Payload) == 3 && pkt.Payload[2] == 0 {
			foundZeroSoul = true
		}
	}
	if !foundZeroSoul {
		t.Fatalf("expected PROTO_NC_BAT_SOULCOLLECT_CMD (0x2453) with soul=0 after spending")
	}

	// 4. LP insuficiente -> 0x0FDC (verificado en XelZone.exe @ 0x00580142)
	p.CurLP = 30
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(lpSkillID, mob.Handle))
	if code, ok := findCastFailCode(drain()); !ok || code != 0x0FDC {
		t.Fatalf("LP insufficient: expected 0x0FDC, got ok=%v code=0x%04X", ok, code)
	}

	// 5. LP suficiente (100 >= 50) -> consume 50 y emite PROTO_NC_BAT_LPCHANGE_CMD (0x245F, 4B)
	p.CurLP = 100
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(lpSkillID, mob.Handle))
	pkts = drain()
	if p.CurLP != 50 {
		t.Fatalf("expected CurLP=50 after spending 50, got %d", p.CurLP)
	}
	foundLP := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_BAT_LPCHANGE_CMD && len(pkt.Payload) == 4 && binary.LittleEndian.Uint32(pkt.Payload) == 50 {
			foundLP = true
		}
	}
	if !foundLP {
		t.Fatalf("expected PROTO_NC_BAT_LPCHANGE_CMD (0x245F) with nLP=50")
	}
}

// TestFase29D_ToggleSkill_BurnPain verifica ToggleSkill.shn (BurnPain01 ON/OFF, 0x245C/0x245D, TS_HPRATEOFF y muerte).
func TestFase29D_ToggleSkill_BurnPain(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)
	p, nc, drain := newFase29DTestPlayerAndClient(t, h, zMap, "ToggleTester", 1000, 1000)

	burnPain := ds.SkillCatalog.GetByInx("BurnPain01")
	if burnPain == nil {
		t.Fatalf("BurnPain01 not found in ActiveSkill.shn")
	}
	td, ok := h.IsToggleSkill(burnPain)
	if !ok || td == nil {
		t.Fatalf("BurnPain01 not found in ToggleSkill.shn")
	}

	// Equipar arma que satisfaga DemandType de BurnPain01 (si requiere)
	for i := range ds.SHNTables["ItemInfo"].Rows {
		r := &ds.SHNTables["ItemInfo"].Rows[i]
		id := r.GetUint16("ID")
		p.Char.Equips[Slot_Weapon] = id
		if h.checkWeaponDemandType(p, burnPain.DemandType) {
			break
		}
	}

	// 1. Primer cast -> ON + PROTO_NC_BAT_TOGGLESKILL_ON_CMD (0x245C)
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(burnPain.ID, p.MapObjectID))
	pkts := drain()
	if !isToggleSkillOn(p, burnPain.ID) {
		t.Fatalf("expected BurnPain01 to be ON after first cast")
	}
	foundOn := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_BAT_TOGGLESKILL_ON_CMD && len(pkt.Payload) == 2 && binary.LittleEndian.Uint16(pkt.Payload) == burnPain.ID {
			foundOn = true
		}
	}
	if !foundOn {
		t.Fatalf("expected PROTO_NC_BAT_TOGGLESKILL_ON_CMD (0x245C) for skill %d", burnPain.ID)
	}

	// 2. Segundo cast -> OFF + PROTO_NC_BAT_TOGGLESKILL_OFF_CMD (0x245D)
	h.handleSkillBashObjCastReq(nc, makeObjCastPacket(burnPain.ID, p.MapObjectID))
	pkts = drain()
	if isToggleSkillOn(p, burnPain.ID) {
		t.Fatalf("expected BurnPain01 to be OFF after second cast")
	}
	foundOff := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_BAT_TOGGLESKILL_OFF_CMD && len(pkt.Payload) == 2 && binary.LittleEndian.Uint16(pkt.Payload) == burnPain.ID {
			foundOff = true
		}
	}
	if !foundOff {
		t.Fatalf("expected PROTO_NC_BAT_TOGGLESKILL_OFF_CMD (0x245D) for skill %d", burnPain.ID)
	}

	// 3. Volver a prender y bajar HP por debajo de TS_Value (TS_HPRATEOFF) -> TickToggleSkills1s apaga automáticamente
	h.ToggleSkillOn(p, burnPain, 0)
	_ = drain()
	p.Char.CurHP = (p.MaxHP * int(td.Value)) / 1000
	if p.Char.CurHP < 1 {
		p.Char.CurHP = 1
	}
	h.TickToggleSkills1s(p)
	pkts = drain()
	if isToggleSkillOn(p, burnPain.ID) {
		t.Fatalf("expected TS_HPRATEOFF (<= %d permille) to turn BurnPain01 OFF", td.Value)
	}
	foundAutoOff := false
	for _, pkt := range pkts {
		if pkt.OpCode == protocol.PROTO_NC_BAT_TOGGLESKILL_OFF_CMD {
			foundAutoOff = true
		}
	}
	if !foundAutoOff {
		t.Fatalf("expected 0x245D on TS_HPRATEOFF auto-off")
	}
}

// TestFase29D_MultiHitType_StaggeredHits verifica golpes escalonados de MultiHitType.shn en tick100ms y aborto al morir.
func TestFase29D_MultiHitType_StaggeredHits(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)
	p, _, drain := newFase29DTestPlayerAndClient(t, h, zMap, "MultiHitter", 1000, 1000)
	mob := spawnTestMob(zMap, 2003, 1030, 1000, 500000)

	// Buscar una skill real con HitID que tenga >= 5 golpes en MultiHitType.shn (sin máscara AreaSkill para probar golpe directo por tick)
	var multiSkill *SkillDef
	var elems []MultiHitElementDef
	for _, sk := range ds.SkillCatalog.ByID {
		if sk != nil && sk.HitID != 0 && len(ds.SkillCatalog.AreaSkillsByInx[strings.ToLower(sk.InxName)]) == 0 {
			if e := h.GetMultiHitElements(sk); len(e) >= 5 {
				multiSkill = sk
				elems = e
				break
			}
		}
	}
	if multiSkill == nil {
		for _, sk := range ds.SkillCatalog.ByID {
			if sk != nil && sk.HitID != 0 {
				if e := h.GetMultiHitElements(sk); len(e) >= 5 {
					multiSkill = sk
					elems = e
					break
				}
			}
		}
	}
	if multiSkill == nil {
		t.Fatalf("expected at least one skill with >=5 hits in MultiHitType.shn")
	}

	// Asegurar SHT_ALWAYHIT y objetivo directo para determinismo de daño en el test (sobre copia)
	skCopy := *multiSkill
	skCopy.InxName = "TestMultiHitDirect"
	skCopy.SkillHitType = SHT_ALWAYHIT
	skCopy.MinWC = 50
	skCopy.MaxWC = 50
	skCopy.Area = 0
	skCopy.TargetNumber = 1

	baseTime := time.Now()
	ok := h.EnqueueMultiHits(p, &skCopy, 1, false, mob.Handle, 0, 0, 0, 0, 1000, baseTime)
	if !ok {
		t.Fatalf("EnqueueMultiHits returned false for HitID=%d", skCopy.HitID)
	}

	// Ejecutar todos los ticks hasta el último HitTime + 50ms
	maxHitMs := elems[len(elems)-1].HitTime
	dmgPackets := 0
	for _, pkt := range drain() {
		if pkt.OpCode == protocol.PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD {
			dmgPackets++
		}
	}
	for elapsed := 100; elapsed <= int(maxHitMs)+200; elapsed += 100 {
		h.TickPendingMultiHits(p, baseTime.Add(time.Duration(elapsed)*time.Millisecond))
		for _, pkt := range drain() {
			if pkt.OpCode == protocol.PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD {
				dmgPackets++
			}
		}
	}
	if len(p.PendingMultiHits) != 0 {
		t.Fatalf("expected all pending multi-hits to be drained, left=%d", len(p.PendingMultiHits))
	}
	if dmgPackets < len(elems) {
		t.Fatalf("expected at least %d PROTO_NC_BAT_SKILLBASH_HIT_DAMAGE_CMD packets, got %d", len(elems), dmgPackets)
	}

	// Verificar aborto si el caster muere antes de que se cumplan los golpes pendientes
	h.EnqueueMultiHits(p, &skCopy, 2, false, mob.Handle, 0, 0, 0, 0, 1000, baseTime)
	if len(p.PendingMultiHits) == 0 {
		t.Fatalf("expected pending multi-hits queued")
	}
	p.State = 3
	p.Char.CurHP = 0
	h.TickPendingMultiHits(p, baseTime.Add(10*time.Second))
	if len(p.PendingMultiHits) != 0 {
		t.Fatalf("expected pending multi-hits to abort on caster death")
	}
}

// TestFase29D_AreaSkill_AreaBMP_LightShot01 verifica AreaSkill.shn + AreaBMP/LightShot01.bmp con rotación direccional.
func TestFase29D_AreaSkill_AreaBMP_LightShot01(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)

	// Buscar LightShot01 en AreaSkill.shn
	var areaDef *AreaSkillDef
	var skillInx string
	for inx, entries := range ds.SkillCatalog.AreaSkillsByInx {
		for i := range entries {
			if strings.EqualFold(entries[i].BMPIndex, "LightShot01") {
				areaDef = &entries[i]
				skillInx = inx
				break
			}
		}
		if areaDef != nil {
			break
		}
	}
	if areaDef == nil {
		t.Fatalf("LightShot01 entry not found in AreaSkill.shn")
	}
	bmp := ds.AreaBMP.GetBMP(areaDef.BMPIndex)
	if bmp == nil {
		t.Fatalf("AreaBMP %q not loaded", areaDef.BMPIndex)
	}

	// Encontrar un píxel activo (>0) y un píxel inactivo (0) en LightShot01.bmp respecto al centro
	cx := bmp.Width / 2
	cy := bmp.Height / 2
	var hitLocalX, hitLocalY int
	foundHit := false
	for y := 0; y < bmp.Height && !foundHit; y++ {
		for x := 0; x < bmp.Width; x++ {
			if bmp.PixelAt(x, y) > 0 && (x != cx || y != cy) {
				hitLocalX = x - cx
				hitLocalY = y - cy
				foundHit = true
				break
			}
		}
	}
	if !foundHit {
		t.Fatalf("no active pixel found in LightShot01.bmp")
	}

	// Probar rotación de 90° (casteando hacia +Y desde (1000, 1000) hacia (1000, 1200)):
	// Con Cos=0, Sin=1: localX = dy, localY = -dx -> para caer en (hitLocalX, hitLocalY),
	// dx = -hitLocalY, dy = hitLocalX.
	casterX, casterY := 1000, 1000
	targetX, targetY := 1000, 1200
	anchorX, anchorY := casterX, casterY
	if areaDef.ImagePin == 1 {
		anchorX, anchorY = targetX, targetY
	}
	var mobHitX, mobHitY int32
	if areaDef.IsDirection {
		mobHitX = int32(anchorX - hitLocalY)
		mobHitY = int32(anchorY + hitLocalX)
	} else {
		mobHitX = int32(anchorX + hitLocalX)
		mobHitY = int32(anchorY + hitLocalY)
	}
	mobIn := spawnTestMob(zMap, 2010, mobHitX, mobHitY, 1000)
	mobOut := spawnTestMob(zMap, 2011, int32(anchorX+bmp.Width*2), int32(anchorY+bmp.Height*2), 1000)

	sk := ds.SkillCatalog.GetByInx(skillInx)
	if sk == nil {
		sk = &SkillDef{ID: 61020, InxName: skillInx, TargetNumber: 10}
	}
	mobs, usedArea := SelectAreaSkillMonsters(zMap, h.dataStore, casterX, casterY, targetX, targetY, 0, sk, areaDef.Step)
	if !usedArea {
		t.Fatalf("expected SelectAreaSkillMonsters to use AreaSkill.shn + AreaBMP for %s", skillInx)
	}
	foundIn, foundOut := false, false
	for _, m := range mobs {
		if m.Handle == mobIn.Handle {
			foundIn = true
		}
		if m.Handle == mobOut.Handle {
			foundOut = true
		}
	}
	if !foundIn || foundOut {
		t.Fatalf("AreaSkill BMP mismatch: foundIn=%v (want true), foundOut=%v (want false)", foundIn, foundOut)
	}
}

// TestFase29D_OfficialAggro_And_ActiveSkillGroup verifica AggroPerDmg/AbsoluteAggro, SS_WHOLEAGGRORATE, SS_TOPAGGRONO y ActiveSkillGroup.shn.
func TestFase29D_OfficialAggro_And_ActiveSkillGroup(t *testing.T) {
	ds := loadFase29DTestDataStore(t)
	h, zMap := newFase29DHandlerAndMap(ds)
	p, _, _ := newFase29DTestPlayerAndClient(t, h, zMap, "TankTester", 1000, 1000)
	mob1 := spawnTestMob(zMap, 2020, 1020, 1000, 5000)
	mob2 := spawnTestMob(zMap, 2021, 1050, 1000, 5000)

	// 1. Fórmula oficial: dmg*AggroPerDmg/1000 + AbsoluteAggro
	tauntSkill := &SkillDef{
		ID:            61030,
		InxName:       "TestTaunt",
		AggroPerDmg:   1500,
		AbsoluteAggro: 500,
		Specials: [5]SkillSpecialEntry{
			{Index: SS_WHOLEAGGRORATE, Value: 500},
			{Index: SS_WHOLEAGGRORANGE, Value: 200},
		},
	}
	gotAggro := calcOfficialSkillAggro(tauntSkill, 200)
	if gotAggro != 800 {
		t.Fatalf("calcOfficialSkillAggro(200, 1500, 500) = %d, want 800", gotAggro)
	}
	applyOfficialSkillAggro(zMap, p, mob1, tauntSkill, 200, 0)
	if mob1.Aggro[p.MapObjectID] < 800 {
		t.Fatalf("expected mob1 aggro >= 800, got %d", mob1.Aggro[p.MapObjectID])
	}
	if mob2.Aggro[p.MapObjectID] <= 0 {
		t.Fatalf("expected SS_WHOLEAGGRORATE/RANGE to add aggro to nearby mob2, got %d", mob2.Aggro[p.MapObjectID])
	}

	// 2. SS_TOPAGGRONO (62): si caster ya es top aggro, no suma amenaza adicional
	mob1.TargetHandle = p.MapObjectID
	beforeTop := mob1.Aggro[p.MapObjectID]
	topNoSkill := &SkillDef{
		ID:            61031,
		AbsoluteAggro: 999,
		Specials:      [5]SkillSpecialEntry{{Index: SS_TOPAGGRONO, Value: 1}},
	}
	applyOfficialSkillAggro(zMap, p, mob1, topNoSkill, 100, 0)
	if mob1.Aggro[p.MapObjectID] != beforeTop {
		t.Fatalf("SS_TOPAGGRONO should not add aggro when caster is already top target: before=%d after=%d", beforeTop, mob1.Aggro[p.MapObjectID])
	}

	// 3. ActiveSkillGroup.shn: consultar bonus real para una skill presente en ActiveSkillGroup.shn
	var grpSkill *SkillDef
	var grpID uint32
	for inx, g := range ds.SkillCatalog.ActiveSkillGroupByInx {
		if g != 0 {
			if s := ds.SkillCatalog.GetByInx(inx); s != nil {
				grpSkill = s
				grpID = g
				break
			}
		}
	}
	if grpSkill == nil {
		t.Fatalf("expected at least one skill mapped in ActiveSkillGroup.shn")
	}
	p.SkillGroupBonuses = map[uint32]map[uint32]int{
		grpID: {SEIT_DAMAGE_RATE_INCREASE: 150},
	}
	if bonus := GetSkillGroupBonus(p, grpSkill, SEIT_DAMAGE_RATE_INCREASE, ds); bonus != 150 {
		t.Fatalf("GetSkillGroupBonus(%s, grp=%d) = %d, want 150", grpSkill.InxName, grpID, bonus)
	}
}
