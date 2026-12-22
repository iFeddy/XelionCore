package zone

import (
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/script/lua"
	glua "github.com/yuin/gopher-lua"
)

// resolveLuaScriptBaseDir localiza el directorio data/LuaScript relativo al workspace o CWD.
func (m *ZoneMap) resolveLuaScriptBaseDir() string {
	candidates := []string{
		"data/LuaScript",
		filepath.Join("..", "..", "..", "data", "LuaScript"),
	}
	for _, c := range candidates {
		if st, err := os.Stat(filepath.Join(c, "PetSystem", "PetBase.lua")); err == nil && !st.IsDir() {
			return c
		}
	}
	return "data/LuaScript"
}

// EnsurePetLuaEngine inicializa una máquina virtual Lua dedicada para data/LuaScript/PetSystem/PetBase.lua.
func (m *ZoneMap) EnsurePetLuaEngine() (*lua.Engine, error) {
	if m == nil {
		return nil, nil
	}
	m.mu.Lock()
	if m.petLuaEngine != nil {
		eng := m.petLuaEngine
		m.mu.Unlock()
		return eng, nil
	}
	if m.worldBridge == nil {
		m.worldBridge = &ZoneWorldBridge{zMap: m}
	}
	bridge := m.worldBridge
	m.mu.Unlock()

	baseDir := m.resolveLuaScriptBaseDir()
	eng, err := lua.NewEngine(lua.Config{
		BasePath: baseDir,
		Bridge:   bridge,
	})
	if err != nil {
		return nil, err
	}
	petBasePath := filepath.Join(baseDir, "PetSystem", "PetBase.lua")
	if err := eng.DoFile(petBasePath); err != nil {
		eng.Close()
		return nil, err
	}

	m.mu.Lock()
	if m.petLuaEngine == nil {
		m.petLuaEngine = eng
	} else {
		eng.Close()
		eng = m.petLuaEngine
	}
	m.mu.Unlock()
	return eng, nil
}

// TickPetAI ejecuta un paso de PetBase(nHandle, sMapIndex) para una mascota activa.
func (m *ZoneMap) TickPetAI(pet *ZonePet) {
	if m == nil || pet == nil {
		return
	}
	pet.mu.RLock()
	active := pet.AIActive && !pet.PendingNewName
	handle := pet.Handle
	pet.mu.RUnlock()
	if !active {
		return
	}

	eng, err := m.EnsurePetLuaEngine()
	if err != nil || eng == nil {
		if err != nil {
			log.Printf("[Zone][PetLua] failed to load PetBase.lua: %v", err)
		}
		return
	}

	rets, err := eng.CallFunction("PetBase", glua.LNumber(handle), glua.LString(m.MapID))
	if err != nil {
		log.Printf("[Zone][PetLua] PetBase(%d, %q) error: %v", handle, m.MapID, err)
		return
	}
	if len(rets) > 0 {
		if num, ok := rets[0].(glua.LNumber); ok && int(num) == 1 {
			// ReturnAI["END"] == 1
			pet.mu.Lock()
			pet.AIActive = false
			pet.mu.Unlock()
		}
	}
}

// ============================================================================
// Implementación de lua.LuaPetRuntimeBridge en ZoneWorldBridge
// ============================================================================

var _ lua.LuaPetRuntimeBridge = (*ZoneWorldBridge)(nil)

func (b *ZoneWorldBridge) GetRegistNumber(handle uint32) (uint32, bool) {
	if b.zMap == nil {
		return 0, false
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
		return uint32(p.Char.ID), true
	}
	if pet := b.zMap.GetPetByHandle(uint16(handle)); pet != nil {
		pet.mu.RLock()
		reg := pet.PetRegNum
		pet.mu.RUnlock()
		return reg, true
	}
	return 0, false
}

// GetObjectMode devuelve exactamente los 8 strings oficiales evaluados por PetBaseRoutineFunc.lua:
// "corpse", "linking", "logoutwait", "house", "booth", "riding", "fight", "normal".
func (b *ZoneWorldBridge) GetObjectMode(handle uint32) string {
	if b.zMap == nil {
		return ""
	}
	if p := b.zMap.GetPlayer(uint16(handle)); p != nil && p.Char != nil {
		if p.State == 3 || p.Char.CurHP <= 0 {
			return "corpse"
		}
		if p.PetLinkTransfer {
			return "linking"
		}
		if p.InsideMiniHouseOwner != 0 {
			return "house"
		}
		if p.ActiveBooth != nil || p.State == 5 {
			return "booth"
		}
		if p.State == 6 {
			return "riding"
		}
		if p.State == 2 {
			return "fight"
		}
		return "normal"
	}
	if pet := b.zMap.GetPetByHandle(uint16(handle)); pet != nil {
		return "normal"
	}
	return ""
}

func (b *ZoneWorldBridge) GetDirect(handle uint32) int {
	if b.zMap == nil {
		return 0
	}
	if pet := b.zMap.GetPetByHandle(uint16(handle)); pet != nil {
		pet.mu.RLock()
		d := int(pet.Dir) * 2
		pet.mu.RUnlock()
		return d
	}
	return 0
}

func (b *ZoneWorldBridge) SetObjectDirect(handle uint32, dir int) {
	if b.zMap == nil {
		return
	}
	if pet := b.zMap.GetPetByHandle(uint16(handle)); pet != nil {
		d := dir % 360
		if d < 0 {
			d += 360
		}
		dirByte := uint8((d / 2) % 180)
		pet.mu.Lock()
		changed := pet.IsMoving || pet.Dir != dirByte
		pet.Dir = dirByte
		x, y := pet.X, pet.Y
		pet.mu.Unlock()
		if changed {
			b.zMap.broadcastPetStop(pet.Handle, x, y, dirByte)
		}
	}
}

func (b *ZoneWorldBridge) SetObjectDirectToCoord(handle uint32, targetX, targetY float64) {
	if b.zMap == nil {
		return
	}
	if pet := b.zMap.GetPetByHandle(uint16(handle)); pet != nil {
		pet.mu.Lock()
		dx := targetX - float64(pet.X)
		dy := targetY - float64(pet.Y)
		deg := math.Atan2(dx, dy) * 180.0 / math.Pi
		if deg < 0 {
			deg += 360
		}
		dirByte := uint8((int(math.Round(deg)) / 2) % 180)
		changed := pet.IsMoving || pet.Dir != dirByte
		pet.Dir = dirByte
		x, y := pet.X, pet.Y
		pet.mu.Unlock()
		if changed {
			b.zMap.broadcastPetStop(pet.Handle, x, y, dirByte)
		}
	}
}

// NearObjectList devuelve handles cercanos al objeto `handle` dentro de radio `dist` filtrados por `objType`.
// ObjectType["Pet"] == 12 (verificado en data/LuaScript/PetSystem/PetCommon.lua y common.lua).
func (b *ZoneWorldBridge) NearObjectList(handle uint32, dist float64, objType int) []uint32 {
	if b.zMap == nil {
		return nil
	}
	ox, oy, _, ok := b.GetObjectCoord(handle)
	if !ok {
		return nil
	}
	distSq := dist * dist
	var out []uint32
	switch objType {
	case 12: // ObjectType.Pet
		for _, pet := range b.zMap.GetActivePets() {
			if pet == nil || uint32(pet.Handle) == handle {
				continue
			}
			px, py := pet.GetPosition()
			dx := float64(px) - ox
			dy := float64(py) - oy
			if dx*dx+dy*dy <= distSq {
				out = append(out, uint32(pet.Handle))
			}
		}
	case 2: // ObjectType.Player
		b.zMap.mu.RLock()
		for _, p := range b.zMap.players {
			if p == nil || p.Char == nil || uint32(p.MapObjectID) == handle {
				continue
			}
			dx := float64(p.Char.XPos) - ox
			dy := float64(p.Char.YPos) - oy
			if dx*dx+dy*dy <= distSq {
				out = append(out, uint32(p.MapObjectID))
			}
		}
		b.zMap.mu.RUnlock()
	}
	return out
}

func (b *ZoneWorldBridge) Follow(handle, targetHandle uint32, gap, stopDist float64) {
	if b.zMap == nil {
		return
	}
	pet := b.zMap.GetPetByHandle(uint16(handle))
	if pet == nil {
		return
	}
	pet.mu.Lock()
	pet.FollowTargetHandle = uint16(targetHandle)
	pet.FollowGap = int32(gap)
	pet.FollowStop = int32(stopDist)
	pet.mu.Unlock()
	b.zMap.StepPetMovement(pet, 0.1)
}

func (b *ZoneWorldBridge) RunToRate(handle uint32, x, y float64, speedRateMil int) {
	if b.zMap == nil {
		return
	}
	if pet := b.zMap.GetPetByHandle(uint16(handle)); pet != nil {
		b.zMap.StartPetMoveTo(pet, int32(x), int32(y), speedRateMil)
		return
	}
	b.MoveTo(handle, x, y, 115)
}

// ActByEventCode emite PROTO_NC_ACT_EVENT_CODE_ACTION_CMD (0x207C, 6B: uint16 nHandle, uint32 nActionEventCode).
func (b *ZoneWorldBridge) ActByEventCode(handle uint32, eventCode int) bool {
	if b.zMap == nil {
		return false
	}
	pet := b.zMap.GetPetByHandle(uint16(handle))
	if pet == nil {
		return false
	}
	px, py := pet.GetPosition()
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_EVENT_CODE_ACTION_CMD)
	pw.WriteUint16(uint16(handle))
	pw.WriteUint32(uint32(eventCode))
	if b.zMap.grid != nil {
		b.zMap.grid.BroadcastAOI(pw, px, py, 0)
	} else {
		b.zMap.Broadcast(pw, 0)
	}
	return true
}

// ObjectSoundFile emite PROTO_NC_ACT_OBJECT_SOUND_CMD (0x207A, 34B: uint16 nHandle, char[32] sSoundFileName).
func (b *ZoneWorldBridge) ObjectSoundFile(handle uint32, soundFile string) {
	if b.zMap == nil || soundFile == "" || soundFile == "-" {
		return
	}
	x, y, _, ok := b.GetObjectCoord(handle)
	if !ok {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_OBJECT_SOUND_CMD)
	pw.WriteUint16(uint16(handle))
	pw.WriteString(soundFile, 32)
	if b.zMap.grid != nil {
		b.zMap.grid.BroadcastAOI(pw, int(x), int(y), 0)
	} else {
		b.zMap.Broadcast(pw, 0)
	}
}

func (b *ZoneWorldBridge) AIScriptDetach(handle uint32) {
	if b.zMap == nil {
		return
	}
	if pet := b.zMap.GetPetByHandle(uint16(handle)); pet != nil {
		pet.mu.Lock()
		pet.AIActive = false
		pet.mu.Unlock()
	}
}

// PetChangeMindByCondition aplica PupFactorCondition.shn para la condición nombrada por PetBaseIdleActionFunc.lua.
func (b *ZoneWorldBridge) PetChangeMindByCondition(petHandle uint32, condName string) {
	if b.zMap == nil {
		return
	}
	pet := b.zMap.GetPetByHandle(uint16(petHandle))
	if pet == nil {
		return
	}
	condID, ok := PupFactorCondNameToID[strings.ToLower(strings.TrimSpace(condName))]
	if !ok {
		return
	}
	b.zMap.ApplyPetFactorCondition(pet, condID)
}

// PetUnsummonByMaster desinvoca la mascota perteneciente a masterHandle (PetBaseRoutineFunc.lua:380).
func (b *ZoneWorldBridge) PetUnsummonByMaster(masterHandle uint32) bool {
	if b.zMap == nil || b.zMap.handler == nil {
		return false
	}
	if p := b.zMap.GetPlayer(uint16(masterHandle)); p != nil && p.Pet != nil {
		return b.zMap.handler.UnsummonPlayerPet(p, false)
	}
	// Fallback si algún script legacy pasó petHandle en lugar de masterHandle
	if pet := b.zMap.GetPetByHandle(uint16(masterHandle)); pet != nil {
		if p := b.zMap.GetPlayer(pet.MasterHandle); p != nil {
			return b.zMap.handler.UnsummonPlayerPet(p, false)
		}
	}
	return false
}

// ApplyPetFactorCondition aplica una condición PupFactorConditionType (1..16) sobre una ZonePet.
func (m *ZoneMap) ApplyPetFactorCondition(pet *ZonePet, condType uint32) {
	if m == nil || pet == nil || m.dataStore == nil || m.dataStore.PupCatalog == nil {
		return
	}
	pet.mu.Lock()
	pet.Mind, pet.Stress, pet.MindFrac, pet.StressFrac = m.dataStore.PupCatalog.ApplyFactorCondition(
		pet.Mind, pet.Stress, pet.MindFrac, pet.StressFrac, condType,
	)
	pet.mu.Unlock()
}

// broadcastPetStop emite PROTO_NC_ACT_SOMEONESTOP_CMD (0x2012, 10B exactos: handle + X + Y) al AOI de la mascota.
func (m *ZoneMap) broadcastPetStop(petHandle uint16, x, y int32, _ uint8) {
	if m == nil || petHandle == 0 {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONESTOP_CMD)
	pw.WriteUint16(petHandle)
	pw.WriteInt32(x)
	pw.WriteInt32(y)
	if m.grid != nil {
		m.grid.BroadcastAOI(pw, int(x), int(y), 0)
	} else {
		m.Broadcast(pw, 0)
	}
}

// StartPetMoveTo inicia el desplazamiento de una ZonePet hacia (tx, ty) con factor speedRateMil (/1000).
// Emite PROTO_NC_ACT_SOMEONEMOVERUN_CMD (0x2019) o SOMEONEMOVEWALK_CMD (0x2017) al AOI.
func (m *ZoneMap) StartPetMoveTo(pet *ZonePet, tx, ty int32, speedRateMil int) {
	if m == nil || pet == nil {
		return
	}
	baseSpeed := uint16(130)
	if m.dataStore != nil && m.dataStore.PupCatalog != nil {
		if def := m.dataStore.PupCatalog.MainByID[pet.PupID]; def != nil && def.PupSpeed > 0 {
			baseSpeed = def.PupSpeed
		}
	}
	if speedRateMil <= 0 {
		speedRateMil = 1000
	}
	effSpeed := uint16((int(baseSpeed) * speedRateMil) / 1000)
	// La velocidad base a pie viene 100% de PupMain.shn (PupSpeed); solo escala si el dueño va en montura más rápida.
	if master := m.GetPlayer(pet.MasterHandle); master != nil && master.MoverHandle > 0 {
		ownerSpeed := master.GetMoveSpeed(false)
		if ownerSpeed > baseSpeed {
			effSpeed = ownerSpeed - 10
		}
	}
	if effSpeed < 20 {
		effSpeed = 20
	}
	isRun := speedRateMil >= 700

	pet.mu.Lock()
	fromX, fromY := pet.X, pet.Y
	dx := float64(tx - fromX)
	dy := float64(ty - fromY)
	if dx*dx+dy*dy < 4 {
		pet.IsMoving = false
		pet.mu.Unlock()
		return
	}
	deg := math.Atan2(dx, dy) * 180.0 / math.Pi
	if deg < 0 {
		deg += 360
	}
	pet.Dir = uint8((int(math.Round(deg)) / 2) % 180)
	pet.TargetX = tx
	pet.TargetY = ty
	pet.MoveSpeed = effSpeed
	pet.IsRunning = isRun
	pet.IsMoving = true
	pet.mu.Unlock()

	op := protocol.PROTO_NC_ACT_SOMEONEMOVEWALK_CMD
	if isRun {
		op = protocol.PROTO_NC_ACT_SOMEONEMOVERUN_CMD
	}
	pw := protocol.NewPacketWriter(op)
	pw.WriteUint16(pet.Handle)
	pw.WriteInt32(fromX)
	pw.WriteInt32(fromY)
	pw.WriteInt32(tx)
	pw.WriteInt32(ty)
	pw.WriteUint16(effSpeed)
	pw.WriteUint16(0) // moveAttr
	if m.grid != nil {
		m.grid.BroadcastAOI(pw, int(fromX), int(fromY), 0)
	} else {
		m.Broadcast(pw, 0)
	}
}

// StepPetMovement interpola la posición de la mascota en cada tick del GameLoop (dtSeconds)
// y actualiza la grilla AOI; emite SOMEONESTOP_CMD al llegar al destino.
func (m *ZoneMap) StepPetMovement(pet *ZonePet, dtSeconds float64) {
	if m == nil || pet == nil || dtSeconds <= 0 {
		return
	}

	pet.mu.RLock()
	followHnd := pet.FollowTargetHandle
	followGap := pet.FollowGap
	followStop := pet.FollowStop
	isMoving := pet.IsMoving
	combatTarget := pet.CombatTargetHandle
	masterHnd := pet.MasterHandle
	pendingName := pet.PendingNewName
	pet.mu.RUnlock()

	// Si no está en combate ni esperando nombre, asegurar seguimiento automático al dueño.
	if !pendingName && followHnd == 0 && combatTarget == 0 && masterHnd != 0 {
		pet.mu.Lock()
		pet.FollowTargetHandle = masterHnd
		pet.FollowGap = 130
		pet.FollowStop = 0
		pet.mu.Unlock()
		followHnd = masterHnd
		followGap = 130
		followStop = 0
	}
	if followHnd != 0 && followGap < 120 {
		followGap = 120
	}

	// Recalcular seguimiento si tiene FollowTargetHandle activo
	if followHnd != 0 {
		if ent := m.GetEntity(followHnd); ent != nil {
			tx, ty := ent.GetPosition()
			px, py := pet.GetPosition()
			dx := float64(tx - px)
			dy := float64(ty - py)
			dist := math.Hypot(dx, dy)
			if dist > 800 {
				pet.mu.Lock()
				pet.X = int32(tx + 70)
				pet.Y = int32(ty + 70)
				pet.TargetX = pet.X
				pet.TargetY = pet.Y
				pet.IsMoving = false
				nx, ny := pet.X, pet.Y
				pet.mu.Unlock()
				if m.grid != nil {
					m.grid.UpdateEntityPosition(pet, int(nx), int(ny))
				}
				pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEMOVERUN_CMD)
				pw.WriteUint16(pet.Handle)
				pw.WriteInt32(int32(px))
				pw.WriteInt32(int32(py))
				pw.WriteInt32(nx)
				pw.WriteInt32(ny)
				pw.WriteUint16(200)
				pw.WriteUint16(0)
				if m.grid != nil {
					m.grid.BroadcastAOI(pw, int(nx), int(ny), 0)
				} else {
					m.Broadcast(pw, 0)
				}
				isMoving = false
			} else if followStop > 0 && dist > float64(followStop) {
				pet.mu.Lock()
				pet.FollowTargetHandle = 0
				pet.mu.Unlock()
			} else if dist > float64(followGap) && dist > 1 {
				ratio := (dist - float64(followGap)) / dist
				goalX := int32(float64(px) + dx*ratio)
				goalY := int32(float64(py) + dy*ratio)
				pet.mu.RLock()
				curTargetX, curTargetY := pet.TargetX, pet.TargetY
				pet.mu.RUnlock()
				if !isMoving || math.Hypot(float64(goalX-curTargetX), float64(goalY-curTargetY)) > 45 {
					m.StartPetMoveTo(pet, goalX, goalY, 1000)
					isMoving = true
				}
			}
		} else {
			pet.mu.Lock()
			pet.FollowTargetHandle = 0
			pet.mu.Unlock()
		}
	}

	if !isMoving {
		return
	}

	pet.mu.Lock()
	dx := float64(pet.TargetX - pet.X)
	dy := float64(pet.TargetY - pet.Y)
	dist := math.Hypot(dx, dy)
	step := float64(pet.MoveSpeed) * dtSeconds
	arrived := false
	if dist <= step || dist < 1 {
		pet.X = pet.TargetX
		pet.Y = pet.TargetY
		pet.IsMoving = false
		arrived = true
	} else {
		pet.X += int32(math.Round((dx / dist) * step))
		pet.Y += int32(math.Round((dy / dist) * step))
	}
	nx, ny, dir := pet.X, pet.Y, pet.Dir
	pet.mu.Unlock()

	if m.grid != nil {
		m.grid.UpdateEntityPosition(pet, int(nx), int(ny))
	}
	if arrived {
		m.broadcastPetStop(pet.Handle, nx, ny, dir)
	}
}

// Unused import guard for time if needed in future ticks.
var _ = time.Second
