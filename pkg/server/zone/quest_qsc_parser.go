package zone

import (
	"encoding/binary"
	"strconv"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// QuestScriptSession mantiene el estado de ejecución paso-a-paso de un script QSC
// (replica CQuestParserScript::ParserStart @ 0x00639650 + CQuestZone::QuestNext @ 0x005BDEF0).
type QuestScriptSession struct {
	QuestID uint16
	Lines   []string
	Labels  map[string]int
	PC      int
	LastCmd uint32
}

// ParseQuestQSC compila el texto QSC de QuestData.shn (ScriptStart/Doing/End) o QuestScript.shn.
func ParseQuestQSC(questID uint16, script string) *QuestScriptSession {
	rawLines := strings.Split(strings.ReplaceAll(script, "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(rawLines))
	labels := make(map[string]int)
	for _, rl := range rawLines {
		trimmed := strings.TrimSpace(strings.TrimRight(rl, "\x00"))
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.HasSuffix(trimmed, ":") {
			lbl := strings.ToUpper(strings.TrimSuffix(trimmed, ":"))
			labels[lbl] = len(lines)
			continue
		}
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "MARK") && !strings.Contains(upper, " ") {
			labels[upper] = len(lines)
			continue
		}
		lines = append(lines, trimmed)
	}
	return &QuestScriptSession{
		QuestID: questID,
		Lines:   lines,
		Labels:  labels,
		PC:      0,
	}
}

// StartQuestQSC inicia una sesión QSC para el jugador y emite el primer comando interactivo (0x4401).
func (h *Handler) StartQuestQSC(player *ZonePlayer, questID uint16, script string) bool {
	if player == nil || strings.TrimSpace(script) == "" {
		return false
	}
	sess := ParseQuestQSC(questID, script)
	if len(sess.Lines) == 0 {
		return false
	}
	player.ActiveQSC = sess
	return h.AdvanceQuestQSC(player, 1)
}

// AdvanceQuestQSC avanza la máquina de estados QSC aplicando lastResult y emite PROTO_NC_QUEST_SCRIPT_CMD_REQ (0x4401).
// Retorna true si emitió un paso interactivo o completó/aceptó la misión; false si terminó en END sin acción pendiente.
func (h *Handler) AdvanceQuestQSC(player *ZonePlayer, lastResult uint32) bool {
	if player == nil || player.ActiveQSC == nil {
		return false
	}
	sess := player.ActiveQSC
	for steps := 0; steps < 64 && sess.PC < len(sess.Lines); steps++ {
		line := sess.Lines[sess.PC]
		sess.PC++
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		op := strings.ToUpper(fields[0])
		switch op {
		case "END":
			player.ActiveQSC = nil
			return false
		case "GOTO":
			if len(fields) >= 2 {
				if dst, ok := sess.Labels[strings.ToUpper(fields[1])]; ok {
					sess.PC = dst
				}
			}
		case "IF":
			// Formato oficial: IF RESULT == <val> GOTO <LABEL>
			if len(fields) >= 6 && strings.EqualFold(fields[1], "RESULT") && fields[2] == "==" && strings.EqualFold(fields[4], "GOTO") {
				want, err := strconv.ParseUint(fields[3], 10, 32)
				if err == nil && uint32(want) == lastResult {
					if dst, ok := sess.Labels[strings.ToUpper(fields[5])]; ok {
						sess.PC = dst
					}
				}
			}
		case "SAY":
			// Formato oficial: SAY <dialogID> <NPC|ME>
			var dlgID uint32
			if len(fields) >= 2 {
				if v, err := strconv.ParseUint(fields[1], 10, 32); err == nil {
					dlgID = uint32(v)
				}
			}
			isMe := byte(0)
			if len(fields) >= 3 && strings.EqualFold(fields[2], "ME") {
				isMe = 1
			}
			sess.LastCmd = qscSay
			h.emitQSCCommand(player, sess.QuestID, qscSay, isMe, dlgID)
			return true
		case "SCENARIO":
			var scenID uint16
			if len(fields) >= 2 {
				if v, err := strconv.ParseUint(fields[1], 10, 16); err == nil {
					scenID = uint16(v)
				}
			}
			sess.LastCmd = qscScenario
			h.SendQuestScenarioRun(player, scenID)
			return true
		case "ACCEPT":
			sess.LastCmd = qscAccept
			_ = h.startQuestForPlayer(player, sess.QuestID, player.OpenNPCMobID)
			h.emitQSCCommand(player, sess.QuestID, qscAccept, 0, uint32(sess.QuestID))
			return true
		case "CANCEL":
			sess.LastCmd = qscCancel
			h.emitQSCCommand(player, sess.QuestID, qscCancel, 0, uint32(sess.QuestID))
			player.ActiveQSC = nil
			return true
		case "PROGRESS":
			sess.LastCmd = qscProgress
			h.emitQSCCommand(player, sess.QuestID, qscProgress, 0, uint32(sess.QuestID))
			return true
		case "FAILED":
			sess.LastCmd = qscFailed
			h.emitQSCCommand(player, sess.QuestID, qscFailed, 0, uint32(sess.QuestID))
			player.ActiveQSC = nil
			return true
		case "DONE":
			sess.LastCmd = qscDone
			player.ActiveQSC = nil
			qCat := h.getQuestCatalog()
			if qCat != nil {
				if qDef := qCat.GetQuest(sess.QuestID); qDef != nil {
					if active := h.getActiveDoingQuest(player.Char.ID, sess.QuestID); active != nil && h.canCompleteQuest(player, qDef, active) {
						h.completeQuestWithRewards(player, qDef, active, 0)
						return true
					}
				}
			}
			h.emitQSCCommand(player, sess.QuestID, qscDone, 0, uint32(sess.QuestID))
			return true
		case "LINK":
			if len(fields) >= 2 {
				sess.LastCmd = qscLink
				h.triggerGateWarp(player, fields[1])
				player.ActiveQSC = nil
				return true
			}
		}
	}
	player.ActiveQSC = nil
	return false
}

func (h *Handler) emitQSCCommand(player *ZonePlayer, questID uint16, cmd uint32, isPigeon byte, arg uint32) {
	if player == nil || player.Client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_QUEST_SCRIPT_CMD_REQ)
	pw.WriteUint16(questID)
	var data [4]byte
	binary.LittleEndian.PutUint32(data[0:4], arg)
	writeStructQSC(pw, cmd, isPigeon, data[:])
	_ = player.Client.SendPacket(pw)
}

// CheckDailyQuestReset verifica si cambió el día UTC y notifica PROTO_NC_QUEST_RESET_TIME_CLIENT_CMD (0x441E)
// a todos los jugadores conectados (reemplaza el broadcast S2S 0x441C/0x441D de WorldManager).
func (h *Handler) CheckDailyQuestReset(now time.Time) int {
	if h == nil {
		return 0
	}
	dayKey := now.UTC().Format("2006-01-02")
	h.mu.Lock()
	if h.lastQuestResetDay == "" {
		h.lastQuestResetDay = dayKey
		h.mu.Unlock()
		return 0
	}
	if h.lastQuestResetDay == dayKey {
		h.mu.Unlock()
		return 0
	}
	h.lastQuestResetDay = dayKey
	players := make([]*ZonePlayer, 0, len(h.players))
	for _, p := range h.players {
		if p != nil && p.Client != nil {
			players = append(players, p)
		}
	}
	h.mu.Unlock()

	resetUnix := uint64(now.UTC().Unix())
	for _, p := range players {
		h.SendQuestResetTimeClient(p, resetUnix)
	}
	return len(players)
}
