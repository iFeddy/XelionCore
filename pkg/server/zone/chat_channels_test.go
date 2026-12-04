package zone

import (
	"strings"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestZoneChatChannels_NormalShoutRoarAndNoDupWhisper(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	bridge := &memWMSBridge{}
	h.SetWMSBridge(bridge)

	// Segundo mapa en el mismo ZoneService para validar alcance local vs global (Roar)
	zMap2 := NewZoneMap(2, "Eld", "Elderine")
	h.mapManager.mu.Lock()
	h.mapManager.maps["Eld"] = zMap2
	h.mapManager.mu.Unlock()

	pNormal, cNormal := newTestClientAndPlayer(t, repo, ds, zMap, h, 9701, "NormHero", 30, 1000, 1000)
	pNormal.Char.AdminLevel = 0
	pNormal.Client.Admin = 1 // nAuthID = 1 para cuentas normales

	pGM, cGM := newTestClientAndPlayer(t, repo, ds, zMap, h, 9702, "GMHero", 30, 1050, 1050)
	pGM.Char.AdminLevel = 100
	pGM.Client.Admin = 4

	pOtherMap, cOtherMap := newTestClientAndPlayer(t, repo, ds, zMap2, h, 9703, "OtherMap", 30, 2000, 2000)
	pOtherMap.Char.AdminLevel = 0
	pOtherMap.Client.Admin = 1

	// 1) Chat Normal / Local (0x2001 -> 0x2002): flag=0 para jugador normal (AdminLevel=0, Admin=1)
	msgNorm := "Hola local"
	chatBuf := append([]byte{0, byte(len(msgNorm))}, []byte(msgNorm)...)
	h.HandlePacket(pNormal.Client, buildTestPacket(protocol.PROTO_NC_ACT_CHAT_REQ, chatBuf))

	normChats := cGM.findByOpcode(protocol.PROTO_NC_ACT_SOMEONECHAT_CMD)
	if len(normChats) != 1 {
		t.Fatalf("expected 1 SOMEONECHAT_CMD for local listener, got %d", len(normChats))
	}
	// Layout 0x2002: linkCnt[1] + handle[2] + len[1] + flag[1] + fontColor[1] + balloonColor[1] + text
	if normChats[0].Payload[4]&0x01 != 0 {
		t.Fatalf("normal player local chat must have GM bit=0, got flag=0x%02X", normChats[0].Payload[4])
	}
	if len(cOtherMap.findByOpcode(protocol.PROTO_NC_ACT_SOMEONECHAT_CMD)) != 0 {
		t.Fatalf("local chat must not leak to another map")
	}

	// 1b) Chat Normal / Local de GM (AdminLevel=100): flag bit0=1
	msgGM := "Aviso GM local"
	gmChatBuf := append([]byte{0, byte(len(msgGM))}, []byte(msgGM)...)
	h.HandlePacket(pGM.Client, buildTestPacket(protocol.PROTO_NC_ACT_CHAT_REQ, gmChatBuf))

	gmChats := cNormal.findByOpcode(protocol.PROTO_NC_ACT_SOMEONECHAT_CMD)
	if len(gmChats) < 2 {
		t.Fatalf("expected 2 SOMEONECHAT_CMD (own + GM), got %d", len(gmChats))
	}
	lastGMChat := gmChats[len(gmChats)-1]
	if lastGMChat.Payload[4]&0x01 == 0 {
		t.Fatalf("GM local chat must have GM bit=1, got flag=0x%02X", lastGMChat.Payload[4])
	}

	// 2) Map Shout (0x201E -> 0x201F): solo mapa actual, NO otro mapa y NO S2S global
	shoutMsg := "Grito en mapa"
	shoutBuf := append([]byte{0, byte(len(shoutMsg))}, []byte(shoutMsg)...)
	h.HandlePacket(pNormal.Client, buildTestPacket(protocol.PROTO_NC_ACT_SHOUT_CMD, shoutBuf))

	shoutsSameMap := cGM.findByOpcode(protocol.PROTO_NC_ACT_SOMEONESHOUT_CMD)
	if len(shoutsSameMap) != 1 {
		t.Fatalf("expected 1 SOMEONESHOUT_CMD in same map, got %d", len(shoutsSameMap))
	}
	// Layout 0x201F: linkCnt[1] + talker[20] + flag[1] + len[1] + text
	if shoutsSameMap[0].Payload[21] != 0 {
		t.Fatalf("normal player map shout must have flag=0, got %d", shoutsSameMap[0].Payload[21])
	}
	if len(cOtherMap.findByOpcode(protocol.PROTO_NC_ACT_SOMEONESHOUT_CMD)) != 0 {
		t.Fatalf("map shout must not broadcast to other maps")
	}
	if bridge.countBySymbol("wms_NC_CT_CHARTTING_CMD") != 0 {
		t.Fatalf("map shout must not relay globally over S2S")
	}

	// 3) World Megaphone / Roar (0x204B -> 0x204C + 0x201F global + S2S):
	// 3a) Sin ítem en el slot -> ROAR_ACK errCode=1 y sin broadcast
	roarMsgFail := "Sin megafono"
	roarBufFail := append([]byte{5, byte(len(roarMsgFail))}, []byte(roarMsgFail)...)
	h.HandlePacket(pNormal.Client, buildTestPacket(protocol.PROTO_NC_ACT_ROAR_REQ, roarBufFail))
	roarAcks := cNormal.findByOpcode(protocol.PROTO_NC_ACT_ROAR_ACK)
	if len(roarAcks) != 1 || roarAcks[0].Payload[0] == 0 {
		t.Fatalf("expected ROAR_ACK error when item missing, got count=%d", len(roarAcks))
	}

	// 3b) Jugador normal CON ítem en slot 5 -> consume ítem, broadcast a TODOS los mapas con flag=0 y S2S senderFlag=0
	_ = repo.CreateItem(&database.Item{ItemKey: 888001, Owner: pNormal.Char.ID, ItemID: 8001, StorageType: 9, Storage: 5, Flags: 1})
	roarMsgNorm := "Mensaje global normal"
	roarBufNorm := append([]byte{5, byte(len(roarMsgNorm))}, []byte(roarMsgNorm)...)
	h.HandlePacket(pNormal.Client, buildTestPacket(protocol.PROTO_NC_ACT_ROAR_REQ, roarBufNorm))

	otherMapRoars := cOtherMap.findByOpcode(protocol.PROTO_NC_ACT_SOMEONESHOUT_CMD)
	if len(otherMapRoars) != 1 {
		t.Fatalf("expected 1 global roar in other map, got %d", len(otherMapRoars))
	}
	if otherMapRoars[0].Payload[21] != 0 {
		t.Fatalf("normal player roar must have flag=0, got %d", otherMapRoars[0].Payload[21])
	}
	if gotSender := strings.TrimRight(string(otherMapRoars[0].Payload[1:21]), "\x00"); gotSender != "NormHero" {
		t.Fatalf("unexpected roar sender=%q", gotSender)
	}
	if bridge.countBySymbol("wms_NC_CT_CHARTTING_CMD") != 1 {
		t.Fatalf("expected 1 S2S roar relay, got %d", bridge.countBySymbol("wms_NC_CT_CHARTTING_CMD"))
	}
	if evFlag, _ := bridge.events[0].Payload["senderFlag"].(int); evFlag != 0 {
		t.Fatalf("expected S2S roar senderFlag=0 for normal player, got %v", bridge.events[0].Payload["senderFlag"])
	}

	// 3c) GM CON ítem en slot 6 -> flag=1 y S2S senderFlag=1
	_ = repo.CreateItem(&database.Item{ItemKey: 888002, Owner: pGM.Char.ID, ItemID: 8001, StorageType: 9, Storage: 6, Flags: 1})
	roarMsgGM := "Mensaje global GM"
	roarBufGM := append([]byte{6, byte(len(roarMsgGM))}, []byte(roarMsgGM)...)
	h.HandlePacket(pGM.Client, buildTestPacket(protocol.PROTO_NC_ACT_ROAR_REQ, roarBufGM))

	otherMapRoars2 := cOtherMap.findByOpcode(protocol.PROTO_NC_ACT_SOMEONESHOUT_CMD)
	if len(otherMapRoars2) != 2 {
		t.Fatalf("expected 2 global roars in other map, got %d", len(otherMapRoars2))
	}
	if otherMapRoars2[1].Payload[21] != 1 {
		t.Fatalf("GM roar must have flag=1, got %d", otherMapRoars2[1].Payload[21])
	}
	if evFlag, _ := bridge.events[1].Payload["senderFlag"].(int); evFlag != 1 {
		t.Fatalf("expected S2S roar senderFlag=1 for GM, got %v", bridge.events[1].Payload["senderFlag"])
	}

	// 4) Inbound S2S "roar" desde otra Zona preserva senderFlag (0 normal, 1 GM)
	h.ApplyIncomingWMS("wms_NC_CT_CHARTTING_CMD", 0, 2, map[string]any{
		"type":       "roar",
		"sender":     "RemotePlayer",
		"message":    "Desde otra zona",
		"senderFlag": float64(0),
		"inbound":    true,
	})
	otherMapRoars3 := cOtherMap.findByOpcode(protocol.PROTO_NC_ACT_SOMEONESHOUT_CMD)
	if len(otherMapRoars3) != 3 || otherMapRoars3[2].Payload[21] != 0 {
		t.Fatalf("expected inbound S2S roar with flag=0, got count=%d", len(otherMapRoars3))
	}

	// 5) Inbound S2S "whisper" NO debe emitir un segundo SOMEONEWHISPER_CMD en ZoneService
	h.ApplyIncomingWMS("wms_NC_CT_CHARTTING_CMD", 0, 2, map[string]any{
		"type":    "whisper",
		"sender":  "GMHero",
		"target":  "NormHero",
		"message": "Duplicado prohibido",
		"inbound": true,
	})
	if len(cNormal.findByOpcode(protocol.PROTO_NC_ACT_SOMEONEWHISPER_CMD)) != 0 {
		t.Fatalf("ZoneService must NOT emit duplicate SOMEONEWHISPER_CMD on inbound S2S whisper")
	}
}
