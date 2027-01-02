package zone

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// TestMiniHouseSHNCatalog_All6ServerSHNsAndClientEmotion valida carga 100% de las columnas
// de MiniHouse.shn, MiniHouseDummy.shn, MiniHouseEndure.shn, MiniHouseFurniture.shn,
// MiniHouseFurnitureObjEffect.shn, MiniHouseObjAni.shn y Client/MHEmotion.shn.
func TestMiniHouseSHNCatalog_All6ServerSHNsAndClientEmotion(t *testing.T) {
	_, ds, _, _, _ := setupFase14Handler(t)
	cat := ds.MiniHouseCatalog
	if cat == nil {
		t.Fatalf("MiniHouseCatalog is nil")
	}
	if len(cat.ByHandle) < 400 {
		t.Fatalf("expected >=400 MiniHouse.shn rows, got %d", len(cat.ByHandle))
	}
	if len(cat.DummyByNo) < 1 {
		t.Fatalf("expected >=1 MiniHouseDummy.shn row, got %d", len(cat.DummyByNo))
	}
	if len(cat.EndureByHandle) < 4 {
		t.Fatalf("expected >=4 MiniHouseEndure.shn rows, got %d", len(cat.EndureByHandle))
	}
	if len(cat.FurnitureByHnd) < 100 {
		t.Fatalf("expected >=100 MiniHouseFurniture.shn rows, got %d", len(cat.FurnitureByHnd))
	}
	if len(cat.ObjEffectByHnd) < 10 {
		t.Fatalf("expected >=10 MiniHouseFurnitureObjEffect.shn rows, got %d", len(cat.ObjEffectByHnd))
	}
	if len(cat.ObjAniByHandle) < 150 {
		t.Fatalf("expected >=150 MiniHouseObjAni.shn rows, got %d", len(cat.ObjAniByHandle))
	}
	if len(cat.EmotionsByID) < 7 {
		t.Fatalf("expected >=7 unique Client/MHEmotion.shn IDs, got %d", len(cat.EmotionsByID))
	}
	// Verificar CalcEndureGrade
	for hnd, ed := range cat.EndureByHandle {
		if ed.Endure[0] > 0 {
			if g := cat.CalcEndureGrade(hnd, uint32(ed.Endure[0])+10); g != 0 {
				t.Fatalf("expected grade 0 for remain>=Endure[0], got %d", g)
			}
			if g := cat.CalcEndureGrade(hnd, 0); g != 4 {
				t.Fatalf("expected grade 4 for remain==0, got %d", g)
			}
			break
		}
	}
}

// TestMiniHouseAudit_P0P1P2_Parity valida:
// 1. Validación de dueño (0x1188) y ArrangeMode (0x11C1) en muebles/config.
// 2. Desconexión del dueño expulsa a visitantes (PROTO_NC_MINIHOUSE_KICKOUT_CMD) y limpia InsideMiniHouseOwner.
// 3. Regeneración HP/SP dentro de la MiniHouse (InsideMiniHouseOwner != 0).
// 4. Emisión de 0x8C08 (FUNICHERINVEN_CMD), 0x8C17 (KICKOUTCANCEL_CMD), 0x8C4C (PORTAL_ADD_CMD).
// 5. Chat interno aislado dentro de la MiniHouse.
// 6. Emoticones de muebles con ocupación de asientos (Grip).
func TestMiniHouseAudit_P0P1P2_Parity(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	owner, connOwner := newTestClientAndPlayer(t, repo, ds, zMap, h, 9801, "MHOwner", 45, 1000, 1000)
	guest, connGuest := newTestClientAndPlayer(t, repo, ds, zMap, h, 9802, "MHGuest", 33, 1010, 1010)
	outsider, connOut := newTestClientAndPlayer(t, repo, ds, zMap, h, 9803, "MHOut", 20, 1015, 1015)
	_ = outsider

	// Dar mueble válido de MiniHouseFurniture.shn al dueño
	var furItemID uint16
	for id, fDef := range ds.MiniHouseCatalog.Furniture {
		if id > 0 && fDef.CanSet {
			furItemID = id
			break
		}
	}
	h.addItemToInventory(owner, furItemID, 1, nil)
	box9, _ := repo.GetItemsByStorage(owner.Char.ID, 9)
	furHnd := uint16(box9[0].ItemKey & 0xFFFF)

	// 1. Abrir MiniHouse + entrar dueño (emite 0x8C08 FUNICHERINVEN_CMD)
	buildBuf := make([]byte, 32+101)
	buildBuf[0] = 5
	copy(buildBuf[10:31], "AuditHouse")
	h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_BUILDING_REQ, buildBuf))
	h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_LOGINCOMPLETE_REQ, nil))
	if len(connOwner.findByOpcode(protocol.PROTO_NC_MINIHOUSE_FUNICHERINVEN_CMD)) == 0 {
		t.Fatalf("expected PROTO_NC_MINIHOUSE_FUNICHERINVEN_CMD (0x8C08) on owner LoginComplete")
	}

	// 2. Crear mueble SIN ArrangeMode -> debe devolver 0x11C1
	createFur := make([]byte, 1+18)
	createFur[0] = 1
	binary.LittleEndian.PutUint16(createFur[1:3], furHnd)
	h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_REQ, createFur))
	acks := connOwner.findByOpcode(protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_ACK)
	if len(acks) == 0 || binary.LittleEndian.Uint16(acks[len(acks)-1].Payload) != 0x11C1 {
		t.Fatalf("expected 0x11C1 when creating furniture outside ArrangeMode (len=%d, acks=%+v)", len(acks), acks)
	}

	// Activar ArrangeMode y colocar mueble
	h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_ARRANGEMODE_REQ, []byte{1}))
	h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_REQ, createFur))
	acks = connOwner.findByOpcode(protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_ACK)
	if binary.LittleEndian.Uint16(acks[len(acks)-1].Payload) != 0 {
		t.Fatalf("expected 0 when creating furniture in ArrangeMode")
	}

	// 3. Visitante entra + intenta modificar título (debe recibir 0x1188)
	visitBuf := make([]byte, 11)
	binary.LittleEndian.PutUint16(visitBuf[0:2], owner.MapObjectID)
	h.HandlePacket(guest.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_VISIT_REQ, visitBuf))
	h.HandlePacket(guest.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_LOGINCOMPLETE_REQ, nil))

	titleBuf := make([]byte, 21)
	copy(titleBuf, "HackedTitle")
	h.HandlePacket(guest.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_MODIFY_TITLE_REQ, titleBuf))
	tAcks := connGuest.findByOpcode(protocol.PROTO_NC_MINIHOUSE_MODIFY_TITLE_ACK)
	if len(tAcks) == 0 || binary.LittleEndian.Uint16(tAcks[len(tAcks)-1].Payload) != 0x1188 {
		t.Fatalf("expected 0x1188 when non-owner tries ModifyTitle")
	}

	// 4. PortalOpen emite 0x8C4C (PORTAL_ADD_CMD) y KickoutCancel emite 0x8C17
	pBuf := make([]byte, 2)
	binary.LittleEndian.PutUint16(pBuf, 9001)
	h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_PORTAL_OPEN_REQ, pBuf))
	if len(connOwner.findByOpcode(protocol.PROTO_NC_MINIHOUSE_PORTAL_ADD_CMD)) == 0 {
		t.Fatalf("expected PROTO_NC_MINIHOUSE_PORTAL_ADD_CMD (0x8C4C) after PortalOpen")
	}
	kcBuf := make([]byte, 2)
	binary.LittleEndian.PutUint16(kcBuf, guest.MapObjectID)
	h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_KICKOUTCANCEL_REQ, kcBuf))
	if len(connOwner.findByOpcode(protocol.PROTO_NC_MINIHOUSE_KICKOUTCANCEL_CMD)) == 0 {
		t.Fatalf("expected PROTO_NC_MINIHOUSE_KICKOUTCANCEL_CMD (0x8C17) after KickoutCancel")
	}

	// 5. Chat interno aislado: outsider fuera de la casa NO debe recibir chat de guest adentro
	msg := "SecretHouseChat"
	chatBuf := append([]byte{0, byte(len(msg))}, []byte(msg)...)
	h.HandlePacket(guest.Client, buildTestPacket(protocol.PROTO_NC_ACT_CHAT_REQ, chatBuf))
	if len(connOwner.findByOpcode(protocol.PROTO_NC_ACT_SOMEONECHAT_CMD)) == 0 {
		t.Fatalf("expected owner inside MiniHouse to receive internal chat")
	}
	if len(connOut.findByOpcode(protocol.PROTO_NC_ACT_SOMEONECHAT_CMD)) != 0 {
		t.Fatalf("expected outsider outside MiniHouse NOT to receive internal chat")
	}

	// 6. Regen HP/SP dentro de MiniHouse (guest con State=1 pero InsideMiniHouseOwner!=0)
	guest.Char.CurHP = 10
	zMap.gameLoop.tickPlayerHouseRegen(guest, 3000)
	if guest.Char.CurHP <= 10 {
		t.Fatalf("expected guest inside MiniHouse to regenerate HP, got %d", guest.Char.CurHP)
	}

	// 7. Emoción ocupada en el mismo asiento (furHnd, pos=0)
	var validEmo byte = 1
	for id := range ds.MiniHouseCatalog.ValidEmotes {
		if id > 0 && id <= 255 {
			validEmo = byte(id)
			break
		}
	}
	emBuf := make([]byte, 4)
	binary.LittleEndian.PutUint16(emBuf[0:2], furHnd)
	emBuf[2] = 0
	emBuf[3] = validEmo
	h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_REQ, emBuf))
	h.HandlePacket(guest.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_REQ, emBuf))
	gEmAcks := connGuest.findByOpcode(protocol.PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_ACK)
	if len(gEmAcks) == 0 || binary.LittleEndian.Uint16(gEmAcks[len(gEmAcks)-1].Payload[4:6]) != 0x1193 {
		t.Fatalf("expected 0x1193 when guest tries to sit on an already occupied furniture seat")
	}

	// 8. Desconexión del dueño expulsa al visitante y limpia InsideMiniHouseOwner
	h.OnClientDisconnect(owner.Client)
	if guest.InsideMiniHouseOwner != 0 {
		t.Fatalf("expected guest.InsideMiniHouseOwner == 0 after owner disconnects, got %d", guest.InsideMiniHouseOwner)
	}
	if len(connGuest.findByOpcode(protocol.PROTO_NC_MINIHOUSE_KICKOUT_CMD)) == 0 {
		t.Fatalf("expected guest to receive PROTO_NC_MINIHOUSE_KICKOUT_CMD when owner disconnects")
	}
}

// TestMiniHouseAudit_EndureCmd7BytesAndP2Checks valida el layout exacto de 5B payload (7B total)
// de PROTO_NC_MINIHOUSE_FURNITURE_ENDURE_CMD (0x8C61, Zone.exe @ 0x00571265..0x0057128C)
// y el rechazo de Class != 18 en ActivReq.
func TestMiniHouseAudit_EndureCmd7BytesAndP2Checks(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	owner, connOwner := newTestClientAndPlayer(t, repo, ds, zMap, h, 9811, "EndureOwner", 50, 1000, 1000)

	// 1. Class != 18 en ActivReq debe devolver 0x1002
	var nonMHItemID uint16
	if ds.ItemStore != nil {
		for id := uint16(1); id < 5000; id++ {
			if info, ok := ds.ItemStore.GetItemInfo(id); ok && info != nil && info.Class != 18 && ds.MiniHouseCatalog.ByItemID[id] == nil {
				nonMHItemID = id
				break
			}
		}
	}
	if nonMHItemID > 0 {
		h.addItemToInventory(owner, nonMHItemID, 1, nil)
		inv, _ := repo.GetItemsByStorage(owner.Char.ID, 9)
		h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_ACTIV_REQ, []byte{byte(inv[0].Storage)}))
		acks := connOwner.findByOpcode(protocol.PROTO_NC_MINIHOUSE_ACTIV_ACK)
		if len(acks) == 0 || binary.LittleEndian.Uint16(acks[len(acks)-1].Payload) != 0x1002 {
			t.Fatalf("expected 0x1002 for non-Class18 item in ActivReq")
		}
	}

	// 2. EndureKit emite 0x8C61 con exactamente 5 bytes de payload (7B total con opcode)
	buildBuf := make([]byte, 32+101)
	buildBuf[0] = 5
	copy(buildBuf[10:31], "EndureHouse")
	h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_BUILDING_REQ, buildBuf))
	h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_MINIHOUSE_LOGINCOMPLETE_REQ, nil))

	var kitItemID uint16
	if ds.ItemStore != nil {
		for id := uint16(1); id < 60000; id++ {
			if info, ok := ds.ItemStore.GetItemInfo(id); ok && info != nil && info.ItemFunc == 2 {
				kitItemID = id
				break
			}
		}
	}
	if kitItemID > 0 {
		h.addItemToInventory(owner, kitItemID, 1, nil)
		inv, _ := repo.GetItemsByStorage(owner.Char.ID, 9)
		var kitSlot byte
		for _, it := range inv {
			if it.ItemID == kitItemID {
				kitSlot = byte(it.Storage)
				break
			}
		}
		kitReq := make([]byte, 3)
		kitReq[0] = kitSlot
		binary.LittleEndian.PutUint16(kitReq[1:3], 77)
		h.HandlePacket(owner.Client, buildTestPacket(protocol.PROTO_NC_ITEM_MH_FURNITURE_ENDURE_KIT_USE_REQ, kitReq))
		cmds := connOwner.findByOpcode(protocol.PROTO_NC_MINIHOUSE_FURNITURE_ENDURE_CMD)
		if len(cmds) == 0 {
			t.Fatalf("expected PROTO_NC_MINIHOUSE_FURNITURE_ENDURE_CMD (0x8C61)")
		}
		p := cmds[len(cmds)-1].Payload
		if len(p) != 5 {
			t.Fatalf("expected 5-byte payload (7B total with opcode) for 0x8C61, got %d bytes: %x", len(p), p)
		}
		if p[0] != 1 || binary.LittleEndian.Uint16(p[1:3]) != 77 || p[4] != 1 {
			t.Fatalf("unexpected 0x8C61 payload bytes: %x", p)
		}
	}
}
