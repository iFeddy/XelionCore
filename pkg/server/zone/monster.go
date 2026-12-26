package zone

import (
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/mobattack"
	"github.com/iFeddy/XelionCore/pkg/data/mobregen"
	"github.com/iFeddy/XelionCore/pkg/data/mobroam"
	"github.com/iFeddy/XelionCore/pkg/data/mobsetting"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// MobAIState define los estados oficiales de la máquina de comportamiento del monstruo.
type MobAIState int

const (
	MobAIIdle   MobAIState = iota // En reposo esperando estímulo o patrullaje
	MobAIRoam                     // Patrullaje siguiendo MobRoam o desplazamiento aleatorio
	MobAIChase                    // Persiguiendo al objetivo en tabla de aggro
	MobAIAttack                   // Ejecutando secuencia de ataque / skill
	MobAIReturn                   // Retornando (leash) al origen de respawn
	MobAIDead                     // Muerto esperando timer de respawn
)

// ZoneMonster representa un monstruo activo instanciado en un ZoneMap con todo su ciclo de vida, IA y combate.
type ZoneMonster struct {
	mu             sync.RWMutex
	Template       *MobTemplate // Referencia inmutable compartida (paridad ShineMob -> MOB_DATA*)
	Handle         uint16
	MobID          uint16
	Name           string // Nombre legible (MobInfo.Name)
	InxName        string // Índice oficial (MobInfo.InxName)
	Map            string
	X              int32
	Y              int32
	Direct         int16
	LayerMain      uint32 // Capa de aislamiento cMobRegen_XY_Layer / cMoveLayer
	Level          uint8
	CurHP          int
	MaxHP          int
	HPChangeOrder  uint16
	CurSP          int
	MaxSP          int
	AC             uint32
	MR             uint32
	MinWC          uint32
	MaxWC          uint32
	MinMA          uint32
	MaxMA          uint32
	TH             uint32
	MH             uint32
	TB             uint32
	Exp            uint32
	IsDead         bool
	RespawnTime    time.Time
	CorpseDeleteAt time.Time
	DeadDelayTime  int
	TargetHandle   uint16
	ActiveStates   map[uint16]*ActiveAbState

	// Origen de respawn y parámetros de MobRegen / MobInfoServer
	SpawnX           int32
	SpawnY           int32
	SpawnDirect      int16
	RegenGroupID     string
	RegenIntervalSec int
	RegenEntry       *mobregen.MobSpawnEntry // Parámetros de respawn dinámico (Zone.exe MobBreeder)
	SpawnedAt        time.Time               // Timestamp de spawn/respawn actual (mb_Routine [esi+0x4c])
	KillCount        int                     // Muertes acumuladas de este slot (para KillNum > 0)
	EXPRange         int
	WalkSpeed        uint16
	RunSpeed         uint16
	DetectRange      int
	FollowRange      int
	AttackRange      int
	AttackDelayMs    int
	AttackSpeed      uint16
	SwingTimeMs      int
	HitTimeMs        int
	EnemyDetectType  int // > 0 => agresivo (auto-detecta jugadores)
	ReturnToRegen    bool
	AllCanLoot       bool
	Visible           bool
	IsKillableByUser  bool
	IsKillableByMob   bool
	IsKillableByCheat bool
	IsPlayerSide      bool
	AbsoluteSize      int
	Str               uint16
	Dex               uint16
	Con               uint16
	Int               uint16
	Men               uint16
	KQKillPoint       uint16
	BroadAtDead       bool
	TurnSpeed         uint16
	WalkChase         uint16
	RoamingNumber     uint8
	AtkHPRcvDly       uint16
	AtkHPRcv          uint16
	ResetInterval     uint8
	CutInterval       uint16
	CutNonAT          uint32
	DmgByHealMin      uint16
	DmgByHealMax      uint16
	Rank              uint8
	GradeType        int
	MobType          int
	RaceType         int
	FamilyArea       int
	FamilyRescueArea int
	FamilyRescueCnt  int
	PeaceHPRecovDly  int
	PeaceHPRecov     int
	IsRoaming        bool
	RoamDistance     int
	RoamRestTimeMs   int

	// Estado de IA, patrullaje y combate
	AIState        MobAIState
	Route          *mobroam.Route
	RoamIndex      int
	RoamReverse    bool
	RoamWaitUntil  time.Time
	DestX          int32
	DestY          int32
	IsMoving       bool
	LastMoveTick   time.Time
	LastAttackAt   time.Time
	LastDamagedAt  time.Time
	LastPeaceHPAt      time.Time
	LastAtkHPAt        time.Time
	NextPeaceChatAt    time.Time // MobChat.json Peace [Rate0, Rate1] ms
	LastCycleTriggerAt time.Time // MobSettingEventCycle 1s tick
	AttackSeqIndex int
	LastSkillName  string
	MobAI          *mobattack.MobAI
	Triggers       []mobsetting.ActionTrigger
	FiredTriggers  map[int]bool
	Aggro          map[uint16]int // TargetHandle -> threat score
	DamageContrib  map[int]int    // CharNo -> total damage dealt
	PetAttackers   map[int]uint32 // CharNo -> petRegNum que golpeó al mob
	LastAttacker   uint16
	LastKillerChar int
	HelpCalled     bool
	Animation      string
	AnimationLevel uint8
	KQTeamType     uint8
	AIScriptFunc        string
	BehaviorFunc        string
	WeaponRateOverrides []uint16          // cMobWeaponRate (Zone.exe sm_scene_SetWeaponRate @ 0x0050E0C0)
	WeaponCooldowns     map[int]time.Time // Cooldown por índice de MobWeapon.shn (so_mob_SelectWeapon @ 0x004AB90C)
	CurWeaponIdx        int
	Resist              *MobResistEntry // MobResist.shn (Zone.exe ShineMob+0x250D)
	LifeExpireAt        time.Time       // MobLifeTime.shn (Zone.exe so_mob_SetLifeTime @ 0x0055E5B0)
	RegenAniUntil       time.Time       // MobRegenAni.shn (Zone.exe sm_DuringRegen @ 0x0055E760)
	RegenAniComplete    bool
}

// NewZoneMonster inicializa un monstruo con stats de combate compatibles con llamadas previas.
func NewZoneMonster(handle uint16, mobID uint16, name, mapID string, x, y int32, direct int16, level uint8, hp, sp int, ac, mr, minWC, maxWC, th, tb uint32, exp uint32) *ZoneMonster {
	if hp <= 0 {
		hp = 100
	}
	if maxWC <= 0 {
		maxWC = 10
	}
	return &ZoneMonster{
		Handle:           handle,
		MobID:            mobID,
		Name:             name,
		InxName:          name,
		Map:              mapID,
		X:                x,
		Y:                y,
		SpawnX:           x,
		SpawnY:           y,
		SpawnDirect:      direct,
		Direct:           direct,
		Level:            level,
		CurHP:            hp,
		MaxHP:            hp,
		CurSP:            sp,
		MaxSP:            sp,
		AC:               ac,
		MR:               mr,
		MinWC:            minWC,
		MaxWC:            maxWC,
		TH:               th,
		TB:               tb,
		Exp:              exp,
		WalkSpeed:        35,
		RunSpeed:         115,
		DetectRange:      264,
		FollowRange:      1500,
		AttackRange:      120,
		AttackDelayMs:    1300,
		EXPRange:         1500,
		RegenIntervalSec: 25,
		ReturnToRegen:    true,
		Visible:           true,
		IsKillableByUser:  true,
		IsKillableByMob:   true,
		IsKillableByCheat: true,
		RegenAniComplete:  true,
		AIState:           MobAIIdle,
	}
}

// CheckAbStateResist replica ShineMob::so_AbnormalState_Resist (Zone.exe @ 0x00416660) y su
// jump table en 0x004166F8 usando Abstate.SubDispelIndex (offset +0xF8) contra MobResist.shn (permille 0..1000),
// con fallback a las columnas legacy de MobInfoServer.shn (BloodingResi/StunResi/MoveSpeedResi/FearResi).
// Retorna true si el monstruo resiste el estado anormal.
func (m *ZoneMonster) CheckAbStateResist(subDispelIndex int) bool {
	if m == nil || subDispelIndex <= 0 {
		return false
	}
	var res uint16
	if m.Resist != nil {
		switch subDispelIndex {
		case 1:
			res = m.Resist.ResStun
		case 2:
			res = m.Resist.ResMoveSpeed
		case 3:
			res = m.Resist.ResFear
		case 4:
			res = m.Resist.ResDot
		case 7:
			res = m.Resist.ResReverse
		case 8:
			res = m.Resist.ResBinding
		case 9:
			res = m.Resist.ResMesmerize
		case 10:
			res = m.Resist.ResSeverBone
		case 11:
			res = m.Resist.ResKnockBack
		case 12:
			res = m.Resist.ResTBMinus
		default:
			return false
		}
	} else if m.Template != nil {
		switch subDispelIndex {
		case 1:
			res = m.Template.StunResi
		case 2:
			res = m.Template.MoveSpeedResi
		case 3:
			res = m.Template.FearResi
		case 4:
			res = m.Template.BloodingResi
		default:
			return false
		}
	}
	if res == 0 {
		return false
	}
	return rand.Intn(1000) < int(res)
}

// IsSameSpecies verifica si otro monstruo pertenece a la misma familia/especie según MobSpecies.shn
// (Zone.exe FamilyMobManagement).
func (m *ZoneMonster) IsSameSpecies(other *ZoneMonster) bool {
	if m == nil || other == nil {
		return false
	}
	if strings.EqualFold(m.InxName, other.InxName) {
		return true
	}
	if m.Template != nil && len(m.Template.SpeciesMembers) > 0 {
		otherInx := strings.ToLower(other.InxName)
		for _, member := range m.Template.SpeciesMembers {
			if member == otherInx {
				return true
			}
		}
	}
	return false
}

// EvalAbStateDropBonus replica BossFieldContent::MobAbstateCheckAtDead::macad_AbstateCheck
// (Zone.exe @ 0x005D3880): evalúa MobAbStateDropSetting.shn al morir el mob y retorna
// la cantidad de drops extra ganados (acotada por MaxCount).
func (m *ZoneMonster) EvalAbStateDropBonus(cat *MobCatalog) int {
	return m.EvalAbStateDropBonusWithSkillCatalog(cat, nil)
}

// EvalAbStateDropBonusWithSkillCatalog evalúa MobAbStateDropSetting.shn resolviendo tanto
// ABStateInx directos como GroupAbStateIDX de GroupAbState.shn.
func (m *ZoneMonster) EvalAbStateDropBonusWithSkillCatalog(cat *MobCatalog, skillCat *SkillCatalog) int {
	if m == nil || cat == nil {
		return 0
	}
	rules := cat.AbStateDropSettings[strings.ToLower(m.InxName)]
	if len(rules) == 0 {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.ActiveStates) == 0 {
		return 0
	}
	matchRule := func(r MobAbStateDropEntry) (bool, int) {
		for _, st := range m.ActiveStates {
			if st == nil {
				continue
			}
			if strings.EqualFold(st.Name, r.ABStateInx) {
				return true, st.Level
			}
		}
		if skillCat != nil && r.ABStateInx != "" {
			if ok, lvl := HasGroupAbState(m.ActiveStates, skillCat, r.ABStateInx); ok {
				return true, lvl
			}
		}
		return false, 0
	}

	dropType := rules[0].DropType
	maxCnt := int(rules[0].MaxCount)
	if dropType == 0 {
		matched := 0
		for _, r := range rules {
			if ok, _ := matchRule(r); ok {
				matched++
			}
		}
		if maxCnt > 0 && matched > maxCnt {
			matched = maxCnt
		}
		return matched
	}
	// DropType == 1: retornar fuerza/nivel del primer AbState coincidente (acotado por MaxCount)
	for _, r := range rules {
		if ok, lvl := matchRule(r); ok {
			if lvl <= 0 {
				lvl = 1
			}
			if maxCnt > 0 && lvl > maxCnt {
				lvl = maxCnt
			}
			return lvl
		}
	}
	return 0
}

// BodySize replica ShineMob::so_BodySize (Zone.exe @ 0x005566A0):
// retorna (MobInfo.AbsoluteSize * 50) / 1000.
func (m *ZoneMonster) BodySize() int {
	if m == nil {
		return 0
	}
	absSize := m.AbsoluteSize
	if absSize <= 0 && m.Template != nil {
		absSize = m.Template.Size
	}
	if absSize <= 0 {
		return 0
	}
	return (absSize * 50) / 1000
}

// GetUseWeaponRate replica ShineMob::sm_GetUseWeaponRate (Zone.exe @ 0x004AA060):
// retorna el override de cMobWeaponRate si existe para el índice, o MobWeapon.BlastRate.
func (m *ZoneMonster) GetUseWeaponRate(idx int) uint16 {
	if idx < 0 {
		return 0
	}
	if idx < len(m.WeaponRateOverrides) {
		return m.WeaponRateOverrides[idx]
	}
	if m.Template != nil && idx < len(m.Template.Weapons) {
		return m.Template.Weapons[idx].BlastRate
	}
	return 0
}

// SelectWeapon replica ShineMob::so_mob_SelectWeapon (Zone.exe @ 0x004AB8AA..0x004AB9A0):
// recorre MobDataBoxIndex.weapon[] en orden inverso (N-1 -> 0), verifica cooldown por arma
// y evalúa rand(1000) <= GetUseWeaponRate(i). Retorna (-1, nil) si ninguna arma aplica.
// Requiere que el caller mantenga m.mu.Lock() o se invoque sin contención.
func (m *ZoneMonster) SelectWeapon(now time.Time) (int, *MobWeaponEntry) {
	return m.SelectWeaponWithCatalog(now, nil)
}

// SelectWeaponWithCatalog extiende SelectWeapon validando además el coste de SP de la skill
// según Zone.exe ShineMob::so_mob_SelectWeapon (0x004AB8DF..0x004AB90A).
func (m *ZoneMonster) SelectWeaponWithCatalog(now time.Time, ds *DataStore) (int, *MobWeaponEntry) {
	if m == nil || m.Template == nil || len(m.Template.Weapons) == 0 {
		return -1, nil
	}
	for i := len(m.Template.Weapons) - 1; i >= 0; i-- {
		if m.WeaponCooldowns != nil {
			if cd, ok := m.WeaponCooldowns[i]; ok && now.Before(cd) {
				continue
			}
		}
		we := &m.Template.Weapons[i]
		if we.Skill != "" && ds != nil && ds.MobCatalog != nil {
			if sdef := ds.MobCatalog.SkillsByInx[strings.ToLower(we.Skill)]; sdef != nil && sdef.DemandSP > 0 && m.CurSP < int(sdef.DemandSP) {
				continue
			}
		}
		rate := int(m.GetUseWeaponRate(i))
		if rand.Intn(1000) <= rate {
			m.CurWeaponIdx = i
			return i, we
		}
	}
	m.CurWeaponIdx = -1
	return -1, nil
}

// GetHandle implementa GridEntity para ZoneMonster.
func (m *ZoneMonster) GetHandle() uint16 {
	return m.Handle
}

// GetPosition implementa GridEntity para ZoneMonster.
func (m *ZoneMonster) GetPosition() (int, int) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return int(m.X), int(m.Y)
}

// GetEntityType implementa GridEntity para ZoneMonster.
func (m *ZoneMonster) GetEntityType() GridEntityType {
	return GridEntityMob
}

// GetClient implementa GridEntity para ZoneMonster.
func (m *ZoneMonster) GetClient() *network.Client {
	return nil
}

// NextHPChangeOrder incrementa y devuelve el número de secuencia para paquetes de HP del monstruo.
// Nota: no bloquea m.mu porque los callers de combate/IA ya toman m.mu.Lock() al descontar HP.
func (m *ZoneMonster) NextHPChangeOrder() uint16 {
	m.HPChangeOrder++
	if m.HPChangeOrder == 0 {
		m.HPChangeOrder = 1
	}
	return m.HPChangeOrder
}

// AddAbState aplica un estado anormal al monstruo.
func (m *ZoneMonster) AddAbState(st *ActiveAbState) {
	if st == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ActiveStates == nil {
		m.ActiveStates = make(map[uint16]*ActiveAbState)
	}
	m.ActiveStates[st.ID] = st
}

// RemoveAbState remueve un estado anormal del monstruo.
func (m *ZoneMonster) RemoveAbState(id uint16) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.ActiveStates, id)
	if len(m.ActiveStates) == 0 {
		m.ActiveStates = nil
	}
}

// GetAbState obtiene un estado anormal por su ID.
func (m *ZoneMonster) GetAbState(id uint16) *ActiveAbState {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.ActiveStates[id]
}

// GetDirect devuelve la orientación actual del monstruo en grados (0..359).
func (m *ZoneMonster) GetDirect() int16 {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.Direct
}

// CanMove devuelve false si el monstruo tiene algún AbState de Stun o Root activo.
func (m *ZoneMonster) CanMove() bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.IsDead {
		return false
	}
	for _, st := range m.ActiveStates {
		if st != nil && (st.IsStun || st.IsRoot || st.IsFear || st.IsCaptivate || st.StopAni) {
			return false
		}
	}
	return true
}

// CanAttack devuelve false si el monstruo tiene algún AbState de Stun, Fear, Captivate o NoAttack activo.
func (m *ZoneMonster) CanAttack() bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.IsDead {
		return false
	}
	for _, st := range m.ActiveStates {
		if st != nil && (st.IsStun || st.IsNoAttack || st.IsFear || st.IsCaptivate) {
			return false
		}
	}
	return true
}

// AddAggro incrementa la amenaza hacia un objetivo y actualiza el TargetHandle principal.
func (m *ZoneMonster) AddAggro(targetHandle uint16, amount int) {
	if targetHandle == 0 || amount <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.IsDead {
		return
	}
	if m.Aggro == nil {
		m.Aggro = make(map[uint16]int)
	}
	m.Aggro[targetHandle] += amount
	m.LastAttacker = targetHandle
	m.RegenAniComplete = true
	if m.AIState == MobAIIdle || m.AIState == MobAIRoam || m.AIState == MobAIReturn {
		m.AIState = MobAIChase
	}
	m.reselectTopTargetLocked()
}

// RecordPetDamage registra que la mascota petRegNum del jugador charID participó en el combate contra este mob.
func (m *ZoneMonster) RecordPetDamage(charID int, petRegNum uint32) {
	if m == nil || charID <= 0 || petRegNum == 0 {
		return
	}
	m.mu.Lock()
	if m.PetAttackers == nil {
		m.PetAttackers = make(map[int]uint32)
	}
	m.PetAttackers[charID] = petRegNum
	m.mu.Unlock()
}

// HasPetDamage indica si la mascota petRegNum del jugador charID le pegó al mob.
func (m *ZoneMonster) HasPetDamage(charID int, petRegNum uint32) bool {
	if m == nil || charID <= 0 || petRegNum == 0 {
		return false
	}
	m.mu.RLock()
	reg, ok := m.PetAttackers[charID]
	m.mu.RUnlock()
	return ok && reg == petRegNum
}

// HasDamageFrom indica si charID ya le hizo daño a este mob.
func (m *ZoneMonster) HasDamageFrom(charID int) bool {
	if m == nil || charID <= 0 {
		return false
	}
	m.mu.RLock()
	d := m.DamageContrib[charID]
	m.mu.RUnlock()
	return d > 0
}

// RecordDamage registra el daño infligido por un personaje y añade threat proporcional.
func (m *ZoneMonster) RecordDamage(attackerHandle uint16, charNo int, dmg int) {
	if dmg < 1 {
		dmg = 1
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if charNo > 0 {
		if m.DamageContrib == nil {
			m.DamageContrib = make(map[int]int)
		}
		m.DamageContrib[charNo] += dmg
		m.LastKillerChar = charNo
	}
	if attackerHandle != 0 {
		if m.Aggro == nil {
			m.Aggro = make(map[uint16]int)
		}
		m.Aggro[attackerHandle] += dmg
		m.LastAttacker = attackerHandle
		m.LastDamagedAt = time.Now()
		m.RegenAniComplete = true
		if m.AIState == MobAIIdle || m.AIState == MobAIRoam || m.AIState == MobAIReturn {
			m.AIState = MobAIChase
		}
		m.reselectTopTargetLocked()
	}
}

func (m *ZoneMonster) reselectTopTargetLocked() {
	var bestH uint16
	bestScore := -1
	for h, score := range m.Aggro {
		if score > bestScore {
			bestScore = score
			bestH = h
		}
	}
	m.TargetHandle = bestH
}

// RemoveAggroTarget elimina un objetivo de la tabla de aggro y recalcula el objetivo principal.
func (m *ZoneMonster) RemoveAggroTarget(targetHandle uint16) uint16 {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.Aggro, targetHandle)
	if len(m.Aggro) == 0 {
		m.Aggro = nil
		m.TargetHandle = 0
		return 0
	}
	m.reselectTopTargetLocked()
	return m.TargetHandle
}

// ResetAggro limpia completamente la tabla de aggro del monstruo liberando su mapa al GC.
func (m *ZoneMonster) ResetAggro() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Aggro = nil
	m.TargetHandle = 0
}

// TopDamageChar retorna el CharNo que más daño aportó o el último atacante.
func (m *ZoneMonster) TopDamageChar() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	bestChar := m.LastKillerChar
	bestDmg := -1
	for cid, dmg := range m.DamageContrib {
		if dmg > bestDmg {
			bestDmg = dmg
			bestChar = cid
		}
	}
	return bestChar
}

// BriefInfoMaxBatch define el límite máximo oficial de entradas por paquete de lote BriefInfo en Zone.exe (0x1C = 28).
const BriefInfoMaxBatch = 28

// encodeCoordDir convierte el ángulo en grados (0..360 / negativo) al byte de dirección oficial (direct / 2, +180 si negativo),
// verificado en ShineMob::so_mob_Regenerate (Zone.exe VA 0x004B4279).
func encodeCoordDir(direct int16) byte {
	d := direct / 2
	if d < 0 {
		d += 180
	}
	return byte(d)
}

// WriteRegenMob serializa la estructura oficial PROTO_NC_BRIEFINFO_REGENMOB_CMD (149 bytes exactos en PDB).
// Alineado con Zone.exe ShineMob::so_mob_Regenerate (0x004B41B0): mode=0 (vivo/idle), dir=direct/2.
func (m *ZoneMonster) WriteRegenMob(pw *protocol.PacketWriter, regenAni byte) {
	m.mu.RLock()
	handle := m.Handle
	mobID := m.MobID
	x := m.X
	y := m.Y
	dir := m.Direct
	isDead := m.IsDead
	anim := m.Animation
	animLv := m.AnimationLevel
	kqTeam := m.KQTeamType
	var abBit [99]byte
	for stateID := range m.ActiveStates {
		byteIdx := int(stateID) / 8
		bitIdx := uint(stateID) % 8
		if byteIdx >= 0 && byteIdx < len(abBit) {
			abBit[byteIdx] |= 1 << bitIdx
		}
	}
	m.mu.RUnlock()

	var mode byte
	if isDead {
		mode = 3
	}

	pw.WriteUint16(handle)            // 0x00: handle (2B)
	pw.WriteByte(mode)                // 0x02: mode (1B, 0=vivo/idle en ShineMob::so_mob_Regenerate)
	pw.WriteUint16(mobID)             // 0x03: mobid (2B)
	pw.WriteInt32(x)                  // 0x05: coord.x (4B)
	pw.WriteInt32(y)                  // 0x09: coord.y (4B)
	pw.WriteByte(encodeCoordDir(dir)) // 0x0D: coord.dir (1B, direct/2)
	pw.WriteByte(0)                   // 0x0E: flagstate (1B, 0=mob abstatebit)
	pw.WriteBytes(abBit[:])           // 0x0F: ABNORMAL_STATE_BIT (99B)
	pw.WriteString(anim, 32)          // 0x72: sAnimation (32B)
	pw.WriteByte(animLv)              // 0x92: nAnimationLevel (1B)
	pw.WriteByte(kqTeam)              // 0x93: nKQTeamType (1B)
	pw.WriteByte(regenAni)            // 0x94: bRegenAni (1B)
}

// AttachRegenEntry vincula los parámetros oficiales de MobRegen (RegStandard, RegMin, RegMax, Deltas, DeltaSecs, KillNum)
// e inicializa el intervalo dinámico actual según Zone.exe MobRegenClass::MobBreeder::mb_Set @ 0x004B3110.
func (m *ZoneMonster) AttachRegenEntry(entry mobregen.MobSpawnEntry) {
	if m == nil {
		return
	}
	cp := entry
	m.mu.Lock()
	m.RegenEntry = &cp
	sec := cp.RegStandard
	if sec <= 0 && m.Template != nil {
		sec = m.Template.RegenIntervalSec
	}
	if sec <= 0 {
		sec = 25
	}
	if cp.RegMin > 0 && sec < cp.RegMin {
		sec = cp.RegMin
	}
	if cp.RegMax > 0 && cp.RegMax >= cp.RegMin && sec > cp.RegMax {
		sec = cp.RegMax
	}
	m.RegenIntervalSec = sec
	if m.SpawnedAt.IsZero() {
		m.SpawnedAt = time.Now()
	}
	m.mu.Unlock()
}

// computeDynamicRespawnSecLocked evalúa KillNum y el ajuste dinámico de respawn en Zone.exe
// (MobRegenClass::MobBreeder::mb_Routine @ 0x004B54FA - 0x004B5560).
// Debe invocarse con m.mu.Lock() adquirido.
func (m *ZoneMonster) computeDynamicRespawnSecLocked(now time.Time) int {
	m.KillCount++

	if m.RegenEntry != nil && m.RegenEntry.KillNum > 0 && m.KillCount >= m.RegenEntry.KillNum {
		m.RegenIntervalSec = -1
		return -1
	}
	if m.RegenIntervalSec < 0 {
		return -1
	}

	if m.RegenEntry != nil && len(m.RegenEntry.Deltas) >= 5 && len(m.RegenEntry.DeltaSecs) >= 4 {
		aliveSec := 0
		if !m.SpawnedAt.IsZero() {
			aliveSec = int(now.Sub(m.SpawnedAt).Seconds())
			if aliveSec < 0 {
				aliveSec = 0
			}
		}
		ds := m.RegenEntry.DeltaSecs
		dl := m.RegenEntry.Deltas
		delta := 0
		if aliveSec < ds[0] {
			delta = dl[0]
		} else if aliveSec < ds[1] {
			delta = dl[1]
		} else if aliveSec > ds[3] {
			delta = dl[4]
		} else if aliveSec > ds[2] {
			delta = dl[3]
		}
		next := m.RegenIntervalSec + delta
		if m.RegenEntry.RegMin > 0 && next < m.RegenEntry.RegMin {
			next = m.RegenEntry.RegMin
		}
		if m.RegenEntry.RegMax > 0 && m.RegenEntry.RegMax >= m.RegenEntry.RegMin && next > m.RegenEntry.RegMax {
			next = m.RegenEntry.RegMax
		}
		if next < 1 {
			next = 1
		}
		m.RegenIntervalSec = next
	}

	if m.RegenIntervalSec == 0 {
		m.RegenIntervalSec = 25
	}
	return m.RegenIntervalSec
}

// clampPrimaryStat replica Parameter::Container::c_MakeTotal (Zone.exe @ 0x004C9B65..0x004C9BAE):
// los 5 atributos primarios (Str, Con, Dex, Int, Men) se truncan a mínimo 1.
func clampPrimaryStat(v uint16) int {
	if v < 1 {
		return 1
	}
	return int(v)
}

// EffectiveAC replica RulesOfEngagement::roe_AC (Zone.exe @ 0x004FCBC0):
// ParameterContainer.InitFromMob (0x0043C550) carga MobInfoServer.Con (+0x54) en Base.Con (+0x04)
// y MobInfoServer.AC (+0x25) en Base.AC (+0x1C); roe_AC suma max(1, Total.Con) + Total.AC (0x004FD249).
func (m *ZoneMonster) EffectiveAC() int {
	if m == nil {
		return 1
	}
	v := int(m.AC) + clampPrimaryStat(m.Con)
	if v < 1 {
		return 1
	}
	return v
}

// EffectiveMR replica RulesOfEngagement::roe_MR (Zone.exe @ 0x004FD3B0):
// ParameterContainer.InitFromMob (0x0043C550) carga MobInfoServer.Men (+0x58) en Base.Men (+0x10)
// y MobInfoServer.MR (+0x29) en Base.MR (+0x30); roe_MR suma max(1, Total.Men) + Total.MR.
func (m *ZoneMonster) EffectiveMR() int {
	if m == nil {
		return 1
	}
	v := int(m.MR) + clampPrimaryStat(m.Men)
	if v < 1 {
		return 1
	}
	return v
}

// EffectiveTB replica RulesOfEngagement::roe_TB (Zone.exe @ 0x004FC950):
// suma max(1, Total.Dex) [MobInfoServer.Dex +0x52] + Total.TB [MobInfoServer.TB +0x27].
func (m *ZoneMonster) EffectiveTB() int {
	if m == nil {
		return 1
	}
	v := int(m.TB) + clampPrimaryStat(m.Dex)
	if v < 1 {
		return 1
	}
	return v
}

// EffectiveTH replica RulesOfEngagement::roe_TH (Zone.exe @ 0x004FC700) y NormalMA::roe_HitRate (0x00502321):
// suma max(1, Total.Dex) [MobInfoServer.Dex +0x52] + TH/MH del arma seleccionada en MobWeapon.shn.
func (m *ZoneMonster) EffectiveTH(weaponHit uint32) int {
	if m == nil {
		return 1
	}
	v := int(weaponHit) + clampPrimaryStat(m.Dex)
	if v < 1 {
		return 1
	}
	return v
}

// EffectiveWC replica RulesOfEngagement::roe_MinWC (0x004FDCD0) y roe_MaxWC (0x004FEA10):
// suma max(1, Total.Str) [MobInfoServer.Str +0x50] al rango físico del arma de MobWeapon.shn.
func (m *ZoneMonster) EffectiveWC(minWC, maxWC uint32) (int, int) {
	if m == nil {
		return 1, 1
	}
	str := clampPrimaryStat(m.Str)
	lo := int(minWC) + str
	hi := int(maxWC) + str
	if hi < lo {
		hi = lo
	}
	if lo < 1 {
		lo = 1
	}
	if hi < 1 {
		hi = 1
	}
	return lo, hi
}

// EffectiveMA replica RulesOfEngagement::roe_MinMA (0x004FD640) y roe_MaxMA (0x004FD910):
// suma max(1, Total.Int) [MobInfoServer.Int +0x56] al rango mágico del arma de MobWeapon.shn.
func (m *ZoneMonster) EffectiveMA(minMA, maxMA uint32) (int, int) {
	if m == nil {
		return 1, 1
	}
	intel := clampPrimaryStat(m.Int)
	lo := int(minMA) + intel
	hi := int(maxMA) + intel
	if hi < lo {
		hi = lo
	}
	if lo < 1 {
		lo = 1
	}
	if hi < 1 {
		hi = 1
	}
	return lo, hi
}
