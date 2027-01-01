package zone

import (
	"math"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/npc"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// MobSettingEventType identifica el evento oficial de IObserver::Event en Zone.exe (NPCAction::*).
type MobSettingEventType int

const (
	MobSettingEventCycle     MobSettingEventType = 0 // Evaluación periódica (Default / CheckCycleParty / Term)
	MobSettingEventEmotion   MobSettingEventType = 4 // IObserver::Event::Emotion (0x005C2090)
	MobSettingEventAttackMob MobSettingEventType = 8 // IObserver::Event::AttackMob (0x005C2330)
	MobSettingEventDmgAbsorb MobSettingEventType = 9
	MobSettingEventSkill     MobSettingEventType = 10
	MobSettingEventDie       MobSettingEventType = 11
)

// MobSettingEvent transporta el contexto del evento que dispara los triggers de data/MobSetting/*.json.
type MobSettingEvent struct {
	Type      MobSettingEventType
	EmoteID   byte
	SkillName string
	GTITeam   int
	Now       time.Time
}

// mobSettingInteractRange es el radio máximo (en unidades de mapa) para disparar triggers por interacción/emote.
const mobSettingInteractRange = 450.0

// TriggerNearbyMobEmoticon notifica a todos los monstruos cercanos con triggers de MobSetting
// cuando un jugador realiza un emoticon (Zone.exe NPCAction::EmotionCondition::notify @ 0x005C2090).
func (m *ZoneMap) TriggerNearbyMobEmoticon(p *ZonePlayer, emoticonID byte) int {
	if m == nil || p == nil {
		return 0
	}
	px, py := p.GetPosition()
	now := time.Now()
	ev := MobSettingEvent{
		Type:    MobSettingEventEmotion,
		EmoteID: emoticonID,
		Now:     now,
	}
	executed := 0
	for _, mob := range m.GetAllMonsters() {
		if mob == nil {
			continue
		}
		mob.mu.RLock()
		dead := mob.IsDead
		hasTrigs := len(mob.Triggers) > 0
		mx, my := mob.X, mob.Y
		mob.mu.RUnlock()
		if dead || !hasTrigs {
			continue
		}
		if math.Hypot(float64(px-int(mx)), float64(py-int(my))) > mobSettingInteractRange {
			continue
		}
		executed += m.EvaluateMobSettingTriggers(mob, p, ev)
	}
	return executed
}

// EvaluateMobSettingTriggers evalúa los triggers de data/MobSetting/<Entity>.json contra
// data/World/NPC/NPCAction.json (Zone.exe NPCAction::Trigger / doTriggers_) y ejecuta las acciones coincidentes.
func (m *ZoneMap) EvaluateMobSettingTriggers(mob *ZoneMonster, actor *ZonePlayer, ev MobSettingEvent) int {
	if m == nil || mob == nil {
		return 0
	}
	m.mu.RLock()
	ds := m.dataStore
	m.mu.RUnlock()
	if ds == nil || ds.NPCStore == nil {
		return 0
	}

	mob.mu.RLock()
	triggers := mob.Triggers
	mob.mu.RUnlock()
	if len(triggers) == 0 {
		return 0
	}
	if ev.Now.IsZero() {
		ev.Now = time.Now()
	}

	executed := 0
	for _, tr := range triggers {
		cond, okCond := ds.NPCStore.GetConditionByID(int(tr.ConditionID))
		if !okCond {
			continue
		}
		act, okAct := ds.NPCStore.GetActionByID(int(tr.ActionID))
		if !okAct {
			continue
		}
		if !m.matchNPCCondition(mob, actor, cond, ev, ds) {
			continue
		}
		if m.executeNPCAction(mob, actor, act, ev, ds) {
			executed++
		}
	}
	return executed
}

func (m *ZoneMap) matchNPCCondition(mob *ZoneMonster, actor *ZonePlayer, cond npc.NPCCondition, ev MobSettingEvent, ds *DataStore) bool {
	if !m.matchNPCConditionClause(mob, actor, cond.ConditionA, cond.TypeA, int(cond.AX), int(cond.AY), ev, ds) {
		return false
	}
	if cond.ConditionB != "" && !strings.EqualFold(cond.ConditionB, "None") {
		if !m.matchNPCConditionClause(mob, actor, cond.ConditionB, cond.TypeB, int(cond.BX), int(cond.BY), ev, ds) {
			return false
		}
	}
	return true
}

func (m *ZoneMap) matchNPCConditionClause(mob *ZoneMonster, actor *ZonePlayer, kind, typ string, x, y int, ev MobSettingEvent, ds *DataStore) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "none":
		return true
	case "default":
		return ev.Type == MobSettingEventCycle || ev.Type == MobSettingEventAttackMob
	case "emotion":
		// Zone.exe NPCAction::EmotionCondition::notify @ 0x005C2090: event==4 && emoteID==AX
		return ev.Type == MobSettingEventEmotion && int(ev.EmoteID) == x
	case "attackmob":
		// Zone.exe NPCAction::AttackMobCondition::notify @ 0x005C2330: event==8
		return ev.Type == MobSettingEventAttackMob
	case "dmgabsorb":
		return ev.Type == MobSettingEventDmgAbsorb
	case "die":
		return ev.Type == MobSettingEventDie
	case "skill":
		return ev.Type == MobSettingEventSkill && strings.EqualFold(ev.SkillName, typ)
	case "abstate":
		if actor == nil || ds.SkillCatalog == nil {
			return false
		}
		def := ds.SkillCatalog.LookupAbState(typ)
		return def != nil && actor.HasAbState(def.ID)
	case "class":
		if actor == nil || actor.Char == nil {
			return false
		}
		return strings.EqualFold(classIDToName(actor.Char.TCharacter.Class), typ)
	case "lvgap":
		if actor == nil || actor.Char == nil {
			return false
		}
		gap := int(actor.Char.Level) - int(mob.Level)
		if gap < 0 {
			gap = -gap
		}
		return gap >= x && (y <= 0 || gap <= y)
	case "gtiteam":
		return ev.GTITeam == x
	case "checkcycleparty":
		return ev.Type == MobSettingEventCycle
	case "term":
		if mob.SpawnedAt.IsZero() {
			return true
		}
		elapsedMs := int(ev.Now.Sub(mob.SpawnedAt).Milliseconds())
		if x > 0 && elapsedMs < x {
			return false
		}
		if y > 0 && y >= x && elapsedMs > y {
			return false
		}
		return true
	default:
		return false
	}
}

func classIDToName(classID byte) string {
	switch classID {
	case 1, 2, 3, 4, 5:
		return "Fighter"
	case 6, 7, 8, 9, 10:
		return "Cleric"
	case 11, 12, 13, 14, 15:
		return "Archer"
	case 16, 17, 18, 19, 20:
		return "Mage"
	case 21, 22, 23, 24, 25:
		return "Trickster"
	case 26, 27:
		return "Crusader"
	default:
		return ""
	}
}

func (m *ZoneMap) executeNPCAction(mob *ZoneMonster, actor *ZonePlayer, act npc.NPCAction, ev MobSettingEvent, ds *DataStore) bool {
	switch strings.ToLower(strings.TrimSpace(act.ActionIndex)) {
	case "abstate":
		// Zone.exe NPCAction::AbStateAction::exe @ 0x005C0FA0
		if actor == nil || ds.SkillCatalog == nil {
			return false
		}
		def := ds.SkillCatalog.LookupAbState(act.Type)
		if def == nil {
			return false
		}
		keepMs := uint32(60000)
		isBuff := def.DispelIndex != 2
		st := &ActiveAbState{
			ID:        def.ID,
			Name:      def.InxName,
			Level:     1,
			Duration:  time.Duration(keepMs) * time.Millisecond,
			ExpiresAt: ev.Now.Add(time.Duration(keepMs) * time.Millisecond),
			IsBuff:    isBuff,
			IsDebuff:  !isBuff,
		}
		actor.AddAbState(st)
		actor.RecalculateAbStateStats()
		if m.grid != nil && actor.Char != nil {
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
			pw.WriteUint16(actor.MapObjectID)
			pw.WriteUint16(def.ID)
			pw.WriteUint32(keepMs)
			m.grid.BroadcastAOI(pw, actor.Char.XPos, actor.Char.YPos, 0)
		}
		return true

	case "dispell":
		// Zone.exe NPCAction::DispelAction::exe @ 0x005C0F30
		if actor == nil || ds.SkillCatalog == nil {
			return false
		}
		def := ds.SkillCatalog.LookupAbState(act.Type)
		if def == nil {
			return false
		}
		if !actor.HasAbState(def.ID) {
			return true
		}
		actor.RemoveAbState(def.ID)
		actor.RecalculateAbStateStats()
		if m.grid != nil && actor.Char != nil {
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			pw.WriteUint16(actor.MapObjectID)
			pw.WriteUint32(uint32(def.ID))
			m.grid.BroadcastAOI(pw, actor.Char.XPos, actor.Char.YPos, 0)
		}
		return true

	case "restorerate":
		if actor == nil || actor.Char == nil || act.X <= 0 {
			return false
		}
		switch strings.ToUpper(strings.TrimSpace(act.Type)) {
		case "HP":
			add := (actor.MaxHP * int(act.X)) / 1000
			actor.Char.CurHP += add
			if actor.Char.CurHP > actor.MaxHP {
				actor.Char.CurHP = actor.MaxHP
			}
		case "SP":
			add := (actor.MaxSP * int(act.X)) / 1000
			actor.Char.CurSP += add
			if actor.Char.CurSP > actor.MaxSP {
				actor.Char.CurSP = actor.MaxSP
			}
		}
		return true

	case "die":
		mob.mu.Lock()
		mob.CurHP = 0
		mob.IsDead = true
		mob.mu.Unlock()
		m.NotifyMonsterDeathAt(mob, actor, ev.Now)
		return true

	case "emotion":
		if m.grid != nil {
			mx, my := mob.GetPosition()
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONEEMOTICON_CMD)
			pw.WriteUint16(mob.Handle)
			pw.WriteByte(byte(act.X))
			m.grid.BroadcastAOI(pw, mx, my, 0)
		}
		return true

	case "notice":
		// NPCAction.json Notice (act.Type = "Totem01".."Totem04","Boar"): resolver texto en Script/Misc o emitir aviso en AOI
		msg := act.Type
		if ds != nil && ds.Script != nil {
			if s, ok := ds.Script.Get("Event", act.Type); ok && s != "" {
				msg = s
			} else if s, ok := ds.Script.Get("Scenario", act.Type); ok && s != "" {
				msg = s
			} else if s, ok := ds.Script.Get("MenuString", act.Type); ok && s != "" {
				msg = s
			}
		}
		if msg != "" && m.grid != nil {
			mx, my := mob.GetPosition()
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONECHAT_CMD)
			pw.WriteByte(0)
			pw.WriteUint16(mob.Handle)
			if len(msg) > 250 {
				msg = msg[:250]
			}
			pw.WriteByte(byte(len(msg)))
			pw.WriteByte(0x02)
			pw.WriteByte(0)
			pw.WriteByte(0)
			pw.WriteString(msg, len(msg))
			m.grid.BroadcastAOI(pw, mx, my, 0)
		}
		return true

	case "link":
		if actor != nil && m.handler != nil && act.Type != "" && act.Type != "-" {
			m.handler.triggerGateWarp(actor, act.Type)
			return true
		}
		return false

	case "skill":
		if act.Type == "" || act.Type == "-" {
			return false
		}
		m.EvaluateMobSettingTriggers(mob, actor, MobSettingEvent{
			Type:      MobSettingEventSkill,
			SkillName: act.Type,
			Now:       ev.Now,
		})
		if actor != nil && m.handler != nil && ds != nil && ds.MobCatalog != nil {
			if sdef := ds.MobCatalog.SkillsByInx[strings.ToLower(act.Type)]; sdef != nil && sdef.StaName != "" && sdef.StaName != "-" {
				if abID, dur, def, sub, ok := m.handler.resolveAbStateInfo(sdef.StaName, sdef.StaStrength); ok {
					m.handler.applyOneAbStateToPlayer(actor, abID, sdef.StaName, sdef.StaStrength, dur, def != nil && def.DispelIndex != 2, sub)
				}
			}
		}
		return true

	case "gtieffect":
		if m.grid != nil {
			mx, my := mob.GetPosition()
			effID := uint32(act.X)
			if effID == 0 {
				effID = uint32(act.ID)
			}
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_OBJECT_EFFECT_CMD)
			pw.WriteUint16(mob.Handle)
			pw.WriteUint32(effID)
			m.grid.BroadcastAOI(pw, mx, my, 0)
			return true
		}
		return false

	case "dmgabsorb":
		mob.mu.Lock()
		if act.X > 0 {
			mob.CurHP += int(act.X)
			if mob.CurHP > mob.MaxHP {
				mob.CurHP = mob.MaxHP
			}
		}
		mob.mu.Unlock()
		return true

	case "calllua":
		mob.mu.RLock()
		fn := mob.AIScriptFunc
		mob.mu.RUnlock()
		if fn != "" {
			return m.RunMobBehaviorLua(mob, fn)
		}
		return false

	case "ball":
		// Zone.exe NPCAction::BallAction::exe: empuja la pelota alejándola del atacante
		if actor == nil {
			return false
		}
		mx, my := mob.GetPosition()
		px, py := actor.GetPosition()
		dx := float64(mx - px)
		dy := float64(my - py)
		d := math.Hypot(dx, dy)
		if d < 1 {
			dx, dy, d = 1, 0, 1
		}
		kickDist := 250.0
		nx := int32(math.Round(float64(mx) + (dx/d)*kickDist))
		ny := int32(math.Round(float64(my) + (dy/d)*kickDist))
		if m.IsPositionWalkable(float64(nx), float64(ny)) {
			speed := mob.RunSpeed
			if speed == 0 {
				speed = 200
			}
			m.moveMonsterStep(mob, nx, ny, speed, true)
		}
		return true

	default:
		return false
	}
}
