package zone

import (
	"math"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

const (
	// Rango de handles exclusivos para ShineMagicField en ZoneMap (sin colisión con Players, Mobs, NPCs, Drops ni Pets).
	MagicFieldHandleMin uint16 = 55000
	MagicFieldHandleMax uint16 = 59999
)

// allocMagicFieldHandle reserva un handle único para ShineMagicField dentro de ZoneMap.
func (zm *ZoneMap) allocMagicFieldHandle() uint16 {
	zm.mu.Lock()
	defer zm.mu.Unlock()
	if zm.nextMagicFieldHandle < MagicFieldHandleMin || zm.nextMagicFieldHandle > MagicFieldHandleMax {
		zm.nextMagicFieldHandle = MagicFieldHandleMin
	}
	h := zm.nextMagicFieldHandle
	zm.nextMagicFieldHandle++
	if zm.nextMagicFieldHandle > MagicFieldHandleMax {
		zm.nextMagicFieldHandle = MagicFieldHandleMin
	}
	return h
}

// SpawnMagicField crea un ShineMagicField oficial (re/XelZone.exe @ 0x0055AFD0),
// emite PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD (0x1C0C, 16B) en AOI y lo registra en ZoneMap.
func (zm *ZoneMap) SpawnMagicField(caster *ZonePlayer, skill *SkillDef, x, y int32, empDmg, empKeep uint8, castIndex uint16) *ActiveMagicField {
	if zm == nil || caster == nil || skill == nil {
		return nil
	}
	now := time.Now()
	durMs := skill.MagicFieldDurationMs()
	if durMs > 0 && empKeep > 0 {
		durMs += skill.EmpowerKeepTimeBonus(empKeep)
	}
	if durMs <= 0 {
		// SS_EXT_MAGICFIELD_AOE (75): Inferno / FrostNova MagicField
		if val := skill.SpecialVal(SS_EXT_MAGICFIELD_AOE); val > 0 {
			durMs = val
		} else {
			durMs = 3000
		}
	}
	tickMs := skill.MagicFieldTickMs()
	if tickMs <= 0 {
		tickMs = 1000
	}
	delayMs := skill.SpecialVal(SS_MAGICFIELD_DELAY_START_TIME)
	rotSpeed := skill.SpecialVal(SS_BMP_MAGICFIELD_ROTATIONSPEED_RIGHT)
	isPartyHeal := skill.HasSpecial(SS_MAGICFIELDPARTY) || skill.EffectType == SE_HEALING || skill.EffectType == SE_WHOLEHEAL
	isAoEMagicField := skill.HasSpecial(SS_EXT_MAGICFIELD_AOE)

	radius := uint16(skill.Area)
	if radius == 0 {
		radius = 150
	}

	mf := &ActiveMagicField{
		Handle:             zm.allocMagicFieldHandle(),
		Caster:             caster,
		SkillDef:           skill,
		X:                  x,
		Y:                  y,
		Radius:             radius,
		EmpDmg:             empDmg,
		EmpKeep:            empKeep,
		CastIndex:          castIndex,
		ExpiresAt:          now.Add(time.Duration(durMs) * time.Millisecond),
		FirstTickAt:        now.Add(time.Duration(delayMs) * time.Millisecond),
		TickInterval:       time.Duration(tickMs) * time.Millisecond,
		RotationSpeedRight: rotSpeed,
		IsPartyHeal:        isPartyHeal,
		IsAoEMagicField:    isAoEMagicField,
	}
	zm.AddMagicField(mf)

	// Emitir PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD (0x1C0C, 16 bytes exactos)
	brief := ZoneMagicFieldBrief{
		Handle:  mf.Handle,
		Caster:  caster.MapObjectID,
		SkillID: skill.ID,
		X:       x,
		Y:       y,
		Radius:  radius,
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MAGICFIELDSPREAD_CMD)
	brief.WriteMagicFieldSpread(pw)
	if zm.grid != nil {
		zm.grid.BroadcastAOI(pw, int(x), int(y), 0)
	} else {
		zm.Broadcast(pw, 0)
	}
	return mf
}

// SendActiveMagicFieldsToPlayer envía PROTO_NC_BRIEFINFO_MAGICFIELDINFO_CMD (0x1C0D)
// con los ShineMagicField activos del mapa a un jugador que acaba de entrar al AOI.
func (zm *ZoneMap) SendActiveMagicFieldsToPlayer(player *ZonePlayer) {
	if zm == nil || player == nil || player.Client == nil {
		return
	}
	now := time.Now()
	zm.mu.RLock()
	var active []*ActiveMagicField
	for _, mf := range zm.magicFields {
		if mf != nil && mf.Handle != 0 && mf.Caster != nil && mf.SkillDef != nil && !now.After(mf.ExpiresAt) {
			active = append(active, mf)
		}
	}
	zm.mu.RUnlock()
	if len(active) == 0 {
		return
	}
	if len(active) > 255 {
		active = active[:255]
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MAGICFIELDINFO_CMD)
	pw.WriteByte(byte(len(active)))
	for _, mf := range active {
		brief := ZoneMagicFieldBrief{
			Handle:  mf.Handle,
			Caster:  mf.Caster.MapObjectID,
			SkillID: mf.SkillDef.ID,
			X:       mf.X,
			Y:       mf.Y,
			Radius:  mf.Radius,
		}
		brief.WriteMagicFieldSpread(pw)
	}
	_ = player.Client.SendPacket(pw)
}

// emitMagicFieldExpire emite PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD (0x1C0E) al expirar un ShineMagicField.
func (zm *ZoneMap) emitMagicFieldExpire(mf *ActiveMagicField) {
	if zm == nil || mf == nil || mf.Handle == 0 {
		return
	}
	brk := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
	brk.WriteUint16(mf.Handle)
	if zm.grid != nil {
		zm.grid.BroadcastAOI(brk, int(mf.X), int(mf.Y), 0)
	} else {
		zm.Broadcast(brk, 0)
	}
}

// executeMagicFieldTick ejecuta un tick de daño, curación de party (SS_MAGICFIELDPARTY) o rotación AreaBMP
// (SS_BMP_MAGICFIELD_ROTATIONSPEED_RIGHT) para un ShineMagicField activo.
func (zm *ZoneMap) executeMagicFieldTick(mf *ActiveMagicField) {
	if zm == nil || mf == nil || mf.Caster == nil || mf.SkillDef == nil || zm.handler == nil {
		return
	}
	if mf.RotationSpeedRight != 0 {
		mf.RotationAngle = (mf.RotationAngle + float64(mf.RotationSpeedRight))
		for mf.RotationAngle >= 360 {
			mf.RotationAngle -= 360
		}
	}

	// Rama 1: ShineMagicField de curación/buff a aliados/party (SS_MAGICFIELDPARTY = 49)
	if mf.IsPartyHeal {
		rad := float64(mf.Radius)
		if rad <= 0 {
			rad = 150
		}
		var hitTargets []skillDamageTarget
		for _, p := range zm.GetPlayers() {
			if p == nil || p.Char == nil || p.State == 3 {
				continue
			}
			px, py := p.GetPosition()
			if math.Hypot(float64(px-int(mf.X)), float64(py-int(mf.Y))) > rad {
				continue
			}
			res, _ := zm.handler.resolveSkillBlastOnEntity(mf.Caster, p, mf.SkillDef, mf.EmpDmg, mf.EmpKeep)
			if res.Handle != 0 {
				hitTargets = append(hitTargets, res)
			}
		}
		if len(hitTargets) > 0 {
			emitSkillBashHitDamage(zm, mf.CastIndex, mf.Caster.MapObjectID, hitTargets)
			emitSkillBashHitBlast(zm, mf.CastIndex, mf.Caster.MapObjectID, mf.SkillDef.ID)
		}
		return
	}

	// Rama 2: ShineMagicField ofensivo (AxialListMagicFieldDamage / SS_EXT_MAGICFIELD_AOE = 75)
	mobs := selectAoEMonsters(zm, int(mf.X), int(mf.Y), int(mf.X), int(mf.Y), mf.SkillDef)
	if len(mobs) == 0 {
		return
	}
	var hitTargets []skillDamageTarget
	var deadHandles []uint16
	for _, mob := range mobs {
		res, isDead := zm.handler.resolveSkillBlastOnEntity(mf.Caster, mob, mf.SkillDef, mf.EmpDmg, mf.EmpKeep)
		hitTargets = append(hitTargets, res)
		if isDead {
			deadHandles = append(deadHandles, mob.Handle)
		}
	}
	emitSkillBashHitDamage(zm, mf.CastIndex, mf.Caster.MapObjectID, hitTargets)
	emitSkillBashHitBlast(zm, mf.CastIndex, mf.Caster.MapObjectID, mf.SkillDef.ID)
	for _, dh := range deadHandles {
		emitReallyKill(zm, dh, mf.Caster.MapObjectID)
	}
}
