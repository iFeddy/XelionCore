package zone

import (
	"math"
	"sync"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// MapGameLoop gobierna los ciclos determinísticos del mapa (100ms, 1s, 30s) según la arquitectura oficial.
type MapGameLoop struct {
	zMap     *ZoneMap
	stopChan chan struct{}
	wg       sync.WaitGroup
	running  bool
	mu       sync.Mutex
}

// NewMapGameLoop instancia un bucle de juego para el mapa indicado.
func NewMapGameLoop(zMap *ZoneMap) *MapGameLoop {
	return &MapGameLoop{
		zMap:     zMap,
		stopChan: make(chan struct{}),
	}
}

// Step1s ejecuta un ciclo de 1 segundo (DoT/HoT, expiración de AbState y regeneración pasiva).
func (gl *MapGameLoop) Step1s() {
	gl.tick1s()
}

// Step30s ejecuta un ciclo de 30 segundos (expiración de drops, pets y CHARSAVE cada 60s).
func (gl *MapGameLoop) Step30s() {
	gl.tick30s()
}

// Start inicia las rutinas periódicas de simulación del mapa.
func (gl *MapGameLoop) Start() {
	gl.mu.Lock()
	if gl.running {
		gl.mu.Unlock()
		return
	}
	gl.running = true
	gl.mu.Unlock()

	gl.wg.Add(1)
	go gl.run()
}

// Stop finaliza limpiamente el bucle de juego del mapa.
func (gl *MapGameLoop) Stop() {
	gl.mu.Lock()
	if !gl.running {
		gl.mu.Unlock()
		return
	}
	gl.running = false
	close(gl.stopChan)
	gl.mu.Unlock()

	gl.wg.Wait()
}

func (gl *MapGameLoop) run() {
	defer gl.wg.Done()

	tick100ms := time.NewTicker(100 * time.Millisecond)
	defer tick100ms.Stop()

	tick1s := time.NewTicker(1 * time.Second)
	defer tick1s.Stop()

	tick30s := time.NewTicker(30 * time.Second)
	defer tick30s.Stop()

	for {
		select {
		case <-gl.stopChan:
			return
		case <-tick100ms.C:
			gl.tick100ms()
		case <-tick1s.C:
			gl.tick1s()
		case <-tick30s.C:
			gl.tick30s()
		}
	}
}

// tick100ms ejecuta la lógica de alta frecuencia (cadencia de auto-ataque y habilidades).
func (gl *MapGameLoop) tick100ms() {
	gl.zMap.mu.RLock()
	players := make([]*ZonePlayer, 0, len(gl.zMap.players))
	for _, p := range gl.zMap.players {
		players = append(players, p)
	}
	gl.zMap.mu.RUnlock()

	now := time.Now()
	gl.zMap.TickMonsters100ms(now)

	for _, p := range players {
		if moved, _, _ := p.AdvanceMovement(now); moved {
			gl.zMap.SyncPlayerPositionAOI(p)
		}
		if p.PendingCast != nil && !now.Before(p.PendingCast.ExecuteAt) && gl.zMap.handler != nil {
			gl.zMap.handler.FinishPendingSkillCast(p, now)
		}
		if p.Pet != nil && gl.zMap.handler != nil {
			gl.zMap.handler.TickPetCombat(p, now)
			gl.zMap.handler.TickActivePetWithDT(p, 0.1)
		}
		if p.IsAutoAttacking && p.TargetHandle != 0 && p.CanAttack() {
			if now.Sub(p.LastAttackTime) >= 1000*time.Millisecond {
				gl.executeAutoAttack(p, now)
			}
		}
	}
}

func (gl *MapGameLoop) executeAutoAttack(player *ZonePlayer, now time.Time) {
	if player == nil || gl.zMap == nil || player.TargetHandle == 0 || !player.IsAutoAttacking || !player.CanAttack() {
		return
	}

	targetEntity := gl.zMap.GetEntity(player.TargetHandle)
	if targetEntity == nil {
		player.IsAutoAttacking = false
		player.TargetHandle = 0
		return
	}

	px, py := player.GetPosition()
	tx, ty := targetEntity.GetPosition()
	dist := math.Hypot(float64(px-tx), float64(py-ty))
	if dist > 250.0 {
		return
	}

	if gl.zMap.blockInfo != nil && gl.zMap.blockInfo.IsWorldAttackBlocked(float64(px), float64(py), float64(tx), float64(ty)) {
		return
	}

	player.LastAttackTime = now

	// 1. Notificar inicio de animación
	swingStart := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SWING_START_CMD)
	swingStart.WriteUint16(player.MapObjectID)
	swingStart.WriteUint16(player.TargetHandle)
	swingStart.WriteUint8(1)
	swingStart.WriteUint16(1000)
	swingStart.WriteUint8(1)
	swingStart.WriteUint8(1)
	gl.zMap.Broadcast(swingStart, 0)

	// 2. Verificar hit/miss — Zone.exe roe_TH (0x004FC700) y roe_TB (0x004FC950)
	targetTB := 10
	targetAC := 5
	switch e := targetEntity.(type) {
	case *ZoneMonster:
		targetTB = e.EffectiveTB()
		targetAC = e.EffectiveAC()
	case *ZonePlayer:
		targetTB = int(e.EffectiveTB())
		targetAC = int(e.EffectiveAC())
	}
	staticDmg := 0
	forceCrit := false
	if player.Char != nil {
		staticDmg = getGMStaticDamage(player.Char.ID)
		forceCrit = getGMForceCritical(player.Char.ID)
	}

	attackerTH := int(player.EffectiveTH()) + 30
	hit := staticDmg > 0 || forceCrit || CheckHit(attackerTH, targetTB)
	if !hit {
		var curHP uint32
		switch e := targetEntity.(type) {
		case *ZoneMonster:
			curHP = uint32(e.CurHP)
			e.AddAggro(player.MapObjectID, 1)
			gl.zMap.stopMonsterMovement(e)
			gl.zMap.faceMonsterToward(e, int32(px), int32(py), true)
		case *ZonePlayer:
			if e.Char != nil {
				curHP = uint32(e.Char.CurHP)
			}
		}
		emitSwingDamage(gl.zMap, player, targetEntity, player.MapObjectID, player.TargetHandle, 0, curHP, false, true, false, 1)
		return
	}

	isCrit := forceCrit
	var dmg int
	if staticDmg > 0 {
		dmg = staticDmg
	} else {
		if !isCrit {
			isCrit = CheckCrit(15, 5)
		}
		var targetFacing int16
		switch e := targetEntity.(type) {
		case *ZoneMonster:
			targetFacing = e.GetDirect()
		case *ZonePlayer:
			targetFacing = int16(e.Rotation) * 2
		}
		angle := CalculateAngleDeg(float64(px), float64(py), float64(tx), float64(ty), targetFacing)
		attackerAtk := int(player.EffectiveMaxWC()) + 15
		dmg = CalculatePhysicalDamage(attackerAtk, targetAC, angle, true, 0, 1000, isCrit, nil)
	}

	var restHP uint32
	var isDead bool

	switch e := targetEntity.(type) {
	case *ZoneMonster:
		restHP, isDead = gl.zMap.ApplyDamageToMonster(e, player, dmg)
	case *ZonePlayer:
		if e.IsGMImmortal {
			dmg = 0
			isCrit = false
		}
		if dmg > 0 {
			if e.Char.CurHP <= dmg {
				e.Char.CurHP = 0
				e.State = 3
				isDead = true
			} else {
				e.Char.CurHP -= dmg
			}
		}
		restHP = uint32(e.Char.CurHP)
		if e.Client != nil {
			hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
			hpCmd.WriteUint32(restHP)
			hpCmd.WriteUint16(e.NextHPChangeOrder())
			_ = e.Client.SendPacket(hpCmd)
		}
	}

	wireDmg := uint16(dmg)
	if dmg > 0xFFFF {
		wireDmg = 0xFFFF
	}
	emitSwingDamage(gl.zMap, player, targetEntity, player.MapObjectID, player.TargetHandle, wireDmg, restHP, isCrit, false, isDead, 1)

	if isDead {
		player.IsAutoAttacking = false
		player.TargetHandle = 0
		if defP, ok := targetEntity.(*ZonePlayer); ok {
			sendCharDeadMenu(defP) // el menú va a la víctima, no al atacante
		}
	}
}

// tick1s ejecuta la regeneración natural y en tienda (Tent) de HP y SP, DoTs y ticks de estados.
func (gl *MapGameLoop) tick1s() {
	gl.zMap.mu.RLock()
	players := make([]*ZonePlayer, 0, len(gl.zMap.players))
	for _, p := range gl.zMap.players {
		players = append(players, p)
	}
	gl.zMap.mu.RUnlock()

	now := time.Now()
	gl.zMap.TickMonsters1s(now)
	gl.zMap.CleanupExpiredDrops(DefaultDropDespawnAge)
	gl.zMap.TickInstanceLua(now)
	for _, p := range players {
		if p.Char == nil || p.Char.CurHP <= 0 {
			continue
		}

		hpChanged := false
		spChanged := false

		// Decrementar PKYellowTime si corresponde
		if p.PKYellowTime > 0 {
			p.PKYellowTime--
		}

		// Ciclo de cadáver (4s), regen pasiva y sync event-driven (0xFC05 solo si UIDirty)
		if p.Pet != nil && gl.zMap.handler != nil {
			p.Pet.mu.RLock()
			dead := p.Pet.IsDead
			delAt := p.Pet.CorpseDeleteAt
			p.Pet.mu.RUnlock()
			if dead {
				if !delAt.IsZero() && !now.Before(delAt) {
					gl.zMap.handler.UnsummonPlayerPet(p, false)
				}
			} else {
				gl.zMap.handler.TickPetRegen1s(p, now)
				p.Pet.mu.RLock()
				dirty := p.Pet.UIDirty
				p.Pet.mu.RUnlock()
				if dirty {
					gl.zMap.handler.SendPetUISync(p)
				}
			}
		}

		// Procesar ticks de DoT / HoT y expiración de estados anormales
		for id, st := range p.ActiveStates {
			if st.DotDamage > 0 && (st.LastDotTick.IsZero() || now.Sub(st.LastDotTick) >= st.DotInterval) {
				st.LastDotTick = now
				killedByDot := false
				if p.Char.CurHP <= st.DotDamage {
					p.Char.CurHP = 0
					p.State = 3 // Dead
					p.IsAutoAttacking = false
					p.TargetHandle = 0
					killedByDot = true
				} else {
					p.Char.CurHP -= st.DotDamage
				}
				hpChanged = true

				dotCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_DOTDAMAGE_CMD)
				dotCmd.WriteUint16(p.MapObjectID)
				dotCmd.WriteUint32(uint32(p.Char.CurHP))
				dotCmd.WriteUint16(uint16(st.DotDamage))
				dotCmd.WriteUint16(st.ID)
				dotCmd.WriteUint16(p.NextHPChangeOrder()) // hpchangeorder
				dotCmd.WriteUint8(0)                      // hit
				gl.zMap.Broadcast(dotCmd, 0)

				if killedByDot {
					emitReallyKill(gl.zMap, p.MapObjectID, 0)
					sendCharDeadMenu(p)
				}
			} else if st.DotDamage < 0 && (st.LastDotTick.IsZero() || now.Sub(st.LastDotTick) >= st.DotInterval) {
				st.LastDotTick = now
				if p.Char.CurHP > 0 && p.Char.CurHP < p.MaxHP {
					p.Char.CurHP += -st.DotDamage
					if p.Char.CurHP > p.MaxHP {
						p.Char.CurHP = p.MaxHP
					}
					hpChanged = true
				}
			}

			if !st.ExpiresAt.IsZero() && now.After(st.ExpiresAt) {
				wasPoly := st.PolymorphID != 0
				p.RemoveAbState(id)
				if wasPoly {
					broadcastPolymorph(gl.zMap, p.MapObjectID, 0xFFFF, id)
				}
				if gl.zMap.handler != nil {
					gl.zMap.handler.syncPlayerAbStateParams(p)
				} else {
					p.RecalculateAbStateStats()
				}
				if p.Client != nil {
					informCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
					informCmd.WriteUint32(uint32(id))
					informCmd.WriteUint32(0)
					_ = p.Client.SendPacket(informCmd)
				}
				// Verificado en Zone.exe so_AbnormalState_BroadcastReset (0x00405800):
				// broadcast PROTO_NC_BAT_ABSTATERESET_CMD (0x2428, Handle[2] + Abstate[4]).
				resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
				resetCmd.WriteUint16(p.MapObjectID)
				resetCmd.WriteUint32(uint32(id))
				gl.zMap.Broadcast(resetCmd, 0)
			}
		}

		// Expirar ChargedBuffs vencidos y emitir PROTO_NC_CHARGED_BUFFTERMINATE_CMD (0x9004, 4B)
		if len(p.ActiveChargedBuffs) > 0 {
			var expiredKeys []uint32
			for k, cb := range p.ActiveChargedBuffs {
				if cb != nil && !cb.EndDate.IsZero() && now.After(cb.EndDate) {
					expiredKeys = append(expiredKeys, k)
				}
			}
			for _, k := range expiredKeys {
				delete(p.ActiveChargedBuffs, k)
				if gl.zMap.handler != nil && gl.zMap.handler.charRepo != nil && p.Char != nil {
					_ = gl.zMap.handler.charRepo.DelChargedBuff(p.Char.ID, int(k))
				}
				if p.Client != nil {
					termPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHARGED_BUFFTERMINATE_CMD)
					termPkt.WriteUint32(k)
					_ = p.Client.SendPacket(termPkt)
				}
			}
			if len(expiredKeys) > 0 && gl.zMap.handler != nil {
				gl.zMap.handler.recalcPlayerChargedBuffs(p)
			}
		}

		// Desmontar automáticamente si el jugador muere
		if p.State == 3 && (p.MoverHandle != 0 || p.ActiveRideItemID != 0) && gl.zMap.handler != nil {
			gl.zMap.handler.dismountPlayerMover(p.Client, p)
		}

		// Completar o cancelar ítems en casteo diferido (CastingTime > 0) y crafteo activo (Produce)
		if gl.zMap.handler != nil && p.PendingItemUse != nil {
			gl.zMap.handler.tickPendingItemUse(p, now)
		}
		if gl.zMap.handler != nil && p.ActiveProduce != nil {
			gl.zMap.handler.tickActiveProduce(p, now)
		}

		// Rutina periódica de Minimon Auto-Use (UseItemMinimon_NormalRoutine / ChargedRoutine)
		if gl.zMap.handler != nil {
			gl.zMap.handler.tickMinimonAutoUse(p, now)
		}

		// Regeneración oficial por estado (Zone.exe sp_RecoverPoint_House / sp_RecoverPoint_Rest):
		// Estado 4 = Tent (10%/s); Estado 6 = Rest/Sit (cada 3s); Estado 1 = Normal pasivo (cada 3s).
		switch p.State {
		case 4: // MiniHouse / Tent (tasas oficiales desde MiniHouse.shn)
			var mhDef *MiniHouseDef
			if gl.zMap.handler != nil && gl.zMap.handler.dataStore != nil && gl.zMap.handler.dataStore.MiniHouseCatalog != nil {
				cat := gl.zMap.handler.dataStore.MiniHouseCatalog
				var houseKey uint16
				if st := gl.zMap.handler.currentMiniHouseOf(p); st != nil && st.HouseID > 0 {
					houseKey = st.HouseID
				} else if p.TentID > 0 {
					houseKey = p.TentID
				}
				if houseKey > 0 {
					mhDef = cat.ByHandle[houseKey]
					if mhDef == nil {
						mhDef = cat.ByItemID[houseKey]
					}
				}
			}

			if mhDef != nil {
				hpTick := mhDef.HPTick
				if hpTick == 0 {
					hpTick = 3000
				}
				spTick := mhDef.SPTick
				if spTick == 0 {
					spTick = 3000
				}

				p.HouseHPTickMs += 1000
				if p.HouseHPTickMs >= hpTick {
					p.HouseHPTickMs %= hpTick
					if mhDef.HPRecovery > 0 && p.Char.CurHP < p.MaxHP {
						p.Char.CurHP += int(mhDef.HPRecovery)
						if p.Char.CurHP > p.MaxHP {
							p.Char.CurHP = p.MaxHP
						}
						hpChanged = true
					}
				}

				p.HouseSPTickMs += 1000
				if p.HouseSPTickMs >= spTick {
					p.HouseSPTickMs %= spTick
					if mhDef.SPRecovery > 0 && p.Char.CurSP < p.MaxSP {
						p.Char.CurSP += int(mhDef.SPRecovery)
						if p.Char.CurSP > p.MaxSP {
							p.Char.CurSP = p.MaxSP
						}
						spChanged = true
					}
				}
			} else {
				// Fallback para PitchTent sin catálogo cargado (tests / carpas genéricas)
				regenHP := p.MaxHP / 10
				if regenHP < 5 {
					regenHP = 5
				}
				if p.Char.CurHP < p.MaxHP {
					p.Char.CurHP += regenHP
					if p.Char.CurHP > p.MaxHP {
						p.Char.CurHP = p.MaxHP
					}
					hpChanged = true
				}

				regenSP := p.MaxSP / 10
				if regenSP < 5 {
					regenSP = 5
				}
				if p.Char.CurSP < p.MaxSP {
					p.Char.CurSP += regenSP
					if p.Char.CurSP > p.MaxSP {
						p.Char.CurSP = p.MaxSP
					}
					spChanged = true
				}
			}

		case 6: // Descanso sentado (Rest/Sit: cada 3s; no aplicar si está montado)
			if !p.IsAutoAttacking && p.MoverHandle == 0 && p.ActiveRideItemID == 0 {
				p.RestTickCount++
				if p.RestTickCount >= 3 {
					p.RestTickCount = 0
					regenHP := (p.MaxHP * 3) / 100
					if regenHP < 5 {
						regenHP = 5
					}
					regenSP := (p.MaxSP * 5) / 100
					if regenSP < 5 {
						regenSP = 5
					}
					if p.Char.CurHP > 0 && p.Char.CurHP < p.MaxHP {
						p.Char.CurHP += regenHP
						if p.Char.CurHP > p.MaxHP {
							p.Char.CurHP = p.MaxHP
						}
						hpChanged = true
					}
					if p.Char.CurSP < p.MaxSP {
						p.Char.CurSP += regenSP
						if p.Char.CurSP > p.MaxSP {
							p.Char.CurSP = p.MaxSP
						}
						spChanged = true
					}
				}
			}

		default:
			p.RestTickCount = 0
			p.HouseHPTickMs = 0
			p.HouseSPTickMs = 0
		}

		if hpChanged && p.Client != nil {
			hpUpdate := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
			hpUpdate.WriteUint32(uint32(p.Char.CurHP))
			hpUpdate.WriteUint16(p.NextHPChangeOrder())
			_ = p.Client.SendPacket(hpUpdate)
		}

		if spChanged && p.Client != nil {
			spUpdate := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
			spUpdate.WriteUint32(uint32(p.Char.CurSP))
			_ = p.Client.SendPacket(spUpdate)
		}
	}
	// Expirar AbStates en monstruos y difundir PROTO_NC_BAT_ABSTATERESET_CMD (0x2428)
	for _, m := range gl.zMap.GetAllMonsters() {
		if m == nil {
			continue
		}
		var expiredIDs []uint16
		m.mu.Lock()
		for id, st := range m.ActiveStates {
			if st != nil && !st.ExpiresAt.IsZero() && now.After(st.ExpiresAt) {
				delete(m.ActiveStates, id)
				expiredIDs = append(expiredIDs, id)
			}
		}
		m.mu.Unlock()
		for _, id := range expiredIDs {
			resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			resetCmd.WriteUint16(m.Handle)
			resetCmd.WriteUint32(uint32(id))
			gl.zMap.Broadcast(resetCmd, 0)
		}
	}

	// Tick de zonas persistentes en el suelo (MagicField: Inferno, FrostNova, etc.)
	gl.tickMagicFields(now)

	// Tick de script Lua KQ activo (1 Hz, Zone.exe CinemaComplex @ 0x005089A0)
	if gl.zMap.KQScriptActive {
		gl.zMap.TickKQScript()
	}
}

// AddMagicField registra una zona persistente en el mapa.
func (zm *ZoneMap) AddMagicField(mf *ActiveMagicField) {
	if zm == nil || mf == nil {
		return
	}
	zm.mu.Lock()
	zm.magicFields = append(zm.magicFields, mf)
	zm.mu.Unlock()
}

// tickMagicFields aplica ticks periódicos de daño/AbState de zonas persistentes en el suelo y expira las vencidas.
func (gl *MapGameLoop) tickMagicFields(now time.Time) {
	if gl == nil || gl.zMap == nil {
		return
	}
	gl.zMap.mu.Lock()
	if len(gl.zMap.magicFields) == 0 {
		gl.zMap.mu.Unlock()
		return
	}
	active := gl.zMap.magicFields[:0]
	var ready []*ActiveMagicField
	for _, mf := range gl.zMap.magicFields {
		if mf == nil || mf.Caster == nil || mf.SkillDef == nil || now.After(mf.ExpiresAt) {
			continue
		}
		if mf.Caster.CurrentMap != gl.zMap || mf.Caster.State == 3 {
			continue
		}
		active = append(active, mf)
		interval := mf.TickInterval
		if interval <= 0 {
			interval = time.Second
		}
		if mf.LastTickAt.IsZero() || now.Sub(mf.LastTickAt) >= interval {
			mf.LastTickAt = now
			ready = append(ready, mf)
		}
	}
	gl.zMap.magicFields = active
	gl.zMap.mu.Unlock()

	if gl.zMap.handler == nil {
		return
	}
	for _, mf := range ready {
		mobs := selectAoEMonsters(gl.zMap, int(mf.X), int(mf.Y), int(mf.X), int(mf.Y), mf.SkillDef)
		if len(mobs) == 0 {
			continue
		}
		var hitTargets []skillDamageTarget
		var deadHandles []uint16
		for _, mob := range mobs {
			res, isDead := gl.zMap.handler.resolveSkillBlastOnEntity(mf.Caster, mob, mf.SkillDef, mf.EmpDmg, mf.EmpKeep)
			hitTargets = append(hitTargets, res)
			if isDead {
				deadHandles = append(deadHandles, mob.Handle)
			}
		}
		emitSkillBashHitDamage(gl.zMap, mf.CastIndex, mf.Caster.MapObjectID, hitTargets)
		emitSkillBashHitBlast(gl.zMap, mf.CastIndex, mf.Caster.MapObjectID, mf.SkillDef.ID)
		for _, dh := range deadHandles {
			emitReallyKill(gl.zMap, dh, mf.Caster.MapObjectID)
		}
	}
}

// tick30s limpia ítems del suelo expirados, ejecuta auto-guardado periódico CHARSAVE (60s ws_save2DB) y estados lentos (Pets GTI).
func (gl *MapGameLoop) tick30s() {
	gl.zMap.CleanupExpiredDrops(2 * time.Minute)
	now := time.Now()
	if gl.zMap.handler != nil {
		for _, p := range gl.zMap.GetPlayers() {
			if p == nil {
				continue
			}
			// Expiración automática en vivo de ítems temporales en Box 8 y Box 9
			gl.zMap.handler.tickExpiredInventoryItems(p, now)
			// Drenaje periódico de Hungry en Movers activos (respeta JewelCarrot)
			gl.zMap.handler.tickMoverHungryDrain(p)
			// Auto-guardado periódico CHARSAVE (Zone.exe ws_save2DB 0x00455A10: cada 0x258=600 ticks = 60s)
			if p.Char != nil && gl.zMap.handler.charRepo != nil {
				if p.LastSaveAt.IsZero() {
					p.LastSaveAt = now
				} else if now.Sub(p.LastSaveAt) >= 60*time.Second {
					px, py := p.GetPosition()
					p.Char.XPos = int(px)
					p.Char.YPos = int(py)
					if gl.zMap.MapID != "" {
						p.Char.TownName = gl.zMap.MapID
					}
					p.Char.TCharacterState.HP = p.Char.CurHP
					p.Char.TCharacterState.SP = p.Char.CurSP
					p.Char.TCharacterState.HPStones = p.StonesHP
					p.Char.TCharacterState.SPStones = p.StonesSP
					p.Char.TCharacterState.Rotation = p.Rotation
					if gl.zMap.handler.isPlayerOnKQMap(p) {
						// exe: 0x004542F0 (so_SaveLocation: preserva sLoginZone previo y guarda nKQHandle/sKQMap/nKQX/nKQY)
						if loginMap, loginX, loginY, _, _, _, _, ok := gl.zMap.handler.so_SaveLocation(p); ok {
							p.Char.TownName = loginMap
							p.Char.TCharacterState.XPos = loginX
							p.Char.TCharacterState.YPos = loginY
						}
					} else {
						p.Char.TCharacterState.XPos = p.Char.XPos
						p.Char.TCharacterState.YPos = p.Char.YPos
						_ = gl.zMap.handler.charRepo.SaveCharLocation(p.Char.ID, p.Char.TownName, p.Char.XPos, p.Char.YPos, p.Rotation)
					}
					_ = gl.zMap.handler.charRepo.SaveCharStats(p.Char.ID, int16(p.Char.CurHP), int16(p.Char.CurSP), p.StonesHP, p.StonesSP)
					_ = gl.zMap.handler.charRepo.UpdateCharacter(p.Char)
					p.LastSaveAt = now
				}
			}
		}
	}
}
