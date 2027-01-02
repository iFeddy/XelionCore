package zone

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// miniHouseEmotionSeat registra qué mueble y asiento (pos) ocupa un jugador en una MiniHouse.
type miniHouseEmotionSeat struct {
	FurnitureHnd uint16
	Pos          byte
	EmoNo        byte
}

// miniHouseState mantiene el estado vivo en memoria de la MiniHouse de un dueño.
type miniHouseState struct {
	OwnerCharNo      int
	OwnerName        string
	HouseHandle      uint16
	HouseID          uint16
	Level            uint8
	MaxGuests        uint8
	Password         string
	Title            string
	Notify           string
	ItemInfoClose    uint8
	ArrangeMode      bool
	PortalOpen       bool
	OpenPortalItemID uint16
	Active           bool
	CastingEnd       time.Time
	Guests           map[uint16]bool
	Kicked           map[uint32]bool // charNo
	PrevLocation     map[uint32]struct {
		MapID string
		X, Y  int
	}
	FurnitureLocs     map[uint16][16]byte             // furnitureHandle -> 16-byte SHINE_SPACE_TYPE
	FurnitureItems    map[uint16]uint16               // furnitureHandle -> ItemID
	FurnitureEndure   map[uint16]uint32               // furnitureHandle -> ShineDateTime expiry (0 = sin límite)
	FurnitureEmotions map[uint16]miniHouseEmotionSeat // playerHandle -> active emotion/seat
}

var (
	miniHousesMu sync.RWMutex
	miniHouses   = make(map[int]*miniHouseState) // OwnerCharNo -> state
)

func (h *Handler) getOrCreateMiniHouse(owner *ZonePlayer) *miniHouseState {
	miniHousesMu.RLock()
	if st, ok := miniHouses[owner.Char.ID]; ok {
		miniHousesMu.RUnlock()
		return st
	}
	miniHousesMu.RUnlock()

	// Resolver definición antes de tomar el write-lock para evitar re-entrada en currentMiniHouseOf
	def := h.resolveActiveMiniHouseDef(owner)
	var houseID uint16
	if def != nil {
		houseID = def.Handle
	}
	maxG := owner.MiniHouseMaxGuests
	if maxG == 0 {
		if def != nil && def.Slots > 0 {
			maxG = uint8(def.Slots)
		} else {
			maxG = 10
		}
	}
	title := owner.MiniHouseTitle
	if title == "" {
		title = fmt.Sprintf("%s's House", owner.Char.Name)
	}

	miniHousesMu.Lock()
	defer miniHousesMu.Unlock()
	if st, ok := miniHouses[owner.Char.ID]; ok {
		return st
	}
	st := &miniHouseState{
		OwnerCharNo: owner.Char.ID,
		OwnerName:   owner.Char.Name,
		HouseHandle: owner.MapObjectID,
		HouseID:     houseID,
		Level:       1,
		MaxGuests:   maxG,
		Password:    owner.MiniHousePassword,
		Title:       title,
		Guests:      make(map[uint16]bool),
		Kicked:      make(map[uint32]bool),
		PrevLocation: make(map[uint32]struct {
			MapID string
			X, Y  int
		}),
		FurnitureLocs:     make(map[uint16][16]byte),
		FurnitureItems:    make(map[uint16]uint16),
		FurnitureEndure:   make(map[uint16]uint32),
		FurnitureEmotions: make(map[uint16]miniHouseEmotionSeat),
	}
	miniHouses[owner.Char.ID] = st
	return st
}

// clearPlayerFurnitureEmotion cancela cualquier emoción/asiento de mueble activo del jugador y difunde 0x8C67.
func (h *Handler) clearPlayerFurnitureEmotion(st *miniHouseState, playerHnd uint16) {
	if st == nil || playerHnd == 0 {
		return
	}
	miniHousesMu.Lock()
	_, had := st.FurnitureEmotions[playerHnd]
	if had {
		delete(st.FurnitureEmotions, playerHnd)
	}
	miniHousesMu.Unlock()
	if had {
		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_CANCEL_CMD)
		cmd.WriteUint16(1)
		cmd.WriteUint16(playerHnd)
		h.broadcastMiniHouse(st, cmd)
	}
}

// evictAllMiniHouseGuests expulsa y restaura la posición previa de todos los visitantes al cerrar/salir/desconectar el dueño.
func (h *Handler) evictAllMiniHouseGuests(st *miniHouseState) {
	if st == nil {
		return
	}
	miniHousesMu.Lock()
	st.Active = false
	st.PortalOpen = false
	guestHnds := make([]uint16, 0, len(st.Guests))
	for gh := range st.Guests {
		guestHnds = append(guestHnds, gh)
	}
	st.Guests = make(map[uint16]bool)
	st.FurnitureEmotions = make(map[uint16]miniHouseEmotionSeat)
	miniHousesMu.Unlock()

	for _, gh := range guestHnds {
		g := h.findPlayerByHandle(gh)
		if g == nil || g.Char == nil || g.Char.ID == st.OwnerCharNo {
			continue
		}
		g.InsideMiniHouseOwner = 0
		if g.Client != nil {
			kCmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_KICKOUT_CMD)
			kCmd.WriteByte(1)
			_ = g.Client.SendPacket(kCmd)
			outCmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_LOGOUTCOMPLETE_CMD)
			outCmd.WriteUint16(g.MapObjectID)
			_ = g.Client.SendPacket(outCmd)
		}
		miniHousesMu.RLock()
		prev, okPrev := st.PrevLocation[uint32(g.Char.ID)]
		miniHousesMu.RUnlock()
		if okPrev && prev.MapID != "" && g.CurrentMap != nil && g.CurrentMap.MapID != prev.MapID {
			h.WarpPlayer(g, prev.MapID, prev.X, prev.Y, g.Rotation)
		}
	}
}

// cleanupPlayerMiniHouseOnDisconnect limpia estado de MiniHouse al desconectar un dueño o visitante.
func (h *Handler) cleanupPlayerMiniHouseOnDisconnect(player *ZonePlayer) {
	if h == nil || player == nil || player.Char == nil {
		return
	}
	// 1. Si era dueño de una MiniHouse activa, cerrarla y expulsar a todos los visitantes
	miniHousesMu.RLock()
	ownedSt := miniHouses[player.Char.ID]
	miniHousesMu.RUnlock()
	if ownedSt != nil && (ownedSt.Active || len(ownedSt.Guests) > 0) {
		h.evictAllMiniHouseGuests(ownedSt)
	}
	// 2. Si era visitante dentro de la MiniHouse de otro jugador, quitarlo y notificar salida
	if player.InsideMiniHouseOwner != 0 {
		miniHousesMu.RLock()
		visitSt := miniHouses[player.InsideMiniHouseOwner]
		miniHousesMu.RUnlock()
		if visitSt != nil {
			h.clearPlayerFurnitureEmotion(visitSt, player.MapObjectID)
			miniHousesMu.Lock()
			delete(visitSt.Guests, player.MapObjectID)
			miniHousesMu.Unlock()
			outCmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_LOGOUTCOMPLETE_CMD)
			outCmd.WriteUint16(player.MapObjectID)
			h.broadcastMiniHouse(visitSt, outCmd)
		}
		player.InsideMiniHouseOwner = 0
	}
}

// resolveFurnitureEndureGrade calcula nEndureGrade (0..4) desde MiniHouseFurniture.shn + MiniHouseEndure.shn.
func (h *Handler) resolveFurnitureEndureGrade(st *miniHouseState, furHnd, itemID uint16) uint8 {
	if h.dataStore == nil || h.dataStore.MiniHouseCatalog == nil {
		return 0
	}
	fDef := h.dataStore.MiniHouseCatalog.Furniture[itemID]
	if fDef == nil || fDef.KeepTimeEndure == 0 {
		return 0
	}
	var expireRaw uint32
	if st != nil {
		miniHousesMu.RLock()
		expireRaw = st.FurnitureEndure[furHnd]
		miniHousesMu.RUnlock()
	}
	if expireRaw == 0 {
		if fDef.KeepTimeHour > 0 {
			return h.dataStore.MiniHouseCatalog.CalcEndureGrade(fDef.KeepTimeEndure, uint32(fDef.KeepTimeHour))
		}
		return 0
	}
	nowRaw := EncodeShineDateTime(time.Now())
	if expireRaw <= nowRaw {
		return 4
	}
	// Aproximación en horas desde la diferencia de ShineDateTime o fallback a KeepTimeHour
	remainHours := uint32(fDef.KeepTimeHour)
	if remainHours == 0 {
		remainHours = 24
	}
	return h.dataStore.MiniHouseCatalog.CalcEndureGrade(fDef.KeepTimeEndure, remainHours)
}

func (h *Handler) findMiniHouseByHandle(mhHnd uint16) *miniHouseState {
	miniHousesMu.RLock()
	defer miniHousesMu.RUnlock()
	for _, st := range miniHouses {
		if st.HouseHandle == mhHnd && st.Active {
			return st
		}
	}
	return nil
}

// isPlayerInMiniHouse indica si el jugador está dentro de una MiniHouse (propia o ajena) o descansando con la suya abierta.
func (h *Handler) isPlayerInMiniHouse(player *ZonePlayer) bool {
	if h == nil || player == nil {
		return false
	}
	if player.InsideMiniHouseOwner != 0 {
		return true
	}
	if st := h.currentMiniHouseOf(player); st != nil && st.Active {
		return true
	}
	return false
}

func (h *Handler) currentMiniHouseOf(player *ZonePlayer) *miniHouseState {
	miniHousesMu.RLock()
	defer miniHousesMu.RUnlock()
	if player.InsideMiniHouseOwner > 0 {
		if st, ok := miniHouses[player.InsideMiniHouseOwner]; ok {
			return st
		}
	}
	if st, ok := miniHouses[player.Char.ID]; ok && st.Active {
		return st
	}
	return nil
}

func (h *Handler) broadcastMiniHouse(st *miniHouseState, pkt *protocol.PacketWriter) {
	if st == nil {
		return
	}
	if owner := h.findPlayerByCharID(st.OwnerCharNo); owner != nil && owner.Client != nil {
		_ = owner.Client.SendPacket(pkt)
	}
	miniHousesMu.RLock()
	guestHnds := make([]uint16, 0, len(st.Guests))
	for gh := range st.Guests {
		guestHnds = append(guestHnds, gh)
	}
	miniHousesMu.RUnlock()
	for _, gh := range guestHnds {
		if g := h.findPlayerByHandle(gh); g != nil && g.Char.ID != st.OwnerCharNo && g.Client != nil {
			_ = g.Client.SendPacket(pkt)
		}
	}
}

func utf8ToCP1252(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			// Byte suelto ya codificado en CP1252 (ej. strings leídos directo de .shn)
			out = append(out, s[i])
			i++
			continue
		}
		switch {
		case r <= 0xFF:
			out = append(out, byte(r))
		case r == '€':
			out = append(out, 0x80)
		default:
			out = append(out, '?')
		}
		i += size
	}
	return string(out)
}

func writeFixedStr(pw *protocol.PacketWriter, s string, size int) {
	buf := make([]byte, size)
	copy(buf, utf8ToCP1252(s))
	pw.WriteBytes(buf)
}

func readFixedStr(pr *protocol.PacketReader, size int) string {
	b, _ := pr.ReadBytes(size)
	return strings.TrimRight(string(b), "\x00")
}

// ============================================================================
// Dept 35: NC_MINIHOUSE (23+ C2S Handlers + Box 12 + tMinihouseGate + GameLog F)
// ============================================================================

// resolveActiveMiniHouseDef obtiene la definición oficial de MiniHouse.shn del diseño activo en Box 12 slot 0.
func (h *Handler) resolveActiveMiniHouseDef(player *ZonePlayer) *MiniHouseDef {
	if player == nil || player.Char == nil || h.dataStore == nil || h.dataStore.MiniHouseCatalog == nil {
		return nil
	}
	if h.charRepo != nil {
		if box12, err := h.charRepo.GetItemsByStorage(player.Char.ID, 12); err == nil {
			for _, it := range box12 {
				if it.Storage == 0 && it.ItemID > 0 {
					if def := h.dataStore.MiniHouseCatalog.ByItemID[uint16(it.ItemID)]; def != nil {
						return def
					}
				}
			}
		}
	}
	if st := h.currentMiniHouseOf(player); st != nil && st.Active {
		if def := h.dataStore.MiniHouseCatalog.ByHandle[st.HouseID]; def != nil {
			return def
		}
	}
	return nil
}

// resolveActiveMiniHouseHandle obtiene el Handle oficial de MiniHouse.shn del diseño activo en Box 12 slot 0.
// Verificado 1:1 en Zone.exe:
//   - sp_MiniHouseActivCheck (0x00535169) guarda CIDEB_Element<MiniHouse>* en [esi + 0x292d8]
//   - sp_MakeTentBriefInfo   (0x0056E785) carga [eax + 4] (MiniHouse*) y lee word ptr [eax] = MiniHouse.Handle
//   (0=House_MushRoom, 1=Pyramid, 42=PinkCat, 43=WhiteCat, 44=GoldCat, 493=PinkCat01_P, 494=WhiteCat01_P).
func (h *Handler) resolveActiveMiniHouseHandle(player *ZonePlayer) uint16 {
	if def := h.resolveActiveMiniHouseDef(player); def != nil {
		return def.Handle
	}
	if st := h.currentMiniHouseOf(player); st != nil && st.Active {
		return st.HouseID
	}
	return 0
}

// resolveBoothSlotSize calcula el total oficial de slots de tienda personal (Zone.exe so_ply_StreetBoothSlot @ 0x0055A2D0):
// min(MiniHouse.Slot + ChargedBonuses.ExtraBoothSlots, 20).
func (h *Handler) resolveBoothSlotSize(player *ZonePlayer) byte {
	baseSlots := 5
	if def := h.resolveActiveMiniHouseDef(player); def != nil && def.Slots > 0 {
		baseSlots = int(def.Slots)
	}
	total := baseSlots
	if player != nil {
		total += player.ChargedBonuses.ExtraBoothSlots
	}
	if total > 20 {
		total = 20
	}
	if total < 1 {
		total = 5
	}
	return byte(total)
}

// sendBoothSlotSize envía PROTO_NC_CHARGED_BOOTHSLOTSIZE_CMD (0x9010) con el tamaño real de tienda (MiniHouse + AddShopSlot, máx 20).
func (h *Handler) sendBoothSlotSize(player *ZonePlayer) {
	if player == nil || player.Client == nil {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_CHARGED_BOOTHSLOTSIZE_CMD)
	pw.WriteByte(h.resolveBoothSlotSize(player))
	_ = player.Client.SendPacket(pw)
}

// handleMiniHouseActivReq maneja PROTO_NC_MINIHOUSE_ACTIV_REQ (0x8C01).
// Verificado en Zone.exe sp_NC_MINIHOUSE_ACTIV_REQ (0x00536310..0x005365E7):
//   - El diseño seleccionado vive en Box 12 (INVEN_MINIHOUSE), slot >= 11 (0x0B).
//   - Mueve/intercambia el ítem con Box 12 slot 0 (0x3000, slot activo equipado de MiniHouse) vía irm_Move / irm_Exchange.
//   - Responde PROTO_NC_MINIHOUSE_ACTIV_ACK (0x8C02) con 0x1001 (OK).
func (h *Handler) handleMiniHouseActivReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	slot, _ := pkt.Reader.ReadByte()
	var mhDef *MiniHouseDef
	var selectedItem *database.Item
	var activeSlotItem *database.Item

	if h.dataStore != nil && h.dataStore.MiniHouseCatalog != nil && h.charRepo != nil {
		// 1. Buscar en Box 12 (INVEN_MINIHOUSE, oficial en Zone.exe @ 0x00536433)
		if box12, err := h.charRepo.GetItemsByStorage(player.Char.ID, 12); err == nil {
			for _, it := range box12 {
				if it.Storage == int16(slot) {
					selectedItem = it
					mhDef = h.dataStore.MiniHouseCatalog.ByItemID[uint16(it.ItemID)]
				}
				if it.Storage == 0 {
					activeSlotItem = it
				}
			}
		}
		// Mover/intercambiar el diseño seleccionado (slot >= 11) con el slot activo 0 de Box 12 (0x3000)
		if selectedItem != nil && selectedItem.Storage >= 11 {
			oldSlot := selectedItem.Storage
			if activeSlotItem != nil {
				_ = h.charRepo.ExchangeItemStorage(selectedItem.ItemKey, 12, 0, activeSlotItem.ItemKey, 12, oldSlot)
				selectedItem.Storage = 0
				activeSlotItem.Storage = oldSlot
				h.sendCellChangeFull(client, 12, 0, selectedItem, (12<<10)|uint16(oldSlot))
				h.sendCellChangeFull(client, 12, oldSlot, activeSlotItem, (12<<10)|0)
			} else {
				_ = h.charRepo.SetItemStorage(selectedItem.ItemKey, 12, 0)
				selectedItem.Storage = 0
				h.sendCellChange(client, 12, oldSlot, nil, 0xFFFF)
				h.sendCellChangeFull(client, 12, 0, selectedItem, 0xFFFF)
			}
		}
		// Fallback para tests legacy que ponen el ítem en Box 9
		if mhDef == nil {
			if items, err := h.charRepo.GetItemsByStorage(player.Char.ID, 9); err == nil {
				for _, it := range items {
					if it.Storage == int16(slot) {
						if selectedItem == nil {
							selectedItem = it
						}
						mhDef = h.dataStore.MiniHouseCatalog.ByItemID[uint16(it.ItemID)]
						break
					}
				}
			}
		}
		// Validar Class == 18 (ItemClass MiniHouse) si se encontró ítem pero no es un diseño válido
		if selectedItem != nil && mhDef == nil && h.itemStore != nil {
			if info, okInfo := h.itemStore.GetItemInfo(selectedItem.ItemID); okInfo && info != nil && info.Class != 18 {
				ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_ACTIV_ACK)
				ack.WriteUint16(0x1002)
				_ = client.SendPacket(ack)
				return
			}
		}
	}
	st := h.getOrCreateMiniHouse(player)
	if mhDef != nil {
		st.HouseID = mhDef.Handle
		player.TentID = mhDef.Handle
		if mhDef.Slots > 0 {
			st.MaxGuests = uint8(mhDef.Slots)
		}
	}
	st.Active = true
	st.HouseHandle = player.MapObjectID
	if player.Pet != nil {
		h.UnsummonPlayerPet(player, false)
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_ACTIV_ACK)
	ack.WriteUint16(0x1001) // Zone.exe @ 0x005365DC (MINIHOUSE_ACTIV_OK)
	_ = client.SendPacket(ack)

	// Zone.exe @ 0x005365E9 (vtable[0x3e0]): notificar nuevo tamaño de slots de tienda (MiniHouse.Slot + AddShopSlot)
	h.sendBoothSlotSize(player)

	if h.gameLogDispatcher != nil {
		mapID := ""
		if player.CurrentMap != nil {
			mapID = player.CurrentMap.MapID
		}
		h.gameLogDispatcher.EnqueueTypeF(1, player.Char.ID, mapID, player.Char.XPos, player.Char.YPos, 0, int(st.HouseID), 0, int(slot), 1, int(st.MaxGuests), 0)
	}
}

// handleMiniHouseBuildingReq maneja PROTO_NC_MINIHOUSE_BUILDING_REQ (0x8C03).
// Verificado en Zone.exe sp_NC_MINIHOUSE_BUILDING_REQ @ 0x005769D0:
//   - Valida CanMapMiniHouse, estado válido del personaje (0x1193), casting desde MiniHouse.shn / MiniHouseDummy.shn
//   - Emite PROTO_NC_MINIHOUSE_BUILDING_ACK (0x8C04) y PROTO_NC_MINIHOUSE_BUILDING_CMD (0x8C05, 66B).
func (h *Handler) handleMiniHouseBuildingReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 32 {
		return
	}
	// FieldAttr.Permissions.CanMiniHouse (11 mapas restringidos: EldPri, GBHouse, Job*, KDArena)
	if !CanMapMiniHouse(player.CurrentMap) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_BUILDING_ACK)
		ack.WriteUint16(1)
		_ = client.SendPacket(ack)
		return
	}
	// Zone.exe @ 0x00576AB3: estado inválido (muerto, montado, trade, booth) -> 0x1193
	if player.State == 3 || player.State == 6 || player.ActiveTrade != nil || player.ActiveBooth != nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_BUILDING_ACK)
		ack.WriteUint16(0x1193)
		_ = client.SendPacket(ack)
		return
	}
	maxVis, _ := pkt.Reader.ReadByte()
	pw := readFixedStr(pkt.Reader, 9)
	title := readFixedStr(pkt.Reader, 21)
	bInfoClose, _ := pkt.Reader.ReadByte()
	notify := ""
	if pkt.Reader.Remaining() >= 101 {
		notify = readFixedStr(pkt.Reader, 101)
	} else if pkt.Reader.Remaining() > 0 {
		rem, _ := pkt.Reader.ReadBytes(pkt.Reader.Remaining())
		notify = strings.TrimRight(string(rem), "\x00")
	}

	st := h.getOrCreateMiniHouse(player)
	mhDef := h.resolveActiveMiniHouseDef(player)
	var dummyDef *MiniHouseDummyDef
	if mhDef != nil {
		st.HouseID = mhDef.Handle
		player.TentID = mhDef.Handle
		if mhDef.DummyType != "" && h.dataStore != nil && h.dataStore.MiniHouseCatalog != nil {
			dummyDef = h.dataStore.MiniHouseCatalog.DummyByIndex[strings.ToLower(mhDef.DummyType)]
		}
		castMs := mhDef.Casting
		if castMs == 0 && dummyDef != nil {
			castMs = dummyDef.Casting
		}
		if castMs > 0 {
			st.CastingEnd = time.Now().Add(time.Duration(castMs) * time.Millisecond)
		}
	}
	if maxVis > 0 {
		st.MaxGuests = maxVis
		player.MiniHouseMaxGuests = maxVis
	}
	st.Password = pw
	player.MiniHousePassword = pw
	player.MiniHouseOpen = (pw == "")
	if title != "" {
		st.Title = title
		player.MiniHouseTitle = title
	}
	st.ItemInfoClose = bInfoClose
	st.Notify = notify
	st.ArrangeMode = false
	st.Active = true
	st.HouseHandle = player.MapObjectID
	if player.Pet != nil {
		h.UnsummonPlayerPet(player, false)
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_BUILDING_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	// PROTO_NC_MINIHOUSE_BUILDING_CMD (66 bytes: player(2) + PROTO_NC_BRIEFINFO_MINIHOUSEBUILD_CMD(64))
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_BUILDING_CMD)
	cmd.WriteUint16(player.MapObjectID)
	cmd.WriteUint16(st.HouseHandle)
	// CHARBRIEFINFO_CAMP (12B): minihouse(u16) + dummy[10] desde MiniHouseDummy.shn (0xFF si no aplica)
	cmd.WriteUint16(st.HouseID)
	var dummyBytes [10]byte
	for i := range dummyBytes {
		dummyBytes[i] = 0xFF
	}
	if dummyDef != nil {
		dummyBytes[0] = byte(dummyDef.No & 0xFF)
		if dummyDef.HouseALoc > 0 {
			dummyBytes[1] = byte(dummyDef.HouseALoc & 0xFF)
		}
		if dummyDef.HouseBLoc > 0 {
			dummyBytes[2] = byte(dummyDef.HouseBLoc & 0xFF)
		}
		if dummyDef.HouseCLoc > 0 {
			dummyBytes[3] = byte(dummyDef.HouseCLoc & 0xFF)
		}
	}
	cmd.WriteBytes(dummyBytes[:])
	// Name5 charid (20B)
	writeFixedStr(cmd, player.Char.Name, 20)
	// SHINE_COORD_TYPE coord (9B: x u32, y u32, dir u8)
	cmd.WriteUint32(uint32(player.Char.XPos))
	cmd.WriteUint32(uint32(player.Char.YPos))
	cmd.WriteByte(player.Rotation)
	// title[21]
	writeFixedStr(cmd, st.Title, 21)
	if player.CurrentMap != nil {
		player.CurrentMap.Broadcast(cmd, 0)
	} else {
		_ = client.SendPacket(cmd)
	}

	if h.gameLogDispatcher != nil {
		mapID := ""
		if player.CurrentMap != nil {
			mapID = player.CurrentMap.MapID
		}
		h.gameLogDispatcher.EnqueueTypeF(2, player.Char.ID, mapID, player.Char.XPos, player.Char.YPos, 0, int(st.HouseID), 0, int(st.MaxGuests), int(bInfoClose), 0, 0)
	}
}

// handleMiniHouseLoginCompleteReq maneja PROTO_NC_MINIHOUSE_LOGINCOMPLETE_REQ (0x8C0A).
func (h *Handler) handleMiniHouseLoginCompleteReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	st := h.currentMiniHouseOf(player)
	if st == nil {
		st = h.getOrCreateMiniHouse(player)
	}
	miniHousesMu.Lock()
	st.Guests[player.MapObjectID] = true
	guestHnds := make([]uint16, 0, len(st.Guests))
	for gh := range st.Guests {
		guestHnds = append(guestHnds, gh)
	}
	miniHousesMu.Unlock()
	player.InsideMiniHouseOwner = st.OwnerCharNo
	if player.Pet != nil {
		h.UnsummonPlayerPet(player, false)
	}

	if h.charRepo != nil && player.Char.ID != st.OwnerCharNo {
		cnt, _ := h.charRepo.GetMiniHouseVisitors(st.OwnerCharNo)
		_ = h.charRepo.SetMiniHouseVisitors(st.OwnerCharNo, cnt+1)
	}

	// PROTO_NC_MINIHOUSE_LOGINCOMPLETE_ACK (140B header + guests*3B: level u8 + handle u16)
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_LOGINCOMPLETE_ACK)
	ack.WriteInt32(0)
	ack.WriteByte(st.MaxGuests)
	ack.WriteByte(st.ItemInfoClose)
	writeFixedStr(ack, st.Notify, 101)
	writeFixedStr(ack, fmt.Sprintf("MH_%d", st.OwnerCharNo), 32)
	ack.WriteByte(uint8(len(guestHnds)))
	for _, gh := range guestHnds {
		lvl := byte(1)
		if g := h.findPlayerByHandle(gh); g != nil && g.Char != nil && g.Char.Level > 0 {
			lvl = g.Char.Level
		}
		ack.WriteByte(lvl)
		ack.WriteUint16(gh)
	}
	_ = client.SendPacket(ack)

	// Enviar muebles colocados en Box 12 (StorageType = 12) con nEndureGrade real
	if h.charRepo != nil {
		if items, err := h.charRepo.GetItemsByStorage(st.OwnerCharNo, 12); err == nil {
			furPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FUNICHER_CMD)
			furPkt.WriteByte(uint8(len(items)))
			furPkt.WriteByte(0) // Next
			for _, it := range items {
				hnd := uint16(it.ItemKey & 0xFFFF)
				if hnd == 0 {
					hnd = uint16(it.Storage + 1)
				}
				miniHousesMu.Lock()
				st.FurnitureItems[hnd] = uint16(it.ItemID)
				loc, okLoc := st.FurnitureLocs[hnd]
				miniHousesMu.Unlock()
				furPkt.WriteUint16(hnd)
				furPkt.WriteUint16(uint16(it.ItemID))
				if okLoc {
					furPkt.WriteBytes(loc[:])
				} else {
					var defLoc [16]byte
					binary.LittleEndian.PutUint16(defLoc[0:2], uint16(it.Storage))
					furPkt.WriteBytes(defLoc[:])
				}
				furPkt.WriteByte(h.resolveFurnitureEndureGrade(st, hnd, uint16(it.ItemID)))
			}
			_ = client.SendPacket(furPkt)
		}

		// Enviar inventario de muebles al dueño (PROTO_NC_MINIHOUSE_FUNICHERINVEN_CMD, 0x8C08)
		if player.Char.ID == st.OwnerCharNo && h.dataStore != nil && h.dataStore.MiniHouseCatalog != nil {
			if invItems, err := h.charRepo.GetItemsByStorage(st.OwnerCharNo, 9); err == nil {
				var mhInven []*database.Item
				for _, it := range invItems {
					if _, isFur := h.dataStore.MiniHouseCatalog.Furniture[uint16(it.ItemID)]; isFur {
						mhInven = append(mhInven, it)
					}
				}
				if len(mhInven) > 0 {
					invPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FUNICHERINVEN_CMD)
					invPkt.WriteByte(uint8(len(mhInven)))
					for _, it := range mhInven {
						invPkt.WriteUint16(uint16(it.ItemKey & 0xFFFF))
						invPkt.WriteUint16(uint16(it.ItemID))
					}
					_ = client.SendPacket(invPkt)
				}
			}
		}

		// Enviar portales activos de tMinihouseGate
		if gates, err := h.charRepo.GetMiniHouseGates(st.OwnerCharNo); err == nil {
			portCmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_LIST_CMD)
			portCmd.WriteUint16(uint16(len(gates)))
			for _, g := range gates {
				portCmd.WriteUint16(uint16(g.ItemID))
				portCmd.WriteInt32(int32(g.EndDate.Unix()))
			}
			_ = client.SendPacket(portCmd)
		}
	}

	// Notificar entrada al resto en la casa
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_LOGINCOMPLETE_CMD)
	cmd.WriteByte(player.Char.Level)
	cmd.WriteUint16(player.MapObjectID)
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseVisitReadyReq maneja PROTO_NC_MINIHOUSE_VISITREADY_REQ (0x8C0E).
// Verificado en Zone.exe sp_NC_MINIHOUSE_VISITREADY_REQ @ 0x005719F0 (0x1193 estado, 0x1187 no existe, 0x118D expulsado).
func (h *Handler) handleMiniHouseVisitReadyReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	mhHnd, _ := pkt.Reader.ReadUint16()
	st := h.findMiniHouseByHandle(mhHnd)

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_VISITREADY_ACK)
	if player.State == 3 || player.ActiveTrade != nil || player.ActiveBooth != nil {
		ack.WriteInt32(0x1193)
		ack.WriteByte(0)
		ack.WriteByte(0)
		ack.WriteByte(0)
		_ = client.SendPacket(ack)
		return
	}
	if st == nil {
		ack.WriteInt32(0x1187) // MiniHouse not found
		ack.WriteByte(0)
		ack.WriteByte(0)
		ack.WriteByte(0)
		_ = client.SendPacket(ack)
		return
	}
	if st.Kicked[uint32(player.Char.ID)] {
		ack.WriteInt32(0x118D) // expulsado
		ack.WriteByte(0)
		ack.WriteByte(uint8(len(st.Guests)))
		ack.WriteByte(st.MaxGuests)
		_ = client.SendPacket(ack)
		return
	}
	ack.WriteInt32(0)
	if st.Password == "" {
		ack.WriteByte(1)
	} else {
		ack.WriteByte(0)
	}
	ack.WriteByte(uint8(len(st.Guests)))
	ack.WriteByte(st.MaxGuests)
	_ = client.SendPacket(ack)
}

// handleMiniHouseVisitReq maneja PROTO_NC_MINIHOUSE_VISIT_REQ (0x8C10).
func (h *Handler) handleMiniHouseVisitReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 11 {
		return
	}
	mhHnd, _ := pkt.Reader.ReadUint16()
	pw := readFixedStr(pkt.Reader, 9)
	st := h.findMiniHouseByHandle(mhHnd)

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_VISIT_ACK)
	if st == nil || !st.Active {
		ack.WriteUint16(0x1187) // MiniHouse not found / inactive
		_ = client.SendPacket(ack)
		return
	}
	if player.InsideMiniHouseOwner != 0 {
		ack.WriteUint16(0x1185) // Already inside MiniHouse
		_ = client.SendPacket(ack)
		return
	}
	if st.Kicked[uint32(player.Char.ID)] && player.Char.ID != st.OwnerCharNo {
		ack.WriteUint16(0x118d) // Kicked out
		_ = client.SendPacket(ack)
		return
	}
	if st.Password != "" && pw != st.Password && player.Char.ID != st.OwnerCharNo {
		ack.WriteUint16(0x1182)
		_ = client.SendPacket(ack)
		return
	}
	if uint8(len(st.Guests)) >= st.MaxGuests && player.Char.ID != st.OwnerCharNo {
		ack.WriteUint16(0x1195)
		_ = client.SendPacket(ack)
		return
	}

	if player.CurrentMap != nil {
		st.PrevLocation[uint32(player.Char.ID)] = struct {
			MapID string
			X, Y  int
		}{MapID: player.CurrentMap.MapID, X: player.Char.XPos, Y: player.Char.YPos}
	}
	st.Guests[player.MapObjectID] = true
	player.InsideMiniHouseOwner = st.OwnerCharNo
	if player.Pet != nil {
		h.UnsummonPlayerPet(player, false)
	}

	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	if h.gameLogDispatcher != nil {
		mapID := ""
		if player.CurrentMap != nil {
			mapID = player.CurrentMap.MapID
		}
		h.gameLogDispatcher.EnqueueTypeF(3, player.Char.ID, mapID, player.Char.XPos, player.Char.YPos, 0, st.OwnerCharNo, 0, len(st.Guests), 0, 0, 0)
	}
}

// handleMiniHouseKickoutReq maneja PROTO_NC_MINIHOUSE_KICKOUT_REQ (0x8C12).
func (h *Handler) handleMiniHouseKickoutReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	targetHnd, _ := pkt.Reader.ReadUint16()
	st := h.getOrCreateMiniHouse(player)

	var errCode uint16
	target := h.findPlayerByHandle(targetHnd)
	if st.OwnerCharNo != player.Char.ID {
		errCode = 0x1188 // not owner
	} else if targetHnd == player.MapObjectID {
		errCode = 0x1191 // self-kick invalid
	} else if target == nil || target.Char == nil {
		errCode = 0x1194 // target invalid
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_KICKOUT_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)

	if errCode == 0 && target != nil && target.Char != nil {
		st.Kicked[uint32(target.Char.ID)] = true
		delete(st.Guests, targetHnd)
		target.InsideMiniHouseOwner = 0
		if target.Client != nil {
			kCmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_KICKOUT_CMD)
			kCmd.WriteByte(1)
			_ = target.Client.SendPacket(kCmd)
		}
		if h.gameLogDispatcher != nil {
			h.gameLogDispatcher.EnqueueTypeF(4, player.Char.ID, "", player.Char.XPos, player.Char.YPos, 0, target.Char.ID, 0, int(targetHnd), 0, 0, 0)
		}
	}
}

// handleMiniHouseKickoutCancelReq maneja PROTO_NC_MINIHOUSE_KICKOUTCANCEL_REQ (0x8C15).
func (h *Handler) handleMiniHouseKickoutCancelReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	targetHnd, _ := pkt.Reader.ReadUint16()
	st := h.currentMiniHouseOf(player)
	if st == nil {
		st = h.getOrCreateMiniHouse(player)
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_KICKOUTCANCEL_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	if target := h.findPlayerByHandle(targetHnd); target != nil && target.Char != nil {
		delete(st.Kicked, uint32(target.Char.ID))
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_KICKOUTCANCEL_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_KICKOUTCANCEL_CMD)
	cmd.WriteUint16(targetHnd)
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseExitReq maneja PROTO_NC_MINIHOUSE_EXIT_REQ (0x8C18).
// Verificado en Zone.exe sp_NC_MINIHOUSE_EXIT_REQ @ 0x005728A0: si sale el dueño, expulsa a todos los visitantes.
func (h *Handler) handleMiniHouseExitReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	st := h.currentMiniHouseOf(player)
	if st != nil {
		h.clearPlayerFurnitureEmotion(st, player.MapObjectID)
		miniHousesMu.Lock()
		delete(st.Guests, player.MapObjectID)
		miniHousesMu.Unlock()
		if st.OwnerCharNo == player.Char.ID {
			h.evictAllMiniHouseGuests(st)
		} else {
			outCmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_LOGOUTCOMPLETE_CMD)
			outCmd.WriteUint16(player.MapObjectID)
			h.broadcastMiniHouse(st, outCmd)
		}
		miniHousesMu.RLock()
		prev, okPrev := st.PrevLocation[uint32(player.Char.ID)]
		miniHousesMu.RUnlock()
		if okPrev && prev.MapID != "" {
			if player.CurrentMap != nil && player.CurrentMap.MapID != prev.MapID {
				h.WarpPlayer(player, prev.MapID, prev.X, prev.Y, player.Rotation)
			}
		}
	}
	player.InsideMiniHouseOwner = 0
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_EXIT_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

// handleMiniHouseArrangeModeReq maneja PROTO_NC_MINIHOUSE_ARRANGEMODE_REQ (0x8C1A).
func (h *Handler) handleMiniHouseArrangeModeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	mode, _ := pkt.Reader.ReadByte()
	st := h.currentMiniHouseOf(player)
	if st == nil {
		st = h.getOrCreateMiniHouse(player)
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_ARRANGEMODE_ACK)
		ack.WriteByte(0)
		_ = client.SendPacket(ack)
		return
	}
	st.ArrangeMode = mode != 0

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_ARRANGEMODE_ACK)
	ack.WriteByte(mode)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_ARRANGEMODE_CMD)
	cmd.WriteByte(mode)
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseFurnitureInfoCompleteReq maneja PROTO_NC_MINIHOUSE_FUNITUREINFOCOMPLETE_REQ (0x8C1D).
func (h *Handler) handleMiniHouseFurnitureInfoCompleteReq(client *network.Client, pkt *protocol.Packet) {
	_, ok := h.getPlayer(client)
	if !ok {
		return
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FUNITUREINFOCOMPLETE_ACK)
	ack.WriteUint16(0) // so_SendErrorCode(35, 0x1e, err) -> uint16
	_ = client.SendPacket(ack)
}

// handleMiniHouseRearrangeReq maneja PROTO_NC_MINIHOUSE_REARRANGE_REQ (0x8C1F).
// Verificado en Zone.exe sp_NC_MINIHOUSE_REARRANGE_REQ @ 0x00572D50: valida 0x1184, 0x1187, 0x1188, 0x11C1.
func (h *Handler) handleMiniHouseRearrangeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	cnt, _ := pkt.Reader.ReadByte()
	st := h.currentMiniHouseOf(player)
	if st == nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_REARRANGE_ACK)
		ack.WriteUint16(0x1187)
		_ = client.SendPacket(ack)
		return
	}
	if player.InsideMiniHouseOwner != st.OwnerCharNo {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_REARRANGE_ACK)
		ack.WriteUint16(0x1184)
		_ = client.SendPacket(ack)
		return
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_REARRANGE_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	if !st.ArrangeMode {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_REARRANGE_ACK)
		ack.WriteUint16(0x11C1)
		_ = client.SendPacket(ack)
		return
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_REARRANGE_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_REARRANGE_CMD)
	cmd.WriteByte(cnt)
	for i := 0; i < int(cnt) && pkt.Reader.Remaining() >= 18; i++ {
		fHnd, _ := pkt.Reader.ReadUint16()
		locBytes, _ := pkt.Reader.ReadBytes(16)
		var loc [16]byte
		copy(loc[:], locBytes)
		miniHousesMu.Lock()
		st.FurnitureLocs[fHnd] = loc
		miniHousesMu.Unlock()
		cmd.WriteUint16(fHnd)
		cmd.WriteBytes(loc[:])
	}
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseCreateFurnitureReq maneja PROTO_NC_MINIHOUSE_CREATE_FURNITURE_REQ (0x8C22).
// Verificado en Zone.exe sp_NC_MINIHOUSE_CREATE_FURNITURE_REQ @ 0x00572BF0: valida 0x1184, 0x1187, 0x1188, 0x11C1 y MiniHouseFurniture.shn.
func (h *Handler) handleMiniHouseCreateFurnitureReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	cnt, _ := pkt.Reader.ReadByte()
	st := h.currentMiniHouseOf(player)
	if st == nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_ACK)
		ack.WriteUint16(0x1187)
		_ = client.SendPacket(ack)
		return
	}
	if player.InsideMiniHouseOwner != st.OwnerCharNo {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_ACK)
		ack.WriteUint16(0x1184)
		_ = client.SendPacket(ack)
		return
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	if !st.ArrangeMode {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_ACK)
		ack.WriteUint16(0x11C1)
		_ = client.SendPacket(ack)
		return
	}

	type placedItem struct {
		hnd         uint16
		itemID      uint16
		loc         [16]byte
		endureGrade uint8
	}
	var placed []placedItem

	var box9 []*database.Item
	if h.charRepo != nil {
		box9, _ = h.charRepo.GetItemsByStorage(player.Char.ID, 9)
	}

	for i := 0; i < int(cnt) && pkt.Reader.Remaining() >= 18; i++ {
		fHnd, _ := pkt.Reader.ReadUint16()
		locBytes, _ := pkt.Reader.ReadBytes(16)
		var loc [16]byte
		copy(loc[:], locBytes)

		var furItemID uint16 = fHnd
		var matchedItem *database.Item
		for _, it := range box9 {
			if uint16(it.Storage) == fHnd || uint16(it.ItemKey&0xFFFF) == fHnd {
				furItemID = uint16(it.ItemID)
				matchedItem = it
				break
			}
		}
		// Validar MiniHouseFurniture.shn (CanSet, superficies WALL/BOTTOM/CEILING, MaxSlot, Weight, KeepTime_Hour)
		var fDef *MiniHouseFurnitureDef
		if h.dataStore != nil && h.dataStore.MiniHouseCatalog != nil {
			fDef = h.dataStore.MiniHouseCatalog.Furniture[furItemID]
			if fDef != nil {
				if !fDef.CanSet || (!fDef.Wall && !fDef.Bottom && !fDef.Ceiling) {
					continue
				}
				if fDef.MaxSlot > 0 {
					sameCount := 0
					miniHousesMu.RLock()
					for _, existingID := range st.FurnitureItems {
						if existingID == furItemID {
							sameCount++
						}
					}
					miniHousesMu.RUnlock()
					if sameCount >= int(fDef.MaxSlot) {
						continue
					}
				}
				if fDef.Weight > 0 {
					totalWeight := uint32(fDef.Weight)
					miniHousesMu.RLock()
					for _, existingID := range st.FurnitureItems {
						if ef := h.dataStore.MiniHouseCatalog.Furniture[existingID]; ef != nil {
							totalWeight += uint32(ef.Weight)
						}
					}
					miniHousesMu.RUnlock()
					if totalWeight > 65535 {
						continue
					}
				}
			}
		}
		if matchedItem != nil && h.charRepo != nil {
			_ = h.charRepo.SetItemStorage(matchedItem.ItemKey, 12, matchedItem.Storage)
		}
		miniHousesMu.Lock()
		st.FurnitureLocs[fHnd] = loc
		st.FurnitureItems[fHnd] = furItemID
		if fDef != nil && fDef.KeepTimeHour > 0 {
			st.FurnitureEndure[fHnd] = EncodeShineDateTime(time.Now().Add(time.Duration(fDef.KeepTimeHour) * time.Hour))
		}
		miniHousesMu.Unlock()
		grade := h.resolveFurnitureEndureGrade(st, fHnd, furItemID)
		placed = append(placed, placedItem{hnd: fHnd, itemID: furItemID, loc: loc, endureGrade: grade})

		if h.gameLogDispatcher != nil {
			h.gameLogDispatcher.EnqueueTypeF(5, player.Char.ID, "", player.Char.XPos, player.Char.YPos, 0, int(furItemID), int64(fHnd), 1, 0, 0, 0)
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	// PROTO_NC_MINIHOUSE_CREATE_FURNITURE_CMD (1B + N*21B)
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_CREATE_FURNITURE_CMD)
	cmd.WriteByte(uint8(len(placed)))
	for _, p := range placed {
		cmd.WriteUint16(p.hnd)
		cmd.WriteUint16(p.itemID)
		cmd.WriteBytes(p.loc[:])
		cmd.WriteByte(p.endureGrade)
	}
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseDeleteFurnitureReq maneja PROTO_NC_MINIHOUSE_DELETE_FURNITURE_REQ (0x8C25).
// Verificado en Zone.exe sp_NC_MINIHOUSE_DELETE_FURNITURE_REQ @ 0x00572EB0: valida 0x1184, 0x1187, 0x1188, 0x11C1.
func (h *Handler) handleMiniHouseDeleteFurnitureReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	cnt, _ := pkt.Reader.ReadByte()
	st := h.currentMiniHouseOf(player)
	if st == nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_DELETE_FURNITURE_ACK)
		ack.WriteUint16(0x1187)
		_ = client.SendPacket(ack)
		return
	}
	if player.InsideMiniHouseOwner != st.OwnerCharNo {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_DELETE_FURNITURE_ACK)
		ack.WriteUint16(0x1184)
		_ = client.SendPacket(ack)
		return
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_DELETE_FURNITURE_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	if !st.ArrangeMode {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_DELETE_FURNITURE_ACK)
		ack.WriteUint16(0x11C1)
		_ = client.SendPacket(ack)
		return
	}

	var box12 []*database.Item
	if h.charRepo != nil {
		box12, _ = h.charRepo.GetItemsByStorage(player.Char.ID, 12)
	}

	var deleted []uint16
	for i := 0; i < int(cnt) && pkt.Reader.Remaining() >= 2; i++ {
		fHnd, _ := pkt.Reader.ReadUint16()
		miniHousesMu.Lock()
		delete(st.FurnitureLocs, fHnd)
		delete(st.FurnitureItems, fHnd)
		delete(st.FurnitureEndure, fHnd)
		miniHousesMu.Unlock()
		for _, it := range box12 {
			if uint16(it.Storage) == fHnd || uint16(it.ItemKey&0xFFFF) == fHnd {
				if h.charRepo != nil {
					_ = h.charRepo.SetItemStorage(it.ItemKey, 9, it.Storage)
				}
				break
			}
		}
		deleted = append(deleted, fHnd)
		if h.gameLogDispatcher != nil {
			h.gameLogDispatcher.EnqueueTypeF(6, player.Char.ID, "", player.Char.XPos, player.Char.YPos, 0, int(fHnd), 0, 1, 0, 0, 0)
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_DELETE_FURNITURE_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_DELETE_FURNITURE_CMD)
	cmd.WriteByte(uint8(len(deleted)))
	for _, d := range deleted {
		cmd.WriteUint16(d)
	}
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseCompulsionMoveToReq maneja PROTO_NC_MINIHOUSE_COMPULSIONMOVETO_REQ (0x8C28).
func (h *Handler) handleMiniHouseCompulsionMoveToReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 10 {
		return
	}
	hnd, _ := pkt.Reader.ReadUint16()
	loc, _ := pkt.Reader.ReadUint64()
	st := h.currentMiniHouseOf(player)
	if st == nil || st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_COMPULSIONMOVETO_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_COMPULSIONMOVETO_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_COMPULSIONMOVETO_CMD)
	cmd.WriteUint16(hnd)
	cmd.WriteUint64(loc)
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseModifyPasswordReq maneja PROTO_NC_MINIHOUSE_MODIFY_PASSWORD_REQ (0x8C2B).
func (h *Handler) handleMiniHouseModifyPasswordReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || pkt.Reader.Remaining() < 9 {
		return
	}
	pw := readFixedStr(pkt.Reader, 9)
	st := h.getOrCreateMiniHouse(player)
	var errCode uint16
	if player.Char == nil || st.OwnerCharNo != player.Char.ID {
		errCode = 0x1188 // not owner
	} else {
		st.Password = pw
		player.MiniHousePassword = pw
		player.MiniHouseOpen = (pw == "")
		if pw == "" {
			errCode = 0x11d6 // password cleared
		} else {
			errCode = 0x11d7 // password set
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_PASSWORD_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_PASSWORD_CMD)
	if st.Password == "" {
		cmd.WriteByte(1)
	} else {
		cmd.WriteByte(0)
	}
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseModifyTitleReq maneja PROTO_NC_MINIHOUSE_MODIFY_TITLE_REQ (0x8C2E).
func (h *Handler) handleMiniHouseModifyTitleReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 21 {
		return
	}
	title := readFixedStr(pkt.Reader, 21)
	st := h.currentMiniHouseOf(player)
	if st == nil {
		st = h.getOrCreateMiniHouse(player)
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_TITLE_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	st.Title = title
	player.MiniHouseTitle = title

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_TITLE_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_TITLE_CMD)
	writeFixedStr(cmd, title, 21)
	h.broadcastMiniHouse(st, cmd)

	outCmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_OUTSIDE_TITLE_CMD)
	outCmd.WriteUint16(st.HouseHandle)
	writeFixedStr(outCmd, title, 21)
	if player.CurrentMap != nil {
		player.CurrentMap.Broadcast(outCmd, 0)
	}
}

// handleMiniHouseModifyMaxEnterNumReq maneja PROTO_NC_MINIHOUSE_MODIFY_MAXENTERNUM_REQ (0x8C32).
func (h *Handler) handleMiniHouseModifyMaxEnterNumReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	maxVis, _ := pkt.Reader.ReadByte()
	st := h.currentMiniHouseOf(player)
	if st == nil {
		st = h.getOrCreateMiniHouse(player)
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_MAXENTERNUM_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	st.MaxGuests = maxVis
	player.MiniHouseMaxGuests = maxVis

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_MAXENTERNUM_ACK)
	ack.WriteUint16(0) // so_SendErrorCode(35, 0x33, err) -> uint16
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_MAXENTERNUM_CMD)
	cmd.WriteByte(maxVis)
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseModifyOwnerBlogReq maneja PROTO_NC_MINIHOUSE_MODIFY_OWNERBLOG_REQ (0x8C35).
func (h *Handler) handleMiniHouseModifyOwnerBlogReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	raw, _ := pkt.Reader.ReadBytes(pkt.Reader.Remaining())
	url := strings.TrimRight(string(raw), "\x00")
	if h.charRepo != nil {
		_ = h.charRepo.SetMiniHouseURL(player.Char.ID, url)
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_OWNERBLOG_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

// handleMiniHouseOwnerBlogReq maneja PROTO_NC_MINIHOUSE_OWNERBLOG_REQ (0x8C37).
func (h *Handler) handleMiniHouseOwnerBlogReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	url := ""
	if h.charRepo != nil {
		url, _ = h.charRepo.GetMiniHouseURL(player.Char.ID)
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_OWNERBLOG_ACK)
	ack.WriteUint16(0)
	writeFixedStr(ack, url, 128)
	_ = client.SendPacket(ack)
}

// handleMiniHouseCharActionReq maneja PROTO_NC_MINIHOUSE_CHAR_ACTION_REQ (0x8C3D).
// Verificado en Zone.exe sp_NC_MINIHOUSE_CHAR_ACTION_REQ @ 0x00574750: consulta MiniHouseObjAni.shn.
func (h *Handler) handleMiniHouseCharActionReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 4 {
		return
	}
	hnd, _ := pkt.Reader.ReadUint16()
	furHnd, _ := pkt.Reader.ReadUint16()
	st := h.currentMiniHouseOf(player)
	if st == nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_CHAR_ACTION_ACK)
		ack.WriteUint16(0x1184)
		_ = client.SendPacket(ack)
		return
	}

	preHandle := hnd
	nextHandle := hnd
	var actorIdx byte = 0
	var acteeIdx byte = 0
	if h.dataStore != nil && h.dataStore.MiniHouseCatalog != nil {
		miniHousesMu.RLock()
		itemID := st.FurnitureItems[furHnd]
		miniHousesMu.RUnlock()
		if fDef := h.dataStore.MiniHouseCatalog.Furniture[itemID]; fDef != nil && !fDef.IsAnimation {
			ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_CHAR_ACTION_ACK)
			ack.WriteUint16(0x1193)
			_ = client.SendPacket(ack)
			return
		}
		ani := h.dataStore.MiniHouseCatalog.ObjAniByHandle[hnd]
		if ani == nil && itemID > 0 {
			if list := h.dataStore.MiniHouseCatalog.ObjAniByItem[itemID]; len(list) > 0 {
				ani = list[0]
			}
		}
		if ani != nil {
			preHandle = ani.Handle
			if ani.NextAniHandle > 0 {
				nextHandle = ani.NextAniHandle
			}
			if ani.ActorMaxNum > 0 {
				actorIdx = 1
			}
			if ani.ActeeMaxNum > 0 {
				acteeIdx = 1
			}
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_CHAR_ACTION_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	// PROTO_NC_MINIHOUSE_CHAR_ACTION_CMD (10B: PreHandle, NextHandle, nFurnitureHnd, ActorHnd, ActorIdx, ActeeIdx)
	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_CHAR_ACTION_CMD)
	cmd.WriteUint16(preHandle)
	cmd.WriteUint16(nextHandle)
	cmd.WriteUint16(furHnd)
	cmd.WriteUint16(player.MapObjectID)
	cmd.WriteByte(actorIdx)
	cmd.WriteByte(acteeIdx)
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseFurnitureEffectReq maneja PROTO_NC_MINIHOUSE_FURNITURE_EFFECT_REQ (0x8C40).
// Verificado en Zone.exe sp_NC_MINIHOUSE_FURNITURE_EFFECT_REQ @ 0x00574A30:
//   - Valida MiniHouseFurnitureObjEffect.shn (ApplyRange/UseRange por nEndureGrade, NeedItem, NeedMoney, EffectIndex).
//   - Consume NeedItem y NeedMoney reales vía DeleteMiniHouseEffectResource y aplica el AbState/efecto a los jugadores en rango.
func (h *Handler) handleMiniHouseFurnitureEffectReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 4 {
		return
	}
	furHnd, _ := pkt.Reader.ReadUint16()
	effHnd, _ := pkt.Reader.ReadUint16()
	st := h.currentMiniHouseOf(player)
	sendAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FURNITURE_EFFECT_ACK)
		ack.WriteUint16(effHnd)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}
	if st == nil || player.InsideMiniHouseOwner == 0 {
		sendAck(0x1184)
		return
	}

	var effDef *MiniHouseFurnitureObjEffectDef
	miniHousesMu.RLock()
	furItemID := st.FurnitureItems[furHnd]
	miniHousesMu.RUnlock()
	if h.dataStore != nil && h.dataStore.MiniHouseCatalog != nil {
		effDef = h.dataStore.MiniHouseCatalog.ObjEffectByHnd[effHnd]
		if effDef == nil && furItemID > 0 {
			if list := h.dataStore.MiniHouseCatalog.ObjEffectByItem[furItemID]; len(list) > 0 {
				effDef = list[0]
				effHnd = effDef.Handle
			}
		}
	}

	var grade uint8
	if furItemID > 0 {
		grade = h.resolveFurnitureEndureGrade(st, furHnd, furItemID)
	}
	if grade > 4 {
		grade = 4
	}

	var consumedItemKey int64
	var consumedMoney int64
	var remainLot int
	if effDef != nil {
		// Validar UseRange[grade] respecto a la posición del mueble si tiene coordenadas registradas
		if useRange := effDef.UseRange[grade]; useRange > 0 {
			miniHousesMu.RLock()
			loc, hasLoc := st.FurnitureLocs[furHnd]
			miniHousesMu.RUnlock()
			if hasLoc {
				fx := float64(binary.LittleEndian.Uint32(loc[0:4]))
				fy := float64(binary.LittleEndian.Uint32(loc[4:8]))
				if fx > 0 || fy > 0 {
					dx := float64(player.Char.XPos) - fx
					dy := float64(player.Char.YPos) - fy
					if math.Hypot(dx, dy) > float64(useRange) && math.Hypot(dx, dy) < 100000 {
						sendAck(0x1193)
						return
					}
				}
			}
		}
		// Validar y descontar NeedMoney
		if effDef.NeedMoney > 0 {
			if player.Char.TCharacterState.Money < int64(effDef.NeedMoney) {
				sendAck(0x1193)
				return
			}
			consumedMoney = int64(effDef.NeedMoney)
		}
		// Validar NeedItem en Box 9
		var needItem *database.Item
		if effDef.NeedItemID > 0 && h.charRepo != nil {
			if box9, err := h.charRepo.GetItemsByStorage(player.Char.ID, 9); err == nil {
				for _, it := range box9 {
					if uint16(it.ItemID) == effDef.NeedItemID && it.Flags > 0 {
						needItem = it
						break
					}
				}
			}
			if needItem == nil {
				sendAck(0x1193)
				return
			}
			consumedItemKey = needItem.ItemKey
			remainLot = int(needItem.Flags) - 1
		}
		if consumedMoney > 0 {
			player.Char.TCharacterState.Money -= consumedMoney
		}
		if needItem != nil {
			h.consumeItemUnits(player, needItem, 1)
		}
	}

	if h.charRepo != nil && (consumedItemKey > 0 || consumedMoney > 0) {
		_ = h.charRepo.DeleteMiniHouseEffectResource(player.Char.ID, consumedItemKey, consumedMoney, 0, remainLot)
	}

	// Recolectar jugadores dentro de ApplyRange[grade]
	var applyRange uint32
	if effDef != nil {
		applyRange = effDef.ApplyRange[grade]
	}
	var targets []*ZonePlayer
	miniHousesMu.RLock()
	guestHnds := make([]uint16, 0, len(st.Guests))
	for gh := range st.Guests {
		guestHnds = append(guestHnds, gh)
	}
	miniHousesMu.RUnlock()
	for _, gh := range guestHnds {
		g := h.findPlayerByHandle(gh)
		if g == nil || g.Char == nil {
			continue
		}
		if applyRange > 0 && g.MapObjectID != player.MapObjectID {
			dx := float64(g.Char.XPos - player.Char.XPos)
			dy := float64(g.Char.YPos - player.Char.YPos)
			if math.Hypot(dx, dy) > float64(applyRange) {
				continue
			}
		}
		targets = append(targets, g)
	}
	if len(targets) == 0 {
		targets = append(targets, player)
	}

	// Aplicar EffectIndex (AbState oficial desde MiniHouseFurnitureObjEffect.shn)
	if effDef != nil && effDef.EffectIndex != "" {
		if abID, dur, _, sub, okAb := h.resolveAbStateInfo(effDef.EffectIndex, 1); okAb {
			for _, t := range targets {
				h.applyOneAbStateToPlayer(t, abID, effDef.EffectIndex, 1, dur, true, sub)
			}
		}
	}

	sendAck(0)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FURNITURE_EFFECT_CMD)
	cmd.WriteUint16(effHnd)
	cmd.WriteUint16(uint16(len(targets)))
	for _, t := range targets {
		cmd.WriteUint16(t.MapObjectID)
	}
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseModifyItemInfoOpenReq maneja PROTO_NC_MINIHOUSE_MODIFY_ITEM_INFO_OPEN_REQ (0x8C43).
func (h *Handler) handleMiniHouseModifyItemInfoOpenReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	flag, _ := pkt.Reader.ReadByte()
	st := h.currentMiniHouseOf(player)
	if st == nil {
		st = h.getOrCreateMiniHouse(player)
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_ITEM_INFO_OPEN_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	st.ItemInfoClose = flag

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_ITEM_INFO_OPEN_ACK)
	ack.WriteUint16(0) // so_SendErrorCode(35, 0x44, err) -> uint16
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_ITEM_INFO_OPEN_CMD)
	cmd.WriteByte(flag)
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseModifyNotifyReq maneja PROTO_NC_MINIHOUSE_MODIFY_NOTIFY_REQ (0x8C48).
func (h *Handler) handleMiniHouseModifyNotifyReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 1 {
		return
	}
	nLen, _ := pkt.Reader.ReadByte()
	msgBytes, _ := pkt.Reader.ReadBytes(int(math.Min(float64(nLen), float64(pkt.Reader.Remaining()))))
	notify := strings.TrimRight(string(msgBytes), "\x00")
	st := h.currentMiniHouseOf(player)
	if st == nil {
		st = h.getOrCreateMiniHouse(player)
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_NOTIFY_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	st.Notify = notify

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_NOTIFY_ACK)
	ack.WriteUint16(0) // so_SendErrorCode(35, 0x49, err) -> uint16
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_MODIFY_NOTIFY_CMD)
	cmd.WriteByte(uint8(len(notify)))
	cmd.WriteBytes([]byte(notify))
	cmd.WriteByte(0) // trailing NUL en Zone.exe (0x5738c3)
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHousePortalDelReq maneja PROTO_NC_MINIHOUSE_PORTAL_DEL_REQ (0x8C4D).
func (h *Handler) handleMiniHousePortalDelReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	portalItemID, _ := pkt.Reader.ReadUint16()
	st := h.currentMiniHouseOf(player)
	if st == nil {
		st = h.getOrCreateMiniHouse(player)
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_DEL_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	if st.OpenPortalItemID == portalItemID {
		st.PortalOpen = false
		st.OpenPortalItemID = 0
	}
	if h.charRepo != nil {
		_ = h.charRepo.DelMiniHouseGate(player.Char.ID, int(portalItemID))
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_DEL_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_DEL_CMD)
	cmd.WriteUint16(portalItemID)
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHousePortalOpenReq maneja PROTO_NC_MINIHOUSE_PORTAL_OPEN_REQ (0x8C50).
// Verificado en Zone.exe sp_NC_MINIHOUSE_PORTAL_OPEN_REQ @ 0x00573930: valida dueño (0x1188) y difunde 0x8C4C.
func (h *Handler) handleMiniHousePortalOpenReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	portalItemID, _ := pkt.Reader.ReadUint16()
	st := h.currentMiniHouseOf(player)
	if st == nil {
		st = h.getOrCreateMiniHouse(player)
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_OPEN_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	keepHours := 24
	if h.dataStore != nil && h.dataStore.MiniHouseCatalog != nil {
		if fDef := h.dataStore.MiniHouseCatalog.Furniture[portalItemID]; fDef != nil && fDef.KeepTimeHour > 0 {
			keepHours = int(fDef.KeepTimeHour)
		}
	}
	endDate := time.Now().Add(time.Duration(keepHours) * time.Hour)
	st.PortalOpen = true
	st.OpenPortalItemID = portalItemID
	if h.charRepo != nil {
		_ = h.charRepo.SetMiniHouseGate(player.Char.ID, int(portalItemID), 1, endDate, int64(portalItemID))
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_OPEN_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	// PROTO_NC_MINIHOUSE_PORTAL_ADD_CMD (0x8C4C, 6B: PORTAL_INFO = ItemID u16 + EndDate i32)
	addCmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_ADD_CMD)
	addCmd.WriteUint16(portalItemID)
	addCmd.WriteInt32(int32(endDate.Unix()))
	h.broadcastMiniHouse(st, addCmd)
}

// handleMiniHousePortalCloseReq maneja PROTO_NC_MINIHOUSE_PORTAL_CLOSE_REQ (0x8C53).
func (h *Handler) handleMiniHousePortalCloseReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	st := h.currentMiniHouseOf(player)
	if st == nil {
		st = h.getOrCreateMiniHouse(player)
	}
	if st.OwnerCharNo != player.Char.ID {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_CLOSE_ACK)
		ack.WriteUint16(0x1188)
		_ = client.SendPacket(ack)
		return
	}
	st.PortalOpen = false
	st.OpenPortalItemID = 0
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_CLOSE_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

// handleMiniHousePortalEffectReq maneja PROTO_NC_MINIHOUSE_PORTAL_EFFECT_REQ (0x8C56).
func (h *Handler) handleMiniHousePortalEffectReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil {
		return
	}
	st := h.currentMiniHouseOf(player)
	if st == nil {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_EFFECT_ACK)
		ack.WriteUint16(0x1184)
		_ = client.SendPacket(ack)
		return
	}
	effHnd := st.OpenPortalItemID
	if effHnd == 0 {
		effHnd = 1
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_EFFECT_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_PORTAL_EFFECT_CMD)
	cmd.WriteUint16(effHnd)
	cmd.WriteUint16(1)
	cmd.WriteUint16(player.MapObjectID)
	h.broadcastMiniHouse(st, cmd)
}

// handleMiniHouseFurnitureEmotionReq maneja PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_REQ (0x8C62).
// Verificado en Zone.exe sp_NC_MINIHOUSE_FURNITURE_EMOTION_REQ @ 0x00575850: valida MHEmotionID, Grip y ocupación de asiento.
func (h *Handler) handleMiniHouseFurnitureEmotionReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 4 {
		return
	}
	furHnd, _ := pkt.Reader.ReadUint16()
	pos, _ := pkt.Reader.ReadByte()
	emoNo, _ := pkt.Reader.ReadByte()
	st := h.currentMiniHouseOf(player)

	var errCode uint16
	if st == nil {
		errCode = 0x1184
	} else {
		miniHousesMu.RLock()
		furItemID := st.FurnitureItems[furHnd]
		// Verificar si otro jugador ya ocupa este asiento (furHnd, pos)
		for pHnd, seat := range st.FurnitureEmotions {
			if pHnd != player.MapObjectID && seat.FurnitureHnd == furHnd && seat.Pos == pos {
				errCode = 0x1193
				break
			}
		}
		miniHousesMu.RUnlock()

		if errCode == 0 && h.dataStore != nil && h.dataStore.MiniHouseCatalog != nil {
			cat := h.dataStore.MiniHouseCatalog
			if fDef := cat.Furniture[furItemID]; fDef != nil {
				if fDef.Grip > 0 && pos >= fDef.Grip {
					errCode = 0x1193
				}
				if errCode == 0 && emoNo != 0 && fDef.MHEmotionID > 0 && fDef.MHEmotionID != emoNo && !cat.ValidEmotes[uint16(emoNo)] {
					errCode = 1
				}
			} else if emoNo == 0 || (len(cat.ValidEmotes) > 0 && !cat.ValidEmotes[uint16(emoNo)]) {
				errCode = 1
			}
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_ACK)
	ack.WriteUint16(furHnd)
	ack.WriteByte(pos)
	ack.WriteByte(emoNo)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)

	if errCode == 0 && st != nil {
		miniHousesMu.Lock()
		st.FurnitureEmotions[player.MapObjectID] = miniHouseEmotionSeat{
			FurnitureHnd: furHnd,
			Pos:          pos,
			EmoNo:        emoNo,
		}
		miniHousesMu.Unlock()

		cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_CMD)
		cmd.WriteUint16(1)
		cmd.WriteUint16(player.MapObjectID)
		cmd.WriteUint16(furHnd)
		cmd.WriteByte(pos)
		cmd.WriteByte(emoNo)
		h.broadcastMiniHouse(st, cmd)
	}
}

// handleMiniHouseFurnitureEmotionCancelReq maneja PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_CANCEL_REQ (0x8C65).
func (h *Handler) handleMiniHouseFurnitureEmotionCancelReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok {
		return
	}
	st := h.currentMiniHouseOf(player)
	if st != nil {
		miniHousesMu.Lock()
		delete(st.FurnitureEmotions, player.MapObjectID)
		miniHousesMu.Unlock()
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_CANCEL_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)

	cmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FURNITURE_EMOTION_CANCEL_CMD)
	cmd.WriteUint16(1)
	cmd.WriteUint16(player.MapObjectID)
	h.broadcastMiniHouse(st, cmd)
}

// ============================================================================
// Dept 53: NC_PET (Mascotas + Invocación, Hambre, Humor, Tendencia, GameLog G)
// ============================================================================

// handlePetAskNewNameReq maneja PROTO_NC_PET_ASK_NEW_NAME_REQ (0xD405).
func (h *Handler) handlePetAskNewNameReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 7 {
		return
	}
	petHnd, _ := pkt.Reader.ReadUint16()
	petID, _ := pkt.Reader.ReadUint32()
	firstSummon, _ := pkt.Reader.ReadByte()

	if firstSummon != 0 && h.charRepo != nil {
		petNo, _ := h.charRepo.CreatePet(player.Char.ID, fmt.Sprintf("Pet%d", petID), 100, 0)
		player.ActivePet = &ActivePetState{
			Handle:     petHnd,
			PetID:      petNo,
			PetType:    uint16(petID),
			Mind:       100,
			Hunger:     100,
			Stress:     0,
			Tendency:   0,
			SummonedAt: time.Now(),
		}
	} else if player.ActivePet == nil {
		petNo := 1
		if h.charRepo != nil {
			if pd, err := h.charRepo.GetPetInfo(player.Char.ID); err == nil && pd != nil {
				petNo = pd.PetNo
			}
		}
		player.ActivePet = &ActivePetState{
			Handle:     petHnd,
			PetID:      petNo,
			PetType:    uint16(petID),
			Mind:       100,
			Hunger:     100,
			Stress:     0,
			SummonedAt: time.Now(),
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_PET_ASK_NEW_NAME_ACK)
	ack.WriteUint16(0)
	ack.WriteUint16(petHnd)
	_ = client.SendPacket(ack)

	if h.gameLogDispatcher != nil {
		mapID := ""
		if player.CurrentMap != nil {
			mapID = player.CurrentMap.MapID
		}
		h.gameLogDispatcher.EnqueueTypeG(1, player.Char.ID, mapID, player.Char.XPos, player.Char.YPos, 0, int(petID), int64(petHnd), int(firstSummon), 0, 0)
	}
}

// handlePetSetNameReq maneja PROTO_NC_PET_SET_NAME_REQ (0xD407, C2S, 18B: uint16 nPetHandle, char[16] sPetName).
func (h *Handler) handlePetSetNameReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 18 {
		return
	}
	petHnd, _ := pkt.Reader.ReadUint16()
	petName := readFixedStr(pkt.Reader, 16)

	var pupID uint32
	var petRegNum uint32
	pet := player.Pet
	if pet != nil {
		pet.mu.RLock()
		pupID = pet.PupID
		petRegNum = pet.PetRegNum
		pet.mu.RUnlock()
	} else if player.ActivePet != nil {
		pupID = uint32(player.ActivePet.PetType)
		petRegNum = uint32(player.ActivePet.PetID)
	}

	cleanName := strings.TrimSpace(petName)
	// Fiesta.bin.asm 0x004b3e1c / 0x004b3eac: el cliente compara AX == 0x34D0 como código de éxito
	// para PROTO_NC_PET_SET_NAME_ACK (0xD408) y PROTO_NC_PET_SET_NAME_CANCEL_ACK (0xD40A).
	const (
		petErrBadName uint16 = 0x34C0
		petErrSuccess uint16 = 0x34D0
	)
	errCode := petErrSuccess
	if pet != nil && pet.Handle != petHnd {
		errCode = petErrBadName
	} else if len(cleanName) < 4 || len(cleanName) > 16 || strings.ContainsAny(cleanName, " \t\r\n") {
		errCode = petErrBadName // Zone.exe sp_NC_PET_SET_NAME_REQ (0x4d1d59): len 4..16 / GetIsBadName
	} else if h.charRepo != nil {
		if petRegNum == 0 {
			newNo, _ := h.charRepo.CreatePet(player.Char.ID, cleanName, 50, 5)
			petRegNum = uint32(newNo)
			if pet != nil {
				pet.mu.Lock()
				pet.PetRegNum = petRegNum
				pet.mu.Unlock()
			}
		} else {
			_ = h.charRepo.SetPetName(int(petRegNum), player.Char.ID, cleanName)
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_PET_SET_NAME_ACK)
	ack.WriteUint16(errCode)
	ack.WriteUint32(pupID)
	_ = client.SendPacket(ack)

	if errCode == petErrSuccess {
		if pet != nil {
			pet.mu.Lock()
			pet.Name = cleanName
			pet.PendingNewName = false
			pet.FirstSummon = false
			pet.AIActive = true
			itemSlot := pet.ItemSlot
			itemKey := pet.ItemKey
			x, y := pet.X, pet.Y
			pet.mu.Unlock()

			// Actualizar tooltip del ítem en inventario del cliente con el nuevo nombre
			if h.charRepo != nil && itemKey > 0 {
				if srcItem := h.findItemAt(player.Char.ID, 9, int16(itemSlot)); srcItem != nil && srcItem.ItemKey == itemKey {
					h.sendCellChangeFull(client, srcItem.StorageType, srcItem.Storage, srcItem, 0xFFFF)
				}
			}

			cmd := protocol.NewPacketWriter(protocol.PROTO_NC_PET_SET_NAME_CMD)
			cmd.WriteUint16(petHnd)
			writeFixedStr(cmd, cleanName, 16)
			if player.CurrentMap != nil && player.CurrentMap.grid != nil {
				player.CurrentMap.grid.BroadcastAOI(cmd, int(x), int(y), 0)
			} else if player.CurrentMap != nil {
				player.CurrentMap.Broadcast(cmd, 0)
			} else {
				_ = client.SendPacket(cmd)
			}
		} else {
			cmd := protocol.NewPacketWriter(protocol.PROTO_NC_PET_SET_NAME_CMD)
			cmd.WriteUint16(petHnd)
			writeFixedStr(cmd, cleanName, 16)
			if player.CurrentMap != nil {
				player.CurrentMap.Broadcast(cmd, 0)
			} else {
				_ = client.SendPacket(cmd)
			}
		}

		if h.gameLogDispatcher != nil {
			mapID := ""
			if player.CurrentMap != nil {
				mapID = player.CurrentMap.MapID
			}
			h.gameLogDispatcher.EnqueueTypeG(2, player.Char.ID, mapID, player.Char.XPos, player.Char.YPos, 0, int(petRegNum), int64(petHnd), 0, 0, 0)
		}
		h.InvalidatePetCache(player)
		h.SendPetUISync(player)
	}
}

// handlePetSetNameCancelReq maneja PROTO_NC_PET_SET_NAME_CANCEL_REQ (0xD409, C2S, 2B: uint16 nPetHandle).
func (h *Handler) handlePetSetNameCancelReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 2 {
		return
	}
	petHnd, _ := pkt.Reader.ReadUint16()
	var pupID uint32
	if player.Pet != nil && player.Pet.Handle == petHnd {
		player.Pet.mu.Lock()
		pupID = player.Pet.PupID
		player.Pet.PendingNewName = false
		player.Pet.FirstSummon = false
		player.Pet.AIActive = true
		player.Pet.mu.Unlock()
	} else if player.ActivePet != nil {
		pupID = uint32(player.ActivePet.PetType)
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_PET_SET_NAME_CANCEL_ACK)
	ack.WriteUint16(0x34D0) // Fiesta.bin.asm 0x004b3eac: CMP AX, 0x34D0 = éxito
	ack.WriteUint32(pupID)
	_ = client.SendPacket(ack)
	h.SendPetUISync(player)
}

// FeedActivePet incrementa hambre/humor de la mascota invocada y persiste tendencia.
func (h *Handler) FeedActivePet(player *ZonePlayer, mindDelta, stressDelta int) bool {
	if player == nil || player.ActivePet == nil {
		return false
	}
	newMind := int(player.ActivePet.Mind) + mindDelta
	if newMind > 100 {
		newMind = 100
	} else if newMind < 0 {
		newMind = 0
	}
	newStress := int(player.ActivePet.Stress) + stressDelta
	if newStress > 100 {
		newStress = 100
	} else if newStress < 0 {
		newStress = 0
	}
	player.ActivePet.Mind = uint8(newMind)
	player.ActivePet.Stress = uint8(newStress)
	player.ActivePet.Hunger = uint8(newMind)
	if mindDelta > 0 && int(player.ActivePet.Tendency) < 100 {
		player.ActivePet.Tendency++
	}
	if h.charRepo != nil && player.ActivePet.PetID > 0 {
		_ = h.charRepo.SetPetTendency(player.ActivePet.PetID, byte(player.ActivePet.Mind), byte(player.ActivePet.Stress))
	}
	if h.gameLogDispatcher != nil && player.Char != nil {
		h.gameLogDispatcher.EnqueueTypeG(3, player.Char.ID, "", player.Char.XPos, player.Char.YPos, 0, player.ActivePet.PetID, int64(player.ActivePet.Handle), newMind, newStress, 0)
	}
	return true
}

// TickActivePetWithDT ejecuta el paso de movimiento e IA Lua oficial (PetBase.lua) para la mascota activa con delta explícito.
func (h *Handler) TickActivePetWithDT(player *ZonePlayer, dtSeconds float64) {
	if player == nil || player.CurrentMap == nil {
		return
	}
	if player.Pet != nil {
		player.Pet.mu.RLock()
		dead := player.Pet.IsDead
		inCombat := player.Pet.CombatTargetHandle != 0
		player.Pet.mu.RUnlock()
		if dead {
			return
		}
		player.CurrentMap.StepPetMovement(player.Pet, dtSeconds)
		if !inCombat {
			now := time.Now()
			player.Pet.mu.Lock()
			runAI := player.Pet.LastAITickAt.IsZero() || now.Sub(player.Pet.LastAITickAt) >= time.Second
			if runAI {
				player.Pet.LastAITickAt = now
			}
			player.Pet.mu.Unlock()
			if runAI {
				player.CurrentMap.TickPetAI(player.Pet)
			}
		}
		syncLegacyActivePetState(player, player.Pet)
	}
}

// TickActivePet ejecuta el paso de movimiento e IA Lua oficial (PetBase.lua) para la mascota activa.
func (h *Handler) TickActivePet(player *ZonePlayer) {
	h.TickActivePetWithDT(player, 0.2)
}

// Métodos ZoneMap bridgePet* requeridos por ZoneWorldBridge en mob_ai.go:

func (m *ZoneMap) findPlayerWithPet(petHandle uint32) *ZonePlayer {
	if m == nil {
		return nil
	}
	if pet := m.GetPetByHandle(uint16(petHandle)); pet != nil {
		if p := m.GetPlayer(pet.MasterHandle); p != nil {
			return p
		}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.players {
		if p != nil && p.ActivePet != nil && uint32(p.ActivePet.Handle) == petHandle {
			return p
		}
	}
	return nil
}

func (m *ZoneMap) bridgePetGetMind(petHandle uint32) int {
	if pet := m.GetPetByHandle(uint16(petHandle)); pet != nil {
		pet.mu.RLock()
		v := int(pet.Mind)
		pet.mu.RUnlock()
		return v
	}
	p := m.findPlayerWithPet(petHandle)
	if p == nil || p.ActivePet == nil {
		return 0
	}
	return int(p.ActivePet.Mind)
}

func (m *ZoneMap) bridgePetChangeMind(petHandle uint32, newMind int) {
	if pet := m.GetPetByHandle(uint16(petHandle)); pet != nil {
		if newMind < int(PupMindMin) {
			newMind = int(PupMindMin)
		} else if newMind > int(PupMindMax) {
			newMind = int(PupMindMax)
		}
		pet.mu.Lock()
		pet.Mind = uint8(newMind)
		pet.mu.Unlock()
		return
	}
	p := m.findPlayerWithPet(petHandle)
	if p == nil || p.ActivePet == nil {
		return
	}
	if newMind < 0 {
		newMind = 0
	} else if newMind > 100 {
		newMind = 100
	}
	p.ActivePet.Mind = uint8(newMind)
}

func (m *ZoneMap) bridgePetUnsummon(petHandle uint32) {
	if pet := m.GetPetByHandle(uint16(petHandle)); pet != nil {
		if p := m.GetPlayer(pet.MasterHandle); p != nil && m.handler != nil {
			m.handler.UnsummonPlayerPet(p, false)
			return
		}
	}
	p := m.findPlayerWithPet(petHandle)
	if p == nil || p.ActivePet == nil {
		return
	}
	petID := p.ActivePet.PetID
	p.ActivePet = nil
	if m.handler != nil && m.handler.gameLogDispatcher != nil && p.Char != nil {
		m.handler.gameLogDispatcher.EnqueueTypeG(4, p.Char.ID, m.MapID, p.Char.XPos, p.Char.YPos, 0, petID, int64(petHandle), 0, 0, 0)
	}
}

func (m *ZoneMap) bridgePetGetActionRecord(petHandle uint32, action string) (string, string, string, string, bool) {
	if m == nil || m.dataStore == nil {
		return "", "", "", "", false
	}
	if m.dataStore.PupCatalog != nil {
		if pet := m.GetPetByHandle(uint16(petHandle)); pet != nil {
			pet.mu.RLock()
			pupIDX := pet.PupIDX
			mind := pet.Mind
			stress := pet.Stress
			pet.mu.RUnlock()
			if ai, sm, eff, snd, ok := m.dataStore.PupCatalog.SelectActionRecordByName(pupIDX, action, mind, stress); ok {
				return ai, sm, eff, snd, true
			}
		}
	}
	if m.dataStore.PetCatalog != nil {
		if def, ok := m.dataStore.PetCatalog.ActionsByInx[strings.ToLower(strings.TrimSpace(action))]; ok && def != nil {
			return def.InxName, fmt.Sprintf("%d", def.ID), fmt.Sprintf("%d", def.ActionType), fmt.Sprintf("%d", def.TargetValue), true
		}
	}
	return "", "", "", "", false
}

func (m *ZoneMap) bridgePetGetStress(petHandle uint32) int {
	if pet := m.GetPetByHandle(uint16(petHandle)); pet != nil {
		pet.mu.RLock()
		v := int(pet.Stress)
		pet.mu.RUnlock()
		return v
	}
	p := m.findPlayerWithPet(petHandle)
	if p == nil || p.ActivePet == nil {
		return 0
	}
	return int(p.ActivePet.Stress)
}

func (m *ZoneMap) bridgePetSaveTendency(petHandle uint32) bool {
	if pet := m.GetPetByHandle(uint16(petHandle)); pet != nil {
		pet.mu.RLock()
		regNo := pet.PetRegNum
		mind := pet.Mind
		stress := pet.Stress
		masterChar := pet.MasterCharID
		x, y := pet.X, pet.Y
		pet.mu.RUnlock()
		if m.handler != nil && m.handler.charRepo != nil && regNo > 0 {
			if err := m.handler.charRepo.SetPetTendency(int(regNo), mind, stress); err != nil {
				return false
			}
		}
		if m.handler != nil && m.handler.gameLogDispatcher != nil && masterChar > 0 {
			m.handler.gameLogDispatcher.EnqueueTypeG(3, masterChar, m.MapID, int(x), int(y), 0, int(regNo), int64(petHandle), int(mind), int(stress), 0)
		}
		return true
	}
	p := m.findPlayerWithPet(petHandle)
	if p == nil || p.ActivePet == nil {
		return false
	}
	if m.handler != nil && m.handler.charRepo != nil && p.ActivePet.PetID > 0 {
		_ = m.handler.charRepo.SetPetTendency(p.ActivePet.PetID, byte(p.ActivePet.Mind), byte(p.ActivePet.Stress))
	}
	return true
}

// ============================================================================
// Dept 23: NC_WT (Weapon Title - Títulos de Armas y Conteo de Mobs)
// ============================================================================

// wpLicenseSlotOptKeys devuelve los pares (optMob, optKills) para los 3 slots oficiales de ShineItemAttr_Weapon::mobkills[3].
func wpLicenseSlotOptKeys(slot int) (int16, int16) {
	switch slot {
	case 1:
		return iotWPLicenseMob1, iotWPKillCount1
	case 2:
		return iotWPLicenseMob2, iotWPKillCount2
	default:
		return iotWPLicenseMob, iotWPKillCount
	}
}

// handleWTLicenseReq maneja PROTO_NC_WT_LICENSE_REQ (0x5C01, 7B):
// ITEM_INVEN licenseitem (2B: storage>>10, slot&0x3FF), ITEM_INVEN weaponitem (2B), mobid (2B), bSet (1B).
// Verificado contra ShinePlayer::sp_NC_WT_LICENSE_REQ (re/XelZone.exe @ 0x0059E410..0x0059E53E).
func (h *Handler) handleWTLicenseReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player.Char == nil || pkt.Reader.Remaining() < 7 {
		return
	}
	licInv, _ := pkt.Reader.ReadUint16()
	wepInv, _ := pkt.Reader.ReadUint16()
	mobID, _ := pkt.Reader.ReadUint16()
	bSet, _ := pkt.Reader.ReadByte()

	// ITEM_INVEN oficial (Zone.exe 0x0059E4E7: shr ecx, 0xa; and eax, 0x3ff)
	licStorage := byte(licInv >> 10)
	licSlot := int16(licInv & 0x3FF)
	wepStorage := byte(wepInv >> 10)
	wepSlot := int16(wepInv & 0x3FF)

	var errCode uint16
	var wepItem, licItem *database.Item
	if h.charRepo != nil {
		if wepStorage == 8 || wepStorage == 9 {
			wepItem = h.findItemAt(player.Char.ID, wepStorage, wepSlot)
		}
		if licStorage == 8 || licStorage == 9 {
			licItem = h.findItemAt(player.Char.ID, licStorage, licSlot)
		}

		if wepItem == nil {
			errCode = 0x09BE
		} else if h.itemStore != nil {
			if wInfo, okW := h.itemStore.GetItemInfo(wepItem.ItemID); !okW || wInfo == nil || wInfo.Class != 5 {
				errCode = 0x09BE
			}
		}

		if errCode == 0 && bSet != 0 {
			if licItem == nil {
				errCode = 0x09BE
			} else if h.itemStore != nil {
				if lInfo, okL := h.itemStore.GetItemInfo(licItem.ItemID); !okL || lInfo == nil || lInfo.Class != 16 {
					errCode = 0x09BE
				}
			}
			if errCode == 0 {
				opts, _ := h.charRepo.GetItemOptions(wepItem.ItemKey)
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
					errCode = 0x09BE // Los 3 slots mobkills[3] están llenos
				} else {
					kMob, kKills := wpLicenseSlotOptKeys(targetSlot)
					_ = h.charRepo.SetWeaponTitle(wepItem.ItemKey, licItem.ItemKey, int16(mobID), player.Char.ID, player.Char.Name)
					_ = h.charRepo.SetItemOption(wepItem.ItemKey, kMob, int64(mobID))
					_ = h.charRepo.SetItemOption(wepItem.ItemKey, kKills, 0)
					// Consumir 1 licencia del inventario
					if licItem.Flags > 1 {
						licItem.Flags--
						_ = h.charRepo.UpdateItemFlags(licItem.ItemKey, int(licItem.Flags))
						h.sendCellChange(client, licStorage, licSlot, licItem, 0xFFFF)
					} else {
						_ = h.charRepo.DeleteItem(licItem.ItemKey)
						h.sendCellChange(client, licStorage, licSlot, nil, 0xFFFF)
					}
				}
			}
		} else if errCode == 0 {
			var clearKey int64
			if licItem != nil {
				clearKey = licItem.ItemKey
			}
			_ = h.charRepo.ClearWeaponTitle(wepItem.ItemKey, int16(mobID), clearKey, 1, 0, 0)
			opts, _ := h.charRepo.GetItemOptions(wepItem.ItemKey)
			for i := 0; i < 3; i++ {
				kMob, kKills := wpLicenseSlotOptKeys(i)
				if mobID == 0 || uint16(opts[kMob]) == mobID {
					_ = h.charRepo.SetItemOption(wepItem.ItemKey, kMob, 0)
					_ = h.charRepo.SetItemOption(wepItem.ItemKey, kKills, 0)
				}
			}
			if mobID == 0 || uint16(opts[iotWPTitleID]) == mobID {
				_ = h.charRepo.SetItemOption(wepItem.ItemKey, iotWPTitleID, 0)
				_ = h.charRepo.SetItemOption(wepItem.ItemKey, iotWPTitleGrade, 0)
			}
			if licItem != nil {
				if licItem.Flags > 1 {
					licItem.Flags--
					_ = h.charRepo.UpdateItemFlags(licItem.ItemKey, int(licItem.Flags))
					h.sendCellChange(client, licStorage, licSlot, licItem, 0xFFFF)
				} else {
					_ = h.charRepo.DeleteItem(licItem.ItemKey)
					h.sendCellChange(client, licStorage, licSlot, nil, 0xFFFF)
				}
			}
		}
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_WT_LICENSE_ACK)
	ack.WriteUint16(licInv)
	ack.WriteUint16(wepInv)
	ack.WriteByte(bSet)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)

	if errCode == 0 && wepItem != nil {
		h.sendCellChangeFull(client, wepStorage, wepSlot, wepItem, 0xFFFF)
		if wepStorage == 8 {
			h.recalcPlayerEquipStatsFromDB(player)
		}
		titleCmd := protocol.NewPacketWriter(protocol.PROTO_NC_WT_TITLE_CMD)
		titleCmd.WriteUint16(player.MapObjectID)
		titleCmd.WriteUint16(mobID)
		titleCmd.WriteByte(bSet)
		_ = client.SendPacket(titleCmd)
	}
}

// OnWeaponTitleMobKilled incrementa el contador de bajas del arma equipada contra WeaponTitleData.shn
// evaluando los 3 slots oficiales mobkills[3] y emitiendo PROTO_NC_WT_GRADE_CMD solo al subir de grado.
func (h *Handler) OnWeaponTitleMobKilled(player *ZonePlayer, mobID uint16) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil || mobID == 0 {
		return
	}
	equips, err := h.charRepo.GetItemsByStorage(player.Char.ID, 8)
	if err != nil || len(equips) == 0 {
		equips, err = h.charRepo.GetItemsByStorage(player.Char.ID, 0)
		if err != nil {
			return
		}
	}
	for _, eq := range equips {
		if eq == nil {
			continue
		}
		opts, _ := h.charRepo.GetItemOptions(eq.ItemKey)
		if len(opts) == 0 {
			continue
		}
		matchedSlot := -1
		var prevKills int64
		for i := 0; i < 3; i++ {
			kMob, kKills := wpLicenseSlotOptKeys(i)
			targetMob := uint16(opts[kMob])
			if i == 0 && targetMob == 0 {
				targetMob = uint16(opts[200])
			}
			if targetMob == mobID {
				matchedSlot = i
				prevKills = opts[kKills]
				if i == 0 && prevKills == 0 && opts[201] > 0 {
					prevKills = opts[201]
				}
				break
			}
		}
		if matchedSlot < 0 {
			continue
		}
		kMob, kKills := wpLicenseSlotOptKeys(matchedSlot)
		newKills := prevKills + 1
		_ = h.charRepo.SetItemOption(eq.ItemKey, kMob, int64(mobID))
		_ = h.charRepo.SetItemOption(eq.ItemKey, kKills, newKills)

		if player.Client != nil {
			incCmd := protocol.NewPacketWriter(protocol.PROTO_NC_WT_MOBINC_CMD)
			incCmd.WriteUint16(mobID)
			_ = player.Client.SendPacket(incCmd)
		}

		// Evaluar grado alcanzado según WeaponTitleData.shn y notificar solo al subir de grado
		if h.dataStore != nil && h.dataStore.WeaponTitleCatalog != nil {
			var bestGrade uint8
			var reached bool
			for _, def := range h.dataStore.WeaponTitleCatalog.Rows {
				if def.MobID == mobID && uint32(newKills) >= def.MobKillCount && (!reached || def.Level >= bestGrade) {
					bestGrade = def.Level
					reached = true
				}
			}
			if reached {
				prevTitleMob := uint16(opts[iotWPTitleID])
				prevGrade := uint8(opts[iotWPTitleGrade])
				gradeUp := prevTitleMob != mobID || bestGrade > prevGrade
				if gradeUp {
					_ = h.charRepo.SetItemOption(eq.ItemKey, iotWPTitleID, int64(mobID))
					_ = h.charRepo.SetItemOption(eq.ItemKey, iotWPTitleGrade, int64(bestGrade))
					h.recalcPlayerEquipStatsFromDB(player)
					if player.Client != nil {
						packedInven := (uint16(eq.StorageType) << 10) | (uint16(eq.Storage) & 0x3FF)
						grCmd := protocol.NewPacketWriter(protocol.PROTO_NC_WT_GRADE_CMD)
						grCmd.WriteUint16(packedInven)
						grCmd.WriteByte(bestGrade)
						_ = player.Client.SendPacket(grCmd)
					}
				}
			}
		}
	}
}
