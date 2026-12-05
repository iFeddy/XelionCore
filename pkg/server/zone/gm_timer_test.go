package zone

import (
	"encoding/binary"
	"path/filepath"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestGMCommand_Timer_BroadcastsRestMinuteToMap(t *testing.T) {
	ds, err := LoadAllData(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatalf("LoadAllData failed: %v", err)
	}

	h, zm, gm, _ := setupFase12TestEnvironment(t)
	h.dataStore = ds
	gm.Char.AdminLevel = 100

	gmConn := &aoiCaptureConn{}
	gmCli, _ := network.NewClient(gmConn, nil)
	gm.Client = gmCli

	otherConn := &aoiCaptureConn{}
	otherCli, _ := network.NewClient(otherConn, nil)
	other := &ZonePlayer{
		MapObjectID: gm.MapObjectID + 1,
		Client:      otherCli,
		CurrentMap:  zm,
		Char:        &database.Character{Name: "OtherPlayer"},
	}
	zm.AddPlayer(other)

	// 1. &timer 120 -> PROTO_NC_MISC_RESTMINUTE_CMD (0x0810) { flag=1, second=120 } a todos en el mapa
	if !h.handleGMCommand(gm, "&timer 120") {
		t.Fatalf("&timer 120 should be handled as GM command")
	}

	assertRestMinute := func(name string, raw []byte, wantSec uint16) {
		t.Helper()
		found := false
		for _, pkt := range decodeCapturedPackets(t, raw) {
			if pkt.OpCode == protocol.PROTO_NC_MISC_RESTMINUTE_CMD {
				found = true
				if len(pkt.Payload) != 3 {
					t.Fatalf("%s: expected 3-byte payload for 0x0810, got %d (%x)", name, len(pkt.Payload), pkt.Payload)
				}
				if pkt.Payload[0] != 1 {
					t.Fatalf("%s: expected flag=1, got %d", name, pkt.Payload[0])
				}
				gotSec := binary.LittleEndian.Uint16(pkt.Payload[1:3])
				if gotSec != wantSec {
					t.Fatalf("%s: expected second=%d, got %d", name, wantSec, gotSec)
				}
			}
		}
		if !found {
			t.Fatalf("%s: did not receive PROTO_NC_MISC_RESTMINUTE_CMD (0x0810)", name)
		}
	}

	assertRestMinute("gm", gmConn.buf.Bytes(), 120)
	assertRestMinute("other", otherConn.buf.Bytes(), 120)

	// 2. &timer 0 -> limpia/oculta KQuestTimeWin en todos los clientes del mapa
	gmConn.buf.Reset()
	otherConn.buf.Reset()
	if !h.handleGMCommand(gm, "&timer 0") {
		t.Fatalf("&timer 0 should be handled as GM command")
	}
	assertRestMinute("gm-clear", gmConn.buf.Bytes(), 0)
	assertRestMinute("other-clear", otherConn.buf.Bytes(), 0)
}

func TestGMCommand_KillAllMob_DeathAnimAndRespawn(t *testing.T) {
	ds, err := LoadAllData(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatalf("LoadAllData failed: %v", err)
	}

	h, zm, gm, _ := setupFase12TestEnvironment(t)
	h.dataStore = ds
	gm.Char.AdminLevel = 100
	mob := &ZoneMonster{
		MobID:   1,
		InxName: "Slime",
		Name:    "Slime",
		CurHP:   100,
		MaxHP:   100,
	}
	zm.AddMonster(mob)

	gmConn := &aoiCaptureConn{}
	gmCli, _ := network.NewClient(gmConn, nil)
	gm.Client = gmCli

	if !h.handleGMCommand(gm, "&killallmob") {
		t.Fatalf("&killallmob should be handled as GM command")
	}

	// 1. Verificar que emitió PROTO_NC_BAT_REALLYKILL_CMD (0x244A) con (mob.Handle, gm.MapObjectID)
	foundKill := false
	for _, pkt := range decodeCapturedPackets(t, gmConn.buf.Bytes()) {
		if pkt.OpCode == protocol.PROTO_NC_BAT_REALLYKILL_CMD && len(pkt.Payload) == 4 {
			deadHnd := binary.LittleEndian.Uint16(pkt.Payload[0:2])
			killerHnd := binary.LittleEndian.Uint16(pkt.Payload[2:4])
			if deadHnd == mob.Handle && killerHnd == gm.MapObjectID {
				foundKill = true
				break
			}
		}
	}
	if !foundKill {
		t.Fatalf("expected PROTO_NC_BAT_REALLYKILL_CMD (0x244A) for mob %d killed by %d", mob.Handle, gm.MapObjectID)
	}

	// 2. Verificar que el mob sigue en zm.mobs (NO borrado) con IsDead=true, CorpseDeleteAt y RespawnTime agendados
	zm.mu.RLock()
	stillTracked := zm.mobs[mob.Handle]
	zm.mu.RUnlock()
	if stillTracked == nil {
		t.Fatalf("mob %d was deleted from zm.mobs; it would never respawn", mob.Handle)
	}
	mob.mu.RLock()
	isDead := mob.IsDead
	curHP := mob.CurHP
	corpseAt := mob.CorpseDeleteAt
	respawnAt := mob.RespawnTime
	mob.mu.RUnlock()
	if !isDead || curHP != 0 {
		t.Fatalf("expected mob dead with CurHP=0, got IsDead=%v CurHP=%d", isDead, curHP)
	}
	if corpseAt.IsZero() {
		t.Fatalf("expected CorpseDeleteAt to be scheduled for 0x1C0E cleanup")
	}
	if respawnAt.IsZero() {
		t.Fatalf("expected RespawnTime to be scheduled so mob respawns")
	}
}

func TestGMCommand_StaticDamage(t *testing.T) {
	ds, err := LoadAllData(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatalf("LoadAllData failed: %v", err)
	}

	h, zm, gm, _ := setupFase12TestEnvironment(t)
	h.dataStore = ds
	gm.Char.AdminLevel = 100
	defer setGMStaticDamage(gm.Char.ID, 0)

	mob := &ZoneMonster{
		MobID:   1,
		InxName: "Slime",
		Name:    "Slime",
		CurHP:   10000,
		MaxHP:   10000,
	}
	zm.AddMonster(mob)

	// 1. &staticdamage 1 -> daño exacto de 1 en auto-ataque y skills
	if !h.handleGMCommand(gm, "&staticdamage 1") {
		t.Fatalf("&staticdamage 1 should be handled")
	}
	if got := getGMStaticDamage(gm.Char.ID); got != 1 {
		t.Fatalf("expected static damage 1, got %d", got)
	}
	gm.TargetHandle = mob.Handle
	gm.IsAutoAttacking = true
	h.ExecuteAutoAttack(gm, gm.LastAttackTime.Add(5*1e9))
	if mob.CurHP != 9999 {
		t.Fatalf("after &staticdamage 1 auto-attack expected mob CurHP=9999, got %d", mob.CurHP)
	}

	// 2. &staticdamage 3000 -> daño exacto de 3000 en skill y auto-ataque
	if !h.handleGMCommand(gm, "&staticdamage 3000") {
		t.Fatalf("&staticdamage 3000 should be handled")
	}
	res, _ := h.resolveSkillBlastOnEntity(gm, mob, nil, 0, 0)
	if res.Damage != 3000 || mob.CurHP != 6999 {
		t.Fatalf("after &staticdamage 3000 skill expected dmg=3000 CurHP=6999, got dmg=%d CurHP=%d", res.Damage, mob.CurHP)
	}

	// 3. &staticdamage 0 -> desactiva
	if !h.handleGMCommand(gm, "&staticdamage 0") {
		t.Fatalf("&staticdamage 0 should be handled")
	}
	if got := getGMStaticDamage(gm.Char.ID); got != 0 {
		t.Fatalf("expected static damage 0 after disable, got %d", got)
	}
}

func TestGMCommand_Critical(t *testing.T) {
	ds, err := LoadAllData(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatalf("LoadAllData failed: %v", err)
	}

	h, zm, gm, _ := setupFase12TestEnvironment(t)
	h.dataStore = ds
	gm.Char.AdminLevel = 100
	defer setGMForceCritical(gm.Char.ID, false)

	mob := &ZoneMonster{
		MobID:   1,
		InxName: "Slime",
		Name:    "Slime",
		CurHP:   10000,
		MaxHP:   10000,
	}
	zm.AddMonster(mob)

	if !h.handleGMCommand(gm, "&critical true") {
		t.Fatalf("&critical true should be handled (registered in AdminLvSet.shn)")
	}
	if !getGMForceCritical(gm.Char.ID) {
		t.Fatalf("expected ForceCritical=true")
	}

	// 5 golpes seguidos por skill deben ser TODOS críticos
	for i := 0; i < 5; i++ {
		res, _ := h.resolveSkillBlastOnEntity(gm, mob, nil, 0, 0)
		if !res.IsCrit {
			t.Fatalf("iteration %d: expected IsCrit=true with &critical true", i)
		}
	}

	if !h.handleGMCommand(gm, "&critical false") {
		t.Fatalf("&critical false should be handled")
	}
	if getGMForceCritical(gm.Char.ID) {
		t.Fatalf("expected ForceCritical=false after &critical false")
	}
}
