package zone

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestGMCommand_Performance_MapAndServer(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData failed: %v", err)
	}

	h, _, player, _ := setupFase12TestEnvironment(t)
	h.dataStore = ds
	player.Char.AdminLevel = 100

	cc := &aoiCaptureConn{}
	cli, _ := network.NewClient(cc, nil)
	player.Client = cli

	extractNotices := func(raw []byte) []string {
		var out []string
		for _, pkt := range decodeCapturedPackets(t, raw) {
			if pkt.OpCode == protocol.PROTO_NC_ACT_NOTICE_CMD && len(pkt.Payload) >= 2 {
				msgLen := int(pkt.Payload[1])
				if 2+msgLen <= len(pkt.Payload) {
					out = append(out, string(pkt.Payload[2:2+msgLen]))
				}
			}
		}
		return out
	}

	// 1. &performance (default = resumen global RAM total + Players + Ping)
	if !h.handleGMCommand(player, "&performance") {
		t.Fatalf("&performance should be handled as GM command")
	}
	summaryNotices := extractNotices(cc.buf.Bytes())
	if len(summaryNotices) != 1 || !strings.Contains(summaryNotices[0], "Performance: RAM [") || !strings.Contains(summaryNotices[0], " - Players [") || !strings.Contains(summaryNotices[0], " - Ping [") {
		t.Fatalf("&performance summary notices = %+v, want 'Performance: RAM [...] - Players [...] - Ping [...]'", summaryNotices)
	}

	// 2. &performance map (mapa actual)
	cc.buf.Reset()
	if !h.handleGMCommand(player, "&performance map") {
		t.Fatalf("&performance map should be handled as GM command")
	}
	notices := extractNotices(cc.buf.Bytes())
	if len(notices) != 1 || !strings.Contains(notices[0], "Performance: Map [") || !strings.Contains(notices[0], " - NPC [") {
		t.Fatalf("&performance map notices = %+v, want 'Performance: Map [...] - Players [...] - Mobs [...] - NPC [...]'", notices)
	}

	// 3. &performance server (3 notices: resumen global + RAM Login/World/Zone + DB MySQL)
	cc.buf.Reset()
	if !h.handleGMCommand(player, "&performance server") {
		t.Fatalf("&performance server should be handled as GM command")
	}
	srvNotices := extractNotices(cc.buf.Bytes())
	if len(srvNotices) != 3 {
		t.Fatalf("&performance server expected 3 notices, got %d: %+v", len(srvNotices), srvNotices)
	}
	if !strings.Contains(srvNotices[0], "Performance: Go [") || !strings.Contains(srvNotices[0], " - RAM [") || !strings.Contains(srvNotices[0], " - Players [") {
		t.Fatalf("notice 1 mismatch: %q", srvNotices[0])
	}
	if !strings.Contains(srvNotices[1], "LoginService [") || !strings.Contains(srvNotices[1], "WorldService [") || !strings.Contains(srvNotices[1], "ZoneService [") {
		t.Fatalf("notice 2 mismatch: %q", srvNotices[1])
	}
	if !strings.Contains(srvNotices[2], "DB: MySQL [") || !strings.Contains(srvNotices[2], " - RAM [") {
		t.Fatalf("notice 3 mismatch: %q", srvNotices[2])
	}
}
