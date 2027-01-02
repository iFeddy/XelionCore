package zone

import (
	"strings"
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

// Step100ms ejecuta un ciclo de 100ms (movimiento, casteos pendientes, MultiHitType y auto-ataque).
func (gl *MapGameLoop) Step100ms() {
	gl.tick100ms()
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
	TickSkillSummons(gl.zMap, now)
	// Tick de zonas persistentes en el suelo (MagicField) a resolución de 100ms para soportar ticks sub-segundo (ej. 200ms/500ms)
	gl.tickMagicFields(now)

	for _, p := range players {
		if IsEntityFeared(p) {
			TickFearForcedMovement(gl.zMap, p, now)
		} else if moved, _, _ := p.AdvanceMovement(now); moved {
			gl.zMap.SyncPlayerPositionAOI(p)
		}
		if p.PendingCast != nil && !now.Before(p.PendingCast.ExecuteAt) && gl.zMap.handler != nil {
			gl.zMap.handler.FinishPendingSkillCast(p, now)
		}
		if len(p.PendingMultiHits) > 0 && gl.zMap.handler != nil {
			gl.zMap.handler.TickPendingMultiHits(p, now)
		}
		if p.Pet != nil && gl.zMap.handler != nil {
			gl.zMap.handler.TickPetCombat(p, now)
			gl.zMap.handler.TickActivePetWithDT(p, 0.1)
		}
		if p.State == 4 || p.InsideMiniHouseOwner != 0 {
			gl.tickPlayerHouseRegen(p, 100)
		}
		if !p.PendingCeaseFireAt.IsZero() && !now.Before(p.PendingCeaseFireAt) {
			p.PendingCeaseFireAt = time.Time{}
			if !p.IsAutoAttacking && p.CurrentMap != nil {
				emitCeaseFire(p.CurrentMap, p.MapObjectID)
			}
		}
		if p.IsAutoAttacking && p.TargetHandle != 0 && p.CanAttack() && gl.zMap.handler != nil {
			atkInterval := time.Duration(PlayerAutoAttackSpeedMs(p, gl.zMap.handler.dataStore)) * time.Millisecond
			if now.Sub(p.LastAttackTime) >= atkInterval {
				gl.zMap.handler.ExecuteAutoAttack(p, now)
			}
		}
	}
}

// tickPlayerHouseRegen porta 1:1 ShinePlayer::sp_RecoverPoint_House (Zone.exe @ 0x0056B3B0):
//   - HPTick / SPTick en milisegundos exactos desde MiniHouse.shn (ej. 1500ms para Lucky Cat, 3000ms para House_MushRoom).
//   - HPRecovery / SPRecovery en permille de MaxHP / MaxSP (50 = 5% de MaxHP/MaxSP por tick: (MaxHP * HPRecovery) / 1000).
func (gl *MapGameLoop) tickPlayerHouseRegen(p *ZonePlayer, dtMs uint32) {
	if p == nil || p.Char == nil || (p.State != 4 && p.InsideMiniHouseOwner == 0) {
		return
	}
	var mhDef *MiniHouseDef
	var dummyDef *MiniHouseDummyDef
	if gl.zMap.handler != nil && gl.zMap.handler.dataStore != nil && gl.zMap.handler.dataStore.MiniHouseCatalog != nil {
		cat := gl.zMap.handler.dataStore.MiniHouseCatalog
		houseID := p.TentID
		if p.InsideMiniHouseOwner != 0 {
			if st := gl.zMap.handler.currentMiniHouseOf(p); st != nil {
				houseID = st.HouseID
			}
		}
		// houseID guarda el Handle oficial de MiniHouse.shn (0=House_MushRoom, 44=GoldCat, 494=WhiteCat01_P).
		mhDef = cat.ByHandle[houseID]
		if mhDef == nil && houseID > 0 {
			mhDef = cat.ByItemID[houseID]
		}
		if mhDef == nil {
			mhDef = cat.ByHandle[0] // House_MushRoom (default oficial)
		}
		if mhDef != nil && mhDef.DummyType != "" {
			dummyDef = cat.DummyByIndex[strings.ToLower(mhDef.DummyType)]
		}
	}

	hpTick := uint32(3000)
	spTick := uint32(3000)
	hpPermille := 50
	spPermille := 50
	if mhDef != nil {
		if mhDef.HPTick > 0 {
			hpTick = mhDef.HPTick
		}
		if mhDef.SPTick > 0 {
			spTick = mhDef.SPTick
		}
		if mhDef.HPRecovery > 0 {
			hpPermille = int(mhDef.HPRecovery)
		}
		if mhDef.SPRecovery > 0 {
			spPermille = int(mhDef.SPRecovery)
		}
	}
	if dummyDef != nil {
		if dummyDef.HPTick > 0 {
			hpTick = dummyDef.HPTick
		}
		if dummyDef.SPTick > 0 {
			spTick = dummyDef.SPTick
		}
		if dummyDef.HPRecovery > 0 {
			hpPermille = int(dummyDef.HPRecovery)
		}
		if dummyDef.SPRecovery > 0 {
			spPermille = int(dummyDef.SPRecovery)
		}
	}

	hpChanged := false
	spChanged := false
	effMaxHP := int(p.EffectiveMaxHP())
	effMaxSP := int(p.EffectiveMaxSP())

	p.HouseHPTickMs += dtMs
	if p.HouseHPTickMs >= hpTick {
		p.HouseHPTickMs %= hpTick
		if p.Char.CurHP < effMaxHP && effMaxHP > 0 {
			hpGain := (effMaxHP * hpPermille) / 1000
			if hpGain < 1 {
				hpGain = 1
			}
			p.Char.CurHP += hpGain
			if p.Char.CurHP > effMaxHP {
				p.Char.CurHP = effMaxHP
			}
			hpChanged = true
		}
	}

	p.HouseSPTickMs += dtMs
	if p.HouseSPTickMs >= spTick {
		p.HouseSPTickMs %= spTick
		if p.Char.CurSP < effMaxSP && effMaxSP > 0 {
			spGain := (effMaxSP * spPermille) / 1000
			if spGain < 1 {
				spGain = 1
			}
			if p.PassiveStats.SPRecover > 0 {
				spGain += p.PassiveStats.SPRecover
			}
			p.Char.CurSP += spGain
			if p.Char.CurSP > effMaxSP {
				p.Char.CurSP = effMaxSP
			}
			spChanged = true
		}
	}

	if hpChanged && p.Client != nil {
		hpPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
		hpPkt.WriteUint32(uint32(p.Char.CurHP))
		hpPkt.WriteUint16(p.NextHPChangeOrder())
		_ = p.Client.SendPacket(hpPkt)
	}
	if spChanged && p.Client != nil {
		spPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
		spPkt.WriteUint32(uint32(p.Char.CurSP))
		_ = p.Client.SendPacket(spPkt)
	}
}

// tick1s ejecuta la regeneración natural y en tienda (Tent) de HP y SP, DoTs y ticks de estados.
func (gl *MapGameLoop) tick1s() {
	now := time.Now()
	if gl.zMap != nil && gl.zMap.handler != nil {
		gl.zMap.handler.CheckDailyQuestReset(now)
		gl.zMap.handler.TickBelongDice1s(now)
		gl.zMap.handler.TickGambleDice1s(now)
	}
	gl.zMap.mu.RLock()
	players := make([]*ZonePlayer, 0, len(gl.zMap.players))
	for _, p := range gl.zMap.players {
		players = append(players, p)
	}
	gl.zMap.mu.RUnlock()

	gl.zMap.TickMonsters1s(now)
	gl.zMap.CleanupExpiredDrops(DefaultDropDespawnAge)
	gl.zMap.TickInstanceLua(now)
	if gl.zMap.IsInstance && gl.zMap.handler != nil && gl.zMap.handler.mapManager != nil && gl.zMap.handler.mapManager.ClusterManager != nil {
		gl.zMap.handler.mapManager.ClusterManager.RoutineTick(gl.zMap.handler.mapManager, now)
	}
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

		// Procesar ticks de DoT / HoT, AreaDamage (0x245A), MagicField actor (Type=107), Dispel y expiración de estados anormales.
		// Snapshot previo para evitar mutación de p.ActiveStates durante la iteración.
		type stateSnap struct {
			id uint16
			st *ActiveAbState
		}
		snaps := make([]stateSnap, 0, len(p.ActiveStates))
		for id, st := range p.ActiveStates {
			if st != nil {
				snaps = append(snaps, stateSnap{id: id, st: st})
			}
		}
		for _, entry := range snaps {
			id, st := entry.id, entry.st
			if p.GetAbState(id) != st {
				continue
			}
			dotHP, _, _ := ProcessPlayerDotHotTick(gl.zMap, p, st, now)
			if dotHP {
				hpChanged = true
			}
			// Nota: ProcessPlayerDotHotTick ya emite PROTO_NC_BAT_SPCHANGE_CMD (0x240F) cuando modifica SP,
			// y si mata al jugador invoca sendCharDeadMenu -> TriggerPlayerKilledAbStateActors una sola vez.
			if st.IsAreaDamage {
				ProcessAreaDamageTick(gl.zMap.handler, gl.zMap, p, st, now)
			}
			if st.IsMagicFieldActor {
				ProcessMagicFieldActorTick(gl.zMap.handler, gl.zMap, p, st, now)
			}
			if st.IsDispelActor {
				ProcessDispelActorTick(gl.zMap, p, st, now)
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
				ProcessAbStateDetach(gl.zMap.handler, gl.zMap, p, st)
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

		// Desmontar automáticamente y apagar ToggleSkills si el jugador muere
		if p.State == 3 && gl.zMap.handler != nil {
			if p.MoverHandle != 0 || p.ActiveRideItemID != 0 {
				gl.zMap.handler.dismountPlayerMover(p.Client, p)
			}
			gl.zMap.handler.ToggleSkillAllOff(p)
		} else if gl.zMap.handler != nil && len(p.ToggleSkills) > 0 {
			gl.zMap.handler.TickToggleSkills1s(p)
		}

		// Completar o cancelar ítems en casteo diferido (CastingTime > 0), crafteo activo (Produce) y Gather expirado (sp_Schedule_Gather @ 0x0046CB40)
		if gl.zMap.handler != nil && p.PendingItemUse != nil {
			gl.zMap.handler.tickPendingItemUse(p, now)
		}
		if gl.zMap.handler != nil && p.ActiveProduce != nil {
			gl.zMap.handler.tickActiveProduce(p, now)
		}
		if gl.zMap.handler != nil && p.GatheringObj != 0 && !p.GatheringExpireAt.IsZero() && now.After(p.GatheringExpireAt) {
			gl.zMap.handler.cancelPlayerGather(p)
		}

		// Rutina periódica de Minimon Auto-Use (UseItemMinimon_NormalRoutine / ChargedRoutine)
		if gl.zMap.handler != nil {
			gl.zMap.handler.tickMinimonAutoUse(p, now)
		}

		// Regeneración oficial por estado (Zone.exe sp_RecoverPoint_House / sp_RecoverPoint_Rest):
		// Estado 4 = Tent (10%/s); Estado 6 = Rest/Sit (cada 3s); Estado 1 = Normal pasivo (cada 3s).
		switch p.State {
		case 4: // MiniHouse / Tent: procesado a resolución de 100ms en tickPlayerHouseRegen (Zone.exe sp_RecoverPoint_House @ 0x0056B3B0)
			if p.HouseHPTickMs == 0 && p.HouseSPTickMs == 0 {
				gl.tickPlayerHouseRegen(p, 1000)
			}

		case 6: // Descanso sentado (Rest/Sit: cada 3s; no aplicar si está montado)
			if !p.IsAutoAttacking && p.MoverHandle == 0 && p.ActiveRideItemID == 0 {
				p.RestTickCount++
				if p.RestTickCount >= 3 {
					p.RestTickCount = 0
					effMaxHP := int(p.EffectiveMaxHP())
					effMaxSP := int(p.EffectiveMaxSP())
					regenHP := (effMaxHP * 3) / 100
					if regenHP < 5 {
						regenHP = 5
					}
					regenSP := (effMaxSP * 5) / 100
					if regenSP < 5 {
						regenSP = 5
					}
					if p.PassiveStats.SPRecover > 0 {
						regenSP += p.PassiveStats.SPRecover
					}
					if p.Char.CurHP > 0 && p.Char.CurHP < effMaxHP {
						p.Char.CurHP += regenHP
						if p.Char.CurHP > effMaxHP {
							p.Char.CurHP = effMaxHP
						}
						hpChanged = true
					}
					if p.Char.CurSP < effMaxSP {
						p.Char.CurSP += regenSP
						if p.Char.CurSP > effMaxSP {
							p.Char.CurSP = effMaxSP
						}
						spChanged = true
					}
				}
			}

		default:
			p.HouseHPTickMs = 0
			p.HouseSPTickMs = 0
			// Regeneración natural pasiva de SP en estado normal (1/2) cada 3s usando PassiveStats.SPRecover
			effMaxSP := int(p.EffectiveMaxSP())
			if p.PassiveStats.SPRecover > 0 && p.Char.CurSP < effMaxSP {
				p.RestTickCount++
				if p.RestTickCount >= 3 {
					p.RestTickCount = 0
					p.Char.CurSP += p.PassiveStats.SPRecover
					if p.Char.CurSP > effMaxSP {
						p.Char.CurSP = effMaxSP
					}
					spChanged = true
				}
			} else {
				p.RestTickCount = 0
			}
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

		// Regeneración de HP/SP de MoverUpgradeEffect.shn mientras está montado
		if gl.zMap.handler != nil && p.State == 6 {
			gl.zMap.handler.tickMoverRegen(p, now)
		}

		// Zone.exe sp_SendMyInform2PartyMember @ 0x0056DF80: sincronizar HP/SP/MaxHP/MaxSP/Nivel/Pos con la party cada 1s
		if gl.zMap.handler != nil {
			gl.zMap.handler.syncPartyMemberVitalsToPeers(p)
		}
	}

	// Tick de proximidad para auras Party/GldAca/WedCpl (AbnormalStateElement*)
	if gl.zMap.handler != nil {
		gl.zMap.handler.TickAuraProximity(gl.zMap, now)
	}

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
	var expired []*ActiveMagicField
	for _, mf := range gl.zMap.magicFields {
		if mf == nil || mf.Caster == nil || mf.SkillDef == nil || now.After(mf.ExpiresAt) {
			if mf != nil && mf.Handle != 0 {
				expired = append(expired, mf)
			}
			continue
		}
		if mf.Caster.CurrentMap != gl.zMap || mf.Caster.State == 3 {
			if mf.Handle != 0 {
				expired = append(expired, mf)
			}
			continue
		}
		active = append(active, mf)
		if !mf.FirstTickAt.IsZero() && now.Before(mf.FirstTickAt) {
			continue
		}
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

	for _, mf := range expired {
		gl.zMap.emitMagicFieldExpire(mf)
	}
	if gl.zMap.handler == nil {
		return
	}
	for _, mf := range ready {
		gl.zMap.executeMagicFieldTick(mf)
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
					p.Char.TCharacterState.HP = p.Char.CurHP
					p.Char.TCharacterState.SP = p.Char.CurSP
					p.Char.TCharacterState.HPStones = p.StonesHP
					p.Char.TCharacterState.SPStones = p.StonesSP
					p.Char.TCharacterState.Rotation = p.Rotation
					saveChar := *p.Char
					if gl.zMap.handler.isPlayerOnKQMap(p) {
						// exe: 0x004542F0 (so_SaveLocation: preserva sLoginZone previo y guarda nKQHandle/sKQMap/nKQX/nKQY)
						if loginMap, loginX, loginY, _, _, _, _, ok := gl.zMap.handler.so_SaveLocation(p); ok {
							saveChar.TownName = loginMap
							saveChar.XPos = loginX
							saveChar.YPos = loginY
							saveChar.TCharacterState.XPos = loginX
							saveChar.TCharacterState.YPos = loginY
						}
					} else if IsEphemeralMap(gl.zMap) {
						// Nunca sobrescribir TownName/XPos/YPos en MySQL con clave/coords efímeras de instancia/tutorial/SystemMap
						retMap, retX, retY := SafeReturnPosForInstance(gl.zMap.handler, p, gl.zMap)
						if retMap != "" {
							saveChar.TownName = retMap
							saveChar.XPos = retX
							saveChar.YPos = retY
							saveChar.TCharacterState.XPos = retX
							saveChar.TCharacterState.YPos = retY
							_ = gl.zMap.handler.charRepo.SaveCharLocation(p.Char.ID, retMap, retX, retY, p.Rotation)
						}
					} else {
						if gl.zMap.MapID != "" {
							p.Char.TownName = gl.zMap.MapID
							saveChar.TownName = gl.zMap.MapID
						}
						p.Char.TCharacterState.XPos = p.Char.XPos
						p.Char.TCharacterState.YPos = p.Char.YPos
						saveChar.TCharacterState.XPos = p.Char.XPos
						saveChar.TCharacterState.YPos = p.Char.YPos
						_ = gl.zMap.handler.charRepo.SaveCharLocation(p.Char.ID, p.Char.TownName, p.Char.XPos, p.Char.YPos, p.Rotation)
					}
					_ = gl.zMap.handler.charRepo.SaveCharStats(p.Char.ID, clampHP16(p.Char.CurHP), clampHP16(p.Char.CurSP), p.StonesHP, p.StonesSP)
					_ = gl.zMap.handler.charRepo.UpdateCharacter(&saveChar)
					p.LastSaveAt = now
				}
			}
		}
	}
}
