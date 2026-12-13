package zone

import (
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// applySpecialItemUseEffect ejecuta las subclases UseEffect::UseItem*::uib_Effect de Zone.exe
// (UseItemStatClear, UseItemSkillErase, UseItemAmountHP/MP, UseItemWingStone/MemoryFeather,
// UseItemByAbstate, UseItemChargedBuff, UseItemSkillScroll, UseItemHorseFood).
// Devuelve (hpChanged, spChanged, postWarpMap, postWarpX, postWarpY).
func (h *Handler) applySpecialItemUseEffect(
	player *ZonePlayer,
	srcItem *database.Item,
	info *item.ItemInfo,
) (hpChanged bool, spChanged bool, warpMap string, warpX int, warpY int) {
	if player == nil || player.Char == nil || srcItem == nil || info == nil {
		return false, false, "", 0, 0
	}
	inxName := info.InxName

	// 1. ItemUseFunction.json (UseItemStatClear, UseItemSkillErase, UseItemAmountHP/MP, UseItemWingStone/MemoryFeather)
	if h.itemStore != nil {
		if fn, ok := h.itemStore.GetUseFunction(inxName); ok && fn != nil {
			switch fn.UseFunction {
			case "StatClearStat": // UseItemStatClear::uib_DirectUse (0x00599990)
				totalSpent := int(player.Char.TCharacter.Strength) + int(player.Char.TCharacter.Constitute) +
					int(player.Char.TCharacter.Dexterity) + int(player.Char.TCharacter.Intelligence) + int(player.Char.TCharacter.MentalPower)
				if totalSpent > 0 {
					newFree := int(player.Char.TCharacter.RedistributePoint) + totalSpent
					if newFree > 255 {
						newFree = 255
					}
					player.Char.TCharacter.Strength = 0
					player.Char.TCharacter.Constitute = 0
					player.Char.TCharacter.Dexterity = 0
					player.Char.TCharacter.Intelligence = 0
					player.Char.TCharacter.MentalPower = 0
					player.Char.TCharacter.RedistributePoint = newFree
					player.Str, player.End, player.Dex, player.Int, player.Spr = 0, 0, 0, 0, 0
					if h.charRepo != nil {
						_ = h.charRepo.SaveCharFreeStats(player.Char.ID, 0, 0, 0, 0, 0, byte(newFree))
					}
					h.sendRemainStatPoints(player)
					h.syncPlayerEquipsAndStats(player)
				}
				return false, false, "", 0, 0

			case "StatClearEmpow": // UseItemSkillErase::uib_Effect (0x0059A1C0)
				if h.charRepo != nil {
					if skills, err := h.charRepo.GetCharacterSkills(player.Char.ID); err == nil {
						for _, sk := range skills {
							if sk != nil && (sk.SkillPowerDemage > 0 || sk.SkillPowerCoolTime > 0 || sk.SkillPowerSP > 0 || sk.SkillPowerKeepTime > 0) {
								sk.SkillPowerDemage = 0
								sk.SkillPowerCoolTime = 0
								sk.SkillPowerSP = 0
								sk.SkillPowerKeepTime = 0
								_ = h.charRepo.SaveCharacterSkill(player.Char.ID, sk)
							}
						}
					}
				}
				return false, false, "", 0, 0

			case "AmountHP": // UseItemAmountHP::sp_UseAmountHP (0x0059C500)
				if player.MaxHP > 0 && player.Char.CurHP < player.MaxHP {
					player.Char.CurHP = player.MaxHP
					hpChanged = true
				}
				return hpChanged, false, "", 0, 0

			case "AmountMP": // UseItemAmountMP
				if player.MaxSP > 0 && player.Char.CurSP < player.MaxSP {
					player.Char.CurSP = player.MaxSP
					spChanged = true
				}
				return false, spChanged, "", 0, 0

			case "UseSilverWings", "MemoryFeather": // UseItemWingStone (0x0059A270) / UseItemMemoryFeather (0x0059A320)
				targetMap := "RouN"
				if player.CurrentMap != nil && player.CurrentMap.MapID != "" {
					targetMap = player.CurrentMap.MapID
				}
				if h.dataStore != nil && h.dataStore.MiscStore != nil {
					if rc, ok := h.dataStore.MiscStore.GetRecallCoord("StageRouRecallScroll"); ok && rc != nil {
						return false, false, rc.MapName, rc.X, rc.Y
					}
				}
				return false, false, targetMap, 6445, 8630
			}
		}
	}

	// 2. UseItemByAbstate::uib_Effect (Zone.exe VA 0x0059C310 -> StateItem.shn)
	if tbl := h.getSHN("StateItem"); tbl != nil {
		if row := tbl.FindRow("ItemIDX", inxName); row != nil {
			sucRate := int(row.GetUint16("StaSucRate"))
			if sucRate == 0 || rand.Intn(1000) < sucRate {
				abInx := strings.TrimSpace(row.GetString("AbStateInx"))
				strength := int(row.GetUint32("StaStrength"))
				if strength <= 0 {
					strength = 1
				}
				if abID, dur := h.resolveAbStateByInx(abInx); abID > 0 {
					h.applyOneAbStateToPlayer(player, abID, abInx, strength, dur, true, nil)
				}
			}
			return false, false, "", 0, 0
		}
	}

	// 3. UseItemChargedBuff::uib_Effect (Zone.exe VA 0x0059A000 -> so_ply_ChargedBuff @ 0x005970C0 -> ChargedEffect.shn)
	if tbl := h.getSHN("ChargedEffect"); tbl != nil {
		if row := tbl.FindRow("ItemID", inxName); row != nil {
			handle := row.GetUint16("Handle")
			keepHours := int(row.GetUint16("KeepTime_Hour"))
			effEnum := row.GetUint32("EffectEnum")
			// Solo buffs consumibles con duración > 0 (excluir costumes enum=9, weapon endure enum=27/28, revive=30, classchange=39)
			if handle > 0 && keepHours > 0 && effEnum != 9 && effEnum != 27 && effEnum != 28 && effEnum != 30 && effEnum != 39 {
				dur := time.Duration(keepHours) * time.Hour
				now := time.Now()
				endDate := now.Add(dur)
				buffKey := uint32(handle)
				if h.charRepo != nil {
					_ = h.charRepo.SetChargedBuff(player.Char.ID, int(buffKey), int16(handle), now, endDate)
				}
				if player.ActiveChargedBuffs == nil {
					player.ActiveChargedBuffs = make(map[uint32]*database.ChargedBuffData)
				}
				player.ActiveChargedBuffs[buffKey] = &database.ChargedBuffData{
					Key:     int(buffKey),
					ID:      int16(handle),
					UseDate: now,
					EndDate: endDate,
				}
				// Emitir PROTO_NC_CHARGED_BUFFSTART_CMD (0x9003, 14B PROTO_CHARGEDBUFF_INFO)
				// para que el cliente muestre inmediatamente el buff pago y su tiempo pendiente en el menú.
				if player.Client != nil {
					keepSec := uint32(dur.Seconds())
					startPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHARGED_BUFFSTART_CMD)
					startPkt.WriteUint16(handle)
					startPkt.WriteUint32(keepSec)
					startPkt.WriteUint32(keepSec)
					startPkt.WriteUint32(buffKey)
					_ = player.Client.SendPacket(startPkt)
				}
				return false, false, "", 0, 0
			}
		}
	}

	// 4. UseItemSkillScroll::uib_Effect (Zone.exe VA 0x00599D30): Class 13 aprende skill por InxName
	if info.Class == 13 && h.dataStore != nil && h.dataStore.SkillCatalog != nil && h.charRepo != nil {
		if skDef := h.dataStore.SkillCatalog.GetByInx(inxName); skDef != nil && skDef.ID > 0 {
			_ = h.charRepo.SaveCharacterSkill(player.Char.ID, &database.CharacterSkill{
				CharNo:     player.Char.ID,
				SkillNo:    skDef.ID,
				SkillLevel: 1,
			})
			if player.Client != nil {
				pw := protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_SKILLTEACHSUC_ACK)
				pw.WriteUint16(skDef.ID)
				_ = player.Client.SendPacket(pw)
			}
			return false, false, "", 0, 0
		}
	}

	// 5. UseItemHorseFood::uib_Effect (Zone.exe VA 0x00596600): Class 26 recarga durabilidad de montura equipada
	if info.Class == 26 && h.charRepo != nil {
		if mover := h.findItemAt(player.Char.ID, 8, 28); mover != nil {
			_ = h.charRepo.SetItemOption(mover.ItemKey, iotEndureEndTime, int64(time.Now().Add(24*time.Hour).Unix()))
			if player.Client != nil {
				h.sendCellChange(player.Client, 8, 28, mover, 0xFFFF)
			}
		}
		return false, false, "", 0, 0
	}

	return false, false, "", 0, 0
}

// resolveAbStateByInx busca un AbState por InxName en AbState.shn y devuelve (ID, duración).
func (h *Handler) resolveAbStateByInx(inxName string) (uint16, time.Duration) {
	if inxName == "" {
		return 0, 60 * time.Second
	}
	if tbl := h.getSHN("AbState"); tbl != nil {
		if row := tbl.FindRow("InxName", inxName); row != nil {
			id := row.GetUint16("ID")
			ms := int(row.GetUint32("KeepTimeRatio"))
			if ms <= 0 {
				ms = 60000
			}
			return id, time.Duration(ms) * time.Millisecond
		}
	}
	return 0, 60 * time.Second
}

// resolveAbStateDuration busca la duración oficial (KeepTimeRatio ms) de un AbState por ID en AbState.shn.
func (h *Handler) resolveAbStateDuration(abID uint16) (string, time.Duration) {
	if abID == 0 {
		return "", 60 * time.Second
	}
	if tbl := h.getSHN("AbState"); tbl != nil {
		for i := range tbl.Rows {
			r := &tbl.Rows[i]
			if r.GetUint16("ID") == abID {
				ms := int(r.GetUint32("KeepTimeRatio"))
				if ms <= 0 {
					ms = 60000
				}
				return strings.TrimSpace(r.GetString("InxName")), time.Duration(ms) * time.Millisecond
			}
		}
	}
	return "", 60 * time.Second
}
