package zone

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// TestFreeBattle_SkillCastNoFalse0FD4_AndSameMapReviveAOI verifica las dos regresiones detectadas en PvP real en Fbattle03:
//  1. Castear una skill ofensiva con UsableDegree < 360 mirando hacia otro lado NO debe devolver 0x0FD4
//     (en Zone.exe @ 0x0057FEC0, 0x0FD4 es sp_AbstateCheck, no UsableDegree), y debe alinear player.Rotation hacia el objetivo.
//  2. Cuando un jugador muere y revive en el mismo mapa (REVIVESAME_CMD), el jugador en su AOI viejo debe recibir
//     PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E) antes de recibir PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD (0x1C06)
//     tras PROTO_NC_MAP_LOGINCOMPLETE_CMD (0x1803), evitando que el cadáver quede congelado con 0 HP en el cliente del asesino.
func TestFreeBattle_SkillCastNoFalse0FD4_AndSameMapReviveAOI(t *testing.T) {
	ds, h, repo, _ := loadFase13TestEnv(t)
	if h.fieldStore == nil {
		t.Skip("FieldStore no disponible")
	}

	fbField, ok := h.fieldStore.GetField("Fbattle03")
	if !ok || fbField == nil || len(fbField.Respawn.Spots) == 0 {
		t.Skip("Fbattle03 sin respawn spot en FieldList.json")
	}
	spawnX, spawnY := fbField.Respawn.Spots[0].X, fbField.Respawn.Spots[0].Y

	zMap := h.mapManager.GetOrCreateMap("Fbattle03")
	killer, connKiller := newTestClientAndPlayer(t, repo, ds, zMap, h, 9101, "KillerPvP", 30, spawnX+30, spawnY)
	victim, connVictim := newTestClientAndPlayer(t, repo, ds, zMap, h, 9102, "VictimPvP", 20, spawnX+60, spawnY)
	killer.RemoveAbState(0x123)
	victim.RemoveAbState(0x123)
	victim.MaxHP = 500
	victim.Char.CurHP = 500
	killer.Char.CurSP = 500
	killer.MaxSP = 500

	// 1. Killer está mirando en dirección opuesta (Oeste = 270° -> rot 135) pero castea una skill ofensiva con UsableDegree=90
	//    sobre Victim (que está al Este). NO debe devolver 0x0FD4.
	const meleeSkillID uint16 = 3992
	ds.SkillCatalog.ByID[meleeSkillID] = &SkillDef{
		ID:           meleeSkillID,
		InxName:      "TestPvPMeleeCone",
		DemandType:   DT_NONE,
		UsableDegree: 90,
		Range:        200,
		SP:           5,
		MinWC:        40,
		MaxWC:        50,
		SkillHitType: SHT_ALWAYHIT,
	}
	if killer.LearnedSkills == nil {
		killer.LearnedSkills = make(map[uint16]*database.CharacterSkill)
	}
	killer.LearnedSkills[meleeSkillID] = &database.CharacterSkill{}
	killer.Rotation = 135 // Mirando al Oeste (lejos de Victim)
	connKiller.clear()
	connVictim.clear()

	castPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SKILLBASH_OBJ_CAST_REQ)
	castPkt.WriteUint16(meleeSkillID)
	castPkt.WriteUint16(victim.MapObjectID)
	h.HandlePacket(killer.Client, protocol.NewPacket(castPkt.Data()))

	for _, pkt := range connKiller.findByOpcode(protocol.PROTO_NC_BAT_SKILLBASH_CAST_FAIL_ACK) {
		if len(pkt.Payload) >= 2 {
			code := binary.LittleEndian.Uint16(pkt.Payload[0:2])
			t.Fatalf("Skill ofensiva PvP rechazada inesperadamente con 0x%04X (no debe fallar con 0x0FD4 por Rotation)", code)
		}
	}
	if killer.Rotation != 45 {
		t.Fatalf("expected killer.Rotation aligned East (45 = 90° en Fiesta.bin), got %d", killer.Rotation)
	}

	// 2. Victim muere y pide revivir en el mismo mapa (Fbattle03).
	victim.Char.CurHP = 0
	victim.State = 3
	connKiller.clear()
	connVictim.clear()

	h.HandlePacket(victim.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_REVIVE_REQ).Data()))

	// Victim debe recibir REVIVESAME_CMD (0x104F)
	if n := len(connVictim.findByOpcode(protocol.PROTO_NC_CHAR_REVIVESAME_CMD)); n != 1 {
		t.Fatalf("victim: expected 1 PROTO_NC_CHAR_REVIVESAME_CMD, got %d", n)
	}

	// Killer (en el AOI viejo del cadáver) DEBE recibir PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E) con el handle de Victim
	foundDelete := false
	for _, pkt := range connKiller.findByOpcode(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD) {
		if len(pkt.Payload) >= 2 && binary.LittleEndian.Uint16(pkt.Payload[0:2]) == victim.MapObjectID {
			foundDelete = true
			break
		}
	}
	if !foundDelete {
		t.Fatalf("killer: expected PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E) for dead victim handle 0x%04X on same-map revive", victim.MapObjectID)
	}
	// Antes de LOGINCOMPLETE, killer NO debe haber recibido todavía un LOGINCHARACTER_CMD duplicado
	if n := len(connKiller.findByOpcode(protocol.PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD)); n != 0 {
		t.Fatalf("killer: unexpected PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD before victim LOGINCOMPLETE (got %d)", n)
	}

	// 3. Cliente de Victim recarga Fbattle03 y envía PROTO_NC_MAP_LOGINCOMPLETE_CMD (0x1803)
	connKiller.clear()
	h.HandlePacket(victim.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_MAP_LOGINCOMPLETE_CMD).Data()))

	// Ahora killer SÍ debe recibir PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD (0x1C06) con el personaje vivo
	foundRespawn := false
	for _, pkt := range connKiller.findByOpcode(protocol.PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD) {
		if len(pkt.Payload) >= 2 && binary.LittleEndian.Uint16(pkt.Payload[0:2]) == victim.MapObjectID {
			foundRespawn = true
			break
		}
	}
	if !foundRespawn {
		t.Fatalf("killer: expected PROTO_NC_BRIEFINFO_LOGINCHARACTER_CMD (0x1C06) for revived victim handle 0x%04X after LOGINCOMPLETE", victim.MapObjectID)
	}
	if victim.State != 1 || victim.Char.CurHP <= 0 {
		t.Fatalf("victim should be alive after same-map revive, got State=%d HP=%d", victim.State, victim.Char.CurHP)
	}
}
