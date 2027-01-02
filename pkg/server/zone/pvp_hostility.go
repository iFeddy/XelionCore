package zone

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Constantes oficiales de SubLayer alineadas con data/World/Misc/StealthMatrix.json (World/SubLayerInteract.txt).
const (
	SubLayerBase          byte = 0 // "Base"
	SubLayerRangerStealth byte = 1 // "RangerStealth"
	SubLayerObserver      byte = 2 // "Observer" (AbState 0x121)
	SubLayerAdminHide     byte = 3 // "AdminHide" (AbState 0x120)
	SubLayerGMDoor        byte = 4 // "GMDoor"
	SubLayerGMPlayer      byte = 5 // "GMPlayer"
)

// SubLayerName convierte el código numérico de SubLayer a su clave oficial en StealthMatrix.json.
func SubLayerName(layer byte) string {
	switch layer {
	case SubLayerRangerStealth:
		return "RangerStealth"
	case SubLayerObserver:
		return "Observer"
	case SubLayerAdminHide:
		return "AdminHide"
	case SubLayerGMDoor:
		return "GMDoor"
	case SubLayerGMPlayer:
		return "GMPlayer"
	default:
		return "Base"
	}
}

// ResolveEffectiveSubLayer determina la capa SubLayer activa de un jugador en un mapa
// (paridad Zone.exe sp_NC_MAP_LOGINCOMPLETE_CMD @ 0x00443721..0x00443786).
func ResolveEffectiveSubLayer(p *ZonePlayer, zMap *ZoneMap) byte {
	if p == nil {
		return SubLayerBase
	}
	if p.HasAbState(0x120) || p.IsGMHidden {
		return SubLayerAdminHide
	}
	if p.HasAbState(0x121) {
		return SubLayerObserver
	}
	if p.IsHidden() {
		return SubLayerRangerStealth
	}
	if p.SubLayer != 0 {
		return p.SubLayer
	}
	if zMap != nil && zMap.FieldEntry != nil && zMap.FieldEntry.UsrSubLayer != 0 {
		return zMap.FieldEntry.UsrSubLayer
	}
	return SubLayerBase
}

func defaultStealthCanSee(viewerLayer, targetLayer string) bool {
	switch targetLayer {
	case "Base":
		return viewerLayer != "GMDoor"
	case "RangerStealth":
		return viewerLayer == "AdminHide" || viewerLayer == "GMPlayer"
	case "Observer":
		return viewerLayer == "AdminHide" || viewerLayer == "GMDoor" || viewerLayer == "GMPlayer"
	case "AdminHide":
		return viewerLayer == "GMDoor" || viewerLayer == "GMPlayer"
	case "GMDoor":
		return false
	case "GMPlayer":
		return viewerLayer == "Base" || viewerLayer == "GMDoor" || viewerLayer == "GMPlayer"
	default:
		return true
	}
}

func defaultStealthCanAttack(attackerLayer, targetLayer string) bool {
	switch attackerLayer {
	case "Base", "RangerStealth":
		return targetLayer == "Base" || targetLayer == "GMPlayer"
	case "GMPlayer":
		return targetLayer == "Base"
	default:
		return false
	}
}

// SubLayerCanSee porta ShineObject::so_SubLayer_CanSee integrando LayerMain (cMoveLayer),
// StealthMatrix.json (SubLayerInteract.txt), AdminHide (0x120), Observer (0x121) y CanSeeHiddenPlayer.
func SubLayerCanSee(viewer, target *ZonePlayer, zMap *ZoneMap) bool {
	if target == nil {
		return false
	}
	if viewer == nil {
		return false
	}
	if viewer == target || (viewer.MapObjectID != 0 && viewer.MapObjectID == target.MapObjectID) {
		return true
	}
	// Aislamiento por LayerMain (cMoveLayer en Tutorial/Tutorial.lua); GMs ven todas las capas.
	if viewer.LayerMain != target.LayerMain && !isZoneGM(viewer) {
		return false
	}
	// Si target solo está en sigilo RangerStealth (sin AdminHide/Observer), permitir ver a party / ScanEnemyUser / GM.
	tLayer := ResolveEffectiveSubLayer(target, zMap)
	if tLayer == SubLayerRangerStealth {
		return CanSeeHiddenPlayer(viewer, target)
	}
	if tLayer == SubLayerAdminHide || tLayer == SubLayerObserver {
		if isZoneGM(viewer) {
			return true
		}
	}
	vLayer := ResolveEffectiveSubLayer(viewer, zMap)
	if vLayer == SubLayerBase && tLayer == SubLayerBase {
		return true
	}
	vName := SubLayerName(vLayer)
	tName := SubLayerName(tLayer)
	if zMap != nil && zMap.dataStore != nil && zMap.dataStore.MiscStore != nil {
		return zMap.dataStore.MiscStore.CanSee(vName, tName)
	}
	return defaultStealthCanSee(vName, tName)
}

// SubLayerCanAttack porta ShineObject::so_SubLayer_CanAttack (0x0049ACB0) usando StealthMatrix.json y LayerMain.
func SubLayerCanAttack(attacker, target *ZonePlayer, zMap *ZoneMap) bool {
	if attacker == nil || target == nil || attacker == target {
		return false
	}
	if attacker.MapObjectID != 0 && attacker.MapObjectID == target.MapObjectID {
		return false
	}
	if attacker.LayerMain != target.LayerMain {
		return false
	}
	aLayer := ResolveEffectiveSubLayer(attacker, zMap)
	tLayer := ResolveEffectiveSubLayer(target, zMap)
	if aLayer == SubLayerBase && tLayer == SubLayerBase {
		return true
	}
	aName := SubLayerName(aLayer)
	tName := SubLayerName(tLayer)
	if zMap != nil && zMap.dataStore != nil && zMap.dataStore.MiscStore != nil {
		return zMap.dataStore.MiscStore.CanAttack(aName, tName)
	}
	return defaultStealthCanAttack(aName, tName)
}

// SubLayerCanMobSeePlayer verifica si un monstruo en mob.LayerMain puede detectar al jugador p.
func SubLayerCanMobSeePlayer(mob *ZoneMonster, p *ZonePlayer, zMap *ZoneMap) bool {
	if mob == nil || p == nil {
		return false
	}
	if mob.LayerMain != p.LayerMain {
		return false
	}
	tLayer := ResolveEffectiveSubLayer(p, zMap)
	if tLayer == SubLayerAdminHide || tLayer == SubLayerObserver {
		return false
	}
	return true
}

func arePlayersInSamePartyForPvP(a, b *ZonePlayer) bool {
	if a == nil || b == nil {
		return false
	}
	if a == b || (a.MapObjectID != 0 && a.MapObjectID == b.MapObjectID) {
		return true
	}
	if a.PartyID != 0 && b.PartyID != 0 {
		return a.PartyID == b.PartyID
	}
	return arePlayersInSameParty(a, b)
}

// IsEnemyPlayer porta 1:1 ShinePlayer::so_mobile_IsEnemy (re/XelZone.exe @ 0x00430570)
// y TargetAnalyser_Player::ta_enemy (0x00591DA0).
func IsEnemyPlayer(attacker, target *ZonePlayer, zMap *ZoneMap) bool {
	if attacker == nil || target == nil || zMap == nil {
		return false
	}
	if attacker == target || (attacker.MapObjectID != 0 && attacker.MapObjectID == target.MapObjectID) {
		return false
	}
	if attacker.Char == nil || target.Char == nil {
		return false
	}
	if attacker.State == 3 || attacker.Char.CurHP <= 0 || target.State == 3 || target.Char.CurHP <= 0 {
		return false
	}
	if !SubLayerCanAttack(attacker, target, zMap) {
		return false
	}
	// 1. Inmunidad de entrada al mapa (AbState 0x123) o estado invulnerable 0x1F3 en el objetivo
	if target.HasAbState(0x123) || target.HasAbState(0x1F3) {
		return false
	}
	// 2. Duelo activo mutuo
	if attacker.DuelOpponentHandle != 0 && attacker.DuelOpponentHandle == target.MapObjectID {
		return true
	}
	// 3. FreePKZone activo (FieldAttr.Combat.IsFreePk, ej. KDHBat1, o cSetFreeBattle / &SetPVP)
	if zMap.IsFreePKActive() {
		return true
	}
	// 4. KQ Team PvP (MapInfo.KingdomMap == 4 / cSetTeamBattle)
	if zMap.IsTeamPVPKQActive() {
		if attacker.KQTeam != 0 && target.KQTeam != 0 && attacker.KQTeam != target.KQTeam {
			return true
		}
		return false
	}
	// 5. PartyBattleZone (Free Battle Zones Fbattle01..04 y los 11 mapas Abyss):
	//    todo jugador sin party o de distinta party es enemigo; miembros de la misma party son aliados.
	if zMap.IsPartyBattleZone() {
		return !arePlayersInSamePartyForPvP(attacker, target)
	}
	// 6. Guild War (FieldAttr.Combat.EnemyGuild != 0)
	if zMap.FieldEntry != nil && zMap.FieldEntry.Combat.EnemyGuild != 0 {
		if attacker.GuildWarEnemyGuildID != 0 && target.GuildID != 0 && attacker.GuildWarEnemyGuildID == target.GuildID {
			return true
		}
	}
	// 7. Guild Tournament (fm_GuildTournamentEnemy)
	if zMap.GTState != nil && !zMap.GTState.StartedAt.IsZero() {
		if attacker.GuildID != 0 && target.GuildID != 0 && attacker.GuildID != target.GuildID {
			return true
		}
	}
	// 8. PKer (FieldAttr.Combat.Pker != 0)
	if zMap.FieldEntry != nil && zMap.FieldEntry.Combat.Pker != 0 && target.IsPKer {
		return true
	}
	// 9. Ciudades / mapas PvE normales: nunca permitir PvP ilegal
	return false
}

// CanAttackPlayer es el punto de entrada canónico para validar si attacker puede dañar a target en zMap.
func CanAttackPlayer(attacker, target *ZonePlayer, zMap *ZoneMap) bool {
	return IsEnemyPlayer(attacker, target, zMap)
}

// CancelMapImmunityOnAttack cancela anticipadamente el AbState 0x123 (ImmortalSec de cambio de mapa)
// cuando el jugador decide iniciar un ataque (paridad Zone.exe).
func CancelMapImmunityOnAttack(p *ZonePlayer) {
	if p == nil || !p.HasAbState(0x123) {
		return
	}
	p.RemoveAbState(0x123)
	if p.CurrentMap != nil {
		rst := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
		rst.WriteUint16(p.MapObjectID)
		rst.WriteUint32(0x123)
		p.CurrentMap.Broadcast(rst, 0)
	}
}

// SendMapModePacketsOnLoginComplete porta sp_NC_MAP_LOGINCOMPLETE_CMD (re/XelZone.exe @ 0x004435CE..0x00444824):
//  1. SubLayer inicial (FieldAttr.UsrSubLayer / 0x120 / 0x121)
//  2. AbState 0x123 (ImmortalSec ms si > 0)
//  3. PROTO_NC_MAP_FIELD_ATTRIBUTE_CMD (0x1827, 4B FIELD_MAP_TYPE)
//  4. PROTO_NC_MAP_KQTEAMBATTLEZONE_ON_CMD (0x1828) / FREEPKZONE_ON_CMD (0x1812) / PARTYBATTLEZONE_ON_CMD (0x1818)
//  5. PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD (0x182B, 1B)
//  6. PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD (0x182C, 4B ID_LEVEL_TYPE si < ILT_MAX)
func SendMapModePacketsOnLoginComplete(h *Handler, p *ZonePlayer) {
	if p == nil || p.CurrentMap == nil {
		return
	}
	zMap := p.CurrentMap
	fe := zMap.FieldEntry

	// 1. SubLayer inicial (0x00443721..0x00443786)
	baseSubLayer := SubLayerBase
	if fe != nil {
		baseSubLayer = fe.UsrSubLayer
	}
	if p.HasAbState(0x120) || p.IsGMHidden {
		p.SubLayer = SubLayerAdminHide
	} else if p.HasAbState(0x121) {
		p.SubLayer = SubLayerObserver
	} else if p.SubLayer == 0 {
		p.SubLayer = baseSubLayer
	}

	// 2. ImmortalSec (FieldAttr+0x3F -> AbState 0x123 = 291) (0x0044389C..0x004438DC)
	if fe != nil && fe.ImmortalSec > 0 {
		dur := time.Duration(fe.ImmortalSec) * time.Millisecond
		p.AddAbState(&ActiveAbState{
			ID:        0x123,
			Name:      "StaImmortal",
			Level:     1,
			Duration:  dur,
			ExpiresAt: time.Now().Add(dur),
			IsBuff:    true,
		})
		if p.Client != nil {
			abPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
			abPkt.WriteUint16(p.MapObjectID)
			abPkt.WriteUint32(0x123)
			_ = p.Client.SendPacket(abPkt)
		}
	}

	if p.Client == nil {
		return
	}

	// 3. PROTO_NC_MAP_FIELD_ATTRIBUTE_CMD (0x1827, 4B uint32 FIELD_MAP_TYPE) (so_ply_SendFieldAttribute @ 0x0054AA20)
	attrPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_FIELD_ATTRIBUTE_CMD)
	attrPkt.WriteUint32(uint32(zMap.GetFieldMapType()))
	_ = p.Client.SendPacket(attrPkt)

	// 4. Bloque crítico PvP/PK (re/XelZone.exe @ 0x004440C9..0x00444109):
	// Si so_IsTeamPVPKQ()==1 -> salta a 0x4440FD emitiendo únicamente 0x1828; si no -> evalúa 0x1812 y 0x1818.
	if zMap.IsTeamPVPKQActive() {
		_ = p.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_MAP_KQTEAMBATTLEZONE_ON_CMD))
	} else {
		if zMap.IsFreePKActive() {
			_ = p.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_MAP_FREEPKZONE_ON_CMD))
		}
		if zMap.IsPartyBattleZone() {
			_ = p.Client.SendPacket(protocol.NewPacketWriter(protocol.PROTO_NC_MAP_PARTYBATTLEZONE_ON_CMD))
		}
	}

	// 5. PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD (0x182B, 1B) (so_ply_SendCanUseReviveItem @ 0x005616F0)
	revPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_CAN_USE_REVIVEITEM_CMD)
	if zMap.CanUseReviveItem {
		revPkt.WriteByte(1)
	} else {
		revPkt.WriteByte(0)
	}
	_ = p.Client.SendPacket(revPkt)

	// 6. PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD (0x182C, 4B) (0x004447CA..0x00444824)
	if zMap.IndunLevel < ILT_MAX {
		lvlPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MAP_INDUN_LEVEL_VIEW_CMD)
		lvlPkt.WriteUint32(uint32(zMap.IndunLevel))
		_ = p.Client.SendPacket(lvlPkt)
	}
}

// ApplyDeathExpLoss porta sp_LostExpWhenKilledByMob (0x0042E030) y sp_LostExpWhenKilledByPlayerInPKField (0x0042E130):
//
//	loss = ((nextLvExp - curLvExp) / 100) * uint64(rate) / 1000
//
// con clamp al piso del nivel actual (curLvExp) y protección de DeadlyBlessing.
func ApplyDeathExpLoss(h *Handler, victim *ZonePlayer, killedByPlayer bool) uint64 {
	if victim == nil || victim.Char == nil || victim.CurrentMap == nil || victim.CurrentMap.FieldEntry == nil {
		return 0
	}
	if HasDeadlyBlessing(victim) || victim.ChargedBonuses.NoExpLossOnDeath {
		return 0
	}
	fe := victim.CurrentMap.FieldEntry
	rate := fe.ExpLoss.ByMonster
	if killedByPlayer {
		rate = fe.ExpLoss.ByPlayer
	}
	if rate <= 0 {
		return 0
	}
	var curLvExp, nextLvExp int64
	if h != nil && h.dataStore != nil && h.dataStore.CombatStore != nil {
		lv := int(victim.Char.Level)
		if lv < 1 {
			lv = 1
		}
		curLvExp, nextLvExp = h.dataStore.CombatStore.GetExpProgression(lv)
	}
	if nextLvExp <= curLvExp {
		return 0
	}
	span := uint64(nextLvExp - curLvExp)
	loss := (span / 100) * uint64(rate) / 1000
	if loss == 0 {
		return 0
	}
	curExp := victim.Char.TCharacterState.Exp
	if curExp <= curLvExp {
		return 0
	}
	if uint64(curExp-curLvExp) < loss {
		loss = uint64(curExp - curLvExp)
	}
	victim.Char.TCharacterState.Exp -= int64(loss)
	if victim.Client != nil {
		expPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_EXP_CHANGED_CMD)
		expPkt.WriteUint64(uint64(victim.Char.TCharacterState.Exp))
		expPkt.WriteUint16(0)
		_ = victim.Client.SendPacket(expPkt)
	}
	return loss
}

// ApplyItemDropByKilled evalúa la regla FieldAttr.Combat.ItemDropByKilled (offset +0x61) al morir en campo PK
// y notifica bajas PvP de Guild Tournament (RecordGTKill + GTI) y Guild War (wms_NC_GUILD_ZONE_WAR_KILL_CMD).
func ApplyItemDropByKilled(zMap *ZoneMap, victim, killer *ZonePlayer) bool {
	if zMap != nil && zMap.handler != nil && killer != nil && victim != nil && killer != victim {
		zMap.handler.OnPvPPlayerKilled(zMap, killer, victim)
	}
	if zMap == nil || victim == nil || victim.Char == nil || zMap.FieldEntry == nil {
		return false
	}
	if zMap.FieldEntry.Combat.ItemDropByKilled <= 0 {
		return false
	}
	if HasDeadlyBlessing(victim) {
		return false
	}
	// En el cliente oficial el drop PK aplica a jugadores marcados como PKer con inventario dropeable.
	return victim.IsPKer && killer != nil
}

// selectAoEEnemyPlayers selecciona jugadores enemigos vivos (según CanAttackPlayer / so_mobile_IsEnemy)
// dentro de Area/2 y sector cónico SkillDegree, ordenados por distancia ascendente.
func selectAoEEnemyPlayers(attacker *ZonePlayer, zMap *ZoneMap, casterX, casterY, centerX, centerY int, skill *SkillDef) []*ZonePlayer {
	if attacker == nil || zMap == nil {
		return nil
	}
	radius := 200.0
	if skill != nil && skill.Area > 0 {
		radius = float64(skill.Area) / 2.0
	}
	radiusSq := radius * radius

	useCone := skill != nil && skill.SkillDegree > 0 && skill.SkillDegree < 360
	halfConeRad := 0.0
	dirAngle := 0.0
	if useCone {
		halfConeRad = (float64(skill.SkillDegree) / 2.0) * math.Pi / 180.0
		dirAngle = math.Atan2(float64(centerY-casterY), float64(centerX-casterX))
		if skill.DirectionRotate != 0 {
			dirAngle += float64(skill.DirectionRotate) * math.Pi / 180.0
		}
	}

	type plyDist struct {
		p      *ZonePlayer
		distSq float64
	}
	var candidates []plyDist
	for _, p := range zMap.GetPlayers() {
		if !CanAttackPlayer(attacker, p, zMap) {
			continue
		}
		px, py := p.GetPosition()
		dx := float64(px - centerX)
		dy := float64(py - centerY)
		dSq := dx*dx + dy*dy
		if dSq > radiusSq {
			continue
		}
		if useCone && dSq > 0 {
			ang := math.Atan2(float64(py-casterY), float64(px-casterX))
			diff := math.Abs(ang - dirAngle)
			for diff > math.Pi {
				diff = math.Abs(2*math.Pi - diff)
			}
			if diff > halfConeRad {
				continue
			}
		}
		candidates = append(candidates, plyDist{p: p, distSq: dSq})
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].distSq < candidates[j].distSq
	})

	limit := len(candidates)
	if skill != nil && skill.TargetNumber > 0 && skill.TargetNumber < limit {
		limit = skill.TargetNumber
	}

	out := make([]*ZonePlayer, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, candidates[i].p)
	}
	return out
}

// AreaSkillPlayerHit vincula un jugador enemigo alcanzado por AreaBMP con su multiplicador de píxel (permille).
type AreaSkillPlayerHit struct {
	Player       *ZonePlayer
	RatePermille int
}

// SelectAreaSkillEnemyPlayersWithRates evalúa AreaSkill.shn + AreaBMP/ contra jugadores enemigos (CanAttackPlayer).
func SelectAreaSkillEnemyPlayersWithRates(attacker *ZonePlayer, zMap *ZoneMap, ds *DataStore, casterX, casterY, targetX, targetY int, casterDir uint8, skill *SkillDef, step uint8, extraRotDeg float64) ([]AreaSkillPlayerHit, bool) {
	if attacker == nil || zMap == nil || ds == nil || ds.SkillCatalog == nil || ds.AreaBMP == nil || skill == nil {
		return nil, false
	}
	areaDef := GetAreaSkillInfo(ds.SkillCatalog, skill.InxName, step)
	if areaDef == nil || areaDef.BMPIndex == "" {
		return nil, false
	}
	bmp := ds.AreaBMP.GetBMP(areaDef.BMPIndex)
	if bmp == nil {
		return nil, false
	}
	scanner := NewAreaSkillScanner(areaDef, bmp, float64(casterX), float64(casterY), float64(targetX), float64(targetY), casterDir)
	if scanner == nil {
		return nil, false
	}
	if extraRotDeg != 0 {
		rad := extraRotDeg * math.Pi / 180.0
		c := math.Cos(rad)
		s := math.Sin(rad)
		newCos := scanner.Cos*c - scanner.Sin*s
		newSin := scanner.Sin*c + scanner.Cos*s
		scanner.Cos = newCos
		scanner.Sin = newSin
		scanner.IsDirection = true
	}

	type plyDist struct {
		p      *ZonePlayer
		rate   int
		distSq float64
	}
	var candidates []plyDist
	for _, p := range zMap.GetPlayers() {
		if !CanAttackPlayer(attacker, p, zMap) {
			continue
		}
		px, py := p.GetPosition()
		if hit, rate := scanner.Contains(float64(px), float64(py)); hit {
			dx := float64(px) - scanner.AnchorX
			dy := float64(py) - scanner.AnchorY
			candidates = append(candidates, plyDist{p: p, rate: rate, distSq: dx*dx + dy*dy})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].distSq < candidates[j].distSq
	})

	limit := len(candidates)
	if skill.TargetNumber > 0 && skill.TargetNumber < limit {
		limit = skill.TargetNumber
	}

	out := make([]AreaSkillPlayerHit, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, AreaSkillPlayerHit{Player: candidates[i].p, RatePermille: candidates[i].rate})
	}
	return out, true
}

func init() {
	// &SetPVP / &setpk <on|off|1|0> — paridad Zone.exe AmpersandCommand::ac_SetPVP @ 0x00420230
	registerGMCommand([]string{"setpvp", "setpk"}, gmCommandSpec{
		MinArgs:           1,
		Usage:             "&setpk <on|off|1|0>",
		DefaultAdminLevel: 100,
		Exec: func(ctx *gmContext) error {
			if ctx == nil || ctx.Player == nil || ctx.Player.CurrentMap == nil {
				return fmt.Errorf("no active map")
			}
			arg := strings.ToLower(strings.TrimSpace(ctx.Args[0]))
			var enable bool
			switch arg {
			case "1", "on", "true":
				enable = true
			case "0", "off", "false":
				enable = false
			default:
				return fmt.Errorf("Usage: &setpk <on|off|1|0>")
			}
			ctx.Player.CurrentMap.SetFreePKActive(enable)
			state := "OFF"
			if enable {
				state = "ON"
			}
			ctx.Reply = fmt.Sprintf("[GM] PlayerKill (FreePKZone) %s on map %s", state, ctx.Player.CurrentMap.MapID)
			return nil
		},
	})
}
