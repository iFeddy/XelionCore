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
				h.detectNearestBossMob(player)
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
			return res
		}
	}

	// 3. UseItemChargedBuff::uib_Effect (Zone.exe VA 0x0059A000 -> so_ply_ChargedBuff @ 0x005970C0 -> ChargedEffect.shn)
	if tbl := h.getSHN("ChargedEffect"); tbl != nil {
		if row := tbl.FindRow("ItemID", inxName); row != nil {
			handle := row.GetUint16("Handle")
			keepHours := int(row.GetUint16("KeepTime_Hour"))
			effEnum := row.GetUint32("EffectEnum")
			if handle > 0 && (keepHours > 0 || effEnum == 2) && effEnum != 9 && effEnum != 27 && effEnum != 28 && effEnum != 30 && effEnum != 39 {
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
		if _, fed := h.feedPlayerMover(player, feedAmt); !fed {
			res.skipConsume = true
		}
		return res
	}

	// 5. UseItemWeaponTitleLicense (Class 16: WTL_*) -> asigna licencia al arma equipada (Box 8, slot 12)
	if info.Class == 16 && h.charRepo != nil {
		if wpn := h.findItemAt(player.Char.ID, 8, int16(Slot_Weapon)); wpn != nil {
			_ = h.charRepo.SetItemOption(wpn.ItemKey, iotWPLicenseMob, int64(srcItem.ItemID))
			_ = h.charRepo.SetItemOption(wpn.ItemKey, iotWPKillCount, 0)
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

	// 7. UseItemActionItem (Class 27: Emotion_ChargdDance*): emite acción/emote y aplica ActionEffectAbState.shn si corresponde
	if info.Class == 27 {
		var emoticonID uint8
		var itemActionID uint16
		if tbl := h.getSHN("ActionEffectItem"); tbl != nil {
			if row := tbl.FindRow("InxName", inxName); row != nil {
				if e := row.GetUint16("EmoticonID"); e > 0 {
					emoticonID = uint8(e)
				}
				if aid := row.GetUint16("ItemActionID"); aid > 0 {
					itemActionID = aid
				} else if id := row.GetUint16("ID"); id > 0 {
					itemActionID = id
				}
			}
		}
		if itemActionID > 0 {
			h.ApplyActionEffectAbStates(player, itemActionID)
		}
		if player.Client != nil && emoticonID > 0 {
			ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_ACTIONBYITEM_ACK)
			ack.WriteUint16(0x0700)
			ack.WriteByte(emoticonID)
			_ = player.Client.SendPacket(ack)
		}
		res.skipConsume = true
		return res
	}

	// 8. UseItemCapsule (Class 28: LuckyCapsule*): abre cápsula y entrega ítem al inventario
	if info.Class == 28 {
		if h.itemStore != nil {
			if rewardID := h.rollCapsuleReward(info); rewardID > 0 {
				if _, ok := h.addItemToInventory(player, rewardID, 1, nil); !ok {
					res.skipConsume = true
					res.errCode = 0x0701
					if player.Client != nil {
						h.sendPlayerNotice(player, "El inventario esta lleno. Libera un espacio para abrir el objeto.")
					}
					return res
				}
				return res
			}
		}
		res.skipConsume = true
		res.errCode = 0x0703
		return res
	}

	// 9. UseItemGBCoin (Class 29: GB_Coin01..03): acredita CasinoCoins/GBCoin y notifica al cliente
	if info.Class == 29 {
		var addCoins uint64 = 100
		if h.itemStore != nil {
			if eff, hasEff := h.itemStore.GetItemUseEffect(inxName); hasEff && eff != nil && eff.UseValueA > 0 {
				addCoins = uint64(eff.UseValueA)
			} else if info.SellPrice > 0 {
				addCoins = uint64(info.SellPrice)
			}
		}
		player.CasinoCoins += addCoins
		if player.Client != nil {
			coinCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD)
			coinCmd.WriteUint64(player.CasinoCoins)
			_ = player.Client.SendPacket(coinCmd)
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

	// Seleccionar carta Class 31 oficial desde CollectCatalog (CollectCard.shn) para que el cliente
	// la encuentre en 0x4c2f80 (Fiesta.bin.asm 0x004b373d) y reproduzca la animación completa.
	type cardCandidate struct {
		itemID    uint16
		cardID    uint16
		gradeType int
	}
	var candidates []cardCandidate
	if h.dataStore != nil && h.dataStore.CollectCatalog != nil {
		for _, cd := range h.dataStore.CollectCatalog.CardsByID {
			if cd == nil || cd.ItemInx == "" {
				continue
			}
			if info, ok := h.itemStore.GetItemInfoByName(cd.ItemInx); ok && info != nil && info.Class == 31 {
				candidates = append(candidates, cardCandidate{
					itemID:    info.ID,
					cardID:    cd.CardID,
					gradeType: cd.CardGradeType,
				})
			}
		}
	}
	if len(candidates) == 0 {
		for id := uint16(1); id < 65000; id++ {
			if info, ok := h.itemStore.GetItemInfo(id); ok && info != nil && info.Class == 31 {
				candidates = append(candidates, cardCandidate{itemID: id, gradeType: 1})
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

	chosen := candidates[rand.Intn(len(candidates))]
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
	_ = h.charRepo.SetItemOption(wpn.ItemKey, iotWPTitleID, 0)
	_ = h.charRepo.SetItemOption(wpn.ItemKey, iotWPLicenseMob, 0)
	_ = h.charRepo.SetItemOption(wpn.ItemKey, iotWPKillCount, 0)
	if player.Client != nil {
		h.sendCellChangeFull(player.Client, 8, int16(Slot_Weapon), wpn, 0xFFFF)
		delCmd := protocol.NewPacketWriter(protocol.PROTO_NC_CHARGED_DELETEWEAPONTITLE_CMD)
		delCmd.WriteUint16(uint16(8<<10) | uint16(Slot_Weapon))
		_ = player.Client.SendPacket(delCmd)
	}
}

func (h *Handler) detectNearestBossMob(player *ZonePlayer) {
	if player == nil || player.CurrentMap == nil || player.Client == nil {
		return
	}
	mobs := player.CurrentMap.GetAllMonsters()
	var nearest *ZoneMonster
	var bestDist int64 = -1
	for _, m := range mobs {
		if m == nil || m.CurHP <= 0 {
			continue
		}
		dx := int64(m.X) - int64(player.Char.XPos)
		dy := int64(m.Y) - int64(player.Char.YPos)
		d2 := dx*dx + dy*dy
		if bestDist < 0 || d2 < bestDist {
			bestDist = d2
			nearest = m
		}
	}
	if nearest != nil {
		msg := fmt.Sprintf("[BossDetect] %s (%d, %d)", nearest.Name, nearest.X, nearest.Y)
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NOTICE_CMD)
		pw.WriteByte(byte(len(msg)))
		pw.WriteBytes([]byte(msg))
		_ = player.Client.SendPacket(pw)
	}
}

func (h *Handler) rollCapsuleReward(info *item.ItemInfo) uint16 {
	if h == nil || h.itemStore == nil || info == nil {
		return 0
	}
	// 1. Tabla oficial TreasureReward.json
	if tr, ok := h.itemStore.GetContainer(info.InxName); ok && tr != nil && len(tr.Rewards) > 0 {
		chosen := tr.Rewards[rand.Intn(len(tr.Rewards))]
		if ri, ok := h.itemStore.GetItemInfoByName(chosen.ItemID); ok && ri != nil {
			return ri.ID
		}
	}
	// 2. ItemPackage.shn (si la cápsula está definida como paquete; columna oficial: ItemID)
	if tbl := h.getSHN("ItemPackage"); tbl != nil {
		if row := tbl.FindRow("ItemID", info.InxName); row != nil {
			if content := strings.TrimSpace(row.GetString("Content")); content != "" {
				if ri, ok := h.itemStore.GetItemInfoByName(content); ok && ri != nil {
					return ri.ID
				}
			}
		}
	}
	// Sin fallback inventado: si la cápsula no tiene recompensas declaradas en datos oficiales, devolver 0.
	return 0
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
