package zone

import (
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// specialUseResult resume los efectos de las subclases UseEffect::UseItem*::uib_Effect.
type specialUseResult struct {
	hpChanged   bool
	spChanged   bool
	skipConsume bool
	errCode     uint16
	warpMap     string
	warpX       int
	warpY       int
}

// applySpecialItemUseEffect ejecuta las subclases UseEffect::UseItem*::uib_Effect de Zone.exe
// (UseItemStatClear, UseItemSkillErase, UseItemAmountHP/MP, UseItemWingStone/MemoryFeather,
// UseItemByAbstate, UseItemChargedBuff, UseItemSkillScroll, UseItemHorseFood, UseItemCapsule,
// UseItemGBCoin, UseItemCardOpen, UseItemLicenseClear, WTL, BossMobDetect, MiniHouse, ActionItem, Pet).
func (h *Handler) applySpecialItemUseEffect(
	player *ZonePlayer,
	srcItem *database.Item,
	info *item.ItemInfo,
) specialUseResult {
	var res specialUseResult
	if player == nil || player.Char == nil || srcItem == nil || info == nil {
		return res
	}
	inxName := info.InxName

	// 1. ItemUseFunction.json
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
				return res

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
				return res

			case "AmountHP": // UseItemAmountHP::sp_UseAmountHP (0x0059C500): descuenta de iotAmount sin borrar hasta llegar a 0
				return h.applyAmountPoolPotion(player, srcItem, info, true)

			case "AmountMP": // UseItemAmountSP: descuenta de iotAmount sin borrar hasta llegar a 0
				return h.applyAmountPoolPotion(player, srcItem, info, false)

			case "UseSilverWings", "MemoryFeather": // UseItemWingStone / UseItemMemoryFeather
				if len(player.SavedWingLocations) > 0 {
					if loc, ok := player.SavedWingLocations[0]; ok && loc.MapID != "" {
						res.warpMap, res.warpX, res.warpY = loc.MapID, loc.X, loc.Y
						return res
					}
					for _, loc := range player.SavedWingLocations {
						if loc.MapID != "" {
							res.warpMap, res.warpX, res.warpY = loc.MapID, loc.X, loc.Y
							return res
						}
					}
				}
				targetMap := "Rou"
				if player.CurrentMap != nil && player.CurrentMap.MapID != "" {
					targetMap = player.CurrentMap.MapID
				}
				if h.dataStore != nil && h.dataStore.MiscStore != nil {
					if rc, ok := h.dataStore.MiscStore.GetRecallCoord("StageRouRecallScroll"); ok && rc != nil {
						res.warpMap, res.warpX, res.warpY = rc.MapName, rc.X, rc.Y
						return res
					}
				}
				res.warpMap, res.warpX, res.warpY = targetMap, 6445, 8630
				return res

			case "MobCardOpen": // UseItemCardOpen (Class 30: CC_Closed -> otorga una carta Class 31)
				opened, replacedInPlace := h.grantRandomMobCard(player, srcItem)
				if !opened || replacedInPlace {
					res.skipConsume = true
				}
				return res

			case "LicenceClear": // UseItemLicenseClear -> limpia licencia/título del arma equipada (Box 8, slot 12)
				h.clearEquippedWeaponTitle(player)
				return res

			case "BossMobDetect": // UseItemBossMobDetect (KQ_SoulCrystal)
				h.detectNearestBossMob(player, fn.Broadcast)
				return res

			case "NoEffect": // Firecrackers / cosméticos sin efecto adicional
				return res
			}
		}
	}

	// 1b. UseItemItemPackage (ItemPackage.shn): entrega Content x Number al inventario
	if h.openItemPackage(player, inxName) {
		return res
	}

	// 2. UseItemByAbstate::uib_Effect (Zone.exe VA 0x0059C310 -> StateItem.shn):
	//    itera TODAS las filas con ItemIDX coincidente y selecciona acumulando StaSucRate (0..1000).
	if tbl := h.getSHN("StateItem"); tbl != nil {
		type stateRow struct {
			abInx    string
			strength int
			rate     int
		}
		var matches []stateRow
		for i := range tbl.Rows {
			r := &tbl.Rows[i]
			if !strings.EqualFold(strings.TrimSpace(r.GetString("ItemIDX")), inxName) {
				continue
			}
			str := int(r.GetUint32("StaStrength"))
			if str <= 0 {
				str = 1
			}
			matches = append(matches, stateRow{
				abInx:    strings.TrimSpace(r.GetString("AbStateInx")),
				strength: str,
				rate:     int(r.GetUint16("StaSucRate")),
			})
		}
		if len(matches) > 0 {
			roll := rand.Intn(1000)
			acc := 0
			for _, m := range matches {
				rRate := m.rate
				if rRate <= 0 {
					rRate = 1000
				}
				acc += rRate
				if roll < acc {
					if abID, dur, def, sub, ok := h.resolveAbStateInfo(m.abInx, m.strength); ok && abID > 0 {
						name := m.abInx
						if def != nil {
							name = def.InxName
						}
						h.applyOneAbStateToPlayer(player, abID, name, m.strength, dur, true, sub)
					} else if abID, dur := h.resolveAbStateByInx(m.abInx); abID > 0 {
						h.applyOneAbStateToPlayer(player, abID, m.abInx, m.strength, dur, true, nil)
					}
					break
				}
			}
			return res
		}
	}

	// 3. UseItemChargedBuff::uib_Effect (Zone.exe VA 0x0059A000 -> so_ply_ChargedBuff @ 0x005970C0 -> ChargedEffect.shn)
	//    Excluye enums no-buff (9=TimedEquip, 27=EndureKit, 28=CostumeEndure, 30=Resurrection, 32=GBCoin, 36=ChatColor, 37=TermExtend, 39=Special)
	//    y permite buffs permanentes con KeepTime_Hour==0 para enums {2=AddInventory, 44=AddFriend_List, 45=VoidInvent, 46=AccountExtend}.
	if tbl := h.getSHN("ChargedEffect"); tbl != nil {
		if row := tbl.FindRow("ItemID", inxName); row != nil {
			handle := row.GetUint16("Handle")
			keepHours := int(row.GetUint16("KeepTime_Hour"))
			effEnum := row.GetUint32("EffectEnum")
			allowZeroHour := effEnum == 2 || effEnum == 44 || effEnum == 45 || effEnum == 46
			nonBuffEnum := effEnum == 0 || effEnum == 9 || effEnum == 27 || effEnum == 28 || effEnum == 30 || effEnum == 32 || effEnum == 36 || effEnum == 37 || effEnum == 39
			if handle > 0 && (keepHours > 0 || allowZeroHour) && !nonBuffEnum {
				now := time.Now()
				var endDate time.Time
				endSDT := ShineDateTimePermanent
				if keepHours > 0 {
					endDate = now.Add(time.Duration(keepHours) * time.Hour)
					endSDT = EncodeShineDateTime(endDate)
				} else {
					endDate = time.Date(2255, time.December, 31, 23, 59, 0, 0, time.Local)
				}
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
				if player.Client != nil {
					// PROTO_CHARGEDBUFF_INFO (14B, Fiesta.bin.asm 0x006d2540 / 0x004b5f4d / 0x004d9fa0):
					// +0x00 uint32 ChargedBuffKey, +0x04 uint16 ChargedBuffID (Handle),
					// +0x06 uint32 UseDate (ShineDateTime), +0x0A uint32 EndDate (ShineDateTime)
					startPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHARGED_BUFFSTART_CMD)
					startPkt.WriteUint32(buffKey)
					startPkt.WriteUint16(handle)
					startPkt.WriteUint32(EncodeShineDateTime(now))
					startPkt.WriteUint32(endSDT)
					_ = player.Client.SendPacket(startPkt)
				}
				h.recalcPlayerChargedBuffs(player)
				return res
			}
		}
	}

	// 4. UseItemHorseFood::uib_Effect (Zone.exe VA 0x00596600): Class 22 (Hay/FlyStone/Sap/Meat)
	if info.Class == 22 && h.charRepo != nil {
		var feedAmt uint16
		if h.itemStore != nil {
			if eff, hasEff := h.itemStore.GetItemUseEffect(inxName); hasEff && eff != nil && eff.UseValueA > 0 {
				feedAmt = eff.UseValueA
			}
		}
		if _, fed := h.feedPlayerMoverWithFood(player, inxName, feedAmt); !fed {
			res.skipConsume = true
		}
		return res
	}

	// 5. UseItemWeaponTitleLicense (Class 16: WTL_*) -> resuelve MobID oficial desde MobCatalog/WeaponTitleData y asigna licencia al arma equipada (Box 8, slot 12)
	if info.Class == 16 && h.charRepo != nil {
		if wpn := h.findItemAt(player.Char.ID, 8, int16(Slot_Weapon)); wpn != nil {
			mobID := h.resolveWTLMobID(info)
			opts, _ := h.charRepo.GetItemOptions(wpn.ItemKey)
			targetSlot := -1
			for i := 0; i < 3; i++ {
				kMob, _ := wpLicenseSlotOptKeys(i)
				curMob := uint16(opts[kMob])
				if curMob == mobID {
					targetSlot = i
					break
				}
				if curMob == 0 && targetSlot < 0 {
					targetSlot = i
				}
			}
			if targetSlot < 0 {
				res.skipConsume = true
				return res
			}
			kMob, kKills := wpLicenseSlotOptKeys(targetSlot)
			var licKey int64
			if srcItem != nil {
				licKey = srcItem.ItemKey
			}
			_ = h.charRepo.SetWeaponTitle(wpn.ItemKey, licKey, int16(mobID), player.Char.ID, player.Char.Name)
			_ = h.charRepo.SetItemOption(wpn.ItemKey, kMob, int64(mobID))
			_ = h.charRepo.SetItemOption(wpn.ItemKey, kKills, 0)
			h.recalcPlayerEquipStatsFromDB(player)
			if player.Client != nil {
				h.sendCellChangeFull(player.Client, 8, int16(Slot_Weapon), wpn, 0xFFFF)
			}
		} else {
			res.skipConsume = true
		}
		return res
	}

	// 6. UseItemMiniHouse (Class 18, Zone.exe UseItemMiniHouse::uib_DirectUse @ 0x00599450 -> sp_Move2MiniHouse @ 0x00534880):
	//    Mueve el ítem de MiniHouse desde Box 9 (Inventario) hacia Box 12 (INVEN_MINIHOUSE, primer slot libre >= 11),
	//    activa su duración (KeepTime_Hour de MiniHouse.shn) si es temporal y sincroniza ambos slots por CELLCHANGE_CMD.
	if info.Class == 18 {
		res.skipConsume = true
		var mhDef *MiniHouseDef
		if h.dataStore != nil && h.dataStore.MiniHouseCatalog != nil {
			mhDef = h.dataStore.MiniHouseCatalog.ByItemID[uint16(srcItem.ItemID)]
		}
		if h.charRepo != nil && player.Char != nil && srcItem.StorageType == 9 {
			box12, _ := h.charRepo.GetItemsByStorage(player.Char.ID, 12)
			used := make(map[int16]bool, len(box12))
			for _, it := range box12 {
				used[it.Storage] = true
			}
			freeSlot := int16(-1)
			for s := int16(11); s < 35; s++ {
				if !used[s] {
					freeSlot = s
					break
				}
			}
			if freeSlot >= 11 {
				oldSlot := srcItem.Storage
				if mhDef != nil && mhDef.KeepHours > 0 {
					sdt := EncodeShineDateTime(time.Now().Add(time.Duration(mhDef.KeepHours) * time.Hour))
					_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotUseableDateTime, int64(sdt))
					_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotDeleteDateTime, int64(sdt))
				}
				_ = h.charRepo.SetItemStorage(srcItem.ItemKey, 12, freeSlot)
				srcItem.StorageType = 12
				srcItem.Storage = freeSlot
				if player.Client != nil {
					h.sendCellChange(player.Client, 9, oldSlot, nil, 0xFFFF)
					h.sendCellChangeFull(player.Client, 12, freeSlot, srcItem, 0xFFFF)
				}
			}
		} else if mhDef != nil && mhDef.ItemID > 0 {
			player.TentID = mhDef.ItemID
		}
		return res
	}

	// 7. UseItemActionItem (Class 27: Emotion_ChargdDance*): resuelve ActionEffectItem (por SHINE_ITEM_ID) + ActionViewInfo + ItemAction
	if info.Class == 27 {
		emoticonID := h.resolveActionItemEmoticon(info)
		h.triggerItemActionsForItemID(player, srcItem.ItemID)
		if player.Client != nil && emoticonID > 0 {
			ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_ACTIONBYITEM_ACK)
			ack.WriteUint16(0x0700)
			ack.WriteByte(emoticonID)
			_ = player.Client.SendPacket(ack)
		}
		res.skipConsume = true
		return res
	}

	// 8. UseItemCapsule (Class 28: LuckyCapsule*): LCGroupRate+LCReward -> TreasureReward -> ItemPackage
	if info.Class == 28 {
		if h.itemStore != nil {
			if rewardID, rewardLot, rewardUpg := h.rollCapsuleReward(info); rewardID > 0 {
				created, added := h.addItemToInventory(player, rewardID, rewardLot, nil)
				if !added || created == nil {
					res.skipConsume = true
					res.errCode = 0x0701
					if player.Client != nil {
						h.sendPlayerNotice(player, "El inventario esta lleno. Libera un espacio para abrir el objeto.")
					}
					return res
				}
				if rewardUpg > 0 && h.charRepo != nil {
					_ = h.charRepo.SetItemOption(created.ItemKey, iotUpgradeGrade, int64(rewardUpg))
					if player.Client != nil {
						h.sendCellChangeFull(player.Client, 9, created.Storage, created, 0xFFFF)
					}
				}
				return res
			}
		}
		res.skipConsume = true
		res.errCode = 0x0703
		return res
	}

	// 9. UseItemGBCoin (Class 29: GB_Coin01..03): lee valor desde ChargedEffect.shn (EffectEnum==32) -> ItemUseEffect -> SellPrice
	if info.Class == 29 {
		var addCoins uint64
		if ceTbl := h.getSHN("ChargedEffect"); ceTbl != nil {
			if row := ceTbl.FindRow("ItemID", inxName); row != nil && row.GetUint32("EffectEnum") == 32 {
				if ev := row.GetUint16("EffectValue"); ev > 0 {
					addCoins = uint64(ev)
				}
			}
		}
		if addCoins == 0 && h.itemStore != nil {
			if eff, hasEff := h.itemStore.GetItemUseEffect(inxName); hasEff && eff != nil && eff.UseValueA > 0 {
				addCoins = uint64(eff.UseValueA)
			} else if info.SellPrice > 0 {
				addCoins = uint64(info.SellPrice)
			}
		}
		if addCoins == 0 {
			addCoins = 100
		}
		player.moneyMu.Lock()
		player.CasinoCoins += addCoins
		curCoins := player.CasinoCoins
		player.moneyMu.Unlock()
		if h.charRepo != nil {
			_ = h.charRepo.AddGambleCoin(player.Char.ID, srcItem.ItemKey, int64(addCoins))
		}
		if player.Client != nil {
			coinCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD)
			coinCmd.WriteUint64(curCoins)
			_ = player.Client.SendPacket(coinCmd)

			msgCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_USE_COINITEM_MESSAGE_CMD)
			msgCmd.WriteUint64(addCoins)
			_ = player.Client.SendPacket(msgCmd)
		}
		return res
	}

	// 10. UseItemPet (Class 36: P_Slime/P_Honeying/P_Kebing): invoca/guarda mascota sin consumir el ítem
	if info.Class == 36 {
		h.HandleUsePetItem(player, srcItem, info)
		res.skipConsume = true
		return res
	}

	// 11. Consumibles sociales/especiales (UseItemRoar, UseItemPropose, UseItemImmediateDivorce, UseItemGuildReName/ReType, UseItemItemPackage)
	lowerInx := strings.ToLower(inxName)
	switch {
	case strings.Contains(lowerInx, "roar") || strings.Contains(lowerInx, "shout") || strings.Contains(lowerInx, "megaphone"):
		if player.CurrentMap != nil {
			msg := fmt.Sprintf("[Roar] %s", player.Char.Name)
			pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NOTICE_CMD)
			pw.WriteByte(0)
			pw.WriteByte(byte(len(msg)))
			pw.WriteBytes([]byte(msg))
			player.CurrentMap.Broadcast(pw, 0)
		}
		return res
	case strings.Contains(lowerInx, "guildrename") || strings.Contains(lowerInx, "guildretype") ||
		strings.Contains(lowerInx, "propose") || strings.Contains(lowerInx, "divorce"):
		// Ítems que requieren diálogo/confirmación adicional: no consumir silenciosamente en USE_REQ directo
		res.skipConsume = true
		return res
	}

	// 12. UseItemSkillScroll::uib_Effect (Zone.exe VA 0x00599D30): aprende skill activa o pasiva por InxName
	// validando prerrequisitos csl_PreSkillCheck / cpl_PreSkillCheck (0x00447110 / 0x00445810) (excluyendo Class 13 SilverWings)
	if info.Class != 13 && h.dataStore != nil && h.dataStore.SkillCatalog != nil && h.charRepo != nil {
		if skDef := h.dataStore.SkillCatalog.GetByInx(inxName); skDef != nil && skDef.ID > 0 {
			if !CheckActivePreSkill(player, skDef, h.dataStore.SkillCatalog) {
				res.skipConsume = true
				res.errCode = 0x070C
				return res
			}
			newSk := &database.CharacterSkill{
				CharNo:     player.Char.ID,
				SkillNo:    skDef.ID,
				SkillLevel: 1,
			}
			player.SetLearnedSkill(newSk)
			_ = h.charRepo.SaveCharacterSkill(player.Char.ID, newSk)
			if player.Client != nil {
				pw := protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_SKILLTEACHSUC_ACK)
				pw.WriteUint16(skDef.ID)
				_ = player.Client.SendPacket(pw)
			}
			return res
		}
		if psDef := h.dataStore.SkillCatalog.GetPassiveByInx(inxName); psDef != nil {
			if !CheckPassivePreSkill(player, psDef, h.dataStore.SkillCatalog) {
				res.skipConsume = true
				res.errCode = 0x070C
				return res
			}
			oldSnap := snapshotPlayerParams(player)
			newSk := &database.CharacterSkill{
				CharNo:     player.Char.ID,
				SkillNo:    psDef.DBID,
				SkillLevel: 1,
			}
			player.SetLearnedSkill(newSk)
			_ = h.charRepo.SaveCharacterSkill(player.Char.ID, newSk)
			player.RecalculatePassiveStats(h.dataStore)
			sendPlayerParamDiffs(player, oldSnap)
			if player.Client != nil {
				pw := protocol.NewPacketWriter(protocol.PROTO_NC_SKILL_SKILL_LEARNSUC_CMD)
				pw.WriteUint16(psDef.ID)
				pw.WriteByte(1)
				_ = player.Client.SendPacket(pw)
			}
			return res
		}
	}

	return res
}

// applyAmountPoolPotion implementa UseItemAmountHP / UseItemAmountMP (Class 24):
// descuenta solo lo restaurado de iotAmount y conserva el ítem hasta que el pool llegue a 0.
func (h *Handler) applyAmountPoolPotion(player *ZonePlayer, srcItem *database.Item, info *item.ItemInfo, isHP bool) specialUseResult {
	var res specialUseResult
	if player == nil || player.Char == nil || srcItem == nil {
		return res
	}
	var needed int
	if isHP {
		if player.MaxHP <= 0 || player.Char.CurHP >= player.MaxHP {
			res.skipConsume = true
			return res
		}
		needed = player.MaxHP - player.Char.CurHP
	} else {
		if player.MaxSP <= 0 || player.Char.CurSP >= player.MaxSP {
			res.skipConsume = true
			return res
		}
		needed = player.MaxSP - player.Char.CurSP
	}

	var curAmt uint32
	if h.charRepo != nil && srcItem.ItemKey > 0 {
		if opts, err := h.charRepo.GetItemOptions(srcItem.ItemKey); err == nil {
			if v, ok := opts[iotAmount]; ok && v > 0 {
				curAmt = uint32(v)
			}
		}
	}
	if curAmt == 0 {
		if info != nil && info.MaxLot > 0 {
			curAmt = info.MaxLot
		} else if h.itemStore != nil && info != nil {
			if eff, ok := h.itemStore.GetItemUseEffect(info.InxName); ok && eff != nil && eff.UseValueA > 0 {
				curAmt = uint32(eff.UseValueA)
			}
		}
		if curAmt == 0 {
			res.skipConsume = true
			return res
		}
	}

	heal := needed
	if uint32(heal) > curAmt {
		heal = int(curAmt)
	}
	if isHP {
		player.Char.CurHP += heal
		if player.Char.CurHP > player.MaxHP {
			player.Char.CurHP = player.MaxHP
		}
		res.hpChanged = true
	} else {
		player.Char.CurSP += heal
		if player.Char.CurSP > player.MaxSP {
			player.Char.CurSP = player.MaxSP
		}
		res.spChanged = true
	}

	rem := curAmt - uint32(heal)
	if rem > 0 {
		if h.charRepo != nil && srcItem.ItemKey > 0 {
			_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotAmount, int64(rem))
		}
		if player.Client != nil {
			h.sendCellChangeFull(player.Client, srcItem.StorageType, srcItem.Storage, srcItem, 0xFFFF)
		}
		res.skipConsume = true
	}
	return res
}

func (h *Handler) grantRandomMobCard(player *ZonePlayer, srcItem *database.Item) (bool, bool) {
	if h == nil || player == nil || h.itemStore == nil {
		return false, false
	}
	sendCardOpenErr := func(code uint16) {
		if player.Client == nil {
			return
		}
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_COLLECT_CARDOPEN_CMD)
		pw.WriteUint16(code)
		pw.WriteByte(0)
		_ = player.Client.SendPacket(pw)
	}

	// Seleccionar carta Class 31 oficial desde CollectCatalog (CollectCard.shn + CollectCardDropRate.shn)
	// ponderada por DropRate para que el cliente la encuentre en 0x4c2f80 (Fiesta.bin.asm 0x004b373d).
	type cardCandidate struct {
		itemID    uint16
		cardID    uint16
		gradeType int
		weight    int
	}
	var candidates []cardCandidate
	totalWeight := 0
	if h.dataStore != nil && h.dataStore.CollectCatalog != nil {
		for _, cd := range h.dataStore.CollectCatalog.CardsByID {
			if cd == nil || cd.ItemInx == "" {
				continue
			}
			if info, ok := h.itemStore.GetItemInfoByName(cd.ItemInx); ok && info != nil && info.Class == 31 {
				w := int(cd.DropRate)
				if w <= 0 {
					w = 1
				}
				candidates = append(candidates, cardCandidate{
					itemID:    info.ID,
					cardID:    cd.CardID,
					gradeType: cd.CardGradeType,
					weight:    w,
				})
				totalWeight += w
			}
		}
	}
	if len(candidates) == 0 {
		for id := uint16(1); id < 65000; id++ {
			if info, ok := h.itemStore.GetItemInfo(id); ok && info != nil && info.Class == 31 {
				candidates = append(candidates, cardCandidate{itemID: id, gradeType: 1, weight: 1})
				totalWeight++
				if len(candidates) >= 64 {
					break
				}
			}
		}
	}
	if len(candidates) == 0 {
		sendCardOpenErr(0x2B81)
		return false, false
	}

	chosen := candidates[0]
	if totalWeight > 0 {
		roll := rand.Intn(totalWeight)
		acc := 0
		for _, cand := range candidates {
			acc += cand.weight
			if roll < acc {
				chosen = cand
				break
			}
		}
	}
	replacedInPlace := false
	newCard, ok := h.addItemToInventory(player, chosen.itemID, 1, nil)
	if (!ok || newCard == nil) && srcItem != nil && srcItem.Flags <= 1 && srcItem.StorageType == 9 && srcItem.Storage >= 0 && srcItem.Storage < playerBagMaxSlots(player, 9) && h.charRepo != nil {
		// Si es 1 sola carta cerrada en una mochila habilitada llena, reemplazarla in-place en su mismo slot
		if err := h.charRepo.DeleteItem(srcItem.ItemKey); err == nil {
			if player.Client != nil {
				h.sendCellChange(player.Client, srcItem.StorageType, srcItem.Storage, nil, 0xFFFF)
			}
			newCard, ok = h.addItemToInventory(player, chosen.itemID, 1, nil)
			replacedInPlace = true
		}
	}
	if !ok || newCard == nil {
		// 0xC407 solo reconoce códigos 0x2B80..0x2B82 en el cliente; cerramos la UI limpiamente con 0x2B81
		// y avisamos por notice que el inventario está lleno sin consumir la carta cerrada.
		sendCardOpenErr(0x2B81)
		if player.Client != nil {
			h.sendPlayerNotice(player, "El inventario esta lleno. Libera un espacio para abrir la carta.")
		}
		return false, replacedInPlace
	}

	// Calcular estrellas (CollectCardStarRate.shn) y número de serie oficial de la carta
	star := byte(1)
	if h.dataStore != nil && h.dataStore.CollectCatalog != nil {
		star = h.dataStore.CollectCatalog.RollStar(chosen.gradeType)
	}
	var serial uint32 = uint32(newCard.ItemKey)
	if h.charRepo != nil && chosen.cardID > 0 {
		var nextSerial int64 = 1
		if serials, err := h.charRepo.GetCollectionSerialList(); err == nil {
			nextSerial = serials[int(chosen.cardID)] + 1
		}
		_ = h.charRepo.SetCollectionSerialCount(int(chosen.cardID), nextSerial)
		serial = uint32(nextSerial)
	}
	if h.charRepo != nil && newCard.ItemKey > 0 {
		_ = h.charRepo.SetItemOption(newCard.ItemKey, iotCardStar, int64(star))
		_ = h.charRepo.SetItemOption(newCard.ItemKey, iotCardSerial, int64(serial))
	}
	if player.Client != nil {
		// 1. Actualizar celda en Box 9 con Star + Serial (5B) para que Fiesta.bin 0x004b3708 los lea
		h.sendCellChangeFull(player.Client, newCard.StorageType, newCard.Storage, newCard, 0xFFFF)

		// 2. Emitir PROTO_NC_COLLECT_CARDOPEN_CMD (0xC407): err=0x2B80 (éxito), Slot=Box9 slot, CardInform
		//    (Fiesta.bin.asm 0x004b36e0..0x004b3768: sin este paquete la animación queda en blanco bloqueada)
		openPkt := protocol.NewPacketWriter(protocol.PROTO_NC_COLLECT_CARDOPEN_CMD)
		openPkt.WriteUint16(0x2B80)
		openPkt.WriteByte(byte(newCard.Storage))
		openPkt.WriteUint16(newCard.ItemID)
		openPkt.WriteBytes(h.buildItemAttrFromDB(newCard))
		_ = player.Client.SendPacket(openPkt)
	}
	return true, replacedInPlace
}

func (h *Handler) clearEquippedWeaponTitle(player *ZonePlayer) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	wpn := h.findItemAt(player.Char.ID, 8, int16(Slot_Weapon))
	if wpn == nil {
		return
	}
	opts, _ := h.charRepo.GetItemOptions(wpn.ItemKey)
	for i := 0; i < 3; i++ {
		kMob, kKills := wpLicenseSlotOptKeys(i)
		if m := uint16(opts[kMob]); m > 0 {
			_ = h.charRepo.ClearWeaponTitle(wpn.ItemKey, int16(m), 0, 0, 0, 0)
		}
		_ = h.charRepo.SetItemOption(wpn.ItemKey, kMob, 0)
		_ = h.charRepo.SetItemOption(wpn.ItemKey, kKills, 0)
	}
	_ = h.charRepo.SetItemOption(wpn.ItemKey, iotWPTitleID, 0)
	_ = h.charRepo.SetItemOption(wpn.ItemKey, iotWPTitleGrade, 0)
	h.recalcPlayerEquipStatsFromDB(player)
	if player.Client != nil {
		h.sendCellChangeFull(player.Client, 8, int16(Slot_Weapon), wpn, 0xFFFF)
		delCmd := protocol.NewPacketWriter(protocol.PROTO_NC_CHARGED_DELETEWEAPONTITLE_CMD)
		delCmd.WriteUint16(uint16(8<<10) | uint16(Slot_Weapon))
		_ = player.Client.SendPacket(delCmd)
	}
}

func (h *Handler) detectNearestBossMob(player *ZonePlayer, broadcast bool) {
	if player == nil || player.CurrentMap == nil || player.Client == nil {
		return
	}
	mobs := player.CurrentMap.GetAllMonsters()
	var nearestBoss *ZoneMonster
	var bestBossDist int64 = -1
	var nearestAny *ZoneMonster
	var bestAnyDist int64 = -1
	for _, m := range mobs {
		if m == nil || m.CurHP <= 0 {
			continue
		}
		dx := int64(m.X) - int64(player.Char.XPos)
		dy := int64(m.Y) - int64(player.Char.YPos)
		d2 := dx*dx + dy*dy
		isBoss := m.Rank >= 2 || m.GradeType >= 2
		if isBoss && (bestBossDist < 0 || d2 < bestBossDist) {
			bestBossDist = d2
			nearestBoss = m
		}
		if bestAnyDist < 0 || d2 < bestAnyDist {
			bestAnyDist = d2
			nearestAny = m
		}
	}
	chosen := nearestBoss
	if chosen == nil {
		chosen = nearestAny
	}
	if chosen != nil {
		msg := fmt.Sprintf("[BossDetect] %s (%d, %d)", chosen.Name, chosen.X, chosen.Y)
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NOTICE_CMD)
		pw.WriteByte(0)
		pw.WriteByte(byte(len(msg)))
		pw.WriteBytes([]byte(msg))
		if broadcast {
			player.CurrentMap.Broadcast(pw, 0)
		} else {
			_ = player.Client.SendPacket(pw)
		}
	}
}

// resolveWTLMobID traduce un ítem Class 16 (WTL_<MobInx>) al MobID oficial de MobInfo.shn / WeaponTitleData.shn.
func (h *Handler) resolveWTLMobID(info *item.ItemInfo) uint16 {
	if info == nil {
		return 0
	}
	mobInx := strings.TrimPrefix(info.InxName, "WTL_")
	if mobInx != "" && mobInx != info.InxName && h != nil && h.dataStore != nil && h.dataStore.MobCatalog != nil {
		if tmpl := h.dataStore.MobCatalog.ByInx[strings.ToLower(mobInx)]; tmpl != nil && tmpl.ID > 0 {
			return tmpl.ID
		}
	}
	return info.ID
}

// resolveActionItemEmoticon busca el índice de emote en ActionViewInfo.shn para un ítem de acción (Class 27).
func (h *Handler) resolveActionItemEmoticon(info *item.ItemInfo) uint8 {
	if h == nil || info == nil {
		return 0
	}
	if avTbl := h.getSHN("ActionViewInfo"); avTbl != nil {
		lowerInx := strings.ToLower(info.InxName)
		for i := range avTbl.Rows {
			r := &avTbl.Rows[i]
			avInx := strings.ToLower(strings.TrimSpace(r.GetString("InxName")))
			if avInx == "" {
				continue
			}
			if avInx == lowerInx || strings.Contains(lowerInx, avInx) {
				if idx := r.GetByte("nIndex"); idx > 0 {
					return idx
				}
			}
		}
	}
	return 0
}

// rollCapsuleReward implementa CLCReward::clcr_GetRandomLCRewardData (LCGroupRate.shn + LCReward.shn),
// con fallback a TreasureReward.json (ponderado por Rate + UpgradeMin..UpgradeMax) e ItemPackage.shn.
func (h *Handler) rollCapsuleReward(info *item.ItemInfo) (uint16, uint32, uint8) {
	if h == nil || h.itemStore == nil || info == nil {
		return 0, 0, 0
	}
	// 1. Tabla oficial LuckyCapsule: LCGroupRate.shn (Item_ID -> LCR_Group, LCR_Rate) + LCReward.shn (LCR_Group -> Item_Inx, LCR_Lot)
	if grpTbl, rewTbl := h.getSHN("LCGroupRate"), h.getSHN("LCReward"); grpTbl != nil && rewTbl != nil {
		type lcGrp struct {
			group uint8
			rate  uint32
		}
		var groups []lcGrp
		var totalRate uint32
		for i := range grpTbl.Rows {
			r := &grpTbl.Rows[i]
			if r.GetUint32("Item_ID") == uint32(info.ID) {
				rate := r.GetUint32("LCR_Rate")
				if rate > 0 {
					groups = append(groups, lcGrp{group: r.GetByte("LCR_Group"), rate: rate})
					totalRate += rate
				}
			}
		}
		if len(groups) > 0 && totalRate > 0 {
			roll := uint32(rand.Int63n(int64(totalRate)))
			var acc uint32
			chosenGrp := groups[0].group
			for _, g := range groups {
				acc += g.rate
				if roll < acc {
					chosenGrp = g.group
					break
				}
			}
			type lcItem struct {
				itemID uint16
				lot    uint32
			}
			var pool []lcItem
			for i := range rewTbl.Rows {
				r := &rewTbl.Rows[i]
				if r.GetByte("LCR_Group") != chosenGrp {
					continue
				}
				inx := strings.TrimSpace(r.GetString("Item_Inx"))
				if ri, ok := h.itemStore.GetItemInfoByName(inx); ok && ri != nil {
					lot := uint32(r.GetByte("LCR_Lot"))
					if lot == 0 {
						lot = 1
					}
					pool = append(pool, lcItem{itemID: ri.ID, lot: lot})
				}
			}
			if len(pool) > 0 {
				pick := pool[rand.Intn(len(pool))]
				return pick.itemID, pick.lot, 0
			}
		}
	}

	// 2. Tabla oficial TreasureReward.json (selección ponderada por Rate + Lot + UpgradeMin..UpgradeMax)
	if tr, ok := h.itemStore.GetContainer(info.InxName); ok && tr != nil && len(tr.Rewards) > 0 {
		totalRate := 0
		for _, r := range tr.Rewards {
			if r.Rate > 0 {
				totalRate += r.Rate
			}
		}
		var chosen *item.TreasureRewardItem
		if totalRate > 0 {
			roll := rand.Intn(totalRate)
			acc := 0
			for i := range tr.Rewards {
				if tr.Rewards[i].Rate <= 0 {
					continue
				}
				acc += tr.Rewards[i].Rate
				if roll < acc {
					chosen = &tr.Rewards[i]
					break
				}
			}
		}
		if chosen == nil {
			chosen = &tr.Rewards[rand.Intn(len(tr.Rewards))]
		}
		if ri, ok := h.itemStore.GetItemInfoByName(chosen.ItemID); ok && ri != nil {
			lot := uint32(chosen.Lot)
			if lot == 0 {
				lot = 1
			}
			var upg uint8
			if chosen.UpgradeMax >= chosen.UpgradeMin && chosen.UpgradeMax > 0 {
				u := chosen.UpgradeMin
				if chosen.UpgradeMax > chosen.UpgradeMin {
					u += rand.Intn(chosen.UpgradeMax - chosen.UpgradeMin + 1)
				}
				if u > 0 {
					upg = uint8(u)
				}
			}
			return ri.ID, lot, upg
		}
	}
	// 3. ItemPackage.shn (si la cápsula está definida como paquete; columna oficial: ItemID)
	if tbl := h.getSHN("ItemPackage"); tbl != nil {
		if row := tbl.FindRow("ItemID", info.InxName); row != nil {
			if content := strings.TrimSpace(row.GetString("Content")); content != "" {
				if ri, ok := h.itemStore.GetItemInfoByName(content); ok && ri != nil {
					lot := row.GetUint32("Number")
					if lot == 0 {
						lot = 1
					}
					return ri.ID, lot, 0
				}
			}
		}
	}
	// Sin fallback inventado: si la cápsula no tiene recompensas declaradas en datos oficiales, devolver 0.
	return 0, 0, 0
}

// tickMinimonAutoUse ejecuta UseItemMinimon_NormalRoutine / ChargedRoutine desde el GameLoop (1s):
// consume automáticamente pociones configuradas en MinimonNormalSlots / MinimonChargedSlots cuando HP < 70% o SP < 50%.
func (h *Handler) tickMinimonAutoUse(player *ZonePlayer, now time.Time) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil || h.itemStore == nil {
		return
	}
	if player.State == 3 || !player.hasActiveMinimonAutoUse() {
		return
	}
	if !player.LastMinimonUseAt.IsZero() && now.Sub(player.LastMinimonUseAt) < 3*time.Second {
		return
	}
	needHP := player.MaxHP > 0 && player.Char.CurHP*100 < player.MaxHP*70
	needSP := player.MaxSP > 0 && player.Char.CurSP*100 < player.MaxSP*50
	if !needHP && !needSP {
		return
	}

	trySlots := func(slots [12]uint16) bool {
		for _, itemID := range slots {
			if itemID == 0 {
				continue
			}
			info, ok := h.itemStore.GetItemInfo(itemID)
			if !ok || info == nil {
				continue
			}
			// Validar contra tabla oficial MinimonAutoUseItem.shn (296 ítems permitidos)
			if !h.isAllowedMinimonAutoUseItem(info.InxName) {
				continue
			}
			eff, hasEff := h.itemStore.GetItemUseEffect(info.InxName)
			if !hasEff || eff == nil {
				continue
			}
			recoversHP := (eff.UseEffectA == 0 && eff.UseValueA > 0) || eff.UseEffectA == 7
			recoversSP := (eff.UseEffectA == 1 && eff.UseValueA > 0) || (eff.UseEffectB == 1 && eff.UseValueB > 0) || eff.UseEffectA == 7
			if (needHP && !recoversHP) && (needSP && !recoversSP) {
				continue
			}
			items, err := h.charRepo.GetCharacterItems(player.Char.ID)
			if err != nil {
				continue
			}
			var found *database.Item
			for _, it := range items {
				if it != nil && it.StorageType == 9 && it.ItemID == itemID && it.Flags > 0 {
					found = it
					break
				}
			}
			if found == nil {
				continue
			}
			if recoversHP && needHP {
				add := int(eff.UseValueA)
				if eff.UseEffectA == 7 {
					add = player.MaxHP
				}
				player.Char.CurHP += add
				if player.Char.CurHP > player.MaxHP {
					player.Char.CurHP = player.MaxHP
				}
				if player.Client != nil {
					hpPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
					hpPkt.WriteUint32(uint32(player.Char.CurHP))
					hpPkt.WriteUint16(player.NextHPChangeOrder())
					_ = player.Client.SendPacket(hpPkt)
				}
			}
			if recoversSP && needSP {
				add := int(eff.UseValueA)
				if eff.UseEffectB == 1 && eff.UseValueB > 0 {
					add = int(eff.UseValueB)
				}
				if eff.UseEffectA == 7 {
					add = player.MaxSP
				}
				player.Char.CurSP += add
				if player.Char.CurSP > player.MaxSP {
					player.Char.CurSP = player.MaxSP
				}
				if player.Client != nil {
					spPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
					spPkt.WriteUint32(uint32(player.Char.CurSP))
					_ = player.Client.SendPacket(spPkt)
				}
			}
			h.consumeItemUnits(player, found, 1)
			player.LastMinimonUseAt = now
			return true
		}
		return false
	}

	if !trySlots(player.MinimonNormalSlots) {
		trySlots(player.MinimonChargedSlots)
	}
}

// isAllowedMinimonAutoUseItem valida si un ítem está permitido en MinimonAutoUseItem.shn (ItemIDX).
func (h *Handler) isAllowedMinimonAutoUseItem(inxName string) bool {
	if h == nil || inxName == "" {
		return false
	}
	tbl := h.getSHN("MinimonAutoUseItem")
	if tbl == nil || len(tbl.Rows) == 0 {
		return true // sin tabla cargada en tests aislados
	}
	return tbl.FindRow("ItemIDX", inxName) != nil
}

// resolveAbStateByInx busca un AbState por InxName en SkillCatalog / AbState.shn y devuelve (AbStataIndex/ID, duración).
func (h *Handler) resolveAbStateByInx(inxName string) (uint16, time.Duration) {
	if inxName == "" {
		return 0, 60 * time.Second
	}
	if h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if def := h.dataStore.SkillCatalog.LookupAbState(inxName); def != nil && def.ID > 0 {
			dur := 60 * time.Second
			if sub := h.dataStore.SkillCatalog.LookupSubAbState(def.SubAbState, 1); sub != nil && sub.KeepTimeMs > 0 {
				dur = time.Duration(sub.KeepTimeMs) * time.Millisecond
			} else if def.KeepTimeRatio > 0 {
				dur = time.Duration(def.KeepTimeRatio) * time.Millisecond
			}
			return def.ID, dur
		}
	}
	if tbl := h.getSHN("AbState"); tbl != nil {
		if row := tbl.FindRow("InxName", inxName); row != nil {
			id := uint16(row.GetInt("AbStataIndex"))
			if id == 0 {
				id = row.GetUint16("ID")
			}
			ms := int(row.GetUint32("KeepTimeRatio"))
			if ms <= 0 {
				ms = 60000
			}
			return id, time.Duration(ms) * time.Millisecond
		}
	}
	return 0, 60 * time.Second
}

// resolveAbStateDuration busca la duración oficial de un AbState por ID en SkillCatalog / AbState.shn.
func (h *Handler) resolveAbStateDuration(abID uint16) (string, time.Duration) {
	if abID == 0 {
		return "", 60 * time.Second
	}
	if h != nil && h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if def := h.dataStore.SkillCatalog.LookupAbStateByAnyID(abID); def != nil {
			dur := 60 * time.Second
			if sub := h.dataStore.SkillCatalog.LookupSubAbState(def.SubAbState, 1); sub != nil && sub.KeepTimeMs > 0 {
				dur = time.Duration(sub.KeepTimeMs) * time.Millisecond
			} else if def.KeepTimeRatio > 0 {
				dur = time.Duration(def.KeepTimeRatio) * time.Millisecond
			}
			return def.InxName, dur
		}
	}
	if tbl := h.getSHN("AbState"); tbl != nil {
		for i := range tbl.Rows {
			r := &tbl.Rows[i]
			if uint16(r.GetInt("AbStataIndex")) == abID || r.GetUint16("ID") == abID {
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
