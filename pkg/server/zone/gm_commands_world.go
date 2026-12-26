package zone

import (
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func init() {
	registerGMCommand([]string{"killallmob"}, gmCommandSpec{
		Usage: "&killallmob",
		Exec: func(ctx *gmContext) error {
			zm := ctx.Player.CurrentMap
			if zm == nil {
				return errors.New("[GM] No active map.")
			}
			// Paridad con Zone.exe AmpersandCommand::ac_killallmob @ 0x0041D3C0 ->
			// ShinePlayer::sp_KillAllMob @ 0x0055E460 (functor @ 0x0055E190):
			// Mata cada mob vivo normalmente (emitiendo PROTO_NC_BAT_REALLYKILL_CMD 0x244A
			// para la animación de muerte y NotifyMonsterDeath para limpieza de cadáver + respawn).
			// No borrar de zm.mobs para que el game loop pueda hacer respawn.
			zm.mu.RLock()
			alive := make([]*ZoneMonster, 0, len(zm.mobs))
			for _, mob := range zm.mobs {
				if mob != nil {
					alive = append(alive, mob)
				}
			}
			zm.mu.RUnlock()

			killed := 0
			for _, mob := range alive {
				if killMonsterByGM(zm, mob, ctx.Player) {
					killed++
				}
			}
			ctx.Int1 = killed
			ctx.Reply = fmt.Sprintf("[GM] Killed %d monsters on %s", killed, zm.Name)
			return nil
		},
	})

	registerGMCommand([]string{"mobbreed"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&mobbreed <mobID|InxName> [count 1-20]",
		Exec: func(ctx *gmContext) error {
			if ctx.Player.CurrentMap == nil {
				return errors.New("[GM] No active map.")
			}
			arg := strings.TrimSpace(ctx.Args[0])
			var tmpl *MobTemplate
			var mobID int
			if id, err := strconv.Atoi(arg); err == nil {
				if id < 0 {
					return errors.New("Invalid mobID.")
				}
				mobID = id
				if ctx.Handler.dataStore != nil && ctx.Handler.dataStore.MobCatalog != nil {
					tmpl = ctx.Handler.dataStore.MobCatalog.ByID[uint16(mobID)]
				}
				if tmpl == nil {
					tmpl = &MobTemplate{
						ID:    uint16(mobID),
						Name:  fmt.Sprintf("Mob%d", mobID),
						Level: 1,
						MaxHP: 100,
					}
				}
			} else {
				if ctx.Handler.dataStore != nil && ctx.Handler.dataStore.MobCatalog != nil {
					low := strings.ToLower(arg)
					tmpl = ctx.Handler.dataStore.MobCatalog.ByInx[low]
					if tmpl == nil {
						for _, cand := range ctx.Handler.dataStore.MobCatalog.ByID {
							if cand != nil && strings.EqualFold(cand.Name, arg) {
								tmpl = cand
								break
							}
						}
					}
				}
				if tmpl == nil {
					return fmt.Errorf("Mob '%s' not found.", arg)
				}
				mobID = int(tmpl.ID)
			}
			count := 1
			if len(ctx.Args) >= 2 {
				if c, err := strconv.Atoi(ctx.Args[1]); err == nil && c > 0 && c <= 20 {
					count = c
				}
			}
			ctx.TargetID = mobID
			ctx.Int1 = count
			for i := 0; i < count; i++ {
				_ = ctx.Player.CurrentMap.SpawnMobFromTemplate(tmpl, int32(ctx.Player.Char.XPos), int32(ctx.Player.Char.YPos), 0, "", -1, true)
			}
			label := tmpl.InxName
			if label == "" {
				label = tmpl.Name
			}
			ctx.Reply = fmt.Sprintf("[GM] Spawned %s (ID=%d) x%d", label, mobID, count)
			return nil
		},
	})

	registerGMCommand([]string{"gmchat"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&gmchat <message>",
		Exec: func(ctx *gmContext) error {
			msg := strings.Join(ctx.Args, " ")
			ctx.Handler.DispatchWMS("wms_NC_CT_CHARTTING_CMD", map[string]interface{}{
				"sender":  ctx.Player.Char.Name,
				"message": msg,
			})
			ctx.Reply = fmt.Sprintf("[GMChat] %s", msg)
			return nil
		},
	})

	registerGMCommand([]string{"mfind"}, gmCommandSpec{
		Usage: "&mfind [mobID|name]",
		Exec: func(ctx *gmContext) error {
			ctx.Reply, ctx.Int1 = ctx.Handler.gmFindMob(ctx.Player, ctx.Args)
			return nil
		},
	})

	registerGMCommand([]string{"expbonus", "itembonus", "fieldbonus"}, gmCommandSpec{
		Usage: "&expbonus [rate%]",
		Exec: func(ctx *gmContext) error {
			ctx.Reply, ctx.Int1 = ctx.Handler.gmUpdateBonusRate(ctx.Cmd, ctx.Player, ctx.Args)
			return nil
		},
	})

	registerGMCommand([]string{"distribute", "mobdist"}, gmCommandSpec{
		Usage: "&distribute",
		Exec: func(ctx *gmContext) error {
			ctx.Reply, ctx.Int1 = ctx.Handler.gmMapDistribution(ctx.Player)
			return nil
		},
	})

	registerGMCommand([]string{"performance"}, gmCommandSpec{
		Usage: "&performance [map [mapName] | server]",
		Exec: func(ctx *gmContext) error {
			reply, metric, err := ctx.Handler.gmPerformanceInfo(ctx.Player, ctx.Args)
			if err != nil {
				return err
			}
			ctx.Reply = reply
			ctx.Int1 = metric
			return nil
		},
	})

	registerGMCommand([]string{"dist"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&dist <x> <y> | <charName>",
		Exec: func(ctx *gmContext) error {
			ctx.Reply, ctx.Int1 = ctx.Handler.gmDistance(ctx.Player, ctx.Args)
			return nil
		},
	})

	registerGMCommand([]string{"scrint"}, gmCommandSpec{
		Usage: "&scrint",
		Exec: func(ctx *gmContext) error {
			ctx.Reply, ctx.Int1 = ctx.Handler.gmScriptOrTimer(ctx.Cmd, ctx.Player, ctx.Args)
			return nil
		},
	})

	registerGMCommand([]string{"timer"}, gmCommandSpec{
		Usage: "&timer [seconds]",
		Exec: func(ctx *gmContext) error {
			ctx.Reply, ctx.Int1 = ctx.Handler.gmScriptOrTimer(ctx.Cmd, ctx.Player, ctx.Args)
			return nil
		},
	})

	registerGMCommand([]string{"oxblock"}, gmCommandSpec{
		Usage: "&oxblock",
		Exec: func(ctx *gmContext) error {
			globalGMState.mu.Lock()
			globalGMState.oxBlocked = !globalGMState.oxBlocked
			state := globalGMState.oxBlocked
			globalGMState.mu.Unlock()
			ctx.Int1 = boolToInt(state)
			ctx.Reply = fmt.Sprintf("[GM] OXBlock toggled=%v", state)
			return nil
		},
	})

	registerGMCommand([]string{"staticdamage"}, gmCommandSpec{
		Usage: "&staticdamage <amount|0=off>",
		Exec: func(ctx *gmContext) error {
			// Paridad con Zone.exe AmpersandCommand::ac_staticdamage @ 0x0041DFD0:
			// Sin argumento o <= 0 desactiva el daño fijo (m_StaticDamage = 0).
			// Con argumento > 0 fija el daño exacto de todos los ataques y skills del GM.
			dmg := 0
			if len(ctx.Args) >= 1 {
				v, err := strconv.Atoi(ctx.Args[0])
				if err != nil {
					return errors.New("Usage: &staticdamage <amount|0>")
				}
				if v > 0 {
					dmg = v
				}
			}
			setGMStaticDamage(ctx.Player.Char.ID, dmg)
			ctx.Int1 = dmg
			if dmg == 0 {
				ctx.Reply = "[GM] StaticDamage disabled"
			} else {
				ctx.Reply = fmt.Sprintf("[GM] StaticDamage set to %d", dmg)
			}
			return nil
		},
	})

	registerGMCommand([]string{"critical"}, gmCommandSpec{
		Usage: "&critical <true|false>",
		Exec: func(ctx *gmContext) error {
			if len(ctx.Args) < 1 {
				return errors.New("Usage: &critical <true|false>")
			}
			var enabled bool
			switch strings.ToLower(strings.TrimSpace(ctx.Args[0])) {
			case "true", "1", "on":
				enabled = true
			case "false", "0", "off":
				enabled = false
			default:
				return errors.New("Usage: &critical <true|false>")
			}
			setGMForceCritical(ctx.Player.Char.ID, enabled)
			ctx.Int1 = boolToInt(enabled)
			ctx.Reply = fmt.Sprintf("[GM] ForceCritical: %v", enabled)
			return nil
		},
	})

	registerGMCommand([]string{"deathaura"}, gmCommandSpec{
		Usage: "&deathaura",
		Exec: func(ctx *gmContext) error {
			ctx.Int1, ctx.Reply = toggleGMPlayerFlag(ctx.Player.Char.ID, globalGMState.deathAura, "DeathAura")
			if ctx.Int1 == 1 && ctx.Player.CurrentMap != nil {
				zm := ctx.Player.CurrentMap
				zm.mu.RLock()
				candidates := make([]*ZoneMonster, 0, len(zm.mobs))
				for _, m := range zm.mobs {
					if m != nil {
						candidates = append(candidates, m)
					}
				}
				zm.mu.RUnlock()

				killed := 0
				for _, m := range candidates {
					mx, my := m.GetPosition()
					dx := float64(mx) - float64(ctx.Player.Char.XPos)
					dy := float64(my) - float64(ctx.Player.Char.YPos)
					if math.Hypot(dx, dy) <= 500 && killMonsterByGM(zm, m, ctx.Player) {
						killed++
					}
				}
				ctx.Int1 = killed
				ctx.Reply = fmt.Sprintf("[GM] DeathAura enabled (killed %d nearby mobs)", killed)
			}
			return nil
		},
	})

	registerGMCommand([]string{"partyinfo"}, gmCommandSpec{
		Usage: "&partyinfo [charName]",
		Exec: func(ctx *gmContext) error {
			targetName := ctx.Player.Char.Name
			if len(ctx.Args) >= 1 {
				targetName = ctx.Args[0]
			}
			ctx.Handler.DispatchWMS("wms_NC_PARTY_INFORM_REQ", map[string]interface{}{
				"requester": ctx.Player.Char.Name,
				"target":    targetName,
			})
			ctx.Reply = fmt.Sprintf("[GM] Requested PartyInfo for '%s'", targetName)
			return nil
		},
	})

	registerGMCommand([]string{"propose", "proposeres", "weddingreset", "reserve", "enterready", "enter"}, gmCommandSpec{
		Usage: "&propose [args]",
		Exec: func(ctx *gmContext) error {
			ctx.Handler.DispatchWMS("wms_NC_WEDDING_GM_CMD", map[string]interface{}{
				"cmd":  ctx.Cmd,
				"char": ctx.Player.Char.Name,
				"args": strings.Join(ctx.Args, " "),
			})
			ctx.Reply = fmt.Sprintf("[GM] Dispatched wedding command '%s'", ctx.Cmd)
			return nil
		},
	})
}

func (h *Handler) gmFindMob(player *ZonePlayer, args []string) (string, int) {
	if player.CurrentMap == nil {
		return "[GM] No active map.", 0
	}
	query := ""
	if len(args) > 0 {
		query = strings.ToLower(strings.TrimSpace(args[0]))
	}
	mobs := player.CurrentMap.GetAllMonsters()
	matches := make([]string, 0, 5)
	count := 0
	for _, m := range mobs {
		if m == nil || m.CurHP <= 0 {
			continue
		}
		idStr := strconv.Itoa(int(m.MobID))
		if query != "" && idStr != query && !strings.Contains(strings.ToLower(m.Name), query) && !strings.Contains(strings.ToLower(m.InxName), query) {
			continue
		}
		count++
		if len(matches) < 4 {
			mx, my := m.GetPosition()
			matches = append(matches, fmt.Sprintf("%s#%d@(%d,%d)", m.InxName, m.Handle, mx, my))
		}
	}
	if count == 0 {
		return fmt.Sprintf("[GM] mfind '%s': 0 mobs found on %s", query, player.CurrentMap.MapID), 0
	}
	return fmt.Sprintf("[GM] mfind (%d total): %s", count, strings.Join(matches, ", ")), count
}

func (h *Handler) gmUpdateBonusRate(cmd string, player *ZonePlayer, args []string) (string, int) {
	globalGMState.mu.Lock()
	defer globalGMState.mu.Unlock()
	mapID := ""
	if player.CurrentMap != nil {
		mapID = player.CurrentMap.MapID
	}
	if len(args) == 0 {
		switch cmd {
		case "expbonus":
			return fmt.Sprintf("[GM] ExpBonus=%d%%", globalGMState.expBonus), globalGMState.expBonus
		case "itembonus":
			return fmt.Sprintf("[GM] ItemBonus=%d%%", globalGMState.itemBonus), globalGMState.itemBonus
		default:
			cur := globalGMState.fieldBonus[mapID]
			return fmt.Sprintf("[GM] FieldBonus(%s)=%d%%", mapID, cur), cur
		}
	}
	rate, err := strconv.Atoi(args[0])
	if err != nil || rate < 0 || rate > 10000 {
		return fmt.Sprintf("[GM] Invalid bonus rate for %s", cmd), 0
	}
	switch cmd {
	case "expbonus":
		globalGMState.expBonus = rate
	case "itembonus":
		globalGMState.itemBonus = rate
	default:
		globalGMState.fieldBonus[mapID] = rate
	}
	return fmt.Sprintf("[GM] %s set to %d%%", cmd, rate), rate
}

func (h *Handler) gmMapDistribution(player *ZonePlayer) (string, int) {
	if player.CurrentMap == nil {
		return "[GM] No active map.", 0
	}
	mobs := player.CurrentMap.GetAllMonsters()
	alive := 0
	for _, m := range mobs {
		if m != nil && m.CurHP > 0 {
			alive++
		}
	}
	players := len(player.CurrentMap.GetPlayers())
	mapName := player.CurrentMap.Name
	if mapName == "" {
		mapName = player.CurrentMap.MapID
	}
	return fmt.Sprintf("Distribute: %s - Players [%d] - Mobs Alive [%d] - Mobs [%d]", mapName, players, alive, len(mobs)), alive
}

func formatRAMBytes(b uint64) string {
	if b == 0 {
		return "offline"
	}
	const gb = 1024 * 1024 * 1024
	const mb = 1024 * 1024
	if b >= gb {
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	}
	return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
}

func parseDigitsUint64(s string) uint64 {
	var v uint64
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			v = v*10 + uint64(s[i]-'0')
		}
	}
	return v
}

// queryServiceProcessRAM consulta la memoria residente (Working Set / RSS) de LoginService, WorldService, ZoneService y MySQL.
func queryServiceProcessRAM() (loginBytes, worldBytes, zoneBytes, mysqlBytes uint64) {
	if runtime.GOOS == "windows" {
		out, err := exec.Command("tasklist", "/FO", "CSV", "/NH").Output()
		if err == nil {
			r := csv.NewReader(strings.NewReader(string(out)))
			r.FieldsPerRecord = -1
			if records, csvErr := r.ReadAll(); csvErr == nil {
				for _, rec := range records {
					if len(rec) < 5 {
						continue
					}
					name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(rec[0]), ".exe"))
					kb := parseDigitsUint64(rec[4])
					bytesVal := kb * 1024
					switch name {
					case "loginservice":
						loginBytes += bytesVal
					case "worldservice":
						worldBytes += bytesVal
					case "zoneservice":
						zoneBytes += bytesVal
					case "mysqld", "mariadbd":
						mysqlBytes += bytesVal
					}
				}
			}
		}
	} else {
		out, err := exec.Command("ps", "-eo", "comm,rss").Output()
		if err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				fields := strings.Fields(line)
				if len(fields) < 2 {
					continue
				}
				name := strings.ToLower(strings.TrimSpace(fields[0]))
				kb := parseDigitsUint64(fields[1])
				bytesVal := kb * 1024
				switch name {
				case "loginservice":
					loginBytes += bytesVal
				case "worldservice":
					worldBytes += bytesVal
				case "zoneservice":
					zoneBytes += bytesVal
				case "mysqld", "mariadbd":
					mysqlBytes += bytesVal
				}
			}
		}
	}
	// Si ZoneService corre bajo go run / go test (nombre de proceso distinto), reportar Sys de runtime.MemStats
	if zoneBytes == 0 {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		zoneBytes = ms.Sys
	}
	return loginBytes, worldBytes, zoneBytes, mysqlBytes
}

func (h *Handler) gmTotalPlayers() int {
	h.mu.RLock()
	totalPlayers := len(h.players)
	h.mu.RUnlock()
	if totalPlayers == 0 && h.mapManager != nil {
		for _, m := range h.mapManager.GetAllMaps() {
			if m != nil {
				totalPlayers += len(m.GetPlayers())
			}
		}
	}
	return totalPlayers
}

func (h *Handler) gmMySQLPingAndStats() (pingStr string, stats sql.DBStats, connected bool) {
	type dbProvider interface {
		DB() *sql.DB
	}
	prov, ok := h.charRepo.(dbProvider)
	if !ok || prov == nil || prov.DB() == nil {
		return "N/A", sql.DBStats{}, false
	}
	db := prov.DB()
	start := time.Now()
	pingErr := db.Ping()
	pingMs := float64(time.Since(start).Microseconds()) / 1000.0
	if pingErr != nil {
		return "ERR", db.Stats(), true
	}
	return fmt.Sprintf("%.2fms", pingMs), db.Stats(), true
}

func (h *Handler) gmMySQLPerfLine(mysqlRAM uint64) string {
	pingStr, st, connected := h.gmMySQLPingAndStats()
	if !connected {
		return fmt.Sprintf("DB: MySQL [memory/offline] - RAM [%s]", formatRAMBytes(mysqlRAM))
	}
	return fmt.Sprintf("DB: MySQL [Ping %s] - Pool [%d/%d (InUse:%d Idle:%d Wait:%d)] - RAM [%s]",
		pingStr, st.OpenConnections, st.MaxOpenConnections, st.InUse, st.Idle, st.WaitCount, formatRAMBytes(mysqlRAM))
}

func (h *Handler) gmPerformanceInfo(player *ZonePlayer, args []string) (string, int, error) {
	// 1. Default (&performance sin argumentos): resumen global (RAM total 3 servicios + DB, Players, Ping DB)
	if len(args) == 0 {
		totalPlayers := h.gmTotalPlayers()
		loginRAM, worldRAM, zoneRAM, mysqlRAM := queryServiceProcessRAM()
		totalRAM := loginRAM + worldRAM + zoneRAM + mysqlRAM
		pingStr, _, _ := h.gmMySQLPingAndStats()
		return fmt.Sprintf("Performance: RAM [%s] - Players [%d] - Ping [%s]",
			formatRAMBytes(totalRAM), totalPlayers, pingStr), totalPlayers, nil
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))

	// 2. &performance server: desglose completo en 3 líneas
	if sub == "server" {
		g := runtime.NumGoroutine()
		totalPlayers := h.gmTotalPlayers()

		loginRAM, worldRAM, zoneRAM, mysqlRAM := queryServiceProcessRAM()
		totalRAM := loginRAM + worldRAM + zoneRAM

		line1 := fmt.Sprintf("Performance: Go [%d] - RAM [%s] - Players [%d]",
			g, formatRAMBytes(totalRAM), totalPlayers)
		line2 := fmt.Sprintf("RAM: LoginService [%s] - WorldService [%s] - ZoneService [%s]",
			formatRAMBytes(loginRAM), formatRAMBytes(worldRAM), formatRAMBytes(zoneRAM))
		line3 := h.gmMySQLPerfLine(mysqlRAM)

		// Enviar 3 notices consecutivos (gm_registry envía ctx.Reply como el 3er notice)
		h.sendPlayerNotice(player, line1)
		h.sendPlayerNotice(player, line2)
		return line3, g, nil
	}

	// 3. &performance map [mapName]: datos del mapa actual o del mapa indicado
	if sub == "map" {
		targetMap := player.CurrentMap
		if len(args) >= 2 && strings.TrimSpace(args[1]) != "" {
			wanted := strings.TrimSpace(args[1])
			targetMap = nil
			if h.mapManager != nil {
				for _, m := range h.mapManager.GetAllMaps() {
					if m != nil && (strings.EqualFold(m.MapID, wanted) || strings.EqualFold(m.Name, wanted)) {
						targetMap = m
						break
					}
				}
			}
			if targetMap == nil {
				return "", 0, fmt.Errorf("Map '%s' is not loaded.", wanted)
			}
		}

		players, mobs, npcs := 0, 0, 0
		mapID := "none"
		if targetMap != nil {
			mapID = targetMap.MapID
			players = len(targetMap.GetPlayers())
			mobs = len(targetMap.GetAllMonsters())
			npcs = len(targetMap.GetAllNPCs())
		}
		return fmt.Sprintf("Performance: Map [%s] - Players [%d] - Mobs [%d] - NPC [%d]",
			mapID, players, mobs, npcs), players, nil
	}

	return "", 0, errors.New("Usage: &performance [map [mapName] | server]")
}

func (h *Handler) gmDistance(player *ZonePlayer, args []string) (string, int) {
	if len(args) >= 2 {
		tx, ex := strconv.ParseFloat(args[0], 64)
		ty, ey := strconv.ParseFloat(args[1], 64)
		if ex == nil && ey == nil {
			d := math.Hypot(tx-float64(player.Char.XPos), ty-float64(player.Char.YPos))
			return fmt.Sprintf("[GM] Dist to (%.0f,%.0f) = %.2f", tx, ty, d), int(d)
		}
	}
	if len(args) == 1 {
		if tp, ok := h.GetPlayerByName(args[0]); ok && tp != nil && tp.Char != nil {
			d := math.Hypot(float64(tp.Char.XPos)-float64(player.Char.XPos), float64(tp.Char.YPos)-float64(player.Char.YPos))
			return fmt.Sprintf("[GM] Dist to %s = %.2f", tp.Char.Name, d), int(d)
		}
	}
	return "Usage: &dist <x> <y> | <charName>", 0
}

func (h *Handler) gmScriptOrTimer(cmd string, player *ZonePlayer, args []string) (string, int) {
	if cmd == "scrint" {
		globalGMState.mu.Lock()
		globalGMState.scriptPaused = !globalGMState.scriptPaused
		st := globalGMState.scriptPaused
		globalGMState.mu.Unlock()
		return fmt.Sprintf("[GM] ScriptInterrupt paused=%v", st), boolToInt(st)
	}
	// Paridad 1:1 con Zone.exe AmpersandCommand::ac_Timer @ 0x0041AD10:
	// Construye PROTO_NC_MISC_RESTMINUTE_CMD (0x0810, 3 bytes: flag=1, second=uint16)
	// y lo difunde a todo el mapa mediante so_AllInMap1 @ 0x0054B9E0.
	// En Fiesta.bin (LinkFrameWork::vfunc_13 @ 0x00626490), flag==1 asigna
	// dat_a8315c = second, que controla KQuestTimeWin (el mismo timer de KQ).
	// Pasar 0 limpia/oculta el timer en todos los clientes del mapa.
	if len(args) < 1 {
		return "sec needed (Usage: &timer <seconds>)", 0
	}
	secs, err := strconv.Atoi(args[0])
	if err != nil || secs < 0 || secs > 65535 {
		return "sec needed (Usage: &timer <0-65535>)", 0
	}
	if player == nil || player.CurrentMap == nil {
		return "[GM] No active map.", 0
	}

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_RESTMINUTE_CMD)
	pw.WriteByte(1)
	pw.WriteUint16(uint16(secs))

	sent := 0
	for _, p := range player.CurrentMap.GetPlayers() {
		if p != nil && p.Client != nil {
			_ = p.Client.SendPacket(pw)
			sent++
		}
	}
	if secs == 0 {
		return fmt.Sprintf("[GM] Timer cleared (%d players on %s)", sent, player.CurrentMap.Name), 0
	}
	return fmt.Sprintf("[GM] Timer set=%ds (%d players on %s)", secs, sent, player.CurrentMap.Name), secs
}

// killMonsterByGM mata un monstruo con el flujo oficial completo:
// marca CurHP=0 / IsDead=true, emite PROTO_NC_BAT_REALLYKILL_CMD (0x244A) para la animación
// de muerte en los clientes, y dispara NotifyMonsterDeath para agendar borrado de cadáver y respawn.
func killMonsterByGM(zm *ZoneMap, mob *ZoneMonster, killer *ZonePlayer) bool {
	if zm == nil || mob == nil {
		return false
	}
	mob.mu.Lock()
	cheatProtected := !mob.IsKillableByCheat && (mob.Template != nil || mob.IsKillableByUser || mob.IsKillableByMob)
	if mob.IsDead || cheatProtected {
		mob.mu.Unlock()
		return false
	}
	mob.CurHP = 0
	mob.IsDead = true
	mobHandle := mob.Handle
	mob.mu.Unlock()

	var killerHandle uint16
	if killer != nil {
		killerHandle = killer.MapObjectID
	}
	emitReallyKill(zm, mobHandle, killerHandle)
	zm.NotifyMonsterDeath(mob, killer)
	return true
}
