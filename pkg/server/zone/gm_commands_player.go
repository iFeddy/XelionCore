package zone

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/combat"
	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func init() {
	registerGMCommand([]string{"addexp"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&addexp <amount>",
		LogType: 6,
		Exec: func(ctx *gmContext) error {
			expGain, err := strconv.ParseUint(ctx.Args[0], 10, 64)
			if err != nil || expGain == 0 {
				return errors.New("Invalid EXP amount.")
			}

			mapID := ""
			if ctx.Player.CurrentMap != nil {
				mapID = ctx.Player.CurrentMap.MapID
			}

			beforeLv := ctx.Player.Char.Level
			ctx.Handler.AddPlayerExpAndCheckLevelUp(
				ctx.Player,
				expGain,
				0,
				0,
				int32(ctx.Player.Char.XPos),
				int32(ctx.Player.Char.YPos),
				mapID,
			)

			ctx.BigInt1 = int64(expGain)
			ctx.Int1 = int(ctx.Player.Char.Level)
			ctx.Reply = fmt.Sprintf("[GM] Added %d EXP (Lv.%d -> Lv.%d, Total EXP=%d)",
				expGain, beforeLv, ctx.Player.Char.Level, ctx.Player.Char.TCharacterState.Exp)
			return nil
		},
	})

	registerGMCommand([]string{"setlevel"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&setlevel <level>",
		LogType: 7,
		Exec: func(ctx *gmContext) error {
			lvVal, err := strconv.Atoi(ctx.Args[0])
			if err != nil || lvVal < 1 {
				return errors.New("Invalid level.")
			}

			var cs *combat.Store
			if ctx.Handler.dataStore != nil {
				cs = ctx.Handler.dataStore.CombatStore
			}
			maxLv := 125
			if cs != nil {
				if m := cs.MaxLevel(); m > 0 {
					maxLv = m
				}
				if c := cs.Common(); c.LevelLimit > 0 && c.LevelLimit < maxLv {
					maxLv = c.LevelLimit
				}
			}
			if lvVal > maxLv {
				return fmt.Errorf("Level cannot exceed max level (%d).", maxLv)
			}

			targetLv := byte(lvVal)
			curLv := ctx.Player.Char.Level
			if targetLv == curLv {
				ctx.Reply = fmt.Sprintf("[GM] Already at Lv.%d.", curLv)
				return nil
			}

			oldExp := ctx.Player.Char.TCharacterState.Exp
			ctx.Player.Char.Level = targetLv
			ctx.Player.Char.TCharacter.Level = targetLv
			if cs != nil {
				prevExp, newNext := cs.GetExpProgression(int(targetLv))
				ctx.Player.Char.TCharacterState.Exp = int64(prevExp)
				ctx.Player.PrevExp = uint64(prevExp)
				ctx.Player.NextExp = uint64(newNext)
			}

			if ctx.Handler.classStore != nil {
				if lp, ok := ctx.Handler.classStore.GetParam(JobToClassName(ctx.Player.Char.Job), int(targetLv)); ok && lp != nil {
					ctx.Player.LevelParam = *lp
				}
			}
			ctx.Handler.recalcPlayerEquipStatsFromDB(ctx.Player)
			ctx.Player.RecalculateBaseVitals(ctx.Handler.dataStore)
			ctx.Player.Char.CurHP = int(ctx.Player.EffectiveMaxHP())
			ctx.Player.Char.CurSP = int(ctx.Player.EffectiveMaxSP())

			stonesHPClamped := false
			if ctx.Player.StonesHP > ctx.Player.MaxStonesHP {
				ctx.Player.StonesHP = ctx.Player.MaxStonesHP
				ctx.Player.Char.TCharacterState.HPStones = ctx.Player.StonesHP
				stonesHPClamped = true
			}
			stonesSPClamped := false
			if ctx.Player.StonesSP > ctx.Player.MaxStonesSP {
				ctx.Player.StonesSP = ctx.Player.MaxStonesSP
				ctx.Player.Char.TCharacterState.SPStones = ctx.Player.StonesSP
				stonesSPClamped = true
			}

			if ctx.Handler.charRepo != nil {
				_ = ctx.Handler.charRepo.SaveCharLevelExp(ctx.Player.Char.ID, int16(ctx.Player.Char.Level), ctx.Player.Char.TCharacterState.Exp)
				_ = ctx.Handler.charRepo.SaveCharStats(ctx.Player.Char.ID, int16(ctx.Player.Char.CurHP), int16(ctx.Player.Char.CurSP), ctx.Player.StonesHP, ctx.Player.StonesSP)
			}

			if ctx.Player.Client != nil {
				// Sincronizar curExp en cliente (Fiesta.bin [0xa8c040+0x47f]) mediante 0x240B (EXPGAIN) o 0x2411 (EXPLOST)
				// para que la barra quede exactamente en 0% (prevExp del nivel destino) tanto al subir como al bajar.
				newExp := ctx.Player.Char.TCharacterState.Exp
				if newExp > oldExp {
					rem := uint64(newExp - oldExp)
					for rem > 0 {
						chunk := uint32(0xFFFFFFFF)
						if rem < uint64(chunk) {
							chunk = uint32(rem)
						}
						gainPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_EXPGAIN_CMD)
						gainPkt.WriteUint32(chunk)
						gainPkt.WriteUint16(0xFFFF)
						_ = ctx.Player.Client.SendPacket(gainPkt)
						rem -= uint64(chunk)
					}
				} else if newExp < oldExp {
					rem := uint64(oldExp - newExp)
					for rem > 0 {
						chunk := uint32(0xFFFFFFFF)
						if rem < uint64(chunk) {
							chunk = uint32(rem)
						}
						lostPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_EXPLOST_CMD)
						lostPkt.WriteUint32(chunk)
						_ = ctx.Player.Client.SendPacket(lostPkt)
						rem -= uint64(chunk)
					}
				}

				lvCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_LEVELUP_CMD)
				lvCmd.WriteByte(ctx.Player.Char.Level)
				lvCmd.WriteUint16(0)
				ctx.Player.WriteDetailedInfoExtra(lvCmd, true)
				_ = ctx.Player.Client.SendPacket(lvCmd)

				ctx.Handler.syncPlayerVitals(ctx.Player)
				// Zone.exe @ 0x0058BD10: notificar puntos de atributo disponibles tras cambiar nivel (0x105B)
				ctx.Handler.sendRemainStatPoints(ctx.Player)
				// Si al bajar de nivel se toparon las HP/SP Souls al nuevo máximo, actualizar UI del cliente
				if stonesHPClamped {
					hpStoneAck := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_HP_BUY_ACK)
					hpStoneAck.WriteUint16(uint16(ctx.Player.StonesHP))
					_ = ctx.Player.Client.SendPacket(hpStoneAck)
				}
				if stonesSPClamped {
					spStoneAck := protocol.NewPacketWriter(protocol.PROTO_NC_SOULSTONE_SP_BUY_ACK)
					spStoneAck.WriteUint16(uint16(ctx.Player.StonesSP))
					_ = ctx.Player.Client.SendPacket(spStoneAck)
				}
			}

			ctx.Int1 = int(targetLv)
			ctx.BigInt1 = ctx.Player.Char.TCharacterState.Exp
			ctx.Reply = fmt.Sprintf("[GM] Level set: Lv.%d -> Lv.%d", curLv, targetLv)
			return nil
		},
	})

	registerGMCommand([]string{"setplevel"}, gmCommandSpec{
		MinArgs:           1,
		Usage:             "&setplevel <level>",
		LogType:           7,
		DefaultAdminLevel: 50,
		Exec: func(ctx *gmContext) error {
			lvVal, err := strconv.Atoi(ctx.Args[0])
			if err != nil || lvVal < 1 {
				return errors.New("Invalid level.")
			}

			var cs *combat.Store
			if ctx.Handler.dataStore != nil {
				cs = ctx.Handler.dataStore.CombatStore
			}
			maxLv := ctx.Handler.petMaxLevel()
			if cs != nil {
				if c := cs.Common(); c.LevelLimit > 0 && c.LevelLimit < maxLv {
					maxLv = c.LevelLimit
				}
			}
			if lvVal > maxLv {
				return fmt.Errorf("Level cannot exceed max level (%d).", maxLv)
			}

			pet := ctx.Player.Pet
			if pet == nil {
				return errors.New("No active pet summoned.")
			}

			pet.mu.Lock()
			oldLv := int(pet.Level)
			pet.Level = uint16(lvVal)
			pet.Exp = 0
			pet.NextExp = ctx.Handler.dataStore.PetStore.NextExpForLevel(lvVal, maxLv)
			stats := ctx.Handler.dataStore.PetStore.ComputeStats(pet.PupIDX, lvVal)
			pet.MaxHP = stats.MaxHP
			pet.CurHP = stats.MaxHP
			pet.MaxSP = stats.MaxSP
			pet.CurSP = stats.MaxSP
			pet.MinDmg = stats.MinDmg
			pet.MaxDmg = stats.MaxDmg
			pet.Def = stats.Def
			pet.MDef = stats.MDef
			pet.HitRate = stats.HitRate
			pet.Evasion = stats.Evasion
			pet.CritRate = stats.CritRate
			pet.AttackRange = stats.AttackRange
			pet.AttackSpeedMs = stats.AttackSpeedMs
			pet.HPRegen = stats.HPRegen
			pet.SPRegen = stats.SPRegen
			pet.Role = stats.Role
			pet.HPChangeOrder++
			pet.UIDirty = true
			petReg := pet.PetRegNum
			petHandle := pet.Handle
			petName := pet.Name
			mode := pet.CombatMode
			px, py := pet.X, pet.Y
			pet.mu.Unlock()

			if ctx.Handler.charRepo != nil && petReg > 0 {
				_ = ctx.Handler.charRepo.SavePetCombatState(int(petReg), uint16(lvVal), 0, stats.MaxHP, stats.MaxSP, mode)
			}
			if lvVal > oldLv && ctx.Player.CurrentMap != nil {
				someoneLv := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SUMEONELEVELUP_CMD)
				someoneLv.WriteUint16(petHandle)
				someoneLv.WriteUint16(0)
				ctx.Player.CurrentMap.Broadcast(someoneLv, 0)
				emitPetEventCode(ctx.Player.CurrentMap, petHandle, px, py, 800000)
			}
			ctx.Handler.broadcastPetTargetInfoRefresh(ctx.Player.CurrentMap, petHandle)
			ctx.Handler.SendPetUISync(ctx.Player)
			ctx.Int1 = oldLv
			ctx.Int2 = lvVal
			ctx.Reply = fmt.Sprintf("[GM] Pet '%s' set to Lv.%d (HP: %d, ATK: %d~%d).", petName, lvVal, stats.MaxHP, stats.MinDmg, stats.MaxDmg)
			return nil
		},
	})

	registerGMCommand([]string{"setjob"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&setjob <classID|acPrefix>",
		LogType: 2,
		Exec: func(ctx *gmContext) error {
			newClass, ok := ParseClassArg(ctx.Args[0])
			if !ok {
				return fmt.Errorf("Unknown class '%s' (use ID 1..27 or acPrefix e.g. cfig, war, gla, kni, hcle, pal, harc, sco, wmag, enc, chs, cru, sav).", ctx.Args[0])
			}
			oldClass := ctx.Player.Char.Job
			if err := ctx.Handler.promotePlayerClass(ctx.Player, newClass); err != nil {
				return err
			}
			ctx.Int1 = int(oldClass)
			ctx.Int2 = int(newClass)
			ctx.Reply = fmt.Sprintf("[GM] Class promoted: %s(%d) -> %s(%d) [RemainStatPoints=%d]",
				JobToClassName(oldClass), oldClass, JobToClassName(newClass), newClass, ctx.Handler.calcRemainStatPoints(ctx.Player))
			return nil
		},
	})

	registerGMCommand([]string{"statpoints"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&statpoints <num|reset>",
		LogType: 2,
		Exec: func(ctx *gmContext) error {
			arg := strings.ToLower(strings.TrimSpace(ctx.Args[0]))
			if arg == "reset" {
				oldSnap := snapshotPlayerParams(ctx.Player)
				prevSpent := [5]int{
					ctx.Player.Char.TCharacter.Strength,
					ctx.Player.Char.TCharacter.Constitute,
					ctx.Player.Char.TCharacter.Dexterity,
					ctx.Player.Char.TCharacter.Intelligence,
					ctx.Player.Char.TCharacter.MentalPower,
				}
				ctx.Player.BonusStatPoints = 0
				ctx.Player.Char.TCharacter.RedistributePoint = 0
				ctx.Player.Char.TCharacter.Strength = 0
				ctx.Player.Char.TCharacter.Constitute = 0
				ctx.Player.Char.TCharacter.Dexterity = 0
				ctx.Player.Char.TCharacter.Intelligence = 0
				ctx.Player.Char.TCharacter.MentalPower = 0
				ctx.Player.Str = 0
				ctx.Player.End = 0
				ctx.Player.Dex = 0
				ctx.Player.Int = 0
				ctx.Player.Spr = 0

				if ctx.Handler.charRepo != nil {
					_ = ctx.Handler.charRepo.SaveCharFreeStats(ctx.Player.Char.ID, 0, 0, 0, 0, 0, 0)
				}
				ctx.Player.RecalculateBaseVitals(ctx.Handler.dataStore)

				// Actualizar .base de los 5 stats primarios (0x1034) y refrescar derivados + Estado Libre (0x1035)
				for s := uint8(0); s < 5; s++ {
					sendPlayerPrimaryBaseParam(ctx.Player, s)
					for k := 0; k < prevSpent[s]; k++ {
						if ctx.Player.Client != nil {
							decAck := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_STAT_DECPOINTSUC_ACK)
							decAck.WriteUint8(s)
							_ = ctx.Player.Client.SendPacket(decAck)
						}
					}
				}
				sendPlayerParamDiffs(ctx.Player, oldSnap)
				sendPlayerFreeStatParams(ctx.Player)
				ctx.Handler.sendPlayerHPUpdate(ctx.Player)
				ctx.Handler.sendPlayerSPUpdate(ctx.Player)

				// Restablecer puntos restantes según ExpTable[level].classStatPoints[job] (calcRemainStatPoints)
				ctx.Handler.sendRemainStatPoints(ctx.Player)
				rem := ctx.Handler.calcRemainStatPoints(ctx.Player)
				ctx.Int1 = int(rem)
				ctx.Reply = fmt.Sprintf("[GM] Stat points reset to %d (%s Lv.%d).", rem, JobToClassName(ctx.Player.Char.Job), ctx.Player.Char.Level)
				return nil
			}

			addNum, err := strconv.Atoi(arg)
			if err != nil || addNum <= 0 {
				return errors.New("Invalid statpoints argument. Use &statpoints <positive_num|reset>.")
			}
			ctx.Player.BonusStatPoints += addNum
			ctx.Handler.sendRemainStatPoints(ctx.Player)
			ctx.Int1 = addNum
			ctx.Reply = fmt.Sprintf("[GM] Added +%d stat points -> Remain: %d", addNum, ctx.Handler.calcRemainStatPoints(ctx.Player))
			return nil
		},
	})

	registerGMCommand([]string{"setmoney"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&setmoney <amount[G|g|s|c]...> | set <amount[G|g|s|c]...>",
		LogType: 5,
		Exec: func(ctx *gmContext) error {
			setExact := false
			rawArgs := ctx.Args
			if strings.EqualFold(ctx.Args[0], "set") {
				if len(ctx.Args) < 2 {
					return errors.New("Usage: &setmoney set <amount[G|g|s|c]...>")
				}
				setExact = true
				rawArgs = ctx.Args[1:]
			}

			delta, err := parseFiestaMoney(rawArgs)
			if err != nil {
				return err
			}

			cur := ctx.Player.Char.TCharacterState.Money
			var next int64
			if setExact {
				if delta < 0 {
					return errors.New("Money amount cannot be negative.")
				}
				next = delta
			} else {
				next = cur + delta
				if next < 0 {
					next = 0
				}
			}

			ctx.Player.Char.TCharacterState.Money = next
			ctx.Handler.syncPlayerMoney(ctx.Player)
			ctx.BigInt1 = next

			if setExact {
				ctx.Reply = fmt.Sprintf("[GM] Money set to %s (%d c)", formatFiestaMoney(next), next)
			} else {
				sign := "+"
				if delta < 0 {
					sign = ""
				}
				ctx.Reply = fmt.Sprintf("[GM] Money %s%s -> Total: %s", sign, formatFiestaMoney(delta), formatFiestaMoney(next))
			}
			return nil
		},
	})

	registerGMCommand([]string{"makeitem"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&makeitem <itemID|InxName> [count]",
		LogType: 2,
		Exec: func(ctx *gmContext) error {
			rawItem := strings.TrimSpace(ctx.Args[0])
			var itemID int
			var itemInx string

			if id, err := strconv.Atoi(rawItem); err == nil && id > 0 {
				itemID = id
				if ctx.Handler.itemStore != nil {
					if info, ok := ctx.Handler.itemStore.GetItemInfo(uint16(itemID)); ok && info != nil {
						itemInx = info.InxName
					}
				}
			} else {
				if ctx.Handler.itemStore == nil {
					return errors.New("ItemStore unavailable.")
				}
				info, ok := ctx.Handler.itemStore.GetItemInfoByName(rawItem)
				if !ok || info == nil || info.ID == 0 {
					return fmt.Errorf("Item '%s' not found.", rawItem)
				}
				itemID = int(info.ID)
				itemInx = info.InxName
			}

			count := 1
			if len(ctx.Args) >= 2 {
				if c, err := strconv.Atoi(ctx.Args[1]); err == nil && c > 0 {
					count = c
				}
			}
			ctx.TargetID = itemID
			ctx.Int1 = count

			if ctx.Handler.charRepo == nil {
				return errors.New("CharacterRepository unavailable.")
			}

			maxLot := uint32(1)
			if ctx.Handler.itemStore != nil {
				if info, ok := ctx.Handler.itemStore.GetItemInfo(uint16(itemID)); ok && info != nil && info.MaxLot > 0 {
					maxLot = info.MaxLot
				}
			}

			remaining := uint32(count)
			createdCount := uint32(0)
			var lastItem *database.Item
			for remaining > 0 {
				chunk := remaining
				if chunk > maxLot {
					chunk = maxLot
				}
				newIt, ok := ctx.Handler.addItemToInventory(ctx.Player, uint16(itemID), chunk, nil)
				if !ok || newIt == nil {
					if createdCount == 0 {
						return errors.New("Inventory is full (no empty slot available).")
					}
					break
				}
				lastItem = newIt
				createdCount += chunk
				remaining -= chunk
			}

			if lastItem != nil {
				ctx.ItemKey = lastItem.ItemKey
			}
			ctx.Int1 = int(createdCount)
			if itemInx != "" {
				ctx.Reply = fmt.Sprintf("[GM] Created item %s (%d) x%d (slot=%d, key=%d)", itemInx, itemID, createdCount, lastItem.Storage, ctx.ItemKey)
			} else {
				ctx.Reply = fmt.Sprintf("[GM] Created item %d x%d (slot=%d, key=%d)", itemID, createdCount, lastItem.Storage, ctx.ItemKey)
			}
			return nil
		},
	})

	registerGMCommand([]string{"makeritem"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&makeritem <itemID|InxName>",
		LogType: 2,
		Exec: func(ctx *gmContext) error {
			if ctx.Handler.itemStore == nil {
				return errors.New("ItemStore unavailable.")
			}
			if ctx.Handler.charRepo == nil {
				return errors.New("CharacterRepository unavailable.")
			}

			rawItem := strings.TrimSpace(ctx.Args[0])
			var info *item.ItemInfo
			if id, err := strconv.Atoi(rawItem); err == nil && id > 0 {
				var ok bool
				info, ok = ctx.Handler.itemStore.GetItemInfo(uint16(id))
				if !ok || info == nil {
					return fmt.Errorf("Item ID %d not found.", id)
				}
			} else {
				var ok bool
				info, ok = ctx.Handler.itemStore.GetItemInfoByName(rawItem)
				if !ok || info == nil || info.ID == 0 {
					return fmt.Errorf("Item '%s' not found.", rawItem)
				}
			}

			// Verificar que haya un slot vacío en el inventario antes de crear el ítem
			if _, ok := ctx.Handler.findFreeInvenSlot(ctx.Player.Char.ID); !ok {
				return errors.New("Inventory is full (no empty slot available).")
			}

			// Tirar opciones aleatorias oficiales exactas (RandomOptionCount.shn + RandomOption.shn + RandomOptionTable.json)
			opts := ctx.Handler.RollItemRandomOptions(info.InxName)

			newIt, ok := ctx.Handler.addItemToInventory(ctx.Player, info.ID, 1, opts)
			if !ok || newIt == nil {
				return errors.New("Failed to create item in inventory (inventory may be full).")
			}

			ctx.TargetID = int(info.ID)
			ctx.ItemKey = newIt.ItemKey
			ctx.Int1 = len(opts)

			optNames := map[uint8]string{
				0: "STR", 1: "END", 2: "DEX", 3: "INT", 4: "SPR",
				5: "MinWC", 6: "MaxWC", 7: "AC", 8: "TH", 9: "TB",
				10: "MR", 11: "MH", 12: "MB", 13: "MaxHP", 14: "MaxSP",
			}
			parts := make([]string, 0, len(opts))
			for _, o := range opts {
				name := optNames[o.Type]
				if name == "" {
					name = fmt.Sprintf("Opt%d", o.Type)
				}
				parts = append(parts, fmt.Sprintf("%s+%d", name, o.Value))
			}

			optSummary := "none"
			if len(parts) > 0 {
				optSummary = strings.Join(parts, ", ")
			}
			ctx.Reply = fmt.Sprintf("[GM] Created %s (%d) in slot %d with RandomOptions [%s] (key=%d)",
				info.InxName, info.ID, newIt.Storage, optSummary, newIt.ItemKey)
			return nil
		},
	})

	registerGMCommand([]string{"orderinventory"}, gmCommandSpec{
		MinArgs: 0,
		Usage:   "&orderinventory",
		LogType: 2,
		Exec: func(ctx *gmContext) error {
			if ctx.Player == nil || ctx.Player.Client == nil {
				return errors.New("Player session is not available.")
			}
			ctx.Player.LastArrangeAt = time.Time{}
			ctx.Handler.handleAutoArrangeInven(ctx.Player.Client, nil)
			ctx.Reply = "[GM] Main inventory ordered."
			return nil
		},
	})

	registerGMCommand([]string{"cleaninventory"}, gmCommandSpec{
		MinArgs: 0,
		Usage:   "&cleaninventory",
		LogType: 2,
		Exec: func(ctx *gmContext) error {
			if ctx.Handler.charRepo == nil {
				return errors.New("Character repository is not available.")
			}
			items, err := ctx.Handler.charRepo.GetCharacterItems(ctx.Player.Char.ID)
			if err != nil {
				return fmt.Errorf("failed to load inventory: %w", err)
			}
			removed := 0
			for _, it := range items {
				if it == nil || it.StorageType != 9 {
					continue
				}
				if err := ctx.Handler.charRepo.DeleteItem(it.ItemKey); err != nil {
					continue
				}
				if ctx.Player.Client != nil {
					ctx.Handler.sendCellChange(ctx.Player.Client, 9, it.Storage, nil, 0xFFFF)
				}
				removed++
			}
			ctx.Int1 = removed
			ctx.Reply = fmt.Sprintf("[GM] Main inventory cleaned (%d items removed).", removed)
			return nil
		},
	})

	registerGMCommand([]string{"adminlevel"}, gmCommandSpec{
		Usage:   "&adminlevel [<charName> <level>]",
		LogType: 3,
		Exec: func(ctx *gmContext) error {
			// Zone.exe ac_AdminLevel (0x0041A650): sin argumentos reporta "Admin level is %d".
			if len(ctx.Args) == 0 {
				ctx.Int1 = int(ctx.Player.Char.AdminLevel)
				ctx.Reply = fmt.Sprintf("Admin level is %d", ctx.Player.Char.AdminLevel)
				return nil
			}
			if len(ctx.Args) < 2 {
				return errors.New("Usage: &adminlevel [<charName> <level>]")
			}
			lvVal, err := strconv.Atoi(ctx.Args[1])
			if err != nil || lvVal < 0 || lvVal > 255 {
				return errors.New("Invalid admin level.")
			}
			targetName := ctx.Args[0]
			newLv := byte(lvVal)
			if tp, ok := ctx.Handler.GetPlayerByName(targetName); ok && tp != nil && tp.Char != nil {
				ctx.TargetCharID = tp.Char.ID
				tp.Char.AdminLevel = newLv
				if ctx.Handler.charRepo != nil {
					_, _ = ctx.Handler.charRepo.SetAdminLevel(tp.Char.ID, newLv)
				}
				if tp.Client != nil {
					admPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_ADMIN_LEVEL_INFORM_CMD)
					admPkt.WriteByte(newLv)
					_ = tp.Client.SendPacket(admPkt)
				}
			} else if ctx.Handler.charRepo != nil {
				if ch, err := ctx.Handler.charRepo.GetCharacterByName(targetName); err == nil && ch != nil {
					ctx.TargetCharID = ch.ID
					_, _ = ctx.Handler.charRepo.SetAdminLevel(ch.ID, newLv)
				}
			}
			ctx.Int1 = int(newLv)
			ctx.Reply = fmt.Sprintf("[GM] Set admin level for '%s' to %d", targetName, newLv)
			return nil
		},
	})

	registerGMCommand([]string{"hide"}, gmCommandSpec{
		Usage:             "&hide",
		DefaultAdminLevel: 10,
		Exec: func(ctx *gmContext) error {
			// Zone.exe AmpersandCommand::ac_Hide @ 0x0041A3A0:
			// 1. No permitido dentro de MiniHouse
			if ctx.Player.InsideMiniHouseOwner != 0 {
				return errors.New("fail to 'hide' : not allowed to do 'hide' in the MH")
			}
			// 2. Desmontar si está en montura de 2 plazas (State == 6)
			if ctx.Player.State == 6 && ctx.Player.Client != nil {
				ctx.Handler.dismountPlayerMover(ctx.Player.Client, ctx.Player)
			}
			// 3. Activar bandera GMHidden + SubLayer AdminHide vía AbState 0x120 (duración 0xFA56EA00 ms)
			ctx.Player.IsGMHidden = true
			ctx.Player.AddAbState(&ActiveAbState{
				ID:        0x120,
				Level:     1,
				ExpiresAt: time.Now().Add(time.Duration(0xFA56EA00) * time.Millisecond),
			})
			// 4. Notificar al cliente del GM el AbState 0x120 (0x2429 INFORM + 0x2427 SET) para transparencia e ícono
			if ctx.Player.Client != nil {
				inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
				inform.WriteUint32(0x120)
				inform.WriteUint32(0xFA56EA00)
				_ = ctx.Player.Client.SendPacket(inform)

				setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
				setCmd.WriteUint16(ctx.Player.MapObjectID)
				setCmd.WriteUint32(0x120)
				_ = ctx.Player.Client.SendPacket(setCmd)
			}
			// 5. Ocultar al GM de los jugadores normales (0x1C0E) y actualizar efecto 0x120 a otros GMs que sí lo ven
			if zm := ctx.Player.CurrentMap; zm != nil {
				del := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
				del.WriteUint16(ctx.Player.MapObjectID)

				setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
				setCmd.WriteUint16(ctx.Player.MapObjectID)
				setCmd.WriteUint32(0x120)

				zm.mu.RLock()
				for _, other := range zm.players {
					if other == nil || other == ctx.Player || other.Client == nil {
						continue
					}
					if SubLayerCanSee(other, ctx.Player, zm) {
						_ = other.Client.SendPacket(setCmd)
					} else {
						_ = other.Client.SendPacket(del)
					}
				}
				zm.mu.RUnlock()
			}
			ctx.Reply = "[GM] Hidden mode enabled."
			return nil
		},
	})

	registerGMCommand([]string{"show"}, gmCommandSpec{
		Usage:             "&show",
		DefaultAdminLevel: 10,
		Exec: func(ctx *gmContext) error {
			// Zone.exe AmpersandCommand::ac_Show @ 0x0041A4D0:
			if ctx.Player.InsideMiniHouseOwner != 0 {
				return errors.New("fail to 'show' : not allowed to do 'show' in the MH")
			}
			wasHidden := ctx.Player.IsGMHidden || ctx.Player.HasAbState(0x120)
			ctx.Player.IsGMHidden = false
			ctx.Player.RemoveAbState(0x120)

			resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			resetCmd.WriteUint16(ctx.Player.MapObjectID)
			resetCmd.WriteUint32(0x120)
			if ctx.Player.Client != nil {
				_ = ctx.Player.Client.SendPacket(resetCmd)
			}

			if zm := ctx.Player.CurrentMap; zm != nil {
				spawnSelf := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_CHARACTER_CMD)
				spawnSelf.WriteByte(1)
				ctx.Player.WriteCharacterDisplay(spawnSelf)

				zm.mu.RLock()
				for _, other := range zm.players {
					if other == nil || other == ctx.Player || other.Client == nil || other.HideExceptMe {
						continue
					}
					if wasHidden && other.Char != nil && other.Char.AdminLevel == 0 {
						_ = other.Client.SendPacket(spawnSelf)
					} else {
						_ = other.Client.SendPacket(resetCmd)
					}
				}
				zm.mu.RUnlock()
			}
			ctx.Reply = "[GM] Visible mode restored."
			return nil
		},
	})

	registerGMCommand([]string{"immortal"}, gmCommandSpec{
		Usage: "&immortal",
		Exec: func(ctx *gmContext) error {
			ctx.Player.IsGMImmortal = !ctx.Player.IsGMImmortal
			ctx.Int1 = boolToInt(ctx.Player.IsGMImmortal)
			ctx.Reply = fmt.Sprintf("[GM] Immortal mode: %v", ctx.Player.IsGMImmortal)
			return nil
		},
	})

	registerGMCommand([]string{"sethp"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&sethp <amount|0=reset>",
		Exec: func(ctx *gmContext) error {
			hpVal, err := strconv.Atoi(ctx.Args[0])
			if err != nil || hpVal < 0 {
				return errors.New("Invalid MaxHP amount.")
			}
			oldSnap := snapshotPlayerParams(ctx.Player)
			ctx.Player.GMMaxHP = hpVal
			if hpVal > 0 {
				ctx.Player.MaxHP = hpVal
			} else {
				ctx.Player.RecalculateBaseVitals(ctx.Handler.dataStore)
			}
			effMaxHP := int(ctx.Player.EffectiveMaxHP())
			if ctx.Player.Char.CurHP > effMaxHP {
				ctx.Player.Char.CurHP = effMaxHP
			}
			ctx.Int1 = effMaxHP
			sendPlayerParamDiffs(ctx.Player, oldSnap)
			ctx.Handler.sendPlayerHPUpdate(ctx.Player)
			if hpVal == 0 {
				ctx.Reply = fmt.Sprintf("[GM] MaxHP reset to %d", effMaxHP)
			} else {
				ctx.Reply = fmt.Sprintf("[GM] MaxHP set to %d", effMaxHP)
			}
			return nil
		},
	})

	registerGMCommand([]string{"setsp"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&setsp <amount|0=reset>",
		Exec: func(ctx *gmContext) error {
			spVal, err := strconv.Atoi(ctx.Args[0])
			if err != nil || spVal < 0 {
				return errors.New("Invalid MaxSP amount.")
			}
			oldSnap := snapshotPlayerParams(ctx.Player)
			ctx.Player.GMMaxSP = spVal
			if spVal > 0 {
				ctx.Player.MaxSP = spVal
			} else {
				ctx.Player.RecalculateBaseVitals(ctx.Handler.dataStore)
			}
			effMaxSP := int(ctx.Player.EffectiveMaxSP())
			if ctx.Player.Char.CurSP > effMaxSP {
				ctx.Player.Char.CurSP = effMaxSP
			}
			ctx.Int1 = effMaxSP
			sendPlayerParamDiffs(ctx.Player, oldSnap)
			ctx.Handler.sendPlayerSPUpdate(ctx.Player)
			if spVal == 0 {
				ctx.Reply = fmt.Sprintf("[GM] MaxSP reset to %d", effMaxSP)
			} else {
				ctx.Reply = fmt.Sprintf("[GM] MaxSP set to %d", effMaxSP)
			}
			return nil
		},
	})

	registerGMCommand([]string{"fullpoint"}, gmCommandSpec{
		Usage: "&fullpoint",
		Exec: func(ctx *gmContext) error {
			ctx.Player.Char.CurHP = int(ctx.Player.EffectiveMaxHP())
			ctx.Player.Char.CurSP = int(ctx.Player.EffectiveMaxSP())
			ctx.Handler.syncPlayerVitals(ctx.Player)
			ctx.Reply = "[GM] Full HP/SP restored."
			return nil
		},
	})

	registerGMCommand([]string{"linkto", "templink"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&linkto <mapID> [x] [y]",
		Exec: func(ctx *gmContext) error {
			destMap := ctx.Args[0]
			x := ctx.Player.Char.XPos
			y := ctx.Player.Char.YPos
			if len(ctx.Args) >= 3 {
				if px, err := strconv.Atoi(ctx.Args[1]); err == nil {
					x = px
				}
				if py, err := strconv.Atoi(ctx.Args[2]); err == nil {
					y = py
				}
			} else if sx, sy, ok := ctx.Handler.resolveDefaultMapSpawn(destMap); ok {
				x = sx
				y = sy
			}
			ctx.Int1 = x
			ctx.Int2 = y
			ctx.Handler.WarpPlayer(ctx.Player, destMap, x, y, ctx.Player.Rotation)
			ctx.Reply = fmt.Sprintf("[GM] Warped to %s (%d, %d)", destMap, x, y)
			return nil
		},
	})

	registerGMCommand([]string{"z"}, gmCommandSpec{
		MinArgs: 2,
		Usage:   "&z <x> <y>",
		Exec: func(ctx *gmContext) error {
			if ctx.Player.CurrentMap == nil {
				return errors.New("[GM] No active map.")
			}
			px, errX := strconv.Atoi(ctx.Args[0])
			py, errY := strconv.Atoi(ctx.Args[1])
			if errX != nil || errY != nil {
				return errors.New("Invalid coordinates.")
			}
			ctx.Int1 = px
			ctx.Int2 = py
			ctx.Handler.WarpPlayer(ctx.Player, ctx.Player.CurrentMap.MapID, px, py, ctx.Player.Rotation)
			ctx.Reply = fmt.Sprintf("[GM] Teleported to (%d, %d)", px, py)
			return nil
		},
	})

	registerGMCommand([]string{"summon", "psummon", "summonplayer"}, gmCommandSpec{
		MinArgs:           1,
		Usage:             "&summon <charName>",
		DefaultAdminLevel: 50,
		Exec: func(ctx *gmContext) error {
			if ctx.Player.CurrentMap == nil {
				return errors.New("[GM] No active map.")
			}
			targetName := strings.Trim(ctx.Args[0], "\"'")
			tp, ok := ctx.Handler.GetPlayerByName(targetName)
			if !ok || tp == nil || tp.Char == nil {
				return fmt.Errorf("[GM] Player '%s' not found online.", targetName)
			}
			ctx.TargetCharID = tp.Char.ID
			destX := ctx.Player.Char.XPos + 40
			destY := ctx.Player.Char.YPos
			if !ctx.Handler.WarpPlayerForce(tp, ctx.Player.CurrentMap.MapID, destX, destY, tp.Rotation) {
				return fmt.Errorf("[GM] Failed to summon '%s' to %s.", tp.Char.Name, ctx.Player.CurrentMap.MapID)
			}
			ctx.Reply = fmt.Sprintf("[GM] Summoned '%s' to %s (%d, %d)", tp.Char.Name, ctx.Player.CurrentMap.MapID, destX, destY)
			return nil
		},
	})

	registerGMCommand([]string{"kickout"}, gmCommandSpec{
		MinArgs: 1,
		Usage:   "&kickout <charName>",
		LogType: 4,
		Exec: func(ctx *gmContext) error {
			targetName := strings.Trim(ctx.Args[0], "\"'")
			tp, ok := ctx.Handler.GetPlayerByName(targetName)
			if !ok || tp == nil || tp.Char == nil {
				return fmt.Errorf("[GM] Player '%s' not found online.", targetName)
			}
			ctx.TargetCharID = tp.Char.ID
			if tp.Client != nil {
				tp.Client.Close()
			}
			ctx.Reply = fmt.Sprintf("[GM] Kicked out '%s'", tp.Char.Name)
			return nil
		},
	})

	registerGMCommand([]string{"pfind"}, gmCommandSpec{
		MinArgs:           1,
		Usage:             "&pfind <charName>",
		DefaultAdminLevel: 10,
		Exec: func(ctx *gmContext) error {
			targetName := strings.Trim(ctx.Args[0], "\"'")
			tp, ok := ctx.Handler.GetPlayerByName(targetName)
			if !ok || tp == nil || tp.Char == nil || tp.CurrentMap == nil {
				return fmt.Errorf("[GM] Player '%s' not found online.", targetName)
			}
			ctx.TargetCharID = tp.Char.ID
			destX := tp.Char.XPos + 40
			destY := tp.Char.YPos
			if !ctx.Handler.WarpPlayerForce(ctx.Player, tp.CurrentMap.MapID, destX, destY, ctx.Player.Rotation) {
				return fmt.Errorf("[GM] Failed to warp to '%s' on %s.", tp.Char.Name, tp.CurrentMap.MapID)
			}
			ctx.Reply = fmt.Sprintf("[GM] Warped to '%s' on %s (%d, %d)", tp.Char.Name, tp.CurrentMap.MapID, destX, destY)
			return nil
		},
	})

	registerGMCommand([]string{"coord", "charinform"}, gmCommandSpec{
		Usage: "&coord [charName]",
		Exec: func(ctx *gmContext) error {
			if len(ctx.Args) >= 1 {
				tp, ok := ctx.Handler.GetPlayerByName(ctx.Args[0])
				if !ok || tp == nil || tp.Char == nil || tp.CurrentMap == nil {
					return fmt.Errorf("[GM] Player '%s' not found online.", ctx.Args[0])
				}
				ctx.TargetCharID = tp.Char.ID
				ctx.Reply = fmt.Sprintf("[GM] Target '%s' Map=%s X=%d Y=%d Lv=%d", tp.Char.Name, tp.CurrentMap.MapID, tp.Char.XPos, tp.Char.YPos, tp.Char.Level)
				return nil
			}
			if ctx.Player.CurrentMap == nil {
				return errors.New("[GM] No active map.")
			}
			deg := (int(ctx.Player.Rotation) * 2) % 360
			cardinals := [8]string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}
			card := cardinals[((deg+22)/45)%8]
			ctx.Reply = fmt.Sprintf("[GM] Map=%s X=%d Y=%d Dir=%d° (%s)", ctx.Player.CurrentMap.MapID, ctx.Player.Char.XPos, ctx.Player.Char.YPos, deg, card)
			return nil
		},
	})

	registerGMCommand([]string{"showid"}, gmCommandSpec{
		Usage: "&showid",
		Exec: func(ctx *gmContext) error {
			ctx.Int1, ctx.Reply = toggleGMPlayerFlag(ctx.Player.Char.ID, globalGMState.showID, "ShowID")
			if ctx.Int1 == 1 {
				ctx.Reply = fmt.Sprintf("[GM] ShowID enabled (charID=%d handle=%d acc=%d)", ctx.Player.Char.ID, ctx.Player.MapObjectID, ctx.Player.Char.AccountID)
			}
			return nil
		},
	})

	registerGMCommand([]string{"horsespeed"}, gmCommandSpec{
		Usage: "&horsespeed [0-2000]",
		Exec: func(ctx *gmContext) error {
			spd := uint16(0)
			if len(ctx.Args) >= 1 {
				v, err := strconv.Atoi(ctx.Args[0])
				if err != nil || v < 0 || v > 2000 {
					return errors.New("Invalid horse speed (0-2000).")
				}
				spd = uint16(v)
			}
			globalGMState.mu.Lock()
			if spd == 0 {
				delete(globalGMState.horseSpeed, ctx.Player.Char.ID)
			} else {
				globalGMState.horseSpeed[ctx.Player.Char.ID] = spd
			}
			globalGMState.mu.Unlock()
			ctx.Int1 = int(spd)
			ctx.Reply = fmt.Sprintf("[GM] HorseSpeed set to %d", spd)
			return nil
		},
	})
}

func (h *Handler) sendPlayerHPUpdate(player *ZonePlayer) {
	if player == nil || player.Client == nil || player.Char == nil {
		return
	}
	hpCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
	hpCmd.WriteUint32(uint32(player.Char.CurHP))
	hpCmd.WriteUint16(player.NextHPChangeOrder())
	_ = player.Client.SendPacket(hpCmd)
}

func (h *Handler) sendPlayerSPUpdate(player *ZonePlayer) {
	if player == nil || player.Client == nil || player.Char == nil {
		return
	}
	spCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
	spCmd.WriteUint32(uint32(player.Char.CurSP))
	_ = player.Client.SendPacket(spCmd)
}

// syncPlayerVitals actualiza primero los techos MaxHP/MaxSP vía PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD (0x1035)
// (Fiesta.bin 0x00499810 -> sub_662de0 + refresco UI en 0x00597490) y luego las barras actuales de HP y SP.
func (h *Handler) syncPlayerVitals(player *ZonePlayer) {
	if player == nil || player.Client == nil || player.Char == nil {
		return
	}

	pkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD)
	pkt.WriteByte(2)
	pkt.WriteByte(0x10) // MaxHP
	pkt.WriteUint32(player.EffectiveMaxHP())
	pkt.WriteByte(0x11) // MaxSP
	pkt.WriteUint32(player.EffectiveMaxSP())
	_ = player.Client.SendPacket(pkt)

	h.sendPlayerHPUpdate(player)
	h.sendPlayerSPUpdate(player)
}

const (
	fiestaCopperPerSilver int64 = 1_000
	fiestaCopperPerGold   int64 = 1_000_000
	fiestaCopperPerGem    int64 = 100_000_000
)

// parseFiestaMoney convierte argumentos como ["2G", "50g", "234s566c"] o ["234566"] a Copper total.
// Respeta case-sensitive: 'G' = Gem (100.000.000), 'g' = Gold (1.000.000), 's' = Silver (1.000), 'c' = Copper (1).
func parseFiestaMoney(tokens []string) (int64, error) {
	var total int64
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		sign := int64(1)
		switch tok[0] {
		case '-':
			sign = -1
			tok = tok[1:]
		case '+':
			tok = tok[1:]
		}
		if tok == "" {
			return 0, fmt.Errorf("Invalid money token '%s'.", tok)
		}

		// Permite tanto tokens simples ("100s", "2G", "234566") como encadenados ("2g500s25c").
		i := 0
		for i < len(tok) {
			start := i
			for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
				i++
			}
			if start == i {
				return 0, fmt.Errorf("Invalid money format in '%s'.", tok)
			}
			val, err := strconv.ParseInt(tok[start:i], 10, 64)
			if err != nil {
				return 0, fmt.Errorf("Money number overflow in '%s'.", tok)
			}

			var mult int64 = 1
			if i < len(tok) {
				switch tok[i] {
				case 'G':
					mult = fiestaCopperPerGem
				case 'g':
					mult = fiestaCopperPerGold
				case 's', 'S':
					mult = fiestaCopperPerSilver
				case 'c', 'C':
					mult = 1
				default:
					return 0, fmt.Errorf("Unknown money unit '%c' (valid: G, g, s, c).", tok[i])
				}
				i++
			}
			total += sign * val * mult
		}
	}
	return total, nil
}

// formatFiestaMoney formatea un valor en Copper a la notación legible de Fiesta (ej: 234566 -> "234s 566c").
func formatFiestaMoney(copper int64) string {
	if copper == 0 {
		return "0c"
	}
	neg := ""
	if copper < 0 {
		neg = "-"
		copper = -copper
	}

	gems := copper / fiestaCopperPerGem
	rem := copper % fiestaCopperPerGem
	gold := rem / fiestaCopperPerGold
	rem %= fiestaCopperPerGold
	silver := rem / fiestaCopperPerSilver
	cop := rem % fiestaCopperPerSilver

	var parts []string
	if gems > 0 {
		parts = append(parts, fmt.Sprintf("%dG", gems))
	}
	if gold > 0 {
		parts = append(parts, fmt.Sprintf("%dg", gold))
	}
	if silver > 0 {
		parts = append(parts, fmt.Sprintf("%ds", silver))
	}
	if cop > 0 {
		parts = append(parts, fmt.Sprintf("%dc", cop))
	}
	return neg + strings.Join(parts, " ")
}

// officialStarterSkillIDs contiene los IDs de skills iniciales de sistema/acciones/minijuegos
// otorgados en data/default_character_data.json (que &learnskill reset NO debe borrar).
var officialStarterSkillIDs = map[uint16]bool{
	29001: true,
	29200: true, 29201: true, 29202: true, 29203: true, 29204: true, 29205: true, 29206: true, 29209: true,
	29429: true, 29430: true,
	29468: true, 29469: true, 29480: true, 29482: true, 29484: true,
	29498: true, 29499: true, 29500: true,
	29613: true, 29614: true, 29644: true, 29645: true, 29745: true, 29746: true,
}

func init() {
	registerGMCommand([]string{"learnskill"}, gmCommandSpec{
		MinArgs:           1,
		Usage:             "&learnskill <id|all|reset>",
		LogType:           7,
		DefaultAdminLevel: 50,
		Exec: func(ctx *gmContext) error {
			if ctx.Handler == nil || ctx.Handler.dataStore == nil || ctx.Handler.dataStore.SkillCatalog == nil {
				return errors.New("SkillCatalog unavailable.")
			}
			cat := ctx.Handler.dataStore.SkillCatalog
			player := ctx.Player
			job := player.Char.Job
			className := JobToClassName(job)
			playerLv := int(player.Char.Level)

			// Envía PROTO_NC_SKILL_SKILL_LEARNSUC_CMD (0x4804, 3B payload: uint16 skillid + byte ispassive)
			// Verificado en Zone.exe gds_NC_SKILL_SKILLTEACHSUC_ACK (VA 0x0044ED60..0x0044ED82).
			learnSkill := func(dbSkillNo uint16, clientSkillID uint16, isPassive byte) {
				var oldSnap playerParamSnapshot
				if isPassive != 0 {
					oldSnap = snapshotPlayerParams(player)
				}
				newSkill := &database.CharacterSkill{
					CharNo:     player.Char.ID,
					SkillNo:    dbSkillNo,
					SkillLevel: 1,
				}
				player.SetLearnedSkill(newSkill)
				if ctx.Handler.charRepo != nil {
					_ = ctx.Handler.charRepo.SaveCharacterSkill(player.Char.ID, newSkill)
				}
				if isPassive != 0 {
					player.RecalculatePassiveStats(ctx.Handler.dataStore)
					sendPlayerParamDiffs(player, oldSnap)
				}
				if player.Client != nil {
					sucCmd := protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_SKILL_LEARNSUC_CMD)
					sucCmd.WriteUint16(clientSkillID)
					sucCmd.WriteByte(isPassive)
					_ = player.Client.SendPacket(sucCmd)
				}
			}

			arg := strings.TrimSpace(ctx.Args[0])

			// 1. &learnskill reset: elimina todas las skills reales aprendidas (activas y pasivas),
			// conservando las skills iniciales de acciones/sistema/emojis, y sincroniza en vivo con 0x4827.
			if strings.EqualFold(arg, "reset") {
				var toRemove []uint16
				for skillNo := range player.LearnedSkills {
					if officialStarterSkillIDs[skillNo] {
						continue
					}
					toRemove = append(toRemove, skillNo)
				}
				sort.Slice(toRemove, func(i, j int) bool {
					return toRemove[i] < toRemove[j]
				})

				removedActive := 0
				removedPassive := 0
				for _, skillNo := range toRemove {
					player.RemoveLearnedSkill(skillNo)
					if ctx.Handler.charRepo != nil {
						_ = ctx.Handler.charRepo.DeleteCharacterSkill(player.Char.ID, int16(skillNo))
					}
					if skillNo >= PassiveSkillIDOffset {
						removedPassive++
					} else {
						removedActive++
					}
				}

				ctx.Int1 = removedActive + removedPassive
				ctx.Reply = fmt.Sprintf("[GM] Reset %d active + %d passive skills for %s. Relog to refresh K window.",
					removedActive, removedPassive, className)
				return nil
			}

			// 2. &learnskill all: aprende todas las skills REALES (activas + pasivas) de la clase del GM
			// con scroll oficial en ItemInfo.shn (Class=11), UseClass > 1 y 0 < DemandLv <= player.Level.
			if strings.EqualFold(arg, "all") {
				var eligibleActive []*SkillDef
				for _, sk := range cat.ByID {
					if !cat.IsRealClassActiveSkill(sk, job) {
						continue
					}
					if sk.DemandLv <= 0 || sk.DemandLv > playerLv {
						continue
					}
					eligibleActive = append(eligibleActive, sk)
				}
				sort.Slice(eligibleActive, func(i, j int) bool {
					return eligibleActive[i].ID < eligibleActive[j].ID
				})

				var eligiblePassive []*PassiveSkillDef
				for _, ps := range cat.PassivesByID {
					if !cat.IsRealClassPassiveSkill(ps, job) {
						continue
					}
					if ps.DemandLv <= 0 || ps.DemandLv > playerLv {
						continue
					}
					eligiblePassive = append(eligiblePassive, ps)
				}
				sort.Slice(eligiblePassive, func(i, j int) bool {
					return eligiblePassive[i].ID < eligiblePassive[j].ID
				})

				learnedActive := 0
				learnedPassive := 0
				skipped := 0
				for _, sk := range eligibleActive {
					if player.HasSkill(sk.ID) {
						skipped++
						continue
					}
					learnSkill(sk.ID, sk.ID, 0)
					learnedActive++
				}
				for _, ps := range eligiblePassive {
					if player.HasSkill(ps.DBID) {
						skipped++
						continue
					}
					learnSkill(ps.DBID, ps.ID, 1)
					learnedPassive++
				}

				ctx.Int1 = learnedActive + learnedPassive
				ctx.Reply = fmt.Sprintf("[GM] Learned %d active + %d passive skills for %s (Lv.%d) (skipped %d already known).",
					learnedActive, learnedPassive, className, playerLv, skipped)
				return nil
			}

			// 3. &learnskill <id>: aprende una skill puntual de la clase del GM sin exigir DemandLv.
			// IDs < 30000 = ActiveSkill.shn; IDs >= 30000 = PassiveSkill.shn (30000 + rawID).
			rawID, err := strconv.ParseUint(arg, 10, 16)
			if err != nil {
				return errors.New("Invalid skill ID. Usage: &learnskill <id|all|reset>")
			}
			skillID := uint16(rawID)

			if skillID >= PassiveSkillIDOffset {
				rawPassiveID := skillID - PassiveSkillIDOffset
				ps := cat.PassivesByID[rawPassiveID]
				if ps == nil {
					return fmt.Errorf("Passive skill ID %d (DB %d) not found in PassiveSkill.shn.", rawPassiveID, skillID)
				}
				if ps.UseClass <= 1 || !cat.CanClassUseSkill(ps.UseClass, job) {
					return fmt.Errorf("Passive skill %d (%s) cannot be learned by class %s.", ps.ID, ps.Name, className)
				}
				if player.HasSkill(ps.DBID) {
					ctx.Reply = fmt.Sprintf("[GM] Passive skill %d (%s) is already learned.", ps.ID, ps.Name)
					return nil
				}
				learnSkill(ps.DBID, ps.ID, 1)
				ctx.Int1 = int(ps.DBID)
				ctx.Reply = fmt.Sprintf("[GM] Learned passive skill %d (%s, DemandLv=%d).", ps.ID, ps.Name, ps.DemandLv)
				return nil
			}

			sk := cat.Get(skillID)
			if sk == nil {
				return fmt.Errorf("Skill ID %d not found in ActiveSkill.shn.", skillID)
			}
			if sk.UseClass <= 1 || !cat.CanClassUseSkill(sk.UseClass, job) {
				return fmt.Errorf("Skill %d (%s) cannot be learned by class %s.", sk.ID, sk.Name, className)
			}
			if player.HasSkill(sk.ID) {
				ctx.Reply = fmt.Sprintf("[GM] Skill %d (%s) is already learned.", sk.ID, sk.Name)
				return nil
			}

			learnSkill(sk.ID, sk.ID, 0)
			ctx.Int1 = int(sk.ID)
			ctx.Reply = fmt.Sprintf("[GM] Learned skill %d (%s, DemandLv=%d).", sk.ID, sk.Name, sk.DemandLv)
			return nil
		},
	})

	registerGMCommand([]string{"setabstate"}, gmCommandSpec{
		MinArgs:           1,
		Usage:             "&setabstate <idx|id|inxName|clear> [strength] [sec]",
		LogType:           7,
		DefaultAdminLevel: 50,
		Exec: func(ctx *gmContext) error {
			player := ctx.Player
			if player == nil || player.Char == nil {
				return errors.New("Character not loaded.")
			}
			if ctx.Handler == nil || ctx.Handler.dataStore == nil || ctx.Handler.dataStore.SkillCatalog == nil {
				return errors.New("SkillCatalog/AbState catalog not loaded.")
			}
			cat := ctx.Handler.dataStore.SkillCatalog
			arg := strings.TrimSpace(ctx.Args[0])

			if strings.EqualFold(arg, "clear") {
				removed := 0
				for id, st := range player.ActiveStates {
					wasPoly := st != nil && st.PolymorphID != 0
					player.RemoveAbState(id)
					if wasPoly {
						broadcastPolymorph(player.CurrentMap, player.MapObjectID, 0xFFFF, id)
					}
					if player.Client != nil {
						inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
						inform.WriteUint32(uint32(id))
						inform.WriteUint32(0)
						_ = player.Client.SendPacket(inform)
					}
					if player.CurrentMap != nil {
						resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
						resetCmd.WriteUint16(player.MapObjectID)
						resetCmd.WriteUint32(uint32(id))
						player.CurrentMap.Broadcast(resetCmd, 0)
					}
					removed++
				}
				ctx.Handler.syncPlayerAbStateParams(player)
				ctx.Reply = fmt.Sprintf("[GM] Cleared %d active AbStates.", removed)
				return nil
			}

			var def *AbStateDef
			if num, err := strconv.ParseUint(arg, 10, 16); err == nil {
				v := uint16(num)
				def = cat.LookupAbStateByIndex(v)
				if def == nil {
					for _, candidate := range cat.AbStateByIndex {
						if candidate != nil && candidate.RawID == v {
							def = candidate
							break
						}
					}
				}
			} else {
				def = cat.LookupAbState(arg)
			}
			if def == nil {
				return fmt.Errorf("AbState '%s' not found in Abstate.shn.", arg)
			}

			strength := 1
			if len(ctx.Args) >= 2 {
				if s, err := strconv.Atoi(ctx.Args[1]); err == nil && s > 0 {
					strength = s
				}
			}
			sub := cat.LookupSubAbState(def.SubAbState, strength)
			dur := 60 * time.Second
			if sub != nil && sub.KeepTimeMs > 0 {
				dur = time.Duration(sub.KeepTimeMs) * time.Millisecond
			}
			if len(ctx.Args) >= 3 {
				if sec, err := strconv.Atoi(ctx.Args[2]); err == nil && sec > 0 {
					dur = time.Duration(sec) * time.Second
				}
			}

			isBuff := def.DispelIndex != 2
			ctx.Handler.applyOneAbStateToPlayer(player, def.ID, def.InxName, strength, dur, isBuff, sub)
			ctx.Int1 = int(def.ID)
			ctx.Reply = fmt.Sprintf("[GM] Applied AbState %s (idx=%d, id=%d, str=%d, dur=%ds).",
				def.InxName, def.ID, def.RawID, strength, int(dur.Seconds()))
			return nil
		},
	})
}

// resolveDefaultMapSpawn resuelve coordenadas válidas DENTRO de destMap para &linkto sin [x] [y]:
// 1) FieldList.Respawn.Spots[0] solo si Respawn.City == destMap (ciudades como Rou/Eld/Urg; nunca usar el respawn de otra ciudad).
// 2) LinkTable.json (portal de entrada oficial a destMap, ej. QField01 -> 1521, 2067).
// 3) MapInfo.shn (RegenX, RegenY del mapa).
// 4) Primer NPC habilitado del mapa.
func (h *Handler) resolveDefaultMapSpawn(destMap string) (int, int, bool) {
	if h == nil || destMap == "" {
		return 0, 0, false
	}
	if h.fieldStore != nil {
		if entry, ok := h.fieldStore.GetField(destMap); ok && entry != nil &&
			strings.EqualFold(entry.Respawn.City, destMap) && len(entry.Respawn.Spots) > 0 {
			return entry.Respawn.Spots[0].X, entry.Respawn.Spots[0].Y, true
		}
	}
	if h.npcStore != nil {
		for _, link := range h.npcStore.GetLinks(true) {
			if strings.EqualFold(link.MapServer, destMap) || strings.EqualFold(link.MapClient, destMap) {
				if link.X > 0 || link.Y > 0 {
					return int(link.X), int(link.Y), true
				}
			}
		}
	}
	if h.dataStore != nil && h.dataStore.SHNTables != nil {
		if mapInfo := h.dataStore.SHNTables["MapInfo"]; mapInfo != nil {
			for i := range mapInfo.Rows {
				r := &mapInfo.Rows[i]
				if strings.EqualFold(r.GetString("MapName"), destMap) {
					rx := r.GetInt("RegenX")
					ry := r.GetInt("RegenY")
					if rx > 0 || ry > 0 {
						return rx, ry, true
					}
				}
			}
		}
	}
	if h.npcStore != nil {
		for _, n := range h.npcStore.GetNPCs(destMap, true) {
			if n.X > 0 || n.Y > 0 {
				return int(n.X), int(n.Y), true
			}
		}
	}
	return 0, 0, false
}
