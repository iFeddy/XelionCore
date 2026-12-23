package zone

import (
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestProtocolParity_NCActTypedefAliases(t *testing.T) {
	if sz := (&protocol.PROTO_NC_ACT_RUN_REQ_DATA{}).FixedWireSize(); sz != 16 {
		t.Fatalf("PROTO_NC_ACT_RUN_REQ_DATA FixedWireSize = %d, want 16", sz)
	}
	if sz := (&protocol.PROTO_NC_ACT_SOMEONERUN_CMD_DATA{}).FixedWireSize(); sz != 18 {
		t.Fatalf("PROTO_NC_ACT_SOMEONERUN_CMD_DATA FixedWireSize = %d, want 18", sz)
	}
	if sz := (&protocol.PROTO_NC_ACT_MOVERUN_CMD_DATA{}).FixedWireSize(); sz != 16 {
		t.Fatalf("PROTO_NC_ACT_MOVERUN_CMD_DATA FixedWireSize = %d, want 16", sz)
	}
	if sz := (&protocol.PROTO_NC_ACT_SOMEONEMOVERUN_CMD_DATA{}).FixedWireSize(); sz != 22 {
		t.Fatalf("PROTO_NC_ACT_SOMEONEMOVERUN_CMD_DATA FixedWireSize = %d, want 22", sz)
	}
	if sz := (&protocol.PROTO_NC_ACT_REINFORCE_WALK_CMD_DATA{}).FixedWireSize(); sz != 8 {
		t.Fatalf("PROTO_NC_ACT_REINFORCE_WALK_CMD_DATA FixedWireSize = %d, want 8", sz)
	}
}

func TestMovementParity_ClickToMoveMidSegmentReclickAndStop(t *testing.T) {
	zMap := NewZoneMap(1, "Rou", "Roumen")
	p := &ZonePlayer{
		MapObjectID: 100,
		State:       1,
		WalkSpeed:   45,
		RunSpeed:    150,
		Char: &database.Character{
			ID:   100,
			Name: "ClickTester",
			XPos: 1000,
			YPos: 1000,
		},
	}
	zMap.AddPlayer(p)

	// 1. Click-to-move de (1000, 1000) -> (1600, 1000): NO debe teletransportar XPos a 1600 al instante.
	zMap.MovePlayerCmd(p, 1000, 1000, 1600, 1000, false)
	if !p.IsMoving {
		t.Fatalf("expected p.IsMoving = true after MovePlayerCmd")
	}
	if p.Char.XPos != 1000 || p.Char.YPos != 1000 {
		t.Fatalf("expected immediate XPos/YPos to stay at start (1000,1000), got (%d,%d)", p.Char.XPos, p.Char.YPos)
	}

	// 2. Simular 1 segundo de interpolación a 150 u/s -> debe estar en (1150, 1000).
	p.MoveUpdatedAt = time.Now().Add(-1 * time.Second)
	moved, nx, ny := p.AdvanceMovement(time.Now())
	if !moved || nx < 1145 || nx > 1155 || ny != 1000 {
		t.Fatalf("expected interpolated position ~(1150,1000), got (%d,%d) moved=%v", nx, ny, moved)
	}

	// 3. Re-click a mitad de camino hacia el norte (1150, 1500): debe ser aceptado sin MOVEFAIL.
	zMap.MovePlayerCmd(p, nx, ny, nx, 1500, false)
	if !p.IsMoving {
		t.Fatalf("expected re-click mid-segment to be accepted and keep p.IsMoving=true")
	}
	if int(p.MoveDestY) != 1500 {
		t.Fatalf("expected MoveDestY=1500, got %.1f", p.MoveDestY)
	}

	// 4. StopPlayer en la posición actual -> frena limpiamente.
	zMap.StopPlayer(p, nx, ny)
	if p.IsMoving {
		t.Fatalf("expected p.IsMoving=false after StopPlayer")
	}
	if p.Char.XPos != nx || p.Char.YPos != ny {
		t.Fatalf("expected StopPlayer pos (%d,%d), got (%d,%d)", nx, ny, p.Char.XPos, p.Char.YPos)
	}
}

func TestMovementParity_RejectsStunDeadTentAndAppliesAbSpeedRate(t *testing.T) {
	zMap := NewZoneMap(1, "Rou", "Roumen")
	p := &ZonePlayer{
		MapObjectID:  101,
		State:        1,
		WalkSpeed:    40,
		RunSpeed:     120,
		ActiveStates: make(map[uint16]*ActiveAbState),
		Char: &database.Character{
			ID:   101,
			Name: "StateTester",
			XPos: 1000,
			YPos: 1000,
		},
	}
	zMap.AddPlayer(p)

	// Muerto
	p.State = 3
	if zMap.validatePlayerMove(p, 1000, 1000, 1050, 1000) {
		t.Fatalf("expected dead player move to be rejected")
	}
	// Tienda
	p.State = 4
	if zMap.validatePlayerMove(p, 1000, 1000, 1050, 1000) {
		t.Fatalf("expected tent player move to be rejected")
	}
	// Stun
	p.State = 1
	p.ActiveStates[1] = &ActiveAbState{ID: 1, IsStun: true}
	if zMap.validatePlayerMove(p, 1000, 1000, 1050, 1000) {
		t.Fatalf("expected stunned player move to be rejected")
	}
	delete(p.ActiveStates, 1)

	// SpeedDownRate (-25%) y SpeedRate (+20%)
	p.ActiveStates[2] = &ActiveAbState{ID: 2, SpeedDownRate: 250}
	p.RecalculateAbStateStats()
	if got := p.GetMoveSpeed(false); got != 90 {
		t.Fatalf("expected RunSpeed with -25%% slow = 90, got %d", got)
	}
	p.ActiveStates[3] = &ActiveAbState{ID: 3, SpeedRate: 200}
	p.RecalculateAbStateStats()
	// Net rate = -50/1000 => 120 - 6 = 114
	if got := p.GetMoveSpeed(false); got != 114 {
		t.Fatalf("expected RunSpeed with net -5%% = 114, got %d", got)
	}
}

func TestMobParity_RoamInterruptedAndFacesAttackerOnDamage(t *testing.T) {
	zMap := NewZoneMap(1, "Rou", "Roumen")
	attacker := &ZonePlayer{
		MapObjectID: 200,
		State:       1,
		Char: &database.Character{
			ID:    200,
			Name:  "Hero",
			CurHP: 500,
			XPos:  1040,
			YPos:  1000,
		},
	}
	zMap.AddPlayer(attacker)

	mob := &ZoneMonster{
		Handle:           30001,
		MobID:            1,
		Name:             "Slime",
		X:                1000,
		Y:                1000,
		SpawnX:           1000,
		SpawnY:           1000,
		Direct:           0, // Mirando al Norte (+Y)
		CurHP:            200,
		MaxHP:            200,
		WalkSpeed:        50,
		RunSpeed:         100,
		AIState:          MobAIRoam,
		IsMoving:         true,
		RegenAniComplete: false,
	}
	zMap.AddMonster(mob)

	restHP, isDead := zMap.ApplyDamageToMonster(mob, attacker, 25)
	if isDead || restHP != 175 {
		t.Fatalf("unexpected damage result: restHP=%d isDead=%v", restHP, isDead)
	}
	if mob.AIState != MobAIChase {
		t.Fatalf("expected mob AIState=MobAIChase after damage, got %v", mob.AIState)
	}
	if mob.IsMoving {
		t.Fatalf("expected mob.IsMoving=false (roam interrupted) after taking damage")
	}
	if !mob.RegenAniComplete {
		t.Fatalf("expected mob.RegenAniComplete=true when attacked during spawn anim")
	}
	// Attacker está al Este (+X = +40, +Y = 0) => atan2(40, 0) = 90°
	if mob.GetDirect() != 90 {
		t.Fatalf("expected mob.Direct=90 facing attacker, got %d", mob.GetDirect())
	}
}

func TestMobParity_ReturnStateTransitionsToChaseOnDamage(t *testing.T) {
	mob := &ZoneMonster{
		Handle:   30002,
		CurHP:    100,
		MaxHP:    100,
		AIState:  MobAIReturn,
		IsMoving: true,
	}
	mob.RecordDamage(200, 1, 15)
	if mob.AIState != MobAIChase {
		t.Fatalf("expected RecordDamage to transition MobAIReturn -> MobAIChase, got %v", mob.AIState)
	}
	if mob.TargetHandle != 200 {
		t.Fatalf("expected TargetHandle=200, got %d", mob.TargetHandle)
	}
}

func TestMobParity_CanMoveAndCanAttackRespectStunRoot(t *testing.T) {
	mob := &ZoneMonster{
		Handle:       30003,
		CurHP:        100,
		MaxHP:        100,
		ActiveStates: map[uint16]*ActiveAbState{10: {ID: 10, IsRoot: true}},
	}
	if mob.CanMove() {
		t.Fatalf("expected rooted mob CanMove()=false")
	}
	if !mob.CanAttack() {
		t.Fatalf("expected rooted mob CanAttack()=true")
	}
	mob.ActiveStates[11] = &ActiveAbState{ID: 11, IsStun: true}
	if mob.CanMove() || mob.CanAttack() {
		t.Fatalf("expected stunned mob CanMove()=false and CanAttack()=false")
	}
}
