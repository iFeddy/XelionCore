package zone

import (
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestModerationAudit_All56AdminLvSetCommandsAndSetPK(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	if ds.AdminLvCatalog == nil || len(ds.AdminLvCatalog.Levels) != 56 {
		t.Fatalf("expected 56 commands in AdminLvSet.shn, got %d", len(ds.AdminLvCatalog.Levels))
	}
	for cmd := range ds.AdminLvCatalog.Levels {
		if _, ok := gmRegistry[cmd]; !ok {
			t.Fatalf("AdminLvSet.shn command %q is not registered in gmRegistry", cmd)
		}
	}

	// Rama negativa: AdminLevel == 0 no recibe notice ni en comando conocido ni desconocido
	normal, normConn := newTestClientAndPlayer(t, repo, ds, zMap, h, 9801, "NormalMod", 10, 1500, 1500)
	normal.Char.AdminLevel = 0
	for _, cmd := range []string{"&setpk on", "&nonexistentcmd"} {
		payload := append([]byte{0, byte(len(cmd))}, []byte(cmd)...)
		h.HandlePacket(normal.Client, buildTestPacket(protocol.PROTO_NC_ACT_CHAT_REQ, payload))
	}
	if len(normConn.findByOpcode(protocol.PROTO_NC_ACT_NOTICE_CMD)) != 0 {
		t.Fatalf("expected 0 GM notices for AdminLevel=0")
	}
	if normal.IsPKer {
		t.Fatalf("expected NormalMod.IsPKer=false")
	}

	// Rama positiva: GM Lv 100 ejecuta &setpk on/off (FreePKZone en el mapa actual)
	gm, gmConn := newTestClientAndPlayer(t, repo, ds, zMap, h, 9802, "GMMod", 99, 1600, 1600)
	gm.Char.AdminLevel = 100
	cmdOn := "&setpk on"
	h.HandlePacket(gm.Client, buildTestPacket(protocol.PROTO_NC_ACT_CHAT_REQ, append([]byte{0, byte(len(cmdOn))}, []byte(cmdOn)...)))
	if len(gmConn.findByOpcode(protocol.PROTO_NC_ACT_NOTICE_CMD)) == 0 {
		t.Fatalf("expected GM notice after &setpk on")
	}
	cmdOff := "&setpk off"
	h.HandlePacket(gm.Client, buildTestPacket(protocol.PROTO_NC_ACT_CHAT_REQ, append([]byte{0, byte(len(cmdOff))}, []byte(cmdOff)...)))

	// Verificar cleanupGMPlayerState en OnClientDisconnect
	setGMStaticDamage(gm.Char.ID, 777)
	setGMForceCritical(gm.Char.ID, true)
	h.OnClientDisconnect(gm.Client)
	if getGMStaticDamage(gm.Char.ID) != 0 || getGMForceCritical(gm.Char.ID) {
		t.Fatalf("expected GM volatile state cleaned up on OnClientDisconnect")
	}
}

func TestModerationAudit_AnnounceDataSHNAndAntiSpamAndPrisonS2S(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	bridge := &memWMSBridge{}
	h.SetWMSBridge(bridge)

	p, conn := newTestClientAndPlayer(t, repo, ds, zMap, h, 9803, "SpamTest", 15, 1500, 1500)
	p.Char.AdminLevel = 0

	// 1. AnnounceData.shn: Type 4 tiene Value=20 (rama negativa < 20, rama positiva >= 20)
	if h.EmitSystemAnnounce(4, 19, "SpamTest", 19) {
		t.Fatalf("expected AnnounceData Type 4 with value 19 (<20) NOT to emit")
	}
	if !h.EmitSystemAnnounce(4, 20, "SpamTest", 20) {
		t.Fatalf("expected AnnounceData Type 4 with value 20 (>=20) to emit")
	}
	annPkts := conn.findByOpcode(protocol.PROTO_NC_ANNOUNCE_W2C_CMD)
	if len(annPkts) == 0 {
		t.Fatalf("expected PROTO_NC_ANNOUNCE_W2C_CMD packet sent to client")
	}
	// Verificar layout binario exacto de Zone.exe @ 0x005B8D30: [Type(1), Len(1)=strlen+1, msg..., 0x00]
	pay := annPkts[0].Payload
	if len(pay) < 4 || pay[0] != 4 || int(pay[1]) != len(pay)-2 || pay[len(pay)-1] != 0 {
		t.Fatalf("unexpected PROTO_NC_ANNOUNCE_W2C_CMD binary layout: %x", pay)
	}
	if bridge.countBySymbol("wms_NC_ANNOUNCE_Z2W_CMD") == 0 {
		t.Fatalf("expected wms_NC_ANNOUNCE_Z2W_CMD forwarded to WorldService")
	}

	// 2. SpamerPenaltyRule.shn (RepeatRule=3, SecondRule=3000ms) + SpamerPenalty.shn (Lv1 ChatBlockTime=10s)
	now := time.Now()
	if b, _ := h.checkAndRecordChatSpam(p, now); b {
		t.Fatalf("1st msg should not be blocked")
	}
	if b, _ := h.checkAndRecordChatSpam(p, now.Add(200*time.Millisecond)); b {
		t.Fatalf("2nd msg should not be blocked")
	}
	if b, rem := h.checkAndRecordChatSpam(p, now.Add(400*time.Millisecond)); !b || rem != 10 {
		t.Fatalf("3rd msg within SecondRule should block for 10s (Lv1), got blocked=%v rem=%d", b, rem)
	}
	cleanupPlayerSpamState(p.Char.ID)

	// 3. S2S Prison GO / END y S2S Event ADD / DEL
	h.DispatchWMS("wms_NC_ZONE_PRISON_GO_REQ", map[string]interface{}{"charName": "SpamTest", "minutes": 5})
	if !isZonePlayerInPrison(p.Char.ID) {
		t.Fatalf("expected SpamTest marked in prison after wms_NC_ZONE_PRISON_GO_REQ")
	}
	h.DispatchWMS("wms_NC_ZONE_PRISON_END_CMD", map[string]interface{}{"charName": "SpamTest"})
	if isZonePlayerInPrison(p.Char.ID) {
		t.Fatalf("expected SpamTest released from prison after wms_NC_ZONE_PRISON_END_CMD")
	}

	h.DispatchWMS("wms_NC_EVENT_ADD_UPDATE_EVENT_CMD", map[string]interface{}{"event_no": 42, "title": "DoubleEXP"})
	if activeZoneGMEventCount() == 0 {
		t.Fatalf("expected active GM event after wms_NC_EVENT_ADD_UPDATE_EVENT_CMD")
	}
	h.DispatchWMS("wms_NC_EVENT_DEL_EVENT_CMD", map[string]interface{}{"event_no": 42})
	if activeZoneGMEventCount() != 0 {
		t.Fatalf("expected 0 active GM events after wms_NC_EVENT_DEL_EVENT_CMD")
	}
}
